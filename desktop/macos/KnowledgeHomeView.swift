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
        try index.searchVersions(query, limit: 20).compactMap { match in
            let passage = match.passage
            guard let sourceID = passage.sourceID else { return nil }
            let snippet = match.quote.isEmpty ? String(passage.text.prefix(200)) : match.quote
            return Result(id: passage.id, location: passage.location, snippet: snippet,
                          citation: .init(sourceID: sourceID, path: passage.chapter,
                                          anchor: passage.anchor, page: passage.page, opening: snippet))
        }
    }

    /// What was organized under these words: concepts by any of their names,
    /// sources by title or tag. Passages cover the rest of the text.
    static func organized(_ query: String, in snapshot: KnowledgeSnapshot) -> (concepts: [KnowledgeConceptPage], cards: [KnowledgeSourceCard]) {
        let needle = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !needle.isEmpty else { return ([], []) }
        let concepts = snapshot.concepts.lazy.filter { ([$0.name] + $0.aliases).contains { $0.localizedCaseInsensitiveContains(needle) } }
        let cards = snapshot.cards.lazy.filter { ([$0.title] + $0.tags).contains { $0.localizedCaseInsensitiveContains(needle) } }
        return (Array(concepts.prefix(8)), Array(cards.prefix(5)))
    }
}

/// How Project Knowledge and the document share the window.
struct KnowledgeHomeLayout: Equatable {
    static let minimumDocument = 420.0
    static let widthRange = 360.0...900.0

    let isBeside: Bool
    let width: Double

    /// `chosen` is the width the reader dragged to, or zero.
    init(available: Double, chosen: Double) {
        isBeside = available >= Self.minimumDocument + Self.widthRange.lowerBound
        let usual = min(max(available * 0.36, 400), 560)
        let limit = min(Self.widthRange.upperBound, available - Self.minimumDocument)
        width = max(Self.widthRange.lowerBound, min(chosen > 0 ? chosen : usual, limit))
    }
}

/// Lists that grow while someone reads them: what is shown keeps its place.
enum KnowledgeHomeOrder {
    static func keeping(_ shown: [String], in current: [String]) -> [String] {
        let currentIDs = Set(current), shownIDs = Set(shown)
        return shown.filter(currentIDs.contains) + current.filter { !shownIDs.contains($0) }
    }
}

/// In a window too narrow for both, the way from one to the other: always in
/// the same place, so going back and forth is a click without moving.
struct KnowledgeReturnBar: View {
    let title: String
    let back: () -> Void
    var close: (() -> Void)?

    var body: some View {
        HStack {
            Button(action: back) {
                Label(title, systemImage: "chevron.left").contentShape(Rectangle())
            }
            Spacer()
            if let close {
                Button(action: close) { Image(systemName: "xmark") }
                    .help(words("Close Project Knowledge", "关闭项目知识"))
                    .accessibilityLabel(words("Close Project Knowledge", "关闭项目知识"))
            }
        }
        .buttonStyle(.borderless)
        .font(.callout)
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
    }
}

/// The line between the document and Project Knowledge: drag it to share the
/// window out, double-click it for the usual width.
struct KnowledgeHomeEdge: View {
    let width: Double
    @Binding var chosen: Double
    @State private var start: Double?
    @State private var hovering = false

    var body: some View {
        Color(nsColor: .separatorColor)
            .frame(width: 1)
            .frame(maxHeight: .infinity)
            .overlay {
                Color.clear
                    .frame(width: 8)
                    .contentShape(Rectangle())
                    .onHover { inside in
                        guard inside != hovering else { return }
                        hovering = inside
                        if inside { NSCursor.resizeLeftRight.push() } else { NSCursor.pop() }
                    }
                    .onDisappear {
                        if hovering { NSCursor.pop() }
                        hovering = false
                    }
                    .gesture(DragGesture(minimumDistance: 1, coordinateSpace: .global)
                        .onChanged { value in
                            let from = start ?? width
                            start = from
                            chosen = bounded(from - Double(value.translation.width))
                        }
                        .onEnded { _ in start = nil })
                    .simultaneousGesture(TapGesture(count: 2).onEnded { chosen = 0 })
                    .help(words("Drag to resize. Double-click to restore the usual width.", "拖动调整宽度，双击恢复默认宽度。"))
            }
            .accessibilityElement()
            .accessibilityLabel(words("Project Knowledge width", "项目知识宽度"))
            .accessibilityValue("\(Int(width))")
            .accessibilityAdjustableAction { direction in
                switch direction {
                case .increment: chosen = bounded(width + 40)
                case .decrement: chosen = bounded(width - 40)
                @unknown default: break
                }
            }
    }

    private func bounded(_ width: Double) -> Double {
        min(max(width, KnowledgeHomeLayout.widthRange.lowerBound), KnowledgeHomeLayout.widthRange.upperBound)
    }
}

/// Chips in rows as wide as the words in them.
private struct FlowLayout: Layout {
    var spacing: CGFloat = 6

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        arrange(subviews, width: proposal.width ?? .infinity).size
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for (subview, frame) in zip(subviews, arrange(subviews, width: bounds.width).frames) {
            subview.place(at: CGPoint(x: bounds.minX + frame.minX, y: bounds.minY + frame.minY),
                          proposal: ProposedViewSize(frame.size))
        }
    }

    private func arrange(_ subviews: Subviews, width: CGFloat) -> (frames: [CGRect], size: CGSize) {
        var frames: [CGRect] = [], x: CGFloat = 0, y: CGFloat = 0, row: CGFloat = 0, widest: CGFloat = 0
        for subview in subviews {
            var size = subview.sizeThatFits(.unspecified)
            size.width = min(size.width, width)
            if x > 0, x + size.width > width {
                x = 0
                y += row + spacing
                row = 0
            }
            frames.append(CGRect(origin: CGPoint(x: x, y: y), size: size))
            x += size.width + spacing
            row = max(row, size.height)
            widest = max(widest, x - spacing)
        }
        return (frames, CGSize(width: widest, height: y + row))
    }
}

/// A row that opens something: plain until the pointer is over it.
private struct KnowledgeRow<Content: View>: View {
    let action: () -> Void
    @ViewBuilder let content: Content
    @State private var hovering = false

    var body: some View {
        Button(action: action) {
            content
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(8)
                .background(Color.primary.opacity(hovering ? 0.06 : 0), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        // The words line up with the headings, the highlight reaches past them.
        .padding(.horizontal, -8)
    }
}

/// Everything a folder's knowledge base knows, beside the document: one field
/// searches it all, and without a query there is something to browse.
struct KnowledgeHomeView: View {
    enum SectionTab: String, CaseIterable, Identifiable {
        case topics
        case sources
        case attention

        var id: String { rawValue }
    }

    @ObservedObject var controller: KnowledgeBaseController
    /// Opens a source at a passage; false when it can't be shown here.
    let openCitation: (KnowledgeCitation) async -> Bool
    let close: () -> Void
    /// Set in a window too narrow for both: goes back to the document.
    let showDocument: (() -> Void)?

    @State private var tab: SectionTab = .topics
    @State private var query = ""
    @FocusState private var queryFocused: Bool
    @State private var searchResult: (request: KnowledgeHomeSearch.Request, results: [KnowledgeHomeSearch.Result]?)?
    @State private var navigation = KnowledgeHomeNavigation()
    @State private var graphViewports = KnowledgeGraphViewportHistory()
    @State private var expanded = Set<String>()
    @State private var topicOrder: [String] = []
    @State private var sourceOrder: [String] = []

    init(controller: KnowledgeBaseController, openCitation: @escaping (KnowledgeCitation) async -> Bool,
         close: @escaping () -> Void, showDocument: (() -> Void)? = nil, tab: SectionTab = .topics, query: String = "",
         navigation: KnowledgeHomeNavigation = .init()) {
        self.controller = controller
        self.openCitation = openCitation
        self.close = close
        self.showDocument = showDocument
        _tab = State(initialValue: tab)
        _query = State(initialValue: query)
        _navigation = State(initialValue: navigation)
    }

    private var request: KnowledgeHomeSearch.Request {
        .init(folder: controller.folder, query: query, index: controller.index)
    }

    private var selectedConcept: KnowledgeConceptPage? {
        guard case .concept(let slug) = navigation.destination else { return nil }
        return controller.snapshot.concepts.first { $0.slug == slug }
    }

    var body: some View {
        VStack(spacing: 0) {
            if let showDocument {
                KnowledgeReturnBar(title: words("Back to Document", "返回正文"), back: showDocument)
                Divider()
            }
            header
            Divider().overlay(alignment: .leading) { progressBar }
            if let issue = controller.issue { issueRow(issue) }
            if let concept = selectedConcept {
                conceptDetail(concept)
            } else if case .graph(let layer) = navigation.destination {
                KnowledgeGraphView(
                    snapshot: controller.snapshot,
                    layer: Binding(get: { layer }, set: { navigation.open(.graph($0)) }),
                    searchFilter: "",
                    viewports: graphViewports,
                    openConcept: { navigation.open(.concept($0)) },
                    openCitation: open
                )
                .id(layer)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        if !request.query.isEmpty {
                            searchResults
                        } else {
                            switch tab {
                            case .topics: topicsContent
                            case .sources: sourcesContent
                            case .attention: attentionContent
                            }
                        }
                    }
                    .padding(.horizontal, 16)
                    .padding(.vertical, 14)
                    .frame(maxWidth: 760, alignment: .leading)
                    .frame(maxWidth: .infinity)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .background(Color(nsColor: .textBackgroundColor))
        .onAppear(perform: keepOrder)
        .onChange(of: controller.snapshot) { snapshot in
            navigation.discardMissing(in: snapshot)
            keepOrder()
        }
        .task(id: request) { await search() }
    }

    private func keepOrder() {
        topicOrder = KnowledgeHomeOrder.keeping(topicOrder, in: controller.snapshot.topics.map(\.id))
        sourceOrder = KnowledgeHomeOrder.keeping(sourceOrder, in: controller.snapshot.cards.map(\.id))
    }

    private func open(_ citation: KnowledgeCitation) {
        Task {
            guard await !openCitation(citation), let folder = controller.folder,
                  !FileManager.default.fileExists(atPath: folder.appendingPathComponent(citation.path).path) else { return }
            controller.issue = words("“\(citation.path)” is no longer in this folder.", "「\(citation.path)」已不在这个文件夹里。")
        }
    }

    private func openFile(_ path: String, sourceID: String) {
        open(KnowledgeCitation(sourceID: sourceID, path: path, anchor: nil, page: nil, opening: ""))
    }

    // MARK: - Header

    private var header: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 10) {
                if navigation.destination != nil {
                    Button { navigation.back() } label: {
                        Label(words("Back", "返回"), systemImage: "chevron.left")
                    }
                } else {
                    Text(words("Project Knowledge", "项目知识"))
                        .font(.headline)
                        .accessibilityAddTraits(.isHeader)
                }
                Spacer()
                Menu {
                    if controller.record?.mode == .autoOrganize {
                        Button(words("Organize Now", "立即整理"), action: controller.organizeNow)
                            .disabled(controller.compileProgress.isCompiling)
                    }
                    Button(controller.progress.isPaused ? words("Resume Updating", "继续更新") : words("Pause Updating", "暂停更新"),
                           action: controller.togglePause)
                    Divider()
                    Button(words("Knowledge Base Settings…", "知识库设置…")) { controller.showsSettingsSheet = true }
                } label: {
                    Image(systemName: "ellipsis.circle")
                }
                .menuStyle(.borderlessButton)
                .menuIndicator(.hidden)
                .fixedSize()
                .accessibilityLabel(words("Knowledge base options", "知识库选项"))
                Button(action: close) { Image(systemName: "xmark") }
                    .help(words("Close Project Knowledge", "关闭项目知识"))
                    .accessibilityLabel(words("Close Project Knowledge", "关闭项目知识"))
            }
            .buttonStyle(.borderless)
            if navigation.destination == nil { searchField }
            KnowledgeActivityLine(activity: controller.activity)
            if navigation.destination == nil, request.query.isEmpty { sectionPicker }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
    }

    /// Drawn on the line under the header, so it takes no space of its own.
    @ViewBuilder
    private var progressBar: some View {
        if let fraction = controller.activity.fraction {
            GeometryReader { area in
                Color.accentColor
                    .frame(width: area.size.width * fraction, height: 2)
                    .animation(ReaderLook.slow, value: fraction)
            }
            .frame(height: 2)
            .accessibilityHidden(true)
        }
    }

    private var searchField: some View {
        HStack(spacing: 6) {
            Image(systemName: "magnifyingglass").foregroundStyle(.secondary).accessibilityHidden(true)
            TextField(words("Search topics and original text", "搜索主题和原文"), text: $query)
                .textFieldStyle(.plain)
                .focused($queryFocused)
                .onAppear { queryFocused = true }
                .onSubmit {
                    if let result = searchResult, result.request == request, let first = result.results?.first {
                        open(first.citation)
                    }
                }
                .onExitCommand { if query.isEmpty { showDocument?() } else { query = "" } }
                .accessibilityLabel(words("Search project knowledge", "搜索项目知识"))
                .accessibilityHint(words("Press Return to open the first passage", "按回车打开第一条原文"))
                .accessibilityIdentifier("knowledge-source-search")
            if !query.isEmpty {
                Button {
                    query = ""
                    queryFocused = true
                } label: { Image(systemName: "xmark.circle.fill") }
                    .buttonStyle(.plain)
                    .foregroundStyle(.secondary)
                    .accessibilityLabel(words("Clear search", "清除搜索"))
            }
        }
        .padding(.horizontal, 9)
        .padding(.vertical, 7)
        .background(Color.primary.opacity(0.05), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
    }

    private var sectionPicker: some View {
        Picker(words("Knowledge view", "项目知识视图"), selection: $tab) {
            ForEach(SectionTab.allCases) { Text(label(of: $0)).tag($0) }
        }
        .pickerStyle(.segmented)
        .labelsHidden()
    }

    private func label(of tab: SectionTab) -> String {
        let (title, count) = switch tab {
        case .topics: (words("Topics", "主题"), controller.snapshot.topics.count)
        case .sources: (words("Sources", "资料"), controller.snapshot.cards.count)
        case .attention: (words("To Review", "待处理"), controller.healthReport.reviewCount)
        }
        return count > 0 ? "\(title) \(count)" : title
    }

    private func issueRow(_ issue: String) -> some View {
        HStack(alignment: .firstTextBaseline) {
            Label(issue, systemImage: "exclamationmark.circle")
                .fixedSize(horizontal: false, vertical: true)
            Spacer()
            Button { controller.issue = nil } label: { Image(systemName: "xmark") }
                .buttonStyle(.borderless)
                .accessibilityLabel(words("Dismiss", "关闭提示"))
        }
        .font(.callout)
        .padding(.horizontal, 16)
        .padding(.vertical, 8)
        .background(Color.orange.opacity(0.1))
    }

    private func sectionTitle(_ title: String) -> some View {
        Text(title)
            .font(.caption.weight(.semibold))
            .foregroundStyle(.secondary)
            .accessibilityAddTraits(.isHeader)
            .padding(.bottom, 6)
    }

    // MARK: - Search

    private func search() async {
        let request = request
        guard !request.query.isEmpty, let index = controller.index else {
            searchResult = nil
            return
        }
        try? await Task.sleep(for: .milliseconds(180))
        guard !Task.isCancelled else { return }
        for await progress in KnowledgeHomeSearch.updates(controller.$progress).values {
            guard !Task.isCancelled, request == self.request else { return }
            guard progress.indexedCount > 0 else {
                searchResult = nil
                continue
            }
            let matches = try? await Task.detached(priority: .userInitiated) {
                try KnowledgeHomeSearch.run(request.query, in: index)
            }.value
            guard !Task.isCancelled, request == self.request else { return }
            searchResult = (request, matches)
        }
    }

    @ViewBuilder
    private var searchResults: some View {
        let found = KnowledgeHomeSearch.organized(request.query, in: controller.snapshot)
        if !found.concepts.isEmpty {
            sectionTitle(words("Concepts", "概念"))
            FlowLayout { ForEach(found.concepts) { conceptChip($0) } }
                .padding(.bottom, 18)
        }
        if !found.cards.isEmpty {
            sectionTitle(words("Sources", "资料"))
            ForEach(found.cards) { card in
                KnowledgeRow { openFile(card.primaryPath, sourceID: card.id) } content: {
                    Text(card.title).font(.callout.weight(.medium)).lineLimit(1)
                }
            }
            Spacer().frame(height: 14)
        }
        passages
    }

    @ViewBuilder
    private var passages: some View {
        let progress = controller.progress
        if progress.indexedCount == 0 {
            note(progress.isIngesting || progress.isOCRRunning
                 ? words("Preparing this folder for search…", "正在准备搜索这个文件夹…")
                 : words("There is nothing to search yet.", "还没有可搜的内容。"))
        } else if controller.index == nil {
            note(words("Search is unavailable. Check the knowledge base settings.", "搜索暂不可用，请检查知识库设置。"))
        } else if let result = searchResult, result.request.folder == request.folder {
            // The last results stay until the next ones are ready.
            if let matches = result.results, !matches.isEmpty {
                sectionTitle(words("Passages", "原文"))
                ForEach(matches) { match in
                    KnowledgeRow { open(match.citation) } content: {
                        VStack(alignment: .leading, spacing: 3) {
                            Text(match.snippet.trimmingCharacters(in: CharacterSet(charactersIn: "# \n"))).font(.callout).lineLimit(3)
                            Text(match.location.isEmpty ? match.citation.path : match.location).font(.caption).foregroundStyle(.secondary).lineLimit(1).truncationMode(.middle)
                        }
                    }
                    .accessibilityHint(words("Opens the original at this passage", "打开原文中的这段内容"))
                }
            } else if result.request == request {
                note(result.results == nil
                     ? words("Search couldn’t finish. Try again with a different term.", "搜索未能完成，请换个词重试。")
                     : words("No passages found. Try a shorter phrase or a different term.",
                             "没有找到相关段落。试试更短的短语或换一个词。"))
            }
        } else {
            ProgressView().controlSize(.small)
        }
    }

    private func note(_ text: String) -> some View {
        Text(text).font(.callout).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
    }

    // MARK: - Topics

    private static let shownConcepts = 8

    @ViewBuilder
    private var topicsContent: some View {
        let byID = Dictionary(uniqueKeysWithValues: controller.snapshot.topics.map { ($0.id, $0) })
        let concepts = Dictionary(uniqueKeysWithValues: controller.snapshot.concepts.map { ($0.slug, $0) })
        if byID.isEmpty {
            organizedPlaceholder(icon: "square.grid.2x2", title: words("No topics yet", "还没有主题"))
        } else {
            ForEach(topicOrder.compactMap { byID[$0] }) { topic in
                topicSection(topic, concepts: topic.conceptSlugs.compactMap { concepts[$0] })
            }
        }
    }

    private func topicSection(_ topic: KnowledgeTopicPage, concepts: [KnowledgeConceptPage]) -> some View {
        let showsAll = expanded.contains(topic.id) || concepts.count <= Self.shownConcepts + 1
        return VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text(topic.name)
                    .font(.title3.weight(.semibold))
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityAddTraits(.isHeader)
                Spacer(minLength: 0)
                Text(words("\(topic.sourceIDs.count) sources", "\(topic.sourceIDs.count) 份资料"))
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .fixedSize()
                Button { navigation.open(.graph(.topic(topic.id))) } label: {
                    Image(systemName: "point.3.connected.trianglepath.dotted")
                }
                .buttonStyle(.borderless)
                .help(words("Explore this topic’s relationships", "查看此主题的关系"))
                .accessibilityLabel(words("Relationships of \(topic.name)", "\(topic.name)的关系图"))
            }
            // Without a model's words, the summary only counts what is below.
            if topic.nameGeneratedByAI, !topic.summary.isEmpty {
                Text(topic.summary).font(.callout).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            }
            FlowLayout {
                ForEach(showsAll ? concepts : Array(concepts.prefix(Self.shownConcepts))) { conceptChip($0) }
                if !showsAll {
                    Button(words("\(concepts.count - Self.shownConcepts) more", "另外 \(concepts.count - Self.shownConcepts) 个")) {
                        expanded.insert(topic.id)
                    }
                    .buttonStyle(.borderless)
                    .font(.callout)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 4)
                }
            }
        }
        .padding(.bottom, 24)
    }

    private func conceptChip(_ concept: KnowledgeConceptPage) -> some View {
        Button { navigation.open(.concept(concept.slug)) } label: {
            Text(concept.name)
                .font(.callout)
                .lineLimit(1)
                .padding(.horizontal, 9)
                .padding(.vertical, 4)
                .background(Color.primary.opacity(0.06), in: Capsule())
                .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .help(words("In \(concept.sourceIDs.count) sources", "出现在 \(concept.sourceIDs.count) 份资料中"))
    }

    // MARK: - Sources

    @ViewBuilder
    private var sourcesContent: some View {
        let byID = Dictionary(uniqueKeysWithValues: controller.snapshot.cards.map { ($0.id, $0) })
        if byID.isEmpty {
            organizedPlaceholder(icon: "doc.text", title: words("No summaries yet", "还没有资料摘要"))
        } else {
            ForEach(sourceOrder.compactMap { byID[$0] }) { sourceSection($0) }
        }
    }

    private func sourceSection(_ card: KnowledgeSourceCard) -> some View {
        let showsAll = expanded.contains(card.id) || card.summary.count <= 3
        return VStack(alignment: .leading, spacing: 6) {
            Button { openFile(card.primaryPath, sourceID: card.id) } label: {
                VStack(alignment: .leading, spacing: 2) {
                    Text(card.title).font(.callout.weight(.semibold)).multilineTextAlignment(.leading)
                    Text([card.type, card.date ?? "", card.primaryPath].filter { !$0.isEmpty }.joined(separator: " · "))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(words("Open \(card.primaryPath)", "打开 \(card.primaryPath)"))
            let others = controller.snapshot.versions.others(of: card.id)
            if !others.isEmpty {
                HStack(spacing: 10) {
                    ForEach(others, id: \.sourceID) { version in
                        Button { openFile(version.path, sourceID: version.sourceID) } label: {
                            Label(TextLanguage.ownName(of: version.language), systemImage: "globe")
                        }
                        .help(words("The same text in another language: ", "同一篇的另一种语言：") + version.path)
                    }
                }
                .buttonStyle(.link)
                .font(.caption)
            }
            ForEach(Array(card.summary.prefix(showsAll ? .max : 2).enumerated()), id: \.offset) { statement($0.element) }
            if !showsAll {
                Button(words("\(card.summary.count - 2) more points", "另外 \(card.summary.count - 2) 条要点")) {
                    expanded.insert(card.id)
                }
                .buttonStyle(.link)
                .font(.caption)
            }
        }
        .padding(.bottom, 22)
    }

    /// A sentence and, at its end, where it comes from.
    private func statement(_ statement: KnowledgeStatement, isSuperseded: Bool = false) -> some View {
        HStack(alignment: .lastTextBaseline, spacing: 6) {
            Text(statement.text)
                .font(.callout)
                .strikethrough(isSuperseded, color: Color.secondary.opacity(0.6))
                .foregroundStyle(isSuperseded ? Color.secondary : Color.primary)
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
            if let cite = statement.citations.first { citationButton(cite) }
        }
    }

    // MARK: - Concept

    private func conceptDetail(_ concept: KnowledgeConceptPage) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 20) {
                conceptHeading(concept)
                if let overview = concept.overview, !overview.isEmpty {
                    Text(overview)
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                } else if concept.sourceIDs.count >= 3 {
                    Button { controller.generateOverview(for: concept) } label: {
                        Label(controller.isGeneratingOverview ? words("Writing an overview…", "正在写综述…")
                                                              : words("Write an Overview with AI", "用 AI 写一段综述"),
                              systemImage: "sparkles")
                    }
                    .controlSize(.small)
                    .disabled(controller.isGeneratingOverview)
                }
                if !concept.conflicts.isEmpty {
                    VStack(alignment: .leading, spacing: 10) {
                        sectionTitle(words("Sources Disagree", "资料说法不一"))
                        ForEach(concept.conflicts) { conflict in
                            conflictBlock(conflict.explanation,
                                          first: (conflict.firstSourceTitle, conflict.firstSourceDate, conflict.firstCitation),
                                          second: (conflict.secondSourceTitle, conflict.secondSourceDate, conflict.secondCitation))
                        }
                    }
                }
                VStack(alignment: .leading, spacing: 14) {
                    sectionTitle(words("What the Sources Say", "各资料的说法")).padding(.bottom, -8)
                    ForEach(Array(concept.entries.enumerated()), id: \.offset) { conceptEntry($0.element) }
                }
            }
            .padding(16)
            .frame(maxWidth: 760, alignment: .leading)
            .frame(maxWidth: .infinity)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private func conceptHeading(_ concept: KnowledgeConceptPage) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            VStack(alignment: .leading, spacing: 4) {
                Text(concept.name)
                    .font(.title2.weight(.semibold))
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityAddTraits(.isHeader)
                if !concept.aliases.isEmpty {
                    Text(words("Also: ", "又称：") + concept.aliases.joined(separator: words(", ", "、")))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
            Spacer(minLength: 0)
            if controller.isReconcilingConcept || controller.isCheckingContradictions {
                ProgressView().controlSize(.small)
            }
            Button { navigation.open(.graph(.concept(concept.slug))) } label: {
                Image(systemName: "point.3.connected.trianglepath.dotted")
            }
            .help(words("Explore this concept’s relationships", "查看此概念的关系"))
            .accessibilityLabel(words("Relationships", "关系图"))
            Menu {
                if concept.sourceIDs.count >= 2 {
                    Button(words("Compare What Sources Say", "核对各资料的说法")) { controller.reconcileConcept(concept) }
                        .disabled(controller.isReconcilingConcept)
                    Button(words("Check for Contradictions", "检查矛盾")) { controller.checkContradictions(for: concept) }
                        .disabled(controller.isCheckingContradictions)
                    Divider()
                }
                Button(words("Hide Concept", "隐藏此概念")) { correct(concept, .hide) }
                Button(words("Mark as Incorrect", "标为错误"), role: .destructive) { correct(concept, .markWrong) }
            } label: {
                Image(systemName: "ellipsis.circle")
            }
            .menuStyle(.borderlessButton)
            .menuIndicator(.hidden)
            .fixedSize()
            .accessibilityLabel(words("Concept options", "概念选项"))
        }
        .buttonStyle(.borderless)
    }

    private func correct(_ concept: KnowledgeConceptPage, _ action: KnowledgeOverride.Action) {
        navigation.back()
        controller.recordOverride(KnowledgeOverride(targetKind: .concept, targetKey: BookWiki.folded(concept.name), action: action))
    }

    private func conceptEntry(_ entry: KnowledgeConceptPage.Entry) -> some View {
        let isSuperseded = entry.reconciliationStatus == .superseded
        return VStack(alignment: .leading, spacing: 3) {
            statement(entry.statement, isSuperseded: isSuperseded)
            HStack(spacing: 6) {
                Text([entry.sourceTitle, entry.sourceDate ?? ""].filter { !$0.isEmpty }.joined(separator: " · "))
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                if let status = entry.reconciliationStatus, let label = label(of: status, in: entry) {
                    Text(label)
                        .foregroundStyle(status == .conflict ? Color.orange : Color.secondary)
                        .lineLimit(1)
                }
            }
            .font(.caption)
        }
    }

    /// Agreement is what a reader expects; only the rest is worth a word.
    private func label(of status: KnowledgeConceptPage.Entry.ReconciliationStatus, in entry: KnowledgeConceptPage.Entry) -> String? {
        switch status {
        case .same: return nil
        case .supplements: return words("Adds to the others", "补充")
        case .conflict: return words("Disagrees", "说法不一")
        case .superseded:
            let by = entry.supersededByTitle ?? words("a newer source", "较新资料")
            let date = entry.supersededByDate.map { words(" (\($0))", "（\($0)）") } ?? ""
            return words("Superseded by \(by)\(date)", "已被 \(by)\(date) 取代")
        }
    }

    private func conflictBlock(_ explanation: String, first: (title: String, date: String?, cite: KnowledgeCitation),
                               second: (title: String, date: String?, cite: KnowledgeCitation)) -> some View {
        VStack(alignment: .leading, spacing: 5) {
            Text(explanation).font(.callout).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
            FlowLayout(spacing: 10) {
                ForEach(Array([first, second].enumerated()), id: \.offset) { _, side in
                    Button(side.title + (side.date.map { " · \($0)" } ?? "")) { open(side.cite) }
                        .buttonStyle(.link)
                        .font(.caption)
                        .lineLimit(1)
                }
            }
        }
        .padding(.leading, 10)
        .overlay(alignment: .leading) { Color.orange.frame(width: 2) }
    }

    // MARK: - To Review

    @ViewBuilder
    private var attentionContent: some View {
        let report = controller.healthReport
        if report.reviewCount == 0 {
            placeholder(icon: "checkmark.circle", title: words("Nothing to review", "没有待处理的内容"),
                        detail: words("Contradictions, near-duplicate files, and files that can’t be read appear here.",
                                      "资料间的矛盾、几乎相同的文件和读不了的文件会列在这里。"))
        }
        if !report.contradictions.isEmpty {
            reviewSection(words("Sources Disagree", "资料说法不一")) {
                ForEach(report.contradictions) { conflict in
                    VStack(alignment: .leading, spacing: 4) {
                        Text(conflict.conceptName).font(.callout.weight(.semibold))
                        conflictBlock(conflict.explanation, first: (conflict.firstSourceTitle, nil, conflict.firstCitation),
                                      second: (conflict.secondSourceTitle, nil, conflict.secondCitation))
                    }
                    .padding(.bottom, 12)
                }
            }
        }
        if !report.nearDuplicates.isEmpty {
            reviewSection(words("Almost the Same", "几乎相同的文件")) {
                ForEach(report.nearDuplicates) { pair in
                    VStack(spacing: 0) {
                        fileRow(pair.firstPath, sourceID: pair.firstSourceID)
                        fileRow(pair.secondPath, sourceID: pair.secondSourceID)
                    }
                    .padding(.bottom, 8)
                }
            }
        }
        if !report.attentionEntries.isEmpty {
            reviewSection(words("Not Included", "未能收入的文件")) {
                ForEach(report.attentionEntries, id: \.sourceID) { entry in
                    fileRow(entry.primaryPath ?? entry.sourceID, sourceID: entry.sourceID, detail: reason(for: entry))
                }
            }
        }
        if !report.isolatedSources.isEmpty {
            quietList("isolated", words("Share no concept with other sources", "与其他资料没有共同概念"),
                      report.isolatedSources.map { ($0.sourceID, $0.path) })
        }
        if controller.record?.mode == .autoOrganize, !report.staleSources.isEmpty {
            quietList("stale", words("Waiting to be organized", "等待整理"), report.staleSources.map { ($0.sourceID, $0.path) })
        }
    }

    private func reviewSection<Content: View>(_ title: String, @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            sectionTitle(title)
            content()
        }
        .padding(.bottom, 18)
    }

    /// Worth knowing, but nothing to do about it: closed until asked for.
    private func quietList(_ id: String, _ title: String, _ files: [(sourceID: String, path: String)]) -> some View {
        DisclosureGroup(isExpanded: Binding(get: { expanded.contains(id) },
                                            set: { if $0 { expanded.insert(id) } else { expanded.remove(id) } })) {
            LazyVStack(spacing: 0) {
                ForEach(files, id: \.sourceID) { fileRow($0.path, sourceID: $0.sourceID) }
            }
            .padding(.horizontal, 8)
        } label: {
            Text("\(title) · \(files.count)").font(.callout).foregroundStyle(.secondary)
        }
        .padding(.bottom, 10)
    }

    private func fileRow(_ path: String, sourceID: String, detail: String? = nil) -> some View {
        KnowledgeRow { openFile(path, sourceID: sourceID) } content: {
            VStack(alignment: .leading, spacing: 2) {
                Text(path).font(.callout).lineLimit(1).truncationMode(.middle)
                if let detail { Text(detail).font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true) }
            }
        }
        .help(path)
    }

    private func reason(for entry: KnowledgeLocalState.Entry) -> String {
        if let message = entry.errorMessage, !message.isEmpty { return message }
        return switch entry.status {
        case .pendingDownload: words("Still in iCloud. It is added once downloaded.", "还在 iCloud 中，下载后会自动收入。")
        case .skippedLimit: words("Over the size limit.", "超过大小上限。")
        default: words("The text couldn’t be read.", "未能读取文字。")
        }
    }

    // MARK: - Shared pieces

    private func citationButton(_ cite: KnowledgeCitation) -> some View {
        Button { open(cite) } label: {
            if let page = cite.page {
                Text(words("p. \(page)", "第 \(page) 页"))
            } else {
                Image(systemName: "arrow.up.right").font(.system(size: ReaderLook.size9, weight: .semibold))
            }
        }
        .buttonStyle(.link)
        .font(.caption)
        .fixedSize()
        .help(words("Open in ", "打开原文：") + cite.path)
        .accessibilityLabel(words("Open the source", "打开原文"))
    }

    /// Why there is nothing organized: it is on its way, or it is switched off.
    @ViewBuilder
    private func organizedPlaceholder(icon: String, title: String) -> some View {
        if controller.compileProgress.isCompiling || controller.progress.isIngesting {
            placeholder(icon: icon, title: words("On its way", "正在准备"),
                        detail: words("Topics and summaries appear here as each source is organized.",
                                      "每整理好一份资料，主题和摘要就会出现在这里。"))
        } else if controller.record?.mode == .autoOrganize {
            placeholder(icon: icon, title: title,
                        detail: words("Organize the sources to see their topics and summaries.", "整理资料后，这里会列出主题和摘要。"),
                        action: (words("Organize Now", "立即整理"), controller.organizeNow))
        } else {
            placeholder(icon: icon, title: title,
                        detail: words("Search works already. Choose Auto-organize to have AI write topics and summaries.",
                                      "现在就能搜索原文。想让 AI 归纳主题和摘要，请选择「自动整理」。"),
                        action: (words("Settings…", "打开设置…"), { controller.showsSettingsSheet = true }))
        }
    }

    private func placeholder(icon: String, title: String, detail: String, action: (title: String, run: () -> Void)? = nil) -> some View {
        VStack(spacing: 8) {
            Image(systemName: icon)
                .font(.system(size: ReaderLook.size32, weight: .light))
                .foregroundStyle(.tertiary)
                .accessibilityHidden(true)
            Text(title).font(.headline)
            Text(detail)
                .font(.callout)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: 320)
            if let action { Button(action.title, action: action.run).padding(.top, 4) }
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, 40)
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
                toolbarBar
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

    private var toolbarBar: some View {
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
