package server

import (
	"context"
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/yeasy/mdpress/internal/kb"
)

//go:embed assets/knowledge.html
var knowledgeHTML string

// ServeKnowledge exposes search only. The folder is never a file server.
func ServeKnowledge(ctx context.Context, report *kb.IndexReport, out io.Writer) error {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer ln.Close()
	address := ln.Addr().String()
	srv := &http.Server{Handler: knowledgeHandler(report, address), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second}
	stop := context.AfterFunc(ctx, func() { _ = srv.Close() })
	defer stop()
	fmt.Fprintf(out, "Search your folder at http://%s/ (Ctrl+C to stop)\n", address)
	openBrowser("http://" + address + "/")
	if err := srv.Serve(ln); err != http.ErrServerClosed {
		return err
	}
	return nil
}

func knowledgeHandler(report *kb.IndexReport, address string) http.Handler {
	folder, err := filepath.Abs(report.Folder)
	if err != nil {
		folder = report.Folder
	}
	view := template.Must(template.New("kb").Parse(knowledgeHTML))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		origin := r.Header.Get("Origin")
		if r.Host != address || (origin != "" && origin != "http://"+address) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		page := struct {
			Zh                  bool
			Folder, Query       string
			Documents, Passages int
			Results             []kb.SearchResult
		}{Zh: strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "zh"), Folder: filepath.Base(folder), Documents: report.Documents, Passages: report.Passages}
		if r.Method == http.MethodPost {
			r.Body = http.MaxBytesReader(w, r.Body, 8192)
			if err := r.ParseForm(); err != nil {
				http.Error(w, "Invalid query", http.StatusBadRequest)
				return
			}
			page.Query = strings.TrimSpace(r.PostForm.Get("q"))
			if page.Query != "" {
				results, err := kb.SearchContext(r.Context(), report.Folder, page.Query, kb.SearchOptions{Limit: 30, LocalOnly: true})
				if err != nil {
					http.Error(w, "Could not search. Try a shorter query or refresh the index.", http.StatusBadRequest)
					return
				}
				page.Results = results
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = view.Execute(w, page)
	})
}
