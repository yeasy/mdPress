import AppKit
import SwiftUI

struct QuickOpenResult: Sendable, Identifiable {
    enum Scope: CaseIterable, Sendable {
        case all, files, chapters, text

        var title: String {
            switch self {
            case .all: words("All", "全部")
            case .files: words("Files", "文件")
            case .chapters: words("Chapters", "章节")
            case .text: words("Text", "正文")
            }
        }
    }

    enum Target: Sendable {
        case file(FolderProjectSearchMatch)
        case chapter(Chapter)
    }

    struct Chapter: Sendable {
        let file: String
        let anchor: String?
        let title: String
        let section: String?
    }

    let id: String
    let title: String
    let detail: String?
    let symbol: String
    let target: Target

    var canEdit: Bool {
        if case .file(let match) = target { return match.item.kind == .markdown }
        return false
    }

    var location: String {
        switch target {
        case .file(let match): return match.item.relativePath
        case .chapter(let chapter): return [chapter.title, chapter.section].compactMap { $0 }.joined(separator: " › ")
        }
    }

    struct BookEntry: Decodable, Sendable {
        let t: String
        let f: String?
        let s: String?
        let i: Int?
        let h: String?
    }

    static func chapters(in directory: URL) -> [BookEntry] {
        let url = directory.appendingPathComponent("search-index.json")
        let limit = 32 * 1024 * 1024
        guard let file = try? FileHandle(forReadingFrom: url) else { return [] }
        defer { try? file.close() }
        guard let data = try? file.read(upToCount: limit + 1), data.count <= limit,
              let entries = try? JSONDecoder().decode([BookEntry].self, from: data) else { return [] }
        return entries
    }

    static func search(_ query: String, files: [FolderProjectItem], index: FolderProjectIndex?,
                       chapters: [BookEntry], currentFile: String?, scope: Scope = .all) -> [Self] {
        let tokens = fold(query).split(whereSeparator: \.isWhitespace).map(String.init)
        let phrase = tokens.joined(separator: " ")
        if scope == .text {
            return Array((index?.search(query, textOnly: true) ?? []).lazy.map(fileResult).prefix(60))
        }
        var names = Array(repeating: [Self](), count: 3)
        for (position, file) in (scope == .chapters ? [] : files).enumerated() {
            if position.isMultiple(of: 64), Task.isCancelled { return [] }
            let title = fold(file.name)
            let path = fold(file.relativePath)
            let rank: Int
            if tokens.isEmpty { rank = file.relativePath == currentFile ? 0 : 2 }
            else if title == phrase || fold((file.name as NSString).deletingPathExtension) == phrase { rank = 0 }
            else if title.hasPrefix(phrase) { rank = 1 }
            else if tokens.allSatisfy({ path.contains($0) }) { rank = 2 }
            else { continue }
            if names[rank].count < 40 {
                names[rank].append(fileResult(.init(item: file)))
            }
        }
        if scope == .files || (scope == .all && tokens.isEmpty && !files.isEmpty) {
            return Array(names.flatMap { $0 }.prefix(tokens.isEmpty ? 24 : 60))
        }

        var sections: [Self] = []
        for (position, entry) in chapters.enumerated() {
            if position.isMultiple(of: 64), Task.isCancelled { return [] }
            if sections.count == 40 { break }
            if tokens.isEmpty && entry.f == nil { continue }
            let parent = entry.i.flatMap { chapters.indices.contains($0) ? chapters[$0] : nil }
            guard let chapter = entry.f ?? parent?.f,
                  tokens.allSatisfy({ fold(entry.t + " " + (parent?.t ?? "")).contains($0) }) else { continue }
            let anchor = entry.h.flatMap { $0.isEmpty ? nil : $0 }
            guard entry.f != nil || anchor != nil else { continue }
            sections.append(.init(id: "chapter:\(position)", title: entry.t, detail: parent?.t,
                                  symbol: anchor == nil ? "book.closed" : "number",
                                  target: .chapter(Chapter(file: chapter, anchor: anchor, title: parent?.t ?? entry.t,
                                                           section: anchor == nil ? nil : entry.t))))
        }

        if scope == .chapters { return sections }
        let matchingNames = names.flatMap { $0 }
        let alreadyListed = Set(matchingNames.map(\.id))
        let passages = (index?.search(query) ?? []).map(fileResult).filter { !alreadyListed.contains($0.id) }
        return Array((names[0] + names[1] + sections + names[2] + passages).prefix(60))
    }

    private static func fileResult(_ match: FolderProjectSearchMatch) -> Self {
        let path = match.item.relativePath != match.item.name ? match.item.relativePath : nil
        return .init(id: "file:" + match.item.id, title: match.item.name, detail: match.excerpt ?? path,
                     symbol: match.item.kind == .markdown ? "doc.text" : "doc", target: .file(match))
    }

    private static func fold(_ value: String) -> String {
        value.folding(options: FolderSearchHit.options, locale: .current)
    }
}

struct QuickOpenView: View {
    let snapshot: FolderProjectSnapshot?
    let index: FolderProjectIndex?
    let isIndexing: Bool
    let readerDirectory: URL?
    let currentFile: String?
    let finish: (QuickOpenResult, Bool) -> Void

    @Environment(\.dismiss) private var dismiss
    @StateObject private var state = SearchState()

    private final class SearchState: ObservableObject {
        @Published var query = ""
        @Published var scope = QuickOpenResult.Scope.all
        @Published var chapters: [QuickOpenResult.BookEntry] = []
        @Published var results: [QuickOpenResult] = []
        @Published var selection: String?
        @Published var completedSearch: SearchKey?
    }

    private struct SearchKey: Equatable {
        let query: String
        let scope: QuickOpenResult.Scope
        let index: UUID?
        let count: Int
        let chapterCount: Int
    }

    private var searchKey: SearchKey {
        SearchKey(query: state.query, scope: state.scope, index: index?.id,
                  count: snapshot?.files.count ?? 0, chapterCount: state.chapters.count)
    }

    private var selected: QuickOpenResult? {
        guard state.completedSearch == searchKey else { return nil }
        return state.results.first { $0.id == state.selection }
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 9) {
                Image(systemName: "magnifyingglass").foregroundStyle(.secondary).accessibilityHidden(true)
                QuickOpenField(text: $state.query, move: moveSelection, submit: open)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 11)
            Picker(words("Search Scope", "搜索范围"), selection: $state.scope) {
                ForEach(QuickOpenResult.Scope.allCases, id: \.self) { scope in
                    Text(scope.title).tag(scope)
                }
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .padding(.horizontal, 16)
            .padding(.bottom, 10)
            Divider()
            if state.results.isEmpty {
                Text(emptyMessage)
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollViewReader { scroll in
                    List(state.results, selection: $state.selection) { result in
                        Label {
                            VStack(alignment: .leading, spacing: 3) {
                                Text(result.title).lineLimit(1)
                                if let detail = result.detail {
                                    Text(detail).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                                }
                            }
                        } icon: {
                            Image(systemName: result.symbol).foregroundStyle(.secondary)
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .tag(result.id)
                        .id(result.id)
                        .padding(.vertical, 3)
                        .contentShape(Rectangle())
                        .help(result.location)
                        .onTapGesture(count: 2) {
                            if state.completedSearch == searchKey { finish(result, false) }
                        }
                    }
                    .listStyle(.plain)
                    .onReceive(state.$selection) { id in
                        if let id { scroll.scrollTo(id) }
                    }
                }
            }
            Divider()
            HStack {
                Button(words("Cancel", "取消")) { dismiss() }.keyboardShortcut(.cancelAction)
                if let indexMessage {
                    Text(indexMessage).font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                Button { open(true) } label: {
                    HStack(spacing: 6) {
                        Text(words("Edit Source", "编辑源码"))
                        Text("⌘↩").foregroundStyle(.secondary).accessibilityHidden(true)
                    }
                }
                .keyboardShortcut(.return, modifiers: .command)
                .disabled(selected?.canEdit != true)
                Button(words("Open", "打开")) { open(false) }
                    .keyboardShortcut(.defaultAction)
                    .disabled(selected == nil)
            }
            .padding(12)
        }
        .frame(width: 520, height: 385)
        .task(id: readerDirectory) {
            guard let readerDirectory else { return }
            let loader = Task.detached(priority: .userInitiated) { QuickOpenResult.chapters(in: readerDirectory) }
            let parsed = await loader.value
            if !Task.isCancelled { state.chapters = parsed }
        }
        .task(id: searchKey) {
            let key = searchKey
            let query = state.query
            let scope = state.scope
            let files = snapshot?.files ?? []
            let index = self.index
            let chapters = state.chapters
            let current = currentFile
            let worker = Task.detached(priority: .userInitiated) {
                QuickOpenResult.search(query, files: files, index: index, chapters: chapters, currentFile: current, scope: scope)
            }
            let matches = await withTaskCancellationHandler { await worker.value } onCancel: { worker.cancel() }
            guard !Task.isCancelled else { return }
            // A new query should open the best match on Return. Preserve the
            // user's row when the index finishes loading for the same query.
            let changed = state.completedSearch?.query != key.query || state.completedSearch?.scope != key.scope
            state.results = matches
            state.completedSearch = key
            if changed || !matches.contains(where: { $0.id == state.selection }) { state.selection = matches.first?.id }
        }
    }

    private var emptyMessage: String {
        if state.query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return state.scope == .text ? words("Type to search the project text", "输入关键词搜索项目正文")
                : words("No items available", "暂无可打开的内容")
        }
        return words("No matches in this scope", "当前范围内没有匹配项")
    }

    private var indexMessage: String? {
        guard state.scope == .all || state.scope == .text else { return nil }
        if isIndexing { return words("Indexing text…", "正在索引正文…") }
        if snapshot?.isPartial == true || index?.isPartial == true {
            return words("Some files aren’t indexed", "部分文件未纳入正文索引")
        }
        return nil
    }

    private func moveSelection(_ step: Int) {
        guard let index = state.results.firstIndex(where: { $0.id == state.selection }) else { return }
        state.selection = state.results[min(state.results.count - 1, max(0, index + step))].id
    }

    private func open(_ edit: Bool) {
        guard let selected, !edit || selected.canEdit else { return }
        finish(selected, edit)
    }
}

struct QuickOpenField: NSViewRepresentable {
    @Binding var text: String
    let move: (Int) -> Void
    let submit: (Bool) -> Void
    var placeholder = words("Search the project…", "搜索项目…")

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeNSView(context: Context) -> NSTextField {
        let field = SearchField(string: text)
        field.placeholderString = placeholder
        field.setAccessibilityLabel(field.placeholderString)
        field.isBezeled = false
        field.drawsBackground = false
        field.delegate = context.coordinator
        return field
    }

    func updateNSView(_ field: NSTextField, context: Context) {
        context.coordinator.view = self
        if field.stringValue != text { field.stringValue = text }
    }

    private final class SearchField: NSTextField {
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            guard let window else { return }
            DispatchQueue.main.async { [weak self, weak window] in
                guard let self, let window, self.window === window else { return }
                window.makeFirstResponder(self)
            }
        }
    }

    final class Coordinator: NSObject, NSTextFieldDelegate {
        var view: QuickOpenField

        init(_ view: QuickOpenField) { self.view = view }

        func controlTextDidChange(_ notification: Notification) {
            if let field = notification.object as? NSTextField { view.text = field.stringValue }
        }

        func control(_ control: NSControl, textView: NSTextView, doCommandBy selector: Selector) -> Bool {
            if textView.hasMarkedText() { return false }
            switch selector {
            case #selector(NSResponder.moveUp(_:)): view.move(-1)
            case #selector(NSResponder.moveDown(_:)): view.move(1)
            case #selector(NSResponder.insertNewline(_:)): view.submit(NSApp.currentEvent?.modifierFlags.contains(.command) == true)
            default: return false
            }
            return true
        }
    }
}
