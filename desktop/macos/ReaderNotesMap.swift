import AppKit
import SwiftUI
import UniformTypeIdentifiers

/// A book's highlights and notes as a mind map: chapters, then the sections
/// the notes sit in, then the notes themselves in reading order.
struct ReaderNotesMap: Equatable {
    struct Chapter: Equatable, Identifiable {
        let id: String
        let title: String
        var sections: [Section]
        var count: Int { sections.reduce(0) { $0 + $1.notes.count } }
    }

    struct Section: Equatable, Identifiable {
        /// The section's heading, or nil for notes before the chapter's first one.
        let title: String?
        var notes: [ReaderNote]
        var id: String { title ?? "" }
    }

    let title: String
    let chapters: [Chapter]

    /// Groups notes by chapter in `chapterOrder`, the book's reading order;
    /// chapters it doesn't list follow by source path. Within a chapter, notes
    /// keep the order they appear in.
    init(title: String, notes: [ReaderNote], chapterOrder: [String] = []) {
        self.title = title
        var rank: [String: Int] = [:]
        for (index, chapter) in chapterOrder.enumerated() where rank[chapter] == nil { rank[chapter] = index }
        let byChapter = Dictionary(grouping: notes) { $0.target.position.chapter }
        let order = byChapter.keys.sorted { first, second in
            switch (rank[first], rank[second]) {
            case let (a?, b?): a < b
            case (.some, nil): true
            case (nil, .some): false
            case (nil, nil):
                first.localizedStandardCompare(second) == .orderedAscending
            }
        }
        chapters = order.map { chapter in
            let notes = byChapter[chapter, default: []].sorted {
                ($0.target.paragraph, $0.target.start, $0.updatedAt) < ($1.target.paragraph, $1.target.start, $1.updatedAt)
            }
            var sections: [Section] = []
            for note in notes {
                let heading = note.target.position.sectionTitle
                let title = heading == note.target.chapterTitle ? nil : heading
                if let index = sections.firstIndex(where: { $0.title == title }) {
                    sections[index].notes.append(note)
                } else {
                    sections.append(Section(title: title, notes: [note]))
                }
            }
            return Chapter(id: chapter, title: notes.first?.target.chapterTitle ?? chapter, sections: sections)
        }
    }

    var count: Int { chapters.reduce(0) { $0 + $1.count } }

    /// The notes as Markdown: the chapters and their sections, with the passages
    /// in reading order. A note stands below its passage as it was written.
    var markdown: String {
        func line(_ text: String) -> String {
            ReaderNotes.literal(text.split(whereSeparator: \.isWhitespace).joined(separator: " "))
        }
        var lines = ["# \(line(title)) · \(words("Reading Notes", "阅读笔记"))", ""]
        for chapter in chapters {
            lines += ["## \(line(chapter.title))", ""]
            for section in chapter.sections {
                if let heading = section.title { lines += ["### \(line(heading))", ""] }
                for note in section.notes {
                    lines += note.target.quote.components(separatedBy: .newlines).map { "> " + ReaderNotes.literal($0) } + [""]
                    let body = note.body.trimmingCharacters(in: .whitespacesAndNewlines)
                    if !body.isEmpty { lines += [body, ""] }
                }
            }
        }
        return lines.joined(separator: "\n")
    }

    /// The map as OPML, which XMind, MindNode and outliners import as a tree.
    var opml: String {
        func escaped(_ text: String) -> String {
            let line = text.split(whereSeparator: \.isNewline).joined(separator: " ")
            var result = ""
            for scalar in line.unicodeScalars {
                switch scalar {
                case "&": result += "&amp;"
                case "<": result += "&lt;"
                case ">": result += "&gt;"
                case "\"": result += "&quot;"
                // XML 1.0 has no place for other control characters.
                case _ where scalar.value < 0x20 && scalar != "\t": continue
                default: result.unicodeScalars.append(scalar)
                }
            }
            return result
        }
        func outline(_ note: ReaderNote, indent: String) -> [String] {
            let quote = "<outline text=\"\(escaped(note.target.quote))\""
            let body = note.body.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !body.isEmpty else { return [indent + quote + "/>"] }
            return [indent + quote + ">", indent + "  <outline text=\"\(escaped(body))\"/>", indent + "</outline>"]
        }
        var lines = ["<?xml version=\"1.0\" encoding=\"UTF-8\"?>", "<opml version=\"2.0\">",
                     "  <head><title>\(escaped(title))</title></head>", "  <body>",
                     "    <outline text=\"\(escaped(title))\">"]
        for chapter in chapters {
            lines.append("      <outline text=\"\(escaped(chapter.title))\">")
            for section in chapter.sections {
                if let heading = section.title {
                    lines.append("        <outline text=\"\(escaped(heading))\">")
                    section.notes.forEach { lines += outline($0, indent: "          ") }
                    lines.append("        </outline>")
                } else {
                    section.notes.forEach { lines += outline($0, indent: "        ") }
                }
            }
            lines.append("      </outline>")
        }
        lines += ["    </outline>", "  </body>", "</opml>", ""]
        return lines.joined(separator: "\n")
    }
}

/// The notes mind map in the Graph: click a card to read its passage in the book.
struct ReaderNotesMapView: View {
    let map: ReaderNotesMap
    let tint: Color
    let open: (ReaderNote) -> Void

    @State private var exportIssue: String?

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 10) {
                Text(words("\(map.count) highlights and notes in \(map.chapters.count) chapters",
                           "\(map.chapters.count) 章中的 \(map.count) 条高亮与笔记"))
                    .font(.callout)
                    .foregroundStyle(.secondary)
                Spacer()
                if let exportIssue {
                    Text(exportIssue).font(.caption).foregroundStyle(.red)
                }
                Button(action: exportOPML) {
                    Label(words("Export as OPML…", "导出为 OPML…"), systemImage: "square.and.arrow.up")
                }
                .help(words("Save the map as OPML for XMind, MindNode or an outliner",
                            "将脑图存为 OPML，可导入 XMind、MindNode 或大纲软件"))
            }
            .controlSize(.small)
            .padding(.horizontal, 22)
            .padding(.vertical, 10)
            Divider()
            ScrollView([.horizontal, .vertical]) {
                ReaderNotesMapTree(map: map, tint: tint, open: open)
                    .padding(28)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(words("Notes mind map", "笔记脑图"))
    }

    private func exportOPML() {
        let panel = NSSavePanel()
        panel.title = words("Export Notes Mind Map", "导出笔记脑图")
        panel.allowedContentTypes = [UTType(filenameExtension: "opml") ?? .xml]
        panel.nameFieldStringValue = "\(map.title)\(words("-notes", "-笔记")).opml"
        guard panel.runModal() == .OK, let file = panel.url else { return }
        do {
            try map.opml.write(to: file, atomically: true, encoding: .utf8)
            exportIssue = nil
        } catch {
            exportIssue = words("Couldn’t save the map there. Choose another location.", "无法保存到此处，请选择其他位置。")
        }
    }
}

/// The map itself: the book, its chapters and sections, and a card for each note.
struct ReaderNotesMapTree: View {
    let map: ReaderNotesMap
    let tint: Color
    let open: (ReaderNote) -> Void

    var body: some View {
        HStack(alignment: .center, spacing: 0) {
            node(map.title, count: map.count, level: 0)
            stem
            branches(map.chapters) { chapter in
                HStack(alignment: .center, spacing: 0) {
                    node(chapter.title, count: chapter.count, level: 1)
                    stem
                    branches(chapter.sections) { section in
                        if let heading = section.title {
                            HStack(alignment: .center, spacing: 0) {
                                node(heading, count: nil, level: 2)
                                stem
                                branches(section.notes, content: card)
                            }
                        } else {
                            branches(section.notes, content: card)
                        }
                    }
                }
            }
        }
    }

    private var stem: some View {
        Rectangle().fill(.tertiary).frame(width: 14, height: 1)
    }

    /// Children stacked beside their parent, joined to it by an elbow line.
    private func branches<Item: Identifiable, Content: View>(_ items: [Item],
                                                            @ViewBuilder content: @escaping (Item) -> Content) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(items.enumerated()), id: \.element.id) { index, item in
                // The line is drawn behind the row, so it runs its full height.
                content(item)
                    .padding(.leading, 14)
                    .background(alignment: .leading) {
                        Elbow(first: index == 0, last: index == items.count - 1)
                            .stroke(.tertiary, lineWidth: 1)
                            .frame(width: 14)
                    }
                    .padding(.vertical, 5)
            }
        }
    }

    private func node(_ title: String, count: Int?, level: Int) -> some View {
        HStack(spacing: 6) {
            Text(title)
                .font(level == 0 ? .headline : level == 1 ? .callout.weight(.semibold) : .callout)
                .lineLimit(2)
                .multilineTextAlignment(.leading)
            if let count {
                Text("\(count)")
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.secondary)
            }
        }
        .frame(maxWidth: level == 0 ? 200 : 180, alignment: .leading)
        .fixedSize(horizontal: false, vertical: true)
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
        .background(level == 0 ? tint.opacity(0.18) : level == 1 ? tint.opacity(0.1) : Color.primary.opacity(0.05),
                    in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium, style: .continuous))
        .help(title)
    }

    private func card(_ note: ReaderNote) -> some View {
        Button { open(note) } label: {
            VStack(alignment: .leading, spacing: 6) {
                Text(note.target.quote)
                    .font(.callout)
                    .lineLimit(4)
                    .padding(.leading, 8)
                    .overlay(alignment: .leading) {
                        Rectangle().fill(tint.opacity(0.7)).frame(width: 3)
                    }
                if !note.body.isEmpty {
                    Text(note.body)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .lineLimit(3)
                }
            }
            .multilineTextAlignment(.leading)
            .frame(width: 260, alignment: .leading)
            .fixedSize(horizontal: false, vertical: true)
            .padding(9)
            .background(Color(nsColor: .textBackgroundColor), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium, style: .continuous))
            .overlay { RoundedRectangle(cornerRadius: ReaderLook.cornerMedium, style: .continuous).strokeBorder(.quaternary) }
            .contentShape(RoundedRectangle(cornerRadius: ReaderLook.cornerMedium, style: .continuous))
        }
        .buttonStyle(.plain)
        .help(words("Read this passage in the book", "在书中阅读这段原文"))
        .accessibilityLabel(note.body.isEmpty ? note.target.quote : "\(note.target.quote). \(note.body)")
        .accessibilityHint(words("Opens the passage in the book", "在书中打开这段原文"))
    }
}

/// The line from a parent's stem to one child: the vertical run through the
/// siblings, and a short arm to this child.
private struct Elbow: Shape {
    let first: Bool
    let last: Bool

    func path(in rect: CGRect) -> Path {
        var path = Path()
        let top = first ? rect.midY : rect.minY - 5
        let bottom = last ? rect.midY : rect.maxY + 5
        if top < bottom {
            path.move(to: CGPoint(x: rect.minX, y: top))
            path.addLine(to: CGPoint(x: rect.minX, y: bottom))
        }
        path.move(to: CGPoint(x: rect.minX, y: rect.midY))
        path.addLine(to: CGPoint(x: rect.maxX, y: rect.midY))
        return path
    }
}
