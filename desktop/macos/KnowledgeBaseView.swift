import Combine
import SwiftUI

/// Coordinates a folder knowledge base's lifecycle, preflight setup, background ingestion,
/// AI compilation, merging, topic naming, vector merge judgment, user overrides, and UI presentation.
@MainActor
final class KnowledgeBaseController: ObservableObject {
    @Published private(set) var folder: URL?
    @Published private(set) var record: KnowledgeBaseRecord?
    @Published private(set) var progress = KnowledgeIngestCoordinator.Progress()
    @Published private(set) var compileProgress = KnowledgeCompiler.Progress()
    @Published private(set) var snapshot = KnowledgeSnapshot()
    @Published private(set) var healthReport = KnowledgeHealthReport()
    @Published private(set) var activeOverrides: [KnowledgeOverride] = []
    @Published private(set) var tokenBudget = KnowledgeTokenBudget()
    @Published private(set) var hasExistingArtifacts = false
    @Published private(set) var preflight: KnowledgePreflight?
    @Published private(set) var isScanningPreflight = false
    @Published private(set) var isGeneratingOverview = false
    @Published private(set) var isCheckingContradictions = false
    @Published private(set) var isReconcilingConcept = false
    private(set) var suggestedMode = KnowledgeBaseMode.searchOnly
    @Published var showsSetupSheet = false
    @Published var showsSettingsSheet = false
    @Published var showsAssistant = false
    @Published private(set) var showsKnowledgeHome = false
    /// In a window too narrow for both, whether the document has the space.
    @Published private(set) var showsDocumentOverHome = false
    /// Whether the window is that narrow; set by the view that lays them out.
    @Published var homeCoversDocument = false
    @Published var issue: String?

    private let store: KnowledgeBaseStore
    private var executable: URL?
    private(set) var coordinator: KnowledgeIngestCoordinator?
    private(set) var artifacts: KnowledgeArtifactStore?
    private(set) var compiler: KnowledgeCompiler?
    private(set) var cardGuide: KnowledgeCardGuide?
    private(set) var vectorStore: KnowledgeVectorStore?
    private var detectedContradictions: [KnowledgeContradiction] = []
    private var failedReconcileKeys = Set<String>()
    private var failedTopicNamingKeys = Set<String>()
    private var embeddingTask: Task<Void, Never>?
    private var topicNamingTask: Task<Void, Never>?
    private var reconcileTask: Task<Void, Never>?
    private var progressCancellable: AnyCancellable?
    private var compileCancellable: AnyCancellable?
    private var preflightTask: Task<Void, Never>?
    /// Cards organized since the last full merge, shown before the pass ends.
    private var freshCards: [String: KnowledgeSourceCard] = [:]
    private var liveMergeTask: Task<Void, Never>?
    private var mergeTask: Task<Void, Never>?
    private var needsMerge = false

    var onStateChanged: (() -> Void)?

    init(store: KnowledgeBaseStore = KnowledgeBaseStore()) {
        self.store = store
    }

    var isEnabled: Bool { record != nil && coordinator != nil }
    var index: KnowledgeIndex? { coordinator?.index }
    var attentionEntries: [KnowledgeLocalState.Entry] { coordinator?.attentionEntries ?? [] }

    /// Resolves AI configuration using this folder's provider/model override (or global default).
    /// Background work (compiling, naming, reconciling, merging) runs on the route's low-cost model
    /// unless this folder pins a model; questions keep the chat model.
    func resolveAIConfiguration(background: Bool = false) -> AIConfiguration? {
        let providerOverride = record?.providerOverride.flatMap(AIProvider.init(rawValue:))
        guard let config = try? AIConfiguration.configured(
            providerOverride: providerOverride,
            modelOverride: record?.modelOverride
        ) else { return nil }
        guard (try? config.validateStoredCredentials()) != nil else { return nil }
        if background, record?.modelOverride == nil, let cheap = config.backgroundModel,
           let cheaper = try? AIConfiguration.configured(providerOverride: providerOverride, modelOverride: cheap) {
            return cheaper
        }
        return config
    }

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
        topicNamingTask?.cancel()
        topicNamingTask = nil
        reconcileTask?.cancel()
        reconcileTask = nil
        failedReconcileKeys.removeAll()
        failedTopicNamingKeys.removeAll()
        stopMerging()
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
        activeOverrides = []
        tokenBudget = .init()
        preflight = nil
        isScanningPreflight = false
        showsSetupSheet = false
        showsSettingsSheet = false
        showsAssistant = false
        showsKnowledgeHome = false
        hasExistingArtifacts = false
        folder = nil
    }

    func beginSetup() {
        guard let folder else { return }
        issue = nil
        // Organizing, when there is a model to do it. Without one it would only index.
        suggestedMode = resolveAIConfiguration() == nil ? .searchOnly : .autoOrganize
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

    func enable(mode: KnowledgeBaseMode,
                providerOverride: AIProvider? = nil,
                dailyTokenLimit: Int? = nil,
                reconcileConcepts: Bool = false,
                addToGitIgnore: Bool = false) {
        guard let folder, let executable else { return }
        do {
            if addToGitIgnore, mode == .autoOrganize, preflight?.isGitRepository == true {
                try? KnowledgeGitIgnore.ensureIgnored(in: folder)
            }
            let saved = try store.enable(
                folder: folder,
                mode: mode,
                providerOverride: providerOverride?.rawValue,
                dailyTokenLimit: dailyTokenLimit,
                reconcileConcepts: reconcileConcepts
            )
            startCoordinator(for: folder, record: saved, executable: executable)
            guard isEnabled else { return }
            showsSetupSheet = false
            // Organizing fills Project Knowledge as it goes, so show that.
            if mode == .autoOrganize { openKnowledgeHome() } else { showsAssistant = true }
            onStateChanged?()
        } catch {
            issue = error.localizedDescription
        }
    }

    func changeMode(_ mode: KnowledgeBaseMode) {
        guard let record else { return }
        updateSettings(
            mode: mode,
            providerOverride: record.providerOverride.flatMap(AIProvider.init(rawValue:)),
            dailyTokenLimit: record.dailyTokenLimit,
            ocrOnlyOnACPower: record.ocrOnlyOnACPower,
            reconcileConcepts: record.reconcileConcepts
        )
    }

    func updateSettings(mode: KnowledgeBaseMode,
                        providerOverride: AIProvider?,
                        dailyTokenLimit: Int?,
                        ocrOnlyOnACPower: Bool,
                        reconcileConcepts: Bool) {
        guard let folder else { return }
        do {
            if let updated = try store.update(folder: folder, { rec in
                rec.mode = mode
                rec.providerOverride = providerOverride?.rawValue
                rec.dailyTokenLimit = dailyTokenLimit
                rec.ocrOnlyOnACPower = ocrOnlyOnACPower
                rec.reconcileConcepts = reconcileConcepts
            }) {
                record = updated
                coordinator?.updateRecord(updated)
                if mode == .autoOrganize {
                    startAutoCompileIfReady()
                    reconcilePendingConceptsIfEnabled(for: snapshot)
                } else {
                    compiler?.stop()
                    topicNamingTask?.cancel()
                    reconcileTask?.cancel()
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
            topicNamingTask?.cancel()
            topicNamingTask = nil
            reconcileTask?.cancel()
            reconcileTask = nil
            stopMerging()
            compileCancellable = nil
            compiler = nil
            coordinator?.stop()
            progressCancellable = nil
            coordinator = nil
            artifacts = nil
            cardGuide = nil
            vectorStore = nil
            detectedContradictions = []
            failedReconcileKeys.removeAll()
            failedTopicNamingKeys.removeAll()
            try store.disable(folder: folder, removeFolderArtifacts: removeFolderArtifacts)
            record = nil
            progress = .init()
            compileProgress = .init()
            snapshot = .init()
            healthReport = .init()
            activeOverrides = []
            tokenBudget = .init()
            showsAssistant = false
            showsKnowledgeHome = false
            showsSettingsSheet = false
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
            topicNamingTask?.cancel()
            reconcileTask?.cancel()
        } else {
            startAutoCompileIfReady()
        }
    }

    func toggleAssistant() {
        guard isEnabled else { return }
        showsAssistant.toggle()
        // One panel at a time beside the document.
        if showsAssistant { closeKnowledgeHome() }
    }

    /// Whether Project Knowledge is on screen, not just behind the document.
    var isKnowledgeHomeInView: Bool {
        showsKnowledgeHome && !(homeCoversDocument && showsDocumentOverHome)
    }

    func toggleKnowledgeHome() {
        if isKnowledgeHomeInView { closeKnowledgeHome() } else { openKnowledgeHome() }
    }

    func openKnowledgeHome() {
        guard isEnabled else { return }
        showsAssistant = false
        showsDocumentOverHome = false
        guard !showsKnowledgeHome else { return }
        showsKnowledgeHome = true
        refreshMergedSnapshot()
    }

    func closeKnowledgeHome() {
        showsKnowledgeHome = false
        showsDocumentOverHome = false
    }

    /// Something was opened to read. Beside the document nothing changes; a
    /// narrow window shows the document, with a way back.
    func revealDocument() {
        if showsKnowledgeHome, !showsDocumentOverHome { showsDocumentOverHome = true }
    }

    /// Organizes what is waiting now, or says what is missing.
    func organizeNow() {
        guard resolveAIConfiguration(background: true) != nil else {
            issue = words("Connect an AI provider in Settings to organize sources.", "请先在设置中连接 AI 服务商，再整理资料。")
            return
        }
        startAutoCompileIfReady()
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
              let compiler, let configuration = resolveAIConfiguration(background: true) else { return }
        compiler.compilePending(
            model: configuration.model,
            dailyTokenLimit: record.dailyTokenLimit,
            existingTags: snapshot.topTags,
            width: configuration.requestsAtOnce
        ) { instructions, input, maxTokens in
            try await configuration.organizingText(instructions: instructions, input: input, maxOutputTokens: maxTokens)
        }
    }

    /// Re-merges `.mdpress/knowledge/` cards, overrides, concepts, and topics on a background thread.
    /// One merge at a time: they write the same files. A request made during
    /// one runs once more afterwards.
    func refreshMergedSnapshot() {
        guard mergeTask == nil else { needsMerge = true; return }
        guard let artifacts, let index, let record else { return }
        needsMerge = false
        let shownTopics = snapshot.topics
        let clusterURL = store.clusterStateURL(for: record.id)
        let budgetURL = store.budgetFileURL(for: record.id)
        let attention = attentionEntries
        let existingContradictions = detectedContradictions
        mergeTask = Task { [weak self] in
            let outcome = await Task.detached(priority: .utility) { () -> (KnowledgeSnapshot, KnowledgeHealthReport, [KnowledgeOverride], KnowledgeTokenBudget)? in
                guard let snap = try? KnowledgeMerge.runAndPersist(artifacts: artifacts, index: index, clusterStateURL: clusterURL,
                                                                   shownTopics: shownTopics) else {
                    return nil
                }
                let health = KnowledgeHealthChecker.runLocalChecks(
                    index: index, snapshot: snap, attentionEntries: attention,
                    existingContradictions: existingContradictions
                )
                let overrides = artifacts.loadActiveOverrides()
                let budget = KnowledgeTokenBudget.load(from: budgetURL)
                return (snap, health, overrides, budget)
            }.value
            guard let self, !Task.isCancelled else { return }
            self.mergeTask = nil
            defer { if self.needsMerge { self.refreshMergedSnapshot() } }
            guard let (merged, report, overrides, budget) = outcome else { return }
            // What was organized while this ran is still to come.
            let known = Dictionary(uniqueKeysWithValues: merged.cards.map { ($0.id, $0.fingerprint) })
            self.freshCards = self.freshCards.filter { known[$0.key] != $0.value.fingerprint }
            if self.freshCards.isEmpty {
                self.liveMergeTask?.cancel()
                self.liveMergeTask = nil
                self.snapshot = merged
            } else {
                self.showFreshCards(over: merged)
            }
            self.healthReport = report
            self.activeOverrides = overrides
            self.tokenBudget = budget
            self.cardGuide = merged.cards.isEmpty ? nil : KnowledgeCardGuide(snapshot: merged)
            self.hasExistingArtifacts = !merged.cards.isEmpty || KnowledgeBaseStore.hasExistingArtifacts(in: artifacts.folder)
            self.syncEmbeddingsAndConceptMerges(for: merged)
            self.nameUnnamedTopicsIfNeeded(for: merged)
            self.reconcilePendingConceptsIfEnabled(for: merged)
            self.onStateChanged?()
        }
    }

    private func stopMerging() {
        mergeTask?.cancel()
        mergeTask = nil
        liveMergeTask?.cancel()
        liveMergeTask = nil
        needsMerge = false
        freshCards = [:]
    }

    /// Shows a card soon after it is organized. Only in memory: the pass that
    /// ends the run writes the files, groups topics and asks the model.
    func showFreshCard(_ card: KnowledgeSourceCard) {
        freshCards[card.id] = card
        guard liveMergeTask == nil else { return }
        liveMergeTask = Task { [weak self] in
            try? await Task.sleep(for: Self.liveMergeDelay)
            guard let self, !Task.isCancelled else { return }
            self.liveMergeTask = nil
            // A merge under way picks the new cards up when it ends.
            if self.mergeTask == nil, !self.freshCards.isEmpty { self.showFreshCards(over: self.snapshot) }
        }
    }

    static let liveMergeDelay = Duration.milliseconds(1200)

    private func showFreshCards(over base: KnowledgeSnapshot) {
        guard let artifacts else { return }
        let fresh = freshCards
        liveMergeTask?.cancel()
        liveMergeTask = Task { [weak self] in
            let merged = await Task.detached(priority: .utility) {
                var merged = KnowledgeMerge.merge(cards: base.cards.filter { fresh[$0.id] == nil } + fresh.values,
                                     overrides: artifacts.loadOverrides(),
                                     existingConcepts: base.concepts, existingTopics: base.topics,
                                     lastClusteredSourceCount: base.lastClusteredSourceCount)
                merged.versions = base.versions
                return merged
            }.value
            guard let self, !Task.isCancelled else { return }
            self.liveMergeTask = nil
            if self.mergeTask == nil { self.snapshot = merged }
            // Cards that arrived meanwhile get their turn.
            if let next = self.freshCards.values.first(where: { fresh[$0.id] != $0 }) { self.showFreshCard(next) }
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

    /// Undoes a previously recorded hide/markWrong/merge correction by appending a `.restore` record.
    func restoreOverride(_ item: KnowledgeOverride) {
        recordOverride(KnowledgeOverride(
            targetKind: item.targetKind,
            targetKey: item.targetKey,
            action: .restore
        ))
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
                in: folder,
                localSearch: turn.isLocalSearch
            )
            coordinator?.applyChanges(ProjectTreeMonitor.Change(paths: [relative], structural: true))
            return relative
        } catch {
            issue = error.localizedDescription
            return nil
        }
    }

    /// Lazily generates an AI synthesis overview for a concept backed by >= 3 sources.
    func generateOverview(for concept: KnowledgeConceptPage) {
        guard let artifacts, let record, !isGeneratingOverview, concept.sourceIDs.count >= 3 else { return }
        guard let configuration = resolveAIConfiguration() else {
            issue = words("Connect an AI provider in Settings to generate a concept overview.",
                          "请先在设置中连接 AI 服务商，再生成概念综述。")
            return
        }
        isGeneratingOverview = true
        let cards = snapshot.cards
        let budgetURL = store.budgetFileURL(for: record.id)
        Task { [weak self] in
            defer { self?.isGeneratingOverview = false }
            do {
                let (overview, spent) = try await KnowledgeCompileRequest.generateConceptOverview(for: concept) { instructions, input, maxTokens in
                    try await configuration.generateText(instructions: instructions, input: input, maxOutputTokens: maxTokens)
                }
                var updated = concept
                updated.overview = overview
                updated.overviewFingerprint = KnowledgeMerge.overviewFingerprint(sourceIDs: concept.sourceIDs, cards: cards)
                updated.updated = Date()
                try await Task.detached(priority: .utility) {
                    try artifacts.saveConceptPage(updated)
                    var budget = KnowledgeTokenBudget.load(from: budgetURL)
                    budget.record(tokens: spent)
                    try? budget.save(to: budgetURL)
                }.value
                self?.refreshMergedSnapshot()
            } catch {
                self?.issue = error.localizedDescription
            }
        }
    }

    /// Runs on-demand AI contradiction detection for one concept page (>= 2 sources),
    /// persisting detected conflicts directly into the concept page and Needs Attention.
    func checkContradictions(for concept: KnowledgeConceptPage) {
        guard let artifacts, !isCheckingContradictions, concept.sourceIDs.count >= 2 else { return }
        guard let configuration = resolveAIConfiguration() else {
            issue = words("Connect an AI provider in Settings to check for contradictions.",
                          "请先在设置中连接 AI 服务商，再检查疑似矛盾。")
            return
        }
        isCheckingContradictions = true
        let cards = snapshot.cards
        let dateBySourceID = Dictionary(uniqueKeysWithValues: cards.map { ($0.id, $0.date) })
        Task { [weak self] in
            defer { self?.isCheckingContradictions = false }
            do {
                let found = try await KnowledgeHealthChecker.checkContradictions(for: concept) { instructions, input, maxTokens in
                    try await configuration.generateText(instructions: instructions, input: input, maxOutputTokens: maxTokens)
                }
                guard let self else { return }
                let persistedConflicts = found.map { item in
                    KnowledgeConceptPage.Conflict(
                        id: item.id,
                        firstSourceID: item.firstSourceID,
                        firstSourceTitle: item.firstSourceTitle,
                        firstSourceDate: dateBySourceID[item.firstSourceID] ?? nil,
                        firstCitation: item.firstCitation,
                        secondSourceID: item.secondSourceID,
                        secondSourceTitle: item.secondSourceTitle,
                        secondSourceDate: dateBySourceID[item.secondSourceID] ?? nil,
                        secondCitation: item.secondCitation,
                        explanation: item.explanation
                    )
                }
                var updated = concept
                updated.conflicts = persistedConflicts
                updated.overviewFingerprint = KnowledgeMerge.overviewFingerprint(sourceIDs: concept.sourceIDs, cards: cards)
                updated.updated = Date()
                try await Task.detached(priority: .utility) {
                    try artifacts.saveConceptPage(updated)
                }.value
                self.detectedContradictions.removeAll { $0.conceptSlug == concept.slug }
                self.detectedContradictions.append(contentsOf: found)
                self.refreshMergedSnapshot()
            } catch {
                self?.issue = error.localizedDescription
            }
        }
    }

    /// Runs on-demand cross-source reconciliation for a single concept page (>= 2 sources).
    func reconcileConcept(_ concept: KnowledgeConceptPage) {
        guard let artifacts, let record, !isReconcilingConcept, concept.sourceIDs.count >= 2 else { return }
        guard let configuration = resolveAIConfiguration() else {
            issue = words("Connect an AI provider in Settings to reconcile concepts.",
                          "请先在设置中连接 AI 服务商，再进行概念对账。")
            return
        }
        isReconcilingConcept = true
        let cards = snapshot.cards
        let expectedFP = KnowledgeMerge.overviewFingerprint(sourceIDs: concept.sourceIDs, cards: cards)
        failedReconcileKeys.remove("\(concept.slug)|\(expectedFP)")
        let budgetURL = store.budgetFileURL(for: record.id)
        Task { [weak self] in
            defer { self?.isReconcilingConcept = false }
            do {
                let result = try await KnowledgeCompileRequest.reconcileConcept(concept, cards: cards) { instructions, input, maxTokens in
                    try await configuration.generateText(instructions: instructions, input: input, maxOutputTokens: maxTokens)
                }
                try await Task.detached(priority: .utility) {
                    if !result.homonymOverrides.isEmpty {
                        for ovr in result.homonymOverrides {
                            try artifacts.appendOverride(ovr)
                        }
                    } else {
                        try artifacts.saveConceptPage(result.updatedConcept)
                    }
                    var budget = KnowledgeTokenBudget.load(from: budgetURL)
                    budget.record(tokens: result.tokensUsed)
                    try? budget.save(to: budgetURL)
                }.value
                self?.refreshMergedSnapshot()
            } catch {
                self?.issue = error.localizedDescription
            }
        }
    }

    /// Background concept-level reconciliation when `reconcileConcepts` is enabled in Auto-organize mode.
    /// Processes concepts with >= 2 sources whose `reconcileFingerprint` is stale, honoring daily token limits.
    private func reconcilePendingConceptsIfEnabled(for snapshot: KnowledgeSnapshot) {
        guard let record, record.mode == .autoOrganize, record.reconcileConcepts,
              !progress.isPaused, !KnowledgePowerState.isLowPowerModeEnabled,
              // Sources still to come would change the concepts, and the work would be done twice.
              reconcileTask == nil, compiler?.progress.isCompiling != true, let artifacts,
              let configuration = resolveAIConfiguration(background: true) else { return }

        let pending: [(concept: KnowledgeConceptPage, failKey: String)] = snapshot.concepts.compactMap { concept in
            guard concept.sourceIDs.count >= 2 else { return nil }
            let expectedFP = KnowledgeMerge.overviewFingerprint(sourceIDs: concept.sourceIDs, cards: snapshot.cards)
            guard concept.reconcileFingerprint != expectedFP else { return nil }
            let failKey = "\(concept.slug)|\(expectedFP)"
            guard !failedReconcileKeys.contains(failKey) else { return nil }
            return (concept, failKey)
        }
        guard !pending.isEmpty else { return }

        let cards = snapshot.cards
        let budgetURL = store.budgetFileURL(for: record.id)
        let dailyLimit = record.dailyTokenLimit

        reconcileTask = Task { [weak self] in
            defer { self?.reconcileTask = nil }
            var changedAny = false
            let width = configuration.requestsAtOnce
            await KnowledgeParallel.run(Array(pending.prefix(6 * width)), width: width) { item -> KnowledgeCompileRequest.ConceptReconciliationResult?? in
                guard !Task.isCancelled, !KnowledgePowerState.isLowPowerModeEnabled,
                      KnowledgeTokenBudget.load(from: budgetURL).canSpend(limit: dailyLimit) else { return nil }
                return .some(try? await KnowledgeCompileRequest.reconcileConcept(item.concept, cards: cards) { instructions, input, maxTokens in
                    try await configuration.generateText(instructions: instructions, input: input, maxOutputTokens: maxTokens)
                })
            } each: { [weak self] item, outcome in
                // Not asked: another day's tokens, or the reader stopped it.
                guard let outcome, !Task.isCancelled else { return }
                if let result = outcome {
                    try? await Task.detached(priority: .utility) {
                        if !result.homonymOverrides.isEmpty {
                            for ovr in result.homonymOverrides {
                                try artifacts.appendOverride(ovr)
                            }
                        } else {
                            try artifacts.saveConceptPage(result.updatedConcept)
                        }
                    }.value
                    KnowledgeTokenBudget.spend(result.tokensUsed, at: budgetURL)
                    changedAny = true
                } else {
                    self?.failedReconcileKeys.insert(item.failKey)
                }
            }
            if changedAny {
                self?.refreshMergedSnapshot()
            }
        }
    }

    /// Names newly created or substantially changed topics via AI in `.autoOrganize` mode (§5.6).
    private func nameUnnamedTopicsIfNeeded(for snapshot: KnowledgeSnapshot) {
        guard let record, record.mode == .autoOrganize, !progress.isPaused,
              !KnowledgePowerState.isLowPowerModeEnabled, compiler?.progress.isCompiling != true,
              let artifacts, let configuration = resolveAIConfiguration(background: true) else { return }
        let unnamed: [(topic: KnowledgeTopicPage, failKey: String)] = snapshot.topics.compactMap { topic in
            guard !topic.nameGeneratedByAI && topic.conceptSlugs.count >= 2 else { return nil }
            let failKey = "\(topic.id)|\(topic.conceptSlugs.joined(separator: ","))"
            guard !failedTopicNamingKeys.contains(failKey) else { return nil }
            return (topic, failKey)
        }
        guard !unnamed.isEmpty, topicNamingTask == nil else { return }

        let conceptBySlug = Dictionary(uniqueKeysWithValues: snapshot.concepts.map { ($0.slug, $0) })
        let budgetURL = store.budgetFileURL(for: record.id)
        let dailyLimit = record.dailyTokenLimit

        topicNamingTask = Task { [weak self] in
            defer { self?.topicNamingTask = nil }
            var renamedAny = false
            let width = configuration.requestsAtOnce
            await KnowledgeParallel.run(Array(unnamed.prefix(4 * width)), width: width) { item -> (name: String, summary: String, tokensUsed: Int)?? in
                guard !Task.isCancelled, KnowledgeTokenBudget.load(from: budgetURL).canSpend(limit: dailyLimit) else { return nil }
                let sampleNotes = item.topic.conceptSlugs.prefix(8).compactMap { conceptBySlug[$0]?.entries.first?.statement.text }
                return .some(try? await KnowledgeCompileRequest.nameTopic(
                    conceptNames: item.topic.conceptNames,
                    sampleNotes: sampleNotes
                ) { instructions, input, maxTokens in
                    try await configuration.generateText(instructions: instructions, input: input, maxOutputTokens: maxTokens)
                })
            } each: { [weak self] item, outcome in
                guard let outcome, !Task.isCancelled else { return }
                if let result = outcome {
                    var updated = item.topic
                    updated.name = result.name
                    updated.summary = result.summary
                    updated.nameGeneratedByAI = true
                    updated.updated = Date()
                    try? await Task.detached(priority: .utility) {
                        try artifacts.saveTopicPage(updated)
                    }.value
                    KnowledgeTokenBudget.spend(result.tokensUsed, at: budgetURL)
                    renamedAny = true
                } else {
                    self?.failedTopicNamingKeys.insert(item.failKey)
                }
            }
            if renamedAny {
                self?.refreshMergedSnapshot()
            }
        }
    }

    /// Lazily embeds compiled cards and concepts when the configured provider supports `/embeddings`,
    /// and asks AI to judge high-similarity concept pairs (>= 0.88) once per pair (§5.6).
    private func syncEmbeddingsAndConceptMerges(for snapshot: KnowledgeSnapshot) {
        // Search only promises that nothing leaves this Mac, organized cards included.
        guard let record, record.mode != .searchOnly, let vectorStore, let artifacts,
              let configuration = resolveAIConfiguration(background: true),
              let route = KnowledgeEmbeddingRoute.resolve(for: configuration),
              !snapshot.cards.isEmpty else { return }
        let judgedURL = store.judgedMergesURL(for: record.id)
        let budgetURL = store.budgetFileURL(for: record.id)
        let allowAutoMerge = record.mode == .autoOrganize && !progress.isPaused && !KnowledgePowerState.isLowPowerModeEnabled
        let dailyLimit = record.dailyTokenLimit

        embeddingTask?.cancel()
        embeddingTask = Task.detached(priority: .background) { [weak self] in
            try? vectorStore.prune(kind: .card, keeping: Set(snapshot.cards.map(\.id)))
            try? vectorStore.prune(kind: .concept, keeping: Set(snapshot.concepts.map(\.slug)))

            // 1. Embed cards.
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

            // 2. Embed concepts.
            var conceptBatch: [(slug: String, hash: String, text: String)] = []
            for concept in snapshot.concepts {
                if Task.isCancelled { return }
                let text = ([concept.name] + concept.aliases + concept.entries.prefix(4).map(\.statement.text))
                    .filter { !$0.isEmpty }.joined(separator: "\n")
                let hash = KnowledgeHash.sha256(of: text)
                if (try? vectorStore.existingHash(entityID: concept.slug, kind: .concept, model: route.model)) == hash {
                    continue
                }
                conceptBatch.append((concept.slug, hash, String(text.prefix(2_000))))
            }
            offset = 0
            while offset < conceptBatch.count && !Task.isCancelled {
                let slice = Array(conceptBatch[offset..<min(offset + 24, conceptBatch.count)])
                offset += 24
                if let vectors = try? await route.embed(slice.map(\.text)), vectors.count == slice.count {
                    for (item, vec) in zip(slice, vectors) {
                        try? vectorStore.upsert(entityID: item.slug, kind: .concept, model: route.model,
                                                contentHash: item.hash, vector: vec)
                    }
                }
            }

            // 3. Judge high-similarity concept pairs (>= 0.88) via AI once and record merges into overrides/.
            guard allowAutoMerge, !Task.isCancelled else { return }
            let pairs = (try? vectorStore.nearDuplicatePairs(kind: .concept, model: route.model, threshold: 0.88, limit: 8)) ?? []
            guard !pairs.isEmpty else { return }
            var judged: Set<String> = (try? Data(contentsOf: judgedURL))
                .flatMap { try? JSONDecoder().decode(Set<String>.self, from: $0) } ?? []
            let conceptBySlug = Dictionary(uniqueKeysWithValues: snapshot.concepts.map { ($0.slug, $0) })
            var mergedAny = false

            for pair in pairs {
                if Task.isCancelled { return }
                let key = "\(pair.firstID)::\(pair.secondID)"
                guard !judged.contains(key),
                      let first = conceptBySlug[pair.firstID],
                      let second = conceptBySlug[pair.secondID] else { continue }
                var budget = KnowledgeTokenBudget.load(from: budgetURL)
                guard budget.canSpend(limit: dailyLimit) else { break }

                let verdict = try? await KnowledgeCompileRequest.judgeConceptMerge(first: first, second: second) { instructions, input, maxTokens in
                    try await configuration.generateText(instructions: instructions, input: input, maxOutputTokens: maxTokens)
                }
                if let verdict {
                    judged.insert(key)
                    budget.record(tokens: verdict.tokensUsed)
                    try? budget.save(to: budgetURL)
                    if verdict.shouldMerge {
                        let preferred = verdict.preferredName ?? (first.entries.count >= second.entries.count ? first.name : second.name)
                        let alias = BookWiki.folded(preferred) == BookWiki.folded(first.name) ? second.name : first.name
                        try? artifacts.appendOverride(KnowledgeOverride(
                            targetKind: .concept,
                            targetKey: BookWiki.folded(alias),
                            action: .mergeConcept,
                            value: preferred
                        ))
                        mergedAny = true
                    }
                }
            }
            if let encoded = try? JSONEncoder().encode(judged) {
                try? encoded.write(to: judgedURL, options: .atomic)
            }
            if mergedAny {
                await MainActor.run { [weak self] in self?.refreshMergedSnapshot() }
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
            // Cross-Mac reuse: skip PDF extraction and Vision OCR when another Mac already synced matching text/<id>.md.
            instance.loadSyncedExtractedText = { [weak self] sourceID, contentHash in
                guard let artifacts = self?.artifacts,
                      let card = artifacts.loadSourceCard(sourceID: sourceID),
                      card.contentHash == contentHash,
                      card.extraction == "ok" else { return nil }
                return artifacts.loadExtractedText(sourceID: sourceID)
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
            compilerInstance.onCardCompiled = { [weak self] in self?.showFreshCard($0) }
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

/// The sheets belong to the document, not the sidebar, which may be hidden.
struct KnowledgeSheets: ViewModifier {
    @ObservedObject var controller: KnowledgeBaseController

    func body(content: Content) -> some View {
        content
            .sheet(isPresented: $controller.showsSetupSheet) { KnowledgeSetupSheet(controller: controller) }
            .background(Color.clear
                .sheet(isPresented: $controller.showsSettingsSheet) { KnowledgeSettingsSheet(controller: controller) })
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
                    .font(.system(size: ReaderLook.size12))
                    .foregroundStyle(.secondary)
                Text(controller.hasExistingArtifacts
                     ? words("Use Existing Knowledge Base…", "使用已有知识库…")
                     : words("Set Up Knowledge Base…", "设置知识库…"))
                    .font(.caption)
                    .lineLimit(1)
                Spacer(minLength: 0)
                Image(systemName: "chevron.right")
                    .font(.system(size: ReaderLook.size9, weight: .semibold))
                    .foregroundStyle(.tertiary)
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 6)
            .background(.quaternary.opacity(0.45), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(words("Optional passage search and project knowledge. Regular Find works without setup.",
                    "可选的段落搜索与知识整理。普通查找无需设置。"))
    }

    private func enabledBar(_ record: KnowledgeBaseRecord) -> some View {
        let activity = controller.activity
        return VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                KnowledgeActivityLine(activity: activity)
                Spacer(minLength: 2)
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
                    Button(controller.progress.isPaused ? words("Resume Updating", "继续更新") : words("Pause Updating", "暂停更新"),
                           action: controller.togglePause)
                    Button(words("Rescan Folder", "重新扫描文件夹")) {
                        controller.coordinator?.syncAll()
                    }
                    if record.mode == .autoOrganize {
                        Button(words("Organize Now", "立即整理"), action: controller.organizeNow)
                    }
                    Button(words("Knowledge Base Settings…", "知识库设置…")) {
                        controller.showsSettingsSheet = true
                    }
                    Divider()
                    Button(words("Turn Off Knowledge Base…", "关闭知识库…"), role: .destructive) {
                        confirmsDisable = true
                    }
                } label: {
                    Image(systemName: "ellipsis.circle")
                        .font(.system(size: ReaderLook.size12))
                        .foregroundStyle(.secondary)
                }
                .menuStyle(.borderlessButton)
                .menuIndicator(.hidden)
                .fixedSize()
                .accessibilityLabel(words("Knowledge base options", "知识库选项"))
            }

            HStack(spacing: 6) {
                panelButton(words("Find Passages", "查找段落"), symbol: "magnifyingglass",
                            isOpen: controller.showsAssistant, action: controller.toggleAssistant)
                    .help(words("Search passages in this folder's indexed files", "搜索此文件夹已索引的段落"))
                if record.mode == .autoOrganize || !controller.snapshot.cards.isEmpty {
                    panelButton(words("Project Knowledge", "项目知识"), symbol: "square.grid.2x2",
                                isOpen: controller.isKnowledgeHomeInView, action: controller.toggleKnowledgeHome)
                        .help(words("Topics and sources, beside the document", "在正文旁查看主题与资料"))
                }
            }
        }
    }

    private func panelButton(_ title: String, symbol: String, isOpen: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Label(title, systemImage: symbol)
                .font(.caption.weight(.medium))
                .lineLimit(1)
                .frame(maxWidth: .infinity)
                .padding(.horizontal, 6)
                .padding(.vertical, 5)
                .background(isOpen ? Color.accentColor.opacity(0.16) : Color.primary.opacity(0.06),
                            in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityValue(isOpen ? words("Open", "已打开") : words("Closed", "已关闭"))
    }
}

/// "~1.2M tokens ≈ $0.14", with the dollar part only when the model's list price is known.
func knowledgeCostLabel(tokens: Int, model: String?) -> String {
    let count = "~" + formatTokenCount(tokens)
    guard let model, let dollars = AIModelPricing.dollars(tokens: tokens, model: model) else { return count }
    return count + " ≈ " + AIModelPricing.format(dollars)
}

/// Daily token budget choices, with any extra values (the current and recommended limits) folded in.
func knowledgeBudgetOptions(including extra: [Int], recommended: Int = 0,
                            model: String?) -> [(label: String, tokens: Int)] {
    let values = Set([0, 100_000, 500_000, 2_000_000] + extra.filter { $0 > 0 }).sorted { a, b in
        a == 0 ? false : (b == 0 ? true : a < b)
    }
    return values.map { tokens in
        guard tokens > 0 else { return (words("Unlimited", "不限制"), 0) }
        var label = formatTokenCount(tokens) + " / " + words("day", "天")
        if let model, let dollars = AIModelPricing.dollars(tokens: tokens, model: model) {
            label += " ≈ " + AIModelPricing.format(dollars)
        }
        if tokens == recommended { label += words(" (recommended)", "（推荐）") }
        return (label, tokens)
    }
}

/// Preflight confirmation sheet shown before enabling a folder knowledge base.
struct KnowledgeSetupSheet: View {
    @ObservedObject var controller: KnowledgeBaseController
    @State private var selectedMode: KnowledgeBaseMode
    @State private var providerOverride: AIProvider? = nil
    @State private var dailyTokenLimit: Int = 0 // 0 = unlimited
    @State private var choseBudget = false
    @State private var reconcileConcepts = true
    @State private var addToGitIgnore = true

    init(controller: KnowledgeBaseController) {
        self.controller = controller
        _selectedMode = State(initialValue: controller.suggestedMode)
    }

    /// The configuration questions use, and the cheaper model background organizing uses.
    private var aiRoute: (chat: AIConfiguration, backgroundModel: String)? {
        guard let ai = try? AIConfiguration.configured(providerOverride: providerOverride) else { return nil }
        return (ai, ai.backgroundModel ?? ai.model)
    }

    /// First-pass organizing tokens, including concept reconciliation when it is on.
    private var estimatedTokens: Int {
        guard let base = controller.preflight?.estimatedCompileTokens, base > 0 else { return 0 }
        return reconcileConcepts ? base + base * 3 / 10 : base
    }

    /// Room for the whole first pass in about a day, with some slack, rounded up to 100K.
    private var recommendedBudget: Int {
        guard estimatedTokens > 0 else { return 0 }
        let slack = estimatedTokens * 3 / 2
        return (slack + 99_999) / 100_000 * 100_000
    }

    private var budgetChoice: Binding<Int> {
        Binding(get: { dailyTokenLimit }, set: { dailyTokenLimit = $0; choseBudget = true })
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(words("Set Up Knowledge Base", "设置知识库"))
                .font(.title3.weight(.semibold))

            if let folder = controller.folder {
                Text(folder.lastPathComponent)
                    .font(.callout)
                    .foregroundStyle(.secondary)
            }

            Text(words("Regular Find already works. A knowledge base adds passage search across this folder’s source files.",
                       "普通查找无需设置。知识库可以跨资料查找相关段落。"))
                .font(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)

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
                                Text(mode == .searchOnly ? words("Passage search", "段落搜索") : mode.title)
                                    .font(.callout.weight(.medium))
                                Text(mode == .searchOnly
                                     ? words("Index source files on this Mac, including text recognized in scanned PDFs. Nothing is sent to an outside service.",
                                             "在本机索引资料，包括扫描版 PDF 识别出的文字。不向外部服务发送内容。")
                                     : mode.summary)
                                    .font(.caption)
                                    .foregroundStyle(.secondary)
                                    .fixedSize(horizontal: false, vertical: true)
                            }
                            Spacer(minLength: 0)
                        }
                        .padding(8)
                        .background(selectedMode == mode ? Color.accentColor.opacity(0.08) : Color.primary.opacity(0.03),
                                    in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }

            if selectedMode != .searchOnly {
                HStack {
                    Text(words("AI Provider", "AI 服务商")).font(.callout)
                    Spacer()
                    Picker("", selection: $providerOverride) {
                        Text(words("Follow Global Setting", "跟随全局设置")).tag(AIProvider?.none)
                        ForEach(AIProvider.allCases) { p in
                            Text(p.title).tag(AIProvider?.some(p))
                        }
                    }
                    .labelsHidden()
                    .frame(width: 210)
                }
                if selectedMode == .autoOrganize {
                    HStack {
                        Text(words("Daily Token Budget", "每日 token 上限")).font(.callout)
                        Spacer()
                        Picker("", selection: budgetChoice) {
                            ForEach(knowledgeBudgetOptions(including: [dailyTokenLimit, recommendedBudget],
                                                           recommended: recommendedBudget,
                                                           model: aiRoute?.backgroundModel), id: \.tokens) { option in
                                Text(option.label).tag(option.tokens)
                            }
                        }
                        .labelsHidden()
                        .frame(width: 210)
                    }
                    Toggle(words("Reconcile concepts across sources (only concepts with ≥ 2 sources; included in the estimate)",
                                 "跨资料概念对账（仅 ≥ 2 个来源的概念；已计入预估）"),
                           isOn: $reconcileConcepts)
                        .font(.callout)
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
                    summaryRow(words("Files to index", "待索引文件"), value: "\(preflight.supportedFiles)")
                    if selectedMode == .autoOrganize && estimatedTokens > 0 {
                        summaryRow(words("Est. first organizing pass", "预计首次整理消耗"),
                                   value: knowledgeCostLabel(tokens: estimatedTokens, model: aiRoute?.backgroundModel))
                    }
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

                if preflight.isGitRepository && selectedMode == .autoOrganize {
                    Toggle(words("Add .mdpress/knowledge/ to .gitignore", "将 .mdpress/knowledge/ 加入 .gitignore"),
                           isOn: $addToGitIgnore)
                        .font(.callout)
                        .padding(.top, 4)
                }
            }

            if selectedMode != .searchOnly {
                if let route = aiRoute {
                    Group {
                        if selectedMode == .autoOrganize && route.backgroundModel != route.chat.model {
                            Text(words("Using: \(route.chat.providerTitle) · questions \(route.chat.model) · organizing \(route.backgroundModel)",
                                       "将使用：\(route.chat.providerTitle) · 问答 \(route.chat.model) · 整理 \(route.backgroundModel)"))
                        } else {
                            Text(words("Using: \(route.chat.providerTitle) · \(route.chat.model)",
                                       "将使用：\(route.chat.providerTitle) · \(route.chat.model)"))
                        }
                    }
                    .font(.caption)
                    .foregroundStyle(.secondary)
                } else {
                    Text(words("Passage search works locally. Connect a provider to use this mode’s other features.",
                               "可以先在本机查找段落。使用此模式的其他功能前，请连接服务商。"))
                        .font(.caption)
                        .foregroundStyle(.orange)
                }
            }

            if let issue = controller.issue {
                Label(issue, systemImage: "exclamationmark.circle")
                    .font(.callout)
                    .foregroundStyle(.red)
                    .textSelection(.enabled)
            }

            HStack {
                Spacer()
                Button(words("Cancel", "取消")) {
                    controller.showsSetupSheet = false
                }
                .keyboardShortcut(.cancelAction)
                Button(words("Enable Knowledge Base", "启用知识库")) {
                    controller.enable(
                        mode: selectedMode,
                        providerOverride: providerOverride,
                        dailyTokenLimit: dailyTokenLimit > 0 ? dailyTokenLimit : nil,
                        reconcileConcepts: reconcileConcepts,
                        addToGitIgnore: addToGitIgnore
                    )
                }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 460)
        .onAppear(perform: applyRecommendedBudget)
        .onChange(of: recommendedBudget) { _ in applyRecommendedBudget() }
    }

    /// Until the user picks a budget, follow the recommendation as the estimate comes in.
    private func applyRecommendedBudget() {
        if !choseBudget { dailyTokenLimit = recommendedBudget }
    }

    private func summaryRow(_ label: String, value: String) -> some View {
        HStack {
            Text(label).foregroundStyle(.secondary)
            Spacer()
            Text(value).monospacedDigit().fontWeight(.medium)
        }
    }
}

/// Per-folder knowledge base settings, token usage visibility, and user overrides management (§5.1, §5.6, §7).
struct KnowledgeSettingsSheet: View {
    @ObservedObject var controller: KnowledgeBaseController
    @State private var mode: KnowledgeBaseMode = .ask
    @State private var providerOverride: AIProvider? = nil
    @State private var dailyTokenLimit: Int = 0
    @State private var ocrOnlyOnACPower = true
    @State private var reconcileConcepts = false
    @State private var organizingModel: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(words("Knowledge Base Settings", "知识库设置"))
                .font(.title3.weight(.semibold))

            Form {
                Picker(words("Mode", "模式"), selection: $mode) {
                    ForEach(KnowledgeBaseMode.allCases) { item in
                        Text(item.title).tag(item)
                    }
                }
                Picker(words("AI Provider", "AI 服务商"), selection: $providerOverride) {
                    Text(words("Follow Global Setting", "跟随全局设置")).tag(AIProvider?.none)
                    ForEach(AIProvider.allCases) { p in
                        Text(p.title).tag(AIProvider?.some(p))
                    }
                }
                Picker(words("Daily Token Budget", "每日 token 上限"), selection: $dailyTokenLimit) {
                    ForEach(knowledgeBudgetOptions(including: [dailyTokenLimit],
                                                   model: organizingModel),
                            id: \.tokens) { option in
                        Text(option.label).tag(option.tokens)
                    }
                }
                Toggle(words("Run Vision OCR only on AC power", "仅接通电源时运行本机 OCR"), isOn: $ocrOnlyOnACPower)
                Toggle(words("Cross-source concept reconciliation (≥ 2 sources)",
                             "自动跨资料概念对账（仅 ≥ 2 来源概念，标注取代/冲突/拆分）"),
                       isOn: $reconcileConcepts)
            }
            .formStyle(.grouped)
            .frame(height: 225)

            HStack {
                Text(words("Tokens today: \(formatTokenCount(controller.tokenBudget.tokensUsedToday)) · All-time: \(formatTokenCount(controller.tokenBudget.totalTokensAllTime))",
                           "今日已用：\(formatTokenCount(controller.tokenBudget.tokensUsedToday)) · 累计：\(formatTokenCount(controller.tokenBudget.totalTokensAllTime))"))
                    .font(.caption)
                    .monospacedDigit()
                    .foregroundStyle(.secondary)
                Spacer()
            }

            if !controller.activeOverrides.isEmpty {
                Divider()
                Text(words("Saved Corrections (\(controller.activeOverrides.count))",
                           "已保存的纠错（\(controller.activeOverrides.count)）"))
                    .font(.callout.weight(.medium))
                ScrollView {
                    VStack(spacing: 6) {
                        ForEach(controller.activeOverrides, id: \.id) { item in
                            HStack {
                                Text(item.targetKey)
                                    .font(.caption.weight(.medium))
                                Text(item.action.title + (item.value.map { " → \($0)" } ?? ""))
                                    .font(.caption)
                                    .foregroundStyle(.secondary)
                                Spacer()
                                Button(words("Undo", "撤销")) {
                                    controller.restoreOverride(item)
                                }
                                .controlSize(.mini)
                            }
                            .padding(.horizontal, 8)
                            .padding(.vertical, 4)
                            .background(.quaternary.opacity(0.25), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                        }
                    }
                }
                .frame(maxHeight: 110)
            }

            HStack {
                Spacer()
                Button(words("Cancel", "取消")) {
                    controller.showsSettingsSheet = false
                }
                .keyboardShortcut(.cancelAction)
                Button(words("Save", "保存")) {
                    controller.updateSettings(
                        mode: mode,
                        providerOverride: providerOverride,
                        dailyTokenLimit: dailyTokenLimit > 0 ? dailyTokenLimit : nil,
                        ocrOnlyOnACPower: ocrOnlyOnACPower,
                        reconcileConcepts: reconcileConcepts
                    )
                    controller.showsSettingsSheet = false
                }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 480)
        .onAppear {
            if let rec = controller.record {
                mode = rec.mode
                providerOverride = rec.providerOverride.flatMap(AIProvider.init(rawValue:))
                dailyTokenLimit = rec.dailyTokenLimit ?? 0
                ocrOnlyOnACPower = rec.ocrOnlyOnACPower
                reconcileConcepts = rec.reconcileConcepts
            }
            organizingModel = controller.resolveAIConfiguration(background: true)?.model
        }
    }
}

private func formatTokenCount(_ count: Int) -> String {
    func short(_ value: Double, _ unit: String) -> String {
        let text = String(format: "%.1f", value)
        return (text.hasSuffix(".0") ? String(text.dropLast(2)) : text) + unit
    }
    if count >= 1_000_000 { return short(Double(count) / 1_000_000, "M") }
    if count >= 1_000 { return short(Double(count) / 1_000, "K") }
    return "\(count)"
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
