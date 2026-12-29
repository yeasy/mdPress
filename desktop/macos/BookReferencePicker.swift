import SwiftUI

struct BookReferenceList: Decodable, Sendable {
    struct Target: Decodable, Identifiable, Sendable {
        enum Kind: String, Decodable { case chapter, section, figure, table }
        let file, chapter, title, anchor, label: String
        let kind: Kind
        var id: String { file + "\n" + kind.rawValue + "\n" + anchor }
        var displayTitle: String { title.isEmpty ? anchor : title }
        var symbol: String {
            switch kind {
            case .chapter: return "book.closed"
            case .section: return "number"
            case .figure: return "photo"
            case .table: return "tablecells"
            }
        }

        /// Preserve the original Markdown paths. Only figures and tables use
        /// the book's automatic numbering, so later edits can renumber them.
        func markdown(from source: String) -> String {
            if kind == .figure || kind == .table { return "{{ref:\(anchor)}}" }
            let allowed = CharacterSet.alphanumerics.union(CharacterSet(charactersIn: "-._~/"))
            func encoded(_ string: String) -> String {
                string.addingPercentEncoding(withAllowedCharacters: allowed) ?? string
            }
            var destination = ""
            if source != file || anchor.isEmpty {
                let relative = BookLinkSuggestions.destination(from: source, to: file)
                destination = encoded(relative.hasPrefix("<") && relative.hasSuffix(">") ?
                                      String(relative.dropFirst().dropLast()) : relative)
            }
            if !anchor.isEmpty { destination += "#" + encoded(anchor) }
            let literal = displayTitle.replacingOccurrences(of: "\\", with: #"\\"#)
                .replacingOccurrences(of: "[", with: #"\["#).replacingOccurrences(of: "]", with: #"\]"#)
            return "[\(literal)](\(destination))"
        }
    }

    let items: [Target]
    let partial: Bool

    func search(_ query: String) -> [Target] {
        let terms = query.split(whereSeparator: \.isWhitespace)
        return Array(items.lazy.filter { target in
            guard !terms.isEmpty else { return true }
            let text = [target.title, target.anchor, target.label, target.chapter, target.file].joined(separator: " ")
            return terms.allSatisfy { text.localizedStandardContains(String($0)) }
        }.prefix(80))
    }
}

extension DesktopExport {
    func bookReferences(project: URL, file: String, text: String) async throws -> BookReferenceList {
        let data = try await publishingCommand("references", project: project, request: ["file": file, "text": text])
        return try JSONDecoder().decode(BookReferenceList.self, from: data)
    }
}

@MainActor
struct BookReferenceRequest: Identifiable {
    let id = UUID()
    let folder: FolderSession
    let file: String
    let executable: URL

    func currentText() async -> String? {
        guard folder.selected?.id == file, await folder.synchronizeActiveEditor(),
              folder.selected?.id == file, !folder.hasDiskConflict, !folder.diskVersionMissing else { return nil }
        return folder.markdownDraft?.text
    }

    func insert(_ target: BookReferenceList.Target, into original: String) async -> Bool {
        guard await currentText() == original, folder.snapshot?.fileURL(for: target.file) != nil else { return false }
        let markdown = target.markdown(from: file)
        if folder.usesNativeMarkdownEditor { return folder.sourceActions.insertMarkdown(markdown, in: file) }
        return await folder.liveActions.insertMarkdown(markdown, in: file)
    }
}

struct BookReferencePicker: View {
    let request: BookReferenceRequest
    @Environment(\.dismiss) private var dismiss
    @State private var references: BookReferenceList?
    @State private var original = ""
    @State private var query = ""
    @State private var selection: String?
    @State private var matches: [BookReferenceList.Target] = []
    @State private var errorMessage: String?
    @State private var inserting = false

    private var selected: BookReferenceList.Target? { matches.first { $0.id == selection } }

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                QuickOpenField(text: $query, move: move, submit: { _ in insert() },
                               placeholder: words("Find a chapter, section, figure or table…", "搜索章节、小节、图或表…"))
            }
            .padding(14)
            Divider()
            if let errorMessage {
                Text(errorMessage).foregroundStyle(.secondary).frame(maxHeight: .infinity)
            } else if references == nil {
                ProgressView(words("Reading the outline…", "正在读取目录…")).frame(maxHeight: .infinity)
            } else if matches.isEmpty {
                Text(words("No matching references", "没有匹配的引用")).foregroundStyle(.secondary).frame(maxHeight: .infinity)
            } else {
                ScrollViewReader { proxy in
                    List(matches, selection: $selection) { target in
                        Label {
                            VStack(alignment: .leading, spacing: 3) {
                                Text([target.label, target.displayTitle].filter { !$0.isEmpty }.joined(separator: "  "))
                                    .lineLimit(1)
                                Text(target.kind == .chapter ? target.file : target.chapter + " · " + target.file)
                                    .font(.caption).foregroundStyle(.secondary).lineLimit(1)
                            }
                        } icon: { Image(systemName: target.symbol) }
                        .tag(target.id)
                        .simultaneousGesture(TapGesture(count: 2).onEnded { selection = target.id; insert() })
                    }
                    .onChange(of: selection) { value in if let value { proxy.scrollTo(value) } }
                }
            }
            Divider()
            HStack {
                if references?.partial == true {
                    Text(words("Some chapters are unavailable. Showing links only.", "部分章节无法读取，仅显示章节和小节。"))
                        .font(.caption).foregroundStyle(.secondary)
                } else if let selected {
                    Text(verbatim: selected.markdown(from: request.file)).font(.caption.monospaced())
                        .lineLimit(1).truncationMode(.middle).foregroundStyle(.secondary)
                }
                Spacer()
                Button(words("Cancel", "取消")) { dismiss() }.keyboardShortcut(.cancelAction).disabled(inserting)
                Button(words("Insert Reference", "插入引用"), action: insert)
                    .keyboardShortcut(.defaultAction).disabled(selected == nil || inserting || errorMessage != nil)
            }
            .padding(12)
        }
        .frame(width: 530, height: 395)
        .interactiveDismissDisabled(inserting)
        .onChange(of: query) { _ in search() }
        .task {
            guard let text = await request.currentText() else { errorMessage = retry; return }
            original = text
            let engine = DesktopExport(executable: request.executable)
            do {
                references = try await engine.bookReferences(project: request.folder.root, file: request.file, text: text)
                search()
            } catch {
                errorMessage = words("Couldn’t read the book. Check its outline and try again.", "无法读取图书，请检查目录后重试。")
            }
        }
    }

    private var retry: String { words("The draft changed. Reopen Insert Reference.", "文稿已变化，请重新打开「插入引用」。") }

    private func search() {
        matches = references?.search(query) ?? []
        selection = matches.first?.id
    }

    private func move(_ delta: Int) {
        guard !matches.isEmpty else { return }
        let index = matches.firstIndex { $0.id == selection } ?? 0
        selection = matches[max(0, min(matches.count - 1, index + delta))].id
    }

    private func insert() {
        guard let selected, !inserting, errorMessage == nil else { return }
        inserting = true
        Task {
            if await request.insert(selected, into: original) { dismiss() }
            else { errorMessage = retry; inserting = false }
        }
    }
}
