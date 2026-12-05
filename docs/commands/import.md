# `mdpress import`

[简体中文](import_zh.md)

Use this command to turn web pages, saved HTML files, or an EPUB into a Markdown book that you can edit and then build as a PDF, EPUB, or website. Markdown is the editable middle step, so any source can reach any output format.

## Usage

```sh
mdpress import <source>... [flags]
```

A source can be a web address (`https://…`), a saved HTML page, or an `.epub` file. Give several web addresses or HTML files to make one book: each becomes a chapter, in the order given. An EPUB is imported on its own.

| Option | Effect |
| --- | --- |
| `-o`, `--output` | Folder to create for the book. Defaults to a folder named after the title in the current directory. The folder must not exist yet, or must be empty. |
| `--title` | Book title. Defaults to the page or EPUB title. |
| `--author` | Book author. Defaults to the page or EPUB author. |
| `--no-images` | Link to images on the web instead of saving copies in the book. |
| `--json` | Print the result as JSON: the folder, title, chapter and image counts, and any warnings. |

## Examples

```sh
mdpress import https://go.dev/blog/go1.22
mdpress import https://example.com/part-1 https://example.com/part-2 -o series
mdpress import saved-page.html -o notes
mdpress import novel.epub -o novel
```

Then read, edit, or build the result like any other book:

```sh
mdpress serve novel
mdpress build novel --format pdf,epub
```

## What you get

- **Book files.** The folder holds `book.yaml`, `SUMMARY.md`, one Markdown file per chapter, and an `images` folder. Web chapters record their address as `source` in the front matter.
- **Article text only.** For a web page, mdPress keeps the main text and leaves out navigation, sidebars, comments, sharing links, and lists of related articles. Headings, lists, tables, code blocks with their language, figures with captions, and formulas written in TeX for KaTeX, MathML, or Wikipedia carry over.
- **Images.** Images, including lazy-loaded ones, are downloaded into `images/` and named by their content, so the same picture is stored once. An image that cannot be downloaded keeps its web address and is listed as a warning. Use `--no-images` to keep every image on the web.
- **EPUB structure.** An EPUB keeps its reading order, the parts of its table of contents, its cover, and links between chapters. Books protected with DRM cannot be imported.
- **Safe Markdown.** Imported books set `markdown.allow_html: false`, so markup copied from a page cannot run in a reader's browser. Text that looks like Markdown, template variables, or math is escaped.

PDF files are not accepted here. A PDF records where text is drawn, not its structure, so rebuilding a book from one needs a review of the result. The mdPress app for macOS can import a text-based PDF with **File › Import as Markdown…**.

[Build a book](build.md) · [Check a project](validate.md) · [Preview a book](serve.md)
