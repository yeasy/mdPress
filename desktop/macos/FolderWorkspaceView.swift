import AppKit
import SwiftUI

struct FolderWorkspaceView: View {
    @ObservedObject var folder: FolderSession
    let openFile: (FolderProjectItem, FolderSearchHit?) -> Void
    let createManuscript: () -> Void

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
                    if let draft = folder.markdownDraft {
                        MarkdownSourceEditor(text: draft.text, onChange: folder.updateMarkdown)
                            .id(folder.selected?.relativePath)
                    } else {
                        content
                    }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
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
                Button(action: folder.showMarkdownPreview) {
                    Label(words("Preview", "预览"), systemImage: "eye")
                }
                Button { folder.saveMarkdown() } label: {
                    Label(words("Save", "保存"), systemImage: "checkmark")
                }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut("s")
                .disabled(!folder.hasUnsavedMarkdown)
            } else {
                Button(action: folder.beginEditingMarkdown) {
                    Label(words("Edit Markdown", "编辑 Markdown"), systemImage: "square.and.pencil")
                }
                .disabled(isLoadingFile || folder.isOpeningBook)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 9)
        .background(Color(nsColor: .windowBackgroundColor))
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
                        detail: words("Open a file from the sidebar to start reading.", "从侧栏选择文件即可阅读。"))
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

private struct MarkdownSourceEditor: NSViewRepresentable {
    let text: String
    let onChange: (String) -> Void

    func makeCoordinator() -> Coordinator { Coordinator(onChange: onChange) }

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
        DispatchQueue.main.async { [weak editor] in
            if let editor { editor.window?.makeFirstResponder(editor) }
        }
        return scroll
    }

    func updateNSView(_ view: NSScrollView, context: Context) {
        context.coordinator.onChange = onChange
    }

    final class Coordinator: NSObject, NSTextViewDelegate {
        var onChange: (String) -> Void

        init(onChange: @escaping (String) -> Void) { self.onChange = onChange }

        func textDidChange(_ notification: Notification) {
            if let editor = notification.object as? NSTextView { onChange(editor.string) }
        }
    }
}
