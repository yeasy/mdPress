package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// extractLocalDocument indexes the exact bytes the caller read. No image
// downloads or intermediate files are needed to extract the text.
func extractLocalDocument(ctx context.Context, ext string, data []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	switch strings.ToLower(ext) {
	case ".html", ".htm", ".xhtml":
		if len(data) > maxDesktopExtractHTMLBytes {
			return "", errors.New("HTML file exceeds the 32 MB limit")
		}
		md, _, _, err := extractHTMLDocument("", data)
		return md, err
	case ".epub":
		members, err := readEPUBArchive(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return "", err
		}
		md, _, _, err := extractEPUBChapters(ctx, "EPUB", members)
		return md, err
	default:
		return "", fmt.Errorf("unsupported document extension %q", ext)
	}
}

func readLocalDocument(source string, limit int64) ([]byte, error) {
	// Avoid blocking on a named pipe. Check the opened file again for its
	// actual size and bound the read even if the file changes.
	info, err := os.Stat(source)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("expected a regular file")
	}
	f, err := os.Open(source)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("expected a regular file up to %d MiB", limit>>20)
	}
	data := make([]byte, info.Size()+1)
	n, err := io.ReadFull(f, data)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	if int64(n) != info.Size() {
		return nil, errors.New("file size changed during extraction")
	}
	return data[:n], nil
}
