# mdPress User Manual

Turn a folder of PDFs, web pages, and notes into a book. Write in the native Mac app, or edit Markdown in your browser and publish from the command line on Windows, macOS, and Linux.

## Publish your first book

[Install the native Mac app](getting-started/installation.md#macos-desktop-app). Choose **File → Create from Sample…**, pick a location, and click **Create**. Edit a sentence and press ⌘S. Choose **File → Export…**, then **Whole Book** and **Single Web Page** to share the book as one file. [Mac guide](guide/desktop.md)

If `mdpress` is on your PATH, run these two commands to build a sample book. For Windows, macOS, and Linux downloads, follow the [command-line installation steps](getting-started/installation.md#command-line-tool).

```sh
mdpress quickstart my-book
mdpress build my-book --format html
```

Open `my-book/my-book.html` in your browser. To change the book, edit `my-book/preface.md` and build again. The [quick start](getting-started/quickstart.md) shows how to preview changes as you write.

## Work with your own files

- **Publish an existing manuscript.** Pass a Markdown file to publish just that document, or a folder for a whole book. See [project structure](getting-started/project-structure.md) for how mdPress finds chapters.
- **Keep an existing outline.** Use your GitBook table of contents or MkDocs navigation. See [configuration](getting-started/configuration.md) to choose chapter order, title, or theme.
- **Start with a PDF.** In the Mac app, choose **File → Import as Markdown…** to create an editable draft. The development CLI also supports [PDF import](reference/cli-commands.md#import).
- **Find a passage.** Open a folder in the Mac app and click **Set Up Knowledge Base…** to search your [folder knowledge base](guide/knowledge-base.md) and check sources.
- **Prepare a copy for readers.** Compare [output formats](guide/output-formats.md), check a book in [live preview](guide/live-preview.md), or [publish it from CI](best-practices/ci-cd.md).
- **Find an answer.** Start with the [FAQ](troubleshooting/faq.md) for common questions, [troubleshooting](troubleshooting/common-issues.md) for a failed build, or the [command reference](reference/cli-commands.md) for an option.
