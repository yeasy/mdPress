package cmd

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/yeasy/mdpress/internal/config"
)

type desktopAttachmentCopy struct {
	Source      string `json:"source"`
	Destination string `json:"destination"`
}

type desktopAttachmentPreview struct {
	Files  []desktopAttachmentCopy `json:"files"`
	Digest string                  `json:"digest"`
}

func desktopPublishAttachments(ctx context.Context, project, configPath string, cfg *config.BookConfig, operation string, input io.Reader, output io.Writer) error {
	var approval struct {
		Digest string `json:"digest"`
	}
	apply := operation == "apply-attachments"
	if apply {
		if err := decodeDesktopPublishRequest(input, &approval); err != nil {
			return err
		}
		if approval.Digest == "" {
			return errors.New("review the attachments before publishing them")
		}
	}
	base, err := os.OpenRoot(project)
	if err != nil {
		return err
	}
	defer base.Close()
	folder, err := filepath.Rel(project, cfg.BaseDir())
	if err != nil {
		return err
	}
	root, err := attachmentDirectory(base, folder, false)
	if err != nil {
		return err
	}
	defer root.Close()
	issues, err := collectPublishIssues(ctx, cfg, configPath)
	if err != nil {
		return err
	}
	selected := make(map[string]bool)
	for _, issue := range issues {
		if issue.Kind == "unpackaged-site-attachment" {
			selected[issue.Target] = true
		}
	}
	names := make([]string, 0, len(selected))
	for name := range selected {
		names = append(names, name)
	}
	sort.Strings(names)
	preview := desktopAttachmentPreview{Files: make([]desktopAttachmentCopy, 0, len(names))}
	digest := sha256.New()
	checksums := make([]string, 0, len(names))
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		copy := desktopAttachmentCopy{Source: filepath.ToSlash(filepath.Join(folder, name)), Destination: filepath.ToSlash(filepath.Join(folder, "static", name))}
		sum, err := copyAndHashAttachment(root, name, io.Discard)
		if err != nil {
			return err
		}
		if err := json.NewEncoder(digest).Encode([]string{copy.Source, copy.Destination, sum}); err != nil {
			return err
		}
		checksums = append(checksums, sum)
		preview.Files = append(preview.Files, copy)
	}
	preview.Digest = hex.EncodeToString(digest.Sum(nil))
	if !apply {
		return json.NewEncoder(output).Encode(preview)
	}
	if approval.Digest != preview.Digest || len(names) == 0 {
		return errors.New("the attachments have changed; review the files again")
	}
	return publishReviewedAttachments(ctx, root, names, checksums)
}

func copyAndHashAttachment(root *os.Root, name string, dst io.Writer) (string, error) {
	parent, err := attachmentDirectory(root, filepath.Dir(name), false)
	if err != nil {
		return "", err
	}
	defer parent.Close()
	leaf := filepath.Base(name)
	info, err := parent.Lstat(leaf)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s must be a regular file, not a symbolic link", name)
	}
	source, err := parent.Open(leaf)
	if err != nil {
		return "", err
	}
	defer source.Close()
	opened, err := source.Stat()
	if err != nil {
		return "", err
	}
	if !os.SameFile(info, opened) {
		return "", fmt.Errorf("%s changed while opening", name)
	}
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(dst, hash), source); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// Pin each directory by identity without following symlinks along the path.
func attachmentDirectory(root *os.Root, name string, create bool) (*os.Root, error) {
	if !filepath.IsLocal(name) {
		return nil, fmt.Errorf("path outside the book: %s", name)
	}
	if name == "." {
		return root.OpenRoot(".")
	}
	parent := filepath.Dir(name)
	if parent != "." {
		dir, err := attachmentDirectory(root, parent, create)
		if err != nil {
			return nil, err
		}
		defer dir.Close()
		root, name = dir, filepath.Base(name)
	}
	if create {
		if err := root.Mkdir(name, 0755); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s must be a real directory", name)
	}
	dir, err := root.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	actual, err := dir.Stat(".")
	if err != nil || !os.SameFile(info, actual) {
		dir.Close()
		return nil, fmt.Errorf("directory %s changed during publication", name)
	}
	return dir, nil
}

func publishReviewedAttachments(ctx context.Context, root *os.Root, names, checksums []string) (err error) {
	type stagedCopy struct {
		dir          *os.Root
		temp, target string
		linked       bool
	}
	var files []*stagedCopy
	defer func() {
		for _, file := range files {
			if err != nil && file.linked {
				staged, e1 := file.dir.Lstat(file.temp)
				target, e2 := file.dir.Lstat(file.target)
				if e1 == nil && e2 == nil && os.SameFile(staged, target) {
					if undoErr := file.dir.Remove(file.target); undoErr != nil {
						err = errors.Join(err, undoErr)
					}
				}
			}
			_ = file.dir.Remove(file.temp)
			_ = file.dir.Close()
		}
	}()
	for i, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		dir, err := attachmentDirectory(root, filepath.Join("static", filepath.Dir(name)), true)
		if err != nil {
			return err
		}
		file := &stagedCopy{dir: dir, temp: ".mdpress-" + rand.Text(), target: filepath.Base(name)}
		dst, err := dir.OpenFile(file.temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err != nil {
			dir.Close()
			return err
		}
		files = append(files, file)
		sum, err := copyAndHashAttachment(root, name, dst)
		closeErr := dst.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if sum != checksums[i] {
			return fmt.Errorf("%s changed during publication", name)
		}
	}
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Hard linking publishes complete bytes atomically and refuses to overwrite.
		if err := file.dir.Link(file.temp, file.target); err != nil {
			if errors.Is(err, os.ErrExist) {
				return fmt.Errorf("download %s already exists: %w", file.target, err)
			}
			return fmt.Errorf("could not install %s: %w; automatic copying requires hard links on this volume. You can copy the reviewed files into static/ manually", file.target, err)
		}
		file.linked = true
	}
	return nil
}
