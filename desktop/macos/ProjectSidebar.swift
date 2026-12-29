import AppKit
import SwiftUI

enum ProjectSidebarMode: Hashable {
    case contents, files
}

struct SidebarChapter: Identifiable, Sendable {
    let id: String
    let title: String
    /// A generated number shown before the title. It is not part of the
    /// title: renaming the chapter starts from the title alone.
    var number: String? = nil
    var position: ReadingPosition? = nil

    var numberedTitle: String { number.map { "\($0) \(title)" } ?? title }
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
    @State private var contentsCollapse = 0

    private var showsFiles: Bool { files != nil && (!showContents || mode == .files) }
    /// Retitles a chapter, renaming a file or folder named after it.
    var renameChapter: ((ReadingPosition, String) -> Void)? = nil
    var newChapterAfter: ((ReadingPosition) -> Void)? = nil
    /// New posts SUMMARY.md does not list yet, offered for adding.
    var outlineSync: OutlineSyncNotice? = nil
    /// Optional footer banner for folder knowledge base status and actions.
    var knowledgeBanner: AnyView? = nil

    var body: some View {
        VStack(spacing: 0) {
            topRow
            if let bookTitle, !showsFiles {
                bookHeader(bookTitle)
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
            if showContents, !showsFiles, let outlineSync {
                OutlineSyncNoticeView(notice: outlineSync)
            }
            if let knowledgeBanner {
                Divider()
                knowledgeBanner
            }
            if let name = bookTitle ?? files?.projectName {
                footer(name)
            }
        }
        .frame(minWidth: 200, idealWidth: 236, maxWidth: 300)
        .frame(maxHeight: .infinity, alignment: .topLeading)
        .background(Color(nsColor: .windowBackgroundColor))
    }

    /// Switches between the book's contents and its files, with the buttons
    /// that act on the one showing.
    private var topRow: some View {
        HStack(spacing: 2) {
            if showContents, files != nil {
                tab(.contents, title: words("Contents", "目录"), symbol: "list.bullet.indent")
                tab(.files, title: words("Project Files", "项目文件"), symbol: "folder")
            }
            Spacer(minLength: 4)
            if showsFiles, let files {
                files.actions
            } else if showContents {
                Button { contentsCollapse += 1 } label: {
                    Image(systemName: "arrow.down.right.and.arrow.up.left")
                        .font(.system(size: ReaderLook.size12))
                        .frame(width: 24, height: 24)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.borderless)
                .foregroundStyle(.secondary)
                .help(words("Collapse All", "全部收起"))
                .accessibilityLabel(words("Collapse All", "全部收起"))
                .disabled(contents.isEmpty)
            }
        }
        .padding(.horizontal, 8)
        .frame(height: 34)
    }

    private func tab(_ tab: ProjectSidebarMode, title: String, symbol: String) -> some View {
        let selected = mode == tab
        return Button { mode = tab } label: {
            Image(systemName: symbol)
                .font(.system(size: ReaderLook.size13, weight: selected ? .semibold : .regular))
                .frame(width: 30, height: 24)
                .background(.primary.opacity(selected ? 0.08 : 0), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .foregroundStyle(selected ? .primary : .secondary)
        .help(title)
        .accessibilityLabel(title)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    private func bookHeader(_ title: String) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Button {
                openChapter(ReadingPosition(chapter: "index.html", chapterTitle: title))
            } label: {
                Text(title)
                    .font(.headline)
                    .foregroundStyle(.primary)
                    .lineLimit(3)
                    .multilineTextAlignment(.leading)
            }
            .buttonStyle(.plain)
            .help(words("Open the start of the book", "打开图书首页"))
            .accessibilityHint(words("Opens the start of the book", "打开图书首页"))
            .disabled(isLoadingContents)
            if let bookSubtitle { Text(bookSubtitle).font(.subheadline).lineLimit(2) }
            if let bookAuthor { Text(bookAuthor).font(.caption).lineLimit(2) }
        }
        .foregroundStyle(.secondary)
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 15)
        .padding(.top, 2)
        .padding(.bottom, 8)
    }

    /// The book or folder this window shows, and the menu of the others open
    /// in its tabs, kept at the bottom as a library switcher.
    private func footer(_ name: String) -> some View {
        HStack(spacing: 4) {
            if let switchBook {
                Button(action: switchBook) {
                    footerLabel(name, switches: true)
                }
                .buttonStyle(.plain)
                .help(words("Switch Book", "切换书本"))
            } else {
                footerLabel(name, switches: false)
            }
            Spacer(minLength: 4)
            SettingsButton()
        }
        .padding(.leading, 10)
        .padding(.trailing, 7)
        .frame(height: 38)
        .overlay(alignment: .top) { Divider() }
    }

    private func footerLabel(_ name: String, switches: Bool) -> some View {
        HStack(spacing: 6) {
            if switches {
                Image(systemName: "chevron.up.chevron.down")
                    .font(.system(size: ReaderLook.size9, weight: .semibold))
                    .foregroundStyle(.secondary)
            }
            Text(name)
                .font(.callout.weight(.medium))
                .lineLimit(1)
                .truncationMode(.middle)
        }
        .padding(.horizontal, 6)
        .padding(.vertical, 4)
        .contentShape(Rectangle())
        .help(name)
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
            BookContentsView(chapters: contents, selectedChapter: selectedChapter, open: openChapter, keep: keepChapter,
                             rename: renameChapter, newChapterAfter: newChapterAfter, collapse: contentsCollapse)
        }
    }
}

private struct BookContentsView: View {
    let chapters: [SidebarChapter]
    let selectedChapter: String?
    let open: (ReadingPosition) -> Void
    let keep: ((String) -> Void)?
    let rename: ((ReadingPosition, String) -> Void)?
    let newChapterAfter: ((ReadingPosition) -> Void)?
    var collapse = 0
    @StateObject private var expansion = Expansion()
    @State private var renaming: String?
    @State private var draftTitle = ""
    @FocusState private var titleFocused: Bool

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
            .onChange(of: collapse) { _ in expansion.groups = [] }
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
                        .font(.system(size: ReaderLook.size9, weight: .semibold))
                        .frame(width: 18, height: 24)
                        .contentShape(Rectangle())
                }
                .accessibilityLabel(isExpanded ? words("Collapse \(chapter.title)", "收起\(chapter.title)") :
                    words("Expand \(chapter.title)", "展开\(chapter.title)"))
                .accessibilityValue(isExpanded ? words("Expanded", "已展开") : words("Collapsed", "已收起"))
            } else {
                Spacer().frame(width: 18)
            }
            if let position = chapter.position, renaming == chapter.id {
                titleField(chapter, position: position)
            } else if let position = chapter.position {
                Button { open(position) } label: {
                    chapterTitle(chapter.numberedTitle, selected: selected)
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
                    if let newChapterAfter {
                        Button(words("New Chapter After This One…", "在本章后新建章节…")) { newChapterAfter(position) }
                    }
                    if rename != nil {
                        Button(words("Rename", "重命名")) { beginRenaming(chapter) }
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
                chapterTitle(chapter.numberedTitle, selected: false)
                    .foregroundStyle(.secondary)
                    .accessibilityAddTraits(.isHeader)
            }
        }
        .buttonStyle(.plain)
        .padding(.leading, CGFloat(min(depth, 8)) * 13)
        .padding(.trailing, 6)
        .background(alignment: .leading) { IndentGuides(depth: min(depth, 8), origin: 9) }
        .background {
            if selected { RoundedRectangle(cornerRadius: ReaderLook.cornerMedium).fill(.tint.opacity(0.11)) }
        }
    }

    private func beginRenaming(_ chapter: SidebarChapter) {
        draftTitle = chapter.title
        renaming = chapter.id
        Task { @MainActor in titleFocused = true }
    }

    /// The row's title as a field, as in Finder: Return renames, Escape
    /// cancels, and clicking elsewhere keeps the new title.
    private func titleField(_ chapter: SidebarChapter, position: ReadingPosition) -> some View {
        TextField(words("Title", "标题"), text: $draftTitle)
            .textFieldStyle(.roundedBorder)
            .font(.callout)
            .focused($titleFocused)
            .onSubmit { finishRenaming(chapter, position: position) }
            .onExitCommand { renaming = nil }
            .onChange(of: titleFocused) { focused in
                if !focused, renaming == chapter.id { finishRenaming(chapter, position: position) }
            }
            .padding(.vertical, 2)
            .accessibilityLabel(words("Rename \(chapter.title)", "重命名\(chapter.title)"))
    }

    private func finishRenaming(_ chapter: SidebarChapter, position: ReadingPosition) {
        guard renaming == chapter.id else { return }
        renaming = nil
        let title = draftTitle.trimmingCharacters(in: .whitespacesAndNewlines)
        if !title.isEmpty, title != chapter.title { rename?(position, title) }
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

/// Opens the app's Settings window. From macOS 14 the window opens only
/// through SwiftUI's own action: the menu's action sent from code does nothing.
private struct SettingsButton: View {
    var body: some View {
        if #available(macOS 14, *) {
            Opener()
        } else {
            gear {
                NSApp.activate(ignoringOtherApps: true)
                NSApp.sendAction(Selector(("showPreferencesWindow:")), to: nil, from: nil)
            }
        }
    }

    @available(macOS 14, *)
    private struct Opener: View {
        @Environment(\.openSettings) private var openSettings

        var body: some View {
            SettingsButton.gear {
                NSApp.activate(ignoringOtherApps: true)
                openSettings()
            }
        }
    }

    fileprivate static func gear(_ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: "gearshape")
                .font(.system(size: ReaderLook.size13))
                .frame(width: 26, height: 26)
                .contentShape(Rectangle())
        }
        .buttonStyle(GearStyle())
        .help(words("Settings", "设置"))
        .accessibilityLabel(words("Settings", "设置"))
    }

    private func gear(_ action: @escaping () -> Void) -> some View { Self.gear(action) }

    /// A borderless button gives no sign it was pressed, and the Settings window can take
    /// a moment to appear, so the gear lights up under the pointer and darkens while pressed.
    private struct GearStyle: ButtonStyle {
        func makeBody(configuration: Configuration) -> some View {
            Label(configuration: configuration)
        }

        private struct Label: View {
            let configuration: Configuration
            @State private var hovering = false

            var body: some View {
                configuration.label
                    .foregroundStyle(hovering || configuration.isPressed ? .primary : .secondary)
                    .background(.primary.opacity(configuration.isPressed ? 0.14 : hovering ? 0.07 : 0),
                                in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                    .scaleEffect(configuration.isPressed ? 0.92 : 1)
                    .animation(ReaderLook.quick, value: configuration.isPressed)
                    .onHover { hovering = $0 }
            }
        }
    }
}
