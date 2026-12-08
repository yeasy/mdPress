package mermaid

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

// HelperName is the program the Mac app ships beside the mdpress engine. It
// evaluates JavaScript in an offline WebKit view, so diagrams can be drawn at
// build time on a Mac with no Chrome installed.
const HelperName = "mdpress-mermaid"

// HelperEnv names a helper program to draw diagrams with instead of the one
// beside the executable; "off" turns the helper off.
const HelperEnv = "MDPRESS_MERMAID_HELPER"

// HelperPath returns the helper program to draw diagrams with, or "" to draw
// them in Chrome.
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

// helperEngine draws diagrams with a helper program, which answers one JSON
// line per request on its standard input:
//
//	{"js": "...", "await": true}  ->  {"result": "..."} or {"exception": "..."}
//
// The engine sends it the vendored Mermaid and the same setup and render
// function the Chrome engine uses, so both draw the same picture.
type helperEngine struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	replies chan helperReply
	stderr  *limitedBuffer
	once    sync.Once
	exited  chan struct{}
}

type helperReply struct {
	Result    *string `json:"result"`
	Exception string  `json:"exception"`
	err       error
}

func newHelperEngine(ctx context.Context, path string, startTimeout time.Duration) (Engine, error) {
	// ctx bounds the engine's lifetime: canceling it kills the helper.
	cmd := exec.CommandContext(ctx, path)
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
	e := &helperEngine{cmd: cmd, stdin: stdin, replies: make(chan helperReply), stderr: stderr, exited: make(chan struct{})}
	go e.read(stdout)
	go func() {
		_ = cmd.Wait()
		close(e.exited)
	}()

	setupCtx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	if _, err := e.evaluate(setupCtx, string(script)+"\n;'loaded'", false); err != nil {
		e.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("load Mermaid into %s: %w", filepath.Base(path), err)
	}
	v, err := e.evaluate(setupCtx, setupJS, false)
	if err == nil && v != "ok" {
		err = fmt.Errorf("mermaid setup returned %q", v)
	}
	if err != nil {
		e.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return e, nil
}

func (e *helperEngine) read(stdout io.Reader) {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 64<<20)
	for scanner.Scan() {
		var reply helperReply
		if err := json.Unmarshal(scanner.Bytes(), &reply); err != nil {
			reply.err = fmt.Errorf("decode helper reply: %w", err)
		}
		select {
		case e.replies <- reply:
		case <-e.exited:
			return
		}
	}
	close(e.replies)
}

// evaluate runs js in the helper's page and returns its string result. With
// await, a returned promise is awaited first.
func (e *helperEngine) evaluate(ctx context.Context, js string, await bool) (string, error) {
	request, err := json.Marshal(map[string]any{"js": js, "await": await})
	if err != nil {
		return "", err
	}
	written := make(chan error, 1)
	go func() {
		_, err := e.stdin.Write(append(request, '\n'))
		written <- err
	}()
	select {
	case err := <-written:
		if err != nil {
			return "", e.failure(err)
		}
	case <-ctx.Done():
		e.Close()
		return "", ctx.Err()
	}
	select {
	case reply, ok := <-e.replies:
		switch {
		case !ok:
			return "", e.failure(errors.New("the helper exited"))
		case reply.err != nil:
			return "", reply.err
		case reply.Exception != "":
			return "", errors.New(firstLine(reply.Exception))
		case reply.Result == nil:
			return "", nil
		}
		return *reply.Result, nil
	case <-ctx.Done():
		// The page is busy with a request that will never be answered in
		// time; the Renderer starts a fresh helper for the next diagram.
		e.Close()
		return "", ctx.Err()
	}
}

func (e *helperEngine) failure(err error) error {
	if message := strings.TrimSpace(e.stderr.String()); message != "" {
		return fmt.Errorf("%w: %s", err, firstLine(message))
	}
	return err
}

func (e *helperEngine) Render(ctx context.Context, id, source string, seed uint32) (string, error) {
	args, err := json.Marshal([]any{id, source, seed})
	if err != nil {
		return "", err
	}
	raw, err := e.evaluate(ctx, "window.__mdpressRender.apply(null, "+string(args)+")", true)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		return "", err
	}
	return decodeRender(raw)
}

// Close ends the helper: closing its input lets it exit on its own, and one
// that does not is killed.
func (e *helperEngine) Close() {
	e.once.Do(func() {
		_ = e.stdin.Close()
		select {
		case <-e.exited:
		case <-time.After(2 * time.Second):
			_ = e.cmd.Process.Kill()
			<-e.exited
		}
	})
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
