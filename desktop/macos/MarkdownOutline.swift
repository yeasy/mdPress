import AppKit
import Combine
import SwiftUI

struct MarkdownOutline: Equatable, Sendable {
    struct Heading: Identifiable, Equatable, Sendable {
        let offset: Int
        let level: Int
        let title: String
        let version: Int

        var id: Int { offset }
    }

    static let headingLimit = 5_000

    let documentID: String
    let headings: [Heading]
    let version: Int
    let currentOffset: Int?
    let isPartial: Bool

    var currentHeading: Heading? { currentOffset.flatMap { offset in headings.first { $0.offset == offset } } }

    func updatingPosition(_ offset: Int?) -> Self {
        Self(documentID: documentID, headings: headings, version: version, currentOffset: offset, isPartial: isPartial)
    }

    static func precedingHeading(in headings: [Heading], at offset: Int) -> Heading? {
        var start = 0
        var end = headings.count
        while start < end {
            let middle = start + (end - start) / 2
            if headings[middle].offset <= offset { start = middle + 1 }
            else { end = middle }
        }
        return start > 0 ? headings[start - 1] : nil
    }
}

struct MarkdownOutlinePlacement {
    private static let cardWidth: CGFloat = 216
    private static let inset: CGFloat = 12

    static func gutter(for width: CGFloat) -> CGFloat {
        let minimumEditorWidth: CGFloat = 460
        let gutter = cardWidth + 2 * inset
        return width >= minimumEditorWidth + gutter ? gutter : 0
    }

    let width: CGFloat
    let height: CGFloat
    private let travel: CGFloat

    init(size: CGSize, headingCount: Int) {
        width = max(0, min(Self.cardWidth, size.width - 2 * Self.inset))
        height = max(0, min(310, 48 + CGFloat(headingCount) * 32, size.height - 2 * Self.inset))
        travel = max(0, size.height - height - 2 * Self.inset)
    }

    var rightInset: CGFloat { Self.inset }

    func topInset(at position: Double, translation: CGFloat = 0) -> CGFloat {
        let visiblePosition = min(travel, max(0, position))
        return Self.inset + min(travel, max(0, visiblePosition + translation))
    }

    func position(after translation: CGFloat, from current: Double) -> Double {
        guard travel > 0 else { return current }
        return topInset(at: current, translation: translation) - Self.inset
    }
}

struct MarkdownOutlineView: View {
    let outline: MarkdownOutline
    let inGutter: Bool
    @Binding var isPinned: Bool
    @Binding var position: Double
    let jump: (MarkdownOutline.Heading) -> Void
    @GestureState private var translation: CGFloat = 0
    @Namespace private var dragSpace

    var body: some View {
        GeometryReader { geometry in
            let placement = MarkdownOutlinePlacement(size: geometry.size, headingCount: outline.headings.count)
            let shape = RoundedRectangle(cornerRadius: 10)
            VStack(alignment: .leading, spacing: 0) {
                header(placement)
                Divider()
                outlineRows(outline)
            }
            .frame(width: placement.width, height: placement.height, alignment: .topLeading)
            .background(Color(nsColor: .windowBackgroundColor), in: shape)
            .clipShape(shape)
            .overlay { shape.strokeBorder(.primary.opacity(0.12)).allowsHitTesting(false) }
            .contentShape(shape)
            .shadow(color: .black.opacity(0.14), radius: 8, y: 3)
            .padding(.trailing, placement.rightInset)
            .padding(.top, placement.topInset(at: inGutter ? position : 0, translation: translation))
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topTrailing)
        }
        .coordinateSpace(name: dragSpace)
    }

    private func header(_ placement: MarkdownOutlinePlacement) -> some View {
        HStack(spacing: 4) {
            if inGutter && !isPinned {
                headerTitle
                    .gesture(DragGesture(coordinateSpace: .named(dragSpace))
                        .updating($translation) { value, offset, _ in offset = value.translation.height }
                        .onEnded { value in
                            position = placement.position(after: value.translation.height, from: position)
                        })
                    .help(words("Drag along the right edge", "沿右侧上下拖动"))
            } else {
                headerTitle
            }
            if inGutter {
                Button { isPinned.toggle() } label: {
                    Image(systemName: isPinned ? "pin.fill" : "pin")
                        .foregroundStyle(isPinned ? Color.accentColor : .secondary)
                        .frame(width: 28, height: 28)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(pinAction)
                .help(pinAction)
            }
        }
        .padding(.horizontal, 8)
        .frame(height: 34)
    }

    private var pinAction: String {
        isPinned ? words("Unpin outline", "取消固定大纲") : words("Pin outline", "固定大纲")
    }

    private var headerTitle: some View {
        HStack(spacing: 5) {
            if inGutter && !isPinned {
                Image(systemName: "line.3.horizontal")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .accessibilityHidden(true)
            }
            Text(words("Document Outline", "文稿大纲"))
                .font(.subheadline.weight(.semibold))
                .lineLimit(1)
                .accessibilityAddTraits(.isHeader)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
        .contentShape(Rectangle())
    }

    private func outlineRows(_ outline: MarkdownOutline) -> some View {
        let minimumLevel = outline.headings.map(\.level).min() ?? 1
        return ScrollViewReader { reader in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 2) {
                    ForEach(outline.headings) { heading in
                        let current = heading.offset == outline.currentOffset
                        Button { jump(heading) } label: {
                            Text(heading.title)
                                .font(.callout.weight(current ? .semibold : .regular))
                                .foregroundStyle(current ? Color.accentColor : .primary)
                                .lineLimit(2)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(.leading, 6 + 10 * CGFloat(heading.level - minimumLevel))
                                .padding(.trailing, 6)
                                .padding(.vertical, 5)
                                .background(current ? Color.accentColor.opacity(0.12) : .clear,
                                            in: RoundedRectangle(cornerRadius: 5))
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(words("Heading \(heading.level), \(heading.title)",
                                                  "第 \(heading.level) 级标题，\(heading.title)"))
                        .accessibilityAddTraits(current ? .isSelected : [])
                        .help(heading.title)
                        .id(heading.id)
                    }
                    if outline.isPartial {
                        Text(words("Showing the first \(MarkdownOutline.headingLimit.formatted()) headings.",
                                   "仅显示前 \(MarkdownOutline.headingLimit.formatted()) 个标题。"))
                            .font(.caption).foregroundStyle(.secondary)
                            .padding(6)
                    }
                }
                .padding(6)
            }
            .onAppear {
                if let offset = outline.currentOffset { reader.scrollTo(offset, anchor: .center) }
            }
            .onChange(of: outline.currentOffset) { offset in
                if let offset { reader.scrollTo(offset, anchor: .center) }
            }
        }
    }
}

/// Source-only fallback used when the local web editor cannot load. Offsets are the original NSString offsets.
enum NativeMarkdownHeadings {
    private static let metadata = try! NSRegularExpression(pattern:
        #"(?m)\A---[ \t]*\R[\s\S]*?(?:^---|^\.\.\.)[ \t]*(?=\R|$)"#)
    private static let atx = try! NSRegularExpression(pattern: #"^ {0,3}(#{1,6})(?:[ \t]+|$)(.*)$"#)
    private static let setext = try! NSRegularExpression(pattern: #"^ {0,3}(=+|-+)[ \t]*$"#)
    private static let list = try! NSRegularExpression(pattern: #"^ {0,3}(?:[-+*]|[0-9]{1,9}[.)])(?:[ \t]+|$)"#)
    private static let rule = try! NSRegularExpression(pattern: #"^ {0,3}(?:(?:\*[ \t]*){3,}|(?:-[ \t]*){3,}|(?:_[ \t]*){3,})$"#)
    private static let closingMarks = try! NSRegularExpression(pattern: #"[ \t]+#+[ \t]*$"#)
    private static let idSuffix = try! NSRegularExpression(pattern: #"[ \t]+\{#[^{}\s]+\}[ \t]*$"#)
    private static let links = try! NSRegularExpression(pattern: #"!?(?:\[([^\[\]]+)\])(?:\([^)]*\)|\[[^\]]*\])"#)
    private static let wiki = try! NSRegularExpression(pattern: #"\[\[(?:[^|\]]+\|)?([^|\]]+)\]\]"#)
    private static let inline = try! NSRegularExpression(pattern: #"(?<!\\)(`+|\*\*|__|~~|\*|_)(.+?)\1"#)

    static func extract(_ text: String, documentID: String, version: Int) -> MarkdownOutline {
        let source = text as NSString
        let prefix = NSRange(location: 0, length: min(source.length, 20_000))
        var offset = metadata.firstMatch(in: text, range: prefix)?.range.upperBound ?? 0
        // Start at the end of the metadata line so a closing delimiter cannot become an outline entry.
        if offset > 0, offset < source.length {
            var end = offset
            source.getLineStart(nil, end: &end, contentsEnd: nil, for: NSRange(location: offset, length: 0))
            offset = end
        }
        var headings: [MarkdownOutline.Heading] = []
        var paragraph: (offset: Int, text: String)?
        var fence: (marker: Character, count: Int)?
        var htmlEnd: String?
        var listIndent: Int?
        var partial = false
        var lineCount = 0

        func append(_ offset: Int, _ level: Int, _ raw: String) {
            let title = label(raw)
            guard !title.isEmpty else { return }
            if headings.count == MarkdownOutline.headingLimit { partial = true; return }
            headings.append(.init(offset: offset, level: level, title: title, version: version))
        }

        while offset < source.length && !partial {
            if lineCount.isMultiple(of: 128), Task.isCancelled { break }
            lineCount += 1
            let start = offset
            var end = 0
            var contentEnd = 0
            source.getLineStart(nil, end: &end, contentsEnd: &contentEnd, for: NSRange(location: start, length: 0))
            offset = end
            let line = source.substring(with: NSRange(location: start, length: contentEnd - start))
            let indentation = line.prefix { $0 == " " }.count
            let content = line.dropFirst(indentation)
            let trimmed = content.trimmingCharacters(in: .whitespaces)

            if let closing = htmlEnd {
                if content.lowercased().contains(closing) { htmlEnd = nil }
                continue
            }
            if let open = fence {
                let count = content.prefix { $0 == open.marker }.count
                if indentation <= 3, count >= open.count, content.dropFirst(count).allSatisfy(\.isWhitespace) {
                    fence = nil
                }
                continue
            }
            if trimmed.isEmpty { paragraph = nil; continue }
            if let listIndent, indentation >= listIndent { paragraph = nil; continue }
            listIndent = nil
            guard indentation <= 3, content.first != "\t" else { paragraph = nil; continue }

            if let marker = content.first, marker == "`" || marker == "~" {
                let count = content.prefix { $0 == marker }.count
                if count >= 3 && (marker == "~" || !content.dropFirst(count).contains("`")) {
                    fence = (marker, count)
                    paragraph = nil
                    continue
                }
            }
            if let closing = closingHTML(for: content) {
                if !content.lowercased().contains(closing) { htmlEnd = closing }
                paragraph = nil
                continue
            }

            let range = NSRange(line.startIndex..<line.endIndex, in: line)
            if let heading = atx.firstMatch(in: line, range: range),
               let marker = Range(heading.range(at: 1), in: line),
               let title = Range(heading.range(at: 2), in: line) {
                let raw = line[title]
                if !raw.allSatisfy({ $0 == "#" || $0.isWhitespace }) {
                    append(start, line[marker].count, replacing(closingMarks, in: String(raw), with: ""))
                }
                paragraph = nil
                continue
            }
            if let underline = setext.firstMatch(in: line, range: range),
               let marker = Range(underline.range(at: 1), in: line), let previous = paragraph {
                append(previous.offset, line[marker].first == "=" ? 1 : 2, previous.text)
                paragraph = nil
                continue
            }
            if let match = list.firstMatch(in: line, range: range) {
                listIndent = min(indentation + 5, match.range.length)
                paragraph = nil
                continue
            }
            if content.hasPrefix(">") || rule.firstMatch(in: line, range: range) != nil || trimmed.hasPrefix("[") && trimmed.contains("]:") {
                paragraph = nil
                continue
            }
            if let previous = paragraph, previous.text.utf8.count < 1_024 {
                paragraph = (previous.offset, previous.text + " " + trimmed.prefix(256))
            } else if paragraph == nil {
                paragraph = (start, String(trimmed.prefix(256)))
            }
        }
        return MarkdownOutline(documentID: documentID, headings: headings, version: version,
                               currentOffset: headings.first?.offset, isPartial: partial)
    }

    private static func closingHTML(for content: Substring) -> String? {
        if content.hasPrefix("<!--") { return "-->" }
        let lower = content.lowercased()
        for tag in ["pre", "script", "style", "textarea"] {
            if lower.hasPrefix("<" + tag + ">") || lower.hasPrefix("<" + tag + " ") { return "</" + tag + ">" }
        }
        return nil
    }

    private static func label(_ raw: String) -> String {
        let title = replacing(idSuffix, in: raw, with: "")
        let linked = replacing(links, in: replacing(wiki, in: title, with: "$1"), with: "$1")
        let unstyled = replacing(inline, in: linked, with: "$2")
        return String(unstyled.split(whereSeparator: \.isWhitespace).joined(separator: " ").prefix(160))
    }

    private static func replacing(_ expression: NSRegularExpression, in text: String, with template: String) -> String {
        expression.stringByReplacingMatches(in: text, range: NSRange(text.startIndex..<text.endIndex, in: text),
                                            withTemplate: template)
    }
}

@MainActor
final class NativeMarkdownOutlineActions: ObservableObject {
    @Published private(set) var outline: MarkdownOutline?
    private weak var editor: NSTextView?
    private var documentID: String?
    private var version = 0
    private var pending: Task<Void, Never>?
    private var scrollObservation: AnyCancellable?

    func attach(_ view: NSTextView, documentID: String) {
        self.editor = view
        self.documentID = documentID
        outline = nil
        if let clip = view.enclosingScrollView?.contentView {
            clip.postsBoundsChangedNotifications = true
            scrollObservation = NotificationCenter.default.publisher(for: NSView.boundsDidChangeNotification, object: clip)
                .sink { [weak self, weak view] _ in
                    guard let view, self?.editor === view else { return }
                    self?.updatePosition(in: view)
                }
        }
        schedule(in: view, delay: .zero)
    }

    func detach(_ view: NSTextView) {
        guard editor === view else { return }
        pending?.cancel()
        pending = nil
        scrollObservation = nil
        editor = nil
        documentID = nil
        outline = nil
    }

    func documentChanged(in view: NSTextView) {
        guard editor === view else { return }
        schedule(in: view, delay: .milliseconds(120))
    }

    func jump(to heading: MarkdownOutline.Heading) {
        guard let editor, let outline, heading.version == version, outline.headings.contains(heading),
              !editor.hasMarkedText(), heading.offset < (editor.string as NSString).length else { return }
        let range = NSRange(location: heading.offset, length: 1)
        if let manager = editor.layoutManager, let container = editor.textContainer,
           let scroll = editor.enclosingScrollView {
            let glyphs = manager.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
            manager.ensureLayout(forGlyphRange: glyphs)
            let rect = manager.boundingRect(forGlyphRange: glyphs, in: container)
            let clip = scroll.contentView
            let location = NSPoint(x: clip.bounds.minX, y: rect.minY + editor.textContainerOrigin.y - 16)
            clip.scroll(to: clip.constrainBoundsRect(NSRect(origin: location, size: clip.bounds.size)).origin)
            scroll.reflectScrolledClipView(clip)
        } else {
            editor.scrollRangeToVisible(range)
        }
        self.outline = outline.updatingPosition(heading.offset)
    }

    private func schedule(in view: NSTextView, delay: Duration) {
        pending?.cancel()
        version += 1
        let revision = version
        guard let documentID else { return }
        pending = Task { [weak self, weak view] in
            do { try await Task.sleep(for: delay) } catch { return }
            guard let self, let view, editor === view, version == revision else { return }
            let source = view.string
            let worker = Task.detached(priority: .utility) {
                NativeMarkdownHeadings.extract(source, documentID: documentID, version: revision)
            }
            let parsed = await withTaskCancellationHandler { await worker.value } onCancel: { worker.cancel() }
            guard !Task.isCancelled, editor === view, version == revision else { return }
            outline = parsed.updatingPosition(visiblePosition(in: view, headings: parsed.headings))
        }
    }

    private func updatePosition(in view: NSTextView) {
        guard let outline, outline.version == version else { return }
        let offset = visiblePosition(in: view, headings: outline.headings)
        if offset != outline.currentOffset { self.outline = outline.updatingPosition(offset) }
    }

    private func visiblePosition(in view: NSTextView, headings: [MarkdownOutline.Heading]) -> Int? {
        guard !headings.isEmpty, let manager = view.layoutManager, let container = view.textContainer else { return nil }
        let rect = view.visibleRect
        let end = view.bounds.maxY
        if view.bounds.height > rect.height + 1, rect.maxY >= end - 1 { return headings.last?.offset }
        let probe = NSPoint(x: 0, y: max(0, rect.minY - view.textContainerOrigin.y + 26))
        let glyph = manager.glyphIndex(for: probe, in: container)
        let character = manager.characterIndexForGlyph(at: glyph)
        return MarkdownOutline.precedingHeading(in: headings, at: character)?.offset
    }
}
