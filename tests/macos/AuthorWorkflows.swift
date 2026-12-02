import Foundation

@main
struct AuthorWorkflows {
    @MainActor
    static func main() async throws {
        let files = FileManager.default
        let root = try DesktopExport.scratchFolder()
        defer { try? files.removeItem(at: root) }
        // NLTokenizer can yield both "6.6.2" and its nested "6.2" in Chinese prose.
        let entry = [["f": "cache.html", "t": "显存管理", "x": "6.6.2 节讲解了 KV Cache 的显存管理。"]]
        try JSONSerialization.data(withJSONObject: entry).write(to: root.appendingPathComponent("search-index.json"))
        let map = try BookKnowledgeMap.build(in: root)
        precondition(map.concepts.first { $0.title == "显存管理" }?.sources.first?.excerpt.contains("6.6.2") == true)

        let engine = DesktopExport(executable: URL(fileURLWithPath: CommandLine.arguments[1]))
        for name in ["mkdocs.yml", "mkdocs.yaml"] {
            let mkdocs = root.appendingPathComponent(name)
            try "site_name: Docs".write(to: mkdocs, atomically: true, encoding: .utf8)
            let candidate = try FolderProjectSnapshot.scan(in: root).bookCandidate
            precondition(candidate == .book)
            try files.removeItem(at: mkdocs)
        }
        let manuscript = root.appendingPathComponent("My 书稿", isDirectory: true)
        let first = try await engine.createManuscript(at: manuscript)
        precondition(first.lastPathComponent == "preface.md" && files.fileExists(atPath: first.path))
        try "Edited manually".write(to: first, atomically: true, encoding: .utf8)
        do {
            _ = try await engine.createManuscript(at: manuscript)
            preconditionFailure("Creation replaced an existing manuscript")
        } catch DesktopError.websiteDestinationExists {}
        let edited = try String(contentsOf: first, encoding: .utf8)
        precondition(edited == "Edited manually")

        let csv = manuscript.appendingPathComponent("inventory.csv")
        try "Item,Tag\nDock,NP9006".write(to: csv, atomically: true, encoding: .utf8)
        try "Code\tItem\nZX802\tCamera".write(to: manuscript.appendingPathComponent("archive.TSV"),
                                            atomically: true, encoding: .utf8)
        let oversized = String(repeating: "a", count: 1024 * 1024 + 1) + "UNINDEXED"
        try oversized.write(to: manuscript.appendingPathComponent("large.csv"), atomically: true, encoding: .utf8)
        let index = try FolderProjectIndex.build(for: FolderProjectSnapshot.scan(in: manuscript))
        let hits = index.search("NP9006")
        precondition(hits.count == 1 && hits[0].item.kind == .table && hits[0].excerpt == "Dock,NP9006")
        precondition(index.search("ZX802").first?.item.name == "archive.TSV")
        precondition(index.isPartial && index.search("UNINDEXED").isEmpty)

        try "# Lecture\n\n[Table](inventory.csv)".write(to: first, atomically: true, encoding: .utf8)
        try "# Other\n\nPrivate draft marker".write(to: manuscript.appendingPathComponent("private.md"),
                                                     atomically: true, encoding: .utf8)
        let output = root.appendingPathComponent("Lecture.html")
        try await engine.export(book: manuscript, file: "preface.md", format: .html, to: output)
        let html = try String(contentsOf: output, encoding: .utf8)
        precondition(html.contains("Lecture") && html.contains("data:text/csv;base64,") && !html.contains("Private draft marker"))

        // Finder and the open panel resolve a single file to the same isolated export.
        let markdown = manuscript.appendingPathComponent("Release Notes.MARKDOWN")
        try "# Release Notes".write(to: markdown, atomically: true, encoding: .utf8)
        precondition(ManuscriptSelection(markdown)?.file == markdown.lastPathComponent)
        precondition(ManuscriptSelection(markdown)?.folder.standardizedFileURL == manuscript.standardizedFileURL)
        precondition(ManuscriptSelection(manuscript)?.folder == manuscript)
        precondition(ManuscriptSelection(manuscript.appendingPathComponent("inventory.csv")) == nil)
        precondition(ManuscriptSelection(manuscript.appendingPathComponent("missing.md")) == nil)

        let collection = ExportCollection(parent: root, name: "交流 v1.2", formats: [.epub, .site, .html])
        precondition(!files.fileExists(atPath: collection.directory.path))
        let expected = collection.formats.map { collection.entry($0) }
        try await engine.export(book: manuscript, file: "preface.md", collection: collection)
        precondition(expected.allSatisfy { files.fileExists(atPath: $0.path) })
        let page = try String(contentsOf: collection.entry(.site), encoding: .utf8)
        precondition(page.contains("Lecture") && !page.contains("Private draft marker"))
        do {
            try await engine.export(book: manuscript, file: "preface.md", collection: collection)
            preconditionFailure("An export replaced an existing collection")
        } catch DesktopError.websiteDestinationExists {}
        let next = ExportCollection(parent: root, name: collection.name, formats: Set(collection.formats))
        precondition(next.directory != collection.directory)
    }
}
