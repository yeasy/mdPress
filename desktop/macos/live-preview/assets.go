// Package livepreview makes the desktop Markdown editor available to the local web preview.
package livepreview

import (
	_ "embed"
	"strings"
)

//go:embed editor.bundle.js
var editorBundle string

//go:embed THIRD-PARTY-NOTICES.txt
var notices string

// Script returns the editor bundle with its third-party notices.
func Script() string {
	return "// " + strings.ReplaceAll(strings.TrimRight(notices, "\n"), "\n", "\n// ") + "\n" + editorBundle
}
