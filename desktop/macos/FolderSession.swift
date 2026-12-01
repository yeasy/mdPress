import AppKit
import Combine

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
    @Published var issue: String?
    @Published var isOpeningBook = false

    private(set) var state: FolderResumeState
    private(set) var markdownDestination: ReadingPosition?
    var filePosition: FolderFilePosition? { selected.flatMap { state.positions[$0.id] } }
    private let save: (FolderResumeState) -> Void
    private let executable: URL
    private var scanTask: Task<Void, Never>?
    private var indexTask: Task<Void, Never>?
    private var fileTask: Task<Void, Never>?
    private var fileEngine: DesktopExport?
    private var openingFile = false

    init(root: URL, state: FolderResumeState?, executable: URL, save: @escaping (FolderResumeState) -> Void) {
        self.root = root
        self.state = state ?? FolderResumeState()
        self.executable = executable
        self.save = save
    }

    func start(didScan: @escaping (FolderProjectSnapshot) -> Void) {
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
        guard selected == nil, let snapshot, let file = state.file else { return }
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

    func openFile(_ item: FolderProjectItem, heading: String? = nil, hit: FolderSearchHit? = nil) {
        guard item.kind != .folder, let url = snapshot?.fileURL(for: item.relativePath) else {
            issue = words("This file is no longer available.", "此文件已不可用。")
            return
        }
        let target = heading.map { ReadingPosition(chapter: "index.html", anchor: $0, offset: 1) }
        let search = hit.map { FolderSearchRequest(hit: $0) }
        if selected?.id == item.id, !openingFile {
            if case .unavailable = document {
                // Selecting the file again retries a failed load.
            } else {
                searchRequest = search
                if let target { reader.navigate(to: target) { _ in } }
                return
            }
        }

        fileTask?.cancel()
        fileEngine?.cancel()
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
                    let rendered = try await engine.makeFilePreview(project: project, file: item.relativePath)
                    if Task.isCancelled { removePreview(rendered); return }
                    document = .markdown(rendered)
                case .text:
                    let reader = Task.detached(priority: .userInitiated) { try Self.readText(url) }
                    let value = await withTaskCancellationHandler { await reader.result } onCancel: { reader.cancel() }
                    guard !Task.isCancelled else { return }
                    document = try value.get().map(Document.text) ?? .external
                case .pdf:
                    document = .pdf(url)
                case .table, .other:
                    document = .external
                case .folder:
                    document = .none
                }
            } catch {
                if !Task.isCancelled { document = .unavailable }
            }
        }
    }

    func remember(_ position: ReadingPosition, in directory: URL) {
        guard markdownDirectory == directory, let file = selected?.id,
              state.positions[file]?.markdown != position else { return }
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
