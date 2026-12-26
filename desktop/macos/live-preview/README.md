# Live Preview assets

The macOS application loads `index.html`, `editor.css` and the bundled editor from its resources. CodeMirror, Lezer and KaTeX run locally. The editor saves Markdown source and derives its visible formatting from syntax ranges.

The same bundle opens a passage in a book's page, in the browser editor and in the Mac app. `page.js` reads what the page shows beside the Markdown, and `passage.css` styles the passage. `divided.js` finds clicks and lines in a passage that goes on over a page. `table.js` edits a table one cell at a time, and `cells.js` reads and writes its Markdown.

`alerts.js` reads GitHub-style alerts. Their icons and titles are in `alerts.json`, which a Go test compares with the engine's, and `npm run build` copies their colors into `alerts.css`.

Regenerate the bundle and its third-party notices after changing the editor or updating a dependency.

```bash
npm ci
npm run build
```

The standard macOS build installs the checked-in bundle and notices. It does not use Node.js or download packages.

Run the interaction smoke test with `npx playwright install webkit` followed by `npm test`. If Google Chrome is installed, run `MDPRESS_TEST_IME=1 npm test` to check a Chinese input-method composition.
