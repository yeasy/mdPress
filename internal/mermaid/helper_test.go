package mermaid

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// fakeHelperEnv makes the test binary act as the Mac app's WebKit helper:
// it answers the engine's requests the way the helper's page would (see
// TestMain).
const fakeHelperEnv = "MDPRESS_TEST_FAKE_MERMAID_HELPER"

func runFakeHelper() {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 64<<20)
	out := bufio.NewWriter(os.Stdout)
	reply := func(v map[string]any) {
		data, _ := json.Marshal(v)
		_, _ = out.Write(append(data, '\n'))
		_ = out.Flush()
	}
	loaded, ready := false, false
	for scanner.Scan() {
		var req struct {
			JS    string `json:"js"`
			Await bool   `json:"await"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			reply(map[string]any{"exception": "bad request"})
			continue
		}
		switch {
		case strings.HasSuffix(req.JS, ";'loaded'") && strings.Contains(req.JS, "mermaid"):
			loaded = true
			reply(map[string]any{"result": "loaded"})
		case req.JS == setupJS && loaded:
			ready = true
			reply(map[string]any{"result": "ok"})
		case ready && req.Await && strings.HasPrefix(req.JS, "window.__mdpressRender.apply(null, "):
			var args []any
			raw := strings.TrimSuffix(strings.TrimPrefix(req.JS, "window.__mdpressRender.apply(null, "), ")")
			if err := json.Unmarshal([]byte(raw), &args); err != nil || len(args) != 3 {
				reply(map[string]any{"exception": "TypeError: bad arguments"})
				continue
			}
			id, source := args[0].(string), args[1].(string)
			switch {
			case strings.Contains(source, "HANG"):
				time.Sleep(time.Hour) // Never answers, like a page stuck in a diagram.
			case strings.Contains(source, "BAD"):
				result, _ := json.Marshal(map[string]string{"error": "Parse error on line 1:\nBAD\n^\nExpecting 'NODE'"})
				reply(map[string]any{"result": string(result)})
			default:
				svg := fmt.Sprintf(`<svg id="%s" viewBox="0 0 120 40"><g class="node"><text>drawn by helper</text></g></svg>`, id)
				result, _ := json.Marshal(map[string]string{"svg": svg})
				reply(map[string]any{"result": string(result)})
			}
		default:
			reply(map[string]any{"exception": "ReferenceError: unexpected request"})
		}
	}
}

func useFakeHelper(t *testing.T) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(HelperEnv, exe)
	t.Setenv(fakeHelperEnv, "1")
	resetCaches(t)
}

func TestHelperDrawsDiagramsWithoutChrome(t *testing.T) {
	useFakeHelper(t)
	r := New(Options{})
	defer r.Close()
	svg, err := r.RenderSVG(context.Background(), "flowchart TD\n  A --> B", "diagram-1")
	if err != nil {
		t.Fatalf("RenderSVG: %v", err)
	}
	if !strings.Contains(svg, `id="diagram-1"`) || !strings.Contains(svg, "drawn by helper") {
		t.Fatalf("unexpected SVG: %s", svg)
	}
	_, err = r.RenderSVG(context.Background(), "flowchart TD\n  BAD", "diagram-2")
	var de *DiagramError
	if !errors.As(err, &de) || !strings.Contains(de.Message, "Parse error on line 1") || strings.Contains(de.Message, "\n") {
		t.Fatalf("a rejected diagram must be a one-line DiagramError, got %v", err)
	}
	if r.Rendered() != 1 {
		t.Fatalf("Rendered = %d, want 1", r.Rendered())
	}
}

func TestHelperThatHangsIsReplaced(t *testing.T) {
	useFakeHelper(t)
	r := New(Options{DiagramTimeout: 300 * time.Millisecond})
	defer r.Close()
	_, err := r.RenderSVG(context.Background(), "flowchart TD\n  HANG", "stuck")
	var de *DiagramError
	if !errors.As(err, &de) || !strings.Contains(de.Message, "did not finish") {
		t.Fatalf("a diagram that never finishes must time out, got %v", err)
	}
	svg, err := r.RenderSVG(context.Background(), "flowchart TD\n  C --> D", "after")
	if err != nil || !strings.Contains(svg, "drawn by helper") {
		t.Fatalf("the next diagram must be drawn by a fresh helper: %v %s", err, svg)
	}
}

func TestHelperPath(t *testing.T) {
	t.Setenv(HelperEnv, "off")
	if path := HelperPath(); path != "" {
		t.Fatalf("off must turn the helper off, got %q", path)
	}
	t.Setenv(HelperEnv, "/opt/helper")
	if path := HelperPath(); path != "/opt/helper" {
		t.Fatalf("the environment names the helper, got %q", path)
	}
	t.Setenv(HelperEnv, "")
	// The test binary has no helper beside it.
	if path := HelperPath(); path != "" {
		t.Fatalf("no helper beside the executable, got %q", path)
	}
}
