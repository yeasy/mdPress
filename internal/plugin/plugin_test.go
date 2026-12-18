package plugin_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/plugin"
)

// ---- mock plugin for testing ----

type mockPlugin struct {
	name    string
	hooks   []plugin.Phase
	initErr error
	execFn  func(*plugin.HookContext) (*plugin.HookResult, error)
	cleaned bool
}

func (m *mockPlugin) Name() string        { return m.name }
func (m *mockPlugin) Version() string     { return "0.0.1" }
func (m *mockPlugin) Description() string { return "mock" }
func (m *mockPlugin) Init(_ *config.BookConfig) error {
	return m.initErr
}
func (m *mockPlugin) Hooks() []plugin.Phase { return m.hooks }
func (m *mockPlugin) Execute(ctx *plugin.HookContext) (*plugin.HookResult, error) {
	if m.execFn != nil {
		return m.execFn(ctx)
	}
	return &plugin.HookResult{}, nil
}
func (m *mockPlugin) Cleanup() error {
	m.cleaned = true
	return nil
}

// ---- Manager tests ----

func TestManager_Register_And_RunHook_Passthrough(t *testing.T) {
	mgr := plugin.NewManager()

	called := false
	p := &mockPlugin{
		name:  "noop",
		hooks: []plugin.Phase{plugin.PhaseAfterParse},
		execFn: func(ctx *plugin.HookContext) (*plugin.HookResult, error) {
			called = true
			return &plugin.HookResult{}, nil
		},
	}
	mgr.Register(p)

	ctx := &plugin.HookContext{
		Context:  context.Background(),
		Config:   config.DefaultConfig(),
		Phase:    plugin.PhaseAfterParse,
		Content:  "original",
		Metadata: map[string]any{},
	}
	if err := mgr.RunHook(ctx); err != nil {
		t.Fatalf("RunHook returned unexpected error: %v", err)
	}
	if !called {
		t.Error("plugin was not called for its registered phase")
	}
	// Content should be unchanged when the plugin returns empty Content.
	if ctx.Content != "original" {
		t.Errorf("content changed unexpectedly: got %q", ctx.Content)
	}
}

func TestManager_RunHook_ContentReplacement(t *testing.T) {
	mgr := plugin.NewManager()

	mgr.Register(&mockPlugin{
		name:  "replacer",
		hooks: []plugin.Phase{plugin.PhaseAfterParse},
		execFn: func(ctx *plugin.HookContext) (*plugin.HookResult, error) {
			return &plugin.HookResult{Content: "replaced"}, nil
		},
	})

	ctx := &plugin.HookContext{
		Context:  context.Background(),
		Config:   config.DefaultConfig(),
		Phase:    plugin.PhaseAfterParse,
		Content:  "original",
		Metadata: map[string]any{},
	}
	if err := mgr.RunHook(ctx); err != nil {
		t.Fatal(err)
	}
	if ctx.Content != "replaced" {
		t.Errorf("expected %q, got %q", "replaced", ctx.Content)
	}
}

func TestManager_RunHook_StopPropagation(t *testing.T) {
	mgr := plugin.NewManager()

	secondCalled := false
	mgr.Register(&mockPlugin{
		name:  "stopper",
		hooks: []plugin.Phase{plugin.PhaseAfterParse},
		execFn: func(_ *plugin.HookContext) (*plugin.HookResult, error) {
			return &plugin.HookResult{Stop: true}, nil
		},
	})
	mgr.Register(&mockPlugin{
		name:  "should-not-run",
		hooks: []plugin.Phase{plugin.PhaseAfterParse},
		execFn: func(_ *plugin.HookContext) (*plugin.HookResult, error) {
			secondCalled = true
			return &plugin.HookResult{}, nil
		},
	})

	ctx := &plugin.HookContext{
		Context:  context.Background(),
		Config:   config.DefaultConfig(),
		Phase:    plugin.PhaseAfterParse,
		Metadata: map[string]any{},
	}
	if err := mgr.RunHook(ctx); err != nil {
		t.Fatal(err)
	}
	if secondCalled {
		t.Error("second plugin was called despite Stop=true from first plugin")
	}
}

func TestManager_RunHook_PhaseFilter(t *testing.T) {
	mgr := plugin.NewManager()

	called := false
	mgr.Register(&mockPlugin{
		name:  "only-after-build",
		hooks: []plugin.Phase{plugin.PhaseAfterBuild},
		execFn: func(_ *plugin.HookContext) (*plugin.HookResult, error) {
			called = true
			return &plugin.HookResult{}, nil
		},
	})

	ctx := &plugin.HookContext{
		Context:  context.Background(),
		Config:   config.DefaultConfig(),
		Phase:    plugin.PhaseAfterParse, // different phase
		Metadata: map[string]any{},
	}
	if err := mgr.RunHook(ctx); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Error("plugin was called for a phase it did not register")
	}
}

func TestManager_RunHook_PropagatesError(t *testing.T) {
	mgr := plugin.NewManager()

	sentinel := errors.New("boom")
	mgr.Register(&mockPlugin{
		name:  "failer",
		hooks: []plugin.Phase{plugin.PhaseBeforeBuild},
		execFn: func(_ *plugin.HookContext) (*plugin.HookResult, error) {
			return nil, sentinel
		},
	})

	ctx := &plugin.HookContext{
		Context:  context.Background(),
		Config:   config.DefaultConfig(),
		Phase:    plugin.PhaseBeforeBuild,
		Metadata: map[string]any{},
	}
	err := mgr.RunHook(ctx)
	if err == nil {
		t.Fatal("expected an error but got nil")
	}
	if !errors.Is(err, sentinel) {
		t.Errorf("error chain does not contain sentinel: %v", err)
	}
}

func TestManager_InitAll_Error(t *testing.T) {
	mgr := plugin.NewManager()

	mgr.Register(&mockPlugin{
		name:    "bad-init",
		hooks:   []plugin.Phase{plugin.PhaseAfterParse},
		initErr: errors.New("init failed"),
	})

	// InitAll should surface the init error wrapped in a PluginError.
	// We pass a minimal config; InitAll itself does not call Validate.
	cfg := config.DefaultConfig()
	if err := mgr.InitAll(cfg); err == nil {
		t.Fatal("expected InitAll to return an error")
	}
}

func TestPluginError_Error(t *testing.T) {
	cause := errors.New("boom")
	tests := []struct {
		name string
		err  *plugin.PluginError
		want string
	}{
		{
			name: "with phase",
			err:  &plugin.PluginError{PluginName: "myplugin", Phase: "build", Err: cause},
			want: "plugin myplugin failed at phase build: boom",
		},
		{
			name: "without phase",
			err:  &plugin.PluginError{PluginName: "myplugin", Err: cause},
			want: "plugin myplugin failed during init: boom",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.err.Error()
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
			if !errors.Is(tc.err, cause) {
				t.Error("Unwrap should return the underlying cause")
			}
		})
	}
}

func TestManager_CleanupAll(t *testing.T) {
	mgr := plugin.NewManager()

	p := &mockPlugin{name: "cleanup-test", hooks: []plugin.Phase{plugin.PhaseAfterBuild}}
	mgr.Register(p)

	if err := mgr.CleanupAll(); err != nil {
		t.Fatalf("CleanupAll returned unexpected error: %v", err)
	}
	if !p.cleaned {
		t.Error("plugin Cleanup was not called")
	}
}

func TestPhaseConstants(t *testing.T) {
	// Verify that all seven phase constants are distinct.
	phases := []plugin.Phase{
		plugin.PhaseBeforeBuild,
		plugin.PhaseAfterParse,
		plugin.PhaseBeforeRender,
		plugin.PhaseAfterRender,
		plugin.PhaseAfterBuild,
		plugin.PhaseBeforeServe,
		plugin.PhaseAfterServe,
	}
	seen := map[plugin.Phase]bool{}
	for _, p := range phases {
		if seen[p] {
			t.Errorf("duplicate phase value: %q", p)
		}
		seen[p] = true
	}
	if len(seen) != 7 {
		t.Errorf("expected 7 distinct phases, got %d", len(seen))
	}
}

// TestManager_RunHook_SerializesEachPlugin pins that RunHook may be called
// from several goroutines (after_parse runs in the parallel chapter workers)
// while each plugin still sees one call at a time.
func TestManager_RunHook_SerializesEachPlugin(t *testing.T) {
	mgr := plugin.NewManager()
	var inside, overlaps atomic.Int32
	mgr.Register(&mockPlugin{
		name:  "slow",
		hooks: []plugin.Phase{plugin.PhaseAfterParse},
		execFn: func(ctx *plugin.HookContext) (*plugin.HookResult, error) {
			if inside.Add(1) > 1 {
				overlaps.Add(1)
			}
			time.Sleep(time.Millisecond)
			inside.Add(-1)
			return &plugin.HookResult{Content: ctx.Content + "!"}, nil
		},
	})

	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			ctx := &plugin.HookContext{Context: context.Background(), Phase: plugin.PhaseAfterParse, Content: fmt.Sprint(i)}
			if err := mgr.RunHook(ctx); err != nil || ctx.Content != fmt.Sprint(i)+"!" {
				t.Errorf("chapter %d: content %q, err %v", i, ctx.Content, err)
			}
		})
	}
	wg.Wait()
	if n := overlaps.Load(); n != 0 {
		t.Errorf("the plugin ran %d calls concurrently", n)
	}
}
