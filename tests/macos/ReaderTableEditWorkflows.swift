import AppKit
import SwiftUI
import WebKit

/// A table of the book reader is edited where it stands: a click opens one
/// cell and moves nothing, keys walk through the cells, one undo history
/// covers the table, and only the rows that changed are written.
@main
struct ReaderTableEditWorkflows {
    private static let table = """
        | 类型 | 说明 | 数量 |
        | :--- | --- | ---: |
        | **发布**分支 | 从主干建立，见[官方文档](https://example.com/a)与 `git tag` 命令。 | 12 |
        | 热修 | 第一行<br>第二行 |  |
        | 命令 | `a \\| b` 与 a \\| b | 7 |
        | 长 | 必须移植的缺陷不能自行放弃应交由对应的批准人决定再按灰度的办法逐步扩大范围发现问题就立即停下来 | 0 |
        """
    private static let chapter = "# 手册\n\n开头一段。\n\n\(table)\n\n结尾一段。\n"

    @MainActor
    static func main() {
        // With a mouse, scroll bars take up room, and one that shows for a moment moves the text.
        UserDefaults.standard.setVolatileDomain(["AppleShowScrollBars": "Always"], forName: UserDefaults.argumentDomain)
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
        guard CommandLine.arguments.count == 2 else { throw Failure("Usage: ReaderTableEditWorkflows ENGINE") }
        try require(NSScroller.preferredScrollerStyle == .legacy, "scroll bars that take up room")
        let files = FileManager.default
        let root = files.temporaryDirectory.appendingPathComponent("mdpress-table-\(UUID())", isDirectory: true)
        let book = root.appendingPathComponent("Book", isDirectory: true)
        try files.createDirectory(at: book, withIntermediateDirectories: true)
        defer { try? files.removeItem(at: root) }
        let file = book.appendingPathComponent("README.md")
        try chapter.write(to: file, atomically: true, encoding: .utf8)

        let engine = DesktopExport(executable: URL(fileURLWithPath: CommandLine.arguments[1]))
        let site = try await engine.makePreview(book: book)
        defer { try? files.removeItem(at: site.deletingLastPathComponent()) }
        for width in [560.0, 1000] {
            try await verifyPlaces(Reader(site: site, book: book, drafts: root.appendingPathComponent("places\(Int(width))"), width: width))
        }
        try await verifyEditing(Reader(site: site, book: book, drafts: root.appendingPathComponent("drafts"), width: 900), file: file)
        print("Reader table edit workflows passed")
    }

    /// Opening any cell, and leaving it, moves no text.
    @MainActor
    private static func verifyPlaces(_ reader: Reader) async throws {
        defer { reader.close() }
        try await reader.load()
        // Measure the first layout before a ResizeObserver can correct it.
        _ = try await reader.javascript(#"""
            const opened = new MutationObserver(() => {
                opened.disconnect();
                window.firstMove = moved();
            });
            opened.observe(shown().parentElement, { childList: true });
            return null;
            """#)
        for row in 0..<5 {
            for column in 0..<3 {
                let cell = "cell \(row), \(column) at \(Int(reader.window.frame.width))"
                _ = try await reader.javascript("window.before = places(); return null;")
                try await reader.click(row, column)
                try await reader.wait("\(cell) to open") { try await reader.caret()?.starts(with: "\(row),\(column) ") == true }
                try await Task.sleep(for: .milliseconds(60))
                let moved = try await reader.javascript("return firstMove || moved();") as? String
                try require(moved == "", "\(cell): \(moved ?? "nil")")
            }
        }
        try require(await reader.actions.finishInlineEditing(), "close the unchanged table")
        try await reader.wait("the table to close") {
            try await reader.javascript("return !document.querySelector('.cm-content, .mdpress-table-tools');") as? Bool == true
        }
        let moved = try await reader.javascript("return moved();") as? String
        try require(moved == "", "left: \(moved ?? "nil")")
    }

    @MainActor
    private static func verifyEditing(_ reader: Reader, file: URL) async throws {
        defer { reader.close() }
        try await reader.load()
        // A click in an empty cell has no text to aim at.
        try await reader.click(2, 2)
        try await reader.wait("the empty cell") { try await reader.caret()?.starts(with: "2,2 ") == true }
        try reader.type("3")
        try await reader.key("\t", 48)
        try await reader.expect("3,0 命令", "Tab goes to the next row")
        try await reader.key("\r", 36)
        try await reader.expect("4,0 长", "Return goes down the column")

        // An input method composes in a cell, then the next one opens.
        guard let client = reader.view as? any NSTextInputClient else { throw Failure("Missing text input") }
        let none = NSRange(location: NSNotFound, length: 0)
        for part in ["z", "zh", "zhong"] {
            client.setMarkedText(part, selectedRange: NSRange(location: part.count, length: 0), replacementRange: none)
            try await Task.sleep(for: .milliseconds(60))
        }
        try await reader.expect("4,0 长zhong", "the composition stays in its cell")
        client.insertText("中", replacementRange: none)
        try await reader.expect("4,0 长中", "the composition ends")
        try await reader.click(1, 2)
        try await reader.expect("1,2 12", "another cell opens")
        let held = try await reader.value()
        try require(held == table.replacingOccurrences(of: "第二行 |  |", with: "第二行 | 3 |").replacingOccurrences(of: "| 长 |", with: "| 长中 |"),
                    "only the changed cells: \(held)")

        // Undo goes back through the cells.
        try reader.command("z", 6)
        try await reader.wait("undo") { try await !reader.value().contains("长中") }
        try await reader.expect("4,0 长", "undo opens the cell it changed")

        // With autosave, leaving the table saves it, but its menu is part of it.
        let menu = try await reader.javascript(#"""
            const { hasFocus } = document, next = () => new Promise(resolve => setTimeout(resolve, 80));
            document.hasFocus = () => true;
            window.__mdpressInlineAutosave(true);
            document.querySelector(".mdpress-table-row").click();
            await next();
            const items = document.querySelectorAll(".mdpress-table-menu button").length;
            document.activeElement.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
            await next();
            window.__mdpressInlineAutosave(false);
            document.hasFocus = hasFocus;
            return items > 3 && !!window.__mdpressInlineSnapshot() && document.activeElement.matches(".cm-content");
            """#) as? Bool
        try require(menu == true, "the row menu keeps the table open")

        // Tab in the last cell adds a row.
        try await reader.click(4, 2)
        try await reader.key("\t", 48)
        try await reader.expect("5,0 ", "a new row")
        try reader.type("新行")
        let grown = try await reader.value()
        try require(grown.hasSuffix("| 0 |\n| 新行 |  |  |"), "the new row: \(grown.suffix(60))")

        try reader.command("\r", 36)
        try await reader.wait("the table to be saved") { !reader.actions.hasInlineEdit }
        let written = try String(contentsOf: file, encoding: .utf8)
        try require(written == chapter.replacingOccurrences(of: table, with: grown), "the file: \(written)")
    }

    @MainActor
    private final class Reader {
        let actions = ReaderActions()
        let window: NSWindow
        var view: WKWebView { actions.webView! }

        init(site: URL, book: URL, drafts: URL, width: Double) throws {
            let snapshot = try FolderProjectSnapshot.scan(in: book)
            let edits = ReaderInlineEditSession(root: book, snapshot: snapshot,
                                               autosaveEnabled: false, storage: drafts) { _, _ in }
            window = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: width, height: 760),
                              styleMask: .borderless, backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = NSHostingView(rootView: LocalBookReader(directory: site, actions: actions, notes: [], inlineEdits: edits))
            window.contentView?.layoutSubtreeIfNeeded()
            window.orderBack(nil)
        }

        func close() {
            window.orderOut(nil)
            window.contentView = nil
            window.close()
        }

        func load() async throws {
            try await wait("the book reader") {
                guard let view = self.actions.webView, !view.isLoading else { return false }
                return (try? await self.javascript("return !!window.__mdpressCapturePosition?.() && document.readyState === 'complete';")) as? Bool == true
            }
            let bundle = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
                .deletingLastPathComponent().appendingPathComponent("desktop/macos/live-preview/editor.bundle.js")
            guard let script = ReaderInlineEditBridge.editorScript(at: bundle) else { throw Failure("Missing Live Preview bundle") }
            _ = try await javascript(script.source + "\nreturn null;")
            _ = try await javascript(#"""
                await document.fonts.ready;
                window.shown = () => [...document.querySelectorAll("#main-content table")].find(table => table.checkVisibility?.() ?? table.offsetParent);
                window.places = () => {
                    const walker = document.createTreeWalker(document.querySelector("#main-content"), NodeFilter.SHOW_TEXT);
                    const range = document.createRange(), found = [];
                    while (walker.nextNode()) {
                        const node = walker.currentNode;
                        if (node.parentElement.closest(".header-anchor, button, [aria-hidden]")) continue;
                        for (let i = 0; i < node.length; i++) {
                            range.setStart(node, i);
                            range.setEnd(node, i + 1);
                            const box = range.getBoundingClientRect();
                            if (box.width && node.data[i].trim()) found.push([node.data[i], box.left + scrollX, box.top + scrollY]);
                        }
                    }
                    return found;
                };
                window.moved = () => {
                    const now = places();
                    const text = list => list.map(([letter]) => letter).join("");
                    if (text(now) !== text(before)) return "shows " + text(now);
                    const at = now.findIndex(([, x, y], i) => Math.abs(x - before[i][1]) > 1 || Math.abs(y - before[i][2]) > 1);
                    if (at < 0) return "";
                    return `${text(now.slice(at, at + 8))} by ${(now[at][1] - before[at][1]).toFixed(1)}, ${(now[at][2] - before[at][2]).toFixed(1)}`;
                };
                return null;
                """#)
        }

        /// Clicks the second character of a cell, or the middle of an empty one.
        func click(_ row: Int, _ column: Int) async throws {
            guard let point = try await javascript("""
                const cell = shown().rows[\(row)].cells[\(column)];
                cell.scrollIntoView({ block: "nearest", behavior: "instant" });
                const walker = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT);
                while (walker.nextNode() && !walker.currentNode.data.trim());
                const range = document.createRange(), node = walker.currentNode;
                const text = node.nodeType === Node.TEXT_NODE && node.data.trim();
                if (text) { range.setStart(node, Math.min(1, node.length - 1)); range.setEnd(node, Math.min(2, node.length)); }
                const box = (text ? range : cell).getBoundingClientRect();
                return [text ? box.right - 2 : box.left + box.width / 2, box.top + box.height / 2];
                """) as? [Double] else { throw Failure("Missing cell \(row), \(column)") }
            let place = view.convert(NSPoint(x: point[0], y: view.isFlipped ? point[1] : view.bounds.height - point[1]), to: nil)
            for kind in [NSEvent.EventType.leftMouseDown, .leftMouseUp] {
                window.sendEvent(NSEvent.mouseEvent(with: kind, location: place, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                                                    windowNumber: window.windowNumber, context: nil, eventNumber: 1, clickCount: 1,
                                                    pressure: kind == .leftMouseDown ? 1 : 0)!)
            }
        }

        func type(_ text: String) throws {
            guard let client = view as? any NSTextInputClient else { throw Failure("Missing text input") }
            client.insertText(text, replacementRange: NSRange(location: NSNotFound, length: 0))
        }

        func key(_ characters: String, _ code: UInt16) async throws {
            try await Task.sleep(for: .milliseconds(50))
            for kind in [NSEvent.EventType.keyDown, .keyUp] {
                window.makeFirstResponder(view)
                let event = NSEvent.keyEvent(with: kind, location: .zero, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                                             windowNumber: window.windowNumber, context: nil, characters: characters,
                                             charactersIgnoringModifiers: characters, isARepeat: false, keyCode: code)!
                if kind == .keyDown { view.keyDown(with: event) } else { view.keyUp(with: event) }
            }
        }

        func command(_ letter: String, _ code: UInt16) throws {
            window.makeFirstResponder(view)
            let event = NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: .command, timestamp: ProcessInfo.processInfo.systemUptime,
                                         windowNumber: window.windowNumber, context: nil, characters: letter,
                                         charactersIgnoringModifiers: letter, isARepeat: false, keyCode: code)!
            guard view.performKeyEquivalent(with: event) else { throw Failure("Command-\(letter) does not reach the page") }
        }

        /// The row, column and text of the cell with the caret.
        func caret() async throws -> String? {
            try await javascript("""
                const content = shown()?.querySelector(".cm-content[contenteditable='true']"), cell = content?.closest("td, th");
                return cell ? `${cell.parentElement.rowIndex},${cell.cellIndex} ${content.innerText.trim()}` : null;
                """) as? String
        }

        func value() async throws -> String {
            try await Task.sleep(for: .milliseconds(80))
            return try await javascript("return window.__mdpressInlineSnapshot().value;") as? String ?? ""
        }

        func expect(_ caret: String, _ label: String) async throws {
            var now: String?
            for _ in 0..<150 {
                now = try await self.caret()
                if now?.trimmingCharacters(in: .whitespaces) == caret.trimmingCharacters(in: .whitespaces) { return }
                try await Task.sleep(for: .milliseconds(20))
            }
            throw Failure("\(label): \(now ?? "no caret"), not \(caret)")
        }

        func javascript(_ script: String) async throws -> Any? {
            try await view.callAsyncJavaScript(script, arguments: [:], in: nil, contentWorld: ReaderPositionBridge.world)
        }

        func wait(_ label: String, until condition: @MainActor () async throws -> Bool) async throws {
            let deadline = ContinuousClock.now + .seconds(10)
            while !(try await condition()) {
                guard ContinuousClock.now < deadline else { throw Failure("Timed out waiting for \(label)") }
                try await Task.sleep(for: .milliseconds(10))
            }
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
