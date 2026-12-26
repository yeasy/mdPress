import Foundation

@main
struct LocalHistoryTests {
    final class Clock: @unchecked Sendable { var date = Date(timeIntervalSince1970: 1_800_000_000) }

    static func main() throws {
        let scratch = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { LocalHistory.shared = nil; try? FileManager.default.removeItem(at: scratch) }
        let project = scratch.appendingPathComponent("Project")
        try FileManager.default.createDirectory(at: project, withIntermediateDirectories: true)
        try savesAndCoalesces(scratch, project)
        try outsideChanges(scratch, project)
        try limits(scratch, project)
        try failures(scratch, project)
        let left = try FileManager.default.subpathsOfDirectory(atPath: project.path)
        precondition(left.allSatisfy { !($0 as NSString).lastPathComponent.hasPrefix(".") }, "History must stay out of the project")
        print("Local history kept outside changes, thinned out saves, followed moves and respected its limits")
    }

    private static func texts(_ history: LocalHistory, _ file: URL) -> [String] {
        history.waitUntilIdle()
        return history.versions(of: file).map { history.text(of: $0)! }
    }

    private static func save(_ text: String, to file: URL) throws {
        var draft = try MarkdownDraft(contentsOf: file)
        draft.text = text
        try draft.save(to: file)
    }

    private static func write(_ text: String, to file: URL) throws {
        try text.write(to: file, atomically: true, encoding: .utf8)
    }

    private static func index(_ project: URL) throws -> FolderProjectIndex {
        try .build(for: .scan(in: project))
    }

    private static func savesAndCoalesces(_ scratch: URL, _ project: URL) throws {
        let clock = Clock()
        let history = LocalHistory(directory: scratch.appendingPathComponent("A"), isEnabled: { true }, now: { clock.date })
        LocalHistory.shared = history
        let file = project.appendingPathComponent("saves.md")
        try Data([0xEF, 0xBB, 0xBF] + "Original\r\n".utf8).write(to: file)
        try save("One\r\n", to: file)
        clock.date += 60
        try save("Two\r\n", to: file)
        precondition(texts(history, file) == ["Original\r\n"], "Typing on keeps one version, without the byte order mark")
        clock.date += LocalHistory.savingInterval
        try save("Three\r\n", to: file)
        precondition(texts(history, file) == ["Two\r\n", "Original\r\n"])

        // Another app's text is kept however recently mdPress saved.
        clock.date += 1
        try write("Theirs\n", to: file)
        try save("Four\n", to: file)
        precondition(texts(history, file).first == "Theirs\n")
        try history.keep(Data("Theirs\n".utf8), of: file, origin: .discarded)
        precondition(texts(history, file).count == 3, "The same text is not kept twice in a row")

        let folders = try FileManager.default.contentsOfDirectory(at: scratch.appendingPathComponent("A"), includingPropertiesForKeys: nil)
        let mode = try FileManager.default.attributesOfItem(atPath: folders[0].path)[.posixPermissions] as? Int
        precondition(mode == 0o700)
    }

    private static func outsideChanges(_ scratch: URL, _ project: URL) throws {
        let history = LocalHistory(directory: scratch.appendingPathComponent("B"), isEnabled: { true })
        LocalHistory.shared = history
        let open = project.appendingPathComponent("open.md"), closed = project.appendingPathComponent("closed.md")
        let same = project.appendingPathComponent("same.md"), gone = project.appendingPathComponent("gone.md")
        try write("Open", to: open); try write("Closed", to: closed); try write("Same", to: same); try write("Gone", to: gone)
        var last = try index(project)
        func report() throws {
            let next = try index(project)
            let (changed, created) = last.markdownChanges(to: next)
            history.projectChanged(changed, created: created, in: project)
            last = next
        }

        // Our own save is not a change from outside, and what it wrote is
        // kept even when another app replaces it before the folder is read.
        try save("Mine", to: open)
        try write("Theirs", to: open)
        try write("Closed, rewritten", to: closed)
        try FileManager.default.removeItem(at: gone)
        try report()
        precondition(texts(history, open) == ["Mine", "Open"])
        precondition(texts(history, closed) == ["Closed"] && history.versions(of: closed)[0].origin == .external)
        precondition(texts(history, gone) == ["Gone"], "A deleted file leaves its text")
        precondition(texts(history, same).isEmpty)
        try save("Mine again", to: open)
        try report()
        precondition(texts(history, open) == ["Theirs", "Mine", "Open"])

        // Two windows on one folder report the same change.
        let older = last
        try write("Next", to: closed)
        try report()
        let (changed, created) = older.markdownChanges(to: last)
        history.projectChanged(changed, created: created, in: project)
        precondition(texts(history, closed) == ["Closed, rewritten", "Closed"])

        let moved = project.appendingPathComponent("moved.md")
        try FileManager.default.moveItem(at: closed, to: moved)
        try report()
        precondition(texts(history, moved) == ["Closed, rewritten", "Closed"] && texts(history, closed).isEmpty)

        // A file read while it was being replaced looks gone, but is not.
        history.projectChanged([.init(path: "moved.md", before: "Next", after: nil)], created: [:], in: project)
        precondition(texts(history, moved).count == 2)

        // Only the beginning of a long file is indexed, and that is never a version.
        let long = project.appendingPathComponent("long.md")
        try write(String(repeating: "x", count: 1024 * 1024 + 10), to: long)
        try report()
        try write("Short now", to: long)
        try report()
        precondition(texts(history, long).isEmpty)
    }

    private static func limits(_ scratch: URL, _ project: URL) throws {
        let clock = Clock()
        let history = LocalHistory(directory: scratch.appendingPathComponent("C"), sizeLimit: 1000,
                                   isEnabled: { true }, now: { clock.date })
        let file = project.appendingPathComponent("limits.md")
        for number in 0..<5 {
            clock.date += 60
            try history.keep(Data(String(repeating: "\(number)", count: 300).utf8), of: file, origin: .external)
        }
        precondition(texts(history, file).map { $0.first! } == ["4", "3", "2"], "The oldest versions go first")
        // One damaged version costs only itself.
        let folder = try FileManager.default.contentsOfDirectory(at: scratch.appendingPathComponent("C"), includingPropertiesForKeys: nil)[0]
        let newest = try FileManager.default.contentsOfDirectory(at: folder, includingPropertiesForKeys: nil)
            .max { $0.lastPathComponent < $1.lastPathComponent }!
        try Data("damaged".utf8).write(to: newest)
        precondition(history.versions(of: file).map { history.text(of: $0) != nil } == [false, true, true])
        let verified = try history.keepDraftForRestore(String(repeating: "4", count: 300), of: file)
        precondition(!verified, "The right filename is not proof that a draft can be recovered")
        clock.date += LocalHistory.lifetime + 200
        history.prune()
        precondition(texts(history, file).isEmpty)
        let keptEmpty = try history.keepDraftForRestore("", of: file)
        precondition(keptEmpty && texts(history, file) == [""], "An intentionally blank draft must also survive restore")
        try history.keep(Data("kept".utf8), of: file, origin: .external)
        try history.removeAll()
        precondition(history.versions(of: file).isEmpty)
    }

    private static func failures(_ scratch: URL, _ project: URL) throws {
        // A file where the folder should be: nothing can be stored.
        let blocked = scratch.appendingPathComponent("D")
        try Data().write(to: blocked)
        let history = LocalHistory(directory: blocked, isEnabled: { true })
        var reported = 0
        history.onFailure = { _ in reported += 1 }
        LocalHistory.shared = history
        let file = project.appendingPathComponent("failures.md")
        try write("Before", to: file)
        try save("After", to: file)
        let saved = try String(contentsOf: file, encoding: .utf8)
        precondition(saved == "After" && reported == 1, "A save goes on when its version can't be kept")
        do {
            try history.keep(Data("Draft".utf8), of: file, origin: .discarded)
            preconditionFailure("A version that was not kept must say so")
        } catch {}

        let off = LocalHistory(directory: scratch.appendingPathComponent("E"), isEnabled: { false })
        LocalHistory.shared = off
        try save("Off", to: file)
        try off.keep(Data("Draft".utf8), of: file, origin: .discarded)
        precondition(off.versions(of: file).isEmpty)
    }
}
