package bookshare

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
)

const (
	maxArchiveSize   = 64 << 20
	maxSnapshotSize  = 128 << 20
	maxFileSize      = 32 << 20
	maxSnapshotFiles = 8192
	htmlType         = "text/html; charset=utf-8"
	scriptType       = "text/javascript; charset=utf-8"
	jsonType         = "application/json; charset=utf-8"
)

type asset struct {
	contentType string
	data        []byte
}

func loadSnapshot(archive []byte, presenceScript string) (map[string]asset, error) {
	if len(archive) == 0 || len(archive) > maxArchiveSize {
		return nil, errors.New("invalid reading snapshot size")
	}
	z, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, fmt.Errorf("read reading snapshot: %w", err)
	}
	if len(z.File) > maxSnapshotFiles {
		return nil, errors.New("reading snapshot has too many files")
	}

	assets := make(map[string]asset, len(z.File))
	remaining := uint64(maxSnapshotSize)
	for _, file := range z.File {
		mediaType := snapshotMediaType(file.Name)
		if !file.Mode().IsRegular() || mediaType == "" {
			return nil, fmt.Errorf("unsupported reading snapshot entry %q", file.Name)
		}
		if _, exists := assets[file.Name]; exists {
			return nil, fmt.Errorf("duplicate reading snapshot entry %q", file.Name)
		}
		if file.UncompressedSize64 > remaining || file.UncompressedSize64 > maxFileSize {
			return nil, errors.New("reading snapshot exceeds the expanded size limit")
		}
		data, err := readAsset(file)
		if err != nil {
			return nil, fmt.Errorf("read snapshot entry %q: %w", file.Name, err)
		}
		remaining -= uint64(len(data))
		switch mediaType {
		case scriptType:
			digest := sha256.Sum256(data)
			if file.Name != "assets/mdpress-"+hex.EncodeToString(digest[:8])+".js" {
				return nil, fmt.Errorf("invalid shared reader script %q", file.Name)
			}
		case htmlType:
			data, err = withPresenceScript(data, presenceScript)
			if err != nil {
				return nil, fmt.Errorf("prepare snapshot page %q: %w", file.Name, err)
			}
		}
		assets[file.Name] = asset{contentType: mediaType, data: data}
	}
	if _, ok := assets["index.html"]; !ok {
		return nil, errors.New("reading snapshot has no index page")
	}
	return assets, nil
}

func readAsset(file *zip.File) ([]byte, error) {
	r, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, maxFileSize+1))
	if err != nil {
		return nil, err
	}
	if uint64(len(data)) != file.UncompressedSize64 {
		return nil, errors.New("entry length differs from the archive declaration")
	}
	return data, nil
}

// The archive contains machine-generated site URLs. Filesystem names, hidden
// entries and reserved HTTP routes are deliberately outside that vocabulary.
func snapshotMediaType(name string) string {
	if !fs.ValidPath(name) || len(name) > 240 || strings.ContainsAny(name, "\\:%?#") {
		return ""
	}
	for _, c := range name {
		if c < 0x20 || c == 0x7f {
			return ""
		}
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") || strings.HasPrefix(part, "_") {
			return ""
		}
	}
	if name == "search-index.json" {
		return jsonType
	}
	if path.Ext(name) == ".html" && !strings.HasPrefix(name, "assets/") {
		return htmlType
	}
	if !strings.HasPrefix(name, "assets/") {
		return ""
	}
	switch path.Ext(name) {
	case ".css":
		return "text/css; charset=utf-8"
	case ".js":
		return scriptType
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".woff":
		return "font/woff"
	case ".woff2":
		return "font/woff2"
	}
	return ""
}

func withPresenceScript(data []byte, src string) ([]byte, error) {
	at := bytes.LastIndex(data, []byte("</head>"))
	if at < 0 {
		return nil, errors.New("page has no closing head tag")
	}
	tag := `<script defer src="` + src + `"></script>`
	out := make([]byte, 0, len(data)+len(tag))
	out = append(out, data[:at]...)
	out = append(out, tag...)
	return append(out, data[at:]...), nil
}
