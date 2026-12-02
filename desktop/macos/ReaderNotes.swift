import Foundation

struct ReaderNoteTarget: Codable, Equatable {
    let position: ReadingPosition
    let source: String?
    let quote: String
    let before: String
    let after: String
    let paragraph: Int
    let start: Int

    var chapterTitle: String {
        position.chapterTitle ?? URL(fileURLWithPath: source ?? position.chapter).deletingPathExtension().lastPathComponent
    }

    func matches(_ other: Self) -> Bool {
        let sameChapter = if let source, let otherSource = other.source {
            source == otherSource
        } else {
            position.chapter == other.position.chapter
        }
        return sameChapter && quote == other.quote && paragraph == other.paragraph && start == other.start
    }
}

struct ReaderNote: Codable, Equatable, Identifiable {
    let id: UUID
    let target: ReaderNoteTarget
    var body: String
    var updatedAt: Date

    init(id: UUID = UUID(), target: ReaderNoteTarget, body: String = "", updatedAt: Date = Date()) {
        self.id = id
        self.target = target
        self.body = body
        self.updatedAt = updatedAt
    }
}

struct ReaderNotes {
    private struct Book: Codable, Equatable {
        let identity: FolderIdentity
        var notes: [ReaderNote]
    }

    private let storage: ReaderCollectionFile<Book>

    init(file: URL? = nil) {
        storage = ReaderCollectionFile(file: file, name: "ReaderNotes.json")
    }

    func notes(for folder: URL) throws -> [ReaderNote] {
        let identity = try readerFolderIdentity(folder)
        return try storage.read().first { $0.identity.matches(identity) }?.notes ?? []
    }

    func save(_ note: ReaderNote, for folder: URL) throws -> [ReaderNote] {
        let identity = try readerFolderIdentity(folder)
        return try storage.update { books in
            guard let index = books.firstIndex(where: { $0.identity.matches(identity) }) else {
                books.append(Book(identity: identity, notes: [note]))
                return [note]
            }
            var notes = books[index].notes
            if let existing = notes.firstIndex(where: { $0.id == note.id }) {
                notes.remove(at: existing)
            } else if let duplicate = notes.firstIndex(where: { $0.target.matches(note.target) }) {
                if note.body.isEmpty { return notes }
                notes.remove(at: duplicate)
            }
            notes.insert(note, at: 0)
            books[index].notes = notes
            return notes
        }
    }

    func remove(_ id: UUID, from folder: URL) throws -> [ReaderNote] {
        let identity = try readerFolderIdentity(folder)
        return try storage.update { books in
            guard let index = books.firstIndex(where: { $0.identity.matches(identity) }) else { return [] }
            books[index].notes.removeAll { $0.id == id }
            if books[index].notes.isEmpty {
                books.remove(at: index)
                return []
            }
            return books[index].notes
        }
    }

    func relink(_ book: RecentBook, to folder: URL) throws {
        guard let original = book.identity else { return }
        let destination = try readerFolderIdentity(folder)
        guard !original.matches(destination) else { return }
        try storage.update { books in
            guard let index = books.firstIndex(where: { $0.identity.matches(original) }) else { return }
            let moved = books.remove(at: index).notes
            if let current = books.firstIndex(where: { $0.identity.matches(destination) }) {
                let present = Set(books[current].notes.map(\.id))
                books[current].notes.append(contentsOf: moved.filter { !present.contains($0.id) })
                books[current].notes.sort { $0.updatedAt > $1.updatedAt }
            } else {
                books.append(Book(identity: destination, notes: moved))
            }
        }
    }

    static func markdown(_ notes: [ReaderNote], title: String) -> String {
        var lines = ["# \(words("Reading Notes", "阅读笔记")) — \(literal(title))", ""]
        for note in notes {
            let type = note.body.isEmpty ? words("Highlight", "高亮") : words("Note", "旁注")
            lines.append("## \(type) · \(literal(note.target.chapterTitle))")
            if let section = note.target.position.sectionTitle, section != note.target.chapterTitle {
                lines.append("\n\(literal(section))")
            }
            if let source = note.target.source { lines.append("\n\(words("Source", "原稿")) · \(literal(source))") }
            lines.append("")
            lines += note.target.quote.components(separatedBy: .newlines).map { "> " + literal($0) }
            if !note.body.isEmpty { lines += ["", literal(note.body)] }
            lines.append("")
        }
        return lines.joined(separator: "\n")
    }

    private static func literal(_ text: String) -> String {
        text.replacingOccurrences(of: #"([\\`*{}\[\]()#!<>_~&|.+-])"#, with: #"\\$1"#, options: .regularExpression)
    }
}
