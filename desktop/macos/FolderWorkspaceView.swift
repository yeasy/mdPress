import AppKit
import SwiftUI

struct FolderWorkspaceView: View {
    @ObservedObject var folder: FolderSession
    let createManuscript: () -> Void
    @ObservedObject private var editorActions: MarkdownEditorActions
    @ObservedObject private var liveActions: LiveMarkdownEditorActions
    @StateObject private var polishing = Polishing()
    @StateObject private var nativeOutline = NativeMarkdownOutlineActions()
    @StateObject private var outlineSession = OutlineSession()
    @SceneStorage("showsMarkdownOutline") private var prefersOutlineOpen = true
    @SceneStorage("pinsMarkdownOutline") private var pinsOutline = false
    @SceneStorage("markdownOutlinePosition") private var outlinePosition = 0.0

    init(folder: FolderSession, createManuscript: @escaping () -> Void) {
        self.folder = folder
        self.createManuscript = createManuscript
        self.editorActions = folder.sourceActions
        self.liveActions = folder.liveActions
    }

    private final class Polishing: ObservableObject {
        @Published var request: MarkdownPolishRequest?
        @Published var issue: String?
    }

    private final class OutlineSession: ObservableObject {
        @Published var dismissedAfterJump = false
        @Published var showsCompactOutline = false
    }

    var body: some View {
        GeometryReader { workspace in
            let gutter = MarkdownOutlinePlacement.gutter(for: workspace.size.width)
            workspaceContent(outlineVisibility: outlineVisibility(inGutter: gutter > 0), gutter: gutter)
                .onChange(of: gutter) { _ in outlineSession.showsCompactOutline = false }
        }
        .onChange(of: folder.selected?.id) { _ in
            outlineSession.dismissedAfterJump = false
            outlineSession.showsCompactOutline = false
        }
        .sheet(item: $folder.diskComparison) { versions in
            compareVersions(versions)
        }
        .sheet(item: $polishing.request) { request in
            MarkdownPolishView(request: request) { suggestion in
                guard folder.selected?.relativePath == request.file,
                      let draft = folder.markdownDraft, request.selection.matches(editorText(draft)) else { return false }
                if folder.usesNativeMarkdownEditor { return editorActions.replace(request.selection, with: suggestion) }
                return await liveActions.replace(request.selection, with: suggestion)
            }
        }
        .alert(words("Can’t Polish Selection", "无法润色选中文本"), isPresented: Binding(
            get: { polishing.issue != nil }, set: { if !$0 { polishing.issue = nil } })) {
            Button(words("OK", "好"), role: .cancel) {}
        } message: {
            Text(polishing.issue ?? "")
        }
    }

    private func workspaceContent(outlineVisibility: Binding<Bool>, gutter: CGFloat) -> some View {
        VStack(spacing: 0) {
            if !folder.openChapters.isEmpty || folder.selected?.kind == .markdown {
                documentBar(outlineVisibility: outlineVisibility)
                Divider()
            }
            if let issue = folder.markdownEditorIssue {
                VStack(alignment: .leading, spacing: 7) {
                    Label(issue, systemImage: folder.hasDiskConflict ? "exclamationmark.circle" : "info.circle")
                        .fixedSize(horizontal: false, vertical: true)
                    if folder.hasActiveChanges {
                        HStack {
                            if folder.hasDiskConflict {
                                Button(words("Compare Versions…", "比较两个版本…"), action: folder.compareDiskChanges)
                            }
                            Button(words("Save Draft as a Copy…", "另存草稿副本…"), action: folder.saveDraftCopy)
                        }
                        .controlSize(.small)
                    }
                }
                .font(.callout)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 14)
                .padding(.vertical, 8)
                .background(.quaternary.opacity(0.35))
                Divider()
            }
            Group {
                if let draft = folder.markdownDraft, let file = folder.selected?.relativePath {
                    markdownEditor(draft, file: file).id(file)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                        // Keep the editor's width independent of outline visibility and heading updates.
                        .padding(.trailing, gutter)
                        .background(Color(nsColor: .textBackgroundColor))
                } else {
                    content
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .overlay {
                if outlineVisibility.wrappedValue, folder.markdownDraft != nil,
                   let outline = navigableOutline {
                    MarkdownOutlineView(outline: outline, inGutter: gutter > 0,
                                        isPinned: $pinsOutline, position: $outlinePosition) { heading in
                        guard jumpToHeading(heading) else { return }
                        if gutter == 0 { outlineSession.showsCompactOutline = false }
                        else if !pinsOutline { outlineSession.dismissedAfterJump = true }
                    }
                    .disabled(folder.isComposingMarkdown)
                }
            }
        }
    }

    private func documentBar(outlineVisibility: Binding<Bool>) -> some View {
        ViewThatFits(in: .horizontal) {
            documentBarContent(compact: false, outlineVisibility: outlineVisibility)
            documentBarContent(compact: true, outlineVisibility: outlineVisibility)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 5)
        .background(Color(nsColor: .windowBackgroundColor))
    }

    private func documentBarContent(compact: Bool, outlineVisibility: Binding<Bool>) -> some View {
        HStack(spacing: 10) {
            if !folder.openChapters.isEmpty {
                if compact { chapterMenu }
                else { chapterTabs.frame(minWidth: 130) }
            }
            if let file = folder.selected, file.kind == .markdown,
               !folder.openChapters.contains(where: { $0.id == file.id }) {
                Text(file.name)
                    .font(.callout.weight(.semibold))
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .help(file.relativePath)
            }
            Spacer(minLength: 0)
            if folder.markdownDraft != nil {
                if compact { compactEditorControls(outlineVisibility: outlineVisibility).fixedSize() }
                else { editorControls(outlineVisibility: outlineVisibility).fixedSize() }
            }
        }
    }

    private var chapterMenu: some View {
        let active = folder.openChapters.first { $0.id == folder.selected?.id }
        return Menu {
            ForEach(folder.openChapters) { chapter in
                Button {
                    folder.openFile(chapter, editing: true)
                } label: {
                    if chapter.id == active?.id { Label(tabName(chapter), systemImage: "checkmark") }
                    else { Text(tabName(chapter)) }
                }
            }
            if let active {
                Divider()
                Button(words("Close Current Chapter", "关闭当前章节")) {
                    Task { await folder.closeChapter(active) }
                }
            }
        } label: {
            Text(active.map(tabName) ?? words("Open Chapters", "已打开章节"))
                .lineLimit(1)
                .truncationMode(.middle)
        }
        .controlSize(.small)
        .help(active?.relativePath ?? words("Switch open chapters", "切换已打开的章节"))
        .disabled(folder.isComposingMarkdown)
    }

    private var chapterTabs: some View {
        ScrollViewReader { proxy in
            ScrollView(.horizontal) {
                HStack(spacing: 5) {
                    ForEach(folder.openChapters) { chapter in
                        let selected = folder.selected?.id == chapter.id
                        let dirty = folder.isChapterDirty(chapter.id)
                        HStack(spacing: 4) {
                            Button { folder.openFile(chapter, editing: true) } label: {
                                HStack(spacing: 5) {
                                    if dirty { Image(systemName: "circle.fill").font(.system(size: 5)) }
                                    Text(tabName(chapter)).lineLimit(1).truncationMode(.middle)
                                }
                                .font(.callout.weight(selected ? .semibold : .regular))
                                .foregroundStyle(selected ? .primary : .secondary)
                                .padding(.vertical, 5)
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .accessibilityAddTraits(selected ? .isSelected : [])
                            .accessibilityValue(dirty ? words("Unsaved", "未保存") : "")
                            Button { Task { await folder.closeChapter(chapter) } } label: {
                                Image(systemName: "xmark").font(.system(size: 9, weight: .semibold))
                                    .padding(4).contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .foregroundStyle(.secondary)
                            .accessibilityLabel(words("Close \(chapter.name)", "关闭 \(chapter.name)"))
                        }
                        .padding(.horizontal, 7)
                        .background(selected ? Color.accentColor.opacity(0.14) : Color.clear, in: RoundedRectangle(cornerRadius: 5))
                        .help(chapter.relativePath)
                        .id(chapter.id)
                    }
                }
                .padding(.vertical, 3)
            }
            .accessibilityLabel(words("Open chapters", "已打开章节"))
            .onChange(of: folder.selected?.id) { id in
                if let id { proxy.scrollTo(id, anchor: .center) }
            }
        }
        .disabled(folder.isComposingMarkdown)
    }

    private func tabName(_ chapter: FolderProjectItem) -> String {
        let repeated = folder.openChapters.contains { $0.id != chapter.id && $0.name == chapter.name }
        return repeated ? chapter.relativePath : chapter.name
    }

    private func compareVersions(_ versions: FolderSession.DiskComparison) -> some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(words("Compare \(versions.file)", "比较 \(versions.file)"))
                .font(.headline).accessibilityAddTraits(.isHeader)
            HStack(alignment: .top, spacing: 14) {
                versionPane(words("Your Draft", "你的草稿"), text: versions.draft)
                versionPane(words("File on Disk", "磁盘上的文件"), text: versions.disk)
            }
            HStack {
                Button(words("Save Draft as a Copy…", "另存草稿副本…")) {
                    folder.diskComparison = nil
                    Task { folder.saveDraftCopy() }
                }
                Spacer()
                Button(words("Done", "完成")) { folder.diskComparison = nil }
                    .keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 664, height: 440)
    }

    private func versionPane(_ title: String, text: String?) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(title).font(.subheadline.weight(.semibold)).accessibilityAddTraits(.isHeader)
            ScrollView {
                Text(text ?? words("This version could not be read.", "无法读取此版本。"))
                    .font(.system(.body, design: .monospaced))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(8)
            }
            .background(.quaternary, in: RoundedRectangle(cornerRadius: 6))
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }

    @ViewBuilder
    private func markdownEditor(_ draft: MarkdownDraft, file: String) -> some View {
        if folder.usesNativeMarkdownEditor {
            MarkdownSourceEditor(text: draft.text, search: folder.searchRequest, caret: folder.filePosition?.editorCaret,
                                 actions: editorActions, outlineActions: nativeOutline, outlineDocumentID: file,
                                 onChange: { value in
                                     withActiveEditor(file) { folder.updateMarkdown(value) }
                                 }, onCompositionChange: { value in
                                     withActiveEditor(file) { folder.setMarkdownComposition(value) }
                                 },
                                 onCaret: { folder.rememberCaret($0, for: file) }, polish: polishSelection)
        } else {
            LiveMarkdownEditor(text: draft.liveText, sourceMode: folder.showsMarkdownSource, search: folder.searchRequest,
                               initialScroll: folder.filePosition?.liveScroll ?? folder.filePosition?.markdown?.fraction,
                               initialCaret: folder.filePosition?.editorCaret,
                               actions: liveActions, outlineDocumentID: file, onChange: { value in
                                   withActiveEditor(file) { folder.updateLiveMarkdown(value) }
                               }, onSave: { withActiveEditor(file) { folder.saveMarkdown() } },
                               onLink: { value in withActiveEditor(file) { folder.openLiveLink(value) } },
                               onScroll: { folder.rememberLiveScroll($0, for: file) },
                               onCaret: { folder.rememberCaret($0, for: file) },
                               onCompositionChange: { value in withActiveEditor(file) { folder.setMarkdownComposition(value) } },
                               resolveImage: { folder.selected?.id == file ? folder.resolveLiveImage($0) : nil },
                               onLoadError: { withActiveEditor(file) { folder.fallBackToMarkdownSource() } })
        }
    }

    private func withActiveEditor(_ file: String, _ work: () -> Void) {
        guard folder.selected?.id == file, folder.markdownDraft != nil else { return }
        work()
    }

    private func editorText(_ draft: MarkdownDraft) -> String {
        folder.usesNativeMarkdownEditor ? draft.text : draft.liveText
    }

    private var hasSelection: Bool {
        folder.usesNativeMarkdownEditor ? editorActions.hasSelection : liveActions.hasSelection
    }

    private var currentOutline: MarkdownOutline? {
        let outline = folder.usesNativeMarkdownEditor ? nativeOutline.outline : liveActions.outline
        return outline?.documentID == folder.selected?.id ? outline : nil
    }

    private var navigableOutline: MarkdownOutline? {
        guard let outline = currentOutline,
              outline.headings.count > 1 || outline.headings.contains(where: { $0.level > 1 }) else { return nil }
        return outline
    }

    private func jumpToHeading(_ heading: MarkdownOutline.Heading) -> Bool {
        guard !folder.isComposingMarkdown, currentOutline?.headings.contains(heading) == true else { return false }
        if folder.usesNativeMarkdownEditor { nativeOutline.jump(to: heading) }
        else { liveActions.jump(to: heading) }
        return true
    }

    private func editorControls(outlineVisibility: Binding<Bool>) -> some View {
        HStack(spacing: 8) {
            Button { folder.findInMarkdown(.showFindInterface) } label: {
                Label(words("Find in Document…", "在文稿中查找…"), systemImage: "magnifyingglass").labelStyle(.iconOnly)
            }
            .help(words("Find in Document (⌘F)", "在文稿中查找（⌘F）"))
            .disabled(folder.isComposingMarkdown)
            Button(action: polishSelection) {
                Label(words("Polish Selection with AI…", "AI 润色选中文本…"), systemImage: "sparkles").labelStyle(.iconOnly)
            }
            .help(hasSelection ? words("Polish the selected text with AI", "用 AI 润色选中文本")
                  : words("Select text to polish with AI", "选择要用 AI 润色的文本"))
            .disabled(!hasSelection)
            if navigableOutline != nil { outlineToggle(outlineVisibility) }

            Button(action: toggleEditingMode) {
                Label(editingModeAction, systemImage: folder.showsMarkdownSource ? "doc.richtext" : "chevron.left.forwardslash.chevron.right")
                    .labelStyle(.iconOnly)
            }
            .help(editingModeAction + " (⌘E)")
            .disabled(folder.isComposingMarkdown)
            saveStatus
        }
        .controlSize(.small)
    }

    private func compactEditorControls(outlineVisibility: Binding<Bool>) -> some View {
        HStack(spacing: 8) {
            if navigableOutline != nil { outlineToggle(outlineVisibility) }
            Menu {
                Button(editingModeAction, action: toggleEditingMode)
                Divider()
                Button(words("Find in Document…", "在文稿中查找…")) { folder.findInMarkdown(.showFindInterface) }
                Button(words("Polish Selection with AI…", "AI 润色选中文本…"), action: polishSelection)
                    .disabled(!hasSelection)
            } label: {
                Text(folder.showsMarkdownSource ? words("Source", "源码") : words("Live Edit", "实时编辑"))
            }
            .accessibilityHint(words("Change editing mode or choose a document action", "切换编辑模式或打开文稿操作"))
            .disabled(folder.isComposingMarkdown)
            saveStatus.labelStyle(.iconOnly)
        }
        .controlSize(.small)
    }

    private var editingModeAction: String {
        if !folder.showsMarkdownSource { return words("Show Markdown Source", "显示 Markdown 源码") }
        return folder.usesNativeMarkdownEditor ? words("Open Preview", "打开预览") : words("Open Live Editor", "打开实时编辑")
    }

    private func toggleEditingMode() {
        if folder.showsMarkdownSource { folder.showMarkdownPreview() }
        else { folder.beginEditingMarkdown() }
    }

    private func outlineVisibility(inGutter: Bool) -> Binding<Bool> {
        guard inGutter else { return $outlineSession.showsCompactOutline }
        return Binding(get: { prefersOutlineOpen && !outlineSession.dismissedAfterJump }, set: { isOpen in
            prefersOutlineOpen = isOpen
            outlineSession.dismissedAfterJump = false
        })
    }

    private func outlineToggle(_ visibility: Binding<Bool>) -> some View {
        Toggle(isOn: visibility) {
            Label(words("Document Outline", "文稿大纲"), systemImage: "list.bullet.indent").labelStyle(.iconOnly)
        }
        .toggleStyle(.button)
        .help(visibility.wrappedValue ? words("Hide document outline", "隐藏文稿大纲") : words("Show document outline", "显示文稿大纲"))
    }

    private var saveStatus: some View {
        let needsAttention = folder.hasActiveChanges && (folder.hasDiskConflict || folder.markdownEditorIssue != nil)
        let title: String
        let icon: String
        if needsAttention {
            title = words("Draft Unsaved", "草稿未写入")
            icon = "exclamationmark.circle"
        } else if folder.isComposingMarkdown {
            title = words("Editing", "正在输入")
            icon = "pencil"
        } else if folder.hasActiveChanges {
            title = folder.autosaveEnabled ? words("Autosave Pending", "等待自动保存") : words("Unsaved", "未保存")
            icon = folder.autosaveEnabled ? "clock" : "circle.dashed"
        } else {
            title = words("Saved", "已保存")
            icon = "checkmark.circle"
        }
        let label = Label(title, systemImage: icon)
        return Group {
            if folder.hasActiveChanges || folder.isComposingMarkdown { label }
            else { label.labelStyle(.iconOnly) }
        }
            .font(.caption)
            .foregroundStyle(needsAttention ? Color.orange : Color.secondary)
            .lineLimit(1)
            .help(title + " · " + (folder.autosaveEnabled
                  ? words("Autosave is on. Save immediately with ⌘S.", "自动保存已开启。立即保存请按 ⌘S。")
                  : words("Autosave is off. Save with ⌘S.", "自动保存已关闭。按 ⌘S 保存。")))
    }

    private func polishSelection() {
        let selection = folder.usesNativeMarkdownEditor ? editorActions.selection() : liveActions.selection()
        guard polishing.request == nil, let file = folder.selected?.relativePath, let draft = folder.markdownDraft,
              let selection, selection.matches(editorText(draft)) else { return }
        guard selection.isWithinLimit else {
            polishing.issue = words("Select a shorter passage of up to \(MarkdownPolishSelection.characterLimit) characters.",
                                    "请选择更短的段落，最多 \(MarkdownPolishSelection.characterLimit) 个字符。")
            return
        }
        do {
            let configuration = try AIConfiguration.configured()
            polishing.request = MarkdownPolishRequest(file: file, selection: selection, configuration: configuration)
        } catch {
            polishing.issue = error.localizedDescription
        }
    }

    @ViewBuilder
    private var content: some View {
        switch folder.document {
        case .none:
            if folder.isOpeningBook {
                ProgressView(words("Preparing the chapter outline…", "正在打开图书目录…"))
            } else if folder.snapshot == nil {
                if let issue = folder.issue {
                    message(words("Couldn’t open this folder", "无法打开文件夹"), icon: "exclamationmark.circle", detail: issue)
                } else {
                    ProgressView(words("Opening folder…", "正在打开文件夹…"))
                }
            } else if folder.snapshot?.files.isEmpty == true {
                VStack(spacing: 12) {
                    message(words("No files to show", "暂无文件"), icon: "folder",
                            detail: words("Create a manuscript here, or add files in Finder and reopen the folder.",
                                          "可在这里创建书稿，也可以在访达中添加文件后重新打开。"))
                    Button(words("New Blank Manuscript…", "新建空白书稿…"), action: createManuscript)
                }
            } else {
                message(words("Choose a file", "选择一个文件"), icon: "doc.text",
                        detail: words("Select a file in the sidebar. You can edit Markdown in Live Preview.",
                                      "从侧栏选中文件。Markdown 可以在实时预览中直接编辑。"))
            }
        case .loading:
            ProgressView(words("Opening the file…", "正在打开文件…"))
        case .unavailable:
            if folder.markdownEditorIssue != nil {
                Button(action: folder.showMarkdownPreview) {
                    Label(words("Open Preview", "打开预览"), systemImage: "eye")
                }
            } else {
                message(words("Couldn’t open this file", "无法打开此文件"), icon: "doc.badge.ellipsis",
                        detail: words("Choose it again to retry, or open another file.", "可再次选择这个文件重试，也可以打开其他文件。"))
            }
        case .markdown(let directory):
            LocalBookReader(directory: directory, actions: folder.reader,
                            position: folder.markdownDestination ?? folder.filePosition?.markdown,
                            searchRequest: folder.searchRequest,
                            onProjectLink: folder.openLink,
                            onEdit: folder.editRenderedMarkdown,
                            onPositionChange: { folder.remember($0, in: directory) })
                .id(directory)
        case .text(let text):
            if let file = folder.selected?.relativePath {
                VStack(spacing: 0) {
                    if folder.selected?.kind == .table {
                        HStack {
                            Text(file).font(.headline).lineLimit(1).truncationMode(.middle)
                            Spacer()
                            Button(words("Open in Default App", "用默认应用打开"), action: folder.openInDefaultApp)
                        }
                        .padding(10)
                        Divider()
                    }
                    FolderTextReader(text: text, position: folder.filePosition?.text, searchRequest: folder.searchRequest,
                                     onPositionChange: { folder.rememberText($0, for: file) })
                        .id(file)
                }
            }
        case .pdf(let url):
            if let file = folder.selected?.relativePath {
                FolderPDFReadingView(url: url, position: folder.filePosition?.pdf, search: folder.pdfSearch,
                                     onPositionChange: { folder.rememberPDF($0, for: file) })
                    .id(file)
            }
        case .external:
            VStack(spacing: 12) {
                message(folder.selected?.name ?? words("File", "文件"), icon: "doc", detail: nil)
                if folder.selected?.kind == .table, let hit = folder.searchRequest?.hit {
                    Text(hit.before + hit.text + hit.after)
                        .textSelection(.enabled)
                        .lineLimit(3)
                }
                Button(words("Open in Default App", "用默认应用打开")) {
                    folder.openInDefaultApp()
                }
                .buttonStyle(.borderedProminent)
            }
            .padding(24)
        }
    }

    private func message(_ title: String, icon: String, detail: String?) -> some View {
        VStack(spacing: 10) {
            Image(systemName: icon)
                .font(.system(size: 28, weight: .light))
                .foregroundStyle(.secondary)
                .accessibilityHidden(true)
            Text(title)
                .font(.headline)
                .accessibilityAddTraits(.isHeader)
            if let detail {
                Text(detail)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(24)
    }
}

@MainActor
final class MarkdownEditorActions: ObservableObject {
    @Published private(set) var hasSelection = false
    private weak var editor: NSTextView?

    func attach(_ view: NSTextView) {
        editor = view
        updateSelection(in: view)
    }

    func detach(_ view: NSTextView) {
        if editor === view {
            editor = nil
            if hasSelection { hasSelection = false }
        }
    }

    func updateSelection(in view: NSTextView) {
        guard editor === view else { return }
        let range = view.selectedRange()
        let isSelected = view.selectedRanges.count == 1 && range.location != NSNotFound && range.length > 0
        if hasSelection != isSelected { hasSelection = isSelected }
    }

    func selection() -> MarkdownPolishSelection? {
        guard let editor, editor.selectedRanges.count == 1, !editor.hasMarkedText() else { return nil }
        return MarkdownPolishSelection(document: editor.string, range: editor.selectedRange())
    }

    func find(_ action: NSTextFinder.Action) {
        guard let editor, !editor.hasMarkedText() else { return }
        let item = NSMenuItem()
        item.tag = action.rawValue
        editor.performTextFinderAction(item)
    }

    func replace(_ selection: MarkdownPolishSelection, with suggestion: String) -> Bool {
        guard let editor, editor.isEditable, !editor.hasMarkedText(), selection.matches(editor.string) else { return false }
        editor.breakUndoCoalescing()
        editor.insertText(suggestion, replacementRange: selection.range)
        editor.breakUndoCoalescing()
        editor.undoManager?.setActionName(words("Polish Selection", "润色选中文本"))
        editor.setSelectedRange(NSRange(location: selection.range.location, length: suggestion.utf16.count))
        return true
    }
}

private struct MarkdownSourceEditor: NSViewRepresentable {
    let text: String
    let search: FolderSearchRequest?
    let caret: Int?
    let actions: MarkdownEditorActions
    let outlineActions: NativeMarkdownOutlineActions
    let outlineDocumentID: String
    let onChange: (String) -> Void
    let onCompositionChange: (Bool) -> Void
    let onCaret: (Int) -> Void
    let polish: () -> Void

    func makeCoordinator() -> Coordinator {
        Coordinator(actions: actions, outlineActions: outlineActions, onChange: onChange,
                    onCompositionChange: onCompositionChange, onCaret: onCaret, polish: polish)
    }

    func makeNSView(context: Context) -> NSScrollView {
        let scroll = NSTextView.scrollableTextView()
        guard let editor = scroll.documentView as? NSTextView else { return scroll }
        editor.isRichText = false
        editor.importsGraphics = false
        editor.allowsUndo = true
        editor.usesFindBar = true
        editor.isAutomaticQuoteSubstitutionEnabled = false
        editor.isAutomaticDashSubstitutionEnabled = false
        editor.isAutomaticTextReplacementEnabled = false
        editor.isAutomaticSpellingCorrectionEnabled = false
        editor.isAutomaticLinkDetectionEnabled = false
        editor.isContinuousSpellCheckingEnabled = false
        editor.font = .monospacedSystemFont(ofSize: 14, weight: .regular)
        editor.textContainerInset = NSSize(width: 24, height: 18)
        editor.setAccessibilityLabel(words("Markdown source", "Markdown 源码"))
        editor.string = text
        if let caret {
            let range = NSRange(location: min(caret, text.utf16.count), length: 0)
            editor.setSelectedRange(range)
            editor.scrollRangeToVisible(range)
        }
        editor.delegate = context.coordinator
        DispatchQueue.main.async { [weak editor, weak actions, weak outlineActions] in
            if let editor, let window = editor.window {
                actions?.attach(editor)
                outlineActions?.attach(editor, documentID: outlineDocumentID)
                window.makeFirstResponder(editor)
            }
        }
        return scroll
    }

    func updateNSView(_ view: NSScrollView, context: Context) {
        context.coordinator.onChange = onChange
        context.coordinator.onCompositionChange = onCompositionChange
        context.coordinator.onCaret = onCaret
        context.coordinator.polish = polish
        if let editor = view.documentView as? NSTextView { context.coordinator.reveal(search, in: editor) }
    }

    static func dismantleNSView(_ view: NSScrollView, coordinator: Coordinator) {
        if let editor = view.documentView as? NSTextView {
            editor.delegate = nil
            DispatchQueue.main.async { [weak editor, weak actions = coordinator.actions,
                                        weak outlineActions = coordinator.outlineActions] in
                if let editor {
                    actions?.detach(editor)
                    outlineActions?.detach(editor)
                }
            }
        }
    }

    @MainActor
    final class Coordinator: NSObject, NSTextViewDelegate {
        let actions: MarkdownEditorActions
        let outlineActions: NativeMarkdownOutlineActions
        var onChange: (String) -> Void
        var onCompositionChange: (Bool) -> Void
        var onCaret: (Int) -> Void
        var polish: () -> Void
        private var revealedSearch: UUID?

        init(actions: MarkdownEditorActions, outlineActions: NativeMarkdownOutlineActions, onChange: @escaping (String) -> Void,
             onCompositionChange: @escaping (Bool) -> Void, onCaret: @escaping (Int) -> Void,
             polish: @escaping () -> Void) {
            self.actions = actions
            self.outlineActions = outlineActions
            self.onChange = onChange
            self.onCompositionChange = onCompositionChange
            self.onCaret = onCaret
            self.polish = polish
        }

        func textDidChange(_ notification: Notification) {
            guard let editor = notification.object as? NSTextView else { return }
            onCompositionChange(editor.hasMarkedText())
            onChange(editor.string)
            outlineActions.documentChanged(in: editor)
        }

        func textViewDidChangeSelection(_ notification: Notification) {
            guard let editor = notification.object as? NSTextView else { return }
            onCompositionChange(editor.hasMarkedText())
            actions.updateSelection(in: editor)
            if !editor.hasMarkedText() { onCaret(editor.selectedRange().location) }
        }

        func reveal(_ request: FolderSearchRequest?, in editor: NSTextView) {
            guard revealedSearch != request?.id else { return }
            revealedSearch = request?.id
            guard let request else { return }
            DispatchQueue.main.async { [weak self, weak editor] in
                guard self?.revealedSearch == request.id, let editor, let window = editor.window,
                      !editor.hasMarkedText(), let range = request.hit.range(in: editor.string) else { return }
                editor.setSelectedRange(range)
                editor.scrollRangeToVisible(range)
                window.makeFirstResponder(editor)
            }
        }

        func textView(_ textView: NSTextView, menu: NSMenu, for event: NSEvent, at charIndex: Int) -> NSMenu? {
            guard actions.selection() != nil else { return menu }
            let item = NSMenuItem(title: words("Polish Selection with AI…", "AI 润色选中文本…"),
                                  action: #selector(polishFromMenu), keyEquivalent: "")
            item.target = self
            menu.insertItem(item, at: 0)
            menu.insertItem(.separator(), at: 1)
            return menu
        }

        @objc private func polishFromMenu() { polish() }
    }
}
