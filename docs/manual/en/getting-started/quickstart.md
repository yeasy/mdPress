# Quick Start

Create a sample project with:

```bash
mdpress quickstart my-book
cd my-book
mdpress serve
```

Open the URL printed by the server. Edit `preface.md` to see the preview update.

The generated config uses the project name as the PDF filename base and is ready for editing immediately.

`mdpress quickstart` defaults to `my-book`. It refuses to write into a non-empty directory.

## Next Steps

- Edit `book.yaml` for title, author, theme, and output settings.
- To add a new chapter, create its Markdown file and add it to the existing `chapters` list in `book.yaml`. The generated `README.md` includes a copyable example.
- Press Ctrl+C to stop the preview. Run `mdpress validate --strict` to catch unlisted chapters, then `mdpress build --format html` to export the book.
