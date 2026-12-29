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
    private(set) var isOn = false
    private var isRedrawing = false
    var searchSaved: ((String, Int) async -> [Int: [String: String]])?
    var prepareJump: ((Int) -> Void)?
    var rememberReused: ((Int, [String: String]) -> Void)?
    /// Discard old quotations immediately when their text may have changed.
    /// A newly translated page only calls for updating the list of matches.
    var onChange: ((_ invalidated: Bool) -> Void)?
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

    struct Hit {
        let page: Int
        let area: CGRect
        let original: String
        let translation: String
    }

    /// Saved translations can outlive the text they were made from. Check
    /// each candidate against today's PDF before offering a jump or a quote.
    func matches(_ term: String) async -> [Hit] {
        guard isOn, let document = pdf.document else { return [] }
        let saved = await searchSaved?(term, document.pageCount) ?? [:]
        let pages = Set(passages.keys).union(saved.keys)
        var results = [Hit]()
        for page in pages.sorted() {
            guard !Task.isCancelled, isOn else { return [] }
            let paragraphs: [PDFPassage]
            if let loaded = passages[page] { paragraphs = loaded }
            else { paragraphs = await reader.passages(on: page) }
            for passage in paragraphs {
                guard let translated = known[passage.text] ?? saved[page]?[passage.text] else { continue }
                let text = TranslationMarks.plain(translated)
                guard text.localizedCaseInsensitiveContains(term) else { continue }
                results.append(Hit(page: page, area: passage.area, original: TranslationMarks.plain(passage.text), translation: text))
            }
        }
        return results
    }

    /// PDFKit selects original characters. Translation is a paragraph-level
    /// operation: never silently attribute another cell or a second paragraph.
    func translation(for selection: PDFSelection) -> String? {
        guard isOn, selection.pages.count == 1, let page = selection.pages.first,
              let index = pdf.document?.index(for: page), let paragraphs = passages[index] else { return nil }
        let lines = selection.selectionsByLine().map { $0.bounds(for: page) }
        guard !lines.isEmpty else { return nil }
        let candidates = paragraphs.filter { paragraph in
            lines.allSatisfy { line in
                paragraph.area.insetBy(dx: -2, dy: -2).contains(CGPoint(x: line.midX, y: line.midY))
            }
        }
        guard candidates.count == 1, let value = known[candidates[0].text], !value.isEmpty else { return nil }
        return TranslationMarks.plain(value)
    }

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
            let changed = language != settings["language"] as? String || engine != settings["engine"] as? String
            if changed { known = [:] }
            language = settings["language"] as? String ?? ""
            engine = settings["engine"] as? String ?? ""
            isOn = true
            learn(settings["known"] as? [String: String] ?? [:], invalidated: changed)
            passages.keys.forEach(draw)
            look()
        case "stop()":
            isOn = false
            onChange?(true)
            taken = []
            passages.keys.forEach(draw)
        case "forget()":
            known = [:]
            onChange?(true)
            taken = []
            asked = []
            passages.keys.forEach(draw)
        case "learn(pairs)":
            guard let pairs = arguments["pairs"] as? [String: String] else { return nil }
            learn(pairs)
            taken.subtract(pairs.keys)
            for (page, passages) in passages where passages.contains(where: { pairs[$0.text] != nil }) { draw(page) }
        case "release()": taken = []
        case "announce()": announce()
        case "next(size)": return batch(arguments["size"] as? Int ?? 0)
        case "count()":
            let total = shown.reduce(0) { $0 + passages[$1, default: []].count }, left = shown.reduce(0) { $0 + open($1).count }
            return ["total": total, "open": left, "waiting": left > 0]
        case "texts()": return shown.flatMap { page in passages[page, default: []].map { ["text": $0.text, "chapter": String(page)] } }
        default: break
        }
        return nil
    }

    private func learn(_ pairs: [String: String], invalidated: Bool = false) {
        let replaced = pairs.contains { key, value in known[key].map { $0 != value } == true }
        known.merge(pairs) { $1 }
        onChange?(invalidated || replaced)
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
                onChange?(false)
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
                batch.append(["text": passage.text, "chapter": String(page), "before": String(TranslationMarks.plain(before).suffix(300))])
            }
        }
        return batch
    }

    private func draw(_ index: Int) {
        guard let page = pdf.document?.page(at: index) as? TranslatedPDFPage else { return }
        // Identical passages on different pages are translated just once.
        // Retain the second page's association too, so a later search finds
        // both, even when the PDF reopens at the end of the document.
        if isOn {
            let pairs = passages[index, default: []].reduce(into: [String: String]()) { result, passage in
                result[passage.text] = known[passage.text]
            }
            rememberReused?(index, pairs)
        }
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
            let scroll = pdf.documentView?.enclosingScrollView, place = scroll?.contentView.bounds.origin
            pdf.scaleFactor = scale * 1.0001
            pdf.scaleFactor = scale
            pdf.autoScales = fits
            // On macOS 26 the page slips by a pixel each time.
            if let scroll, let place, scroll.contentView.bounds.origin != place {
                scroll.contentView.scroll(to: place)
                scroll.reflectScrolledClipView(scroll.contentView)
            }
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
    /// From where to where a line may go.
    let room: (from: CGFloat, to: CGFloat)
    let lines: Int
    let size: CGFloat
    /// How far the lines after the first stand in, as in a list.
    let hang: CGFloat
    let alignment: NSTextAlignment
    /// How most of it looks, and then each of the words that stand out, by
    /// the number of their mark.
    let styles: [PDFPageLook.Style]
    let ink: CGColor
    let paper: CGColor
    /// What the paper goes over: the words, and no line of a table around them.
    let ground: CGRect

    /// The translation in the place of the original, a little smaller if it
    /// has to be. Without room for it the original stays.
    func drawing(of translation: String, in language: String) -> TranslatedPDFPage.Drawing? {
        guard TranslationMarks.plain(translation) != TranslationMarks.plain(text) else { return nil }
        var translation = translation
        let paragraph = NSMutableParagraphStyle(), mark = text.prefix { $0 != " " }, marks = "((?:⟦[^⟧]*⟧)*)", han = #"[\p{Han}\p{Hiragana}\p{Katakana}]"#
        if hang > 0, translation.hasPrefix(mark) {
            translation = mark + "\t" + translation.dropFirst(mark.count).drop { $0 == " " }
            paragraph.headIndent = hang
            paragraph.tabStops = [NSTextTab(textAlignment: .natural, location: hang)]
        }
        // Lines are filled by their spaces. Those beside Chinese text are not
        // needed, as the type itself keeps Latin words a little apart.
        translation = translation.replacingOccurrences(of: "(?<=\(han))\(marks) +| +\(marks)(?=\(han))", with: "$1$2", options: .regularExpression)
        let pieces = TranslationMarks.pieces(of: translation)
        paragraph.alignment = alignment == .natural && lines > 2 ? .justified : alignment
        let isOne = lines == 1
        let width = room.to - room.from + 1
        let height = isOne ? size * 1.6 : area.height + size * 0.4
        let looser: [(CGFloat, CGFloat)] = [(1, 1.4), (1, 1.3), (1, 1.2)]
        for (scale, leading) in looser + stride(from: 0.95, to: 0.6, by: -0.05).map({ ($0, 1.2) }) {
            let size = size * scale
            paragraph.minimumLineHeight = size * leading
            paragraph.maximumLineHeight = size * leading
            let string = NSMutableAttributedString()
            for (text, number) in pieces {
                let style = styles[number.flatMap { styles.indices.contains($0) ? $0 : nil } ?? 0]
                string.append(NSAttributedString(string: text, attributes: [
                    .font: style.font(ofSize: size), .paragraphStyle: paragraph, .init(kCTLanguageAttributeName as String): language,
                    .init(kCTForegroundColorAttributeName as String): style.color == styles[0].color ? ink : style.ink
                ]))
            }
            let setter = CTFramesetterCreateWithAttributedString(string)
            var fitting = CFRange()
            let needed = CTFramesetterSuggestFrameSizeWithConstraints(setter, CFRange(), nil, CGSize(width: width, height: height), &fitting)
            if fitting.length == string.length, !isOne || needed.height < size * leading * 1.5 {
                // One line keeps its middle, more keep their top.
                let top = isOne ? area.midY + needed.height / 2 : area.maxY + size * 0.12
                let frame = CGRect(x: room.from, y: top - needed.height - 1, width: width, height: needed.height + 1)
                return .init(paper: paper, area: ground,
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

    /// Only text that is safe to replace: formulas and code stay.
    static func passages(of page: PDFPage, index: Int) -> [PDFPassage] {
        let lines = PDFMarkdownImport.pageLines(page, index: index, gap: 1.6)
        guard !lines.isEmpty, let picture = Picture(page) else { return [] }
        let bounds = page.bounds(for: .cropBox), body = PDFMarkdownImport.bodySize(lines)
        var code = PDFMarkdownImport.codeLines(lines, body: body, margin: lines.map(\.rect.minX).min() ?? 0)
        let table = Table(lines.filter { !$0.monospaced }, width: bounds.width * 0.3)
        for index in lines.indices where table.has(lines[index]) { code[index] = false }
        // PDFKit breaks lines of code at some signs. The rest is code as well.
        for order in [Array(lines.indices), lines.indices.reversed()] {
            for index in order where !code[index] && !table.has(lines[index]) {
                let line = lines[index]
                guard line.size < body - 0.5 || line.text.contains(where: "_(){}[]=<>;`".contains), line.text.split(separator: " ").count < 7 else { continue }
                code[index] = lines.indices.contains { code[$0] && lines[$0].size == line.size && abs(lines[$0].rect.minY - line.rect.minY) < body * 1.6 }
            }
        }
        var blocks: [[Line]] = []
        for (line, isCode) in zip(lines, code) where !isCode {
            // The lines of a cell come between those of the cells beside it.
            let isCell = table.has(line)
            if let block = blocks.indices.suffix(isCell || blocks.last.map { table.has($0.last!) } == true ? 12 : 1).last(where: {
                continues(blocks[$0], line) && (!isCell || !table.has(blocks[$0].last!) || table.wraps(blocks[$0].last!, line))
            }) { blocks[block].append(line) } else { blocks.append([line]) }
        }
        let areas = blocks.map { $0.dropFirst().reduce($0[0].rect) { $0.union($1.rect) } }
        // PDFKit takes some fonts for bold ones. Then only headings are.
        let plain = zip(lines, code).filter { !$0.1 && abs($0.0.size - body) < 0.7 }.map(\.0)
        func isGuess(_ line: Line) -> Bool { line.letters.first?.isGuess == true }
        let allBold = plain.filter { $0.bold && isGuess($0) }.count * 4 > plain.count
        let whole = lines.dropFirst().reduce(lines[0].rect) { $0.union($1.rect) }
        let columns = zip(blocks, areas).filter { $0.0.count > 1 }.map(\.1)
        return zip(blocks, areas).compactMap { block, area in
            let text = block.dropFirst().reduce(block[0].text) { joined($0, $1) }.trimmingCharacters(in: .whitespaces)
            // A word in small type is a label of a figure.
            let isCell = table.has(block[0]), isLabel = !isCell && block.count == 1 && block[0].size < body - 1 && text.split(separator: " ").count < 2
            // PDFKit can put a letter in the wrong line. What reaches into others stays.
            let isApart = !lines.contains { line in
                let shared = line.rect.intersection(area)
                return shared.width > 4 && shared.height > line.rect.height * 0.35 && !block.contains { $0.rect == line.rect }
            }
            guard isProse(text, atLeast: isCell ? 2 : 3), !isLabel, isApart, !block.contains(where: \.isSet), !isRagged(block, area),
                  isCell || block.count > 3 || !isFigure(area, beside: lines, on: bounds) else { return nil }
            let onPage = CGRect(x: area.minX + bounds.minX, y: bounds.maxY - area.maxY, width: area.width, height: area.height)
            // PDFKit leaves out the hyphen of a broken word.
            let right = block.contains(where: \.continuesWord) ? block[0].size * 0.5 : 1
            guard let (ink, paper, ground) = picture.colors(in: CGRect(x: area.minX - 1, y: area.minY, width: area.width + 1 + right, height: area.height)
                .insetBy(dx: 0, dy: block.count > 1 ? -2.5 : -1)) else { return nil }
            let around = columns.filter { $0.minX - 2 <= area.minX && $0.maxX + 2 >= area.maxX && $0 != area } + [whole]
            let middle = around.first { abs($0.midX - area.midX) < body * 0.6 && area.minX - $0.minX > body * 2 }
            let column = middle ?? around[0], isCentered = middle != nil
            let isRight = block.count == 1 && area.minX > column.midX && abs(area.maxX - whole.maxX) < 2
            let next = lines.filter { $0.rect.minX >= area.maxX && $0.rect.minY < area.maxY && $0.rect.maxY > area.minY }.map(\.rect.minX).min()
            let (words, styles) = marked(text, block, isBold: !allBold || !isGuess(block[0]) || block[0].size > body * 1.1)
            let inTable = isCell ? table.alignment(of: block[0]) : nil
            let alignment = inTable ?? (isCentered ? .center : isRight ? .right : .natural)
            let room = inTable != nil ? table.room(of: block[0], in: area, alignment, next: block.count > 1 ? area.maxX : next ?? whole.maxX)
                : isCentered ? (column.minX, column.maxX) : (area.minX, block.count > 1 || alignment != .natural ? area.maxX : min(next.map { $0 - 6 } ?? .infinity, max(column.maxX, area.maxX)))
            return PDFPassage(text: words, area: onPage, room: (room.0 + bounds.minX, room.1 + bounds.minX),
                              lines: block.count, size: block[0].size, hang: block.count > 1 && isItem(text) ? max(0, block[1].rect.minX - area.minX) : 0,
                              alignment: alignment, styles: styles, ink: styles.contains { $0.color != styles[0].color } ? styles[0].ink : ink, paper: paper,
                              ground: CGRect(x: ground.minX + bounds.minX, y: bounds.maxY - ground.maxY, width: ground.width, height: ground.height))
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

    /// Puts marks around the words that do not look like most of the text.
    private static func marked(_ text: String, _ block: [Line], isBold: Bool) -> (String, [PDFPageLook.Style]) {
        let letters = block.flatMap(\.letters).flatMap { letter in letter.text.map { ($0, letter.style) } }
        // The number of an item is no word that stands out.
        let label = isItem(text) ? text.prefix { $0 != " " }.count : 0
        var next = 0, last: PDFPageLook.Style?
        var runs: [(text: String, style: PDFPageLook.Style?)] = []
        for (index, character) in text.enumerated() {
            // The text leaves out hyphens, and PDFKit has some letters twice.
            if let found = letters.indices.dropFirst(next).prefix(4).first(where: { letters[$0].0 == character }) {
                next = found + 1
                if index >= label, character.isLetter || character.isNumber || last == nil { last = letters[found].1 }
            }
            if let run = runs.last, character == " " || run.style == last { runs[runs.count - 1].text.append(character) } else { runs.append((String(character), last)) }
        }
        let counts = runs.reduce(into: [PDFPageLook.Style: Int]()) { if let style = $1.style { $0[style, default: 0] += $1.text.count } }
        let most = counts.max { $0.value < $1.value }?.key ?? .init()
        var styles = [most], result = ""
        for run in runs {
            var words = run.text.trimmingCharacters(in: .whitespaces)
            if words.last.map(",;".contains) == true { words.removeLast() }
            // Slanted letters by themselves are signs of a formula.
            guard let style = run.style, style != most, style.isBold != most.isBold || style.color != most.color
                    || words.range(of: #"\p{L}{3}|\p{L}\."#, options: .regularExpression) != nil else { result += run.text; continue }
            result += "⟦e\(styles.count)⟧\(words)⟦/e\(styles.count)⟧" + run.text.dropFirst(words.count)
            styles.append(style)
        }
        if !isBold { for index in styles.indices { styles[index].isBold = false } }
        return (result, styles)
    }

    /// Words, and not a number, a formula or a line of a table of contents.
    private static func isProse(_ text: String, atLeast count: Int) -> Bool {
        let letters = text.filter(\.isLetter).count
        return letters >= count && letters * 2 >= text.count && text.range(of: #"(\. ?){4}"#, options: .regularExpression) == nil
    }

    /// Lines that end anywhere are not a paragraph: an algorithm, an address.
    private static func isRagged(_ block: [Line], _ area: CGRect) -> Bool {
        let short = block.dropLast().filter { $0.rect.width < area.width * 0.8 }.count
        return block.count > 2 && short * 3 >= block.count
    }

    /// The cells of tables: short pieces with others beside them, and more
    /// above or below in line with them.
    private struct Table {
        private typealias Side = (CGRect) -> CGFloat
        private static let (left, center, right): (Side, Side, Side) = ({ $0.minX }, { $0.midX }, { $0.maxX })
        private var cells: [Line] = []

        init(_ lines: [Line], width: CGFloat) {
            // No dots that lead to the number of a page.
            let lines = lines.filter { $0.text.contains { $0.isLetter || $0.isNumber } }
            cells = lines.filter { $0.rect.width < width }
            cells = cells.filter { !row($0).isEmpty }
            cells = cells.filter { cell in
                lines.contains { Self.isApart($0, cell, 4) && (Self.isAligned($0, cell, Self.left) || Self.isAligned($0, cell, Self.center) || Self.isAligned($0, cell, Self.right)) }
            }
        }

        func has(_ line: Line) -> Bool { cells.contains { $0.rect == line.rect } }

        private static func isApart(_ line: Line, _ cell: Line, _ most: CGFloat) -> Bool {
            let distance = abs(line.rect.midY - cell.rect.midY)
            return distance > cell.rect.height * 0.5 && distance < cell.rect.height * most
        }

        private static func isAligned(_ line: Line, _ cell: Line, _ side: Side) -> Bool { abs(side(line.rect) - side(cell.rect)) < 1.5 }

        private func row(_ cell: Line) -> [Line] {
            cells.filter { $0.rect != cell.rect && abs($0.rect.midY - cell.rect.midY) < cell.rect.height * 0.5 }
        }

        private func column(_ cell: Line, _ side: Side) -> [Line] {
            cells.filter { Self.isApart($0, cell, 12) && Self.isAligned($0, cell, side) }
        }

        func alignment(of cell: Line) -> NSTextAlignment? {
            let (left, center, right) = (column(cell, Self.left).count, column(cell, Self.center).count, column(cell, Self.right).count)
            return max(left, center, right) == 0 ? nil : left >= max(center, right) ? .natural : center >= right ? .center : .right
        }

        /// A cell has as much room as the widest one in its column, and a
        /// single line on the right half the way to the next, where a line may be.
        func room(of cell: Line, in area: CGRect, _ alignment: NSTextAlignment, next: CGFloat) -> (CGFloat, CGFloat) {
            func widest(_ side: Side) -> CGFloat { column(cell, side).map(\.rect.width).reduce(area.width, max) + 2 }
            switch alignment {
            case .center: return (area.midX - widest(Self.center) / 2, area.midX + widest(Self.center) / 2)
            case .right: return (area.maxX - widest(Self.right), area.maxX)
            default: return (area.minX, max(area.minX + widest(Self.left), (area.minX + widest(Self.left) + next) / 2 - 2))
            }
        }

        /// Whether a line goes on from the one above, and is no row of its own:
        /// there was no room for its first word, and it goes on with a sentence
        /// or has fewer cells beside it.
        func wraps(_ above: Line, _ line: Line) -> Bool {
            let widest = [Self.left, Self.center, Self.right].flatMap { column(line, $0) + column(above, $0) }.map(\.rect.width).max() ?? 0
            let word = line.rect.width * CGFloat(line.text.prefix { $0 != " " }.count + 1) / CGFloat(line.text.count)
            guard above.rect.width > widest * 0.6, above.rect.width + word > widest else { return false }
            let isSentence = above.text.last == "-" || above.text.split(separator: " ").count > 2
            return line.text.first!.isLowercase && isSentence || row(line).count < row(above).count
        }
    }

    /// Whether it is one of several short pieces side by side, as in a
    /// figure, or stands beside a formula.
    private static func isFigure(_ area: CGRect, beside lines: [Line], on bounds: CGRect) -> Bool {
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

        /// Its text and its ground, and how far that goes before a line of a
        /// table or another colour. None if the ground is a picture.
        func colors(in area: CGRect) -> (ink: CGColor, paper: CGColor, ground: CGRect)? {
            guard let data = context.data?.assumingMemoryBound(to: UInt8.self) else { return nil }
            let area = area.intersection(CGRect(x: 0, y: 0, width: context.width, height: context.height))
            guard area.width >= 1, area.height >= 1 else { return nil }
            let columns = Int(area.minX)..<min(Int(area.maxX.rounded(.up)), context.width)
            var rows = Int(area.minY)..<min(Int(area.maxY.rounded(.up)), context.height)
            func color(_ x: Int, _ y: Int) -> SIMD3<Int> {
                let pixel = data + y * context.bytesPerRow + x * 4
                return SIMD3(Int(pixel[0]), Int(pixel[1]), Int(pixel[2]))
            }
            func counts() -> [SIMD3<Int>: Int] { rows.reduce(into: [:]) { counts, y in for x in columns { counts[color(x, y), default: 0] += 1 } } }
            guard let paper = counts().max(by: { $0.value < $1.value })?.key else { return nil }
            func isLine(_ y: Int) -> Bool {
                let middle = color(columns.lowerBound + columns.count / 2, y)
                return middle != paper && columns.filter { color($0, y) == middle }.count * 10 > columns.count * 9
            }
            let edge = min(5, rows.count / 3), (top, bottom) = (rows.prefix(edge).last(where: isLine), rows.suffix(edge).first(where: isLine))
            rows = (top.map { $0 + 1 } ?? rows.lowerBound)..<(bottom ?? rows.upperBound)
            let inside = counts()
            guard inside[paper]! * 3 > inside.values.reduce(0, +) else { return nil }
            // The strokes are thin: what is furthest from the ground is the ink.
            func distance(_ color: SIMD3<Int>) -> Int { let apart = color &- paper; return (apart &* apart).wrappedSum() }
            let ink = inside.keys.max { distance($0) < distance($1) } ?? paper
            let from = top == nil ? area.minY : CGFloat(rows.lowerBound), to = bottom == nil ? area.maxY : CGFloat(rows.upperBound)
            return (PDFPageLook.Style(color: ink).ink, PDFPageLook.Style(color: paper).ink, CGRect(x: area.minX, y: from, width: area.width, height: to - from))
        }
    }
}
