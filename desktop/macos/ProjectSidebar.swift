import SwiftUI

enum ProjectSidebarMode: Hashable {
    case contents, files
}

struct SidebarChapter: Identifiable, Sendable {
    let id: String
    let title: String
    var position: ReadingPosition? = nil
    var children: [SidebarChapter] = []

    fileprivate func path(to chapter: String) -> [String]? {
        if let position, position.chapter == chapter, position.anchor == nil { return [id] }
        for child in children {
            if let path = child.path(to: chapter) { return [id] + path }
        }
        return nil
    }
}

struct ProjectSidebar: View {
    @Binding var mode: ProjectSidebarMode
    let contents: [SidebarChapter]
    let selectedChapter: String?
    let files: FolderProjectView?
    let showContents: Bool
    let isLoadingContents: Bool
    let contentsIssue: String?
    let bookTitle: String?
    let bookSubtitle: String?
    let bookAuthor: String?
    let openChapter: (ReadingPosition) -> Void
    /// Shows the menu of the books open in this window's tabs.
    var switchBook: (() -> Void)? = nil
    /// Keeps a chapter open in a tab of its own rather than the preview tab.
    var keepChapter: ((String) -> Void)? = nil

    var body: some View {
        VStack(spacing: 0) {
            if showContents, files != nil {
                Picker(words("Sidebar", "侧栏"), selection: $mode) {
                    Text(words("Contents", "目录")).tag(ProjectSidebarMode.contents)
                    Text(words("Project Files", "项目文件")).tag(ProjectSidebarMode.files)
                }
                .pickerStyle(.menu)
                .labelsHidden()
                .controlSize(.small)
                .tint(.primary)
                .fixedSize()
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 12)
                .padding(.vertical, 5)
                Divider()
            }
            if let bookTitle {
                bookHeader(bookTitle)
                Divider()
            }
            ZStack(alignment: .topLeading) {
                if showContents {
                    contentsPanel.workspaceTab(selected: files == nil || mode == .contents)
                }
                if let files {
                    files.workspaceTab(selected: !showContents || mode == .files)
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
        .frame(minWidth: 180, idealWidth: 228, maxWidth: 286)
        .frame(maxHeight: .infinity, alignment: .topLeading)
        .background(Color(nsColor: .windowBackgroundColor))
    }

    private func bookHeader(_ title: String) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            if let switchBook {
                Button(action: switchBook) {
                    HStack(alignment: .firstTextBaseline, spacing: 5) {
                        Text(title)
                            .font(.headline)
                            .foregroundStyle(.primary)
                            .lineLimit(3)
                        Image(systemName: "chevron.up.chevron.down")
                            .font(.system(size: 9, weight: .semibold))
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(words("Switch Book", "切换书本"))
            } else {
                Button {
                    openChapter(ReadingPosition(chapter: "index.html", chapterTitle: title))
                } label: {
                    Text(title)
                        .font(.headline)
                        .foregroundStyle(.primary)
                        .lineLimit(3)
                }
                .buttonStyle(.plain)
                .help(words("Open the start of the book", "打开图书首页"))
                .accessibilityHint(words("Opens the start of the book", "打开图书首页"))
                .disabled(isLoadingContents)
            }
            if let bookSubtitle { Text(bookSubtitle).font(.subheadline).lineLimit(2) }
            if let bookAuthor { Text(bookAuthor).font(.caption).lineLimit(2) }
        }
        .foregroundStyle(.secondary)
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 14)
        .padding(.vertical, 9)
    }

    @ViewBuilder
    private var contentsPanel: some View {
        if isLoadingContents, contents.isEmpty {
            ProgressView(words("Loading contents…", "正在加载目录…"))
                .controlSize(.small)
                .padding(14)
        } else if contents.isEmpty {
            Text(contentsIssue ?? words("No chapters to show", "没有可显示的章节"))
                .font(.callout)
                .foregroundStyle(.secondary)
                .padding(14)
        } else {
            BookContentsView(chapters: contents, selectedChapter: selectedChapter, open: openChapter, keep: keepChapter)
        }
    }
}

private struct BookContentsView: View {
    let chapters: [SidebarChapter]
    let selectedChapter: String?
    let open: (ReadingPosition) -> Void
    let keep: ((String) -> Void)?
    @StateObject private var expansion = Expansion()

    private final class Expansion: ObservableObject {
        @Published var groups: Set<String> = []
    }

    private struct Row: Identifiable {
        let chapter: SidebarChapter
        let depth: Int
        var id: String { chapter.id }
    }

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(spacing: 1) {
                    ForEach(rows(in: chapters)) { row in
                        chapterRow(row.chapter, depth: row.depth)
                    }
                }
                .padding(7)
            }
            .task(id: selectedPath) {
                guard let selectedPath, let active = selectedPath.last else { return }
                expansion.groups.formUnion(selectedPath.dropLast())
                await Task.yield()
                if !Task.isCancelled { proxy.scrollTo(active) }
            }
            .focusSection()
            .accessibilityLabel(words("Contents", "目录"))
        }
    }

    private var selectedPath: [String]? {
        guard let selectedChapter else { return nil }
        return chapters.lazy.compactMap { $0.path(to: selectedChapter) }.first
    }

    private func rows(in chapters: [SidebarChapter], depth: Int = 0) -> [Row] {
        var rows: [Row] = []
        for chapter in chapters {
            rows.append(Row(chapter: chapter, depth: depth))
            if expansion.groups.contains(chapter.id) {
                rows.append(contentsOf: self.rows(in: chapter.children, depth: depth + 1))
            }
        }
        return rows
    }

    private func chapterRow(_ chapter: SidebarChapter, depth: Int) -> some View {
        let isExpanded = expansion.groups.contains(chapter.id)
        let selected = chapter.position.map { $0.chapter == selectedChapter && $0.anchor == nil } ?? false
        let toggle = {
            if expansion.groups.remove(chapter.id) == nil { expansion.groups.insert(chapter.id) }
        }
        return HStack(spacing: 0) {
            if !chapter.children.isEmpty {
                Button(action: toggle) {
                    Image(systemName: isExpanded ? "chevron.down" : "chevron.right")
                        .font(.system(size: 8, weight: .semibold))
                        .frame(width: 18, height: 24)
                        .contentShape(Rectangle())
                }
                .accessibilityLabel(isExpanded ? words("Collapse \(chapter.title)", "收起\(chapter.title)") :
                    words("Expand \(chapter.title)", "展开\(chapter.title)"))
                .accessibilityValue(isExpanded ? words("Expanded", "已展开") : words("Collapsed", "已收起"))
            } else {
                Spacer().frame(width: 18)
            }
            if let position = chapter.position {
                Button { open(position) } label: {
                    chapterTitle(chapter.title, selected: selected)
                        .contentShape(Rectangle())
                }
                .simultaneousGesture(TapGesture(count: 2).onEnded { keep?(position.chapter) })
                .contextMenu {
                    if let keep {
                        Button(words("Open in New Tab", "在新标签中打开")) {
                            keep(position.chapter)
                            open(position)
                        }
                    }
                }
                .accessibilityAddTraits(selected ? .isSelected : [])
            } else if !chapter.children.isEmpty {
                // A group label (a part, or a folder of chapters) folds and
                // unfolds from its whole row, like a Finder sidebar section.
                Button(action: toggle) {
                    groupTitle(chapter.title, count: chapter.children.count)
                        .contentShape(Rectangle())
                }
                .accessibilityAddTraits(.isHeader)
                .accessibilityValue(isExpanded ? words("Expanded", "已展开") : words("Collapsed", "已收起"))
            } else {
                chapterTitle(chapter.title, selected: false)
                    .foregroundStyle(.secondary)
                    .accessibilityAddTraits(.isHeader)
            }
        }
        .buttonStyle(.plain)
        .padding(.leading, CGFloat(min(depth, 8)) * 13)
        .padding(.trailing, 6)
        .background {
            if selected { RoundedRectangle(cornerRadius: 6).fill(.tint.opacity(0.11)) }
        }
    }

    private func groupTitle(_ title: String, count: Int) -> some View {
        HStack(spacing: 6) {
            Text(title)
                .font(.callout.weight(.medium))
                .foregroundStyle(.secondary)
                .lineLimit(2)
            Spacer(minLength: 4)
            // Labels such as "2024 (3 篇)" already carry their count.
            if title.range(of: "(^|[^0-9A-Za-z])\(count)([^0-9A-Za-z]|$)", options: .regularExpression) == nil {
                Text(count, format: .number)
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.tertiary)
            }
        }
        .padding(.vertical, 5)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func chapterTitle(_ title: String, selected: Bool) -> some View {
        Text(title)
            .font(.callout.weight(selected ? .semibold : .regular))
            .lineLimit(2)
            .padding(.vertical, 5)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}
