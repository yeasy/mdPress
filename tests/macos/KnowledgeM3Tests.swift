import Foundation

@main
struct KnowledgeM3Tests {
    @MainActor
    static func main() async throws {
        try testVectorStoreFloat16AndHybridFusion()
        try testSimHashNearDuplicatesAndHealthReport()
        try await testOnDemandContradictionDetection()
        try testSaveAnswerAsNote()
        print("KnowledgeSemantic and KnowledgeHealth M3 tests passed.")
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

        let hits = try store.search(queryVector: [0.99, 0.05, 0, 0], kind: .card, model: "bge-m3", limit: 5)
        precondition(hits.count == 2 && hits[0].entityID == "card-ai" && hits[1].entityID == "card-ai-2",
                     "Unexpected vector hits: \(hits)")

        let nearDups = try store.nearDuplicatePairs(kind: .card, model: "bge-m3", threshold: 0.90)
        precondition(nearDups.count == 1 && nearDups[0].firstID == "card-ai" && nearDups[0].secondID == "card-ai-2",
                     "Expected near-duplicate vector pair: \(nearDups)")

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
        let snap = KnowledgeMerge.merge(cards: [card1, card3], overrides: KnowledgeOverrideSet())
        let report = KnowledgeHealthChecker.runLocalChecks(index: idx, snapshot: snap, attentionEntries: [])
        precondition(report.nearDuplicates.count == 1, "Expected 1 near-duplicate pair (s1, s2), got \(report.nearDuplicates)")
        precondition(report.staleSources.map(\.sourceID) == ["s2"], "Expected s2 stale/uncompiled, got \(report.staleSources)")
        precondition(report.isolatedSources.count == 2, "s1 and s3 share no concepts so both are isolated")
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
        precondition(content.contains("generated_by: \"mdpress-assistant\""), "Missing AI-generated marker in frontmatter")
        precondition(content.contains("../papers/attention.pdf#page=3"), "Missing relative PDF page link: \(content)")
    }
}
