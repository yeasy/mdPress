# mdPress User Manual

Search your research folder, turn PDFs, web pages, and EPUBs into chapters, and edit the Markdown on your desktop or in your browser on Windows, macOS, or Linux. Publish a website, a single HTML file, a PDF, or an EPUB.

## Publish your first book

Follow the [installation guide](getting-started/installation.md) to get **mdPress Desktop**. Choose **Open a sample**, change one sentence, save and click **Export**. See the [desktop guide](guide/cross-platform-desktop.md) for writing, search and publishing. Mac users can also use the [native Mac app](guide/desktop.md).

If you can already run `mdpress` in your terminal, try these two commands:

```sh
mdpress quickstart my-book
mdpress build my-book --format html
```

Open `my-book/my-book.html` in your browser. To change the book, edit `my-book/preface.md` and build again. The [quick start](getting-started/quickstart.md) shows how to preview changes as you write.

## Work with your own files

- **Publish an existing manuscript.** Pass a Markdown file to publish just that document, or a folder for a whole book. See [project structure](getting-started/project-structure.md) for how mdPress finds chapters.
- **Keep an existing outline.** Use your GitBook table of contents or MkDocs navigation. See [configuration](getting-started/configuration.md) to choose chapter order, title, or theme.
- **Start with a PDF.** Run [`mdpress import report.pdf -o draft`](reference/cli-commands.md#import), then open the new draft with `mdpress serve --edit --open draft`.
- **Find a passage.** Run `mdpress kb index --open` in your research folder to search your [folder knowledge base](guide/knowledge-base.md) by keyword and check sources.
- **Prepare a copy for readers.** Compare [output formats](guide/output-formats.md), check a book in [live preview](guide/live-preview.md), or [publish it from CI](best-practices/ci-cd.md).
- **Find an answer.** Start with the [FAQ](troubleshooting/faq.md) for common questions, [troubleshooting](troubleshooting/common-issues.md) for a failed build, or the [command reference](reference/cli-commands.md) for an option.
