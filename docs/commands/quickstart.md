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
| `--force` | off | Allow a non-empty directory. The command checks for conflicting book files before writing anything. An existing `.gitignore` is kept. |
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
mdpress serve --edit --open my-book
```

Click a sentence in the preface to edit it. For a blank manuscript, replace `my-book` with `my-draft` and choose **Start writing**. Pause to save to `chapter.md`, then choose **Return to preview**.

Press Ctrl+C to stop the preview. Before publishing, run `mdpress validate --strict` in the book folder to check for unlisted chapters.

## Notes

To create `book.yaml` for Markdown files you already have, run [`mdpress init`](init.md) in their directory.
