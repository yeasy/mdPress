import AppKit
import WebKit

/// The text alone: the bars and the sidebar step aside, in the full screen of
/// macOS. A window that already fills the screen stays there afterwards.
enum ReaderFocusReading {
    case off, inFullScreen, alreadyInFullScreen

    /// Whether the reader was told how to reach the toolbar, which happens once.
    static let hintPreference = "readerFocusHintShown"

    /// What Escape closes in a page before it ends focus reading. It is noted
    /// before the page closes it, and gone when the key gets to the window.
    @MainActor
    static let escapeScript = WKUserScript(source: #"""
        (() => {
            let taken = false;
            window.addEventListener("keydown", event => {
                if (event.key !== "Escape") return;
                taken = !!document.querySelector("dialog[open], .shortcut-list:not([hidden]), .mdpress-inline-edit, #mdpress-inline-notice")
                    || !(window.getSelection()?.isCollapsed ?? true) || !!window.CSS?.highlights?.has("mdpress-search");
            }, true);
            globalThis.mdpressEscapeTaken = () => taken;
        })()
        """#, injectionTime: .atDocumentStart, forMainFrameOnly: true, in: ReaderPositionBridge.world)

    /// Whether the page with the keyboard closed something of its own.
    @MainActor
    static func pageTookEscape(in window: NSWindow?) async -> Bool {
        guard let page = window?.firstResponder as? WKWebView else { return false }
        let answer = try? await page.callAsyncJavaScript("return !!globalThis.mdpressEscapeTaken?.()", arguments: [:],
                                                         in: nil, contentWorld: ReaderPositionBridge.world)
        return answer as? Bool == true
    }
}
