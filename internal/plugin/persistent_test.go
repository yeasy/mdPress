package plugin

import (
	"bufio"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// persistentScript answers --mdpress-info with "persistent": true and, when
// started with --mdpress-persistent, answers every request line with the call
// number and its own PID, so a test can tell one process from many.
const persistentScript = `#!/bin/sh
case "$1" in
--mdpress-info) echo '{"version":"1.0.0","persistent":true}'; exit 0;;
--mdpress-hooks) echo '["after_parse"]'; exit 0;;
--mdpress-persistent)
  n=0
  while IFS= read -r line; do
    n=$((n+1))
    printf '{"content":"call %d pid %s"}\n' "$n" "$$"
  done
  exit 0;;
esac
echo '{"content":"one-shot"}'
`

func newScriptPlugin(t *testing.T, body string) *ExternalPlugin {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fixtures are POSIX shell scripts")
	}
	path := filepath.Join(t.TempDir(), "plugin.sh")
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	ep, err := NewExternalPlugin("p", path, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ep.Cleanup() })
	return ep
}

func runHook(t *testing.T, ep *ExternalPlugin) (*HookResult, error) {
	t.Helper()
	return ep.Execute(&HookContext{Context: context.Background(), Phase: PhaseAfterParse, Content: "x", Metadata: map[string]any{}})
}

// A plugin that advertises persistent mode is started once and answers every
// hook from the same process.
func TestPersistentPluginReusesOneProcess(t *testing.T) {
	ep := newScriptPlugin(t, persistentScript)
	if !ep.persistent {
		t.Fatal("persistent flag from --mdpress-info was not honored")
	}
	var pid string
	for i := 1; i <= 3; i++ {
		res, err := runHook(t, ep)
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		fields := strings.Fields(res.Content)
		if len(fields) != 4 || fields[1] != strings.TrimSpace(string(rune('0'+i))) {
			t.Fatalf("call %d: unexpected content %q", i, res.Content)
		}
		if pid == "" {
			pid = fields[3]
		} else if fields[3] != pid {
			t.Fatalf("call %d ran in a new process (%s, was %s)", i, fields[3], pid)
		}
	}

	proc := ep.proc
	if err := ep.Cleanup(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-proc.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("Cleanup did not stop the persistent process")
	}
	if ep.proc != nil {
		t.Fatal("Cleanup should forget the stopped process")
	}

	// After Cleanup (serve rebuilds call it between builds) a new process
	// starts on demand.
	res, err := runHook(t, ep)
	if err != nil || !strings.HasPrefix(res.Content, "call 1 ") {
		t.Fatalf("restart after Cleanup: %v %q", err, res.Content)
	}
}

// A hung persistent plugin is killed at the timeout and replaced by a fresh
// process on the next hook.
func TestPersistentPluginTimeoutRestarts(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "hung-once")
	ep := newScriptPlugin(t, `#!/bin/sh
case "$1" in
--mdpress-info) echo '{"persistent":true}'; exit 0;;
--mdpress-hooks) echo '["after_parse"]'; exit 0;;
esac
if [ ! -e '`+marker+`' ]; then
  : > '`+marker+`'
  echo "stuck" >&2
  read -r line
  sleep 60
fi
while IFS= read -r line; do echo '{"content":"ok"}'; done
`)
	ep.timeout = 300 * time.Millisecond

	start := time.Now()
	_, err := runHook(t, ep)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected a timeout, got %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("timeout took %s", time.Since(start))
	}
	if !strings.Contains(err.Error(), "stuck") {
		t.Errorf("timeout error should carry the plugin's stderr: %v", err)
	}
	ep.timeout = 10 * time.Second
	res, err := runHook(t, ep)
	if err != nil || res.Content != "ok" {
		t.Fatalf("hook after a timeout should run in a fresh process: %v %+v", err, res)
	}
}

// A persistent plugin that dies is reported, then restarted.
func TestPersistentPluginCrashIsReported(t *testing.T) {
	ep := newScriptPlugin(t, `#!/bin/sh
case "$1" in
--mdpress-info) echo '{"persistent":true}'; exit 0;;
--mdpress-hooks) echo '["after_parse"]'; exit 0;;
esac
read -r line
echo "boom" >&2
exit 3
`)
	_, err := runHook(t, ep)
	if err == nil || !strings.Contains(err.Error(), "exited before answering") {
		t.Fatalf("expected a crash report, got %v", err)
	}
	if ep.proc != nil {
		t.Fatal("a crashed process must be forgotten")
	}
}

// An oversized reply line is reported by size, not as a JSON error.
func TestPersistentPluginOversizedReply(t *testing.T) {
	ep := newScriptPlugin(t, `#!/bin/sh
case "$1" in
--mdpress-info) echo '{"persistent":true}'; exit 0;;
--mdpress-hooks) echo '["after_parse"]'; exit 0;;
esac
read -r line
head -c 11534336 /dev/zero | tr '\0' a
echo
`)
	_, err := runHook(t, ep)
	if err == nil || !strings.Contains(err.Error(), "plugin output exceeded 10 MB") {
		t.Fatalf("expected a size error, got %v", err)
	}
}

func TestPersistentPluginCanceled(t *testing.T) {
	ep := newScriptPlugin(t, `#!/bin/sh
case "$1" in
--mdpress-info) echo '{"persistent":true}'; exit 0;;
--mdpress-hooks) echo '["after_parse"]'; exit 0;;
esac
sleep 60
`)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	_, err := ep.Execute(&HookContext{Context: ctx, Phase: PhaseAfterParse, Metadata: map[string]any{}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

// Without the flag nothing changes: one process per hook.
func TestNonPersistentPluginRunsOneShot(t *testing.T) {
	ep := newScriptPlugin(t, strings.Replace(persistentScript, `"persistent":true`, `"persistent":false`, 1))
	res, err := runHook(t, ep)
	if err != nil || res.Content != "one-shot" {
		t.Fatalf("got %v %+v", err, res)
	}
	if ep.proc != nil {
		t.Fatal("a one-shot plugin must not keep a process")
	}
}

func TestProbeReportsPersistent(t *testing.T) {
	ep := newScriptPlugin(t, persistentScript)
	res, err := Probe(ep.execPath)
	if err != nil || !res.Persistent {
		t.Fatalf("Probe should report persistent mode: %+v %v", res, err)
	}
}

func TestReadLimitedLine(t *testing.T) {
	r := bufio.NewReaderSize(strings.NewReader(strings.Repeat("a", 100)+"\r\nnext\n"), 16)
	line, err := readLimitedLine(r, 1000)
	if err != nil || len(line) != 100 {
		t.Fatalf("got %d bytes, %v", len(line), err)
	}
	if _, err := readLimitedLine(bufio.NewReaderSize(strings.NewReader(strings.Repeat("a", 100)+"\n"), 16), 50); !errors.Is(err, errPluginOutputTooLarge) {
		t.Fatalf("expected errPluginOutputTooLarge, got %v", err)
	}
}

func TestStderrTailKeepsMostRecent(t *testing.T) {
	var s stderrTail
	_, _ = s.Write([]byte(strings.Repeat("o", 3*maxPersistentStderrTail)))
	_, _ = s.Write([]byte("latest"))
	got := s.String()
	if len(got) > maxPersistentStderrTail || !strings.HasSuffix(got, "latest") {
		t.Fatalf("tail len=%d suffix ok=%v", len(got), strings.HasSuffix(got, "latest"))
	}
}

// A plugin that writes its reply and exits at once must still be heard. With
// cmd.StdoutPipe, the background Wait closed the pipe when the process exited
// and the unread reply was lost ("read |0: file already closed").
func TestPersistentReplyReadableAfterExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixtures are POSIX shell scripts")
	}
	path := filepath.Join(t.TempDir(), "plugin.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho '{\"content\":\"bye\"}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	proc, err := startPersistentProcess(path)
	if err != nil {
		t.Fatal(err)
	}
	defer proc.stop(false)
	select {
	case <-proc.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("plugin did not exit")
	}
	line, err := readLimitedLine(proc.stdout, 1024)
	if err != nil || string(line) != `{"content":"bye"}` {
		t.Fatalf("reply after exit = %q, %v", line, err)
	}
}

// The same through a hook: answer one request, then exit.
func TestPersistentPluginAnswersThenExits(t *testing.T) {
	ep := newScriptPlugin(t, `#!/bin/sh
case "$1" in
--mdpress-info) echo '{"persistent":true}'; exit 0;;
--mdpress-hooks) echo '["after_parse"]'; exit 0;;
esac
read -r line
echo '{"content":"once"}'
`)
	for i := 0; i < 20; i++ {
		res, err := runHook(t, ep)
		if err != nil || res.Content != "once" {
			t.Fatalf("call %d: %v %+v", i, err, res)
		}
		// The process is gone; start the next call from a fresh one.
		if err := ep.Cleanup(); err != nil {
			t.Fatal(err)
		}
	}
}
