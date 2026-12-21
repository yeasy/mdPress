package kb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/yeasy/mdpress/internal/readerai"
)

// Claim pairs the model's answer with a verbatim quote and the original
// search result. The quote is checked, the model's interpretation is not.
type Claim struct {
	Text   string       `json:"text"`
	Quote  string       `json:"quote"`
	Source SearchResult `json:"source"`
}

// Ask sends the question and up to six original passages to a local Ollama
// model explicitly chosen by the user. No model is downloaded or selected here.
func Ask(ctx context.Context, folder, question, model string) ([]Claim, error) {
	// Never inherit proxies or redirects from the environment or default client.
	return askLocal(ctx, folder, question, model, &http.Transport{DisableKeepAlives: true})
}

var localModelName = regexp.MustCompile(`^[\w./-]+(:[\w.-]+)?$`)
var reservedModelSuffix = regexp.MustCompile(`(?i)(?:[:/-]cloud|:local)$`)

func askLocal(ctx context.Context, folder, question, model string, transport http.RoundTripper) ([]Claim, error) {
	question = strings.TrimSpace(question)
	if question == "" {
		return nil, errors.New("enter a question")
	}
	if len(model) > 200 || !localModelName.MatchString(model) || reservedModelSuffix.MatchString(model) {
		return nil, errors.New("choose an installed local Ollama model by name (see ollama list)")
	}
	hits, err := SearchContext(ctx, folder, question, SearchOptions{Limit: 6, LocalOnly: true})
	if err != nil {
		return nil, err
	}
	if len(hits) == 0 {
		return []Claim{}, nil
	}
	client := &http.Client{
		Transport:     transport,
		Timeout:       2 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	// Like the browser reader, check the installed weights before sending
	// excerpts and pin both requests to :local in case the alias changes.
	model += ":local"
	var info struct {
		RemoteHost   string                     `json:"remote_host"`
		RemoteModel  string                     `json:"remote_model"`
		ModelInfo    map[string]json.RawMessage `json:"model_info"`
		Capabilities []string                   `json:"capabilities"`
	}
	if err := ollamaPost(ctx, client, "show", map[string]string{"model": model}, &info); err != nil {
		return nil, err
	}
	if info.RemoteHost != "" || info.RemoteModel != "" || len(info.ModelInfo) == 0 || !slices.Contains(info.Capabilities, "completion") {
		return nil, errors.New("choose a text-generation model with local weights")
	}

	q := readerai.Question{Text: question, Language: "en"}
	if strings.ContainsFunc(question, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		q.Language = "zh"
	}
	for _, hit := range hits {
		q.Excerpts = append(q.Excerpts, readerai.Excerpt{Title: hit.Title, Text: hit.Snippet})
	}
	instructions, input := readerai.Prompt(q)
	request := map[string]any{
		"model": model, "stream": false, "format": json.RawMessage(claimSchema),
		"options": map[string]int{"temperature": 0, "num_predict": 1024},
		"messages": []map[string]string{
			{"role": "system", "content": instructions},
			{"role": "user", "content": input},
		},
	}
	var reply struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := ollamaPost(ctx, client, "chat", request, &reply); err != nil {
		return nil, err
	}
	return checkedClaims(reply.Message.Content, hits)
}

const claimSchema = `{
  "type":"object","required":["claims"],"additionalProperties":false,
  "properties":{"claims":{"type":"array","maxItems":5,"items":{
    "type":"object","required":["text","quote","source"],"additionalProperties":false,
    "properties":{"text":{"type":"string"},"source":{"type":"integer","minimum":1},"quote":{"type":"string"}}
  }}}
}`

func checkedClaims(content string, hits []SearchResult) ([]Claim, error) {
	var answer struct {
		Claims []struct {
			Text   string `json:"text"`
			Quote  string `json:"quote"`
			Source int    `json:"source"`
		} `json:"claims"`
	}
	if err := json.Unmarshal([]byte(content), &answer); err != nil || answer.Claims == nil {
		return nil, errors.New("no cited answer in the Ollama response")
	}
	claims := []Claim{}
	for _, c := range answer.Claims[:min(len(answer.Claims), 5)] {
		text := strings.TrimSpace(c.Text)
		if text == "" || strings.TrimSpace(c.Quote) == "" || c.Source < 1 || c.Source > len(hits) {
			continue
		}
		hit := hits[c.Source-1]
		if strings.Contains(hit.Snippet, c.Quote) {
			claims = append(claims, Claim{Text: text, Quote: c.Quote, Source: hit})
		}
	}
	return claims, nil
}

func ollamaPost(ctx context.Context, client *http.Client, route string, payload, dest any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:11434/api/"+route, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("contact local Ollama: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("local Ollama %s returned HTTP %d, check the installed model and :local routing support", route, resp.StatusCode)
	}
	const limit = 4 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if len(body) > limit || json.Unmarshal(body, dest) != nil {
		return errors.New("invalid or oversized Ollama response")
	}
	return nil
}
