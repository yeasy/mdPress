# `mdpress serve`

[中文说明](serve_zh.md)

## Purpose

Build a local preview site and start an HTTP server. `serve` is meant for iterative writing: when files change, mdpress rebuilds and refreshes the browser automatically. Text that changed fades in, and the rest of the page stays still.

## Syntax

```bash
mdpress serve [source] [flags]
```

## Positional Arguments

| Argument | Required | Description |
| --- | --- | --- |
| `[source]` | No | A local book directory, a folder of books or a GitHub repository URL. Defaults to the current directory. |

## Flags

| Flag | Default | Description |
| --- | --- | --- |
| `--host <addr>` | `127.0.0.1` | HTTP listen address. By default, `serve` only accepts local connections. Use an explicit address such as `0.0.0.0` to expose it on the LAN. |
| `--port <number>` | `9000` | HTTP server port. If not explicitly set, mdpress starts at `9000` and finds the next available port. |
| `-o, --output <dir>` | `<project>/_book` | Output directory for the preview site. |
| `--open` | off | Open the preview in your browser. |
| `--edit` | off | Edit Markdown in the browser, either inline or in whole-chapter source mode. Requires a local book and a loopback address. Incompatible with `--allowed-host`. |
| `--allowed-host <name>` | none | Extra host name the preview answers to, such as a tunnel or reverse proxy you control (repeatable). `localhost`, loopback addresses and the `--host` address are always allowed. |
| `--as <kind>` | `auto` | How to open a folder: `book`, `library` or `auto`, which finds out. See [A folder of books](#a-folder-of-books). |
| `--summary <path>` | auto-detect | Explicit path to a `SUMMARY.md` file. Overrides chapters from `book.yaml` or auto-discovery. |
| `--branch <name>` | repository default branch | GitHub branch name. Only applies to remote repository inputs. |
| `--subdir <path>` | source root | Subdirectory of the source (a local folder or a remote repository) that holds the book. Must stay inside the source. |
| `--allow-plugins` | off | Execute plugins declared by a remote project's `book.yaml` (arbitrary code). Local sources always run plugins. The preview does not start if one cannot be loaded. |
| `--allow-html` | off | Render raw HTML from a remote project's Markdown. Without it a remote project previews with `markdown.allow_html` off, whatever its `book.yaml` says, because its scripts would run in the preview pages. Local sources always render it unless `book.yaml` turns it off. |
| `--config <path>` | `book.yaml` | Project configuration file. |
| `-v, --verbose` | off | Print detailed logs. |
| `-q, --quiet` | off | Print errors only. |
| `--cache-dir <path>` | system default | Custom cache directory for build artifacts. |
| `--no-cache` | off | Disable all build caching. |

## Behavior

### What Gets Previewed

Run `mdpress serve --edit` in a local book directory and open the printed address. Click rendered text to edit it in place. To edit the whole chapter, choose the **Markdown source** icon in the upper-right corner. Add `--open` to open the browser automatically. For a multilingual book, select one edition with `--subdir`, for example `mdpress serve --subdir en --edit --open`. Press Ctrl+C in the terminal to stop the server.

If someone else changes the chapter title, removes a passage or rearranges the chapter, the preview may be unable to save your changes. Copy the draft before closing the tab. Open the updated chapter and check where your changes belong before pasting them.

### A folder of books

Point `serve` at a folder whose subfolders are books, and it opens as a library:

```bash
mdpress serve ~/books
```

The first page is the shelf, with the cover and title of every book. A book without a cover gets a cloth-bound one with its title. Books in a subfolder, such as `~/books/languages/go`, stand under that folder's name. Click a book to read it; **Library** above its title in the sidebar leads back. The button beside it, or `b`, opens a list of the other books: type a few letters and press Enter to go to one without visiting the shelf.

- mdPress recognizes a library when a folder is not a book itself and at least two of its subfolders are. A book has a `book.yaml`, a `SUMMARY.md` or another project file that mdPress reads. Other folders and loose files are left out.
- A book is built when you first open it. The page you open is completed first; formulas and diagrams on the other pages follow in the background, so a book with many of them opens in about a second too. From then on it follows its files like any preview. New books appear when you return to the shelf.
- The shelf remembers in your browser how far you have read and takes you back to that chapter. Use the same address and port, since browsers keep this for each of them.
- Once you have read something, you can show only the books you are reading, have not started or have finished, and sort by name, by what you read last or by progress. **⋯** below a cover, or a right-click, pins a book to the front, marks it as finished or starts it over.
- **+** opens a book from any other folder, or adds all the books in one. They stay where they are, and mdPress keeps the list in its settings folder. **Take off the shelf** in a book's menu removes it from the list and leaves its files alone. Only a browser on this computer can add books. All books on a shelf share one address, so a script in one can read the others: add only books you trust.
- Search looks at titles and folder names. All words have to match, in any order. Press `/` to search, the arrow keys to move between books and Enter to open one.
- Nothing is written into the books. Their sites go to the cache and are removed when the server stops. With `--output`, each book gets a folder of its own there.
- `--edit`, `--open`, `--host` and `--allowed-host` apply to all books. A multilingual book whose languages can only be edited one at a time opens for reading.
- If one book cannot be built, its page says why and the others go on working.

When you serve a single book that stands among others, as in `mdpress serve ~/books/go`, its sidebar has the same link and button. The book keeps its address at `/`. They are left out with `--as book`, and when `--host` or `--allowed-host` lets others read the book. Add `--as book` if you give others access through a tunnel, so that they cannot reach the other books.

`--as library` opens a folder as a library when mdPress takes it for something else, such as a folder of code projects with a few manuals among them. `--as book` merges everything below the folder into one book, as `serve` did before. A folder named with `--config` or `--summary` is one book.

### Auto-Discovery Scope

When there is no recognized project or outline, `serve` scans for Markdown files under the source directory.

That means:

- Running `mdpress serve` inside a dedicated docs directory usually behaves as expected.
- Running it from a repository root may pull in `README.md`, `docs/`, `examples/`, `tests/`, and internal design notes.

If you only want to preview formal documentation, prefer one of these patterns:

```bash
mdpress serve ./docs
mdpress serve --config ./docs/book.yaml ./docs
```

Or provide an explicit `book.yaml` or `SUMMARY.md` in the target directory so chapter scope and order are constrained.

### Output Directory

The preview defaults to `_book/` under the project directory. A rebuild replaces a dedicated site directory. If you built the site together with HTML or EPUB downloads, refreshing the preview preserves those downloads in each language. Keep source files and attachments outside the preview directory. Use `--output ./preview` for a separate preview.

```bash
mdpress serve
mdpress serve --open
mdpress serve --output ./preview
```

If `--port` is not explicitly provided, `serve` starts at `9000` and increments until it finds a free port.

Previews on different ports share the reader's theme, text size, line spacing, two pages and sidebar width in the same browser.

### Network Binding

By default, `serve` listens on `127.0.0.1`, so only the local machine can access the preview.

If you want to expose the preview to other machines or bind to a specific interface, pass `--host` explicitly:

```bash
mdpress serve --host 0.0.0.0
mdpress serve --host 192.168.1.10 --port 9000
```

### Config Loading

For a whole book, an explicit `--config` takes precedence. mdPress looks for a relative path in the current directory first, then in the selected source directory. A missing explicit config is an error.

With no explicit config, mdPress checks `book.yaml`, GitBook metadata and navigation (`book.json` or `.gitbook.yaml`), a root `SUMMARY.md`, and then MkDocs navigation (`mkdocs.yml` or `mkdocs.yaml`). Without a recognized project or outline, it scans the directory for Markdown files.

In auto-discovery mode, mdpress skips hidden directories, `node_modules`, `vendor`, and `_book`, but it does not automatically know which Markdown files are "real chapters" versus repository notes.

## Examples

```bash
mdpress serve
mdpress serve --open
mdpress serve --host 0.0.0.0
mdpress serve --port 9000
mdpress serve --port 3000
mdpress serve --output ./preview
mdpress serve /path/to/book
mdpress serve ~/books
mdpress serve ~/projects --as library
mdpress serve https://github.com/yeasy/agentic_ai_guide
```

## Notes

- `serve` accepts GitHub repository URLs. Since v0.7.12 it also supports `--branch` and `--subdir` for previewing a non-default branch or a subdirectory of a remote repository.
- The file watcher ignores generated output (`_book/`, `*_site/`, the configured `--output` directory, and temporary swap directories), so a rebuild does not retrigger itself.
- For remote repository inputs, if `--output` is not set, the current implementation writes preview artifacts to a temporary directory. Those files are typically removed when the process exits.
- By default, `serve` only accepts local connections on `127.0.0.1`. Network exposure requires an explicit `--host`.
- The browser is not opened automatically unless `--open` is passed.
- To check pagination and print margins, export with `mdpress build --format pdf` and open the PDF.
- `serve` is for local reading and iteration. It does not produce PDF or ePub output.
- If `--quiet` and `--verbose` are both set, the current implementation gives precedence to `--quiet`.

## FAQ

### 1. Why am I seeing many Markdown files I did not intend to preview?

When a repository contains several books or has no outline, its root may include Markdown files from several unrelated projects.

Preferred fixes:

- Switch to `mdpress serve ./docs`
- Or add `book.yaml` or `SUMMARY.md`

### 2. Why does the preview look like a mix of document margins and website sidebars?

Because multi-page preview and PDF/single-page HTML target different reading modes. `serve` is optimized for browser navigation, not print layout. In site mode, prioritize navigation, width, and readability rather than PDF fidelity.

### 3. What should I check if images do not appear?

Check these first:

- Whether the relative path in Markdown is relative to the current chapter file, not the repository root
- Whether the image file actually exists
- Whether you are previewing a remote repository with unavailable external assets

For remote images, `mdpress validate` and `mdpress doctor` are the first commands to use when debugging.
