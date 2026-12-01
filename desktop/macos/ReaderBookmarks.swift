import Foundation

struct ReaderBookmark: Codable, Equatable, Identifiable {
    let id: UUID
    let position: ReadingPosition
    let createdAt: Date

    init(id: UUID = UUID(), position: ReadingPosition, createdAt: Date = Date()) {
        self.id = id
        self.position = position
        self.createdAt = createdAt
    }
}

struct ReaderBookmarks {
    private struct Book: Codable, Equatable {
        let identity: FolderIdentity
        var bookmarks: [ReaderBookmark]
    }

    private let file: URL

    init(file: URL? = nil) {
        let domain = Bundle.main.bundleIdentifier ?? "io.github.yeasy.mdpress.desktop"
        self.file = file ?? URL.applicationSupportDirectory
            .appendingPathComponent(domain, isDirectory: true)
            .appendingPathComponent("Bookmarks.json")
    }

    func bookmarks(for folder: URL) throws -> [ReaderBookmark] {
        let identity = try folderIdentity(folder)
        return try read(file).first { $0.identity.matches(identity) }?.bookmarks ?? []
    }

    func add(_ position: ReadingPosition, for folder: URL) throws -> [ReaderBookmark] {
        let identity = try folderIdentity(folder)
        return try update { books in
            let bookmark = ReaderBookmark(position: position)
            guard let index = books.firstIndex(where: { $0.identity.matches(identity) }) else {
                books.append(Book(identity: identity, bookmarks: [bookmark]))
                return [bookmark]
            }
            if !books[index].bookmarks.contains(where: { $0.position.isSameLocation(as: position) }) {
                books[index].bookmarks.insert(bookmark, at: 0)
            }
            return books[index].bookmarks
        }
    }

    func remove(_ id: UUID, from folder: URL) throws -> [ReaderBookmark] {
        let identity = try folderIdentity(folder)
        return try update { books in
            guard let index = books.firstIndex(where: { $0.identity.matches(identity) }) else { return [] }
            books[index].bookmarks.removeAll { $0.id == id }
            if books[index].bookmarks.isEmpty {
                books.remove(at: index)
                return []
            }
            return books[index].bookmarks
        }
    }

    func relink(_ book: RecentBook, to folder: URL) throws {
        guard let original = book.identity else { return }
        let destination = try folderIdentity(folder)
        guard !original.matches(destination) else { return }
        try update { books in
            guard let previous = books.firstIndex(where: { $0.identity.matches(original) }) else { return }
            let relocated = books.remove(at: previous).bookmarks
            if let current = books.firstIndex(where: { $0.identity.matches(destination) }) {
                books[current].bookmarks.append(contentsOf: relocated)
                books[current].bookmarks.sort { $0.createdAt > $1.createdAt }
            } else {
                books.append(Book(identity: destination, bookmarks: relocated))
            }
        }
    }

    private func folderIdentity(_ folder: URL) throws -> FolderIdentity {
        let directory = folder.standardizedFileURL.resolvingSymlinksInPath()
        guard let identity = FolderIdentity(directory) else { throw CocoaError(.fileReadNoSuchFile, userInfo: [NSURLErrorKey: folder]) }
        return identity
    }

    private func read(_ file: URL) throws -> [Book] {
        do {
            return try JSONDecoder().decode([Book].self, from: Data(contentsOf: file))
        } catch let error as CocoaError where error.code == .fileReadNoSuchFile {
            return []
        }
    }

    private func update<Value>(_ change: (inout [Book]) -> Value) throws -> Value {
        try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
        // Lock the read and replacement together if two app instances save at the same time.
        var coordinationError: NSError?
        var result: Result<Value, Error>?
        NSFileCoordinator(filePresenter: nil).coordinate(writingItemAt: file, options: .forReplacing,
                                                           error: &coordinationError) { file in
            result = Result {
                let previous = try read(file)
                var books = previous
                let value = change(&books)
                if books != previous {
                    try JSONEncoder().encode(books).write(to: file, options: .atomic)
                }
                return value
            }
        }
        if let coordinationError { throw coordinationError }
        guard let result else { throw CocoaError(.fileWriteUnknown, userInfo: [NSURLErrorKey: file]) }
        return try result.get()
    }
}
