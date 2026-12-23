import SwiftUI

struct KnowledgeReviewView: View {
    @ObservedObject var analysis: GraphSemanticAnalysis
    let initial: KnowledgeRelationship.Key?
    let openSource: (BookKnowledgeMap.Source) -> Void

    private enum Filter: CaseIterable {
        case pending, accepted, rejected

        var title: String {
            switch self {
            case .pending: words("To Review", "待审阅")
            case .accepted: words("Accepted", "已接受")
            case .rejected: words("Rejected", "已拒绝")
            }
        }

        func includes(_ status: KnowledgeReviewSnapshot.Status) -> Bool {
            switch self {
            case .pending: status == .suggested || status == .needsReview
            case .accepted: status == .accepted
            case .rejected: status == .rejected
            }
        }
    }

    private final class Selection: ObservableObject {
        @Published var filter = Filter.pending
        @Published var key: KnowledgeRelationship.Key?
    }

    @StateObject private var state = Selection()
    @Environment(\.dismiss) private var dismiss

    private var entries: [KnowledgeReviewSnapshot.Entry] { analysis.snapshot?.entries ?? [] }
    private var visible: [KnowledgeReviewSnapshot.Entry] { entries.filter { state.filter.includes($0.status) } }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(words("Review Relationships", "审阅关系")).font(.title2.weight(.semibold))
            Picker(words("Decision", "审阅状态"), selection: $state.filter) {
                ForEach(Filter.allCases, id: \.self) { option in
                    let count = entries.count { option.includes($0.status) }
                    Text("\(option.title) (\(count))").tag(option)
                }
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            HSplitView {
                List(visible, selection: $state.key) { entry in
                    VStack(alignment: .leading, spacing: 4) {
                        Text(title(for: entry.relationship)).font(.callout.weight(.medium)).lineLimit(2)
                        Text(label(for: entry)).font(.caption).foregroundStyle(.secondary)
                    }
                    .padding(.vertical, 4)
                    .tag(entry.id)
                }
                .frame(minWidth: 230, idealWidth: 275)
                if let selected = visible.first(where: { $0.id == state.key }) {
                    detail(selected)
                        .frame(minWidth: 320, maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    Text(visible.isEmpty ? words("No relationships in this view", "此分类暂无关系")
                         : words("Select a relationship to read its evidence", "选择一项关系，查看原文依据"))
                        .foregroundStyle(.secondary)
                        .frame(minWidth: 320, maxWidth: .infinity, maxHeight: .infinity)
                }
            }
            .background(.primary.opacity(0.035), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
            HStack {
                if let problem = analysis.problem {
                    Text(problem).foregroundStyle(.red).font(.callout)
                }
                Spacer()
                Button(words("Done", "完成")) { dismiss() }.keyboardShortcut(.cancelAction)
            }
        }
        .padding(20)
        .frame(width: 705, height: 475)
        .onAppear {
            let entry = initial.flatMap { id in entries.first(where: { $0.id == id }) }
            if let entry, let preferred = Filter.allCases.first(where: { $0.includes(entry.status) }) {
                state.filter = preferred
                state.key = entry.id
            } else {
                state.filter = Filter.allCases.first { option in entries.contains { option.includes($0.status) } } ?? .pending
                chooseVisible()
            }
        }
        .onChange(of: state.filter) { _ in chooseVisible() }
        .onChange(of: visible.map(\.id)) { _ in chooseVisible() }
    }

    private func chooseVisible() {
        if !visible.contains(where: { $0.id == state.key }) { state.key = visible.first?.id }
    }

    private func title(for relationship: KnowledgeRelationship) -> String {
        "\(relationship.subject) \(relationship.predicate.isDirected ? "→" : "↔") \(relationship.object)"
    }

    private func label(for entry: KnowledgeReviewSnapshot.Entry) -> String {
        if entry.status == .needsReview { return words("Source needs review", "原文待复核") }
        return entry.relationship.predicate.label(incoming: false)
    }

    private func detail(_ entry: KnowledgeReviewSnapshot.Entry) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(title(for: entry.relationship)).font(.headline)
            Text(entry.relationship.predicate.label(incoming: false)).foregroundStyle(.secondary)
            Divider()
            ScrollView {
                VStack(alignment: .leading, spacing: 8) {
                    if let current = entry.current {
                        Text(words("Current evidence", "当前原文依据")).font(.subheadline.weight(.semibold))
                        ForEach(current.sources) { source in
                            KnowledgeSourceRow(source: source, fullQuote: true) {
                                dismiss()
                                openSource(source)
                            }
                        }
                    }
                    if !entry.changed.isEmpty {
                        Text(words("Saved quotes no longer verified", "已保存但目前无法核对的引文"))
                            .font(.subheadline.weight(.semibold))
                        ForEach(entry.changed) { source in
                            VStack(alignment: .leading, spacing: 4) {
                                Text(source.chapter + (source.heading.map { " · \($0)" } ?? ""))
                                    .font(.caption).foregroundStyle(.secondary)
                                Text(source.excerpt).textSelection(.enabled)
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(8)
                            .background(.primary.opacity(0.05), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                        }
                        if entry.current == nil && entry.status == .needsReview {
                            Text(words("Extract relationships again to find updated evidence.", "重新提取关系可查找更新后的原文依据。"))
                                .font(.caption).foregroundStyle(.secondary)
                        }
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            HStack {
                if entry.status != .suggested {
                    Button(words("Reset Decision", "重置审阅决定")) { analysis.forget(entry.id) }
                }
                Spacer()
                if entry.status != .rejected {
                    Button(words("Reject", "拒绝")) { analysis.decide(entry.id, as: .rejected) }
                }
                if entry.status != .accepted {
                    Button(entry.status == .needsReview ? words("Accept Current Evidence", "接受当前依据") : words("Accept", "接受")) {
                        analysis.decide(entry.id, as: .accepted)
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(entry.current == nil)
                }
            }
        }
        .padding(14)
    }
}

struct KnowledgeMergeView: View {
    let node: BookKnowledgeMap.Concept
    let concepts: [BookKnowledgeMap.Concept]
    let merge: (String, String) -> Void

    private final class Selection: ObservableObject {
        @Published var query = ""
        @Published var target: String?
    }

    @StateObject private var state = Selection()
    @Environment(\.dismiss) private var dismiss

    private var matches: [BookKnowledgeMap.Concept] {
        concepts.filter {
            $0.kind == .concept && $0.id != node.id &&
                (state.query.isEmpty || $0.title.localizedStandardContains(state.query) ||
                 $0.aliases.contains { $0.localizedStandardContains(state.query) })
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(words("Merge Synonymous Concepts", "合并同义概念")).font(.title2.weight(.semibold))
            Text(words("Choose the name to keep for “\(node.title)”. The graph will retain its sources and use this name.",
                       "为「\(node.title)」选择要保留的名称。图谱会保留原文出处，并使用所选名称。"))
                .fixedSize(horizontal: false, vertical: true)
                .foregroundStyle(.secondary)
            TextField(words("Find a concept", "搜索概念"), text: $state.query)
            List(matches, selection: $state.target) { concept in Text(concept.title).tag(concept.id) }
                .frame(minHeight: 180)
            HStack {
                Spacer()
                Button(words("Cancel", "取消")) { dismiss() }.keyboardShortcut(.cancelAction)
                Button(words("Merge", "合并")) {
                    if let preferred = matches.first(where: { $0.id == state.target }) {
                        merge(node.title, preferred.title)
                        dismiss()
                    }
                }
                .buttonStyle(.borderedProminent)
                .disabled(!matches.contains(where: { $0.id == state.target }))
            }
        }
        .padding(20)
        .frame(width: 470)
    }
}
