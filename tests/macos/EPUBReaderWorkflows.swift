import Foundation

private struct EPUBWorkflowFailure: Error {
    let detail: String
}

@main
struct EPUBReaderWorkflows {
    @MainActor
    static func main() async throws {
        guard CommandLine.arguments.count == 2 else {
            throw EPUBWorkflowFailure(detail: "Supply the path to the bundled mdPress engine.")
        }
        let executable = URL(fileURLWithPath: CommandLine.arguments[1])
        let scratch = try DesktopExport.scratchFolder()
        let files = FileManager.default
        defer { try? files.removeItem(at: scratch) }
        let engine = DesktopExport(executable: executable)
        let project = try await engine.makeSample(in: scratch)
        let source = scratch.appendingPathComponent("Sample.epub")
        let export = Process()
        export.executableURL = executable
        export.arguments = ["build", project.path, "--format", "epub", "--output", source.path, "--quiet", "--no-plugins"]
        try export.run()
        export.waitUntilExit()
        try check(export.terminationStatus == 0, "sample EPUB export failed")

        let book = try await EPUBBook.open(source, executable: executable)
        try check(!book.title.isEmpty, "sample package title is missing")
        try check(book.chapters.count > 1 && book.contents.count > 1, "sample spine or table of contents is missing")
        let actions = EPUBReaderActions()
        actions.prepareContents(for: book)
        try check(actions.contentsVisible, "navigable EPUB contents should open by default")
        actions.toggleContents()
        try check(!actions.contentsVisible, "the reader should still be able to hide EPUB contents")
        let chapter = book.chapters[1].path
        guard let chapterURL = book.url(for: chapter),
              let document = book.resource(for: chapterURL) else {
            throw EPUBWorkflowFailure(detail: "sample chapter was not available in the isolated resource scheme")
        }
        try check(document.mime == "application/xhtml+xml", "chapter MIME type missing")
        let chapterContent = try String(contentsOf: document.file, encoding: .utf8)
        try check(chapterContent.contains("<html"), "sample chapter did not unpack")
        try check(book.resource(for: URL(fileURLWithPath: document.file.path)) == nil, "file URLs must not resolve")
        let otherHost = URL(string: "mdpress-epub://other/\(chapterURL.path)")!
        try check(book.resource(for: otherHost) == nil, "untrusted scheme host must not resolve")
        let encodedSeparator = URL(string: "mdpress-epub://book/" + chapter.replacingOccurrences(of: "/", with: "%2f"))!
        try check(book.resource(for: encodedSeparator) == nil, "encoded separators must not resolve")

        let relocated = scratch.appendingPathComponent("Renamed.epub")
        try files.moveItem(at: source, to: relocated)
        let reopened = try await EPUBBook.open(relocated, executable: executable)
        try check(reopened.identity == book.identity, "relocating the EPUB changed its content identity")

        let suiteName = "mdpress.epub.fixture.\(UUID())"
        let defaults = UserDefaults(suiteName: suiteName)!
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let position = EPUBPosition(path: chapter, fraction: 0.375)
        actions.prepareContents(for: book, position: position)
        let otherTab = EPUBReaderActions()
        otherTab.prepareContents(for: book, position: EPUBPosition(path: book.chapters[0].path, fraction: 0.8))
        actions.prepareContents(for: book)
        try check(actions.position == position && otherTab.position?.fraction == 0.8, "duplicate EPUB tabs shared their reload position")
        position.store(for: book.identity, defaults: defaults)
        try check(EPUBPosition.load(for: reopened.identity, defaults: defaults) == position,
                  "reopened title did not restore its position")
        try check(EPUBPosition.load(for: "different-book", defaults: defaults) == nil, "books share a progress entry")
        EPUBPosition(path: chapter, fraction: -1).store(for: book.identity, defaults: defaults)
        try check(EPUBPosition.load(for: reopened.identity, defaults: defaults) == position, "invalid progress was stored")

        let invalid = scratch.appendingPathComponent("Invalid.epub")
        try Data("not an EPUB".utf8).write(to: invalid)
        do {
            _ = try await EPUBBook.open(invalid, executable: executable)
            throw EPUBWorkflowFailure(detail: "invalid EPUB opened successfully")
        } catch EPUBBook.OpenError.invalid {
            // Malformed publications must return a format-specific error.
        }
    }

    private static func check(_ success: Bool, _ explanation: String) throws {
        if !success { throw EPUBWorkflowFailure(detail: explanation) }
    }
}
