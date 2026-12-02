# Live Preview assets

The macOS application loads `index.html`, `editor.css` and the bundled editor from its resources. CodeMirror, Lezer and KaTeX run locally. The editor saves Markdown source and derives its visible formatting from syntax ranges.

Regenerate the bundle and its third-party notices after changing the editor or updating a dependency.

```bash
npm ci
npm run build
```

The standard macOS build installs the checked-in bundle and notices. It does not use Node.js or download packages.

Run the interaction smoke test with `npx playwright install webkit` followed by `npm test`. If Google Chrome is installed, run `MDPRESS_TEST_IME=1 npm test` to check a Chinese input-method composition.
