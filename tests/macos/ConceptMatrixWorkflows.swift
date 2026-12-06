import AppKit
import SwiftUI

/// The Graph's concept × chapter matrix, counted from a real book: each
/// concept's passages per chapter, the passages behind a cell, the orders it
/// can be read in, and how it draws.
@main
struct ConceptMatrixWorkflows {
    @MainActor
    static func main() async throws {
        let files = FileManager.default
        let root = try DesktopExport.scratchFolder()
        defer { try? files.removeItem(at: root) }
        let book = root.appendingPathComponent("Book", isDirectory: true)
        try files.createDirectory(at: book, withIntermediateDirectories: false)
        let chapters = [
            "book.yaml": "book:\n  title: Matrix\n  language: en\n",
            "SUMMARY.md": """
            # Summary

            * [Cross References](refs.md)
            * [Captions and Figures](figures.md)
            * [PDF Output](pdf.md)
            * [Glossary](GLOSSARY.md)
            """,
            "GLOSSARY.md": """
            # Glossary

            ## Figure caption

            The text under a figure.

            ## Page number

            Where a reference lands in print.
            """,
            "refs.md": """
            # Cross References

            ## Numbering

            Every figure caption gets a chapter number. A figure caption reads Figure 3-2.

            ## Anchors

            Each heading becomes an anchor that a link can target.
            """,
            "figures.md": """
            # Captions and Figures

            ## Placement

            A figure caption sits under its image.

            ## Numbering Captions

            The figure caption is numbered by chapter.

            ## Tables

            A table caption sits above the table, but this is no figure caption rule.
            """,
            "pdf.md": """
            # PDF Output

            ## Page Layout

            In the PDF, each cross reference becomes a page number.
            """,
        ]
        for (name, text) in chapters {
            try text.write(to: book.appendingPathComponent(name), atomically: true, encoding: .utf8)
        }
        let engine = DesktopExport(executable: URL(fileURLWithPath: CommandLine.arguments[1]))
        let site = try await engine.makePreview(book: book)
        defer { try? files.removeItem(at: site.deletingLastPathComponent()) }

        let map = try BookKnowledgeMap.build(in: site)
        let index = try BookPassageIndex.build(in: site)
        let matrix = try ConceptMatrix.build(map: map, index: index)
        try require(matrix.columns.map(\.id).prefix(3) == ["refs.html", "figures.html", "pdf.html"],
                    "Columns follow the reading order: \(matrix.columns.map(\.id))")
        guard let caption = matrix.rows.first(where: { $0.title.lowercased() == "figure caption" }),
              let page = matrix.rows.first(where: { $0.title.lowercased() == "page number" }) else {
            throw Failure("The glossary's concepts are rows: \(matrix.rows.map(\.title)) from \(map.concepts.map(\.title))")
        }
        try require(caption.counts[0] == 1 && caption.counts[1] == 3 && caption.counts[2] == 0,
                    "A row counts the passages per chapter: \(caption.counts)")
        try require(caption.total >= 4 && caption.spread >= 2 && caption.first == 0, "A row knows its total, spread and start")
        try require(page.first == 2, "A concept first named later starts later: \(page.counts)")
        try require(matrix.peak >= 3, "The darkest cell is the busiest one")
        let behind = matrix.passages(row: caption.id, column: 1)
        try require(behind.count == 3 && behind.allSatisfy { $0.chapter == "figures.html" },
                    "A cell lists the passages behind it: \(behind.map(\.heading))")
        try require(matrix.passages(row: caption.id, column: 2).isEmpty, "An empty cell lists nothing")
        try require(matrix.rows(in: .firstAppearance).first?.first == 0, "Reading order starts with the earliest concept")
        try require(matrix.rows(in: .mostDiscussed).first?.total == matrix.rows.map(\.total).max(),
                    "Most discussed puts the busiest concept first")

        // A long book is counted quickly enough to show on opening the matrix.
        let big = URL(fileURLWithPath: CommandLine.arguments.count > 2 ? CommandLine.arguments[2] : "")
        if CommandLine.arguments.count > 2, files.fileExists(atPath: big.appendingPathComponent("search-index.json").path) {
            let bigMap = try BookKnowledgeMap.build(in: big)
            let bigIndex = try BookPassageIndex.build(in: big)
            let started = ContinuousClock.now
            let bigMatrix = try ConceptMatrix.build(map: bigMap, index: bigIndex)
            let elapsed = ContinuousClock.now - started
            print("Counted \(bigMatrix.rows.count) concepts × \(bigMatrix.columns.count) chapters in \(elapsed)")
            try require(elapsed < .seconds(3), "A long book's matrix is counted in a moment, took \(elapsed)")
            try await snapshot(bigMatrix, name: "matrix-big")
        }
        try await snapshot(matrix, name: "matrix")
        print("Concept matrix workflows passed")
    }

    @MainActor
    private static func snapshot(_ matrix: ConceptMatrix, name: String) async throws {
        for appearance in [NSAppearance.Name.aqua, .darkAqua] {
            let view = ConceptMatrixView(matrix: matrix, tint: .accentColor, open: { _ in })
            let host = NSHostingView(rootView: view.frame(width: 900, height: 520).background(Color(nsColor: .windowBackgroundColor)))
            host.appearance = NSAppearance(named: appearance)
            host.frame = NSRect(x: 0, y: 0, width: 900, height: 520)
            host.layoutSubtreeIfNeeded()
            try await Task.sleep(for: .milliseconds(300))
            host.layoutSubtreeIfNeeded()
            guard let bitmap = host.bitmapImageRepForCachingDisplay(in: host.bounds) else { throw Failure("No bitmap") }
            host.cacheDisplay(in: host.bounds, to: bitmap)
            if let folder = ProcessInfo.processInfo.environment["MDPRESS_SNAPSHOT_DIR"],
               let png = bitmap.representation(using: .png, properties: [:]) {
                try png.write(to: URL(fileURLWithPath: folder).appendingPathComponent("\(name)-\(appearance.rawValue).png"))
            }
        }
    }

    private static func require(_ condition: Bool, _ message: String) throws {
        guard condition else { throw Failure(message) }
    }

    private struct Failure: Error, CustomStringConvertible {
        let description: String
        init(_ description: String) { self.description = description }
    }
}
