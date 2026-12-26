# Migrating from GitBook or HonKit

Start in the directory containing `book.json`, `.gitbook.yaml` for a Git Sync book, or a standalone `SUMMARY.md`. To see how the original book renders, run `mdpress serve --open --output ../mdpress-preview` with a new preview directory. Press Ctrl+C to stop it. If the outline and chapters already look right, you can publish from the existing sources. Use migration when you want mdPress configuration or need to convert GitBook template tags.

## Preview and apply the changes

```sh
mdpress migrate --dry-run
```

Read the report printed in the terminal. It groups the proposed changes under headings such as `Created`, `Modified`, `Skipped`, `Notes`, and `Warnings`. A dry run leaves the project untouched. To save the preview for review, redirect the command’s output to a file of your choice, for example `mdpress migrate --dry-run > ../migration-preview.txt`.

Commit your current work or make a separate copy of the project. Once you have reviewed the proposed changes, apply them in place.

```sh
mdpress migrate
```

For a project with `book.json`, the command writes `book.yaml` alongside it and keeps the JSON file. It skips an existing `book.yaml` by default and can still rewrite Markdown. Use `--force` only if you intend to replace the YAML and have saved a copy of it. Each time mdPress rewrites a Markdown file, it saves the original beside it as `<filename>.bak`, for example `setup.md.bak`. An earlier backup is never overwritten: the next one is `setup.md.bak.1`, then `setup.md.bak.2`. This backup covers the Markdown file it accompanies.

## What to review

| Source | Result |
| --- | --- |
| `SUMMARY.md` and assets | mdPress reads the existing chapter list. Images stay in place and keep their original Markdown paths. |
| `book.json` metadata | Title, author, description, language, and version carry over to `book.yaml`. When `root` or `structure.summary` relocates the outline, the converter uses it to write explicit chapter paths. Review any warnings about a renamed or relocated glossary or language list. |
| GitBook variables | A `book.json` variable such as `"variables": {"product": "Orchid"}` becomes the key `book.product` in `book.yaml`’s `variables` map. Existing `{{ book.product }}` references in prose then expand to `Orchid`. Review custom includes, loops, and other Nunjucks expressions separately. |
| Plugins, styles, and links | GitBook plugins and theme settings need individual review. Try built-in search on a site build, check code highlighting in a chapter, and port custom styling as needed. [Markdown extensions](markdown-extensions.md) · [Custom CSS](../themes/custom-css.md) |

## Template conversions

This GitBook chapter warns the reader to save their changes.

```markdown
{% hint style="warning" %}
Save your changes before closing the window.
{% endhint %}
```

After conversion, the warning uses Markdown alert syntax.

```markdown
> [!WARNING]
> Save your changes before closing the window.
```

The other recognized hint styles are `info` (NOTE), `success` (TIP), and `danger` (CAUTION). A hint with an unfamiliar style becomes a NOTE.

In this example, the GitBook code wrapper gives a JavaScript snippet a filename.

````markdown
{% code title="example.js" %}
```javascript
console.log("Hello")
```
{% endcode %}
````

mdPress removes the outer tags and filename, leaving the JavaScript fence and its highlighting. A wrapper around plain code produces an unlabeled fence. Add the language to that fence if you want highlighting.

Here the source has a tab for macOS instructions.

```markdown
{% tabs %}
{% tab title="macOS" %}
Open Terminal.
{% endtab %}
{% endtabs %}
```

Conversion turns the tab title into a level-four heading and keeps the instructions beneath it.

```markdown
#### macOS
Open Terminal.
```

## Check the migrated book

In a Git repository, use `git status --short` to see new files, including `book.yaml` and the backups. Open the generated YAML to check the title, variables, and chapter list. Use `git diff` to inspect the edits to tracked Markdown files. Outside Git, compare each changed chapter with its `.bak` copy.

```sh
mdpress validate
mdpress build --format html --output ../handbook.html
```

Open the HTML file and check a chapter with a converted tag, a chapter link, and an image. If you publish a website or print edition, also check that format before switching readers over. [Output formats](output-formats.md)
