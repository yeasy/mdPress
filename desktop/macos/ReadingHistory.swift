import Foundation

struct ReadingPosition: Codable, Equatable, Sendable {
    let chapter: String
    let anchor: String?
    let offset: Double
    let fraction: Double?
    let chapterTitle: String?
    let sectionTitle: String?
    let passage: String?
    let passageOffset: Double?
    /// Passages around the one being read, nearest first, for when that one
    /// has been rewritten.
    let nearby: [Nearby]?

    struct Nearby: Codable, Equatable, Sendable {
        let text: String
        let offset: Double
    }

    init(chapter: String, anchor: String? = nil, offset: Double = 0,
         fraction: Double? = nil, chapterTitle: String? = nil, sectionTitle: String? = nil,
         passage: String? = nil, passageOffset: Double? = nil, nearby: [Nearby]? = nil) {
        self.chapter = chapter
        self.anchor = anchor
        self.offset = offset
        self.fraction = fraction
        self.chapterTitle = chapterTitle
        self.sectionTitle = sectionTitle
        self.passage = passage
        self.passageOffset = passageOffset
        self.nearby = nearby
    }

    var isChapterStart: Bool {
        anchor == nil && passage == nil && offset <= 0 && (fraction ?? 0) <= 0 && nearby?.isEmpty != false
    }

    func isSameLocation(as other: Self) -> Bool {
        guard chapter == other.chapter else { return false }
        if let passage, let passageOffset, let otherPassage = other.passage,
           let otherOffset = other.passageOffset {
            return passage == otherPassage && abs(passageOffset - otherOffset) <= 24
        }
        return anchor == other.anchor && abs(offset - other.offset) <= 24
    }
}

struct FolderFilePosition: Codable, Equatable {
    var markdown: ReadingPosition?
    var liveScroll: Double?
    var editorCaret: Int?
    var pdf: FolderPDFPosition?
    var text: Double?
}

struct FolderResumeState: Codable, Equatable {
    var file: String?
    var openChapters: [String]?
    var positions: [String: FolderFilePosition] = [:]

    init() {}

    private enum CodingKeys: String, CodingKey {
        case file, openChapters, positions
    }

    init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        file = try values.decodeIfPresent(String.self, forKey: .file)
        openChapters = try values.decodeIfPresent([String].self, forKey: .openChapters)
        positions = try values.decodeIfPresent([String: FolderFilePosition].self, forKey: .positions) ?? [:]
        // Version 0.12 kept only the selected file's position at this level.
        if let file, positions[file] == nil {
            let legacy = try FolderFilePosition(from: decoder)
            if legacy != FolderFilePosition() { positions[file] = legacy }
        }
    }
}

struct RecentBook: Codable, Equatable, Identifiable {
    let id: UUID
    let name: String
    fileprivate let path: String
    fileprivate let bookmark: Data?
    let identity: FolderIdentity?
    fileprivate(set) var position: ReadingPosition?
    fileprivate(set) var folder: FolderResumeState?
    /// The title of the book, which the name of its folder need not tell.
    fileprivate(set) var title: String?
    /// How much of the whole book lies before the reading position.
    fileprivate(set) var progress: Double?
    /// How many books the folder holds, when it was opened as a shelf.
    fileprivate(set) var shelfCount: Int?

    var isShelf: Bool { shelfCount != nil }
    var isFinished: Bool { (progress ?? 0) >= 0.995 }
    /// The cover of a book is the start of it, not a place in it.
    var isStarted: Bool { position.map { $0.chapter != "index.html" } ?? (folder?.file != nil) }
    var isBeingRead: Bool { isStarted && !isFinished }

    /// "35% read", when it is known for the whole book.
    var progressLabel: String? {
        guard isStarted, let progress else { return nil }
        if isFinished { return words("Finished", "读完") }
        let percent = max(1, Int((progress * 100).rounded(.down)))
        return words("\(percent)% read", "已读 \(percent)%")
    }

    /// Where the book was when it was last opened.
    var lastLocation: URL { URL(fileURLWithPath: path) }

    var parentName: String {
        URL(fileURLWithPath: path).deletingLastPathComponent().lastPathComponent
    }

    /// Use the shortest distinct parent suffix for books sharing a name.
    /// Include the root when this entire parent path is a suffix of another.
    func distinguishingLocation(among books: [RecentBook]) -> String? {
        let others = books.filter { $0.id != id && $0.name == name }
        guard !others.isEmpty else { return nil }
        let parts = parentComponents
        let competingPaths = others.map(\.parentComponents)
        for index in parts.indices {
            let depth = index + 1
            let suffix = parts.suffix(depth)
            if !competingPaths.contains(where: { $0.suffix(depth).elementsEqual(suffix) }) {
                return suffix.joined(separator: "/")
            }
        }
        return revealURL.deletingLastPathComponent().path
    }

    private var parentComponents: [String] {
        revealURL.deletingLastPathComponent().pathComponents.filter { $0 != "/" }
    }

    func reopenLabel(among books: [RecentBook]) -> String {
        distinguishingLocation(among: books).map { "\(name) (\($0))" } ?? name
    }

    var revealURL: URL {
        URL(fileURLWithPath: path, isDirectory: true)
    }

    /// The most recent chapter title or folder file opened in this project.
    var lastLocationLabel: String? {
        if let chapter = position?.chapterTitle?.trimmingCharacters(in: .whitespacesAndNewlines), !chapter.isEmpty {
            return chapter
        }
        if let file = folder?.file?.trimmingCharacters(in: .whitespacesAndNewlines), !file.isEmpty {
            return file
        }
        return nil
    }
}

@MainActor
struct ReadingHistory {
    /// The last ten books, where version 0.46 and older look for them. Those
    /// write back no more than ten, so the whole list has a key of its own.
    private static let recentPreference = "recentBooks"
    private static let preference = "readingHistory"
    /// Every book of a shelf keeps its place, so the store is far larger than
    /// the menus that list the last few.
    private static let limit = 500
    nonisolated static let menuLimit = 10
    private static var decoded: (recent: Data, all: Data?, books: [RecentBook])?

    /// Books whose place changed since the last write. The place moves many
    /// times a second while a page scrolls, and the whole list is written with it.
    private static var unsaved: [UUID: (book: RecentBook, history: ReadingHistory)] = [:]
    private static var writing: Task<Void, Never>?
    /// Counts the changes to the list, which outdate one that is being encoded.
    private static var revision = 0

    private let defaults: UserDefaults
    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
    }

    // Windows read the same store before each mutation so updating a position
    // preserves books and progress recorded by every other open tab.
    var books: [RecentBook] {
        let stored = stored
        return Self.unsaved.isEmpty ? stored : stored.map { Self.unsaved[$0.id]?.book ?? $0 }
    }

    private var stored: [RecentBook] {
        // An older version that cleared the history took only its own key away.
        guard let recentData = defaults.data(forKey: Self.recentPreference) else { return [] }
        let allData = defaults.data(forKey: Self.preference)
        if let decoded = Self.decoded, decoded.recent == recentData, decoded.all == allData { return decoded.books }
        func decode(_ data: Data) -> [RecentBook]? { try? PropertyListDecoder().decode([RecentBook].self, from: data) }
        let recent = decode(recentData) ?? []
        let books = Array((allData.flatMap(decode).map { merge(recent, into: $0) } ?? recent).prefix(Self.limit))
        Self.decoded = (recentData, allData, books)
        return books
    }

    /// Both lists are written together, so an older version has changed the
    /// last ten since if they differ from the start of the whole list.
    private func merge(_ recent: [RecentBook], into all: [RecentBook]) -> [RecentBook] {
        let written = all.prefix(Self.menuLimit)
        guard recent != Array(written) else { return all }
        var rest = all
        var opensNew = false
        let merged = recent.map { entry in
            guard let index = rest.firstIndex(where: { $0.id == entry.id })
                    ?? rest.firstIndex(where: { book in entry.identity.map { book.identity?.matches($0) == true } ?? false }) else {
                opensNew = true
                return entry
            }
            let known = rest.remove(at: index)
            if !written.contains(where: { $0.id == known.id }) { opensNew = true }
            // What the older version does not know is kept.
            var book = entry
            book.title = entry.title ?? known.title
            book.shelfCount = entry.shelfCount ?? known.shelfCount
            book.folder = entry.folder ?? known.folder
            book.position = entry.position ?? known.position
            book.progress = entry.progress ?? (book.position?.chapter == known.position?.chapter ? known.progress : nil)
            return book
        }
        // One of the ten is gone because another took its place, or else
        // because the reader removed it.
        if !opensNew { rest.removeAll { book in written.contains { $0.id == book.id } } }
        return merged + rest
    }

    /// The last few, for menus and the welcome page.
    var recent: [RecentBook] { Array(books.prefix(Self.menuLimit)) }

    /// The last shelf opened that lies above a folder.
    func shelf(above folder: URL) -> URL? {
        books.first { $0.isShelf && folder.path.hasPrefix($0.lastLocation.path + "/") }?.lastLocation
    }

    /// Whether a folder was a shelf when it was last opened.
    func isShelf(_ folder: FolderIdentity) -> Bool {
        books.first { $0.identity?.matches(folder) == true }?.isShelf == true
    }

    var latest: RecentBook? { books.first }

    func resolve(_ book: RecentBook) -> URL? {
        if let bookmark = book.bookmark {
            var stale = false
            if let resolved = try? URL(resolvingBookmarkData: bookmark,
                                       options: [.withoutUI, .withoutMounting],
                                       relativeTo: nil, bookmarkDataIsStale: &stale),
               let directory = checkedFolder(resolved, for: book) {
                // A successful open records a fresh bookmark, including after a move.
                return directory
            }
        }

        // A path alone may now be occupied by a different book.
        guard book.identity != nil else { return nil }
        return checkedFolder(URL(fileURLWithPath: book.path, isDirectory: true), for: book)
    }

    @discardableResult
    func recordOpening(_ url: URL, replacing id: UUID? = nil, shelfCount: Int? = nil) -> RecentBook {
        let directory = url.standardizedFileURL.resolvingSymlinksInPath()
        let identity = FolderIdentity(directory)
        var books = self.books
        let matching = books.filter { matches($0, directory: directory, identity: identity) }
        let existing = id.flatMap { id in books.first { $0.id == id } } ?? matching.first
        let book = RecentBook(
            id: existing?.id ?? UUID(),
            name: directory.lastPathComponent,
            path: directory.path,
            bookmark: try? directory.bookmarkData(options: [], includingResourceValuesForKeys: nil, relativeTo: nil),
            identity: identity,
            position: existing?.position,
            folder: existing?.folder,
            title: existing?.title,
            progress: existing?.progress,
            shelfCount: shelfCount
        )

        let matchingIDs = Set(matching.map(\.id))
        books.removeAll { $0.id == book.id || matchingIDs.contains($0.id) }
        books.insert(book, at: 0)
        if books.count > Self.limit { books.removeLast(books.count - Self.limit) }
        persist(books)
        return book
    }

    /// Where a book would open, before it is recorded as opened.
    func position(in url: URL, of id: UUID? = nil) -> ReadingPosition? {
        let directory = url.standardizedFileURL.resolvingSymlinksInPath()
        let identity = FolderIdentity(directory)
        let books = books
        return (id.flatMap { id in books.first { $0.id == id } }
            ?? books.first { matches($0, directory: directory, identity: identity) })?.position
    }

    /// `progress` is that in the whole book, if its contents are known.
    func savePosition(_ position: ReadingPosition, for id: UUID, progress: Double? = nil, title: String? = nil) {
        guard !position.chapter.isEmpty, position.offset.isFinite,
              position.fraction.map({ (0...1).contains($0) }) ?? true else { return }
        var books = self.books
        guard let index = books.firstIndex(where: { $0.id == id }),
              books[index].position != position || progress != nil && books[index].progress != progress ||
                title != nil && books[index].title != title else { return }
        // A place in another chapter makes an unknown progress out of a known one.
        if let progress { books[index].progress = progress }
        else if books[index].position?.chapter != position.chapter { books[index].progress = nil }
        if let title, !title.isEmpty { books[index].title = title }
        books[index].position = position
        keep(books[index])
    }

    func saveFolder(_ state: FolderResumeState, for id: UUID) {
        var books = self.books
        guard let index = books.firstIndex(where: { $0.id == id }), books[index].folder != state else { return }
        books[index].folder = state
        keep(books[index])
    }

    func remove(_ id: UUID) {
        var books = self.books
        guard let index = books.firstIndex(where: { $0.id == id }) else { return }
        books.remove(at: index)
        Self.unsaved[id] = nil
        persist(books)
    }

    func clear() {
        for book in books { Self.unsaved[book.id] = nil }
        Self.revision += 1
        defaults.removeObject(forKey: Self.recentPreference)
        defaults.removeObject(forKey: Self.preference)
    }

    /// Shows a change to every reader of the history at once, and writes it a
    /// little later.
    private func keep(_ book: RecentBook) {
        Self.unsaved[book.id] = (book, self)
        Self.write(after: .seconds(2))
    }

    /// Writes the places in the background: now when a book or a window is
    /// left, and every other second while the reader goes on.
    static func write(after delay: Duration = .zero) {
        guard !unsaved.isEmpty else { return }
        if delay == .zero { writing?.cancel() } else if writing != nil { return }
        writing = Task {
            if delay > .zero { try? await Task.sleep(for: delay) }
            // Whoever cancels this write has taken its place.
            guard !Task.isCancelled else { return }
            guard let history = unsaved.values.first?.history else { return writing = nil }
            let books = history.books, encoded = revision
            let data = await Task.detached(priority: .utility) { encode(books) }.value
            guard !Task.isCancelled else { return }
            writing = nil
            if revision == encoded, let data { history.store(data, books) }
            write(after: .seconds(2))
        }
    }

    /// Writes the places before the app quits.
    static func flush() {
        writing?.cancel()
        writing = nil
        while let history = unsaved.values.first?.history { history.persist(history.books) }
    }

    private func matches(_ book: RecentBook, directory: URL, identity: FolderIdentity?) -> Bool {
        if let previous = book.identity, let identity { return previous.matches(identity) }
        if book.path == directory.path && book.identity == nil { return true }
        return resolve(book)?.path == directory.path
    }

    private func checkedFolder(_ url: URL, for book: RecentBook) -> URL? {
        let directory = url.standardizedFileURL.resolvingSymlinksInPath()
        guard let identity = FolderIdentity(directory), book.identity?.matches(identity) ?? true else { return nil }
        return directory
    }

    private func persist(_ books: [RecentBook]) {
        if let data = Self.encode(books) { store(data, books) }
        // Nothing waits for a list that could not be written.
        Self.unsaved = Self.unsaved.filter { $0.value.history.defaults !== defaults }
    }

    private nonisolated static func encode(_ books: [RecentBook]) -> (recent: Data, all: Data)? {
        let encoder = PropertyListEncoder()
        guard let recent = try? encoder.encode(Array(books.prefix(menuLimit))), let all = try? encoder.encode(books) else { return nil }
        return (recent, all)
    }

    private func store(_ data: (recent: Data, all: Data), _ books: [RecentBook]) {
        Self.revision += 1
        let written = Dictionary(books.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        // A place reached while the list was encoded waits for the next time.
        Self.unsaved = Self.unsaved.filter { id, change in
            written[id].map { $0 != change.book } ?? (change.history.defaults !== defaults)
        }
        // A history cleared by another app has nothing to add to.
        guard !books.isEmpty || defaults.object(forKey: Self.recentPreference) != nil else { return }
        defaults.set(data.recent, forKey: Self.recentPreference)
        defaults.set(data.all, forKey: Self.preference)
        Self.decoded = (data.recent, data.all, books)
    }
}

struct FolderIdentity: Codable, Equatable, Sendable {
    let inode: UInt64
    let device: UInt64
    let creationDate: Date?
    let volume: String?

    init?(_ directory: URL) {
        guard directory.isFileURL,
              let attributes = try? FileManager.default.attributesOfItem(atPath: directory.path),
              attributes[.type] as? FileAttributeType == .typeDirectory,
              let inode = attributes[.systemFileNumber] as? NSNumber,
              let device = attributes[.systemNumber] as? NSNumber else { return nil }
        self.inode = inode.uint64Value
        self.device = device.uint64Value
        self.creationDate = attributes[.creationDate] as? Date
        self.volume = try? directory.resourceValues(forKeys: [.volumeUUIDStringKey]).volumeUUIDString
    }

    func matches(_ other: Self) -> Bool {
        guard inode == other.inode, creationDate == other.creationDate else { return false }
        if let volume, let otherVolume = other.volume { return volume == otherVolume }
        return device == other.device
    }
}
