// Package bookshare serves one immutable browser reading snapshot over a
// directly selected trusted LAN interface.
package bookshare

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/netutil"
)

const (
	controlPrefix   = "_mdpress_share/"
	requestBodySize = 320
	cookieLength    = 43
	expiryCheck     = 250 * time.Millisecond
)

//go:embed presence.js
var presenceScript []byte

//go:embed gate.css
var gateStyle []byte

type Options struct {
	// Bind holds the actual local IPv4 address and the size of the directly
	// connected network. The address must retain its host bits.
	Bind netip.Prefix
	// AllowLoopback is for local tests in the absence of a LAN interface.
	AllowLoopback bool
	MaxVisitors   int
	Duration      time.Duration
}

type Event struct {
	Type      string     `json:"type"`
	URL       string     `json:"url,omitempty"`
	ExpiresAt int64      `json:"expiresAt,omitempty"`
	Visitors  *[]Visitor `json:"visitors,omitempty"`
}

type Visitor struct {
	ID       int   `json:"id"`
	JoinedAt int64 `json:"joinedAt"`
}

type shareHTTP struct {
	assets     map[string]asset
	visitors   *visitors
	base       string
	host       string
	origin     string
	invitation string
	cookieName string
	cookieKey  [32]byte
	gate       []byte
	network    netip.Prefix
	expiry     time.Time
	loopback   bool
}

// Serve reads a locally rendered archive before opening the selected network
// interface. The only lifetime effects of a reader request are in memory.
func Serve(ctx context.Context, snapshot []byte, options Options, report func(Event) error) error {
	if err := validateOptions(options); err != nil {
		return err
	}
	if report == nil {
		return errors.New("reading share requires an event reporter")
	}
	instance, err := randomCode(18)
	if err != nil {
		return err
	}
	invitation, err := randomCode(32)
	if err != nil {
		return err
	}
	var cookieKey [32]byte
	if _, err := rand.Read(cookieKey[:]); err != nil {
		return err
	}
	base := "/s/" + instance + "/"
	control := base + controlPrefix
	assets, err := loadSnapshot(snapshot, control+"presence.js")
	if err != nil {
		return err
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", net.JoinHostPort(options.Bind.Addr().String(), "0"))
	if err != nil {
		return fmt.Errorf("listen for reading share: %w", err)
	}
	defer listener.Close()

	host := listener.Addr().String()
	expiry := time.Now().Add(options.Duration)
	handler := &shareHTTP{
		assets:     assets,
		visitors:   newVisitors(options.MaxVisitors),
		base:       base,
		host:       host,
		origin:     "http://" + host,
		invitation: invitation,
		cookieName: "mdpress_share_" + instance,
		cookieKey:  cookieKey,
		gate:       makeGate(control),
		network:    options.Bind.Masked(),
		expiry:     expiry,
		loopback:   options.AllowLoopback,
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       8 * time.Second,
		MaxHeaderBytes:    8 << 10,
	}
	defer server.Close()
	lifetime, cancel := context.WithDeadline(ctx, expiry)
	defer cancel()
	stopClosing := context.AfterFunc(lifetime, func() { _ = server.Close() })
	defer stopClosing()
	stopped := make(chan error, 1)
	go func() {
		stopped <- server.Serve(netutil.LimitListener(listener, 128))
	}()

	if err := reportEvent(lifetime, report, Event{Type: "ready", URL: handler.origin + base + "#invite=" + invitation, ExpiresAt: expiry.Unix()}); err != nil {
		return fmt.Errorf("report reading share: %w", err)
	}
	ticker := time.NewTicker(expiryCheck)
	defer ticker.Stop()
	generation := -1
	for {
		next, readers := handler.visitors.snapshot(generation, time.Now())
		if readers != nil {
			if err := reportEvent(lifetime, report, Event{Type: "visitors", Visitors: &readers}); err != nil {
				return fmt.Errorf("report reading share visitors: %w", err)
			}
			generation = next
		}
		select {
		case <-lifetime.Done():
			return nil
		case err := <-stopped:
			if errors.Is(err, http.ErrServerClosed) {
				return nil
			}
			return fmt.Errorf("serve reading share: %w", err)
		case <-ticker.C:
		case <-handler.visitors.changed:
		}
	}
}

// The desktop's status pipe can stop draining while the owner is leaving.
// Returning on context cancellation lets the helper exit in that case too.
func reportEvent(ctx context.Context, report func(Event) error, event Event) error {
	if ctx.Err() != nil {
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- report(event) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return nil
	}
}

func validateOptions(options Options) error {
	if options.MaxVisitors < 1 || options.MaxVisitors > 20 {
		return errors.New("reading share supports between 1 and 20 visitors")
	}
	if options.Duration <= 0 || options.Duration > 2*time.Hour {
		return errors.New("reading share duration must be positive and at most two hours")
	}
	address := options.Bind.Addr()
	if !options.Bind.IsValid() || options.Bind.Bits() < 8 || !address.Is4() ||
		!isReadingAddress(address, options.AllowLoopback) {
		return errors.New("reading share requires a selected private IPv4 interface")
	}
	return nil
}

func isReadingAddress(address netip.Addr, allowLoopback bool) bool {
	return address.IsPrivate() || (allowLoopback && address.IsLoopback())
}

func (s *shareHTTP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	setHeaders(w)
	now := time.Now()
	if !s.expiry.After(now) {
		http.Error(w, "Reading share ended", http.StatusGone)
		return
	}
	remote, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !s.network.Contains(remote.Addr()) || r.Host != s.host || r.URL.IsAbs() || r.URL.RawPath != "" ||
		!isReadingAddress(remote.Addr(), s.loopback) {
		http.Error(w, "Reading share unavailable", http.StatusForbidden)
		return
	}
	name, within := strings.CutPrefix(r.URL.Path, s.base)
	if !within {
		http.NotFound(w, r)
		return
	}
	if name == "" {
		name = "index.html"
	}
	if action, control := strings.CutPrefix(name, controlPrefix); control {
		s.control(w, r, action, remote.Addr(), now)
		return
	}
	if !readMethod(w, r) {
		return
	}
	entry, found := s.assets[name]
	cookie := s.cookie(r, remote.Addr())
	if !s.visitors.serving(remote.Addr(), cookie, now) {
		if found && entry.contentType == htmlType {
			// A showing gate has a browser identity, but no visitor place.
			// Tabs in the same browser share it even if they start together.
			if cookie == "" && r.Method == http.MethodGet {
				cookie, err = s.newCookie(remote.Addr())
				if err != nil {
					http.Error(w, "Could not open reading share", http.StatusInternalServerError)
					return
				}
				s.setCookie(w, r, cookie)
			}
			writeAsset(w, r, asset{contentType: htmlType, data: s.gate})
			return
		}
		http.NotFound(w, r)
		return
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	writeAsset(w, r, entry)
}

func (s *shareHTTP) control(w http.ResponseWriter, r *http.Request, action string, address netip.Addr, now time.Time) {
	switch action {
	case "presence.js", "gate.css":
		if !readMethod(w, r) {
			return
		}
		if action == "presence.js" {
			writeAsset(w, r, asset{contentType: scriptType, data: presenceScript})
		} else {
			writeAsset(w, r, asset{contentType: "text/css; charset=utf-8", data: gateStyle})
		}
		return
	case "start", "visible", "reload", "hidden", "handoff", "close":
	default:
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if site := r.Header.Get("Sec-Fetch-Site"); r.Header.Get("Origin") != s.origin || (site != "" && site != "same-origin") {
		http.Error(w, "Reading share unavailable", http.StatusForbidden)
		return
	}
	if r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "Reading share expects JSON", http.StatusUnsupportedMediaType)
		return
	}
	if !s.visitors.rateAllowed(address, action == "start", now) {
		w.Header().Set("Retry-After", "60")
		http.Error(w, "Try again shortly", http.StatusTooManyRequests)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, requestBodySize)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var request visitRequest
	if err := dec.Decode(&request); err != nil || dec.Decode(new(any)) != io.EOF ||
		!validTab(request.Tab) || (request.Prior != "" && !validTab(request.Prior)) ||
		request.Sequence <= 0 || request.Sequence > 1000000 ||
		(request.Key != "" && (action != "start" || len(request.Key) != cookieLength)) {
		http.Error(w, "Invalid reading session request", http.StatusBadRequest)
		return
	}
	now = time.Now()
	if !s.expiry.After(now) {
		http.Error(w, "Reading share ended", http.StatusGone)
		return
	}
	cookie := s.cookie(r, address)
	if action == "start" && cookie == "" {
		var err error
		cookie, err = s.newCookie(address)
		if err != nil {
			http.Error(w, "Could not start reading", http.StatusInternalServerError)
			return
		}
	}
	cookie, err := s.visitors.change(action, address, cookie, s.invitation, request, now)
	switch {
	case errors.Is(err, errInvitation):
		http.Error(w, err.Error(), http.StatusForbidden)
	case errors.Is(err, errCapacity), errors.Is(err, errTabs):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, errNoVisit):
		http.Error(w, err.Error(), http.StatusUnauthorized)
	case err != nil:
		http.Error(w, "Could not start reading", http.StatusInternalServerError)
	default:
		if cookie != "" {
			s.setCookie(w, r, cookie)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *shareHTTP) cookie(r *http.Request, address netip.Addr) string {
	cookie, err := r.Cookie(s.cookieName)
	if err != nil || len(cookie.Value) != cookieLength {
		return ""
	}
	data, err := base64.RawURLEncoding.Strict().DecodeString(cookie.Value)
	if err != nil || len(data) != 32 || !hmac.Equal(data[16:], s.signCookie(address, data[:16])) {
		return ""
	}
	return cookie.Value
}

func (s *shareHTTP) newCookie(address netip.Addr) (string, error) {
	var data [32]byte
	if _, err := rand.Read(data[:16]); err != nil {
		return "", err
	}
	copy(data[16:], s.signCookie(address, data[:16]))
	return base64.RawURLEncoding.EncodeToString(data[:]), nil
}

func (s *shareHTTP) signCookie(address netip.Addr, nonce []byte) []byte {
	mac := hmac.New(sha256.New, s.cookieKey[:])
	_, _ = mac.Write(nonce)
	ip := address.As4()
	_, _ = mac.Write(ip[:])
	return mac.Sum(nil)[:16]
}

func (s *shareHTTP) setCookie(w http.ResponseWriter, r *http.Request, cookie string) {
	reader := &http.Cookie{ //nolint:gosec // G124: only the trusted-LAN HTTP origin requires a non-Secure session cookie.
		Name: s.cookieName, Value: cookie, Path: s.base,
		// A top-level invitation link sent through chat should preserve the
		// same browser's existing reading place. Every control POST still
		// requires the exact sharing origin.
		Secure: true, Expires: s.expiry, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	}
	// Private LAN reading uses HTTP. Keep its address-bound cookie session-only.
	// Both transports enforce the share's expiry on every request.
	if r.TLS == nil && s.origin == "http://"+s.host {
		reader.Secure = false
		reader.Expires = time.Time{}
	}
	http.SetCookie(w, reader)
}

func setHeaders(w http.ResponseWriter) {
	header := w.Header()
	header.Set("Cache-Control", "no-store")
	header.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self'; font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
	header.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), display-capture=(), payment=(), usb=()")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("X-Frame-Options", "DENY")
	header.Set("X-Robots-Tag", "noindex, nofollow")
}

func readMethod(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	w.Header().Set("Allow", "GET, HEAD")
	http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	return false
}

func writeAsset(w http.ResponseWriter, r *http.Request, entry asset) {
	w.Header().Set("Content-Type", entry.contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(entry.data)))
	if r.Method == http.MethodGet {
		_, _ = w.Write(entry.data)
	}
}

func makeGate(control string) []byte {
	return []byte(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Read this book</title>
  <link rel="stylesheet" href="` + control + `gate.css">
  <script defer src="` + control + `presence.js"></script>
</head>
<body data-share-gate>
  <main class="share-card">
    <h1 id="share-heading">Read this book</h1>
    <p id="share-status" role="status">Start reading to reserve a place.</p>
    <button id="share-start" type="button" disabled>Start reading</button>
    <noscript>Enable JavaScript to open the book.</noscript>
  </main>
</body>
</html>`)
}
