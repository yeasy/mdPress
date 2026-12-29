package config

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"

	"github.com/yeasy/mdpress/internal/markdown"
)

// IsAutomaticMarkdown checks a conventional file such as README.md or
// GLOSSARY.md before using it as a source of content, metadata or navigation.
// Explicitly configured files do not go through this fallback.
func IsAutomaticMarkdown(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() &&
		!IsWorkingNotesDirectory(filepath.Dir(path)) && !IsWorkingNote(path)
}

// IsWorkingNote suppresses generated answers in automatic chapter discovery.
// A writer can still select one explicitly. The same folder can contain the
// writer's own chapters, and earlier releases did not create a directory marker.
func IsWorkingNote(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	// Read just the header. For ordinary Markdown this is a single buffered read.
	r := bufio.NewReader(io.LimitReader(f, 1<<20))
	line, err := r.ReadSlice('\n')
	if err != nil || string(bytes.TrimRight(bytes.TrimPrefix(line, []byte("\xef\xbb\xbf")), "\r\n")) != "---" {
		return false
	}
	var header bytes.Buffer
	header.Write(line)
	for {
		line, err := r.ReadBytes('\n')
		header.Write(line)
		end := bytes.TrimRight(line, "\r\n")
		if bytes.Equal(end, []byte("---")) || bytes.Equal(end, []byte("...")) {
			return markdown.IsAssistantNote(header.Bytes())
		}
		if err != nil {
			return false
		}
	}
}
