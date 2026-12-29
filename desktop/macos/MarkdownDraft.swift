import Foundation
import CryptoKit
import Darwin

struct MarkdownDraft: Codable, Sendable {
    static let autosavePreference = "markdownAutosave"
    /// Whether the Markdown source shows line numbers. Off by default.
    static let lineNumbersPreference = "markdownLineNumbers"
    /// Whether the live Markdown editor takes Vim keys. Off by default.
    static let vimModePreference = "markdownVimMode"

    enum Issue: Error {
        case unsupportedEncoding, tooLarge, changedOnDisk, invalidLocation
    }

    var text: String
    private var savedText: String
    private let hasBOM: Bool
    private let usesCRLF: Bool
    private static let bom: [UInt8] = [0xEF, 0xBB, 0xBF]
    private static let byteLimit = 8 * 1024 * 1024

    var savedVersion: String { savedText }
    var isDirty: Bool { !text.utf8.elementsEqual(savedText.utf8) }
    var supportsLivePreview: Bool { usesCRLF || !savedText.utf8.contains(13) }
    var liveText: String { usesCRLF ? text.replacingOccurrences(of: "\r\n", with: "\n") : text }
    var fitsRecovery: Bool { text.utf8.count <= Self.byteLimit }

    func hasSameRevision(as disk: MarkdownDraft) -> Bool { data(for: savedText) == disk.data(for: disk.savedText) }

    func matchesDisk(_ disk: MarkdownDraft) -> Bool { data(for: text) == disk.data(for: disk.savedText) }

    mutating func updateFromLivePreview(_ value: String) {
        text = usesCRLF ? value.replacingOccurrences(of: "\n", with: "\r\n") : value
    }

    func liveSearch(_ request: FolderSearchRequest) -> FolderSearchRequest {
        guard usesCRLF, let range = request.hit.range(in: text) else { return request }
        let source = text as NSString
        let prefix = source.substring(to: range.location).replacingOccurrences(of: "\r\n", with: "\n")
        let match = source.substring(with: range).replacingOccurrences(of: "\r\n", with: "\n")
        let adjusted = NSRange(location: prefix.utf16.count, length: match.utf16.count)
        return FolderSearchRequest(hit: FolderSearchHit(text: match, before: request.hit.before,
                                                        after: request.hit.after, range: adjusted))
    }

    init() {
        text = ""
        savedText = ""
        hasBOM = false
        usesCRLF = false
    }

    init(contentsOf url: URL) throws {
        try Task.checkCancellation()
        let data = try Self.read(url)
        hasBOM = data.starts(with: Self.bom)
        let bytes = hasBOM ? data.dropFirst(Self.bom.count) : data
        guard let decoded = String(bytes: bytes, encoding: .utf8) else { throw Issue.unsupportedEncoding }
        let otherLines = decoded.replacingOccurrences(of: "\r\n", with: "")
        usesCRLF = decoded.contains("\r\n") && !otherLines.utf8.contains(10) && !otherLines.utf8.contains(13)
        text = decoded
        savedText = decoded
    }

    static func create(at url: URL, in root: URL, contents: String = "") throws -> String {
        let target = url.standardizedFileURL
        let parent = target.deletingLastPathComponent()
        let rootPath = root.standardizedFileURL.path
        let prefix = rootPath.hasSuffix("/") ? rootPath : rootPath + "/"
        guard target.path.hasPrefix(prefix), !target.lastPathComponent.hasPrefix("."),
              ["md", "markdown"].contains(target.pathExtension.lowercased()),
              parent.resolvingSymlinksInPath().path == parent.path else { throw Issue.invalidLocation }
        try Data(contents.utf8).write(to: target, options: .withoutOverwriting)
        return String(target.path.dropFirst(prefix.count))
    }

    @discardableResult
    mutating func save(to url: URL, replacing diskRevision: MarkdownDraft? = nil) throws -> ReaderSourceMonitor.Revision? {
        guard isDirty else { return nil }
        let previous = diskRevision.map { $0.data(for: $0.savedText) } ?? data(for: savedText)
        let next = data(for: text)
        guard next.count <= Self.byteLimit else { throw Issue.tooLarge }
        var coordinationError: NSError?
        var result: Result<ReaderSourceMonitor.Revision, Error>?
        NSFileCoordinator().coordinate(writingItemAt: url, options: .forReplacing, error: &coordinationError) { destination in
            result = Result {
                guard try Self.read(destination) == previous else { throw Issue.changedOnDisk }
                guard FileManager.default.isWritableFile(atPath: destination.path) else {
                    throw CocoaError(.fileWriteNoPermission, userInfo: [NSURLErrorKey: destination])
                }
                LocalHistory.shared?.willSave(url, replacing: previous)
                try next.write(to: destination, options: .atomic)
                LocalHistory.shared?.didSave(url, contents: next)
                return try Self.verifiedSavedRevision(at: destination, matching: next)
            }
        }
        if let coordinationError { throw coordinationError }
        guard let result else { throw CocoaError(.fileWriteUnknown) }
        let revision = try result.get()
        savedText = text
        return revision
    }

    static func verifiedSavedRevision(at url: URL, matching contents: Data) throws -> ReaderSourceMonitor.Revision {
        // A writer outside file coordination may supersede our atomic write.
        guard let revision = ReaderSourceMonitor.Revision.read(at: url), (try? read(url)) == contents,
              ReaderSourceMonitor.Revision.read(at: url) == revision else { throw Issue.changedOnDisk }
        return revision
    }

    func saveCopy(to url: URL) throws {
        try data(for: text).write(to: url, options: .withoutOverwriting)
    }

    mutating func saveNew(to url: URL) throws {
        guard fitsRecovery else { throw Issue.tooLarge }
        try saveCopy(to: url)
        savedText = text
    }

    private func data(for source: String) -> Data {
        var data = hasBOM ? Data(Self.bom) : Data()
        let text = usesCRLF ? source.replacingOccurrences(of: "\r\n", with: "\n")
                                    .replacingOccurrences(of: "\n", with: "\r\n") : source
        data.append(contentsOf: text.utf8)
        return data
    }

    private static func read(_ url: URL) throws -> Data {
        let path = url.standardizedFileURL
        guard path.resolvingSymlinksInPath().path == path.path,
              try path.resourceValues(forKeys: [.isRegularFileKey]).isRegularFile == true else {
            throw CocoaError(.fileReadUnknown, userInfo: [NSURLErrorKey: url])
        }
        let file = try FileHandle(forReadingFrom: path)
        defer { try? file.close() }
        let data = try file.read(upToCount: byteLimit + 1) ?? Data()
        guard data.count <= byteLimit else { throw Issue.tooLarge }
        return data
    }
}

struct MarkdownDraftRecovery: Sendable {
    final class Owner: Sendable {
        fileprivate let id = UUID()
        fileprivate let allowsAutomaticRecovery: Bool
        fileprivate let lease: Int32

        init(allowsAutomaticRecovery: Bool = true) {
            self.allowsAutomaticRecovery = allowsAutomaticRecovery
            let path = Self.leasePath(for: id)
            let descriptor = open(path, O_RDWR | O_CREAT | O_EXCL | O_CLOEXEC | O_NOFOLLOW, 0o600)
            if descriptor >= 0, flock(descriptor, LOCK_EX | LOCK_NB) != 0 {
                close(descriptor)
                unlink(path)
                lease = -1
            } else {
                lease = descriptor
            }
        }

        deinit {
            guard lease >= 0 else { return }
            close(lease)
            unlink(Self.leasePath(for: id))
        }

        fileprivate static func isActive(_ id: UUID) -> Bool {
            let path = leasePath(for: id)
            let descriptor = open(path, O_RDONLY | O_CLOEXEC | O_NOFOLLOW)
            guard descriptor >= 0 else { return errno != ENOENT }
            defer { close(descriptor) }
            // A process that crashes leaves its draft files and releases its lease.
            guard flock(descriptor, LOCK_EX | LOCK_NB) == 0 else { return true }
            unlink(path)
            return false
        }

        private static func leasePath(for id: UUID) -> String {
            FileManager.default.temporaryDirectory.appendingPathComponent("mdpress-draft-\(id.uuidString).lock").path
        }
    }

    struct Candidate: Identifiable, Sendable {
        var id: URL { url }
        let modificationDate: Date
        fileprivate let url: URL
    }

    private static let maxRecordBytes = 48 * 1024 * 1024
    private let directory: URL
    private let owner: Owner?

    init(root: URL, storage: URL? = nil, owner: Owner? = nil) {
        let storage = storage ?? URL.applicationSupportDirectory
            .appendingPathComponent(Bundle.main.bundleIdentifier ?? "io.github.yeasy.mdpress.desktop", isDirectory: true)
            .appendingPathComponent("Drafts", isDirectory: true)
        directory = storage.standardizedFileURL
            .appendingPathComponent(Self.digest(root.standardizedFileURL.path), isDirectory: true)
        self.owner = owner
    }

    func hasOwnDraft(_ file: String) -> Bool {
        FileManager.default.fileExists(atPath: url(for: file).path)
    }

    func loadOwn(_ file: String) -> MarkdownDraft? {
        Self.read(url(for: file))
    }

    func contains(_ file: String) -> Bool {
        hasOwnDraft(file) || (owner?.allowsAutomaticRecovery == true && !availableDrafts(for: file).isEmpty)
    }

    func availableDrafts(for file: String) -> [Candidate] {
        let base = recordBase(for: file)
        let records = (try? FileManager.default.contentsOfDirectory(at: base, includingPropertiesForKeys: nil)) ?? []
        let candidates = records.filter {
            $0.pathExtension == "plist" && candidateOwnerIsInactive($0)
        } + [legacyURL(for: file)]
        return candidates.compactMap { url in
            guard let values = try? url.resourceValues(forKeys: [.contentModificationDateKey, .fileSizeKey]),
                  let date = values.contentModificationDate, let size = values.fileSize,
                  size <= Self.maxRecordBytes else { return nil }
            return Candidate(modificationDate: date, url: url.standardizedFileURL)
        }.sorted {
            if $0.modificationDate != $1.modificationDate { return $0.modificationDate > $1.modificationDate }
            return $0.id.path < $1.id.path
        }
    }

    func load(_ file: String) -> MarkdownDraft? {
        if let own = loadOwn(file) { return own }
        guard owner?.allowsAutomaticRecovery == true else { return nil }
        for candidate in availableDrafts(for: file) {
            if let recovered = load(file, recovering: candidate) { return recovered }
        }
        return loadOwn(file)
    }

    func load(_ file: String, recovering candidate: Candidate) -> MarkdownDraft? {
        let base = recordBase(for: file)
        guard candidate.url == legacyURL(for: file) ||
                (candidate.url.deletingLastPathComponent() == base && candidateOwnerIsInactive(candidate.url)),
              let draft = Self.read(candidate.url) else { return nil }
        guard let owner else { return candidate.url == url(for: file) ? draft : nil }
        guard owner.lease >= 0 else { return nil }
        let destination = url(for: file)
        guard (try? Self.createDirectory(destination.deletingLastPathComponent())) != nil else { return nil }
        // Claim only an inactive draft. An exclusive rename leaves the saved
        // candidate intact if another pane claims it or already has a draft.
        guard renamex_np(candidate.url.path, destination.path, UInt32(RENAME_EXCL)) == 0 else { return nil }
        return draft
    }

    func write(_ draft: MarkdownDraft, for file: String) throws {
        guard draft.isDirty else { try remove(file); return }
        guard draft.fitsRecovery else { throw MarkdownDraft.Issue.tooLarge }
        if let owner, owner.lease < 0 { throw CocoaError(.fileWriteUnknown) }
        let destination = url(for: file)
        try Self.createDirectory(destination.deletingLastPathComponent())
        let data = try PropertyListEncoder().encode(draft)
        try data.write(to: destination, options: .atomic)
    }

    func remove(_ file: String) throws {
        do {
            try FileManager.default.removeItem(at: url(for: file))
        } catch let error as CocoaError where error.code == .fileNoSuchFile { }
    }

    private func candidateOwnerIsInactive(_ url: URL) -> Bool {
        guard let id = UUID(uuidString: url.deletingPathExtension().lastPathComponent), id != owner?.id else {
            return false
        }
        return !Owner.isActive(id)
    }

    private func url(for file: String) -> URL {
        let base = recordBase(for: file)
        guard let owner else { return legacyURL(for: file) }
        return base.appendingPathComponent(owner.id.uuidString).appendingPathExtension("plist")
    }

    private func legacyURL(for file: String) -> URL {
        directory.appendingPathComponent(Self.digest(file)).appendingPathExtension("plist")
    }

    private func recordBase(for file: String) -> URL {
        directory.appendingPathComponent(Self.digest(file), isDirectory: true)
    }

    private static func createDirectory(_ url: URL) throws {
        try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
    }

    private static func read(_ url: URL) -> MarkdownDraft? {
        guard let bytes = try? url.resourceValues(forKeys: [.fileSizeKey]).fileSize,
              bytes <= Self.maxRecordBytes, let data = try? Data(contentsOf: url),
              let draft = try? PropertyListDecoder().decode(MarkdownDraft.self, from: data),
              draft.isDirty, draft.fitsRecovery else { return nil }
        return draft
    }

    private static func digest(_ value: String) -> String {
        SHA256.hash(data: Data(value.utf8)).map { String(format: "%02x", $0) }.joined()
    }
}
