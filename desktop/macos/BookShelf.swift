import Combine
import CryptoKit
import Darwin
import Foundation

/// A book as the engine lists it for a shelf.
struct ShelfBook: Codable, Equatable, Identifiable, Sendable {
    /// The colors of the binding of a book without a cover of its own.
    struct Cloth: Codable, Equatable, Sendable {
        let base: String
        let edge: String
        let ink: String
    }

    /// The book's folder below the shelf, with forward slashes.
    let id: String
    var group: String?
    var title = ""
    var language: String?
    var chapters: Int?
    var cover: String?
    var cloth: Cloth?
    /// Why the book cannot be read, if so.
    var problem: String?
    /// The folder itself, so that a book keeps its progress when the shelf or
    /// the book is renamed. Added by the app.
    var identity: FolderIdentity?

    var folderName: String { (id as NSString).lastPathComponent }
    /// Before the engine has read the book, only its folder is known.
    var isRead: Bool { !title.isEmpty }
}

/// What the engine finds in a folder. The app leaves the rules to it, so that
/// the same folder is a shelf here and on the web.
struct ShelfListing: Codable, Equatable, Sendable {
    enum Kind: String, Codable, Sendable { case book, library, folder }

    let kind: Kind
    var books: [ShelfBook]

    init(kind: Kind, books: [ShelfBook]) {
        self.kind = kind
        self.books = books
    }

    init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        kind = try values.decode(Kind.self, forKey: .kind)
        books = try values.decodeIfPresent([ShelfBook].self, forKey: .books) ?? []
    }

    /// Asks the engine. `namesOnly` finds the books without reading them, in a
    /// few milliseconds. Returns nil when there is no answer in time: the
    /// folder then opens as it always did.
    static func read(_ folder: URL, namesOnly: Bool = false, engine: URL, timeout: TimeInterval = 30) async -> Self? {
        let process = Process()
        process.executableURL = engine
        process.arguments = ["desktop-library"] + (namesOnly ? ["--names-only"] : []) + [folder.path]
        let output = Pipe()
        process.standardOutput = output
        process.standardError = FileHandle.nullDevice
        process.standardInput = FileHandle.nullDevice
        let run = Run(process)
        return await withTaskCancellationHandler {
            await withCheckedContinuation { continuation in
                DispatchQueue.global(qos: .userInitiated).async {
                    guard run.start() else { return continuation.resume(returning: nil) }
                    let limit = DispatchWorkItem { run.stop() }
                    DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + timeout, execute: limit)
                    let data = output.fileHandleForReading.readDataToEndOfFile()
                    process.waitUntilExit()
                    limit.cancel()
                    guard process.terminationStatus == 0, var listing = try? JSONDecoder().decode(Self.self, from: data) else {
                        return continuation.resume(returning: nil)
                    }
                    if !namesOnly {
                        for index in listing.books.indices {
                            listing.books[index].identity = FolderIdentity(folder.appendingPathComponent(listing.books[index].id))
                        }
                    }
                    continuation.resume(returning: listing)
                }
            }
        } onCancel: {
            run.stop()
        }
    }

    /// What a folder opens as, and the books in it. A book is told by its own
    /// files, so only other folders wait for the engine. One that was a shelf
    /// before stays one when the engine is late: with the books it had, or
    /// after a longer wait.
    static func find(in root: URL, choice: FolderOpeningChoices.Way?, wasShelf: Bool, engine: URL,
                     timeout: TimeInterval = 2) async -> (way: FolderOpeningChoices.Way, books: [ShelfBook]) {
        if choice == .folder || choice == nil && FolderProjectSnapshot.hasBookSource(in: root) { return (.folder, []) }
        // Books lie in subfolders, so a folder of plain notes need not ask the engine.
        let items = (try? FileManager.default.contentsOfDirectory(at: root, includingPropertiesForKeys: [.isDirectoryKey],
                                                                  options: .skipsHiddenFiles)) ?? []
        guard items.contains(where: { (try? $0.resourceValues(forKeys: [.isDirectoryKey]))?.isDirectory == true }) else { return (.folder, []) }
        let kept = ShelfStore.listing(of: root)
        let isKnown = choice == .shelf || wasShelf || kept?.kind == .library
        let books = isKnown ? kept?.books ?? [] : []
        guard let found = await read(root, namesOnly: true, engine: engine, timeout: isKnown && books.isEmpty ? max(timeout, 30) : timeout) else {
            return (books.isEmpty ? .folder : .shelf, books)
        }
        let isShelf = found.kind == .library || choice == .shelf && !found.books.isEmpty
        return (isShelf ? .shelf : .folder, found.books)
    }

    /// A process that may be told to stop before it has started.
    private final class Run: @unchecked Sendable {
        private let process: Process
        private let lock = NSLock()
        private var stopped = false

        init(_ process: Process) { self.process = process }

        func start() -> Bool {
            lock.withLock { !stopped && (try? process.run()) != nil }
        }

        func stop() {
            lock.withLock {
                stopped = true
                if process.isRunning { process.terminate() }
            }
        }
    }
}

/// The last listing of every shelf, so that one shows at once and is read
/// again behind it.
enum ShelfStore {
    /// What the reader had forgotten, so that a shelf opened before does not
    /// bring it back.
    private final class Forgotten: @unchecked Sendable {
        let lock = NSLock()
        var count = 0
        var all = 0
        var folders: [String: Int] = [:]
    }
    private static let forgotten = Forgotten()

    /// Goes with what is read from now on. See `save`.
    static var moment: Int { forgotten.lock.withLock { forgotten.count } }

    static func listing(of folder: URL, in store: URL? = folder()) -> ShelfListing? {
        guard let store, let data = try? Data(contentsOf: file(for: folder, in: store)) else { return nil }
        return try? JSONDecoder().decode(ShelfListing.self, from: data)
    }

    /// Keeps a listing, unless the folder was forgotten after `moment`.
    static func save(_ listing: ShelfListing, of folder: URL, since moment: Int = .max, in store: URL? = folder()) {
        guard let store, let data = try? JSONEncoder().encode(listing) else { return }
        forgotten.lock.withLock {
            guard moment >= max(forgotten.all, forgotten.folders[folder.path] ?? 0) else { return }
            try? FileManager.default.createDirectory(at: store, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
            try? data.write(to: file(for: folder, in: store), options: .atomic)
        }
    }

    /// Forgets one shelf, or every one.
    static func remove(_ folder: URL? = nil, in store: URL? = folder()) {
        forgotten.lock.withLock {
            forgotten.count += 1
            if let folder { forgotten.folders[folder.path] = forgotten.count } else { forgotten.all = forgotten.count }
            guard let store else { return }
            try? FileManager.default.removeItem(at: folder.map { file(for: $0, in: store) } ?? store)
        }
    }

    /// What is known about a book: from its own listing, or that of the shelf
    /// it stands on.
    static func book(at folder: URL, in store: URL? = folder()) -> ShelfBook? {
        if let own = listing(of: folder, in: store), own.kind == .book { return own.books.first }
        var id = folder.lastPathComponent
        var parent = folder.deletingLastPathComponent()
        for _ in 0..<2 {
            if let book = listing(of: parent, in: store)?.books.first(where: { $0.id == id }) { return book }
            id = parent.lastPathComponent + "/" + id
            parent = parent.deletingLastPathComponent()
        }
        return nil
    }

    /// The app's own cache, which follows the engine's settings for caching.
    static func folder(environment: [String: String] = ProcessInfo.processInfo.environment) -> URL? {
        guard let previews = SavedPreview.store(environment: environment) else { return nil }
        let custom = environment["MDPRESS_CACHE_DIR"]?.trimmingCharacters(in: .whitespaces) ?? ""
        let root = custom.isEmpty
            ? URL.cachesDirectory.appendingPathComponent(Bundle.main.bundleIdentifier ?? "io.github.yeasy.mdpress", isDirectory: true)
            : previews.deletingLastPathComponent()
        return root.appendingPathComponent("shelves", isDirectory: true)
    }

    private static func file(for folder: URL, in store: URL) -> URL {
        let key = SHA256.hash(data: Data(folder.path.utf8)).prefix(16)
        return store.appendingPathComponent(key.map { String(format: "%02x", $0) }.joined() + ".json")
    }
}

/// How the reader chose to open a folder, against what it was taken for.
@MainActor
struct FolderOpeningChoices {
    enum Way: String, Codable { case shelf, folder }

    private struct Choice: Codable {
        let identity: FolderIdentity
        let way: Way
    }

    private static let preference = "folderOpeningChoices"
    private static let limit = 200
    private let defaults: UserDefaults

    init(defaults: UserDefaults = .standard) { self.defaults = defaults }

    private var choices: [Choice] {
        defaults.data(forKey: Self.preference).flatMap { try? PropertyListDecoder().decode([Choice].self, from: $0) } ?? []
    }

    func way(of folder: FolderIdentity) -> Way? {
        choices.first { $0.identity.matches(folder) }?.way
    }

    func remember(_ way: Way, for folder: FolderIdentity) {
        let others = choices.filter { !$0.identity.matches(folder) }
        let all = [Choice(identity: folder, way: way)] + others
        if let data = try? PropertyListEncoder().encode(Array(all.prefix(Self.limit))) {
            defaults.set(data, forKey: Self.preference)
        }
    }

    func clear() { defaults.removeObject(forKey: Self.preference) }
}

enum ShelfSort: String, CaseIterable {
    static let preference = "shelfSort"
    case recent, name

    var title: String {
        switch self {
        case .recent: words("Recently Read", "最近阅读")
        case .name: words("Title", "书名")
        }
    }
}

/// The books in the order the shelf shows them.
struct ShelfArrangement: Equatable {
    struct Section: Equatable, Identifiable {
        let title: String?
        let books: [ShelfBook]
        var id: String { title ?? "" }
    }

    enum Direction { case left, right, up, down }

    /// The books being read, which stand first and are not repeated below.
    let continuing: [ShelfBook]
    let sections: [Section]

    /// `recent` has the books opened before, latest first; `started` those that
    /// are being read, neither new nor finished.
    init(books: [ShelfBook], recent: [String], started: Set<String>, sort: ShelfSort, search: String, continuing limit: Int) {
        let terms = search.split(whereSeparator: \.isWhitespace).map(String.init)
        let found = terms.isEmpty ? books : books.filter { book in
            let text = [book.title, book.group ?? "", book.folderName].joined(separator: "\n")
            return terms.allSatisfy { text.range(of: $0, options: [.caseInsensitive, .widthInsensitive, .diacriticInsensitive]) != nil }
        }
        let order = Dictionary(recent.enumerated().map { ($1, $0) }, uniquingKeysWith: min)
        let sorted: [ShelfBook]
        switch sort {
        case .recent:
            // Books not opened yet keep the order of their folders.
            sorted = found.enumerated().sorted { first, second in
                (order[first.element.id] ?? .max, first.offset) < (order[second.element.id] ?? .max, second.offset)
            }.map(\.element)
        case .name:
            sorted = found.sorted {
                let first = $0.isRead ? $0.title : $0.folderName, second = $1.isRead ? $1.title : $1.folderName
                return first.localizedStandardCompare(second) == .orderedAscending
            }
        }
        continuing = terms.isEmpty && sort == .recent ? Array(sorted.filter { started.contains($0.id) }.prefix(limit)) : []
        let shown = Set(continuing.map(\.id))
        let rest = sorted.filter { !shown.contains($0.id) }
        // The groups keep the order of their folders, whatever the sorting.
        var groups: [String?] = []
        for book in found where !groups.contains(book.group) { groups.append(book.group) }
        groups.sort { $0 == nil && $1 != nil }
        sections = groups.compactMap { group in
            let books = rest.filter { $0.group == group }
            guard !books.isEmpty else { return nil }
            let title = group ?? (shown.isEmpty ? nil : words("More Books", "更多图书"))
            return Section(title: title, books: books)
        }
    }

    var isEmpty: Bool { continuing.isEmpty && sections.isEmpty }
    var first: String? { continuing.first?.id ?? sections.first?.books.first?.id }

    /// The book an arrow key goes to, with `columns` of them in a row.
    func book(_ direction: Direction, of id: String?, columns: Int) -> String? {
        let rows = (continuing.isEmpty ? [] : [continuing.map(\.id)]) + sections.flatMap { section in
            stride(from: 0, to: section.books.count, by: max(1, columns)).map { start in
                section.books[start..<min(start + max(1, columns), section.books.count)].map(\.id)
            }
        }
        guard let row = rows.firstIndex(where: { id.map($0.contains) == true }), let id,
              let column = rows[row].firstIndex(of: id) else { return first }
        switch direction {
        case .left: return column > 0 ? rows[row][column - 1] : row > 0 ? rows[row - 1].last : id
        case .right: return column + 1 < rows[row].count ? rows[row][column + 1] : row + 1 < rows.count ? rows[row + 1].first : id
        case .up: return row > 0 ? rows[row - 1][min(column, rows[row - 1].count - 1)] : id
        case .down: return row + 1 < rows.count ? rows[row + 1][min(column, rows[row + 1].count - 1)] : id
        }
    }
}

/// An open shelf. It stays while one of its books is read, so that the way
/// back is at once and ends where the reader left.
@MainActor
final class BookShelf: ObservableObject {
    let root: URL
    @Published private(set) var books: [ShelfBook]
    /// What was read of each book, by its ID.
    @Published private(set) var reading: [String: RecentBook] = [:]
    /// The IDs of the books opened before, latest first.
    @Published private(set) var recent: [String] = []
    @Published var search = ""
    /// The book the arrow keys are on.
    @Published var selection: String?
    @Published var problem: ShelfBook?
    /// Counts up to ask the view for the search field.
    @Published private(set) var searchRequests = 0
    /// Counts the readings, after which a cover may be another picture.
    @Published private(set) var revision = 0
    private let engine: URL
    private var opened = ShelfStore.moment
    private var refreshing: Task<Void, Never>?
    private var changedMeanwhile = false
    private var change: Task<Void, Never>?
    private var refreshed: ContinuousClock.Instant?
    private var watch: DispatchSourceFileSystemObject?

    var name: String { root.lastPathComponent }

    /// `books` are those just found, for a shelf that is opened the first time.
    init(root: URL, engine: URL, books: [ShelfBook] = []) {
        self.root = root
        self.engine = engine
        let known = ShelfStore.listing(of: root)?.books ?? []
        if books.isEmpty {
            self.books = known
        } else {
            let details = Dictionary(known.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
            self.books = books.map { details[$0.id] ?? $0 }
        }
    }

    deinit { watch?.cancel() }

    /// The reader opens the shelf, which may be one put away before.
    func open(then: @escaping () -> Void) {
        opened = ShelfStore.moment
        refresh(then: then)
    }

    func folder(of book: ShelfBook) -> URL {
        root.appendingPathComponent(book.id, isDirectory: true)
    }

    func book(at folder: URL) -> ShelfBook? {
        guard folder.path.hasPrefix(root.path + "/") else { return nil }
        let id = String(folder.path.dropFirst(root.path.count + 1))
        return books.first { $0.id == id }
    }

    func findBooks() { searchRequests += 1 }

    func arrangement(sort: ShelfSort, continuing: Int) -> ShelfArrangement {
        ShelfArrangement(books: books, recent: recent,
                         started: Set(reading.filter { $0.value.isBeingRead }.keys),
                         sort: sort, search: search, continuing: continuing)
    }

    /// Takes the progress of the books from the reading history.
    func follow(_ history: [RecentBook]) {
        var reading: [String: RecentBook] = [:]
        var recent: [String] = []
        let known = Dictionary(grouping: books.filter { $0.identity != nil }, by: { $0.identity!.inode })
        for entry in history {
            let match = entry.identity.flatMap { identity in
                known[identity.inode]?.first { $0.identity?.matches(identity) == true }
            } ?? book(at: entry.lastLocation).flatMap { $0.identity == nil || entry.identity == nil ? $0 : nil }
            guard let match, reading[match.id] == nil else { continue }
            reading[match.id] = entry
            recent.append(match.id)
        }
        if self.reading != reading { self.reading = reading }
        if self.recent != recent { self.recent = recent }
    }

    /// Reads the shelf again behind what it shows. Coming back to the window
    /// asks for it each time, which a moment after the last one is too often.
    func refresh(force: Bool = true, then: (() -> Void)? = nil) {
        if !force, let refreshed, ContinuousClock.now < refreshed + .seconds(5) { return }
        guard refreshing == nil else {
            changedMeanwhile = changedMeanwhile || force
            return
        }
        startWatching()
        let root = root, engine = engine, opened = opened
        refreshing = Task { [weak self] in
            let listing = await ShelfListing.read(root, engine: engine)
            if let listing { await Task.detached { ShelfStore.save(listing, of: root, since: opened) }.value }
            guard let self else { return }
            refreshing = nil
            refreshed = .now
            if let listing {
                if books != listing.books { books = listing.books }
                revision += 1
                then?()
            }
            if changedMeanwhile {
                changedMeanwhile = false
                refresh(then: then)
            }
        }
    }

    /// For checks: waits until the books have been read.
    func finishRefresh() async { await refreshing?.value }

    /// Notices books added to the folder or taken from it.
    private func startWatching() {
        guard watch == nil else { return }
        let descriptor = Darwin.open(root.path, O_EVTONLY)
        guard descriptor >= 0 else { return }
        let source = DispatchSource.makeFileSystemObjectSource(fileDescriptor: descriptor, eventMask: .write, queue: .main)
        source.setEventHandler { [weak self] in
            MainActor.assumeIsolated {
                guard let self else { return }
                // A copy or a checkout changes the folder many times.
                self.change?.cancel()
                self.change = Task { [weak self] in
                    try? await Task.sleep(for: .milliseconds(600))
                    if !Task.isCancelled { self?.refresh() }
                }
            }
        }
        source.setCancelHandler { close(descriptor) }
        source.resume()
        watch = source
    }
}
