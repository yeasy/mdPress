import AppKit
import Combine
import UniformTypeIdentifiers

@MainActor
final class FolderSession: ObservableObject {
    let pdfSearch = FolderPDFSearch()
    enum Document {
        case none, loading, unavailable
        case markdown(URL), text(String), pdf(URL), external
    }

    private struct ChapterDraft {
        let draft: MarkdownDraft?
        let source: Bool
    }

    struct DiskComparison: Identifiable {
        let id = UUID()
        let file: String
        let draft: String?
        let diskDraft: MarkdownDraft?
        let baseline: String?
        let isRendered: Bool
        let canResolve: Bool
        let requiresReview: Bool
        var disk: String? { diskDraft?.text }
    }

    private enum SourceChange {
        case savedInApp(ReaderSourceMonitor.Revision?)
        case external
    }

    let root: URL
    let reader = ReaderActions()
    let sourceActions = MarkdownEditorActions()
    let liveActions = LiveMarkdownEditorActions()
    @Published private(set) var snapshot: FolderProjectSnapshot?
    @Published private(set) var index: FolderProjectIndex?
    @Published private(set) var isIndexing = false
    @Published private(set) var document: Document = .none
    @Published private(set) var selected: FolderProjectItem? {
        didSet { selectedRevision = selected.flatMap(currentRevision(of:)) }
    }
    /// The open file as last read or written, to find it again after a move.
    private var selectedRevision: ReaderSourceMonitor.Revision?
    /// The open file is gone from disk: moved, renamed or deleted outside mdPress.
    @Published private(set) var diskVersionMissing = false
    @Published private(set) var searchRequest: FolderSearchRequest?
    /// One-shot PDF page/quote navigation triggered by a knowledge base citation.
    @Published private(set) var pdfJump: FolderPDFJump?
    /// The open Markdown file as edited. Not @Published: typing changes it many
    /// times a second, and the whole window observes this session through
    /// Workspace, so every keystroke re-evaluated every view in it. Assigning a
    /// draft publishes; typed text goes through `applyTypedText`, which
    /// publishes only when the draft turns dirty or clean and otherwise counts
    /// the edit in `edits` for the views that show the live text.
    private(set) var markdownDraft: MarkdownDraft? {
        get { draftStorage }
        set {
            objectWillChange.send()
            draftStorage = newValue
            edits.count &+= 1
        }
    }
    private var draftStorage: MarkdownDraft?
    /// Changes with every edit to the open draft, typed or not.
    let edits = MarkdownDraftEdits()
    @Published private(set) var openChapters: [FolderProjectItem] = []
    @Published private(set) var showsMarkdownSource = false
    /// Only a source editor opened from a rendered book returns to that book.
    private(set) var sourceBookPosition: BookSourcePosition?
    @Published private(set) var usesNativeMarkdownEditor = false
    @Published private(set) var isComposingMarkdown = false
    @Published private(set) var autosaveEnabled: Bool
    @Published private(set) var markdownEditorIssue: String?
    @Published private(set) var hasDiskConflict = false
    @Published var diskComparison: DiskComparison?
    @Published private(set) var recoverableDrafts: [MarkdownDraftRecovery.Candidate] = []
    @Published private(set) var editorRevision = 0
    private(set) var editorFocusAfterReload: Bool?
    @Published var issue: String?
    @Published var isOpeningBook = false

    var onMarkdownSaved: ((URL, ReaderSourceMonitor.Revision?) -> Void)?
    var onAutomaticSave: (() -> Void)?
    var hasUnsavedMarkdown: Bool { openChapters.contains { isChapterDirty($0.id) } }
    var hasActiveChanges: Bool { markdownDraft?.isDirty == true }
    var canReloadChangedSource: Bool {
        guard hasDiskConflict, !hasActiveChanges, !isComposingMarkdown, let file = selected?.id else { return false }
        return snapshot?.fileURL(for: file) != nil
    }
    private(set) var state: FolderResumeState
    private(set) var markdownDestination: ReadingPosition?
    var filePosition: FolderFilePosition? { selected.flatMap { state.positions[$0.id] } }
    private let save: (FolderResumeState) -> Void
    private let executable: URL
    private let recovery: MarkdownDraftRecovery
    private var keptInlineFiles = Set<String>()
    private var parkedDrafts: [String: ChapterDraft] = [:]
    private var pendingRecovery: [String: MarkdownDraft] = [:]
    private var recoveryTask: Task<Void, Never>?
    private var autosaveTask: Task<Void, Never>?
    private var pendingAutosaveFile: String?
    private var pausedAutosaveFiles = Set<String>()
    private var sourceRefreshTask: Task<Void, Never>?
    private var pendingSourceRefresh: (file: String, change: SourceChange)?
    private var renderedSource: MarkdownDraft?
    private var editorSynchronized = false
    private var caretSaveTask: Task<Void, Never>?
    private var approvedToClose = false
    private var scanTask: Task<Void, Never>?
    private var isScanning = false
    private var rescanRequested = false
    private var indexTask: Task<Void, Never>?
    private var versionComparison: Task<Void, Never>?
    private var fileTask: Task<Void, Never>?
    private var fileEngine: DesktopExport?
    private var headingTask: Task<Void, Never>?
    private var headingEngine: DesktopExport?
    private var openingFile = false
    @Published private(set) var rootExportLanguage: String?

    init(root: URL, state: FolderResumeState?, executable: URL, recoveryStorage: URL? = nil,
         recoveryOwner: MarkdownDraftRecovery.Owner? = nil, autosaveEnabled: Bool = true,
         save: @escaping (FolderResumeState) -> Void) {
        self.root = root
        self.state = state ?? FolderResumeState()
        self.executable = executable
        self.save = save
        self.autosaveEnabled = autosaveEnabled
        recovery = MarkdownDraftRecovery(root: root, storage: recoveryStorage, owner: recoveryOwner)
    }

    func start(didScan: @escaping (FolderProjectSnapshot) -> Void) {
        scanTask?.cancel()
        isScanning = true
        let path = root
        let engine = executable
        let scanner = Task.detached(priority: .userInitiated) { try FolderProjectSnapshot.scan(in: path) }
        scanTask = Task { [weak self] in
            let result = await withTaskCancellationHandler { await scanner.result } onCancel: { scanner.cancel() }
            var language: String?
            if case .success(let snapshot) = result, snapshot.bookCandidate == .multilingual {
                language = try? await DesktopExport(executable: engine).rootLanguageName(in: path)
            }
            guard let self, !Task.isCancelled else { return }
            isScanning = false
            defer {
                if rescanRequested {
                    rescanRequested = false
                    start { _ in }
                }
            }
            switch result {
            case .success(let snapshot):
                let previous = self.snapshot
                rootExportLanguage = language
                self.snapshot = snapshot
                followMovedSelection(in: snapshot)
                let chapters = self.state.openChapters ?? []
                self.openChapters = chapters.compactMap { file in
                    if let item = snapshot.item(at: file), item.kind == .markdown { return item }
                    // The active editor can hold the only copy before recovery is flushed.
                    if self.selected?.id == file || self.parkedDrafts[file]?.draft != nil || self.recovery.contains(file) {
                        return .missingDraft(at: file)
                    }
                    return nil
                }
                // A file notification can arrive before the scanner rediscovers this path.
                if let file = selected?.id, previous?.item(at: file) == nil, snapshot.item(at: file)?.kind == .markdown {
                    pendingSourceRefresh = (file, .external)
                    refreshChangedSource()
                }
                didScan(snapshot)
                buildIndex(for: snapshot)
            case .failure:
                issue = words("This folder couldn’t be read. Choose it again or try another folder.",
                              "无法读取此文件夹。请重新选择，或打开其他文件夹。")
            }
        }
    }

    /// Reads the folder again after files changed outside the app. A scan
    /// already running finishes first, so whoever started it still hears back.
    func rescan() {
        guard !isScanning else {
            rescanRequested = true
            return
        }
        start { _ in }
    }

    func refreshIndex() {
        if let snapshot { buildIndex(for: snapshot) }
    }

    private func buildIndex(for snapshot: FolderProjectSnapshot) {
        indexTask?.cancel()
        isIndexing = true
        let builder = Task.detached(priority: .utility) { try FolderProjectIndex.build(for: snapshot) }
        indexTask = Task { [weak self] in
            let result = await withTaskCancellationHandler { await builder.result } onCancel: { builder.cancel() }
            guard let self, !Task.isCancelled else { return }
            isIndexing = false
            if case .success(let index) = result {
                keepReplacedVersions(from: self.index, to: index)
                self.index = index
            }
        }
    }

    /// Another app can change any file here, open or not. The last index still
    /// has the text it replaced.
    private func keepReplacedVersions(from old: FolderProjectIndex?, to new: FolderProjectIndex) {
        guard let history = LocalHistory.shared else { return }
        guard let old else {
            history.projectOpened(root)
            return
        }
        let root = root
        let comparison = versionComparison
        versionComparison = Task.detached(priority: .utility) {
            await comparison?.value
            let (changed, created) = old.markdownChanges(to: new)
            history.projectChanged(changed, created: created, in: root)
        }
    }

    func restoreFile() {
        if let selected {
            if case .none = document, selectedRevision != currentRevision(of: selected) ||
               (markdownDraft?.isDirty != true && (markdownDraft == nil || recovery.hasOwnDraft(selected.id))) {
                openFile(selected)
            }
            return
        }
        guard let snapshot, let file = state.file else {
            if let chapter = openChapters.last { openFile(chapter) }
            return
        }
        guard let item = snapshot.item(at: file) ?? openChapters.first(where: { $0.id == file }), item.kind != .folder else {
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
        guard let item = snapshot?.item(at: path), item.kind == .markdown || item.kind == .pdf || item.kind == .text else { return }
        openFile(item, heading: fragment)
    }

    /// Returns true only if a matched passage opens in this window; opening
    /// an external file must not change the visible workspace.
    @discardableResult
    func openKnowledgeMatch(_ match: BookPassageIndex.Match) -> Bool {
        let path = match.passage.chapter
        if let item = snapshot?.item(at: path) {
            switch item.kind {
            case .pdf:
                guard openFile(item) else { return false }
                let pageIndex = max(0, (match.passage.page ?? 1) - 1)
                pdfJump = FolderPDFJump(page: pageIndex, quote: match.quote)
                return true
            case .markdown:
                return openFile(item, heading: match.passage.anchor)
            case .text, .table:
                return openFile(item)
            case .other:
                if let url = snapshot?.fileURL(for: path) {
                    NSWorkspace.shared.open(url)
                }
                return false
            case .folder:
                return false
            }
        }
        let url = root.appendingPathComponent(path)
        if FileManager.default.fileExists(atPath: url.path) {
            NSWorkspace.shared.open(url)
        }
        return false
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
            openFile(selected, editing: true, sourceMode: true)
        }
    }

    func editRenderedMarkdown(_ target: ReaderEditTarget) {
        guard !openingFile, !isOpeningBook, let item = selected,
              item.kind == .markdown, item.relativePath == target.source else { return }
        openFile(item, heading: target.heading, editing: true, sourceMode: false, editTarget: target)
    }

    /// Use the actual editor, including its undo stack, composition guard and
    /// saved caret. Opening a file and mounting its editor finish separately.
    func insertExcerpt(_ markdown: String, in file: String, stillOpen: () -> Bool) async -> Bool {
        await fileTask?.value
        let deadline = ContinuousClock.now + .seconds(5)
        while !Task.isCancelled, stillOpen(), selected?.id == file, markdownDraft != nil,
              !openingFile, !isComposingMarkdown, !diskVersionMissing, !hasDiskConflict {
            if usesNativeMarkdownEditor, sourceActions.documentID == file {
                return sourceActions.insertMarkdown(markdown, in: file, block: true)
            }
            if !usesNativeMarkdownEditor, liveActions.readyFile == file {
                return await liveActions.insertMarkdown(markdown, in: file, block: true)
            }
            guard ContinuousClock.now < deadline else { break }
            try? await Task.sleep(for: .milliseconds(30))
        }
        return false
    }

    /// The folder of the open file, or the project's top level.
    var newFileDirectory: URL {
        selected.flatMap { snapshot?.fileURL(for: $0.relativePath) }?.deletingLastPathComponent() ?? root
    }

    func createMarkdown(onCreate: @escaping (FolderProjectItem) -> Void) {
        guard snapshot != nil, !isOpeningBook else { return }
        let panel = NSSavePanel()
        panel.title = words("New Markdown File", "新建 Markdown 文件")
        panel.prompt = words("Create", "创建")
        panel.allowedContentTypes = [UTType(filenameExtension: "md"), UTType(filenameExtension: "markdown")].compactMap { $0 }
        panel.nameFieldStringValue = words("Untitled.md", "无标题.md")
        panel.directoryURL = newFileDirectory
        panel.canCreateDirectories = false
        guard panel.runModal() == .OK, let destination = panel.url, !isOpeningBook else { return }
        create(at: destination, onCreate: onCreate)
    }

    /// Creates an empty Markdown file beside the open file, named like
    /// "Untitled 2.md" so it never replaces one, without asking where.
    func createUntitledMarkdown(onCreate: @escaping (FolderProjectItem) -> Void) {
        guard !isOpeningBook else { return }
        let directory = newFileDirectory
        let base = UntitledMarkdown.title
        var number = 1
        var destination = directory.appendingPathComponent(base + ".md")
        while FileManager.default.fileExists(atPath: destination.path) {
            number += 1
            destination = directory.appendingPathComponent("\(base) \(number).md")
        }
        create(at: destination, onCreate: onCreate)
    }

    private func create(at destination: URL, onCreate: @escaping (FolderProjectItem) -> Void) {
        guard let snapshot else { return }
        let directory = destination.deletingLastPathComponent().standardizedFileURL.pathComponents
        let project = root.pathComponents
        let subfolder = directory.dropFirst(project.count).joined(separator: "/")
        guard directory.starts(with: project), subfolder.isEmpty || snapshot.item(at: subfolder)?.kind == .folder else {
            issue = words("Choose the project folder or a folder shown in the sidebar.", "请选择项目文件夹或侧栏中的子文件夹。")
            return
        }
        guard !isComposingMarkdown else { return }
        do {
            let path = try MarkdownDraft.create(at: destination, in: root)
            issue = nil
            let source = destination.standardizedFileURL
            onMarkdownSaved?(source, ReaderSourceMonitor.Revision.read(at: source))
            start { [weak self] snapshot in
                guard let self else { return }
                guard let file = snapshot.item(at: path) else {
                    issue = words("The file was created. Reopen the folder to find it.", "文件已创建。请重新打开文件夹查找。")
                    return
                }
                onCreate(file)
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

    /// Asks for a name and creates a folder next to the open file, or at the
    /// project's top level, then reports its path once the sidebar lists it.
    func createFolder(onCreate: @escaping (String) -> Void) {
        guard snapshot != nil, !isOpeningBook else { return }
        let parent = selected.map { ($0.relativePath as NSString).deletingLastPathComponent } ?? ""
        let alert = NSAlert()
        alert.messageText = words("New Folder", "新建文件夹")
        alert.informativeText = parent.isEmpty ? words("In the project folder", "位于项目文件夹")
            : words("In \(parent)", "位于 \(parent)")
        let field = NSTextField(string: words("Untitled Folder", "未命名文件夹"))
        field.frame = NSRect(x: 0, y: 0, width: 260, height: 24)
        alert.accessoryView = field
        alert.addButton(withTitle: words("Create", "创建"))
        alert.addButton(withTitle: words("Cancel", "取消"))
        alert.window.initialFirstResponder = field
        guard alert.runModal() == .alertFirstButtonReturn, !isOpeningBook else { return }
        let name = field.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !name.isEmpty, !name.hasPrefix("."), !name.contains("/"), !name.contains(":") else {
            issue = words("Enter a folder name without “/” or “:”, not starting with a period.",
                          "请输入不含“/”或“:”、且不以句点开头的文件夹名称。")
            return
        }
        let path = parent.isEmpty ? name : "\(parent)/\(name)"
        do {
            try FileManager.default.createDirectory(at: root.appendingPathComponent(path, isDirectory: true),
                                                    withIntermediateDirectories: false)
            issue = nil
            start { _ in onCreate(path) }
        } catch let error as CocoaError where error.code == .fileWriteFileExists {
            issue = words("A file or folder already has that name. Choose another name.", "已有同名文件或文件夹，请使用其他名称。")
        } catch {
            issue = words("Couldn’t create the folder. Check the folder’s write permissions and try again.",
                          "无法创建文件夹。请检查写入权限后重试。")
        }
    }

    func updateMarkdown(_ text: String) {
        applyTypedText { $0.text = text }
        editorChanged()
    }

    func updateLiveMarkdown(_ text: String) {
        applyTypedText { $0.updateFromLivePreview(text) }
        editorChanged()
    }

    /// Takes text from the editor, which already shows it: views that only
    /// need to know whether there are unsaved changes hear about the first
    /// edit and about an undo back to the saved text, not about each key.
    private func applyTypedText(_ edit: (inout MarkdownDraft) -> Void) {
        guard var draft = draftStorage else { return }
        let wasDirty = draft.isDirty
        edit(&draft)
        if draft.isDirty != wasDirty { objectWillChange.send() }
        draftStorage = draft
        edits.count &+= 1
    }

    func setMarkdownComposition(_ composing: Bool) {
        guard composing != isComposingMarkdown else { return }
        isComposingMarkdown = composing
        if composing { stopAutosaveTimer() }
        editorChanged()
    }

    private func editorChanged() {
        editorSynchronized = false
        guard !isComposingMarkdown else { return }
        // Undoing the entire interrupted edit leaves no draft that needs review.
        if let file = selected?.id, pausedAutosaveFiles.contains(file), !hasDiskConflict, !hasActiveChanges {
            pausedAutosaveFiles.remove(file)
            markdownEditorIssue = nil
        }
        scheduleRecovery()
        scheduleAutosave()
        refreshChangedSource()
    }

    func setAutosaveEnabled(_ enabled: Bool) {
        guard enabled != autosaveEnabled else { return }
        autosaveEnabled = enabled
        scheduleAutosave()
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
              // Some books write image paths from their root, as a build also accepts.
              let item = snapshot.resolveLink(link.path, from: current.relativePath) ?? snapshot.resolveLink("/" + link.path, from: current.relativePath)
        else { return nil }
        return snapshot.fileURL(for: item.relativePath)
    }

    @discardableResult
    func saveMarkdown(replacing reviewed: MarkdownDraft? = nil) -> Bool {
        guard let file = selected?.id, var draft = markdownDraft, draft.isDirty else { return true }
        guard !isComposingMarkdown else { return false }
        stopAutosaveTimer()
        pendingAutosaveFile = nil
        if let reviewed, !keepBeforeLosing(reviewed.savedVersion, of: file, origin: .overwritten) { return false }
        do {
            try saveDraft(&draft, at: file, replacing: reviewed)
            markdownDraft = draft
            pausedAutosaveFiles.remove(file)
            hasDiskConflict = false
            diskVersionMissing = false
            markdownEditorIssue = nil
            return true
        } catch MarkdownDraft.Issue.changedOnDisk {
            showDiskConflict()
        } catch MarkdownDraft.Issue.tooLarge {
            markdownEditorIssue = words("The built-in editor can save Markdown files up to 8 MB.", "内置编辑器可保存不超过 8 MB 的 Markdown 文件。")
        } catch {
            markdownEditorIssue = words("Couldn’t save this file. Check that it still exists and you can write to it.",
                                        "无法保存。请确认文件仍然存在，且你有写入权限。")
        }
        pausedAutosaveFiles.insert(file)
        return false
    }

    private func saveDraft(_ draft: inout MarkdownDraft, at file: String, replacing reviewed: MarkdownDraft? = nil) throws {
        guard let snapshot, let url = snapshot.fileURL(for: file) else { throw MarkdownDraft.Issue.changedOnDisk }
        let revision = try draft.save(to: url, replacing: reviewed)
        if selected?.id == file, let revision { selectedRevision = revision }
        keptInlineFiles.remove(file)
        pendingRecovery[file] = nil
        do { try recovery.remove(file) }
        catch { pendingRecovery[file] = draft }
        if file == "LANGS.md" { rescan() } else { buildIndex(for: snapshot) }
        onMarkdownSaved?(url, revision)
    }

    private func showDiskConflict() {
        stopAutosaveTimer()
        pendingAutosaveFile = nil
        if let file = selected?.id { pausedAutosaveFiles.insert(file) }
        hasDiskConflict = true
        let name = selected?.name ?? ""
        diskVersionMissing = selected.map { readSource($0.id) == nil } ?? false
        if diskVersionMissing {
            markdownEditorIssue = hasActiveChanges
                ? words("“\(name)” was moved or deleted outside mdPress. Save your draft as a copy to keep it.",
                        "“\(name)”已在外部被移动或删除。要保留草稿，请另存为副本。")
                : words("“\(name)” was moved or deleted outside mdPress.", "“\(name)”已在外部被移动或删除。")
        } else {
            markdownEditorIssue = hasActiveChanges
                ? words("“\(name)” changed outside mdPress while you have unsaved changes here. Which version do you want to keep?",
                        "“\(name)”在外部被修改，而这里还有未保存的修改。要保留哪个版本？")
                : words("The file on disk changed. Review the changes or reload from disk.",
                        "磁盘上的文件已变动。可以查看改动，或从磁盘重新载入。")
        }
    }

    /// Keeps the unsaved draft and writes it over the version changed outside mdPress.
    func keepDraftOverDisk() {
        guard hasDiskConflict, !diskVersionMissing, hasActiveChanges, let file = selected?.id else { return }
        Task { [weak self] in
            guard let self, await synchronizeActiveEditor(), selected?.id == file, hasDiskConflict else { return }
            guard let disk = readSource(file) else {
                showDiskConflict()
                return
            }
            if saveMarkdown(replacing: disk) { diskComparison = nil }
        }
    }

    /// Drops the unsaved draft and shows the version changed outside mdPress.
    func useDiskVersion() {
        guard hasDiskConflict, !diskVersionMissing, let file = selected?.id else { return }
        Task { [weak self] in
            guard let self, await synchronizeActiveEditor(), selected?.id == file, hasDiskConflict else { return }
            guard let disk = readSource(file) else {
                showDiskConflict()
                return
            }
            if reloadFromDisk(disk, file: file, discardDraft: hasActiveChanges) { diskComparison = nil }
        }
    }

    func compareDiskChanges() {
        guard let file = selected?.id else { return }
        Task { [weak self] in
            guard let self, await synchronizeActiveEditor(), file == selected?.id else { return }
            diskComparison = comparison(for: file, disk: readSource(file))
        }
    }

    func reloadChangedSource() {
        guard canReloadChangedSource, let file = selected?.id else { return }
        Task { [weak self] in
            guard let self, await synchronizeActiveEditor(), let selected, selected.id == file,
                  hasDiskConflict else { return }
            if hasActiveChanges {
                diskComparison = comparison(for: file, disk: readSource(file))
            } else if markdownDirectory != nil {
                openFile(selected, rendered: true)
            } else if let disk = readSource(file) {
                _ = reloadFromDisk(disk, file: file, discardDraft: false)
            }
        }
    }

    private func comparison(for file: String, disk: MarkdownDraft?, requiresReview: Bool = false) -> DiskComparison {
        let current = markdownDraft ?? renderedSource
        let isRendered = markdownDirectory != nil
        return DiskComparison(file: file, draft: current?.text, diskDraft: disk,
                              baseline: current?.savedVersion,
                              isRendered: isRendered,
                              canResolve: disk != nil || (isRendered && snapshot?.fileURL(for: file) != nil),
                              requiresReview: requiresReview)
    }

    func resolveDiskChanges(_ comparison: DiskComparison, overwrite: Bool) async {
        let file = comparison.file
        guard diskComparison?.id == comparison.id, selected?.id == file,
              await synchronizeActiveEditor(), diskComparison?.id == comparison.id,
              let selected, selected.id == file else { return }
        let disk = readSource(file)
        if comparison.isRendered, !overwrite, markdownDraft == nil, markdownDirectory != nil {
            guard let url = snapshot?.fileURL(for: file), FileManager.default.isReadableFile(atPath: url.path) else {
                diskComparison = self.comparison(for: file, disk: disk, requiresReview: true)
                return
            }
            if let disk, comparison.diskDraft?.hasSameRevision(as: disk) != true {
                diskComparison = self.comparison(for: file, disk: disk, requiresReview: true)
                return
            }
            diskComparison = nil
            openFile(selected, rendered: true)
            return
        }
        guard let current = markdownDraft, let comparedDraft = comparison.draft else { return }
        guard let reviewed = comparison.diskDraft, let disk, reviewed.hasSameRevision(as: disk),
              current.text.utf8.elementsEqual(comparedDraft.utf8) else {
            diskComparison = self.comparison(for: file, disk: disk, requiresReview: true)
            return
        }
        if overwrite {
            guard current.isDirty, saveMarkdown(replacing: reviewed) else {
                diskComparison = self.comparison(for: file, disk: readSource(file), requiresReview: true)
                return
            }
        } else if !reloadFromDisk(disk, file: file, discardDraft: current.isDirty) {
            return
        }
        diskComparison = nil
    }

    func sourceDidSave(_ source: URL, revision: ReaderSourceMonitor.Revision?) {
        sourceChanged(source, change: .savedInApp(revision))
    }

    func fileDidChangeExternally(_ source: URL) {
        sourceChanged(source, change: .external)
    }

    private func sourceChanged(_ source: URL, change: SourceChange) {
        guard let snapshot, let file = snapshot.relativePath(of: source) ??
            snapshot.relativePath(of: source.resolvingSymlinksInPath()) else { return }
        if snapshot.item(at: file) == nil {
            // A Markdown file created in another tab also belongs in this project's index.
            start { _ in }
        } else {
            refreshIndex()
        }
        guard selected?.id == file, selected?.kind == .markdown else { return }
        pendingSourceRefresh = (file, change)
        stopAutosaveTimer()
        refreshChangedSource()
    }

    private func refreshChangedSource() {
        guard let pending = pendingSourceRefresh, selected?.id == pending.file,
              !openingFile, !isComposingMarkdown, sourceRefreshTask == nil else { return }
        pendingSourceRefresh = nil
        sourceRefreshTask = Task { [weak self] in
            guard let self else { return }
            var synchronized = await synchronizeActiveEditor()
            // Typing during a snapshot invalidates it. The change callback then
            // sees this task running, so there may be no later event to retry it.
            if !synchronized, !Task.isCancelled, !openingFile, !isComposingMarkdown, selected?.id == pending.file {
                synchronized = await synchronizeActiveEditor()
            }
            if synchronized, !openingFile, selected?.id == pending.file,
               await showNewerFile(pending.file, change: (pendingSourceRefresh ?? pending).change) {
                sourceRefreshTask = nil
                // Another change, or typing, may have come in meanwhile.
                refreshRecoverableDrafts()
                scheduleAutosave()
                return
            }
            sourceRefreshTask = nil
            guard synchronized, !openingFile, !isComposingMarkdown, selected?.id == pending.file else {
                guard !Task.isCancelled else { return }
                if selected?.id == pending.file {
                    // A known conflict can be shown without a fresh snapshot.
                    // Never replace text until the editor has synchronized.
                    if !openingFile, !isComposingMarkdown, let draft = markdownDraft, draft.isDirty,
                       let disk = readSource(pending.file), !draft.hasSameRevision(as: disk), !draft.matchesDisk(disk) {
                        keepOutsideChange((pendingSourceRefresh ?? pending).change, of: pending.file, before: draft, after: disk)
                        pendingSourceRefresh = nil
                        showDiskConflict()
                        return
                    }
                    if pendingSourceRefresh == nil { pendingSourceRefresh = pending }
                    reportUnsynchronizedEditor()
                } else {
                    refreshChangedSource()
                }
                return
            }
            let current = pendingSourceRefresh ?? pending
            pendingSourceRefresh = nil
            reconcileSourceChange(current.change, file: current.file)
            scheduleAutosave()
        }
    }

    /// Puts a newer file into the live editor where it is open, so the caret,
    /// the place on screen and the undo history stay. False leaves everything
    /// as it was, for `reconcileSourceChange` to deal with.
    private func showNewerFile(_ file: String, change: SourceChange) async -> Bool {
        guard !usesNativeMarkdownEditor, liveActions.isReady, let draft = markdownDraft, !draft.isDirty,
              let disk = readSource(file), disk.supportsLivePreview, !draft.hasSameRevision(as: disk) else { return false }
        return await liveActions.reload(from: draft.liveText, to: disk.liveText) { [weak self] in
            guard let self, selected?.id == file else { return }
            keepOutsideChange(change, of: file, before: draft, after: disk)
            markdownDraft = disk
            didShowDiskVersion(of: file)
        }
    }

    /// The index holds only smaller files, so the open one is kept from here too.
    private func keepOutsideChange(_ change: SourceChange, of file: String, before: MarkdownDraft?, after: MarkdownDraft?) {
        guard case .external = change, let before else { return }
        LocalHistory.shared?.projectChanged([.init(path: file, before: before.savedVersion, after: after?.savedVersion)],
                                            created: [:], in: root)
    }

    private func didShowDiskVersion(of file: String) {
        pausedAutosaveFiles.remove(file)
        hasDiskConflict = false
        diskVersionMissing = false
        markdownEditorIssue = nil
        if let selected, selected.id == file { selectedRevision = currentRevision(of: selected) }
    }

    private func reconcileSourceChange(_ change: SourceChange, file: String) {
        let disk = readSource(file)
        if let disk, (markdownDraft ?? renderedSource)?.hasSameRevision(as: disk) == true {
            // A restore or atomic replacement can give identical text a new file identity.
            selectedRevision = selected.flatMap(currentRevision(of:))
            guard hasDiskConflict else { return }
            hasDiskConflict = false
            diskVersionMissing = false
            if hasActiveChanges {
                // Keep an interrupted autosave paused until the writer explicitly saves.
                pauseAutosaveForReview(file)
            } else {
                pausedAutosaveFiles.remove(file)
                markdownEditorIssue = nil
            }
            return
        }
        keepOutsideChange(change, of: file, before: markdownDraft ?? renderedSource, after: disk)
        // Without unsaved changes there is nothing to lose, so the newer file
        // simply replaces what is shown, wherever it was written. Only a draft
        // that differs from the new file asks which version to keep.
        if let draft = markdownDraft {
            if let disk, !draft.isDirty || draft.matchesDisk(disk) {
                _ = reloadFromDisk(disk, file: file, discardDraft: draft.isDirty)
            } else {
                showDiskConflict()
            }
        } else if let selected, markdownDirectory != nil {
            if disk != nil { openFile(selected, rendered: true) }
            else { showDiskConflict() }
        }
    }

    private func pauseAutosaveForReview(_ file: String) {
        pausedAutosaveFiles.insert(file)
        markdownEditorIssue = words("Autosave is paused for this file. Use File → Save to retry.",
                                    "此文件的自动保存已暂停。可通过「文件」→「保存」重试。")
    }

    private func currentRevision(of item: FolderProjectItem) -> ReaderSourceMonitor.Revision? {
        snapshot?.fileURL(for: item.relativePath).flatMap(ReaderSourceMonitor.Revision.read(at:))
    }

    /// Follows the open file after it was renamed or moved outside mdPress,
    /// once a new scan of the folder lists it under its new name.
    private func followMovedSelection(in snapshot: FolderProjectSnapshot) {
        guard let current = selected, current.kind == .markdown, snapshot.item(at: current.relativePath) == nil,
              let identity = selectedRevision else { return }
        let moved = snapshot.files.first { item in
            item.kind == .markdown && snapshot.fileURL(for: item.relativePath)
                .flatMap(ReaderSourceMonitor.Revision.read(at:))?.isSameFile(as: identity) == true
        }
        guard let moved else { return }
        guard !hasActiveChanges else {
            hasDiskConflict = true
            diskVersionMissing = true
            markdownEditorIssue = words("“\(current.name)” was moved to “\(moved.relativePath)” outside mdPress. Save your draft as a copy to keep it.",
                                        "“\(current.name)”已在外部被移到“\(moved.relativePath)”。要保留草稿，请另存为副本。")
            return
        }
        if let index = openChapters.firstIndex(where: { $0.id == current.id }) {
            openChapters[index] = moved
            saveOpenChapters()
        }
        hasDiskConflict = false
        diskVersionMissing = false
        markdownEditorIssue = nil
        diskComparison = nil
        openFile(moved, rendered: markdownDirectory != nil)
    }

    /// Keeps text that is about to be thrown away. If that fails, the writer
    /// decides whether to go on without it.
    private func keepBeforeLosing(_ text: String, of file: String, origin: LocalHistory.Origin) -> Bool {
        LocalHistory.keepBeforeLosing(text, of: root.appendingPathComponent(file), origin: origin)
    }

    /// Inline edits can leave a newer draft beside a clean, hidden source editor.
    /// A pending undo, however, supersedes the old recovery file until it is removed.
    private func pendingDraft(_ file: String) -> MarkdownDraft? {
        if selected?.id == file, let draft = markdownDraft, draft.isDirty { return draft }
        return parkedDrafts[file]?.draft ?? pendingRecovery[file]
    }

    private func unsavedDraft(_ file: String) -> MarkdownDraft? {
        if let pending = pendingDraft(file) { return pending.isDirty ? pending : nil }
        return recovery.loadOwn(file)
    }

    /// The text of a Markdown file as mdPress shows it, unsaved changes included.
    func currentText(of file: String) -> String? {
        if let draft = unsavedDraft(file) { return draft.text }
        return readSource(file)?.text
    }

    /// Puts an earlier version back into the file. What it replaces, saved or
    /// not, is kept first, so restoring can be taken back the same way.
    func restoreVersion(_ text: String, of file: String) async -> Bool {
        guard let url = snapshot?.fileURL(for: file) else { return false }
        let isOpen = selected?.id == file
        if isOpen {
            guard await synchronizeActiveEditor(), selected?.id == file, !openingFile else { return false }
            stopAutosaveTimer()
            pendingAutosaveFile = nil
        }
        do {
            var contents = try MarkdownDraft(contentsOf: url)
            if let draft = unsavedDraft(file) {
                guard let history = LocalHistory.shared, try history.keepDraftForRestore(draft.text, of: url) else { return false }
            } else if pendingDraft(file) == nil && recovery.hasOwnDraft(file) {
                // An unreadable recovery file may hold the writer's only copy.
                return false
            }
            guard keepBeforeLosing(contents.text, of: file, origin: .restored) else { return false }
            contents.text = text
            let revision = try contents.save(to: url)
            let restored = try MarkdownDraft(contentsOf: url)
            parkedDrafts[file] = parkedDrafts[file].map { ChapterDraft(draft: nil, source: $0.source) }
            keptInlineFiles.remove(file)
            pendingRecovery[file] = nil
            pausedAutosaveFiles.remove(file)
            // The file is restored by now; a draft that can't be removed is tried again later.
            do { try recovery.remove(file) }
            catch { pendingRecovery[file] = restored }
            if isOpen, markdownDraft != nil {
                _ = reloadFromDisk(restored, file: file, discardDraft: false)
            } else if isOpen, let selected {
                openFile(selected, rendered: true)
            }
            if let snapshot { buildIndex(for: snapshot) }
            onMarkdownSaved?(url, revision)
            return true
        } catch {
            return false
        }
    }

    private func readSource(_ file: String) -> MarkdownDraft? {
        guard let url = snapshot?.fileURL(for: file) else { return nil }
        return try? MarkdownDraft(contentsOf: url)
    }

    private func reloadFromDisk(_ disk: MarkdownDraft, file: String, discardDraft: Bool) -> Bool {
        if discardDraft {
            if let draft = markdownDraft, draft.isDirty, !draft.matchesDisk(disk),
               !keepBeforeLosing(draft.text, of: file, origin: .discarded) { return false }
            do {
                try recovery.remove(file)
            } catch {
                markdownEditorIssue = words("Couldn’t remove the recovery draft. Save the file or try again.",
                                            "无法移除恢复草稿。请先保存文件或重试。")
                return false
            }
            pendingRecovery[file] = nil
        }
        replaceEditorDraft(disk)
        didShowDiskVersion(of: file)
        refreshRecoverableDrafts()
        return true
    }

    private func replaceEditorDraft(_ draft: MarkdownDraft) {
        editorFocusAfterReload = usesNativeMarkdownEditor ? sourceActions.hasKeyboardFocus : liveActions.hasKeyboardFocus
        cancelHeadingLookup()
        searchRequest = nil
        usesNativeMarkdownEditor = usesNativeMarkdownEditor || !draft.supportsLivePreview
        showsMarkdownSource = usesNativeMarkdownEditor || showsMarkdownSource
        markdownDraft = draft
        editorRevision &+= 1
    }

    func refreshRecoverableDrafts() {
        recoverableDrafts = selected.map { recovery.availableDrafts(for: $0.id) } ?? []
        refreshChangedSource()
    }

    func recoverDraft(_ candidate: MarkdownDraftRecovery.Candidate) async {
        guard let file = selected?.id, await synchronizeActiveEditor(), selected?.id == file,
              let current = markdownDraft, !current.isDirty else { return }
        guard let recovered = recovery.load(file, recovering: candidate) else {
            refreshRecoverableDrafts()
            return
        }
        let disk = readSource(file)
        if let disk, recovered.matchesDisk(disk) {
            _ = reloadFromDisk(disk, file: file, discardDraft: true)
            return
        }
        replaceEditorDraft(recovered)
        if let disk, recovered.hasSameRevision(as: disk) {
            // Give the user a chance to review the chosen draft before writing it.
            pausedAutosaveFiles.insert(file)
            markdownEditorIssue = words("Recovered your unsaved draft. Save it after reviewing.",
                                        "已恢复未保存的草稿。请查看后手动保存。")
        } else {
            showDiskConflict()
        }
        refreshRecoverableDrafts()
    }

    func saveDraftCopy() {
        guard let file = selected, let draft = markdownDraft, draft.isDirty, !isComposingMarkdown else { return }
        let panel = NSSavePanel()
        panel.title = words("Save Draft as a Copy", "将草稿另存为副本")
        let name = (file.name as NSString).deletingPathExtension
        panel.nameFieldStringValue = words("\(name) Draft.md", "\(name) 草稿.md")
        panel.directoryURL = snapshot?.fileURL(for: file.id)?.deletingLastPathComponent() ?? root
        guard panel.runModal() == .OK, let destination = panel.url else { return }
        do {
            try draft.saveCopy(to: destination)
            markdownEditorIssue = words("Draft copy saved as \(destination.lastPathComponent).", "已保存草稿副本 \(destination.lastPathComponent)。")
        } catch {
            markdownEditorIssue = words("Couldn’t save this copy. Choose a new file name in a writable folder.",
                                        "无法保存副本。请选择可写的文件夹，并使用新文件名。")
        }
    }

    func findInMarkdown(_ action: NSTextFinder.Action) {
        guard markdownDraft != nil, !isComposingMarkdown else { return }
        if usesNativeMarkdownEditor { sourceActions.find(action) }
        else { liveActions.find(action) }
    }

    @discardableResult
    func synchronizeActiveEditor() async -> Bool {
        editorSynchronized = false
        let file = selected?.id
        if markdownDraft != nil, !usesNativeMarkdownEditor, !(await liveActions.synchronize()) { return false }
        guard !Task.isCancelled, selected?.id == file, !isComposingMarkdown else { return false }
        if usesNativeMarkdownEditor, let file, let scroll = sourceActions.scrollFraction {
            rememberLiveScroll(scroll, for: file)
        }
        editorSynchronized = true
        return true
    }

    @discardableResult
    func flushAutosave() async -> Bool {
        guard await synchronizeActiveEditor() else {
            reportUnsynchronizedEditor()
            return false
        }
        return saveAutomatically() && flushRecovery()
    }

    /// Include a draft kept in the reader in Save All, even for a chapter whose
    /// source was never opened. The writer has already chosen to keep it on close.
    func keptInlineDraft(_ file: String) {
        pendingRecovery[file] = nil
        keptInlineFiles.insert(file)
        if !openChapters.contains(where: { $0.id == file }) {
            openChapters.append(snapshot?.item(at: file) ?? .missingDraft(at: file))
            saveOpenChapters()
        } else {
            objectWillChange.send()
        }
    }

    func isChapterDirty(_ file: String) -> Bool {
        if let draft = pendingDraft(file) { return draft.isDirty }
        if keptInlineFiles.contains(file) { return true }
        // A passage still being edited has its own close prompt. Its recovery
        // file must not be mistaken for a second edit in the hidden source tab.
        if selected?.id == file && markdownDraft != nil || parkedDrafts[file] != nil { return false }
        return recovery.hasOwnDraft(file)
    }

    func closeChapter(_ chapter: FolderProjectItem) async {
        if selected?.id == chapter.id {
            guard await synchronizeActiveEditor() else { reportUnsynchronizedEditor(); return }
            _ = saveAutomatically()
        }
        guard !isComposingMarkdown, openChapters.contains(where: { $0.id == chapter.id }) else { return }
        let active = selected?.id == chapter.id
        guard resolveClosingChapter(chapter, active: active) else { return }
        keptInlineFiles.remove(chapter.id)
        pausedAutosaveFiles.remove(chapter.id)
        parkedDrafts[chapter.id] = nil
        // Looked up only now: the save alert runs a nested event loop, and a
        // rescan finishing under it can reorder or shorten openChapters.
        let index = openChapters.firstIndex(where: { $0.id == chapter.id }) ?? openChapters.count
        if index < openChapters.count { openChapters.remove(at: index) }
        saveOpenChapters()
        guard active else { return }
        fileTask?.cancel()
        fileEngine?.cancel()
        cancelHeadingLookup()
        openingFile = false
        if let directory = markdownDirectory { removePreview(directory) }
        clearEditor()
        selected = nil
        document = .none
        state.file = nil
        save(state)
        if !openChapters.isEmpty { openFile(openChapters[min(index, openChapters.count - 1)]) }
    }

    @discardableResult
    func saveAllMarkdown() -> Bool {
        guard !isComposingMarkdown else { return false }
        return openChapters.filter { isChapterDirty($0.id) }
            .allSatisfy { saveChapter($0, active: selected?.id == $0.id) }
    }

    func finishEditing() -> Bool {
        guard !isComposingMarkdown else { return false }
        if approvedToClose { return true }
        _ = saveAutomatically()
        let changed = openChapters.filter { !keptInlineFiles.contains($0.id) && isChapterDirty($0.id) }
        guard !changed.isEmpty else { return true }
        let alert = NSAlert()
        alert.messageText = words("Save changes before closing?", "关闭前保存修改？")
        alert.informativeText = words("You can save the Markdown files now or keep recoverable drafts for the next time you open this project.",
                                      "可立即保存 Markdown 文件，也可保留草稿，在下次打开此项目时继续编辑。")
        alert.addButton(withTitle: words("Save All", "全部保存"))
        alert.addButton(withTitle: words("Keep Drafts", "保留草稿"))
        alert.addButton(withTitle: words("Cancel", "取消")).keyEquivalent = "\u{1b}"
        switch alert.runModal() {
        case .alertFirstButtonReturn:
            return saveAllMarkdown()
        case .alertSecondButtonReturn:
            approvedToClose = flushRecovery()
            return approvedToClose
        default:
            return false
        }
    }

    private func resolveClosingChapter(_ chapter: FolderProjectItem, active: Bool) -> Bool {
        guard isChapterDirty(chapter.id) else { return true }
        let alert = NSAlert()
        let name = chapter.name
        alert.messageText = words("Save changes to “\(name)”?", "保存对“\(name)”的修改？")
        alert.informativeText = LocalHistory.shared != nil && LocalHistory.isEnabled
            ? words("Edits you discard stay in the file’s version history for 30 days.", "放弃的修改会在此文件的历史版本中保留 30 天。")
            : words("Your edits will be lost if you discard them.", "如果放弃，尚未保存的修改将丢失。")
        alert.addButton(withTitle: words("Save", "保存"))
        alert.addButton(withTitle: words("Cancel", "取消")).keyEquivalent = "\u{1b}"
        alert.addButton(withTitle: words("Discard Changes", "放弃修改")).hasDestructiveAction = true
        switch alert.runModal() {
        case .alertFirstButtonReturn: return saveChapter(chapter, active: active)
        case .alertThirdButtonReturn:
            guard let draft = unsavedDraft(chapter.id),
                  keepBeforeLosing(draft.text, of: chapter.id, origin: .discarded) else { return false }
            do {
                try recovery.remove(chapter.id)
                pendingRecovery[chapter.id] = nil
                return true
            } catch {
                issue = words("Couldn’t remove the recovery draft. Save the file or try again.", "无法移除恢复草稿。请先保存文件或重试。")
                return false
            }
        default: return false
        }
    }

    private func saveChapter(_ chapter: FolderProjectItem, active: Bool) -> Bool {
        if active, hasActiveChanges { return saveMarkdown() }
        guard var draft = unsavedDraft(chapter.id) else { return false }
        do {
            try saveDraft(&draft, at: chapter.id)
            if active, markdownDraft != nil {
                _ = reloadFromDisk(draft, file: chapter.id, discardDraft: false)
            } else {
                parkedDrafts[chapter.id] = ChapterDraft(draft: nil, source: parkedDrafts[chapter.id]?.source ?? false)
            }
            pausedAutosaveFiles.remove(chapter.id)
            return true
        } catch {
            issue = words("Couldn’t save \(chapter.name). Open its tab to review the draft.", "无法保存 \(chapter.name)。请打开该标签页检查草稿。")
            openFile(chapter)
            return false
        }
    }

    private func stopAutosaveTimer() {
        autosaveTask?.cancel()
        autosaveTask = nil
    }

    private func scheduleAutosave() {
        stopAutosaveTimer()
        pendingAutosaveFile = nil
        guard autosaveEnabled, !isComposingMarkdown, !hasDiskConflict, !approvedToClose,
              pendingSourceRefresh == nil, sourceRefreshTask == nil,
              let file = selected?.id, hasActiveChanges, !pausedAutosaveFiles.contains(file) else { return }
        pendingAutosaveFile = file
        autosaveTask = Task { [weak self] in
            do { try await Task.sleep(for: .milliseconds(800)) }
            catch { return }
            guard let self, !Task.isCancelled else { return }
            let synchronized = await synchronizeActiveEditor()
            guard !Task.isCancelled else { return }
            autosaveTask = nil
            if synchronized { _ = saveAutomatically() }
            else { reportUnsynchronizedEditor() }
        }
    }

    // Only a synchronized live buffer may be written implicitly. A native or detached
    // editor has no pending WebKit edits to collect.
    private func saveAutomatically() -> Bool {
        guard autosaveEnabled, !approvedToClose, let file = selected?.id,
              pendingSourceRefresh == nil, sourceRefreshTask == nil,
              pendingAutosaveFile == file, !pausedAutosaveFiles.contains(file), !hasDiskConflict else { return true }
        guard !isComposingMarkdown, editorSynchronized || usesNativeMarkdownEditor || !liveActions.hasAttachedEditor else { return false }
        let didChange = hasActiveChanges
        guard saveMarkdown() else { return false }
        if didChange { onAutomaticSave?() }
        return true
    }

    private func reportUnsynchronizedEditor() {
        guard !Task.isCancelled, !isComposingMarkdown, !hasDiskConflict else { return }
        markdownEditorIssue = words("Couldn’t sync the latest text from the editor. Try again.",
                                    "无法同步编辑器中的最新内容。请重试。")
    }

    private func scheduleRecovery() {
        guard let file = selected?.id, let draft = markdownDraft else { return }
        approvedToClose = false
        pendingRecovery[file] = draft
        guard recoveryTask == nil else { return }
        recoveryTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(350))
            guard !Task.isCancelled else { return }
            self?.flushRecovery()
        }
    }

    @discardableResult
    private func flushRecovery() -> Bool {
        recoveryTask?.cancel()
        recoveryTask = nil
        for (file, draft) in pendingRecovery {
            do {
                try recovery.write(draft, for: file)
                pendingRecovery[file] = nil
            } catch {
                issue = words("Couldn’t store a recovery draft. Save your work or save a copy before closing.",
                              "无法保存恢复草稿。关闭前请保存原稿或另存为副本。")
            }
        }
        return pendingRecovery.isEmpty
    }

    private func saveOpenChapters() {
        state.openChapters = openChapters.map(\.id)
        save(state)
    }

    private func parkEditor() {
        if let file = selected?.id, let draft = markdownDraft {
            parkedDrafts[file] = ChapterDraft(draft: draft.isDirty ? draft : nil, source: showsMarkdownSource)
        }
        clearEditor()
    }

    private func clearEditor() {
        stopAutosaveTimer()
        pendingAutosaveFile = nil
        pendingSourceRefresh = nil
        editorFocusAfterReload = nil
        recoverableDrafts = []
        renderedSource = nil
        editorSynchronized = false
        markdownDraft = nil
        sourceBookPosition = nil
        showsMarkdownSource = false
        usesNativeMarkdownEditor = false
        markdownEditorIssue = nil
        hasDiskConflict = false
        diskVersionMissing = false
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
                  rendered: Bool = false, sourceMode: Bool? = nil, editTarget: ReaderEditTarget? = nil,
                  fromBook: BookSourcePosition? = nil) -> Bool {
        guard !isComposingMarkdown else { return false }
        let url = snapshot?.fileURL(for: item.relativePath)
        let hasDraft = item.kind == .markdown && !rendered &&
            (isChapterDirty(item.id) || (url == nil && recovery.contains(item.id)))
        guard item.kind != .folder, !editing || item.kind == .markdown, url != nil || hasDraft else {
            issue = words("This file is no longer available.", "此文件已不可用。")
            return false
        }
        // A local source link carries a one-based PDF page, not a Markdown
        // heading. Never let a previous citation turn a different PDF.
        if item.kind == .pdf, let heading, heading.hasPrefix("page="),
           let page = Int(heading.dropFirst(5)), page > 0 {
            pdfJump = FolderPDFJump(page: page - 1)
        } else {
            pdfJump = nil
        }
        let target = item.kind == .markdown ? heading.map { ReadingPosition(chapter: "index.html", anchor: $0, offset: 1) } : nil
        let search = hit.map { FolderSearchRequest(hit: $0) }
        // A hidden editor may have missed a change while another chapter was watched.
        if selected?.id == item.id, let draft = markdownDraft, !rendered, selectedRevision == currentRevision(of: item),
           draft.isDirty || !recovery.hasOwnDraft(item.id) {
            sourceBookPosition = fromBook
            if let sourceMode { showsMarkdownSource = usesNativeMarkdownEditor || sourceMode }
            updateEditorDestination(search: search, heading: heading, editTarget: editTarget, item: item, draft: draft)
            return true
        }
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
        let recovery = self.recovery
        let renderedBefore = markdownDirectory
        let engine = DesktopExport(executable: executable)
        fileEngine = engine
        openingFile = true
        fileTask = Task { [weak self] in
            guard let self else { return }
            defer {
                if !Task.isCancelled {
                    openingFile = false
                    refreshChangedSource()
                }
            }
            guard await synchronizeActiveEditor() else { reportUnsynchronizedEditor(); return }
            if renderedBefore != nil { await checkpoint() }
            guard !Task.isCancelled, !isComposingMarkdown else { return }
            _ = saveAutomatically()
            parkEditor()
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
                        let previous = parkedDrafts[item.id]
                        // Undo may have returned to the saved text before the recovery
                        // timer removes an older draft. Never resurrect those edits.
                        let pendingRemoval = pendingRecovery[item.id]?.isDirty == false
                        let loader = Task.detached(priority: .userInitiated) {
                            let recovered = pendingRemoval ? nil : previous?.draft ??
                                (previous == nil ? recovery.load(item.id) : recovery.loadOwn(item.id))
                            let restored = previous?.draft == nil && recovered != nil
                            do {
                                guard let url else { throw MarkdownDraft.Issue.changedOnDisk }
                                let disk = try MarkdownDraft(contentsOf: url)
                                if let recovered, !recovered.matchesDisk(disk) {
                                    return (draft: recovered, conflict: !recovered.hasSameRevision(as: disk), restored: restored,
                                            alreadySaved: false)
                                }
                                return (draft: disk, conflict: false, restored: false, alreadySaved: recovered != nil)
                            } catch {
                                guard let recovered else { throw error }
                                return (draft: recovered, conflict: true, restored: restored, alreadySaved: false)
                            }
                        }
                        let result = await withTaskCancellationHandler { await loader.result } onCancel: { loader.cancel() }
                        guard !Task.isCancelled else { return }
                        switch result {
                        case .success(let recovered):
                            let draft = recovered.draft
                            keptInlineFiles.remove(item.id)
                            sourceBookPosition = fromBook
                            usesNativeMarkdownEditor = !draft.supportsLivePreview
                            showsMarkdownSource = usesNativeMarkdownEditor || (sourceMode ?? previous?.source ?? false)
                            updateEditorDestination(search: search, heading: heading, editTarget: editTarget, item: item, draft: draft)
                            document = .none
                            parkedDrafts[item.id] = nil
                            if recovered.alreadySaved {
                                pendingRecovery[item.id] = nil
                                try? recovery.remove(item.id)
                            }
                            markdownDraft = draft
                            if !openChapters.contains(where: { $0.id == item.id }) {
                                openChapters.append(item)
                                saveOpenChapters()
                            }
                            if recovered.conflict { showDiskConflict() }
                            else if !draft.isDirty {
                                // A parked conflict may have been resolved by a save in another tab.
                                pausedAutosaveFiles.remove(item.id)
                            }
                            else if pausedAutosaveFiles.contains(item.id) {
                                pauseAutosaveForReview(item.id)
                            }
                            else if recovered.restored {
                                markdownEditorIssue = words("Recovered your unsaved draft.", "已恢复未保存的草稿。")
                            }
                            refreshRecoverableDrafts()
                            return
                        case .failure(let error):
                            markdownEditorIssue = markdownOpenError(error)
                        }
                    }
                    let source = readSource(item.id)
                    let preview = try await engine.makeFilePreview(project: project, file: item.relativePath)
                    if Task.isCancelled { removePreview(preview); return }
                    renderedSource = source
                    document = .markdown(preview)
                case .text, .table:
                    guard let url else { throw CocoaError(.fileNoSuchFile) }
                    let reader = Task.detached(priority: .userInitiated) { try FolderTextReader.read(url) }
                    let value = await withTaskCancellationHandler { await reader.result } onCancel: { reader.cancel() }
                    guard !Task.isCancelled else { return }
                    document = try value.get().map(Document.text) ?? .external
                case .pdf:
                    guard let url else { throw CocoaError(.fileNoSuchFile) }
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

    private func updateEditorDestination(search: FolderSearchRequest?, heading: String?, editTarget: ReaderEditTarget?,
                                         item: FolderProjectItem, draft: MarkdownDraft) {
        cancelHeadingLookup()
        if let origin = sourceBookPosition {
            searchRequest = nil
            let source = usesNativeMarkdownEditor ? draft.text : draft.liveText
            if let hit = origin.caret(in: source, previous: filePosition?.editorCaret) {
                searchRequest = FolderSearchRequest(hit: hit)
                return
            }
        }
        if let editTarget, let hit = editTarget.hit(in: usesNativeMarkdownEditor ? draft.text : draft.liveText) {
            searchRequest = FolderSearchRequest(hit: hit)
            return
        }
        if let search {
            searchRequest = usesNativeMarkdownEditor ? search : draft.liveSearch(search)
            return
        }
        guard let heading, !heading.isEmpty else {
            if editTarget != nil { searchRequest = FolderSearchRequest(hit: ReaderEditTarget.caret(at: 0)) }
            return
        }
        let engine = DesktopExport(executable: executable)
        headingEngine = engine
        headingTask = Task { [weak self] in
            let line = try? await engine.headingLine(heading, in: draft.liveText)
            guard let self, !Task.isCancelled, selected?.id == item.id,
                  let current = markdownDraft, current.text == draft.text else { return }
            let source = usesNativeMarkdownEditor ? current.text : current.liveText
            let hit = line.flatMap { FolderProjectIndex.hit(at: $0, in: source) }
            if editTarget != nil || sourceBookPosition != nil {
                searchRequest = FolderSearchRequest(hit: ReaderEditTarget.caret(at: hit?.range.location ?? 0))
            } else if let hit {
                searchRequest = FolderSearchRequest(hit: hit)
            }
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

    func rememberCaret(_ position: Int, for file: String) {
        guard selected?.id == file, markdownDraft != nil, position >= 0,
              state.positions[file]?.editorCaret != position else { return }
        state.positions[file, default: FolderFilePosition()].editorCaret = position
        caretSaveTask?.cancel()
        caretSaveTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(400))
            guard let self, !Task.isCancelled else { return }
            save(state)
        }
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
        stopAutosaveTimer()
        _ = saveAutomatically()
        onMarkdownSaved = nil
        onAutomaticSave = nil
        sourceRefreshTask?.cancel()
        flushRecovery()
        caretSaveTask?.cancel()
        save(state)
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

}

/// Counts the edits to a session's open Markdown draft, for the views that
/// show its live text (the word count) without observing the whole session.
@MainActor
final class MarkdownDraftEdits: ObservableObject {
    @Published fileprivate(set) var count = 0
}
