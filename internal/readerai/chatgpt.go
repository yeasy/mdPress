package readerai

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	chatGPTIssuer      = "https://auth.openai.com"
	chatGPTResource    = "https://api.openai.com/v1"
	chatGPTAuthorize   = chatGPTIssuer + "/api/accounts/authorize"
	chatGPTTokenURL    = chatGPTIssuer + "/api/accounts/oauth/token"
	chatGPTDiscovery   = chatGPTIssuer + "/.well-known/openid-configuration"
	chatGPTCallback    = "/auth/callback"
	chatGPTFirstClient = "dynamic_agent_client"
	chatGPTScopes      = "openid profile email offline_access resource.invoke chatgpt.tokens.use.direct"
)

// ChatGPT connects a local open-source mdPress preview to the public Responses API.
type ChatGPT struct {
	client *http.Client
}

func NewChatGPT(client *http.Client) *ChatGPT {
	var copyOfClient http.Client
	if client != nil {
		copyOfClient = *client
	}
	if copyOfClient.Timeout == 0 {
		copyOfClient.Timeout = 2 * time.Minute
	}
	copyOfClient.Jar = nil
	// A redirect must never take an authorization header or token form to another host.
	copyOfClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &ChatGPT{client: &copyOfClient}
}

// ChatGPTCredentials holds the server-side registration. Never send the record to a browser
// or write it into a book. Account is the display label, and ClientID identifies the
// registration even when multiple registrations belong to the same person.
type ChatGPTCredentials struct {
	ClientID     string    `json:"client_id"`
	Subject      string    `json:"subject"`
	Account      string    `json:"account"`
	Email        string    `json:"email,omitempty"`
	IDToken      string    `json:"id_token,omitempty"`
	AccessToken  string    `json:"access_token,omitempty"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	Scope        string    `json:"scope,omitempty"`
	ExpiresAt    time.Time `json:"expires_at"`
}

func (c *ChatGPTCredentials) PermitsPlan() bool {
	if c == nil {
		return false
	}
	var direct, invoke bool
	for _, scope := range strings.Fields(c.Scope) {
		direct = direct || scope == "chatgpt.tokens.use.direct"
		invoke = invoke || scope == "resource.invoke"
	}
	return direct && invoke
}

// ChatGPTAttempt binds OAuth state, nonce and PKCE to an exact loopback URI.
type ChatGPTAttempt struct {
	State       string
	nonce       string
	verifier    string
	redirectURI string
	clientID    string
	subject     string
}

func (c *ChatGPT) Begin(hostID, redirectURI string, previous *ChatGPTCredentials) (ChatGPTAttempt, string, error) {
	redirect, err := url.Parse(redirectURI)
	if err != nil || !validChatGPTCallback(redirect) || !printableChatGPT(hostID, 512) {
		return ChatGPTAttempt{}, "", chatGPTFailure("callback", 0)
	}
	attempt := ChatGPTAttempt{
		State:       chatGPTRandom(),
		nonce:       chatGPTRandom(),
		verifier:    chatGPTRandom(),
		redirectURI: redirectURI,
	}
	challenge := sha256.Sum256([]byte(attempt.verifier))
	params := url.Values{
		"client_id":             {chatGPTFirstClient},
		"agent_name_hint":       {"mdPress"},
		"ext_agent_host_id":     {hostID},
		"response_type":         {"code"},
		"redirect_uri":          {redirectURI},
		"scope":                 {chatGPTScopes},
		"resource":              {chatGPTResource},
		"state":                 {attempt.State},
		"nonce":                 {attempt.nonce},
		"code_challenge_method": {"S256"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
	}
	if previous != nil {
		if !validChatGPTClientID(previous.ClientID) || previous.Subject == "" {
			return ChatGPTAttempt{}, "", chatGPTFailure("identity", 0)
		}
		attempt.clientID, attempt.subject = previous.ClientID, previous.Subject
		params.Set("client_id", previous.ClientID)
		params.Del("agent_name_hint")
		// This URL is returned to the book page so it can open the browser
		// window. Keep the optional ID-token hint in server-side storage.
		if previous.Email != "" {
			params.Set("login_hint", previous.Email)
		}
		if !previous.PermitsPlan() && previous.AccessToken != "" {
			params.Set("prompt", "consent")
		}
	}
	return attempt, chatGPTAuthorize + "?" + params.Encode(), nil
}

func validChatGPTCallback(redirect *url.URL) bool {
	if redirect == nil || redirect.Scheme != "http" || redirect.Hostname() != "127.0.0.1" ||
		redirect.Path != chatGPTCallback || redirect.RawPath != "" || redirect.RawQuery != "" ||
		redirect.ForceQuery || redirect.Fragment != "" || redirect.User != nil {
		return false
	}
	port, err := strconv.ParseUint(redirect.Port(), 10, 16)
	return err == nil && port != 0
}

func chatGPTRandom() string {
	var bytes [32]byte
	rand.Read(bytes[:])
	return base64.RawURLEncoding.EncodeToString(bytes[:])
}

func (c *ChatGPT) Finish(ctx context.Context, attempt ChatGPTAttempt, query url.Values) (*ChatGPTCredentials, error) {
	if attempt.State == "" || subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(attempt.State)) != 1 {
		return nil, chatGPTFailure("callback", 0)
	}
	for _, values := range query {
		if len(values) != 1 {
			return nil, chatGPTFailure("callback", 0)
		}
	}
	if query.Has("error") {
		if query.Get("error") == "access_denied" {
			return nil, chatGPTFailure("access_denied", 0)
		}
		return nil, chatGPTFailure("callback", 0)
	}
	clientID := attempt.clientID
	if clientID == "" {
		clientID = query.Get("client_id")
	}
	if !validChatGPTClientID(clientID) || (query.Has("client_id") && query.Get("client_id") != clientID) ||
		!printableChatGPT(query.Get("code"), 8192) {
		return nil, chatGPTFailure("callback", 0)
	}
	token, err := c.token(ctx, url.Values{
		"grant_type": {"authorization_code"}, "client_id": {clientID}, "code": {query.Get("code")},
		"redirect_uri": {attempt.redirectURI}, "code_verifier": {attempt.verifier}, "resource": {chatGPTResource},
	})
	if err != nil {
		return nil, err
	}
	if token.IDToken == "" {
		return nil, chatGPTFailure("identity", 0)
	}
	discovery, err := c.discover(ctx)
	if err != nil {
		return nil, err
	}
	var keys chatGPTSigningKeys
	if err := c.getJSON(ctx, discovery.JWKS, "", &keys); err != nil {
		return nil, err
	}
	identity, err := keys.verify(token.IDToken, clientID, attempt.nonce, time.Now())
	if err != nil {
		return nil, err
	}
	if attempt.subject != "" && attempt.subject != identity.Subject {
		return nil, chatGPTFailure("account_changed", 0)
	}
	label := identity.Email
	if label == "" {
		label = "ChatGPT"
	}
	// A single email may be authorized in different workspaces.
	label += " · " + clientID[max(0, len(clientID)-8):]
	return &ChatGPTCredentials{
		ClientID: clientID, Subject: identity.Subject, Email: identity.Email, Account: label,
		IDToken: token.IDToken, AccessToken: token.AccessToken, RefreshToken: token.RefreshToken,
		Scope: token.grantedScope(""), ExpiresAt: token.expiresAt(),
	}, nil
}

// Refresh returns a replacement record containing the rotated token. Calls that
// refresh and persist the same registration must be serialized by the caller.
func (c *ChatGPT) Refresh(ctx context.Context, credentials *ChatGPTCredentials) (*ChatGPTCredentials, error) {
	if credentials == nil || !printableChatGPT(credentials.AccessToken, 32768) {
		return nil, chatGPTFailure("sign_in", 0)
	}
	remaining := time.Until(credentials.ExpiresAt)
	if remaining > time.Minute || (remaining > 0 && credentials.RefreshToken == "") {
		return credentials, nil
	}
	if !validChatGPTClientID(credentials.ClientID) || !printableChatGPT(credentials.RefreshToken, 32768) {
		return nil, chatGPTFailure("sign_in", 0)
	}
	token, err := c.token(ctx, url.Values{
		"grant_type": {"refresh_token"}, "client_id": {credentials.ClientID},
		"refresh_token": {credentials.RefreshToken}, "resource": {chatGPTResource},
	})
	if err != nil {
		return nil, err
	}
	if token.RefreshToken == "" {
		return nil, chatGPTFailure("response", 0)
	}
	next := *credentials
	next.AccessToken = token.AccessToken
	next.RefreshToken = token.RefreshToken
	next.ExpiresAt = token.expiresAt()
	next.Scope = token.grantedScope(credentials.Scope)
	return &next, nil
}

func (c *ChatGPT) Revoke(ctx context.Context, credentials *ChatGPTCredentials) error {
	if credentials == nil || credentials.RefreshToken == "" {
		return nil
	}
	if !validChatGPTClientID(credentials.ClientID) || !printableChatGPT(credentials.RefreshToken, 32768) {
		return chatGPTFailure("response", 0)
	}
	discovery, err := c.discover(ctx)
	if err != nil {
		return err
	}
	return c.postForm(ctx, discovery.RevocationEndpoint, url.Values{
		"token": {credentials.RefreshToken}, "token_type_hint": {"refresh_token"}, "client_id": {credentials.ClientID},
	}, nil)
}

func validChatGPTClientID(s string) bool {
	const allowed = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~"
	return s != "" && s != chatGPTFirstClient && len(s) <= 512 && strings.IndexFunc(s, func(ch rune) bool {
		return !strings.ContainsRune(allowed, ch)
	}) == -1
}

func printableChatGPT(s string, maxBytes int) bool {
	return s != "" && len(s) <= maxBytes && strings.IndexFunc(s, func(ch rune) bool { return ch < 33 || ch > 126 }) == -1
}

type chatGPTToken struct {
	AccessToken  string  `json:"access_token"`
	RefreshToken string  `json:"refresh_token"`
	IDToken      string  `json:"id_token"`
	Scope        *string `json:"scope"`
	ExpiresIn    int64   `json:"expires_in"`
	TokenType    string  `json:"token_type"`
	receivedAt   time.Time
}

func (t chatGPTToken) expiresAt() time.Time {
	return t.receivedAt.Add(time.Duration(t.ExpiresIn) * time.Second)
}

func (t chatGPTToken) grantedScope(previous string) string {
	if t.Scope != nil {
		return *t.Scope
	}
	return previous
}

func (c *ChatGPT) token(ctx context.Context, fields url.Values) (chatGPTToken, error) {
	var token chatGPTToken
	if err := c.postForm(ctx, chatGPTTokenURL, fields, &token); err != nil {
		return chatGPTToken{}, err
	}
	if !strings.EqualFold(token.TokenType, "Bearer") || !printableChatGPT(token.AccessToken, 32768) ||
		(token.RefreshToken != "" && !printableChatGPT(token.RefreshToken, 32768)) ||
		len(token.IDToken) > 32768 || token.ExpiresIn < 1 || token.ExpiresIn > 86400 {
		return chatGPTToken{}, chatGPTFailure("response", 0)
	}
	token.receivedAt = time.Now()
	return token, nil
}

type chatGPTDiscoveryDocument struct {
	Issuer             string `json:"issuer"`
	JWKS               string `json:"jwks_uri"`
	RevocationEndpoint string `json:"revocation_endpoint"`
}

func (c *ChatGPT) discover(ctx context.Context) (chatGPTDiscoveryDocument, error) {
	var doc chatGPTDiscoveryDocument
	if err := c.getJSON(ctx, chatGPTDiscovery, "", &doc); err != nil {
		return doc, err
	}
	if doc.Issuer != chatGPTIssuer || !isChatGPTIssuerURL(doc.JWKS) || !isChatGPTIssuerURL(doc.RevocationEndpoint) {
		return doc, chatGPTFailure("identity", 0)
	}
	return doc, nil
}

func isChatGPTIssuerURL(endpoint string) bool {
	value, err := url.Parse(endpoint)
	return err == nil && value.Scheme == "https" && value.Host == "auth.openai.com" && value.Path != "" &&
		value.RawQuery == "" && !value.ForceQuery && value.Fragment == "" && value.User == nil
}

func (c *ChatGPT) getJSON(ctx context.Context, endpoint, authorization string, result any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return chatGPTFailure("response", 0)
	}
	if authorization != "" {
		req.Header.Set("Authorization", "Bearer "+authorization)
	}
	return c.readJSON(req, result)
}

func (c *ChatGPT) postForm(ctx context.Context, endpoint string, fields url.Values, result any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(fields.Encode()))
	if err != nil {
		return chatGPTFailure("response", 0)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.readJSON(req, result)
}

func (c *ChatGPT) readJSON(req *http.Request, result any) error {
	res, err := c.send(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if result == nil {
		return nil
	}
	const maxBytes = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil || len(raw) > maxBytes || json.Unmarshal(raw, result) != nil {
		return chatGPTFailure("response", 0)
	}
	return nil
}

func (c *ChatGPT) send(req *http.Request) (*http.Response, error) {
	res, err := c.client.Do(req)
	if err != nil {
		if req.Context().Err() != nil {
			return nil, req.Context().Err()
		}
		return nil, chatGPTFailure("unavailable", 0)
	}
	if res.StatusCode >= http.StatusOK && res.StatusCode < http.StatusMultipleChoices {
		return res, nil
	}
	defer res.Body.Close()
	return nil, chatGPTFailure(chatGPTErrorCode(res.Body), res.StatusCode)
}

func chatGPTErrorCode(body io.Reader) string {
	var envelope struct{ Error json.RawMessage }
	if json.NewDecoder(io.LimitReader(body, 16<<10)).Decode(&envelope) != nil {
		return ""
	}
	var code string
	if json.Unmarshal(envelope.Error, &code) == nil {
		return code
	}
	var detail struct{ Code string }
	_ = json.Unmarshal(envelope.Error, &detail)
	return detail.Code
}

// ChatGPTError exposes a safe error code and message without provider response
// data. Never copy upstream error descriptions or OAuth URLs into logs or UI.
type ChatGPTError struct {
	Code       string
	StatusCode int
	message    string
}

func (e *ChatGPTError) Error() string { return e.message }

func chatGPTFailure(code string, status int) *ChatGPTError {
	messages := map[string]string{
		"callback":                               "The ChatGPT sign-in response could not be verified. Start again.",
		"access_denied":                          "ChatGPT sign-in was declined.",
		"identity":                               "The ChatGPT account could not be verified. Sign in again.",
		"account_changed":                        "This ChatGPT account does not match the saved connection.",
		"sign_in":                                "Sign in with ChatGPT again in Reading Assistant settings.",
		"plan_permission":                        "Allow ChatGPT plan usage in Reading Assistant settings.",
		"choose_model":                           "Choose an available ChatGPT model in Reading Assistant settings.",
		"response":                               "OpenAI returned an unreadable response.",
		"unavailable":                            "Could not reach OpenAI. Try again shortly.",
		"incomplete":                             "The ChatGPT response ended before it completed.",
		"output_too_large":                       "The ChatGPT response exceeded the size limit.",
		"subscription_sharing_user_not_eligible": "This ChatGPT account or workspace is not eligible to use plan usage in mdPress.",
		"subscription_sharing_usage_limit_exceeded":   "ChatGPT usage limit reached. Check ChatGPT Settings → Usage.",
		"subscription_sharing_usage_unavailable":      "ChatGPT usage availability could not be checked. Try again shortly.",
		"subscription_sharing_user_unavailable":       "ChatGPT usage availability could not be checked. Try again shortly.",
		"subscription_sharing_unsupported_capability": "This model or request is not supported by ChatGPT plan usage.",
		"subscription_sharing_invalid_user":           "OpenAI rejected the ChatGPT session. Sign in again.",
	}
	switch code {
	case "invalid_grant", "invalid_refresh_token", "token_expired", "refresh_token_expired",
		"refresh_token_invalidated", "refresh_token_reused":
		code = "sign_in"
	}
	message, known := messages[code]
	if !known {
		code = "response"
		message = messages[code]
		if status != 0 {
			message = fmt.Sprintf("OpenAI returned HTTP %d.", status)
		}
	}
	return &ChatGPTError{Code: code, StatusCode: status, message: message}
}
