// quickstart.go implements the quickstart subcommand.
// It creates a complete sample book project so users can see results quickly.
// The command generates book.yaml, README.md, sample chapters, an images
// directory, a .gitignore for build artifacts, and next-step instructions.
package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/pkg/utils"
)

// scaffoldGitignore lists the build artifacts that default mdpress builds can
// drop into a project (site output in _book/, per-language *_site/ dirs, and
// <name>.pdf/.html/.epub files) so they are not committed by accident.
// Shared by quickstart and init scaffolding.
const scaffoldGitignore = `# mdpress build artifacts
_book/
*_site/
*.pdf
*.html
*.epub
`

// quickstartForce permits scaffolding into a non-empty directory.  Individual
// existing files are still never overwritten.
var quickstartForce bool
var quickstartLanguage string
var quickstartBlank bool

// quickstartCmd creates a sample book project.
var quickstartCmd = &cobra.Command{
	Use:   "quickstart [directory]",
	Short: "Create a sample book or start a blank manuscript",
	Long: `Create a ready-to-build sample book or use --blank to start with one chapter.
Run mdpress serve --edit --open in the new folder to start writing.

Examples:
  mdpress quickstart my-book
  mdpress quickstart my-book --lang zh-CN
  mdpress quickstart my-book --blank
  mdpress quickstart my-book --force
  mdpress quickstart`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		dir := "my-book"
		if len(args) > 0 {
			dir = args[0]
		}
		return executeQuickstart(dir)
	},
}

func init() {
	quickstartCmd.Flags().StringVar(&quickstartLanguage, "lang", "en-US", "Sample language: en-US or zh-CN")
	quickstartCmd.Flags().BoolVar(&quickstartBlank, "blank", false, "Create a manuscript with one empty chapter")
	quickstartCmd.Flags().BoolVar(&quickstartForce, "force", false, "Allow scaffolding into a non-empty directory (never overwrites existing files)")
}

// executeQuickstart creates the sample project.
func executeQuickstart(dir string) error {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("failed to resolve directory path: %w", err)
	}

	// Refuse to write into a non-empty directory unless --force is set.
	// Stat the path first so an existing regular file yields a friendly error
	// rather than a raw "readdir ...: not a directory" from os.ReadDir.
	// Use os.ReadDir instead of filepath.Glob because Glob("*") does not
	// match hidden files/directories (e.g. .git, .DS_Store), which could
	// lead to silently overwriting an existing Git repository.
	if info, statErr := os.Stat(absDir); statErr == nil {
		if !info.IsDir() {
			return fmt.Errorf("target %q exists and is a file; choose a different name", dir)
		}
		entries, err := os.ReadDir(absDir)
		if err != nil {
			return fmt.Errorf("failed to read directory %s: %w", dir, err)
		}
		if len(entries) > 0 && !quickstartForce {
			return fmt.Errorf("directory %s already exists and is not empty; choose a new directory name or pass --force", dir)
		}
	}

	projectName := filepath.Base(absDir)

	book, err := newQuickstartBook(projectName, quickstartLanguage)
	if err != nil {
		return err
	}
	message := func(english, chinese string) string {
		if book.language == "zh-CN" {
			return chinese
		}
		return english
	}
	utils.Header(message("mdpress Quickstart", "mdpress 快速开始"))
	if quickstartBlank {
		title := message("Chapter 1", "第一章")
		book = quickstartBook{language: book.language, chapters: []quickstartChapter{{"chapter.md", title, "# " + title + "\n\n"}}}
		utils.Info(message("Creating manuscript: %s", "正在创建书稿 %s"), projectName)
	} else {
		utils.Info(message("Creating sample project: %s", "正在创建示例书 %s"), projectName)
	}
	fmt.Println()

	files := []scaffoldFile{{"book.yaml", book.config(projectName)}}
	if !quickstartBlank {
		files = append(files, scaffoldFile{"README.md", book.readme})
	}
	for _, chapter := range book.chapters {
		files = append(files, scaffoldFile{chapter.file, chapter.body})
	}
	if !quickstartBlank {
		files = append(files, scaffoldFile{"images/README.md", book.imageGuide})
	}
	if err := utils.EnsureDir(absDir); err != nil {
		return err
	}
	if _, err := writeScaffold(absDir, files, func(name string) { utils.Success("%s", name) }); err != nil {
		return err
	}

	fmt.Println()
	if quickstartBlank {
		utils.Header(message("Manuscript Ready", "书稿已创建"))
	} else {
		utils.Header(message("Project Ready", "示例书已创建"))
	}
	fmt.Println()
	fmt.Println(message("  Open the book for editing in your browser", "  运行以下命令，在浏览器中打开书稿。"))
	fmt.Println()
	fmt.Printf("    %s\n", utils.Cyan(bookCommand("serve --edit --open", dir)))
	fmt.Println()
	if quickstartBlank {
		fmt.Println(message("  Choose Start writing. Your text saves automatically to chapter.md.", "  点击「开始写作」，正文会自动保存到 chapter.md。"))
	} else {
		fmt.Println(message("  Click a sentence in the preface. Your changes save automatically to preface.md.", "  点击前言中的句子，改动会自动保存到 preface.md。"))
		fmt.Println(message("  To add a chapter, create a Markdown file and choose More → Publish check → Add to outline.", "  新建 Markdown 文件后，选「更多 → 发布检查 → 加入目录」。"))
		fmt.Println(message("  To export the book, choose More → Publish check → Download single HTML file.", "  要导出整本书，请选「更多 → 发布检查 → 下载单文件网页」。"))
	}
	fmt.Println()

	return nil
}

type scaffoldFile struct{ name, contents string }

// writeScaffold preflights all paths and exclusively creates each file for
// both init and quickstart. It reports whether it added a new .gitignore.
func writeScaffold(dir string, files []scaffoldFile, created func(string)) (bool, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false, err
	}
	defer root.Close() //nolint:errcheck
	if config.IsWorkingNotesDirectory(dir) {
		return false, fmt.Errorf("refusing to create a book in the working notes directory %q", dir)
	}
	// Check the entire book before writing anything. A late conflict under
	// --force must not leave a book.yaml that points at the user's files.
	for _, file := range files {
		if parent := filepath.Dir(file.name); parent != "." {
			info, err := root.Lstat(parent)
			if err == nil && (!info.IsDir() || config.IsWorkingNotesDirectory(filepath.Join(dir, parent))) {
				return false, fmt.Errorf("refusing to create a chapter under %q: expected a project directory", parent)
			}
			if err != nil && !os.IsNotExist(err) {
				return false, fmt.Errorf("check %s: %w", parent, err)
			}
		}
		if _, err := root.Lstat(file.name); err == nil {
			return false, fmt.Errorf("refusing to overwrite existing file %q", filepath.Join(dir, file.name))
		} else if !os.IsNotExist(err) {
			return false, fmt.Errorf("check %s: %w", file.name, err)
		}
	}
	files = append(files, scaffoldFile{".gitignore", scaffoldGitignore})
	for _, file := range files {
		if err := root.MkdirAll(filepath.Dir(file.name), 0o755); err != nil {
			return false, fmt.Errorf("create directory for %s: %w", file.name, err)
		}
		f, err := root.OpenFile(file.name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if file.name == ".gitignore" && os.IsExist(err) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("create %s: %w", file.name, err)
		}
		_, writeErr := f.WriteString(file.contents)
		if err := errors.Join(writeErr, f.Close()); err != nil {
			return false, fmt.Errorf("write %s: %w", file.name, err)
		}
		if created != nil {
			created(file.name)
		}
	}
	return true, nil
}

type quickstartChapter struct {
	file, title, body string
}

type quickstartBook struct {
	language, subtitle, author, description string
	readme, imageGuide                      string
	chapters                                []quickstartChapter
	sample                                  bool
}

func newQuickstartBook(name, language string) (quickstartBook, error) {
	switch strings.ToLower(language) {
	case "zh", "zh-cn":
		return chineseQuickstartBook(name), nil
	case "en", "en-us":
		return quickstartBook{
			sample: true, language: "en-US", subtitle: "Learning mdpress by example", author: "Your Name",
			description: "A working example book that walks through mdpress features, from chapters and images to themes and multi-format publishing",
			readme:      generateQuickstartREADME(name), imageGuide: generateImagePlaceholder(),
			chapters: []quickstartChapter{
				{"preface.md", "Preface", generateQuickstartPreface()},
				{"chapter01/README.md", "Chapter 1: Getting Started", generateQuickstartChapter01()},
				{"chapter02/README.md", "Chapter 2: Advanced Usage", generateQuickstartChapter02()},
				{"chapter03/README.md", "Chapter 3: Best Practices", generateQuickstartChapter03()},
			},
		}, nil
	default:
		return quickstartBook{}, fmt.Errorf("unsupported quickstart language %q; choose en-US or zh-CN", language)
	}
}

func (book quickstartBook) config(name string) string {
	marker := ""
	if book.sample {
		marker = "# mdpress:sample\n"
	}
	var chapters strings.Builder
	for _, chapter := range book.chapters {
		fmt.Fprintf(&chapters, "  - title: %q\n    file: %q\n", chapter.title, chapter.file)
	}
	return fmt.Sprintf(`# mdpress book configuration
%s# Docs: https://github.com/yeasy/mdpress

book:
  title: %q
  subtitle: %q
  author: %q
  version: "1.0.0"
  language: %q
  description: %q
  # A styled cover is generated from the metadata above by default.
  # cover:
  #   image: "images/cover.png"  # use a custom cover image
  #   background: "#102a43"      # override the default cover background color

chapters:
%s
style:
  theme: "technical"   # technical | elegant | minimal
  page_size: "A4"
  # custom_css: "custom.css"

output:
  filename: %q
  toc: true
  cover: true
`, marker, name, book.subtitle, book.author, book.language, book.description, chapters.String(), name+".pdf")
}

const sampleExport = `- In the native Mac app, choose **File → Export Sample Book as HTML**. For your own manuscript, choose **File → Export…**, then **Whole Book** and **Single Web Page**.
- In the local browser editor, choose **More** → **Publish check** → **Download single HTML file**.
- In a terminal, run ` + "`mdpress build --format html`" + ` in the book folder.

Open the HTML file in your browser. Search for the sentence you wrote in the preface, then use the contents to jump to another chapter.
`

// generateQuickstartREADME returns the sample project README.
func generateQuickstartREADME(projectName string) string {
	return fmt.Sprintf(`# %s

This is a sample book project created with [mdpress](https://github.com/yeasy/mdpress).

## Quick Start

Open this folder in the Mac app. To edit in your browser, run:

`+"```bash"+`
mdpress serve --edit --open
`+"```"+`

Click a sentence in the preface and start typing. When you pause, your edits are saved to `+"`preface.md`"+`.

## Export the whole book

`+sampleExport+`

## Add a chapter

Create `+"`field-notes.md`"+` beside `+"`book.yaml`"+`. Start it with `+"`# Field Notes`"+` and add your text below the heading.
In the browser editor, choose **More** → **Publish check** → **Add to outline…**, select a position, then choose **Add chapter**. To edit the outline by hand, add this entry to the existing `+"`chapters`"+` list in `+"`book.yaml`"+`, keeping the indentation:

`+"```yaml"+`
  - title: "Field Notes"
    file: field-notes.md
`+"```"+`

Check the preview sidebar for your new chapter.

## Project Structure

`+"```"+`
%s/
├── book.yaml          # Book configuration
├── .gitignore         # Ignores build artifacts
├── README.md          # Project overview
├── preface.md         # Preface
├── chapter01/         # Chapter 1
│   └── README.md
├── chapter02/         # Chapter 2
│   └── README.md
├── chapter03/         # Chapter 3
│   └── README.md
└── images/            # Image assets
    └── README.md
`+"```"+`

## Common Commands

- `+"`mdpress build`"+` - Build the book (PDF by default)
- `+"`mdpress build --format html`"+` - Build the HTML version
- `+"`mdpress serve`"+` - Start the local preview server
- `+"`mdpress validate`"+` - Validate the project configuration
`, projectName, projectName)
}

// generateQuickstartPreface returns the sample preface content.
func generateQuickstartPreface() string {
	return `# Preface

In the editable browser preview or the Mac app, click this sentence and tell your readers who this book is for. Your edits are saved automatically by default.

Next, [export the whole book](chapter03/README.md) and open it in your browser.

mdpress is a Markdown publishing tool that turns Markdown source files into a polished website, PDF, standalone HTML, and EPUB output.

## About This Book

This quickstart template demonstrates the core capabilities of mdpress:

- **Markdown authoring**: Write content with a simple, readable format
- **Multiple output formats**: Generate a website, PDF, HTML, and EPUB
- **Code highlighting**: Built-in syntax highlighting for code blocks
- **Automatic TOC**: Generate navigation from your headings
- **Theme customization**: Choose built-in themes or add custom styles
`
}

// generateQuickstartChapter01 returns chapter 1 sample content.
func generateQuickstartChapter01() string {
	return `# Getting Started

This chapter introduces the basic mdpress workflow.

## Install mdpress

Install the latest version:

` + "```bash" + `
go install github.com/yeasy/mdpress@latest
` + "```" + `

## Create a Project

Create a new project with the quickstart command:

` + "```bash" + `
mdpress quickstart my-awesome-book
cd my-awesome-book
` + "```" + `

## Write Content

Each chapter is backed by a Markdown file. You can use standard Markdown syntax:

### Text Formatting

- **Bold text** uses double asterisks
- *Italic text* uses single asterisks
- ` + "`Inline code`" + ` uses backticks

### Code Blocks

Code fences support syntax highlighting for many languages:

` + "```go" + `
package main

import "fmt"

func main() {
    fmt.Println("Hello, mdpress!")
}
` + "```" + `

` + "```python" + `
def hello():
    print("Hello, mdpress!")

if __name__ == "__main__":
    hello()
` + "```" + `

## Build Output

After writing content, run the build commands:

` + "```bash" + `
# Build PDF
mdpress build

# Build HTML
mdpress build --format html

# Build multiple formats
mdpress build --format pdf,html,epub
` + "```" + `
`
}

// generateQuickstartChapter02 returns chapter 2 sample content.
func generateQuickstartChapter02() string {
	return `# Advanced Usage

This chapter covers a few advanced mdpress features.

## Understand the Config File

book.yaml is the central project config file and controls how your book is built.

### Book Metadata

` + "```yaml" + `
book:
  title: "Book Title"
  subtitle: "Subtitle"
  author: "Author"
  version: "1.0.0"
  language: "en-US"
` + "```" + `

### Theme Settings

mdpress includes several built-in themes:

| Theme | Style | Best for |
|------|------|----------|
| technical | Clean and professional | Technical writing and developer books |
| elegant | Refined and expressive | Essays and literary work |
| minimal | Sparse and direct | Notes and manuals |

### Custom Styles

Point ` + "`custom_css`" + ` to a CSS file for additional styling:

` + "```yaml" + `
style:
  custom_css: "custom.css"
` + "```" + `

## Live Preview

Start the preview server with:

` + "```bash" + `
mdpress serve
` + "```" + `

When Markdown files change, the browser refreshes automatically.

## Build From GitHub

mdpress can build directly from a GitHub repository:

` + "```bash" + `
mdpress build https://github.com/yeasy/agentic_ai_guide
mdpress build github.com/yeasy/agentic_ai_guide --branch main
` + "```" + `
`
}

// generateQuickstartChapter03 returns chapter 3 sample content.
func generateQuickstartChapter03() string {
	return `# Best Practices

## Export the whole book

Check for unlisted chapters, missing images and broken links before you share your book.

` + sampleExport + `

## Project Organization

Recommended project layout:

` + "```" + `
my-book/
├── book.yaml          # Required config file
├── README.md          # Project overview
├── preface.md         # Preface
├── chapter01/         # One directory per chapter
│   ├── README.md      # Chapter entry file
│   └── section01.md   # Chapter subsection
├── chapter02/
│   └── README.md
├── images/            # Centralized image assets
│   ├── diagram01.png
│   └── screenshot.jpg
├── GLOSSARY.md        # Optional glossary
└── SUMMARY.md         # Optional TOC definition (GitBook compatible)
` + "```" + `

## Writing Tips

1. **Use one directory per chapter** to keep large books organized.
2. **Centralize images** under ` + "`images/`" + ` so asset paths stay predictable.
3. **Use meaningful file names** such as ` + "`setup.md`" + ` and ` + "`deployment.md`" + `.
4. **Outline first, fill in later** by drafting headings before writing details.

## Validation

Before building, validate the project:

` + "```bash" + `
mdpress validate
` + "```" + `

The validator checks:

- Config syntax
- Referenced Markdown files
- Image paths
- Chapter definitions

## Version Control

Use Git to track your book project:

` + "```bash" + `
git init
git add .
git commit -m "Initialize book project"
` + "```" + `

> Tip: the generated ` + "`.gitignore`" + ` already excludes build artifacts (` + "`_book/`" + `, ` + "`*_site/`" + `, ` + "`*.pdf`" + `, ` + "`*.html`" + `, ` + "`*.epub`" + `) so they are not committed.
`
}

// generateImagePlaceholder returns the images directory README.
func generateImagePlaceholder() string {
	return `# Image Assets

Store book images in this directory.

## Supported Formats

- PNG (.png)
- JPEG (.jpg, .jpeg)
- SVG (.svg)
- GIF (.gif)

## Usage

Reference images in Markdown like this:

` + "```markdown" + `
![Example image](images/example.png)
` + "```" + `

## Cover Image

mdpress generates a styled cover from your book metadata by default. To use a custom image instead, point ` + "`book.cover.image`" + ` in book.yaml at a file in this directory:

` + "```yaml" + `
book:
  cover:
    image: "images/cover.png"
` + "```" + `
`
}
