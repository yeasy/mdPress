package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yeasy/mdpress/internal/readerai"
	"github.com/zalando/go-keyring"
)

// TestMain keeps the tests away from the real system keychain: by default
// none answers, as on a machine without one, and the credential files stay
// plain JSON; a test that wants a keychain installs the in-memory one.
func TestMain(m *testing.M) {
	keyring.MockInitWithError(errors.New("no keychain in tests"))
	os.Exit(m.Run())
}

func withMockKeychain(t *testing.T) {
	t.Helper()
	keyring.MockInit()
	t.Cleanup(func() { keyring.MockInitWithError(errors.New("no keychain in tests")) })
}

type readerAITransport func(*http.Request) (*http.Response, error)

func (f readerAITransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func mockReaderAI(t *testing.T, transport readerAITransport) *ReaderAI {
	t.Helper()
	a := NewReaderAI(t.TempDir())
	if a == nil {
		t.Fatal("user configuration directory is unavailable")
	}
	a.storage = filepath.Join(t.TempDir(), "credentials")
	a.chatGPT = readerai.NewChatGPT(&http.Client{Transport: transport})
	a.providers = readerai.NewProviders(&http.Client{Transport: transport})
	return a
}

const readerAIID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func requestReaderAI(t *testing.T, handler http.Handler, endpoint, id, content string) *httptest.ResponseRecorder {
	t.Helper()
	method := http.MethodPost
	if endpoint == "status" {
		method = http.MethodGet
	}
	req := httptest.NewRequestWithContext(t.Context(), method, "http://127.0.0.1:9001"+readerAIPath+"/"+endpoint, strings.NewReader(content))
	req.RemoteAddr = "127.0.0.1:49000"
	req.Header.Set("X-Mdpress-Reader", id)
	if method == http.MethodPost {
		req.Header.Set("Origin", "http://127.0.0.1:9001")
		req.Header.Set("Content-Type", "application/json")
	}
	out := httptest.NewRecorder()
	handler.ServeHTTP(out, req)
	return out
}

func readerAIMux(t *testing.T, a *ReaderAI) *http.ServeMux {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	mux := http.NewServeMux()
	a.register(ctx, mux)
	return mux
}

func readerAIMockResponse(content string) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(content)), Header: make(http.Header)}, nil
}

func TestReaderAIKeyStaysOnLocalServer(t *testing.T) {
	const key = "test-provider-key-for-this-browser"
	var inference atomic.Int32
	transport := readerAITransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.openai.com" || r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("the request did not use the configured OpenAI credential")
			return readerAIMockResponse("{}")
		}
		switch r.URL.Path {
		case "/v1/models":
			return readerAIMockResponse(`{"data":[{"id":"gpt-6-luna"}]}`)
		case "/v1/responses":
			inference.Add(1)
			data, err := io.ReadAll(r.Body)
			if err != nil || !strings.Contains(string(data), "Example evidence") || strings.Contains(string(data), "http://127.0.0.1") {
				t.Error("the cloud request did not carry exactly the requested text context")
			}
			answer := `{"claims":[{"text":"An answer","source":1,"quote":"Example evidence"}]}`
			quoted, _ := json.Marshal(answer)
			return readerAIMockResponse(`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":` + string(quoted) + `}]}]}`)
		default:
			t.Errorf("unexpected provider route %s", r.URL.Path)
			return readerAIMockResponse("{}")
		}
	})
	a := mockReaderAI(t, transport)
	mux := readerAIMux(t, a)
	status := requestReaderAI(t, mux, "status", readerAIID, "")
	if status.Code != http.StatusOK || strings.Contains(status.Body.String(), `"connected":true`) {
		t.Fatal("a fresh browser should have no configured cloud providers")
	}
	if _, err := os.Stat(a.storage); !os.IsNotExist(err) {
		t.Fatal("viewing status should not create credential storage")
	}
	body := `{"provider":"openai","key":"` + key + `"}`
	added := requestReaderAI(t, mux, "key", readerAIID, body)
	if added.Code != http.StatusOK || !strings.Contains(added.Body.String(), `"id":"gpt-6-luna"`) || strings.Contains(added.Body.String(), key) {
		t.Fatalf("select models without exposing the key: status %d", added.Code)
	}
	path := a.profile(readerAIID).path
	info, err := os.Stat(path)
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("credential storage should be owner-only: %v", err)
	}
	if inference.Load() != 0 {
		t.Fatal("configuring a key or listing models submitted a question")
	}

	// Restart the service, then verify that a different browser or changed
	// provider cannot dispatch through the saved connection.
	restarted := mockReaderAI(t, transport)
	restarted.bookDir, restarted.storage = a.bookDir, a.storage
	mux = readerAIMux(t, restarted)
	second := strings.Repeat("b", 64)
	ask := `{"route":"api","provider":"openai","model":"gpt-6-luna","question":"What was stated?","language":"en","excerpts":[{"title":"Chapter","text":"Example evidence"}]}`
	for _, attempt := range []struct{ id, ask string }{
		{second, ask},
		{readerAIID, strings.Replace(ask, `"provider":"openai"`, `"provider":"openrouter"`, 1)},
	} {
		if response := requestReaderAI(t, mux, "ask", attempt.id, attempt.ask); response.Code < 400 {
			t.Fatal("another browser or stale provider unexpectedly used the stored key")
		}
	}
	answer := requestReaderAI(t, mux, "ask", readerAIID, ask)
	if answer.Code != http.StatusOK || inference.Load() != 1 || !strings.Contains(answer.Body.String(), "An answer") {
		t.Fatalf("could not ask through the explicitly selected saved provider: %d", answer.Code)
	}
	gone := requestReaderAI(t, mux, "disconnect", readerAIID, `{"route":"api"}`)
	if gone.Code != http.StatusOK {
		t.Fatalf("disconnect: %d", gone.Code)
	}
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), key) {
		t.Fatal("disconnect should remove the saved API key")
	}
}

func TestReaderAIRejectsCrossOriginAndForwardedRequests(t *testing.T) {
	a := mockReaderAI(t, func(*http.Request) (*http.Response, error) {
		t.Error("a rejected request reached a provider")
		return readerAIMockResponse("{}")
	})
	mux := readerAIMux(t, a)
	for _, change := range []func(*http.Request){
		func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:9999") },
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") },
		func(r *http.Request) { r.Header.Del("X-Mdpress-Reader") },
		func(r *http.Request) { r.Header.Set("X-Forwarded-Host", "preview.example.com") },
		func(r *http.Request) { r.RemoteAddr = "192.0.2.20:40000" },
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://127.0.0.1:9001"+readerAIPath+"/key", strings.NewReader(`{"provider":"openai","key":"untrusted"}`))
		req.RemoteAddr = "127.0.0.1:49000"
		req.Header.Set("Origin", "http://127.0.0.1:9001")
		req.Header.Set("X-Mdpress-Reader", readerAIID)
		change(req)
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, req)
		if out.Code != http.StatusForbidden {
			t.Errorf("unsafe writer received %d", out.Code)
		}
	}
}

func TestReaderAIChatGPTLoopbackAttemptIsBoundToTheBrowser(t *testing.T) {
	a := mockReaderAI(t, func(*http.Request) (*http.Response, error) {
		t.Error("denial or invalid state should not exchange OAuth tokens")
		return readerAIMockResponse("{}")
	})
	mux := readerAIMux(t, a)
	begin := requestReaderAI(t, mux, "login", readerAIID, `{"route":"chatgpt"}`)
	var result struct{ URL string }
	if begin.Code != http.StatusOK || json.Unmarshal(begin.Body.Bytes(), &result) != nil {
		t.Fatalf("begin ChatGPT login: %d", begin.Code)
	}
	authorization, err := url.Parse(result.URL)
	if err != nil {
		t.Fatal(err)
	}
	state := authorization.Query().Get("state")
	callback, err := url.Parse(authorization.Query().Get("redirect_uri"))
	if err != nil || authorization.Host != "auth.openai.com" || state == "" || callback.Hostname() != "127.0.0.1" || callback.Path != "/auth/callback" {
		t.Fatal("login did not return an official authorization URL with a local callback")
	}
	client := &http.Client{Timeout: 3 * time.Second}
	for _, sample := range []struct {
		state  string
		status int
	}{
		{"unrelated", http.StatusBadRequest},
		{state, http.StatusOK},
	} {
		callback.RawQuery = url.Values{"state": {sample.state}, "error": {"access_denied"}}.Encode()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, callback.String(), nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != sample.status {
			t.Fatalf("callback status %d, want %d", response.StatusCode, sample.status)
		}
	}
	status := requestReaderAI(t, mux, "status", readerAIID, "")
	if strings.Contains(status.Body.String(), `"pending":true`) || !strings.Contains(status.Body.String(), `"code"`) {
		t.Fatal("a completed denial must stop the pending attempt without saving a connection")
	}
	second := requestReaderAI(t, mux, "status", strings.Repeat("b", 64), "")
	if strings.Contains(second.Body.String(), `"code"`) {
		t.Fatal("OAuth outcome leaked to a different browser")
	}
}

func TestReaderAIOpenRouterCompletesOnlyInItsStartingBrowser(t *testing.T) {
	var exchanges atomic.Int32
	a := mockReaderAI(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "openrouter.ai" || r.URL.Path != "/api/v1/auth/keys" {
			t.Errorf("unexpected OpenRouter request: %s", r.URL.Path)
		}
		exchanges.Add(1)
		return readerAIMockResponse(`{"key":"test-openrouter-connection"}`)
	})
	mux := readerAIMux(t, a)
	begin := requestReaderAI(t, mux, "login", readerAIID, `{"route":"openrouter"}`)
	var result struct{ URL string }
	if begin.Code != http.StatusOK || json.Unmarshal(begin.Body.Bytes(), &result) != nil {
		t.Fatalf("begin OpenRouter sign-in: %d", begin.Code)
	}
	auth, err := url.Parse(result.URL)
	if err != nil || auth.Host != "openrouter.ai" {
		t.Fatal("OpenRouter did not return an authorization URL")
	}
	callback, err := url.Parse(auth.Query().Get("callback_url"))
	if err != nil || callback.Hostname() != "127.0.0.1" || len(callback.Path) < 32 {
		t.Fatal("OpenRouter sign-in requires a private loopback attempt path")
	}
	callback.RawQuery = url.Values{"state": {auth.Query().Get("state")}, "code": {"stub-code"}}.Encode()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, callback.String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || exchanges.Load() != 1 {
		t.Fatal("OpenRouter code exchange did not complete")
	}
	current := requestReaderAI(t, mux, "status", readerAIID, "").Body.String()
	other := requestReaderAI(t, mux, "status", strings.Repeat("b", 64), "").Body.String()
	if !strings.Contains(current, `"openrouter":{"connected":true}`) || strings.Contains(current, "test-openrouter-connection") ||
		strings.Contains(other, `"connected":true`) {
		t.Fatal("OpenRouter status should reflect the connection only in its initiating browser and omit the key")
	}
}

func TestReaderAICloudMarkerOnlyServedToLocalPreview(t *testing.T) {
	a := mockReaderAI(t, func(*http.Request) (*http.Response, error) {
		t.Error("reading a preview must not trigger any provider request")
		return readerAIMockResponse("{}")
	})
	dir := t.TempDir()
	const page = `<!doctype html><html lang="en"><body><span hidden data-reader-chapter="index.html"></span></body></html>`
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(page), 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewServer("127.0.0.1", 9001, dir, dir, discardLogger())
	s.ReaderAI = a
	handler := s.injectLiveReload(http.FileServer(http.Dir(dir)))
	mux := http.NewServeMux()
	a.register(t.Context(), mux)
	for _, test := range []struct {
		peer, forwarded string
		want            bool
	}{
		{"127.0.0.1:48700", "", true},
		{"127.0.0.1:48700", "site.example", false},
		{"192.0.2.20:48700", "", false},
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1:9001/", nil)
		r.RemoteAddr = test.peer
		if test.forwarded != "" {
			r.Header.Set("X-Forwarded-Host", test.forwarded)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if got := strings.Contains(w.Body.String(), "data-mdpress-reader-cloud"); got != test.want {
			t.Errorf("cloud marker for %s with forwarded host %q: got %v, want %v", test.peer, test.forwarded, got, test.want)
		}
		if got := strings.Contains(w.Body.String(), readerCloudAssets); got != test.want {
			t.Errorf("cloud script for %s with forwarded host %q: got %v, want %v", test.peer, test.forwarded, got, test.want)
		}
		r = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1:9001"+readerAIPath+".js", nil)
		r.RemoteAddr = test.peer
		if test.forwarded != "" {
			r.Header.Set("X-Forwarded-Host", test.forwarded)
		}
		w = httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if got := strings.Contains(w.Body.String(), "mdpressReaderCloud"); got != test.want {
			t.Errorf("cloud script request from %s with forwarded host %q: got %v, want %v", test.peer, test.forwarded, got, test.want)
		}
	}
	s.ReaderAI = nil
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1:9001/", nil)
	r.RemoteAddr = "127.0.0.1:48700"
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if strings.Contains(w.Body.String(), "data-mdpress-reader-cloud") {
		t.Fatal("serving the book without cloud support exposed the marker")
	}
	data, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil || string(data) != page {
		t.Fatal("cloud configuration must not be included in published book files")
	}
}

func readerAITestAccount(client string, expires time.Time) *readerai.ChatGPTCredentials {
	return &readerai.ChatGPTCredentials{
		ClientID: client, Subject: client + "-subject", Account: client, IDToken: client + "-id-token",
		AccessToken: client + "-access", RefreshToken: client + "-refresh",
		Scope: "openid chatgpt.tokens.use.direct resource.invoke", ExpiresAt: expires,
	}
}

func TestReaderAIChatGPTAccountSwitchAndSignOut(t *testing.T) {
	first := readerAITestAccount("oaiapp_first", time.Now().Add(time.Hour))
	second := readerAITestAccount("oaiapp_second", time.Now().Add(time.Hour))
	firstID, secondID := readerAIAccountID(first.ClientID), readerAIAccountID(second.ClientID)
	inFlight := make(chan struct{})
	var revokes atomic.Int32
	a := mockReaderAI(t, func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/v1/models":
			if r.Header.Get("Authorization") != "Bearer "+first.AccessToken {
				t.Error("a stale request reached the currently active account")
				return readerAIMockResponse("{}")
			}
			close(inFlight)
			<-r.Context().Done()
			return nil, r.Context().Err()
		case "/.well-known/openid-configuration":
			return readerAIMockResponse(`{"issuer":"https://auth.openai.com","jwks_uri":"https://auth.openai.com/.well-known/jwks","revocation_endpoint":"https://auth.openai.com/api/accounts/oauth/revoke"}`)
		case "/api/accounts/oauth/revoke":
			if err := r.ParseForm(); err != nil || r.Form.Get("client_id") != second.ClientID || r.Form.Get("token") != second.RefreshToken {
				t.Error("logout attempted to revoke a different account")
			}
			revokes.Add(1)
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader("{}")), Header: make(http.Header)}, nil
		default:
			t.Errorf("unexpected ChatGPT route: %s", r.URL.Path)
			return readerAIMockResponse("{}")
		}
	})
	profile := a.profile(readerAIID)
	if err := profile.save(readerAIRecord{HostID: readerAIHostID(), ActiveAccount: firstID,
		ChatGPT: map[string]*readerai.ChatGPTCredentials{firstID: first, secondID: second}}); err != nil {
		t.Fatal(err)
	}
	mux := readerAIMux(t, a)
	call := func(endpoint, id string) *httptest.ResponseRecorder {
		return requestReaderAI(t, mux, endpoint, readerAIID, `{"route":"chatgpt","accountId":"`+id+`"}`)
	}
	completed := make(chan int, 1)
	go func() { completed <- call("models", firstID).Code }()
	select {
	case <-inFlight:
	case <-time.After(3 * time.Second):
		t.Fatal("the active ChatGPT session did not start a model request")
	}
	if response := call("activate", secondID); response.Code != http.StatusOK {
		t.Fatalf("switch to a different saved account: %d", response.Code)
	}
	select {
	case code := <-completed:
		if code != http.StatusConflict {
			t.Fatalf("switched account did not cancel old request: %d", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the old request continued after switching")
	}
	if response := call("models", firstID); response.Code != http.StatusConflict {
		t.Fatal("a stale browser could use a previously active plan")
	}

	disconnected := call("disconnect", secondID)
	if disconnected.Code != http.StatusOK || !strings.Contains(disconnected.Body.String(), "revocationUnconfirmed") || revokes.Load() != 2 {
		t.Fatalf("failed remote revocation should be retried and reported after local logout: %d, attempts %d", disconnected.Code, revokes.Load())
	}
	data, err := os.ReadFile(profile.path)
	if err != nil || strings.Contains(string(data), second.RefreshToken) || strings.Contains(string(data), second.AccessToken) ||
		strings.Contains(string(data), second.IDToken) || !strings.Contains(string(data), first.RefreshToken) {
		t.Fatal("sign-out must retain only the selected account's registration and preserve other sessions")
	}
	status := requestReaderAI(t, mux, "status", readerAIID, "")
	if !strings.Contains(status.Body.String(), second.Account) || strings.Contains(status.Body.String(), first.AccessToken) {
		t.Fatal("status must show the saved account label and hide credentials")
	}
	login := call("login", secondID)
	if login.Code != http.StatusOK || !strings.Contains(login.Body.String(), "client_id="+second.ClientID) {
		t.Fatal("a matching sign-in must reuse the original registration")
	}
	call("cancel", secondID)
}

func TestReaderAIChatGPTPreservesRotatedTokenOnStorageFailure(t *testing.T) {
	credentials := readerAITestAccount("oaiapp_reader", time.Now().Add(-time.Minute))
	id := readerAIAccountID(credentials.ClientID)
	var refreshes, models int
	a := mockReaderAI(t, func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/api/accounts/oauth/token":
			refreshes++
			return readerAIMockResponse(`{"token_type":"Bearer","access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`)
		case "/v1/models":
			models++
			if r.Header.Get("Authorization") != "Bearer new-access" {
				t.Error("model listing did not use the rotated credential")
			}
			return readerAIMockResponse(`{"models":[]}`)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			return readerAIMockResponse("{}")
		}
	})
	profile := a.profile(readerAIID)
	if err := profile.save(readerAIRecord{ActiveAccount: id, ChatGPT: map[string]*readerai.ChatGPTCredentials{id: credentials}}); err != nil {
		t.Fatal(err)
	}
	path := profile.path
	profile.path = filepath.Join(path, "cannot-write.json")
	mux := readerAIMux(t, a)
	payload := `{"route":"chatgpt","accountId":"` + id + `"}`
	attempt := requestReaderAI(t, mux, "models", readerAIID, payload)
	if attempt.Code != http.StatusInternalServerError || refreshes != 1 || models != 0 {
		t.Fatal("sending a request should pause while the rotated credential cannot be saved")
	}
	profile.path = path
	attempt = requestReaderAI(t, mux, "models", readerAIID, payload)
	data, err := os.ReadFile(path)
	if attempt.Code != http.StatusOK || refreshes != 1 || models != 1 || err != nil || !strings.Contains(string(data), "new-refresh") {
		t.Fatal("the next request must persist the rotated credential and avoid reusing the old token")
	}
}

func TestReaderAIRequiresLoopbackListener(t *testing.T) {
	a := mockReaderAI(t, func(*http.Request) (*http.Response, error) {
		t.Error("a LAN preview must not contact providers")
		return readerAIMockResponse("{}")
	})
	ctx, cancel := context.WithCancel(t.Context())
	dir := t.TempDir()
	const page = `<!doctype html><html lang="en"><body><span hidden data-reader-chapter="index.html"></span></body></html>`
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(page), 0o600); err != nil {
		cancel()
		t.Fatal(err)
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", "0.0.0.0:0")
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	address := "http://127.0.0.1:" + strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	s := NewServer("0.0.0.0", 0, dir, dir, discardLogger())
	s.ReaderAI = a
	stopped := make(chan error, 1)
	go func() { stopped <- s.StartWithListener(ctx, listener) }()
	t.Cleanup(func() {
		cancel()
		if err := <-stopped; err != nil {
			t.Errorf("stop preview: %v", err)
		}
	})
	client := &http.Client{Timeout: 3 * time.Second}
	for _, entry := range []struct {
		path string
		code int
	}{{"/", http.StatusOK}, {readerAIPath + "/status", http.StatusNotFound}} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address+entry.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Mdpress-Reader", readerAIID)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err != nil || res.StatusCode != entry.code || strings.Contains(string(body), "data-mdpress-reader-cloud") {
			t.Fatalf("wildcard preview should hide cloud support from local peers: status %d, path %s", res.StatusCode, entry.path)
		}
	}
}

// With a keychain, the credential file holds only ciphertext sealed with a
// key kept in the keychain; an older plain file is sealed on first use and
// its credentials survive the move.
func TestReaderAICredentialsAreSealedWithTheKeychain(t *testing.T) {
	withMockKeychain(t)
	key := "sk-" + strings.Repeat("k", 40)
	a := mockReaderAI(t, func(*http.Request) (*http.Response, error) { return readerAIMockResponse("{}") })
	profile := a.profile(readerAIID)
	if err := profile.save(readerAIRecord{KeyProvider: "openai", APIKey: key}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(profile.path)
	if err != nil || strings.Contains(string(data), key) || !strings.Contains(string(data), `"sealed"`) {
		t.Fatalf("saved file should be sealed: %v %s", err, data)
	}
	stored, err := keyring.Get(readerAIKeyringService, readerAIKeyringUser)
	if err != nil || strings.Contains(stored, key) {
		t.Fatalf("the keychain should hold the sealing key, not the credentials: %v", err)
	}

	restarted := mockReaderAI(t, nil)
	restarted.storage = a.storage
	restarted.bookDir = a.bookDir
	again := restarted.profile(readerAIID)
	if err := again.load(); err != nil || again.record.APIKey != key {
		t.Fatalf("sealed credentials did not load: %v", err)
	}

	// A file written in plain JSON by an earlier version.
	legacy := restarted.profile(strings.Repeat("c", 64))
	plain, _ := json.Marshal(readerAIRecord{KeyProvider: "openai", APIKey: key})
	if err := os.WriteFile(legacy.path, plain, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := legacy.load(); err != nil || legacy.record.APIKey != key {
		t.Fatalf("plain credentials did not load: %v", err)
	}
	if data, err := os.ReadFile(legacy.path); err != nil || strings.Contains(string(data), key) {
		t.Fatalf("a plain credential file should be sealed once loaded: %v %s", err, data)
	}

	// A file sealed with a key the keychain no longer has reads as signed out.
	keyring.MockInit()
	lost := mockReaderAI(t, nil)
	lost.storage, lost.bookDir = a.storage, a.bookDir
	if p := lost.profile(readerAIID); p.load() != nil || p.record.APIKey != "" {
		t.Fatal("credentials sealed with a lost key should read as signed out")
	}
}

// Without a keychain the credentials stay in the owner-only file, as before.
func TestReaderAICredentialsFallBackToAPlainFile(t *testing.T) {
	key := "sk-" + strings.Repeat("p", 40)
	a := mockReaderAI(t, nil)
	profile := a.profile(readerAIID)
	if err := profile.save(readerAIRecord{KeyProvider: "openai", APIKey: key}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(profile.path); err != nil || !strings.Contains(string(data), key) {
		t.Fatalf("without a keychain the file should hold the credentials: %v", err)
	}
}

func TestReaderAIRejectsOversizedCredentialFile(t *testing.T) {
	withMockKeychain(t)
	p := mockReaderAI(t, nil).profile(readerAIID)
	original := readerAIRecord{APIKey: "original"}
	if err := p.save(original); err != nil {
		t.Fatal(err)
	}
	if err := p.save(readerAIRecord{APIKey: strings.Repeat("x", 200*1024)}); err == nil {
		t.Fatal("saved a sealed record too large to reload")
	}
	if p.record.APIKey != original.APIKey {
		t.Fatal("oversized credentials replaced current credentials")
	}
	p.loaded = false
	p.record = readerAIRecord{}
	if err := p.load(); err != nil || p.record.APIKey != original.APIKey {
		t.Fatal("oversized credentials replaced saved credentials")
	}
}
