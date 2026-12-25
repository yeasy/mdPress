# Writing Content for mdPress

Write each chapter in a Markdown file. mdPress supports headings, links and images, along with GitHub Flavored Markdown (GFM) features such as tables and task lists.

## Basic Markdown Syntax

### Headings

Use hash symbols to create headings from H1 to H6:

```markdown
# Heading 1
## Heading 2
### Heading 3
#### Heading 4
##### Heading 5
###### Heading 6
```

To link to a section, use its heading ID. See [Heading IDs for Cross-References](#heading-ids-for-cross-references).

### Paragraphs and Line Breaks

Separate paragraphs with blank lines. A single line break within a paragraph does not create a new paragraph.

```markdown
This is the first paragraph.

This is the second paragraph.
```

To start a new line in the same paragraph, end the line with two spaces or a backslash. The backslash is easier to see when copying an example.

```markdown
Line one\
Line two
```

You can also wrap Chinese or Japanese sentences over several lines of the source. No space appears where the lines meet, in every output format, when a line ends or the next one starts with a pause or stop such as ，or 。, or when a line of at least 30 Chinese characters runs on into the next. A shorter line, or one that is only a bold term, keeps the space that sets it apart from the next line. End it with a backslash to give it a line of its own.

On web pages and in mdPress Desktop, Chinese lines end between words, so 数据 is never split over two lines. Paragraphs are justified: the breaks are chosen for the paragraph as a whole, and the space left in a line is spread between its characters. Where Chinese meets a Latin word or a number without a space, the page leaves a thin gap; copied text stays as you wrote it. See [Adjust Chinese line breaks and line length](../themes/custom-css.md#adjust-chinese-line-breaks-and-line-length). Two marks of punctuation side by side, such as `）：`, are closed up. On a phone the lines are left uneven instead: they hold too few characters to spread the space between. Table cells with more than a short label break between words too, so a table fits the page where it can.

### Emphasis and Strong Text

```markdown
*italic* or _italic_
**bold** or __bold__
***bold italic*** or ___bold italic___
~~strikethrough~~
```

### Lists

#### Unordered Lists

```markdown
- Item 1
- Item 2
  - Nested item 2a
  - Nested item 2b
- Item 3
```

You can use `-`, `*`, or `+` interchangeably.

#### Ordered Lists

```markdown
1. First item
2. Second item
   1. Nested item 2a
   2. Nested item 2b
3. Third item
```

### Blockquotes

```markdown
> This is a blockquote.
> It can span multiple lines.
>
> And contain multiple paragraphs.
```

Nested blockquotes are supported:

```markdown
> Level 1 blockquote
>
> > Level 2 blockquote
```

### Links

Create links using the following syntax:

```markdown
[Link text](https://example.com)
[Link with title](https://example.com "Title")
```

Reference-style links:

```markdown
[Link text][ref]

[ref]: https://example.com
```

Autolinks (automatically converted in mdPress):

```markdown
https://example.com
user@example.com
```

### Code

Inline code uses backticks:

```markdown
Use the `const` keyword to declare constants.
```

Code blocks use triple backticks with optional language specification:

````markdown
```javascript
function hello() {
  console.log("Hello, world!");
}
```
````

## GitHub Flavored Markdown (GFM)

Use GFM tables for comparisons, task lists for checklists and strikethrough for deleted text.

### Tables

Create tables using pipes and hyphens:

```markdown
| Header 1 | Header 2 | Header 3 |
|----------|----------|----------|
| Cell 1   | Cell 2   | Cell 3   |
| Cell 4   | Cell 5   | Cell 6   |
```

Alignment is specified with colons:

```markdown
| Left | Center | Right |
|:-----|:------:|------:|
| L1   |   C1   |    R1 |
| L2   |   C2   |    R2 |
```

### Task Lists

Task lists are useful for documentation about checklist features:

```markdown
- [x] Completed task
- [ ] Incomplete task
- [x] Another completed task
```

### Strikethrough

Wrap the text in two tildes on each side.

```markdown
~~This text is struck through~~
```

## Code Blocks with Syntax Highlighting

Add the language name after the opening backticks to color keywords, comments and other tokens. Common identifiers include `bash`, `go`, `javascript`, `python`, `sql` and `yaml`.

### Syntax Highlighting Example

````markdown
```python
def fibonacci(n):
    """Calculate the nth Fibonacci number."""
    if n <= 1:
        return n
    return fibonacci(n - 1) + fibonacci(n - 2)

result = fibonacci(10)
print(f"Result: {result}")
```
````

### Line Highlighting

Use `hl_lines` to mark the lines you want readers to notice. The example highlights line 3 and lines 5 through 7. Count from the first line of code, including blank lines.

````markdown
```javascript {hl_lines=[3,"5-7"]}
function process(data) {
  const trimmed = data.trim();
  const processed = transform(trimmed);  // Line 3

  validate(processed);  // Line 5
  store(processed);     // Line 6
  return processed;     // Line 7
}
```
````

### Themes

Set `style.code_theme` in `book.yaml` to choose a syntax theme, such as `github` or `dracula`. Web output also adjusts the colors for dark mode. [Dark mode](../themes/dark-mode.md)

## Images

Describe the image for a reader who cannot see it. This example looks for `images/setup.png` relative to the chapter file. If there is no such file, mdPress looks from the book's root folder, so books written for Docsify need no changes.

```markdown
![Setup screen with English selected](images/setup.png)
```

### Captions

Markdown has no caption syntax of its own. Start the paragraph after an image, diagram or table with a label such as `Figure 1` or `Table 2-3`, and mdPress centers it as a caption. The paragraph may be in italics or bold.

```markdown
![Setup screen with English selected](images/setup.png)

*Figure 1-2 The setup screen*
```

Chinese books use `图 1` and `表 2` the same way.

To refer to a numbered figure or table, just write “see Figure 1-2” in the text. In web output and the live preview, mdPress turns the mention into a link: select it to jump to the figure, or hover for about a second to preview the figure in place. A figure in another chapter works too, as long as only one caption in the book uses that number. In the paragraph right before or after the figure the mention stays plain text, since the figure is already in view.

### Lazy Loading

In web output, mdPress marks chapter images for lazy loading so the browser can defer images farther down the page.

### Image URLs

Use a local file for a book that must build offline. A remote image needs a connection to fetch.

```markdown
![Local image](./assets/diagram.svg)
![External image](https://example.com/image.png)
```

## Blockquotes for Notes and Warnings

Use blockquotes to highlight important information:

```markdown
> **Note:** This is an important note for users.

> **Warning:** Be careful with this configuration.

> **Tip:** Here's a helpful suggestion.
```

## Internal Links Between Chapters

Link to other chapters in your documentation:

```markdown
[See the configuration guide](./configuration.md)
[Jump to advanced usage](./advanced-usage.md#custom-plugins)
```

When building, mdPress automatically resolves these links based on your book structure. Relative paths work across your documentation hierarchy.

### Fragment Links

Link to specific sections using heading IDs:

```markdown
[See the installation section](#installation)
[Jump to advanced config](./configuration.md#advanced-configuration)
```

## Heading IDs for Cross-References

Within a chapter, mdPress derives each section’s anchor from the heading text.

1. Convert the heading text to lowercase
2. Keep letters and digits in any script, combining marks, `-` and `_`
3. Replace each space with a hyphen (runs of spaces are not collapsed)
4. Remove everything else

For repeated headings in a chapter, mdPress appends `-2` to the second ID, `-3` to the third, and so on. To link to the chapter itself, use its Markdown filename.

### Example Heading IDs

```markdown
## Getting Started
```
becomes `#getting-started`

```markdown
### Advanced Configuration (v2.0)
```
becomes `#advanced-configuration-v20`

```markdown
## my_func & friends
```
becomes `#my_func--friends`

You can reference these IDs from anywhere:

```markdown
[See the getting started section](#getting-started)
```

Give a section an explicit ID to keep its link stable if you later rename the heading. For example, `## Installation {#setup}` can always be linked as `[Install](#setup)`. [Markdown extensions](markdown-extensions.md)

## Best Practices

### Structure Your Content

- Use H1 for the chapter title (only one per file)
- Use H2 for major sections
- Use H3 and below for subsections
- Keep heading hierarchy logical (don't jump from H2 to H4)

### Write Clear Code Examples

- Always include the language identifier in code blocks
- Use realistic, complete examples
- Add comments to explain non-obvious code
- Show both the code and the expected output when helpful

### Use Emphasis Appropriately

- Use **bold** for UI elements and key terms
- Use *italic* for emphasis
- Use `code` for technical terms, file names, and commands
- Avoid combining multiple emphasis styles

### Create Helpful Links

- Use descriptive link text that indicates where the link goes
- Link to related sections within your documentation
- Include both adjacent chapters and cross-references to relevant content
- Use fragment links to point to specific subsections

### Make Tables Readable

- Keep tables concise with focused content
- Use alignment to improve readability
- Consider breaking large tables into multiple smaller ones
- Provide explanatory text before tables

## Troubleshooting

### Links Not Working

Check the spelling, capitalization and path from the chapter containing the link. Both `setup.md` and `./setup.md` refer to a file beside the current chapter. Run `mdpress validate` to check chapter links and heading anchors.

### Code Highlighting Not Applied

Ensure you specify the language identifier after the opening backticks. Without it, the code block displays as plain text.

### Images Not Loading

Check that image paths are correct and relative to your content file. Image paths use the same resolution rules as document links.
