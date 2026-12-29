package cmd

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/pflag"
	"github.com/yeasy/mdpress/internal/server"
)

func runDelivery(t *testing.T, args ...string) (string, error) {
	t.Helper()
	restoreGlobalFlags(t)
	t.Setenv("MDPRESS_DISABLE_CACHE", "1")
	// Slice flags retain their elements across separate Cobra invocations.
	chapter := buildCmd.Flags().Lookup("chapter").Value.(pflag.SliceValue)
	if err := chapter.Replace(nil); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	rootCmd.SetOut(&output)
	rootCmd.SetArgs(append([]string{"build", "--quiet", "--no-plugins", "--no-cache"}, args...))
	err := rootCmd.Execute()
	return output.String(), err
}

func planDelivery(t *testing.T, args ...string) deliveryManifest {
	t.Helper()
	report, err := runDelivery(t, append(args, "--plan", "--json")...)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	var plan deliveryManifest
	if err := json.Unmarshal([]byte(report), &plan); err != nil {
		t.Fatalf("plan: %s: %v", report, err)
	}
	if plan.Issues == nil || plan.Chapters == nil || plan.Unlisted == nil || plan.Attachments == nil || len(plan.Digest) != 64 {
		t.Fatalf("incomplete desktop response: %s", report)
	}
	return plan
}

func TestDeliveryChaptersAndReview(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	for _, file := range []string{"README.md", "a.md", "b,c.md", "draft.md"} {
		writeTestFile(t, filepath.Join(dir, file), "# "+file+"\n\nChapter "+file+"\n")
	}
	writeTestFile(t, filepath.Join(dir, "README.md"), "# Notes\n\n"+strings.Repeat("English source. ", 100))
	writeTestFile(t, filepath.Join(dir, "b,c.md"), "# 文章\n\nChapter b,c.md\n\n这是从资料库中选取的一篇中文手册，书的语言应从入选章节判断。")
	if all := planDelivery(t, dir, "--format", "html"); len(all.Chapters) != 4 {
		t.Fatalf("all: %+v", all)
	}
	choices := []string{dir, "--chapter=b,c.md", "--chapter=a.md", "--format=html", "--author=编辑"}
	plan := planDelivery(t, choices...)
	if plan.Author != "编辑" || plan.AuthorSource != "override" || len(plan.Chapters) != 2 || plan.Chapters[0].File != "b,c.md" || plan.Chapters[1].File != "a.md" || !slices.Equal(plan.Unlisted, []string{"README.md", "draft.md"}) {
		t.Fatalf("selection: %+v", plan)
	}
	path := filepath.Join(out, "edition.html")
	approved := append(slices.Clone(choices), "--strict", "--expect-digest="+plan.Digest, "--output", path)
	if _, err := runDelivery(t, approved...); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(b, []byte(`lang="zh-CN"`)) || !bytes.Contains(b, []byte("编辑")) || !bytes.Contains(b, []byte("Chapter b,c.md")) || bytes.Contains(b, []byte("draft.md")) || bytes.Contains(b, []byte("README.md")) {
		t.Fatalf("incorrect delivery: %v", err)
	}
	writeTestFile(t, filepath.Join(dir, "a.md"), "# a.md\n\nChanged after review")
	if _, err := runDelivery(t, approved...); err == nil || !strings.Contains(err.Error(), "since review") {
		t.Fatalf("stale review: %v", err)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(after, b) {
		t.Fatal("stale review changed an existing edition")
	}
	for _, args := range [][]string{{"--chapter=../b.md"}, {"--chapter=a.md", "--chapter=a.md"}, {"--chapter=a.md", "--file=a.md"}, {"--attachments=all"}, {"--author=a\nb"}} {
		if _, err := runDelivery(t, append([]string{dir, "--format=html", "--plan"}, args...)...); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	writeTestFile(t, filepath.Join(dir, "SUMMARY.md"), "* [First](a.md)\n")
	if _, err := runDelivery(t, append(choices, "--plan")...); err == nil {
		t.Fatal("overrode a configured outline")
	}
}

func TestDeliveryBylineAndStrictChecks(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(dir, "README.md"), "# Book\n\nAuthor: Original\n")
	writeTestFile(t, filepath.Join(dir, "SUMMARY.md"), "* [Book](README.md)\n")
	if m := planDelivery(t, dir, "--format=html"); m.Author != "Original" || m.AuthorSource != "readme" {
		t.Fatalf("inference: %+v", m)
	}
	writeTestFile(t, filepath.Join(dir, "book.json"), `{"title":"Book","author":"示例作者"}`)
	if m := planDelivery(t, dir, "--format=html"); m.AuthorSource != "example" {
		t.Fatalf("placeholder: %+v", m)
	}
	plan := planDelivery(t, dir, "--format=html,epub", "--author=")
	if plan.Author != "" || plan.AuthorSource != "override" {
		t.Fatalf("anonymous: %+v", plan)
	}
	target := filepath.Join(out, "edition.html")
	if _, err := runDelivery(t, dir, "--author=", "--format=epub,html", "--strict", "--expect-digest="+plan.Digest, "--output", target); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(target)
	if err != nil || bytes.Contains(data, []byte("示例作者")) {
		t.Fatalf("unexpected author: %v", err)
	}
	for _, s := range []string{"[Missing](#unknown)", "![Gone](gone.png)", "[Outside](missing.md)"} {
		writeTestFile(t, filepath.Join(dir, "README.md"), "# Book\n\n"+s+"\n")
		plan := planDelivery(t, dir, "--format=html")
		if len(plan.Issues) == 0 || plan.Issues[0].Severity != "error" || plan.Issues[0].Line != 3 {
			t.Fatalf("missing strict issue: %+v", plan.Issues)
		}
		if _, err := runDelivery(t, dir, "--format=html", "--strict", "--output", target); err == nil {
			t.Fatalf("unreported damage: %s", s)
		}
		after, _ := os.ReadFile(target)
		if !bytes.Equal(data, after) {
			t.Fatal("strict failure replaced the previous edition")
		}
	}
}

func TestDeliveryDownloads(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "static"), 0755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "chapter.md"), "# Article\n\n[Source](paper.pdf#page=3 \"mdpress:source\") [Table](data.csv) [Web](https://example.org/article.pdf) [Note](outside.md \"mdpress:source\")\n")
	writeTestFile(t, filepath.Join(dir, "paper.pdf"), "original")
	writeTestFile(t, filepath.Join(dir, "static", "data.csv"), "download")
	writeTestFile(t, filepath.Join(dir, "static", "CNAME"), "example.org")
	for _, tc := range []struct {
		mode             string
		source, ordinary bool
	}{{"", false, true}, {"references", false, false}, {"include", true, true}} {
		t.Run("mode-"+tc.mode, func(t *testing.T) {
			args := []string{dir, "--format=html,site,epub"}
			if tc.mode != "" {
				args = append(args, "--attachments="+tc.mode)
			}
			plan := planDelivery(t, args...)
			if len(plan.Attachments) != 2 || plan.Attachments[0].Included != tc.source || plan.Attachments[1].Included != tc.ordinary {
				t.Fatalf("wrong download list: %+v", plan)
			}
			base := filepath.Join(out, "book-"+tc.mode)
			if _, err := runDelivery(t, append(args, "--strict", "--expect-digest="+plan.Digest, "--output", base+".html")...); err != nil {
				t.Fatal(err)
			}
			doc, err := os.ReadFile(base + ".html")
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(doc, []byte("Source")) || !bytes.Contains(doc, []byte("https://example.org/article.pdf")) || bytes.Contains(doc, []byte("outside.md")) {
				t.Fatal("lost citation label, exposed local note or damaged an external URL")
			}
			packaged := map[string]bool{}
			z, err := zip.OpenReader(base + ".epub")
			if err != nil {
				t.Fatal(err)
			}
			defer z.Close()
			for _, file := range z.File {
				if !strings.Contains(file.Name, "/downloads/") {
					continue
				}
				r, err := file.Open()
				if err != nil {
					t.Fatal(err)
				}
				b, err := io.ReadAll(r)
				r.Close()
				if err != nil {
					t.Fatal(err)
				}
				packaged[string(b)] = true
			}
			site := map[string]bool{}
			err = filepath.WalkDir(base+"_site", func(p string, e os.DirEntry, err error) error {
				if err != nil || e.IsDir() {
					return err
				}
				b, err := os.ReadFile(p)
				if len(b) < 40 {
					site[string(b)] = true
				}
				return err
			})
			if err != nil || !site["example.org"] {
				t.Fatalf("static site file removed: %v", err)
			}
			for key, want := range map[string]bool{"original": tc.source, "download": tc.ordinary} {
				got := bytes.Contains(doc, []byte(base64.StdEncoding.EncodeToString([]byte(key))))
				if got != want || packaged[key] != want || site[key] != want {
					t.Fatalf("%q: html=%v epub=%v site=%v want=%v", key, got, packaged[key], site[key], want)
				}
			}
		})
	}
}

func TestDeliveryEncodedSourceMarker(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	// No static/ folder: the writer does not need to inventory extra files.
	writeTestFile(t, filepath.Join(dir, "book.yaml"), "book: {title: Book, author: Editor}\nchapters: [a.md]\nmarkdown: {allow_html: true}\n")
	writeTestFile(t, filepath.Join(dir, "a.md"), "# Book\n\n"+`<a href="paper.pdf" title="mdpress&#58;source">Reference</a>`+"\n")
	writeTestFile(t, filepath.Join(dir, "paper.pdf"), "private original")
	base := filepath.Join(out, "edition")
	args := []string{dir, "--format=html,epub,site", "--output", base + ".html"}
	plan := planDelivery(t, args...)
	if len(plan.Attachments) != 1 || plan.Attachments[0].Included || plan.Attachments[0].File != "paper.pdf" {
		t.Fatalf("wrong source selection: %+v", plan.Attachments)
	}
	if _, err := runDelivery(t, append(args, "--strict", "--expect-digest="+plan.Digest)...); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{base + ".html", filepath.Join(base+"_site", "index.html")} {
		page, err := os.ReadFile(name)
		if err != nil || !bytes.Contains(page, []byte("<span>Reference</span>")) || bytes.Contains(page, []byte("paper.pdf")) {
			t.Fatalf("source did not remain a label in %s: %v", name, err)
		}
	}
	if files, err := filepath.Glob(filepath.Join(base+"_site", "assets", "downloads", "*", "paper.pdf")); err != nil || len(files) != 0 {
		t.Fatalf("website received the original: %v, %v", files, err)
	}
	z, err := zip.OpenReader(base + ".epub")
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	for _, file := range z.File {
		if strings.HasSuffix(file.Name, ".pdf") {
			t.Fatalf("EPUB received the original: %s", file.Name)
		}
	}
}

func TestDeliveryRejectsLocalPageDownload(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "book.yaml"), "book: {title: Book, author: Editor}\nchapters: [a.md]\nmarkdown: {allow_html: true}\n")
	writeTestFile(t, filepath.Join(dir, "a.md"), "# Book\n\n"+`<a download href="paper.html">Reference</a>`+"\n")
	writeTestFile(t, filepath.Join(dir, "paper.html"), "original web page")
	for _, format := range []string{"html", "epub", "site"} {
		out := t.TempDir()
		args := []string{dir, "--format=" + format, "--output", out}
		plan := planDelivery(t, args...)
		if len(plan.Attachments) != 1 || plan.Attachments[0].Included || !slices.ContainsFunc(plan.Issues, func(issue server.PublishIssue) bool {
			return issue.Severity == "error" && issue.Kind == "attachment" && strings.Contains(issue.Message, "paper.html")
		}) {
			t.Fatalf("%s promised an unavailable download: %+v", format, plan)
		}
		if _, err := runDelivery(t, append(args, "--strict", "--expect-digest="+plan.Digest)...); err == nil || !strings.Contains(err.Error(), "paper.html") {
			t.Fatalf("%s: missing download error: %v", format, err)
		}
		if files, err := os.ReadDir(out); err != nil || len(files) != 0 {
			t.Fatalf("%s wrote files despite failed review: %v, %v", format, files, err)
		}
	}
}

func TestDeliveryStaticCitationUsesPublishedSpelling(t *testing.T) {
	dir := t.TempDir()
	static := filepath.Join(dir, "static", "资料")
	if err := os.MkdirAll(static, 0755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "book.yaml"), "book: {title: Book, author: Editor}\nchapters: [a.md]\n")
	writeTestFile(t, filepath.Join(static, "甲 文献.pdf"), "original")
	alias := filepath.Join(static, "甲 文献.PDF")
	_, err := os.Stat(alias)
	separate := os.IsNotExist(err)
	if separate {
		writeTestFile(t, alias, "distinct file")
	} else if err != nil {
		t.Fatal(err)
	}
	for _, publish := range []bool{false, true} {
		doc := "# Chapter\n\n" + `[Source](static/资料/甲%20文献.PDF#page=2 "mdpress:source")`
		if publish {
			doc += " [Download](/资料/甲%20文献.pdf#page=2)"
		}
		writeTestFile(t, filepath.Join(dir, "a.md"), doc+"\n")
		out := t.TempDir()
		args := []string{dir, "--format=site", "--output", out}
		plan := planDelivery(t, args...)
		want := map[string]bool{"static/资料/甲 文献.pdf": publish || separate}
		if separate {
			want["static/资料/甲 文献.PDF"] = false
		}
		if len(plan.Attachments) != len(want) {
			t.Fatalf("duplicate or missing files: %+v", plan.Attachments)
		}
		if _, err := runDelivery(t, append(args, "--strict", "--expect-digest="+plan.Digest)...); err != nil {
			t.Fatal(err)
		}
		for _, item := range plan.Attachments {
			included, ok := want[item.File]
			if !ok || item.Included != included {
				t.Fatalf("wrong selection: %+v", plan.Attachments)
			}
			name := filepath.Join(out, strings.TrimPrefix(item.File, "static/"))
			data, err := os.ReadFile(name)
			if included && (err != nil || string(data) != "original") || !included && !os.IsNotExist(err) {
				t.Fatalf("wrong publication for %+v: %q, %v", item, data, err)
			}
		}
	}
}

func TestDeliveryOldNotesAndSingleFile(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "note.md"), "---\nsource: ai-answer\n---\n# Notes\n\n[Page](orig.pdf#page=2) [Web](local.html) [Notes](other.md)\n")
	writeTestFile(t, filepath.Join(dir, "orig.pdf"), "source")
	m := planDelivery(t, dir, "--file=note.md", "--format=html")
	if len(m.Attachments) != 1 || m.Attachments[0].Included || len(m.Issues) != 0 {
		t.Fatalf("legacy note: %+v", m)
	}
	if m.Digest != planDelivery(t, filepath.Join(dir, "note.md"), "--format=html").Digest {
		t.Fatal("single file inputs disagree")
	}
	included := planDelivery(t, dir, "--file=note.md", "--format=html", "--attachments=include")
	writeTestFile(t, filepath.Join(dir, "orig.pdf"), "edited")
	if included.Digest == planDelivery(t, dir, "--file=note.md", "--format=html", "--attachments=include").Digest {
		t.Fatal("changed original escaped review")
	}
}

func TestDeliveryReviewedImagesAndSharedDirectory(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(dir, "guide.md"), "# Guide\n\n![diagram](diagram.svg)\n")
	img := filepath.Join(dir, "diagram.svg")
	writeTestFile(t, img, `<svg width="1" height="2"></svg>`)
	before := planDelivery(t, dir, "--format=html")
	writeTestFile(t, img, `<svg width="1" height="3"></svg>`)
	after := planDelivery(t, dir, "--format=html")
	if before.Digest == after.Digest || before.Chapters[0].Digest == after.Chapters[0].Digest || len(after.Attachments) != 0 {
		t.Fatalf("images are part of the chapter, not a download: %+v", after)
	}
	writeTestFile(t, filepath.Join(out, "old-page.html"), "previous edition")
	mixed := []string{dir, "--format=html,site", "--output", out}
	m := planDelivery(t, mixed...)
	if !slices.ContainsFunc(m.Issues, func(i server.PublishIssue) bool { return i.Kind == "shared-output" && i.Severity == "warning" }) {
		t.Fatalf("no warning for mixed output: %+v", m.Issues)
	}
	if _, err := runDelivery(t, append(mixed, "--attachments=references")...); err == nil || !strings.Contains(err.Error(), "old pages") {
		t.Fatalf("expected a clean output hint: %v", err)
	}
	if _, err := runDelivery(t, append(mixed, "--strict")...); err == nil || !strings.Contains(err.Error(), "old pages") {
		t.Fatalf("strict export allowed old files: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "index.html")); !os.IsNotExist(err) {
		t.Fatal("wrote a partial website")
	}
	writeTestFile(t, filepath.Join(out, "index.html"), "someone else's homepage")
	for _, dest := range []string{dir, out} {
		if _, err := runDelivery(t, dir, "--format=site", "--plan", "--json", "--output", dest); err == nil {
			t.Fatal("plan accepted a site that would overwrite source files or another website")
		}
	}
}

func TestDeliveryNestedBookAndMissingOutline(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "docs")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "book.json"), `{"root":"docs","author":"Publisher"}`)
	writeTestFile(t, filepath.Join(sub, "SUMMARY.md"), "* [Introduction](intro.md)\n* [Missing](missing.md)\n")
	writeTestFile(t, filepath.Join(sub, "intro.md"), "# Introduction\n\n[File](notes.txt)\n")
	writeTestFile(t, filepath.Join(sub, "notes.txt"), "original")
	m := planDelivery(t, root, "--format=html")
	if len(m.Chapters) != 1 || m.Chapters[0].File != "docs/intro.md" || len(m.Attachments) != 1 || m.Attachments[0].File != "docs/notes.txt" || m.AuthorSource != "config" {
		t.Fatalf("expected project paths and byline: %+v", m)
	}
	if len(m.Issues) != 1 || m.Issues[0].Kind != "missing-chapter" || m.Issues[0].Target != "docs/missing.md" {
		t.Fatalf("missing entry lost: %+v", m.Issues)
	}
}

func TestDeliverySelectedSiteStaticDownload(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "static"), 0755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "chapter.md"), "# Article\n\n[Download](/paper.pdf#page=3) [Notes](/notes.html \"mdpress:source\")\n")
	writeTestFile(t, filepath.Join(dir, "static", "paper.pdf"), "download")
	writeTestFile(t, filepath.Join(dir, "static", "notes.html"), "private")
	for _, flag := range []string{"--file=chapter.md", "--chapter=chapter.md", ""} {
		out := t.TempDir()
		args := []string{dir, "--format=site", "--output", out}
		if flag != "" {
			args = append(args, flag)
		}
		plan := planDelivery(t, args...)
		if len(plan.Attachments) != 2 || plan.Attachments[0].Included || !plan.Attachments[1].Included {
			t.Fatalf("%s: wrong downloads: %+v", flag, plan.Attachments)
		}
		if _, err := runDelivery(t, append(args, "--strict", "--expect-digest="+plan.Digest)...); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(out, "notes.html")); !os.IsNotExist(err) {
			t.Fatal("shipped a private source")
		}
		index, err := os.ReadFile(filepath.Join(out, "index.html"))
		if err != nil || !bytes.Contains(index, []byte("paper.pdf#page=3")) {
			t.Fatalf("%s: lost link or page number (%v)", flag, err)
		}
		if flag == "" {
			if _, err := os.Stat(filepath.Join(out, "paper.pdf")); err != nil {
				t.Fatal(err)
			}
		} else if matches, err := filepath.Glob(filepath.Join(out, "assets", "downloads", "*", "paper.pdf")); err != nil || len(matches) != 1 {
			t.Fatalf("%s: missing selected download %v %v", flag, matches, err)
		}
	}
}

func TestDeliveryMultilingualSharedDirectory(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "LANGS.md"), "* [English](en/)\n* [中文](zh/)\n")
	for _, lang := range []string{"en", "zh"} {
		if err := os.Mkdir(filepath.Join(dir, lang), 0755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(dir, lang, "README.md"), "# Book\n")
	}
	old := filepath.Join(dir, "_book", "zh")
	if err := os.MkdirAll(old, 0755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(old, "paper.pdf"), "old")
	if _, err := runDelivery(t, dir, "--format=site,html", "--attachments=references"); err == nil || !strings.Contains(err.Error(), "old pages") {
		t.Fatalf("accepted old downloads: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "_book", "en", "index.html")); !os.IsNotExist(err) {
		t.Fatal("wrote earlier language before checking all of them")
	}
}

func TestDeliveryStaticDownloadWithCitation(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "static"), 0755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "static", "paper.pdf"), "original")
	first, second := "[Reader](/paper.pdf)", "[Source](paper.pdf \"mdpress:source\")"
	for range 2 {
		writeTestFile(t, filepath.Join(dir, "a.md"), "# A\n\n"+first)
		writeTestFile(t, filepath.Join(dir, "b.md"), "# B\n\n"+second)
		first, second = second, first
		out := t.TempDir()
		args := []string{dir, "--format=site", "--output", out}
		plan := planDelivery(t, args...)
		if len(plan.Attachments) != 1 || !plan.Attachments[0].Included {
			t.Fatalf("missing download: %+v", plan.Attachments)
		}
		if _, err := runDelivery(t, append(args, "--strict", "--expect-digest="+plan.Digest)...); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(out, "paper.pdf")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDeliveryProtectsSourcesOutsideSelection(t *testing.T) {
	for _, tc := range []struct {
		name       string
		selectFile string
		original   string
		format     string
	}{
		{"selection", "--chapter=a.md", "History.html", "html"},
		{"single", "--file=a.md", "History.epub", "html,epub"},
		{"direct", "a.md", "History.html", "html"},
		{"working-note", "", "History.epub", "epub"},
		{"site", "--chapter=a.md", "_book/original.csv", "site"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "history")
			if err := os.Mkdir(dir, 0755); err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(dir, filepath.FromSlash(tc.original))
			if err := os.MkdirAll(filepath.Dir(source), 0755); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, source, "only original")
			writeTestFile(t, filepath.Join(dir, "a.md"), "# History\n\nPublic article.\n")
			args := []string{dir, "--format=" + tc.format, "--strict", "--author=Editor"}
			citation := "[Original](" + tc.original + " \"mdpress:source\")"
			switch tc.selectFile {
			case "":
				if err := os.Mkdir(filepath.Join(dir, "Answer Notes"), 0755); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, filepath.Join(dir, "Answer Notes", "b.md"), "---\nsource: ai-answer\n---\n# Answer\n\n[Original](../"+tc.original+" \"mdpress:source\")")
			case "a.md":
				args[0] = filepath.Join(dir, "a.md")
				writeTestFile(t, filepath.Join(dir, "b.md"), "# Private\n\n"+citation)
			default:
				args = append(args, tc.selectFile)
				writeTestFile(t, filepath.Join(dir, "b.md"), "# Private\n\n"+citation)
			}
			for _, extra := range [][]string{{"--plan", "--json"}, {"--plan"}, {}} {
				if _, err := runDelivery(t, append(args, extra...)...); err == nil || !strings.Contains(err.Error(), "linked document") {
					t.Fatalf("unprotected original with %v: %v", extra, err)
				}
			}
			if got, err := os.ReadFile(source); err != nil || string(got) != "only original" {
				t.Fatal("overwrote original")
			}
			if tc.format == "html,epub" {
				if _, err := os.Stat(filepath.Join(dir, "History.html")); !os.IsNotExist(err) {
					t.Fatal("wrote partial HTML before finding the EPUB collision")
				}
			}
		})
	}
}

func TestDeliveryProtectsStaticOriginals(t *testing.T) {
	for _, selection := range [][]string{nil, {"--chapter=a.md"}, {"--file=a.md"}} {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "static"), 0755); err != nil {
			t.Fatal(err)
		}
		source := filepath.Join(dir, "static", "report.html")
		writeTestFile(t, source, "original")
		writeTestFile(t, filepath.Join(dir, "a.md"), "# Article\n")
		writeTestFile(t, filepath.Join(dir, "b.md"), "# Source\n\n[Original](/report.html \"mdpress:source\")")
		args := append([]string{dir, "--format=html", "--output", source, "--attachments=references"}, selection...)
		for _, extra := range [][]string{{"--plan", "--json"}, {"--plan"}, {}} {
			if _, err := runDelivery(t, append(args, extra...)...); err == nil || !strings.Contains(err.Error(), "linked document") {
				t.Fatalf("unprotected static source with %v %v: %v", selection, extra, err)
			}
			if got, err := os.ReadFile(source); err != nil || string(got) != "original" {
				t.Fatal("overwrote original")
			}
		}
	}
}

func TestDeliverySelectionCanReplaceEarlierEdition(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "a.md"), "# History\n\nFirst edition.\n")
	writeTestFile(t, filepath.Join(dir, "b.md"), "# Private\n\n`[example](History.html)`\n")
	target := filepath.Join(dir, "History.html")
	for _, edition := range []string{"first", "second"} {
		writeTestFile(t, filepath.Join(dir, "a.md"), "# History\n\n"+edition+" edition.\n")
		if _, err := runDelivery(t, dir, "--file=a.md", "--format=html", "--strict"); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(target); err != nil || !bytes.Contains(got, []byte(edition+" edition")) {
			t.Fatalf("lost %s edition: %v", edition, err)
		}
	}
}

func TestDeliveryReviewPinsConfiguration(t *testing.T) {
	dir, copyDir := t.TempDir(), t.TempDir()
	const original = `book: {title: Manual, author: Editor}
chapters: [one.md]
plugins:
  - name: editor
    path: ./not-installed
    config: {language: en, level: 1}
plantuml: {jar: tools/local.jar}
variables: {edition: first}
`
	for _, root := range []string{dir, copyDir} {
		writeTestFile(t, filepath.Join(root, "one.md"), "# Chapter\n\nUnchanged text.\n")
		writeTestFile(t, filepath.Join(root, "GLOSSARY.md"), "## Book\n\nPublished text.\n")
		writeTestFile(t, filepath.Join(root, "book.yaml"), original)
	}
	// runDelivery always disables plugins. No diagrams or external commands run.
	plan := planDelivery(t, dir, "--format=html")
	if plan.Digest != planDelivery(t, copyDir, "--format=html", "--output", filepath.Join(t.TempDir(), "other.html")).Digest {
		t.Fatal("a different checkout or destination changed an identical publication")
	}
	target := filepath.Join(t.TempDir(), "previous.html")
	writeTestFile(t, target, "previous")
	for _, change := range []struct{ from, to string }{
		{"level: 1", "level: 2"},
		{"./not-installed", "./another-plugin"},
		{"tools/local.jar", "tools/new.jar"},
		{"jar: tools/local.jar", "server: https://example.invalid"},
		{"edition: first", "edition: second"},
	} {
		writeTestFile(t, filepath.Join(dir, "book.yaml"), strings.Replace(original, change.from, change.to, 1))
		next := planDelivery(t, dir, "--format=html")
		if plan.Digest == next.Digest || plan.Chapters[0].Digest != next.Chapters[0].Digest {
			t.Fatalf("configuration-only change missed: %s", change.from)
		}
		if _, err := runDelivery(t, dir, "--format=html", "--expect-digest="+plan.Digest, "--output", target); err == nil || !strings.Contains(err.Error(), "since review") {
			t.Fatalf("stale config accepted for %s: %v", change.from, err)
		}
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "previous" {
		t.Fatal("changed the previous edition")
	}
}

func TestDeliverySelectedSiteRootImageWarning(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "static"), 0755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "static", "drawing.svg"), `<svg width="5" height="5"></svg>`)
	writeTestFile(t, filepath.Join(dir, "a.md"), "# Article\n\n![Drawing](/drawing.svg)\n\n`![sample](/example.svg)`\n")
	writeTestFile(t, filepath.Join(dir, "b.md"), "# Other\n")
	count := func(m deliveryManifest) int {
		n := 0
		for _, issue := range m.Issues {
			if issue.Kind != "site-root-image" {
				continue
			}
			n++
			if issue.File != "a.md" || issue.Line != 3 || issue.Target != "/drawing.svg" || issue.Severity != "warning" {
				t.Fatalf("wrong location or severity: %+v", issue)
			}
		}
		return n
	}
	if count(planDelivery(t, dir, "--format=site")) != 0 || count(planDelivery(t, dir, "--file=a.md", "--format=html")) != 0 {
		t.Fatal("unexpected warning outside selected website")
	}
	for _, selectFile := range []string{"--chapter=a.md", "--file=a.md"} {
		out := t.TempDir()
		args := []string{dir, selectFile, "--format=site", "--output", out}
		plan := planDelivery(t, args...)
		if count(plan) != 1 || len(plan.Attachments) != 0 {
			t.Fatalf("root image not explained: %+v", plan)
		}
		if _, err := runDelivery(t, append(args, "--strict", "--expect-digest="+plan.Digest)...); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(out, "drawing.svg")); !os.IsNotExist(err) {
			t.Fatal("unexpected extra file")
		}
		if data, err := os.ReadFile(filepath.Join(out, "index.html")); err != nil || !bytes.Contains(data, []byte(`src="/drawing.svg"`)) {
			t.Fatal("changed a deployment URL")
		}
	}
}
