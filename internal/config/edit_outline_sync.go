package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// summaryLayout is a SUMMARY.md outline as written: its lines, the line of
// each entry, each entry's link as written and the chapter it builds.
type summaryLayout struct {
	lines   []string
	rows    []int
	links   []OutlineChapter // as linked, relative to dir
	entries []OutlineChapter // as built, relative to dir
	dir     string
	nested  bool
}

// OutlineSyncRequest names the unlisted posts to add. With no files it
// proposes every post that looks forgotten.
type OutlineSyncRequest struct {
	Revision string   `json:"revision,omitempty"`
	Files    []string `json:"files,omitempty"`
	All      bool     `json:"all,omitempty"`
	Digest   string   `json:"digest,omitempty"`
}

// OutlineSyncAddition is a post the sync adds and the line written for it.
type OutlineSyncAddition struct {
	File  string `json:"file"`
	Title string `json:"title"`
	Line  int    `json:"line"`
	Text  string `json:"text"`
}

// OutlineSyncChange is a line the sync rewrites, such as a heading's count.
type OutlineSyncChange struct {
	Line   int    `json:"line"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// OutlineSyncPlan is the edit that brings SUMMARY.md in step with new posts.
type OutlineSyncPlan struct {
	Source    string                `json:"source"`
	Revision  string                `json:"revision"`
	Additions []OutlineSyncAddition `json:"additions"`
	Changes   []OutlineSyncChange   `json:"changes"`
	Digest    string                `json:"digest,omitempty"`
}

// summaryCandidate is an unlisted post and the entries it belongs beside.
type summaryCandidate struct {
	file, title string
	unit        string // what the entry links: the post, or its folder
	folder      bool
	siblings    []int // entries linking units in the same directory
}

// PlanOutlineSync proposes adding the posts that sit beside listed ones but
// are missing from SUMMARY.md, each written like its neighbors and placed
// in their order. Supporting files, such as a post's translation or the
// prompts beside it, are left out: they share a listed post's folder.
func PlanOutlineSync(cfg *BookConfig, outlinePath string, req OutlineSyncRequest) (*OutlineSyncPlan, error) {
	plan, _, _, err := planOutlineSync(cfg, outlinePath, req)
	return plan, err
}

// SyncOutline writes the edit PlanOutlineSync proposed, if nothing changed
// since: the request carries the plan's revision and digest.
func SyncOutline(cfg *BookConfig, outlinePath string, req OutlineSyncRequest) (*OutlineSyncPlan, error) {
	if req.Revision == "" || req.Digest == "" {
		return nil, errors.New("review the outline change before applying it")
	}
	plan, doc, updated, err := planOutlineSync(cfg, outlinePath, req)
	if err != nil {
		return nil, err
	}
	if plan.Digest != req.Digest {
		return nil, ErrOutlineConflict
	}
	files := make([]string, 0, len(plan.Additions))
	for _, addition := range plan.Additions {
		files = append(files, addition.File)
	}
	return plan, writeOutline(cfg, outlinePath, doc, updated, files)
}

func planOutlineSync(cfg *BookConfig, outlinePath string, req OutlineSyncRequest) (*OutlineSyncPlan, *outlineSource, []byte, error) {
	doc, err := readOutline(cfg, outlinePath)
	if err != nil {
		return nil, nil, nil, err
	}
	plan := &OutlineSyncPlan{Source: doc.Source, Revision: doc.Revision, Additions: []OutlineSyncAddition{}, Changes: []OutlineSyncChange{}}
	if req.Revision != "" && req.Revision != doc.Revision {
		return nil, nil, nil, ErrOutlineConflict
	}
	layout := doc.summary
	if layout == nil {
		return plan, doc, nil, nil
	}
	candidates := layout.candidates(doc)
	if !req.All {
		wanted := make(map[string]bool, len(req.Files))
		for _, file := range req.Files {
			wanted[file] = true
		}
		kept := candidates[:0]
		for _, c := range candidates {
			if wanted[c.file] {
				kept = append(kept, c)
			}
		}
		if len(kept) != len(req.Files) {
			return nil, nil, nil, ErrOutlineConflict
		}
		candidates = kept
	}
	if len(candidates) == 0 {
		return plan, doc, nil, nil
	}
	updated, err := layout.insert(doc, candidates, plan)
	if err != nil {
		return nil, nil, nil, err
	}
	plan.Digest = outlineDigest(updated)
	return plan, doc, updated, nil
}

// fromSummary turns a link relative to SUMMARY.md into a project path.
func (l *summaryLayout) fromSummary(doc *outlineSource, file string) string {
	if l.nested {
		return path.Join(path.Dir(doc.Source), file)
	}
	return file
}

func (l *summaryLayout) toSummary(doc *outlineSource, file string) string {
	if l.nested {
		if rel, err := filepath.Rel(filepath.FromSlash(path.Dir(doc.Source)), filepath.FromSlash(file)); err == nil {
			return filepath.ToSlash(rel)
		}
	}
	return file
}

// isFolderLink reports whether entry i links a folder rather than its post.
func (l *summaryLayout) isFolderLink(i int) bool {
	return l.links[i].File != l.entries[i].File
}

func (l *summaryLayout) candidates(doc *outlineSource) []summaryCandidate {
	folderUnits := map[string]bool{}
	filesIn := map[string][]int{}   // directory → entries linking a file there
	foldersIn := map[string][]int{} // directory → entries linking a folder there
	for i := range l.links {
		unit := l.fromSummary(doc, l.links[i].File)
		if l.isFolderLink(i) {
			folderUnits[unit] = true
			foldersIn[path.Dir(unit)] = append(foldersIn[path.Dir(unit)], i)
		} else {
			filesIn[path.Dir(unit)] = append(filesIn[path.Dir(unit)], i)
		}
	}
	var out []summaryCandidate
	claimed := map[string]bool{}
	for _, ch := range doc.Unlisted {
		file := ch.File
		inListedFolder := false
		for dir := path.Dir(file); dir != "." && dir != "/"; dir = path.Dir(dir) {
			if folderUnits[dir] {
				inListedFolder = true
				break
			}
		}
		if inListedFolder {
			continue // a listed post's translation, prompts or notes
		}
		dir := path.Dir(file)
		if siblings := filesIn[dir]; len(siblings) > 0 {
			out = append(out, summaryCandidate{file: file, title: ch.Title, unit: file, siblings: siblings})
			continue
		}
		if dir == "." || claimed[dir] {
			continue
		}
		siblings := foldersIn[path.Dir(dir)]
		if len(siblings) == 0 {
			continue
		}
		// Link the new folder only if the build reads it as this post.
		if l.fromSummary(doc, folderChapter(l.dir, l.toSummary(doc, dir))) != file {
			continue
		}
		claimed[dir] = true
		out = append(out, summaryCandidate{file: file, title: ch.Title, unit: dir, folder: true, siblings: siblings})
	}
	return out
}

type summaryInsertion struct {
	offset int // line index the entry goes before
	text   string
	c      summaryCandidate
}

func (l *summaryLayout) insert(doc *outlineSource, candidates []summaryCandidate, plan *OutlineSyncPlan) ([]byte, error) {
	var inserts []summaryInsertion
	for _, c := range candidates {
		anchor, after := l.position(doc, c)
		offset := l.rows[anchor]
		if after {
			end := anchor + 1
			for end < len(l.entries) && l.entries[end].Depth > l.entries[anchor].Depth {
				end++
			}
			offset = l.rows[end-1] + 1
		}
		text, err := l.entryLine(doc, anchor, c)
		if err != nil {
			return nil, err
		}
		inserts = append(inserts, summaryInsertion{offset: offset, text: text, c: c})
	}
	sort.SliceStable(inserts, func(i, j int) bool {
		if inserts[i].offset != inserts[j].offset {
			return inserts[i].offset < inserts[j].offset
		}
		return naturalLess(path.Base(inserts[i].c.unit), path.Base(inserts[j].c.unit))
	})

	counts := l.headingCounts(inserts)
	var b strings.Builder
	next, added := 0, 0
	lineNo := 0
	emit := func(s string) {
		b.WriteString(s)
		lineNo++
	}
	for i, line := range l.lines {
		for next < len(inserts) && inserts[next].offset == i {
			if b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") {
				b.WriteString(lineEnding(l.lines))
			}
			emit(inserts[next].text)
			ins := inserts[next]
			plan.Additions = append(plan.Additions, OutlineSyncAddition{File: ins.c.file, Title: ins.c.title, Line: lineNo,
				Text: strings.TrimRight(ins.text, "\r\n")})
			next++
			added++
		}
		if after, ok := counts[i]; ok {
			plan.Changes = append(plan.Changes, OutlineSyncChange{Line: lineNo + 1, Before: strings.TrimRight(line, "\r\n"),
				After: strings.TrimRight(after, "\r\n")})
			line = after
		}
		emit(line)
	}
	for ; next < len(inserts); next++ {
		if b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") {
			b.WriteString(lineEnding(l.lines))
		}
		emit(inserts[next].text)
		ins := inserts[next]
		plan.Additions = append(plan.Additions, OutlineSyncAddition{File: ins.c.file, Title: ins.c.title, Line: lineNo,
			Text: strings.TrimRight(ins.text, "\r\n")})
	}
	updated := b.String()
	if len(updated) > maxOutlineSize {
		return nil, errors.New("the resulting chapter list exceeds 10 MiB")
	}
	if err := l.verify(doc, updated, inserts); err != nil {
		return nil, err
	}
	return []byte(updated), nil
}

// position finds the sibling the new entry goes beside, keeping the
// siblings' order, whether ascending or newest first.
func (l *summaryLayout) position(doc *outlineSource, c summaryCandidate) (anchor int, after bool) {
	sibs := c.siblings
	name := path.Base(c.unit)
	base := func(i int) string { return path.Base(l.fromSummary(doc, l.links[i].File)) }
	descending := len(sibs) > 1 && naturalLess(base(sibs[len(sibs)-1]), base(sibs[0]))
	for _, i := range sibs {
		if descending && naturalLess(base(i), name) || !descending && naturalLess(name, base(i)) {
			return i, false
		}
	}
	return sibs[len(sibs)-1], true
}

// entryLine writes the new entry the way its neighbor is written: the same
// indentation, list marker and icon, a folder link for a folder, and a title
// that is the folder or file name when the neighbor's is.
func (l *summaryLayout) entryLine(doc *outlineSource, anchor int, c summaryCandidate) (string, error) {
	line := l.lines[l.rows[anchor]]
	body := strings.TrimRight(line, "\r\n")
	trimmed := strings.TrimLeft(body, " \t")
	rest, ok := cutListMarker(trimmed)
	if !ok {
		return "", fmt.Errorf("%w: unexpected entry in %s", ErrOutlineUnsupported, doc.Source)
	}
	rest = cutLeadingIcon(rest)
	prefix := body[:len(body)-len(rest)]
	_, dest, ok := parseSummaryItem(trimmed)
	if !ok {
		return "", fmt.Errorf("%w: unexpected entry in %s", ErrOutlineUnsupported, doc.Source)
	}

	title := c.title
	anchorUnit := l.links[anchor].File
	stem := func(name string) string {
		if ext := path.Ext(name); isChapterMarkdown(name) {
			return strings.TrimSuffix(name, ext)
		}
		return name
	}
	if l.links[anchor].Title == stem(path.Base(anchorUnit)) {
		title = stem(path.Base(c.unit))
	}
	title = strings.TrimSpace(title)
	if title == "" || strings.IndexFunc(title, unicode.IsControl) >= 0 {
		title = stem(path.Base(c.unit))
	}

	link := l.toSummary(doc, c.unit)
	if c.folder && strings.HasSuffix(strings.SplitN(dest, "#", 2)[0], "/") {
		link += "/"
	}
	if strings.Contains(dest, "%") || strings.ContainsAny(link, " ()[]<>%#?") {
		link = strings.NewReplacer("(", "%28", ")", "%29", ":", "%3A").Replace((&url.URL{Path: link}).EscapedPath())
	}
	escaped := strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]").Replace(title)
	return prefix + "[" + escaped + "](" + link + ")" + lineEnding(l.lines), nil
}

var headingCountPattern = regexp.MustCompile(`^(.*[(（]\s*)(\d+)(\s*[^()（）\d]{0,12}[)）]\s*)$`)

// headingCounts updates a heading such as "## 2026 (32 篇)" when its number
// counts the entries under it, so the count stays true after the sync.
func (l *summaryLayout) headingCounts(inserts []summaryInsertion) map[int]string {
	headingOf := func(offset int) int {
		for i := offset - 1; i >= 0; i-- {
			if strings.HasPrefix(strings.TrimSpace(l.lines[i]), "#") {
				return i
			}
		}
		return -1
	}
	added := map[int]int{}
	for _, ins := range inserts {
		if h := headingOf(ins.offset); h >= 0 {
			added[h]++
		}
	}
	out := map[int]string{}
	for h, n := range added {
		body := strings.TrimRight(l.lines[h], "\r\n")
		m := headingCountPattern.FindStringSubmatch(body)
		if m == nil {
			continue
		}
		count, err := strconv.Atoi(m[2])
		if err != nil {
			continue
		}
		listed := 0
		for _, row := range l.rows {
			if row > h && headingOf(row+1) == h {
				listed++
			}
		}
		if listed != count {
			continue
		}
		out[h] = m[1] + strconv.Itoa(count+n) + m[3] + l.lines[h][len(body):]
	}
	return out
}

// verify reads the new document the way the build will: every listed
// chapter stays where it was, and each new one builds the intended post.
func (l *summaryLayout) verify(doc *outlineSource, updated string, inserts []summaryInsertion) error {
	parsed, err := parseSummaryReader(strings.NewReader(updated), nil)
	if err != nil {
		return err
	}
	resolveFolderChapters(l.dir, parsed)
	got := outlineChapters(parsed)
	if len(got) != len(l.entries)+len(inserts) {
		return fmt.Errorf("%w: the sync would change other entries in %s", ErrOutlineUnsupported, doc.Source)
	}
	added := map[string]bool{}
	for _, ins := range inserts {
		added[l.toSummary(doc, ins.c.file)] = true
	}
	j := 0
	for _, ch := range got {
		if added[ch.File] {
			delete(added, ch.File)
			continue
		}
		if j >= len(l.entries) || ch != l.entries[j] {
			return fmt.Errorf("%w: the sync would change other entries in %s", ErrOutlineUnsupported, doc.Source)
		}
		j++
	}
	if len(added) != 0 || j != len(l.entries) {
		return fmt.Errorf("%w: the sync would change other entries in %s", ErrOutlineUnsupported, doc.Source)
	}
	return nil
}

func lineEnding(lines []string) string {
	for _, line := range lines {
		if strings.HasSuffix(line, "\r\n") {
			return "\r\n"
		}
	}
	return "\n"
}

// naturalLess orders names with their numbers read as numbers, so "9_a"
// comes before "10_b".
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		da, db := leadingDigits(a), leadingDigits(b)
		if da != "" && db != "" {
			ta, tb := strings.TrimLeft(da, "0"), strings.TrimLeft(db, "0")
			if len(ta) != len(tb) {
				return len(ta) < len(tb)
			}
			if ta != tb {
				return ta < tb
			}
			a, b = a[len(da):], b[len(db):]
			continue
		}
		if a[0] != b[0] {
			return a < b
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func leadingDigits(s string) string {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i]
}

// writeOutline replaces the outline with updated, provided it still holds
// what doc read and the added chapter files are still there.
func writeOutline(cfg *BookConfig, outlinePath string, doc *outlineSource, updated []byte, files []string) error {
	book, err := os.OpenRoot(cfg.BaseDir())
	if err != nil {
		return err
	}
	defer book.Close() //nolint:errcheck
	project, err := os.OpenRoot(cfg.outlineRoot(outlinePath))
	if err != nil {
		return err
	}
	defer project.Close() //nolint:errcheck
	dir, err := project.OpenRoot(filepath.Dir(filepath.FromSlash(doc.Source)))
	if err != nil {
		return err
	}
	defer dir.Close() //nolint:errcheck
	name := filepath.Base(doc.Source)
	return replaceOutlineFile(dir, name, doc, updated, book, files)
}
