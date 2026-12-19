package server

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"regexp"

	"github.com/yeasy/mdpress/pkg/utils"
)

// previewCSP is the Content-Security-Policy of a preview response. Scripts
// come from the preview itself or, when a diagram was not drawn at build
// time, from the one pinned Mermaid URL — not from anywhere on the CDN. An
// HTML page the preview writes itself names its scripts with nonce; every
// other response keeps 'unsafe-inline', which a nonce would switch off.
// Images from other sites are allowed only on a page that has one: the
// build normally downloads remote images into data: URLs.
func previewCSP(nonce string, remoteImages bool) string {
	scripts := "'unsafe-inline'"
	if nonce != "" {
		scripts = "'nonce-" + nonce + "'"
	}
	images := "'self' data:"
	if remoteImages {
		images += " https:"
	}
	return "default-src 'self'; base-uri 'self'; connect-src 'self' http://127.0.0.1:11434; " +
		"script-src 'self' " + scripts + " " + utils.MermaidCDNURL + "; style-src 'self' 'unsafe-inline'; " +
		"img-src " + images + "; font-src 'self' data:;"
}

var (
	scriptTagPattern = regexp.MustCompile(`(?i)<script\b[^>]*>`)
	scriptSrcPattern = regexp.MustCompile(`(?i)\ssrc\s*=`)
	// remoteImagePattern finds an https image in a page: an element that
	// loads one, or a CSS url() in an inline style.
	remoteImagePattern = regexp.MustCompile(`(?is)<(?:img|source|image|video|input)\b[^>]*?\s(?:src|srcset|href|xlink:href|poster)\s*=\s*["']?[^"'>]*https://|url\(\s*["']?https://`)
)

// setPagePolicy sets the policy of an HTML page written by the preview and
// returns the page with the response's nonce on each of its inline scripts
// (a script file is admitted by its address). It must run before the
// response's header is written.
func setPagePolicy(w http.ResponseWriter, page string) string {
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	nonce := base64.StdEncoding.EncodeToString(raw[:])
	w.Header().Set("Content-Security-Policy", previewCSP(nonce, remoteImagePattern.MatchString(page)))
	return scriptTagPattern.ReplaceAllStringFunc(page, func(tag string) string {
		if scriptSrcPattern.MatchString(tag) {
			return tag
		}
		return `<script nonce="` + nonce + `"` + tag[len("<script"):]
	})
}
