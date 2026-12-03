import Foundation

@main
struct ReaderSourceMonitorTests {
    @MainActor
    static func main() async throws {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: directory) }
        let parent = directory.appendingPathComponent("Pages")
        try FileManager.default.createDirectory(at: parent, withIntermediateDirectories: true)
        let source = parent.appendingPathComponent("chapter.md")
        try Data("initial".utf8).write(to: source)
        let monitor = ReaderSourceMonitor()
        var changes: [ReaderSourceMonitor.Revision?] = []
        monitor.setSource(source) { url, revision in
            precondition(url == source.standardizedFileURL)
            changes.append(revision)
        }
        precondition(changes.isEmpty)

        try Data("unrelated".utf8).write(to: parent.appendingPathComponent("other.md"), options: .atomic)
        try await Task.sleep(for: .milliseconds(280))
        precondition(changes.isEmpty)

        try Data("external replacement".utf8).write(to: source, options: .atomic)
        await expect { changes.count == 1 }
        precondition(changes[0] == ReaderSourceMonitor.Revision.read(at: source))

        let file = try FileHandle(forWritingTo: source)
        try file.seekToEnd()
        try file.write(contentsOf: Data(" + in-place".utf8))
        try file.close()
        await expect { changes.count == 2 }
        precondition(changes[0] != changes[1])

        var draft = try MarkdownDraft(contentsOf: source)
        draft.text = "written by the app"
        let saved = try draft.save(to: source)
        precondition(saved != nil && saved == ReaderSourceMonitor.Revision.read(at: source))
        monitor.acknowledge(saved, for: source)
        try await Task.sleep(for: .milliseconds(300))
        precondition(changes.count == 2)

        draft.text = "written by the app before external save"
        let writtenBytes = Data(draft.text.utf8)
        let acknowledged = try draft.save(to: source)
        let verified = try MarkdownDraft.verifiedSavedRevision(at: source, matching: writtenBytes)
        precondition(verified == acknowledged)
        try Data("external save after app save".utf8).write(to: source, options: .atomic)
        try expectSupersededWrite(at: source, matching: writtenBytes)
        precondition(acknowledged != ReaderSourceMonitor.Revision.read(at: source))
        monitor.acknowledge(acknowledged, for: source)
        await expect { changes.count == 3 }
        precondition(changes[2] == ReaderSourceMonitor.Revision.read(at: source))

        try FileManager.default.moveItem(at: parent, to: directory.appendingPathComponent("Moved"))
        try expectSupersededWrite(at: source, matching: writtenBytes)
        await expect { changes.count == 4 }
        precondition(changes[3] == nil)
        try FileManager.default.createDirectory(at: parent, withIntermediateDirectories: false)
        try Data("restored source".utf8).write(to: source, options: .atomic)
        await expect { changes.count == 5 }
        precondition(changes[4] == ReaderSourceMonitor.Revision.read(at: source))

        monitor.setSource(nil) { _, _ in preconditionFailure("A stopped monitor delivered an event") }
        try Data("after closing".utf8).write(to: source, options: .atomic)
        try await Task.sleep(for: .milliseconds(300))
        precondition(changes.count == 5)
        print("Source monitor detected replacements, in-place saves, and directory moves, and separated app writes")
    }

    private static func expectSupersededWrite(at source: URL, matching writtenBytes: Data) throws {
        do {
            _ = try MarkdownDraft.verifiedSavedRevision(at: source, matching: writtenBytes)
            preconditionFailure("A replaced or missing write passed verification")
        } catch MarkdownDraft.Issue.changedOnDisk { }
    }

    @MainActor
    private static func expect(_ condition: () -> Bool) async {
        let deadline = ContinuousClock.now + .seconds(3)
        while !condition(), ContinuousClock.now < deadline {
            try? await Task.sleep(for: .milliseconds(15))
        }
        precondition(condition(), "Timed out waiting for a file path change")
    }
}
