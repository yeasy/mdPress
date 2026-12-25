# Custom CSS

Use a stylesheet to change how your book looks in the browser. The example below gives chapter links and section headings a matching accent in both the multi-page site and single-file HTML.

## Add a stylesheet

Create `styles/custom.css` in your book directory. In `book.yaml`, set `custom_css` under the existing `style` section. The path is relative to `book.yaml`.

```yaml
style:
  theme: technical
  custom_css: styles/custom.css
```

Paste these rules into `styles/custom.css`.

```css
:root {
  --color-link: #075e54;
}

html[data-theme="dark"] {
  --color-link: #83e1cd;
}

#main-content h2 {
  border-inline-start: 4px solid var(--color-link);
  padding-inline-start: 0.6em;
}

#main-content p a {
  color: var(--color-link);
  text-decoration: underline;
}
```

Open a chapter that contains a second-level heading and a link in a paragraph. The heading should have a green bar on its left, and the link should be green and underlined. Switch to dark mode to see the lighter accent. Both rules use `var(--color-link)` to read the color. A CSS variable you define yourself takes effect wherever you use it in a rule.

Run `mdpress serve --open` to preview the site. To check both web formats, press Ctrl+C and run `mdpress build --format site,html`. Open a chapter from `_book/index.html`, then open the separate HTML file named in the build output.

## Adjust type, tables, and code blocks

Both web formats put the reading area inside `#main-content`. Add the rules you need to the same stylesheet. These set the paragraph font and line spacing, round the corners of code blocks, give table cells more room, and thicken the border of a Markdown note (`> [!NOTE]`).

```css
#main-content p {
  font-family: Georgia, serif;
  font-size: 1.125em;
  line-height: 1.7;
}

#main-content pre {
  border-radius: 8px;
}

#main-content table :is(th, td) {
  padding: 0.6em 0.9em;
}

#main-content .alert-note {
  border-inline-start-width: 6px;
}
```

Use a media query for a smaller screen. Here the paragraph text changes from `1.125em` to `1em` when the viewport is 600 pixels wide or narrower. With `em`, the paragraphs follow the [text size](../guide/output-formats.md#text-size) a reader chooses.

```css
@media (max-width: 600px) {
  #main-content p {
    font-size: 1em;
  }
}
```

For syntax colors, choose a highlighting style with `style.code_theme` in `book.yaml`. The built-in themes use Chroma to highlight code. [Dark mode and code colors](dark-mode.md)

## Adjust Chinese line breaks and line length

Chinese pages end lines between words and justify paragraphs, and the multi-page site keeps prose to 44 characters a line. Add the rule you need to align text to the left, to break after any character again, or to allow longer lines on wide screens:

```css
/* Aligned to the left, with even character spacing */
#main-content .phrase-wrapped {
  text-align: start;
}

/* Aligned to the left, breaking after any character */
#main-content .phrase-wrapped {
  text-align: start;
  word-break: normal;
}

/* Longer lines */
html:lang(zh) {
  --prose-measure: 60ric;
}
```

The last rule applies to the multi-page site only, and the content column still limits the line.

## Style the site navigation

On the multi-page site, the current chapter link has `aria-current="page"`. This example makes that link bold and adds space between the letters in the heading above the page’s table of contents.

```css
.sidebar .sidebar-nav .nav-chapter[aria-current="page"] {
  font-weight: 700;
}

.page-toc .page-toc-header {
  letter-spacing: 0.08em;
}
```

For changes inside chapters, inspect `.content` on the site and `.chapter-content` in single-file HTML. In browser developer tools, select the element and check its computed styles to see which rule supplied the final value. If your stylesheet is missing, run `mdpress validate` to check the path in `book.yaml`.
