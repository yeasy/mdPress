import AppKit
import SwiftUI

enum KnowledgeMapState {
    case loading
    case ready(BookKnowledgeMap)
    case oversized
    case failed
}

struct KnowledgeMapView: View {
    let bookTitle: String
    let state: KnowledgeMapState
    let openSource: (BookKnowledgeMap.Source) -> Void
    let retry: () -> Void
    @ObservedObject var semanticAnalysis: GraphSemanticAnalysis
    let currentDocument: String?
    /// The book's passages, for the concept × chapter matrix; nil where
    /// there is no single book to count in, as in a project.
    var passages: (() async -> BookPassageIndex?)? = nil
    var openPassage: (BookPassageIndex.Passage) -> Void = { _ in }
    /// The book's AI-written knowledge pages.
    @ObservedObject var wiki: BookWikiKeeper
    /// The questions that check the reader's understanding of each chapter.
    var quiz: BookQuizKeeper? = nil
    /// A knowledge page asked for from outside the Graph, as from beside the reader.
    var requestedPage: KnowledgePageID? = nil
    var pageShown: () -> Void = {}
    /// The AI model that writes knowledge pages, if one is set up.
    var model: String? = nil
    var writePages: ([BookWiki.Chapter]) -> Void = { _ in }
    /// Opens a passage a knowledge page cites, leaving the Graph for the reader.
    var openMatch: (BookPassageIndex.Match) -> Void = { _ in }
    /// The book's highlights and notes, shown as a mind map.
    var notes: ReaderNotesMap? = nil
    /// Opens a note's passage, leaving the Graph for the reader.
    var openNote: (ReaderNote) -> Void = { _ in }
    /// Leaves the Graph for the document it was opened from.
    var close: (() -> Void)? = nil

    private enum Mode: String { case graph, matrix, pages, notes }
    @AppStorage("knowledgeMapMode") private var mode: Mode = .graph
    @State private var page: KnowledgePageID?
    /// A concept to focus once the Graph shows, asked for from a knowledge page.
    @State private var graphFocus: String?
    /// The Graph's search, filter and focus, kept while another view shows.
    @State private var graphSelection: KnowledgeMapExplorer.Selection?
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private final class Presentation: ObservableObject {
        @Published var preview: KnowledgeSemanticPreview.Context?
        @Published var reviewing = false
        @Published var configurationProblem: String?
        @Published var showsAISettings = false
        @Published var merge: BookKnowledgeMap.Concept?
        @Published var showsAbout = false
        var reviewTarget: KnowledgeRelationship.Key?
    }

    @StateObject private var presentation = Presentation()

    @Environment(\.colorScheme) private var colorScheme
    @AppStorage(ReaderAccent.preference) private var accent: ReaderAccent = .book

    private static let about = words(
        "The project’s key terms and how they relate, from its glossary, definitions and links. A term’s colour is the topic it is filed under; the larger and deeper it is, the more often the text names it. Select a term to read its definition and see where it appears.",
        "项目的关键术语及其关系，取自术语表、正文中的定义和链接。颜色表示术语所属的主题，节点越大越深，正文提到它越多。点选术语可查看释义和出处。")

    /// What the AI pass reported, or that the map is partial, on one line.
    @ViewBuilder
    private var status: some View {
        if let problem = presentation.configurationProblem {
            Text(problem).font(.caption).foregroundStyle(.red).lineLimit(1).help(problem)
            Button(words("Open AI Settings…", "前往 AI 设置…")) { presentation.showsAISettings = true }
                .buttonStyle(.link).font(.caption)
        } else if let error = semanticAnalysis.problem {
            Text(error).font(.caption).foregroundStyle(.red).lineLimit(1).help(error)
        } else if let result = semanticAnalysis.result {
            let text = result.suggestionCount == 0
                ? words("No relationships with source evidence found.", "未找到有原文依据的关系。")
                : words("Found \(result.suggestionCount) relationships", "找到 \(result.suggestionCount) 条关系")
            Text(text).font(.caption).foregroundStyle(.secondary).lineLimit(1).help(text)
        }
        if case .ready(let map) = state, map.isPartial {
            Image(systemName: "exclamationmark.circle")
                .foregroundStyle(.secondary)
                .help(words("Some files or passages were omitted for size", "部分文件或段落因大小限制未纳入图谱"))
                .accessibilityLabel(words("Some files or passages were omitted for size", "部分文件或段落因大小限制未纳入图谱"))
        }
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 12) {
                let modes = availableModes
                if modes.count > 1 {
                    Picker(words("View", "视图"), selection: Binding(get: { shownMode }, set: { mode = $0 })) {
                        Label(words("Graph", "关系图"), systemImage: "point.3.connected.trianglepath.dotted").tag(Mode.graph)
                        if modes.contains(.matrix) {
                            Label(words("Matrix", "矩阵"), systemImage: "square.grid.3x3").tag(Mode.matrix)
                        }
                        if modes.contains(.pages) {
                            Label(words("Pages", "知识页"), systemImage: "text.book.closed").tag(Mode.pages)
                        }
                        if modes.contains(.notes) {
                            Label(words("Notes", "笔记脑图"), systemImage: "highlighter").tag(Mode.notes)
                        }
                    }
                    .pickerStyle(.segmented)
                    .labelsHidden()
                    .fixedSize()
                    .help(modes.contains(.notes)
                          ? words("Show concepts as a graph or against the chapters, read the knowledge pages, or see your highlights and notes as a mind map",
                                  "以关系图或按章节显示概念、阅读知识页，或以脑图查看高亮与旁注")
                          : modes.contains(.pages)
                          ? words("Show concepts as a graph or against the chapters, or read the knowledge pages",
                                  "以关系图或按章节显示概念，或阅读知识页")
                          : words("Show concepts as a graph, or against the chapters", "以关系图显示概念，或按章节列出"))
                }
                status
                Spacer(minLength: 8)
                if let review, !review.entries.isEmpty {
                    let count = review.entries.count { $0.status == .suggested || $0.status == .needsReview }
                    Button {
                        showReview()
                    } label: {
                        Label(count == 0 ? words("Review Relationships…", "审阅关系…")
                              : words("Review Relationships (\(count))…", "审阅关系（\(count)）…"),
                              systemImage: "checkmark.bubble")
                    }
                }
                if let baseMap, !baseMap.analysisPassages.isEmpty {
                    semanticActions(for: baseMap)
                }
                if baseMap != nil {
                    Button(action: retry) { Image(systemName: "arrow.clockwise") }
                        .help(words("Refresh graph and recheck evidence", "刷新图谱并复核原文依据"))
                        .accessibilityLabel(words("Refresh graph and recheck evidence", "刷新图谱并复核原文依据"))
                        .disabled(semanticAnalysis.isRunning)
                }
                Button { presentation.showsAbout.toggle() } label: { Image(systemName: "info.circle") }
                    .buttonStyle(.borderless)
                    .help(Self.about)
                    .accessibilityLabel(words("About the Graph", "关于图谱"))
                    .popover(isPresented: $presentation.showsAbout, arrowEdge: .bottom) {
                        Text(Self.about)
                            .font(.callout)
                            .frame(width: 300, alignment: .leading)
                            .fixedSize(horizontal: false, vertical: true)
                            .padding(14)
                    }
                if let close {
                    // The Graph's tab closes it; Esc does too.
                    Button(words("Close Graph", "关闭图谱"), action: close)
                        .keyboardShortcut(.cancelAction)
                        .frame(width: 0, height: 0)
                        .opacity(0)
                        .accessibilityHidden(true)
                }
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 9)
            Divider()
            content
                .id(shownMode)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Color(nsColor: .windowBackgroundColor))
        .tint(accent.tint(in: colorScheme))
        .sheet(item: $presentation.preview) { context in
            KnowledgeSemanticPreview(context: context) { request in
                guard baseMap?.revision == context.map.revision else { return }
                do {
                    let current = try AIConfiguration.configured()
                    guard current.sameGenerationRoute(as: context.configuration) else {
                        semanticAnalysis.report(ConfigurationChanged())
                        return
                    }
                    semanticAnalysis.run(request, in: context.map, using: current)
                } catch { semanticAnalysis.report(error) }
            }
        }
        .sheet(isPresented: $presentation.showsAISettings, onDismiss: {
            if let baseMap { prepareRelationshipPreview(baseMap) }
        }) { AISettingsSheet() }
        .sheet(isPresented: $presentation.reviewing) {
            KnowledgeReviewView(analysis: semanticAnalysis, initial: presentation.reviewTarget, openSource: openSource)
        }
        .sheet(item: $presentation.merge) { node in
            KnowledgeMergeView(node: node, concepts: review?.map.concepts ?? baseMap?.concepts ?? [],
                               merge: semanticAnalysis.merge)
        }
        .onChange(of: baseMap?.revision) { _ in
            presentation.preview = nil
            presentation.reviewing = false
            presentation.configurationProblem = nil
            presentation.merge = nil
        }
        .onDisappear { semanticAnalysis.cancel() }
        .onAppear { showRequestedPage() }
        .onChange(of: requestedPage) { _ in showRequestedPage() }
    }

    private var baseMap: BookKnowledgeMap? {
        if case .ready(let map) = state { return map }
        return nil
    }

    private var availableModes: [Mode] {
        var modes: [Mode] = [.graph]
        if passages != nil, baseMap.map({ !$0.concepts.isEmpty }) == true { modes.append(.matrix) }
        // Pages to read, or a model to write them.
        if wiki.chapterCount > 0, !wiki.currentPages.isEmpty || model != nil { modes.append(.pages) }
        if notes.map({ $0.count > 0 }) == true { modes.append(.notes) }
        return modes
    }

    private var shownMode: Mode {
        let modes = availableModes
        if modes.contains(mode) { return mode }
        // Pages chosen last time are still being read: wait for them rather than show the Graph and then switch.
        if mode == .pages, wiki.isPreparing { return .pages }
        return .graph
    }

    /// The Graph's concepts by their names and aliases, as knowledge pages name them.
    private var graphConcepts: [String: String] {
        var concepts: [String: String] = [:]
        for node in (review?.map ?? baseMap)?.concepts ?? [] where node.kind == .concept {
            for name in [node.title] + node.aliases where concepts[BookWiki.folded(name)] == nil {
                concepts[BookWiki.folded(name)] = node.id
            }
        }
        return concepts
    }

    private func openPage(_ id: KnowledgePageID) {
        page = id
        mode = .pages
    }

    private func showRequestedPage() {
        guard let requestedPage else { return }
        openPage(requestedPage)
        pageShown()
    }

    private func showInGraph(_ node: String) {
        graphFocus = node
        mode = .graph
    }

    private var review: KnowledgeReviewSnapshot? {
        guard let snapshot = semanticAnalysis.snapshot, snapshot.map.revision == baseMap?.revision else { return nil }
        return snapshot
    }

    private func showReview(_ relationship: KnowledgeRelationship? = nil) {
        presentation.reviewTarget = relationship.map(semanticAnalysis.inspect)
        presentation.reviewing = true
    }

    private struct ConfigurationChanged: LocalizedError {
        var errorDescription: String? {
            words("The AI connection changed. Preview the passages again before sending.",
                  "AI 连接已更改，请重新预览要发送的原文。")
        }
    }

    @ViewBuilder
    private func semanticActions(for map: BookKnowledgeMap) -> some View {
        if semanticAnalysis.isRunning {
            ProgressView()
                .controlSize(.small)
                .accessibilityLabel(words("Extracting relationships", "正在提取关系"))
            Button(words("Cancel", "取消"), action: semanticAnalysis.cancel)
        } else {
            Button { prepareRelationshipPreview(map) } label: {
                Label(words("Find Relationships…", "发现关系…"), systemImage: "point.3.connected.trianglepath.dotted")
            }
        }
    }

    private func prepareRelationshipPreview(_ map: BookKnowledgeMap) {
        do {
            let configuration = try AIConfiguration.configured()
            try configuration.validateStoredCredentials()
            presentation.configurationProblem = nil
            presentation.preview = KnowledgeSemanticPreview.Context(map: map, configuration: configuration,
                                                                   currentDocument: currentDocument)
        } catch {
            presentation.configurationProblem = error.localizedDescription
        }
    }

    @ViewBuilder
    private var content: some View {
        if shownMode == .notes, let notes {
            ReaderNotesMapView(map: notes, tint: accent.tint(in: colorScheme), open: openNote)
        } else if shownMode == .pages, !availableModes.contains(.pages) {
            ProgressView(words("Reading the knowledge pages…", "正在读取知识页…"))
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if shownMode == .pages {
            KnowledgePagesView(wiki: wiki, quiz: quiz, model: model, selection: $page, tint: accent.tint(in: colorScheme),
                               graphNode: { concept in graphConcepts[concept.id] }, showInGraph: showInGraph,
                               open: openMatch, writePages: writePages)
        } else {
            mapContent
        }
    }

    @ViewBuilder
    private var mapContent: some View {
        switch state {
        case .loading:
            ProgressView(words("Mapping documents and concepts…", "正在整理文稿与概念…"))
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                // A map built from scratch, as for another book, starts with nothing chosen.
                .onAppear { graphSelection = nil }
        case .ready(let map) where !map.concepts.isEmpty && shownMode == .matrix:
            ConceptMatrixHost(map: review?.map ?? map, tint: accent.tint(in: colorScheme), passages: passages, open: openPassage)
        case .ready(let map) where !map.concepts.isEmpty:
            KnowledgeMapExplorer(map: review?.map ?? map, tint: accent.tint(in: colorScheme),
                                 openSource: openSource, review: { showReview($0) },
                                 reviewStatuses: Dictionary(uniqueKeysWithValues: (review?.entries ?? []).map { ($0.id, $0.status) }),
                                 merge: { presentation.merge = $0 }, separate: semanticAnalysis.separate,
                                 conceptPages: Dictionary(wiki.concepts.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first }),
                                 openStatement: { statement in if let match = wiki.match(for: statement) { openMatch(match) } },
                                 openPage: { openPage(.concept($0)) }, currentDocument: currentDocument,
                                 focus: $graphFocus, selection: graphSelection,
                                 keep: { graphSelection = $0 })
        case .ready:
            VStack(alignment: .center, spacing: 8) {
                Text(words("No Markdown documents found", "未找到 Markdown 文稿"))
                    .font(.headline)
                Text(words("Open a folder with Markdown documents to build a map.", "打开包含 Markdown 文稿的文件夹即可生成图谱。"))
                    .foregroundStyle(.secondary)
            }
            .padding(24)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        case .oversized:
            VStack(spacing: 8) {
                Text(words("This project is too large to map", "项目超出了图谱生成上限"))
                    .font(.headline)
                Text(words("Use search to browse the documents.", "可使用搜索浏览文稿。"))
                    .foregroundStyle(.secondary)
            }
            .padding(24)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        case .failed:
            VStack(spacing: 12) {
                Text(words("Couldn’t build the knowledge map", "无法生成知识图谱"))
                    .font(.headline)
                Button(words("Try Again", "重试"), action: retry)
                    .buttonStyle(.bordered)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }
}

/// Presents only relationships and passages already in the graph. The canonical
/// endpoints preserve direction even when the reader selects the target node.
struct KnowledgeGraphConnection {
    let edge: BookKnowledgeMap.Edge
    let subject: String
    let object: String
    let reviewStatus: KnowledgeReviewSnapshot.Status?

    var predicateLabel: String {
        switch edge.kind {
        case .reference: words("Links to", "引用了")
        case .contains: words("Mentions", "提及")
        case .ontology(let predicate), .semantic(let predicate): predicate.label(incoming: false)
        }
    }

    func relationLabel(from node: String) -> String {
        guard node == edge.target else { return predicateLabel }
        switch edge.kind {
        case .reference: return words("Linked from", "被引用")
        case .contains: return words("Mentioned in", "见于")
        case .ontology(let predicate), .semantic(let predicate): return predicate.label(incoming: true)
        }
    }

    var provenance: String {
        switch edge.kind {
        case .reference: words("Link in the text", "原文链接")
        case .contains: words("Text mention", "原文提及")
        case .ontology(.partOf): words("Glossary grouping", "术语表归类")
        case .ontology: words("Text-supported relationship", "原文关系")
        case .semantic: words("Inferred relationship", "推断的关系")
        }
    }

    var reviewLabel: String? {
        switch reviewStatus {
        case .needsReview: words("Needs review", "待复核")
        case .suggested: words("Not yet reviewed", "尚未审阅")
        case .accepted: words("Reviewed", "已审阅")
        case .rejected, nil: nil
        }
    }

    var evidence: [BookKnowledgeMap.Source] { edge.sources }
    var evidenceLabel: String {
        switch evidence.count {
        case 0: words("No source passage attached", "未附原文依据")
        case 1: words("1 source", "1 条依据")
        default: words("\(evidence.count) sources", "\(evidence.count) 条依据")
        }
    }

    var relationship: KnowledgeRelationship? {
        guard let predicate = edge.kind.ontologyPredicate ?? edge.kind.semanticPredicate else { return nil }
        return KnowledgeRelationship(subject: subject, predicate: predicate, object: object, sources: evidence,
                                     origin: edge.kind.semanticPredicate == nil ? .local : .ai)
    }
}

private struct KnowledgeMapExplorer: View {
    fileprivate enum Scope { case overview, local }
    fileprivate enum Filter: CaseIterable {
        case concepts, semantic, documents, all

        var title: String {
            switch self {
            case .all: words("All Nodes", "全部节点")
            case .documents: words("File Links", "文件链接")
            case .concepts: words("Knowledge", "概念知识")
            case .semantic: words("Inferred Relationships", "推断的关系")
            }
        }

        func includes(_ node: BookKnowledgeMap.Concept) -> Bool {
            self == .all || (self == .documents ? node.kind == .document : node.kind == .concept)
        }
    }

    let map: BookKnowledgeMap
    let tint: Color
    let openSource: (BookKnowledgeMap.Source) -> Void
    let review: (KnowledgeRelationship) -> Void
    let reviewStatuses: [KnowledgeRelationship.Key: KnowledgeReviewSnapshot.Status]
    let merge: (BookKnowledgeMap.Concept) -> Void
    let separate: (String) -> Void
    /// The AI knowledge pages of concepts, by folded name.
    let conceptPages: [String: BookWiki.ConceptPage]
    let openStatement: (BookWiki.Statement) -> Void
    let openPage: (String) -> Void
    /// A node to focus, asked for from elsewhere; cleared once focused.
    @Binding var focusRequest: String?

    /// What the reader chose in the Graph, kept while they look at another view.
    fileprivate final class Selection: ObservableObject {
        @Published var query = ""
        @Published var scope = Scope.overview
        @Published var filter: Filter
        @Published var focus: String?
        @Published var selectedEdge: String?

        init(filter: Filter) { self.filter = filter }
    }

    @StateObject private var selection: Selection
    private let keep: (Selection) -> Void

    init(map: BookKnowledgeMap, tint: Color, openSource: @escaping (BookKnowledgeMap.Source) -> Void,
         review: @escaping (KnowledgeRelationship) -> Void,
         reviewStatuses: [KnowledgeRelationship.Key: KnowledgeReviewSnapshot.Status],
         merge: @escaping (BookKnowledgeMap.Concept) -> Void,
         separate: @escaping (String) -> Void, conceptPages: [String: BookWiki.ConceptPage] = [:],
         openStatement: @escaping (BookWiki.Statement) -> Void = { _ in }, openPage: @escaping (String) -> Void = { _ in },
         currentDocument: String? = nil, focus: Binding<String?> = .constant(nil),
         selection: Selection? = nil, keep: @escaping (Selection) -> Void = { _ in }) {
        self.map = map
        self.tint = tint
        self.openSource = openSource
        self.review = review
        self.reviewStatuses = reviewStatuses
        self.merge = merge
        self.separate = separate
        self.conceptPages = conceptPages
        self.openStatement = openStatement
        self.openPage = openPage
        _focusRequest = focus
        self.keep = keep
        let defaultFilter: Filter = map.concepts.contains { $0.kind == .concept } ? .concepts : .documents
        let initial = Selection(filter: defaultFilter)
        // Only the first visit is contextual. Refreshes and tab switches keep the reader’s choices.
        if selection == nil, let id = map.initialDocumentFocus(for: currentDocument) {
            initial.focus = id
            initial.scope = .local
            initial.filter = .all
        }
        _selection = StateObject(wrappedValue: selection ?? initial)
    }

    private var hasSemanticRelations: Bool { map.edges.contains { $0.kind.semanticPredicate != nil } }

    private var nodesByID: [String: BookKnowledgeMap.Concept] {
        Dictionary(uniqueKeysWithValues: map.concepts.map { ($0.id, $0) })
    }

    private func includesInGraph(_ node: BookKnowledgeMap.Concept) -> Bool {
        selection.filter.includes(node) &&
            (selection.filter != .semantic || map.connections(for: node.id).contains { $0.kind.semanticPredicate != nil })
    }

    private var visibleNodes: [BookKnowledgeMap.Concept] {
        let term = selection.query.trimmingCharacters(in: .whitespacesAndNewlines)
        return map.concepts.filter { node in
            includesInGraph(node) && (term.isEmpty || node.title.localizedStandardContains(term) ||
                node.aliases.contains { $0.localizedStandardContains(term) } ||
                (node.kind == .document && node.sources.first?.chapter.localizedStandardContains(term) == true))
        }
    }

    private var focusedNode: BookKnowledgeMap.Concept? {
        selection.focus.flatMap { nodesByID[$0] }
    }

    static let documentNodeLimit = 300

    static let neighborLimit = 20

    private func localNeighborIDs(of focus: String) -> [String] {
        // A search finds the starting node. Its neighbors need not contain the
        // search string, otherwise an exact match produces an empty local map.
        let indexed = nodesByID
        var included: Set<String> = [focus]
        return visibleConnections(for: focus).map { $0.neighbor(of: focus) }.filter { id in
            guard let node = indexed[id], includesInGraph(node) else { return false }
            return included.insert(id).inserted
        }
    }

    private func graphNodes(visible: [BookKnowledgeMap.Concept], localNeighbors: [String]) -> [BookKnowledgeMap.Concept] {
        if selection.scope == .local, let focus = selection.focus {
            let indexed = nodesByID
            return ([focus] + localNeighbors.prefix(Self.neighborLimit)).compactMap { indexed[$0] }
        }
        // Prioritize explicit links in the overview when a large project cannot
        // fit every label and node. All nodes remain available in search.
        let byDegree = visible.map { node in
            (node: node, links: map.connections(for: node.id).filter { $0.kind == .reference }.count)
        }
        // Documents get a higher cap than concepts, but still a cap: a large
        // project mounted thousands of node buttons, and its layout repels
        // every pair of nodes. The "N of M nodes" count shows what was left out.
        let limit = selection.filter == .documents ? Self.documentNodeLimit : 64
        let overview = byDegree.enumerated().sorted { left, right in
            left.element.links == right.element.links ? left.offset < right.offset : left.element.links > right.element.links
        }.prefix(limit).map { $0.element.node }
        if let focus = selection.focus, !overview.contains(where: { $0.id == focus }),
           let selected = visible.first(where: { $0.id == focus }) {
            return overview.dropLast() + [selected]
        }
        return overview
    }

    var body: some View {
        GeometryReader { geometry in
            let width = geometry.size.width
            HStack(spacing: 0) {
                sidebar
                    .frame(width: min(205, max(162, width * 0.21)))
                Divider()
                graphPanel
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                Divider()
                inspector
                    .frame(width: min(260, max(196, width * 0.25)))
            }
        }
        .onChange(of: hasSemanticRelations) { available in
            if !available && selection.filter == .semantic {
                selection.filter = map.concepts.contains { $0.kind == .concept } ? .concepts : .documents
                select(nil)
            }
        }
        .onChange(of: map.concepts.map(\.id)) { ids in
            if let focus = selection.focus, !ids.contains(focus) { select(nil) }
        }
        .onAppear {
            keep(selection)
            focusRequested()
        }
        .onChange(of: focusRequest) { _ in focusRequested() }
    }

    private func focusRequested() {
        guard let id = focusRequest else { return }
        focusRequest = nil
        if nodesByID[id] != nil {
            select(id)
            selection.scope = .local
        }
    }

    /// The knowledge page of a concept, by its name or an alias.
    private func conceptPage(for node: BookKnowledgeMap.Concept) -> BookWiki.ConceptPage? {
        ([node.title] + node.aliases).lazy.compactMap { conceptPages[BookWiki.folded($0)] }.first
    }

    private func visibleConnections(for node: String) -> [BookKnowledgeMap.Edge] {
        let edges = map.connections(for: node)
        return selection.filter == .semantic ? edges.filter { $0.kind.semanticPredicate != nil } : edges
    }

    private var sidebar: some View {
        VStack(spacing: 0) {
            HStack(spacing: 6) {
                Image(systemName: "magnifyingglass")
                    .foregroundStyle(.secondary)
                    .accessibilityHidden(true)
                TextField(words("Find a node", "搜索文稿或概念"), text: $selection.query)
                    .textFieldStyle(.plain)
                if !selection.query.isEmpty {
                    Button { selection.query = "" } label: {
                        Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(words("Clear search", "清除搜索"))
                }
            }
            .padding(8)
            .background(.primary.opacity(0.06), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
            .padding(.bottom, 8)
            .padding([.horizontal, .top], 12)

            Picker(words("Node type", "节点类型"), selection: $selection.filter) {
                ForEach(Filter.allCases.filter { $0 != .semantic || hasSemanticRelations }, id: \.self) { option in
                    Text(option.title).tag(option)
                }
            }
            .pickerStyle(.menu)
            .labelsHidden()
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding([.horizontal, .bottom], 12)

            if visibleNodes.isEmpty {
                Text(words("No matches", "没有匹配结果"))
                    .foregroundStyle(.secondary)
                    .padding(.top, 14)
                Spacer()
            } else {
                ScrollView {
                    LazyVStack(spacing: 2) {
                        ForEach(visibleNodes) { node in
                            let active = selection.focus == node.id
                            Button { select(node.id) } label: {
                                Label(node.title, systemImage: node.kind == .document ? "doc.text" : "circle.circle")
                                    .font(.callout.weight(active ? .semibold : .regular))
                                    .foregroundStyle(active ? tint : .primary)
                                    .lineLimit(2)
                                    .frame(maxWidth: .infinity, alignment: .leading)
                                    .padding(.horizontal, 8)
                                    .padding(.vertical, 7)
                                    .background(active ? tint.opacity(0.13) : .clear, in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                                    .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .accessibilityAddTraits(active ? .isSelected : [])
                            .help(node.kind == .document ? node.sources.first?.chapter ?? node.title : node.title)
                        }
                    }
                    .padding(.horizontal, 8)
                    .padding(.bottom, 10)
                }
            }
        }
        .frame(maxHeight: .infinity, alignment: .top)
        .background(Color(nsColor: .controlBackgroundColor))
    }

    private var graphPanel: some View {
        let visible = visibleNodes
        let localNeighbors = selection.scope == .local ? selection.focus.map(localNeighborIDs(of:)) ?? [] : []
        let nodes = graphNodes(visible: visible, localNeighbors: localNeighbors)
        let total = selection.scope == .local && selection.focus != nil ? localNeighbors.count + 1 : visible.count
        let ids = Set(nodes.map(\.id))
        let edges = map.edges.filter {
            ids.contains($0.source) && ids.contains($0.target) &&
                (selection.filter != .semantic || $0.kind.semanticPredicate != nil)
        }
        return VStack(spacing: 0) {
            HStack {
                Picker(words("Map scope", "图谱范围"), selection: $selection.scope) {
                    Text(words("Whole Project", "整个项目")).tag(Scope.overview)
                    Text(words("Around Selection", "只看相关")).tag(Scope.local)
                        .disabled(selection.focus == nil)
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .frame(maxWidth: 210)
                Spacer(minLength: 8)
                if nodes.count < total {
                    Text(words("Showing \(nodes.count) of \(total) nodes", "显示 \(nodes.count) / \(total) 个节点"))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
            .padding(12)
            if nodes.isEmpty {
                Text(words("No nodes match these filters", "没有符合筛选条件的节点"))
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                KnowledgeNetwork(nodes: nodes, edges: edges, focus: selection.focus, local: selection.scope == .local, tint: tint,
                                 revision: map.revision, select: select)
            }
            HStack(spacing: 12) {
                if edges.contains(where: { $0.kind == .reference }) {
                    legendItem("arrow.right", words("Link", "引用"))
                }
                if edges.contains(where: { $0.kind == .contains }) {
                    legendItem("line.diagonal", words("Source", "出处"))
                }
                if edges.contains(where: { $0.kind.ontologyPredicate != nil }) {
                    legendItem("arrow.right", words("Concept Relationship", "概念关系"))
                }
                if edges.contains(where: { $0.kind.semanticPredicate != nil }) {
                    legendItem("line.diagonal", words("Inferred", "推断"))
                        .foregroundStyle(.purple)
                }
                if nodes.contains(where: \.isTopic) {
                    legendItem("square.fill", words("Topic · its colour marks its terms", "主题（同色为同一主题的术语）"))
                }
                if nodes.contains(where: { $0.kind == .concept && $0.mentions > 0 }) {
                    legendItem("circle.fill", words("Larger, deeper: named more often in the text", "越大越深：正文提及越多"))
                }
            }
            .frame(maxWidth: .infinity)
            .padding(.vertical, 10)
        }
        .background(Color(nsColor: .textBackgroundColor))
        .onChange(of: selection.scope) { scope in
            if scope == .local && selection.focus == nil { selection.scope = .overview }
        }
    }

    private func legendItem(_ symbol: String, _ title: String) -> some View {
        Label(title, systemImage: symbol)
            .font(.caption)
            .foregroundStyle(.secondary)
            .lineLimit(1)
    }

    @ViewBuilder
    private var inspector: some View {
        if let node = focusedNode {
            let edges = visibleConnections(for: node.id)
            let indexedNodes = nodesByID
            VStack(alignment: .leading, spacing: 0) {
                VStack(alignment: .leading, spacing: 5) {
                    Text(node.title)
                        .font(.headline)
                        .lineLimit(3)
                        .accessibilityAddTraits(.isHeader)
                    Label(node.kind == .document ? words("Document", "文稿") : node.isTopic ? words("Glossary topic", "术语表主题") : words("Concept", "概念"),
                          systemImage: node.kind == .document ? "doc.text" : node.isTopic ? "square" : "circle.circle")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                    if node.kind == .document, let source = node.sources.first {
                        Text(source.chapter)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .lineLimit(2)
                        Button(words("Open Document", "打开文稿")) { openSource(source) }
                            .buttonStyle(.link)
                    } else if node.kind == .concept {
                        if node.mentions > 0 {
                            Text(words("Named in \(node.mentions) passages of the text", "正文中有 \(node.mentions) 处提及"))
                                .font(.caption).foregroundStyle(.secondary)
                        }
                        if !node.aliases.isEmpty {
                            Text(words("Also known as \(node.aliases.joined(separator: ", "))",
                                       "别名：\(node.aliases.joined(separator: "、"))"))
                                .font(.caption).foregroundStyle(.secondary)
                        }
                        Menu(words("Concept Actions", "概念操作")) {
                            Button(words("Merge as Synonym…", "合并为同义概念…")) { merge(node) }
                                .disabled(!map.concepts.contains { $0.kind == .concept && $0.id != node.id })
                            if !node.aliases.isEmpty {
                                Menu(words("Separate Alias", "拆分同义概念")) {
                                    ForEach(node.aliases, id: \.self) { alias in
                                        Button(alias) { separate(alias) }
                                    }
                                }
                            }
                        }
                        .fixedSize()
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(14)
                Divider()
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 6) {
                        if node.kind == .concept {
                            detailTitle(words("In the text", "原文中的说法"))
                            if let first = node.sources.first {
                                KnowledgeSourceRow(source: first, showsLocation: true, open: { openSource(first) })
                                if node.sources.count > 1 {
                                    DisclosureGroup(words("More sources (\(node.sources.count - 1))", "更多出处（\(node.sources.count - 1) 条）")) {
                                        ForEach(node.sources.dropFirst()) { source in
                                            KnowledgeSourceRow(source: source, showsLocation: true, open: { openSource(source) })
                                        }
                                    }
                                    .id(node.id)
                                    .font(.caption)
                                }
                            } else {
                                Text(words("No source passage attached", "未附原文依据"))
                                    .font(.caption).foregroundStyle(.secondary)
                            }
                        }
                        detailTitle(words("Connections and evidence", "关系与出处"))
                        if edges.isEmpty {
                            Text(words("No connections in this view", "当前视图没有关联"))
                                .font(.callout)
                                .foregroundStyle(.secondary)
                        }
                        ForEach(edges) { edge in
                            if let neighbor = indexedNodes[edge.neighbor(of: node.id)],
                               let subject = indexedNodes[edge.source]?.title, let object = indexedNodes[edge.target]?.title {
                                let status = (edge.kind.ontologyPredicate ?? edge.kind.semanticPredicate).flatMap {
                                    reviewStatuses[KnowledgeRelationship.Key(subject, $0, object)]
                                }
                                connectionRow(KnowledgeGraphConnection(edge: edge, subject: subject, object: object,
                                                                       reviewStatus: status), from: node.id, neighbor: neighbor)
                            }
                        }
                        if node.kind == .concept, let page = conceptPage(for: node) {
                            knowledgePage(page)
                        }
                    }
                    .padding(12)
                }
            }
            .frame(maxHeight: .infinity, alignment: .topLeading)
        } else {
            VStack(spacing: 6) {
                Image(systemName: "point.3.connected.trianglepath.dotted")
                    .font(.title2)
                    .accessibilityHidden(true)
                Text(words("Where should we start?", "从哪里开始？"))
                    .font(.callout)
                Text(words("Search or choose a term or document to see what it connects to and open its sources.",
                           "搜索或选中一个文稿、概念，就能看相关内容和原文出处。"))
                    .font(.caption)
                    .multilineTextAlignment(.center)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(.horizontal, 16)
            .foregroundStyle(.secondary)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    /// What the AI-written pages say about a concept, chapter by chapter.
    private func knowledgePage(_ page: BookWiki.ConceptPage) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 5) {
                detailTitle(words("Knowledge Page", "知识页"))
                KnowledgeAIBadge()
            }
            .accessibilityElement(children: .combine)
            ForEach(Array(page.entries.prefix(3).enumerated()), id: \.offset) { _, entry in
                Button { openStatement(entry.note) } label: {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(entry.chapterTitle).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                        Text(entry.note.text).font(.callout).foregroundStyle(.primary).fixedSize(horizontal: false, vertical: true)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(7)
                    .contentShape(Rectangle())
                }
                .buttonStyle(KnowledgeStatementStyle())
                .help(words("Go to the passage this comes from", "前往这句话的出处"))
            }
            Button(page.entries.count > 3 ? words("Open Knowledge Page (\(page.entries.count) chapters)", "打开知识页（\(page.entries.count) 章）")
                   : words("Open Knowledge Page", "打开知识页")) { openPage(page.id) }
                .buttonStyle(.link)
                .font(.caption)
                .padding(.horizontal, 7)
        }
        .padding(.bottom, 6)
    }

    private func detailTitle(_ title: String) -> some View {
        Text(title)
            .font(.caption.weight(.semibold))
            .foregroundStyle(.secondary)
            .accessibilityAddTraits(.isHeader)
            .padding(.vertical, 3)
    }

    private func connectionRow(_ connection: KnowledgeGraphConnection, from node: String,
                               neighbor: BookKnowledgeMap.Concept) -> some View {
        let id = connection.edge.id
        return HStack(alignment: .top, spacing: 4) {
            connectionDisclosure(connection, from: node, neighbor: neighbor)
            Button { select(neighbor.id) } label: {
                Image(systemName: "arrow.right")
                    .font(.caption.weight(.semibold))
                    .frame(width: 28, height: 28)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .foregroundStyle(tint)
            .accessibilityLabel(words("Focus on \(neighbor.title)", "聚焦「\(neighbor.title)」"))
            .help(words("Focus on \(neighbor.title)", "聚焦「\(neighbor.title)」"))
        }
        .padding(7)
        .background((selection.selectedEdge == id ? tint.opacity(0.10) : .primary.opacity(0.04)),
                    in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
    }

    private func connectionDisclosure(_ connection: KnowledgeGraphConnection, from node: String,
                                      neighbor: BookKnowledgeMap.Concept) -> some View {
        let id = connection.edge.id
        return DisclosureGroup(isExpanded: Binding(get: { selection.selectedEdge == id }, set: { expanded in
            if expanded { selection.selectedEdge = id }
            else if selection.selectedEdge == id { selection.selectedEdge = nil }
        })) {
            VStack(alignment: .leading, spacing: 6) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(connection.subject).fontWeight(.medium)
                    Text(connection.predicateLabel).foregroundStyle(.secondary)
                    Text(connection.object).fontWeight(.medium)
                }
                .font(.caption)
                .accessibilityElement(children: .combine)
                Text(connection.provenance + (connection.reviewLabel.map { " · " + $0 } ?? ""))
                    .font(.caption)
                    .foregroundStyle(.secondary)
                if connection.evidence.isEmpty {
                    Text(connection.evidenceLabel).font(.caption).foregroundStyle(.secondary)
                } else {
                    ForEach(connection.evidence) { source in
                        KnowledgeSourceRow(source: source, fullQuote: true, showsLocation: true, open: { openSource(source) })
                    }
                }
                if let relationship = connection.relationship {
                    Button(words("Review Relationship…", "审阅关系…")) { review(relationship) }
                        .buttonStyle(.link)
                }
            }
            .padding(.vertical, 6)
        } label: {
            VStack(alignment: .leading, spacing: 3) {
                Text(neighbor.title).font(.callout.weight(.medium)).lineLimit(2)
                Text(connection.relationLabel(from: node) + " · " + connection.evidenceLabel)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private func select(_ id: String?) {
        if let id {
            if selection.focus == nil { selection.scope = .local }
            if let node = nodesByID[id], !selection.filter.includes(node) { selection.filter = .all }
            if !visibleNodes.contains(where: { $0.id == id }) { selection.query = "" }
        } else {
            selection.scope = .overview
        }
        selection.focus = id
        selection.selectedEdge = nil
    }
}

private struct KnowledgeNetwork: View {
    let nodes: [BookKnowledgeMap.Concept]
    let edges: [BookKnowledgeMap.Edge]
    let focus: String?
    let local: Bool
    let tint: Color
    /// Which build of the map the nodes come from.
    let revision: UUID
    let select: (String?) -> Void

    private struct NodeMovement {
        let id: String
        let offset: CGSize
    }

    private final class Viewport: ObservableObject {
        @Published var layout: [String: CGPoint] = [:]
        @Published var hovered: String?
        @Published var scale: CGFloat = 1
        @Published var offset = CGSize.zero
        @Published var nodeMovement: NodeMovement?
        /// The node the layout was centred on, so a refreshed map of the
        /// same view can start from where its nodes already are.
        var layoutCenter: String??
        /// The map the layout was made for: a new build refreshes in place,
        /// while a new filter or search lays the nodes out afresh.
        var layoutRevision: UUID?
        var grabOffset: CGSize?
        var settling: Task<Void, Never>?
    }

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @StateObject private var viewport = Viewport()
    @GestureState private var drag = CGSize.zero
    @GestureState private var draggingNode = false

    /// What a node's look means: its colour is the topic it is filed under,
    /// its size and depth how often the book's prose names it.
    private struct Appearance {
        let topicColor: [String: Color]
        let heat: [String: CGFloat]

        init(nodes: [BookKnowledgeMap.Concept], edges: [BookKnowledgeMap.Edge]) {
            let topics = nodes.filter(\.isTopic).map(\.id).sorted()
            var colors: [String: Color] = [:]
            for (index, topic) in topics.enumerated() {
                colors[topic] = Self.palette[index % Self.palette.count]
            }
            for edge in edges where edge.kind == .ontology(.partOf) && colors[edge.source] == nil {
                if let color = colors[edge.target] { colors[edge.source] = color }
            }
            topicColor = colors
            let most = CGFloat(nodes.map(\.mentions).max() ?? 0)
            heat = most > 0
                ? Dictionary(uniqueKeysWithValues: nodes.map { ($0.id, sqrt(CGFloat($0.mentions)) / sqrt(most)) })
                : [:]
        }

        /// Tableau's categorical palette, whose hues stay apart, then three more.
        static let palette: [Color] = paletteHex.map(color)

        // Typed apart from the mapping: as one expression the compiler could
        // not type-check it in reasonable time.
        private static let paletteHex: [UInt32] = [
            0x4E79A7, 0xF28E2B, 0xE15759, 0x76B7B2, 0x59A14F, 0xEDC948, 0xB07AA1, 0xFF9DA7, 0x9C755F, 0x79706E,
            0x2F4B7C, 0xA0CBE8, 0x8CD17D,
        ]

        private static func color(_ hex: UInt32) -> Color {
            let red = Double((hex >> 16) & 0xFF) / 255
            let green = Double((hex >> 8) & 0xFF) / 255
            let blue = Double(hex & 0xFF) / 255
            return Color(red: red, green: green, blue: blue)
        }
    }

    var body: some View {
        GeometryReader { geometry in
            let size = geometry.size
            let points = scaledPoints(in: size)
            let dragged = viewport.grabOffset == nil ? nil : viewport.nodeMovement?.id
            let spotlight = dragged ?? viewport.hovered ?? focus
            let adjacent = Set(edges.filter { $0.source == spotlight || $0.target == spotlight }.flatMap { [$0.source, $0.target] })
            // Size nodes by their links; a document's place in its folder
            // (contains) says nothing about how central it is.
            let degree = Dictionary(edges.filter { $0.kind != .contains }.flatMap {
                [($0.source, 1), ($0.target, 1)]
            }, uniquingKeysWith: +)
            let look = Appearance(nodes: nodes, edges: edges)
            ZStack(alignment: .topLeading) {
                Rectangle()
                    .fill(.clear)
                    .contentShape(Rectangle())
                    .gesture(DragGesture(minimumDistance: 4)
                        .updating($drag) { value, state, _ in state = value.translation }
                        .onEnded { value in
                            viewport.offset.width += value.translation.width
                            viewport.offset.height += value.translation.height
                        }
                        .exclusively(before: TapGesture().onEnded {
                            clearHover()
                            select(nil)
                        }))
                    .accessibilityHidden(true)
                Canvas { context, _ in
                    for edge in edges.reversed() {
                        guard let start = points[edge.source], let end = points[edge.target] else { continue }
                        let highlighted = edge.source == spotlight || edge.target == spotlight
                        let predicate = edge.kind.ontologyPredicate ?? edge.kind.semanticPredicate
                        let directed = edge.kind == .reference || predicate?.isDirected == true
                        let color = edgeColor(edge.kind, highlighted: highlighted, hasSpotlight: spotlight != nil)
                        let radius = diameter(of: edge.target, degree: degree, look: look) / 2
                        let path = edgePath(from: start, to: end, arrowInset: directed ? radius + 3 : nil)
                        context.stroke(path, with: .color(color),
                                       lineWidth: highlighted || predicate != nil ? 1.9 : directed ? 1.35 : 1)
                    }
                }
                .allowsHitTesting(false)
                .accessibilityHidden(true)

                ForEach(nodes) { node in
                    if let point = points[node.id] {
                        let active = focus == node.id
                        let hovered = viewport.hovered == node.id
                        let highlighted = spotlight == nil || spotlight == node.id || adjacent.contains(node.id)
                        let diameter = diameter(of: node.id, degree: degree, look: look)
                        Button { select(node.id) } label: {
                            let color: Color = node.kind == .concept ? look.topicColor[node.id] ?? tint : .secondary
                            // Rarely named terms are paler; topics stay solid.
                            let depth = node.isTopic || node.kind == .document ? 0.95 : 0.4 + 0.55 * (look.heat[node.id] ?? 1)
                            RoundedRectangle(cornerRadius: node.kind == .document || node.isTopic ? ReaderLook.cornerSmall : ReaderLook.cornerLarge)
                                .fill((hovered || active ? tint : color).opacity(highlighted || active ? depth : 0.2))
                                .frame(width: diameter, height: diameter)
                                .padding(3)
                                .background(active || hovered ? tint.opacity(active ? 0.23 : 0.13) : .clear, in: Circle())
                                .frame(width: max(diameter + 6, nodes.count > 90 ? 18 : 24),
                                       height: max(diameter + 6, nodes.count > 90 ? 18 : 24))
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(node.title)
                        .accessibilityValue(node.kind == .document ? words("Document", "文稿") : words("Concept", "概念"))
                        .accessibilityAddTraits(active ? .isSelected : [])
                        .onHover { hovering in
                            if hovering {
                                viewport.hovered = node.id
                                updateCursor()
                            } else if viewport.hovered == node.id {
                                clearHover()
                            }
                        }
                        .highPriorityGesture(nodeDrag(for: node.id))
                        .position(point)
                    }
                }
                ForEach(labels(in: size, points: points, degree: degree, look: look)) { label in
                    Text(label.title)
                        .font(.caption.weight(label.prominent ? .semibold : .medium))
                        .foregroundStyle(label.prominent ? .primary : .secondary)
                        .lineLimit(1)
                        .padding(.horizontal, 5)
                        .padding(.vertical, 2)
                        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: ReaderLook.cornerSmall))
                        .frame(maxWidth: min(160, size.width))
                        .position(label.point)
                        .allowsHitTesting(false)
                        .accessibilityHidden(true)
                }
            }
        }
        .coordinateSpace(name: "knowledgeGraphCanvas")
        .background {
            KnowledgeScrollWheel { delta, cursor, size in
                zoom(exp(delta), centeredAt: cursor, in: size)
            }
            .allowsHitTesting(false)
        }
        .background(.primary.opacity(0.024), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
        .clipShape(RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
        .overlay(alignment: .bottomTrailing) { zoomControls.padding(9) }
        .padding(.horizontal, 10)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(words("Relationship graph", "关系图"))
        .task(id: layoutID) {
            let ids = nodes.map(\.id)
            let center = local ? focus : nil
            // When the book is rebuilt the map refreshes in place: nodes keep
            // their places, new ones settle beside their neighbours, and the
            // reader's zoom and pan stay put.
            let rebuilt = viewport.layoutRevision.map { $0 != revision } ?? false
            let kept = rebuilt && viewport.layoutCenter == .some(center) ? viewport.layout : [:]
            let refreshing = !ids.isEmpty && ids.filter { kept[$0] != nil }.count * 2 >= ids.count
            let seed = refreshing ? kept : [:]
            let worker = Task.detached(priority: .userInitiated) {
                KnowledgeLayout.positions(ids: ids, edges: edges, center: center, seed: seed)
            }
            let positions = await withTaskCancellationHandler { await worker.value } onCancel: { worker.cancel() }
            if !Task.isCancelled {
                viewport.layout = positions
                viewport.layoutCenter = .some(center)
                viewport.layoutRevision = revision
                if viewport.hovered.map({ positions[$0] == nil }) ?? false { clearHover() }
                if !refreshing {
                    clearHover()
                    fit()
                }
            }
        }
        .onDisappear {
            clearHover()
            stopNodeMovement()
        }
        .onChange(of: draggingNode) { active in
            if !active, viewport.grabOffset != nil { stopNodeMovement() }
        }
    }

    private func clearHover() {
        guard viewport.hovered != nil else { return }
        viewport.hovered = nil
        updateCursor()
    }

    private func updateCursor() {
        if viewport.grabOffset != nil { NSCursor.closedHand.set() }
        else if viewport.hovered != nil { NSCursor.pointingHand.set() }
        else { NSCursor.arrow.set() }
    }

    private func scaledPoints(in size: CGSize) -> [String: CGPoint] {
        let width = max(0, size.width - 52) * viewport.scale
        let height = max(0, size.height - 48) * viewport.scale
        let center = CGPoint(x: size.width / 2 + viewport.offset.width + drag.width,
                             y: size.height / 2 + viewport.offset.height + drag.height)
        var points = viewport.layout.mapValues { point in
            CGPoint(x: center.x + (point.x - 0.5) * width, y: center.y + (point.y - 0.5) * height)
        }
        if let movement = viewport.nodeMovement, let original = points[movement.id] {
            points[movement.id] = CGPoint(x: original.x + movement.offset.width, y: original.y + movement.offset.height)
        }
        return points
    }

    private func nodeDrag(for id: String) -> some Gesture {
        DragGesture(minimumDistance: 5, coordinateSpace: .named("knowledgeGraphCanvas"))
            .updating($draggingNode) { _, active, _ in active = true }
            .onChanged { value in
                let returningOffset = viewport.nodeMovement.flatMap { $0.id == id ? $0.offset : nil }
                let origin = viewport.grabOffset ?? returningOffset ?? .zero
                if viewport.grabOffset == nil {
                    viewport.settling?.cancel()
                    viewport.settling = nil
                    viewport.grabOffset = origin
                    updateCursor()
                }
                viewport.nodeMovement = NodeMovement(id: id, offset: CGSize(
                    width: origin.width + value.translation.width, height: origin.height + value.translation.height))
            }
            .onEnded { value in
                guard let origin = viewport.grabOffset else { return }
                viewport.grabOffset = nil
                updateCursor()
                if reduceMotion { stopNodeMovement(); return }
                let offset = CGSize(width: origin.width + value.translation.width,
                                    height: origin.height + value.translation.height)
                // The projected translation carries the direction and speed of the release.
                let projected = value.predictedEndTranslation
                let velocity = CGSize(width: (projected.width - value.translation.width) * 4,
                                      height: (projected.height - value.translation.height) * 4)
                settle(id: id, offset: offset, velocity: velocity)
            }
    }

    private func settle(id: String, offset: CGSize, velocity: CGSize) {
        viewport.nodeMovement = NodeMovement(id: id, offset: offset)
        // Update the shared point coordinates so the node and its edges settle together.
        viewport.settling = Task { [weak viewport] in
            let clock = ContinuousClock()
            let start = clock.now
            let decayRate = 11.0
            let frequency = 16.0
            while let viewport, !Task.isCancelled {
                let elapsed = start.duration(to: clock.now).components
                let seconds = Double(elapsed.seconds) + Double(elapsed.attoseconds) / 1e18
                if seconds >= 0.8 {
                    viewport.nodeMovement = nil
                    viewport.settling = nil
                    return
                }
                // An underdamped spring crosses equilibrium and loses amplitude over time.
                let decay = exp(-decayRate * seconds)
                let angle = frequency * seconds
                let velocityFactor = decay * sin(angle) / frequency
                let offsetFactor = decay * cos(angle) + decayRate * velocityFactor
                viewport.nodeMovement = NodeMovement(id: id, offset: CGSize(
                    width: offset.width * offsetFactor + velocity.width * velocityFactor,
                    height: offset.height * offsetFactor + velocity.height * velocityFactor))
                try? await Task.sleep(for: .milliseconds(16))
            }
        }
    }

    private func stopNodeMovement() {
        viewport.settling?.cancel()
        viewport.settling = nil
        if viewport.grabOffset != nil {
            viewport.grabOffset = nil
            updateCursor()
        }
        viewport.nodeMovement = nil
    }

    private func zoom(_ multiplier: CGFloat, centeredAt point: CGPoint? = nil, in size: CGSize = .zero) {
        let previous = viewport.scale
        let next = min(5, max(0.7, previous * multiplier))
        let ratio = next / previous
        let delta = point.map { CGPoint(x: $0.x - size.width / 2, y: $0.y - size.height / 2) } ?? .zero
        viewport.offset = CGSize(width: viewport.offset.width * ratio + delta.x * (1 - ratio),
                                 height: viewport.offset.height * ratio + delta.y * (1 - ratio))
        viewport.scale = next
    }

    private var zoomControls: some View {
        HStack(spacing: 2) {
            zoomButton("minus", words("Zoom out", "缩小")) { zoom(0.8) }
                .disabled(viewport.scale <= 0.7)
            zoomButton("plus", words("Zoom in", "放大")) { zoom(1.25) }
                .disabled(viewport.scale >= 5)
            zoomButton("arrow.up.left.and.down.right.magnifyingglass", words("Fit to view", "适合画布"), action: fit)
                .disabled(viewport.scale == 1 && viewport.offset == .zero)
        }
        .padding(3)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
    }

    private func zoomButton(_ image: String, _ title: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: image).frame(width: 24, height: 24)
        }
        .buttonStyle(.borderless)
        .accessibilityLabel(title)
        .help(title)
    }

    private func fit() {
        stopNodeMovement()
        viewport.scale = 1
        viewport.offset = .zero
    }

    private struct NodeLabel: Identifiable {
        let id: String
        let title: String
        let point: CGPoint
        let prominent: Bool
    }

    /// Names as many nodes as fit without overlapping, the best-linked
    /// first, so a topic's hub is named before the terms around it.
    private func labels(in size: CGSize, points: [String: CGPoint], degree: [String: Int], look: Appearance) -> [NodeLabel] {
        let prominent = [viewport.nodeMovement?.id, viewport.hovered, focus].compactMap { $0 }
        // Topics first, then the most named terms, then the best linked.
        func rank(_ node: BookKnowledgeMap.Concept) -> (Int, CGFloat, Int) {
            (node.isTopic ? 1 : 0, look.heat[node.id] ?? 0, degree[node.id, default: 0])
        }
        let ranked = nodes.enumerated().sorted { left, right in
            let first = rank(left.element), second = rank(right.element)
            return first == second ? left.offset < right.offset : first > second
        }.map(\.element)
        let byID = Dictionary(uniqueKeysWithValues: nodes.map { ($0.id, $0) })
        let candidates = prominent + ranked.prefix(local ? 21 : 96).map(\.id)
        var seen = Set<String>()
        var labels: [NodeLabel] = []
        var taken: [CGRect] = []
        for id in candidates where seen.insert(id).inserted {
            guard let point = points[id], CGRect(origin: .zero, size: size).contains(point),
                  let node = byID[id] else { continue }
            let label = CGPoint(x: min(max(point.x, 80), max(80, size.width - 80)),
                                y: min(point.y + 19, size.height - 10))
            let wide = node.title.unicodeScalars.contains(where: BookKnowledgeMap.isCJK)
            let width = min(160, CGFloat(node.title.count) * (wide ? 12 : 6.5) + 12)
            let frame = CGRect(x: label.x - width / 2, y: label.y - 9, width: width, height: 18)
            let hasPriority = prominent.contains(id)
            if hasPriority || !taken.contains(where: { $0.intersects(frame) }) {
                labels.append(NodeLabel(id: id, title: node.title, point: label, prominent: hasPriority))
                taken.append(frame)
            }
        }
        return labels
    }

    private func diameter(of id: String, degree: [String: Int], look: Appearance) -> CGFloat {
        let base: CGFloat = nodes.count > 90 ? 6 : 10
        let size: CGFloat
        if look.topicColor[id] != nil, nodes.first(where: { $0.id == id })?.isTopic == true {
            size = base + 8 + min(6, sqrt(CGFloat(degree[id, default: 0])))
        } else if let heat = look.heat[id] {
            size = base - 3 + 13 * heat
        } else {
            size = base + min(11, sqrt(CGFloat(degree[id, default: 0])) * 1.7)
        }
        return id == focus ? max(size, 16) : size
    }

    private func edgeColor(_ kind: BookKnowledgeMap.Edge.Kind, highlighted: Bool, hasSpotlight: Bool) -> Color {
        if kind.semanticPredicate != nil {
            return .purple.opacity(highlighted || !hasSpotlight ? 0.9 : 0.19)
        }
        let opacity = hasSpotlight ? 0.12 : kind == .contains ? 0.26 : 0.48
        return highlighted ? tint.opacity(0.82) : .secondary.opacity(opacity)
    }

    private func edgePath(from start: CGPoint, to end: CGPoint, arrowInset: CGFloat?) -> Path {
        var path = Path()
        path.move(to: start)
        path.addLine(to: end)
        if let arrowInset, hypot(end.x - start.x, end.y - start.y) > arrowInset + 6 {
            let angle = atan2(end.y - start.y, end.x - start.x)
            let tip = CGPoint(x: end.x - arrowInset * cos(angle), y: end.y - arrowInset * sin(angle))
            for offset: CGFloat in [-0.48, 0.48] {
                let back = angle + offset
                let tail = CGPoint(x: tip.x - 7 * cos(back), y: tip.y - 7 * sin(back))
                path.move(to: tail)
                path.addLine(to: tip)
            }
        }
        return path
    }

    private var layoutID: [String] {
        let relationships = edges.filter { $0.kind.ontologyPredicate != nil || $0.kind.semanticPredicate != nil }.map(\.id)
        return [revision.uuidString] + (local ? [focus ?? ""] : []) + nodes.map(\.id) + relationships
    }
}

/// Where the Graph puts its nodes.
enum KnowledgeLayout {
    /// Lays the nodes out with a force simulation. With a `seed` from the
    /// previous layout it only settles what changed: known nodes start where
    /// they were and new ones next to the neighbours they already have.
    static func positions(ids: [String], edges: [BookKnowledgeMap.Edge], center: String?,
                                 seed: [String: CGPoint] = [:]) -> [String: CGPoint] {
        guard ids.count > 1 else { return Dictionary(uniqueKeysWithValues: ids.map { ($0, CGPoint(x: 0.5, y: 0.5)) }) }
        let indices = Dictionary(uniqueKeysWithValues: ids.enumerated().map { ($0.element, $0.offset) })
        let origin = center.flatMap { indices[$0] }
        let springs = edges.compactMap { edge -> (Int, Int, CGFloat)? in
            guard let source = indices[edge.source], let target = indices[edge.target] else { return nil }
            let weight: CGFloat
            switch edge.kind {
            case .ontology, .semantic, .reference: weight = 1
            case .contains: weight = 0.65
            }
            return (source, target, weight)
        }
        var points = ids.indices.map { index in
            let angle = CGFloat(index) * 2.399963
            let radius = 0.42 * sqrt(CGFloat(index + 1) / CGFloat(ids.count))
            return CGPoint(x: cos(angle) * radius, y: sin(angle) * radius)
        }
        let seeded = ids.map { seed[$0].map { CGPoint(x: $0.x - 0.5, y: $0.y - 0.5) } }
        if seeded.contains(where: { $0 != nil }) {
            for index in ids.indices { if let known = seeded[index] { points[index] = known } }
            for index in ids.indices where seeded[index] == nil {
                let neighbours = springs.compactMap { first, second, _ -> CGPoint? in
                    if first == index { return seeded[second] }
                    if second == index { return seeded[first] }
                    return nil
                }
                guard !neighbours.isEmpty else { continue }
                let angle = CGFloat(index) * 2.399963
                points[index] = CGPoint(x: neighbours.map(\.x).reduce(0, +) / CGFloat(neighbours.count) + cos(angle) * 0.04,
                                        y: neighbours.map(\.y).reduce(0, +) / CGFloat(neighbours.count) + sin(angle) * 0.04)
            }
        }
        let settling = seeded.contains { $0 != nil }
        let iterations = settling ? 48 : 160
        // Fruchterman–Reingold: every pair repels by k²/d and every link
        // pulls by d²/k. Gravity is set so the repulsion of n nodes balances
        // at about `spread` from the centre; without it, groups that share
        // no link drift apart until the frame stops them at its edges.
        let k = 0.6 / sqrt(CGFloat(ids.count))
        let spread: CGFloat = 0.5
        let gravity = k * k * CGFloat(ids.count) / (spread * spread)
        let heat: CGFloat = settling ? 0.03 : 0.08
        for iteration in 0..<iterations {
            if Task.isCancelled { return [:] }
            let temperature = heat * CGFloat(iterations - iteration) / CGFloat(iterations) + 0.002
            // On a refresh the reader's map holds still: known nodes only
            // ease a little while new ones find their places.
            let knownTemperature = settling ? temperature * 0.04 : temperature
            var change = points.map { CGPoint(x: -$0.x * gravity, y: -$0.y * gravity) }
            for first in points.indices {
                for second in (first + 1)..<points.count {
                    let x = points[first].x - points[second].x, y = points[first].y - points[second].y
                    let scale = k * k / max(0.0001, x * x + y * y)
                    change[first].x += x * scale
                    change[first].y += y * scale
                    change[second].x -= x * scale
                    change[second].y -= y * scale
                }
            }
            for (first, second, weight) in springs {
                let x = points[first].x - points[second].x, y = points[first].y - points[second].y
                let scale = max(0.001, hypot(x, y)) / k * weight
                change[first].x -= x * scale
                change[first].y -= y * scale
                change[second].x += x * scale
                change[second].y += y * scale
            }
            for index in points.indices {
                if index == origin {
                    points[index] = .zero
                    continue
                }
                let length = hypot(change[index].x, change[index].y)
                let limit = settling && seeded[index] != nil ? knownTemperature : temperature
                let step = length > limit ? limit / length : 1
                points[index].x = min(0.48, max(-0.48, points[index].x + change[index].x * step))
                points[index].y = min(0.48, max(-0.48, points[index].y + change[index].y * step))
            }
        }
        return Dictionary(uniqueKeysWithValues: zip(ids, points.map { CGPoint(x: 0.5 + $0.x, y: 0.5 + $0.y) }))
    }
}

private struct KnowledgeScrollWheel: NSViewRepresentable {
    var zoom: (CGFloat, CGPoint, CGSize) -> Void

    func makeNSView(context: Context) -> WheelView { WheelView() }

    func updateNSView(_ view: WheelView, context: Context) {
        view.zoom = zoom
        // A map the user has left stays mounted, faded out and disabled, so
        // its monitor must not take the scroll wheel from the reader on top.
        view.isActive = context.environment.isEnabled
    }

    static func dismantleNSView(_ view: WheelView, coordinator: ()) { view.stop() }

    final class WheelView: NSView {
        var zoom: ((CGFloat, CGPoint, CGSize) -> Void)?
        var isActive = true
        private var monitor: Any?
        override var isFlipped: Bool { true }

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            stop()
            guard window != nil else { return }
            monitor = NSEvent.addLocalMonitorForEvents(matching: .scrollWheel) { [weak self] event in
                guard let self, isActive, !isHiddenOrHasHiddenAncestor, let window else { return event }
                let position: CGPoint
                if event.window === window {
                    position = event.locationInWindow
                } else if event.window == nil && window.isKeyWindow {
                    position = window.convertPoint(fromScreen: event.locationInWindow)
                } else {
                    return event
                }
                let cursor = convert(position, from: nil)
                guard bounds.contains(cursor), event.scrollingDeltaY != 0 else { return event }
                let sensitivity: CGFloat = event.hasPreciseScrollingDeltas ? 0.007 : 0.10
                zoom?(event.scrollingDeltaY * sensitivity, cursor, bounds.size)
                return nil
            }
        }

        func stop() {
            if let monitor { NSEvent.removeMonitor(monitor) }
            monitor = nil
        }
    }
}

struct KnowledgeSourceRow: View {
    let source: BookKnowledgeMap.Source
    var fullQuote = false
    var showsLocation = false
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            HStack(alignment: .top, spacing: 12) {
                VStack(alignment: .leading, spacing: 5) {
                    Text(source.heading.flatMap { $0 == source.chapterTitle ? nil : $0 }
                        .map { "\(source.chapterTitle)  ›  \($0)" } ?? source.chapterTitle)
                        .font(.callout.weight(.semibold))
                        .lineLimit(2)
                    if showsLocation {
                        Text(source.chapter)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .lineLimit(2)
                            .truncationMode(.middle)
                            .help(source.chapter)
                    }
                    if !source.excerpt.isEmpty {
                        Text(source.excerpt)
                            .font(.callout)
                            .foregroundStyle(.secondary)
                            .lineLimit(fullQuote ? nil : 3)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                Image(systemName: "chevron.right")
                    .font(.caption)
                    .foregroundStyle(.tint)
                    .accessibilityHidden(true)
            }
            .padding(9)
            .background(.primary.opacity(0.04), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(showsLocation && source.anchor == nil
              ? words("Open source document", "打开来源文稿")
              : words("Go to this passage", "跳到这段原文"))
    }
}

/// Counts the matrix off the main thread whenever the map changes, keeping
/// the last one on screen until the new one is ready.
private struct ConceptMatrixHost: View {
    let map: BookKnowledgeMap
    let tint: Color
    let passages: (() async -> BookPassageIndex?)?
    let open: (BookPassageIndex.Passage) -> Void
    @State private var matrix: ConceptMatrix?
    @State private var failed = false
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        Group {
            if let matrix, !matrix.rows.isEmpty {
                ConceptMatrixView(matrix: matrix, tint: tint, open: open)
                    .transition(.opacity)
            } else if matrix != nil || failed {
                Text(failed ? words("Couldn’t read the book’s chapters.", "无法读取本书的章节。")
                     : words("None of the concepts appear in the chapters’ text.", "章节正文中没有出现这些概念。"))
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ProgressView(words("Counting concepts in each chapter…", "正在统计各章中的概念…"))
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .animation(reduceMotion ? nil : ReaderLook.slow, value: matrix == nil)
        .task(id: map.revision) {
            guard let index = await passages?() else {
                failed = true
                return
            }
            let map = map
            let worker = Task.detached(priority: .userInitiated) { try? ConceptMatrix.build(map: map, index: index) }
            let built = await withTaskCancellationHandler { await worker.value } onCancel: { worker.cancel() }
            guard !Task.isCancelled else { return }
            failed = built == nil
            if let built { matrix = built }
        }
    }
}
