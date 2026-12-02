# Quick Start

This walkthrough uses the command-line tool. If you downloaded an archive and your terminal cannot find `mdpress`, use the commands for your system in [Installation](installation.md). To work in a Mac window, see the [desktop guide](../guide/desktop.md).

## Create a book and open it

Run these commands from the folder where you want to keep your project. Choose a new folder name if `my-book` already contains files.

```sh
mdpress quickstart my-book
cd my-book
mdpress build --format html
```

Open `my-book.html` in your browser. This file contains the whole book and can be shared. The Markdown files in the project are the ones you edit.

## Make a change and preview it

```sh
mdpress serve --open
```

Leave the terminal running. In your editor, change a sentence in `preface.md` and save. Open the preface in the browser to see the updated text. If the browser did not open, visit the address printed in the terminal.

To add a chapter, create a Markdown file and add its path to the existing `chapters` list in `book.yaml`. The generated project README includes an example. You can also set the book title and author in `book.yaml`.

## Export the revised book

Return to the terminal and press Ctrl+C to stop the preview. Then run:

```sh
mdpress validate --strict
mdpress build --format html
```

Open `my-book.html` again to check your changes. To publish a website, use `mdpress build --format site` and deploy the contents of `_book/`. See [output formats](../guide/output-formats.md) for PDF and EPUB.
