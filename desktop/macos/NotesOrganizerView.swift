import AppKit
import SwiftUI

@MainActor
struct NotesOrganizerView: View {
    let didChange: (URL) -> Void
    let mutationState: (Bool) -> Void

    private enum Stage { case select, preview, review, complete, history }
    private typealias Method = NotesOrganizerWorkflow.Method

    private enum BatchDecision {
        case rebuild, skip, discard
        case create(Set<UUID>, skipping: Int)

        var isCreation: Bool {
            if case .create = self { return true }
            return false
        }

        var title: String {
            switch self {
            case .rebuild: words("Rebuild This Batch?", "重新建立这一批次？")
            case .skip: words("Skip This Batch?", "跳过这一批次？")
            case .discard: words("Discard This Workflow?", "放弃本次整理流程？")
            case .create: words("Finish This Batch?", "结束这一批次？")
            }
        }

        var action: String {
            switch self {
            case .rebuild: words("Rebuild Batch", "重新建立批次")
            case .skip: words("Skip Batch", "跳过批次")
            case .discard: words("Discard Workflow", "放弃整理流程")
            case .create: words("Create Notes and Finish Batch", "创建笔记并结束批次")
            }
        }

        var message: String {
            switch self {
            case .rebuild: words("The next preview will use the current source files and clear this batch’s drafts.",
                                 "下一次预览将使用当前原文，并清除本批次的草稿。")
            case .skip: words("Skip this batch and discard its drafts.", "跳过本批次并丢弃其中的草稿。")
            case .discard: words("This discards pending batches and drafts. Created notes are available in History.",
                                 "这会丢弃待处理批次和草稿。已创建的笔记仍可在「整理历史」中查看。")
            case .create(_, let count):
                words("This will create the selected drafts and skip \(count) \(count == 1 ? "other group" : "other groups") in this batch.",
                      "将创建选中的草稿，并跳过本批次中其余 \(count) 个分组。")
            }
        }
    }

    private enum Work: Equatable {
        case scanning, recovering, preparing, grouping, drafting, applying, undoing

        var message: String {
            switch self {
            case .scanning: words("Reading the folder…", "正在读取文件夹…")
            case .recovering: words("Restoring saved progress…", "正在恢复已保存的进度…")
            case .preparing: words("Reading the selected notes…", "正在读取所选笔记…")
            case .grouping: words("Grouping note excerpts…", "正在对笔记摘录分组…")
            case .drafting: words("Drafting selected groups…", "正在起草所选分组…")
            case .applying: words("Creating organized notes…", "正在创建整理后的笔记…")
            case .undoing: words("Undoing note creation…", "正在撤销笔记创建…")
            }
        }

        var changesFiles: Bool { self == .applying || self == .undoing }
        var canCancel: Bool { !changesFiles && self != .recovering }
    }

    private final class Presentation: ObservableObject {
        @Published var stage: Stage = .select
        @Published var snapshot: FolderProjectSnapshot?
        @Published var candidates: [FolderProjectItem]
        @Published var selectedFiles: Set<String>
        @Published var query = ""
        @Published var folderScope = ""
        @Published var journal: NotesOrganizerJournal?
        @Published var workflow: NotesOrganizerWorkflow?
        @Published var history: [NotesOrganizerJournal.Entry] = []
        @Published var focusedEntry: UUID?
        @Published var result: NotesOrganizerJournal.Entry?
        @Published var showsUngrouped = false
        @Published var batchDecision: BatchDecision?
        var historyBack: Stage = .select
        @Published var method: Method = .duplicates
        @Published var request: NotesOrganizer.Request?
        @Published var configuration: AIConfiguration?
        @Published var plan: NotesOrganizer.Plan?
        @Published var selectedGroups: Set<UUID> = []
        @Published var focusedGroup: UUID?
        @Published var focusedSource: String?
        @Published var showsAISettings = false
        @Published var issue: String?
        @Published var work: Work?
        @Published var cancelling = false
        var isVisible = false
        var operation: UUID?
        var task: Task<Void, Never>?

        init(snapshot: FolderProjectSnapshot?, currentFile: String?) {
            let files = snapshot.map(NotesOrganizer.candidates) ?? []
            self.snapshot = snapshot
            candidates = files
            selectedFiles = Set(files.lazy.map(\.id).filter { $0 == currentFile })
        }
    }

    @StateObject private var state: Presentation
    @Environment(\.dismiss) private var dismiss

    init(snapshot: FolderProjectSnapshot?, currentFile: String?,
         didChange: @escaping (URL) -> Void, mutationState: @escaping (Bool) -> Void) {
        _state = StateObject(wrappedValue: Presentation(snapshot: snapshot, currentFile: currentFile))
        self.didChange = didChange
        self.mutationState = mutationState
    }

    var body: some View {
        VStack(spacing: 0) {
            header
            Divider()
            Group {
                switch state.stage {
                case .select: selectionPane
                case .preview:
                    if let request = state.request { previewPane(request) }
                case .review:
                    if let request = state.request, let batch = state.workflow?.checkpoint { reviewPane(request, batch: batch) }
                case .complete:
                    if let result = state.result { resultPane(result) }
                case .history: historyPane
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .disabled(state.work != nil)

            if let issue = state.issue {
                Divider()
                Label(issue, systemImage: "exclamationmark.circle")
                    .font(.callout)
                    .foregroundStyle(.primary)
                    .lineLimit(3)
                    .help(issue)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 20)
                    .padding(.vertical, 10)
            }

            Divider()
            footer
        }
        .frame(width: 884, height: 590)
        .background(Color(nsColor: .windowBackgroundColor))
        .interactiveDismissDisabled(state.work != nil)
        .sheet(isPresented: $state.showsAISettings, onDismiss: loadConfiguration) {
            aiSettingsSheet
        }
        .task { loadJournal() }
        .confirmationDialog(state.batchDecision?.title ?? "", isPresented: Binding(
            get: { state.batchDecision != nil },
            set: { if !$0 { state.batchDecision = nil } }
        ), titleVisibility: .visible, presenting: state.batchDecision) { decision in
            Button(decision.action, role: decision.isCreation ? nil : .destructive) {
                switch decision {
                case .rebuild: prepare(rebuild: true)
                case .skip: skipBatch()
                case .discard: discardWorkflow()
                case .create(let ids, _): apply(selected: ids)
                }
            }
        } message: { Text($0.message) }
        .onAppear { state.isVisible = true }
        .onDisappear {
            state.isVisible = false
            if state.work?.changesFiles != true { cancelWork() }
        }
    }

    private var header: some View {
        HStack(alignment: .center, spacing: 12) {
            Image(systemName: "folder.badge.gearshape")
                .font(.system(size: 18, weight: .medium))
                .foregroundStyle(.tint)
                .frame(width: 42, height: 42)
                .background(.tint.opacity(0.1), in: RoundedRectangle(cornerRadius: 10))
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 4) {
                Text(words("Organize Notes", "整理笔记"))
                    .font(.title2.weight(.semibold))
                    .accessibilityAddTraits(.isHeader)
                Text(subtitle).font(.callout).foregroundStyle(.secondary)
            }
            Spacer()
            if !state.history.isEmpty, state.stage != .history {
                Button {
                    state.historyBack = state.stage
                    state.focusedEntry = state.history.first?.id
                    state.issue = nil
                    state.stage = .history
                } label: {
                    Label(words("History", "整理历史"), systemImage: "clock.arrow.circlepath")
                }
                .disabled(state.work != nil)
            }
        }
        .padding(.horizontal, 20)
        .padding(.vertical, 15)
    }

    private var subtitle: String {
        switch state.stage {
        case .select: words("Choose Markdown files and an organization method.", "选择 Markdown 文件和整理方式。")
        case .preview: words("Review the excerpts and destination before sending.", "发送前核对原文摘录和接收方。")
        case .review: words("Review groups, draft what you need, and choose which notes to create.",
                            "核对分组，按需生成草稿，选择要创建的笔记。")
        case .complete: words("Organized notes are saved as new Markdown files.", "整理结果已保存为新的 Markdown 文件。")
        case .history: words("Review created notes or undo a batch.", "查看已创建的笔记或撤销某个批次。")
        }
    }

    private var selectionPane: some View {
        let files = state.candidates
        let term = state.query.trimmingCharacters(in: .whitespacesAndNewlines)
        let scope = state.folderScope
        let visible = files.filter {
            (scope.isEmpty || $0.relativePath.hasPrefix(scope + "/")) &&
                (term.isEmpty || $0.relativePath.localizedStandardContains(term))
        }
        return HSplitView {
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: 10) {
                    Label(state.snapshot?.root.lastPathComponent ?? words("No Folder", "尚未选择文件夹"), systemImage: "folder")
                        .font(.headline)
                        .lineLimit(1)
                        .truncationMode(.middle)
                        .help(state.snapshot?.root.path ?? "")
                    Spacer(minLength: 0)
                    Button(words("Choose Folder…", "选择文件夹…"), action: chooseFolder)
                }
                .padding(14)
                Divider()
                if files.isEmpty {
                    emptyPane(state.snapshot == nil ? words("Choose a folder to begin", "先选择文件夹") :
                        words("No eligible Markdown notes in this folder", "此文件夹没有可整理的 Markdown 笔记"),
                        icon: "doc.text")
                } else {
                    if let snapshot = state.snapshot, snapshot.items.contains(where: { $0.kind == .folder }) {
                        folderScopePicker(snapshot)
                    }
                    HStack(spacing: 7) {
                        Image(systemName: "magnifyingglass").foregroundStyle(.secondary).accessibilityHidden(true)
                        TextField(words("Filter by path", "按路径筛选"), text: $state.query)
                            .textFieldStyle(.plain)
                    }
                    .padding(7)
                    .background(.quaternary.opacity(0.45), in: RoundedRectangle(cornerRadius: 6))
                    .padding(.horizontal, 12)
                    .padding(.vertical, 9)

                    if visible.isEmpty {
                        emptyPane(words("No matching files", "没有匹配的文件"), icon: "magnifyingglass")
                    } else {
                        List(visible) { file in
                            Toggle(isOn: fileSelection(file.id)) {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(file.name).lineLimit(1)
                                    if file.name != file.relativePath {
                                        Text(file.relativePath).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                                    }
                                }
                                .help(file.relativePath)
                            }
                            .toggleStyle(.checkbox)
                            .disabled(state.workflow != nil)
                        }
                        .listStyle(.inset)
                        .accessibilityLabel(words("Markdown files", "Markdown 文件"))
                    }

                    Divider()
                    HStack(spacing: 10) {
                        Text(state.workflow == nil
                             ? words("\(state.selectedFiles.count) selected", "已选 \(state.selectedFiles.count) 份")
                             : words("\(state.selectedFiles.count) in remaining batches", "待整理 \(state.selectedFiles.count) 份"))
                            .foregroundStyle(.secondary)
                            .monospacedDigit()
                        Spacer(minLength: 0)
                        Button(words("Select Shown", "选中当前列表")) { state.selectedFiles.formUnion(visible.map(\.id)) }
                            .disabled(visible.isEmpty || state.workflow != nil)
                        Button(words("Clear", "清除选择")) { state.selectedFiles = [] }
                            .disabled(state.selectedFiles.isEmpty || state.workflow != nil)
                    }
                    .font(.caption)
                    .controlSize(.small)
                    .padding(12)
                }
            }
            .frame(minWidth: 330, idealWidth: 415, maxWidth: 500, maxHeight: .infinity)
            .background(Color(nsColor: .controlBackgroundColor))

            VStack(alignment: .leading, spacing: 15) {
                Text(words("Organization Method", "整理方式"))
                    .font(.headline)
                    .accessibilityAddTraits(.isHeader)
                Picker(words("Organization Method", "整理方式"), selection: $state.method) {
                    ForEach(Method.allCases, id: \.self) { Text($0.title).tag($0) }
                }
                .pickerStyle(.radioGroup)
                .labelsHidden()
                .disabled(state.workflow != nil)
                Text(state.method.detail).font(.callout).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                Divider()
                Label(words("Results are written to new Markdown files.", "整理结果将写入新的 Markdown 文件。"),
                      systemImage: "doc.badge.plus")
                    .font(.callout)
                    .fixedSize(horizontal: false, vertical: true)
                if state.selectedFiles.count > NotesOrganizer.maximumSelection {
                    Text(words("These notes will be organized in batches of up to \(NotesOrganizer.maximumSelection) files.",
                               "所选笔记会分批整理，每批最多 \(NotesOrganizer.maximumSelection) 份。"))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if state.snapshot?.isPartial == true {
                    Text(words("This folder was only partially scanned. Choose a smaller folder to see more files.",
                               "仅扫描了此文件夹的一部分。可选择范围更小的文件夹查看其余文件。"))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                Spacer()
                if let workflow = state.workflow {
                    Label(batchLabel(workflow), systemImage: "clock")
                        .font(.callout.weight(.semibold))
                    Text(words("This workflow is saved on this Mac.", "此整理进度已保存在这台 Mac。"))
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
            .padding(20)
            .frame(minWidth: 280, maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
    }

    private func folderScopePicker(_ snapshot: FolderProjectSnapshot) -> some View {
        let parent = snapshot.item(at: state.folderScope)
        let folders = (parent?.children ?? snapshot.items).filter { $0.kind == .folder }
        return HStack(spacing: 8) {
            Image(systemName: "folder").foregroundStyle(.secondary).accessibilityHidden(true)
            Menu(state.folderScope.isEmpty ? words("All Subfolders", "全部子目录") : state.folderScope) {
                Button(words("All Subfolders", "全部子目录")) { state.folderScope = "" }
                if let parent {
                    let higher = (parent.relativePath as NSString).deletingLastPathComponent
                    Button(words("Parent Folder", "上级目录")) { state.folderScope = higher }
                }
                ForEach(folders) { folder in
                    Button(folder.name) { state.folderScope = folder.relativePath }
                }
            }
            .menuStyle(.borderlessButton)
            .accessibilityLabel(words("Folder Scope", "文件夹范围"))
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 12)
        .padding(.top, 7)
    }

    private func batchLabel(_ workflow: NotesOrganizerWorkflow) -> String {
        words("Batch \(workflow.index + 1) of \(workflow.batches.count)",
              "第 \(workflow.index + 1) 批，共 \(workflow.batches.count) 批")
    }

    private func previewPane(_ request: NotesOrganizer.Request) -> some View {
        VStack(spacing: 0) {
            HStack(alignment: .top, spacing: 10) {
                Image(systemName: "arrow.up.right.square")
                    .foregroundStyle(.tint)
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 3) {
                    Text(words("AI Provider", "AI 服务")).font(.headline)
                    if let configuration = state.configuration {
                        Text("\(configuration.providerTitle) · \(configuration.model)")
                            .lineLimit(1).truncationMode(.middle)
                        Text(configuration.baseURL.absoluteString)
                            .font(.caption).foregroundStyle(.secondary).textSelection(.enabled)
                            .lineLimit(1).truncationMode(.middle)
                        if let usageURL = configuration.chatGPTUsageURL {
                            Link(words("Manage ChatGPT Usage", "查看 ChatGPT 用量"), destination: usageURL)
                                .font(.caption)
                        } else if configuration.openRouterAccountID != nil {
                            Link(words("OpenRouter Activity", "OpenRouter 用量记录"), destination: OpenRouterSettings.activityURL)
                                .font(.caption)
                        }
                    }
                    Text(words("\(request.aiSources.count) excerpts to send. Exact duplicates are handled on this Mac.",
                               "将发送 \(request.aiSources.count) 份摘录。完全重复的笔记在本机处理。"))
                        .font(.caption).foregroundStyle(.secondary)
                }
                Spacer(minLength: 8)
                Button(words("AI Settings…", "AI 设置…")) { state.showsAISettings = true }
            }
            .padding(16)
            Divider()
            sourceBrowser(request.aiSources, showOriginal: false)
            skippedNotes(request.skippedPaths)
        }
    }

    private var aiSettingsSheet: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(words("AI Settings", "AI 设置"))
                .font(.title2.weight(.semibold))
                .accessibilityAddTraits(.isHeader)
                .padding(.horizontal, 20)
                .padding(.top, 16)
            Form { AISettingsView() }.formStyle(.grouped)
            Divider()
            HStack {
                Spacer()
                Button(words("Done", "完成")) { state.showsAISettings = false }
                    .buttonStyle(.borderedProminent)
                    .keyboardShortcut(.defaultAction)
            }
            .padding(14)
        }
        .frame(width: 560, height: 540)
        .background(Color(nsColor: .windowBackgroundColor))
    }

    private func reviewPane(_ request: NotesOrganizer.Request, batch: NotesOrganizerWorkflow.Batch) -> some View {
        let groups = batch.proposals ?? []
        let grouped = Set(groups.flatMap(\.sourceIDs))
        let ungrouped = request.sources.filter { !grouped.contains($0.id) }
        return VStack(spacing: 0) {
            if groups.contains(where: { !$0.isLocal }) {
                destinationBar
                Divider()
            }
            if groups.isEmpty && ungrouped.isEmpty {
                emptyPane(words("No groups to review", "没有可审阅的分组"), icon: "doc.on.doc")
            } else {
                HStack(spacing: 0) {
                    groupList(groups, ungroupedCount: ungrouped.count, batch: batch)
                        .frame(width: 218)
                    Divider()
                    if !state.showsUngrouped, let group = groups.first(where: { $0.id == state.focusedGroup }) ?? groups.first {
                        groupPreview(group, sources: request.sources(for: group), failure: batch.failures[group.id])
                    } else {
                        ungroupedPane(ungrouped)
                    }
                }
            }
            skippedNotes(request.skippedPaths)
        }
    }

    private var destinationBar: some View {
        HStack(spacing: 10) {
            Label(state.configuration.map { "\($0.providerTitle) · \($0.model)" } ?? words("Choose an AI provider", "选择 AI 服务"),
                  systemImage: "arrow.up.right.square")
                .font(.callout)
                .lineLimit(1)
                .truncationMode(.middle)
                .help(state.configuration?.baseURL.absoluteString ?? "")
            if let configuration = state.configuration {
                Text(configuration.baseURL.absoluteString)
                    .font(.caption).foregroundStyle(.secondary).lineLimit(1).truncationMode(.middle)
            }
            Spacer()
            Button(words("AI Settings…", "AI 设置…")) { state.showsAISettings = true }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 9)
    }

    private func groupPreview(_ group: NotesOrganizer.Proposal, sources: [NotesOrganizer.Source], failure: String?) -> some View {
        let ready = state.plan?.groups.first { $0.id == group.id }
        return HSplitView {
            VStack(alignment: .leading, spacing: 0) {
                paneHeader(words("Draft", "草稿"), detail: ready?.destination)
                    .frame(height: 68, alignment: .top)
                Divider()
                if let ready {
                    noteText(ready.markdown)
                } else {
                    VStack(spacing: 12) {
                        if let failure {
                            Label(failure, systemImage: "exclamationmark.circle")
                                .font(.callout).multilineTextAlignment(.center)
                                .lineLimit(5).help(failure)
                        } else {
                            Text(words("This group is ready to draft.", "此分组可以生成草稿。"))
                                .font(.callout)
                        }
                        Button(failure == nil ? words("Draft This Group", "生成此组草稿") : words("Retry This Group", "重试此组")) {
                            generate([group])
                        }
                        .buttonStyle(.borderedProminent)
                        .disabled(state.configuration == nil)
                    }
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .padding(20)
                }
            }
            .frame(minWidth: 215, idealWidth: 325, maxWidth: .infinity, maxHeight: .infinity)
            if ready != nil {
                sourceBrowser(sources, showOriginal: true)
                    .frame(minWidth: 205, idealWidth: 310, maxWidth: .infinity, maxHeight: .infinity)
            } else {
                VStack(alignment: .leading, spacing: 0) {
                    paneHeader(words("Excerpts to Send", "将发送的原文摘录"), detail: nil)
                    Divider()
                    sourceBrowser(sources, showOriginal: false)
                }
                .frame(minWidth: 205, idealWidth: 310, maxWidth: .infinity, maxHeight: .infinity)
            }
        }
    }

    private func ungroupedPane(_ notes: [NotesOrganizer.Source]) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            paneHeader(words("Ungrouped Notes", "未归类笔记"),
                       detail: words("These files have no suggested group in this batch.", "本批次没有给这些文件分组。"))
            Divider()
            sourceBrowser(notes, showOriginal: true)
        }
    }

    private func groupList(_ groups: [NotesOrganizer.Proposal], ungroupedCount: Int,
                           batch: NotesOrganizerWorkflow.Batch) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            paneHeader(words("Groups", "分组"), detail: state.workflow.map(batchLabel))
            Divider()
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 4) {
                    ForEach(groups) { group in
                        let active = !state.showsUngrouped && group.id == (state.focusedGroup ?? groups.first?.id)
                        HStack(alignment: .top, spacing: 6) {
                            Toggle(isOn: groupSelection(group.id)) { Text(group.title) }
                                .toggleStyle(.checkbox).labelsHidden()
                                .accessibilityLabel(words("Select \(group.title)", "选择\(group.title)"))
                            Button {
                                state.focusedGroup = group.id
                                state.focusedSource = nil
                                state.showsUngrouped = false
                            } label: {
                                VStack(alignment: .leading, spacing: 3) {
                                    Text(group.title).fontWeight(active ? .semibold : .regular).lineLimit(2)
                                    Text(groupSummary(group, batch: batch)).font(.caption).foregroundStyle(.secondary)
                                }
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .accessibilityAddTraits(active ? .isSelected : [])
                        }
                        .padding(7)
                        .background(active ? Color.accentColor.opacity(0.13) : Color.clear,
                                    in: RoundedRectangle(cornerRadius: 6))
                    }
                    if ungroupedCount > 0 {
                        Button {
                            state.showsUngrouped = true
                            state.focusedSource = nil
                        } label: {
                            Label(words("Ungrouped (\(ungroupedCount))", "未归类（\(ungroupedCount)）"), systemImage: "tray")
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(7)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .background(state.showsUngrouped ? Color.accentColor.opacity(0.13) : Color.clear,
                                    in: RoundedRectangle(cornerRadius: 6))
                        .accessibilityAddTraits(state.showsUngrouped ? .isSelected : [])
                    }
                }
                .padding(8)
            }
            Divider()
            HStack {
                Button(words("Select All", "全选")) { state.selectedGroups = Set(groups.map(\.id)) }
                    .disabled(state.selectedGroups.count == groups.count)
                Spacer(minLength: 0)
                Button(words("Clear", "清除选择")) { state.selectedGroups = [] }
                    .disabled(state.selectedGroups.isEmpty)
            }
            .controlSize(.small)
            .padding(10)
        }
        .background(Color(nsColor: .controlBackgroundColor))
    }

    private func groupSummary(_ group: NotesOrganizer.Proposal, batch: NotesOrganizerWorkflow.Batch) -> String {
        let count = group.sourceIDs.count
        if group.isLocal { return words("\(count) exact copies", "\(count) 份完全重复") }
        if batch.drafts[group.id] != nil { return words("\(count) sources · Draft ready", "\(count) 份原文 · 草稿就绪") }
        if batch.failures[group.id] != nil { return words("\(count) sources · Retry", "\(count) 份原文 · 可重试") }
        return words("\(count) sources · Awaiting draft", "\(count) 份原文 · 待起草")
    }

    @ViewBuilder
    private func sourceBrowser(_ sources: [NotesOrganizer.Source], showOriginal: Bool) -> some View {
        if let source = sources.first(where: { $0.id == state.focusedSource }) ?? sources.first {
            VStack(alignment: .leading, spacing: 0) {
                VStack(alignment: .leading, spacing: 6) {
                    if showOriginal {
                        Text(words("Original Notes", "原始笔记"))
                            .font(.headline).accessibilityAddTraits(.isHeader)
                    }
                    HStack {
                        Picker(words("Source", "原文"), selection: Binding(
                            get: { source.id }, set: { state.focusedSource = $0 })) {
                            ForEach(sources) { note in Text(note.path).tag(note.id) }
                        }
                        .labelsHidden()
                        .accessibilityLabel(words("Source file", "原文文件"))
                        if showOriginal, let original = state.snapshot?.fileURL(for: source.path) {
                            Button { NSWorkspace.shared.activateFileViewerSelecting([original]) } label: {
                                Image(systemName: "arrow.up.right.square")
                            }
                            .buttonStyle(.borderless)
                            .accessibilityLabel(words("Reveal Original in Finder", "在 Finder 中显示原文"))
                            .help(words("Reveal Original in Finder", "在 Finder 中显示原文"))
                        }
                    }
                    if !showOriginal, source.isTruncated {
                        Text(words("Excerpt · additional text omitted", "摘录 · 已省略其余原文"))
                            .font(.caption).foregroundStyle(.secondary)
                    }
                }
                .padding(12)
                .frame(height: showOriginal ? 68 : nil, alignment: .top)
                Divider()
                noteText(showOriginal ? source.original : source.excerpt)
                    .id(source.id)
            }
        } else {
            emptyPane(words("No excerpts to send", "没有要发送的摘录"), icon: "doc.text")
        }
    }

    private func noteText(_ markdown: String) -> some View {
        ScrollView {
            Text(verbatim: markdown)
                .font(.system(.body, design: .monospaced))
                .lineSpacing(3)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(14)
        }
        .background(Color(nsColor: .textBackgroundColor))
    }

    private func paneHeader(_ title: String, detail: String?) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title).font(.headline).accessibilityAddTraits(.isHeader)
            if let detail {
                Text(detail).font(.caption.monospaced()).foregroundStyle(.secondary)
                    .lineLimit(1).truncationMode(.middle).help(detail)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(12)
    }

    private func emptyPane(_ title: String, icon: String) -> some View {
        VStack(spacing: 9) {
            Image(systemName: icon).font(.title2).accessibilityHidden(true)
            Text(title).font(.callout)
        }
        .foregroundStyle(.secondary)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .padding(20)
    }

    @ViewBuilder
    private func skippedNotes(_ paths: [String]) -> some View {
        if !paths.isEmpty {
            Divider()
            DisclosureGroup(words("\(paths.count) selected files couldn’t be included", "\(paths.count) 份选中的文件未能纳入")) {
                ScrollView {
                    Text(paths.joined(separator: "\n"))
                        .font(.caption.monospaced())
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .frame(maxHeight: 65)
                .padding(.top, 5)
            }
            .font(.caption)
            .padding(.horizontal, 14)
            .padding(.vertical, 7)
        }
    }

    private func resultPane(_ entry: NotesOrganizerJournal.Entry) -> some View {
        let receipt = entry.receipt
        let count = receipt.files.count
        let fileLabel = count == 1 ? "file" : "files"
        return VStack(alignment: .leading, spacing: 12) {
            Label(entry.undone ? words("Creation Undone", "创建已撤销") :
                  words("Created \(count) Markdown \(fileLabel)", "已创建 \(count) 份 Markdown 文件"),
                  systemImage: entry.undone ? "arrow.uturn.backward.circle" : "checkmark.circle.fill")
                .font(.headline)
                .foregroundStyle(.tint)
            Text(receipt.root.path).font(.caption).foregroundStyle(.secondary).textSelection(.enabled)
            List(receipt.files, id: \.self) { path in
                Label(path, systemImage: "doc.text").lineLimit(1).truncationMode(.middle).help(path)
            }
            .listStyle(.inset)
            .accessibilityLabel(words("Created files", "已创建的文件"))
            omittedList(entry.skippedGroups, label: words("Skipped groups", "跳过的分组"))
            omittedList(entry.ungroupedFiles, label: words("Ungrouped notes", "未归类笔记"))
            Button(words("Reveal in Finder", "在 Finder 中显示")) {
                NSWorkspace.shared.activateFileViewerSelecting(receipt.files.map { receipt.root.appendingPathComponent($0) })
            }
            .disabled(entry.undone)
        }
        .padding(20)
    }

    @ViewBuilder
    private func omittedList(_ items: [String], label: String) -> some View {
        if !items.isEmpty {
            DisclosureGroup("\(label) (\(items.count))") {
                ScrollView {
                    Text(items.joined(separator: "\n")).textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .frame(maxHeight: 60)
            }
            .font(.caption)
        }
    }

    private var focusedHistory: NotesOrganizerJournal.Entry? {
        state.history.first(where: { $0.id == state.focusedEntry }) ?? state.history.first
    }

    private var historyPane: some View {
        HStack(spacing: 0) {
            List(state.history, selection: $state.focusedEntry) { entry in
                VStack(alignment: .leading, spacing: 3) {
                    Text(entry.date.formatted(date: .abbreviated, time: .shortened))
                    Text(entry.undone ? words("Undone", "已撤销") :
                         words("\(entry.receipt.files.count) files", "\(entry.receipt.files.count) 份文件"))
                        .font(.caption).foregroundStyle(.secondary)
                }
                .tag(entry.id)
            }
            .listStyle(.inset)
            .frame(width: 252)
            Divider()
            if let entry = focusedHistory { resultPane(entry) }
        }
    }

    private var footer: some View {
        HStack(spacing: 9) {
            if let work = state.work {
                ProgressView().controlSize(.small).accessibilityHidden(true)
                Text(state.cancelling ? words("Cancelling…", "正在取消…") : work.message)
                    .font(.callout).foregroundStyle(.secondary)
                Spacer()
                if work.canCancel {
                    Button(words("Cancel", "取消"), action: cancelWork)
                        .keyboardShortcut(.cancelAction)
                        .disabled(state.cancelling)
                }
            } else {
                switch state.stage {
                case .select:
                    Button(words("Close", "关闭")) { dismiss() }.keyboardShortcut(.cancelAction)
                    if let workflow = state.workflow {
                        batchMenu(workflow)
                        Spacer()
                        Button(words("Resume Batch", "继续此批次")) { prepare() }
                            .buttonStyle(.borderedProminent).keyboardShortcut(.defaultAction)
                    } else {
                        Spacer()
                        if state.selectedFiles.count < 2 {
                            Text(words("Select at least two notes", "请至少选择两份笔记"))
                                .font(.callout).foregroundStyle(.secondary)
                        }
                        Button(state.method == .duplicates ? words("Find Duplicates", "查找重复") :
                               words("Preview Excerpts", "预览摘录")) { prepare() }
                            .buttonStyle(.borderedProminent).keyboardShortcut(.defaultAction)
                            .disabled(state.selectedFiles.count < 2 || state.journal == nil)
                    }
                case .preview:
                    batchFooterStart
                    Spacer()
                    Button(words("Send and Group", "发送并分组"), action: group)
                        .buttonStyle(.borderedProminent)
                        .disabled(state.configuration == nil || state.request?.aiSources.isEmpty != false)
                case .review:
                    batchFooterStart
                    Spacer()
                    reviewActions
                case .complete:
                    if let result = state.result, !result.undone {
                        Button(words("Undo Creation", "撤销创建")) { undo(result) }
                    }
                    Spacer()
                    Button(words("Done", "完成")) { dismiss() }
                    if state.workflow?.currentFiles != nil {
                        Button(words("Preview Next Batch", "预览下一批次")) { prepare() }
                            .buttonStyle(.borderedProminent).keyboardShortcut(.defaultAction)
                    } else {
                        Button(words("Organize More", "继续整理"), action: returnToSelection)
                            .buttonStyle(.borderedProminent).keyboardShortcut(.defaultAction)
                    }
                case .history:
                    Button(words("Back", "返回")) {
                        state.issue = nil
                        state.stage = state.historyBack
                    }
                    .keyboardShortcut(.cancelAction)
                    Spacer()
                    if let entry = focusedHistory, !entry.undone {
                        Button(words("Undo This Batch", "撤销所选批次")) { undo(entry) }
                    }
                }
            }
        }
        .padding(.horizontal, 20)
        .padding(.vertical, 12)
    }

    @ViewBuilder
    private var batchFooterStart: some View {
        Button(words("Back", "返回"), action: returnToSelection).keyboardShortcut(.cancelAction)
        if let workflow = state.workflow {
            batchMenu(workflow)
            Text(batchLabel(workflow)).font(.caption).foregroundStyle(.secondary)
        }
    }

    private func batchMenu(_ workflow: NotesOrganizerWorkflow) -> some View {
        Menu {
            if workflow.checkpoint != nil {
                Button(words("Rebuild Batch…", "重新建立批次…")) { state.batchDecision = .rebuild }
            }
            Button(words("Skip Batch…", "跳过批次…")) { state.batchDecision = .skip }
            Button(words("Discard Workflow…", "放弃整理流程…")) { state.batchDecision = .discard }
        } label: {
            Image(systemName: "ellipsis.circle")
                .accessibilityLabel(words("Batch Actions", "批次操作"))
        }
        .menuStyle(.borderlessButton)
        .fixedSize()
    }

    @ViewBuilder
    private var reviewActions: some View {
        if let batch = state.workflow?.checkpoint {
            let ready = Set(state.plan?.groups.map(\.id) ?? [])
            let pending = (batch.proposals ?? []).filter { state.selectedGroups.contains($0.id) && !ready.contains($0.id) }
            let selected = state.selectedGroups.intersection(ready)
            if batch.proposals?.contains(where: { !$0.isLocal }) == true {
                Button(words("Draft Selected Groups", "生成所选组草稿")) { generate(pending) }
                    .disabled(pending.isEmpty || state.configuration == nil)
            }
            Button(pending.isEmpty ? words("Create Selected Notes", "创建所选笔记") :
                   words("Create Ready Notes (\(selected.count))", "创建已就绪笔记（\(selected.count)）")) {
                let skipped = (batch.proposals?.count ?? 0) - selected.count
                if skipped > 0 { state.batchDecision = .create(selected, skipping: skipped) }
                else { apply(selected: selected) }
            }
                .buttonStyle(.borderedProminent)
                .disabled(selected.isEmpty)
        }
    }

    private func fileSelection(_ id: String) -> Binding<Bool> {
        Binding(get: { state.selectedFiles.contains(id) }, set: { checked in
            if checked { state.selectedFiles.insert(id) } else { state.selectedFiles.remove(id) }
        })
    }

    private func groupSelection(_ id: UUID) -> Binding<Bool> {
        Binding(get: { state.selectedGroups.contains(id) }, set: { checked in
            if checked {
                state.selectedGroups.insert(id)
                state.focusedGroup = id
                state.focusedSource = nil
                state.showsUngrouped = false
            } else {
                state.selectedGroups.remove(id)
            }
        })
    }

    private func chooseFolder() {
        let panel = NSOpenPanel()
        panel.title = words("Choose a Notes Folder", "选择笔记文件夹")
        panel.prompt = words("Choose", "选择")
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.directoryURL = state.snapshot?.root
        guard panel.runModal() == .OK, let folder = panel.url else { return }
        run(.scanning) {
            let scanned = try FolderProjectSnapshot.scan(in: folder)
            let journal = try NotesOrganizerJournal(root: scanned.root)
            return (scanned, NotesOrganizer.candidates(in: scanned), journal, try journal.load())
        } receive: { scanned, files, journal, progress in
            state.snapshot = scanned
            state.candidates = files
            state.selectedFiles = []
            state.query = ""
            state.folderScope = ""
            load(progress, from: journal)
        }
    }

    private func loadJournal() {
        guard let snapshot = state.snapshot else { return }
        run(.scanning) {
            let journal = try NotesOrganizerJournal(root: snapshot.root)
            return (journal, try journal.load())
        } receive: { journal, progress in
            load(progress, from: journal)
        }
    }

    private func load(_ progress: NotesOrganizerJournal.Progress, from journal: NotesOrganizerJournal) {
        let finished = state.workflow != nil && progress.workflow == nil
        state.journal = journal
        state.workflow = progress.workflow
        state.history = progress.history
        if let workflow = progress.workflow {
            state.method = workflow.method
            state.selectedFiles = Set(workflow.batches.dropFirst(workflow.index).joined())
        } else if finished {
            state.selectedFiles = []
        }
    }

    private func prepare(rebuild: Bool = false) {
        guard let snapshot = state.snapshot, let journal = state.journal else { return }
        guard var workflow = state.workflow else {
            let started = NotesOrganizerWorkflow(files: state.selectedFiles, method: state.method)
            guard state.selectedFiles.count >= 2 else { return }
            run(.preparing) { try journal.save(started) } receive: { saved in
                state.workflow = saved
                prepare()
            }
            return
        }
        if rebuild { workflow.checkpoint = nil }
        let preparing = workflow
        run(.preparing) {
            var workflow = preparing
            let request = try workflow.prepare(in: snapshot)
            if workflow.checkpoint == nil {
                let local = workflow.method == .duplicates || request.aiSources.count < 2
                workflow.checkpoint = NotesOrganizerWorkflow.Batch(
                    revisions: request.revisions, proposals: local ? NotesOrganizer.localProposals(request) : nil)
            }
            return (request, try journal.save(workflow))
        } receive: { request, saved in
            state.workflow = saved
            state.request = request
            state.focusedSource = nil
            if let batch = saved.checkpoint, batch.proposals != nil {
                review(request, batch: batch)
            } else {
                state.stage = .preview
                loadConfiguration()
            }
        }
    }

    private func loadConfiguration() {
        state.issue = nil
        do { state.configuration = try AIConfiguration.configured() }
        catch {
            state.configuration = nil
            state.issue = error.localizedDescription
        }
    }

    private func reviewedConfiguration() -> AIConfiguration? {
        guard let previewed = state.configuration else { return nil }
        loadConfiguration()
        guard let configuration = state.configuration else { return nil }
        guard configuration.sameGenerationRoute(as: previewed) else {
            state.issue = words("AI settings changed. Review the updated destination before sending.",
                                "AI 设置已更新。请核对当前接收方后再发送。")
            return nil
        }
        return configuration
    }

    private func group() {
        guard let request = state.request, let journal = state.journal, let workflow = state.workflow,
              let configuration = reviewedConfiguration() else { return }
        run(.grouping) {
            let proposals = try await NotesOrganizer.group(request, generate: NotesOrganizer.generator(using: configuration))
            var grouped = workflow
            grouped.checkpoint?.proposals = proposals
            return try journal.save(grouped)
        } receive: { saved in
            state.workflow = saved
            if let batch = saved.checkpoint { review(request, batch: batch) }
        }
    }

    private func review(_ request: NotesOrganizer.Request, batch: NotesOrganizerWorkflow.Batch) {
        let proposals = batch.proposals ?? []
        state.plan = NotesOrganizer.makePlan(request, proposals: proposals, drafts: batch.drafts)
        state.focusedGroup = proposals.first?.id
        state.selectedGroups = []
        state.focusedSource = nil
        state.showsUngrouped = proposals.isEmpty
        state.stage = .review
        if proposals.contains(where: { !$0.isLocal }) { loadConfiguration() }
    }

    private func generate(_ selected: [NotesOrganizer.Proposal]) {
        guard !selected.isEmpty, let request = state.request, let journal = state.journal,
              var workflow = state.workflow, let configuration = reviewedConfiguration(),
              let token = begin(.drafting) else { return }
        let generator = NotesOrganizer.generator(using: configuration)
        state.task = Task {
            defer {
                finish(.drafting, token: token)
                if Task.isCancelled { reconcileCancelledWork() }
            }
            for start in stride(from: 0, to: selected.count, by: 3) {
                guard !Task.isCancelled else { return }
                let proposals = selected[start..<min(start + 3, selected.count)]
                await withTaskGroup(of: (UUID, Result<String, Error>).self) { tasks in
                    for proposal in proposals {
                        tasks.addTask {
                            do {
                                let markdown = try await NotesOrganizer.generateDraft(for: proposal, in: request, generate: generator)
                                return (proposal.id, .success(markdown))
                            } catch {
                                return (proposal.id, .failure(error))
                            }
                        }
                    }
                    for await (id, outcome) in tasks {
                        guard state.operation == token, !Task.isCancelled else { return }
                        switch outcome {
                        case .success(let draft):
                            workflow.checkpoint?.drafts[id] = draft
                            workflow.checkpoint?.failures.removeValue(forKey: id)
                        case .failure(let error):
                            workflow.checkpoint?.failures[id] = error.localizedDescription
                        }
                        do {
                            let checkpoint = workflow
                            workflow = try await Task.detached { try journal.save(checkpoint) }.value
                        } catch {
                            tasks.cancelAll()
                            if state.operation == token { state.issue = error.localizedDescription }
                            return
                        }
                        guard state.operation == token else { return }
                        state.workflow = workflow
                        if let batch = workflow.checkpoint {
                            state.plan = NotesOrganizer.makePlan(request, proposals: batch.proposals ?? [], drafts: batch.drafts)
                        }
                    }
                }
                guard state.issue == nil else { return }
            }
        }
    }

    private func apply(selected: Set<UUID>) {
        guard let plan = state.plan, let request = state.request, let workflow = state.workflow,
              let journal = state.journal else { return }
        let groupedIDs = Set((workflow.checkpoint?.proposals ?? []).flatMap(\.sourceIDs))
        let ungrouped = request.sources.filter { !groupedIDs.contains($0.id) }.map(\.path)
        run(.applying) {
            let entry = try journal.apply(plan, selected: selected, workflow: workflow, ungroupedFiles: ungrouped)
            return (entry, try journal.load())
        } receive: { entry, progress in
            load(progress, from: journal)
            state.result = entry
            didChange(entry.receipt.root)
            state.stage = .complete
            state.request = nil
            state.plan = nil
        }
    }

    private func undo(_ entry: NotesOrganizerJournal.Entry) {
        guard let journal = state.journal else { return }
        run(.undoing) { try journal.undo(entry) } receive: { updated in
            if let row = state.history.firstIndex(where: { $0.id == updated.id }) { state.history[row] = updated }
            if state.result?.id == updated.id { state.result = updated }
            didChange(updated.receipt.root)
        }
    }

    private func skipBatch() {
        guard var workflow = state.workflow, let journal = state.journal else { return }
        workflow.advance()
        let next = workflow
        run(.preparing) { try journal.save(next) } receive: { saved in
            state.workflow = saved.currentFiles == nil ? nil : saved
            state.selectedFiles = Set(saved.batches.dropFirst(saved.index).joined())
            returnToSelection()
        }
    }

    private func discardWorkflow() {
        guard let workflow = state.workflow, let journal = state.journal else { return }
        run(.preparing) { try journal.discard(workflow) } receive: { _ in
            state.workflow = nil
            returnToSelection()
        }
    }

    private func returnToSelection() {
        state.issue = nil
        state.request = nil
        state.plan = nil
        state.stage = .select
    }

    private func begin(_ kind: Work) -> UUID? {
        guard state.work == nil else { return nil }
        let token = UUID()
        state.operation = token
        state.work = kind
        state.cancelling = false
        state.issue = nil
        if kind.changesFiles { mutationState(true) }
        return token
    }

    private func finish(_ kind: Work, token: UUID) {
        guard state.operation == token else { return }
        state.task = nil
        state.operation = nil
        state.work = nil
        state.cancelling = false
        if kind.changesFiles { mutationState(false) }
    }

    private func run<Result: Sendable>(_ kind: Work, action: @escaping @Sendable () async throws -> Result,
                                       receive: @escaping (Result) -> Void) {
        guard let token = begin(kind) else { return }
        let worker = Task.detached(priority: .userInitiated, operation: action)
        state.task = Task {
            let result = await withTaskCancellationHandler { await worker.result } onCancel: { worker.cancel() }
            guard state.operation == token else { return }
            finish(kind, token: token)
            if Task.isCancelled {
                if kind != .scanning { reconcileCancelledWork() }
                return
            }
            switch result {
            case .success(let value): receive(value)
            case .failure(let error):
                if kind.changesFiles, let code = (error as? POSIXError)?.code,
                   [.EACCES, .EPERM, .EROFS].contains(code) {
                    state.issue = words("The folder is read-only or doesn’t allow writing. Check its permissions and try again.",
                                        "此文件夹为只读或当前账户没有写入权限。请检查权限后重试。")
                } else if !(error is CancellationError) {
                    state.issue = error.localizedDescription
                }
            }
        }
    }

    private func cancelWork() {
        guard let work = state.work, work.canCancel, !state.cancelling else { return }
        state.cancelling = true
        state.task?.cancel()
    }

    private func reconcileCancelledWork() {
        guard state.isVisible, let journal = state.journal else { return }
        run(.recovering) { try journal.load() } receive: { progress in
            let previous = state.workflow
            load(progress, from: journal)
            if let request = state.request, let workflow = progress.workflow,
               workflow.id == previous?.id, workflow.index == previous?.index,
               let batch = workflow.checkpoint, batch.revisions == request.revisions {
                if let proposals = batch.proposals {
                    if state.stage == .preview { review(request, batch: batch) }
                    else if state.stage == .review {
                        state.plan = NotesOrganizer.makePlan(request, proposals: proposals, drafts: batch.drafts)
                    }
                } else if state.stage == .review {
                    state.stage = .preview
                    loadConfiguration()
                }
            } else if state.stage != .complete {
                returnToSelection()
            }
        }
    }
}


private extension NotesOrganizerWorkflow.Method {
    var title: String {
        switch self {
        case .duplicates: words("Exact Duplicates", "完全重复")
        case .topics: words("Group by Topic with AI", "用 AI 按主题整理")
        }
    }

    var detail: String {
        switch self {
        case .duplicates: words("Find identical files in each batch on this Mac.", "在本机查找每个批次中内容完全相同的文件。")
        case .topics:
            words("Review excerpts and proposed groups in each batch. Generate drafts for the groups you choose.",
                  "逐批核对原文摘录和建议分组，再为所选分组生成草稿。")
        }
    }
}
