import CryptoKit
import Darwin
import Foundation

/// The preview a book had when it was last built. Opening the book shows it at
/// once instead of building the same pages again; `isCurrent` then says
/// whether a file changed in the meantime and a build is due.
///
/// Previews live beside the engine's own caches, so `mdpress cache` lists and
/// clears them. They are APFS clones: a preview shares its disk space with the
/// pages being read, and its pictures with the book. A volume that cannot
/// clone keeps none. The indexes the app made of the pages are kept beside
/// them, so they need not be made again either.
struct SavedPreview: Sendable {
    /// The pages, in a temporary folder of their own that the reader deletes.
    let site: URL
    private let record: Record

    private struct Record: Codable, Sendable {
        var format = 1
        /// The engine that built the pages and the language of their controls.
        let engine: String
        let language: String
        /// What the pages were built from, or nil when that could not be told
        /// for certain, so the book has to be built again.
        let inputs: String?
        /// The names and sizes of the pages, to notice a damaged copy.
        let pages: String
        let bytes: Int64
    }

    private static let siteName = "Reader"
    private static let recordName = "preview.json"
    private static let maxCount = 20
    private static let maxBytes: Int64 = 512 << 20
    private static let maxAge: TimeInterval = 30 * 24 * 60 * 60

    /// Takes out the preview of a book, or returns nil when there is none this
    /// engine built in this language.
    static func open(_ book: URL, engine: URL, language: String, in store: URL? = store()) -> Self? {
        guard let store, isPrivate(store), let engine = identity(of: engine) else { return nil }
        let entry = entry(for: book, language: language, in: store)
        let folder = FileManager.default.temporaryDirectory
            .appendingPathComponent("mdpress-\(UUID().uuidString)", isDirectory: true)
        guard clonefile(entry.path, folder.path, UInt32(CLONE_NOFOLLOW)) == 0 else { return nil }
        let site = folder.appendingPathComponent(siteName, isDirectory: true)
        guard let data = try? Data(contentsOf: folder.appendingPathComponent(recordName)),
              let record = try? JSONDecoder().decode(Record.self, from: data), record.format == 1,
              record.engine == engine, record.language == language,
              FileListing(site, times: false)?.digest == record.pages else {
            try? FileManager.default.removeItem(at: folder)
            try? FileManager.default.removeItem(at: entry)
            return nil
        }
        utimes(entry.path, nil)
        return Self(site: site, record: record)
    }

    /// Whether a new build would make the same pages.
    func isCurrent(for book: URL) -> Bool {
        guard let inputs = record.inputs else { return false }
        return BookInputs(book)?.digest == inputs
    }

    /// Keeps a copy of the preview an engine finished for a book. `started` is
    /// when that build began: if a file changed since, the pages may hold
    /// either version of it.
    static func save(_ site: URL, of book: URL, engine: URL, language: String, started: Date, provisional: Bool,
                     in store: URL? = store()) {
        guard let store, isPrivate(store.deletingLastPathComponent()), let engine = identity(of: engine),
              let pages = FileListing(site, times: false), pages.bytes <= maxBytes / 2 else { return }
        let inputs = provisional ? nil : BookInputs(book).flatMap { $0.changed < started ? $0.digest : nil }
        let record = Record(engine: engine, language: language, inputs: inputs, pages: pages.digest, bytes: pages.bytes)
        let files = FileManager.default
        let folder = store.appendingPathComponent(".new-\(UUID().uuidString)", isDirectory: true)
        defer { try? files.removeItem(at: folder) }
        do {
            try files.createDirectory(at: folder, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
            guard clonefile(site.path, folder.appendingPathComponent(siteName).path, UInt32(CLONE_NOFOLLOW)) == 0 else { return }
            try JSONEncoder().encode(record).write(to: folder.appendingPathComponent(recordName))
        } catch {
            return
        }
        // Another window may be reading the entry: swap it whole.
        let entry = entry(for: book, language: language, in: store)
        // A build that changed no text can keep the indexes made for the last one.
        let earlier = hasSameText(site, entry.appendingPathComponent(siteName)) ? indexes(in: entry) : []
        for index in indexes(in: site.deletingLastPathComponent()) + earlier {
            clonefile(index.path, folder.appendingPathComponent(index.lastPathComponent).path, UInt32(CLONE_NOFOLLOW))
        }
        if renamex_np(folder.path, entry.path, UInt32(RENAME_SWAP)) != 0 {
            _ = renamex_np(folder.path, entry.path, UInt32(RENAME_EXCL))
        }
        prune(store)
    }

    /// Adds the indexes made beside a preview to the saved copy of its pages.
    static func addIndexes(of site: URL, to book: URL, language: String, in store: URL? = store()) {
        guard let store, isPrivate(store) else { return }
        let files = FileManager.default
        let entry = entry(for: book, language: language, in: store)
        // The saved copy may already be of a later build.
        guard hasSameText(site, entry.appendingPathComponent(siteName)) else { return }
        for index in indexes(in: site.deletingLastPathComponent()) {
            let kept = entry.appendingPathComponent(index.lastPathComponent)
            guard !files.contentsEqual(atPath: index.path, andPath: kept.path) else { continue }
            let copy = entry.appendingPathComponent(".new-\(UUID().uuidString)")
            if clonefile(index.path, copy.path, UInt32(CLONE_NOFOLLOW)) != 0 || rename(copy.path, kept.path) != 0 {
                try? files.removeItem(at: copy)
            }
        }
    }

    /// Whether an index made for one preview's text also fits the other's.
    private static func hasSameText(_ first: URL, _ second: URL) -> Bool {
        FileManager.default.contentsEqual(atPath: first.appendingPathComponent("search-index.json").path,
                                          andPath: second.appendingPathComponent("search-index.json").path)
    }

    /// The index files beside a preview's pages.
    private static func indexes(in folder: URL) -> [URL] {
        let files = try? FileManager.default.contentsOfDirectory(at: folder, includingPropertiesForKeys: [.fileSizeKey])
        return files?.filter { $0.pathExtension == "index" } ?? []
    }

    /// Whether two previews hold the same pages, so one need not replace the
    /// other under the reader.
    static func isSame(_ first: URL, _ second: URL) -> Bool {
        FileManager.default.contentsEqual(atPath: first.path, andPath: second.path)
    }

    /// Forgets the previews of one book, or of every book.
    static func remove(_ book: URL? = nil, in store: URL? = store()) {
        guard let store, isPrivate(store) else { return }
        if let book {
            for language in ["en", "zh-Hans"] {
                try? FileManager.default.removeItem(at: entry(for: book, language: language, in: store))
            }
        } else {
            try? FileManager.default.removeItem(at: store)
        }
    }

    /// The folder of saved previews in the engine's cache, or nil when caching
    /// is turned off.
    static func store(environment: [String: String] = ProcessInfo.processInfo.environment) -> URL? {
        let off = environment["MDPRESS_DISABLE_CACHE"]?.trimmingCharacters(in: .whitespaces).lowercased() ?? ""
        guard !["1", "true", "yes", "on"].contains(off) else { return nil }
        let custom = environment["MDPRESS_CACHE_DIR"]?.trimmingCharacters(in: .whitespaces) ?? ""
        let root = custom.isEmpty ? URL.cachesDirectory.appendingPathComponent("mdpress", isDirectory: true)
            : URL(fileURLWithPath: custom, isDirectory: true)
        return root.appendingPathComponent("reader-previews", isDirectory: true)
    }

    private static func entry(for book: URL, language: String, in store: URL) -> URL {
        let key = SHA256.hash(data: Data("\(book.path)\0\(language)".utf8)).prefix(16)
        return store.appendingPathComponent(key.map { String(format: "%02x", $0) }.joined(), isDirectory: true)
    }

    private static func identity(of engine: URL) -> String? {
        var info = stat()
        guard stat(engine.path, &info) == 0 else { return nil }
        return "\(engine.path)|\(info.st_ino)|\(info.st_size)|\(info.st_mtimespec.tv_sec).\(info.st_mtimespec.tv_nsec)"
    }

    /// Only a folder nobody else can write to may supply pages to show.
    private static func isPrivate(_ folder: URL) -> Bool {
        var info = stat()
        return lstat(folder.path, &info) == 0 && info.st_mode & S_IFMT == S_IFDIR && info.st_uid == getuid()
            && info.st_mode & 0o022 == 0
    }

    private static func prune(_ store: URL) {
        let files = FileManager.default
        guard let folders = try? files.contentsOfDirectory(at: store, includingPropertiesForKeys: [.contentModificationDateKey])
        else { return }
        let entries = folders.map { folder in
            (folder, used: (try? folder.resourceValues(forKeys: [.contentModificationDateKey]).contentModificationDate) ?? .distantPast)
        }.sorted { $0.used > $1.used }
        var count = 0
        var bytes: Int64 = 0
        for (folder, used) in entries {
            let age = -used.timeIntervalSinceNow
            if folder.lastPathComponent.hasPrefix(".") {
                // Left by a copy that did not finish.
                if age > 60 * 60 { try? files.removeItem(at: folder) }
                continue
            }
            let record = (try? Data(contentsOf: folder.appendingPathComponent(recordName)))
                .flatMap { try? JSONDecoder().decode(Record.self, from: $0) }
            count += 1
            bytes += record?.bytes ?? 0
            for index in indexes(in: folder) {
                bytes += Int64((try? index.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? 0)
            }
            if record == nil || count > maxCount || bytes > maxBytes || age > maxAge { try? files.removeItem(at: folder) }
        }
    }
}

/// Everything a preview is built from, reduced to one digest. The engine reads
/// a book's files, the pictures its languages share beside LANGS.md, and what
/// git says about the author and version.
struct BookInputs {
    let digest: String
    /// When a file last changed, or a folder last gained or lost one.
    let changed: Date

    /// Returns nil when the book reaches files that cannot be followed.
    init?(_ book: URL) {
        let book = book.resolvingSymlinksInPath()
        var folder = book
        var parent = book.deletingLastPathComponent()
        while parent.path != "/" {
            if access(parent.appendingPathComponent("LANGS.md").path, F_OK) == 0 {
                folder = parent
                break
            }
            parent.deleteLastPathComponent()
        }
        guard let files = FileListing(folder, times: true) else { return nil }
        var hash = SHA256()
        hash.update(data: Data("\(folder.path)\0\(book.path)\0\(files.digest)\0".utf8))
        var repository = book
        while true {
            let git = repository.appendingPathComponent(".git")
            var info = stat()
            if lstat(git.path, &info) == 0 {
                // A worktree or submodule keeps its data elsewhere.
                guard info.st_mode & S_IFMT == S_IFDIR else { return nil }
                for name in ["HEAD", "config", "packed-refs", "logs/HEAD", "refs/tags", "reftable/tables.list"] {
                    hash.update(data: Data(FileListing.stamp(git.appendingPathComponent(name).path).utf8))
                }
                break
            }
            if repository.path == "/" { break }
            repository.deleteLastPathComponent()
        }
        for file in ["\(NSHomeDirectory())/.gitconfig", "\(NSHomeDirectory())/.config/git/config", "/etc/gitconfig"] {
            hash.update(data: Data(FileListing.stamp(file).utf8))
        }
        digest = hash.finalize().map { String(format: "%02x", $0) }.joined()
        changed = files.changed
    }
}

/// The files below a folder, reduced to one digest without reading them.
struct FileListing {
    private static let limit = 100_000
    let digest: String
    private(set) var bytes: Int64 = 0
    private(set) var changed = Date.distantPast

    /// Lists names and sizes and, with `times`, which file each one is and
    /// when it last changed. Returns nil for a folder that cannot be read in
    /// full, or that links to a folder elsewhere.
    init?(_ folder: URL, times: Bool) {
        let root = folder.resolvingSymlinksInPath().path
        guard let path = strdup(root) else { return nil }
        defer { free(path) }
        var paths: [UnsafeMutablePointer<CChar>?] = [path, nil]
        guard let tree = fts_open(&paths, FTS_PHYSICAL | FTS_NOCHDIR, nil) else { return nil }
        defer { fts_close(tree) }
        let prefix = root.utf8.count
        // A folder lists its files in no fixed order, so every entry gets a
        // digest of its own and combining them does not depend on the order.
        var combined = [UInt8](repeating: 0, count: SHA256.byteCount)
        var count = 0
        errno = 0
        while let entry = fts_read(tree) {
            let kind = Int32(entry.pointee.fts_info)
            if kind == FTS_DP { continue }
            guard kind != FTS_DNR, kind != FTS_ERR, kind != FTS_NS, let info = entry.pointee.fts_statp?.pointee else { return nil }
            let path = entry.pointee.fts_path!
            let name = strrchr(path, 47).map { $0 + 1 } ?? path
            if entry.pointee.fts_level > 0 {
                if strcmp(name, ".DS_Store") == 0 { continue }
                if times, strcmp(name, ".git") == 0 {
                    fts_set(tree, entry, FTS_SKIP)
                    continue
                }
            }
            count += 1
            guard count <= Self.limit else { return nil }
            if times {
                let time = info.st_ctimespec
                changed = max(changed, Date(timeIntervalSince1970: Double(time.tv_sec) + Double(time.tv_nsec) / 1e9))
            }
            var hash = SHA256()
            hash.update(bufferPointer: UnsafeRawBufferPointer(start: path + prefix, count: strlen(path) - prefix + 1))
            var values: [Int64] = [Int64(kind)]
            if kind == FTS_F {
                bytes += info.st_size
                values.append(info.st_size)
                if times { values += Self.values(info) }
            }
            values.withUnsafeBytes { hash.update(bufferPointer: $0) }
            if kind == FTS_SL || kind == FTS_SLNONE {
                guard let target = Self.target(of: path, below: root) else { return nil }
                hash.update(data: Data(target.utf8))
            }
            for (index, byte) in hash.finalize().enumerated() { combined[index] ^= byte }
        }
        guard errno == 0 else { return nil }
        digest = combined.map { String(format: "%02x", $0) }.joined()
    }

    /// Identifies one file as it is now.
    static func stamp(_ path: String) -> String {
        var info = stat()
        return stat(path, &info) == 0 ? "\(info.st_size) \(values(info));" : "none;"
    }

    private static func values(_ info: stat) -> [Int64] {
        [Int64(bitPattern: info.st_ino), Int64(info.st_mtimespec.tv_sec), Int64(info.st_mtimespec.tv_nsec),
         Int64(info.st_ctimespec.tv_sec), Int64(info.st_ctimespec.tv_nsec)]
    }

    /// Describes what a link leads to. Files below `root` are listed anyway;
    /// one elsewhere is identified here, and a folder elsewhere gives nil.
    private static func target(of link: UnsafePointer<CChar>, below root: String) -> String? {
        guard let resolved = realpath(link, nil) else { return "missing;" }
        defer { free(resolved) }
        let path = String(cString: resolved)
        if path == root || path.hasPrefix(root + "/"), !path.contains("/.git/") { return path }
        var info = stat()
        guard stat(path, &info) == 0, info.st_mode & S_IFMT == S_IFREG else { return nil }
        return path + stamp(path)
    }
}
