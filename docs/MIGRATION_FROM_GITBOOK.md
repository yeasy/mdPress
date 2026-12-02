# Using a GitBook project with mdPress

[简体中文](MIGRATION_FROM_GITBOOK_zh.md)

## Preview your existing book

mdPress can publish a GitBook or HonKit book directly. Start in the directory containing `book.json`, the Git Sync file `.gitbook.yaml`, or your `SUMMARY.md`. Choose a new output directory for the preview so you can keep your existing published site.

```sh
mdpress serve --open --output ../mdpress-preview
```

Check the chapter order, open a page with images, and follow a link to another chapter. Press Ctrl+C in the terminal when you finish. If the result works for your readers, keep editing the original Markdown. To publish a standalone HTML edition, run `mdpress build --format html --output ../handbook.html`. [Install mdPress](manual/en/getting-started/installation.md) · [Choose an output format](manual/en/guide/output-formats.md)

## Convert GitBook-specific content

If your chapters use GitBook hints, tabs, or code wrappers, preview the changes before rewriting the files.

```sh
mdpress migrate --dry-run
```

The terminal report lists the files mdPress would create or change and any warnings about configuration or plugins. Once you have a saved copy of the project, you can run the migration, inspect the changes in Git, and build the result. [Migration steps and before-and-after examples](manual/en/guide/migrating-from-gitbook.md) · [Command reference](commands/migrate.md)
