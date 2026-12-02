package cmd

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/pkg/utils"
)

const moveUndoLimit = 48 << 20

var errMoveConflict = errors.New("project files changed; check the current files before trying again")

type moveChange struct {
	file   string
	before []byte
	after  []byte
}

type moveUndo struct {
	From    string         `json:"from"`
	To      string         `json:"to"`
	Changes []moveUndoFile `json:"changes"`
}

type moveUndoFile struct {
	File   string `json:"file"`
	Before []byte `json:"before"`
	Digest string `json:"digest"`
}

func moveFileDigest(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func (preview *manuscriptMovePreview) changeDigest() string {
	digest := sha256.New()
	_, _ = fmt.Fprintf(digest, "%q %q\n", preview.From, preview.To)
	for _, change := range preview.changes {
		_, _ = fmt.Fprintf(digest, "%q %s %s\n", change.file, moveFileDigest(change.before), moveFileDigest(change.after))
	}
	return hex.EncodeToString(digest.Sum(nil))
}

func (preview *manuscriptMovePreview) prepareOutlineChange(root *os.Root, cfg *config.BookConfig) error {
	outline := preview.Outline
	if outline.After == "" {
		return errors.New("keep the destination inside the book’s content folder to update its outline")
	}
	if strings.EqualFold(path.Ext(outline.File), ".md") {
		for _, edit := range preview.changes {
			if edit.file == outline.File && !bytes.Equal(edit.before, edit.after) {
				return nil
			}
		}
		return errors.New("the outline link could not be updated safely")
	}
	before, ok := readGraphNote(root, outline.File, 2<<20)
	if !ok {
		return errors.New("the outline must be a readable local file of at most 2 MiB")
	}
	after, err := config.RewriteOutlinePath(cfg, before, outline.Before, outline.After)
	if err != nil {
		return fmt.Errorf("update %s directly before moving: %w", outline.File, err)
	}
	preview.changes = append(preview.changes, moveChange{file: outline.File, before: before, after: after})
	return nil
}

type moveSplice struct {
	start int
	end   int
	text  string
}

var moveDestinationPrefix = regexp.MustCompile(`(?:\]\([ \t]*<?|(?i:\b(?:href|src)[ \t]*=[ \t]*['"]?)|^[ \t]{0,3}\[[^\r\n\]]+\]:[ \t]*<?)$`)
var moveDefinitionPrefix = regexp.MustCompile(`^[ \t]{0,3}\[[^\r\n\]]+\]:[ \t]*<?$`)

func rewriteMoveReferences(raw []byte, references []moveReference) ([]byte, error) {
	if len(references) == 0 {
		return raw, nil
	}
	// Keep original byte offsets, including CRLF, as the validation AST works
	// with LF-normalized lines.
	var lines []int
	lines = append(lines, 0)
	for i, b := range raw {
		if b == '\n' || b == '\r' && (i+1 == len(raw) || raw[i+1] != '\n') {
			lines = append(lines, i+1)
		}
	}
	lines = append(lines, len(raw))
	type target struct {
		line int
		from string
		to   string
	}
	counts := make(map[target]int)
	for _, reference := range references {
		counts[target{line: reference.Line, from: reference.Before, to: reference.After}]++
	}
	splices := make(map[int]moveSplice)
	for target, count := range counts {
		if target.line <= 0 || target.line >= len(lines) {
			return nil, errMoveConflict
		}
		start := lines[target.line-1]
		end := lines[target.line]
		matches := findMoveSplices(raw[start:end], target.from, target.to, moveDestinationPrefix)
		if len(matches) == 0 {
			// Reference-style links can share a definition on a different line.
			for i := 1; i < len(lines); i++ {
				lineStart := lines[i-1]
				for _, match := range findMoveSplices(raw[lineStart:lines[i]], target.from, target.to, moveDefinitionPrefix) {
					matches = append(matches, moveSplice{lineStart + match.start, lineStart + match.end, match.text})
				}
			}
			if len(matches) != 1 {
				return nil, errMoveConflict
			}
			start = 0
		} else if len(matches) != count {
			return nil, errMoveConflict
		}
		for _, match := range matches {
			s := moveSplice{start + match.start, start + match.end, match.text}
			if existing, ok := splices[s.start]; ok && existing != s {
				return nil, errMoveConflict
			}
			splices[s.start] = s
		}
	}
	var updated bytes.Buffer
	position := 0
	var offsets []int
	for offset := range splices {
		offsets = append(offsets, offset)
	}
	slices.Sort(offsets)
	for _, offset := range offsets {
		splice := splices[offset]
		if splice.start < position {
			return nil, errMoveConflict
		}
		_, _ = updated.Write(raw[position:splice.start])
		_, _ = updated.WriteString(splice.text)
		position = splice.end
	}
	_, _ = updated.Write(raw[position:])
	return updated.Bytes(), nil
}

func findMoveSplices(line []byte, from, to string, prefix *regexp.Regexp) []moveSplice {
	forms := []string{from}
	if decoded, err := url.PathUnescape(from); err == nil && decoded != from {
		forms = append(forms, decoded)
	}
	var splices []moveSplice
	for _, spelling := range forms {
		if spelling == "" {
			continue
		}
		for offset := 0; offset < len(line); {
			match := bytes.Index(line[offset:], []byte(spelling))
			if match < 0 {
				break
			}
			start := offset + match
			end := start + len(spelling)
			offset = end
			if prefix.Match(line[:start]) && (end == len(line) || bytes.ContainsAny(line[end:end+1], "\t \r\n>)'\"")) {
				splices = append(splices, moveSplice{start, end, to})
			}
		}
	}
	return splices
}

func applyManuscriptMove(ctx context.Context, project string, preview *manuscriptMovePreview) (*moveUndo, error) {
	undo := &moveUndo{From: preview.To, To: preview.From}
	for _, change := range preview.changes {
		file := change.file
		if file == preview.From {
			file = preview.To
		}
		undo.Changes = append(undo.Changes, moveUndoFile{File: file, Before: change.before, Digest: moveFileDigest(change.after)})
	}
	payload, err := json.Marshal(undo)
	if err != nil || len(payload)+1 > moveUndoLimit {
		return nil, errors.New("the move is too large to retain its undo information")
	}
	if err := carryOutMove(ctx, project, preview.From, preview.To, preview.changes); err != nil {
		return nil, err
	}
	return undo, nil
}

func undoManuscriptMove(ctx context.Context, project string, input io.Reader) error {
	var undo moveUndo
	if err := decodeDesktopPublishRequestSize(input, &undo, moveUndoLimit); err != nil {
		return err
	}
	if !movableMarkdownPath(undo.From) || !movableMarkdownPath(undo.To) || undo.From == undo.To {
		return errMoveConflict
	}
	root, err := os.OpenRoot(project)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck
	seen := make(map[string]bool)
	var changes []moveChange
	for _, change := range undo.Changes {
		name := change.File
		extension := strings.ToLower(path.Ext(name))
		if (!movableMarkdownPath(name) && extension != ".yaml" && extension != ".yml") ||
			!filepath.IsLocal(filepath.FromSlash(name)) || name != path.Clean(name) || seen[strings.ToLower(name)] {
			return errMoveConflict
		}
		seen[strings.ToLower(name)] = true
		current, ok := readGraphNote(root, name, 4<<20)
		if !ok || moveFileDigest(current) != change.Digest {
			return errMoveConflict
		}
		changes = append(changes, moveChange{file: name, before: current, after: change.Before})
	}
	return carryOutMove(ctx, project, undo.From, undo.To, changes)
}

func carryOutMove(ctx context.Context, project, from, to string, changes []moveChange) (moveErr error) {
	root, err := os.OpenRoot(project)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck
	modes := make(map[string]os.FileMode)
	var source *moveChange
	for i := range changes {
		change := &changes[i]
		if change.file == from {
			source = change
		}
		info, err := root.Lstat(change.file)
		if err != nil || !info.Mode().IsRegular() || checkMoveBytes(root, change.file, change.before) != nil {
			return errMoveConflict
		}
		modes[change.file] = info.Mode()
	}
	if source == nil {
		return errMoveConflict
	}
	now, err := root.Lstat(to)
	caseOnly := false
	if err == nil {
		old, oldErr := root.Lstat(from)
		caseOnly = oldErr == nil && caseOnlyMove(root, from, to, old, now)
		if !caseOnly {
			return errMoveConflict
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	parent, err := root.OpenRoot(path.Dir(to))
	if err != nil {
		return err
	}
	_ = parent.Close()

	var applied []moveChange
	defer func() {
		if moveErr != nil {
			for i := len(applied) - 1; i >= 0; i-- {
				change := applied[i]
				change.before, change.after = change.after, change.before
				if err := replaceMoveBytes(root, change, modes[change.file]); err != nil {
					moveErr = errors.Join(moveErr, fmt.Errorf("couldn’t restore %s: %w", change.file, err))
				}
			}
		}
	}()
	for _, change := range changes {
		if change.file == from || bytes.Equal(change.before, change.after) {
			continue
		}
		if err := replaceMoveBytes(root, change, modes[change.file]); err != nil {
			return err
		}
		applied = append(applied, change)
	}
	if err := checkMoveBytes(root, from, source.before); err != nil {
		return err
	}
	if caseOnly {
		if err := root.Rename(from, to); err != nil {
			return err
		}
		moved := moveChange{file: to, before: source.before, after: source.after}
		if err := replaceMoveBytes(root, moved, modes[from]); err != nil {
			if checkErr := checkMoveBytes(root, to, source.before); checkErr != nil {
				return errors.Join(err, checkErr)
			}
			return errors.Join(err, root.Rename(to, from))
		}
		return nil
	}
	if err := installMoveDestination(root, to, source.after, modes[from]); err != nil {
		return err
	}
	if err := removeCheckedMoveFile(root, from, source.before); err != nil {
		return errors.Join(err, removeCheckedMoveFile(root, to, source.after))
	}
	return nil
}

func replaceMoveBytes(root *os.Root, change moveChange, mode os.FileMode) error {
	dir, err := root.OpenRoot(path.Dir(change.file))
	if err != nil {
		return err
	}
	defer dir.Close() //nolint:errcheck
	name := path.Base(change.file)
	return utils.ReplaceRootFile(dir, name, mode, change.after, func() error {
		return checkMoveBytes(dir, name, change.before)
	})
}

func checkMoveBytes(root *os.Root, file string, expected []byte) error {
	current, ok := readGraphNote(root, file, len(expected))
	if !ok || !bytes.Equal(current, expected) {
		return errMoveConflict
	}
	return nil
}

func removeCheckedMoveFile(root *os.Root, file string, expected []byte) error {
	if err := checkMoveBytes(root, file, expected); err != nil {
		return err
	}
	return root.Remove(file)
}

func installMoveDestination(root *os.Root, to string, contents []byte, mode os.FileMode) error {
	temp := path.Join(path.Dir(to), ".mdpress-move-"+rand.Text())
	file, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer root.Remove(temp) //nolint:errcheck
	_, err = file.Write(contents)
	if err == nil {
		err = file.Chmod(mode.Perm())
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	// The exclusive link installs a completed sibling file without replacing a
	// destination that appeared after the preview.
	return root.Link(temp, to)
}
