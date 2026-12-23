import AppKit
import SwiftUI

/// Project Knowledge beside the document: how the two share the window, what
/// it says while it works, and that sources appear as they are organized.
/// MDPRESS_SNAPSHOT_DIR keeps pictures of it.
@main
struct KnowledgeHomeWorkflows {
    @MainActor
    static func main() async throws {
        NSApplication.shared.setActivationPolicy(.prohibited)
        try verifyLayout()
        try verifyActivity()
        try await verifyLiveSources()
        print("Project Knowledge workflows passed")
    }

    private static func verifyLayout() throws {
        try require(!KnowledgeHomeLayout(available: 779, chosen: 0).isBeside, "A narrow window shows one of the two")
        for available in stride(from: 780.0, through: 5120, by: 10) {
            for chosen in [0.0, 300, 640, 2000] {
                let layout = KnowledgeHomeLayout(available: available, chosen: chosen)
                try require(layout.isBeside && available - layout.width >= KnowledgeHomeLayout.minimumDocument
                            && KnowledgeHomeLayout.widthRange.contains(layout.width),
                            "Both keep room to read in \(available) points: \(layout)")
            }
        }
        try require(KnowledgeHomeLayout(available: 3000, chosen: 0).width == 560, "A very wide window goes to the document")
        try require(KnowledgeHomeOrder.keeping(["b", "gone", "a"], in: ["new", "a", "b"]) == ["b", "a", "new"],
                    "What is being read keeps its place")
    }

    private static func verifyActivity() throws {
        func activity(_ change: (inout KnowledgeIngestCoordinator.Progress, inout KnowledgeCompiler.Progress) -> Void) -> KnowledgeActivity {
            var ingest = KnowledgeIngestCoordinator.Progress(indexedCount: 8, totalCount: 8)
            var compile = KnowledgeCompiler.Progress()
            change(&ingest, &compile)
            return KnowledgeActivity(ingest: ingest, compile: compile)
        }
        let idle = activity { _, _ in }
        try require(!idle.isActive && idle.fraction == nil && idle.text.contains("8"), "Idle: \(idle)")
        let indexing = activity { ingest, _ in (ingest.indexedCount, ingest.failedCount, ingest.isIngesting) = (1, 1, true) }
        try require(indexing.isActive && indexing.fraction == 0.25, "A file that failed is done with too: \(indexing)")
        let organizing = activity { _, compile in
            (compile.compiledCount, compile.pendingCount, compile.isCompiling) = (6, 2, true)
            compile.currentTitle = "Paper"
        }
        try require(organizing.isActive && organizing.fraction == 0.75 && organizing.text.contains("Paper"), "Organizing: \(organizing)")
        try require(!activity { _, compile in compile.isCompiling = true }.isActive, "A run with nothing to do says nothing")
        try require(!activity { ingest, _ in (ingest.isIngesting, ingest.isPaused) = (true, true) }.isActive, "Paused is not working")
        let failed = activity { _, compile in compile.failedCount = 3 }
        try require(failed.text.contains("3"), "Sources that couldn't be organized are counted: \(failed)")
    }

    @MainActor
    private static func verifyLiveSources() async throws {
        let files = FileManager.default
        let scratch = try DesktopExport.scratchFolder()
        defer { try? files.removeItem(at: scratch) }
        let folder = scratch.appendingPathComponent("研究资料", isDirectory: true).resolvingSymlinksInPath()
        try files.createDirectory(at: folder, withIntermediateDirectories: true)
        let artifacts = KnowledgeArtifactStore(folder: folder)
        try artifacts.ensureLayout()
        let cards = try samples.enumerated().map { try card($0.element, number: $0.offset, in: folder) }
        for card in cards.dropLast() { try artifacts.saveSourceCard(card) }
        // The minutes in English too, organized before the two were seen as one.
        let english: Sample = ("会议/2024-05-评审_en.md", "Minutes of the May technical review", "Minutes", "2024-05-12",
                               ["The inference service moves to a paged cache, which the team will roll out next month."],
                               [("KV Cache", "Paging the cache cuts wasted memory to a tenth.")])
        try artifacts.saveSourceCard(try card(english, number: 90, in: folder))

        let controller = KnowledgeBaseController(store: KnowledgeBaseStore(
            baseDirectory: scratch.appendingPathComponent("Support", isDirectory: true)))
        controller.attach(folder: folder, executable: URL(fileURLWithPath: CommandLine.arguments[1]))
        controller.enable(mode: .searchOnly)
        defer { controller.detach() }
        controller.openKnowledgeHome()
        try await wait("the saved cards and the index") {
            controller.snapshot.cards.count == cards.count - 1 && controller.progress.indexedCount == cards.count + 1
                && !controller.snapshot.versions.groups.isEmpty && !controller.progress.isIngesting && !controller.healthReport.nearDuplicates.isEmpty
        }
        try require(controller.snapshot.versions.others(of: "source-4").map(\.path) == [english.file]
                    || controller.snapshot.versions.others(of: "source-90").map(\.path) == [samples[4].file],
                    "Two languages of a text are one source: \(controller.snapshot.versions.groups)")
        let topic = try unwrap(controller.snapshot.topics.first, "Cards make a topic")
        let concept = try unwrap(controller.snapshot.concepts.first, "Cards share a concept")
        try require(concept.sourceIDs.count >= 3, "The first concept is the one most sources share")

        try await snapshot(controller, "topics")
        try await snapshot(controller, "sources", tab: .sources)
        try await snapshot(controller, "review", tab: .attention)
        try await snapshot(controller, "search", query: "注意力")
        var navigation = KnowledgeHomeNavigation()
        navigation.open(.concept(concept.slug))
        try await snapshot(controller, "concept", navigation: navigation)
        navigation.open(.graph(.topic(topic.id)))
        try await snapshot(controller, "graph", navigation: navigation)

        try await verifyKnowledgeBesideDocument(root: folder, file: samples[0].file, controller: controller, scratch: scratch,
                                                executable: URL(fileURLWithPath: CommandLine.arguments[1]), picture: picture)

        // One more source is organized: it shows before the run ends, and the
        // files are left to the merge that ends it.
        let last = try unwrap(cards.last, "A card")
        let pages = { artifacts.loadAllConceptPages().map(\.slug).sorted() }
        let saved = pages()
        controller.showFreshCard(last)
        try await wait("the new card") { controller.snapshot.cards.contains { $0.id == last.id } }
        try require(controller.snapshot.topics.contains { $0.id == topic.id }, "An open topic keeps its identity")
        try require(pages() == saved, "A live update writes nothing")
        // The run ends: the merge from disk has the same card.
        try artifacts.saveSourceCard(last)
        controller.refreshMergedSnapshot()
        controller.refreshMergedSnapshot()
        try await wait("the final merge") { pages().count > saved.count }
        try require(controller.snapshot.cards.count == cards.count, "No card is lost or doubled: \(controller.snapshot.cards.count)")
    }

    private typealias Sample = (file: String, title: String, type: String, date: String, points: [String], concepts: [(name: String, note: String)])

    private static let samples: [Sample] = [
        ("论文/attention.md", "Attention Is All You Need 精读", "论文", "2017-06", [
            "只用注意力机制就能完成序列建模，不再需要循环网络。", "多头注意力让模型同时关注不同位置的信息。",
            "训练成本比当时最好的模型低一个数量级。", "位置编码补上了顺序信息。"],
         [("自注意力", "每个位置都能直接看到其他所有位置。"), ("Transformer", "由注意力层和前馈层堆叠而成。"),
          ("位置编码", "用正弦函数表示位置。"), ("多头注意力", "把注意力拆成多组并行计算。")]),
        ("论文/kv-cache.md", "推理加速：KV Cache 综述", "论文", "2023-09", [
            "缓存键和值可以避免重复计算。", "显存占用随上下文长度线性增长。"],
         [("KV Cache", "推理时保存已算过的键和值。"), ("自注意力", "自注意力的重复计算是推理的主要开销。"),
          ("显存占用", "长上下文下缓存会占满显存。"), ("Transformer", "解码阶段逐个生成词。")]),
        ("笔记/rope.md", "旋转位置编码笔记", "笔记", "2024-03", ["RoPE 把位置信息放进旋转里，便于外推到更长的上下文。"],
         [("位置编码", "旋转位置编码比正弦编码更容易外推。"), ("旋转位置编码", "把位置写成二维旋转。"), ("自注意力", "相对位置在注意力的点积里自然出现。")]),
        ("笔记/rope-copy.md", "旋转位置编码笔记（副本）", "笔记", "2024-03", ["RoPE 把位置信息放进旋转里，便于外推到更长的上下文。"],
         [("位置编码", "旋转位置编码比正弦编码更容易外推。"), ("旋转位置编码", "把位置写成二维旋转。")]),
        ("会议/2024-05-评审.md", "五月技术评审会议记录", "会议记录", "2024-05-12", ["决定推理服务改用分页缓存。"],
         [("分页缓存", "把缓存切成小页按需分配。"), ("KV Cache", "分页后显存浪费降到一成以内。"), ("显存占用", "同样的显卡能多服务一倍请求。")]),
        ("手册/index.md", "全文检索手册", "手册", "2022-11", ["倒排索引把词映射到文档。"],
         [("倒排索引", "记录每个词出现在哪些文档。"), ("BM25", "按词频和文档长度打分。")]),
    ]

    private static func card(_ sample: Sample, number: Int, in folder: URL) throws -> KnowledgeSourceCard {
        let file = folder.appendingPathComponent(sample.file)
        try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
        // The copy says the same under another title, so it has a hash of its own.
        let body = sample.title.contains("副本") ? samples[number - 1] : sample
        let text = (["# " + sample.title] + body.points + body.concepts.map(\.note)).joined(separator: "\n\n")
        try Data(text.utf8).write(to: file)
        let id = "source-\(number)", hash = KnowledgeHash.sha256(of: text)
        func cite(_ text: String) -> KnowledgeStatement {
            KnowledgeStatement(text: text, citations: [.init(sourceID: id, path: sample.file, anchor: nil,
                                                             page: number == 0 ? 3 : nil, opening: String(text.prefix(12)))])
        }
        return KnowledgeSourceCard(
            id: id, contentHash: hash, paths: [sample.file], kind: "markdown", title: sample.title, type: sample.type,
            date: sample.date, language: "zh-Hans", tags: [], entities: [], extraction: "ok",
            fingerprint: KnowledgeCompileRequest.fingerprint(contentHash: hash), model: "stand-in",
            compiled: Date(timeIntervalSince1970: 1_700_000_000 + Double(number)), truncated: false,
            summary: sample.points.map(cite),
            concepts: sample.concepts.map { KnowledgeCardConcept(name: $0.name, aliases: [], note: cite($0.note)) }, relations: [])
    }

    @MainActor
    private static func snapshot(_ controller: KnowledgeBaseController, _ name: String, tab: KnowledgeHomeView.SectionTab = .topics,
                                 query: String = "", navigation: KnowledgeHomeNavigation = .init()) async throws {
        for (appearance, size) in [(NSAppearance.Name.aqua, NSSize(width: 420, height: 640)), (.darkAqua, NSSize(width: 760, height: 640))] {
            let view = KnowledgeHomeView(controller: controller, openCitation: { _ in true }, close: {}, tab: tab,
                                         query: query, navigation: navigation)
            let host = NSHostingView(rootView: view.frame(width: size.width, height: size.height))
            host.appearance = NSAppearance(named: appearance)
            host.frame = NSRect(origin: .zero, size: size)
            // Tasks of a view run once it is in a window.
            let window = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: size.width, height: size.height),
                                  styleMask: .borderless, backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.appearance = host.appearance
            window.contentView = host
            window.orderBack(nil)
            defer { window.close() }
            for _ in 0..<4 {
                host.layoutSubtreeIfNeeded()
                try await Task.sleep(for: .milliseconds(150))
            }
            try picture(host, "\(name)-\(Int(size.width))")
        }
    }

    @MainActor
    private static func picture(_ view: NSView, _ name: String) throws {
        let bitmap = try unwrap(view.bitmapImageRepForCachingDisplay(in: view.bounds), "A bitmap")
        view.cacheDisplay(in: view.bounds, to: bitmap)
        if let folder = ProcessInfo.processInfo.environment["MDPRESS_SNAPSHOT_DIR"],
           let png = bitmap.representation(using: .png, properties: [:]) {
            try png.write(to: URL(fileURLWithPath: folder).appendingPathComponent("\(name).png"))
        }
    }

    @MainActor
    private static func wait(_ what: String, until condition: () -> Bool) async throws {
        let deadline = ContinuousClock.now + .seconds(20)
        while !condition() {
            guard ContinuousClock.now < deadline else { throw Failure("Timed out waiting for \(what)") }
            try await Task.sleep(for: .milliseconds(25))
        }
    }

    private static func unwrap<T>(_ value: T?, _ message: String) throws -> T {
        guard let value else { throw Failure(message) }
        return value
    }

    private static func require(_ condition: Bool, _ message: String) throws {
        if !condition { throw Failure(message) }
    }

    private struct Failure: Error, CustomStringConvertible {
        let description: String
        init(_ description: String) { self.description = description }
    }
}
