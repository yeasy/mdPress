package server

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// liveReloadJS is the browser client: it connects to /__mdpress_ws, reloads
// or hot-swaps CSS on rebuild, and draws the build error and Dev panel.
//
//go:embed assets/livereload.js
var liveReloadJS string

// blockPatchJS puts in only the blocks of a rebuilt chapter that changed. It
// ships with the preview only; the reader calls it when it is there.
//
//go:embed assets/blockpatch.js
var blockPatchJS string

// liveReloadCSS styles the build error and Dev panel the client draws.
//
//go:embed assets/livereload.css
var liveReloadCSS string

// scriptJSON encodes v as a JSON literal that is safe inside an inline
// <script>: "</" is escaped so no value can close the element early.
func scriptJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		// Only strings and string maps are passed; this cannot happen.
		return "null"
	}
	return strings.ReplaceAll(string(b), "</", `<\/`)
}

// liveReloadScript returns the <script> block injected before </body> of
// every HTML page the preview server returns. The embedded client's
// __MDPRESS_*__ placeholders are filled with JSON literals.
func (s *Server) liveReloadScript() string {
	js := strings.NewReplacer(
		"__MDPRESS_SERVE_INFO__", scriptJSON(map[string]string{"address": s.browserURL()}),
		"__MDPRESS_CSS__", scriptJSON(liveReloadCSS),
		"__MDPRESS_MSG_BUILD_START__", scriptJSON(msgTypeBuildStart),
	).Replace(liveReloadJS)
	return "\n<!-- mdpress live reload (WebSocket) -->\n<script>\n" + blockPatchJS + js + "</script>\n"
}
