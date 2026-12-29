import PDFKit

/// A PDF on screen, for ReaderTranslation: the words of a paragraph give way
/// to its translation where they stand. A page at a time is read, the ones on
/// screen and then the one after them.
@MainActor
final class PDFTranslationPage: NSObject, TranslationPage {
    let isFixed = true
    var view: NSView { pdf }
    var chapter: String { String(shown.first ?? 0) }

    private let pdf: PDFView
    private let reader: PDFPassageReader
    private var passages: [Int: [PDFPassage]] = [:]
    private var reading: Set<Int> = []
    private var seen: [Int] = []
    /// The pages ReaderTranslation was told of, and may ask for.
    private var asked: Set<Int> = []
    private var known: [String: String] = [:]
    private var taken: Set<String> = []
    private var language = "", engine = ""
    private var isOn = false, isRedrawing = false
    private var (events, news) = AsyncStream.makeStream(of: [String: Any].self, bufferingPolicy: .bufferingNewest(1))

    init(_ pdf: PDFView) {
        self.pdf = pdf
        reader = PDFPassageReader(url: pdf.document?.documentURL)
        super.init()
        NotificationCenter.default.addObserver(self, selector: #selector(moved), name: NSView.boundsDidChangeNotification,
                                               object: pdf.documentView?.enclosingScrollView?.contentView)
    }

    /// The pages on screen. PDFKit's own list of them is late, and empty at times.
    private var shown: [Int] {
        let ends = [pdf.bounds.minY, pdf.bounds.maxY].compactMap {
            pdf.page(for: CGPoint(x: pdf.bounds.midX, y: $0), nearest: true).flatMap { pdf.document?.index(for: $0) }
        }
        return ends.min().map { Array($0...ends.max()!) } ?? []
    }
    private var next: Int? { shown.last.flatMap { $0 + 1 < pdf.document?.pageCount ?? 0 ? $0 + 1 : nil } }

    private func open(_ page: Int) -> [PDFPassage] { passages[page, default: []].filter { known[$0.text] == nil } }

    // MARK: - Messages

    func prepare() {}

    func send(_ message: String, _ arguments: [String: Any]) { _ = answer(message, arguments) }

    func call(_ message: String, _ arguments: [String: Any]) async throws -> Any? {
        guard message == "event()" else { return answer(message, arguments) }
        return await events.first { _ in true }
    }

    private func answer(_ message: String, _ arguments: [String: Any]) -> Any? {
        switch message {
        case "start(settings)":
            guard let settings = arguments["settings"] as? [String: Any] else { return nil }
            if settings["anew"] as? Bool == true {
                (events, news) = AsyncStream.makeStream(bufferingPolicy: .bufferingNewest(1))
                taken = []
                asked = []
            }
            if language != settings["language"] as? String || engine != settings["engine"] as? String { known = [:] }
            language = settings["language"] as? String ?? ""
            engine = settings["engine"] as? String ?? ""
            known.merge(settings["known"] as? [String: String] ?? [:]) { $1 }
            isOn = true
            passages.keys.forEach(draw)
            look()
        case "stop()":
            isOn = false
            taken = []
            passages.keys.forEach(draw)
        case "forget()":
            known = [:]
            taken = []
            asked = []
            passages.keys.forEach(draw)
        case "learn(pairs)":
            guard let pairs = arguments["pairs"] as? [String: String] else { return nil }
            known.merge(pairs) { $1 }
            taken.subtract(pairs.keys)
            for (page, passages) in passages where passages.contains(where: { pairs[$0.text] != nil }) { draw(page) }
        case "release()": taken = []
        case "announce()": announce()
        case "next(size)": return batch(arguments["size"] as? Int ?? 0)
        case "count()":
            let total = shown.reduce(0) { $0 + passages[$1, default: []].count }, open = shown.reduce(0) { $0 + open($1).count }
            return ["total": total, "open": open, "waiting": open > 0]
        case "texts()": return shown.flatMap { page in passages[page, default: []].map { ["text": $0.text, "chapter": String(page)] } }
        default: break
        }
        return nil
    }

    @objc private func moved() {
        if isOn, shown != seen { look() }
    }

    /// Reads the pages on screen and the one after them, if that is not done.
    private func look() {
        guard isOn else { return }
        seen = shown
        for page in seen + [next].compactMap({ $0 }) where passages[page] == nil && reading.insert(page).inserted {
            Task { [weak self, reader] in
                let found = await reader.passages(on: page)
                guard let self else { return }
                reading.remove(page)
                passages[page] = found
                draw(page)
                announce()
            }
        }
        announce()
    }

    /// Asks for what is on screen, and for the next page once that is done.
    private func announce() {
        guard isOn else { return }
        let unread = shown.filter { passages[$0] == nil || !open($0).isEmpty }
        let wanted = (unread.isEmpty ? [next].compactMap { $0 } : unread).filter { !open($0).isEmpty }
        guard !wanted.isEmpty else { return }
        asked.formUnion(wanted)
        news.yield(["wanted": wanted.map(String.init), "sample": wanted.flatMap(open).map(\.text).joined(separator: "\n")])
    }

    private func batch(_ size: Int) -> [[String: Any]] {
        var batch: [[String: Any]] = [], length = 0
        for page in shown + [next].compactMap({ $0 }) where asked.contains(page) {
            var before = ""
            for passage in passages[page, default: []] {
                defer { before = passage.text }
                guard known[passage.text] == nil, !taken.contains(passage.text) else { continue }
                guard batch.isEmpty || length + passage.text.count <= size else { return batch }
                length += passage.text.count
                taken.insert(passage.text)
                batch.append(["text": passage.text, "chapter": String(page), "before": String(before.suffix(300))])
            }
        }
        return batch
    }

    private func draw(_ index: Int) {
        guard let page = pdf.document?.page(at: index) as? TranslatedPDFPage else { return }
        let drawings = isOn ? passages[index, default: []].compactMap { passage in
            known[passage.text].flatMap { $0.isEmpty ? nil : passage.drawing(of: $0, in: language) }
        } : []
        guard !drawings.isEmpty || !page.drawings.isEmpty else { return }
        page.drawings = drawings
        redraw()
    }

    /// PDFKit keeps pictures of its pages, and only another scale makes it
    /// draw them again. What comes at the same time is drawn together.
    private func redraw() {
        guard !isRedrawing else { return }
        isRedrawing = true
        Task { [weak self] in
            guard let self else { return }
            isRedrawing = false
            let scale = pdf.scaleFactor, fits = pdf.autoScales
            pdf.scaleFactor = scale * 1.0001
            pdf.scaleFactor = scale
            pdf.autoScales = fits
        }
    }
}

/// A page that draws translations over the words they stand for. PDFKit draws
/// it on threads of its own, at whatever scale it is seen.
final class TranslatedPDFPage: PDFPage {
    struct Drawing: @unchecked Sendable {
        let paper: CGColor
        let area: CGRect
        let text: CTFrame
    }

    /// PDFKit makes its pages without running Swift's initializers, so one
    /// cannot have a stored property. This kind is safe across threads.
    var drawings: [Drawing] {
        get { objc_getAssociatedObject(self, Self.key) as? [Drawing] ?? [] }
        set { objc_setAssociatedObject(self, Self.key, newValue, .OBJC_ASSOCIATION_RETAIN) }
    }

    private static let key = UnsafeRawPointer(UnsafeMutablePointer<UInt8>.allocate(capacity: 1))

    override func draw(with box: PDFDisplayBox, to context: CGContext) {
        super.draw(with: box, to: context)
        let drawings = drawings
        context.saveGState()
        for drawing in drawings {
            context.setFillColor(drawing.paper)
            context.fill(drawing.area)
        }
        context.textMatrix = .identity
        for drawing in drawings { CTFrameDraw(drawing.text, context) }
        context.restoreGState()
    }
}

/// A paragraph, heading or list item of a page, in the page's coordinates.
struct PDFPassage: @unchecked Sendable {
    let text: String
    let area: CGRect
    /// How far a single line may go on to the right.
    let limit: CGFloat
    let lines: Int
    let size: CGFloat
    /// How far the lines after the first stand in, as in a list.
    let hang: CGFloat
    let isBold: Bool
    let alignment: NSTextAlignment
    let ink: CGColor
    let paper: CGColor

    /// The translation in the place of the original, a little smaller if it
    /// has to be. Without room for it the original stays.
    func drawing(of translation: String, in language: String) -> TranslatedPDFPage.Drawing? {
        var translation = translation
        let paragraph = NSMutableParagraphStyle(), mark = text.prefix { $0 != " " }
        if hang > 0, translation.hasPrefix(mark) {
            translation = mark + "\t" + translation.dropFirst(mark.count).drop { $0 == " " }
            paragraph.headIndent = hang
            paragraph.tabStops = [NSTextTab(textAlignment: .natural, location: hang)]
        }
        // Lines are filled by their spaces. Those beside Chinese text are not
        // needed, as the type itself keeps Latin words a little apart.
        translation = translation.replacingOccurrences(of: #"(?<=[\p{Han}\p{Hiragana}\p{Katakana}]) +| +(?=[\p{Han}\p{Hiragana}\p{Katakana}])"#,
                                                       with: "", options: .regularExpression)
        paragraph.alignment = alignment == .natural && lines > 2 ? .justified : alignment
        let isOne = lines == 1
        let width = isOne && alignment == .natural ? max(area.width, limit - area.minX) : area.width + 1
        let height = isOne ? size * 1.6 : area.height + size * 0.4
        let looser: [(CGFloat, CGFloat)] = [(1, 1.4), (1, 1.3), (1, 1.2)]
        for (scale, leading) in looser + stride(from: 0.95, to: 0.6, by: -0.05).map({ ($0, 1.2) }) {
            let size = size * scale
            paragraph.minimumLineHeight = size * leading
            paragraph.maximumLineHeight = size * leading
            let string = NSAttributedString(string: translation, attributes: [
                .font: NSFont.systemFont(ofSize: size, weight: isBold ? .semibold : .regular), .paragraphStyle: paragraph,
                .init(kCTForegroundColorAttributeName as String): ink, .init(kCTLanguageAttributeName as String): language
            ])
            let setter = CTFramesetterCreateWithAttributedString(string)
            var fitting = CFRange()
            let needed = CTFramesetterSuggestFrameSizeWithConstraints(setter, CFRange(), nil, CGSize(width: width, height: height), &fitting)
            if fitting.length == string.length {
                // One line keeps its middle, more keep their top.
                let top = isOne ? area.midY + needed.height / 2 : area.maxY + size * 0.12
                let frame = CGRect(x: area.minX, y: top - needed.height - 1, width: width, height: needed.height + 1)
                return .init(paper: paper, area: area.insetBy(dx: -1, dy: isOne ? -1 : -2.5),
                             text: CTFramesetterCreateFrame(setter, CFRange(), CGPath(rect: frame, transform: nil), nil))
            }
        }
        return nil
    }
}

/// Finds the passages of a page. It has the document to itself, so that the
/// window never waits for it.
actor PDFPassageReader {
    private typealias Line = PDFMarkdownImport.Line
    private let url: URL?
    private lazy var document = url.flatMap(PDFDocument.init(url:))

    init(url: URL?) { self.url = url }

    func passages(on index: Int) -> [PDFPassage] {
        guard let page = document?.page(at: index), page.rotation == 0 else { return [] }
        return autoreleasepool { Self.passages(of: page, index: index) }
    }

    /// Only text that is safe to replace: tables, formulas and code stay.
    static func passages(of page: PDFPage, index: Int) -> [PDFPassage] {
        let lines = PDFMarkdownImport.pageLines(page, index: index, gap: 1.6)
        guard !lines.isEmpty, let picture = Picture(page) else { return [] }
        let bounds = page.bounds(for: .cropBox), body = PDFMarkdownImport.bodySize(lines)
        var code = PDFMarkdownImport.codeLines(lines, body: body, margin: lines.map(\.rect.minX).min() ?? 0)
        // PDFKit breaks lines of code at some signs. The rest is code as well.
        for order in [Array(lines.indices), lines.indices.reversed()] {
            for index in order where !code[index] {
                let line = lines[index]
                guard line.size < body - 0.5 || line.text.contains(where: "_(){}[]=<>;`".contains), line.text.split(separator: " ").count < 7 else { continue }
                code[index] = lines.indices.contains { code[$0] && lines[$0].size == line.size && abs(lines[$0].rect.minY - line.rect.minY) < body * 1.6 }
            }
        }
        var blocks: [[Line]] = []
        for (line, isCode) in zip(lines, code) where !isCode {
            if let block = blocks.last, continues(block, line) { blocks[blocks.count - 1].append(line) } else { blocks.append([line]) }
        }
        let areas = blocks.map { $0.dropFirst().reduce($0[0].rect) { $0.union($1.rect) } }
        // PDFKit takes some fonts for bold ones. Then only headings are.
        let plain = zip(lines, code).filter { !$0.1 && abs($0.0.size - body) < 0.7 }.map(\.0)
        let allBold = plain.filter(\.bold).count * 4 > plain.count
        let whole = lines.dropFirst().reduce(lines[0].rect) { $0.union($1.rect) }
        let columns = zip(blocks, areas).filter { $0.0.count > 1 }.map(\.1)
        return zip(blocks, areas).compactMap { block, area in
            let text = block.dropFirst().reduce(block[0].text) { joined($0, $1) }.trimmingCharacters(in: .whitespaces)
            // A word in small type is a label of a figure.
            let isLabel = block.count == 1 && block[0].size < body - 1 && text.split(separator: " ").count < 2
            // PDFKit can put a letter in the wrong line. What reaches into others stays.
            let isApart = !lines.contains { line in
                let shared = line.rect.intersection(area)
                return shared.width > 4 && shared.height > line.rect.height * 0.35 && !block.contains { $0.rect == line.rect }
            }
            guard isProse(text), !isLabel, isApart, !block.contains(where: \.isSet), !isRagged(block, area),
                  !(block.count < 4 && isCell(area, beside: lines, on: bounds)) else { return nil }
            let onPage = CGRect(x: area.minX + bounds.minX, y: bounds.maxY - area.maxY, width: area.width, height: area.height)
            guard let (ink, paper) = picture.colors(in: area) else { return nil }
            let column = columns.first { $0.minX - 2 <= area.minX && $0.maxX + 2 >= area.maxX && $0 != area }
                ?? whole
            let isCentered = abs(column.midX - area.midX) < body * 0.6 && area.minX - column.minX > body * 2
            let isRight = block.count == 1 && area.minX > column.midX && abs(area.maxX - whole.maxX) < 2
            let right = lines.filter { $0.rect.minX >= area.maxX && $0.rect.minY < area.maxY && $0.rect.maxY > area.minY }.map(\.rect.minX).min()
            return PDFPassage(text: text, area: onPage, limit: bounds.minX + min(right.map { $0 - 6 } ?? .infinity, max(column.maxX, area.maxX)),
                              lines: block.count, size: block[0].size, hang: block.count > 1 && isItem(text) ? max(0, block[1].rect.minX - area.minX) : 0,
                              isBold: block[0].bold && (!allBold || block[0].size > body * 1.1),
                              alignment: isCentered ? .center : isRight ? .right : .natural, ink: ink, paper: paper)
        }
    }

    private static func continues(_ block: [Line], _ line: Line) -> Bool {
        guard let last = block.last, let first = block.first else { return false }
        let gap = line.rect.minY - last.rect.maxY, left = block.map(\.rect.minX).min()!, right = block.map(\.rect.maxX).max()!
        let shared = min(right, line.rect.maxX) - max(left, line.rect.minX)
        let isIndented = block.count > 1 && line.rect.minX - last.rect.minX > line.size * 0.8
        let hasEnded = last.rect.maxX < right - line.size * 3 && last.text.last.map(".:!?。：！？".contains) == true
        return gap < line.size * 0.6 && gap > -line.size * 0.9 && shared > min(right - left, line.rect.width) * 0.5
            && abs(line.size - first.size) < 0.7 && line.bold == first.bold && !isItem(line.text) && !isIndented && !hasEnded
    }

    private static func isItem(_ text: String) -> Bool {
        text.range(of: #"^\s*([•◦▪‣·∗*–—]|\(?\d{1,3}[.)]|\[\d+\]|\(?[a-z][.)])\s"#, options: .regularExpression) != nil
    }

    /// A hyphen at the end of a line, before a small letter, mostly breaks a word.
    private static func joined(_ text: String, _ line: Line) -> String {
        if line.continuesWord { return text + line.text }
        if text.last == "-", text.dropLast().last?.isLetter == true, line.text.first?.isLowercase == true { return text.dropLast() + line.text }
        return PDFMarkdownImport.join(text, line.text)
    }

    /// Words, and not a number, a formula or a line of a table of contents.
    private static func isProse(_ text: String) -> Bool {
        let letters = text.filter(\.isLetter).count
        return letters >= 3 && letters * 2 >= text.count && text.range(of: #"(\. ?){4}"#, options: .regularExpression) == nil
    }

    /// Lines that end anywhere are not a paragraph: an algorithm, an address.
    private static func isRagged(_ block: [Line], _ area: CGRect) -> Bool {
        let short = block.dropLast().filter { $0.rect.width < area.width * 0.8 }.count
        return block.count > 2 && short * 3 >= block.count
    }

    /// Whether it is one of several short pieces side by side, as in a table
    /// or a figure, or stands beside a formula.
    private static func isCell(_ area: CGRect, beside lines: [Line], on bounds: CGRect) -> Bool {
        guard area.width < bounds.width * 0.3 else { return false }
        let row = lines.filter { $0.rect.midY > area.minY && $0.rect.midY < area.maxY && !area.contains(CGPoint(x: $0.rect.midX, y: $0.rect.midY)) }
        return row.filter { $0.rect.width < bounds.width * 0.3 }.count >= 2
            || row.contains { $0.isSet && max($0.rect.minX - area.maxX, area.minX - $0.rect.maxX) < $0.size * 6 }
    }

    /// The page as it looks, to find the colours of a passage.
    private struct Picture {
        private let context: CGContext

        init?(_ page: PDFPage) {
            let bounds = page.bounds(for: .cropBox)
            guard bounds.width > 0, bounds.width * bounds.height < 2e7,
                  let context = CGContext(data: nil, width: Int(bounds.width), height: Int(bounds.height), bitsPerComponent: 8, bytesPerRow: 0,
                                          space: CGColorSpace(name: CGColorSpace.sRGB)!, bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue) else { return nil }
            context.setFillColor(.white)
            context.fill(CGRect(origin: .zero, size: bounds.size))
            page.draw(with: .cropBox, to: context)
            self.context = context
        }

        /// Its text and its ground. None if the ground is a picture.
        func colors(in area: CGRect) -> (ink: CGColor, paper: CGColor)? {
            guard let data = context.data?.assumingMemoryBound(to: UInt8.self) else { return nil }
            let area = area.insetBy(dx: -2, dy: -1).intersection(CGRect(x: 0, y: 0, width: context.width, height: context.height)).integral
            guard !area.isEmpty else { return nil }
            var counts: [SIMD3<Int>: Int] = [:], around: [SIMD3<Int>: Int] = [:]
            for y in Int(area.minY)..<min(Int(area.maxY), context.height) {
                for x in Int(area.minX)..<min(Int(area.maxX), context.width) {
                    let pixel = data + y * context.bytesPerRow + x * 4
                    let color = SIMD3(Int(pixel[0]), Int(pixel[1]), Int(pixel[2]))
                    counts[color, default: 0] += 1
                    if y == Int(area.minY) || y == Int(area.maxY) - 1 || x == Int(area.minX) { around[color, default: 0] += 1 }
                }
            }
            guard let paper = around.max(by: { $0.value < $1.value })?.key, counts[paper]! * 3 > counts.values.reduce(0, +) else { return nil }
            // The strokes are thin: what is furthest from the ground is the ink.
            func distance(_ color: SIMD3<Int>) -> Int { let apart = color &- paper; return (apart &* apart).wrappedSum() }
            let ink = counts.keys.max { distance($0) < distance($1) } ?? paper
            func color(_ value: SIMD3<Int>) -> CGColor {
                CGColor(srgbRed: Double(value.x) / 255, green: Double(value.y) / 255, blue: Double(value.z) / 255, alpha: 1)
            }
            return (color(ink), color(paper))
        }
    }
}
