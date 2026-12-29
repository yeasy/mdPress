import PDFKit

/// How the letters of a page look and where they stand, which its lines of
/// text do not tell: type, colour, and the gaps between the columns of a table.
struct PDFPageLook {
    struct Style: Hashable {
        var isBold = false, isItalic = false, isCode = false
        var color = SIMD3<Int>()

        var ink: CGColor { CGColor(srgbRed: Double(color.x) / 255, green: Double(color.y) / 255, blue: Double(color.z) / 255, alpha: 1) }

        /// Chinese and Japanese type has no italics. It is slanted, as on a web page.
        func font(ofSize size: CGFloat) -> NSFont {
            let weight: NSFont.Weight = isBold ? .semibold : .regular
            let font = isCode ? NSFont.monospacedSystemFont(ofSize: size, weight: weight) : .systemFont(ofSize: size, weight: weight)
            guard isItalic else { return font }
            var slant = CGAffineTransform(a: 1, b: 0, c: 0.2, d: 1, tx: 0, ty: 0)
            return CTFontCreateCopyWithAttributes(font, size, &slant, nil)
        }
    }

    struct Letter {
        let text: String
        var box: CGRect
        var style: Style
        /// Whether the page names no font for it, and PDFKit has chosen one.
        let isGuess: Bool
    }

    /// What is printed on one line, or in one cell of a table.
    struct Piece {
        let selection: PDFSelection
        let letters: [Letter]
        let startsCell: Bool
    }

    let pieces: [Piece]

    init(_ page: PDFPage, lines: [PDFSelection]) {
        let text = page.attributedString ?? NSAttributedString(), fonts = PDFPageFonts(page)
        let found = lines.map { line in
            var last = CGRect.null, isWide = false
            let fonts = fonts.shows(on: line.bounds(for: page))
            return (0..<line.numberOfTextRanges(on: page)).flatMap { index -> [(place: Int, letter: Letter)] in
                let range = line.range(at: index, on: page)
                return (range.location..<NSMaxRange(range)).compactMap { place in
                    guard place < text.length, let letter = page.selection(for: NSRange(location: place, length: 1)),
                          let string = letter.string?.trimmingCharacters(in: .whitespacesAndNewlines), !string.isEmpty else { return nil }
                    var box = letter.bounds(for: page)
                    // Each letter of a ligature is the whole of it.
                    guard box != last else { return nil }
                    last = box
                    // Without a space between them, PDFKit makes two letters
                    // so wide that they meet.
                    let wasWide = isWide
                    isWide = box.width > box.height * 1.3
                    if isWide { box = CGRect(x: wasWide ? box.maxX - box.height * 0.6 : box.minX, y: box.minY, width: box.height * 0.6, height: box.height) }
                    let known = text.attributes(at: place, effectiveRange: nil)
                    let font = known[.font] as? NSFont, traits = font?.fontDescriptor.symbolicTraits ?? []
                    let named = fonts.last { $0.origin.x < box.midX && $0.origin.y > box.minY - 1 && $0.origin.y < box.maxY }?.style
                    var style = named ?? Style(isBold: traits.contains(.bold), isItalic: traits.contains(.italic), isCode: traits.contains(.monoSpace))
                    if let color = (known[.foregroundColor] as? NSColor)?.usingColorSpace(.sRGB) {
                        style.color = SIMD3(Int(color.redComponent * 255), Int(color.greenComponent * 255), Int(color.blueComponent * 255))
                    }
                    return (place, Letter(text: string, box: box, style: style, isGuess: named == nil))
                }
            }
        }
        let gutters = Self.gutters(found.map { $0.map(\.letter.box) })
        func isCut(_ box: CGRect) -> Bool {
            gutters.contains { abs($0.maxX - box.minX) < 0.5 && $0.minY < box.midY && box.midY < $0.maxY }
        }
        pieces = zip(lines, found).flatMap { line, letters -> [Piece] in
            guard let first = letters.first else { return [Piece(selection: line, letters: [], startsCell: false)] }
            let cuts = letters.indices.dropFirst().filter { isCut(letters[$0].letter.box) }
            guard !cuts.isEmpty else { return [Piece(selection: line, letters: letters.map(\.letter), startsCell: isCut(first.letter.box))] }
            return zip([0] + cuts, cuts + [letters.count]).compactMap { from, to in
                let places = letters[from..<to].map(\.place), start = places.min()!
                return page.selection(for: NSRange(location: start, length: places.max()! - start + 1)).map {
                    Piece(selection: $0, letters: letters[from..<to].map(\.letter), startsCell: from > 0 || isCut(first.letter.box))
                }
            }
        }
    }

    /// The gaps in the rows of a page that have another above or below them:
    /// those of a table. In a filled line a space can be wide as well, but
    /// what follows it is not in line with words after the other gap.
    private static func gutters(_ lines: [[CGRect]]) -> [CGRect] {
        var rows: [[CGRect]] = []
        for line in lines where !line.isEmpty {
            let place = line[0]
            if let row = rows.lastIndex(where: { abs($0[0].midY - place.midY) < min($0[0].height, place.height) * 0.5 }) { rows[row] += line } else { rows.append(line) }
        }
        let gaps = rows.map { row -> [(gap: CGRect, next: CGRect)] in
            let row = row.sorted { $0.minX < $1.minX }
            var end = row.count
            return row.indices.dropFirst().reversed().compactMap { index in
                let (left, right) = (row[index - 1], row[index]), height = min(left.height, right.height)
                guard right.minX - left.maxX > height * 0.55 else { return nil }
                defer { end = index }
                return (CGRect(x: left.maxX, y: right.minY, width: right.minX - left.maxX, height: right.height), right.union(row[end - 1]))
            }
        }
        return gaps.indices.flatMap { row in
            gaps[row].filter { gap, next in
                guard gap.width < gap.height * 3 else { return true }
                var twins = 0
                for other in gaps.indices where other != row {
                    for (twin, after) in gaps[other] where abs(twin.midY - gap.midY) < gap.height * 4.5
                        && min(twin.maxX, gap.maxX) - max(twin.minX, gap.minX) > min(gap.width * 0.8, gap.height * 0.6) {
                        let isWide = twin.width > gap.height * 2
                        if isWide && gap.width > gap.height * 2 { return true }
                        guard abs(after.minX - next.minX) < 1.5 || abs(after.midX - next.midX) < 3 || isWide && abs(after.maxX - next.maxX) < 1.5 else { continue }
                        // Two lines can happen to have words in line, three hardly.
                        twins += isWide ? 2 : min(twin.width, gap.width) > gap.height ? 1 : 0
                    }
                }
                return twins > 1
            }.map(\.gap)
        }
    }
}

/// The fonts that a page names itself. PDFKit puts others in the place of
/// those that are not on the Mac, and bold and italic type is lost with them.
private final class PDFPageFonts {
    typealias Show = (origin: CGPoint, style: PDFPageLook.Style)
    private var shows: [Show] = []
    private struct Font {
        let style: PDFPageLook.Style
        /// Those of the letters from the first one on, if they are listed so.
        var first = 0, widths: [CGFloat] = []
    }
    private var fonts: [String: Font] = [:]
    private var font: Font?
    private var (page, line) = (CGAffineTransform.identity, CGAffineTransform.identity)
    private var saved: [(CGAffineTransform, Font?, CGFloat)] = []
    private var size: CGFloat = 0, leading: CGFloat = 0
    /// How far along the line the next words start, as long as that is known.
    private var along: CGFloat?

    init(_ page: PDFPage) {
        guard let page = page.pageRef, let table = CGPDFOperatorTableCreate() else { return }
        func on(_ name: String, _ act: @escaping CGPDFOperatorCallback) { CGPDFOperatorTableSetCallback(table, name, act) }
        on("q") { _, info in let fonts = PDFPageFonts.of(info); fonts.saved.append((fonts.page, fonts.font, fonts.size)) }
        on("Q") { _, info in let fonts = PDFPageFonts.of(info); if let last = fonts.saved.popLast() { (fonts.page, fonts.font, fonts.size) = last } }
        on("cm") { scanner, info in let fonts = PDFPageFonts.of(info); fonts.page = PDFPageFonts.matrix(scanner).concatenating(fonts.page) }
        on("BT") { _, info in PDFPageFonts.of(info).place(.identity) }
        on("Tm") { scanner, info in PDFPageFonts.of(info).place(PDFPageFonts.matrix(scanner)) }
        on("Td") { scanner, info in PDFPageFonts.of(info).move(PDFPageFonts.numbers(scanner, 2)) }
        on("TD") { scanner, info in let by = PDFPageFonts.numbers(scanner, 2); PDFPageFonts.of(info).leading = -by[1]; PDFPageFonts.of(info).move(by) }
        on("TL") { scanner, info in PDFPageFonts.of(info).leading = PDFPageFonts.numbers(scanner, 1)[0] }
        on("T*") { _, info in PDFPageFonts.of(info).move([0, -PDFPageFonts.of(info).leading]) }
        on("Tf") { scanner, info in
            var size: CGPDFReal = 0, name: UnsafePointer<CChar>?
            guard CGPDFScannerPopNumber(scanner, &size), CGPDFScannerPopName(scanner, &name), let name else { return }
            PDFPageFonts.of(info).size = size
            PDFPageFonts.of(info).take(String(cString: name), CGPDFContentStreamGetResource(CGPDFScannerGetContentStream(scanner), "Font", name))
        }
        for name in ["Tj", "TJ"] { on(name) { scanner, info in PDFPageFonts.of(info).show(scanner) } }
        for name in ["'", "\""] { on(name) { scanner, info in let fonts = PDFPageFonts.of(info); fonts.move([0, -fonts.leading]); fonts.show(scanner) } }
        let stream = CGPDFContentStreamCreateWithPage(page), scanner = CGPDFScannerCreate(stream, table, Unmanaged.passUnretained(self).toOpaque())
        CGPDFScannerScan(scanner)
        CGPDFScannerRelease(scanner)
        CGPDFContentStreamRelease(stream)
        CGPDFOperatorTableRelease(table)
    }

    /// Where the type of a line changes, from left to right. A letter is in
    /// that of the last words to start before it.
    func shows(on line: CGRect) -> [Show] {
        shows.filter { $0.origin.y > line.minY - 1 && $0.origin.y < line.maxY }.sorted { $0.origin.x < $1.origin.x }
    }

    private func place(_ matrix: CGAffineTransform) { (line, along) = (matrix, 0) }
    private func move(_ by: [CGFloat]) { place(CGAffineTransform(translationX: by[0], y: by[1]).concatenating(line)) }

    private func show(_ scanner: CGPDFScannerRef) {
        guard let font, let start = along else { return along = nil }
        shows.append((CGPoint(x: start, y: 0).applying(line.concatenating(page)), font.style))
        guard !font.widths.isEmpty else { return along = nil }
        func add(_ text: CGPDFStringRef) {
            for letter in UnsafeBufferPointer(start: CGPDFStringGetBytePtr(text), count: CGPDFStringGetLength(text)) where font.widths.indices.contains(Int(letter) - font.first) {
                along! += font.widths[Int(letter) - font.first] * size / 1000
            }
        }
        var object: CGPDFObjectRef?, array: CGPDFArrayRef?, text: CGPDFStringRef?, number: CGPDFReal = 0
        guard CGPDFScannerPopObject(scanner, &object), let object else { return }
        if CGPDFObjectGetValue(object, .string, &text), let text { return add(text) }
        guard CGPDFObjectGetValue(object, .array, &array), let array else { return }
        for index in 0..<CGPDFArrayGetCount(array) {
            if CGPDFArrayGetString(array, index, &text), let text { add(text) } else if CGPDFArrayGetNumber(array, index, &number) { along! -= number * size / 1000 }
        }
    }

    private func take(_ name: String, _ object: CGPDFObjectRef?) {
        if let known = fonts[name] { return font = known }
        var dictionary: CGPDFDictionaryRef?, base: UnsafePointer<CChar>?
        guard let object, CGPDFObjectGetValue(object, .dictionary, &dictionary), let dictionary,
              CGPDFDictionaryGetName(dictionary, "BaseFont", &base), let base else { return font = nil }
        let title = String(cString: base)
        func has(_ pattern: String) -> Bool { title.range(of: pattern, options: .regularExpression) != nil }
        // The names that TeX gives its fonts are short.
        var found = Font(style: .init(isBold: has("(?i)bold|black|heavy|demi|CMBX|CMSSBX|Medi(?!um)|txb"),
                                 isItalic: has("(?i)italic|oblique|slant|ital$|CMTI|CMBXTI|CMSL|CMMI|txi|txbi|txmi"),
                                 isCode: has("(?i)mono|courier|consolas|menlo|code|CMTT|CMSLTT|txtt")))
        var widths: CGPDFArrayRef?, number: CGPDFReal = 0
        if CGPDFDictionaryGetInteger(dictionary, "FirstChar", &found.first), CGPDFDictionaryGetArray(dictionary, "Widths", &widths), let widths {
            found.widths = (0..<CGPDFArrayGetCount(widths)).map { CGPDFArrayGetNumber(widths, $0, &number) ? number : 0 }
        }
        fonts[name] = found
        font = found
    }

    private static func of(_ info: UnsafeMutableRawPointer?) -> PDFPageFonts { Unmanaged.fromOpaque(info!).takeUnretainedValue() }

    private static func numbers(_ scanner: CGPDFScannerRef, _ count: Int) -> [CGFloat] {
        (0..<count).map { _ in var number: CGPDFReal = 0; CGPDFScannerPopNumber(scanner, &number); return number }.reversed()
    }

    private static func matrix(_ scanner: CGPDFScannerRef) -> CGAffineTransform {
        let n = numbers(scanner, 6)
        return CGAffineTransform(a: n[0], b: n[1], c: n[2], d: n[3], tx: n[4], ty: n[5])
    }
}
