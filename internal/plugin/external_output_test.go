package plugin

import (
	"context"
	"runtime"
	"strings"
	"testing"
)

// Output over the cap used to be cut off silently and then reported as a JSON
// syntax error ("unexpected end of JSON input"), which pointed the plugin
// author at their JSON instead of at the size.
func TestExternalPlugin_Execute_OutputTooLarge(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX shell pipeline")
	}
	stubMetaQueries(t)
	dir := t.TempDir()
	// A JSON response whose content is 11 MB of "a".
	p := writeScript(t, dir, "huge", `printf '{"content":"'; head -c 11534336 /dev/zero | tr '\0' a; printf '"}'`)
	ep, err := NewExternalPlugin("huge", p, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = ep.Execute(&HookContext{Context: context.Background(), Phase: PhaseAfterParse, Metadata: map[string]any{}})
	if err == nil {
		t.Fatal("expected an error for oversized output")
	}
	if !strings.Contains(err.Error(), "plugin output exceeded 10 MB") {
		t.Fatalf("error should name the size limit, got: %v", err)
	}
	if strings.Contains(err.Error(), "JSON") && strings.Contains(err.Error(), "unexpected end") {
		t.Fatalf("error should not be a JSON parse error: %v", err)
	}
}

func TestPluginOutputLimit(t *testing.T) {
	if got := pluginOutputLimit(100); got != maxPluginOutput {
		t.Errorf("small request: got %d, want %d", got, maxPluginOutput)
	}
	big := 20 * 1024 * 1024
	if got := pluginOutputLimit(big); got != int64(2*big+1024*1024) {
		t.Errorf("large request: got %d", got)
	}
	if got := formatByteSize(10 * 1024 * 1024); got != "10 MB" {
		t.Errorf("formatByteSize = %q", got)
	}
	if got := formatByteSize(1536 * 1024); got != "1.5 MB" {
		t.Errorf("formatByteSize = %q", got)
	}
}
