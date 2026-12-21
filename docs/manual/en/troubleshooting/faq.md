# Frequently Asked Questions

## Can I use mdPress without Go installed?

Yes. Download the command-line tool for your operating system and processor, extract it, and run it from a terminal. If you prefer to edit and export in a window, the Mac desktop app can open the same Markdown manuscript. On Windows and Linux, try the [mdPress Desktop preview](../guide/cross-platform-desktop.md). [Installation guide](../getting-started/installation.md) · [Mac desktop guide](../guide/desktop.md)

## Can I build in Docker?

Yes. Mount the book folder at `/book` and choose a format. The standard `ghcr.io/yeasy/mdpress` image builds HTML, sites and EPUB. Use `ghcr.io/yeasy/mdpress:full` for PDF, since it includes Chromium. The installation guide includes the complete commands. [Using Docker](../getting-started/installation.md#docker)

## Can I publish the Markdown files I already have?

Yes. If your chapters are in `docs/`, run `mdpress serve docs --open` from the project root. mdPress can discover chapters in a folder or follow an existing GitBook `SUMMARY.md`. For a MkDocs book, give it the project folder containing `mkdocs.yml` so it can read your navigation. If the repository contains several books, point mdPress at one book at a time. [Project structure](../getting-started/project-structure.md)

## How do I organize chapters?

If your `book.yaml` has a `chapters` list, its order is the reading order. To add a chapter, create the Markdown file and add its title and path to the list. If your book uses `SUMMARY.md` for its outline, add a link there. For example, `[Installation](guide/install.md)` links to `guide/install.md` from a root-level `SUMMARY.md`. [Organizing a large book](../best-practices/organizing-large-books.md)

## Can I include one Markdown file inside another?

mdPress has no general-purpose Markdown include directive. To give a passage its own place in the book, save it as a chapter and add a link to it from other chapters. If you need the same text inserted into several files, expand it in a preprocessing step before running `mdpress build`.

## Should I share an HTML file or publish a site?

Choose `html` to send someone the entire book as one file. Choose `site` to publish a website with a page per chapter. For example, run this from the book folder to build both. The command prints the path to the HTML file and the site's `index.html`.

```sh
mdpress build --format html,site
```

To publish on GitHub Pages or another static host, deploy the entire site folder, including its search index and assets. For print, use `--format pdf` with Chrome or Chromium. If you have the Typst command-line tool, `--format typst` also produces a PDF. For an e-reader, choose `--format epub`. [Output formats](../guide/output-formats.md) · [Publishing with CI](../best-practices/ci-cd.md)

## Does mdPress need internet?

You can build from local Markdown and images while offline once the tools you need are installed. Building from a GitHub URL or downloading an image requires a connection. For an offline edition, keep the images in the project and use relative paths in your chapters.

Formulas are typeset during the build. For Mermaid diagrams, make Chrome or Chromium available so mdPress can embed the diagrams it can draw. If a diagram cannot be embedded, HTML and site readers need a connection to load Mermaid, and the EPUB shows the diagram source. [Math and diagrams](../guide/markdown-extensions.md)

## Can I write equations in LaTeX?

Use `$…$` for a formula in a sentence and `$$…$$`, or a code block with the language `math`, for a formula on a line of its own. You can paste this example directly into a Markdown chapter.

```markdown
A circle of radius $r$ has the following area.

$$A = \pi r^2$$
```

mdPress includes KaTeX for web, EPUB and Chromium PDF output. The Typst PDF backend supports a subset of LaTeX and warns about unsupported commands. [Markdown extensions](../guide/markdown-extensions.md) · [Output formats](../guide/output-formats.md)

## How do I add footnotes?

Put a reference after the sentence and define it in the same chapter. The label after `^` must match in both places.

```markdown
The survey covered three teams.[^survey]

[^survey]: Interviews took place in February.
```

## Can readers search the book?

In a site or a single-file HTML book, press **⌘K** on macOS or **Ctrl+K** on Windows and Linux. Enter a term and choose a result to jump to the passage. Search runs in the reader's browser. In a PDF or EPUB, use the reading app's Find command. [Searching a book](../guide/search.md)

## Can I use custom themes?

Yes. To try the built-in `elegant` theme, set `style.theme` in `book.yaml` and rebuild.

```yaml
style:
  theme: elegant
```

`mdpress themes list` shows the built-in choices. For a custom theme, put a theme definition in `themes/<name>.yaml` and use its name in `style.theme`. For a few changes to an existing theme, set `style.custom_css` to the path of your CSS file. [Themes](../themes/builtin-themes.md) · [Custom CSS](../themes/custom-css.md)

## Can I use custom fonts?

Yes. Set `style.font_family` to a font family or list of families. When building a Chromium PDF with a system font, install it on the machine that builds the book. For a web font or separate heading and body fonts, use a stylesheet. [Custom CSS](../themes/custom-css.md) · [PDF typography](../guide/output-formats.md)

## How do I add a cover image?

If the first chapter is `README.md`, add `![Book cover](assets/cover.png)` there. Chromium PDF uses this image for the cover and omits it from the chapter. To specify an image in `book.yaml`, set `book.cover.image` to a relative path such as `assets/cover.png`. Keep `output.cover` enabled.

To change the default header or footer, set `style.header` or `style.footer`. [Configuration reference](../reference/configuration.md) · [Headers and footers](../themes/headers-footers.md)

## Can I use plugins?

Yes. Register the plugin executable in `book.yaml`. Local builds run the plugins declared by the book. If one cannot be loaded, the build stops and names it. For a remote book, mdPress skips its plugins unless you explicitly pass `--allow-plugins`. [Writing a plugin](../plugins/building-a-plugin.md)

## Can I build from GitHub repositories?

Yes. Pass the repository URL to `mdpress build`. If the book lives in a subdirectory, specify it with `--subdir`. For example, this command builds the project's bilingual manual as a site. Open `manual-site/index.html` to choose a language.

```sh
mdpress build https://github.com/yeasy/mdPress --subdir docs/manual --format site --output ./manual-site
```

## Can I sell books created with mdPress?

Yes. The project's MIT license permits commercial use of the software. For your book, check that you have permission to publish its text, images and other third-party material. [mdPress license](https://github.com/yeasy/mdPress/blob/main/LICENSE)

## Can I password-protect my PDF?

Export the PDF, then add the password in a PDF editor or encryption tool. mdPress does not offer a PDF password setting.

## How do I get help?

For a missing chapter, failed export or broken link, start with [Common issues and solutions](common-issues.md). If you still need help, include the output of `mdpress --version`, the command you ran, its error message and the smallest example that reproduces the problem in a [GitHub issue](https://github.com/yeasy/mdPress/issues).
