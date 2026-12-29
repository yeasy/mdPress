# Quick Start

This walkthrough uses the command-line tool. If you downloaded an archive and your terminal cannot find `mdpress`, use the commands for your system in [Installation](installation.md). To work in a Mac window, see the [desktop guide](../guide/desktop.md).

## Open a sample book for editing

Run these commands from the folder where you want to keep your project. Choose a new folder name if `my-book` already contains files.

```sh
mdpress quickstart my-book
mdpress serve --edit --open my-book
```

Leave the terminal running. If your browser did not open, visit the address printed in the terminal. Click a sentence in the preface and change it. When you pause, mdPress saves your edit to `preface.md`.

To start with a blank manuscript, add `--blank` to the first command. Choose **Start writing** and type below the heading. Your text saves to `chapter.md`. Choose **Return to preview** to see the result.

To add a chapter, create a Markdown file next to `book.yaml`. In [Publish check](../guide/live-preview.md), choose **Add to outline…** beside the new file, pick a position and confirm. Set the book title and author in `book.yaml`.

## Export the revised book

In the browser, choose **More → Publish check**, review the chapters and attachments, then click **Download single HTML file**. Open the download, search for the sentence you edited and follow the contents to another chapter.

To export from the terminal instead, press Ctrl+C to stop the preview and run these commands.

```sh
mdpress validate my-book --strict
mdpress build my-book --format html
```

Open `my-book/my-book.html` in your browser. The file contains the whole book and is ready to share. To publish a website, use `mdpress build my-book --format site` and deploy the contents of `my-book/_book/`. See [output formats](../guide/output-formats.md) for PDF and EPUB.
