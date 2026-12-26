import SwiftUI

enum ReaderProjectNoteAction {
    case save, open

    var title: String {
        switch self {
        case .save: words("Save to Project Notes", "保存为项目笔记")
        case .open: words("Open Project Note", "打开项目笔记")
        }
    }

    var icon: String { self == .save ? "folder.badge.plus" : "doc.text" }
}

struct ReaderNotesSidebar: View {
    let notes: [ReaderNote]
    let annotate: (Bool) -> Void
    let open: (ReaderNote) -> Void
    let edit: (ReaderNote) -> Void
    let remove: (ReaderNote) -> Void
    let projectNoteAction: (ReaderNote) -> ReaderProjectNoteAction?
    let captureOrOpen: (ReaderNote) -> Void
    let export: () -> Void
    let close: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 10) {
                Text(words("Reading Notes", "阅读笔记"))
                    .font(.headline)
                    .accessibilityAddTraits(.isHeader)
                Spacer()
                Button(action: export) { Image(systemName: "square.and.arrow.up") }
                    .help(words("Export Reading Notes as Markdown…", "导出阅读笔记为 Markdown…"))
                    .accessibilityLabel(words("Export Reading Notes as Markdown…", "导出阅读笔记为 Markdown…"))
                    .disabled(notes.isEmpty)
                Button(action: close) { Image(systemName: "xmark") }
                    .accessibilityLabel(words("Close Reading Notes", "关闭阅读笔记"))
            }
            .buttonStyle(.borderless)
            .padding(.horizontal, 14)
            .padding(.top, 12)
            ControlGroup {
                Button { annotate(false) } label: {
                    Label(words("Highlight", "高亮"), systemImage: "highlighter")
                }
                Button { annotate(true) } label: {
                    Label(words("Add Note…", "写笔记…"), systemImage: "note.text")
                }
            }
            .padding(10)
            Divider()
            if notes.isEmpty {
                Text(words("Select a passage to highlight it or add a note.", "选中正文中的一段文字，即可高亮或写笔记。"))
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(14)
            } else {
                ScrollView {
                    LazyVStack(spacing: 8) {
                        ForEach(notes) { note in
                            noteRow(note)
                        }
                    }
                    .padding(10)
                }
            }
        }
        .frame(width: 264)
        .frame(maxHeight: .infinity, alignment: .topLeading)
        .background(Color(nsColor: .controlBackgroundColor))
    }

    private func noteRow(_ note: ReaderNote) -> some View {
        HStack(alignment: .top, spacing: 4) {
            Button { open(note) } label: {
                VStack(alignment: .leading, spacing: 5) {
                    Text(note.target.chapterTitle).font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                    Text(note.target.quote).font(.callout).lineLimit(3)
                    if !note.body.isEmpty {
                        Text(note.body).font(.caption).foregroundStyle(.secondary).lineLimit(3)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(words("Go to passage", "回到标记的位置"))
            if let action = projectNoteAction(note) {
                Button { captureOrOpen(note) } label: { Image(systemName: action.icon) }
                    .buttonStyle(.borderless)
                    .help(action.title)
                    .accessibilityLabel(action.title)
            }
            Menu {
                Button(note.body.isEmpty ? words("Add Note…", "写笔记…") : words("Edit Note…", "编辑笔记…")) { edit(note) }
                Button(note.body.isEmpty ? words("Delete Highlight", "删除高亮")
                       : words("Delete Highlight and Note", "删除高亮和笔记"), role: .destructive) { remove(note) }
            } label: {
                Image(systemName: "ellipsis")
            }
            .menuStyle(.borderlessButton)
            .menuIndicator(.hidden)
            .fixedSize()
            .accessibilityLabel(words("Annotation Options", "标记选项"))
        }
        .padding(9)
        .background(.primary.opacity(0.045), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
    }
}

struct ReaderNoteEditor: View {
    private final class Draft: ObservableObject {
        @Published var text: String
        @Published var saveIssue: String?

        init(_ text: String) { self.text = text }
    }

    let note: ReaderNoteDraft
    let save: (String) -> String?
    @StateObject private var draft: Draft
    @Environment(\.dismiss) private var dismiss
    @FocusState private var noteFocused: Bool

    init(note: ReaderNoteDraft, save: @escaping (String) -> String?) {
        self.note = note
        self.save = save
        _draft = StateObject(wrappedValue: Draft(note.body))
    }

    private var bodyText: String { draft.text.trimmingCharacters(in: .whitespacesAndNewlines) }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(note.body.isEmpty ? words("Add Note", "写笔记") : words("Edit Note", "编辑笔记"))
                .font(.title2.weight(.semibold))
                .accessibilityAddTraits(.isHeader)
            Text(note.target.quote)
                .font(.callout)
                .foregroundStyle(.secondary)
                .lineLimit(5)
                .textSelection(.enabled)
            TextEditor(text: $draft.text)
                .font(.body)
                .focused($noteFocused)
                .accessibilityLabel(words("Note text", "笔记内容"))
                .padding(6)
                .frame(minHeight: 126)
                .overlay { RoundedRectangle(cornerRadius: ReaderLook.cornerSmall).strokeBorder(.secondary.opacity(0.35)) }
            if bodyText.utf8.count > 32_768 {
                Text(words("Shorten the note to save it.", "请缩短笔记后再保存。")).font(.caption).foregroundStyle(.secondary)
            }
            if let issue = draft.saveIssue {
                Label(issue, systemImage: "exclamationmark.circle")
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            HStack {
                Spacer()
                Button(words("Cancel", "取消"), role: .cancel) { dismiss() }
                    .keyboardShortcut(.cancelAction)
                Button(bodyText.isEmpty ? words("Keep Highlight", "仅保留高亮") : words("Save Note", "保存笔记")) {
                    draft.saveIssue = save(bodyText)
                    if draft.saveIssue == nil { dismiss() }
                }
                .keyboardShortcut(.defaultAction)
                .buttonStyle(.borderedProminent)
                .disabled(bodyText.utf8.count > 32_768 || (bodyText.isEmpty && note.body.isEmpty))
            }
        }
        .padding(20)
        .frame(width: 460)
        .onAppear { noteFocused = true }
    }
}
