# Live Preview

`mdpress serve` builds the site preview, starts a local HTTP server, and reloads the browser when source files change. It accepts a local directory or a GitHub URL; when no source is passed, it uses the current directory.

## Start It

```bash
mdpress serve
```

By default it listens on `127.0.0.1:9000`, writes preview output to `_book/`, and does not open the browser automatically.

## Useful Flags

- `--open` opens the browser after startup.
- `--host 0.0.0.0` exposes the server on your network.
- `--port 3000` picks a specific port. If you do not set it, mdPress starts at `9000` and uses the first free port.
- `--output ./preview` writes the generated site to a different directory.
- `--summary SUMMARY.md` forces chapter order from a specific summary file.
- `--subdir docs` previews the book in a subdirectory of the source (or of the current directory).

Example:

```bash
mdpress serve --host 0.0.0.0 --port 3000 --open
```

When previewing a GitHub repository, `--branch` selects the branch:

```bash
mdpress serve https://github.com/yeasy/agentic_ai_guide --branch main
```

## What Triggers A Rebuild

- Markdown source files, including `SUMMARY.md`, `GLOSSARY.md` and `LANGS.md`
- `book.yaml` / `book.yml` and the GitBook-style `book.json`
- referenced assets such as images and styles
- creating, renaming, moving or deleting files and chapter directories

A change that touches only stylesheets swaps the CSS in place; any other change in the same burst reloads the page.

## Host Check

The preview server only answers requests addressed to `localhost`, `127.0.0.1` or `[::1]` (plus the address passed with `--host`). Requests for any other host name are refused with `403 Forbidden`. This blocks DNS-rebinding attacks, in which a web page you visit points its own domain at `127.0.0.1` to read your preview or its live-reload channel.

With `--host 0.0.0.0` the server also accepts the network IP addresses it prints and this machine's host name (with or without `.local`). Open the preview through one of those. To reach it through a tunnel or reverse proxy you control, name that host explicitly with `--allowed-host` (repeatable):

```bash
mdpress serve --allowed-host preview.example.com
```

## Notes

- The preview is assembled exactly like `mdpress build --format site`, glossary page included. Next to the site, `_book/standalone.html` holds the whole book as one self-contained page; it is written in the background after each rebuild, so the browser reloads as soon as the site is ready and the file follows a moment later.
- `serve` is a browser preview path. Use `mdpress build --format pdf` or `mdpress build --format html` if you need final pagination checks.
- If you run from a repo root without `book.yaml` or `SUMMARY.md`, mdPress falls back to auto-discovery and may pick up more Markdown files than you intended.
