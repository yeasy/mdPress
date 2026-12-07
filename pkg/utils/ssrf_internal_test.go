package utils

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
)

func TestResolveNonPrivateAddr(t *testing.T) {
	ctx := context.Background()
	if _, err := resolveNonPrivateAddr(ctx, "no-port"); err == nil || !strings.Contains(err.Error(), "failed to parse address") {
		t.Errorf("malformed address: %v", err)
	}
	if _, err := resolveNonPrivateAddr(ctx, "10.1.2.3:80"); !errors.Is(err, ErrSSRFBlocked) {
		t.Errorf("private address should wrap ErrSSRFBlocked: %v", err)
	}
	if _, err := resolveNonPrivateAddr(ctx, "0.0.0.1:80"); !errors.Is(err, ErrSSRFBlocked) {
		t.Errorf("'this network' address should be blocked: %v", err)
	}
	if _, err := resolveNonPrivateAddr(ctx, "[::ffff:192.168.0.1]:80"); !errors.Is(err, ErrSSRFBlocked) {
		t.Errorf("IPv4-mapped private address should be blocked: %v", err)
	}
	got, err := resolveNonPrivateAddr(ctx, "203.0.113.7:443")
	if err != nil || got != "203.0.113.7:443" {
		t.Errorf("public literal: %q %v", got, err)
	}
	if _, err := resolveNonPrivateAddr(ctx, "nxdomain-mdpress-test.invalid:80"); err == nil || !strings.Contains(err.Error(), "dns resolution failed") {
		t.Errorf("unresolvable host: %v", err)
	}
}

func TestImageCacheFileName(t *testing.T) {
	for raw, wantPrefix := range map[string]string{
		"https://example.com/":           "image-",
		"https://example.com/a/logo.svg": "logo-",
		"https://example.com/badge":      "badge-",
	} {
		u, _ := url.Parse(raw)
		got := imageCacheFileName(u, raw)
		if !strings.HasPrefix(got, wantPrefix) {
			t.Errorf("imageCacheFileName(%q) = %q, want prefix %q", raw, got, wantPrefix)
		}
	}
	u, _ := url.Parse("https://example.com/a/logo.svg")
	if a, b := imageCacheFileName(u, "https://example.com/a/logo.svg"), imageCacheFileName(u, "https://example.com/a/logo.svg?v=2"); a == b {
		t.Error("different URLs with the same basename must not share a cache file")
	}
}

func TestParseImageURLRejectsNonHTTP(t *testing.T) {
	if _, err := parseImageURL("ftp://example.com/a.png"); err == nil {
		t.Error("ftp URL should be rejected")
	}
	if _, err := parseImageURL("http://[::1"); err == nil {
		t.Error("unparsable URL should be rejected")
	}
}

// TestCheckIPNotPrivateFailsClosed pins the address classes the SSRF guard
// refuses, and that an address it cannot parse is refused rather than allowed.
func TestCheckIPNotPrivateFailsClosed(t *testing.T) {
	for _, ip := range []string{
		"not-an-ip", "", "fe80::1%en0", "::1%lo0",
		"100.64.0.1", "100.100.100.200", "100.127.255.254",
		"64:ff9b::a00:1", "64:ff9b::7f00:1", "64:ff9b::a9fe:a9fe",
		"64:ff9b:1::1", "::ffff:100.100.100.200",
		"127.0.0.1", "10.0.0.1", "169.254.169.254", "::", "0.0.0.1",
	} {
		if err := checkIPNotPrivate(ip); !errors.Is(err, ErrSSRFBlocked) {
			t.Errorf("checkIPNotPrivate(%q) = %v, want ErrSSRFBlocked", ip, err)
		}
	}
	for _, ip := range []string{"203.0.113.7", "100.63.255.255", "100.128.0.1", "64:ff9b::cb00:7107", "2001:db8::1"} {
		if err := checkIPNotPrivate(ip); err != nil {
			t.Errorf("checkIPNotPrivate(%q) = %v, want nil", ip, err)
		}
	}
}
