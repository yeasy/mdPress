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
	missing []bool           // the entry's post is gone
	dir     string
	nested  bool
}

// OutlineSyncRequest picks the parts of a sync plan to apply: posts to add
// or entries to point at a renamed post, by the post's file, and entries
// to remove, by the file they listed. All takes the whole plan.
type OutlineSyncRequest struct {
	Revision string   `json:"revision,omitempty"`
	Files    []string `json:"files,omitempty"`
	Remove   []string `json:"remove,omitempty"`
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

// OutlineSyncRename points an entry whose post was renamed at its new name.
type OutlineSyncRename struct {
	File   string `json:"file"`
	From   string `json:"from"`
	Line   int    `json:"line"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// OutlineSyncRemoval drops an entry whose post is gone. Line counts in the
// document as it was.
type OutlineSyncRemoval struct {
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

// OutlineSyncPlan is the edit that brings SUMMARY.md in step with the
// posts on disk. Line numbers count in the new document unless noted.
type OutlineSyncPlan struct {
	Source    string                `json:"source"`
	Revision  string                `json:"revision"`
	Additions []OutlineSyncAddition `json:"additions"`
	Renames   []OutlineSyncRename   `json:"renames"`
	Removals  []OutlineSyncRemoval  `json:"removals"`
	Changes   []OutlineSyncChange   `json:"changes"`
	// Unresolved lists entries whose post is gone but that the sync leaves
	// alone, because they hold other entries.
	Unresolved []string `json:"unresolved"`
	Digest     string   `json:"digest,omitempty"`
}

// summaryCandidate is an unlisted post and the entries it belongs beside.
type summaryCandidate struct {
	file, title string
	unit        string // what the entry links: the post, or its folder
	folder      bool
	siblings    []int // entries linking units in the same directory
}

// PlanOutlineSync proposes the edit that brings SUMMARY.md in step with the
// posts on disk:
//   - a post that sits beside listed ones but is not listed is added, written
//     like its neighbors and placed in their order;
//   - an entry whose post was renamed is pointed at the new name, when the
//     pairing is certain: the same number in front, or the same title;
//   - an entry whose post is gone is removed, unless entries nest under it.
//
// Supporting files, such as a post's translation or the prompts beside it,
// are never offered: they share a listed post's folder. Anything uncertain
// is left as it is.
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
	if plan.Digest != req.Digest || updated == nil {
		return nil, ErrOutlineConflict
	}
	files := make([]string, 0, len(plan.Additions)+len(plan.Renames))
	for _, addition := range plan.Additions {
		files = append(files, addition.File)
	}
	for _, rename := range plan.Renames {
		files = append(files, rename.File)
	}
	return plan, writeOutline(cfg, outlinePath, doc, updated, files)
}

// summaryRename pairs entry i, whose post is gone, with the post it became.
type summaryRename struct {
	entry int
	c     summaryCandidate
}

func planOutlineSync(cfg *BookConfig, outlinePath string, req OutlineSyncRequest) (*OutlineSyncPlan, *outlineSource, []byte, error) {
	doc, err := readOutline(cfg, outlinePath)
	if err != nil {
		return nil, nil, nil, err
	}
	plan := &OutlineSyncPlan{Source: doc.Source, Revision: doc.Revision, Additions: []OutlineSyncAddition{},
		Renames: []OutlineSyncRename{}, Removals: []OutlineSyncRemoval{}, Changes: []OutlineSyncChange{}, Unresolved: []string{}}
	if req.Revision != "" && req.Revision != doc.Revision {
		return nil, nil, nil, ErrOutlineConflict
	}
	l := doc.summary
	if l == nil {
		return plan, doc, nil, nil
	}
	candidates := l.candidates(doc)
	renames, candidates := l.pairRenames(doc, candidates)
	renamed := map[int]bool{}
	for _, r := range renames {
		renamed[r.entry] = true
	}
	var removals []int
	for i, gone := range l.missing {
		if !gone || renamed[i] {
			continue
		}
		if i+1 < len(l.entries) && l.entries[i+1].Depth > l.entries[i].Depth {
			plan.Unresolved = append(plan.Unresolved, l.fromSummary(doc, l.links[i].File))
			continue
		}
		removals = append(removals, i)
	}

	if !req.All {
		wanted := map[string]bool{}
		for _, file := range req.Files {
			wanted[file] = true
		}
		remove := map[string]bool{}
		for _, file := range req.Remove {
			remove[file] = true
		}
		found := 0
		keptCandidates := candidates[:0:0]
		for _, c := range candidates {
			if wanted[c.file] {
				keptCandidates = append(keptCandidates, c)
				found++
			}
		}
		keptRenames := renames[:0:0]
		for _, r := range renames {
			if wanted[r.c.file] {
				keptRenames = append(keptRenames, r)
				found++
			}
		}
		keptRemovals := removals[:0:0]
		for _, i := range removals {
			if remove[l.fromSummary(doc, l.links[i].File)] {
				keptRemovals = append(keptRemovals, i)
				found++
			}
		}
		if found != len(wanted)+len(remove) {
			return nil, nil, nil, ErrOutlineConflict
		}
		candidates, renames, removals = keptCandidates, keptRenames, keptRemovals
	}
	if len(candidates)+len(renames)+len(removals) == 0 {
		return plan, doc, nil, nil
	}
	updated, err := l.rewrite(doc, candidates, renames, removals, plan)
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
// A gone entry links a folder when its link names no Markdown file.
func (l *summaryLayout) isFolderLink(i int) bool {
	if l.missing[i] {
		return !isChapterMarkdown(l.links[i].File)
	}
	return l.links[i].File != l.entries[i].File
}

func (l *summaryLayout) candidates(doc *outlineSource) []summaryCandidate {
	folderUnits := map[string]bool{}
	filesIn := map[string][]int{}   // directory → entries linking a file there
	foldersIn := map[string][]int{} // directory → entries linking a folder there
	for i := range l.links {
		unit := l.fromSummary(doc, l.links[i].File)
		if l.isFolderLink(i) {
			if !l.missing[i] {
				folderUnits[unit] = true
			}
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

// pairRenames matches entries whose post is gone with new posts of the same
// kind in the same directory. A pair needs certainty: the same number in
// front of the name, or the same title, each matching exactly one on both
// sides. Anything else stays a removal and an addition for the author to
// see.
func (l *summaryLayout) pairRenames(doc *outlineSource, candidates []summaryCandidate) ([]summaryRename, []summaryCandidate) {
	type group struct {
		entries []int
		posts   []int
	}
	groups := map[string]*group{}
	key := func(unit string, folder bool) string { return path.Dir(unit) + "\x00" + strconv.FormatBool(folder) }
	for i, gone := range l.missing {
		if gone {
			k := key(l.fromSummary(doc, l.links[i].File), l.isFolderLink(i))
			if groups[k] == nil {
				groups[k] = &group{}
			}
			groups[k].entries = append(groups[k].entries, i)
		}
	}
	for j, c := range candidates {
		if g := groups[key(c.unit, c.folder)]; g != nil {
			g.posts = append(g.posts, j)
		}
	}
	paired := map[int]bool{}
	var renames []summaryRename
	match := func(g *group, entrySig func(int) string, postSig func(int) string) {
		entries, posts := map[string][]int{}, map[string][]int{}
		for _, i := range g.entries {
			if !l.pairedEntry(renames, i) {
				if s := entrySig(i); s != "" {
					entries[s] = append(entries[s], i)
				}
			}
		}
		for _, j := range g.posts {
			if !paired[j] {
				if s := postSig(j); s != "" {
					posts[s] = append(posts[s], j)
				}
			}
		}
		for s, es := range entries {
			if ps := posts[s]; len(es) == 1 && len(ps) == 1 {
				renames = append(renames, summaryRename{entry: es[0], c: candidates[ps[0]]})
				paired[ps[0]] = true
			}
		}
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		g := groups[k]
		if len(g.posts) == 0 {
			continue
		}
		match(g, func(i int) string { return leadingDigits(path.Base(l.links[i].File)) },
			func(j int) string { return leadingDigits(path.Base(candidates[j].unit)) })
		match(g, func(i int) string { return strings.TrimSpace(l.entries[i].Title) },
			func(j int) string { return strings.TrimSpace(candidates[j].title) })
		match(g, func(i int) string { return strings.TrimSpace(l.entries[i].Title) },
			func(j int) string { return stem(path.Base(candidates[j].unit)) })
	}
	rest := candidates[:0:0]
	for j, c := range candidates {
		if !paired[j] {
			rest = append(rest, c)
		}
	}
	sort.Slice(renames, func(a, b int) bool { return renames[a].entry < renames[b].entry })
	return renames, rest
}

func (l *summaryLayout) pairedEntry(renames []summaryRename, i int) bool {
	for _, r := range renames {
		if r.entry == i {
			return true
		}
	}
	return false
}

func stem(name string) string {
	if isChapterMarkdown(name) {
		return strings.TrimSuffix(name, path.Ext(name))
	}
	return name
}

type summaryInsertion struct {
	offset int // line index the entry goes before
	text   string
	c      summaryCandidate
}

func (l *summaryLayout) rewrite(doc *outlineSource, candidates []summaryCandidate, renames []summaryRename, removals []int,
	plan *OutlineSyncPlan) ([]byte, error) {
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
		text, _, err := l.entryLine(doc, anchor, c, c.title)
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

	replaced := map[int]summaryRename{}
	newText := map[int]string{}
	newTitle := map[int]string{}
	for _, r := range renames {
		text, title, err := l.entryLine(doc, r.entry, r.c, l.entries[r.entry].Title)
		if err != nil {
			return nil, err
		}
		replaced[l.rows[r.entry]] = r
		newText[l.rows[r.entry]] = text
		newTitle[r.entry] = title
	}
	removed := map[int]int{}
	for _, i := range removals {
		removed[l.rows[i]] = i
	}
	counts := l.headingCounts(inserts, removals)

	var b strings.Builder
	lineNo := 0
	emit := func(s string) {
		if b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") {
			b.WriteString(lineEnding(l.lines))
		}
		b.WriteString(s)
		lineNo++
	}
	next := 0
	addInserts := func(offset int) {
		for next < len(inserts) && inserts[next].offset == offset {
			ins := inserts[next]
			emit(ins.text)
			plan.Additions = append(plan.Additions, OutlineSyncAddition{File: ins.c.file, Title: ins.c.title, Line: lineNo,
				Text: strings.TrimRight(ins.text, "\r\n")})
			next++
		}
	}
	for i, line := range l.lines {
		addInserts(i)
		if entry, ok := removed[i]; ok {
			plan.Removals = append(plan.Removals, OutlineSyncRemoval{File: l.fromSummary(doc, l.links[entry].File),
				Title: l.entries[entry].Title, Line: i + 1, Text: strings.TrimRight(line, "\r\n")})
			continue
		}
		if r, ok := replaced[i]; ok {
			emit(newText[i])
			plan.Renames = append(plan.Renames, OutlineSyncRename{File: r.c.file, From: l.fromSummary(doc, l.links[r.entry].File),
				Line: lineNo, Before: strings.TrimRight(line, "\r\n"), After: strings.TrimRight(newText[i], "\r\n")})
			continue
		}
		if after, ok := counts[i]; ok {
			emit(after)
			plan.Changes = append(plan.Changes, OutlineSyncChange{Line: lineNo, Before: strings.TrimRight(line, "\r\n"),
				After: strings.TrimRight(after, "\r\n")})
			continue
		}
		emit(line)
	}
	addInserts(len(l.lines))
	updated := b.String()
	if len(updated) > maxOutlineSize {
		return nil, errors.New("the resulting chapter list exceeds 10 MiB")
	}

	// What the build should read afterwards: the same entries in the same
	// places, renamed ones pointing at their posts, removed ones gone.
	expected := make([]OutlineChapter, 0, len(l.entries))
	gone := map[int]bool{}
	for _, i := range removals {
		gone[i] = true
	}
	renamedTo := map[int]summaryRename{}
	for _, r := range renames {
		renamedTo[r.entry] = r
	}
	for i, ch := range l.entries {
		if gone[i] {
			continue
		}
		if r, ok := renamedTo[i]; ok {
			ch = OutlineChapter{File: l.toSummary(doc, r.c.file), Title: newTitle[i], Depth: ch.Depth}
		}
		expected = append(expected, ch)
	}
	if err := l.verify(doc, updated, expected, inserts); err != nil {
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

// entryLine writes an entry for c the way entry anchor is written: the same
// indentation, list marker and icon, a folder link for a folder, and the
// folder or file name as the title when the anchor's title is its name.
// Otherwise the title is fallback.
func (l *summaryLayout) entryLine(doc *outlineSource, anchor int, c summaryCandidate, fallback string) (string, string, error) {
	line := l.lines[l.rows[anchor]]
	body := strings.TrimRight(line, "\r\n")
	trimmed := strings.TrimLeft(body, " \t")
	rest, ok := cutListMarker(trimmed)
	if !ok {
		return "", "", fmt.Errorf("%w: unexpected entry in %s", ErrOutlineUnsupported, doc.Source)
	}
	rest = cutLeadingIcon(rest)
	prefix := body[:len(body)-len(rest)]
	_, dest, ok := parseSummaryItem(trimmed)
	if !ok {
		return "", "", fmt.Errorf("%w: unexpected entry in %s", ErrOutlineUnsupported, doc.Source)
	}

	title := fallback
	if l.links[anchor].Title == stem(path.Base(l.links[anchor].File)) {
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
	return prefix + "[" + escaped + "](" + link + ")" + lineEnding(l.lines), title, nil
}

var headingCountPattern = regexp.MustCompile(`^(.*[(（]\s*)(\d+)(\s*[^()（）\d]{0,12}[)）]\s*)$`)

// headingCounts updates a heading such as "## 2026 (32 篇)" when its number
// counts the entries under it, so the count stays true after the sync.
func (l *summaryLayout) headingCounts(inserts []summaryInsertion, removals []int) map[int]string {
	headingOf := func(offset int) int {
		for i := offset - 1; i >= 0; i-- {
			if strings.HasPrefix(strings.TrimSpace(l.lines[i]), "#") {
				return i
			}
		}
		return -1
	}
	delta := map[int]int{}
	for _, ins := range inserts {
		if h := headingOf(ins.offset); h >= 0 {
			delta[h]++
		}
	}
	for _, i := range removals {
		if h := headingOf(l.rows[i]); h >= 0 {
			delta[h]--
		}
	}
	out := map[int]string{}
	for h, n := range delta {
		body := strings.TrimRight(l.lines[h], "\r\n")
		m := headingCountPattern.FindStringSubmatch(body)
		if n == 0 || m == nil {
			continue
		}
		count, err := strconv.Atoi(m[2])
		if err != nil || count+n < 0 {
			continue
		}
		listed := 0
		for _, row := range l.rows {
			if row > h && headingOf(row) == h {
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

// verify reads the new document the way the build will and checks that it
// lists exactly the expected entries in order, with each addition in place.
func (l *summaryLayout) verify(doc *outlineSource, updated string, expected []OutlineChapter, inserts []summaryInsertion) error {
	parsed, err := parseSummaryReader(strings.NewReader(updated), nil)
	if err != nil {
		return err
	}
	resolveFolderChapters(l.dir, parsed)
	got := outlineChapters(parsed)
	changed := fmt.Errorf("%w: the sync would change other entries in %s", ErrOutlineUnsupported, doc.Source)
	if len(got) != len(expected)+len(inserts) {
		return changed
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
		if j >= len(expected) || ch != expected[j] {
			return changed
		}
		j++
	}
	if len(added) != 0 || j != len(expected) {
		return changed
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
