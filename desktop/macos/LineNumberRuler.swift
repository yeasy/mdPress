import AppKit

/// Line numbers beside the native Markdown source editor, used for files the
/// Live Preview editor can't open. Each number sits on the first visual line
/// of its source line, so a wrapped paragraph keeps one number.
final class LineNumberRuler: NSRulerView {
    private weak var textView: NSTextView?
    private var lineStarts: [Int]?
    private var observers: [NSObjectProtocol] = []

    /// Shows or hides the ruler for `editor`, adding it the first time.
    @MainActor
    static func show(_ visible: Bool, for editor: NSTextView, in scroll: NSScrollView) {
        if visible, !(scroll.verticalRulerView is LineNumberRuler) {
            scroll.verticalRulerView = LineNumberRuler(textView: editor, scroll: scroll)
        }
        if scroll.hasVerticalRuler != visible { scroll.hasVerticalRuler = visible }
        if scroll.rulersVisible != visible { scroll.rulersVisible = visible }
    }

    init(textView: NSTextView, scroll: NSScrollView) {
        self.textView = textView
        super.init(scrollView: scroll, orientation: .verticalRuler)
        clientView = textView
        ruleThickness = 40
        // Since macOS 14 a view draws past its bounds unless told not to,
        // and the background below would cover the editor.
        if #available(macOS 14, *) { clipsToBounds = true }
        let center = NotificationCenter.default
        observers.append(center.addObserver(forName: NSText.didChangeNotification, object: textView,
                                            queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.textChanged() }
        })
        scroll.contentView.postsBoundsChangedNotifications = true
        observers.append(center.addObserver(forName: NSView.boundsDidChangeNotification, object: scroll.contentView,
                                            queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.needsDisplay = true }
        })
    }

    required init(coder: NSCoder) { fatalError("init(coder:) is not supported") }

    deinit {
        observers.forEach(NotificationCenter.default.removeObserver)
    }

    /// The text changes without a notification when the document is
    /// replaced from disk, so the line table is rebuilt whenever it is stale.
    func textChanged() {
        lineStarts = nil
        needsDisplay = true
    }

    /// Where each line starts. A line ends at LF, CRLF or a lone CR, as
    /// the editor breaks it.
    private func starts(of text: NSString) -> [Int] {
        if let lineStarts, lineStarts.last.map({ $0 <= text.length }) == true { return lineStarts }
        var starts = [0]
        let length = text.length
        var index = 0
        while index < length {
            let unit = text.character(at: index)
            if unit == 10 {
                starts.append(index + 1)
            } else if unit == 13 {
                if index + 1 < length, text.character(at: index + 1) == 10 { index += 1 }
                starts.append(index + 1)
            }
            index += 1
        }
        lineStarts = starts
        return starts
    }

    override func drawHashMarksAndLabels(in rect: NSRect) {
        guard let textView, let layout = textView.layoutManager, let container = textView.textContainer else { return }
        NSColor.textBackgroundColor.setFill()
        rect.intersection(bounds).fill()
        let text = textView.string as NSString
        let starts = starts(of: text)
        lineStarts = starts
        let digits = max(3, String(starts.count).count)
        let font = NSFont.monospacedDigitSystemFont(ofSize: 11, weight: .regular)
        let width = ceil(CGFloat(digits) * ("8" as NSString).size(withAttributes: [.font: font]).width) + 16
        if abs(ruleThickness - width) > 0.5 {
            ruleThickness = width
            return
        }
        let visible = textView.visibleRect
        let glyphs = layout.glyphRange(forBoundingRect: visible, in: container)
        let characters = layout.characterRange(forGlyphRange: glyphs, actualGlyphRange: nil)
        let caret = textView.selectedRange().location
        // The first line whose start is at or before the first visible character.
        var line = max(0, (starts.lastIndex { $0 <= characters.location }) ?? 0)
        let origin = textView.textContainerOrigin
        while line < starts.count {
            let start = starts[line]
            if start > NSMaxRange(characters) { break }
            let fragment: NSRect
            if start >= text.length {
                // The empty line after a final newline.
                fragment = layout.extraLineFragmentRect
                if fragment.isEmpty { break }
            } else {
                let glyph = layout.glyphIndexForCharacter(at: start)
                fragment = layout.lineFragmentRect(forGlyphAt: glyph, effectiveRange: nil)
            }
            let y = convert(NSPoint(x: 0, y: fragment.minY + origin.y), from: textView).y
            let next = line + 1 < starts.count ? starts[line + 1] : text.length + 1
            let current = caret >= start && caret < next
            let label = "\(line + 1)" as NSString
            let attributes: [NSAttributedString.Key: Any] = [
                .font: font,
                .foregroundColor: current ? NSColor.labelColor : NSColor.tertiaryLabelColor,
            ]
            let size = label.size(withAttributes: attributes)
            let baseline = (textView.font?.ascender ?? 11) - font.ascender
            label.draw(at: NSPoint(x: ruleThickness - size.width - 8, y: y + max(0, baseline)), withAttributes: attributes)
            line += 1
        }
    }
}
