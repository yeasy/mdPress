package readerai

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type chatGPTRoundTrip func(*http.Request) (*http.Response, error)

func (f chatGPTRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testChatGPTResponse(status int, mediaType, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {mediaType}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

const (
	testChatGPTHost     = "urn:uuid:913c83e4-04a7-45b7-92cf-6be3738cff2a"
	testChatGPTRedirect = "http://127.0.0.1:1455/auth/callback"
	testChatGPTClientID = "oaiapp_test_workspace"
	testChatGPTJWKS     = chatGPTIssuer + "/.well-known/jwks"
	testChatGPTRevoke   = chatGPTIssuer + "/api/accounts/oauth/revoke"
)

func TestChatGPTLoginAndSession(t *testing.T) {
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var nonce string
	var authorizationURL *url.URL
	seen := map[string]int{}
	client := NewChatGPT(&http.Client{Transport: chatGPTRoundTrip(func(req *http.Request) (*http.Response, error) {
		endpoint := req.URL.String()
		seen[endpoint]++
		encode := func(v any) (*http.Response, error) {
			t.Helper()
			raw, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			return testChatGPTResponse(200, "application/json", string(raw)), nil
		}
		switch endpoint {
		case chatGPTTokenURL:
			if err := req.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if req.Method != http.MethodPost || req.Form.Get("client_id") != testChatGPTClientID ||
				req.Form.Get("resource") != chatGPTResource || req.Form.Has("client_secret") {
				t.Fatalf("incorrect token exchange for %s", req.Form.Get("grant_type"))
			}
			if req.Form.Get("grant_type") == "refresh_token" {
				if req.Form.Get("refresh_token") != "first-refresh" || req.Form.Has("scope") {
					t.Fatal("refresh did not use issued registration grant")
				}
				return encode(map[string]any{"access_token": "new-access", "refresh_token": "new-refresh", "expires_in": 3600, "token_type": "bearer"})
			}
			challenge := sha256.Sum256([]byte(req.Form.Get("code_verifier")))
			if req.Form.Get("grant_type") != "authorization_code" || req.Form.Get("code") != "code-from-browser" ||
				req.Form.Get("redirect_uri") != testChatGPTRedirect ||
				base64.RawURLEncoding.EncodeToString(challenge[:]) != authorizationURL.Query().Get("code_challenge") {
				t.Fatal("code exchange did not match the browser's PKCE attempt")
			}
			return encode(map[string]any{
				"access_token": "first-access", "refresh_token": "first-refresh", "expires_in": 3600, "token_type": "Bearer",
				"id_token": signedChatGPTIdentity(t, private, map[string]any{
					"iss": chatGPTIssuer, "sub": "verified-reader", "aud": testChatGPTClientID,
					"email": "reader@example.test", "nonce": nonce, "exp": time.Now().Add(time.Hour).Unix(),
				}),
				"scope": chatGPTScopes,
			})
		case chatGPTDiscovery:
			return encode(chatGPTDiscoveryDocument{Issuer: chatGPTIssuer, JWKS: testChatGPTJWKS, RevocationEndpoint: testChatGPTRevoke})
		case testChatGPTJWKS:
			return encode(map[string]any{"keys": []map[string]string{{
				"kid": "test-key", "kty": "RSA", "alg": "RS256", "use": "sig",
				"n": base64.RawURLEncoding.EncodeToString(private.N.Bytes()),
				"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(private.E)).Bytes()),
			}}})
		case testChatGPTRevoke:
			if err := req.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if req.Method != http.MethodPost || req.Form.Get("client_id") != testChatGPTClientID ||
				req.Form.Get("token") != "new-refresh" || req.Form.Get("token_type_hint") != "refresh_token" {
				t.Fatal("revocation did not use the renewed refresh credential")
			}
			return testChatGPTResponse(200, "", ""), nil
		default:
			t.Fatalf("unexpected request to %s", endpoint)
			return nil, errors.New("unexpected request")
		}
	})})

	attempt, browserURL, err := client.Begin(testChatGPTHost, testChatGPTRedirect, nil)
	if err != nil {
		t.Fatal(err)
	}
	authorizationURL, err = url.Parse(browserURL)
	if err != nil {
		t.Fatal(err)
	}
	params := authorizationURL.Query()
	if authorizationURL.Host != "auth.openai.com" || params.Get("agent_name_hint") != "mdPress" ||
		params.Get("client_id") != chatGPTFirstClient || params.Get("ext_agent_host_id") != testChatGPTHost ||
		params.Get("redirect_uri") != testChatGPTRedirect || params.Get("state") != attempt.State ||
		params.Get("code_challenge_method") != "S256" || params.Get("scope") != chatGPTScopes {
		t.Fatal("incorrect first-time authorization request")
	}
	nonce = params.Get("nonce")
	callback := url.Values{"state": {attempt.State}, "client_id": {testChatGPTClientID}, "code": {"code-from-browser"}}
	if _, err := client.Finish(t.Context(), attempt, url.Values{"state": {"wrong-state"}}); err == nil || len(seen) != 0 {
		t.Fatal("wrong state was not rejected before sending provider traffic")
	}
	if _, err := client.Finish(t.Context(), attempt, url.Values{"state": {attempt.State, attempt.State}}); err == nil || len(seen) != 0 {
		t.Fatal("duplicate callback state was not rejected")
	}
	credentials, err := client.Finish(t.Context(), attempt, callback)
	if err != nil {
		t.Fatal(err)
	}
	if credentials.ClientID != testChatGPTClientID || credentials.Subject != "verified-reader" ||
		!strings.HasPrefix(credentials.Account, "reader@example.test") || !credentials.PermitsPlan() {
		t.Fatal("verified registration was not retained")
	}
	fresh, err := client.Refresh(t.Context(), credentials)
	if err != nil || fresh != credentials || seen[chatGPTTokenURL] != 1 {
		t.Fatal("fresh token was not reused")
	}
	credentials.ExpiresAt = time.Now().Add(10 * time.Second)
	updated, err := client.Refresh(t.Context(), credentials)
	if err != nil {
		t.Fatal(err)
	}
	if updated.AccessToken != "new-access" || updated.RefreshToken != "new-refresh" ||
		updated.IDToken != credentials.IDToken || !updated.PermitsPlan() || credentials.RefreshToken != "first-refresh" {
		t.Fatal("refresh did not replace the complete token set while retaining verified identity and permissions")
	}
	reconnect, reconnectURL, err := client.Begin(testChatGPTHost, testChatGPTRedirect, updated)
	if err != nil {
		t.Fatal(err)
	}
	reconnectAddress, err := url.Parse(reconnectURL)
	if err != nil {
		t.Fatal(err)
	}
	reconnectParams := reconnectAddress.Query()
	if reconnectParams.Has("id_token_hint") || reconnectParams.Has("agent_name_hint") ||
		reconnectParams.Get("login_hint") != credentials.Email ||
		reconnectParams.Get("client_id") != testChatGPTClientID || reconnect.State == attempt.State {
		t.Fatal("reauthorization discarded or reused the wrong registration details")
	}
	if _, err := client.Finish(t.Context(), reconnect, url.Values{
		"state": {reconnect.State}, "client_id": {"different-client"}, "code": {"code-from-browser"},
	}); err == nil || seen[chatGPTTokenURL] != 2 {
		t.Fatal("reauthorization accepted a different client ID")
	}
	if err := client.Revoke(t.Context(), updated); err != nil || seen[testChatGPTRevoke] != 1 {
		t.Fatalf("revoke the renewed session: %v", err)
	}
}

func signedChatGPTIdentity(t *testing.T, private *rsa.PrivateKey, claims map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	base64URL := base64.RawURLEncoding
	content := base64URL.EncodeToString([]byte(`{"alg":"RS256","kid":"test-key"}`)) + "." + base64URL.EncodeToString(raw)
	digest := sha256.Sum256([]byte(content))
	signature, err := rsa.SignPKCS1v15(rand.Reader, private, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return content + "." + base64URL.EncodeToString(signature)
}

func TestChatGPTRejectsUnverifiedIdentity(t *testing.T) {
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	encoded := fmt.Sprintf(`{"keys":[{"kid":"test-key","kty":"RSA","n":%q,"e":%q}]}`,
		base64.RawURLEncoding.EncodeToString(private.N.Bytes()), base64.RawURLEncoding.EncodeToString(big.NewInt(int64(private.E)).Bytes()))
	var keys chatGPTSigningKeys
	if err := json.Unmarshal([]byte(encoded), &keys); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
	}{
		{"wrong nonce", func(c map[string]any) { c["nonce"] = "other" }},
		{"wrong issuer", func(c map[string]any) { c["iss"] = "https://example.test" }},
		{"wrong audience", func(c map[string]any) { c["aud"] = "another-client" }},
		{"missing authorized party", func(c map[string]any) { c["aud"] = []string{testChatGPTClientID, "another-client"} }},
		{"expired", func(c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() }},
		{"not active", func(c map[string]any) { c["nbf"] = time.Now().Add(time.Hour).Unix() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := map[string]any{
				"iss": chatGPTIssuer, "sub": "verified-reader", "aud": testChatGPTClientID,
				"nonce": "attempt-nonce", "exp": time.Now().Add(time.Hour).Unix(),
			}
			tc.change(claims)
			if _, err := keys.verify(signedChatGPTIdentity(t, private, claims), testChatGPTClientID, "attempt-nonce", time.Now()); err == nil {
				t.Fatal("accepted an invalid identity claim")
			}
		})
	}

	token := signedChatGPTIdentity(t, private, map[string]any{
		"iss": chatGPTIssuer, "sub": "verified-reader", "aud": testChatGPTClientID,
		"nonce": "attempt-nonce", "exp": time.Now().Add(time.Hour).Unix(),
	})
	parts := strings.Split(token, ".")
	parts[2] = base64.RawURLEncoding.EncodeToString(make([]byte, 256))
	if _, err := keys.verify(strings.Join(parts, "."), testChatGPTClientID, "attempt-nonce", time.Now()); err == nil {
		t.Fatal("accepted a forged identity signature")
	}
}

func TestChatGPTModelCatalogAndResponses(t *testing.T) {
	credentials := &ChatGPTCredentials{AccessToken: "oauth-reader-token", ExpiresAt: time.Now().Add(time.Hour), Scope: chatGPTScopes}
	client := NewChatGPT(&http.Client{Transport: chatGPTRoundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "api.openai.com" || req.Header.Get("Authorization") != "Bearer oauth-reader-token" {
			t.Fatal("OAuth token was not restricted to the public API")
		}
		switch req.URL.Path {
		case "/v1/models":
			return testChatGPTResponse(200, "application/json", `{"models":[
				{"slug":"reader-model","display_name":"Reader Model","visibility":"list"},
				{"slug":"hidden-model","display_name":"Hidden Model","visibility":"hidden"},
				{"slug":"reader-model","display_name":"Duplicate","visibility":"list"}
			]}`), nil
		case "/v1/responses":
			var payload map[string]json.RawMessage
			if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if req.Method != http.MethodPost || req.Header.Get("Accept") != "text/event-stream" ||
				string(payload["model"]) != `"reader-model"` || string(payload["store"]) != "false" ||
				string(payload["stream"]) != "true" || payload["max_output_tokens"] != nil ||
				!strings.Contains(string(payload["input"]), "What is a fix?") {
				t.Fatal("Responses request did not follow the ChatGPT plan contract")
			}
			return testChatGPTResponse(200, "text/event-stream; charset=utf-8", "data: {\"type\":\"response.output_text.delta\",\r\ndata: \"delta\":\"{\\\"claims\\\":[]}\"}\r\n\r\ndata: {\"type\":\"response.completed\"}\r\n\r\n"), nil
		default:
			t.Fatalf("unexpected request to %s", req.URL.Path)
			return nil, errors.New("unexpected path")
		}
	})})
	models, err := client.Models(t.Context(), credentials)
	if err != nil || len(models) != 1 || models[0].ID != "reader-model" || models[0].Name != "Reader Model" {
		t.Fatalf("unexpected model catalog: %v, %v", models, err)
	}
	text, err := client.Answer(t.Context(), credentials, models[0].ID, Question{Text: "What is a fix?", Language: "en"})
	if err != nil || text != `{"claims":[]}` {
		t.Fatalf("completed response did not yield the answer: %q, %v", text, err)
	}
}

func TestChatGPTEventStreamContentType(t *testing.T) {
	const delta = "data: {\"type\":\"response.output_text.delta\",\"delta\":\"answer\"}\n\n"
	const completed = delta + "data: {\"type\":\"response.completed\"}\n\n"
	for _, sample := range []struct {
		name, contentType, body, want string
	}{
		{"plain text stream", "text/plain; charset=utf-8", completed, "answer"},
		{"stream without a content type", "", completed, "answer"},
		{"unfinished stream", "text/plain", delta, ""},
		{"plain text without events", "text/plain", "OpenAI returned a text message", ""},
		{"unexpected content type", "text/html", completed, ""},
	} {
		t.Run(sample.name, func(t *testing.T) {
			credentials := &ChatGPTCredentials{AccessToken: "oauth-reader-token", ExpiresAt: time.Now().Add(time.Hour), Scope: chatGPTScopes}
			client := NewChatGPT(&http.Client{Transport: chatGPTRoundTrip(func(*http.Request) (*http.Response, error) {
				return testChatGPTResponse(http.StatusOK, sample.contentType, sample.body), nil
			})})
			answer, err := client.Answer(t.Context(), credentials, "reader-model", Question{Text: "What is a fix?", Language: "en"})
			if answer != sample.want || (err != nil) != (sample.want == "") {
				t.Fatalf("answer = %q, error = %v, want %q", answer, err, sample.want)
			}
		})
	}
}

func TestChatGPTRefusesIncompleteAndUnconsentedResponses(t *testing.T) {
	input := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\n"
	if answer, err := readChatGPTStream(t.Context(), strings.NewReader(input)); err == nil || answer != "" {
		t.Fatal("partial stream returned an answer without completion")
	}
	input += "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"subscription_sharing_usage_limit_exceeded\",\"message\":\"provider-only message\"}}}\n\n"
	var issue *ChatGPTError
	_, err := readChatGPTStream(t.Context(), strings.NewReader(input))
	if !errors.As(err, &issue) || issue.Code != "subscription_sharing_usage_limit_exceeded" ||
		strings.Contains(issue.Error(), "provider-only message") {
		t.Fatal("quota error did not surface a safe recovery message")
	}

	client := NewChatGPT(&http.Client{Transport: chatGPTRoundTrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("unconsented connection attempted an upstream request")
		return nil, errors.New("unexpected request")
	})})
	credentials := &ChatGPTCredentials{AccessToken: "oauth-reader-token", ExpiresAt: time.Now().Add(time.Hour), Scope: "openid"}
	if _, err := client.Models(t.Context(), credentials); !errors.As(err, &issue) || issue.Code != "plan_permission" {
		t.Fatal("missing ChatGPT plan consent was accepted")
	}
}

func TestChatGPTKeepsCredentialsOnOfficialEndpoints(t *testing.T) {
	var calls int
	client := NewChatGPT(&http.Client{Transport: chatGPTRoundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Host != "api.openai.com" {
			t.Fatal("followed a redirect away from OpenAI")
		}
		res := testChatGPTResponse(http.StatusFound, "text/html", "")
		res.Header.Set("Location", "https://example.test/elsewhere")
		return res, nil
	})})
	credentials := &ChatGPTCredentials{AccessToken: "oauth-reader-token", ExpiresAt: time.Now().Add(time.Hour), Scope: chatGPTScopes}
	if _, err := client.Models(t.Context(), credentials); err == nil || calls != 1 {
		t.Fatal("unexpected output after upstream redirect")
	}
	if _, _, err := client.Begin(testChatGPTHost, "http://localhost:1455/auth/callback", nil); err == nil {
		t.Fatal("registered a noncanonical ChatGPT callback")
	}
	if _, _, err := client.Begin(testChatGPTHost, "http://127.0.0.1:1455/auth/callback?state=foreign", nil); err == nil {
		t.Fatal("registered a callback with a prepopulated query")
	}
}
