import AppKit
import SwiftUI
import WebKit

private struct EPUBWorkflowFailure: Error {
    let detail: String
}

@main
struct EPUBReaderWorkflows {
    @MainActor
    static func main() async throws {
        guard CommandLine.arguments.count == 2 else {
            throw EPUBWorkflowFailure(detail: "Supply the path to the bundled mdPress engine.")
        }
        let executable = URL(fileURLWithPath: CommandLine.arguments[1])
        let scratch = try DesktopExport.scratchFolder()
        let files = FileManager.default
        defer { try? files.removeItem(at: scratch) }
        let engine = DesktopExport(executable: executable)
        let project = try await engine.makeSample(in: scratch)
        let filler = String(repeating: "This printed paragraph wraps to different lengths in a narrow chapter. \n\n", count: 80)
        try ("# Preface\n\n" + filler + "A unique example.\n\n" + filler)
            .write(to: project.appendingPathComponent("preface.md"), atomically: true, encoding: .utf8)
        try ("# Chapter One\n\n" + filler + "Another passage.\n\n" + filler)
            .write(to: project.appendingPathComponent("chapter01/README.md"), atomically: true, encoding: .utf8)
        let source = scratch.appendingPathComponent("Sample.epub")
        let export = Process()
        export.executableURL = executable
        export.arguments = ["build", project.path, "--format", "epub", "--output", source.path, "--quiet", "--no-plugins"]
        try export.run()
        export.waitUntilExit()
        try check(export.terminationStatus == 0, "sample EPUB export failed")

        let book = try await EPUBBook.open(source, executable: executable)
        try check(!book.title.isEmpty, "sample package title is missing")
        try check(book.chapters.count > 1 && book.contents.count > 1, "sample spine or table of contents is missing")
        let actions = EPUBReaderActions()
        actions.prepareContents(for: book)
        try check(actions.contentsVisible, "navigable EPUB contents should open by default")
        actions.toggleContents()
        try check(!actions.contentsVisible, "the reader should still be able to hide EPUB contents")
        let chapter = book.chapters[1].path
        guard let chapterURL = book.url(for: chapter),
              let document = book.resource(for: chapterURL) else {
            throw EPUBWorkflowFailure(detail: "sample chapter was not available in the isolated resource scheme")
        }
        try check(document.mime == "application/xhtml+xml", "chapter MIME type missing")
        let chapterContent = try String(contentsOf: document.file, encoding: .utf8)
        try check(chapterContent.contains("<html"), "sample chapter did not unpack")
        try await verifySearch(in: book, chapter: chapter)
        try check(book.resource(for: URL(fileURLWithPath: document.file.path)) == nil, "file URLs must not resolve")
        let otherHost = URL(string: "mdpress-epub://other/\(chapterURL.path)")!
        try check(book.resource(for: otherHost) == nil, "untrusted scheme host must not resolve")
        let encodedSeparator = URL(string: "mdpress-epub://book/" + chapter.replacingOccurrences(of: "/", with: "%2f"))!
        try check(book.resource(for: encodedSeparator) == nil, "encoded separators must not resolve")

        let relocated = scratch.appendingPathComponent("Renamed.epub")
        try files.moveItem(at: source, to: relocated)
        let reopened = try await EPUBBook.open(relocated, executable: executable)
        try check(reopened.identity == book.identity, "relocating the EPUB changed its content identity")

        let suiteName = "mdpress.epub.fixture.\(UUID())"
        let defaults = UserDefaults(suiteName: suiteName)!
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let position = EPUBPosition(path: chapter, fraction: 0.375)
        actions.prepareContents(for: book, position: position)
        let otherTab = EPUBReaderActions()
        otherTab.prepareContents(for: book, position: EPUBPosition(path: book.chapters[0].path, fraction: 0.8))
        actions.prepareContents(for: book)
        try check(actions.position == position && otherTab.position?.fraction == 0.8, "duplicate EPUB tabs shared their reload position")
        position.store(for: book.identity, defaults: defaults)
        try check(EPUBPosition.load(for: reopened.identity, defaults: defaults) == position,
                  "reopened title did not restore its position")
        try check(EPUBPosition.load(for: "different-book", defaults: defaults) == nil, "books share a progress entry")
        EPUBPosition(path: chapter, fraction: -1).store(for: book.identity, defaults: defaults)
        try check(EPUBPosition.load(for: reopened.identity, defaults: defaults) == position, "invalid progress was stored")

        let invalid = scratch.appendingPathComponent("Invalid.epub")
        try Data("not an EPUB".utf8).write(to: invalid)
        do {
            _ = try await EPUBBook.open(invalid, executable: executable)
            throw EPUBWorkflowFailure(detail: "invalid EPUB opened successfully")
        } catch EPUBBook.OpenError.invalid {
            // Malformed publications must return a format-specific error.
        }
    }

    @MainActor
    private static func verifySearch(in book: EPUBBook, chapter: String) async throws {
        NSApplication.shared.setActivationPolicy(.prohibited)
        let actions = EPUBReaderActions()
        actions.prepareContents(for: book, position: EPUBPosition(path: chapter, fraction: 0))
        actions.toggleContents()
        let suite = "mdpress.epub.style.\(UUID())"
        let defaults = UserDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        defaults.set("dark", forKey: ReaderAppearance.preference)
        defaults.set("Georgia", forKey: "readerFontFamily")
        defaults.set(20, forKey: "readerFontSize")
        defaults.set(2.2, forKey: "readerLineHeight")
        defaults.set(40, forKey: "readerLineLength")
        let host = NSHostingView(rootView: EPUBReader(book: book, actions: actions).defaultAppStorage(defaults))
        let window = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: 1050, height: 560),
                              styleMask: .borderless, backing: .buffered, defer: false)
        window.contentView = host
        window.orderBack(nil)
        defer {
            window.orderOut(nil)
            window.contentView = nil
            UserDefaults.standard.removeObject(forKey: "epubReadingPosition." + book.identity)
        }
        func webView(in view: NSView) -> WKWebView? {
            (view as? WKWebView) ?? view.subviews.lazy.compactMap { webView(in: $0) }.first
        }
        func wait(_ failure: String, until ready: () async -> Bool) async throws {
            for _ in 0..<200 {
                if await ready() { return }
                try await Task.sleep(for: .milliseconds(50))
            }
            throw EPUBWorkflowFailure(detail: failure)
        }
        try await wait("Find chapter did not open") {
            guard let view = webView(in: host), !view.isLoading else { return false }
            return (try? await view.evaluateJavaScript("document.body.textContent.includes('A unique example')")) as? Bool == true
        }
        guard let view = webView(in: host) else { throw EPUBWorkflowFailure(detail: "Missing chapter view") }
        try await wait("The chapter did not adopt the reading measure, type and dark paper") {
            (try? await view.evaluateJavaScript("""
                (() => {
                    const p = document.querySelector('p'), text = getComputedStyle(p), box = p.getBoundingClientRect();
                    return text.fontFamily.includes('Georgia') && text.fontSize === '20px'
                        && Math.abs(parseFloat(text.lineHeight) - 44) < 0.1
                        && box.width < 840 && Math.abs(document.documentElement.clientWidth - box.right - box.left) < 2
                        && getComputedStyle(document.documentElement).backgroundColor === 'rgb(23, 32, 43)'
                        && text.color === 'rgb(217, 225, 234)';
                })()
                """)) as? Bool == true
        }
        var found = false
        actions.find("unique example", backwards: false) { found = $0 }
        try await wait("Chapter search did not select the words") { found }
        defaults.set("warm", forKey: ReaderAppearance.preference)
        defaults.set(26, forKey: "readerFontSize")
        window.setContentSize(NSSize(width: 440, height: 560))
        try await wait("The matched words moved out of view when the chapter narrowed") {
            let shown = try? await view.evaluateJavaScript("""
                (() => {
                    const box = getSelection().getRangeAt(0).getBoundingClientRect();
                    const p = document.querySelector('p'), text = getComputedStyle(p);
                    const root = document.documentElement;
                    return innerWidth <= 440 && box.height > 0 && box.top >= 0 && box.bottom <= root.clientHeight
                        && p.getBoundingClientRect().left >= 14 && root.scrollWidth <= root.clientWidth
                        && text.fontSize === '26px' && text.color === 'rgb(45, 53, 42)';
                })()
                """)
            return shown as? Bool == true
        }

        // Search as soon as the chapter changes. Neither an earlier chapter
        // nor an earlier query can supply the result.
        var superseded = false
        actions.nextChapter()
        actions.find("Another passage", backwards: false) { _ in superseded = true }
        actions.previousChapter()
        actions.nextChapter()
        actions.find("unique example", backwards: false) { _ in superseded = true }
        var latest: Bool?
        actions.find("Another passage", backwards: true) { latest = $0 }
        try await wait("The new chapter did not answer Find") { latest != nil && !view.isLoading }
        let selected = try await view.evaluateJavaScript("getSelection().toString()")
        try check(latest == true && !superseded && selected as? String == "Another passage",
                  "The latest Find must run in the requested chapter")

        let config = WKWebViewConfiguration()
        config.defaultWebpagePreferences.allowsContentJavaScript = false
        let sample = WKWebView(frame: view.frame, configuration: config)
        let styles = ["body { color: black }", "p { color: black }", ".last { color: black }",
                      ".last span { color: black }", "pre { background: white }", "code { color: black }",
                      ".last { color: rgb(1, 2, 3) }"]
        for (i, rule) in styles.enumerated() {
            let xhtml = """
                <html xmlns="http://www.w3.org/1999/xhtml"><head><title>\(i)</title>
                <style>html { font-family: Courier } body { margin: 0; width: 100%; } \(rule)</style></head>
                <body><p></p><p>Intro</p><p class="last"><span>Author's ink</span></p>
                <pre><code>sample</code></pre></body></html>
                """
            sample.load(Data(xhtml.utf8), mimeType: "application/xhtml+xml",
                        characterEncodingName: "UTF-8", baseURL: URL(string: "about:blank")!)
            try await wait("Author's EPUB failed to load") { !sample.isLoading && sample.title == String(i) }
            ReaderTypography(family: "", size: 20, lineHeight: 1.8, appearance: .dark)
                .applyDocument(to: sample, world: .defaultClient, epub: true)
            let ink = rule.contains("rgb") ? "rgb(1, 2, 3)" : "rgb(0, 0, 0)"
            try await wait("Preserve the author's colors and font for \(rule)") {
                (try? await sample.evaluateJavaScript("""
                    getComputedStyle(document.body).fontSize === '20px'
                        && document.documentElement.scrollWidth <= document.documentElement.clientWidth
                        && getComputedStyle(document.body).fontFamily.includes('Courier')
                        && getComputedStyle(document.querySelector('span')).color === '\(ink)'
                        && getComputedStyle(document.documentElement).backgroundColor === 'rgba(0, 0, 0, 0)'
                    """)) as? Bool == true
            }
        }
    }

    private static func check(_ success: Bool, _ explanation: String) throws {
        if !success { throw EPUBWorkflowFailure(detail: explanation) }
    }
}
