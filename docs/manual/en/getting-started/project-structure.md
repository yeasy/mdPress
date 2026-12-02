# Project Structure

A book can start as one Markdown file. When you have several chapters, keep them in a folder with the images and other files they use. Point mdPress at that folder, especially if the book is part of a larger repository.

## Start with a folder

```text
handbook/
├── README.md
├── chapters/
│   ├── setup.md
│   └── first-day.md
└── images/
    └── workstation.png
```

From the folder containing `handbook/`, run `mdpress serve handbook` and open the address printed in the terminal. Without a configuration or outline, mdPress looks for Markdown files and uses the top-level `README.md` as the first chapter when present.

To publish a single chapter on its own, run `mdpress build handbook/chapters/setup.md --format html`. The command prints the path to the finished file.

## Set the reading order

Add a `SUMMARY.md` alongside the top-level README to choose the titles and order readers see. For the folder above, use:

```markdown
# Contents

- [Welcome](README.md)
- [Set up your workstation](chapters/setup.md)
- [Your first day](chapters/first-day.md)
```

Indent an item to make it a child of the previous one. These paths are relative to the folder containing the outline. If your project already lists its chapters in `book.yaml`, edit its `chapters` list there. See [Configuration](configuration.md) to set the book title, author, and theme.

## Link to a chapter or image

Write links relative to the Markdown file you are editing. In `chapters/setup.md`, the next chapter is in the same folder and the images are one level up:

```markdown
![Workstation ready to use](../images/workstation.png)

Continue to [Your first day](first-day.md).
```

To point at a section, add its heading anchor to the chapter path. Run `mdpress validate --strict` in the book folder to catch missing chapter files, images, and broken chapter links before publishing.

## Files you can add later

| File or directory | When to add it |
| --- | --- |
| `book.yaml` | Set the book's metadata and appearance or define its chapters. See [Configuration](configuration.md). |
| `GLOSSARY.md` | Define terms using a level-two heading for each term and a paragraph for its definition. See [Markdown extensions](../guide/markdown-extensions.md). |
| `LANGS.md` | Publish several language editions. Keep each edition in its own folder, such as `en/` and `zh/`. See [multi-language books](../guide/multi-language.md). |
| `static/` | Include extra files in a website, such as `static/CNAME` for a custom domain or `static/downloads/form.pdf` for readers to download. Their paths in the published site are `CNAME` and `downloads/form.pdf`. |

Keep the Markdown sources and assets in the project. The default website output, `_book/`, is replaced on the next site build.
