# Configuration Reference

This page documents `book.yaml`. Paths are relative to the config file. If `chapters` is empty, `SUMMARY.md` is used instead.

## Defaults

- `book.title`: `Untitled Book`
- `book.language`: `en-US`. Zero-config discovery overrides this by sniffing the content, so a Chinese book gets `zh-CN` without any configuration
- `style.theme`: `technical`
- `style.page_size`: `A4`
- `style.code_theme`: empty — inherits the theme's code style (`github` for technical/elegant, `bw` for minimal); set an explicit value to override
- `output.filename`: empty — the artifact name is derived from the book title (or the directory name) unless you set it
- `output.toc`, `output.cover`, `output.header`, `output.footer`: enabled
- `output.toc_max_depth`: `2`
- `output.generate_bookmarks`: `true`
- `output.show_theme_badge`: `false`
- `markdown.allow_html`: `true`
- `plantuml.server`: empty — no remote rendering; diagrams are rendered locally only
- `plantuml.jar`: empty — falls back to `PLANTUML_JAR`, then `plantuml` on `PATH`

`mdpress config show` prints the effective configuration for a project — every default
above as it actually resolved, plus the theme source and the file each format would be
written to. Use it before assuming a setting did not take effect.

## `book`

| Field | Type | Notes |
| --- | --- | --- |
| `title` | string | Required. |
| `subtitle` | string | Optional. |
| `author` | string | Optional. |
| `version` | string | Optional. |
| `language` | string | BCP 47 tag such as `en-US` or `zh-CN`. |
| `description` | string | Metadata for EPUB and HTML. |
| `cover.image` | string | Path to the cover image. |
| `cover.background` | string | Background color when no cover image is used. Light backgrounds (including `white` and named/`rgb()` colors) automatically get dark cover text. |
| `favicon` | string | Site icon for the `site` format: a project-relative image path or an absolute URL. When empty, see [the icon in the browser tab](#the-icon-in-the-browser-tab). |
| `logo` | string | Image shown above the title in the site sidebar: a project-relative image path or an absolute URL. Empty shows no logo. |
| `copyright` | string | Short notice rendered in each site page's footer, e.g. `© 2026 Acme Inc.`. Empty renders no notice. Also the EPUB's rights statement (`dc:rights`). |
| `publisher` | string | EPUB publisher (`dc:publisher`). |
| `isbn` | string | EPUB identifier when it is a valid ISBN-10 or ISBN-13; hyphens and spaces are ignored. |
| `date` | string | EPUB publication date (`dc:date`), ideally `YYYY` or `YYYY-MM-DD`. |
| `subjects` | list of strings | EPUB subjects (`dc:subject`), e.g. `[Programming, Go]`. |

For Chromium PDF output, `book.cover.image`, `book.cover.background` and a cover supplied by a plugin take precedence over artwork in the manuscript. Set `output.cover: false` to omit the cover page.

Otherwise, if the first chapter is `README.md` in the book root, mdPress moves the first qualifying image to the cover page. The image must be a local PNG or JPEG. Its alt text must contain the word `cover` or `封面`. Use the filename `cover` or `封面` before the extension, or include the full book title in the alt text. If no image qualifies, mdPress generates a [title page in the selected theme](../themes/builtin-themes.md).

### The icon in the browser tab

Without a `favicon`, mdPress cuts a small square out of the cover, around its most colorful part. It takes the first of these:

1. the cover in `cover.image`;
2. a PNG, JPEG or SVG file named `cover` in the book's folder;
3. the picture that the folder's `README.md` labels as the cover, by the same rule as for the PDF above.

A book without a cover gets an emoji chosen by its title, so it stays the same as long as the title does. The single-file HTML has the same icon, but does not read `favicon`.

## `chapters`

`chapters` is an ordered list of chapter definitions:

```yaml
chapters:
  - title: Introduction
    file: README.md
  - title: Part One
    file: part-1.md
    sections:
      - title: Setup
        file: part-1/setup.md
```

- `title` is what readers see in navigation.
- `file` is required and must point to a Markdown file.
- `sections` nests more chapters under the current item.
- `section` is an optional group label rendered above this chapter in the site sidebar, starting a new group. It is carried on a real chapter rather than being a file-less entry of its own:

  ```yaml
  chapters:
    - title: Introduction
      section: Getting Started   # starts the "Getting Started" group
      file: README.md
    - title: Installation
      file: install.md           # continues the same group
    - title: CLI
      section: Reference         # starts the "Reference" group
      file: cli.md
  ```

- `SUMMARY.md` uses Markdown links and indentation to express the same tree; its `## Part I` headings set `section` on the chapter that follows.

## `style`

- `theme`: a built-in theme (`technical`, `elegant`, `minimal`), the name of a custom theme defined at `themes/<name>.yaml` (or `.yml`) in the project, or a path to a YAML theme file (e.g. `theme: mytheme.yaml`, relative to `book.yaml`). A `themes/<name>.yaml` file also overrides the built-in theme of the same name. See the theme file schema in [Built-in Themes](../themes/builtin-themes.md).
- `page_size`: `A4`, `A5`, `Letter`, `Legal`, or `B5`.
- `font_family`, `font_size`, `code_theme`, and `line_height` control typography. Leaving `code_theme` empty inherits the theme's code style; code highlighting automatically gets a dark-mode counterpart (e.g. `github` → `github-dark`) in site/HTML output. Readers of a multi-page site can [change the line spacing](../guide/output-formats.md#line-spacing) from there.
- `margin` sets top, bottom, left, and right margins in millimeters.
- `header` and `footer` override the default PDF layout. Body pages show the book title on the left and the chapter title on the right when space permits. The page number is centered in the footer. Each setting accepts `left`, `center` and `right` strings with [template tokens](template-variables.md) such as `{title}`, `{author}`, `{page}` and `{pages}`. See [Headers and Footers](../themes/headers-footers.md).
- `custom_css` points to an extra CSS file.

## `output`

| Field | Type | Notes |
| --- | --- | --- |
| `filename` | string | Base filename for generated output. |
| `formats` | list[string] | Supported values: `pdf`, `html`, `site`, `epub`, `typst`. |
| `toc` | bool | Include a table of contents. |
| `toc_max_depth` | int | Maximum PDF contents depth, from `1` (top-level chapters) to `6`. |
| `toc_chapter_numbers` | bool | Default `true`. Adds chapter labels such as `Chapter 1` to chapters that have no number, in titles, sidebars and contents. Set to `false` to use chapter titles alone. |
| `section_numbers` | string | Section numbers: `auto` (default), `on` or `off`. See [Automatic numbering](#automatic-numbering). |
| `section_number_depth` | int | Deepest level that takes a number, from `2` to `6`, counting the chapter as level 1. Default `3`, which numbers down to `1.1.1`. |
| `cover` | bool | Include the cover page. |
| `header` | bool | Enable the page header. |
| `footer` | bool | Enable the page footer. |
| `pdf_timeout` | int | PDF generation timeout in seconds. |
| `watermark` | string | Watermark text. |
| `watermark_opacity` | float | Opacity from `0.0` to `1.0`. |
| `margin_top` | string | PDF or Typst margin override such as `20mm`. |
| `margin_bottom` | string | PDF or Typst margin override such as `20mm`. |
| `margin_left` | string | PDF or Typst margin override such as `20mm`. |
| `margin_right` | string | PDF or Typst margin override such as `20mm`. |
| `generate_bookmarks` | bool | Generate PDF bookmarks. |
| `site_url` | string | Public base URL of the deployed site (e.g. `https://user.github.io/repo`). When set, a spec-compliant `sitemap.xml` with absolute `<loc>` and `<lastmod>` entries is generated for the `site` format; without it no sitemap is written. |
| `language_paths` | map | With `LANGS.md`: the folder of the output each language is published in, by the directory `LANGS.md` names (`.` for the book beside it), e.g. `{.: zh/}`. A language left out is published in its own directory. See [Multi-language books](../guide/multi-language.md#a-folder-for-every-language). |
| `default_language` | string | With `LANGS.md` and every language in a folder: the language the site root opens, e.g. `zh-CN`. |
| `edit_base` | string | Base URL for "Edit this page" links (e.g. `https://github.com/user/repo/edit/main/`). When set, each site chapter gets an edit link. |
| `tagged_pdf` | bool | Generate an accessible tagged PDF (default `true`). Set `false` for noticeably smaller files at the cost of accessibility tagging. |
| `footer_html` | string | A line in the footer of every site page, in place of the default "Built with mdPress", which is on the last page of the book only. Unset keeps the default; an explicit empty string (`footer_html: ""`) removes the line entirely. The value is emitted as raw HTML, on the same trust footing as raw HTML in your Markdown. |
| `head_html` | string | Added at the end of every site page's `<head>`, such as a stylesheet or a script for visit statistics. Raw HTML, like `footer_html`. Write addresses in full or from the server's root (`/style.css`), because pages sit at different depths. |
| `sidebar_html` | string | Shown above the book's title in the site sidebar, such as a link back to your list of books. Raw HTML. |
| `menu_html` | string | Added at the head of the tools in the toolbar's **More** (⋯) menu. A `<button>` or `<a>` looks like the menu's own entries. Raw HTML. |
| `show_theme_badge` | bool | Render the theme name as a badge in the site sidebar (default `false`). |

`style.margin` and the `output.margin_*` fields are separate. Use `style.margin` for general layout settings and `output.margin_*` for PDF or Typst overrides.

### Automatic numbering

Headings need no hand-written numbers. mdPress numbers chapters and sections in the output and leaves the Markdown as written.

- **Chapter labels**: a top-level chapter without a number is shown as `Chapter 1`, `Chapter 2`. The title page, preface, appendices, afterword and change log take no number.
- **Section numbers**: headings inside a chapter, and chapters nested under it, are shown as `1.1`, `1.1.1`, three levels deep by default.
- **Where they appear**: body headings, sidebars, previous and next links, the PDF contents and bookmarks, the ePub contents, cross-references, and the Typst PDF.

Numbers you wrote yourself are recognized:

- A chapter titled `Chapter 3`, `3.` or `第三章` stays as written, and later chapters count on from it. A number taken from a file name, as in `30_Title`, is shown as `30 Title`. When the chapters of a new part start again at 1, the count does too.
- With `section_numbers: auto`, a level you number by hand takes no more numbers. Headings left bare on purpose there, such as "Further reading", stay bare, and so do those below them. A deeper level without numbers of its own goes on from yours: the headings under `3.4 Changes` show `3.4.1` and `3.4.2`.
- With `section_numbers: on`, only sections without a number get one, counting on from the numbers you wrote.
- A heading that opens with a step number, such as `1. Install`, `2) Run` or `一、安装`, is not numbered again.

A chapter's closing "Summary", "Chapter summary" or "Recap" takes no number and is not counted, whether it is a heading or a page of its own.

A collection whose chapter numbers start again in a later part, such as blog articles numbered by year, takes no section numbers by default: each article stands alone, and `1.1` would name a section in several of them. A plain folder of Markdown files, without `book.yaml` or `SUMMARY.md`, is not numbered by default either. Set `section_numbers: on` to number them.

Exclude a single heading with `{.unnumbered}`. The headings below it are not numbered either:

```markdown
## Acknowledgments {.unnumbered}
```

To turn numbering off:

```yaml
output:
  toc_chapter_numbers: false
  section_numbers: off
```

## `markdown`

| Field | Type | Notes |
| --- | --- | --- |
| `allow_html` | bool | Whether raw HTML written in Markdown reaches the output (default `true`). |

mdPress treats Markdown sources as trusted input — they come from the same repository as
`book.yaml` — so raw HTML passes through unfiltered by default, including `<script>` and
`<iframe>`. A project that renders Markdown it did not write (community contributions, user
submissions) should turn that off; each HTML block is then replaced with an
`<!-- raw HTML omitted -->` comment:

```yaml
markdown:
  allow_html: false
```

A remote source (for example `mdpress build github.com/owner/repo`) is not yours either, so
`build` and `serve` render it with `allow_html` off whatever its `book.yaml` says. Pass
`--allow-html` to render its raw HTML when you trust the repository.

## `plantuml`

Controls how ```plantuml blocks are rendered to SVG at build time (see
[Markdown Extensions](../guide/markdown-extensions.md#plantuml-diagrams)).

| Field | Type | Notes |
| --- | --- | --- |
| `jar` | string | Path to `plantuml.jar` (relative to `book.yaml`), run with `java -jar`. Unset falls back to the `PLANTUML_JAR` environment variable, then the `plantuml` command on `PATH`. |
| `server` | string | Base URL (`http://` or `https://`) of a PlantUML server. Empty by default, so diagrams are never sent anywhere. When set it is used instead of a local installation, and **the server receives every diagram's source**. `localhost` is allowed; other private addresses are refused. |

```yaml
plantuml:
  server: http://localhost:8080   # self-hosted: docker run -p 8080:8080 plantuml/plantuml-server
```

## `variables`

User-defined template variables, usable in Markdown as `{{ key }}` alongside the built-in
`book.*` / `style.*` / `output.*` values:

```yaml
variables:
  product: mdPress
  release: "2.1"
```

```markdown
Welcome to {{ product }} {{ release }}.
```

Substitution deliberately skips fenced and inline code, so a book documenting a templating
syntax does not corrupt its own examples. An unrecognized variable is reported rather than
shipped to the reader as literal braces.

## `plugins`

Plugins are external executables that run in declaration order.

```yaml
plugins:
  - name: word-count
    path: ./examples/plugins/word-count
    config:
      warn_threshold: 500
```

- `name` is the plugin identifier.
- `path` points to the executable, relative to `book.yaml`.
- `config` is passed to the plugin as JSON data.

> **Security note:** plugins are executables that run on your machine during build and serve (including at probe time). Only build/serve projects you trust. Since v0.7.12, remote sources refuse to run plugins unless `--allow-plugins` is passed. See the [plugin overview](../plugins/overview.md).

## The `static/` Directory

Not a `book.yaml` key, but part of the project layout: anything in a `static/` directory
beside `book.yaml` is copied verbatim into the root of the `site` output. mdPress already
generates `.nojekyll` and `robots.txt`; a file of the same name in `static/` overrides the
generated one. Use `static/` to ship files mdPress does not generate — `CNAME`, an
`_headers` file — or to replace a generated one:

```
book.yaml
static/
├── CNAME
└── .nojekyll
```

Do not hand-place such files in `_book/` instead: the next build replaces that directory
atomically and they are destroyed.

## Discovery Note

`book.json` is supported for GitBook compatibility when `book.yaml` is absent, but this page focuses on `book.yaml`.
