# mdPress for macOS

Install the stable desktop app on macOS 13 or later from [Releases](https://github.com/yeasy/mdPress/releases/latest) or with Homebrew 7 or later.

```sh
brew install --cask yeasy/tap/mdpress-desktop
```

Open **mdPress** from **Applications** in Finder, or run `mdpress-desktop` in Terminal.

Choose **mdPress → Check for Updates…**: **Update and Restart** installs the new version, through Homebrew for a Homebrew installation and straight from the GitHub release for a copy from the ZIP. [Update instructions](../../docs/manual/en/getting-started/installation.md#update-the-desktop-app) · [更新说明](../../docs/manual/zh/getting-started/installation.md#更新桌面版)

## Open, edit, and export a book

1. Choose **Create from Sample…** for an editable example, or **File → Open…** for a Markdown file or manuscript folder. From Terminal, use `mdpress-desktop /path/to/book`.
2. Click the text in an editable book or Markdown file to edit it in place. Changes save shortly after you stop typing, or immediately with ⌘S. Set your preference in **Settings → Editing → Automatically Save Markdown**. Switch between **Contents** and **Project Files** at the top of the sidebar.
3. Choose **File → Export…**, select a format and destination, and open the result. A single HTML file is easy to share. A website export includes an `index.html` start page. If Chrome and Chromium are unavailable, the Mac app uses the system WebKit engine to export PDFs.

The desktop guide covers search, highlights, bookmarks, and the knowledge graph. [English](../../docs/manual/en/guide/desktop.md) · [简体中文](../../docs/manual/zh/guide/desktop.md)

Use **File → Publishing → Share on Local Network…** to share a read-only copy of a book on a trusted local network. [English](../../docs/manual/en/guide/desktop.md#share-a-book-on-your-local-network) · [简体中文](../../docs/manual/zh/guide/desktop.md#在局域网分享书稿)

Instructions for opening a trusted preview on your own Mac are in the user manual. [简体中文](../../docs/manual/zh/getting-started/installation.md#macos-桌面预览版) · [English](../../docs/manual/en/getting-started/installation.md#macos-desktop-preview)

## Organize notes

Choose **File → Organize → Organize Notes…** and select a folder or a set of Markdown files. mdPress handles up to 60 files per batch. Check for exact duplicates on this Mac, or review the excerpts before sending them to an AI service. Review the proposed groups, draft the ones you choose, and retry a failed group on its own. Created drafts go into an **Organized Notes** folder with links back to the originals. Reopen **Organize Notes** to resume or use **History** to undo a batch whose output has not changed.

In **Settings → AI**, choose a provider, connect, and select a text model. OpenAI supports API keys and **Continue with ChatGPT** for eligible plans. Claude Console sign-in uses Anthropic’s installed `ant` CLI. Gemini can use an API key or a Google Cloud project’s desktop OAuth client. These account connections use the selected Claude Console workspace or Google Cloud project for API usage.

OpenRouter supports both an API key and **Browser Sign-In**. Choose **Continue in Browser…** to authorize mdPress, then select a model in the app. DeepSeek, Zhipu AI (BigModel), and SiliconFlow have API-key presets. For local models, start an Ollama or LM Studio server on this Mac and select its preset. **Custom** accepts an OpenAI-compatible Chat Completions endpoint on HTTPS or loopback HTTP.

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

## Distributing the app

The release workflow builds the universal app with an ad-hoc signature and cuts one app for each chip from it with `scripts/thin-macos-app.sh`. All three ZIPs are in the signed release checksums and have attested build provenance. Once their digests and provenance have been verified, the Homebrew desktop Cask points at the ZIP for each chip. The universal ZIP stays: mdPress 0.30.0 and earlier update themselves with it. [First-launch instructions](../../docs/manual/en/getting-started/installation.md#macos-desktop-app)

### With a Developer ID certificate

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
