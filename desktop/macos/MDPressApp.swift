import AppKit
import Combine
import SwiftUI
import UniformTypeIdentifiers
#if MDPRESS_WORKFLOW_TESTS
import WebKit
#endif

extension BookFormat {
    var displayName: String {
        switch self {
        case .html: words("Single Web Page", "单文件网页")
        case .site: words("Multi-page Website", "多页网站")
        case .pdf, .epub: title
        }
    }

    var explanation: String {
        switch self {
        case .html: words("One file to share or read offline in a browser.", "单个文件，适合发送给他人或在浏览器中离线阅读。")
        case .site: words("A folder with separate chapter pages and assets, ready to upload to a static host.",
                          "每章一个网页。保存网页和资源到同一文件夹，可上传到静态网站托管服务。")
        case .pdf: words("A fixed layout for printing.", "适合打印的版式。")
        case .epub: words("A reflowable book for Apple Books and other reading apps.", "适用于 Apple 图书等阅读应用的电子书。")
        }
    }

    var contentType: UTType {
        switch self {
        case .html: .html
        case .site: .folder
        case .pdf: .pdf
        case .epub: .epub
        }
    }
}

/// Preserve the original path spelling in both the file sidebar and the error panel.
func missingChapterRecovery(_ error: Error) -> String? {
    guard case let DesktopError.commandFailed(log) = error else { return nil }
    for line in log.split(whereSeparator: \.isNewline) {
        guard let marker = line.range(of: " references a missing file: ") else { continue }
        let prefix = line[..<marker.lowerBound]
        var file = line[marker.upperBound...]
        let outline: String
        if let start = prefix.range(of: "no chapters available: ") {
            outline = String(prefix[start.upperBound...])
        } else if let suffix = file.range(of: " (paths are relative to book.yaml)") {
            file = file[..<suffix.lowerBound]
            outline = "book.yaml"
        } else { continue }
        guard !outline.isEmpty, !file.isEmpty else { continue }
        return words("Restore \(file) or open \(outline) and correct the path.",
                     "缺少 \(file)。请补回文件，或打开 \(outline) 修正路径。")
    }
    return nil
}

private struct Problem {
    let title: String
    let recovery: String
    var details = ""

    init(_ error: Error, reading: Bool) {
        switch error {
        case let error as EPUBBook.OpenError:
            title = words("Couldn’t Open EPUB", "无法打开 EPUB")
            recovery = error.localizedDescription
        case DesktopError.missingEngine:
            title = words("The app is incomplete", "应用文件不完整")
            recovery = words("Download mdPress again and open the whole app.", "请重新下载 mdPress，并打开完整的应用。")
        case DesktopError.unreadableManuscript:
            title = words("The manuscript folder could not be opened", "无法打开书稿文件夹")
            recovery = words("Choose a folder you can open in Finder.", "请选择能在访达中打开的文件夹。")
        case DesktopError.multilingualManuscript:
            title = reading ? words("Choose a language to read", "请选择一种语言阅读")
                : words("Choose one language to export", "请选择一种语言导出")
            recovery = words("Open the manuscript folder and choose one of its language folders.",
                             "请选取书稿文件夹中的一个语言文件夹。")
        case DesktopError.websiteDestinationExists:
            title = words("A folder already uses this name", "已有同名文件夹")
            recovery = words("Choose a new name or another location.", "请选择新的名称或保存位置。")
        case DesktopError.exportDestinationChanged:
            title = words("A file appeared or changed at this location", "保存位置已有新文件或文件已更改")
            recovery = words("The file was left untouched. Check it in Finder or choose a different name.",
                             "原文件已保留。请在访达中核对，或另选文件名。")
        case DesktopError.saveFailed:
            title = words("The book could not be saved here", "无法保存到这里")
            recovery = words("Choose a different location you can write to, such as your home folder.",
                             "请选择另一个能存放文件的位置，例如你的个人文件夹。")
        case let DesktopError.commandFailed(log):
            details = log
            let diagnostic = log.lowercased()
            if let guidance = missingChapterRecovery(error) {
                title = words("Missing chapter file", "目录中的章节文件缺失")
                recovery = guidance
            } else if diagnostic.contains("chrome/chromium was not found") || diagnostic.contains("chromium not available") ||
                diagnostic.contains("resolve chrome path") {
                title = words("PDF export needs Chrome or Chromium", "导出 PDF 需要 Chrome 或 Chromium")
                recovery = words("Choose HTML or EPUB to export now, or install a supported browser and try PDF again.",
                                 "可先导出 HTML 或 EPUB，也可安装支持的浏览器后重试 PDF。")
            } else if diagnostic.contains("overwrite the linked document") {
                title = words("This file is a source document", "此文件是书稿引用的原件")
                recovery = words("Choose a different name or location for the export.", "请为成品选择其他名称或保存位置。")
            } else if diagnostic.contains("since review") {
                title = words("The manuscript changed after review", "核对后书稿或导出设置有变")
                recovery = words("Check the updated contents and export again.", "请重新核对清单后再导出。")
            } else if diagnostic.contains("permission denied") || diagnostic.contains("operation not permitted") {
                title = words("A file in the manuscript could not be opened", "有书稿文件无法打开")
                recovery = words("Check that the manuscript files open in Finder, then choose their folder again.",
                                 "请在访达中确认书稿文件可以打开，再重新选择文件夹。")
            } else if !reading && (diagnostic.contains("local attachment") || diagnostic.contains("publish attachment")) {
                title = words("An attachment could not be included", "有附件无法随成品保存")
                recovery = words("You can keep reading. To export this format, update the attachment link or use an HTTPS download URL.",
                                 "你可以继续阅读。要导出此格式，请修正附件链接，或改用可访问的 HTTPS 下载链接。")
            } else if diagnostic.contains("no markdown") || diagnostic.contains("no chapters") {
                title = words("No chapters found", "没有找到章节")
                recovery = words("Choose a folder with Markdown files, or try the sample book.", "请选择含有 Markdown 文件的文件夹，或试用示例书。")
            } else {
                title = reading ? words("The book could not be opened", "未能打开这本书")
                    : words("The book could not be exported", "未能导出这本书")
                recovery = words("Check the manuscript folder, or try the sample book.",
                                 "请检查书稿文件夹，或试用示例书。")
            }
        default:
            title = words("mdPress could not finish this step", "mdPress 未能完成这一步")
            recovery = words("Try again. If this keeps happening, reopen the app.", "请重试。如果问题仍然存在，请重新打开应用。")
        }
    }
}

private struct BookmarkFeedback {
    let message: String
    let isError: Bool
    /// Something to do about it, such as Undo, offered while the message shows.
    var action: (title: String, perform: () -> Void)? = nil
    /// Work under way: shown until the work ends.
    var stays = false
}

/// What a whole-book check found, for the reader to review.
struct BookCheckSet: Identifiable {
    let id = UUID()
    let report: BookCheck.Report
    /// The fixes chosen when the review was left, kept for a return to it.
    var chosen: Set<String>? = nil
}

/// Links found for the reader to review before any file changes.
struct LinkSuggestionSet: Identifiable {
    let id = UUID()
    let suggestions: [BookLinkSuggestions.Suggestion]
}

private enum ProjectView {
    case reading, files, graph
}

private struct ReaderWindowLaunch: Codable, Hashable {
    let id: UUID
    let parentWindowNumber: Int?
    var source: URL? = nil
    var editing = false
    var sample = false
    var missingRecentID: UUID?
    var opensDraft: Bool?
    var draftDirectory: URL?

    init(parentWindowNumber: Int?, source: URL? = nil, editing: Bool = false, sample: Bool = false,
         opensDraft: Bool? = nil, draftDirectory: URL? = nil) {
        id = UUID()
        self.parentWindowNumber = parentWindowNumber
        self.source = source
        self.editing = editing
        self.sample = sample
        self.opensDraft = opensDraft
        self.draftDirectory = draftDirectory
    }
}

private final class ReaderSample {
    let directory: URL
    let source: URL

    init(directory: URL, source: URL) {
        self.directory = directory
        self.source = source
    }

    deinit { try? FileManager.default.removeItem(at: directory) }
}

private enum ReaderResumeDocument: Codable {
    case project(Workspace.ProjectTab, FolderIdentity, RecentBook?)
    case standalone(URL, StandaloneReadingHistory.Position?)
    case epub(URL, EPUBPosition?)
    case sample(ReadingPosition?)
    case shelf(URL, FolderIdentity)

    var title: String {
        switch self {
        case .project(let tab, _, _): tab.file.map { ($0 as NSString).lastPathComponent } ?? tab.root.lastPathComponent
        case .standalone(let url, _), .epub(let url, _), .shelf(let url, _): url.lastPathComponent
        case .sample: words("Sample Book", "示例书")
        }
    }
}

private struct ReaderStartupHistory {
    private struct PendingUpdate: Codable {
        let version: String
        let document: ReaderResumeDocument
    }

    let defaults: UserDefaults
    init(defaults: UserDefaults = .standard) { self.defaults = defaults }

    private static let lastDocumentKey = "readerLastDocument"
    private static let updateKey = "readerPendingUpdateDocument"

    var lastDocument: ReaderResumeDocument? {
        defaults.data(forKey: Self.lastDocumentKey).flatMap { try? PropertyListDecoder().decode(ReaderResumeDocument.self, from: $0) }
    }

    func remember(_ document: ReaderResumeDocument) {
        if let data = try? PropertyListEncoder().encode(document) { defaults.set(data, forKey: Self.lastDocumentKey) }
    }

    func forgetLastDocument(matching bookID: UUID? = nil) {
        if let bookID {
            guard case .project(_, _, let book)? = lastDocument, book?.id == bookID else { return }
        }
        defaults.removeObject(forKey: Self.lastDocumentKey)
    }

    func rememberForUpdate(_ document: ReaderResumeDocument, version: DesktopUpdateVersion) {
        let pending = PendingUpdate(version: version.description, document: document)
        if let data = try? PropertyListEncoder().encode(pending) { defaults.set(data, forKey: Self.updateKey) }
    }

    func takeUpdateDocument(installedVersion: DesktopUpdateVersion?) -> ReaderResumeDocument? {
        guard let installedVersion, let data = defaults.data(forKey: Self.updateKey),
              let pending = try? PropertyListDecoder().decode(PendingUpdate.self, from: data),
              let target = DesktopUpdateVersion(pending.version), installedVersion >= target else { return nil }
        defaults.removeObject(forKey: Self.updateKey)
        return installedVersion == target ? pending.document : nil
    }
}

@MainActor
private final class ReaderSplitPresentation: ObservableObject {
    @Published var right: Workspace?
    @Published var rightIsActive = false

    var activeRight: Workspace? { rightIsActive ? right : nil }
}

@MainActor
private final class Workspace: ObservableObject {
    let id = UUID()
    let split = ReaderSplitPresentation()
    let fileDrop = ReaderFileDropState()
    weak var documentDock: ReaderDocumentDock?
    let pageTabs = ReaderPageTabs()
    let pageHistory = ReaderPageHistory()
    @Published var showsWindowTabs = false
    /// How many books the window's tabs hold, this one included.
    @Published var windowTabCount = 1
    @Published private(set) var untitledMarkdown: UntitledMarkdown?
    @Published private var isSavingUntitledMarkdown = false
    private weak var window: NSWindow?
    var openInTab: ((ReaderSelection, Bool, Bool) -> Void)?
    var openMissingRecentInTab: ((UUID) -> Void)?
    var openSampleInTab: (() -> Void)?
    var onSourceSaved: ((URL, ReaderSourceMonitor.Revision?) -> Void)?
    private var openingIdentity: URL?

    var documentIdentity: URL? {
        if activity != nil, let openingIdentity { return openingIdentity }
        return shownShelf?.root ?? standalone?.url ?? epub?.source ?? manuscript
    }

    var isEmpty: Bool {
        untitledMarkdown == nil && documentIdentity == nil && activity == nil && canChooseBook
    }

    struct ProjectTab: Codable {
        let root: URL
        let file: String?
        var state: FolderResumeState
        let position: ReadingPosition?
        let sourceMode: Bool
        let rendered: Bool
    }

    enum TabContents {
        case empty
        case standalone(StandaloneDocument, StandaloneReadingHistory.Position?)
        case epub(URL, EPUBPosition?)
        case project(ProjectTab)
        case sample(ReaderSample, ReadingPosition?)
        case shelf(URL)

        var source: URL? {
            switch self {
            case .empty, .sample: nil
            case .standalone(let document, _): document.url
            case .epub(let source, _): source
            case .project(let project): project.root
            case .shelf(let root): root
            }
        }
    }

    var canDuplicate: Bool { canChooseBook && untitledMarkdown == nil && folder?.isOpeningBook != true }

    func duplicateContents() -> TabContents? {
        guard canDuplicate else { return nil }
        if let sample, isUsingSample { return .sample(sample, latestReadingPosition ?? readingPosition) }
        if let shownShelf { return .shelf(shownShelf.root) }
        if let standalone { return .standalone(standalone, standaloneActions.position) }
        if let epub { return .epub(epub.source, epubActions.position) }
        if var project = currentProjectTab {
            project.state.openChapters = nil
            return .project(project)
        }
        return isEmpty ? .empty : nil
    }

    private var currentProjectTab: ProjectTab? {
        guard let folder else { return nil }
        let rendered: Bool
        if case .markdown = folder.document { rendered = true }
        else { rendered = false }
        return ProjectTab(root: folder.root, file: showsFileDocument ? folder.selected?.relativePath : nil,
                          state: folder.state, position: latestReadingPosition ?? readingPosition,
                          sourceMode: folder.showsMarkdownSource, rendered: rendered)
    }

    func openDuplicate(_ contents: TabContents) {
        didCheckLaunch = true
        switch contents {
        case .empty: break
        case .standalone(let document, let position):
            openingIdentity = document.url
            openStandalone(document: document, standalonePosition: position)
        case .epub(let source, let position):
            openingIdentity = source
            openStandalone(epubURL: source, epubPosition: position)
        case .project(let project):
            openManuscript(project.root, selecting: project.file, restoring: project, asDuplicate: true)
        case .sample(let sample, let position): openSampleHere(sample, position: position)
        case .shelf(let root): openManuscript(root)
        }
    }

    var loadedDocumentSource: URL? {
        guard activity == nil else { return nil }
        return shownShelf?.root ?? standalone?.url ?? epub?.source ?? manuscript
    }

    func documentToResume() -> ReaderResumeDocument? {
        if let shownShelf { return FolderIdentity(shownShelf.root).map { .shelf(shownShelf.root, $0) } }
        if let standalone { return .standalone(standalone.url, standaloneActions.position) }
        if let epub { return .epub(epub.source, epubActions.position) }
        if let project = currentProjectTab, let manuscriptIdentity {
            let book = history.books.first { $0.id == activeBookID || $0.identity?.matches(manuscriptIdentity) == true }
            return .project(project, manuscriptIdentity, book)
        }
        if isUsingSample { return .sample(latestReadingPosition ?? readingPosition) }
        return nil
    }

    var documentForStartupHistory: ReaderResumeDocument? {
        forgetsCurrentDocument ? nil : documentToResume()
    }

    @discardableResult
    func restoreDocument(_ document: ReaderResumeDocument) -> Bool {
        guard isEmpty else { return false }
        switch document {
        case .project(let tab, let identity, let book):
            let root = book.flatMap(history.resolve) ?? tab.root
            guard FolderIdentity(root)?.matches(identity) == true else { return false }
            openingIdentity = root
            openManuscript(root, replacing: book?.id, relinking: root == tab.root ? nil : book,
                           selecting: tab.file, restoring: tab)
        case .standalone(let url, let position):
            guard case .document(let document)? = ReaderSelection(url) else { return false }
            openingIdentity = url
            openStandalone(document: document, standalonePosition: position)
        case .epub(let url, let position):
            guard case .epub? = ReaderSelection(url) else { return false }
            openingIdentity = url
            openStandalone(epubURL: url, epubPosition: position)
        case .sample(let position):
            openSampleHere(nil, position: position)
        case .shelf(let root, let identity):
            guard FolderIdentity(root)?.matches(identity) == true else { return false }
            openingIdentity = root
            openManuscript(root)
        }
        didCheckLaunch = true
        return true
    }

    var canSplitReader: Bool {
        documentIdentity != nil && !showsShelf && canChooseBook && !showsKnowledgeMap && !isChangingProjectView
            && folder?.isComposingMarkdown != true && !readerActions.inlineEditStatus.isComposing
    }

    var windowTitle: String? {
        if untitledMarkdown != nil { return UntitledMarkdown.title }
        if let standalone { return standalone.title }
        if let epub { return epub.title }
        if let shownShelf { return shownShelf.name }
        return manuscript == nil ? openingIdentity?.lastPathComponent : manuscriptName
    }

    func refreshRecentBooks() {
        let books = history.recent
        if recentBooks != books { recentBooks = books }
        if let shownShelf {
            shownShelf.follow(history.books)
            shownShelf.refresh(force: false, then: followShelf)
        }
    }

    // MARK: Shelf

    /// The shelf the window shows, or the one its book was taken from.
    private(set) var shelf: BookShelf?
    @Published private(set) var showsShelf = false
    /// How many books a folder opened for its files has, to offer the shelf.
    @Published private(set) var shelfOffer: Int?
    /// Shows a book that another tab has open already.
    var revealOpenBook: ((URL) -> Bool)?

    var shownShelf: BookShelf? { showsShelf ? shelf : nil }
    /// The shelf the open book stands on, or whose folder is shown.
    var shelfToReturnTo: BookShelf? {
        guard !showsShelf, untitledMarkdown == nil, !isUsingSample, let manuscript, let shelf,
              manuscript == shelf.root || shelf.book(at: manuscript) != nil else { return nil }
        return shelf
    }
    /// A folder that is no book by itself can be shown as a shelf.
    var canShowAsShelf: Bool {
        canChooseBook && !showsShelf && !isUsingSample && !isDuplicatedProject && folder?.snapshot?.bookCandidate == FolderProjectSnapshot.BookCandidate.none
    }

    private func followShelf() { shelf?.follow(history.books) }

    func openShelfBook(_ book: ShelfBook) {
        guard let shelf = shownShelf, canChooseBook else { return }
        let folder = shelf.folder(of: book)
        if revealOpenBook?(folder.standardizedFileURL.resolvingSymlinksInPath()) == true { return }
        openManuscript(folder)
    }

    func openShelfBookInTab(_ book: ShelfBook) {
        guard let shelf = shownShelf, let selection = ReaderSelection(shelf.folder(of: book)) else { return }
        routeOpen(selection)
    }

    /// Puts the book away and shows the shelf it came from.
    func returnToShelf() {
        guard let shelf = shelfToReturnTo else { return }
        if manuscript == shelf.root { return showAsShelf() }
        guard canChooseBook, confirmLeavingEditor() else { return }
        let book = manuscript.flatMap(shelf.book(at:))
        perform(words("Returning to the shelf…", "正在返回书架…"), reading: true) {
            guard await self.saveCurrentPosition() else { return }
            try Task.checkCancellation()
            shelf.selection = book?.id
            self.present(shelf)
        }
    }

    func showAsShelf() {
        guard canChooseBook, let root = manuscript, let identity = FolderIdentity(root), confirmLeavingEditor() else { return }
        perform(words("Opening the shelf…", "正在打开书架…"), reading: true) {
            let found = await ShelfListing.read(root, namesOnly: true, engine: Self.engineURL)
            guard let found, !found.books.isEmpty else {
                self.showBookmarkFeedback(words("There are no books in this folder.", "此文件夹中没有图书。"), isError: true)
                return
            }
            guard await self.saveCurrentPosition() else { return }
            try Task.checkCancellation()
            FolderOpeningChoices().remember(.shelf, for: identity)
            self.present(BookShelf(root: root, engine: Self.engineURL, books: found.books))
        }
    }

    func showAsFolder() {
        guard let root = shownShelf?.root, let identity = FolderIdentity(root) else { return }
        FolderOpeningChoices().remember(.folder, for: identity)
        openManuscript(root)
    }

    func dismissShelfOffer() {
        shelfOffer = nil
        if let manuscript, let identity = FolderIdentity(manuscript) { FolderOpeningChoices().remember(.folder, for: identity) }
    }

    private func present(_ shelf: BookShelf, replacing bookID: UUID? = nil) {
        resetPublicationRoutes()
        clearWorkspace()
        manuscript = nil
        readingPosition = nil
        isDuplicatedProject = false
        activeBookID = history.recordOpening(shelf.root, replacing: bookID, shelfCount: shelf.books.count).id
        recentBooks = history.recent
        self.shelf = shelf
        shelf.follow(history.books)
        showsShelf = true
        shelf.refresh(then: followShelf)
    }

    /// What a folder opens as, and the books in it. A book is told by its own
    /// files, so only other folders wait for the engine.
    private func findShelf(in root: URL, _ identity: FolderIdentity) async -> (way: FolderOpeningChoices.Way, books: [ShelfBook]) {
        let choice = FolderOpeningChoices().way(of: identity)
        if choice == .folder || choice == nil && FolderProjectSnapshot.hasBookSource(in: root) { return (.folder, []) }
        // Books lie in subfolders, so a folder of plain notes need not ask the engine.
        let items = (try? FileManager.default.contentsOfDirectory(at: root, includingPropertiesForKeys: [.isDirectoryKey],
                                                                  options: .skipsHiddenFiles)) ?? []
        guard items.contains(where: { (try? $0.resourceValues(forKeys: [.isDirectoryKey]))?.isDirectory == true }) else { return (.folder, []) }
        guard let found = await ShelfListing.read(root, namesOnly: true, engine: Self.engineURL, timeout: 2) else { return (.folder, []) }
        let isShelf = found.kind == .library || choice == .shelf && !found.books.isEmpty
        return (isShelf ? .shelf : .folder, found.books)
    }
    @Published private(set) var manuscript: URL?
    @Published private(set) var standalone: StandaloneDocument?
    @Published private(set) var epub: EPUBBook?
    @Published private(set) var standaloneRevision = 0
    @Published private var activeHTMLSource: URL?
    /// Names the reader. A rebuilt book shown in the reader already open keeps
    /// its name, so that the reader stays although the preview is another.
    private(set) var readerName: URL?
    private var rebuiltInPlace: URL?
    @Published private(set) var preview: URL? {
        didSet {
            guard preview != oldValue else { return }
            if preview == nil || preview != rebuiltInPlace { readerName = preview }
            rebuiltInPlace = nil
            // An open panel follows the rebuilt book at once, keeping its list until the new one is ready.
            if showsSectionRelations, let preview {
                sectionRelations.follow(latestReadingPosition ?? readingPosition, in: preview)
            }
            scheduleKnowledgePreparation()
        }
    }
    @Published private(set) var folder: FolderSession?
    private(set) var projectSidebarState = FolderProjectView.SidebarState()
    @Published private(set) var showsFileDocument = false
    @Published private(set) var projectSidebarMode: ProjectSidebarMode = .contents
    @Published private(set) var projectSidebarVisible = false
    @Published private(set) var focusReading = ReaderFocusReading.off
    /// What focus reading put away and brings back.
    private var sidebarReturns = false
    private var epubContentsReturn = false
    @Published private(set) var isLoadingBookContents = false
    private(set) var bookContents: BookContents? {
        didSet { chapterOrder = bookContents?.chapterOrder ?? [:] }
    }
    private var chapterOrder: [String: Int] = [:]
    /// Posts on disk that SUMMARY.md does not list yet, as a proposed edit.
    @Published private(set) var outlineSync: OutlineSyncPlan?
    private var outlineSyncTask: Task<Void, Never>?
    @Published private(set) var isChangingProjectView = false
    @Published var showsMissingMarkdownSource = false
    @Published var exportOptions = ExportOptions()
    @Published private(set) var exportManuscript: String?
    @Published private(set) var exportPlan: ExportPlan?
    @Published private(set) var exportChanges: [String]?
    @Published private(set) var exportCandidates: [String] = []
    @Published var rememberExportByline = false
    @Published private(set) var isSampleBook = false
    private var organizeAfterExport = false
    @Published private(set) var exportCheckError: String?
    @Published private(set) var exportCheckRevision = 0
    @Published private(set) var checkedExport: ExportCheckSelection?
    @Published private(set) var canReturnToExportOptions = false
    private var exportIssueToOpen: PublishIssueLocation?
    @Published private(set) var batchParent: URL?
    private var pendingCollection: ExportCollection?
    private(set) var exportedCollection = false
    private(set) var exportedDraft = false
    @Published var choosingFormat = false
    @Published var showsQuickOpen = false
    @Published var bookReferenceRequest: BookReferenceRequest?
    @Published var showsNotesOrganizer = false
    @Published var showsMarkdownImport = false
    @Published var publishTool: PublishTool?
    let localBookShare = LocalBookShare()
    @Published var isApplyingProjectChanges = false
    @Published private(set) var publishReturn: PublishTool?
    private(set) var lastPublishIssue: PublishIssueLocation?
    private(set) var requestedMoveSource: String?
    @Published private(set) var activity: String?
    @Published private(set) var problem: Problem?
    @Published private(set) var output: URL?
    @Published private(set) var recentBooks: [RecentBook] = []
    @Published private(set) var missingBook: RecentBook?
    @Published var confirmingClearHistory = false
    @Published var asksStartupChoice = false
    private var startupDocument: ReaderResumeDocument?
    @Published private(set) var bookmarks: [ReaderBookmark] = []
    @Published private(set) var showsBookmarks = false
    @Published private(set) var readerNotes: [ReaderNote] = []
    @Published private(set) var showsReaderNotes = false
    @Published private(set) var showsBookAssistant = false
    @Published private(set) var showsSectionRelations = false
    @Published var linkSuggestions: LinkSuggestionSet?
    @Published var versionHistory: VersionHistoryView.Request?
    @Published var bookCheck: BookCheckSet?
    @Published private(set) var isFindingLinks = false
    let sectionRelations = SectionRelations()
    let bookWiki = BookWikiKeeper()
    let knowledgeBase: KnowledgeBaseController
    private var knowledgeBaseChanges: AnyCancellable?
    lazy var bookQuiz: BookQuizKeeper = {
        let quiz = BookQuizKeeper()
        quiz.model = { [weak self] in self?.knowledgeModel() }
        return quiz
    }()
    lazy var bookAssistant: BookAssistant = {
        let assistant = BookAssistant(bookID: id)
        assistant.guidance = { [weak self] question, directory in
            guard let self, bookWiki.directory == directory else { return [] }
            return bookWiki.guidance(for: question)
        }
        return assistant
    }()
    /// Opens a passage the Book Assistant found in the book open in another tab.
    var revealInOtherBook: ((UUID, BookPassageIndex.Match) -> Bool)?
    @Published var readerNoteDraft: ReaderNoteDraft?
    @Published private(set) var bookmarkInProgress = false
    @Published private(set) var bookmarkFeedback: BookmarkFeedback?
    @Published private(set) var hasOpenedKnowledgeMap = false
    @Published private(set) var showsKnowledgeMap = false
    /// Whether the Graph has a tab beside the documents, shown or not.
    @Published private(set) var hasGraphTab = false
    /// A knowledge page for the Graph to open, as a chapter's questions from beside the reader.
    @Published var requestedKnowledgePage: KnowledgePageID?
    @Published private(set) var knowledgeMapState: KnowledgeMapState = .loading
    @Published private(set) var previousReadingPosition: ReadingPosition?

    let graphSemanticAnalysis = GraphSemanticAnalysis()
    private(set) var readingPosition: ReadingPosition?
    private var latestReadingPosition: ReadingPosition?
    private let history = ReadingHistory()
    private var activeBookID: UUID?
    private var manuscriptIdentity: FolderIdentity?
    private var forgetsCurrentDocument = false
    private(set) var isDuplicatedProject = false
    private var didCheckLaunch = false
    private var pendingProjectFile: ManuscriptSelection?
    private let bookmarkStore = ReaderBookmarks()
    private let readerNoteStore = ReaderNotes()
    private var openReaderNoteStore: ReaderNotes?
    private static let noteChanges = PassthroughSubject<(book: FolderIdentity, notes: [ReaderNote]), Never>()
    private var noteSubscription: AnyCancellable?
    private var openBookBookmarkStore: ReaderBookmarks?
    private var bookmarkFeedbackTimer: Task<Void, Never>?
    private var knowledgeMapTask: Task<Void, Never>?
    private var knowledgeMapEngine: DesktopExport?
    private var bookTask: Task<Void, Never>?
    /// The pages the build asked for last is to replace, and its revision.
    private var refreshUnderway: (preview: URL, revision: Int)?
    private var bookEngine: DesktopExport?
    private var folderChanges: AnyCancellable?
    private var folderReaderChanges: AnyCancellable?
    @Published private(set) var readingSource: String? {
        didSet { if readingSource != oldValue { rememberReadingSourceFile() } }
    }
    /// The chapter file being read, to find it again after a move outside mdPress.
    private var readingSourceRevision: ReaderSourceMonitor.Revision?
    @Published private var readingChapter: String?
    private var bookChapters: [String: ReadingPosition] = [:]
    private var bookSources: [String: String] = [:]
    /// A chapter renamed from the sidebar: its old page and its new source.
    private var renamedChapter: (chapter: String, source: String)?
    private var previewNeedsRefresh = false
    private var previewRevision = 0
    /// The saved preview on screen while nothing has confirmed yet that the
    /// book still builds to the same pages.
    private var uncheckedPreview: URL?
    private var bookContentsNeedsRefresh = false
    private var readerChanges: AnyCancellable?
    private var epubChanges: AnyCancellable?
    private var localShareChanges: AnyCancellable?

    let readerActions = ReaderActions()
    let translation = ReaderTranslation()
    let epubActions = EPUBReaderActions()
    let standaloneActions = StandaloneReaderActions()
    private(set) var inlineEdits: ReaderInlineEditSession?
    private var recoveryOwner: MarkdownDraftRecovery.Owner?
    private let sourceMonitor = ReaderSourceMonitor()
    private let projectMonitor = ProjectTreeMonitor()
    private var watchedSource: URL?
    private var sourceText: String?
    private var sourceReadTask: Task<Void, Never>?
    @Published private var externalChanges: [URL: SourceChange] = [:]
    private var requestedSourceReload: SourceChange?

    struct SourceChange: Identifiable {
        var id: URL { source }
        let source: URL
        let revision: ReaderSourceMonitor.Revision?
        let before: String?
        var after: String?
    }

    var observedSource: URL? {
        if let epub { return epub.source }
        if let standalone {
            if case .html = standalone { return activeHTMLSource }
            return standalone.url
        }
        guard let folder,
              let relative = showsFileDocument ? folder.selected?.relativePath : readingSource else { return nil }
        return folder.root.appendingPathComponent(relative)
    }

    var externalSourceChange: SourceChange? {
        observedSource.flatMap { externalChanges[$0.standardizedFileURL] }
    }

    #if MDPRESS_WORKFLOW_TESTS
    /// The checks have no app bundle: they are given the engine.
    private nonisolated static let engineURL = URL(fileURLWithPath: CommandLine.arguments.dropFirst().first ?? "")
    #else
    private nonisolated static let engineURL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/mdpress")
    #endif
    private let engine = DesktopExport(executable: Workspace.engineURL)
    private var sample: ReaderSample?
    private var choosingDestination = false
    private var operationTask: Task<Void, Never>?
    private var whenFinished: (() -> Void)?
    private var quickOpenTarget: (QuickOpenResult, Bool, URL?)?
    private var publishSource: (String, Int?, URL)?
    private var outlineChanged = false
    private(set) var lastFileMove: Data?
    private var movedFile: String?
    private var notesChangedProjectFiles = false

    init(knowledgeBase: KnowledgeBaseController? = nil) {
        self.knowledgeBase = knowledgeBase ?? KnowledgeBaseController()
        recentBooks = history.recent
        readerActions.onAutomaticSave = { [weak self] in self?.showFirstAutosaveFeedback() }
        readerChanges = readerActions.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
        epubChanges = epubActions.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
        localShareChanges = localBookShare.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
    }

    var canChooseBook: Bool {
        activity == nil && !choosingFormat && !isChangingProjectView && !showsQuickOpen && bookReferenceRequest == nil
            && !showsNotesOrganizer && publishTool == nil && readerNoteDraft == nil && !isApplyingProjectChanges
            && !isSavingUntitledMarkdown && !showsMarkdownImport
    }
    var canShowQuickOpen: Bool { canSwitchProjectViews && (folder?.snapshot != nil || preview != nil) }
    var canInsertBookReference: Bool {
        canSwitchProjectViews && hasBookView && projectView == .files && folder?.markdownDraft != nil &&
            folder?.isComposingMarkdown == false && folder?.hasDiskConflict == false && folder?.diskVersionMissing == false
    }

    func showBookReferences() {
        guard canInsertBookReference, let folder, let file = folder.selected?.id else { return }
        bookReferenceRequest = BookReferenceRequest(folder: folder, file: file, executable: Self.engineURL)
    }
    var hasActiveMarkdownEditor: Bool {
        untitledMarkdown != nil || readerActions.inlineEditStatus.isActive || (projectView == .files && folder?.markdownDraft != nil)
    }
    var markdownActions: LiveMarkdownEditorActions? {
        if let draft = untitledMarkdown { return draft.usesNativeEditor ? nil : draft.liveActions }
        guard showsFileDocument, projectView == .files, let folder,
              folder.markdownDraft != nil, !folder.usesNativeMarkdownEditor else { return nil }
        return folder.liveActions
    }

    var canFindInMarkdown: Bool {
        untitledMarkdown != nil || (projectView == .files && folder?.markdownDraft != nil && folder?.isComposingMarkdown != true)
    }
    var canSaveCurrentMarkdown: Bool {
        canChooseBook && (untitledMarkdown != nil || readerActions.inlineEditStatus.hasPending ||
            (projectView == .files && folder?.hasActiveChanges == true && folder?.isComposingMarkdown != true))
    }
    var canSaveAllMarkdown: Bool {
        canChooseBook && (readerActions.inlineEditStatus.hasPending ||
            (folder?.hasUnsavedMarkdown == true && folder?.isComposingMarkdown != true))
    }
    var canShowVersionHistory: Bool {
        guard canSwitchProjectViews, LocalHistory.shared != nil, folder?.isComposingMarkdown != true,
              let source = currentPage?.source else { return false }
        return folder?.snapshot?.item(at: source)?.kind == .markdown
    }
    var canCheckPublication: Bool { canSwitchProjectViews && folder?.snapshot != nil }
    var canOrganizeProject: Bool { canCheckPublication && folder?.hasUnsavedMarkdown != true && !readerActions.inlineEditStatus.hasPending }
    var canSetUpPages: Bool { canCheckPublication && canExport && !isUsingSample && folder?.isComposingMarkdown != true }
    var canStartLocalBookShare: Bool {
        manuscript != nil && hasBookView && activity == nil && folder?.isOpeningBook != true &&
            folder?.hasUnsavedMarkdown != true && folder?.isComposingMarkdown != true && !readerActions.inlineEditStatus.hasPending
    }
    var canOpenLocalBookShare: Bool {
        publishTool == nil && (localBookShare.isBusy || canChooseBook && manuscript != nil && hasBookView)
    }
    var canOrganizeNotes: Bool {
        canSwitchProjectViews && folder?.hasUnsavedMarkdown != true && folder?.isComposingMarkdown != true && !readerActions.inlineEditStatus.hasPending
    }
    var engineExecutable: URL { Self.engineURL }
    var shouldFinishBeforeQuitting: Bool { activity != nil || activeBookID != nil }
    private var selectedMarkdownFile: String? {
        guard projectView == .files, let folder else { return nil }
        if folder.markdownDraft != nil { return folder.selected?.relativePath }
        if case .markdown = folder.document { return folder.selected?.relativePath }
        return nil
    }
    var selectedExportFile: String? { exportOptions.scope == .manuscript ? exportManuscript : nil }
    var pagesCurrentFile: String? { selectedMarkdownFile }
    var canSelectChapters: Bool {
        guard let snapshot = folder?.snapshot, snapshot.bookCandidate == .none else { return false }
        return snapshot.files.contains { $0.kind == .markdown }
    }
    var exportBookTitle: String? {
        if let language = folder?.rootExportLanguage { return "\(DesktopExportScope.book.title) · \(language)" }
        return hasBookView ? DesktopExportScope.book.title : nil
    }
    var hasExportSelection: Bool { exportBookTitle != nil || selectedMarkdownFile != nil || canSelectChapters }
    var canExport: Bool { canChooseBook && hasExportSelection && folder?.hasUnsavedMarkdown != true && !readerActions.inlineEditStatus.hasPending }
    var exportName: String {
        selectedExportFile.map { URL(fileURLWithPath: $0).deletingPathExtension().lastPathComponent } ?? manuscriptName
    }

    struct ExportCheckSelection: Hashable {
        let project: URL
        let file: String?
        let scope: DesktopExportScope
        let choices: ExportChoices
        let formats: Set<BookFormat>
        let revision: Int
    }

    var exportCheckSelection: ExportCheckSelection? {
        guard let manuscript, exportOptions.issue != .format,
              exportOptions.scope != .manuscript || exportManuscript != nil else { return nil }
        var choices = exportOptions.choices
        choices.rootLanguage = exportOptions.scope == .book && folder?.rootExportLanguage != nil
        if exportOptions.scope != .selection { choices.chapters = [] }
        return ExportCheckSelection(project: manuscript, file: selectedExportFile, scope: exportOptions.scope,
                                    choices: choices, formats: exportOptions.formats, revision: exportCheckRevision)
    }

    /// Keep the options editable while a new selection is being checked.
    var exportInventoryState: ExportPlan.InventoryState {
        guard let checkedExport, checkedExport == exportCheckSelection else { return .updating }
        return exportCheckError == nil ? .current : .failed
    }

    var checkedPlan: ExportPlan? {
        guard exportOptions.issue == nil, exportInventoryState == .current else { return nil }
        return exportPlan
    }

    var mayContinueExport: Bool {
        guard let checkedPlan else { return false }
        return checkedPlan.draftBlocker == nil && !checkedPlan.pdfNeedsBrowser
    }

    var exportRequiresReview: Bool { checkedPlan?.preflight.issues.contains(where: { $0.severity == "error" }) == true }
    var canUseReader: Bool {
        preview != nil && !showsFileDocument && !choosingFormat && !showsKnowledgeMap && !showsQuickOpen
            && !showsNotesOrganizer && publishTool == nil
    }
    /// Whether the window shows a page that can be translated where it stands.
    var canTranslate: Bool {
        if case .html? = standalone { return true }
        return canUseReader || epub != nil || canFindInPDF
    }
    var translatedBook: ReaderTranslation.Book {
        let contents = bookContents
        return .init(id: manuscript?.path ?? "sample", title: contents?.title ?? manuscriptName,
                     chapterTitle: { contents?.title(ofChapter: $0) ?? "" })
    }
    var canUseBookmarks: Bool { canUseReader && activity == nil && !bookmarkInProgress && readerNoteDraft == nil }
    var pdfSearch: FolderPDFSearch? {
        if let search = standaloneActions.pdfSearch(in: standalone) { return search }
        guard projectView == .files, canChooseBook, let folder, case .pdf = folder.document else { return nil }
        return folder.pdfSearch
    }
    var canFindInPDF: Bool { pdfSearch != nil }
    var hasBookView: Bool { folder?.snapshot.map { $0.bookCandidate == .book } ?? (preview != nil) }
    var canSwitchProjectViews: Bool { canChooseBook && folder?.isOpeningBook != true }
    var canToggleProjectSidebar: Bool { folder != nil }
    var canToggleSidebar: Bool { canToggleProjectSidebar || hasBookView || epub?.hasNavigableContents == true }
    var showsFileSidebar: Bool { projectSidebarVisible && projectSidebarMode == .files }
    var sidebarVisible: Bool {
        projectSidebarVisible || epubActions.contentsVisible && epub != nil
    }
    var selectedBookChapter: String? {
        if showsFileDocument, let file = folder?.selected?.relativePath { return bookChapters[file]?.chapter }
        return readingChapter
    }
    var canShowProjectBook: Bool { hasBookView && projectView != .reading && canSwitchProjectViews }
    var canFocusReading: Bool { focusReading != .off || preview != nil || manuscript != nil || standalone != nil || epub != nil || untitledMarkdown != nil }
    var showsMarkdownSource: Bool {
        if let untitledMarkdown { return untitledMarkdown.showsSource }
        return projectView == .files && folder?.showsMarkdownSource == true
    }
    var sourceReturnsToBook: Bool {
        showsMarkdownSource && hasBookView && folder?.sourceBookPosition != nil
    }
    var returnToBookAction: (() -> Void)? {
        guard sourceReturnsToBook else { return nil }
        return showProjectBook
    }
    var canToggleMarkdownMode: Bool {
        if untitledMarkdown != nil { return canChooseBook }
        guard canSwitchProjectViews, let folder else { return false }
        if canUseReader { return true }
        guard projectView == .files, folder.selected?.kind == .markdown, !folder.isComposingMarkdown else { return false }
        if case .loading = folder.document { return false }
        return true
    }
    var canShowKnowledgeMap: Bool {
        canSwitchProjectViews && !showsKnowledgeMap && (folder?.snapshot != nil || preview != nil)
    }

    var projectView: ProjectView {
        if showsKnowledgeMap { return .graph }
        return showsFileDocument ? .files : .reading
    }

    var knowledgeMapCurrentDocument: String? {
        if let folder {
            if !showsFileDocument { return readingSource }
            return folder.selected?.kind == .markdown ? folder.selected?.relativePath : nil
        }
        return readingPosition?.chapter
    }

    func showQuickOpen() {
        guard canShowQuickOpen else { return }
        showsQuickOpen = true
    }

    func findInMarkdown(_ action: NSTextFinder.Action) {
        guard canFindInMarkdown else { return }
        if let untitledMarkdown { untitledMarkdown.find(action) }
        else { folder?.findInMarkdown(action) }
    }

    func findInDocument() {
        if let shownShelf { return shownShelf.findBooks() }
        if canFindInMarkdown { findInMarkdown(.showFindInterface) }
        else if canFindInPDF { pdfSearch?.open() }
        else if let standalone { standaloneActions.find(in: standalone) }
        else if epub != nil { epubActions.findInBook() }
        else if canUseReader { readerActions.findInBook() }
    }

    func findFromToolbar() {
        if canUseReader { readerActions.findInBook(toggle: true) }
        else { findInDocument() }
    }

    func saveCurrentMarkdown() {
        guard canSaveCurrentMarkdown else { return }
        if untitledMarkdown != nil {
            Task { await saveUntitledMarkdown() }
            return
        }
        if readerActions.inlineEditStatus.isActive {
            Task { await readerActions.saveInlineEdit() }
            return
        }
        guard let folder else { return }
        if folder.usesNativeMarkdownEditor { folder.saveMarkdown() }
        else { folder.liveActions.requestSave() }
    }

    /// Lists the earlier versions of the Markdown file on screen.
    func showVersionHistory() {
        guard canShowVersionHistory, let folder, let file = currentPage?.source else { return }
        Task { [weak self] in
            // A passage being edited in the book is saved or kept as a draft first.
            guard let self, await readerActions.finishInlineEditing(), await folder.synchronizeActiveEditor(),
                  self.folder === folder, currentPage?.source == file, let text = folder.currentText(of: file) else { return }
            versionHistory = .init(file: file, url: folder.root.appendingPathComponent(file), current: text)
        }
    }

    func restoreVersion(_ text: String, of file: String) async -> Bool {
        guard let folder, await folder.restoreVersion(text, of: file) else { return false }
        if self.folder === folder, !showsFileDocument { refreshInlinePreview() }
        showBookmarkFeedback(words("Version restored. The text it replaced is in Version History.",
                                   "已恢复。被替换的内容也留在历史版本中。"))
        return true
    }

    func attach(to window: NSWindow) { self.window = window }

    func openUntitledMarkdown(in directory: URL? = nil) {
        guard isEmpty else { return }
        didCheckLaunch = true
        untitledMarkdown = UntitledMarkdown(directory: directory)
    }

    /// Opens an untitled draft in a new tab; set by the app delegate.
    var openDraftInTab: (() -> Void)?

    /// Shows a saved draft in an open project that contains it, as source or
    /// in Live Preview; set by the app delegate.
    var showSavedDraft: ((URL, _ sourceMode: Bool) -> Bool)?

    /// Where a draft opened from this tab is saved by default: the folder of
    /// the open file, or the project's top level.
    var draftDirectory: URL? {
        guard !isUsingSample else { return nil }
        if let folder { return folder.newFileDirectory }
        if let standalone { return standalone.url.deletingLastPathComponent() }
        return untitledMarkdown?.directory
    }

    /// Opens the file a draft was just saved to when this project contains it.
    func showSavedFile(_ url: URL, sourceMode: Bool) -> Bool {
        guard !isUsingSample, canSwitchProjectViews, let folder, !folder.isComposingMarkdown else { return false }
        let root = folder.root.standardizedFileURL.resolvingSymlinksInPath().pathComponents
        let file = url.standardizedFileURL.resolvingSymlinksInPath()
        guard file.pathComponents.count > root.count, file.pathComponents.starts(with: root) else { return false }
        let path = file.pathComponents.dropFirst(root.count).joined(separator: "/")
        Task { [self] in
            guard await saveCurrentPosition(), self.folder === folder else { return }
            folder.start { [weak self] snapshot in
                guard let self, self.folder === folder else { return }
                guard let item = snapshot.item(at: path) else {
                    folder.issue = words("The file was saved. Reopen the folder to find it.", "文件已保存。请重新打开文件夹查找。")
                    return
                }
                openWorkspaceFile(item, editing: true, sourceMode: sourceMode)
            }
        }
        return true
    }

    func fallBackToUntitledSource() {
        guard let untitledMarkdown else { return }
        objectWillChange.send()
        untitledMarkdown.fallBackToSource()
    }

    /// Takes in the draft's latest text, or says why it could not.
    private func synchronizeUntitledMarkdown(_ draft: UntitledMarkdown, in window: NSWindow) async -> Bool {
        if await draft.synchronize() { return untitledMarkdown === draft }
        guard untitledMarkdown === draft, !draft.isComposing, window.attachedSheet == nil else { return false }
        let alert = NSAlert()
        alert.messageText = words("The editor couldn’t finish syncing.", "编辑器未能完成同步。")
        alert.informativeText = words("Your text is still here. Try again.", "内容仍保留在编辑器中，请重试。")
        await alert.beginSheetModal(for: window)
        return false
    }

    func updateUntitledMarkdown(_ text: String) {
        guard let untitledMarkdown else { return }
        untitledMarkdown.contents.text = text
        if let window, window.isDocumentEdited != untitledMarkdown.contents.isDirty {
            window.isDocumentEdited = untitledMarkdown.contents.isDirty
        }
    }

    /// Saves the draft, then shows the file in the open project that holds
    /// it, closing this tab, or opens its folder here.
    @discardableResult
    private func saveUntitledMarkdown(closing: Bool = false) async -> Bool {
        guard let draft = untitledMarkdown, let window, !isSavingUntitledMarkdown,
              !draft.isComposing, window.attachedSheet == nil else { return false }
        isSavingUntitledMarkdown = true
        let destination = await synchronizeUntitledMarkdown(draft, in: window) ? await draft.save(in: window) : nil
        isSavingUntitledMarkdown = false
        guard let destination else { return false }
        window.isDocumentEdited = false
        onSourceSaved?(destination, ReaderSourceMonitor.Revision.read(at: destination))
        if showSavedDraft?(destination, draft.showsSource) == true {
            untitledMarkdown = nil
            if !closing { window.close() }
            return true
        }
        if !closing {
            openManuscript(destination.deletingLastPathComponent(), selecting: destination.lastPathComponent,
                           editing: true, sourceMode: draft.showsSource)
        }
        return true
    }

    func saveAllMarkdown() {
        guard canSaveAllMarkdown, let folder else { return }
        Task {
            if readerActions.inlineEditStatus.hasPending, !(await readerActions.saveInlineEdit()) { return }
            if projectView == .files, !(await folder.synchronizeActiveEditor()) { return }
            guard self.folder === folder, folder.hasUnsavedMarkdown else { return }
            let wasReading = projectView == .reading
            if folder.saveAllMarkdown() {
                if wasReading {
                    if preview == nil { prepareProjectBook(folder) }
                    else { refreshInlinePreview() }
                }
            } else if !showsFileDocument {
                revealProjectSidebar()
                if let dirty = folder.openChapters.first(where: { folder.isChapterDirty($0.id) }) {
                    openWorkspaceFile(dirty)
                }
            }
        }
    }

    func chooseQuickOpenResult(_ result: QuickOpenResult, edit: Bool) {
        guard showsQuickOpen else { return }
        quickOpenTarget = (result, edit, manuscript)
        showsQuickOpen = false
    }

    func quickOpenClosed() {
        let target = quickOpenTarget
        quickOpenTarget = nil
        guard let (result, edit, root) = target, root == manuscript, canChooseBook else { return }
        switch result.target {
        case .file(let match):
            guard let item = folder?.snapshot?.item(at: match.item.relativePath) else { return }
            openWorkspaceFile(item, hit: match.hit, editing: edit, sourceMode: edit ? true : nil)
        case .chapter(let match):
            openIndexedChapter(ReadingPosition(chapter: match.file, anchor: match.anchor,
                                               offset: match.anchor == nil ? 0 : 1, chapterTitle: match.title,
                                               sectionTitle: match.section))
        }
    }

    private func openIndexedChapter(_ position: ReadingPosition, fromHistory: Bool = false) {
        leaveProjectHome()
        let preview = self.preview
        guard preview != nil || hasBookView else { return }
        if showsKnowledgeMap, !showsFileDocument, preview != nil, !previewNeedsRefresh {
            showsKnowledgeMap = false
        }
        if canUseReader {
            jump(to: position, recordingReturnPoint: !fromHistory,
                 failure: words("Couldn’t open this section.", "无法打开这个小节。"))
            return
        }
        guard folder?.isComposingMarkdown != true else { return }
        isChangingProjectView = true
        Task {
            defer { isChangingProjectView = false }
            if !showsKnowledgeMap, !(await saveCurrentPosition()) { return }
            guard folder?.isComposingMarkdown != true else { return }
            if showsFileDocument { checkWatchedSource() }
            let rebuild = self.preview == nil || previewNeedsRefresh ? folder : nil
            guard self.preview == preview || rebuild != nil else { return }
            if !fromHistory, let readingPosition, !readingPosition.isSameLocation(as: position) {
                previousReadingPosition = readingPosition
            }
            readingPosition = position
            showsKnowledgeMap = false
            if let rebuild { prepareProjectBook(rebuild) }
            else { showsFileDocument = false }
        }
    }

    func showPublishTool(_ tool: PublishTool) {
        let available: Bool
        switch tool {
        case .check: available = canCheckPublication
        case .organize: available = canOrganizeProject
        case .pages: available = canSetUpPages
        case .localShare: available = canOpenLocalBookShare
        }
        guard available else { return }
        publishTool = tool
        publishReturn = nil
        requestedMoveSource = nil
    }

    func startLocalBookShare(maxVisitors: Int, duration: Int) {
        guard canStartLocalBookShare, let manuscript else { return }
        localBookShare.start(book: manuscript, title: localShareBookTitle, engine: Self.engineURL,
                            maxVisitors: maxVisitors, duration: duration)
    }

    var localShareBookTitle: String {
        bookContents.flatMap { $0.title.isEmpty ? nil : $0.title } ?? manuscriptName
    }

    func showMarkdownImport() {
        guard canChooseBook else { return }
        showsMarkdownImport = true
    }

    /// The open PDF, EPUB or HTML page, which Import as Markdown offers first.
    var markdownImportCandidate: URL? {
        if let epub { return epub.source }
        switch standalone {
        case .pdf(let url): return url
        case .html(let document): return document.sourceURL.pathExtension.isEmpty ? nil : document.sourceURL
        default: return nil
        }
    }

    func showNotesOrganizer() {
        guard canOrganizeNotes else { return }
        showsNotesOrganizer = true
    }

    func notesOrganizationChanged(in root: URL) {
        guard let project = folder?.root, root.pathComponents.starts(with: project.pathComponents) else { return }
        notesChangedProjectFiles = true
    }

    func notesOrganizerClosed() {
        if notesChangedProjectFiles, let folder {
            folder.start { _ in }
            if showsKnowledgeMap { retryKnowledgeMap(keepingShownMap: true) }
            else { resetKnowledgeMap() }
        }
        notesChangedProjectFiles = false
        openPendingProjectFile()
    }

    /// Renames a chapter from the Contents sidebar, then reopens the book on
    /// the renamed chapter if it was the one being read.
    func renameChapter(_ position: ReadingPosition, to title: String) {
        guard canOrganizeProject, canChooseBook, let manuscript, let source = bookSources[position.chapter],
              confirmLeavingEditor() else { return }
        perform(words("Renaming…", "正在重命名…")) {
            let result = try await DesktopExport(executable: Self.engineURL)
                .renameChapter(project: manuscript, file: source, title: title)
            self.renamedChapter = (position.chapter, result.file)
            try await self.loadManuscript(manuscript)
        }
    }

    func createNextChapter(after position: ReadingPosition) {
        guard canOrganizeProject, canChooseBook, !isUsingSample, let folder, let source = bookSources[position.chapter],
              let title = NewBookChapter.requestTitle(after: position), self.folder === folder else { return }
        perform(words("Creating chapter…", "正在新建章节…")) { [self, folder] in
            guard await self.saveCurrentPosition(), self.folder === folder, !folder.hasUnsavedMarkdown else { return }
            let engine = DesktopExport(executable: Self.engineURL)
            do {
                let report = try await engine.checkPublishing(project: folder.root)
                guard self.folder === folder, !Task.isCancelled else { return }
                guard let chapter = NewBookChapter(title: title, after: source, in: folder.root, report: report) else {
                    self.showBookmarkFeedback(words("Check the chapter title and that the outline can be edited.",
                                                    "请检查章节标题，并确认图书目录可以编辑。"), isError: true)
                    return
                }
                self.isApplyingProjectChanges = true
                defer { self.isApplyingProjectChanges = false }
                let added = try await chapter.create(in: folder.root, engine: engine)
                guard self.folder === folder else { return }
                self.invalidateProjectBook()
                folder.start { [weak self, weak folder] snapshot in
                    guard let self, let folder, self.folder === folder else { return }
                    guard let item = snapshot.item(at: chapter.path),
                          folder.openFile(item, hit: ReaderEditTarget.caret(at: chapter.heading.utf16.count),
                                          editing: true, sourceMode: false) else {
                        self.showBookmarkFeedback(words("Created \(chapter.path). Open it in Files.",
                                                        "已创建 \(chapter.path)，请从文件列表打开。"), isError: true)
                        return
                    }
                    self.leaveProjectHome()
                    self.showsFileDocument = true
                    self.showsKnowledgeMap = false
                    if added {
                        self.selectProjectSidebar(.contents)
                    } else {
                        self.revealProjectSidebar()
                        self.showBookmarkFeedback(words("File created. Add it to the contents in Organize Project.",
                                                        "已新建文件。请在「整理项目」中将它加入目录。"), isError: true,
                                                  action: (words("Organize Project…", "整理项目…"),
                                                           { [weak self] in self?.showPublishTool(.organize) }))
                    }
                }
            } catch {
                self.showBookmarkFeedback(words("Couldn’t create the chapter. Check the folder and file permissions.",
                                                "无法新建章节，请检查文件夹和文件权限。"), isError: true)
            }
        }
    }

    /// Compares the book's SUMMARY.md with the posts on disk (new, renamed,
    /// deleted), leaving out what the author chose to ignore. A failure only
    /// hides the offer; it never touches the book.
    private func refreshOutlineSync(after delay: Duration = .zero) {
        outlineSyncTask?.cancel()
        // The book is still marked as opening here; the sidebar offers the
        // sync only once the project can be organized.
        guard !isUsingSample, let folder else {
            outlineSync = nil
            return
        }
        let root = folder.root
        let ignored = Set(UserDefaults.standard.stringArray(forKey: Self.outlineSyncIgnoredKey(root)) ?? [])
        outlineSyncTask = Task { [weak self, weak folder] in
            try? await Task.sleep(for: delay)
            guard !Task.isCancelled else { return }
            let engine = DesktopExport(executable: Self.engineURL)
            var plan = try? await engine.previewOutlineSync(project: root)
            if let all = plan {
                let kept = all.keys.filter { !ignored.contains($0) }
                if kept.isEmpty { plan = nil }
                else if kept.count < all.keys.count { plan = try? await engine.previewOutlineSync(project: root, keeping: kept) }
            }
            guard !Task.isCancelled, let self, let folder, self.folder === folder else { return }
            outlineSync = plan?.isEmpty == false ? plan : nil
        }
    }

    private static func outlineSyncIgnoredKey(_ root: URL) -> String {
        "outlineSyncIgnored:" + root.standardizedFileURL.path
    }

    /// Writes the proposed entries into SUMMARY.md and reopens the book.
    func applyOutlineSync() {
        guard canOrganizeProject, canChooseBook, let manuscript, let plan = outlineSync, confirmLeavingEditor() else { return }
        perform(words("Updating contents…", "正在更新目录…")) {
            try await DesktopExport(executable: Self.engineURL).applyOutlineSync(project: manuscript, plan: plan)
            self.outlineSync = nil
            try await self.loadManuscript(manuscript)
        }
    }

    /// Stops suggesting the changes now offered, for this book.
    func ignoreOutlineSync() {
        guard let plan = outlineSync, let folder else { return }
        let key = Self.outlineSyncIgnoredKey(folder.root)
        let ignored = Set(UserDefaults.standard.stringArray(forKey: key) ?? []).union(plan.keys)
        UserDefaults.standard.set(ignored.sorted(), forKey: key)
        outlineSync = nil
    }

    func requestFileMove(_ item: FolderProjectItem) {
        guard canOrganizeProject, item.kind == .markdown else { return }
        showPublishTool(.organize)
        requestedMoveSource = item.relativePath
    }

    func choosePublishSource(_ path: String, line: Int?) {
        guard let publishTool, let root = manuscript else { return }
        publishSource = (path, line, root)
        lastPublishIssue = PublishIssueLocation(file: path, line: line)
        publishReturn = publishTool
        self.publishTool = nil
    }

    func publishOutlineChanged() { outlineChanged = true }

    func publishMoveChanged(_ undo: Data?, file: String) {
        lastFileMove = undo
        movedFile = file
        outlineChanged = true
    }

    func publishToolClosed() {
        let changed = outlineChanged
        outlineChanged = false
        let source = publishSource
        publishSource = nil
        let moved = movedFile
        movedFile = nil
        guard canChooseBook, let folder else { return }
        if let (path, line, root) = source, root == manuscript, let item = folder.snapshot?.item(at: path) {
            let hit = line.flatMap { folder.index?.hit(at: $0, in: path) }
            openWorkspaceFile(item, hit: hit, editing: item.kind == .markdown && hit != nil,
                              refreshBookAfterOpen: changed)
        } else if let moved, let manuscript {
            openManuscript(manuscript, selecting: moved)
        } else if changed {
            reloadManuscript()
        }
    }

    var isUsingSample: Bool { sample.map { manuscript == $0.source } ?? false }

    var manuscriptName: String {
        if let manuscript {
            return isUsingSample ? words("Sample Book", "示例书") : manuscript.lastPathComponent
        }
        return words("No folder selected", "尚未选择文件夹")
    }

    var startupResumeTitle: String? { startupDocument?.title ?? history.latest?.name }

    func resumeOnLaunch(using behavior: ReaderStartupBehavior, previous: ReaderResumeDocument?) {
        guard !didCheckLaunch else { return }
        didCheckLaunch = true
        guard isEmpty else { return }
        startupDocument = previous
        switch behavior {
        case .resumeLastDocument: continueFromStartup()
        case .blankTab: break
        case .ask: asksStartupChoice = true
        }
    }

    func continueFromStartup() {
        guard isEmpty else { return }
        if let startupDocument {
            if !restoreDocument(startupDocument), case .project(_, _, let recent?) = startupDocument {
                missingBook = recent
            }
            return
        }
        if let last = history.latest { openRecent(last) }
    }

    func chooseManuscript() { chooseDocument(inNewWindow: false) }

    func chooseDocument(inNewWindow: Bool) {
        guard let url = chooseFolder(relocating: nil), let selection = ReaderSelection(url) else { return }
        routeOpen(selection, inNewWindow: inNewWindow)
    }

    private func routeOpen(_ selection: ReaderSelection, editing: Bool = false, inNewWindow: Bool = false) {
        if let openInTab { openInTab(selection, editing, inNewWindow) }
        else { openSelection(selection, editing: editing) }
    }

    /// Opens a file from the project this tab shows, as if chosen in its sidebar.
    func openContainedFile(_ url: URL) -> Bool {
        guard !isUsingSample, canSwitchProjectViews, let snapshot = folder?.snapshot else { return false }
        let path = snapshot.relativePath(of: url) ?? snapshot.relativePath(of: url.resolvingSymlinksInPath())
        guard let path, let item = snapshot.item(at: path), item.kind != .folder else { return false }
        openProjectFile(item)
        return true
    }

    func reportUnopenedDrop(_ names: [String]) {
        guard let first = names.first else { return }
        let message = names.count == 1
            ? words("mdPress can’t open “\(first)”. Drop Markdown, PDF, EPUB, HTML, or text files, or a folder.",
                    "mdPress 无法打开“\(first)”。可以拖入 Markdown、PDF、EPUB、HTML、文本文件或文件夹。")
            : words("mdPress can’t open \(names.count) of the dropped items. Drop Markdown, PDF, EPUB, HTML, or text files, or a folder.",
                    "有 \(names.count) 项无法打开。可以拖入 Markdown、PDF、EPUB、HTML、文本文件或文件夹。")
        showBookmarkFeedback(message, isError: true)
    }

    func reloadManuscript() {
        if let shownShelf {
            shownShelf.refresh(then: followShelf)
            return
        }
        if showsFileDocument, let folder, folder.hasDiskConflict {
            if folder.canReloadChangedSource { folder.reloadChangedSource() }
            else { folder.compareDiskChanges() }
            return
        }
        if externalSourceChange != nil {
            reloadChangedSource()
            return
        }
        reopenCurrentDocument()
    }

    private func reopenCurrentDocument() {
        if let standalone {
            let refreshed = ReaderSelection(standalone.url)
            if let refreshed, case .document = refreshed { openSelection(refreshed) }
            else { openSelection(.document(standalone)) }
        } else if let epub {
            openSelection(.epub(epub.source))
        } else if let manuscript, !isUsingSample {
            if isDuplicatedProject, let project = currentProjectTab {
                openManuscript(project.root, selecting: project.file, restoring: project, asDuplicate: true)
            } else {
                openManuscript(manuscript)
            }
        }
    }

    func openInCurrentTab(_ selection: ReaderSelection, editing: Bool = false) {
        didCheckLaunch = true
        // Even an apparently empty draft can have marked text in WebKit.
        // Replacement requests (Option-drop) must leave that editor intact.
        if untitledMarkdown != nil {
            openInTab?(selection, editing, false)
            return
        }
        if documentIdentity?.path == selection.identityURL.path {
            guard case .project(let manuscript) = selection, manuscript.file != nil else { return }
            pendingProjectFile = manuscript
            openPendingProjectFile()
        } else {
            openSelection(selection, editing: editing)
        }
    }

    func openPendingProjectFile() {
        guard canSwitchProjectViews, !choosingDestination, let target = pendingProjectFile,
              target.folder.path == manuscript?.path, let file = target.file,
              let folder, let snapshot = folder.snapshot else { return }
        pendingProjectFile = nil
        if let item = snapshot.item(at: file) {
            openProjectFile(item)
        } else {
            revealProjectSidebar()
            folder.issue = words("The selected file is unavailable.", "所选文件已不可用。")
        }
    }

    private func openSelection(_ selection: ReaderSelection, editing: Bool = false) {
        openingIdentity = selection.identityURL
        switch selection {
        case .project(let manuscript):
            openManuscript(manuscript.folder, selecting: manuscript.file, editing: editing)
        case .document(let document):
            openStandalone(document: document)
        case .epub(let url):
            openStandalone(epubURL: url)
        }
    }

    private func openStandalone(document: StandaloneDocument? = nil, epubURL: URL? = nil,
                                standalonePosition: StandaloneReadingHistory.Position? = nil, epubPosition: EPUBPosition? = nil) {
        guard canChooseBook, confirmLeavingEditor() else { return }
        perform(words("Opening the document…", "正在打开文档…"), reading: true) {
            var book: EPUBBook?
            if let epubURL {
                book = try await EPUBBook.open(epubURL, executable: Self.engineURL)
            }
            guard await self.saveCurrentPosition() else { return }
            try Task.checkCancellation()
            self.resetPublicationRoutes()
            self.clearWorkspace()
            self.activeBookID = nil
            self.readingPosition = nil
            self.manuscript = nil
            self.standaloneRevision += 1
            self.standalone = document
            self.standaloneActions.prepare(for: document?.url, position: standalonePosition)
            if case .html(let site) = document { self.activeHTMLSource = site.sourceFile(for: site.entry) }
            self.epubActions.prepareContents(for: book, position: epubPosition)
            self.epub = book
            self.putEPUBContentsAway()
        }
    }

    func openRecent(_ book: RecentBook) {
        guard canChooseBook, book.id != activeBookID else { return }
        if let url = history.resolve(book), let selection = ManuscriptSelection(url) {
            if openInTab != nil { routeOpen(.project(selection)) }
            else if untitledMarkdown == nil { openManuscript(url, replacing: book.id) }
        } else if untitledMarkdown != nil {
            // The welcome tab owns the Locate / Remove actions.
            openMissingRecentInTab?(book.id)
        } else {
            output = nil
            problem = nil
            missingBook = book
        }
    }

    func locateRecent(_ book: RecentBook) {
        if let url = chooseFolder(relocating: book) { openManuscript(url, replacing: book.id, relinking: book) }
    }

    func removeRecent(_ book: RecentBook) {
        history.remove(book.id)
        SavedPreview.remove(book.lastLocation)
        ShelfStore.remove(book.lastLocation)
        ReaderStartupHistory().forgetLastDocument(matching: book.id)
        recentBooks = history.recent
        if activeBookID == book.id {
            activeBookID = nil
            forgetsCurrentDocument = true
        }
        if missingBook?.id == book.id { missingBook = nil }
    }

    func clearRecent() {
        history.clear()
        SavedPreview.remove()
        ShelfStore.remove()
        ReaderStartupHistory().forgetLastDocument()
        forgetsCurrentDocument = true
        activeBookID = nil
        recentBooks = history.recent
        missingBook = nil
    }

    func rememberPosition(_ position: ReadingPosition, in directory: URL) {
        guard !showsFileDocument, directory == preview else { return }
        latestReadingPosition = position
        if showsSectionRelations { sectionRelations.follow(position, in: directory) }
        if let activeBookID {
            history.savePosition(position, for: activeBookID, progress: bookProgress(at: position), title: bookContents?.title)
        }
        if readingChapter != position.chapter { readingChapter = position.chapter }
        suggestUnderstandingCheck(at: position)
        let source = bookSources[position.chapter]
        if readingSource != source { readingSource = source }
        pageHistory.updateRenderedPosition(position, pageID: source ?? position.chapter, in: manuscript)
    }

    /// How much of the whole book lies before a position.
    private func bookProgress(at position: ReadingPosition) -> Double? {
        guard let index = chapterOrder[position.chapter] else { return nil }
        let fraction = position.fraction ?? 0
        if index == chapterOrder.count - 1, fraction > 0.95 { return 1 }
        return (Double(index) + fraction) / Double(chapterOrder.count)
    }

    func setHTMLSource(_ source: URL, revision: Int) {
        guard standaloneRevision == revision, case .html? = standalone else { return }
        activeHTMLSource = source
    }

    func watchSource() {
        let source = observedSource?.standardizedFileURL
        guard source != watchedSource else { return }
        watchedSource = source
        sourceText = nil
        sourceReadTask?.cancel()
        sourceMonitor.setSource(source) { [weak self] url, revision in
            self?.sourceChangedExternally(url, revision: revision)
        }
        if let source {
            loadWatchedText(source, revision: ReaderSourceMonitor.Revision.read(at: source))
        }
    }

    func checkWatchedSource() { sourceMonitor.checkForChanges() }

    private func loadWatchedText(_ source: URL, revision: ReaderSourceMonitor.Revision?, changed: Bool = false) {
        sourceReadTask?.cancel()
        sourceReadTask = Task { [weak self] in
            let text = await Task.detached { Self.readSourceText(source, revision: revision) }.value
            guard let self, !Task.isCancelled, watchedSource == source else { return }
            if changed {
                guard externalChanges[source]?.revision == revision else { return }
                if let text, externalChanges[source]?.before == text {
                    externalChanges[source] = nil
                    refreshInlinePreview()
                } else {
                    externalChanges[source]?.after = text
                    reloadReadOnlyDocument(source)
                }
            } else {
                sourceText = text
            }
        }
    }

    nonisolated private static func readSourceText(_ source: URL, revision: ReaderSourceMonitor.Revision?) -> String? {
        guard let revision, ["md", "markdown", "txt", "text", "html", "htm", "csv", "tsv"].contains(source.pathExtension.lowercased()),
              let handle = try? FileHandle(forReadingFrom: source) else { return nil }
        defer { try? handle.close() }
        let limit = 96 * 1024
        guard let data = try? handle.read(upToCount: limit + 1), data.count <= limit,
              ReaderSourceMonitor.Revision.read(at: source) == revision else { return nil }
        return String(data: data, encoding: .utf8)
    }

    private func sourceChangedExternally(_ url: URL, revision: ReaderSourceMonitor.Revision?) {
        guard observedSource?.standardizedFileURL == url else { return }
        // The editor and the rendered book can both hold this chapter, even
        // though only one is visible. The project monitor skips this path.
        if let folder, let item = folder.selected, item.kind == .markdown,
           folder.root.appendingPathComponent(item.relativePath).standardizedFileURL == url {
            folder.fileDidChangeExternally(url)
            if showsFileDocument {
                invalidateProjectBook()
                return
            }
        }
        let before = externalChanges[url]?.before ?? sourceText
        externalChanges[url] = SourceChange(source: url, revision: revision, before: before, after: nil)
        if requestedSourceReload?.source == url, requestedSourceReload?.revision != revision {
            requestedSourceReload = nil
        }
        loadWatchedText(url, revision: revision, changed: true)
        // Reading a book with nothing being edited: there is nothing to lose,
        // so show the newer chapter without asking.
        if !showsFileDocument, folder != nil, revision != nil, inlineEdits?.token == nil,
           !readerActions.hasInlineEdit, let change = externalChanges[url] {
            requestedSourceReload = change
            invalidateProjectBook()
            refreshInlinePreview()
            return
        }
        guard !showsFileDocument, let file = folder?.snapshot?.relativePath(of: url), inlineEdits?.token != nil else { return }
        // An inline editor with nothing typed in it closes and shows the newer
        // chapter; only a draft with unsaved changes asks which version to keep.
        Task { [weak self] in
            guard let self, observedSource?.standardizedFileURL == url else { return }
            _ = await readerActions.inlineSourceDidChange(file)
        }
    }

    /// A document mdPress only shows, never edits, has nothing to lose, so the
    /// newer file replaces it without asking. Called once the change is known
    /// to be real, so a file merely touched on disk is left alone.
    private func reloadReadOnlyDocument(_ source: URL) {
        guard observedSource?.standardizedFileURL == source, externalChanges[source]?.revision != nil else { return }
        let readOnly = if standalone != nil || epub != nil {
            true
        } else if showsFileDocument, let kind = folder?.selected?.kind {
            kind != .markdown
        } else {
            false
        }
        if readOnly { reloadChangedSource() }
    }

    func reloadChangedSource() {
        guard let change = externalSourceChange, change.revision != nil else { return }
        if !showsFileDocument, folder != nil, inlineEdits?.token != nil {
            // The inline editor asks before it discards a draft.
            return
        }
        if showsFileDocument, let folder, let selected = folder.selected {
            if folder.openFile(selected, rendered: true) { finishReloading(change) }
        } else if folder != nil {
            requestedSourceReload = change
            invalidateProjectBook()
            refreshInlinePreview()
        } else if case .html? = standalone, standaloneActions.reloadHTML() {
            finishReloading(change)
        } else {
            reopenCurrentDocument()
        }
    }

    private func acknowledgeSourceSave(_ source: URL, revision: ReaderSourceMonitor.Revision?) {
        let source = source.standardizedFileURL
        projectMonitor.acknowledge(source, revision: revision)
        if let revision, let readingSource, folder?.root.appendingPathComponent(readingSource).standardizedFileURL == source {
            readingSourceRevision = revision
        }
        guard let revision else {
            if source == watchedSource { checkWatchedSource() }
            return
        }
        sourceMonitor.acknowledge(revision, for: source)
        if let change = externalChanges[source], change.revision == revision || revision == ReaderSourceMonitor.Revision.read(at: source) {
            externalChanges[source] = nil
        }
        if source == watchedSource { loadWatchedText(source, revision: revision) }
    }

    private func finishReloading(_ change: SourceChange) {
        guard externalChanges[change.source]?.revision == change.revision else { return }
        externalChanges[change.source] = nil
        if change.source == watchedSource { loadWatchedText(change.source, revision: change.revision) }
    }

    func toggleBookmarks() {
        guard canUseReader else { return }
        changeSidePanel {
            self.showsBookmarks.toggle()
            if self.showsBookmarks {
                self.showsReaderNotes = false
                self.showsBookAssistant = false
                self.hideSectionRelations()
            }
        }
    }

    func toggleReaderNotes() {
        guard canUseReader else { return }
        changeSidePanel {
            self.showsReaderNotes.toggle()
            if self.showsReaderNotes {
                self.showsBookmarks = false
                self.showsBookAssistant = false
                self.hideSectionRelations()
            }
        }
    }

    /// The panel beside the reader shows one of bookmarks, notes, the
    /// assistant, or the current section's relations.
    func toggleBookAssistant() {
        guard canUseReader else { return }
        if knowledgeBase.isEnabled {
            knowledgeBase.toggleAssistant()
            return
        }
        changeSidePanel {
            self.showsBookAssistant.toggle()
            if self.showsBookAssistant {
                self.showsBookmarks = false
                self.showsReaderNotes = false
                self.hideSectionRelations()
                // Questions start from the knowledge pages, if the book has them.
                if let preview = self.preview { Task { await self.readKnowledgePages(for: preview) } }
            }
        }
    }

    func toggleSectionRelations() {
        guard canUseReader else { return }
        changeSidePanel {
            if self.showsSectionRelations {
                self.hideSectionRelations()
                return
            }
            self.showsSectionRelations = true
            self.showsBookmarks = false
            self.showsReaderNotes = false
            self.showsBookAssistant = false
            if let preview = self.preview {
                self.sectionRelations.follow(self.latestReadingPosition ?? self.readingPosition, in: preview)
                self.bookAssistant.refreshConfiguration()
                Task { await self.readKnowledgePages(for: preview) }
            }
        }
    }

    /// Reads the book's knowledge pages, and which chapters changed since
    /// they were written.
    private func readKnowledgePages(for directory: URL) async {
        guard let root = folder?.root ?? manuscript else { return }
        await bookWiki.preparing {
            await bookAssistant.prepareIndex(for: directory)
            guard preview == directory, let index = bookAssistant.preparedIndex(for: directory) else { return }
            await bookWiki.attach(root: root, directory: directory, index: index)
            await bookQuiz.attach(root: root)
        }
    }

    /// Has the AI model chosen in Settings write knowledge pages for these chapters.
    func writeKnowledgePages(_ chapters: [BookWiki.Chapter]) {
        guard let model = knowledgeModel() else { return }
        bookWiki.write(chapters, bookTitle: model.bookTitle, model: model.name, generate: model.generate)
    }

    /// The AI model chosen in Settings, to write about the open book.
    private func knowledgeModel() -> BookQuizKeeper.Model? {
        guard let configuration = bookAssistant.bookToolConfiguration() else { return nil }
        return BookQuizKeeper.Model(name: configuration.model,
                                    bookTitle: bookAssistant.bookTitle.isEmpty ? manuscriptName : bookAssistant.bookTitle) {
            instructions, input, limit in
            try await configuration.generateText(instructions: instructions, input: input, maxOutputTokens: limit)
        }
    }

    private func hideSectionRelations() {
        guard showsSectionRelations else { return }
        showsSectionRelations = false
        sectionRelations.pause()
    }

    private var knowledgePreparation: Task<Void, Never>?

    /// Whether the knowledge pages must follow a rebuild at once: a panel or
    /// the Graph shows them, or pages are being written from the book's text.
    private var needsCurrentKnowledgePages: Bool {
        showsSectionRelations || showsBookAssistant || showsKnowledgeMap || bookWiki.isWriting
    }

    /// Prepares the book's knowledge in the background once the reader has
    /// settled, so Section Relations, the Graph and the Book Assistant open
    /// ready: the section graph first, then, unless the Mac is saving power
    /// or running hot, the assistant's passages and the Graph's concepts.
    /// A rebuild after a save starts it again; the old results answer until
    /// the new ones are ready.
    private func scheduleKnowledgePreparation() {
        knowledgePreparation?.cancel()
        knowledgePreparation = nil
        guard let directory = preview else { return }
        guard BookKnowledgePreparation.isEnabled || needsCurrentKnowledgePages else { return }
        knowledgePreparation = Task { [weak self] in
            try? await Task.sleep(for: BookKnowledgePreparation.settleDelay)
            guard let self, !Task.isCancelled, preview == directory else { return }
            // An open Section Relations panel already follows the new build.
            if BookKnowledgePreparation.isEnabled { sectionRelations.prepare(directory) }
            // Open panels need the pages to match the rebuilt text whatever the Mac's power state.
            if needsCurrentKnowledgePages {
                await readKnowledgePages(for: directory)
            }
            try? await Task.sleep(for: BookKnowledgePreparation.settleDelay)
            await sectionRelations.finishPreparing()
            guard !Task.isCancelled, preview == directory, BookKnowledgePreparation.isEnabled else { return }
            if BookKnowledgePreparation.canDoMoreWork { await readKnowledgePages(for: directory) }
            guard !Task.isCancelled, preview == directory else { return }
            if let root = folder?.root {
                await Task.detached(priority: .utility) {
                    SavedPreview.addIndexes(of: directory, to: root, language: DesktopExport.readerLanguage)
                }.value
            }
            guard !Task.isCancelled, preview == directory, BookKnowledgePreparation.canDoMoreWork else { return }
            // A project's Graph needs the engine; a built book's is read here.
            if folder == nil, knowledgeMapTask == nil, !showsKnowledgeMap, case .loading = knowledgeMapState {
                prepareKnowledgeMap(in: directory)
            }
        }
    }

    /// Opens a section the Section Relations panel lists. Return to Reading
    /// Position (⌘[) comes back to where the reader was.
    func openSectionPosition(_ position: ReadingPosition) {
        jump(to: position, failure: words("Couldn’t open this section.", "无法打开这一节。"))
    }

    private var isChangingSidePanel = false

    /// Shows or hides a panel beside the reader. The page narrows or widens
    /// and its text reflows, so the reader's place is kept across the change.
    private func changeSidePanel(_ change: @escaping () -> Void) {
        guard !isChangingSidePanel, let view = documentDock?.documentView else {
            change()
            return
        }
        isChangingSidePanel = true
        Task { [self] in
            let position = await ReaderSplitPosition.capture(in: view)
            change()
            isChangingSidePanel = false
            _ = await position.restore(in: view)
        }
    }

    /// Opens a passage the Book Assistant cited, scrolled to its sentence,
    /// or to its section when the sentence can't be found on the page.
    func openBookPassage(_ match: BookPassageIndex.Match) {
        returnsToGraph = false
        if let book = match.passage.book, book.id != id {
            if revealInOtherBook?(book.id, match) != true {
                showBookmarkFeedback(words("Couldn’t open this passage in “\(book.title)”. Check that the book is still open.",
                                           "无法在《\(book.title)》中打开这段原文，请确认这本书仍然打开。"), isError: true)
            }
            return
        }
        let target = ReaderNoteTarget(position: passagePosition(match.passage), source: nil, quote: match.quote,
                                      before: "", after: "", paragraph: -1, start: -1)
        reveal(target, forSavedNote: false)
    }

    private func passagePosition(_ passage: BookPassageIndex.Passage) -> ReadingPosition {
        ReadingPosition(chapter: passage.chapter, anchor: passage.anchor, offset: passage.anchor == nil ? 0 : 1,
                        chapterTitle: passage.chapterTitle, sectionTitle: passage.heading)
    }

    func annotateSelection(addNote: Bool) {
        guard canUseBookmarks, readerNoteDraft == nil, let directory = preview else { return }
        bookmarkInProgress = true
        Task {
            defer { bookmarkInProgress = false }
            let target = await readerActions.captureNoteTarget()
            guard preview == directory else { return }
            showsReaderNotes = true
            showsBookmarks = false
            showsBookAssistant = false
            hideSectionRelations()
            guard let target else {
                showBookmarkFeedback(translation.mode == .original
                    ? words("Select text within a single paragraph or list item.", "请在同一段落或列表项中选中文字。")
                    : words("Select text in the original, within a single paragraph or list item.", "请在原文的同一段落或列表项中选中文字。"), isError: true)
                return
            }
            guard let draft = noteDraft(for: target) else { return }
            if addNote {
                readerNoteDraft = draft
            } else if draft.original == nil {
                _ = saveReaderNote(draft, text: "")
            } else {
                showBookmarkFeedback(words("This passage is already highlighted.", "这段文字已有高亮。"))
            }
        }
    }

    /// The reader whose selected text the Edit menu's selection commands act on.
    private var selectionReader: ReaderActions? {
        if canUseReader, readerActions.textSelection != nil { return readerActions }
        if showsFileDocument, let reader = folder?.reader, reader.textSelection != nil { return reader }
        return nil
    }
    var hasReaderTextSelection: Bool { selectionReader != nil }

    func performSelectionAction(_ action: ReaderSelectionAction) {
        selectionReader?.requestSelectionAction(action)
    }

    /// Saves text, such as an answer about the selection, as a note on it.
    func noteSelection(_ body: String) {
        guard canUseBookmarks, readerNoteDraft == nil, let directory = preview else { return }
        Task {
            let target = await readerActions.captureNoteTarget()
            guard preview == directory else { return }
            guard let target else {
                showBookmarkFeedback(words("Select text within a single paragraph or list item to save a note.",
                                           "请在同一段落或列表项中选中文字，再保存笔记。"), isError: true)
                return
            }
            guard let draft = noteDraft(for: target) else { return }
            guard saveReaderNote(draft, text: draft.body.isEmpty ? body : draft.body + "\n\n" + body) == nil else { return }
            showsReaderNotes = true
            showsBookmarks = false
            showsBookAssistant = false
            hideSectionRelations()
        }
    }

    func editReaderNote(_ note: ReaderNote) {
        guard canUseBookmarks, let draft = noteDraft(for: note.target) else { return }
        readerNoteDraft = draft
    }

    private func noteDraft(for target: ReaderNoteTarget) -> ReaderNoteDraft? {
        guard refreshReaderNotes() else { return nil }
        return ReaderNoteDraft(target: target, original: readerNotes.first { $0.target.matches(target) })
    }

    private func publishReaderNotes(_ notes: [ReaderNote], in manuscript: URL) {
        readerNotes = notes
        if let book = try? readerFolderIdentity(manuscript) { Self.noteChanges.send((book, notes)) }
    }

    /// Keep the sheet's original version and the writer's text intact on conflict.
    func saveReaderNote(_ draft: ReaderNoteDraft, text: String) -> String? {
        let failure = words("Couldn’t save this annotation. Please try again.", "无法保存标记，请重试。")
        guard let manuscript, let store = openReaderNoteStore else { return failure }
        do {
            let saved = try store.save(draft.note(with: text), for: manuscript, replacing: draft.original)
            publishReaderNotes(saved, in: manuscript)
            showBookmarkFeedback(text.isEmpty ? words("Highlight saved", "已保存高亮") : words("Note saved", "已保存笔记"))
            return nil
        } catch is ReaderNotes.Conflict {
            refreshReaderNotes()
            let message = words("This annotation changed elsewhere. Copy your text and reopen the note to review the latest version.",
                                "这处标记已在别处变更。请复制你写的内容，再打开笔记查看最新版本。")
            showBookmarkFeedback(message, isError: true)
            return message
        } catch {
            showBookmarkFeedback(failure, isError: true)
            return failure
        }
    }

    func openReaderNote(_ note: ReaderNote) {
        returnsToGraph = false
        reveal(note.target, forSavedNote: true)
    }

    private func reveal(_ target: ReaderNoteTarget, forSavedNote: Bool) {
        guard canUseBookmarks, let directory = preview else { return }
        dismissBookmarkFeedback()
        bookmarkInProgress = true
        Task { [self] in
            let origin = await readerActions.captureBookmarkPosition()
            guard preview == directory else { bookmarkInProgress = false; return }
            readerActions.navigate(to: target) { [weak self] opened, found in
                guard let self else { return }
                bookmarkInProgress = false
                guard preview == directory else { return }
                if opened, let origin, !origin.isSameLocation(as: target.position) {
                    previousReadingPosition = origin
                }
                if !opened {
                    let message = forSavedNote
                        ? words("Couldn’t find the annotated chapter.", "找不到标记所在的章节。")
                        : words("Couldn’t open this passage.", "无法打开这段原文。")
                    showBookmarkFeedback(message, isError: true)
                } else if forSavedNote && !found {
                    showBookmarkFeedback(words("The passage changed. The original quotation is saved in your notes.", "原文已变动，摘录仍保存在阅读笔记中。"), isError: true)
                }
            }
        }
    }

    func removeReaderNote(_ note: ReaderNote) {
        guard canUseBookmarks, let manuscript, let store = openReaderNoteStore else { return }
        do {
            let saved = try store.remove(note, from: manuscript)
            publishReaderNotes(saved, in: manuscript)
            showBookmarkFeedback(words("Annotation removed", "已删除标记"))
        } catch is ReaderNotes.Conflict {
            refreshReaderNotes()
            showBookmarkFeedback(words("This annotation changed elsewhere. Review it before deleting.",
                                       "这处标记已在别处变更，请查看后再删除。"), isError: true)
        } catch {
            showBookmarkFeedback(words("Couldn’t remove this annotation. Please try again.", "无法删除标记，请重试。"), isError: true)
        }
    }

    func projectNoteAction(_ note: ReaderNote) -> ReaderProjectNoteAction? {
        guard !isUsingSample, let project = folder?.snapshot else { return nil }
        if ReaderProjectNotes.savedPath(for: note, in: project) != nil {
            return .open
        }
        guard ReaderProjectNotes.canCapture(note, in: project) else { return nil }
        return .save
    }

    func captureOrOpenProjectNote(_ note: ReaderNote) {
        guard canChooseBook, canUseBookmarks, !isUsingSample, let folder, let project = folder.snapshot else { return }
        if let path = ReaderProjectNotes.savedPath(for: note, in: project), let item = project.item(at: path) {
            openWorkspaceFile(item)
            return
        }
        do {
            let path = try ReaderProjectNotes.capture(note, in: project)
            folder.start { [weak self, weak folder] snapshot in
                guard let self, let folder, self.folder === folder, snapshot.item(at: path) != nil else { return }
                if showsKnowledgeMap { retryKnowledgeMap(keepingShownMap: true) }
                else { resetKnowledgeMap() }
            }
            let directory = (path as NSString).deletingLastPathComponent
            showBookmarkFeedback(words("Saved to \(directory) in Project Files", "已保存到项目文件的「\(directory)」文件夹"))
        } catch {
            showBookmarkFeedback(words("Couldn’t save a project note. Check that the original is still in this project and the folder is writable.",
                                       "无法保存项目笔记。请确认原文仍在项目中，并且文件夹可写。"), isError: true)
        }
    }

    func exportReaderNotes() {
        guard canUseBookmarks, let title = readerNotesMap?.title else { return }
        let panel = NSSavePanel()
        panel.title = words("Export Reading Notes", "导出阅读笔记")
        panel.allowedContentTypes = [UTType(filenameExtension: "md") ?? .plainText]
        panel.nameFieldStringValue = "\(title)\(words("-notes", "-笔记")).md"
        guard panel.runModal() == .OK, let file = panel.url, refreshReaderNotes(), let map = readerNotesMap else { return }
        do {
            try map.markdown.write(to: file, atomically: true, encoding: .utf8)
            showBookmarkFeedback(words("Reading notes exported", "已导出阅读笔记"))
        } catch {
            showBookmarkFeedback(words("Couldn’t export notes here. Choose another location.", "无法在此处导出笔记，请选择其他位置。"), isError: true)
        }
    }

    func addBookmark() {
        guard canUseBookmarks, let directory = preview, let manuscript, let store = openBookBookmarkStore else { return }
        bookmarkInProgress = true
        Task {
            defer { bookmarkInProgress = false }
            let position = await readerActions.captureBookmarkPosition()
            guard preview == directory else { return }
            guard let position else {
                showBookmarkFeedback(words("The page is still loading. Try again in a moment.", "章节还在加载，请稍后再试。"), isError: true)
                return
            }
            do {
                let count = bookmarks.count
                bookmarks = try store.add(position, for: manuscript)
                showBookmarkFeedback(bookmarks.count == count
                    ? words("Already bookmarked", "此处已有书签")
                    : words("Bookmark added", "已添加书签"))
            } catch {
                showBookmarkFeedback(words("Couldn’t save this bookmark. Please try again.", "无法保存书签，请重试。"), isError: true)
            }
        }
    }

    // MARK: - Suggested links

    /// Whether the book's Markdown can take links here: an open project's book, read in the reader.
    var canSuggestLinks: Bool {
        folder != nil && canUseBookmarks && !isFindingLinks && folder?.isComposingMarkdown != true && inlineEdits?.token == nil
    }

    /// Where Section Relations can offer to add links: a project's book, whose Markdown is here.
    var linkSuggestionAction: (() -> Void)? {
        guard folder != nil else { return nil }
        return { [weak self] in self?.suggestLinks() }
    }

    /// Whether a file has changes not yet saved, in an editor, an inline
    /// edit or a recovered draft, which links must not write over.
    private func isInUse(_ file: String, in folder: FolderSession) -> Bool {
        folder.isChapterDirty(file) || inlineEdits?.activeSource == file
    }

    /// Finds the places the book names its own chapters and sections without
    /// linking to them, for the reader to review.
    func suggestLinks() {
        guard canSuggestLinks, let folder, let directory = preview else { return }
        isFindingLinks = true
        let working = showWorking(words("Looking for links…", "正在查找链接…"))
        Task { [weak self] in
            guard let self else { return }
            defer { isFindingLinks = false; endWorking(working) }
            _ = await folder.flushAutosave()
            guard let snapshot = folder.snapshot else { return }
            let result = await Task.detached(priority: .userInitiated) {
                let graph = try BookSectionGraph.build(in: directory)
                return try BookLinkSuggestions.find(in: graph, site: directory) { path in
                    guard snapshot.item(at: path)?.kind == .markdown, let url = snapshot.fileURL(for: path) else { return nil }
                    return try? MarkdownDraft(contentsOf: url).text
                }
            }.result
            guard self.folder === folder, preview == directory else { return }
            switch result {
            case .success(let all):
                let found = all.filter { !self.isInUse($0.source, in: folder) }
                if !found.isEmpty {
                    linkSuggestions = LinkSuggestionSet(suggestions: found)
                } else if all.isEmpty {
                    showBookmarkFeedback(words("Every chapter and section the book names is already linked",
                                               "书中提到的章节和小节都已加上链接"))
                } else {
                    showBookmarkFeedback(words("Links could be added only in files with unsaved changes. Save them, then try again.",
                                               "可添加链接的文件都有未保存的修改，请先保存再试。"))
                }
            case .failure:
                showBookmarkFeedback(words("Couldn’t look for links in this book.", "无法在本书中查找可添加的链接。"), isError: true)
            }
        }
    }

    /// Writes the accepted links into the Markdown, with a moment to undo them.
    func addLinks(_ chosen: [BookLinkSuggestions.Suggestion]) {
        linkSuggestions = nil
        applyEdits(chosen.map(\.edit), undone: words("Removed the links", "已撤销链接")) { count in
            count == 1 ? words("Added 1 link", "已添加 1 个链接") : words("Added \(count) links", "已添加 \(count) 个链接")
        }
    }

    /// Looks over the whole book for names spelled more than one way, sections
    /// named before they're explained, and glossary terms no chapter uses.
    func checkBook() {
        guard canSuggestLinks, let folder, let directory = preview else { return }
        isFindingLinks = true
        let working = showWorking(words("Checking the book…", "正在检查全书…"))
        Task { [weak self] in
            guard let self else { return }
            defer { isFindingLinks = false; endWorking(working) }
            _ = await folder.flushAutosave()
            guard let snapshot = folder.snapshot else { return }
            let result = await Task.detached(priority: .userInitiated) {
                try BookCheck.run(on: try BookSectionGraph.build(in: directory), site: directory) { path in
                    guard snapshot.item(at: path)?.kind == .markdown, let url = snapshot.fileURL(for: path) else { return nil }
                    return try? MarkdownDraft(contentsOf: url).text
                }
            }.result
            guard self.folder === folder, preview == directory else { return }
            switch result {
            case .success(var report):
                // A file with changes not yet saved is checked once they are.
                let busy = Set((report.spellings.flatMap { $0.occurrences.map(\.source) } + report.namedEarly.map(\.source))
                    .filter { self.isInUse($0, in: folder) })
                report.namedEarly.removeAll { busy.contains($0.source) }
                report.spellings = report.spellings.compactMap { spelling in
                    let occurrences = spelling.occurrences.filter { !busy.contains($0.source) }
                    return occurrences.isEmpty ? nil : BookCheck.Spelling(preferred: spelling.preferred, preferredCount: spelling.preferredCount,
                                                                          variants: spelling.variants, occurrences: occurrences)
                }
                report.filesInUse = busy.count
                bookCheck = BookCheckSet(report: report)
            case .failure:
                showBookmarkFeedback(words("Couldn’t check this book.", "无法检查这本书。"), isError: true)
            }
        }
    }

    func fixBook(_ edits: [MarkdownEdits.Edit]) {
        bookCheck = nil
        applyEdits(edits, undone: words("Undid the changes", "已撤销修改")) { count in
            count == 1 ? words("Made 1 change", "已修改 1 处") : words("Made \(count) changes", "已修改 \(count) 处")
        }
    }

    /// Shows a glossary term the check found unused, with a way back to the check.
    func openGlossaryTerm(_ term: BookCheck.UnusedTerm, chosen: Set<String>) {
        guard let found = bookCheck else { return }
        bookCheck = nil
        openIndexedChapter(ReadingPosition(chapter: term.chapter, anchor: term.anchor, offset: term.anchor == nil ? 0 : 1,
                                           chapterTitle: nil, sectionTitle: term.term))
        showBookmarkFeedback(words("“\(term.term)” in the glossary", "术语表中的「\(term.term)」"), action: (words("Back to Check", "返回检查"), { [weak self] in
            guard let self, self.canSuggestLinks else { return }
            self.dismissBookmarkFeedback()
            self.bookCheck = BookCheckSet(report: found.report, chosen: chosen)
        }))
    }

    /// Writes accepted changes into the Markdown, with a moment to undo them.
    private func applyEdits(_ chosen: [MarkdownEdits.Edit], undone: String, done: (Int) -> String) {
        guard let folder, let snapshot = folder.snapshot, !chosen.isEmpty else { return }
        let allowed = chosen.filter { !isInUse($0.source, in: folder) }
        let outcome = MarkdownEdits.apply(allowed) { snapshot.fileURL(for: $0) }
        LocalHistory.shared?.rememberBatch(outcome.written.map { ($0.source, $0.before, $0.after, $0.count) }, in: snapshot.root)
        linksSaved(outcome.written, in: folder)
        let skipped = outcome.skipped + chosen.count - allowed.count
        guard outcome.added > 0 else {
            showBookmarkFeedback(words("Nothing was changed: the files changed since. Try again.",
                                       "未作修改：相关文件已有改动，请重试。"), isError: true)
            return
        }
        let message = skipped == 0 ? done(outcome.added)
            : done(outcome.added) + words(" · \(skipped) skipped because their files changed", " · \(skipped) 处因文件已改动而跳过")
        showBookmarkFeedback(message, action: (words("Undo", "撤销"), { [weak self] in self?.undoEdits(outcome.written, undone: undone) }))
    }

    func reviewLastBatch() {
        guard canCheckPublication, let folder, let snapshot = folder.snapshot, let history = LocalHistory.shared else { return }
        let batch = MarkdownEdits.lastBatch(in: snapshot, history: history) { isInUse($0, in: folder) }
        guard !batch.available.isEmpty || !batch.skipped.isEmpty else {
            showBookmarkFeedback(words("No recent batch edits in this project.", "本项目没有可撤销的批量修改。"))
            return
        }
        let alert = NSAlert()
        alert.messageText = words("Undo the last batch edit?", "撤销上次批量修改？")
        let paths = batch.available.map(\.source)
        var lines = [words("Files to restore (\(paths.count))", "将恢复的文件（\(paths.count)）")] + paths
        if !batch.skipped.isEmpty {
            lines += ["", words("Changed, in use or unavailable. These files will be kept.", "以下文件已有改动、正在编辑或无法恢复，将保持原样。")]
            lines += batch.skipped
        }
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 390, height: min(218, 28 + 22 * lines.count)))
        let list = NSTextView(frame: scroll.bounds)
        list.isEditable = false
        list.isVerticallyResizable = true
        list.autoresizingMask = [.width]
        list.font = .systemFont(ofSize: NSFont.systemFontSize)
        list.string = lines.joined(separator: "\n")
        scroll.documentView = list
        scroll.hasVerticalScroller = true
        alert.accessoryView = scroll
        if !paths.isEmpty { alert.addButton(withTitle: words("Undo Changes", "撤销修改")) }
        alert.addButton(withTitle: paths.isEmpty ? words("Close", "关闭") : words("Cancel", "取消"))
        guard alert.runModal() == .alertFirstButtonReturn, !paths.isEmpty, self.folder === folder else { return }
        undoEdits(batch.available, undone: words("Undid the last batch edit", "已撤销上次批量修改"))
    }

    private func undoEdits(_ written: [MarkdownEdits.Written], undone: String) {
        dismissBookmarkFeedback()
        guard let folder else { return }
        // A file being edited again keeps the changes; the edit wins.
        let free = written.filter { !isInUse($0.source, in: folder) && folder.snapshot?.fileURL(for: $0.source) == $0.url }
        var (restored, kept) = MarkdownEdits.undo(free)
        kept += written.reduce(0) { $0 + $1.count } - free.reduce(0) { $0 + $1.count }
        if let root = folder.snapshot?.root {
            LocalHistory.shared?.didUndo(restored.map { ($0.source, $0.before, $0.after) }, in: root)
        }
        linksSaved(restored, in: folder)
        showBookmarkFeedback(kept == 0 ? undone
                             : kept == 1 ? words("1 change was kept because its file changed since", "1 处所在文件已有改动，未撤销")
                             : words("\(kept) changes were kept because their files changed since", "\(kept) 处所在文件已有改动，未撤销"),
                             isError: kept > 0)
    }

    /// Tells the project, the reader and other windows about files the changes touched.
    private func linksSaved(_ files: [MarkdownEdits.Written], in folder: FolderSession) {
        guard !files.isEmpty, self.folder === folder else { return }
        // As for a save in the editor: this window and the others reload the file.
        for file in files {
            sourceDidSave(file.url, revision: file.revision)
            onSourceSaved?(file.url, file.revision)
        }
    }

    func openBookmark(_ bookmark: ReaderBookmark) {
        jump(to: bookmark.position, failure: words("Couldn’t find the bookmarked chapter.", "找不到该书签所在的章节。"))
    }

    /// Opens the Graph in its tab, or closes it, tab and all, when it shows.
    func showKnowledgeMap() {
        if showsKnowledgeMap {
            NSApp.keyWindow?.makeFirstResponder(nil)
            showsKnowledgeMap = false
            hasGraphTab = false
            return
        }
        guard canShowKnowledgeMap else { return }
        isChangingProjectView = true
        Task {
            defer { isChangingProjectView = false }
            if canUseReader { readingSource = await readerActions.captureMarkdownSource() }
            guard await saveCurrentPosition() else { return }
            guard folder?.isComposingMarkdown != true else { return }
            if knowledgeMapTask == nil { retryKnowledgeMap() }
            NSApp.keyWindow?.makeFirstResponder(nil)
            hasOpenedKnowledgeMap = true
            hasGraphTab = true
            showsKnowledgeMap = true
            knowledgeBase.revealDocument()
            if let preview { Task { await readKnowledgePages(for: preview) } }
        }
    }

    /// Shows the document under the Graph and keeps the Graph's tab.
    func leaveKnowledgeMap() {
        guard showsKnowledgeMap else { return }
        NSApp.keyWindow?.makeFirstResponder(nil)
        showsKnowledgeMap = false
    }

    /// Closes the Graph's tab, and the Graph when it shows.
    func closeGraphTab() {
        if showsKnowledgeMap { showKnowledgeMap() } else { hasGraphTab = false }
    }

    func retryKnowledgeMap() {
        retryKnowledgeMap(keepingShownMap: false)
    }

    /// The chapters whose end has offered questions since the book opened.
    private var suggestedChecks: Set<String> = []

    /// At the end of a chapter, offers its questions once, in a message
    /// that goes away by itself. Nothing is sent until the reader asks.
    private func suggestUnderstandingCheck(at position: ReadingPosition) {
        guard UnderstandingCheckSuggestion.isEnabled, (position.fraction ?? 0) >= 0.97, canShowKnowledgeMap,
              !showsKnowledgeMap, bookmarkFeedback == nil, !bookmarkInProgress,
              !suggestedChecks.contains(position.chapter) else { return }
        let chapter = bookWiki.chapter(position.chapter)
        // Questions already answered need no reminder.
        if let chapter, bookQuiz.quiz(for: chapter)?.isFinished == true { return }
        if chapter.flatMap(bookQuiz.quiz(for:)) == nil {
            guard bookAssistant.bookToolConfiguration() != nil else { return }
        }
        suggestedChecks.insert(position.chapter)
        // The reader knows which chapter they are in; a title would only crowd out the button.
        showBookmarkFeedback(words("End of the chapter", "本章读完了"), action: (words("Check Your Understanding", "理解自检"), { [weak self] in
            self?.dismissBookmarkFeedback()
            self?.checkUnderstanding(of: position.chapter)
        }))
    }

    /// Opens the Graph on the questions that check the reader's understanding of a chapter.
    func checkUnderstanding(of chapter: String) {
        requestedKnowledgePage = .quiz(chapter)
        if !showsKnowledgeMap { showKnowledgeMap() }
    }

    private func retryKnowledgeMap(keepingShownMap: Bool) {
        if let folder {
            prepareProjectKnowledgeMap(folder, keepingShownMap: keepingShownMap)
        } else if let preview {
            prepareKnowledgeMap(in: preview, keepingShownMap: keepingShownMap)
        }
    }

    func openKnowledgeMapSource(_ source: BookKnowledgeMap.Source) {
        if let folder {
            guard let item = folder.snapshot?.item(at: source.chapter), folder.finishEditing() else { return }
            if showsFileDocument {
                guard folder.openFile(item, heading: source.anchor) else { return }
                showsKnowledgeMap = false
            } else {
                enterProjectFiles(folder, item: item, heading: source.anchor)
            }
            return
        }
        let position = ReadingPosition(chapter: source.chapter, anchor: source.anchor, offset: source.anchor == nil ? 0 : 1,
                                       chapterTitle: source.chapterTitle, sectionTitle: source.heading)
        let leavesGraph = showsKnowledgeMap && !showsFileDocument && preview != nil && !previewNeedsRefresh
        openIndexedChapter(position)
        if leavesGraph { offerReturnToGraph() }
    }

    /// Where the Graph's matrix reads the book's passages; a project has no single book to count in.
    var knowledgeMapPassageSource: (() async -> BookPassageIndex?)? {
        guard folder == nil else { return nil }
        return { [weak self] in await self?.knowledgeMapPassages() }
    }

    /// The book's passages, read ahead or now, for the Graph's matrix.
    func knowledgeMapPassages() async -> BookPassageIndex? {
        guard let directory = preview else { return nil }
        await bookAssistant.prepareIndex(for: directory)
        return bookAssistant.preparedIndex(for: directory)
    }

    /// Opens a passage the Graph's matrix lists, leaving the Graph for the reader.
    func openMatrixPassage(_ passage: BookPassageIndex.Passage) {
        guard let index = preview.flatMap(bookAssistant.preparedIndex(for:)) else { return }
        openGraphPassage(index.match(for: passage))
    }

    /// Opens a passage the Graph's matrix or a knowledge page points at, leaving the Graph for the reader.
    func openGraphPassage(_ match: BookPassageIndex.Match) {
        openFromGraph(at: passagePosition(match.passage)) { openBookPassage(match) }
    }

    /// Opens a note from the Graph's notes map, leaving the Graph for the reader.
    func openGraphNote(_ note: ReaderNote) {
        openFromGraph(at: note.target.position) { openReaderNote(note) }
    }

    private func openFromGraph(at position: ReadingPosition, open: () -> Void) {
        // The reader sits behind the Graph; come back to it to open the sentence itself.
        let leavesGraph = showsKnowledgeMap && !showsFileDocument && preview != nil && !previewNeedsRefresh
        if leavesGraph { showsKnowledgeMap = false }
        guard canUseBookmarks, !previewNeedsRefresh else {
            // The reader isn't ready for a passage; open its section instead.
            openIndexedChapter(position)
            return
        }
        open()
        if leavesGraph { offerReturnToGraph() }
    }

    /// Whether Back returns to the Graph, as after reading a passage a
    /// knowledge page or a question opened.
    private var returnsToGraph = false

    /// Lets the reader go back to the Graph they read a passage from, with
    /// Back or the button in the message, where they left it.
    private func offerReturnToGraph() {
        returnsToGraph = true
        showBookmarkFeedback(words("Opened from the Graph", "从图谱打开"), action: (words("Back to Graph", "返回图谱"), { [weak self] in
            self?.returnToGraph()
        }))
    }

    private func returnToGraph() {
        returnsToGraph = false
        dismissBookmarkFeedback()
        if !showsKnowledgeMap { showKnowledgeMap() }
    }

    /// The reading notes as a mind map, chapters in the book's order.
    var readerNotesMap: ReaderNotesMap? {
        guard !readerNotes.isEmpty else { return nil }
        var order: [String] = []
        func walk(_ chapters: [SidebarChapter]) {
            for chapter in chapters {
                if let position = chapter.position { order.append(position.chapter) }
                walk(chapter.children)
            }
        }
        walk(bookContents?.chapters ?? [])
        // The book's own title, as its home page shows it, rather than the folder's name.
        let title = bookContents?.title.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return ReaderNotesMap(title: title.isEmpty ? manuscriptName : title, notes: readerNotes, chapterOrder: order)
    }

    func returnToPreviousReadingPosition() {
        guard let previousReadingPosition else { return }
        jump(to: previousReadingPosition, returning: true,
             failure: words("Couldn’t return to the previous chapter.", "找不到刚才阅读的章节。"))
    }

    private func jump(to position: ReadingPosition, returning: Bool = false, recordingReturnPoint: Bool = true,
                      failure: String) {
        returnsToGraph = false
        guard canUseBookmarks, let directory = preview else { return }
        dismissBookmarkFeedback()
        bookmarkInProgress = true
        Task { [self] in
            guard await readerActions.finishInlineEditing() else {
                bookmarkInProgress = false
                return
            }
            let origin = returning || !recordingReturnPoint ? nil : await readerActions.captureBookmarkPosition()
            guard preview == directory else {
                bookmarkInProgress = false
                return
            }
            readerActions.navigate(to: position) { [weak self] opened in
                guard let self else { return }
                bookmarkInProgress = false
                guard preview == directory else { return }
                if opened {
                    if returning {
                        previousReadingPosition = nil
                    } else if let origin, !origin.isSameLocation(as: position) {
                        previousReadingPosition = origin
                    }
                } else {
                    showBookmarkFeedback(failure, isError: true)
                }
            }
        }
    }

    func removeBookmark(_ bookmark: ReaderBookmark) {
        guard canUseBookmarks, let manuscript, let store = openBookBookmarkStore else { return }
        do {
            bookmarks = try store.remove(bookmark.id, from: manuscript)
            showBookmarkFeedback(words("Bookmark removed", "已移除书签"))
        } catch {
            showBookmarkFeedback(words("Couldn’t remove this bookmark. Please try again.", "无法移除书签，请重试。"), isError: true)
        }
    }

    func dismissBookmarkFeedback() {
        bookmarkFeedbackTimer?.cancel()
        bookmarkFeedbackTimer = nil
        bookmarkFeedback = nil
    }

    private func showFirstAutosaveFeedback() {
        let preference = "hasShownFirstMarkdownAutosave"
        let defaults = UserDefaults.standard
        guard !defaults.bool(forKey: preference), bookmarkFeedback?.isError != true else { return }
        defaults.set(true, forKey: preference)
        showBookmarkFeedback(words("Saved automatically", "已自动保存"))
    }

    /// Says work is under way if it takes long enough to notice, and stays
    /// until `endWorking` takes it down.
    private func showWorking(_ message: String) -> Task<Void, Never> {
        Task { [weak self] in
            try? await Task.sleep(nanoseconds: 400_000_000)
            // A message with something to do, such as Undo, or an error isn't covered.
            guard !Task.isCancelled, let self, self.bookmarkFeedback?.action == nil,
                  self.bookmarkFeedback?.isError != true else { return }
            self.showBookmarkFeedback(message, stays: true)
        }
    }

    private func endWorking(_ working: Task<Void, Never>) {
        working.cancel()
        if bookmarkFeedback?.stays == true { dismissBookmarkFeedback() }
    }

    private func showBookmarkFeedback(_ message: String, isError: Bool = false, stays: Bool = false, seconds: Double? = nil,
                                      action: (title: String, perform: () -> Void)? = nil) {
        dismissBookmarkFeedback()
        bookmarkFeedback = BookmarkFeedback(message: message, isError: isError, action: action, stays: stays)
        if let window = NSApp.keyWindow {
            NSAccessibility.post(element: window, notification: .announcementRequested, userInfo: [
                .announcement: message, .priority: NSAccessibilityPriorityLevel.medium.rawValue,
            ])
        }
        guard !isError, !stays else { return }
        // A message with something to do stays long enough to do it.
        let seconds = seconds ?? (action == nil ? 2.5 : 8)
        bookmarkFeedbackTimer = Task { [weak self] in
            try? await Task.sleep(for: .seconds(seconds))
            guard !Task.isCancelled else { return }
            self?.bookmarkFeedback = nil
        }
    }

    private func chooseFolder(relocating book: RecentBook?) -> URL? {
        guard canChooseBook else { return nil }
        let panel = NSOpenPanel()
        panel.title = book == nil ? words("Open a File or Folder", "打开文件或文件夹") : words("Open a Folder", "打开文件夹")
        if let book {
            panel.message = words("Choose the new folder for “\(book.name)”.", "请选择《\(book.name)》的新位置。")
        }
        panel.prompt = words("Open", "打开")
        panel.canChooseFiles = book == nil
        if book == nil {
            panel.allowedContentTypes = ReaderSelection.contentTypes
        }
        panel.canChooseDirectories = true
        panel.allowsMultipleSelection = false
        if let url = standalone?.url ?? epub?.source ?? (isUsingSample ? nil : manuscript) {
            panel.directoryURL = url.deletingLastPathComponent()
        }
        return panel.runModal() == .OK ? panel.url : nil
    }

    func useSample() {
        if !isEmpty, let openSampleInTab { openSampleInTab(); return }
        openSampleHere()
    }

    func openSampleHere() {
        openSampleHere(sample, position: nil)
    }

    private func openSampleHere(_ existing: ReaderSample?, position: ReadingPosition?) {
        didCheckLaunch = true
        guard canChooseBook, confirmLeavingEditor() else { return }
        if let existing {
            perform(words("Opening the sample book…", "正在打开示例书…"), reading: true) {
                try await self.loadSample(existing.source, position: position)
                self.sample = existing
            }
            return
        }
        perform(words("Preparing the sample book…", "正在准备示例书…"), reading: true) {
            let folder = try DesktopExport.scratchFolder()
            do {
                let source = try await self.engine.makeSample(in: folder)
                try await self.loadSample(source, position: position)
                self.sample = ReaderSample(directory: folder, source: source)
            } catch {
                try? FileManager.default.removeItem(at: folder)
                throw error
            }
        }
    }

    func createManuscript() {
        createManuscript(fromSample: false)
    }

    func createManuscriptFromSample() {
        createManuscript(fromSample: true)
    }

    func copySampleChapter(_ target: ReaderEditTarget) {
        guard isUsingSample else { return }
        createManuscript(fromSample: true, chapter: target.source)
    }

    private func createManuscript(fromSample: Bool, chapter: String? = nil) {
        guard canChooseBook else { return }
        let panel = NSSavePanel()
        panel.title = fromSample ? words("Create a Manuscript from the Sample", "从示例创建书稿")
            : words("Create a Blank Manuscript", "新建空白书稿")
        panel.message = chapter == nil
            ? words("Name a new folder. mdPress will open the first chapter for editing.",
                    "为新文件夹命名。mdPress 会打开第一章供你编辑。")
            : words("Name a new folder. You’ll be able to edit the chapter you’re reading.",
                    "为新文件夹命名。创建后即可编辑当前章节。")
        panel.nameFieldStringValue = words("My Book", "我的书稿")
        if folder?.snapshot?.files.isEmpty == true { panel.directoryURL = manuscript }
        panel.prompt = words("Create", "创建")
        panel.canCreateDirectories = true
        guard panel.runModal() == .OK, let destination = panel.url else { return }
        let openCreatedBook = isEmpty ? nil : openInTab
        if openCreatedBook == nil, !confirmLeavingEditor() { return }
        perform(words("Creating your manuscript…", "正在创建书稿…")) {
            if openCreatedBook == nil, !(await self.readerActions.finishInlineEditing()) { return }
            let firstChapter = try await self.engine.createManuscript(at: destination, fromSample: fromSample)
            let selectedChapter = chapter.flatMap { source in
                (try? FolderProjectSnapshot.scan(in: destination)).flatMap { ManuscriptSelection(project: $0, chapter: source) }
            }
            if let openCreatedBook, let selection = selectedChapter ?? ManuscriptSelection(firstChapter) {
                openCreatedBook(.project(selection), true, false)
            } else {
                try await self.loadManuscript(destination, selecting: selectedChapter?.file ?? firstChapter.lastPathComponent, editing: true)
            }
        }
    }

    func chooseExportFormat(_ format: BookFormat, wholeSample: Bool = false) {
        guard canExport, let manuscript else { return }
        let recipe = DesktopExportRecipe.load(for: manuscript)
        let savedFormats = recipe?.formats.compactMap(BookFormat.init(rawValue:)) ?? []
        exportOptions = ExportOptions(formats: wholeSample || savedFormats.isEmpty ? [format] : Set(savedFormats))
        exportManuscript = selectedMarkdownFile
        let initialFile = exportManuscript
        exportPlan = nil
        exportCandidates = []
        exportChanges = nil
        rememberExportByline = recipe?.byline != nil
        if let byline = recipe?.byline {
            exportOptions.choices.byline = byline.isEmpty ? .anonymous : .custom
            exportOptions.choices.name = byline
        }
        // A file chosen in a multilingual project may be part of another edition.
        let resumeBook = hasBookView && (recipe?.scope == .book || (recipe == nil && isSampleBook))
        if exportBookTitle != nil, wholeSample || initialFile == nil || resumeBook {
            exportOptions.scope = .book
        } else if canSelectChapters, initialFile == nil || recipe?.scope == .selection {
            exportOptions.scope = .selection
            exportOptions.choices.chapters = recipe?.chapters ?? []
        } else {
            exportOptions.scope = .manuscript
        }
        batchParent = recipe?.directory ?? FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask).first
        pendingCollection = nil
        canReturnToExportOptions = false
        recheckExport()
        choosingFormat = true
        if projectView == .reading || projectView == .graph {
            Task {
                let path = self.projectView == .graph ? self.readingSource : await self.readerActions.captureMarkdownSource()
                guard self.choosingFormat, self.manuscript == manuscript else { return }
                if let path, self.folder?.snapshot?.item(at: path)?.kind == .markdown {
                    self.exportManuscript = path
                    if !wholeSample, recipe?.scope == .manuscript { self.exportOptions.scope = .manuscript }
                }
            }
        }
    }

    func checkExport(_ selection: ExportCheckSelection?) async {
        guard choosingFormat else { return }
        checkedExport = nil
        exportCheckError = nil
        guard let selection else {
            exportPlan = nil
            return
        }
        let checker = DesktopExport(executable: Self.engineURL)
        do {
            if selection.choices.byline == .custom {
                try await Task.sleep(nanoseconds: 250_000_000)
            }
            let report = try await checker.plan(book: selection.project, file: selection.file,
                                                formats: selection.formats, choices: selection.choices)
            guard !Task.isCancelled, choosingFormat, exportCheckSelection == selection else { return }
            if selection.scope == .selection {
                exportCandidates = report.chapters.map(\.file) + report.unlisted
            }
            exportPlan = report
            exportChanges = nil
            if let recipe = DesktopExportRecipe.load(for: selection.project), recipe.scope == selection.scope,
               recipe.file == selection.file, let previous = recipe.lastExport {
                exportChanges = ExportPlan.Record(report).changes(since: previous)
            }
        } catch {
            guard !Task.isCancelled, choosingFormat, exportCheckSelection == selection else { return }
            if case DesktopError.commandFailed(let details) = error { exportCheckError = details }
            else { exportCheckError = error.localizedDescription }
        }
        checkedExport = selection
    }

    func recheckExport() {
        checkedExport = nil
        exportCheckError = nil
        exportCheckRevision += 1
    }

    func organizeExportChapters() {
        canReturnToExportOptions = true
        organizeAfterExport = true
        choosingFormat = false
    }

    func chooseExportIssue(_ location: PublishIssueLocation) {
        exportIssueToOpen = location
        canReturnToExportOptions = true
        choosingFormat = false
    }

    func resumeExportOptions() {
        guard canExport else { return }
        canReturnToExportOptions = false
        choosingFormat = true
        recheckExport()
    }

    var collection: ExportCollection? {
        guard exportOptions.formats.count > 1, let batchParent else { return nil }
        return ExportCollection(parent: batchParent, name: exportName, formats: exportOptions.formats)
    }

    func changeCollectionLocation() {
        let panel = NSOpenPanel()
        panel.title = words("Choose an Export Location", "选择成品保存位置")
        panel.canChooseFiles = false
        panel.canChooseDirectories = true
        panel.canCreateDirectories = true
        panel.directoryURL = batchParent
        if panel.runModal() == .OK, let parent = panel.url { batchParent = parent }
    }

    func chooseSaveLocation(collection: ExportCollection?) {
        guard mayContinueExport else { return }
        pendingCollection = collection
        choosingDestination = true
        choosingFormat = false
    }

    func exportOptionsClosed() {
        if organizeAfterExport {
            organizeAfterExport = false
            showPublishTool(.organize)
            return
        }
        if let issue = exportIssueToOpen {
            exportIssueToOpen = nil
            if let folder, let item = folder.snapshot?.item(at: issue.file) {
                let hit = issue.line.flatMap { folder.index?.hit(at: $0, in: issue.file) }
                openWorkspaceFile(item, hit: hit, editing: item.kind == .markdown && hit != nil)
            }
        }
        guard choosingDestination else { return }
        choosingDestination = false
        export()
        openPendingProjectFile()
    }

    private func export() {
        guard let manuscript, canExport, mayContinueExport, let selection = checkedExport, let exportPlan else { return }
        let file = selectedExportFile
        let isDraft = exportRequiresReview
        let approval = DesktopExport.Approval(choices: selection.choices, digest: exportPlan.digest, strict: !isDraft)
        if let collection = pendingCollection {
            pendingCollection = nil
            let directory = collection.directory.deletingLastPathComponent()
            batchParent = directory
            let recipe = exportRecipe(directory: directory)
            perform(words("Exporting your book…", "正在导出…")) {
                do { try await self.engine.export(book: manuscript, file: file, collection: collection, approval: approval) }
                catch { self.canReturnToExportOptions = true; throw error }
                if !isDraft, !self.isUsingSample { recipe.save(for: manuscript) }
                self.exportedCollection = true
                self.exportedDraft = isDraft
                self.output = collection.directory
            }
            return
        }
        guard exportOptions.formats.count == 1, let selectedFormat = exportOptions.formats.first else { return }
        let destination = selectedFormat == .site ? chooseWebsiteDestination() : chooseFileDestination(for: selectedFormat)
        guard let destination else { resumeExportOptions(); return }
        let previous = selectedFormat == .site ? nil : ReaderSourceMonitor.Revision.read(at: destination)
        let directory = destination.deletingLastPathComponent()
        batchParent = directory
        let recipe = exportRecipe(directory: directory)

        perform(words("Exporting your book…", "正在导出…")) {
            do {
                try await self.engine.export(book: manuscript, file: file, format: selectedFormat,
                                             to: destination, approval: approval, replacing: previous)
            }
            catch { self.canReturnToExportOptions = true; throw error }
            if !isDraft, !self.isUsingSample { recipe.save(for: manuscript) }
            self.exportedCollection = false
            self.exportedDraft = isDraft
            self.output = destination
        }
    }

    private func exportRecipe(directory: URL) -> DesktopExportRecipe {
        DesktopExportRecipe(scope: exportOptions.scope, formats: BookFormat.allCases.filter(exportOptions.formats.contains).map(\.rawValue),
                            directory: directory, byline: rememberExportByline ? exportOptions.choices.author : nil,
                            chapters: exportOptions.scope == .selection ? exportOptions.choices.chapters : nil,
                            lastExport: exportPlan.map(ExportPlan.Record.init), file: selectedExportFile)
    }

    private func chooseFileDestination(for format: BookFormat) -> URL? {
        let panel = NSSavePanel()
        panel.title = words("Save your book", "保存成品")
        panel.prompt = words("Save", "保存")
        panel.canCreateDirectories = true
        panel.directoryURL = batchParent
        panel.allowedContentTypes = [format.contentType]
        panel.nameFieldStringValue = "\(exportName).\(format.rawValue)"
        return panel.runModal() == .OK ? panel.url : nil
    }

    private func chooseWebsiteDestination() -> URL? {
        let baseName = words("\(exportName) Website", "\(exportName) 网站")
        let panel = NSOpenPanel()
        panel.title = words("Choose where to save the website", "选择网站保存位置")
        panel.message = words("mdPress will create a new folder for the website in this location.",
                              "mdPress 会在所选位置为网站新建一个文件夹。")
        panel.prompt = words("Save Here", "保存到这里")
        panel.canChooseFiles = false
        panel.canChooseDirectories = true
        panel.allowsMultipleSelection = false
        panel.canCreateDirectories = true
        panel.directoryURL = batchParent
        guard panel.runModal() == .OK, let parent = panel.url else { return nil }

        var destination = parent.appendingPathComponent(baseName, isDirectory: true)
        var suffix = 2
        while FileManager.default.fileExists(atPath: destination.path) {
            destination = parent.appendingPathComponent("\(baseName) \(suffix)", isDirectory: true)
            suffix += 1
        }
        return destination
    }

    func dismissNotice() {
        problem = nil
        output = nil
        missingBook = nil
    }

    var canCancel: Bool { operationTask?.isCancelled == false }

    func cancel() {
        guard let operationTask, !operationTask.isCancelled else { return }
        operationTask.cancel()
        activity = words("Stopping…", "正在停止…")
        engine.cancel()
    }

    func finishBeforeQuitting(_ action: @escaping () -> Void) {
        let finish: () -> Void = {
            if self.showsFileDocument, let folder = self.folder {
                folder.finishReading(action)
                return
            }
            guard let directory = self.preview, self.activeBookID != nil else {
                action()
                return
            }
            self.readerActions.capturePosition { position in
                if let position { self.rememberPosition(position, in: directory) }
                action()
            }
        }
        if activity == nil {
            finish()
        } else {
            whenFinished = finish
            cancel()
        }
    }

    func removeTemporaryBooks() {
        operationTask?.cancel()
        engine.cancel()
        whenFinished = nil
        clearWorkspace()
        sample = nil
    }

    func confirmLeavingEditor() -> Bool { !isApplyingProjectChanges && folder?.finishEditing() != false }

    func confirmWindowClose() async -> Bool {
        guard !isApplyingProjectChanges else { return false }
        if let draft = untitledMarkdown {
            guard !isSavingUntitledMarkdown, !draft.isComposing else { return false }
            if let window, !(await synchronizeUntitledMarkdown(draft, in: window)) { return false }
            if !draft.contents.isDirty { return true }
            guard let window, window.attachedSheet == nil else { return false }
            window.tabGroup?.selectedWindow = window
            window.makeKeyAndOrderFront(nil)
            let alert = NSAlert()
            alert.messageText = words("Save the untitled Markdown draft?", "要保存无标题 Markdown 草稿吗？")
            alert.informativeText = words("Discarding will lose the text in this draft.", "放弃后将丢失草稿中的内容。")
            alert.addButton(withTitle: words("Save…", "保存…"))
            alert.addButton(withTitle: words("Cancel", "取消")).keyEquivalent = "\u{1b}"
            alert.addButton(withTitle: words("Discard", "放弃"))
            switch await alert.beginSheetModal(for: window) {
            case .alertFirstButtonReturn: return await saveUntitledMarkdown(closing: true)
            case .alertThirdButtonReturn: return true
            default: return false
            }
        }
        guard await readerActions.finishInlineEditing() else { return false }
        if showsFileDocument, let folder, folder.markdownDraft != nil {
            guard await folder.synchronizeActiveEditor(), self.folder === folder else {
                if self.folder === folder, !folder.isComposingMarkdown {
                    folder.issue = words("The editor couldn’t finish syncing. Try closing again.",
                                         "编辑器未能完成同步，请重试关闭。")
                }
                return false
            }
        }
        return confirmLeavingEditor()
    }

    func prepareWindowClose() async -> Bool {
        guard await confirmWindowClose() else { return false }
        return await saveCurrentPosition()
    }

    private func openManuscript(_ url: URL, replacing bookID: UUID? = nil, relinking recent: RecentBook? = nil,
                                selecting file: String? = nil, editing: Bool = false, sourceMode: Bool? = nil,
                                restoring tab: ProjectTab? = nil, asDuplicate: Bool = false) {
        guard canChooseBook, confirmLeavingEditor() else { return }
        // The pages of last time are fetched while the book before is put away.
        let saved = file == nil ? OpeningPages(url.standardizedFileURL.resolvingSymlinksInPath()) : nil
        perform(words("Opening the folder…", "正在打开文件夹…"), reading: true) {
            defer { saved?.discard() }
            try await self.loadManuscript(url, replacing: bookID, relinking: recent, selecting: file, editing: editing,
                                          sourceMode: sourceMode, restoring: tab, asDuplicate: asDuplicate, saved: saved)
        }
    }

    private func loadManuscript(_ url: URL, replacing bookID: UUID? = nil, relinking recent: RecentBook? = nil,
                                selecting file: String? = nil, editing: Bool = false, sourceMode: Bool? = nil,
                                restoring tab: ProjectTab? = nil, asDuplicate: Bool = false,
                                saved: OpeningPages? = nil) async throws {
        let root = url.standardizedFileURL.resolvingSymlinksInPath()
        guard let folderIdentity = FolderIdentity(root) else { throw DesktopError.unreadableManuscript }
        // A reload, a file and a tab brought back stay what they are.
        let mayBeShelf = file == nil && tab == nil && !asDuplicate && manuscript != root
        async let found = mayBeShelf ? findShelf(in: root, folderIdentity) : (.folder, [])
        await saved?.arrive()
        let (way, books) = await found
        guard await self.saveCurrentPosition() else { return }
        try Task.checkCancellation()
        // A first save can yield to the editor before the folder opens.
        if let draft = untitledMarkdown {
            guard let window, await synchronizeUntitledMarkdown(draft, in: window),
                  !draft.isComposing, !draft.contents.isDirty else { return }
            try Task.checkCancellation()
        }
        if way == .shelf {
            let isSame = shelf?.root == root
            present(isSame ? shelf! : BookShelf(root: root, engine: Self.engineURL, books: books), replacing: bookID)
            return
        }
        // An open draft may still be typed in, so nothing waits after its check.
        if let site = saved?.site, untitledMarkdown == nil {
            let before = preview
            await readerActions.openAhead(site, at: tab?.position ?? history.position(in: root, of: bookID) ?? recent?.position,
                                          in: window)
            guard preview == before else { throw CancellationError() }
        }
        // Reloading the same project keeps its own drafts, even in a duplicate tab.
        // Changing books must release the old book's drafts for other windows.
        let owner = manuscript == root && isDuplicatedProject == asDuplicate ? recoveryOwner : nil
        if manuscript != root { resetPublicationRoutes() }
        clearWorkspace(keepLocalShare: manuscript == root)
        recoveryOwner = owner ?? MarkdownDraftRecovery.Owner(allowsAutomaticRecovery: !asDuplicate)
        isDuplicatedProject = asDuplicate

        let bookmarksRelinked = self.loadBookmarks(for: root, remember: true, relinking: recent)
        let notesRelinked = self.loadReaderNotes(for: root, remember: true, relinking: recent)
        let book = !asDuplicate
            ? history.recordOpening(root, replacing: bookmarksRelinked && notesRelinked ? bookID : nil) : nil
        self.activeBookID = book?.id
        self.readingPosition = tab?.position ?? book?.position ?? recent?.position
        self.recentBooks = self.history.recent
        self.manuscript = root
        // A book of a shelf leads back to it, however it was opened.
        if let shelf, shelf.root == root || shelf.book(at: root) != nil {
            // It was taken from this shelf, or this is its folder.
        } else {
            shelf = history.shelf(above: root).map { BookShelf(root: $0, engine: Self.engineURL) }
        }
        shelfOffer = books.count > 1 ? books.count : nil
        isSampleBook = DesktopExport.isSampleBook(root)
        self.manuscriptIdentity = folderIdentity
        bookAssistant.keepConversations(for: root)
        self.showsFileDocument = true
        let autosave = UserDefaults.standard.object(forKey: MarkdownDraft.autosavePreference) as? Bool ?? true
        let folder = FolderSession(root: root, state: tab?.state ?? book?.folder ?? recent?.folder,
                                   executable: Self.engineURL, recoveryOwner: recoveryOwner, autosaveEnabled: autosave) { [weak self] state in
            guard let self, let bookID = book?.id, activeBookID == bookID else { return }
            history.saveFolder(state, for: bookID)
        }
        self.folder = folder
        folder.onMarkdownSaved = { [weak self, weak folder] source, revision in
            guard let self, let folder, self.folder === folder else { return }
            acknowledgeSourceSave(source, revision: revision)
            if let relative = folder.snapshot?.relativePath(of: source) {
                knowledgeBase.applyChanges(ProjectTreeMonitor.Change(paths: [relative], structural: false))
            }
            invalidateProjectBook()
            onSourceSaved?(source, revision)
        }
        folder.onAutomaticSave = { [weak self] in self?.showFirstAutosaveFeedback() }
        knowledgeBaseChanges = knowledgeBase.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
        knowledgeBase.onStateChanged = { [weak self, weak folder] in
            guard let self, let folder, self.folder === folder else { return }
            self.syncKnowledgeBaseBindings(for: folder)
        }
        knowledgeBase.attach(folder: folder.root, executable: Self.engineURL)
        syncKnowledgeBaseBindings(for: folder)
        folderChanges = folder.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
        folderReaderChanges = folder.reader.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
        let opening = file == nil ? showSavedPreview(folder, from: saved ?? OpeningPages(folder.root)) : nil
        folder.start { [weak self, weak folder] snapshot in
            guard let self, let folder, self.folder === folder else { return }
            if snapshot.bookCandidate != .book {
                opening?.cancel()
                if preview != nil { closePreview() }
            }
            if let file {
                self.projectSidebarMode = .files
                self.showSidebarOfOpenedBook()
                if let item = snapshot.item(at: file) {
                    folder.openFile(item, editing: editing, rendered: tab?.rendered == true,
                                    sourceMode: sourceMode ?? tab?.sourceMode)
                } else {
                    folder.issue = words("The selected file is unavailable.", "所选文件已不可用。")
                }
            } else if snapshot.bookCandidate == .book {
                guard preview == nil else { return }
                self.showSidebarOfOpenedBook()
                folder.isOpeningBook = true
                Task { [weak self, weak folder] in
                    if await opening?.value == true { return }
                    guard let self, let folder, self.folder === folder, self.preview == nil, folder.isOpeningBook else { return }
                    self.prepareProjectBook(folder)
                }
            } else {
                self.revealProjectSidebar()
                if let language = folder.rootExportLanguage {
                    folder.issue = words("Whole Book exports \(language). Open a language folder for other editions.",
                                         "整本书导出「\(language)」版。其他语言请打开对应文件夹。")
                } else if snapshot.bookCandidate == .multilingual {
                    folder.issue = words("Choose the folder for the language you want to read.",
                                         "这是多语言书稿。请打开要阅读的语言文件夹。")
                }
                if snapshot.bookCandidate == .none, book?.folder == nil, let position = book?.position {
                    folder.adaptLegacyPosition(position)
                }
                self.restoreProjectFile(folder)
            }
        }
    }

    /// The pages a book had last time, fetched before its folder is read.
    @MainActor
    private final class OpeningPages {
        private var loading: Task<(SavedPreview, BuiltPreview)?, Never>?
        private var hasArrived = false
        private var pages: (saved: SavedPreview, built: BuiltPreview)?
        var site: URL? { pages?.saved.site }

        init(_ root: URL) {
            let loading = Task.detached(priority: .userInitiated) { () -> (SavedPreview, BuiltPreview)? in
                guard let saved = SavedPreview.open(root, engine: Workspace.engineURL, language: DesktopExport.readerLanguage)
                else { return nil }
                return (saved, BuiltPreview(saved.site))
            }
            self.loading = loading
            Task {
                let pages = await loading.value
                hasArrived = true
                if self.loading != nil { self.pages = pages }
            }
        }

        /// Waits a moment for the pages, which mostly take a few milliseconds.
        /// With them the window goes from one book to the next in one step,
        /// without being arranged for a book that has no pages yet.
        func arrive() async {
            for _ in 0..<50 where !hasArrived { try? await Task.sleep(for: .milliseconds(2)) }
        }

        /// The pages if they are there, which whoever takes them deletes.
        func takeReady() -> (saved: SavedPreview, built: BuiltPreview)? {
            guard let pages else { return nil }
            self.pages = nil
            loading = nil
            return pages
        }

        /// The pages, which whoever takes them deletes.
        func take() -> Task<(SavedPreview, BuiltPreview)?, Never> {
            defer { loading = nil }
            return loading ?? Task { nil }
        }

        /// Deletes the pages if the book did not open after all.
        func discard() {
            pages = nil
            guard let loading else { return }
            self.loading = nil
            Task.detached {
                guard let (saved, _) = await loading.value else { return }
                try? FileManager.default.removeItem(at: saved.site.deletingLastPathComponent())
            }
        }
    }

    /// Shows the pages the book had last time while its folder is still being
    /// read, then builds it again if a file changed since. Returns whether
    /// there were any to show.
    private func showSavedPreview(_ folder: FolderSession, from pages: OpeningPages) -> Task<Bool, Never> {
        if let (saved, built) = pages.takeReady() {
            show(saved, built, in: folder)
            return Task { true }
        }
        let revision = previewRevision
        let loading = pages.take()
        return Task { [weak self, weak folder] in
            guard let (saved, built) = await loading.value else { return false }
            guard let self, let folder, !Task.isCancelled, self.folder === folder, showsFileDocument, preview == nil,
                  folder.selected == nil, revision == previewRevision else {
                try? FileManager.default.removeItem(at: saved.site.deletingLastPathComponent())
                return false
            }
            show(saved, built, in: folder)
            return true
        }
    }

    private func show(_ saved: SavedPreview, _ built: BuiltPreview, in folder: FolderSession) {
        let revision = previewRevision
        let root = folder.root
        showSidebarOfOpenedBook()
        install(built, in: folder)
        uncheckedPreview = saved.site
        Task { [weak self, weak folder] in
            let isCurrent = await Task.detached(priority: .userInitiated) { saved.isCurrent(for: root) }.value
            guard let self, let folder, self.folder === folder, uncheckedPreview == saved.site else { return }
            if isCurrent, revision == previewRevision {
                uncheckedPreview = nil
            } else {
                previewNeedsRefresh = true
                refreshInlinePreview()
            }
        }
    }

    /// Goes back to the files of a folder whose book cannot be shown.
    private func closePreview() {
        if let preview { removePreview(preview) }
        preview = nil
        uncheckedPreview = nil
        inlineEdits = nil
        previewNeedsRefresh = false
        bookContents = nil
        readingChapter = nil
        readingSource = nil
        bookSources.removeAll()
        bookChapters.removeAll()
        showsFileDocument = true
    }

    private func restoreProjectFile(_ folder: FolderSession) {
        folder.restoreFile()
        guard folder.selected == nil, folder.state.file == nil, let files = folder.snapshot?.files else { return }
        let readme = files.first { $0.relativePath.lowercased() == "readme.md" }
        if let file = readme ?? files.first(where: { [.markdown, .pdf, .text, .table].contains($0.kind) }) {
            folder.openFile(file)
        }
    }

    func setFocusReading(_ state: ReaderFocusReading) {
        guard state != focusReading else { return }
        let wasOff = focusReading == .off
        focusReading = state
        if wasOff {
            sidebarReturns = projectSidebarVisible
            projectSidebarVisible = false
            putEPUBContentsAway()
        } else if state == .off {
            if sidebarReturns { projectSidebarVisible = true }
            if epubContentsReturn, epub != nil, !epubActions.contentsVisible { epubActions.toggleContents() }
            sidebarReturns = false
            epubContentsReturn = false
        }
    }

    /// A book opens with its sidebar, or has it after focus reading.
    private func showSidebarOfOpenedBook() {
        if focusReading == .off { projectSidebarVisible = true }
        else { sidebarReturns = true }
    }

    private func putEPUBContentsAway() {
        guard focusReading != .off, epub != nil, epubActions.contentsVisible else { return }
        epubContentsReturn = true
        epubActions.toggleContents()
    }

    /// Said once: how to reach the toolbar, and that two pages have room.
    func showFocusReadingHint() async {
        let defaults = UserDefaults.standard
        guard focusReading != .off, !defaults.bool(forKey: ReaderFocusReading.hintPreference) else { return }
        var action: (title: String, perform: () -> Void)?
        if canUseReader, !defaults.bool(forKey: ReaderPageLayout.twoPagesPreference), await readerActions.invitesTwoPages() {
            action = (words("Two Pages", "双页阅读"), { defaults.set(true, forKey: ReaderPageLayout.twoPagesPreference) })
        }
        guard focusReading != .off else { return }
        defaults.set(true, forKey: ReaderFocusReading.hintPreference)
        showBookmarkFeedback(words("Move the pointer to the top for the toolbar. Press Esc to leave.",
                                   "指针移到屏幕顶部可显示工具栏，按 Esc 退出"), seconds: 8, action: action)
    }

    func toggleProjectSidebar() {
        guard canToggleProjectSidebar else { return }
        if showsFileSidebar { projectSidebarVisible = false }
        else { revealProjectSidebar() }
    }

    func toggleSidebar() {
        if epub?.hasNavigableContents == true { epubActions.toggleContents() }
        else if canToggleSidebar { projectSidebarVisible.toggle() }
    }

    func revealProjectSidebar() {
        guard canToggleProjectSidebar else { return }
        selectProjectSidebar(.files)
    }

    func toggleBookContents() {
        if epub?.hasNavigableContents == true {
            epubActions.toggleContents()
        } else if hasBookView {
            if projectSidebarVisible && projectSidebarMode == .contents { projectSidebarVisible = false }
            else { selectProjectSidebar(.contents) }
        }
    }

    func selectProjectSidebar(_ mode: ProjectSidebarMode) {
        let canSelect = mode == .contents ? hasBookView : canToggleProjectSidebar
        guard canSelect else { return }
        projectSidebarMode = mode
        projectSidebarVisible = true
        if mode == .contents, bookContents == nil || bookContentsNeedsRefresh, showsFileDocument,
           let folder, !folder.isOpeningBook, !isLoadingBookContents {
            prepareProjectBook(folder, keepingFileOpen: true)
        }
    }

    func openSidebarChapter(_ position: ReadingPosition) {
        returnsToGraph = false
        guard canSwitchProjectViews else { return }
        leaveProjectHome()
        openIndexedChapter(position)
    }

    func toggleMarkdownMode() {
        if let untitledMarkdown {
            guard canToggleMarkdownMode, !untitledMarkdown.isComposing else { return }
            objectWillChange.send()
            untitledMarkdown.toggleSource()
            return
        }
        guard canToggleMarkdownMode, let folder else { return }
        if sourceReturnsToBook {
            showProjectBook()
        } else if showsMarkdownSource {
            folder.showMarkdownPreview()
        } else if showsFileDocument {
            folder.beginEditingMarkdown()
        } else {
            enterProjectFiles(folder, editing: true, sourceMode: true)
        }
    }

    /// The book's own page, shown once its last document tab is closed.
    @Published private(set) var showsProjectHome = false

    var canCloseLastPage: Bool { folder != nil && !isUsingSample && untitledMarkdown == nil }

    /// Closes the last document tab. The book stays open, with its home page
    /// in place of the document, rather than the window going away.
    func closeLastPage() {
        guard canCloseLastPage, canSwitchProjectViews else { return }
        Task { [weak self] in
            guard let self, await readerActions.finishInlineEditing(), await saveCurrentPosition(),
                  canCloseLastPage else { return }
            showsKnowledgeMap = false
            pageTabs.closeAll()
            showsProjectHome = true
        }
    }

    /// Closes the document tab on screen, as ⌘W closes a tab in an editor.
    /// Returns false when there is none, so the window closes instead.
    func closeActivePage() -> Bool {
        guard !showsProjectHome, !isUsingSample, untitledMarkdown == nil,
              let id = pageTabs.activeID, pageTabs.pages.contains(where: { $0.id == id }) else { return false }
        // A book still opening keeps its tab, and its window.
        guard canSwitchProjectViews else { return true }
        if pageTabs.pages.count > 1 {
            if let next = pageTabs.close(id) { openPage(next) }
        } else if canCloseLastPage {
            closeLastPage()
        } else {
            return false
        }
        return true
    }

    /// Anything that opens a document brings it back in place of the home page.
    private func leaveProjectHome() {
        if showsProjectHome { showsProjectHome = false }
        knowledgeBase.revealDocument()
    }

    /// Opens a document closed earlier, from the book's home page.
    func reopenPage(_ page: ReaderPage) {
        openPage(pageTabs.reopen(page))
    }

    /// The document this book shows, for its tab above the reader.
    var currentPage: ReaderPage? {
        guard !showsProjectHome, !showsKnowledgeMap, !isUsingSample, untitledMarkdown == nil else { return nil }
        if showsFileDocument {
            guard let folder, let item = folder.selected, item.kind != .folder else { return nil }
            let path = item.relativePath
            let position = bookChapters[path]
            let title = position.flatMap { bookContents?.title(ofChapter: $0.chapter) } ?? item.name
            let edited = folder.isChapterDirty(path) || folder.showsMarkdownSource
            return ReaderPage(id: path, title: title, source: path, position: position, keepsOpen: edited)
        }
        guard preview != nil, let chapter = readingChapter else { return nil }
        let source = readingSource ?? bookSources[chapter]
        let title = bookContents?.title(ofChapter: chapter)
            ?? source.map { ($0 as NSString).lastPathComponent } ?? chapter
        let position = bookChapters[source ?? ""] ?? ReadingPosition(chapter: chapter, chapterTitle: title)
        return ReaderPage(id: source ?? chapter, title: title, source: source, position: position,
                          keepsOpen: readerActions.inlineEditStatus.isActive)
    }

    /// Shows a document from its tab above the reader.
    func openPage(_ page: ReaderPage) {
        returnsToGraph = false
        guard canSwitchProjectViews else { return }
        if let source = page.source, let item = folder?.snapshot?.item(at: source) {
            openProjectFile(item)
        } else if let position = page.position {
            openSidebarChapter(position)
        }
    }

    /// Back returns from a jump inside the book first, such as a Section
    /// Relations link, then steps back through the pages opened before.
    func goBack() {
        if returnsToGraph, !showsKnowledgeMap, canShowKnowledgeMap {
            returnToGraph()
        } else if canUseBookmarks && previousReadingPosition != nil {
            returnToPreviousReadingPosition()
        } else {
            goBackInPages()
        }
    }

    func recordPageHistory(_ page: ReaderPage) {
        let position = latestReadingPosition
        pageHistory.record(page, in: manuscript,
                           renderedPosition: !showsFileDocument && position?.chapter == readingChapter ? position : nil)
    }

    func goBackInPages() {
        guard canSwitchProjectViews, !bookmarkInProgress, let entry = pageHistory.back() else { return }
        openHistoryEntry(entry)
    }

    func goForwardInPages() {
        guard canSwitchProjectViews, !bookmarkInProgress, let entry = pageHistory.forward() else { return }
        openHistoryEntry(entry)
    }

    private func openHistoryEntry(_ entry: ReaderPageHistory.Entry) {
        returnsToGraph = false
        if let position = entry.renderedPosition, hasBookView,
           folder?.isChapterDirty(entry.page.id) != true {
            openIndexedChapter(position, fromHistory: true)
        } else {
            openPage(entry.page)
        }
    }

    /// Where the document is, for the path above it: its folders in Project
    /// Files, or the chapters that hold it in the book's contents.
    func pagePath(for page: ReaderPage) -> [ReaderPathSegment] {
        ReaderPathSegment.trail(source: page.source, title: page.title, chapters: bookContents?.chapters ?? [],
                                chapter: page.position?.chapter ?? selectedBookChapter,
                                prefersFiles: showsFileDocument || projectSidebarMode == .files,
                                openChapter: { [weak self] in self?.openSidebarChapter($0) },
                                revealFolder: { [weak self] in self?.revealProjectFolder($0) })
    }

    func revealProjectFolder(_ path: String) {
        guard canToggleProjectSidebar else { return }
        selectProjectSidebar(.files)
        projectSidebarState.expand(folder: path)
    }

    /// Opens a project file by its path, as a backlink names it.
    func openProjectPath(_ path: String) {
        guard let item = folder?.snapshot?.item(at: path) else { return }
        openProjectFile(item)
    }

    func createProjectFolder() {
        guard canSwitchProjectViews, let folder else { return }
        folder.createFolder { [weak self] path in self?.revealProjectFolder(path) }
    }

    /// Follows the reader's own link to the chapter before or after this one,
    /// so an open inline edit is saved the way a click on that link saves it.
    func turnChapter(_ offset: Int) {
        readerActions.webView?.evaluateJavaScript(
            "document.querySelector('#main-content .page-nav a.\(offset < 0 ? "prev" : "next")')?.click()", completionHandler: nil)
    }

    func showAdjacentPage(_ offset: Int) {
        if let page = pageTabs.neighbor(of: pageTabs.activeID, offset: offset) { openPage(page) }
    }

    func reopenClosedPage() {
        if let page = pageTabs.reopenClosed() { openPage(page) }
    }

    func editReadingText(_ target: ReaderEditTarget) {
        guard canUseReader, canToggleMarkdownMode, !isUsingSample, let folder,
              let item = folder.snapshot?.item(at: target.source), item.kind == .markdown else { return }
        enterProjectFiles(folder, item: item, heading: target.heading, editing: true, sourceMode: false, editTarget: target)
    }

    func chapterForReadingLink(_ path: String, from source: String) -> String? {
        guard let item = folder?.snapshot?.resolveLink(path, from: source) else { return nil }
        return bookChapters[item.relativePath]?.chapter
    }

    private func enterProjectFiles(_ folder: FolderSession, item: FolderProjectItem? = nil,
                                   heading: String? = nil, hit: FolderSearchHit? = nil, editing: Bool = false,
                                   sourceMode: Bool? = nil, editTarget: ReaderEditTarget? = nil,
                                   refreshBookAfterOpen: Bool = false) {
        leaveProjectHome()
        isChangingProjectView = true
        Task {
            defer { isChangingProjectView = false }
            let source: FolderProjectItem?
            let followsReading = item == nil && (editing || (folder.selected == nil && folder.state.file == nil))
            if followsReading {
                let path = showsKnowledgeMap ? readingSource : await readerActions.captureMarkdownSource()
                source = path.flatMap { folder.snapshot?.item(at: $0) }
            } else {
                source = item
            }
            if !showsKnowledgeMap, !(await saveCurrentPosition()) { return }
            guard self.folder === folder else { return }
            if editing, source?.kind != .markdown {
                showsMissingMarkdownSource = true
                return
            }
            if let source {
                let destination = followsReading ? readingPosition?.anchor : heading
                var origin: BookSourcePosition?
                if followsReading, sourceMode == true, projectView == .reading,
                   let position = readingPosition.flatMap({ bookSources[$0.chapter] == source.id ? $0 : nil }) ?? bookChapters[source.id] {
                    origin = await BookSourcePosition.capture(position, source: source.id, in: readerActions)
                    guard self.folder === folder else { return }
                }
                guard folder.openFile(source, heading: destination, hit: hit, editing: editing, sourceMode: sourceMode,
                                      editTarget: editTarget, fromBook: origin) else { return }
            } else {
                folder.restoreFile()
            }
            showsFileDocument = true
            showsKnowledgeMap = false
            if refreshBookAfterOpen {
                invalidateProjectBook()
                folder.start { _ in }
            }
        }
    }

    private func openWorkspaceFile(_ item: FolderProjectItem, hit: FolderSearchHit? = nil, editing: Bool = false,
                                   sourceMode: Bool? = nil, refreshBookAfterOpen: Bool = false) {
        guard let folder else { return }
        leaveProjectHome()
        if showsFileDocument {
            guard folder.openFile(item, hit: hit, editing: editing, sourceMode: sourceMode) else { return }
            cancelBookPreparation()
            showsKnowledgeMap = false
            if refreshBookAfterOpen {
                invalidateProjectBook()
                folder.start { _ in }
            }
        } else {
            enterProjectFiles(folder, item: item, hit: hit, editing: editing,
                              sourceMode: sourceMode, refreshBookAfterOpen: refreshBookAfterOpen)
        }
    }

    func openProjectFile(_ item: FolderProjectItem, hit: FolderSearchHit? = nil) {
        guard canSwitchProjectViews else { return }
        leaveProjectHome()
        if hit == nil, folder?.isChapterDirty(item.id) != true, let position = bookChapters[item.relativePath] {
            if projectView == .files, folder?.selected?.id == item.id { return }
            if !canUseReader || readingSource != item.relativePath {
                openIndexedChapter(position)
            }
            return
        }
        openWorkspaceFile(item, hit: hit)
    }

    func createProjectMarkdown() {
        guard canSwitchProjectViews, let folder else { return }
        Task { [self] in
            guard await saveCurrentPosition(), self.folder === folder else { return }
            folder.createMarkdown { [weak self] item in self?.openWorkspaceFile(item, editing: true) }
        }
    }

    /// Opens a new untitled Markdown file in a tab beside the open one, as
    /// double-clicking an editor's tab bar does. Outside a project folder the
    /// draft opens in a window tab of its own, to be saved where you choose.
    func newDraftTab() {
        guard let folder, !isUsingSample else {
            openDraftInTab?()
            return
        }
        guard canSwitchProjectViews else { return }
        Task { [self] in
            guard await saveCurrentPosition(), self.folder === folder else { return }
            folder.createUntitledMarkdown { [weak self] item in
                // The empty match puts the caret in the new file.
                self?.openWorkspaceFile(item, hit: ReaderEditTarget.caret(at: 0), editing: true, sourceMode: false)
            }
        }
    }

    func showProjectBook() {
        guard canShowProjectBook else { return }
        leaveProjectHome()
        if !showsFileDocument {
            showsKnowledgeMap = false
            return
        }
        guard let folder, !folder.isComposingMarkdown else { return }
        let origin = sourceReturnsToBook ? folder.sourceBookPosition : nil
        isChangingProjectView = true
        Task {
            defer { isChangingProjectView = false }
            if !showsKnowledgeMap, !(await folder.flushAutosave()) { return }
            guard self.folder === folder, !folder.isComposingMarkdown else { return }
            checkWatchedSource()
            if let origin {
                // Books are rendered from disk. Never hide an unsaved draft
                // or a conflict behind the last saved text.
                guard !folder.hasDiskConflict else { return }
                guard !folder.hasActiveChanges else {
                    showBookmarkFeedback(words("Save your changes with ⌘S before returning to the book.",
                                               "按 ⌘S 保存修改后即可返回图书。"))
                    return
                }
                readingPosition = origin.reading
            }
            showsKnowledgeMap = false
            if preview == nil || previewNeedsRefresh {
                prepareProjectBook(folder)
            } else {
                await folder.checkpoint()
                guard self.folder === folder else { return }
                showsFileDocument = false
            }
        }
    }

    func sourceDidSave(_ source: URL, revision: ReaderSourceMonitor.Revision?) {
        guard let folder, let file = folder.snapshot?.relativePath(of: source) else { return }
        acknowledgeSourceSave(source, revision: revision)
        // An external writer can replace our saved revision before other tabs see it.
        guard let revision, ReaderSourceMonitor.Revision.read(at: source) == revision else {
            checkWatchedSource()
            return
        }
        folder.sourceDidSave(source, revision: revision)
        invalidateProjectBook()
        guard !showsFileDocument else { return }
        Task { [weak self, weak folder] in
            guard let self, let folder, self.folder === folder else { return }
            let deferRefresh = await readerActions.inlineSourceDidChange(file)
            guard !deferRefresh, self.folder === folder else { return }
            guard ReaderSourceMonitor.Revision.read(at: source) == revision else {
                checkWatchedSource()
                return
            }
            refreshInlinePreview()
        }
    }

    /// Builds the book again once the changes that belong together are in.
    func refreshInlinePreview(after pause: Duration = .milliseconds(180)) {
        guard previewNeedsRefresh, canUseReader, !isChangingProjectView, canRefreshSavedPreview,
              inlineEdits?.token == nil, let folder, !folder.isOpeningBook, let preview else { return }
        // A build of these very files is on its way already: let it finish.
        if let refreshUnderway, refreshUnderway == (preview, previewRevision) { return }
        prepareProjectBook(folder, refreshing: preview, after: pause)
    }

    private var canRefreshSavedPreview: Bool {
        guard let change = externalSourceChange else { return true }
        return requestedSourceReload?.source == change.source && requestedSourceReload?.revision == change.revision
    }

    private func prepareProjectBook(_ folder: FolderSession, refreshing stalePreview: URL? = nil, after pause: Duration = .zero,
                                    keepingFileOpen: Bool = false) {
        cancelBookPreparation()
        if keepingFileOpen {
            isLoadingBookContents = true
        } else if stalePreview == nil {
            folder.issue = nil
            folder.isOpeningBook = true
        }
        let renderer = DesktopExport(executable: Self.engineURL)
        bookEngine = renderer
        refreshUnderway = stalePreview.map { ($0, previewRevision) }
        bookTask = Task { [weak self, weak folder] in
            guard let self, let folder, !Task.isCancelled else { return }
            // Whoever cancels this build has cleared it, or set their own.
            defer { if !Task.isCancelled { refreshUnderway = nil } }
            do {
                if let stalePreview {
                    // Several files saved together need one build.
                    if stalePreview != uncheckedPreview { try await Task.sleep(for: pause) }
                    guard inlineEdits?.token == nil, canUseReader, canRefreshSavedPreview else { return }
                }
                let revision = previewRevision
                refreshUnderway?.revision = revision
                let root = folder.root
                let started = Date()
                let rendered = try await renderer.makePreview(book: root, previous: stalePreview)
                guard !Task.isCancelled, self.folder === folder else {
                    removePreview(rendered)
                    return
                }
                var installed = false
                if stalePreview == nil && !keepingFileOpen { await folder.checkpoint() }
                let unchecked = uncheckedPreview.flatMap { $0 == stalePreview ? $0 : nil }
                let (built, isSame, sharesFiles) = await Task.detached(priority: .userInitiated) {
                    (BuiltPreview(rendered), unchecked.map { SavedPreview.isSame($0, rendered) } ?? false,
                     stalePreview.map { ReaderPages.sharesFiles($0, rendered) } ?? false)
                }.value
                let saving = Task.detached(priority: .utility) {
                    SavedPreview.save(rendered, of: root, engine: Workspace.engineURL, language: DesktopExport.readerLanguage,
                                      started: started, provisional: built.contents?.isProvisional != false)
                }
                // Pages nobody is going to read are deleted once they are copied.
                defer { if !installed { Task { await saving.value; self.removePreview(rendered) } } }
                if isSame, !Task.isCancelled, self.folder === folder, preview == stalePreview, revision == previewRevision {
                    // The saved pages were right after all: leave the reader alone.
                    uncheckedPreview = nil
                    previewNeedsRefresh = false
                    return
                }
                var picture: NSImage?
                if let stalePreview {
                    if sharesFiles, !Task.isCancelled, self.folder === folder, preview == stalePreview, canUseReader,
                       canRefreshSavedPreview, inlineEdits?.token == nil, revision == previewRevision,
                       let position = await readerActions.showRebuilt(rendered) {
                        // The reader has the new pages now, whatever else was
                        // asked for in the meantime.
                        guard self.folder === folder, preview == stalePreview, !showsFileDocument else { return }
                        let isCurrent = !Task.isCancelled && revision == previewRevision
                        readingPosition = position
                        rebuiltInPlace = rendered
                        installed = install(built, in: folder)
                        if !isCurrent {
                            previewNeedsRefresh = true
                            refreshInlinePreview()
                        }
                        return
                    }
                    async let page = readerActions.pictureOfPage()
                    let position = await readerActions.captureBookmarkPosition()
                    picture = await page
                    guard preview == stalePreview, canUseReader, canRefreshSavedPreview, inlineEdits?.token == nil,
                          revision == previewRevision else { return }
                    readingPosition = position ?? latestReadingPosition ?? readingPosition
                }
                guard !Task.isCancelled, self.folder === folder else { return }
                if revision != previewRevision {
                    if keepingFileOpen {
                        isLoadingBookContents = false
                        if projectSidebarVisible, projectSidebarMode == .contents { selectProjectSidebar(.contents) }
                    } else if stalePreview == nil {
                        prepareProjectBook(folder)
                    }
                    return
                }
                // An author can resume typing while a large book is rebuilding.
                if !keepingFileOpen, stalePreview == nil, sourceReturnsToBook,
                   folder.hasActiveChanges || folder.isComposingMarkdown || folder.hasDiskConflict {
                    folder.isOpeningBook = false
                    return
                }
                installed = install(built, in: folder, keepingFileOpen: keepingFileOpen, over: picture)
            } catch {
                if stalePreview != nil, !Task.isCancelled { requestedSourceReload = nil }
                guard !Task.isCancelled, self.folder === folder else { return }
                if let stalePreview {
                    // Pages from an earlier day must not stand in for a book
                    // that no longer builds.
                    guard uncheckedPreview == stalePreview, preview == stalePreview else { return }
                    closePreview()
                }
                folder.isOpeningBook = false
                isLoadingBookContents = false
                if !keepingFileOpen {
                    revealProjectSidebar()
                    restoreProjectFile(folder)
                }
                folder.issue = missingChapterRecovery(error) ??
                    words("The book outline couldn’t be loaded. You can still open the original files.",
                          "无法加载图书目录。仍可打开原始文件。")
            }
        }
    }

    /// A preview's pages with the lists the sidebar and Quick Open need.
    private struct BuiltPreview: Sendable {
        let site: URL
        let index: [QuickOpenResult.BookEntry]
        let contents: BookContents?

        init(_ site: URL) {
            self.site = site
            index = QuickOpenResult.chapters(in: site)
            contents = BookContents.load(from: site)
        }
    }

    /// Makes a finished preview the book being read. Returns false when only
    /// its contents were wanted and the pages can go.
    @discardableResult
    private func install(_ built: BuiltPreview, in folder: FolderSession, keepingFileOpen: Bool = false,
                         over picture: NSImage? = nil) -> Bool {
        bookSources.removeAll()
        bookChapters.removeAll()
        for entry in built.index {
            guard let chapter = entry.f, let source = entry.s else { continue }
            bookSources[chapter] = source
            if bookChapters[source] == nil {
                bookChapters[source] = ReadingPosition(chapter: chapter, anchor: nil, offset: 0,
                                                       chapterTitle: entry.t, sectionTitle: nil)
            }
        }
        if let renamed = renamedChapter {
            renamedChapter = nil
            if readingPosition == nil || readingPosition?.chapter == renamed.chapter,
               let position = bookChapters[renamed.source] {
                readingPosition = position
            }
        }
        // The chapter being read was renamed or moved outside mdPress:
        // stay with it under its new name instead of the cover.
        if let position = readingPosition, position.chapter != "index.html", bookSources[position.chapter] == nil,
           let identity = readingSourceRevision,
           let moved = bookChapters.keys.first(where: { source in
               ReaderSourceMonitor.Revision.read(at: folder.root.appendingPathComponent(source))?
                   .isSameFile(as: identity) == true
           }), let target = bookChapters[moved] {
            readingPosition = ReadingPosition(chapter: target.chapter, anchor: position.anchor, offset: position.offset,
                                              fraction: position.fraction, chapterTitle: target.chapterTitle,
                                              sectionTitle: position.sectionTitle)
        }
        bookContents = built.contents
        bookContentsNeedsRefresh = false
        // Let saved pages appear before running the engine for a mere offer.
        refreshOutlineSync(after: folder.snapshot == nil ? .seconds(1) : .zero)
        if keepingFileOpen {
            isLoadingBookContents = false
            return false
        }
        readingChapter = readingPosition?.chapter
        readingSource = readingPosition.flatMap { self.bookSources[$0.chapter] }
        rememberReadingSourceFile()
        if let preview { removePreview(preview) }
        readerActions.holdPage(picture)
        inlineEdits = ReaderInlineEditSession(root: folder.root, snapshot: folder.snapshot,
                                              autosaveEnabled: folder.autosaveEnabled,
                                              recoveryOwner: recoveryOwner,
                                              didDetectDiskChange: { [weak self] _ in self?.invalidateProjectBook() },
                                              didRequestReload: { [weak self, weak folder] file in
                                                  guard let self, let folder, self.folder === folder else { return }
                                                  let source = folder.root.appendingPathComponent(file).standardizedFileURL
                                                  requestedSourceReload = externalChanges[source]
                                                  invalidateProjectBook()
                                              },
                                              didKeepDraft: { [weak folder] in folder?.keptInlineDraft($0) },
                                              // A click may open the next passage at once.
                                              didFinish: { [weak self] in self?.refreshInlinePreview(after: .milliseconds(40)) }) { [weak self, weak folder] file, revision in
            guard let self, let folder, self.folder === folder else { return }
            self.invalidateProjectBook()
            if let source = folder.snapshot?.fileURL(for: file) {
                self.acknowledgeSourceSave(source, revision: revision)
                folder.sourceDidSave(source, revision: revision)
                self.onSourceSaved?(source, revision)
            }
        }
        preview = built.site
        uncheckedPreview = nil
        if let change = requestedSourceReload {
            finishReloading(change)
            requestedSourceReload = nil
        }
        previewNeedsRefresh = false
        showsFileDocument = false
        folder.isOpeningBook = false
        return true
    }

    private func cancelBookPreparation() {
        bookTask?.cancel()
        bookEngine?.cancel()
        bookTask = nil
        bookEngine = nil
        refreshUnderway = nil
        isLoadingBookContents = false
        folder?.isOpeningBook = false
    }

    private func loadSample(_ manuscript: URL, position: ReadingPosition? = nil) async throws {
        let rendered = try await engine.makePreview(book: manuscript)
        var installed = false
        defer { if !installed { removePreview(rendered) } }
        let contents = await Task.detached(priority: .utility) { BookContents.load(from: rendered) }.value
        guard await saveCurrentPosition() else { return }
        try Task.checkCancellation()
        resetPublicationRoutes()
        clearWorkspace()
        _ = loadBookmarks(for: manuscript, remember: false, relinking: nil)
        _ = loadReaderNotes(for: manuscript, remember: false, relinking: nil)
        activeBookID = nil
        readingPosition = position
        self.manuscript = manuscript
        bookContents = contents
        preview = rendered
        showSidebarOfOpenedBook()
        prepareKnowledgeMap(in: rendered)
        installed = true
    }

    private func resetPublicationRoutes() {
        organizeAfterExport = false
        publishReturn = nil
        lastPublishIssue = nil
        lastFileMove = nil
        canReturnToExportOptions = false
    }

    private func clearWorkspace(keepLocalShare: Bool = false) {
        isSampleBook = false
        showsShelf = false
        shelfOffer = nil
        showsProjectHome = false
        if !keepLocalShare { localBookShare.clear() }
        untitledMarkdown = nil
        cancelBookPreparation()
        resetKnowledgeMap()
        folder?.close()
        projectMonitor.setRoot(nil)
        folderChanges = nil
        folderReaderChanges = nil
        folder = nil
        recoveryOwner = nil
        manuscriptIdentity = nil
        forgetsCurrentDocument = false
        projectSidebarState = FolderProjectView.SidebarState()
        hasOpenedKnowledgeMap = false
        showsKnowledgeMap = false
        hasGraphTab = false
        returnsToGraph = false
        suggestedChecks = []
        showsFileDocument = false
        projectSidebarVisible = false
        sidebarReturns = false
        epubContentsReturn = false
        projectSidebarMode = .contents
        bookContents = nil
        outlineSyncTask?.cancel()
        outlineSync = nil
        bookContentsNeedsRefresh = false
        standalone = nil
        activeHTMLSource = nil
        epub = nil
        inlineEdits = nil
        previewNeedsRefresh = false
        if let preview {
            // A book has hundreds of pages, and the next one is waiting.
            Task.detached { try? FileManager.default.removeItem(at: preview.deletingLastPathComponent()) }
        }
        preview = nil
        uncheckedPreview = nil
        readingChapter = nil
        readingSource = nil
        latestReadingPosition = nil
        externalChanges.removeAll()
        requestedSourceReload = nil
        watchSource()
        bookSources.removeAll()
        bookChapters.removeAll()
        previousReadingPosition = nil
        readerNotes = []
        readerNoteDraft = nil
        showsReaderNotes = false
        showsBookAssistant = false
        hideSectionRelations()
        sectionRelations.stop()
        bookWiki.reset()
        bookQuiz.reset()
        bookAssistant.reset()
        knowledgeBase.detach()
        knowledgeBaseChanges = nil
        noteSubscription = nil
        openReaderNoteStore = nil
    }

    private func syncKnowledgeBaseBindings(for folder: FolderSession) {
        let kbFilter = knowledgeBase.monitorFilter()
        let combinedFilter: ProjectTreeMonitor.PathFilter? = kbFilter.map { filter in
            { @Sendable relative, isDirectory in
                ProjectTreeMonitor.isWatched(relative, isDirectory: isDirectory) || filter(relative, isDirectory)
            }
        }
        projectMonitor.setRoot(folder.root,
                               filter: combinedFilter,
                               isKnown: { [weak folder] in folder?.snapshot?.item(at: $0) != nil }) { [weak self, weak folder] change in
            guard let self, let folder, self.folder === folder else { return }
            projectChangedExternally(folder, change)
        }
        if knowledgeBase.isEnabled, let index = knowledgeBase.index, let record = knowledgeBase.record {
            bookAssistant.attachKnowledgeBase(index: index, mode: record.mode, guide: knowledgeBase.cardGuide,
                                              vectors: knowledgeBase.vectorStore,
                                              providerOverride: record.providerOverride.flatMap(AIProvider.init(rawValue:)),
                                              modelOverride: record.modelOverride,
                                              title: folder.root.lastPathComponent, folder: folder.root)
        } else {
            bookAssistant.attachKnowledgeBase(index: nil, mode: nil, guide: nil, vectors: nil,
                                              providerOverride: nil, modelOverride: nil, title: "", folder: nil)
        }
    }

    /// The window-level panel is not routed through a particular document,
    /// the graph, or the reader's bookmarks and notes.
    var knowledgeSearchFolder: FolderSession? {
        guard knowledgeBase.isEnabled, knowledgeBase.showsAssistant else { return nil }
        return folder
    }

    /// A citation deliberately reveals the original document, unlike opening
    /// the search panel. Leave the graph tab and search state available.
    func openKnowledgePassage(_ match: BookPassageIndex.Match) {
        Task { await revealKnowledgePassage(match) }
    }

    @discardableResult
    private func revealKnowledgePassage(_ match: BookPassageIndex.Match) async -> Bool {
        guard canSwitchProjectViews, let folder,
              await saveCurrentPosition(), self.folder === folder,
              folder.openKnowledgeMatch(match) else { return false }
        leaveProjectHome()
        leaveKnowledgeMap()
        showsFileDocument = true
        return true
    }

    /// Only the same project's open manuscripts can receive a local source
    /// link. An unattached PDF always offers a plain, portable citation.
    var excerptInsertion: ExcerptInsertion? {
        guard let folder, !isUsingSample, canSwitchProjectViews else { return nil }
        return ExcerptInsertion(files: folder.openChapters.map(\.id)) { [weak self, weak folder] excerpt, translated, file in
            guard let self, let folder, self.folder === folder, canSwitchProjectViews,
                  let item = folder.openChapters.first(where: { $0.id == file }),
                  let markdown = excerpt.markdown(translated: translated, in: file) else { return }
            Task {
                guard await self.saveCurrentPosition(), self.folder === folder, self.canSwitchProjectViews,
                      folder.openFile(item, editing: true) else { return }
                self.leaveProjectHome()
                self.leaveKnowledgeMap()
                self.showsFileDocument = true
                self.knowledgeBase.revealDocument()
                let inserted = await folder.insertExcerpt(markdown, in: file) {
                    self.folder === folder && self.showsFileDocument && !self.showsKnowledgeMap
                }
                if !inserted, self.folder === folder {
                    self.showBookmarkFeedback(words("Couldn’t insert the quote. Check the draft and try again.",
                                                    "未能插入摘录，请检查文稿后重试。"), isError: true)
                }
            }
        }
    }

    /// Opens a persistent citation stored in a compiled source card or concept page.
    @discardableResult
    func revealKnowledgeCitation(_ citation: KnowledgeCitation) async -> Bool {
        let passage = BookPassageIndex.Passage(
            id: 0,
            chapter: citation.path,
            chapterTitle: (citation.path as NSString).lastPathComponent,
            anchor: citation.anchor,
            heading: nil,
            text: citation.opening,
            book: nil,
            page: citation.page,
            sourceID: citation.sourceID
        )
        return await revealKnowledgePassage(BookPassageIndex.Match(passage: passage, quote: citation.opening))
    }

    /// Brings the book up to date after its files changed outside mdPress:
    /// a chapter renamed in Finder, SUMMARY.md edited in another editor.
    /// The open file's own changes go through the Reload prompt instead.
    private func projectChangedExternally(_ folder: FolderSession, _ change: ProjectTreeMonitor.Change) {
        if showsNotesOrganizer {
            notesChangedProjectFiles = true
            return
        }
        guard !isApplyingProjectChanges else { return }
        knowledgeBase.applyChanges(change)
        var paths = change.paths
        if let watchedSource, let file = folder.snapshot?.relativePath(of: watchedSource) { paths.remove(file) }
        if change.structural || change.paths.contains("LANGS.md") { folder.rescan() }
        else if !change.paths.isEmpty { folder.refreshIndex() }
        guard change.structural || !paths.isEmpty else { return }
        let affectsBook = change.structural || paths.contains { ProjectTreeMonitor.isWatched($0, isDirectory: false) }
        if affectsBook {
            invalidateProjectBook()
            refreshInlinePreview()
        }
    }

    private func rememberReadingSourceFile() {
        readingSourceRevision = readingSource.flatMap { source in folder?.root.appendingPathComponent(source) }
            .flatMap(ReaderSourceMonitor.Revision.read(at:))
    }

    private func invalidateProjectBook() {
        previewRevision += 1
        bookContentsNeedsRefresh = true
        if !showsFileDocument {
            previewNeedsRefresh = true
        } else {
            if !isLoadingBookContents, folder?.isOpeningBook != true { cancelBookPreparation() }
            if let preview { removePreview(preview) }
            preview = nil
        }
        resetKnowledgeMap(keepingShownMap: true)
        if showsKnowledgeMap { retryKnowledgeMap(keepingShownMap: true) }
    }

    /// Forgets the Graph's map. After an edit, an open Graph keeps showing
    /// the last map until the new one is ready rather than going blank.
    private func resetKnowledgeMap(keepingShownMap: Bool = false) {
        graphSemanticAnalysis.reset()
        knowledgeMapTask?.cancel()
        knowledgeMapEngine?.cancel()
        knowledgeMapTask = nil
        knowledgeMapEngine = nil
        if keepingShownMap, showsKnowledgeMap, case .ready = knowledgeMapState { return }
        knowledgeMapState = .loading
    }

    private func prepareProjectKnowledgeMap(_ folder: FolderSession, keepingShownMap: Bool = false) {
        resetKnowledgeMap(keepingShownMap: keepingShownMap)
        let engine = DesktopExport(executable: Self.engineURL)
        knowledgeMapEngine = engine
        knowledgeMapTask = Task { [weak self, weak folder] in
            guard let folder else { return }
            let result: Result<BookKnowledgeMap, Error>
            do {
                result = .success(try await engine.makeProjectKnowledgeMap(project: folder.root))
            } catch {
                result = .failure(error)
            }
            guard let self, !Task.isCancelled, self.folder === folder else { return }
            knowledgeMapEngine = nil
            updateKnowledgeMap(with: result)
        }
    }

    private func prepareKnowledgeMap(in directory: URL, keepingShownMap: Bool = false) {
        resetKnowledgeMap(keepingShownMap: keepingShownMap)
        let worker = Task.detached(priority: .utility) { try BookKnowledgeMap.build(in: directory) }
        knowledgeMapTask = Task { [weak self] in
            let result = await withTaskCancellationHandler {
                await worker.result
            } onCancel: {
                worker.cancel()
            }
            guard let self, !Task.isCancelled, preview == directory else { return }
            updateKnowledgeMap(with: result)
        }
    }

    private func updateKnowledgeMap(with result: Result<BookKnowledgeMap, Error>) {
        switch result {
        case .success(let map):
            graphSemanticAnalysis.attach(map, project: folder?.root ?? manuscript)
            knowledgeMapState = .ready(map)
        case .failure(let error):
            knowledgeMapState = (error as? CocoaError)?.code == .fileReadTooLarge ? .oversized : .failed
        }
    }

    private func loadBookmarks(for manuscript: URL, remember: Bool, relinking recent: RecentBook?) -> Bool {
        dismissBookmarkFeedback()
        let store = remember ? bookmarkStore : ReaderBookmarks(
            file: manuscript.deletingLastPathComponent().appendingPathComponent("Bookmarks.json")
        )
        openBookBookmarkStore = store
        var relinked = true
        if let recent {
            do {
                try store.relink(recent, to: manuscript)
            } catch {
                relinked = false
                showBookmarkFeedback(words("Couldn’t move the bookmarks. Reopen the original entry in Open Recent to retry.",
                                           "无法迁移书签。可从「最近打开」重新定位原书稿记录后重试。"), isError: true)
            }
        }
        do {
            bookmarks = try store.bookmarks(for: manuscript)
        } catch {
            bookmarks = []
            if relinked {
                showBookmarkFeedback(words("Couldn’t load the saved bookmarks for this book.", "无法读取这本书的书签。"), isError: true)
            }
        }
        return relinked
    }

    @discardableResult
    func refreshReaderNotes() -> Bool {
        guard let manuscript, let store = openReaderNoteStore else { return false }
        do {
            let latest = try store.notes(for: manuscript)
            if latest != readerNotes { readerNotes = latest }
            return true
        } catch {
            showBookmarkFeedback(words("Couldn’t load this book’s reading notes.", "无法读取这本书的阅读笔记。"), isError: true)
            return false
        }
    }

    private func loadReaderNotes(for manuscript: URL, remember: Bool, relinking recent: RecentBook?) -> Bool {
        let store = remember ? readerNoteStore : ReaderNotes(
            file: manuscript.deletingLastPathComponent().appendingPathComponent("ReaderNotes.json")
        )
        openReaderNoteStore = store
        // Use the same identity as the notes file. Two paths can name one book.
        let book = try? readerFolderIdentity(manuscript)
        noteSubscription = Self.noteChanges.sink { [weak self] change in
            guard book?.matches(change.book) == true, self?.readerNotes != change.notes else { return }
            self?.readerNotes = change.notes
        }
        var relinked = true
        if let recent {
            do {
                try store.relink(recent, to: manuscript)
            } catch {
                relinked = false
                showBookmarkFeedback(words("Couldn’t move the saved notes. Reopen the original entry in Open Recent to retry.",
                                           "无法迁移阅读笔记。可从「最近打开」重新定位原书稿记录后重试。"), isError: true)
            }
        }
        do {
            readerNotes = try store.notes(for: manuscript)
        } catch {
            readerNotes = []
            if relinked {
                showBookmarkFeedback(words("Couldn’t load this book’s reading notes.", "无法读取这本书的阅读笔记。"), isError: true)
            }
        }
        return relinked
    }

    @discardableResult
    private func saveCurrentPosition() async -> Bool {
        guard await readerActions.finishInlineEditing() else { return false }
        if showsFileDocument, let folder {
            if !showsKnowledgeMap, !(await folder.flushAutosave()) { return false }
            await folder.checkpoint()
            return true
        }
        guard let directory = preview,
              let position = await readerActions.captureBookmarkPosition() else { return true }
        rememberPosition(position, in: directory)
        readingPosition = position
        return true
    }

    func prepareReaderTransfer() async -> Bool {
        if showsFileDocument, let folder {
            guard await folder.synchronizeActiveEditor(), self.folder === folder else { return false }
            await folder.checkpoint()
        } else if let directory = preview {
            guard await readerActions.finishInlineEditing(), preview == directory else { return false }
            if let position = await readerActions.captureBookmarkPosition(), preview == directory {
                readingPosition = position
            }
        }
        return true
    }

    private func removePreview(_ url: URL) {
        try? FileManager.default.removeItem(at: url.deletingLastPathComponent())
    }

    private func perform(_ status: String, reading: Bool = false, operation: @escaping () async throws -> Void) {
        guard activity == nil else { return }
        activity = status
        output = nil
        problem = nil
        missingBook = nil
        operationTask = Task {
            do {
                try await operation()
            } catch is CancellationError {
                // Closing a panel or stopping an export is an expected action.
            } catch {
                problem = Problem(error, reading: reading)
            }
            operationTask = nil
            openingIdentity = nil
            activity = nil
            let completion = whenFinished
            whenFinished = nil
            completion?()
        }
    }
}

@MainActor
private final class ApplicationDelegate: NSObject, NSApplicationDelegate {
    private final class Scene {
        weak var window: NSWindow?
        weak var workspace: Workspace?

        init(window: NSWindow, workspace: Workspace) {
            self.window = window
            self.workspace = workspace
        }
    }

    private var scenes: [UUID: Scene] = [:]
    private var pendingTabs: [UUID: ReaderSelection] = [:]
    private var pendingDuplicates: [UUID: Workspace.TabContents] = [:]
    private var finderQueue: [ReaderSelection] = []
    private var launchWindow: ((ReaderWindowLaunch) -> Void)?
    private var lastActiveScene: UUID?
    private let startupHistory = ReaderStartupHistory()
    private weak var initialWorkspace: Workspace?
    private weak var workspaceBeforeQuit: Workspace?
    private var finishedLaunching = false
    private var choseInitialLaunch = false
    private var receivedLaunchDocument = false
    private var updateTask: Task<Void, Never>?
    private weak var updates: DesktopUpdates?
    private var quitDeadline: Timer?
    private var confirmingQuit = false
    private var confirmedQuit = false
    private var tabMenu: ReaderTabContextMenu?
    private var splitFocusMonitor: Any?
    private var splitTransitions: Set<UUID> = []
    private var pendingSplitClosures: Set<UUID> = []
    fileprivate private(set) var isChangingFocusReading = false
    private var windowsChangingFullScreen: Set<ObjectIdentifier> = []
    let inactiveWorkspace = Workspace()

    var currentWorkspace: Workspace? {
        guard let owner = currentScene?.workspace else { return nil }
        return owner.split.activeRight ?? owner
    }

    private var currentScene: Scene? {
        if let key = NSApp.keyWindow, let scene = scenes.values.first(where: { $0.window === key }) { return scene }
        if let main = NSApp.mainWindow, let scene = scenes.values.first(where: { $0.window === main }) { return scene }
        if let lastActiveScene, let scene = scenes[lastActiveScene], scene.window != nil { return scene }
        return scenes.values.first { $0.window != nil }
    }

    func workspace(_ id: UUID?) -> Workspace? {
        id.flatMap { scenes[$0]?.workspace } ?? currentWorkspace
    }

    func window(number: Int) -> NSWindow? {
        scenes.values.compactMap(\.window).first { $0.windowNumber == number }
    }

    func applicationWillFinishLaunching(_ notification: Notification) {
        NSWindow.allowsAutomaticWindowTabbing = false
        let center = NotificationCenter.default
        center.addObserver(self, selector: #selector(windowBecameKey), name: NSWindow.didBecomeKeyNotification, object: nil)
        center.addObserver(self, selector: #selector(windowWillClose), name: NSWindow.willCloseNotification, object: nil)
        watchFullScreen()
        tabMenu = ReaderTabContextMenu(
            openDraft: { [weak self] window in self?.newTab(from: window, opensDraft: true) ?? false },
            makeItems: { [weak self] window, tab in self?.tabMenuItems(in: window, for: tab) ?? [] }
        )
        // The book switcher offers what the tab row's menu does while that row is hidden.
        ReaderBookSwitcher.tabItems = { [weak self] window in self?.tabMenuItems(in: window, for: window) ?? [] }
        splitFocusMonitor = NSEvent.addLocalMonitorForEvents(matching: .leftMouseDown) { [weak self] event in
            self?.focusSplitPane(for: event)
            return event
        }
    }

    @objc private func windowBecameKey(_ notification: Notification) {
        guard let window = notification.object as? NSWindow,
              let entry = scenes.first(where: { $0.value.window === window }) else { return }
        lastActiveScene = entry.key
        entry.value.workspace?.refreshRecentBooks()
        entry.value.workspace?.bookAssistant.refreshOpenBooks()
        if let workspace = entry.value.workspace { rememberActiveDocument(workspace) }
        entry.value.workspace?.checkWatchedSource()
        entry.value.workspace?.refreshReaderNotes()
        entry.value.workspace?.folder?.refreshRecoverableDrafts()
        entry.value.workspace?.refreshInlinePreview()
        let otherTabs = window.tabGroup?.windows ?? []
        for scene in scenes.values {
            guard let owner = scene.workspace, let host = scene.window, host !== window, owner.split.right != nil,
                  otherTabs.contains(where: { $0 === host }) || owner.split.right?.id == entry.key else { continue }
            closeSplit(for: owner)
        }
        syncTabVisibility()
    }

    @objc private func windowWillClose(_ notification: Notification) {
        guard let window = notification.object as? NSWindow,
              let id = scenes.first(where: { $0.value.window === window })?.key else { return }
        if let workspace = currentWorkspace, id == lastActiveScene || scenes.count == 1 { rememberActiveDocument(workspace) }
        if let owner = splitOwner(containing: id) { detachSplit(from: owner) }
        let scene = scenes.removeValue(forKey: id)
        scene?.workspace?.removeTemporaryBooks()
        if lastActiveScene == id { lastActiveScene = nil }
        Task { @MainActor [weak self] in
            self?.syncTabVisibility()
            self?.currentWorkspace?.folder?.refreshRecoverableDrafts()
        }
    }

    private func syncTabVisibility() {
        // Books switch from the sidebar or toolbar menu unless the native
        // tab row was asked for.
        for scene in scenes.values {
            guard let workspace = scene.workspace, let window = scene.window else { continue }
            // A book opened beside one in focus reading is read the same way.
            if workspace.focusReading == .off, let tabs = window.tabbedWindows,
               let other = scenes.values.first(where: { other in
                   other.workspace.map { $0.focusReading != .off } == true && tabs.contains { $0 === other.window }
               })?.workspace {
                workspace.setFocusReading(other.focusReading)
            }
            ReaderBookSwitcher.applyTabBarPreference(to: [window], hiding: workspace.focusReading != .off)
            let count = max(1, window.tabbedWindows?.count ?? 1)
            if workspace.windowTabCount != count { workspace.windowTabCount = count }
            let visible = ReaderBookSwitcher.showsTabBar(in: window)
            if workspace.showsWindowTabs != visible { workspace.showsWindowTabs = visible }
        }
    }

    // MARK: Focus reading

    /// The checks call this too: they have no running app.
    func watchFullScreen() {
        let center = NotificationCenter.default
        for name in [NSWindow.willEnterFullScreenNotification, NSWindow.willExitFullScreenNotification] {
            center.addObserver(self, selector: #selector(fullScreenWillChange), name: name, object: nil)
        }
        for name in [NSWindow.didEnterFullScreenNotification, NSWindow.didExitFullScreenNotification] {
            center.addObserver(self, selector: #selector(fullScreenDidChange), name: name, object: nil)
        }
    }

    @objc private func fullScreenWillChange(_ notification: Notification) {
        guard let window = notification.object as? NSWindow, let scene = scenes.values.first(where: { $0.window === window }) else { return }
        windowsChangingFullScreen.insert(ObjectIdentifier(window))
        // The green button and ⌃⌘F end focus reading along with the full screen.
        if notification.name == NSWindow.willExitFullScreenNotification, scene.workspace?.focusReading != .off {
            Task { await setFocusReading(false, in: window) }
        }
    }

    @objc private func fullScreenDidChange(_ notification: Notification) {
        guard let window = notification.object as? NSWindow else { return }
        windowsChangingFullScreen.remove(ObjectIdentifier(window))
    }

    func toggleFocusReading(in workspace: Workspace) {
        let owner = splitOwner(containing: workspace.id) ?? workspace
        guard owner.canFocusReading, let window = scenes[owner.id]?.window else { return }
        Task { await setFocusReading(owner.focusReading == .off, in: window) }
    }

    /// Changes the whole window: all its tabs share the screen, and a book
    /// read beside another belongs to one of them.
    private func setFocusReading(_ on: Bool, in window: NSWindow) async {
        guard !isChangingFocusReading, let owner = scenes.values.first(where: { $0.window === window })?.workspace,
              on != (owner.focusReading != .off) else { return }
        isChangingFocusReading = true
        defer { isChangingFocusReading = false }
        let id = ObjectIdentifier(window)
        let docks = [owner.documentDock, owner.split.right?.documentDock].compactMap { $0 }
        var places: [(dock: ReaderDocumentDock, position: ReaderSplitPosition)] = []
        for dock in docks { places.append((dock, await ReaderSplitPosition.capture(in: dock.documentView))) }

        let isFull = window.styleMask.contains(.fullScreen)
        let changesScreen = !windowsChangingFullScreen.contains(id) && (on ? !isFull : isFull && owner.focusReading == .inFullScreen)
        let tabs = window.tabbedWindows ?? [window]
        for scene in scenes.values where tabs.contains(where: { $0 === scene.window }) {
            scene.workspace?.setFocusReading(!on ? .off : isFull ? .alreadyInFullScreen : .inFullScreen)
        }
        syncTabVisibility()
        // The bars go first, and the window learns to hide its toolbar.
        try? await Task.sleep(for: .milliseconds(30))
        if changesScreen { window.toggleFullScreen(nil) }
        // macOS ignores a request to go back while it moves the window, which
        // takes a slow computer seconds. It may also refuse to begin.
        let start = ContinuousClock.now
        while windowsChangingFullScreen.contains(id) ? ContinuousClock.now < start + .seconds(20)
                : changesScreen && window.styleMask.contains(.fullScreen) == isFull && ContinuousClock.now < start + .seconds(3) {
            try? await Task.sleep(for: .milliseconds(30))
        }
        windowsChangingFullScreen.remove(id)
        syncTabVisibility()
        // The keyboard was in the sidebar, which is gone.
        if window.firstResponder === window, let dock = docks.first,
           let reader = ReaderSplitPosition.readerViews(in: dock.documentView).first {
            window.makeFirstResponder(reader)
        }
        await withTaskGroup(of: Void.self) { group in
            for place in places {
                group.addTask { @MainActor in _ = await place.position.restore(in: place.dock.documentView) }
            }
        }
        if on { await (owner.split.activeRight ?? owner).showFocusReadingHint() }
    }

    /// Escape that nothing else wanted ends focus reading. In Vim it is typed
    /// all the time.
    func leaveFocusReading(from owner: Workspace) -> Bool {
        guard owner.focusReading != .off else { return false }
        let active = owner.split.activeRight ?? owner
        if active.markdownActions != nil, UserDefaults.standard.bool(forKey: MarkdownDraft.vimModePreference) { return false }
        let window = scenes[owner.id]?.window
        Task {
            guard await !ReaderFocusReading.pageTookEscape(in: window), owner.focusReading != .off else { return }
            toggleFocusReading(in: owner)
        }
        return true
    }

    /// The books open in tabs other than this one, each once, that the
    /// Book Assistant can search.
    private func openBooks(besides workspace: Workspace) -> [BookAssistant.OpenBook] {
        var seen: Set<String> = [workspace.documentIdentity?.standardizedFileURL.path ?? ""]
        return scenes.values.compactMap { scene -> BookAssistant.OpenBook? in
            guard let other = scene.workspace, other !== workspace, other.bookContents != nil, let directory = other.preview,
                  let identity = other.documentIdentity?.standardizedFileURL.path, seen.insert(identity).inserted,
                  FileManager.default.fileExists(atPath: directory.appendingPathComponent("search-index.json").path)
            else { return nil }
            return .init(id: other.id, title: other.localShareBookTitle, directory: directory, identity: identity)
        }
        .sorted { $0.title.localizedStandardCompare($1.title) == .orderedAscending }
    }

    /// Shows the tab with this book, or the split view it is in, and opens the passage there.
    private func revealPassage(_ match: BookPassageIndex.Match, inBook id: UUID) -> Bool {
        guard let book = scenes[id]?.workspace, book.canUseReader,
              // The tab may have opened another book since the question was asked.
              match.passage.book?.identity.map({ $0 == book.documentIdentity?.standardizedFileURL.path }) ?? true,
              let window = splitOwner(containing: id).flatMap({ scenes[$0.id]?.window }) ?? scenes[id]?.window
        else { return false }
        activate(window)
        book.openBookPassage(match)
        return true
    }

    private func splitOwner(containing id: UUID) -> Workspace? {
        scenes.values.compactMap(\.workspace).first { owner in
            guard let right = owner.split.right else { return false }
            return owner.id == id || right.id == id
        }
    }

    private func focusSplitPane(for event: NSEvent) {
        guard let window = event.window,
              let owner = scenes.values.first(where: { $0.window === window })?.workspace,
              owner.split.right != nil,
              let dock = owner.documentDock, let pane = dock.pane(atWindowPoint: event.locationInWindow) else { return }
        let right = pane !== dock
        if owner.split.rightIsActive != right {
            owner.split.rightIsActive = right
            rememberActiveDocument(owner.split.activeRight ?? owner)
        }
    }

    private func tabMenuItems(in window: NSWindow, for tab: NSWindow?) -> [NSMenuItem] {
        guard scenes.values.contains(where: { $0.window === window }) else { return [] }
        let new = NSMenuItem(title: words("New Tab", "新建标签页"), action: #selector(createTabFromMenu(_:)), keyEquivalent: "")
        new.target = self
        new.representedObject = window
        guard let tab, let scene = scenes.values.first(where: { $0.window === tab }) else { return [new] }
        let duplicate = NSMenuItem(title: words("Duplicate Tab", "复制标签页"),
                                   action: scene.workspace?.canDuplicate == true ? #selector(duplicateTabFromMenu(_:)) : nil,
                                   keyEquivalent: "")
        duplicate.target = self
        duplicate.representedObject = tab
        if let split = splitMenuItem(in: window, for: tab) { return [new, duplicate, split] }
        return [new, duplicate]
    }

    @objc private func createTabFromMenu(_ item: NSMenuItem) {
        if let window = item.representedObject as? NSWindow { newTab(from: window) }
    }

    @objc private func duplicateTabFromMenu(_ item: NSMenuItem) {
        guard let window = item.representedObject as? NSWindow,
              let workspace = scenes.values.first(where: { $0.window === window })?.workspace else { return }
        duplicateTab(for: workspace)
    }

    func duplicateTab(for workspace: Workspace) {
        guard !confirmingQuit, !confirmedQuit, let launchWindow, let window = scenes[workspace.id]?.window,
              let contents = workspace.duplicateContents() else { return }
        let request = ReaderWindowLaunch(parentWindowNumber: window.windowNumber, source: contents.source)
        pendingDuplicates[request.id] = contents
        launchWindow(request)
    }

    private func splitMenuItem(in window: NSWindow, for clickedTab: NSWindow) -> NSMenuItem? {
        guard let group = window.tabGroup, let leftWindow = group.selectedWindow,
              let owner = scenes.values.first(where: { $0.window === leftWindow })?.workspace,
              owner.canSplitReader else { return nil }
        let candidates = group.windows.compactMap { tab -> Workspace? in
            guard tab !== leftWindow,
                  let candidate = scenes.values.first(where: { $0.window === tab })?.workspace,
                  candidate.canSplitReader else { return nil }
            return candidate
        }
        let title = words("Open Side by Side on Right", "在右侧并排打开")
        if clickedTab !== leftWindow {
            guard let candidate = candidates.first(where: { scenes[$0.id]?.window === clickedTab }) else { return nil }
            return splitMenuItem(title, left: owner, right: candidate)
        }
        guard let first = candidates.first else { return nil }
        if candidates.count == 1 { return splitMenuItem(title, left: owner, right: first) }
        let item = NSMenuItem(title: title, action: nil, keyEquivalent: "")
        let submenu = NSMenu(title: title)
        submenu.autoenablesItems = false
        for candidate in candidates {
            submenu.addItem(splitMenuItem(candidate.windowTitle ?? words("Document", "文档"), left: owner, right: candidate))
        }
        item.submenu = submenu
        return item
    }

    private func splitMenuItem(_ title: String, left: Workspace, right: Workspace) -> NSMenuItem {
        let enabled = left.documentDock?.canSplit == true && left.split.right !== right
        let item = NSMenuItem(title: title, action: enabled ? #selector(openSplitMenuItem(_:)) : nil, keyEquivalent: "")
        item.target = self
        item.representedObject = [left.id, right.id]
        item.isEnabled = enabled
        if left.documentDock?.canSplit != true {
            item.toolTip = words("Widen the window to open two documents side by side", "拉宽窗口后即可并排打开两份文档")
        }
        return item
    }

    @objc private func openSplitMenuItem(_ sender: NSMenuItem) {
        guard let ids = sender.representedObject as? [UUID], ids.count == 2 else { return }
        Task { await openSplit(left: ids[0], right: ids[1]) }
    }

    private func openSplit(left leftID: UUID, right rightID: UUID) async {
        guard let left = scenes[leftID]?.workspace, let right = scenes[rightID]?.workspace,
              left !== right, left.canSplitReader, right.canSplitReader, left.split.right !== right else { return }
        if left.split.right != nil { await finishSplit(for: left) }
        guard !splitTransitions.contains(leftID), !splitTransitions.contains(rightID),
              splitOwner(containing: leftID) == nil, splitOwner(containing: rightID) == nil,
              let dock = left.documentDock, let other = right.documentDock, dock.canSplit else { return }
        splitTransitions.formUnion([leftID, rightID])
        defer {
            splitTransitions.subtract([leftID, rightID])
            if pendingSplitClosures.remove(leftID) != nil { closeSplit(for: left) }
        }
        guard await right.prepareReaderTransfer() else { return }
        let leftPosition = await ReaderSplitPosition.capture(in: dock.documentView)
        let rightPosition = await ReaderSplitPosition.capture(in: other.documentView)
        guard let window = scenes[leftID]?.window, let rightWindow = scenes[rightID]?.window,
              let group = window.tabGroup, group === rightWindow.tabGroup, group.selectedWindow === window,
              left.canSplitReader, right.canSplitReader, dock.split(with: other) else { return }
        left.split.right = right
        dock.layoutSubtreeIfNeeded()
        async let leftRestored = leftPosition.restore(in: dock.documentView)
        async let rightRestored = rightPosition.restore(in: other.documentView)
        _ = await (leftRestored, rightRestored)
    }

    private func detachSplit(from owner: Workspace) {
        pendingSplitClosures.remove(owner.id)
        owner.documentDock?.endSplit()
        owner.split.rightIsActive = false
        owner.split.right = nil
    }

    func closeSplit(for owner: Workspace) {
        if splitTransitions.contains(owner.id) {
            pendingSplitClosures.insert(owner.id)
            return
        }
        Task { await finishSplit(for: owner) }
    }

    private func finishSplit(for owner: Workspace) async {
        guard let right = owner.split.right, let leftDock = owner.documentDock, let rightDock = right.documentDock,
              !splitTransitions.contains(owner.id), !splitTransitions.contains(right.id) else { return }
        splitTransitions.formUnion([owner.id, right.id])
        defer {
            splitTransitions.subtract([owner.id, right.id])
            pendingSplitClosures.remove(owner.id)
        }
        guard await right.prepareReaderTransfer() else { return }
        let leftPosition = await ReaderSplitPosition.capture(in: leftDock.documentView)
        let rightPosition = await ReaderSplitPosition.capture(in: rightDock.documentView)
        guard owner.split.right === right else { return }
        detachSplit(from: owner)
        await Task.yield()
        leftDock.layoutSubtreeIfNeeded()
        rightDock.layoutSubtreeIfNeeded()
        async let leftRestored = leftPosition.restore(in: leftDock.documentView)
        async let rightRestored = rightPosition.restore(in: rightDock.documentView)
        _ = await (leftRestored, rightRestored)
    }

    func prepareWindowClose(for workspace: Workspace) async -> Bool {
        guard await workspace.prepareWindowClose() else { return false }
        if let owner = splitOwner(containing: workspace.id) {
            guard !splitTransitions.contains(owner.id) else { return false }
            await finishSplit(for: owner)
            guard owner.split.right == nil else { return false }
        }
        return true
    }

    func application(_ sender: NSApplication, open urls: [URL]) {
        let selections = urls.compactMap(ReaderSelection.init)
        guard !selections.isEmpty else { return }
        if !choseInitialLaunch { receivedLaunchDocument = true }
        initialWorkspace?.asksStartupChoice = false
        finderQueue.append(contentsOf: selections)
        drainFinderQueue()
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "?"
        AppLog.info(.app, "mdPress \(version) started" + (DiagnosticsSettings.isDetailed ? " with detailed logging" : ""))
        // SwiftUI also opens an empty scene for this event if it handles it.
        // Route document opens directly to the tab coordinator.
        NSAppleEventManager.shared().setEventHandler(self, andSelector: #selector(handleOpenDocuments(_:reply:)),
                                                      forEventClass: AEEventClass(kCoreEventClass),
                                                      andEventID: AEEventID(kAEOpenDocuments))
        let history = LocalHistory(directory: LocalHistory.standardDirectory)
        history.onFailure = { AppLog.error(.app, "A version could not be kept: \(($0 as NSError).domain) \(($0 as NSError).code)") }
        history.prune()
        LocalHistory.shared = history
        ReaderFileDrop.setTargeted = { [weak self] window, targeted in
            self?.scenes.values.first(where: { $0.window === window })?.workspace?.fileDrop.isTargeted = targeted
        }
        ReaderFileDrop.open = { [weak self] urls, window, replacing in
            guard let self, let owner = scenes.values.first(where: { $0.window === window })?.workspace else { return }
            openDroppedFiles(urls, on: owner, replacing: replacing)
        }
        finishedLaunching = true
        chooseInitialDocument()
    }

    /// Opens items dropped on a window: a file from a project already open
    /// shows in that project's tab, anything else opens in a new tab, or in
    /// this one when the tab is empty or ⌥ is held.
    func openDroppedFiles(_ urls: [URL], on owner: Workspace, replacing replacesTab: Bool) {
        guard !urls.isEmpty, !confirmingQuit, !confirmedQuit else { return }
        NSApp.activate(ignoringOtherApps: true)
        let target = owner.split.activeRight ?? owner
        var replacing = replacesTab && !target.isEmpty
        var unopened: [String] = []
        for url in urls {
            if !replacing, openInContainingProject(url, preferring: target) { continue }
            guard let selection = ReaderSelection(url) else {
                unopened.append(url.lastPathComponent)
                continue
            }
            if replacing {
                replacing = false
                target.openInCurrentTab(selection)
            } else {
                open(selection, editing: false, inNewWindow: false, from: owner)
            }
        }
        target.reportUnopenedDrop(unopened)
    }

    private func openInContainingProject(_ url: URL, preferring target: Workspace) -> Bool {
        if target.openContainedFile(url) { return true }
        for scene in scenes.values {
            guard let window = scene.window, let owner = scene.workspace else { continue }
            for workspace in [owner, owner.split.right].compactMap({ $0 }) where workspace !== target {
                if workspace.openContainedFile(url) {
                    activate(window)
                    if owner.split.right === workspace { owner.split.rightIsActive = true }
                    return true
                }
            }
        }
        return false
    }

    @objc private func handleOpenDocuments(_ event: NSAppleEventDescriptor, reply: NSAppleEventDescriptor) {
        guard let documents = event.paramDescriptor(forKeyword: AEKeyword(keyDirectObject)),
              documents.numberOfItems > 0 else { return }
        let urls = (1...documents.numberOfItems).compactMap { index in
            let document = documents.atIndex(index)
            return document?.fileURLValue ?? document?.coerce(toDescriptorType: DescType(typeFileURL))?.fileURLValue
        }
        application(NSApp, open: urls)
    }

    func applicationDidBecomeActive(_ notification: Notification) {
        updates?.checkAutomatically()
        for scene in scenes.values { scene.workspace?.checkWatchedSource() }
    }

    private func drainFinderQueue() {
        guard launchWindow != nil, !finderQueue.isEmpty, !confirmingQuit, !confirmedQuit else { return }
        if currentScene == nil {
            guard pendingTabs.isEmpty else { return }
            // Wait for the first window before opening the remaining files as tabs.
            open(finderQueue.removeFirst(), editing: false, inNewWindow: false, from: nil)
            return
        }
        let pending = finderQueue
        finderQueue.removeAll()
        for selection in pending { open(selection, editing: false, inNewWindow: false, from: nil) }
    }

    private func chooseInitialDocument() {
        guard finishedLaunching, !choseInitialLaunch, let workspace = initialWorkspace else { return }
        choseInitialLaunch = true
        let version = (Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String)
            .flatMap(DesktopUpdateVersion.init)
        let updateDocument = startupHistory.takeUpdateDocument(installedVersion: version)
        guard !receivedLaunchDocument else { return }
        if let updateDocument, workspace.restoreDocument(updateDocument) { return }
        workspace.resumeOnLaunch(using: ReaderStartupBehavior.current(),
                                 previous: updateDocument ?? startupHistory.lastDocument)
    }

    func rememberActiveDocument(_ workspace: Workspace) {
        guard currentWorkspace === workspace, let document = workspace.documentForStartupHistory else { return }
        startupHistory.remember(document)
    }

    func register(_ window: NSWindow, workspace: Workspace, launch: ReaderWindowLaunch?, updates: DesktopUpdates,
                  launchWindow: @escaping (ReaderWindowLaunch) -> Void) {
        guard scenes[workspace.id] == nil else { return }
        scenes[workspace.id] = Scene(window: window, workspace: workspace)
        workspace.attach(to: window)
        if window.isKeyWindow || lastActiveScene == nil { lastActiveScene = workspace.id }
        self.launchWindow = launchWindow
        self.updates = updates
        window.isRestorable = false
        workspace.openInTab = { [weak self, weak workspace] selection, editing, separate in
            self?.open(selection, editing: editing, inNewWindow: separate, from: workspace)
        }
        workspace.openMissingRecentInTab = { [weak self, weak window] id in
            guard let self, let window, !confirmingQuit, !confirmedQuit else { return }
            var request = ReaderWindowLaunch(parentWindowNumber: window.windowNumber)
            request.missingRecentID = id
            self.launchWindow?(request)
        }
        workspace.openSampleInTab = { [weak self, weak workspace] in self?.openSample(from: workspace) }
        workspace.revealOpenBook = { [weak self, weak workspace] folder in
            guard let self, let window = scenes.values.first(where: {
                $0.workspace !== workspace && $0.workspace?.documentIdentity?.path == folder.path
            })?.window else { return false }
            activate(window)
            return true
        }
        workspace.bookAssistant.listOpenBooks = { [weak self, weak workspace] in
            guard let self, let workspace else { return [] }
            return openBooks(besides: workspace)
        }
        workspace.revealInOtherBook = { [weak self] id, match in self?.revealPassage(match, inBook: id) ?? false }
        workspace.openDraftInTab = { [weak self, weak window] in
            if let window { self?.newTab(from: window, opensDraft: true) }
        }
        workspace.showSavedDraft = { [weak self, weak workspace] url, sourceMode in
            guard let self, let workspace else { return false }
            return showSavedDraft(url, sourceMode: sourceMode, from: workspace)
        }
        workspace.onSourceSaved = { [weak self, weak workspace] source, revision in
            guard let self, let workspace else { return }
            for scene in scenes.values where scene.workspace !== workspace {
                scene.workspace?.sourceDidSave(source, revision: revision)
            }
        }

        if let launch {
            if let id = launch.missingRecentID {
                if let book = workspace.recentBooks.first(where: { $0.id == id }) { workspace.openRecent(book) }
            } else if launch.opensDraft == true {
                workspace.openUntitledMarkdown(in: launch.draftDirectory)
            } else if let contents = pendingDuplicates.removeValue(forKey: launch.id) {
                workspace.openDuplicate(contents)
            } else {
                let selection = pendingTabs.removeValue(forKey: launch.id) ?? launch.source.flatMap(ReaderSelection.init)
                if let selection { workspace.openInCurrentTab(selection, editing: launch.editing) }
                if launch.sample { workspace.openSampleHere() }
            }
        } else if !choseInitialLaunch, initialWorkspace == nil {
            initialWorkspace = workspace
            chooseInitialDocument()
        }
        syncTabVisibility()
        drainFinderQueue()
        if updateTask == nil, updates.installedVersion != nil {
            updateTask = Task { [weak updates] in
                while !Task.isCancelled, let updates {
                    updates.checkAutomatically()
                    try? await Task.sleep(for: .seconds(60 * 60))
                }
            }
        }
    }

    private func activate(_ window: NSWindow, separate: Bool = false) {
        window.tabGroup?.selectedWindow = window
        window.makeKeyAndOrderFront(nil)
        if separate, (window.tabbedWindows?.count ?? 0) > 1 {
            window.moveTabToNewWindow(nil)
            syncTabVisibility()
        }
    }

    private func open(_ selection: ReaderSelection, editing: Bool, inNewWindow: Bool, from source: Workspace?) {
        guard let launchWindow, !confirmingQuit, !confirmedQuit else { return }
        let preferred = (source ?? currentWorkspace).flatMap { scenes[$0.id] }
        let matching = scenes.values.filter { $0.workspace?.documentIdentity?.path == selection.identityURL.path }
        if let scene = matching.first(where: { $0 === preferred })
            ?? matching.first(where: { $0.workspace?.isDuplicatedProject == false }) ?? matching.first,
           let window = scene.window, let workspace = scene.workspace {
            activate(window, separate: inNewWindow)
            workspace.openInCurrentTab(selection, editing: editing)
            return
        }
        if let pending = pendingTabs.first(where: { $0.value.identityURL.path == selection.identityURL.path }) {
            if selection.sourceURL != selection.identityURL { pendingTabs[pending.key] = selection }
            return
        }
        let scene = source.flatMap { scenes[$0.id] } ?? currentScene
        if !inNewWindow, let workspace = scene?.workspace, workspace.isEmpty {
            if let window = scene?.window { activate(window) }
            workspace.openInCurrentTab(selection, editing: editing)
            return
        }
        let request = ReaderWindowLaunch(parentWindowNumber: inNewWindow ? nil : scene?.window?.windowNumber,
                                         source: selection.sourceURL, editing: editing)
        pendingTabs[request.id] = selection
        launchWindow(request)
    }

    private func openSample(from source: Workspace?) {
        if let window = scenes.values.first(where: { $0.workspace?.isUsingSample == true })?.window {
            activate(window)
        } else {
            let parent = source.flatMap { scenes[$0.id]?.window } ?? currentScene?.window
            launchWindow?(ReaderWindowLaunch(parentWindowNumber: parent?.windowNumber, sample: true))
        }
    }

    @objc func newWindowForTab(_ sender: Any?) {
        if let parent = currentScene?.window { newTab(from: parent) }
    }

    func newMarkdownDraft() {
        if let parent = currentScene?.window { newTab(from: parent, opensDraft: true) }
    }

    @discardableResult
    private func newTab(from window: NSWindow, opensDraft: Bool? = nil) -> Bool {
        guard !confirmingQuit, !confirmedQuit, let launchWindow,
              let scene = scenes.values.first(where: { $0.window === window }) else { return false }
        // A draft saves by default where the tab it came from is reading.
        let source = scene.workspace.map { $0.split.activeRight ?? $0 }
        launchWindow(ReaderWindowLaunch(parentWindowNumber: window.windowNumber, opensDraft: opensDraft,
                                        draftDirectory: opensDraft == true ? source?.draftDirectory : nil))
        return true
    }

    /// Shows a just-saved draft in an open project holding it, preferring the
    /// tab the draft came from.
    private func showSavedDraft(_ url: URL, sourceMode: Bool, from draft: Workspace) -> Bool {
        let parent = url.deletingLastPathComponent().standardizedFileURL.resolvingSymlinksInPath()
        let candidates = scenes.values.compactMap { scene -> (NSWindow, Workspace, Workspace)? in
            guard let window = scene.window, let owner = scene.workspace, owner !== draft else { return nil }
            return (window, owner, owner.split.activeRight ?? owner)
        }
        let preferred = candidates.sorted { lhs, rhs in
            let left = lhs.2.draftDirectory?.standardizedFileURL.resolvingSymlinksInPath() == parent
            let right = rhs.2.draftDirectory?.standardizedFileURL.resolvingSymlinksInPath() == parent
            return left && !right
        }
        for (window, owner, active) in preferred {
            for workspace in [active, owner, owner.split.right].compactMap({ $0 }) 
                where workspace.showSavedFile(url, sourceMode: sourceMode) {
                activate(window)
                if owner.split.right === workspace { owner.split.rightIsActive = true }
                return true
            }
        }
        return false
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }

    /// A save sheet is only modal for its own window. Recheck a previously
    /// approved editor if the user typed in it while another sheet was open.
    func cancelledQuit(in workspaces: [Workspace]) async -> Workspace? {
        var approved: [UUID: () -> Bool] = [:]
        var pending = workspaces
        while !pending.isEmpty {
            for workspace in pending {
                guard await workspace.confirmWindowClose() else { return workspace }
                let draft = workspace.untitledMarkdown
                let text = draft?.contents.text
                let edits = workspace.folder?.edits.count
                let inline = workspace.readerActions.inlineEditStatus
                approved[workspace.id] = {
                    guard workspace.untitledMarkdown === draft, draft?.isComposing != true,
                          workspace.folder?.edits.count == edits, workspace.folder?.isComposingMarkdown != true,
                          workspace.readerActions.inlineEditStatus == inline else { return false }
                    guard let draft, let text else { return true }
                    return text.utf8.elementsEqual(draft.contents.text.utf8)
                }
            }
            pending = workspaces.filter { approved[$0.id]?() != true }
        }
        return nil
    }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        let workspaces = scenes.values.compactMap(\.workspace)
        guard !workspaces.isEmpty else { return preparedTermination() }
        guard quitDeadline == nil else { return .terminateLater }
        guard !confirmingQuit else { return .terminateCancel }
        if !confirmedQuit {
            confirmingQuit = true
            workspaceBeforeQuit = currentWorkspace
            Task {
                if let workspace = await cancelledQuit(in: workspaces) {
                    confirmingQuit = false
                    workspaceBeforeQuit = nil
                    updates?.cancelRestart()
                    if let window = scenes[workspace.id]?.window { activate(window) }
                    return
                }
                confirmingQuit = false
                confirmedQuit = true
                sender.terminate(nil)
                confirmedQuit = false
            }
            // WebKit needs the normal run loop to return each editor's latest text.
            return .terminateCancel
        }
        let finishing = workspaces.filter(\.shouldFinishBeforeQuitting)
        guard !finishing.isEmpty else { return preparedTermination() }
        finishQuitting(sender, workspaces: finishing)
        return .terminateLater
    }

    private func preparedTermination() -> NSApplication.TerminateReply {
        scheduleApprovedRestart() ? .terminateNow : .terminateCancel
    }

    private func scheduleApprovedRestart() -> Bool {
        let document = workspaceBeforeQuit?.documentToResume()
        if let recent = workspaceBeforeQuit?.documentForStartupHistory { startupHistory.remember(recent) }
        workspaceBeforeQuit = nil
        return updates?.scheduleRelaunchIfRequested(didSchedule: { version in
            if let document { startupHistory.rememberForUpdate(document, version: version) }
        }) ?? true
    }

    private func finishQuitting(_ sender: NSApplication, workspaces: [Workspace]) {
        // AppKit waits in modal mode. A stalled WebKit process must never prevent Quit.
        let deadline = Timer(timeInterval: 0.75, repeats: false) { [weak self] _ in
            MainActor.assumeIsolated { self?.completeQuit(sender) }
        }
        quitDeadline = deadline
        RunLoop.main.add(deadline, forMode: .modalPanel)
        var remaining = workspaces.count
        for workspace in workspaces {
            workspace.finishBeforeQuitting { [weak self] in
                remaining -= 1
                if remaining == 0 {
                    RunLoop.main.perform(inModes: [.modalPanel]) {
                        MainActor.assumeIsolated { self?.completeQuit(sender) }
                    }
                }
            }
        }
    }

    private func completeQuit(_ sender: NSApplication) {
        guard let quitDeadline else { return }
        quitDeadline.invalidate()
        self.quitDeadline = nil
        sender.reply(toApplicationShouldTerminate: scheduleApprovedRestart())
    }

    func applicationWillTerminate(_ notification: Notification) {
        for scene in scenes.values { scene.workspace?.removeTemporaryBooks() }
    }
}

private struct WorkspaceWindowCloseGuard: NSViewRepresentable {
    let needsCloseCheck: Bool
    let hidesToolbarInFullScreen: Bool
    let confirmClose: () async -> Bool

    func makeNSView(context: Context) -> Anchor {
        let anchor = Anchor()
        update(anchor)
        return anchor
    }

    func updateNSView(_ anchor: Anchor, context: Context) {
        update(anchor)
        anchor.attachToWindow()
    }

    private func update(_ anchor: Anchor) {
        anchor.needsDelegate = needsCloseCheck || hidesToolbarInFullScreen
        anchor.interceptor.confirmClose = confirmClose
        anchor.interceptor.hidesToolbarInFullScreen = hidesToolbarInFullScreen
    }

    final class Anchor: NSView {
        let interceptor = CloseInterceptor()
        var needsDelegate = false

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            attachToWindow()
        }

        func attachToWindow() {
            guard let window else { return }
            if !needsDelegate {
                if window.delegate === interceptor { window.delegate = interceptor.upstream }
                return
            }
            guard window.delegate !== interceptor else { return }
            interceptor.upstream = window.delegate
            window.delegate = interceptor
        }
    }

    final class CloseInterceptor: NSObject, NSWindowDelegate {
        weak var upstream: NSWindowDelegate?
        var confirmClose: () async -> Bool = { true }
        var hidesToolbarInFullScreen = false
        private var isConfirming = false
        private var confirmedClose = false

        func windowShouldClose(_ sender: NSWindow) -> Bool {
            if confirmedClose { return upstream?.windowShouldClose?(sender) ?? true }
            guard !isConfirming else { return false }
            isConfirming = true
            Task { [weak sender] in
                if await confirmClose() {
                    confirmedClose = true
                    sender?.performClose(nil)
                    confirmedClose = false
                }
                isConfirming = false
            }
            return false
        }

        /// The toolbar comes with the menu bar, for a pointer at the top.
        func window(_ window: NSWindow, willUseFullScreenPresentationOptions proposed: NSApplication.PresentationOptions = [])
            -> NSApplication.PresentationOptions {
            let options = upstream?.window?(window, willUseFullScreenPresentationOptions: proposed) ?? proposed
            return hidesToolbarInFullScreen ? options.union(.autoHideToolbar) : options
        }

        override func responds(to selector: Selector!) -> Bool {
            super.responds(to: selector) || upstream?.responds(to: selector) == true
        }

        override func forwardingTarget(for selector: Selector!) -> Any? {
            if upstream?.responds(to: selector) == true { return upstream }
            return super.forwardingTarget(for: selector)
        }
    }
}

private struct ReaderMenuState: Equatable, FocusedValueKey {
    typealias Value = Self

    let workspaceID: UUID
    let canChooseBook: Bool
    let canDuplicate: Bool
    let canReloadManuscript: Bool
    let canUseEPUBReader: Bool
    let canUseEPUBContents: Bool
    let canFindInStandalone: Bool
    let canExport: Bool
    let isSampleBook: Bool
    let canUseReader: Bool
    let hasMarkdownEditor: Bool
    let canFindInMarkdown: Bool
    let canSaveCurrentMarkdown: Bool
    let canSaveAllMarkdown: Bool
    let canShowVersionHistory: Bool
    let canFindInPDF: Bool
    let showsReaderNotes: Bool
    let showsBookAssistant: Bool
    let showsSectionRelations: Bool
    let canSuggestLinks: Bool
    let canUseBookmarks: Bool
    let hasReaderTextSelection: Bool
    let showsBookmarks: Bool
    let canReturnToReadingPosition: Bool
    let canToggleProjectSidebar: Bool
    let showsFileSidebar: Bool
    let canToggleSidebar: Bool
    let hasBookView: Bool
    let sidebarVisible: Bool
    let canFocusReading: Bool
    let isFocusReading: Bool
    let showsKnowledgeMap: Bool
    let canShowProjectBook: Bool
    let canToggleMarkdownMode: Bool
    let showsMarkdownSource: Bool
    let sourceReturnsToBook: Bool
    let canShowKnowledgeMap: Bool
    let canShowQuickOpen: Bool
    let canInsertBookReference: Bool
    let canCheckPublication: Bool
    let canOrganizeProject: Bool
    let canSetUpPages: Bool
    let canOpenLocalBookShare: Bool
    let canOrganizeNotes: Bool
    let showsShelf: Bool
    let canReturnToShelf: Bool
    let canShowAsShelf: Bool
    let recentBooks: [RecentBook]

    var canFind: Bool {
        canUseReader || canUseEPUBReader || canFindInStandalone || canFindInMarkdown || canFindInPDF || showsShelf
    }

    /// Whatever can be searched is on screen and can be printed, but for the shelf.
    var canPrint: Bool { !showsShelf && (canFind || hasBookView) }

    var shortcutHints: [ReaderShortcut] {
        [canChooseBook ? .open : nil, canShowQuickOpen ? .quickOpen : nil, canFind ? .find : nil,
         canPrint ? .print : nil, canSaveCurrentMarkdown ? .save : nil, canToggleMarkdownMode ? .markdownMode : nil,
         canFocusReading ? .focusReading : nil,
         canTurnChapters ? .previousChapter : nil, canTurnChapters ? .nextChapter : nil].compactMap { $0 }
    }

    /// A book is on screen in the reader, which lays out its chapters in order.
    var canTurnChapters: Bool { canUseReader && hasBookView }
}

extension FocusedValues {
    fileprivate var readerMenuState: ReaderMenuState? {
        get { self[ReaderMenuState.self] }
        set { self[ReaderMenuState.self] = newValue }
    }
}

extension View {
    func workspaceTab(selected: Bool) -> some View {
        opacity(selected ? 1 : 0)
            .disabled(!selected)
            .allowsHitTesting(selected)
            .accessibilityHidden(!selected)
    }
}

private struct ReaderWorkspaceWindow: View {
    @ObservedObject var owner: Workspace
    @ObservedObject var split: ReaderSplitPresentation
    let updates: DesktopUpdates
    let lifecycle: ApplicationDelegate
    let shortcutHints: ReaderShortcutHints
    let windowIdentity: ObjectIdentifier?

    @Environment(\.colorScheme) private var colorScheme
    @AppStorage(ReaderAppearance.preference) private var appearance: ReaderAppearance = .system
    @AppStorage(ReaderAccent.preference) private var accent: ReaderAccent = .book
    @SceneStorage("showsMarkdownOutline") private var outlineIsOpen = true
    @SceneStorage("markdownOutlineRightOffset") private var outlineRightOffset = 0.0
    @SceneStorage("markdownOutlinePosition") private var outlineTopOffset = 0.0
    @SceneStorage("markdownOutlineWidth") private var outlineWidth = 0.0
    @SceneStorage("markdownOutlineHeight") private var outlineHeight = 0.0

    var body: some View {
        let scheme = appearance.colorScheme ?? colorScheme
        let tint = accent.tint(in: scheme)
        let outline = FolderWorkspaceView.OutlinePreferences(isOpen: $outlineIsOpen, rightOffset: $outlineRightOffset,
                                                             topOffset: $outlineTopOffset, width: $outlineWidth,
                                                             height: $outlineHeight)
        ReaderWindowLayout(workspace: split.activeRight ?? owner,
                           exitSplit: split.right == nil ? nil : { lifecycle.closeSplit(for: owner) },
                           leaveFocus: { [weak owner, weak lifecycle] in owner.map { lifecycle?.toggleFocusReading(in: $0) } },
                           shortcutHints: shortcutHints, windowIdentity: windowIdentity,
                           document: ReaderDocumentHost(content: WorkspaceView(workspace: owner, outline: outline)
                            .environment(\.colorScheme, scheme)
                            .tint(tint), onDock: { [weak owner, weak lifecycle] dock in
                                owner?.documentDock = dock
                                dock.onEscape = { owner.map { lifecycle?.leaveFocusReading(from: $0) == true } == true }
                            }))
        .overlay(alignment: .bottomTrailing) { DesktopUpdateBanner(updates: updates) }
        .overlay { ReaderFileDropOverlay(state: owner.fileDrop, hasDocument: !(split.activeRight ?? owner).isEmpty) }
        .onDrop(of: [.fileURL], delegate: ReaderFileDropDelegate(state: owner.fileDrop) { urls, replacing in
            lifecycle.openDroppedFiles(urls, on: owner, replacing: replacing)
        })
        .frame(minWidth: 680, minHeight: 480)
        .background(WorkspaceWindowCloseGuard(needsCloseCheck: owner.documentIdentity != nil ||
                                              owner.isApplyingProjectChanges || owner.hasActiveMarkdownEditor || split.right != nil,
                                              hidesToolbarInFullScreen: owner.focusReading != .off,
                                              confirmClose: { await lifecycle.prepareWindowClose(for: owner) })
            .allowsHitTesting(false))
        .preferredColorScheme(appearance.colorScheme)
        .tint(tint)
    }
}

private struct ReaderWindowLayout<Document: View>: View {
    @ObservedObject var workspace: Workspace
    let exitSplit: (() -> Void)?
    let leaveFocus: () -> Void
    let shortcutHints: ReaderShortcutHints
    let windowIdentity: ObjectIdentifier?
    let document: Document

    var body: some View {
        HSplitView {
            if workspace.projectSidebarVisible {
                projectSidebar.id(workspace.manuscript)
            }
            document.frame(minWidth: 260, maxWidth: .infinity, maxHeight: .infinity)
        }
        .background(readerToolbar.allowsHitTesting(false))
        .focusedSceneValue(\.readerMenuState, readerMenuState)
        .overlay(alignment: .topTrailing) {
            if workspace.folder?.isComposingMarkdown != true, workspace.untitledMarkdown?.isComposing != true {
                ReaderShortcutOverlay(hints: shortcutHints, window: windowIdentity, shortcuts: readerMenuState.shortcutHints,
                                      showsMarkdownSource: workspace.showsMarkdownSource)
            }
        }
    }

    private var projectSidebar: ProjectSidebar {
        let contents = workspace.bookContents
        return ProjectSidebar(mode: Binding(get: { workspace.projectSidebarMode }, set: workspace.selectProjectSidebar),
                              contents: contents?.chapters ?? [], selectedChapter: workspace.selectedBookChapter,
                              files: workspace.folder.map(projectFilesSidebar), showContents: workspace.hasBookView,
                              isLoadingContents: workspace.isLoadingBookContents || workspace.folder?.isOpeningBook == true,
                              contentsIssue: workspace.folder?.issue,
                              bookTitle: contents?.title, bookSubtitle: contents?.subtitle, bookAuthor: contents?.author,
                              openChapter: workspace.openSidebarChapter, switchBook: switchBook,
                              keepChapter: { [pageTabs = workspace.pageTabs] in pageTabs.keep($0) },
                              renameChapter: renameChapter, newChapterAfter: newChapterAfter, outlineSync: outlineSync,
                              knowledgeBanner: workspace.folder != nil
                                ? AnyView(KnowledgeSidebarBanner(controller: workspace.knowledgeBase))
                                : nil)
    }

    private var outlineSync: OutlineSyncNotice? {
        guard let plan = workspace.outlineSync, workspace.canOrganizeProject else { return nil }
        return OutlineSyncNotice(plan: plan, apply: workspace.applyOutlineSync, ignore: workspace.ignoreOutlineSync)
    }

    private func projectFilesSidebar(_ folder: FolderSession) -> FolderProjectView {
        FolderProjectView(projectName: folder.root.lastPathComponent, snapshot: folder.snapshot, index: folder.index,
                          isIndexing: folder.isIndexing, issue: folder.issue,
                          selectedFile: workspace.showsFileDocument ? folder.selected?.relativePath : workspace.readingSource,
                          openFile: workspace.openProjectFile, createMarkdown: workspace.createProjectMarkdown,
                          canCreateMarkdown: folder.snapshot != nil && !folder.isOpeningBook,
                          createFolder: createProjectFolder,
                          moveFile: moveProjectFile,
                          keepFile: { [pageTabs = workspace.pageTabs] in pageTabs.keep($0.relativePath) },
                          state: workspace.projectSidebarState)
    }

    /// The menu of the books open in this window's tabs, which stand in for
    /// the native tab row.
    private func switchBook() {
        var extra: [NSMenuItem] = []
        if workspace.hasBookView, workspace.bookContents != nil {
            let title = workspace.bookContents?.title ?? ""
            extra.append(ReaderBookSwitcher.action(words("Go to Book Start", "回到图书首页")) { [weak workspace] in
                workspace?.openSidebarChapter(ReadingPosition(chapter: "index.html", chapterTitle: title))
            })
        }
        let current: Workspace = workspace
        var openOther: (() -> Void)?
        if current.canChooseBook { openOther = { [weak current] in current?.chooseManuscript() } }
        ReaderBookSwitcher.showMenu(extra: extra, openOther: openOther)
    }

    private var createProjectFolder: (() -> Void)? {
        guard workspace.canOrganizeProject else { return nil }
        return workspace.createProjectFolder
    }

    private var renameChapter: ((ReadingPosition, String) -> Void)? {
        guard workspace.canOrganizeProject else { return nil }
        return workspace.renameChapter
    }

    private var newChapterAfter: ((ReadingPosition) -> Void)? {
        guard workspace.canOrganizeProject, !workspace.isUsingSample else { return nil }
        return workspace.createNextChapter
    }

    private var moveProjectFile: ((FolderProjectItem) -> Void)? {
        guard workspace.canOrganizeProject else { return nil }
        return workspace.requestFileMove
    }

    private var readerMenuState: ReaderMenuState {
        ReaderMenuState(
            workspaceID: workspace.id,
            canChooseBook: workspace.canChooseBook,
            canDuplicate: workspace.canDuplicate,
            canReloadManuscript: workspace.canChooseBook && !workspace.isUsingSample &&
                (workspace.manuscript != nil || workspace.standalone != nil || workspace.epub != nil || workspace.showsShelf),
            canUseEPUBReader: workspace.epub != nil,
            canUseEPUBContents: workspace.epub?.hasNavigableContents == true,
            canFindInStandalone: workspace.standalone != nil,
            canExport: workspace.canExport, isSampleBook: workspace.isSampleBook || workspace.isUsingSample, canUseReader: workspace.canUseReader,
            hasMarkdownEditor: workspace.markdownActions != nil, canFindInMarkdown: workspace.canFindInMarkdown,
            canSaveCurrentMarkdown: workspace.canSaveCurrentMarkdown,
            canSaveAllMarkdown: workspace.canSaveAllMarkdown,
            canShowVersionHistory: workspace.canShowVersionHistory,
            canFindInPDF: workspace.canFindInPDF, showsReaderNotes: workspace.showsReaderNotes,
            showsBookAssistant: workspace.showsBookAssistant,
            showsSectionRelations: workspace.showsSectionRelations,
            canSuggestLinks: workspace.canSuggestLinks,
            canUseBookmarks: workspace.canUseBookmarks, hasReaderTextSelection: workspace.hasReaderTextSelection,
            showsBookmarks: workspace.showsBookmarks,
            canReturnToReadingPosition: workspace.canUseBookmarks && workspace.previousReadingPosition != nil,
            canToggleProjectSidebar: workspace.canToggleProjectSidebar,
            showsFileSidebar: workspace.showsFileSidebar,
            canToggleSidebar: workspace.canToggleSidebar,
            hasBookView: workspace.hasBookView,
            sidebarVisible: workspace.sidebarVisible,
            canFocusReading: workspace.canFocusReading,
            isFocusReading: workspace.focusReading != .off,
            showsKnowledgeMap: workspace.showsKnowledgeMap,
            canShowProjectBook: workspace.canShowProjectBook,
            canToggleMarkdownMode: workspace.canToggleMarkdownMode,
            showsMarkdownSource: workspace.showsMarkdownSource,
            sourceReturnsToBook: workspace.sourceReturnsToBook,
            canShowKnowledgeMap: workspace.canShowKnowledgeMap,
            canShowQuickOpen: workspace.canShowQuickOpen,
            canInsertBookReference: workspace.canInsertBookReference,
            canCheckPublication: workspace.canCheckPublication,
            canOrganizeProject: workspace.canOrganizeProject,
            canSetUpPages: workspace.canSetUpPages,
            canOpenLocalBookShare: workspace.canOpenLocalBookShare,
            canOrganizeNotes: workspace.canOrganizeNotes,
            showsShelf: workspace.showsShelf, canReturnToShelf: workspace.canChooseBook && workspace.shelfToReturnTo != nil,
            canShowAsShelf: workspace.canShowAsShelf,
            recentBooks: workspace.recentBooks
        )
    }

    private var readerToolbar: ReaderToolbar {
        var buttons: [ReaderToolbar.Control] = []
        if workspace.showsKnowledgeMap {
            buttons.append(.init(id: .back, title: words("Back to Document", "返回正文"), symbol: "chevron.backward",
                                 action: workspace.showKnowledgeMap))
        }
        if let shelf = workspace.shelfToReturnTo, !workspace.showsKnowledgeMap {
            buttons.append(.init(id: .shelf, title: words("Back to Shelf", "返回书架"), symbol: "square.grid.2x2",
                                 help: words("Back to “\(shelf.name)” (⇧⌘B)", "返回书架“\(shelf.name)”（⇧⌘B）"), action: workspace.returnToShelf))
        }
        if workspace.canToggleSidebar {
            let label = workspace.sidebarVisible ? words("Hide Sidebar", "隐藏侧栏") : words("Show Sidebar", "显示侧栏")
            buttons.append(.init(id: .sidebar, title: label, symbol: "sidebar.left", action: workspace.toggleSidebar))
        }
        if workspace.canUseReader || workspace.canFindInMarkdown || workspace.canFindInPDF || workspace.epub != nil || workspace.standalone != nil {
            buttons.append(.init(id: .find, title: words("Find", "查找"), symbol: "magnifyingglass",
                                 help: words("Find (⌘F)", "查找（⌘F）"), action: workspace.findFromToolbar))
        }
        if workspace.untitledMarkdown != nil {
            let source = workspace.showsMarkdownSource
            let title = source ? words("Open Live Preview", "打开实时预览") : words("Show Markdown Source", "显示 Markdown 源码")
            buttons.append(.init(id: .markdownMode, title: title,
                                 symbol: source ? "doc.richtext" : "chevron.left.forwardslash.chevron.right",
                                 help: title + words(" (⌘E)", "（⌘E）"), action: workspace.toggleMarkdownMode))
        }
        if workspace.canTranslate {
            buttons.append(.init(id: .translation, title: words("Translate", "翻译"), symbol: "character.bubble",
                                 help: words("Translate (⌃⌘T)", "翻译（⌃⌘T）")) { [translation = workspace.translation] in
                ReaderTranslationMenu.show(for: translation)
            })
        }
        if workspace.canUseReader {
            buttons.append(.init(id: .relations, title: words("Section Relations", "本节关系"),
                                 symbol: "point.3.connected.trianglepath.dotted",
                                 help: words("Section Relations", "本节关系"), action: workspace.toggleSectionRelations))
            buttons.append(.init(id: .assistant, title: words("Book Assistant", "读书助手"), symbol: "sparkles",
                                 help: words("Book Assistant (⌘J)", "读书助手（⌘J）"), action: workspace.toggleBookAssistant))
        }
        if let exitSplit {
            buttons.append(.init(id: .exitSplit, title: words("Exit Split View", "退出并排"),
                                 symbol: "rectangle.split.2x1", action: exitSplit))
        }
        switch workspace.focusReading {
        case .off: break
        case .inFullScreen:
            buttons.append(.init(id: .leaveFocus, title: words("Leave Focus Reading", "退出专注阅读"),
                                 symbol: "arrow.down.right.and.arrow.up.left",
                                 help: words("Leave Focus Reading (Esc)", "退出专注阅读（Esc）"), action: leaveFocus))
        case .alreadyInFullScreen:
            // macOS asks only on the way to full screen whether to hide it.
            return ReaderToolbar(controls: [], showsTitle: false)
        }
        // Without the native tab row or a project sidebar, the toolbar is
        // where the other open books are.
        if workspace.windowTabCount > 1, !workspace.showsWindowTabs, !workspace.projectSidebarVisible {
            buttons.insert(.init(id: .books, title: words("Open Books", "已打开的书"), symbol: "books.vertical",
                                 help: words("Switch Book", "切换书本"), action: switchBook), at: 0)
        }
        return ReaderToolbar(controls: buttons, showsTitle: !workspace.showsWindowTabs &&
                             (workspace.untitledMarkdown != nil || workspace.standalone != nil || workspace.epub != nil))
    }

}

private enum ManuscriptLabels {
    static var createFromSample: String { words("Create from Sample…", "从示例创建书稿…") }
    static var importMarkdown: String { words("Import as Markdown…", "导入为 Markdown…") }
}

private struct WorkspaceView: View {
    @ObservedObject var workspace: Workspace
    let outline: FolderWorkspaceView.OutlinePreferences
    @Environment(\.colorScheme) private var colorScheme
    @AppStorage(ReaderAppearance.preference) private var appearance: ReaderAppearance = .system
    @AppStorage(MarkdownDraft.autosavePreference) private var markdownAutosave = true
    /// Zero until the reader drags the edge: then the window decides.
    @AppStorage("projectKnowledgeWidth") private var knowledgeHomeWidth = 0.0
    @State private var showsSourceDiff = false

    var body: some View {
        VStack(spacing: 0) {
            if workspace.focusReading == .off, workspace.manuscript != nil, workspace.untitledMarkdown == nil, !workspace.isUsingSample {
                ReaderPageTabBar(tabs: workspace.pageTabs, open: workspace.openPage,
                                 newFile: workspace.newDraftTab,
                                 closeLast: closeLastPage, graph: graphTab)
                // An open Markdown file puts its editor controls on the path
                // bar, so the path bar is drawn there instead.
                if !embedsPathBar, let pathBar { pathBar }
            }
            if let count = workspace.shelfOffer, workspace.focusReading == .off, workspace.untitledMarkdown == nil {
                ShelfOfferBanner(count: count, accept: workspace.showAsShelf, dismiss: workspace.dismissShelfOffer)
            }
            if let change = workspace.externalSourceChange {
                sourceChangeBanner(change)
            }
            documentPane
                .onChange(of: workspace.currentPage) { page in
                    if let page {
                        workspace.pageTabs.show(page, in: workspace.manuscript)
                        workspace.recordPageHistory(page)
                    }
                }
            if workspace.focusReading != .off {
                // The text has the height of the status bar.
            } else if let draft = workspace.untitledMarkdown {
                UntitledStatusBar(draft: draft, canSave: workspace.canSaveCurrentMarkdown,
                                  save: workspace.saveCurrentMarkdown)
            } else if let folder = workspace.folder, let source = workspace.currentPage?.source,
               folder.snapshot?.item(at: source)?.kind == .markdown {
                ReaderStatusBar(folder: folder, edits: folder.edits, source: source,
                                isEditing: workspace.canToggleMarkdownMode ? workspace.showsMarkdownSource : nil,
                                toggleEditing: workspace.toggleMarkdownMode, openFile: workspace.openProjectPath,
                                actions: workspace.readerActions)
            }
            if let tool = workspace.publishReturn {
                Divider()
                Button(words("Return to \(tool.title)", "返回\(tool.title)")) { workspace.showPublishTool(tool) }
                    .disabled(!workspace.canCheckPublication || tool == .organize && !workspace.canOrganizeProject)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 20).padding(.vertical, 8)
            } else if workspace.canReturnToExportOptions && workspace.problem == nil {
                Divider()
                Button(words("Return to Export Options", "返回导出选项"), action: workspace.resumeExportOptions)
                    .disabled(!workspace.canExport)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 20).padding(.vertical, 8)
            }
            if workspace.manuscript != nil || workspace.standalone != nil || workspace.epub != nil || workspace.untitledMarkdown != nil,
               workspace.activity != nil || workspace.problem != nil || workspace.output != nil || workspace.missingBook != nil {
                Divider()
                notice.padding(.horizontal, 20).padding(.vertical, 13)
            } else if workspace.showsShelf, workspace.activity == nil, workspace.problem != nil || workspace.missingBook != nil {
                // Opening a book takes a moment, for which the shelf does not move.
                Divider()
                notice.padding(.horizontal, 20).padding(.vertical, 13)
            }
            if let reading = workspace.localBookShare.reading {
                Divider()
                LocalBookShareBanner(reading: reading, showsDetails: { workspace.showPublishTool(.localShare) },
                                     stop: workspace.localBookShare.stop)
            } else if workspace.localBookShare.stoppingShare {
                Divider()
                ProgressView(words("Stopping the share…", "正在停止分享…"))
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 20)
                    .padding(.vertical, 8)
            }
        }
        .onChange(of: markdownAutosave) { enabled in
            workspace.folder?.setAutosaveEnabled(enabled)
            workspace.readerActions.setInlineAutosave(enabled)
            workspace.inlineEdits?.setAutosave(enabled)
        }
        .onChange(of: workspace.observedSource) { _ in workspace.watchSource() }
        .onChange(of: workspace.canUseReader) { ready in
            if ready { workspace.refreshInlinePreview() }
        }
        .onAppear { workspace.watchSource() }
        .sheet(isPresented: $workspace.choosingFormat, onDismiss: workspace.exportOptionsClosed) {
            exportSheet
        }
        .sheet(item: $workspace.bookReferenceRequest) { request in
            BookReferencePicker(request: request)
        }
        .sheet(isPresented: $workspace.showsQuickOpen, onDismiss: workspace.quickOpenClosed) {
            QuickOpenView(snapshot: workspace.folder?.snapshot, index: workspace.folder?.index,
                          isIndexing: workspace.folder?.isIndexing == true,
                          readerDirectory: workspace.preview, currentFile: workspace.folder?.selected?.relativePath,
                          finish: workspace.chooseQuickOpenResult)
        }
        .popover(isPresented: Binding(
            get: { workspace.publishTool == .check },
            set: { if !$0 && workspace.publishTool == .check { workspace.publishTool = nil } }
        ), attachmentAnchor: .point(.top), arrowEdge: .top) {
            publishPanel(.check)
                .onDisappear(perform: workspace.publishToolClosed)
        }
        .sheet(item: Binding(
            get: { workspace.publishTool == .check ? nil : workspace.publishTool },
            set: { if workspace.publishTool != .check { workspace.publishTool = $0 } }
        ), onDismiss: workspace.publishToolClosed) { tool in
            publishPanel(tool)
        }
        .sheet(item: $workspace.bookCheck) { found in
            BookCheckReview(report: found.report, chosen: found.chosen, fix: workspace.fixBook, openTerm: workspace.openGlossaryTerm) {
                workspace.bookCheck = nil
            }
        }
        .sheet(item: $workspace.versionHistory) { request in
            if let history = LocalHistory.shared {
                VersionHistoryView(request: request, history: history,
                                   restore: { await workspace.restoreVersion($0, of: request.file) },
                                   close: { workspace.versionHistory = nil })
            }
        }
        .sheet(item: $workspace.linkSuggestions) { found in
            LinkSuggestionsReview(suggestions: found.suggestions, add: workspace.addLinks) { workspace.linkSuggestions = nil }
        }
        .sheet(isPresented: $workspace.showsMarkdownImport) {
            MarkdownImportView(engine: workspace.engineExecutable, current: workspace.markdownImportCandidate) { book in
                NSApp.delegate?.application?(NSApp, open: [book])
            }
        }
        .sheet(isPresented: $workspace.showsNotesOrganizer, onDismiss: workspace.notesOrganizerClosed) {
            NotesOrganizerView(snapshot: workspace.isUsingSample ? nil : workspace.folder?.snapshot,
                               currentFile: workspace.knowledgeMapCurrentDocument,
                               didChange: workspace.notesOrganizationChanged,
                               mutationState: { workspace.isApplyingProjectChanges = $0 })
        }
        .sheet(item: $workspace.readerNoteDraft, onDismiss: workspace.openPendingProjectFile) { note in
            ReaderNoteEditor(note: note) { workspace.saveReaderNote(note, text: $0) }
        }
        .sheet(isPresented: $showsSourceDiff) {
            if let change = workspace.externalSourceChange {
                VStack(alignment: .leading, spacing: 14) {
                    Text(change.source.lastPathComponent).font(.headline)
                    MarkdownSourceDiffView(before: change.before, after: change.after)
                    if let before = change.before, let after = change.after,
                       MarkdownSourceDiffView.changes(from: before, to: after) == nil {
                        HStack(alignment: .top, spacing: 14) {
                            sourceVersion(words("Open Version", "当前打开的版本"), text: before)
                            sourceVersion(words("File on Disk", "磁盘上的文件"), text: after)
                        }
                        .frame(height: 270)
                    }
                    HStack {
                        Spacer()
                        Button(words("Done", "完成")) { showsSourceDiff = false }
                        if change.revision != nil, !workspace.readerActions.hasInlineEdit {
                            Button(words("Reload", "重新加载")) {
                                showsSourceDiff = false
                                workspace.reloadChangedSource()
                            }
                            .keyboardShortcut(.defaultAction)
                        }
                    }
                }
                .padding(20)
                .frame(minWidth: 480, idealWidth: 660)
            }
        }
        .alert(words("No Markdown Source for This Page", "当前页面没有 Markdown 源文件"),
               isPresented: $workspace.showsMissingMarkdownSource) {
            Button(words("Show Project Sidebar", "显示项目侧栏"), action: workspace.revealProjectSidebar)
            Button(words("OK", "好"), role: .cancel) {}
        } message: {
            Text(words("Choose a chapter or select a Markdown file in Project Files.",
                       "请选择一个章节，或在「项目文件」中选择 Markdown 文件。"))
        }
        .alert(words("Clear Reading History?", "清空阅读记录？"), isPresented: $workspace.confirmingClearHistory) {
            Button(words("Cancel", "取消"), role: .cancel) {}
            Button(words("Clear History", "清空记录"), role: .destructive, action: workspace.clearRecent)
        } message: {
            Text(words("This removes the recent books list and their saved reading positions.",
                       "这会清空最近打开的书目及其保存的阅读位置。"))
        }
        .alert(words("What would you like to open?", "启动时打开什么？"), isPresented: $workspace.asksStartupChoice) {
            if workspace.startupResumeTitle != nil {
                Button(words("Continue Last Document", "继续上次文档"), action: workspace.continueFromStartup)
            }
            Button(words("Choose a File or Folder…", "选择文件或文件夹…"), action: workspace.chooseManuscript)
            Button(words("Blank Tab", "空白标签页"), role: .cancel) {}
        } message: {
            if let title = workspace.startupResumeTitle { Text(words("Last opened: \(title)", "上次打开：\(title)")) }
        }
    }

    private func sourceVersion(_ title: String, text: String) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(title).font(.subheadline.weight(.semibold))
            ScrollView {
                Text(verbatim: text)
                    .font(.system(.caption, design: .monospaced))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(8)
            }
            .background(.quaternary, in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
        }
        .frame(maxWidth: .infinity)
    }

    private func sourceChangeBanner(_ change: Workspace.SourceChange) -> some View {
        VStack(spacing: 0) {
            HStack {
                Label(change.revision == nil
                      ? words("The file is no longer available.", "该文件已不可用。")
                      : words("The file changed outside mdPress.", "文件已在 mdPress 外部修改。"),
                      systemImage: "arrow.clockwise.circle")
                Spacer()
                if change.before != nil, change.after != nil {
                    Button(words("View Changes…", "查看差异…")) { showsSourceDiff = true }
                }
                if change.revision != nil, !workspace.readerActions.hasInlineEdit {
                    Button(words("Reload", "重新加载"), action: workspace.reloadChangedSource)
                }
            }
            .font(.callout)
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .background(.quaternary.opacity(0.35))
            Divider()
        }
    }

    private var showsKnowledgeHome: Bool {
        workspace.knowledgeBase.showsKnowledgeHome && workspace.knowledgeBase.isEnabled && workspace.folder != nil
    }

    /// Project Knowledge stands beside the document. In a window too narrow
    /// for both, one of them has the space and the other stays mounted.
    private var documentPane: some View {
        GeometryReader { area in
            let knowledge = workspace.knowledgeBase
            let layout = KnowledgeHomeLayout(available: area.size.width, chosen: knowledgeHomeWidth)
            let showDocument: (() -> Void)? = layout.isBeside ? nil : { knowledge.revealDocument() }
            let covers = showsKnowledgeHome && !layout.isBeside && !knowledge.showsDocumentOverHome
            ZStack(alignment: .topTrailing) {
                VStack(spacing: 0) {
                    if showsKnowledgeHome, !layout.isBeside {
                        KnowledgeReturnBar(title: words("Back to Project Knowledge", "返回项目知识"),
                                           back: knowledge.openKnowledgeHome, close: knowledge.closeKnowledgeHome)
                        Divider()
                    }
                    documentAndSearch
                }
                .padding(.trailing, showsKnowledgeHome && layout.isBeside ? layout.width : 0)
                .workspaceTab(selected: !covers)
                if showsKnowledgeHome {
                    KnowledgeHomeView(controller: knowledge, openCitation: workspace.revealKnowledgeCitation,
                                      close: knowledge.closeKnowledgeHome,
                                      showDocument: showDocument)
                        .overlay(alignment: .leading) {
                            if layout.isBeside {
                                KnowledgeHomeEdge(width: layout.width, chosen: $knowledgeHomeWidth)
                            }
                        }
                        .frame(width: layout.isBeside ? layout.width : area.size.width)
                        .workspaceTab(selected: layout.isBeside || covers)
                }
            }
            .frame(width: area.size.width, height: area.size.height)
            .onAppear { knowledge.homeCoversDocument = !layout.isBeside }
            .onChange(of: layout.isBeside) { knowledge.homeCoversDocument = !$0 }
        }
        .modifier(KnowledgeSheets(controller: workspace.knowledgeBase))
    }

    private var documentAndSearch: some View {
        HStack(spacing: 0) {
            documentStack
            if let folder = workspace.knowledgeSearchFolder {
                Divider()
                BookAssistantPanel(assistant: workspace.bookAssistant, directory: nil,
                                   bookTitle: folder.root.lastPathComponent,
                                   currentPosition: { nil }, open: workspace.openKnowledgePassage,
                                   close: workspace.knowledgeBase.toggleAssistant,
                                   saveAsNote: workspace.knowledgeBase.saveAnswerAsNote,
                                   knowledgeProgress: workspace.knowledgeBase.progress)
            }
        }
        .environment(\.excerptInsertion, workspace.excerptInsertion)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var documentStack: some View {
        ZStack {
            projectContent
                .modifier(ReaderTranslationLayer(translation: workspace.translation))
                .overlay(alignment: .bottom) {
                    bookmarkFeedbackView.animation(ReaderLook.slow, value: workspace.bookmarkFeedback?.message)
                }
                .workspaceTab(selected: !workspace.showsKnowledgeMap && !showsProjectHome)
            // The document stays mounted under the home page, so reopening it
            // returns to the same place without loading the book again.
            if showsProjectHome {
                projectHome
                    .workspaceTab(selected: !workspace.showsKnowledgeMap)
            }
            if workspace.hasOpenedKnowledgeMap {
                AIModelReader(assistant: workspace.bookAssistant) { model in
                    KnowledgeMapView(bookTitle: workspace.manuscriptName, state: workspace.knowledgeMapState,
                                     openSource: workspace.openKnowledgeMapSource, retry: workspace.retryKnowledgeMap,
                                     semanticAnalysis: workspace.graphSemanticAnalysis,
                                     currentDocument: workspace.knowledgeMapCurrentDocument,
                                     passages: workspace.knowledgeMapPassageSource,
                                     openPassage: workspace.openMatrixPassage,
                                     wiki: workspace.bookWiki, quiz: workspace.bookQuiz,
                                     requestedPage: workspace.requestedKnowledgePage,
                                     pageShown: { workspace.requestedKnowledgePage = nil }, model: model,
                                     writePages: workspace.writeKnowledgePages,
                                     openMatch: workspace.openGraphPassage, notes: workspace.readerNotesMap,
                                     openNote: workspace.openGraphNote, close: workspace.showKnowledgeMap)
                }
                .workspaceTab(selected: workspace.showsKnowledgeMap)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var graphTab: ReaderPageTabBar.GraphTab? {
        guard workspace.hasGraphTab else { return nil }
        let workspace = self.workspace
        return .init(isActive: workspace.showsKnowledgeMap,
                     select: { if !workspace.showsKnowledgeMap { workspace.showKnowledgeMap() } },
                     leave: workspace.leaveKnowledgeMap, close: workspace.closeGraphTab)
    }

    private var projectHome: some View {
        let contents: BookContents? = workspace.bookContents
        let bookTitle: String = contents?.title ?? ""
        let title: String = bookTitle.isEmpty ? workspace.manuscriptName : bookTitle
        let parts: [String] = [contents?.subtitle ?? "", contents?.author ?? ""].filter { !$0.isEmpty }
        let workspace = self.workspace
        let quickOpen: (() -> Void)? = workspace.canShowQuickOpen ? { workspace.showQuickOpen() } : nil
        let showGraph: (() -> Void)? = workspace.canShowKnowledgeMap ? { workspace.showKnowledgeMap() } : nil
        return ProjectHomeView(
            title: title, byline: parts.isEmpty ? nil : parts.joined(separator: " · "),
            recentlyClosed: workspace.pageTabs.recentlyClosed, chapters: contents?.chapters ?? [],
            reopen: { workspace.reopenPage($0) }, openChapter: { workspace.openSidebarChapter($0) },
            quickOpen: quickOpen, showGraph: showGraph,
            showContents: { workspace.toggleBookContents() },
            newDraft: workspace.openDraftInTab)
    }

    private var pathBar: ReaderPathBar? {
        guard workspace.manuscript != nil, workspace.untitledMarkdown == nil, !workspace.isUsingSample,
              let page = workspace.currentPage else { return nil }
        let shelf = workspace.shelfToReturnTo.map { shelf in
            ReaderPathSegment(id: "shelf", title: shelf.name, open: { [workspace] in workspace.returnToShelf() })
        }
        return ReaderPathBar(history: workspace.pageHistory, segments: (shelf.map { [$0] } ?? []) + workspace.pagePath(for: page),
                             canReturn: workspace.canUseBookmarks && workspace.previousReadingPosition != nil,
                             back: workspace.goBack, forward: workspace.goForwardInPages)
    }

    /// The Markdown file is what the window shows, so its bar holds the path.
    private var embedsPathBar: Bool {
        workspace.showsFileDocument && workspace.folder != nil && workspace.untitledMarkdown == nil &&
            workspace.standalone == nil && workspace.epub == nil && !workspace.showsKnowledgeMap && !showsProjectHome
    }

    private var closeLastPage: (() -> Void)? {
        let workspace = self.workspace
        return workspace.canCloseLastPage ? { workspace.closeLastPage() } : nil
    }

    private var showsProjectHome: Bool {
        workspace.showsProjectHome && workspace.untitledMarkdown == nil && workspace.folder != nil
    }

    @ViewBuilder
    private var projectContent: some View {
        if let draft = workspace.untitledMarkdown {
            if draft.usesNativeEditor {
                MarkdownSourceEditor(text: draft.contents.text, search: nil, caret: draft.caret, initialScroll: nil,
                                     revision: 0, restoresFocus: true, actions: draft.editor, outline: nil,
                                     onChange: workspace.updateUntitledMarkdown,
                                     onCompositionChange: { draft.isComposing = $0 }, onCaret: { draft.caret = $0 }, polish: nil)
            } else {
                LiveMarkdownEditor(text: draft.contents.text, sourceMode: draft.showsSource, search: nil,
                                   initialCaret: draft.caret, actions: draft.liveActions,
                                   onChange: workspace.updateUntitledMarkdown, onSave: workspace.saveCurrentMarkdown,
                                   onLink: UntitledMarkdown.openLink, onCaret: { draft.caret = $0 },
                                   onCompositionChange: { draft.isComposing = $0 },
                                   onLoadError: workspace.fallBackToUntitledSource)
            }
        } else if let shelf = workspace.shownShelf {
            BookShelfView(shelf: shelf, canOpen: workspace.canChooseBook, open: workspace.openShelfBook,
                          openInTab: workspace.openShelfBookInTab, showAsFolder: workspace.showAsFolder)
                .id(shelf.root)
        } else if let document = workspace.standalone {
            let revision = workspace.standaloneRevision
            StandaloneReaderView(document: document, actions: workspace.standaloneActions) {
                workspace.setHTMLSource($0, revision: revision)
            }
            .id(revision)
        } else if let book = workspace.epub {
            EPUBReader(book: book, actions: workspace.epubActions, showsPosition: workspace.focusReading == .off).id(workspace.standaloneRevision)
        } else if workspace.showsFileDocument, let folder = workspace.folder {
            FolderWorkspaceView(folder: folder, createManuscript: workspace.createManuscript,
                                outlinePreferences: outline, showsBar: workspace.focusReading == .off, pathBar: pathBar,
                                returnToBook: workspace.returnToBookAction)
                .id(folder.root)
        } else if let preview = workspace.preview {
            readingWorkspace(preview)
        } else {
            GeometryReader { viewport in
                ScrollView {
                    Group {
                        if workspace.activity != nil { notice }
                        else { welcomeView }
                    }
                    .padding(28)
                    .frame(maxWidth: workspace.recentBooks.isEmpty || workspace.activity != nil ? 510 : 700, alignment: .leading)
                    .frame(maxWidth: .infinity)
                    .frame(minHeight: viewport.size.height, alignment: .center)
                }
            }
            .background(ShelfPalette(colorScheme, appearance: appearance).ground)
            .background(ShelfTitlebar(rgb: ShelfPalette.groundColor(colorScheme, appearance: appearance)))
        }
    }

    @ViewBuilder
    private func publishPanel(_ tool: PublishTool) -> some View {
        if tool == .localShare {
            LocalBookShareView(share: workspace.localBookShare, title: workspace.localShareBookTitle,
                               canStart: workspace.canStartLocalBookShare, start: workspace.startLocalBookShare)
        } else if let project = workspace.manuscript {
            if tool == .pages {
                GitHubPagesPublishingView(project: project, executable: workspace.engineExecutable,
                                          currentFile: workspace.pagesCurrentFile, canUseBook: workspace.hasBookView)
            } else {
                PublishCheckView(project: project, executable: workspace.engineExecutable, mode: tool,
                                 selectedIssue: workspace.lastPublishIssue, lastFileMove: workspace.lastFileMove,
                                 requestedMoveSource: workspace.requestedMoveSource,
                                 openSource: workspace.choosePublishSource, outlineChanged: workspace.publishOutlineChanged,
                                 moveChanged: workspace.publishMoveChanged,
                                 mutationState: { workspace.isApplyingProjectChanges = $0 })
            }
        }
    }

    private func readingWorkspace(_ preview: URL) -> some View {
        let editText: ((ReaderEditTarget) -> Void)?
        if workspace.isUsingSample {
            editText = workspace.copySampleChapter
        } else if workspace.folder != nil {
            editText = { target in workspace.editReadingText(target) }
        } else {
            editText = nil
        }
        let reader = LocalBookReader(directory: preview, actions: workspace.readerActions,
                                     position: workspace.readingPosition, notes: workspace.readerNotes,
                                     onEdit: editText, inlineEdits: workspace.inlineEdits,
                                     chapterForLink: workspace.chapterForReadingLink,
                                     offersSampleCopy: workspace.isUsingSample,
                                     translatedBook: workspace.translatedBook,
                                     onPositionChange: { workspace.rememberPosition($0, in: preview) })
        return VStack(spacing: 0) {
            if workspace.folder?.hasUnsavedMarkdown == true {
                Text(words("Reading saved content", "正在阅读已保存的内容"))
                    .font(.caption).foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 7)
                Divider()
            }
            HStack(spacing: 0) {
                reader.id(workspace.readerName ?? preview)
                    .background { ReaderCurtainView(curtain: workspace.readerActions.curtain) }
                    .overlay {
                        ReaderSelectionMenu(
                            actions: workspace.readerActions,
                            highlight: workspace.canUseBookmarks ? { workspace.annotateSelection(addNote: false) } : nil,
                            note: workspace.canUseBookmarks ? { workspace.annotateSelection(addNote: true) } : nil,
                            saveAnswer: workspace.canUseBookmarks ? { workspace.noteSelection($0) } : nil)
                    }
                if workspace.showsBookmarks {
                    Divider()
                    BookmarkSidebar(bookmarks: workspace.bookmarks, open: workspace.openBookmark,
                                    remove: workspace.removeBookmark)
                        .disabled(!workspace.canUseBookmarks)
                } else if workspace.showsBookAssistant && !workspace.knowledgeBase.isEnabled {
                    Divider()
                    BookAssistantPanel(assistant: workspace.bookAssistant, directory: preview,
                                       bookTitle: workspace.bookContents?.title ?? workspace.manuscriptName,
                                       currentPosition: { await workspace.readerActions.captureBookmarkPosition() },
                                       open: workspace.openBookPassage, close: workspace.toggleBookAssistant)
                } else if workspace.showsSectionRelations {
                    Divider()
                    AIModelReader(assistant: workspace.bookAssistant) { model in
                        SectionRelationsPanel(relations: workspace.sectionRelations, wiki: workspace.bookWiki,
                                              highlights: workspace.readerNotes, model: model,
                                              open: workspace.openSectionPosition, openPassage: workspace.openBookPassage,
                                              writePages: workspace.writeKnowledgePages,
                                              checkUnderstanding: workspace.canShowKnowledgeMap
                                                ? { workspace.checkUnderstanding(of: $0) } : nil,
                                              suggestLinks: workspace.linkSuggestionAction,
                                              canSuggestLinks: workspace.canSuggestLinks,
                                              openHighlight: workspace.openReaderNote, close: workspace.toggleSectionRelations)
                    }
                } else if workspace.showsReaderNotes {
                    Divider()
                    ReaderNotesSidebar(notes: workspace.readerNotes, annotate: workspace.annotateSelection,
                                       open: workspace.openReaderNote, edit: workspace.editReaderNote,
                                       remove: workspace.removeReaderNote, projectNoteAction: workspace.projectNoteAction,
                                       captureOrOpen: workspace.captureOrOpenProjectNote, export: workspace.exportReaderNotes,
                                       close: workspace.toggleReaderNotes)
                        .disabled(!workspace.canUseBookmarks)
                }
            }
        }
    }

    @ViewBuilder
    private var bookmarkFeedbackView: some View {
        if let feedback = workspace.bookmarkFeedback {
            HStack(spacing: 8) {
                if feedback.stays {
                    HStack(spacing: 8) {
                        ProgressView().controlSize(.small)
                        Text(feedback.message)
                    }
                    .accessibilityElement(children: .combine)
                } else {
                    Label(feedback.message, systemImage: feedback.isError ? "exclamationmark.circle" : "checkmark")
                }
                if let action = feedback.action {
                    Button(action: action.perform) { Text(action.title).font(.callout.weight(.semibold)) }
                        .buttonStyle(.borderless)
                }
                if feedback.isError {
                    Button(action: workspace.dismissBookmarkFeedback) { Image(systemName: "xmark") }
                        .buttonStyle(.borderless)
                        .accessibilityLabel(words("Dismiss", "关闭提示"))
                }
            }
            .font(.callout)
            .padding(.horizontal, 14)
            .padding(.vertical, 9)
            .background(.regularMaterial, in: RoundedRectangle(cornerRadius: ReaderLook.cornerLarge))
            .overlay { RoundedRectangle(cornerRadius: ReaderLook.cornerLarge).strokeBorder(.primary.opacity(0.12)) }
            .padding(14)
            .transition(.opacity)
            .allowsHitTesting(feedback.isError || feedback.action != nil)
        }
    }

    private var exportSheet: some View {
        let collection = workspace.collection
        let selection = workspace.exportCheckSelection
        let maySave = workspace.mayContinueExport && (workspace.exportOptions.formats.count == 1 || collection != nil)
        return VStack(alignment: .leading, spacing: 14) {
            ExportOptionsHeader(options: $workspace.exportOptions, title: workspace.checkedPlan?.title ?? "",
                                bookTitle: workspace.exportBookTitle, canSelectChapters: workspace.canSelectChapters,
                                manuscript: workspace.exportManuscript, candidates: workspace.exportCandidates)
            Divider()
            ScrollView {
                exportDetails(collection).padding(.horizontal, 2).padding(.vertical, 4)
            }
            Divider()
            HStack {
                if let plan = workspace.exportPlan, maySave, !plan.included.isEmpty {
                    Label(words("Original files included · \(plan.included.count)", "随书附上 \(plan.included.count) 份原件"), systemImage: "paperclip")
                        .font(.callout)
                }
                Spacer()
                Button(words("Cancel", "取消")) { workspace.choosingFormat = false }
                    .keyboardShortcut(.cancelAction)
                if let reason = workspace.checkedPlan?.draftBlocker {
                    Text(reason).font(.callout).fixedSize(horizontal: false, vertical: true)
                } else if workspace.exportRequiresReview {
                    Button(words("Export Draft…", "仍然导出草稿…")) { workspace.chooseSaveLocation(collection: collection) }
                        .disabled(!maySave)
                } else {
                    Button(collection == nil ? words("Choose Save Location…", "选择保存位置…") : words("Export", "导出")) {
                        workspace.chooseSaveLocation(collection: collection)
                    }
                    .disabled(!maySave)
                    .buttonStyle(.borderedProminent)
                    .keyboardShortcut(.defaultAction)
                }
            }
        }
        .padding(24)
        .frame(width: 580, height: min(576, (NSScreen.main?.visibleFrame.height ?? 720) - 84))
        .task(id: selection) { await workspace.checkExport(selection) }
    }

    private func exportDetails(_ collection: ExportCollection?) -> some View {
        let organize: (() -> Void)?
        if workspace.exportOptions.scope == .book, workspace.folder != nil { organize = workspace.organizeExportChapters }
        else { organize = nil }
        return VStack(alignment: .leading, spacing: 14) {
            if workspace.exportOptions.issue != .format {
                if let plan = workspace.exportPlan, workspace.exportOptions.issue != .chapters {
                    ExportReview(plan: plan, inventoryState: workspace.exportInventoryState, changes: workspace.exportChanges,
                                 options: $workspace.exportOptions, rememberByline: $workspace.rememberExportByline,
                                 organize: organize)
                }
                if workspace.exportOptions.issue == nil || workspace.exportCheckError != nil || workspace.exportPlan == nil {
                    ExportPreflightView(report: workspace.checkedPlan?.preflight, details: workspace.exportCheckError,
                                        pending: workspace.exportInventoryState == .updating,
                                        retry: workspace.recheckExport, openIssue: workspace.chooseExportIssue,
                                        canOpen: { workspace.folder?.snapshot?.item(at: $0.file) != nil })
                }
                if workspace.exportOptions.formats.count > 1 {
                    Divider()
                    HStack {
                        Text(words("Export destinations", "最终保存位置")).font(.headline)
                        Spacer()
                        Button(words("Change Location…", "更改位置…"), action: workspace.changeCollectionLocation)
                    }
                    if let collection { exportPaths(collection) }
                }
            }
        }.frame(maxWidth: .infinity, alignment: .leading)
    }

    private func exportPaths(_ plan: ExportCollection) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(plan.formats) { format in
                VStack(alignment: .leading, spacing: 2) {
                    Text(format.displayName).font(.caption)
                    Text(plan.entry(format).path).textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder
    private var notice: some View {
        if let activity = workspace.activity {
            HStack {
                ProgressView()
                    .controlSize(.small)
                    .accessibilityHidden(true)
                Text(activity)
                Spacer()
                Button(words("Cancel", "取消"), action: workspace.cancel)
                    .disabled(!workspace.canCancel)
            }
        } else if let missingBook = workspace.missingBook {
            missingBookNotice(missingBook)
        } else if let problem = workspace.problem {
            problemView(problem)
        } else if let output = workspace.output {
            outputView(output)
        }
    }

    @State private var showsAllRecentOnWelcome = false

    @ViewBuilder
    private var welcomeView: some View {
        if workspace.recentBooks.isEmpty {
            firstWelcome
        } else {
            let records = (try? KnowledgeBaseStore().allRecords()) ?? []
            WelcomeBooks(recent: workspace.recentBooks, engine: workspace.engineExecutable,
                         isKnowledgeBase: { book in book.identity.map { id in records.contains { $0.identity.matches(id) } } == true },
                         missing: workspace.missingBook?.id, canOpen: workspace.canChooseBook,
                         showsAll: $showsAllRecentOnWelcome, open: workspace.openRecent, remove: workspace.removeRecent,
                         actions: { welcomeActions(primary: $0) }, notice: { notice })
        }
    }

    private var firstWelcome: some View {
        VStack(alignment: .leading, spacing: 24) {
            VStack(alignment: .leading, spacing: 14) {
                Image(systemName: "book.closed")
                    .font(.system(size: ReaderLook.size22, weight: .medium))
                    .foregroundStyle(Color(nsColor: .linkColor))
                    .frame(width: 44, height: 44)
                    .background(.tint.opacity(0.10), in: RoundedRectangle(cornerRadius: ReaderLook.cornerLarge))
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 6) {
                    heading(words("Read and Write", "阅读与写作"))
                    Text(words("Start a new draft or open a file or folder.", "写一篇新稿，或打开已有的文件和文件夹。"))
                        .foregroundStyle(.primary.opacity(0.78))
                        .fixedSize(horizontal: false, vertical: true)
                }
            }

            if workspace.missingBook != nil { notice }

            ViewThatFits(in: .horizontal) {
                HStack(spacing: 12) { welcomeActions(primary: nil) }
                    .fixedSize(horizontal: true, vertical: false)
                VStack(alignment: .leading, spacing: 8) { welcomeActions(primary: nil) }
            }
            .controlSize(.large)
            .disabled(!workspace.canChooseBook)

            ViewThatFits(in: .horizontal) {
                HStack(spacing: 16) { firstUseActions }
                    .fixedSize(horizontal: true, vertical: false)
                VStack(alignment: .leading, spacing: 10) { firstUseActions }
            }
            .buttonStyle(.link)
            .disabled(!workspace.canChooseBook)

            if workspace.missingBook == nil { notice }
        }
    }

    @ViewBuilder
    private func welcomeActions(primary: RecentBook?) -> some View {
        let open = Button(words("Open File or Folder…", "打开文件或文件夹…"), action: workspace.chooseManuscript)
        if let primary, workspace.missingBook?.id != primary.id {
            Button(primary.isShelf ? words("Open Shelf", "打开书架") : primary.position == nil ? words("Open", "打开")
                   : words("Continue Reading", "继续阅读")) { workspace.openRecent(primary) }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut(.defaultAction)
            open
        } else {
            open.buttonStyle(.borderedProminent)
                .keyboardShortcut(.defaultAction)
        }
        Button(ReaderShortcut.newFile.title) { workspace.openDraftInTab?() }
            .buttonStyle(.bordered)
    }

    private func missingBookNotice(_ book: RecentBook) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Label(words("Couldn’t find “\(book.name)”", "找不到《\(book.name)》"), systemImage: "folder.badge.questionmark")
                    .font(.headline)
                if workspace.preview != nil {
                    Spacer()
                    Button(action: workspace.dismissNotice) {
                        Image(systemName: "xmark.circle.fill")
                    }
                    .buttonStyle(.borderless)
                    .accessibilityLabel(words("Dismiss", "关闭提示"))
                }
            }
            Text(words("If the folder moved or its drive is disconnected, you can locate it and continue reading.",
                       "书稿移位或所在磁盘断开时，可以定位文件夹后继续阅读。"))
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            HStack {
                Button(words("Locate Manuscript…", "定位书稿…")) { workspace.locateRecent(book) }
                    .buttonStyle(.borderedProminent)
                Button(words("Remove from History", "移除记录")) { workspace.removeRecent(book) }
                    .buttonStyle(.borderless)
            }
        }
    }

    private func heading(_ title: String) -> some View {
        Text(title)
            .font(.largeTitle.weight(.semibold))
            .accessibilityAddTraits(.isHeader)
    }

    @ViewBuilder
    private var firstUseActions: some View {
        Button(words("Try Writing a Book…", "试写一本书…"), action: workspace.createManuscriptFromSample)
            .help(words("Save an editable copy and open the first chapter.", "保存一份可编辑的副本，打开第一章。"))
        Button(ManuscriptLabels.importMarkdown, action: workspace.showMarkdownImport)
            .help(words("Turn a web page, PDF or EPUB into Markdown.", "把网页、PDF 或 EPUB 转成 Markdown。"))
    }

    private func problemView(_ problem: Problem) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            Label(problem.title, systemImage: "exclamationmark.circle")
                .font(.headline)
            Text(problem.recovery)
                .foregroundStyle(.secondary)
            if workspace.canReturnToExportOptions {
                Button(words("Review Export Options…", "检查导出选项…"), action: workspace.resumeExportOptions)
                    .disabled(!workspace.canExport)
            }
            if !problem.details.isEmpty {
                DisclosureGroup(words("Show details", "查看详细信息")) {
                    ScrollView {
                        Text(problem.details)
                            .font(.system(.caption, design: .monospaced))
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .frame(height: 100)
                }
            }
        }
        .fixedSize(horizontal: false, vertical: true)
    }

    private func outputView(_ output: URL) -> some View {
        let collection = workspace.exportedCollection
        let isWebsite = output.hasDirectoryPath && !collection
        let openURL = isWebsite ? output.appendingPathComponent("index.html") : output
        return HStack(spacing: 12) {
            Image(systemName: "checkmark.circle.fill")
                .foregroundStyle(.green)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 4) {
                Text(workspace.exportedDraft ? words("Draft Export Saved", "草稿成品已保存") :
                     collection ? words("Exports Saved", "多格式成品已保存") : isWebsite ? words("Website Saved", "网站已保存") : words("Copy Saved", "成品已保存"))
                    .font(.headline)
                Text(output.lastPathComponent)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .help(output.path)
            }
            Spacer()
            Button(collection ? words("Open Folder", "打开成品文件夹") : isWebsite ? words("Preview Website", "预览网站") : words("Open Copy", "打开成品")) {
                if !NSWorkspace.shared.open(openURL) {
                    NSWorkspace.shared.activateFileViewerSelecting([output])
                }
            }
            .buttonStyle(.borderedProminent)
            Button(words("Show in Finder", "在访达中显示")) {
                NSWorkspace.shared.activateFileViewerSelecting([output])
            }
            Button(action: workspace.dismissNotice) {
                Image(systemName: "xmark")
            }
            .buttonStyle(.borderless)
            .accessibilityLabel(words("Dismiss", "关闭提示"))
        }
    }

}

private struct DesktopUpdateBanner: View {
    @ObservedObject var updates: DesktopUpdates

    var body: some View {
        if let notice = updates.notice {
            HStack(spacing: 10) {
                switch notice {
                case .checking:
                    ProgressView().controlSize(.small).accessibilityHidden(true)
                    Text(words("Checking for Updates…", "正在检查更新…"))
                case .current:
                    Text(words("mdPress is up to date.", "mdPress 已是最新版本。"))
                case .unavailable:
                    Text(words("Couldn’t check for updates. Try again later.", "无法检查更新，请稍后重试。"))
                case let .available(version):
                    if updates.canInstallUpdates {
                        Text(words("mdPress \(version) is available", "mdPress \(version) 已发布"))
                            .fontWeight(.semibold)
                        Button(words("Update and Restart", "更新并重启"), action: install)
                    } else if !updates.installsWithHomebrew {
                        VStack(alignment: .leading, spacing: 3) {
                            Text(words("mdPress \(version) is available", "mdPress \(version) 已发布"))
                                .fontWeight(.semibold)
                            Text(words("Download the new Mac ZIP and replace this copy of mdPress with it.",
                                       "下载新的 Mac ZIP，用它替换当前的 mdPress。"))
                                .font(.caption)
                                .foregroundStyle(.secondary)
                        }
                        Button(words("Download…", "下载…")) { NSWorkspace.shared.open(DesktopUpdates.releasesURL) }
                    } else {
                        VStack(alignment: .leading, spacing: 3) {
                            Text(words("mdPress \(version) is available", "mdPress \(version) 已发布"))
                                .fontWeight(.semibold)
                            Text(words("Save and quit mdPress, then run the upgrade command in Terminal.",
                                       "保存并退出 mdPress，然后在终端运行升级命令。"))
                                .font(.caption)
                                .foregroundStyle(.secondary)
                            DesktopUpdateCommandRow()
                        }
                    }
                case .installing:
                    ProgressView().controlSize(.small).accessibilityHidden(true)
                    Text(words("Updating mdPress…", "正在更新 mdPress…"))
                case .installFailed:
                    if updates.installsWithHomebrew {
                        VStack(alignment: .leading, spacing: 3) {
                            Text(words("Couldn’t update mdPress. Quit mdPress, then run this command in Terminal:", "未能更新 mdPress。请退出 mdPress，然后在终端运行这条命令："))
                            DesktopUpdateCommandRow()
                        }
                    } else {
                        VStack(alignment: .leading, spacing: 3) {
                            Text(words("Couldn’t update mdPress.", "未能更新 mdPress。"))
                            Text(words("Try again, or download the new Mac ZIP and replace this copy of mdPress with it.",
                                       "请重试，或下载新的 Mac ZIP，用它替换当前的 mdPress。"))
                                .font(.caption)
                                .foregroundStyle(.secondary)
                        }
                        Button(words("Download…", "下载…")) { NSWorkspace.shared.open(DesktopUpdates.releasesURL) }
                    }
                    Button(words("Retry", "重试"), action: install)
                case .ready where updates.isRestarting, .restartFailed where updates.isRestarting:
                    ProgressView().controlSize(.small).accessibilityHidden(true)
                    Text(words("Restarting mdPress…", "正在重启 mdPress…"))
                case let .ready(update):
                    Text(words("mdPress \(update.version) is installed.", "mdPress \(update.version) 已安装。"))
                    Button(words("Restart", "重启"), action: restart)
                case .restartFailed:
                    Text(words("Update installed. Couldn’t restart mdPress.", "新版本已安装，但未能重启 mdPress。"))
                    Button(words("Retry Restart", "重试重启"), action: restart)
                }
                if notice != .checking && !notice.holdsInstallation {
                    Button(action: updates.dismissNotice) {
                        Image(systemName: "xmark")
                            .font(.caption.weight(.semibold))
                            .foregroundStyle(.secondary)
                    }
                    .buttonStyle(.borderless)
                    .accessibilityLabel(words("Dismiss Update Notice", "关闭更新提示"))
                }
            }
            .font(.callout)
            .controlSize(.small)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .modifier(HuggingWidth(limit: 400))
            .background(.regularMaterial, in: RoundedRectangle(cornerRadius: ReaderLook.cornerLarge, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: ReaderLook.cornerLarge, style: .continuous).strokeBorder(Color(nsColor: .separatorColor), lineWidth: 0.5))
            .shadow(color: .black.opacity(0.12), radius: 8, y: 2)
            .padding(14)
            .transition(.opacity.combined(with: .move(edge: .bottom)))
        }
    }

    private func install() { updates.installAndRestart { NSApp.terminate(nil) } }
    private func restart() { updates.restart { NSApp.terminate(nil) } }
}

/// Offers its content at most `limit` points and takes only the width the content uses, so a short
/// notice stays a small card while a long one wraps instead of stretching across the window.
private struct HuggingWidth: ViewModifier {
    let limit: CGFloat
    func body(content: Content) -> some View { HuggingWidthLayout(limit: limit) { content } }
}

private struct HuggingWidthLayout: Layout {
    let limit: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let child = subviews.first else { return .zero }
        return child.sizeThatFits(capped(proposal))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, proposal: ProposedViewSize(bounds.size))
    }

    private func capped(_ proposal: ProposedViewSize) -> ProposedViewSize {
        ProposedViewSize(width: min(proposal.width ?? limit, limit), height: proposal.height)
    }
}

private struct DesktopUpdateCommandRow: View {
    @StateObject private var copy = DesktopUpdateCommandCopy()

    var body: some View {
        HStack(spacing: 6) {
            Text(HomebrewDesktopUpdate.command)
                .font(.caption.monospaced())
                .textSelection(.enabled)
            Button {
                copy.copy { command in
                    let pasteboard = NSPasteboard.general
                    pasteboard.clearContents()
                    return pasteboard.setString(command, forType: .string)
                }
            } label: {
                Image(systemName: copy.feedback == .copied ? "checkmark" : "doc.on.doc")
                    .font(.caption)
                    .frame(width: 22, height: 22)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.borderless)
            .foregroundStyle(.secondary)
            .accessibilityLabel(words("Copy upgrade command", "复制升级命令"))
            .accessibilityValue(feedbackText ?? "")
            .help(words("Copy upgrade command", "复制升级命令"))
            if let feedbackText {
                Text(feedbackText)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .accessibilityHidden(true)
            }
        }
    }

    private var feedbackText: String? {
        switch copy.feedback {
        case .copied: words("Copied", "已复制")
        case .failed: words("Copy failed", "复制失败")
        case nil: nil
        }
    }
}

private struct ReaderCommands: Commands {
    let lifecycle: ApplicationDelegate
    let updates: DesktopUpdates

    private var workspace: Workspace { lifecycle.workspace(menuState?.workspaceID) ?? lifecycle.inactiveWorkspace }
    @Environment(\.openWindow) private var openWindow
    @FocusedValue(\.readerMenuState) private var menuState
    @AppStorage(ReaderAppearance.preference) private var appearance: ReaderAppearance = .system
    @AppStorage(ReaderPageLayout.twoPagesPreference) private var twoPages = false
    @AppStorage(ReaderPageLayout.lineNumbersPreference) private var numbersLines = false
    @AppStorage("readerZoom") private var readerZoom = ReadingZoom.normal
    @AppStorage("markdownEditorZoom") private var editorZoom = ReadingZoom.normal
    @AppStorage("markdownReadableWidth") private var limitsLineLength = true
    private var canZoom: Bool { menuState?.hasMarkdownEditor == true || menuState?.canUseReader == true }
    private var zoom: Double {
        get { menuState?.hasMarkdownEditor == true ? editorZoom : readerZoom }
        nonmutating set {
            if menuState?.hasMarkdownEditor == true { editorZoom = newValue }
            else { readerZoom = newValue }
        }
    }
    @AppStorage(MarkdownDraft.lineNumbersPreference) private var showsLineNumbers = false
    @AppStorage(MarkdownDraft.vimModePreference) private var usesVim = false
    @AppStorage("defaultExportFormat") private var defaultExportFormat: BookFormat = .html

    private var findTitle: String {
        if menuState?.canFindInPDF == true { return words("Find in PDF…", "在 PDF 中查找…") }
        if menuState?.canFindInMarkdown == true || menuState?.canFindInStandalone == true || menuState?.canUseEPUBReader == true {
            return words("Find in Document…", "在文档中查找…")
        }
        if menuState?.showsShelf == true { return words("Search the Shelf…", "搜索书架…") }
        return words("Find in Book…", "搜索全书…")
    }

    private var canNavigateFindResults: Bool {
        menuState?.canFindInMarkdown == true || menuState?.canFindInPDF == true
    }

    var body: some Commands {
        CommandGroup(after: .appInfo) {
            if updates.installedVersion != nil {
                Button(words("Check for Updates…", "检查更新…")) {
                    if lifecycle.currentWorkspace == nil {
                        openWindow(id: "book", value: ReaderWindowLaunch(parentWindowNumber: nil))
                    }
                    updates.checkManually()
                }
            }
        }
        CommandGroup(replacing: .newItem) {
            // Works with every window closed, as in other editors.
            Button(ReaderShortcut.newFile.title) {
                if lifecycle.currentWorkspace == nil {
                    openWindow(id: "book", value: ReaderWindowLaunch(parentWindowNumber: nil, opensDraft: true))
                } else {
                    lifecycle.newMarkdownDraft()
                }
            }
            .keyboardShortcut(ReaderShortcut.newFile.key)
            .disabled(menuState?.canChooseBook == false)

            Button(words("Open…", "打开…")) { workspace.chooseManuscript() }
                .keyboardShortcut(ReaderShortcut.open.key)
                .disabled(menuState?.canChooseBook != true)

            Button(words("Open in New Window…", "在新窗口中打开…")) {
                workspace.chooseDocument(inNewWindow: true)
            }
            .disabled(menuState?.canChooseBook != true)

            Button(words("Quick Open…", "快速打开…")) { workspace.showQuickOpen() }
                .keyboardShortcut(ReaderShortcut.quickOpen.key, modifiers: ReaderShortcut.quickOpen.modifiers)
                .disabled(menuState?.canShowQuickOpen != true)

            Button(words("New Tab", "新建标签页")) { lifecycle.newWindowForTab(nil) }
                .keyboardShortcut(ReaderShortcut.newTab.key)
                .disabled(menuState?.canChooseBook != true)

            Button(words("Close Document Tab", "关闭文档标签")) {
                if menuState == nil || !workspace.closeActivePage() { NSApp.keyWindow?.performClose(nil) }
            }
            .keyboardShortcut("w")

            Button(words("Duplicate Tab", "复制标签页")) { lifecycle.duplicateTab(for: workspace) }
                .disabled(menuState?.canDuplicate != true)

            Button(words("Reload", "重新载入"), action: workspace.reloadManuscript)
                .keyboardShortcut("r")
                .disabled(menuState?.canReloadManuscript != true)

            if let recentBooks = menuState?.recentBooks, !recentBooks.isEmpty {
                Menu(words("Open Recent", "最近打开")) {
                    ForEach(recentBooks) { book in
                        Button(book.reopenLabel(among: recentBooks)) {
                            workspace.openRecent(book)
                        }
                    }
                    Divider()
                    Button(words("Clear Reading History…", "清空阅读记录…")) { workspace.confirmingClearHistory = true }
                }
                .disabled(menuState?.canChooseBook != true)
            } else {
                Menu(words("Open Recent", "最近打开")) {
                    Text(words("No Recent Books", "没有最近打开的书稿"))
                }
                .disabled(true)
            }

            Button(words("Open Sample Book", "打开示例书")) { workspace.useSample() }
                .disabled(menuState?.canChooseBook != true)
            Button(words("New Blank Manuscript…", "新建空白书稿…"), action: workspace.createManuscript)
                .keyboardShortcut("n", modifiers: [.command, .shift])
                .disabled(menuState?.canChooseBook != true)
            Button(ManuscriptLabels.createFromSample, action: workspace.createManuscriptFromSample)
                .disabled(menuState?.canChooseBook != true)
            Divider()
            Button(words("Save", "保存"), action: workspace.saveCurrentMarkdown)
                .keyboardShortcut(ReaderShortcut.save.key)
                .disabled(menuState?.canSaveCurrentMarkdown != true)
            Button(words("Save All Chapters", "保存全部章节"), action: workspace.saveAllMarkdown)
                .keyboardShortcut("s", modifiers: [.command, .option])
                .disabled(menuState?.canSaveAllMarkdown != true)
            Button(words("Version History…", "历史版本…"), action: workspace.showVersionHistory)
                .disabled(menuState?.canShowVersionHistory != true)
            Button(words("Undo Last Batch Edit…", "撤销上次批量修改…"), action: workspace.reviewLastBatch)
                .disabled(menuState?.canCheckPublication != true || !LocalHistory.isEnabled)
        }

        CommandGroup(after: .importExport) {
            Button(ManuscriptLabels.importMarkdown, action: workspace.showMarkdownImport)
                .disabled(menuState?.canChooseBook != true)
            Button(words("Export…", "导出…")) { workspace.chooseExportFormat(defaultExportFormat) }
                .keyboardShortcut("e", modifiers: [.command, .shift])
                .disabled(menuState?.canExport != true)
            if menuState?.isSampleBook == true {
                Button(words("Export Sample Book as HTML", "导出整本样书为网页")) {
                    workspace.chooseExportFormat(.html, wholeSample: true)
                }.disabled(menuState?.canExport != true)
            }
            Menu(words("Publishing", "发布")) {
                Button(words("Publish Check…", "发布检查…")) { workspace.showPublishTool(.check) }
                    .disabled(menuState?.canCheckPublication != true)
                Button(words("Publish with GitHub Pages…", "通过 GitHub Pages 发布…")) { workspace.showPublishTool(.pages) }
                    .disabled(menuState?.canSetUpPages != true)
                Button(words("Share on Local Network…", "局域网阅读分享…")) { workspace.showPublishTool(.localShare) }
                    .disabled(menuState?.canOpenLocalBookShare != true)
            }
            .disabled(menuState?.canCheckPublication != true && menuState?.canSetUpPages != true &&
                      menuState?.canOpenLocalBookShare != true)
            Menu(words("Organize", "整理")) {
                Button(words("Organize Project…", "整理项目…")) { workspace.showPublishTool(.organize) }
                    .disabled(menuState?.canOrganizeProject != true)
                Button(words("Organize Notes…", "整理笔记…"), action: workspace.showNotesOrganizer)
                    .disabled(menuState?.canOrganizeNotes != true)
                Divider()
                Button(words("Suggest Links…", "建议添加链接…"), action: workspace.suggestLinks)
                    .disabled(menuState?.canSuggestLinks != true)
                Button(words("Check Book…", "检查全书…"), action: workspace.checkBook)
                    .disabled(menuState?.canSuggestLinks != true)
            }
            .disabled(menuState?.canOrganizeProject != true && menuState?.canOrganizeNotes != true &&
                      menuState?.canSuggestLinks != true)
        }

        CommandGroup(replacing: .printItem) {
            Button(words("Page Setup…", "页面设置…")) { NSApp.runPageLayout(nil) }
                .keyboardShortcut("p", modifiers: [.command, .shift])

            Button(words("Print…", "打印…")) {
                if !ReaderPrinting.printDocument(in: NSApp.keyWindow) { NSSound.beep() }
            }
            .keyboardShortcut(ReaderShortcut.print.key)
            .disabled(menuState?.canPrint != true)
        }

        CommandGroup(after: .pasteboard) {
            Button(words("Insert Cross-Reference…", "插入交叉引用…"), action: workspace.showBookReferences)
                .keyboardShortcut("k", modifiers: [.command, .shift])
                .disabled(menuState?.canInsertBookReference != true)

            Button(findTitle, action: workspace.findInDocument)
                .keyboardShortcut(ReaderShortcut.find.key)
                .disabled(menuState?.canFind != true)

            Button(words("Find Next", "查找下一处")) {
                if workspace.canFindInMarkdown { workspace.findInMarkdown(.nextMatch) }
                else { workspace.pdfSearch?.move(by: 1) }
            }
                .keyboardShortcut("g")
                .disabled(!canNavigateFindResults)
            Button(words("Find Previous", "查找上一处")) {
                if workspace.canFindInMarkdown { workspace.findInMarkdown(.previousMatch) }
                else { workspace.pdfSearch?.move(by: -1) }
            }
                .keyboardShortcut("g", modifiers: [.command, .shift])
                .disabled(!canNavigateFindResults)

            Button(words("Highlight Selected Passage", "高亮所选段落")) { workspace.annotateSelection(addNote: false) }
                .disabled(menuState?.canUseBookmarks != true)
            Button(words("Add Note to Selection…", "为选中文字写笔记…")) { workspace.annotateSelection(addNote: true) }
                .disabled(menuState?.canUseBookmarks != true)
            Button(words("Look Up Selection", "查询所选文字")) { workspace.performSelectionAction(.lookUp) }
                .keyboardShortcut("d", modifiers: [.command, .control])
                .disabled(menuState?.hasReaderTextSelection != true)
            if ReaderSelectionMenu.canTranslate {
                Button(words("Translate Selection", "翻译所选文字")) { workspace.performSelectionAction(.translate) }
                    .disabled(menuState?.hasReaderTextSelection != true)
            }
            Button(words("Ask About Selection…", "就所选文字提问…")) { workspace.performSelectionAction(.ask) }
                .disabled(menuState?.hasReaderTextSelection != true)
        }

        CommandMenu(words("Go", "前往")) {
            // ⌘[ and ⌘] go back and forward, and with ⇧ move between tabs,
            // as in Safari and Xcode. Back first returns from a jump such as
            // a Section Relations link, then steps back through pages.
            Button(words("Back", "后退"), action: workspace.goBack)
                .keyboardShortcut("[")
                .disabled(menuState?.canToggleSidebar != true && menuState?.canReturnToReadingPosition != true)

            Button(words("Forward", "前进"), action: workspace.goForwardInPages)
                .keyboardShortcut("]")
                .disabled(menuState?.canToggleSidebar != true)

            Button(words("Return to Book", "返回图书")) { workspace.showProjectBook() }
                .disabled(menuState?.canShowProjectBook != true)

            Button(words("Back to Shelf", "返回书架"), action: workspace.returnToShelf)
                .keyboardShortcut("b", modifiers: [.command, .shift])
                .disabled(menuState?.canReturnToShelf != true)

            Divider()

            Button(ReaderShortcut.previousChapter.title) { workspace.turnChapter(-1) }
                .keyboardShortcut(ReaderShortcut.previousChapter.key, modifiers: ReaderShortcut.previousChapter.modifiers)
                .disabled(menuState?.canTurnChapters != true)

            Button(ReaderShortcut.nextChapter.title) { workspace.turnChapter(1) }
                .keyboardShortcut(ReaderShortcut.nextChapter.key, modifiers: ReaderShortcut.nextChapter.modifiers)
                .disabled(menuState?.canTurnChapters != true)

            Divider()

            Button(words("Previous Document Tab", "上一个文档标签")) { workspace.showAdjacentPage(-1) }
                .keyboardShortcut("[", modifiers: [.command, .shift])
                .disabled(menuState?.canToggleSidebar != true)

            Button(words("Next Document Tab", "下一个文档标签")) { workspace.showAdjacentPage(1) }
                .keyboardShortcut("]", modifiers: [.command, .shift])
                .disabled(menuState?.canToggleSidebar != true)

            Button(words("Reopen Closed Document Tab", "重新打开关闭的文档标签"), action: workspace.reopenClosedPage)
                .keyboardShortcut("t", modifiers: [.command, .shift])
                .disabled(menuState?.canToggleSidebar != true)

            Divider()

            Button(words("Add Bookmark", "添加书签")) { workspace.addBookmark() }
                .keyboardShortcut("d")
                .disabled(menuState?.canUseBookmarks != true)
        }

        CommandMenu("Markdown") {
            ForEach(MarkdownFormat.allCases) { command in
                if command == .h1 || command == .list { Divider() }
                Button(command.title) { workspace.markdownActions?.format(command.rawValue) }
                    .keyboardShortcut(command.shortcut)
                    .disabled(menuState?.hasMarkdownEditor != true)
            }
        }

        CommandGroup(after: .sidebar) {
            Button(menuState?.sidebarVisible == true ? words("Hide Sidebar", "隐藏侧栏") :
                   words("Show Sidebar", "显示侧栏"), action: workspace.toggleSidebar)
                .keyboardShortcut("s", modifiers: [.command, .control])
                .disabled(menuState?.canToggleSidebar != true)

            Button(menuState?.showsFileSidebar == true ? words("Hide Project Sidebar", "隐藏项目侧栏") :
                   words("Show Project Sidebar", "显示项目侧栏"), action: workspace.toggleProjectSidebar)
                .disabled(menuState?.canToggleProjectSidebar != true)

            Button(words("Table of Contents", "图书目录"), action: workspace.toggleBookContents)
                .disabled(menuState?.hasBookView != true && menuState?.canUseEPUBContents != true)

            if menuState?.showsShelf == true {
                Button(words("Show as Folder", "以文件夹显示"), action: workspace.showAsFolder)
                    .disabled(menuState?.canChooseBook != true)
            } else {
                Button(words("Show as Shelf", "以书架显示"), action: workspace.showAsShelf)
                    .disabled(menuState?.canShowAsShelf != true)
            }

            Divider()

            Button(menuState?.sourceReturnsToBook == true ? words("Return to Book", "返回图书") : menuState?.showsMarkdownSource == true
                   ? words("Open Live Preview", "打开实时预览") : words("Show Markdown Source", "显示 Markdown 源码")) {
                workspace.toggleMarkdownMode()
            }
                .keyboardShortcut(ReaderShortcut.markdownMode.key)
                .disabled(menuState?.canToggleMarkdownMode != true)

            Menu(words("Editor", "编辑器")) {
                Toggle(words("Readable Line Width", "舒适行宽"), isOn: $limitsLineLength)
                Toggle(words("Show Line Numbers in Source", "显示源码行号"), isOn: $showsLineNumbers)
                Toggle(words("Vim Mode", "Vim 模式"), isOn: $usesVim)
            }

            Divider()

            Button(menuState?.showsBookAssistant == true ? words("Hide Book Assistant", "隐藏读书助手")
                   : words("Show Book Assistant", "显示读书助手"), action: workspace.toggleBookAssistant)
                .keyboardShortcut("j")
                .disabled(menuState?.canUseReader != true)

            Button(menuState?.showsSectionRelations == true ? words("Hide Section Relations", "隐藏本节关系")
                   : words("Show Section Relations", "显示本节关系"), action: workspace.toggleSectionRelations)
                .disabled(menuState?.canUseReader != true)

            Button(menuState?.showsKnowledgeMap == true ? words("Close Graph", "关闭图谱") :
                   words("Show Graph", "显示图谱"), action: workspace.showKnowledgeMap)
                .keyboardShortcut("g", modifiers: [.command, .option])
                .disabled(menuState?.canShowKnowledgeMap != true && menuState?.showsKnowledgeMap != true)

            Button(menuState?.showsBookmarks == true ? words("Hide Bookmarks", "隐藏书签") : words("Show Bookmarks", "显示书签")) {
                workspace.toggleBookmarks()
            }
            .disabled(menuState?.canUseReader != true)

            Button(menuState?.showsReaderNotes == true ? words("Hide Reading Notes", "隐藏阅读笔记")
                   : words("Show Reading Notes", "显示阅读笔记"), action: workspace.toggleReaderNotes)
                .disabled(menuState?.canUseReader != true)

            Divider()

            Button(words("Zoom In", "放大")) {
                if let larger = ReadingZoom.levels.first(where: { $0 > zoom }) { zoom = larger }
            }
            .keyboardShortcut("+")
            .disabled(!canZoom || zoom >= ReadingZoom.maximum)

            Button(words("Zoom Out", "缩小")) {
                if let smaller = ReadingZoom.levels.last(where: { $0 < zoom }) { zoom = smaller }
            }
            .keyboardShortcut("-")
            .disabled(!canZoom || zoom <= ReadingZoom.minimum)

            Button(words("Actual Size", "实际大小")) { zoom = ReadingZoom.normal }
                .keyboardShortcut("0")
                .disabled(!canZoom || zoom == ReadingZoom.normal)

            Divider()

            ReaderTranslationCommands(translation: workspace.translation)

            Divider()

            Toggle(ReaderShortcut.focusReading.title, isOn: Binding(
                get: { menuState?.isFocusReading == true }, set: { _ in lifecycle.toggleFocusReading(in: workspace) }))
                .keyboardShortcut(ReaderShortcut.focusReading.key, modifiers: ReaderShortcut.focusReading.modifiers)
                .disabled(menuState?.canFocusReading != true)
            Toggle(words("Two Pages", "双页阅读"), isOn: $twoPages)
            Toggle(words("Line Numbers in Text", "正文行号"), isOn: $numbersLines)

            Picker(words("Appearance", "外观"), selection: $appearance) {
                ForEach(ReaderAppearance.allCases, id: \.self) { mode in
                    Text(mode.title).tag(mode)
                }
            }
        }

        CommandGroup(replacing: .help) {
            Button(words("Keyboard Shortcuts…", "键盘快捷键…")) { openWindow(id: "shortcuts") }
            Button(words("Export Diagnostics…", "导出诊断信息…")) { openWindow(id: DiagnosticsReportView.windowID) }
            Link(words("mdPress User Guide", "mdPress 使用手册"),
                 destination: URL(string: words(
                    "https://github.com/yeasy/mdPress/tree/main/docs/manual/en",
                    "https://github.com/yeasy/mdPress/tree/main/docs/manual/zh"
                 ))!)
        }
    }
}

private struct ReaderWindowScene: View {
    let launch: ReaderWindowLaunch?
    let lifecycle: ApplicationDelegate
    let updates: DesktopUpdates
    let shortcutHints: ReaderShortcutHints

    @Environment(\.openWindow) private var openWindow
    @StateObject private var workspace = Workspace()
    @State private var windowIdentity: ObjectIdentifier?

    var body: some View {
        ReaderWorkspaceWindow(owner: workspace, split: workspace.split, updates: updates, lifecycle: lifecycle,
                              shortcutHints: shortcutHints, windowIdentity: windowIdentity)
            .background(ReaderWindowTabs(parentWindowNumber: launch?.parentWindowNumber,
                                         title: workspace.windowTitle ?? launch?.source?.lastPathComponent ??
                                             (launch?.opensDraft == true ? UntitledMarkdown.title : words("New Tab", "新标签页")),
                                         tooltip: workspace.documentIdentity?.path ?? launch?.source?.path,
                                         resolveParent: lifecycle.window(number:)) { window in
                Task { @MainActor in
                    windowIdentity = ObjectIdentifier(window)
                    lifecycle.register(window, workspace: workspace, launch: launch, updates: updates) { request in
                        openWindow(id: "book", value: request)
                    }
                }
            }.allowsHitTesting(false))
            .onChange(of: workspace.canChooseBook) { ready in
                if ready { workspace.openPendingProjectFile() }
            }
            .onChange(of: workspace.folder?.snapshot != nil && workspace.folder?.isOpeningBook == false) { ready in
                if ready { workspace.openPendingProjectFile() }
            }
            .onChange(of: workspace.loadedDocumentSource) { _ in lifecycle.rememberActiveDocument(workspace) }
    }
}

#if !MDPRESS_WORKFLOW_TESTS
@main
#endif
struct MDPressApp: App {
    @NSApplicationDelegateAdaptor(ApplicationDelegate.self) private var lifecycle
    @StateObject private var updates = DesktopUpdates(bundle: .main)
    @State private var shortcutHints = ReaderShortcutHints()

    var body: some Scene {
        WindowGroup("mdPress", id: "book", for: ReaderWindowLaunch.self) { $launch in
            ReaderWindowScene(launch: launch, lifecycle: lifecycle, updates: updates, shortcutHints: shortcutHints)
        }
        .defaultSize(width: 1000, height: 720)
        .windowToolbarStyle(.unified(showsTitle: false))
        .commands { ReaderCommands(lifecycle: lifecycle, updates: updates) }

        Window(words("Keyboard Shortcuts", "键盘快捷键"), id: "shortcuts") {
            ReaderShortcutHelp()
        }
        .windowResizability(.contentSize)
        .commandsRemoved()

        Window(words("Diagnostics", "诊断信息"), id: DiagnosticsReportView.windowID) {
            DiagnosticsReportView()
        }
        .commandsRemoved()

        Settings { ReaderSettings(updates: updates) }
    }
}

#if MDPRESS_WORKFLOW_TESTS
/// A window that says it fills the screen without taking the reader's.
private final class FocusTestWindow: NSWindow {
    private(set) var fillsScreen = false
    private(set) var options: NSApplication.PresentationOptions = []
    private(set) var changes = 0
    var pace = Duration.milliseconds(80)
    private var isChanging = false

    override var styleMask: NSWindow.StyleMask {
        get { fillsScreen ? super.styleMask.union(.fullScreen) : super.styleMask }
        set { super.styleMask = newValue }
    }

    override func toggleFullScreen(_ sender: Any?) {
        // macOS does not listen while it moves a window.
        guard !isChanging else { return }
        isChanging = true
        changes += 1
        let center = NotificationCenter.default, fills = !fillsScreen
        center.post(name: fills ? NSWindow.willEnterFullScreenNotification : NSWindow.willExitFullScreenNotification, object: self)
        if fills { options = delegate?.window?(self, willUseFullScreenPresentationOptions: [.fullScreen, .autoHideMenuBar]) ?? [] }
        Task {
            try? await Task.sleep(for: pace)
            isChanging = false
            fillsScreen = fills
            setContentSize(fills ? NSSize(width: 1500, height: 950) : NSSize(width: 1100, height: 720))
            center.post(name: fills ? NSWindow.didEnterFullScreenNotification : NSWindow.didExitFullScreenNotification, object: self)
        }
    }
}

/// Focus reading in a window with everything around the text: what it puts
/// away, the place it keeps, and every way out.
@MainActor
func verifyFocusReading(in scratch: URL) async throws {
    try await Workspace.verifyFocusReading(in: scratch)
}

extension Workspace {
    static func verifyFocusReading(in scratch: URL) async throws {
        let book = scratch.appendingPathComponent("Book", isDirectory: true).resolvingSymlinksInPath()
        try FileManager.default.createDirectory(at: book, withIntermediateDirectories: true)
        try "# One\n\nStart.".write(to: book.appendingPathComponent("one.md"), atomically: true, encoding: .utf8)
        try ("# Two\n\n" + (1...80).map { "Paragraph \($0) goes on for long enough to take another line when the window is narrower than it was before, and shows whether the place is kept.\n\n" }.joined())
            .write(to: book.appendingPathComponent("two.md"), atomically: true, encoding: .utf8)
        try "* [One](one.md)\n* [Two](two.md)\n".write(to: book.appendingPathComponent("SUMMARY.md"), atomically: true, encoding: .utf8)

        // Only a computer of its own gives its screen to a check.
        let hasOwnScreen = ProcessInfo.processInfo.environment["CI"] != nil
        let lifecycle = ApplicationDelegate()
        lifecycle.watchFullScreen()
        let updates = DesktopUpdates(bundle: .main)
        func require(_ condition: Bool, _ message: String) throws {
            if !condition { throw NSError(domain: "mdPress.FocusReading: \(message)", code: 1) }
        }
        func wait(_ label: String, until condition: () async -> Bool) async throws {
            let deadline = ContinuousClock.now + .seconds(30)
            while !(await condition()) {
                try require(ContinuousClock.now < deadline, "timed out waiting for \(label)")
                try await Task.sleep(for: .milliseconds(20))
            }
        }
        func open(in window: NSWindow) async throws -> (Workspace, WKWebView) {
            window.isReleasedWhenClosed = false
            let workspace = Workspace()
            workspace.didCheckLaunch = true
            lifecycle.register(window, workspace: workspace, launch: ReaderWindowLaunch(parentWindowNumber: nil), updates: updates) { _ in }
            window.contentView = NSHostingView(rootView: ReaderWorkspaceWindow(
                owner: workspace, split: workspace.split, updates: updates, lifecycle: lifecycle,
                shortcutHints: ReaderShortcutHints(), windowIdentity: nil))
            window.setContentSize(NSSize(width: 1100, height: 720))
            window.orderBack(nil)
            workspace.openManuscript(book, restoring: ProjectTab(
                root: book, file: nil, state: FolderResumeState(), position: ReadingPosition(chapter: "two.html", chapterTitle: "Two"),
                sourceMode: false, rendered: false), asDuplicate: true)
            try await wait("the book") {
                workspace.canUseReader && workspace.projectSidebarVisible && workspace.folder?.snapshot != nil
                    && workspace.readerActions.webView.map { !$0.isLoading && $0.alphaValue > 0 } == true
            }
            return (workspace, workspace.readerActions.webView!)
        }
        func press(_ window: NSWindow) {
            window.sendEvent(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                                              windowNumber: window.windowNumber, context: nil, characters: "\u{1b}",
                                              charactersIgnoringModifiers: "\u{1b}", isARepeat: false, keyCode: 53)!)
        }
        func run(_ script: String, _ page: WKWebView) async -> Any? {
            try? await page.callAsyncJavaScript(script, arguments: [:], in: nil, contentWorld: .page)
        }
        /// Where the paragraph that was first in view begins now.
        func top(_ page: WKWebView) async throws -> Double {
            let top = await run("""
                window.watched ??= [...document.querySelectorAll('#main-content p')].find(p => p.getBoundingClientRect().top > 20);
                return watched.getBoundingClientRect().top;
                """, page) as? Double
            guard let top else { throw DesktopError.unreadableManuscript }
            return top
        }
        func settle(_ workspace: Workspace, _ on: Bool) async throws {
            try await wait(on ? "focus reading" : "the usual window") {
                (workspace.focusReading != .off) == on && !lifecycle.isChangingFocusReading
            }
        }

        let window = FocusTestWindow(contentRect: NSRect(x: -6000, y: -4000, width: 1100, height: 720),
                                     styleMask: [.titled, .closable, .resizable], backing: .buffered, defer: false)
        window.alphaValue = 0
        window.ignoresMouseEvents = true
        defer { window.contentView = nil; window.close() }
        let (workspace, page) = try await open(in: window)
        func bars() -> CGFloat { window.contentLayoutRect.height - page.frame.height }
        try await wait("the bars") { bars() > 60 }
        _ = await run("window.scrollTo(0, 1500)", page)
        try await Task.sleep(for: .milliseconds(200))
        let before = try await top(page)
        UserDefaults.standard.removeObject(forKey: ReaderFocusReading.hintPreference)

        // In: the text has the window, and the words at the top stay.
        lifecycle.toggleFocusReading(in: workspace)
        try await settle(workspace, true)
        try require(window.changes == 1 && window.fillsScreen, "It fills the screen")
        try require(window.options.contains([.fullScreen, .autoHideToolbar]), "The toolbar comes with the menu bar")
        try require(!workspace.projectSidebarVisible && !workspace.sidebarVisible, "The sidebar is put away")
        try require(abs(bars()) < 1, "No bar is left above or below the text: \(bars())")
        try require(page.convert(page.bounds, to: nil).width == window.frame.width, "The text has the width of the window")
        try require(window.toolbar?.items.contains { $0.itemIdentifier == .leaveFocus } == true, "The toolbar offers a way out")
        var now = try await top(page)
        try require(abs(now - before) < 30, "The place is kept: \(before) \(now)")
        try require(workspace.bookmarkFeedback != nil, "The first time says how to leave")

        print("Place: \(before) before, \(now) in focus reading")

        // Escape is for what the reader opened first.
        window.makeFirstResponder(page)
        _ = await run("getSelection().selectAllChildren([...document.querySelectorAll('#main-content p')].find(p => p.getBoundingClientRect().top > 40))", page)
        try await wait("the selection") { workspace.hasReaderTextSelection }
        press(window)
        try await wait("the selection to go") { await run("return getSelection().isCollapsed", page) as? Bool == true }
        try await Task.sleep(for: .milliseconds(300))
        try require(workspace.focusReading == .inFullScreen, "Escape only clears the selection")

        // The sidebar can be had, and Escape brings everything back.
        workspace.toggleSidebar()
        try await wait("the sidebar") { workspace.projectSidebarVisible && page.frame.width < window.frame.width - 100 }
        workspace.toggleSidebar()
        press(window)
        try await settle(workspace, false)
        try require(window.changes == 2 && !window.fillsScreen, "Escape leaves the full screen too")
        try await wait("the bars again") { bars() > 60 && workspace.projectSidebarVisible }
        now = try await top(page)
        try require(abs(now - before) < 30, "The place is kept on the way back: \(before) \(now)")

        print("Place: \(now) afterwards")

        // Escape works after a change that took a slow computer seconds.
        window.pace = .milliseconds(3300)
        lifecycle.toggleFocusReading(in: workspace)
        try await settle(workspace, true)
        window.pace = .milliseconds(80)
        window.makeFirstResponder(page)
        press(window)
        try await settle(workspace, false)
        try require(!window.fillsScreen && window.changes == 4, "Escape leaves a full screen that was slow to come")

        // The green button ends both.
        workspace.dismissBookmarkFeedback()
        lifecycle.toggleFocusReading(in: workspace)
        try await settle(workspace, true)
        try require(workspace.bookmarkFeedback == nil, "The hint is given once")
        window.toggleFullScreen(nil)
        try await settle(workspace, false)
        try require(!window.fillsScreen && window.changes == 6 && workspace.projectSidebarVisible, "Leaving the full screen ends focus reading")

        // A window that filled the screen before still does afterwards.
        window.toggleFullScreen(nil)
        try await wait("the full screen") { window.fillsScreen }
        lifecycle.toggleFocusReading(in: workspace)
        try await settle(workspace, true)
        try require(workspace.focusReading == .alreadyInFullScreen && window.changes == 7, "The full screen stays as it is")
        try await wait("the toolbar to go") { window.toolbar == nil }
        window.makeFirstResponder(page)
        press(window)
        try await settle(workspace, false)
        try require(window.fillsScreen && window.changes == 7, "Only focus reading ends")
        try await wait("the toolbar") { window.toolbar != nil }
        window.toggleFullScreen(nil)
        try await wait("the usual window") { !window.fillsScreen }

        // A tab opened meanwhile is read the same way, also as Markdown source.
        lifecycle.toggleFocusReading(in: workspace)
        try await settle(workspace, true)
        let tab = FocusTestWindow(contentRect: window.frame, styleMask: [.titled, .closable, .resizable], backing: .buffered, defer: false)
        tab.isReleasedWhenClosed = false
        tab.alphaValue = 0
        tab.ignoresMouseEvents = true
        defer { tab.contentView = nil; tab.close() }
        window.addTabbedWindow(tab, ordered: .above)
        let draft = Workspace()
        lifecycle.register(tab, workspace: draft, launch: ReaderWindowLaunch(parentWindowNumber: nil, opensDraft: true), updates: updates) { _ in }
        tab.contentView = NSHostingView(rootView: ReaderWorkspaceWindow(
            owner: draft, split: draft.split, updates: updates, lifecycle: lifecycle,
            shortcutHints: ReaderShortcutHints(), windowIdentity: nil))
        try require(draft.focusReading == .inFullScreen, "A new tab joins focus reading")
        try await wait("the editor") { tab.firstResponder is NSTextView }
        let editor = (tab.firstResponder as! NSTextView).enclosingScrollView!
        try await wait("the editor without its status bar") { abs(tab.contentLayoutRect.height - editor.frame.height) < 1 }
        press(tab)
        try await settle(workspace, false)
        try require(draft.focusReading == .off && workspace.projectSidebarVisible, "Escape in the editor ends it for every tab")
        draft.clearWorkspace()
        workspace.clearWorkspace()

        // An EPUB and a PDF have bars of their own.
        for format in ["epub", "pdf"] {
            let file = scratch.appendingPathComponent("Book." + format)
            if format == "epub" {
                let build = Process()
                build.executableURL = engineURL
                build.arguments = ["build", book.path, "--format", "epub", "--output", file.path]
                build.standardOutput = FileHandle.nullDevice
                build.standardError = FileHandle.nullDevice
                try build.run()
                build.waitUntilExit()
            } else {
                var box = CGRect(x: 0, y: 0, width: 400, height: 600)
                let paper = CGContext(file as CFURL, mediaBox: &box, nil)!
                for _ in 0..<3 { paper.beginPDFPage(nil); paper.endPDFPage() }
                paper.closePDF()
            }
            workspace.openInCurrentTab(ReaderSelection(file)!)
            var reader: NSView?
            try await wait("the \(format)") {
                reader = window.contentView.flatMap { ReaderSplitPosition.readerViews(in: $0).first }
                return (workspace.epub != nil || workspace.standalone != nil) && (reader as? WKWebView)?.isLoading != true && reader != nil
            }
            lifecycle.toggleFocusReading(in: workspace)
            try await settle(workspace, true)
            try await wait("the \(format) alone") {
                reader.map { abs(window.contentLayoutRect.height - $0.frame.height) < 1 && $0.frame.width == window.frame.width } == true
            }
            window.makeFirstResponder(reader)
            press(window)
            try await settle(workspace, false)
            try require(format != "epub" || workspace.epubActions.contentsVisible, "The contents of the EPUB are back")
            workspace.clearWorkspace()
        }

        guard hasOwnScreen else { return }
        NSApp.setActivationPolicy(.regular)
        let real = NSWindow(contentRect: NSRect(x: 40, y: 40, width: 1100, height: 720),
                            styleMask: [.titled, .closable, .resizable, .miniaturizable], backing: .buffered, defer: false)
        real.collectionBehavior.insert(.fullScreenPrimary)
        defer { real.contentView = nil; real.close() }
        let (reading, text) = try await open(in: real)
        NSApp.activate(ignoringOtherApps: true)
        real.makeKeyAndOrderFront(nil)
        lifecycle.toggleFocusReading(in: reading)
        try await settle(reading, true)
        let screen = real.screen?.frame.size ?? .zero, area = text.convert(text.bounds, to: nil).size
        print("Full screen: \(real.styleMask.contains(.fullScreen)), screen \(screen), text \(area)")
        try require(real.styleMask.contains(.fullScreen), "macOS gives the window its full screen")
        try require(area.width == screen.width && screen.height - area.height < 45, "The text fills the screen")
        real.makeFirstResponder(text)
        press(real)
        try await settle(reading, false)
        try require(!real.styleMask.contains(.fullScreen) && reading.projectSidebarVisible,
                    "Escape brings the window back: full screen \(real.styleMask.contains(.fullScreen)), sidebar \(reading.projectSidebarVisible)")
        reading.clearWorkspace()
    }
}

@MainActor
func verifyFirstExport(in root: URL) async throws {
    try await Workspace.verifyFirstExport(in: root)
}

extension Workspace {
    static func verifyFirstExport(in root: URL) async throws {
        let workspace = Workspace()
        defer { workspace.clearWorkspace() }
        try await workspace.loadManuscript(root, selecting: "preface.md", editing: true, asDuplicate: true)
        let deadline = ContinuousClock.now + .seconds(12)
        while workspace.selectedMarkdownFile == nil || !workspace.canExport {
            guard ContinuousClock.now < deadline else { throw DesktopError.unreadableManuscript }
            try await Task.sleep(for: .milliseconds(10))
        }
        workspace.chooseExportFormat(.html)
        precondition(workspace.isSampleBook && workspace.exportOptions.scope == .book && workspace.selectedExportFile == nil)
        await workspace.checkExport(workspace.exportCheckSelection)
        precondition(workspace.exportPlan?.chapters.count == 4 && workspace.mayContinueExport, workspace.exportCheckError ?? "sample plan")
        precondition(workspace.exportInventoryState == .current)
        workspace.exportOptions.formats = [.pdf]
        precondition(workspace.exportInventoryState == .updating && workspace.checkedPlan == nil)
        workspace.recheckExport()
        precondition(workspace.exportPlan != nil && !workspace.mayContinueExport)
        workspace.exportOptions.formats = [.html]
        workspace.exportOptions.scope = .manuscript
        precondition(!workspace.mayContinueExport)
        await workspace.checkExport(workspace.exportCheckSelection)
        precondition(workspace.exportPlan?.chapters.map(\.file) == ["preface.md"] && workspace.mayContinueExport)
        workspace.choosingFormat = false
        let key = "desktopExportRecipes"
        let saved = UserDefaults.standard.dictionary(forKey: key)
        defer { UserDefaults.standard.set(saved, forKey: key) }
        DesktopExportRecipe(scope: .manuscript, formats: ["epub"], directory: root, byline: "").save(for: root)
        workspace.chooseExportFormat(.html, wholeSample: true)
        precondition(workspace.exportOptions.formats == [.html] && workspace.exportOptions.scope == .book)
        precondition(workspace.exportOptions.choices.byline == .anonymous && workspace.rememberExportByline)
        workspace.choosingFormat = false
    }
}

@MainActor
func verifyRenderedChapterHistory(in scratch: URL) async throws {
    try await Workspace.verifyRenderedChapterHistory(in: scratch)
}

extension Workspace {
    /// Read two long generated chapters in a real WebKit pane and traverse its document history.
    static func verifyRenderedChapterHistory(in scratch: URL) async throws {
        _ = NSApplication.shared
        let preview = scratch.appendingPathComponent("rendered", isDirectory: true)
        try FileManager.default.createDirectory(at: preview, withIntermediateDirectories: true)
        for (page, other) in [("index", "second"), ("second", "index")] {
            let paragraphs = (1...80).map { "<p>Reading paragraph \($0)</p>" }.joined()
            let html = """
            <!doctype html><meta charset="utf-8"><title>\(page)</title>
            <main id="main-content"><article data-reader-chapter="\(page).html" data-reader-title="\(page)">
            <h1 id="start">\(page)</h1>\(paragraphs)
            <a id="chapter-footer" href="\(other).html">Continue</a></article></main>
            """
            try html.write(to: preview.appendingPathComponent(page + ".html"), atomically: true, encoding: .utf8)
        }

        let workspace = Workspace()
        workspace.manuscript = scratch
        workspace.preview = preview.resolvingSymlinksInPath()
        let outline = FolderWorkspaceView.OutlinePreferences(
            isOpen: .constant(false), rightOffset: .constant(0), topOffset: .constant(0),
            width: .constant(0), height: .constant(0))
        let host = NSHostingView(rootView: WorkspaceView(workspace: workspace, outline: outline))
        let window = NSWindow(contentRect: CGRect(x: -4000, y: -4000, width: 800, height: 560),
                              styleMask: .borderless, backing: .buffered, defer: false)
        window.alphaValue = 0
        window.ignoresMouseEvents = true
        window.isReleasedWhenClosed = false
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        defer { window.contentView = nil; window.close() }

        func wait(_ label: String, until condition: () async -> Bool) async throws {
            let deadline = ContinuousClock.now + .seconds(6)
            while !(await condition()) {
                guard ContinuousClock.now < deadline else {
                    throw NSError(domain: "mdPress.NativeReaderHistory.\(label)", code: 1)
                }
                try await Task.sleep(for: .milliseconds(20))
            }
        }
        func scroll(to fraction: Double) async throws {
            let view = workspace.readerActions.webView!
            _ = try await view.evaluateJavaScript(
                "window.scrollTo(0, (document.scrollingElement.scrollHeight - window.innerHeight) * \(fraction))")
            try await wait("checkpoint") {
                (workspace.latestReadingPosition?.fraction).map { abs($0 - fraction) < 0.03 } == true
            }
        }
        try await wait("first chapter") {
            workspace.readerActions.webView?.isLoading == false && workspace.latestReadingPosition?.chapter == "index.html"
                && workspace.pageTabs.activeID == "index.html"
        }
        try await scroll(to: 0.85)
        _ = try await workspace.readerActions.webView!.evaluateJavaScript("document.querySelector('#chapter-footer').click()")
        try await wait("footer to second chapter") {
            workspace.latestReadingPosition?.chapter == "second.html" && workspace.pageHistory.canGoBack
        }
        try await scroll(to: 0.55)
        // Going on before the window has told of the page it shows leaves the
        // history as it is.
        let first = ReaderPage(id: "index.html", title: "index"), second = ReaderPage(id: "second.html", title: "second")
        let late = ReaderPageHistory()
        late.record(first, in: scratch)
        late.record(second, in: scratch)
        _ = late.back()
        late.record(second, in: scratch)
        precondition(late.canGoForward && !late.canGoBack, "A late word of the page left must not cut off Forward")
        late.record(first, in: scratch)
        late.record(second, in: scratch)
        precondition(late.canGoBack && !late.canGoForward, "A page opened after arriving is recorded")

        workspace.goBack()
        try await wait("Back restores first scroll") {
            workspace.latestReadingPosition?.chapter == "index.html"
                && (workspace.latestReadingPosition?.fraction ?? 0) > 0.8
                && workspace.pageHistory.canGoForward && !workspace.bookmarkInProgress
        }
        workspace.goForwardInPages()
        try await wait("Forward restores second scroll") {
            workspace.latestReadingPosition?.chapter == "second.html"
                && (workspace.latestReadingPosition?.fraction ?? 0) > 0.5 && !workspace.bookmarkInProgress
        }
        workspace.goBack()
        try await wait("History replay leaves bookmark return alone") {
            workspace.latestReadingPosition?.chapter == "index.html"
                && (workspace.latestReadingPosition?.fraction ?? 0) > 0.8
                && workspace.pageHistory.canGoForward && !workspace.bookmarkInProgress
        }
    }
}

@MainActor
func verifySavedPreviewOpening(in scratch: URL) async throws {
    try await Workspace.verifySavedPreviewOpening(in: scratch)
}

extension Workspace {
    /// Open a book again and again as the app does, in a real WebKit pane:
    /// its saved pages come first, and the ones left are always right.
    static func verifySavedPreviewOpening(in scratch: URL) async throws {
        _ = NSApplication.shared
        let files = FileManager.default
        let book = scratch.appendingPathComponent("Book", isDirectory: true).resolvingSymlinksInPath()
        let chapter = book.appendingPathComponent("two.md")
        let summary = book.appendingPathComponent("SUMMARY.md")
        func text(_ word: String) -> String {
            "# Two\n\n" + (1...60).map { "\(word) paragraph \($0).\n\n" }.joined()
        }
        try files.createDirectory(at: book, withIntermediateDirectories: true)
        try "# One\n\nStart.".write(to: book.appendingPathComponent("one.md"), atomically: true, encoding: .utf8)
        try text("First").write(to: chapter, atomically: true, encoding: .utf8)
        try "* [One](one.md)\n* [Two](two.md)\n".write(to: summary, atomically: true, encoding: .utf8)

        let outline = FolderWorkspaceView.OutlinePreferences(
            isOpen: .constant(false), rightOffset: .constant(0), topOffset: .constant(0),
            width: .constant(0), height: .constant(0))
        let window = NSWindow(contentRect: CGRect(x: -4000, y: -4000, width: 800, height: 560),
                              styleMask: .borderless, backing: .buffered, defer: false)
        window.alphaValue = 0
        window.ignoresMouseEvents = true
        window.isReleasedWhenClosed = false
        defer { window.contentView = nil; window.close() }

        func wait(_ label: String, until condition: () async -> Bool) async throws {
            let deadline = ContinuousClock.now + .seconds(15)
            while !(await condition()) {
                guard ContinuousClock.now < deadline else {
                    throw NSError(domain: "mdPress.SavedPreview: timed out waiting for \(label)", code: 1)
                }
                try await Task.sleep(for: .milliseconds(5))
            }
        }
        func open(_ workspace: Workspace) {
            window.contentView = NSHostingView(rootView: WorkspaceView(workspace: workspace, outline: outline))
            let tab = ProjectTab(root: book, file: nil, state: FolderResumeState(),
                                 position: ReadingPosition(chapter: "two.html", chapterTitle: "Two"),
                                 sourceMode: false, rendered: false)
            workspace.openManuscript(book, restoring: tab, asDuplicate: true)
        }
        func close(_ workspace: Workspace) {
            workspace.clearWorkspace()
            window.contentView = nil
        }
        func page(_ workspace: Workspace) async -> String {
            guard let view = workspace.readerActions.webView, !view.isLoading, view.alphaValue > 0 else { return "" }
            return (try? await view.evaluateJavaScript("document.querySelector('#main-content')?.innerText ?? ''")) as? String ?? ""
        }
        func isSaved() -> Bool {
            guard let saved = SavedPreview.open(book, engine: engineURL, language: DesktopExport.readerLanguage) else { return false }
            defer { try? files.removeItem(at: saved.site.deletingLastPathComponent()) }
            return saved.isCurrent(for: book)
        }
        func settled(_ workspace: Workspace) -> Bool {
            workspace.preview != nil && workspace.uncheckedPreview == nil && !workspace.previewNeedsRefresh
        }

        // The first time there is nothing to show before the build.
        var workspace = Workspace()
        open(workspace)
        try await wait("the first build") { settled(workspace) }
        try await wait("the first page") { await page(workspace).contains("First paragraph 60") }
        try await wait("the preview to be saved") { isSaved() }
        precondition(DesktopExport.previewBuilds == 1)
        close(workspace)

        // Unchanged: no build at all.
        workspace = Workspace()
        open(workspace)
        try await wait("the saved page") { await page(workspace).contains("First paragraph 60") }
        try await wait("the saved page to be checked") { settled(workspace) }
        try await wait("the folder") { workspace.folder?.snapshot != nil }
        precondition(workspace.hasBookView && workspace.canUseReader && workspace.projectSidebarVisible)
        precondition(workspace.bookContents?.chapters.count == 2 && workspace.bookSources["two.html"] == "two.md")
        precondition(workspace.inlineEdits != nil && workspace.readingSource == "two.md")
        precondition(DesktopExport.previewBuilds == 1, "Opening an unchanged book must not build it")
        close(workspace)

        // Changed while closed: the old page first, then the new one in place.
        try text("Second").write(to: chapter, atomically: true, encoding: .utf8)
        workspace = Workspace()
        open(workspace)
        try await wait("the old page") { workspace.preview != nil }
        precondition(workspace.uncheckedPreview == workspace.preview, "The old page comes before the build")
        try await wait("the build") { DesktopExport.previewBuilds == 2 }
        // The reader asks too once it is ready. That must not start over.
        workspace.refreshInlinePreview()
        try await wait("the new page") { await page(workspace).contains("Second paragraph 60") }
        try await wait("the new book to settle") { settled(workspace) }
        precondition(DesktopExport.previewBuilds == 2, "One build for one change, not \(DesktopExport.previewBuilds - 1)")
        precondition(workspace.readingPosition?.chapter == "two.html", "The reader stays in the same chapter")
        let fresh = try await DesktopExport(executable: engineURL).makePreview(book: book)
        precondition(SavedPreview.isSame(fresh, workspace.preview!), "The pages are those of a new build")
        try files.removeItem(at: fresh.deletingLastPathComponent())
        try await wait("the new preview to be saved") { isSaved() }
        close(workspace)

        // Saved again without a difference: built, but the page stays put.
        let builds = DesktopExport.previewBuilds
        try text("Second").write(to: chapter, atomically: true, encoding: .utf8)
        workspace = Workspace()
        open(workspace)
        try await wait("the saved page") { workspace.preview != nil }
        let shown = workspace.preview
        try await wait("the check to finish") { settled(workspace) }
        precondition(DesktopExport.previewBuilds == builds + 1 && workspace.preview == shown)
        try await wait("the preview to be saved once more") { isSaved() }

        // Saved while open: the reader stays and shows the new text.
        let reader = workspace.readerActions.webView, before = workspace.preview!
        func save(_ word: String) throws {
            try text(word).write(to: chapter, atomically: true, encoding: .utf8)
            workspace.sourceDidSave(chapter, revision: ReaderSourceMonitor.Revision.read(at: chapter))
        }
        try save("Third")
        try await wait("the text saved while reading") { await page(workspace).contains("Third paragraph 60") }
        try await wait("the rebuilt book to settle") { settled(workspace) }
        precondition(workspace.readerActions.webView === reader && workspace.preview != before, "A save must not start another reader")
        precondition(!files.fileExists(atPath: before.path), "The pages before the save are deleted")
        // Two saves in a row end with the later one.
        try save("Fourth")
        try await Task.sleep(for: .milliseconds(250))
        try save("Fifth")
        try await wait("the later save") { await page(workspace).contains("Fifth paragraph 60") }
        try await wait("the later book to settle") { settled(workspace) }
        // A page cannot change its styles on the way.
        try "style:\n  custom_css: look.css\n".write(to: book.appendingPathComponent("book.yaml"), atomically: true, encoding: .utf8)
        try "p { letter-spacing: 1px; }".write(to: book.appendingPathComponent("look.css"), atomically: true, encoding: .utf8)
        try save("Sixth")
        try await wait("the page in its new style") {
            guard workspace.readerActions.webView !== reader else { return false }
            return await page(workspace).contains("Sixth paragraph 60")
        }
        try await wait("the restyled book to settle") { settled(workspace) }

        // A duplicate tab sees new annotations immediately. A sheet already
        // being edited keeps its original for the coordinated write check.
        let other = Workspace()
        other.manuscript = book
        // Use the sample store beside this temporary book, never the user's notes.
        _ = workspace.loadReaderNotes(for: book, remember: false, relinking: nil)
        _ = other.loadReaderNotes(for: book, remember: false, relinking: nil)
        let target = ReaderNoteTarget(position: ReadingPosition(chapter: "two.html"), source: "two.md",
                                      quote: "Sixth paragraph 1.", before: "", after: "", paragraph: 0, start: 0)
        let another = ReaderNoteTarget(position: target.position, source: target.source,
                                       quote: "Sixth paragraph 2.", before: "", after: "", paragraph: 1, start: 0)
        let new = workspace.noteDraft(for: target)!
        precondition(workspace.saveReaderNote(workspace.noteDraft(for: another)!, text: "Other passage") == nil)
        precondition(other.saveReaderNote(other.noteDraft(for: target)!, text: "First") == nil)
        precondition(workspace.readerNotes.map(\.body) == ["First", "Other passage"] && workspace.readerNotes == other.readerNotes)
        precondition(workspace.saveReaderNote(new, text: "Stale new note") != nil)
        let editing = workspace.noteDraft(for: target)!
        precondition(other.saveReaderNote(other.noteDraft(for: target)!, text: "Second") == nil)
        precondition(workspace.saveReaderNote(editing, text: "Stale edit") != nil)
        precondition(workspace.readerNotes.first?.body == "Second" && workspace.readerNotes == other.readerNotes)
        workspace.removeReaderNote(workspace.readerNotes[0])
        precondition(other.readerNotes.map(\.body) == ["Other passage"])
        workspace.removeReaderNote(workspace.readerNotes[0])
        precondition(other.readerNotes.isEmpty)
        other.clearWorkspace()

        // Both views have now held the same chapter. An external write in
        // either view must be visible after switching to the other one.
        func sourceReady(_ word: String) -> Bool {
            guard let folder = workspace.folder else { return false }
            return workspace.showsMarkdownSource && workspace.canShowProjectBook &&
                (folder.usesNativeMarkdownEditor || folder.liveActions.isReady) &&
                folder.markdownDraft?.text == text(word)
        }
        try await wait("the chapter source") { await workspace.readerActions.captureMarkdownSource() == "two.md" }
        _ = try await workspace.readerActions.webView!.evaluateJavaScript(
            "window.scrollTo(0, (document.scrollingElement.scrollHeight - window.innerHeight) * 0.6)")
        try await wait("a passage in the middle of chapter two") {
            (workspace.latestReadingPosition?.fraction ?? 0) > 0.55
        }
        let place = await workspace.readerActions.captureBookmarkPosition()
        workspace.toggleMarkdownMode()
        try await wait("the first source editor") { sourceReady("Sixth") }
        precondition(workspace.sourceReturnsToBook)
        precondition(workspace.folder?.sourceBookPosition?.block != nil, "Use the original Markdown block for formatted passages")
        let caret = workspace.folder?.searchRequest?.hit.range
        precondition(caret?.length == 0 && (caret?.location ?? 0) > text("Sixth").utf16.count / 3,
                     "The source caret follows the passage rather than selecting the chapter title")
        workspace.toggleMarkdownMode()
        try await wait("the chapter after editing") { await page(workspace).contains("Sixth paragraph 60") }
        try await wait("the same passage after two presses of Command-E") {
            guard workspace.canUseReader, let place, let now = await workspace.readerActions.captureBookmarkPosition()
            else { return false }
            return now.isSameLocation(as: place)
        }
        try text("Seventh").write(to: chapter, atomically: true, encoding: .utf8)
        try await wait("an outside change while reading") { await page(workspace).contains("Seventh paragraph 60") }
        workspace.toggleMarkdownMode()
        try await wait("the newer chapter in the editor") { sourceReady("Seventh") }
        try text("Eighth").write(to: chapter, atomically: true, encoding: .utf8)
        try await wait("an outside change while editing") { sourceReady("Eighth") }
        workspace.toggleMarkdownMode()
        try await wait("the newer chapter back in the reader") { await page(workspace).contains("Eighth paragraph 60") }
        workspace.toggleMarkdownMode()
        try await wait("a source editor ready to insert references") {
            sourceReady("Eighth") && workspace.canInsertBookReference &&
                (workspace.folder?.sourceActions.documentID == "two.md" || workspace.folder?.liveActions.readyFile == "two.md")
        }
        do {
            let session = workspace.folder!
            let enabled = session.autosaveEnabled
            session.setAutosaveEnabled(false)
            defer { session.setAutosaveEnabled(enabled) }
            let request = BookReferenceRequest(folder: session, file: "two.md", executable: engineURL)
            let refs = try await DesktopExport(executable: engineURL).bookReferences(
                project: book, file: "two.md", text: text("Eighth"))
            let target = refs.items.first { $0.kind == .chapter && $0.file == "one.md" }!
            let rejected = await request.insert(target, into: text("Stale"))
            precondition(!rejected)
            let inserted = await request.insert(target, into: text("Eighth"))
            precondition(inserted)
            try await wait("the new link in the unsaved draft") { session.markdownDraft?.text.contains("[One](one.md)") == true }
            workspace.toggleMarkdownMode()
            try await wait("a pause to save the unsaved changes") { !workspace.isChangingProjectView }
            let unchanged = try String(contentsOf: chapter, encoding: .utf8)
            precondition(workspace.sourceReturnsToBook && session.hasActiveChanges && unchanged == text("Eighth"))
            precondition(session.saveMarkdown())
            workspace.openWorkspaceFile(session.selected!, editing: true, sourceMode: true)
            precondition(!workspace.sourceReturnsToBook)
            workspace.toggleMarkdownMode()
            try await wait("the single-file preview, not the full book") {
                if case .loading = session.document { return false }
                return workspace.showsFileDocument && !workspace.showsMarkdownSource
            }
        }
        try files.removeItem(at: book.appendingPathComponent("book.yaml"))
        try files.removeItem(at: book.appendingPathComponent("look.css"))
        let released = { [weak session = workspace.folder, weak owner = workspace.recoveryOwner] in
            session == nil && owner == nil
        }
        close(workspace)
        try await wait("the closed book to release its drafts") { released() }

        // A book that no longer builds must not go on showing old pages.
        let config = book.appendingPathComponent("book.yaml")
        try "chapters: [".write(to: config, atomically: true, encoding: .utf8)
        workspace = Workspace()
        open(workspace)
        try await wait("the failure") { workspace.folder?.issue != nil }
        precondition(workspace.preview == nil && workspace.uncheckedPreview == nil && workspace.showsFileDocument)
        precondition(workspace.inlineEdits == nil && workspace.folder?.isOpeningBook == false)
        close(workspace)
        try files.removeItem(at: config)

        // Nor must a folder that is no longer a book.
        try files.removeItem(at: summary)
        workspace = Workspace()
        open(workspace)
        try await wait("the folder's files") { workspace.folder?.selected != nil }
        precondition(workspace.preview == nil && workspace.showsFileDocument && !workspace.hasBookView)
        close(workspace)
    }
}

extension WorkspaceView {
    /// Mount the actual welcome pane with expanded history; do not touch the reader's current defaults or files.
    static func verifyWelcomeHistoryScroll(recent: [RecentBook]) async {
        let application = NSApplication.shared
        application.setActivationPolicy(.accessory)
        let window = NSWindow(contentRect: CGRect(x: -4000, y: -4000, width: 680, height: 420),
                              styleMask: [.titled, .closable], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.alphaValue = 0
        window.ignoresMouseEvents = true
        defer { window.close() }
        let workspace = Workspace.welcomeFixture(recent: recent)
        let outline = FolderWorkspaceView.OutlinePreferences(
            isOpen: .constant(false), rightOffset: .constant(0), topOffset: .constant(0),
            width: .constant(0), height: .constant(0))
        var welcome = Self(workspace: workspace, outline: outline)
        welcome._showsAllRecentOnWelcome = State(initialValue: true)
        let hosting = NSHostingView(rootView: welcome)
        window.contentView = hosting
        window.orderBack(nil)

        func scrollViews(in view: NSView) -> [NSScrollView] {
            (view as? NSScrollView).map { [$0] } ?? view.subviews.flatMap { scrollViews(in: $0) }
        }
        for _ in 0..<20 {
            window.displayIfNeeded()
            if let scroll = scrollViews(in: hosting).first, let document = scroll.documentView,
               document.bounds.height > scroll.contentView.bounds.height {
                let oldOrigin = scroll.contentView.bounds.origin
                let amount = document.bounds.height - scroll.contentView.bounds.height
                let y = oldOrigin.y <= amount / 2 ? amount : 0
                scroll.contentView.scroll(to: CGPoint(x: oldOrigin.x, y: y))
                scroll.reflectScrolledClipView(scroll.contentView)
                precondition(abs(scroll.contentView.bounds.origin.y - oldOrigin.y) > 1,
                             "Expanded recent history must scroll to reveal its final rows")
                return
            }
            try? await Task.sleep(for: .milliseconds(25))
        }
        preconditionFailure("Expanded recent history is taller than a compact pane and needs a vertical scroll view")
    }
}

extension Workspace {
    static func welcomeFixture(recent: [RecentBook]) -> Workspace {
        let workspace = Workspace()
        workspace.recentBooks = recent
        return workspace
    }

    static func filesFixture(_ folder: FolderSession, knowledgeBase: KnowledgeBaseController) -> Workspace {
        let workspace = Workspace(knowledgeBase: knowledgeBase)
        workspace.manuscript = folder.root
        workspace.folder = folder
        workspace.showsFileDocument = true
        workspace.projectSidebarMode = .files
        workspace.projectSidebarVisible = true
        return workspace
    }
}

/// A whole window off the screen, for the shelf and the welcome page.
@MainActor
final class ShelfFixture {
    private let workspace = Workspace()
    let window: NSWindow

    init(width: CGFloat = 1100, height: CGFloat = 760) {
        window = NSWindow(contentRect: NSRect(x: -9000, y: -4000, width: width, height: height), styleMask: [.titled, .resizable],
                          backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.ignoresMouseEvents = true
        window.contentView = NSHostingView(rootView: ReaderWorkspaceWindow(
            owner: workspace, split: workspace.split, updates: DesktopUpdates(bundle: .main), lifecycle: ApplicationDelegate(),
            shortcutHints: ReaderShortcutHints(), windowIdentity: nil))
        window.orderBack(nil)
    }

    var shelf: BookShelf? { workspace.shownShelf }
    var manuscript: URL? { workspace.manuscript }
    var offer: Int? { workspace.shelfOffer }
    var canReturn: Bool { workspace.shelfToReturnTo != nil }
    var identity: URL? { workspace.documentIdentity }
    var readsBook: Bool { workspace.preview != nil && workspace.activity == nil }
    var isIdle: Bool { workspace.activity == nil }

    /// Opens a folder as the open panel, a drop, and Finder do. Returns the seconds until it shows.
    @discardableResult
    func open(_ folder: URL) async -> Double {
        let start = ContinuousClock.now
        guard let selection = ReaderSelection(folder) else { preconditionFailure("\(folder.path) cannot be opened") }
        await act({ workspace.openInCurrentTab(selection) }, until: { workspace.documentIdentity?.path == selection.identityURL.path })
        let time = ContinuousClock.now - start
        return Double(time.components.seconds) + Double(time.components.attoseconds) / 1e18
    }

    /// An editor that is still loading refuses to be left, so try as a reader would.
    private func act(_ action: () -> Void, until done: () -> Bool) async {
        for _ in 0..<100 {
            action()
            for _ in 0..<4000 where workspace.activity != nil { try? await Task.sleep(for: .milliseconds(5)) }
            if workspace.activity == nil, done() { return }
            try? await Task.sleep(for: .milliseconds(50))
        }
        preconditionFailure("The window did not change")
    }

    func openFromShelf(_ id: String) async {
        guard let book = shelf?.books.first(where: { $0.id == id }) else { preconditionFailure("No \(id) on the shelf") }
        await act({ workspace.openShelfBook(book) }, until: { workspace.manuscript != nil })
    }

    func remember(_ position: ReadingPosition) { workspace.preview.map { workspace.rememberPosition(position, in: $0) } }
    func returnToShelf() async { await act(workspace.returnToShelf) { workspace.showsShelf } }
    func showAsFolder() async { await act(workspace.showAsFolder) { !workspace.showsShelf } }
    func showAsShelf() async { await act(workspace.showAsShelf) { workspace.showsShelf } }
    func dismissOffer() { workspace.dismissShelfOffer() }
    func refreshRecent() { workspace.refreshRecentBooks() }

    func close() async {
        _ = await workspace.prepareWindowClose()
        workspace.clearWorkspaceForChecks()
        window.close()
    }
}

extension Workspace {
    fileprivate func clearWorkspaceForChecks() { clearWorkspace() }
}

@MainActor
func verifyWelcomeHistoryScroll(in scratch: URL) async throws {
    let suite = "io.github.yeasy.mdpress.welcome.tests.\(UUID())"
    let defaults = UserDefaults(suiteName: suite)!
    defer { defaults.removePersistentDomain(forName: suite) }
    let history = ReadingHistory(defaults: defaults)
    for index in 1...10 {
        let folder = scratch.appendingPathComponent("Book \(index)", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let book = history.recordOpening(folder)
        history.savePosition(ReadingPosition(chapter: "intro.html", chapterTitle: "Introduction \(index)"), for: book.id)
    }
    precondition(history.books.count == 10)
    await WorkspaceView.verifyWelcomeHistoryScroll(recent: history.books)
}

@MainActor
func verifyFolderKnowledgeSearchRouting(in scratch: URL, executable: URL) async throws {
    try await Workspace.verifyKnowledgeSearchRouting(in: scratch, executable: executable)
}

/// Project Knowledge in a whole window: beside the document when there is room,
/// in its place when there isn't, and the sidebar stays either way.
@MainActor
func verifyKnowledgeBesideDocument(root: URL, file: String, controller: KnowledgeBaseController, scratch: URL, executable: URL,
                                   picture: (NSView, String) throws -> Void) async throws {
    let folder = FolderSession(root: root, state: nil, executable: executable,
                               recoveryStorage: scratch.appendingPathComponent("window-recovery"), autosaveEnabled: false) { _ in }
    defer { folder.close() }
    let workspace = Workspace.filesFixture(folder, knowledgeBase: controller)
    await withCheckedContinuation { continuation in folder.start { _ in continuation.resume() } }
    guard let item = folder.snapshot?.item(at: file) else { preconditionFailure("Expected the project to be scanned") }
    precondition(folder.openFile(item, editing: true, sourceMode: true))
    controller.openKnowledgeHome()

    let window = NSWindow(contentRect: NSRect(x: -8000, y: -4000, width: 1400, height: 700), styleMask: [.titled, .resizable],
                          backing: .buffered, defer: false)
    window.isReleasedWhenClosed = false
    window.ignoresMouseEvents = true
    window.contentView = NSHostingView(rootView: ReaderWorkspaceWindow(
        owner: workspace, split: workspace.split, updates: DesktopUpdates(bundle: .main), lifecycle: ApplicationDelegate(),
        shortcutHints: ReaderShortcutHints(), windowIdentity: nil
    ))
    window.orderBack(nil)
    defer { window.close() }
    func show(_ width: CGFloat, _ name: String) async throws {
        window.setContentSize(NSSize(width: width, height: 700))
        for _ in 0..<4 {
            window.contentView?.layoutSubtreeIfNeeded()
            try await Task.sleep(for: .milliseconds(150))
        }
        precondition(workspace.projectSidebarVisible, "The project stays in the sidebar")
        try window.contentView.map { try picture($0, name) }
    }
    try await show(3000, "window-very-wide")
    precondition(!controller.homeCoversDocument && controller.isKnowledgeHomeInView)
    try await show(1400, "window-usual")
    precondition(!controller.homeCoversDocument && controller.isKnowledgeHomeInView)
    try await show(760, "window-narrow")
    precondition(controller.homeCoversDocument && controller.isKnowledgeHomeInView)
    workspace.openProjectFile(item)
    try await show(760, "window-narrow-document")
    precondition(controller.showsKnowledgeHome && !controller.isKnowledgeHomeInView,
                 "Opening a file from the sidebar shows it, even the one already open")
    try await show(1400, "window-usual-again")
    precondition(controller.isKnowledgeHomeInView, "With room again, both show")
}

@MainActor
func verifyProjectKnowledgeCitationNavigation(root: URL, recovery: URL, executable: URL) async throws {
    try await Workspace.verifyCitationNavigation(root: root, recovery: recovery, executable: executable)
}

extension Workspace {
    static func verifyCitationNavigation(root: URL, recovery: URL, executable: URL) async throws {
        let current = root.appendingPathComponent("Current.md")
        let cited = root.appendingPathComponent("Cited.txt")
        try "# Current\n\nSaved text.".write(to: current, atomically: true, encoding: .utf8)
        try "Cited text.".write(to: cited, atomically: true, encoding: .utf8)
        defer { try? FileManager.default.removeItem(at: current); try? FileManager.default.removeItem(at: cited) }

        let owner = Workspace(knowledgeBase: KnowledgeBaseController(store: KnowledgeBaseStore(
            baseDirectory: recovery.deletingLastPathComponent().appendingPathComponent("Citation Knowledge", isDirectory: true))))
        let folder = FolderSession(root: root, state: nil, executable: executable, recoveryStorage: recovery,
                                   autosaveEnabled: false) { _ in }
        defer { folder.close() }
        await withCheckedContinuation { continuation in
            folder.start { _ in continuation.resume() }
        }
        owner.manuscript = root
        owner.folder = folder
        owner.showsFileDocument = true
        guard let item = folder.snapshot?.item(at: "Current.md") else {
            preconditionFailure("Expected the synthetic project to be scanned")
        }
        precondition(folder.openFile(item, editing: true, sourceMode: true))
        let deadline = ContinuousClock.now + .seconds(5)
        while folder.markdownDraft == nil, ContinuousClock.now < deadline {
            try await Task.sleep(for: .milliseconds(15))
        }
        guard let original = folder.markdownDraft?.text else { preconditionFailure("Expected current document editor") }
        let unsavedDraft = original + "\n\nDraft still in progress."
        folder.updateMarkdown(unsavedDraft)
        folder.rememberCaret(5, for: "Current.md")
        if let page = owner.currentPage { owner.pageHistory.record(page, in: root) }

        let knowledge = owner.knowledgeBase
        knowledge.attach(folder: root, executable: executable)
        knowledge.enable(mode: .searchOnly)
        knowledge.toggleKnowledgeHome()
        defer { knowledge.detach() }
        precondition(knowledge.isKnowledgeHomeInView && owner.knowledgeSearchFolder == nil,
                     "Project Knowledge takes the place of the search panel")
        func citation(_ path: String) -> KnowledgeCitation {
            .init(sourceID: path, path: path, anchor: nil, page: nil, opening: "Cited text.")
        }

        let foundRemoved = await owner.revealKnowledgeCitation(citation("Removed.md"))
        precondition(!foundRemoved && !knowledge.showsDocumentOverHome, "A stale citation must not switch away from Project Knowledge")
        precondition(folder.selected?.id == "Current.md" && folder.markdownDraft?.text == unsavedDraft)

        let foundCited = await owner.revealKnowledgeCitation(citation("Cited.txt"))
        precondition(foundCited && knowledge.isKnowledgeHomeInView, "Beside the document, Project Knowledge stays open")
        knowledge.homeCoversDocument = true
        precondition(knowledge.showsKnowledgeHome && !knowledge.isKnowledgeHomeInView,
                     "In a narrow window the source takes the space")
        knowledge.toggleKnowledgeHome()
        precondition(knowledge.isKnowledgeHomeInView, "The same sidebar button brings Project Knowledge back")
        knowledge.toggleKnowledgeHome()
        precondition(!knowledge.showsKnowledgeHome)
        let sourceDeadline = ContinuousClock.now + .seconds(5)
        while folder.selected?.id != "Cited.txt", ContinuousClock.now < sourceDeadline {
            try await Task.sleep(for: .milliseconds(15))
        }
        precondition(folder.selected?.id == "Cited.txt")
        precondition(folder.isChapterDirty("Current.md"), "Leaving for a citation retains the prior editor draft")
        if let page = owner.currentPage { owner.pageHistory.record(page, in: root) }
        owner.goBack()
        let backDeadline = ContinuousClock.now + .seconds(5)
        while folder.markdownDraft?.text != unsavedDraft, ContinuousClock.now < backDeadline {
            try await Task.sleep(for: .milliseconds(15))
        }
        precondition(folder.selected?.id == "Current.md" && folder.markdownDraft?.text == unsavedDraft)
        precondition(folder.state.positions["Current.md"]?.editorCaret == 5, "Back retains the draft's saved caret")
    }

    /// Exercise the same presentation route the sidebar uses, without launching an installed app.
    static func verifyKnowledgeSearchRouting(in scratch: URL, executable: URL) async throws {
        _ = NSApplication.shared
        let root = scratch.appendingPathComponent("routing-sources", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        var bounds = CGRect(x: 0, y: 0, width: 240, height: 240)
        let sourceURL = root.appendingPathComponent("Source.pdf")
        guard let pdf = CGContext(sourceURL as CFURL, mediaBox: &bounds, nil) else {
            preconditionFailure("Could not create the synthetic PDF")
        }
        for _ in 0..<3 {
            pdf.beginPDFPage(nil)
            pdf.endPDFPage()
        }
        pdf.closePDF()

        let controller = KnowledgeBaseController(store: KnowledgeBaseStore(
            baseDirectory: scratch.appendingPathComponent("routing-knowledge", isDirectory: true)))
        let workspace = Workspace(knowledgeBase: controller)
        let folder = FolderSession(root: root, state: nil, executable: executable,
                                   recoveryStorage: scratch.appendingPathComponent("routing-recovery")) { _ in }
        defer {
            folder.close()
            controller.detach()
        }
        workspace.manuscript = root
        workspace.folder = folder
        await withCheckedContinuation { continuation in
            folder.start { _ in continuation.resume() }
        }
        controller.attach(folder: root, executable: executable)
        controller.enable(mode: .searchOnly)
        precondition(workspace.knowledgeSearchFolder === folder, "First setup opens search immediately")

        workspace.showsProjectHome = true
        workspace.showsBookmarks = true
        workspace.pageTabs.show(ReaderPage(id: "draft.md", title: "Draft", source: "draft.md", keepsOpen: true), in: root)
        let originalPage = workspace.pageTabs.activeID
        controller.toggleAssistant()
        precondition(workspace.knowledgeSearchFolder == nil, "Closing only hides the search panel")
        controller.toggleAssistant()
        precondition(workspace.knowledgeSearchFolder === folder && workspace.showsProjectHome
                     && workspace.showsBookmarks && workspace.pageTabs.activeID == originalPage,
                     "Search opens alongside Project Home without changing reader context")

        workspace.hasGraphTab = true
        workspace.showsKnowledgeMap = true
        controller.toggleAssistant()
        controller.toggleAssistant()
        precondition(workspace.knowledgeSearchFolder === folder
                     && workspace.showsKnowledgeMap && workspace.hasGraphTab
                     && workspace.showsProjectHome && workspace.showsBookmarks
                     && workspace.pageTabs.activeID == originalPage,
                     "The same sidebar action opens search alongside the active Graph")

        func match(_ path: String) -> BookPassageIndex.Match {
            let passage = BookPassageIndex.Passage(id: 1, chapter: path, chapterTitle: "Source",
                                                   anchor: nil, heading: nil, text: "Synthetic excerpt", page: 3)
            return BookPassageIndex.Match(passage: passage, quote: "Synthetic excerpt")
        }

        let foundMissing = await workspace.revealKnowledgePassage(match("Missing.pdf"))
        precondition(!foundMissing && workspace.showsKnowledgeMap && workspace.showsProjectHome,
                     "A stale result must not displace the current view")

        let openedSource = await workspace.revealKnowledgePassage(match("Source.pdf"))
        precondition(openedSource && workspace.showsFileDocument
                     && workspace.knowledgeSearchFolder === folder && folder.pdfJump?.page == 2,
                     "Opening a result reveals the document on the cited PDF page and keeps search visible")
        precondition(!workspace.showsKnowledgeMap && !workspace.showsProjectHome
                     && workspace.hasGraphTab && workspace.showsBookmarks
                     && workspace.pageTabs.activeID == originalPage,
                     "Revealing an original source does not clear the Graph tab, bookmarks, or previously opened pages")
    }
}

@MainActor
func verifyUntitledMarkdownWorkflow() async {
    let application = NSApplication.shared
    application.setActivationPolicy(.accessory)
    let frame = NSRect(x: -4000, y: -4000, width: 720, height: 500)
    let origin = NSWindow(contentRect: frame, styleMask: [.titled, .closable], backing: .buffered, defer: false)
    let draftWindow = NSWindow(contentRect: frame, styleMask: [.titled, .closable], backing: .buffered, defer: false)
    for window in [origin, draftWindow] {
        window.isReleasedWhenClosed = false
        window.alphaValue = 0
        window.ignoresMouseEvents = true
    }
    defer {
        draftWindow.close()
        origin.close()
    }
    let lifecycle = ApplicationDelegate()
    let updates = DesktopUpdates(bundle: .main)
    let first = Workspace()
    var request: ReaderWindowLaunch?
    lifecycle.register(origin, workspace: first, launch: nil, updates: updates) { request = $0 }
    lifecycle.newMarkdownDraft()
    guard let request else { preconditionFailure("New Markdown File must request a scene") }
    precondition(request.parentWindowNumber == origin.windowNumber && request.draftDirectory == nil)

    let workspace = Workspace()
    var opened: ReaderWindowLaunch?
    lifecycle.register(draftWindow, workspace: workspace, launch: request, updates: updates) { opened = $0 }
    guard let draft = workspace.untitledMarkdown else {
        preconditionFailure("The new tab must contain an untitled editor instead of a welcome page")
    }
    precondition(!workspace.isEmpty && workspace.canSaveCurrentMarkdown && workspace.documentIdentity == nil)
    let canCloseEmptyDraft = await workspace.confirmWindowClose()
    precondition(canCloseEmptyDraft)

    draftWindow.contentView = NSHostingView(rootView: ReaderWorkspaceWindow(
        owner: workspace, split: workspace.split, updates: updates, lifecycle: lifecycle,
        shortcutHints: ReaderShortcutHints(), windowIdentity: nil
    ))
    draftWindow.orderBack(nil)
    draftWindow.displayIfNeeded()
    // Up to five seconds: on a busy Mac half a second was sometimes too short.
    for _ in 0..<200 {
        if draftWindow.firstResponder is NSTextView { break }
        try? await Task.sleep(for: .milliseconds(25))
    }
    guard let editor = draftWindow.firstResponder as? NSTextView else {
        preconditionFailure("Opening an untitled tab must focus its Markdown editor")
    }
    editor.insertText("# First line", replacementRange: NSRange(location: NSNotFound, length: 0))
    precondition(draft.contents.text == "# First line" && draftWindow.isDocumentEdited)
    let close = Task { await workspace.confirmWindowClose() }
    for _ in 0..<20 {
        if draftWindow.attachedSheet != nil { break }
        try? await Task.sleep(for: .milliseconds(25))
    }
    guard let alert = draftWindow.attachedSheet else {
        preconditionFailure("Closing a draft with unsaved text must ask what to do")
    }
    draftWindow.endSheet(alert, returnCode: .alertSecondButtonReturn)
    let didClose = await close.value
    precondition(!didClose && draft.contents.text == "# First line")

    // Option-dropping a file requests replacement. A live draft may still
    // have input that has not reached its Swift model yet.
    let folder = URL(fileURLWithPath: NSTemporaryDirectory(), isDirectory: true)
    guard let selection = ReaderSelection(folder) else { preconditionFailure("Expected a folder") }
    draft.isComposing = true
    workspace.openInCurrentTab(selection)
    precondition(opened?.source == selection.sourceURL && opened?.parentWindowNumber == draftWindow.windowNumber)
    precondition(workspace.untitledMarkdown === draft && draft.contents.text == "# First line" && workspace.activity == nil)
    draft.isComposing = false

    // A draft opened from a tab saves by default where that tab is reading.
    let folderWindow = NSWindow(contentRect: frame, styleMask: [.titled, .closable], backing: .buffered, defer: false)
    folderWindow.isReleasedWhenClosed = false
    folderWindow.alphaValue = 0
    folderWindow.ignoresMouseEvents = true
    defer { folderWindow.close() }
    var placedLaunch = ReaderWindowLaunch(parentWindowNumber: origin.windowNumber, opensDraft: true)
    placedLaunch.draftDirectory = folder
    let placed = Workspace()
    var nextRequest: ReaderWindowLaunch?
    lifecycle.register(folderWindow, workspace: placed, launch: placedLaunch, updates: updates) { nextRequest = $0 }
    precondition(placed.untitledMarkdown?.directory == folder && placed.draftDirectory == folder)
    placed.openDraftInTab?()
    precondition(nextRequest?.opensDraft == true && nextRequest?.draftDirectory == folder,
                 "A draft opened from a draft must keep its folder")
    precondition(placed.showSavedDraft?(folder.appendingPathComponent("Untitled.md"), false) == false,
                 "A saved draft outside any open project stays in its own tab")

    func sheet(on window: NSWindow) async -> NSWindow {
        for _ in 0..<80 {
            if let sheet = window.attachedSheet { return sheet }
            try? await Task.sleep(for: .milliseconds(25))
        }
        preconditionFailure("Quit must ask about every newly edited draft")
    }
    let quitting = Task { await lifecycle.cancelledQuit(in: [placed, workspace]) }
    let otherSheet = await sheet(on: draftWindow)
    placed.updateUntitledMarkdown("Typed after the first window was checked")
    draftWindow.endSheet(otherSheet, returnCode: .alertThirdButtonReturn)
    let newSheet = await sheet(on: folderWindow)
    folderWindow.endSheet(newSheet, returnCode: .alertSecondButtonReturn)
    let cancelled = await quitting.value
    precondition(cancelled === placed && placed.untitledMarkdown?.contents.isDirty == true)
    precondition(!application.isActive)
}

/// Types in a draft's live editor, with the editor page beside the test as
/// the app has it in its bundle.
@MainActor
func verifyUntitledLivePreviewWorkflow() async throws {
    NSApplication.shared.setActivationPolicy(.accessory)
    let sources = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        .appendingPathComponent("live-preview", isDirectory: true)
    guard let page = Bundle.main.resourceURL?.appendingPathComponent("LivePreview", isDirectory: true) else {
        preconditionFailure("The test needs a resource folder")
    }
    try? FileManager.default.removeItem(at: page)
    try FileManager.default.createDirectory(at: page, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: page) }
    for name in ["index.html", "look.css", "alerts.css", "editor.css", "editor.bundle.js"] {
        try FileManager.default.copyItem(at: sources.appendingPathComponent(name), to: page.appendingPathComponent(name))
    }

    let window = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: 720, height: 500),
                          styleMask: [.titled, .closable], backing: .buffered, defer: false)
    window.isReleasedWhenClosed = false
    window.alphaValue = 0
    window.ignoresMouseEvents = true
    defer { window.close() }
    let lifecycle = ApplicationDelegate()
    let updates = DesktopUpdates(bundle: .main)
    let workspace = Workspace()
    lifecycle.register(window, workspace: workspace, launch: ReaderWindowLaunch(parentWindowNumber: nil, opensDraft: true),
                       updates: updates) { _ in }
    guard let draft = workspace.untitledMarkdown else { preconditionFailure("The tab must hold a draft") }
    window.contentView = NSHostingView(rootView: ReaderWorkspaceWindow(
        owner: workspace, split: workspace.split, updates: updates, lifecycle: lifecycle,
        shortcutHints: ReaderShortcutHints(), windowIdentity: nil
    ))
    window.orderBack(nil)
    func wait(_ what: String, until done: () async -> Bool) async {
        for _ in 0..<400 {
            if await done() { return }
            try? await Task.sleep(for: .milliseconds(25))
        }
        preconditionFailure(what)
    }
    func webView(in view: NSView?) -> WKWebView? {
        guard let view else { return nil }
        return view as? WKWebView ?? view.subviews.lazy.compactMap { webView(in: $0) }.first
    }
    await wait("A new file opens in Live Preview with the caret in it") {
        draft.liveActions.isReady && draft.liveActions.hasKeyboardFocus
    }
    precondition(!draft.usesNativeEditor && !workspace.showsMarkdownSource && workspace.canToggleMarkdownMode)
    guard let editor = webView(in: window.contentView) else { preconditionFailure("Live Preview has no page") }
    func rendersMarkers() async -> Bool {
        let text = try? await editor.evaluateJavaScript("document.querySelector('.cm-content').innerText") as? String
        return text?.contains("# Title") == true
    }

    _ = try await editor.callAsyncJavaScript(
        "return document.execCommand('insertText', false, text)", arguments: ["text": "# Title\n\nBody"],
        in: nil, contentWorld: .page)
    await wait("Typing in Live Preview must reach the draft") { draft.contents.text == "# Title\n\nBody" }
    precondition(window.isDocumentEdited)
    _ = try await editor.evaluateJavaScript("mdpressEditor.reveal({location: 9, length: 4})")
    workspace.markdownActions?.format(MarkdownFormat.bold.rawValue)
    await wait("Format the selection from the native Markdown menu") { draft.contents.text == "# Title\n\n**Body**" }
    _ = try await editor.evaluateJavaScript("mdpressEditor.editHistory('undo')")
    await wait("One undo restores the original selection") { draft.contents.text == "# Title\n\nBody" }
    await wait("Live Preview hides the heading marker away from the caret") { !(await rendersMarkers()) }
    workspace.toggleMarkdownMode()
    precondition(workspace.showsMarkdownSource && !draft.usesNativeEditor)
    await wait("The source shows the heading marker") { await rendersMarkers() }
    workspace.toggleMarkdownMode()
    await wait("Switching back renders the heading again") { !(await rendersMarkers()) }
    precondition(draft.contents.text == "# Title\n\nBody", "Switching modes must not change the text")

    // Text typed just before closing is part of what the close asks about.
    let close = Task { await workspace.confirmWindowClose() }
    await wait("Closing a draft with text must ask what to do") { window.attachedSheet != nil }
    if let alert = window.attachedSheet { window.endSheet(alert, returnCode: .alertSecondButtonReturn) }
    let didClose = await close.value
    precondition(!didClose)

    // A page that fails leaves the text in the plain source editor.
    workspace.fallBackToUntitledSource()
    await wait("The plain editor takes over with the text") {
        (window.firstResponder as? NSTextView)?.string == "# Title\n\nBody"
    }
    workspace.updateUntitledMarkdown("# Title\r\n\r\nBody")
    workspace.toggleMarkdownMode()
    precondition(draft.contents.text == "# Title\n\nBody", "Live Preview needs lines that end in \\n")
    await wait("⌘E tries Live Preview again") { draft.liveActions.isReady && !draft.usesNativeEditor }
    precondition(!NSApplication.shared.isActive)
}
#endif
