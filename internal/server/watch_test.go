// watch_test.go tests the file watcher / rebuild interplay.
// Covers: debouncedRebuild coalescing and CSS escalation, the ignore rules
// applied to fsnotify events, and the regression where the serve atomic-swap
// artifacts (_book.old, mdpress-serve-*.tmp) re-triggered the watcher and
// caused an infinite rebuild loop.
package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// discardLogger returns a logger that swallows all output, keeping the
// watcher tests quiet.
func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// dialTestWS connects a WebSocket client to the server's handler and consumes
// the initial "connected" acknowledgment.
func dialTestWS(t *testing.T, srv *Server) *websocket.Conn {
	t.Helper()

	ts := httptest.NewServer(http.HandlerFunc(srv.handleWebSocket))
	t.Cleanup(ts.Close)

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("WebSocket connection failed: %v", err)
	}
	t.Cleanup(func() { conn.Close() }) //nolint:errcheck

	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatalf("failed to read connected ack: %v", err)
	}
	return conn
}

// readTerminalWSMessage reads messages until a terminal one (reload,
// css-update, or build-error) arrives, skipping build-start notifications.
func readTerminalWSMessage(t *testing.T, conn *websocket.Conn) string {
	t.Helper()

	deadline := time.Now().Add(eventTimeout)
	for {
		if err := conn.SetReadDeadline(deadline); err != nil {
			t.Fatalf("failed to set read deadline: %v", err)
		}
		_, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("failed to read WebSocket message: %v", err)
		}
		s := string(msg)
		if strings.Contains(s, `"type":"`+msgTypeBuildStart+`"`) {
			continue
		}
		return s
	}
}

// waitWatching blocks until the fsnotify watcher has registered every one of
// dirs. Edits made before that are not guaranteed to be seen; edits made after
// it are, so a test needs to make each edit only once.
func waitWatching(t *testing.T, srv *Server, dirs ...string) {
	t.Helper()
	waitForCondition(t, eventTimeout, func() bool {
		for _, dir := range dirs {
			if _, ok := srv.watchedDirs.Load(dir); !ok {
				return false
			}
		}
		return true
	}, fmt.Sprintf("watcher to register %v", dirs))
}

// waitBuildsSettled blocks until the build counter has not moved for longer
// than the debounce window, i.e. every rebuild already scheduled has run.
func waitBuildsSettled(t *testing.T, builds *atomic.Int32) {
	t.Helper()
	quiet := 2 * debounceInterval
	deadline := time.Now().Add(eventTimeout)
	last, since := builds.Load(), time.Now()
	for time.Now().Before(deadline) {
		if n := builds.Load(); n != last {
			last, since = n, time.Now()
		} else if time.Since(since) >= quiet {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("rebuilds never settled")
}

// editUntilRebuild edits mdPath once the watcher is watching its directory
// and waits for the rebuild it triggers.
//
// It used to rewrite the file every two debounce windows until a build
// happened, to absorb the race with the watcher's startup. Under load that
// left a second edit in flight: its rebuild fired after the caller had taken
// its "settled" snapshot, failing tests that assert nothing else rebuilds.
// Waiting for the watcher to register the directory removes the race, so a
// single edit is enough.
func editUntilRebuild(t *testing.T, srv *Server, mdPath string, builds *atomic.Int32, prev int32) {
	t.Helper()

	waitWatching(t, srv, filepath.Dir(mdPath))
	content := fmt.Sprintf("# Chapter\n\nedit %d\n", time.Now().UnixNano())
	if err := os.WriteFile(mdPath, []byte(content), 0o644); err != nil {
		t.Fatalf("failed to edit source file: %v", err)
	}
	waitForCondition(t, eventTimeout, func() bool { return builds.Load() > prev }, "watcher to pick up the source edit")
}

func TestDebouncedRebuild_CoalescesRapidChanges(t *testing.T) {
	t.Parallel()

	srv := NewServer("127.0.0.1", 0, t.TempDir(), t.TempDir(), discardLogger())
	var builds atomic.Int32
	srv.BuildFunc = func() error {
		builds.Add(1)
		return nil
	}

	ctx := context.Background()
	// Back to back: a sleep between the calls could itself outlast the
	// debounce window on a loaded machine and split the burst.
	for i := 0; i < 5; i++ {
		srv.debouncedRebuild(ctx, fmt.Sprintf("ch%02d.md", i), ".md")
	}

	waitForCondition(t, eventTimeout, func() bool { return builds.Load() >= 1 }, "debounced rebuild to fire")

	// No further rebuilds may fire once the burst has been coalesced.
	time.Sleep(2 * debounceInterval)
	if got := builds.Load(); got != 1 {
		t.Fatalf("5 rapid changes should coalesce into exactly 1 rebuild, got %d", got)
	}
}

// One saved chapter is shown soon. More changes at once, and a file that is
// gone for the moment, get the time to finish.
func TestQuietTimeDependsOnWhatChanges(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	one, two := filepath.Join(dir, "one.md"), filepath.Join(dir, "two.md")
	for _, file := range []string{one, two} {
		if err := os.WriteFile(file, []byte("# Chapter\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	srv := NewServer("127.0.0.1", 0, dir, t.TempDir(), discardLogger())
	pending := time.NewTimer(time.Hour)
	defer pending.Stop()
	for _, step := range []struct {
		what, file string
		first      bool
		want       time.Duration
	}{
		{"a chapter", one, true, oneFileInterval},
		{"the same chapter again", one, false, oneFileInterval},
		{"another one", two, false, debounceInterval},
		{"the first one after another", one, false, debounceInterval},
		{"a chapter in the next window", two, true, oneFileInterval},
		{"a missing file", filepath.Join(dir, "gone.md"), true, debounceInterval},
		{"a folder", dir, true, debounceInterval},
	} {
		srv.debounceTimer = pending
		if step.first {
			srv.debounceTimer = nil
		}
		if got := srv.quietTime(step.file); got != step.want {
			t.Errorf("%s waits %v, want %v", step.what, got, step.want)
		}
	}
}

func TestDebouncedRebuild_ContextCanceled(t *testing.T) {
	t.Parallel()

	srv := NewServer("127.0.0.1", 0, t.TempDir(), t.TempDir(), discardLogger())
	var builds atomic.Int32
	srv.BuildFunc = func() error {
		builds.Add(1)
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	srv.debouncedRebuild(ctx, "ch01.md", ".md")

	time.Sleep(debounceInterval + 200*time.Millisecond)
	if got := builds.Load(); got != 0 {
		t.Fatalf("no rebuild should run after context cancellation, got %d", got)
	}
}

func TestDebouncedRebuild_CSSOnlyChangeSendsCSSUpdate(t *testing.T) {
	t.Parallel()

	srv := NewServer("127.0.0.1", 0, t.TempDir(), t.TempDir(), discardLogger())
	var builds atomic.Int32
	srv.BuildFunc = func() error {
		builds.Add(1)
		return nil
	}
	conn := dialTestWS(t, srv)

	srv.debouncedRebuild(context.Background(), "custom.css", ".css")

	msg := readTerminalWSMessage(t, conn)
	if !strings.Contains(msg, `"type":"css-update"`) {
		t.Fatalf("CSS-only change should send css-update, got: %q", msg)
	}
	if got := builds.Load(); got != 1 {
		t.Errorf("expected exactly 1 rebuild, got %d", got)
	}
}

func TestDebouncedRebuild_NonCSSChangeEscalatesToReload(t *testing.T) {
	t.Parallel()

	srv := NewServer("127.0.0.1", 0, t.TempDir(), t.TempDir(), discardLogger())
	srv.BuildFunc = func() error { return nil }
	conn := dialTestWS(t, srv)

	ctx := context.Background()
	srv.debouncedRebuild(ctx, "custom.css", ".css")
	srv.debouncedRebuild(ctx, "ch01.md", ".md")
	// A trailing CSS change must not de-escalate the pending full reload.
	srv.debouncedRebuild(ctx, "custom.css", ".css")

	msg := readTerminalWSMessage(t, conn)
	if !strings.Contains(msg, `"type":"reload"`) {
		t.Fatalf("mixed css+md changes should trigger a full reload, got: %q", msg)
	}
}

// A directory event carries an empty extension. The debouncer used "" both
// for "nothing pending" and as that value, so creating a chapter directory and
// saving a stylesheet within one window sent only a CSS hot-swap and the new
// chapter never appeared.
func TestDebouncedRebuild_DirectoryThenCSSStillFullReload(t *testing.T) {
	t.Parallel()

	srv := NewServer("127.0.0.1", 0, t.TempDir(), t.TempDir(), discardLogger())
	srv.BuildFunc = func() error { return nil }
	conn := dialTestWS(t, srv)

	ctx := context.Background()
	srv.debouncedRebuild(ctx, "chapters", "")
	srv.debouncedRebuild(ctx, "custom.css", ".css")

	msg := readTerminalWSMessage(t, conn)
	if !strings.Contains(msg, `"type":"reload"`) {
		t.Fatalf("directory + css changes should trigger a full reload, got: %q", msg)
	}
}

func TestDebouncedRebuild_BuildErrorSendsBuildError(t *testing.T) {
	t.Parallel()

	srv := NewServer("127.0.0.1", 0, t.TempDir(), t.TempDir(), discardLogger())
	srv.BuildFunc = func() error { return errors.New("boom: chapter failed") }
	conn := dialTestWS(t, srv)

	srv.debouncedRebuild(context.Background(), "ch01.md", ".md")

	msg := readTerminalWSMessage(t, conn)
	if !strings.Contains(msg, `"type":"build-error"`) {
		t.Fatalf("failed build should send build-error, got: %q", msg)
	}
	if !strings.Contains(msg, "boom: chapter failed") {
		t.Errorf("build-error message should carry the error text, got: %q", msg)
	}
}

// TestWatchFsnotify_AtomicSwapDoesNotRetrigger is the regression test for the
// infinite rebuild loop: cmd/serve.go's BuildFunc stages the site in a
// mdpress-serve-*.tmp directory next to the output dir, renames the previous
// output to _book.old, and swaps the new build in. Those artifacts live
// inside the watched root, so the watcher must ignore them or every rebuild
// schedules the next one forever.
func TestWatchFsnotify_AtomicSwapDoesNotRetrigger(t *testing.T) {
	t.Parallel()

	watchDir := t.TempDir()
	outputDir := filepath.Join(watchDir, "_book")
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		t.Fatalf("failed to create output dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outputDir, "index.html"), []byte("v0"), 0o644); err != nil {
		t.Fatalf("failed to seed output dir: %v", err)
	}
	mdPath := filepath.Join(watchDir, "ch01.md")
	if err := os.WriteFile(mdPath, []byte("# Chapter\n"), 0o644); err != nil {
		t.Fatalf("failed to create source file: %v", err)
	}

	srv := NewServer("127.0.0.1", 0, watchDir, outputDir, discardLogger())
	var builds atomic.Int32
	srv.BuildFunc = func() error {
		builds.Add(1)
		// Replicate the cmd/serve.go atomic swap inside the watched root.
		tempOutput, err := os.MkdirTemp(filepath.Dir(outputDir), "mdpress-serve-*.tmp")
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(tempOutput, "index.html"), []byte(time.Now().String()), 0o644); err != nil {
			return err
		}
		backupDir := outputDir + ".old"
		if err := os.RemoveAll(backupDir); err != nil {
			return err
		}
		if err := os.Rename(outputDir, backupDir); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := os.Rename(tempOutput, outputDir); err != nil {
			return err
		}
		return os.RemoveAll(backupDir)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv.startWatching(ctx)

	editUntilRebuild(t, srv, mdPath, &builds, 0)

	// The swap artifacts created by the rebuild (_book rename, _book.old,
	// mdpress-serve-*.tmp) must not schedule further rebuilds: the count has
	// to settle once the edit has been processed.
	settled := builds.Load()
	time.Sleep(6 * debounceInterval)
	if got := builds.Load(); got != settled {
		t.Fatalf("rebuild count did not settle after one edit: %d then %d (watcher re-triggered by swap artifacts)", settled, got)
	}
}

// TestWatchFsnotify_IgnoresGeneratedOutputDirs creates every generated
// output/swap directory mdpress produces inside the watched root and asserts
// that none of them triggers a rebuild, while a real source edit still does.
func TestWatchFsnotify_IgnoresGeneratedOutputDirs(t *testing.T) {
	t.Parallel()

	watchDir := t.TempDir()
	outputDir := filepath.Join(watchDir, "_book")
	mdPath := filepath.Join(watchDir, "ch01.md")
	if err := os.WriteFile(mdPath, []byte("# Chapter\n"), 0o644); err != nil {
		t.Fatalf("failed to create source file: %v", err)
	}

	srv := NewServer("127.0.0.1", 0, watchDir, outputDir, discardLogger())
	var builds atomic.Int32
	srv.BuildFunc = func() error {
		builds.Add(1)
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv.startWatching(ctx)

	// Probe edit proves the watcher is active before asserting negatives.
	editUntilRebuild(t, srv, mdPath, &builds, 0)
	waitBuildsSettled(t, &builds)
	probeBuilds := builds.Load()

	// Create the artifacts serve/build produce inside the watched root.
	for _, dir := range []string{"_book", "_book.old", "_output", "guide_site"} {
		if err := os.MkdirAll(filepath.Join(watchDir, dir), 0o755); err != nil {
			t.Fatalf("failed to create %s: %v", dir, err)
		}
		if err := os.WriteFile(filepath.Join(watchDir, dir, "stale.md"), []byte("# stale\n"), 0o644); err != nil {
			t.Fatalf("failed to write file in %s: %v", dir, err)
		}
	}
	if _, err := os.MkdirTemp(watchDir, "mdpress-serve-*.tmp"); err != nil {
		t.Fatalf("failed to create serve temp dir: %v", err)
	}

	time.Sleep(6 * debounceInterval)
	if got := builds.Load(); got != probeBuilds {
		t.Fatalf("creating output/swap directories triggered %d extra rebuild(s)", got-probeBuilds)
	}

	// Sanity: a real source edit still triggers a rebuild.
	editUntilRebuild(t, srv, mdPath, &builds, probeBuilds)
}

// TestWatchFsnotify_NewDirectoryIsWatched verifies the positive path of the
// directory-Create handler: a regular new directory triggers a rebuild and
// files created inside it afterwards are watched too.
func TestWatchFsnotify_NewDirectoryIsWatched(t *testing.T) {
	t.Parallel()

	watchDir := t.TempDir()
	mdPath := filepath.Join(watchDir, "ch01.md")
	if err := os.WriteFile(mdPath, []byte("# Chapter\n"), 0o644); err != nil {
		t.Fatalf("failed to create source file: %v", err)
	}

	srv := NewServer("127.0.0.1", 0, watchDir, filepath.Join(watchDir, "_book"), discardLogger())
	var builds atomic.Int32
	srv.BuildFunc = func() error {
		builds.Add(1)
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv.startWatching(ctx)

	editUntilRebuild(t, srv, mdPath, &builds, 0)

	// GitBook creates its assets directory when the first upload arrives.
	prev := builds.Load()
	newDir := filepath.Join(watchDir, ".gitbook", "assets")
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		t.Fatalf("failed to create new dir: %v", err)
	}
	waitForCondition(t, eventTimeout, func() bool { return builds.Load() > prev }, "rebuild after new directory")

	// Let the directory-creation burst settle, then verify a file created
	// inside the new directory is watched as well.
	waitBuildsSettled(t, &builds)
	editUntilRebuild(t, srv, filepath.Join(newDir, "data.csv"), &builds, builds.Load())
}

func TestWatchFilesPolling_TriggersRebuildOnChange(t *testing.T) {
	t.Parallel()

	watchDir := t.TempDir()
	mdPath := filepath.Join(watchDir, "ch01.md")
	if err := os.WriteFile(mdPath, []byte("# Chapter\n"), 0o644); err != nil {
		t.Fatalf("failed to create source file: %v", err)
	}

	srv := NewServer("127.0.0.1", 0, watchDir, filepath.Join(watchDir, "_book"), discardLogger())
	var builds atomic.Int32
	srv.BuildFunc = func() error {
		builds.Add(1)
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv.startPolling(ctx)

	deadline := time.Now().Add(10 * time.Second)
	for builds.Load() == 0 && time.Now().Before(deadline) {
		content := fmt.Sprintf("# Chapter\n\nedit %d\n", time.Now().UnixNano())
		if err := os.WriteFile(mdPath, []byte(content), 0o644); err != nil {
			t.Fatalf("failed to edit source file: %v", err)
		}
		time.Sleep(fileWatcherInterval + debounceInterval)
	}
	if builds.Load() == 0 {
		t.Fatal("polling watcher never triggered a rebuild")
	}
}

func TestScanModTimes_SkipsGeneratedOutputDirs(t *testing.T) {
	t.Parallel()

	watchDir := t.TempDir()
	for _, dir := range []string{"_book", "_book.old", "_output", "guide_site", "mdpress-serve-42.tmp"} {
		if err := os.MkdirAll(filepath.Join(watchDir, dir), 0o755); err != nil {
			t.Fatalf("failed to create %s: %v", dir, err)
		}
		if err := os.WriteFile(filepath.Join(watchDir, dir, "inside.md"), []byte("# x\n"), 0o644); err != nil {
			t.Fatalf("failed to write file in %s: %v", dir, err)
		}
	}
	realMD := filepath.Join(watchDir, "real.md")
	if err := os.WriteFile(realMD, []byte("# real\n"), 0o644); err != nil {
		t.Fatalf("failed to create source file: %v", err)
	}

	srv := NewServer("127.0.0.1", 0, watchDir, filepath.Join(watchDir, "_book"), discardLogger())
	modTimes := make(map[string]time.Time)
	srv.scanModTimes(modTimes)

	if _, ok := modTimes[realMD]; !ok {
		t.Errorf("scanModTimes should record %s", realMD)
	}
	if len(modTimes) != 1 {
		t.Errorf("scanModTimes should record only the real source file, got %d entries: %v", len(modTimes), modTimes)
	}
}

func TestPollingWatchesGitBookAssets(t *testing.T) {
	root := t.TempDir()
	srv := NewServer("127.0.0.1", 0, root, filepath.Join(root, "_book"), discardLogger())
	assetDir := filepath.Join(root, ".gitbook", "assets")
	if err := os.MkdirAll(assetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	asset := filepath.Join(assetDir, "data.CSV")
	for _, path := range []string{asset, filepath.Join(root, ".gitbook", "config.json")} {
		if err := os.WriteFile(path, []byte("initial"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	baseline := make(map[string]time.Time)
	srv.scanModTimes(baseline)
	if _, ok := baseline[asset]; !ok || len(baseline) != 1 {
		t.Fatalf("expected only the public attachment to be watched, got %v", baseline)
	}
	if err := os.Remove(asset); err != nil {
		t.Fatal(err)
	}
	if changed, path := srv.checkForChanges(baseline); !changed || path != asset || len(baseline) != 0 {
		t.Fatalf("expected only an attachment removal, got changed=%t path=%q files=%v", changed, path, baseline)
	}
}

func TestPollingAttachmentAndCSSNeedFullReload(t *testing.T) {
	root := t.TempDir()
	srv := NewServer("127.0.0.1", 0, root, filepath.Join(root, "_book"), discardLogger())
	times := make(map[string]time.Time)
	for _, name := range []string{"a.css", "data.csv"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if changed, file := srv.checkForChanges(times); !changed || filepath.Base(file) != "data.csv" {
		t.Fatalf("mixed edits must reload the page and its download links, got %q", file)
	}
}

// TestWatchFsnotify_DeletionTriggersRebuild covers chapter removal: the
// fsnotify event mask used to accept only Write|Create, so deleting or
// renaming a chapter produced no rebuild and the deleted page kept being
// served until some unrelated edit happened to trigger one.
func TestWatchFsnotify_DeletionTriggersRebuild(t *testing.T) {
	t.Parallel()

	watchDir := t.TempDir()
	keepPath := filepath.Join(watchDir, "ch01.md")
	dropPath := filepath.Join(watchDir, "ch02.md")
	for _, p := range []string{keepPath, dropPath} {
		if err := os.WriteFile(p, []byte("# Chapter\n"), 0o644); err != nil {
			t.Fatalf("failed to create source file: %v", err)
		}
	}

	srv := NewServer("127.0.0.1", 0, watchDir, filepath.Join(watchDir, "_book"), discardLogger())
	var builds atomic.Int32
	srv.BuildFunc = func() error {
		builds.Add(1)
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv.startWatching(ctx)

	editUntilRebuild(t, srv, keepPath, &builds, 0)
	waitBuildsSettled(t, &builds)

	prev := builds.Load()
	if err := os.Remove(dropPath); err != nil {
		t.Fatalf("failed to remove chapter: %v", err)
	}
	waitForCondition(t, eventTimeout, func() bool { return builds.Load() > prev }, "rebuild after chapter deletion")
}

func TestEditorRebuildsOnceAndKeepsExternalChanges(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "chapter.md")
	if err := os.WriteFile(path, []byte("Before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewServer("127.0.0.1", 0, dir, t.TempDir(), discardLogger())
	s.Editor = new(SourceEditor)
	s.Editor.SetPages(dir, map[string]string{"chapter.html": "chapter.md"})
	var builds atomic.Int32
	s.BuildFunc = func() error { builds.Add(1); return nil }
	ln, err := s.Listen()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.StartWithListener(ctx, ln) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	waitWatching(t, s, dir)
	times := map[string]time.Time{}
	s.scanModTimes(times)
	origin := "http://" + ln.Addr().String()
	body := fmt.Sprintf(`{"text":"Edited\n","revision":%q}`, revision([]byte("Before\n")))
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, origin+editorPath+"?page=chapter.html", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", origin)
	req.Header.Set("X-Mdpress-Editor", "1")
	start := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save status %d", resp.StatusCode)
	}
	waitForCondition(t, eventTimeout, func() bool { return builds.Load() > 0 }, "editor rebuild")
	if elapsed := time.Since(start); elapsed >= debounceInterval {
		t.Errorf("editor save waited for file debounce: %v", elapsed)
	}
	if changed, _ := s.checkForChanges(times); changed {
		t.Error("polling repeated the editor save")
	}
	waitBuildsSettled(t, &builds)
	if n := builds.Load(); n != 1 {
		t.Errorf("editor save triggered %d builds", n)
	}
	if err := os.WriteFile(path, []byte("External\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitForCondition(t, eventTimeout, func() bool { return builds.Load() >= 2 }, "external edit after editor save")
}

func TestEditorSavePreservesExternalDebounce(t *testing.T) {
	s := NewServer("127.0.0.1", 0, t.TempDir(), t.TempDir(), discardLogger())
	s.debouncedRebuild(t.Context(), "style.css", ".css")
	s.debounceMu.Lock()
	timer := s.debounceTimer
	s.debounceMu.Unlock()
	s.scheduleRebuild(t.Context(), "chapter.md", ".md", 0)
	s.debounceMu.Lock()
	defer s.debounceMu.Unlock()
	defer s.stopDebounceTimer()
	if s.debounceTimer != timer || !s.pendingFullReload {
		t.Error("an editor save must upgrade the pending update without shortening the external writer's quiet period")
	}
}
