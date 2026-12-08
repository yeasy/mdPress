import Combine
import SwiftUI

/// Coordinates a folder knowledge base's lifecycle, preflight setup, background ingestion,
/// AI compilation, merging, user overrides, and UI presentation without bloating `MDPressApp`.
@MainActor
final class KnowledgeBaseController: ObservableObject {
    @Published private(set) var folder: URL?
    @Published private(set) var record: KnowledgeBaseRecord?
    @Published private(set) var progress = KnowledgeIngestCoordinator.Progress()
    @Published private(set) var compileProgress = KnowledgeCompiler.Progress()
    @Published private(set) var snapshot = KnowledgeSnapshot()
    @Published private(set) var healthReport = KnowledgeHealthReport()
    @Published private(set) var hasExistingArtifacts = false
    @Published private(set) var preflight: KnowledgePreflight?
    @Published private(set) var isScanningPreflight = false
    @Published private(set) var isGeneratingOverview = false
    @Published private(set) var isCheckingContradictions = false
    @Published var showsSetupSheet = false
    @Published var showsAssistant = false
    @Published var showsKnowledgeHome = false
    @Published var issue: String?

    private let store: KnowledgeBaseStore
    private var executable: URL?
    private(set) var coordinator: KnowledgeIngestCoordinator?
    private(set) var artifacts: KnowledgeArtifactStore?
    private(set) var compiler: KnowledgeCompiler?
    private(set) var cardGuide: KnowledgeCardGuide?
    private(set) var vectorStore: KnowledgeVectorStore?
    private var detectedContradictions: [KnowledgeContradiction] = []
    private var embeddingTask: Task<Void, Never>?
    private var progressCancellable: AnyCancellable?
    private var compileCancellable: AnyCancellable?
    private var preflightTask: Task<Void, Never>?

    var onStateChanged: (() -> Void)?

    init(store: KnowledgeBaseStore = KnowledgeBaseStore()) {
        self.store = store
    }

    var isEnabled: Bool { record != nil && coordinator != nil }
    var index: KnowledgeIndex? { coordinator?.index }
    var attentionEntries: [KnowledgeLocalState.Entry] { coordinator?.attentionEntries ?? [] }

    func attach(folder: URL?, executable: URL) {
        let normalized = folder?.resolvingSymlinksInPath().standardizedFileURL
        guard normalized != self.folder || self.executable != executable else { return }
        detach()
        self.folder = normalized
        self.executable = executable
        guard let normalized else { return }

        hasExistingArtifacts = KnowledgeBaseStore.hasExistingArtifacts(in: normalized)
        if let saved = try? store.record(for: normalized) {
            startCoordinator(for: normalized, record: saved, executable: executable)
        }
        onStateChanged?()
    }

    func detach() {
        preflightTask?.cancel()
        preflightTask = nil
        embeddingTask?.cancel()
        embeddingTask = nil
        progressCancellable = nil
        compileCancellable = nil
        compiler?.stop()
        compiler = nil
        coordinator?.stop()
        coordinator = nil
        artifacts = nil
        cardGuide = nil
        vectorStore = nil
        detectedContradictions = []
        record = nil
        progress = .init()
        compileProgress = .init()
        snapshot = .init()
        healthReport = .init()
        preflight = nil
        isScanningPreflight = false
        showsSetupSheet = false
        showsAssistant = false
        showsKnowledgeHome = false
        hasExistingArtifacts = false
        folder = nil
    }

    func beginSetup() {
        guard let folder else { return }
        showsSetupSheet = true
        preflight = nil
        isScanningPreflight = true
        preflightTask?.cancel()
        preflightTask = Task { [weak self] in
            let scanned = await Task.detached(priority: .userInitiated) {
                try? KnowledgePreflight.scan(folder: folder)
            }.value
            guard let self, !Task.isCancelled, self.folder == folder else { return }
            self.preflight = scanned
            self.isScanningPreflight = false
        }
    }

    func enable(mode: KnowledgeBaseMode) {
        guard let folder, let executable else { return }
        do {
            let saved = try store.enable(folder: folder, mode: mode)
            showsSetupSheet = false
            startCoordinator(for: folder, record: saved, executable: executable)
            onStateChanged?()
        } catch {
            issue = error.localizedDescription
        }
    }

    func changeMode(_ mode: KnowledgeBaseMode) {
        guard let folder else { return }
        do {
            if let updated = try store.update(folder: folder, { $0.mode = mode }) {
                record = updated
                coordinator?.updateRecord(updated)
                if mode == .autoOrganize {
                    startAutoCompileIfReady()
                } else {
                    compiler?.stop()
                }
                onStateChanged?()
            }
        } catch {
            issue = error.localizedDescription
        }
    }

    func disable(removeFolderArtifacts: Bool) {
        guard let folder else { return }
        do {
            compiler?.stop()
            embeddingTask?.cancel()
            embeddingTask = nil
            compileCancellable = nil
            compiler = nil
            coordinator?.stop()
            progressCancellable = nil
            coordinator = nil
            artifacts = nil
            cardGuide = nil
            vectorStore = nil
            detectedContradictions = []
            try store.disable(folder: folder, removeFolderArtifacts: removeFolderArtifacts)
            record = nil
            progress = .init()
            compileProgress = .init()
            snapshot = .init()
            healthReport = .init()
            showsAssistant = false
            showsKnowledgeHome = false
            hasExistingArtifacts = KnowledgeBaseStore.hasExistingArtifacts(in: folder)
            onStateChanged?()
        } catch {
            issue = error.localizedDescription
        }
    }

    func togglePause() {
        coordinator?.togglePause()
        if progress.isPaused {
            compiler?.stop()
        } else {
            startAutoCompileIfReady()
        }
    }

    func toggleAssistant() {
        guard isEnabled else { return }
        showsAssistant.toggle()
    }

    func toggleKnowledgeHome() {
        guard isEnabled else { return }
        showsKnowledgeHome.toggle()
        if showsKnowledgeHome {
            refreshMergedSnapshot()
        }
    }

    func applyChanges(_ change: ProjectTreeMonitor.Change) {
        coordinator?.applyChanges(change)
    }

    func monitorFilter() -> ProjectTreeMonitor.PathFilter? {
        coordinator?.makeMonitorFilter()
    }

    /// Triggers background AI compilation when in `.autoOrganize` mode and an AI provider is configured.
    func startAutoCompileIfReady() {
        guard let record, record.mode == .autoOrganize, !progress.isPaused,
              let compiler else { return }
        guard let configuration = try? AIConfiguration.configured(),
              (try? configuration.validateStoredCredentials()) != nil else {
            return
        }
        compiler.compilePending(
            model: configuration.model,
            dailyTokenLimit: record.dailyTokenLimit,
            existingTags: snapshot.topTags
        ) { instructions, input, maxTokens in
            try await configuration.generateText(instructions: instructions, input: input, maxOutputTokens: maxTokens)
        }
    }

    /// Re-merges `.mdpress/knowledge/` cards, overrides, concepts, and topics on a background thread.
    func refreshMergedSnapshot() {
        guard let artifacts, let index, let record else { return }
        let clusterURL = store.clusterStateURL(for: record.id)
        let attention = attentionEntries
        let existingContradictions = detectedContradictions
        Task { [weak self] in
            let (merged, report) = await Task.detached(priority: .utility) { () -> (KnowledgeSnapshot?, KnowledgeHealthReport?) in
                guard let snap = try? KnowledgeMerge.runAndPersist(artifacts: artifacts, index: index, clusterStateURL: clusterURL) else {
                    return (nil, nil)
                }
                let health = KnowledgeHealthChecker.runLocalChecks(
                    index: index, snapshot: snap, attentionEntries: attention,
                    existingContradictions: existingContradictions
                )
                return (snap, health)
            }.value
            guard let self, let merged else { return }
            self.snapshot = merged
            if let report { self.healthReport = report }
            self.cardGuide = merged.cards.isEmpty ? nil : KnowledgeCardGuide(snapshot: merged)
            self.hasExistingArtifacts = !merged.cards.isEmpty || KnowledgeBaseStore.hasExistingArtifacts(in: artifacts.folder)
            self.syncEmbeddingsIfAvailable(for: merged)
            self.onStateChanged?()
        }
    }

    /// Saves a Q&A turn into the folder's visible Answer Notes directory and immediately queues it for ingestion.
    func saveAnswerAsNote(_ turn: BookAssistant.Turn) -> String? {
        guard let folder else { return nil }
        do {
            let sources = (turn.citedSources.isEmpty ? turn.sources : turn.citedSources).map { ($0.number, $0.match) }
            let relative = try KnowledgeAnswerSaver.save(
                question: turn.question,
                answer: turn.answer,
                citedSources: sources,
                in: folder
            )
            coordinator?.applyChanges(ProjectTreeMonitor.Change(paths: [relative], structural: true))
            return relative
        } catch {
            issue = error.localizedDescription
            return nil
        }
    }

    /// Runs on-demand AI contradiction detection for one concept page (>= 2 sources).
    func checkContradictions(for concept: KnowledgeConceptPage) {
        guard !isCheckingContradictions, concept.sourceIDs.count >= 2 else { return }
        guard let configuration = try? AIConfiguration.configured(),
              (try? configuration.validateStoredCredentials()) != nil else {
            issue = words("Connect an AI provider in Settings to check for contradictions.",
                          "请先在设置中连接 AI 服务商，再检查疑似矛盾。")
            return
        }
        isCheckingContradictions = true
        Task { [weak self] in
            defer { self?.isCheckingContradictions = false }
            do {
                let found = try await KnowledgeHealthChecker.checkContradictions(for: concept) { instructions, input, maxTokens in
                    try await configuration.generateText(instructions: instructions, input: input, maxOutputTokens: maxTokens)
                }
                guard let self else { return }
                self.detectedContradictions.removeAll { $0.conceptSlug == concept.slug }
                self.detectedContradictions.append(contentsOf: found)
                self.healthReport.contradictions = self.detectedContradictions
            } catch {
                self?.issue = error.localizedDescription
            }
        }
    }

    /// Lazily embeds compiled cards and concepts when the configured provider supports `/embeddings`.
    private func syncEmbeddingsIfAvailable(for snapshot: KnowledgeSnapshot) {
        guard let vectorStore, let configuration = try? AIConfiguration.configured(),
              let route = KnowledgeEmbeddingRoute.resolve(for: configuration),
              !snapshot.cards.isEmpty else { return }
        embeddingTask?.cancel()
        embeddingTask = Task.detached(priority: .background) {
            try? vectorStore.prune(kind: .card, keeping: Set(snapshot.cards.map(\.id)))
            try? vectorStore.prune(kind: .concept, keeping: Set(snapshot.concepts.map(\.slug)))

            var cardBatch: [(id: String, hash: String, text: String)] = []
            for card in snapshot.cards {
                if Task.isCancelled { return }
                if (try? vectorStore.existingHash(entityID: card.id, kind: .card, model: route.model)) == card.fingerprint {
                    continue
                }
                let text = ([card.title] + card.summary.map(\.text) + card.tags).joined(separator: "\n")
                guard !text.isEmpty else { continue }
                cardBatch.append((card.id, card.fingerprint, String(text.prefix(4_000))))
            }
            var offset = 0
            while offset < cardBatch.count && !Task.isCancelled {
                let slice = Array(cardBatch[offset..<min(offset + 24, cardBatch.count)])
                offset += 24
                if let vectors = try? await route.embed(slice.map(\.text)), vectors.count == slice.count {
                    for (item, vec) in zip(slice, vectors) {
                        try? vectorStore.upsert(entityID: item.id, kind: .card, model: route.model,
                                                contentHash: item.hash, vector: vec)
                    }
                }
            }
        }
    }

    /// Appends a user correction to `overrides/<device_id>.jsonl` and re-merges immediately.
    func recordOverride(_ override: KnowledgeOverride) {
        guard let artifacts else { return }
        do {
            try artifacts.appendOverride(override)
            refreshMergedSnapshot()
        } catch {
            issue = error.localizedDescription
        }
    }

    /// Lazily generates an AI synthesis overview for a concept backed by >= 3 sources.
    func generateOverview(for concept: KnowledgeConceptPage) {
        guard let artifacts, !isGeneratingOverview, concept.sourceIDs.count >= 3 else { return }
        guard let configuration = try? AIConfiguration.configured(),
              (try? configuration.validateStoredCredentials()) != nil else {
            issue = words("Connect an AI provider in Settings to generate a concept overview.",
                          "请先在设置中连接 AI 服务商，再生成概念综述。")
            return
        }
        isGeneratingOverview = true
        Task { [weak self] in
            defer { self?.isGeneratingOverview = false }
            do {
                let (overview, _) = try await KnowledgeCompileRequest.generateConceptOverview(for: concept) { instructions, input, maxTokens in
                    try await configuration.generateText(instructions: instructions, input: input, maxOutputTokens: maxTokens)
                }
                var updated = concept
                updated.overview = overview
                updated.overviewFingerprint = KnowledgeMerge.overviewFingerprint(sourceIDs: concept.sourceIDs, cards: self?.snapshot.cards ?? [])
                updated.updated = Date()
                try await Task.detached(priority: .utility) {
                    try artifacts.saveConceptPage(updated)
                }.value
                self?.refreshMergedSnapshot()
            } catch {
                self?.issue = error.localizedDescription
            }
        }
    }

    private func startCoordinator(for folder: URL, record: KnowledgeBaseRecord, executable: URL) {
        do {
            let instance = try KnowledgeIngestCoordinator(root: folder, record: record, store: store, executable: executable)
            let artifactStore = KnowledgeArtifactStore(folder: folder)
            let compilerInstance = KnowledgeCompiler(
                index: instance.index,
                artifacts: artifactStore,
                budgetURL: store.budgetFileURL(for: record.id)
            )
            let vectors = try? KnowledgeVectorStore(databaseURL: store.vectorsDatabaseURL(for: record.id))

            self.record = record
            self.coordinator = instance
            self.artifacts = artifactStore
            self.compiler = compilerInstance
            self.vectorStore = vectors
            self.progress = instance.progress
            self.compileProgress = compilerInstance.progress

            self.progressCancellable = instance.$progress.sink { [weak self] updated in
                self?.progress = updated
            }
            self.compileCancellable = compilerInstance.$progress.sink { [weak self] updated in
                self?.compileProgress = updated
            }

            instance.registeredFrontmatterPaths = { [weak self] in
                self?.artifacts?.registeredFrontmatterPaths() ?? [:]
            }
            instance.onExtractedTextReady = { [weak self] sourceID, markdown in
                guard let self, self.record?.mode == .autoOrganize, let artifacts = self.artifacts else { return }
                Task.detached(priority: .utility) {
                    try? artifacts.saveExtractedText(markdown, sourceID: sourceID)
                }
            }
            instance.onSourcePathRenamed = { [weak self] sourceID, oldPath, newPath in
                guard let self, let artifacts = self.artifacts, let idx = self.index else { return }
                Task.detached(priority: .utility) {
                    let refs = (try? idx.artifactsReferencing(sourceID: sourceID)) ?? ["sources/\(sourceID).md"]
                    let targets = Array(Set(refs + ["sources/\(sourceID).md"]))
                    _ = try? artifacts.rewriteCitationLinks(from: oldPath, to: newPath, inArtifactRelativePaths: targets)
                }
            }
            instance.onSourcesChanged = { [weak self] in
                guard let self else { return }
                self.refreshMergedSnapshot()
                self.startAutoCompileIfReady()
            }
            compilerInstance.onBatchFinished = { [weak self] in
                self?.refreshMergedSnapshot()
            }

            refreshMergedSnapshot()
            instance.syncAll()
        } catch {
            issue = error.localizedDescription
        }
    }
}

/// Compact sidebar footer control for enabling or monitoring a folder knowledge base.
struct KnowledgeSidebarBanner: View {
    @ObservedObject var controller: KnowledgeBaseController
    @State private var confirmsDisable = false

    var body: some View {
        Group {
            if let record = controller.record, controller.isEnabled {
                enabledBar(record)
            } else {
                enablePrompt
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 8)
        .sheet(isPresented: $controller.showsSetupSheet) {
            KnowledgeSetupSheet(controller: controller)
        }
        .confirmationDialog(
            words("Turn Off Knowledge Base?", "关闭这个文件夹的知识库？"),
            isPresented: $confirmsDisable,
            titleVisibility: .visible
        ) {
            Button(words("Turn Off (Keep .mdpress/knowledge/)", "关闭（保留 .mdpress/knowledge/）")) {
                controller.disable(removeFolderArtifacts: false)
            }
            if controller.hasExistingArtifacts {
                Button(words("Turn Off and Delete .mdpress/knowledge/", "关闭并删除 .mdpress/knowledge/"), role: .destructive) {
                    controller.disable(removeFolderArtifacts: true)
                }
            }
            Button(words("Cancel", "取消"), role: .cancel) {}
        } message: {
            Text(words("The local search index will be removed. Your source files are never touched.",
                       "本机搜索索引会被删除，原文件不受任何影响。"))
        }
    }

    private var enablePrompt: some View {
        Button(action: controller.beginSetup) {
            HStack(spacing: 6) {
                Image(systemName: "books.vertical")
                    .font(.system(size: 12))
                    .foregroundStyle(.secondary)
                Text(controller.hasExistingArtifacts
                     ? words("Use Existing Knowledge Base", "使用已有知识库")
                     : words("Set Up as Knowledge Base", "把这个文件夹设为知识库"))
                    .font(.caption)
                    .lineLimit(1)
                Spacer(minLength: 0)
                Image(systemName: "chevron.right")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(.tertiary)
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 6)
            .background(.quaternary.opacity(0.45), in: RoundedRectangle(cornerRadius: 7))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private func enabledBar(_ record: KnowledgeBaseRecord) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Image(systemName: (controller.progress.isIngesting || controller.compileProgress.isCompiling)
                      ? "arrow.triangle.2.circlepath" : "books.vertical.fill")
                    .font(.system(size: 11))
                    .foregroundStyle((controller.showsAssistant || controller.showsKnowledgeHome) ? Color.accentColor : .secondary)
                Text(statusText)
                    .font(.caption)
                    .monospacedDigit()
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .truncationMode(.tail)
                Spacer(minLength: 2)
                Button(action: controller.togglePause) {
                    Image(systemName: controller.progress.isPaused ? "play.fill" : "pause.fill")
                        .font(.system(size: 10))
                }
                .buttonStyle(.borderless)
                .foregroundStyle(.secondary)
                .help(controller.progress.isPaused ? words("Resume Indexing", "继续吸收") : words("Pause Indexing", "暂停吸收"))

                Menu {
                    ForEach(KnowledgeBaseMode.allCases) { mode in
                        Button {
                            controller.changeMode(mode)
                        } label: {
                            if mode == record.mode {
                                Label(mode.title, systemImage: "checkmark")
                            } else {
                                Text(mode.title)
                            }
                        }
                    }
                    Divider()
                    Button(words("Rescan Folder", "重新扫描文件夹")) {
                        controller.coordinator?.syncAll()
                    }
                    if record.mode == .autoOrganize {
                        Button(words("Compile Pending Now", "立即整理待编译资料")) {
                            controller.startAutoCompileIfReady()
                        }
                    }
                    Button(words("Turn Off Knowledge Base…", "关闭知识库…"), role: .destructive) {
                        confirmsDisable = true
                    }
                } label: {
                    Image(systemName: "ellipsis.circle")
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                }
                .menuStyle(.borderlessButton)
                .fixedSize()
            }

            HStack(spacing: 6) {
                Button(action: controller.toggleAssistant) {
                    HStack(spacing: 4) {
                        Image(systemName: record.mode == .searchOnly ? "magnifyingglass" : "sparkles")
                            .font(.system(size: 11))
                        Text(record.mode == .searchOnly ? words("Search", "搜索") : words("Ask", "提问"))
                            .font(.caption.weight(.medium))
                            .lineLimit(1)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 5)
                    .background(controller.showsAssistant ? Color.accentColor.opacity(0.16) : Color.primary.opacity(0.06),
                                in: RoundedRectangle(cornerRadius: 6))
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                if record.mode == .autoOrganize || !controller.snapshot.cards.isEmpty {
                    Button(action: controller.toggleKnowledgeHome) {
                        HStack(spacing: 4) {
                            Image(systemName: "square.grid.2x2")
                                .font(.system(size: 11))
                            Text(words("Knowledge", "知识首页"))
                                .font(.caption.weight(.medium))
                                .lineLimit(1)
                        }
                        .frame(maxWidth: .infinity)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 5)
                        .background(controller.showsKnowledgeHome ? Color.accentColor.opacity(0.16) : Color.primary.opacity(0.06),
                                    in: RoundedRectangle(cornerRadius: 6))
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }

    private var statusText: String {
        let p = controller.progress
        let c = controller.compileProgress
        if p.isPaused {
            return words("Paused · \(p.indexedCount)/\(p.totalCount)", "已暂停 · \(p.indexedCount)/\(p.totalCount)")
        }
        var parts = [words("Indexed \(p.indexedCount)/\(p.totalCount)", "已吸收 \(p.indexedCount)/\(p.totalCount)")]
        if c.isCompiling && c.pendingCount > 0 {
            parts.append(words("Compiling \(c.pendingCount)", "正在整理 \(c.pendingCount)"))
        }
        if p.pendingOCRPages > 0 {
            parts.append(p.isOCRPausedForPower
                         ? words("OCR \(p.pendingOCRPages)p (AC)", "OCR \(p.pendingOCRPages)页（插电继续）")
                         : words("OCR \(p.pendingOCRPages)p", "OCR 等待 \(p.pendingOCRPages)页"))
        }
        if p.failedCount > 0 {
            parts.append(words("\(p.failedCount) failed", "\(p.failedCount) 失败"))
        }
        return parts.joined(separator: " · ")
    }
}

/// Preflight confirmation sheet shown before enabling a folder knowledge base.
struct KnowledgeSetupSheet: View {
    @ObservedObject var controller: KnowledgeBaseController
    @State private var selectedMode: KnowledgeBaseMode = .ask

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(words("Set Up Folder Knowledge Base", "设为文件夹知识库"))
                .font(.title3.weight(.semibold))

            if let folder = controller.folder {
                Text(folder.lastPathComponent)
                    .font(.callout)
                    .foregroundStyle(.secondary)
            }

            VStack(alignment: .leading, spacing: 8) {
                Text(words("Mode", "模式"))
                    .font(.callout.weight(.medium))
                ForEach(KnowledgeBaseMode.allCases) { mode in
                    Button {
                        selectedMode = mode
                    } label: {
                        HStack(alignment: .top, spacing: 8) {
                            Image(systemName: selectedMode == mode ? "largecircle.fill.circle" : "circle")
                                .foregroundStyle(selectedMode == mode ? Color.accentColor : .secondary)
                                .padding(.top, 2)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(mode.title).font(.callout.weight(.medium))
                                Text(mode.summary).font(.caption).foregroundStyle(.secondary)
                            }
                            Spacer(minLength: 0)
                        }
                        .padding(8)
                        .background(selectedMode == mode ? Color.accentColor.opacity(0.08) : Color.primary.opacity(0.03),
                                    in: RoundedRectangle(cornerRadius: 8))
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }

            Divider()

            if controller.isScanningPreflight {
                HStack(spacing: 8) {
                    ProgressView().controlSize(.small)
                    Text(words("Scanning folder…", "正在统计文件夹内容…"))
                        .font(.callout)
                        .foregroundStyle(.secondary)
                }
            } else if let preflight = controller.preflight {
                VStack(alignment: .leading, spacing: 5) {
                    summaryRow(words("Files to index", "将吸收文件"), value: "\(preflight.supportedFiles)")
                    if preflight.estimatedOCRPages > 0 {
                        summaryRow(words("PDF pages needing OCR", "需本机 OCR 的 PDF 页数"),
                                   value: "\(preflight.estimatedOCRPages)")
                    }
                    if preflight.skippedSensitiveOrIgnored > 0 {
                        summaryRow(words("Skipped (sensitive / ignored)", "跳过（敏感或忽略规则）"),
                                   value: "\(preflight.skippedSensitiveOrIgnored)")
                    }
                    if preflight.skippedOverLimit > 0 {
                        summaryRow(words("Skipped (over size/page limit)", "跳过（超大小或页数上限）"),
                                   value: "\(preflight.skippedOverLimit)")
                    }
                    if preflight.pendingICloudDownloads > 0 {
                        summaryRow(words("iCloud not downloaded (kept offline)", "iCloud 未下载（不自动拉取）"),
                                   value: "\(preflight.pendingICloudDownloads)")
                    }
                }
                .font(.callout)
            }

            if selectedMode != .searchOnly {
                if let ai = try? AIConfiguration.configured() {
                    Text(words("AI provider: \(ai.providerTitle) · \(ai.model)",
                               "当前 AI 服务商：\(ai.providerTitle) · \(ai.model)"))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                } else {
                    Text(words("No AI provider configured yet. You can still index now and connect one in Settings later.",
                               "尚未配置 AI 服务商。仍可先建索引，稍后在设置中连接服务商。"))
                        .font(.caption)
                        .foregroundStyle(.orange)
                }
            }

            HStack {
                Spacer()
                Button(words("Cancel", "取消")) {
                    controller.showsSetupSheet = false
                }
                .keyboardShortcut(.cancelAction)
                Button(words("Enable Knowledge Base", "开启知识库")) {
                    controller.enable(mode: selectedMode)
                }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 440)
    }

    private func summaryRow(_ label: String, value: String) -> some View {
        HStack {
            Text(label).foregroundStyle(.secondary)
            Spacer()
            Text(value).monospacedDigit().fontWeight(.medium)
        }
    }
}

/// Sends `/embeddings` requests to providers that support OpenAI-compatible embeddings
/// (OpenAI, Gemini OpenAI endpoint, SiliconFlow, Ollama, LM Studio, OpenRouter, Custom).
/// Providers without embeddings (Anthropic, DeepSeek, ChatGPT browser plan) return `nil`
/// so retrieval falls back transparently to pure BM25 (§10.2).
struct KnowledgeEmbeddingRoute: Sendable {
    let endpoint: URL
    let model: String
    let apiKey: String?

    static func resolve(for configuration: AIConfiguration,
                        defaults: UserDefaults = .standard,
                        readAPIKey: (AIProvider, URL) throws -> String? = { try AISecrets.key(for: $0, baseURL: $1) }) -> KnowledgeEmbeddingRoute? {
        guard !configuration.usesChatGPTPlan, configuration.platformAccount == nil else { return nil }
        let customModel = defaults.string(forKey: "aiEmbeddingModel.\(configuration.provider.rawValue)")?
            .trimmingCharacters(in: .whitespacesAndNewlines)

        let endpoint: URL
        let defaultModel: String
        switch configuration.provider {
        case .openAI:
            endpoint = configuration.baseURL.appendingPathComponent("embeddings")
            defaultModel = "text-embedding-3-small"
        case .gemini:
            guard let url = URL(string: "https://generativelanguage.googleapis.com/v1beta/openai/embeddings") else { return nil }
            endpoint = url
            defaultModel = "text-embedding-004"
        case .siliconFlow:
            endpoint = configuration.baseURL.appendingPathComponent("embeddings")
            defaultModel = "BAAI/bge-m3"
        case .ollama:
            endpoint = configuration.baseURL.appendingPathComponent("embeddings")
            defaultModel = "bge-m3"
        case .lmStudio, .openRouter, .custom:
            endpoint = configuration.baseURL.appendingPathComponent("embeddings")
            defaultModel = customModel ?? ""
        case .anthropic, .deepSeek, .zhipu:
            return nil
        }

        let resolvedModel = (customModel?.isEmpty == false ? customModel! : defaultModel)
        guard !resolvedModel.isEmpty else { return nil }
        let key = (try? readAPIKey(configuration.provider, configuration.baseURL)) ?? nil
        return KnowledgeEmbeddingRoute(endpoint: endpoint, model: resolvedModel, apiKey: key)
    }

    func embed(_ texts: [String], using sessionConfig: URLSessionConfiguration = .ephemeral) async throws -> [[Float]] {
        guard !texts.isEmpty else { return [] }
        struct Payload: Encodable {
            let model: String
            let input: [String]
        }
        struct Response: Decodable {
            struct Item: Decodable {
                let index: Int
                let embedding: [Float]
            }
            let data: [Item]
        }

        var request = URLRequest(url: endpoint)
        request.httpMethod = "POST"
        request.timeoutInterval = 15
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        if let apiKey, !apiKey.isEmpty {
            request.setValue("Bearer \(apiKey)", forHTTPHeaderField: "Authorization")
        }
        request.httpBody = try JSONEncoder().encode(Payload(model: model, input: texts))

        let session = URLSession(configuration: sessionConfig)
        defer { session.invalidateAndCancel() }
        let (data, response) = try await session.data(for: request)
        guard let http = response as? HTTPURLResponse, (200..<300).contains(http.statusCode) else {
            throw URLError(.badServerResponse)
        }
        let decoded = try JSONDecoder().decode(Response.self, from: data)
        return decoded.data.sorted { $0.index < $1.index }.map(\.embedding)
    }
}
