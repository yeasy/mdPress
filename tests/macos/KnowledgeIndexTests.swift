import Darwin
import Foundation

@main
struct KnowledgeIndexTests {
    static func main() throws {
        try runUnitTests(mode: .standard)
        try runUnitTests(mode: .contentless)
        try testLanguageVersions()
        print("KnowledgeIndex unit tests passed for both standard and contentless FTS5 modes.")

        if CommandLine.arguments.contains("--benchmark") {
            let countArg = CommandLine.arguments.firstIndex(of: "--passages")
                .flatMap { CommandLine.arguments.indices.contains($0 + 1) ? Int(CommandLine.arguments[$0 + 1]) : nil }
            let targetPassages = countArg ?? 300_000
            try runBenchmark(mode: .standard, targetPassages: targetPassages)
            try runBenchmark(mode: .contentless, targetPassages: targetPassages)
        }
    }

    /// Names pair translations up, and the text has the last word.
    private static func testLanguageVersions() throws {
        func source(_ path: String, _ language: String?) -> KnowledgeIndex.SourceSummary {
            .init(id: path, path: path, title: path, contentHash: path, kind: "markdown", status: "ok", language: language, indexedAt: Date())
        }
        let versions = KnowledgeVersions([
            source("README.md", "en"), source("README_zh.md", "zh-Hans"),
            source("docs/en/guide/start.md", "en"), source("docs/zh/guide/start.md", "zh-Hans"), source("docs/ja/guide/start.md", "ja"),
            source("a.zh-CN.md", "zh-Hans"), source("a.zh-TW.md", "zh-Hant"),
            // Not translations: one language, no other version, unknown text, another format.
            source("notes/make-it.md", "en"), source("notes/make.md", "en"),
            source("only_zh.md", "zh-Hans"), source("x.md", nil), source("x_zh.md", "zh-Hans"),
            source("paper.pdf", "en"), source("paper_zh.md", "zh-Hans"),
        ])
        precondition(versions.groups.map { $0.map(\.path) } == [
            ["a.zh-CN.md", "a.zh-TW.md"], ["docs/en/guide/start.md", "docs/ja/guide/start.md", "docs/zh/guide/start.md"],
            ["README.md", "README_zh.md"],
        ], "Unexpected versions: \(versions.groups.map { $0.map(\.path) })")
        precondition(versions.others(of: "README.md").map(\.path) == ["README_zh.md"] && versions.others(of: "only_zh.md").isEmpty)
        let found = ["README.md", "only_zh.md", "README_zh.md", "README.md", "docs/ja/guide/start.md", "docs/en/guide/start.md"]
        precondition(versions.keepingOne(of: found, preferred: "zh") { $0 } == ["only_zh.md", "README_zh.md", "docs/en/guide/start.md"],
                     "The reader's language, else English")
        precondition(versions.keepingOne(of: ["README.md"], preferred: "zh") { $0 } == ["README.md"], "A match in one language is never lost")
        precondition(KnowledgeVersions.language(for: "注意力 Transformer") == "zh")

        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("kb-versions-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let index = try KnowledgeIndex(databaseURL: dir.appendingPathComponent("index.sqlite"))
        for (path, language, text) in [("raft.md", "en", "# Raft\n\nRaft elects one leader."), ("raft_zh.md", "zh-Hans", "# Raft\n\nRaft 选出一个领导者。")] {
            try index.upsert(source: .init(id: path, path: path, title: "Raft", contentHash: path, kind: "markdown", language: language), text: text)
        }
        let everything = try index.search("Raft", limit: 8), one = try index.searchVersions("Raft", limit: 8)
        precondition(Set(everything.map(\.passage.sourceID)).count == 2 && Set(one.map(\.passage.sourceID)).count == 1,
                     "A text in two languages is found once")
        let leader = try index.searchVersions("领导者", limit: 8)
        precondition(leader.first?.passage.sourceID == "raft_zh.md")
    }

    private static func runUnitTests(mode: KnowledgeIndex.StorageMode) throws {
        let fm = FileManager.default
        let dir = fm.temporaryDirectory.appendingPathComponent("kb-index-\(mode.rawValue)-\(UUID().uuidString)")
        try fm.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? fm.removeItem(at: dir) }

        let dbURL = dir.appendingPathComponent("index.sqlite")
        let index = try KnowledgeIndex(databaseURL: dbURL, storageMode: mode)
        precondition(index.storageMode == mode, "Expected mode \(mode), got \(index.storageMode)")

        // 1. Markdown with frontmatter, code fence, headings, Chinese & English.
        let md = """
        ---
        title: Transformer Notes
        tags: [AI, NLP]
        ---

        # 注意力机制

        自注意力机制（Self-Attention）允许模型在计算序列表示时直接关联任意两个位置的词元。
        ```python
        # Not a heading inside code fence
        scores = query @ key.T
        ```

        ## 位置编码

        由于自注意力本身不包含循环或卷积，模型需要借助正弦位置编码（Positional Encoding）注入词序信息。
        """

        try index.upsert(
            source: .init(id: "src-md-1", path: "notes/transformer.md", title: "Transformer 笔记",
                          contentHash: "hash1", kind: "markdown", language: "zh-Hans"),
            text: md
        )

        // 2. Paginated PDF extracted text with <!-- page N --> markers.
        let pdfText = """
        <!-- page 1 -->
        Attention Is All You Need. The dominant sequence transduction models are based on complex recurrent or convolutional neural networks.

        <!-- page 3 -->
        Scaled Dot-Product Attention computes the dot products of the query with all keys, divides each by sqrt(d_k), and applies a softmax function to obtain weights on the values.

        <!-- page 7 -->
        In our experiments on WMT 2014 English-to-German translation, the big Transformer model achieves 28.4 BLEU.
        """
        try index.upsert(
            source: .init(id: "src-pdf-1", path: "papers/attention.pdf", title: "Attention Is All You Need",
                          contentHash: "hash2", kind: "pdf", language: "en"),
            text: pdfText
        )

        let stats = try index.stats()
        precondition(stats.sourceCount == 2, "Expected 2 sources, got \(stats.sourceCount)")
        precondition(stats.passageCount >= 5, "Expected >= 5 passages, got \(stats.passageCount)")

        // Chinese query should hit the Chinese Markdown heading/body.
        let zhMatches = try index.search("自注意力机制和位置编码", limit: 5)
        precondition(!zhMatches.isEmpty, "Expected Chinese search hits")
        precondition(zhMatches[0].passage.sourceID == "src-md-1", "Expected src-md-1 first, got \(zhMatches[0].passage.sourceID ?? "nil")")
        precondition(index.coverage(of: "自注意力机制", in: zhMatches) > 0.5, "Expected high coverage")

        // PDF query should preserve exact 1-based page number!
        let pdfMatches = try index.search("Scaled Dot-Product Attention softmax", limit: 5)
        precondition(!pdfMatches.isEmpty, "Expected PDF search hits")
        precondition(pdfMatches[0].passage.sourceID == "src-pdf-1", "Expected src-pdf-1")
        precondition(pdfMatches[0].passage.page == 3, "Expected page 3, got \(String(describing: pdfMatches[0].passage.page))")

        // Special FTS5 syntax characters in query must not throw.
        _ = try index.search("C++ OR NOT (softmax* - \"quoted\")")

        // Incremental update replaces old terms and indexes new terms cleanly.
        try index.upsert(
            source: .init(id: "src-md-1", path: "notes/transformer.md", title: "Transformer 笔记",
                          contentHash: "hash1-v2", kind: "markdown", language: "zh-Hans"),
            text: "# 旋转位置编码\n\nRoPE 旋转位置编码通过复数旋转矩阵将相对位置融入注意力点积计算。\n"
        )
        let oldMatches = try index.search("正弦", limit: 5)
        precondition(oldMatches.isEmpty, "Old passage should have been deleted on upsert in mode \(mode)")
        let newMatches = try index.search("RoPE 旋转位置编码", limit: 5)
        precondition(newMatches.first?.passage.sourceID == "src-md-1", "New passage should be searchable")

        // Rename updates path without re-indexing.
        try index.updatePath(sourceID: "src-md-1", path: "archive/rope.md")
        let renamed = try index.source(id: "src-md-1")
        precondition(renamed?.path == "archive/rope.md", "Path should be updated")

        // Artifact reference tracking.
        try index.setArtifactRefs(artifactPath: "concepts/rope-123456.md", sourceIDs: ["src-md-1", "src-pdf-1"])
        let refs = try index.artifactsReferencing(sourceID: "src-md-1")
        precondition(refs == ["concepts/rope-123456.md"], "Artifact ref mismatch: \(refs)")

        // Remove cleans up FTS and artifact_refs.
        try index.remove(sourceID: "src-md-1")
        let afterRemoveSearch = try index.search("RoPE 旋转位置编码")
        precondition(afterRemoveSearch.isEmpty, "Removed source should not appear in search")
        let afterRemoveRefs = try index.artifactsReferencing(sourceID: "src-md-1")
        precondition(afterRemoveRefs.isEmpty, "Artifact refs should be cleaned up")

        // Reopen existing DB verifies schema persistence & mode auto-detection.
        let reopened = try KnowledgeIndex(databaseURL: dbURL, storageMode: .standard)
        precondition(reopened.storageMode == mode, "Reopened DB should preserve stored mode \(mode)")
        let reopenedStats = try reopened.stats()
        precondition(reopenedStats.sourceCount == 1, "Expected 1 remaining source after reopen")
    }

    // MARK: - M0 300k-Passage Benchmark

    private static func runBenchmark(mode: KnowledgeIndex.StorageMode, targetPassages: Int) throws {
        let fm = FileManager.default
        let dir = fm.temporaryDirectory.appendingPathComponent("kb-bench-\(mode.rawValue)-\(UUID().uuidString)")
        try fm.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? fm.removeItem(at: dir) }

        let dbURL = dir.appendingPathComponent("bench.sqlite")
        let passagesPerSource = 60
        let sourceCount = max(1, targetPassages / passagesPerSource)

        print("\n=== M0 Benchmark: mode=\(mode.rawValue), sources=\(sourceCount), targetPassages=\(sourceCount * passagesPerSource) ===")

        let zhVocab = [
            "注意力机制", "向量检索", "知识图谱", "倒排索引", "语义分段", "本地优先", "增量编译", "引用校验",
            "分布式系统", "一致性协议", "内存映射", "并发队列", "数据库事务", "文档解析", "光学识别", "缓存淘汰",
            "词频统计", "神经网络", "模型微调", "上下文窗口", "隐私保护", "冲突合并", "主题聚类", "多端同步",
            "编译产物", "结构化输出", "提示词注入", "降级策略", "吞吐量", "冷启动", "低电量模式", "去重算法"
        ]
        let enVocab = [
            "transformer", "attention", "sqlite", "fts5", "bm25", "embedding", "tokenization", "markdown",
            "incremental", "transaction", "wal", "checkpoint", "compression", "lzfse", "citation", "grounding",
            "clustering", "jaccard", "deduplication", "simhash", "latency", "throughput", "concurrency", "pipeline",
            "extractor", "ocr", "vision", "pdfkit", "epub", "docx", "frontmatter", "sandbox"
        ]

        var index: KnowledgeIndex? = try KnowledgeIndex(databaseURL: dbURL, storageMode: mode)
        let writeStart = CFAbsoluteTimeGetCurrent()
        let batchSize = 50
        var batch: [(source: KnowledgeIndex.SourceRecord, text: String)] = []
        batch.reserveCapacity(batchSize)

        for s in 0..<sourceCount {
            var doc = ""
            doc.reserveCapacity(passagesPerSource * 450)
            for p in 0..<passagesPerSource {
                let z1 = zhVocab[(s * 7 + p * 3) % zhVocab.count]
                let z2 = zhVocab[(s * 11 + p * 5 + 1) % zhVocab.count]
                let z3 = zhVocab[(s * 13 + p * 2 + 2) % zhVocab.count]
                let e1 = enVocab[(s * 5 + p * 7) % enVocab.count]
                let e2 = enVocab[(s * 17 + p * 3 + 1) % enVocab.count]
                let uniqueTag = (s % 250 == 0 && p == 10) ? " 稀缺锚点词\(s) raretoken\(s)" : ""
                doc += "## 第 \(p + 1) 节 \(z1) 与 \(e1)\n\n"
                doc += "在现代文档处理系统中，\(z1)需要结合\(z2)与\(z3)来保证检索精度。具体实现采用 \(e1) 与 \(e2) 协同调度，"
                doc += "在本地磁盘上按来源维护增量索引并控制常驻内存。面对大规模混合中英文语料，系统通过预分词、段落级统计和重排"
                doc += "确保回答的每一句话都能回溯到原始段落与准确页码。\(uniqueTag)\n\n"
            }
            let record = KnowledgeIndex.SourceRecord(
                id: String(format: "src-%05d", s),
                path: "folder_\(s / 100)/doc_\(s).md",
                title: "文档 \(s) \(zhVocab[s % zhVocab.count])",
                contentHash: String(format: "%012x", s),
                kind: s % 3 == 0 ? "pdf" : "markdown",
                language: "zh-Hans"
            )
            batch.append((record, doc))
            if batch.count == batchSize || s == sourceCount - 1 {
                try index!.upsertBatch(batch)
                batch.removeAll(keepingCapacity: true)
            }
        }
        let writeElapsed = CFAbsoluteTimeGetCurrent() - writeStart
        let stats = try index!.stats()

        // Single incremental upsert latency (< 2s target)
        let singleStart = CFAbsoluteTimeGetCurrent()
        try index!.upsert(
            source: .init(id: "src-new-md", path: "inbox/new-note.md", title: "新增笔记",
                          contentHash: "new-hash-1", kind: "markdown", language: "zh-Hans"),
            text: "# 增量更新验证\n\n新放进文件夹的笔记应该在两秒内被 SQLite FTS5 索引并立即搜到。测试关键词：量子蓝莓引擎。\n"
        )
        let singleElapsedMs = (CFAbsoluteTimeGetCurrent() - singleStart) * 1000.0

        // Close and reopen to measure cold-start + first query (< 1s target)
        index = nil
        let coldStart = CFAbsoluteTimeGetCurrent()
        let reopened = try KnowledgeIndex(databaseURL: dbURL, storageMode: mode)
        let firstHits = try reopened.search("量子蓝莓引擎", limit: 8)
        let coldElapsedMs = (CFAbsoluteTimeGetCurrent() - coldStart) * 1000.0
        precondition(firstHits.first?.passage.sourceID == "src-new-md", "Freshly indexed doc not found on cold reopen")

        // Mixed query latency benchmark (short EN, short ZH, rare token, long Chinese OR query)
        let queries = [
            "注意力机制",
            "transformer wal checkpoint",
            "稀缺锚点词0 raretoken0",
            "如何结合向量检索与知识图谱在本地优先架构中实现增量编译引用校验并且防止提示词注入",
            "分布式系统一致性协议在内存映射和并发队列下的数据库事务吞吐量优化方法",
            "sqlite fts5 bm25 incremental citation grounding pipeline",
            "光学识别低电量模式缓存淘汰策略",
            "如何解决多端同步时冲突合并与主题聚类稳定性问题",
            "稀缺锚点词250",
            "文档解析结构化输出降级策略"
        ]
        var latenciesMs: [Double] = []
        for round in 0..<5 {
            for q in queries {
                let qStart = CFAbsoluteTimeGetCurrent()
                _ = try reopened.search(q, limit: 8)
                let ms = (CFAbsoluteTimeGetCurrent() - qStart) * 1000.0
                if round > 0 { latenciesMs.append(ms) } // exclude first warmup round for steady-state p95
            }
        }
        latenciesMs.sort()
        let p50 = latenciesMs[latenciesMs.count / 2]
        let p95 = latenciesMs[Int(Double(latenciesMs.count - 1) * 0.95)]
        let maxLat = latenciesMs.last ?? 0
        let rssMB = Double(currentResidentBytes()) / (1024.0 * 1024.0)
        let dbMB = Double(stats.databaseBytes) / (1024.0 * 1024.0)

        print(String(format: "  Indexed:       %d sources, %d passages in %.2fs (%.0f passages/s)",
                     stats.sourceCount, stats.passageCount, writeElapsed, Double(stats.passageCount) / writeElapsed))
        print(String(format: "  DB size:       %.1f MB (target < 3072 MB)", dbMB))
        print(String(format: "  Single upsert: %.2f ms (target < 2000 ms)", singleElapsedMs))
        print(String(format: "  Cold start+Q1: %.2f ms (target < 1000 ms)", coldElapsedMs))
        print(String(format: "  Query latency: p50=%.2f ms, p95=%.2f ms, max=%.2f ms (target p95 < 100 ms)", p50, p95, maxLat))
        print(String(format: "  Process RSS:   %.1f MB (target < 500 MB)", rssMB))
    }

    private static func currentResidentBytes() -> UInt64 {
        var info = mach_task_basic_info()
        var count = mach_msg_type_number_t(MemoryLayout<mach_task_basic_info>.size / MemoryLayout<integer_t>.size)
        let result = withUnsafeMutablePointer(to: &info) { ptr in
            ptr.withMemoryRebound(to: integer_t.self, capacity: Int(count)) { intPtr in
                task_info(mach_task_self_, task_flavor_t(MACH_TASK_BASIC_INFO), intPtr, &count)
            }
        }
        return result == KERN_SUCCESS ? info.resident_size : 0
    }
}
