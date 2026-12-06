import AppKit
import SwiftUI

/// The section graph behind the reader's Section Relations panel, built from
/// a real book: links into and out of a section, places named without a link,
/// and sections in other chapters that cover the same ground.
@main
struct SectionRelationsWorkflows {
    @MainActor
    static func main() async throws {
        let files = FileManager.default
        let root = try DesktopExport.scratchFolder()
        defer { try? files.removeItem(at: root) }
        let book = root.appendingPathComponent("Book", isDirectory: true)
        try files.createDirectory(at: book, withIntermediateDirectories: false)
        let chapters = [
            "book.yaml": "book:\n  title: Relations\n  language: en\n",
            "SUMMARY.md": """
            # Summary

            * [Introduction](README.md)
            * [Cross References](refs.md)
            * [Captions and Figures](figures.md)
            * [PDF Output](pdf.md)
            """,
            "README.md": "# Introduction\n\nStart with [numbering](refs.md#numbering) before anything else.\n",
            "refs.md": """
            # Cross References

            Cross references point at a numbered place in the book.

            ## Numbering

            Every figure caption gets a chapter number and a running figure number, so a figure caption reads Figure 3-2.
            Numbering restarts with each chapter, and caption numbering follows the order of figures in the chapter.

            ## Anchors

            Each heading becomes an anchor that a link can target.
            """,
            "figures.md": """
            # Captions and Figures

            ## Figure Captions

            A figure caption sits under its image. Captions are numbered by chapter, and the running figure number
            restarts in every chapter, so caption numbering always follows the figures in reading order.
            """,
            "pdf.md": """
            # PDF Output

            ## Page Layout

            The PDF keeps Cross References working: each one becomes a page number.
            Margins, headers and footers are set by the theme.
            """,
        ]
        for (name, text) in chapters {
            try text.write(to: book.appendingPathComponent(name), atomically: true, encoding: .utf8)
        }

        let engine = DesktopExport(executable: URL(fileURLWithPath: CommandLine.arguments[1]))
        let site = try await engine.makePreview(book: book)
        defer { try? files.removeItem(at: site.deletingLastPathComponent()) }
        let started = ContinuousClock.now
        let graph = try BookSectionGraph.build(in: site)
        let elapsed = ContinuousClock.now - started

        func section(_ title: String) throws -> BookSectionGraph.Section {
            guard let found = graph.sections.first(where: { $0.title == title }) else {
                throw Failure("No section titled \(title) among \(graph.sections.map(\.title))")
            }
            return found
        }

        let numbering = try section("Numbering")
        try require(graph.section(for: numbering.position) == numbering, "A reading position finds its section")
        let chapterTop = ReadingPosition(chapter: numbering.chapter)
        try require(graph.section(for: chapterTop)?.anchor == nil, "The top of a chapter is its opening section")

        let intoNumbering = graph.relations(for: numbering)
        try require(intoNumbering.incoming.contains { $0.section.chapterTitle == "Introduction" && $0.context.contains("numbering") },
                    "A link into a section is listed with the words around it: \(intoNumbering.incoming)")
        try require(intoNumbering.related.contains { $0.section.title == "Figure Captions" },
                    "A section in another chapter about the same thing is related: \(intoNumbering.related)")
        try require(intoNumbering.related.allSatisfy { $0.section.chapter != numbering.chapter },
                    "Related sections come from other chapters")
        try require(intoNumbering.related.first { $0.section.title == "Figure Captions" }?.shared.isEmpty == false,
                    "A related section says what the two share")

        let introduction = try section("Introduction")
        let fromIntroduction = graph.relations(for: introduction)
        try require(fromIntroduction.outgoing.contains { $0.section == numbering }, "A link out of a section is listed")

        let layout = try section("Page Layout")
        let fromLayout = graph.relations(for: layout)
        try require(fromLayout.mentions.contains { $0.term == "Cross References" && $0.target.anchor == nil },
                    "A chapter named without a link is offered: \(fromLayout.mentions)")
        try require(fromLayout.mentions.first?.excerpt.contains("Cross References") == true,
                    "A mention shows the words around it as written")

        let anchors = try section("Anchors")
        try require(graph.relations(for: anchors).incomingToChapter.isEmpty,
                    "A link from inside the chapter is not a reference from elsewhere")
        try require(elapsed < .seconds(2), "The graph of a small book builds at once, took \(elapsed)")
        try await verifyPanel(site: site, numbering: numbering, layout: layout)
        try await verifyBackgroundPreparation(site: site, numbering: numbering)
        try verifyRefreshedLayout()
        print("Section relations workflows passed")
    }

    /// The panel follows the reader, keeps its list through a rebuild instead
    /// of flashing empty, and draws in light and dark.
    @MainActor
    private static func verifyPanel(site: URL, numbering: BookSectionGraph.Section,
                                    layout: BookSectionGraph.Section) async throws {
        let relations = SectionRelations()
        func shown() -> BookSectionGraph.Section? {
            if case .ready(let found) = relations.state { return found.section }
            return nil
        }
        relations.follow(numbering.position, in: site)
        try require(relations.state == .loading, "The panel says it is reading the book while the graph builds")
        try await wait("the first section's relations") { shown() == numbering }
        relations.follow(layout.position, in: site)
        try await wait("the next section's relations") { shown() == layout }
        relations.follow(ReadingPosition(chapter: "missing.html"), in: site)
        try await wait("a place outside the book") { relations.state == .outsideBook }

        // A save rebuilds the book into a new folder: the old list stays until the new one is ready.
        let rebuilt = site.deletingLastPathComponent().appendingPathComponent("Rebuilt", isDirectory: true)
        try FileManager.default.copyItem(at: site, to: rebuilt)
        relations.follow(numbering.position, in: site)
        try await wait("the section again") { shown() == numbering }
        relations.follow(numbering.position, in: rebuilt)
        try require(shown() == numbering, "A rebuilt book keeps the panel's list while it is read again")
        try await wait("the rebuilt book's relations") { shown() == numbering }

        for appearance in [NSAppearance.Name.aqua, .darkAqua] {
            let panel = SectionRelationsPanel(relations: relations, wiki: BookWikiKeeper(), highlights: [], open: { _ in }, openHighlight: { _ in },
                                              close: {})
            let host = NSHostingView(rootView: panel.frame(height: 640))
            host.appearance = NSAppearance(named: appearance)
            host.frame = NSRect(x: 0, y: 0, width: 280, height: 640)
            host.layoutSubtreeIfNeeded()
            try await Task.sleep(for: .milliseconds(300))
            host.layoutSubtreeIfNeeded()
            guard let bitmap = host.bitmapImageRepForCachingDisplay(in: host.bounds) else { throw Failure("No bitmap") }
            host.cacheDisplay(in: host.bounds, to: bitmap)
            if let folder = ProcessInfo.processInfo.environment["MDPRESS_SNAPSHOT_DIR"],
               let png = bitmap.representation(using: .png, properties: [:]) {
                try png.write(to: URL(fileURLWithPath: folder).appendingPathComponent("relations-\(appearance.rawValue).png"))
            }
        }
        relations.stop()
        try require(relations.state == .loading, "Closing the panel lets go of the graph")
    }

    /// Knowledge prepared in the background is there the moment the panel
    /// opens, and closing the panel keeps it for next time.
    @MainActor
    private static func verifyBackgroundPreparation(site: URL, numbering: BookSectionGraph.Section) async throws {
        UserDefaults.standard.removeObject(forKey: BookKnowledgePreparation.preference)
        try require(BookKnowledgePreparation.isEnabled, "Background preparation is on unless turned off")
        let relations = SectionRelations()
        relations.prepare(site)
        try require(relations.state == .loading, "Preparing in the background doesn't touch a closed panel")
        try await wait("the prepared graph") { relations.isPrepared(for: site) }
        relations.follow(numbering.position, in: site)
        guard case .ready(let found) = relations.state, found.section == numbering else {
            throw Failure("A prepared book shows the section's relations at once: \(relations.state)")
        }
        relations.pause()
        try require(relations.isPrepared(for: site), "Closing the panel keeps the prepared graph")
        relations.follow(numbering.position, in: site)
        guard case .ready = relations.state else { throw Failure("Reopening the panel shows the relations at once") }
        relations.stop()
        try require(!relations.isPrepared(for: site), "Closing the book lets go of the graph")

        let assistant = BookAssistant(bookID: UUID())
        let started = ContinuousClock.now
        await assistant.prepareIndex(for: site)
        try require(ContinuousClock.now - started < .seconds(2), "The assistant's passages are read ahead quickly")
    }

    /// A rebuilt book refreshes the Graph in place: nodes stay where the
    /// reader last saw them and a new concept lands beside its neighbour.
    private static func verifyRefreshedLayout() throws {
        let ids = (0..<24).map { "c\($0)" }
        let edges = (1..<24).map { BookKnowledgeMap.Edge(source: "c\($0 / 3)", target: "c\($0)", kind: .reference, strength: 1, sources: []) }
        let before = KnowledgeLayout.positions(ids: ids, edges: edges, center: nil)
        let added = BookKnowledgeMap.Edge(source: "c5", target: "new", kind: .reference, strength: 1, sources: [])
        let after = KnowledgeLayout.positions(ids: ids + ["new"], edges: edges + [added], center: nil, seed: before)
        let moved = ids.map { hypot(after[$0]!.x - before[$0]!.x, after[$0]!.y - before[$0]!.y) }.max() ?? 0
        try require(moved < 0.08, "Known nodes barely move when the map refreshes, moved \(moved)")
        let gap = hypot(after["new"]!.x - after["c5"]!.x, after["new"]!.y - after["c5"]!.y)
        try require(gap < 0.3, "A new concept appears beside its neighbour, \(gap) away")
        let fresh = KnowledgeLayout.positions(ids: ids + ["new"], edges: edges + [added], center: nil)
        try require(fresh.count == ids.count + 1, "A first layout places every node")
    }

    @MainActor
    private static func wait(_ label: String, timeout: Duration = .seconds(5),
                             until condition: @MainActor () -> Bool) async throws {
        let deadline = ContinuousClock.now + timeout
        while !condition() {
            guard ContinuousClock.now < deadline else { throw Failure("Timed out waiting for \(label)") }
            try await Task.sleep(for: .milliseconds(10))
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
