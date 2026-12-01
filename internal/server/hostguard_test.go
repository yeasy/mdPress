package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// startTestServer runs the real server (host guard included) on a loopback
// port and returns its base URL.
func startTestServer(t *testing.T) string {
	t.Helper()
	outputDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(outputDir, "index.html"), []byte("<html><body>ok</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := NewServer("127.0.0.1", 0, t.TempDir(), outputDir, discardLogger())
	ln, err := srv.Listen()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.StartWithListener(ctx, ln)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	})
	return "http://" + ln.Addr().String()
}

func getWithHost(t *testing.T, base, host string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, base+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// DNS rebinding: an attacker's domain resolving to 127.0.0.1 reaches the
// loopback server with the attacker's name in the Host header. Every request
// must be refused, not just the WebSocket's Origin check.
func TestHostGuard_RejectsForeignHostOnLoopback(t *testing.T) {
	base := startTestServer(t)
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(base, "http://"))

	for _, host := range []string{"localhost:" + port, "127.0.0.1:" + port, "[::1]:" + port, "localhost", "book.localhost:" + port} {
		if code, _ := getWithHost(t, base, host); code != http.StatusOK {
			t.Errorf("Host %q: got %d, want 200", host, code)
		}
	}
	for _, host := range []string{"evil.example:" + port, "evil.example", "localhost.evil.example:" + port, "192.168.1.20:" + port} {
		code, body := getWithHost(t, base, host)
		if code != http.StatusForbidden {
			t.Errorf("Host %q: got %d, want 403", host, code)
		}
		if !strings.Contains(body, "DNS-rebinding") || !strings.Contains(body, "--host 0.0.0.0") {
			t.Errorf("403 body should explain the refusal, got: %q", body)
		}
		// The refusal names the exact flag that would admit this host.
		if want := "--allowed-host " + splitRequestHost(host); !strings.Contains(body, want) {
			t.Errorf("403 body should suggest %q, got: %q", want, body)
		}
	}
}

func TestHostGuard_RejectsForeignHostWebSocket(t *testing.T) {
	base := startTestServer(t)
	wsURL := "ws" + strings.TrimPrefix(base, "http") + "/__mdpress_ws"
	header := http.Header{"Host": {"evil.example"}, "Origin": {"http://evil.example"}}
	dialer := websocket.Dialer{HandshakeTimeout: 3 * time.Second}
	conn, resp, err := dialer.Dial(wsURL, header)
	if err == nil {
		conn.Close() //nolint:errcheck
		t.Fatal("WebSocket handshake with a foreign Host should fail")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403, got resp=%v err=%v", resp, err)
	}
	_ = resp.Body.Close()
}

func TestHostAllowed(t *testing.T) {
	hostname, _ := os.Hostname()
	short, _, _ := strings.Cut(strings.ToLower(hostname), ".")
	tests := []struct {
		bind    string
		extra   []string
		host    string
		allowed bool
	}{
		{"127.0.0.1", nil, "localhost:8080", true},
		{"127.0.0.1", nil, "LOCALHOST.:8080", true},
		{"127.0.0.1", nil, "127.0.0.2:8080", true},
		{"127.0.0.1", nil, "[::1]:8080", true},
		{"127.0.0.1", nil, "attacker.com:8080", false},
		{"127.0.0.1", nil, "", false},
		{"127.0.0.1", []string{"preview.test:443"}, "preview.test", true},
		{"192.168.1.5", nil, "192.168.1.5:3000", true},
		{"192.168.1.5", nil, "192.168.1.6:3000", false},
		{"mybox.lan", nil, "MyBox.lan:3000", true},
		{"mybox.lan", nil, "attacker.com", false},
		{"0.0.0.0", nil, "10.0.0.7:3000", true},
		{"0.0.0.0", nil, "[fe80::1]:3000", true},
		{"0.0.0.0", nil, short + ".local:3000", short != ""},
		{"0.0.0.0", nil, "attacker.com:3000", false},
		{"::", nil, "attacker.com", false},
	}
	for _, tt := range tests {
		srv := NewServer(tt.bind, 3000, "", "", discardLogger())
		srv.AllowedHosts = tt.extra
		if got := srv.hostAllowed(tt.host); got != tt.allowed {
			t.Errorf("bind=%s host=%q: allowed=%v, want %v", tt.bind, tt.host, got, tt.allowed)
		}
	}
}

func TestSplitRequestHost(t *testing.T) {
	for in, want := range map[string]string{
		"Example.COM:80": "example.com",
		"[::1]:8080":     "::1",
		"[::1]":          "::1",
		"localhost.":     "localhost",
		"10.0.0.1":       "10.0.0.1",
		"":               "",
	} {
		if got := splitRequestHost(in); got != want {
			t.Errorf("splitRequestHost(%q) = %q, want %q", in, got, want)
		}
	}
}
