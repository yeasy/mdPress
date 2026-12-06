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

    private(set) var directory: URL?
    private var root: URL?
    private var chapters: [BookWiki.Chapter] = []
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
        // Pages written while the book was read again are newer than the stored ones.
        var wiki = root == self.root ? self.wiki : stored
        for (chapter, page) in stored.chapters where wiki.chapters[chapter] == nil { wiki.chapters[chapter] = page }
        self.root = root
        self.chapters = chapters
        self.resolver = resolver
        self.index = index
        show(wiki)
    }

    /// The page for a chapter, unless its text has changed since it was written.
    func page(for chapter: String) -> BookWiki.ChapterPage? {
        guard let page = wiki.chapters[chapter], chapters.contains(where: { $0.chapter == chapter && $0.fingerprint == page.fingerprint })
        else { return nil }
        return page
    }

    func chapter(_ chapter: String) -> BookWiki.Chapter? { chapters.first { $0.chapter == chapter } }

    /// The current passage a citation points at, to open in the reader.
    func match(for citation: BookWiki.Citation) -> BookPassageIndex.Match? {
        guard let index, let passage = resolver?.passage(for: citation) else { return nil }
        return index.match(for: passage)
    }

    /// The passages the pages point to for a question.
    func guidance(for question: String, limit: Int = 3) -> [BookPassageIndex.Passage] {
        guard let guide, let resolver else { return [] }
        return guide.passages(for: question, in: resolver, limit: limit)
    }

    /// About how many tokens writing these chapters' pages uses.
    func estimatedTokens(for chapters: [BookWiki.Chapter]) -> Int {
        chapters.reduce(0) { $0 + BookWiki.Request($1).estimatedTokens }
    }

    /// Writes the chapters' pages in order, one request per chapter part.
    func write(_ chapters: [BookWiki.Chapter], bookTitle: String, model: String, generate: @escaping Generate) {
        guard task == nil, let root, !chapters.isEmpty else { return }
        problem = nil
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
            }
            for (done, chapter) in chapters.enumerated() {
                guard let self, !Task.isCancelled, self.root == root else { return }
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
                    var wiki = wiki
                    wiki.chapters[chapter.chapter] = page
                    wiki = wiki.keeping(self.chapters)
                    let saved = wiki
                    try await Task.detached(priority: .utility) { try store.save(saved, book: root) }.value
                    show(wiki)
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
        concepts = wiki.concepts(order: chapters.map(\.chapter))
        pending = wiki.pending(in: chapters)
        chapterCount = chapters.count
    }
}
