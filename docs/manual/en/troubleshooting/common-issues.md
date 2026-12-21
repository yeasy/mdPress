# Common Issues and Solutions

Run the commands below from your book folder. Use `mdpress doctor` when a tool or font is missing, `mdpress validate` when something in the manuscript is missing, and `mdpress config show` when a setting seems to have no effect. [What doctor checks](doctor.md)

## Chrome Not Found

`mdpress build` defaults to PDF, which uses Chrome or Chromium. To read the book immediately, run `mdpress build --format html` and open the file named in the terminal. For a PDF, install Chrome or Chromium on the machine doing the build and run `mdpress doctor` there. In Docker, use `ghcr.io/yeasy/mdpress:full` for Chromium PDF output. [Installation guide](../getting-started/installation.md)

If the browser is already installed but mdPress cannot find it, set `MDPRESS_CHROME_PATH` to the browser executable. The following command uses Chrome installed in `/Applications` on a Mac.

```sh
export MDPRESS_CHROME_PATH="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
mdpress build --format pdf
```

If you already use Typst, `mdpress build --format typst` produces a PDF using that engine. [Output formats](../guide/output-formats.md)

## CJK Characters Look Wrong in PDF

If Chinese, Japanese or Korean characters appear as squares, check the fonts on the machine that generated the PDF. A font on your laptop may be missing from the build container. With the built-in `technical` or `elegant` theme, Chromium PDF embeds a set of print fonts that includes Simplified Chinese. A custom font setting or stylesheet can change the fonts used. [PDF typography](../guide/output-formats.md)

For a custom font, install one that contains the missing characters on the build machine and set `style.font_family` to its family name in `book.yaml`. For example, if Noto Sans CJK JP is installed, use `font_family: "Noto Sans CJK JP, sans-serif"` under `style`. Rebuild the PDF and check the same passage.

## A Chapter Is Missing or Out of Order

Run `mdpress config show` and find the `chapters` list. If the file is absent, add it to the list in `book.yaml` or to the `SUMMARY.md` that supplies your outline. Paths in the outline are relative to the book folder. If you are relying on automatic discovery, check that the command points to the folder containing your book. Run `mdpress validate --strict` to catch unlisted chapters before publishing. [Project structure](../getting-started/project-structure.md)

## Broken Internal Links

Run `mdpress validate` and open the chapter named in the diagnostic. Resolve the link relative to that chapter's folder and match the destination filename exactly, including case. For a link such as `[Install](../setup.md#requirements)`, check that `setup.md` is included in the book and that it still contains the heading you linked to. Then run validation again. [Writing links](../guide/writing-content.md)

## Images Not Showing

Start with the path in the Markdown file. For example, if `chapters/start.md` uses a picture stored at `assets/setup.png` in the book root, the chapter should contain `![Setup](../assets/setup.png)`. Run `mdpress validate` to check local image references. If a remote image disappears during offline builds, save a copy in the project and point the chapter at that file. [Working with images](../guide/writing-content.md)

## Mermaid Diagram Errors

Read the rule name in the build warning. `mermaid-not-prerendered` means mdPress could not draw diagrams in Chrome. Check the browser with `mdpress doctor` and rebuild. This matters for offline HTML and EPUB in particular. `mermaid-render-failed` identifies a diagram the renderer rejected. Open the chapter named in the warning, fix the indicated diagram, then rebuild. You can use the following two-node flowchart to check the renderer. [Writing diagrams](../guide/markdown-extensions.md)

````markdown
```mermaid
flowchart LR
  Draft --> Review
```
````

## The Site Opens, but Search Does Not Work

Export and copy the whole site folder. When you open it from disk, search loads `search-index.js` from beside `index.html`. On a web server, check that `search-index.json` at the same location is accessible. Open the site, press **⌘K** or **Ctrl+K**, and search for a distinctive word from a chapter. Single-file HTML searches its own contents and can be shared on its own. [Search guide](../guide/search.md)

## Blank or Missing PDF Pages

Build a single-file HTML copy first and find the affected passage. If the chapter is missing there as well, check the outline with `mdpress config show`. If only the PDF layout is affected, check custom print CSS for forced page breaks near that passage. If the PDF command reports a timeout, increase `output.pdf_timeout` in `book.yaml` and try again. For example, `pdf_timeout: 300` under `output` allows five minutes. [PDF settings](../reference/configuration.md)

## Slow Builds

Use `mdpress serve --open` while writing so you can read edits as you save them. When an export is slow, build just the format you need, for example `mdpress build --format pdf --verbose`, and check which stage takes the time. `mdpress cache info` shows the cache location and size. To compare a build with caching disabled for that run, add `--no-cache`. [Build performance](../best-practices/performance.md)

## A plugin cannot be loaded and the build stops

If any plugin declared in `book.yaml` cannot be loaded, `mdpress build` and `mdpress serve` stop, so a book is never published without it. Use the plugin name in the error to check that `path` is right and that the file is inside the book folder. On macOS and Linux, also make the file executable with `chmod +x`. To export the book in the meantime, run `mdpress build --no-plugins`. [Why a plugin fails to load](../plugins/building-a-plugin.md)

## Upgrade Issues

`mdpress upgrade --check` checks for a release. If `mdpress upgrade` says your installation is managed by Homebrew or another package manager, use the command it prints.

If the message says a second source could not confirm the checksums, cosign is not installed and the Homebrew tap could not vouch for this download. This happens on Windows, and for a few minutes after a new release. Install [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) and try again, or download the new version from the [release page](https://github.com/yeasy/mdPress/releases/latest). If it says the two checksums differ, do not install the file. [How upgrades are verified](../reference/cli-commands.md#upgrade)

After updating, run `mdpress --version` in the terminal you normally use. [Installation and updates](../getting-started/installation.md)

## Additional Help

Include the mdPress version, operating system, exact command and error message in your report. For a build error, rerun the failing command with `--verbose`. For a layout issue, a short chapter that shows the problem and the relevant settings in `book.yaml` make it easier to reproduce. [Report an issue](https://github.com/yeasy/mdPress/issues)

In the macOS app, turn on **Settings → Diagnostics → Detailed logging**, repeat what went wrong, then choose **Help → Export Diagnostics…**. Check the report and save it to attach to your issue. It lists the app and macOS versions and what the app did this session, such as engine runs, imports, AI request timing, and script errors in the reader. It leaves out your text, selections, and AI conversations, shortens web addresses to the site name, and replaces your home folder with `~`. Detailed logging turns itself off after 24 hours. Developers can follow the same events live:

```sh
/usr/bin/log stream --level debug --predicate 'subsystem == "io.github.yeasy.mdpress.desktop"'
```
