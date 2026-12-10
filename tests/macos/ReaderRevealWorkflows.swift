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
        print("Reader reveal and rendered chapter history workflows passed")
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
