# `mdpress import`

[简体中文](import_zh.md)

Turn web pages and local HTML, PDF, or EPUB files into editable Markdown. For example, to revise a PDF in your browser, run

```sh
mdpress import report.pdf -o report
mdpress serve report --edit --open
```

Your edits go into the new `report` folder. The original PDF stays unchanged.

## Usage

```sh
mdpress import <source>... [flags]
```

Pass one or more web addresses or local files in reading order. Each web page or HTML file becomes a chapter. When you combine sources, each PDF or EPUB gets its own folder. Download PDFs and EPUBs before importing them.

| Option | Effect |
| --- | --- |
| `-o`, `--output` | Folder to create for the book. Defaults to a folder named after the title in the current directory. The folder must not exist yet, or must be empty. |
| `--title` | Book title. For a single source, defaults to the page title, EPUB title, or PDF filename without the extension. |
| `--author` | Book author. Defaults to the page or EPUB author. |
| `--no-images` | Link to images on the web instead of saving copies in the book. |
| `--json` | Print the result as JSON: the folder, title, chapter and image counts, and any warnings. |

## Examples

```sh
mdpress import https://go.dev/blog/go1.22
mdpress import https://example.com/part-1 https://example.com/part-2 -o series
mdpress import saved-page.html -o notes
mdpress import novel.epub -o novel
mdpress import guide.epub notes.html report.pdf -o reading
```

After editing, stop the preview with Ctrl+C. To publish the revised report as a single web page and an ebook, run

```sh
mdpress build report --format html,epub
```

## Importing PDFs

mdPress reads the PDF text layer locally. Each readable page becomes one Markdown chapter. For example, page 3 of a ten-page PDF becomes `03-page-3.md`. Skipped pages appear in the warnings and later pages keep their original numbers.

For scans, install [Tesseract](https://tesseract-ocr.github.io/tessdoc/Installation.html) and the language data you need. mdPress automatically tries OCR on pages without text when `tesseract` is on your PATH. Set `MDPRESS_OCR_LANG` to choose the language, for example `eng` for English or `chi_sim` for Simplified Chinese. The default is `eng+chi_sim`.

Check the text and reading order against the original, especially for columns, tables, and formulas. If the PDF reader cannot distinguish a discretionary hyphen at a line break from one in a part number, mdPress keeps the hyphen. Check words split across lines. Embedded images are not copied. Use an unlocked PDF of up to 128 MiB and 2,000 pages. If no page yields text, the import stops without creating a book.

## What you get

- **Book files.** The folder holds `book.yaml`, `SUMMARY.md`, one Markdown file per chapter, and an `images` folder when there are images to save. Web chapters record their address as `source` in the front matter.
- **Article text only.** For a web page, mdPress keeps the main text and leaves out navigation, sidebars, comments, sharing links, and lists of related articles. Headings, lists, tables, code blocks with their language, figures with captions, and formulas written in TeX for KaTeX, MathML, or Wikipedia carry over.
- **Local images.** When importing local HTML, mdPress copies local images only from the page’s folder and its subfolders. It skips hidden paths and symbolic links.
- **Web images.** Images, including lazy-loaded ones, are downloaded into `images/` and named by their content, so the same picture is stored once. An image that cannot be downloaded keeps its web address and is listed as a warning. Use `--no-images` to keep every image on the web.
- **EPUB structure.** An EPUB keeps its reading order, the parts of its table of contents, its cover, and links between chapters. Books protected with DRM cannot be imported.
- **Safe Markdown.** Imported books set `markdown.allow_html: false`, so markup copied from a page cannot run in a reader's browser. Text that looks like Markdown, template variables, or math is escaped.

On a Mac, you can also choose **File → Import as Markdown…** in the [desktop app](../manual/en/guide/desktop.md). It uses the text recognition built into macOS for scans.

[Build a book](build.md) · [Check a project](validate.md) · [Preview a book](serve.md)
