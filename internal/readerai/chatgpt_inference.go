package readerai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
)

func (c *ChatGPT) Models(ctx context.Context, credentials *ChatGPTCredentials) ([]Model, error) {
	if err := chatGPTPlanAccess(credentials); err != nil {
		return nil, err
	}
	var catalog struct {
		Models []struct {
			Slug       string `json:"slug"`
			Name       string `json:"display_name"`
			Visibility string `json:"visibility"`
		} `json:"models"`
	}
	if err := c.getJSON(ctx, chatGPTResource+"/models", credentials.AccessToken, &catalog); err != nil {
		return nil, err
	}
	if catalog.Models == nil {
		return nil, chatGPTFailure("response", 0)
	}
	models := make([]Model, 0, len(catalog.Models))
	seen := make(map[string]bool, len(catalog.Models))
	for _, model := range catalog.Models {
		if model.Visibility != "list" || !printableChatGPT(model.Slug, 512) ||
			strings.TrimSpace(model.Name) == "" || len(model.Name) > 512 || seen[model.Slug] {
			continue
		}
		models = append(models, Model{ID: model.Slug, Name: model.Name})
		seen[model.Slug] = true
	}
	return models, nil
}

func (c *ChatGPT) Answer(ctx context.Context, credentials *ChatGPTCredentials, model string, question Question) (string, error) {
	if err := chatGPTPlanAccess(credentials); err != nil {
		return "", err
	}
	if !printableChatGPT(model, 512) {
		return "", chatGPTFailure("choose_model", 0)
	}
	instructions, input := Prompt(question)
	payload, err := json.Marshal(map[string]any{
		"model": model, "instructions": instructions, "input": []map[string]string{{"role": "user", "content": input}},
		"store": false, "stream": true,
	})
	if err != nil {
		return "", chatGPTFailure("response", 0)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, chatGPTResource+"/responses", bytes.NewReader(payload))
	if err != nil {
		return "", chatGPTFailure("response", 0)
	}
	req.Header.Set("Authorization", "Bearer "+credentials.AccessToken)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	res, err := c.send(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	// The plan endpoint can label SSE as plain text or omit the header.
	// The parser still requires a completed response.
	if contentType := res.Header.Get("Content-Type"); contentType != "" {
		mediaType, _, err := mime.ParseMediaType(contentType)
		if err != nil || (mediaType != "text/event-stream" && mediaType != "text/plain") {
			return "", chatGPTFailure("response", 0)
		}
	}
	return readChatGPTStream(ctx, res.Body)
}

func chatGPTPlanAccess(credentials *ChatGPTCredentials) error {
	if credentials == nil || !printableChatGPT(credentials.AccessToken, 32768) || time.Until(credentials.ExpiresAt) <= 0 {
		return chatGPTFailure("sign_in", 0)
	}
	if !credentials.PermitsPlan() {
		return chatGPTFailure("plan_permission", 0)
	}
	return nil
}

type chatGPTStreamEvent struct {
	Type     string `json:"type"`
	Delta    string `json:"delta"`
	Code     string `json:"code"`
	Response struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	} `json:"response"`
}

func readChatGPTStream(ctx context.Context, body io.Reader) (string, error) {
	// The plan route omits max_output_tokens. Bound the stream and accumulated
	// output locally, then return text only after the provider confirms completion.
	const maxStream = 4 << 20
	const maxOutput = 16 << 10
	bounded := &io.LimitedReader{R: body, N: maxStream}
	lines := bufio.NewScanner(bounded)
	lines.Buffer(make([]byte, 16<<10), 256<<10)
	var event, output strings.Builder
	for lines.Scan() {
		line := lines.Text()
		if value, found := strings.CutPrefix(line, "data:"); found {
			if event.Len() != 0 {
				event.WriteByte('\n')
			}
			event.WriteString(strings.TrimPrefix(value, " "))
			continue
		}
		if line != "" || event.Len() == 0 {
			continue
		}
		raw := event.String()
		event.Reset()
		if raw == "[DONE]" {
			break
		}
		var decoded chatGPTStreamEvent
		if json.Unmarshal([]byte(raw), &decoded) != nil {
			return "", chatGPTFailure("response", 0)
		}
		switch decoded.Type {
		case "response.output_text.delta":
			if output.Len()+len(decoded.Delta) > maxOutput {
				return "", chatGPTFailure("output_too_large", 0)
			}
			output.WriteString(decoded.Delta)
		case "response.failed", "response.incomplete", "error":
			code := decoded.Response.Error.Code
			if code == "" {
				code = decoded.Code
			}
			if code == "" {
				code = "incomplete"
			}
			return "", chatGPTFailure(code, 0)
		case "response.completed":
			if strings.TrimSpace(output.String()) == "" {
				return "", chatGPTFailure("response", 0)
			}
			return output.String(), nil
		}
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if bounded.N == 0 || lines.Err() != nil {
		return "", chatGPTFailure("response", 0)
	}
	return "", chatGPTFailure("incomplete", 0)
}
