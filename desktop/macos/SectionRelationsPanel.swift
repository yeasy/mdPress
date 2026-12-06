import AppKit
import Combine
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
            let worker = Task.detached(priority: .utility) { () -> Result<BookSectionGraph, Error> in
                Result { try BookSectionGraph.build(in: directory) }
            }
            let result = await withTaskCancellationHandler { await worker.value } onCancel: { worker.cancel() }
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
    @ObservedObject var wiki: BookWikiKeeper
    let highlights: [ReaderNote]
    /// The AI model that writes knowledge pages, such as "Claude · claude-sonnet", if one is set up.
    var model: String? = nil
    let open: (ReadingPosition) -> Void
    var openPassage: (BookPassageIndex.Match) -> Void = { _ in }
    var writePages: ([BookWiki.Chapter]) -> Void = { _ in }
    let openHighlight: (ReaderNote) -> Void
    let close: () -> Void
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var confirmsPages = false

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
            if model != nil, wiki.chapterCount > 0 { pagesBar }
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
                    if let page = wiki.page(for: found.section.chapter) {
                        knowledge(page, current: found.section)
                            .transition(.opacity)
                    }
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
            .animation(reduceMotion ? nil : .easeOut(duration: 0.25), value: wiki.wiki)
        }
    }

    // MARK: - Knowledge pages

    /// The chapter's AI-written summary and concept notes, each sentence
    /// opening the passage it comes from.
    @ViewBuilder
    private func knowledge(_ page: BookWiki.ChapterPage, current: BookSectionGraph.Section) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            aiHeader(words("Chapter summary", "本章摘要"),
                     help: words("Written by \(page.model) from this chapter’s text. Click a sentence to read where it comes from.",
                                 "由 \(page.model) 根据本章正文写成。点击句子可前往出处。"))
            ForEach(Array(page.summary.enumerated()), id: \.offset) { _, statement in
                Button { openCitation(of: statement) } label: {
                    Text(statement.text)
                        .font(.callout)
                        .foregroundStyle(.primary)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.vertical, 4)
                        .padding(.horizontal, 8)
                        .contentShape(Rectangle())
                }
                .buttonStyle(RelationRowStyle())
                .help(words("Go to the passage this comes from", "前往这句话的出处"))
            }
        }
        if !page.concepts.isEmpty {
            let pages = Dictionary(wiki.concepts.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
            VStack(alignment: .leading, spacing: 2) {
                aiHeader(words("Concepts in this chapter", "本章概念"),
                         help: words("Ideas this chapter explains, and the other chapters that explain them too.",
                                     "本章讲解的概念，以及也讲到它们的其他章节。"))
                RelationGroup(title: nil, items: page.concepts.map { ConceptRow(concept: $0) }, help: nil) { row in
                    let elsewhere = pages[BookWiki.folded(row.concept.name)]?.entries
                        .filter { $0.chapter != current.chapter }.map(\.chapterTitle) ?? []
                    VStack(alignment: .leading, spacing: 0) {
                        self.row(row.concept.name, detail: row.concept.note.text) { openCitation(of: row.concept.note) }
                        if !elsewhere.isEmpty {
                            Text(words("Also in \(elsewhere.joined(separator: ", "))", "也见于 \(elsewhere.joined(separator: "、"))"))
                                .font(.caption2)
                                .foregroundStyle(.tertiary)
                                .lineLimit(1)
                                .padding(.horizontal, 8)
                                .padding(.top, 1)
                                .padding(.bottom, 3)
                        }
                    }
                }
            }
        }
    }

    private struct ConceptRow: Identifiable {
        let concept: BookWiki.Concept
        var id: String { BookWiki.folded(concept.name) }
    }

    private func aiHeader(_ title: String, help: String) -> some View {
        HStack(spacing: 5) {
            Text(title).font(.caption.weight(.semibold)).foregroundStyle(.secondary)
            Text("AI")
                .font(.caption2.weight(.semibold))
                .foregroundStyle(.orange)
                .padding(.horizontal, 4)
                .overlay(RoundedRectangle(cornerRadius: 3).strokeBorder(.orange.opacity(0.6), style: StrokeStyle(lineWidth: 0.5, dash: [2, 1.5])))
                .accessibilityLabel(words("Written by AI", "由 AI 写成"))
            Spacer()
        }
        .padding(.horizontal, 8)
        .padding(.bottom, 2)
        .help(help)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }

    private func openCitation(of statement: BookWiki.Statement) {
        if let match = statement.citations.lazy.compactMap(wiki.match(for:)).first { openPassage(match) }
    }

    /// A quiet line at the foot of the panel: what the pages need, or how far
    /// writing them has got.
    @ViewBuilder
    private var pagesBar: some View {
        let label: String? = {
            if wiki.pending.isEmpty { return nil }
            if wiki.wiki.isEmpty { return words("Write Knowledge Pages…", "写知识页…") }
            let count = wiki.pending.count
            if wiki.pending.allSatisfy({ wiki.wiki.hasPage(for: $0.chapter) }) {
                return count == 1 ? words("1 chapter changed · Update…", "1 章有改动 · 更新…")
                    : words("\(count) chapters changed · Update…", "\(count) 章有改动 · 更新…")
            }
            return count == 1 ? words("1 chapter left · Continue…", "还有 1 章 · 继续…")
                : words("\(count) chapters left · Continue…", "还有 \(count) 章 · 继续…")
        }()
        if wiki.progress != nil || wiki.problem != nil || label != nil {
            VStack(spacing: 0) {
                Divider()
                Group {
                    if let progress = wiki.progress {
                        VStack(alignment: .leading, spacing: 5) {
                            HStack {
                                Text(words("Writing knowledge pages · \(progress.done + 1) of \(progress.total)",
                                           "正在写知识页 · 第 \(progress.done + 1) 章，共 \(progress.total) 章"))
                                    .font(.caption)
                                    .foregroundStyle(.secondary)
                                    .monospacedDigit()
                                Spacer()
                                Button(words("Stop", "停止"), action: wiki.stop)
                                    .buttonStyle(.borderless)
                                    .font(.caption)
                            }
                            ProgressView(value: Double(progress.done), total: Double(max(1, progress.total)))
                                .controlSize(.small)
                                .accessibilityLabel(words("Writing knowledge pages", "正在写知识页"))
                        }
                    } else if let problem = wiki.problem {
                        HStack(alignment: .firstTextBaseline) {
                            Text(problem).font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                            Spacer()
                            if !wiki.unfinished.isEmpty {
                                Button(words("Try Again", "重试")) { writePages(wiki.unfinished) }
                                    .buttonStyle(.borderless)
                                    .font(.caption)
                            }
                            Button { wiki.dismissProblem() } label: { Image(systemName: "xmark") }
                                .buttonStyle(.borderless)
                                .font(.caption)
                                .accessibilityLabel(words("Dismiss", "关闭"))
                        }
                    } else if let label {
                        Button { confirmsPages = true } label: {
                            Label(label, systemImage: "sparkles").font(.caption)
                        }
                        .buttonStyle(.borderless)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .help(words("Have AI write a summary of each chapter and notes on its concepts, citing the book.",
                                    "让 AI 为每章写摘要和概念笔记，并注明出处。"))
                        .popover(isPresented: $confirmsPages, arrowEdge: .top) { confirmation }
                    }
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 9)
            }
            .transition(.opacity)
        }
    }

    private var confirmation: some View {
        let all = wiki.pending
        let current: BookWiki.Chapter? = {
            guard case .ready(let found) = relations.state else { return nil }
            return all.first { $0.chapter == found.section.chapter }
        }()
        func tokens(_ chapters: [BookWiki.Chapter]) -> String {
            wiki.estimatedTokens(for: chapters).formatted(.number.notation(.compactName))
        }
        return VStack(alignment: .leading, spacing: 12) {
            Text(words("Write Knowledge Pages", "写知识页")).font(.headline)
            Text(words("\(model ?? "") reads the text of the chapters and writes a short summary of each, with notes on the concepts it explains. Every sentence cites the passage it comes from. The pages stay on this Mac, outside the book, and the book isn’t changed.",
                       "\(model ?? "") 会阅读这些章节的正文，为每章写一段摘要和概念笔记，每句话都注明出处。知识页只保存在这台 Mac 上、书的文件夹之外，不会改动书本身。"))
                .font(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            VStack(alignment: .leading, spacing: 6) {
                if let current, all.count > 1 {
                    Button {
                        confirmsPages = false
                        writePages([current])
                    } label: {
                        Text(words("This Chapter · about \(tokens([current])) tokens", "仅本章 · 约 \(tokens([current])) token"))
                            .frame(maxWidth: .infinity)
                    }
                }
                Button {
                    confirmsPages = false
                    writePages(all)
                } label: {
                    Text(all.count == 1 ? words("Write · about \(tokens(all)) tokens", "开始 · 约 \(tokens(all)) token")
                         : words("All \(all.count) Chapters · about \(tokens(all)) tokens",
                                 "全部 \(all.count) 章 · 约 \(tokens(all)) token"))
                        .frame(maxWidth: .infinity)
                }
                .keyboardShortcut(.defaultAction)
            }
            .controlSize(.large)
            Text(words("You can stop at any time; finished chapters are kept.", "可以随时停止，已写好的章节会保留。"))
                .font(.caption)
                .foregroundStyle(.tertiary)
        }
        .padding(16)
        .frame(width: 300)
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
    let title: String?
    let items: [Item]
    let help: String?
    @ViewBuilder let row: (Item) -> Row
    @State private var expanded = false

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            if let title {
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
            }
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

/// Passes on the AI model chosen in Settings, such as "Claude · claude-sonnet",
/// following changes made while the view is open.
struct AIModelReader<Content: View>: View {
    @ObservedObject var assistant: BookAssistant
    @ViewBuilder let content: (String?) -> Content
    @StateObject private var settings = AISettingsWatcher()

    var body: some View {
        content(assistant.configuration.map { "\($0.providerTitle) · \($0.model)" })
            .onAppear(perform: assistant.refreshConfiguration)
            .onChange(of: settings.revision) { _ in assistant.refreshConfiguration() }
    }
}

/// Notices changes to the AI settings: a setting saved in Settings, or an
/// account signed in there, which is noticed when a window comes back.
@MainActor
final class AISettingsWatcher: ObservableObject {
    @Published private(set) var revision = 0
    private var settings = AISettingsWatcher.current()
    private var subscriptions: Set<AnyCancellable> = []

    init() {
        // Most changes are the reader's place being saved; only AI settings count.
        NotificationCenter.default.publisher(for: UserDefaults.didChangeNotification)
            .debounce(for: .milliseconds(400), scheduler: RunLoop.main)
            .sink { [weak self] _ in MainActor.assumeIsolated { self?.check() } }
            .store(in: &subscriptions)
        // Coming back from the Settings window, where accounts are signed in. Switching
        // between other windows needs no look, and a look reads the account's keychain item.
        NotificationCenter.default.publisher(for: NSWindow.didResignKeyNotification)
            .receive(on: RunLoop.main)
            .sink { [weak self] note in
                MainActor.assumeIsolated {
                    guard let window = note.object as? NSWindow, Self.isSettings(window) else { return }
                    self?.revision += 1
                }
            }
            .store(in: &subscriptions)
    }

    private static func isSettings(_ window: NSWindow) -> Bool {
        window.identifier?.rawValue.localizedCaseInsensitiveContains("settings") == true
            || window.title == words("Settings", "设置") || window.title.localizedCaseInsensitiveContains("settings")
    }

    private func check() {
        let current = Self.current()
        guard current != settings else { return }
        settings = current
        revision += 1
    }

    /// Every AI setting is stored under a key starting with "ai".
    private static func current() -> [String] {
        UserDefaults.standard.dictionaryRepresentation()
            .compactMap { key, value in key.hasPrefix("ai") ? "\(key)=\(value)" : nil }
            .sorted()
    }
}
