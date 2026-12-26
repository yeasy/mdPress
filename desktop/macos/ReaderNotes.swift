import Darwin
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

/// The version the writer started from. A new note expects the passage to
/// have no annotation, even if another tab adds one while the sheet is open.
struct ReaderNoteDraft: Identifiable {
    let id = UUID()
    let target: ReaderNoteTarget
    let original: ReaderNote?
    var body: String { original?.body ?? "" }

    func note(with text: String) -> ReaderNote {
        ReaderNote(id: original?.id ?? id, target: original?.target ?? target, body: text)
    }
}

struct ReaderNotes {
    struct Conflict: Error {}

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

    func save(_ note: ReaderNote, for folder: URL, replacing original: ReaderNote? = nil) throws -> [ReaderNote] {
        let identity = try readerFolderIdentity(folder)
        return try storage.update { books in
            guard let index = books.firstIndex(where: { $0.identity.matches(identity) }) else {
                guard original == nil else { throw Conflict() }
                books.append(Book(identity: identity, notes: [note]))
                return [note]
            }
            var notes = books[index].notes
            if let original {
                guard original.id == note.id, let existing = notes.firstIndex(of: original) else { throw Conflict() }
                notes.remove(at: existing)
            } else if notes.contains(where: { $0.id == note.id || $0.target.matches(note.target) }) {
                if note.body.isEmpty { return notes }
                throw Conflict()
            }
            notes.insert(note, at: 0)
            books[index].notes = notes
            return notes
        }
    }

    func remove(_ note: ReaderNote, from folder: URL) throws -> [ReaderNote] {
        let identity = try readerFolderIdentity(folder)
        return try storage.update { books in
            guard let index = books.firstIndex(where: { $0.identity.matches(identity) }) else { return [] }
            if let item = books[index].notes.firstIndex(where: { $0.id == note.id }) {
                guard books[index].notes[item] == note else { throw Conflict() }
                books[index].notes.remove(at: item)
            }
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

    /// Text of the book as Markdown that reads the same: only what Markdown
    /// would take for its own marks is escaped.
    static func literal(_ text: String) -> String {
        [(#"[\\`*_\[\]<]|~(?=~)|&(?=#?\w+;)"#, #"\\$0"#), (#"(?m)^(\s*)([#>+=-])"#, #"$1\\$2"#), (#"(?m)^(\s*\d+)([.)])(?=\s|$)"#, #"$1\\$2"#)]
            .reduce(text) { $0.replacingOccurrences(of: $1.0, with: $1.1, options: .regularExpression) }
    }
}

struct ReaderProjectNotes {
    private static let folderName = "Reading Notes"
    private static let markerName = ".mdpress-reading-notes"
    private static let directoryFlags = O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC

    static func savedPath(for note: ReaderNote, in project: FolderProjectSnapshot) -> String? {
        let name = filename(for: note)
        for item in project.items where item.kind == .folder {
            let path = "\(item.relativePath)/\(name)"
            guard project.item(at: path)?.kind == .markdown, project.fileURL(for: path) != nil else { continue }
            let marker = project.root.appendingPathComponent(item.relativePath).appendingPathComponent(markerName)
            if let values = try? marker.resourceValues(forKeys: [.isRegularFileKey, .isSymbolicLinkKey]),
               values.isRegularFile == true, values.isSymbolicLink != true { return path }
        }
        return nil
    }

    static func canCapture(_ note: ReaderNote, in project: FolderProjectSnapshot) -> Bool {
        guard let source = note.target.source else { return false }
        return project.item(at: source)?.kind == .markdown
    }

    static func capture(_ note: ReaderNote, in project: FolderProjectSnapshot) throws -> String {
        guard let source = note.target.source, canCapture(note, in: project) else {
            throw CocoaError(.fileReadNoSuchFile)
        }
        let root = open(project.root.path, directoryFlags)
        guard root >= 0 else { throw systemError() }
        defer { close(root) }
        guard let sourceFile = FolderProjectIndex.openTextFile(source, in: root) else {
            throw CocoaError(.fileReadNoSuchFile)
        }
        try sourceFile.close()
        if let existing = savedPath(for: note, in: project) { return existing }

        let (folder, directory) = try openNotesFolder(in: root)
        defer { close(directory) }
        let name = filename(for: note)
        let data = Data(markdown(note, source: source).utf8)
        let temporary = ".capture-" + UUID().uuidString
        let output = openat(directory, temporary, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0o644)
        guard output >= 0 else { throw systemError() }
        defer { unlinkat(directory, temporary, 0) }
        let writer = FileHandle(fileDescriptor: output, closeOnDealloc: true)
        try writer.write(contentsOf: data)
        try writer.close()
        if renameatx_np(directory, temporary, directory, name, UInt32(RENAME_EXCL)) != 0 {
            guard errno == EEXIST else { throw systemError() }
            var information = stat()
            guard fstatat(directory, name, &information, AT_SYMLINK_NOFOLLOW) == 0,
                  information.st_mode & S_IFMT == S_IFREG else { throw CocoaError(.fileWriteFileExists) }
        }
        return "\(folder)/\(name)"
    }

    private static func openNotesFolder(in root: Int32) throws -> (String, Int32) {
        var staged: String?
        defer {
            if let staged {
                unlinkat(root, "\(staged)/\(markerName)", 0)
                unlinkat(root, staged, AT_REMOVEDIR)
            }
        }
        for number in 1...999 {
            let name = number == 1 ? folderName : "\(folderName) \(number)"
            var entry = stat()
            if fstatat(root, name, &entry, AT_SYMLINK_NOFOLLOW) != 0 {
                guard errno == ENOENT else { throw systemError() }
                if staged == nil {
                    let temporary = ".mdpress-reading-" + UUID().uuidString
                    guard mkdirat(root, temporary, 0o755) == 0 else { throw systemError() }
                    staged = temporary
                    let marker = openat(root, "\(temporary)/\(markerName)",
                                        O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0o644)
                    guard marker >= 0 else { throw systemError() }
                    close(marker)
                }
                if let temporary = staged {
                    if renameatx_np(root, temporary, root, name, UInt32(RENAME_EXCL)) == 0 {
                        staged = nil
                    } else if errno != EEXIST {
                        throw systemError()
                    }
                }
            }
            let available = openat(root, name, directoryFlags)
            guard available >= 0 else { continue }
            var marker = stat()
            if fstatat(available, markerName, &marker, AT_SYMLINK_NOFOLLOW) == 0,
               marker.st_mode & S_IFMT == S_IFREG { return (name, available) }
            close(available)
        }
        throw CocoaError(.fileWriteFileExists)
    }

    private static func filename(for note: ReaderNote) -> String {
        let title = String(note.target.chapterTitle.unicodeScalars.prefix(40))
        let slug = title.lowercased().split { !$0.isLetter && !$0.isNumber }.joined(separator: "-")
        return "\(slug.isEmpty ? "note" : slug)-\(note.id.uuidString.lowercased()).md"
    }

    private static func markdown(_ note: ReaderNote, source: String) -> String {
        let section = note.target.position.sectionTitle ?? note.target.chapterTitle
        let title = ReaderNotes.literal(section.split(whereSeparator: \.isWhitespace).joined(separator: " "))
        let characters = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~"
        let path = source.addingPercentEncoding(withAllowedCharacters: CharacterSet(charactersIn: characters + "/")) ?? source
        let anchor = note.target.position.anchor
            .flatMap { $0.addingPercentEncoding(withAllowedCharacters: CharacterSet(charactersIn: characters)) }
            .map { "#" + $0 } ?? ""
        let quote = note.target.quote.components(separatedBy: .newlines).map { "> " + ReaderNotes.literal($0) }
        var lines = ["# \(title)", ""]
        let body = note.body.trimmingCharacters(in: .whitespacesAndNewlines)
        if !body.isEmpty { lines += [body, ""] }
        lines += quote
        lines += ["", "[\(words("Open original", "打开原文"))](<../\(path)\(anchor)>)", ""]
        return lines.joined(separator: "\n")
    }

    private static func systemError() -> POSIXError {
        POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO)
    }
}
