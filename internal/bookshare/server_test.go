package bookshare

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	tabA = "00000000000000000000000000000001"
	tabB = "00000000000000000000000000000002"
)

type exampleFile struct {
	name string
	body string
	mode fs.FileMode
}

func archiveForTest(t *testing.T, files ...exampleFile) []byte {
	t.Helper()
	var body bytes.Buffer
	writer := zip.NewWriter(&body)
	for _, file := range files {
		header := &zip.FileHeader{Name: file.name, Method: zip.Deflate}
		header.SetMode(file.mode | 0o600)
		out, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(out, file.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return body.Bytes()
}

func exampleBook(t *testing.T) []byte {
	return archiveForTest(t,
		exampleFile{name: "index.html", body: "<html><head></head><body>Private book</body></html>"},
		exampleFile{name: "chapter-001.html", body: "<html><head></head><body>Private chapter</body></html>"},
		exampleFile{name: "search-index.json", body: "{\"title\":\"Private book\"}"},
	)
}

func launchTestShare(t *testing.T, archive []byte, report func(Event) error) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan error, 1)
	go func() {
		stopped <- Serve(ctx, archive, Options{
			Bind: netip.MustParsePrefix("127.0.0.1/32"), AllowLoopback: true,
			MaxVisitors: 1, Duration: time.Minute,
		}, report)
	}()
	return sync.OnceFunc(func() {
		cancel()
		select {
		case err := <-stopped:
			if err != nil {
				t.Errorf("Serve after cancel: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("Serve did not stop")
		}
	})
}

func nextEvent(t *testing.T, events <-chan Event, kind string) Event {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case event := <-events:
			if event.Type == kind {
				return event
			}
		case <-deadline:
			t.Fatalf("no %s share event", kind)
		}
	}
}

func clientForTest(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar, Timeout: 3 * time.Second}
}

func send(t *testing.T, client *http.Client, req *http.Request) (int, string, http.Header) {
	t.Helper()
	resp, err := client.Do(req)
	if err != nil {
		t.Error(err)
		return 0, "", nil
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Error(err)
	}
	return resp.StatusCode, string(body), resp.Header
}

func testPost(t *testing.T, base *url.URL, action, origin string, visit visitRequest) *http.Request {
	body, _ := json.Marshal(visit)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, base.String()+controlPrefix+action, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", origin)
	return req
}

func TestServeReaderAuthorizationAndConcurrency(t *testing.T) {
	events := make(chan Event, 16)
	stop := launchTestShare(t, exampleBook(t), func(event Event) error { events <- event; return nil })
	defer stop()
	ready := nextEvent(t, events, "ready")
	url, err := url.Parse(ready.URL)
	if err != nil {
		t.Fatal(err)
	}
	invitation, ok := strings.CutPrefix(url.Fragment, "invite=")
	if !ok || len(invitation) != 43 || ready.ExpiresAt <= time.Now().Unix() {
		t.Fatalf("invalid ready message")
	}
	url.Fragment = ""
	origin := "http://" + url.Host
	join := func(browser *http.Client, tab string) int {
		status, _, _ := send(t, browser, testPost(t, url, "start", origin, visitRequest{Tab: tab, Key: invitation, Sequence: 1}))
		return status
	}
	one, two := clientForTest(t), clientForTest(t)
	index, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, url.String(), nil)
	status, body, headers := send(t, one, index)
	if status != http.StatusOK || !strings.Contains(body, "Start reading") || strings.Contains(body, "Private book") {
		t.Fatalf("unauthenticated read returned %d, body %q", status, body)
	}
	if got := headers.Get("Set-Cookie"); !strings.Contains(got, "HttpOnly") || !strings.Contains(got, "Path="+url.Path) || strings.Contains(got, "Expires=") {
		t.Fatal("reader cookie was not scoped to this sharing instance")
	}
	event := nextEvent(t, events, "visitors")
	if event.Visitors == nil || len(*event.Visitors) != 0 {
		t.Fatal("opening an invitation occupied a reading place")
	}
	indexed, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, url.String()+"search-index.json", nil)
	if status, _, _ := send(t, one, indexed); status != http.StatusNotFound {
		t.Fatalf("search index before claim: %d", status)
	}
	if status, _, _ := send(t, two, testPost(t, url, "start", "http://different-origin.invalid", visitRequest{
		Tab: tabA, Key: invitation, Sequence: 1,
	})); status != http.StatusForbidden {
		t.Fatalf("cross-origin claim: %d", status)
	}

	var contenders sync.WaitGroup
	contenders.Add(2)
	for _, tab := range []string{tabA, tabB} {
		go func() {
			defer contenders.Done()
			if status := join(one, tab); status != http.StatusNoContent {
				t.Errorf("same browser tab could not open: %d", status)
			}
		}()
	}
	contenders.Wait()
	event = nextEvent(t, events, "visitors")
	if event.Visitors == nil || len(*event.Visitors) != 1 {
		t.Fatal("same-browser tabs did not share one reading place")
	}
	if status := join(two, tabA); status != http.StatusConflict {
		t.Fatalf("different browser at capacity: %d", status)
	}
	chapter, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, url.String()+"chapter-001.html", nil)
	if status, body, headers := send(t, one, chapter); status != http.StatusOK ||
		!strings.Contains(body, "Private chapter") || !strings.Contains(body, "presence.js") ||
		headers.Get("Cache-Control") != "no-store" || headers.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("authorized chapter read returned %d, body %q", status, body)
	}
	if status, body, _ := send(t, one, indexed); status != http.StatusOK || !strings.Contains(body, "Private book") {
		t.Fatalf("authorized search index returned %d", status)
	}
	for _, tc := range []struct {
		method, path, host string
		status             int
	}{
		{http.MethodGet, "", "unrelated.invalid", http.StatusForbidden},
		{http.MethodPut, "chapter-001.html", url.Host, http.StatusMethodNotAllowed},
		{http.MethodGet, "assets/", url.Host, http.StatusNotFound},
		{http.MethodGet, "book.yaml", url.Host, http.StatusNotFound},
		{http.MethodGet, controlPrefix + "start", url.Host, http.StatusMethodNotAllowed},
	} {
		req, _ := http.NewRequestWithContext(t.Context(), tc.method, url.String()+tc.path, nil)
		req.Host = tc.host
		if status, _, _ := send(t, one, req); status != tc.status {
			t.Errorf("%s %s returned %d, want %d", tc.method, tc.path, status, tc.status)
		}
	}
	closeTab := func(tab string) {
		t.Helper()
		if status, _, _ := send(t, one, testPost(t, url, "close", origin, visitRequest{Tab: tab, Sequence: 2})); status != http.StatusNoContent {
			t.Fatalf("could not close tab: %d", status)
		}
	}
	closeTab(tabA)
	if status := join(two, tabA); status != http.StatusConflict {
		t.Fatalf("closing one of two tabs released the place: %d", status)
	}
	closeTab(tabB)
	event = nextEvent(t, events, "visitors")
	if event.Visitors == nil || len(*event.Visitors) != 0 {
		t.Fatal("last explicit close did not report immediate release")
	}
	if status, _, _ := send(t, one, indexed); status != http.StatusNotFound {
		t.Fatalf("previous browser retained search access: %d", status)
	}
	if status := join(two, tabA); status != http.StatusNoContent {
		t.Fatalf("a place was not immediately available: %d", status)
	}
}

func TestSnapshotRejectsFilesOutsideReadingManifest(t *testing.T) {
	index := exampleFile{name: "index.html", body: "<html><head></head><body>Book</body></html>"}
	for _, file := range []exampleFile{
		{name: "book.yaml", body: "not a reading file"},
		{name: "assets/.secret.png", body: "a hidden entry"},
		{name: "assets/pointer.png", mode: fs.ModeSymlink, body: "index.html"},
		{name: index.name, body: "duplicate"},
		{name: "assets/alternate.js", body: "denied non-reader script"},
	} {
		t.Run(file.name, func(t *testing.T) {
			archive := archiveForTest(t, index, file)
			if _, err := loadSnapshot(archive, "/trusted-presence.js"); err == nil {
				t.Fatal("unsupported snapshot entry was accepted")
			}
		})
	}
}

func TestHiddenVisitorRetainsExactlyOneMinute(t *testing.T) {
	state := newVisitors(1)
	client := netip.MustParseAddr("192.168.0.2")
	initial := time.Unix(1700000000, 0)
	invite := "valid test invitation"
	cookie, err := state.change("start", client, "cookie-for-this-browser", invite, visitRequest{Tab: tabA, Key: invite, Sequence: 1}, initial)
	if err != nil {
		t.Fatal(err)
	}
	hidden := initial.Add(5 * time.Second)
	if _, err := state.change("hidden", client, cookie, invite, visitRequest{Tab: tabA, Sequence: 2}, hidden); err != nil {
		t.Fatal(err)
	}
	if _, err := state.change("hidden", client, cookie, invite, visitRequest{Tab: tabA, Sequence: 3}, hidden.Add(10*time.Second)); err != nil {
		t.Fatal(err)
	}
	expires := hidden.Add(time.Minute)
	if !state.serving(client, cookie, expires.Add(-1)) || state.serving(client, cookie, expires) {
		t.Fatal("hidden lease was shortened or extended")
	}
	_, err = state.change("visible", client, cookie, invite, visitRequest{Tab: tabA, Sequence: 4}, expires.Add(time.Second))
	if !errors.Is(err, errNoVisit) {
		t.Fatalf("inactive visit renewed without confirmation: %v", err)
	}
	if _, err := state.change("start", client, cookie, invite, visitRequest{Tab: tabB, Sequence: 1}, expires.Add(time.Second)); err != nil {
		t.Fatalf("explicit confirmation did not reopen reading: %v", err)
	}
}

func TestServeStopsWithBlockedReporter(t *testing.T) {
	events := make(chan Event, 1)
	release := make(chan struct{})
	defer close(release)
	stop := launchTestShare(t, exampleBook(t), func(event Event) error {
		events <- event
		<-release
		return nil
	})
	defer stop()
	ready := nextEvent(t, events, "ready")
	stop()
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, ready.URL, nil)
	response, err := clientForTest(t).Do(request)
	if err == nil {
		response.Body.Close()
		t.Fatal("listener survived cancellation")
	}
}

func TestGateCookieUsesSecureTransport(t *testing.T) {
	s := shareHTTP{
		host: "192.168.1.1", network: netip.MustParsePrefix("192.168.1.0/24"),
		base: "/s/book/", expiry: time.Now().Add(time.Hour), cookieName: "test",
		visitors: newVisitors(1), assets: map[string]asset{"index.html": {contentType: htmlType}},
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+s.host+s.base, nil)
	r.RemoteAddr = "192.168.1.2:1234"
	r.URL.Host, r.URL.Scheme = "", ""
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	resp := w.Result()
	defer resp.Body.Close()
	if cookies := resp.Cookies(); len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly {
		t.Fatalf("expected a secure HTTPS cookie, status %d", w.Code)
	}
}
