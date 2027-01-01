package build

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/internal/attachment"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/markdown"
)

// Delivery contains only choices made for this invocation. Prepare runs on
// resolved editions, before plugins, rendering or writing any output.
type Delivery struct {
	Language    string
	Author      *string
	Attachments string
	Chapters    []string
	Prepare     func([]Edition) error
	JSON        bool
	Strict      bool
	// Digest is the reviewed selection that Prepare expects, if any.
	Digest string
}

type Edition struct {
	Language            languageBuildSummary
	UnspecifiedOutput   bool
	Project, ConfigPath string
	Config              *config.BookConfig
	Formats             []string
	Outputs             map[string]string
}

func (c FlattenedChapter) PublishedTitle(headings []markdown.HeadingInfo) string {
	return chapterTOCTitle(c.Def, headings)
}

// chooseChapters accepts only exact paths from automatic discovery. Never
// promote an ignored file, follow an arbitrary path, or reorder a book that
// already has an outline behind its author's back.
func (d Delivery) chooseChapters(cfg *config.BookConfig, proj *Project, single bool) error {
	if len(d.Chapters) == 0 {
		return nil
	}
	if single || cfg.LangsFile != "" || cfg.OutlineFile != "" || cfg.SummaryFile != "" || proj.Remote {
		return fmt.Errorf("--chapter requires a local folder without a configured chapter list")
	}
	for _, name := range []string{DefaultConfigName, "book.json", "mkdocs.yml", "mkdocs.yaml", ".gitbook.yml", ".gitbook.yaml"} {
		if _, err := os.Stat(filepath.Join(proj.Dir, name)); !os.IsNotExist(err) {
			return fmt.Errorf("--chapter applies only to automatically discovered folders without %s", name)
		}
	}
	available := make(map[string]config.ChapterDef, len(cfg.Chapters))
	for _, ch := range cfg.Chapters {
		available[ch.File] = ch
	}
	selected := make([]config.ChapterDef, 0, len(d.Chapters))
	for _, name := range d.Chapters {
		name = filepath.ToSlash(name)
		ch, ok := available[name]
		if !ok {
			return fmt.Errorf("--chapter %q is repeated or is not in this folder's discovered chapters", name)
		}
		selected = append(selected, ch)
		delete(available, name)
	}
	cfg.ExcludedChapters = []string{}
	for _, ch := range cfg.Chapters {
		if _, excluded := available[ch.File]; excluded {
			cfg.ExcludedChapters = append(cfg.ExcludedChapters, ch.File)
		}
	}
	cfg.Chapters = selected
	cfg.Book.Language = config.DetectChapterLanguage(cfg.BaseDir(), d.Chapters)
	cfg.GlossaryFile = ""
	for name := range available {
		if strings.EqualFold(name, "README.md") {
			cfg.Book.Title = config.TitleFromDirName(cfg.BaseDir())
			break
		}
	}
	return nil
}

// AttachmentMode resolves the choice for both the review and the writers.
// A PDF has no accompanying download, even if the user previously chose
// to include originals for another format.
func AttachmentMode(formats []string, requested string) string {
	if !containsAnyNonPDFFormat(formats) {
		return attachment.References
	}
	return requested
}

func (d Delivery) apply(cfg *config.BookConfig, formats []string) {
	if d.Author != nil {
		cfg.Book.Author = strings.TrimSpace(*d.Author)
		cfg.AuthorSource = "override"
	}
	cfg.AttachmentMode = AttachmentMode(formats, d.Attachments)
	cfg.SelectedLanguage = d.Language
}

// Filter only after protecting original sources from conflicting output
// paths. The desktop reading preview keeps local links for in-app navigation.
func (b *builtBook) selectAttachments(cfg *config.BookConfig, site bool) error {
	selected := cfg.IsPartialEdition()
	policy := attachment.Selection{Mode: cfg.AttachmentMode, SelectedFiles: selected}
	var inventory attachment.Inventory
	if site {
		if info, err := os.Stat(filepath.Join(cfg.BaseDir(), "static")); err == nil && info.IsDir() {
			policy.Visit = inventory.Visit
			policy.Navigation = inventory.Navigation
		}
	}
	for i, file := range b.ChapterFiles {
		if file == "" {
			continue
		}
		ch := &b.Chapters[i]
		var answer bool
		if i < len(b.ChapterMarkdown) && strings.HasPrefix(strings.TrimPrefix(b.ChapterMarkdown[i], "\ufeff"), "---") {
			answer = markdown.IsAssistantNote([]byte(b.ChapterMarkdown[i]))
		}
		policy.Answer = answer
		ch.Content = policy.Apply(ch.Content, cfg.BaseDir(), filepath.Dir(file))
	}
	if conflicts := inventory.Conflicts(); len(conflicts) > 0 {
		return attachment.NavigationConflict(conflicts[0])
	}
	for name, included := range inventory.Files {
		if rel, ok := strings.CutPrefix(name, "static/"); ok && !included {
			if b.omitStatic == nil {
				b.omitStatic = make(map[string]bool)
			}
			b.omitStatic[rel] = true
		}
	}
	return nil
}

const sharedSiteWarning = "old pages or downloads may remain alongside the new website. Choose an empty --output directory for a clean edition"

func needsCleanSite(cfg *config.BookConfig, strict bool) bool {
	return strict || cfg.IsPartialEdition() || cfg.SelectedLanguage != "" || cfg.AttachmentMode == attachment.References
}

// SharedSiteIssue checks in-place multi-format output and overlays of a
// previous site. Either can leave old downloads beside the new pages.
func SharedSiteIssue(paths map[string]string, cfg *config.BookConfig, strict bool) (message string, blocked bool) {
	index := paths["site"]
	if index == "" {
		return "", false
	}
	root := filepath.Dir(index)
	clean := needsCleanSite(cfg, strict)
	for format, file := range paths {
		if format != "site" && filepath.Dir(file) == root {
			dir, err := os.Open(root)
			if err != nil {
				return "", false
			}
			defer dir.Close() //nolint:errcheck
			names, _ := dir.Readdirnames(1)
			if len(names) > 0 {
				return sharedSiteWarning, clean
			}
			return "", false
		}
	}
	keepOthers, err := planSiteInstall(root, cfg)
	if err != nil {
		// A strict, non-JSON review can run before checkOutputPaths. Give
		// protected originals precedence over a generic directory conflict.
		if sourceErr := checkSiteSources(root, cfg); sourceErr != nil {
			return sourceErr.Error(), true
		}
		return err.Error(), true
	}
	if keepOthers {
		return sharedSiteWarning, clean
	}
	return "", false
}
