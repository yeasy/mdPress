# Multi-Language Books

A multi-language project is a directory containing a `LANGS.md` file plus one subdirectory per language. **Each language directory is an ordinary, self-contained mdPress project.** mdPress builds each one in turn and writes a small landing page next to them.

There is no `multiLanguage`, `languages`, `defaultLanguage`, or `languageSwitcher` configuration. `LANGS.md` is the entire mechanism: it also says where each language is published and which one the site root opens.

## Directory Layout

```
book/
├── LANGS.md          <- the only thing that makes this a multi-language project
├── en/
│   ├── book.yaml
│   ├── README.md
│   └── guide.md
└── zh/
    ├── book.yaml
    ├── README.md
    └── guide.md
```

A root `book.yaml` is optional. If you add one, it does not need chapters of its own — the chapter requirement is waived when `LANGS.md` sits beside it. Without `LANGS.md`, the same chapter-less config is an ordinary broken project:

```
Error: failed to load config: config validation failed: at least one chapter is required (add chapters in book.yaml or create SUMMARY.md)
```

## LANGS.md

```markdown
# Languages

- [English](en/)
- [中文](zh/)
```

Parsing rules, exactly as implemented:

- Any line containing a Markdown link `[Name](dir)` becomes a language. Lines starting with `#` and blank lines are skipped, so the heading is decoration.
- The link text is the display name shown in the language switcher.
- **The link target must be the language directory.** A trailing slash is optional. Absolute paths and `..` are rejected.
- An entry may point at the directory (`[English](en/)`) or at a file inside it (`[English](en/README.md)`); a file resolves to its directory.
- Bullet style does not matter; `-` and `*` both work.
- `LANGS.md` says only which languages the book has and where their sources are. Where each is published, and which one the site root opens, are settings of whoever publishes the book (see [A folder for every language](#a-folder-for-every-language)).

### Adding a language to an existing book

A published book does not have to move into a subdirectory. Write `.` for the directory of `LANGS.md` itself, and put the new language in a folder of its own:

```markdown
- [English](.)
- [中文](zh/)
```

```
book/
├── LANGS.md
├── SUMMARY.md        <- the English book, where it always was
├── 01_intro/
└── zh/
    ├── SUMMARY.md    <- the Chinese book, with the same file names
    └── 01_intro/
```

The English pages keep their addresses, and the Chinese ones are under `/zh/`. The site root is then the English home page, and it does not redirect by browser language. Set `book.language` for both languages.

### A folder for every language

The sources can stay where they are while every language is published in a folder of its own. `LANGS.md` stays as it is. In the `book.yaml` beside it, or in the overlay of the site that hosts the book (`mdpress build --overlay`), say where the language beside `LANGS.md` is published and which language the site root opens:

```yaml
output:
  language_paths:
    .: en/                  # by the directory LANGS.md names; "." is the book beside it
  default_language: en-US   # the language the site root opens
```

```
_book/
├── index.html        <- opens the English book
├── en/               <- the English book, from beside LANGS.md
└── zh/
```

Every language now has the same kind of address, and adding a language or changing the default changes no other address. `language_paths` names folders of the output, never of the sources, so it works for any language: `cn: zh/` publishes a `cn/` directory at `/zh/`, and `/` publishes a language at the root. A language left out is published in its own directory. `default_language` takes a language tag such as `zh-CN`, or just `zh` when one language has it; it needs every language in a folder of its own. When `book.language` is not set, the folder a language is published in also names it.

The same book can then be published differently in different places: one host gives every language a folder, while the repository's own site and its PDFs keep the layout they always had.

Moving a published language into a folder changes its addresses. A rebuild into the same output directory leaves the old pages where they were, so build into an empty directory, and have the web server send the old addresses to the new folder with a permanent (301) redirect.

## Per-Language Configuration

Each language directory is discovered with the same rules as a standalone project: `book.yaml`, then `book.json`, then `SUMMARY.md`, then zero-config discovery of the `.md` files present.

A language `book.yaml` uses the normal mdPress schema — a `book:` block, not top-level `title:`/`language:` keys:

`en/book.yaml`:

```yaml
book:
  title: "My Docs"
  author: "Your Name"
  description: "Complete guide to my project"
  language: "en-US"

chapters:
  - title: "Intro"
    file: "README.md"
  - title: "Guide"
    file: "guide.md"
```

`zh/book.yaml`:

```yaml
book:
  title: "我的文档"
  author: "你的名字"
  description: "我的项目的完整指南"
  language: "zh-CN"

chapters:
  - title: "简介"
    file: "README.md"
  - title: "指南"
    file: "guide.md"
```

Writing `title:` at the top level instead of under `book:` produces an "unknown key" warning and a book called "Untitled Book".

`book.language` takes a full locale tag such as `en-US` or `zh-CN`; it drives the UI strings and cover. If you omit it, mdPress guesses from the directory name (`en/` → English, `zh/` → Chinese).

Everything else — `style:`, `output:`, `plugins:` — is per language and independent. Two languages can use different themes.

## Building

```bash
cd book
mdpress build --format site
```

mdPress builds each language in turn into **one output tree**:

```
book/
└── _book/                   <- the whole deployable site
    ├── index.html           <- language switcher (the site root)
    ├── en/
    │   └── index.html
    └── zh/
        └── index.html
```

Pass `--output` to build somewhere else. It names the root of the whole tree, so `./dist` and `./dist/` are equivalent:

```bash
mdpress build --format site --output ./dist
# -> dist/index.html, dist/en/index.html, dist/zh/index.html
```

A path that looks like a file names the directory it would have lived in — `--output ./dist/book.html` builds into `dist/book/` — because a multi-language build produces a tree, not a single file.

File formats sit beside each language's site — `mdpress build --format pdf` writes `_book/en/<name>.pdf`. Set `output.filename` in a language's `book.yaml` to control that name:

```yaml
output:
  filename: "en-docs"     # -> _book/en/en-docs.pdf
```

### Switching languages

Readers see one language at a time. In a two-language book, every site page has a quiet switch in the toolbar, such as `EN` or `中`. On a phone, and in a book with three or more languages, the languages are listed under **More** (⋯). Without scripts, they are always listed in the toolbar.

The switch opens the **same page** in the other language, at the section being read when both pages have the same headings. Pages correspond by file name: `en/guide/setup.md` and `zh/guide/setup.md` are one page in two languages, with nothing to configure. A page that is not translated leads to the opening page of its chapter (`guide/README.md`), or else to the other language's home page.

When every language has a directory of its own, the site root opens the language chosen last time, or else the first of the browser's languages the book has, or else the first language in `LANGS.md`. With `output.default_language`, the root opens that language unless the reader chose another one before: the browser's languages are not asked, and a reader or search engine without scripts is sent there too. Search engines are told that the default language is the one for readers of other languages (`hreflang="x-default"`). A link to a page never redirects. To see the list of every output, PDF and ePub included, open the root with `#languages` at the end of its address.

### Search engines

Set `output.site_url` in each language's `book.yaml` to that language's address:

```yaml
output:
  site_url: "https://docs.example.com/zh/"
```

Translated pages then name each other with `hreflang` links, so a search engine offers each reader the right language.

A website that hosts the project can set the address for every language at once, from outside the book. See [Hosting a book](output-formats.md#hosting-a-book).

### Sharing images

The languages can share images kept beside `LANGS.md`, for example `![](../images/court.png)` from `en/guide.md` with the file in `images/court.png`. This also works when you build or preview one language on its own.

Directory names come from `LANGS.md`, not from the book title, so a title containing spaces or CJK characters never becomes part of a URL path.

A root `book.yaml` alongside `LANGS.md` is allowed, and its chapters are not required because each language directory has its own. It is **not** a place for shared metadata: each language is built from its own directory's config alone, so a title, author or theme set at the root is inherited by nothing. The root config is still loaded and validated, so an invalid value there (an unknown theme, say) fails the whole build.

### Building one language on its own

There is no `--lang` flag, but a language directory is a complete project, so you can build one by pointing mdPress at it:

```bash
mdpress build ./en --format site --output ./dist/en
```

Use this when you deploy each language separately. For a single deployable tree covering every language, prefer the whole-project build above.

### Previewing

Run `mdpress serve` in the directory of `LANGS.md` to preview every language. Editing in the browser works on one language at a time, so point it at that language's directory:

```bash
mdpress serve ./en --edit
```

## Linking Between Languages

Cross-language links are ordinary relative links and are **not** rewritten by mdPress; a link from `en/guide.md` to `../zh/guide.md` points outside the English book's build graph, and `mdpress doctor` will report it:

```
⚠ Detected 1 Markdown link(s) outside the build graph
    - ../zh/guide.md (from guide.md)
```

For a link that works in the deployed site, write the deployed URL instead:

```markdown
[中文版](/zh/guide.html)
```

## Deployment

The output tree is a normal static site, ready to upload as-is:

```
https://docs.example.com/          <- language switcher
https://docs.example.com/en/
https://docs.example.com/zh/
```

The root is a real `index.html`, so a web server serves it without extra configuration. A server that can redirect may send the root to the default language itself. It opens the reader's language at once, or its single-file HTML when no site was built. Each `<lang>/` directory is also self-contained, so a language can be deployed on its own to a separate domain or bucket.

## Troubleshooting

| Symptom | Cause |
| --- | --- |
| `at least one chapter is required` at the root | A root `book.yaml` without `LANGS.md` beside it. With `LANGS.md` present a chapter-less root `book.yaml` is fine. |
| `no language definitions found in LANGS.md` | No line in `LANGS.md` contains a Markdown link. |
| Book is titled "Untitled Book" | The language `book.yaml` uses top-level `title:` instead of `book: { title: … }`. Setting the title in the *root* `book.yaml` does not help; it is not inherited. |
| Site UI is in the wrong language | Set `book.language` (`en-US`, `zh-CN`, …) in that language's `book.yaml`. |
| Output landed somewhere unexpected | `--output` names the root of the whole tree. `./dist` and `./dist/` build into `dist/`; a file-like path names its directory, so `./dist/book.html` builds into `dist/book/`. |
