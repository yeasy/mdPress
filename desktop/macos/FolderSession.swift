import AppKit
import Combine
import UniformTypeIdentifiers

@MainActor
final class FolderSession: ObservableObject {
    enum Document {
        case none, loading, unavailable
        case markdown(URL), text(String), pdf(URL), external
    }

    let root: URL
    let reader = ReaderActions()
    @Published private(set) var snapshot: FolderProjectSnapshot?
    @Published private(set) var index: FolderProjectIndex?
    @Published private(set) var isIndexing = false
    @Published private(set) var document: Document = .none
    @Published private(set) var selected: FolderProjectItem?
    @Published private(set) var searchRequest: FolderSearchRequest?
    @Published private(set) var markdownDraft: MarkdownDraft?
    @Published private(set) var showsMarkdownSource = false
    @Published private(set) var usesNativeMarkdownEditor = false
    @Published private(set) var isComposingMarkdown = false
    @Published private(set) var markdownEditorIssue: String?
    @Published var issue: String?
    @Published var isOpeningBook = false

    var onMarkdownSave: (() -> Void)?
    var hasUnsavedMarkdown: Bool { markdownDraft?.isDirty == true }
    private(set) var state: FolderResumeState
    private(set) var markdownDestination: ReadingPosition?
    var filePosition: FolderFilePosition? { selected.flatMap { state.positions[$0.id] } }
    private let save: (FolderResumeState) -> Void
    private let executable: URL
    private var scanTask: Task<Void, Never>?
    private var indexTask: Task<Void, Never>?
    private var fileTask: Task<Void, Never>?
    private var fileEngine: DesktopExport?
    private var headingTask: Task<Void, Never>?
    private var headingEngine: DesktopExport?
    private var openingFile = false

    init(root: URL, state: FolderResumeState?, executable: URL, save: @escaping (FolderResumeState) -> Void) {
        self.root = root
        self.state = state ?? FolderResumeState()
        self.executable = executable
        self.save = save
    }

    func start(didScan: @escaping (FolderProjectSnapshot) -> Void) {
        scanTask?.cancel()
        let path = root
        let scanner = Task.detached(priority: .userInitiated) { try FolderProjectSnapshot.scan(in: path) }
        scanTask = Task { [weak self] in
            let result = await withTaskCancellationHandler { await scanner.result } onCancel: { scanner.cancel() }
            guard let self, !Task.isCancelled else { return }
            switch result {
            case .success(let snapshot):
                self.snapshot = snapshot
                didScan(snapshot)
                buildIndex(for: snapshot)
            case .failure:
                issue = words("This folder couldn’t be read. Choose it again or try another folder.",
                              "无法读取此文件夹。请重新选择，或打开其他文件夹。")
            }
        }
    }

    private func buildIndex(for snapshot: FolderProjectSnapshot) {
        indexTask?.cancel()
        isIndexing = true
        let builder = Task.detached(priority: .utility) { try FolderProjectIndex.build(for: snapshot) }
        indexTask = Task { [weak self] in
            let result = await withTaskCancellationHandler { await builder.result } onCancel: { builder.cancel() }
            guard let self, !Task.isCancelled else { return }
            isIndexing = false
            if case .success(let index) = result { self.index = index }
        }
    }

    func preferFiles(_ prefersFiles: Bool) {
        state.prefersFiles = prefersFiles
        save(state)
    }

    func restoreFile() {
        if let selected {
            if markdownDraft == nil, case .none = document { openFile(selected) }
            return
        }
        guard let snapshot, let file = state.file else { return }
        guard let item = snapshot.item(at: file), item.kind != .folder else {
            issue = words("The previously opened file couldn’t be found. Choose a file to continue.",
                          "找不到上次打开的文件。请选择一个文件继续。")
            return
        }
        openFile(item)
    }

    func adaptLegacyPosition(_ position: ReadingPosition) {
        guard state.file == nil, let snapshot else { return }
        let matches = snapshot.files.filter { item in
            guard item.kind == .markdown else { return false }
            let path = item.relativePath as NSString
            if path.deletingPathExtension + ".html" == position.chapter { return true }
            guard path.lastPathComponent.lowercased() == "readme.md" else { return false }
            let parent = path.deletingLastPathComponent
            return (parent.isEmpty ? "index.html" : parent + "/index.html") == position.chapter
        }
        guard matches.count == 1 else { return }
        let path = matches[0].relativePath
        state.file = path
        state.positions[path] = FolderFilePosition(markdown: position)
    }

    func openLink(_ path: String, fragment: String?) {
        guard let item = snapshot?.item(at: path), item.kind == .markdown else { return }
        openFile(item, heading: fragment)
    }

    func openInDefaultApp() {
        guard let file = selected?.relativePath, let url = snapshot?.fileURL(for: file), NSWorkspace.shared.open(url) else {
            issue = words("The file couldn’t be opened in another app.", "无法用其他应用打开此文件。")
            return
        }
    }

    func beginEditingMarkdown() {
        guard let selected, selected.kind == .markdown, !openingFile, !isOpeningBook else { return }
        if markdownDraft != nil {
            showsMarkdownSource = true
        } else {
            openFile(selected, editing: true)
        }
    }

    func createMarkdown() {
        guard let snapshot, !isOpeningBook else { return }
        let panel = NSSavePanel()
        panel.title = words("New Markdown File", "新建 Markdown 文件")
        panel.prompt = words("Create", "创建")
        panel.allowedContentTypes = [UTType(filenameExtension: "md"), UTType(filenameExtension: "markdown")].compactMap { $0 }
        panel.nameFieldStringValue = words("Untitled.md", "无标题.md")
        panel.directoryURL = selected.flatMap { snapshot.fileURL(for: $0.relativePath) }?.deletingLastPathComponent() ?? root
        panel.canCreateDirectories = false
        guard panel.runModal() == .OK, let destination = panel.url, !isOpeningBook else { return }

        let directory = destination.deletingLastPathComponent().standardizedFileURL.pathComponents
        let project = root.pathComponents
        let subfolder = directory.dropFirst(project.count).joined(separator: "/")
        guard directory.starts(with: project), subfolder.isEmpty || snapshot.item(at: subfolder)?.kind == .folder else {
            issue = words("Choose the project folder or a folder shown in the sidebar.", "请选择项目文件夹或侧栏中的子文件夹。")
            return
        }
        guard resolveUnsavedChanges() else { return }
        do {
            let path = try MarkdownDraft.create(at: destination, in: root)
            clearEditor()
            issue = nil
            onMarkdownSave?()
            start { [weak self] snapshot in
                guard let self else { return }
                guard let file = snapshot.item(at: path) else {
                    issue = words("The file was created. Reopen the folder to find it.", "文件已创建。请重新打开文件夹查找。")
                    return
                }
                openFile(file, editing: true)
            }
        } catch let error as CocoaError where error.code == .fileWriteFileExists {
            issue = words("A file already exists with that name. Choose another name.", "已有同名文件，请使用其他名称。")
        } catch MarkdownDraft.Issue.invalidLocation {
            issue = words("Choose a visible Markdown file name inside the project.", "请在项目内输入一个可见的 Markdown 文件名。")
        } catch {
            issue = words("Couldn’t create the file. Check the folder’s write permissions and try again.",
                          "无法创建文件。请检查文件夹的写入权限后重试。")
        }
    }

    func updateMarkdown(_ text: String) {
        markdownDraft?.text = text
    }

    func updateLiveMarkdown(_ text: String) {
        markdownDraft?.updateFromLivePreview(text)
    }

    func setMarkdownComposition(_ composing: Bool) {
        if composing != isComposingMarkdown { isComposingMarkdown = composing }
    }

    func fallBackToMarkdownSource() {
        guard markdownDraft != nil else { return }
        usesNativeMarkdownEditor = true
        showsMarkdownSource = true
        setMarkdownComposition(false)
        markdownEditorIssue = words("Live Preview couldn’t open. You can keep editing in Source.", "实时预览无法打开，可以继续编辑源码。")
    }

    func openLiveLink(_ target: String) {
        guard let current = selected, let snapshot,
              let link = URLComponents(string: target.trimmingCharacters(in: .whitespacesAndNewlines)),
              link.host == nil || link.scheme != nil else { return }
        if let scheme = link.scheme?.lowercased() {
            if ["https", "http", "mailto"].contains(scheme), let url = link.url { NSWorkspace.shared.open(url) }
            return
        }
        if let item = link.path.isEmpty ? current : snapshot.resolveLink(link.path, from: current.relativePath) {
            openFile(item, heading: link.fragment)
        }
    }

    func resolveLiveImage(_ target: String) -> URL? {
        guard let current = selected, let snapshot,
              let link = URLComponents(string: target), link.scheme == nil, link.host == nil, !link.path.isEmpty,
              let item = snapshot.resolveLink(link.path, from: current.relativePath) else { return nil }
        return snapshot.fileURL(for: item.relativePath)
    }

    @discardableResult
    func saveMarkdown() -> Bool {
        guard var draft = markdownDraft, draft.isDirty else { return true }
        do {
            guard let snapshot, let selected, let url = snapshot.fileURL(for: selected.relativePath) else {
                throw CocoaError(.fileNoSuchFile)
            }
            try draft.save(to: url)
            markdownDraft = draft
            markdownEditorIssue = nil
            buildIndex(for: snapshot)
            onMarkdownSave?()
            return true
        } catch MarkdownDraft.Issue.changedOnDisk {
            markdownEditorIssue = words("This file changed on disk. Copy your draft before reopening the updated file.",
                                        "此文件已在磁盘上被修改。请先复制草稿，再重新打开更新后的文件。")
        } catch MarkdownDraft.Issue.tooLarge {
            markdownEditorIssue = words("The built-in editor can save Markdown files up to 8 MB.", "内置编辑器可保存不超过 8 MB 的 Markdown 文件。")
        } catch {
            markdownEditorIssue = words("Couldn’t save this file. Check that it still exists and you can write to it.",
                                        "无法保存。请确认文件仍然存在，且你有写入权限。")
        }
        return false
    }

    func finishEditing() -> Bool {
        guard resolveUnsavedChanges() else { return false }
        clearEditor()
        return true
    }

    private func resolveUnsavedChanges() -> Bool {
        guard !isComposingMarkdown else { return false }
        guard hasUnsavedMarkdown else { return true }
        let alert = NSAlert()
        let name = selected?.name ?? words("Markdown file", "Markdown 文件")
        alert.messageText = words("Save changes to “\(name)”?", "保存对“\(name)”的修改？")
        alert.informativeText = words("Your edits will be lost if you discard them.", "如果放弃，尚未保存的修改将丢失。")
        alert.addButton(withTitle: words("Save", "保存"))
        alert.addButton(withTitle: words("Cancel", "取消")).keyEquivalent = "\u{1b}"
        alert.addButton(withTitle: words("Discard Changes", "放弃修改")).hasDestructiveAction = true
        switch alert.runModal() {
        case .alertFirstButtonReturn: return saveMarkdown()
        case .alertThirdButtonReturn: return true
        default: return false
        }
    }

    private func clearEditor() {
        markdownDraft = nil
        showsMarkdownSource = false
        usesNativeMarkdownEditor = false
        markdownEditorIssue = nil
    }

    func showMarkdownPreview() {
        guard let selected, !isComposingMarkdown else { return }
        if markdownDraft != nil, !usesNativeMarkdownEditor {
            showsMarkdownSource = false
        } else {
            openFile(selected, rendered: true)
        }
    }

    @discardableResult
    func openFile(_ item: FolderProjectItem, heading: String? = nil, hit: FolderSearchHit? = nil, editing: Bool = false,
                  rendered: Bool = false) -> Bool {
        guard item.kind != .folder, !editing || item.kind == .markdown,
              let url = snapshot?.fileURL(for: item.relativePath) else {
            issue = words("This file is no longer available.", "此文件已不可用。")
            return false
        }
        let target = heading.map { ReadingPosition(chapter: "index.html", anchor: $0, offset: 1) }
        let search = hit.map { FolderSearchRequest(hit: $0) }
        if selected?.id == item.id, let draft = markdownDraft, !rendered {
            updateEditorDestination(search: search, heading: heading, item: item, draft: draft)
            return true
        }
        guard finishEditing() else { return false }
        if selected?.id == item.id, !openingFile, !editing, !rendered {
            switch document {
            case .none, .unavailable: break
            default:
                searchRequest = search
                if let target {
                    markdownDestination = target
                    reader.navigate(to: target) { [weak self] didNavigate in
                        if didNavigate, self?.markdownDestination == target { self?.markdownDestination = nil }
                    }
                }
                return true
            }
        }

        fileTask?.cancel()
        fileEngine?.cancel()
        cancelHeadingLookup()
        let project = root
        let renderedBefore = markdownDirectory
        let engine = DesktopExport(executable: executable)
        fileEngine = engine
        openingFile = true
        fileTask = Task { [weak self] in
            guard let self else { return }
            defer { if !Task.isCancelled { openingFile = false } }
            if renderedBefore != nil { await checkpoint() }
            guard !Task.isCancelled else { return }
            state.file = item.relativePath
            markdownDestination = target
            searchRequest = search
            selected = item
            document = .loading
            save(state)
            if let renderedBefore { removePreview(renderedBefore) }
            do {
                switch item.kind {
                case .markdown:
                    if !rendered {
                        let loader = Task.detached(priority: .userInitiated) { try MarkdownDraft(contentsOf: url) }
                        let result = await withTaskCancellationHandler { await loader.result } onCancel: { loader.cancel() }
                        guard !Task.isCancelled else { return }
                        switch result {
                        case .success(let draft):
                            usesNativeMarkdownEditor = !draft.supportsLivePreview
                            showsMarkdownSource = usesNativeMarkdownEditor
                            updateEditorDestination(search: search, heading: heading, item: item, draft: draft)
                            document = .none
                            markdownDraft = draft
                            return
                        case .failure(let error):
                            markdownEditorIssue = markdownOpenError(error)
                        }
                    }
                    let preview = try await engine.makeFilePreview(project: project, file: item.relativePath)
                    if Task.isCancelled { removePreview(preview); return }
                    document = .markdown(preview)
                case .text, .table:
                    let reader = Task.detached(priority: .userInitiated) { try Self.readText(url) }
                    let value = await withTaskCancellationHandler { await reader.result } onCancel: { reader.cancel() }
                    guard !Task.isCancelled else { return }
                    document = try value.get().map(Document.text) ?? .external
                case .pdf:
                    document = .pdf(url)
                case .other:
                    document = .external
                case .folder:
                    document = .none
                }
            } catch {
                guard !Task.isCancelled else { return }
                if editing { markdownEditorIssue = markdownOpenError(error) }
                document = .unavailable
            }
        }
        return true
    }

    private func updateEditorDestination(search: FolderSearchRequest?, heading: String?, item: FolderProjectItem, draft: MarkdownDraft) {
        cancelHeadingLookup()
        if let search {
            searchRequest = usesNativeMarkdownEditor ? search : draft.liveSearch(search)
            return
        }
        guard let heading, !heading.isEmpty else { return }
        let engine = DesktopExport(executable: executable)
        headingEngine = engine
        headingTask = Task { [weak self] in
            let line = try? await engine.headingLine(heading, in: draft.liveText)
            guard let self, !Task.isCancelled, selected?.id == item.id,
                  let line, let current = markdownDraft, current.text == draft.text else { return }
            let source = usesNativeMarkdownEditor ? current.text : current.liveText
            searchRequest = FolderProjectIndex.hit(at: line, in: source).map { FolderSearchRequest(hit: $0) }
        }
    }

    private func cancelHeadingLookup() {
        headingTask?.cancel()
        headingEngine?.cancel()
        headingTask = nil
        headingEngine = nil
    }

    private func markdownOpenError(_ error: Error) -> String {
        switch error {
        case MarkdownDraft.Issue.unsupportedEncoding:
            words("The built-in editor opens Markdown saved as UTF-8.", "内置编辑器支持 UTF-8 编码的 Markdown 文件。")
        case MarkdownDraft.Issue.tooLarge:
            words("The built-in editor opens Markdown files up to 8 MB.", "内置编辑器可打开不超过 8 MB 的 Markdown 文件。")
        default:
            words("Couldn’t read the Markdown source. Check the file in Finder and try again.",
                  "无法读取 Markdown 源码。请在访达中检查文件后重试。")
        }
    }

    func remember(_ position: ReadingPosition, in directory: URL) {
        guard markdownDirectory == directory, let file = selected?.id else { return }
        markdownDestination = nil
        guard state.positions[file]?.markdown != position else { return }
        state.positions[file, default: FolderFilePosition()].markdown = position
        save(state)
    }

    func rememberPDF(_ position: FolderPDFPosition, for file: String) {
        guard selected?.id == file, state.positions[file]?.pdf != position else { return }
        state.positions[file, default: FolderFilePosition()].pdf = position
        save(state)
    }

    func rememberText(_ fraction: Double, for file: String) {
        guard selected?.id == file, (0...1).contains(fraction), state.positions[file]?.text != fraction else { return }
        state.positions[file, default: FolderFilePosition()].text = fraction
        save(state)
    }

    func rememberLiveScroll(_ fraction: Double, for file: String) {
        guard selected?.id == file, markdownDraft != nil, (0...1).contains(fraction),
              state.positions[file]?.liveScroll != fraction else { return }
        state.positions[file, default: FolderFilePosition()].liveScroll = fraction
        save(state)
    }

    func checkpoint() async {
        guard let directory = markdownDirectory, let position = await reader.captureBookmarkPosition() else { return }
        remember(position, in: directory)
    }

    func finishReading(_ completion: @escaping () -> Void) {
        guard let directory = markdownDirectory else { completion(); return }
        reader.capturePosition(includePassage: true) { [weak self] position in
            if let position { self?.remember(position, in: directory) }
            completion()
        }
    }

    func close() {
        scanTask?.cancel()
        indexTask?.cancel()
        fileTask?.cancel()
        fileEngine?.cancel()
        cancelHeadingLookup()
        if let rendered = markdownDirectory { removePreview(rendered) }
    }

    private var markdownDirectory: URL? {
        if case .markdown(let directory) = document { return directory }
        return nil
    }

    private func removePreview(_ directory: URL) {
        try? FileManager.default.removeItem(at: directory.deletingLastPathComponent())
    }

    private nonisolated static func readText(_ url: URL) throws -> String? {
        let values = try url.resourceValues(forKeys: [.fileSizeKey, .isRegularFileKey])
        guard values.isRegularFile == true, (values.fileSize ?? Int.max) <= 2 * 1024 * 1024 else { return nil }
        try Task.checkCancellation()
        let data = try Data(contentsOf: url, options: .mappedIfSafe)
        if let value = String(data: data, encoding: .utf8) { return value }
        if data.starts(with: [0xFF, 0xFE]) || data.starts(with: [0xFE, 0xFF]) {
            return String(data: data, encoding: .utf16)
        }
        return nil
    }
}
