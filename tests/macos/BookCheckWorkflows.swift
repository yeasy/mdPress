import AppKit
import SwiftUI

/// A whole-book check: names spelled more than one way, sections named
/// before the chapter that explains them, and glossary terms no chapter
/// uses. Only running text counts, and fixes are written only as accepted.
@main
struct BookCheckWorkflows {
    @MainActor
    static func main() async throws {
        let files = FileManager.default
        let root = try DesktopExport.scratchFolder()
        defer { try? files.removeItem(at: root) }
        let book = root.appendingPathComponent("Book", isDirectory: true)
        try files.createDirectory(at: book, withIntermediateDirectories: false)
        let chapters = [
            "book.yaml": "book:\n  title: Check\n  language: en\n",
            "SUMMARY.md": """
            # Summary

            * [Getting Started](start.md)
            * [Publishing](publish.md)
            * [Glossary](GLOSSARY.md)
            """,
            "start.md": """
            # Getting Started

            Push the book to GitHub and read the Page Layout notes later. A Github account is free.
            Github workflow builds it on a Github-hosted runner, as Gödel might have liked.
            Write in Markdown on macOS; the GitHub app helps. MacOS users can also use `Github` in code.

            ```
            Github stays as it is in code
            ```

            NOTE: capitals are emphasis. See github.com/example for more, or ```Github left open.
            """,
            "publish.md": """
            # Publishing

            ## Page Layout

            GitHub Pages serves the site; GitHub builds it on push. Each page has a Front Matter block.
            Github is how some write it. macOS and macOS again.

            ## Github workflow

            GitHub runs the build. GitHub hosts it too, with `git rebase` in its history. Gödel again.
            """,
            "GLOSSARY.md": """
            # Glossary

            ## Front Matter

            The metadata block at the top of a page.

            ## Webhook

            A request one service sends another when something happens.

            ## Rebase

            Moving commits onto another base.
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

        let report = try BookCheck.run(on: graph, site: site, read: read)

        // Spelling: the way most of the book writes a name, and where it is written otherwise.
        let github = report.spellings.first { $0.preferred == "GitHub" }
        try require(github != nil, "GitHub is found spelled more than one way: \(report.spellings.map(\.preferred))")
        try require(github?.variants.map(\.text) == ["Github"] && github?.occurrences.count == 4,
                    "Only prose counts, not code or an address: \(github?.occurrences.map(\.excerpt) ?? [])")
        try require(!report.spellings.contains { $0.preferred.lowercased() == "macos" },
                    "A word that differs only in its first letter is how a sentence begins: \(report.spellings.map(\.preferred))")
        try require(!report.spellings.contains { $0.preferred.lowercased() == "note" || $0.preferred.lowercased() == "markdown" },
                    "Capitals for emphasis and a different first letter aren't spellings")
        try require(!report.spellings.contains { $0.preferred.lowercased() == "del" },
                    "A word with an accented letter is one word: \(report.spellings.map(\.preferred))")

        // Named early: a later section named without a link.
        try require(report.namedEarly.map(\.text) == ["Page Layout", "Github workflow"] && report.namedEarly.first?.source == "start.md",
                    "A section named before its chapter is found: \(report.namedEarly.map(\.text))")

        // Glossary: the engine links each use, so a term with none is unused.
        try require(report.unusedTerms.map(\.term) == ["Webhook"],
                    "A glossary term no chapter uses is listed; one in use, even only in code, isn't: \(report.unusedTerms.map(\.term))")

        // Fixing writes the chosen spellings and links, and undo takes them back.
        // A name both respelled and linked becomes one link with the new spelling.
        let edits = BookCheck.edits(spellings: github.map { [$0] } ?? [], links: report.namedEarly)
        try require(edits.count == 5, "The respelling inside a link joins the link: \(edits.map(\.replacement))")
        let outcome = MarkdownEdits.apply(edits) { book.appendingPathComponent($0) }
        try require(outcome.added == 5 && outcome.skipped == 0, "Every chosen fix is written: \(outcome.added) \(outcome.skipped)")
        let start = try String(contentsOf: book.appendingPathComponent("start.md"), encoding: .utf8)
        try require(start.contains("A GitHub account") && start.contains("`Github` in code") && start.contains("Github stays")
                    && start.contains("[Page Layout](publish.md#page-layout)")
                    && start.contains("[GitHub workflow](publish.md#github-workflow)") && start.contains("GitHub-hosted"),
                    "Fixes change only prose: \(start)")
        let rebuilt = try await engine.makePreview(book: book)
        defer { try? files.removeItem(at: rebuilt.deletingLastPathComponent()) }
        let again = try BookCheck.run(on: try BookSectionGraph.build(in: rebuilt), site: rebuilt, read: read)
        try require(!again.spellings.contains { $0.preferred == "GitHub" } && again.namedEarly.isEmpty,
                    "Fixed problems aren't found again")
        let undone = MarkdownEdits.undo(outcome.written)
        try require(undone.kept == 0, "Undo restores the files")
        try require(try String(contentsOf: book.appendingPathComponent("start.md"), encoding: .utf8) == chapters["start.md"],
                    "The file is as it was")

        try verifyPersistentUndo(in: root)
        try await snapshot(report)
        print("Book check workflows passed")
    }

    private static func verifyPersistentUndo(in root: URL) throws {
        let storage = root.appendingPathComponent("History")
        let folder = root.appendingPathComponent("Batch")
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        var edits: [MarkdownEdits.Edit] = []
        for n in 1...20 {
            let path = "\(n).md"
            try "old".write(to: folder.appendingPathComponent(path), atomically: true, encoding: .utf8)
            edits.append(.init(source: path, range: NSRange(location: 0, length: 3), text: "old",
                               replacement: "new", revision: BookLinkSuggestions.digest("old")))
        }
        let snapshot = try FolderProjectSnapshot.scan(in: folder)
        let outcome = MarkdownEdits.apply(edits, resolve: snapshot.fileURL)
        try require(outcome.written.count == 20, "All batch files changed")
        let history = LocalHistory(directory: storage, isEnabled: { true })
        history.rememberBatch(outcome.written.map { ($0.source, $0.before, $0.after, $0.count) }, in: snapshot.root)
        let other = folder.appendingPathComponent("12.md")
        try "edited elsewhere".write(to: other, atomically: true, encoding: .utf8)
        let reopened = LocalHistory(directory: storage, isEnabled: { true })
        let batch = MarkdownEdits.lastBatch(in: snapshot, history: reopened, busy: { _ in false })
        try require(batch.skipped == ["12.md"] && batch.available.count == 19, "Only the conflicting file stays out")
        let restored = MarkdownEdits.undo(batch.available).restored
        try require(restored.count == 19, "The rest of the batch survives relaunch")
        reopened.didUndo(restored.map { ($0.source, $0.before, $0.after) }, in: snapshot.root)
        try require(reopened.lastBatch(in: snapshot.root).map(\.source) == ["12.md"], "A partial undo keeps pending history")
        try require(try String(contentsOf: other, encoding: .utf8) == "edited elsewhere", "Other edits survive undo")
        // A canonically equivalent edit in another app is still a new revision.
        try "e\u{301}".write(to: other, atomically: true, encoding: .utf8)
        let changed = MarkdownEdits.Written(source: "12.md", url: other, before: "old", after: "é", revision: nil, count: 1)
        try require(MarkdownEdits.undo([changed]).kept == 1, "Compare exact source bytes before writing")
        try reopened.removeAll()
        try require(reopened.lastBatch(in: snapshot.root).isEmpty, "Clearing history clears batch metadata")
    }

    @MainActor
    private static func snapshot(_ report: BookCheck.Report) async throws {
        for appearance in [NSAppearance.Name.aqua, .darkAqua] {
            let view = BookCheckReview(report: report, fix: { _ in }, openTerm: { _, _ in }, cancel: {})
                .background(Color(nsColor: .windowBackgroundColor))
            let host = NSHostingView(rootView: view)
            host.appearance = NSAppearance(named: appearance)
            host.frame = NSRect(x: 0, y: 0, width: 640, height: 600)
            host.layoutSubtreeIfNeeded()
            try await Task.sleep(for: .milliseconds(300))
            host.layoutSubtreeIfNeeded()
            guard let bitmap = host.bitmapImageRepForCachingDisplay(in: host.bounds) else { throw Failure("No bitmap") }
            host.cacheDisplay(in: host.bounds, to: bitmap)
            if let folder = ProcessInfo.processInfo.environment["MDPRESS_SNAPSHOT_DIR"],
               let png = bitmap.representation(using: .png, properties: [:]) {
                try png.write(to: URL(fileURLWithPath: folder).appendingPathComponent("check-\(appearance.rawValue).png"))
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
