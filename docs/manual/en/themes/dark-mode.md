# Dark Mode and Soft Green

The multi-page site, the live preview, and single-file HTML follow the reader’s system appearance by default. Readers can also choose light, soft green, or dark mode. This preference applies to the web reader. The PDF keeps its print colors, and an EPUB reader controls its own appearance.

## Choose an appearance

On the site or in `mdpress serve`, open **More** (⋯) in the header and choose **Light mode**, **Soft green**, **System default**, or **Dark mode**. On narrow phones, open the sidebar to find these buttons. Single-file HTML has one theme button in the toolbar. Click it to cycle through the four choices. The browser remembers the choice when storage is available. In System mode the page also responds when the operating system changes appearance.

Soft green sets dark text on a pale green page. It is dimmer than a white page and has less contrast, for long reading. It is a matter of comfort and does not protect eyesight: a screen about as bright as its surroundings and regular breaks matter more than any color. Code, tables and links change with it, and text keeps a contrast of at least 4.5:1 with what is behind it. The system setting never turns it on: the reader has to choose it.

## Use the reader’s choice in your stylesheet

In both web formats, `html[data-theme="dark"]` matches the root element whenever the reader sees the dark palette. Write the light style first, then use that selector for the dark override. A reader can select Dark even when the operating system is using light mode. Soft green is `html[data-theme="warm"]`; the name is from the cream page it had before.

On the multi-page site, the theme’s color variables, such as `--color-text`, `--color-code-bg` and `--color-border`, switch to dark or warm colors by themselves. A rule that uses them needs no override for either.

For example, add these rules to the file referenced by `style.custom_css` to change the border of a Markdown block quote (a paragraph starting with `>`). [Set up a custom stylesheet](custom-css.md)

```css
#main-content blockquote {
  border-inline-start: 4px solid #265f70;
}
html[data-theme="dark"] #main-content blockquote {
  border-inline-start-color: #91d5e5;
}
```

## Check both modes

1. Run `mdpress serve --open` and open a chapter with a block quote. Choose **Light**. The quote should have a dark teal border.
2. Choose **Dark**. The border should turn pale blue. Reload the page and check that the choice is kept.
3. Choose **System**, then switch your operating system’s appearance. The border should follow it. You can also emulate `prefers-color-scheme` in your browser’s developer tools.
4. To check the single-file edition, stop the server with Ctrl+C and run `mdpress build --format html`. Open the generated file and repeat the check with its toolbar button.

## Code highlighting

Set `style.code_theme` in `book.yaml` to choose the syntax colors. With the setting below, light mode uses `github` and dark mode uses `github-dark`.

```yaml
style:
  code_theme: github
```

Dark code styles, such as `monokai`, `dracula` and `nord`, keep their colors and their dark background in every mode, soft green included. Light styles pair with `github-dark` in dark mode. If you omit `code_theme`, the book theme supplies the default. [Built-in themes](builtin-themes.md)
