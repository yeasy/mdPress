import Foundation

enum BookFormat: String, CaseIterable, Identifiable {
    case html, pdf, epub

    var id: Self { self }
    var title: String { rawValue.uppercased() }
}

enum DesktopError: Error {
    case missingEngine
    case unreadableManuscript
    case multilingualManuscript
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
        try await run(["quickstart", book.path], in: folder)
        return book
    }

    func makePreview(book: URL) async throws -> URL {
        let folder = try Self.scratchFolder()
        let site = folder.appendingPathComponent("Reader", isDirectory: true)
        do {
            try checkManuscript(book)
            try await run(["build", book.path, "--format", "site", "--output", site.path,
                           "--quiet", "--no-plugins", "--reading-preview"], in: folder,
                          readerLanguage: words("en", "zh-Hans"))
            return site
        } catch {
            try? FileManager.default.removeItem(at: folder)
            throw error
        }
    }

    func export(book: URL, format: BookFormat, to destination: URL) async throws {
        try checkManuscript(book)
        let files = FileManager.default
        let folder = try Self.scratchFolder()
        defer { try? files.removeItem(at: folder) }

        let artifact = folder.appendingPathComponent("Book.\(format.rawValue)")
        try await run(["build", book.path, "--format", format.rawValue, "--output", artifact.path,
                       "--quiet", "--no-plugins"], in: folder)
        do {
            let contents = try Data(contentsOf: artifact, options: .mappedIfSafe)
            guard !contents.isEmpty else { throw DesktopError.saveFailed }
            try contents.write(to: destination, options: .atomic)
        } catch {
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

    private func run(_ arguments: [String], in folder: URL, readerLanguage: String? = nil) async throws {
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
        process.standardOutput = logHandle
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
