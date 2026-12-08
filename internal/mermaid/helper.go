package mermaid

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"

	"github.com/yeasy/mdpress/internal/webkit"
)

// helperEngine draws diagrams with the Mac app's WebKit helper, which needs
// no Chrome. The engine sends it the vendored Mermaid and the same setup and
// render function the Chrome engine uses, so both draw the same picture.
type helperEngine struct {
	helper *webkit.Helper
}

func newHelperEngine(ctx context.Context, path string, startTimeout time.Duration) (Engine, error) {
	// ctx bounds the engine's lifetime: canceling it kills the helper. With
	// no arguments the helper's page can load nothing.
	helper, err := webkit.Start(ctx, path)
	if err != nil {
		return nil, err
	}
	setupCtx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	if _, err := helper.Eval(setupCtx, string(script)+"\n;'loaded'", false); err != nil {
		helper.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("load Mermaid into %s: %w", filepath.Base(path), err)
	}
	v, err := helper.Eval(setupCtx, setupJS, false)
	if err == nil && v != "ok" {
		err = fmt.Errorf("mermaid setup returned %q", v)
	}
	if err != nil {
		helper.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return &helperEngine{helper: helper}, nil
}

func (e *helperEngine) Render(ctx context.Context, id, source string, seed uint32) (string, error) {
	args, err := json.Marshal([]any{id, source, seed})
	if err != nil {
		return "", err
	}
	// A diagram that runs out of time closes the helper; the Renderer starts
	// a fresh one for the next diagram.
	raw, err := e.helper.Eval(ctx, "window.__mdpressRender.apply(null, "+string(args)+")", true)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		return "", err
	}
	return decodeRender(raw)
}

func (e *helperEngine) Close() { e.helper.Close() }
