import AppKit
import SwiftUI
import WebKit

/// Backspace at the start of a paragraph edited in the book reader joins it to
/// the end of the one before, and Delete at its end brings up the one after.
/// The page is not rendered again in between, as when a reader edits on quickly.
@main
struct ReaderParagraphJoinWorkflows {
    private static let original = """
        # 手册

        甲段结尾。

        **乙段**接上。

        丙段在后。

        丁段单独。

        戊段清空。

        己段收尾，公式 $x$。

        ## 小节

        庚段在标题后。

        <!-- 说明 -->

        辛段在注释后。

        - 列表项

        壬段在列表后。

        癸段最后。

        **子段**加粗开头。

        丑段清空。

        寅段接上。

        &nbsp;

        卯段在空格后。

        辰段。

        巳段。

        午段。

        """

    @MainActor
    static func main() {
        NSApplication.shared.setActivationPolicy(.prohibited)
        Task {
            do {
                try await verify()
                print("Reader paragraph join workflows passed")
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
        guard CommandLine.arguments.count == 2 else { throw Failure("Usage: ReaderParagraphJoinWorkflows ENGINE") }
        let files = FileManager.default
        let root = files.temporaryDirectory.appendingPathComponent("mdpress-join-\(UUID())", isDirectory: true)
        let book = root.appendingPathComponent("Book", isDirectory: true)
        try files.createDirectory(at: book, withIntermediateDirectories: true)
        defer { try? files.removeItem(at: root) }
        let source = book.appendingPathComponent("README.md")
        try original.write(to: source, atomically: true, encoding: .utf8)
        let site = try await DesktopExport(executable: URL(fileURLWithPath: CommandLine.arguments[1])).makePreview(book: book)
        defer { try? files.removeItem(at: site.deletingLastPathComponent()) }

        let snapshot = try FolderProjectSnapshot.scan(in: book)
        let edits = ReaderInlineEditSession(root: book, snapshot: snapshot, autosaveEnabled: true,
                                            storage: root.appendingPathComponent("drafts")) { _, _ in }
        let actions = ReaderActions()
        let host = NSHostingView(rootView: LocalBookReader(directory: site, actions: actions, notes: [], inlineEdits: edits))
        let window = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: 900, height: 1100),
                              styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        window.orderBack(nil)
        defer {
            window.orderOut(nil)
            window.contentView = nil
            window.close()
        }
        try await wait("the book reader") {
            guard let view = actions.webView, !view.isLoading else { return false }
            return (try? await javascript(view, "return !!window.__mdpressCapturePosition?.() && document.readyState === 'complete';")) as? Bool == true
        }
        guard let view = actions.webView else { throw Failure("Missing book reader") }
        let bundle = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("desktop/macos/live-preview/editor.bundle.js")
        guard let script = ReaderInlineEditBridge.editorScript(at: bundle) else { throw Failure("Missing Live Preview bundle") }
        _ = try await javascript(view, script.source + "\nreturn null;")

        var expected = original
        // What a wait that times out shows.
        state = { "the editor has \((try? await text()) ?? nil ?? "nothing")" }
        func text() async throws -> String? {
            try await javascript(view, "return window.__mdpressInlineSnapshot?.()?.value ?? null;") as? String
        }
        func top(_ words: String) async throws -> Double? {
            try await javascript(view, "return [...document.querySelectorAll('#main-content p')].find(p => p.textContent.includes('\(words)')).getBoundingClientRect().top;") as? Double
        }
        // Opens the paragraph with a click beside its first or last character.
        func open(_ words: String, atEnd: Bool = false) async throws {
            let point = try await javascript(view, """
                const block = [...document.querySelectorAll("#main-content p")].find(p => p.getClientRects().length && p.textContent.includes("\(words)"));
                const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT), texts = [];
                while (walker.nextNode()) if (walker.currentNode.data.trim()) texts.push(walker.currentNode);
                const node = \(atEnd) ? texts.at(-1) : texts[0], at = \(atEnd) ? node.length - 1 : 0;
                const range = document.createRange();
                range.setStart(node, at);
                range.setEnd(node, at + 1);
                const box = range.getBoundingClientRect();
                return [\(atEnd) ? box.right - 2 : box.left + 2, box.top + box.height / 2];
                """) as? [Double]
            guard let point else { throw Failure("Missing \(words)") }
            click(point, in: view, window: window)
            try await wait("\(words) to open") { try await text()?.contains(words.prefix(2)) == true }
        }
        func press(_ code: UInt16, _ characters: String) {
            window.makeFirstResponder(view)
            window.sendEvent(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: [],
                                              timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: window.windowNumber, context: nil,
                                              characters: characters, charactersIgnoringModifiers: characters, isARepeat: false, keyCode: code)!)
        }
        let backspace = { press(51, "\u{7f}") }, delete = { press(117, "\u{F728}") }, home = { press(115, "\u{F729}") }
        func settle(_ label: String) async throws {
            try require(await actions.finishInlineEditing(), "\(label): save and close")
            let saved = try String(contentsOf: source, encoding: .utf8)
            try require(saved == expected, "\(label): saved \(saved.debugDescription)")
        }
        func join(_ first: String, _ gap: String, _ second: String, with middle: String = "") {
            expected = expected.replacingOccurrences(of: first + gap + second, with: first + middle + second)
        }

        // Backspace at the very start, with a letter typed before the joined
        // passage is open: it goes to the seam, and the page above stays put.
        let place = try await top("甲段")
        try await open("接上")
        home()
        backspace()
        press(7, "x")
        try await wait("乙 to join 甲") { try await text() == "甲段结尾。x**乙段**接上。" }
        let moved = try await top("甲段")
        try require(abs((moved ?? 0) - (place ?? 100)) < 1, "the paragraph joined onto moved: \(String(describing: place)) to \(String(describing: moved))")
        join("甲段结尾。", "\n\n", "**乙段**接上。", with: "x")
        try await settle("join after typing")

        // The joined passage opens whole, and Delete at its end goes on.
        try await open("接上", atEnd: true)
        press(119, "\u{F72B}")
        delete()
        try await wait("丙 to join") { try await text() == "甲段结尾。x**乙段**接上。丙段在后。" }
        let caret = try await javascript(view, "document.execCommand('insertText', false, '、'); return true;") as? Bool
        try require(caret == true, "type at the seam")
        try await wait("typing at the seam") { try await text() == "甲段结尾。x**乙段**接上。、丙段在后。" }
        join("接上。", "\n\n", "丙段在后。", with: "、")
        try await settle("Delete at the end")

        // Undo parts them again.
        try await open("丁段")
        home()
        backspace()
        try await wait("丁 to join") { try await text()?.hasSuffix("丙段在后。丁段单独。") == true }
        _ = try await javascript(view, """
            document.activeElement.dispatchEvent(new KeyboardEvent("keydown", { key: "z", code: "KeyZ", keyCode: 90, metaKey: true, bubbles: true, cancelable: true }));
            return null;
            """)
        try await wait("undo") { try await text()?.hasSuffix("丙段在后。\n\n丁段单独。") == true }
        try await settle("undo a join")

        // A paragraph emptied first goes, and the one after joins across it.
        try await open("戊段")
        _ = try await javascript(view, "document.execCommand('selectAll'); document.execCommand('delete'); return null;")
        try await wait("戊 to be empty") { try await text() == "" }
        backspace()
        try await wait("the empty paragraph to go") { try await text()?.hasSuffix("丁段单独。") == true }
        join("丁段单独。", "\n\n戊段清空。", "\n\n己段")
        try await settle("Backspace in an empty paragraph")
        try await open("己段")
        home()
        backspace()
        try await wait("己 to join") { try await text()?.hasSuffix("丁段单独。己段收尾，公式 $x$。") == true }
        join("丁段单独。", "\n\n", "己段")
        try await settle("join across a paragraph that is gone")

        // Nothing but a paragraph is joined, and what stands between stays.
        for words in ["庚段", "壬段"] {
            try await open(words)
            home()
            backspace()
            try await Task.sleep(for: .milliseconds(200))
            let left = try await text()
            try require(left?.hasPrefix(words) == true, "\(words) follows no paragraph: \(String(describing: left))")
            try await settle("\(words) after another block")
        }
        try await open("辛段")
        home()
        backspace()
        try await Task.sleep(for: .milliseconds(400))
        backspace()
        try await Task.sleep(for: .milliseconds(100))
        let kept = try await text()
        try require(kept?.contains("-->辛") == false, "a comment took in the paragraph: \(String(describing: kept))")
        expected = expected.replacingOccurrences(of: "-->\n\n辛段", with: "-->\n辛段")
        try await settle("a comment in between")

        // Return parts a paragraph, and one Backspace takes that back.
        try await open("癸段")
        home()
        press(124, "\u{F703}")
        press(36, "\r")
        try await wait("Return") { try await text() == "癸\n\n段最后。" }
        backspace()
        try await wait("Backspace after Return") { try await text() == "癸段最后。" }
        try await settle("Return and Backspace")

        // A click before the first letter of bold words is at the start too,
        // though it shows their marks.
        try await open("加粗开头")
        backspace()
        try await wait("子 to join") { try await text() == "癸段最后。**子段**加粗开头。" }
        join("癸段最后。", "\n\n", "**子段**加粗开头。")
        try await settle("join bold words")

        // Delete in an emptied paragraph brings up the next one where it was.
        try await open("丑段")
        _ = try await javascript(view, "document.execCommand('selectAll'); document.execCommand('delete'); return null;")
        try await wait("丑 to be empty") { try await text() == "" }
        delete()
        try await wait("寅 to take its place") { try await text() == "寅段接上。" }
        let seen = try await javascript(view, "return document.activeElement.matches('.cm-content') && document.activeElement.getClientRects().length > 0;") as? Bool
        try require(seen == true, "the paragraph that took the place of an empty one is hidden")
        join("丑段清空。", "\n\n", "寅段接上。")
        expected = expected.replacingOccurrences(of: "丑段清空。寅段", with: "寅段")
        try await settle("Delete in an empty paragraph")

        // A paragraph that shows nothing is not joined, and typing goes on.
        try await open("卯段")
        home()
        backspace()
        press(7, "x")
        try await wait("typing after a paragraph that shows nothing") { try await text() == "x卯段在空格后。" }
        expected = expected.replacingOccurrences(of: "卯段在", with: "x卯段在")
        try await settle("a paragraph that shows nothing")

        // A join that was saved and undone leaves each paragraph free.
        try await open("巳段")
        home()
        backspace()
        try await wait("巳 to join") { try await text() == "辰段。巳段。" }
        try await wait("the join to be saved") { try String(contentsOf: source, encoding: .utf8).contains("辰段。巳段。") }
        _ = try await javascript(view, """
            document.activeElement.dispatchEvent(new KeyboardEvent("keydown", { key: "z", code: "KeyZ", keyCode: 90, metaKey: true, bubbles: true, cancelable: true }));
            return null;
            """)
        try await wait("undo after saving") { try await text() == "辰段。\n\n巳段。" }
        try await settle("undo a saved join")
        try await open("午段")
        home()
        backspace()
        try await wait("午 to join 巳") { try await text() == "巳段。午段。" }
        join("巳段。", "\n\n", "午段。")
        try await settle("join after an undone join")
    }

    @MainActor private static var state: () async -> String = { "" }

    @MainActor
    private static func click(_ point: [Double], in view: WKWebView, window: NSWindow) {
        let place = view.convert(NSPoint(x: point[0], y: view.isFlipped ? point[1] : view.bounds.height - point[1]), to: nil)
        for kind in [NSEvent.EventType.leftMouseDown, .leftMouseUp] {
            window.sendEvent(NSEvent.mouseEvent(with: kind, location: place, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                                                windowNumber: window.windowNumber, context: nil, eventNumber: 1, clickCount: 1,
                                                pressure: kind == .leftMouseDown ? 1 : 0)!)
        }
    }

    @MainActor
    private static func javascript(_ view: WKWebView, _ script: String) async throws -> Any? {
        try await view.callAsyncJavaScript(script, arguments: [:], in: nil, contentWorld: ReaderPositionBridge.world)
    }

    @MainActor
    private static func wait(_ label: String, until condition: @MainActor () async throws -> Bool) async throws {
        let deadline = ContinuousClock.now + .seconds(10)
        while try await !condition() {
            guard ContinuousClock.now < deadline else { throw Failure("Timed out waiting for \(label): \(await state())") }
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
