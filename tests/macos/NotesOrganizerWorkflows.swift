import Foundation

@main
struct NotesOrganizerWorkflows {
    static func main() async throws {
        let files = FileManager.default
        let root = files.temporaryDirectory.appendingPathComponent("mdpress-note-organizer-set-\(UUID())", isDirectory: true)
        try files.createDirectory(at: root, withIntermediateDirectories: false)
        defer { try? files.removeItem(at: root) }

        let notes = root.appendingPathComponent("项目 资料", isDirectory: true)
        try files.createDirectory(at: notes, withIntermediateDirectories: false)
        let duplicate = "# Checklist\n\n![Diagram](figure.png)\n\n```sh\necho check\n```\n"
        let alpha = "# Cache behavior\n\nCache entries expire after fifteen minutes."
        let beta = "# Eviction policy\n\nEviction removes the least recently used entry."
        let originals = ["Copy.md": duplicate, "Original.md": duplicate,
                         "项目 资料/Cache [draft].md": alpha, "Policy.md": beta]
        for (file, markdown) in originals {
            try markdown.write(to: root.appendingPathComponent(file), atomically: true, encoding: .utf8)
        }
        try Data(count: NotesOrganizer.maximumSourceBytes + 1).write(to: root.appendingPathComponent("Big.md"))
        try files.createSymbolicLink(at: root.appendingPathComponent("Alias.md"),
                                     withDestinationURL: root.appendingPathComponent("Copy.md"))

        let snapshot = try FolderProjectSnapshot.scan(in: root)
        precondition(!NotesOrganizer.candidates(in: snapshot).contains { $0.id == "Alias.md" })
        let request = try NotesOrganizer.prepare(in: snapshot, selected: Set(originals.keys).union(["Big.md", "../Unselected.md"]))
        precondition(Set(request.sources.map(\.path)) == Set(originals.keys))
        precondition(request.skippedPaths == ["../Unselected.md", "Big.md"])
        precondition(request.aiSources.count == 2)
        let local = NotesOrganizer.localPlan(request)
        precondition(local.groups.count == 1)
        let duplicateGroup = local.groups[0]
        precondition(duplicateGroup.kind == .duplicate && duplicateGroup.sources.count == 2)
        precondition(duplicateGroup.markdown.contains("````markdown\n" + duplicate))
        precondition(duplicateGroup.markdown.contains("<../Original.md>"))

        let IDs = Dictionary(uniqueKeysWithValues: request.aiSources.map { ($0.path, $0.id) })
        let alphaID = IDs["项目 资料/Cache [draft].md"]!
        let betaID = IDs["Policy.md"]!
        let plan = try await NotesOrganizer.analyze(request) { instructions, input, _ in
            let payload = try JSONDecoder().decode(Payload.self, from: Data(input.utf8))
            let sent = Dictionary(uniqueKeysWithValues: payload.notes.map { ($0.id, $0.text) })
            precondition(sent == [alphaID: alpha, betaID: beta] && !input.contains("项目 资料"))
            if instructions.contains("Organize the note excerpts") {
                return """
                {"groups":[{"title":"Cache / policies","kind":"topic","sourceIDs":["\(alphaID)","\(betaID)"]}]}
                """
            }
            return """
            {"sections":[{"heading":"Expiry","text":"Entries expire after fifteen minutes. [Unsafe](https://example.com/)","evidence":[{"id":"\(alphaID)","quote":"Cache entries expire after fifteen minutes."}]},
            {"heading":"Eviction","text":"Evict the least recently used entry.","evidence":[{"id":"\(betaID)","quote":"Eviction removes the least recently used entry."}]}]}
            """
        }
        precondition(plan.groups.count == 2)
        let topic = plan.groups[1]
        precondition(topic.kind == .topic && topic.destination == "Organized Notes/cache-policies.md")
        precondition(topic.markdown.contains("[1][source-1]") && topic.markdown.contains("[2][source-2]"))
        precondition(topic.markdown.contains("../%E9%A1%B9%E7%9B%AE%20%E8%B5%84%E6%96%99/Cache%20%5Bdraft%5D.md"))
        precondition(!topic.markdown.contains("](https://"))
        do {
            _ = try await NotesOrganizer.analyze(request) { _, _, _ in
                """
                {"groups":[{"title":"Outside","kind":"topic","sourceIDs":["\(alphaID)","../Unselected.md"]}]}
                """
            }
            preconditionFailure("Accepted a path instead of a requested source ID")
        } catch NotesOrganizer.Issue.invalidResponse {}
        do {
            _ = try await NotesOrganizer.analyze(request) { instructions, _, _ in
                if instructions.contains("Organize the note excerpts") {
                    return """
                    {"groups":[{"title":"Wrong","kind":"topic","sourceIDs":["\(alphaID)","\(betaID)"]}]}
                    """
                }
                return """
                {"sections":[{"heading":"Wrong","text":"Wrong","evidence":[{"id":"\(alphaID)","quote":"fabricated text"}]}]}
                """
            }
            preconditionFailure("Accepted evidence absent from source text")
        } catch NotesOrganizer.Issue.invalidResponse {}

        let source = root.appendingPathComponent("Policy.md")
        try "changed".write(to: source, atomically: true, encoding: .utf8)
        do {
            _ = try NotesOrganizer.apply(plan, selected: [topic.id])
            preconditionFailure("Accepted a stale source")
        } catch NotesOrganizer.Issue.sourceChanged("Policy.md") {}
        try beta.write(to: source, atomically: true, encoding: .utf8)
        let outputFolder = root.appendingPathComponent("Organized Notes")
        precondition(!files.fileExists(atPath: outputFolder.path))
        try files.createDirectory(at: outputFolder, withIntermediateDirectories: false)
        do {
            _ = try NotesOrganizer.apply(plan, selected: [topic.id])
            preconditionFailure("Replaced an output folder after preview")
        } catch NotesOrganizer.Issue.outputExists("Organized Notes") {}
        try files.removeItem(at: outputFolder)

        let receipt = try NotesOrganizer.apply(plan, selected: [topic.id])
        precondition(receipt.files == [topic.destination])
        precondition(!files.fileExists(atPath: root.appendingPathComponent(duplicateGroup.destination).path))
        let output = root.appendingPathComponent(topic.destination)
        let installed = try String(contentsOf: output, encoding: .utf8)
        precondition(installed == topic.markdown)
        let refreshed = try FolderProjectSnapshot.scan(in: root)
        let encodedLink = "../%E9%A1%B9%E7%9B%AE%20%E8%B5%84%E6%96%99/Cache%20%5Bdraft%5D.md"
        let link = URLComponents(string: encodedLink)!
        precondition(refreshed.resolveLink(link.path, from: topic.destination)?.id == "项目 资料/Cache [draft].md")
        precondition(!NotesOrganizer.candidates(in: refreshed).contains { $0.id == topic.destination })
        let next = try NotesOrganizer.prepare(in: refreshed, selected: ["Original.md", "Copy.md"])
        precondition(NotesOrganizer.localPlan(next).groups.first?.destination.hasPrefix("Organized Notes 2/") == true)

        try "edits".write(to: output, atomically: true, encoding: .utf8)
        do {
            try NotesOrganizer.undo(receipt)
            preconditionFailure("Removed user changes on undo")
        } catch NotesOrganizer.Issue.outputChanged {}
        try installed.write(to: output, atomically: true, encoding: .utf8)
        let extra = outputFolder.appendingPathComponent("Added.md")
        try "new".write(to: extra, atomically: true, encoding: .utf8)
        do {
            try NotesOrganizer.undo(receipt)
            preconditionFailure("Removed a user-added file on undo")
        } catch NotesOrganizer.Issue.outputChanged {}
        try files.removeItem(at: extra)
        try NotesOrganizer.undo(receipt)
        precondition(!files.fileExists(atPath: outputFolder.path))
        let remaining = try files.contentsOfDirectory(atPath: root.path)
        precondition(!remaining.contains { $0.hasPrefix(".mdpress-") })
        for (path, original) in originals {
            let contents = try String(contentsOf: root.appendingPathComponent(path), encoding: .utf8)
            precondition(contents == original)
        }
    }

    private struct Payload: Decodable {
        struct Note: Decodable {
            let id: String
            let text: String
        }
        let notes: [Note]
    }
}
