# mdPress for macOS

The desktop preview runs on macOS 13 or later. Open the app, try the included sample or choose a folder containing Markdown, and select where to save the exported book. HTML and EPUB use the bundled publishing engine. PDF also uses a compatible browser installed on the Mac.

## Build a local preview

From a macOS checkout with Go and the Xcode command-line tools installed, run:

```sh
./scripts/build-macos-app.sh
open _output/desktop/mdPress.app
```

The app bundles the same engine as the command-line release. A regular user can run it from a folder they own. The native open and save dialogs let that user choose a source and destination. Desktop exports run with book plugins disabled.

## Public distribution

The default local build uses ad-hoc signing for development. Keep it out of public release assets. For distribution, build with an installed Developer ID Application identity via `MDPRESS_SIGN_IDENTITY`, then [notarize and staple the signed app](https://developer.apple.com/documentation/security/notarizing-macos-software-before-distribution). Test the downloaded archive from Finder in a fresh standard macOS account before adding it to the release. Check that a sample exports, that a selected book in Documents can be read, and that the app can save a copy to an explicitly selected location.
