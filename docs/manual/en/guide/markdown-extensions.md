# Markdown Extensions

Write formulas, diagrams, footnotes and cross-references directly in a chapter. The examples below show the Markdown to put in your source files.

## KaTeX Mathematical Expressions

Use LaTeX notation for formulas. mdPress typesets them during the build. HTML, site and EPUB readers can see the finished formulas without downloading a math library or running JavaScript. Chromium PDF also uses KaTeX. The Typst PDF backend handles a subset of LaTeX itself. [Output formats](output-formats.md)

### Inline Math

Use single dollar signs to write inline mathematical expressions:

```markdown
A quadratic equation has the form $ax^2 + bx + c = 0$, with $a \ne 0$.

Einstein's famous equation is $E = mc^2$.

The sum of the integers from $1$ to $n$ is $\frac{n(n+1)}{2}$.
```

### Display Math

Use double dollar signs for display equations that render on their own line:

```markdown
The Pythagorean theorem:

$$a^2 + b^2 = c^2$$

The area of a circle of radius $r$ is

$$A = \pi r^2$$
```

A fenced code block with the language `math`, as GitHub and GitLab write it,
is display math too, in every output format:

````markdown
```math
\sum_{i=1}^{n} i = \frac{n(n+1)}{2}
```
````

### Complex Equations

Here are examples of an integral, a derivative and a matrix product.

```markdown
$$\int_0^\infty e^{-x^2} dx = \frac{\sqrt{\pi}}{2}$$

$$f'(x) = \lim_{h \to 0} \frac{f(x+h) - f(x)}{h}$$

$$\begin{pmatrix} a & b \\ c & d \end{pmatrix} \begin{pmatrix} x \\ y \end{pmatrix} = \begin{pmatrix} ax + by \\ cx + dy \end{pmatrix}$$
```

### Best Practices for Math

- Use display mode (`$$`) for important equations
- Use inline mode (`$`) for brief expressions within text
- Add explanatory text before complex equations
- Test rendering in the live preview to ensure correct output

## Mermaid Diagrams

Create flowcharts, sequence diagrams, state diagrams, and more using Mermaid syntax.

### Flowcharts

Visualize processes and decision trees:

````markdown
```mermaid
flowchart TD
    A[Start] --> B{Decision}
    B -->|Yes| C[Process A]
    B -->|No| D[Process B]
    C --> E[End]
    D --> E
```
````

### Sequence Diagrams

Show interactions between systems or actors:

````markdown
```mermaid
sequenceDiagram
    actor User
    User->>Browser: Click button
    Browser->>Server: Send request
    Server->>Database: Query data
    Database-->>Server: Return results
    Server-->>Browser: Send response
    Browser-->>User: Display result
```
````

### State Diagrams

Document state machines and workflows:

````markdown
```mermaid
stateDiagram-v2
    [*] --> Idle
    Idle --> Loading: User clicks
    Loading --> Ready: Data loaded
    Ready --> Processing: Start button
    Processing --> Done: Complete
    Done --> [*]
```
````

### Class Diagrams

Model object-oriented systems:

````markdown
```mermaid
classDiagram
    class Animal {
        -String name
        +String getName()
        +void setName(String)
    }
    class Dog {
        +void bark()
    }
    Animal <|-- Dog
```
````

### Gantt Charts

Plan projects with timeline visualization:

````markdown
```mermaid
gantt
    title Project Timeline
    section Design
    Wireframes :d1, 2026-03-01, 10d
    Mockups :d2, after d1, 10d
    section Development
    Frontend :d3, 2026-03-15, 20d
    Backend :d4, 2026-03-20, 25d
    section Testing
    QA :d5, after d3, 10d
```
````

### Pie Charts

Display data distribution:

````markdown
```mermaid
pie title Browser Market Share
    "Chrome" : 65
    "Firefox" : 15
    "Safari" : 15
    "Others" : 5
```
````

### How Diagrams Are Drawn

mdPress uses Chrome or Chromium and its bundled copy of Mermaid to draw supported diagrams as SVG during the build. These diagrams can be read offline in a site, single-file HTML, EPUB or PDF. The browser renders each diagram with network access blocked. mdPress caches the resulting SVG and reuses it when the diagram source is unchanged. The Mac app draws diagrams with the WebKit built into macOS instead, also with network access blocked, so its books embed diagrams without Chrome.

Diagram types drawn at build time: flowchart (`graph`), sequence, class,
state, entity-relationship, Gantt, pie, git graph, mind map, timeline,
quadrant, XY chart, Sankey, block, kanban, architecture, packet, requirement,
C4 and radar. In dark mode a diagram sits on a white card, the colors it was
drawn with.

When mdPress cannot embed a diagram, HTML and site output can load Mermaid from the jsDelivr CDN to draw it in the reader’s browser. The EPUB shows the diagram source in these cases.

- **No Chrome.** When Chrome or Chromium is not installed or cannot start, no
  diagram is drawn at build time and the build says so once. Install Chrome
  (or set `MDPRESS_CHROME_PATH`) to embed them.
- **A diagram Mermaid rejects.** The build prints a warning naming the
  chapter, the diagram and Mermaid's message, for example
  `diagram 3 (flowchart): Parse error on line 2: … Expecting 'AMP', … got 'PS'`.
  `mdpress validate` reports the same errors.
- **User journey diagrams.** Mermaid draws their labels as HTML, which cannot
  be inlined safely, so they stay in the browser.

## PlantUML Diagrams

Label a fenced code block `plantuml` to draw a diagram. With a renderer available, mdPress embeds the resulting SVG in the site, single-file HTML, EPUB and both PDF outputs.

````markdown
```plantuml
Alice -> Bob: Request
Bob --> Alice: Response
```
````

The `@startuml` / `@enduml` markers are optional; mdPress adds them when they are
missing. The bundled standard library (`!include <C4/C4_Container>`) and
built-in themes (`!theme plain`) are available.

### Rendering Locally (Default)

Diagrams are drawn by a PlantUML installation on the machine running the build,
so their source never leaves it. mdPress looks for, in order:

1. `plantuml.jar` in `book.yaml`, run with `java -jar`
2. the `PLANTUML_JAR` environment variable, run with `java -jar`
3. the `plantuml` command on `PATH`

Install PlantUML with your package manager (`brew install plantuml`,
`apt install plantuml`) or download `plantuml.jar` from plantuml.com (it needs Java,
and Graphviz for most diagram types other than sequence diagrams):

```yaml
plantuml:
  jar: tools/plantuml.jar   # relative to book.yaml
```

Rendered diagrams are cached (see `mdpress cache info`), so only new or changed
diagrams cost a PlantUML run on the next build or `mdpress serve` reload.

### Rendering on a Server (Opt-In)

A PlantUML server is used only when you name one. **The server receives the source
of every diagram in the book**, so do not point it at a public service such as
plantuml.com for a book that is not public. The private way to use a server is to
run one yourself, for example with Docker:

```yaml
plantuml:
  server: http://localhost:8080   # docker run -p 8080:8080 plantuml/plantuml-server
```

A server on `localhost` is allowed; other private and link-local addresses are
refused, and redirects to them are not followed. When `plantuml.server` is set,
it is used instead of a local installation.

### When Nothing Can Render

Without a local PlantUML or a configured server, each block is published as a
plain code block and `mdpress build` prints one warning for the whole book, with
the number of diagrams and how to install PlantUML. `mdpress validate` and
`mdpress doctor` report the same. A diagram PlantUML rejects (a syntax error) is
also kept as code, with its own warning naming the chapter and PlantUML's message.

### Security

Diagram sources are treated as untrusted. Preprocessor directives that can read
files, fetch URLs or read environment variables are replaced with a comment before
rendering: `!include` of a path or URL, `!includeurl`, `!import`, `!theme … from`,
`!define`, `!function`, `!procedure`, `!pragma`, `%getenv`, `%load_json` and
similar. Conditionals and loops (`!if`, `!foreach`, …) are kept. PlantUML runs with
its `SANDBOX` security profile, and the SVG it returns is sanitized like any other
inlined SVG before it reaches the book.

## Callouts (GFM Alerts)

Begin a blockquote with one of the five GitHub alert markers. In the site, single-file HTML, EPUB and both kinds of PDF, each type has its own styling.

```markdown
> [!NOTE]
> Useful context the reader should not miss.

> [!TIP]
> A better way to do the same thing.

> [!IMPORTANT]
> Required for things to work at all.

> [!WARNING]
> This can go wrong in a way that costs time.

> [!CAUTION]
> This can go wrong in a way that costs data.
```

Each type gets its own icon, title, and accent color (a PDF made with Typst has
no icons). The title is in the book's language. The marker may be written in
either case. It may share the first paragraph (`> [!NOTE]` followed directly by `> text`) or stand on its own
line with the body in the following quote paragraphs. A blockquote without a
marker stays an ordinary blockquote.

Go on writing after the marker to give the callout a title of your own:

```markdown
> [!TIP] My view
> Fine-tuning fits a model to one task with data from its field.
```

With nothing below it, that line is the text and the title is the usual one.
Obsidian reads custom titles the same way; GitHub does not, and shows such a
callout as an ordinary blockquote.

`mdpress migrate` converts GitBook `{% hint %}` blocks to these callouts
automatically (`info` → NOTE, `success` → TIP, `warning` → WARNING,
`danger` → CAUTION).

## Footnotes

Add footnotes to provide additional context without interrupting the main text:

```markdown
Here is some text with a footnote[^1].

Another sentence with a different footnote[^2].

[^1]: This is the first footnote content.
[^2]: This is the second footnote. It can span
    multiple lines if you indent continuation lines.
```

### Footnote Features

In the site and single-file HTML, footnotes are numbered within each chapter and collected at its end. A reader can follow a reference to the note and back to the text. Put the reference and its definition in the same Markdown file.

### Complex Footnote Content

Footnotes can contain Markdown formatting:

```markdown
The algorithm[^algo] is well-documented.

[^algo]: The **quicksort** algorithm:

    1. Select a pivot
    2. Partition array
    3. Recursively sort partitions
```

## Custom Heading IDs

Give a section an explicit ID if its title may change. The link below will continue to work when you rename the heading and keep `{#setup}` in place.

```markdown
## Installing the tools {#setup}

Install the command-line tool for your operating system.

[Back to installation](#setup)
```


## Glossary Terms Auto-Linking

mdPress can automatically convert glossary terms to links. The glossary is not a `book.yaml` setting — it is a `GLOSSARY.md` file next to `book.yaml`, which mdPress picks up automatically when it exists:

```markdown
# Glossary

## API

Application Programming Interface - a set of protocols and tools for building software applications.

## REST

Representational State Transfer - an architectural style for designing networked applications.

## JSON

JavaScript Object Notation - a lightweight data interchange format.
```

Every level-2 heading is a term, and the text under it is its definition. When the book is built, mdPress:

- appends a generated **Glossary** chapter listing every term, and
- turns each occurrence of a term in your chapters into a link to its entry there, with the definition as a tooltip for pointer users.

Matching follows these rules:

- **Case.** A term with a capital after its first letter, or written entirely in capitals (`API`, `IT`, `C`, `JavaScript`), is treated as an acronym or proper name and matches only exactly as written, so the term `IT` never links the word "it". Any other term (`markdown`, `Markdown`, `container`) matches its lower-case form and the same form with a capital first letter, as at the start of a sentence — but not other casings such as `MARKDOWN`.
- **Whole words.** The characters on either side of a match must not be letters, digits or underscores (`API` does not match inside `APIs` or `API_KEY`). Boundaries are Unicode-aware, and terms may contain punctuation: `C++`, `C#` and `.NET` are linked, but `.NET` is not found inside `ASP.NET`. CJK characters count as boundaries because CJK text has no spaces, so `API` in `调用API时` and `机器学习` in `机器学习系统` are both linked.
- **Longest first.** Longer terms win over shorter ones they contain, so `REST API` is linked as one term rather than as `REST` plus `API`.
- **Skipped regions.** Terms inside code, headings, formulas, scripts and links you wrote yourself are left alone.

Each entry's anchor is `glossary-` plus the term's slug. Terms whose names reduce to the same slug (`C`, `C#` and `C++` all reduce to `c`) get `-2`, `-3`, … suffixes in alphabetical order of their names.

### Writing the Glossary Chapter Yourself

If you want a glossary page with prose, examples or an order of your own instead of the generated list, write it as an ordinary chapter and give each term a custom heading ID so links to it stay stable even when you reword the heading:

```markdown
# Glossary

## API {#api}

Application Programming Interface - a set of protocols and tools for building software applications.

## REST {#rest}

Representational State Transfer - an architectural style for designing networked applications.
```

## Cross-References

Link between documents using relative paths and fragment identifiers:

```markdown
[See the installation guide](./installation.md)
[Review the API reference](./api-reference.md#authentication)
[Jump to advanced options](#advanced-options)
```

### Cross-Reference Best Practices

- A relative path is resolved from the chapter containing the link. Both `setup.md` and `./setup.md` link to a file beside the current chapter.
- Use `file.md#heading-id` to link to a section in another chapter. Run `mdpress validate` to catch a missing target before publishing.

### Numbered section references

To show a section number in a reference, give the heading an ID and use `{{ref:ID}}` in the text. The following example produces a clickable section number in the web edition. The number follows the section’s place in the book.

```markdown
## Installing the tools {#install-tools}

Download the tools for your operating system.

See {{ref:install-tools}} for the installation steps.
```

### Numbered figures and tables

Give an image or a table an ID to number it and refer to it with `{{ref:ID}}`.
Write the ID right after an image that stands alone in its paragraph, or on
the line directly below a table:

```markdown
![Build pipeline](images/pipeline.png){#fig-pipeline}

| Format | Engine   |
|--------|----------|
| PDF    | Chromium |
| ePub   | none     |
{#tab-engines}

As {{ref:fig-pipeline}} shows, {{ref:tab-engines}} lists the engines.
```

The image becomes a figure captioned "Figure 1: Build pipeline", with its alt
text as the caption, and the table gets the caption "Table 1" above it. Figures
and tables are numbered through the whole book, in the language of the book
("图1", "表1" in a Chinese book), and each reference prints the same label.
Numbering and captions are the same in the site, HTML, PDF, ePub and Typst
PDF.

## Advanced Features

### Combined Features

You can combine multiple extensions in sophisticated documentation:

````markdown
## Algorithm Analysis {#algorithm-analysis}

The time complexity is $O(n \log n)$. See the flowchart[^1] below:

```mermaid
flowchart LR
    A[Input] --> B[Sort]
    B --> C[Output]
```

[^1]: This diagram uses the merge sort approach.
````

### Escaping Special Characters

To print a dollar sign or a backtick literally, put a backslash before it.

```markdown
The print edition costs \$50.

The character \` starts an inline code span.
```

## Troubleshooting

### Math Not Rendering

Ensure dollar signs are not escaped and the KaTeX expression is valid. Test simple expressions first:

```markdown
Test: $x + y = z$
```

### Diagrams Not Displaying

- Verify the code block language identifier is `mermaid` or `plantuml`
- For PlantUML, run `mdpress doctor` to see which renderer (if any) will draw it
- Check the syntax against official documentation
- Test with simpler diagrams first
- Check browser console for error messages

### Footnote Issues

- Ensure footnote labels match between reference and definition
- Put the definition in the same chapter as the reference
- Keep label names concise and meaningful

### Custom IDs Conflicting

- IDs must be unique within a document
- Avoid spaces and special characters in custom IDs
- Use lowercase letters, numbers, and hyphens only
