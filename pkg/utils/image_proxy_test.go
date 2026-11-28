package utils

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeForwardProxy is a loopback HTTP proxy, like the Clash/V2Ray listeners
// CJK users commonly point HTTPS_PROXY at. It answers every proxied request
// with a tiny PNG and counts the requests it saw.
func fakeForwardProxy(t *testing.T) (*url.URL, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if !r.URL.IsAbs() {
			http.Error(w, "not a proxy request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nfake"))
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return u, &hits
}

// useImageTransport swaps the transport behind DownloadImage for the test.
func useImageTransport(t *testing.T, tr http.RoundTripper) {
	t.Helper()
	old := imageHTTPClient.Transport
	imageHTTPClient.Transport = tr
	t.Cleanup(func() { imageHTTPClient.Transport = old })
}

// A loopback proxy must not be mistaken for an SSRF target: before the fix
// every download failed with "connection to private address 127.0.0.1".
func TestDownloadImageThroughLoopbackProxy(t *testing.T) {
	EnableSSRFCheck()
	proxyURL, hits := fakeForwardProxy(t)
	useImageTransport(t, newSSRFSafeTransport(http.ProxyURL(proxyURL)))

	// 203.0.113.0/24 (TEST-NET-3) is public as far as the policy is
	// concerned and needs no DNS; the fake proxy answers for it.
	path, err := DownloadImage("http://203.0.113.10/pic.png", t.TempDir())
	if err != nil {
		t.Fatalf("download through loopback proxy failed: %v", err)
	}
	if path == "" || hits.Load() != 1 {
		t.Fatalf("expected one proxied request, path=%q hits=%d", path, hits.Load())
	}
}

// With a proxy the target is still checked, before anything is sent.
func TestSSRFTransportProxyStillBlocksPrivateTargets(t *testing.T) {
	EnableSSRFCheck()
	proxyURL, hits := fakeForwardProxy(t)
	client := &http.Client{Transport: newSSRFSafeTransport(http.ProxyURL(proxyURL))}

	for _, target := range []string{"http://10.1.2.3/x.png", "http://127.0.0.1:9/x.png", "http://[::1]/x.png", "http://localhost/x.png"} {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, target, nil)
		resp, err := client.Do(req)
		if resp != nil {
			_ = resp.Body.Close()
		}
		if !errors.Is(err, ErrSSRFBlocked) {
			t.Errorf("%s: expected ErrSSRFBlocked, got %v", target, err)
		}
	}
	if hits.Load() != 0 {
		t.Errorf("blocked requests must not reach the proxy, got %d", hits.Load())
	}
}

// Redirects issued through the proxy are re-checked: Transport consults Proxy
// for every hop.
func TestSSRFTransportProxyBlocksPrivateRedirect(t *testing.T) {
	EnableSSRFCheck()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://192.168.1.1/admin", http.StatusFound)
	}))
	defer srv.Close()
	proxyURL, _ := url.Parse(srv.URL)
	// No CheckRedirect: prove the transport alone refuses the hop.
	client := &http.Client{Transport: newSSRFSafeTransport(http.ProxyURL(proxyURL))}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://203.0.113.10/a", nil)
	resp, err := client.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, ErrSSRFBlocked) {
		t.Fatalf("expected redirect to private address to be blocked, got %v", err)
	}
}

// A direct request (the proxy func bypasses it, as ProxyFromEnvironment does
// for loopback) aimed at the proxy's own address must not ride on the
// proxy's dial-time exemption.
func TestSSRFTransportDirectRequestToProxyAddressBlocked(t *testing.T) {
	EnableSSRFCheck()
	proxyURL, hits := fakeForwardProxy(t)
	proxyFn := func(r *http.Request) (*url.URL, error) {
		if strings.HasPrefix(r.URL.Host, "127.0.0.1") {
			return nil, nil
		}
		return proxyURL, nil
	}
	client := &http.Client{Transport: newSSRFSafeTransport(proxyFn)}

	// Prime the exemption with a legitimate proxied request.
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://203.0.113.10/a.png", nil)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("proxied request failed: %v", err)
	}
	_ = resp.Body.Close()

	req, _ = http.NewRequestWithContext(context.Background(), http.MethodGet, proxyURL.String()+"/direct", nil)
	resp, err = client.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, ErrSSRFBlocked) {
		t.Fatalf("direct request to the proxy address should be blocked, got %v", err)
	}
	if hits.Load() != 1 {
		t.Errorf("only the proxied request should have reached the server, got %d", hits.Load())
	}
}

// Without a proxy the dial-time check still applies.
func TestSSRFTransportNoProxyBlocksAtDial(t *testing.T) {
	EnableSSRFCheck()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	client := &http.Client{Transport: newSSRFSafeTransport(nil)}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
	resp, err := client.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, ErrSSRFBlocked) {
		t.Fatalf("expected dial-time block, got %v", err)
	}
}

func TestCanonicalHostPort(t *testing.T) {
	for in, want := range map[string]string{
		"http://127.0.0.1:7890": "127.0.0.1:7890",
		"http://proxy":          "proxy:80",
		"https://proxy":         "proxy:443",
		"socks5://[::1]":        "[::1]:1080",
		"socks5h://p:1081":      "p:1081",
	} {
		u, _ := url.Parse(in)
		if got := canonicalHostPort(u); got != want {
			t.Errorf("canonicalHostPort(%q) = %q, want %q", in, got, want)
		}
	}
}
