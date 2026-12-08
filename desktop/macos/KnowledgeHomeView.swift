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

    private var headerBar: some View {
        HStack(spacing: 12) {
            if selectedConcept != nil {
                Button {
                    selectedConceptSlug = nil
                } label: {
                    Label(words("Back", "返回"), systemImage: "chevron.left")
                }
                .buttonStyle(.borderless)
            } else {
                Text(words("Knowledge Base", "知识首页"))
                    .font(.headline)
            }

            if selectedConcept == nil {
                Picker("", selection: $tab) {
                    ForEach(SectionTab.allCases) { item in
                        Text(tabLabel(item)).tag(item)
                    }
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .frame(maxWidth: 320)
            }

            Spacer()

            if selectedConcept == nil && tab != .attention {
                TextField(words("Filter…", "筛选…"), text: $searchFilter)
                    .textFieldStyle(.roundedBorder)
                    .frame(width: 180)
                    .controlSize(.small)
            }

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

            Button(action: close) {
                Image(systemName: "xmark")
            }
            .buttonStyle(.borderless)
            .help(words("Close Knowledge Home", "关闭知识首页"))
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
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
                    if concept.sourceIDs.count >= 2 {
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

                Text(words("Statements Across Sources", "各资料的说法"))
                    .font(.headline)

                ForEach(Array(concept.entries.enumerated()), id: \.offset) { _, entry in
                    VStack(alignment: .leading, spacing: 6) {
                        HStack {
                            Text(entry.sourceTitle)
                                .font(.callout.weight(.medium))
                            Spacer()
                            if let cite = entry.statement.citations.first {
                                citationButton(cite)
                            }
                        }
                        Text(entry.statement.text)
                            .font(.callout)
                            .foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    .padding(12)
                    .background(.quaternary.opacity(0.22), in: RoundedRectangle(cornerRadius: 8))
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
