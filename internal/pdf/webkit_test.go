package pdf

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/toc"
	"github.com/yeasy/mdpress/internal/webkit"
)

// fakeWebKitEnv makes the test binary act as the Mac app's WebKit helper (see
// TestMain): it loads pages over HTTP, answers the waits, and "prints" a
// fixed three-page document with a report like the real helper's.
const fakeWebKitEnv = "MDPRESS_TEST_FAKE_WEBKIT_HELPER"

// fakeWebKitLog names a file the fake helper appends each loaded document
// and print job to, for the test to inspect.
const fakeWebKitLog = "MDPRESS_TEST_FAKE_WEBKIT_LOG"

func TestMain(m *testing.M) {
	if os.Getenv(fakeWebKitEnv) == "1" {
		runFakeWebKitHelper()
		return
	}
	os.Exit(m.Run())
}

func runFakeWebKitHelper() {
	logFile, _ := os.OpenFile(os.Getenv(fakeWebKitLog), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	record := func(kind, text string) {
		data, _ := json.Marshal(map[string]string{"kind": kind, "text": text, "args": strings.Join(os.Args[1:], " ")})
		_, _ = logFile.Write(append(data, '\n'))
	}
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 64<<20)
	reply := func(v map[string]any) {
		data, _ := json.Marshal(v)
		_, _ = os.Stdout.Write(append(data, '\n'))
	}
	for scanner.Scan() {
		var req struct {
			JS    string          `json:"js"`
			Load  string          `json:"load"`
			Print json.RawMessage `json:"print"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			reply(map[string]any{"exception": "bad request"})
			continue
		}
		switch {
		case req.Load != "":
			resp, err := http.Get(req.Load) //nolint:gosec,noctx // the test's own local document server
			if err != nil {
				reply(map[string]any{"exception": err.Error()})
				continue
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			record("load", string(body))
			reply(map[string]any{"result": ""})
		case req.JS == mermaidWaitJS:
			reply(map[string]any{"result": "none"})
		case strings.Contains(req.JS, "document.fonts.ready"):
			reply(map[string]any{"result": "ok"})
		case req.Print != nil:
			var job webKitJob
			_ = json.Unmarshal(req.Print, &job)
			record("print", string(req.Print))
			if os.Getenv("MDPRESS_TEST_FAIL_REPRINT") == "1" && filepath.Base(job.Output) == "pass-2.pdf" {
				reply(map[string]any{"exception": "reprint failed"})
				continue
			}
			_ = os.WriteFile(job.Output, threePagePDF(), 0o600)
			report, _ := json.Marshal(webKitReport{
				Pages:     map[string]int{"chapter-one": 2, "chapter-two": 3},
				PageCount: 3,
				Outline:   [][]any{{"Chapter One", 1, 2, 56, 790}, {"Chapter Two", 1, 3, 56, 790}},
			})
			reply(map[string]any{"result": string(report)})
		default:
			reply(map[string]any{"exception": "ReferenceError: unexpected request"})
		}
	}
}

type fakeWebKitEvent struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
	Args string `json:"args"`
}

func useFakeWebKit(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "helper.log")
	t.Setenv(webkit.HelperEnv, exe)
	t.Setenv(EngineEnv, "webkit")
	t.Setenv(fakeWebKitEnv, "1")
	t.Setenv(fakeWebKitLog, logPath)
	return logPath
}

func readFakeWebKitLog(t *testing.T, path string) []fakeWebKitEvent {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // the test's own temporary file
	if err != nil {
		t.Fatal(err)
	}
	var events []fakeWebKitEvent
	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		var event fakeWebKitEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		events = append(events, event)
	}
	return events
}

func TestGenerateWithWebKitFillsContentsAndBookmarks(t *testing.T) {
	logPath := useFakeWebKit(t)
	out := filepath.Join(t.TempDir(), "book.pdf")
	g := NewGenerator(
		WithTOCPageCache(false),
		WithHeaderFooter(true),
		WithFooterTemplate("<span class='pageNumber'></span>"),
		WithCoverPage(true),
		WithMetadata(DocumentMetadata{Title: "WebKit Book"}),
	)
	doc := `<html><head><title>t</title></head><body><nav class="toc">` +
		`<a href="#chapter-one">One <span class="toc-pageno" ` + toc.PageSlotAttr + `="chapter-one"></span></a>` +
		`<a href="#chapter-two">Two <span class="toc-pageno" ` + toc.PageSlotAttr + `="chapter-two"></span></a>` +
		`</nav><h1 id="chapter-one">One</h1><h1 id="chapter-two">Two</h1></body></html>`
	if err := g.Generate(context.Background(), doc, out); err != nil {
		t.Fatalf("Generate: %v", err)
	}

	events := readFakeWebKitLog(t, logPath)
	var loads, prints []fakeWebKitEvent
	for _, event := range events {
		switch event.Kind {
		case "load":
			loads = append(loads, event)
		case "print":
			prints = append(prints, event)
		}
	}
	if len(loads) != 2 || len(prints) != 2 {
		t.Fatalf("the contents need a second print with their page numbers: %d loads, %d prints", len(loads), len(prints))
	}
	if !strings.Contains(loads[1].Text, `="chapter-one">2</span>`) || !strings.Contains(loads[1].Text, `="chapter-two">3</span>`) {
		t.Fatalf("the second print must carry the page numbers the first reported:\n%s", loads[1].Text)
	}
	if !strings.Contains(prints[0].Args, "--network allow") || !strings.Contains(prints[0].Args, "--print-backgrounds") {
		t.Errorf("helper arguments = %q", prints[0].Args)
	}
	var job webKitJob
	if err := json.Unmarshal([]byte(prints[0].Text), &job); err != nil {
		t.Fatal(err)
	}
	if !job.HeaderFooter || !job.SkipFirstHeaderFooter || job.Footer != "<span class='pageNumber'></span>" || !job.Outline {
		t.Errorf("print job = %+v", job)
	}
	if job.PaperWidth < 595 || job.PaperWidth > 596 || job.PaperHeight < 841 || job.PaperHeight > 842 {
		t.Errorf("A4 paper must be 595 x 842 points, got %v x %v", job.PaperWidth, job.PaperHeight)
	}

	data, err := os.ReadFile(out) //nolint:gosec // the test's own output
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "/Title (Chapter One)") || !strings.Contains(string(data), "/Outlines") {
		t.Error("the PDF must carry the bookmarks the helper reported")
	}
	if values := readInfoValues(t, data); values["Title"] != "WebKit Book" {
		t.Errorf("metadata Title = %q", values["Title"])
	}
}

func TestGenerateWithWebKitIsolatesTheNetwork(t *testing.T) {
	logPath := useFakeWebKit(t)
	g := NewGenerator(WithTOCPageCache(false), WithNetworkIsolation(), WithPrintBackground(false))
	if err := g.Generate(context.Background(), "<html><body><p>hi</p></body></html>", filepath.Join(t.TempDir(), "x.pdf")); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	events := readFakeWebKitLog(t, logPath)
	if len(events) == 0 || !strings.HasPrefix(events[0].Args, "--network http://127.0.0.1:") || strings.Contains(events[0].Args, "backgrounds") {
		t.Fatalf("an isolated book may load only from its own server, got %q", events[0].Args)
	}
}

func TestWebKitHelperChoice(t *testing.T) {
	t.Setenv(webkit.HelperEnv, "/opt/mdpress-webkit")
	g := NewGenerator()
	t.Setenv(EngineEnv, "chrome")
	if path := g.webKitHelper(); path != "" {
		t.Errorf("chrome must print in Chrome, got %q", path)
	}
	t.Setenv(EngineEnv, "webkit")
	if path := g.webKitHelper(); path != "/opt/mdpress-webkit" {
		t.Errorf("webkit must print with the helper, got %q", path)
	}
	t.Setenv(EngineEnv, "")
	t.Setenv("MDPRESS_CHROME_PATH", filepath.Join(t.TempDir(), "no-chrome"))
	if _, err := resolveChromiumPath(); err == nil {
		t.Skip("a Chrome is installed where the search looks regardless of MDPRESS_CHROME_PATH")
	}
	if path := g.webKitHelper(); path != "/opt/mdpress-webkit" {
		t.Errorf("without Chrome the helper prints, got %q", path)
	}
	if err := CheckPDFEngineAvailable(); err != nil {
		t.Errorf("the helper makes PDFs printable: %v", err)
	}
	t.Setenv(webkit.HelperEnv, "off")
	if path := g.webKitHelper(); path != "" {
		t.Errorf("with the helper off nothing prints in WebKit, got %q", path)
	}
}

// TestWebKitPrintsWhatChromeCannot: a Chrome that fails must not leave the
// Mac app without a PDF, unless Chrome was asked for by name.
func TestWebKitPrintsWhatChromeCannot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as a stand-in for Chrome")
	}
	useFakeWebKit(t)
	chrome := filepath.Join(t.TempDir(), "broken-chrome")
	if err := os.WriteFile(chrome, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil { //nolint:gosec // must be executable
		t.Fatal(err)
	}
	t.Setenv("MDPRESS_CHROME_PATH", chrome)
	t.Setenv("MDPRESS_CACHE_DIR", t.TempDir())
	doc := tocDocument(t, []toc.TOCEntry{{Level: 1, Title: "One", ID: "chapter-one"}})

	t.Setenv(EngineEnv, "")
	out := filepath.Join(t.TempDir(), "book.pdf")
	if err := NewGenerator().Generate(t.Context(), doc, out); err != nil {
		t.Fatalf("WebKit should have printed the book: %v", err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Error(err)
	}

	t.Setenv(EngineEnv, "chrome")
	if err := NewGenerator().Generate(t.Context(), doc, filepath.Join(t.TempDir(), "book.pdf")); err == nil {
		t.Error("with the engine set to chrome, its failure must be reported")
	}
	t.Setenv(EngineEnv, "")
	if path := webKitFallback(errors.New("content area is empty")); path != "" {
		t.Errorf("margins that leave no room fail in any engine, got %q", path)
	}
}

func TestWebKitFailedReprintPreservesPriorPDF(t *testing.T) {
	useFakeWebKit(t)
	t.Setenv("MDPRESS_TEST_FAIL_REPRINT", "1")
	t.Setenv("MDPRESS_CACHE_DIR", t.TempDir())
	g := NewGenerator()
	out := filepath.Join(t.TempDir(), "book.pdf")
	if err := os.WriteFile(out, []byte("previous PDF"), 0o600); err != nil {
		t.Fatal(err)
	}
	cachePath := g.tocPageCachePath(out)
	saveTOCPages(cachePath, map[string]int{"chapter-one": 3})
	doc := tocDocument(t, []toc.TOCEntry{{Level: 1, Title: "One", ID: "chapter-one"}})
	if err := g.Generate(t.Context(), doc, out); err == nil {
		t.Error("should reject the first pass with a stale page number")
	}
	if data, err := os.ReadFile(out); err != nil || string(data) != "previous PDF" {
		t.Errorf("failed reprint replaced the previous PDF: %v", err)
	}
	if pages := loadTOCPages(cachePath); pages["chapter-one"] != 3 {
		t.Errorf("failed reprint updated the saved page numbers: %v", pages)
	}
}
