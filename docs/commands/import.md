# `mdpress import`

[简体中文](import_zh.md)

Use this command to turn web pages, saved HTML files, or EPUBs into a Markdown book that you can edit and then build as a PDF, EPUB, or website. Markdown is the editable middle step, so any source can reach any output format.

## Usage

```sh
mdpress import <source>... [flags]
```

A source can be a web address (`https://…`), a saved HTML page, or an `.epub` file. Give several sources to make one book, in the order given: each web page or HTML file becomes a chapter, and each EPUB imported with other sources becomes a part, in a folder of its own.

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
mdpress import guide.epub notes.html https://example.com/faq -o reading
```

Preview the book or export it. For a trusted local copy, add `--edit` to the preview command to edit the Markdown in your browser.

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

PDF files are not accepted here. A PDF records where text is drawn, not its structure, so rebuilding a book from one needs a review of the result. The mdPress app for macOS imports PDFs, including scanned pages, with **File › Import as Markdown…**, alone or together with other documents.

[Build a book](build.md) · [Check a project](validate.md) · [Preview a book](serve.md)
