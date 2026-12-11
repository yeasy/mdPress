package readerai

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	openRouterBase = "https://openrouter.ai/api/v1"
	maxCatalogSize = 8 << 20
	maxReplySize   = 1 << 20
	maxReplyTokens = 2048
)

var keyProviders = map[string]struct {
	base, defaultModel string
}{
	"openai":      {"https://api.openai.com/v1", "gpt-6-luna"},
	"anthropic":   {"https://api.anthropic.com/v1", "claude-haiku-5-5"},
	"gemini":      {"https://generativelanguage.googleapis.com/v1beta", "gemini-3.5-flash-lite"},
	"openrouter":  {openRouterBase, "openrouter/free"},
	"deepseek":    {"https://api.deepseek.com", "deepseek-flash"},
	"zhipu":       {"https://open.bigmodel.cn/api/paas/v4", "glm-5.4"},
	"siliconflow": {"https://api.siliconflow.cn/v1", ""},
}

func IsKeyProvider(provider string) bool {
	_, ok := keyProviders[provider]
	return ok
}

// DefaultKeyModel is a preference, not a claim about access for a specific key.
func DefaultKeyModel(provider string) string {
	return keyProviders[provider].defaultModel
}

type ProviderError struct {
	Code       string
	StatusCode int
}

func (e *ProviderError) Error() string {
	switch e.Code {
	case "provider":
		return "Choose a supported AI provider."
	case "key":
		return "Enter a valid API key."
	case "authorization":
		return "The provider rejected the credentials or does not allow this request."
	case "balance":
		return "Check the balance or spending limit for this API account."
	case "rate_limit":
		return "The provider is rate limiting requests. Try again later."
	case "model":
		return "Choose an available text model."
	case "invalid_callback":
		return "OpenRouter sign-in could not be verified. Start again."
	case "denied":
		return "OpenRouter authorization was declined."
	case "network":
		return "Could not reach the provider. Try again."
	case "unavailable":
		return "The provider is unavailable. Try again later."
	default:
		return "The provider did not return a usable response."
	}
}

type Providers struct {
	client *http.Client
}

func NewProviders(client *http.Client) *Providers {
	if client == nil {
		client = http.DefaultClient
	}
	return &Providers{client: &http.Client{
		Transport: client.Transport,
		Timeout:   60 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

type OpenRouterAttempt struct {
	State    string
	verifier string
}

// BeginOpenRouter takes the exact callback of the already listening local server.
// The caller binds this callback to a random, single-use path.
func (p *Providers) BeginOpenRouter(callbackURI string) (OpenRouterAttempt, string, error) {
	u, err := url.Parse(callbackURI)
	if err != nil || u.Scheme != "http" || u.Host != "127.0.0.1:"+u.Port() ||
		u.User != nil || u.Path == "" || u.Path == "/" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return OpenRouterAttempt{}, "", &ProviderError{Code: "invalid_callback"}
	}
	if port, err := strconv.ParseUint(u.Port(), 10, 16); err != nil || port == 0 {
		return OpenRouterAttempt{}, "", &ProviderError{Code: "invalid_callback"}
	}
	attempt := OpenRouterAttempt{
		State:    base64.RawURLEncoding.EncodeToString(randBytes(32)),
		verifier: base64.RawURLEncoding.EncodeToString(randBytes(32)),
	}
	challenge := sha256.Sum256([]byte(attempt.verifier))
	query := url.Values{
		"callback_url":          {callbackURI},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
		"key_label":             {"mdPress"},
		"state":                 {attempt.State},
	}
	return attempt, "https://openrouter.ai/auth?" + query.Encode(), nil
}

func randBytes(n int) []byte {
	b := make([]byte, n)
	// Go's crypto/rand.Read always fills the buffer or terminates the process.
	_, _ = rand.Read(b)
	return b
}

func (p *Providers) FinishOpenRouter(ctx context.Context, attempt OpenRouterAttempt, query url.Values) (string, error) {
	if attempt.State == "" || attempt.verifier == "" {
		return "", &ProviderError{Code: "invalid_callback"}
	}
	state, codes, denial := query["state"], query["code"], query["error"]
	matches := len(state) == 1 && state[0] == attempt.State
	if len(denial) == 1 && denial[0] == "access_denied" && len(codes) == 0 && (matches || len(state) == 0) {
		return "", &ProviderError{Code: "denied"}
	}
	if !matches || len(denial) != 0 || len(codes) != 1 || !printableToken(codes[0], 8192) {
		return "", &ProviderError{Code: "invalid_callback"}
	}
	body := map[string]string{"code": codes[0], "code_verifier": attempt.verifier, "code_challenge_method": "S256"}
	var result struct{ Key string }
	if err := p.readJSON(ctx, "openrouter", openRouterBase+"/auth/keys", "", body, 16<<10, &result); err != nil {
		return "", err
	}
	if !printableToken(result.Key, 4096) {
		return "", &ProviderError{Code: "response"}
	}
	return result.Key, nil
}

func (p *Providers) Models(ctx context.Context, provider, key string) ([]Model, error) {
	key = strings.TrimSpace(key)
	if err := checkKeyProvider(provider, key); err != nil {
		return nil, err
	}
	base := keyProviders[provider].base
	endpoint := base + "/models"
	switch provider {
	case "zhipu":
		// There is no model-list endpoint on this API. Avoid a billable test prompt.
		id := DefaultKeyModel(provider)
		return []Model{{ID: id, Name: id}}, nil
	case "openrouter":
		// The public catalog can succeed with an invalid key.
		var keyInfo struct{ Data json.RawMessage }
		if err := p.readJSON(ctx, provider, base+"/key", key, nil, maxReplySize, &keyInfo); err != nil {
			return nil, err
		}
		if len(keyInfo.Data) == 0 {
			return nil, &ProviderError{Code: "response"}
		}
		endpoint += "/user"
	case "gemini":
		endpoint += "?pageSize=1000"
	case "anthropic":
		endpoint += "?limit=100"
	case "siliconflow":
		endpoint += "?type=text&sub_type=chat"
	}
	var catalog struct {
		Data []struct {
			ID           string
			Name         string
			DisplayName  string `json:"display_name"`
			Architecture *struct {
				Input  []string `json:"input_modalities"`
				Output []string `json:"output_modalities"`
			}
		}
		Models []struct {
			Name                       string
			DisplayName                string
			SupportedGenerationMethods []string
		}
	}
	if err := p.readJSON(ctx, provider, endpoint, key, nil, maxCatalogSize, &catalog); err != nil {
		return nil, err
	}
	models := make([]Model, 0)
	seen := make(map[string]bool)
	add := func(id, label string) {
		if normalizeModel(provider, id) == "" || seen[id] || echoesKey(id, key) {
			return
		}
		seen[id] = true
		if label == "" || len(label) > 512 || strings.ContainsFunc(label, unicode.IsControl) || echoesKey(label, key) {
			label = id
		}
		models = append(models, Model{ID: id, Name: label})
	}
	if provider == "gemini" {
		for _, entry := range catalog.Models {
			if slices.Contains(entry.SupportedGenerationMethods, "generateContent") {
				add(strings.TrimPrefix(entry.Name, "models/"), entry.DisplayName)
			}
		}
	} else {
		for _, entry := range catalog.Data {
			if arch := entry.Architecture; arch != nil &&
				(!slices.Contains(arch.Input, "text") || !slices.Contains(arch.Output, "text")) {
				continue
			}
			label := entry.Name
			if label == "" {
				label = entry.DisplayName
			}
			add(entry.ID, label)
		}
	}
	if len(models) == 0 {
		return nil, &ProviderError{Code: "model"}
	}
	return models, nil
}

func (p *Providers) Answer(ctx context.Context, provider, key, model string, question Question) (string, error) {
	key = strings.TrimSpace(key)
	if err := checkKeyProvider(provider, key); err != nil {
		return "", err
	}
	model = normalizeModel(provider, model)
	if model == "" || echoesKey(model, key) {
		return "", &ProviderError{Code: "model"}
	}
	instructions, input := Prompt(question)
	path, body := providerAnswerRequest(provider, model, instructions, input)
	var result providerAnswer
	if err := p.readJSON(ctx, provider, keyProviders[provider].base+path, key, body, maxReplySize, &result); err != nil {
		return "", err
	}
	answer := strings.TrimSpace(result.text(provider))
	if answer == "" || echoesKey(answer, key) {
		return "", &ProviderError{Code: "response"}
	}
	return answer, nil
}

func providerAnswerRequest(provider, model, instructions, input string) (string, map[string]any) {
	user := map[string]string{"role": "user", "content": input}
	switch provider {
	case "openai":
		return "/responses", map[string]any{"model": model, "instructions": instructions,
			"input": []map[string]string{user}, "max_output_tokens": maxReplyTokens, "store": false}
	case "anthropic":
		return "/messages", map[string]any{"model": model, "system": instructions,
			"max_tokens": maxReplyTokens, "messages": []map[string]string{user}}
	case "gemini":
		part := func(text string) map[string]any { return map[string]any{"parts": []map[string]string{{"text": text}}} }
		return "/models/" + model + ":generateContent", map[string]any{
			"systemInstruction": part(instructions), "contents": []map[string]any{part(input)},
			"generationConfig": map[string]any{"maxOutputTokens": maxReplyTokens},
		}
	default:
		return "/chat/completions", map[string]any{"model": model, "max_tokens": maxReplyTokens, "stream": false,
			"messages": []map[string]string{{"role": "system", "content": instructions}, user}}
	}
}

type providerTextPart struct {
	Type    string
	Text    string
	Thought bool
}

type providerAnswer struct {
	Status string
	Output []struct {
		Type    string
		Content []providerTextPart
	}
	StopReason string `json:"stop_reason"`
	Content    []providerTextPart
	Candidates []struct {
		FinishReason string
		Content      struct{ Parts []providerTextPart }
	}
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct{ Content string }
	}
}

func (r providerAnswer) text(provider string) string {
	var text strings.Builder
	switch provider {
	case "openai":
		if r.Status == "completed" {
			for _, item := range r.Output {
				if item.Type != "message" {
					continue
				}
				for _, part := range item.Content {
					if part.Type == "output_text" {
						text.WriteString(part.Text)
					}
				}
			}
		}
	case "anthropic":
		if r.StopReason == "end_turn" {
			for _, part := range r.Content {
				if part.Type == "text" {
					text.WriteString(part.Text)
				}
			}
		}
	case "gemini":
		if len(r.Candidates) > 0 && r.Candidates[0].FinishReason == "STOP" {
			for _, part := range r.Candidates[0].Content.Parts {
				if !part.Thought {
					text.WriteString(part.Text)
				}
			}
		}
	default:
		if len(r.Choices) > 0 && r.Choices[0].FinishReason == "stop" {
			return r.Choices[0].Message.Content
		}
	}
	return text.String()
}

func (p *Providers) readJSON(ctx context.Context, provider, endpoint, key string, body any, limit int64, out any) error {
	method := http.MethodGet
	var input io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return &ProviderError{Code: "response"}
		}
		input = bytes.NewReader(data)
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, input)
	if err != nil {
		return &ProviderError{Code: "network"}
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if provider == "anthropic" {
		req.Header.Set("anthropic-version", "2026-10-21")
	}
	if provider == "gemini" {
		req.Header.Set("x-goog-api-key", key)
	} else if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res, err := p.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &ProviderError{Code: "network"}
	}
	defer res.Body.Close() //nolint:errcheck
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return providerStatusError(res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(data)) > limit || json.Unmarshal(data, out) != nil {
		return &ProviderError{Code: "response"}
	}
	return nil
}

func providerStatusError(status int) error {
	code := "response"
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		code = "authorization"
	case status == http.StatusPaymentRequired:
		code = "balance"
	case status == http.StatusTooManyRequests:
		code = "rate_limit"
	case status == http.StatusNotFound:
		code = "model"
	case status >= 500:
		code = "unavailable"
	}
	return &ProviderError{Code: code, StatusCode: status}
}

func checkKeyProvider(provider, key string) error {
	if !IsKeyProvider(provider) {
		return &ProviderError{Code: "provider"}
	}
	if !printableToken(key, 4096) {
		return &ProviderError{Code: "key"}
	}
	return nil
}

var geminiModelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func normalizeModel(provider, model string) string {
	if provider == "gemini" {
		model = strings.TrimPrefix(model, "models/")
		if !geminiModelID.MatchString(model) {
			return ""
		}
	}
	if !printableToken(model, 512) {
		return ""
	}
	return model
}

func printableToken(s string, max int) bool {
	return len(s) > 0 && len(s) <= max &&
		!strings.ContainsFunc(s, func(r rune) bool { return r < '!' || r > '~' })
}

func echoesKey(s, key string) bool {
	return s == key || len(key) >= 8 && strings.Contains(s, key)
}
