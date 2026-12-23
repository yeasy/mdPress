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
    private static let preference = "recentBooks"
    private static let limit = 10

    private let defaults: UserDefaults
    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
    }

    // Windows read the same store before each mutation so updating a position
    // preserves books and progress recorded by every other open tab.
    var books: [RecentBook] {
        let stored = defaults.data(forKey: Self.preference).flatMap {
            try? PropertyListDecoder().decode([RecentBook].self, from: $0)
        } ?? []
        return Array(stored.prefix(Self.limit))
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
    func recordOpening(_ url: URL, replacing id: UUID? = nil) -> RecentBook {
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
            folder: existing?.folder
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

    func savePosition(_ position: ReadingPosition, for id: UUID) {
        guard !position.chapter.isEmpty, position.offset.isFinite,
              position.fraction.map({ (0...1).contains($0) }) ?? true else { return }
        var books = self.books
        guard let index = books.firstIndex(where: { $0.id == id }),
              books[index].position != position else { return }
        books[index].position = position
        persist(books)
    }

    func saveFolder(_ state: FolderResumeState, for id: UUID) {
        var books = self.books
        guard let index = books.firstIndex(where: { $0.id == id }), books[index].folder != state else { return }
        books[index].folder = state
        persist(books)
    }

    func remove(_ id: UUID) {
        var books = self.books
        guard let index = books.firstIndex(where: { $0.id == id }) else { return }
        books.remove(at: index)
        persist(books)
    }

    func clear() {
        defaults.removeObject(forKey: Self.preference)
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
        if let data = try? PropertyListEncoder().encode(books) {
            defaults.set(data, forKey: Self.preference)
        }
    }
}

struct FolderIdentity: Codable, Equatable {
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
