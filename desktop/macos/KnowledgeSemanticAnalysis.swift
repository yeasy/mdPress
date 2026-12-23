import SwiftUI

@MainActor
final class GraphSemanticAnalysis: ObservableObject {
    struct Result: Identifiable {
        let id: UUID
        let provider: String
        let model: String
        let suggestionCount: Int
    }

    @Published private(set) var result: Result?
    @Published private(set) var snapshot: KnowledgeReviewSnapshot?
    @Published private(set) var isRunning = false
    @Published private(set) var problem: String?
    private var task: Task<Void, Never>?
    private var operation: UUID?
    private var baseMap: BookKnowledgeMap?
    private var project: URL?
    private var review = KnowledgeReview()
    private var suggestions: [KnowledgeRelationship] = []
    private let store: KnowledgeReviewStore

    init(store: KnowledgeReviewStore = KnowledgeReviewStore()) { self.store = store }

    func report(_ error: Error) {
        problem = error.localizedDescription
    }

    func attach(_ map: BookKnowledgeMap, project: URL?) {
        baseMap = map
        self.project = project
        do {
            if let project { review = try store.load(project: project) }
        } catch { report(error) }
        refresh()
    }

    func run(_ request: KnowledgeSemanticRequest, in map: BookKnowledgeMap, using configuration: AIConfiguration) {
        guard task == nil, !request.passages.isEmpty, baseMap?.revision == map.revision else { return }
        let operation = UUID()
        self.operation = operation
        problem = nil
        isRunning = true
        task = Task { [weak self] in
            do {
                let response = try await configuration.generateText(instructions: KnowledgeSemanticRequest.instructions,
                                                                    input: request.input())
                try Task.checkCancellation()
                let relations = try request.extract(from: response)
                guard let self, self.operation == operation else { return }
                let extracted = KnowledgeRelationship.grouped(relations)
                for relationship in extracted { propose(relationship) }
                refresh()
                result = Result(id: operation, provider: configuration.providerTitle, model: configuration.model,
                                suggestionCount: extracted.count)
                finish()
            } catch {
                guard let self, self.operation == operation else { return }
                if !Task.isCancelled && !(error is CancellationError) { report(error) }
                finish()
            }
        }
    }

    func cancel() {
        task?.cancel()
        finish()
    }

    func reset() {
        cancel()
        baseMap = nil
        project = nil
        review = KnowledgeReview()
        suggestions = []
        snapshot = nil
        result = nil
        problem = nil
    }

    func inspect(_ relationship: KnowledgeRelationship) -> KnowledgeRelationship.Key {
        let names = review.names
        let key = names.key(for: relationship)
        if let baseMap {
            let concepts = Dictionary(uniqueKeysWithValues: baseMap.concepts.map { ($0.id, $0.title) })
            let local = baseMap.edges.lazy.compactMap { edge -> KnowledgeRelationship? in
                guard let predicate = edge.kind.ontologyPredicate, let from = concepts[edge.source],
                      let to = concepts[edge.target], KnowledgeRelationship.Key(names.preferred(from), predicate,
                                                                                names.preferred(to)) == key else { return nil }
                return KnowledgeRelationship(subject: from, predicate: predicate, object: to,
                                             sources: edge.sources, origin: .local)
            }.first
            if let local { propose(local); refresh() }
        }
        return key
    }

    func decide(_ id: KnowledgeRelationship.Key, as decision: KnowledgeReview.Decision) {
        guard let entry = snapshot?.entries.first(where: { $0.id == id }) else { return }
        if decision == .accepted {
            guard let current = entry.current else { return }
            change { $0.decide(current, as: .accepted) }
        } else {
            change { $0.decide(entry.current ?? entry.relationship, as: .rejected) }
        }
    }

    func forget(_ id: KnowledgeRelationship.Key) { change { $0.forget(id) } }
    func merge(_ source: String, into preferred: String) { change { $0.merge(source, into: preferred) } }
    func separate(_ alias: String) { change { $0.separate(alias) } }

    private func propose(_ relationship: KnowledgeRelationship) {
        if let index = suggestions.firstIndex(where: { $0.key == relationship.key }) {
            let existing = suggestions[index]
            suggestions[index] = relationship.withSources(KnowledgeRelationship.combining(relationship.sources, existing.sources))
        } else {
            suggestions.append(relationship)
        }
    }

    private func change(_ update: (inout KnowledgeReview) -> Void) {
        do {
            if let project { review = try store.update(project: project, update) }
            else { update(&review) }
            problem = nil
            refresh()
        } catch { report(error) }
    }

    private func refresh() {
        if let baseMap { snapshot = KnowledgeReviewSnapshot(map: baseMap, review: review, suggestions: suggestions) }
    }

    private func finish() {
        task = nil
        operation = nil
        isRunning = false
    }
}

struct KnowledgeSemanticPreview: View {
    struct Context: Identifiable {
        let id = UUID()
        let map: BookKnowledgeMap
        let configuration: AIConfiguration
        let currentDocument: String?
    }

    private enum Scope: Hashable { case current, sample }

    private final class Selection: ObservableObject {
        @Published var scope: Scope
        init(scope: Scope) { self.scope = scope }
    }

    let context: Context
    let run: (KnowledgeSemanticRequest) -> Void

    @StateObject private var selection: Selection
    @Environment(\.dismiss) private var dismiss

    init(context: Context, run: @escaping (KnowledgeSemanticRequest) -> Void) {
        self.context = context
        self.run = run
        _selection = StateObject(wrappedValue: Selection(scope: context.currentDocument == nil ? .sample : .current))
    }

    var body: some View {
        let request = KnowledgeSemanticRequest(passages: context.map.analysisPassages,
            document: selection.scope == .current ? context.currentDocument : nil)
        let passageCount = request.passages.count
        let fileCount = request.documentCount
        let passageLabel = passageCount == 1 ? "passage" : "passages"
        let files = fileCount == 1 ? "file" : "files"
        VStack(alignment: .leading, spacing: 13) {
            Text(words("Find Relationships", "发现关系"))
                .font(.title2.weight(.semibold))
            VStack(alignment: .leading, spacing: 4) {
                Text("\(context.configuration.providerTitle) · \(context.configuration.model)")
                    .font(.callout.weight(.semibold))
                Text(context.configuration.baseURL.absoluteString)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .textSelection(.enabled)
                if let url = context.configuration.chatGPTUsageURL {
                    Link(words("Manage ChatGPT usage", "管理 ChatGPT 用量"), destination: url)
                        .font(.caption)
                }
            }
            Text(words("Send the selected passages below to this AI service to extract relationships.",
                       "将下方选中的原文发送给此 AI 服务，用于提取关系。"))
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            Picker(words("Scope", "范围"), selection: $selection.scope) {
                if context.currentDocument != nil {
                    Text(words("Current Markdown File", "当前 Markdown 文稿")).tag(Scope.current)
                }
                Text(words("Project Sample", "项目抽样")).tag(Scope.sample)
            }
            .pickerStyle(.segmented)
            Text(words("\(passageCount) \(passageLabel) from \(fileCount) \(files) · \(request.textBytes.formatted()) text bytes",
                       "\(fileCount) 个文件中的 \(passageCount) 段原文 · \(request.textBytes.formatted()) 字节"))
                .font(.caption)
                .foregroundStyle(.secondary)
            Group {
                if request.passages.isEmpty {
                    Text(words("There are no passages in this scope.", "此范围内没有可分析的原文。"))
                        .foregroundStyle(.secondary)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    ScrollView {
                        LazyVStack(alignment: .leading, spacing: 10) {
                            ForEach(Array(request.passages.enumerated()), id: \.element.id) { index, source in
                                VStack(alignment: .leading, spacing: 3) {
                                    Text("\(index + 1). \(source.heading ?? source.chapterTitle)")
                                        .font(.caption.weight(.semibold))
                                        .foregroundStyle(.secondary)
                                    Text(source.excerpt)
                                        .font(.callout)
                                        .textSelection(.enabled)
                                }
                                .frame(maxWidth: .infinity, alignment: .leading)
                            }
                        }
                        .padding(12)
                    }
                }
            }
            .frame(height: 208)
            .background(.primary.opacity(0.05), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
            HStack {
                Spacer()
                Button(words("Cancel", "取消")) { dismiss() }
                    .keyboardShortcut(.cancelAction)
                Button(words("Send and Analyze", "发送并分析")) {
                    run(request)
                    dismiss()
                }
                .buttonStyle(.borderedProminent)
                .disabled(request.passages.isEmpty)
            }
        }
        .padding(22)
        .frame(width: 530)
    }
}
