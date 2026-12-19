package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/yeasy/mdpress/internal/bookshare"
)

// snapshotFrame is what the Mac app writes to the helper's stdin: a big-endian
// length followed by the zipped reading snapshot.
func snapshotFrame(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	var frame bytes.Buffer
	if err := binary.Write(&frame, binary.BigEndian, uint64(archive.Len())); err != nil {
		t.Fatal(err)
	}
	frame.Write(archive.Bytes())
	return frame.Bytes()
}

func TestRunRejectsInvalidSettings(t *testing.T) {
	for name, args := range map[string][]string{
		"no bind":              {},
		"bind without prefix":  {"--bind", "192.168.1.10"},
		"no visitors":          {"--bind", "192.168.1.10/24", "--max-visitors", "0"},
		"too many visitors":    {"--bind", "192.168.1.10/24", "--max-visitors", "21"},
		"no duration":          {"--bind", "192.168.1.10/24", "--duration-seconds", "0"},
		"more than two hours":  {"--bind", "192.168.1.10/24", "--duration-seconds", "7201"},
		"stray argument":       {"--bind", "192.168.1.10/24", "extra"},
		"public address":       {"--bind", "8.8.8.8/24"},
		"loopback without opt": {"--bind", "127.0.0.1/8"},
		"unknown flag":         {"--bind", "192.168.1.10/24", "--port", "80"},
	} {
		t.Run(name, func(t *testing.T) {
			control := bytes.NewReader(snapshotFrame(t, map[string]string{"index.html": "<html><head></head><body>x</body></html>"}))
			if err := run(args, control, io.Discard); err == nil {
				t.Fatalf("run(%q) = nil, want an error", args)
			}
		})
	}
}

func TestReadSnapshotRejectsBadFrames(t *testing.T) {
	length := func(n uint64) []byte {
		var b bytes.Buffer
		_ = binary.Write(&b, binary.BigEndian, n)
		return b.Bytes()
	}
	for name, frame := range map[string][]byte{
		"empty pipe":     nil,
		"short length":   {0, 0, 1},
		"zero length":    length(0),
		"over the limit": length(maxSnapshotBytes + 1),
		"truncated body": append(length(10), "short"...),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := readSnapshot(bytes.NewReader(frame)); err == nil {
				t.Fatal("readSnapshot accepted a bad frame")
			}
		})
	}
	got, err := readSnapshot(bytes.NewReader(append(length(5), "hello"...)))
	if err != nil || string(got) != "hello" {
		t.Fatalf("readSnapshot = %q, %v", got, err)
	}
}

// The helper end to end, as the Mac app drives it: snapshot over stdin, JSON
// events over stdout, and HTTP on the loopback listener it reports. Book pages
// stay behind the invitation gate, paths cannot leave the share's prefix, and
// closing stdin stops the server.
func TestRunServesSnapshotBehindInvitationGate(t *testing.T) {
	controlReader, controlWriter := io.Pipe()
	statusReader, statusWriter := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- run([]string{"--bind", "127.0.0.1/8", "--allow-loopback", "--max-visitors", "1", "--duration-seconds", "60"},
			controlReader, statusWriter)
		_ = statusWriter.Close()
	}()
	go func() {
		_, _ = controlWriter.Write(snapshotFrame(t, map[string]string{
			"index.html":       "<html><head></head><body>Private book</body></html>",
			"chapter-001.html": "<html><head></head><body>Private chapter</body></html>",
		}))
	}()

	events := make(chan bookshare.Event, 16)
	go func() {
		scanner := bufio.NewScanner(statusReader)
		for scanner.Scan() {
			var event bookshare.Event
			if json.Unmarshal(scanner.Bytes(), &event) == nil {
				events <- event
			}
		}
		close(events)
	}()
	var ready bookshare.Event
	select {
	case ready = <-events:
	case err := <-done:
		t.Fatalf("run stopped before it was ready: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("no ready event")
	}
	if ready.Type != "ready" {
		t.Fatalf("first event = %+v, want ready", ready)
	}
	shareURL, err := url.Parse(ready.URL)
	if err != nil {
		t.Fatal(err)
	}
	invitation := strings.TrimPrefix(shareURL.Fragment, "invite=")
	shareURL.Fragment = ""
	base := shareURL.String()
	if !strings.HasPrefix(base, "http://127.0.0.1:") || !strings.Contains(base, "/s/") || invitation == "" {
		t.Fatalf("ready URL = %q", ready.URL)
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: 3 * time.Second}
	get := func(rawURL string, edit ...func(*http.Request)) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, rawURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range edit {
			e(req)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	start := func(key, origin string) int {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"tab": "0123456789abcdef0123456789abcdef", "key": key, "sequence": 1})
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+"_mdpress_share/start", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	origin := "http://" + shareURL.Host

	// Before the invitation is accepted, a page request gets the gate.
	if code, body := get(base); code != http.StatusOK || !strings.Contains(body, "data-share-gate") || strings.Contains(body, "Private book") {
		t.Fatalf("GET %s before joining = %d:\n%s", base, code, body)
	}
	if code, body := get(base + "chapter-001.html"); code != http.StatusOK || strings.Contains(body, "Private chapter") {
		t.Fatalf("chapter before joining = %d:\n%s", code, body)
	}
	if code, _ := get(base + "_mdpress_share/presence.js"); code != http.StatusOK {
		t.Fatalf("presence script = %d", code)
	}

	// Routes outside the share, escapes and spoofed hosts.
	for name, c := range map[string]struct {
		url  string
		edit func(*http.Request)
		want int
	}{
		"other prefix":      {url: origin + "/", want: http.StatusNotFound},
		"dot-dot segment":   {url: base + "../index.html", want: http.StatusNotFound},
		"encoded traversal": {url: base + "%2e%2e%2Fsecret", want: http.StatusForbidden},
		"other Host header": {url: base, edit: func(r *http.Request) { r.Host = "evil.example:80" }, want: http.StatusForbidden},
		"unknown control":   {url: base + "_mdpress_share/admin", want: http.StatusNotFound},
		"GET on start":      {url: base + "_mdpress_share/start", want: http.StatusMethodNotAllowed},
	} {
		var edits []func(*http.Request)
		if c.edit != nil {
			edits = append(edits, c.edit)
		}
		if code, _ := get(c.url, edits...); code != c.want {
			t.Errorf("%s: GET %s = %d, want %d", name, c.url, code, c.want)
		}
	}

	// The invitation is the only way in, and only from the share's origin.
	if code := start(invitation, "http://evil.example"); code != http.StatusForbidden {
		t.Errorf("start from another origin = %d, want 403", code)
	}
	if code := start(strings.Repeat("A", len(invitation)), origin); code != http.StatusForbidden {
		t.Errorf("start with a wrong invitation = %d, want 403", code)
	}
	if code := start(invitation, origin); code != http.StatusNoContent {
		t.Fatalf("start with the invitation = %d, want 204", code)
	}
	if code, body := get(base); code != http.StatusOK || !strings.Contains(body, "Private book") || !strings.Contains(body, "presence.js") {
		t.Fatalf("book after joining = %d:\n%s", code, body)
	}
	if code, body := get(base + "chapter-001.html"); code != http.StatusOK || !strings.Contains(body, "Private chapter") {
		t.Fatalf("chapter after joining = %d:\n%s", code, body)
	}
	if code, _ := get(base + "missing.html"); code != http.StatusNotFound {
		t.Errorf("missing page after joining = %d, want 404", code)
	}

	// Closing stdin (the Mac app quitting) stops the share.
	_ = controlWriter.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run after stdin closed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not stop when stdin closed")
	}
	dialer := &net.Dialer{Timeout: time.Second}
	if conn, err := dialer.DialContext(t.Context(), "tcp", shareURL.Host); err == nil {
		conn.Close()
		t.Error("listener still accepts connections after the share stopped")
	}
}
