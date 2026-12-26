// Package plugin - external.go implements a plugin backed by an external executable.
//
// External plugins are standalone programs that communicate with mdpress via JSON
// over stdin/stdout.  Each hook invocation starts the process, writes a JSON
// request to stdin, and reads a JSON response from stdout.  Any output written
// to stderr is captured and surfaced as debug/warning log messages.
package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/pkg/utils"
)

const (
	// Plugin execution timeout for hook processing.
	defaultPluginTimeout = 30 * time.Second
	// Plugin metadata query timeout (--mdpress-info).
	pluginMetaQueryTimeout = 5 * time.Second
	// Plugin hooks query timeout (--mdpress-hooks).
	pluginHooksQueryTimeout = 5 * time.Second
	// How long os/exec may wait for the plugin's output pipes to close after
	// the plugin itself is gone. Without a cap the timeout above bounded
	// nothing: see the WaitDelay comment in Execute.
	pluginOutputDrainDelay = 2 * time.Second
)

// pluginMetaQueryFn and pluginHooksQueryFn are the functions used to query
// plugin metadata and supported hooks.  They are variables so tests can
// replace them with fast stubs to avoid subprocess overhead.
var pluginMetaQueryFn = queryPluginInfo
var pluginHooksQueryFn = queryPluginHooks

// ExternalPluginRequest is the JSON body sent to the external plugin process.
// It is serialized and written to the plugin's stdin on every hook invocation.
type ExternalPluginRequest struct {
	// Phase is the name of the current hook phase.
	Phase string `json:"phase"`
	// Content is the HTML being processed: the chapter in after_parse, the
	// cover in before_render, the complete document in after_render.
	Content string `json:"content"`
	// ChapterIndex is the zero-based chapter index (-1 for non-chapter contexts).
	ChapterIndex int `json:"chapter_index"`
	// ChapterFile is the source path of the current chapter.
	ChapterFile string `json:"chapter_file"`
	// OutputPath is the output file path (valid in AfterBuild phase only).
	OutputPath string `json:"output_path"`
	// OutputFormat is the output format name (after_render and after_build).
	OutputFormat string `json:"output_format"`
	// Config holds the plugin-specific settings from book.yaml plugins[n].config.
	Config map[string]any `json:"config"`
	// Metadata is a shared key-value store for inter-plugin and inter-phase communication.
	Metadata map[string]any `json:"metadata"`
}

// ExternalPluginResponse is the JSON body read from the external plugin process.
type ExternalPluginResponse struct {
	// Content is the modified text.  An empty string means "keep the original".
	Content string `json:"content"`
	// Stop instructs the manager to skip subsequent plugins for this phase.
	Stop bool `json:"stop"`
	// Error is an optional error message reported by the plugin.
	Error string `json:"error,omitempty"`
}

// ExternalPlugin represents a plugin implemented as an external executable.
// For each hook invocation it spawns a new process, sends a JSON request via
// stdin, and reads the JSON response from stdout.
type ExternalPlugin struct {
	// name is the plugin identifier used in logs and error messages.
	name string
	// version is the semantic version string.
	version string
	// description is a short human-readable description of the plugin.
	description string
	// execPath is the absolute path to the plugin executable.
	execPath string
	// pluginConfig holds the configuration values from book.yaml.
	pluginConfig map[string]any
	// hooks lists the hook phases this plugin handles.
	hooks []Phase
	// timeout is the maximum time allowed for a single hook invocation.
	timeout time.Duration
	// persistent is set when the plugin advertised "persistent": true in its
	// --mdpress-info answer (see persistent.go).
	persistent bool

	persistentMu sync.Mutex
	proc         *persistentProcess // running persistent process, if any
}

// NewExternalPlugin creates a new ExternalPlugin.
// execPath is resolved to an absolute path; relative paths are based on the
// current working directory at the time of the call.
func NewExternalPlugin(name, execPath string, pluginCfg map[string]any) (*ExternalPlugin, error) {
	resolvedPath, err := resolvePluginExecutablePath(execPath)
	if err != nil {
		return nil, err
	}

	if pluginCfg == nil {
		pluginCfg = make(map[string]any)
	}

	// Query the plugin for its metadata and supported hooks.
	// Falls back to safe defaults if the plugin does not support the flags.
	info := pluginMetaQueryFn(resolvedPath)

	return &ExternalPlugin{
		name:         name,
		version:      info.Version,
		description:  info.Description,
		execPath:     resolvedPath,
		pluginConfig: pluginCfg,
		hooks:        pluginHooksQueryFn(resolvedPath),
		timeout:      defaultPluginTimeout,
		persistent:   info.Persistent,
	}, nil
}

// resolvePluginExecutablePath resolves the configured plugin path to an existing
// executable. On Windows, it also tries common executable suffixes when the
// configured path omits one, so paths like "plugins/myplugin" can resolve to
// "plugins/myplugin.bat" or "plugins/myplugin.exe".
func resolvePluginExecutablePath(execPath string) (string, error) {
	absPath, err := filepath.Abs(execPath)
	if err != nil {
		return "", fmt.Errorf("cannot resolve plugin path %q: %w", execPath, err)
	}

	if info, err := os.Stat(absPath); err == nil {
		if info.IsDir() {
			return "", fmt.Errorf("plugin path %q is a directory, expected an executable", absPath)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
			return "", fmt.Errorf("plugin %q is not executable (missing execute permission)", absPath)
		}
		return absPath, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("plugin executable not found at %q: %w", absPath, err)
	}

	if runtime.GOOS != "windows" || filepath.Ext(absPath) != "" {
		return "", fmt.Errorf("plugin executable not found at %q: %w", absPath, os.ErrNotExist)
	}

	if resolved := resolveWindowsExecutableSuffix(absPath); resolved != "" {
		return resolved, nil
	}

	return "", fmt.Errorf("plugin executable not found at %q: %w", absPath, os.ErrNotExist)
}

// resolveWindowsExecutableSuffix tries executable suffixes commonly used on
// Windows when a plugin path is provided without an extension.
func resolveWindowsExecutableSuffix(absPath string) string {
	exts := windowsExecutableExtensions()
	for _, ext := range exts {
		candidate := absPath + ext
		info, err := os.Stat(candidate)
		if err != nil {
			continue
		}
		if info.IsDir() {
			continue
		}
		return candidate
	}
	return ""
}

func windowsExecutableExtensions() []string {
	exts := strings.Split(os.Getenv("PATHEXT"), ";")
	result := make([]string, 0, len(exts))
	for _, ext := range exts {
		ext = strings.TrimSpace(ext)
		if ext == "" {
			continue
		}
		if !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		result = append(result, ext)
	}
	if len(result) == 0 {
		return []string{".exe", ".bat", ".cmd", ".com"}
	}
	return result
}

// ProbeResult reports what a metadata probe learned about a plugin executable.
type ProbeResult struct {
	// Path is the resolved absolute path to the executable.
	Path string
	// Version and Description come from --mdpress-info when it answers.
	Version     string
	Description string
	// Persistent reports that --mdpress-info advertised persistent mode.
	Persistent bool
	// Hooks lists the phases reported by --mdpress-hooks.
	Hooks []Phase
	// SpeaksProtocol reports whether the executable answered at least one of
	// the metadata queries with well-formed JSON. A program that answers
	// neither is not an mdpress plugin, however executable it is.
	SpeaksProtocol bool
	// InfoErr and HooksErr record why a query did not produce usable output.
	InfoErr  error
	HooksErr error
}

// Probe runs the plugin metadata handshake against execPath without invoking
// any hook. It exists so `mdpress doctor` can tell an actual plugin from any
// other executable: checking the file mode alone reported "all plugins are
// valid" for programs that could not answer a single mdpress query, and the
// next build then warned about every one of them.
//
// A non-nil error means the path could not be resolved to an executable at all.
func Probe(execPath string) (ProbeResult, error) {
	resolvedPath, err := resolvePluginExecutablePath(execPath)
	if err != nil {
		return ProbeResult{}, err
	}

	result := ProbeResult{Path: resolvedPath}
	var info pluginInfo
	info, result.InfoErr = probePluginMeta(resolvedPath)
	result.Version, result.Description, result.Persistent = info.Version, info.Description, info.Persistent
	result.Hooks, result.HooksErr = probePluginHooks(resolvedPath)
	result.SpeaksProtocol = result.InfoErr == nil || result.HooksErr == nil
	return result, nil
}

// pluginInfo is a plugin's --mdpress-info answer.
type pluginInfo struct {
	Version     string `json:"version"`
	Description string `json:"description"`
	// Persistent opts into one long-running process per build (see
	// persistent.go).
	Persistent bool `json:"persistent"`
}

// probePluginMeta is queryPluginInfo without the "safe defaults" fallback, so
// callers can distinguish "answered" from "did not answer".
func probePluginMeta(execPath string) (pluginInfo, error) {
	stdout, err := runPluginQuery(execPath, "--mdpress-info", pluginMetaQueryTimeout)
	if err != nil {
		return pluginInfo{}, err
	}
	var meta pluginInfo
	if err := json.Unmarshal(stdout, &meta); err != nil {
		return pluginInfo{}, fmt.Errorf("--mdpress-info did not return JSON metadata: %w", err)
	}
	return meta, nil
}

// probePluginHooks is queryPluginHooks without the all-phases fallback.
func probePluginHooks(execPath string) ([]Phase, error) {
	stdout, err := runPluginQuery(execPath, "--mdpress-hooks", pluginHooksQueryTimeout)
	if err != nil {
		return nil, err
	}
	var hookNames []string
	if err := json.Unmarshal(stdout, &hookNames); err != nil {
		return nil, fmt.Errorf("--mdpress-hooks did not return a JSON array: %w", err)
	}
	phases := make([]Phase, 0, len(hookNames))
	for _, n := range hookNames {
		phases = append(phases, Phase(strings.TrimSpace(n)))
	}
	return phases, nil
}

// runPluginQuery runs execPath with a single metadata flag and returns its
// trimmed stdout.
func runPluginQuery(execPath, flag string, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := pluginCommand(ctx, execPath, flag)
	// Same reason as Execute: killing the plugin does not close a pipe an
	// orphan it left behind still holds, and Wait blocks on that pipe. Without
	// this the timeout above bounds nothing.
	cmd.WaitDelay = pluginOutputDrainDelay
	var stdout bytes.Buffer
	cmd.Stdout = &utils.LimitedWriter{W: &stdout, N: maxPluginMetaOutput}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s timed out after %s", flag, timeout)
		}
		return nil, fmt.Errorf("%s failed: %w", flag, err)
	}
	return bytes.TrimSpace(stdout.Bytes()), nil
}

// maxPluginMetaOutput limits stdout captured from plugin metadata queries
// (--mdpress-info, --mdpress-hooks) to prevent memory exhaustion from
// malicious or buggy plugins that write excessive output.
const maxPluginMetaOutput = 1 * 1024 * 1024 // 1 MB

// queryPluginMeta returns the version and description from queryPluginInfo.
func queryPluginMeta(execPath string) (version, description string) {
	info := queryPluginInfo(execPath)
	return info.Version, info.Description
}

// queryPluginInfo calls the plugin with --mdpress-info and parses the result.
// Expected stdout: {"version":"1.0.0","description":"...","persistent":false}
// Returns safe defaults on any error.
func queryPluginInfo(execPath string) pluginInfo {
	ctx, cancel := context.WithTimeout(context.Background(), pluginMetaQueryTimeout)
	defer cancel()

	cmd := pluginCommand(ctx, execPath, "--mdpress-info")
	cmd.WaitDelay = pluginOutputDrainDelay
	var stdout bytes.Buffer
	cmd.Stdout = &utils.LimitedWriter{W: &stdout, N: maxPluginMetaOutput}
	if err := cmd.Run(); err != nil {
		// Warn, not Debug: a plugin whose metadata probe fails is usually one
		// that will not run either, and at Debug the author saw nothing at all.
		slog.Warn("Failed to query plugin metadata; using defaults",
			slog.String("path", execPath), slog.Any("error", err))
		return pluginInfo{Version: "0.1.0"}
	}

	var meta pluginInfo
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &meta); err != nil {
		return pluginInfo{Version: "0.1.0"}
	}
	if meta.Version == "" {
		meta.Version = "0.1.0"
	}
	return meta
}

// queryPluginHooks calls the plugin with --mdpress-hooks and parses the result.
// Expected stdout: ["after_parse","after_build"]
// Returns all seven phases on any error so unknown plugins remain active everywhere.
func queryPluginHooks(execPath string) []Phase {
	ctx, cancel := context.WithTimeout(context.Background(), pluginHooksQueryTimeout)
	defer cancel()

	cmd := pluginCommand(ctx, execPath, "--mdpress-hooks")
	cmd.WaitDelay = pluginOutputDrainDelay
	var stdout bytes.Buffer
	cmd.Stdout = &utils.LimitedWriter{W: &stdout, N: maxPluginMetaOutput}
	if err := cmd.Run(); err != nil {
		// Plugin does not support the flag; subscribe to all phases.
		return allPhases()
	}

	var hookNames []string
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &hookNames); err != nil {
		return allPhases()
	}

	phases := make([]Phase, 0, len(hookNames))
	for _, n := range hookNames {
		phases = append(phases, Phase(strings.TrimSpace(n)))
	}
	return phases
}

// allPhases returns all seven defined hook phases.
func allPhases() []Phase {
	return []Phase{
		PhaseBeforeBuild, PhaseAfterParse, PhaseBeforeRender,
		PhaseAfterRender, PhaseAfterBuild, PhaseBeforeServe, PhaseAfterServe,
	}
}

// Name returns the plugin name.
func (p *ExternalPlugin) Name() string { return p.name }

// Version returns the plugin version.
func (p *ExternalPlugin) Version() string { return p.version }

// Description returns the plugin description.
func (p *ExternalPlugin) Description() string { return p.description }

// Init is a no-op for external plugins.
func (p *ExternalPlugin) Init(_ *config.BookConfig) error { return nil }

// Hooks returns the list of hook phases this plugin handles.
func (p *ExternalPlugin) Hooks() []Phase { return p.hooks }

// Execute runs the external plugin process for the given hook context.
// It writes a JSON request to stdin, reads the JSON response from stdout,
// and collects stderr for diagnostic purposes.
func (p *ExternalPlugin) Execute(hookCtx *HookContext) (*HookResult, error) {
	if hookCtx.Context == nil {
		hookCtx.Context = context.Background()
	}
	req := ExternalPluginRequest{
		Phase:        string(hookCtx.Phase),
		Content:      hookCtx.Content,
		ChapterIndex: hookCtx.ChapterIndex,
		ChapterFile:  hookCtx.ChapterFile,
		OutputPath:   hookCtx.OutputPath,
		OutputFormat: hookCtx.OutputFormat,
		Config:       p.pluginConfig,
		Metadata:     hookCtx.Metadata,
	}

	reqJSON, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal hook request: %w", err)
	}

	var respBytes []byte
	if p.persistent {
		respBytes, err = p.roundTripPersistent(hookCtx.Context, reqJSON)
	} else {
		respBytes, err = p.runOnce(hookCtx.Context, reqJSON)
	}
	if err != nil {
		return nil, err
	}
	respBytes = bytes.TrimSpace(respBytes)
	if len(respBytes) == 0 {
		// No output from the plugin; keep the original content.
		return &HookResult{}, nil
	}

	var resp ExternalPluginResponse
	if err := json.Unmarshal(respBytes, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse plugin response: %w (output: %s)", err, truncate(string(respBytes), 200))
	}

	// Treat plugin-reported errors as failures rather than silently storing them.
	if resp.Error != "" {
		return nil, fmt.Errorf("plugin %q reported error: %s", p.name, resp.Error)
	}

	return &HookResult{
		Content: resp.Content,
		Stop:    resp.Stop,
	}, nil
}

// runOnce runs the plugin as a one-shot process: the request on stdin, the
// response on stdout.
func (p *ExternalPlugin) runOnce(parent context.Context, reqJSON []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, p.timeout)
	defer cancel()

	cmd := pluginCommand(ctx, p.execPath)
	cmd.Stdin = bytes.NewReader(reqJSON)

	// The context SIGKILLs the plugin and its children, but neither a plugin
	// that exits by itself nor a child that detached. Because the writers below
	// are not *os.File, os/exec gives the child a pipe and Wait blocks until
	// every inherited write end is closed — and a plugin that backgrounds
	// anything ("curl … &", a notification, "python … &") leaves that write
	// end open in the orphan. So the documented 30 s cap did not bound the
	// hook at all: a plugin running "sleep 90" froze the build for 90 s with
	// no output, and one that daemonized froze it forever. WaitDelay makes
	// os/exec close the pipes shortly after the plugin is gone instead of
	// waiting on whatever it left behind.
	cmd.WaitDelay = pluginOutputDrainDelay

	// Limit plugin output to prevent memory exhaustion from malicious or
	// buggy plugins that write excessive output.
	outputLimit := pluginOutputLimit(len(reqJSON))
	var stdout, stderr bytes.Buffer
	stdoutLW := &utils.LimitedWriter{W: &stdout, N: outputLimit}
	cmd.Stdout = stdoutLW
	cmd.Stderr = &utils.LimitedWriter{W: &stderr, N: maxPluginStderr}

	runErr := cmd.Run()
	if stdoutLW.Truncated {
		// The cut-off response would otherwise surface as a baffling JSON
		// syntax error ("unexpected end of JSON input") pointing nowhere near
		// the actual problem.
		return nil, fmt.Errorf("plugin output exceeded %s and was discarded; "+
			"a plugin should write one JSON response, with \"content\" left empty to keep the input unchanged",
			formatByteSize(outputLimit))
	}
	if runErr != nil && errors.Is(runErr, exec.ErrWaitDelay) && cmd.ProcessState != nil && cmd.ProcessState.Success() {
		// The plugin ran to completion; only a process it left running in the
		// background was still holding the pipe. Reporting that as a failed
		// hook would blame the plugin for succeeding.
		runErr = nil
	}
	if runErr != nil {
		stderrStr := strings.TrimSpace(stderr.String())
		// A killed process reports "signal: killed", which reads like a crash
		// or an OOM and sends the plugin author after the wrong bug. Name the
		// cap and what it means instead.
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			timedOut := fmt.Errorf("timed out after %s (the plugin, or a process it left running in the background, did not exit)", p.timeout)
			if stderrStr != "" {
				return nil, fmt.Errorf("%w\nstderr: %s", timedOut, stderrStr)
			}
			return nil, timedOut
		}
		if stderrStr != "" {
			return nil, fmt.Errorf("plugin exited with error: %w\nstderr: %s", runErr, stderrStr)
		}
		return nil, fmt.Errorf("plugin exited with error: %w", runErr)
	}
	return stdout.Bytes(), nil
}

// Cleanup stops a persistent plugin's process by closing its stdin, killing
// it if it does not exit within a short grace period. One-shot plugins have
// nothing to clean up.
func (p *ExternalPlugin) Cleanup() error {
	p.persistentMu.Lock()
	defer p.persistentMu.Unlock()
	p.stopPersistentLocked(true)
	return nil
}

const (
	// maxPluginOutput is the least stdout a hook may produce.
	maxPluginOutput = 10 * 1024 * 1024
	// maxPluginStderr caps the diagnostics kept from a hook.
	maxPluginStderr = 10 * 1024 * 1024
)

// pluginOutputLimit returns how much stdout a hook may write: 10 MB, or room
// for a response twice the size of the request for very large chapters, whose
// rewritten content is legitimately bigger than a fixed cap.
func pluginOutputLimit(requestSize int) int64 {
	return max(int64(maxPluginOutput), 2*int64(requestSize)+1024*1024)
}

// formatByteSize renders n bytes as a short human-readable size.
func formatByteSize(n int64) string {
	const mb = 1024 * 1024
	if n%mb == 0 {
		return fmt.Sprintf("%d MB", n/mb)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/mb)
}

// truncate returns s truncated to at most maxLen bytes, with an ellipsis appended.
func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	// Truncate at rune boundaries to avoid splitting multi-byte UTF-8 characters.
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "..."
}
