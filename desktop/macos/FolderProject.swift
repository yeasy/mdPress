import Darwin
import Foundation

struct FolderProjectItem: Identifiable, Hashable, Sendable {
    enum Kind: Hashable, Sendable {
        case folder, markdown, text, pdf, other

        fileprivate init(url: URL, isPackage: Bool) {
            if isPackage {
                self = .other
            } else {
                switch url.pathExtension.lowercased() {
                case "md", "markdown": self = .markdown
                case "txt", "text": self = .text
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

    func item(at relativePath: String) -> FolderProjectItem? {
        itemsByPath[relativePath]
    }

    func fileURL(for relativePath: String) -> URL? {
        guard let item = item(at: relativePath), item.kind != .folder else { return nil }
        let url = root.appendingPathComponent(relativePath).standardizedFileURL
        guard url.resolvingSymlinksInPath().path == url.path,
              let values = try? url.resourceValues(forKeys: [.isRegularFileKey, .isPackageKey]),
              values.isRegularFile == true || values.isPackage == true else { return nil }
        return url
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
        if rootFiles.contains("LANGS.md") {
            bookCandidate = .multilingual
        } else if !rootFiles.isDisjoint(with: ["book.yaml", "book.json", "SUMMARY.md"]) {
            bookCandidate = .book
        } else {
            bookCandidate = .none
        }
        return Self(root: root, items: items, bookCandidate: bookCandidate, isPartial: scanner.isPartial,
                    files: scanner.files, itemsByPath: scanner.itemsByPath)
    }

    private struct Scanner {
        private static let excludedDirectories: Set<String> = ["_book", "node_modules", "vendor", "__MACOSX"]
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
                if isFolder && Self.excludedDirectories.contains(name) { continue }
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

    var id: String { item.id }
}

struct FolderProjectIndex: Sendable {
    let indexedFileCount: Int
    let isPartial: Bool
    private let entries: [Entry]

    private struct Entry: Sendable {
        let item: FolderProjectItem
        let name: String
        let path: String
        let contents: String?
    }

    private static let searchOptions: String.CompareOptions = [.caseInsensitive, .diacriticInsensitive, .widthInsensitive]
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
            if item.kind == .markdown || item.kind == .text {
                let limit = min(remaining, maxFileBytes)
                if limit > 0, let handle = openTextFile(item.relativePath, in: root) {
                    defer { try? handle.close() }
                    do {
                        let bytes = try handle.read(upToCount: limit + 1) ?? Data()
                        if bytes.count > limit { isPartial = true }
                        let body = Data(bytes.prefix(limit))
                        remaining -= body.count
                        contents = decode(body, isTruncated: bytes.count > limit)
                    } catch {
                        isPartial = true
                    }
                }
                if contents != nil { indexedFileCount += 1 } else { isPartial = true }
            }
            entries.append(Entry(item: item, name: fold(item.name), path: fold(item.relativePath), contents: contents))
        }
        return Self(indexedFileCount: indexedFileCount, isPartial: isPartial, entries: entries)
    }

    func search(_ query: String) -> [FolderProjectSearchMatch] {
        let words = query.split(whereSeparator: \.isWhitespace).map(String.init)
        guard !words.isEmpty else { return [] }
        let trimmedQuery = query.trimmingCharacters(in: .whitespacesAndNewlines)
        let keywords = words.map(Self.fold)
        let phrase = Self.fold(words.joined(separator: " "))
        var buckets = Array(repeating: [FolderProjectSearchMatch](), count: 4)
        for (index, entry) in entries.enumerated() {
            if index.isMultiple(of: 16), Task.isCancelled { return [] }
            let rank: Int
            if entry.name.hasPrefix(phrase) {
                rank = 0
            } else if keywords.allSatisfy({ entry.path.contains($0) }) {
                rank = 1
            } else if let body = entry.contents, body.range(of: trimmedQuery, options: Self.searchOptions) != nil {
                rank = 2
            } else if let body = entry.contents, zip(words, keywords).allSatisfy({ word, keyword in
                entry.path.contains(keyword) || body.range(of: word, options: Self.searchOptions) != nil
            }) {
                rank = 3
            } else {
                continue
            }
            if buckets[rank].count >= Self.resultLimit { continue }
            let excerpt = entry.contents.flatMap { Self.excerpt(from: $0, matching: words) }
            buckets[rank].append(.init(item: entry.item, excerpt: excerpt))
        }
        return Array(buckets.lazy.flatMap { $0 }.prefix(Self.resultLimit))
    }

    private static func fold(_ value: String) -> String {
        value.folding(options: searchOptions, locale: Locale.current)
    }

    private static func excerpt(from text: String, matching words: [String]) -> String? {
        guard let match = words.lazy.compactMap({ text.range(of: $0, options: searchOptions) }).first else { return nil }
        let start = text.index(match.lowerBound, offsetBy: -42, limitedBy: text.startIndex) ?? text.startIndex
        let end = text.index(start, offsetBy: 148, limitedBy: text.endIndex) ?? text.endIndex
        let body = text[start..<end].split(whereSeparator: \.isWhitespace).joined(separator: " ")
        return (start == text.startIndex ? "" : "…") + body + (end == text.endIndex ? "" : "…")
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

    private static func openTextFile(_ path: String, in root: Int32) -> FileHandle? {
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
