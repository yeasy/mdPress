import AppKit
import SwiftUI
import WebKit

/// Opening a passage in the book reader, and leaving it, moves none of its
/// text: the editor has the page's own line ends, fonts and marks.
@main
struct ReaderInlinePlaceWorkflows {
    private static let passages = [
        "如果修复可以直接随主干发布，或者候选制品在上线前不需要修改，就不必建立发布分支。常见情况有两种。",
        "主干随时可以发布，例如内部 Web 服务，从主干生成 `rc` 制品并部署即可，**无须新建发布分支**，见[官方文档](https://example.com/a/long/address)。",
        "**解冲突**。先手工解决冲突，用 `git add` 标记已解决的文件，再执行 `git cherry-pick --continue`，最后用 `git log -1 --format=%B` 核对来源记录。新版 Git 在 `--continue` 后通常会自动保留这行记录。",
        "1. **先看清修复改了什么**。用 `git show 5be71d0` 查看原修复的差异，分清哪些是修复本身，哪些是主干上的其他改动。如果两边代码相差太大，或修复牵连过多前置改动，就用 `git cherry-pick --abort` 放弃这次拣选，改为在旧版上实现等效修复。",
        "- 限制高权限工作流的示例由 `pull_request_target` 触发，拥有仓库写权限，工作流必须先确认原请求已经合入，绝不检出或执行未受信任的外部代码。",
        "团队把服务部署到Kubernetes集群，用Prometheus采集指标，再由Grafana展示趋势。告警经Alertmanager分派给值班工程师，处理完毕后在Jira补充记录，方便下次Review时查阅，也便于新人了解SLO与Error Budget的由来。",
        // Two marks of punctuation side by side are closed up, and a long path breaks after a slash.
        "**一成不变**（Nothing Changes）：选好版本后不再主动升级（也不修补），遇到必须修补的漏洞（或重大变更）时，才手动迁移到《升级指南》（第二版）。迁移前先核对账本（ledger）、钱包（wallet），再通知各个站点。",
        "站点在欧洲的两次升级都须由合规负责人加签，避开 `sites/site-eu/release/calendar.yaml` 中的冻结时段，每次全站放量完成后至少观察两天，再按 `sites/site-apac/release/deploy.lock.yaml` 的记录继续推进到下一个站点。",
        "Plain English prose keeps its lines as well, with `inline code`, **bold words** and a [link](https://example.com/address) that the page shows without its address, over two lines or more.",
        "## 先修主干再向后移植",
        "![图](p.png)\n\n*图 2-5 同一处入账缺陷*",
        // What the page adds to the Markdown: links to figures and terms, and
        // what notes, tags, formulas and fences draw.
        "必须移植的缺陷不能自行放弃，应交由对应的批准人决定，见图 2-5，再按灰度发布的办法逐步扩大范围，发现问题就立即停下来。[^1]",
        "按 <kbd>Ctrl</kbd> 与 <kbd>C</kbd> 停止运行，此时质量与能量满足 $E = mc^2$，这个公式与文字混排，前后的文字也应当留在原位不动。",
        "- [x] 已经完成的任务，见图 2-5",
        // The text of an alert, below its marker and on the marker's own line.
        "> [!NOTE]\n> 补丁分支只能够接收**已经合入主干**的修复，见图 2-5；从旧版分支直接修改的内容，下一个版本会丢失，读者很容易忽略这一点，所以每次拣选后都要核对来源。",
        "> [!tip] 个人思考\n> 先修主干，再向后移植，顺序反过来就容易漏掉一边。",
        "> [!WARNING] 冻结时段内不要放量，发现问题就立即停下来，再联系值班的工程师。",
        "```go\npackage main\n\nfunc main() {\n\tprintln(\"hello\", 42)\n}\n```",
    ]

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
        guard CommandLine.arguments.count == 2 else { throw Failure("Usage: ReaderInlinePlaceWorkflows ENGINE") }
        let files = FileManager.default
        let root = files.temporaryDirectory.appendingPathComponent("mdpress-place-\(UUID())", isDirectory: true)
        let book = root.appendingPathComponent("Book", isDirectory: true)
        try files.createDirectory(at: book, withIntermediateDirectories: true)
        defer { try? files.removeItem(at: root) }
        let picture = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 40, pixelsHigh: 30, bitsPerSample: 8, samplesPerPixel: 3,
                                       hasAlpha: false, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
        try picture.representation(using: .png, properties: [:])!.write(to: book.appendingPathComponent("p.png"))
        try "# 手册\n\n\(passages.joined(separator: "\n\n"))\n\n结尾。\n\n[^1]: 脚注。\n"
            .write(to: book.appendingPathComponent("README.md"), atomically: true, encoding: .utf8)
        try "# 术语表\n\n## 灰度发布\n\n先让一小部分用户使用新版本。\n"
            .write(to: book.appendingPathComponent("GLOSSARY.md"), atomically: true, encoding: .utf8)

        let engine = DesktopExport(executable: URL(fileURLWithPath: CommandLine.arguments[1]))
        let site = try await engine.makePreview(book: book)
        defer { try? files.removeItem(at: site.deletingLastPathComponent()) }
        var moves: [String] = []
        for width in [620.0, 900, 1300] {
            moves += try await verifyPlaces(site: site, book: book, root: root, width: width)
        }
        guard moves.isEmpty else { throw Failure(moves.joined(separator: "\n")) }
        print("Reader inline place workflows passed")
    }

    @MainActor
    private static func verifyPlaces(site: URL, book: URL, root: URL, width: Double) async throws -> [String] {
        let snapshot = try FolderProjectSnapshot.scan(in: book)
        let edits = ReaderInlineEditSession(root: book, snapshot: snapshot, autosaveEnabled: false,
                                           storage: root.appendingPathComponent("drafts")) { _, _ in }
        let actions = ReaderActions()
        let host = NSHostingView(rootView: LocalBookReader(directory: site, actions: actions, notes: [], inlineEdits: edits))
        let window = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: width, height: 700),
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

        let count = try await javascript(view, #"""
            window.blocks = [...document.querySelectorAll("#main-content [data-mdpress-inline]")]
                .filter(el => el.matches("p, li, span, h2, div") && !el.closest(".footnotes") && !el.querySelector("img, [data-mdpress-inline]") && el.textContent !== "结尾。");
            // The words of a block, and where its runs of text start and end.
            // Safari rounds the box of a character inside a run.
            // How a run is drawn: its color and font, and the line under a link.
            const look = el => {
                const { color, fontFamily, fontWeight, fontStyle } = getComputedStyle(el), link = el.closest("a");
                const line = link ? getComputedStyle(link) : {};
                return [color, fontFamily, fontWeight, fontStyle, line.textDecoration, line.textUnderlineOffset, line.borderBottom].join("; ");
            };
            window.places = block => {
                const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT), range = document.createRange();
                const edges = new Map();
                let text = "";
                while (walker.nextNode()) {
                    const node = walker.currentNode;
                    if (node.parentElement.closest(".header-anchor, button, [aria-hidden], .md-block-label")) continue;
                    const drawn = look(node.parentElement);
                    range.selectNodeContents(node);
                    const boxes = [...range.getClientRects()].filter(box => box.width);
                    if (!boxes.length) continue;
                    if (/^\S/.test(node.data)) edges.set(text.length + " start", [boxes[0].left, boxes[0].top, drawn]);
                    text += node.data.replace(/\s/g, "");
                    if (/\S$/.test(node.data)) edges.set(text.length + " end", [boxes.at(-1).right, boxes.at(-1).top, drawn]);
                }
                return { text, edges };
            };
            window.moved = () => {
                const now = places(block);
                if (now.text !== before.text) return "shows " + now.text;
                let compared = 0;
                const moves = [];
                for (const [at, [x, y, drawn]] of now.edges) {
                    const old = before.edges.get(at);
                    if (!old) continue;
                    compared++;
                    if (drawn !== old[2]) moves.push(`${now.text.substr(Math.max(0, parseInt(at) - 3), 6)} as ${drawn}, not ${old[2]}`);
                    if (Math.abs(x - old[0]) > .5 || Math.abs(y - old[1]) > 1) {
                        moves.push(`${now.text.substr(Math.max(0, parseInt(at) - 3), 6)} by ${(x - old[0]).toFixed(1)}, ${(y - old[1]).toFixed(1)}`);
                    }
                }
                if (!compared) return "nothing to compare";
                if (moves.length) return `${moves.length} of ${compared} runs, ${moves[0]}`;
                return Math.abs(document.querySelector("#main-content").getBoundingClientRect().height - height) > 1.5 ? "the page below" : "";
            };
            await document.fonts.ready;
            return blocks.length;
            """#) as? Int
        try require(count == passages.count, "\(count ?? 0) passages of \(passages.count)")

        var moves: [String] = []
        for index in passages.indices {
            // A word between the marks, not beside one.
            let point = try await javascript(view, """
                window.block = blocks[\(index)];
                block.scrollIntoView({ block: "center", behavior: "instant" });
                window.before = places(block);
                window.height = document.querySelector("#main-content").getBoundingClientRect().height;
                // The eighth character, or the third from the end of a short passage.
                const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT), characters = [];
                while (walker.nextNode()) {
                    if (walker.currentNode.parentElement.closest(".header-anchor, button, [aria-hidden]")) continue;
                    for (let i = 0; i < walker.currentNode.length; i++) {
                        if (walker.currentNode.data[i].trim()) characters.push([walker.currentNode, i]);
                    }
                }
                const [node, offset] = characters[Math.min(7, characters.length - 3)];
                const range = document.createRange();
                range.setStart(node, offset);
                range.setEnd(node, offset + 1);
                const box = range.getBoundingClientRect();
                return [box.left + 4, box.top + box.height / 2];
                """) as? [Double]
            guard let point else { throw Failure("Missing passage \(index)") }
            click(point, in: view, window: window)
            try await wait("passage \(index) to open") {
                guard actions.hasInlineEdit else { return false }
                return (try? await javascript(view, "return !!block.querySelector('.cm-content');")) as? Bool == true
            }
            try await Task.sleep(for: .milliseconds(80))
            let opened = try await javascript(view, "return moved();") as? String
            try require(await actions.finishInlineEditing(), "Close the unchanged passage")
            try await wait("passage \(index) to close") {
                (try? await javascript(view, "return !document.querySelector('.cm-content');")) as? Bool == true
            }
            let left = try await javascript(view, "return moved();") as? String
            if opened != "" || left != "" {
                moves.append("width \(Int(width)), \(passages[index].prefix(12)): opened \(opened ?? "nil"); left \(left ?? "nil")")
            }
        }

        // A click beside a mark opens it: on the first letter of bold words.
        let first = try await javascript(view, """
            window.block = blocks[1];
            block.scrollIntoView({ block: "center", behavior: "instant" });
            const range = document.createRange(), walker = document.createTreeWalker(block.querySelector("strong"), NodeFilter.SHOW_TEXT);
            while (walker.nextNode() && !/\\p{Script=Han}/u.test(walker.currentNode.data));
            const words = walker.currentNode;
            range.setStart(words, 0);
            range.setEnd(words, 1);
            const box = range.getBoundingClientRect();
            return [box.left + 3, box.top + box.height / 2];
            """) as? [Double]
        guard let first else { throw Failure("Missing bold words") }
        click(first, in: view, window: window)
        try await wait("a click on the first bold letter to show its marks") {
            (try? await javascript(view, "return !!block.querySelector('.cm-content')?.innerText.includes('**无须新建发布分支**');")) as? Bool == true
        }
        try require(await actions.finishInlineEditing(), "Close the passage with open marks")

        // A click on a picture enlarges it and opens no editor; Escape goes back.
        let picture = try await javascript(view, """
            const image = document.querySelector("#main-content img");
            image.scrollIntoView({ block: "center", behavior: "instant" });
            const box = image.getBoundingClientRect();
            return [box.left + box.width / 2, box.top + box.height / 2];
            """) as? [Double]
        guard let picture else { throw Failure("Missing picture") }
        click(picture, in: view, window: window)
        try await wait("the picture on its own") {
            (try? await javascript(view, "return !!document.querySelector('.picture-view[open] img')?.naturalWidth;")) as? Bool == true
        }
        try await Task.sleep(for: .milliseconds(100))
        try require(!actions.hasInlineEdit, "A click on a picture opened the editor")
        for kind in [NSEvent.EventType.keyDown, .keyUp] {
            view.window?.makeFirstResponder(view)
            window.sendEvent(NSEvent.keyEvent(with: kind, location: .zero, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                                              windowNumber: window.windowNumber, context: nil, characters: "\u{1b}",
                                              charactersIgnoringModifiers: "\u{1b}", isARepeat: false, keyCode: 53)!)
        }
        try await wait("Escape to close the picture") {
            (try? await javascript(view, "return !document.querySelector('.picture-view[open]');")) as? Bool == true
        }
        return moves
    }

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
    private static func wait(_ label: String, until condition: @MainActor () async -> Bool) async throws {
        let deadline = ContinuousClock.now + .seconds(15)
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
