import SwiftUI

/// The book's own page, shown in place of a document once its last tab is
/// closed: where the reader was, the documents closed lately, the contents,
/// and the few commands that start somewhere new.
struct ProjectHomeView: View {
    let title: String
    let byline: String?
    let recentlyClosed: [ReaderPage]
    let chapters: [SidebarChapter]
    let reopen: (ReaderPage) -> Void
    let openChapter: (ReadingPosition) -> Void
    let quickOpen: (() -> Void)?
    let showGraph: (() -> Void)?
    let showContents: (() -> Void)?
    let newDraft: (() -> Void)?

    @State private var hovered: String?
    private static let chapterLimit = 12

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 30) {
                header
                primaryActions
                if !recentlyClosed.isEmpty {
                    section(words("Recently Closed", "最近关闭")) {
                        ForEach(Array(recentlyClosed.enumerated()), id: \.element.id) { index, page in
                            row(id: "closed:" + page.id, symbol: page.source.map { Self.symbol(for: $0) } ?? "book",
                                title: page.title, detail: page.source,
                                keycap: index == 0 ? "⇧⌘T" : nil) { reopen(page) }
                        }
                    }
                }
                if !readableChapters.isEmpty {
                    section(words("Contents", "目录")) {
                        ForEach(Array(readableChapters.prefix(Self.chapterLimit).enumerated()), id: \.element.id) { index, chapter in
                            row(id: "chapter:" + chapter.id, number: index + 1, title: chapter.title) {
                                if let position = chapter.position { openChapter(position) }
                            }
                        }
                        if readableChapters.count > Self.chapterLimit, let showContents {
                            Button(words("Show All \(readableChapters.count)", "全部 \(readableChapters.count) 项"),
                                   action: showContents)
                                .buttonStyle(.link)
                                .padding(.leading, 10)
                                .padding(.top, 4)
                        }
                    }
                }
                hints
            }
            .padding(.horizontal, 40)
            .padding(.top, 56)
            .padding(.bottom, 40)
            .frame(maxWidth: 600, alignment: .leading)
            .frame(maxWidth: .infinity)
        }
        .background(Color(nsColor: .textBackgroundColor))
        .accessibilityElement(children: .contain)
        .accessibilityLabel(title)
    }

    /// The book's top-level entries. A part has no page of its own, so it
    /// opens at its first chapter.
    private var readableChapters: [SidebarChapter] {
        chapters.compactMap { entry in
            guard let position = entry.position ?? Self.firstPosition(in: entry.children) else { return nil }
            var entry = entry
            entry.position = position
            return entry
        }
    }

    private static func firstPosition(in chapters: [SidebarChapter]) -> ReadingPosition? {
        for chapter in chapters {
            if let position = chapter.position ?? firstPosition(in: chapter.children) { return position }
        }
        return nil
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 14) {
            Image(systemName: "book.closed")
                .font(.system(size: ReaderLook.size22, weight: .medium))
                .foregroundStyle(Color(nsColor: .linkColor))
                .frame(width: 44, height: 44)
                .background(.tint.opacity(0.10), in: RoundedRectangle(cornerRadius: ReaderLook.cornerLarge))
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 6) {
                Text(title)
                    .font(.largeTitle.weight(.semibold))
                    .lineLimit(2)
                    .accessibilityAddTraits(.isHeader)
                if let byline {
                    Text(byline)
                        .font(.title3)
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                }
            }
        }
    }

    @ViewBuilder
    private var primaryActions: some View {
        let first = readableChapters.first?.position
        if recentlyClosed.first != nil || first != nil || quickOpen != nil {
            HStack(spacing: 12) {
                if let last = recentlyClosed.first {
                    Button(words("Continue with “\(last.title)”", "继续阅读“\(last.title)”")) { reopen(last) }
                        .buttonStyle(.borderedProminent)
                        .keyboardShortcut(.defaultAction)
                        .lineLimit(1)
                } else if let first {
                    Button(words("Start Reading", "从头阅读")) { openChapter(first) }
                        .buttonStyle(.borderedProminent)
                        .keyboardShortcut(.defaultAction)
                }
                if let quickOpen {
                    Button(words("Quick Open…", "快速打开…"), action: quickOpen)
                        .help(words("Find a chapter or file by name (⇧⌘O)", "按名称查找章节或文件（⇧⌘O）"))
                }
            }
            .controlSize(.large)
        }
    }

    private func section<Content: View>(_ title: String, @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title)
                .font(.caption.weight(.semibold))
                .foregroundStyle(.secondary)
                .textCase(.uppercase)
                .padding(.leading, 10)
                .padding(.bottom, 6)
                .accessibilityAddTraits(.isHeader)
            content()
        }
    }

    private func row(id: String, symbol: String? = nil, number: Int? = nil, title: String,
                     detail: String? = nil, keycap: String? = nil, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 10) {
                if let symbol {
                    Image(systemName: symbol)
                        .foregroundStyle(.secondary)
                        .frame(width: 18)
                } else if let number {
                    Text("\(number)")
                        .font(.callout.monospacedDigit())
                        .foregroundStyle(.tertiary)
                        .frame(width: 18, alignment: .trailing)
                }
                Text(title)
                    .lineLimit(1)
                    .truncationMode(.tail)
                if let detail, detail != title {
                    Text(detail)
                        .font(.caption)
                        .foregroundStyle(.tertiary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
                Spacer(minLength: 8)
                if let keycap {
                    Text(keycap)
                        .font(.caption)
                        .foregroundStyle(.tertiary)
                }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
            .contentShape(Rectangle())
            .background(hovered == id ? Color.primary.opacity(0.06) : .clear, in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
        }
        .buttonStyle(.plain)
        .onHover { inside in
            if inside { hovered = id } else if hovered == id { hovered = nil }
        }
    }

    @ViewBuilder
    private var hints: some View {
        let items: [(String, String, () -> Void)] = [
            showGraph.map { ("", words("Project Graph", "项目图谱"), $0) },
            newDraft.map { (ReaderShortcut.newFile.keycap, ReaderShortcut.newFile.title, $0) },
        ].compactMap { $0 }
        if !items.isEmpty {
            HStack(spacing: 18) {
                ForEach(items, id: \.1) { keycap, title, action in
                    Button(action: action) {
                        HStack(spacing: 6) {
                            Text(title)
                            if !keycap.isEmpty { Text(keycap).foregroundStyle(.tertiary) }
                        }
                    }
                    .buttonStyle(.link)
                }
            }
            .font(.callout)
            .padding(.leading, 10)
        }
    }

    private static func symbol(for source: String) -> String {
        switch (source as NSString).pathExtension.lowercased() {
        case "md", "markdown": "doc.text"
        case "pdf": "doc.richtext"
        case "csv", "tsv": "tablecells"
        default: "doc"
        }
    }
}
