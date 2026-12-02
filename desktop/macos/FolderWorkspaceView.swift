import AppKit
import SwiftUI

struct FolderWorkspaceView: View {
    @ObservedObject var folder: FolderSession
    let openFile: (FolderProjectItem, FolderSearchHit?) -> Void
    let createManuscript: () -> Void
    @StateObject private var editorActions = MarkdownEditorActions()
    @StateObject private var liveActions = LiveMarkdownEditorActions()
    @StateObject private var polishing = Polishing()

    private final class Polishing: ObservableObject {
        @Published var request: MarkdownPolishRequest?
        @Published var issue: String?
    }

    var body: some View {
        HStack(spacing: 0) {
            FolderProjectView(projectName: folder.root.lastPathComponent, snapshot: folder.snapshot, index: folder.index,
                              isIndexing: folder.isIndexing, issue: folder.issue, selectedFile: folder.selected?.relativePath,
                              openFile: openFile, createMarkdown: folder.createMarkdown,
                              canCreateMarkdown: folder.snapshot != nil && !folder.isOpeningBook)
            Divider()
            VStack(spacing: 0) {
                if let file = folder.selected, file.kind == .markdown {
                    markdownHeader(file)
                    Divider()
                }
                if let issue = folder.markdownEditorIssue {
                    HStack(alignment: .top, spacing: 10) {
                        Label(issue, systemImage: "exclamationmark.circle")
                            .fixedSize(horizontal: false, vertical: true)
                        Spacer(minLength: 0)
                        if let draft = folder.markdownDraft, draft.isDirty {
                            Button(words("Copy Draft", "复制草稿")) {
                                NSPasteboard.general.clearContents()
                                NSPasteboard.general.setString(draft.text, forType: .string)
                            }
                        }
                    }
                    .font(.callout)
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

    @ViewBuilder
    private func markdownEditor(_ draft: MarkdownDraft, file: String) -> some View {
        if folder.usesNativeMarkdownEditor {
            MarkdownSourceEditor(text: draft.text, search: folder.searchRequest, actions: editorActions,
                                 onChange: folder.updateMarkdown, polish: polishSelection)
        } else {
            LiveMarkdownEditor(text: draft.liveText, sourceMode: folder.showsMarkdownSource, search: folder.searchRequest,
                               initialScroll: folder.filePosition?.liveScroll ?? folder.filePosition?.markdown?.fraction,
                               actions: liveActions, onChange: folder.updateLiveMarkdown, onSave: { folder.saveMarkdown() },
                               onLink: folder.openLiveLink, onScroll: { folder.rememberLiveScroll($0, for: file) },
                               onCompositionChange: folder.setMarkdownComposition, resolveImage: folder.resolveLiveImage,
                               onLoadError: folder.fallBackToMarkdownSource)
        }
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
                if folder.hasUnsavedMarkdown {
                    Text(words("Unsaved", "未保存"))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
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
                .disabled(!folder.hasUnsavedMarkdown || folder.isComposingMarkdown)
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
                    Button(words("Create Manuscript…", "创建书稿…"), action: createManuscript)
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
                FolderPDFReader(url: url, position: folder.filePosition?.pdf, onPositionChange: { folder.rememberPDF($0, for: file) })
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
    let actions: MarkdownEditorActions
    let onChange: (String) -> Void
    let polish: () -> Void

    func makeCoordinator() -> Coordinator { Coordinator(actions: actions, onChange: onChange, polish: polish) }

    func makeNSView(context: Context) -> NSScrollView {
        let scroll = NSTextView.scrollableTextView()
        guard let editor = scroll.documentView as? NSTextView else { return scroll }
        editor.isRichText = false
        editor.importsGraphics = false
        editor.allowsUndo = true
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
        var polish: () -> Void
        private var revealedSearch: UUID?

        init(actions: MarkdownEditorActions, onChange: @escaping (String) -> Void, polish: @escaping () -> Void) {
            self.actions = actions
            self.onChange = onChange
            self.polish = polish
        }

        func textDidChange(_ notification: Notification) {
            if let editor = notification.object as? NSTextView { onChange(editor.string) }
        }

        func textViewDidChangeSelection(_ notification: Notification) {
            if let editor = notification.object as? NSTextView { actions.updateSelection(in: editor) }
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
