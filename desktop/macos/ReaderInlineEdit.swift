import CryptoKit
import Foundation

struct ReaderInlineEditStatus: Equatable {
    var isActive = false
    var hasPending = false
    var isComposing = false
    var issue: String?
}

struct ReaderInlineEditRequest {
    let token: String
    let source: String
    let marker: String
    let revision: String
    let range: NSRange
    let text: String

    init?(_ data: [String: Any]) {
        guard let token = data["token"] as? String, token.utf8.count <= 64, !token.isEmpty,
              let source = data["source"] as? String, !source.isEmpty, source.utf8.count <= 4096,
              let marker = data["marker"] as? String,
              let text = data["blockText"] as? String, !text.isEmpty, text.utf8.count <= 8192 else { return nil }
        let parts = marker.split(separator: ":", omittingEmptySubsequences: false)
        guard parts.count == 3, parts[0].utf8.count == 64,
              parts[0].utf8.allSatisfy({ (48...57).contains($0) || (97...102).contains($0) }),
              let start = Int(parts[1]), (0...8_388_608).contains(start),
              let length = Int(parts[2]), (1...8192).contains(length) else { return nil }
        self.token = token
        self.source = source
        self.marker = marker
        revision = String(parts[0])
        range = NSRange(location: start, length: length)
        self.text = text
    }
}

@MainActor
final class ReaderInlineEditSession {
    enum Issue: LocalizedError {
        case unavailable, changed, existingDraft, invalidText, couldNotSave

        var errorDescription: String? {
            switch self {
            case .unavailable:
                words("Open the Markdown editor to change this block.", "请在 Markdown 编辑器中修改此内容。")
            case .changed:
                words("The Markdown file changed. Open the editor to review the draft.", "Markdown 文件已变更。请打开编辑器检查草稿。")
            case .existingDraft:
                words("This file already has a draft. Open the editor to continue.", "此文件已有草稿。请打开编辑器继续修改。")
            case .invalidText:
                words("Enter text on a single line. Use the Markdown editor to change the block structure.",
                      "请输入单行文字。若要更改段落结构，请打开 Markdown 编辑器。")
            case .couldNotSave:
                words("Couldn’t save this edit. Check the project folder and try again.", "无法保存修改。请检查项目文件夹后重试。")
            }
        }
    }

    private struct Patch {
        let range: NSRange
        let markdown: String
        let display: String
    }

    private struct Chapter {
        let original: String
        var revision: String
        var patches: [String: Patch] = [:]
    }

    private struct Active {
        let request: ReaderInlineEditRequest
        let prefix: String
        let suffix: String
        var draft: MarkdownDraft
        var savedMarkdown: String
        var savedText: String
        var markdown: String
        var replacement: String
    }

    let root: URL
    private var snapshot: FolderProjectSnapshot
    private let recovery: MarkdownDraftRecovery
    private let didSave: (String) -> Void
    private var active: Active?
    private var chapters: [String: Chapter] = [:]
    private(set) var autosaveEnabled: Bool

    init(root: URL, snapshot: FolderProjectSnapshot, autosaveEnabled: Bool, storage: URL? = nil,
         didSave: @escaping (String) -> Void) {
        self.root = root
        self.snapshot = snapshot
        self.autosaveEnabled = autosaveEnabled
        self.recovery = MarkdownDraftRecovery(root: root, storage: storage)
        self.didSave = didSave
    }

    var token: String? { active?.request.token }
    var hasPending: Bool { active?.draft.isDirty == true }

    func updateSnapshot(_ snapshot: FolderProjectSnapshot) {
        if snapshot.root == self.snapshot.root { self.snapshot = snapshot }
    }

    func setAutosave(_ value: Bool) { autosaveEnabled = value }

    func begin(_ request: ReaderInlineEditRequest) throws -> String {
        guard active == nil, let file = sourceURL(request.source) else { throw Issue.unavailable }
        guard !recovery.contains(request.source) else { throw Issue.existingDraft }
        let draft = try MarkdownDraft(contentsOf: file)
        guard draft.supportsLivePreview else { throw Issue.unavailable }
        let text = draft.liveText
        let revision = Self.digest(text)
        let baseline = chapters[request.source] ?? Chapter(original: request.revision, revision: request.revision)
        guard baseline.original == request.revision, baseline.revision == revision else { throw Issue.changed }

        let prior = baseline.patches[request.marker]
        var start = request.range.location
        for (marker, patch) in baseline.patches where marker != request.marker {
            if NSMaxRange(patch.range) <= request.range.location {
                start += patch.markdown.utf16.count - patch.range.length
            } else if NSIntersectionRange(patch.range, request.range).length > 0 {
                throw Issue.unavailable
            }
        }
        let length = prior?.markdown.utf16.count ?? request.range.length
        let expectedMarkdown = prior?.markdown ?? request.text
        let expectedDisplay = prior?.display ?? request.text
        guard start >= 0, request.text.utf8.elementsEqual(expectedDisplay.utf8),
              let range = Range(NSRange(location: start, length: length), in: text),
              text[range].utf8.elementsEqual(expectedMarkdown.utf8) else { throw Issue.unavailable }

        active = Active(request: request, prefix: String(text[..<range.lowerBound]), suffix: String(text[range.upperBound...]),
                        draft: draft, savedMarkdown: expectedMarkdown, savedText: expectedDisplay,
                        markdown: expectedMarkdown, replacement: expectedDisplay)
        return expectedDisplay
    }

    func update(_ value: String, token: String) throws {
        guard var edit = active, edit.request.token == token else { throw Issue.unavailable }
        let leading = edit.savedText.prefix(while: \.isWhitespace)
        let trailing = edit.savedText.reversed().prefix(while: \.isWhitespace).count
        guard !value.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty, value.utf8.count <= 8192,
              !value.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains),
              value.prefix(while: \.isWhitespace) == leading,
              value.reversed().prefix(while: \.isWhitespace).count == trailing else { throw Issue.invalidText }
        edit.replacement = value
        edit.markdown = value.utf8.elementsEqual(edit.savedText.utf8)
            ? edit.savedMarkdown : Self.literalMarkdown(value)
        edit.draft.updateFromLivePreview(edit.prefix + edit.markdown + edit.suffix)
        active = edit
    }

    func protectForSourceEditor(_ value: String, token: String) throws {
        guard var edit = active, edit.request.token == token, value.utf8.count <= 8192 else { throw Issue.invalidText }
        edit.draft.updateFromLivePreview(edit.prefix + value + edit.suffix)
        try recovery.write(edit.draft, for: edit.request.source)
        active = edit
    }

    func protectDraft() throws {
        if let edit = active, edit.draft.isDirty {
            try recovery.write(edit.draft, for: edit.request.source)
        }
    }

    func save() throws {
        guard var edit = active, edit.draft.isDirty else { return }
        do {
            try protectDraft()
            guard let file = sourceURL(edit.request.source) else { throw Issue.changed }
            try edit.draft.save(to: file)
        } catch MarkdownDraft.Issue.changedOnDisk {
            throw Issue.changed
        } catch let issue as Issue {
            throw issue
        } catch {
            throw Issue.couldNotSave
        }
        let revision = Self.digest(edit.draft.liveText)
        var chapter = chapters[edit.request.source] ?? Chapter(original: edit.request.revision, revision: revision)
        chapter.revision = revision
        edit.savedMarkdown = edit.markdown
        edit.savedText = edit.replacement
        chapter.patches[edit.request.marker] = Patch(range: edit.request.range, markdown: edit.savedMarkdown,
                                                     display: edit.savedText)
        chapters[edit.request.source] = chapter
        active = edit
        try? recovery.remove(edit.request.source)
        didSave(edit.request.source)
    }

    func close(keepingDraft: Bool) throws -> String? {
        guard let edit = active else { return nil }
        if keepingDraft { try protectDraft() }
        else { try recovery.remove(edit.request.source) }
        active = nil
        return edit.savedText
    }

    func renderedEdits() -> [String: [String: String]] {
        chapters.mapValues { $0.patches.mapValues(\.display) }
    }

    private func sourceURL(_ source: String) -> URL? {
        guard snapshot.item(at: source)?.kind == .markdown else { return nil }
        return snapshot.fileURL(for: source)
    }

    private static func digest(_ source: String) -> String {
        SHA256.hash(data: Data(source.utf8)).map { String(format: "%02x", $0) }.joined()
    }

    private static func literalMarkdown(_ text: String) -> String {
        let structural = #"\`*_{}[]<>|~&$"#
        let opening = text.firstIndex { $0 != " " } ?? text.endIndex
        let digits = text[opening...].prefix { ("0"..."9").contains($0) }
        let afterDigits = digits.endIndex
        return text.indices.reduce(into: "") { result, index in
            let character = text[index]
            let blockMarker = index == opening && "-+#=".contains(character)
            let listMarker = index == afterDigits && (1...9).contains(digits.count) && ".)".contains(character)
                && text[text.index(after: index)...].first?.isWhitespace != false
            if structural.contains(character) || blockMarker || listMarker { result.append("\\") }
            result.append(character)
        }
    }
}
