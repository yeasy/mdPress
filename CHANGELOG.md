# Changelog

All notable changes to this project will be documented in this file. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.0.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

---

## [Unreleased]

---

## [0.48.0] - 2027-01-01

### Added

- Every book in `mdpress serve` leads to the other ones. Beside **Library** above its title, a button, or the key `b`, lists them with your place in each: type a few letters and press Enter to go on to another book. This is also there when you serve a single book that stands among others, such as `mdpress serve ~/books/go`.
- **+** on the shelf opens a book from any other folder, or adds all the books in one. They stay where they are, and the shelf remembers them. Only a browser on the same computer can add books.
- The shelf shows all books or only those you are reading, have not started or have finished, and sorts them by name, by what you read last or by progress. The menu below each cover, or a right-click, pins a book to the front, marks it as finished or starts it over.

### Changed

- A book with many formulas or diagrams opens several times faster the first time in `mdpress serve`. The page you open is completed first and the rest follows in the background, where the whole book used to be finished before anything showed. Formulas are typeset on all processor cores, which also speeds up `mdpress build`.
- Going from the shelf to a book and back fades from one page into the next. In Chrome and Edge, the page behind a cover is made ready while the pointer rests on it, if the book is open already.

### Fixed

- A book that left the shelf while `mdpress serve` was running is no longer watched and built.
- With two facing pages, the open pages stay where they are when the book is rebuilt while a table stands at their top, and closing the Markdown source leads back to them also on a slow computer.

---

## [0.47.1] - 2027-01-01

### Changed

- Two facing pages turn and open without hitches in a long chapter. Every section now has its pages laid out by itself, where the whole chapter used to be laid out again for each section that came in. Turning back past the start of a section, or into the previous chapter, takes a fraction of the time it did.

### Fixed

- With two facing pages, reloading, Back and Forward lead to the pages that were open. They could show other pages, or another section of the chapter.
- On a slow connection, turning to a section that is still on its way happens as soon as it arrives. One that cannot be loaded no longer stops the rest of its chapter from coming in.
- With two facing pages, turning past the end of a chapter leads to the next one again after you chose another section of the same chapter in the contents.
- Chapters open without a full reload, and two facing pages show the whole chapter, on hosts that leave `.html` out of addresses, such as Cloudflare Pages.

---

## [0.47.0] - 2027-01-01

### Added

- `mdpress serve` opens a folder of books as a library. Its shelf shows the cover, title and your progress in every book, finds one as you type, and takes you back to the chapter you were reading. A book is built when you open it and then follows your edits; nothing is written into its folder. mdPress tells a library from a book by itself, and `--as book` or `--as library` decides when it should not.
- `mdpress build` builds every book of such a folder in its own folder, and lists the ones that failed at the end.
- In the Mac app, a folder of books opens as a shelf of covers with your place in each book, search and a list view. **⇧⌘B** returns to the shelf. **View → Show as Folder** and **Show as Shelf** switch, and the app remembers the choice. A folder with a few books among other projects offers to open as a shelf.
- The welcome screen of the Mac app shows recent books as covers.

### Changed

- A folder whose subfolders are books is no longer merged into one book by `serve` and `build`. Add `--as book` for that.
- With two facing pages, a section chosen in the contents opens several times faster, on a site, in `mdpress serve` and in the Mac app. In a long chapter it could take most of a second, because all of the chapter was laid out before any of it showed. Now the section appears at once with its title at the top of the left page, and the rest of the chapter comes in around it without moving the pages you are reading.

### Fixed

- The Mac app keeps your place in the last 500 books. It used to forget a book once you had opened ten others.
- The fold between two facing pages, the page numbers and the line numbers move together with the pages when the sidebar opens or closes. They used to follow a moment later.

---

## [0.46.2] - 2027-01-01

### Fixed

- With two facing pages in `mdpress serve --edit`, closing the Markdown source of a section leads back to the pages you opened it from. It could lead on to the next section, also when nothing was changed.
- Two facing pages stay with the paragraph you are reading when it becomes much shorter in a rebuilt book. They could go on to the text after it.

---

## [0.46.1] - 2027-01-01

### Changed

- Two facing pages turn with a swipe sideways, and no longer when you scroll up or down. A hand that brushed the trackpad or the mouse could turn the page you were reading. The arrow keys, Space, Page Up / Page Down and the outer margins turn the pages as before.
- With two facing pages, a Mermaid diagram stays where it is while you edit it, in `mdpress serve --edit` and the Mac app. Its code opens over the facing page and the drawing follows your changes. The code used to open above the drawing, which often sent the drawing to the next page, out of view. What is wrong with code that cannot be drawn now shows below the code, beside the last drawing that worked.

### Fixed

- Two facing pages stay where they are when the book changes while you read it in `mdpress serve` or the Mac app. Text added or removed further up used to divide the chapter anew under your eyes, and could take you to the pages before. The new text still appears at once; the pages before yours are divided anew when you turn back to them.
- In `mdpress serve --edit`, two facing pages no longer leave most of a page empty before the next section after a diagram that the text went past. The pages are now divided as on the built site.

---

## [0.46.0] - 2026-12-31

### Added

- Focus reading on a site and in `mdpress serve`: press `f` or choose **More → Focus reading**, and the sidebar, the page outline and the toolbar step aside for the text, in full screen where the browser allows it. The words you are reading stay in place, and two facing pages gain the height of the header. The toolbar returns for a pointer at the top, a tap on the text or the Tab key; Escape leaves.
- Focus reading in the Mac app: **View → Focus Reading** (⌥⌘F) puts away the tabs, the path bar, the status bar and the sidebar and goes full screen, for books, Markdown, PDF and EPUB. The toolbar comes with the menu bar at the top of the screen, and Esc brings everything back.

### Fixed

- In the Mac app, Backspace at the start of a paragraph joins it to the end of the one before, and Delete at its end brings up the one after. Until now only `mdpress serve --edit` did this. Undo parts them again.
- One Backspace takes back a paragraph break made with Return, in the Mac app and in `mdpress serve --edit`. It used to leave a line break behind.
- Backspace right after a click before a paragraph's first word joins the paragraph even when the word is bold, code or a link. It used to delete one of the marks.
- On Windows, a preview rebuild no longer fails with “Access is denied” when the browser is still loading a page of the previous build. It waits briefly for the file to be closed.

---

## [0.45.2] - 2026-12-29

### Fixed

- On Windows, a site build that fails while its files are being published puts the previous files back. Since 0.45.0 it left them in a temporary folder beside the site, and the site could mix old and new pages.

---

## [0.45.1] - 2026-12-29

### Fixed

- Compare title styles at the same numbering depth. A book with “Chapter 1” and “1.1” no longer reports its sections as inconsistent. Mixed numbering at the same level is still checked.
- Chapter sequence checks recognize punctuation after Chinese ordinals, including the full-width colon in “第一章：起步”.

---

## [0.45.0] - 2026-12-29

### Added

- Use `build --language=.` for the edition beside LANGS.md or `--language=en` for a listed folder. Inspect names, directories, chapter counts and paths under `config show` → `resolved.languages`. Desktop export can select the root edition.
- Local editing previews accept `--no-plugins` for both the preview and HTML download.

### Fixed

- Explicit chapter lists no longer expand into every language. Changing language navigation invalidates a reviewed export.
- Multilingual sites are built together before replacing the published tree. Rebuilding a shared site checks for leftover downloads and original files. For a site produced with an older version, check the published files and rebuild into an empty directory before replacing it.
- Reading follows the section across language changes. Local links in standalone HTML restore keyboard reading and the previous passage. Chinese search distinguishes approximate results from exact text.
- Mac PDF citations follow rapid selection changes. Local search checks source content before showing indexed excerpts and avoids duplicate copies of linked downloads.
- Website and EPUB image filenames follow the actual image type even when the original extension is wrong.

---

## [0.44.2] - 2026-12-29

### Fixed

- Website exports now match source citations to the actual files on disk, including differences in spelling, Unicode and directory index links. A page cannot be both an excluded source and a navigation target. Rebuild affected sites in a clean directory and check the files before sharing.
- Both PDF engines keep the text of local download links without a link back to the author's computer. PDF-only export no longer requires the originals. HTML, EPUB and website exports still check downloads.
- Export review lists missing chapter files even when the entire outline is stale. An explicit `--summary` replaces the default outline before validation.
- Mac export review hides stale results while refreshing and shows when a selection cannot be exported. The cross-platform preview fits small windows and explains how to resolve conflicting links.
- Keyboard reading in standalone HTML resumes at the visible passage after search, dismissal, Back and Forward.

---

## [0.44.1] - 2026-12-29

### Fixed

- On Mac, typing while another app saves the same chapter could leave the editor waiting for another keystroke before showing the conflict. mdPress now retries the interrupted read and keeps both versions available for review.

---

## [0.44.0] - 2026-12-29

### Added

- Review the byline, chapters, exclusions, linked downloads and changes since the last export on Mac. Choose files in reading order for a plain folder. Export anonymously or with a custom byline without changing the manuscript.
- Use `mdpress build --plan --json` to inspect the resolved inputs. Repeat `--chapter` for a selection, use `--attachments references` for citations without the downloads, and check for changes before writing with `--strict --expect-digest`.
- Download the checked single HTML file directly from the local editing preview. The cross-platform preview can reopen the last passage and review an export before saving.
- On Mac, look up translated passages in a PDF, insert a quotation with a page reference and jump back to the original. Add a chapter after the current one and undo a batch edit after reopening the project.

### Fixed

- Exact chapter titles lead search results in single HTML files and websites. Search includes the end of long chapters. Back returns to the passage before a search and the closed table of contents skips hidden links during keyboard navigation.
- The Mac sample first exports as a whole book. Switching to source and back from a book restores its chapter and reading position.
- Initialization checks the entire sample before writing. Exports also protect originals referenced by omitted chapters or private notes.
- Automatically assembled books skip generated answer notes. Local citations omit the original download by default. Knowledge cards point back to their source, and a project's own exports no longer duplicate its source text in local search.

---

## [0.43.0] - 2026-12-29

### Added

- The Mac app translates PDFs in place. Press ⌃⌘T or click the speech bubble in the toolbar, and each paragraph, heading and list item gives way to its translation where it stands; press again for the original. The pages on screen come first, then the next one. Bold, italic, code type and colours are kept, and tables are translated cell by cell, with their alignment, shading and rules. Formulas, code and figures stay as they are, and the PDF file never changes. Scanned pages without a text layer are not translated.
- Line numbers beside the text of a book, for proofreading: **More → Line numbers** on a site and in `mdpress serve`, **View → Line Numbers in Text** in the Mac app. They count the lines as you see them, from 1 in each section, and are off by default. Copied text and print leave them out. The Mac app's command for the Markdown source is now called **Show Line Numbers in Source**.

### Fixed

- Deleting the marker of a list item while editing on the page takes its bullet or number away at once, in a browser and in the Mac app. It used to stay until the page was built again, often until you left the item.
- With two facing pages, words selected in the first paragraph of the right page are highlighted where they stand, and the caret shows there. In Chrome both were drawn at the foot of the left page. In Safari, selecting words on the right page no longer blanks that page.
- The browser preview follows a file changed in another program when you have left the caret in the passage that changed. The whole page used to stay as it was until you clicked elsewhere. A passage with unsaved text still waits for you, and the Markdown source view takes in the new text when it has no changes of its own.

---

## [0.42.1] - 2026-12-28

### Fixed

- On macOS 26, closing the window of a book, an HTML page or an EPUB no longer makes the Mac app quit unexpectedly. The fault came with translation in 0.42.0.

---

## [0.42.0] - 2026-12-28

### Added

- The Mac app translates a book as you read it. In a Markdown book, an HTML page or an EPUB, press ⌃⌘T or click the speech bubble in the toolbar to read the translation below each paragraph or in its place, in any of 20 languages. The passages on screen come first, the place you are reading keeps still, and the next chapter is ready before you reach it. With an AI model set up in Settings, the model translates; without one, macOS does it on your Mac (macOS 15 or later). Translations are kept on your Mac, and the book's files never change.

### Fixed

- With two facing pages, clicking a diagram that the text had flowed past no longer turns back a page when that text fills the page before it.

---

## [0.41.5] - 2026-12-28

### Fixed

- With two facing pages, clicking a Mermaid diagram to edit it keeps the two pages, in a browser and in the Mac app. A tall diagram used to switch the chapter to one column until you finished. The code now opens on the pages you are reading, with the drawing below it or on the next page, and closing it brings back the pages as they were.
- Clicking a diagram in a browser preview puts the caret in the first line of its code. It used to stand before the opening fence, where typing broke the diagram.

---

## [0.41.4] - 2026-12-27

### Changed

- A single HTML file uses the same text sizes as the site. Lines stay shorter on wide screens, and headings and code scale with the text. The toolbar now holds the back-to-top button so it never covers a line. Copy buttons are visible on touch screens.
- On Mac, reading preferences apply to mdPress HTML files and reflowable EPUB chapters. Fixed-layout pages keep their original layout.

### Fixed

- In two-page and scrolling views, changing the text size, resizing the window or rotating a phone keeps the current search match in view. Turning the page or scrolling away lets you continue reading from your new position.
- Search keeps matches clear of scrollbars and the edges of nested reading panes, including in EPUB chapters on Mac.
- Small window changes keep the gutter and page numbers aligned even when the same number of lines fit. Scrolling away just after following a link no longer pulls you back.
- Opening a table for editing in a preview or the Mac app no longer briefly shifts the columns sideways.
- Follow a footnote, change the text size and use Back to return to the same occurrence of the word you found. Footnote links in scrolling view now land below the page header.
- Chinese line breaks and changes to notes or highlights preserve the words you found. Search also reveals matches inside folded sections, wide tables and long lines of code.
- With Reduce Motion on, a single HTML file applies new text sizes immediately. The contents open and close without animation, and wide tables and code stay where you scroll them.
- On a phone, the chapter arrow no longer covers the search notice. Long words and titles wrap in single-file search results so the matched text stays visible.
- In a single HTML file, each occurrence gets a result, even when two excerpts start the same way. Choosing a result takes you to those words, even far below the section heading. Scrolling away while the cover loads or the window changes size no longer pulls you back.
- The Mac reader restores your place when you reopen a single HTML file. It keeps the latest match in view when you resize a reading pane or adjust EPUB text. A search started while a chapter opens waits for that chapter. Canceling a search also cancels a pending highlight.

---

## [0.41.3] - 2026-12-27

### Fixed

- If another editor deletes a passage, typing or undoing in the preview can no longer change a different passage with the same words. When the original is uncertain, the preview keeps the draft for you to copy.
- A chapter title you were typing stays available to copy if someone else renames the chapter before you save.
- A site build stops before overwriting or moving an original attachment linked from the book, even when a file in `static/` has the same name.
- Refreshing a multilingual preview keeps the separate HTML and EPUB downloads in each language directory.
- Importing a PDF on Mac keeps a batch number such as `ALPHA-BETA-205` intact when a line ends at the hyphen.
- Search takes you to the matching words and highlights them even if you added a note to part of the phrase or the author emphasized a word. A change of formatting no longer inserts a space into an exact Chinese phrase.
- A click in the margins, below the text or in the header ends an edit in the preview, as a click between passages does. The edit stayed open there, so a new callout kept its Markdown and the pages their old layout until something else ended it, and then all of it changed at once.
- The preview refreshes in a pause of an edit instead of waiting for its end. A paragraph that becomes a callout, a quote or a list looks like one after about a second, and text changed in another program shows up around the open passage. The caret stays where it is.
- An input method such as Pinyin no longer misses the first key after a passage opens, a selection is typed over or the page refreshes. The focus left the text for a moment there, so the first letter could be typed as it is.
- `>`, `-`, `1.` or `#` typed at the start of a paragraph in the page stays in sight until the page shows a quote, a list or a heading. It was hidden at once, as if the key had not been taken.
- Text selected in the page stays selected when the preview refreshes, and what is typed next replaces it. The selection was dropped, and the keys went nowhere.
- Return right after `> [!NOTE]` in the page starts the text of the callout on the next line, also in a callout written below another paragraph. It left an empty paragraph in the callout, or ended it.

---

## [0.41.2] - 2026-12-26

### Changed

- `mdpress serve` shows a saved chapter about twice as soon: it waits 0.15 instead of 0.5 seconds while a single file changes, and it makes only the pages that change, in a book in several languages too. A book of 1,024 chapters takes 0.4 instead of 0.9 seconds and much less memory.
- The pictures and other files in `static/` are copied, and those of the previous site checked, several at a time. A site with 3,000 of them is built in about half the time.

### Fixed

- Chinese text no longer moves as a page opens. It is shown once its line breaks are chosen, or after 0.15 seconds.
- Without scripts, a phone reaches the other languages and the contents of the book, which now follow the page. The buttons for them did nothing. Wide tables and code scroll by themselves instead of widening the page.
- A plugin that is stopped after 30 seconds takes the programs it started with it. They went on running.
- The 404 page of a site with many files in `static/` is about a sixth of the size, and a book without parts no longer gets a copy of its menu that no page uses.
- Text that another program changed fades in without a flash on a busy computer. It could show in full for one frame first.
- On a touch screen, the button after a link stays on the line of its link. In a line the link filled to the end it stood at the start of the next one.

---

## [0.41.1] - 2026-12-26

### Fixed

- Two pages that became one column in a narrow window come back at the words you were reading, also after the text size changed in between. They could open a page or two earlier.
- In the Mac app, a word typed over a selection with an input method such as Pinyin is composed from its first letter on a busy Mac too. The letters could go into the text as they were.
- Two pages stay where you turned to when you go to another window and come back. They went back to the paragraph you had clicked last.
- A result of a search is shown at the words found in one step, about ten times as soon as before.
- On a touch screen, the buttons after links no longer push the text down as a page opens: their room is kept from the start. So is that of the language above a code block, on every screen. A button after a link at the end of a paragraph no longer takes a line to itself.
- EPUB: the title and description of a diagram are found by screen readers, on the web too, and an index such as the max of `\sigma_{\max}` is valid. EPUBCheck reported both as errors.

---

## [0.41.0] - 2026-12-26

### Changed

- Books previewed on this computer share how you like to read, whichever port each one is on: the theme, line spacing and the width of the sidebar now, as well as the text size and two pages. A book that is already open takes over a change when you come back to its tab or window, and stays at the words you were reading; while you are editing, it waits until you are done. `mdpress serve` renews the settings whenever a page is opened, so that they do not expire.
- The text of a site is larger: 18px, and 17px on a phone, where it was 16px. With the `minimal` theme it goes from 14.5px to 17px, and with `elegant` from 17.5px to 19px. A line holds as many characters as before on a wide screen, and two pages still fit in the same windows. `style.font_size` and a text size you have chosen still apply.
- "Built with mdPress" is on the last page of a book only, not after every chapter. A site's footer now stands at the foot of the page: level with the page numbers in two pages, and at the foot of the window where a page is shorter than it. Your own `book.copyright` and `output.footer_html` are still on every page.

### Fixed

- **Building a site into the folder of the manuscript no longer deletes chapters.** After `mdpress build -f site,html -o <book folder>`, the next site build or preview replaced whole folders, and the chapters and pictures in them were gone. A site is now refused where it would overlap the book, before anything is written. The default folder `_book` was never affected. If you see "refusing to write a site" or "refusing to replace", choose another `--output`, such as `_book`.
- Two pages stand still once they are turned to. A picture without a size of its own, such as `<img width="75%">`, was only fetched when its page came into view, and the whole chapter was then divided into pages again. Its place is now kept from the start, and the pictures of the next pages are fetched ahead. In two pages a picture also has the width you gave it, as it has when the page scrolls. Pages that scroll no longer jump at such pictures either.
- The margin beside two pages no longer gets a blue frame when you click it and then press a key. With the Tab key, a small ring around the arrow shows where you are. The same goes for every link and button: only the Tab key brings up the ring. After a search from the keyboard, two pages no longer show a frame around the whole section.
- On a phone, a page no longer slides sideways because of a long chapter title, a large `<img>` or a long formula in the text.
- Escape no longer hides the contents beside the text. It also clears the marks of a search, and the whole page moved.
- After a click in the text, the arrow keys scroll and turn pages again. They went from paragraph to paragraph, with a frame around each.
- The text stays in its column when you go from a chapter with an outline to one without. The titles in the contents are shown in full, where some were cut short until their chapter was opened.
- A chapter whose first screens end at a table opens in place; the whole page was loaded again. The site's icon no longer gets lost on the way to a chapter in another folder.
- The menu stays open while you change the text size. Recent pages are listed without a `#` before their titles. "Jumped to" shows the words you searched for beside a short chapter title too.
- An image written as `<img>` on a line of its own is centered like the others, not left of the text. A WebP picture with the name of a PNG keeps its place while it loads.
- Return pressed right after typing a search opens the first result as soon as it is found. It was lost while the results were still on their way.
- A result of a search, or a section far down a long chapter, is shown at once; the text rushed past for two seconds before it. Places close by are still glided to.
- Chinese words in a code block no longer turn into red blocks when its language does not know them.
- The single HTML file: the contents mark the chapter you went to, not the one before it. No frame appears around the text when you click it and press a key. A chapter far off is shown at once, with its title at the top. On a phone the book's title stays on one line.
- `mdpress serve --edit`: a click between two lines of a paragraph opens it, where only a click on a character did. On a phone, a chapter title is no longer followed by an empty line.
- Where scroll bars always show, as with a mouse, the text below a table no longer moves down a little when you click a cell to edit it.
- Drafts are kept. In the Mac app, with automatic saving off, a draft survives closing the book and restoring an earlier version, and text changed in another app or tab shows up when you switch between the page and its source. In the browser, closing a tab before an edit is saved now asks first. The cross-platform desktop app keeps a copy while you type without a pause, and after you undo.
- Notes no longer cross over or overwrite each other. Two books previewed at the same address with the same title keep their own notes and recent pages. When a note was changed in another tab, the newer text is shown before you edit it. Highlighting a passage that already has a note adds no second entry.
- `mdpress migrate` changes only the folder that the GitBook project names, and never overwrites an earlier backup: the next one is `<name>.md.bak.1`, and so on.
- Imports keep the whole text. An EPUB chapter whose file name contains "cover" is no longer skipped. From HTML, all sections, table rows and cells that span rows are kept, and lists that count down stay that way. In a PDF, a hyphen at the end of a line stays.
- Images and chapters with `&` in their names, `<IMG SRC=…>` in any spelling, and the chapters below an empty parent are published. `mdpress validate` judges images as the build does. A generated glossary no longer takes the file name of the book, and the front page of a book in several languages can be read by the web server and links to PDFs made with Typst.
- Renaming or moving a chapter also updates `[[…]]` links, with their headings and labels. A slash in the new title is refused instead of moving the file. Chapters ending in `.markdown` can be edited in the preview.
- The knowledge base finds words that fall where a long note is divided, and no longer takes a comment in a code block for a heading.
- A search in quotation marks goes to the passage and marks it. In two pages, a match at the end of a line and a passage opened from **My notes** come into view. **My notes** also opens beside a chapter without headings. Long formulas are measured again when the text size changes.
- The single HTML file: on a phone, the first tap on ☰ opens the contents, and the last chapter is marked when it is too short to reach the top.

---

## [0.40.0] - 2026-12-25

### Added

- Click a picture in a chapter to see it on its own, as large as the window allows; click it again to bring that spot closer. This works on sites, in `mdpress serve` and in the Mac app, also while editing. Only the single-file HTML could enlarge pictures before.
- A callout can have a title of its own, as in Obsidian: `> [!TIP] My view`. With nothing below that line it is the text, as before. The marker may be written in lower case too.
- Live Preview in the Mac app draws callouts as the page does, with their icon, title and color. It used to show them as plain quotes. Click in one to edit it: the marks open beside the text, which stays where it is.

### Changed

- Highlights and notes on a site open where they are, and the side panel opens only for **My notes**. A click on a highlight brings up the small icons beside it, to copy, remove it or add a note. A note shows in a bubble at its passage, and is written and edited there too. Neither moves the text, and the line "Notes · 1" below the paragraph has become a small dot at the end of the passage. Removing a highlight or a note can be undone.
- The icon in the browser tab now stands for the book: a small square cut from its cover, around the most colorful part. The cover is the one in `book.cover.image`, a file called `cover` in the book's folder, or the picture that its README labels as the cover. A book without one gets a cute emoji, always the same for its title. Every book used to show the same 📚. The single-file HTML has the icon too, and `book.favicon` still comes first.
- Callouts are titled in the book's language: a Chinese book shows 说明, 提示, 重要, 警告 and 当心 instead of Note, Tip, Important, Warning and Caution. Japanese, Korean and French books have their own words as well.
- Callouts are quieter. Icons drawn in the color of the title take the place of emoji, which looked different on every system, and a thin tint takes the place of the bright boxes. Titles can be read in the soft green scheme too, and follow the system's increased contrast.
- In the single-file HTML, a quote that opens with a bold label such as **Note** or **注意** looks like any other callout. It used to show two emoji over one another. A label in the middle of a sentence no longer makes a callout.

### Fixed

- The first paragraph of a callout can be edited in the page like any other text, in the Mac app and with `mdpress serve --edit`. A click on it did nothing before, and most callouts have just one paragraph.
- Return in a callout or a quote starts a new paragraph inside it, and Backspace at its start joins the two again. In a callout the new paragraph used to fall outside the box.

---

## [0.39.0] - 2026-12-25

### Added

- Readers of a site can change the size of the text alone, with ⌘+, ⌘− and ⌘0 (Ctrl on Windows and Linux) or under **More** (⋯) → **Text size**, from 90% to 140%. The lines break anew in the same column, pictures and controls keep their size, two pages stay two pages, and you stay at the words you were reading. The page says the size for a moment. The choice is remembered, and shared by every book previewed on this computer. ⌘0 also resets the browser's own zoom.

### Changed

- In the Mac app, ⌘+ and ⌘− enlarge the text of a book instead of the whole page. The column and the pictures stay as they are, and so do two pages.
- Exported notes read like notes. Highlights and notes stand under their chapter and section in reading order, each heading of a site's export links to its place, and the file carries the book's title. A note keeps the Markdown it was written in, and the book's text is no longer full of backslashes. Sites and the Mac app write the same layout; the Mac app used to list the newest first.

### Fixed

- An image written from the book's root folder is found from a chapter in any subfolder, in every format, when nothing by that name is beside the chapter. Docsify books write their images this way; each one was reported as missing and shown broken, although `mdpress validate` accepted it.
- The choice of two facing pages holds for every book previewed on this computer. A second `mdpress serve` moves to the next free port, where the browser had forgotten the choice.
- With two facing pages, a code block that starts or ends near the foot of a page stays still when you click it to edit. It used to break over the page at another line than when read.

---

## [0.38.1] - 2026-12-24

### Fixed

- The one-line install command works on a Mac again. In a terminal set to UTF-8, as they are by default, it stopped with `unbound variable` before it downloaded anything, since v0.36.3.

---

## [0.38.0] - 2026-12-24

### Added

- When the system asks for more contrast, sites and the Mac app's live editor draw text, icons and rules in stronger colors, in all three color schemes. They take the place of the colors of the book's theme.
- Readers of a site can choose compact, standard or relaxed line spacing under **More** (⋯). Standard is the book's own spacing; the choice is remembered, and the page stays at the words being read.

### Changed

- The **More** (⋯) menu of a site has two groups: how the page looks (theme, line spacing, two pages), then what to do with it (print, assistant settings). On phones the theme is there too, instead of in the sidebar.
- The Mac app's **View** menu is shorter and in groups. Moving between pages, chapters and tabs, and adding a bookmark, are in a new **Go** menu; line numbers, Vim mode and line width under **View → Editor**; **Suggest Links** and **Check Book** under **File → Organize**; and **Show Reading Notes** moved from Edit to View, beside the bookmarks. Shortcuts are the same.
- The Mac app's settings have an **Editing** page for autosave, line width, line numbers, Vim mode and version history. The default export format is under **General**. **Page Zoom** is no longer in the settings: use ⌘+, ⌘− and ⌘0.
- Chinese, Japanese and Korean text has 44 characters to a line instead of 48, on sites and in the Mac app, so the start of the next line is easier to find. In the Mac app, Latin text narrows in proportion, and a length you chose under **Settings → Reading → Line Length** stays. On a site, set `--prose-measure` in custom CSS for longer lines.
- On phones and tablets the buttons in the header, the bookmark and the menu items answer a finger within about 44 by 44 points, as Apple advises. The icons are as large as before.
- On sites and in the Mac app, tables have rules between their rows only: no lines between columns, no frame, and no tint on every other row. Code in a table has no background, and in running text a lighter one.
- With two facing pages, a line stays free after a list. The text after it used to follow without any space.
- In the sidebar the page being read is the boldest entry, not the chapter titles.
- When another program saves a file you are reading, in `mdpress serve` or on a book's pages in the Mac app, the new text fades in over the old, and what it pushes away glides to its new place, all in a quarter of a second. It used to change all at once. The rest of the page stays still, your own edits on the page do not fade, and with reduced motion the new text shows at once.
- When another program or tab saves the Markdown file open in the Mac app's live editor, only the lines that differ change, in the same way. The line you are writing stays where it is on screen. The editor used to load again, which lost the selection, folded sections and the undo history. Undo still takes back only what you typed.
- With two facing pages, a figure or table stays on one page with its caption. One that does not fit on the rest of a page no longer leaves up to half of it empty: the text after it fills the page, as in a printed book, and the figure stands on the facing page or the next one, larger than before because it is not squeezed in. A table is divided only when one page has no room for it all, or when most of a page would stay empty. In a PDF, too, the paragraph before a figure with a caption is kept with it.
- The two pages change at once. They used to slide, which stuttered in long chapters.
- A mention of a figure or table (“see Table 3-2”) in the paragraph right before or after it is no longer a link. Mentions further away still are.
- Pages are easier on the eyes. Captions stand close to their figure and away from the next paragraph, also with two facing pages, where headings no longer sit right on the text below; the lines of facing pages stay level. Lines with a note or inline code are no taller than the others. English text has about 78 letters to a line instead of 90.
- On a phone, Chinese text is no longer justified, which spread the few characters of a line unevenly.
- With two facing pages, a table is divided between rows, its caption stays with the last row, and a line of code that goes on below is set in. A large table no longer leaves most of a page empty before it.

### Fixed

- The **More** (⋯) menu of a site offered **Two pages** on phones and in narrow windows, where they have no room and choosing it did nothing.
- Clicking the bookmark at the top of a chapter did nothing: the title lay over it.
- On a touch screen, a line with links could run out of the text by the width of their preview buttons, and the page then moved sideways.
- A short command in Chinese text, such as `go list -m all`, goes to the next line whole instead of being cut in two, unless the line before it would be spread far.
- With two facing pages, the text below a picture stood half a line lower than the text on the other page.
- With two facing pages, a table that went on over the page drew an empty box down to the foot of the page.
- Clicking a paragraph on a site and then pressing a key, to copy for example, no longer draws a colored frame around it. The frame still shows where you are when you move between paragraphs with Tab or the arrow keys.
- In Safari and the Mac app, tables with Chinese sentences ran out of the page, and the last column was cut off. Their cells now break between words.
- In Safari and the Mac app, two marks of punctuation side by side, such as `）：`, no longer leave a wide gap.
- Reading on into a long chapter with two facing pages could freeze the page for ten seconds or more, and some chapters were divided into pages again and again, which made turning stutter.
- A line of Chinese that cannot be filled is no longer both spread out and short, and a long path in it may break after a slash. A paragraph of English with a word of Chinese in it is no longer justified.
- Chinese titles in the sidebar break between words.
- One swipe on a trackpad no longer turns the two facing pages twice.
- With two facing pages, a picture drawn smaller to fit could have the pages divided again and again, which slowed down reading.

### Security

- The Docker images are built with Go 1.27.5, which fixes five vulnerabilities in the standard library's HTTP and JSON code. The other downloads are built with Go 1.26.12, which `govulncheck` finds free of them.

---

## [0.37.1] - 2026-12-23

### Changed

- With two facing pages, a chapter reads on from its introduction through all of its sections, as in a printed book. Each section used to start on a page of its own and could leave more than a page empty before it; now only a new chapter does. Page numbers count the whole chapter, and the address, the contents and the name in the header follow the section you are reading. Editing, notes and bookmarks work in every section on the page.

### Fixed

- **Auto-organize** in the Mac app names more topics and compares more concepts across sources. Longer answers were cut off, thrown away and asked for again each time the app opened.
- Opening notes or the reading assistant on a site with two facing pages no longer covers most of the right page. The pages are laid out again in the room that is left, in one column where two do not fit, and come back when the panel closes.

---

## [0.37.0] - 2026-12-23

### Added

- The first time a window has room for two facing pages, a small hint says so: in the header of a site, and in the status bar of the Mac app. Click it to switch. Left alone it goes away after a few seconds and never returns, and it neither covers nor moves the text.

### Changed

- Project Knowledge in the Mac app opens beside the document and no longer in a tab that hides the project. In a narrow window it takes the place of the document, with **Back to Document** at the top. One search field finds concepts, sources and passages.
- You can see a knowledge base being updated. A line shows what is being read or organized and how much is left, and new topics and summaries appear as each file is finished, without moving those already listed.
- A text that exists in several languages counts as one source in a Mac knowledge base. Lists, search and answers show one version, in the language of the app when there is one, with a link to the others. Only one version is sent to the AI to be organized.
- Organizing a knowledge base with AI in the Mac app is several times as fast. Up to six files are organized at once instead of one, fewer when the provider limits requests, and one at a time for a model on this Mac. If the provider can't be used, such as after a key stops working, organizing stops and says why, and does not run through every file.
- Indexing a folder on a Mac takes well under half the time: 1,500 notes and 30 PDFs went from 9 seconds or more to 4. Scanned pages are read three at a time, and each batch is searchable and kept at once.
- Setting up a knowledge base suggests **Auto-organize** when an AI provider is connected. Without one it still suggests **Passage search**, which sends nothing.
- Turning to another chapter in the Mac app takes about half as long. In a book with long chapters full of formulas the new text now shows within about 20 ms, and the slowest chapter within about 40 ms where it took over 100 ms. Sites prepare a chapter in the same way when you point at its link.

- Click the text of two facing pages to edit it right there, in a browser and in the Mac app. The chapter no longer goes back to one column. Nothing moves when a passage opens, text that grows runs on over the page, and the pages turn with the caret. Only the source of a whole chapter, and a code block much longer than a page, still take one column.

- With two facing pages, a chapter that fits on one page stands in the middle of the window, without an empty page beside it. A quiet link to the next page follows the end of each chapter where there is room, the footer no longer takes a page to itself, and the fold between the pages is slimmer and lighter.
- **Warm paper** is now **Soft green**: dark text on a pale green page, a little dimmer than the cream one, which looked pink on some screens. It changes on sites, in single-file HTML and in the Mac app, and whoever had chosen warm paper gets it without doing anything. In Chinese it is still called 护眼. Custom CSS still finds it under `html[data-theme="warm"]`.
- Selecting text no longer puts a box of words over the page. On a site a few faint icons come up in the margin beside the selection once you let go: copy, highlight, add a note, and ask when the reading assistant is on. They turn clear when the pointer comes near, never cover the text where there is a margin, and also let you copy from lists and tables. The bar in the Mac app has become a row of small faint icons too, starting with copy. In Chinese, notes are now called 笔记 everywhere instead of 旁注.

### Fixed

- Long or dense files in a knowledge base are organized. The model's answer was cut off at a limit that was too low, the whole card was thrown away, and the same file was tried again each time the folder was opened. The limit is higher now, and a part that is still too much is done in two halves.
- Quitting while a long scan is being read no longer loses the pages already read.
- The daily token limit of a knowledge base counts everything that was spent. Work done side by side could overwrite the count.
- A knowledge base switched back to **Passage search** sends nothing to the AI provider. Summaries organized earlier could still be sent to it to compare concepts.
- Code in a dark code theme, such as `monokai`, `dracula` or `nord`, is readable in every color mode. Sites put its light colors on the light page, and in single-file HTML, PDF and EPUB plain words came out dark on dark. Code blocks now keep the theme's own background everywhere, also while you edit them.
- In dark mode, a highlighted line of code no longer hides its text behind a bright gray bar.
- With two facing pages, text selected in an editable preview is marked where it stands. Once you let go, the blue moved one line down, though the right text was selected.
- Clicking right beside bold, italic, struck-through or code text in a passage shows its Markdown marks, such as `**`, in a browser and in the Mac app. Until now only the arrow keys brought them up. A click further inside the words still moves nothing, and a double click still selects the word you clicked. Table cells keep their marks folded when clicked, so that rows do not move.
- With two facing pages, a short paragraph that grows long while you write goes on over the page. It moved to the next page as a whole and left a hole.
- On Windows, `mdpress serve` moves on to the next port when Windows keeps the usual one for itself, as it can with Hyper-V, WSL or Docker, instead of stopping with an error.
- A longer Chinese caption under a table or figure is centered again on sites and in single-file HTML. It started at the left edge of the column, on wide screens well outside the text.

---

## [0.36.3] - 2026-12-23

### Added

- Install or update mdPress with one command: the app on a Mac, the command-line tool on Linux. It picks the file for your computer, checks it, and on a Mac opens the app without a warning.
- Download the Mac app as a disk image. One link always gives the latest version, for both kinds of Mac.
- Download the experimental mdPress Desktop for Windows and Linux with every release, without signing in to GitHub.

### Fixed

- Chinese and Japanese sentences wrapped over several lines of the source no longer show a space where the lines meet, such as 可 以, on a site, in single-file HTML, EPUB and PDF. A short line of its own, such as a bold term above its definition, stays apart from the next line, now in Typst PDF too.
- Opening a paragraph that is wrapped in the source no longer moves its characters. A link whose text is wrapped no longer shows its address when the paragraph is opened.

---

## [0.36.2] - 2026-12-23

### Changed

- The Mac app installed or updated with Homebrew opens without a warning that macOS cannot verify it. The app from the ZIP still needs **Open Anyway** once.
- The Mac app goes from one book to another without passing through an empty window. A book opened before shows its text in about 0.13 seconds instead of 0.5.
- A book reopened when the Mac app starts shows its text about 0.15 seconds sooner, because a page that is ready no longer fades in.
- Turning to a long chapter, on a site and in the Mac app, lays out its first screens before the rest. The slowest chapters of a large book appear up to nine times faster.
- Diagrams and code with characters such as ₜ and ₙ no longer hold up a page for up to 0.6 seconds on a Mac while the system searches every font for them. Diagrams are drawn again once after updating.

### Fixed

- On a phone, a wide formula on a line of its own no longer makes the whole page scroll sideways. The formula scrolls by itself, in single-file HTML too.
- A line of exactly 48 Chinese characters no longer wraps on Macs whose system font is slightly wider than usual, in a book, on a site and in the Markdown editor.
- In the Mac app, going back right after going forward no longer loses the way forward or stays on the same page.

---

## [0.36.1] - 2026-12-23

This release also contains 0.36.0, which was prepared but never published.

### Added

- Read a chapter as two facing pages on a wide screen. Choose **Two pages** in a site's **More** menu, or **View → Two Pages** in the Mac app. The arrow keys, Space, the wheel, a swipe and the outer margins turn both pages, and past the end of a chapter comes the next one. Headings stay with their text, a paragraph leaves no single line on another page, facing lines are level, and after resizing the window you stay at the words you were reading. Narrow windows and editing use one scrolling column.
- Read on warm paper: dark brown text on a cream page, with less light and less contrast than a white one. Choose **Warm paper** in a site's **More** menu, with the theme button of single-file HTML, or under **Settings → Reading → Appearance** in the Mac app, where it also applies to the Markdown editor.

### Changed

- On a wide screen, tables, code blocks, images and the links at the end of a chapter are as wide as the text, so both edges of the page are straight. A table or a code block that does not fit grows to both sides, and scrolls only when that is not enough.
- Sections in a site's sidebar are indented less, so more titles fit on one line. A title that still wraps no longer leaves a single character on its second line, and its arrow stays level with the first.

### Fixed

- On a phone, a table with previews in its cells no longer makes the whole page scroll sideways.
- On a wide screen, the caption of a diagram, table or image is centered under it again instead of sitting to the left.
- Chinese, Japanese and Korean captions are upright in sites, single-file HTML and PDF. Browsers have no italics for these scripts and only slanted them.
- In Chrome, a line of Chinese with two brackets side by side, such as 「打开」「新建」, no longer runs over and leaves a word or two spread across a line of their own.

---

## [0.36.0] - 2026-12-23

Not published on its own; included in 0.36.1.

---

## [0.35.1] - 2026-12-23

### Fixed

- In the Mac app on macOS 26, clicking a list item to edit it no longer moves its text down a line, and the lines of a code block no longer drift by a pixel or two.
- The first table opened for editing on a page no longer changes its width for a moment.

---

## [0.35.0] - 2026-12-23

### Added

- Choose how long a line is in the Mac app, under **Settings → Reading → Line Length**: 40, 44 or 48 Chinese characters, with Latin text in proportion. It applies to books and to the Markdown editor, and starts at 48.

### Changed

- Sites, the Mac app and the Markdown editor now share one look, with one set of colors, seven text sizes, three corner sizes and two animation speeds. Dark mode is a navy gray from the same family as light mode instead of a purple one, and no text on a site is smaller than 12 pixels. A book's own theme colors, its code highlighting and the colors of its callouts are unchanged.
- The current chapter in a site's sidebar is marked by its background and text color alone, without bold type or a bar. To make it bold, see the custom CSS guide.
- Opening a chapter group, hiding the sidebar and switching views in the Mac app are immediate, without an animation.
- In dark mode, `--color-text`, `--color-heading`, `--color-background`, `--color-code-bg`, `--color-code-text`, `--color-border` and `--color-accent` hold dark colors, so custom CSS that uses them for its light style also works in the dark.
- Lines in a book in the Mac app hold 48 Chinese characters, up from about 44, as on a site.
- The Mac app uses less memory with a book open. What it prepares for the Book Assistant and Section Relations is kept with the book's saved preview instead of in memory, so a book opened again has it ready at once, and a save goes over only the sections that changed.

---

## [0.34.0] - 2026-12-23

### Added

- Tables are edited where they stand, in the browser editor (`mdpress serve --edit`) and in a book in the Mac app. A click opens one cell and nothing moves. Tab and Return walk through the cells and add rows, and the arrow keys cross from cell to cell.
- Handles at a table's current row and column insert, move, align and delete, and can be dragged. Select several cells to copy, cut or clear them, and paste cells from a spreadsheet or a web page. Undo covers the whole table, and a table can still be edited as Markdown.
- Saving a table writes only the rows that changed and does not line up the rest of its Markdown again.

### Changed

- A site's script is about half the size, so the first page of a book has less to load. It is minified, and **Ask this book** arrives when a reader first opens it. Published books no longer carry the cloud connection settings, which only work in a local preview.
- Clicking a paragraph, list item, heading or caption in the Mac app's reader opens it for editing without moving its text. The editor has the page's own line breaks, spacing and code font, as the browser editor does.
- Text opened for editing, in the browser editor (`mdpress serve --edit`) and in a book in the Mac app, keeps the look of the page. Links to figures, tables and glossary terms, footnote numbers, formulas, keys such as `<kbd>`, checkboxes and heading numbers no longer turn into plain Markdown while you edit the words beside them.
- A code block keeps its highlighting and its language label while you edit it, and its fences stay hidden. Move the caret above the first line to change the language. In the Mac app, code opens in the page's own box, and the text below it no longer moves.
- Clicking the first or last letter of a bold word no longer shows its `**` marks. They show when you move the caret beside them with the arrow keys.
- In the browser editor (`mdpress serve --edit`), a click on a figure or table reference such as “Table 2-3”, or on a glossary term, now edits the words instead of following the link. Command-click, or Ctrl-click on Windows and Linux, follows the link. Published sites are unchanged.

### Fixed

- Double-clicking a Chinese word in text you are editing, in the browser editor and in the Mac app, selects that word. It used to select everything up to the nearest punctuation mark. Dragging on from a double click adds whole words.
- In Chrome, a line of Chinese text that starts with an opening bracket is no longer indented by half a character.
- In a Chinese paragraph, a Latin word at the start of a line keeps its gap from the Chinese character after it.
- Clicking a justified Chinese paragraph in the browser editor (`mdpress serve --edit`) no longer shifts its characters by a few pixels, most visibly in Safari.
- On a phone or tablet, the preview button beside a link stays while you edit the text around it, so the words after it no longer move.
- Clicking the letter just before a link in text you are editing no longer shows the link's address.

---

## [0.33.0] - 2026-12-22

### Changed

- Turning to another chapter in the Mac app replaces only the text instead of loading a new page, and the chapters before and after are read ahead. Long chapters appear in a third to a half of the time.
- After a save, the Mac app makes only the changed page again and takes the others from the preview before, which cuts the rebuild of a long book by 60 to 75 percent. A changed title, contents or setting still rebuilds every page.
- After a save, the page you are reading in the Mac app stays: only the paragraphs that changed are replaced, so diagrams and pictures no longer load again and nothing fades. The page still opens anew when the book's styles or an existing picture changed.
- Building the site of a long book again takes half the time or less: chapters are finished side by side, and Git is asked for the version and the author once instead of twice.
- Long Chinese chapters appear sooner when you turn to them, on the site too: the lines below the first screens are set right after the page is shown.
- On the site, headings from level four down are the size of the text and stand out by weight, with more space above than below. Headings of level three and four have the color of the text instead of a lighter gray, and levels five and six are no longer smaller than the text.
- The **On this page** list starts at its left edge with the highest heading of the page, so sections are no longer indented under nothing. Click **On this page** to go back to the start of the page.
- Opening a passage in the browser editor (`mdpress serve --edit`) leaves its text in place. The editor has the page's own line breaks, code boxes and caption styles, and marks such as `**`, `##` and backticks stay folded until the caret is beside them.

### Added

- The Markdown source in the browser editor (`mdpress serve --edit`) can show line numbers. The button is beside **Return to preview** while the source is open. They are off by default, and the browser remembers the choice.

### Fixed

- Reopening a book whose files had changed could build it twice in the Mac app, which doubled the wait for the new text.
- In a narrow reader window of the Mac app, the page outline above the chapter has its name again instead of a bare triangle.
- A Chinese paragraph that just fits the column no longer puts its last word on a second line.
- Opening a passage near the end of a short page in the browser editor no longer scrolls the page.
- On the site, clicking **My notes**, **Ask this book** or the reading assistant settings again closes the panel it opened. The button also stays highlighted while its panel is open.

### Security

- `mdpress import` copies images for a local HTML page only from the page's folder and its subfolders. It skips hidden paths and symbolic links.
- `mdpress serve` and the PDF export open files so that a symbolic link swapped in at the last moment cannot lead outside the book. They no longer wait on special files such as named pipes.
- The cookie of a shared book is marked `Secure`, except on a private network over HTTP, where it now ends with the browser session.
- The GitHub user in a book's details is read only from real `github.com` links, not from other addresses that contain that name.

---

## [0.32.0] - 2026-12-22

### Changed

- The Mac app shows a book you opened before at once, at the place you left, instead of building it first. It then checks the book's files in the background: pages that are still right stay as they are, and changed ones are updated in place. The last 20 books are kept in the cache for 30 days, up to 512 MB. `mdpress cache clear` and clearing the reading history delete them.
- Images of a project no longer take up space a second time in the Mac app's previews on APFS disks.
- Going back to a place in a chapter no longer waits for images that have a known size.

### Fixed

- The Mac app's window could stay blank for seconds when opening a folder while the disk was busy, because it waited for the system's file event service. A file changed during that wait is now noticed too.

---

## [0.31.0] - 2026-12-22

### Changed

- The Mac app comes in a ZIP for each kind of Mac, ending in `-arm64` (Apple chip) or `-x86_64` (Intel chip), half the size to download and on disk. Homebrew and **Check for Updates…** pick the right one. The universal ZIP is still published: earlier versions of the app update themselves with it, and move to the smaller one at the update after that.
- Typeset formulas are reused between builds in every format but Typst, not only in previews, and after an update of mdPress. Rebuilding a site full of formulas takes a fraction of the time.
- Images on the site carry their width and height, so the text no longer jumps while they load. Images you sized yourself stay as written, and so does every image when the custom CSS has a rule for `img`.

---

## [0.30.0] - 2026-12-22

### Added

- **File → Version History…** in the Mac app brings back earlier versions of a Markdown file. Versions are kept before another app (such as a coding agent) changes any Markdown file in the open folder, before edits in mdPress, and when a draft is discarded or overwrites a file. Compare a version with the current text and restore it; the text it replaces is kept too. Versions stay on this Mac, outside your folders, for 30 days and up to 200 MB. Turn this off in **Settings → General**.

### Changed

- Chinese text on the site, in single-file HTML and in mdPress Desktop ends its lines between words instead of splitting them (数/据), and keeps 第3章, 3个 and 数据的 together. Copying, searching, highlights and notes see the same text as before. Opening a paragraph to edit it keeps its line breaks.
- Chinese paragraphs and list items are justified on the site, in single-file HTML and in mdPress Desktop. The line breaks of a paragraph are chosen together, as TeX does, so that its lines share one width and the space between characters stays small and even. Set `text-align: start` in custom CSS to turn this off.
- A thin gap separates Chinese from Latin words and numbers written without a space, on the page only.
- Chinese, Japanese and Korean sites keep prose to 48 characters a line on wide screens, down from 60. Set `--prose-measure` in custom CSS to change it.
- Korean text breaks at spaces. List items, like paragraphs, no longer end in a line of a single short word.

### Fixed

- Searching a folder in the Mac app finds the new text of files that another app changed while they were not open.
- Headings that wrap are balanced in Safari and in the Mac app, which ignored it because of the link mark beside them.

---

## [0.29.0] - 2026-12-21

This release also contains 0.28.1, which was prepared but never published.

### Upgrading

- `mdpress upgrade` now needs a second source to confirm a download before installing it. With [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) installed, the release's signature is checked as before. Without cosign, the download must match the checksum that the Homebrew tap publishes for the same release, and a different checksum there stops the upgrade. The tap covers macOS and Linux only and can lag a few minutes behind a release, so on Windows, or right after a release, install cosign or pass the new `--allow-unverified` flag to install on the release's own checksums alone.
- A plugin declared in `book.yaml` that cannot be loaded (a wrong path, a missing execute bit, a path outside the project) now stops `mdpress build` and `mdpress serve` with an error naming it, instead of being skipped with a warning while the book was published without it. Fix or remove the entry, or build with `--no-plugins`.

### Added

- mdPress Desktop keeps unsaved text when the app or the computer stops unexpectedly, and offers to restore it on the start page. If the file changed or disappeared in the meantime, the restored text can still be saved under a new name.
- Paste screenshots or drag image files into a saved Markdown note in mdPress Desktop. Images are copied to an `images` folder beside the note, or linked in place if they are already in the open folder.
- In the native Mac Markdown editor, drag images from Finder or paste screenshots. Use the Markdown menu for formatting, press ⌘K to edit a link, and zoom independently of the reader. Live Preview offers a narrower writing column on wide screens.
- [mdPress Desktop preview](docs/manual/en/guide/cross-platform-desktop.md) for Windows, macOS and Linux. Edit local Markdown, search a research folder, import PDFs, EPUBs and web pages, and export HTML, websites, EPUBs and PDFs in one window. The native Mac app remains available.
- Search a folder of PDFs, notes, DOCX, EPUB, HTML, and RTF on Windows, macOS, or Linux with `mdpress kb index --open`. The local index also powers terminal search and optional quoted answers from a local Ollama model.
- Turn a PDF into editable Markdown chapters with `mdpress import report.pdf -o draft`. Import and folder search share the same PDF reader and support optional local OCR with Tesseract.
- A fenced code block with the language `math`, as GitHub and GitLab write display math, is typeset as a formula in the site, HTML, PDF, ePub and Typst PDF instead of being shown as LaTeX code.
- Images marked `{#fig-…}` and tables followed by a `{#tab-…}` line are numbered and captioned ("Figure 1: …"), and `{{ref:…}}` points to them, in every format including the Typst PDF.
- The ePub's generated cover is a PNG when Chrome or Chromium is available, so reading systems and library views that ignore SVG covers show it.

### Changed

- `mdpress kb search`, `ask`, `concept`, `path`, `sources` and `status` use the current folder when none is given, as `kb index` does.
- A command called with missing or extra arguments shows its own usage line and help command. Messages for a missing folder, an empty folder, a port out of range and an unreachable web address say what is wrong without repeating system errors.
- mdPress Desktop remembers its window size and position, counts words (and Chinese characters) instead of raw characters, explains file errors in the language of the window, and removes a recent entry whose file is gone. The find bar in the Markdown editor is easier to read in both desktop apps.
- When a search on a published site finds nothing, the panel suggests what to try next.
- The native Mac preview shows a Save button and word counts on new drafts. An editable copy of the sample opens at the chapter you clicked. Quick Open selects the best match for a new query, and knowledge search keeps results visible during indexing.
- When importing a local HTML file, the Mac app only copies images from its folder and subfolders. Remote images stay linked.
- Chapter files inside the ePub are named by position (`ch001.xhtml`, `ch002.xhtml`, …). Long or non-Latin chapter titles used to produce file names that unzip tools and Calibre could not create, and retitling a chapter lost readers' positions.
- The Typst PDF now numbers headings like the other formats, shows GitHub alerts (`> [!NOTE]`) as tinted boxes, and wraps long identifiers, hashes and URLs in code and tables instead of cutting them off.
- Formulas use KaTeX 0.19.1, the version the Mac app's live preview already uses, so a formula looks the same in the app and in the built book.
- `build --no-plugins` also ignores the book's own `plantuml.jar` and any PlantUML server on this machine.

### Security

- The reading assistant's saved sign-ins and API keys are encrypted with a key kept in the system keychain (macOS Keychain, Windows Credential Manager, or a Secret Service on Linux). Credentials saved by an earlier version are encrypted the first time they are read. Where no keychain is available, such as a headless server or a container, they stay in a file only your account can read, as before.
- The preview's Content-Security-Policy is narrower: scripts only from the preview itself and the pinned Mermaid fallback, inline scripts only by a per-page nonce, and remote images only on a page that shows one.
- Chromium no longer contacts Google's update service while it renders a PDF, or while the test suite runs.
- Release archives are reproducible, and the release only proceeds once the tagged commit's checks have passed.

### Fixed

- Stopping `mdpress serve` right after a save no longer replaces the open page with the browser's error page. The page stays and refreshes when the server is back.
- `mdpress init` sets the book's language from its chapters when the folder has no README. A Chinese book used to be set up as English, with English labels on the cover, contents and search. Japanese and Korean books are no longer taken for Chinese.
- Chinese input in the Mac editor keeps candidate keys out of Markdown commands. Undo after replacing several paragraphs with a Chinese phrase restores the original selection.
- Long Markdown documents reopen closer to the previous scroll position. Moving the caret and typing within a paragraph reuse the formatting of unchanged blocks.
- The native Mac app protects untitled drafts during Option-drop and rechecks edits made while quitting. Missing files no longer hide unsaved chapters, and switching tabs after Undo no longer restores discarded edits.
- Fixed a crash when counting words in Markdown with Windows line endings and YAML front matter. Narrow windows keep the active document tab visible.
- Changing import sources clears the previous result. The import sheet identifies invalid URL lines, and PDF preflight no longer reports success when the required browser is missing.
- PDFs embed the bundled print fonts as TrueType instead of Type 3, which print-on-demand services rejected and some viewers drew blurred. The PDFs are also smaller.
- A chapter nested under another in `SUMMARY.md` appears under its parent in the PDF bookmarks, as in the table of contents, and a parent chapter's own sections are numbered.
- A PDF of a book with a heading called "Mermaid" no longer waits 15 seconds per pass, and a diagram that Mermaid rejects at build time is shown as code instead of failing again in the reader's browser.
- In the PDF and the ePub, a link to a Markdown file that is not part of the book keeps its text without the link. The PDF used to print a local server address, and epubcheck rejected the ePub.
- A tag in the text that is not HTML, such as `<special>`, no longer makes the ePub fail epubcheck. It is removed with a warning and its content kept.
- `--` and other hyphens that start a word (`--force`, `-v`) stay on the same line as the word in the Typst PDF, so they do not read, or copy, as a hyphenated word.
- A diagram block tagged with capitals, such as `Mermaid` or `PlantUML`, is drawn in the Typst PDF even when it is the only one in the chapter.
- A book with no `book.yaml` or `SUMMARY.md` no longer fails to build because of a symbolic link to a Markdown file outside the project. The link is left out with a warning.
- Building a book from a remote repository now reuses parsed chapters from the cache on the next build.
- Site: build-time Mermaid diagrams are drawn dark in dark mode, the "On this page" outline leaves out footnote markers, and the 404 page's large "404" is readable in dark mode.
- Site accessibility: heading permalinks have a label, body links are underlined, wide code blocks and tables can be scrolled from the keyboard, task-list checkboxes are named, the sidebar and page outline are labeled as separate navigation areas, and the 404 page has a main region. axe-core reports no issues on the example book in light and dark mode, on desktop and phone widths.
- The error for a plugin that fails to load under `mdpress serve` no longer suggests `--no-plugins`, which only `build` has.

### Performance

- The preview server compresses pages, scripts and styles, so the editor's script is about a third of its former size over the network. In `--edit` mode the editor is cached by the browser instead of being downloaded again on every page.
- Large books parse faster: syntax highlighting reuses its styles across code blocks, plugins' `after_parse` hooks run alongside parsing, and the cache directory is checked once per build instead of for every file.

---

## [0.28.1] - 2026-12-18

Not published on its own; included in 0.29.0.

### Fixed

- Tables on the site and in single-file HTML no longer squeeze a column of short Chinese or Japanese labels to one character per line, or split inline code such as `存款服务` across two lines. Words break only at spaces and punctuation, so columns take the width their phrases need, and a table wider than a phone scrolls sideways. A cell with an unusually long run that has no punctuation still breaks between characters.

---

## [0.28.0] - 2026-12-18

### Changed

- `LANGS.md` now says only which languages a book has and where their sources are. Where each language is published, and which one the site root opens, belong to whoever publishes the book: `output.language_paths` and `output.default_language`, in the `book.yaml` beside `LANGS.md` or in a hosting overlay. A site that hosts a book can give every language a folder of its own (`language_paths: {.: zh/}`, `default_language: zh-CN`) while the repository's own site and PDFs keep their layout. The arrow and `(default)` that 0.27.0 read in `LANGS.md` are refused with a message that names the new settings.

---

## [0.27.0] - 2026-12-18

### Added

- `LANGS.md` can publish a language somewhere other than its own directory, and name the language the site root opens. `- [中文](.) → zh/ (default)` publishes the book beside `LANGS.md` at `/zh/`, so every language has a folder of its own while the sources stay where they are, and the root opens the Chinese book unless the reader chose another language before. Search engines are told it is the book for readers of other languages. A host's `site_url` gives each language the address of the folder it is published in.
- Holding Command (Ctrl on other systems) in the browser preview while editing, and in the desktop app's Live Preview, shows which links a click opens: they get a pointer and an underline. A link to another site opens in a new tab, and the chapter and any unsaved edit stay as they were.

### Changed

- The code that puts in only the changed blocks of a rebuilt page now comes with the browser preview instead of with every book's reader. Published sites and single-file books are back to their 0.26.0 size and do no extra work as a page loads.
- Renaming a chapter or section in the browser preview no longer reloads the page. The new menu takes the place of the old one, with the same groups open and the sidebar where it was.

---

## [0.26.1] - 2026-12-17

### Changed

- When the browser preview shows a rebuilt page, only the blocks that changed are put in. The rest of the page stays as it was: pictures do not load again, opened code stays open, and the passage being read keeps its place on the screen even when text above it grew or shrank. The page outline keeps the current section marked.
- A code block opened for editing in the browser preview takes the same room as when it is read: the fences sit in the space above and below the code, and long lines scroll instead of wrapping. The text after it no longer moves when it opens and closes. A table or diagram left for a moment looks as the rebuilt page will show it.

### Fixed

- Escape in a passage of the browser preview no longer shows the words from before the edit for a moment. What was saved stays on screen until the rebuilt page shows it.
- A saved code block in the browser preview showed all its lines run together on one line until the page was rebuilt.
- Opening a heading for editing in the browser preview made the text below it move up a little, by up to 2 pixels on Linux: the edit button beside the heading made its line taller.

---

## [0.26.0] - 2026-12-16

### Added

- Long blocks no longer fill several screens in the site, the single-file HTML and the Mac app. A code block of more than 60 lines shows about its first 20 and a button for the rest. A diagram or picture taller than a screen is drawn smaller, down to 70%, and a diagram still too tall shows its upper part and a button for the whole. Find, links and notes open the block they lead into, a button at its end folds it again, and a refresh keeps it as it was. Print, PDF and ePub show everything.

### Changed

- In the browser preview, a code block keeps its box and its lines stay where they are when it opens for editing.
- Tables in the site and the single-file HTML take less room: smaller padding and line spacing, slightly smaller text, and lines of similar length in each cell instead of one last character on its own.
- A book whose sections are numbered by hand now gets numbers on the level below when that level has none: the headings under "3.4 Changes" show "3.4.1" and "3.4.2". Such a book took no automatic numbers at all before. Levels numbered by hand, and headings left bare among them, stay as written. Set `section_numbers: off` to keep the previous output.

### Fixed

- In the browser preview, a click in a code block or a table puts the caret where it was made. It landed before the opening fence or the first border, where typing broke the block. A click beside a line of code goes to the end of that line.
- In the browser preview, typing Pinyin over selected text while another passage was still open composes from the first key. The first letter replaced the selection as plain text. The same holds while that passage is being saved, and for the next word typed right after the first one.
- Text typed over a selection in the browser preview is no longer lost when the selected paragraphs cannot be found again after a rebuild. It is kept in the notice for unsaved text.
- In the browser preview, a failed build no longer interrupts text being typed into the next paragraph while the one before it is being saved. The text was moved to the notice for unsaved text. On Windows this could happen at random, when a build met the file as it was being replaced.

---

## [0.25.1] - 2026-12-16

### Fixed

- A single-page HTML book keeps the place when its contents list is scrolled just as the page finishes loading. Marking the current chapter could scroll the list back to the top.

---

## [0.25.0] - 2026-12-16

### Changed

- A new Markdown file in the Mac app opens in Live Preview before it is first saved. ⌘E or the toolbar button switches to the Markdown source and back, and the file keeps that mode once saved.
- **New Markdown File** (⌘N) is now the first item in the Mac app's File menu. It was called "New Markdown Draft" and had no shortcut. It also works with every window closed, and the welcome page always offers it. **New Blank Manuscript** moves to ⇧⌘N.

### Fixed

- In the Mac app, typing a Pinyin word quickly over selected text no longer adds a stray letter, such as "ini" for "ni". A second key pressed while the page was still handling the first could arrive twice.

---

## [0.24.1] - 2026-12-16

### Fixed

- The Mac app keeps its place when an article refreshes after an edit. If the passage being read was the one rewritten, the page could land near the bottom, and more so with more pictures above it.
- In the Mac app, typing over selected text with an input method such as Pinyin composes from the first key. The first letter came out as plain text, and a quick second letter could replace it.
- Articles in a collection whose numbers start again each year or part, such as a blog, no longer get section numbers like "33.1". Set `section_numbers: on` to have them.
- Chapters listed under file-style names such as `30_Title` are shown as "30 Title". They no longer get a second number in front ("Chapter 31 30_Title"), and the count starts again when a new part does.
- A book with only a `SUMMARY.md` takes its language from its chapters. A Chinese book without a README was treated as English, with "Chapter 3" labels and an English page language.
- Headings that open with "一、" or "二、" count as numbered by the author and get no section number in front.

---

## [0.24.0] - 2026-12-15

### Added

- Chromium PDFs can use the local cover image in the opening README. Explicit cover settings still take precedence.
- Running heads show the book and chapter titles. Nested sections continue on the current page.
- Wide Mermaid flowcharts can use a vertical layout in print when it makes labels easier to read.

### Fixed

- The table of contents reserves space for page numbers before pagination. Long headings link to shorter PDF destinations, and a leading Contents label no longer appears twice.
- English paragraphs keep natural word spacing. Printed disclosures show their contents, and captions stay with figures when space permits.

---

## [0.23.1] - 2026-12-15

### Fixed

- A long book with many diagrams prints again on a Mac. Chrome kept a copy of the emoji and Chinese system fonts for every size a diagram was scaled to, and gave up with "Printing failed" at about 4 GB.
- `<b>` and `<strong>` in a Mermaid label are drawn in bold instead of showing as tags.
- In the Mac app, a book Chrome cannot print is printed in WebKit instead of failing.

---

## [0.23.0] - 2026-12-15

### Added

- A website can add its own content to the books it hosts: `output.head_html`, `output.sidebar_html` and `output.menu_html` go into every page's head, above the book's title in the sidebar, and into the **More** (⋯) menu.
- `mdpress build --overlay hosting.yaml` lays `book` and `output` settings over the book's own, so a host needs no change in the book. One `site_url` covers every language of a `LANGS.md` project.
- Every site has a `site.json` with the title, description, author, language, version, cover, languages and pages of the book, for a list of books or a check after publishing.
- **Print this page** in the **More** menu. Printing from the menu or with Ctrl/⌘P waits for the pictures further down the page, and folded passages print open.
- Pages carry structured data for search engines when `output.site_url` is set. A book without a logo uses its cover on social cards.

### Changed

- In a long book, pages no longer repeat the whole table of contents. Each page has the chapter list and its own section, and the rest comes from one file shared by every page, loaded before it is needed. The pages of a 200-page book are about half the size.
- The root page of a project whose languages each have a directory is titled with the book's name in every language, and each name links to that language.
- A language that names no author takes the author given beside `LANGS.md`, before one guessed from the repository.
- Search shows matching chapter titles at once while the full text loads. A result you are already choosing stays in place when the rest arrives.

### Fixed

- Moving to another chapter updates the page's description, canonical address and other head data, not just its title.
- Links to a folder, such as `guide/`, open without reloading the page. A link to a book published below this one, such as its English edition in `en/`, opens that book with its own contents and search.

---

## [0.22.0] - 2026-12-15

### Upgrading

- The language bar at the top of every page of a `LANGS.md` project is gone, with its `.mdpress-lang-switcher` class. Site pages carry `.header-language` in the toolbar and `.header-languages` in the **More** menu. Check custom CSS or scripts that target the old bar.

### Added

- Switching the language of a book opens the same page in the other language, at the section being read, instead of its home page. A page without a translation leads to its chapter's opening page, or else to the home page.
- When every language has a directory of its own, the site root opens the language chosen last time, or else the one the browser asks for. Add `#languages` to its address for the list of every output.
- Translated pages name each other with `hreflang` links when each language sets `output.site_url`.
- A book can gain a language without moving or changing its addresses: list it as `* [中文](.)` in `LANGS.md`, and put the other language in a folder such as `en/`. `mdpress serve --edit` and the publish check work on the book beside `LANGS.md`.
- The languages of a project can share images kept beside `LANGS.md`, such as `../images/court.png`, in every output format.

### Changed

- The language switch is one quiet button in the toolbar, such as `EN` or `中`. On a phone, and with three or more languages, the languages are under **More** (⋯).

---

## [0.21.0] - 2026-12-15

### Upgrading

- The markup at the end of a site page changed. `.page-nav` lists the next page before the previous one and ends with the page count (`.page-count`). The list of referring sections (`.reader-backlinks`) is gone, and the edit link and credit sit in a new `.page-foot`. Check custom CSS or scripts that target these.

### Added

- A mention of a numbered figure or table in the text, such as “see Figure 1-2” or “如图 1-2 所示”, becomes a link in web output and the live preview. Selecting it jumps to the figure, and hovering for about a second previews the figure in place. A figure in another chapter is linked when only one caption in the book uses that number.
- Reading keys in the manner of Vim, in web output and the live preview: `j` and `k` scroll, `d` and `u` move half a page, `g g` and `G` go to the top and the bottom. They apply only when no field or editor has the focus, and `?` lists them.
- Opening a search result paints the words searched for on the page and scrolls to the first match in the chosen section. `n` and `N` step through the matches, and Escape clears the marks.
- The chapter title at the top of a page can be edited in place in the browser preview: click it, or its pencil button, type the new title and press Return. The entry in `SUMMARY.md` changes, and so does the chapter's first heading when it repeats the old title. A book without an outline file changes that heading alone. Escape keeps the old title. Titles listed in `book.yaml`, `book.json` or `mkdocs.yml` are still changed there.
- Pressing Return while editing a list item in place, in the browser preview or the Mac app, starts the next item with its marker or number. Return on an item left empty ends the list.
- The publish check in `mdpress serve --edit` offers one-click fixes when the change is certain. A missing image can point at the project file with the same name, a broken chapter link or heading anchor at its closest match, and a misspelled `book.yaml` key at the right name, but only if the book still loads that way. A missing author can be filled in from the dialog. When several targets are equally likely, all are listed. A fix changes only the place it names, and it is refused if the file changed after the check.

### Changed

- The toolbar of web output and the live preview keeps only the everyday tools in view, as quiet icons named on hover: search, notes and, in the editable preview, editing. The theme, the reading assistant settings and the publish check are under **More** (⋯).
- The end of a page in web output and the live preview leads with the next page. The previous page and the page count share one quieter row below it, and the mdPress credit links to the project. The list of sections that refer to the page is gone, because it drew readers away from the text. Backlinks stay in the Mac app's status bar.
- A previous or next link to a page whose title other pages share names its chapter, as in “Chapter 8 · Summary”. In Chinese books these links now say 上一页 and 下一页, because they often lead to a section rather than a chapter.
- Opening a chapter's Markdown source in the browser preview shows the passage you were reading instead of the top of the file. Returning to the preview goes back to the same place, or to the words you just edited.

### Fixed

- The live preview no longer fails to build because a chapter links to a local file a site does not publish, such as a `.yaml` outside `static/`, or to a download that is missing. The page is shown with that link as dashed text whose tooltip gives the reason, and the terminal logs a warning. `mdpress build` and the publish check still refuse the link.
- A heading or passage that a search result, a link or the editor hands the focus to no longer shows a blue focus ring.
- A caption written in italics or bold under a figure or table, such as `*Figure 1-2 …*`, is centered like a plain one.
- In the browser preview, typing with a Chinese or other input method over selected text in a heading, list item, quote or table composes from the first key, instead of entering that key as a Latin letter.
- On a slow computer, the first text typed over a selection in the browser preview that contains bold or other marked text is no longer refused with “Edit the chapter source to replace this selection”.
- A selection in the browser preview that runs across paragraphs can take in headings, list items and quotes, and be deleted or typed over. Before, Delete and typing did nothing once a selection reached a numbered heading, a list or a quote. A first block selected from its first letter goes whole, and the text left of the last block keeps its heading, bullet or quote.
- Moving to another page of a web site or the live preview no longer flashes the progress bar at the top when the page opens at once. The bar appears only when a page takes longer than about 150 ms.
- Typing over a preview selection that ends on a figure or table reference, such as “表 1-1”, replaces it. Before, a click that left the reference focused kept the typing from reaching the selection.

---

## [0.20.1] - 2026-12-13

### Upgrading

- In the editable local preview (`mdpress serve --edit`) and in the Mac app, a bare ← or → no longer turns the page. Use ⌃⌥← / ⌃⌥→ in the browser on a Mac, Ctrl+Alt+← / Ctrl+Alt+→ on Windows and Linux, and ⌥⌘← / ⌥⌘→ in the Mac app. A published site is unchanged.

### Added

- A list of keyboard shortcuts on every site page: press `?`, or hold ⌘ alone for a moment (Ctrl on Windows and Linux). It shows only what the page offers, and the editor of a local preview adds its own keys.
- The Mac app has **Previous Chapter** and **Next Chapter** commands (⌥⌘← / ⌥⌘→), also shown when ⌘ is held and under **Help → Keyboard Shortcuts**.

### Changed

- While editing a paragraph where it is read, in the local preview and in the Mac app, Return starts a new paragraph: it leaves the blank line Markdown needs, and a second Return adds no more. A single Return used to wrap the source line only, so the text looked split while typing and joined again once saved. Shift-Return breaks the line inside the paragraph with a hard break. List items, quotes and headings keep the plain Return.
- Where a page can be edited, an arrow key only moves the caret: one press too many used to jump to the neighbouring chapter. Turning the page there takes a chord that works from inside the editor as well.
- The local preview refreshes sooner after a saved edit in a long book.

### Fixed

- In the local preview's editor, joining two paragraphs with Backspace or Delete, or moving to another paragraph after an edit, no longer stalls until the whole book is rebuilt. The caret is back in about 30 ms instead of 300 ms on a 118-chapter book, and the keys pressed meanwhile are no longer swallowed.

---

## [0.20.0] - 2026-12-13

### Upgrading

- A book with a chapter outline (`book.yaml` chapters or `SUMMARY.md`) whose headings carry no numbers now shows chapter labels and section numbers everywhere, not only chapter labels in the PDF contents. Page counts and the look of sidebars change. To keep the previous output, set `output.section_numbers: off`, and `output.toc_chapter_numbers: false` to drop chapter labels too.
- A book whose sections are already numbered by hand, and a plain folder of Markdown files, build as before.
- Cross-references to sections (`{{ref:id}}`) print the number the heading shows. They used to count headings by level across the whole book.

### Added

- Headings are numbered automatically, so titles need no hand-written numbers. A book with a chapter outline shows chapter labels (`Chapter 1`) and section numbers (`1.1`, `1.1.1`) in body headings, sidebars, page navigation, the PDF contents and bookmarks, the ePub contents and cross-references. The Markdown is not changed. Numbers written by hand are kept: a book whose sections are already numbered takes no section numbers. A chapter's closing "Summary" stays bare. Set `output.section_numbers` to `on` or `off`, `output.section_number_depth` for the depth, or mark one heading `{.unnumbered}`. Turn chapter labels off with `output.toc_chapter_numbers: false`.

### Changed

- Pages listed before the first chapter that carries its own number, such as an introduction ahead of "Chapter 1", no longer take a chapter label in the PDF contents.
- `mdpress quickstart` prints one command to open the book for editing. In a blank chapter, choose **Start writing** to enter the first paragraph.
- Site search opens the matching section without repeating the same passage under its chapter. Chinese phrases rank ahead of scattered characters. Use straight or curly double quotes for an exact phrase.
- Narrow phones keep the chapter menu in the toolbar and the appearance controls in the sidebar. Short chapters use the full reading column.
- The reading view uses more space around headings, a lighter toolbar and a subtle marker for the current chapter. Chapter links are easier to read in dark mode.
- Headings such as “Chapter Menu” now stay visible and linkable on phones. Custom site styles targeting the search, navigation or progress controls should use their classes, such as `.search-input`, `.search-inline`, `.sidebar`, `.chapter-menu` and `.page-toc`, instead of IDs.

### Fixed

- Opening the chapter list just as the window narrows keeps it open on the first tap.
- In a single HTML file, the contents list keeps its place when the page changes size and follows the chapter again when you scroll the book.
- Back and Forward return to the passage you were reading, even after visiting the same section twice. Following a bookmark or rereading highlights across chapters keeps draft notes in the current tab.
- When a book repeats a passage, highlights use the saved section to find it again after edits.
- Links to chapter titles, footnotes and glossary terms reach their intended destinations when chapters share a title or a name with a built-in page. EPUB links follow the filenames in the finished book.
- Double-clicking the start of a link selects the word even when the first click reveals Markdown brackets.
- In the Mac app, a quick tap on other text or a link while a passage is being edited opens it for editing on the first tap.
- In the Mac app, a passage you just saved opens again on the first click, without waiting for the page to refresh.
- In the browser preview, Cut removes the selected reading text and puts it on the clipboard.
- In a single HTML file, scrolling the contents list while a long book is still loading keeps that place.
- In the browser preview, clicking in a heading places the caret at the clicked letter instead of one letter later.
- Switching chapters during autosave keeps the latest edits. If a save fails, recover the unsaved text without interrupting the new chapter.
- Opening a chapter just as the local preview refreshes no longer briefly shows a missing page or forces a reload.
- Notes and text selections keep their keyboard shortcuts. Choosing the current chapter in the sidebar closes the drawer and returns to the chapter start.
- Chapters that share a name with a generated page now have distinct URLs. Their links and search results open the right chapter.
- `quickstart --force` checks for conflicting book files first. Site builds and previews reject unrelated home pages and mixed export folders before replacing a site. Choose an empty output folder for the site if prompted.

---

## [0.19.0] - 2026-12-11

### Added

- Run `mdpress serve --edit` to edit a book in the local browser preview. Click text to edit it, double-click a word or triple-click a paragraph. Changes save when you pause or move away. Switch to **Markdown source** to edit the whole chapter and return to the same reading position.
- Replace a selection across adjacent paragraphs, including with an input method such as Pinyin. Use Backspace or Delete at a paragraph boundary to join the paragraphs. Clearing a paragraph removes the extra blank space.
- The local browser reading assistant supports ChatGPT plan sign-in, OpenRouter sign-in, and API keys. Ollama remains the default.

### Changed

- In editable Mac books and browser previews, click a manuscript link to edit its Markdown. Command-click on macOS or Ctrl-click on Windows and Linux to follow it. In the browser, the button beside a book link opens its preview.
- Local previews refresh after saving without interrupting typing. Check **Dev** for build status. A compact notification appears if a build fails.
- Readers can open the chapter outline on narrow screens. Search shows matching results sooner and refreshes them when the book changes.
- Mac previews reuse unchanged files where supported. Repeated builds reuse rendered formulas and check cached PDF page numbers against the new document.

### Fixed

- Switching passages keeps the first keystrokes while the editor loads. If a save fails or conflicts with an external edit, you can recover the draft after reloading.
- Rapid chapter changes and browser history navigation now keep the displayed chapter in sync with the address bar.
- A failed PDF export preserves the previous PDF. The first PDF citation remains available after layout.

---

## [0.18.0] - 2026-12-10

### Added

- Folder Knowledge Base: search original Markdown and PDF sources locally, with source links. Optional organization adds topics, relationships, concept notes, and citations. Knowledge and the graph open in their own tabs.
- The `mdpress kb` commands ingest, compile, and search a folder knowledge base.

- Mermaid diagrams in the Mac app are drawn as you edit them. In the Markdown editor a ` ```mermaid ` block shows its diagram, as text shows its formatting; click it and its code opens with the diagram below, drawn again as you type. In the reader, clicking a diagram edits its code in place the same way. When Mermaid cannot read the code, the last drawing stays and the reason shows below it. The app uses the Mermaid release the CLI embeds, so it works offline.
- The Mac app embeds Mermaid diagrams in every book it builds without Chrome. It ships a small helper, `mdpress-webkit`, that draws diagrams with the WebKit built into macOS, offline and with every network and file load blocked, using the same Mermaid release and settings as the Chrome renderer. The reader, PDF, ePub, HTML and site exports all get the drawn SVG; before, a Mac without Chrome left diagrams to a CDN in the browser, and the ePub showed their source. The `mdpress` engine uses the helper whenever it finds it beside itself (or `MDPRESS_WEBKIT_HELPER` names one; `off` turns it off), and falls back to Chrome when it cannot start.
- **Vim Mode** in the Mac Markdown editor (**View → Vim Mode**, or **Settings → General → Editing**; off by default): Normal, Insert and Visual modes, operators, text objects, registers, search, `.` repeat and macros, with the mode shown under the text. `:w` saves, as ⌘S does. `j` and `k` move by the rows you see, so a long paragraph is not one jump, while `dj` still takes whole lines. Escape returns to Normal mode and never leaves the editor. In Normal and Visual mode the keyboard switches from an input method such as Pinyin to your English layout, and back when you enter Insert mode, leave the editor or switch apps. In live preview, formatting opens under the block caret as it does under the text caret, so no key moves through hidden syntax unseen. The plain-text editor the app falls back to, for a file with old Mac line endings or when the live editor cannot load, has no Vim keys.
- The Mac app exports PDFs without Chrome. When Chrome or Chromium is not installed, the same helper prints the book with WebKit: the cover edge to edge, the book's page size and margins, the same type size and line breaks, chapters on new pages, headings kept with the text that follows them, the header and footer (left off the cover), working links, bookmarks for every heading and page numbers in the table of contents. Set `MDPRESS_PDF_ENGINE=webkit` to print with it even when Chrome is installed, or `chrome` to never use it. A WebKit PDF is not tagged for screen readers, and hyphenation can break a few lines differently, so a long book may end a page or two shorter than Chrome's. `mdpress doctor` reports when PDFs are printed with WebKit.

### Changed

- The Mac welcome tab lists recent projects and distinguishes same-named books. The reader restores its position when navigating backward and forward in chapter history.
- Renaming or deleting chapter files keeps `SUMMARY.md` in sync. The app can offer to add new Markdown files to the outline.

### Fixed

- **Find All** selects every match for editing in the Mac Markdown editor; the search bar keeps keyboard focus and returns it to the editor when closed.
- Find Next and Find Previous work for standalone PDFs as well as PDFs opened inside a project.
- Fixed inline editing of tables, precision at Markdown link boundaries, and keyboard navigation across folded headings.

- In the Mac Live Preview and inline book editor, the Left and Right arrows pass the end of a link label without stepping through the Markdown destination. Click into the visible destination or switch to source mode to edit the URL.

- The Mac app's project Graph shows the subject's structure. It reads a glossary note (`glossary.md`, `术语表.md` and similar) whether it lists terms in a table with a term column, as `**Term**: meaning` lines, or under a heading each, and links every term to the topic heading it is filed under. Before, only one-heading-per-term glossaries counted, so a table glossary gave no terms, the page title showed up as one, and sentence fragments such as "把变量" took their place. Terms are ranked by how often the text names them; a term's colour is its topic, its size and depth how often it is named, and topics are squares, with a legend under the Graph. The layout keeps each topic's terms together instead of pressing nodes against the frame, names as many nodes as fit, and the Graph says what it shows. **Close Graph** (Esc) leaves it, and **View → Show Graph** is ⌥⌘G.
- In the Mac editor and the reader's inline editor, a click lands where you click. Below a heading, a click in the space after a line could put the caret on the next line or partway along it, and moving it back to the middle of a line could fail; the editor had kept headings as tall as body text when it worked out where lines are. A click past the end of a line that ends in a bold, italic or code span now puts the caret after the span instead of inside it.

---

## [0.17.17] - 2026-12-07

### Added

- A Mac app installed from the release ZIP updates itself: **Update and Restart** downloads the new release from GitHub, checks it against the SHA-256 that both the release's `checksums.txt` and the Homebrew tap publish, swaps it in place of the running app and reopens it. Homebrew is not needed, and macOS does not ask to approve the new version. A copy that cannot replace itself, such as one in a folder your account cannot write or one opened straight from Downloads, still offers **Download…**.
- In the Mac reader, typing over selected text (or pressing Delete) replaces it, as in an editor: the passage opens in place with the same text selected, and input methods compose as usual. A bold or italic span selected whole is replaced with its marks.
- **Check the Facts** in the Mac reader: select a passage, choose **Ask**, then **Check the Facts**, and the AI model searches the web and replies with a verdict (supported, partly supported, not supported, or can't verify), what the sources say, and the sources as links. **Save as Note** keeps the sources with the answer. Web search runs at OpenAI (API key), Anthropic Claude or Google Gemini, which may bill each search; with other providers, or when the search fails, **Check Without the Web** checks against the model's own knowledge and says that it did.
- **Notes** mind map in the Mac reader's Graph: your highlights and notes for a book, arranged book → chapter → section → card in reading order. Click a card to read the passage; **Export as OPML…** opens the map in XMind, MindNode or an outliner.
- **Check Your Understanding** in the Mac reader: from a chapter's knowledge page in the Graph, or from the Section Relations panel, the AI model makes five questions on the chapter's main ideas from the passages the page cites. Multiple-choice answers are checked on the Mac at once; answers in your own words are checked by the model against those passages, with what you got and what you missed. Every question opens the passage that answers it, answers are kept so the chapter's page shows how you did, and **New Questions** asks about other things. Questions and answers stay on the Mac, outside the book. A chapter with no knowledge page gets one written first, in the same step. Reaching the end of a chapter offers its questions once, in a short message (**Settings → Reading** turns this off), and keys 1–4 answer a choice while ⌘↩ checks a written answer.
- After the Mac reader's Graph opens a passage — from a knowledge page, a question, the Matrix, the Notes map or a concept's source — **Back** (⌘[) or **Back to Graph** in the message returns to the Graph where you left it.
- The Mac Book Assistant keeps its conversations for each book. Reopen the book and its latest conversations are listed under the suggestions; the clock button above the panel lists them all. Open one to read its answers, with their citation numbers still opening the passages, or to ask a follow-up; delete one or all of them from the list. Conversations stay on the Mac, outside the book.

### Changed

- In both the Mac editor and the reader's inline editor, `**`, `*`, `` ` ``, `~~`, links, images and inline math show their Markdown only where the caret is, instead of every mark on the line opening at once; in a long paragraph a click no longer makes the whole paragraph reflow. A caret right after a closing mark still shows it, so you can see which side of it you are typing on. Headings, list markers, tables and code blocks still open for the line or block the caret is in.
- The Mac app has fewer, shorter keyboard shortcuts. ⌘[ and ⌘] go back and forward (Back first returns from a jump such as a Section Relations link), ⇧⌘[ and ⇧⌘] move between document tabs, and the Book Assistant is ⌘J. Rarely used commands — Import as Markdown, Translate and Ask About Selection, line numbers, and the Bookmarks, Section Relations and Graph panels — no longer have shortcuts; they stay in the menus and toolbar. The shortcut list in Settings showed Quick Open as ⌘P; it is ⇧⌘O.
- A Markdown file open in a Mac book has two bars above it, not three: Back, Forward and the file's path share a row with the editor buttons, and the row of open files that repeated the document tabs is gone. The editor bar no longer has its own Find button beside the toolbar's.
- The Mac reader's document tabs are as wide as their titles and drawn as rounded tabs: the open one sits raised on the bar, the others show a soft fill under the pointer, with faint separators between them.
- Books render about a fifth faster, which shortens the wait for a page to refresh after an inline edit in the Mac reader: fences in a language with no highlighter (such as `mermaid`) no longer make Chroma search every lexer's filename patterns per block, and page descriptions and the search index strip tags with a single scan instead of a regular expression. Output is unchanged.
- The macOS update notice says it is updating mdPress, without naming Homebrew, and a failed Homebrew update says to quit mdPress before running the command shown.
- The Mac Book Assistant panel can be made wider or narrower by dragging its left edge; the width is kept. Double-click the edge to restore the usual width.
- **Settings → AI** says that connecting with a ChatGPT plan uses the plan’s usage, not OpenAI API credits.

### Fixed

- Dragging text to a new place in the Mac reader's inline editor no longer leaves its Markdown marks shut until the mouse moves.
- In the Mac reader, clicking the blank area after a line of the paragraph you are editing puts the caret at the end of that line, as in any editor, instead of saving and closing the inline editor. Clicking a page margin still finishes the edit.
- Finishing an inline edit in the Mac reader keeps the new words on screen until the page is rendered again, instead of flashing the old paragraph first.
- A portable HTML book reopened or reloaded keeps its contents sidebar where the reader left it; the first pass of the scroll spy used to scroll it back to the first chapter's link.
- A portable HTML book keeps its contents sidebar where the reader scrolled it before the page finished laying out; on a slow machine the scroll spy's first pass came later and scrolled it back to the active link.

---

## [0.17.16] - 2026-12-07

### Security

- `mdpress build` and `serve` render a remote source (for example `github.com/owner/repo`) with raw HTML off, whatever its own `book.yaml` says, so its `<script>` or `<iframe>` no longer runs in the PDF renderer or the preview. Pass `--allow-html` to render it when you trust the repository.
- A remote book's PDF is printed in a tab that can reach nothing but the document's own local server and the pinned Mermaid script. Its images, frames and scripts could make Chrome request loopback, intranet or cloud-metadata addresses during the build and print the answers into the PDF.
- The Mermaid render tab blocks every network request, as intended. Its block list only matched each host's root path.
- A book's custom CSS and its SVG images, including Mermaid and PlantUML diagrams, can no longer load from other hosts by writing `@import` or `url(` with CSS escapes (`@\69 mport`, `\75 rl(`) or comments, or through `image-set()` or `src()`. An SVG `<image>` shows only embedded or relative pictures.
- `mdpress` log lines show control characters in file names and messages as `\xNN` instead of passing them to the terminal, where they could rewrite the screen or the window title.

### Changed

- The macOS knowledge map shows at most the 300 most-linked documents in its overview, like the 64-concept limit for concepts; the count above the graph says how many are left out, and search still finds them all. A large project used to draw every document and slow the window down.

### Fixed

- Typing in the macOS Markdown editor no longer re-evaluates the whole window on every key: only the first edit and an undo back to the saved text update the tabs, toolbar and menus, and the word count follows the text by itself. The open knowledge map, sidebar and reader used to redraw with each character.
- The macOS export sheet stops the previous check when you change format or scope, instead of letting a full build for the old selection run to the end.
- Closing a macOS tab after answering its save prompt closes that tab even if the project was rescanned while the prompt was open. It could remove the wrong tab, or crash.

---

## [0.17.15] - 2026-12-07

### Added

- `mdpress serve` runs the `before_serve` and `after_serve` plugin hooks, before it accepts requests and when it stops. They were defined but never run.
- EPUB publishing metadata in `book.yaml`: `book.publisher`, `book.isbn`, `book.date` and `book.subjects`, with `book.copyright` as the rights statement. Reading systems and library catalogs index them; the EPUB writer supported them, but nothing filled them in.
- A Mac app installed from the release ZIP checks for updates too, and offers **Download…** for a new version. Only Homebrew installations used to check.
- Print from the Mac app with **File → Print…** (⌘P), and set paper and orientation with **Page Setup…** (⇧⌘P). Book pages and HTML or EPUB chapters print without the sidebar and toolbars, PDFs print their pages, and Markdown and plain text print as text laid out for the paper, including from the Markdown editor.
- The macOS reader has a path bar above the page, with **Back** and **Forward** (⌃⌘← and ⌃⌘→) through the documents you have read, and a status bar below it with the document's word and character counts, its properties, and the notes that link to it. A page's front matter shows as a read-only **Properties** card under its title.
- Show line numbers in the Markdown source with **View → Show Line Numbers** (⌥⌘L) or **Show Line Numbers in Markdown Source** in Settings. They are off by default.
- Rename a chapter from the macOS **Contents** sidebar. Its title changes in SUMMARY.md, and a file or folder named after the old title (`Title.md`, `07_Title/`) is renamed with it, along with the links that point to it.
- Double-click the empty space of the macOS tab bar to create a Markdown file.

### Changed

- The macOS sidebar switches between **Contents** and **Files** with icons at its top, next to the actions for the list shown: new file, new folder, sort, collapse all and reveal in Finder. The book switcher and settings sit at its bottom, and nested items show indent guides.
- The macOS reader keeps an open book up to date with its folder. Rename or move a chapter in Finder, or edit SUMMARY.md or book.yaml in another editor, and the contents and pages update by themselves. The contents used to keep the old names until you reopened the book.
- A file changed outside mdPress replaces the open version by itself when you have no unsaved changes, in the editor and while reading. If you have unsaved changes, mdPress asks whether to **Keep My Changes** or **Use the Version on Disk**, and you can compare the two first.
- A chapter renamed or moved outside mdPress stays open under its new name, in the editor and while reading, instead of reporting a changed file or returning to the cover.
- Plugin hooks get what their names promise. `before_render` receives the cover and its result becomes the cover; `after_render` runs once for each html and pdf output with the complete document, and its result is what is written or printed; `after_build` runs once per written format with `output_format` and `output_path`. `before_render` and `after_render` used to receive the cover and the table of contents and discard what plugins returned, and `after_build` was told nothing about the output.
- **Quick Open** in the Mac app moves to ⇧⌘O, so ⌘P is Print again.

### Fixed

- The Typst PDF uses the same page margins as the Chromium PDF: the theme's, then `style.margin`, then `output.margin_*`. It used to fall back to a fixed 20 mm on every edge. The output formats guide now lists what the Typst backend supports and what it leaves to the Chromium PDF.
- Canceling a Typst build while mdPress checks the `typst` command now reports the cancellation, instead of "typst command found but failed to run: signal: killed".
- Zero-config discovery strips inline HTML from a README's first heading, so a heading like `# mdPress <img src="logo.png">` names the book "mdPress" instead of carrying the logo markup into the title and cover.
- `mdpress doctor` reports the Go version once, as the toolchain the binary was built with. It used to print it twice and judge it against a minimum the user can't change.
- Theme copies keep a configured `style.font_size` that uses CSS units. The unused theme header and footer templates were removed.
- The Mac app's build number (`CFBundleVersion`) is the release version instead of a constant 1, and macOS lists mdPress as an editor for Markdown files rather than a viewer.

### Security

- `mdpress import` refuses redirects and images that lead to private, loopback or link-local addresses, such as a cloud metadata service. Hosts you name on the command line are still fetched, so importing from your own network keeps working.
- A plugin whose path is a symbolic link inside the project is checked by where the link leads, so a link to a program outside the project is refused.

---

## [0.17.14] - 2026-12-06

### Added

- Drag folders and files from Finder into any macOS reader window to open them, anywhere in the window. The window shows where a drop will land. A drop opens in a new tab, or in an empty tab. A file from a project that is already open opens in that project. Hold ⌥ to replace the current tab's document. Files mdPress can't read are refused while you drag. Dropping onto a page used to do nothing.
- Open several documents of a book at once in the macOS reader: each gets a tab above the page, as in a code editor. A single click in the sidebar shows a document in a preview tab that the next click reuses; double-clicking, editing, or **Open in New Tab** keeps it. Close, reorder, and reopen tabs (⇧⌘T), and move between them with ⌥⌘→ and ⌥⌘←. Turn off **Single Click Opens a Preview Tab** from a tab's menu to give every document its own tab.

### Changed

- Switch between the books open in a macOS window from the book's name at the top of the sidebar, or **Open Books** in the toolbar, instead of the row of window tabs, which took a full row and stretched every book across it. **Show Tab Bar** in the same menu brings the row back.
- The macOS sidebar folds a book's parts: chapters under a SUMMARY.md heading sit inside it, and a flat book whose chapters live in folders is grouped by folder.

### Fixed

- SUMMARY.md entries written with an icon before the link (`- 📁 [Post](2026/post/)`) or linking to a folder were left out of the book without a warning. A folder entry now opens the folder's README, index, the Markdown file named like the folder, or its only Markdown file.
- EPUBs with formulas such as `\overset` or `\mathrel{…}` pass epubcheck. KaTeX writes these as MathML token elements that wrap other elements, which the MathML schema forbids, and epubcheck reported an RSC-005 error for each one.

---

## [0.17.13] - 2026-12-06

### Added

- See what the section you are reading connects to in the macOS reader's **Section Relations** panel (⌥⌘R): the places that link to it, the places it links to, chapters it names without a link, sections in other chapters that cover the same ground, and your highlights in the chapter. It follows you as you read, and it is worked out on your Mac without AI.
- Have AI write knowledge pages for a book in the macOS reader: a short summary of each chapter and notes on the concepts it explains, every sentence citing the passage it comes from. Start from the foot of the **Section Relations** panel, which shows how many chapters will be sent and about how many tokens that takes. Section Relations then shows the chapter's summary and concepts, and the Book Assistant uses the pages to find the passages that answer a question. Pages are kept on your Mac outside the book, and only chapters that change are written again.
- See a book's concepts against its chapters in the macOS Graph's new **Matrix** view: each cell is darker the more a chapter discusses the concept, and clicking it lists the passages to read.
- Read a book's knowledge pages in the macOS Graph's new **Pages** view, by chapter or by concept, with search. Every sentence opens the passage it cites, a concept links to its place in the graph, and selecting a concept in the graph shows what its page says.
- Add the links a book is missing in the macOS app: **Suggest Links…** finds where a project's text names another chapter or section without linking to it, in running text only, and turns the names you accept into Markdown links, with Undo.
- Check a whole book like an editor in the macOS app: **Check Book…** lists names spelled more than one way, sections named before the chapter that explains them, and glossary terms no chapter uses, from running text only, and makes the fixes you accept, with Undo.
- The macOS reader prepares a book's section relations, Book Assistant passages, and Graph concepts in the background while you read, so they open ready. It runs at low priority, does less in Low Power Mode or when the Mac is hot, and can be turned off in **Settings → Reading → Book Knowledge**. After a save, an open Graph keeps its layout and updates in place instead of starting over.

### Changed

- Books rebuild faster, which the macOS reader does after every save. A book's rebuild no longer slows down as mdpress's cache grows, which had cost up to a quarter of a second, and pages are written in parallel: a 300-chapter book rebuilds in about 0.3 seconds instead of 0.7.

### Fixed

- Site page titles tell same-named pages apart: a page whose title another page shares (every chapter's "本章小结") now carries its chapter's title, as in "本章小结 - 第一章：… - 发布工程指南", so browser tabs, history and link previews say which chapter it belongs to.
- A PDF's contents no longer give chapter numbers to pages that are not chapters. The book's own root README (its title page, including a translated `README_en.md`), appendices, an epilogue, references, a change log, a contributing page and acknowledgments used to be numbered like chapters: a book that names its chapters "第一章" to "第十四章" printed "第一章 <book title>" above its real chapter one and "第十五章 附录" at the end, and a book whose chapters carry no numbers counted its change log and contributing page as chapters two and three, so every real chapter was off by three.
- Glossary term links work when a site built on a Mac or Windows PC is published to a case-sensitive host such as GitHub Pages, for books whose SUMMARY.md lists GLOSSARY.md. The generated glossary used to share a file with the book's own glossary page there, and the links pointed at a name the host couldn't find.
- After a save or a change from another editor, the macOS reader fades in at your place instead of showing a blank page and then the top of the chapter.

---

## [0.17.11] - 2026-12-06

### Added

- Select text in the macOS reader to look up a word, translate the selection in place (macOS 14.4 or later), or ask your AI model about it. In a book, the same bar highlights the passage, adds a note, or saves an answer as a note. These actions are also in the Edit menu.
- Turn web pages, saved HTML pages, or EPUBs into an editable Markdown book with `mdpress import`, then build it as a PDF, EPUB, or website. Only a page's article text and images are kept, and imported books never render raw HTML.
- Turn on **Settings → Diagnostics → Detailed logging** in the macOS app, then choose **Help → Export Diagnostics…** to review and save a report for a bug report. It leaves out your text, selections, and AI conversations, and detailed logging turns itself off after 24 hours.
- Ask questions about the whole book, the chapter you are reading, or every book open in a tab, in the macOS reader's **Book Assistant** (⌥⌘K). Passages that answer the question are found on your Mac, and only the question and those passages go to the AI model you chose. Answers appear as they are written and cite their passages by number; clicking a number opens the passage.
- Choose **File → Import as Markdown…** in the macOS app to import web pages, or PDFs, EPUBs, and HTML pages, and open the result as a new book. Choose several files or a folder to combine them into one book, each document a chapter or a part. Scanned PDF pages are read with text recognition on the Mac.

### Fixed

- The macOS reader keeps your place when you show or hide Bookmarks, Reading Notes, or the Book Assistant beside it.
- The macOS reader keeps your place when you open or close a split on a busy Mac, where the page takes longer to load.

---

## [0.17.10] - 2026-12-04

### Added

- Hold ⌘ to see shortcuts available in the current macOS window, or open Keyboard Shortcuts from the Help menu.

### Fixed

- Double-click empty space in the macOS tab bar to start typing in an untitled Markdown draft. The first save asks for a file location, and closing a draft with unsaved text asks whether to save it.

---

## [0.17.9] - 2026-12-03

### Fixed

- Click Update and Restart once to install and reopen mdPress through Homebrew.

---

## [0.17.8] - 2026-12-03

### Fixed

- On wide Mac windows, move or widen the Markdown outline up to the text column.

---

## [0.17.7] - 2026-12-03

### Changed

- Long Markdown outlines open taller on Mac. Drag the lower-left handle to resize the outline.

---

## [0.17.6] - 2026-12-03

### Fixed

- Keep mdPress running in the Dock after the last Mac window closes. Click the Dock icon to open a new window, or press ⌘Q to quit.

---

## [0.17.5] - 2026-12-03

### Fixed

- Let the Markdown editor use more of a wide Mac window. Keep the floating outline at its final position when a drag ends.

---

## [0.17.4] - 2026-12-03

### Added

- Choose whether the Mac app reopens your last document, starts with a blank tab, or asks on startup. An update restart restores the document you were working on.

---

## [0.17.3] - 2026-12-03

### Added

- Duplicate a Mac document tab to open the same source with a separate draft. Saving refreshes unedited tabs in place.
- Review changes made by another editor before reloading. When a Markdown draft conflicts with a saved version, explicitly reload or overwrite the version you reviewed.

---

## [0.17.1] - 2026-12-03

### Fixed

- In the Mac reader, clicking either page margin or the end of a short visual line saves and closes the inline editor when automatic saving is on. Blank space next to text stays in reading mode.
- Show restart instructions after installing a Mac update that may require approval in macOS Privacy & Security.

---

## [0.17.0] - 2026-12-03

### Added

- Share a read-only copy of the current Mac book over a trusted local network. Set a visitor limit and expiry, view anonymous visitors, and stop sharing from the book window. A separate sandboxed process serves only the reading copy.

---

## [0.16.10] - 2026-12-03

### Fixed

- Double-click an empty part of the macOS tab bar to open a blank tab. Right-click the bar to open a tab, or right-click a document tab to manage it.

---

## [0.16.9] - 2026-12-03

### Added

- Read two macOS document tabs side by side in a wide window. Right-click a tab to open it on the right, drag the divider to resize either pane, and exit the split while keeping both reading positions.

---

## [0.16.8] - 2026-12-03

### Changed

- Install the prebuilt Mac app with Homebrew or download a universal ZIP for Apple Silicon and Intel. The app requires no local build. macOS may ask you to approve the first launch. [Migrate from the older Homebrew package](https://github.com/yeasy/mdPress/blob/main/docs/manual/en/getting-started/installation.md#update-the-desktop-app).

---

## [0.16.7] - 2026-12-03

### Added

- Update and restart the macOS app from its update notice. Homebrew installs the new version in the background, and mdPress checks for unsaved edits before reopening.

---

## [0.16.6] - 2026-12-03

### Fixed

- Copy the macOS upgrade command with a small icon beside the command. The update notice briefly confirms a successful copy and reports a clipboard write failure.

---

## [0.16.5] - 2026-12-03

### Changed

- Drag the macOS outline in any direction within the space to the right of the editor. It stays where you drop it and remains open as you jump between headings. The panel now uses a quiet Outline label and a neutral highlight for the current heading.

---

## [0.16.4] - 2026-12-03

### Changed

- Open the Markdown document outline as a small panel beside the editor on wide windows. Drag the panel along the right edge or pin it while navigating. Showing or hiding it preserves text layout and scroll position.

---

## [0.16.3] - 2026-12-02

### Fixed

- Switch between Contents and Project Files from one compact menu in the Mac sidebar. The divider, reading position, and active editor stay in place while the list changes.
- Keep keyboard focus from jumping to the full reading pane during a sidebar switch.

---

## [0.16.2] - 2026-12-02

### Fixed

- Install the desktop app with `brew install --cask yeasy/tap/mdpress-desktop` to open mdPress from Applications in Finder. The Homebrew-managed entry follows the installed version on upgrades and is removed when you uninstall the cask.

---

## [0.16.1] - 2026-12-02

### Added

- Open books and documents in tabs in one macOS window. Read PDF, EPUB, plain text, and local HTML files or websites alongside Markdown projects.
- Click writable text in a book to edit its Markdown in place. Prose keeps the reading typography and reveals Markdown syntax at the caret. Autosave writes back to the source file.
- Choose the reading font, size, and line spacing in Settings and preview changes immediately. Exported books use their own stylesheet and configuration.
- Group related notes, find duplicates, review and create drafts with links back to their sources, and undo a completed batch. Save reading annotations as Markdown project notes.
- Review knowledge graph relationships against source passages and merge duplicate concepts. Prepare a GitHub Pages workflow with a preview of the proposed changes before writing it to the project.
- Connect OpenRouter in the browser or with an API key. Use DeepSeek, Zhipu AI, or SiliconFlow with an API key, or connect local models through Ollama and LM Studio. ChatGPT plan, Claude Console, and Google Cloud connections are available with their respective account requirements.

### Changed

- Book contents open by default in the shared navigation sidebar. Use the sidebar heading to switch between contents and project files, and use **On This Page** to jump between headings.
- The README starts with the desktop workflow and includes screenshots. The bundled sample explains how to open a book, edit a copy, and export it.

### Fixed

- Opening a file from Finder no longer creates an extra blank window. A second click on the book search button now closes the search panel.
- Clicking blank space in the knowledge graph clears the selected concept. Dragged concepts settle back with a spring animation.
- Keep the current passage and publishing issue in view when returning from an editing or publishing action. Repair downloads of generated websites from the workspace.
- Build the desktop reader on the macOS CI toolchain by making reading preferences compatible with Swift's memberwise initializers.

---

## [0.16.0] - 2026-12-02

The release run stopped after the macOS build check failed. The desktop changes shipped in v0.16.1.

---

## [0.15.0] - 2026-12-02

### Added

- Start with a blank manuscript or an editable sample. Quick Open can search file names, chapters, and project text separately.
- Keep open Markdown chapters, recover unsaved drafts locally, find and replace within a document, and compare edits with a changed disk version.
- Highlight passages and write, revisit, or export local reading notes. Find text inside PDFs and jump between matches.
- Check the selected scope before export, see PDF requirements, and reuse the last successful export settings per project. Preview, apply, and undo manuscript moves with updates to supported links and outline entries.
- Check for desktop updates from the app menu. Homebrew installs can check automatically and copy the upgrade command when a new formula version is available.

### Fixed

- Quick Open’s Edit Source action opens the Markdown source. The project file sidebar can be resized.
- Translate publishing issue summaries in the app and return to the previously selected issue after editing its source.

---

## [0.14.0] - 2026-12-01

### Added

- Open Markdown in Live Preview on macOS. Click text to edit in place and reveal Markdown syntax at the caret. Move to another line or block to restore formatting. Live Preview and source mode share the same draft.
- Create and save Markdown files in the macOS app. Quick Open finds files, chapters, and sections. The reading, project files, and graph controls stay in the same place when switching views.
- Explore file links and concepts on an interactive graph. Use the configured AI model to extract relationships from reviewed passages and jump from each supporting quote to its source.
- Polish a selected Markdown passage, compare the result with the original, and decide whether to apply it. The app supports OpenAI, Anthropic, Google Gemini, and custom OpenAI-compatible endpoints, with API keys stored in macOS Keychain.
- Run publication checks in the desktop app. Preview and apply a chapter addition to the outline, or inspect how moving or renaming a file would affect local links and outline entries.

---

## [0.13.0] - 2026-12-01

### Added

- Install the stable macOS desktop app from source with Homebrew. The CLI has its own package, `mdpress-cli`, and keeps the existing `mdpress` command.
- Add an unlisted chapter at a chosen position from the editable preview, then open it directly. Review the destination of every selected export format in the app or with `mdpress build --plan`.
- Create a manuscript from the desktop sample, open a single Markdown document from Finder, and export it with its referenced attachments. Start a Chinese book with `mdpress quickstart my-book --lang zh-CN`.
- Search CSV and TSV files and open a match in the full table. The macOS reader remembers the position of each Markdown, text, and PDF file.
- Search a multi-page website opened from disk and jump to the matching chapter section.

### Fixed

- Prevent the macOS reader from crashing while indexing passages with overlapping word tokens, including dotted chapter numbers in Chinese books.
- Preserve GitBook code samples and custom content roots, Obsidian image sizes and note links, and MkDocs navigation and publication metadata during migration.
- Check reference-style Markdown links and raw HTML links in strict validation. Preserve heading destinations across renamed EPUB anchors.
- Keep keyboard focus inside the website search dialog and restore it when search closes. Search results scroll to Chinese section headings.

---

## [0.12.0] - 2026-12-01

Open an existing folder on macOS and pick up where you left off. A valid book outline opens in the author's chapter order, and ordinary folders open with a file tree and background text search.

### Added

- **Open a folder as a project on macOS.** Browse Markdown, plain text, PDF and other files. A broken book configuration falls back to the project files so the sources remain readable.
- **Continue from the last file and location.** Remember the project view, Markdown passage, text scroll position or PDF page and position. Existing book reading history stays available.
- **Keep, revisit and explore places in a book.** Use native bookmarks and a local knowledge map with links to the source passages.
- **Export a multi-page website from the desktop.** Save a deployable folder with chapter pages, resources and the search index. Single-file HTML, PDF and EPUB are also available.

---

## [0.11.0] - 2026-12-01

Edit and check a book in the local preview, give readers tools to explore it, and export a PDF with a numbered contents page and embedded type.

### Added

- **Edit in the local preview.** Start with `mdpress serve --edit`, then edit a section or chapter and save its Markdown. The preview returns to the same heading, keeps an unfinished draft in the tab, and checks whether the source changed before saving.
- **Check a book before publishing.** Open **Publish check** in the local preview to find unlisted chapters, missing images, and broken chapter links or heading anchors. Open the affected chapter, save a fix, and run the check again.
- **Read and revisit a book on the web.** Preview internal links in place and see where other chapters cite the current one. Highlight text, write notes, bookmark chapters, and export these records as Markdown. Reading records stay in the reader's browser.
- **Ask about the book with a local model.** Readers can opt in to an Ollama model that answers questions about selected text or the book and links back to cited passages.
- **Publish downloadable attachments.** A Markdown link can deliver a file such as a checklist or spreadsheet with a website, single-file HTML, or EPUB. The website copies the original, HTML can carry it offline, and EPUB includes a readable fallback.
- **Download the user manual with the release.** `mdpress-user-manual.zip` includes the English and Simplified Chinese manuals as a website, PDF, single-file HTML, and EPUB.

### Changed

- **Navigate printed PDFs by chapter.** The table of contents groups and indents entries by level, numbers top-level chapters in the book's language when supported, and links page references to the matching destinations.
- **Use embedded fonts for default Chromium PDFs.** The built-in `technical` theme uses serif faces for headings and prose, sans-serif faces for reference text, and paired faces for Simplified Chinese. Existing custom themes, fonts, and CSS retain their typography.
- **Start with a prebuilt download.** The installation guides show which archive to choose for macOS, Windows, or Linux and how to build a first HTML book from the extracted folder without installing Go.

### Fixed

- Mobile web layouts keep wide tables inside the reading column. The language switcher stays with the book and opens the other language in the same output format when available.
- EPUB lets the reading app set the text and background colors while keeping code legible and links underlined.

---

## [0.10.0] - 2026-11-28

Every output is now self-contained: Mermaid diagrams are drawn at build time like PlantUML and math. Every ePub passes the W3C validator that bookstores run on upload.

### Added

- **Mermaid diagrams are rendered at build time** to inline SVG, in the PDF, single-file HTML, site, ePub and Typst outputs. mdPress drives the Chrome it already uses for PDFs, with network access blocked. It runs a vendored copy of Mermaid 11.16.0, byte-identical to the pinned CDN file (a test checks its SRI hash).
  - **Output:** diagrams are sanitized and cached on disk, and identical across builds. A fully rendered book makes no request to jsDelivr. The ePub shows diagrams instead of their source.
  - **Errors:** a diagram Mermaid rejects gets a warning naming the chapter, diagram number and Mermaid's message, and stays a source block. `validate` checks diagrams with the same renderer, so the two always agree, and no longer needs the network.
  - **Without Chrome:** output is as before, except for one note explaining why diagrams were not prerendered: the browser renders them from the CDN, and the ePub shows source.
  - **Cost:** the first diagram in a build costs about a second (starting Chrome), and later ones 5–30 ms each. The single-file HTML grows by about 16 KB per diagram, against the 3.5 MB script readers used to download.

### Fixed

- **ePubs pass epubcheck.** A feature-rich book produced 35 epubcheck errors, each enough for Apple Books, Kobo or Google Play to refuse the upload:
  - **Obsolete presentational HTML is rewritten to CSS.** Authors write `<div align>`, `<img align hspace>`, `<td valign nowrap>`, `<table border cellspacing bgcolor>`, `<center>`, `<font>`, `<tt>`, `<strike>` and `<a name>` all the time. Your own `style` still wins.
  - **Unusable remote content becomes a link.** That covers a remote image that could not be downloaded, and remote `<iframe>`, `<embed>`, `<object>` and non-core media. Remote MP3/AAC/Ogg/Opus/MP4/WebM audio and video stay, and are declared in the manifest.
  - **Links to anchors a chapter does not carry land on the chapter.** The usual case is a chapter's own title heading, which the book's chapter title replaces.
- **Diagnostics ignore Markdown shown inside code.** The ordered-list and GitBook-tag checks judged fenced examples as content. They now skip exactly what goldmark parses as code.
- **`validate` warns about GitBook tags outside code,** which reach the reader as literal text. Only the build reported them, so `validate --strict` passed this manual while a mis-nested fence in the GitBook migration guide had left a `{% hint %}` exposed. That fence is fixed too.
- **The build no longer warns that a SUMMARY label differs from the page heading.** `validate` stopped reporting this in v0.8.3, because a short sidebar label over a longer heading is normal. The build still printed it, 15 times on this manual.
- **The Mermaid bracket check no longer flags ER diagrams or mind maps,** whose cardinality markers (`||--o{`) and shapes (`)cloud(`) are unbalanced by design.

### Changed

- **CI runs epubcheck.** The Linux job pins epubcheck 5.4.0 by SHA-256. `TestEpubcheckConformance` builds a fixture book of everything that used to fail, plus both manuals and the examples, and fails on any epubcheck error or warning. Locally it runs when `epubcheck` is on `PATH` or `EPUBCHECK_JAR` is set.

---

## [0.9.0] - 2026-11-28

A full audit of every package, followed by 110 commits of fixes. Each bug was reproduced against a real build first, and each fix carries a regression test. The release also ships features that were missing: PlantUML rendered at build time, a Typst backend that typesets math and links chapters together, and math in the site and PDF that no longer needs a network.

Some output changes, so this is a minor bump. No `book.yaml` needs editing. Check the items below if you link to heading anchors from outside the book, ship custom dark-mode CSS, or script `mdpress upgrade` or `cache clear`.

### Upgrading

- **Heading ids follow GitHub's slug rules.** `## my_func` is now `#my_func`, not `#myfunc`. `## Foo & Bar` is now `#foo--bar`. Links that GitHub or GitBook generated now land; external links to the old ids of headings containing `_` or punctuation need updating. Duplicate headings still get `-2`, `-3`, …
- **Glossary terms match with case rules.** A term with capitals inside it, or written all in capitals (`API`, `IT`), matches only as written, so "it" is no longer linked to the term "IT". Other terms match their lower-case and capitalized forms. Terms with symbols (`C++`, `C#`, `.NET`) now match. Colliding anchors (`C++` and `C`) get distinct ids.
- **Dark mode is `html[data-theme="dark"]` in every output.** The site and the single-file HTML both use it. `html.dark` is still set as a deprecated alias, so existing custom CSS keeps working.
- **`mdpress cache clear` deletes only what mdpress owns.** It used to `rm -rf` whatever `--cache-dir` or `MDPRESS_CACHE_DIR` pointed at (`--cache-dir .` deleted the project). It now removes only mdpress's own subdirectories, and refuses a directory that holds anything else unless the directory carries mdpress's `CACHEDIR.TAG`. New cache roots get that tag automatically.
- **`mdpress upgrade` defers to package managers.** It now detects deb/rpm/apk installs and the container image, as it already did for Homebrew and `go install`, and prints the right command instead of overwriting a file the package manager owns (`--force` overrides). A symlinked install now has its target replaced instead of the link.
- **`mdpress serve` answers only to known host names.** This blocks DNS-rebinding attacks. Requests for any name other than loopback names and the `--host` address get `403`. To reach the preview through a tunnel or reverse proxy, pass `--allowed-host <name>`.
- **A multi-language build lands on the site.** When a site and the single-file HTML are built together, the language landing page now points at the site.
- **Front matter must be YAML.** A chapter that opens with a `---` thematic break no longer loses everything up to the next `---`. A leading block counts as front matter only when it parses as a YAML mapping.

### Security

- **Remote SVGs can no longer run script in the published book.** A downloaded SVG containing CJK text was inlined into the page as raw markup, so its `<script>` and `onload=` ran in the site and the single-file HTML, and in Chrome while it printed the PDF. Remote SVGs are never inlined now. Local SVGs pass through a new parser-based allowlist sanitizer (fuzz-tested), which PlantUML output also uses.
- **The dev server checks the `Host` header.** WebSocket upgrades were already origin-checked, but a page whose domain re-resolved to 127.0.0.1 could read the preview over plain HTTP. Every request is now held to the allowlist above, and the same check guards the PDF generator's temporary local server.
- **Signed upgrades.** When `cosign` is on `PATH`, `mdpress upgrade` verifies the release's keyless signature on `checksums.txt` against the release workflow's identity, and a bad signature stops the upgrade. Without cosign it prints the command to verify by hand.
- **Math and diagrams in the PDF no longer depend on an unchecked CDN.** The PDF loaded KaTeX and auto-render from jsDelivr with no integrity check. Math is now typeset at build time, and Mermaid carries an SRI hash.
- **`gorilla/websocket` moved past GO-2026-6278.** The advisory turned the weekly `govulncheck` job red. mdpress only uses the server side, so it was not exploitable.

### Added

- **PlantUML is rendered at build time, privately by default.** Diagrams are drawn by a local `plantuml` or `plantuml.jar` (set `plantuml.jar` or `PLANTUML_JAR`) and inlined as sanitized SVG in the PDF, single-file HTML, site, ePub and Typst outputs. PlantUML runs in `SANDBOX` mode with a per-diagram timeout, at most four processes at once, and an on-disk cache. Diagram source goes to a server only when `plantuml.server` is set. Without a renderer the blocks stay as code, with one warning per book that explains how to install one. `doctor` and `validate` say which renderer will be used.
- **Typst typesets math natively.** LaTeX is converted to Typst math by a new offline converter. It covers fractions, roots, scripts, big operators with limits, `\left…\right`, font styles, accents, braces, `\color`, and the matrix, cases and align families. Anything unsupported falls back to its LaTeX source with one warning, and never breaks the compile.
- **Typst resolves links.** Every heading gets the same id as in the HTML outputs, namespaced per chapter. `#frag`, `other.md` and `other.md#frag` become working PDF links.
- **Typst renders raw HTML.** `<img>`, `<br>`, `<sub>`, `<sup>`, `<kbd>`, `<a>` and inline formatting are now rendered.
- **`serve --allowed-host`.** See Upgrading.
- **Persistent plugins.** A plugin that advertises `"persistent": true` in `--mdpress-info` is started once per build and answers one JSON request per line, instead of one process per hook per chapter. Existing plugins run exactly as before. `doctor` shows the mode.
- **The single-file HTML speaks the book's language.** Its interface is translated into en/zh/ja/ko/fr like the site, and it gains a skip link and labelled landmarks. Both outputs now draw their wording from one table in `internal/i18n`.

### Fixed

- **Typst output keeps all of its text.** The converter only escaped six characters. `src/*.go` opened a comment that silently swallowed the rest of the book, `a // b` printed "a", `~/.bashrc` lost its tilde, and a lone `]` failed the build. It now converts from goldmark's syntax tree with complete escaping, and also handles tables, footnotes, setext headings, `~~~` fences and CJK line wrapping.
- **Typst builds are safer.** A failed compile used to delete the previous PDF; it now compiles to a temporary file. Remote images are downloaded, where they used to fail the build. A timeout names `output.pdf_timeout`. The title is no longer printed twice as chapter 1, and the contents heading follows the book's language.
- **Cross-chapter links in the single-file HTML and PDF reach the right chapter.** `[x](part2/README.md#overview)` jumped to the first chapter's "Overview". Every id is now namespaced, footnotes included, so two chapters' `[^1]` no longer collide.
- **`serve` previews what `build` publishes.** Build, serve and validate each resolved the project and read chapters on their own, and had drifted apart:
  - `serve` had no glossary page, so every term link in the preview was dead.
  - `serve --subdir` was ignored for local folders.
  - `validate` reported anchors that the build did produce: in CR-line-ending files, and in headings using `{{ book.version }}`.
  All three now share one project resolver and one chapter loader.
- **Math.**
  - `` `kill $$` `` inside inline code no longer becomes a formula.
  - Prices like `$5/$10` follow Pandoc's dollar rules and stay text.
  - A formula in an image's alt text no longer breaks the tag.
  - Variables and math inside indented code blocks are left alone.
- **Glossary links stay out of formulas, scripts and styles.**
- **Cross-references.** Numbering after a repeated heading no longer shifts. `{{ref:简介}}` and other Unicode ids resolve, and unresolved ones are reported. Placeholders shown inside code samples are left alone.
- **`SUMMARY.md` follows CommonMark.** Links with `#anchors`, `%20`, `<paths with spaces>` or titles used to stop the build with "missing file". `book.json`'s `root` and `structure.summary` are honored by `build` and `migrate`, and a custom glossary path is no longer overwritten.
- **ePub manifests declare what chapters contain.** Chapters with MathML, inline SVG or scripts now declare `mathml`, `svg` or `scripted`, which epubcheck requires (OPF-014). Callouts and diagrams are styled.
- **Site search highlighting no longer garbles entities.** A query such as "amp" turned `&amp;` into literal `&<mark>amp</mark>;`. Single-file HTML search now names the nearest heading above a match, not the chapter top.
- **Site URLs.** `canonical`, `og:url` and the sitemap share one RFC 3986-encoded URL. Sitemap `lastmod` is the source file's date, and both it and the ePub timestamp honor `SOURCE_DATE_EPOCH` for reproducible builds.
- **The preview rebuilds after a chapter directory is moved or deleted, or after `book.json` changes.** A directory change followed by a CSS edit now reloads the page instead of only swapping CSS.
- **Remote images work behind a local proxy.** With `HTTPS_PROXY=http://127.0.0.1:7890`, a common setup, the SSRF guard used to reject the proxy itself, so every remote image silently stayed a link. Downloads now stop on Ctrl+C. Only transient errors are retried, with backoff and with `Retry-After` honored.
- **Long lines.** A line over 64 KiB (such as an inline data URI) used to fail `validate` and silently switch off the build's unresolved-link warnings.
- **Interrupts.** After Ctrl+C, the formats that already finished are kept and listed, and only partly written files are removed.
- **Assorted fixes.**
  - The Mermaid sanitizer no longer deletes diagram text such as `= true`.
  - A repeated chapter title no longer adds a stray sidebar entry pointing at another chapter.
  - Link rewriting leaves code samples alone and keeps authors' link titles.
  - The PDF metadata scanner reads hex strings inside dictionaries.
  - Plugin output over 10 MB is reported as such instead of as a JSON parse error.
  - `cache info` and `doctor` no longer create the cache directory.

### Performance

- **Glossary linking: 6.8 s to 8 ms** per 270 KB chapter with 300 terms. It now makes one pass with a first-rune index, instead of rescanning the chapter once per term.
- **The chapter pipeline runs once for every format.** `--format pdf,html` used to parse, process images and fire plugin hooks twice. The chapter stage is about 2× faster.
- **PDFs with images: 77.8 s / 3.8 GB to 1.2 s / 312 MB** on a 100-chapter book referencing 20 large PNGs. Chrome now reads local images from the generator's server instead of base64 copies in the HTML. Multi-language builds share one Chrome. The table-of-contents second print pass is skipped when page numbers have not moved since the last build.
- **`serve` rebuilds on an image-heavy book: 21.9 s to under 0.8 s.** The preview keeps images as files, and renders the single-file HTML after the reload instead of before it.
- **Smaller outputs.**
  - The site search index is 55% smaller (527 KB to 240 KB for this manual); heading records now point into their page's text.
  - Books with math ship only the KaTeX fonts their formulas use: ePub −40%, single-file HTML −31% on a sample book.
  - The site renders math at build time and ships KaTeX with the book, so formulas need no CDN and pages no longer reflow as they load.
- **Mermaid offline: 15 s to 1 s per PDF pass** when the CDN is unreachable.
- **Smaller speedups.** Math placeholder restore (3,000 formulas): 121 ms to 0.24 ms. GFM alerts: 365 ms to 4.5 ms. `book.yaml` is parsed once instead of three times. One Markdown parser is shared by all chapter workers.

### Changed

- **Front-end code lives in real files.** The site, single-file HTML and PDF templates, about 6,000 lines of CSS, JS and HTML, moved from Go string literals into embedded files. Shared callout styles and page helpers are written once in `internal/webassets`, and unreachable CSS and JS are gone. Output was verified identical with computed-style and rasterized-page diffs.
- **`cmd/build_run.go` is split up** (1,702 to 819 lines), and `executeValidate` and `executeBuildForConfig` are broken into named steps.
- **CI runs real PlantUML.** The Linux job installs Graphviz and a SHA-256-pinned `plantuml.jar`, and proves that diagrams, including the C4 library under `SANDBOX`, render.
- **The manual's version follows releases.** It printed "0.7.9" on its title page. `make bump` now updates it, and the version-consistency test covers it.
- **Removed dead code:** the unused `output.Registry`, `HTMLGenerator` and the unwired PlantUML plugin, which defaulted to sending diagrams to plantuml.com.

---

## [0.8.5] - 2026-11-23

### Fixed

- Use the same ideographic reading width for prose and headings on Chinese, Japanese, and Korean sites. Tables, code blocks, and figures can still use the full column.

### Changed

- Update the Chrome DevTools Protocol dependency to cdproto v0.160.6.

---

## [0.8.4] - 2026-11-23

A dependency release: the Chrome driver moves to chromedp 0.24, and three routine updates land with it.

### Changed

- Dependencies: chromedp 0.16.0 → 0.24.0 and cdproto to v0.160.1. The PDF printer and the Mermaid validator move to the new generic action API and typed protocol commands; the PDF of a sample book is page-for-page and text-for-text identical to the one built before the upgrade.
- Dependencies: goldmark 1.8.5 → 1.8.7, `golang.org/x/net` 0.62.0 → 0.63.0, pflag 1.0.10 → 1.1.0.

---

## [0.8.3] - 2026-11-23

A follow-up audit fanned twelve expert lenses across the tree and adversarially verified every finding against a real build; these are the confirmed fixes. The release also brings inline math in line with GitBook and clears every reachable vulnerability.

### Security

- **`golang.org/x/net` moved from 0.58.0 to 0.62.0, and the Go toolchain from 1.26.7 to 1.26.11.** `govulncheck` had failed on every run since 2026-10-26: GO-2026-6860, a quadratic-complexity text-node coalescing bug in `x/net/html`, is reached through the ePub writer's `html.ParseFragment`. The pinned 1.26.7 toolchain also carried 14 reachable standard-library vulnerabilities fixed in later 1.26 patch releases, and the Docker builder image (which ignores the `toolchain` line) was still on 1.26.3; both now build with 1.26.11. `govulncheck` reports no vulnerabilities
- **The pinned Go toolchain moved from 1.26.3 to 1.26.7.** `govulncheck` — newly wired into CI — reports seven standard-library vulnerabilities in 1.26.3 that mdPress actually reaches, including an unbounded recursion in `encoding/asn1` reached from the dev server and the `golang.org/x/net/idna` Punycode issue reached from remote-image downloads. The `toolchain` directive selects that release for anyone building from source or via `go install`, regardless of the Go installed locally. No reachable vulnerabilities remain after the bump
- **CI now fails on a known vulnerability and on a coverage regression.** A `govulncheck` job runs on every push and pull request plus a weekly schedule, so an advisory disclosed after the last commit still surfaces; coverage is enforced through `codecov.yml` against a pull request's base commit, replacing an 80% threshold that lived in a script no workflow ever invoked
- **Every GitHub Action is pinned to a commit SHA.** Floating tags are mutable, and the release job's token carries `contents:write`, `packages:write`, an OIDC identity and a cross-repo PAT

### Performance

- **Site builds are roughly 16x faster on books with images, and the `serve` writing loop follows.** Profiling a 200-chapter book sharing one 315 KB banner found two thirds of the build doing the same work twice over strings the size of the images themselves: the asset extractor re-ran its pattern over every match (a match being an entire base64 image), and the search index stripped tags from the pre-extraction HTML although the extracted content was already at hand. Removing that left one regexp accounting for 81% of what remained — it walked each base64 payload a byte at a time, decoding every byte as a rune though base64 is ASCII — so the data-URI scan is now a literal search. End to end on that book: site build 6.54s → 0.4s, and the `serve` save-to-reload loop 8.10s → 1.51s. Output is byte-identical throughout, search index included
- **Books with images no longer consume memory in proportion to (images x references).** The site and ePub both publish images as files, but the pipeline handed them every image base64-encoded into the chapter HTML, which each then decoded straight back out to disk — a round trip whose effect on the output is nil. base64 is 4/3 the size and every reference carried its own copy, so a 200-chapter book sharing 4.4 MB of images held 1.16 GB of encoded image data at once and peaked at **5.38 GB**, against 32 MB for the same book without images. Local images now stay as authored paths whenever portable HTML — the one format that genuinely needs the bytes inlined — is not requested. Peak memory on that book fell to **38 MB** and the site build to 0.52s. Site output is byte-identical; the ePub is equivalent, with asset names now derived from the original filenames

### Fixed
- **An escaped dollar stays a dollar.** `\$` neither opens nor closes inline math, so a price written as `\$8/\$40` renders as "$8/$40" instead of being paired into a formula that KaTeX rejected, leaving a red parse error and a stray backslash in the PDF, site and ePub
- **KaTeX renders only the formulas the Markdown stage marked.** The PDF and site pages ran KaTeX auto-render over whole chapters, so any two literal dollars in prose, including an unescaped one restored from `\$`, were paired into a formula: "$8/$40" printed as math "8/" followed by "40". Auto-render now runs on the `.math` spans only
- **`$$...$$` inside a sentence renders inline, as it does on GitBook.** GitBook does not recognize single-dollar delimiters, so books written for it use `$$` for inline math too, and GitBook draws a `$$` that shares its line with other text inside that text. mdPress made every `$$` a display formula, so "rate is $$10^{-7}$$ per day" came out of the PDF, site and ePub as three paragraphs. A `$$...$$` is now display math only when it stands on its own line (single-line, or opened and closed by `$$` lines, blockquote markers allowed); anything sharing a line with text, a list marker or a table cell is inline. Display formulas are unchanged
- **ePub math renders with no network and no JavaScript.** Formulas were drawn by KaTeX's scripts, stylesheet and fonts fetched from jsDelivr when the reader opened the book, so every equation needed the reader to be online — something an EPUB has no business assuming, and EPUB 3.3 does not permit it, since a publication is meant to carry its resources. It also meant formulas only ever appeared in the minority of reading systems that execute scripts. mdPress now typesets the math during the build, running the vendored KaTeX in a JavaScript interpreter, and packages only the stylesheet and fonts the finished markup is drawn with (MIT license included, and nothing at all in a book without formulas). The math chapter's manifest entry no longer declares `scripted` or `remote-resources` — the book contains neither. A book with five formulas went from 350 KB to 275 KB. Verified in headless Chrome with scripting switched off and all external DNS blackholed, against a canary page proving scripts really were disabled: every formula renders and is laid out, with its MathML twin present for assistive technology. A malformed formula is reported as a build warning naming the chapter and the formula, and still ships KaTeX's own error marker rather than failing the build
- **The portable HTML build stopped needing a CDN for math.** The single-file `html` format inlines images, styles and scripts so it can be mailed around, yet it fetched KaTeX at view time — so the one format whose entire point is being self-contained showed raw LaTeX source to anyone reading it offline. Formulas are now typeset during the build and the KaTeX stylesheet is embedded with its fonts as data URIs. A book with formulas grows from 87 KB to 458 KB; a book without them got 2 KB *smaller*, having shed the CDN loader it never needed. Verified by opening the built file over `file://` in headless Chrome with all external DNS blackholed. Mermaid stays on the CDN deliberately: at 3.4 MB minified, inlining it would burden every portable file, including the majority that contain no diagram — diagrams still degrade to their source with the existing notice, which the documentation now says plainly
- **`validate` stopped second-guessing sidebar labels, and CI now validates the manual.** The "Title mismatch" warning fired 29 times on the project's own manual — every hit a deliberate short sidebar label over a longer page heading, a shape GitBook explicitly supports — drowning the checks that catch real breakage. It is gone, and with the noise removed both manuals now run through `mdpress validate --strict` on every CI push
- **Ctrl+C exits with the conventional interrupt status.** Canceling a build reported exit code 1 — indistinguishable from a genuine failure in scripts and CI — and printed the cancellation as an error; an interrupted run now says "Interrupted." and exits 130 (128+SIGINT), matching what the second-press path already did
- **The site UI speaks Korean and French, and warns when it can't speak the book's language.** A ko or fr book shipped "Type to search…", "Next" and every other interface label in English with no signal; both languages are fully translated now, and a book in any still-uncovered language gets one build-time warning instead of silence
- **The quickstart scaffold's subtitle and description stopped repeating each other.** "A sample book created with mdpress" next to "A sample book generated by mdpress quickstart" rendered as a stutter on the landing page; the two fields now demonstrate their distinct purposes
- **`# Summary` no longer becomes a part heading.** SUMMARY.md's conventional self-title (and localized equivalents like 目录) was captured the same way as `## Part I`, stamping "Summary" over the first group of chapters in the sidebar, the ePub navigation and the PDF contents; the self-title is now ignored while mdBook-style `# Part One` h1 labels still group
- **Printed site pages underline their links again.** Print forces every color to black, so the underline is the only marker a link gets on paper — and the print rule's bare `a` selector lost to the screen stylesheet's `text-decoration: none`, leaving printed links indistinguishable from body text. (The print rule's blue link color was dead for the same reason and is gone)
- **Books that declare no version no longer claim "Version 1.0.0".** The default config pre-filled a version, so every zero-config book printed a fabricated 1.0.0 on its PDF cover, ePub title page and HTML metadata; the line is simply omitted now, while a declared version — or one derived from the project's git tag — still renders
- **Raw GitBook tags in a chapter now trigger a build warning.** A book built straight from a GitBook source ships `{% hint %}`, `{% tabs %}` and friends to the reader as literal text with a green build; each surviving tag now surfaces as a document diagnostic pointing at `mdpress migrate` — one warning per block, and fenced or inline-code examples of the syntax stay silent
- **A misspelled `code_theme` fails fast with a suggestion.** An unrecognized highlighting style silently fell back to the default, so `code_theme: monokia` looked like the setting did nothing; validation now checks the chroma style registry and answers `did you mean "monokai"?` (the legacy `default` value stays accepted)
- **The code copy button works for keyboard users and survives a refused clipboard.** The button was revealed only on hover, so tabbing onto it focused an invisible control — keyboard focus now shows it with a visible outline. And when the clipboard API rejects (permissions policy, unfocused document), the click fell into an empty catch and did nothing; it now retries through the legacy copy path, exercised in the browser test by forcing the rejection
- **Wide tables scroll sideways on a phone instead of shredding their contents.** Table cells carried `word-break: break-word`, so a table wider than a phone screen crushed its columns and broke identifiers character by character. Tables now sit in a horizontal scroll container — long tokens stay whole, the page itself never overflows, and hyphenated flags still wrap at their natural break points
- **The sidebar scrolls the current chapter into view on first load.** Opening a deep page directly left the sidebar at the top with the highlighted chapter screens below the fold — the positioning pass could run before the stylesheet applied, so it measured unstyled layout; in-site navigation always positioned correctly. The active item is now brought into view once layout settles, verified in headless Chrome against a deliberately slow stylesheet
- **The ePub navigation and the printed PDF contents keep SUMMARY part headings.** `## Part` lines grouped the site sidebar into sections while the ePub `nav.xhtml` and the PDF contents flattened the same book into one undifferentiated list; both now render each part as an unlinked group heading with its chapters nested beneath — all eight of the manual's parts verified in both formats
- **`mdpress serve` previews the multi-language site that `build` ships.** A `LANGS.md` project served as one auto-discovered book — both languages mixed into a single flat sidebar, the folder name as the title, no language switcher — while the identical directory built correctly. The preview now runs the same per-language build, landing page, and switcher pipeline, on the initial build and on every watch rebuild
- **Escape-to-close-search no longer collapses the sidebar — or bricks the mobile drawer.** The keystroke fell through to the document-level handler, which collapsed the sidebar and persisted that to localStorage; on a phone that persisted flag then pinned the drawer off-screen behind the backdrop with no way out. Verified in real Chrome at both viewports
- **The PDF table of contents packs properly.** A chapter's TOC entry nests all of its sub-entries in one list item, so the keep-together pagination rule ejected whole groups to the next page — a run of two-thirds-empty pages. TOC entries now flow; the English manual's first contents page went from 36 lines to 62 and the document shortened by seven pages
- **Code identifiers are no longer chopped mid-token in PDF and ePub.** The pre blocks carried `word-break: break-all` alongside `overflow-wrap: anywhere`; a 27-character argument name was split in half even though it fit whole on the next line. Only genuinely oversized tokens break now
- **GFM alerts emit balanced paragraph tags.** The `[!TYPE]` pattern consumed the first body paragraph's opening `<p>` and never restored it, so every alert shipped its first paragraph as bare text with an orphaned `</p>` — and an empty `<p></p>` in the ePub after its sanitizer's repair
- **`chapters:` accepts bare file paths.** `- intro.md` — the shape mkdocs users try first — failed with a leaked Go type name per entry and a hint blaming YAML syntax that was valid; it now reads as `{file: intro.md}` and mixes freely with the mapping form
- **Misplaced config keys are pointed at their nested home.** A GitBook-shaped top-level `title:` was met with `did you mean "style"?`; it now suggests `book.title` (likewise author/language/description), while genuine sibling typos keep the edit-distance hint
- **`mdpress serve` narrates the editing session.** Successful rebuilds were terminal-silent and failures printed one raw key=value log line; the watcher now prints `↻ a.md changed — rebuilt in 11ms`, a one-line human failure notice, and `✓ Server stopped` on Ctrl+C. The in-browser error banner also pins its own text color, so a theme's code-block styles can no longer render the error detail near-black on dark red
- **A plugin that hangs while mdPress asks what it supports no longer freezes the build.** Capability discovery runs the plugin twice before any hook does, each with a documented 5-second cap, but neither call bounded anything: killing the plugin does not close an output pipe a process it left behind still holds, and the wait blocks on that pipe. A plugin sleeping in `--mdpress-hooks` held a build for over six minutes without finishing. The same plugin now builds in 169s — five hook phases, each bounded at its own 30 seconds and each reporting which phase gave up
- **The language switcher works on nested pages of a multi-language site.** Its links are relative, but one banner — rendered for the site root — was injected into every page, so from any page in a subdirectory it pointed a level too high. On mdPress's own manual that left 28 of 31 pages in each language with a dead link to the other language and a dead "All languages" link; only the top-level pages worked. Internal dead links on the shipped manual went from 28 to 0 in both languages
- **`build --format site -o <dir>` removes pages for chapters you deleted.** The output directory was never replaced when it doubled as the base output path, so a chapter dropped from `book.yaml` kept its published page at the old URL indefinitely — still reachable, still indexed, still showing deleted content. The default `_book/` output was unaffected. Building in place is now chosen when another format genuinely shares the directory, rather than whenever the paths happen to coincide; the guard that refuses to replace a directory holding your own files is unchanged
- **An ePub packages an image whose file name contains a space.** goldmark percent-encodes image destinations, so `![x](my pic.png)` arrives as `my%20pic.png`; the ePub asset collector resolved that literally, missed the file, and left the image out of the book while the build reported success

- **`mdpress build --format typst` no longer fails to compile on an escaped dollar.** The prose escaper handled `$ # @ < >` and backticks but not the backslash, so the spec-valid CommonMark escape `\$` (the standard way to write a literal dollar) became `\\$` — Typst read that as a literal backslash plus an unclosed math delimiter and aborted the entire document with `error: unclosed delimiter`. A backslash before a backtick broke the same way. Backslashes are now escaped first, so `\$` compiles cleanly; the same source already built via `--format pdf`
- **A declared `author` survives the standard GitBook layout.** In a `book.json` + `SUMMARY.md` project the README/git-inferred author overwrote the `author` a user wrote in `book.json`, so the cover and metadata showed the GitHub org or username instead — the same defaults-as-unset bug already fixed for `version` and `language`, which `author` had been missed by. The override is now guarded the same way
- **`mdpress migrate` no longer aborts on a `book.json` whose `author` is an array.** GitBook permits `author` to be a string or an array of strings (mdpress's own build loader accepts both); migrate decoded it as a plain string, so the array form failed `json.Unmarshal` and the whole migration bailed out before writing `book.yaml`. It now accepts both and joins multiple authors
- **A Typst thematic break renders as a rule, not an em dash.** A Markdown `---`/`***`/`___` divider was emitted to Typst verbatim, where smart-punctuation turned `---` into a stray em-dash paragraph; it now emits an explicit `#line(length: 100%)`
- **Math in a heading no longer leaks a placeholder into navigation.** The math preprocessor tokenizes `$…$`/`$$…$$` before parsing and restored the tokens only in the rendered HTML, so a heading like `## Energy $E=mc^2$ formula` showed the raw `MDPMATHINLINE000000` token in every table of contents and sidebar and slugged its anchor id to `…mdpmathinline000000…` (which also shifted with edit order). The heading text now shows the formula source (`Energy $E=mc^2$ formula`) and the id is a stable `energy-emc2-formula`; the body formula still renders as before
- **A configured ePub cover background that is a named or `rgb()` color picks legible ink.** The ePub cover/title-page luminance check understood only `#hex` and treated every other value as dark, so `cover.background: white` (or `ivory`, or `rgb(255,255,255)`) rendered near-white title text on a near-white cover — effectively invisible. The luminance heuristic (shared now with the PDF cover) classifies named and `rgb()`/`rgba()` colors too
- **The primary PDF and standalone HTML are written atomically.** They wrote straight to the final path with `os.WriteFile`, which truncates the destination first, so a failed write on a full volume (ENOSPC, quota, an NFS error) could leave a truncated or empty file where a previously good artifact used to be. Both now write to a temp file and rename it into place, matching every other output path
- **`mdpress build --format typst` no longer fails on an escaped `*` or `_`.** The backslash escaping added earlier in this cycle fixed `\$` but broke the other CommonMark escapes: `\*` and `\_` became a literal backslash followed by an unclosed emphasis marker, aborting the whole document with `error: unclosed delimiter`. A backslash is now handled together with the character it escapes — a valid CommonMark escape is also a valid Typst escape, so the pair passes through untouched, while a backslash that escapes nothing (`C:\Users\alice`) is still doubled. An escaped backtick no longer splits a code span either
- **A page margin mdpress cannot use is reported instead of ignored.** `output.margin_top: banana` built successfully with no warning while `mdpress config show` still echoed the value back, so the setting looked applied; the safe style.margin fallback is now announced, naming the key and the accepted forms. Margins larger than the page failed with Chrome's bare `content area is empty (-32602)`, which named neither the setting nor the arithmetic; that now reads `page margins leave no room for content: left+right = 1019mm … on a 210 x 297mm page (check output.margin_* and style.margin)`
- **A glossary term is no longer linked inside code or headings.** A book whose `GLOSSARY.md` defines a term that also appears in a code sample had an `<a>` spliced into that sample — `<pre><code><a href="#glossary-api">API</a> in fence</code></pre>` — changing the very text the page exists to display; the same happened in inline code spans and in headings, whose rendered text then disagreed with the table-of-contents entry derived from them. Prose, CJK and multi-word terms link exactly as before
- **Math is no longer rendered inside an indented code block.** The preprocessor only knew about fenced blocks, so `$x_1$` on a 4-space-indented line became a KaTeX span inside `<pre><code>`. The decision now happens after the Markdown is parsed, so an indented *list continuation* — which is a paragraph, not code — keeps rendering its math
- **An ePub chapter that keeps a remote image declares `remote-resources`.** When a remote image cannot be downloaded the build degrades by keeping the original `<img src="https://…">`, but the OPF manifest only declared the property for chapters that also contained math, so epubcheck rejected the book with OPF-014 after mdpress reported it built
- **The Chrome diagnostic buffer is race-safe.** chromedp forwards the browser's output into it from a goroutine that outlives the read on the error path, an unsynchronized `bytes.Buffer` access the race detector flags

### Changed
- **The site reads at screen size with a book's measure.** Body text inherited the theme's print points (11pt → 14.7px on screen) while the content column stretched paragraphs to ~158 characters per line on large viewports. Point-valued theme sizes are now rescaled for the site anchored at 11pt→16px (an explicit `style.font_size` passes through verbatim; the PDF keeps its points), and prose holds a ~76ch measure while tables, code blocks and figures keep the full column width
- **Warnings and errors speak the terminal UI's own language.** The default logger printed slog's machine format — timestamp, level, quoted key=value pairs — spliced into the middle of a pending `[2/5] …` progress line. They now render as styled one-liners (`⚠ intro.md: link target is outside the build graph: ./nothere.md`), the interrupted step line is reprinted whole, and `--verbose` keeps the machine format for debugging mdPress itself
- **`mdpress migrate` converts GitBook `{% hint %}` blocks to styled callouts.** They became plain `> **INFO:**` blockquotes before, discarding the styling mdPress's own GFM alerts would have kept; the four GitBook styles now map onto NOTE/TIP/WARNING/CAUTION, with unknown styles falling back to NOTE. The manual documents callouts in both languages
- **The CLI's flag ergonomics were rounded out.** A misspelled `--format` value now gets a `did you mean "pdf"?` suggestion through the same helper as config-key hints; `--quiet` and `--verbose` are mutually exclusive instead of quiet silently winning; and the `--format` help documents that `all` expands to pdf,html,site,epub with typst explicit
- **Site pages carry social-share card metadata.** A link shared into Slack, X or a chat app used to render a bare text preview; pages now emit `og:site_name`, `twitter:card`, and — when the logo can be resolved to an absolute URL (a full-URL logo, or a copied one addressable through `output.site_url`) — `og:image`. With no absolute image available the tag is omitted rather than emitted broken

- **The generated site localizes its accessibility labels.** The skip link and the `aria-label`s a screen reader announces for the first controls a keyboard user reaches (navigation toggle, breadcrumb, page navigation) were hardcoded English even on a fully translated `zh`/`ja` site; they now track `book.language` through the existing UI-string table
- **The release workflow defaults its token to read-only.** The top-level `GITHUB_TOKEN` granted `contents: write` + `packages: write` to every job, including the read-only preflight; it now defaults to `contents: read` and each publishing job (goreleaser, docker) elevates its own scope

### Documentation

- Corrected four documentation-vs-implementation drifts (in both the English and Chinese copies): `doctor` honors `--config` (it was listed as ignoring it); the PDF `output.margin_*` keys inherit `style.margin` rather than having fixed `15mm`/`20mm` defaults; the `doctor` PlantUML check output description (a phantom "not needed" console line and non-existent report fields); and the `static/` note, which listed `.nojekyll` and `robots.txt` as files mdPress "does not generate" when it generates both by default

---

## [0.8.2] - 2026-07-24

A follow-up audit swept the whole tool a third time — brute-forcing every `book.yaml` key against real output, mutation-checking the migration guide against the binary, and inspecting real PDFs/ePubs/sites byte for byte. It found two things that broke a user's own files or install, and a long tail of settings and documented behaviors that quietly did nothing. Everything below was reproduced against a real build before it was fixed.

### Upgrading

- **`mdpress upgrade` works on Linux again.** It preferred the raw-package asset over the archive, so it downloaded `…_linux_amd64.apk` instead of `…_linux_amd64.tar.gz`, printed `✓ Checksum verified`, and then failed with `new binary verification failed (backup restored)` — the upgrade has been impossible on Linux since v0.7.12. It now selects the archive, and refuses outright to install a payload that is not a native executable for the target platform
- **Per-page CSS/JS moved into shared files.** A site inlined the same ~105 KB of CSS and JS into every page; it is now emitted once under `_book/assets/` and linked, so a page dropped from ~110 KB to ~9 KB. If you publish a subset of `_book/`, include the `assets/` directory
- **The runtime cache moved out of the shared system temp directory** to a per-user location, so a second local user can no longer pre-create or tamper with it. An old `…/mdpress-cache` under the system temp dir is now stale and can be deleted

### Fixed

- **`mdpress build --format site -o X` no longer deletes the sibling directory `X.old`.** The atomic swap used `<output>.old` as its own scratch name and removed it up front — exactly the name people give a manual backup of the previous release. `serve` was worse: the deletion ran before the safety check, so it destroyed the backup and then refused to run. The staging area now lives inside a directory mdpress owns
- **PDF table of contents shows the right page for repeated headings.** Heading slugs were minted per chapter, so when two chapters both contained `## Overview` the printed contents gave the second one the first one's page number, and its link went there too — the PDF disagreed with its own bookmarks. On mdPress's own manual, 30 entries pointed at the wrong page. The standalone-HTML anchor-namespacing added in the previous release now covers the PDF too
- **A chapter body with lone-CR (classic Mac) line endings is no longer lost.** The whole body vanished with no warning and the build reported success
- **Chapter links with a space or a query string in the path resolve.** `[x](My Chapter.md)` and `[x](page.md?foo=1)` shipped as dead `.md` hrefs on the site
- **Image paths containing `%20` resolve** instead of reporting "file not found" for a file that exists; an image that exists but cannot be embedded is now reported instead of silently left broken in the "self-contained" HTML
- **Ctrl+C interrupts PDF generation.** A build spent the entire 40–90 s Chrome render ignoring SIGINT — repeated Ctrl+C and even SIGTERM did nothing, and it ran to completion leaving a finished-looking artifact. Time-to-exit after Ctrl+C went from ~55 s (unkillable) to 0.1 s; a second Ctrl+C now exits immediately with code 130, and neither path leaves an orphaned Chrome process
- **The header and footer no longer print on top of a full-bleed cover page.** Chrome draws them on every page from the print parameters, where no CSS or `@page` rule can reach page one; mdPress now removes that one running head from the cover while leaving every other page, the outline, named destinations and the tagged structure tree intact
- **ePub keeps its table of contents.** A book whose chapters nested under an empty parent produced a one-item ToC; a chapter titled "Cover", "Nav" or "Glossary" overwrote the generated navigation or cover with a second ZIP entry of the same name; one unreachable remote image aborted the whole build where every other format warns and continues; heading and footnote ids that are not legal XML IDs are now sanitized
- **The glossary is published on sites.** `GLOSSARY.md` terms linked to `#glossary-<term>`, but the site format never emitted the glossary page, so every one of those links was dead
- **PDF honors more of the theme and config.** A theme's `page_size`/`margins` reached nothing (an `A5` theme still produced A4); `style.code_theme` rendered the same palette for every value; `style.font_family` was discarded in PDF output; `output.cover: false` doubled every page margin; a blown `output.pdf_timeout` failed with a bare "context canceled" that never named the setting
- **Settings the user actually wrote are honored instead of guessed from their value.** The recurring defaults-as-sentinel defect, found five more times: a language directory's `language:` (so `zh/` built an English UI), `book.json`'s `language` and `version`, and `--config book.yaml <src>` silently building a different book than `--config ./book.yaml <src>`. Config loading now tracks which keys were present in the user's YAML rather than comparing values against their own defaults
- **Chrome is found on Windows.** The executable search list was Unix-only with `/Applications` as its sole filesystem fallback, so PDF — the flagship format, and part of `--format all` — could never work on a stock Windows install. The standard Windows install locations for Chrome and Edge are now searched
- **`validate --strict` fails on an empty chapter** that the build then drops, instead of reporting "all checks passed"; the documented plugin timeout now bounds a hook even when the plugin leaves a child process behind; the parsed-chapter cache has a size cap (`serve` on a 20 MB chapter had grown it 24 MB per save); and a build whose formats do not include `site` no longer prints a bogus warning about a site directory it will never create
- **Site fixes.** Chapters nested three or more levels deep were generated but never linked from the sidebar; the documented quoted-phrase search returned nothing; CJK search matched only contiguous substrings; dark-mode `h5`/`h6` kept the light heading color (1.27:1 contrast); opening a site over `file://` reported "No results" instead of admitting the index could not load
- **Custom heading IDs work.** `## Heading {#custom-id}` was documented in four places but not implemented — the literal braces rendered as heading text and every documented anchor link was dead. The standard Markdown heading-attribute syntax is now parsed, and a custom id shares the same uniqueness handling as derived slugs

A verification pass over the fixes above — mutation-testing the new tests, hunting for damage the merge could have done, and walking the end-to-end journeys — turned up a further round, all reproduced and fixed:

- **`build --format typst` builds a book that documents code, or wraps emphasis across a line.** The Chromium-free Typst backend produced *no output at all* for any book containing a fenced code block (an inner ` ``` ` closed the raw block early) or an inline span that wrapped across a source newline (each half carried an unbalanced delimiter) — mdPress's own manual hit both and could not be built to Typst; it now produces a 214-page PDF
- **ePub glossary term links resolve.** In an ePub each chapter is its own file, but term links pointed at a same-document `#glossary-<term>` anchor that lives only in `glossary.xhtml`, so tapping a highlighted term jumped nowhere — the same repair the site format already had
- **`mdpress migrate` resolves GitBook variables** instead of shipping literal `{{ book.name }}` text in every format; the migration report now says it did
- **The shipped manual passes `mdpress validate`.** Two dead cross-reference links made the project's own docs fail the validate step of its own example GitHub Pages workflow
- **Two regression guards that could not fail were rewritten** to assert the behavior they name — a glossary tag-skipping test that checked an impossible markup shape, and a search test that only grepped the bundled JS source string

### Added

- **`make bump VERSION=x.y.z`** rewrites every file that carries the version (previously nine hand-edited files) and fails loudly on any it cannot update; a consistency test wired into a release preflight job fails the release if they ever drift
- **The release pipeline verifies a published artifact reports its own tag** — it downloads the built archive and package, checks the checksums, installs, and asserts `mdpress version` equals the tag. This closes the hole that shipped `<tag>+dirty` binaries in v0.7.15 and v0.8.0, which CI structurally could not catch

### Changed

- **Documentation matches the binary.** Removed a documented `glossary:` key and a `style.custom_css_file` key that do not exist; corrected `style.custom_css` (a file path, shown holding inline CSS); rewrote the GitBook migration guide's output example, which contained keys mdpress rejects; corrected the header/footer variable list in the FAQ; fixed two stale defaults in the configuration reference and `doctor`'s `-r`/`--report` flag; and documented every feature added in 0.8.0 that the manual never mentioned — `config show`, `cache info`/`clear`, `validate --strict`, `version --json`, `static/`, site branding, `markdown.allow_html`, `variables:` and `section:` — in both languages

---

## [0.8.1] - 2026-07-23

Two defects that v0.8.0's own release run exposed: one in what a published binary calls itself, one only reachable on Windows.

### Fixed

- **A released binary reports the tag it was built from**: `mdpress version` printed `0.8.0+dirty` (and `0.7.15+dirty` before it) because the injected tag was discarded whenever it matched the compiled-in default — which it does on every correctly prepared release — leaving Go's module version, stamped dirty by goreleaser's own `go mod tidy` and `go test` pre-build hooks
- **Zero-config discovery spells chapter paths the same way on every platform**: `config.Discover` wrote `filepath.Rel`'s output straight into `ChapterDef.File`, so on Windows a subdirectory chapter became `guide\README.md` while `init` and every hand-written `book.yaml` spell it `guide/README.md`
- **Three tests now test what they claim on Windows**: the CLI test binary was built without a `.exe` suffix, so every test driving the real CLI failed to exec it, and an image-containment case named `/etc/passwd` as "an absolute path" — true on Unix, merely rooted on Windows

---

## [0.8.0] - 2026-07-23

Continues the post-0.7.14 audit. This wave concentrates on content that was silently lost or silently changed — the class of bug where the build succeeds, the output looks plausible, and the author has nothing to debug with.

Several of those fixes change output paths or defaults, which is why this is a minor bump rather than a patch. Nothing in a `book.yaml` needs editing; what may need editing is a deploy script or a CI recipe.

### Upgrading

- **Multi-language sites now build one tree.** `--output ./dist` previously wrote sibling `dist-en_site/`, `dist-zh_site/` and `dist-index.html`, with per-language directories named after the book title. It now writes `dist/`, `dist/en/`, `dist/zh/` with the switcher at `dist/index.html`. Publish `dist/` and drop any script that collected the siblings
- **`--format site --output ./dist` writes to `./dist`.** It used to append `_site` unless the path already existed — so CI produced `dist_site/` and a second local run produced `dist/`. If your deploy step points at `dist_site/`, point it at `dist/`
- **`mdpress doctor`'s report flag is `-r`/`--report`,** not `-o`. `-o` was the only place in the CLI where it did not mean "output path"

### Fixed

- **Images in a shared directory work again**: `![](../assets/logo.png)` — the normal layout once a book has more than one chapter — was dropped from the site, standalone HTML and PDF. Containment was checked against the chapter's own directory, so any parent-relative path was rejected and the reference passed through untouched: no embed, no copy, no diagnostic. (ePub was the only correct format because it already used the book root.) Traversal outside the project is still refused, and now says so
- **YAML front matter no longer renders as body text**: `title:` and `description:` appeared in the page, the search index and the PDF. The block is stripped and its title/description read; unknown keys are ignored rather than rejected
- **A UTF-8 BOM no longer eats the chapter title**: it stopped the first `# Heading` from being recognized as a heading at all
- **A stray `<h1>` no longer hides the page title**: a chapter containing a second `<h1>` (an appendix, say) had its site page title suppressed entirely, leaving that inner heading as the page's only H1
- **Template variables stay out of code**: `{{ book.title }}` was substituted inside fenced blocks and inline code, so any book documenting a templating syntax corrupted its own examples. Unrecognized variables were also shipped to the reader as literal braces; they are now reported
- **`mdpress migrate` no longer destroys documents**: around an already-fenced block — the normal shape, since that is what GitBook's `{% code title=… %}` is for — it added a second fence, and the extra delimiter opened a new code block that swallowed every remaining paragraph and heading. In place, with no backup. It now passes an already-fenced body through unchanged and writes `<file>.md.bak` first
- **Standalone HTML anchors are unique**: heading ids are minted per chapter, but this format concatenates every chapter into one document, so each `#examples` link resolved to whichever chapter came first. mdPress's own manual had 114 duplicated ids, `notes` appearing twelve times
- **Empty chapters and unclosed code fences are reported**: an empty file produced no page, no navigation entry and no message; an unterminated fence swallows the rest of the chapter into the code block. Both are now build warnings and validate failures
- **`validate` is usable as a CI gate**: it treated every Markdown example inside a ``` block as a real reference, so mdPress's own manual failed with 92 errors, none real. Two genuine bugs were buried under them and are also fixed: mermaid diagram bodies were emitted unescaped (a class diagram's `<<interface>>` was parsed as an HTML tag and swallowed, breaking the architecture diagram in every published format), and the parsed-chapter cache was not keyed on the renderer, so an unchanged chapter kept serving HTML from the previous binary and rendering fixes stayed invisible
- **`--config` is honored**: it was discarded whenever a source directory was also given, so `mdpress build --config release.yaml ./docs` built the wrong book and exited 0. A path that does not exist is now an error instead of a silent fall-through to auto-discovery
- **Unknown `book.yaml` keys are reported** with a "did you mean" suggestion instead of being dropped in silence; `validate` lists them, and stops presenting the placeholder title "Untitled Book" as a passed check
- **Dark-mode callouts are readable**: GFM callouts carried inline light backgrounds that no rule could override
- **`SUMMARY.md` part headings render**: `## Part I` was skipped outright, collapsing a structured book into one flat sidebar. `book.yaml` gains the same grouping via `section:` on a chapter
- **Site search handles multi-word queries**: it ran one substring probe over the whole query, so "plugin hooks" found nothing
- **Standalone HTML progress bar and back-to-top work**: the scroll listener read `window.scrollY`, but the page scrolls inside `#main-content`
- **PDF pagination stops leaving near-blank pages**: `page-break-inside: avoid` was applied to chapters, lists, tables and code blocks — all routinely taller than a page, so the browser pushed each to the next page and left the current one blank. On a fixture of lists, code and tables: 39 pages with 15 near-blank → 34 with 5
- **ePub keeps its hierarchy and highlighting**: the navigation document and NCX were flat, so a book using `sections:` lost its structure in the reader's table of contents; code blocks carried chroma markup with no matching rules; `toc.ncx` declared a constant `dtb:uid` that never matched the OPF identifier
- **Site images ship as files**: they were base64-inlined into every page that referenced them, so a three-page book with one 592 KB screenshot built a 3.5 MB site of 912 KB pages. Now 1.0 MB of 106 KB pages, with the image stored once
- **A failing format no longer hides the successful ones**: a multi-format build aborted on the first failure, so a run that produced a good HTML file and a good site but could not run Typst reported only the Typst error
- **Command-line output**: diagnostics went to stdout at INFO level, interleaving with the step progress mid-line and making `mdpress build > build.log` swallow every warning; `--quiet` printed the full progress despite documenting itself as "only output errors"; `validate --quiet` suppressed the failures too; `mdpress themes lst` printed nothing and exited 0; usage errors had no pointer to `--help`; `--format PDF` was rejected
- **ePub chapters are real XHTML**: they were assembled by regex, so unquoted attributes, unclosed tags and `&nbsp;` produced documents a strict reader rejects. Each packaged document is now parsed before it goes into the archive, and a malformed one fails the build naming the file instead of shipping an unopenable book. Books also get a generated cover image, so they no longer appear as a blank tile in a library
- **PDF table of contents is usable in print**: it had no heading, used each file's own H1 instead of the `book.yaml` chapter title, and carried no page numbers. mdPress now prints once, reads each anchor's page from the PDF's own destination table, and prints again with the numbers filled in
- **Ctrl+C stops a build**: SIGINT was captured and never acted on, so an interrupted build ran to completion, exited 0, and left a finished artifact that looked deliberate
- **Multi-language builds produce one deployable tree**: `--output ./dist` used to write sibling `dist-en_site/`, `dist-zh_site/` and `dist-index.html` with no `dist/` at all; per-language directories were named after the book title, putting spaces and CJK in URL paths; and the switcher was `_mdpress_langs.html`, so a web root served a directory listing. Every spelling of `--output` now resolves to one root with the switcher at its `index.html`. A root `book.yaml` beside `LANGS.md` is allowed and holds shared metadata
- **`--format site --output ./dist` writes to `./dist`**: it appended `_site` unless the path already existed, so a clean CI checkout produced `dist_site/` while a developer's second local run produced `dist/`
- **`output.margin_*` reaches the PDF**: recommended in four places in the manual as the way to fix cramped output, and read by nothing — `@page` was built from `style.margin` alone. On a 120-paragraph fixture, `margin_left: 20mm` and `60mm` both produced 5 pages; they now produce 5 and 8
- **The manual's own header example produces a header**: it was byte-for-byte the built-in default, and the builder decided "the user customized this" by comparing against that default. Switching to the other documented token then printed `{{.Book.Author}}` onto every page
- **Cross-references resolve across the whole book**: a `{{ref:}}` pointing at a later chapter stayed literal in the output while `validate` reported all checks passed
- **`serve` tells the browser when a rebuild failed**: a refresh silently showed stale content, so an edit that broke the build looked like an edit that did nothing. Restarting `serve` now also refreshes open tabs, and unknown URLs return the generated 404 page with a 404 status instead of redirecting to `/`
- **A project theme extends a built-in** instead of replacing it, so a `themes/<name>.yaml` listing a few colors no longer collapses the rest to empty values and 0mm margins
- **PlantUML**: mdPress does not render it — the package is not linked into the binary — but the manual advertised automatic rendering and `doctor` told users to install it. Both now say what actually happens, and each `plantuml` block is a build warning

### Added

- **`static/` directory**: its contents are copied verbatim into the site root, which is how a project ships `CNAME`, `.nojekyll`, `robots.txt` or a favicon — previously there was no supported way, and files placed in `_book/` by hand were destroyed by the next build's atomic swap
- **`variables:` in book.yaml** for user-defined template variables
- **`section:` on a chapter** to label a sidebar group
- **`mdpress config show`** prints the resolved configuration as YAML or JSON. There was no way to see what mdpress actually resolved, which made every "I set it and nothing happened" problem undebuggable
- **`mdpress cache info` / `cache clear`**, plus automatic pruning of parsed-chapter entries unused for 14 days
- **`mdpress validate --strict`** fails on warnings so validate can gate CI. validate also now checks in-page anchors, reports Markdown files that no chapter list includes, and reports a file listed as more than one chapter
- **`mdpress version --json`** for CI, and shell completions that suggest formats and theme names instead of file paths
- **Site branding**: `book.favicon`, `book.logo`, `book.copyright`, `output.footer_html` and `output.show_theme_badge`. The theme badge and mdPress's own theme description no longer appear on a published site by default
- **`markdown.allow_html: false`** for projects that render Markdown they did not write

### Changed

- **`mdpress migrate` stops deciding things it was never told**: it hardcoded `output.filename: output` and `output.cover: false` (so every migrated book produced a cover-less `output.pdf`) and invented `author: Unknown`. It now reports what it could not convert — `styles`, `structure`, `links`, `plugins`, and a `.gitbook.yaml` — instead of dropping it silently
- **CDN assets are pinned and integrity-checked**: Mermaid and KaTeX now load from exact versions with `sha384` digests, and a blocked, offline or tampered CDN shows the reader an explanatory notice and the diagram source instead of a blank gap. The README no longer calls the single-file HTML "self-contained": a book containing math or diagrams is not offline, and opening it tells the CDN the reader's IP
- **`-q`/`-v` apply to every subcommand**, not just `build` and `serve`
- **Generated artifact names no longer contain spaces**, and `output.filename` is honored
- **Plugin documentation** now describes the protocol mdpress implements. A plugin written from the old reference built successfully and silently did nothing

---

## [0.7.15] - 2026-07-22

A follow-up audit after the 0.7.14 sweep surfaced a further set of confirmed issues. This wave fixes the data-loss, data-corruption and never-worked-at-all ones, and adds guardrail tests for the three patterns that keep producing them.

### Fixed

- **`mdpress serve --output <dir>` no longer destroys that directory**: every rebuild swaps the output directory out wholesale, and the safety check added to `build --format site` in 0.7.14 was never applied to the serve path, so pointing `--output` at a real directory (`~/Sites`, `../public`, a shared web root) deleted its contents on the first file save. serve now refuses the directory up front
- **Generated site root is no longer mode 0700**: the atomic swap stages the build in an `os.MkdirTemp` directory, which is always 0700, and renamed it into place as the published site root — a 403 for the whole site under nginx/httpd, preserved by `rsync -a`, `docker COPY` and CI artifact upload
- **ePub no longer corrupts prose**: the XHTML boolean-attribute expansion ran over the whole document, and those attribute names are ordinary English words, so "supports multiple output formats" shipped as `supports multiple="multiple" output formats` (33 instances in mdPress's own manual). It now runs inside start tags only
- **ePub no longer drops chapters that share a title**: chapter IDs come from the first heading's slug, unique only within one document, so two chapters titled "Overview" produced the same `.xhtml` filename and the second silently replaced the first (10 collisions in the bilingual manual). IDs are now de-duplicated across the book
- **ePub cross-chapter links work**: the single-page and site paths rewrite `.md` hrefs; ePub received the raw chapter HTML, so every cross-reference shipped as a dead link (epubcheck RSC-007)
- **ePub package references are valid URIs**: OCF requires percent-encoded paths in the package document, NCX and nav; a CJK chapter title produced raw non-ASCII references
- **`--format typst` works at all**: `book.language` was passed verbatim into Typst's `lang:`, which takes only an ISO 639 code, so every mdpress-generated project (`quickstart`, `init`, `examples/`) failed with a raw compiler error. The Chromium-free backend had never built a scaffolded project
- **`--format epub -o <newdir>/book.epub` works**: ePub was the only backend that did not create its output directory
- **`style.font_family`, `style.font_size` and `style.line_height` are honored**: they were declared, defaulted, validated and documented, but only the Typst backend read them; PDF, HTML and site ignored them silently
- **Site search returns the best matches, and an honest count**: the scan stopped at 20 hits *before* ranking, so a page whose title matched the query never appeared if it sorted late, and the reported total was the truncated one
- **Deleting or renaming a chapter rebuilds the preview**: the fsnotify mask accepted only writes and creates, so a deleted chapter kept being served until an unrelated edit triggered a rebuild
- **Zero-config mode detects the content language**: `DefaultConfig` hardcoded `zh-CN` while `init` scaffolds `en-US`, so an English docs folder built a Chinese site UI and a Chinese PDF cover. `detectContentLanguage` existed for this but was never called
- **GitBook migration guide (EN + ZH)**: documented a `mdpress migrate --output` flag that has never existed, and described migrate as creating a new project when it rewrites your source files in place

### Changed

- **`--format all` no longer includes `typst`**: it made `all` fail on any machine without the optional Typst CLI, including the project's own example GitHub Actions workflow. Pass `--format typst` explicitly for the alternative PDF backend
- **Typography defaults moved from `DefaultConfig` to the themes**: an unset `style.font_family` / `font_size` / `line_height` now means "inherit from the theme", so `elegant` stays serif and `minimal` keeps its own scale. **Breaking:** a hand-written `book.yaml` that omits `language:` for a Chinese book now resolves to `en-US` unless the content is predominantly CJK

### Added

- **Cross-format matrix test** (`tests/format_matrix_test.go`): one fixture book carrying the constructs that have historically diverged between backends — boolean-attribute words in prose, chapters sharing a title, a cross-chapter link, a CJK-titled chapter, math and mermaid — asserting the same invariants across site, standalone HTML and ePub
- **Style wiring test** (`tests/style_wiring_test.go`): drives the real CLI and looks for configured typography in the output, catching config fields that are parsed but read by nothing on the path that matters
- **Documented-flag test** (`cmd/docs_flags_test.go`): extracts every `mdpress …` invocation from `docs/` and resolves its flags against the real cobra command tree

---

## [0.7.14] - 2026-07-10

Quality sweep release: a full product audit surfaced 63 confirmed issues across the CLI, all output formats, theming, the live server, docs, and scaffolding — this release fixes them.

### Fixed

- **`--output` + multi-format with `site` no longer collides**: `mdpress build --format html,site -o release/manual.html` now writes `release/manual.html` and `release/manual_site/` (v0.7.13 regression created a directory at the .html path and failed the build). `--output dir/` (trailing slash or existing directory) writes all formats into that directory
- **Remote GitHub builds keep their outputs**: `mdpress build <github-url>` without `--output` used to write everything into the temp clone and delete it on exit; outputs now land in the current working directory (site in `./_book/`)
- **`mdpress serve` infinite rebuild loop**: the atomic-swap artifacts (`_book.old`, temp dirs) re-triggered the file watcher — one edit caused ~40 rebuilds; the watcher now ignores all generated/output paths (watcher test coverage 0→~80%)
- **Site works on GitHub Pages project sites and via `file://`**: all navigation, search, and asset links are now relative instead of root-absolute
- **Dark mode actually works**: standalone HTML no longer renders white content with an unreadable sidebar; site tables (zebra rows) and code blocks are readable in dark mode
- **Syntax highlighting is now class-based with a real dark palette**: code uses chroma classes plus paired light/dark stylesheets (github→github-dark etc.) instead of one inline-styled light palette; code-language labels now display the actual language
- **`--format html` no longer drops the cover**: standalone HTML opens with a cover hero matching the book branding
- **EPUB validity and readability**: chapters regain their `<h1>` title, math chapters are declared `scripted remote-resources` in the OPF, the stylesheet is reader-friendly (no fixed page margins or absolute sizes, links underlined), and the cover honors `cover.background` (navy default otherwise)
- **`mdpress themes` desync**: list/show/preview now derive from the live built-in palettes instead of a stale copy
- **`cover.background: white`** (and named/rgb colors) now correctly render dark text on light covers
- **Site rebuilds prune stale pages**: `build --format site` swaps `_book/` atomically like `serve` (with a safety check that refuses to replace a non-generated directory) and hints when a legacy `<name>_site/` directory is left over

### Added

- **Custom themes**: `style.theme: mytheme.yaml` loads a YAML theme file, and `themes/<name>.yaml` in the project overrides or defines a theme; `mdpress themes show` documents the schema
- **PDF page numbers and configurable header/footer**: default footer is a centered page number (the forced "Built with mdPress" footer is gone); `style.header`/`style.footer` render with `{page}`/`{pages}`/`{title}` tokens; `output.tagged_pdf: false` produces significantly smaller PDFs
- **`output.site_url`**: enables a spec-compliant sitemap.xml (absolute URLs + lastmod); no sitemap is emitted without it
- **`output.edit_base`**: adds an "Edit this page" link on every site page
- **404 page** generated with the site
- **Build summary**: every build prints `✓ Generated <format> → <path>` per format (kept even with `--quiet`)
- **quickstart/init scaffolds a `.gitignore`** covering generated artifacts, and no longer hardcodes a cover background or placeholder SVG over the premium default cover

### Changed

- **elegant and minimal themes retuned** to match the premium default look (warm serif book with bronze accents; quiet monochrome with grayscale code style); default covers are theme-aware (navy / deep warm brown / light)
- **`style.code_theme` default is now theme-inherited** (github for technical/elegant, bw for minimal); explicit values still win
- **Shell completion help** now uses working `source <(mdpress completion …)` idioms; `make clean` covers generated artifacts with a separate `clean-cache` target; dead incremental-build manifest machinery removed

---

## [0.7.13] - 2026-07-05

### Changed

- **Beautiful defaults out of the box**: the default `technical` theme was retuned for a premium, publication-grade look across PDF, HTML, and site output — a deep-navy full-bleed cover by default (no config needed; still overridable via `book.cover`), a refined navy ink palette, cleaner heading rhythm, and a chapter-title accent rule. The book table of contents now renders as a proper hierarchy (bold chapters, indented muted sub-entries, no underlines) instead of underlined blue links. Tables gain hairline borders, a tinted header with an accent underline, and subtle zebra striping; block images get a light frame; inline code gets a subtle tinted chip; blockquotes use a clean accent bar. Callouts no longer split across PDF pages. The site's reading column now centers (and the right page-TOC rail collapses when empty) instead of hugging the left with a large void.
- **`mdpress build --format site` now defaults to `_book/`** under the project directory — consistent with `mdpress serve` and the GitBook convention the CI/deploy examples already assumed (previously it wrote to `<book>_site/` and silently ignored `--output`). Pass `--output <dir>` to write the site elsewhere; multi-language builds keep their per-language `<lang>_site/` layout.

### Fixed

- **Documentation**: corrected the `site` output directory to `_book/` in the output-formats manuals (EN + ZH) and documented the `--output` override.

---

## [0.7.12] - 2026-07-05

Large hardening release from a full project audit: correctness bugs across the Markdown/Typst/EPUB/PDF pipelines, live-server robustness, safer self-update and remote-project handling, plus release, CI, and documentation fixes.

### Security

- **Do not execute plugins from untrusted remote projects**: `mdpress build`/`serve` against a remote source (e.g. `github.com/owner/repo`) no longer loads and runs `book.yaml` plugins — which execute at probe time — unless the new `--allow-plugins` flag is passed. Local projects are unaffected
- **Stop leaking GITHUB_TOKEN in git clones**: the token is no longer embedded in the clone URL (visible via the process table) or persisted into the temp clone's `.git/config`; auth is injected via `http.extraheader` env config instead
- **Apply security headers to served HTML pages**: the live-reload injection handler is now wrapped by the `securityHeaders` middleware, so actual pages (not just static assets) get `X-Content-Type-Options`, `X-Frame-Options`, CSP, etc.
- **Document the plugin trust model**: manuals now warn that `book.yaml` plugins are arbitrary executables run during build and serve, and describe `--allow-plugins`

### Fixed

- **Math preprocessor corrupted code blocks containing `$`**: `$`/`$$` math substitution now skips fenced code blocks and inline code spans, so shell/Makefile/awk/PHP samples (e.g. `kill $$`, `"$HOME"`) are no longer mangled into math across HTML, site, PDF, and EPUB output
- **Typst backend produced invalid `font:` output**: the CSS font stack is converted to a valid Typst string array (generic families dropped), so `--format typst` compiles with the default config
- **Typst images failed to resolve**: the generator compiles with `--root <book dir>` and rewrites image paths so book images resolve instead of aborting the build; missing images now warn and are skipped
- **Typst prose broke compilation**: `$`, `#`, `@`, `<`, `>` and unpaired `*`/`_` in ordinary text are now escaped outside code spans
- **EPUB dropped images referenced above the chapter dir**: image containment now uses the book root, so shared `../images/...` assets are packaged; genuinely skipped images are logged
- **EPUB aborted on a single non-base64 data URI**: unsupported `data:` image variants now warn and keep the original `src` instead of failing the whole build
- **Output registry could deadlock**: `Registry.Get` no longer re-acquires a read lock via `List()` on the error path
- **Chrome CLI PDF fallback double-encoded file URLs**: paths with spaces/non-ASCII now resolve for the CLI fallback
- **Live server did not watch newly created directories**: directory `Create` events are handled before the extension filter and recursively added
- **Live server ran overlapping rebuilds**: builds are serialized with a mutex, preventing races on the output-dir swap
- **WebSocket connections could stall/leak**: write deadlines plus ping/pong keepalive drop dead clients instead of blocking reload notifications
- **Nil-pointer panic on shutdown**: the graceful-shutdown loop guards the sentinel WebSocket client's nil connection
- **Misleading "address already in use" error**: `Listen` only shows the in-use hint for actual `EADDRINUSE`, and reports permission/DNS/address errors accurately
- **`mdpress serve` ignored `--branch`/`--subdir`**: both flags are now registered on `serve`, enabling live preview of a non-default branch or subdirectory of a remote repo
- **`mdpress version` reported a stale version for source builds**: `go install`/source builds fall back to `runtime/debug.ReadBuildInfo()` for version, commit, and build time
- **`mdpress doctor` never checked Typst**: added a Typst availability check; a missing Chrome is only an error when Typst is also unavailable
- **`mdpress doctor` always exited 0**: with the new `--strict` flag it exits non-zero when error-level checks fail, making it usable as a CI gate
- **Build errors printed twice with a usage dump**: `SilenceUsage`/`SilenceErrors` on the root command leave a single, clean error message for runtime failures
- **`mdpress quickstart` mishandled an existing file target**: it now returns a friendly error, and a new `--force` scaffolds into a non-empty directory without overwriting existing files

### Changed

- **`mdpress upgrade` respects the install method**: Homebrew- and `go install`-managed binaries are no longer silently clobbered — upgrade aborts with guidance (`brew upgrade --cask mdpress` / `go install ...@latest`); use `--force` to override
- **`mdpress upgrade` fails closed on checksums**: a missing or undownloadable `checksums.txt` is now a hard error instead of installing an unverified binary; `--skip-checksum` opts out explicitly
- **New CLI flags/shorthands**: `--allow-plugins` (build/serve), `-o`/`-f` shorthands (build/serve output, build format), `--strict` (doctor), `--force`/`--skip-checksum` (upgrade), `--force` (quickstart)

### Improved

- **Linux packages and source archive**: releases now include `.deb`/`.rpm`/`.apk` (nfpms) and a checksummed source tarball
- **Faster, more reliable Docker builds**: the builder stage cross-compiles via `$BUILDPLATFORM`/`$TARGETOS`/`$TARGETARCH` (no QEMU toolchain emulation), with an explicit `setup-qemu-action`; moving `:latest`/`:full` tags are only pushed for stable releases
- **Scoped release token**: the cross-repo Homebrew tap push uses a dedicated `TAP_GITHUB_TOKEN`; release creation uses the default `GITHUB_TOKEN`
- **Formatting enforced in CI**: `gofmt` runs as a golangci-lint formatter; the self-defeating `make check` gofmt gate is fixed; GitLab CI caches the build and lint caches
- **Documentation accuracy**: removed nonexistent `build --lang` and `serve --no-open`/`--no-watch` examples, corrected the site output directory, quickstart file tree, `themes preview` output filename, and `MDPRESS_DISABLE_CACHE` values; added Homebrew/Docker/binary install paths to the manuals and brought the Chinese manual back into parity with the English one
- **Repo hygiene**: `.gitignore` now ignores `*.epub` and Claude local settings and drops accumulated one-off scratch entries; `CONTRIBUTING` clarifies that the pre-commit hook runs golangci-lint only when installed

---

## [0.7.11] - 2026-06-17

### Fixed

- **Replace deprecated navigator.platform usage**: Switch to `navigator.userAgent` for Mac detection so keyboard shortcut badges display correctly in modern browsers
- **Fix SPA search scope and Escape key conflict**: Expose `saveRecentPage` and `showSearchJumpNotice` via window globals so they work after SPA navigation; guard sidebar Escape handler when search overlay is open
- **Clear lightbox focus ref after restore**: Null out `lightboxPrevFocus` after restoring focus so stale references cannot interfere with subsequent lightbox opens
- **Use ReadFile for EPUB image loading**: Replace separate stat-then-read with `utils.ReadFile` for local and remote EPUB images, eliminating a TOCTOU gap
- **Fix path containment check for root SubDir**: Allow SubDir equal to the source root instead of rejecting it as an escape
- **Fix git clone timeout and credential hang**: Set `GIT_TERMINAL_PROMPT=0` and `WaitDelay` to prevent git credential prompts from blocking indefinitely; allow configurable clone timeout
- **Guard http.DefaultTransport type assertion**: Add safe type-assertion check to prevent panic if `DefaultTransport` has been replaced with a non-standard type
- **Use atomic ReadFile to eliminate TOCTOU**: Replace stat-then-read patterns with single atomic read calls

### Improved

- **Auto-remove macOS Gatekeeper quarantine in Homebrew cask**: Add a post-install hook to the cask so the quarantine attribute is stripped automatically on `brew install --cask`; users no longer need to run `xattr -d` manually. Direct binary downloads still document the one-time manual command
- **Upgrade Go to 1.26.3**: Pick up security fixes in html/template, net, net/http, and other stdlib packages
- **Upgrade indirect deps**: Update chroma/v2 to v2.26.1, regexp2/v2 to v2.1.1, pflag to v1.0.10, go-json-experiment/json, x/sys to v0.45.0
- **Upgrade golangci-lint to v2.12.2 in CI**: Update both GitHub Actions and GitLab CI to use the latest linter version
- **Expand English CLI reference**: Update command documentation with detailed flag descriptions
- **Suppress errcheck warnings on Close calls**: Add nolint directives for deferred Close calls where errors are intentionally ignored
- **Add ClearCache and PluginError test coverage**: Extend plantuml cache test to verify invalidation; add table-driven tests for PluginError with and without Phase

---

## [0.7.10] - 2026-05-08

### Security

- **Fix XSS in search result excerpt**: Encode `&`, `>`, `"` in addition to `<` before search excerpts are inserted via `innerHTML`, preventing injection through user-supplied content in search results
- **Harden HTML entity escaping for headings**: Add single-quote `&#39;` encoding to heading text sanitization for safer use in single-quoted attribute contexts
- **Expand CSS escape fallback**: Cover all CSS special characters in the polyfill regex so `currentFile` selector escaping matches `CSS.escape()` behavior
- **Prevent symlink escape in local source subdir**: Validate the resolved subdirectory path stays within the source root
- **Prevent symlink escape in subdir validation**: Use `EvalSymlinksAncestor` to check ancestor paths consistently
- **Fix TOCTOU in theme and server file reads**: Use safe atomic read paths instead of stat-then-read patterns
- **Limit plugin metadata query output size**: Cap plugin metadata response to prevent runaway output
- **Add size guard to banner HTML injection**: Reject oversized banner payloads before injection
- **Fix banner injection for body with attributes**: Match `<body ...>` tags with attributes correctly
- **Use safe ReadFile and fix image regex**: Replace unbounded reads and tighten image path matching
- **Remove programmatic flags from Chrome allowlist**: Drop unnecessary Chrome flags that broaden the attack surface
- **Upgrade Go to 1.26.2**: Pick up stdlib security fixes in Dockerfile and toolchain

### Fixed

- **Preserve book.json version over README version**: Explicit `version` in `book.json` is no longer overridden by a version extracted from `README.md`
- **Fix nil conn panic in WebSocket sentinel**: Guard against nil connection before sentinel write
- **Fix multilingual build root**: Properly resolve and expand multilingual build coverage
- **Fix slug deduplication collision**: Avoid collision between distinct headings producing identical slugs
- **Fix KaTeX rendering for multi-chapter docs**: Ensure KaTeX initializes correctly across chapter switches
- **Fix Chinese title regex**: Align Chinese title detection with build pipeline expectations
- **Clean up partial PDF and sanitize newlines in Typst**: Remove partial outputs on failure and sanitize embedded newlines
- **Clamp Typst LineHeight at point of use**: Apply value clamping where consumed
- **Preserve error chain in PlantUML renderer**: Wrap underlying errors with `%w` instead of replacing them
- **Use sync.Map.Clear in PlantUML cache reset**: Replace manual ranged delete with the built-in clear
- **Add clipboard fallback and CDN error handler**: Graceful fallback when clipboard API or CDN scripts fail

### Improved

- **Strengthen test coverage and assertions**: Add return-after-`t.Fatal` for SA5011 compliance, replace no-op tests with real assertions, strengthen assertions across packages
- **Cache heading Lines call in parser**: Avoid redundant work when computing heading metadata
- **Extract KB-to-GB constant in doctor**: Replace magic number with a named constant
- **Export and consolidate `EvalSymlinksAncestor`**: Single shared implementation for ancestor symlink resolution
- **Document `ResolvePath` security contract**: Clarify guarantees and caller responsibilities
- **Remove dead code**: Drop unused CJK fallback, `needsPlantuml` helper, manifest helpers, and unused search-results variable
- **Update fsnotify to v1.10.1**: Pull in latest upstream fixes
- **Update chromedp/cdproto**: Refresh CDP bindings

---

## [0.7.9] - 2026-04-19

### Fixed

- **Fix Windows multilingual switcher injection**: Normalize the multilingual root directory to an absolute path before generating landing-page and language-switcher links, preventing `filepath.Rel` failures when running `mdpress build` from a multilingual project root on Windows

### Improved

- **Add Windows multilingual regression coverage**: Cover absolute-path normalization and slash-normalized language-switcher links for Windows-specific multilingual builds

---

## [0.7.8] - 2026-04-18

### Fixed

- **Fix case-insensitive body tag search**: Use `EqualFold` byte-by-byte scan instead of `strings.ToLower` which could break slice indices with multi-byte characters (e.g., Turkish capital I)
- **URL-decode image paths in validator**: Percent-encoded paths like `foo%20bar.png` are now decoded before filesystem validation
- **Fix Typst bold+italic conversion**: `***text***` now correctly produces `*_text_*` (bold+italic) instead of broken `**text**`
- **Fix path validation with symlinks**: Use `EvalSymlinks` on nearest ancestor for containment checks; use `path.Clean` instead of `filepath.Clean` for URL paths
- **Fix HTML entity handling in search index**: Unescape HTML entities (`&amp;` → `&`) in plain text extraction so heading lookups and meta descriptions render correctly

### Improved

- **Add mermaid bracket diagnostic tests**: Comprehensive test coverage for bracket matching, nesting, quotes, and comments
- **Fix changelog comparison links**: Add missing v0.7.6/v0.7.7 links and correct `--format all` expansion description
- **Sync documentation**: Update architecture docs to v0.7.7, restore chronological order in roadmaps

---

## [0.7.7] - 2026-04-15

### Security

- **Block dangerous URI schemes in cover image**: Reject javascript:, vbscript:, and data: URIs in CSS url() context
- **Escape `</` in live-reload JSON**: Prevent `</script>` injection inside inline JSON in the WebSocket client script

### Fixed

- **Fix `generate_bookmarks: false` being ignored**: Always pass the document outline option so disabling bookmarks actually works
- **Clamp watermark opacity to valid range**: Values outside [0.0, 1.0] are now clamped for defense-in-depth
- **Defer plugin cleanup in serve mode**: Ensure plugin resources are released when serve build finishes

### Improved

- **Strengthen test assertions**: Use `t.Fatal`/`t.Skip` in CJK tests, add `warnRecorder` mock, add boundary and whitespace edge cases

---

## [0.7.6] - 2026-04-13

### Security

- **Harden config file loading**: Use Open+Fstat+LimitReader to prevent TOCTOU races; add post-read size check
- **Add WebSocket pre-check before upgrade**: Return HTTP 503 before upgrading when at connection limit
- **Prevent git flag injection**: Prefix directory arguments with `./` to prevent `-` prefixed dirs from being parsed as flags
- **Fix temp file leak in PDF fallback**: Clean up temporary file when rename fails

### Added

- **CSS behavior property sanitization**: Block legacy IE `behavior:` and `-moz-binding:` CSS injection vectors
- **Serve network binding warning**: Warn when binding to non-loopback address

### Fixed

- **Fix site chapter tree slug collision**: Use aligned chapterFiles slice instead of flattened defs for correct mapping when chapters are skipped
- **Defer plugin cleanup on build failure**: Ensure plugin resources are released even when build fails partway through
- **Fix GITHUB_TOKEN double-read**: Read token once to prevent theoretical mismatch between URL embedding and log redaction
- **Scope KaTeX to chapter content**: Target `.chapter-content` instead of `document.body`
- **Sync architecture docs**: Fix HeadingInfo fields, LocalSource field name, build manifest capitalization, RenderHTML signature, cache dir casing, ConfigDiscovery phantom types, wsClient struct

### Changed

- **Refactor GitHub source cleanup**: Extract `cleanupOnError()` and `validateSubDir()` methods to reduce duplication
- **Improve link rewrite normalization**: Move extension lowercasing into `NormalizePath` for consistent map lookups

---

## [0.7.5] - 2026-04-06

### Added

- **i18n cover page labels**: Cover page shows localized Author/Version/Date labels for Chinese, Japanese, and Korean languages
- **Figure/table caption styling**: Paragraphs starting with "Figure N" or "Table N" (and CJK equivalents) get `class="caption"` for centered styling
- **Unicode font family validation**: Font family names with CJK characters (e.g. 思源黑体) are now accepted in `book.yaml`
- **Git remote owner for author**: Auto-discovery prefers git remote owner over GitHub URLs found in README

### Fixed

- **Fix slug collision for chapter filenames**: Three-way slug collisions no longer overwrite generated HTML files
- **Fix context leak in image download retry**: Retry path no longer keeps timeout context alive during file I/O
- **Ensure executable permission after upgrade**: Explicit `os.Chmod` ensures binary is executable after upgrade write
- **Fix Homebrew install command**: Use `--cask` flag for Homebrew installation

### Changed

- **Move test-only helper to test file**: Remove `expandString` from production code
- **Sync docs and add missing roadmap entries**: Add missing v0.6.5-v0.6.9, v0.7.1-v0.7.2 sections to ROADMAP_zh.md
- **Fix lint warnings in CI**: Resolve golangci-lint v2 warnings

---

## [0.7.4] - 2026-04-04

### Security

- **Harden Mermaid sanitizer**: Fix `dangerousTagPattern` to handle `>` inside quoted attribute values; expand `jsURIPattern` to replace entire `href`/`src` attributes; add comprehensive test suite (22 cases)
- **Block vbscript URIs in CSS**: Add `vbscript:` to `cssJSURLPattern` alongside `javascript:`
- **Block protocol-relative URLs in CSS**: Extend `cssExternalURLPattern` to match `//evil.com/...` URLs
- **Fix TOCTOU in build manifest**: Replace `os.Stat` + `os.ReadFile` with `io.LimitReader` in `loadManifest` and `computeChapterHash`
- **Add LimitReader to CopyFile**: Defend against file growth between stat and copy
- **SSRF-safe transport for doctor/upgrade**: Apply `SSRFSafeTransport` to all outbound HTTP clients
- **SVG2 href sanitization**: Extend PlantUML `svgUsePattern` to strip bare `href` and single-quoted external URLs

### Changed

- **Upgrade KaTeX to 0.16.44**: Update CDN URLs from 0.16.11
- **Upgrade chroma to v2.23.1**: Update syntax highlighter with latest language support
- **Upgrade codecov-action to v6**: Update CI coverage upload action
- **Scope KaTeX rendering in standalone HTML**: Target `#main-content` instead of `document.body` to avoid processing sidebar text as math
- **Export SSRFSafeTransport**: Make SSRF-safe transport reusable across packages via `utils.SSRFSafeTransport()`
- **Use http.MethodGet/MethodHead constants**: Replace string literals with standard library constants

### Fixed

- **Add figure/figcaption styles to standalone HTML**: Center figures and captions with dark mode support via CSS variables
- **Add figure/figcaption base styles to EPUB**: Inline fallback styles for images, figures, and captions
- **Add local execution timeout for PlantUML**: Prevent indefinite hangs when caller provides unbounded context

---

## [0.7.3] - 2026-04-01

### Security

- **Block SSRF via 0.0.0.0/8 range**: Prevent server-side requests to "this network" addresses that reach localhost on Linux
- **Guard SUMMARY.md parsing against TOCTOU**: Detect silent truncation when file grows between stat and read

### Changed

- **Upgrade Go to 1.26.1**: Update minimum Go version and all dependencies
- **Use explicit octal literals**: Migrate `0644`/`0755` to `0o644`/`0o755` across codebase
- **Use slog.Any for error logging**: Preserve error type information in structured logs
- **Update CI to Go 1.26**: Bump GitHub Actions, GitLab CI, and Docker to Go 1.26 and latest action versions
- **Update Dockerfile to Alpine 3.23**: Use latest Alpine base image

### Fixed

- **Handle deferred cleanup errors**: Properly acknowledge discarded error returns in deferred cleanup calls
- **Fix CI cache path consistency**: Add `MDPRESS_CACHE_DIR` env var to CI documentation examples
- **Fix stale plugin registry reference**: Remove non-existent "plugin registry" link from migrate docs
- **Improve cmd and internal error handling**: Better panic recovery, cleanup logging, and HTML escaping

---

## [0.7.2] - 2026-03-30

### Changed

- **Modernize Go idioms**: Migrate `os.IsNotExist` to `errors.Is(err, fs.ErrNotExist)`, `sort` to `slices` package, `== io.EOF` to `errors.Is`
- **Remove redundant helper**: Replace custom `equalIntSlices` with `slices.Equal`

### Fixed

- **Stale error message in PDF generator**: Fix error messages referencing old function name
- **Windows test failures in CI**: Fix path handling in tests for Windows compatibility

### Improved

- **Test assertions strengthened**: Add missing assertions for return values in server and plugin tests
- **Documentation sync**: Update ARCHITECTURE, ROADMAP, command docs, and manual versions

---

## [0.7.1] - 2026-03-29

### Fixed

- **Heading regex correct tag matching**: Fix heading regex to match the correct heading level tag
- **Typst converter skips code spans**: Prevent Typst markup conversion inside inline code spans
- **SVG inlining for nested SVGs**: Fix SVG inlining when SVGs contain nested SVG elements
- **Typst builder uses raw Markdown**: Fix Typst builder to pass raw Markdown instead of HTML
- **Windows path separator in test**: Fix path separator handling for Windows compatibility

### Security

- **PlantUML directive and SVG sanitization hardened**: Strengthen PlantUML directive parsing and SVG content sanitization
- **Internal paths removed from serve debug panel**: Remove internal filesystem paths from the serve debug panel output

### Added

- **Filename sanitization in init command**: Sanitize filenames during project initialization
- **Force flag for migrate command**: Add `--force` flag to overwrite existing files during migration
- **Post-install verification for upgrade**: Verify binary integrity after upgrade installation
- **Site UX features**: Add selection highlighting, pending navigation, and improved client-side navigation
- **Typst promoted to first-class output format**: Typst PDF generation available as `--format typst`

### Improved

- **Doctor context and symlink handling**: Improve doctor command with better context reporting and symlink-aware checks
- **PDF generator error handling**: Check tmpFile.Close error in PDF generator

---

## [0.7.0] - 2026-03-28

### Added

- **Typst as first-class output format**: Promote Typst PDF backend alongside Chromium; available via `--format typst`

### Improved

- **Security hardening across output paths**: Harden security across all output generation paths
- **Scroll jump and live reload UX**: Fix scroll jump behavior and improve live reload user experience
- **Internal API cleanup**: Unexport internal types and deduplicate code
- **Test coverage and code quality**: Improve test coverage and overall code quality
- **Documentation updates**: Fix documentation errors and add Typst documentation

---

## [0.6.9] - 2026-03-28

### Fixed

- **Eliminate duplicate H1 bookmarks in PDF**: Always strip the leading `<h1>` from chapter content since the template already renders the SUMMARY title as `<h1 class="chapter-title">`. Previously, the content H1 was only removed when its text exactly matched the SUMMARY title; now it is removed unconditionally for H1, fixing the "前言" + "区块链技术指南" double-bookmark issue that affected all books where the SUMMARY entry name differs from the file's H1 heading

---

## [0.6.8] - 2026-03-28

### Improved

- **Markdown parser thread safety**: Remove unnecessary `sync.RWMutex` from parser; headings are now collected via local state, making concurrent `Parse` calls safe without locking
- **Error wrapping in upgrade**: Use `%w` instead of `%v` for inner errors so callers can unwrap them
- **GitHub source hardening**: Guard `.gitattributes` read with stat + size check to avoid reading oversized files

### Added

- **Checksum verification tests**: Comprehensive test suite for upgrade binary checksum verification (valid match, mismatch, missing entry, case-insensitive hash, multiple formats)
- **SSRF redirect validation tests**: Test coverage for PlantUML redirect target validation (localhost, loopback IP, .local suffix, empty hostname)

---

## [0.6.7] - 2026-03-27

### Fixed

- **Cover title no longer creates duplicate PDF bookmark**: Cover page title changed from `<h1>` to styled `<div>`, preventing Chrome's outline generator from creating a bookmark that duplicates the first chapter entry
- **README title deduplication handles wrapped headings**: `stripDuplicateLeadingH1` now finds the first heading even when preceded by non-heading HTML (e.g., `<div align="center">`, badge images), fixing duplicate titles for README files with centered layouts
- **Mermaid diagrams fully render in PDF**: Added a wait step (up to 15s) for mermaid.js to finish rendering all diagrams before Chrome prints to PDF, ensuring SVG diagrams appear in the output

### Security

- **Chrome CLI output capture bounded**: The Chrome CLI fallback path now limits captured stdout/stderr to 10 MB via `chromeLimitedWriter`, preventing OOM from excessive Chrome process output
- **Symlink-aware image path containment**: `resolveLocalImagePath` and EPUB `buildImageAssetFromSource` now resolve symlinks via `filepath.EvalSymlinks` before the containment check, preventing symlink-based path traversal
- **Git argument injection hardened**: `discover.go` git commands validated against flag injection

---

## [0.6.6] - 2026-03-27

### Fixed

- **Duplicate chapter title in PDF**: Sub-chapters using h2–h6 in Markdown had their heading duplicated because the deduplication logic only matched h1 tags; now matches any heading level
- **SUMMARY.md parsing picks up inline links**: Navigation prose lines (e.g., `* \`A轨\`：从 [第一章](…) → …`) were incorrectly parsed as chapter entries; now only list items with a direct link are accepted

### Added

- **Title mismatch warning**: New `book-title-mismatch` rule warns when a SUMMARY.md title differs from the file's first heading; SUMMARY title takes precedence in rendered output

---

## [0.6.5] - 2026-03-27

### Security

- **Plugin path traversal enforced**: Relative plugin paths resolving outside the project directory are now rejected instead of only logging a warning
- **Mermaid XSS defense-in-depth**: Strip `<script>` tags and event handler attributes from Mermaid diagram content after HTML unescaping, protecting against XSS if Mermaid JS fails to load
- **Typst output capture bounded**: Limit captured stdout/stderr from `typst compile` to 1 MB, preventing OOM from malicious documents
- **Upgrade redirect SSRF protection**: Validate HTTP redirect targets during upgrade downloads to prevent SSRF via DNS poisoning
- **Git command timeouts**: Add 5-second timeout to `git describe` and `git config` calls in auto-discovery to prevent indefinite blocking

### Fixed

- **GitBook plugin migration errors**: Skip GitBook npm plugins during `book.json` migration instead of generating invalid configs with missing paths
- **Search index heading snippets**: Compute rune slice once per chapter instead of per heading, fixing O(N×M) allocation for chapters with many headings
- **Inline SVG badge height**: Fix badge height mismatch between inline SVG and `<img>` rendering

### Changed

- Remove tautological tests that produced false coverage

---

## [0.6.4] - 2026-03-26

### Fixed

- **PDF images not rendering**: Strip `loading="lazy"` from images before PDF generation, as Chrome's PrintToPDF skips lazy-loaded off-viewport images
- **Mermaid diagrams missing text**: Remove HTML re-escaping in `processMermaid` that broke arrows (`-->`), quotes, and `<br/>` tags; rely on Mermaid's `securityLevel:'strict'` (DOMPurify) for XSS protection
- **Mermaid digits/Latin chars missing in PDF**: Add Latin fonts (`-apple-system`, `Helvetica`, `Arial`) before CJK fonts in Mermaid SVG CSS rules for PDF rendering
- **SVG badge CJK text missing in PDF**: Inline CJK-containing SVGs into HTML (instead of `<img src="data:...">`), inject `CJK-Embedded` @font-face via `<style>` inside SVG, and remove `textLength` constraints
- **Badge images stacked vertically**: Change `img` CSS from unconditional `display:block` to only apply block display for standalone images (sole child of paragraph)
- **mdPress docs injected into PDF**: Filter `CHANGELOG.md`, `CONTRIBUTING.md`, `LICENSE.md` from auto-discovery and init scanning
- **Cover version defaults to 1.0.0**: Read `version` field from `book.json`, add `git describe --tags` as fallback
- **Duplicate "Built with mdPress" on cover**: Remove inline brand footer from cover HTML template; fix typo "Build with" → "Built with" in PDF footer

### Changed

- Bump parsed chapter cache version to v2 (invalidates stale caches with old Mermaid escaping)

---

## [0.6.3] - 2026-03-25

### Security

- **SSRF prevention for PlantUML**: Validates PlantUML server URLs against private/loopback IPs via DNS resolution
- **Mermaid XSS fix**: Re-escapes HTML entities after unescaping in Mermaid code blocks
- **EPUB path traversal prevention**: Rejects absolute image paths and validates relative paths stay within source directory
- **Tar path traversal prevention**: Skips tar entries containing `..` during upgrade extraction
- **Template injection prevention**: Strips `{{` and `}}` from Typst metadata and dimension fields
- **Config field validation**: Validates `font_family`, `font_size`, and `code_theme` against injection patterns
- **Custom CSS size limit**: Limits custom CSS file reads to 1 MB to prevent memory exhaustion
- **URL scheme validation**: `openBrowser` only allows `http` and `https` schemes

### Fixed

- **Search broken on subpages**: Search index was fetched with relative path, causing 404 on pages in subdirectories
- **Search result links wrong**: Search result hrefs were relative, causing incorrect navigation from subpages
- **Off-by-one bounds check**: Fixed `len(matches) < 3` to `< 4` in EPUB and image regex submatch access
- **Unchecked type assertion**: PlantUML cache `sync.Map` load now uses comma-ok pattern
- **Ignored JS exception**: PDF font loading exception is now logged instead of silently discarded
- **Ignored filepath.Abs error**: Doctor command now handles `filepath.Abs` failure gracefully
- **GitHub tempdir leak**: `Prepare()` now cleans up temp directory on validation failure
- **CrossRef priority mismatch**: `GetAllReferences` now matches `Resolve` priority order

### Changed

- **Search redesigned as right-side panel**: Search opens as a GitBook-style right panel instead of a modal overlay
- **Search auto-close on mouse leave**: Panel closes when mouse leaves (unless input is focused)
- **Defensive slice copy**: `Plugins()` now returns a copy to prevent external mutation
- **Goroutine panic recovery**: Image prefetch goroutines now recover from panics
- **Debounce context check**: File watcher callbacks check context cancellation before rebuilding
- **HTTP client timeout**: Doctor network check now has a 5-second timeout
- **Hex color support**: `isLightColor` now handles 4-char and 8-char hex codes

### Performance

- **Package-level MIME map**: Image MIME type map allocated once instead of per-call
- **strings.Builder**: Theme preview HTML generation uses Builder instead of concatenation
- **Shared line splitting**: Diagnostics splits source lines once instead of twice
- **Pre-compiled regexes**: Config validation regexes compiled at package level

### Documentation

- Updated ROADMAP and ARCHITECTURE for v0.6.2 release
- Added missing `upgrade`, `completion`, `version` commands to architecture diagram
- Fixed ePub version from "2.0" to "3" in Chinese architecture doc
- Normalized CHANGELOG heading from `Docs` to `Documentation`

### Tests

- Converted `t.Logf` to `t.Errorf`/`t.Fatalf` across 42 test files
- Added real assertions to previously assertion-less tests
- Replaced `t.Logf` + `return` with `t.Skipf` for proper skip reporting

---

## [0.6.2] - 2026-03-25

### Security

- **WebSocket origin validation**: Preview server now validates the `Origin` header against the request `Host`, preventing cross-origin WebSocket hijacking
- **Upgrade URL domain validation**: Binary downloads now verify the URL points to `github.com` or `*.githubusercontent.com` before fetching
- **Absolute image path rejection**: `resolveLocalImagePath` rejects absolute paths to prevent reading arbitrary local files
- **Theme CSS injection prevention**: Theme color and font values from user YAML are validated against unsafe characters before CSS output
- **CSS color pattern tightened**: `rgb()`/`hsl()` patterns now restrict parenthesized content to digits, commas, spaces, dots, and percent signs
- **Security headers**: Preview server now sets `X-Content-Type-Options: nosniff` and `X-Frame-Options: DENY`

### Fixed

- **Chapter cache key mismatch**: Cache key computation now uses the same fallback logic as the parser, preventing stale cache hits when the code theme defaults to "github"
- **PlantUML encoding**: Replaced zlib with raw deflate and implemented the correct PlantUML custom 6-bit encoding alphabet
- **Heading ID race condition**: Eliminated shared mutable state in `headingIDTransformer`; each `Transform` call now uses a local `usedIDs` map
- **Path traversal via book.json**: Added `safeJoin()` helper that rejects absolute paths and paths escaping the project directory
- **Typst font size fallback**: `fmt.Sscanf` parse failures now fall back to `12pt` instead of producing invisible `0.0pt` text
- **Glossary double-wrapping**: Overlapping terms no longer create nested `<span>` tags
- **UTF-8 title capitalization**: `fileNameToTitle` and `inferBookTitle` now use `[]rune` + `unicode.ToUpper` for multi-byte first characters
- **Double-parse in validate**: `validateChapterContentAndSequence` now captures HTML from `ParseWithDiagnostics` instead of discarding it and re-parsing
- **Panic on empty headings**: Fixed index-before-bounds-check in e2e test that would panic when `headings` slice was empty
- **Sidebar title matching**: Changed case-sensitive `==` to `strings.EqualFold` for sidebar chapter deduplication
- **404 redirect method**: Changed from 307 (preserves POST) to 302 (converts to GET) for non-existent page redirects
- **Typst template injection**: User content with `{{ }}` no longer panics or injects code via `text/template`

### Changed

- **Triple config load eliminated**: `doctor` command now loads `config.Load()` once and passes the result to `checkDiskSpace` and `checkPlugins`
- **Dead code removed**: Unused `CacheStatistics`, no-op `convertCodeSpans`, and duplicate `fileExists` in migrate.go removed
- **Glossary regex hoisted**: `skipPattern` compiled once at package level instead of per-call
- **Search index optimization**: Replaced `len([]rune(...))` with `utf8.RuneCountInString()` for search snippet slicing
- **Font family formatting**: Fixed double-space issue in `quoteFontFamily` CSS output

### Documentation

- **validate command**: Documented the `--report` flag (was listed as "no dedicated flags")
- **completion command**: Corrected `--no-descriptions` support from `bash`/`zsh` to `bash`/`fish`
- **build command**: Noted that `--format all` expands to `pdf,html,site,epub,typst`
- **upgrade command**: Removed fabricated exit codes section

---

## [0.6.1] - 2026-03-24

### Changed

- **Site generator refactor**: Split monolithic `site.go` (2,788 lines) into focused modules — `site.go` (core logic), `site_sidebar.go` (navigation), `site_ui.go` (i18n strings), and `site_template.go` (HTML/CSS/JS template)

### Security

- **Path traversal validation**: `validateFilename()` now rejects absolute paths and `..` components in chapter filenames, preventing writes outside the output directory
- **safeHTML trust boundary**: Added security documentation for template functions that bypass HTML escaping

### Tests

- **Parser integration tests**: 6 new test functions covering complex Markdown, edge cases, CJK content, nested blockquotes, and mixed HTML
- **Theme validation tests**: 11 new test functions covering structure integrity, color validation, CSS syntax, name uniqueness, and YAML loading

---

## [0.6.0] - 2026-03-23

### Added

- **`mdpress upgrade` command**: Self-upgrade from GitHub releases with platform detection, SHA-256 checksum verification, and `--check` dry-run mode (`cmd/upgrade.go`, 436 lines + 788-line test suite)
- **Enhanced `mdpress doctor`**: Six new environment checks — Go version (≥1.25), Git availability, network connectivity to github.com, disk space, CJK font detection, and plugin health; new `--verbose` flag for detailed output
- **Bilingual user manual**: Complete Chinese + English user manual (60+ Markdown files) built with mdPress itself, covering getting started, user guide, themes, plugins, best practices, troubleshooting, and CLI reference
- **`ParseVersionPart` utility**: Reusable version-string parser in `pkg/utils/file.go` for `doctor` and `upgrade` commands

### Changed

- **Path traversal hardening**: `LocalSource.Prepare()` now validates subdirectory paths against traversal attacks (rejects absolute paths and `..` components)
- **Cross-platform `HasLangsFile`**: Replaced string concatenation with `filepath.Join` in `internal/i18n/langs.go` for correct path handling on Windows
- **Documentation**: Added `upgrade` command to README command table (EN + ZH) and COMMANDS docs

### Fixed

- **Lint cleanup**: Removed 4 duplicate `suppressOutput` test helpers and unused imports across `cmd/*_test.go`; simplified `else { if }` to `else if` in `internal/plugin/external_test.go`
- **Chinese text truncation test**: Increased input from 131 to 191 runes so the ≥160-rune truncation path is actually exercised

### Tests

- **1,500+ new test lines** across 12 files:
  - `cmd/upgrade_test.go` (788 lines): full coverage of version comparison, asset selection, download, and in-place binary replacement
  - `cmd/doctor_test.go`: expanded tests for new Go/Git/network/disk/plugin checks
  - `cmd/cmd_test.go`, `cmd/themes_test.go`, `cmd/quickstart_test.go`, `cmd/validate_run_test.go`: additional edge-case coverage
  - `pkg/utils/file_test.go` (+183 lines), `pkg/utils/cjk_test.go` (+66 lines), `pkg/utils/image_test.go` (+215 lines): comprehensive utility function tests
  - `internal/plugin/external_test.go` (+496 lines): expanded plugin lifecycle and error-path tests

---

## [0.5.4] - 2026-03-23

### Added

- **Lazy loading for images**: `loading="lazy"` attribute automatically added to all `<img>` tags during post-processing for better page performance
- **SEO meta tags**: Auto-generated `<meta name="description">` and Open Graph tags (`og:title`, `og:description`, `og:type`) for each site page
- **Sitemap generation**: `sitemap.xml` automatically created during site builds for search engine indexing
- **Full-text search**: Client-side search with `search-index.json` generation, search modal (Cmd/Ctrl+K or `/`), keyboard navigation, and result highlighting
- **Dark mode toggle**: Three-way theme switcher (light/dark/system) with localStorage persistence and system preference detection
- **Breadcrumb navigation**: Breadcrumb trail showing page hierarchy on each site page
- **Right-side page TOC**: "On this page" table of contents sidebar with scroll-spy highlighting via IntersectionObserver
- **Sidebar collapse on desktop**: Desktop sidebar can be collapsed/expanded with state persisted in localStorage
- **Code block copy button**: Hover over any code block to reveal a "Copy" button with clipboard integration and visual feedback
- **Search results show chapter path**: Search results now display breadcrumb path (e.g., `Part 1 > Chapter 2`) above the title for better context
- **CJK heading IDs**: Custom heading ID transformer preserves Unicode letters, generating correct CJK-aware IDs

### Changed

- **Heading tracking via IntersectionObserver**: Replaced scroll-based heading detection with IntersectionObserver for better performance and accuracy
- **Sidebar heading depth**: Set `maxSidebarHeadingDepth` to 0, showing only chapter titles in sidebar navigation (no in-page headings)
- **Sidebar toggle behavior**: Click on expanded chapter title now collapses it (toggle behavior)
- **Resize handler debounced**: Window resize events now debounced with 200ms timeout
- **External script security**: Added `crossOrigin="anonymous"` and `referrerPolicy="no-referrer"` to dynamically loaded scripts and stylesheets

### Fixed

- **ePub zip writer resource leak**: Added `defer w.Close()` to ensure zip.Writer is always closed on all error paths
- **UTF-8 truncation in SVG cover**: Replaced byte-based string slicing with rune-based truncation to avoid splitting multi-byte characters
- **SVG XML attribute escaping**: Added missing `"` and `'` entity escaping in cover SVG generation
- **Symlink path traversal**: Added `filepath.EvalSymlinks()` to the serve path security check so symlinks pointing outside OutputDir are blocked
- **Scroll behavior on navigation**: Fixed `prefersReducedMotion` ternary always returning `'auto'` instead of `'smooth'`
- **Description truncation**: Fixed byte-based truncation that could split multi-byte UTF-8 characters in meta descriptions

---

## [0.5.3] - 2026-03-23

### Fixed

- **Invisible code block text in site/serve output**: Chroma syntax highlighter injected inline `style="background-color:#fff"` on `<pre>` elements, overriding the site CSS dark-themed text color and making code blocks unreadable (white text on white background). Fix strips chroma's inline style from `<pre>` tags during post-processing so each output format's CSS controls code block appearance.
- **Site code block color scheme**: Changed site output code blocks from dark theme (`#2d2d2d` background) to light theme (`#f6f8fa` background, `#24292e` text) matching the chroma "github" syntax highlighting palette.

### Changed

- **Documentation updates**: Updated ARCHITECTURE docs version to v0.5.2, fixed ROADMAP version section ordering, added Typst format to README "What You Get" table, replaced text comparison table with emoji icons.
- **Removed outdated NEXT-STEPS.md**: Deleted stale planning document that referenced v0.4.3 as latest.

---

## [0.5.2] - 2026-03-22

### Added

- **Search focus style and a11y focus traps**: Improved keyboard accessibility with visible focus indicators and proper focus trap management
- **Windows plugin executable resolution**: Plugin paths without file extensions now auto-resolve via `PATHEXT` on Windows (`.exe`, `.bat`, `.cmd`, `.com`)

### Changed

- **`context.Context` added to Discover API**: Config discovery functions now accept a context parameter for cancellation and timeout propagation
- **`ExtractTitleFromFile` moved to utils package**: Refactored to shared `pkg/utils` for reuse across packages
- **CI matrix simplified to Go 1.25 only**: Removed Go 1.23.x and 1.24.x from the test matrix (1.25 is the minimum supported version)
- **CI supply chain hardened**: Upgraded `actions/checkout` to v5, `codecov-action` to v5, CodeQL checkout to v5; fixed Dependabot configuration syntax

### Fixed

- **Mermaid validation nil guard**: Fixed potential nil pointer dereference in navigation during mermaid validation
- **Dependabot configuration syntax**: Corrected invalid `pull-requests.max-number` to `open-pull-requests-limit`
- **Codecov action parameter name**: Fixed `file` to `files` for `codecov-action@v5` compatibility
- **Cross-platform test paths**: Replaced hardcoded Unix paths (`/home/user/book`) with `t.TempDir()` and `filepath.Join` in config tests, fixing Windows CI failures
- **ePub test resource leak**: Added missing `defer reader.Close()` after `zip.OpenReader` in epub test

---

## [0.5.1] - 2026-03-21

### Added

- **Accordion sidebar navigation**: Expanding a chapter section now automatically collapses sibling sections at the same level, providing a cleaner GitBook-like navigation experience in both `serve` and `build --format site/html` outputs
- **Smoother sidebar transitions**: Upgraded CSS transitions to Material Design easing curves (`cubic-bezier(0.4, 0, 0.2, 1)`) for expand/collapse animations

### Fixed

- **PlantUML context propagation**: Replaced `context.Background()` with caller-provided context in PlantUML renderer, ensuring build timeout and cancellation signals propagate correctly to HTTP requests and external processes
- **Generic SUMMARY.md title filtering**: Titles like "在线阅读", "Read Online", and "Contents" are now correctly recognized as generic navigation headings and skipped during book title inference
- **book.json title priority**: When `book.json` provides a title, it is no longer overwritten by README.md inference during auto-discovery
- **Missing `migrate` command in README**: Added the `migrate` command to the "All Commands" table in both English and Chinese READMEs
- **GitLab CI lint version mismatch**: Aligned golangci-lint from v2.1 to v2.11.3 to match GitHub Actions
- **Misspelling in completion command**: Fixed `behaviour` → `behavior` in comment

---

## [0.5.0] - 2026-03-20

### Added

- **PlantUML local rendering**: `renderLocal()` now invokes a local `plantuml` CLI (auto-detected via `PATH`) or `plantuml.jar` (configurable via `PLANTUML_JAR` env or `plantuml.jar_path` config), enabling offline and air-gapped environments; mode is selected by `plantuml.use_local: true` in `book.yaml`
- **Golden test framework**: `tests/golden/` infrastructure for snapshot-based regression testing of Markdown → HTML output; `go test ./tests/golden/... -update` regenerates fixtures; initial suite covers 12 Markdown feature combinations across both PDF backends
- **`mdpress doctor` PlantUML check**: Doctor command now detects local PlantUML availability (`plantuml` CLI or `PLANTUML_JAR`) and reports installation instructions when absent

### Changed

- **Default CodeTheme now "github"**: When neither `style.code_theme` in `book.yaml` nor the selected theme specifies a code theme, the fallback defaults to `"github"` instead of leaving it unset. Existing configurations with explicit `code_theme` values are unaffected. Impact: code blocks in Markdown are now highlighted with the GitHub color scheme by default.
- **HTML `lang` attribute now uses book language**: The generated HTML templates now include `lang="{{.Language}}"` with fallback to `"en"` if not set. The book language defaults to `"zh-CN"` via `book.yaml`, so CJK projects are unaffected. This affects PDF, HTML, and ePub output rendering. Impact: browsers and assistive technologies now correctly detect document language.
- **Monospace font stack now includes CJK fonts**: Code blocks and inline code now use a dedicated CJK-aware monospace font family (`ui-monospace, 'SF Mono', Menlo, Monaco, Consolas, 'Liberation Mono', 'Courier New', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', 'Noto Sans Mono CJK SC', monospace`) instead of the generic `'Courier New', monospace`. Code blocks also no longer have a background color by default (professional book style). Impact: CJK characters in code blocks render correctly on all platforms; code styling is now cleaner without the background.
- **CI: Node.js 24 actions upgrade**: Updated `goreleaser/goreleaser-action` to v7 (Node.js 24) ahead of the 2026-06-02 GitHub deprecation deadline for Node.js 20 runners; also pinned `codecov/codecov-action` to v5
- **CI: Release workflow Docker job fix**: Removed stale "Log in to Docker Hub" step that caused every release tag to show a red check; images are now exclusively published to GHCR via `docker/login-action` with `registry: ghcr.io`

### Tests

- **Test coverage improvement** from 62.3% to ≥ 68%:
  - `internal/plantuml`: raised from 54.8% to 75%+ with `renderLocal` path tests, mock HTTP server tests for `renderServer`, and `NeedsPlantuml` edge cases
  - `internal/source`: raised from 41.2% to 62%+ covering `LocalSource`, `GitHubSource` clone path, and `ListMarkdownFiles` edge cases
  - `cmd`: raised from 47.7% to 60%+ covering `rendererHeadingsToSiteHeadings`, `pdfChapterImageOptions`, and flag propagation
- **plantuml plugin lifecycle tests**: `Init`, `Execute`, `Cleanup`, and `EnableIfNeeded` now covered, closing zero-coverage gap in `internal/plantuml/plugin.go`

### Fixed

- **`renderLocal` error path**: Replaced silent no-op stub with actionable error message guiding users to install PlantUML or set `PLANTUML_JAR`

---

## [0.4.3] - 2026-03-19

### Fixed

- **Glossary regex performance**: Pre-compile term-matching regular expressions outside the highlight loop, avoiding repeated `regexp.MustCompile` calls per term
- **README Go version**: Corrected minimum Go version from 1.24+ to 1.25+ in both English and Chinese README
- **README Docker image refs**: Updated Docker examples from `yeasy/mdpress` to `ghcr.io/yeasy/mdpress`

### Changed

- **Release CI**: Removed Docker Hub login dependency; images now publish exclusively to GitHub Container Registry (GHCR). Upgraded to `actions/checkout@v5`, `actions/setup-go@v6`, and Go 1.25.0

### Documentation

- **COMMANDS.md**: Added missing `completion` command to English command hierarchy and matrix
- **COMMANDS_zh.md**: Added missing `--cache-dir` and `--no-cache` global flags to Chinese docs
- **COMMANDS.md + COMMANDS_zh.md**: Added `--summary` build/serve flag documentation to both languages

---

## [0.4.2] - 2026-03-19

### Changed

- **Parallel pre-commit checks**: `make check` now runs lint, build, and test concurrently via `make -j3`, reducing wall-clock time significantly
- **Faster plugin timeout test**: Rewritten `TestExternalPlugin_Execute_Timeout` script to respond instantly to `--mdpress-info`/`--mdpress-hooks` queries, eliminating ~10s of query timeouts during test setup
- **Faster image download tests**: Replaced DNS-dependent invalid host test with closed httptest server (instant connection refused), eliminating ~10s DNS resolution timeout
- **Go source formatting**: Applied `gofmt` to 8 files with minor alignment fixes

---

## [0.4.1] - 2026-03-19

### Fixed

- **Typst heading off-by-one**: `# h1` now correctly maps to `= h1` instead of `== h1` in Typst backend
- **Typst list indent**: Unordered list items with leading whitespace are now correctly extracted
- **PlantUML response limit**: Server responses capped at 10 MB to prevent excessive memory usage
- **Typst input sanitization**: `sanitizeTypstValue()` prevents code injection via margin, font, and font-size config fields
- **Parallel worker panic recovery**: Worker goroutines now catch panics and convert them to errors instead of hanging the build
- **Landing page atomic write**: Multilingual landing page uses temp-file-then-rename to prevent partial writes
- **CSS load logging**: Custom CSS load failures now log the file path; successful loads emit a Debug message
- **Plugin cleanup error handling**: `CleanupAll()` now uses `errors.Join` to preserve all plugin cleanup errors instead of only the last one
- **Example config accuracy**: Fixed incorrect field names and values in `examples/book.yaml`

### Changed

- **Typst regex performance**: Promoted 3 hot-path `regexp.MustCompile` calls in converter to package-level variables
- **CI pipeline**: Upgraded to Go 1.25, actions/checkout v5, actions/setup-go v6, golangci-lint-action v9
- **Dockerfile**: Updated builder stage from Go 1.24 to Go 1.25

### Documentation

- **Architecture docs**: Updated ARCHITECTURE.md (EN + ZH) to v0.4.0 with Typst, PlantUML, and Server module sections; added parallel build and incremental build data flow diagrams
- **COMMANDS.md**: Fixed incorrect flag descriptions and removed ghost command entry
- **Typst behavior differences**: Documented Typst vs Chromium backend differences in CHANGELOG
- **Plugin metadata**: Documented that `HookContext.Metadata` map requires no sync protection (serial access only)
- **Go version badge**: Updated README badge to Go 1.25
- **Removed internal planning docs**: Removed 5 outdated internal documents (~3,400 lines)

### Tests

- **920+ new test lines** across 11 files, closing all 15 tracked test gaps (TG-1 through TG-15):
  - CJK character detection, chapter cache invalidation, image concurrent download
  - Quickstart ReadDir, Typst generator CLI and options, root flag parsing (new file)
  - Site flattenChapters, Typst replaceLinks and unclosed code blocks
  - isFenceClose boundary cases, convertImages/convertBold, deriveLanguageOutputOverride
- Test-to-code ratio improved from 1.11:1 to 1.15:1

---

## [0.4.0] - 2026-03-19

### Added

- **Typst PDF backend**: Alternative PDF generator via `--format typst`, enabling PDF generation without Chromium dependency; proof-of-concept for multi-backend architecture
- **Parallel chapter parsing**: Multi-core Markdown parsing with automatic worker pool; `MaxConcurrency` auto-detects `runtime.NumCPU()` and caps at 8 to prevent memory issues
- **Parallel format output**: Non-PDF formats (HTML, Site, ePub) now build concurrently via `errgroup`, speeding up multi-format builds
- **Build manifest system**: SHA-256 hash tracking for chapters, configuration, and stylesheets enabling incremental builds and reproducible output; tracks chapter content and metadata in `build-manifest.json`
- **PDF watermarks**: `output.watermark` and `output.watermark_opacity` configuration options (0.0-1.0, default 0.1) for document classification (e.g., "DRAFT", "CONFIDENTIAL")
- **Custom PDF margins**: `output.margin_top`, `output.margin_bottom`, `output.margin_left`, `output.margin_right` with support for multiple units (mm, cm, in, pt, px)
- **PDF bookmarks**: `output.generate_bookmarks` flag (default true) creates clickable PDF outline from heading hierarchy via Chrome's `GenerateDocumentOutline`; enables document navigation in readers
- **PDF branded footer**: Every PDF page displays a centered "Build with mdPress" footer with clickable link to GitHub project page, replacing generic watermarks
- **Expanded test coverage**: New test suites for `config` (488 lines), `pdf` (78+134 lines), `source` (177 lines), `utils/cjk` (106 lines), `utils/image` (193 lines), and `chapter_pipeline` (229 lines); 1200+ new test lines

### Fixed

- **site.go flattenChapters data loss**: Nested chapters now correctly preserve `Depth` and `Headings` fields when flattened, fixing missing sidebar indentation and in-page TOC navigation in site output
- **diagnostics.go isFenceClose logic error**: Rewritten closing fence detection to correctly accept extended closing fences (more fence chars than opening) and trailing whitespace per CommonMark spec, fixing false-positive "mermaid-unclosed-fence" diagnostics

### Changed

- **PDF default margins**: Bottom margin increased from 0mm to 10mm to accommodate branded footer; configurable via `output.margin_*` settings
- **build_run.go orchestration**: Enhanced to support manifest-based incremental builds and parallel format output dispatch
- **ROADMAP updates**: v0.3.0 and v0.3.1 marked as released; v0.4.0 milestones updated with completed features
- **Typst backend differences**: The Typst PDF backend (`--format typst`) produces native PDF without Chromium; margin units and code block rendering may differ from the Chromium backend; CJK support in Typst requires system fonts; only `_italic_` syntax is supported (not `*italic*`)

---

## [0.3.1] - 2026-03-19

### Added

- **Docker support**: Dual-image strategy with minimal (~15 MB, no PDF) and full (~300 MB, with Chromium) images; CI/CD auto-builds to Docker Hub and GHCR (`Dockerfile`, `.github/workflows/release.yml`)
- **TOC depth control**: `toc_max_depth` configuration option (default 2) limits heading levels included in the Table of Contents, reducing TOC from 90+ pages to ~12 pages for large books like docker\_practice
- **Setext heading diagnostic**: `heading-too-long` build diagnostic detects headings over 80 characters and warns about possible Setext heading misinterpretation (paragraph followed by `---` without blank line)
- **Chapter parse caching**: Incremental build acceleration via chapter-level parse caching, skipping re-parse of unchanged chapters
- **CJK zero-config PDF**: Automatic CJK font stack selection, HTML `lang` attribute, and font detection — Chinese/Japanese/Korean books produce correct PDFs without manual font configuration
- **PDF image optimization**: Dual-pass image processing with `file://` URL support for reliable local image embedding
- **ExternalPlugin test coverage**: 19 test functions covering construction, execution, timeouts, stderr capture, JSON edge cases, and metadata queries (`internal/plugin/external_test.go`)
- **README Docker installation**: Docker quick-start commands added to both English and Chinese READMEs
- **CI Docker smoke test**: Docker build verification added to the regular CI pipeline
- **CJK font detection**: Auto-detect CJK (Chinese/Japanese/Korean) characters in book content and warn if no CJK fonts are installed before PDF generation; `mdpress doctor` now checks CJK font availability (`pkg/utils/cjk.go`, `internal/pdf/generator.go`, `cmd/doctor.go`)

### Fixed

- **epub.go resource handling**: Replaced `defer Close()` with explicit `success` flag pattern — `zip.Writer.Close()` errors are now caught, partial `.epub` files are cleaned up on failure
- **migrate.go error handling**: `GetBool` errors properly returned with `fmt.Errorf` wrapping; `filepath.Rel` failures gracefully fall back to absolute paths
- **migrate.go regex compilation**: Promoted 3 regexps to package-level variables, avoiding per-call `regexp.MustCompile`
- **release.yml BUILD_TIME**: Replaced `head_commit.timestamp` (null on tag push) with reliable `$(date -u)` command
- **Context propagation**: Replaced `context.Background()` in the build pipeline with proper context threading from callers
- **WebSocket notification locking**: Snapshot client list under lock then iterate without holding the lock, preventing slow-client stalls
- **epub.go defer double-close**: Added `fileClosed` flag to prevent redundant `f.Close()` in error-path defer cleanup
- **server.go data race**: Moved `len(s.clients)` read inside the mutex in `handleWebSocket()` to prevent race detector warnings
- **server.go JSON escaping**: Replaced manual string replacement in `notifyBuildError()` with `json.Marshal()` for complete Unicode and control character escaping
- **Dockerfile non-root user**: Added `addgroup`/`adduser` and `USER mdpress` to both minimal and full images for container security best practices
- **validate.go chapter sequence**: Refactored `parseSequenceParts()` with shared `splitSequenceParts()` helper; improved Chinese title matching with `relaxedChineseTitleSequencePattern`
- **Title consistency false positives**: Chinese+Arabic mixed numbering styles (e.g. "第一章" + "1.1") no longer trigger style-mismatch warnings; common recurring titles ("本章小结", "简介") excluded from duplicate detection; directory-scoped dedup prevents cross-chapter false positives
- **Long line overflow in all outputs**: Fixed table cells, inline code, and code blocks across PDF, HTML, site, and ePub to properly wrap long text instead of truncating; changed `table-layout` from `fixed` to `auto`; added `overflow-wrap: anywhere` and `word-break` to tables, code elements, and content areas

### Changed

- **README features table**: Added Math/KaTeX and Plugin System rows to the feature comparison table
- **Promotion materials**: Replaced 7 platform-specific posts with 4 in-depth articles
- **site.go JS deduplication**: Extracted common CDN library loader helper for ensureKaTeX/ensureMermaid

---

## [0.3.0] - 2026-03-19

### Added

- **KaTeX math support**: Inline (`$...$`) and block (`$$...$$`) LaTeX math expressions rendered via KaTeX in HTML, site, and ePub output (`internal/markdown/math.go`)
- **Mermaid diagram support**: Native Mermaid diagram rendering in all HTML-based outputs; `mdpress validate --mermaid` checks diagram syntax (`cmd/validate_mermaid.go`)
- **Plugin system**: Full plugin lifecycle with external plugin loading and hook registration (`internal/plugin/external.go`, `internal/plugin/loader.go`)
- **GitBook migration tool**: `mdpress migrate` command converts GitBook projects to mdPress format (`cmd/migrate.go`)
- **GitHub Actions template**: Pre-built workflow for automated book builds in CI (`​.github/workflows/examples/mdpress-build.yml`)
- **Multi-format `all` shorthand**: `--format all` builds PDF, HTML, site, and ePub in one command

### Changed

- ePub output promoted from experimental preview to stable; improved ePub 3 structure, metadata, and stylesheet handling
- Plugin interface extended with external process and loader support
- `mdpress serve` and `mdpress build` share unified orchestrator and pipeline logic

### Fixed

- Various stability and edge-case fixes across markdown parser, renderer, TOC, and site generator

---

## [0.2.0] - 2026-03-19

### Added

- **Single-page HTML output**: `--format html` generates a self-contained HTML file for sharing and offline reading
- **Multi-page site output**: `--format site` produces a static site with sidebar navigation, one page per chapter
- **GitHub repository sources**: `mdpress build https://github.com/user/repo` clones and builds directly from GitHub, with `--branch` and `--subdir` support
- **SUMMARY.md compatibility**: Full GitBook-style SUMMARY.md support; `--summary` flag for explicit path selection
- **ePub output (experimental preview)**: `--format epub` generates ePub ebooks. Current support is experimental; full ePub 3 compliance is planned for v0.3.0
- **Multilingual builds**: When `LANGS.md` is present, build separate outputs per language directory with a landing page
- **Zero-config auto-discovery**: Run `mdpress build` in any directory with `.md` files — no `book.yaml` or `SUMMARY.md` required
- **Live preview server**: `mdpress serve` starts a local HTTP server with file watching and WebSocket auto-reload
- **CSS-only refresh**: When only CSS files change, the browser updates styles without a full page reload
- **Build error overlay**: When a build fails, the browser displays an error overlay with the failure message
- **`mdpress quickstart` command**: Create a sample project and start previewing immediately
- **`mdpress validate` command**: Validate `book.yaml` configuration and file references
- **`mdpress doctor` command**: Check Chromium/Chrome availability and project buildability
- **Multi-format builds**: `--format pdf,html` supports comma-separated format lists
- **Source abstraction layer**: `internal/source/` package with unified `Source` interface (LocalSource, GitHubSource)
- **OutputFormat interface**: `internal/output/output.go` with format registration and dispatch
- **Link rewrite package**: `internal/linkrewrite/` for consistent Markdown link rewriting across output formats
- **Git LFS detection**: Automatic detection and warning when building from repositories that use Git LFS
- **Plugin system placeholder**: `internal/plugin/plugin.go` defines Plugin interface and lifecycle hooks for v0.3.0

### Changed

- `--format` flag accepts `pdf`, `html`, `site`, `epub` and comma-separated combinations
- `build --format site` uses the full site generator instead of the simplified placeholder
- `build --output` controls output file path, directory, or filename prefix
- Multilingual outputs inject language switcher navigation
- All error messages include actionable remediation hints
- Remote image downloads retry once on transient network errors
- WebSocket protocol upgraded to JSON messages supporting reload, css-update, and build-error types
- `serve` builds to a temporary directory and atomically swaps on success; failed builds preserve the previous output
- fsnotify watcher automatically monitors newly created directories
- CONTRIBUTING.md updated to bilingual format

### Fixed

- Fixed TOC generation anomaly with deeply nested sub-chapters
- Fixed unhandled timeout in remote image base64 embedding
- Fixed GitBook-style `.md` link jumps in single-page HTML/PDF output
- Fixed GitBook-style `.md` link jumps in multi-page site output
- Added explicit annotation for Markdown links outside the build graph
- Fixed WebSocket debounce closure capturing stale event variable
- Fixed CSS-only detection race condition when multiple file types change rapidly

---

## [0.1.0] - 2026-03-15

### Added

- **Markdown to PDF conversion** via Chromium rendering engine (chromedp)
- **Full GFM support**: tables, task lists, footnotes, strikethrough, autolinks (via goldmark)
- **`book.yaml` config system**: book metadata, chapter list, style settings, output options
- **Auto-generated TOC**: built from heading hierarchy with page numbers and links
- **Cover page generation**: title, author, version, date, cover image, custom background color
- **Syntax highlighting**: powered by Chroma with 100+ language support (monokai, github, dracula, solarized-dark)
- **Multi-chapter assembly**: ordered chapter definitions with nested sub-chapters
- **Theme system**: built-in `technical`, `elegant`, and `minimal` themes
- **`mdpress themes list`** and **`mdpress themes show`** commands
- **Image handling**: local and remote images auto-embedded as base64
- **Cross-references**: figure/table IDs (`{#fig:id}`) and references (`{{ref:id}}`)
- **Headers and footers**: customizable with template variables (`{{.PageNum}}`, `{{.Book.Title}}`, `{{.Chapter.Title}}`)
- **Multiple page sizes**: A4, A5, Letter, Legal, B5
- **Custom CSS**: external CSS overrides via `style.custom_css`
- **GLOSSARY.md**: auto-highlight terms with tooltips and generate glossary appendix
- **Variable expansion**: `{{ book.title }}` and similar template variables in Markdown
- **`mdpress init`**: initialize book project with sample configuration
- **CI/CD integration**: GitHub Actions workflow support
- **Makefile**: build, test, lint, coverage, and release targets
- **Cross-compilation**: Linux (amd64/arm64), macOS (amd64/arm64), Windows (amd64)

---

[Unreleased]: https://github.com/yeasy/mdpress/compare/v0.48.0...HEAD
[0.48.0]: https://github.com/yeasy/mdpress/compare/v0.47.1...v0.48.0
[0.47.1]: https://github.com/yeasy/mdpress/compare/v0.47.0...v0.47.1
[0.47.0]: https://github.com/yeasy/mdpress/compare/v0.46.2...v0.47.0
[0.46.2]: https://github.com/yeasy/mdpress/compare/v0.46.1...v0.46.2
[0.46.1]: https://github.com/yeasy/mdpress/compare/v0.46.0...v0.46.1
[0.46.0]: https://github.com/yeasy/mdpress/compare/v0.45.2...v0.46.0
[0.45.2]: https://github.com/yeasy/mdpress/compare/v0.45.1...v0.45.2
[0.45.1]: https://github.com/yeasy/mdpress/compare/v0.45.0...v0.45.1
[0.45.0]: https://github.com/yeasy/mdpress/compare/v0.44.2...v0.45.0
[0.44.2]: https://github.com/yeasy/mdpress/compare/v0.44.1...v0.44.2
[0.44.1]: https://github.com/yeasy/mdpress/compare/v0.44.0...v0.44.1
[0.44.0]: https://github.com/yeasy/mdpress/compare/v0.43.0...v0.44.0
[0.43.0]: https://github.com/yeasy/mdpress/compare/v0.42.1...v0.43.0
[0.42.1]: https://github.com/yeasy/mdpress/compare/v0.42.0...v0.42.1
[0.42.0]: https://github.com/yeasy/mdpress/compare/v0.41.5...v0.42.0
[0.41.5]: https://github.com/yeasy/mdpress/compare/v0.41.4...v0.41.5
[0.41.4]: https://github.com/yeasy/mdpress/compare/v0.41.3...v0.41.4
[0.41.3]: https://github.com/yeasy/mdpress/compare/v0.41.2...v0.41.3
[0.41.2]: https://github.com/yeasy/mdpress/compare/v0.41.1...v0.41.2
[0.41.1]: https://github.com/yeasy/mdpress/compare/v0.41.0...v0.41.1
[0.41.0]: https://github.com/yeasy/mdpress/compare/v0.40.0...v0.41.0
[0.40.0]: https://github.com/yeasy/mdpress/compare/v0.39.0...v0.40.0
[0.39.0]: https://github.com/yeasy/mdpress/compare/v0.38.1...v0.39.0
[0.38.1]: https://github.com/yeasy/mdpress/compare/v0.38.0...v0.38.1
[0.38.0]: https://github.com/yeasy/mdpress/compare/v0.37.1...v0.38.0
[0.37.1]: https://github.com/yeasy/mdpress/compare/v0.37.0...v0.37.1
[0.37.0]: https://github.com/yeasy/mdpress/compare/v0.36.3...v0.37.0
[0.36.3]: https://github.com/yeasy/mdpress/compare/v0.36.2...v0.36.3
[0.36.2]: https://github.com/yeasy/mdpress/compare/v0.36.1...v0.36.2
[0.36.1]: https://github.com/yeasy/mdpress/compare/v0.36.0...v0.36.1
[0.36.0]: https://github.com/yeasy/mdpress/compare/v0.35.1...v0.36.0
[0.35.1]: https://github.com/yeasy/mdpress/compare/v0.35.0...v0.35.1
[0.35.0]: https://github.com/yeasy/mdpress/compare/v0.34.0...v0.35.0
[0.34.0]: https://github.com/yeasy/mdpress/compare/v0.33.0...v0.34.0
[0.33.0]: https://github.com/yeasy/mdpress/compare/v0.32.0...v0.33.0
[0.32.0]: https://github.com/yeasy/mdpress/compare/v0.31.0...v0.32.0
[0.31.0]: https://github.com/yeasy/mdpress/compare/v0.30.0...v0.31.0
[0.30.0]: https://github.com/yeasy/mdpress/compare/v0.29.0...v0.30.0
[0.29.0]: https://github.com/yeasy/mdpress/compare/v0.28.0...v0.29.0
[0.28.1]: https://github.com/yeasy/mdpress/compare/v0.28.0...18df879d
[0.28.0]: https://github.com/yeasy/mdpress/compare/v0.27.0...v0.28.0
[0.27.0]: https://github.com/yeasy/mdpress/compare/v0.26.1...v0.27.0
[0.26.1]: https://github.com/yeasy/mdpress/compare/v0.26.0...v0.26.1
[0.26.0]: https://github.com/yeasy/mdpress/compare/v0.25.1...v0.26.0
[0.25.1]: https://github.com/yeasy/mdpress/compare/v0.25.0...v0.25.1
[0.25.0]: https://github.com/yeasy/mdpress/compare/v0.24.1...v0.25.0
[0.24.1]: https://github.com/yeasy/mdpress/compare/v0.24.0...v0.24.1
[0.24.0]: https://github.com/yeasy/mdpress/compare/v0.23.1...v0.24.0
[0.23.1]: https://github.com/yeasy/mdpress/compare/v0.23.0...v0.23.1
[0.23.0]: https://github.com/yeasy/mdpress/compare/v0.22.0...v0.23.0
[0.22.0]: https://github.com/yeasy/mdpress/compare/v0.21.0...v0.22.0
[0.21.0]: https://github.com/yeasy/mdpress/compare/v0.20.1...v0.21.0
[0.20.1]: https://github.com/yeasy/mdpress/compare/v0.20.0...v0.20.1
[0.20.0]: https://github.com/yeasy/mdpress/compare/v0.19.0...v0.20.0
[0.19.0]: https://github.com/yeasy/mdpress/compare/v0.18.0...v0.19.0
[0.18.0]: https://github.com/yeasy/mdpress/compare/v0.17.17...v0.18.0
[0.17.17]: https://github.com/yeasy/mdpress/compare/v0.17.16...v0.17.17
[0.17.16]: https://github.com/yeasy/mdpress/compare/v0.17.15...v0.17.16
[0.17.15]: https://github.com/yeasy/mdpress/compare/v0.17.14...v0.17.15
[0.17.14]: https://github.com/yeasy/mdpress/compare/v0.17.13...v0.17.14
[0.17.13]: https://github.com/yeasy/mdpress/compare/v0.17.11...v0.17.13
[0.17.11]: https://github.com/yeasy/mdpress/compare/v0.17.10...v0.17.11
[0.17.10]: https://github.com/yeasy/mdpress/compare/v0.17.9...v0.17.10
[0.17.9]: https://github.com/yeasy/mdpress/compare/v0.17.8...v0.17.9
[0.17.8]: https://github.com/yeasy/mdpress/compare/v0.17.7...v0.17.8
[0.17.7]: https://github.com/yeasy/mdpress/compare/v0.17.6...v0.17.7
[0.17.6]: https://github.com/yeasy/mdpress/compare/v0.17.5...v0.17.6
[0.17.5]: https://github.com/yeasy/mdpress/compare/v0.17.4...v0.17.5
[0.17.4]: https://github.com/yeasy/mdpress/compare/v0.17.3...v0.17.4
[0.17.3]: https://github.com/yeasy/mdpress/compare/v0.17.1...v0.17.3
[0.17.1]: https://github.com/yeasy/mdpress/compare/v0.17.0...v0.17.1
[0.17.0]: https://github.com/yeasy/mdpress/compare/v0.16.10...v0.17.0
[0.16.10]: https://github.com/yeasy/mdpress/compare/v0.16.9...v0.16.10
[0.16.9]: https://github.com/yeasy/mdpress/compare/v0.16.8...v0.16.9
[0.16.8]: https://github.com/yeasy/mdpress/compare/v0.16.7...v0.16.8
[0.16.7]: https://github.com/yeasy/mdpress/compare/v0.16.6...v0.16.7
[0.16.6]: https://github.com/yeasy/mdpress/compare/v0.16.5...v0.16.6
[0.16.5]: https://github.com/yeasy/mdpress/compare/v0.16.4...v0.16.5
[0.16.4]: https://github.com/yeasy/mdpress/compare/v0.16.3...v0.16.4
[0.16.3]: https://github.com/yeasy/mdpress/compare/v0.16.2...v0.16.3
[0.16.2]: https://github.com/yeasy/mdpress/compare/v0.16.1...v0.16.2
[0.16.1]: https://github.com/yeasy/mdpress/compare/v0.16.0...v0.16.1
[0.16.0]: https://github.com/yeasy/mdpress/compare/v0.15.0...v0.16.0
[0.15.0]: https://github.com/yeasy/mdpress/compare/v0.14.0...v0.15.0
[0.14.0]: https://github.com/yeasy/mdpress/compare/v0.13.0...v0.14.0
[0.13.0]: https://github.com/yeasy/mdpress/compare/v0.12.0...v0.13.0
[0.12.0]: https://github.com/yeasy/mdpress/compare/v0.11.0...v0.12.0
[0.11.0]: https://github.com/yeasy/mdpress/compare/v0.10.0...v0.11.0
[0.10.0]: https://github.com/yeasy/mdpress/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/yeasy/mdpress/compare/v0.8.5...v0.9.0
[0.8.5]: https://github.com/yeasy/mdpress/compare/v0.8.4...v0.8.5
[0.8.4]: https://github.com/yeasy/mdpress/compare/v0.8.3...v0.8.4
[0.8.3]: https://github.com/yeasy/mdpress/compare/v0.8.2...v0.8.3
[0.8.2]: https://github.com/yeasy/mdpress/compare/v0.8.1...v0.8.2
[0.8.1]: https://github.com/yeasy/mdpress/compare/v0.8.0...v0.8.1
[0.8.0]: https://github.com/yeasy/mdpress/compare/v0.7.15...v0.8.0
[0.7.15]: https://github.com/yeasy/mdpress/compare/v0.7.14...v0.7.15
[0.7.14]: https://github.com/yeasy/mdpress/compare/v0.7.13...v0.7.14
[0.7.13]: https://github.com/yeasy/mdpress/compare/v0.7.12...v0.7.13
[0.7.12]: https://github.com/yeasy/mdpress/compare/v0.7.11...v0.7.12
[0.7.11]: https://github.com/yeasy/mdpress/compare/v0.7.10...v0.7.11
[0.7.10]: https://github.com/yeasy/mdpress/compare/v0.7.9...v0.7.10
[0.7.9]: https://github.com/yeasy/mdpress/compare/v0.7.8...v0.7.9
[0.7.8]: https://github.com/yeasy/mdpress/compare/v0.7.7...v0.7.8
[0.7.7]: https://github.com/yeasy/mdpress/compare/v0.7.6...v0.7.7
[0.7.6]: https://github.com/yeasy/mdpress/compare/v0.7.5...v0.7.6
[0.7.5]: https://github.com/yeasy/mdpress/compare/v0.7.4...v0.7.5
[0.7.4]: https://github.com/yeasy/mdpress/compare/v0.7.3...v0.7.4
[0.7.3]: https://github.com/yeasy/mdpress/compare/v0.7.2...v0.7.3
[0.7.2]: https://github.com/yeasy/mdpress/compare/v0.7.1...v0.7.2
[0.7.1]: https://github.com/yeasy/mdpress/compare/v0.7.0...v0.7.1
[0.7.0]: https://github.com/yeasy/mdpress/compare/v0.6.9...v0.7.0
[0.6.9]: https://github.com/yeasy/mdpress/compare/v0.6.8...v0.6.9
[0.6.8]: https://github.com/yeasy/mdpress/compare/v0.6.7...v0.6.8
[0.6.7]: https://github.com/yeasy/mdpress/compare/v0.6.6...v0.6.7
[0.6.6]: https://github.com/yeasy/mdpress/compare/v0.6.5...v0.6.6
[0.6.5]: https://github.com/yeasy/mdpress/compare/v0.6.4...v0.6.5
[0.6.4]: https://github.com/yeasy/mdpress/compare/v0.6.3...v0.6.4
[0.6.3]: https://github.com/yeasy/mdpress/compare/v0.6.2...v0.6.3
[0.6.2]: https://github.com/yeasy/mdpress/compare/v0.6.1...v0.6.2
[0.6.1]: https://github.com/yeasy/mdpress/compare/v0.6.0...v0.6.1
[0.6.0]: https://github.com/yeasy/mdpress/compare/v0.5.4...v0.6.0
[0.5.4]: https://github.com/yeasy/mdpress/compare/v0.5.3...v0.5.4
[0.5.3]: https://github.com/yeasy/mdpress/compare/v0.5.2...v0.5.3
[0.5.2]: https://github.com/yeasy/mdpress/compare/v0.5.1...v0.5.2
[0.5.1]: https://github.com/yeasy/mdpress/compare/v0.5.0...v0.5.1
[0.5.0]: https://github.com/yeasy/mdpress/compare/v0.4.3...v0.5.0
[0.4.3]: https://github.com/yeasy/mdpress/compare/v0.4.2...v0.4.3
[0.4.2]: https://github.com/yeasy/mdpress/compare/v0.4.1...v0.4.2
[0.4.1]: https://github.com/yeasy/mdpress/compare/v0.4.0...v0.4.1
[0.4.0]: https://github.com/yeasy/mdpress/compare/v0.3.1...v0.4.0
[0.3.1]: https://github.com/yeasy/mdpress/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/yeasy/mdpress/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/yeasy/mdpress/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/yeasy/mdpress/releases/tag/v0.1.0
