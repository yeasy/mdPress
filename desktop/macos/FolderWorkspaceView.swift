import AppKit
import SwiftUI

struct FolderWorkspaceView: View {
    struct OutlinePreferences {
        let isOpen: Binding<Bool>
        let rightOffset: Binding<Double>
        let topOffset: Binding<Double>
        let width: Binding<Double>
        let height: Binding<Double>
    }

    @ObservedObject var folder: FolderSession
    let createManuscript: () -> Void
    let outlinePreferences: OutlinePreferences
    /// Back, Forward and where the file sits in the book; the book's page tabs
    /// above already list the open files, so this replaces the chapter tabs.
    /// Focus reading puts the bar over the document away.
    let showsBar: Bool
    let pathBar: ReaderPathBar?
    let returnToBook: (() -> Void)?
    @ObservedObject private var editorActions: MarkdownEditorActions
    @ObservedObject private var liveActions: LiveMarkdownEditorActions
    @StateObject private var polishing = Polishing()
    @StateObject private var nativeOutline = NativeMarkdownOutlineActions()
    @StateObject private var outlineSession = OutlineSession()
    init(folder: FolderSession, createManuscript: @escaping () -> Void, outlinePreferences: OutlinePreferences,
         showsBar: Bool = true, pathBar: ReaderPathBar? = nil, returnToBook: (() -> Void)? = nil) {
        self.folder = folder
        self.createManuscript = createManuscript
        self.outlinePreferences = outlinePreferences
        self.showsBar = showsBar
        self.pathBar = pathBar
        self.returnToBook = returnToBook
        self.editorActions = folder.sourceActions
        self.liveActions = folder.liveActions
    }

    private final class Polishing: ObservableObject {
        @Published var request: MarkdownPolishRequest?
        @Published var issue: String?
    }

    private final class OutlineSession: ObservableObject {
        @Published var showsCompactOutline = false
    }

    var body: some View {
        GeometryReader { workspace in
            let gutter = MarkdownOutlinePlacement.gutter(for: workspace.size.width)
            let hasGutter = gutter > 0
            let visibility = hasGutter ? outlinePreferences.isOpen : $outlineSession.showsCompactOutline
            workspaceContent(outlineVisibility: visibility, gutter: gutter)
                .onChange(of: hasGutter) { _ in outlineSession.showsCompactOutline = false }
        }
        .onChange(of: folder.selected?.id) { _ in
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
            if showsBar, pathBar != nil || !folder.openChapters.isEmpty || folder.selected?.kind == .markdown {
                documentBar(outlineVisibility: outlineVisibility)
                Divider()
            }
            if let issue = folder.markdownEditorIssue {
                VStack(alignment: .leading, spacing: 7) {
                    Label(issue, systemImage: folder.hasDiskConflict ? "exclamationmark.circle" : "info.circle")
                        .fixedSize(horizontal: false, vertical: true)
                    if folder.hasActiveChanges || folder.hasDiskConflict {
                        HStack {
                            if folder.hasDiskConflict && !folder.diskVersionMissing {
                                if folder.hasActiveChanges {
                                    Button(words("Keep My Changes", "保留我的修改"), action: folder.keepDraftOverDisk)
                                        .help(words("Save your draft over the version changed outside mdPress.",
                                                    "用你的草稿覆盖外部修改后的版本。"))
                                    Button(words("Use the Version on Disk", "使用外部版本"), action: folder.useDiskVersion)
                                        .help(words("Discard your unsaved changes and show the file as it is now.",
                                                    "放弃未保存的修改，显示文件现在的内容。"))
                                } else {
                                    Button(words("Reload from Disk", "从磁盘重新载入"), action: folder.reloadChangedSource)
                                        .disabled(!folder.canReloadChangedSource)
                                }
                                Button(words("Compare Versions…", "比较两个版本…"), action: folder.compareDiskChanges)
                            }
                            if folder.hasActiveChanges && (!folder.hasDiskConflict || folder.diskVersionMissing) {
                                Button(words("Save Draft as a Copy…", "另存草稿副本…"), action: folder.saveDraftCopy)
                            }
                        }
                        .disabled(folder.isComposingMarkdown)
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
                    MarkdownOutlineView(outline: outline, gutter: gutter,
                                        editorLayout: folder.usesNativeMarkdownEditor ? nil : liveActions.layout,
                                        rightOffset: outlinePreferences.rightOffset,
                                        topOffset: outlinePreferences.topOffset, preferredWidth: outlinePreferences.width,
                                        preferredHeight: outlinePreferences.height) { heading in
                        guard jumpToHeading(heading) else { return }
                        if gutter == 0 { outlineSession.showsCompactOutline = false }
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
        .padding(.leading, pathBar == nil ? 10 : 0)
        .padding(.trailing, 10)
        .padding(.vertical, pathBar == nil ? 5 : 0)
        .background(Color(nsColor: .windowBackgroundColor))
    }

    private func documentBarContent(compact: Bool, outlineVisibility: Binding<Bool>) -> some View {
        HStack(spacing: 10) {
            if let pathBar {
                pathBar.layoutPriority(-1)
            } else if !folder.openChapters.isEmpty {
                if compact { chapterMenu }
                else { chapterTabs.frame(minWidth: 130) }
            }
            if pathBar == nil, let file = folder.selected, file.kind == .markdown,
               !folder.openChapters.contains(where: { $0.id == file.id }) {
                Text(file.name)
                    .font(.callout.weight(.semibold))
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .help(file.relativePath)
            }
            Spacer(minLength: 0)
            if folder.markdownDraft != nil {
                if !folder.recoverableDrafts.isEmpty {
                    Menu(words("Recover Draft", "恢复草稿")) {
                        ForEach(folder.recoverableDrafts) { candidate in
                            Button(candidate.modificationDate.formatted(date: .abbreviated, time: .standard)) {
                                Task { await folder.recoverDraft(candidate) }
                            }
                        }
                    }
                    .fixedSize()
                    .disabled(folder.hasActiveChanges || folder.isComposingMarkdown)
                    .help(folder.hasActiveChanges
                          ? words("Resolve the current draft before recovering another.", "请先处理当前草稿，再恢复其他草稿。")
                          : words("Recover a draft saved by another tab.", "恢复其他标签页保留的草稿。"))
                }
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
                                    if dirty { Circle().frame(width: 5, height: 5) }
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
                                Image(systemName: "xmark").font(.system(size: ReaderLook.size9, weight: .semibold))
                                    .padding(4).contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .foregroundStyle(.secondary)
                            .accessibilityLabel(words("Close \(chapter.name)", "关闭 \(chapter.name)"))
                        }
                        .padding(.horizontal, 7)
                        .background(selected ? Color.accentColor.opacity(0.14) : Color.clear, in: RoundedRectangle(cornerRadius: ReaderLook.cornerSmall))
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
            if versions.requiresReview {
                Text(words("A version changed again. Review the latest changes before continuing.",
                           "版本再次变动。请查看最新改动后再继续。"))
                    .foregroundStyle(.secondary)
            }
            MarkdownSourceDiffView(before: versions.baseline, after: versions.disk)
            HStack(alignment: .top, spacing: 14) {
                versionPane(folder.hasActiveChanges ? words("Your Draft", "你的草稿") : words("Open Version", "当前打开的版本"),
                            text: versions.draft)
                versionPane(words("File on Disk", "磁盘上的文件"), text: versions.disk)
            }
            HStack {
                Button(words("Save Draft as a Copy…", "另存草稿副本…")) {
                    folder.diskComparison = nil
                    Task { folder.saveDraftCopy() }
                }
                .disabled(!folder.hasActiveChanges)
                Spacer()
                Button(words("Reload from Disk…", "从磁盘重新载入…")) {
                    confirmDiskResolution(versions, overwrite: false)
                }
                .disabled(!versions.canResolve)
                Button(words("Overwrite with Draft…", "用草稿覆盖…")) {
                    confirmDiskResolution(versions, overwrite: true)
                }
                .disabled(!versions.canResolve || !folder.hasActiveChanges)
                Button(words("Done", "完成")) { folder.diskComparison = nil }
                    .keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 664, height: 510)
    }

    private func confirmDiskResolution(_ versions: FolderSession.DiskComparison, overwrite: Bool) {
        let alert = NSAlert()
        if overwrite {
            alert.messageText = words("Overwrite the file on disk with your draft?", "用草稿覆盖磁盘上的文件？")
            alert.informativeText = words("This replaces the file version you just reviewed.", "这将替换你刚才查看的磁盘版本。")
            alert.addButton(withTitle: words("Overwrite File", "覆盖文件")).hasDestructiveAction = true
        } else {
            alert.messageText = words("Reload the saved file?", "重新载入已保存的文件？")
            if folder.hasActiveChanges {
                alert.informativeText = words("This discards the unsaved draft in this tab.", "当前标签页中尚未保存的草稿将被丢弃。")
            }
            alert.addButton(withTitle: words("Reload File", "重新载入")).hasDestructiveAction = true
        }
        alert.buttons.first?.keyEquivalent = ""
        alert.addButton(withTitle: words("Cancel", "取消")).keyEquivalent = "\u{1b}"
        guard alert.runModal() == .alertFirstButtonReturn else { return }
        Task { await folder.resolveDiskChanges(versions, overwrite: overwrite) }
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
            .background(.quaternary, in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }

    @ViewBuilder
    private func markdownEditor(_ draft: MarkdownDraft, file: String) -> some View {
        let revision = folder.editorRevision
        if folder.usesNativeMarkdownEditor {
            MarkdownSourceEditor(text: draft.text, search: folder.searchRequest, caret: folder.filePosition?.editorCaret,
                                 initialScroll: folder.filePosition?.liveScroll,
                                 revision: revision, restoresFocus: folder.editorFocusAfterReload ?? true,
                                 actions: editorActions, outline: (nativeOutline, file),
                                 onChange: { value in
                                     withActiveEditor(file, revision: revision) { folder.updateMarkdown(value) }
                                 }, onCompositionChange: { value in
                                     withActiveEditor(file, revision: revision) { folder.setMarkdownComposition(value) }
                                 },
                                 onCaret: { value in
                                     withActiveEditor(file, revision: revision) { folder.rememberCaret(value, for: file) }
                                 }, polish: polishSelection)
        } else {
            LiveMarkdownEditor(text: draft.liveText, sourceMode: folder.showsMarkdownSource, search: folder.searchRequest,
                               initialScroll: folder.filePosition?.liveScroll ?? folder.filePosition?.markdown?.fraction,
                               initialCaret: folder.filePosition?.editorCaret,
                               restoresFocus: folder.editorFocusAfterReload ?? true,
                               actions: liveActions, outlineDocumentID: file, onChange: { value in
                                   withActiveEditor(file, revision: revision) { folder.updateLiveMarkdown(value) }
                               }, onSave: { withActiveEditor(file, revision: revision) { folder.saveMarkdown() } },
                               onLink: { value in
                                   withActiveEditor(file, revision: revision) { folder.openLiveLink(value) }
                               }, onScroll: { value in
                                   withActiveEditor(file, revision: revision) { folder.rememberLiveScroll(value, for: file) }
                               }, onCaret: { value in
                                   withActiveEditor(file, revision: revision) { folder.rememberCaret(value, for: file) }
                               }, onCompositionChange: { value in
                                   withActiveEditor(file, revision: revision) { folder.setMarkdownComposition(value) }
                               }, onReady: {
                                   withActiveEditor(file, revision: revision) { folder.refreshRecoverableDrafts() }
                               }, resolveImage: { value in
                                   guard folder.selected?.id == file, folder.editorRevision == revision else { return nil }
                                   return folder.resolveLiveImage(value)
                               }, imageDestination: {
                                   guard folder.selected?.id == file, folder.editorRevision == revision,
                                         folder.markdownDraft != nil, !folder.diskVersionMissing,
                                         let project = folder.snapshot else { return nil }
                                   return .init(project: project, document: file)
                               }, onLoadError: {
                                   withActiveEditor(file, revision: revision) { folder.fallBackToMarkdownSource() }
                               })
                .id(revision)
        }
    }

    private func withActiveEditor(_ file: String, revision: Int, _ work: () -> Void) {
        guard folder.selected?.id == file, folder.editorRevision == revision, folder.markdownDraft != nil else { return }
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
            saveStatus()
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
            saveStatus(compact: true)
        }
        .controlSize(.small)
    }

    private var editingModeAction: String {
        if returnToBook != nil { return words("Return to Book", "返回图书") }
        if !folder.showsMarkdownSource { return words("Show Markdown Source", "显示 Markdown 源码") }
        return folder.usesNativeMarkdownEditor ? words("Open Preview", "打开预览") : words("Open Live Editor", "打开实时编辑")
    }

    private func toggleEditingMode() {
        if let returnToBook { returnToBook() }
        else if folder.showsMarkdownSource { folder.showMarkdownPreview() }
        else { folder.beginEditingMarkdown() }
    }

    private func outlineToggle(_ visibility: Binding<Bool>) -> some View {
        Toggle(isOn: visibility) {
            Label(words("Outline", "大纲"), systemImage: "list.bullet.indent").labelStyle(.iconOnly)
        }
        .toggleStyle(.button)
        .help(visibility.wrappedValue ? words("Hide outline", "隐藏大纲") : words("Show outline", "显示大纲"))
    }

    @ViewBuilder
    private func saveStatus(compact: Bool = false) -> some View {
        if folder.isComposingMarkdown {
            Label(words("Editing", "正在输入"), systemImage: "pencil")
                .labelStyle(.iconOnly)
                .foregroundStyle(.secondary)
        } else if folder.hasDiskConflict {
            let title = folder.hasActiveChanges
                ? words("Draft Unsaved", "草稿未保存") : words("File Changed on Disk", "磁盘文件已变更")
            Label(title, systemImage: "exclamationmark.circle")
                .labelStyle(.iconOnly)
                .foregroundStyle(.orange)
                .help(title)
        } else if folder.hasActiveChanges && folder.autosaveEnabled && folder.markdownEditorIssue == nil {
            let title = words("Autosave Pending", "等待自动保存")
            let label = Label(title, systemImage: "clock")
            Group {
                if compact { label.labelStyle(.iconOnly) }
                else { label }
            }
            .font(.caption)
            .foregroundStyle(.secondary)
            .help(title + " · " + words("Save now with ⌘S.", "按 ⌘S 立即保存。"))
        } else if folder.hasActiveChanges {
            let title = words("Save Changes", "保存修改")
            let status = words("Unsaved changes", "有未保存的修改")
            Button {
                if folder.usesNativeMarkdownEditor { folder.saveMarkdown() }
                else { liveActions.requestSave() }
            } label: {
                if compact { Label(title, systemImage: "square.and.arrow.down").labelStyle(.iconOnly) }
                else { Label(title, systemImage: "square.and.arrow.down") }
            }
            .accessibilityValue(status)
            .help("\(status) · \(title) (⌘S)")
        } else {
            let title = words("Saved", "已保存")
            Label(title, systemImage: "checkmark.circle")
                .labelStyle(.iconOnly)
                .foregroundStyle(.secondary)
                .help(title + " · " + (folder.autosaveEnabled
                      ? words("Autosave is on.", "自动保存已开启。")
                      : words("Autosave is off.", "自动保存已关闭。")))
        }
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
                .overlay { ReaderSelectionMenu(actions: folder.reader, highlight: nil, note: nil, saveAnswer: nil) }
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
                                     jump: folder.pdfJump, projectFile: file,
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
                .font(.system(size: ReaderLook.size32, weight: .light))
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

struct MarkdownSourceDiffView: View {
    let before: String?
    let after: String?

    var body: some View {
        if let before, let after {
            VStack(alignment: .leading, spacing: 6) {
                Text(words("Changes on Disk", "磁盘上的改动")).font(.subheadline.weight(.semibold))
                if let changes = Self.changes(from: before, to: after) {
                    if changes.isEmpty {
                        Text(words("No line changes.", "文本行没有变化。")).foregroundStyle(.secondary)
                    } else {
                        ScrollView {
                            VStack(alignment: .leading, spacing: 3) {
                                ForEach(changes) { change in
                                    Text(verbatim: "\(change.added ? "+" : "−") \(change.line)  \(change.text)")
                                        .foregroundStyle(change.added ? Color.green : Color.red)
                                }
                            }
                            .font(.system(.caption, design: .monospaced))
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(8)
                        }
                        .frame(maxHeight: 115)
                        .background(.quaternary, in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                    }
                } else {
                    Text(words("Compare the versions below for changes in this long file.",
                               "文件较长，可在下方对照两个版本。")).foregroundStyle(.secondary)
                }
            }
        }
    }

    struct Change: Equatable, Identifiable {
        let line: Int
        let text: String
        let added: Bool
        var id: String { "\(added)-\(line)" }
    }

    static func changes(from before: String, to after: String) -> [Change]? {
        let sizeLimit = 96 * 1024
        let lineLimit = 400
        guard before.utf8.count <= sizeLimit, after.utf8.count <= sizeLimit else { return nil }
        let beforeLines = before.replacingOccurrences(of: "\r\n", with: "\n").components(separatedBy: "\n")
        let afterLines = after.replacingOccurrences(of: "\r\n", with: "\n").components(separatedBy: "\n")
        guard beforeLines.count <= lineLimit, afterLines.count <= lineLimit else { return nil }
        return afterLines.difference(from: beforeLines).map { change in
            switch change {
            case .remove(let offset, let line, _): return Change(line: offset + 1, text: line, added: false)
            case .insert(let offset, let line, _): return Change(line: offset + 1, text: line, added: true)
            }
        }.sorted { first, second in
            first.line == second.line ? !first.added && second.added : first.line < second.line
        }
    }
}

@MainActor
final class MarkdownEditorActions: ObservableObject {
    @Published private(set) var hasSelection = false
    private weak var editor: NSTextView?
    private(set) var documentID: String?

    var hasKeyboardFocus: Bool {
        guard let editor else { return false }
        return editor.window?.firstResponder === editor
    }

    var scrollFraction: Double? {
        guard let editor, let scroll = editor.enclosingScrollView else { return nil }
        let distance = max(0, editor.frame.height - scroll.contentView.bounds.height)
        return distance > 0 ? min(1, max(0, scroll.contentView.bounds.minY / distance)) : 0
    }

    func attach(_ view: NSTextView, file: String? = nil) {
        editor = view
        documentID = file
        updateSelection(in: view)
    }

    func detach(_ view: NSTextView) {
        if editor === view {
            editor = nil
            documentID = nil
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

    func insertMarkdown(_ markdown: String, in file: String, block: Bool = false) -> Bool {
        guard let editor, documentID == file, editor.isEditable, !editor.hasMarkedText(),
              editor.selectedRanges.count == 1, let window = editor.window else { return false }
        let caret = NSMaxRange(editor.selectedRange())
        guard let text = MarkdownInsertion.text(markdown, into: editor.string, at: caret, block: block) else { return false }
        window.makeFirstResponder(editor)
        editor.breakUndoCoalescing()
        editor.insertText(text, replacementRange: NSRange(location: caret, length: 0))
        editor.breakUndoCoalescing()
        editor.undoManager?.setActionName(block ? words("Insert Quotation", "插入摘录") : words("Insert Link", "插入链接"))
        editor.scrollRangeToVisible(editor.selectedRange())
        return true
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

struct MarkdownSourceEditor: NSViewRepresentable {
    let text: String
    let search: FolderSearchRequest?
    let caret: Int?
    let initialScroll: Double?
    let revision: Int
    let restoresFocus: Bool
    let actions: MarkdownEditorActions
    let outline: (actions: NativeMarkdownOutlineActions, documentID: String)?
    let onChange: (String) -> Void
    let onCompositionChange: (Bool) -> Void
    let onCaret: ((Int) -> Void)?
    let polish: (() -> Void)?
    @AppStorage(MarkdownDraft.lineNumbersPreference) private var showsLineNumbers = false

    func makeCoordinator() -> Coordinator {
        Coordinator(revision: revision, actions: actions, outlineActions: outline?.actions, onChange: onChange,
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
        let outlineDocumentID = outline?.documentID
        DispatchQueue.main.async { [weak editor, weak scroll, weak actions, weak outlineActions = outline?.actions] in
            if let editor, let scroll, let window = editor.window {
                actions?.attach(editor, file: outlineDocumentID)
                if let outlineDocumentID { outlineActions?.attach(editor, documentID: outlineDocumentID) }
                if restoresFocus { window.makeFirstResponder(editor) }
                if let initialScroll {
                    if let container = editor.textContainer { editor.layoutManager?.ensureLayout(for: container) }
                    let distance = max(0, editor.frame.height - scroll.contentView.bounds.height)
                    scroll.contentView.scroll(to: NSPoint(x: 0, y: initialScroll * distance))
                    scroll.reflectScrolledClipView(scroll.contentView)
                }
            }
        }
        return scroll
    }

    func updateNSView(_ view: NSScrollView, context: Context) {
        context.coordinator.onChange = onChange
        context.coordinator.onCompositionChange = onCompositionChange
        context.coordinator.onCaret = onCaret
        context.coordinator.polish = polish
        if let editor = view.documentView as? NSTextView {
            context.coordinator.replaceDocument(text, revision: revision, in: editor, scroll: view)
            context.coordinator.reveal(search, in: editor)
            LineNumberRuler.show(showsLineNumbers, for: editor, in: view)
        }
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
        let outlineActions: NativeMarkdownOutlineActions?
        var onChange: (String) -> Void
        var onCompositionChange: (Bool) -> Void
        var onCaret: ((Int) -> Void)?
        var polish: (() -> Void)?
        private var revealedSearch: UUID?
        private var revision: Int

        init(revision: Int, actions: MarkdownEditorActions, outlineActions: NativeMarkdownOutlineActions?,
             onChange: @escaping (String) -> Void, onCompositionChange: @escaping (Bool) -> Void,
             onCaret: ((Int) -> Void)?, polish: (() -> Void)?) {
            self.revision = revision
            self.actions = actions
            self.outlineActions = outlineActions
            self.onChange = onChange
            self.onCompositionChange = onCompositionChange
            self.onCaret = onCaret
            self.polish = polish
        }

        func replaceDocument(_ text: String, revision: Int, in editor: NSTextView, scroll: NSScrollView) {
            guard self.revision != revision else { return }
            self.revision = revision
            let selections = editor.selectedRanges
            let visible = scroll.contentView.bounds
            let length = text.utf16.count
            editor.delegate = nil
            editor.undoManager?.removeAllActions(withTarget: editor)
            editor.string = text
            editor.selectedRanges = selections.map { selection in
                let range = selection.rangeValue
                let offset = min(length, range.location)
                return NSValue(range: NSRange(location: offset, length: min(range.length, length - offset)))
            }
            if let container = editor.textContainer { editor.layoutManager?.ensureLayout(for: container) }
            let origin = scroll.contentView.constrainBoundsRect(visible).origin
            scroll.contentView.scroll(to: origin)
            scroll.reflectScrolledClipView(scroll.contentView)
            (scroll.verticalRulerView as? LineNumberRuler)?.textChanged()
            editor.delegate = self
            DispatchQueue.main.async { [weak self, weak editor] in
                guard let self, self.revision == revision, let editor else { return }
                actions.updateSelection(in: editor)
                outlineActions?.documentChanged(in: editor)
                onCaret?(editor.selectedRange().location)
            }
        }

        func textDidChange(_ notification: Notification) {
            guard let editor = notification.object as? NSTextView else { return }
            onCompositionChange(editor.hasMarkedText())
            onChange(editor.string)
            outlineActions?.documentChanged(in: editor)
        }

        func textViewDidChangeSelection(_ notification: Notification) {
            guard let editor = notification.object as? NSTextView else { return }
            onCompositionChange(editor.hasMarkedText())
            actions.updateSelection(in: editor)
            editor.enclosingScrollView?.verticalRulerView?.needsDisplay = true
            if !editor.hasMarkedText() { onCaret?(editor.selectedRange().location) }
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
            guard polish != nil, actions.selection() != nil else { return menu }
            let item = NSMenuItem(title: words("Polish Selection with AI…", "AI 润色选中文本…"),
                                  action: #selector(polishFromMenu), keyEquivalent: "")
            item.target = self
            menu.insertItem(item, at: 0)
            menu.insertItem(.separator(), at: 1)
            return menu
        }

        @objc private func polishFromMenu() { polish?() }
    }
}
