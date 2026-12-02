import AppKit
import CryptoKit
import Foundation
import WebKit

@main
struct ReaderInlineEditWorkflows {
    @MainActor
    static func main() async throws {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        let root = directory.appendingPathComponent("project")
        let storage = directory.appendingPathComponent("drafts")
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: directory) }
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
        let session = ReaderInlineEditSession(root: root, snapshot: snapshot, autosaveEnabled: true, storage: storage) {
            saved.append($0)
        }
        let revision = SHA256.hash(data: Data(source.utf8)).map { String(format: "%02x", $0) }.joined()
        func request(_ original: String, options: NSString.CompareOptions = [], visible: String? = nil) -> ReaderInlineEditRequest {
            let range = (source as NSString).range(of: original, options: options)
            require(range.location != NSNotFound, "fixture source range")
            return ReaderInlineEditRequest([
                "token": UUID().uuidString, "source": chapter,
                "marker": "\(revision):\(range.location):\(range.length)", "blockText": visible ?? original,
            ])!
        }

        let unsafe = request("Bold words", visible: "Inexact rendering")
        do {
            _ = try session.begin(unsafe)
            fatalError("the displayed text must match the exact source")
        } catch ReaderInlineEditSession.Issue.unavailable { }

        let second = request("Repeat this.", options: .backwards)
        try require(session.begin(second) == second.text, "begin on the second matching block")
        let punctuation = "编辑过的普通文字 (A/B) - one, two: done!"
        try session.update(punctuation, token: second.token)
        try session.save()
        try require(session.close(keepingDraft: false) == punctuation, "render saved text")
        let afterSecond = source.replacingOccurrences(of: "\n\nRepeat this.\n\n**", with: "\n\n\(punctuation)\n\n**")
        try require(Data(contentsOf: file) == encoded(afterSecond), "precisely replace the second match and preserve BOM and CRLF")
        require(session.renderedEdits()[chapter]?[second.marker] == punctuation, "replay committed passage on chapter reopen")

        let first = request("Repeat this.")
        _ = try session.begin(first)
        try session.update("1. Keep [this] as text, **please**.", token: first.token)
        try session.save()
        _ = try session.close(keepingDraft: false)
        let afterFirst = afterSecond.replacingOccurrences(of: "Repeat this.", with: #"1\. Keep \[this\] as text, \*\*please\*\*."#)
        try require(Data(contentsOf: file) == encoded(afterFirst), "preserve ordinary punctuation and escape structural Markdown")

        let rich = request("Bold words")
        _ = try session.begin(rich)
        try session.update("新的粗体", token: rich.token)
        try session.save()
        _ = try session.close(keepingDraft: false)
        let afterRich = afterFirst.replacingOccurrences(of: "Bold words", with: "新的粗体")
        try require(Data(contentsOf: file) == encoded(afterRich), "apply shifted ranges while preserving emphasis and links")
        require(saved == [chapter, chapter, chapter], "notify disk writes only after commit")

        let replay = request("Bold words", visible: "新的粗体")
        _ = try session.begin(replay)
        try session.update("草稿仍在", token: replay.token)
        try encoded(afterRich + "External change\n").write(to: file, options: .atomic)
        do {
            try session.save()
            fatalError("external edits must stop automatic save")
        } catch ReaderInlineEditSession.Issue.changed { }
        try require(Data(contentsOf: file) == encoded(afterRich + "External change\n"), "leave the external edit on disk")
        require(recovery.load(chapter)?.liveText.contains("**草稿仍在**") == true, "keep the unsaved draft for explicit recovery")
        _ = try session.close(keepingDraft: true)
        do {
            _ = try session.begin(first)
            fatalError("an existing source draft must stop a new inline editor")
        } catch ReaderInlineEditSession.Issue.existingDraft { }
        try await verifyInlineLayout()
        print("Reader inline edit workflows passed")
    }

    @MainActor
    private static func verifyInlineLayout() async throws {
        let configuration = WKWebViewConfiguration()
        configuration.userContentController.addUserScript(ReaderInlineEditBridge.script)
        let view = WKWebView(frame: NSRect(x: 0, y: 0, width: 640, height: 480), configuration: configuration)
        let window = NSWindow(contentRect: view.frame, styleMask: .borderless, backing: .buffered, defer: false)
        window.contentView = view
        defer { window.contentView = nil }
        view.loadHTMLString("""
            <main id="main-content"><article data-reader-source="chapter.md"></article>
            <p><span data-mdpress-inline="test">文字 🚀 </span><strong>Tokenizer</strong></p>
            <p id="following">The next paragraph stays in place.</p></main>
            """, baseURL: nil)
        for _ in 0..<120 {
            if !view.isLoading && view.url != nil { break }
            try await Task.sleep(for: .milliseconds(50))
        }
        var labels = ReaderInlineEditBridge.labels
        labels["replay"] = [:] as [String: String]
        labels["autosave"] = true
        let result: Any? = try await view.callAsyncJavaScript("""
            const block = document.querySelector("[data-mdpress-inline]");
            const next = document.querySelector("strong");
            const original = block.firstChild.data;
            const previousBounds = next.getBoundingClientRect();
            const following = document.querySelector("#following");
            const originalTop = following.getBoundingClientRect().top;
            const originalText = document.querySelector("main").textContent;
            window.__mdpressConfigureInline(labels);
            window.__mdpressInlineChoose(block, block.firstChild, {source: "chapter.md"}, 3, null);
            if (!window.__mdpressOpenInline("edit-1", original)) return "not editable";
            const field = document.activeElement;
            if (field.contentEditable !== "plaintext-only" || getSelection().anchorOffset !== 3) return "wrong caret";
            const bounds = next.getBoundingClientRect();
            if (bounds.x !== previousBounds.x || bounds.y !== previousBounds.y) return "surrounding text moved";
            if (window.__mdpressInlineSnapshot().value !== original) return "lost trailing source space";
            const tools = document.querySelector(".mdpress-inline-controls");
            if (getComputedStyle(tools).display !== "none") return "visible toolbar during autosave";
            field.dispatchEvent(new CompositionEvent("compositionstart"));
            const enter = new KeyboardEvent("keydown", {key: "Enter", cancelable: true});
            if (!field.dispatchEvent(enter) || !window.__mdpressInlineSnapshot().composing) return "IME interrupted";
            window.__mdpressInlineUpdate("edit-1", "Conflict", true, null, false);
            if (tools.hidden || !tools.textContent.includes("Conflict")) return "hidden error";
            const toolbarBounds = tools.getBoundingClientRect();
            if (toolbarBounds.top < 0 || toolbarBounds.bottom > innerHeight ||
                toolbarBounds.left < 0 || toolbarBounds.right > innerWidth) return "toolbar outside viewport";
            if (following.getBoundingClientRect().top !== originalTop) return "error moved following paragraph";
            if (document.querySelector("main").textContent !== originalText) return "error in reading text";
            if (document.activeElement !== field) return "error stole focus";
            window.__mdpressInlineUpdate("edit-1", "", false, null, false);
            window.__mdpressInlineAutosave(false);
            if (tools.hidden) return "missing manual save";
            if (following.getBoundingClientRect().top !== originalTop) return "save actions moved following paragraph";
            window.__mdpressInlineUpdate("edit-1", "", false, original, true);
            if (tools.isConnected || following.getBoundingClientRect().top !== originalTop) return "toolbar remained after editing";
            if (block.firstChild.data !== original || next.textContent !== "Tokenizer") return "damaged markup";
            window.__mdpressConfigureInline(sample);
            if (document.querySelector("#mdpress-inline-notice")) return "sample prompt appeared before a click";
            window.__mdpressInlineChoose(block, block.firstChild, {source: "chapter.md"}, 3, null);
            const notice = document.querySelector("#mdpress-inline-notice");
            if (!notice?.textContent.includes(sample.open)) return "sample copy prompt is missing";
            if (window.__mdpressOpenInline("edit-2", original) || document.querySelector("[contenteditable]")) return "sample is editable";
            if (following.getBoundingClientRect().top !== originalTop) return "sample copy prompt moved the page";
            notice.querySelector("button").click();
            return document.querySelector("#mdpress-inline-notice") ? "sample prompt remained open" : "OK";
            """, arguments: ["labels": labels, "sample": ReaderInlineEditBridge.sampleLabels], in: nil,
            contentWorld: ReaderPositionBridge.world)
        require(result as? String == "OK", "inline layout: " + String(describing: result))
    }

    private static func require(_ condition: Bool, _ reason: String) {
        if !condition { fatalError(reason) }
    }
}
