// Package server provides the live preview HTTP server.
// It watches files with fsnotify and pushes reload notifications over WebSocket.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/gorilla/websocket"
	"github.com/yeasy/mdpress/internal/attachment"
	"github.com/yeasy/mdpress/internal/config"
)

// WebSocket message type constants and timing
const (
	msgTypeBuildStart     = "build-start"
	msgTypeReload         = "reload"
	msgTypeCSSUpdate      = "css-update"
	msgTypeBuildErr       = "build-error"
	shutdownTimeout       = 5 * time.Second
	debounceInterval      = 500 * time.Millisecond
	oneFileInterval       = 150 * time.Millisecond // While a single file changes; see quietTime.
	fileWatcherInterval   = 1 * time.Second
	browserOpenDelay      = 500 * time.Millisecond
	browserOpenTimeout    = 10 * time.Second
	wsReadLimit           = 4096
	wsWriteTimeout        = 10 * time.Second // Per-message write deadline.
	wsPongWait            = 60 * time.Second // Max time to wait for a pong.
	wsPingPeriod          = 54 * time.Second // Ping interval; must be < wsPongWait.
	httpReadHeaderTimeout = 10 * time.Second
	httpReadTimeout       = 30 * time.Second
	httpWriteTimeout      = 60 * time.Second
	httpIdleTimeout       = 120 * time.Second
)

// wsClient wraps a single WebSocket connection with a dedicated write lock.
type wsClient struct {
	conn    *websocket.Conn
	writeMu sync.Mutex
}

// writeMessage sends a message to the connection safely. A write deadline is
// applied so a dead or sleeping client cannot block the write indefinitely
// while holding writeMu (which would stall notifications for all clients).
func (c *wsClient) writeMessage(msgType int, data []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.conn == nil {
		return nil
	}
	if err := c.conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout)); err != nil {
		return err
	}
	return c.conn.WriteMessage(msgType, data)
}

// Close closes the underlying connection, guarding against a nil conn (the
// sentinel registered before Upgrade has no connection yet).
func (c *wsClient) Close() {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.conn != nil {
		c.conn.Close() //nolint:errcheck
	}
}

// buildWSMessage constructs a WebSocket JSON message with timestamp.
func buildWSMessage(msgType string) []byte {
	msg := struct {
		Type      string `json:"type"`
		Timestamp int64  `json:"timestamp"`
	}{Type: msgType, Timestamp: time.Now().UnixMilli()}
	data, _ := json.Marshal(msg) // only fails on unencodable types; struct is safe
	return data
}

// buildWSErrorMessage constructs a build-error WebSocket message with escaped error text.
func buildWSErrorMessage(errMsg string) ([]byte, error) {
	msg := struct {
		Type      string `json:"type"`
		Timestamp int64  `json:"timestamp"`
		Error     string `json:"error"`
	}{Type: msgTypeBuildErr, Timestamp: time.Now().UnixMilli(), Error: errMsg}
	return json.Marshal(msg)
}

// Server implements the live preview server.
type Server struct {
	// Configuration
	Host        string // Listening host or IP.
	Port        int    // Listening port.
	WatchDir    string // Source directory to watch.
	OutputDir   string // Output directory.
	AutoOpen    bool   // Whether to open the browser automatically.
	browserHost string

	// BasePath is the escaped address a book on a shelf is served below, such
	// as "/docker_practice". It is empty for a book that has the server for
	// itself. Requests reach the book's handler without it.
	BasePath string
	// shelfName is the name of the shelf the book stands on, if any. shelfKey
	// and shelfID are the names of the two in what a browser keeps.
	shelfName, shelfKey, shelfID, shelfHome string
	// beside is the shelf that is served together with the book; see StandOn.
	beside *Shelf

	// AllowedHosts lists extra Host header names (port optional) the server
	// answers to, for example a reverse-proxy or tunnel host name. Loopback
	// names and the --host address are always allowed; see hostAllowed.
	AllowedHosts []string

	// RemoteProject identifies a book whose checkout directory changes on each run.
	RemoteProject string

	// BuildFunc is provided by the caller and rebuilds the project output.
	BuildFunc func() error
	// finishPage completes the pages of a preview that is shown before all of
	// it is done; see SetFinisher.
	finishPage atomic.Pointer[PageFinisher]

	// Editor adds authoring routes to an explicitly enabled local preview.
	Editor *SourceEditor
	// ReaderAI is available for loopback previews of trusted local books.
	ReaderAI *ReaderAI

	// PublishCheck reads the saved project and reports publishing issues.
	// Configure it before starting the server to enable the local preview tool.
	PublishCheck func(context.Context) (PublishReview, error)
	// PublishedPage returns the generated URL from the last successful build.
	PublishedPage func(string) string
	// ApplyPublishFix makes the edit of a fix PublishCheck proposed, given
	// its ID and any value the author entered. An editable preview offers
	// fixes only when it is set.
	ApplyPublishFix func(ctx context.Context, id, value string) error
	// The CLI binds these to the active source of the local editable book.
	ReadOutline       func(context.Context) (*config.EditableOutline, error)
	AddOutlineChapter func(context.Context, config.AddOutlineChapterRequest) error

	// Internal state
	clients   map[*wsClient]struct{} // Connected WebSocket clients.
	clientsMu sync.RWMutex
	logger    *slog.Logger
	upgrader  websocket.Upgrader // WebSocket upgrader.

	publishCheckMu sync.Mutex

	// Debounce state for file-change rebuilds.
	debounceTimer *time.Timer
	debounceMu    sync.Mutex
	// pendingFullReload records that the current debounce window contains at
	// least one change other than a stylesheet, so the browser needs a full
	// reload rather than a CSS hot-swap. Guarded by debounceMu.
	pendingFullReload bool
	// pendingFile is the first file that changed in the window, and
	// pendingFiles is set once there is another. Guarded by debounceMu.
	pendingFile  string
	pendingFiles bool

	// watchedDirs remembers every directory added to the fsnotify watcher.
	// A removed path can no longer be stat'ed, so this is how a Remove or
	// Rename event is recognized as a directory even when its name contains
	// a dot (chapter slugs like "02_reasoning-2.4_reflexion").
	watchedDirs sync.Map // string -> struct{}

	// buildMu serializes the actual rebuild work. The debounce timer only
	// coalesces changes within its window; once a timer fires a change that
	// arrives during a slow build would schedule a second callback. Holding
	// buildMu around the whole build ensures BuildFunc (and its output-dir
	// RemoveAll/Rename swap) never runs concurrently with itself.
	buildMu sync.Mutex

	// outputMu protects the gap between parking the old output directory
	// and installing its replacement. Readers only hold it for file lookups.
	outputMu sync.RWMutex

	// lastBuildErr remembers the most recent failed rebuild so a browser that
	// connects (or refreshes) after the failure still learns about it. Without
	// it a refresh silently shows the last good build with a "Waiting for
	// changes" badge, which reads as "your edit produced nothing".
	lastBuildErr string
	buildErrMu   sync.RWMutex
}

// setLastBuildErr records (or with an empty string clears) the sticky rebuild
// failure replayed to newly connected clients.
func (s *Server) setLastBuildErr(msg string) {
	s.buildErrMu.Lock()
	s.lastBuildErr = msg
	s.buildErrMu.Unlock()
}

// LastBuildError returns the rebuild failure still in effect, or "" when the
// most recent build succeeded.
func (s *Server) LastBuildError() string {
	s.buildErrMu.RLock()
	defer s.buildErrMu.RUnlock()
	return s.lastBuildErr
}

// NewServer creates a preview server.
func NewServer(host string, port int, watchDir, outputDir string, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	browserHost := host
	if host == "" {
		host = "127.0.0.1"
		browserHost = "localhost"
	}
	return &Server{
		Host:        host,
		Port:        port,
		WatchDir:    watchDir,
		OutputDir:   outputDir,
		browserHost: browserHost,
		clients:     make(map[*wsClient]struct{}),
		logger:      logger,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				origin := r.Header.Get("Origin")
				if origin == "" {
					return true // non-browser clients
				}
				u, err := url.Parse(origin)
				if err != nil {
					return false
				}
				return strings.EqualFold(u.Host, r.Host)
			},
		},
	}
}

// Listen reserves the configured port and returns the listener.
func (s *Server) Listen() (net.Listener, error) {
	addr := net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	if err != nil {
		if isAddrInUse(err) {
			return nil, fmt.Errorf("address %s is already in use (try mdpress serve --host %s --port %d): %w", addr, s.Host, s.Port+1, err)
		}
		return nil, fmt.Errorf("failed to listen on %s: %w", addr, err)
	}
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		s.Port = tcpAddr.Port
	}
	return ln, nil
}

// ListenFrom reserves the first available port from startPort upward.
func (s *Server) ListenFrom(startPort int) (net.Listener, error) {
	for port := startPort; port <= 65535; port++ {
		s.Port = port
		ln, err := s.Listen()
		if err == nil {
			// Say so out loud. Silently moving the preview to another port
			// leaves the user staring at a stale tab on the port they expected.
			if port != startPort {
				s.logger.Warn("Port is not available, serving on the next free port instead",
					slog.Int("requested", startPort), slog.Int("port", port))
			}
			return ln, nil
		}
		if isAddrInUse(err) || isPortReserved(err) {
			continue
		}
		return nil, err
	}
	return nil, fmt.Errorf("no available port found from %d to 65535", startPort)
}

// isPortReserved reports whether Windows keeps the port for itself. Hyper-V, WSL
// and Docker reserve ranges of ports there, and binding one fails with
// WSAEACCES (10013), a number that no Unix error has.
func isPortReserved(err error) bool {
	return errors.Is(err, syscall.Errno(10013))
}

func isAddrInUse(err error) bool {
	if err == nil {
		return false
	}
	// On Unix, the underlying error is syscall.EADDRINUSE.
	if errors.Is(err, syscall.EADDRINUSE) {
		return true
	}
	// On Windows, the underlying Winsock error (WSAEADDRINUSE = 10048)
	// may not match the invented syscall.EADDRINUSE constant.
	// Fall back to string matching for cross-platform reliability.
	msg := err.Error()
	return strings.Contains(msg, "address already in use") ||
		strings.Contains(msg, "Only one usage of each socket address")
}

// Start runs the server until the context is canceled.
func (s *Server) Start(ctx context.Context) error {
	ln, err := s.Listen()
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	return s.StartWithListener(ctx, ln)
}

// StartWithListener runs the server using a pre-bound listener.
func (s *Server) StartWithListener(ctx context.Context, ln net.Listener) error {
	if ln == nil {
		return errors.New("listener is nil")
	}
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		s.Port = tcpAddr.Port
	}
	if !s.localOnly(ln) {
		s.ReaderAI = nil
		s.leaveShelf()
	}
	handler := s.handler(ctx)
	return s.run(ctx, ln, handler, func() {
		fmt.Printf("\n📖 mdpress Live Preview Server\n\n")
		s.printAddresses()
		fmt.Printf("  Watching: %s\n", s.WatchDir)
		fmt.Printf("  Output: %s\n", s.OutputDir)
		fmt.Printf("\n  File changes automatically trigger browser reloads (fsnotify + WebSocket)\n")
		fmt.Printf("  Press Ctrl+C to stop the server\n\n")
	}, func() {
		// Do not let a rebuild swap output after the caller begins cleanup.
		s.buildMu.Lock()
		defer s.buildMu.Unlock()
		if s.beside != nil {
			s.beside.close()
		}
	})
}

// localOnly reports whether only this computer can reach the listener.
func (s *Server) localOnly(ln net.Listener) bool {
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	return ok && tcpAddr.IP.IsLoopback() && len(s.AllowedHosts) == 0
}

// underBase moves the preview's own addresses in a script or a page below
// base. Every one of them begins with "/__mdpress".
func underBase(text, base string) string {
	if base == "" {
		return text
	}
	return strings.ReplaceAll(text, "/__mdpress", base+"/__mdpress")
}

// handler routes the requests of one book and starts watching its files.
func (s *Server) handler(ctx context.Context) http.Handler {
	// Create the router.
	mux := http.NewServeMux()

	// Static file server with injected live reload support. Wrap the injection
	// handler itself with securityHeaders so directly written HTML pages (which
	// bypass the inner fileServer) also carry the security headers.
	fileServer := http.FileServer(previewFiles{s})
	mux.Handle("/", securityHeaders(s.injectLiveReload(fileServer)))

	// WebSocket endpoint for reload notifications.
	mux.HandleFunc("/__mdpress_ws", s.handleWebSocket)

	if s.Editor != nil {
		// A successful editor PUT has already replaced the file atomically.
		// Only external writers need the quiet period for partial writes.
		s.Editor.onSave = func(path string) { s.scheduleRebuild(ctx, path, ".md", 0) }
		s.Editor.base = s.BasePath
		s.Editor.register(mux)
	}
	if s.ReaderAI != nil {
		s.ReaderAI.base = s.BasePath
		s.ReaderAI.register(ctx, mux)
	}
	if s.PublishCheck != nil {
		s.registerPublishCheck(mux)
	}

	if s.beside != nil {
		s.beside.ctx, s.beside.local = ctx, true
		others := s.beside.handler()
		// A tunnel to the book does not lead to the other ones.
		shelf := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !editorLocalRequest(r) {
				http.NotFound(w, r)
				return
			}
			others.ServeHTTP(w, r)
		})
		mux.Handle(besidePath, shelf)
		mux.Handle(shelfPath, shelf)
	}

	// Register every directory before the first page is served. Otherwise
	// an immediate edit in a late-registered directory is missed.
	s.startWatching(ctx)
	return mux
}

// run serves handler until the context is canceled. settle waits for work that
// must not go on after that.
func (s *Server) run(ctx context.Context, ln net.Listener, handler http.Handler, banner, settle func()) error {
	server := &http.Server{
		Addr:              ln.Addr().String(),
		Handler:           s.hostGuard(gzipResponses(handler)),
		ReadHeaderTimeout: httpReadHeaderTimeout,
		ReadTimeout:       httpReadTimeout,
		WriteTimeout:      httpWriteTimeout,
		IdleTimeout:       httpIdleTimeout,
	}

	// Graceful shutdown.
	go func() {
		<-ctx.Done()
		s.logger.Info("Shutting down server...")
		s.closeClients()

		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			s.logger.Debug("Server shutdown returned error", slog.Any("error", err))
		}
	}()

	banner()

	// Open the browser when requested, respecting context cancellation.
	if s.AutoOpen {
		go func() {
			select {
			case <-time.After(browserOpenDelay):
				openBrowser(s.browserURL())
			case <-ctx.Done():
			}
		}()
	}

	err := server.Serve(ln)
	if err != nil && errors.Is(err, http.ErrServerClosed) && ctx.Err() != nil {
		settle()
		// The reader pressed Ctrl+C; the banner promised that would stop the
		// server, so say it happened rather than dying mid-sentence.
		fmt.Printf("\n  ✓ Server stopped\n")
		return nil
	}
	if err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}

// printAddresses lists the addresses the server answers at.
func (s *Server) printAddresses() {
	fmt.Printf("  Local:   %s\n", s.browserURL())
	// When bound to a wildcard address the point is usually to preview from a
	// phone or another machine, and "localhost" is useless there.
	for _, u := range s.networkURLs() {
		fmt.Printf("  Network: %s\n", u)
	}
	fmt.Printf("  Binding: %s\n", net.JoinHostPort(s.Host, strconv.Itoa(s.Port)))
}

// firstLine trims an error to its opening line for the one-line terminal
// notice; the full text still reaches the browser overlay and the -v log.
func firstLine(msg string) string {
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		return msg[:i]
	}
	return msg
}

// snapshotClients returns a snapshot of the current client set, allowing
// callers to iterate without holding the lock. This prevents a slow client's
// writeMessage from blocking new connection registrations.
func (s *Server) snapshotClients() []*wsClient {
	s.clientsMu.RLock()
	clients := make([]*wsClient, 0, len(s.clients))
	for c := range s.clients {
		clients = append(clients, c)
	}
	s.clientsMu.RUnlock()
	return clients
}

// notifyClients sends a reload message to all connected WebSocket clients.
func (s *Server) notifyClients() {
	msg := buildWSMessage(msgTypeReload)
	for _, client := range s.snapshotClients() {
		if err := client.writeMessage(websocket.TextMessage, msg); err != nil {
			s.logger.Debug("Failed to send WebSocket message", slog.Any("error", err))
		}
	}
}

// notifyBuildStart sends a rebuild-started message to all connected WebSocket clients.
func (s *Server) notifyBuildStart() {
	msg := buildWSMessage(msgTypeBuildStart)
	for _, client := range s.snapshotClients() {
		if err := client.writeMessage(websocket.TextMessage, msg); err != nil {
			s.logger.Debug("Failed to send WebSocket message", slog.Any("error", err))
		}
	}
}

// notifyCSSUpdate sends a CSS-only update message to all connected WebSocket clients.
func (s *Server) notifyCSSUpdate() {
	msg := buildWSMessage(msgTypeCSSUpdate)
	for _, client := range s.snapshotClients() {
		if err := client.writeMessage(websocket.TextMessage, msg); err != nil {
			s.logger.Debug("Failed to send WebSocket message", slog.Any("error", err))
		}
	}
}

// notifyBuildError sends a build error message to all connected WebSocket
// clients and remembers it, so clients that connect later (a refresh, or a
// browser opened after the failure) are told about it too.
func (s *Server) notifyBuildError(errMsg string) {
	s.setLastBuildErr(errMsg)
	msg, err := buildWSErrorMessage(errMsg)
	if err != nil {
		s.logger.Error("Failed to marshal build error message", slog.Any("error", err))
		return
	}
	for _, client := range s.snapshotClients() {
		if err := client.writeMessage(websocket.TextMessage, msg); err != nil {
			s.logger.Debug("Failed to send WebSocket message", slog.Any("error", err))
		}
	}
}

// maxWSClients is the maximum number of concurrent WebSocket connections.
const maxWSClients = 100

// handleWebSocket upgrades an HTTP request to a WebSocket connection.
func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	// Reserve a slot before upgrading to prevent TOCTOU: the limit check and
	// reservation happen in one lock hold, so concurrent requests cannot all
	// pass the check and then each allocate an expensive WebSocket upgrade.
	sentinel := &wsClient{}
	s.clientsMu.Lock()
	if len(s.clients) >= maxWSClients {
		s.clientsMu.Unlock()
		http.Error(w, "too many WebSocket connections", http.StatusServiceUnavailable)
		return
	}
	s.clients[sentinel] = struct{}{}
	s.clientsMu.Unlock()

	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.clientsMu.Lock()
		delete(s.clients, sentinel)
		s.clientsMu.Unlock()
		s.logger.Error("WebSocket upgrade failed", slog.Any("error", err))
		return
	}

	// Replace the sentinel with the real client.
	client := &wsClient{conn: conn}
	s.clientsMu.Lock()
	delete(s.clients, sentinel)
	s.clients[client] = struct{}{}
	total := len(s.clients)
	s.clientsMu.Unlock()

	s.logger.Debug("WebSocket client connected", slog.Int("total", total))

	// Send the connection acknowledgment.
	if err := client.writeMessage(websocket.TextMessage, []byte("connected")); err != nil {
		s.logger.Debug("Failed to send WebSocket ack", slog.Any("error", err))
	}

	// Replay an unresolved rebuild failure. The page being loaded right now is
	// the last *successful* build, so without this the reader sees stale
	// content with no hint that their latest edit failed to compile.
	if lastErr := s.LastBuildError(); lastErr != "" {
		if msg, err := buildWSErrorMessage(lastErr); err == nil {
			if err := client.writeMessage(websocket.TextMessage, msg); err != nil {
				s.logger.Debug("Failed to replay build error", slog.Any("error", err))
			}
		}
	}

	// Keep reading to detect disconnects.
	defer func() {
		s.clientsMu.Lock()
		delete(s.clients, client)
		s.clientsMu.Unlock()
		client.Close()
		s.logger.Debug("WebSocket client disconnected")
	}()

	// Periodically ping the client so a dead/sleeping connection is detected
	// and cleaned up rather than leaking a goroutine forever. The ticker is
	// stopped when the read loop exits.
	pingDone := make(chan struct{})
	defer close(pingDone)
	go func() {
		ticker := time.NewTicker(wsPingPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-pingDone:
				return
			case <-r.Context().Done():
				client.Close()
				return
			case <-ticker.C:
				if err := client.writeMessage(websocket.PingMessage, nil); err != nil {
					// Write failed (dead client); closing the conn unblocks
					// the read loop below, which removes the client.
					client.Close()
					return
				}
			}
		}
	}()

	// Limit incoming message size — the server only reads to detect disconnects.
	conn.SetReadLimit(wsReadLimit)
	// Establish a read deadline and refresh it on every pong so a client that
	// stops responding is dropped instead of blocking the read loop forever.
	if err := conn.SetReadDeadline(time.Now().Add(wsPongWait)); err != nil {
		return
	}
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(wsPongWait))
	})
	for {
		_, _, err := conn.ReadMessage()
		if err != nil {
			return
		}
	}
}

// SwapOutput publishes a staged preview without exposing the gap between renames.
func (s *Server) SwapOutput(swap func() error) error {
	s.outputMu.Lock()
	defer s.outputMu.Unlock()
	return swap()
}

// PageFinisher completes a page, given by its path in the site.
type PageFinisher func(page, html string) string

// SetFinisher has every page completed before it is served. nil ends that.
// Call it together with SwapOutput for a site that needs none.
func (s *Server) SetFinisher(finish PageFinisher) {
	if finish == nil {
		s.finishPage.Store(nil)
		return
	}
	s.finishPage.Store(&finish)
}

// Rebuild builds the site again although nothing changed in the book. Open
// pages are not told: they look the same.
func (s *Server) Rebuild(ctx context.Context) error {
	s.buildMu.Lock()
	defer s.buildMu.Unlock()
	if s.BuildFunc == nil || ctx.Err() != nil {
		return ctx.Err()
	}
	return s.BuildFunc()
}

const maxHTMLSize = 20 * 1024 * 1024 // 20 MB

type previewFiles struct{ *Server }

func (p previewFiles) Open(name string) (http.File, error) {
	p.outputMu.RLock()
	defer p.outputMu.RUnlock()
	// Open under the current output root on every request. A successful
	// preview swap replaces that directory, so a cached root would go stale.
	rel := strings.TrimPrefix(name, "/")
	if rel == "" {
		rel = "."
	}
	local, err := filepath.Localize(rel)
	if err != nil {
		return nil, fs.ErrPermission
	}
	root, err := os.OpenRoot(p.OutputDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	// Keep directory requests working, but never wait on a named pipe.
	info, err := root.Stat(local)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return nil, fs.ErrPermission
	}
	return root.Open(local)
}

// injectLiveReload injects live-reload JavaScript into HTML responses.
func (s *Server) injectLiveReload(next http.Handler) http.Handler {
	reloadScript := s.liveReloadScript()
	// Ports are reused across books. Give a local reader the same opaque
	// project identifier across restarts, without putting a path in the site.
	project := s.RemoteProject
	if project == "" {
		project = s.WatchDir
		if real, err := filepath.EvalSymlinks(project); err == nil {
			project = real
		}
	}
	projectID := revision([]byte(project))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Proxy non-HTML requests directly. Missing *page* URLs are the one
		// exception: a mistyped link such as /chapter-3 carries no .html
		// suffix, and letting the file server answer it produced Go's bare
		// "404 page not found" instead of the site's own 404 page.
		if !strings.HasSuffix(r.URL.Path, ".html") && r.URL.Path != "/" && !strings.HasSuffix(r.URL.Path, "/") {
			if isPageRequest(r.URL.Path) && !s.outputPathExists(r.URL.Path) {
				s.serveNotFound(w, r, reloadScript)
				return
			}
			next.ServeHTTP(w, r)
			return
		}

		// For HTML responses, inject the reload script.
		path := r.URL.Path
		if path == "/" || strings.HasSuffix(path, "/") {
			path += "index.html"
		}

		// Taken before the page is: a build may replace both at any time, and
		// a finished page does not mind.
		finish := s.finishPage.Load()
		f, openErr := (previewFiles{s}).Open(path)
		if openErr != nil {
			if !errors.Is(openErr, fs.ErrNotExist) {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
			if r.URL.Path != "/" && isPageRequest(r.URL.Path) {
				s.serveNotFound(w, r, reloadScript)
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		info, statErr := f.Stat()
		if statErr != nil || info.IsDir() {
			f.Close() //nolint:errcheck
			next.ServeHTTP(w, r)
			return
		}
		if info.Size() > maxHTMLSize {
			f.Close() //nolint:errcheck
			s.logger.Warn("HTML file too large for live reload injection", slog.String("path", r.URL.Path), slog.Int64("size", info.Size()))
			next.ServeHTTP(w, r)
			return
		}
		content, err := io.ReadAll(io.LimitReader(f, maxHTMLSize+1))
		f.Close() //nolint:errcheck
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}

		html := string(content)
		if finish != nil {
			html = (*finish)(strings.TrimPrefix(path, "/"), html)
		}
		// Inject the reload script before </body>.
		scripts := reloadScript
		local := editorLocalRequest(r)
		localChapter := local && editorChapterMarker.Match(content)
		if localChapter {
			attrs := `data-reader-project="` + projectID + `" `
			if s.ReaderAI != nil {
				attrs += "data-mdpress-reader-cloud "
				scripts += underBase(readerCloudAssets, s.BasePath)
			}
			html = strings.Replace(html, "<html ", "<html "+attrs, 1)
		}
		if s.Editor != nil && local {
			var chapter bool
			html, chapter = s.Editor.markPage(html)
			if chapter {
				scripts += underBase(editorAssets(), s.BasePath)
			}
		}
		if s.PublishCheck != nil && localChapter {
			scripts += underBase(publishCheckAssets, s.BasePath)
		}
		if s.shelfName != "" && (s.beside == nil || editorLocalRequest(r)) {
			html = s.markShelf(html)
			if editorChapterMarker.Match(content) {
				scripts += s.shelfPlaceScript()
			}
		}
		injected := setPagePolicy(w, strings.Replace(html, "</body>", scripts+"</body>", 1))
		renewReadingChoices(w, r)

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		if _, err := w.Write([]byte(injected)); err != nil {
			s.logger.Debug("Failed to write HTTP response", slog.Any("error", err))
		}
	})
}

// readingChoices are the cookies in which the pages of a book keep how a
// reader likes to read. Cookies are shared by all ports, and so by all books
// previewed on this computer. See keepChoice in site.js.
var readingChoices = []string{"mdpress-theme", "mdpress-spacing", "mdpress-text-size", "mdpress-pages", "mdpress-line-numbers", "mdpress-sidebar-width"}

var readingChoiceValue = regexp.MustCompile(`^[a-z0-9]{1,16}$`)

// renewReadingChoices keeps the choices for another year when a page is
// opened. Browsers may give a cookie set by a script only a week. A page that
// is fetched ahead of its reading is left alone: its answer could arrive after
// a new choice and undo it.
func renewReadingChoices(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Sec-Fetch-Mode") != "navigate" || strings.Contains(r.Header.Get("Sec-Purpose"), "prefetch") || !isLoopbackName(splitRequestHost(r.Host)) {
		return
	}
	for _, name := range readingChoices {
		if c, err := r.Cookie(name); err == nil && readingChoiceValue.MatchString(c.Value) {
			// The page's script reads and changes it, over plain HTTP.
			http.SetCookie(w, &http.Cookie{Name: name, Value: c.Value, Path: "/", MaxAge: 365 * 24 * 60 * 60, SameSite: http.SameSiteLaxMode}) //nolint:gosec // a display setting, not a secret
		}
	}
}

// staticAssetExts are the extensions whose requests keep the file server's own
// response. Everything else counts as a page request, because a chapter slug
// like "02_reasoning-2.4_reflexion" ends in a dot-suffix that is not an
// extension at all and must still reach the site's 404 page.
var staticAssetExts = map[string]struct{}{
	".css": {}, ".js": {}, ".mjs": {}, ".map": {}, ".json": {}, ".xml": {},
	".txt": {}, ".md": {}, ".csv": {}, ".wasm": {},
	".png": {}, ".jpg": {}, ".jpeg": {}, ".gif": {}, ".svg": {}, ".webp": {},
	".avif": {}, ".ico": {}, ".bmp": {},
	".woff": {}, ".woff2": {}, ".ttf": {}, ".otf": {}, ".eot": {},
	".pdf": {}, ".epub": {}, ".zip": {}, ".gz": {},
	".mp3": {}, ".mp4": {}, ".webm": {}, ".ogg": {}, ".wav": {},
}

// isPageRequest reports whether a URL path is asking for a readable page
// rather than a static asset.
func isPageRequest(urlPath string) bool {
	ext := strings.ToLower(filepath.Ext(urlPath))
	if ext == "" || ext == ".html" || ext == ".htm" {
		return true
	}
	_, isAsset := staticAssetExts[ext]
	return !isAsset
}

// outputPathExists applies the same confinement as the file server.
func (s *Server) outputPathExists(urlPath string) bool {
	f, err := (previewFiles{s}).Open(urlPath)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// serveNotFound answers with the site's generated 404.html and a real 404
// status. The server used to 302 unknown pages back to /, which made a broken
// link look like a working one and meant the 404 page mdpress generates was
// never reachable during preview. A plain-text body is used when the output
// directory has no 404.html (for example a partially built site).
func (s *Server) serveNotFound(w http.ResponseWriter, r *http.Request, reloadScript string) {
	s.logger.Debug("Page not found", slog.String("path", r.URL.Path))
	f, err := (previewFiles{s}).Open("404.html")
	var body []byte
	if err == nil {
		body, err = io.ReadAll(io.LimitReader(f, maxHTMLSize+1))
		_ = f.Close()
	}
	if err != nil || len(body) > maxHTMLSize {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusNotFound)
		if _, err := io.WriteString(w, "404 page not found\n"); err != nil {
			s.logger.Debug("Failed to write 404 response", slog.Any("error", err))
		}
		return
	}
	// Inject live reload so the tab recovers on its own once the missing page
	// is created and the rebuild fires.
	html := strings.Replace(string(body), "</body>", reloadScript+"</body>", 1)
	if s.BasePath != "" {
		html = strings.Replace(html, `id="notfound-home" href="/`, `id="notfound-home" href="`+s.BasePath+`/`, 1)
	}
	page := setPagePolicy(w, html)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusNotFound)
	if _, err := w.Write([]byte(page)); err != nil {
		s.logger.Debug("Failed to write 404 response", slog.Any("error", err))
	}
}

// securityHeaders wraps an http.Handler to set security headers on all responses.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", previewCSP("", false))
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) browserURL() string {
	host := s.Host
	if s.browserHost != "" {
		host = s.browserHost
	}
	switch host {
	case "", "0.0.0.0", "::", "[::]":
		host = "localhost"
	}
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	return fmt.Sprintf("http://%s:%d", host, s.Port)
}

// networkURLs returns preview URLs reachable from other machines. It is empty
// unless the server binds a wildcard address, because a loopback binding is by
// definition not reachable from anywhere else.
func (s *Server) networkURLs() []string {
	switch s.Host {
	case "", "0.0.0.0", "::", "[::]":
	default:
		return nil
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		s.logger.Debug("Failed to enumerate interface addresses", slog.Any("error", err))
		return nil
	}
	var urls []string
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok {
			continue
		}
		// IPv4 only: an IPv6 literal in a browser address bar is more friction
		// than help, and every LAN that can reach the host has an IPv4 route.
		ip := ipNet.IP.To4()
		if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			continue
		}
		urls = append(urls, fmt.Sprintf("http://%s:%d", ip.String(), s.Port))
	}
	return urls
}

// stopDebounceTimer cancels any pending debounce timer. The caller must hold
// s.debounceMu.
func (s *Server) stopDebounceTimer() {
	if s.debounceTimer != nil {
		s.debounceTimer.Stop()
		s.debounceTimer = nil
	}
}

// debouncedRebuild resets the debounce timer and schedules a rebuild after
// quietTime. triggerFile is the file that changed (used for logging).
// ext is the lowercased file extension of the trigger (e.g. ".css", ".md", or
// "" for a directory). Only when every change in the window is a stylesheet is
// a CSS-only update sent; any other change makes it a full page reload.
func (s *Server) debouncedRebuild(ctx context.Context, triggerFile, ext string) {
	s.scheduleRebuild(ctx, triggerFile, ext, s.quietTime(triggerFile))
}

// quietTime is how long nothing may change before a rebuild. Somebody who saves
// a chapter is waiting for the page. A checkout or a sync touches many files,
// and an editor may take a file away before it puts the new one there: those
// get more time, or the preview shows a book that is half changed.
func (s *Server) quietTime(file string) time.Duration {
	s.debounceMu.Lock()
	defer s.debounceMu.Unlock()
	if s.debounceTimer == nil {
		s.pendingFile, s.pendingFiles = file, false
	} else if s.pendingFile != file {
		s.pendingFiles = true
	}
	if info, err := os.Stat(file); s.pendingFiles || err != nil || !info.Mode().IsRegular() {
		return debounceInterval
	}
	return oneFileInterval
}

func (s *Server) scheduleRebuild(ctx context.Context, triggerFile, ext string, delay time.Duration) {
	s.debounceMu.Lock()
	defer s.debounceMu.Unlock()

	// A non-CSS change escalates the window to a full reload, and nothing
	// later in the window de-escalates it. An explicit flag is needed because
	// directory events carry an empty extension, which the previous "last
	// extension" bookkeeping also used to mean "nothing pending".
	if ext != ".css" {
		s.pendingFullReload = true
	}

	// An editor save can join a pending batch but must not interrupt
	// an external writer's quiet period.
	if delay == 0 && s.debounceTimer != nil {
		return
	}
	s.stopDebounceTimer()
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		s.buildMu.Lock()
		defer s.buildMu.Unlock()
		// Snapshot and reset the batched extension at fire time under the
		// debounce mutex, so escalations that arrived during the window are
		// honored and the next cycle starts clean even on build failure.
		s.debounceMu.Lock()
		// Stop cannot revoke a callback already waiting for a slow build.
		if s.debounceTimer != timer || ctx.Err() != nil {
			s.debounceMu.Unlock()
			return
		}
		s.debounceTimer = nil
		fullReload := s.pendingFullReload
		s.pendingFullReload = false
		s.debounceMu.Unlock()

		s.logger.Info("File change detected, rebuilding...", slog.String("trigger", filepath.Base(triggerFile)))
		s.notifyBuildStart()
		rebuildStart := time.Now()
		if s.BuildFunc != nil {
			if err := s.BuildFunc(); err != nil {
				// One human sentence at every verbosity: the writer is looking
				// at the editor, not the terminal, and a silent failure reads
				// as a stuck reload. slog keeps the machine detail.
				fmt.Printf("  ✗ Rebuild failed (%s): %s\n", filepath.Base(triggerFile), firstLine(err.Error()))
				// Debug, not Error: the failure already reached the terminal
				// above and the browser overlay below, and the raw key=value
				// line printed as a duplicate right under the styled one.
				s.logger.Debug("Rebuild failed", slog.Any("error", err))
				s.notifyBuildError(err.Error())
				return
			}
		}
		// A successful editing session used to be terminal-silent from the
		// banner onward; one line per rebuild matches the build command's tone.
		fmt.Printf("  ↻ %s changed — rebuilt in %s\n", filepath.Base(triggerFile), time.Since(rebuildStart).Round(time.Millisecond))
		s.logger.Info("Build completed, notifying browser to reload")
		s.setLastBuildErr("")
		if fullReload {
			s.notifyClients()
		} else {
			s.notifyCSSUpdate()
		}
	})
	s.debounceTimer = timer
}

// isIgnoredDirName reports whether a single directory name should be excluded
// from file watching. Besides the usual dependency/hidden directories, it
// covers every generated-output name mdpress itself produces: the default
// _book output, the _book.old atomic-swap backup, mdpress-serve-*.tmp staging
// directories (created by the serve rebuild swap in cmd/serve.go), *_site
// directories, and _output. Watching any of these would make a rebuild
// re-trigger the watcher and loop forever.
func isIgnoredDirName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch name {
	case "node_modules", "vendor", "_book", "_book.old", "_output":
		return true
	}
	if strings.HasSuffix(name, "_site") {
		return true
	}
	// Temp staging dirs from the serve atomic swap: os.MkdirTemp(dir, "mdpress-serve-*.tmp").
	if strings.HasPrefix(name, "mdpress-serve-") && strings.HasSuffix(name, ".tmp") {
		return true
	}
	return false
}

// isIgnoredPath reports whether path should be excluded from file watching.
// It applies isIgnoredDirName to every path component below the watch root
// and additionally ignores anything inside the resolved output directory or
// its atomic-swap backup (<output>.old), so a custom --output location is
// never watched regardless of its name.
func (s *Server) isIgnoredPath(path string) bool {
	// Check path components by name. When the path lies under the watch
	// root, only the components below the root are checked so a watch root
	// that itself lives inside a dot-directory is not ignored wholesale.
	checkPath := path
	if s.WatchDir != "" {
		if rel, err := filepath.Rel(s.WatchDir, path); err == nil {
			if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				// Outside the watch root: fall back to the base name only.
				checkPath = filepath.Base(path)
			} else {
				checkPath = rel
			}
		} else {
			checkPath = filepath.Base(path)
		}
	}
	parts := strings.Split(filepath.ToSlash(checkPath), "/")
	for i, name := range parts {
		// GitBook stores public files in .gitbook/assets. Watch its parent to
		// discover assets created later, and skip every other child.
		if name == ".gitbook" && (i+1 == len(parts) || parts[i+1] == "assets") {
			continue
		}
		if isIgnoredDirName(name) {
			return true
		}
	}

	// Absolute-path comparison against the output directory and its swap
	// backup, which may carry any name when set via --output.
	if s.OutputDir == "" {
		return false
	}
	absPath, errPath := filepath.Abs(path)
	absOut, errOut := filepath.Abs(s.OutputDir)
	if errPath != nil || errOut != nil {
		return false
	}
	// If the output directory contains (or equals) the watch root, the prefix
	// rule would ignore every watched file — e.g. an --output pointing at a
	// parent of the project, or the OS temp root on systems where the project
	// itself lives under it. Fall back to name-based filtering only.
	if s.WatchDir != "" {
		if absWatch, err := filepath.Abs(s.WatchDir); err == nil {
			sep := string(filepath.Separator)
			if absWatch == absOut || strings.HasPrefix(absWatch+sep, absOut+sep) {
				return false
			}
		}
	}
	for _, ignored := range []string{absOut, absOut + ".old"} {
		if absPath == ignored || strings.HasPrefix(absPath, ignored+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// isWatchedExtension reports whether ext is a file extension we monitor for changes.
func isWatchedExtension(ext string) bool {
	switch ext {
	case ".md", ".markdown", ".yaml", ".yml", ".css":
		return true
	// book.json is the GitBook-compatible configuration the loader reads
	// alongside book.yaml, SUMMARY.md, GLOSSARY.md and LANGS.md.
	case ".json":
		return true
	// Images are part of the content: replacing a screenshot while the preview
	// is open should refresh it, not require a manual restart.
	case ".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp", ".avif", ".ico":
		return true
	default:
		return attachment.SupportsExtension(ext)
	}
}

// isRelevantRemoval reports whether a Remove or Rename event for path should
// rebuild. Renaming or deleting a chapter directory produces exactly one such
// event, on the directory's own (usually extensionless) name, and the files
// inside it never report individually; filtering by extension dropped it and
// the moved chapter kept being served from its old location.
func (s *Server) isRelevantRemoval(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == "" || isWatchedExtension(ext) {
		return true
	}
	_, wasDir := s.watchedDirs.Load(path)
	return wasDir
}

// addWatchDirRecursive walks root and adds every non-skipped directory
// (including root itself) to the watcher, so that a newly created directory
// tree is monitored recursively. Skipped directories are pruned.
func (s *Server) addWatchDirRecursive(watcher *fsnotify.Watcher, root string) {
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			s.logger.Warn("failed to access path during watch setup", slog.String("path", path), slog.Any("error", err))
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if s.isIgnoredPath(path) {
			return filepath.SkipDir
		}
		if addErr := watcher.Add(path); addErr != nil {
			s.logger.Warn("failed to watch directory", slog.String("path", path), slog.Any("error", addErr))
			return nil
		}
		s.watchedDirs.Store(path, struct{}{})
		return nil
	}); err != nil {
		s.logger.Warn("failed to walk directory during watch setup", slog.String("root", root), slog.Any("error", err))
	}
}

func (s *Server) startWatching(ctx context.Context) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		s.logger.Error("Failed to create fsnotify watcher, falling back to polling", slog.Any("error", err))
		s.startPolling(ctx)
		return
	}
	s.addWatchDirRecursive(watcher, s.WatchDir)
	s.logger.Info("fsnotify watcher started", slog.String("dir", s.WatchDir))
	go s.watchFilesWithFsnotify(ctx, watcher)
}

func (s *Server) watchFilesWithFsnotify(ctx context.Context, watcher *fsnotify.Watcher) {
	defer watcher.Close() //nolint:errcheck

	// Stop any pending debounce timer when the watcher exits to prevent
	// the callback from firing after the server has begun shutting down.
	defer func() {
		s.debounceMu.Lock()
		s.stopDebounceTimer()
		s.debounceMu.Unlock()
	}()

	for {
		select {
		case <-ctx.Done():
			return

		case event, ok := <-watcher.Events:
			if !ok {
				return
			}
			// Drop events for ignored paths FIRST, before any other handling.
			// The serve rebuild swap creates _book.old and mdpress-serve-*.tmp
			// directories inside the watched root; reacting to those (e.g. by
			// watching or rebuilding) would make every rebuild re-trigger the
			// watcher in an infinite loop.
			if s.isIgnoredPath(event.Name) || s.Editor.savedRevision(event.Name) {
				continue
			}
			// Handle newly created directories BEFORE the extension filter:
			// a Create event for a directory has an empty extension and would
			// otherwise be dropped, leaving nested files unwatched. Add the
			// new dir (and any pre-existing children) to the watcher and walk
			// it to register nested subdirectories, then trigger a rebuild
			// since files may already exist inside it.
			if event.Op&fsnotify.Create != 0 {
				if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
					s.addWatchDirRecursive(watcher, event.Name)
					s.logger.Debug("Added new directory to watcher", slog.String("dir", event.Name))
					// Files may already exist inside the new directory; rebuild.
					ext := strings.ToLower(filepath.Ext(event.Name))
					s.debouncedRebuild(ctx, event.Name, ext)
					continue
				}
			}

			ext := strings.ToLower(filepath.Ext(event.Name))

			// React to removals and renames too: deleting or moving a chapter
			// (or the directory holding it) must rebuild, otherwise the old
			// page keeps being served and the sidebar keeps listing it. (The
			// polling fallback already detects deletions.)
			if event.Op&(fsnotify.Remove|fsnotify.Rename) != 0 {
				if !s.isRelevantRemoval(event.Name) {
					continue
				}
				s.watchedDirs.Delete(event.Name)
				s.logger.Debug("Detected removal", slog.String("path", event.Name), slog.String("op", event.Op.String()))
				// A vanished path may have been a directory of chapters;
				// always reload the page fully.
				s.debouncedRebuild(ctx, event.Name, "")
				continue
			}

			// Otherwise only rebuild on source and asset files.
			if !isWatchedExtension(ext) {
				continue
			}
			if event.Op&(fsnotify.Write|fsnotify.Create) == 0 {
				continue
			}

			s.logger.Debug("Detected file change", slog.String("file", event.Name), slog.String("op", event.Op.String()))
			s.debouncedRebuild(ctx, event.Name, ext)

		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			s.logger.Error("fsnotify error", slog.Any("error", err))
		}
	}
}

// The polling fallback also needs a baseline before clients can start editing.
func (s *Server) startPolling(ctx context.Context) {
	lastModTimes := make(map[string]time.Time)
	s.scanModTimes(lastModTimes)
	go s.watchFilesPolling(ctx, lastModTimes)
}

func (s *Server) watchFilesPolling(ctx context.Context, lastModTimes map[string]time.Time) {
	ticker := time.NewTicker(fileWatcherInterval)
	defer ticker.Stop()

	// Stop any pending debounce timer when the watcher exits to prevent
	// the callback from firing after the server has begun shutting down.
	defer func() {
		s.debounceMu.Lock()
		s.stopDebounceTimer()
		s.debounceMu.Unlock()
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			changed, changedFile := s.checkForChanges(lastModTimes)
			if changed {
				ext := strings.ToLower(filepath.Ext(changedFile))
				// Others may have changed with it.
				s.scheduleRebuild(ctx, changedFile, ext, debounceInterval)
			}
		}
	}
}

// scanModTimes records file modification times.
func (s *Server) scanModTimes(modTimes map[string]time.Time) {
	if err := filepath.WalkDir(s.WatchDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if s.isIgnoredPath(path) {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if isWatchedExtension(ext) && !s.isIgnoredPath(path) {
			info, err := d.Info()
			if err != nil {
				return nil
			}
			modTimes[path] = info.ModTime()
		}
		return nil
	}); err != nil {
		s.logger.Debug("Failed to scan modification times", slog.Any("error", err))
	}
}

// checkForChanges reports whether any watched files changed.
func (s *Server) checkForChanges(modTimes map[string]time.Time) (bool, string) {
	changedFile := ""
	// A stylesheet update only refreshes CSS in the browser. Prefer a full
	// reload when the same poll also sees a chapter or an attachment change.
	recordChange := func(path string) {
		if s.Editor.savedRevision(path) {
			return
		}
		if changedFile == "" || strings.EqualFold(filepath.Ext(changedFile), ".css") {
			changedFile = path
		}
	}
	newModTimes := make(map[string]time.Time)

	if err := filepath.WalkDir(s.WatchDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if s.isIgnoredPath(path) {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if isWatchedExtension(ext) && !s.isIgnoredPath(path) {
			info, err := d.Info()
			if err != nil {
				return nil
			}
			newModTimes[path] = info.ModTime()
			if prevTime, ok := modTimes[path]; !ok || !prevTime.Equal(info.ModTime()) {
				recordChange(path)
			}
		}
		return nil
	}); err != nil {
		s.logger.Debug("Failed to walk watch directory", slog.Any("error", err))
	}

	// Detect deleted files.
	for path := range modTimes {
		if _, ok := newModTimes[path]; !ok {
			recordChange(path)
		}
	}

	// Refresh the modification time map.
	for path, t := range newModTimes {
		modTimes[path] = t
	}
	for path := range modTimes {
		if _, ok := newModTimes[path]; !ok {
			delete(modTimes, path)
		}
	}

	return changedFile != "", changedFile
}

// openBrowser opens the default browser. Only http/https URLs are allowed.
func openBrowser(rawURL string) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return
	}

	var cmd string
	var args []string

	switch runtime.GOOS {
	case "darwin":
		cmd = "open"
		args = []string{rawURL}
	case "linux":
		cmd = "xdg-open"
		args = []string{rawURL}
	case "windows":
		cmd = "rundll32"
		args = []string{"url.dll,FileProtocolHandler", rawURL}
	default:
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), browserOpenTimeout)
	c := exec.CommandContext(ctx, cmd, args...)
	if err := c.Start(); err != nil {
		cancel()
		return
	}
	// Collect exit status in background to prevent zombie processes.
	go func() {
		defer cancel()
		c.Wait() //nolint:errcheck
	}()
}
