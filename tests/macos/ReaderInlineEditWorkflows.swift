import CryptoKit
import Foundation

@main
struct ReaderInlineEditWorkflows {
    @MainActor
    static func main() throws {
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
        print("Reader inline edit workflows passed")
    }

    private static func require(_ condition: Bool, _ reason: String) {
        if !condition { fatalError(reason) }
    }
}
