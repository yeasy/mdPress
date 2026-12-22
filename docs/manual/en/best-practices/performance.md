# Build performance

A build that reuses every parsed chapter can still spend time laying out a PDF or assembling a website. To find what matters for your book, measure the format you actually publish on the machine that builds it.

## Compare a first build with a rebuild

From your book’s directory, choose a new, empty cache directory and run the same command twice.

```sh
mdpress build --format html --cache-dir .mdpress-timing
mdpress build --format html --cache-dir .mdpress-timing
mdpress cache info --cache-dir .mdpress-timing
```

Read the elapsed time from each build’s final message. The first run fills the cache. The second can reuse parsed chapters. Now edit one paragraph, save, and run the build again to see how long a typical edit takes. For a print book, repeat the comparison with `--format pdf` and a fresh cache directory. Keep the machine, manuscript, and mdPress version the same.

mdPress parses chapters in parallel with up to eight workers by default. It can reuse a chapter’s parsed content when the source and parser settings still match. Typeset formulas are kept too, for every format but Typst, and stay usable after you edit the text around them or update mdPress. It still assembles the requested output, including any whole-book layout work. Chapter count alone tells you little about build time.

## Find and manage the cache

`mdpress cache info` prints the location, number of entries, and space used. By default, mdPress uses the `mdpress` folder in your operating system’s per-user cache directory. If the system cannot provide that directory, mdPress tries the temporary directory. A runtime cache must be private to the user.

| Task | Command or setting |
| --- | --- |
| Check the default cache | `mdpress cache info` |
| Compare a build with caching disabled | `mdpress build --format html --no-cache` |
| Clear the entries from the timing exercise | `mdpress cache clear --cache-dir .mdpress-timing` |
| Reuse a cache between CI builds | Set `MDPRESS_CACHE_DIR` to a dedicated directory and configure the CI job to restore and save that same directory. |

If you suspect a stale result, try one build with `--no-cache`. It leaves the existing entries available for the next run.

## Choose what to build

- **While editing**, run `mdpress serve --open`. Save a chapter and the preview updates. Press Ctrl+C in the terminal when you finish.
- **For a print proof**, run `mdpress build --format pdf` with Chrome or Chromium installed. To use the Typst renderer, install the Typst CLI and request `--format typst`. Compare the final pagination, diagrams, and build time on your manuscript before choosing a renderer.
- **For publication**, list the formats your readers need in one command, for example `mdpress build --format site,epub`. A single run can share chapter processing across the requested formats.

On the website, images carry their own width and height, so the text does not jump while they load. An image whose size you set yourself keeps it, and custom CSS with a rule for `img` turns this off for the whole site.

If the book contains many screenshots, resize one image-heavy chapter’s assets to a resolution that still shows the labels clearly. Compare the resulting file size and check the images in the final format before applying the change to the rest of the book. [Output formats](../guide/output-formats.md) · [Continuous integration](ci-cd.md)
