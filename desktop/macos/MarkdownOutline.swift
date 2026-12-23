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

struct MarkdownOutlineFrame: Equatable {
    var position: CGSize = .zero
    var size: CGSize = .zero
}

struct MarkdownEditorLayout: Equatable {
    let viewportWidth: CGFloat
    let textRight: CGFloat

    func trailingSpace(in editorWidth: CGFloat) -> CGFloat {
        // During window resizing, use the more conservative of the measured and current widths.
        max(0, min(viewportWidth, editorWidth) - textRight)
    }
}

struct MarkdownOutlinePlacement {
    private static let cardWidth: CGFloat = 216
    private static let inset: CGFloat = 12

    static func gutter(for width: CGFloat) -> CGFloat {
        let minimumEditorWidth: CGFloat = 460
        let minimumGutter = cardWidth + 2 * inset
        guard width >= minimumEditorWidth + minimumGutter else { return 0 }
        return min(320, max(minimumGutter, floor(width * 0.30)))
    }

    let width: CGFloat
    let height: CGFloat
    private let maximumSize: CGSize
    private let hasGutter: Bool
    private let travel: CGSize

    init(size: CGSize, gutter: CGFloat, headingCount: Int, preferredSize: CGSize = .zero,
         editorLayout: MarkdownEditorLayout? = nil) {
        let margin = 2 * Self.inset
        hasGutter = gutter > 0
        let trailingSpace = editorLayout?.trailingSpace(in: size.width - gutter) ?? 0
        let outlineAreaWidth = hasGutter ? gutter + trailingSpace : min(size.width, 320)
        maximumSize = CGSize(width: max(0, outlineAreaWidth - margin),
                             height: max(0, size.height - margin))
        // The default leaves room to move the outline even in the narrowest gutter.
        let defaultWidth = hasGutter ? min(Self.cardWidth, max(0, gutter - margin - 32)) : Self.cardWidth
        let defaultHeight = min(max(310, floor(size.height * 0.75)), 54 + CGFloat(headingCount) * 32)
        width = min(maximumSize.width, preferredSize.width > 0 ? max(144, preferredSize.width) : defaultWidth)
        height = min(maximumSize.height, preferredSize.height > 0 ? max(96, preferredSize.height) : defaultHeight)
        travel = CGSize(width: hasGutter ? maximumSize.width - width : 0,
                        height: hasGutter ? maximumSize.height - height : 0)
    }

    func insets(at position: CGSize) -> EdgeInsets {
        let visible = clamped(position)
        return EdgeInsets(top: Self.inset + visible.height, leading: 0,
                          bottom: 0, trailing: Self.inset + visible.width)
    }

    func position(after translation: CGSize, from current: CGSize) -> CGSize {
        let visible = clamped(current)
        let moved = clamped(CGSize(width: visible.width - translation.width,
                                   height: visible.height + translation.height))
        return CGSize(width: travel.width > 0 ? moved.width : current.width,
                      height: travel.height > 0 ? moved.height : current.height)
    }

    func resized(by translation: CGSize, from frame: MarkdownOutlineFrame) -> MarkdownOutlineFrame {
        let anchor = clamped(frame.position)
        let availableWidth = maximumSize.width - anchor.width
        let availableHeight = maximumSize.height - anchor.height
        let resizedWidth = min(availableWidth, max(min(144, width), width - translation.width))
        let resizedHeight = min(availableHeight, max(min(96, height), height + translation.height))
        return MarkdownOutlineFrame(position: hasGutter ? anchor : frame.position,
                                    size: CGSize(width: resizedWidth == width ? frame.size.width : resizedWidth,
                                                 height: resizedHeight == height ? frame.size.height : resizedHeight))
    }

    private func clamped(_ position: CGSize) -> CGSize {
        CGSize(width: min(travel.width, max(0, position.width)),
               height: min(travel.height, max(0, position.height)))
    }
}

@MainActor
final class MarkdownOutlineDrag: ObservableObject {
    @Published private(set) var frame: MarkdownOutlineFrame?
    private var start: MarkdownOutlineFrame?

    func update(from saved: MarkdownOutlineFrame, change: (MarkdownOutlineFrame) -> MarkdownOutlineFrame) {
        let origin = start ?? frame ?? saved
        start = origin
        frame = change(origin)
    }

    func finish(from saved: MarkdownOutlineFrame,
                change: (MarkdownOutlineFrame) -> MarkdownOutlineFrame) -> MarkdownOutlineFrame? {
        guard let start else { return nil }
        let final = change(start)
        self.start = nil
        // Keep the dropped frame until the scene storage bindings have caught up.
        frame = final == saved ? nil : final
        return final
    }

    func didSave(_ saved: MarkdownOutlineFrame) {
        if start == nil, frame == saved { frame = nil }
    }

    func cancel() {
        guard start != nil else { return }
        start = nil
        frame = nil
    }
}

struct MarkdownOutlineView: View {
    let outline: MarkdownOutline
    let gutter: CGFloat
    let editorLayout: MarkdownEditorLayout?
    @Binding var rightOffset: Double
    @Binding var topOffset: Double
    @Binding var preferredWidth: Double
    @Binding var preferredHeight: Double
    let jump: (MarkdownOutline.Heading) -> Void
    @StateObject private var drag = MarkdownOutlineDrag()
    @GestureState private var gestureActive = false
    @Namespace private var dragSpace

    private var savedFrame: MarkdownOutlineFrame {
        MarkdownOutlineFrame(position: CGSize(width: rightOffset, height: topOffset),
                             size: CGSize(width: preferredWidth, height: preferredHeight))
    }

    var body: some View {
        GeometryReader { geometry in
            let frame = drag.frame ?? savedFrame
            let placement = MarkdownOutlinePlacement(size: geometry.size, gutter: gutter,
                                                     headingCount: outline.headings.count, preferredSize: frame.size,
                                                     editorLayout: editorLayout)
            let resting = MarkdownOutlinePlacement(size: geometry.size, gutter: gutter,
                                                   headingCount: outline.headings.count, preferredSize: savedFrame.size,
                                                   editorLayout: editorLayout)
            let shape = RoundedRectangle(cornerRadius: ReaderLook.cornerLarge)
            VStack(alignment: .leading, spacing: 0) {
                header.gesture(dragGesture { origin, translation in
                    var moved = origin
                    moved.position = resting.position(after: translation, from: origin.position)
                    return moved
                }, including: gutter > 0 ? .all : .none)
                outlineRows(outline)
                resizeHandle(resting)
            }
            .frame(width: placement.width, height: placement.height, alignment: .topLeading)
            .background(Color(nsColor: .windowBackgroundColor), in: shape)
            .clipShape(shape)
            .overlay { shape.strokeBorder(.primary.opacity(0.12)).allowsHitTesting(false) }
            .contentShape(shape)
            .shadow(color: .black.opacity(0.14), radius: 8, y: 3)
            .padding(placement.insets(at: frame.position))
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topTrailing)
        }
        .coordinateSpace(name: dragSpace)
        .onChange(of: savedFrame) { drag.didSave($0) }
        .onChange(of: gestureActive) { active in
            // Let onEnded commit the drop before treating the gesture reset as a cancellation.
            if !active { DispatchQueue.main.async { drag.cancel() } }
        }
    }

    private var header: some View {
        Text(words("Outline", "大纲"))
            .font(.caption)
            .foregroundStyle(.secondary)
            .lineLimit(1)
            .accessibilityAddTraits(.isHeader)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 12)
            .frame(height: 26)
            .contentShape(Rectangle())
    }

    private func resizeHandle(_ placement: MarkdownOutlinePlacement) -> some View {
        Image(systemName: "arrow.up.right.and.arrow.down.left")
            .font(.system(size: ReaderLook.size9, weight: .semibold))
            .foregroundStyle(.secondary)
            .frame(width: 28, height: 16)
            .contentShape(Rectangle())
            .help(words("Drag to resize the outline", "拖动调整大纲大小"))
            .accessibilityLabel(words("Resize outline", "调整大纲大小"))
            .accessibilityAdjustableAction { direction in
                let change: CGFloat = direction == .increment ? 32 : -32
                save(placement.resized(by: CGSize(width: 0, height: change), from: savedFrame))
            }
            .gesture(dragGesture { origin, translation in placement.resized(by: translation, from: origin) })
    }

    private func dragGesture(_ change: @escaping (MarkdownOutlineFrame, CGSize) -> MarkdownOutlineFrame) -> some Gesture {
        DragGesture(coordinateSpace: .named(dragSpace))
            .updating($gestureActive) { _, active, _ in active = true }
            .onChanged { event in drag.update(from: savedFrame) { change($0, event.translation) } }
            .onEnded { event in
                if let final = drag.finish(from: savedFrame, change: { change($0, event.translation) }) { save(final) }
            }
    }

    private func save(_ frame: MarkdownOutlineFrame) {
        rightOffset = frame.position.width
        topOffset = frame.position.height
        preferredWidth = frame.size.width
        preferredHeight = frame.size.height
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
                                .foregroundStyle(.primary)
                                .lineLimit(2)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(.leading, 6 + 10 * CGFloat(heading.level - minimumLevel))
                                .padding(.trailing, 6)
                                .padding(.vertical, 5)
                                .background(current ? Color.secondary.opacity(0.12) : .clear,
                                            in: RoundedRectangle(cornerRadius: ReaderLook.cornerSmall))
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
