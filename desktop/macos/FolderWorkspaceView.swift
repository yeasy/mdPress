import AppKit
import SwiftUI

struct FolderWorkspaceView: View {
    @ObservedObject var folder: FolderSession
    let openFile: (FolderProjectItem, FolderSearchHit?) -> Void
    let createManuscript: () -> Void
    let moveFile: ((FolderProjectItem) -> Void)?
    @ObservedObject private var editorActions: MarkdownEditorActions
    @ObservedObject private var liveActions: LiveMarkdownEditorActions
    @StateObject private var polishing = Polishing()

    init(folder: FolderSession, openFile: @escaping (FolderProjectItem, FolderSearchHit?) -> Void,
         createManuscript: @escaping () -> Void, moveFile: ((FolderProjectItem) -> Void)? = nil) {
        self.folder = folder
        self.openFile = openFile
        self.createManuscript = createManuscript
        self.moveFile = moveFile
        self.editorActions = folder.sourceActions
        self.liveActions = folder.liveActions
    }

    private final class Polishing: ObservableObject {
        @Published var request: MarkdownPolishRequest?
        @Published var issue: String?
    }

    var body: some View {
        HSplitView {
            FolderProjectView(projectName: folder.root.lastPathComponent, snapshot: folder.snapshot, index: folder.index,
                              isIndexing: folder.isIndexing, issue: folder.issue, selectedFile: folder.selected?.relativePath,
                              openFile: openFile, createMarkdown: folder.createMarkdown,
                              canCreateMarkdown: folder.snapshot != nil && !folder.isOpeningBook, moveFile: moveFile)
            VStack(spacing: 0) {
                if !folder.openChapters.isEmpty {
                    chapterTabs
                    Divider()
                }
                if let file = folder.selected, file.kind == .markdown {
                    markdownHeader(file)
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
                    } else {
                        content
                    }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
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
            Button(words("OK", "好"), role: .cancel) { polishing.issue = nil }
        } message: {
            Text(polishing.issue ?? "")
        }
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
                .padding(.horizontal, 8)
                .padding(.vertical, 4)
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
                                 actions: editorActions, onChange: { value in
                                     withActiveEditor(file) { folder.updateMarkdown(value) }
                                 }, onCompositionChange: { value in
                                     withActiveEditor(file) { folder.setMarkdownComposition(value) }
                                 },
                                 onCaret: { folder.rememberCaret($0, for: file) }, polish: polishSelection)
        } else {
            LiveMarkdownEditor(text: draft.liveText, sourceMode: folder.showsMarkdownSource, search: folder.searchRequest,
                               initialScroll: folder.filePosition?.liveScroll ?? folder.filePosition?.markdown?.fraction,
                               initialCaret: folder.filePosition?.editorCaret,
                               actions: liveActions, onChange: { value in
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

    private func markdownHeader(_ file: FolderProjectItem) -> some View {
        HStack(spacing: 10) {
            VStack(alignment: .leading, spacing: 3) {
                Text(file.name)
                    .font(.headline)
                    .accessibilityAddTraits(.isHeader)
                if file.relativePath != file.name {
                    Text(file.relativePath)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
            .lineLimit(1)
            .truncationMode(.middle)
            .help(file.relativePath)
            Spacer(minLength: 0)
            if folder.markdownDraft != nil {
                if folder.hasActiveChanges {
                    Text(words("Unsaved", "未保存"))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                Button { folder.findInMarkdown(.showFindInterface) } label: {
                    Label(words("Find in Document…", "在文稿中查找…"), systemImage: "magnifyingglass").labelStyle(.iconOnly)
                }
                .help(words("Find in Document (⌘F)", "在文稿中查找（⌘F）"))
                .disabled(folder.isComposingMarkdown)
                Button(action: polishSelection) {
                    Label(words("Polish Selection with AI…", "AI 润色选中文本…"), systemImage: "sparkles")
                        .labelStyle(.iconOnly)
                }
                .help(hasSelection ? words("Polish the selected text with AI", "用 AI 润色选中文本")
                      : words("Select text to polish with AI", "选择要用 AI 润色的文本"))
                .disabled(!hasSelection)
                if folder.showsMarkdownSource {
                    Button(action: folder.showMarkdownPreview) {
                        Label(folder.usesNativeMarkdownEditor ? words("Preview", "预览") : words("Live Preview", "实时预览"),
                              systemImage: "doc.richtext")
                    }
                    .disabled(folder.isComposingMarkdown)
                } else {
                    Button(action: folder.beginEditingMarkdown) {
                        Label(words("Source", "源码"), systemImage: "chevron.left.forwardslash.chevron.right")
                    }
                    .help(words("Click text to edit in place. Use Source for the full Markdown (⌘E).",
                                "点击正文即可就地编辑。按 ⌘E 查看完整 Markdown 源码。"))
                    .disabled(folder.isComposingMarkdown)
                }
                Button {
                    if folder.usesNativeMarkdownEditor { folder.saveMarkdown() }
                    else { liveActions.requestSave() }
                } label: {
                    Label(words("Save", "保存"), systemImage: "checkmark")
                }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut("s")
                .disabled(!folder.hasActiveChanges || folder.isComposingMarkdown)
            } else {
                Button(action: folder.beginEditingMarkdown) {
                    Label(words("Open Editor", "打开编辑器"), systemImage: "doc.richtext")
                }
                .buttonStyle(.borderedProminent)
                .disabled(isLoadingFile || folder.isOpeningBook)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 9)
        .background(Color(nsColor: .windowBackgroundColor))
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

    private var isLoadingFile: Bool {
        if case .loading = folder.document { return true }
        return false
    }

    @ViewBuilder
    private var content: some View {
        switch folder.document {
        case .none:
            if folder.isOpeningBook {
                ProgressView(words("Preparing the chapter outline…", "正在打开图书目录…"))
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
    let onChange: (String) -> Void
    let onCompositionChange: (Bool) -> Void
    let onCaret: (Int) -> Void
    let polish: () -> Void

    func makeCoordinator() -> Coordinator {
        Coordinator(actions: actions, onChange: onChange, onCompositionChange: onCompositionChange, onCaret: onCaret, polish: polish)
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
        DispatchQueue.main.async { [weak editor, weak actions] in
            if let editor, let window = editor.window {
                actions?.attach(editor)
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
            DispatchQueue.main.async { [weak editor, weak actions = coordinator.actions] in
                if let editor { actions?.detach(editor) }
            }
        }
    }

    @MainActor
    final class Coordinator: NSObject, NSTextViewDelegate {
        let actions: MarkdownEditorActions
        var onChange: (String) -> Void
        var onCompositionChange: (Bool) -> Void
        var onCaret: (Int) -> Void
        var polish: () -> Void
        private var revealedSearch: UUID?

        init(actions: MarkdownEditorActions, onChange: @escaping (String) -> Void,
             onCompositionChange: @escaping (Bool) -> Void, onCaret: @escaping (Int) -> Void,
             polish: @escaping () -> Void) {
            self.actions = actions
            self.onChange = onChange
            self.onCompositionChange = onCompositionChange
            self.onCaret = onCaret
            self.polish = polish
        }

        func textDidChange(_ notification: Notification) {
            guard let editor = notification.object as? NSTextView else { return }
            onCompositionChange(editor.hasMarkedText())
            onChange(editor.string)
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
