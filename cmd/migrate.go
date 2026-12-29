// migrate.go implements the `mdpress migrate` command.
//
// It detects a GitBook / HonKit project in the given directory, converts
// book.json to book.yaml, rewrites GitBook-specific template tags in Markdown
// files, and prints a migration report.
package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/pkg/utils"
	"gopkg.in/yaml.v3"
)

// migrateCmd implements the migrate sub-command.
var migrateCmd = &cobra.Command{
	Use:   "migrate [directory]",
	Short: "Migrate a GitBook / HonKit project to mdpress",
	Long: `Detect a GitBook or HonKit project and convert it to mdpress format.

What migrate does:
  1. Uses the content root and navigation from .gitbook.yaml for Git Sync spaces,
     or converts a legacy book.json to book.yaml.
  2. Rewrites GitBook template tags in Markdown files:
       {% hint style="info" %}...{% endhint %}  →  GFM alert (> [!NOTE])
       {% tabs %}...{% endtabs %}               →  kept with a comment
       {% code title="..." %}...{% endcode %}   →  fenced code block
  3. Keeps SUMMARY.md intact (mdpress already supports this format).
  4. Prints a migration report listing all changes made.

If book.yaml already exists, it will not be overwritten unless --force is set.

Examples:
  mdpress migrate
  mdpress migrate ./my-gitbook
  mdpress migrate --dry-run ./my-gitbook
  mdpress migrate --force ./my-gitbook`,
	RunE: func(cmd *cobra.Command, args []string) error {
		dir := "."
		if len(args) > 0 {
			dir = args[0]
		}
		dryRun, err := cmd.Flags().GetBool("dry-run")
		if err != nil {
			return fmt.Errorf("failed to read --dry-run flag: %w", err)
		}
		force, err := cmd.Flags().GetBool("force")
		if err != nil {
			return fmt.Errorf("failed to read --force flag: %w", err)
		}
		return executeMigrate(dir, dryRun, force)
	},
}

func init() {
	migrateCmd.Flags().Bool("dry-run", false, "Preview changes without writing any files")
	migrateCmd.Flags().Bool("force", false, "Overwrite existing book.yaml instead of skipping")
}

// ---- GitBook config model ----

// gitBookConfig represents the structure of a GitBook book.json file.
type gitBookConfig struct {
	layout      config.GitBookLayout // Validated paths shared by chapter discovery and conversion.
	Title       string               `json:"title"`
	Description string               `json:"description"`
	Author      gitBookAuthor        `json:"author"`
	Language    string               `json:"language"`
	Version     string               `json:"version"`
	Plugins     []string             `json:"plugins"`
	GitBook     string               `json:"gitbook"`
	Root        string               `json:"root"`
	Structure   gitBookStructure     `json:"structure"`
	Links       map[string]any       `json:"links"`
	Styles      map[string]any       `json:"styles"`
	Variables   map[string]any       `json:"variables"`
}

// gitBookStructure is book.json's `structure`, which renames the book's
// special files. Paths are relative to the content root.
type gitBookStructure struct {
	Readme    string `json:"readme"`
	Summary   string `json:"summary"`
	Glossary  string `json:"glossary"`
	Languages string `json:"languages"`
}

// gitBookAuthor decodes book.json's `author`, which GitBook permits to be
// either a single string or an array of strings. Decoding it as a plain string
// made json.Unmarshal fail on the array form and aborted the entire migration
// before any book.yaml was written — even though mdpress's own build-path
// loader accepts both (internal/config.jsonStringOrSlice).
type gitBookAuthor []string

func (a *gitBookAuthor) UnmarshalJSON(data []byte) error {
	// Try a plain string first.
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*a = []string{s}
		return nil
	}
	// Fall back to an array of strings.
	var ss []string
	if err := json.Unmarshal(data, &ss); err != nil {
		return fmt.Errorf("author must be a string or an array of strings: %w", err)
	}
	*a = ss
	return nil
}

// String joins multiple authors the same way the build-path loader does.
func (a gitBookAuthor) String() string { return strings.Join(a, ", ") }

// ---- Migration report ----

// migrateReport accumulates messages describing what the migration did or will do.
type migrateReport struct {
	created  []string
	modified []string
	skipped  []string
	notes    []string
	warnings []string
}

func (r *migrateReport) addCreated(msg string)  { r.created = append(r.created, msg) }
func (r *migrateReport) addModified(msg string) { r.modified = append(r.modified, msg) }
func (r *migrateReport) addSkipped(msg string)  { r.skipped = append(r.skipped, msg) }
func (r *migrateReport) addNote(msg string)     { r.notes = append(r.notes, msg) }
func (r *migrateReport) addWarning(msg string)  { r.warnings = append(r.warnings, msg) }

func (r *migrateReport) print() {
	fmt.Println("\n=== Migration Report ===")
	if len(r.created) > 0 {
		fmt.Println("\nCreated:")
		for _, m := range r.created {
			fmt.Println("  + " + m)
		}
	}
	if len(r.modified) > 0 {
		fmt.Println("\nModified:")
		for _, m := range r.modified {
			fmt.Println("  ~ " + m)
		}
	}
	if len(r.skipped) > 0 {
		fmt.Println("\nSkipped:")
		for _, m := range r.skipped {
			fmt.Println("  - " + m)
		}
	}
	if len(r.notes) > 0 {
		fmt.Println("\nNotes:")
		for _, m := range r.notes {
			fmt.Println("  * " + m)
		}
	}
	if len(r.warnings) > 0 {
		fmt.Println("\nWarnings:")
		for _, m := range r.warnings {
			fmt.Println("  ! " + m)
		}
	}
	fmt.Println()
}

// ---- Main migration logic ----

func executeMigrate(dir string, dryRun, force bool) error {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("cannot resolve directory %q: %w", dir, err)
	}

	fmt.Printf("Scanning %s for a GitBook / HonKit project...\n", absDir)

	report := &migrateReport{}

	// Detect GitBook structure.
	bookJSONPath := filepath.Join(absDir, "book.json")
	summaryPath := filepath.Join(absDir, "SUMMARY.md")

	hasBookJSON := utils.FileExists(bookJSONPath)
	contentDir := absDir
	if !hasBookJSON {
		layout, err := config.DiscoverGitBookLayout(absDir)
		if err != nil {
			return err
		}
		if layout == nil && !config.IsAutomaticMarkdown(summaryPath) {
			return fmt.Errorf("no GitBook project detected in %s (expected .gitbook.yaml, book.json or SUMMARY.md)", absDir)
		}
		if layout != nil {
			contentDir, summaryPath = layout.Root, layout.Summary
			if layout.HasRedirects {
				report.addWarning("GitBook redirects are not exported; configure the old URLs on your static host")
			}
		}
	}

	var gb *gitBookConfig
	if !hasBookJSON {
		report.addSkipped("book.json not found — skipping config conversion")
	} else {
		var err error
		gb, err = migrateBookJSON(bookJSONPath, absDir, dryRun, force, report)
		if err != nil {
			return fmt.Errorf("migrate book.json: %w", err)
		}
		contentDir, summaryPath = gb.layout.Root, gb.layout.Summary
	}

	if utils.FileExists(summaryPath) {
		report.addSkipped(filepath.Base(summaryPath) + " is already compatible with mdpress — no changes needed")
	}

	// Rewrite GitBook template tags in all Markdown files.
	if err := migrateMarkdownFiles(contentDir, dryRun, report); err != nil {
		return fmt.Errorf("migrate markdown files: %w", err)
	}

	if dryRun {
		fmt.Println("\n[dry-run] No files were written.")
	}

	// Summarize known GitBook plugins that have no mdpress equivalent yet.
	if gb != nil {
		summarisePluginWarnings(gb, report)
	}

	report.print()

	fmt.Println("Migration complete.  Run `mdpress validate` to check the result.")
	return nil
}

// migrateBookJSON converts book.json → book.yaml.
// Returns the parsed gitBookConfig for further processing or error if parsing fails.
func migrateBookJSON(bookJSONPath, projectDir string, dryRun, force bool, report *migrateReport) (*gitBookConfig, error) {
	data, err := utils.ReadFile(bookJSONPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read book.json: %w", err)
	}

	var gb gitBookConfig
	if err := json.Unmarshal(data, &gb); err != nil {
		return nil, fmt.Errorf("failed to parse book.json: %w", err)
	}

	// Build the mdpress book.yaml structure using only the basic Go types that
	// yaml.v3 can marshal correctly.
	bookYAML := map[string]any{
		"book": map[string]any{
			"title": nonEmpty(gb.Title, config.DefaultBookTitle),
			// No invented author: an empty value is honest and validate
			// prompts for it, whereas "Unknown" silently ships on the cover.
			"author":      gb.Author.String(),
			"language":    nonEmpty(gb.Language, "en"),
			"description": gb.Description,
		},
		"style": map[string]any{
			"theme": "technical",
		},
		// Only settings the source project actually implied. Forcing
		// filename/cover here produced a cover-less "output.pdf" for every
		// migrated book, contradicting mdpress's own defaults and docs.
		"output": map[string]any{
			"toc": true,
		},
	}
	if v := strings.TrimPrefix(strings.TrimSpace(gb.Version), "v"); v != "" {
		bookYAML["book"].(map[string]any)["version"] = v
	}

	// GitBook's `root` moves the book's content into a subdirectory and
	// `structure.summary` renames the table of contents. A book.yaml without
	// chapters only looks for SUMMARY.md next to itself, so for such a book
	// the migrated config built nothing (or the wrong thing). Read the
	// summary the way the book.json loader does and write the chapters out
	// explicitly, relative to the project directory.
	chapters, err := gitBookChapters(&gb, projectDir, report)
	if err != nil {
		return nil, err
	}
	if chapters != nil {
		bookYAML["chapters"] = chapters
	}

	// GitBook references a book.json "variables": {"NAME": ...} entry from
	// Markdown as {{ book.NAME }}, so the key must be stored under the
	// book.-prefixed "book.NAME" for mdpress to resolve it. Storing the bare
	// "NAME" (which mdpress matches only against {{ NAME }}) left every
	// {{ book.NAME }} reference as literal braces in every built format.
	if len(gb.Variables) > 0 {
		vars := make(map[string]any, len(gb.Variables))
		for k, v := range gb.Variables {
			vars["book."+k] = v
		}
		bookYAML["variables"] = vars
		report.addNote(fmt.Sprintf(
			"%d GitBook variable(s) stored under book.* keys so existing {{ book.NAME }} references resolve",
			len(gb.Variables),
		))
	}

	// Anything that has no mdpress equivalent is called out rather than
	// dropped in silence: the user needs to know what to re-create by hand.
	for key, present := range map[string]bool{
		"styles":  len(gb.Styles) > 0,
		"links":   len(gb.Links) > 0,
		"plugins": len(gb.Plugins) > 0,
	} {
		if present {
			report.addWarning(fmt.Sprintf("book.json %q has no direct mdpress equivalent and was not converted", key))
		}
	}

	yamlBytes, err := yaml.Marshal(bookYAML)
	if err != nil {
		return nil, fmt.Errorf("failed to generate book.yaml: %w", err)
	}

	header := "# Generated by `mdpress migrate` from book.json\n" +
		"# Review and adjust as needed.\n\n"

	outPath := filepath.Join(projectDir, "book.yaml")
	if utils.FileExists(outPath) {
		if !force {
			if dryRun {
				fmt.Printf("[dry-run] Skipping: book.yaml already exists (use --force to overwrite)\n")
			}
			report.addSkipped("book.yaml already exists (use --force to overwrite)")
			return &gb, nil
		}
		if dryRun {
			fmt.Printf("[dry-run] Would overwrite existing %s\n", outPath)
			report.addModified("book.yaml (dry-run, overwrite)")
			return &gb, nil
		}
		slog.Warn("overwriting existing book.yaml", slog.String("path", outPath))
	} else if dryRun {
		fmt.Printf("[dry-run] Would write %s\n", outPath)
		report.addCreated("book.yaml (dry-run)")
		return &gb, nil
	}

	if err := os.WriteFile(outPath, []byte(header+string(yamlBytes)), 0o644); err != nil {
		return nil, fmt.Errorf("failed to write book.yaml: %w", err)
	}
	report.addCreated("book.yaml")
	return &gb, nil
}

// gitBookChapters returns the chapter list book.yaml must spell out for a
// book whose content does not sit in the default place: a `root`
// subdirectory, or a summary renamed through `structure.summary`. It returns
// nil when the defaults apply, since book.yaml then finds SUMMARY.md itself.
// Paths are resolved exactly as config.LoadBookJSON does for `mdpress build`,
// so a migrated book builds the same chapters the unmigrated one did.
func gitBookChapters(gb *gitBookConfig, projectDir string, report *migrateReport) ([]any, error) {
	// SafeJoin resolves symlinks; compare like with like.
	if resolved, err := filepath.EvalSymlinks(projectDir); err == nil {
		projectDir = resolved
	}
	contentDir := projectDir
	if gb.Root != "" {
		root, err := utils.SafeJoin(projectDir, gb.Root)
		if err != nil {
			return nil, fmt.Errorf("invalid root in book.json: %w", err)
		}
		if info, err := os.Stat(root); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("book.json root %q is not a directory", gb.Root)
		}
		contentDir = root
	}

	// Files book.yaml cannot point at: mdpress looks for GLOSSARY.md and
	// LANGS.md only next to book.yaml.
	for _, f := range []struct{ key, name, def string }{
		{"structure.glossary", gb.Structure.Glossary, "GLOSSARY.md"},
		{"structure.languages", gb.Structure.Languages, "LANGS.md"},
	} {
		name := nonEmpty(f.name, f.def)
		path, err := utils.SafeJoin(contentDir, name)
		if err != nil {
			return nil, fmt.Errorf("invalid %s in book.json: %w", f.key, err)
		}
		if path != filepath.Join(projectDir, f.def) && utils.FileExists(path) {
			report.addWarning(fmt.Sprintf("%s is not read from %s by book.yaml; move or rename it to %s next to book.yaml",
				name, relOrAbs(projectDir, path), f.def))
		}
	}
	if gb.Structure.Readme != "" {
		report.addNote(fmt.Sprintf("book.json structure.readme %q: list it in chapters if it should be part of the book", gb.Structure.Readme))
	}

	summaryName := nonEmpty(gb.Structure.Summary, "SUMMARY.md")
	summaryPath, err := utils.SafeJoin(contentDir, summaryName)
	if err != nil {
		return nil, fmt.Errorf("invalid structure.summary in book.json: %w", err)
	}
	gb.layout = config.GitBookLayout{Root: contentDir, Summary: summaryPath}
	if contentDir == projectDir && summaryName == "SUMMARY.md" {
		return nil, nil
	}
	if !utils.FileExists(summaryPath) || (gb.Structure.Summary == "" && !config.IsAutomaticMarkdown(summaryPath)) {
		if gb.Structure.Summary != "" {
			return nil, fmt.Errorf("book.json structure.summary names %s, which does not exist", summaryPath)
		}
		report.addWarning(fmt.Sprintf("no %s found under book.json root %q; add chapters to book.yaml by hand", summaryName, gb.Root))
		return nil, nil
	}
	defs, err := config.ParseSummary(summaryPath)
	if err != nil {
		return nil, fmt.Errorf("failed to parse %s: %w", relOrAbs(projectDir, summaryPath), err)
	}
	prefix, err := filepath.Rel(projectDir, contentDir)
	if err != nil {
		return nil, fmt.Errorf("cannot relate root %q to %s: %w", gb.Root, projectDir, err)
	}
	report.addNote(fmt.Sprintf("chapters read from %s and written to book.yaml (book.json root/structure.summary)",
		relOrAbs(projectDir, summaryPath)))
	return chapterDefsToYAML(defs, prefix), nil
}

// chapterDefsToYAML converts chapter definitions to plain maps for
// yaml.Marshal, with each file path made relative to the project directory
// and empty fields left out.
func chapterDefsToYAML(defs []config.ChapterDef, prefix string) []any {
	out := make([]any, 0, len(defs))
	for _, d := range defs {
		m := map[string]any{}
		if d.Title != "" {
			m["title"] = d.Title
		}
		if d.File != "" {
			m["file"] = filepath.ToSlash(filepath.Join(prefix, filepath.FromSlash(d.File)))
		}
		if d.Section != "" {
			m["section"] = d.Section
		}
		if len(d.Sections) > 0 {
			m["sections"] = chapterDefsToYAML(d.Sections, prefix)
		}
		out = append(out, m)
	}
	return out
}

// relOrAbs returns path relative to base, or path itself when it has no
// relative form.
func relOrAbs(base, path string) string {
	if rel, err := filepath.Rel(base, path); err == nil {
		return filepath.ToSlash(rel)
	}
	return path
}

// nonEmpty returns s when non-empty, otherwise returns fallback.
func nonEmpty(s, fallback string) string {
	if strings.TrimSpace(s) != "" {
		return s
	}
	return fallback
}

// ---- GitBook syntax rewriting ----

// gitBookHintAlertTypes maps GitBook hint styles onto the GFM alert types
// mdpress renders natively (docs/manual guide/markdown-extensions).
var gitBookHintAlertTypes = map[string]string{
	"info":    "NOTE",
	"success": "TIP",
	"warning": "WARNING",
	"danger":  "CAUTION",
}

// hintRE matches {% hint style="TYPE" %}...{% endhint %} (possibly multi-line).
var hintRE = regexp.MustCompile(`(?s)\{%\s*hint\s+style="([^"]+)"\s*%\}(.*?)\{%\s*endhint\s*%\}`)

// codeTagRE matches {% code title="TITLE" %}...{% endcode %}.
var codeTagRE = regexp.MustCompile(`(?s)\{%\s*code\s+[^%]*%\}(.*?)\{%\s*endcode\s*%\}`)

// tabsRE matches the entire {% tabs %}...{% endtabs %} block.
var tabsRE = regexp.MustCompile(`(?s)\{%\s*tabs\s*%\}.*?\{%\s*endtabs\s*%\}`)

// tabTitleRE matches {% tab title="NAME" %}...{% endtab %} inside a tabs block.
var tabTitleRE = regexp.MustCompile(`\{%\s*tab\s+title="([^"]+)"\s*%\}`)

// stripTabsRE, stripEndtabsRE, and stripEndtabRE remove the outer tab markers
// left after tab title replacement.
var (
	stripTabsRE    = regexp.MustCompile(`\{%\s*tabs\s*%\}`)
	stripEndtabsRE = regexp.MustCompile(`\{%\s*endtabs\s*%\}`)
	stripEndtabRE  = regexp.MustCompile(`\{%\s*endtab\s*%\}`)
)

// rewriteGitBookSyntax converts known GitBook template tags to standard Markdown.
func rewriteGitBookSyntax(content string) (string, bool) {
	if !strings.Contains(content, "{%") {
		return content, false
	}
	original := content
	// A real GitBook block can wrap a Markdown fence. Protect only literal
	// tag openers so the surrounding block can still be converted as a whole.
	marker := "\x00"
	for strings.Contains(original, marker) {
		marker += marker
	}
	literal := "{" + marker + "%"
	content = markdown.ProcessOutsideCode(strings.ReplaceAll(content, "{%", literal), func(prose string) string {
		return markdown.ProcessOutsideCodeSpans(prose, func(text string) string {
			return strings.ReplaceAll(text, literal, "{%")
		})
	})

	// {% hint style="TYPE" %}BODY{% endhint %} → GFM alert. mdpress renders
	// alerts as styled callouts in every format, so migrating to a plain
	// "> **INFO:**" blockquote threw the styling away when an equivalent
	// existed. GitBook's four styles map onto GitHub's alert types.
	content = hintRE.ReplaceAllStringFunc(content, func(match string) string {
		groups := hintRE.FindStringSubmatch(match)
		if len(groups) < 3 {
			return match
		}
		alertType, ok := gitBookHintAlertTypes[strings.ToLower(groups[1])]
		if !ok {
			// An unrecognized style still becomes a visible callout rather
			// than raw template tags; NOTE is the neutral choice.
			alertType = "NOTE"
		}
		body := strings.TrimSpace(groups[2])
		lines := strings.Split(body, "\n")
		quoted := make([]string, 0, len(lines)+1)
		quoted = append(quoted, "> [!"+alertType+"]")
		for _, line := range lines {
			quoted = append(quoted, "> "+line)
		}
		return strings.Join(quoted, "\n")
	})

	// {% code title="TITLE" %}BODY{% endcode %} → ```\nBODY\n```
	content = codeTagRE.ReplaceAllStringFunc(content, func(match string) string {
		groups := codeTagRE.FindStringSubmatch(match)
		if len(groups) < 2 {
			return match
		}
		body := strings.TrimSpace(groups[1])
		// GitBook's {% code %} usually wraps an already-fenced block, which is
		// the whole point of its title attribute. Adding another fence around
		// it produced nested fences: the extra closing delimiter opened a new
		// block that swallowed the entire rest of the document into code.
		if isFencedBlock(body) {
			return body
		}
		return "```\n" + body + "\n```"
	})

	// {% tabs %}...{% endtabs %}: flatten each tab to a heading + content.
	content = tabsRE.ReplaceAllStringFunc(content, func(match string) string {
		// Replace {% tab title="NAME" %} with a Markdown heading.
		result := tabTitleRE.ReplaceAllStringFunc(match, func(m string) string {
			titleGroups := tabTitleRE.FindStringSubmatch(m)
			if len(titleGroups) < 2 {
				return m
			}
			return "#### " + titleGroups[1]
		})
		// Strip the outer {% tabs %} / {% endtabs %} and {% endtab %} markers.
		result = stripTabsRE.ReplaceAllString(result, "")
		result = stripEndtabsRE.ReplaceAllString(result, "")
		result = stripEndtabRE.ReplaceAllString(result, "")
		return strings.TrimSpace(result)
	})

	content = strings.ReplaceAll(content, literal, "{%")
	return content, content != original
}

// Never truncate a previous draft, even if another migration just created it.
// A dry run previews the same naming sequence without creating any files.
func backupMarkdown(path string, data []byte, mode fs.FileMode, dryRun bool) (string, error) {
	for n := 0; ; n++ {
		name := path + ".bak"
		if n != 0 {
			name += fmt.Sprintf(".%d", n)
		}
		if dryRun {
			if _, err := os.Lstat(name); err == nil {
				continue
			} else if !errors.Is(err, fs.ErrNotExist) {
				return "", err
			}
			return name, nil
		}
		f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode.Perm())
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(data)
		return name, errors.Join(err, f.Close())
	}
}

// migrateMarkdownFiles walks projectDir, rewrites GitBook syntax in .md files.
func migrateMarkdownFiles(projectDir string, dryRun bool, report *migrateReport) error {
	return filepath.WalkDir(projectDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			// Skip hidden and vendor directories.
			base := d.Name()
			if strings.HasPrefix(base, ".") || base == "node_modules" || base == "_book" || base == "vendor" || config.IsWorkingNotesDirectory(path) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || strings.ToLower(filepath.Ext(path)) != ".md" || config.IsWorkingNote(path) {
			return nil
		}

		data, err := utils.ReadFile(path)
		if err != nil {
			report.addWarning(fmt.Sprintf("cannot read %s: %v", path, err))
			return nil
		}

		original := string(data)
		rewritten, changed := rewriteGitBookSyntax(original)
		if !changed {
			return nil
		}

		relPath, err := filepath.Rel(projectDir, path)
		if err != nil {
			relPath = path // fallback to absolute path
		}
		info, err := d.Info()
		if err != nil {
			report.addWarning(fmt.Sprintf("cannot stat %s: %v", path, err))
			return nil
		}
		// migrate rewrites the user's own sources. Keep a copy: the conversion
		// is heuristic, and without a backup an unexpected result is
		// unrecoverable for anyone not working in a clean git tree.
		backup, err := backupMarkdown(path, data, info.Mode(), dryRun)
		if err != nil {
			report.addWarning(fmt.Sprintf("failed to back up %s (skipping rewrite): %v", relPath, err))
			return nil
		}
		if backup != path+".bak" {
			report.addNote(fmt.Sprintf("%s.bak already exists; using %s for this backup", relPath, relOrAbs(projectDir, backup)))
		}
		if dryRun {
			fmt.Printf("[dry-run] Would rewrite GitBook tags in %s\n", relPath)
			report.addModified(relPath + " (dry-run)")
			return nil
		}
		if err := utils.WriteFileAtomic(path, []byte(rewritten), info.Mode().Perm()); err != nil {
			report.addWarning(fmt.Sprintf("failed to write %s: %v", relPath, err))
			return nil
		}
		report.addModified(relPath)
		return nil
	})
}

// summarisePluginWarnings warns about GitBook plugins that have no known mdpress equivalent.
// It accepts the already-parsed gitBookConfig to avoid redundantly re-reading book.json.
func summarisePluginWarnings(gb *gitBookConfig, report *migrateReport) {
	if gb == nil {
		return
	}
	// Plugins that mdpress handles natively or via the plugin system.
	knownPlugins := map[string]bool{
		"highlight":     true,
		"search":        true,
		"lunr":          true,
		"sharing":       true,
		"fontsettings":  true,
		"theme-default": true,
	}
	for _, p := range gb.Plugins {
		p = strings.TrimPrefix(p, "-") // "-plugin" disables it in GitBook
		p = strings.TrimSpace(p)
		if p == "" || knownPlugins[p] {
			continue
		}
		report.addWarning(fmt.Sprintf(
			"GitBook plugin %q has no direct mdpress equivalent — check the mdpress plugin registry",
			p,
		))
	}
}

// isFencedBlock reports whether body is already a fenced code block. GitBook's
// {% code %} normally wraps one — that is what its title attribute is for — so
// wrapping it again is what produced the nested fences that swallowed the rest
// of the document.
func isFencedBlock(body string) bool {
	trimmed := strings.TrimSpace(body)
	return strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")
}
