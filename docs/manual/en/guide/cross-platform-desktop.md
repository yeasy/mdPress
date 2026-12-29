# Use mdPress Desktop on Windows, Mac and Linux

Write a note, search a folder and export a PDF without setting up the command line. On macOS you can also use the separate [native Mac app](desktop.md). Both apps work with local Markdown files. See the [installation guide](../getting-started/installation.md).

## Write your first note

To see the result first, choose **Open a sample** on the start page. Edit a sentence, press Ctrl+S to save, then choose **Export** and select **HTML**. Open the file in a browser to see your changes. On a Mac, use ⌘ in place of Ctrl.

1. Choose **New note**, type `# Reading notes`, then start a new line and write a few sentences.
2. Select a sentence and press Ctrl+B to make it bold. Press Ctrl+/ to switch between live preview and Markdown source.
3. Press Ctrl+S and choose where to save the file. Next time, choose **Open file** to pick up where you left off.

To make a copy, press Ctrl+Shift+S and give it a new name. **Save as…** keeps existing files intact. If another app changed the current file, save your edits under a new name before reopening the original to compare them.

To add a picture, save the note first, then paste a screenshot or drag image files into the text. Pictures from elsewhere are copied to an `images` folder beside the note. Pictures already in the open folder are linked where they are.

If the app or the computer stops before you save, your text is kept on this computer. Open mdPress Desktop again and choose **Restore** on the start page. Text typed in the last second may be missing. If the original file has changed or disappeared in the meantime, save the restored text under a new name.

## Read documents and turn them into a manuscript

The chapters view follows the published outline. The documents view lists files. Reopen a recent project to resume at the last passage. If another app changed the file, only the document is restored.

Choose **Open file** to read one document or **Open folder** to switch between documents. You can edit Markdown and plain text directly. Opening a PDF, EPUB, HTML, DOCX or RTF file shows a read-only view of its extracted text and leaves the original untouched. Choose **Save as Markdown** to edit a copy.

To start an editable manuscript, choose **Import documents** on the start page and select one or more PDF, EPUB or HTML files. For a web page, choose **Import a web page**, paste the address and select **Import**. Choose an unused folder name for the manuscript. When it opens, you can edit each chapter.

mdPress reads the text layer of a PDF first. For scanned pages, install [Tesseract](https://tesseract-ocr.github.io/tessdoc/Installation.html) and the language data you need. The default languages are English and Simplified Chinese. Watch for skipped pages when importing or indexing. Check tables, formulas and text from columns against the original.

## Find answers across a folder

1. Choose **Search a folder** on the start page and select a folder to index it. If you already have a folder open, choose **Library** in the sidebar, then **Index this folder**.
2. Enter a phrase from your files, press Enter and select a result to see the source. You can search without an AI model.
3. Choose **Refresh index** after adding, removing or editing files. The index contains extracted text and lives in the local cache. Use `.mdpressignore` at the folder root to exclude files or directories such as `drafts/`.

If you use Ollama, enter your question in the search box, expand **Ask a local model**, enter the name of an installed text model and select **Ask with quotes**. mdPress sends the question and up to six matching passages with their titles to the local model. It never downloads a model. Each quote is checked against a retrieved passage. Open the source to verify the model's interpretation.

## Share your writing

Save your Markdown document, choose **Export**, then select **Current document** or **Whole folder**. For a whole book, start by opening the manuscript with **Open folder**. See [project structure](../getting-started/project-structure.md) to choose the chapter order.

| To share your work | Choose |
| --- | --- |
| Send an attachment readers can open in a browser | HTML |
| Let readers adjust type size on an e-reader | EPUB |
| Publish a site with chapter navigation | Website. Deploy the entire output folder. |
| Print or preserve the page layout | PDF |

Review the scope, author, downloads and checks before export. Links to local downloads default to references only. With missing images or broken links you can still save a draft. Restore missing chapters or correct the outline first. If a download cannot be packaged, fix the link or choose references only. Open the result or reveal it in its folder.

The app prints PDFs with its bundled Chromium, so you can export without installing Chrome. Printing runs with scripts and network access disabled. Check page breaks, complex styles, diagrams that depend on scripts and images linked from the web. Save important images inside the manuscript folder and use relative paths.
