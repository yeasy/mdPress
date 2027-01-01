package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yeasy/mdpress/internal/attachment"
	"github.com/yeasy/mdpress/internal/build"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/pdf"
	"github.com/yeasy/mdpress/internal/server"
)

// A plan lists resolved inputs, without running manuscript plugins or
// creating output files. Paths in the JSON use the selected project as root.
type deliveryManifest struct {
	Title           string                `json:"title"`
	Author          string                `json:"author"`
	AuthorSource    string                `json:"authorSource"`
	Chapters        []deliveryChapter     `json:"chapters"`
	Unlisted        []string              `json:"unlisted"`
	Attachments     []deliveryAttachment  `json:"attachments"`
	Issues          []server.PublishIssue `json:"issues"`
	PDFNeedsBrowser bool                  `json:"pdfNeedsBrowser"`
	Outputs         map[string]string     `json:"outputs"`
	Digest          string                `json:"digest"`
}

type deliveryChapter struct {
	File    string `json:"file"`
	Title   string `json:"title"`
	Section string `json:"section,omitempty"`
	Depth   int    `json:"depth"`
	Digest  string `json:"digest"`
}

type deliveryAttachment struct {
	File     string `json:"file"`
	Size     int64  `json:"size"`
	Digest   string `json:"digest"`
	Included bool   `json:"included"`
}

func deliveryFlags(cmd *cobra.Command) (build.Delivery, error) {
	flags := cmd.Flags()
	var d build.Delivery
	if flags.Changed("language") {
		value, _ := flags.GetString("language")
		d.Language = strings.TrimRight(value, "/")
		if d.Language == "" {
			return d, fmt.Errorf("--language needs a directory listed in LANGS.md")
		}
	}
	if flags.Changed("author") {
		name, _ := flags.GetString("author")
		if strings.ContainsAny(name, "\r\n") {
			return d, fmt.Errorf("--author must fit on one line")
		}
		d.Author = &name
	}
	d.Attachments, _ = flags.GetString("attachments")
	if flags.Changed("attachments") && d.Attachments != attachment.References && d.Attachments != attachment.Include {
		return d, fmt.Errorf("--attachments must be references or include")
	}
	if flags.Changed("chapter") {
		d.Chapters, _ = flags.GetStringArray("chapter")
	}
	d.JSON, _ = flags.GetBool("json")
	if d.JSON && !buildPlanOnly {
		return d, fmt.Errorf("--json requires --plan")
	}
	strict, _ := flags.GetBool("strict")
	d.Strict = strict
	expected, _ := flags.GetString("expect-digest")
	d.Digest = expected
	if flags.Changed("expect-digest") && expected == "" {
		return d, fmt.Errorf("--expect-digest needs the digest from --plan --json")
	}
	if d.JSON || strict || expected != "" {
		d.Prepare = func(editions []build.Edition) error {
			return reviewDelivery(cmd.Context(), editions, d.JSON, strict, expected, cmd.OutOrStdout())
		}
	}
	return d, nil
}

// Check every language before starting the first one. Destinations are
// intentionally excluded from the digest: desktop exports use a fresh
// staging directory, chosen only after reviewing the selection.
func reviewDelivery(ctx context.Context, editions []build.Edition, asJSON, strict bool, expected string, out io.Writer) error {
	var manifests []*deliveryManifest
	var problems []string
	var digests []string
	for _, edition := range editions {
		m, err := collectDeliveryManifest(ctx, edition.Config, edition.ConfigPath, edition.Formats)
		if err != nil {
			return err
		}
		// Bind language navigation to its review without binding the
		// output directory, which the desktop chooses after review.
		if l := edition.Language; l.Dir != "" {
			data, err := json.Marshal([]any{m.Digest, l.Name, l.Dir, l.Path, l.Default})
			if err != nil {
				return err
			}
			m.Digest = contentDigest(data)
		}
		m.outputsFor(edition, strict)
		manifests = append(manifests, m)
		digests = append(digests, m.Digest)
		if strict {
			if m.PDFNeedsBrowser {
				problems = append(problems, "PDF export needs Chrome or Chromium")
			}
			for _, issue := range m.Issues {
				if issue.Severity == "error" {
					problems = append(problems, issue.Message)
				}
			}
		}
	}
	var report any = manifests[0]
	digest := digests[0]
	if len(manifests) > 1 {
		digest = contentDigest([]byte(strings.Join(digests, "\n")))
		report = map[string]any{"languages": manifests, "digest": digest}
	}
	if asJSON {
		if err := json.NewEncoder(out).Encode(report); err != nil {
			return err
		}
	}
	if expected != "" && expected != digest {
		return fmt.Errorf("the book or its export choices changed since review; check the new plan before exporting")
	}
	if len(problems) != 0 {
		return fmt.Errorf("publishing check failed:\n%s", strings.Join(problems, "\n"))
	}
	return nil
}

func (m *deliveryManifest) outputsFor(edition build.Edition, strict bool) {
	m.Outputs = edition.Outputs
	root, base := edition.Project, edition.Config.BaseDir()
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	if resolved, err := filepath.EvalSymlinks(base); err == nil {
		base = resolved
	}
	relative := func(file string) string {
		if root == "" || file == "" || root == base {
			return file
		}
		if rel := projectRelativePath(root, base, file); rel != "" {
			return rel
		}
		return file
	}
	for i := range m.Chapters {
		m.Chapters[i].File = relative(m.Chapters[i].File)
	}
	for i := range m.Unlisted {
		m.Unlisted[i] = relative(m.Unlisted[i])
	}
	for i := range m.Attachments {
		m.Attachments[i].File = relative(m.Attachments[i].File)
	}
	// A MkDocs outline lives above its content directory. Resolve its
	// absolute path the same way as root (e.g. /var and /private/var).
	outline := edition.Config.OutlineFile
	if resolved, err := filepath.EvalSymlinks(outline); err == nil && outline != "" {
		outline = resolved
	}
	for i := range m.Issues {
		issue := &m.Issues[i]
		if issue.Kind == "missing-chapter" && issue.Target != "" && outline != "" {
			if source := projectRelativePath(root, base, outline); source != "" {
				issue.File = source
			}
		} else {
			issue.File = relative(issue.File)
		}
		issue.Target = relative(issue.Target)
		issue.Fixes = nil
	}
	if edition.UnspecifiedOutput {
		return // The desktop has not selected a publication directory yet.
	}
	if message, blocked := build.SharedSiteIssue(m.Outputs, edition.Config, strict); message != "" {
		severity := "warning"
		if blocked {
			severity = "error"
		}
		m.Issues = append(m.Issues, server.PublishIssue{Kind: "shared-output", Severity: severity, Message: message})
	}
}

type deliveryCollector struct {
	chapters      []deliveryChapter
	downloads     attachment.Inventory
	images        map[string]string
	chapterImages map[string][]string
}

// The exported chapter changes when its illustration changes, even if
// the author has not edited the Markdown. Read shared figures only once.
func (d *deliveryCollector) image(root, chapter, path string) {
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return
	}
	sum, ok := d.images[rel]
	if !ok {
		item := deliveryAttachment{File: rel, Included: true}
		if item.read(root) != nil {
			return
		}
		sum = item.Digest
		d.images[rel] = sum
	}
	d.chapterImages[chapter] = append(d.chapterImages[chapter], sum)
}

func (d *deliveryCollector) chapter(ch build.FlattenedChapter, source []byte) {
	sum := contentDigest(source)
	if images := d.chapterImages[ch.Def.File]; len(images) > 0 {
		sum = contentDigest([]byte(sum + strings.Join(images, "")))
	}
	d.chapters = append(d.chapters, deliveryChapter{File: filepath.ToSlash(ch.Def.File), Title: ch.Def.Title, Section: ch.Def.Section, Depth: ch.Depth, Digest: sum})
}

func contentDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func effectiveAuthorSource(cfg *config.BookConfig) string {
	switch {
	case cfg.AuthorSource == "override":
		return "override"
	case cfg.Book.Author == "":
		return "none"
	case cfg.Book.Author == "示例作者" || cfg.Book.Author == "Your Name":
		return "example"
	case cfg.IsSet("book.author") || cfg.AuthorSource == "":
		return "config"
	default:
		return cfg.AuthorSource
	}
}

func collectDeliveryManifest(ctx context.Context, cfg *config.BookConfig, configPath string, formats []string) (*deliveryManifest, error) {
	// Use the requested formats for size and packaging checks. The preview
	// can be rendering a different format at the same time.
	selected := *cfg
	selected.Output.Formats = slices.Clone(formats)
	selected.AttachmentMode = build.AttachmentMode(formats, cfg.AttachmentMode)
	slices.Sort(selected.Output.Formats)
	d := &deliveryCollector{chapters: []deliveryChapter{}, images: make(map[string]string), chapterImages: make(map[string][]string)}
	issues, err := collectPublishIssuesFor(ctx, &selected, configPath, &validationRun{showAllOrphans: true, delivery: d})
	if err != nil {
		return nil, err
	}
	m := &deliveryManifest{
		Title: cfg.Book.Title, Author: cfg.Book.Author, AuthorSource: effectiveAuthorSource(cfg),
		Chapters: d.chapters, Unlisted: []string{}, Attachments: []deliveryAttachment{}, Issues: []server.PublishIssue{},
		PDFNeedsBrowser: build.ContainsFormat(formats, "pdf") && pdf.CheckPDFEngineAvailable() != nil,
	}
	for _, issue := range issues {
		if issue.Kind == "" {
			issue.Kind = "content"
		}
		if issue.Kind == "unlisted-chapter" {
			m.Unlisted = append(m.Unlisted, issue.File)
		}
		if issue.Kind == "link-anchor" {
			issue.Severity = "error"
		}
		m.Issues = append(m.Issues, issue)
	}
	if err := d.collectDownloads(ctx, &selected, m); err != nil {
		return nil, err
	}
	// Hash resolved metadata rather than locations or transient diagnostics.
	// Selected attachment bytes are hashed while streaming, even for sites.
	for _, name := range []string{cfg.Book.Cover.Image, cfg.Book.Logo, cfg.Book.Favicon, cfg.Style.CustomCSS, cfg.GlossaryFile} {
		if name != "" {
			d.image(cfg.BaseDir(), "", cfg.ResolvePath(name))
		}
	}
	// Include all effective settings, including plugin parameters, diagram
	// rendering and variables. Leave out machine-local discovery paths and
	// the raw tree: m.Chapters already has each title, depth and group label,
	// without depending on whether a leaf has nil or zero children.
	selected.Chapters = nil
	selected.GlossaryFile, selected.LangsFile = "", ""
	data, err := json.Marshal([]any{
		selected, selected.AttachmentMode, selected.IsSingleFileExport(), selected.ExcludedChapters != nil, selected.SelectedLanguage,
		m.Chapters, m.Unlisted, m.Attachments, d.chapterImages[""],
	})
	if err != nil {
		return nil, err
	}
	m.Digest = contentDigest(data)
	return m, nil
}

func (d *deliveryCollector) collectDownloads(ctx context.Context, cfg *config.BookConfig, m *deliveryManifest) error {
	site := build.ContainsFormat(cfg.Output.Formats, "site")
	root := cfg.BaseDir()
	// A whole site also ships downloads in static/ that no chapter links.
	if site && !cfg.IsPartialEdition() {
		err := filepath.WalkDir(filepath.Join(root, "static"), func(file string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !entry.Type().IsRegular() || !attachment.StaticDownload(file) {
				return nil
			}
			rel, err := filepath.Rel(root, file)
			if err != nil {
				return err
			}
			name := filepath.ToSlash(rel)
			if _, seen := d.downloads.Files[name]; !seen {
				d.downloads.Visit(name, cfg.AttachmentMode != attachment.References)
			}
			return ctx.Err()
		})
		if err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	for _, page := range d.downloads.Conflicts() {
		m.Issues = append(m.Issues, server.PublishIssue{Kind: "site-source-conflict", Severity: "error", Target: page, Message: attachment.NavigationConflict(page).Error()})
	}
	for file, include := range d.downloads.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		item := deliveryAttachment{File: file, Included: include}
		if err := item.read(root); err != nil && item.Included {
			item.Included = false
			if !os.IsNotExist(err) {
				return fmt.Errorf("inspect attachment %s: %w", file, err)
			}
		}
		m.Attachments = append(m.Attachments, item)
	}
	slices.SortFunc(m.Attachments, func(a, b deliveryAttachment) int { return strings.Compare(a.File, b.File) })
	return nil
}

func (item *deliveryAttachment) read(root string) error {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer dir.Close() //nolint:errcheck
	name := filepath.FromSlash(item.File)
	info, err := dir.Stat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("expected a regular file")
	}
	item.Size = info.Size()
	if item.Included {
		file, err := dir.Open(name)
		if err != nil {
			return err
		}
		defer file.Close() //nolint:errcheck
		hash := sha256.New()
		if _, err := io.Copy(hash, file); err != nil {
			return err
		}
		item.Digest = hex.EncodeToString(hash.Sum(nil))
	}
	return nil
}
