# Edit and publish on macOS

The mdPress desktop app opens Markdown files and book folders on your Mac. You can try the whole workflow with a sample before opening your own files. See [Installation](../getting-started/installation.md#homebrew-macos) for the Homebrew command.

## Open a manuscript

- Choose **Try Writing a Book…** on the welcome screen or **File → Create from Sample…**. Choose a folder for the copy. Edit and save the preface. Choose **File → Export Sample Book as HTML**, check the four chapters, save and open the result. To read without making a copy, choose **File → Open Sample Book**.
- For your own book, choose **File → Open…** (⌘O) and select the folder containing its chapters and images. The welcome screen shows the covers of your recent books, folders, and knowledge bases for one-click reopening. You can also drag a folder or a file from Finder onto the app icon or into any window. A drop opens in a new tab, or in the empty tab. A file from a project that is already open opens in that project. Hold ⌥ while dropping to replace the current tab’s document. Untitled drafts stay open, and the dropped file opens in another tab. A book you opened before shows its pages at once, at the place you left. mdPress then checks the files behind them and updates the pages in place if something changed. The pages are kept in the [cache](../reference/cli-commands.md#cache-info--cache-clear) on this Mac. **Clear Reading History…** deletes them too.
- To start writing in a new project, choose **New Blank Manuscript…** (⇧⌘N).
- To turn web pages, PDFs, or EPUBs into a manuscript, choose **File → Import as Markdown…**. Enter web addresses, one chapter per line, or choose files or a folder, or drop them on the sheet. If an EPUB, PDF, or HTML page is open, it is already chosen. Several documents become one book in the listed order, which you can change by dragging; a document with several chapters becomes a part. mdPress saves the chapters and images in a new folder and opens it, ready to edit and export. When importing local HTML, mdPress copies images only from the page’s folder and its subfolders. Remote images stay linked. A PDF is rebuilt from its layout, and pages without a text layer, such as scans, are read with text recognition on your Mac. Images, tables, and formulas in a PDF are not converted, so compare the result with the original. On Windows, macOS, and Linux, [`mdpress import`](../reference/cli-commands.md#import) imports PDFs by page and uses Tesseract for scans.

The app opens new books and documents in tabs in the same window. To switch books, click the book's name at the top of the sidebar, or **Open Books** in the toolbar when no sidebar shows; the same menu has **Open…**, **New Tab**, **Duplicate Tab**, and **Open Side by Side**. Choose **Show Tab Bar** there to bring back the row of window tabs. Books open with **Contents** on the left, where parts and folders of chapters fold and unfold. Select **Project Files** at the top of the sidebar to see drafts and other files on disk while keeping your place. Use **On This Page** to jump between headings, and **Settings → Reading** to adjust the font, size, line spacing, and line length. You can also open PDF, EPUB, plain text, and local HTML to read alongside a manuscript.

When you open a single HTML file exported by mdPress on Mac, you can also adjust its text in **Settings → Reading**. Reopening the file restores your place. Reflowable EPUB chapters keep the book's own typefaces and colors by default. Fixed-layout pages retain their original layout.

Choose **File → New Markdown File** (⌘N), or double-click an empty part of the tab bar when it shows, to start typing in an untitled Markdown tab. It opens in Live Preview; ⌘E switches to the Markdown source and back. Press ⌘S to choose where to save it. The status bar also offers **Save…** and shows word and character counts. A level-one heading near the start of the draft suggests a filename. If the name is taken, mdPress tries adding a number. Closing a draft with unsaved text asks whether to save it. Right-click the tab bar for **New Tab**, or right-click a tab to close it or move it to a new window.

Hold ⌘ by itself briefly to see shortcuts available in the current window. Release ⌘ to hide them. While reading a book, press ⌥⌘← or ⌥⌘→ for the previous or next chapter; a bare arrow key only moves the caret. In a wide window, choose **View → Two Pages** to read a book as two facing pages, and turn them with ← / →, Space or a swipe sideways. The sections of a chapter follow one another, and only a new chapter starts on a new page. A chapter that fits on one page stands in the middle. Click the text to edit it right there; as it grows, it runs on over the page. The first time a window has room for two pages, the status bar says so once; click the hint to switch. The option is also in **Settings → Reading**. [How two pages turn](output-formats.md#two-facing-pages). To number the lines of the text in the margin, choose **View → Line Numbers in Text**. [How lines are counted](output-formats.md#line-numbers)

Choose **Help → Keyboard Shortcuts** to see the list any time.

Click the red close button or press ⌘W to close the window or tab. mdPress keeps running after you close the last window. Click its Dock icon to open a new window, or press ⌘Q to quit.

Each document you open in a book gets a tab above the page, as in a code editor. A single click in the sidebar shows a document in the preview tab, in italics, which the next click reuses; double-click it, in the sidebar or on its tab, or start editing, and it keeps its own tab. Right-click a sidebar entry for **Open in New Tab**, and right-click a tab to close it, close the others, or turn off **Single Click Opens a Preview Tab** so every click opens its own tab. Drag tabs to reorder them. ⇧⌘] and ⇧⌘[ move between them, ⇧⌘T reopens the one you closed, and ⌘[ and ⌘] go back and forward through the documents you opened.

Choose **Duplicate Tab** from the book menu or the tab bar to open the same file in another tab. The two tabs keep separate drafts. After you save in one tab, the other reloads in place if it has no unsaved changes.

On a wide window, choose **Open Side by Side on Right** from the book menu, or right-click a tab in the tab bar. Scroll either document independently, drag the divider to adjust the widths, and use **Exit Split View** in the toolbar to return to a single pane. Both tabs keep their reading positions.

In **Settings → General → Startup**, choose whether to reopen the last document, open a blank tab, or ask on startup. After mdPress installs an update and restarts, it reopens the document you were working on at its saved position. Opening a file from Finder still opens that file.

### A folder of books

Open a folder whose subfolders are books, and mdPress shows a shelf of their covers. A subfolder is a book when it has `book.yaml`, `SUMMARY.md`, `book.json`, `LANGS.md`, `mkdocs.yml` or `.gitbook.yaml`. Books can also sit one level deeper, such as `tech/go`; the folder between them, `tech`, becomes a heading. Folders that are not books stay off the shelf. A book without a cover gets a cloth binding with its title.

- **Open a book.** Click its cover. To return, press ⇧⌘B, choose **Go → Back to Shelf**, or click the grid button in the toolbar or the shelf's name above the page. Books you have begun come first, with your progress and last chapter.
- **Find a book.** Start typing, or press ⌘F. The search looks at titles, headings and folder names; several words can come in any order. Press Esc to clear it. The arrow keys move between books and Return opens one.
- **Arrange the shelf.** The **…** button sorts by recent reading or by name. The button beside it switches between covers and a list.
- **See everything in the folder.** Choose **View → Show as Folder** for the file tree, and **View → Show as Shelf** to go back. mdPress remembers your choice for each folder.

When a folder holds more code projects than books, mdPress opens it as a folder and offers the shelf above the page. Close the offer and it does not come back for that folder; **View → Show as Shelf** still works. A book whose settings or outline can't be read stays on the shelf and tells you why when you open it.

The shelf follows changes in the folder. It only reads: it never moves, renames or rewrites your folders. To publish the same folder as a website, see [`mdpress serve`](../reference/cli-commands.md#serve).

### Focus reading

Choose **View → Focus Reading** (⌥⌘F). The tabs, the path bar, the status bar and the sidebar step aside, and the window goes full screen with the text alone. The words you are reading stay in place. On a wide screen, add **Two Pages**: the pages take the freed height too. It works the same while you edit Markdown or read a PDF or an EPUB.

- Move the pointer to the top of the screen for the menu bar and the toolbar; they go when it leaves. Press ⌃⌘S to have the sidebar for a while.
- Press Esc or ⌥⌘F again, or click **Leave Focus Reading** in the toolbar, to return. Leaving the full screen with the green button does the same. With text selected or search results marked, Esc clears those first. In the editor's Vim mode Esc belongs to the editor, so press ⌥⌘F to leave.
- A window that was in full screen before stays there afterwards. Its toolbar does not come with the pointer then; use the menus and shortcuts.
- The tabs of a window enter and leave together. Notes, bookmarks or the assistant stay beside the text if they were open.

## Edit and save a chapter

Click the text in an editable book or Markdown file to edit it in place. The text stays where it was, with the typography and line breaks of the page. Click right beside a Markdown mark, such as on the first letter of a bold word, or move the caret there with the arrow keys, to show the mark. In a book, the links mdPress adds to figures, tables, and glossary terms, footnote numbers, and code highlighting also stay as they are. The fences of a code block stay hidden: move the caret above its first line to change the language. Press ⌘Return or click another paragraph to finish the current edit. Return starts a new paragraph. Backspace at the start of a paragraph joins it to the end of the one before, and Delete at its end brings up the one after; Undo parts them again. In a callout or a quote, a new paragraph stays inside it, and Backspace joins it to the one above. With automatic saving on, clicking a page margin saves and closes the inline editor; clicking the blank area after a line of the paragraph you are editing puts the caret at the end of that line. Select text and start typing to replace it in place. Click a Mermaid diagram to edit its code in place: the diagram is drawn again below the code as you type. In two facing pages the diagram stays where it is and the code opens over the facing page. If Mermaid cannot read the code, the last drawing stays and the reason shows below the code. In the Markdown editor, a Mermaid block shows its diagram until you click it. In a Markdown file, use ⌘E to switch between Live Edit and Source. Use **Reveal Current File** in the sidebar to locate the chapter among the project files.

In a book, click a cell to edit a table where it stands. The table keeps its look and its column widths, and only the rows you change are written to the Markdown.

- **Tab** and **Shift+Tab** go to the next and the previous cell, and **Return** to the cell below. Either one adds a row at the end of the table. **Shift+Return** breaks the line inside a cell, and the arrow keys move from cell to cell.
- The handles at the row and the column with the caret open a menu to insert, move, align or delete, and dragging one moves its row or column. On the keyboard, ⌥F10 opens the row menu, ⌥↑ / ⌥↓ moves the row, and ⌥⇧↑ / ⌥⇧↓ adds a row above or below.
- Drag across cells, or press ⌘A twice for the whole table, to select cells. Copy, cut or clear them, or paste cells from a spreadsheet, a web page or another table: rows and columns are added as needed.
- ⌘Z goes back through the whole table, not only the current cell.
- Choose **Edit Markdown source** in either menu to edit the table's Markdown, and **Back to table** to return.

These controls work in both Live Preview and Markdown source.

- **Format text.** Select text and press ⌘B for bold, ⌘I for italic, ⇧⌘C for inline code, or ⇧⌘X for strikethrough. Use ⌥⌘1 through ⌥⌘6 for headings. Repeat the shortcut to remove the formatting. The **Markdown** menu also offers lists and block quotes.
- **Write callouts.** Live Preview draws [callouts](markdown-extensions.md) such as `> [!TIP]` with their icon and color. Click in one to edit it; the line with the cursor shows its Markdown marks. The default title is in the language of the file's text, which can differ from the language set for a book.
- **Add a link.** Select text, press ⌘K and paste a URL. If you select a URL first, ⌘K lets you type the link label instead. Press ⌘K inside a link to edit its destination.
- **Insert images.** Save the document first, then drag images from Finder or paste a screenshot with ⌘V. Images in the project use relative paths. External images and screenshots go into `images/` beside the document. Drop up to 20 images totaling 64 MB, with a limit of 16 MB and 32 megapixels per image. Undo removes the Markdown and leaves the image available to other chapters.
- **Adjust the layout.** Live Preview limits line length by default. Turn off **View → Editor → Readable Line Width** for wide tables. Use ⌘+ and ⌘− to make the text larger or smaller, and ⌘0 to reset. The lines break anew; the column and the pictures keep their size. In an EPUB the pictures change with the text. The editor and the reader remember separate levels.

In a file with headings, **Outline** opens on the right. Drag its header to move it as close as the text column, or drag the lower-left handle to change its width and height. Long outlines open taller by default. Use the toolbar outline button to show or hide it without changing the text layout. In a narrow window, the button opens a temporary outline that you can also resize.

In an editable book, click a link in the text to edit its Markdown in place. Hold ⌘ while clicking to follow the link. This includes the links mdPress adds to figure and table references and to glossary terms. If automatic saving is off and the current edit has changes, choose whether to save, keep the draft, or cancel the jump.

Markdown saves to the original file shortly after you stop typing. To change this, open **Settings → Editing → Automatically Save Markdown**. Press ⌘S to save immediately, or choose **File → Save All Chapters** to save every open chapter.

If another app changes the file you're viewing and you have no unsaved changes, mdPress shows the new text. The changed text fades in, what it pushes away glides to its new place, and the rest stays still. In the live editor your cursor, folded sections and the line you are writing stay where they are, and Undo still takes back only what you typed. If your Markdown tab has an unsaved draft, automatic saving pauses and you choose which version to keep. **Compare Versions…** shows both first. You can also save the draft as a new file.

### Go back to an earlier version

Choose **File → Version History…** to see earlier versions of the Markdown file on screen. Each one shows what has changed since. **Restore This Version** puts it back into the file, and the text it replaces is kept too, so you can undo a restore the same way.

mdPress keeps a version when:

- another app, such as a coding agent, changes a Markdown file in the open folder, even one you haven't opened;
- you edit a file in mdPress. While you go on typing, it keeps one version about every 10 minutes;
- you discard a draft, overwrite a file with your draft, or restore a version.

Versions stay on this Mac, outside your folders, for 30 days and up to 200 MB in total, oldest removed first. To turn this off or delete them all, open **Settings → Editing → Version History**.

Version history is a safety net, not a backup. It misses changes made while the folder isn't open in mdPress, and several quick changes by another app can end up as one version. In files over 1 MB, or in folders with more than 48 MB of text, only files you have open are sure to be covered.

## Export a copy

When you enter source from a book, press ⌘E again to return to the same chapter and position. A single file still switches between source and live editing. Use the outline to add a chapter after the current one. Keep separate drafts as files. Press ⇧⌘K for **Insert Cross-Reference…** and search for a chapter, heading, figure or table. The editor inserts relative links to headings and numbered references to figures and tables. **File → Undo Last Batch Edit…** reviews the last terminology or link changes using local history. Files that changed, are in use or have no saved version are skipped.

1. Choose **File → Export…** (⇧⌘E). Select the whole book or just the current manuscript.
2. Choose a single HTML file to send to a colleague, a website folder for hosting, PDF for printing, or EPUB for an e-reader. PDF export needs no browser: when Chrome or Chromium is not installed, the app prints the book with the WebKit built into macOS, with its links, bookmarks and table of contents page numbers. A PDF printed this way is not tagged for screen readers.
3. Review the destination and any warnings. You can jump to a missing image or broken link and fix it before exporting. When you choose several formats, the panel shows where each will be saved.
4. Open the exported file. For a website, choose **Preview Website** to open the generated folder's `index.html`.

In a plain folder, choose **Selected Files** and check manuscripts in reading order. With an existing outline, expand the inventory and use **Add to Outline…** to review a change. Leave the list unchanged to exclude those files.

Check the byline and its source, especially a sample name or a Git identity. You can export anonymously or use a custom name. Remembering it applies to this project on this Mac. For linked files, choose **As written**, **References only** or **Include originals**. A page link still delivers the entire file if attached. PDF keeps local file labels, so the attachment options are hidden when PDF is the only format. Export the same scope again to compare chapters, byline and attachments. Repeat the check if a source changed.

Before exporting, restore missing chapters or correct the outline. If a download cannot be packaged, fix its link or choose **References Only**. When replacing an earlier edition, choose a different filename if the book links to the destination as a source or if the destination changes during export.

To print what you are reading, choose **File → Print…** (⌘P). A book page or HTML or EPUB chapter prints without the sidebar and toolbars, a PDF prints its pages, with the translations that are showing, and a Markdown file or plain text prints as text, including in the Markdown editor. **File → Page Setup…** (⇧⌘P) sets the paper size and orientation. For the whole book as one document, export a PDF instead.

To check the whole project in advance, open **File → Publish Check**. Use **Organize Project** to review and add a draft that is missing from the outline. To rename a Markdown file, choose **Move or Rename** from its context menu and review the affected links before applying the change.

**File → Publish with GitHub Pages…** lets you review the repository, deployment branch, sources, and proposed workflow before writing it locally. Commit and push the reviewed files, then choose GitHub Actions in Pages settings. Deployment is manual by default. Whole-book workflows skip the app's working notes folders. To publish a working note on its own, open it and select it as the source in the wizard.

## Share a book on your local network

Open a manuscript with an explicit chapter list and choose **File → Publishing → Share on Local Network…**. Start sharing and copy the link for readers on your trusted local network. The link shows a read-only copy of the saved chapters. The defaults are five simultaneous visitors and two hours.

The book window shows the visitor count while sharing is on. A visitor's place is released when their last reading page closes, or after one minute in the background. Choose **Stop Sharing** to end access immediately. Closing the book, quitting mdPress, changing networks, or reaching the time limit also ends the share.

## Find a passage or take notes

- **Find a file or passage.** Use the toolbar magnifying glass or ⌘F to find text in a book or document. Click the magnifying glass again or press Esc to close book search. Open **Quick Open** (⇧⌘O) to search by file, chapter, or text. Use the arrow keys to select a result. Press Return to open it or ⌘↩ to edit its Markdown source. For a CSV or TSV file, a text result opens the matching cell's source text. Use **Open in Default App** for a spreadsheet view.
- **Look up, translate, or ask.** Select text in a book or a Markdown preview, and a row of small, faint icons appears above it; they turn clear and show their names under the pointer. The first one is **Copy**. For a word, choose **Look Up** for the dictionary. Choose **Translate** to see a translation in place (macOS 14.4 or later), or **Ask** to ask the AI model chosen in **Settings → AI** about the selection; the question, the selection, and its paragraph are sent to that provider. For a passage, **Ask** also offers **Check the Facts**: the model searches the web for the facts and figures in the passage and answers with a verdict (supported, partly supported, not supported, or can't verify), a few points on what the sources say, and the sources as links. Web search works with OpenAI (API key), Anthropic Claude and Google Gemini, and the provider may bill each search; with other providers, or if the search fails, **Check Without the Web** checks against the model's own knowledge and says so. In a book, the bar also offers **Highlight** and **Note**, and **Save as Note** keeps an answer beside the passage. The same actions are in the **Edit** menu, and ⌃⌘D looks up the selection as elsewhere on the Mac. Press Esc to clear the selection.
- **Read in your own language.** See [Translate as you read](#translate-as-you-read).
- **Ask the book.** Click **Book Assistant** in the toolbar or press ⌘J to ask a question about the whole book, or choose **Summarize this chapter** to ask about the chapter you are reading. With other books open in tabs, set **Search** to **All Open Books** to ask across all of them. mdPress finds the passages that answer it on your Mac, and only your question and those passages go to the model chosen in **Settings → AI**. The answer cites them by number: click a number or a source to read the passage in the book. The answer appears as it is written; click Stop to keep what is there so far. Press Return to ask, or Option-Return to start a new line. Conversations are kept for each book: the latest are listed when you open the panel, and the clock button lists them all, to reread or carry on. Drag the panel's left edge to make it wider.
- **Mark your place.** Press ⌘D to bookmark a location. Select a passage to highlight it or add a note through **Reading Notes**. You can jump back to the passage, or export your notes as Markdown with the button at the top of the panel: they are sorted by chapter and section in reading order. In the **Graph**, switch to **Notes** to see them as a mind map: the book, its chapters, the sections, and a card for each highlight and note in reading order. Click a card to read the passage, or choose **Export as OPML…** to open the map in XMind, MindNode or an outliner. Bookmarks and notes stay on this Mac.
- **See what a section connects to.** Click **Section Relations** in the toolbar to open a panel beside the reader. As you read, it lists the places that link to the section you are in, the places it links to, chapters it names without a link, sections in other chapters that cover the same ground, and your highlights in the chapter. Click an entry to go there, and press ⌘[ to come back. It is worked out on your Mac from the book itself. While you read, the app prepares this in the background at low priority, along with the passages the Book Assistant searches and the concepts in the Graph, so they open ready; after a save they update in place. It does less in Low Power Mode, and you can turn it off in **Settings → Reading → Book Knowledge**.
- **Add the links a book is missing.** In a project, click **Add Links…** under the places Section Relations lists as named but not linked, or choose **File → Organize → Suggest Links…**. The app finds where the text names another chapter or section without linking to it: the first mention in each file, in running text only, never in code, headings or existing links. A name in Title Case counts only when it is written in its capitals, so an ordinary phrase isn't taken for a title. Review the list, untick any you don't want, and click **Add Links**: only those names in the Markdown files become links, a file with unsaved changes is left alone, and **Undo** in the message that follows takes them out again.
- **Check the whole book like an editor.** In a project, choose **File → Organize → Check Book…**. The app reads the running text of every chapter and lists three things: a name spelled more than one way, such as `Github` where most of the book writes `GitHub`; a section named before the chapter that explains it, without a link; and glossary terms no chapter uses. Code, headings, addresses and words in capitals are left out, and a different first letter doesn't count, since that is how sentences begin. Tick the fixes to make and click **Make Changes**: only those words change in the Markdown files, and **Undo** in the message that follows takes them back. **Show in Glossary** opens an unused term so you can use it or remove it.
- **Have AI write knowledge pages.** With an AI provider connected in Settings, click **Write Knowledge Pages…** at the foot of the Section Relations panel. The panel shows how many chapters will be sent and about how many tokens that takes; you can write only the chapter you are in, or the whole book. The model writes a short summary of each chapter and notes on the concepts it explains, and every sentence cites the passage it comes from: click one to read it. Section Relations then shows the chapter's summary and concepts, marked **AI**, with the other chapters that explain each concept, and the Book Assistant uses the pages to find the passages that answer a question. The pages are kept on your Mac, outside the book, and the book is never changed. When you edit a chapter, the panel says so, and updating rewrites only the chapters that changed. You can stop at any time and keep the chapters already written.
- **Explore connections.** Open **Graph** from the View menu or the book's home page. **File Links** shows links between files. **Knowledge** shows concepts and the passages that mention them. Select an entry to read its source. In a book, switch the Graph to **Matrix** to see every concept against the chapters: each cell is darker the more a chapter discusses the concept, so you can see which ideas run through the whole book and which stay in one chapter. Hover over a cell to name it, and click it to read its passages. Once AI has written knowledge pages, switch to **Pages** to read them all: each chapter's summary and concepts, and each concept as every chapter explains it. Search finds a word in any page, and a concept that is also in the graph has **Show in Graph**. Selecting a concept in the graph shows what its knowledge page says. The app builds the graph on your Mac.
- **Check your understanding.** Once a chapter has a knowledge page, click **Check Your Understanding** on the page in the Graph's **Pages**, or in the Section Relations panel while you read. The model makes five questions on the chapter's main ideas from the passages its page cites: three multiple choice, checked on your Mac as you answer, and two to answer in your own words, which the model checks against those passages and replies with what you got and what you missed. Every question has **Read the Passage**, and a written one also shows a **Model Answer**. Your answers are kept, so the chapter's page shows how you did; **Answer Again** clears them, and **New Questions** asks about other things. The button shows about how many tokens making questions takes. Questions and answers are kept on your Mac, outside the book, and a chapter that changes gets new questions. A chapter with no knowledge page yet gets one written first, in the same step. When you reach the end of a chapter, a short message offers its questions once; turn this off in **Settings → Reading**. Keys 1–4 answer a choice question, and ⌘↩ checks a written answer. After you open a passage from the Graph, **Back** (⌘[) returns to the Graph where you left it.

Use **Save to Project Notes** beside a reading annotation to write a searchable Markdown note that links to the original section.

## Translate as you read

Open a Markdown book, an HTML page or an EPUB in another language and press ⌃⌘T, or click the speech bubble in the toolbar and choose how to read it:

- **Bilingual** puts the translation below each paragraph of the original.
- **Translation** shows the translation alone, in the place of the original.
- **Original** brings back the page as it was.

The passages on screen are translated first, then the rest of the chapter. Layout, links, images, tables and formulas stay as they are, and code is not translated. The place you are reading keeps still as translations come in. When you near the end of a chapter, the next one is translated so that it is ready when you turn to it.

Under **Translate Into**, choose one of 20 languages; the first time it is your Mac's language. Under **Translate With**, choose what does the work:

- **System Translation** runs on your Mac, needs no key and sends nothing out. It requires macOS 15 or later, and macOS may ask to download a language first. It suits getting the sense of a text.
- **AI Model** uses the provider and model chosen in **Settings → AI**. The text of the chapters you read, and of the next one, goes to that provider, which may bill you for it. mdPress asks before the first time with each provider and address.
- **Automatic** uses the AI model when one is set up, and System Translation otherwise. Before macOS 15, only the AI model is available.

Translations are kept on this Mac, so a chapter opens translated the next time, and after an edit only the changed paragraphs are translated again. **Translate This Chapter Again** starts the chapter afresh. **Remove This Book’s Translations** deletes them all. The book's own files never change, and an exported copy has no translations.

You can select, copy, look up and ask about translated text (macOS 14 or later). Highlights and notes belong to the original, so switch to **Bilingual** or **Original** to add them.

A PDF is translated page by page: the pages on screen first, then the next one. Each translation takes the place of its paragraph, in smaller type where room is short, and the toolbar button brings back the original at any time. Bold, italic, code type and coloured words stay so, but underlines are lost. Tables are translated cell by cell and keep their alignment, shading and rules. A PDF has no bilingual view. Formulas, code, words in figures, rotated pages and scans without a text layer stay as they are, and so do paragraphs that contain a formula and paragraphs or cells whose translation does not fit. Selection follows the original. With translation on, switch search between the original and translated passages. Select text and use the excerpt action to review the original or the translated paragraph, copy it with its source and page, or insert it into an open Markdown manuscript in the project. The PDF stays unchanged.

## Optional AI tools

In **Settings → AI**, choose a provider and model. For a local Ollama server, enter `http://localhost:11434/v1` and an installed model ID. **Test Connection** checks the model list. When polishing selected text or extracting relationships for the graph, review the provider and passages before sending them. You can compare the proposed wording with the original before applying it.

Open **Review Relationships** in the graph to accept or reject proposed relationships with evidence. Those decisions and synonym merges stay with the project. A changed source passage returns the affected relationship to review.

Use **File → Organize → Organize Notes…** to check for duplicates or group Markdown notes by topic in batches. Review excerpts before sending them to a model. Choose which groups to draft, retry failed groups individually, and compare drafts with their sources before creating them. Reopen the organizer to continue, or use **History** to undo a completed batch.

To connect OpenRouter in **Settings → AI**, select **Browser Sign-In** and **Continue in Browser…**. Approve the connection, then return to mdPress to choose a model.

## Turn a folder into a Knowledge Base

Open any folder of mixed PDFs, Markdown notes, Word documents, EPUBs, HTML pages, and RTF files and click **Set Up Knowledge Base…** in the sidebar. Choose **Passage search** (100% offline), **Ask questions** (grounded Q&A with clickable PDF page jumps), or **Auto-organize** (background source cards, concepts, topics, interactive tiered graph, optional cross-source reconciliation, and agent-ready `.mdpress/knowledge/_index.md` & `SKILL.md`).

See the [Folder Knowledge Base guide](knowledge-base.md) for the complete walkthrough, multi-Mac sync rules, and `mdpress kb` CLI commands.
