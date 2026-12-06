package typst

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/yeasy/mdpress/pkg/utils"
)

// Generator converts HTML/Markdown content to PDF using Typst.
type Generator struct {
	timeout      time.Duration
	pageSize     string
	marginLeft   string
	marginRight  string
	marginTop    string
	marginBottom string
	fontFamily   string
	fontSize     string
	lineHeight   float64
	language     string
	author       string
	title        string
	description  string
	version      string
	date         string
	rootDir      string
}

// GeneratorOption customizes a Typst generator.
type GeneratorOption func(*Generator)

const (
	defaultTimeout    = 60 * time.Second
	typstCheckTimeout = 30 * time.Second
	defaultPageSize   = "A4"
	defaultMargin     = "20mm"
	defaultFontSize   = "12pt"
	defaultLineHeight = 1.6
)

// NewGenerator creates a Typst PDF generator.
func NewGenerator(opts ...GeneratorOption) *Generator {
	g := &Generator{
		timeout:      defaultTimeout,
		pageSize:     defaultPageSize,
		marginTop:    defaultMargin,
		marginBottom: defaultMargin,
		marginLeft:   defaultMargin,
		marginRight:  defaultMargin,
		fontSize:     defaultFontSize,
		lineHeight:   defaultLineHeight,
		language:     "en",
		date:         currentDate(),
	}
	for _, opt := range opts {
		opt(g)
	}
	return g
}

// WithTimeout sets the operation timeout.
func WithTimeout(d time.Duration) GeneratorOption {
	return func(g *Generator) { g.timeout = d }
}

// WithPageSize sets the page size (e.g., "A4", "Letter").
func WithPageSize(size string) GeneratorOption {
	return func(g *Generator) { g.pageSize = size }
}

// WithMargins sets page margins.
func WithMargins(left, right, top, bottom string) GeneratorOption {
	return func(g *Generator) {
		g.marginLeft = left
		g.marginRight = right
		g.marginTop = top
		g.marginBottom = bottom
	}
}

// WithFontFamily sets the font family.
func WithFontFamily(family string) GeneratorOption {
	return func(g *Generator) { g.fontFamily = family }
}

// WithFontSize sets the font size.
func WithFontSize(size string) GeneratorOption {
	return func(g *Generator) { g.fontSize = size }
}

// WithLineHeight sets the line height.
func WithLineHeight(h float64) GeneratorOption {
	return func(g *Generator) { g.lineHeight = h }
}

// WithLanguage sets the document language.
//
// Typst's `text(lang: …)` accepts only an ISO 639 code (2-3 letters), so a
// BCP-47 tag such as "en-US" or "zh-CN" — what book.yaml carries, and what
// every mdpress scaffold writes — is reduced to its primary subtag. An
// unusable value leaves the generator's default in place rather than
// producing a document Typst refuses to compile.
func WithLanguage(lang string) GeneratorOption {
	return func(g *Generator) {
		if normalized := normalizeLanguage(lang); normalized != "" {
			g.language = normalized
		}
	}
}

// normalizeLanguage reduces a BCP-47 language tag to the ISO 639 primary
// subtag, returning "" when there is no usable subtag.
func normalizeLanguage(lang string) string {
	primary, _, _ := strings.Cut(strings.TrimSpace(lang), "-")
	primary, _, _ = strings.Cut(primary, "_")
	primary = strings.ToLower(primary)
	if len(primary) < 2 || len(primary) > 3 {
		return ""
	}
	for _, r := range primary {
		if r < 'a' || r > 'z' {
			return ""
		}
	}
	return primary
}

// WithAuthor sets the document author.
func WithAuthor(author string) GeneratorOption {
	return func(g *Generator) { g.author = author }
}

// WithTitle sets the document title.
func WithTitle(title string) GeneratorOption {
	return func(g *Generator) { g.title = title }
}

// WithDescription sets the document description, which Typst records as the
// PDF /Subject entry.
func WithDescription(description string) GeneratorOption {
	return func(g *Generator) { g.description = description }
}

// WithVersion sets the document version.
func WithVersion(version string) GeneratorOption {
	return func(g *Generator) { g.version = version }
}

// WithRootDir sets the Typst project root directory. When set, the generator
// writes the .typ file inside this directory and runs "typst compile --root
// <dir>" so that root-relative image paths (e.g. "/images/x.png") resolve
// against the book source tree rather than the OS temp directory.
func WithRootDir(dir string) GeneratorOption {
	return func(g *Generator) { g.rootDir = dir }
}

// Generate converts Markdown content to a PDF file via Typst. Canceling ctx
// kills the typst process and returns without writing a PDF; this generator
// implements the same shape as internal/pdf so `build --format typst` is as
// interruptible as `--format pdf`.
func (g *Generator) Generate(ctx context.Context, markdownContent string, outputPath string) error {
	if markdownContent == "" {
		return errors.New("markdown content cannot be empty")
	}
	return g.GenerateBook(ctx, []Chapter{{Markdown: markdownContent}}, outputPath)
}

// GenerateBook compiles the chapters of a book into one PDF via Typst. Each
// chapter keeps its own heading-label namespace, and links between chapters
// become links inside the PDF; see MarkdownToTypstConverter.ConvertBook.
func (g *Generator) GenerateBook(ctx context.Context, chapters []Chapter, outputPath string) error {
	if outputPath == "" {
		return errors.New("output path cannot be empty")
	}
	empty := true
	for _, ch := range chapters {
		if strings.TrimSpace(ch.Markdown) != "" || strings.TrimSpace(ch.Title) != "" {
			empty = false
			break
		}
	}
	if empty {
		return errors.New("markdown content cannot be empty")
	}

	// Check if typst command is available
	if err := g.checkTypstAvailable(ctx); err != nil {
		return fmt.Errorf("check typst: %w", err)
	}

	// The .typ file is written into the project root when one is configured,
	// so that "typst compile --root <root>" can resolve root-relative image
	// paths (e.g. "/images/x.png"); typst forbids referencing files outside
	// the compilation root. Otherwise it goes to the OS temp directory, which
	// typst then uses as the root.
	typstRoot := os.TempDir()
	if g.rootDir != "" {
		typstRoot = g.rootDir
	}
	absRoot, err := filepath.Abs(typstRoot)
	if err != nil {
		return fmt.Errorf("failed to resolve Typst root: %w", err)
	}

	// Typst reads images only from files under its root: download remote
	// images and decode data: URIs into the root first.
	docs := make([][]byte, len(chapters))
	for i, ch := range chapters {
		docs[i] = []byte(ch.Markdown)
	}
	images, cleanupImages, err := stageBookImages(docs, absRoot)
	defer cleanupImages()
	if err != nil {
		return err
	}

	// Convert Markdown to Typst syntax
	converter := &MarkdownToTypstConverter{ResolveImage: images.resolve}
	typstContent := converter.ConvertBook(chapters)

	// Get page dimensions in Typst format
	width, height := getPageDimensions(g.pageSize)

	// Prepare template data
	templateData := TypstTemplateData{
		Title:        g.title,
		Author:       g.author,
		Description:  g.description,
		BuildTime:    buildTime(),
		Date:         g.date,
		Version:      g.version,
		Language:     g.language,
		Content:      typstContent,
		PageWidth:    width,
		PageHeight:   height,
		MarginTop:    g.marginTop,
		MarginRight:  g.marginRight,
		MarginBottom: g.marginBottom,
		MarginLeft:   g.marginLeft,
		FontFamily:   g.fontFamily,
		FontSize:     g.fontSize,
		LineHeight:   g.lineHeight,
	}

	// Render the Typst document
	typstDocument, err := renderTypstDocument(templateData)
	if err != nil {
		return fmt.Errorf("failed to render Typst document: %w", err)
	}

	// Write to a temporary .typ file in the Typst root (see above).
	f, err := os.CreateTemp(absRoot, "mdpress-*.typ")
	if err != nil {
		return fmt.Errorf("failed to create temporary Typst file: %w", err)
	}
	tmpTypFile := f.Name()
	defer func() { _ = os.Remove(tmpTypFile) }()

	if _, err := f.WriteString(typstDocument); err != nil {
		f.Close() //nolint:errcheck
		return fmt.Errorf("failed to write temporary Typst file: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("failed to close temporary Typst file: %w", err)
	}

	// Compile into a temporary file beside the output and rename it into
	// place only once typst succeeds. Compiling straight to outputPath meant a
	// failed or interrupted build had to delete whatever typst left there —
	// which was the previous, good PDF the user still had open.
	absOutput, err := filepath.Abs(outputPath)
	if err != nil {
		return fmt.Errorf("failed to resolve output file path: %w", err)
	}
	tmpPDF, err := os.CreateTemp(filepath.Dir(absOutput), ".mdpress-typst-*.pdf")
	if err != nil {
		return fmt.Errorf("failed to create temporary PDF file: %w", err)
	}
	tmpPDFPath := tmpPDF.Name()
	if err := tmpPDF.Close(); err != nil {
		_ = os.Remove(tmpPDFPath)
		return fmt.Errorf("failed to close temporary PDF file: %w", err)
	}
	defer func() { _ = os.Remove(tmpPDFPath) }() // no-op after the rename

	if err := g.compileToPDF(ctx, tmpTypFile, tmpPDFPath); err != nil {
		// An interrupt is not a typst failure; report it as itself so the CLI
		// prints "build canceled" rather than a compiler error the user cannot act on.
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return fmt.Errorf("compile typst to PDF: %w", err)
	}
	// os.CreateTemp makes the file 0600; publish it with ordinary permissions.
	if err := os.Chmod(tmpPDFPath, 0o644); err != nil { //nolint:gosec // G302: a published PDF is meant to be readable
		return fmt.Errorf("failed to set PDF permissions: %w", err)
	}
	if err := os.Rename(tmpPDFPath, absOutput); err != nil {
		return fmt.Errorf("failed to move PDF into place: %w", err)
	}
	return nil
}

// ErrCompileTimeout reports that typst did not finish within the configured
// timeout.
var ErrCompileTimeout = errors.New("typst compile timed out")

// timeoutConfigKey is the book.yaml setting that bounds typst compilation.
const timeoutConfigKey = "output.pdf_timeout"

// GenerateFromFile reads a Markdown file and generates a PDF.
func (g *Generator) GenerateFromFile(ctx context.Context, markdownFilePath string, outputPath string) error {
	content, err := utils.ReadFile(markdownFilePath)
	if err != nil {
		return fmt.Errorf("failed to read markdown file: %w", err)
	}

	return g.Generate(ctx, string(content), outputPath)
}

// compileToPDF runs 'typst compile' to convert .typ to PDF.
func (g *Generator) compileToPDF(ctx context.Context, typFilePath, outputPath string) error {
	absTypPath, err := filepath.Abs(typFilePath)
	if err != nil {
		return fmt.Errorf("failed to resolve Typst file path: %w", err)
	}

	absOutputPath, err := filepath.Abs(outputPath)
	if err != nil {
		return fmt.Errorf("failed to resolve output file path: %w", err)
	}

	// Run: typst compile [--root <root>] <input.typ> <output.pdf>
	// The --root flag lets root-relative image paths ("/images/x.png") in the
	// document resolve against the book source tree.
	runCtx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()
	args := []string{"compile"}
	if g.rootDir != "" {
		if absRoot, rerr := filepath.Abs(g.rootDir); rerr == nil {
			args = append(args, "--root", absRoot)
		} else {
			args = append(args, "--root", g.rootDir)
		}
	}
	args = append(args, absTypPath, absOutputPath)
	cmd := exec.CommandContext(runCtx, "typst", args...)
	// Once typst is killed, stop waiting for its output pipes even if a child
	// process still holds them open.
	cmd.WaitDelay = typstWaitDelay

	// Limit captured output to prevent OOM from malicious/buggy Typst documents.
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &utils.LimitedWriter{W: &stdout, N: maxTypstOutput}
	cmd.Stderr = &utils.LimitedWriter{W: &stderr, N: maxTypstOutput}

	err = cmd.Run()
	if err != nil {
		// A kill by the timeout surfaces as "signal: killed", which says
		// nothing about why or what to change.
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			return fmt.Errorf("%w after %s; a large book may need more time: raise %s in book.yaml",
				ErrCompileTimeout, g.timeout, timeoutConfigKey)
		}
		details := strings.TrimSpace(stdout.String() + stderr.String())
		if details != "" {
			return fmt.Errorf("typst compile failed: %w\noutput:\n%s", err, details)
		}
		return fmt.Errorf("typst compile failed: %w", err)
	}

	// Verify that the PDF was written. The destination may already exist as
	// an empty placeholder, so existence alone proves nothing.
	if info, err := os.Stat(absOutputPath); err != nil || info.Size() == 0 {
		return fmt.Errorf("typst compile succeeded but PDF file was not written at %s", absOutputPath)
	}

	return nil
}

// checkTypstAvailable verifies that the 'typst' command is available.
func (g *Generator) checkTypstAvailable(ctx context.Context) error {
	path, err := exec.LookPath("typst")
	if err != nil {
		return errors.New(
			"typst is not installed or not found in PATH.\n" +
				"Install Typst from https://github.com/typst/typst/releases\n" +
				"Or set it up with: cargo install typst-cli",
		)
	}
	// Verify it's actually a working typst binary by checking version
	runCtx, cancel := context.WithTimeout(ctx, typstCheckTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, path, "--version")
	if err := cmd.Run(); err != nil {
		// A build canceled while the check runs kills it too; that is the
		// cancellation, not a broken typst.
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return fmt.Errorf("typst command found at %s but failed to run: %w", path, err)
	}
	return nil
}

// checkTypstAvailable checks Typst availability.
func checkTypstAvailable(ctx context.Context) error {
	return NewGenerator().checkTypstAvailable(ctx)
}

// maxTypstOutput is the maximum bytes captured from typst's stdout/stderr.
const maxTypstOutput = 1 << 20 // 1 MB

// typstWaitDelay bounds how long a killed typst process may keep its output
// pipes open before compileToPDF stops waiting.
const typstWaitDelay = 2 * time.Second
