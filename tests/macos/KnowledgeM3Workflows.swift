import Foundation
import SQLite3

@main
struct KnowledgeM3Workflows {
    @MainActor
    static func main() async throws {
        testProjectKnowledgeBackPath()
        testRelationshipLabelsUseSelectedConceptAndShowProvenance()
        try testVectorStoreFloat16AndHybridFusion()
        try testSimHashNearDuplicatesAndHealthReport()
        try await testOnDemandContradictionDetection()
        try testSaveAnswerAsNote()
        print("KnowledgeSemantic and KnowledgeHealth M3 tests passed.")
    }

    private static func testProjectKnowledgeBackPath() {
        var navigation = KnowledgeHomeNavigation()
        navigation.open(.concept("indexing"))
        navigation.open(.graph(.concept("indexing")))
        navigation.open(.graph(.concept("search")))
        navigation.open(.graph(.concept("search"))) // Re-focusing does not add a Back step.
        navigation.open(.concept("search"))

        navigation.back()
        precondition(navigation.destination == .graph(.concept("search")))
        navigation.back()
        precondition(navigation.destination == .graph(.concept("indexing")))
        navigation.back()
        precondition(navigation.destination == .concept("indexing"))
        navigation.back()
        precondition(navigation.destination == nil)

        navigation.open(.graph(.topic("storage")))
        navigation.open(.graph(.concept("indexing")))
        navigation.discardMissing(in: KnowledgeSnapshot())
        precondition(navigation.destination == nil, "Do not return to nodes removed by a rebuild")
    }

    private static func testRelationshipLabelsUseSelectedConceptAndShowProvenance() {
        func relation(_ predicate: KnowledgePredicate, _ confidence: KnowledgeRelationConfidence) -> KnowledgeSnapshot.MergedRelation {
            .init(key: "index|codebook", subjectSlug: "index", subjectName: "Index",
                  predicate: predicate, objectSlug: "codebook", objectName: "Codebook",
                  confidence: confidence, citations: [])
        }

        let inferred = relation(.requires, .inferred)
        let outgoing = inferred.relativeTo("index")
        let incoming = inferred.relativeTo("codebook")
        precondition(outgoing.targetSlug == "codebook" && outgoing.title == words("Requires · Codebook", "依赖 · Codebook"))
        precondition(incoming.targetSlug == "index" && incoming.title == words("Required by · Index", "被依赖 · Index"))
        let symmetric = relation(.contrastsWith, .ambiguous)
        precondition(symmetric.relativeTo("codebook").title == words("Contrasts with · Index", "有别于 · Index"))
        precondition(relation(.requires, .extracted).provenanceLabel == words("From source", "原文提取"))
        precondition(inferred.provenanceLabel == words("Inferred", "推断"))
        precondition(symmetric.provenanceLabel == words("Needs verification", "待核实"))
    }

    private static func testVectorStoreFloat16AndHybridFusion() throws {
        let fm = FileManager.default
        let dir = fm.temporaryDirectory.appendingPathComponent("kb-vec-\(UUID().uuidString)")
        try fm.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? fm.removeItem(at: dir) }

        // Verify Float16 encode/decode round-trip precision.
        let original = KnowledgeVectorCodec.l2Normalized([0.8, 0.5, -0.2, 0.1, 0.0, -0.75, 0.33, 0.12])
        let encoded = KnowledgeVectorCodec.encodeFloat16(original)
        precondition(encoded.count == original.count * 2, "Expected 2 bytes/dim for Float16")
        let decoded = KnowledgeVectorCodec.decodeFloat16(encoded, dim: original.count)
        for (a, b) in zip(original, decoded) {
            precondition(abs(a - b) < 0.002, "Float16 precision error too high: \(a) vs \(b)")
        }

        let store = try KnowledgeVectorStore(databaseURL: dir.appendingPathComponent("vectors.sqlite"))
        try store.upsert(entityID: "card-ai", kind: .card, model: "bge-m3", contentHash: "h1", vector: [1, 0, 0, 0])
        try store.upsert(entityID: "card-ai-2", kind: .card, model: "bge-m3", contentHash: "h2", vector: [0.98, 0.15, 0, 0])
        try store.upsert(entityID: "card-db", kind: .card, model: "bge-m3", contentHash: "h3", vector: [0, 0, 1, 0])

        func matchingCards() throws -> [KnowledgeVectorStore.SearchHit] {
            try store.search(queryVector: [0.99, 0.05, 0, 0], kind: .card, model: "bge-m3", limit: 5)
        }
        let hits = try matchingCards()
        precondition(hits.count == 2 && hits[0].entityID == "card-ai" && hits[1].entityID == "card-ai-2",
                     "Unexpected vector hits: \(hits)")

        let nearDups = try store.nearDuplicatePairs(kind: .card, model: "bge-m3", threshold: 0.90)
        precondition(nearDups.count == 1 && nearDups[0].firstID == "card-ai" && nearDups[0].secondID == "card-ai-2",
                     "Expected near-duplicate vector pair: \(nearDups)")

        // Fail the last deletion regardless of row order, after the search cache is warm.
        var db: OpaquePointer?
        precondition(sqlite3_open(store.databaseURL.path, &db) == SQLITE_OK)
        defer { sqlite3_close(db) }
        let trigger = """
            CREATE TRIGGER fail_last BEFORE DELETE ON embeddings
            WHEN (SELECT count(*) FROM embeddings) = 1
            BEGIN SELECT RAISE(ABORT, 'forced prune failure'); END;
            """
        precondition(sqlite3_exec(db, trigger, nil, nil, nil) == SQLITE_OK)
        do {
            try store.prune(kind: .card, keeping: [])
            preconditionFailure("Expected the last deletion to fail")
        } catch KnowledgeVectorStore.Issue.sqlFailed(let message) {
            precondition(message.contains("forced prune failure"))
        }
        for (id, hash) in [("card-ai", "h1"), ("card-ai-2", "h2"), ("card-db", "h3")] {
            let stored = try store.existingHash(entityID: id, kind: .card, model: "bge-m3")
            precondition(stored == hash, "Failed prune must roll back all deletions")
        }
        let afterFailure = try matchingCards()
        precondition(afterFailure == hits, "Failed prune must preserve search results")
        precondition(sqlite3_exec(db, "DROP TRIGGER fail_last", nil, nil, nil) == SQLITE_OK)
        try store.prune(kind: .card, keeping: ["card-ai"])
        let afterRetry = try matchingCards()
        precondition(afterRetry == [hits[0]], "Successful prune must invalidate cached search results")

        // RRF hybrid fusion boosts items ranked by both BM25 and vector search; gracefully passes BM25 when vectors empty.
        let fused = KnowledgeHybridFusion.fuse(bm25IDs: ["card-db", "card-ai-2"], vectorIDs: ["card-ai", "card-ai-2"], limit: 3)
        precondition(fused.first == "card-ai-2", "Item ranked in both BM25 & vector should rise to #1 via RRF: \(fused)")
        let bm25Only = KnowledgeHybridFusion.fuse(bm25IDs: ["a", "b"], vectorIDs: [], limit: 5)
        precondition(bm25Only == ["a", "b"], "Empty vectors must fall back cleanly to BM25 order")
    }

    private static func testSimHashNearDuplicatesAndHealthReport() throws {
        let fm = FileManager.default
        let dir = fm.temporaryDirectory.appendingPathComponent("kb-health-\(UUID().uuidString)")
        try fm.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? fm.removeItem(at: dir) }

        let sharedBody = """
        在本地优先的文件夹知识库架构中，我们使用 SQLite FTS5 建立增量段落索引，并通过应用层二字切分保证中文检索精度与低内存占用。
        系统将资料卡、概念页、主题页与提取文本以纯 Markdown 形式写入隐藏目录，便于跨设备通过 iCloud 或 Git 同步，同时让 Claude Code 等 Agent 直接读取。
        多台 Mac 可以各自独立开启自动整理，编译前按内容指纹去重跳过已有卡片，避免重复消耗 token，也避免重复运行耗时的本机 OCR 任务。
        """
        let base = sharedBody + "\n补充说明：本版本支持 PDF 跳页。"
        let nearCopy = sharedBody + "\n补充说明：本版本支持 PDF 跳页与引用定位。"
        let unrelated = "Distributed Raft consensus elects a single leader using randomized election timeouts and appends replicated log entries across a quorum of cluster nodes."

        let hBase = KnowledgeSimHash.fingerprint(of: base)
        let hNear = KnowledgeSimHash.fingerprint(of: nearCopy)
        let hOther = KnowledgeSimHash.fingerprint(of: unrelated)
        precondition(KnowledgeSimHash.hammingDistance(hBase, hNear) <= 3, "Near-duplicate SimHash distance too large")
        precondition(KnowledgeSimHash.hammingDistance(hBase, hOther) > 10, "Unrelated text SimHash distance too small")

        let idx = try KnowledgeIndex(databaseURL: dir.appendingPathComponent("index.sqlite"))
        try idx.upsert(source: .init(id: "s1", path: "a.md", title: "Note A", contentHash: "hashA", kind: "markdown"), text: base)
        try idx.upsert(source: .init(id: "s2", path: "b.md", title: "Note B", contentHash: "hashB", kind: "markdown"), text: nearCopy)
        try idx.upsert(source: .init(id: "s3", path: "c.md", title: "Note C", contentHash: "hashC", kind: "markdown"), text: unrelated)
        try idx.upsert(source: .init(id: "s-ai", path: "Answer Notes/q.md", title: "AI Q&A", contentHash: "hashAI", kind: "ai-answer"),
                       text: "Saved AI answer that must remain searchable without appearing as stale/uncompiled.")

        let cite1 = KnowledgeCitation(sourceID: "s1", path: "a.md", anchor: nil, page: nil, opening: "在本地优先")
        let cite3 = KnowledgeCitation(sourceID: "s3", path: "c.md", anchor: nil, page: nil, opening: "Distributed Raft")
        let card1 = KnowledgeSourceCard(
            id: "s1", contentHash: "hashA", paths: ["a.md"], kind: "markdown", title: "Note A",
            type: "笔记", date: nil, language: "zh-Hans", tags: [], entities: [], extraction: "ok",
            fingerprint: KnowledgeCompileRequest.fingerprint(contentHash: "hashA"), model: "m", compiled: Date(),
            truncated: false, summary: [KnowledgeStatement(text: base, citations: [cite1])],
            concepts: [KnowledgeCardConcept(name: "FTS5", aliases: [], note: KnowledgeStatement(text: "Index engine.", citations: [cite1]))],
            relations: []
        )
        let card3 = KnowledgeSourceCard(
            id: "s3", contentHash: "hashC", paths: ["c.md"], kind: "markdown", title: "Note C",
            type: "笔记", date: nil, language: "en", tags: [], entities: [], extraction: "ok",
            fingerprint: KnowledgeCompileRequest.fingerprint(contentHash: "hashC"), model: "m", compiled: Date(),
            truncated: false, summary: [KnowledgeStatement(text: unrelated, citations: [cite3])],
            concepts: [KnowledgeCardConcept(name: "Raft", aliases: [], note: KnowledgeStatement(text: "Consensus.", citations: [cite3]))],
            relations: []
        )
        var snap = KnowledgeMerge.merge(cards: [card1, card3], overrides: KnowledgeOverrideSet())
        if !snap.concepts.isEmpty {
            snap.concepts[0].conflicts = [KnowledgeConceptPage.Conflict(
                id: "c::s1::s3", firstSourceID: "s1", firstSourceTitle: "Note A", firstSourceDate: nil, firstCitation: cite1,
                secondSourceID: "s3", secondSourceTitle: "Note C", secondSourceDate: nil, secondCitation: cite3,
                explanation: "Persisted conflict surfaces in Needs Attention."
            )]
        }
        let report = KnowledgeHealthChecker.runLocalChecks(index: idx, snapshot: snap, attentionEntries: [])
        precondition(report.nearDuplicates.count == 1, "Expected 1 near-duplicate pair (s1, s2), got \(report.nearDuplicates)")
        precondition(report.staleSources.map(\.sourceID) == ["s2"], "Expected only s2 stale (ai-answer skipped), got \(report.staleSources)")
        precondition(report.isolatedSources.count == 2, "s1 and s3 share no concepts so both are isolated")
        precondition(report.contradictions.count == 1 && report.contradictions[0].id == "c::s1::s3",
                     "Persisted concept conflicts must surface in health report")
    }

    private static func testOnDemandContradictionDetection() async throws {
        let c1 = KnowledgeCitation(sourceID: "s1", path: "a.md", anchor: nil, page: 1, opening: "Timeout is 5s")
        let c2 = KnowledgeCitation(sourceID: "s2", path: "b.md", anchor: nil, page: 4, opening: "Timeout is 60s")
        let concept = KnowledgeConceptPage(
            slug: "timeout-123456",
            name: "Request Timeout",
            aliases: [],
            topicID: nil,
            overview: nil,
            overviewFingerprint: nil,
            entries: [
                .init(sourceID: "s1", sourceTitle: "Spec A", sourcePath: "a.md",
                      statement: KnowledgeStatement(text: "The default timeout must be 5 seconds.", citations: [c1])),
                .init(sourceID: "s2", sourceTitle: "Spec B", sourcePath: "b.md",
                      statement: KnowledgeStatement(text: "The default timeout must be 60 seconds.", citations: [c2]))
            ],
            updated: Date()
        )
        let found = try await KnowledgeHealthChecker.checkContradictions(for: concept) { _, _, _ in
            #"{"contradictions":[{"first":1,"second":2,"explanation":"Spec A requires 5 seconds while Spec B requires 60 seconds."}]}"#
        }
        precondition(found.count == 1 && found[0].firstSourceID == "s1" && found[0].secondSourceID == "s2",
                     "Expected grounded contradiction between s1 and s2: \(found)")
    }

    private static func testSaveAnswerAsNote() throws {
        let fm = FileManager.default
        let folder = fm.temporaryDirectory.appendingPathComponent("kb-save-note-\(UUID().uuidString)")
        try fm.createDirectory(at: folder, withIntermediateDirectories: true)
        defer { try? fm.removeItem(at: folder) }

        let passage = BookPassageIndex.Passage(id: 1, chapter: "papers/attention.pdf",
                                               chapterTitle: "Attention Paper", anchor: nil, heading: nil,
                                               text: "Scaled Dot-Product Attention", book: nil, page: 3, sourceID: "s1")
        let cited = [(number: 1, match: BookPassageIndex.Match(passage: passage, quote: "Scaled Dot-Product"))]

        let relative = try KnowledgeAnswerSaver.save(
            question: "What is Self-Attention?",
            answer: "Self-attention relates different positions of a single sequence [1].",
            citedSources: cited,
            in: folder,
            subfolderName: "Answer Notes"
        )
        precondition(relative.hasPrefix("Answer Notes/") && relative.hasSuffix(".md"), "Unexpected note path: \(relative)")
        let content = try String(contentsOf: folder.appendingPathComponent(relative), encoding: .utf8)
        precondition(content.contains("source: \"ai-answer\""), "Missing source: ai-answer marker in frontmatter")
        precondition(content.contains("generated_by: \"mdpress-assistant\""), "Missing AI-generated marker in frontmatter")
        precondition(content.contains("(../papers/attention.pdf#page=3 \"mdpress:source\")"), "Missing local-only source: \(content)")
        let source = KnowledgeCitation(sourceID: "s", path: "papers/[1] question #1 (draft).pdf", anchor: nil, page: 3, opening: "")
        let link = source.localReference(label: "A [paper]", from: "papers/notes/Q.md")
        precondition(link == "[A \\[paper\\]](../%5B1%5D%20question%20%231%20%28draft%29.pdf#page=3 \"mdpress:source\")")
        let outside = BookPassageIndex.Passage(id: 2, chapter: "/Users/private/scan.pdf", chapterTitle: "Scan",
                                              anchor: nil, heading: nil, text: "Quote", book: nil, page: 5, sourceID: "s2")
        let offline = try KnowledgeAnswerSaver.save(
            question: "Offline", answer: "Result [2].",
            citedSources: [(number: 2, match: .init(passage: outside, quote: "See ![image](picture.png)"))],
            in: folder, subfolderName: "Notes/Questions", localSearch: true)
        let localText = try String(contentsOf: folder.appendingPathComponent(offline), encoding: .utf8)
        precondition(localText.contains("source: \"local-search\"") && localText.contains("Scan"))
        precondition(!localText.contains("/Users/private") && !localText.contains("![image]("))
    }
}
