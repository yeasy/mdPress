# mdPress for macOS

Install the stable desktop app on macOS 13 or later with the Xcode Command Line Tools and Homebrew.

```sh
brew install --formula yeasy/tap/mdpress
mdpress-desktop
```

Choose **mdPress → Check for Updates…** to see whether a new version is available for your Homebrew installation. [Update instructions](../../docs/manual/en/getting-started/installation.md#update-the-desktop-app) · [更新说明](../../docs/manual/zh/getting-started/installation.md#更新桌面版)

To open a book directly, run `mdpress-desktop /path/to/book`. In Finder, use **Open With → mdPress** on a Markdown file, or drag a manuscript folder onto the app. Click chapter text in **Reading** to edit it in Live Preview, or open a Markdown file from **Project Files**. In Live Preview, click text to place the caret and ⌘click a link to follow it. **Source** and **Live Preview** (⌘E) switch how the draft is shown. **Save** (⌘S) writes the changes to the file. After saving edits in another app, choose **File → Reload Manuscript** (⌘R). **New Blank Manuscript** creates a project with one chapter. **Create from Sample** opens an editable copy of the example. **Quick Open** (⌘P) can search file names, chapters, or project text. The text index includes Markdown, plain text, CSV, and TSV. Selecting a CSV or TSV match highlights it in the table’s source text. **Open in Default App** opens the spreadsheet app, including for tables too large for the preview. The app reopens the last file and reading position. The **Reading** and **Project Files** toolbar controls switch between the book outline and file tree. The toolbar exports a single-page HTML file, a multi-page website folder, EPUB, or PDF. Select multiple formats in **Export a Copy** to see the absolute path of each file and the website entry page. Choose **Change Location** to review a different destination before exporting. The completed files are saved together in a new folder. The knowledge map builds locally and lets you explore source links and related concepts. PDF export also uses a compatible browser installed on the Mac.

Instructions for opening a trusted preview on your own Mac are in the user manual. [简体中文](../../docs/manual/zh/getting-started/installation.md#macos-桌面预览版) · [English](../../docs/manual/en/getting-started/installation.md#macos-desktop-preview)

## Organize notes

Choose **File → Organize Notes…** and select up to 60 Markdown files. Check for exact duplicates on this Mac, or preview the excerpts that will be sent to an AI service for topic grouping and merging. Compare each draft with its source notes and choose the groups to create. mdPress writes the selected drafts into a new **Organized Notes** folder with links back to the originals. Use **Undo** in the result or reopen **Last Result** during the same app session.

In **Settings → AI**, choose a provider, connect, and select a text model. OpenAI supports API keys and **Continue with ChatGPT** for eligible plans. Claude Console sign-in uses Anthropic’s installed `ant` CLI. Gemini can use an API key or a Google Cloud project’s desktop OAuth client. These account connections use the selected Claude Console workspace or Google Cloud project for API usage.

OpenRouter, DeepSeek, Zhipu AI (BigModel), and SiliconFlow have API-key presets. For local models, start an Ollama or LM Studio server on this Mac and select its preset. **Custom** accepts an OpenAI-compatible Chat Completions endpoint on HTTPS or loopback HTTP.

## Download a commit preview

Sign in to GitHub and open [macOS Desktop Preview](https://github.com/yeasy/mdPress/actions/workflows/macos-preview.yml). Choose a successful run for the commit you want and download its preview from **Artifacts**. Open the outer archive to get `mdPress-macOS-preview-<commit>.zip` and its SHA-256 file, then open the preview ZIP. No Go or Xcode installation is needed to try the app.

Each push to `main` builds the latest commit in that push. A maintainer can use **Run workflow** with the full SHA to build a specific commit that has the desktop packaging scripts. Artifacts expire after 30 days. These previews use an ad-hoc signature for testing. For stable command-line builds and Homebrew updates, see [Releases](https://github.com/yeasy/mdPress/releases).

## Build a local preview

From a macOS checkout with Go and the Xcode command-line tools installed, run:

```sh
./scripts/build-macos-app.sh
open _output/desktop/mdPress.app
```

The app bundles the same engine as the command-line release. A regular user can run it from a folder they own. The native open and save dialogs let that user choose a source and destination. Desktop exports run with book plugins disabled.

## Package a preview

Use an existing app to create a ZIP and its SHA-256 file for invited testers. Choose a new output path for each build.

```sh
./scripts/package-macos-preview.sh _output/desktop/mdPress.app _output/desktop/mdPress-macOS-preview.zip
```

The extracted `mdPress Preview` folder contains the app and its offline first-open guide, `打开 mdPress.html`.

## Distributing a prebuilt app

The default local build is ad-hoc signed for development. Publish a ZIP containing a Developer ID-signed, Apple-notarized app. Users can extract it and open it from a folder they own.

### Sign and submit

On the release Mac, install the **Developer ID Application** certificate and its private key. Store notarization credentials in a local Keychain profile named `mdpress-notary`. See [Apple’s notarization workflow](https://developer.apple.com/documentation/security/customizing-the-notarization-workflow) for credential setup.

```sh
release_dir="$PWD/_output/desktop-release"
app="$release_dir/mdPress.app"
submission="$release_dir/mdPress-notary.zip"

MDPRESS_SIGN_IDENTITY='Developer ID Application: Your Name (TEAMID)' \
  ./scripts/build-macos-app.sh "$app"
codesign --verify --deep --strict "$app"
ditto -c -k --keepParent "$app" "$submission"
xcrun notarytool submit "$submission" --keychain-profile mdpress-notary --wait
```

Continue once Apple reports **Accepted**. If the submission is rejected, use `xcrun notarytool log` with the submission ID and the same Keychain profile to diagnose it.

### Verify and package

```sh
xcrun stapler staple "$app"
xcrun stapler validate "$app"
codesign --verify --deep --strict "$app"
ditto -c -k --keepParent "$app" "$release_dir/mdPress-macOS.zip"
```

On macOS 14 or later, also run `syspolicy_check distribution "$app"`. Use the final `mdPress-macOS.zip` as the release asset. It contains the app with the ticket attached.

Before publishing, download the final ZIP through a browser into a fresh standard macOS account and open it in Finder. A normal first-open confirmation can still appear. Verify that Gatekeeper accepts the app, the sample exports, a manuscript selected from Documents can be read, and the app saves an export to the selected location. [Apple’s distribution requirements](https://developer.apple.com/documentation/security/notarizing-macos-software-before-distribution)
