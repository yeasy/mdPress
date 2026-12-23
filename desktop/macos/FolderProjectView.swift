import SwiftUI

struct FolderProjectView: View {
    let projectName: String
    let snapshot: FolderProjectSnapshot?
    let index: FolderProjectIndex?
    let isIndexing: Bool
    var issue: String? = nil
    let selectedFile: String?
    let openFile: (FolderProjectItem, FolderSearchHit?) -> Void
    let createMarkdown: () -> Void
    let canCreateMarkdown: Bool
    var createFolder: (() -> Void)? = nil
    var moveFile: ((FolderProjectItem) -> Void)? = nil
    /// Keeps a file open in a tab of its own rather than the preview tab.
    var keepFile: ((FolderProjectItem) -> Void)? = nil

    @ObservedObject var state: SidebarState

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let snapshot {
                searchField
                    .padding(.horizontal, 10)
                    .padding(.top, 4)
                    .padding(.bottom, 7)
                if let issue {
                    status(words("Folder notice", "文件夹提示"), detail: issue, icon: "exclamationmark.circle")
                }
                files(in: snapshot)
                indexStatus(in: snapshot)
            } else if let issue {
                status(words("Couldn’t open this folder", "无法打开文件夹"), detail: issue, icon: "exclamationmark.circle")
            } else {
                ProgressView(words("Opening folder…", "正在打开文件夹…"))
                    .controlSize(.small)
                    .padding(16)
            }
        }
        .frame(maxHeight: .infinity, alignment: .topLeading)
        .onAppear { state.reveal(selectedFile) }
        .onChange(of: selectedFile) { state.reveal($0) }
        .onChange(of: term.isEmpty) { cleared in
            if cleared { state.reveal(selectedFile) }
        }
        .task(id: searchKey) { await search() }
    }

    /// The buttons that act on the project's files, for the sidebar's top row.
    var actions: FolderProjectActions {
        FolderProjectActions(state: state, canCreateMarkdown: canCreateMarkdown, createMarkdown: createMarkdown,
                             createFolder: snapshot == nil ? nil : createFolder,
                             selectedFile: selectedItem == nil ? nil : selectedFile)
    }

    private var searchField: some View {
        HStack(spacing: 7) {
            Image(systemName: "magnifyingglass")
                .foregroundStyle(.secondary)
                .accessibilityHidden(true)
            TextField(words("Search Project", "搜索项目"), text: $state.query)
                .accessibilityLabel(words("Search file names and text", "搜索文件名和正文"))
                .textFieldStyle(.plain)
                .onSubmit {
                    if let first = currentResults?.first { openFile(first.item, first.hit) }
                }
            if !state.query.isEmpty {
                Button { state.query = "" } label: {
                    Image(systemName: "xmark.circle.fill")
                        .foregroundStyle(.secondary)
                }
                .buttonStyle(.plain)
                .accessibilityLabel(words("Clear search", "清除搜索"))
            }
        }
        .padding(7)
        .background(.primary.opacity(0.055), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
    }

    @ViewBuilder
    private func files(in snapshot: FolderProjectSnapshot) -> some View {
        if !term.isEmpty {
            if let matches = currentResults {
                filteredFiles(matches, snapshot: snapshot)
            } else {
                ProgressView()
                    .controlSize(.small)
                    .accessibilityLabel(words("Searching files", "正在搜索文件"))
                    .padding(.horizontal, 14)
                    .padding(.vertical, 7)
                Spacer(minLength: 0)
            }
        } else if snapshot.items.isEmpty {
            status(words("No files to show", "没有可显示的文件"), icon: "folder")
            Spacer(minLength: 0)
        } else {
            list {
                ForEach(state.visibleRows(in: snapshot.items)) { entry in
                    if entry.item.kind == .folder {
                        folderButton(entry.item, depth: entry.depth)
                    } else {
                        fileButton(entry.item, depth: entry.depth)
                    }
                }
            }
        }
    }

    @ViewBuilder
    private func filteredFiles(_ matches: [FolderProjectSearchMatch], snapshot: FolderProjectSnapshot) -> some View {
        let tables = matches.isEmpty && index?.isPartial == true ? snapshot.files.filter { $0.kind == .table } : []
        let current = selectedItem.flatMap { item in
            matches.contains(where: { $0.id == item.id }) || tables.contains(where: { $0.id == item.id }) ? nil : item
        }
        if matches.isEmpty {
            status(words("No matching files", "没有匹配的文件"), icon: "magnifyingglass")
            if !tables.isEmpty {
                status(words("Some text wasn't indexed", "部分正文未纳入索引"),
                       detail: words("Open a table below to search the full file.", "可打开下方表格，搜索完整文件。"),
                       icon: "tablecells")
            }
        }
        if current != nil || !matches.isEmpty || !tables.isEmpty {
            list {
                if let current {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(words("Current file outside search results", "当前文件不在搜索结果中"))
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .padding(.horizontal, 7)
                        fileButton(current, match: FolderProjectSearchMatch(item: current), depth: 0)
                    }
                }
                ForEach(matches) { match in
                    fileButton(match.item, match: match, depth: 0)
                }
                ForEach(tables) { file in
                    fileButton(file, match: FolderProjectSearchMatch(item: file), depth: 0)
                }
            }
        } else {
            Spacer(minLength: 0)
        }
    }

    private func list<Rows: View>(@ViewBuilder _ rows: @escaping () -> Rows) -> some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(spacing: 1, content: rows)
                    .padding(.horizontal, 7)
                    .padding(.bottom, 8)
            }
            .task(id: readyReveal) {
                guard !Task.isCancelled, let path = readyReveal else { return }
                proxy.scrollTo(path)
                state.pendingReveal = nil
            }
            .focusSection()
            .accessibilityLabel(words("Project files", "项目文件"))
        }
    }

    private func folderButton(_ item: FolderProjectItem, depth: Int) -> some View {
        let expanded = state.expanded.contains(item.relativePath)
        return Button { state.toggle(item.relativePath) } label: {
            HStack(spacing: 6) {
                Image(systemName: expanded ? "chevron.down" : "chevron.right")
                    .font(.system(size: ReaderLook.size9, weight: .semibold))
                    .frame(width: 9)
                    .accessibilityHidden(true)
                fileIcon("folder")
                Text(item.name)
                    .lineLimit(1)
            }
            .foregroundStyle(.primary)
            .modifier(FileRowLayout(depth: depth))
        }
        .buttonStyle(.plain)
        .help(item.relativePath)
        .accessibilityValue(expanded ? words("Expanded", "已展开") : words("Collapsed", "已收起"))
    }

    private func fileButton(_ item: FolderProjectItem, match: FolderProjectSearchMatch? = nil, depth: Int) -> some View {
        let active = item.relativePath == selectedFile
        return Button { openFile(item, match?.hit) } label: {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                fileIcon(symbol(for: item.kind))
                VStack(alignment: .leading, spacing: 2) {
                    Text(item.name)
                        .lineLimit(1)
                        .fontWeight(active ? .semibold : .regular)
                    if match != nil, item.relativePath != item.name {
                        Text(item.relativePath)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                    if let excerpt = match?.excerpt {
                        Text(excerpt)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .lineLimit(2)
                    }
                }
            }
            .padding(.leading, 15)
            .modifier(FileRowLayout(depth: depth))
            .background {
                if active { RoundedRectangle(cornerRadius: ReaderLook.cornerMedium).fill(.tint.opacity(0.11)) }
            }
            .foregroundStyle(.primary)
        }
        .buttonStyle(.plain)
        .simultaneousGesture(TapGesture(count: 2).onEnded { keepFile?(item) })
        .help(item.relativePath)
        .accessibilityAddTraits(active ? .isSelected : [])
        .id(item.id)
        .contextMenu {
            if let keepFile {
                Button(words("Open in New Tab", "在新标签中打开")) {
                    keepFile(item)
                    openFile(item, match?.hit)
                }
            }
            if item.kind == .markdown, let moveFile {
                Button(words("Move or Rename…", "移动或重命名…")) { moveFile(item) }
            }
        }
    }

    private func status(_ title: String, detail: String? = nil, icon: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Label(title, systemImage: icon)
                .font(.callout.weight(.medium))
            if let detail {
                Text(detail)
                    .font(.caption)
                    .lineLimit(3)
                    .fixedSize(horizontal: false, vertical: true)
                    .help(detail)
            }
        }
        .foregroundStyle(.secondary)
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
    }

    @ViewBuilder
    private func indexStatus(in snapshot: FolderProjectSnapshot) -> some View {
        if isIndexing || snapshot.isPartial || index?.isPartial == true {
            Divider()
            HStack(spacing: 7) {
                if isIndexing { ProgressView().controlSize(.mini) }
                Text(indexStatusLabel(in: snapshot))
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 9)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private func indexStatusLabel(in snapshot: FolderProjectSnapshot) -> String {
        if isIndexing {
            return words("Indexing text…", "正在索引正文…")
        }
        if snapshot.isPartial {
            return words("Some files couldn’t be listed", "有些文件无法显示")
        }
        return words("Some files aren’t searchable by text", "有些文件仅能按名称查找")
    }

    private func fileIcon(_ icon: String) -> some View {
        Image(systemName: icon)
            .font(.system(size: ReaderLook.size13))
            .frame(width: 15)
            .foregroundStyle(.secondary)
            .accessibilityHidden(true)
    }

    private func symbol(for kind: FolderProjectItem.Kind) -> String {
        switch kind {
        case .folder: "folder"
        case .markdown, .text: "doc.text"
        case .table: "tablecells"
        case .pdf: "doc.richtext"
        case .other: "doc"
        }
    }

    private var term: String { state.query.trimmingCharacters(in: .whitespacesAndNewlines) }
    private var selectedItem: FolderProjectItem? {
        selectedFile.flatMap { snapshot?.item(at: $0) }
    }
    private var readyReveal: String? {
        guard let path = state.pendingReveal, path == selectedItem?.id,
              term.isEmpty || currentResults != nil else { return nil }
        return path
    }
    private var searchKey: SearchKey {
        SearchKey(term: term, folderReady: snapshot != nil, indexID: index?.id)
    }
    private var currentResults: [FolderProjectSearchMatch]? {
        state.results?.key == searchKey ? state.results?.items : nil
    }

    private func search() async {
        let key = searchKey
        guard !key.term.isEmpty, let snapshot else { return }
        do {
            try await Task.sleep(nanoseconds: 120_000_000)
        } catch { return }
        let index = self.index
        let worker = Task.detached(priority: .userInitiated) {
            if let index { return index.search(key.term) }
            return snapshot.files.lazy.filter { $0.relativePath.localizedStandardContains(key.term) }
                .prefix(80).map { FolderProjectSearchMatch(item: $0) }
        }
        let results = await withTaskCancellationHandler(operation: { await worker.value }, onCancel: { worker.cancel() })
        guard !Task.isCancelled, key == searchKey else { return }
        state.results = (key, results)
    }

    fileprivate struct SearchKey: Equatable, Sendable {
        let term: String
        let folderReady: Bool
        let indexID: UUID?
    }

    final class SidebarState: ObservableObject {
        @Published fileprivate var query = ""
        @Published fileprivate var expanded: Set<String> = []
        @Published fileprivate var sortOrder = SortOrder(rawValue: UserDefaults.standard.string(forKey: SortOrder.preference) ?? "")
            ?? .ascending {
            didSet { UserDefaults.standard.set(sortOrder.rawValue, forKey: SortOrder.preference) }
        }
        @Published fileprivate var results: (key: SearchKey, items: [FolderProjectSearchMatch])?
        @Published fileprivate var pendingReveal: String?

        func reveal(_ relativePath: String?) {
            if let relativePath {
                var ancestors = expanded
                var parent = ""
                for part in relativePath.split(separator: "/").dropLast() {
                    parent += parent.isEmpty ? String(part) : "/\(part)"
                    ancestors.insert(parent)
                }
                if ancestors != expanded { expanded = ancestors }
            }
            pendingReveal = relativePath
        }

        func toggle(_ path: String) {
            if expanded.remove(path) == nil { expanded.insert(path) }
        }

        /// Opens a folder and the folders that hold it.
        func expand(folder path: String) {
            var opened = expanded
            var parent = ""
            for part in path.split(separator: "/") {
                parent += parent.isEmpty ? String(part) : "/\(part)"
                opened.insert(parent)
            }
            if opened != expanded { expanded = opened }
        }

        func collapseAll() {
            if !expanded.isEmpty { expanded = [] }
        }

        fileprivate func visibleRows(in items: [FolderProjectItem], depth: Int = 0) -> [VisibleFolderRow] {
            var rows: [VisibleFolderRow] = []
            appendRows(items, depth: depth, to: &rows)
            return rows
        }

        private func appendRows(_ items: [FolderProjectItem], depth: Int, to rows: inout [VisibleFolderRow]) {
            for item in sortOrder.sorted(items) {
                rows.append(VisibleFolderRow(item: item, depth: depth))
                if expanded.contains(item.relativePath), let children = item.children {
                    appendRows(children, depth: depth + 1, to: &rows)
                }
            }
        }
    }

    fileprivate struct VisibleFolderRow: Identifiable {
        let item: FolderProjectItem
        let depth: Int
        var id: String { item.relativePath }
    }

    private struct FileRowLayout: ViewModifier {
        let depth: Int
        @State private var hovering = false

        func body(content: Content) -> some View {
            content
                .font(.callout)
                .padding(.leading, CGFloat(min(depth, 8)) * 13)
                .padding(.vertical, 5)
                .padding(.horizontal, 7)
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
                .background(alignment: .leading) { IndentGuides(depth: min(depth, 8), origin: 7 + 4.5) }
                .background {
                    if hovering { RoundedRectangle(cornerRadius: ReaderLook.cornerMedium).fill(.primary.opacity(0.045)) }
                }
                .onHover { hovering = $0 }
        }
    }
}

/// Thin lines under a nested row, one for each folder or part that holds it,
/// lined up with that folder's disclosure arrow so the nesting reads at a
/// glance.
struct IndentGuides: View {
    let depth: Int
    /// Where the first line sits: the middle of a top-level arrow.
    let origin: CGFloat
    var step: CGFloat = 13

    var body: some View {
        ZStack(alignment: .leading) {
            ForEach(0..<depth, id: \.self) { level in
                Rectangle()
                    .fill(.primary.opacity(0.1))
                    .frame(width: 1)
                    .offset(x: origin + CGFloat(level) * step)
            }
        }
        .frame(maxHeight: .infinity)
        // Bridge the gap between rows so the lines run unbroken.
        .padding(.vertical, -0.5)
        .accessibilityHidden(true)
    }
}

extension FolderProjectView {
    enum SortOrder: String, Hashable {
        case ascending, descending
        static let preference = "projectFiles.sortOrder"

        /// Folders stay ahead of files; Z to A reverses the names within each.
        func sorted(_ items: [FolderProjectItem]) -> [FolderProjectItem] {
            guard self == .descending else { return items }
            return items.sorted { a, b in
                if (a.kind == .folder) != (b.kind == .folder) { return a.kind == .folder }
                return a.name.localizedStandardCompare(b.name) == .orderedDescending
            }
        }
    }
}

/// The buttons that act on a project's files.
struct FolderProjectActions: View {
    @ObservedObject var state: FolderProjectView.SidebarState
    let canCreateMarkdown: Bool
    let createMarkdown: () -> Void
    let createFolder: (() -> Void)?
    let selectedFile: String?

    var body: some View {
        HStack(spacing: 1) {
            actionButton(words("New Markdown File…", "新建 Markdown 文件…"), symbol: "square.and.pencil",
                         enabled: canCreateMarkdown, action: createMarkdown)
            if let createFolder {
                actionButton(words("New Folder…", "新建文件夹…"), symbol: "folder.badge.plus",
                             enabled: true, action: createFolder)
            }
            Menu {
                Picker(words("Sort Files", "文件排序"), selection: $state.sortOrder) {
                    Text(words("Name (A to Z)", "名称（A 到 Z）")).tag(FolderProjectView.SortOrder.ascending)
                    Text(words("Name (Z to A)", "名称（Z 到 A）")).tag(FolderProjectView.SortOrder.descending)
                }
                .pickerStyle(.inline)
            } label: {
                Image(systemName: "arrow.up.arrow.down")
                    .font(.system(size: ReaderLook.size12))
            }
            .menuStyle(.borderlessButton)
            .menuIndicator(.hidden)
            .tint(.secondary)
            .frame(width: 24, height: 24)
            .help(words("Sort Files", "文件排序"))
            .accessibilityLabel(words("Sort Files", "文件排序"))
            actionButton(words("Collapse All Folders", "收起全部文件夹"), symbol: "arrow.down.right.and.arrow.up.left",
                         enabled: !state.expanded.isEmpty, action: state.collapseAll)
            actionButton(words("Reveal Current File", "定位当前文件"), symbol: "scope",
                         enabled: selectedFile != nil) { state.reveal(selectedFile) }
        }
        .foregroundStyle(.secondary)
    }

    private func actionButton(_ title: String, symbol: String, enabled: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(.system(size: ReaderLook.size12))
                .frame(width: 24, height: 24)
                .contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
        .disabled(!enabled)
        .help(title)
        .accessibilityLabel(title)
    }
}
