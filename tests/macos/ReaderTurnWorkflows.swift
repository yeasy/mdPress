import AppKit
import SwiftUI
import WebKit

/// The book reader turns to another chapter, and shows a rebuilt book, by
/// swapping the text of the page it has. A mark left on the page's window
/// tells a swap from a page loaded anew.
@main
struct ReaderTurnWorkflows {
    /// The page the engine makes of `part 二/second.md`.
    private static let secondChapter = "part二/second.html"

    /// Runs the app's own event loop: closing a question stops a bare run
    /// loop, and with it the whole check.
    @MainActor
    static func main() {
        NSApplication.shared.setActivationPolicy(.accessory)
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
        guard CommandLine.arguments.count == 2 else { throw Failure("Usage: ReaderTurnWorkflows ENGINE") }
        let files = FileManager.default
        let root = files.temporaryDirectory.appendingPathComponent("mdpress-turn-\(UUID())", isDirectory: true)
        let book = root.appendingPathComponent("Book", isDirectory: true)
        try files.createDirectory(at: book.appendingPathComponent("part 二"), withIntermediateDirectories: true)
        defer { try? files.removeItem(at: root) }
        try write(book)
        try verifyPages(in: root)

        let engine = DesktopExport(executable: URL(fileURLWithPath: CommandLine.arguments[1]))
        let site = try await engine.makePreview(book: book)
        defer { try? files.removeItem(at: site.deletingLastPathComponent()) }
        try await verifyTurns(site: site, book: book, root: root)
        try await verifyRebuilds(site: site, book: book, engine: engine)
        print("Reader page turn workflows passed")
    }

    private static func write(_ book: URL) throws {
        let long = (1...60).map { "Paragraph \($0) of this chapter, long enough to read.\n" }.joined(separator: "\n")
        for (name, text) in [
            "SUMMARY.md": "# Summary\n\n- [First](first.md)\n- [Second](part%20二/second.md)\n- [Scripted](scripted.md)\n- [Last](last.md)\n",
            "first.md": "# First\n\n[To the section](part%20二/second.md#a-section)\n\n\(long)",
            "part 二/second.md": "# Second\n\nA noted passage.\n\n\(long)\n## A section\n\n![Red](red.png)\n\n$x^2$\n\n\(long)",
            "scripted.md": "# Scripted\n\n<div id=\"made\"></div>\n<script>document.getElementById('made').textContent = 'ran';</script>\n\n\(long)",
            "last.md": "# Last\n\n\(long)"
        ] { try text.write(to: book.appendingPathComponent(name), atomically: true, encoding: .utf8) }
        let picture = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 40, pixelsHigh: 30, bitsPerSample: 8, samplesPerPixel: 3,
                                       hasAlpha: false, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
        try picture.representation(using: .png, properties: [:])!.write(to: book.appendingPathComponent("part 二/red.png"))
    }

    /// Only files of the book have an address, and a player gets the part it asks for.
    @MainActor
    private static func verifyPages(in root: URL) throws {
        let site = root.appendingPathComponent("pages", isDirectory: true)
        try FileManager.default.createDirectory(at: site.appendingPathComponent("a b"), withIntermediateDirectories: true)
        let page = site.appendingPathComponent("a b/第一 章#?.html")
        try "0123456789".write(to: page, atomically: true, encoding: .utf8)
        try "secret".write(to: root.appendingPathComponent("outside.html"), atomically: true, encoding: .utf8)
        try FileManager.default.createSymbolicLink(at: site.appendingPathComponent("link.html"),
                                                   withDestinationURL: root.appendingPathComponent("outside.html"))
        let pages = ReaderPages(site)
        guard let address = pages.address(of: page), let other = ReaderPages(root).address(of: page) else { throw Failure("No address") }
        try require(pages.file(at: address) == page.resolvingSymlinksInPath(), "An address leads back to its file")
        try require(pages.file(at: other) == nil, "One book cannot read another's pages")
        let start = "\(ReaderPages.scheme)://\(address.host!)"
        for path in ["/../outside.html", "/%2e%2e/outside.html", "/a%20b/..%2f..%2foutside.html", "/link.html", "", "/"] {
            try require(URL(string: start + path).flatMap(pages.file(at:)) == nil, "Outside the book: \(path)")
        }
        try require(pages.address(of: root.appendingPathComponent("outside.html")) == nil, "No address outside the book")
        func part(_ range: String?) throws -> String {
            let answer = try ReaderPages.read(page, range: range)
            return "\(answer.status) \(answer.headers["Content-Range"] ?? "-") \(String(decoding: answer.data, as: UTF8.self))"
        }
        for (range, expected) in [(nil, "200 - 0123456789"), ("bytes=2-4", "206 bytes 2-4/10 234"), ("bytes=7-", "206 bytes 7-9/10 789"),
                                  ("bytes=-3", "206 bytes 7-9/10 789"), ("bytes=8-99", "206 bytes 8-9/10 89"),
                                  ("bytes=10-", "416 bytes */10 "), ("bytes=4-2", "416 bytes */10 ")] as [(String?, String)] {
            let answer = try part(range)
            try require(answer == expected, "Range \(range ?? "none"): \(answer)")
        }
    }

    @MainActor
    private static func verifyTurns(site: URL, book: URL, root: URL) async throws {
        let snapshot = try FolderProjectSnapshot.scan(in: book)
        let edits = ReaderInlineEditSession(root: book, snapshot: snapshot, autosaveEnabled: false,
                                           storage: root.appendingPathComponent("drafts")) { _, _ in }
        let actions = ReaderActions()
        var reported: [ReadingPosition] = []
        let window = mount(LocalBookReader(directory: site, actions: actions, position: ReadingPosition(chapter: "first.html"),
                                           notes: [], inlineEdits: edits, onPositionChange: { reported.append($0) }))
        defer { unmount(window) }
        let view = try await loadedView(actions)
        try await mark(view)

        // A link in the text, to a section.
        _ = try await javascript(view, "document.querySelector('#main-content p a').click()", world: .page)
        try await wait("the linked section") {
            guard let url = view.url, let last = reported.last else { return false }
            return url.lastPathComponent == "second.html" && url.fragment == "a-section"
                && last.chapter == secondChapter && last.offset > 1000
        }
        try require(try await isMarked(view), "A link turns the page without loading a new one")
        try require(try await javascript(view, "return Math.abs(document.getElementById('a-section').getBoundingClientRect().top) < 200") as? Bool == true,
                    "The linked section is on screen")
        try await wait("the picture next to the chapter") {
            (try? await javascript(view, "return document.querySelector('#main-content p img')?.naturalWidth;")) as? Int == 40
        }

        // The app's own requests: to a place in a chapter, and straight on.
        try require(await go(actions, ReadingPosition(chapter: "last.html", anchor: nil, offset: 700)), "Turn to a place")
        try require(try await javascript(view, "return Math.round(scrollY);") as? Int == 700, "The chapter opens at the reader's place")
        try require(try await isMarked(view), "The app turns the page without loading a new one")
        let captured = await actions.captureBookmarkPosition()
        try require(captured?.chapter == "last.html" && (captured?.offset ?? 0) > 0, "The new page reports its place: \(String(describing: captured))")
        async let first = go(actions, ReadingPosition(chapter: "first.html"))
        async let second = go(actions, ReadingPosition(chapter: secondChapter))
        let outcome = await [first, second]
        try require(outcome.filter { $0 }.count == 1 && view.url?.lastPathComponent == (outcome[1] ? "second.html" : "first.html"),
                    "Of two requests the later one wins: \(outcome), \(view.url?.lastPathComponent ?? "-")")

        // An edit in the page keeps the reader there until it is settled.
        try require(await go(actions, ReadingPosition(chapter: "first.html")), "Back to the first chapter")
        try require(try await isMarked(view), "Still the same page")
        let script = try editorScript()
        view.configuration.userContentController.addUserScript(script)
        _ = try await javascript(view, script.source + "\nreturn null;")
        try await editParagraph(view, in: window, actions)
        _ = try await javascript(view, #"document.execCommand("insertText", false, "New "); return null;"#)
        try await wait("the draft") {
            ((try? await javascript(view, "return window.__mdpressInlineSnapshot()?.value;")) as? String)?.contains("New ") == true
        }
        try await answer(.alertThirdButtonReturn) {
            _ = try await javascript(view, "document.querySelector('.page-nav .next').click()", world: .page)
        }
        try await Task.sleep(for: .milliseconds(200))
        try require(actions.hasInlineEdit && view.url?.lastPathComponent == "first.html", "Cancel stays with the draft")
        try await answer(.alertFirstButtonReturn) {
            _ = try await javascript(view, "document.querySelector('.page-nav .next').click()", world: .page)
        }
        try await wait("the next chapter after saving") { view.url?.lastPathComponent == "second.html" }
        try require(try String(contentsOf: book.appendingPathComponent("first.md"), encoding: .utf8).contains("New "),
                    "Turning the page saves the edit first")
        try require(try await isMarked(view), "Saving an edit does not load a new page")
        try await wait("the new page to accept an edit") {
            (try? await javascript(view, "return !!window.__mdpressCapturePosition?.();")) as? Bool == true
        }
        try await editParagraph(view, in: window, actions)
        try require(await actions.finishInlineEditing(), "Close the unchanged edit")

        // Scripts written in a chapter run, so it loads as a page of its own.
        try require(await go(actions, ReadingPosition(chapter: "scripted.html")), "Open the scripted chapter")
        try require(try await javascript(view, "return document.getElementById('made').textContent;") as? String == "ran", "Its script ran")
        try require(!(try await isMarked(view)), "A chapter with a script loads anew")
        try await mark(view)
        try require(await go(actions, ReadingPosition(chapter: "last.html")), "Leave the scripted chapter")
        try require(!(try await isMarked(view)), "Leaving it stops its script")

        // Back in the page's own menu.
        try await mark(view)
        try require(await go(actions, ReadingPosition(chapter: "first.html")), "Turn once more")
        // WebKit can skip entries created by a script without a user gesture.
        // Select the preceding entry explicitly, as in the history menu.
        try await wait("the first chapter in the reader and its history") {
            view.backForwardList.currentItem?.url.lastPathComponent == "first.html" &&
                reported.last?.chapter == "first.html"
        }
        guard let previous = view.backForwardList.backList.last, previous.url.lastPathComponent == "last.html" else {
            throw Failure("Unexpected chapter history: \(view.backForwardList.backList.map { $0.url.lastPathComponent })")
        }
        try require(view.go(to: previous) != nil, "Open the preceding history entry")
        try await wait("the page before") {
            view.url?.lastPathComponent == "last.html" && reported.last?.chapter == "last.html"
        }
    }

    /// A rebuilt book replaces the one being read under the reader.
    @MainActor
    private static func verifyRebuilds(site: URL, book: URL, engine: DesktopExport) async throws {
        let actions = ReaderActions()
        let window = mount(LocalBookReader(directory: site, actions: actions,
                                           position: ReadingPosition(chapter: "last.html", anchor: nil, offset: 900)))
        defer { unmount(window) }
        let view = try await loadedView(actions)
        try await mark(view)
        func rebuild(_ name: String, _ change: (String) -> String) async throws -> URL {
            let file = book.appendingPathComponent(name)
            try change(try String(contentsOf: file, encoding: .utf8)).write(to: file, atomically: true, encoding: .utf8)
            return try await engine.makePreview(book: book)
        }
        var built: [URL] = []
        defer { for site in built { try? FileManager.default.removeItem(at: site.deletingLastPathComponent()) } }

        built.append(try await rebuild("first.md") { $0 + "\nAdded elsewhere.\n" })
        _ = try await javascript(view, "document.querySelector('#main-content p').dataset.kept = 'yes'; return null;")
        try require(await actions.showRebuilt(built[0]) != nil, "Another chapter changed")
        try require(try await javascript(view, "return document.querySelector('#main-content p').dataset.kept;") as? String == "yes",
                    "A page that did not change is left alone")

        built.append(try await rebuild("last.md") { $0.replacingOccurrences(of: "Paragraph 3 of", with: "Rewritten and quite a bit longer: paragraph 3 of") })
        let place = "return Math.round([...document.querySelectorAll('#main-content p')].find(p => p.textContent.startsWith('Paragraph 30 ')).getBoundingClientRect().top);"
        let before = try await javascript(view, place) as? Int
        try require(await actions.showRebuilt(built[1]) != nil, "This chapter changed")
        try require(try await javascript(view, "return document.querySelector('#main-content').textContent.includes('Rewritten and');") as? Bool == true,
                    "The new text is shown")
        let after = try await javascript(view, place) as? Int
        try require(abs((before ?? 0) - (after ?? 999)) <= 1, "The reader's place holds: \(before ?? 0), \(after ?? 0)")
        try require(try await isMarked(view), "The reader keeps its page")

        // Words changed on screen fade in over the old ones. WebKit takes a
        // window beyond the screen for hidden and draws no frames for it, so
        // the page is told otherwise. Less motion shows the words at once.
        built.append(try await rebuild("last.md") { $0.replacingOccurrences(of: "Paragraph 31 of", with: "Reworded 31 of") })
        let fades = try await javascript(view, """
            Object.defineProperty(document, 'hidden', {configurable: true, get: () => false});
            window.requestAnimationFrame = draw => setTimeout(() => draw(performance.now()), 16);
            const top = [...document.querySelectorAll('#main-content p')].find(p => p.textContent.startsWith('Paragraph 31 ')).getBoundingClientRect().top;
            window.__faded = [];
            new MutationObserver(() => {
                const old = [...document.querySelectorAll('.mdpress-fade .content > *')].filter(el => el.style.visibility !== 'hidden');
                if (old.length) window.__faded.push(old.map(el => el.textContent.trim() + ' ' + Math.round(el.getBoundingClientRect().top - top)).join('|'));
            }).observe(document.querySelector('.main-body'), {childList: true});
            return !matchMedia('(prefers-reduced-motion: reduce)').matches;
            """, world: .page) as? Bool == true
        try require(await actions.showRebuilt(built[2]) != nil, "A paragraph on screen changed")
        try await wait("the old words to fade out") {
            (try? await javascript(view, "return window.__faded.length === \(fades ? 1 : 0) && !document.querySelector('.mdpress-fade');", world: .page)) as? Bool == true
        }
        if fades {
            let old = try await javascript(view, "return window.__faded[0];", world: .page) as? String
            try require(old == "Paragraph 31 of this chapter, long enough to read. 0", "Only the paragraph that changed fades, in its place: \(old ?? "nothing")")
        }
        _ = try await javascript(view, "delete document.hidden; delete window.requestAnimationFrame; return null;", world: .page)
        try require(await go(actions, ReadingPosition(chapter: "first.html")), "Turn in the rebuilt book")
        try require(try await javascript(view, "return document.querySelector('#main-content').textContent.includes('Added elsewhere.');") as? Bool == true,
                    "Other chapters come from the rebuilt book")

        // A page that is gone needs a new reader; until then the old book stays.
        let summary = book.appendingPathComponent("SUMMARY.md")
        try "# Summary\n\n- [Last](last.md)\n".write(to: summary, atomically: true, encoding: .utf8)
        built.append(try await engine.makePreview(book: book))
        try require(await actions.showRebuilt(built[3]) == nil, "The page being read is gone")
        try require(await go(actions, ReadingPosition(chapter: secondChapter)), "The old book is still whole")
    }

    // MARK: - Helpers

    @MainActor
    private static func mark(_ view: WKWebView) async throws { _ = try await javascript(view, "window.__sameDocument = true; return null;") }
    @MainActor
    private static func isMarked(_ view: WKWebView) async throws -> Bool {
        try await javascript(view, "return window.__sameDocument === true;") as? Bool == true
    }

    @MainActor
    private static func go(_ actions: ReaderActions, _ position: ReadingPosition) async -> Bool {
        await withCheckedContinuation { done in actions.navigate(to: position) { done.resume(returning: $0) } }
    }

    @MainActor
    private static func editParagraph(_ view: WKWebView, in window: NSWindow, _ actions: ReaderActions) async throws {
        let point = try await javascript(view, """
            const block = [...document.querySelectorAll("#main-content p")].find(p => p.textContent.startsWith("Paragraph 2 "));
            block.scrollIntoView({ block: "center", behavior: "instant" });
            const range = document.createRange();
            range.setStart(block.firstChild, 3); range.setEnd(block.firstChild, 4);
            const rect = range.getBoundingClientRect();
            return [rect.left + rect.width / 3, rect.top + rect.height / 2];
            """) as? [Double]
        guard let point else { throw Failure("Missing paragraph") }
        let place = view.convert(NSPoint(x: point[0], y: view.isFlipped ? point[1] : view.bounds.height - point[1]), to: nil)
        for kind in [NSEvent.EventType.leftMouseDown, .leftMouseUp] {
            window.sendEvent(NSEvent.mouseEvent(with: kind, location: place, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                                                windowNumber: window.windowNumber, context: nil, eventNumber: 1, clickCount: 1,
                                                pressure: kind == .leftMouseDown ? 1 : 0)!)
        }
        try await wait("an editor in the page") {
            guard actions.hasInlineEdit else { return false }
            return (try? await javascript(view, "return !!document.querySelector('.cm-content');")) as? Bool == true
        }
    }

    /// Answers the question about a draft that the action brings up.
    @MainActor
    private static func answer(_ response: NSApplication.ModalResponse, during action: () async throws -> Void) async throws {
        var answered = false
        let timer = Timer(timeInterval: 0.01, repeats: true) { _ in
            MainActor.assumeIsolated {
                guard !answered, let modal = NSApp.modalWindow else { return }
                modal.setFrameOrigin(NSPoint(x: -4000, y: -4000))
                answered = true
                NSApp.stopModal(withCode: response)
            }
        }
        RunLoop.main.add(timer, forMode: .modalPanel)
        defer { timer.invalidate() }
        try await action()
        try await wait("the question about the draft") { answered }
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
        let window = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: 780, height: 580),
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
