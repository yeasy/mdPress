import AppKit
import UniformTypeIdentifiers

@MainActor
final class UntitledMarkdown {
    static var title: String { words("Untitled", "无标题") }

    let editor = MarkdownEditorActions()
    var contents = MarkdownDraft()
    var isComposing = false
    /// The folder the save panel starts in: the one the draft was opened from.
    let directory: URL?

    init(directory: URL? = nil) { self.directory = directory }

    func save(in window: NSWindow) async -> URL? {
        let panel = NSSavePanel()
        panel.allowedContentTypes = [UTType(importedAs: "net.daringfireball.markdown", conformingTo: .plainText)]
        panel.nameFieldStringValue = Self.title + ".md"
        if let directory { panel.directoryURL = directory }
        guard await panel.beginSheetModal(for: window) == .OK, let destination = panel.url else { return nil }
        let url = destination.deletingLastPathComponent().resolvingSymlinksInPath()
            .appendingPathComponent(destination.lastPathComponent)
        do {
            try contents.saveNew(to: url)
            return url
        } catch {
            let alert = NSAlert()
            alert.messageText = words("Couldn’t save the Markdown draft.", "无法保存 Markdown 草稿。")
            switch error {
            case MarkdownDraft.Issue.tooLarge:
                alert.informativeText = words("The draft is larger than 8 MB.", "草稿超过 8 MB。")
            case let error as CocoaError where error.code == .fileWriteFileExists:
                alert.informativeText = words("A file already exists with that name. Choose a different name.",
                                              "已有同名文件，请使用其他名称。")
            default:
                alert.informativeText = words("Choose a writable folder and try again.", "请选择可写的文件夹后重试。")
            }
            await alert.beginSheetModal(for: window)
            return nil
        }
    }
}
