package kb

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type ollamaStub func(*http.Request) (*http.Response, error)

func (f ollamaStub) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func ollamaReply(body string) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}
}

func TestAskLocalEvidence(t *testing.T) {
	root := newLibrary(t)
	saveSource(t, root, "notes.md", []byte("# Garden\nLilacs bloom in spring. 春天丁香开花。"))
	saveSource(t, root, "unrelated.md", []byte("do not send unrelated text"))
	if _, err := Index(t.Context(), root, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ question, language, quote string }{
		{"When do lilacs bloom?", "Answer in English.", "bloom in spring"},
		{"丁香什么时候开花？", "请用中文回答。", "春天丁香开花"},
	} {
		calls := 0
		stub := ollamaStub(func(r *http.Request) (*http.Response, error) {
			calls++
			defer r.Body.Close()
			if r.URL.Host != "127.0.0.1:11434" || r.Method != "POST" || r.URL.Scheme != "http" {
				t.Fatalf("unexpected request: %s %v", r.Method, r.URL)
			}
			var req struct {
				Model    string
				Messages []struct{ Role, Content string }
				Stream   bool
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model != "sample:1b:local" {
				t.Fatalf("bad model request: %+v %v", req, err)
			}
			if calls == 1 {
				if len(req.Messages) > 0 || r.URL.Path != "/api/show" {
					t.Fatal("must verify the model before sending excerpts")
				}
				return ollamaReply(`{"model_info":{"general.architecture":"sample"},"capabilities":["completion"]}`), nil
			}
			if r.URL.Path != "/api/chat" || req.Stream || len(req.Messages) != 2 ||
				req.Messages[0].Role != "system" || !strings.Contains(req.Messages[0].Content, tc.language) ||
				req.Messages[1].Role != "user" || !strings.Contains(req.Messages[1].Content, tc.question) ||
				!strings.Contains(req.Messages[1].Content, tc.quote) || strings.Contains(req.Messages[1].Content, "unrelated") {
				t.Fatalf("unexpected inference: %+v", req)
			}
			answer := `{"claims":[{"source":1,"text":"answer","quote":"` + tc.quote + `"},{"source":1,"text":"fake","quote":"invented"}]}`
			data, err := json.Marshal(map[string]map[string]string{"message": {"content": answer}})
			if err != nil {
				t.Fatal(err)
			}
			return ollamaReply(string(data)), nil
		})
		got, err := askLocal(t.Context(), root, tc.question, "sample:1b", stub)
		if err != nil || calls != 2 || len(got) != 1 || got[0].Quote != tc.quote ||
			got[0].Source.Artifact != "notes.md" || got[0].Source.Heading != "Garden" {
			t.Fatalf("calls=%d claims=%+v err=%v", calls, got, err)
		}
	}
}

func TestAskNoDispatch(t *testing.T) {
	root := newLibrary(t)
	saveSource(t, root, "notes.md", []byte("Lilacs bloom in spring."))
	if _, err := Index(t.Context(), root, nil); err != nil {
		t.Fatal(err)
	}
	never := ollamaStub(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("unexpected model request to %s", r.URL)
		return nil, nil
	})
	for _, model := range []string{"", "   ", "remote:CLOUD", "remote-cloud", "sample:1b:cloud", "sample:local"} {
		if _, err := askLocal(t.Context(), root, "lilacs", model, never); err == nil {
			t.Errorf("accepted %q", model)
		}
	}
	if hits, err := askLocal(t.Context(), root, "pomegranates", "sample", never); err != nil || len(hits) != 0 {
		t.Fatalf("no evidence: %+v %v", hits, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := askLocal(ctx, root, "lilacs", "sample", never); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel = %v", err)
	}
	for _, response := range []string{
		`{"model_info":{"local":true},"capabilities":["completion"],"remote_host":"https://example.org"}`,
		`{"model_info":{"local":true},"capabilities":["completion"],"remote_model":"other"}`,
		`{"model_info":{},"capabilities":["completion"]}`,
		`{"model_info":{"local":true},"capabilities":["embedding"]}`,
		"redirect",
	} {
		calls := 0
		stub := ollamaStub(func(r *http.Request) (*http.Response, error) {
			calls++
			defer r.Body.Close()
			if calls > 1 || r.URL.Path != "/api/show" {
				t.Fatal("redirect or unverified inference request")
			}
			resp := ollamaReply(response)
			if response == "redirect" {
				resp.StatusCode = 307
				resp.Header = http.Header{"Location": {"https://example.org"}}
			}
			return resp, nil
		})
		if _, err := askLocal(t.Context(), root, "lilacs", "alias", stub); err == nil || calls != 1 {
			t.Fatalf("model not rejected: %q calls=%d err=%v", response, calls, err)
		}
	}
}

func TestCheckedClaims(t *testing.T) {
	hits := []SearchResult{{Snippet: "spring"}, {Snippet: "winter"}}
	for _, invalid := range []string{`{}`, `{"claims":null}`, `{"claims":[{"source":1.5}]}`, "invalid"} {
		if _, err := checkedClaims(invalid, hits); err == nil {
			t.Errorf("invalid claims accepted: %s", invalid)
		}
	}
	valid, err := checkedClaims(`{"claims":[
		{"text":"wrong source","source":1,"quote":"winter"},
		{"text":"missing source","quote":"spring"},
		{"text":"missing quote","source":1},
		{"text":"out of range","source":3,"quote":"spring"},
		{"text":"ok","source":2,"quote":"winter"}
	]}`, hits)
	if err != nil || len(valid) != 1 || valid[0].Text != "ok" || valid[0].Source.Snippet != "winter" {
		t.Fatalf("verified claims = %+v, %v", valid, err)
	}
}
