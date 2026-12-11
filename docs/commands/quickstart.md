# `mdpress quickstart`

[中文说明](quickstart_zh.md)

## Purpose

Create a sample book to try mdPress, or start your own manuscript with a single chapter.

## Syntax

```bash
mdpress quickstart [directory] [flags]
```

## Positional Arguments

| Argument | Required | Description |
| --- | --- | --- |
| `[directory]` | No | Target directory. The default is `my-book`. |

## Flags

| Flag | Default | Description |
| --- | --- | --- |
| `--lang <language>` | `en-US` | Choose English (`en-US`) or Chinese (`zh-CN`) for the generated book. |
| `--blank` | off | Create `book.yaml`, `.gitignore`, and `chapter.md` with a chapter heading ready to edit. |
| `--force` | off | Allow a non-empty directory. The command stops if a file it needs to create already exists. An existing `.gitignore` is kept. |
| `-v, --verbose` | off | Print detailed logs. |
| `-q, --quiet` | off | Suppress logs. The command still lists the files it creates. |

## What Gets Created

The sample book contains these files.

- `book.yaml`
- `README.md`
- `preface.md`
- `chapter01/README.md`
- `chapter02/README.md`
- `chapter03/README.md`
- `images/README.md`
- `.gitignore` (ignores build artifacts: `_book/`, `*_site/`, `*.pdf`, `*.html`, `*.epub`)

## Examples

```bash
# Try the sample book
mdpress quickstart my-book

# Start writing in chapter.md
mdpress quickstart my-draft --blank
```

## Recommended Next Commands

```bash
cd my-book
mdpress serve --edit --open
```

Click the text in the preface of the sample book, or in the first chapter of a blank manuscript, to edit it in place. Press Ctrl+C to stop the preview. Run `mdpress validate --strict` before publishing to check for unlisted chapters.

## Notes

To create `book.yaml` for Markdown files you already have, run [`mdpress init`](init.md) in their directory.
