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
        try await Task.sleep(for: .milliseconds(300))

        var known: Set<String> = ["SUMMARY.md", "2026", "2026/01_Post", "2026/01_Post/Post.md", "_images"]
        var changes: [ProjectTreeMonitor.Change] = []
        let monitor = ProjectTreeMonitor()
        monitor.setRoot(book, isKnown: { known.contains($0) }) { changes.append($0) }

        // Hidden folders and files that are not Markdown say nothing about the book.
        try Data("notes".utf8).write(to: book.appendingPathComponent(".agents/changelog.md"), options: .atomic)
        try Data([0x89, 0x50]).write(to: book.appendingPathComponent("_images/cover.png"), options: .atomic)
        try await Task.sleep(for: .milliseconds(700))
        precondition(changes.isEmpty, "Unrelated files were reported: \(changes)")

        // Another editor rewrites SUMMARY.md: the book changes, its files do not.
        try Data("# Contents\n\n- [Post, renamed](2026/01_Post/)\n".utf8).write(to: summary, options: .atomic)
        await expect { !changes.isEmpty }
        precondition(changes.last?.paths.contains("SUMMARY.md") == true, "SUMMARY.md edit missing: \(changes)")
        precondition(changes.last?.structural == false, "An edit was reported as a new file: \(changes)")

        // mdPress's own save is acknowledged and not reported.
        changes.removeAll()
        var draft = try MarkdownDraft(contentsOf: chapter)
        draft.text = "# Post\n\nSaved in mdPress.\n"
        let saved = try draft.save(to: chapter)
        monitor.acknowledge(chapter, revision: saved)
        try await Task.sleep(for: .milliseconds(700))
        precondition(changes.isEmpty, "The app's own save was reported: \(changes)")

        // A save from outside after the app's save is reported.
        try Data("# Post\n\nEdited elsewhere.\n".utf8).write(to: chapter, options: .atomic)
        await expect { !changes.isEmpty }
        precondition(changes.last?.paths.contains("2026/01_Post/Post.md") == true, "External save missing: \(changes)")

        // Renaming a chapter's folder in Finder changes the listing.
        changes.removeAll()
        let renamed = book.appendingPathComponent("2026/01_Renamed")
        let before = ReaderSourceMonitor.Revision.read(at: chapter)
        try fm.moveItem(at: chapterFolder, to: renamed)
        await expect { changes.contains(where: \.structural) }
        let paths = changes.reduce(into: Set<String>()) { $0.formUnion($1.paths) }
        precondition(paths.contains("2026/01_Post") && paths.contains("2026/01_Renamed"), "Folder rename missing: \(paths)")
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
        print("Project tree monitor reported outside edits and renames, and skipped hidden files and the app's own saves")
    }

    @MainActor
    private static func expect(_ condition: () -> Bool) async {
        for _ in 0..<60 where !condition() {
            try? await Task.sleep(for: .milliseconds(50))
        }
        precondition(condition(), "Timed out waiting for a change")
    }
}
