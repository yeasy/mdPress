# `mdpress migrate`

[简体中文](migrate_zh.md)

Use this command to convert GitBook or HonKit configuration and supported Markdown tags in place. To preview the book with its original sources, use `mdpress serve`. [Start with an existing GitBook project](../MIGRATION_FROM_GITBOOK.md)

## Usage

```sh
mdpress migrate [directory] [flags]
```

The directory defaults to the current working directory. Choose the directory containing `book.json`, a Git Sync project’s `.gitbook.yaml`, or a standalone `SUMMARY.md`.

| Option | Effect |
| --- | --- |
| `--dry-run` | List proposed changes, notes, and warnings without writing files. |
| `--force` | Allow an existing `book.yaml` to be replaced during configuration conversion. Back up that file before using this option. |

## Example

```sh
mdpress migrate ./my-gitbook --dry-run
```

Review the terminal report. Once you have committed or copied your sources, run the command again without `--dry-run`.

```sh
mdpress migrate ./my-gitbook
mdpress validate ./my-gitbook
```

## Changes to the project

- **Configuration.** When `book.json` exists, mdPress reads it and creates `book.yaml` alongside it. The generated configuration carries over book metadata, defaults to the `technical` theme, and enables the table of contents. Custom variables receive `book.*` keys to preserve references such as `{{ book.product }}`. Without `book.json`, the configuration conversion is skipped.
- **Chapters.** A conventional `SUMMARY.md` already provides the reading order. When `book.json` specifies a different root or summary path, the generated YAML records the chapters found there. A Git Sync project’s `.gitbook.yaml` identifies the content root and navigation file.
- **Markdown.** An `info` hint becomes a `> [!NOTE]` alert. Code wrappers yield fenced code blocks, and tab titles become level-four headings. Before rewriting a Markdown file, mdPress saves the original in a sibling file with the `.bak` suffix. Skipping an existing YAML file still allows Markdown rewrites.
- **Report.** The command prints created, modified, and skipped items along with any notes and warnings. Review items such as GitBook plugins, custom styles, and redirects in their original configuration. In a Git repository, `git status --short` lists new files and `git diff` shows edits to tracked chapters.

[Template conversion examples](../manual/en/guide/migrating-from-gitbook.md) · [Build a book](build.md) · [Check a project](validate.md)
