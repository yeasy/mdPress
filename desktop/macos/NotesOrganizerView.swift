import AppKit
import SwiftUI

@MainActor
struct NotesOrganizerView: View {
    @Binding var lastReceipt: NotesOrganizer.Receipt?
    let didChange: (URL) -> Void
    let mutationState: (Bool) -> Void

    private enum Stage { case select, preview, review, complete }

    private enum Method: CaseIterable, Hashable, Sendable {
        case duplicates, topics

        var title: String {
            switch self {
            case .duplicates: words("Exact Duplicates", "完全重复")
            case .topics: words("Group by Topic with AI", "用 AI 按主题整理")
            }
        }

        var detail: String {
            switch self {
            case .duplicates:
                words("Find identical notes on this Mac.", "在本机找出内容完全相同的笔记。")
            case .topics:
                words("Find exact duplicates locally, then send selected excerpts to your AI provider to draft topic notes.",
                      "在本机找出完全重复的笔记，再将选中的原文摘录发送给 AI 服务，生成主题笔记草稿。")
            }
        }
    }

    private enum Work: Equatable {
        case scanning, preparing, analyzing, applying, undoing

        var message: String {
            switch self {
            case .scanning: words("Reading the folder…", "正在读取文件夹…")
            case .preparing: words("Reading the selected notes…", "正在读取所选笔记…")
            case .analyzing: words("Drafting topic notes…", "正在起草主题笔记…")
            case .applying: words("Creating organized notes…", "正在创建整理后的笔记…")
            case .undoing: words("Undoing note creation…", "正在撤销笔记创建…")
            }
        }

        var changesFiles: Bool { self == .applying || self == .undoing }
    }

    private final class Presentation: ObservableObject {
        @Published var stage: Stage
        @Published var snapshot: FolderProjectSnapshot?
        @Published var candidates: [FolderProjectItem]
        @Published var selectedFiles: Set<String>
        @Published var query = ""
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
        var operation: UUID?
        var task: Task<Void, Never>?

        init(snapshot: FolderProjectSnapshot?, currentFile: String?, hasReceipt: Bool) {
            let files = snapshot.map(NotesOrganizer.candidates) ?? []
            self.snapshot = snapshot
            candidates = files
            selectedFiles = Set(files.lazy.map(\.id).filter { $0 == currentFile })
            stage = hasReceipt ? .complete : .select
        }
    }

    @StateObject private var state: Presentation
    @Environment(\.dismiss) private var dismiss

    init(snapshot: FolderProjectSnapshot?, currentFile: String?, lastReceipt: Binding<NotesOrganizer.Receipt?>,
         didChange: @escaping (URL) -> Void, mutationState: @escaping (Bool) -> Void) {
        _state = StateObject(wrappedValue: Presentation(snapshot: snapshot, currentFile: currentFile,
                                                       hasReceipt: lastReceipt.wrappedValue != nil))
        _lastReceipt = lastReceipt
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
                    if let plan = state.plan { reviewPane(plan) }
                case .complete:
                    if let lastReceipt { resultPane(lastReceipt) }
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
        .onDisappear { if state.work?.changesFiles != true { cancelWork() } }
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
        }
        .padding(.horizontal, 20)
        .padding(.vertical, 15)
    }

    private var subtitle: String {
        switch state.stage {
        case .select: words("Choose Markdown files and an organization method.", "选择 Markdown 文件和整理方式。")
        case .preview: words("Review the excerpts and destination before sending.", "发送前核对原文摘录和接收方。")
        case .review: words("Compare drafts with their sources and choose what to create.", "对照原文审阅草稿，选择要创建的笔记。")
        case .complete: words("Organized notes are saved as new Markdown files.", "整理结果已保存为新的 Markdown 文件。")
        }
    }

    private var selectionPane: some View {
        let files = state.candidates
        let term = state.query.trimmingCharacters(in: .whitespacesAndNewlines)
        let visible = term.isEmpty ? files : files.filter { $0.relativePath.localizedStandardContains(term) }
        let shown = visible.prefix(NotesOrganizer.maximumSelection + 1).map(\.id)
        let combined = state.selectedFiles.union(shown)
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
                            .disabled(!state.selectedFiles.contains(file.id) && state.selectedFiles.count >= NotesOrganizer.maximumSelection)
                        }
                        .listStyle(.inset)
                        .accessibilityLabel(words("Markdown files", "Markdown 文件"))
                    }

                    Divider()
                    HStack(spacing: 10) {
                        Text(words("\(state.selectedFiles.count) selected", "已选 \(state.selectedFiles.count) 份"))
                            .foregroundStyle(.secondary)
                            .monospacedDigit()
                        Spacer(minLength: 0)
                        Button(words("Select Shown", "选中当前列表")) { state.selectedFiles = combined }
                            .disabled(visible.isEmpty || combined.count > NotesOrganizer.maximumSelection || combined == state.selectedFiles)
                        Button(words("Clear", "清除选择")) { state.selectedFiles = [] }
                            .disabled(state.selectedFiles.isEmpty)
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
                Text(state.method.detail).font(.callout).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                Divider()
                Label(words("Results are written to new Markdown files.", "整理结果将写入新的 Markdown 文件。"),
                      systemImage: "doc.badge.plus")
                    .font(.callout)
                    .fixedSize(horizontal: false, vertical: true)
                if files.count > NotesOrganizer.maximumSelection {
                    Text(words("Choose up to \(NotesOrganizer.maximumSelection) files per run. Use the filter to narrow the list.",
                               "每次最多选 \(NotesOrganizer.maximumSelection) 份文件。可用筛选缩小范围。"))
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
                if lastReceipt != nil {
                    Button(words("Last Result", "上次整理结果")) {
                        state.issue = nil
                        state.stage = .complete
                    }
                }
            }
            .padding(20)
            .frame(minWidth: 280, maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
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

    private func reviewPane(_ plan: NotesOrganizer.Plan) -> some View {
        VStack(spacing: 0) {
            if plan.groups.isEmpty {
                emptyPane(state.method == .duplicates ? words("No exact duplicates found", "未发现完全重复的笔记") :
                            words("No groups to review", "没有可审阅的分组"), icon: "doc.on.doc")
            } else if let group = plan.groups.first(where: { $0.id == state.focusedGroup }) ?? plan.groups.first {
                HStack(spacing: 0) {
                    groupList(plan.groups)
                        .frame(width: 218)
                    Divider()
                    HSplitView {
                        VStack(alignment: .leading, spacing: 0) {
                            paneHeader(words("Draft", "草稿"), detail: group.destination)
                                .frame(height: 68, alignment: .top)
                            Divider()
                            noteText(group.markdown)
                        }
                        .frame(minWidth: 215, idealWidth: 325, maxWidth: .infinity, maxHeight: .infinity)
                        sourceBrowser(group.sources, showOriginal: true)
                            .frame(minWidth: 205, idealWidth: 310, maxWidth: .infinity, maxHeight: .infinity)
                    }
                }
            }
            skippedNotes(state.request?.skippedPaths ?? [])
        }
    }

    private func groupList(_ groups: [NotesOrganizer.Group]) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            paneHeader(words("Groups", "分组"), detail: nil)
            Divider()
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 4) {
                    ForEach(groups) { group in
                        let active = group.id == (state.focusedGroup ?? groups.first?.id)
                        HStack(alignment: .top, spacing: 6) {
                            Toggle(isOn: groupSelection(group.id)) { Text(group.title) }
                                .toggleStyle(.checkbox)
                                .labelsHidden()
                                .accessibilityLabel(words("Create \(group.title)", "创建\(group.title)"))
                            Button {
                                state.focusedGroup = group.id
                                state.focusedSource = nil
                            } label: {
                                VStack(alignment: .leading, spacing: 3) {
                                    Text(group.title).fontWeight(active ? .semibold : .regular).lineLimit(2)
                                    Text(group.kind == .duplicate
                                         ? words("\(group.sources.count) duplicates", "\(group.sources.count) 份重复笔记")
                                         : words("\(group.sources.count) sources", "\(group.sources.count) 份原文"))
                                        .font(.caption).foregroundStyle(.secondary)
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

    private func resultPane(_ receipt: NotesOrganizer.Receipt) -> some View {
        let count = receipt.files.count
        let fileLabel = count == 1 ? "file" : "files"
        return VStack(alignment: .leading, spacing: 12) {
            Label(words("Created \(count) Markdown \(fileLabel)", "已创建 \(count) 份 Markdown 文件"),
                  systemImage: "checkmark.circle.fill")
                .font(.headline)
                .foregroundStyle(.tint)
            Text(receipt.root.path).font(.caption).foregroundStyle(.secondary).textSelection(.enabled)
            List(receipt.files, id: \.self) { path in
                Label(path, systemImage: "doc.text").lineLimit(1).truncationMode(.middle).help(path)
            }
            .listStyle(.inset)
            .accessibilityLabel(words("Created files", "已创建的文件"))
            Button(words("Reveal in Finder", "在 Finder 中显示")) {
                NSWorkspace.shared.activateFileViewerSelecting(receipt.files.map { receipt.root.appendingPathComponent($0) })
            }
        }
        .padding(20)
    }

    private var footer: some View {
        HStack(spacing: 9) {
            if let work = state.work {
                ProgressView().controlSize(.small).accessibilityHidden(true)
                Text(work.message).font(.callout).foregroundStyle(.secondary)
                Spacer()
                if !work.changesFiles {
                    Button(words("Cancel", "取消"), action: cancelWork).keyboardShortcut(.cancelAction)
                }
            } else {
                switch state.stage {
                case .select:
                    Button(words("Cancel", "取消")) { dismiss() }.keyboardShortcut(.cancelAction)
                    Spacer()
                    if state.selectedFiles.count < 2 {
                        Text(words("Select at least two notes", "请至少选择两份笔记"))
                            .font(.callout).foregroundStyle(.secondary)
                    }
                    Button(state.method == .duplicates ? words("Find Duplicates", "查找重复") : words("Preview Excerpts", "预览摘录"),
                           action: prepare)
                        .buttonStyle(.borderedProminent)
                        .keyboardShortcut(.defaultAction)
                        .disabled(state.selectedFiles.count < 2)
                case .preview:
                    Button(words("Back", "返回"), action: returnToSelection).keyboardShortcut(.cancelAction)
                    Spacer()
                    Button(words("Send and Analyze", "发送并分析"), action: analyze)
                        .buttonStyle(.borderedProminent)
                        .disabled(state.configuration == nil || state.request?.aiSources.isEmpty != false)
                case .review:
                    Button(words("Back", "返回"), action: returnToSelection).keyboardShortcut(.cancelAction)
                    Spacer()
                    Text(words("\(state.selectedGroups.count) selected", "已选 \(state.selectedGroups.count) 项"))
                        .font(.callout).foregroundStyle(.secondary).monospacedDigit()
                    Button(words("Create Selected Notes", "创建所选笔记"), action: apply)
                        .buttonStyle(.borderedProminent)
                        .disabled(state.selectedGroups.isEmpty)
                case .complete:
                    Button(words("Undo Creation", "撤销创建"), action: undo)
                    Button(words("Organize More", "继续整理"), action: returnToSelection)
                    Spacer()
                    Button(words("Done", "完成")) { dismiss() }
                        .buttonStyle(.borderedProminent)
                        .keyboardShortcut(.defaultAction)
                }
            }
        }
        .padding(.horizontal, 20)
        .padding(.vertical, 12)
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
            return (scanned, NotesOrganizer.candidates(in: scanned))
        } receive: { scanned, files in
            state.snapshot = scanned
            state.candidates = files
            state.selectedFiles = []
            state.query = ""
        }
    }

    private func prepare() {
        guard let snapshot = state.snapshot else { return }
        let selected = state.selectedFiles
        let method = state.method
        run(.preparing) {
            let request = try NotesOrganizer.prepare(in: snapshot, selected: selected)
            let local = method == .duplicates || request.aiSources.count < 2
            return (request, local ? NotesOrganizer.localPlan(request) : nil)
        } receive: { result in
            state.request = result.0
            state.focusedSource = nil
            if let local = result.1 {
                review(local)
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

    private func analyze() {
        guard let request = state.request, let previewed = state.configuration else { return }
        loadConfiguration()
        guard let configuration = state.configuration else { return }
        guard configuration.sameGenerationRoute(as: previewed) else {
            state.issue = words("AI settings changed. Review the updated destination before sending.",
                                "AI 设置已更新。请核对当前接收方后再发送。")
            return
        }
        run(.analyzing) { try await NotesOrganizer.analyze(request, using: configuration) } receive: { review($0) }
    }

    private func review(_ result: NotesOrganizer.Plan) {
        state.plan = result
        state.focusedGroup = result.groups.first?.id
        state.selectedGroups = []
        state.focusedSource = nil
        state.stage = .review
    }

    private func apply() {
        guard let plan = state.plan else { return }
        let selected = state.selectedGroups
        run(.applying) { try NotesOrganizer.apply(plan, selected: selected) } receive: { receipt in
            lastReceipt = receipt
            didChange(receipt.root)
            state.stage = .complete
        }
    }

    private func undo() {
        guard let lastReceipt else { return }
        run(.undoing) { try NotesOrganizer.undo(lastReceipt) } receive: { _ in
            self.lastReceipt = nil
            didChange(lastReceipt.root)
            returnToSelection()
        }
    }

    private func returnToSelection() {
        state.issue = nil
        state.request = nil
        state.plan = nil
        state.stage = .select
    }

    private func run<Result: Sendable>(_ kind: Work, action: @escaping @Sendable () async throws -> Result,
                                       receive: @escaping (Result) -> Void) {
        guard state.work == nil else { return }
        let token = UUID()
        state.operation = token
        state.work = kind
        state.issue = nil
        if kind.changesFiles { mutationState(true) }
        let worker = Task.detached(priority: .userInitiated, operation: action)
        state.task = Task {
            let result = await withTaskCancellationHandler { await worker.result } onCancel: { worker.cancel() }
            guard state.operation == token else { return }
            state.task = nil
            state.operation = nil
            state.work = nil
            if kind.changesFiles { mutationState(false) }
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
        state.task?.cancel()
        state.task = nil
        state.operation = nil
        state.work = nil
    }
}
