# Headers and Footers

Chromium adds headers and footers to PDF output. Use `book.yaml` to customize them.

## Defaults

On body pages, the header shows the book title on the left and the top-level chapter title on the right. Sections retain their parent chapter’s title. Long titles end in an ellipsis in the header only.

The footer shows a centered page number. The table of contents has a page number but no default header. The cover has neither.

## Basic Configuration

Set `style.header` or `style.footer` to replace the corresponding default. Each accepts up to three fields, `left`, `center` and `right`. This example keeps the book title and replaces the chapter title with the author’s name.

```yaml
style:
  header:
    left: "{title}"
    right: "{author}"

  footer:
    center: "{page} / {pages}"
```

To keep the chapter title while customizing the footer, omit `style.header` entirely. Custom headers have no token for the current chapter.

## Switching Headers and Footers Off

The `output.header` and `output.footer` booleans act as on/off switches:

```yaml
output:
  header: false   # never render a header
  footer: false   # never render a footer (also disables the default page number)
```

Both default to `true`.

## The Cover Page

The cover counts as page 1 even though its number is hidden. If the table of contents follows the cover, its first page is 2. Set `output.cover: false` to start numbering at the table of contents.

## Supported Tokens

| Token | Replaced with |
| --- | --- |
| `{page}` | Current page number |
| `{pages}` | Total number of pages |
| `{title}` | The book title from `book.yaml` |
| `{author}` | The author from `book.author` |

Legacy Go-template-style tokens from older scaffolded configs are also accepted: `{{.PageNum}}` (= `{page}`), `{{.TotalPages}}` (= `{pages}`), `{{.Book.Title}}` (= `{title}`), and `{{.Book.Author}}` (= `{author}`). `{{.Chapter.Title}}` is accepted for compatibility but expands to nothing — Chrome print templates have no per-chapter context.

Everything else is treated as literal text (HTML-escaped for safety), so you can freely combine tokens with fixed text:

```yaml
style:
  footer:
    left: "© 2026 Acme Corporation"
    center: "Page {page} of {pages}"
    right: "{title}"
```

## Examples

### Page X of Y

```yaml
style:
  footer:
    center: "Page {page} of {pages}"
```

### Title in the Header, Page Number in the Footer

```yaml
style:
  header:
    left: "{title}"
  footer:
    center: "{page}"
```

### Draft Marker

```yaml
style:
  footer:
    center: "DRAFT — {title} — {page}"
```

For a diagonal DRAFT overlay across the page instead, use `output.watermark`.

## Styling

Custom headers and footers use small gray text in the system font. Adjust `output.margin_top` and `output.margin_bottom` to leave more room.

## Troubleshooting

### Tokens Appear Literally in the PDF

1. Check the spelling — supported tokens are exactly `{page}`, `{pages}`, `{title}`, and `{author}` (case-sensitive).
2. Check that you are generating PDF output; headers/footers do not apply to other formats.

### No Header Appears

Check a chapter page. The default header needs a top margin of at least 12 mm and at least 60 mm of text width between the side margins. Check that `output.header` is enabled and remove any `style.header` setting to restore the default.

### Header/Footer Overlaps Content

Increase the PDF margins:

```yaml
output:
  margin_top: "20mm"
  margin_bottom: "20mm"
```

## Complete Example

```yaml
book:
  title: "mdPress Documentation"
  author: "mdPress Team"

chapters:
  - title: Introduction
    file: chapters/01-introduction.md
  - title: Installation
    file: chapters/02-installation.md

style:
  theme: technical
  header:
    left: "{title}"
    right: "{author}"
  footer:
    center: "Page {page} of {pages}"

output:
  header: true
  footer: true
  margin_top: "18mm"
  margin_bottom: "18mm"
```

See [Custom CSS](./custom-css.md) and [Built-in Themes](./builtin-themes.md) for more styling options, and the [template token reference](../reference/template-variables.md) for the full token list.
