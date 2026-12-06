import AppKit
import SwiftUI

/// Places where a book names its own chapters and sections without a link:
/// found in running text only, never in code, headings or existing links;
/// written into the Markdown only as accepted, only into files unchanged
/// since, and taken out again by undo.
@main
struct LinkSuggestionsWorkflows {
    @MainActor
    static func main() async throws {
        let files = FileManager.default
        let root = try DesktopExport.scratchFolder()
        defer { try? files.removeItem(at: root) }
        let book = root.appendingPathComponent("Book", isDirectory: true)
        try files.createDirectory(at: book.appendingPathComponent("guide"), withIntermediateDirectories: true)
        let chapters = [
            "book.yaml": "book:\n  title: Links\n  language: en\n",
            "SUMMARY.md": """
            # Summary

            * [Cross References](refs.md)
            * [Captions and Figures](guide/figures.md)
            * [PDF Output](guide/pdf.md)
            """,
            "refs.md": """
            ---
            note: Captions and Figures in front matter stay as they are
            ---

            # Cross References

            Cross references point at a numbered place. Captions and Figures explains the numbers,
            and captions and figures appear again later.

            ```
            Captions and Figures inside code stays as it is
            ```

                Captions and Figures in indented code too

            Run `PDF Output` in code, or read [PDF Output](guide/pdf.md) already linked.

            ## Running Numbers

            Every figure gets a chapter number.
            """,
            "guide/figures.md": """
            # Captions and Figures

            ## Figure Captions

            A figure caption sits under its image. Cross references number it; see Cross References for how,
            and the Running Numbers section for how they count.

            ## PDF Output notes

            Nothing to add.
            """,
            "guide/pdf.md": """
            # PDF Output

            ## Page Layout

            The PDF turns each cross reference into a page number. Figure Captions keep their numbers.
            """,
        ]
        for (name, text) in chapters {
            try text.write(to: book.appendingPathComponent(name), atomically: true, encoding: .utf8)
        }
        let engine = DesktopExport(executable: URL(fileURLWithPath: CommandLine.arguments[1]))
        let site = try await engine.makePreview(book: book)
        defer { try? files.removeItem(at: site.deletingLastPathComponent()) }
        let graph = try BookSectionGraph.build(in: site)
        func read(_ path: String) -> String? { (try? MarkdownDraft(contentsOf: book.appendingPathComponent(path)))?.text }

        let found = try BookLinkSuggestions.find(in: graph, site: site, read: read)
        let summary = found.map { "\($0.source): \($0.text) → \($0.destination)" }
        let refs = found.filter { $0.source == "refs.md" }
        try require(refs.map(\.text) == ["Captions and Figures"],
                    "Only the first mention in running text is suggested, and an already linked chapter isn't: \(summary)")
        try require(refs.first?.destination == "guide/figures.md", "A link points at the chapter's Markdown file: \(summary)")
        try require(refs.first?.excerpt.contains("explains the numbers") == true, "A suggestion shows its line")
        let figures = found.filter { $0.source == "guide/figures.md" }
        try require(figures.contains { $0.text == "Cross References" && $0.destination == "../refs.md" }
                    && !figures.contains { $0.text == "Cross references" },
                    "A Title Case name is linked where it's written in its capitals, not as a phrase; up a folder: \(summary)")
        try require(BookLinkSuggestions.names("Writing content", "writing content")
                    && !BookLinkSuggestions.names("Code Highlighting", "code highlighting")
                    && BookLinkSuggestions.names("Code Highlighting", "code Highlighting"),
                    "Case tells a name from a phrase only for Title Case titles")
        try require(figures.contains { $0.text == "Running Numbers" && $0.destination == "../refs.md#running-numbers" },
                    "A section's name links to its heading: \(summary)")
        try require(!figures.contains { $0.text == "PDF Output" }, "A name inside a heading isn't linked: \(summary)")
        let referenced = BookLinkSuggestions.suggestions(
            in: "See Cross References.\n\n[refs]: ../REFS.md\n", file: "guide/x.md", chapterTitle: "X",
            targets: [.init(key: "cross references", title: "Cross References",
                            section: refsSectionStandIn(graph), file: "refs.md")])
        try require(referenced.isEmpty, "A chapter linked by a reference definition, in any case, isn't suggested again")
        let pdf = found.filter { $0.source == "guide/pdf.md" }
        try require(pdf.contains { $0.text == "Figure Captions" && $0.destination == "figures.md#figure-captions" },
                    "A section in a file beside it links by name: \(summary)")

        // Writing the links changes only what was accepted, and the book then links them.
        let accepted = found.filter { $0.source != "guide/pdf.md" }
        let outcome = BookLinkSuggestions.apply(accepted) { book.appendingPathComponent($0) }
        try require(outcome.added == accepted.count && outcome.skipped == 0, "Every accepted link is written: \(outcome.added)")
        let written = try String(contentsOf: book.appendingPathComponent("refs.md"), encoding: .utf8)
        try require(written.contains("Cross references point at a numbered place. [Captions and Figures](guide/figures.md) explains"),
                    "The link replaces the name in place: \(written)")
        try require(written.contains("Captions and Figures inside code stays") && written.contains("in front matter stay"),
                    "Code and front matter are untouched")
        try require(try String(contentsOf: book.appendingPathComponent("guide/pdf.md"), encoding: .utf8) == chapters["guide/pdf.md"],
                    "A file with no accepted links isn't touched")
        let rebuilt = try await engine.makePreview(book: book)
        defer { try? files.removeItem(at: rebuilt.deletingLastPathComponent()) }
        let relinked = try BookSectionGraph.build(in: rebuilt)
        let again = try BookLinkSuggestions.find(in: relinked, site: rebuilt, read: read)
        try require(!again.contains { $0.source != "guide/pdf.md" }, "Once linked, nothing is suggested again: \(again.map(\.text))")
        guard let refsSection = relinked.sections.first(where: { $0.chapter == "refs.html" && $0.anchor == nil }) else {
            throw Failure("No refs section")
        }
        try require(relinked.relations(for: refsSection).outgoing.contains { $0.section.chapter == "guide/figures.html" },
                    "The book now links where it named the chapter")

        // A file changed since the links were found is left alone.
        let late = again.filter { $0.source == "guide/pdf.md" }
        try (chapters["guide/pdf.md"]! + "\nA new line.\n").write(to: book.appendingPathComponent("guide/pdf.md"), atomically: true,
                                                                   encoding: .utf8)
        let stale = BookLinkSuggestions.apply(late) { book.appendingPathComponent($0) }
        try require(stale.added == 0 && stale.skipped == late.count && !late.isEmpty, "Links into a changed file aren't written")

        // Undo takes the links out of the files still as they were left.
        let undone = BookLinkSuggestions.undo(outcome.written)
        try require(undone.kept == 0 && undone.restored.count == outcome.written.count, "Undo restores every file")
        try require(try String(contentsOf: book.appendingPathComponent("refs.md"), encoding: .utf8) == chapters["refs.md"],
                    "The file is as it was")

        // Prose rules on their own.
        let markdown = "Read Cross References now.\n\n    Cross References in code\n\n| a |\n|---|\n| Cross References |\n"
        let prose = BookLinkSuggestions.proseRanges(in: markdown).map { (markdown as NSString).substring(with: $0) }
        try require(prose.contains { $0.contains("Read Cross References") } && !prose.contains { $0.contains("in code") }
                    && prose.contains { $0.contains("| Cross References |") }, "Tables are prose, indented code isn't: \(prose)")
        // Code, HTML and links that sit in quotes and lists, or wrap lines, take no link.
        let tricky = """
        > ```
        > Cross References in quoted code
        > ```

        1. Step:
            ```bash
            echo Cross References in listed code
            ```

        <div>
        Cross References in HTML
        </div>

        <!--
        Cross References in a comment

        still in it: Cross References
        -->

        <pre>
        Cross References preformatted

        Cross References still preformatted
        </pre>

        A span `wraps
        Cross References` here, and [a long
        Cross References link](x.md) too.

        Plain Cross References here.
        """
        let free = BookLinkSuggestions.proseRanges(in: tricky).map { (tricky as NSString).substring(with: $0) }
        let mentions = free.filter { $0.contains("Cross References") }
        try require(mentions.count == 1 && mentions[0].contains("Plain Cross References"),
                    "Only running text can take a link: \(mentions)")
        try require(BookLinkSuggestions.destination(from: "a/b/c.md", to: "a/My Notes.md") == "<../My Notes.md>",
                    "A path with spaces is written so Markdown reads it")

        try await snapshot(found)
        print("Link suggestion workflows passed")
    }

    @MainActor
    private static func snapshot(_ suggestions: [BookLinkSuggestions.Suggestion]) async throws {
        for appearance in [NSAppearance.Name.aqua, .darkAqua] {
            let review = LinkSuggestionsReview(suggestions: suggestions, add: { _ in }, cancel: {})
            let host = NSHostingView(rootView: review.background(Color(nsColor: .windowBackgroundColor)))
            host.appearance = NSAppearance(named: appearance)
            host.frame = NSRect(x: 0, y: 0, width: 620, height: 520)
            host.layoutSubtreeIfNeeded()
            try await Task.sleep(for: .milliseconds(300))
            host.layoutSubtreeIfNeeded()
            guard let bitmap = host.bitmapImageRepForCachingDisplay(in: host.bounds) else { throw Failure("No bitmap") }
            host.cacheDisplay(in: host.bounds, to: bitmap)
            if let folder = ProcessInfo.processInfo.environment["MDPRESS_SNAPSHOT_DIR"],
               let png = bitmap.representation(using: .png, properties: [:]) {
                try png.write(to: URL(fileURLWithPath: folder).appendingPathComponent("links-\(appearance.rawValue).png"))
            }
        }
    }

    private static func refsSectionStandIn(_ graph: BookSectionGraph) -> BookSectionGraph.Section {
        graph.sections.first { $0.chapter == "refs.html" }!
    }

    private static func require(_ condition: Bool, _ message: String) throws {
        guard condition else { throw Failure(message) }
    }

    private struct Failure: Error, CustomStringConvertible {
        let description: String
        init(_ description: String) { self.description = description }
    }
}
