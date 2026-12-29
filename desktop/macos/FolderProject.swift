import Darwin
import Foundation

struct FolderProjectItem: Identifiable, Hashable, Sendable {
    enum Kind: Hashable, Sendable {
        case folder, markdown, text, table, pdf, other

        fileprivate init(url: URL, isPackage: Bool) {
            if isPackage {
                self = .other
            } else {
                switch url.pathExtension.lowercased() {
                case "md", "markdown": self = .markdown
                case "txt", "text": self = .text
                case "csv", "tsv": self = .table
                case "pdf": self = .pdf
                default: self = .other
                }
            }
        }
    }

    let relativePath: String
    let name: String
    let kind: Kind
    let children: [FolderProjectItem]?

    var id: String { relativePath }

    static func missingDraft(at file: String) -> Self {
        Self(relativePath: file, name: (file as NSString).lastPathComponent, kind: .markdown, children: nil)
    }
}

/// An open-panel or Finder selection in the single-window reader.
struct ManuscriptSelection {
    let folder: URL
    let file: String?

    /// Keep the book root when the sample chapter is in a subfolder.
    init?(project: FolderProjectSnapshot, chapter: String) {
        guard project.item(at: chapter)?.kind == .markdown, project.fileURL(for: chapter) != nil else { return nil }
        folder = project.root
        file = chapter
    }

    init?(_ url: URL) {
        guard url.isFileURL, let values = try? url.resourceValues(forKeys: [.isDirectoryKey, .isRegularFileKey, .isPackageKey]),
              values.isPackage != true else { return nil }
        if values.isDirectory == true {
            folder = url
            file = nil
        } else if values.isRegularFile == true, FolderProjectItem.Kind(url: url, isPackage: false) == .markdown {
            folder = url.deletingLastPathComponent()
            file = url.lastPathComponent
        } else {
            return nil
        }
    }
}

struct FolderProjectSnapshot: Sendable {
    enum BookCandidate: Equatable, Sendable {
        case none, book, multilingual
    }

    let root: URL
    let items: [FolderProjectItem]
    let bookCandidate: BookCandidate
    let isPartial: Bool
    let files: [FolderProjectItem]
    private let itemsByPath: [String: FolderProjectItem]
    static let bookSourceNames: Set<String> = ["LANGS.md", "book.yaml", "book.json", "SUMMARY.md", "mkdocs.yml", "mkdocs.yaml"]
    /// Folders the project tree leaves out.
    static let excludedDirectories: Set<String> = ["_book", "node_modules", "vendor", "__MACOSX"]

    func item(at relativePath: String) -> FolderProjectItem? {
        itemsByPath[relativePath]
    }

    func relativePath(of url: URL) -> String? {
        let components = url.standardizedFileURL.pathComponents
        let rootComponents = root.pathComponents
        guard url.isFileURL, components.count > rootComponents.count,
              components.starts(with: rootComponents) else { return nil }
        return components.dropFirst(rootComponents.count).joined(separator: "/")
    }

    func fileURL(for relativePath: String) -> URL? {
        guard let item = item(at: relativePath), item.kind != .folder else { return nil }
        let url = root.appendingPathComponent(relativePath).standardizedFileURL
        guard url.resolvingSymlinksInPath().path == url.path,
              let values = try? url.resourceValues(forKeys: [.isRegularFileKey, .isPackageKey]),
              values.isRegularFile == true || values.isPackage == true else { return nil }
        return url
    }

    func resolveLink(_ path: String, from source: String) -> FolderProjectItem? {
        let base = path.hasPrefix("/") ? root : root.appendingPathComponent(source).deletingLastPathComponent()
        let url = base.appendingPathComponent(path).standardizedFileURL
        let prefix = root.path.hasSuffix("/") ? root.path : root.path + "/"
        guard url.path.hasPrefix(prefix) else { return nil }
        let relative = String(url.path.dropFirst(prefix.count))
        let suffix = url.pathExtension.lowercased()
        let names: [String]
        switch suffix {
        case "": names = [relative, relative + ".md", relative + ".markdown"]
        case "html": names = [relative, (relative as NSString).deletingPathExtension + ".md"]
        default: names = [relative]
        }
        for name in names {
            if let file = item(at: name), fileURL(for: name) != nil { return file }
        }
        return nil
    }

    static func scan(in selectedRoot: URL) throws -> Self {
        try Task.checkCancellation()
        let root = selectedRoot.resolvingSymlinksInPath().standardizedFileURL
        guard root.isFileURL,
              try root.resourceValues(forKeys: [.isDirectoryKey]).isDirectory == true else {
            throw CocoaError(.fileReadUnknown, userInfo: [NSURLErrorKey: selectedRoot])
        }
        var scanner = Scanner()
        let items = try scanner.scan(root, relativeTo: "")
        let rootFiles = Set(items.filter { $0.kind != .folder }.map(\.name))
        let bookCandidate: BookCandidate
        if rootFiles.contains("LANGS.md") && isBookSource("LANGS.md", in: root) {
            bookCandidate = .multilingual
        } else if rootFiles.intersection(bookSourceNames).contains(where: { isBookSource($0, in: root) }) || hasGitBookConfig(in: root) {
            bookCandidate = .book
        } else {
            bookCandidate = .none
        }
        return Self(root: root, items: items, bookCandidate: bookCandidate, isPartial: scanner.isPartial,
                    files: scanner.files, itemsByPath: scanner.itemsByPath)
    }

    static func hasBookSource(in root: URL) -> Bool {
        bookSourceNames.contains { isBookSource($0, in: root) } || hasGitBookConfig(in: root)
    }

    /// Returns true if Markdown frontmatter marks this file as an AI-generated Q&A note
    /// (`source: ai-answer` or `generated_by: mdpress-assistant`), which stays searchable
    /// in FTS5 but must never be compiled into source cards or cited as primary evidence.
    static func isAIAnswerNote(_ markdown: String) -> Bool {
        let lines = markdown.drop(while: { $0 == "\u{FEFF}" }).components(separatedBy: .newlines)
        guard let first = lines.first,
              first.trimmingCharacters(in: .whitespaces) == "---" else {
            return false
        }
        for idx in 1..<min(lines.count, 40) {
            let trimmed = lines[idx].trimmingCharacters(in: .whitespaces)
            if trimmed == "---" || trimmed == "..." { break }
            guard let colon = trimmed.firstIndex(of: ":") else { continue }
            let key = trimmed[..<colon].trimmingCharacters(in: .whitespaces).lowercased()
            let rawValue = trimmed[trimmed.index(after: colon)...]
                .trimmingCharacters(in: .whitespaces)
                .trimmingCharacters(in: CharacterSet(charactersIn: "\"'"))
                .lowercased()
            if (key == "source" && rawValue == "ai-answer")
                || (key == "generated_by" && rawValue == "mdpress-assistant") {
                return true
            }
        }
        return false
    }

    /// A saved answer can share a name with a GitBook navigation file.
    static func isBookSource(_ name: String, in root: URL) -> Bool {
        let file = root.appendingPathComponent(name)
        guard isRegularFile(file) else { return false }
        guard name == "LANGS.md" || name == "SUMMARY.md",
              let handle = try? FileHandle(forReadingFrom: file) else { return true }
        defer { try? handle.close() }
        guard let prefix = try? handle.read(upToCount: 16384) else { return true }
        return !isAIAnswerNote(String(decoding: prefix, as: UTF8.self))
    }

    private static func hasGitBookConfig(in root: URL) -> Bool {
        // These hidden files are layout markers and stay hidden in the project tree.
        [".gitbook.yaml", ".gitbook.yml"].contains { isRegularFile(root.appendingPathComponent($0)) }
    }

    private static func isRegularFile(_ file: URL) -> Bool {
        guard let values = try? file.resourceValues(forKeys: [.isRegularFileKey, .isSymbolicLinkKey]) else { return false }
        return values.isRegularFile == true && values.isSymbolicLink != true
    }

    private struct Scanner {
        private static let keys: Set<URLResourceKey> = [.isDirectoryKey, .isRegularFileKey, .isSymbolicLinkKey, .isPackageKey]
        // Leave headroom for the interactive tree even if a user selects an entire home directory.
        private static let itemLimit = 80_000

        private var count = 0
        var isPartial = false
        var files: [FolderProjectItem] = []
        var itemsByPath: [String: FolderProjectItem] = [:]

        mutating func scan(_ directory: URL, relativeTo parent: String) throws -> [FolderProjectItem] {
            try Task.checkCancellation()
            let children: [URL]
            do {
                children = try FileManager.default.contentsOfDirectory(at: directory,
                    includingPropertiesForKeys: Array(Self.keys), options: .skipsHiddenFiles)
            } catch {
                if parent.isEmpty { throw error }
                isPartial = true
                return []
            }

            var folders: [(url: URL, path: String)] = []
            var leaves: [FolderProjectItem] = []
            for (index, url) in children.enumerated() {
                if index.isMultiple(of: 128) { try Task.checkCancellation() }
                let name = url.lastPathComponent
                guard !name.hasPrefix(".") else { continue }
                guard let values = try? url.resourceValues(forKeys: Self.keys) else {
                    isPartial = true
                    continue
                }
                guard values.isSymbolicLink != true else { continue }
                let isFolder = values.isDirectory == true && values.isPackage != true
                if isFolder && FolderProjectSnapshot.excludedDirectories.contains(name) { continue }
                guard isFolder || values.isRegularFile == true || values.isPackage == true else { continue }
                guard count < Self.itemLimit else {
                    isPartial = true
                    break
                }
                count += 1
                let path = parent.isEmpty ? name : "\(parent)/\(name)"
                if isFolder {
                    folders.append((url, path))
                } else {
                    let kind = FolderProjectItem.Kind(url: url, isPackage: values.isPackage == true)
                    leaves.append(.init(relativePath: path, name: name, kind: kind, children: nil))
                }
            }

            folders.sort { Self.precedes($0.url.lastPathComponent, $1.url.lastPathComponent) }
            leaves.sort { Self.precedes($0.name, $1.name) }
            var result: [FolderProjectItem] = []
            for (folder, path) in folders {
                // Recheck before descending because a directory can become a symlink after enumeration.
                guard folder.resolvingSymlinksInPath().path == folder.standardizedFileURL.path else {
                    isPartial = true
                    continue
                }
                let children = try scan(folder, relativeTo: path)
                let item = FolderProjectItem(relativePath: path, name: folder.lastPathComponent, kind: .folder,
                                             children: children)
                itemsByPath[path] = item
                result.append(item)
            }
            files.append(contentsOf: leaves)
            for item in leaves { itemsByPath[item.relativePath] = item }
            result.append(contentsOf: leaves)
            return result
        }

        private static func precedes(_ lhs: String, _ rhs: String) -> Bool {
            let order = lhs.localizedStandardCompare(rhs)
            return order == .orderedSame ? lhs < rhs : order == .orderedAscending
        }
    }
}

struct FolderProjectSearchMatch: Identifiable, Sendable {
    let item: FolderProjectItem
    let excerpt: String?
    let hit: FolderSearchHit?

    var id: String { item.id }

    init(item: FolderProjectItem, excerpt: String? = nil, hit: FolderSearchHit? = nil) {
        self.item = item
        self.excerpt = excerpt
        self.hit = hit
    }
}

struct FolderSearchHit: Sendable {
    static let options: String.CompareOptions = [.caseInsensitive, .diacriticInsensitive, .widthInsensitive]

    let text: String
    let before: String
    let after: String
    let range: NSRange

    func range(in source: String) -> NSRange? {
        if let candidate = Range(range, in: source), String(source[candidate]) == text { return range }
        return source.range(of: text, options: Self.options).map { NSRange($0, in: source) }
    }
}

struct FolderSearchRequest: Sendable {
    let id = UUID()
    let hit: FolderSearchHit
}

struct FolderProjectIndex: Sendable {
    let id = UUID()
    let indexedFileCount: Int
    let isPartial: Bool
    private let entries: [Entry]

    private struct Entry: Sendable {
        let item: FolderProjectItem
        let name: String
        let path: String
        let contents: String?
        /// Whether `contents` is the whole file rather than its beginning.
        var isComplete = true
    }

    private static let maxFileBytes = 1024 * 1024
    private static let maxIndexBytes = 48 * 1024 * 1024
    private static let resultLimit = 80

    static func build(for snapshot: FolderProjectSnapshot) throws -> Self {
        try Task.checkCancellation()
        let root = open(snapshot.root.path, O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC)
        guard root >= 0 else { throw CocoaError(.fileReadUnknown, userInfo: [NSURLErrorKey: snapshot.root]) }
        defer { close(root) }

        var remaining = maxIndexBytes
        var indexedFileCount = 0
        var isPartial = snapshot.isPartial
        var entries: [Entry] = []
        entries.reserveCapacity(snapshot.files.count)
        for (index, item) in snapshot.files.enumerated() {
            if index.isMultiple(of: 16) { try Task.checkCancellation() }
            var contents: String?
            var isComplete = true
            if item.kind == .markdown || item.kind == .text || item.kind == .table {
                let limit = min(remaining, maxFileBytes)
                if limit > 0, let handle = openTextFile(item.relativePath, in: root) {
                    defer { try? handle.close() }
                    do {
                        let bytes = try handle.read(upToCount: limit + 1) ?? Data()
                        if bytes.count > limit { isPartial = true; isComplete = false }
                        let body = Data(bytes.prefix(limit))
                        remaining -= body.count
                        contents = decode(body, isTruncated: bytes.count > limit)
                    } catch {
                        isPartial = true
                    }
                }
                if contents != nil { indexedFileCount += 1 } else { isPartial = true }
            }
            entries.append(Entry(item: item, name: fold(item.name), path: fold(item.relativePath), contents: contents,
                                 isComplete: isComplete))
        }
        return Self(indexedFileCount: indexedFileCount, isPartial: isPartial, entries: entries)
    }

    /// The indexed text of each Markdown file, for backlinks and page statistics.
    var markdownTexts: [(path: String, text: String)] {
        entries.compactMap { entry in
            guard entry.item.kind == .markdown, let text = entry.contents else { return nil }
            return (entry.item.relativePath, text)
        }
    }

    /// A Markdown file whose text differs between two readings of its folder.
    struct MarkdownChange: Sendable {
        let path: String
        let before: String
        /// Nil when the file is gone.
        let after: String?
    }

    /// The Markdown files whose text changed or went away by the time of
    /// `newer`, and the text of those that appeared. A file either reading
    /// holds only in part is left out: its change can't be told from the cut.
    func markdownChanges(to newer: Self) -> (changed: [MarkdownChange], created: [String: String]) {
        func texts(_ index: Self) -> [String: String?] {
            Dictionary(index.entries.lazy.filter { $0.item.kind == .markdown }
                .map { ($0.item.relativePath, $0.isComplete ? $0.contents : nil) }, uniquingKeysWith: { first, _ in first })
        }
        let old = texts(self), new = texts(newer)
        var changed: [MarkdownChange] = []
        for (path, text) in old {
            guard let before = text else { continue }
            guard let current = new[path] else {
                changed.append(.init(path: path, before: before, after: nil))
                continue
            }
            if let after = current, after.utf8.count != before.utf8.count || !after.utf8.elementsEqual(before.utf8) {
                changed.append(.init(path: path, before: before, after: after))
            }
        }
        return (changed, new.compactMapValues { $0 }.filter { old[$0.key] == nil })
    }

    func search(_ query: String, textOnly: Bool = false) -> [FolderProjectSearchMatch] {
        let words = query.split(whereSeparator: \.isWhitespace).map(String.init)
        guard !words.isEmpty else { return [] }
        let trimmedQuery = query.trimmingCharacters(in: .whitespacesAndNewlines)
        let keywords = words.map(Self.fold)
        let phrase = Self.fold(words.joined(separator: " "))
        var buckets = Array(repeating: [FolderProjectSearchMatch](), count: 4)
        for (index, entry) in entries.enumerated() {
            if index.isMultiple(of: 16), Task.isCancelled { return [] }
            let rank: Int
            var exactMatch: Range<String.Index>?
            if !textOnly && entry.name.hasPrefix(phrase) {
                rank = 0
            } else if !textOnly && keywords.allSatisfy({ entry.path.contains($0) }) {
                rank = 1
            } else if let body = entry.contents, let match = body.range(of: trimmedQuery, options: FolderSearchHit.options) {
                rank = 2
                exactMatch = match
            } else if let body = entry.contents, zip(words, keywords).allSatisfy({ word, keyword in
                (!textOnly && entry.path.contains(keyword)) || body.range(of: word, options: FolderSearchHit.options) != nil
            }) {
                rank = 3
            } else {
                continue
            }
            if buckets[rank].count >= Self.resultLimit { continue }
            if let body = entry.contents,
               let match = exactMatch ?? body.range(of: trimmedQuery, options: FolderSearchHit.options)
                   ?? words.lazy.compactMap({ body.range(of: $0, options: FolderSearchHit.options) }).first {
                let line = body.lineRange(for: match)
                let start = body.index(match.lowerBound, offsetBy: -42, limitedBy: line.lowerBound) ?? line.lowerBound
                let end = body.index(match.upperBound, offsetBy: 72, limitedBy: line.upperBound) ?? line.upperBound
                let hit = FolderSearchHit(text: String(body[match]), before: String(body[start..<match.lowerBound]),
                                          after: String(body[match.upperBound..<end]), range: NSRange(match, in: body))
                let excerpt = body[start..<end].split(whereSeparator: \.isWhitespace).joined(separator: " ")
                buckets[rank].append(.init(item: entry.item, excerpt: excerpt, hit: hit))
            } else {
                buckets[rank].append(.init(item: entry.item))
            }
        }
        return Array(buckets.lazy.flatMap { $0 }.prefix(Self.resultLimit))
    }

    func hit(at line: Int, in path: String) -> FolderSearchHit? {
        guard let body = entries.first(where: { $0.item.relativePath == path })?.contents else { return nil }
        return Self.hit(at: line, in: body)
    }

    static func hit(at line: Int, in body: String) -> FolderSearchHit? {
        guard line > 0 else { return nil }
        var start = body.startIndex
        for _ in 1..<line {
            guard start < body.endIndex else { return nil }
            start = body.lineRange(for: start..<start).upperBound
        }
        guard start < body.endIndex else { return nil }
        let bounds = body.lineRange(for: start..<start)
        let line = body[bounds].drop(while: \.isWhitespace).prefix(180)
        let content = line.prefix(while: { !$0.isNewline })
        guard !content.isEmpty else { return nil }
        return FolderSearchHit(text: String(content), before: "", after: "", range: NSRange(content.startIndex..<content.endIndex, in: body))
    }

    private static func fold(_ value: String) -> String {
        value.folding(options: FolderSearchHit.options, locale: Locale.current)
    }

    private static func decode(_ bytes: Data, isTruncated: Bool) -> String? {
        if bytes.starts(with: [0xff, 0xfe]) || bytes.starts(with: [0xfe, 0xff]) {
            return String(data: bytes, encoding: .utf16)
        }
        guard !bytes.prefix(4096).contains(0) else { return nil }
        if let text = String(data: bytes, encoding: .utf8) { return text }
        // A bounded read can end in the middle of a UTF-8 character.
        return isTruncated ? String(decoding: bytes, as: UTF8.self) : nil
    }

    static func openTextFile(_ path: String, in root: Int32) -> FileHandle? {
        let components = path.split(separator: "/", omittingEmptySubsequences: false)
        guard let file = components.last, components.allSatisfy({ !$0.isEmpty && $0 != "." && $0 != ".." }) else { return nil }
        var directory = root
        defer { if directory != root { close(directory) } }
        for component in components.dropLast() {
            let next = openat(directory, String(component), O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC)
            guard next >= 0 else { return nil }
            if directory != root { close(directory) }
            directory = next
        }
        // Resolve each component inside the selected directory, even if an entry changes during indexing.
        let descriptor = openat(directory, String(file), O_RDONLY | O_NOFOLLOW | O_CLOEXEC | O_NONBLOCK)
        guard descriptor >= 0 else { return nil }
        var info = stat()
        guard fstat(descriptor, &info) == 0, info.st_mode & S_IFMT == S_IFREG else {
            close(descriptor)
            return nil
        }
        return FileHandle(fileDescriptor: descriptor, closeOnDealloc: true)
    }
}
