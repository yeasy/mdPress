# Using mdpress doctor

Run `mdpress doctor` in your book folder when a build fails on one machine or you need to check which tools are available. It reports the environment, tries to load the book and checks links between chapters. To check a book from its parent directory, pass its folder name.

```sh
mdpress doctor my-book
```

## What Each Check Means

| Finding | What to do |
| --- | --- |
| Chrome or Chromium is missing | Install a browser for `--format pdf`, or use `--format typst` if the Typst command is available. A missing PDF backend still lets you export text and images as HTML, a site or EPUB. |
| CJK fonts are missing | If Chinese, Japanese or Korean characters look wrong in your PDF, check font availability on the build machine. |
| The runtime cache does not exist yet | The first build can create it. `mdpress cache info` shows the configured location. |
| Git or the connection to GitHub is unavailable | Check these if you plan to use a GitHub repository URL. You can build a local book with local resources while offline. |
| A configured plugin fails its check | Verify the executable path in `book.yaml`. Run `mdpress doctor --verbose` for details about the plugin's response. |
| PlantUML is unavailable | If the book uses PlantUML diagrams, configure a renderer or they will appear as source blocks. |

The report also lists the platform and the Go version built into your copy of mdPress. The prebuilt command-line tool already includes the Go runtime. [Installation guide](../getting-started/installation.md) · [Common issues and solutions](common-issues.md)

## Checking the Project

- **The book has chapters in `book.yaml`.** A missing `SUMMARY.md` is normal. If the config file has a different name, give doctor the same `--config` path you use for the build.
- **The book has only Markdown files.** Doctor tries the same chapter discovery used for a build. If it finds no book, check the target directory and add a chapter or run `mdpress quickstart my-book` to create a sample in a new folder.
- **A chapter links outside the book.** Read the source and target paths in the warning. If the target is part of the book, add it to the outline. Check local links, images and heading anchors with `mdpress validate`.

## Reports

Use `--report` to save the results. Choose `.md` for a report you can attach to an issue or `.json` for a script. To avoid putting the report in the book's chapter list, save it outside the manuscript folder.

```sh
mdpress doctor my-book --report doctor-report.md
mdpress doctor my-book --report doctor-report.json
```

The JSON fields `project_loadable` and `top_level_chapters` describe the book. `chromium_available` and `typst_available` describe the PDF tools. When present, `warnings` contains messages about both warnings and errors.

## Using Doctor In CI

Use `--strict` if an error-level finding should stop the job. Examples include an invalid explicit configuration, an unusable plugin or the absence of both PDF tools. Ordinary warnings do not fail this check. In particular, an empty, existing directory produces a warning: check `project_loadable` in the report or run `mdpress validate` to confirm that a book is present. Without `--strict`, findings are informational, but an invalid target or a report that cannot be written still fails the command.

For a print workflow, check the environment and manuscript, then build the actual PDF. `validate --strict` also treats manuscript warnings as failures.

```sh
mdpress doctor my-book --strict --report doctor-report.json
mdpress validate my-book --strict
mdpress build my-book --format pdf
```

If the job only publishes a website, validate the book and run `mdpress build my-book --format site`. [Automating builds](../best-practices/ci-cd.md)
