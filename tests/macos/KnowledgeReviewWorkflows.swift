import Foundation

@main
struct KnowledgeReviewWorkflows {
    @MainActor
    static func main() async throws {
        let files = FileManager.default
        let workspace = try DesktopExport.scratchFolder()
        defer { try? files.removeItem(at: workspace) }
        let root = workspace.appendingPathComponent("Knowledge Project", isDirectory: true)
        let other = workspace.appendingPathComponent("Other Project", isDirectory: true)
        try files.createDirectory(at: root, withIntermediateDirectories: false)
        try files.createDirectory(at: other, withIntermediateDirectories: false)
        let note = root.appendingPathComponent("Terms.md")
        let firstQuote = "A vector index requires a codebook."
        let secondQuote = "A vector index enables approximate search."
        let original = """
        # Terms

        ## Indexes {#indexes}

        A vector index is a data structure. A similarity index is a data structure.
        \(firstQuote) \(secondQuote)
        """
        try original.write(to: note, atomically: true, encoding: .utf8)

        try await verifyCitationNavigation(root: root, recovery: workspace.appendingPathComponent("Recovery"),
                                           executable: URL(fileURLWithPath: CommandLine.arguments[1]))

        let engine = DesktopExport(executable: URL(fileURLWithPath: CommandLine.arguments[1]))
        let storeURL = workspace.appendingPathComponent("KnowledgeReviews.json")
        let store = KnowledgeReviewStore(file: storeURL)
        let before = try await engine.makeProjectKnowledgeMap(project: root)
        precondition(before.initialDocumentFocus(for: "Terms.md") == "document:Terms.md")
        precondition(before.initialDocumentFocus(for: "unrelated/Terms.md") == nil)
        precondition(before.initialDocumentFocus(for: nil) == nil)
        // A matching file without connections would be an empty local view.
        let onlyDocuments = BookKnowledgeMap.projected(concepts: before.concepts.filter { $0.kind == .document }, edges: [])
        precondition(onlyDocuments.initialDocumentFocus(for: "Terms.md") == nil)
        let required = relationship(in: before, predicate: .requires, object: "codebook", quote: firstQuote)
        let suggested = relationship(in: before, predicate: .enables, object: "approximate search", quote: secondQuote)
        let initial = KnowledgeReviewSnapshot(map: before, review: KnowledgeReview(), suggestions: [required, suggested])
        precondition(initial.entries.count == 2 && initial.entries.allSatisfy { $0.status == .suggested })
        precondition(!initial.map.edges.contains { $0.kind.semanticPredicate != nil })

        let decisions = try store.update(project: root) {
            $0.decide(required, as: .accepted)
            $0.decide(suggested, as: .rejected)
            $0.merge("similarity index", into: "vector index")
        }
        let independent = try store.load(project: other)
        precondition(independent.records.isEmpty && independent.aliases.isEmpty)
        let attached = try KnowledgeReviewStore(file: storeURL).load(project: root)
        precondition(attached == decisions)
        let reopened = KnowledgeReviewSnapshot(map: before, review: attached, suggestions: [required, suggested])
        precondition(entry(required, in: reopened).status == .accepted)
        precondition(entry(suggested, in: reopened).status == .rejected)
        let visible = reopened.map.edges.filter { $0.kind.semanticPredicate != nil }
        precondition(visible.count == 1 && visible.first?.kind == .semantic(.requires))
        precondition(visible.first?.sources.first?.excerpt == firstQuote)
        let concept = reopened.map.concepts.first { $0.id == "concept:vector index" }
        precondition(concept?.aliases == ["similarity index"])
        precondition(!reopened.map.concepts.contains { $0.id == "concept:similarity index" })
        let mergedOntology = reopened.map.edges.filter {
            $0.kind == .ontology(.isA) && $0.source == "concept:vector index" && $0.target == "concept:data structure"
        }
        precondition(mergedOntology.count == 1 && mergedOntology[0].sources.count == 2,
                     "Expected both local type proofs after alias merging. Passages: \(before.analysisPassages.map(\.excerpt))")

        // The inspector must not turn a reversed edge into a different claim,
        // present glossary membership as an AI result, or manufacture excerpts.
        let semanticDetails = KnowledgeGraphConnection(edge: visible[0], subject: required.subject,
            object: required.object, reviewStatus: entry(required, in: reopened).status)
        precondition(semanticDetails.relationship?.origin == .ai)
        precondition(semanticDetails.relationship?.key == required.key)
        precondition(semanticDetails.reviewLabel != nil && semanticDetails.evidence.count == 1)
        precondition(semanticDetails.evidence.first?.anchor == "indexes")
        precondition(semanticDetails.evidence.first?.excerpt == firstQuote)
        precondition(semanticDetails.relationLabel(from: visible[0].source) != semanticDetails.relationLabel(from: visible[0].target))
        let localDetails = KnowledgeGraphConnection(edge: mergedOntology[0], subject: "vector index",
            object: "data structure", reviewStatus: nil)
        precondition(localDetails.relationship?.origin == .local)
        precondition(localDetails.provenance != semanticDetails.provenance)
        let unsupported = BookKnowledgeMap.Edge(source: "concept:member", target: "concept:topic", kind: .ontology(.partOf),
                                                strength: 1, sources: [])
        let glossary = KnowledgeGraphConnection(edge: unsupported, subject: "member", object: "topic", reviewStatus: .needsReview)
        precondition(glossary.evidence.isEmpty && glossary.reviewLabel != semanticDetails.reviewLabel)
        precondition(glossary.provenance != localDetails.provenance)
        precondition(glossary.evidenceLabel != semanticDetails.evidenceLabel)

        let analysis = GraphSemanticAnalysis(store: store)
        analysis.attach(before, project: root)
        let local = KnowledgeRelationship(subject: "vector index", predicate: .isA, object: "data structure",
                                          sources: mergedOntology[0].sources, origin: .local)
        let localKey = analysis.inspect(local)
        analysis.decide(localKey, as: .rejected)
        precondition(analysis.snapshot?.entries.first { $0.id == localKey }?.status == .rejected)
        precondition(analysis.snapshot?.map.edges.contains { $0.kind == .ontology(.isA) } == false)
        analysis.forget(localKey)
        analysis.separate("similarity index")
        precondition(analysis.snapshot?.map.concepts.contains { $0.id == "concept:similarity index" } == true)

        let updatedQuote = "A vector index requires a shared codebook."
        try original.replacingOccurrences(of: firstQuote, with: updatedQuote).write(to: note, atomically: true, encoding: .utf8)
        let changed = try await engine.makeProjectKnowledgeMap(project: root)
        let current = try store.load(project: root)
        let stale = KnowledgeReviewSnapshot(map: changed, review: current, suggestions: [])
        let needsReview = entry(required, in: stale)
        precondition(needsReview.status == .needsReview && needsReview.current == nil)
        precondition(needsReview.changed.map(\.excerpt) == [firstQuote])
        precondition(!stale.map.edges.contains { $0.kind == .semantic(.requires) })

        let replacement = relationship(in: changed, predicate: .requires, object: "codebook", quote: updatedQuote)
        let reevaluated = KnowledgeReviewSnapshot(map: changed, review: current, suggestions: [replacement])
        let newEvidence = entry(required, in: reevaluated)
        precondition(newEvidence.status == .needsReview && newEvidence.current?.sources.first?.excerpt == updatedQuote)
        let revised = try store.update(project: root) { $0.decide(newEvidence.current!, as: .accepted) }

        let moved = workspace.appendingPathComponent("Renamed Project", isDirectory: true)
        try files.moveItem(at: root, to: moved)
        let afterRename = try store.load(project: moved)
        precondition(afterRename == revised)
        let renamedMap = try await engine.makeProjectKnowledgeMap(project: moved)
        let restored = KnowledgeReviewSnapshot(map: renamedMap, review: afterRename, suggestions: [])
        precondition(entry(required, in: restored).status == .accepted)
        precondition(entry(required, in: restored).current?.sources.first?.anchor == "indexes")

        try files.moveItem(at: moved.appendingPathComponent("Terms.md"), to: moved.appendingPathComponent("Renamed Terms.md"))
        let relocated = try await engine.makeProjectKnowledgeMap(project: moved)
        let missing = KnowledgeReviewSnapshot(map: relocated, review: afterRename, suggestions: [])
        precondition(entry(required, in: missing).status == .needsReview)
        precondition(!missing.map.edges.contains { $0.kind == .semantic(.requires) })
    }

    private static func relationship(in map: BookKnowledgeMap, predicate: KnowledgePredicate,
                                     object: String, quote: String) -> KnowledgeRelationship {
        let source = map.analysisPassages.first {
            $0.anchor == "indexes" && $0.excerpt == quote
        }!
        return KnowledgeRelationship(subject: "vector index", predicate: predicate, object: object, sources: [source])
    }

    private static func entry(_ relationship: KnowledgeRelationship, in snapshot: KnowledgeReviewSnapshot)
        -> KnowledgeReviewSnapshot.Entry {
        snapshot.entries.first { $0.id == relationship.key }!
    }
    @MainActor
    private static func verifyCitationNavigation(root: URL, recovery: URL, executable: URL) async throws {
        let current = root.appendingPathComponent("Current.md")
        let cited = root.appendingPathComponent("Cited.txt")
        try "# Current\n\nSaved text.".write(to: current, atomically: true, encoding: .utf8)
        try "Cited text.".write(to: cited, atomically: true, encoding: .utf8)
        defer { try? FileManager.default.removeItem(at: current); try? FileManager.default.removeItem(at: cited) }

        let owner = await Workspace.knowledgeCitationFixture(root: root, executable: executable, recovery: recovery)
        guard let folder = owner.folder, let item = folder.snapshot?.item(at: "Current.md") else {
            preconditionFailure("Expected the synthetic project to be scanned")
        }
        precondition(folder.openFile(item, editing: true, sourceMode: true))
        let deadline = ContinuousClock.now + .seconds(5)
        while folder.markdownDraft == nil, ContinuousClock.now < deadline {
            try await Task.sleep(for: .milliseconds(15))
        }
        guard let original = folder.markdownDraft?.text else { preconditionFailure("Expected current document editor") }
        let unsavedDraft = original + "\n\nDraft still in progress."
        folder.updateMarkdown(unsavedDraft)
        folder.rememberCaret(5, for: "Current.md")
        if let page = owner.currentPage { owner.pageHistory.record(page, in: root) }

        let knowledge = Workspace()
        var focuses = 0
        knowledge.showKnowledge(of: owner) { focuses += 1 }
        func citation(_ path: String) -> KnowledgeCitation {
            .init(sourceID: path, path: path, anchor: nil, page: nil, opening: "Cited text.")
        }

        await knowledge.openCitationFromKnowledgeTab(citation("Removed.md"))
        precondition(focuses == 0, "A stale citation must not switch away from Project Knowledge")
        precondition(folder.selected?.id == "Current.md" && folder.markdownDraft?.text == unsavedDraft)

        await knowledge.openCitationFromKnowledgeTab(citation("Cited.txt"))
        precondition(focuses == 1, "A successful reveal brings the owning reader forward")
        let sourceDeadline = ContinuousClock.now + .seconds(5)
        while folder.selected?.id != "Cited.txt", ContinuousClock.now < sourceDeadline {
            try await Task.sleep(for: .milliseconds(15))
        }
        precondition(folder.selected?.id == "Cited.txt")
        precondition(folder.isChapterDirty("Current.md"), "Leaving for a citation retains the prior editor draft")
        if let page = owner.currentPage { owner.pageHistory.record(page, in: root) }
        owner.goBack()
        let backDeadline = ContinuousClock.now + .seconds(5)
        while folder.markdownDraft?.text != unsavedDraft, ContinuousClock.now < backDeadline {
            try await Task.sleep(for: .milliseconds(15))
        }
        precondition(folder.selected?.id == "Current.md" && folder.markdownDraft?.text == unsavedDraft)
        precondition(folder.state.positions["Current.md"]?.editorCaret == 5, "Back retains the draft's saved caret")
    }

}
