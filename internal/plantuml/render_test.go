package plantuml

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// testKey is a fixed cache key; finishSVG derives the id namespace from it.
var testKey = strings.Repeat("a", 64)

const block = `<pre><code class="language-plantuml">Alice -&gt; Bob: Hello</code></pre>`

// fakePlantUML installs an executable named plantuml, with the given shell
// body, as the only thing on PATH, and clears PLANTUML_JAR. It returns the
// directory, which the script can use as scratch space via $FAKE_DIR.
func fakePlantUML(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake renderer is a shell script")
	}
	dir := t.TempDir()
	script := "#!/bin/sh\nFAKE_DIR=" + dir + "\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, "plantuml"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	// The script needs the basic utilities; keep /bin and /usr/bin, but put
	// the fake first and make sure no real plantuml is reachable.
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/bin"+string(os.PathListSeparator)+"/usr/bin")
	t.Setenv("PLANTUML_JAR", "")
	if p, err := exec.LookPath("plantuml"); err != nil || filepath.Dir(p) != dir {
		t.Skipf("a plantuml outside the fake dir shadows it: %v %v", p, err)
	}
	return dir
}

// noPlantUML leaves nothing that can render on PATH.
func noPlantUML(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	t.Setenv("PLANTUML_JAR", "")
}

const svgOut = `cat > "$FAKE_DIR/input.puml"
echo "$PLANTUML_SECURITY_PROFILE" > "$FAKE_DIR/profile"
echo "$@" > "$FAKE_DIR/args"
cat <<'EOF'
<?xml version="1.0" encoding="UTF-8"?><svg xmlns="http://www.w3.org/2000/svg" width="113px" height="120px" viewBox="0 0 113 120" style="width:113px;height:120px;background:#FFFFFF;" onload="alert(1)"><defs><filter id="f1"></filter></defs><script>alert(2)</script><rect filter="url(#f1)" width="10" height="10"/><a href="javascript:alert(3)"><text>Alice</text></a><foreignObject><div>x</div></foreignObject></svg>
EOF`

func TestLocalRenderInlinesSanitizedSVG(t *testing.T) {
	dir := fakePlantUML(t, svgOut)
	r := New(Options{})
	if r.Backend() != BackendLocal {
		t.Fatalf("backend = %v (%s), want local", r.Backend(), r.Reason())
	}
	out, err := r.RenderHTML(context.Background(), "<p>before</p>"+block+"<p>after</p>")
	if err != nil {
		t.Fatalf("RenderHTML: %v", err)
	}
	if !strings.HasPrefix(out, "<p>before</p><div class=\"plantuml-diagram\"><svg") || !strings.HasSuffix(out, "</svg></div><p>after</p>") {
		t.Fatalf("diagram not inlined in place: %s", out)
	}
	for _, bad := range []string{"<script", "onload", "javascript:", "foreignObject", "alert", "<?xml", "language-plantuml"} {
		if strings.Contains(out, bad) {
			t.Errorf("output still contains %q: %s", bad, out)
		}
	}
	for _, want := range []string{"max-width:100%", "height:auto", "background:#FFFFFF", `width="113px"`, "<text>Alice</text>"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q: %s", want, out)
		}
	}
	if strings.Contains(out, "width:113px") {
		t.Errorf("fixed inline width not removed: %s", out)
	}
	// ids are namespaced together with their references.
	if strings.Contains(out, `id="f1"`) || !strings.Contains(out, `-f1"`) || strings.Contains(out, "url(#f1)") {
		t.Errorf("ids not namespaced: %s", out)
	}

	input, _ := os.ReadFile(filepath.Join(dir, "input.puml"))
	if got := string(input); got != "@startuml\nAlice -> Bob: Hello\n@enduml" {
		t.Errorf("renderer input = %q, want unescaped source wrapped in @startuml/@enduml", got)
	}
	if profile, _ := os.ReadFile(filepath.Join(dir, "profile")); strings.TrimSpace(string(profile)) != "SANDBOX" {
		t.Errorf("PLANTUML_SECURITY_PROFILE = %q, want SANDBOX", profile)
	}
	if args, _ := os.ReadFile(filepath.Join(dir, "args")); !strings.Contains(string(args), "-tsvg -pipe") {
		t.Errorf("args = %q", args)
	}
}

func TestLocalRenderKeepsExplicitStartuml(t *testing.T) {
	dir := fakePlantUML(t, svgOut)
	html := `<pre><code class="language-plantuml">@startuml
!include &lt;C4/C4_Container&gt;
!include /etc/passwd
A -&gt; B
@enduml</code></pre>`
	if _, err := New(Options{}).RenderHTML(context.Background(), html); err != nil {
		t.Fatal(err)
	}
	input, _ := os.ReadFile(filepath.Join(dir, "input.puml"))
	want := "@startuml\n!include <C4/C4_Container>\n' [directive removed for security]\nA -> B\n@enduml"
	if string(input) != want {
		t.Errorf("renderer input = %q, want %q", input, want)
	}
}

func TestJarRendererUsesJavaSandboxed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake java is a shell script")
	}
	dir := t.TempDir()
	jar := filepath.Join(dir, "plantuml.jar")
	if err := os.WriteFile(jar, []byte("jar"), 0o644); err != nil {
		t.Fatal(err)
	}
	java := "#!/bin/sh\necho \"$@\" > " + dir + "/args\ncat >/dev/null\necho '<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>'\n"
	if err := os.WriteFile(filepath.Join(dir, "java"), []byte(java), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/bin"+string(os.PathListSeparator)+"/usr/bin")
	t.Setenv("PLANTUML_JAR", "/nonexistent/env.jar") // the config value wins

	r := New(Options{Jar: jar})
	if r.Backend() != BackendLocal || !strings.Contains(r.Describe(), jar) {
		t.Fatalf("backend = %v %q (%s)", r.Backend(), r.Describe(), r.Reason())
	}
	if _, err := r.RenderHTML(context.Background(), block); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	for _, want := range []string{"-DPLANTUML_SECURITY_PROFILE=SANDBOX", "-Djava.awt.headless=true", "-jar " + jar, "-tsvg -pipe"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("java args %q lack %q", args, want)
		}
	}

	if r := New(Options{Jar: filepath.Join(dir, "missing.jar")}); r.Available() || !strings.Contains(r.Reason(), "missing.jar") {
		t.Errorf("missing jar: available=%v reason=%q", r.Available(), r.Reason())
	}
}

func TestNoRendererLeavesCodeBlocks(t *testing.T) {
	noPlantUML(t)
	r := New(Options{})
	if r.Available() || r.Backend() != BackendNone {
		t.Fatalf("backend = %v, want none", r.Backend())
	}
	if r.Reason() == "" {
		t.Error("an unavailable renderer must say why")
	}
	out, err := r.RenderHTML(context.Background(), block)
	if err != nil || out != block {
		t.Fatalf("RenderHTML = %q, %v; want input unchanged", out, err)
	}
}

// The diagram source must never leave the machine unless a server is
// configured, even when no local renderer exists.
func TestServerUsedOnlyWhenConfigured(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if !strings.HasPrefix(r.URL.Path, "/svg/") {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><text>srv</text><script>x()</script></svg>`))
	}))
	defer srv.Close()

	noPlantUML(t)
	if out, _ := New(Options{}).RenderHTML(context.Background(), block); out != block || hits.Load() != 0 {
		t.Fatalf("unconfigured: contacted server %d times, out=%s", hits.Load(), out)
	}

	fakePlantUML(t, svgOut)
	if out, _ := New(Options{}).RenderHTML(context.Background(), block); !strings.Contains(out, "Alice") || hits.Load() != 0 {
		t.Fatalf("local available: contacted server %d times, out=%s", hits.Load(), out)
	}

	r := New(Options{Server: srv.URL + "/"})
	if r.Backend() != BackendServer {
		t.Fatalf("backend = %v (%s), want server", r.Backend(), r.Reason())
	}
	out, err := r.RenderHTML(context.Background(), block)
	if err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 || !strings.Contains(out, "<text>srv</text>") || strings.Contains(out, "script") {
		t.Fatalf("server render: hits=%d out=%s", hits.Load(), out)
	}
}

func TestServerRejectsUnsafeURLs(t *testing.T) {
	for _, server := range []string{"ftp://example.com", "http://10.0.0.1:8080", "http://169.254.169.254", "https://"} {
		r := New(Options{Server: server})
		if r.Available() || !strings.Contains(r.Reason(), "plantuml.server") {
			t.Errorf("%s: available=%v reason=%q", server, r.Available(), r.Reason())
		}
	}
}

// TestRefuseLoopbackServer pins that an untrusted book.yaml cannot point the
// renderer at a service on this machine, while a trusted build still can.
func TestRefuseLoopbackServer(t *testing.T) {
	for _, server := range []string{"http://localhost:8080", "http://127.0.0.1:8080", "http://[::1]:8080"} {
		if r := New(Options{Server: server, RefuseLoopbackServer: true}); r.Available() || !strings.Contains(r.Reason(), "plantuml.server") {
			t.Errorf("%s refused: available=%v reason=%q", server, r.Available(), r.Reason())
		}
		if r := New(Options{Server: server}); r.Backend() != BackendServer {
			t.Errorf("%s trusted: backend=%v reason=%q", server, r.Backend(), r.Reason())
		}
	}
}

func TestServerErrorKeepsCodeBlock(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`<svg><text>Syntax Error?</text></svg>`))
	}))
	defer srv.Close()
	out, err := New(Options{Server: srv.URL}).RenderHTML(context.Background(), block)
	if out != block {
		t.Errorf("failed diagram should stay code: %s", out)
	}
	if err == nil || !strings.Contains(err.Error(), "Syntax Error?") {
		t.Errorf("err = %v, want the server's message", err)
	}
}

func TestLocalFailureKeepsCodeBlock(t *testing.T) {
	fakePlantUML(t, "cat >/dev/null\necho 'Syntax Error? (line 2)' >&2\nexit 200")
	out, err := New(Options{}).RenderHTML(context.Background(), block+block)
	if out != block+block {
		t.Errorf("failed diagrams should stay code: %s", out)
	}
	if err == nil || !strings.Contains(err.Error(), "Syntax Error? (line 2)") || !strings.Contains(err.Error(), "diagram 2") {
		t.Errorf("err = %v", err)
	}
}

func TestMalformedOutputRejected(t *testing.T) {
	fakePlantUML(t, "cat >/dev/null\necho 'not an image'")
	out, err := New(Options{}).RenderHTML(context.Background(), block)
	if out != block || err == nil || !strings.Contains(err.Error(), "not an SVG") {
		t.Errorf("out=%s err=%v", out, err)
	}
}

func TestRenderCancellation(t *testing.T) {
	fakePlantUML(t, "cat >/dev/null\nexec sleep 30")
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	start := time.Now()
	out, err := New(Options{}).RenderHTML(ctx, block+block)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if out != block+block {
		t.Errorf("canceled render should return the input: %s", out)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("cancellation took %s", d)
	}
}

func TestDiskCacheSurvivesRenderer(t *testing.T) {
	dir := fakePlantUML(t, svgOut)
	cache := t.TempDir()
	first, err := detect(Options{CacheDir: cache}).RenderHTML(context.Background(), block)
	if err != nil {
		t.Fatal(err)
	}
	// Break the renderer: a second renderer must be served from disk. The
	// script is rewritten in place with the same size and mtime so the
	// backend identity, and therefore the cache key, is unchanged.
	script := filepath.Join(dir, "plantuml")
	info, _ := os.Stat(script)
	broken := []byte("#!/bin/sh\nexit 1\n")
	broken = append(broken, make([]byte, int(info.Size())-len(broken))...)
	for i := len("#!/bin/sh\nexit 1\n"); i < len(broken); i++ {
		broken[i] = '#'
	}
	if err := os.WriteFile(script, broken, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(script, info.ModTime(), info.ModTime())

	second, err := detect(Options{CacheDir: cache}).RenderHTML(context.Background(), block)
	if err != nil || second != first {
		t.Fatalf("disk cache miss: err=%v\nfirst=%s\nsecond=%s", err, first, second)
	}
	// A tampered entry is sanitized again on load.
	entries, _ := filepath.Glob(filepath.Join(cache, "*", "*.svg"))
	if len(entries) != 1 {
		t.Fatalf("cache entries = %v", entries)
	}
	if err := os.WriteFile(entries[0], []byte(`<svg><script>evil()</script><text>t</text></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}
	third, err := detect(Options{CacheDir: cache}).RenderHTML(context.Background(), block)
	if err != nil || strings.Contains(third, "evil") || !strings.Contains(third, "<text>t</text>") {
		t.Fatalf("tampered cache: err=%v out=%s", err, third)
	}
}

func TestConcurrentRenders(t *testing.T) {
	fakePlantUML(t, svgOut)
	r := New(Options{})
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			html := strings.Replace(block, "Hello", "Hello "+string(rune('a'+i%4)), 1)
			out, err := r.RenderHTML(context.Background(), html)
			if err == nil && !strings.Contains(out, "plantuml-diagram") {
				err = errors.New("not rendered")
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
}

func TestCountDiagrams(t *testing.T) {
	if n := CountDiagrams("<p>x</p>" + block + `<pre><code class="language-go">x</code></pre>` + block); n != 2 {
		t.Errorf("CountDiagrams = %d, want 2", n)
	}
	if n := CountDiagrams("<p>plantuml</p>"); n != 0 {
		t.Errorf("CountDiagrams = %d, want 0", n)
	}
}

func TestRewriteMarkdownBlocks(t *testing.T) {
	replace := func(code string) (string, bool) { return "IMG[" + strings.TrimSpace(code) + "]", true }
	tests := []struct{ name, in, want string }{
		{"basic", "a\n\n```plantuml\nA -> B\n```\n\nb\n", "a\n\nIMG[A -> B]\n\nb\n"},
		{"tilde and long fence", "~~~~ plantuml\nA\n~~~~\n", "IMG[A]\n"},
		{"blockquote", "> ```plantuml\n> A\n> ```\n", "> IMG[A]\n"},
		{"other language untouched", "```go\nx\n```\n", "```go\nx\n```\n"},
		{"example inside another fence", "````markdown\n```plantuml\nA\n```\n````\n", "````markdown\n```plantuml\nA\n```\n````\n"},
		{"unclosed", "```plantuml\nA\n", "IMG[A]"},
		{"CRLF", "```plantuml\r\nA\r\n```\r\nb", "IMG[A]\r\nb"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := RewriteMarkdownBlocks(tt.in, replace); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// TestRealPlantUML renders with an installed PlantUML, when there is one.
func TestRealPlantUML(t *testing.T) {
	if testing.Short() {
		t.Skip("runs a JVM")
	}
	r := detect(Options{})
	if r.Backend() != BackendLocal {
		t.Skipf("no local PlantUML (plantuml on PATH or PLANTUML_JAR): %s", r.Reason())
	}
	cases := []struct {
		name, block string
		want        []string
	}{
		{"sequence", block, []string{"Alice", "Bob"}},
		// The bundled C4 standard library and a built-in theme must still load
		// under PlantUML's SANDBOX security profile, which mdpress runs it in.
		{"c4 stdlib and theme", "<pre><code class=\"language-plantuml\">!theme plain\n" +
			"!include &lt;C4/C4_Context&gt;\n" +
			"Person(user, &quot;Reader&quot;)\n" +
			"System(sys, &quot;Bookshelf&quot;)\n" +
			"Rel(user, sys, &quot;Reads&quot;)</code></pre>", []string{"Reader", "Bookshelf", "Reads"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			out, err := r.RenderHTML(ctx, tc.block)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, `<div class="plantuml-diagram"><svg`) {
				t.Fatalf("no inline SVG: %.400s", out)
			}
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("rendered diagram lacks %q: %.400s", w, out)
				}
			}
		})
	}
}
