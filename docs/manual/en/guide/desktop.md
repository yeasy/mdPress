# Edit and publish on macOS

The mdPress desktop app opens Markdown files and book folders on your Mac. You can try the whole workflow with a sample before opening your own files. See [Installation](../getting-started/installation.md#homebrew-macos) for the Homebrew command.

## Open a manuscript

- For a first look, choose **Create from Sample…** and pick a folder for the editable copy. If you opened the sample with **Try Sample Book**, click its text to bring up **Create Editable Copy…**.
- For your own book, choose **File → Open…** (⌘O) and select the folder containing its chapters and images. You can also drag a folder or a file from Finder onto the app icon or into any window. A drop opens in a new tab, or in the empty tab. A file from a project that is already open opens in that project. Hold ⌥ while dropping to replace the current tab’s document.
- To start writing in a new project, choose **New Blank Manuscript…** (⌘N).
- To turn web pages, PDFs, or EPUBs into a manuscript, choose **File → Import as Markdown…** (⇧⌘I). Enter web addresses, one chapter per line, or choose files or a folder, or drop them on the sheet. If an EPUB, PDF, or HTML page is open, it is already chosen. Several documents become one book in the listed order, which you can change by dragging; a document with several chapters becomes a part. mdPress saves the chapters and images in a new folder and opens it, ready to edit and export. A PDF is rebuilt from its layout, and pages without a text layer, such as scans, are read with text recognition on your Mac. Images, tables, and formulas in a PDF are not converted, so compare the result with the original. See [`mdpress import`](../reference/cli-commands.md#import) for the same import on the command line.

The app opens new books and documents in tabs in the same window. To switch books, click the book's name at the top of the sidebar, or **Open Books** in the toolbar when no sidebar shows; the same menu has **Open…**, **New Tab**, **Duplicate Tab**, and **Open Side by Side**. Choose **Show Tab Bar** there to bring back the row of window tabs. Books open with **Contents** on the left, where parts and folders of chapters fold and unfold. Select **Project Files** at the top of the sidebar to see drafts and other files on disk while keeping your place. Use **On This Page** to jump between headings, and **Settings → Reading** to adjust the font, size, and line spacing. You can also open PDF, EPUB, plain text, and local HTML to read alongside a manuscript.

Choose **File → New Markdown Draft**, or double-click an empty part of the tab bar when it shows, to start typing in an untitled Markdown tab. The first save (⌘S) asks where to put the file. Closing a draft with unsaved text asks whether to save it. Right-click the tab bar for **New Tab**, or right-click a tab to close it or move it to a new window.

Hold ⌘ by itself briefly to see shortcuts available in the current window. Release ⌘ to hide them. Choose **Help → Keyboard Shortcuts** to see the list any time.

Click the red close button or press ⌘W to close the window or tab. mdPress keeps running after you close the last window. Click its Dock icon to open a new window, or press ⌘Q to quit.

Each document you open in a book gets a tab above the page, as in a code editor. A single click in the sidebar shows a document in the preview tab, in italics, which the next click reuses; double-click it, in the sidebar or on its tab, or start editing, and it keeps its own tab. Right-click a sidebar entry for **Open in New Tab**, and right-click a tab to close it, close the others, or turn off **Single Click Opens a Preview Tab** so every click opens its own tab. Drag tabs to reorder them. ⌥⌘→ and ⌥⌘← move between them and ⇧⌘T reopens the one you closed.

Choose **Duplicate Tab** from the book menu or the tab bar to open the same file in another tab. The two tabs keep separate drafts. After you save in one tab, the other reloads in place if it has no unsaved changes.

On a wide window, choose **Open Side by Side on Right** from the book menu, or right-click a tab in the tab bar. Scroll either document independently, drag the divider to adjust the widths, and use **Exit Split View** in the toolbar to return to a single pane. Both tabs keep their reading positions.

In **Settings → General → Startup**, choose whether to reopen the last document, open a blank tab, or ask on startup. After mdPress installs an update and restarts, it reopens the document you were working on at its saved position. Opening a file from Finder still opens that file.

## Edit and save a chapter

Click the text in an editable book or Markdown file to edit it in place. The text keeps its reading typography and reveals Markdown syntax around the caret. In the book, press ⌘Return or click another paragraph to finish the current edit. With automatic saving on, clicking a page margin or the blank area after a short line saves and closes the inline editor. In a Markdown file, use ⌘E to switch between Live Edit and Source. Use **Reveal Current File** in the sidebar to locate the chapter among the project files.

The Markdown editor uses a wider text column on wide screens. In a file with headings, **Outline** opens on the right. Drag its header to move it as close as the text column, or drag the lower-left handle to change its width and height. Long outlines open taller by default. Use the toolbar outline button to show or hide it without changing the text layout. In a narrow window, the button opens a temporary outline that you can also resize.

Markdown saves to the original file shortly after you stop typing. To change this, open **Settings → General → Automatically Save Markdown**. Press ⌘S to save immediately, or choose **File → Save All Chapters** to save every open chapter.

If another app changes the file you're viewing, mdPress offers to reload it. Choose **View Changes** or **Compare Versions** to review changes to a text file. If your Markdown tab has an unsaved draft, automatic saving pauses. Reloading discards that tab's draft. Overwriting replaces the saved file with the draft and asks again if the file changed after you reviewed it. You can also save the draft as a new file.

## Export a copy

1. Choose **File → Export…** (⇧⌘E). Select the whole book or just the current manuscript.
2. Choose a single HTML file to send to a colleague, a website folder for hosting, PDF for printing, or EPUB for an e-reader. For PDF, install Chrome or Chromium on your Mac.
3. Review the destination and any warnings. You can jump to a missing image or broken link and fix it before exporting. When you choose several formats, the panel shows where each will be saved.
4. Open the exported file. For a website, choose **Preview Website** to open the generated folder's `index.html`.

To print what you are reading, choose **File → Print…** (⌘P). A book page or HTML or EPUB chapter prints without the sidebar and toolbars, a PDF prints its pages, and a Markdown file or plain text prints as text, including in the Markdown editor. **File → Page Setup…** (⇧⌘P) sets the paper size and orientation. For the whole book as one document, export a PDF instead.

To check the whole project in advance, open **File → Publish Check**. Use **Organize Project** to review and add a draft that is missing from the outline. To rename a Markdown file, choose **Move or Rename** from its context menu and review the affected links before applying the change.

**File → Publish with GitHub Pages…** lets you review the repository, deployment branch, sources, and proposed workflow before writing it locally. Commit and push the reviewed files, then choose GitHub Actions in Pages settings. Deployment is manual by default. Whole-book workflows skip the app's working notes folders. To publish a working note on its own, open it and select it as the source in the wizard.

## Share a book on your local network

Open a manuscript with an explicit chapter list and choose **File → Publishing → Share on Local Network…**. Start sharing and copy the link for readers on your trusted local network. The link shows a read-only copy of the saved chapters. The defaults are five simultaneous visitors and two hours.

The book window shows the visitor count while sharing is on. A visitor's place is released when their last reading page closes, or after one minute in the background. Choose **Stop Sharing** to end access immediately. Closing the book, quitting mdPress, changing networks, or reaching the time limit also ends the share.

## Find a passage or take notes

- **Find a file or passage.** Use the toolbar magnifying glass or ⌘F to find text in a book or document. Click the magnifying glass again or press Esc to close book search. Open **Quick Open** (⇧⌘O) to search by file, chapter, or text. For a CSV or TSV file, a text result opens the matching cell's source text. Use **Open in Default App** for a spreadsheet view.
- **Look up, translate, or ask.** Select text in a book or a Markdown preview, and a small bar appears above it. For a word, choose **Look Up** for the dictionary. Choose **Translate** to see a translation in place (macOS 14.4 or later), or **Ask** to ask the AI model chosen in **Settings → AI** about the selection; the question, the selection, and its paragraph are sent to that provider. In a book, the bar also offers **Highlight** and **Note**, and **Save as Note** keeps an answer beside the passage. The same actions are in the **Edit** menu: **Look Up Selection** (⌃⌘D), **Translate Selection** (⌃⌘T), and **Ask About Selection…** (⌃⌘K). Press Esc to clear the selection.
- **Ask the book.** Click **Book Assistant** in the toolbar or press ⌥⌘K to ask a question about the whole book, or choose **Summarize this chapter** to ask about the chapter you are reading. With other books open in tabs, set **Search** to **All Open Books** to ask across all of them. mdPress finds the passages that answer it on your Mac, and only your question and those passages go to the model chosen in **Settings → AI**. The answer cites them by number: click a number or a source to read the passage in the book. The answer appears as it is written; click Stop to keep what is there so far. Press Return to ask, or Option-Return to start a new line.
- **Mark your place.** Press ⌘D to bookmark a location. Select a passage to highlight it or add a note through **Reading Notes**. You can jump back to the passage or export your notes as Markdown. Bookmarks and notes stay on this Mac.
- **See what a section connects to.** Click **Section Relations** in the toolbar or press ⌥⌘R to open a panel beside the reader. As you read, it lists the places that link to the section you are in, the places it links to, chapters it names without a link, sections in other chapters that cover the same ground, and your highlights in the chapter. Click an entry to go there, and press ⌘[ to come back. It is worked out on your Mac from the book itself. While you read, the app prepares this in the background at low priority, along with the passages the Book Assistant searches and the concepts in the Graph, so they open ready; after a save they update in place. It does less in Low Power Mode, and you can turn it off in **Settings → Reading → Book Knowledge**.
- **Add the links a book is missing.** In a project, click **Add Links…** under the places Section Relations lists as named but not linked, or choose **View › Suggest Links…**. The app finds where the text names another chapter or section without linking to it: the first mention in each file, in running text only, never in code, headings or existing links. A name in Title Case counts only when it is written in its capitals, so an ordinary phrase isn't taken for a title. Review the list, untick any you don't want, and click **Add Links**: only those names in the Markdown files become links, a file with unsaved changes is left alone, and **Undo** in the message that follows takes them out again.
- **Check the whole book like an editor.** In a project, choose **View › Check Book…**. The app reads the running text of every chapter and lists three things: a name spelled more than one way, such as `Github` where most of the book writes `GitHub`; a section named before the chapter that explains it, without a link; and glossary terms no chapter uses. Code, headings, addresses and words in capitals are left out, and a different first letter doesn't count, since that is how sentences begin. Tick the fixes to make and click **Make Changes**: only those words change in the Markdown files, and **Undo** in the message that follows takes them back. **Show in Glossary** opens an unused term so you can use it or remove it.
- **Have AI write knowledge pages.** With an AI provider connected in Settings, click **Write Knowledge Pages…** at the foot of the Section Relations panel. The panel shows how many chapters will be sent and about how many tokens that takes; you can write only the chapter you are in, or the whole book. The model writes a short summary of each chapter and notes on the concepts it explains, and every sentence cites the passage it comes from: click one to read it. Section Relations then shows the chapter's summary and concepts, marked **AI**, with the other chapters that explain each concept, and the Book Assistant uses the pages to find the passages that answer a question. The pages are kept on your Mac, outside the book, and the book is never changed. When you edit a chapter, the panel says so, and updating rewrites only the chapters that changed. You can stop at any time and keep the chapters already written.
- **Explore connections.** Open **Graph** (⌥⌘G). **File Links** shows links between files. **Knowledge** shows concepts and the passages that mention them. Select an entry to read its source. In a book, switch the Graph to **Matrix** to see every concept against the chapters: each cell is darker the more a chapter discusses the concept, so you can see which ideas run through the whole book and which stay in one chapter. Hover over a cell to name it, and click it to read its passages. Once AI has written knowledge pages, switch to **Pages** to read them all: each chapter's summary and concepts, and each concept as every chapter explains it. Search finds a word in any page, and a concept that is also in the graph has **Show in Graph**. Selecting a concept in the graph shows what its knowledge page says. The app builds the graph on your Mac.

Use **Save to Project Notes** beside a reading annotation to write a searchable Markdown note that links to the original section.

## Optional AI tools

In **Settings → AI**, choose a provider and model. For a local Ollama server, enter `http://localhost:11434/v1` and an installed model ID. **Test Connection** checks the model list. When polishing selected text or extracting relationships for the graph, review the provider and passages before sending them. You can compare the proposed wording with the original before applying it.

Open **Review Relationships** in the graph to accept or reject proposed relationships with evidence. Those decisions and synonym merges stay with the project. A changed source passage returns the affected relationship to review.

Use **File → Organize Notes…** to check for duplicates or group Markdown notes by topic in batches. Review excerpts before sending them to a model. Choose which groups to draft, retry failed groups individually, and compare drafts with their sources before creating them. Reopen the organizer to continue, or use **History** to undo a completed batch.

To connect OpenRouter in **Settings → AI**, select **Browser Sign-In** and **Continue in Browser…**. Approve the connection, then return to mdPress to choose a model.
