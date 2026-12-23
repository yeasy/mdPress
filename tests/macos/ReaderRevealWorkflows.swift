import AppKit
import SwiftUI
import WebKit

/// A new book reader stays hidden until its page is drawn, then replaces the
/// picture of the page it rebuilt.
@main
struct ReaderRevealWorkflows {
    @MainActor
    static func main() async throws {
        let files = FileManager.default
        let site = files.temporaryDirectory.appendingPathComponent("mdpress-reveal-\(UUID())", isDirectory: true)
        try files.createDirectory(at: site, withIntermediateDirectories: false)
        defer { try? files.removeItem(at: site) }
        let paragraphs = (0..<80).map { "<p id='p\($0)'>Paragraph \($0) of a page that is rebuilt after a save.</p>" }
        try ("<!doctype html><meta charset='utf-8'><title>Reveal</title><main id='main-content'>"
             + paragraphs.joined() + "</main>").write(to: site.appendingPathComponent("index.html"),
                                                       atomically: true, encoding: .utf8)

        let actions = ReaderActions()
        actions.holdPage(NSImage(size: NSSize(width: 8, height: 8)))
        try require(actions.curtain.image != nil, "The rebuilt page's picture is held for the next reader")

        let host = NSHostingView(rootView: LocalBookReader(directory: site, actions: actions))
        let window = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: 640, height: 480),
                              styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        defer { window.contentView = nil; window.close() }

        try await wait("the reader's web view") { actions.webView != nil }
        let view = actions.webView!
        try require(view.alphaValue == 0, "A new reader is hidden while its page is blank")

        var loadedWhenShown: Bool?
        try await wait("the reader to appear") {
            if loadedWhenShown == nil, view.alphaValue > 0 { loadedWhenShown = !view.isLoading }
            return view.alphaValue == 1
        }
        try require(loadedWhenShown == true, "The reader appears only after its page has loaded")
        try await wait("the old page's picture to go") { actions.curtain.image == nil }

        let shown = try await view.evaluateJavaScript("document.getElementById('p40') !== null") as? Bool
        try require(shown == true, "The page under the reader is the book's page")
        try await verifyRenderedChapterHistory(in: site.appendingPathComponent("history", isDirectory: true))
        try await verifyNextBookTakesTheWebView(in: site.appendingPathComponent("books", isDirectory: true))
        print("Reader reveal and rendered chapter history workflows passed")
    }

    /// The next book opens in the web view of the one before, with its page
    /// already loading, and nothing of the first book reaches its reader.
    @MainActor
    private static func verifyNextBookTakesTheWebView(in root: URL) async throws {
        func book(_ name: String) throws -> URL {
            let site = root.appendingPathComponent(name, isDirectory: true)
            try FileManager.default.createDirectory(at: site, withIntermediateDirectories: true)
            for chapter in ["index", "two"] {
                try ("<!doctype html><meta charset='utf-8'><title>\(name)</title><main id='main-content'><h1>\(name) \(chapter)</h1>"
                     + String(repeating: "<p>Text of \(name).</p>", count: 80) + "</main>")
                    .write(to: site.appendingPathComponent("\(chapter).html"), atomically: true, encoding: .utf8)
            }
            return site
        }
        let (first, second) = (try book("First"), try book("Second"))
        let actions = ReaderActions()
        var positions: [String: [ReadingPosition]] = [:]
        func reader(_ site: URL, at position: ReadingPosition?) -> some View {
            LocalBookReader(directory: site, actions: actions, position: position, notes: [],
                            onPositionChange: { positions[site.lastPathComponent, default: []].append($0) })
                .id(site)
        }
        func title(_ view: WKWebView) async -> String? {
            try? await view.evaluateJavaScript("document.querySelector('h1').textContent") as? String
        }
        let host = NSHostingView(rootView: AnyView(reader(first, at: nil)))
        let window = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: 640, height: 480),
                              styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        defer { window.contentView = nil; window.close() }
        try await wait("the first book") { actions.webView?.alphaValue == 1 }
        let view = actions.webView!

        // In one step, as when the next book's pages were kept.
        let two = ReadingPosition(chapter: "two.html", anchor: nil, offset: 0, fraction: nil, chapterTitle: "Second two", sectionTitle: nil)
        await actions.openAhead(second, at: two, in: window)
        try require(actions.webView == nil, "The first book gives up its web view")
        host.rootView = AnyView(reader(second, at: two))
        try await wait("the second book in the same web view") { actions.webView === view && view.alphaValue == 1 }
        try await wait("the second book's chapter") { await title(view) == "Second two" }
        try require(view.superview != nil && view.window === window && view.frame.size == window.contentView?.bounds.size,
                    "The web view fills the next reader")

        // Through a window without a book, as when it has to be built first.
        host.rootView = AnyView(Text("Building"))
        try await wait("the second book to close") { actions.webView == nil }
        host.rootView = AnyView(reader(first, at: nil))
        try await wait("the first book again in the same web view") { actions.webView === view && view.alphaValue == 1 }
        try await wait("the first book's cover") { await title(view) == "First index" }
        try require(positions["Second"]?.allSatisfy { $0.chapter == "two.html" } != false
                    && positions["First"]?.allSatisfy { $0.chapter == "index.html" } != false,
                    "Each book hears of its own pages only: \(positions)")

        // Kept only as long as another book may be on its way.
        weak var kept = view
        host.rootView = AnyView(Text("No book"))
        try await wait("the first book to close") { actions.webView == nil }
        try require(kept?.superview != nil, "The web view waits for another book")
        try await wait("the web view nobody needed to go") { view.superview == nil }
    }

    @MainActor
    private static func wait(_ label: String, timeout: Duration = .seconds(5),
                             until condition: @MainActor () async -> Bool) async throws {
        let deadline = ContinuousClock.now + timeout
        while !(await condition()) {
            guard ContinuousClock.now < deadline else { throw Failure("Timed out waiting for \(label)") }
            try await Task.sleep(for: .milliseconds(10))
        }
    }

    private static func require(_ condition: Bool, _ message: String) throws {
        guard condition else { throw Failure(message) }
    }

    private struct Failure: Error, CustomStringConvertible {
        let description: String
        init(_ description: String) { self.description = description }
    }
}
