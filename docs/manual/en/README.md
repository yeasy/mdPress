# mdPress User Manual

Edit local Markdown in your browser on Windows, macOS, or Linux. Turn web pages and EPUBs into chapters and publish a website, a single HTML file, a PDF, or an EPUB. The macOS desktop app also imports PDFs and builds a searchable knowledge base from a folder.

## Publish your first book

If you prefer working in a window, follow the [Mac desktop guide](guide/desktop.md) to open a sample, edit a chapter, and export it. For the command line on macOS, Windows, or Linux, start with the [installation guide](getting-started/installation.md). It shows how to run mdPress from the folder you downloaded.

If you can already run `mdpress` in your terminal, try these two commands:

```sh
mdpress quickstart my-book
mdpress build my-book --format html
```

Open `my-book/my-book.html` in your browser. To change the book, edit `my-book/preface.md` and build again. The [quick start](getting-started/quickstart.md) shows how to preview changes as you write.

## Work with your own files

- **Publish an existing manuscript.** Pass a Markdown file to publish just that document, or a folder for a whole book. See [project structure](getting-started/project-structure.md) for how mdPress finds chapters.
- **Keep an existing outline.** Use your GitBook table of contents or MkDocs navigation. See [configuration](getting-started/configuration.md) to choose chapter order, title, or theme.
- **Build a Folder Knowledge Base.** Turn any folder of PDFs, Markdown notes, DOCX, EPUB, and HTML into a searchable, citable knowledge base on your Mac, and query it from Claude Code or `mdpress kb`. See [Folder Knowledge Base](guide/knowledge-base.md).
- **Prepare a copy for readers.** Compare [output formats](guide/output-formats.md), check a book in [live preview](guide/live-preview.md), or [publish it from CI](best-practices/ci-cd.md).
- **Find an answer.** Start with the [FAQ](troubleshooting/faq.md) for common questions, [troubleshooting](troubleshooting/common-issues.md) for a failed build, or the [command reference](reference/cli-commands.md) for an option.
