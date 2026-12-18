package server

import (
	"strings"
	"testing"
)

// The client now lives in assets/; every placeholder must be filled and the
// pieces Go used to splice in by string concatenation must still arrive.
func TestLiveReloadScriptFillsPlaceholders(t *testing.T) {
	srv := NewServer("127.0.0.1", 9123, t.TempDir(), t.TempDir(), discardLogger())
	script := srv.liveReloadScript()

	if strings.Contains(script, "__MDPRESS_SERVE_INFO__") || strings.Contains(script, "__MDPRESS_CSS__") ||
		strings.Contains(script, "__MDPRESS_MSG_BUILD_START__") {
		t.Fatalf("unfilled placeholder in injected script")
	}
	for _, want := range []string{
		`var serveInfo = {"address":"http://127.0.0.1:9123"};`,
		`msg.type === "` + msgTypeBuildStart + `"`,
		`#mdpress-serve-tools`,
		"/__mdpress_ws",
		// The block patcher ships with the preview, not in every book's reader.
		"window.__mdpressPatchContent = function",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("injected script missing %q", want)
		}
	}
	if !strings.HasPrefix(strings.TrimSpace(script), "<!-- mdpress live reload") || !strings.HasSuffix(script, "</script>\n") {
		t.Errorf("script block not wrapped as expected")
	}
	if strings.Count(script, "</script>") != 1 {
		t.Errorf("embedded content must not close the script element early")
	}
}

func TestScriptJSONEscapesScriptClose(t *testing.T) {
	got := scriptJSON("a</script><script>alert(1)</script>")
	if strings.Contains(got, "</") {
		t.Errorf("scriptJSON left a closing sequence: %s", got)
	}
}
