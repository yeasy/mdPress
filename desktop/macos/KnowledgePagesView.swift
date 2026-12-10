import SwiftUI

/// A knowledge page to show: a chapter's, or one concept's across the chapters.
enum KnowledgePageID: Hashable {
    case chapter(String)
    case concept(String)
    /// The questions that check the reader's understanding of a chapter.
    case quiz(String)

    /// The chapter the page belongs to, if it is a chapter's.
    var chapter: String? {
        switch self {
        case .chapter(let chapter), .quiz(let chapter): chapter
        case .concept: nil
        }
    }
}

/// What the Pages view lists, narrowed to what the reader types.
struct KnowledgePagesContents {
    struct ChapterRow: Identifiable {
        let chapter: BookWiki.Chapter
        /// Its current page; nil when it has none, or the chapter changed since.
        let page: BookWiki.ChapterPage?
        var id: String { chapter.chapter }
    }

    let chapters: [ChapterRow]
    let concepts: [BookWiki.ConceptPage]

    init(chapters: [BookWiki.Chapter], pages: [String: BookWiki.ChapterPage], concepts: [BookWiki.ConceptPage],
         query: String) {
        let term = query.trimmingCharacters(in: .whitespacesAndNewlines)
        func matches(_ text: String) -> Bool { term.isEmpty || text.localizedStandardContains(term) }
        self.chapters = chapters.compactMap { chapter in
            let page = pages[chapter.chapter]
            let found = matches(chapter.title) || page.map { page in
                page.summary.contains { matches($0.text) } || page.concepts.contains { matches($0.name) || matches($0.note.text) }
            } == true
            return found ? ChapterRow(chapter: chapter, page: page) : nil
        }
        self.concepts = concepts.filter { concept in
            matches(concept.name) || concept.entries.contains { matches($0.note.text) }
        }
    }

    var isEmpty: Bool { chapters.isEmpty && concepts.isEmpty }

    /// The page to open first: the first chapter that has one.
    var first: KnowledgePageID? {
        chapters.first { $0.page != nil }.map { .chapter($0.id) } ?? concepts.first.map { .concept($0.id) }
    }

    func contains(_ id: KnowledgePageID) -> Bool {
        switch id {
        case .chapter(let chapter): chapters.contains { $0.id == chapter }
        case .quiz(let chapter): chapters.contains { $0.id == chapter }
        case .concept(let concept): concepts.contains { $0.id == concept }
        }
    }
}

/// The book's knowledge pages to browse: each chapter's summary and concept
/// notes, and each concept as the chapters explain it. Every sentence opens
/// the passage it comes from.
struct KnowledgePagesView: View {
    @ObservedObject var wiki: BookWikiKeeper
    /// The questions that check the reader's understanding, if the book has a place to keep them.
    var quiz: BookQuizKeeper?
    let model: String?
    @Binding var selection: KnowledgePageID?
    let tint: Color
    /// The Graph's node for a concept page, if the Graph has the concept.
    let graphNode: (BookWiki.ConceptPage) -> String?
    let showInGraph: (String) -> Void
    let open: (BookPassageIndex.Match) -> Void
    let writePages: ([BookWiki.Chapter]) -> Void
    @State private var query = ""
    @FocusState private var searching: Bool
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        let contents = KnowledgePagesContents(chapters: wiki.chapters, pages: wiki.currentPages, concepts: wiki.concepts,
                                              query: query)
        HStack(spacing: 0) {
            sidebar(contents)
                .frame(width: 236)
            Divider()
            ZStack {
                detail
                    .id(selection)
                    .transition(.opacity)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Color(nsColor: .textBackgroundColor))
            .animation(reduceMotion ? nil : .easeOut(duration: 0.16), value: selection)
        }
        .onAppear { settle(contents) }
        .onChange(of: wiki.chapters.map(\.chapter) + wiki.concepts.map(\.id) + wiki.currentPages.keys.sorted()) { _ in
            settle(contents)
        }
    }

    /// Keeps a page shown: the one chosen while it is still there, else the first.
    private func settle(_ contents: KnowledgePagesContents) {
        let all = KnowledgePagesContents(chapters: wiki.chapters, pages: wiki.currentPages, concepts: wiki.concepts, query: "")
        if let selection, all.contains(selection) { return }
        selection = all.first ?? contents.first
    }

    // MARK: - The list

    private func sidebar(_ contents: KnowledgePagesContents) -> some View {
        VStack(spacing: 0) {
            HStack(spacing: 6) {
                Image(systemName: "magnifyingglass")
                    .foregroundStyle(.secondary)
                    .accessibilityHidden(true)
                TextField(words("Find in pages", "搜索知识页"), text: $query)
                    .textFieldStyle(.plain)
                    .focused($searching)
                if !query.isEmpty {
                    Button { query = "" } label: {
                        Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(words("Clear search", "清除搜索"))
                }
            }
            .padding(8)
            .background(.primary.opacity(0.06), in: RoundedRectangle(cornerRadius: 7))
            .padding(12)

            if contents.isEmpty {
                Text(words("No matches", "没有匹配结果"))
                    .foregroundStyle(.secondary)
                    .padding(.top, 14)
                Spacer()
            } else {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 2) {
                        if !contents.chapters.isEmpty {
                            listTitle(words("Chapters", "章节"), count: contents.chapters.count)
                            ForEach(contents.chapters) { row in
                                listRow(row.chapter.title, detail: nil, systemImage: row.page == nil ? "doc" : "doc.text",
                                        id: .chapter(row.id), dimmed: row.page == nil)
                                    .help(row.page == nil ? words("No knowledge page yet", "还没有知识页") : row.chapter.title)
                            }
                        }
                        if !contents.concepts.isEmpty {
                            listTitle(words("Concepts", "概念"), count: contents.concepts.count)
                                .padding(.top, contents.chapters.isEmpty ? 0 : 10)
                            ForEach(contents.concepts) { concept in
                                listRow(concept.name, detail: "\(concept.entries.count)", systemImage: "circle.circle",
                                        id: .concept(concept.id), dimmed: false)
                                    .help(explained(concept.entries.count))
                            }
                        }
                    }
                    .padding(.horizontal, 8)
                    .padding(.bottom, 10)
                    .animation(reduceMotion ? nil : .easeOut(duration: 0.2), value: wiki.currentPages.count)
                }
            }
            if model != nil {
                KnowledgePagesStatus(wiki: wiki, model: model, current: selectedChapter, writePages: writePages)
            }
        }
        .frame(maxHeight: .infinity, alignment: .top)
        .background(Color(nsColor: .controlBackgroundColor))
    }

    private var selectedChapter: String? { selection?.chapter }

    private func listTitle(_ title: String, count: Int) -> some View {
        HStack {
            Text(title).font(.caption.weight(.semibold)).foregroundStyle(.secondary)
            Spacer()
            Text("\(count)").font(.caption.monospacedDigit()).foregroundStyle(.tertiary)
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 3)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }

    private func listRow(_ title: String, detail: String?, systemImage: String, id: KnowledgePageID,
                         dimmed: Bool) -> some View {
        // A chapter's questions belong to its page.
        let active = selection == id || (id.chapter != nil && selection?.chapter == id.chapter)
        return Button { selection = id } label: {
            HStack(spacing: 6) {
                Label(title, systemImage: systemImage)
                    .font(.callout.weight(active ? .semibold : .regular))
                    .foregroundStyle(active ? tint : dimmed ? .secondary : .primary)
                    .lineLimit(2)
                Spacer(minLength: 4)
                if let detail {
                    Text(detail).font(.caption.monospacedDigit()).foregroundStyle(.tertiary)
                }
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 7)
            .background(active ? tint.opacity(0.13) : .clear, in: RoundedRectangle(cornerRadius: 6))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(active ? .isSelected : [])
    }

    private func explained(_ count: Int) -> String {
        count == 1 ? words("Explained in 1 chapter", "1 章讲到") : words("Explained in \(count) chapters", "\(count) 章讲到")
    }

    // MARK: - The page

    @ViewBuilder
    private var detail: some View {
        switch selection {
        case .chapter(let chapter):
            if let page = wiki.page(for: chapter) {
                chapterPage(page)
            } else if let found = wiki.chapter(chapter) {
                missingPage(found)
            } else {
                emptyState
            }
        case .quiz(let chapter):
            if let quiz, let found = wiki.chapter(chapter) {
                BookQuizView(quiz: quiz, wiki: wiki, chapter: found, page: wiki.page(for: chapter), model: model, tint: tint,
                             numberKeys: !searching, back: { selection = .chapter(chapter) }, open: open)
            } else if let found = wiki.chapter(chapter) {
                missingPage(found)
            } else {
                emptyState
            }
        case .concept(let id):
            if let concept = wiki.concepts.first(where: { $0.id == id }) {
                conceptPage(concept)
            } else {
                emptyState
            }
        case nil:
            emptyState
        }
    }

    private func chapterPage(_ page: BookWiki.ChapterPage) -> some View {
        reading {
            VStack(alignment: .leading, spacing: 6) {
                Text(page.title)
                    .font(.title2.weight(.semibold))
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityAddTraits(.isHeader)
                byline(page)
            }
            if !page.summary.isEmpty {
                VStack(alignment: .leading, spacing: 2) {
                    sectionTitle(words("Summary", "摘要"))
                    ForEach(Array(page.summary.enumerated()), id: \.offset) { _, statement in
                        statementRow(statement, font: .body)
                    }
                }
            }
            if !page.concepts.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionTitle(words("Concepts in this chapter", "本章概念"))
                    ForEach(Array(page.concepts.enumerated()), id: \.offset) { _, concept in
                        VStack(alignment: .leading, spacing: 0) {
                            pageLink(concept.name, to: .concept(BookWiki.folded(concept.name)))
                            statementRow(concept.note, font: .callout)
                        }
                    }
                }
            }
            HStack(spacing: 16) {
                if let opening = wiki.opening(of: page.chapter) {
                    Button(words("Read This Chapter", "阅读本章")) { open(opening) }
                        .buttonStyle(.link)
                }
                if let quiz, let chapter = wiki.chapter(page.chapter) {
                    QuizLink(quiz: quiz, chapter: chapter, model: model) { selection = .quiz(page.chapter) }
                }
            }
        }
    }

    private func conceptPage(_ concept: BookWiki.ConceptPage) -> some View {
        reading {
            VStack(alignment: .leading, spacing: 6) {
                Text(concept.name)
                    .font(.title2.weight(.semibold))
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityAddTraits(.isHeader)
                HStack(spacing: 8) {
                    KnowledgeAIBadge()
                    Text(explained(concept.entries.count))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                    if let node = graphNode(concept) {
                        Button(words("Show in Graph", "在关系图中显示")) { showInGraph(node) }
                            .buttonStyle(.link)
                            .font(.caption)
                    }
                }
            }
            ForEach(Array(concept.entries.enumerated()), id: \.offset) { _, entry in
                VStack(alignment: .leading, spacing: 0) {
                    pageLink(entry.chapterTitle, to: .chapter(entry.chapter))
                    statementRow(entry.note, font: .body)
                }
            }
        }
    }

    private func missingPage(_ chapter: BookWiki.Chapter) -> some View {
        let changed = wiki.wiki.hasPage(for: chapter.chapter)
        return reading {
            Text(chapter.title)
                .font(.title2.weight(.semibold))
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityAddTraits(.isHeader)
            Text(changed ? words("This chapter has changed since its knowledge page was written.",
                                 "这一章在写好知识页之后有过改动。")
                 : words("This chapter has no knowledge page yet.", "这一章还没有知识页。"))
                .foregroundStyle(.secondary)
            if model == nil {
                Text(words("Choose an AI model in Settings to write knowledge pages.", "在设置中选择 AI 模型后即可写知识页。"))
                    .font(.callout)
                    .foregroundStyle(.secondary)
            } else if wiki.progress == nil {
                WritePagesButton(wiki: wiki, model: model, current: chapter.chapter,
                                 title: changed ? words("Update This Page…", "更新本页…") : words("Write This Page…", "写本页…"),
                                 writePages: writePages)
            }
            HStack(spacing: 16) {
                if let opening = wiki.opening(of: chapter.chapter) {
                    Button(words("Read This Chapter", "阅读本章")) { open(opening) }
                        .buttonStyle(.link)
                }
                if let quiz, wiki.progress == nil {
                    QuizLink(quiz: quiz, chapter: chapter, model: model) { selection = .quiz(chapter.chapter) }
                }
            }
        }
    }

    private var emptyState: some View {
        VStack(spacing: 10) {
            Image(systemName: "text.book.closed")
                .font(.largeTitle)
                .foregroundStyle(.tertiary)
                .accessibilityHidden(true)
            Text(words("No Knowledge Pages Yet", "还没有知识页"))
                .font(.headline)
            Text(words("An AI model can read each chapter and write a short summary with notes on its concepts. Every sentence cites the passage it comes from.",
                       "AI 模型可以阅读每一章，写一段摘要和概念笔记，每句话都注明出处。"))
                .font(.callout)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .frame(maxWidth: 360)
            if model != nil, wiki.progress == nil, !wiki.pending.isEmpty {
                WritePagesButton(wiki: wiki, model: model, current: nil, title: words("Write Knowledge Pages…", "写知识页…"),
                                 writePages: writePages)
                    .padding(.top, 4)
            }
        }
        .padding(32)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private func reading<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 22) {
                content()
            }
            .frame(maxWidth: 640, alignment: .leading)
            .padding(.horizontal, 32)
            .padding(.vertical, 28)
            .frame(maxWidth: .infinity)
        }
    }

    private func byline(_ page: BookWiki.ChapterPage) -> some View {
        HStack(spacing: 8) {
            KnowledgeAIBadge()
            Text(words("Written by \(page.model), \(page.written.formatted(.relative(presentation: .named)))",
                       "由 \(page.model) 写于\(page.written.formatted(.relative(presentation: .named)))"))
                .font(.caption)
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .help(page.written.formatted(date: .long, time: .shortened))
        }
    }

    private func sectionTitle(_ title: String) -> some View {
        Text(title)
            .font(.caption.weight(.semibold))
            .foregroundStyle(.secondary)
            .padding(.horizontal, 8)
            .padding(.bottom, 2)
            .accessibilityAddTraits(.isHeader)
    }

    private func pageLink(_ title: String, to page: KnowledgePageID) -> some View {
        Button(title) { selection = page }
            .buttonStyle(.plain)
            .font(.callout.weight(.semibold))
            .foregroundStyle(tint)
            .padding(.horizontal, 8)
            .padding(.vertical, 2)
            .help(words("Open the page for \(title)", "打开「\(title)」的知识页"))
    }

    private func statementRow(_ statement: BookWiki.Statement, font: Font) -> some View {
        Button {
            if let match = wiki.match(for: statement) { open(match) }
        } label: {
            Text(statement.text)
                .font(font)
                .foregroundStyle(.primary)
                .multilineTextAlignment(.leading)
                .lineSpacing(2)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.vertical, 5)
                .padding(.horizontal, 8)
                .contentShape(Rectangle())
        }
        .buttonStyle(KnowledgeStatementStyle())
        .help(words("Go to the passage this comes from", "前往这句话的出处"))
        .accessibilityHint(words("Opens the passage this comes from", "打开这句话的出处"))
    }
}

/// A sentence the reader can click to read its source: quiet until hovered.
struct KnowledgeStatementStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        Row(configuration: configuration)
    }

    private struct Row: View {
        let configuration: Configuration
        @State private var hovering = false

        var body: some View {
            configuration.label
                .background(.primary.opacity(configuration.isPressed ? 0.1 : hovering ? 0.05 : 0),
                            in: RoundedRectangle(cornerRadius: 6))
                .onHover { hovering = $0 }
                .animation(.easeOut(duration: 0.12), value: hovering)
        }
    }
}

/// Marks what an AI model wrote.
struct KnowledgeAIBadge: View {
    var body: some View {
        Text(words("Summary", "整理摘要"))
            .font(.caption2.weight(.semibold))
            .foregroundStyle(.orange)
            .padding(.horizontal, 4)
            .overlay(RoundedRectangle(cornerRadius: 3)
                .strokeBorder(.orange.opacity(0.6), style: StrokeStyle(lineWidth: 0.5, dash: [2, 1.5])))
            .help(words("Generated summary, not a verbatim quote. Open its source to verify it.", "这是生成的摘要，不是原文引述。可打开出处核对。"))
            .accessibilityLabel(words("Generated summary, not a quote", "整理摘要，非原文引述"))
    }
}

/// Opens the confirmation for writing pages, with what it will cost.
private struct WritePagesButton: View {
    @ObservedObject var wiki: BookWikiKeeper
    let model: String?
    let current: String?
    let title: String
    let writePages: ([BookWiki.Chapter]) -> Void
    @State private var confirms = false

    var body: some View {
        Button { confirms = true } label: { Label(title, systemImage: "sparkles") }
            .popover(isPresented: $confirms, arrowEdge: .bottom) {
                KnowledgePagesConfirmation(wiki: wiki, model: model, current: current, prefersCurrent: current != nil) { chapters in
                    confirms = false
                    writePages(chapters)
                }
            }
    }
}

/// A quiet line under the pages: what they need, or how far writing them has got.
struct KnowledgePagesStatus: View {
    @ObservedObject var wiki: BookWikiKeeper
    let model: String?
    /// The chapter the reader is on, offered on its own when its page is due.
    let current: String?
    let writePages: ([BookWiki.Chapter]) -> Void
    @State private var confirms = false

    var body: some View {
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
                        Button { confirms = true } label: {
                            Label(label, systemImage: "sparkles").font(.caption)
                        }
                        .buttonStyle(.borderless)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .help(words("Have AI write a summary of each chapter and notes on its concepts, citing the book.",
                                    "让 AI 为每章写摘要和概念笔记，并注明出处。"))
                        .popover(isPresented: $confirms, arrowEdge: .top) {
                            KnowledgePagesConfirmation(wiki: wiki, model: model, current: current) { chapters in
                                confirms = false
                                writePages(chapters)
                            }
                        }
                    }
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 9)
            }
            .transition(.opacity)
        }
    }
}

/// What writing pages does and costs, before anything is sent.
struct KnowledgePagesConfirmation: View {
    @ObservedObject var wiki: BookWikiKeeper
    let model: String?
    /// The chapter the reader is on, offered on its own when its page is due.
    let current: String?
    /// Whether the reader asked about that chapter, so writing just it is the default.
    var prefersCurrent = false
    let write: ([BookWiki.Chapter]) -> Void

    var body: some View {
        let all = wiki.pending
        let chapter = current.flatMap { current in all.first { $0.chapter == current } }
        VStack(alignment: .leading, spacing: 12) {
            Text(words("Write Knowledge Pages", "写知识页")).font(.headline)
            Text(words("\(model ?? "") reads the text of the chapters and writes a short summary of each, with notes on the concepts it explains. Every sentence cites the passage it comes from. The pages stay on this Mac, outside the book, and the book isn’t changed.",
                       "\(model ?? "") 会阅读这些章节的正文，为每章写一段摘要和概念笔记，每句话都注明出处。知识页只保存在这台 Mac 上、书的文件夹之外，不会改动书本身。"))
                .font(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            VStack(alignment: .leading, spacing: 6) {
                let single = chapter != nil && all.count > 1
                if let chapter, single {
                    Button { write([chapter]) } label: {
                        Text(words("This Chapter · about \(tokens([chapter])) tokens", "仅本章 · 约 \(tokens([chapter])) token"))
                            .frame(maxWidth: .infinity)
                    }
                    .keyboardShortcut(prefersCurrent ? .defaultAction : nil)
                }
                Button { write(all) } label: {
                    Text(all.count == 1 ? words("Write · about \(tokens(all)) tokens", "开始 · 约 \(tokens(all)) token")
                         : words("All \(all.count) Chapters · about \(tokens(all)) tokens",
                                 "全部 \(all.count) 章 · 约 \(tokens(all)) token"))
                        .frame(maxWidth: .infinity)
                }
                .keyboardShortcut(single && prefersCurrent ? nil : .defaultAction)
            }
            .controlSize(.large)
            Text(words("You can stop at any time; finished chapters are kept.", "可以随时停止，已写好的章节会保留。"))
                .font(.caption)
                .foregroundStyle(.tertiary)
        }
        .padding(16)
        .frame(width: 300)
    }

    private func tokens(_ chapters: [BookWiki.Chapter]) -> String {
        wiki.estimatedTokens(for: chapters).formatted(.number.notation(.compactName))
    }
}

/// Opens a chapter's questions, with how the last answers did.
private struct QuizLink: View {
    @ObservedObject var quiz: BookQuizKeeper
    let chapter: BookWiki.Chapter
    let model: String?
    let open: () -> Void

    var body: some View {
        let current = quiz.quiz(for: chapter)
        if current != nil || model != nil {
            HStack(spacing: 6) {
                Button(words("Check Your Understanding", "理解自检"), action: open)
                    .buttonStyle(.link)
                    .help(words("Answer a few questions on this chapter’s main ideas", "回答几道关于本章要点的题目"))
                if let current, !current.answers.isEmpty {
                    Text(current.isFinished
                         ? words("\(current.score.right) of \(current.questions.count) right",
                                 "答对 \(current.score.right)/\(current.questions.count)")
                         : words("\(current.answers.count) of \(current.questions.count) answered",
                                 "已答 \(current.answers.count)/\(current.questions.count)"))
                        .font(.caption.monospacedDigit())
                        .foregroundStyle(.secondary)
                }
            }
        }
    }
}
