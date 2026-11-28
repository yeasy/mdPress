package server

import (
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
)

// isWildcardHost reports whether host is an "all interfaces" bind address.
func isWildcardHost(host string) bool {
	switch host {
	case "", "0.0.0.0", "::", "[::]":
		return true
	}
	return false
}

// splitRequestHost returns the lower-cased host name from a Host header
// value, without port, IPv6 brackets or a trailing dot.
func splitRequestHost(hostport string) string {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	return strings.TrimSuffix(strings.ToLower(host), ".")
}

// isLoopbackName reports whether host always refers to this machine's
// loopback interface: localhost, *.localhost (RFC 6761, resolved to
// loopback by browsers without DNS) and loopback IP literals.
func isLoopbackName(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// hostAllowed reports whether a request's Host header names this server.
//
// A page on any web site can make the victim's browser talk to a loopback
// server by pointing its own domain's DNS at 127.0.0.1 (DNS rebinding). The
// browser then treats the preview as same-origin with the attacker's page,
// and the Origin==Host comparison on the WebSocket cannot tell the difference
// either. What the attacker cannot forge is the Host header, which carries
// the attacker's domain, so only names that genuinely denote this server are
// accepted:
//
//   - always: localhost, *.localhost and loopback IP literals;
//   - bound to an explicit host (--host 192.168.1.5 or --host mybox.lan): that
//     host as well;
//   - bound to all interfaces (--host 0.0.0.0): any IP literal (the LAN
//     addresses printed in the banner) and this machine's host name, with and
//     without ".local";
//   - anything listed in Server.AllowedHosts.
func (s *Server) hostAllowed(hostport string) bool {
	host := splitRequestHost(hostport)
	if host == "" {
		return false
	}
	if isLoopbackName(host) {
		return true
	}
	for _, allowed := range s.AllowedHosts {
		if host == splitRequestHost(allowed) {
			return true
		}
	}
	bind := splitRequestHost(s.Host)
	if isWildcardHost(s.Host) {
		if net.ParseIP(host) != nil {
			return true
		}
		if name, err := os.Hostname(); err == nil && name != "" {
			name = strings.ToLower(strings.TrimSuffix(name, "."))
			short, _, _ := strings.Cut(name, ".")
			switch host {
			case name, short, short + ".local", name + ".local":
				return true
			}
		}
		return false
	}
	if host == bind || host == splitRequestHost(s.browserHost) {
		return true
	}
	return false
}

// hostGuard rejects requests whose Host header does not name this server
// (see hostAllowed) with 403 and an explanation, before any other handler —
// pages, assets and the live-reload WebSocket alike — sees them.
func (s *Server) hostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.hostAllowed(r.Host) {
			next.ServeHTTP(w, r)
			return
		}
		s.logger.Warn("Rejected request with unexpected Host header (possible DNS rebinding)",
			slog.String("host", r.Host), slog.String("path", r.URL.Path))
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusForbidden)
		_, _ = fmt.Fprintf(w, "403 Forbidden: the mdpress preview server does not answer to host %q.\n\n"+
			"To protect against DNS-rebinding attacks it only accepts requests addressed to\n"+
			"localhost, 127.0.0.1 or [::1], or to the address given with --host.\n\n"+
			"Open %s instead. To preview from another device on your network,\n"+
			"restart with `mdpress serve --host 0.0.0.0` and use one of the Network URLs it prints.\n"+
			"If you reach the preview through a tunnel or reverse proxy you control, restart with\n"+
			"`mdpress serve --allowed-host %s`.\n",
			r.Host, s.browserURL(), splitRequestHost(r.Host))
	})
}
