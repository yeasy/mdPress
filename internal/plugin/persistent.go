package plugin

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Persistent mode.
//
// By default every hook invocation starts a fresh plugin process: a 300
// chapter book with one after_parse plugin starts 300 processes, which for an
// interpreter such as Python or Node costs more than the work itself. A plugin
// can opt out by answering --mdpress-info with "persistent": true. mdPress then
// starts it once, as `plugin --mdpress-persistent`, and exchanges
// newline-delimited JSON over the same pipes: one request object per line on
// stdin, one response object per line on stdout (an empty line means "no
// change"). The request and response objects are exactly those of the
// one-shot protocol, and the process is told to finish by closing its stdin
// when the build ends. A plugin that does not advertise the flag is run
// exactly as before.

// persistentFlag is the argument a persistent plugin is started with.
const persistentFlag = "--mdpress-persistent"

// persistentShutdownGrace is how long a persistent plugin may take to exit
// after its stdin is closed before it is killed.
const persistentShutdownGrace = 2 * time.Second

// maxPersistentStderrTail is how much of a persistent plugin's most recent
// stderr is kept for error messages.
const maxPersistentStderrTail = 64 * 1024

// errPluginOutputTooLarge marks a response line over the output cap.
var errPluginOutputTooLarge = errors.New("plugin output too large")

// stderrTail keeps the last few KB a long-running plugin wrote to stderr. It
// is written by os/exec's copy goroutine while hooks read it.
type stderrTail struct {
	mu  sync.Mutex
	buf []byte
}

func (s *stderrTail) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buf = append(s.buf, p...)
	if len(s.buf) > 2*maxPersistentStderrTail {
		s.buf = append([]byte(nil), s.buf[len(s.buf)-maxPersistentStderrTail:]...)
	}
	return len(p), nil
}

func (s *stderrTail) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.buf
	if len(b) > maxPersistentStderrTail {
		b = b[len(b)-maxPersistentStderrTail:]
	}
	return strings.TrimSpace(string(b))
}

// persistentProcess is a running persistent plugin.
type persistentProcess struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stdout    *bufio.Reader
	stdoutEnd *os.File // read end of the stdout pipe, closed by stop
	stderr    *stderrTail
	exited    chan struct{} // closed once Wait has returned
}

// pluginCommand prepares a run of the plugin that ends, with everything it
// started, when ctx does.
func pluginCommand(ctx context.Context, execPath string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, execPath, args...)
	ownGroup(cmd)
	cmd.Cancel = func() error { return killGroup(cmd) }
	return cmd
}

func startPersistentProcess(execPath string) (*persistentProcess, error) {
	// The process outlives any single hook's context; its lifetime is
	// managed explicitly by stop (timeouts, cancellation, Cleanup).
	cmd := pluginCommand(context.Background(), execPath, persistentFlag)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	// Not cmd.StdoutPipe: Wait, which runs from the start, closes that pipe
	// as soon as the process exits, so a plugin that writes its reply and
	// exits at once would have the reply thrown away unread. With our own
	// pipe the reply stays readable until stop closes it.
	stdout, stdoutWrite, err := os.Pipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	cmd.Stdout = stdoutWrite
	stderr := &stderrTail{}
	cmd.Stderr = stderr
	cmd.WaitDelay = pluginOutputDrainDelay
	if err := cmd.Start(); err != nil {
		_ = stdout.Close()
		_ = stdoutWrite.Close()
		return nil, fmt.Errorf("failed to start persistent plugin: %w", err)
	}
	// The child has its own copy; holding ours would keep reads from ever
	// seeing EOF.
	_ = stdoutWrite.Close()
	proc := &persistentProcess{
		cmd:       cmd,
		stdin:     stdin,
		stdout:    bufio.NewReaderSize(stdout, 64*1024),
		stdoutEnd: stdout,
		stderr:    stderr,
		exited:    make(chan struct{}),
	}
	go func() {
		_ = cmd.Wait()
		close(proc.exited)
	}()
	return proc, nil
}

// stop ends the process: politely (stdin closed, a grace period to exit)
// when graceful, immediately otherwise.
func (proc *persistentProcess) stop(graceful bool) {
	_ = proc.stdin.Close()
	defer proc.stdoutEnd.Close() //nolint:errcheck
	if graceful {
		select {
		case <-proc.exited:
			return
		case <-time.After(persistentShutdownGrace):
		}
	}
	// The background Wait reaps the process; do not block on it, since a
	// child the plugin left behind can hold the pipes for WaitDelay longer.
	select {
	case <-proc.exited:
	default:
		_ = killGroup(proc.cmd)
	}
}

// readLimitedLine reads one '\n'-terminated line of at most limit bytes.
func readLimitedLine(r *bufio.Reader, limit int64) ([]byte, error) {
	var line []byte
	for {
		chunk, err := r.ReadSlice('\n')
		line = append(line, chunk...)
		if int64(len(line)) > limit {
			return nil, errPluginOutputTooLarge
		}
		switch {
		case err == nil:
			return bytes.TrimRight(line, "\r\n"), nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		default:
			return nil, err
		}
	}
}

// roundTripPersistent sends one request to the persistent process, starting
// it if needed, and returns the response line. Any failure — timeout,
// cancellation, a crashed or misbehaving process — stops the process; the
// next hook starts a fresh one.
func (p *ExternalPlugin) roundTripPersistent(ctx context.Context, reqJSON []byte) ([]byte, error) {
	p.persistentMu.Lock()
	defer p.persistentMu.Unlock()

	if p.proc == nil {
		proc, err := startPersistentProcess(p.execPath)
		if err != nil {
			return nil, err
		}
		p.proc = proc
	}
	proc := p.proc
	limit := pluginOutputLimit(len(reqJSON))

	type reply struct {
		line []byte
		err  error
	}
	replies := make(chan reply, 1)
	go func() {
		msg := append(append([]byte(nil), reqJSON...), '\n')
		if _, err := proc.stdin.Write(msg); err != nil {
			replies <- reply{err: fmt.Errorf("failed to send request: %w", err)}
			return
		}
		line, err := readLimitedLine(proc.stdout, limit)
		replies <- reply{line: line, err: err}
	}()

	timer := time.NewTimer(p.timeout)
	defer timer.Stop()
	var failure error
	select {
	case r := <-replies:
		if r.err == nil {
			return r.line, nil
		}
		switch {
		case errors.Is(r.err, errPluginOutputTooLarge):
			failure = fmt.Errorf("plugin output exceeded %s and was discarded", formatByteSize(limit))
		case errors.Is(r.err, io.EOF):
			failure = errors.New("persistent plugin exited before answering")
		default:
			failure = r.err
		}
	case <-timer.C:
		failure = fmt.Errorf("timed out after %s waiting for the persistent plugin to answer", p.timeout)
	case <-ctx.Done():
		p.stopPersistentLocked(false)
		return nil, ctx.Err()
	}
	stderr := proc.stderr.String()
	p.stopPersistentLocked(false)
	if stderr != "" {
		return nil, fmt.Errorf("%w\nstderr: %s", failure, stderr)
	}
	return nil, failure
}

// stopPersistentLocked stops the persistent process, if any. The caller holds
// persistentMu.
func (p *ExternalPlugin) stopPersistentLocked(graceful bool) {
	if p.proc == nil {
		return
	}
	p.proc.stop(graceful)
	p.proc = nil
}
