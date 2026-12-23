import AppKit
import SwiftUI
import WebKit

/// A chapter read as two facing pages keeps its place: across a turn, a change
/// of width, a bookmark, and an edit, which is made in one column.
@main
struct ReaderTwoPagesWorkflows {
    @MainActor
    static func main() {
        NSApplication.shared.setActivationPolicy(.prohibited)
        Task {
            do {
                try await verify()
                exit(EXIT_SUCCESS)
            } catch {
                print(error)
                exit(EXIT_FAILURE)
            }
        }
        NSApplication.shared.run()
    }

    @MainActor
    private static func verify() async throws {
        guard CommandLine.arguments.count == 2 else { throw Failure("Usage: ReaderTwoPagesWorkflows ENGINE") }
        let files = FileManager.default
        let root = files.temporaryDirectory.appendingPathComponent("mdpress-pages-\(UUID())", isDirectory: true)
        let book = root.appendingPathComponent("Book", isDirectory: true)
        try files.createDirectory(at: book, withIntermediateDirectories: true)
        defer { try? files.removeItem(at: root) }
        let sentence = "这一段文字用来检查翻页以后读者仍然停在原来的位置，前后两页的行也应当对齐。"
        let text = (1...60).map { ($0 % 12 == 0 ? "## 第 \($0 / 12) 节\n\n" : "") + "第 \($0) 段。" + String(repeating: sentence, count: $0 % 4 + 1) }
        for (name, title) in [("README.md", "第一章"), ("second.md", "第二章")] {
            try "# \(title)\n\n\(text.joined(separator: "\n\n"))\n".write(to: book.appendingPathComponent(name), atomically: true, encoding: .utf8)
        }
        try "# Summary\n\n- [第一章](README.md)\n- [第二章](second.md)\n"
            .write(to: book.appendingPathComponent("SUMMARY.md"), atomically: true, encoding: .utf8)

        let engine = DesktopExport(executable: URL(fileURLWithPath: CommandLine.arguments[1]))
        let site = try await engine.makePreview(book: book)
        defer { try? files.removeItem(at: site.deletingLastPathComponent()) }

        let defaults = UserDefaults.standard
        defaults.set(true, forKey: ReaderPageLayout.twoPagesPreference)
        defer { defaults.removeObject(forKey: ReaderPageLayout.twoPagesPreference) }
        let snapshot = try FolderProjectSnapshot.scan(in: book)
        let edits = ReaderInlineEditSession(root: book, snapshot: snapshot, autosaveEnabled: false,
                                           storage: root.appendingPathComponent("drafts")) { _, _ in }
        let actions = ReaderActions()
        var reported: [ReadingPosition] = []
        let window = mount(LocalBookReader(directory: site, actions: actions, position: ReadingPosition(chapter: "index.html"),
                                           notes: [], inlineEdits: edits, onPositionChange: { reported.append($0) }))
        defer { unmount(window) }
        let view = try await loadedView(actions)
        try await wait("two pages") { await paged(view) }
        try require(try await javascript(view, "return document.querySelector('.page-folio').textContent;") as? String == "1", "Opens at the first page")

        // A turn is a new place, and the bookmark of it leads back.
        try await press(.rightArrow, in: window, view)
        try await press(.rightArrow, in: window, view)
        let first = try await firstPassage(view)
        try await wait("the place after two turns") { (reported.last?.fraction ?? 0) > 0.1 }
        guard let place = await actions.captureBookmarkPosition() else { throw Failure("No place to mark") }
        try require(place.passage != nil && place.sectionTitle != nil, "The place names its section and passage: \(place)")
        try require(await go(actions, ReadingPosition(chapter: "second.html")), "Open the second chapter")
        try require(try await javascript(view, "return document.querySelector('.page-folio').textContent;") as? String == "1", "It opens at its first page")
        try require(await go(actions, place), "Back to the mark")
        try await require(first, view, "The mark leads to its pages")

        // Narrow, wide again: the same words, whichever way they are laid out.
        window.setContentSize(NSSize(width: 760, height: 800))
        try await wait("one column") { await !paged(view) }
        let narrow = try await javascript(view, "return Math.round([...document.querySelectorAll('#main-content p')].find(p => p.textContent.startsWith('\(first)')).getBoundingClientRect().top);") as? Int ?? -9999
        try require(abs(narrow) < 200, "In a narrow window the same passage is at the top: \(narrow)")
        window.setContentSize(NSSize(width: 1400, height: 800))
        try await wait("two pages again") { await paged(view) }
        try await require(first, view, "Wide again")

        // Back over the first page of a chapter is the last page of the one before.
        try require(await go(actions, ReadingPosition(chapter: "second.html")), "Open the second chapter")
        try await press(.leftArrow, in: window, view)
        try await wait("the end of the first chapter") {
            guard view.url?.lastPathComponent == "index.html", (reported.last?.fraction ?? 0) > 0.99 else { return false }
            return (try? await javascript(view, "return [...document.querySelectorAll('.page-folio')].some(f => { const [at, of] = f.textContent.split(' / '); return at === of; });")) as? Bool == true
        }

        // An edit is made in one column, and the pages come back after it.
        try require(await go(actions, place), "Back to the mark")
        let script = try editorScript()
        _ = try await javascript(view, script.source + "\nreturn null;")
        let before = try await click(first, in: window, view)
        try await wait("an editor in the page") {
            guard actions.hasInlineEdit else { return false }
            return (try? await javascript(view, "return !!document.querySelector('.cm-content');")) as? Bool == true
        }
        try await wait("one column to write in") { await !paged(view) }
        let after = try await javascript(view, "return document.querySelector('.cm-content').getBoundingClientRect().top;") as? Double ?? -9999
        try require(abs(after - before) < 3, "The passage stays at its height: \(before), \(after)")
        try require(await actions.finishInlineEditing(), "Close the unchanged edit")
        try await wait("the pages after the edit") { await paged(view) }
        try await require(first, view, "After the edit")

        defaults.set(false, forKey: ReaderPageLayout.twoPagesPreference)
        try await wait("the scrolling page") { await !paged(view) }
        print("Reader two pages workflows passed")
    }

    @MainActor
    private static func paged(_ view: WKWebView) async -> Bool {
        (try? await javascript(view, "return document.documentElement.classList.contains('two-pages');")) as? Bool == true
    }

    /// The number of the first passage that starts on the spread shown.
    @MainActor
    private static func firstPassage(_ view: WKWebView) async throws -> String {
        try await javascript(view, """
            const page = document.getElementById("main-content").getBoundingClientRect();
            const at = [...document.querySelectorAll("#main-content > p")].find(p => {
                const box = p.getClientRects()[0];
                return box.left > page.left - 5 && box.left < page.right;
            });
            return at.textContent.match(/^第 \\d+ 段。/)[0];
            """) as? String ?? "nothing"
    }

    @MainActor
    private static func require(_ passage: String, _ view: WKWebView, _ message: String) async throws {
        let shown = try await firstPassage(view)
        try require(shown == passage, "\(message): \(passage), not \(shown)")
    }

    @MainActor
    private static func press(_ key: NSEvent.SpecialKey, in window: NSWindow, _ view: WKWebView) async throws {
        let before = try await javascript(view, "return document.querySelector('.page-folio').textContent;") as? String
        let code: UInt16 = key == .rightArrow ? 124 : 123
        window.makeFirstResponder(view)
        for kind in [NSEvent.EventType.keyDown, .keyUp] {
            window.sendEvent(NSEvent.keyEvent(with: kind, location: .zero, modifierFlags: [.function, .numericPad], timestamp: ProcessInfo.processInfo.systemUptime,
                                              windowNumber: window.windowNumber, context: nil, characters: String(key.unicodeScalar),
                                              charactersIgnoringModifiers: String(key.unicodeScalar), isARepeat: false, keyCode: code)!)
        }
        try await wait("the page to turn") {
            (try? await javascript(view, "return document.querySelector('.page-folio').textContent;")) as? String != before
        }
        // Let the slide end.
        try await Task.sleep(for: .milliseconds(350))
    }

    /// Clicks a character of the passage and returns the height it is shown at.
    @MainActor
    private static func click(_ passage: String, in window: NSWindow, _ view: WKWebView) async throws -> Double {
        let point = try await javascript(view, """
            const block = [...document.querySelectorAll("#main-content > p")].find(p => p.textContent.startsWith("\(passage)"));
            const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT);
            const range = document.createRange();
            range.setStart(walker.nextNode(), 2); range.setEnd(range.startContainer, 3);
            const box = range.getBoundingClientRect();
            return [box.left + 4, box.top + box.height / 2, block.getClientRects()[0].top];
            """) as? [Double]
        guard let point else { throw Failure("Missing passage") }
        let place = view.convert(NSPoint(x: point[0], y: view.isFlipped ? point[1] : view.bounds.height - point[1]), to: nil)
        for kind in [NSEvent.EventType.leftMouseDown, .leftMouseUp] {
            window.sendEvent(NSEvent.mouseEvent(with: kind, location: place, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                                                windowNumber: window.windowNumber, context: nil, eventNumber: 1, clickCount: 1,
                                                pressure: kind == .leftMouseDown ? 1 : 0)!)
        }
        return point[2]
    }

    @MainActor
    private static func go(_ actions: ReaderActions, _ position: ReadingPosition) async -> Bool {
        await withCheckedContinuation { done in actions.navigate(to: position) { done.resume(returning: $0) } }
    }

    @MainActor
    private static func editorScript() throws -> WKUserScript {
        let bundle = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("desktop/macos/live-preview/editor.bundle.js")
        guard let script = ReaderInlineEditBridge.editorScript(at: bundle) else { throw Failure("Missing Live Preview bundle") }
        return script
    }

    @MainActor
    private static func mount(_ reader: LocalBookReader) -> NSWindow {
        let host = NSHostingView(rootView: reader)
        let window = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: 1400, height: 800),
                              styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        window.orderBack(nil)
        return window
    }

    @MainActor
    private static func unmount(_ window: NSWindow) {
        window.orderOut(nil)
        window.contentView = nil
        window.close()
    }

    @MainActor
    private static func loadedView(_ actions: ReaderActions) async throws -> WKWebView {
        try await wait("the book reader", for: .seconds(20)) {
            guard let view = actions.webView, !view.isLoading else { return false }
            return (try? await javascript(view, "return !!window.__mdpressCapturePosition?.();")) as? Bool == true
        }
        guard let view = actions.webView else { throw Failure("Missing book reader") }
        return view
    }

    @MainActor
    private static func javascript(_ view: WKWebView, _ script: String, world: WKContentWorld? = nil) async throws -> Any? {
        try await view.callAsyncJavaScript(script, arguments: [:], in: nil, contentWorld: world ?? ReaderPositionBridge.world)
    }

    @MainActor
    private static func wait(_ label: String, for limit: Duration = .seconds(10),
                             until condition: @MainActor () async -> Bool) async throws {
        let deadline = ContinuousClock.now + limit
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
