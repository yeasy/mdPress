import AppKit
import UniformTypeIdentifiers

@MainActor
final class UntitledMarkdown: ObservableObject {
    static var title: String { words("Untitled", "无标题") }

    let editor = MarkdownEditorActions()
    let liveActions = LiveMarkdownEditorActions()
    private(set) var showsSource = false
    /// The plain source editor stands in when Live Preview cannot load.
    private(set) var usesNativeEditor = false
    var caret = 0
    @Published var contents = MarkdownDraft()
    @Published var isComposing = false
    /// The folder the save panel starts in: the one the draft was opened from.
    let directory: URL?

    init(directory: URL? = nil) { self.directory = directory }

    func find(_ action: NSTextFinder.Action) {
        if usesNativeEditor { editor.find(action) } else { liveActions.find(action) }
    }

    /// Reads the text still in the live editor into `contents`.
    func synchronize() async -> Bool {
        guard !usesNativeEditor, liveActions.isReady else { return true }
        if await liveActions.synchronize() { return true }
        // Every edit was reported as it was made, so a failed page loses none.
        return usesNativeEditor
    }

    func toggleSource() {
        showsSource.toggle()
        guard usesNativeEditor, !showsSource else { return }
        // The live editor counts positions in text whose lines end in \n.
        contents.text = contents.text.replacingOccurrences(of: "\r\n", with: "\n").replacingOccurrences(of: "\r", with: "\n")
        caret = min(caret, contents.text.utf16.count)
        usesNativeEditor = false
    }

    func fallBackToSource() {
        usesNativeEditor = true
        showsSource = true
        isComposing = false
    }

    static func openLink(_ target: String) {
        guard let url = URL(string: target.trimmingCharacters(in: .whitespacesAndNewlines)),
              ["https", "http", "mailto"].contains(url.scheme?.lowercased()) else { return }
        NSWorkspace.shared.open(url)
    }

    /// Only suggest a title from the opening of the draft. Never use body text
    /// as a filename or scan a whole book on the main thread before showing Save.
    var suggestedFilename: String {
        let opening = String(contents.text.prefix(4096))
        let outline = NativeMarkdownHeadings.extract(opening, documentID: "", version: 0)
        return Self.filename(for: outline.headings.first(where: { $0.level == 1 })?.title ?? "")
    }

    static func filename(for title: String) -> String {
        let fallback = Self.title + ".md"
        let separators = CharacterSet(charactersIn: #"/\:*?"<>|"#).union(.controlCharacters)
        let trim = CharacterSet.whitespacesAndNewlines.union(CharacterSet(charactersIn: "."))
        let parts = title.components(separatedBy: separators).map { $0.trimmingCharacters(in: trim) }
        var stem = parts.filter { !$0.isEmpty }.joined(separator: " ")
        if stem.lowercased().hasSuffix(".md") { stem.removeLast(3) }
        while stem.utf8.count > 180 { stem.removeLast() }
        stem = stem.trimmingCharacters(in: trim)
        return stem.isEmpty ? fallback : stem + ".md"
    }

    /// A suggestion only. The exclusive write below also handles another
    /// application creating the file while the save sheet is open.
    static func availableFilename(_ filename: String, in directory: URL?) -> String {
        guard let directory else { return filename }
        let stem = (filename as NSString).deletingPathExtension
        let ext = (filename as NSString).pathExtension
        for index in 1...20 {
            let name = index == 1 ? filename : "\(stem) \(index)" + (ext.isEmpty ? "" : ".\(ext)")
            if !FileManager.default.fileExists(atPath: directory.appendingPathComponent(name).path) { return name }
        }
        return filename
    }

    func save(in window: NSWindow) async -> URL? {
        var name = suggestedFilename
        var folder = directory
        while true {
            let panel = NSSavePanel()
            panel.allowedContentTypes = [UTType(importedAs: "net.daringfireball.markdown", conformingTo: .plainText)]
            if let folder { panel.directoryURL = folder }
            panel.nameFieldStringValue = Self.availableFilename(name, in: panel.directoryURL)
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
                    await alert.beginSheetModal(for: window)
                    return nil
                case let error as CocoaError where error.code == .fileWriteFileExists:
                    alert.informativeText = words("“\(url.lastPathComponent)” already exists. The original file is unchanged.",
                                                  "“\(url.lastPathComponent)”已存在。原文件未被覆盖。")
                default:
                    alert.informativeText = words("Choose a writable folder and try again.", "请选择可写的文件夹后重试。")
                }
                alert.addButton(withTitle: words("Save As…", "另存为…"))
                alert.addButton(withTitle: words("Cancel", "取消")).keyEquivalent = "\u{1b}"
                guard await alert.beginSheetModal(for: window) == .alertFirstButtonReturn else { return nil }
                name = url.lastPathComponent
                folder = url.deletingLastPathComponent()
            }
        }
    }
}
