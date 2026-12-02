# Live Preview

`mdpress serve` builds the site preview, starts a local HTTP server, and reloads the browser when source files change. From your book folder, start the preview with the command below. You can also give it a book folder or a GitHub repository URL.

## Start It

```bash
mdpress serve
```

Open the address printed in the terminal, usually `http://127.0.0.1:9000`. The preview is written to `_book/` by default. Leave the command running while you edit and press Ctrl+C to stop it.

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

## Edit a section in the preview

From the folder containing your book, start the preview with editing enabled.

```bash
mdpress serve --edit --open
```

1. Choose **Edit section** beside a heading to open its Markdown, including the heading and any subsections up to the next heading of the same or higher level. **Edit chapter** opens the entire chapter file. **Alt+Shift+E** opens the editor at your current reading position.
2. Choose **Save source** or press **Ctrl+S** (**⌘S** on macOS) to write your changes to the chapter’s `.md` file. mdPress reports the rebuild result in the preview. To set the work aside, press **Esc**. Reopen the same editor in this tab to resume your draft. Save to disk before closing the tab if you need to keep it.

If the chapter file changes in another tab or text editor, the revision check covers the whole file. Compare the current source shown in the editor with your draft, merge the changes you want to keep, then choose **I have reviewed the current source** and **Save source**. If the section can no longer be found, choose **Copy draft** and use **Edit chapter** to apply the changes.

Use **Edit chapter** if mdPress cannot match a rendered heading to the source, for example in a chapter that expands template variables. For files larger than 4 MiB, use your usual text editor and keep the preview open.

Editing requires a trusted local copy of a single-language book. Open the loopback address printed at startup. Clone a remote book before editing it. For a multilingual project with an `en/` edition, run `mdpress serve --edit --subdir en --open` from the directory containing `LANGS.md`.

Use ordinary `mdpress serve` for LAN or tunnel previews that need `--host 0.0.0.0` or `--allowed-host`. Published sites and standalone HTML files have no source editor.

## Check before publishing

In a local preview, choose **Publish check** in the page header. It checks saved source for problems such as unlisted chapters, missing images, and broken chapter links and heading anchors. When the affected chapter has a preview page, its filename opens that page. Save your fixes and choose **Check again** in the dialog.

Start the local preview with `mdpress serve --edit`. Beside an unlisted file, choose **Add to outline…**, review the chapter title, then select the start or end of the book or a position before or after another chapter. Outlines that support child chapters also offer a parent picker. Choose **Add chapter** to save to the displayed outline file, rerun the check and refresh the sidebar. If someone changed the outline, choose **Reload positions** and check the placement again.

Publish check works when `mdpress serve` previews a local book on the loopback address. For a multilingual book, preview one volume with a command such as `mdpress serve --subdir en`. Review layout in the exported files and use `mdpress validate --strict` to run source checks in CI.

## What Triggers A Rebuild

- Markdown source files, including `SUMMARY.md`, `GLOSSARY.md` and `LANGS.md`
- `book.yaml` / `book.yml` and the GitBook-style `book.json`
- referenced assets such as images and styles
- creating, renaming, moving or deleting files and chapter directories

Stylesheet-only changes update the CSS in place. Other changes refresh the preview. If the inline editor is open when an external change arrives, you can finish your draft before the preview refreshes.

## Host Check

The preview server only answers requests addressed to `localhost`, `127.0.0.1` or `[::1]` (plus the address passed with `--host`). Requests for any other host name are refused with `403 Forbidden`. This blocks DNS-rebinding attacks, in which a web page you visit points its own domain at `127.0.0.1` to read your preview or its live-reload channel.

With `--host 0.0.0.0` the server also accepts the network IP addresses it prints and this machine's host name (with or without `.local`). Open the preview through one of those. To reach it through a tunnel or reverse proxy you control, name that host explicitly with `--allowed-host` (repeatable):

```bash
mdpress serve --allowed-host preview.example.com
```

## Notes

- The preview is assembled exactly like `mdpress build --format site`, glossary page included. Next to the site, `_book/standalone.html` holds the whole book as one self-contained page; it is written in the background after each rebuild, so the browser reloads as soon as the site is ready and the file follows a moment later.
- To check printed page breaks, run `mdpress build --format pdf` and open the PDF. To proofread the shareable HTML file, build with `--format html`.
- If the preview includes unrelated Markdown files, point the command at the folder containing your book or set the [chapter order](../getting-started/project-structure.md).
