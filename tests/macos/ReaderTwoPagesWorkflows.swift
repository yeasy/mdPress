import AppKit
import SwiftUI
import WebKit

/// A chapter read as two facing pages keeps its place: across a turn, a change
/// of width, a bookmark, and an edit, which is made in the pages.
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
        // No two alike, so that the place of a click can be told from its words.
        let sentences = { (part: Int) in
            (0...part % 5 + 2).map { "这里的第 \(part * 10 + $0) 句文字用来检查翻页以后读者仍然停在原来的位置，前后两页的行也应当对齐。" }
        }
        let text = (1...60).map { ($0 % 12 == 0 ? "## 第 \($0 / 12) 节\n\n" : "") + "第 \($0) 段。" + sentences($0).joined() }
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

        // An edit is made in the pages, and moves none of their text, also in
        // a passage that goes on over the page and clicked on either of them.
        let script = try editorScript()
        _ = try await javascript(view, script.source + "\nreturn null;")
        try require(await go(actions, place), "Back to the mark")
        for _ in 0..<8 {
            if try await javascript(view, places + "return passages().some(p => p.getClientRects().length > 1);") as? Bool == true { break }
            try await press(.rightArrow, in: window, view)
        }
        let start = try await firstPassage(view)
        let passages = try await javascript(view, places + "return passages().map(p => p.textContent.match(/^第 \\d+ 段。/)[0]);") as? [String] ?? []
        try require(passages.count > 3, "Passages on the pages: \(passages)")
        var divided = 0
        for passage in passages {
            for end in [false, true] {
                let point = try await click(passage, atEnd: end, in: window, view)
                try await wait("an editor in the page") {
                    guard actions.hasInlineEdit else { return false }
                    return (try? await javascript(view, "return !!document.querySelector('.cm-content');")) as? Bool == true
                }
                try await Task.sleep(for: .milliseconds(120))
                try require(await paged(view), "Two pages to write in")
                let opened = try await javascript(view, places + "return moved();") as? String
                try require(opened == "", "Opening \(passage) moves nothing: \(opened ?? "?")")
                let caret = try await javascript(view, places + "return caret();") as? [Double] ?? []
                try require(caret.count == 2 && abs(caret[0] - point[0]) < 24 && abs(caret[1] - point[1]) < 16,
                            "The caret of \(passage) is where it was clicked: \(point), \(caret)")
                if try await javascript(view, "return !!document.querySelector('.mdpress-divided');") as? Bool == true {
                    divided += 1
                    if !end { try await followLines(in: window, view) }
                }
                try require(await actions.finishInlineEditing(), "Close the unchanged edit")
                try await wait("the passage as read") {
                    (try? await javascript(view, "return !document.querySelector('.mdpress-inline-edit');")) as? Bool == true
                }
                let left = try await javascript(view, places + "return moved();") as? String
                try require(left == "", "Leaving \(passage) moves nothing: \(left ?? "?")")
            }
        }
        try require(divided > 0, "A passage goes on over the page")
        try await require(start, view, "After the edits")

        defaults.set(false, forKey: ReaderPageLayout.twoPagesPreference)
        try await wait("the scrolling page") { await !paged(view) }
        try await hintOnce(actions, reader: window, view)
        print("Reader two pages workflows passed")
    }

    /// The status bar says that two pages have room when they do, once, and a click turns them on.
    @MainActor
    private static func hintOnce(_ actions: ReaderActions, reader: NSWindow, _ view: WKWebView) async throws {
        let defaults = UserDefaults.standard, key = ReaderPageLayout.twoPagesHintPreference
        defaults.set(false, forKey: key)
        defer { defaults.removeObject(forKey: key) }
        let hint = { (source: String) in
            mount(TwoPagesHint(actions: actions, isReading: true, source: source, space: 600, isAppActive: { true })
                .frame(width: 600, height: 24, alignment: .leading), width: 600, height: 24)
        }
        reader.setContentSize(NSSize(width: 760, height: 800))
        try await wait("no room for two pages") { await !actions.invitesTwoPages() }
        let narrow = hint("README.md")
        try await Task.sleep(for: .seconds(3))
        unmount(narrow)
        try require(!defaults.bool(forKey: key), "A narrow window has no hint")

        reader.setContentSize(NSSize(width: 1400, height: 800))
        try await wait("room for two pages") { await actions.invitesTwoPages() }
        let bar = hint("README.md")
        defer { unmount(bar) }
        try await wait("the hint") { defaults.bool(forKey: key) }
        try await Task.sleep(for: .milliseconds(500))
        click(NSPoint(x: 40, y: 12), in: bar)
        try await wait("two pages after a click on the hint") { await paged(view) }
        defaults.set(false, forKey: ReaderPageLayout.twoPagesPreference)
        try await wait("the scrolling page") { await !paged(view) }
        try await Task.sleep(for: .seconds(3))
        click(NSPoint(x: 40, y: 12), in: bar)
        try await Task.sleep(for: .milliseconds(300))
        try require(!defaults.bool(forKey: ReaderPageLayout.twoPagesPreference), "The hint does not come back")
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

    /// Where the text of the chapter is, and whether it moved since the last click.
    private static let places = """
        const article = document.getElementById("main-content"), page = article.getBoundingClientRect();
        const shown = box => box.left > page.left - 5 && box.left < page.right;
        const letters = root => {
            const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT), range = document.createRange(), out = [];
            while (walker.nextNode()) {
                const node = walker.currentNode;
                if (node.parentElement.closest(".header-anchor, button, [aria-hidden], .page-nav, .page-foot")) continue;
                for (let i = 0; i < node.length; i++) {
                    if (!/\\S/.test(node.data[i])) continue;
                    range.setStart(node, i); range.setEnd(node, i + 1);
                    const box = Array.from(range.getClientRects()).find(box => box.width);
                    if (box) out.push([node.data[i], box.left, box.top, box.height]);
                }
            }
            return out;
        };
        const passages = () => [...article.querySelectorAll(":scope > p")].filter(p => { const all = letters(p); return all.length && shown({ left: all[0][1] }) && shown({ left: all.at(-1)[1] }); });
        const moved = () => {
            const now = letters(article), before = window.lettersBefore, text = list => list.map(at => at[0]).join("");
            if (text(now) !== text(before)) return "other text";
            const at = now.findIndex((place, i) => Math.abs(place[1] - before[i][1]) > 1 || Math.abs(place[2] - before[i][2]) > 1.5);
            return at < 0 ? "" : text(now.slice(at, at + 8)) + " by " + (now[at][1] - before[at][1]) + ", " + (now[at][2] - before[at][2]);
        };
        const caret = () => {
            const drawn = document.querySelector(".mdpress-inline-edit:not(.mdpress-divided) .cm-cursor-primary")?.getBoundingClientRect();
            const { focusNode, focusOffset } = getSelection(), range = document.createRange();
            range.setStart(focusNode, focusOffset);
            const box = drawn ?? range.getClientRects()[0] ?? focusNode.parentElement.getClientRects()[0];
            return [box.left, box.top + box.height / 2];
        };

        """

    /// The down arrow key goes through the lines of the open passage in order, over the page.
    @MainActor
    private static func followLines(in window: NSWindow, _ view: WKWebView) async throws {
        let lines = try await javascript(view, "return [...document.querySelector('.cm-content').getClientRects()].reduce((sum, part) => sum + part.height, 0) / parseFloat(getComputedStyle(document.querySelector('.cm-line')).lineHeight);") as? Double ?? 0
        let place = places + "const [x, y] = caret(); return (x > page.left + page.width / 2 ? 10000 : 0) + y;"
        var last = try await javascript(view, place) as? Double ?? 0
        for line in 1..<Int(lines.rounded()) {
            for kind in [NSEvent.EventType.keyDown, .keyUp] {
                let down = String(NSEvent.SpecialKey.downArrow.unicodeScalar)
                window.sendEvent(NSEvent.keyEvent(with: kind, location: .zero, modifierFlags: [.function, .numericPad], timestamp: ProcessInfo.processInfo.systemUptime,
                                                  windowNumber: window.windowNumber, context: nil, characters: down, charactersIgnoringModifiers: down,
                                                  isARepeat: false, keyCode: 125)!)
            }
            try await Task.sleep(for: .milliseconds(60))
            let now = try await javascript(view, place) as? Double ?? 0
            try require(now > last + 10 && (now - last < 60 || last < 10000 && now > 10000), "Line \(line) of \(lines): from \(last) to \(now)")
            last = now
        }
        try require(last > 10000, "The caret goes over the page: \(last)")
    }

    /// Clicks a character near the start or the end of the passage, and returns where.
    @MainActor
    private static func click(_ passage: String, atEnd: Bool, in window: NSWindow, _ view: WKWebView) async throws -> [Double] {
        let point = try await javascript(view, places + """
            window.lettersBefore = letters(article);
            const all = letters(passages().find(p => p.textContent.startsWith("\(passage)")));
            const [, left, top, height] = all[\(atEnd) ? all.length - 4 : 6];
            return [left + 4, top + height / 2];
            """) as? [Double]
        guard let point else { throw Failure("Missing passage") }
        click(view.convert(NSPoint(x: point[0], y: view.isFlipped ? point[1] : view.bounds.height - point[1]), to: nil), in: window)
        return point
    }

    @MainActor
    private static func click(_ place: NSPoint, in window: NSWindow) {
        for kind in [NSEvent.EventType.leftMouseDown, .leftMouseUp] {
            window.sendEvent(NSEvent.mouseEvent(with: kind, location: place, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                                                windowNumber: window.windowNumber, context: nil, eventNumber: 1, clickCount: 1,
                                                pressure: kind == .leftMouseDown ? 1 : 0)!)
        }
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
    private static func mount(_ content: some View, width: CGFloat = 1400, height: CGFloat = 800) -> NSWindow {
        let host = NSHostingView(rootView: content)
        let window = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: width, height: height),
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
