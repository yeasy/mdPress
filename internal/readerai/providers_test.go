package readerai

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

type readerProviderTransport func(*http.Request) (*http.Response, error)

func (transport readerProviderTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func providerTestResponse(status int, raw string) (*http.Response, error) {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(raw))}, nil
}

func TestOpenRouterAuthorization(t *testing.T) {
	const callback = "http://127.0.0.1:52662/auth/openrouter/rS137MMzwI-EpfRTDCBXeA"
	p := NewProviders(nil)
	attempt, link, err := p.BeginOpenRouter(callback)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(attempt.verifier))
	state := u.Query().Get("state")
	if u.Scheme != "https" || u.Host != "openrouter.ai" || u.Path != "/auth" ||
		u.Query().Get("callback_url") != callback || u.Query().Get("code_challenge_method") != "S256" ||
		u.Query().Get("code_challenge") != base64.RawURLEncoding.EncodeToString(digest[:]) ||
		state == "" || state != attempt.State || strings.Contains(link, attempt.verifier) {
		t.Fatal("authorization URL did not contain the public PKCE parameters")
	}

	const exchangedKey = "test-openrouter-key-foo"
	exchanges := 0
	p = NewProviders(&http.Client{Transport: readerProviderTransport(func(r *http.Request) (*http.Response, error) {
		exchanges++
		if r.Method != http.MethodPost || r.URL.String() != openRouterBase+"/auth/keys" || r.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected OAuth exchange: %s %s", r.Method, r.URL)
		}
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload["code"] != "valid-code" || payload["code_verifier"] != attempt.verifier ||
			payload["code_challenge_method"] != "S256" {
			t.Fatal("OAuth exchange did not use the pending verifier")
		}
		return providerTestResponse(200, `{"key":"`+exchangedKey+`"}`)
	})})
	for _, invalid := range []url.Values{
		{"code": {"valid-code"}},
		{"state": {"wrong"}, "code": {"valid-code"}},
		{"state": {state, state}, "code": {"valid-code"}},
		{"state": {state}, "code": {"valid-code", "duplicate"}},
		{"state": {state}, "error": {"access_denied"}, "code": {"valid-code"}},
	} {
		if _, err := p.FinishOpenRouter(t.Context(), attempt, invalid); err == nil {
			t.Fatalf("accepted invalid callback: %v", invalid)
		}
	}
	_, err = p.FinishOpenRouter(t.Context(), attempt, url.Values{"error": {"access_denied"}})
	requireProviderError(t, err, "denied")
	if exchanges != 0 {
		t.Fatal("attempted exchange for an invalid or denied callback")
	}
	key, err := p.FinishOpenRouter(t.Context(), attempt, url.Values{"code": {"valid-code"}, "state": {state}})
	if err != nil || key != exchangedKey || exchanges != 1 {
		t.Fatalf("successful callback exchange returned an unexpected result: %v", err)
	}
	if _, _, err := p.BeginOpenRouter("https://example.org/auth"); err == nil {
		t.Fatal("allowed a remote OAuth callback")
	}
}

func TestProviderCatalogsFilterModelIDs(t *testing.T) {
	const key = "test-secret-value"
	var openRouterRequests []string
	p := NewProviders(&http.Client{Transport: readerProviderTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "openrouter.ai":
			openRouterRequests = append(openRouterRequests, r.URL.Path)
			if r.Header.Get("Authorization") != "Bearer "+key {
				t.Fatal("OpenRouter key was not sent in its authorization header")
			}
			switch r.URL.Path {
			case "/api/v1/key":
				return providerTestResponse(200, `{"data":{"label":"reader"}}`)
			case "/api/v1/models/user":
				return providerTestResponse(200, `{"data":[
					{"id":"openrouter/free","name":"Free router","architecture":{"input_modalities":["text"],"output_modalities":["text"]}},
					{"id":"vendor/image","name":"Image","architecture":{"input_modalities":["text"],"output_modalities":["image"]}},
					{"id":"vendor/other","name":"the key is `+key+`"},
					{"id":"vendor/other","name":"Duplicate"},
					{"id":"vendor/`+key+`","name":"Echo"}
				]}`)
			}
		case "generativelanguage.googleapis.com":
			if r.Header.Get("x-goog-api-key") != key || r.Header.Get("Authorization") != "" ||
				r.URL.Path != "/v1beta/models" || r.URL.Query().Has("key") {
				t.Fatal("Gemini used an unexpected models route or credential type")
			}
			return providerTestResponse(200, `{"models":[
				{"name":"models/gemini-test","displayName":"Gemini Test","supportedGenerationMethods":["generateContent"]},
				{"name":"models/embed","supportedGenerationMethods":["embedContent"]}
			]}`)
		}
		t.Fatalf("unexpected catalog URL: %s", r.URL)
		return nil, nil
	})})
	routers, err := p.Models(t.Context(), "openrouter", key)
	wantRouters := []Model{{ID: "openrouter/free", Name: "Free router"}, {ID: "vendor/other", Name: "vendor/other"}}
	if err != nil || !reflect.DeepEqual(routers, wantRouters) ||
		!reflect.DeepEqual(openRouterRequests, []string{"/api/v1/key", "/api/v1/models/user"}) {
		t.Fatalf("OpenRouter did not verify the key or return the expected sanitized catalog: %v", err)
	}
	gemini, err := p.Models(t.Context(), "gemini", key)
	if err != nil || !reflect.DeepEqual(gemini, []Model{{ID: "gemini-test", Name: "Gemini Test"}}) {
		t.Fatalf("Gemini did not return the expected text catalog: %v", err)
	}
}

func TestProviderAnswerUsesVendorProtocol(t *testing.T) {
	const key = "test-secret-value"
	question := Question{Text: "What is the color?", Language: "en", Excerpts: []Excerpt{{Title: "Chapter", Text: "It is blue."}}}
	for _, tc := range []struct {
		provider, model, address, header, credential, payloadField, response string
	}{
		{"openai", "text-model", "https://api.openai.com/v1/responses", "Authorization", "Bearer " + key, "instructions",
			`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"cited answer"}]}]}`},
		{"anthropic", "claude-model", "https://api.anthropic.com/v1/messages", "Authorization", "Bearer " + key, "system",
			`{"stop_reason":"end_turn","content":[{"type":"thinking","text":"hidden"},{"type":"text","text":"cited answer"}]}`},
		{"gemini", "models/gemini-model", "https://generativelanguage.googleapis.com/v1beta/models/gemini-model:generateContent", "x-goog-api-key", key, "systemInstruction",
			`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"thought":true,"text":"hidden"},{"text":"cited answer"}]}}]}`},
		{"openrouter", "vendor/model", openRouterBase + "/chat/completions", "Authorization", "Bearer " + key, "messages",
			`{"choices":[{"finish_reason":"stop","message":{"content":"cited answer"}}]}`},
		{"deepseek", "deepseek-model", "https://api.deepseek.com/chat/completions", "Authorization", "Bearer " + key, "messages",
			`{"choices":[{"finish_reason":"stop","message":{"content":"cited answer"}}]}`},
		{"zhipu", "glm-model", "https://open.bigmodel.cn/api/paas/v4/chat/completions", "Authorization", "Bearer " + key, "messages",
			`{"choices":[{"finish_reason":"stop","message":{"content":"cited answer"}}]}`},
		{"siliconflow", "vendor/model", "https://api.siliconflow.cn/v1/chat/completions", "Authorization", "Bearer " + key, "messages",
			`{"choices":[{"finish_reason":"stop","message":{"content":"cited answer"}}]}`},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			p := NewProviders(&http.Client{Transport: readerProviderTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodPost || r.URL.String() != tc.address || r.Header.Get(tc.header) != tc.credential {
					t.Fatalf("wrong inference request: %s %s", r.Method, r.URL)
				}
				if tc.provider == "anthropic" && r.Header.Get("anthropic-version") != "2026-10-21" {
					t.Fatal("missing Claude API version")
				}
				raw, err := io.ReadAll(r.Body)
				if err != nil || !strings.Contains(string(raw), "It is blue.") || strings.Contains(string(raw), key) {
					t.Fatal("unexpected request body")
				}
				var payload map[string]any
				if err := json.Unmarshal(raw, &payload); err != nil || payload[tc.payloadField] == nil || payload["tools"] != nil {
					t.Fatal("missing prompt or unexpected enabled tools")
				}
				if tc.provider == "openai" && payload["store"] != false {
					t.Fatal("OpenAI API request enabled storage")
				}
				return providerTestResponse(200, tc.response)
			})})
			result, err := p.Answer(t.Context(), tc.provider, key, tc.model, question)
			if err != nil || result != "cited answer" {
				t.Fatalf("wrong answer for %s: %q (%v)", tc.provider, result, err)
			}
		})
	}
}

func TestProviderRefusesRedirectsAndCredentialEcho(t *testing.T) {
	const key = "test-secret-value"
	redirectCalls := 0
	p := NewProviders(&http.Client{Transport: readerProviderTransport(func(r *http.Request) (*http.Response, error) {
		redirectCalls++
		response, err := providerTestResponse(http.StatusTemporaryRedirect, "")
		response.Header.Set("Location", "https://untrusted.example/receive")
		return response, err
	})})
	_, err := p.Answer(t.Context(), "openai", key, "text-model", Question{})
	requireProviderError(t, err, "response")
	if redirectCalls != 1 {
		t.Fatalf("followed a credential-bearing redirect (%d requests)", redirectCalls)
	}

	p = NewProviders(&http.Client{Transport: readerProviderTransport(func(r *http.Request) (*http.Response, error) {
		return providerTestResponse(200, `{"choices":[{"finish_reason":"stop","message":{"content":"Your key is `+key+`"}}]}`)
	})})
	_, err = p.Answer(t.Context(), "deepseek", key, "text-model", Question{})
	requireProviderError(t, err, "response")
	if strings.Contains(err.Error(), key) {
		t.Fatal("error exposed the credential")
	}
}

func TestProviderRejectsMalformedCredentialsWithoutMakingRequests(t *testing.T) {
	p := NewProviders(&http.Client{Transport: readerProviderTransport(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("unvalidated request reached an upstream: %s", r.URL)
		return nil, context.Canceled
	})})
	_, err := p.Answer(t.Context(), "gemini", "valid-key", "../../untrusted", Question{})
	requireProviderError(t, err, "model")
	_, err = p.Models(t.Context(), "openai", "test\r\nkey")
	requireProviderError(t, err, "key")
	_, err = p.Models(t.Context(), "https://localhost/", "valid-key")
	requireProviderError(t, err, "provider")
}

func requireProviderError(t *testing.T, err error, code string) {
	t.Helper()
	var provider *ProviderError
	if !errors.As(err, &provider) || provider.Code != code {
		t.Fatalf("wanted provider error code %s, got %v", code, err)
	}
}
