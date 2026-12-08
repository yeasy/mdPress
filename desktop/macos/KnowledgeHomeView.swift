import SwiftUI

/// Knowledge Base Home view: Topics, Recently Compiled Source Cards, Concept Detail with
/// citations and one-click corrections, and Needs-Attention queue.
struct KnowledgeHomeView: View {
    enum SectionTab: String, CaseIterable, Identifiable {
        case topics
        case recent
        case attention

        var id: String { rawValue }

        var title: String {
            switch self {
            case .topics: words("Topics", "主题")
            case .recent: words("Recent Sources", "最近吸收")
            case .attention: words("Needs Attention", "待处理")
            }
        }
    }

    @ObservedObject var controller: KnowledgeBaseController
    let openCitation: (KnowledgeCitation) -> Void
    let close: () -> Void

    @State private var tab: SectionTab = .topics
    /// The topic or concept whose neighborhood is shown as a graph, if any.
    @State private var graphLayer: KnowledgeMapProjection.Layer?
    @State private var selectedConceptSlug: String?
    @State private var searchFilter = ""

    private var selectedConcept: KnowledgeConceptPage? {
        guard let slug = selectedConceptSlug else { return nil }
        return controller.snapshot.concepts.first { $0.slug == slug }
    }

    var body: some View {
        VStack(spacing: 0) {
            headerBar
            Divider()
            if let concept = selectedConcept {
                conceptDetail(concept)
            } else if let layer = graphLayer {
                KnowledgeGraphView(
                    snapshot: controller.snapshot,
                    layer: Binding(get: { layer }, set: { graphLayer = $0 }),
                    searchFilter: "",
                    openConcept: { slug in
                        selectedConceptSlug = slug
                    },
                    openCitation: openCitation
                )
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 16) {
                        switch tab {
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
    }

    // The sections get a row of their own: beside the title, a segmented
    // control that doesn't fit draws over it instead of shrinking.
    private var headerBar: some View {
        VStack(alignment: .leading, spacing: 8) {
            titleRow
            if selectedConcept == nil && graphLayer == nil {
                HStack(spacing: 12) {
                    Picker("", selection: $tab) {
                        ForEach(SectionTab.allCases) { item in
                            Text(tabLabel(item)).tag(item)
                        }
                    }
                    .pickerStyle(.segmented)
                    .labelsHidden()
                    .fixedSize()

                    Spacer(minLength: 0)

                    if tab != .attention {
                        TextField(words("Filter…", "筛选…"), text: $searchFilter)
                            .textFieldStyle(.roundedBorder)
                            .frame(width: 180)
                            .controlSize(.small)
                    }
                }
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
    }

    private var titleRow: some View {
        HStack(spacing: 12) {
            if selectedConcept != nil || graphLayer != nil {
                Button {
                    if selectedConcept != nil {
                        selectedConceptSlug = nil
                    } else {
                        graphLayer = nil
                    }
                } label: {
                    Label(words("Back", "返回"), systemImage: "chevron.left")
                }
                .buttonStyle(.borderless)
            } else {
                Text(words("Knowledge Base", "知识首页"))
                    .font(.headline)
                    .lineLimit(1)
            }

            Spacer()

            if controller.record?.mode == .autoOrganize {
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
            .help(words("Close Knowledge Home", "关闭知识首页"))
        }
    }

    private func tabLabel(_ item: SectionTab) -> String {
        switch item {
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

    // MARK: - Topics Tab

    @ViewBuilder
    private var topicsContent: some View {
        let query = searchFilter.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let topics = controller.snapshot.topics.filter { topic in
            guard !query.isEmpty else { return true }
            return topic.name.lowercased().contains(query)
                || topic.conceptNames.contains { $0.lowercased().contains(query) }
        }
        let conceptBySlug = Dictionary(uniqueKeysWithValues: controller.snapshot.concepts.map { ($0.slug, $0) })

        if topics.isEmpty {
            emptyState(
                icon: "square.grid.2x2",
                title: words("No topics yet", "还没有生成的主题"),
                detail: words("Switch to Auto-organize mode and click Compile to build source cards, concepts, and topics automatically.",
                              "开启「自动整理」模式并点击「整理」，系统会在后台自动归纳主题与概念。")
            )
        } else {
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
                            graphLayer = .topic(topic.id)
                        } label: {
                            Label(words("Graph", "图谱"), systemImage: "point.3.connected.trianglepath.dotted")
                                .font(.caption)
                        }
                        .buttonStyle(.borderless)
                        .help(words("Inspect topic in knowledge graph", "在知识图谱中查看该主题"))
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
                                    selectedConceptSlug = concept.slug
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
                                    .background(Color.primary.opacity(0.05), in: RoundedRectangle(cornerRadius: 6))
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }
                }
                .padding(14)
                .background(.quaternary.opacity(0.25), in: RoundedRectangle(cornerRadius: 10))
            }
        }
    }

    // MARK: - Recent Compiled Source Cards Tab

    @ViewBuilder
    private var recentCardsContent: some View {
        let query = searchFilter.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let cards = controller.snapshot.cards.filter { card in
            guard !query.isEmpty else { return true }
            return card.title.lowercased().contains(query)
                || card.tags.contains { $0.lowercased().contains(query) }
                || card.summary.contains { $0.text.lowercased().contains(query) }
        }

        if cards.isEmpty {
            emptyState(
                icon: "doc.text.magnifyingglass",
                title: words("No compiled source cards yet", "还没有编译好的资料卡"),
                detail: words("Compiled cards will appear here as background compilation completes.",
                              "后台自动编译完成后，每份资料的摘要与要点卡会出现在这里。")
            )
        } else {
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
                .background(.quaternary.opacity(0.25), in: RoundedRectangle(cornerRadius: 10))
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
                        graphLayer = .concept(concept.slug)
                        selectedConceptSlug = nil
                    } label: {
                        Label(words("Graph", "图谱"), systemImage: "point.3.connected.trianglepath.dotted")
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
                            controller.recordOverride(KnowledgeOverride(
                                targetKind: .concept,
                                targetKey: BookWiki.folded(concept.name),
                                action: .hide
                            ))
                            selectedConceptSlug = nil
                        }
                        Button(words("Mark as Incorrect", "标为错误"), role: .destructive) {
                            controller.recordOverride(KnowledgeOverride(
                                targetKind: .concept,
                                targetKey: BookWiki.folded(concept.name),
                                action: .markWrong
                            ))
                            selectedConceptSlug = nil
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
                    .background(Color.accentColor.opacity(0.08), in: RoundedRectangle(cornerRadius: 8))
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
                    .background(.quaternary.opacity(0.3), in: RoundedRectangle(cornerRadius: 8))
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
                            .background(Color.orange.opacity(0.08), in: RoundedRectangle(cornerRadius: 8))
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
                                in: RoundedRectangle(cornerRadius: 8))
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
                    .background(Color.orange.opacity(0.08), in: RoundedRectangle(cornerRadius: 8))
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
                    .background(.quaternary.opacity(0.25), in: RoundedRectangle(cornerRadius: 8))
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
                    .background(.quaternary.opacity(0.25), in: RoundedRectangle(cornerRadius: 8))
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
                    .background(.quaternary.opacity(0.18), in: RoundedRectangle(cornerRadius: 6))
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
                    .background(.quaternary.opacity(0.18), in: RoundedRectangle(cornerRadius: 6))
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
                .font(.system(size: 30, weight: .light))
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
    let openConcept: (String) -> Void
    let openCitation: (KnowledgeCitation) -> Void

    @State private var selectedNodeID: String?
    @State private var hoveredNodeID: String?
    @State private var zoom: CGFloat = 1.0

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
                    .font(.system(size: 32, weight: .light))
                    .foregroundStyle(.secondary)
                Text(words("No knowledge graph yet", "还没有可展示的知识图谱"))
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
                ScrollView([.horizontal, .vertical]) {
                    ZStack(alignment: .topLeading) {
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
                    .frame(
                        width: max(680, layout.size.width * zoom),
                        height: max(460, layout.size.height * zoom),
                        alignment: .topLeading
                    )
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)

                if let activeNodeID, let node = map.concepts.first(where: { $0.id == activeNodeID }) {
                    Divider()
                    inspectorBar(for: node)
                }
            }
            .onChange(of: layer) { _ in
                selectedNodeID = nil
                hoveredNodeID = nil
                zoom = 1.0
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
                        let label = Text(predicate.rawValue)
                            .font(.system(size: 9, weight: touchesActive ? .semibold : .regular))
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
                .font(.system(size: isTopicHub ? 11 : 10, weight: .semibold))
                .foregroundStyle(iconColor)
            Text(node.title)
                .font(.system(size: isTopicHub || isFocusedConcept ? 12 : 11,
                              weight: (isTopicHub || isFocusedConcept) ? .semibold : .medium))
                .lineLimit(1)
                .frame(maxWidth: isTopicHub ? 160 : 135, alignment: .leading)
            if node.mentions > 0 && !isDocument {
                Text("\(node.mentions)")
                    .font(.system(size: 9, weight: .medium).monospacedDigit())
                    .foregroundStyle(.secondary)
                    .padding(.horizontal, 4)
                    .padding(.vertical, 1)
                    .background(Color.primary.opacity(0.06), in: Capsule())
            }
        }
        .padding(.horizontal, isTopicHub ? 10 : 8)
        .padding(.vertical, isTopicHub ? 6 : 4)
        .background(fill, in: RoundedRectangle(cornerRadius: isDocument ? 6 : 14))
        .overlay(
            RoundedRectangle(cornerRadius: isDocument ? 6 : 14)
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
                                    let targetSlug = rel.subjectSlug == slug ? rel.objectSlug : rel.subjectSlug
                                    let targetName = rel.subjectSlug == slug ? rel.objectName : rel.subjectName
                                    Button {
                                        layer = .concept(targetSlug)
                                    } label: {
                                        HStack(spacing: 4) {
                                            Text("\(rel.predicate.rawValue) → \(targetName)")
                                                .font(.caption)
                                            if rel.confidence == .ambiguous {
                                                Text("?")
                                                    .font(.caption2.weight(.bold))
                                                    .foregroundStyle(Color.orange)
                                            }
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
