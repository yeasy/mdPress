import Combine
import SwiftUI

/// Local-only results for the Knowledge Home, independent of the assistant mode.
enum KnowledgeHomeSearch {
    /// Only a new query, folder or index should restart the typing delay.
    struct Request: Equatable {
        let folder: URL?
        let query: String
        let indexID: ObjectIdentifier?

        init(folder: URL?, query: String, index: KnowledgeIndex?) {
            self.folder = folder
            self.query = query.trimmingCharacters(in: .whitespacesAndNewlines)
            self.indexID = index.map(ObjectIdentifier.init)
        }
    }

    struct Result: Identifiable, Sendable {
        let id: Int
        let location: String
        let snippet: String
        let citation: KnowledgeCitation
    }

    typealias IndexProgress = KnowledgeIngestCoordinator.Progress

    /// Ingest emits several updates per file. Keep the latest update even
    /// when a running search is too busy to consume it immediately.
    static func updates(_ progress: Published<IndexProgress>.Publisher) -> AnyPublisher<IndexProgress, Never> {
        progress.removeDuplicates()
            .throttle(for: .milliseconds(400), scheduler: DispatchQueue.main, latest: true)
            .buffer(size: 1, prefetch: .byRequest, whenFull: .dropOldest)
            .eraseToAnyPublisher()
    }

    static func run(_ query: String, in index: KnowledgeIndex) throws -> [Result] {
        try index.search(query, limit: 20).compactMap { match in
            let passage = match.passage
            guard let sourceID = passage.sourceID else { return nil }
            let snippet = match.quote.isEmpty ? String(passage.text.prefix(200)) : match.quote
            return Result(id: passage.id, location: passage.location, snippet: snippet,
                          citation: .init(sourceID: sourceID, path: passage.chapter,
                                          anchor: passage.anchor, page: passage.page, opening: snippet))
        }
    }
}

/// Distinguishes an empty collection from a filter that hides existing items.
enum KnowledgeHomeFilter {
    enum EmptyState: Equatable { case noItems, noMatches }

    static func emptyState(total: Int, visible: Int) -> EmptyState? {
        guard visible == 0 else { return nil }
        return total == 0 ? .noItems : .noMatches
    }
}

/// Search original files first; organized material and maintenance remain separate views.
struct KnowledgeHomeView: View {
    enum SectionTab: String, CaseIterable, Identifiable {
        case search
        case topics
        case recent
        case attention

        var id: String { rawValue }

        var title: String {
            switch self {
            case .search: words("Search Sources", "搜原文")
            case .topics: words("Topics", "主题")
            case .recent: words("Recent Sources", "最近资料")
            case .attention: words("Needs Attention", "待处理")
            }
        }
    }

    @ObservedObject var controller: KnowledgeBaseController
    let openCitation: (KnowledgeCitation) -> Void
    let close: () -> Void

    @State private var tab: SectionTab = .search
    @State private var sourceQuery = ""
    @FocusState private var sourceQueryFocused: Bool
    @State private var sourceSearchResult: (request: KnowledgeHomeSearch.Request, results: [KnowledgeHomeSearch.Result]?)?

    private var sourceSearchRequest: KnowledgeHomeSearch.Request {
        .init(folder: controller.folder, query: sourceQuery, index: controller.index)
    }
    @State private var navigation = KnowledgeHomeNavigation()
    @State private var graphViewports = KnowledgeGraphViewportHistory()
    @State private var topicFilter = ""
    @State private var recentFilter = ""

    private var selectedConcept: KnowledgeConceptPage? {
        guard case .concept(let slug) = navigation.destination else { return nil }
        return controller.snapshot.concepts.first { $0.slug == slug }
    }

    var body: some View {
        VStack(spacing: 0) {
            headerBar
            Divider()
            if let concept = selectedConcept {
                conceptDetail(concept)
            } else if case .graph(let layer) = navigation.destination {
                KnowledgeGraphView(
                    snapshot: controller.snapshot,
                    layer: Binding(get: { layer }, set: { navigation.open(.graph($0)) }),
                    searchFilter: "",
                    viewports: graphViewports,
                    openConcept: { slug in
                        navigation.open(.concept(slug))
                    },
                    openCitation: openCitation
                )
                .id(layer)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 16) {
                        switch tab {
                        case .search: sourceSearchContent
                        case .topics: topicsContent
                        case .recent: recentCardsContent
                        case .attention: attentionContent
                        }
                    }
                    .padding(20)
                    .frame(maxWidth: 920, alignment: .leading)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .background(Color(nsColor: .textBackgroundColor))
        .onChange(of: controller.snapshot) { snapshot in navigation.discardMissing(in: snapshot) }
    }

    // The sections get a row of their own: beside the title, a segmented
    // control that doesn't fit draws over it instead of shrinking.
    private var headerBar: some View {
        VStack(alignment: .leading, spacing: 8) {
            titleRow
            if navigation.destination == nil {
                if tab == .topics || tab == .recent {
                    ViewThatFits(in: .horizontal) {
                        HStack(spacing: 12) { sectionPicker; Spacer(minLength: 0); organizedFilter }
                        VStack(alignment: .leading, spacing: 8) { sectionPicker; organizedFilter }
                    }
                } else {
                    sectionPicker
                }
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
    }

    private var sectionPicker: some View {
        Picker(words("Knowledge view", "项目知识视图"), selection: $tab) {
            ForEach(SectionTab.allCases) { item in
                Text(tabLabel(item)).tag(item)
            }
        }
        .pickerStyle(.segmented)
        .labelsHidden()
        .fixedSize()
    }

    private var organizedFilter: some View {
        let filter = tab == .topics ? $topicFilter : $recentFilter
        let label = tab == .topics
            ? words("Filter topics…", "筛选主题…")
            : words("Filter sources…", "筛选资料…")

        return HStack(spacing: 6) {
            TextField(label, text: filter)
                .textFieldStyle(.roundedBorder)
            if !filter.wrappedValue.isEmpty {
                Button { filter.wrappedValue = "" } label: {
                    Image(systemName: "xmark.circle.fill")
                }
                .buttonStyle(.plain)
                .foregroundStyle(.secondary)
                .accessibilityLabel(words("Clear filter", "清除筛选"))
            }
        }
        .id(tab)
        .frame(width: 180)
        .controlSize(.small)
    }

    private var titleRow: some View {
        HStack(spacing: 12) {
            if navigation.destination != nil {
                Button {
                    navigation.back()
                } label: {
                    Label(words("Back", "返回"), systemImage: "chevron.left")
                }
                .buttonStyle(.borderless)
            } else {
                VStack(alignment: .leading, spacing: 2) {
                    Text(words("Project Knowledge", "项目知识"))
                        .font(.headline)
                    if let folder = controller.folder {
                        Text(folder.lastPathComponent)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .help(folder.path)
                    }
                }
                .lineLimit(1)
            }

            Spacer()

            if tab != .search, controller.record?.mode == .autoOrganize {
                Button {
                    controller.startAutoCompileIfReady()
                } label: {
                    Label(controller.compileProgress.isCompiling
                          ? words("Compiling…", "正在整理…")
                          : words("Compile", "整理"),
                          systemImage: "sparkles")
                }
                .controlSize(.small)
                .disabled(controller.compileProgress.isCompiling)
            }

            Button {
                controller.showsSettingsSheet = true
            } label: {
                Image(systemName: "gearshape")
            }
            .buttonStyle(.borderless)
            .help(words("Knowledge Base Settings", "知识库设置"))

            Button(action: close) {
                Image(systemName: "xmark")
            }
            .buttonStyle(.borderless)
            .help(words("Close Project Knowledge", "关闭项目知识"))
        }
    }

    private func tabLabel(_ item: SectionTab) -> String {
        switch item {
        case .search:
            return item.title
        case .topics:
            let n = controller.snapshot.topics.count
            return n > 0 ? "\(item.title) (\(n))" : item.title
        case .recent:
            let n = controller.snapshot.cards.count
            return n > 0 ? "\(item.title) (\(n))" : item.title
        case .attention:
            let n = controller.healthReport.totalIssueCount
            return n > 0 ? "\(item.title) (\(n))" : item.title
        }
    }

    // MARK: - Search Sources

    private var sourceSearchContent: some View {
        let request = sourceSearchRequest
        return VStack(alignment: .leading, spacing: 12) {
            Text(words("Search original files", "搜原文")).font(.title2.weight(.semibold))
            Text(words("Find a passage in the files in this folder and open its source. Search stays on this Mac.",
                       "在当前文件夹里找段落并打开出处。搜索只在本机运行。"))
                .font(.callout).foregroundStyle(.secondary)
            HStack(spacing: 8) {
                Image(systemName: "magnifyingglass").foregroundStyle(.secondary).accessibilityHidden(true)
                TextField(words("Enter a term or phrase", "输入关键词或短语"), text: $sourceQuery)
                    .textFieldStyle(.roundedBorder)
                    .focused($sourceQueryFocused)
                    .onAppear { sourceQueryFocused = true }
                    .onSubmit {
                        guard let result = sourceSearchResult, result.request == request,
                              let first = result.results?.first else { return }
                        openCitation(first.citation)
                    }
                    .accessibilityLabel(words("Search original files", "搜原文"))
                    .accessibilityHint(words("Press Return to open the first result", "按回车打开第一条结果"))
                    .accessibilityIdentifier("knowledge-source-search")
                if !sourceQuery.isEmpty {
                    Button {
                        sourceQuery = ""
                        sourceQueryFocused = true
                    } label: { Image(systemName: "xmark.circle.fill") }
                        .buttonStyle(.plain).foregroundStyle(.secondary)
                        .accessibilityLabel(words("Clear search", "清除搜索"))
                }
            }
            let progress = controller.progress
            Text(sourceSearchStatus(progress))
                .font(.caption).foregroundStyle(.secondary)
            if !request.query.isEmpty, progress.indexedCount > 0 {
                if controller.index == nil {
                    Text(words("Search is unavailable. Check the knowledge base settings.",
                               "搜索暂不可用，请检查知识库设置。")).foregroundStyle(.secondary)
                } else if let result = sourceSearchResult, result.request == request {
                    if let matches = result.results {
                        if matches.isEmpty {
                            Text(words("No passages found. Try a shorter phrase or a different term.",
                                       "没有找到相关段落。试试更短的短语或换一个词。"))
                                .foregroundStyle(.secondary)
                        } else {
                            ForEach(matches) { match in
                                Button {
                                    openCitation(match.citation)
                                } label: {
                                    HStack(alignment: .top, spacing: 12) {
                                        VStack(alignment: .leading, spacing: 4) {
                                            Text(match.location).font(.callout.weight(.semibold))
                                            Text(match.snippet).font(.callout).foregroundStyle(.secondary).lineLimit(3)
                                        }
                                        Spacer(minLength: 4)
                                        Image(systemName: "arrow.up.right").foregroundStyle(.secondary)
                                            .accessibilityHidden(true)
                                    }
                                    .padding(10)
                                    .frame(maxWidth: .infinity, alignment: .leading)
                                    .background(.quaternary.opacity(0.5), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                                    .contentShape(Rectangle())
                                }
                                .buttonStyle(.plain)
                                .accessibilityHint(words("Opens the original at this passage", "打开原文中的这段内容"))
                            }
                        }
                    } else {
                        Text(words("Search couldn’t finish. Try again with a different term.",
                                   "搜索未能完成，请换个词重试。")).foregroundStyle(.secondary)
                    }
                } else {
                    ProgressView(words("Searching…", "正在搜索…")).controlSize(.small)
                }
            }
        }
        .task(id: request) {
            guard !request.query.isEmpty, let index = controller.index else {
                sourceSearchResult = nil
                return
            }
            try? await Task.sleep(for: .milliseconds(180))
            guard !Task.isCancelled else { return }
            for await progress in KnowledgeHomeSearch.updates(controller.$progress).values {
                guard !Task.isCancelled, request == sourceSearchRequest else { return }
                guard progress.indexedCount > 0 else {
                    sourceSearchResult = nil
                    continue
                }
                let matches = try? await Task.detached(priority: .userInitiated) {
                    try KnowledgeHomeSearch.run(request.query, in: index)
                }.value
                guard !Task.isCancelled, request == sourceSearchRequest else { return }
                sourceSearchResult = (request, matches)
            }
        }
    }

    private func sourceSearchStatus(_ progress: KnowledgeIngestCoordinator.Progress) -> String {
        if progress.isPaused && progress.indexedCount == 0 {
            return words("Indexing is paused. Resume it in Knowledge Base settings to make files searchable.",
                         "索引已暂停。请在知识库设置中继续，才能搜索文件。")
        }
        if progress.indexedCount > 0 {
            return progress.isIngesting
                ? words("\(progress.indexedCount) files searchable · Indexing more files…",
                        "已有 \(progress.indexedCount) 份文件可搜，正在索引其余文件…")
                : words("\(progress.indexedCount) files searchable", "\(progress.indexedCount) 份文件可搜")
        }
        if progress.isIngesting || progress.isOCRRunning {
            return words("Preparing this folder for search…", "正在准备搜索这个文件夹…")
        }
        if progress.isOCRPausedForPower, progress.pendingOCRPages > 0 {
            return words("Scanned pages are waiting for text recognition. Check Needs Attention for details.",
                         "扫描页正在等待文字识别。可在「待处理」查看详情。")
        }
        if progress.failedCount > 0 {
            return words("Some files could not be indexed. Check Needs Attention for details.",
                         "有文件未能索引。请在「待处理」查看详情。")
        }
        return words("No searchable files yet. Add a supported file or check Needs Attention.",
                     "还没有可搜索的文件。可以添加支持的文件，或查看「待处理」。")
    }

    // MARK: - Topics Tab

    @ViewBuilder
    private var topicsContent: some View {
        let query = topicFilter.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let topics = controller.snapshot.topics.filter { topic in
            guard !query.isEmpty else { return true }
            return topic.name.lowercased().contains(query)
                || topic.conceptNames.contains { $0.lowercased().contains(query) }
        }
        let conceptBySlug = Dictionary(uniqueKeysWithValues: controller.snapshot.concepts.map { ($0.slug, $0) })

        switch KnowledgeHomeFilter.emptyState(total: controller.snapshot.topics.count, visible: topics.count) {
        case .noMatches:
            emptyState(
                icon: "magnifyingglass",
                title: words("No matching topics", "没有匹配的主题"),
                detail: words("Try a different topic or concept name.", "试试其他主题或概念名称。")
            )
        case .noItems:
            emptyState(
                icon: "square.grid.2x2",
                title: words("No topics yet", "还没有生成的主题"),
                detail: words("Switch to Auto-organize mode and click Compile to build source cards, concepts, and topics automatically.",
                              "开启「自动整理」模式并点击「整理」，系统会在后台自动归纳主题与概念。")
            )
        case nil:
            ForEach(topics) { topic in
                VStack(alignment: .leading, spacing: 10) {
                    HStack(alignment: .firstTextBaseline) {
                        Text(topic.name)
                            .font(.title3.weight(.semibold))
                        Spacer()
                        Text(words("\(topic.sourceIDs.count) sources", "\(topic.sourceIDs.count) 份资料"))
                            .font(.caption)
                            .foregroundStyle(.secondary)
                        Button {
                            navigation.open(.graph(.topic(topic.id)))
                        } label: {
                            Label(words("Relationships", "关系图"), systemImage: "point.3.connected.trianglepath.dotted")
                                .font(.caption)
                        }
                        .buttonStyle(.borderless)
                        .help(words("Explore this topic’s relationships", "查看此主题的关系"))
                    }
                    if !topic.summary.isEmpty {
                        Text(topic.summary)
                            .font(.callout)
                            .foregroundStyle(.secondary)
                    }
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: 130), spacing: 8)], alignment: .leading, spacing: 8) {
                        ForEach(topic.conceptSlugs.prefix(24), id: \.self) { slug in
                            if let concept = conceptBySlug[slug] {
                                Button {
                                    navigation.open(.concept(concept.slug))
                                } label: {
                                    HStack(spacing: 4) {
                                        Text(concept.name)
                                            .font(.callout)
                                            .lineLimit(1)
                                        Spacer(minLength: 2)
                                        Text("\(concept.sourceIDs.count)")
                                            .font(.caption2.monospacedDigit())
                                            .foregroundStyle(.secondary)
                                    }
                                    .padding(.horizontal, 9)
                                    .padding(.vertical, 5)
                                    .background(Color.primary.opacity(0.05), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }
                }
                .padding(14)
                .background(.quaternary.opacity(0.25), in: RoundedRectangle(cornerRadius: ReaderLook.cornerLarge))
            }
        }
    }

    // MARK: - Recent Compiled Source Cards Tab

    @ViewBuilder
    private var recentCardsContent: some View {
        let query = recentFilter.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let cards = controller.snapshot.cards.filter { card in
            guard !query.isEmpty else { return true }
            return card.title.lowercased().contains(query)
                || card.tags.contains { $0.lowercased().contains(query) }
                || card.summary.contains { $0.text.lowercased().contains(query) }
        }

        switch KnowledgeHomeFilter.emptyState(total: controller.snapshot.cards.count, visible: cards.count) {
        case .noMatches:
            emptyState(
                icon: "magnifyingglass",
                title: words("No matching sources", "没有匹配的资料"),
                detail: words("Clear the filter or try a different term.", "清除筛选，或换一个词试试。")
            )
        case .noItems:
            emptyState(
                icon: "doc.text.magnifyingglass",
                title: words("No compiled source cards yet", "还没有编译好的资料卡"),
                detail: words("Compiled cards will appear here as background compilation completes.",
                              "后台自动编译完成后，每份资料的摘要与要点卡会出现在这里。")
            )
        case nil:
            ForEach(cards) { card in
                VStack(alignment: .leading, spacing: 8) {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Text(card.title)
                            .font(.headline)
                        Text(card.type)
                            .font(.caption2)
                            .padding(.horizontal, 6)
                            .padding(.vertical, 2)
                            .background(Color.accentColor.opacity(0.14), in: Capsule())
                        Spacer()
                        Text(card.primaryPath)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }

                    if !card.tags.isEmpty {
                        HStack(spacing: 6) {
                            ForEach(card.tags.prefix(6), id: \.self) { tag in
                                Text("#\(tag)")
                                    .font(.caption)
                                    .foregroundStyle(.secondary)
                            }
                        }
                    }

                    ForEach(Array(card.summary.enumerated()), id: \.offset) { _, stmt in
                        HStack(alignment: .firstTextBaseline, spacing: 6) {
                            Text("• \(stmt.text)")
                                .font(.callout)
                                .fixedSize(horizontal: false, vertical: true)
                            if let cite = stmt.citations.first {
                                citationButton(cite)
                            }
                        }
                    }
                }
                .padding(14)
                .background(.quaternary.opacity(0.25), in: RoundedRectangle(cornerRadius: ReaderLook.cornerLarge))
            }
        }
    }

    // MARK: - Concept Detail View (with lazy overview & one-click overrides)

    private func conceptDetail(_ concept: KnowledgeConceptPage) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                HStack(alignment: .firstTextBaseline) {
                    VStack(alignment: .leading, spacing: 4) {
                        Text(concept.name)
                            .font(.title2.weight(.semibold))
                        if !concept.aliases.isEmpty {
                            Text(words("Aliases: ", "别名：") + concept.aliases.joined(separator: ", "))
                                .font(.caption)
                                .foregroundStyle(.secondary)
                        }
                    }
                    Spacer()
                    Button {
                        navigation.open(.graph(.concept(concept.slug)))
                    } label: {
                        Label(words("Relationships", "关系图"), systemImage: "point.3.connected.trianglepath.dotted")
                    }
                    .controlSize(.small)
                    if concept.sourceIDs.count >= 2 {
                        Button {
                            controller.reconcileConcept(concept)
                        } label: {
                            Label(controller.isReconcilingConcept
                                  ? words("Reconciling…", "对账中…")
                                  : words("Reconcile", "概念对账"),
                                  systemImage: "arrow.triangle.merge")
                        }
                        .controlSize(.small)
                        .disabled(controller.isReconcilingConcept)

                        Button {
                            controller.checkContradictions(for: concept)
                        } label: {
                            Label(controller.isCheckingContradictions
                                  ? words("Checking…", "检查中…")
                                  : words("Check Conflicts", "检查矛盾"),
                                  systemImage: "exclamationmark.bubble")
                        }
                        .controlSize(.small)
                        .disabled(controller.isCheckingContradictions)
                    }
                    Menu {
                        Button(words("Hide Concept", "隐藏此概念")) {
                            navigation.back()
                            controller.recordOverride(KnowledgeOverride(
                                targetKind: .concept,
                                targetKey: BookWiki.folded(concept.name),
                                action: .hide
                            ))
                        }
                        Button(words("Mark as Incorrect", "标为错误"), role: .destructive) {
                            navigation.back()
                            controller.recordOverride(KnowledgeOverride(
                                targetKind: .concept,
                                targetKey: BookWiki.folded(concept.name),
                                action: .markWrong
                            ))
                        }
                    } label: {
                        Label(words("Correct", "纠错"), systemImage: "flag")
                    }
                    .controlSize(.small)
                }

                if let overview = concept.overview, !overview.isEmpty {
                    VStack(alignment: .leading, spacing: 6) {
                        Text(words("Overview", "综述"))
                            .font(.callout.weight(.semibold))
                        Text(overview)
                            .font(.body)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    .padding(12)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(Color.accentColor.opacity(0.08), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                } else if concept.sourceIDs.count >= 3 {
                    HStack {
                        Text(words("Appears in \(concept.sourceIDs.count) sources.", "出现在 \(concept.sourceIDs.count) 份资料中。"))
                            .font(.callout)
                            .foregroundStyle(.secondary)
                        Spacer()
                        Button {
                            controller.generateOverview(for: concept)
                        } label: {
                            Label(controller.isGeneratingOverview
                                  ? words("Generating…", "正在生成…")
                                  : words("Write AI Overview", "生成 AI 综述"),
                                  systemImage: "sparkles")
                        }
                        .controlSize(.small)
                        .disabled(controller.isGeneratingOverview)
                    }
                    .padding(10)
                    .background(.quaternary.opacity(0.3), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                }

                if !concept.conflicts.isEmpty {
                    VStack(alignment: .leading, spacing: 8) {
                        HStack(spacing: 6) {
                            Image(systemName: "exclamationmark.triangle.fill")
                                .foregroundStyle(Color.orange)
                            Text(words("Conflicts Across Sources", "资料冲突（未自动裁决）"))
                                .font(.callout.weight(.semibold))
                        }
                        ForEach(concept.conflicts) { conflict in
                            VStack(alignment: .leading, spacing: 5) {
                                Text(conflict.explanation)
                                    .font(.callout)
                                    .fixedSize(horizontal: false, vertical: true)
                                HStack(spacing: 8) {
                                    let d1 = conflict.firstSourceDate.map { " (\($0))" } ?? ""
                                    let d2 = conflict.secondSourceDate.map { " (\($0))" } ?? ""
                                    Button("\(conflict.firstSourceTitle)\(d1)") { openCitation(conflict.firstCitation) }
                                        .controlSize(.small)
                                    Text("vs").font(.caption).foregroundStyle(.secondary)
                                    Button("\(conflict.secondSourceTitle)\(d2)") { openCitation(conflict.secondCitation) }
                                        .controlSize(.small)
                                }
                            }
                            .padding(10)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(Color.orange.opacity(0.08), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                        }
                    }
                }

                Text(words("Statements Across Sources", "各资料的说法"))
                    .font(.headline)

                ForEach(Array(concept.entries.enumerated()), id: \.offset) { _, entry in
                    VStack(alignment: .leading, spacing: 6) {
                        HStack(spacing: 6) {
                            Text(entry.sourceTitle)
                                .font(.callout.weight(.medium))
                            if let date = entry.sourceDate, !date.isEmpty {
                                Text(date)
                                    .font(.caption)
                                    .foregroundStyle(.secondary)
                            }
                            if let status = entry.reconciliationStatus {
                                reconciliationBadge(for: entry, status: status)
                            }
                            Spacer()
                            if let cite = entry.statement.citations.first {
                                citationButton(cite)
                            }
                        }
                        Text(entry.statement.text)
                            .font(.callout)
                            .foregroundStyle(.secondary)
                            .strikethrough(entry.reconciliationStatus == .superseded, color: Color.secondary.opacity(0.6))
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    .padding(12)
                    .background(.quaternary.opacity(entry.reconciliationStatus == .superseded ? 0.12 : 0.22),
                                in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                    .opacity(entry.reconciliationStatus == .superseded ? 0.78 : 1.0)
                }
            }
            .padding(20)
            .frame(maxWidth: 860, alignment: .leading)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    // MARK: - Needs Attention & Health Tab

    @ViewBuilder
    private var attentionContent: some View {
        let report = controller.healthReport
        if report.totalIssueCount == 0 {
            emptyState(
                icon: "checkmark.circle",
                title: words("Everything looks good", "暂无待处理项"),
                detail: words("No contradictions, near-duplicates, isolated/stale files, or failed extractions.",
                              "没有疑似矛盾、近似重复、孤立/过期资料或提取失败的文件。")
            )
        } else {
            if !report.contradictions.isEmpty {
                healthSectionHeader(words("Possible Contradictions", "疑似矛盾"), count: report.contradictions.count, icon: "exclamationmark.bubble")
                ForEach(report.contradictions) { conflict in
                    VStack(alignment: .leading, spacing: 6) {
                        Text(conflict.conceptName).font(.callout.weight(.semibold))
                        Text(conflict.explanation).font(.callout).foregroundStyle(.secondary)
                        HStack(spacing: 8) {
                            Button(conflict.firstSourceTitle) { openCitation(conflict.firstCitation) }
                                .controlSize(.small)
                            Text("vs").font(.caption).foregroundStyle(.secondary)
                            Button(conflict.secondSourceTitle) { openCitation(conflict.secondCitation) }
                                .controlSize(.small)
                        }
                    }
                    .padding(12)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(Color.orange.opacity(0.08), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                }
            }

            if !report.nearDuplicates.isEmpty {
                healthSectionHeader(words("Near-Duplicate Files", "近似重复资料"), count: report.nearDuplicates.count, icon: "doc.on.doc")
                ForEach(report.nearDuplicates) { dup in
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(dup.firstPath).font(.callout.weight(.medium))
                            Text(dup.secondPath).font(.caption).foregroundStyle(.secondary)
                        }
                        Spacer()
                        Text(words("SimHash Δ\(dup.distance)", "指纹差异 \(dup.distance)"))
                            .font(.caption2.monospacedDigit())
                            .foregroundStyle(.secondary)
                    }
                    .padding(10)
                    .background(.quaternary.opacity(0.25), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                }
            }

            if !report.attentionEntries.isEmpty {
                healthSectionHeader(words("Extraction & Download Issues", "提取失败与待下载"), count: report.attentionEntries.count, icon: "exclamationmark.triangle")
                ForEach(report.attentionEntries, id: \.sourceID) { item in
                    HStack(alignment: .top, spacing: 10) {
                        Image(systemName: item.status == .pendingDownload ? "icloud.and.arrow.down" : "exclamationmark.triangle")
                            .foregroundStyle(item.status == .pendingDownload ? Color.secondary : Color.orange)
                            .padding(.top, 2)
                        VStack(alignment: .leading, spacing: 3) {
                            Text(item.primaryPath ?? item.sourceID).font(.callout.weight(.medium))
                            Text(item.errorMessage ?? item.status.rawValue).font(.caption).foregroundStyle(.secondary)
                        }
                        Spacer()
                    }
                    .padding(10)
                    .background(.quaternary.opacity(0.25), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                }
            }

            if !report.staleSources.isEmpty {
                healthSectionHeader(words("Pending / Stale Compilation", "待编译或已过期"), count: report.staleSources.count, icon: "arrow.triangle.2.circlepath")
                ForEach(report.staleSources.prefix(30)) { item in
                    HStack {
                        Text(item.title).font(.callout)
                        Spacer()
                        Text(item.path).font(.caption).foregroundStyle(.secondary).lineLimit(1).truncationMode(.middle)
                    }
                    .padding(.horizontal, 10)
                    .padding(.vertical, 6)
                    .background(.quaternary.opacity(0.18), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                }
            }

            if !report.isolatedSources.isEmpty {
                healthSectionHeader(words("Isolated Sources", "孤立资料（无共同概念）"), count: report.isolatedSources.count, icon: "circle.dotted")
                ForEach(report.isolatedSources.prefix(30)) { item in
                    HStack {
                        Text(item.title).font(.callout)
                        Spacer()
                        Text(item.path).font(.caption).foregroundStyle(.secondary).lineLimit(1).truncationMode(.middle)
                    }
                    .padding(.horizontal, 10)
                    .padding(.vertical, 6)
                    .background(.quaternary.opacity(0.18), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                }
            }
        }
    }

    private func healthSectionHeader(_ title: String, count: Int, icon: String) -> some View {
        HStack(spacing: 6) {
            Image(systemName: icon).foregroundStyle(.secondary)
            Text("\(title) (\(count))").font(.headline)
        }
        .padding(.top, 4)
    }

    @ViewBuilder
    private func reconciliationBadge(for entry: KnowledgeConceptPage.Entry,
                                     status: KnowledgeConceptPage.Entry.ReconciliationStatus) -> some View {
        switch status {
        case .superseded:
            let by = entry.supersededByTitle ?? words("newer source", "较新资料")
            let dateSuffix = entry.supersededByDate.map { " (\($0))" } ?? ""
            Text(words("Superseded by \(by)\(dateSuffix)", "已被 \(by)\(dateSuffix) 取代"))
                .font(.caption2)
                .foregroundStyle(Color.secondary)
                .padding(.horizontal, 6)
                .padding(.vertical, 2)
                .background(Color.secondary.opacity(0.14), in: Capsule())
        case .conflict:
            Text(words("Conflict", "冲突"))
                .font(.caption2.weight(.medium))
                .foregroundStyle(Color.orange)
                .padding(.horizontal, 6)
                .padding(.vertical, 2)
                .background(Color.orange.opacity(0.14), in: Capsule())
        case .supplements:
            Text(words("Supplements", "补充"))
                .font(.caption2)
                .foregroundStyle(Color.accentColor)
                .padding(.horizontal, 6)
                .padding(.vertical, 2)
                .background(Color.accentColor.opacity(0.12), in: Capsule())
        case .same:
            Text(words("Corroborated", "一致"))
                .font(.caption2)
                .foregroundStyle(Color.secondary)
                .padding(.horizontal, 6)
                .padding(.vertical, 2)
                .background(Color.secondary.opacity(0.10), in: Capsule())
        }
    }

    private func citationButton(_ cite: KnowledgeCitation) -> some View {
        Button {
            openCitation(cite)
        } label: {
            let label = cite.page.map { words("p. \($0)", "第 \($0) 页") } ?? words("Source", "原文")
            Text(label)
                .font(.caption2.weight(.medium))
                .padding(.horizontal, 6)
                .padding(.vertical, 2)
                .background(Color.accentColor.opacity(0.14), in: Capsule())
        }
        .buttonStyle(.plain)
    }

    private func emptyState(icon: String, title: String, detail: String) -> some View {
        VStack(spacing: 10) {
            Image(systemName: icon)
                .font(.system(size: ReaderLook.size32, weight: .light))
                .foregroundStyle(.secondary)
            Text(title).font(.headline)
            Text(detail)
                .font(.callout)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .frame(maxWidth: 420)
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, 48)
    }
}

// MARK: - Interactive Tiered Knowledge Graph View (§5.9)

/// The neighborhood of one topic or concept, opened from that topic or concept: the item and
/// its direct neighbors (at most `KnowledgeMapProjection.focusedNodeLimit` nodes).
struct KnowledgeGraphView: View {
    let snapshot: KnowledgeSnapshot
    @Binding var layer: KnowledgeMapProjection.Layer
    let searchFilter: String
    let viewports: KnowledgeGraphViewportHistory
    let openConcept: (String) -> Void
    let openCitation: (KnowledgeCitation) -> Void

    @State private var selectedNodeID: String?
    @State private var hoveredNodeID: String?
    @State private var zoom: CGFloat

    init(snapshot: KnowledgeSnapshot, layer: Binding<KnowledgeMapProjection.Layer>, searchFilter: String,
         viewports: KnowledgeGraphViewportHistory, openConcept: @escaping (String) -> Void,
         openCitation: @escaping (KnowledgeCitation) -> Void) {
        self.snapshot = snapshot
        self._layer = layer
        self.searchFilter = searchFilter
        self.viewports = viewports
        self.openConcept = openConcept
        self.openCitation = openCitation
        self._zoom = State(initialValue: viewports[layer.wrappedValue.viewportKey]?.zoom ?? 1)
    }

    private var projection: BookKnowledgeMap {
        KnowledgeMapProjection.project(snapshot, layer: layer)
    }

    private var conceptBySlug: [String: KnowledgeConceptPage] {
        Dictionary(uniqueKeysWithValues: snapshot.concepts.map { ($0.slug, $0) })
    }

    private var cardByID: [String: KnowledgeSourceCard] {
        Dictionary(uniqueKeysWithValues: snapshot.cards.map { ($0.id, $0) })
    }

    private var topicByID: [String: KnowledgeTopicPage] {
        Dictionary(uniqueKeysWithValues: snapshot.topics.map { ($0.id, $0) })
    }

    private var relationConfidenceByEdge: [String: KnowledgeRelationConfidence] {
        var map: [String: KnowledgeRelationConfidence] = [:]
        for rel in snapshot.relations {
            let key = "\(rel.subjectSlug)|\(rel.objectSlug)|\(rel.predicate.rawValue)"
            map[key] = rel.confidence
        }
        return map
    }

    var body: some View {
        let map = projection
        if map.concepts.isEmpty {
            VStack(spacing: 10) {
                Image(systemName: "point.3.connected.trianglepath.dotted")
                    .font(.system(size: ReaderLook.size32, weight: .light))
                    .foregroundStyle(.secondary)
                Text(words("No sources graph yet", "还没有可展示的资料图谱"))
                    .font(.headline)
                Text(words("Compile sources in Auto-organize mode to build topics, concepts, and semantic links.",
                           "在「自动整理」模式下完成编译后，这里会自动呈现主题、概念与语义关联图谱。"))
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                    .frame(maxWidth: 420)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .padding(32)
        } else {
            let layout = Self.computeLayout(map: map, layer: layer)
            let filterQuery = searchFilter.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            let confidenceLookup = relationConfidenceByEdge
            let activeNodeID = selectedNodeID.flatMap { id in map.concepts.contains(where: { $0.id == id }) ? id : nil }

            VStack(spacing: 0) {
                toolbarBar(map: map)
                Divider()
                let key = layer.viewportKey
                let canvas = CGSize(width: max(680, layout.size.width * zoom),
                                    height: max(460, layout.size.height * zoom))
                KnowledgeGraphViewport(
                    canvas: canvas, zoom: zoom,
                    startingCenter: viewports[key]?.center ?? layer.focusNodeID.flatMap { layout.positions[$0] },
                    onPosition: { viewports.remember($0, for: key) },
                    content: ZStack(alignment: .topLeading) {
                        edgesCanvas(
                            map: map,
                            layout: layout,
                            activeNodeID: activeNodeID,
                            labeledNodeID: hoveredNodeID ?? activeNodeID,
                            confidenceLookup: confidenceLookup
                        )
                        ForEach(map.concepts) { node in
                            if let pos = layout.positions[node.id] {
                                nodePill(
                                    node: node,
                                    isSelected: activeNodeID == node.id,
                                    isDimmed: isNodeDimmed(node, filter: filterQuery, activeNodeID: activeNodeID, map: map)
                                )
                                .onHover { inside in
                                    if inside {
                                        hoveredNodeID = node.id
                                    } else if hoveredNodeID == node.id {
                                        hoveredNodeID = nil
                                    }
                                }
                                .position(x: pos.x * zoom, y: pos.y * zoom)
                                .onTapGesture(count: 2) {
                                    handleDoubleTap(node)
                                }
                                .onTapGesture(count: 1) {
                                    selectedNodeID = (selectedNodeID == node.id) ? nil : node.id
                                }
                            }
                        }
                    }
                    .frame(width: canvas.width, height: canvas.height, alignment: .topLeading)
                )
                .frame(maxWidth: .infinity, maxHeight: .infinity)

                if let activeNodeID, let node = map.concepts.first(where: { $0.id == activeNodeID }) {
                    Divider()
                    inspectorBar(for: node)
                }
            }
        }
    }

    // MARK: - Breadcrumb & Zoom Toolbar

    private func toolbarBar(map: BookKnowledgeMap) -> some View {
        HStack(spacing: 8) {
            // Breadcrumb drill-down trail
            HStack(spacing: 4) {
                if case .topic(let tid) = layer, let topic = topicByID[tid] {
                    Text(topic.name)
                        .font(.callout.weight(.semibold))
                        .lineLimit(1)
                } else if case .concept(let slug) = layer, let concept = conceptBySlug[slug] {
                    if let parentTopic = snapshot.topics.first(where: { $0.conceptSlugs.contains(slug) }) {
                        Button {
                            layer = .topic(parentTopic.id)
                        } label: {
                            Text(parentTopic.name)
                                .font(.callout)
                                .lineLimit(1)
                        }
                        .buttonStyle(.borderless)
                        Image(systemName: "chevron.right").font(.caption2).foregroundStyle(.secondary)
                    }
                    Text(concept.name)
                        .font(.callout.weight(.semibold))
                        .lineLimit(1)
                }
            }

            Spacer()

            Text(words("\(map.concepts.count) nodes · \(map.edges.count) links",
                       "\(map.concepts.count) 节点 · \(map.edges.count) 关联"))
                .font(.caption)
                .foregroundStyle(.secondary)

            HStack(spacing: 4) {
                Button {
                    zoom = max(0.6, zoom - 0.15)
                } label: {
                    Image(systemName: "minus.magnifyingglass")
                }
                .buttonStyle(.borderless)
                .help(words("Zoom Out", "缩小"))

                Button {
                    zoom = 1.0
                } label: {
                    Text("\(Int(round(zoom * 100)))%")
                        .font(.caption.monospacedDigit())
                        .frame(minWidth: 36)
                }
                .buttonStyle(.borderless)
                .help(words("Reset Zoom", "重置缩放"))

                Button {
                    zoom = min(1.8, zoom + 0.15)
                } label: {
                    Image(systemName: "plus.magnifyingglass")
                }
                .buttonStyle(.borderless)
                .help(words("Zoom In", "放大"))
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 8)
        .background(Color.primary.opacity(0.02))
    }

    // MARK: - Edges Canvas

    private func edgesCanvas(map: BookKnowledgeMap,
                             layout: GraphLayout,
                             activeNodeID: String?,
                             labeledNodeID: String?,
                             confidenceLookup: [String: KnowledgeRelationConfidence]) -> some View {
        Canvas { context, _ in
            for edge in map.edges {
                guard let rawA = layout.positions[edge.source],
                      let rawB = layout.positions[edge.target] else { continue }
                let a = CGPoint(x: rawA.x * zoom, y: rawA.y * zoom)
                let b = CGPoint(x: rawB.x * zoom, y: rawB.y * zoom)
                let touchesActive = activeNodeID != nil && (edge.source == activeNodeID || edge.target == activeNodeID)
                let dimmed = activeNodeID != nil && !touchesActive

                if let predicate = edge.kind.semanticPredicate {
                    let sSlug = edge.source.replacingOccurrences(of: "concept:", with: "")
                    let oSlug = edge.target.replacingOccurrences(of: "concept:", with: "")
                    let confidence = confidenceLookup["\(sSlug)|\(oSlug)|\(predicate.rawValue)"] ?? .inferred
                    let mid = CGPoint(x: (a.x + b.x) / 2, y: (a.y + b.y) / 2)
                    let dx = b.x - a.x
                    let dy = b.y - a.y
                    let len = max(1, hypot(dx, dy))
                    let curveOffset: CGFloat = min(28, len * 0.14)
                    let control = CGPoint(x: mid.x - dy / len * curveOffset, y: mid.y + dx / len * curveOffset)

                    var path = Path()
                    path.move(to: a)
                    path.addQuadCurve(to: b, control: control)

                    let baseColor: Color = confidence == .ambiguous ? Color.orange : Color.accentColor
                    let strokeColor = baseColor.opacity(dimmed ? 0.15 : (touchesActive ? 0.92 : 0.55))
                    let lineWidth: CGFloat = touchesActive ? 2.2 : 1.4
                    if confidence == .ambiguous {
                        context.stroke(path, with: .color(strokeColor), style: StrokeStyle(lineWidth: lineWidth, dash: [5, 4]))
                    } else {
                        context.stroke(path, with: .color(strokeColor), lineWidth: lineWidth)
                    }

                    // Relation names only for the node under the pointer (or the selected one):
                    // labels on every edge at once are what made the graph unreadable.
                    if let labeledNodeID, edge.source == labeledNodeID || edge.target == labeledNodeID {
                        let labelPt = CGPoint(
                            x: 0.25 * a.x + 0.5 * control.x + 0.25 * b.x,
                            y: 0.25 * a.y + 0.5 * control.y + 0.25 * b.y
                        )
                        let label = Text(predicate.label(incoming: false))
                            .font(.system(size: ReaderLook.size9, weight: touchesActive ? .semibold : .regular))
                            .foregroundColor(dimmed ? Color.secondary.opacity(0.4) : baseColor)
                        context.draw(label, at: labelPt, anchor: .center)
                    }
                } else {
                    var path = Path()
                    path.move(to: a)
                    path.addLine(to: b)
                    let opacity: Double = dimmed ? 0.08 : (touchesActive ? 0.55 : 0.22)
                    if edge.kind == .reference {
                        context.stroke(path, with: .color(Color.secondary.opacity(opacity)),
                                       style: StrokeStyle(lineWidth: touchesActive ? 1.5 : 1.0, dash: [3, 3]))
                    } else {
                        context.stroke(path, with: .color(Color.secondary.opacity(opacity)),
                                       lineWidth: touchesActive ? 1.6 : 1.0)
                    }
                }
            }
        }
        .allowsHitTesting(false)
    }

    // MARK: - Node Pills

    private func nodePill(node: BookKnowledgeMap.Concept, isSelected: Bool, isDimmed: Bool) -> some View {
        let isTopicHub = node.id.hasPrefix("topic:")
        let isDocument = node.id.hasPrefix("doc:") || node.kind == .document
        let isFocusedConcept = (layer == .concept(node.id.replacingOccurrences(of: "concept:", with: "")))

        let iconName: String = isTopicHub ? "square.grid.2x2.fill" : (isDocument ? "doc.text" : "circle.hexagongrid")
        let fill: Color = {
            if isTopicHub || isFocusedConcept { return Color.accentColor.opacity(isSelected ? 0.28 : 0.16) }
            if isDocument { return Color(nsColor: .controlBackgroundColor) }
            return Color(nsColor: .windowBackgroundColor)
        }()
        let border: Color = {
            if isSelected { return Color.accentColor }
            if isTopicHub || isFocusedConcept { return Color.accentColor.opacity(0.55) }
            return Color.primary.opacity(0.16)
        }()
        let iconColor: Color = (isTopicHub || isFocusedConcept) ? Color.accentColor : Color.secondary

        return HStack(spacing: 5) {
            Image(systemName: iconName)
                .font(.system(size: ReaderLook.size12, weight: .semibold))
                .foregroundStyle(iconColor)
            Text(node.title)
                .font(.system(size: ReaderLook.size12,
                              weight: (isTopicHub || isFocusedConcept) ? .semibold : .medium))
                .lineLimit(1)
                .frame(maxWidth: isTopicHub ? 160 : 135, alignment: .leading)
            if node.mentions > 0 && !isDocument {
                Text("\(node.mentions)")
                    .font(.system(size: ReaderLook.size9, weight: .medium).monospacedDigit())
                    .foregroundStyle(.secondary)
                    .padding(.horizontal, 4)
                    .padding(.vertical, 1)
                    .background(Color.primary.opacity(0.06), in: Capsule())
            }
        }
        .padding(.horizontal, isTopicHub ? 10 : 8)
        .padding(.vertical, isTopicHub ? 6 : 4)
        .background(fill, in: RoundedRectangle(cornerRadius: isDocument ? ReaderLook.cornerMedium : ReaderLook.cornerLarge))
        .overlay(
            RoundedRectangle(cornerRadius: isDocument ? ReaderLook.cornerMedium : ReaderLook.cornerLarge)
                .stroke(border, lineWidth: isSelected ? 2 : 1)
        )
        .shadow(color: Color.black.opacity(isSelected ? 0.14 : 0.06), radius: isSelected ? 5 : 2, y: 1)
        .opacity(isDimmed ? 0.28 : 1.0)
        .help(nodeTooltip(for: node))
    }

    private func nodeTooltip(for node: BookKnowledgeMap.Concept) -> String {
        if node.id.hasPrefix("topic:") {
            return words("Click to inspect · Double-click to drill into topic", "单击查看详情 · 双击钻取此主题")
        }
        if node.id.hasPrefix("doc:") {
            return words("Click to inspect · Double-click to open source", "单击查看详情 · 双击打开原文")
        }
        return words("Click to inspect · Double-click to focus neighborhood", "单击查看详情 · 双击聚焦概念邻域")
    }

    private func isNodeDimmed(_ node: BookKnowledgeMap.Concept,
                              filter: String,
                              activeNodeID: String?,
                              map: BookKnowledgeMap) -> Bool {
        if !filter.isEmpty {
            let matchesTitle = node.title.lowercased().contains(filter)
            let matchesAlias = node.aliases.contains { $0.lowercased().contains(filter) }
            if !matchesTitle && !matchesAlias { return true }
        }
        if let activeNodeID, activeNodeID != node.id {
            let connected = map.edges.contains {
                ($0.source == activeNodeID && $0.target == node.id)
                || ($0.target == activeNodeID && $0.source == node.id)
            }
            return !connected
        }
        return false
    }

    private func handleDoubleTap(_ node: BookKnowledgeMap.Concept) {
        if node.id.hasPrefix("topic:") {
            let tid = String(node.id.dropFirst("topic:".count))
            layer = .topic(tid)
        } else if node.id.hasPrefix("concept:") {
            let slug = String(node.id.dropFirst("concept:".count))
            if case .concept(let current) = layer, current == slug {
                openConcept(slug)
            } else {
                layer = .concept(slug)
            }
        } else if node.id.hasPrefix("doc:") {
            let sourceID = String(node.id.dropFirst("doc:".count))
            if let cite = bestCitation(forSourceID: sourceID) {
                openCitation(cite)
            }
        }
    }

    private func bestCitation(forSourceID sourceID: String) -> KnowledgeCitation? {
        if case .concept(let slug) = layer,
           let concept = conceptBySlug[slug],
           let entry = concept.entries.first(where: { $0.sourceID == sourceID }),
           let cite = entry.statement.citations.first {
            return cite
        }
        if let card = cardByID[sourceID] {
            if let cite = card.summary.first?.citations.first { return cite }
            return KnowledgeCitation(sourceID: card.id, path: card.primaryPath, anchor: nil, page: nil, opening: card.title)
        }
        return nil
    }

    // MARK: - Bottom Inspector Bar

    @ViewBuilder
    private func inspectorBar(for node: BookKnowledgeMap.Concept) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .center, spacing: 8) {
                if node.id.hasPrefix("topic:") {
                    let tid = String(node.id.dropFirst("topic:".count))
                    Text(words("Topic", "主题"))
                        .font(.caption2.weight(.semibold))
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(Color.accentColor.opacity(0.16), in: Capsule())
                    Text(node.title).font(.headline)
                    Spacer()
                    Button {
                        layer = .topic(tid)
                    } label: {
                        Label(words("Drill Into Topic", "钻取主题"), systemImage: "arrow.down.right.circle")
                    }
                    .controlSize(.small)
                } else if node.id.hasPrefix("concept:") {
                    let slug = String(node.id.dropFirst("concept:".count))
                    Text(words("Concept", "概念"))
                        .font(.caption2.weight(.semibold))
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(Color.accentColor.opacity(0.14), in: Capsule())
                    Text(node.title).font(.headline)
                    if !node.aliases.isEmpty {
                        Text(node.aliases.joined(separator: " / "))
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                    }
                    Spacer()
                    if layer != .concept(slug) {
                        Button {
                            layer = .concept(slug)
                        } label: {
                            Label(words("Focus Neighborhood", "聚焦邻域"), systemImage: "scope")
                        }
                        .controlSize(.small)
                    }
                    Button {
                        openConcept(slug)
                    } label: {
                        Label(words("Open Concept", "查看详情"), systemImage: "doc.text.magnifyingglass")
                    }
                    .controlSize(.small)
                } else if node.id.hasPrefix("doc:") {
                    let sourceID = String(node.id.dropFirst("doc:".count))
                    Text(words("Source", "资料"))
                        .font(.caption2.weight(.semibold))
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(Color.secondary.opacity(0.16), in: Capsule())
                    Text(node.title).font(.headline)
                    Spacer()
                    if let cite = bestCitation(forSourceID: sourceID) {
                        Button {
                            openCitation(cite)
                        } label: {
                            Label(words("Open Source", "打开原文"), systemImage: "arrow.up.right.square")
                        }
                        .controlSize(.small)
                    }
                }
            }

            // Contextual body: summary, relations, or clickable citations
            if node.id.hasPrefix("topic:") {
                let tid = String(node.id.dropFirst("topic:".count))
                if let topic = topicByID[tid] {
                    Text(topic.summary)
                        .font(.callout)
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                }
            } else if node.id.hasPrefix("concept:") {
                let slug = String(node.id.dropFirst("concept:".count))
                if let concept = conceptBySlug[slug] {
                    if let overview = concept.overview, !overview.isEmpty {
                        Text(overview)
                            .font(.callout)
                            .foregroundStyle(.secondary)
                            .lineLimit(2)
                    } else if let first = concept.entries.first {
                        Text(first.statement.text)
                            .font(.callout)
                            .foregroundStyle(.secondary)
                            .lineLimit(2)
                    }
                    let related = snapshot.relations.filter { $0.subjectSlug == slug || $0.objectSlug == slug }
                    if !related.isEmpty {
                        ScrollView(.horizontal, showsIndicators: false) {
                            HStack(spacing: 6) {
                                ForEach(related.prefix(8), id: \.key) { rel in
                                    let relation = rel.relativeTo(slug)
                                    Button {
                                        layer = .concept(relation.targetSlug)
                                    } label: {
                                        HStack(spacing: 6) {
                                            Text(relation.title)
                                                .font(.caption)
                                            Text(rel.provenanceLabel)
                                                .font(.caption2)
                                                .foregroundStyle(.secondary)
                                        }
                                        .padding(.horizontal, 7)
                                        .padding(.vertical, 3)
                                        .background(Color.primary.opacity(0.05), in: Capsule())
                                    }
                                    .buttonStyle(.plain)
                                }
                            }
                        }
                    }
                    if !concept.entries.isEmpty {
                        ScrollView(.horizontal, showsIndicators: false) {
                            HStack(spacing: 6) {
                                ForEach(concept.entries.prefix(6), id: \.sourceID) { entry in
                                    if let cite = entry.statement.citations.first {
                                        Button {
                                            openCitation(cite)
                                        } label: {
                                            let pageSuffix = cite.page.map { " p.\($0)" } ?? ""
                                            Text("\(entry.sourceTitle)\(pageSuffix)")
                                                .font(.caption)
                                                .padding(.horizontal, 7)
                                                .padding(.vertical, 3)
                                                .background(Color.accentColor.opacity(0.12), in: Capsule())
                                        }
                                        .buttonStyle(.plain)
                                    }
                                }
                            }
                        }
                    }
                }
            } else if node.id.hasPrefix("doc:") {
                let sourceID = String(node.id.dropFirst("doc:".count))
                if let card = cardByID[sourceID] {
                    Text(card.summary.first?.text ?? card.primaryPath)
                        .font(.callout)
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                }
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .background(Color.primary.opacity(0.025))
    }

    // MARK: - Deterministic Tiered 2D Layout

    private struct GraphLayout {
        let positions: [String: CGPoint]
        let size: CGSize
    }

    private static func computeLayout(map: BookKnowledgeMap, layer: KnowledgeMapProjection.Layer) -> GraphLayout {
        var positions: [String: CGPoint] = [:]

        switch layer {
        case .topics:
            let topics = map.concepts.filter { $0.id.hasPrefix("topic:") }
            let concepts = map.concepts.filter { $0.id.hasPrefix("concept:") }
            var childrenByTopic: [String: [BookKnowledgeMap.Concept]] = [:]
            var attached = Set<String>()
            let conceptByID = Dictionary(uniqueKeysWithValues: concepts.map { ($0.id, $0) })

            for edge in map.edges where edge.kind == .contains {
                if let child = conceptByID[edge.source], attached.insert(child.id).inserted {
                    childrenByTopic[edge.target, default: []].append(child)
                }
            }

            let count = max(1, topics.count)
            let cols = max(1, Int(ceil(sqrt(Double(count)))))
            let rows = Int(ceil(Double(count) / Double(cols)))
            let cellW: CGFloat = 340
            let cellH: CGFloat = 270
            let padX: CGFloat = 180
            let padY: CGFloat = 150

            for (idx, topic) in topics.enumerated() {
                let row = idx / cols
                let col = idx % cols
                let cx = padX + CGFloat(col) * cellW
                let cy = padY + CGFloat(row) * cellH
                positions[topic.id] = CGPoint(x: cx, y: cy)

                let members = childrenByTopic[topic.id] ?? []
                let radiusX: CGFloat = min(135, 78 + CGFloat(members.count) * 7)
                let radiusY: CGFloat = min(98, 62 + CGFloat(members.count) * 5)
                for (mIdx, member) in members.enumerated() {
                    let angle = (2 * .pi * Double(mIdx) / Double(max(1, members.count))) - .pi / 2
                    positions[member.id] = CGPoint(
                        x: cx + cos(angle) * radiusX,
                        y: cy + sin(angle) * radiusY
                    )
                }
            }

            // Place any unattached concepts in a bottom strip.
            let unattached = concepts.filter { !attached.contains($0.id) }
            let baseY = padY + CGFloat(rows) * cellH
            for (uIdx, concept) in unattached.enumerated() {
                positions[concept.id] = CGPoint(x: 140 + CGFloat(uIdx % 5) * 180, y: baseY + CGFloat(uIdx / 5) * 54)
            }
            let totalW = padX * 2 + CGFloat(max(0, cols - 1)) * cellW
            let totalH = padY * 2 + CGFloat(max(0, rows - 1)) * cellH + (unattached.isEmpty ? 0 : 120)
            return GraphLayout(positions: positions, size: CGSize(width: max(760, totalW), height: max(520, totalH)))

        case .topic:
            let concepts = map.concepts.filter { $0.id.hasPrefix("concept:") }
            let docs = map.concepts.filter { $0.id.hasPrefix("doc:") }
            let innerR: CGFloat = max(130, min(260, CGFloat(concepts.count) * 14))
            let outerR: CGFloat = innerR + (docs.isEmpty ? 0 : max(125, min(190, CGFloat(docs.count) * 9)))
            // Pills are much wider than tall: stretch the ring sideways so neighbors near
            // the top and bottom don't sit on top of each other.
            let widen: CGFloat = 1.6
            let cx = outerR * widen + 170
            let cy = outerR + 130

            var conceptAngle: [String: Double] = [:]
            if let hub = map.concepts.first(where: { $0.id.hasPrefix("topic:") }) {
                positions[hub.id] = CGPoint(x: cx, y: cy)
            }
            if concepts.count == 1 && !map.concepts.contains(where: { $0.id.hasPrefix("topic:") }) {
                positions[concepts[0].id] = CGPoint(x: cx, y: cy)
                conceptAngle[concepts[0].id] = 0
            } else {
                for (idx, concept) in concepts.enumerated() {
                    let angle = (2 * .pi * Double(idx) / Double(max(1, concepts.count))) - .pi / 2
                    conceptAngle[concept.id] = angle
                    positions[concept.id] = CGPoint(
                        x: cx + cos(angle) * innerR * widen,
                        y: cy + sin(angle) * innerR * 0.84
                    )
                }
            }

            // Order document nodes by the average angle of citing concepts to minimize crossings.
            let sortedDocs = docs.sorted { lhs, rhs in
                let la = averageAngle(forDoc: lhs.id, edges: map.edges, conceptAngle: conceptAngle)
                let ra = averageAngle(forDoc: rhs.id, edges: map.edges, conceptAngle: conceptAngle)
                return la != ra ? la < ra : lhs.id < rhs.id
            }
            for (idx, doc) in sortedDocs.enumerated() {
                let angle = (2 * .pi * Double(idx) / Double(max(1, sortedDocs.count))) - .pi / 2
                positions[doc.id] = CGPoint(
                    x: cx + cos(angle) * outerR * widen,
                    y: cy + sin(angle) * outerR * 0.84
                )
            }
            return GraphLayout(positions: positions, size: CGSize(width: cx * 2, height: cy * 2))

        case .concept(let slug):
            let focusID = "concept:\(slug)"
            let neighbors = map.concepts.filter { $0.id.hasPrefix("concept:") && $0.id != focusID }
            let docs = map.concepts.filter { $0.id.hasPrefix("doc:") }
            let innerR: CGFloat = neighbors.isEmpty ? 0 : max(150, min(220, CGFloat(neighbors.count) * 26))
            let outerR: CGFloat = (neighbors.isEmpty ? 165 : innerR + 130)
            let cx = outerR + 170
            let cy = outerR + 125

            positions[focusID] = CGPoint(x: cx, y: cy)
            for (idx, nb) in neighbors.enumerated() {
                let angle = (2 * .pi * Double(idx) / Double(max(1, neighbors.count))) - .pi / 2
                positions[nb.id] = CGPoint(
                    x: cx + cos(angle) * innerR,
                    y: cy + sin(angle) * innerR * 0.82
                )
            }
            for (idx, doc) in docs.enumerated() {
                let angle = (2 * .pi * Double(idx) / Double(max(1, docs.count))) - .pi / 2 + 0.2
                positions[doc.id] = CGPoint(
                    x: cx + cos(angle) * outerR,
                    y: cy + sin(angle) * outerR * 0.82
                )
            }
            return GraphLayout(positions: positions, size: CGSize(width: cx * 2, height: cy * 2))
        }
    }

    private static func averageAngle(forDoc docID: String,
                                     edges: [BookKnowledgeMap.Edge],
                                     conceptAngle: [String: Double]) -> Double {
        let angles = edges.compactMap { edge -> Double? in
            if edge.target == docID { return conceptAngle[edge.source] }
            if edge.source == docID { return conceptAngle[edge.target] }
            return nil
        }
        guard !angles.isEmpty else { return 0 }
        let sumSin = angles.reduce(0.0) { $0 + sin($1) }
        let sumCos = angles.reduce(0.0) { $0 + cos($1) }
        return atan2(sumSin, sumCos)
    }
}
