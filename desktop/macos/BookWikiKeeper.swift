import Foundation

/// Keeps the open book's knowledge pages: reads them when the book opens,
/// notices the chapters that changed since, and writes pages one chapter at
/// a time when the reader asks, saving each as it is done so stopping keeps
/// the finished ones.
@MainActor
final class BookWikiKeeper: ObservableObject {
    struct Progress: Equatable {
        let done: Int
        let total: Int
        let title: String
    }

    /// Sends one request to the AI model: instructions, input and the most tokens to write.
    typealias Generate = @Sendable (String, String, Int) async throws -> String

    @Published private(set) var wiki = BookWiki()
    /// Chapters with no page, or one written from text that has changed since.
    @Published private(set) var pending: [BookWiki.Chapter] = []
    @Published private(set) var chapterCount = 0
    @Published private(set) var progress: Progress?
    @Published private(set) var problem: String?
    @Published private(set) var concepts: [BookWiki.ConceptPage] = []
    /// The pages that match their chapter's text as it is now, by chapter.
    @Published private(set) var currentPages: [String: BookWiki.ChapterPage] = [:]
    /// The book's chapters in reading order.
    @Published private(set) var chapters: [BookWiki.Chapter] = []
    /// Whether the book's pages are being read, as when its passages are indexed first.
    @Published private(set) var isPreparing = false
    private var preparations = 0
    /// The chapters the reader last asked for, so trying again after a
    /// failure sends no more than they agreed to.
    private(set) var requested: Set<String> = []

    private(set) var directory: URL?
    private var root: URL?
    private var resolver: BookWiki.Resolver?
    private var index: BookPassageIndex?
    private var guide: BookWiki.Guide?
    private var task: Task<Void, Never>?
    private var operation: UUID?
    private let store: BookWikiStore

    init(store: BookWikiStore = BookWikiStore()) {
        self.store = store
    }

    var isWriting: Bool { task != nil }

    /// Marks the pages as being read until `body` finishes.
    func preparing(_ body: () async -> Void) async {
        preparations += 1
        isPreparing = true
        await body()
        preparations -= 1
        isPreparing = preparations > 0
    }

    /// Reads the pages of the book whose folder is `root`, as built at
    /// `directory` and read into `index`.
    func attach(root: URL, directory: URL, index: BookPassageIndex) async {
        guard directory != self.directory else { return }
        if root != self.root { stop() }
        self.directory = directory
        let store = store
        let work = Task.detached(priority: .utility) { () -> (BookWiki, [BookWiki.Chapter], BookWiki.Resolver) in
            ((try? store.load(book: root)) ?? BookWiki(), BookWiki.chapters(in: index), BookWiki.Resolver(index: index))
        }
        let (stored, chapters, resolver) = await work.value
        guard self.directory == directory else { return }
        // Pages written while the book was read again may be newer than the stored ones.
        let wiki = root == self.root ? self.wiki.merging(stored) : stored
        self.root = root
        self.chapters = chapters
        self.resolver = resolver
        self.index = index
        show(wiki)
    }

    /// The page for a chapter, unless its text has changed since it was written.
    func page(for chapter: String) -> BookWiki.ChapterPage? { currentPages[chapter] }

    func chapter(_ chapter: String) -> BookWiki.Chapter? { chapters.first { $0.chapter == chapter } }

    /// The current passage a citation points at, to open in the reader.
    func match(for citation: BookWiki.Citation) -> BookPassageIndex.Match? {
        guard let index, let passage = resolver?.passage(for: citation) else { return nil }
        return index.match(for: passage)
    }

    /// The first passage a statement cites that can still be found.
    func match(for statement: BookWiki.Statement) -> BookPassageIndex.Match? {
        statement.citations.lazy.compactMap(match(for:)).first
    }

    /// The current passages a page's sentences cite, in the chapter's order.
    func passages(citedBy page: BookWiki.ChapterPage) -> [BookPassageIndex.Passage] {
        guard let resolver else { return [] }
        let statements = page.summary + page.concepts.map(\.note)
        var found = Set<BookPassageIndex.Passage>()
        for citation in statements.flatMap(\.citations) {
            if let passage = resolver.passage(for: citation) { found.insert(passage) }
        }
        return found.sorted { $0.id < $1.id }
    }

    /// The current passages a list of citations points at, each once.
    func passages(for citations: [BookWiki.Citation]) -> [BookPassageIndex.Passage] {
        guard let resolver else { return [] }
        var found: [BookPassageIndex.Passage] = []
        for citation in citations {
            if let passage = resolver.passage(for: citation), !found.contains(passage) { found.append(passage) }
        }
        return found
    }

    /// Where a chapter begins, to open it in the reader.
    func opening(of chapter: String) -> BookPassageIndex.Match? {
        guard let index, let passage = self.chapter(chapter)?.passages.first else { return nil }
        return index.match(for: passage)
    }

    /// The passages the pages point to for a question.
    func guidance(for question: String, limit: Int = 3) -> [BookPassageIndex.Passage] {
        guard let guide, let resolver else { return [] }
        return guide.passages(for: question, in: resolver, limit: limit)
    }

    /// The chapters asked for last time that still have no current page.
    var unfinished: [BookWiki.Chapter] { pending.filter { requested.contains($0.chapter) } }

    /// About how many tokens writing these chapters' pages uses.
    func estimatedTokens(for chapters: [BookWiki.Chapter]) -> Int {
        chapters.reduce(0) { $0 + BookWiki.Request($1).estimatedTokens }
    }

    /// Writes the chapters' pages in order, one request per chapter part,
    /// then tells `finished` whether every chapter has a current page.
    func write(_ chapters: [BookWiki.Chapter], bookTitle: String, model: String, generate: @escaping Generate,
               finished: (@MainActor (Bool) -> Void)? = nil) {
        guard task == nil, let root, !chapters.isEmpty else {
            finished?(false)
            return
        }
        problem = nil
        requested = Set(chapters.map(\.chapter))
        progress = Progress(done: 0, total: chapters.count, title: chapters[0].title)
        let store = store
        let operation = UUID()
        self.operation = operation
        task = Task { [weak self] in
            defer {
                if let self, self.operation == operation {
                    self.task = nil
                    self.progress = nil
                }
                finished?(self.map { keeper in chapters.allSatisfy { keeper.page(for: $0.chapter) != nil } } ?? false)
            }
            for (done, asked) in chapters.enumerated() {
                guard let self, !Task.isCancelled, self.root == root else { return }
                // The book may have been rebuilt since: write from the chapter's text as it is now,
                // and skip one whose page is already current or that is gone.
                guard let chapter = self.chapter(asked.chapter), page(for: chapter.chapter) == nil else { continue }
                progress = Progress(done: done, total: chapters.count, title: chapter.title)
                let request = BookWiki.Request(chapter)
                do {
                    var replies: [String] = []
                    for part in request.parts.indices {
                        let input = request.input(part: part, bookTitle: bookTitle)
                        replies.append(try await generate(BookWiki.Request.instructions, input, BookWiki.Request.maxOutputTokens))
                        try Task.checkCancellation()
                    }
                    let page = try request.page(from: replies, model: model)
                    guard self.root == root else { return }
                    var written = BookWiki()
                    written.chapters[chapter.chapter] = page
                    let ours = wiki.merging(written)
                    let present = self.chapters
                    // Another window may have written pages for this book meanwhile; keep them too.
                    let saved = try await Task.detached(priority: .utility) {
                        try store.update(book: root) { $0 = $0.merging(ours).keeping(present) }
                    }.value
                    guard self.root == root else { return }
                    show(saved)
                } catch {
                    if !(error is CancellationError), !Task.isCancelled {
                        problem = error.localizedDescription
                    }
                    return
                }
            }
        }
    }

    func stop() {
        task?.cancel()
        task = nil
        operation = nil
        progress = nil
    }

    func dismissProblem() { problem = nil }

    /// Lets go of the book, as when it closes.
    func reset() {
        stop()
        requested = []
        directory = nil
        root = nil
        chapters = []
        resolver = nil
        index = nil
        guide = nil
        problem = nil
        show(BookWiki())
        chapterCount = 0
    }

    private func show(_ wiki: BookWiki) {
        self.wiki = wiki
        guide = BookWiki.Guide(wiki: wiki)
        // Concepts from out-of-date pages could name what the chapter no longer says.
        let current = wiki.current(in: chapters)
        currentPages = current.chapters
        concepts = current.concepts(order: chapters.map(\.chapter))
        pending = wiki.pending(in: chapters)
        chapterCount = chapters.count
    }
}
