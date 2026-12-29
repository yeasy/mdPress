import Darwin
import Foundation

enum BookFormat: String, CaseIterable, Identifiable {
    case html, site, pdf, epub

    var id: Self { self }
    var title: String { rawValue.uppercased() }
}

// Multi-format builds use a fresh folder. The choices shown in the sheet
// are also the paths checked before the completed folder is installed.
struct ExportCollection {
    let directory: URL
    let name: String
    let formats: [BookFormat]

    init(parent: URL, name: String, formats: Set<BookFormat>) {
        self.name = name.isEmpty || name == "/" ? "Book" : name
        self.formats = BookFormat.allCases.filter { formats.contains($0) }
        let base = words("\(self.name) Exports", "\(self.name) 导出")
        var candidate = parent.appendingPathComponent(base, isDirectory: true)
        var suffix = 2
        while FileManager.default.fileExists(atPath: candidate.path) {
            candidate = parent.appendingPathComponent("\(base) \(suffix)", isDirectory: true)
            suffix += 1
        }
        directory = candidate
    }

    func entry(_ format: BookFormat, in root: URL? = nil) -> URL {
        let folder = root ?? directory
        if format == .site {
            return folder.appendingPathComponent("\(name)_site/index.html")
        }
        return folder.appendingPathComponent("\(name).\(format.rawValue)")
    }
}

enum DesktopError: Error {
    case missingEngine
    case unreadableManuscript
    case multilingualManuscript
    case websiteDestinationExists
    case exportDestinationChanged
    case saveFailed
    case commandFailed(String)
}

struct PublishReport: Decodable {
    struct Issue: Decodable {
        let kind: String?
        let severity: String
        let message: String
        let file: String?
        let target: String?
        let line: Int?

        var location: PublishIssueLocation? {
            file.map { PublishIssueLocation(file: $0, line: line) }
        }

        var summary: String {
            switch kind {
            case "link-target": words("The Markdown link points outside this export.", "链接指向本次导出未包含的 Markdown 文稿。")
            case "link-anchor": words("The linked heading was not found.", "链接指向的小节未找到。")
            case "unpackaged-site-attachment": words("This linked script is missing from the website download files.", "网站的下载文件中缺少这个脚本。")
            case "site-source-conflict":
                words("Site navigation links to an excluded source", "网站导航指向未随书发布的来源文件") + (target.map { " · " + $0 } ?? "")
            case "site-root-image": words("This image needs the website root. Use a relative path to include it in the export.", "此图片依赖网站根路径。要随选章一起导出，请改用相对路径。")
            case "missing-image": words("A referenced image is missing.", "找不到引用的图片。")
            case "missing-chapter":
                words("Missing chapter in the outline", "目录中的章节文件不存在") + (target.map { " · " + $0 } ?? "")
            case "unlisted-chapter": words("This chapter is outside the outline and will be omitted.", "这篇文稿未加入目录，不会出现在成品中。")
            case "missing-author": words("No author is set. You can publish anonymously.", "未设置作者，可匿名出版。")
            case "attachment", "content", "shared-output": message
            case "unknown-config-key": words("The configuration contains an unrecognized setting.", "配置文件包含无法识别的设置。")
            default: words("Review a publishing issue in this project.", "请检查此项目的发布问题。")
            }
        }
    }

    struct Outline: Decodable {
        struct Chapter: Decodable, Identifiable {
            let file: String
            let title: String
            let depth: Int
            var id: String { file }
        }

        let source: String
        let revision: String
        let chapters: [Chapter]
        let unlisted: [Chapter]
    }

    let issues: [Issue]
    let outline: Outline?
    let outlineError: String?
    let contentFolder: String?

    func projectPath(for file: String) -> String {
        contentFolder.map { $0 + "/" + file } ?? file
    }
}

struct SiteScriptPreview: Decodable {
    struct File: Decodable {
        let source: String
        let destination: String
    }

    let files: [File]
    let digest: String
}

struct PublishIssueLocation: Hashable {
    let file: String
    let line: Int?

    var label: String {
        guard let line, line > 0 else { return file }
        return "\(file):\(line)"
    }
}

struct ExportPreflight: Decodable {
    let issues: [PublishReport.Issue]
    let pdfNeedsBrowser: Bool

    var isClear: Bool { !pdfNeedsBrowser && issues.isEmpty }

    private struct Request: Encodable {
        let file: String?
        let pdf: Bool
    }

    @MainActor
    static func check(engine: DesktopExport, project: URL, file: String?, pdf: Bool) async throws -> Self {
        // The sheet restarts the check whenever its selection changes, so a superseded
        // check stops its engine instead of running a full build nobody will read.
        let result = try await withTaskCancellationHandler {
            try await engine.publishingCommand("preflight", project: project, request: Request(file: file, pdf: pdf))
        } onCancel: {
            Task { @MainActor in engine.cancel() }
        }
        return try JSONDecoder().decode(Self.self, from: result)
    }
}

enum DesktopExportScope: String, Codable, CaseIterable, Identifiable {
    case book, manuscript, selection

    var id: Self { self }
    var title: String {
        switch self {
        case .book: words("Whole Book", "整本书")
        case .manuscript: words("Current Manuscript", "当前文稿")
        case .selection: words("Selected Files", "选文件编成书")
        }
    }
}

struct DesktopExportRecipe: Codable {
    let scope: DesktopExportScope
    let formats: [String]
    let directory: URL

    var byline: String?
    var chapters: [String]?
    var lastExport: ExportPlan.Record?
    var file: String?

    private static let preference = "desktopExportRecipes"

    static func load(for project: URL) -> Self? {
        let key = project.resolvingSymlinksInPath().standardizedFileURL.path
        let recipes = UserDefaults.standard.dictionary(forKey: preference)
        guard let data = recipes?[key] as? Data else { return nil }
        return try? PropertyListDecoder().decode(Self.self, from: data)
    }

    func save(for project: URL) {
        guard let data = try? PropertyListEncoder().encode(self) else { return }
        let key = project.resolvingSymlinksInPath().standardizedFileURL.path
        var recipes = UserDefaults.standard.dictionary(forKey: Self.preference) ?? [:]
        recipes[key] = data
        UserDefaults.standard.set(recipes, forKey: Self.preference)
    }
}

struct PublishOutlineAddition: Encodable {
    let revision: String
    let file: String
    let title: String
    let after: String?
    let atEnd: Bool
    var previewDigest: String?
}

struct PublishOutlinePreview: Decodable {
    let firstLine: Int
    let before: String
    let after: String
    let digest: String
}

/// The edit that adds new posts to SUMMARY.md, each written like the
/// entries beside it, with heading counts kept true.
struct OutlineSyncPlan: Decodable, Equatable, Sendable {
    struct Addition: Decodable, Equatable, Sendable {
        let file: String
        let title: String
        let line: Int
        let text: String
    }
    /// An entry pointed at its post's new name.
    struct Rename: Decodable, Equatable, Sendable {
        let file: String
        let from: String
        let line: Int
        let before: String
        let after: String
    }
    /// An entry whose post is gone; the line counts in the old document.
    struct Removal: Decodable, Equatable, Sendable {
        let file: String
        let title: String
        let line: Int
        let text: String
    }
    struct Change: Decodable, Equatable, Sendable {
        let line: Int
        let before: String
        let after: String
    }
    let source: String
    let revision: String
    let additions: [Addition]
    let renames: [Rename]
    let removals: [Removal]
    let changes: [Change]
    let digest: String?

    var isEmpty: Bool { additions.isEmpty && renames.isEmpty && removals.isEmpty }
    /// Keys the author can ignore one by one: a post's file, or the file a
    /// removed entry listed.
    var keys: [String] { additions.map(\.file) + renames.map(\.file) + removals.map { Self.removalKey($0.file) } }
    static func removalKey(_ file: String) -> String { "removed:" + file }
}

struct OutlineSyncRequest: Encodable {
    var revision: String? = nil
    var files: [String]? = nil
    var remove: [String]? = nil
    var all: Bool? = nil
    var digest: String? = nil
}

struct PublishMoveRequest: Encodable {
    let from: String
    let to: String
    var digest: String? = nil
}

struct ChapterRename: Decodable {
    /// Where the chapter's source is after the rename, relative to the project.
    let file: String
    let title: String
}

struct PublishMovePreview: Decodable {
    struct Reference: Decodable {
        let file: String
        let line: Int
        let before: String
        let after: String
    }

    struct Outline: Decodable {
        let file: String
        let before: String
        let after: String?
    }

    let from: String
    let to: String
    let references: [Reference]
    let outline: Outline?
    let partial: Bool?
    let digest: String?
    let applyError: String?
}

// The bundled driver uses a private working folder and writes the selected
// destination only once the export has finished successfully.
@MainActor
final class DesktopExport {
    private let executable: URL
    private var activeProcess: Process?
    /// The process already asked to stop. The engine cleans up after the
    /// first request; a second one makes it exit at once, leaving its work behind.
    private weak var stoppingProcess: Process?

    init(executable: URL) {
        self.executable = executable
    }

    static func scratchFolder() throws -> URL {
        let folder = FileManager.default.temporaryDirectory
            .appendingPathComponent("mdpress-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        return folder
    }

    func prepareEPUB(_ source: URL, in folder: URL, extractingTo directory: URL) async throws -> Data {
        let metadata = folder.appendingPathComponent("epub.json")
        try Data().write(to: metadata)
        let output = try FileHandle(forWritingTo: metadata)
        defer { try? output.close() }
        try await withTaskCancellationHandler {
            try await run(["desktop-epub", "--", source.path, directory.path], in: folder, standardOutput: output)
        } onCancel: {
            Task { @MainActor [weak self] in self?.cancel() }
        }
        return try Data(contentsOf: metadata)
    }

    struct ImportResult: Decodable {
        let output: String
        let title: String
        let chapters: Int
        let images: Int
        var warnings: [String]
    }

    /// Converts web pages, HTML files and EPUBs into a Markdown book at destination.
    func importMarkdown(_ sources: [String], to destination: URL, title: String? = nil,
                        author: String? = nil) async throws -> ImportResult {
        let scratch = try Self.scratchFolder()
        defer { try? FileManager.default.removeItem(at: scratch) }
        let result = scratch.appendingPathComponent("import.json")
        try Data().write(to: result)
        let output = try FileHandle(forUpdating: result)
        defer { try? output.close() }
        // A saved page may refer to arbitrary files or remote tracking images.
        // Only copy images from its folder. Explicit web imports still download images.
        var arguments = ["import", "--json", "--desktop-safe", "--output", destination.path]
        if let title, !title.isEmpty { arguments += ["--title", title] }
        if let author, !author.isEmpty { arguments += ["--author", author] }
        arguments += ["--"] + sources
        try await withTaskCancellationHandler {
            try await run(arguments, in: scratch, standardOutput: output)
        } onCancel: {
            Task { @MainActor [weak self] in self?.cancel() }
        }
        try output.seek(toOffset: 0)
        return try JSONDecoder().decode(ImportResult.self, from: output.readToEnd() ?? Data())
    }

    nonisolated static func isSampleBook(_ root: URL) -> Bool {
        let config = root.appendingPathComponent("book.yaml")
        guard let values = try? config.resourceValues(forKeys: [.isSymbolicLinkKey, .isRegularFileKey]),
              values.isRegularFile == true, values.isSymbolicLink != true,
              let handle = try? FileHandle(forReadingFrom: config) else { return false }
        defer { try? handle.close() }
        guard let prefix = try? handle.read(upToCount: 128) else { return false }
        return String(decoding: prefix, as: UTF8.self).split(whereSeparator: \.isNewline).contains("# mdpress:sample")
    }

    func makeSample(in folder: URL) async throws -> URL {
        let book = folder.appendingPathComponent("Sample Book", isDirectory: true)
        try await run(["quickstart", book.path, "--lang", words("en-US", "zh-CN")], in: folder)
        return book
    }

    func createManuscript(at destination: URL, fromSample: Bool = true) async throws -> URL {
        let files = FileManager.default
        let stage = try files.url(for: .itemReplacementDirectory, in: .userDomainMask,
                                  appropriateFor: destination.deletingLastPathComponent(), create: true)
        defer { try? files.removeItem(at: stage) }
        let source = stage.appendingPathComponent(destination.lastPathComponent, isDirectory: true)
        var arguments = ["quickstart", source.path, "--lang", words("en-US", "zh-CN")]
        if !fromSample { arguments.append("--blank") }
        try await run(arguments, in: stage)
        try Task.checkCancellation()
        guard renamex_np(source.path, destination.path, UInt32(RENAME_EXCL)) == 0 else {
            if errno == EEXIST { throw DesktopError.websiteDestinationExists }
            throw DesktopError.saveFailed
        }
        return destination.appendingPathComponent(fromSample ? "preface.md" : "chapter.md")
    }

    /// The language of the controls on a preview's pages.
    nonisolated static var readerLanguage: String { words("en", "zh-Hans") }

    func makePreview(book: URL, previous: URL? = nil) async throws -> URL {
        try checkManuscript(book)
        return try await makeReadingPreview(project: book, previous: previous)
    }

    func makeSharingSnapshot(book: URL, at archive: URL) async throws {
        try await withTaskCancellationHandler {
            try checkManuscript(book)
            try await run(["desktop-share-snapshot", "--source", book.path, "--output", archive.path],
                          in: archive.deletingLastPathComponent())
        } onCancel: {
            Task { @MainActor [weak self] in self?.cancel() }
        }
    }

    func makeFilePreview(project: URL, file: String) async throws -> URL {
        try await makeReadingPreview(project: project, file: file)
    }

    /// Use the engine's resolved language list. A README beside LANGS.md can be a landing page.
    func rootLanguageName(in book: URL) async throws -> String? {
        struct Configuration: Decodable {
            struct Language: Decodable { let name, dir: String }
            struct Resolved: Decodable { let languages: [Language]? }
            let resolved: Resolved
        }
        let scratch = try Self.scratchFolder()
        defer { try? FileManager.default.removeItem(at: scratch) }
        let result = scratch.appendingPathComponent("config.json")
        try Data().write(to: result)
        let output = try FileHandle(forWritingTo: result)
        defer { try? output.close() }
        try await run(["config", "show", book.path, "--format=json", "--quiet"], in: scratch, standardOutput: output)
        let config = try JSONDecoder().decode(Configuration.self, from: Data(contentsOf: result))
        return config.resolved.languages?.first { $0.dir == "." }?.name
    }

    func headingLine(_ anchor: String, in source: String) async throws -> Int? {
        let scratch = try Self.scratchFolder()
        defer { try? FileManager.default.removeItem(at: scratch) }
        let draft = scratch.appendingPathComponent("draft.md")
        let result = scratch.appendingPathComponent("line.txt")
        let normalized = source.replacingOccurrences(of: "\r\n", with: "\n").replacingOccurrences(of: "\r", with: "\n")
        try Data(normalized.utf8).write(to: draft)
        try Data().write(to: result)
        let input = try FileHandle(forReadingFrom: draft)
        defer { try? input.close() }
        let output = try FileHandle(forWritingTo: result)
        defer { try? output.close() }
        try await run(["desktop-heading-line", "--quiet", "--", anchor], in: scratch, standardInput: input, standardOutput: output)
        return Int(try String(contentsOf: result, encoding: .utf8).trimmingCharacters(in: .whitespacesAndNewlines))
    }

    func makeProjectKnowledgeMap(project: URL) async throws -> BookKnowledgeMap {
        let scratch = try Self.scratchFolder()
        defer { try? FileManager.default.removeItem(at: scratch) }
        let index = scratch.appendingPathComponent("search-index.json")
        try Data().write(to: index)
        let output = try FileHandle(forWritingTo: index)
        defer { try? output.close() }
        try await run(["project-graph", project.path, "--quiet"], in: scratch, standardOutput: output)
        let worker = Task.detached(priority: .utility) { try BookKnowledgeMap.build(in: scratch, projectFiles: true) }
        return try await withTaskCancellationHandler { try await worker.value } onCancel: { worker.cancel() }
    }

    func checkPublishing(project: URL) async throws -> PublishReport {
        let report = try await publishingCommand("check", project: project)
        return try JSONDecoder().decode(PublishReport.self, from: report)
    }

    func previewSiteScripts(project: URL) async throws -> SiteScriptPreview {
        let data = try await publishingCommand("preview-attachments", project: project)
        return try JSONDecoder().decode(SiteScriptPreview.self, from: data)
    }

    func copySiteScripts(project: URL, digest: String) async throws {
        _ = try await publishingCommand("apply-attachments", project: project, request: ["digest": digest])
    }

    func previewOutlineAddition(project: URL, addition: PublishOutlineAddition) async throws -> PublishOutlinePreview {
        let preview = try await publishingCommand("preview-add", project: project, request: addition)
        return try JSONDecoder().decode(PublishOutlinePreview.self, from: preview)
    }

    func applyOutlineAddition(project: URL, addition: PublishOutlineAddition) async throws {
        _ = try await publishingCommand("apply-add", project: project, request: addition)
    }

    /// Proposes adding the posts missing from the book's SUMMARY.md; with
    /// no files named, every post that looks forgotten.
    func previewOutlineSync(project: URL, keeping keys: [String]? = nil) async throws -> OutlineSyncPlan {
        var request = OutlineSyncRequest(all: true)
        if let keys {
            let removed = keys.filter { $0.hasPrefix(OutlineSyncPlan.removalKey("")) }
            request = OutlineSyncRequest(files: keys.filter { !removed.contains($0) },
                                         remove: removed.map { String($0.dropFirst(OutlineSyncPlan.removalKey("").count)) })
        }
        let plan = try await publishingCommand("preview-sync", project: project, request: request)
        return try JSONDecoder().decode(OutlineSyncPlan.self, from: plan)
    }

    func applyOutlineSync(project: URL, plan: OutlineSyncPlan) async throws {
        let request = OutlineSyncRequest(revision: plan.revision, files: plan.additions.map(\.file) + plan.renames.map(\.file),
                                         remove: plan.removals.map(\.file), digest: plan.digest)
        _ = try await publishingCommand("apply-sync", project: project, request: request)
    }

    func previewManuscriptMove(project: URL, request: PublishMoveRequest) async throws -> PublishMovePreview {
        let preview = try await publishingCommand("preview-move", project: project, request: request)
        return try JSONDecoder().decode(PublishMovePreview.self, from: preview)
    }

    func applyManuscriptMove(project: URL, request: PublishMoveRequest) async throws -> Data {
        try await publishingCommand("apply-move", project: project, request: request)
    }

    func undoManuscriptMove(project: URL, payload: Data) async throws {
        _ = try await publishingCommand("undo-move", project: project, rawRequest: payload)
    }

    /// Retitles a chapter in SUMMARY.md, renaming a file or folder named
    /// after the old title along with the links to it.
    func renameChapter(project: URL, file: String, title: String) async throws -> ChapterRename {
        let result = try await publishingCommand("rename-chapter", project: project,
                                                 request: ["file": file, "title": title])
        return try JSONDecoder().decode(ChapterRename.self, from: result)
    }

    func publishingCommand(_ operation: String, project: URL, request: (any Encodable)? = nil,
                                       rawRequest: Data? = nil) async throws -> Data {
        let scratch = try Self.scratchFolder()
        defer { try? FileManager.default.removeItem(at: scratch) }
        let result = scratch.appendingPathComponent("result.json")
        try Data().write(to: result)
        let output = try FileHandle(forUpdating: result)
        defer { try? output.close() }
        let input: FileHandle?
        if let bytes = try request.map({ try JSONEncoder().encode($0) }) ?? rawRequest {
            let requestURL = scratch.appendingPathComponent("request.json")
            try bytes.write(to: requestURL)
            input = try FileHandle(forReadingFrom: requestURL)
        } else {
            input = nil
        }
        defer { try? input?.close() }
        try await run(["desktop-publish", project.path, operation, "--quiet"], in: scratch,
                      standardInput: input, standardOutput: output)
        try output.seek(toOffset: 0)
        let limit = (operation == "apply-move" ? 48 : 16) * 1024 * 1024
        let data = try output.read(upToCount: limit + 1) ?? Data()
        guard data.count <= limit else { throw CocoaError(.fileReadTooLarge) }
        return data
    }

    #if MDPRESS_WORKFLOW_TESTS
    private(set) static var previewBuilds = 0
    #endif

    private func makeReadingPreview(project: URL, file: String? = nil, previous: URL? = nil) async throws -> URL {
        #if MDPRESS_WORKFLOW_TESTS
        Self.previewBuilds += 1
        #endif
        let folder = try Self.scratchFolder()
        let site = folder.appendingPathComponent("Reader", isDirectory: true)
        var arguments = ["build", project.path, "--format", "site", "--output", site.path,
                         "--quiet", "--no-plugins", "--reading-preview"]
        if let file {
            arguments += ["--reading-file", file]
        }
        do {
            try await run(arguments, in: folder, readerLanguage: Self.readerLanguage,
                          previousPreview: previous)
            return site
        } catch {
            try? FileManager.default.removeItem(at: folder)
            throw error
        }
    }

    func plan(book: URL, file: String?, formats: Set<BookFormat>, choices: ExportChoices) async throws -> ExportPlan {
        if file == nil { try checkManuscript(book, rootLanguage: choices.rootLanguage) }
        let folder = try Self.scratchFolder()
        defer { try? FileManager.default.removeItem(at: folder) }
        let manifest = folder.appendingPathComponent("manifest.json")
        try Data().write(to: manifest)
        let output = try FileHandle(forWritingTo: manifest)
        defer { try? output.close() }
        let formats = BookFormat.allCases.filter(formats.contains).map(\.rawValue).joined(separator: ",")
        var args = ["build", book.path, "--format", formats, "--plan", "--json", "--quiet", "--no-plugins",
                    "--output", folder.appendingPathComponent("Edition.html").path]
        if let file { args += ["--file", file] }
        try await withTaskCancellationHandler {
            try await run(args + choices.arguments, in: folder, standardOutput: output)
        } onCancel: {
            Task { @MainActor in self.cancel() }
        }
        return try JSONDecoder().decode(ExportPlan.self, from: Data(contentsOf: manifest))
    }

    struct Approval {
        let choices: ExportChoices
        let digest: String
        let strict: Bool

        var arguments: [String] {
            choices.arguments + ["--expect-digest=" + digest] + (strict ? ["--strict"] : [])
        }
    }

    func export(book: URL, file: String? = nil, format: BookFormat, to destination: URL,
                approval: Approval? = nil, replacing previous: ReaderSourceMonitor.Revision? = nil) async throws {
        if file == nil { try checkManuscript(book, rootLanguage: approval?.choices.rootLanguage == true) }
        var arguments = ["build", book.path, "--format", format.rawValue, "--quiet", "--no-plugins"]
        if let file { arguments += ["--file", file] }
        if let approval { arguments += approval.arguments }
        if format == .site {
            try await exportWebsite(arguments: arguments, to: destination)
            await Task.detached(priority: .utility) { [executable] in
                KnowledgeExportRecord.rememberSite(project: book, index: destination.appendingPathComponent("index.html"),
                                                   executable: executable)
            }.value
            return
        }
        let files = FileManager.default
        let folder = try files.url(for: .itemReplacementDirectory, in: .userDomainMask,
                                   appropriateFor: destination.deletingLastPathComponent(), create: true)
        defer { try? files.removeItem(at: folder) }
        // The engine writes into staging. Check the actual replacement path
        // as well, so an omitted chapter's original is protected on Mac too.
        if previous != nil {
            // The CLI normalizes the suffix. A different suffix would check
            // a sibling rather than the file the user is replacing.
            guard destination.pathExtension == format.rawValue else {
                throw DesktopError.commandFailed(words("To replace an existing export, choose a .\(format.rawValue) file.",
                                                       "要替换已有成品，请选择扩展名为 .\(format.rawValue) 的文件。"))
            }
            try await run(arguments + ["--plan", "--output", destination.path], in: folder)
        }
        let artifact = folder.appendingPathComponent("Book.\(format.rawValue)")
        try await run(arguments + ["--output", artifact.path], in: folder)
        try Task.checkCancellation()
        try Self.installExport(artifact, at: destination, replacing: previous)
        await Task.detached(priority: .utility) {
            KnowledgeExportRecord.remember(project: book, output: destination)
        }.value
    }

    static func installExport(_ artifact: URL, at destination: URL, replacing previous: ReaderSourceMonitor.Revision?) throws {
        guard let size = try artifact.resourceValues(forKeys: [.fileSizeKey]).fileSize, size > 0 else {
            throw DesktopError.saveFailed
        }
        guard let previous else {
            guard renamex_np(artifact.path, destination.path, UInt32(RENAME_EXCL)) == 0 else {
                if errno == EEXIST { throw DesktopError.exportDestinationChanged }
                throw DesktopError.saveFailed
            }
            return
        }
        var failure: NSError?
        var outcome: DesktopError? = .saveFailed
        NSFileCoordinator().coordinate(writingItemAt: destination, options: .forReplacing, error: &failure) { url in
            var info = stat()
            guard lstat(url.path, &info) == 0, info.st_mode & S_IFMT == S_IFREG,
                  ReaderSourceMonitor.Revision.read(at: url) == previous else {
                outcome = .exportDestinationChanged
                return
            }
            if rename(artifact.path, url.path) == 0 { outcome = nil }
        }
        if let failure { throw failure }
        if let outcome { throw outcome }
    }

    func export(book: URL, file: String? = nil, collection: ExportCollection, approval: Approval? = nil) async throws {
        if file == nil { try checkManuscript(book, rootLanguage: approval?.choices.rootLanguage == true) }
        let files = FileManager.default
        let stage = try files.url(for: .itemReplacementDirectory, in: .userDomainMask,
                                  appropriateFor: collection.directory.deletingLastPathComponent(), create: true)
        defer { try? files.removeItem(at: stage) }
        let artifacts = stage.appendingPathComponent("Artifacts", isDirectory: true)
        try files.createDirectory(at: artifacts, withIntermediateDirectories: false)
        var args = ["build", book.path, "--format", collection.formats.map(\.rawValue).joined(separator: ","),
                    "--output", collection.entry(.html, in: artifacts).path, "--quiet", "--no-plugins"]
        if let file { args += ["--file", file] }
        if let approval { args += approval.arguments }
        try await run(args, in: stage)
        for format in collection.formats {
            let values = try collection.entry(format, in: artifacts).resourceValues(forKeys: [.isRegularFileKey, .fileSizeKey])
            guard values.isRegularFile == true, (values.fileSize ?? 0) > 0 else { throw DesktopError.saveFailed }
        }
        try Task.checkCancellation()
        if renamex_np(artifacts.path, collection.directory.path, UInt32(RENAME_EXCL)) != 0 {
            if errno == EEXIST { throw DesktopError.websiteDestinationExists }
            throw DesktopError.saveFailed
        }
        await Task.detached(priority: .utility) { [executable] in
            for format in collection.formats {
                if format == .site {
                    KnowledgeExportRecord.rememberSite(project: book, index: collection.entry(format), executable: executable)
                } else {
                    KnowledgeExportRecord.remember(project: book, output: collection.entry(format))
                }
            }
        }.value
    }

    private func exportWebsite(arguments: [String], to destination: URL) async throws {
        let files = FileManager.default
        let destinationPath = destination.path
        var entry = stat()
        if lstat(destinationPath, &entry) == 0 { throw DesktopError.websiteDestinationExists }
        guard errno == ENOENT else { throw DesktopError.saveFailed }

        let folder: URL
        do {
            folder = try files.url(for: .itemReplacementDirectory, in: .userDomainMask,
                                   appropriateFor: destination.deletingLastPathComponent(), create: true)
        } catch {
            throw DesktopError.saveFailed
        }
        defer { try? files.removeItem(at: folder) }

        let site = folder.appendingPathComponent("Website", isDirectory: true)
        try await run(arguments + ["--output", site.path], in: folder)
        let index = site.appendingPathComponent("index.html")
        guard let values = try? index.resourceValues(forKeys: [.isRegularFileKey, .fileSizeKey]),
              values.isRegularFile == true, (values.fileSize ?? 0) > 0 else { throw DesktopError.saveFailed }

        try Task.checkCancellation()
        // The staging directory is on the destination volume. Publish all files in one rename,
        // and reject a destination that appeared while the build was running.
        if renamex_np(site.path, destinationPath, UInt32(RENAME_EXCL)) != 0 {
            if errno == EEXIST { throw DesktopError.websiteDestinationExists }
            throw DesktopError.saveFailed
        }
    }

    private func checkManuscript(_ book: URL, rootLanguage: Bool = false) throws {
        let files = FileManager.default
        guard files.isReadableFile(atPath: book.path) else { throw DesktopError.unreadableManuscript }
        guard FolderProjectSnapshot.isBookSource("LANGS.md", in: book) == rootLanguage else {
            throw DesktopError.multilingualManuscript
        }
    }

    func cancel() {
        guard let activeProcess, activeProcess.isRunning, stoppingProcess !== activeProcess else { return }
        stoppingProcess = activeProcess
        activeProcess.terminate()
    }

    private func run(_ arguments: [String], in folder: URL, readerLanguage: String? = nil,
                     previousPreview: URL? = nil,
                     standardInput: FileHandle? = nil, standardOutput: FileHandle? = nil) async throws {
        try Task.checkCancellation()
        guard FileManager.default.isExecutableFile(atPath: executable.path) else {
            throw DesktopError.missingEngine
        }

        let log = folder.appendingPathComponent("export.log")
        try Data().write(to: log)
        let logHandle = try FileHandle(forWritingTo: log)
        defer { try? logHandle.close() }

        var arguments = arguments
        let command = arguments.first ?? "?"
        if DiagnosticsSettings.isDetailed, command == "build", !arguments.contains("--json"), let quiet = arguments.firstIndex(of: "--quiet") {
            arguments[quiet] = "--verbose"
        }
        let started = Date()
        AppLog.detail(.engine, "Running \(command)")

        let process = Process()
        process.executableURL = executable
        process.currentDirectoryURL = folder
        process.arguments = arguments
        if let readerLanguage {
            var environment = ProcessInfo.processInfo.environment
            environment["MDPRESS_READER_UI_LANGUAGE"] = readerLanguage
            environment["MDPRESS_NATIVE_SIDEBAR"] = "1"
            environment["MDPRESS_PREVIOUS_PREVIEW"] = previousPreview?.path
            process.environment = environment
        }
        process.standardInput = standardInput
        process.standardOutput = standardOutput ?? logHandle
        process.standardError = logHandle
        activeProcess = process
        defer { activeProcess = nil }

        let status = try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Int32, Error>) in
            process.terminationHandler = { child in
                continuation.resume(returning: child.terminationStatus)
            }
            do {
                try process.run()
            } catch {
                process.terminationHandler = nil
                continuation.resume(throwing: error)
            }
        }
        if Task.isCancelled {
            AppLog.info(.engine, "\(command) canceled")
            throw CancellationError()
        }
        let seconds = String(format: "%.1f", Date().timeIntervalSince(started))
        if status != 0 {
            let tail = Self.readLogTail(at: log)
            AppLog.error(.engine, "\(command) failed with exit status \(status) after \(seconds) s")
            AppLog.attach(.engine, "End of the \(command) log", tail)
            throw DesktopError.commandFailed(tail)
        }
        AppLog.detail(.engine, "\(command) finished in \(seconds) s")
        if DiagnosticsSettings.isDetailed, command == "build" {
            let tail = Self.readLogTail(at: log)
            if !tail.isEmpty { AppLog.attach(.engine, "End of the build log", tail) }
        }
    }

    private static func readLogTail(at url: URL) -> String {
        do {
            let handle = try FileHandle(forReadingFrom: url)
            defer { try? handle.close() }
            let length = try handle.seekToEnd()
            let limit: UInt64 = 16_384
            if length > limit { try handle.seek(toOffset: length - limit) } else { try handle.seek(toOffset: 0) }
            return String(decoding: try handle.read(upToCount: Int(limit)) ?? Data(), as: UTF8.self)
                .trimmingCharacters(in: .whitespacesAndNewlines)
        } catch {
            return ""
        }
    }
}
