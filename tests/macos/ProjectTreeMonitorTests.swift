import Foundation

@main
struct ProjectTreeMonitorTests {
    @MainActor
    static func main() async throws {
        let fm = FileManager.default
        let book = fm.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? fm.removeItem(at: book) }
        let chapterFolder = book.appendingPathComponent("2026/01_Post")
        try fm.createDirectory(at: chapterFolder, withIntermediateDirectories: true)
        try fm.createDirectory(at: book.appendingPathComponent(".agents"), withIntermediateDirectories: true)
        try fm.createDirectory(at: book.appendingPathComponent("_images"), withIntermediateDirectories: true)
        let summary = book.appendingPathComponent("SUMMARY.md")
        let chapter = chapterFolder.appendingPathComponent("Post.md")
        try Data("# Contents\n\n- [Post](2026/01_Post/)\n".utf8).write(to: summary)
        try Data("# Post\n".utf8).write(to: chapter)

        var known: Set<String> = ["SUMMARY.md", "2026", "2026/01_Post", "2026/01_Post/Post.md", "_images"]
        var changes: [ProjectTreeMonitor.Change] = []
        let monitor = ProjectTreeMonitor()
        monitor.setRoot(book, isKnown: { known.contains($0) }) { changes.append($0) }

        // FSEvents can deliver the fixture's creation after the stream starts.
        // Wait for a later write before testing edits to the same paths.
        known.insert("Ready.md")
        let ready = book.appendingPathComponent("Ready.md")
        for attempt in 1...15 {
            try Data("# Ready \(attempt)".utf8).write(to: ready)
            try await Task.sleep(for: .seconds(1))
            if changes.contains(where: { $0.paths.contains("Ready.md") }) { break }
        }
        precondition(changes.contains { $0.paths.contains("Ready.md") }, "No events after starting the stream")
        changes.removeAll()

        // Hidden folders and files that are not Markdown say nothing about the book.
        try Data("notes".utf8).write(to: book.appendingPathComponent(".agents/changelog.md"), options: .atomic)
        try Data([0x89, 0x50]).write(to: book.appendingPathComponent("_images/cover.png"), options: .atomic)

        // Another editor rewrites SUMMARY.md: the book changes, its files do not.
        try Data("# Contents\n\n- [Post, renamed](2026/01_Post/)\n".utf8).write(to: summary, options: .atomic)
        await expect("SUMMARY.md") { changes.contains { $0.paths.contains("SUMMARY.md") } }
        precondition(changes.allSatisfy { $0.paths.isSubset(of: ["Ready.md", "SUMMARY.md"]) && !$0.structural },
                     "Unexpected changes alongside the edit: \(changes)")

        // mdPress's own save is acknowledged and not reported.
        changes.removeAll()
        var draft = try MarkdownDraft(contentsOf: chapter)
        draft.text = "# Post\n\nSaved in mdPress.\n"
        let saved = try draft.save(to: chapter)
        monitor.acknowledge(chapter, revision: saved)
        // Wait for a later, distinct write instead of assuming the stream is
        // caught up after a fixed sleep. Duplicate SUMMARY events may arrive.
        known.insert("book.yaml")
        try Data("title: Example".utf8).write(to: book.appendingPathComponent("book.yaml"))
        await expect("book.yaml") { changes.contains { $0.paths.contains("book.yaml") } }
        precondition(changes.allSatisfy { $0.paths.isSubset(of: ["Ready.md", "book.yaml", "SUMMARY.md"]) && !$0.structural },
                     "The app's own save or unrelated paths were reported: \(changes)")

        // A save from outside after the app's save is reported.
        try Data("# Post\n\nEdited elsewhere.\n".utf8).write(to: chapter, options: .atomic)
        await expect("external save") { changes.contains { $0.paths.contains("2026/01_Post/Post.md") } }

        // Renaming a chapter's folder in Finder changes the listing.
        changes.removeAll()
        let renamed = book.appendingPathComponent("2026/01_Renamed")
        let before = ReaderSourceMonitor.Revision.read(at: chapter)
        try fm.moveItem(at: chapterFolder, to: renamed)
        await expect("both paths of the folder rename") {
            let paths = changes.reduce(into: Set<String>()) { $0.formUnion($1.paths) }
            return changes.contains(where: \.structural) && paths.contains("2026/01_Post") && paths.contains("2026/01_Renamed")
        }
        // The moved file is the same file, so the reader can follow it.
        let after = ReaderSourceMonitor.Revision.read(at: renamed.appendingPathComponent("Post.md"))
        precondition(before != nil && after != nil && before!.isSameFile(as: after!), "A move changed the file's identity")
        known.remove("2026/01_Post")
        known.insert("2026/01_Renamed")

        // A stopped monitor stays quiet.
        changes.removeAll()
        monitor.setRoot(nil)
        try Data("# Contents\n".utf8).write(to: summary, options: .atomic)
        try await Task.sleep(for: .milliseconds(700))
        precondition(changes.isEmpty, "A stopped monitor reported \(changes)")

        // The system can take a while to start sending events. A change made
        // right after the folder opened must not get lost meanwhile.
        let start = ContinuousClock.now
        monitor.setRoot(book, isKnown: { _ in true }) { changes.append($0) }
        precondition(ContinuousClock.now - start < .seconds(1), "Opening a folder waited for the event service")
        try Data("# Contents\n\nEarly.\n".utf8).write(to: summary, options: .atomic)
        await expect("a change made at once") { changes.contains { $0.structural || $0.paths.contains("SUMMARY.md") } }
        print("Project tree monitor reported outside edits and renames, and skipped hidden files and the app's own saves")
    }

    @MainActor
    private static func expect(_ event: String, _ condition: () -> Bool) async {
        let deadline = ContinuousClock.now + .seconds(15)
        while !condition() && ContinuousClock.now < deadline {
            try? await Task.sleep(for: .milliseconds(50))
        }
        precondition(condition(), "Timed out waiting for \(event)")
    }
}
