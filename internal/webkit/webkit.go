// Package webkit runs the Mac app's WebKit helper, which lets the engine draw
// Mermaid diagrams and print books to PDF on a Mac with no Chrome installed.
package webkit

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// HelperName is the program the Mac app ships beside the mdpress engine.
const HelperName = "mdpress-webkit"

// HelperEnv names a helper program to use instead of the one beside the
// executable; "off" turns the helper off.
const HelperEnv = "MDPRESS_WEBKIT_HELPER"

// HelperPath returns the helper program to use, or "" when there is none.
func HelperPath() string {
	if value := strings.TrimSpace(os.Getenv(HelperEnv)); value != "" {
		if value == "off" {
			return ""
		}
		return value
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	path := filepath.Join(filepath.Dir(exe), HelperName)
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
		return path
	}
	return ""
}

// Helper is a running helper. It answers one JSON line per request on its
// standard input:
//
//	{"js": "...", "await": true}  ->  {"result": "..."} or {"exception": "..."}
//	{"load": "http://..."}        ->  {"result": ""} once the page has loaded
//	{"print": {...}}              ->  {"result": "<JSON report>"}
//
// A Helper serves one request at a time.
type Helper struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	replies chan reply
	stderr  *limitedBuffer
	once    sync.Once
	exited  chan struct{}
}

type reply struct {
	Result    *string `json:"result"`
	Exception string  `json:"exception"`
	err       error
}

// Start runs the helper at path with args. ctx bounds its lifetime:
// canceling it kills the helper.
func Start(ctx context.Context, path string, args ...string) (*Helper, error) {
	cmd := exec.CommandContext(ctx, path, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr := &limitedBuffer{limit: 4096}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", filepath.Base(path), err)
	}
	h := &Helper{cmd: cmd, stdin: stdin, replies: make(chan reply), stderr: stderr, exited: make(chan struct{})}
	go h.read(stdout)
	go func() {
		_ = cmd.Wait()
		close(h.exited)
	}()
	return h, nil
}

func (h *Helper) read(stdout io.Reader) {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 64<<20)
	for scanner.Scan() {
		var r reply
		if err := json.Unmarshal(scanner.Bytes(), &r); err != nil {
			r.err = fmt.Errorf("decode helper reply: %w", err)
		}
		select {
		case h.replies <- r:
		case <-h.exited:
			return
		}
	}
	close(h.replies)
}

// Eval runs js in the helper's page and returns its string result. With
// await, a returned promise is awaited first.
func (h *Helper) Eval(ctx context.Context, js string, await bool) (string, error) {
	return h.call(ctx, map[string]any{"js": js, "await": await})
}

// Load opens pageURL in the helper's page and waits for it to finish loading.
func (h *Helper) Load(ctx context.Context, pageURL string) error {
	_, err := h.call(ctx, map[string]any{"load": pageURL})
	return err
}

// Print prints the loaded page as job describes and returns the helper's
// report, a JSON document.
func (h *Helper) Print(ctx context.Context, job any) (string, error) {
	return h.call(ctx, map[string]any{"print": job})
}

func (h *Helper) call(ctx context.Context, request map[string]any) (string, error) {
	data, err := json.Marshal(request)
	if err != nil {
		return "", err
	}
	written := make(chan error, 1)
	go func() {
		_, err := h.stdin.Write(append(data, '\n'))
		written <- err
	}()
	select {
	case err := <-written:
		if err != nil {
			return "", h.failure(err)
		}
	case <-ctx.Done():
		h.Close()
		return "", ctx.Err()
	}
	select {
	case r, ok := <-h.replies:
		switch {
		case !ok:
			return "", h.failure(errors.New("the helper exited"))
		case r.err != nil:
			return "", r.err
		case r.Exception != "":
			return "", errors.New(firstLine(r.Exception))
		case r.Result == nil:
			return "", nil
		}
		return *r.Result, nil
	case <-ctx.Done():
		// The page is busy with a request that will never be answered in
		// time, so the helper is of no further use.
		h.Close()
		return "", ctx.Err()
	}
}

func (h *Helper) failure(err error) error {
	if message := strings.TrimSpace(h.stderr.String()); message != "" {
		return fmt.Errorf("%w: %s", err, firstLine(message))
	}
	return err
}

// Close ends the helper: closing its input lets it exit on its own, and one
// that does not is killed.
func (h *Helper) Close() {
	h.once.Do(func() {
		_ = h.stdin.Close()
		select {
		case <-h.exited:
		case <-time.After(2 * time.Second):
			_ = h.cmd.Process.Kill()
			<-h.exited
		}
	})
}

// firstLine returns the first line of s, without surrounding space: the
// message of a JavaScript exception, not its stack.
func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// limitedBuffer keeps the start of what a helper writes to standard error,
// for the message when it fails.
type limitedBuffer struct {
	mu    sync.Mutex
	limit int
	data  []byte
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if room := b.limit - len(b.data); room > 0 {
		b.data = append(b.data, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.data)
}
