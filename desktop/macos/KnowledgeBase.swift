import CryptoKit
import Darwin
import Foundation
import PDFKit

/// Operating mode of a folder knowledge base (stored locally per Mac).
enum KnowledgeBaseMode: String, Codable, CaseIterable, Identifiable, Sendable {
    /// Local FTS5 index only; never sends content to any AI provider.
    case searchOnly
    /// Local index + on-demand Q&A using the chosen AI provider; no background compilation.
    case ask
    /// Local index + Q&A + background card compilation, concept/topic merging, and health checks.
    case autoOrganize

    var id: String { rawValue }

    var title: String {
        switch self {
        case .searchOnly: words("Search only", "只搜索")
        case .ask: words("Ask questions", "问答")
        case .autoOrganize: words("Auto-organize", "自动整理")
        }
    }

    var summary: String {
        switch self {
        case .searchOnly:
            words("Build a local full-text index only. Nothing is sent to any AI service.",
                  "只建立本机全文索引，不向任何 AI 服务发送内容。")
        case .ask:
            words("Index locally and send only matched passages to AI when you ask a question.",
                  "本地建索引，只在提问时把命中的段落发给 AI。")
        case .autoOrganize:
            words("Send the text of the sources to your AI provider in the background to summarize them and find concepts and topics.",
                  "在后台把资料正文发给你选的 AI 服务商，自动生成摘要、概念和主题。")
        }
    }
}

/// Supported source file formats for knowledge base ingestion.
enum KnowledgeSourceKind: String, Codable, Hashable, Sendable {
    case markdown
    case text
    case pdf
    case docx
    case rtf
    case epub
    case html
    case unsupported

    init(pathExtension ext: String) {
        switch ext.lowercased() {
        case "md", "markdown": self = .markdown
        case "txt", "text": self = .text
        case "pdf": self = .pdf
        case "docx": self = .docx
        case "rtf": self = .rtf
        case "epub": self = .epub
        case "html", "htm", "xhtml": self = .html
        default: self = .unsupported
        }
    }

    var isSupported: Bool { self != .unsupported }

    /// Whether extracted Markdown is cached separately (original Markdown/TXT are read directly).
    var storesExtractedText: Bool {
        switch self {
        case .pdf, .docx, .rtf, .epub, .html: true
        case .markdown, .text, .unsupported: false
        }
    }
}

/// Per-folder knowledge base configuration persisted in Application Support.
struct KnowledgeBaseRecord: Codable, Equatable, Identifiable, Sendable {
    let id: UUID
    let identity: FolderIdentity
    var mode: KnowledgeBaseMode
    /// Raw value of `AIProvider` when overridden for this folder; nil uses global AI settings.
    var providerOverride: String?
    var modelOverride: String?
    var dailyTokenLimit: Int?
    var ocrOnlyOnACPower: Bool
    /// When true in Auto-organize mode, runs cross-source concept reconciliation for concepts with >= 2 sources.
    var reconcileConcepts: Bool
    let createdAt: Date

    init(id: UUID = UUID(), identity: FolderIdentity, mode: KnowledgeBaseMode,
         providerOverride: String? = nil, modelOverride: String? = nil,
         dailyTokenLimit: Int? = nil, ocrOnlyOnACPower: Bool = true,
         reconcileConcepts: Bool = false, createdAt: Date = Date()) {
        self.id = id
        self.identity = identity
        self.mode = mode
        self.providerOverride = providerOverride
        self.modelOverride = modelOverride
        self.dailyTokenLimit = dailyTokenLimit
        self.ocrOnlyOnACPower = ocrOnlyOnACPower
        self.reconcileConcepts = reconcileConcepts
        self.createdAt = createdAt
    }

    private enum CodingKeys: String, CodingKey {
        case id, identity, mode, providerOverride, modelOverride, dailyTokenLimit, ocrOnlyOnACPower, reconcileConcepts, createdAt
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(UUID.self, forKey: .id)
        identity = try c.decode(FolderIdentity.self, forKey: .identity)
        mode = try c.decode(KnowledgeBaseMode.self, forKey: .mode)
        providerOverride = try c.decodeIfPresent(String.self, forKey: .providerOverride)
        modelOverride = try c.decodeIfPresent(String.self, forKey: .modelOverride)
        dailyTokenLimit = try c.decodeIfPresent(Int.self, forKey: .dailyTokenLimit)
        ocrOnlyOnACPower = try c.decodeIfPresent(Bool.self, forKey: .ocrOnlyOnACPower) ?? true
        reconcileConcepts = try c.decodeIfPresent(Bool.self, forKey: .reconcileConcepts) ?? false
        createdAt = try c.decode(Date.self, forKey: .createdAt)
    }
}

/// Local registry and storage path layout for folder knowledge bases.
struct KnowledgeBaseStore: Sendable {
    private let baseDirectory: URL

    init(baseDirectory: URL? = nil) {
        if let baseDirectory {
            self.baseDirectory = baseDirectory
        } else {
            let domain = Bundle.main.bundleIdentifier ?? "io.github.yeasy.mdpress.desktop"
            self.baseDirectory = URL.applicationSupportDirectory
                .appendingPathComponent(domain, isDirectory: true)
                .appendingPathComponent("KnowledgeBases", isDirectory: true)
        }
    }

    private var registry: ReaderCollectionFile<KnowledgeBaseRecord> {
        ReaderCollectionFile(file: baseDirectory.appendingPathComponent("registry.json"), name: "registry.json")
    }

    func record(for folder: URL) throws -> KnowledgeBaseRecord? {
        let identity = try readerFolderIdentity(folder)
        return try registry.read().first { $0.identity.matches(identity) }
    }

    func allRecords() throws -> [KnowledgeBaseRecord] {
        try registry.read()
    }

    @discardableResult
    func enable(folder: URL, mode: KnowledgeBaseMode, providerOverride: String? = nil,
                modelOverride: String? = nil, dailyTokenLimit: Int? = nil,
                reconcileConcepts: Bool = false) throws -> KnowledgeBaseRecord {
        let identity = try readerFolderIdentity(folder)
        return try registry.update { records in
            if let index = records.firstIndex(where: { $0.identity.matches(identity) }) {
                records[index].mode = mode
                records[index].providerOverride = providerOverride
                records[index].modelOverride = modelOverride
                records[index].dailyTokenLimit = dailyTokenLimit
                records[index].reconcileConcepts = reconcileConcepts
                return records[index]
            }
            let created = KnowledgeBaseRecord(
                identity: identity,
                mode: mode,
                providerOverride: providerOverride,
                modelOverride: modelOverride,
                dailyTokenLimit: dailyTokenLimit,
                reconcileConcepts: reconcileConcepts
            )
            records.append(created)
            return created
        }
    }

    @discardableResult
    func update(folder: URL, _ mutate: (inout KnowledgeBaseRecord) -> Void) throws -> KnowledgeBaseRecord? {
        let identity = try readerFolderIdentity(folder)
        return try registry.update { records in
            guard let index = records.firstIndex(where: { $0.identity.matches(identity) }) else { return nil }
            mutate(&records[index])
            return records[index]
        }
    }

    /// Disables the knowledge base for `folder`, deleting its local index/state cache
    /// and optionally removing `<folder>/.mdpress/knowledge/`.
    func disable(folder: URL, removeFolderArtifacts: Bool) throws {
        let identity = try readerFolderIdentity(folder)
        let removed: KnowledgeBaseRecord? = try registry.update { records in
            guard let index = records.firstIndex(where: { $0.identity.matches(identity) }) else { return nil }
            return records.remove(at: index)
        }
        if let removed {
            try? FileManager.default.removeItem(at: localDirectory(for: removed.id))
        }
        if removeFolderArtifacts {
            let artifacts = Self.artifactsDirectory(in: folder)
            try? FileManager.default.removeItem(at: artifacts)
        }
    }

    func localDirectory(for id: UUID) -> URL {
        baseDirectory.appendingPathComponent(id.uuidString, isDirectory: true)
    }

    func indexDatabaseURL(for id: UUID) -> URL {
        localDirectory(for: id).appendingPathComponent("index.sqlite")
    }

    func stateFileURL(for id: UUID) -> URL {
        localDirectory(for: id).appendingPathComponent("state.json")
    }

    func extractedCacheDirectory(for id: UUID) -> URL {
        localDirectory(for: id).appendingPathComponent("extracted", isDirectory: true)
    }

    func budgetFileURL(for id: UUID) -> URL {
        localDirectory(for: id).appendingPathComponent("token-budget.json")
    }

    func clusterStateURL(for id: UUID) -> URL {
        localDirectory(for: id).appendingPathComponent("cluster-state.json")
    }

    func vectorsDatabaseURL(for id: UUID) -> URL {
        localDirectory(for: id).appendingPathComponent("vectors.sqlite")
    }

    func judgedMergesURL(for id: UUID) -> URL {
        localDirectory(for: id).appendingPathComponent("judged-merges.json")
    }

    // MARK: - Folder-Resident Artifact Paths (.mdpress/knowledge/)

    static func artifactsDirectory(in folder: URL) -> URL {
        folder.appendingPathComponent(".mdpress", isDirectory: true)
            .appendingPathComponent("knowledge", isDirectory: true)
    }

    static func hasExistingArtifacts(in folder: URL) -> Bool {
        let dir = artifactsDirectory(in: folder)
        var isDir: ObjCBool = false
        guard FileManager.default.fileExists(atPath: dir.path, isDirectory: &isDir), isDir.boolValue else {
            return false
        }
        let sources = dir.appendingPathComponent("sources", isDirectory: true)
        let text = dir.appendingPathComponent("text", isDirectory: true)
        return FileManager.default.fileExists(atPath: sources.path) || FileManager.default.fileExists(atPath: text.path)
    }
}

/// Exclusion rules: hidden/build directories, sensitive filenames, size/page caps, and `.mdpressignore`.
struct KnowledgeIgnoreRules: Sendable {
    static let defaultExcludedDirectories: Set<String> = FolderProjectSnapshot.excludedDirectories.union([
        "build", "dist", "target", ".venv", "venv", "__pycache__"
    ])

    static let maxFileBytes: Int64 = 200 * 1024 * 1024
    static let maxPDFPages = 2_000

    private static let sensitiveExtensions: Set<String> = ["pem", "key", "p12", "pfx", "kdbx"]
    private static let sensitiveNameSubstrings = ["secret", "credential", "password"]

    struct Pattern: Sendable {
        let negated: Bool
        let directoryOnly: Bool
        let anchored: Bool
        let raw: String
        private let regex: NSRegularExpression?

        init?(line: String) {
            var trimmed = line.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !trimmed.isEmpty, !trimmed.hasPrefix("#") else { return nil }
            var negated = false
            if trimmed.hasPrefix("!") {
                negated = true
                trimmed.removeFirst()
            }
            guard !trimmed.isEmpty else { return nil }
            var directoryOnly = false
            if trimmed.hasSuffix("/") {
                directoryOnly = true
                while trimmed.hasSuffix("/") { trimmed.removeLast() }
            }
            guard !trimmed.isEmpty else { return nil }
            let anchored = trimmed.contains("/")
            if trimmed.hasPrefix("/") { trimmed.removeFirst() }
            self.negated = negated
            self.directoryOnly = directoryOnly
            self.anchored = anchored
            self.raw = trimmed
            self.regex = Self.compileGlob(trimmed, anchored: anchored)
        }

        func matches(relativePath: String, isDirectory: Bool) -> Bool {
            if directoryOnly && !isDirectory { return false }
            guard let regex else { return false }
            let target = anchored ? relativePath : (relativePath as NSString).lastPathComponent
            let range = NSRange(target.startIndex..., in: target)
            return regex.firstMatch(in: target, range: range) != nil
        }

        private static func compileGlob(_ glob: String, anchored: Bool) -> NSRegularExpression? {
            var pattern = "^"
            let chars = Array(glob)
            var i = 0
            while i < chars.count {
                let c = chars[i]
                if c == "*" {
                    if i + 1 < chars.count && chars[i + 1] == "*" {
                        if i + 2 < chars.count && chars[i + 2] == "/" {
                            pattern += "(?:.*/)?"
                            i += 3
                        } else {
                            pattern += ".*"
                            i += 2
                        }
                    } else {
                        pattern += "[^/]*"
                        i += 1
                    }
                } else if c == "?" {
                    pattern += "[^/]"
                    i += 1
                } else {
                    pattern += NSRegularExpression.escapedPattern(for: String(c))
                    i += 1
                }
            }
            pattern += "$"
            return try? NSRegularExpression(pattern: pattern)
        }
    }

    let patterns: [Pattern]

    init(patterns: [Pattern] = []) {
        self.patterns = patterns
    }

    init(ignoreFileContent: String) {
        self.patterns = ignoreFileContent.split(whereSeparator: \.isNewline)
            .compactMap { Pattern(line: String($0)) }
    }

    static func load(in folder: URL) -> KnowledgeIgnoreRules {
        let file = folder.appendingPathComponent(".mdpressignore")
        guard let text = try? String(contentsOf: file, encoding: .utf8) else {
            return KnowledgeIgnoreRules()
        }
        return KnowledgeIgnoreRules(ignoreFileContent: text)
    }

    /// Returns whether a relative path is always excluded by built-in safety rules or `.mdpressignore`.
    func isExcluded(relativePath: String, isDirectory: Bool) -> Bool {
        let parts = relativePath.split(separator: "/").map(String.init)
        guard let name = parts.last else { return true }
        for (index, part) in parts.enumerated() {
            if part.hasPrefix(".") { return true }
            let isDirComponent = index < parts.count - 1 || isDirectory
            if isDirComponent && Self.defaultExcludedDirectories.contains(part) {
                return true
            }
        }
        if !isDirectory && Self.isSensitiveFileName(name) {
            return true
        }
        var ignored = false
        for rule in patterns {
            if rule.matches(relativePath: relativePath, isDirectory: isDirectory) {
                ignored = !rule.negated
            }
        }
        return ignored
    }

    /// Returns a `ProjectTreeMonitor.PathFilter` watching supported knowledge base files and folders.
    func makeMonitorFilter() -> ProjectTreeMonitor.PathFilter {
        let rules = self
        return { relative, isDirectory in
            if rules.isExcluded(relativePath: relative, isDirectory: isDirectory) { return false }
            if isDirectory { return true }
            let ext = (relative as NSString).pathExtension
            return KnowledgeSourceKind(pathExtension: ext).isSupported
        }
    }

    static func isSensitiveFileName(_ name: String) -> Bool {
        let lower = name.lowercased()
        if lower == ".env" || lower.hasPrefix(".env.") { return true }
        if lower.hasPrefix("id_rsa") || lower.hasPrefix("id_ed25519") { return true }
        if lower.contains(".keychain") || lower.hasSuffix(".keychain") { return true }
        let ext = (lower as NSString).pathExtension
        if sensitiveExtensions.contains(ext) { return true }
        for token in sensitiveNameSubstrings where lower.contains(token) {
            return true
        }
        return false
    }
}

/// Local mutable ingestion state for a knowledge base (never synced into the folder).
struct KnowledgeLocalState: Codable, Equatable, Sendable {
    struct Entry: Codable, Equatable, Sendable {
        let sourceID: String
        var paths: [String]
        var contentHash: String
        var kind: KnowledgeSourceKind
        var status: Status
        var errorMessage: String?
        var pendingOCRPages: [Int]
        var fileModificationDate: Date?
        var fileSize: Int64?

        enum Status: String, Codable, Sendable {
            case ok
            case partialOCR
            case pendingDownload
            case skippedLimit
            case failed
        }

        var primaryPath: String? { paths.first }
    }

    var entries: [String: Entry] = [:] // keyed by sourceID
    var pathToSourceID: [String: String] = [:]

    mutating func resolveSourceID(forPath path: String, contentHash: String,
                                  existingFrontmatterPaths: [String: String] = [:]) -> (sourceID: String, isDuplicate: Bool) {
        // 1. Registered path wins (preserves ID across in-place edits).
        if let existing = pathToSourceID[path] {
            return (existing, false)
        }
        if let fromCard = existingFrontmatterPaths[path] {
            pathToSourceID[path] = fromCard
            return (fromCard, false)
        }
        // 2. Identical content hash already registered (dedup or rename).
        if let match = entries.values.first(where: { $0.contentHash == contentHash }) {
            var updated = match
            if !updated.paths.contains(path) {
                updated.paths = (updated.paths + [path]).sorted()
            }
            entries[match.sourceID] = updated
            pathToSourceID[path] = match.sourceID
            return (match.sourceID, true)
        }
        // 3. First-seen deterministic prefix of content_hash (12 hex chars; collision suffix -2, -3...).
        let base = String(contentHash.prefix(12))
        var candidate = base
        var suffix = 2
        while entries[candidate] != nil {
            candidate = "\(base)-\(suffix)"
            suffix += 1
        }
        pathToSourceID[path] = candidate
        return (candidate, false)
    }

    mutating func record(_ entry: Entry) {
        entries[entry.sourceID] = entry
        for path in entry.paths {
            pathToSourceID[path] = entry.sourceID
        }
    }

    /// Removes a deleted path from its source. Returns `(sourceID, remainingPrimaryPath)` if affected.
    mutating func removePath(_ path: String) -> (sourceID: String, remainingPrimaryPath: String?)? {
        guard let sourceID = pathToSourceID.removeValue(forKey: path),
              var entry = entries[sourceID] else { return nil }
        entry.paths.removeAll { $0 == path }
        if entry.paths.isEmpty {
            entries.removeValue(forKey: sourceID)
            return (sourceID, nil)
        }
        entries[sourceID] = entry
        return (sourceID, entry.primaryPath)
    }

    static func load(from url: URL) -> KnowledgeLocalState {
        guard let data = try? Data(contentsOf: url),
              let decoded = try? JSONDecoder().decode(KnowledgeLocalState.self, from: data) else {
            return KnowledgeLocalState()
        }
        return decoded
    }

    func save(to url: URL) throws {
        try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        try encoder.encode(self).write(to: url, options: .atomic)
    }
}

/// Folder preflight summary shown before enabling a knowledge base.
struct KnowledgePreflight: Equatable, Sendable {
    let supportedFiles: Int
    let countsByKind: [KnowledgeSourceKind: Int]
    let skippedSensitiveOrIgnored: Int
    let skippedUnsupported: Int
    let skippedOverLimit: Int
    let pendingICloudDownloads: Int
    let estimatedOCRPages: Int
    let estimatedCompileTokens: Int
    let hasExistingArtifacts: Bool
    let isGitRepository: Bool

    static func scan(folder: URL, rules: KnowledgeIgnoreRules? = nil) throws -> KnowledgePreflight {
        let root = folder.resolvingSymlinksInPath().standardizedFileURL
        let rules = rules ?? KnowledgeIgnoreRules.load(in: root)
        let fm = FileManager.default
        let keys: Set<URLResourceKey> = [
            .isDirectoryKey, .isRegularFileKey, .isSymbolicLinkKey, .isPackageKey,
            .fileSizeKey, .ubiquitousItemDownloadingStatusKey
        ]

        var supported = 0
        var byKind: [KnowledgeSourceKind: Int] = [:]
        var skippedIgnored = 0
        var skippedUnsupported = 0
        var skippedOverLimit = 0
        var pendingDownloads = 0
        var ocrPages = 0
        var estimatedTokens = 0

        func walk(_ directory: URL, relativeParent: String) throws {
            try Task.checkCancellation()
            let children = (try? fm.contentsOfDirectory(at: directory, includingPropertiesForKeys: Array(keys),
                                                        options: [])) ?? []
            for url in children {
                try Task.checkCancellation()
                let name = url.lastPathComponent
                let relative = relativeParent.isEmpty ? name : "\(relativeParent)/\(name)"
                guard let values = try? url.resourceValues(forKeys: keys) else { continue }
                if values.isSymbolicLink == true { continue }
                let isDir = values.isDirectory == true && values.isPackage != true
                if values.isPackage == true { continue }

                if rules.isExcluded(relativePath: relative, isDirectory: isDir) {
                    if !isDir && !name.hasPrefix(".") { skippedIgnored += 1 }
                    continue
                }
                if isDir {
                    try walk(url, relativeParent: relative)
                    continue
                }
                guard values.isRegularFile == true else { continue }

                let kind = KnowledgeSourceKind(pathExtension: url.pathExtension)
                guard kind.isSupported else {
                    skippedUnsupported += 1
                    continue
                }

                // Never trigger implicit iCloud downloads during preflight or ingestion.
                if let dlStatus = values.ubiquitousItemDownloadingStatus, dlStatus == .notDownloaded {
                    pendingDownloads += 1
                    continue
                }

                let size = Int64(values.fileSize ?? 0)
                if size > KnowledgeIgnoreRules.maxFileBytes {
                    skippedOverLimit += 1
                    continue
                }
                if KnowledgeExportRecord.matches(project: root, relative: relative, kind: kind) {
                    skippedIgnored += 1
                    continue
                }

                if kind == .pdf {
                    if let doc = PDFDocument(url: url) {
                        if doc.pageCount > KnowledgeIgnoreRules.maxPDFPages {
                            skippedOverLimit += 1
                            continue
                        }
                        if !doc.isLocked {
                            ocrPages += countPagesNeedingOCR(in: doc)
                        }
                    }
                }

                supported += 1
                byKind[kind, default: 0] += 1
                // Rough upper-bound compile token estimate (~1 token per 3 bytes for mixed CJK/EN, capped per source).
                let fileTokenEstimate = min(max(Int(size / 3), 400), 64_000) + 1_200
                estimatedTokens += fileTokenEstimate
            }
        }

        try walk(root, relativeParent: "")
        let isGit = fm.fileExists(atPath: root.appendingPathComponent(".git").path)
        return KnowledgePreflight(
            supportedFiles: supported,
            countsByKind: byKind,
            skippedSensitiveOrIgnored: skippedIgnored,
            skippedUnsupported: skippedUnsupported,
            skippedOverLimit: skippedOverLimit,
            pendingICloudDownloads: pendingDownloads,
            estimatedOCRPages: ocrPages,
            estimatedCompileTokens: estimatedTokens,
            hasExistingArtifacts: KnowledgeBaseStore.hasExistingArtifacts(in: root),
            isGitRepository: isGit
        )
    }

    private static func countPagesNeedingOCR(in document: PDFDocument) -> Int {
        var count = 0
        for index in 0..<document.pageCount {
            autoreleasepool {
                guard let page = document.page(at: index) else { return }
                let text = (page.string ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
                if text.count < 3 { count += 1 }
            }
        }
        return count
    }
}

/// Streaming SHA-256 helper so large files are hashed without loading fully into memory.
enum KnowledgeHash {
    static func sha256(of fileURL: URL) throws -> String {
        let handle = try FileHandle(forReadingFrom: fileURL)
        defer { try? handle.close() }
        var hasher = SHA256()
        while true {
            let chunk = try autoreleasepool { try handle.read(upToCount: 256 * 1024) }
            guard let chunk, !chunk.isEmpty else { break }
            hasher.update(data: chunk)
        }
        return hasher.finalize().map { String(format: "%02x", $0) }.joined()
    }

    static func sha256(of string: String) -> String {
        SHA256.hash(data: Data(string.utf8)).map { String(format: "%02x", $0) }.joined()
    }
}

/// Shares the engine's disposable receipts (internal/exportrecord). A file
/// belongs to this book only while both its destination and bytes
/// still match the export. Files outside the source folder remain documents.
enum KnowledgeExportRecord {
    private static var directory: URL? {
        SavedPreview.store()?.deletingLastPathComponent().appendingPathComponent("knowledge-index", isDirectory: true)
    }

    private static func record(in directory: URL, project: URL, relative: String) -> URL {
        // Match Go's EvalSymlinks. Foundation abbreviates /private/var as
        // /var, so URL.resolvingSymlinksInPath alone gives a different key.
        let resolved = realpath(project.path, nil)
        defer { free(resolved) }
        let folder = resolved.map { String(cString: $0) } ?? project.path
        let key = (folder as NSString).appendingPathComponent(relative).precomposedStringWithCanonicalMapping
        return directory.appendingPathComponent("export-v1-" + KnowledgeHash.sha256(of: key))
    }

    static func remember(project: URL, output: URL) {
        guard let directory, ["html", "htm", "xhtml", "pdf", "epub"].contains(output.pathExtension.lowercased())
                || output.lastPathComponent == "robots.txt" else { return }
        let root = project.resolvingSymlinksInPath().standardizedFileURL
        let file = output.resolvingSymlinksInPath().standardizedFileURL
        let prefix = root.path.hasSuffix("/") ? root.path : root.path + "/"
        guard file.path.hasPrefix(prefix),
              let values = try? file.resourceValues(forKeys: [.fileSizeKey, .isRegularFileKey]),
              values.isRegularFile == true, let size = values.fileSize, size <= KnowledgeIgnoreRules.maxFileBytes,
              let digest = try? KnowledgeHash.sha256(of: file) else { return }
        let relative = String(file.path.dropFirst(prefix.count))
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true,
                                               attributes: [.posixPermissions: 0o700])
        var info = stat()
        guard lstat(directory.path, &info) == 0, info.st_mode & S_IFMT == S_IFDIR,
              info.st_uid == getuid(), info.st_mode & 0o077 == 0 else { return }
        try? Data(digest.utf8).write(to: record(in: directory, project: root, relative: relative), options: .atomic)
    }

    /// After the atomic move, let the engine match only published pages
    /// and verified downloads, just as it does for other desktop exports.
    static func rememberSite(project: URL, index: URL, executable: URL) {
        let root = project.resolvingSymlinksInPath().standardizedFileURL
        let site = index.deletingLastPathComponent().resolvingSymlinksInPath().standardizedFileURL
        guard directory != nil, site.path.hasPrefix(root.path + "/"), site.lastPathComponent != "_book",
              let data = try? JSONEncoder().encode(["root": root.path, "output": site.path, "format": "site"]) else { return }
        let process = Process()
        let input = Pipe()
        process.executableURL = executable
        process.arguments = ["desktop-record-export"]
        process.standardInput = input
        process.standardOutput = FileHandle.nullDevice
        process.standardError = FileHandle.nullDevice
        do { try process.run() } catch { return }
        try? input.fileHandleForWriting.write(contentsOf: data)
        try? input.fileHandleForWriting.close()
        process.waitUntilExit()
    }

    /// Check for a record first so ordinary documents incur no extra hash.
    static func matches(project: URL, relative: String, kind: KnowledgeSourceKind, digest: String? = nil) -> Bool {
        guard kind != .markdown && kind.isSupported, let directory else { return false }
        let receipt = record(in: directory, project: project, relative: relative)
        guard let values = try? receipt.resourceValues(forKeys: [.isRegularFileKey, .isSymbolicLinkKey, .fileSizeKey]),
              values.isRegularFile == true, values.isSymbolicLink != true, values.fileSize == 64,
              let expected = try? String(contentsOf: receipt, encoding: .utf8) else { return false }
        return (digest ?? (try? KnowledgeHash.sha256(of: project.appendingPathComponent(relative)))) == expected
    }
}

/// Helper to optionally add `.mdpress/knowledge/` to a Git repository's `.gitignore`.
enum KnowledgeGitIgnore {
    static let knowledgeEntry = ".mdpress/knowledge/"

    static func ensureIgnored(entry: String = knowledgeEntry, in folder: URL) throws {
        let gitignoreURL = folder.appendingPathComponent(".gitignore")
        let existing = (try? String(contentsOf: gitignoreURL, encoding: .utf8)) ?? ""
        let lines = existing.split(whereSeparator: \.isNewline).map { $0.trimmingCharacters(in: .whitespaces) }
        if lines.contains(entry) || lines.contains(".mdpress/") || lines.contains(".mdpress") {
            return
        }
        var updated = existing
        if !updated.isEmpty && !updated.hasSuffix("\n") { updated += "\n" }
        updated += "\(entry)\n"
        try Data(updated.utf8).write(to: gitignoreURL, options: .atomic)
    }
}
