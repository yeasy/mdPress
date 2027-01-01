# Output Formats

`mdpress build` can generate one or more formats in a single run.

## Formats

| Format | What You Get | Notes |
| --- | --- | --- |
| `pdf` | `book.pdf` | Print or distribute a paginated book. Requires Chrome or Chromium to build, except in the Mac app. |
| `html` | `book.html` | Share all chapters as one file that opens in a browser. |
| `site` | `_book/` | Host a website with one page per chapter, search, and sidebar navigation. |
| `epub` | `book.epub` | Read an EPUB 3 book in an e-reader and adjust the text size. |
| `typst` | `book-typst.pdf` | Build a PDF using the Typst CLI. The `typst` command must be on your `PATH`. |

For offline reading, HTML and EPUB include typeset formulas. mdPress also embeds Mermaid diagrams it can draw during the build, with Chrome or Chromium, or in the Mac app with the WebKit built into macOS. If a diagram cannot be embedded, for example a user journey diagram, the HTML tries to load Mermaid from a public CDN when opened and the EPUB shows the diagram source. Links to external resources still need a connection. [Math and diagrams](markdown-extensions.md)

## Long Code and Diagrams

In the site and the single-file HTML, one block does not fill several screens:

- A code block of more than 60 lines shows about its first 20, with a button for the rest and one at its end to fold it again. The copy button always copies all of it.
- A figure taller than a screen is drawn smaller, down to 70% of its size so that its text stays readable. A Mermaid or PlantUML diagram that is still too tall shows its upper part, with a button for the whole diagram at full size.

Finding text in the page, following a link, or opening a note opens the block when its target is in the hidden part. Opened blocks stay open after a refresh, which returns to the same place. Print shows everything, and PDF and EPUB are not affected.

## Building Multiple Formats

```bash
mdpress build --format pdf,html,epub
mdpress build --format all
```

Use `--format all` for the website, single HTML file, EPUB, and PDF. The PDF in this set requires Chrome or Chromium, except in the Mac app. To compare both PDF engines, install Typst as well and run `mdpress build --format pdf,typst`. For a book named `book`, the two files are `book.pdf` and `book-typst.pdf`.

### PDF with Typst

The `typst` backend parses chapters with the same Markdown parser as the other formats (GFM tables, task lists, strikethrough, footnotes) and passes all text to Typst literally, so characters Typst treats as markup — `//`, `~`, `--`, `[`, `#`, `$` — print exactly as written. Remote images are downloaded and `data:` images decoded into the build (an image that cannot be fetched or is missing is replaced by its alt text, with a warning). Every heading carries the same id it has on the site, so links to a heading (`#setup`), to another chapter (`install.md`) and to a heading in another chapter (`install.md#setup`) jump to it inside the PDF; a link whose target does not exist keeps its text and is reported with a warning.

Math is typeset natively, offline, and is found with the same delimiter rules as in the HTML output (`$…$` inline, `$$…$$` on its own line for display). The common LaTeX subset is supported: sub- and superscripts, `\frac`, `\sqrt`, Greek letters, operators, relations and arrows, sums, products, integrals and `\lim` with their bounds, `\left…\right`, `\mathbf`/`\mathrm`/`\mathbb`/`\mathcal`, `\text`, accents such as `\hat` and `\vec`, and the `matrix`/`pmatrix`/`bmatrix`/`vmatrix`, `cases`, `aligned`/`align` and `equation` environments. A formula that uses anything else is printed as its LaTeX source, with a warning naming the unsupported command.

In raw HTML, `<img>` (including `width`), `<br>`, `<b>`/`<strong>`, `<i>`/`<em>`, `<sub>`/`<sup>`, `<kbd>`, `<code>`/`<pre>`, `<a href>` and `align="center"` are rendered; any other tag is dropped and its text kept, and scripts, styles and comments are left out.

Typst is the lighter of the two PDF engines: it needs no browser, which suits CI and servers, but it covers less of the styling. It takes the page size, margins, font family, font size, line height and language from the theme and `book.yaml`, exactly as the Chromium PDF does. It does not apply `style.custom_css`, the theme's colors, `code_theme` (code blocks use Typst's own highlighting), watermarks, the cover image, or headers and footers. The Chromium PDF (`--format pdf`) is the reference for how a book looks; Typst is not meant to match it feature for feature.

A failed or timed-out build leaves the previous `book-typst.pdf` in place; raise `output.pdf_timeout` if a large book needs longer than the default 120 seconds.

## Output Path

A multi-format build prints a `Planned` line with each absolute output path before rendering. The site entry points to `index.html`. To inspect the paths on their own, run:

```bash
mdpress build --format html,epub,site --output release/manual --plan
```

`--plan` reads the project configuration and exits before rendering chapters, running book plugins, or writing artifacts. Remote sources still have to be fetched. A `LANGS.md` project lists every language edition and the language landing page. Remove `--plan` to build. Normal `--quiet` builds keep their final generated paths and errors. Explicit `--plan --quiet` still prints the requested plan.

For file formats, `--output` sets the base path and mdPress adds the format suffix:

- `book.pdf`
- `book.html`
- `book.epub`
- `book-typst.pdf` (typst format)

If you pass a directory — an existing one, or any path with a trailing slash — the files are written inside that directory. If you request `site` together with a file format, mdPress writes pages there without pruning existing files. Any other path is treated as a filename base: `--output release/manual.html` produces `release/manual.html`, `release/manual.pdf`, and the site at `release/manual_site/`.

When `site` is the **only** requested format, `--output <path>` is the site directory itself — no `_site` suffix and no guessing about whether the path exists yet:

```bash
mdpress build --format site --output ./dist   # -> dist/index.html
```

The `_site` suffix only appears when `site` is requested alongside a file format, because then the two share one base name.

The default site directory is `_book/`, which `mdpress serve` also uses. After a successful build, mdPress replaces a dedicated site directory to remove pages for renamed or deleted chapters. Keep source files and attachments elsewhere. If you built the site together with HTML or EPUB downloads, refreshing the preview keeps those files in each language. For a clean site to publish, choose a new directory with `--output ./website`.

**Multi-language exception:** projects with a `LANGS.md` build one tree per language
under the output root — `<output>/en/`, `<output>/zh/` — with a root
`<output>/index.html` that opens the reader's language. Without `--output` the root is `_book/`.

Remote GitHub builds (e.g. `mdpress build https://github.com/user/repo`) without
`--output` write their outputs to the current working directory: files as
`./<Title>.pdf` etc., and the site as `./_book/`.

After a successful build, one `✓ Generated <format> → <path>` line is printed per
format (even with `--quiet`).

## Site Options

When you export selected chapters or one file as a website, an image URL such as `/drawing.svg` still points to the root of the deployed site. Use a path relative to the chapter, such as `static/drawing.svg`, to include the image in the export.

The `site` output uses relative navigation links throughout, so it works on GitHub
Pages project sites (`https://user.github.io/repo/`) and even when opened directly
via `file://`. A `404.html` page is generated automatically.

Two `output` config fields extend the site:

- `site_url`: the public base URL of the deployed site. When set, a spec-compliant
  `sitemap.xml` (absolute `<loc>`, `<lastmod>`) is generated; without it no sitemap
  is written.
- `edit_base`: a base URL such as `https://github.com/user/repo/edit/main/`. When
  set, every chapter page gets an "Edit this page" link.

With `site_url` set, every page also carries structured data (schema.org `Book`, `Chapter` and the path through the contents) for search engines.

### Hosting a book

A website that publishes books can add to them without changing the books or editing the generated pages.

**Its own markup.** `output.head_html`, `output.sidebar_html` and `output.menu_html` add raw HTML at the end of each page's `<head>`, above the book's title in the sidebar, and at the head of the tools in the **More** (⋯) menu.

**Settings kept outside the book.** Put them in a file of your own and pass it to the build. They win over the book's settings, whether the book has a `book.yaml` or not:

```yaml
# hosting.yaml
output:
  site_url: https://example.com/books/cooking/
  head_html: <script src="/statistics.js" defer></script>
  sidebar_html: <a href="/books/">← All books</a>
languages:            # only for a project with LANGS.md
  zh:
    output:
      sidebar_html: <a href="/zh/books/">← 书架</a>
```

```bash
mdpress build ./cooking --format site --overlay hosting.yaml --output public/books/cooking
```

The file can set anything under `book` and `output`. In a multi-language project, `site_url` is the address of the whole project: mdPress adds each language's directory to it.

**A description for your pages.** The site contains `site.json`, with the book's title, subtitle, description, author, language, version, cover and every page in reading order. In a multi-language project it also lists the languages. The page with the same `path` in another language's `site.json` is the translation. When every language has a directory of its own, the output root has a `site.json` that lists them. Paths are relative to the file, and `url` fields are present when `site_url` is set:

```json
{
  "title": "Cooking",
  "language": "en-US",
  "cover": "assets/cover-1f0c….png",
  "languages": [
    { "name": "English", "language": "en-US", "path": "./" },
    { "name": "中文", "language": "zh-CN", "path": "../zh/" }
  ],
  "pages": [
    { "path": "index.html", "title": "Cooking", "source": "README.md" },
    { "path": "01_knives.html", "title": "Knives", "number": "1", "source": "01_knives.md" }
  ]
}
```

### Text size

Text on a site or in a single HTML file is 18px, or 17px on a phone, with the default theme; it is 1px larger with `elegant` and 1px smaller with `minimal`. Set another size for the book with `style.font_size`.

On a site, press ⌘+ or ⌘− (Ctrl + or Ctrl − on Windows and Linux) to make the text larger or smaller, or open **More** (⋯) in the header and use **Text size**. There are six sizes, from 90% to 140%. Only the text of the chapter changes: headings, code, tables and captions keep their proportions, and the lines break anew. The column, the pictures, the sidebar and the header stay as they are, and two pages stay two pages. You stay at the words you were reading, and the browser remembers the choice. Books you preview on your own computer [share it](live-preview.md#several-books-at-once).

⌘0 (Ctrl 0) goes back to the book's own size, and resets the browser's zoom too. To enlarge the whole page with its pictures, use the zoom in the browser's menu. Single-file HTML, PDF and EPUB do not have this option, and print keeps the book's size. For the Mac app, see [Edit and publish on macOS](desktop.md).

### Look at a picture up close

Click a picture in the text to see it on its own, as large as the window allows. Click it again to bring that spot closer, drag or scroll to see the rest, and click once more to go back to the whole picture. Press Esc, or click beside the picture or on ×, to return to the page where you left it. A photo is enlarged to twice its own size at most, so that it stays sharp; an SVG has no such limit. A picture with a link still opens the link.

This works on sites, in `mdpress serve` and in the Mac app, also while you edit a book. In the single-file HTML a click enlarges a picture too, and ← and → go to the previous and the next one.

### Line spacing

Open **More** (⋯) in the header and choose compact, standard or relaxed under **Line spacing**. Standard is the book's own spacing, from its theme or `style.line_height`. Compact is about 0.9 times that and relaxed about 1.15 times, and the space between paragraphs and list items changes with it. You stay at the words you were reading, and the browser remembers the choice. Books you preview on your own computer [share it](live-preview.md#several-books-at-once). Single-file HTML, PDF and EPUB do not have it; the Mac app has line spacing in its settings.

### Line numbers

Line numbers beside the text help you point at a place while proofreading or discussing a book. Open **More** (⋯) in the header and choose **Line numbers**; choose it again to hide them. They are off by default, and the browser remembers the choice. Books you preview on your own computer [share it](live-preview.md#several-books-at-once). In the Mac app, use **View → Line Numbers in Text** or **Settings → Reading**.

Headings, paragraphs, lists and quotes are numbered line by line as you see them, from 1 in each section. Code blocks, tables, pictures, captions and formulas on lines of their own have no numbers. When the window, the text size or the number of pages changes, the text breaks anew and the numbers change with it, so two people comparing numbers need the same display settings. For numbers that do not depend on the display, use those of the [Markdown source](live-preview.md) in the editable preview. Copied text, search and print leave the numbers out. Single-file HTML, PDF and EPUB do not have this option.

### Touch screens and increased contrast

On phones and tablets, the buttons in the header, the bookmark and the menu items answer a finger within about 44 by 44 points. The icons keep their size. On a very narrow screen the header's buttons are a little smaller.

When the system asks for more contrast (**Increase contrast** on a Mac), the site and the live editor of the Mac app draw text, icons and rules darker, or lighter in the dark theme. These colors take the place of those of the book's theme. Highlighted code and pictures stay as they are, and so does print.

With Reduce Motion on, the contents of a single HTML file open and close immediately. Choosing a chapter or going back to the top takes you there without a scrolling animation.

### Two facing pages

On a wide screen, a chapter can be read as an open book, two pages side by side. Open **More** (⋯) in the header and choose **Two pages**; choose it again to go back to scrolling. The browser remembers the choice. Books you preview on your own computer [share it](live-preview.md#several-books-at-once).

The first time the window has room for two pages, the header says so; click the hint to switch. Left alone, it goes away after a few seconds and never returns. It takes only free space in the header, so it neither covers nor moves the text.

- The sections of a chapter follow one another from its introduction to its last section, with no empty pages between them. Only a new chapter starts on a new page. The address, the contents and the name in the header follow the section you are reading; click the text of another section on the same pages to move to it.
- A section of another chapter, opened from the contents, is shown at once with its title at the top of the left page. The rest of its chapter comes in a moment later, with the page numbers, and the two pages you are reading stay where they are. Turn back past the start of the section, and the chapter runs on from section to section again. Reloading, Back and Forward lead to the pages that were open, as long as the window and the text size are the same.
- Press ← / →, Space or Page Up / Page Down, swipe sideways, or click the outer margins to turn both pages. Scrolling up or down does not turn them, so a hand that brushes the trackpad or the mouse wheel leaves you where you are. The pages change at once, and one swipe turns them once, however fast it is. Past the last page comes the next chapter, and before the first page the last page of the previous one. Home and End go to the start and the end of the whole chapter.
- A chapter that fits on one page stands in the middle, with no empty page beside it. At the end of a chapter, where there is room, a link leads on to the next chapter.
- The foot of the page shows its number and how many the whole chapter has, unless it has only one. The site's footer, where the page has one, is on the same line below the last page of the chapter. The outline of the present section is in the menu under its name in the header.
- A heading never stays alone at the foot of a page, nor does a single line of a paragraph go to another page. Pictures, short code and small tables stay whole where they can; long code and tables go on over the page. A figure or table is always on one page with its caption, and right after the paragraph that leads up to it where there is room. If the rest of the page is too short, a picture is first drawn a little smaller. If that is not enough, the text after it fills the page, as in a printed book, and the figure or table moves to the facing page or the next one. It never comes before the paragraph that leads up to it, stays in its section, and lets the text go past one subheading at most. Text that says “the figure above” or “the table below” does not go past it, and a figure without a caption stays in its place. A table is divided only when one page has no room for it all, or when most of a page would stay empty otherwise. It is divided between rows, and its caption stays with the last one. A line of code that goes on below is set in. A line stays free after a list. The lines of facing pages are level.
- When the window, the type or the line spacing changes, the pages are divided anew and you stay at the words you were reading.
- When the book changes during a preview, the new text appears at once while the two pages you are reading stay where they are, and the pages after them read on as usual. The pages before them are divided anew when you turn back; until then the page numbers can differ a little from those of the published site.
- In a preview you can edit, click the text to edit it in the pages; they turn when the caret goes to another one. A Mermaid diagram stays where it is while you edit it: its code opens over the facing page, scrolls there if it is longer than the page, and the drawing follows your changes. The source of a whole chapter, or a code block much longer than a page, takes one column until you finish.

Where a page would hold less than about 23 Chinese characters or 36 letters in a line, or fewer than 11 lines, at the book's own text size, the chapter scrolls as usual until the window is wider. Larger text does not change that, unless a line would hold fewer than 16 Chinese characters. Single-file HTML, PDF and EPUB do not have this option.

Chapters come from the book's contents: an entry and everything below it are one chapter. Where most of the entries below it have entries of their own, it is a part, and each of those entries is a chapter. In a chapter of more than 40 web pages, and in a site opened straight from disk, each section still starts on a page of its own.

### Focus reading

Press `f`, or open **More** (⋯) in the header and choose **Focus reading**. The sidebar, the page outline and the toolbar step aside for the text, which fills the whole screen where the browser allows it. The words you are reading stay at the same height. On a wide screen it goes well with [two facing pages](#two-facing-pages): the pages take the room of the header too and hold a few more lines.

- Move the pointer to the top of the window for the toolbar; it goes when the pointer leaves. It lies over the text and moves none of it. On a touch screen, tap the text to show or hide it; it also appears at the top of the page. With a keyboard, Tab to it.
- Press Escape or `f` again, or click **Leave focus reading** at the right end of the toolbar, to return. While a search, a menu or your notes are open, Escape closes them first. In Safari and some other browsers the first Escape leaves the full screen, the second closes what is open, and the third ends focus reading.
- Turning chapters, searching and taking notes work as usual. The toolbar stays while the notes are open.
- After a reload the page is still in focus reading, but the browser has left the full screen. In a site opened straight from disk, each new page does the same. Closing the tab ends it.

An iPhone does not let a web page fill the screen: there only the toolbar and the contents go. You can read and write this way in a preview you can edit; on a touch screen a tap on the text edits it, so tap the margin or go to the top of the page for the toolbar. Single-file HTML and shared books do not have this option. The Mac app has [its own](desktop.md#focus-reading).

### Reading tools

**On this page** lists the headings of the page down to level four. Click one to go to it, or click the words **On this page** to return to the start.

In a reading site, hover over an internal link for about a second to preview the passage and a nearby example. On a touch screen, tap the preview icon beside the link. With a keyboard, Tab to the preview button and press Enter. Click the original link or the title in the preview to jump to the passage. Press Escape to dismiss the preview. Answer citations also offer previews.

Open the generated site over HTTP, for example with `mdpress serve --open`. Select text and let go: a few faint icons come up in the margin beside it, to copy, highlight or add a note, and to ask about it once the reading assistant is on. They turn clear when the pointer comes near. Highlights and notes need text within one paragraph; text in lists and tables can be copied. Click a highlight to get the same icons, to remove it or add a note. A passage with a note has a dotted line under it and a small dot at its end: click it to read the note in a bubble beside the text, where you can also edit, copy or delete it. Notes are written in that bubble as well. Click elsewhere or press Esc to put it away. After you remove a highlight or delete a note, **Undo** in the message brings it back. The bookmark beside the chapter title saves the whole chapter. In **My notes**, start rereading your highlights to jump from passage to passage in chapter order. **Export Markdown** in the same panel saves highlights, notes and bookmarks as one file named after the book, by chapter and section in reading order, with links back to the site. Click **My notes** again to close the panel.

The browser keeps saved notes and bookmarks for this book and version. Export them before clearing site data. An unfinished note is kept in **My notes**: you can continue it as you move between chapters in the same tab. Choose **Save note** before reloading or closing the tab.

After following a link to another chapter or section, use the browser’s Back and Forward buttons to return to the passage you were reading.

**Ask the book** is optional. Each reader can connect a local Ollama model. The author's publishing machine needs no model. To try it:

1. Start Ollama on the computer running your browser. The Ollama desktop app starts the service, or you can run `ollama serve` from a terminal. The reader connects to `http://127.0.0.1:11434`.
2. Download a text model, for example with `ollama pull gemma3:1b`. Open **More** (⋯) in the toolbar and choose **Reading assistant settings**, select **Find local models**, choose the installed model, then select **Enable local answers**. Use an Ollama release that supports the `:local` model selector. [Example model](https://ollama.com/library/gemma3:1b)
3. Ask a question about the book or select a passage to ask about it. The browser sends your question and relevant excerpts to Ollama. Use the source links to check the answer in context, then return to the answer to continue.

When you preview a trusted local book with `mdpress serve` and open its loopback address, **Reading assistant settings** also offers **ChatGPT plan**, **OpenRouter**, and **API key**. Sign in with an eligible ChatGPT account to authorize plan usage, sign in to OpenRouter to use its account balance, or enter an API key for a supported provider. Choose a model and enable it for the book. The first cloud question in a reading session lets you review the excerpts and the receiving service before sending. The preview server keeps credentials in your local user configuration, outside the generated site, encrypted with a key held in the system keychain (macOS Keychain, Windows Credential Manager, or a Secret Service such as GNOME Keyring on Linux). Where no keychain is available, such as a headless Linux machine or a container, they are stored unencrypted in a file only your user account can read. Static exports and previews shared over the network use local Ollama.

Book-wide questions use the site search index, including passages at the end of long chapters. You can also ask about a selected passage.

If Ollama is running but the browser blocks the connection from a hosted book, add that site's exact origin (for example `https://docs.example.org`) to `OLLAMA_ORIGINS` in Ollama's environment, then restart Ollama. The protocol and port are part of the origin. Browser permissions for local network access may also apply. [Ollama configuration](https://docs.ollama.com/faq#how-can-i-allow-additional-web-origins-to-access-ollama)

## Downloadable attachments

A normal local download link delivers the complete file in formats that support attachments. To cite a page without sending the document, write `[Field report, p. 2](refs/report.pdf#page=2 "mdpress:source")`. The Mac project can return to that page. Readers get the attribution. Use `--attachments references` to keep just the labels of supported downloads, or `--attachments include` to send the cited originals too. Inline pictures and external URLs are unaffected.

Review the inventory with `mdpress build --format html,site,epub --plan --json`. Publish each site to a dedicated output directory to keep old pages and downloads in shared folders out of a new edition. If an excluded source is also a website navigation target, remove the navigation link or publish a separate page.

A chapter can link to a document with ordinary Markdown, for example `[Incident checklist](../assets/checklist.csv)`. Paths are relative to the chapter. If both the book and its `static/` directory supply the same resolved path, the published copy in `static/` takes precedence. GitBook’s `.gitbook/assets/` directory is also supported.

| Output | What the reader receives |
| --- | --- |
| Site | The linked document is copied with the site. Downloads supplied in `static/` keep their public paths. Links such as `manual.pdf#page=2` retain their fragment. |
| Single-file HTML | The file is embedded and downloads with its original name, even when the HTML is opened offline. |
| EPUB | The original is packaged with a readable fallback for reading systems that cannot display its format. The fallback gives the file’s location in the EPUB archive and shows the contents of small UTF-8 text attachments. |
| PDF or Typst PDF | Local downloads keep their labels. Chapter jumps still work. Use an HTTPS link to offer a download. |

Portable attachments support CSV, TSV, TXT, PDF, ZIP, DOCX, XLSX, PPTX, ODT, ODS and ODP. HTML and EPUB can embed up to 50 MiB per file. For larger or other file types, link to an HTTPS download. Sites can serve other file types and larger files directly from `static/`. Run `mdpress validate --strict` to check the source files and `mdpress build --format site,html,epub` to verify delivery in those formats.

## PDF Options

In a Chromium PDF, each top-level chapter starts on a new page. Files nested under it in the outline continue on the same page if space permits. English paragraphs align left. The table of contents distinguishes chapters from sections and keeps each chapter heading with its first entry where possible. Figure captions are centered and stay with the figure when space permits.

The PDF expands collapsible sections. If a left-to-right Mermaid flowchart is too wide to read, mdPress tries a top-to-bottom layout and uses it only if the labels become substantially larger. This leaves the source and web editions unchanged.

The default header shows the book title on the left and the current chapter on the right. The page number appears at the bottom center. See [Headers and Footers](../themes/headers-footers.md) for examples and margin requirements.

If the first chapter is the book’s `README.md`, you can use its cover art as the first page. For example, include `![Book cover](cover.png)` in that file. mdPress moves the image to the cover in the PDF and leaves the source unchanged. See the [configuration reference](../reference/configuration.md) for the selection rules.

By default, `output.tagged_pdf` is `true`. Set it to `false` to reduce file size at the cost of accessibility.

With the built-in `technical` or `elegant` theme, Chromium PDF uses offline print fonts by default.
Chapter titles and prose use Source Serif 4 and, for Simplified Chinese, Noto Serif SC.
Chapter numbers, contents page references, and tables use Source Sans 3, paired with Noto Sans SC for Simplified Chinese.
Code keeps its monospace Latin characters. The PDF embeds the glyphs it uses.
Chinese characters outside the bundled repertoire use the available system fonts.
Choosing a different theme or supplying `style.font_family` or `style.custom_css` keeps your own typography.

## ePub Validity

Bookstores (Apple Books, Kobo, Google Play Books) run the W3C validator, [epubcheck](https://www.w3.org/publishing/epubcheck/), on every upload, and markup that browsers accept is not all valid EPUB. mdPress rewrites what EPUB 3 rejects, so the book you write for the web also passes as an ePub:

- **Obsolete presentational HTML becomes CSS.** `<div align="center">`, `<img align="right" hspace="8">`, `<td valign="top" nowrap>`, `<table border="1" cellspacing="0" bgcolor="#eee">`, `<center>`, `<font color="red">`, `<tt>`, `<strike>` and `<a name="…">` are converted to equivalent styles and elements. Any `style` you wrote yourself still wins.
- **Remote content is packaged or turned into a link.** Remote images are downloaded into the book. One that cannot be downloaded becomes a link to it, because EPUB forbids remote images. Remote `<audio>`/`<video>` in an EPUB core format (MP3, AAC, Ogg, Opus, MP4, WebM) stays and is declared in the manifest. Remote `<iframe>`, `<embed>`, `<object>` and other media formats become links.
- **Links never point at missing anchors.** A link to an anchor that does not exist in the target chapter (most often the chapter's own `# Title`, which the book's chapter title replaces) lands at the top of that chapter instead. A link to a Markdown file that is not part of the book keeps its text without the link, as in the PDF, and the build warns about it.
- **Tags that are not HTML are unwrapped.** A tag that HTML does not define, such as a custom element or a word in angle brackets like `<special>`, is removed with a warning and its content kept.
- **File names stay short.** Chapter documents in the archive are named by position (`ch001.xhtml`, `ch002.xhtml`, …), not by title, so long or non-Latin titles do not produce file names that unzip tools and Calibre cannot create.
- **The default cover is a PNG.** When Chrome or Chromium is available, the generated cover is packaged as a 1600×2560 PNG, which every reading system and library view displays; without a browser it stays an SVG.

The project's CI builds a fixture book full of these constructs, plus this manual, and fails on any epubcheck error or warning. To check your own book, run `epubcheck book.epub`. Install it with `brew install epubcheck`, or download it from the [W3C releases page](https://github.com/w3c/epubcheck/releases).
