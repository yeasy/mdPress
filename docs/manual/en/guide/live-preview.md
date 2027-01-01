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

## A folder of books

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
- `--edit`, `--open`, `--host` and `--allowed-host` apply to all books. A multilingual book whose languages can only be edited one at a time opens for reading. All books share one address, so with `--edit` a script inside one book can change the others: leave out books you do not trust.
- If one book cannot be built, its page says why and the others go on working.

When you serve a single book that stands among others, as in `mdpress serve ~/books/go`, its sidebar has the same link and button. The book keeps its address at `/`. They are left out with `--as book`, and when `--host` or `--allowed-host` lets others read the book. Add `--as book` if you give others access through a tunnel, so that they cannot reach the other books.

`--as library` opens a folder as a library when mdPress takes it for something else, such as a folder of code projects with a few manuals among them. `--as book` merges everything below the folder into one book, as `serve` did before. A folder named with `--config` or `--summary` is one book.

## Several books at once

Each `mdpress serve` has a port of its own, and all of them share how you like to read: the theme, text size, line spacing, two pages, line numbers and the width of the sidebar. Set them in one book, and the next one you open has them too. A book that is already open takes them over when you come back to its tab or window, and stays at the words you were reading. While you are editing, it waits until you are done.

The browser keeps these settings, so another browser has its own. So do the addresses `127.0.0.1` and `localhost`: open your books at the same one. Your place, notes, recent pages and whether the sidebar is hidden belong to each book.

## Edit in the preview

From the folder containing your book, start the preview with editing enabled and open the address it prints. Add `--open` to open the browser automatically.

```bash
mdpress serve --edit
```

If the chapter has only a title, choose **Start writing** to open the Markdown source. Type below the heading, then choose **Return to preview**.

Click the text you want to change. The text stays where it was: the editor keeps the reading typography and the line breaks of the page. Markdown marks such as `**` and `##` stay folded while you work inside the words. `**` and other marks within a line show when you click right beside them, such as on the first letter of a bold word, and all marks show when you move the caret beside them with the arrow keys. Click a link to see and edit its target. The links mdPress adds to figures, tables, and glossary terms, footnote numbers, formulas, and code highlighting also stay as the page shows them. Click a footnote number or a formula to edit its source. In a code block, the fences stay hidden: move the caret above the first line of code to change the language. The editor saves to the chapter’s Markdown file shortly after you stop typing or when you move to another passage. The caret stays in place while you pause, and the page catches up with what you wrote: a paragraph turned into a quote, a list or a callout such as `> [!WARNING]` looks like one after about a second, and you go on writing in it without a click elsewhere. Click the space around the text, in the margins or the header, to end the edit: the page is then laid out with what you wrote. Double-click to select a word or triple-click to select a paragraph. Type, delete, cut, or paste directly over the selection. Use the arrow keys to move across paragraphs. Select text across adjacent paragraphs and type to replace it. With an input method such as Pinyin, confirming the candidate replaces the selection. Backspace at the start of a paragraph joins it to the previous paragraph, and Delete at the end joins it to the next. The preview removes a paragraph and its extra blank space when you clear its text and pause or move away. Press **Ctrl+S** (**⌘S** on macOS) to save immediately. **Esc** closes the editor and keeps any unfinished draft in the tab.

Click a cell to edit a table where it stands. The table keeps its look and its column widths, and only the rows you change are written to the Markdown.

- **Tab** and **Shift+Tab** go to the next and the previous cell, and **Return** to the cell below. Either one adds a row at the end of the table. **Shift+Return** breaks the line inside a cell, and the arrow keys move from cell to cell.
- The handles at the row and the column with the caret open a menu to insert, move, align or delete, and dragging one moves its row or column. On the keyboard, **Alt+F10** opens the row menu, **Alt+↑ / Alt+↓** moves the row, and **Alt+Shift+↑ / Alt+Shift+↓** adds a row above or below.
- Drag across cells, or press **Ctrl+A** (**⌘A** on macOS) twice for the whole table, to select cells. Copy, cut or clear them, or paste cells from a spreadsheet, a web page or another table: rows and columns are added as needed.
- **Ctrl+Z** (**⌘Z** on macOS) goes back through the whole table, not only the current cell.
- Choose **Edit Markdown source** in either menu to edit the table's Markdown, and **Back to table** to return.

While editing a paragraph, press Return to start a new one (mdPress adds the blank line Markdown needs) and Shift+Return to break the line inside it. Backspace at the start of a paragraph joins it to the end of the one before, and Delete at its end brings up the one after. In a list item, Return starts the next item with its marker or number, and Return on an empty item ends the list.

Where the preview can be edited, a bare arrow key only moves the caret and never turns the page. To go to the previous or next chapter, press ⌃⌥← / ⌃⌥→ on Mac, or Ctrl+Alt+← / Ctrl+Alt+→ on Windows or Linux. Press `?`, or hold ⌘ alone for a moment (Ctrl on Windows and Linux), to see the shortcuts the page offers. A published site still changes chapters with ← / →. With [two facing pages](output-formats.md#two-facing-pages), ← / → turn the pages everywhere, and you edit in the pages. Only the Markdown source of a whole chapter takes one column, until you return to the preview.

You can read without leaving the keyboard: `j` / `k` scroll, `d` / `u` move half a page, and `g g` / `G` go to the top and bottom, and `f` enters or leaves [focus reading](output-formats.md#focus-reading). After you search with `/` or ⌘K and open a result, the words you searched for are marked on the page; `n` / `N` step to the next and previous match, and Escape clears the marks. These keys apply only when no field or editor has the focus.

Hover over a book link for about a second to preview the passage. On a touch screen, tap the preview icon next to the link. With a keyboard, Tab to the preview button and press Enter. Select the title in the preview to jump to the passage. Click the link in the manuscript to close any preview and edit its text or destination in place. Command-click on macOS or Ctrl-click on Windows and Linux to follow the link directly. The links mdPress adds to figure and table references and to glossary terms work the same way. In a published site, a click follows them.

Choose the **Markdown source** icon in the upper-right corner to edit the whole chapter’s Markdown in the reading area. The source opens on the passage you were reading. Changes save shortly after you stop typing. Choose **Return to preview** in the same spot to go back to where you were reading, or to the words you just edited. While the source is open, the **Line numbers** icon beside it shows or hides line numbers, and the browser remembers your choice. To edit just one section and its subsections, choose **Edit section** beside its heading. **Alt+Shift+E** opens the editor at your current reading position.

If a passage fails to save as you switch chapters, return to that chapter in the same tab to recover the draft. If another tab or text editor changes the same file, mdPress keeps your draft so you can compare it with the file on disk. If an inline passage no longer matches the preview, copy its draft and open **Markdown source** to merge it into the current file.

Chapters that expand template variables may require **Markdown source**. For files larger than 4 MiB, use your usual text editor and keep the preview open.

Editing requires a trusted local copy of a single-language book. Open the loopback address printed at startup. Clone a remote book before editing it. For a multilingual project with an `en/` edition, run `mdpress serve --edit --subdir en --open` from the directory containing `LANGS.md`.

Use ordinary `mdpress serve` for LAN or tunnel previews that need `--host 0.0.0.0` or `--allowed-host`. Published sites and standalone HTML files have no source editor.

## Check before publishing

In a local preview, open **More** (⋯) in the page header and choose **Publish check**. It checks saved source for problems such as unlisted chapters, missing images, and broken chapter links and heading anchors. When the affected chapter has a preview page, its filename opens that page. Save your fixes and choose **Check again** in the dialog.

In a local `mdpress serve --edit` session, review the chapters and attached files, then choose **Download single HTML file**. Open it from browser downloads and search for the sentence you edited. Repeat the check after any source changes. You can also copy the build command to use in a terminal.

Start the local preview with `mdpress serve --edit`. Beside an unlisted file, choose **Add to outline…**, review the chapter title, then select the start or end of the book or a position before or after another chapter. Outlines that support child chapters also offer a parent picker. Choose **Add chapter** to save to the displayed outline file, rerun the check and refresh the sidebar. If someone changed the outline, choose **Reload positions** and check the placement again.

In edit mode, an issue with a certain fix shows a button for it. **Change to …** points a missing image at the project file with the same name, a broken chapter link or heading anchor at its closest match, or a misspelled `book.yaml` key at the right name. A key is offered only when the book still loads under the corrected name. When several targets are equally likely, the dialog lists them all for you to choose. For a missing author, enter the name and choose **Add to book.yaml**. A fix changes only the place its button names, then reruns the check. If the file changed after the check, the fix is not applied and the list refreshes.

Publish check works when `mdpress serve` previews a local book on the loopback address. For a multilingual book, preview one volume with a command such as `mdpress serve --subdir en`. Review layout in the exported files and use `mdpress validate --strict` to run source checks in CI.

## What Triggers A Rebuild

- Markdown source files, including `SUMMARY.md`, `GLOSSARY.md` and `LANGS.md`
- `book.yaml` / `book.yml` and the GitBook-style `book.json`
- referenced assets such as images and styles
- creating, renaming, moving or deleting files and chapter directories

Stylesheet-only changes update the CSS in place. Other changes refresh the preview: text that changed fades over to its new state, what it pushes away glides to its new place, and the rest of the page stays as it is. Your own edits on the page are on screen already and do not fade, and neither does anything when the system asks for reduced motion. If the inline editor is open when an external change arrives, the change shows around the open passage once you pause, and the caret stays put. While you edit a table, or when the change is to the same passage, it shows after the edit ends, so you can finish your draft first. Once you switch to another window with everything saved, the open passage closes by itself and the page is up to date at once. The Markdown source view takes in the new text as long as it has no unsaved changes. Check rebuild progress under **Dev** in the lower-right corner. A failed build shows a dismissible card with details and keeps the last successful preview visible.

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
