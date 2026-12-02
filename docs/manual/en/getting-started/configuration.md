# Configuration

Add a `book.yaml` when you want to choose the book title, author, chapter order or theme. A folder of Markdown files can also be previewed on its own.

## Configure the handbook

For the example in [Project Structure](project-structure.md), save this as `handbook/book.yaml`, next to `README.md`. Each file listed below must exist.

```yaml
book:
  title: Team Handbook
  author: Documentation Team
  language: en-US

chapters:
  - title: Welcome
    file: README.md
  - title: Set up your workstation
    file: chapters/setup.md
  - title: Your first day
    file: chapters/first-day.md
```

## What To Configure

- `book` for metadata, cover settings, and site branding (`favicon`, `logo`, `copyright`).
- `chapters` for the reading order. Nested `sections` are supported, and `section` labels a sidebar group.
- `style` for theme, fonts, page size, margins, and header/footer templates.
- `output` for generated formats, PDF settings, and site options (`site_url`, `edit_base`, `footer_html`, `show_theme_badge`).
- `markdown` for parsing behavior (`allow_html`).
- `variables` for your own `{{ key }}` template values.
- `plugins` for external executables.

Run `mdpress config show` to see the resolved result — every default applied, plus which
config file was loaded and where the theme came from. See the
[Configuration Reference](../reference/configuration.md) for every key.

## Existing projects

mdPress first reads `book.yaml`, then checks for GitBook configuration (`book.json` or `.gitbook.yaml`), a root `SUMMARY.md`, and MkDocs configuration (`mkdocs.yml` or `mkdocs.yaml`). Without an outline it discovers Markdown files.

For a MkDocs project, build from the directory containing the configuration. mdPress reads the local Markdown pages in `nav` from `docs_dir` (default `docs/`), preserving their order and labels. Nested group names appear together, for example `Guide / API`. The published book also uses `site_author`, `site_description`, and `copyright`. Unlisted pages are outside this book. For navigation that uses external URLs or plugins, create a `SUMMARY.md` next to the configuration and list the pages to publish.

Obsidian note links such as `[[topics/Setup#Install|Instructions]]` resolve to chapters in the published website, HTML and EPUB. A plain image embed such as `![[assets/diagram.png]]` uses a path from the project root. A bare image filename can also refer to a file beside the note. Use `![[assets/diagram.png|240]]` to set an image’s width or `![[assets/diagram.png|320x180]]` to set both dimensions in pixels. Link to other notes and PDFs with a standard Markdown link.

## Chapter Sources

- If `chapters` is present, mdPress uses those files.
- If `chapters` is empty or omitted, `SUMMARY.md` is parsed instead.
- Paths are relative to `book.yaml`.

## Notes

- `LANGS.md` enables multi-language builds when present.
- `GLOSSARY.md` is detected automatically.
- A `static/` directory is copied verbatim into the site root — that is where `CNAME`, `.nojekyll` and similar files belong.
- `mdpress init` can generate a starter `book.yaml` from existing Markdown files.
- `mdpress validate --strict` fails on warnings such as an unknown config key, which makes it usable as a CI gate.
