import SwiftUI

/// Whether, and how gently, the app prepares a book's knowledge (its section
/// graph, the assistant's passages, the Graph's concepts) in the background.
enum BookKnowledgePreparation {
    static let preference = "prepareBookKnowledge"
    /// How long the reader gets to settle before each step starts.
    static let settleDelay: Duration = .milliseconds(1200)

    static var isEnabled: Bool {
        UserDefaults.standard.object(forKey: preference) as? Bool ?? true
    }

    /// Whether the Mac has room for the steps beyond the section graph:
    /// not in Low Power Mode and not running hot.
    static var canDoMoreWork: Bool {
        let info = ProcessInfo.processInfo
        return !info.isLowPowerModeEnabled && info.thermalState.rawValue < ProcessInfo.ThermalState.serious.rawValue
    }
}

/// Keeps the Section Relations panel in step with the reader. The book's
/// section graph is built once per built book, off the main thread, and can
/// be prepared in the background before the panel opens; finding one
/// section's relations in it takes a few milliseconds.
@MainActor
final class SectionRelations: ObservableObject {
    enum State: Equatable {
        case loading
        case ready(BookSectionGraph.Relations)
        case outsideBook
        case unavailable(String)
    }

    @Published private(set) var state: State = .loading
    private(set) var directory: URL?
    private var graph: BookSectionGraph?
    private var failure: String?
    private var position: ReadingPosition?
    private var isFollowing = false
    private var buildTask: Task<Void, Never>?

    /// Whether the graph for `directory` is built, or failed to build.
    func isPrepared(for directory: URL) -> Bool {
        self.directory == directory && (graph != nil || failure != nil)
    }

    /// Builds the graph of the book at `directory` if it isn't built yet.
    func prepare(_ directory: URL) {
        guard directory != self.directory else { return }
        self.directory = directory
        failure = nil
        buildTask?.cancel()
        // The last book's graph answers until the new one is ready, so a
        // rebuild after a save doesn't flash the panel empty.
        buildTask = Task { [weak self] in
            let result = await Task.detached(priority: .utility) { () -> Result<BookSectionGraph, Error> in
                Result { try BookSectionGraph.build(in: directory) }
            }.value
            guard let self, !Task.isCancelled, self.directory == directory else { return }
            buildTask = nil
            switch result {
            case .success(let graph):
                self.graph = graph
            case .failure(let error):
                graph = nil
                failure = (error as? CocoaError)?.code == .fileReadTooLarge
                    ? words("This book is too large to map its sections.", "这本书太大，无法分析各节之间的关系。")
                    : words("This book’s sections couldn’t be read.", "无法读取这本书的章节。")
            }
            if isFollowing { show() }
        }
    }

    /// Follows the reader to `position` in the book built at `directory`.
    func follow(_ position: ReadingPosition?, in directory: URL) {
        self.position = position
        isFollowing = true
        prepare(directory)
        show()
    }

    /// Stops following the reader; the graph stays ready for next time.
    func pause() {
        isFollowing = false
    }

    /// Lets go of the book, as when it closes.
    func stop() {
        buildTask?.cancel()
        buildTask = nil
        directory = nil
        graph = nil
        failure = nil
        position = nil
        isFollowing = false
        state = .loading
    }

    private func show() {
        if let failure, graph == nil {
            state = .unavailable(failure)
            return
        }
        guard let graph else {
            if case .ready = state {} else { state = .loading }
            return
        }
        guard let position, let section = graph.section(for: position) else {
            state = .outsideBook
            return
        }
        if case .ready(let current) = state, current.section == section, shownRevision == graph.revision { return }
        shownRevision = graph.revision
        state = .ready(graph.relations(for: section))
    }

    private var shownRevision: UUID?
}

struct SectionRelationsPanel: View {
    @ObservedObject var relations: SectionRelations
    let highlights: [ReaderNote]
    let open: (ReadingPosition) -> Void
    let openHighlight: (ReaderNote) -> Void
    let close: () -> Void
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 10) {
                Text(words("Section Relations", "本节关系"))
                    .font(.headline)
                    .accessibilityAddTraits(.isHeader)
                Spacer()
                Button(action: close) { Image(systemName: "xmark") }
                    .buttonStyle(.borderless)
                    .accessibilityLabel(words("Close Section Relations", "关闭本节关系"))
            }
            .padding(.horizontal, 14)
            .padding(.top, 12)
            .padding(.bottom, 8)
            Divider()
            content
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
        .frame(width: 280)
        .frame(maxHeight: .infinity, alignment: .topLeading)
        .background(Color(nsColor: .controlBackgroundColor))
    }

    @ViewBuilder
    private var content: some View {
        switch relations.state {
        case .loading:
            HStack(spacing: 8) {
                ProgressView().controlSize(.small)
                Text(words("Reading the book’s sections…", "正在分析本书各节…")).foregroundStyle(.secondary)
            }
            .font(.callout)
            .padding(14)
        case .outsideBook:
            message(words("Scroll to a chapter to see what it connects to.", "滚动到某一章，即可看到它与全书的联系。"))
        case .unavailable(let reason):
            message(reason)
        case .ready(let found):
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    Text(found.section.place)
                        .font(.callout.weight(.semibold))
                        .fixedSize(horizontal: false, vertical: true)
                        .accessibilityLabel(words("Current section: \(found.section.place)", "当前小节：\(found.section.place)"))
                    let chapterHighlights = highlights.filter { $0.target.position.chapter == found.section.chapter }
                    if found.isEmpty && chapterHighlights.isEmpty {
                        Text(words("Nothing in the book links to or names this section yet, and no other chapter covers the same ground.",
                                   "书中还没有其他地方链接或提到这一节，也没有内容相近的其他章节。"))
                            .font(.callout)
                            .foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    group(words("Links to this section", "引用本节"), found.incoming) { reference in
                        row(reference.section.place, detail: reference.context) { open(reference.section.position) }
                    }
                    group(words("Links to this chapter", "引用本章"), found.incomingToChapter) { reference in
                        row(reference.section.place, detail: reference.context) { open(reference.section.position) }
                    }
                    group(words("This section links to", "本节链接到"), found.outgoing) { reference in
                        row(reference.section.place, detail: nil) { open(reference.section.position) }
                    }
                    group(words("Named but not linked", "提到但未链接"), found.mentions,
                          help: words("Chapters and sections this text names without a link to them.",
                                      "这一节的文字提到了这些章节，但没有加链接。")) { mention in
                        row(mention.target.place, detail: mention.excerpt) { open(mention.target.position) }
                    }
                    group(words("Related sections", "相关小节"), found.related,
                          help: words("Sections in other chapters that share the most words with this one.",
                                      "其他章节中与这一节用词最接近的小节。")) { related in
                        row(related.section.place, detail: reason(related)) { open(related.section.position) }
                    }
                    group(words("Your highlights in this chapter", "本章的高亮"), chapterHighlights) { note in
                        row(note.target.quote, detail: note.body.isEmpty ? nil : note.body) { openHighlight(note) }
                    }
                }
                .padding(14)
                .id(found.section.id)
                .transition(.opacity)
            }
            .animation(reduceMotion ? nil : .easeOut(duration: 0.16), value: found.section.id)
        }
    }

    private func message(_ text: String) -> some View {
        Text(text)
            .font(.callout)
            .foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
            .padding(14)
    }

    private func reason(_ related: BookSectionGraph.Related) -> String {
        related.shared.isEmpty ? words("Similar wording", "内容相近")
            : words("Both cover \(related.shared.joined(separator: ", "))", "都讲到 \(related.shared.joined(separator: "、"))")
    }

    @ViewBuilder
    private func group<Item: Identifiable, Row: View>(_ title: String, _ items: [Item], help: String? = nil,
                                                      @ViewBuilder row: @escaping (Item) -> Row) -> some View {
        if !items.isEmpty {
            RelationGroup(title: title, items: items, help: help, row: row)
        }
    }

    private func row(_ title: String, detail: String?, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            VStack(alignment: .leading, spacing: 3) {
                Text(title).font(.callout).lineLimit(2)
                if let detail, !detail.isEmpty {
                    Text(detail).font(.caption).foregroundStyle(.secondary).lineLimit(2)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.vertical, 6)
            .padding(.horizontal, 8)
            .contentShape(Rectangle())
        }
        .buttonStyle(RelationRowStyle())
        .help(words("Go to \(title)", "前往：\(title)"))
    }
}

/// A titled list that shows its first few rows and the rest on request.
private struct RelationGroup<Item: Identifiable, Row: View>: View {
    private static var visibleRows: Int { 4 }
    let title: String
    let items: [Item]
    let help: String?
    @ViewBuilder let row: (Item) -> Row
    @State private var expanded = false

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack {
                Text(title).font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                Spacer()
                Text("\(items.count)").font(.caption.monospacedDigit()).foregroundStyle(.tertiary)
            }
            .padding(.horizontal, 8)
            .padding(.bottom, 2)
            .help(help ?? "")
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(.isHeader)
            ForEach(expanded ? items : Array(items.prefix(Self.visibleRows))) { row($0) }
            if items.count > Self.visibleRows {
                Button(expanded ? words("Show Fewer", "收起") : words("Show All \(items.count)", "显示全部 \(items.count) 项")) {
                    expanded.toggle()
                }
                .buttonStyle(.borderless)
                .font(.caption)
                .padding(.horizontal, 8)
                .padding(.top, 2)
            }
        }
    }
}

private struct RelationRowStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .background(.primary.opacity(configuration.isPressed ? 0.1 : 0.04), in: RoundedRectangle(cornerRadius: 7))
    }
}
