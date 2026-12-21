# mdPress Desktop

The Windows, macOS and Linux app uses one Electron window, the [shared CodeMirror editor](../macos/live-preview/) and the native mdPress executable. For installers and first steps see the [desktop guide](../../docs/manual/en/guide/cross-platform-desktop.md).

## Develop

From this directory, with Node.js 24 or later, npm and the Go toolchain specified in [go.mod](../../go.mod), run

```sh
npm ci --ignore-scripts
npm start
```

`npm start` builds the host Go binary and copies the checked-in editor and Mermaid assets. To change the editor, edit the shared source and regenerate its bundle before restarting. The separate native Mac application continues to use the same bundle.

## Test and package

```sh
npm test
npm run smoke
npm run dist
```

Run on the target OS. Packaging writes installers and SHA-256 checksums to `bin/desktop/` at the repository root. The [installer workflow](../../.github/workflows/desktop.yml) sets `MDPRESS_TEST_EXECUTABLE` to smoke-test each packaged app. The smoke test uses a disposable profile and substitutes file choices for native dialogs.

## Process boundaries

The sandboxed renderer talks to the main process through the small API in `preload.cjs`. The main process owns native dialogs, file access and engine invocations. Opening one document limits browsing to that document. Opening a folder enables indexing and book export. Desktop exports disable project plugins and raw HTML. PDF printing uses a separate Chromium window with scripts and network access disabled.
