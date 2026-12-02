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
    case saveFailed
    case commandFailed(String)
}

// The bundled driver uses a private working folder and writes the selected
// destination only once the export has finished successfully.
@MainActor
final class DesktopExport {
    private let executable: URL
    private var activeProcess: Process?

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

    func makeSample(in folder: URL) async throws -> URL {
        let book = folder.appendingPathComponent("Sample Book", isDirectory: true)
        try await run(["quickstart", book.path, "--lang", words("en-US", "zh-CN")], in: folder)
        return book
    }

    func createManuscript(at destination: URL) async throws -> URL {
        let files = FileManager.default
        let stage = try files.url(for: .itemReplacementDirectory, in: .userDomainMask,
                                  appropriateFor: destination.deletingLastPathComponent(), create: true)
        defer { try? files.removeItem(at: stage) }
        let source = stage.appendingPathComponent(destination.lastPathComponent, isDirectory: true)
        try await run(["quickstart", source.path, "--lang", words("en-US", "zh-CN")], in: stage)
        try Task.checkCancellation()
        guard renamex_np(source.path, destination.path, UInt32(RENAME_EXCL)) == 0 else {
            if errno == EEXIST { throw DesktopError.websiteDestinationExists }
            throw DesktopError.saveFailed
        }
        return destination.appendingPathComponent("preface.md")
    }

    func makePreview(book: URL) async throws -> URL {
        try checkManuscript(book)
        return try await makeReadingPreview(project: book)
    }

    func makeFilePreview(project: URL, file: String) async throws -> URL {
        try await makeReadingPreview(project: project, file: file)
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

    private func makeReadingPreview(project: URL, file: String? = nil) async throws -> URL {
        let folder = try Self.scratchFolder()
        let site = folder.appendingPathComponent("Reader", isDirectory: true)
        var arguments = ["build", project.path, "--format", "site", "--output", site.path,
                         "--quiet", "--no-plugins", "--reading-preview"]
        if let file {
            arguments += ["--reading-file", file]
        }
        do {
            try await run(arguments, in: folder, readerLanguage: words("en", "zh-Hans"))
            return site
        } catch {
            try? FileManager.default.removeItem(at: folder)
            throw error
        }
    }

    func export(book: URL, file: String? = nil, format: BookFormat, to destination: URL) async throws {
        if file == nil { try checkManuscript(book) }
        var arguments = ["build", book.path, "--format", format.rawValue, "--quiet", "--no-plugins"]
        if let file { arguments += ["--file", file] }
        if format == .site {
            try await exportWebsite(arguments: arguments, to: destination)
            return
        }
        let files = FileManager.default
        let folder = try Self.scratchFolder()
        defer { try? files.removeItem(at: folder) }

        let artifact = folder.appendingPathComponent("Book.\(format.rawValue)")
        try await run(arguments + ["--output", artifact.path], in: folder)
        try Task.checkCancellation()
        do {
            let contents = try Data(contentsOf: artifact, options: .mappedIfSafe)
            guard !contents.isEmpty else { throw DesktopError.saveFailed }
            try contents.write(to: destination, options: .atomic)
        } catch {
            throw DesktopError.saveFailed
        }
    }

    func export(book: URL, file: String? = nil, collection: ExportCollection) async throws {
        if file == nil { try checkManuscript(book) }
        let files = FileManager.default
        let stage = try files.url(for: .itemReplacementDirectory, in: .userDomainMask,
                                  appropriateFor: collection.directory.deletingLastPathComponent(), create: true)
        defer { try? files.removeItem(at: stage) }
        let artifacts = stage.appendingPathComponent("Artifacts", isDirectory: true)
        try files.createDirectory(at: artifacts, withIntermediateDirectories: false)
        var args = ["build", book.path, "--format", collection.formats.map(\.rawValue).joined(separator: ","),
                    "--output", collection.entry(.html, in: artifacts).path, "--quiet", "--no-plugins"]
        if let file { args += ["--file", file] }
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

    private func checkManuscript(_ book: URL) throws {
        let files = FileManager.default
        guard files.isReadableFile(atPath: book.path) else { throw DesktopError.unreadableManuscript }
        guard !files.fileExists(atPath: book.appendingPathComponent("LANGS.md").path) else {
            throw DesktopError.multilingualManuscript
        }
    }

    func cancel() {
        if let activeProcess, activeProcess.isRunning {
            activeProcess.terminate()
        }
    }

    private func run(_ arguments: [String], in folder: URL, readerLanguage: String? = nil,
                     standardOutput: FileHandle? = nil) async throws {
        try Task.checkCancellation()
        guard FileManager.default.isExecutableFile(atPath: executable.path) else {
            throw DesktopError.missingEngine
        }

        let log = folder.appendingPathComponent("export.log")
        try Data().write(to: log)
        let logHandle = try FileHandle(forWritingTo: log)
        defer { try? logHandle.close() }

        let process = Process()
        process.executableURL = executable
        process.currentDirectoryURL = folder
        process.arguments = arguments
        if let readerLanguage {
            var environment = ProcessInfo.processInfo.environment
            environment["MDPRESS_READER_UI_LANGUAGE"] = readerLanguage
            process.environment = environment
        }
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
        try Task.checkCancellation()
        if status != 0 {
            throw DesktopError.commandFailed(Self.readLogTail(at: log))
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
