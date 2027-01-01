import AppKit
import CryptoKit
import Foundation
import WebKit

@main
struct ReaderInlineEditWorkflows {
    @MainActor
    static func main() async throws {
        NSApplication.shared.setActivationPolicy(.prohibited)
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        let root = directory.appendingPathComponent("project")
        let storage = directory.appendingPathComponent("drafts")
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: directory) }
        try verifyUntitledSave(in: directory)
        let chapter = "chapter.md"
        let file = root.appendingPathComponent(chapter)
        let source = "# 第一章 🚀\n\nRepeat this.\n\nRepeat this.\n\n**Bold words** and [site](https://example.com).\n"
        func encoded(_ text: String) -> Data {
            Data([0xEF, 0xBB, 0xBF]) + Data(text.replacingOccurrences(of: "\n", with: "\r\n").utf8)
        }
        try encoded(source).write(to: file)
        let snapshot = try FolderProjectSnapshot.scan(in: root)
        let recovery = MarkdownDraftRecovery(root: root, storage: storage)
        var saved: [String] = []
        var latestSavedRevision: ReaderSourceMonitor.Revision?
        var detectedDiskChanges: [String] = []
        var keptDrafts: [String] = []
        var finishes = 0
        let session = ReaderInlineEditSession(root: root, snapshot: snapshot, autosaveEnabled: true, storage: storage,
                                              didDetectDiskChange: { detectedDiskChanges.append($0) },
                                              didKeepDraft: { keptDrafts.append($0) },
                                              didFinish: { finishes += 1 }) { file, revision in
            saved.append(file)
            latestSavedRevision = revision
        }
        let revision = SHA256.hash(data: Data(source.utf8)).map { String(format: "%02x", $0) }.joined()
        func request(_ original: String, options: NSString.CompareOptions = []) -> ReaderInlineEditRequest {
            let range = (source as NSString).range(of: original, options: options)
            require(range.location != NSNotFound, "fixture source range")
            return ReaderInlineEditRequest([
                "token": UUID().uuidString, "source": chapter,
                "marker": "\(revision):\(range.location):\(range.length)",
            ])!
        }

        let second = request("Repeat this.", options: .backwards)
        try require(session.begin(second) == "Repeat this.", "begin on the second matching block")
        let punctuation = "编辑过的普通文字 (A/B) - one, two: done!"
        try session.update(punctuation, token: second.token)
        try session.save()
        try session.close(keepingDraft: false)
        let afterSecond = source.replacingOccurrences(of: "\n\nRepeat this.\n\n**", with: "\n\n\(punctuation)\n\n**")
        try require(Data(contentsOf: file) == encoded(afterSecond), "precisely replace the second match and preserve BOM and CRLF")
        require(latestSavedRevision != nil && latestSavedRevision == ReaderSourceMonitor.Revision.read(at: file),
                "identify the exact revision written by the inline editor")

        let first = request("Repeat this.")
        _ = try session.begin(first)
        let list = "1. Keep [this](https://example.org) as a **list**.\n2. Next item."
        try session.update(list, token: first.token)
        try session.save()
        try session.close(keepingDraft: false)
        let afterFirst = afterSecond.replacingOccurrences(of: "Repeat this.", with: list)
        try require(Data(contentsOf: file) == encoded(afterFirst), "save Markdown syntax and newlines unchanged")

        let rich = request("**Bold words** and [site](https://example.com).")
        try require(session.begin(rich) == "**Bold words** and [site](https://example.com).",
                    "open the complete Markdown block even after preceding ranges shift")
        let changed = "_新的强调_ and [new site](https://example.org)."
        try session.update(changed, token: rich.token)
        try session.save()
        try session.close(keepingDraft: false)
        let afterRich = afterFirst.replacingOccurrences(of: "**Bold words** and [site](https://example.com).", with: changed)
        try require(Data(contentsOf: file) == encoded(afterRich), "write the edited syntax")
        require(saved == [chapter, chapter, chapter] && finishes == 3, "report disk writes and closed editors")

        let replay = request("**Bold words** and [site](https://example.com).")
        try require(session.begin(replay) == changed, "return saved source while the preview is still rendering")
        try session.update("A change to undo", token: replay.token)
        try session.protectDraft()
        try session.update(changed, token: replay.token)
        try session.close(keepingDraft: true)
        require(keptDrafts.isEmpty && !recovery.hasOwnDraft(chapter), "source mode must not bring an undone passage back")
        _ = try session.begin(replay)
        try session.update("**草稿仍在**", token: replay.token)
        try encoded(afterRich + "External change\n").write(to: file, options: .atomic)
        do {
            try session.save()
            fatalError("external edits must stop automatic save")
        } catch ReaderInlineEditSession.Issue.changed { }
        try require(Data(contentsOf: file) == encoded(afterRich + "External change\n"), "leave the external edit on disk")
        require(detectedDiskChanges == [chapter], "invalidate the preview after detecting a change outside the app")
        require(recovery.load(chapter)?.liveText.contains("**草稿仍在**") == true, "keep the unsaved draft for explicit recovery")
        try session.close(keepingDraft: true)
        require(keptDrafts == [chapter], "only a kept unsaved edit joins the project's drafts")
        do {
            _ = try session.begin(first)
            fatalError("an existing source draft must stop a new inline editor")
        } catch ReaderInlineEditSession.Issue.existingDraft { }
        try verifySharedSource(in: directory.appendingPathComponent("shared-project"), storage: storage)
        try await verifyInlineLayout(in: directory.appendingPathComponent("margin-project"))
        try await verifyTableEditing()
        print("Reader inline edit workflows passed")
    }

    private static func verifyUntitledSave(in directory: URL) throws {
        var draft = MarkdownDraft()
        require(!draft.isDirty, "an empty untitled draft closes without prompting")
        let content = "# 随手记\n\n**Markdown** 🚀\n"
        draft.text = content
        require(draft.isDirty, "typing in an untitled draft requires a close prompt")
        let destination = directory.appendingPathComponent("first-save.md")
        try draft.saveNew(to: destination)
        try require(Data(contentsOf: destination) == Data(content.utf8), "first save writes exact UTF-8 Markdown")
        require(!draft.isDirty, "saving records the draft's baseline")

        var other = MarkdownDraft()
        other.text = "This draft must survive a failed save."
        do {
            try other.saveNew(to: destination)
            fatalError("first save must not replace an existing file")
        } catch let error as CocoaError where error.code == .fileWriteFileExists { }
        try require(other.isDirty && Data(contentsOf: destination) == Data(content.utf8),
                    "a name collision preserves both texts")
    }

    @MainActor
    private static func verifySharedSource(in root: URL, storage: URL) throws {
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        let chapter = "chapter.md"
        let file = root.appendingPathComponent(chapter)
        let source = "Original passage"
        let original = Data(source.utf8)
        try original.write(to: file)
        let snapshot = try FolderProjectSnapshot.scan(in: root)
        let leftOwner = MarkdownDraftRecovery.Owner()
        let rightOwner = MarkdownDraftRecovery.Owner()
        let leftRecovery = MarkdownDraftRecovery(root: root, storage: storage, owner: leftOwner)
        let rightRecovery = MarkdownDraftRecovery(root: root, storage: storage, owner: rightOwner)
        var reloads: [String] = []
        let left = ReaderInlineEditSession(root: root, snapshot: snapshot, autosaveEnabled: true, storage: storage,
                                         recoveryOwner: leftOwner, didRequestReload: { reloads.append($0) }, didSave: { _, _ in })
        let right = ReaderInlineEditSession(root: root, snapshot: snapshot, autosaveEnabled: true, storage: storage,
                                           recoveryOwner: rightOwner, didSave: { _, _ in })
        let revision = SHA256.hash(data: original).map { String(format: "%02x", $0) }.joined()
        func request() -> ReaderInlineEditRequest {
            ReaderInlineEditRequest([
                "token": UUID().uuidString, "source": chapter, "marker": "\(revision):0:\(source.utf16.count)",
            ])!
        }

        _ = try left.begin(request())
        try Data("First disk edit".utf8).write(to: file, options: .atomic)
        try require(left.sourceDidChange(chapter) == .reload, "reload a clean inline pane on shared-source saves")
        require(reloads.isEmpty && left.token != nil, "let the pane keep the editor until a reload is requested")
        try left.close(keepingDraft: false, reloading: true)
        require(reloads == [chapter], "refresh the requested source when a reader reload is selected")
        try original.write(to: file, options: .atomic)

        let leftRequest = request(), rightRequest = request()
        _ = try left.begin(leftRequest)
        try left.update("Left draft", token: leftRequest.token)
        try left.protectDraft()
        _ = try right.begin(rightRequest)
        try right.update("Right draft", token: rightRequest.token)
        try right.protectDraft()
        require(leftRecovery.load(chapter)?.text == "Left draft", "isolate the left inline recovery draft")
        require(rightRecovery.load(chapter)?.text == "Right draft", "isolate the right inline recovery draft")

        try right.save()
        try right.close(keepingDraft: false)
        try require(left.sourceDidChange(chapter) == .conflict, "show a conflict immediately for a dirty inline pane")
        require(leftRecovery.load(chapter)?.text == "Left draft", "keep the second pane's draft after a save")
        do {
            try left.save()
            fatalError("normal save must wait for an explicit conflict decision")
        } catch ReaderInlineEditSession.Issue.changed { }
        let firstCompared = left.comparedDiskRevision!
        try Data("Another disk version".utf8).write(to: file, options: .atomic)
        do {
            try left.save(overwriting: firstCompared)
            fatalError("a confirmed overwrite must compare against the exact revision it reviewed")
        } catch ReaderInlineEditSession.Issue.changed { }
        try require(String(contentsOf: file, encoding: .utf8) == "Another disk version", "leave newer disk bytes intact")
        require(left.hasPending && leftRecovery.load(chapter)?.text == "Left draft", "retain the draft after a stale overwrite")
        try left.save(overwriting: left.comparedDiskRevision!)
        try left.close(keepingDraft: false)
        try require(String(contentsOf: file, encoding: .utf8) == "Left draft", "write the confirmed draft to the original")
    }

    /// A table opens as its source in the table's place and keeps that place
    /// once saved, so the page doesn't jump on either side of an edit.
    @MainActor
    private static func verifyTableEditing() async throws {
        let configuration = WKWebViewConfiguration()
        let inlineMessages = InlineMessages()
        configuration.userContentController.add(inlineMessages, contentWorld: ReaderPositionBridge.world,
                                                name: ReaderPositionBridge.messageName)
        configuration.userContentController.addUserScript(ReaderInlineEditBridge.script)
        configuration.userContentController.addUserScript(ReaderPositionBridge.script)
        let view = WKWebView(frame: NSRect(x: 0, y: 0, width: 640, height: 480), configuration: configuration)
        let window = NSWindow(contentRect: view.frame, styleMask: .borderless, backing: .buffered, defer: false)
        window.contentView = view
        window.setFrameOrigin(NSPoint(x: -2000, y: -2000))
        window.orderBack(nil)
        defer {
            window.orderOut(nil)
            window.contentView = nil
        }
        view.loadHTMLString("""
            <main id="main-content" style="width: 440px; margin: 0 auto; font: 16px/1.6 Georgia, serif">
            <article hidden data-reader-source="chapter.md" data-reader-chapter="chapter.md"></article>
            <table data-mdpress-inline="t"><thead><tr><th>Name</th><th>Value</th></tr></thead>
            <tbody><tr><td>alpha</td><td>1</td></tr><tr><td>beta</td><td>2</td></tr>
            <tr><td>gamma</td><td>3</td></tr><tr><td>delta</td><td>4</td></tr></tbody></table>
            <p id="following">The next paragraph stays in place.</p></main>
            """, baseURL: nil)
        for _ in 0..<120 {
            if !view.isLoading && view.url != nil { break }
            try await Task.sleep(for: .milliseconds(50))
        }
        let result: Any? = try await view.callAsyncJavaScript(#"""
            const table = document.querySelector("table");
            const following = document.querySelector("#following");
            const originalTop = following.getBoundingClientRect().top;
            const markdown = "| Name | Value |\n| --- | --- |\n| alpha | 1 |\n| beta | 2 |\n| gamma | 3 |\n| delta | 4 |";
            window.__mdpressCapturePosition = () => ({});
            window.__mdpressConfigureInline(labels);
            const cell = table.querySelector("td");
            window.__mdpressInlineChoose(table, cell.firstChild, {source: "chapter.md"}, 0, null);
            if (!window.__mdpressOpenInline("edit-1", markdown)) return "table not editable";
            const text = document.querySelector("textarea.mdpress-inline-table");
            if (!text) return "missing table source";
            if (getComputedStyle(text).whiteSpace !== "pre") return "table rows wrap";
            if (following.getBoundingClientRect().top < originalTop - 1) return "opening moved the page up";
            const editingTop = following.getBoundingClientRect().top;
            text.value = markdown.replace("alpha", "alpha one");
            window.__mdpressInlineUpdate("edit-1", "", false, true, false, false, false, true);
            if (!text.isConnected || !text.readOnly) return "saved table source left the page";
            if (following.getBoundingClientRect().top !== editingTop) return "saving moved the page";
            return "ok";
            """#, arguments: ["labels": ReaderInlineEditBridge.labels], in: nil, contentWorld: ReaderPositionBridge.world)
        require(result as? String == "ok", "table editing: \(result ?? "nil")")
    }

    @MainActor
    private static func verifyInlineLayout(in marginProject: URL) async throws {
        let configuration = WKWebViewConfiguration()
        let inlineMessages = InlineMessages()
        configuration.userContentController.add(inlineMessages, contentWorld: ReaderPositionBridge.world,
                                                name: ReaderPositionBridge.messageName)
        let editorURL = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("desktop/macos/live-preview/editor.bundle.js")
        guard let editor = ReaderInlineEditBridge.editorScript(at: editorURL) else { fatalError("Missing Live Preview bundle") }
        configuration.userContentController.addUserScript(editor)
        configuration.userContentController.addUserScript(ReaderInlineEditBridge.script)
        configuration.userContentController.addUserScript(ReaderPositionBridge.script)
        let view = WKWebView(frame: NSRect(x: 0, y: 0, width: 640, height: 480), configuration: configuration)
        let window = NSWindow(contentRect: view.frame, styleMask: .borderless, backing: .buffered, defer: false)
        window.contentView = view
        window.setFrameOrigin(NSPoint(x: -2000, y: -2000))
        window.orderBack(nil)
        defer {
            window.orderOut(nil)
            window.contentView = nil
        }
        view.loadHTMLString("""
            <div class="main-body" style="margin: 0">
            <main id="main-content" style="width: 440px; padding: 24px 40px; margin: 0 auto; font: 21px/2 Georgia, serif">
            <article hidden data-reader-source="chapter.md" data-reader-chapter="chapter.md"></article>
            <p data-mdpress-inline="test">文字 🚀 <strong>Tokenizer</strong>
            and <a href="#following">a link</a>.</p>
            <p id="following">The next paragraph stays in place.</p></main></div>
            """, baseURL: nil)
        for _ in 0..<120 {
            if !view.isLoading && view.url != nil { break }
            try await Task.sleep(for: .milliseconds(50))
        }
        var labels = ReaderInlineEditBridge.labels
        labels["autosave"] = true
        let result: Any? = try await view.callAsyncJavaScript(#"""
            const block = document.querySelector("[data-mdpress-inline]");
            const next = document.querySelector("strong");
            const original = block.innerHTML;
            const markdown = "文字 🚀 **Tokenizer**\nand [a link](#following).";
            const following = document.querySelector("#following");
            const originalTop = following.getBoundingClientRect().top;
            const originalFont = getComputedStyle(block).font;
            window.__mdpressCapturePosition = () => ({});
            window.__mdpressConfigureInline(labels);
            window.__mdpressInlineChoose(block, next.firstChild, {source: "chapter.md"}, 3, null);
            if (!window.__mdpressOpenInline("edit-1", markdown)) return "missing focus fixture";
            const focusField = document.activeElement;
            const hasFocus = document.hasFocus;
            const nextFrame = window.requestAnimationFrame;
            try {
                window.requestAnimationFrame = callback => { callback(0); return 0; };
                document.hasFocus = () => false;
                focusField.dispatchEvent(new FocusEvent("blur"));
                document.hasFocus = () => true;
                focusField.dispatchEvent(new FocusEvent("blur", {relatedTarget: following}));
            } finally {
                document.hasFocus = hasFocus;
                window.requestAnimationFrame = nextFrame;
            }
            window.__mdpressInlineUpdate("edit-1", "", false, true);
            window.__mdpressInlineChoose(block, next.firstChild, {source: "chapter.md"}, 3, null);
            if (!window.__mdpressOpenInline("edit-2", markdown)) return "not editable";
            const field = document.activeElement;
            if (!field.matches(".cm-content[contenteditable=true]")) return "missing continuous editor";
            const selection = getSelection();
            const caret = document.createRange();
            caret.selectNodeContents(field);
            caret.setEnd(selection.anchorNode, selection.anchorOffset);
            if (!caret.toString().endsWith("Tok")) return "wrong caret";
            // Marks stay folded inside the word they surround, so the text keeps its place.
            if (!field.textContent.includes("Tokenizer") || /\*\*|#following/.test(field.textContent)) return "nonlocal syntax: " + field.textContent;
            if (window.__mdpressInlineSnapshot().value !== markdown) return "missing raw Markdown";
            if (getComputedStyle(field).font !== originalFont || getComputedStyle(field).paddingLeft !== "0px" ||
                getComputedStyle(field).outlineStyle !== "none" || following.getBoundingClientRect().top !== originalTop) return "changed reading layout";
            const tools = document.querySelector(".mdpress-inline-controls");
            if (getComputedStyle(tools).display !== "none") return "visible toolbar during autosave";
            const plainEnter = new KeyboardEvent("keydown", {key: "Enter", bubbles: true, cancelable: true});
            field.dispatchEvent(plainEnter);
            // Return leaves the blank line a new Markdown paragraph needs.
            if (window.__mdpressInlineSnapshot().value.split("\n").length !== markdown.split("\n").length + 2 ||
                !window.__mdpressInlineSnapshot().value.includes("Tok\n\n")) return "Return did not start a new paragraph";
            const commandEnter = new KeyboardEvent("keydown", {key: "Enter", metaKey: true, cancelable: true});
            if (field.dispatchEvent(commandEnter)) return "Command-Return did not finish editing";
            field.dispatchEvent(new CompositionEvent("compositionstart"));
            // An input method marks its own keys as part of the composition.
            const composingEnter = new KeyboardEvent("keydown", {key: "Enter", metaKey: true, cancelable: true, isComposing: true});
            if (!field.dispatchEvent(composingEnter) || !window.__mdpressInlineSnapshot().composing) return "IME interrupted";
            const editingTop = following.getBoundingClientRect().top;
            window.__mdpressInlineUpdate("edit-2", "Conflict", true, false);
            if (tools.hidden || !tools.textContent.includes("Conflict")) return "hidden error";
            const toolbarBounds = tools.getBoundingClientRect();
            if (toolbarBounds.top < 0 || toolbarBounds.bottom > innerHeight ||
                toolbarBounds.left < 0 || toolbarBounds.right > innerWidth) return "toolbar outside viewport";
            if (following.getBoundingClientRect().top !== editingTop) return "error moved following paragraph";
            if (document.activeElement !== field) return "error stole focus";
            window.__mdpressInlineUpdate("edit-2", "Conflict", true, false, true, false);
            const reload = [...tools.querySelectorAll("button")].find(button => button.textContent === labels.reloadConfirm);
            const overwrite = [...tools.querySelectorAll("button")].find(button => button.textContent === labels.overwrite);
            if (!reload || reload.hidden || !overwrite || overwrite.hidden || !overwrite.disabled ||
                !tools.querySelector("button").hidden) return "wrong conflict actions";
            window.__mdpressInlineUpdate("edit-2", "Conflict", true, false, true, true);
            if (overwrite.disabled || following.getBoundingClientRect().top !== editingTop) return "overwrite is not ready";
            window.__mdpressInlineUpdate("edit-2", "External edit", true, false, false, false, true);
            if (reload.hidden || reload.textContent !== labels.reload || !overwrite.hidden || document.activeElement !== field ||
                following.getBoundingClientRect().top !== editingTop) return "external edit disturbed the clean editor";
            window.__mdpressInlineUpdate("edit-2", "", false, false);
            window.__mdpressInlineAutosave(false);
            if (tools.hidden) return "missing manual save";
            if (following.getBoundingClientRect().top !== editingTop) return "save actions moved following paragraph";
            window.__mdpressInlineUpdate("edit-2", "", false, true);
            if (tools.isConnected || following.getBoundingClientRect().top !== originalTop) return "toolbar remained after editing";
            if (block.innerHTML !== original || next.textContent !== "Tokenizer") return "damaged markup";
            window.__mdpressConfigureInline(sample);
            if (document.querySelector("#mdpress-inline-notice")) return "sample prompt appeared before a click";
            window.__mdpressInlineChoose(block, block.firstChild, {source: "chapter.md"}, 3, null);
            const notice = document.querySelector("#mdpress-inline-notice");
            if (!notice?.textContent.includes(sample.open)) return "sample copy prompt is missing";
            if (window.__mdpressOpenInline("edit-3", markdown) || document.querySelector("[contenteditable], textarea")) return "sample is editable";
            if (following.getBoundingClientRect().top !== originalTop) return "sample copy prompt moved the page";
            notice.querySelector("button").click();
            return document.querySelector("#mdpress-inline-notice") ? "sample prompt remained open" : "OK";
            """#, arguments: ["labels": labels, "sample": ReaderInlineEditBridge.sampleLabels], in: nil,
            contentWorld: ReaderPositionBridge.world)
        require(result as? String == "OK", "inline layout: " + String(describing: result))
        require(inlineMessages.finished.filter { $0 == "edit-1" }.count == 1,
                "native focus changes preserve the draft and in-page focus changes finish editing")

        try FileManager.default.createDirectory(at: marginProject, withIntermediateDirectories: true)
        let chapter = marginProject.appendingPathComponent("chapter.md")
        let original = Data("original".utf8)
        let revision = SHA256.hash(data: original).map { String(format: "%02x", $0) }.joined()
        let margins = [("left", 80.0), ("right", 560.0), ("outer left", 35.0), ("outer right", 605.0)]
        func click(x: Double, y: Double) {
            let point = view.convert(NSPoint(x: x, y: view.isFlipped ? y : view.bounds.height - y), to: nil)
            for type in [NSEvent.EventType.leftMouseDown, .leftMouseUp] {
                let event = NSEvent.mouseEvent(with: type, location: point, modifierFlags: [], timestamp: 1,
                                               windowNumber: window.windowNumber, context: nil, eventNumber: 1,
                                               clickCount: 1, pressure: type == .leftMouseDown ? 1 : 0)!
                window.sendEvent(event)
            }
        }
        for (index, point) in margins.enumerated() {
            let (side, x) = point
            let number = index + 4
            let token = "edit-\(number)"
            try original.write(to: chapter)
            let marginSnapshot = try FolderProjectSnapshot.scan(in: marginProject)
            let session = ReaderInlineEditSession(root: marginProject, snapshot: marginSnapshot,
                                                      autosaveEnabled: true,
                                                      storage: marginProject.deletingLastPathComponent().appendingPathComponent("margin-drafts"),
                                                      didSave: { _, _ in })
            let request = ReaderInlineEditRequest([
                "token": token, "source": chapter.lastPathComponent, "marker": "\(revision):0:\(original.count)",
            ])!
            try require(session.begin(request) == "original", "open the chapter backing the margin fixture")
            let count = inlineMessages.finished.count
            let result = try await view.callAsyncJavaScript(#"""
                const block = document.querySelector("[data-mdpress-inline]");
                window.__mdpressConfigureInline(labels);
                window.__mdpressInlineChoose(block, block.firstChild, {source: "chapter.md"}, 0, null);
                const token = "edit-" + number;
                if (!window.__mdpressOpenInline(token, "original")) return null;
                document.execCommand("insertText", false, side + " change ");
                document.hasFocus = () => false; // A gutter click must work even without the blur path.
                window.__marginTestClick = false;
                document.addEventListener("click", event => { window.__marginTestClick = event.isTrusted; }, {once: true});
                return block.getBoundingClientRect().top + 12;
                """#, arguments: ["labels": labels, "number": number, "side": side], in: nil,
                contentWorld: ReaderPositionBridge.world)
            guard let y = result as? Double else { fatalError("Could not open the \(side) margin fixture") }
            click(x: x, y: y)
            for _ in 0..<20 where inlineMessages.finished.count == count {
                try await Task.sleep(for: .milliseconds(25))
            }
            let trusted = try await view.callAsyncJavaScript("return window.__marginTestClick === true",
                                                          arguments: [:], in: nil, contentWorld: ReaderPositionBridge.world)
            require(trusted as? Bool == true, "\(side) margin must receive the AppKit click")
            let updated = "\(side) change original"
            require(inlineMessages.finished.count == count + 1 && inlineMessages.finished.last == token
                    && inlineMessages.lastValue == updated, "\(side) margin click must finish with the latest Markdown")
            try session.update(updated, token: token)
            try session.save()
            try session.close(keepingDraft: false)
            try require(Data(contentsOf: chapter) == Data(updated.utf8), "\(side) margin click must save to disk")
            let closed = try await view.callAsyncJavaScript(#"""
                return window.__mdpressInlineUpdate(token, "", false, true)
                    && window.__mdpressInlineSnapshot() === null
                """#, arguments: ["token": token], in: nil, contentWorld: ReaderPositionBridge.world)
            require(closed as? Bool == true, "\(side) margin click must close the editor after saving")
        }

        let lastLine = try await view.callAsyncJavaScript(#"""
            const page = document.getElementById("main-content");
            page.insertAdjacentHTML("beforeend", '<ol><li><span data-mdpress-inline="short"><strong>有序列表</strong>正文换行后展示这一段重要的说明。<br>短结尾。&nbsp;&#x3000;</span></li></ol>');
            window.__mdpressStartPosition("fixture", null, null, 1, labels);
            const tail = page.querySelector("li span").lastChild;
            const range = document.createRange();
            range.setStart(tail, 4);
            range.setEnd(tail, 6);
            const space = range.getBoundingClientRect();
            range.setStart(tail, 0);
            range.setEnd(tail, 1);
            const glyph = range.getBoundingClientRect();
            return [space.x + space.width / 2, glyph.x + glyph.width / 2, glyph.y + glyph.height / 2];
            """#, arguments: ["labels": labels], in: nil, contentWorld: ReaderPositionBridge.world)
        guard let points = lastLine as? [Double], points.count == 3 else { fatalError("Missing short line fixture") }
        click(x: points[0], y: points[2])
        try await Task.sleep(for: .milliseconds(120))
        require(inlineMessages.requests.isEmpty, "invisible spaces at the end of the list item must not open the editor")
        click(x: points[1], y: points[2])
        for _ in 0..<20 where inlineMessages.requests.isEmpty { try await Task.sleep(for: .milliseconds(25)) }
        guard let token = inlineMessages.requests.last else { fatalError("Clicking visible list text must open editing") }

        let activeTail = try await view.callAsyncJavaScript(#"""
            if (!window.__mdpressOpenInline(token, "短结尾。")) return null;
            document.getSelection().collapseToStart();
            const line = document.querySelector(".cm-line");
            const text = document.createRange();
            text.selectNodeContents(line);
            const bounds = text.getBoundingClientRect();
            return [bounds.right + 32, bounds.top + bounds.height / 2];
            """#, arguments: ["token": token], in: nil, contentWorld: ReaderPositionBridge.world)
        guard let tail = activeTail as? [Double], tail.count == 2 else { fatalError("Missing active short line fixture") }
        let count = inlineMessages.finished.count
        click(x: tail[0], y: tail[1])
        try await Task.sleep(for: .milliseconds(120))
        let typed = try await view.callAsyncJavaScript(#"""
            document.execCommand("insertText", false, "已修改");
            await new Promise(resolve => setTimeout(resolve, 50));
            return window.__mdpressInlineSnapshot()?.value ?? null;
            """#, arguments: [:], in: nil, contentWorld: ReaderPositionBridge.world)
        require(inlineMessages.finished.count == count && typed as? String == "短结尾。已修改",
                "blank after the visible line must keep editing with the caret at the line end")
        let settled = try await view.callAsyncJavaScript(#"""
            const block = document.querySelector("li span");
            if (!window.__mdpressInlineUpdate(token, "", false, true, false, false, false, true)) return "not closed";
            if (window.__mdpressInlineSnapshot() !== null) return "still editing";
            if (block.querySelector("[contenteditable=true]")) return "still editable";
            return block.textContent;
            """#, arguments: ["token": token], in: nil, contentWorld: ReaderPositionBridge.world)
        require(settled as? String == "短结尾。已修改", "a saved edit must keep its words until the page renders again: \(String(describing: settled))")

        // The saved words can be edited again at once, without waiting for
        // the page to be rendered again, however many times they are saved.
        for (round, addition) in ["[再](u)改", "三改"].enumerated() {
            let savedText = try await view.callAsyncJavaScript(#"""
                const text = document.createRange();
                text.selectNodeContents(document.querySelector("li span .cm-line"));
                const bounds = text.getBoundingClientRect();
                return [bounds.left + 20, bounds.top + bounds.height / 2];
                """#, arguments: [:], in: nil, contentWorld: ReaderPositionBridge.world)
            guard let again = savedText as? [Double], again.count == 2 else { fatalError("Missing saved passage fixture") }
            let reopening = inlineMessages.requests.count
            click(x: again[0], y: again[1])
            for _ in 0..<40 where inlineMessages.requests.count == reopening { try await Task.sleep(for: .milliseconds(25)) }
            guard inlineMessages.requests.count == reopening + 1, let reopened = inlineMessages.requests.last else {
                fatalError("Clicking a passage that was just saved must open it for editing again (round \(round + 1))")
            }
            let edited = try await view.callAsyncJavaScript(#"""
                if (!window.__mdpressOpenInline(token, source)) return "not opened";
                if (!document.querySelector("li span [contenteditable=true]")) return "not the live editor";
                document.execCommand("insertText", false, addition);
                await new Promise(resolve => setTimeout(resolve, 50));
                const value = window.__mdpressInlineSnapshot()?.value ?? "";
                window.__mdpressInlineUpdate(token, "", false, true, false, false, false, true);
                if (document.querySelector("li span [contenteditable=true]")) return "still editable";
                return value.includes(addition) ? "OK" : value;
                """#, arguments: ["token": reopened, "source": round == 0 ? "短结尾。已修改" : "短结尾。已修改[再](u)改", "addition": addition],
                in: nil, contentWorld: ReaderPositionBridge.world)
            require(edited as? String == "OK", "a saved passage opens in the live editor again (round \(round + 1)): \(String(describing: edited))")
        }

        // Typing over text selected while reading opens the passage with the
        // same Markdown selected, marks of a span selected whole included.
        let selected = try await view.callAsyncJavaScript(#"""
            const page = document.getElementById("main-content");
            page.insertAdjacentHTML("beforeend", '<p data-mdpress-inline="typed">前文<strong>加粗部分</strong>后文。</p>');
            const block = page.lastElementChild;
            const range = document.createRange();
            range.setStart(block.firstChild, 1);
            range.setEnd(block.lastChild, 2);
            getSelection().removeAllRanges();
            getSelection().addRange(range);
            return getSelection().toString();
            """#, arguments: [:], in: nil, contentWorld: ReaderPositionBridge.world)
        require(selected as? String == "文加粗部分后文", "select text across the bold span")
        let requested = inlineMessages.requests.count
        window.makeFirstResponder(view)
        let key = NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: [],
                                   timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: window.windowNumber,
                                   context: nil, characters: "x", charactersIgnoringModifiers: "x", isARepeat: false, keyCode: 7)!
        window.sendEvent(key)
        for _ in 0..<40 where inlineMessages.requests.count == requested { try await Task.sleep(for: .milliseconds(25)) }
        guard inlineMessages.requests.count == requested + 1, let typedToken = inlineMessages.requests.last else {
            fatalError("Typing over a selection must open the passage")
        }
        let replaced = try await view.callAsyncJavaScript(#"""
            if (!window.__mdpressOpenInline(token, "前文**加粗部分**后文。")) return "not opened";
            document.execCommand("insertText", false, "改");
            await new Promise(resolve => setTimeout(resolve, 50));
            return window.__mdpressInlineSnapshot()?.value ?? null;
            """#, arguments: ["token": typedToken], in: nil, contentWorld: ReaderPositionBridge.world)
        require(replaced as? String == "前改。", "typing must replace the selected Markdown: \(String(describing: replaced))")

        // Deleting a selection across paragraphs and a list edits their
        // Markdown as one passage: the covered blocks give way to it, with
        // the same text selected, and come back if the edit is cancelled.
        let revisionMark = String(repeating: "a", count: 64)
        let spanned = try await view.callAsyncJavaScript(#"""
            window.__mdpressInlineUpdate(token, "", false, true);
            const page = document.getElementById("main-content");
            page.insertAdjacentHTML("beforeend", `<div id="span-fixture"><p data-mdpress-inline="${mark}:100:10">第一段<strong>加粗</strong>文字。</p>` +
                `<ul><li><span data-mdpress-inline="${mark}:120:5">列表项</span></li></ul>` +
                `<p data-mdpress-inline="${mark}:130:8">第二段文字。</p><p data-mdpress-inline="${mark}:140:4">后文。</p></div>`);
            const [first, , second] = page.querySelectorAll("#span-fixture p, #span-fixture li");
            const range = document.createRange();
            range.setStart(first.firstChild, 2);
            range.setEnd(second.firstChild, 3);
            getSelection().removeAllRanges();
            getSelection().addRange(range);
            return getSelection().toString().replace(/\s+/g, "");
            """#, arguments: ["token": typedToken, "mark": revisionMark], in: nil, contentWorld: ReaderPositionBridge.world)
        require(spanned as? String == "段加粗文字。列表项第二段", "select across blocks: \(String(describing: spanned))")
        let spanRequests = inlineMessages.requests.count
        let backspace = NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: [],
                                         timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: window.windowNumber,
                                         context: nil, characters: "\u{7f}", charactersIgnoringModifiers: "\u{7f}",
                                         isARepeat: false, keyCode: 51)!
        window.makeFirstResponder(view)
        window.sendEvent(backspace)
        for _ in 0..<40 where inlineMessages.requests.count == spanRequests { try await Task.sleep(for: .milliseconds(25)) }
        guard inlineMessages.requests.count == spanRequests + 1, let spanToken = inlineMessages.requests.last else {
            fatalError("Deleting a selection across blocks must open them as one passage")
        }
        require(inlineMessages.markers.last == "\(revisionMark):100:38", "edit from the first block to the end of the last: \(inlineMessages.markers)")
        let spanEdit = try await view.callAsyncJavaScript(#"""
            if (!window.__mdpressOpenInline(token, "第一段**加粗**文字。\n\n- 列表项\n\n第二段文字。")) return "not opened";
            const hidden = [...document.querySelectorAll("#span-fixture .mdpress-inline-hidden")].map(e => e.tagName).join(",");
            if (hidden !== "UL,P") return "covered blocks: " + hidden;
            document.activeElement.dispatchEvent(new KeyboardEvent("keydown",
                { key: "Backspace", code: "Backspace", keyCode: 8, bubbles: true, cancelable: true }));
            await new Promise(resolve => setTimeout(resolve, 50));
            const value = window.__mdpressInlineSnapshot()?.value;
            if (value !== "第一文字。") return "value: " + value;
            window.__mdpressInlineUpdate(token, "", false, true);
            if (document.querySelector("#span-fixture .mdpress-inline-hidden")) return "covered blocks stayed hidden";
            return document.querySelector("#span-fixture").textContent;
            """#, arguments: ["token": spanToken], in: nil, contentWorld: ReaderPositionBridge.world)
        require(spanEdit as? String == "第一段加粗文字。列表项第二段文字。后文。", "edit across blocks: \(String(describing: spanEdit))")

        // A paragraph selected whole ends at the start of the next one, and
        // still edits only itself.
        let whole = try await view.callAsyncJavaScript(#"""
            const [, , second, after] = document.querySelectorAll("#span-fixture p, #span-fixture li");
            const range = document.createRange();
            range.setStart(second.firstChild, 0);
            range.setEnd(after.firstChild, 0);
            getSelection().removeAllRanges();
            getSelection().addRange(range);
            return getSelection().isCollapsed;
            """#, arguments: [:], in: nil, contentWorld: ReaderPositionBridge.world)
        require(whole as? Bool == false, "select a whole paragraph")
        let wholeRequests = inlineMessages.requests.count
        window.sendEvent(backspace)
        for _ in 0..<40 where inlineMessages.requests.count == wholeRequests { try await Task.sleep(for: .milliseconds(25)) }
        require(inlineMessages.requests.count == wholeRequests + 1 && inlineMessages.markers.last == "\(revisionMark):130:8",
                "deleting a paragraph selected whole edits that paragraph: \(inlineMessages.markers)")

        // An arrow key past either end of a passage moves editing on to the
        // block before or after it; inside the passage it moves the caret.
        func arrow(_ key: String, caret: Int) async throws -> String? {
            var count = inlineMessages.requests.count
            _ = try await view.callAsyncJavaScript(#"""
                window.__mdpressInlineUpdate(token, "", false, true);
                return window.__mdpressEditAdjacent(document.querySelector("#span-fixture li span"), true);
                """#, arguments: ["token": inlineMessages.requests.last!], in: nil, contentWorld: ReaderPositionBridge.world)
            for _ in 0..<40 where inlineMessages.requests.count == count { try await Task.sleep(for: .milliseconds(25)) }
            require(inlineMessages.requests.count == count + 1 && inlineMessages.markers.last == "\(revisionMark):130:8",
                    "move editing on to the next block: \(inlineMessages.markers)")
            let token = inlineMessages.requests.last!
            count += 1
            let moved = try await view.callAsyncJavaScript(#"""
                if (!window.__mdpressOpenInline(token, "第二段文字。", caret)) return "not opened";
                document.activeElement.dispatchEvent(new KeyboardEvent("keydown",
                    { key, code: key, bubbles: true, cancelable: true }));
                await new Promise(resolve => setTimeout(resolve, 50));
                return "opened";
                """#, arguments: ["token": token, "caret": caret, "key": key], in: nil, contentWorld: ReaderPositionBridge.world)
            require(moved as? String == "opened", "open the passage for \(key): \(String(describing: moved))")
            guard inlineMessages.switches.last == token else { return nil }
            _ = try await view.callAsyncJavaScript(#"""
                window.__mdpressInlineUpdate(token, "", false, true);
                window.__mdpressInlineSwitched(token, true);
                """#, arguments: ["token": token], in: nil, contentWorld: ReaderPositionBridge.world)
            for _ in 0..<40 where inlineMessages.requests.count == count { try await Task.sleep(for: .milliseconds(25)) }
            return inlineMessages.requests.count == count + 1 ? inlineMessages.markers.last : "no request"
        }
        let left = try await arrow("ArrowLeft", caret: 0)
        require(left == "\(revisionMark):120:5", "Left at the start edits the block before: \(String(describing: left))")
        let inside = try await arrow("ArrowLeft", caret: 3)
        require(inside == nil, "Left inside the passage stays in it")
        let right = try await arrow("ArrowRight", caret: 6)
        require(right == "\(revisionMark):140:4", "Right at the end edits the block after: \(String(describing: right))")
        let down = try await arrow("ArrowDown", caret: 2)
        require(down == "\(revisionMark):140:4", "Down on the last line edits the block after: \(String(describing: down))")
        // A passage saved empty leaves no blank line behind.
        let emptied = try await view.callAsyncJavaScript(#"""
            if (!window.__mdpressOpenInline(token, "后文。", 3)) return "not opened";
            document.activeElement.dispatchEvent(new KeyboardEvent("keydown",
                { key: "a", code: "KeyA", metaKey: true, bubbles: true, cancelable: true }));
            document.activeElement.dispatchEvent(new KeyboardEvent("keydown",
                { key: "Backspace", code: "Backspace", keyCode: 8, bubbles: true, cancelable: true }));
            await new Promise(resolve => setTimeout(resolve, 50));
            if (window.__mdpressInlineSnapshot()?.value !== "") return "not emptied";
            window.__mdpressInlineUpdate(token, "", false, true, false, false, false, true);
            const block = document.querySelectorAll("#span-fixture p")[2];
            return block.getClientRects().length === 0 ? "OK" : "empty passage still shown";
            """#, arguments: ["token": inlineMessages.requests.last!], in: nil, contentWorld: ReaderPositionBridge.world)
        require(emptied as? String == "OK", "a passage saved empty: \(String(describing: emptied))")

        // A click anywhere on a Mermaid diagram edits its fence in place, and
        // the diagram is drawn again beside the code as it changes.
        let diagramPoint = try await view.callAsyncJavaScript(#"""
            const page = document.getElementById("main-content");
            page.insertAdjacentHTML("beforeend", '<div data-mdpress-inline="diagram"><div class="mermaid-diagram">' +
                '<svg width="240" height="120"><style>.n { fill: #eef; }</style><rect class="n" width="240" height="120"/><text>开始</text></svg></div></div>');
            const svg = page.querySelector(".mermaid-diagram svg");
            svg.scrollIntoView({ block: "center" });
            const bounds = svg.getBoundingClientRect();
            return [bounds.x + bounds.width / 2, bounds.y + bounds.height / 2];
            """#, arguments: [:], in: nil, contentWorld: ReaderPositionBridge.world)
        guard let diagram = diagramPoint as? [Double], diagram.count == 2 else { fatalError("Missing diagram fixture") }
        let diagramRequests = inlineMessages.requests.count
        click(x: diagram[0], y: diagram[1])
        for _ in 0..<40 where inlineMessages.requests.count == diagramRequests { try await Task.sleep(for: .milliseconds(25)) }
        guard inlineMessages.requests.count == diagramRequests + 1, let diagramToken = inlineMessages.requests.last else {
            fatalError("Clicking a Mermaid diagram must open its source")
        }
        let mermaidURL = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("internal/mermaid/assets/mermaid.min.js")
        _ = try? await view.evaluateJavaScript(String(contentsOf: mermaidURL, encoding: .utf8) + "\n;0", in: nil,
                                               contentWorld: ReaderPositionBridge.world)
        let fence = "```mermaid\nflowchart TD\n  A[开始] --> B[结束]\n```"
        require(ReaderInlineEditBridge.isMermaid(fence) && !ReaderInlineEditBridge.isMermaid("```js\nmermaid\n```"),
                "recognize a Mermaid fence")
        let drawn = try await view.callAsyncJavaScript(#"""
            if (!window.__mdpressOpenInline(token, fence)) return "not opened";
            const field = document.activeElement;
            if (!field.matches(".cm-content[contenteditable=true]")) return "missing code editor";
            if (document.querySelectorAll(".md-code-line").length !== 4) return "fence is not shown as code";
            const drawnText = async text => {
                for (let i = 0; i < 200; i++) {
                    const svg = document.querySelector(".mdpress-drawing svg");
                    if (svg?.textContent.includes(text)) return true;
                    await new Promise(resolve => setTimeout(resolve, 25));
                }
                return false;
            };
            if (!await drawnText("开始")) return "diagram not kept with its code";
            if (document.activeElement !== field) return "drawing took the focus";
            // The caret starts in the code, so typing changes the diagram.
            document.execCommand("insertText", false, "flowchart LR\n  N[新节点]\n%% ");
            await new Promise(resolve => setTimeout(resolve, 50));
            if (window.__mdpressInlineSnapshot().value !== fence.replace("flowchart TD", "flowchart LR\n  N[新节点]\n%% flowchart TD"))
                return "caret not in the code: " + window.__mdpressInlineSnapshot().value;
            if (!await drawnText("新节点")) return "diagram not redrawn as the code changed";
            // Broken, it keeps the last drawing, and what is wrong shows with the code.
            document.execCommand("insertText", false, "\n]]--\n");
            const note = () => document.querySelector(".mdpress-diagram-edit > .cm-editor > .md-mermaid-error");
            for (let i = 0; i < 200 && !note(); i++) await new Promise(resolve => setTimeout(resolve, 25));
            if (!note() || !await drawnText("新节点")) return "no reason beside the last drawing";
            window.__mdpressInlineUpdate(token, "", false, true, false, false, false, true);
            const svg = document.querySelector(".mdpress-drawing svg");
            if (document.querySelector(".mdpress-diagram-edit > .cm-editor").offsetHeight || !svg) return "code still shown once saved";
            svg.scrollIntoView({ block: "center" });
            const bounds = svg.getBoundingClientRect();
            window.savedDiagram = [bounds.x + bounds.width / 2, bounds.y + bounds.height / 2];
            return "OK";
            """#, arguments: ["token": diagramToken, "fence": fence], in: nil, contentWorld: ReaderPositionBridge.world)
        require(drawn as? String == "OK", "Mermaid inline editing: \(String(describing: drawn))")
        // Until the page is rendered again, a click edits it once more.
        let saved = try await view.callAsyncJavaScript("return window.savedDiagram;", arguments: [:], in: nil, contentWorld: ReaderPositionBridge.world)
        guard let saved = saved as? [Double] else { fatalError("Missing saved diagram") }
        click(x: saved[0], y: saved[1])
        for _ in 0..<40 where inlineMessages.requests.count == diagramRequests + 1 { try await Task.sleep(for: .milliseconds(25)) }
        require(inlineMessages.requests.count == diagramRequests + 2, "a diagram saved a moment ago opens again")
        let again = try await view.callAsyncJavaScript(#"""
            if (!window.__mdpressOpenInline(token, fence)) return "not opened";
            if (!document.querySelector(".mdpress-drawing svg")?.textContent.includes("新节点")) return "drawing lost";
            window.__mdpressInlineUpdate(token, "", false, true);
            return document.activeElement.closest(".cm-content") ? "still open" : "OK";
            """#, arguments: ["token": inlineMessages.requests.last!, "fence": fence], in: nil, contentWorld: ReaderPositionBridge.world)
        require(again as? String == "OK", "editing a saved diagram again: \(String(describing: again))")
    }

    @MainActor
    private final class InlineMessages: NSObject, WKScriptMessageHandler {
        private(set) var finished: [String] = []
        private(set) var lastValue: String?
        private(set) var requests: [String] = []
        private(set) var markers: [String] = []
        private(set) var switches: [String] = []

        func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage) {
            guard let data = message.body as? [String: Any] else { return }
            if let request = data["inlineRequest"] as? [String: Any], let token = request["token"] as? String {
                requests.append(token)
                markers.append(request["marker"] as? String ?? "")
            }
            if let event = data["inlineEvent"] as? [String: Any], event["action"] as? String == "switch",
               let token = event["token"] as? String {
                switches.append(token)
            }
            guard let event = data["inlineEvent"] as? [String: Any],
                  event["action"] as? String == "done", let token = event["token"] as? String else { return }
            finished.append(token)
            lastValue = event["value"] as? String
        }
    }

    private static func require(_ condition: Bool, _ reason: String) {
        if !condition { fatalError(reason) }
    }
}
