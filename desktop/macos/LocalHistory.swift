import CryptoKit
import Foundation

/// Earlier versions of Markdown files, kept outside the project so that a
/// change made by another app, or a draft thrown away, can be taken back.
/// Each version is a complete file of its own: a damaged one costs only itself.
final class LocalHistory: @unchecked Sendable {
    /// Why a version was kept: what was about to happen to it.
    enum Origin: String, Sendable {
        case external, saved, overwritten, discarded, restored
    }

    struct Version: Identifiable, Hashable, Sendable {
        var id: URL { url }
        let date: Date
        let origin: Origin
        let byteCount: Int
        fileprivate let digest: String
        fileprivate let url: URL
    }

    static let preference = "localHistory"
    static var isEnabled: Bool { UserDefaults.standard.object(forKey: preference) as? Bool ?? true }
    /// Set once when the app starts. Tests leave it nil or use a folder of their own.
    static var shared: LocalHistory?

    static let lifetime: TimeInterval = 30 * 24 * 60 * 60
    static let sizeLimit = 200 * 1024 * 1024
    /// Typing saves the file every second or so; one version in this long is enough.
    static let savingInterval: TimeInterval = 10 * 60

    /// Hears about versions that could not be kept where nobody is asked.
    var onFailure: ((Error) -> Void)?

    /// The text a file was last known to have. `written` holds it when
    /// mdPress wrote it, since the folder's index can lag behind a save.
    private struct Known {
        var digest: String
        var written: Data?
    }

    private let directory: URL
    private let sizeLimit: Int
    private let isEnabled: @Sendable () -> Bool
    private let now: @Sendable () -> Date
    private let queue = DispatchQueue(label: "io.github.yeasy.mdpress.history", qos: .utility)
    private var known: [String: Known] = [:]
    private var lastSaving: [String: Date] = [:]
    private var totalBytes: Int?
    private var lastPruning = Date.distantPast

    init(directory: URL, sizeLimit: Int = LocalHistory.sizeLimit,
         isEnabled: @escaping @Sendable () -> Bool = { LocalHistory.isEnabled },
         now: @escaping @Sendable () -> Date = { Date() }) {
        self.directory = directory.standardizedFileURL
        self.sizeLimit = sizeLimit
        self.isEnabled = isEnabled
        self.now = now
    }

    static var standardDirectory: URL {
        URL.applicationSupportDirectory
            .appendingPathComponent(Bundle.main.bundleIdentifier ?? "io.github.yeasy.mdpress.desktop", isDirectory: true)
            .appendingPathComponent("History", isDirectory: true)
    }

    // MARK: Keeping versions

    /// Keeps `contents` as a version of `file`, unless it is what was kept last.
    func keep(_ contents: Data, of file: URL, origin: Origin) throws {
        guard isEnabled() else { return }
        try queue.sync { try store(Self.plain(contents), key: Self.key(for: file), origin: origin) }
    }

    /// A restore will remove the recovery file. Check that the exact text can
    /// be read back, even if the newest version already had the same digest.
    func keepDraftForRestore(_ text: String, of file: URL) throws -> Bool {
        guard isEnabled() else { return false }
        let contents = Data(text.utf8), key = Self.key(for: file)
        return try queue.sync {
            try store(contents, key: key, origin: .discarded)
            guard let saved = versions(in: folder(for: key)).first else { return false }
            return try Data(contentsOf: saved.url) == contents
        }
    }

    /// Keeps text that is thrown away without asking; a failure is only reported.
    func keepIfPossible(_ text: String, of file: URL, origin: Origin) {
        do { try keep(Data(text.utf8), of: file, origin: origin) } catch { onFailure?(error) }
    }

    /// Called just before mdPress replaces `previous` in `file`. A failure is
    /// reported and never stops the save.
    func willSave(_ file: URL, replacing previous: Data) {
        guard isEnabled() else { return }
        queue.sync {
            let key = Self.key(for: file), previous = Self.plain(previous), date = now()
            // What another app wrote is always kept. mdPress's own last save is
            // kept only now and then while the writer goes on typing.
            if let written = known[key]?.written, written == previous, let last = lastSaving[key],
               (0..<Self.savingInterval).contains(date.timeIntervalSince(last)) { return }
            attempt { try store(previous, key: key, origin: .saved) }
            lastSaving[key] = date
        }
    }

    /// Remembers what mdPress just wrote, so it is not taken for a change from outside.
    func didSave(_ file: URL, contents: Data) {
        let contents = Self.plain(contents)
        let known = isEnabled() ? Known(digest: Self.digest(contents), written: contents) : nil
        queue.sync { self.known[Self.key(for: file)] = known }
    }

    /// A project was read for the first time in a window: its files may have
    /// changed while nothing was watching them.
    func projectOpened(_ root: URL) {
        queue.async { [self] in
            let prefix = Self.key(for: root) + "/"
            known = known.filter { !$0.key.hasPrefix(prefix) }
        }
    }

    /// Keeps the earlier text of files that changed between two readings of a
    /// project, leaving out mdPress's own saves.
    func projectChanged(_ changes: [FolderProjectIndex.MarkdownChange], created: [String: String], in root: URL) {
        guard !changes.isEmpty else { return }
        queue.async { [self] in
            var created = created
            for change in changes {
                let file = root.appendingPathComponent(change.path)
                let key = Self.key(for: file)
                let before = Self.plain(Data(change.before.utf8))
                // A file being replaced can be missing for the moment its folder is read.
                let after = change.after.map { Data($0.utf8) } ?? (try? Data(contentsOf: file))
                guard let after else {
                    let last = known.removeValue(forKey: key)?.written ?? before
                    if let moved = created.first(where: { Self.plain(Data($0.value.utf8)) == last })?.key {
                        created[moved] = nil
                        move(key, to: Self.key(for: root.appendingPathComponent(moved)))
                    } else if isEnabled() {
                        attempt { try store(last, key: key, origin: .external) }
                    }
                    continue
                }
                let digest = Self.digest(Self.plain(after))
                let last = known[key]
                // Our own save, or a change another window already reported.
                if last?.digest == digest { continue }
                if last?.written == nil {
                    let earlier = Self.digest(before)
                    // Nothing changed, or another window has seen a newer text than this one started from.
                    if earlier == digest || last != nil && last?.digest != earlier { continue }
                }
                if isEnabled() { attempt { try store(last?.written ?? before, key: key, origin: .external) } }
                known[key] = Known(digest: digest, written: nil)
            }
        }
    }

    /// Keep the last project-wide edit as a list of version IDs. The content
    /// itself follows the same retention and size limits as single-file history.
    struct BatchItem: Codable {
        let source, before, after: String
        let count: Int
    }

    private struct Batch: Codable {
        let date: Date
        let files: [BatchItem]
    }

    private func batchURL(_ root: URL) -> URL {
        folder(for: Self.key(for: root)).appendingPathComponent("batch.json")
    }

    func rememberBatch(_ files: [(source: String, before: String, after: String, count: Int)], in root: URL) {
        guard !files.isEmpty, isEnabled() else { return }
        queue.sync {
            let url = batchURL(root)
            attempt {
                var records: [BatchItem] = []
                for file in files {
                    let contents = Data(file.before.utf8)
                    // willSave can coalesce rapid edits. Retain this exact version.
                    try store(contents, key: Self.key(for: root.appendingPathComponent(file.source)), origin: .saved)
                    records.append(BatchItem(source: file.source, before: Self.digest(contents),
                                             after: Self.digest(Data(file.after.utf8)), count: file.count))
                }
                try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true,
                                                        attributes: [.posixPermissions: 0o700])
                try JSONEncoder().encode(Batch(date: now(), files: records)).write(to: url, options: .atomic)
            }
        }
    }

    func lastBatch(in root: URL) -> [BatchItem] {
        guard isEnabled() else { return [] }
        return queue.sync {
            guard let data = try? Data(contentsOf: batchURL(root)), let batch = try? JSONDecoder().decode(Batch.self, from: data),
                  now().timeIntervalSince(batch.date) <= Self.lifetime else { return [] }
            return batch.files
        }
    }

    func previousText(for item: BatchItem, file: URL, current: String) -> String? {
        guard isEnabled(), item.after == Self.digest(Data(current.utf8)),
              let previous = versions(of: file).first(where: { $0.digest == item.before }) else { return nil }
        return text(of: previous)
    }

    /// A second window can have recorded another batch while the review
    /// was open. Forget only matching revisions that this undo restored.
    func didUndo(_ restored: [(source: String, before: String, after: String)], in root: URL) {
        guard !restored.isEmpty else { return }
        let restored = Dictionary(grouping: restored, by: \.source)
        queue.sync {
            let url = batchURL(root)
            guard let data = try? Data(contentsOf: url), let batch = try? JSONDecoder().decode(Batch.self, from: data) else { return }
            let pending = batch.files.filter { item in
                restored[item.source]?.contains { file in
                    item.before == Self.digest(Data(file.after.utf8)) && item.after == Self.digest(Data(file.before.utf8))
                } != true
            }
            guard pending.count < batch.files.count else { return }
            attempt {
                if pending.isEmpty {
                    try FileManager.default.removeItem(at: url)
                } else {
                    try JSONEncoder().encode(Batch(date: batch.date, files: pending)).write(to: url, options: .atomic)
                }
            }
        }
    }

    // MARK: Reading versions

    /// The versions of `file`, newest first.
    func versions(of file: URL) -> [Version] {
        queue.sync { versions(in: folder(for: Self.key(for: file))) }
    }

    /// The text of a version, or nil if it is damaged or gone.
    func text(of version: Version) -> String? {
        guard let data = try? Data(contentsOf: version.url), Self.digest(data) == version.digest else { return nil }
        return String(data: data, encoding: .utf8)
    }

    func removeAll() throws {
        try queue.sync {
            totalBytes = nil
            lastSaving = [:]
            guard FileManager.default.fileExists(atPath: directory.path) else { return }
            try FileManager.default.removeItem(at: directory)
        }
    }

    /// Removes versions past their time, then the oldest ones over the size limit.
    func prune() {
        queue.async { [self] in removeOldVersions() }
    }

    /// Waits for changes reported so far. For tests.
    func waitUntilIdle() { queue.sync {} }

    // MARK: Storage

    private func attempt(_ work: () throws -> Void) {
        do { try work() } catch { onFailure?(error) }
    }

    private func store(_ contents: Data, key: String, origin: Origin) throws {
        guard !contents.isEmpty || origin == .discarded else { return }
        let folder = folder(for: key)
        let digest = Self.digest(contents)
        let newest = versions(in: folder).first
        guard newest?.digest != digest else { return }
        let manager = FileManager.default
        try manager.createDirectory(at: folder, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        // Two versions in one millisecond still keep their order.
        var stamp = Int64(now().timeIntervalSince1970 * 1000)
        if let newest { stamp = max(stamp, Self.stamp(newest.date) + 1) }
        let file = folder.appendingPathComponent("\(stamp)-\(origin.rawValue)-\(digest).md")
        try contents.write(to: file, options: .atomic)
        try manager.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
        totalBytes = totalBytes.map { $0 + contents.count }
        if (totalBytes ?? .max) > sizeLimit || now().timeIntervalSince(lastPruning) > 60 * 60 { removeOldVersions() }
    }

    private func move(_ key: String, to newKey: String) {
        let source = folder(for: key), destination = folder(for: newKey)
        lastSaving[newKey] = lastSaving.removeValue(forKey: key)
        for version in versions(in: source) {
            attempt {
                try FileManager.default.createDirectory(at: destination, withIntermediateDirectories: true,
                                                        attributes: [.posixPermissions: 0o700])
                try FileManager.default.moveItem(at: version.url,
                                                 to: destination.appendingPathComponent(version.url.lastPathComponent))
            }
        }
        rmdir(source.path)
    }

    private func versions(in folder: URL) -> [Version] {
        let files = (try? FileManager.default.contentsOfDirectory(at: folder, includingPropertiesForKeys: [.fileSizeKey])) ?? []
        return files.compactMap { url in
            let parts = url.deletingPathExtension().lastPathComponent.split(separator: "-")
            guard url.pathExtension == "md", parts.count == 3, let stamp = Int64(parts[0]),
                  let origin = Origin(rawValue: String(parts[1])) else { return nil }
            return Version(date: Date(timeIntervalSince1970: Double(stamp) / 1000), origin: origin,
                           byteCount: (try? url.resourceValues(forKeys: [.fileSizeKey]))?.fileSize ?? 0,
                           digest: String(parts[2]), url: url)
        }.sorted { $0.date > $1.date }
    }

    private func removeOldVersions() {
        lastPruning = now()
        let folders = (try? FileManager.default.contentsOfDirectory(at: directory, includingPropertiesForKeys: nil)) ?? []
        var remaining = folders.flatMap(versions(in:)).sorted { $0.date < $1.date }[...]
        var total = remaining.reduce(0) { $0 + $1.byteCount }
        let oldest = now().addingTimeInterval(-Self.lifetime)
        while let version = remaining.first, version.date < oldest || total > sizeLimit {
            remaining.removeFirst()
            attempt { try FileManager.default.removeItem(at: version.url) }
            total -= version.byteCount
        }
        totalBytes = total
        // Only an empty folder can be removed this way.
        for folder in folders {
            let batch = folder.appendingPathComponent("batch.json")
            if let stamp = try? batch.resourceValues(forKeys: [.contentModificationDateKey]).contentModificationDate, stamp < oldest {
                try? FileManager.default.removeItem(at: batch)
            }
            rmdir(folder.path)
        }
    }

    private func folder(for key: String) -> URL {
        directory.appendingPathComponent(Self.digest(Data(key.utf8)), isDirectory: true)
    }

    /// The same file has one key however it was reached, even after it is deleted.
    private static func key(for file: URL) -> String {
        let file = file.standardizedFileURL
        return file.deletingLastPathComponent().resolvingSymlinksInPath().appendingPathComponent(file.lastPathComponent).path
    }

    /// The byte order mark belongs to the file on disk, not to its text.
    private static func plain(_ data: Data) -> Data {
        data.starts(with: [0xEF, 0xBB, 0xBF]) ? Data(data.dropFirst(3)) : data
    }

    private static func stamp(_ date: Date) -> Int64 { Int64((date.timeIntervalSince1970 * 1000).rounded()) }

    private static func digest(_ data: Data) -> String {
        SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
    }
}
