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

        try await verifyStagedBatches(in: root)
    }

    private static func verifyStagedBatches(in root: URL) async throws {
        let files = FileManager.default
        let project = root.appendingPathComponent("Staged batches", isDirectory: true)
        let storage = root.appendingPathComponent("Recovery", isDirectory: true)
        try files.createDirectory(at: project, withIntermediateDirectories: false)
        let names = (0..<61).map { "note-\($0.formatted(.number.precision(.integerLength(2)))).md" }
        for (index, name) in names.enumerated() {
            if index == 0 {
                try Data(count: NotesOrganizer.maximumSourceBytes + 1).write(to: project.appendingPathComponent(name))
            } else {
                try "# Note \(index)\n\nDetails for topic \(index).".write(to: project.appendingPathComponent(name),
                                                                         atomically: true, encoding: .utf8)
            }
        }
        let snapshot = try FolderProjectSnapshot.scan(in: project)
        let journal = try NotesOrganizerJournal(root: snapshot.root, storage: storage)
        var workflow = NotesOrganizerWorkflow(files: Set(names), method: .topics)
        precondition(workflow.batches.map(\.count) == [59, 2])
        workflow = try journal.save(workflow)
        let request = try workflow.prepare(in: snapshot)
        precondition(request.skippedPaths == [names[0]])
        let ids = Array(request.aiSources.prefix(4).map(\.id))
        let proposals = try await NotesOrganizer.group(request) { instructions, input, _ in
            precondition(instructions.contains("Organize the note excerpts"))
            let payload = try JSONDecoder().decode(Payload.self, from: Data(input.utf8))
            precondition(payload.notes.count == request.aiSources.count)
            return """
            {"groups":[{"title":"First group","kind":"topic","sourceIDs":["\(ids[0])","\(ids[1])"]},
                       {"title":"Second group","kind":"topic","sourceIDs":["\(ids[2])","\(ids[3])"]}]}
            """
        }
        precondition(proposals.count == 2)
        let first = try await NotesOrganizer.generateDraft(for: proposals[0], in: request, generate: draftResponse)
        do {
            _ = try await NotesOrganizer.generateDraft(for: proposals[1], in: request) { _, _, _ in "{}" }
            preconditionFailure("Accepted a draft without evidence")
        } catch NotesOrganizer.Issue.invalidResponse {}

        let staleWorkflow = workflow
        workflow.checkpoint = NotesOrganizerWorkflow.Batch(revisions: request.revisions, proposals: proposals,
                                                           drafts: [proposals[0].id: first],
                                                           failures: [proposals[1].id: "Fixture failure"])
        workflow = try journal.save(workflow)
        do {
            _ = try journal.save(staleWorkflow)
            preconditionFailure("A stale window overwrote current drafts")
        } catch NotesOrganizer.Issue.workflowChanged {}

        // The rejected file drops out of the scan while successful source IDs stay stable.
        try files.removeItem(at: snapshot.root.appendingPathComponent(names[0]))
        let rescanned = try FolderProjectSnapshot.scan(in: project)
        let restarted = try NotesOrganizerJournal(root: rescanned.root, storage: storage)
        let loaded = try restarted.load()
        guard var resumed = loaded.workflow, let batch = resumed.checkpoint else {
            preconditionFailure("The staged batch was not persisted")
        }
        let restored = try resumed.prepare(in: rescanned)
        precondition(restored.aiSources.map(\.id) == request.aiSources.map(\.id))
        precondition(restored.revisions == request.revisions && batch.drafts[proposals[0].id] == first)
        precondition(batch.failures[proposals[1].id] != nil)
        let source = rescanned.root.appendingPathComponent(names[1])
        let original = try Data(contentsOf: source)
        try Data("# Changed".utf8).write(to: source, options: .atomic)
        do {
            _ = try resumed.prepare(in: rescanned)
            preconditionFailure("Resumed a proposal against edited source text")
        } catch NotesOrganizer.Issue.sourceChanged(names[1]) {}
        do {
            _ = try await NotesOrganizer.generateDraft(for: proposals[0], in: restored) { _, _, _ in
                preconditionFailure("Sent excerpts after the source changed")
            }
            preconditionFailure("Accepted stale source for generation")
        } catch NotesOrganizer.Issue.sourceChanged(names[1]) {}
        try original.write(to: source, options: .atomic)

        let retried = try await NotesOrganizer.generateDraft(for: proposals[1], in: restored, generate: draftResponse)
        resumed.checkpoint?.drafts[proposals[1].id] = retried
        resumed.checkpoint?.failures.removeValue(forKey: proposals[1].id)
        resumed = try restarted.save(resumed)
        let plan = NotesOrganizer.makePlan(restored, proposals: proposals, drafts: resumed.checkpoint?.drafts ?? [:])
        precondition(plan.groups.count == 2 && plan.groups[0].markdown.contains(first))
        let entry = try restarted.apply(plan, selected: [proposals[0].id], workflow: resumed, ungroupedFiles: [names[5]])
        precondition(entry.committed && entry.skippedGroups == ["Second group"] && entry.ungroupedFiles == [names[5]])

        // Recover an installation that published its marker before the journal finalized.
        let records = files.enumerator(at: storage, includingPropertiesForKeys: nil)?.allObjects as? [URL] ?? []
        let receiptPath = records.first { $0.lastPathComponent.hasPrefix("batch-") }!
        var pending = entry
        pending.committed = false
        try PropertyListEncoder().encode(pending).write(to: receiptPath, options: .atomic)
        let afterCrash = try restarted.load()
        precondition(afterCrash.workflow?.index == 1 && afterCrash.history.first?.id == entry.id)
        do {
            _ = try restarted.apply(plan, selected: [proposals[0].id], workflow: resumed, ungroupedFiles: [])
            preconditionFailure("Published the same batch a second time")
        } catch NotesOrganizer.Issue.outputExists {}
        let undone = try restarted.undo(entry)
        precondition(undone.undone)
        let final = try restarted.load()
        precondition(final.history.first?.undone == true && final.workflow?.index == 1)
        precondition(!files.fileExists(atPath: project.appendingPathComponent(entry.receipt.files[0]).path))
        precondition(files.fileExists(atPath: source.path))
    }

    private static let draftResponse: NotesOrganizer.Generate = { instructions, input, _ in
        precondition(instructions.contains("Merge the notes"))
        let payload = try JSONDecoder().decode(Payload.self, from: Data(input.utf8))
        precondition(payload.notes.count == 2)
        let quotes = payload.notes.map { ["id": $0.id, "quote": $0.text.components(separatedBy: "\n\n").last!] }
        let section: [String: Any] = ["heading": "Summary", "text": "Two source notes.", "evidence": quotes]
        let encoded = try JSONSerialization.data(withJSONObject: ["sections": [section]])
        return String(decoding: encoded, as: UTF8.self)
    }

    private struct Payload: Decodable {
        struct Note: Decodable {
            let id: String
            let text: String
        }
        let notes: [Note]
    }
}
