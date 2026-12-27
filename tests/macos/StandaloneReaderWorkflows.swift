import AppKit
import SwiftUI
import WebKit

@main
@MainActor
struct StandaloneReaderWorkflows {
    static func main() {
        let app = NSApplication.shared
        app.setActivationPolicy(.prohibited)
        Task {
            do {
                try await run()
                print("Standalone reader workflows passed.")
                exit(0)
            } catch {
                print(error)
                exit(1)
            }
        }
        app.run()
    }

    private static func run() async throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("mdpress-reader-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let site = root.appendingPathComponent("site", isDirectory: true)
        try FileManager.default.createDirectory(at: site.appendingPathComponent("assets"), withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: site.appendingPathComponent("guide"), withIntermediateDirectories: true)

        try write("""
            <!doctype html><meta charset="UTF-8"><title>Local book</title>
            <link rel="stylesheet" href="/assets/reader.css">
            <script>document.title = "Unexpected script"</script>
            <header style="height: 60px">Local book</header>
            <main id="main-content" style="height: calc(100vh - 76px); overflow: auto">
            \(String(repeating: "<p>Words that wrap on a narrower screen and at a larger size. More words on the same line.</p>", count: 70))
            <p id="sample">Synthetic local&nbsp;book</p><img id="asset" src="assets/图像.svg">
            <img id="outside" src="assets/escape.svg">
            <p><a id="next" href="guide/#part">Next</a></p><div style="height: 1600px"></div></main>
            """, in: site, as: "index.html")
        try write("#sample { color: rgb(12, 34, 56); }", in: site, as: "assets/reader.css")
        let image = """
            <svg xmlns="http://www.w3.org/2000/svg" width="20" height="20"><rect width="20" height="20"/></svg>
            """
        try write(image, in: site, as: "assets/图像.svg")
        try write(image, in: root, as: "outside.svg")
        try FileManager.default.createSymbolicLink(at: site.appendingPathComponent("assets/escape.svg"),
                                                   withDestinationURL: root.appendingPathComponent("outside.svg"))
        try write("""
            <!doctype html><meta charset="UTF-8"><title>Local guide</title>
            <h1 id="part">Local guide</h1><div style="height: 5000px">Second local page</div>
            """, in: site, as: "guide/index.html")
        try write("<p>A sibling page</p>", in: site, as: "another.htm")
        try write("name,count\nreader,1", in: root, as: "data.CSV")
        try write("%PDF-1.7", in: root, as: "record.PDF")
        try write("Synthetic EPUB selection", in: root, as: "book.epub")
        try write("# Source", in: root, as: "Book.md")
        try Data([0xff, 0xfe, 0x41, 0x00]).write(to: root.appendingPathComponent("notes.txt"))

        let folder = root.resolvingSymlinksInPath()
        let selectedSite = site.resolvingSymlinksInPath()
        guard case .document(.html(let document))? = ReaderSelection(site) else { throw Failure("Local site routing") }
        try require(document.sourceURL == selectedSite, "Local site identity")
        try require(document.entry.lastPathComponent == "index.html", "Index has priority over other pages")
        try require(document.pages.count == 2, "Top-level page menu")
        guard case .document(.html(let page))? = ReaderSelection(site.appendingPathComponent("another.htm")) else {
            throw Failure("Standalone HTML routing")
        }
        try require(page.entry.lastPathComponent == "another.htm" && page.pages.isEmpty, "Standalone page scope")
        guard case .document(.table(let csv))? = ReaderSelection(root.appendingPathComponent("data.CSV")),
              case .document(.pdf(let pdf))? = ReaderSelection(root.appendingPathComponent("record.PDF")),
              case .document(.text(let text))? = ReaderSelection(root.appendingPathComponent("notes.txt")),
              case .project(let markdown)? = ReaderSelection(root.appendingPathComponent("Book.md")),
              case .epub(let book)? = ReaderSelection(root.appendingPathComponent("book.epub")) else {
            throw Failure("Standalone file routing")
        }
        try require([csv, pdf, text, book].allSatisfy { $0.deletingLastPathComponent().path == folder.path }, "Canonical file paths")
        try require(markdown.file == "Book.md", "Markdown editing route")
        try require(try FolderTextReader.read(csv) == "name,count\nreader,1", "CSV decoding")
        try require(try FolderTextReader.read(text) == "A", "UTF-16 text decoding")
        try require(ReaderSelection(root.appendingPathComponent("outside.svg")) == nil, "Unsupported file")
        let standaloneActions = StandaloneReaderActions()
        try require(standaloneActions.pdfSearch(in: .pdf(pdf)) === standaloneActions.pdfSearch(in: .pdf(pdf)),
                    "PDF keyboard commands and toolbar must share one search session")
        try require(standaloneActions.pdfSearch(in: .pdf(pdf)) != nil, "Standalone PDF enables Find Next/Previous")
        try require(standaloneActions.pdfSearch(in: .text(text)) == nil && standaloneActions.pdfSearch(in: nil) == nil,
                    "Only an active PDF supplies a PDF search session")

        let loose = root.appendingPathComponent("loose", isDirectory: true)
        try FileManager.default.createDirectory(at: loose, withIntermediateDirectories: false)
        try write("<h1>Local page</h1>", in: loose, as: "main.htm")
        guard case .document(.html(let unindexed))? = ReaderSelection(loose) else { throw Failure("HTML folder without an index") }
        try require(unindexed.entry.lastPathComponent == "main.htm", "Fallback page")
        try write("# Notes", in: loose, as: "notes.md")
        guard case .project? = ReaderSelection(loose) else { throw Failure("Loose Markdown folder precedence") }
        try write("<h1>Site entry</h1>", in: loose, as: "index.htm")
        guard case .document(.html(let htm))? = ReaderSelection(loose) else { throw Failure("Index.htm routing") }
        try require(htm.entry.lastPathComponent == "index.htm", "Index.htm precedence")
        try require(htm.canOpen(URL(string: "/", relativeTo: htm.entry)!.absoluteURL), "Index.htm directory link")
        try write("title: Source book", in: loose, as: "book.yaml")
        guard case .project? = ReaderSelection(loose) else { throw Failure("Book source has priority over generated site") }

        for path in ["/assets/escape.svg", "/%2e%2e/outside.svg", "/assets%2Freader.css", "/assets/%00.svg"] {
            let request = URL(string: "\(LocalHTMLDocument.scheme)://document\(path)")!
            try require((try? document.read(request)) == nil, "Rejected unscoped resource \(path)")
        }
        let CSS = URL(string: "/assets/reader.css?version=1", relativeTo: document.entry)!.absoluteURL
        let asset = try document.read(CSS)
        try require(asset.mime == "text/css" && !asset.data.isEmpty, "Relative stylesheet MIME")

        let suite = "mdpress-standalone-test-\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        let history = StandaloneReadingHistory(defaults: defaults)
        history.save(.init(text: 0.25), for: text)
        history.save(.init(pdf: .init(page: 2, x: 3, y: 4)), for: pdf)
        history.save(.init(html: .init(page: document.entry, fraction: 0.5)), for: selectedSite)
        try require(history.position(for: text)?.text == 0.25, "Text progress")
        try require(history.position(for: pdf)?.pdf?.page == 2, "PDF progress")
        try require(history.position(for: selectedSite)?.html?.page == document.entry, "Site progress")
        try require(history.position(for: page.sourceURL) == nil, "Site and standalone HTML positions are independent")
        let firstTab = StandaloneReaderActions()
        let secondTab = StandaloneReaderActions()
        firstTab.prepare(for: selectedSite, position: .init(html: .init(page: document.entry, fraction: 0.25)))
        secondTab.prepare(for: selectedSite, position: .init(html: .init(page: document.pages[0], fraction: 0.75)))
        firstTab.prepare(for: selectedSite)
        try require(firstTab.position?.html?.fraction == 0.25 && secondTab.position?.html?.fraction == 0.75,
                    "Same-site tabs keep separate reload positions")
        try await checkWebView(document)
    }

    private static func checkWebView(_ document: LocalHTMLDocument) async throws {
        let actions = LocalHTMLActions()
        var positions: [LocalHTMLPosition] = []
        let host = NSHostingView(rootView: LocalHTMLReader(document: document, actions: actions, position: nil) {
            positions.append($0)
        })
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 640, height: 480),
                              styleMask: .borderless, backing: .buffered, defer: false)
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        defer { window.contentView = nil }
        try await wait("WKWebView creation") { findWebView(in: host) != nil }
        let view = findWebView(in: host)!
        try await wait("Local HTML assets and script policy") {
            let result = try? await view.evaluateJavaScript("""
                document.title === 'Local book'
                    && getComputedStyle(document.querySelector('#sample')).color === 'rgb(12, 34, 56)'
                    && document.querySelector('#asset').naturalWidth === 20
                    && document.querySelector('#outside').complete
                    && document.querySelector('#outside').naturalWidth === 0
                """)
            return (result as? Bool) == true
        }
        actions.openFind()
        actions.query = "Synthetic local book"
        actions.find(backwards: false)
        try await wait("Native webpage find") { actions.matchFound == true }
        func checkResult(_ step: String, maxWidth: Int) async throws {
            try await wait(step) {
                let shown = try? await view.evaluateJavaScript("""
                    (() => {
                        const box = document.getElementById("sample").getBoundingClientRect();
                        const pane = document.getElementById("main-content").getBoundingClientRect();
                        return innerWidth <= \(maxWidth) && box.top >= pane.top && box.bottom <= pane.bottom;
                    })()
                    """)
                return shown as? Bool == true
            }
        }
        try await checkResult("The native selection is visible", maxWidth: 640)
        window.setContentSize(NSSize(width: 410, height: 480))
        try await checkResult("The selection after narrowing the reader", maxWidth: 410)
        view.pageZoom = 1.3
        try await checkResult("The selection after zoom", maxWidth: 320)
        _ = try await view.evaluateJavaScript("""
            getSelection().selectAllChildren(document.getElementById("next"));
            document.getElementById('main-content').scrollTop = 0;
            """)
        view.pageZoom = 1
        window.setContentSize(NSSize(width: 640, height: 480))
        try await wait("A new selection does not become a search match") {
            (try? await view.evaluateJavaScript("innerWidth === 640 && document.getElementById('main-content').scrollTop === 0")) as? Bool == true
        }
        actions.query = "Synthetic"
        actions.find(backwards: true)
        try await wait("Previous result") { actions.matchFound == true }
        actions.closeFind()
        _ = try await view.evaluateJavaScript("document.getElementById('main-content').scrollTop = 0")
        window.setContentSize(NSSize(width: 440, height: 480))
        try await wait("Closing find releases the match") {
            (try? await view.evaluateJavaScript("innerWidth === 440 && document.getElementById('main-content').scrollTop === 0")) as? Bool == true
        }

        _ = try await view.evaluateJavaScript("document.querySelector('#next').click()")
        try await wait("Nested page and backward history") {
            view.title == "Local guide" && view.url?.fragment == "part" && actions.canGoBack
        }
        _ = try await view.evaluateJavaScript("window.scrollTo(0, 2100)")
        try await wait("Local scroll position") {
            positions.contains { $0.page.fragment == "part" && $0.fraction > 0.2 }
        }
        let saved = positions.last!
        let changed = document.directory.appendingPathComponent("guide/index.html")
        let original = try String(contentsOf: changed, encoding: .utf8)
        try original.replacingOccurrences(of: "Second local page", with: "Updated guide content")
            .write(to: changed, atomically: true, encoding: .utf8)
        actions.reload()
        try await wait("Reload refreshes the active nested page at its current position") {
            guard view.url == saved.page else { return false }
            let updated = try? await view.evaluateJavaScript("""
                document.body.textContent.includes('Updated guide content')
                    && window.scrollY / (document.scrollingElement.scrollHeight - document.scrollingElement.clientHeight) > 0.2
                """)
            return (updated as? Bool) == true
        }
        actions.back()
        actions.openFind()
        actions.query = "Synthetic local book"
        actions.find(backwards: false)
        actions.closeFind()
        try await wait("Backward navigation") { view.title == "Local book" && actions.canGoForward }
        try require(actions.matchFound == nil, "Closing Find must cancel a pending page search")
        actions.forward()
        actions.openFind()
        actions.query = "Updated guide content"
        actions.find(backwards: true)
        try await wait("Forward navigation") { view.title == "Local guide" && actions.canGoBack }
        try await wait("Find immediately after Forward") {
            guard actions.matchFound == true else { return false }
            return (try? await view.evaluateJavaScript("getSelection().toString()")) as? String == actions.query
        }
        actions.closeFind()

        var reopenedPosition: LocalHTMLPosition?
        let reopened = NSHostingView(rootView: LocalHTMLReader(document: document, actions: LocalHTMLActions(), position: saved) {
            reopenedPosition = $0
        })
        window.contentView = reopened
        reopened.layoutSubtreeIfNeeded()
        try await wait("Restored webpage and scroll offset") {
            guard let view = findWebView(in: reopened), view.url == saved.page, reopenedPosition == saved else { return false }
            let fraction = try? await view.evaluateJavaScript("""
                window.scrollY / (document.scrollingElement.scrollHeight - document.scrollingElement.clientHeight)
                """)
            return (fraction as? Double).map { abs($0 - saved.fraction) < 0.01 } == true
        }
    }

    private static func findWebView(in view: NSView) -> WKWebView? {
        (view as? WKWebView) ?? view.subviews.lazy.compactMap { findWebView(in: $0) }.first
    }

    private static func wait(_ label: String, until condition: () async -> Bool) async throws {
        for _ in 0..<120 {
            if await condition() { return }
            try await Task.sleep(for: .milliseconds(50))
        }
        throw Failure(label)
    }

    private static func require(_ condition: @autoclosure () throws -> Bool, _ label: String) throws {
        if try !condition() { throw Failure(label) }
    }

    private static func write(_ content: String, in directory: URL, as path: String) throws {
        try content.write(to: directory.appendingPathComponent(path), atomically: true, encoding: .utf8)
    }

    private struct Failure: Error, CustomStringConvertible {
        let description: String
        init(_ test: String) { description = "Standalone reader check failed: \(test)" }
    }
}
