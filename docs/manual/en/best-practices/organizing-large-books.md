# Organizing large books

When a book grows, keep the filenames stable and use the outline to control what readers see. You can then move a chapter earlier in the book or shorten its navigation label without renaming the Markdown file that other chapters link to.

## Keep one outline

This operations handbook has an introduction and two related procedures. The `operations/README.md` page introduces the procedures. The screenshot lives in a shared assets directory.

```text
handbook/
├── book.yaml
├── SUMMARY.md
├── README.md
├── operations/
│   ├── README.md
│   ├── backup.md
│   └── restore.md
└── assets/
    └── restore.png
```

Set the book title and author in `book.yaml`. With no `chapters` list in the config, mdPress reads the outline from `SUMMARY.md`.

```yaml
book:
  title: "Operations Handbook"
  author: "Operations Team"
```

Write the following in `SUMMARY.md`. Each path starts at the book’s root. Indent a chapter by two spaces to place it under the preceding entry.

```markdown
# Summary

- [Introduction](README.md)
- [Operations](operations/README.md)
  - [Back up the system](operations/backup.md)
  - [Restore from a backup](operations/restore.md)
```

If you already maintain the outline in `book.yaml`, put the same entries under `chapters` and nest the two procedures under `sections`. An explicit chapter list takes precedence over the automatically discovered summary. For a print edition, set `output.toc_max_depth` to choose how many levels appear in the PDF contents. [Configure a book](../getting-started/configuration.md)

## Link to a chapter, section, or image

In chapter text, relative paths start in the directory containing that chapter. In `operations/backup.md`, give the verification step an explicit heading ID. Readers can still reach it if you later reword the heading.

```markdown
# Back up the system

## Verify the backup {#verify-backup}

Record the date of the most recent successful backup.
```

In `operations/restore.md`, link directly to the step. Both chapters are in the same directory, while the screenshot is one directory up.

```markdown
# Restore from a backup

Before restoring, [verify the backup](backup.md#verify-backup).

![Restore dialog with the backup date selected](../assets/restore.png)
```

Split a long chapter when readers need to find or link to its procedures independently. When you move an existing file, update its path in the outline, links to it from other chapters, and relative paths inside the file itself.

## Check the book after a move

Run these commands from inside `handbook/`.

```sh
mdpress validate --strict
mdpress build --format site
```

Validation checks the chapter list, local links, heading anchors, and images. With the settings above, the website starts at `_book/index.html`. Open the restore chapter, follow the link to the verification step, and check that the screenshot appears. For a multi-author book, run the same validation in CI when someone changes a chapter or the outline. [Continuous integration](ci-cd.md) · [Build performance](performance.md)
