// Package plantuml renders ```plantuml code blocks to inline SVG at build time.
//
// Rendering is private by default: diagrams are drawn by a local PlantUML
// installation (the `plantuml` command, or plantuml.jar run with Java), so the
// diagram source never leaves the machine. A PlantUML server is used only when
// the book configures one explicitly (plantuml.server in book.yaml), because
// sending the source to a third-party service such as plantuml.com discloses
// it. When neither is available, blocks stay code blocks and the caller says
// so once per book.
//
// Every diagram is cleaned with the shared SVG sanitizer before it is inlined,
// so a compromised server or renderer cannot inject script into the book.
// Rendered diagrams are cached in memory for the life of the process and, when
// a cache directory is given, on disk across builds.
package plantuml

import (
	"bytes"
	"compress/flate"
	"context"
	"errors"
	"fmt"
	"io"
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
	"time"

	"github.com/yeasy/mdpress/pkg/utils"
)

const (
	// maxResponseSize limits a rendered diagram (server response or local
	// stdout) to 10 MB to prevent memory exhaustion.
	maxResponseSize = 10 * 1024 * 1024
	// maxErrorBodySize caps how much of an error response body is reported.
	maxErrorBodySize = 1024
	// maxStderrSize caps captured stderr from local PlantUML to 1 MB.
	maxStderrSize = 1024 * 1024
	// maxErrorDetail caps the renderer output quoted in an error message.
	maxErrorDetail = 300
	// plantumlHTTPTimeout is the timeout for HTTP requests to a PlantUML server.
	plantumlHTTPTimeout = 30 * time.Second
	// localPlantumlTimeout caps one local PlantUML run so a pathological
	// diagram cannot hang a build whose context has no deadline.
	localPlantumlTimeout = 120 * time.Second
	// localWaitDelay bounds how long Wait blocks on the child's output pipes
	// after it was killed, in case a grandchild (the JVM a wrapper script
	// started) still holds them open.
	localWaitDelay = 5 * time.Second
	// maxMemoryEntries bounds the in-process cache; it is dropped wholesale
	// when exceeded, which only costs a disk-cache read or a re-render.
	maxMemoryEntries = 2048
	// cacheVersion invalidates cached diagrams when post-processing changes.
	cacheVersion = "plantuml-v1"
)

// Backend identifies how a Renderer draws diagrams.
type Backend int

const (
	// BackendNone means no renderer is available; diagrams stay code blocks.
	BackendNone Backend = iota
	// BackendLocal runs a local PlantUML installation.
	BackendLocal
	// BackendServer sends the diagram source to a configured PlantUML server.
	BackendServer
)

// InstallHint tells the user how to get diagrams rendered. It is shared by
// build, validate and doctor so all three say the same thing.
const InstallHint = "install PlantUML (brew install plantuml, apt install plantuml, " +
	"or download plantuml.jar and set plantuml.jar in book.yaml or PLANTUML_JAR) and rebuild; " +
	"or set plantuml.server to a PlantUML server you trust, which receives the diagram source"

// Options configures renderer discovery.
type Options struct {
	// Server is the base URL of a PlantUML server, e.g.
	// "http://localhost:8080". Empty (the default) disables remote rendering
	// entirely. When set, it takes precedence over a local installation.
	Server string
	// Jar is the path to plantuml.jar, run with `java -jar`. Empty falls back
	// to the PLANTUML_JAR environment variable, then to `plantuml` on PATH.
	Jar string
	// CacheDir is where rendered diagrams are kept between builds. Empty
	// disables the disk cache.
	CacheDir string
	// RefuseLoopbackServer rejects a Server on this machine. A loopback server
	// is exempt from the SSRF checks so a trusted local build can use the
	// PlantUML Docker image; an untrusted book.yaml must not reach local
	// services that way.
	RefuseLoopbackServer bool
}

// Renderer converts PlantUML blocks to SVG. It is safe for concurrent use.
type Renderer struct {
	backend  Backend
	describe string // human-readable description of the backend
	reason   string // why the backend is BackendNone

	// Local backend: the command and the arguments that precede the
	// rendering flags.
	command string
	args    []string

	// Server backend.
	serverURL  string
	httpClient *http.Client

	// identity distinguishes renderers whose output may differ; it is part
	// of every cache key.
	identity string
	cacheDir string

	mem      sync.Map // cache key -> rendered <div class="plantuml-diagram">
	memCount atomic.Int64
}

// shared holds one Renderer per backend identity so the in-memory cache
// survives across the builds of a long-running `mdpress serve`.
var shared sync.Map // identity+cacheDir -> *Renderer

// localSlots bounds how many local PlantUML processes run at once. Each one is
// a JVM; the chapter pipeline's parallel workers would otherwise start up to
// eight at a time, and more when several languages build concurrently.
var localSlots = make(chan struct{}, max(1, min(4, runtime.NumCPU())))

// New discovers a renderer for opts. It never fails: when nothing can render,
// it returns a Renderer whose Backend is BackendNone and whose Reason says why.
// Renderers with the same backend are shared, so their caches are reused.
func New(opts Options) *Renderer {
	r := detect(opts)
	if r.backend == BackendNone {
		return r
	}
	key := r.identity + "\x00" + r.cacheDir
	if existing, ok := shared.Load(key); ok {
		if er, ok := existing.(*Renderer); ok {
			return er
		}
	}
	actual, _ := shared.LoadOrStore(key, r)
	if ar, ok := actual.(*Renderer); ok {
		return ar
	}
	return r
}

func detect(opts Options) *Renderer {
	r := &Renderer{cacheDir: opts.CacheDir}
	if server := strings.TrimSpace(opts.Server); server != "" {
		if err := r.configureServer(server, opts.RefuseLoopbackServer); err != nil {
			return &Renderer{reason: fmt.Sprintf("plantuml.server %q cannot be used: %v", server, err)}
		}
		return r
	}
	if err := r.configureLocal(opts.Jar); err != nil {
		return &Renderer{reason: err.Error()}
	}
	return r
}

// configureServer sets up the server backend after validating the URL.
func (r *Renderer) configureServer(server string, refuseLoopback bool) error {
	u, err := url.Parse(strings.TrimSuffix(server, "/"))
	if err != nil {
		return fmt.Errorf("malformed URL: %w", err)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return fmt.Errorf("scheme %q not allowed; use http or https", u.Scheme)
	}
	if u.Host == "" {
		return errors.New("URL has no host")
	}
	client := &http.Client{Timeout: plantumlHTTPTimeout}
	if refuseLoopback && isLoopbackHost(u.Hostname()) {
		return errors.New("a server on this machine is only used for a local project")
	}
	if isLoopbackHost(u.Hostname()) {
		// A server on this machine (e.g. the plantuml/plantuml-server Docker
		// image) is the private way to use a server; allow it, but never
		// follow a redirect that could lead elsewhere.
		client.Transport = &http.Transport{Proxy: nil}
		client.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
	} else {
		// Anything else must be a public address, checked again at dial
		// time (DNS rebinding) and on every redirect.
		if err := utils.CheckURLNotPrivate(u); err != nil {
			return err
		}
		client.Transport = utils.SSRFSafeTransport()
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) >= utils.MaxHTTPRedirects {
				return errors.New("too many redirects")
			}
			return utils.CheckURLNotPrivate(req.URL)
		}
	}
	r.backend = BackendServer
	r.serverURL = u.String()
	r.httpClient = client
	r.describe = "PlantUML server " + r.serverURL
	r.identity = "server:" + r.serverURL
	return nil
}

// isLoopbackHost reports whether host names this machine.
func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// configureLocal finds a local PlantUML installation. Detection order:
//  1. jar (plantuml.jar in book.yaml), run with java
//  2. the PLANTUML_JAR environment variable, run with java
//  3. `plantuml` on PATH
func (r *Renderer) configureLocal(jar string) error {
	source := "plantuml.jar"
	if jar == "" {
		jar = strings.TrimSpace(os.Getenv("PLANTUML_JAR"))
		source = "PLANTUML_JAR"
	}
	if jar != "" {
		info, err := os.Stat(jar)
		if err != nil || info.IsDir() {
			return fmt.Errorf("%s points to %q, which is not a file", source, jar)
		}
		javaPath, err := exec.LookPath("java")
		if err != nil {
			return fmt.Errorf("%s is set but java is not on PATH", source)
		}
		r.backend = BackendLocal
		r.command = javaPath
		// headless keeps the JVM from creating a Dock icon or needing a
		// display; the SANDBOX profile denies file and network access.
		r.args = []string{"-Djava.awt.headless=true", "-DPLANTUML_SECURITY_PROFILE=SANDBOX", "-jar", jar}
		r.describe = "plantuml.jar (" + jar + ")"
		r.identity = "jar:" + fileIdentity(jar)
		return nil
	}
	path, err := exec.LookPath("plantuml")
	if err != nil {
		return errors.New("no PlantUML renderer found (no plantuml command on PATH, plantuml.jar or PLANTUML_JAR)")
	}
	r.backend = BackendLocal
	r.command = path
	r.describe = "plantuml (" + path + ")"
	r.identity = "cmd:" + fileIdentity(path)
	return nil
}

// fileIdentity names a file by its resolved path, size and modification time,
// so upgrading PlantUML (a new versioned Homebrew path, a replaced jar)
// invalidates cached diagrams.
func fileIdentity(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	info, err := os.Stat(path)
	if err != nil {
		return path
	}
	return path + ":" + strconv.FormatInt(info.Size(), 10) + ":" + strconv.FormatInt(info.ModTime().UnixNano(), 10)
}

// Backend reports how this renderer draws diagrams.
func (r *Renderer) Backend() Backend { return r.backend }

// Available reports whether diagrams can be rendered.
func (r *Renderer) Available() bool { return r.backend != BackendNone }

// Describe names the backend, e.g. "plantuml (/opt/homebrew/bin/plantuml)".
func (r *Renderer) Describe() string { return r.describe }

// Reason explains why no renderer is available ("" when one is).
func (r *Renderer) Reason() string { return r.reason }

// plantumlPattern matches <pre><code class="language-plantuml">...</code></pre>,
// the shape the Markdown parser gives a ```plantuml fence.
var plantumlPattern = regexp.MustCompile(
	`<pre[^>]*><code[^>]*class="[^"]*language-plantuml[^"]*"[^>]*>([\s\S]*?)</code></pre>`)

// CountDiagrams returns the number of PlantUML blocks in chapter HTML.
func CountDiagrams(html string) int {
	if !strings.Contains(html, "language-plantuml") {
		return 0
	}
	return len(plantumlPattern.FindAllStringIndex(html, -1))
}

// RenderHTML replaces each PlantUML block in html with its rendered diagram,
// wrapped in <div class="plantuml-diagram">. A block that fails to render is
// left as code and its error is included in the returned error (a join of one
// error per failed block). If ctx is canceled, rendering stops and ctx's error
// is returned on its own.
func (r *Renderer) RenderHTML(ctx context.Context, html string) (string, error) {
	if r.backend == BackendNone || CountDiagrams(html) == 0 {
		return html, nil
	}
	matches := plantumlPattern.FindAllStringSubmatchIndex(html, -1)
	var b strings.Builder
	b.Grow(len(html))
	var errs []error
	last := 0
	for i, m := range matches {
		if err := ctx.Err(); err != nil {
			return html, err
		}
		b.WriteString(html[last:m[0]])
		last = m[1]
		code := strings.TrimSpace(unescapeHTML(stripTags(html[m[2]:m[3]])))
		rendered, err := r.render(ctx, code)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return html, ctxErr
			}
			errs = append(errs, fmt.Errorf("diagram %d: %w", i+1, err))
			b.WriteString(html[m[0]:m[1]])
			continue
		}
		b.WriteString(rendered)
	}
	b.WriteString(html[last:])
	return b.String(), errors.Join(errs...)
}

// RenderSVG renders one diagram and returns the sanitized <svg> element.
func (r *Renderer) RenderSVG(ctx context.Context, code string) (string, error) {
	if r.backend == BackendNone {
		return "", errors.New(r.reason)
	}
	_, svg, err := r.renderParts(ctx, strings.TrimSpace(code))
	return svg, err
}

// render returns the wrapped diagram HTML for code.
func (r *Renderer) render(ctx context.Context, code string) (string, error) {
	wrapped, _, err := r.renderParts(ctx, code)
	return wrapped, err
}

// renderParts renders code through the memory cache, the disk cache and the
// backend, returning the wrapped HTML and the bare SVG.
func (r *Renderer) renderParts(ctx context.Context, code string) (wrapped, svg string, err error) {
	source := prepareSource(code)
	key := utils.StableHash(cacheVersion, r.identity, source)
	if cached, ok := r.mem.Load(key); ok {
		if s, ok := cached.(string); ok {
			return wrapDiagram(s), s, nil
		}
	}

	raw, fromDisk := r.loadDisk(key)
	if !fromDisk {
		raw, err = r.renderBackend(ctx, source)
		if err != nil {
			return "", "", err
		}
	}
	svg, err = finishSVG(raw, key)
	if err != nil {
		return "", "", err
	}
	if !fromDisk {
		r.storeDisk(key, raw)
	}
	if r.memCount.Add(1) > maxMemoryEntries {
		r.mem.Clear()
		r.memCount.Store(1)
	}
	r.mem.Store(key, svg)
	return wrapDiagram(svg), svg, nil
}

func wrapDiagram(svg string) string {
	return `<div class="plantuml-diagram">` + svg + `</div>`
}

// prepareSource neutralizes dangerous directives and adds the @startuml /
// @enduml markers PlantUML's -pipe mode needs when the author left them out
// (as GitLab, MkDocs and most Markdown renderers allow).
func prepareSource(code string) string {
	code = sanitizePlantUMLCode(code)
	for line := range strings.SplitSeq(code, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "@start") {
			return code
		}
	}
	return "@startuml\n" + code + "\n@enduml"
}

func (r *Renderer) renderBackend(ctx context.Context, source string) (string, error) {
	if r.backend == BackendServer {
		return r.renderServer(ctx, source)
	}
	return r.renderLocal(ctx, source)
}

// cachePath returns the disk cache file for key, or "" without a cache.
func (r *Renderer) cachePath(key string) string {
	if r.cacheDir == "" {
		return ""
	}
	return filepath.Join(r.cacheDir, key[:2], key+".svg")
}

// loadDisk reads a cached rendering. Entries are sanitized again on load, so
// a tampered cache cannot inject script.
func (r *Renderer) loadDisk(key string) (string, bool) {
	path := r.cachePath(key)
	if path == "" {
		return "", false
	}
	sweepOnce(r.cacheDir)
	data, err := utils.ReadFile(path)
	if err != nil {
		return "", false
	}
	now := time.Now()
	_ = os.Chtimes(path, now, now) // keep recently used entries out of the sweep
	return string(data), true
}

func (r *Renderer) storeDisk(key, raw string) {
	path := r.cachePath(key)
	if path == "" {
		return
	}
	if err := utils.EnsureDir(filepath.Dir(path)); err != nil {
		return
	}
	_ = utils.WriteFileAtomic(path, []byte(raw), 0o644)
}

// cacheMaxAge is how long an unused disk cache entry is kept.
const cacheMaxAge = 30 * 24 * time.Hour

var sweptDirs sync.Map // cache dir -> struct{}

// sweepOnce deletes disk cache entries unused for cacheMaxAge, at most once
// per directory per process. Best-effort: errors are ignored.
func sweepOnce(dir string) {
	if _, done := sweptDirs.LoadOrStore(dir, struct{}{}); done {
		return
	}
	cutoff := time.Now().Add(-cacheMaxAge)
	shards, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, shard := range shards {
		if !shard.IsDir() {
			continue
		}
		shardDir := filepath.Join(dir, shard.Name())
		files, err := os.ReadDir(shardDir)
		if err != nil {
			continue
		}
		for _, f := range files {
			if info, err := f.Info(); err == nil && !info.IsDir() && info.ModTime().Before(cutoff) {
				_ = os.Remove(filepath.Join(shardDir, f.Name()))
			}
		}
	}
}

// renderServer renders PlantUML using the configured server.
func (r *Renderer) renderServer(ctx context.Context, code string) (string, error) {
	encoded, err := encodeForServer(code)
	if err != nil {
		return "", fmt.Errorf("failed to encode plantuml code: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.serverURL+"/svg/"+encoded, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create request for plantuml diagram: %w", err)
	}
	resp, err := r.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to fetch plantuml diagram: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck

	if resp.StatusCode != http.StatusOK {
		var errBuf bytes.Buffer
		_, _ = io.Copy(&errBuf, io.LimitReader(resp.Body, maxErrorBodySize))
		// PlantUML servers answer a syntax error with status 400 and an SVG
		// picture of the error; quote its text rather than markup.
		if msg := diagramErrorText(errBuf.String()); msg != "" {
			return "", fmt.Errorf("plantuml server returned status %d: %s", resp.StatusCode, msg)
		}
		return "", fmt.Errorf("plantuml server returned status %d", resp.StatusCode)
	}

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, io.LimitReader(resp.Body, maxResponseSize+1)); err != nil {
		return "", fmt.Errorf("failed to read plantuml response: %w", err)
	}
	if buf.Len() > maxResponseSize {
		return "", fmt.Errorf("plantuml response exceeds maximum size (%d bytes)", maxResponseSize)
	}
	return buf.String(), nil
}

// renderLocal renders PlantUML with the local installation.
func (r *Renderer) renderLocal(ctx context.Context, code string) (string, error) {
	select {
	case localSlots <- struct{}{}:
		defer func() { <-localSlots }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	// Bound each run even if the caller passes context.Background().
	runCtx, cancel := context.WithTimeout(ctx, localPlantumlTimeout)
	defer cancel()

	args := append(append([]string{}, r.args...), "-tsvg", "-pipe", "-charset", "UTF-8")
	cmd := exec.CommandContext(runCtx, r.command, args...)
	cmd.WaitDelay = localWaitDelay
	cmd.Stdin = strings.NewReader(code)
	// PlantUML's own sandbox: no local file or network access from a diagram
	// (the java -jar path also passes it as a system property).
	cmd.Env = append(os.Environ(), "PLANTUML_SECURITY_PROFILE=SANDBOX")

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &utils.LimitedWriter{W: &stdout, N: maxResponseSize}
	cmd.Stderr = &utils.LimitedWriter{W: &stderr, N: maxStderrSize}

	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		if runCtx.Err() != nil {
			return "", fmt.Errorf("plantuml timed out after %s", localPlantumlTimeout)
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = diagramErrorText(stdout.String())
		}
		if msg != "" {
			return "", fmt.Errorf("plantuml failed: %s", truncate(msg, maxErrorDetail))
		}
		return "", fmt.Errorf("plantuml failed: %w", err)
	}
	if stdout.Len() == 0 {
		return "", errors.New("plantuml produced no output")
	}
	return stdout.String(), nil
}

// diagramErrorText extracts readable text from an error diagram PlantUML drew
// instead of the requested one.
func diagramErrorText(out string) string {
	if !strings.Contains(out, "<svg") {
		return truncate(strings.TrimSpace(out), maxErrorDetail)
	}
	var parts []string
	for _, m := range svgTextPattern.FindAllStringSubmatch(out, -1) {
		if t := strings.TrimSpace(unescapeHTML(m[1])); t != "" {
			parts = append(parts, t)
		}
	}
	return truncate(strings.Join(parts, " "), maxErrorDetail)
}

var svgTextPattern = regexp.MustCompile(`<text[^>]*>([^<]*)</text>`)

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

func utf8RuneStart(b byte) bool { return b&0xC0 != 0x80 }

// sanitizePlantUMLCode neutralizes PlantUML directives that could read local
// files, fetch remote resources or leak environment variables. The standard
// library (`!include <C4/C4_Container>`) and built-in themes (`!theme plain`)
// ship inside PlantUML itself and stay allowed.
func sanitizePlantUMLCode(code string) string {
	lines := strings.Split(code, "\n")
	var sb strings.Builder
	sb.Grow(len(code))
	for i, line := range lines {
		lower := strings.ToLower(strings.TrimSpace(line))
		if isDangerousPlantUMLDirective(lower) {
			sb.WriteString("' [directive removed for security]")
		} else {
			sb.WriteString(line)
		}
		if i < len(lines)-1 {
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

// stdlibIncludePattern matches `!include <path>` naming a standard-library
// file bundled with PlantUML (e.g. <C4/C4_Container>, <awslib/AWSCommon>).
var stdlibIncludePattern = regexp.MustCompile(`^!include\s+<[a-z0-9_./-]+>$`)

// builtinThemePattern matches `!theme name` without a `from` location.
var builtinThemePattern = regexp.MustCompile(`^!theme\s+[a-z0-9_-]+$`)

// isDangerousPlantUMLDirective reports whether the lowercased, trimmed line
// is a preprocessor directive that could access the filesystem, network, or
// environment.
func isDangerousPlantUMLDirective(lower string) bool {
	if stdlibIncludePattern.MatchString(lower) && !strings.Contains(lower, "..") {
		return false
	}
	if builtinThemePattern.MatchString(lower) {
		return false
	}
	// File inclusion and imports
	if strings.HasPrefix(lower, "!include") || strings.HasPrefix(lower, "!import") {
		return true
	}
	// Macro definitions (can reference external resources)
	if strings.HasPrefix(lower, "!define") {
		return true
	}
	// Theme loading from a file or URL
	if strings.HasPrefix(lower, "!theme") {
		return true
	}
	// Pragma directives (can alter security behavior)
	if strings.HasPrefix(lower, "!pragma") {
		return true
	}
	// Function/procedure definitions (can call dangerous built-ins or
	// construct dynamic include paths via string concatenation)
	if strings.HasPrefix(lower, "!function") || strings.HasPrefix(lower, "!procedure") ||
		strings.HasPrefix(lower, "!unquoted") || strings.HasPrefix(lower, "!log") ||
		strings.HasPrefix(lower, "!local") {
		return true
	}
	// Sub-part directives (used with !include to selectively include file parts)
	if strings.HasPrefix(lower, "!startsub") || strings.HasPrefix(lower, "!endsub") {
		return true
	}
	// Built-in functions that leak filesystem or environment info
	if strings.Contains(lower, "%load_json") || strings.Contains(lower, "%getenv") ||
		strings.Contains(lower, "%filename") || strings.Contains(lower, "%dirpath") ||
		strings.Contains(lower, "%file_exists") || strings.Contains(lower, "%fileexists") {
		return true
	}
	// Allow safe control-flow directives that do not access the filesystem,
	// network, or environment. These are checked before the catch-all below
	// so that legitimate conditional/loop syntax is preserved.
	safeControlFlow := []string{
		"!if", "!ifdef", "!ifndef", "!elseif", "!else", "!endif",
		"!while", "!endwhile", "!foreach", "!endfor", "!endforeach",
		"!return", "!assert",
		"!endfunction", "!endprocedure",
	}
	for _, safe := range safeControlFlow {
		if lower == safe || strings.HasPrefix(lower, safe+" ") || strings.HasPrefix(lower, safe+"\t") {
			return false
		}
	}
	// Catch-all: block unknown preprocessor directives (future-proofing)
	if len(lower) > 1 && lower[0] == '!' && lower[1] >= 'a' && lower[1] <= 'z' {
		return true
	}
	return false
}

// encodeForServer encodes PlantUML code for the server URL: raw deflate (no
// zlib header) followed by PlantUML's own base64 alphabet (0-9 A-Z a-z - _).
func encodeForServer(code string) (string, error) {
	var buf bytes.Buffer
	w, err := flate.NewWriter(&buf, flate.BestCompression)
	if err != nil {
		return "", err
	}
	if _, err := w.Write([]byte(code)); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}

	compressed := buf.Bytes()
	var sb strings.Builder
	for i := 0; i < len(compressed); i += 3 {
		switch {
		case i+2 < len(compressed):
			sb.WriteByte(plantumlEncode6bit(compressed[i] >> 2))
			sb.WriteByte(plantumlEncode6bit(((compressed[i] & 0x3) << 4) | (compressed[i+1] >> 4)))
			sb.WriteByte(plantumlEncode6bit(((compressed[i+1] & 0xF) << 2) | (compressed[i+2] >> 6)))
			sb.WriteByte(plantumlEncode6bit(compressed[i+2] & 0x3F))
		case i+1 < len(compressed):
			sb.WriteByte(plantumlEncode6bit(compressed[i] >> 2))
			sb.WriteByte(plantumlEncode6bit(((compressed[i] & 0x3) << 4) | (compressed[i+1] >> 4)))
			sb.WriteByte(plantumlEncode6bit((compressed[i+1] & 0xF) << 2))
		default:
			sb.WriteByte(plantumlEncode6bit(compressed[i] >> 2))
			sb.WriteByte(plantumlEncode6bit((compressed[i] & 0x3) << 4))
		}
	}
	return sb.String(), nil
}

// plantumlEncode6bit maps a 6-bit value to the PlantUML base64 alphabet.
func plantumlEncode6bit(b byte) byte {
	b &= 0x3F
	switch {
	case b < 10:
		return '0' + b
	case b < 36:
		return 'A' + b - 10
	case b < 62:
		return 'a' + b - 36
	case b == 62:
		return '-'
	default:
		return '_'
	}
}

// tagPattern matches an HTML tag; used to drop any highlighting spans a code
// block may carry around its text.
var tagPattern = regexp.MustCompile(`<[^>]*>`)

func stripTags(s string) string {
	if !strings.Contains(s, "<") {
		return s
	}
	return tagPattern.ReplaceAllString(s, "")
}

// unescapeHTML reverses the entity escaping of code block text. &amp; is
// processed last so "&amp;lt;" becomes "&lt;", not "<".
func unescapeHTML(s string) string {
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	s = strings.ReplaceAll(s, "&quot;", `"`)
	s = strings.ReplaceAll(s, "&#39;", "'")
	s = strings.ReplaceAll(s, "&#34;", `"`)
	s = strings.ReplaceAll(s, "&amp;", "&")
	return s
}
