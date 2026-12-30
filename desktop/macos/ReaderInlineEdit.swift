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

    init?(_ data: [String: Any]) {
        guard let token = data["token"] as? String, token.utf8.count <= 64, !token.isEmpty,
              let source = data["source"] as? String, !source.isEmpty, source.utf8.count <= 4096,
              let marker = data["marker"] as? String, marker.utf8.count <= 82 else { return nil }
        let parts = marker.split(separator: ":", omittingEmptySubsequences: false)
        guard parts.count == 3, parts[0].utf8.count == 64,
              parts[0].utf8.allSatisfy({ (48...57).contains($0) || (97...102).contains($0) }),
              let start = Int(parts[1]), (0...8_388_608).contains(start),
              let length = Int(parts[2]), (1...32_768).contains(length) else { return nil }
        self.token = token
        self.source = source
        self.marker = marker
        revision = String(parts[0])
        range = NSRange(location: start, length: length)
    }
}

@MainActor
final class ReaderInlineEditSession {
    enum SavedSourceChange: Equatable {
        case unchanged, reload, conflict
    }

    enum Issue: LocalizedError {
        case unavailable, changed, existingDraft, invalidText, couldNotSave

        var errorDescription: String? {
            switch self {
            case .unavailable:
                words("This block cannot be edited here.", "此内容无法就地编辑。")
            case .changed:
                words("The Markdown file changed. Open the editor to review the draft.", "Markdown 文件已变更。请打开编辑器检查草稿。")
            case .existingDraft:
                words("This file already has a draft. Open the editor to continue.", "此文件已有草稿。请打开编辑器继续修改。")
            case .invalidText:
                words("The Markdown block is too large or contains unsupported characters.",
                      "这段 Markdown 太长或包含不支持的字符。")
            case .couldNotSave:
                words("Couldn’t save this edit. Check the project folder and try again.", "无法保存修改。请检查项目文件夹后重试。")
            }
        }
    }

    private struct Patch {
        let range: NSRange
        let length: Int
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
        var markdown: String
        // The passage and the changes of its chapter as it opened.
        let opened: String
        let patches: [String: Patch]
    }

    let root: URL
    private let snapshot: () -> FolderProjectSnapshot?
    private let recovery: MarkdownDraftRecovery
    private let didSave: (String, ReaderSourceMonitor.Revision?) -> Void
    private let didDetectDiskChange: (String) -> Void
    private let didRequestReload: (String) -> Void
    private let didKeepDraft: (String) -> Void
    private let didFinish: () -> Void
    private var active: Active?
    private var chapters: [String: Chapter] = [:]
    private(set) var autosaveEnabled: Bool
    private(set) var hasDiskConflict = false
    private(set) var comparedDiskRevision: MarkdownDraft?

    init(root: URL, snapshot: @autoclosure @escaping () -> FolderProjectSnapshot?, autosaveEnabled: Bool, storage: URL? = nil,
         recoveryOwner: MarkdownDraftRecovery.Owner? = nil,
         didDetectDiskChange: @escaping (String) -> Void = { _ in },
         didRequestReload: @escaping (String) -> Void = { _ in },
         didKeepDraft: @escaping (String) -> Void = { _ in },
         didFinish: @escaping () -> Void = {}, didSave: @escaping (String, ReaderSourceMonitor.Revision?) -> Void) {
        self.root = root
        self.snapshot = snapshot
        self.autosaveEnabled = autosaveEnabled
        self.recovery = MarkdownDraftRecovery(root: root, storage: storage, owner: recoveryOwner)
        self.didSave = didSave
        self.didDetectDiskChange = didDetectDiskChange
        self.didRequestReload = didRequestReload
        self.didKeepDraft = didKeepDraft
        self.didFinish = didFinish
    }

    var token: String? { active?.request.token }
    var activeSource: String? { active?.request.source }
    var hasPending: Bool { active?.draft.isDirty == true }
    /// The whole file with the passage as edited, and where it is saved.
    var pendingDraft: (text: String, file: URL)? {
        guard let active, active.draft.isDirty else { return nil }
        return (active.draft.text, root.appendingPathComponent(active.request.source))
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
        var length = request.range.length
        for (marker, patch) in baseline.patches where marker != request.marker {
            if NSMaxRange(patch.range) <= request.range.location {
                start += patch.length - patch.range.length
            } else if NSUnionRange(patch.range, request.range) == request.range {
                // Paragraphs edited one by one can be joined, or edited together.
                length += patch.length - patch.range.length
            } else if NSIntersectionRange(patch.range, request.range).length > 0 {
                throw Issue.unavailable
            }
        }
        if let prior { length = prior.length }
        guard start >= 0, let range = Range(NSRange(location: start, length: length), in: text) else {
            throw Issue.unavailable
        }
        let markdown = String(text[range])
        active = Active(request: request, prefix: String(text[..<range.lowerBound]), suffix: String(text[range.upperBound...]),
                        draft: draft, markdown: markdown, opened: markdown, patches: baseline.patches)
        return markdown
    }

    func update(_ value: String, token: String) throws {
        guard var edit = active, edit.request.token == token else { throw Issue.unavailable }
        guard value.utf8.count <= 65_536,
              !value.unicodeScalars.contains(where: {
                  $0.value < 32 && $0.value != 9 && $0.value != 10
              }) else { throw Issue.invalidText }
        edit.markdown = value
        edit.draft.updateFromLivePreview(edit.prefix + value + edit.suffix)
        active = edit
    }

    func protectForSourceEditor(_ value: String, token: String) throws {
        guard var edit = active, edit.request.token == token, value.utf8.count <= 65_536 else { throw Issue.invalidText }
        edit.draft.updateFromLivePreview(edit.prefix + value + edit.suffix)
        try recovery.write(edit.draft, for: edit.request.source)
        active = edit
    }

    func protectDraft() throws {
        if let edit = active, edit.draft.isDirty {
            try recovery.write(edit.draft, for: edit.request.source)
        }
    }

    func sourceDidChange(_ source: String) throws -> SavedSourceChange {
        guard let edit = active, edit.request.source == source else { return .unchanged }
        let disk = readDisk(source)
        if let disk, edit.draft.hasSameRevision(as: disk) {
            clearDiskConflict()
            return .unchanged
        }
        guard edit.draft.isDirty else { return .reload }
        recordDiskConflict(disk)
        try protectDraft()
        return .conflict
    }

    func save(overwriting revision: MarkdownDraft? = nil) throws {
        guard var edit = active, edit.draft.isDirty else { return }
        if hasDiskConflict, revision == nil { throw Issue.changed }
        let savedRevision: ReaderSourceMonitor.Revision?
        do {
            try protectDraft()
            guard let file = sourceURL(edit.request.source) else { throw Issue.changed }
            savedRevision = try edit.draft.save(to: file, replacing: revision)
        } catch MarkdownDraft.Issue.changedOnDisk {
            recordDiskConflict(readDisk(edit.request.source))
            didDetectDiskChange(edit.request.source)
            throw Issue.changed
        } catch let issue as Issue {
            if case .changed = issue {
                recordDiskConflict(readDisk(edit.request.source))
                didDetectDiskChange(edit.request.source)
            }
            throw issue
        } catch {
            throw Issue.couldNotSave
        }
        let revision = Self.digest(edit.draft.liveText)
        var chapter = chapters[edit.request.source] ?? Chapter(original: edit.request.revision, revision: revision)
        chapter.revision = revision
        chapter.patches = edit.patches
        // Undone, a join leaves the paragraphs to be edited one by one again.
        if edit.markdown != edit.opened {
            chapter.patches = chapter.patches.filter { NSUnionRange($0.value.range, edit.request.range) != edit.request.range }
            chapter.patches[edit.request.marker] = Patch(range: edit.request.range, length: edit.markdown.utf16.count)
        }
        chapters[edit.request.source] = chapter
        active = edit
        clearDiskConflict()
        try? recovery.remove(edit.request.source)
        didSave(edit.request.source, savedRevision)
    }

    func close(keepingDraft: Bool, reloading: Bool = false) throws {
        guard let edit = active else { return }
        if keepingDraft, edit.draft.isDirty {
            try protectDraft()
            didKeepDraft(edit.request.source)
        } else {
            // Undoing the whole edit also cancels any earlier recovery copy.
            if let draft = pendingDraft { LocalHistory.shared?.keepIfPossible(draft.text, of: draft.file, origin: .discarded) }
            try recovery.remove(edit.request.source)
        }
        active = nil
        clearDiskConflict()
        if reloading { didRequestReload(edit.request.source) }
        didFinish()
    }

    private func readDisk(_ source: String) -> MarkdownDraft? {
        sourceURL(source).flatMap { try? MarkdownDraft(contentsOf: $0) }
    }

    private func recordDiskConflict(_ disk: MarkdownDraft?) {
        hasDiskConflict = true
        comparedDiskRevision = disk
    }

    private func clearDiskConflict() {
        hasDiskConflict = false
        comparedDiskRevision = nil
    }

    private func sourceURL(_ source: String) -> URL? {
        guard let snapshot = snapshot(), snapshot.item(at: source)?.kind == .markdown else { return nil }
        return snapshot.fileURL(for: source)
    }

    static func digest(_ source: String) -> String {
        SHA256.hash(data: Data(source.utf8)).map { String(format: "%02x", $0) }.joined()
    }

}
