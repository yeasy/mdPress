import AppKit
import PDFKit
import Vision

/// Rebuilds the headings, paragraphs, lists and code of a text-based PDF as
/// simple HTML chapters, which the engine then writes as a Markdown book.
///
/// A PDF records where glyphs are drawn, not its structure, so the result
/// follows the layout: larger type becomes headings, gaps and indents start
/// paragraphs, and running headers, footers and page numbers are dropped.
/// Pages without a text layer, such as scans, are read with the system's
/// text recognition. Images, tables and formulas are not converted.
enum PDFMarkdownImport {
    struct Chapter {
        let title: String
        let html: String
    }

    struct Book {
        let title: String
        let author: String
        let chapters: [Chapter]
        /// Pages read with text recognition, whose text may contain errors.
        let recognizedPages: Int
    }

    enum Progress {
        case reading(page: Int, of: Int)
        case recognizing(page: Int, of: Int)
    }

    enum Issue: LocalizedError {
        case unreadable
        case locked
        case noText

        var errorDescription: String? {
            switch self {
            case .unreadable:
                words("This PDF could not be read.", "无法读取这个 PDF。")
            case .locked:
                words("This PDF is protected with a password. Unlock it in Preview and import the unlocked copy.",
                      "这个 PDF 有密码保护。请先用“预览”解锁，再导入解锁后的副本。")
            case .noText:
                words("No text could be read or recognized in this PDF.",
                      "无法从这个 PDF 中读取或识别出文字。")
            }
        }
    }

    struct Line {
        var text: String
        let page: Int
        let rect: CGRect
        var size: CGFloat
        let bold: Bool
        let monospaced: Bool
        var continuesWord = false
        /// Whether it has signs of a formula, or cells of a table. Only looked at with a gap.
        var isSet = false
    }

    /// Reads the PDF and splits it into chapters at its top-level outline entries.
    static func read(_ url: URL, progress: @Sendable (Progress) -> Void = { _ in }) throws -> Book {
        guard let document = PDFDocument(url: url) else { throw Issue.unreadable }
        if document.isLocked { throw Issue.locked }
        var lines: [Line] = []
        var recognized: [Line] = []
        var recognizedPages = 0
        for index in 0..<document.pageCount {
            try Task.checkCancellation()
            guard let page = document.page(at: index) else { continue }
            progress(.reading(page: index + 1, of: document.pageCount))
            let text = pageLines(page, index: index)
            if text.reduce(0, { $0 + $1.text.count }) >= 3 {
                lines += text
                continue
            }
            progress(.recognizing(page: index + 1, of: document.pageCount))
            let found = try recognizedLines(page, index: index)
            if !found.isEmpty { recognizedPages += 1 }
            recognized += found
        }
        if !recognized.isEmpty {
            // Both lists run in page order; keep each page's lines in reading order.
            lines = (lines + clusteredSizes(recognized)).enumerated()
                .sorted { ($0.element.page, $0.offset) < ($1.element.page, $1.offset) }.map(\.element)
        }
        guard lines.contains(where: { $0.text.count > 3 }) else { throw Issue.noText }
        lines = withoutRunningHeads(lines, pages: document.pageCount)

        let attributes = document.documentAttributes ?? [:]
        let fileTitle = url.deletingPathExtension().lastPathComponent
        let title = (attributes[PDFDocumentAttribute.titleAttribute] as? String)
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }.flatMap { $0.isEmpty ? nil : $0 } ?? fileTitle
        let author = (attributes[PDFDocumentAttribute.authorAttribute] as? String ?? "")
            .trimmingCharacters(in: .whitespacesAndNewlines)

        let body = bodySize(lines)
        let language = dominantLanguage(lines)
        func html(title: String, lines: [Line]) -> String {
            Self.html(title: title, lines: lines, body: body, language: language)
        }
        var chapters: [Chapter] = []
        let sections = outlineSections(document)
        if sections.count >= 2 {
            for (offset, section) in sections.enumerated() {
                let end = offset + 1 < sections.count ? sections[offset + 1].page : document.pageCount
                let start = offset == 0 ? 0 : section.page
                let slice = lines.filter { $0.page >= start && $0.page < end }
                guard !slice.isEmpty else { continue }
                chapters.append(Chapter(title: section.title, html: html(title: section.title, lines: slice)))
            }
        }
        if chapters.isEmpty {
            chapters = [Chapter(title: title, html: html(title: title, lines: lines))]
        }
        return Book(title: title, author: author, chapters: chapters, recognizedPages: recognizedPages)
    }

    /// The language most of the text is in, so the book is set and
    /// hyphenated for it; PDFs rarely record their language.
    static func dominantLanguage(_ lines: [Line]) -> String? {
        var sample = ""
        for line in lines where sample.count < 20_000 { sample += line.text + "\n" }
        return TextLanguage.dominant(in: sample)
    }

    /// Reads a page that has no text layer by recognizing the text in its image.
    static func recognizedLines(_ page: PDFPage, index: Int) throws -> [Line] {
        let bounds = page.bounds(for: .cropBox)
        guard bounds.width > 0, bounds.height > 0 else { return [] }
        // About 300 dpi, enough for small print, capped for very large pages.
        let scale = min(300 / 72, 4000 / max(bounds.width, bounds.height))
        let image = page.thumbnail(of: CGSize(width: bounds.width * scale, height: bounds.height * scale), for: .cropBox)
        guard let picture = image.cgImage(forProposedRect: nil, context: nil, hints: nil) else { return [] }
        let request = VNRecognizeTextRequest()
        request.recognitionLevel = .accurate
        request.usesLanguageCorrection = true
        request.automaticallyDetectsLanguage = true
        try VNImageRequestHandler(cgImage: picture).perform([request])
        let pieces = (request.results ?? []).compactMap { observation -> Line? in
            guard let candidate = observation.topCandidates(1).first, candidate.confidence >= 0.3 else { return nil }
            let text = withFileNamesRejoined(candidate.string.trimmingCharacters(in: .whitespaces))
            guard !text.isEmpty else { return nil }
            // Vision measures from the bottom left, as a fraction of the image.
            let box = observation.boundingBox
            let rect = CGRect(x: box.minX * bounds.width, y: (1 - box.maxY) * bounds.height,
                              width: box.width * bounds.width, height: box.height * bounds.height)
            return Line(text: text, page: index, rect: rect, size: typeSize(text, rect: rect), bold: false, monospaced: false)
        }
        // Top to bottom, and left to right within a printed line.
        let ordered = pieces.sorted { first, second in
            abs(first.rect.midY - second.rect.midY) < min(first.rect.height, second.rect.height) * 0.5
                ? first.rect.minX < second.rect.minX : first.rect.minY < second.rect.minY
        }
        return merged(ordered)
    }

    /// Estimates the type size of a recognized line, which reports only its
    /// box. The box's height swings with ascenders, descenders and symbols;
    /// its width per character is steadier in prose but too large where
    /// symbols were read as fewer characters. The smaller of the two is close
    /// for both.
    static func typeSize(_ text: String, rect: CGRect) -> CGFloat {
        let ems = text.reduce(CGFloat(0)) { total, character in
            total + (isCJK(character) ? 1 : character == " " || "il.,:;'|!`".contains(character) ? 0.28
                : character.isUppercase ? 0.66 : character.isNumber ? 0.55 : character.isLowercase ? 0.5 : 0.45)
        }
        let fromHeight = rect.height * 0.85
        return ems < 3 ? fromHeight : min(fromHeight, rect.width / ems)
    }

    /// Language correction can read "book.yaml" as "book. yaml".
    static func withFileNamesRejoined(_ text: String) -> String {
        let range = NSRange(text.startIndex..., in: text)
        return spacedExtension.stringByReplacingMatches(in: text, range: range, withTemplate: ".")
    }

    private static let spacedExtension = try! NSRegularExpression(
        pattern: #"(?:(?<=\w)|(?<=^)|(?<=\s))\. (?=(?:md|markdown|ya?ml|json|toml|txt|csv|html?|css|js|ts|py|go|rs|swift|java|sh|png|jpe?g|gif|svg|webp|pdf|epub|zip|nojekyll|gitignore)\b)"#,
        options: .caseInsensitive)

    /// Recognized lines have no type size, only a height that varies a
    /// little with the letters in each line. Snaps heights near the body
    /// text to one size, and groups the rest, so that body text reads as
    /// one size and headings stand apart.
    static func clusteredSizes(_ lines: [Line]) -> [Line] {
        guard !lines.isEmpty else { return lines }
        var weights: [CGFloat: CGFloat] = [:]
        for line in lines { weights[(line.size * 2).rounded() / 2, default: 0] += line.rect.width }
        let body = weights.max { $0.value < $1.value }!.key
        var groups: [[CGFloat]] = []
        // Lines of one paragraph still differ a little; headings are set well above the body.
        func isBody(_ size: CGFloat) -> Bool { size >= body * 0.8 && size <= body * 1.25 }
        for size in lines.map(\.size).filter({ !isBody($0) }).sorted() {
            if let first = groups.last?.first, size <= first * 1.12 {
                groups[groups.count - 1].append(size)
            } else {
                groups.append([size])
            }
        }
        func snapped(_ size: CGFloat) -> CGFloat {
            if isBody(size) { return body }
            guard let group = groups.first(where: { $0.first! <= size && size <= $0.last! }) else { return size }
            return (group[group.count / 2] * 2).rounded() / 2
        }
        return lines.map { line in
            var line = line
            line.size = snapped(line.size)
            return line
        }
    }

    /// With `gap`, pieces of a line further apart than that many times the
    /// type size stay apart, as the cells of a table do.
    static func pageLines(_ page: PDFPage, index: Int, gap: CGFloat = .infinity) -> [Line] {
        let bounds = page.bounds(for: .cropBox)
        guard let selection = page.selection(for: bounds) else { return [] }
        var lines: [Line] = []
        var wordEnd: Int?
        for line in selection.selectionsByLine() {
            guard let attributed = line.attributedString else { continue }
            let text = attributed.string.replacingOccurrences(of: "\u{00A0}", with: " ")
                .replacingOccurrences(of: #"\s*\n\s*"#, with: " ", options: .regularExpression)
                .trimmingCharacters(in: .whitespaces)
            guard !text.trimmingCharacters(in: .whitespaces).isEmpty else { continue }
            var sizes: [CGFloat: Int] = [:]
            var bold = 0, monospaced = 0, letters = 0
            var isSet = text.contains { "∑∏∫∂√∞∈∉∀∃≤≥≠≈≡∝∇⊆⊂∪∩∧∨±×".contains($0) }
            attributed.enumerateAttribute(.font, in: NSRange(location: 0, length: attributed.length)) { value, range, _ in
                guard let font = value as? NSFont else { return }
                // Weigh characters by printed width: an ideograph is about two Latin letters wide.
                let count = (attributed.string as NSString).substring(with: range).reduce(0) { $0 + (isCJK($1) ? 2 : 1) }
                letters += count
                sizes[(font.pointSize * 2).rounded() / 2, default: 0] += count
                let traits = font.fontDescriptor.symbolicTraits
                let name = font.fontName.lowercased()
                if traits.contains(.bold) || name.contains("bold") || name.contains("black") || name.contains("heavy") {
                    bold += count
                }
                if traits.contains(.monoSpace) || ["mono", "courier", "consolas", "menlo", "code", "cmtt"].contains(where: name.contains) {
                    monospaced += count
                }
                // TeX takes the bullet of a list from its fonts for formulas.
                if !isSet, ["cmmi", "cmsy", "cmex", "msam", "msbm", "math", "mtextra"].contains(where: name.contains) {
                    isSet = (attributed.string as NSString).substring(with: range).contains { !$0.isWhitespace && !"•·∗*–—".contains($0) }
                }
            }
            let size = sizes.max { $0.value < $1.value }?.key ?? 0
            let rect = line.bounds(for: page)
            // Distances from the top of the page, so lines read in order.
            let flipped = CGRect(x: rect.minX - bounds.minX, y: bounds.maxY - rect.maxY, width: rect.width, height: rect.height)
            // PDFKit sometimes drops a soft hyphen and joins the word in
            // the page text, while still returning two visual lines. A
            // normal selection range includes a trailing space or newline.
            let range = line.numberOfTextRanges(on: page) == 1 ? line.range(at: 0, on: page) : nil
            let continues = wordEnd != nil && range?.location == wordEnd && text.first?.isLetter == true
            wordEnd = range?.length == attributed.length && attributed.string.last?.isLetter == true ? range?.upperBound : nil
            if gap.isFinite {
                let letterBoxes = boxes(of: line, on: page), widths = letterBoxes.map(\.box.width).sorted()
                // For a code font it does not know, PDFKit names another. The
                // letters of one are all as wide.
                if text.allSatisfy(\.isASCII), let middle = widths.dropFirst(widths.count / 2).first,
                   widths.filter({ abs($0 - middle) < middle * 0.04 }).count * 10 >= widths.count * 9 { monospaced = letters }
                // Not the space after a number, a bullet or a sentence.
                isSet = isSet || zip(letterBoxes, letterBoxes.dropFirst()).dropFirst(4).contains {
                    $1.box.minX - $0.box.maxX > size * gap * 1.5 && !endsSentence($0.letter)
                }
            }
            lines.append(Line(text: text, page: index, rect: flipped, size: size,
                              bold: letters > 0 && bold * 10 >= letters * 8,
                              monospaced: letters > 0 && monospaced * 10 >= letters * 8, continuesWord: continues, isSet: isSet))
        }
        return merged(lines, gap: gap)
    }

    /// Where each letter of a line stands, without the spaces.
    private static func boxes(of line: PDFSelection, on page: PDFPage) -> [(letter: String, box: CGRect)] {
        (0..<line.numberOfTextRanges(on: page)).flatMap { index in
            let range = line.range(at: index, on: page)
            return (range.location..<NSMaxRange(range)).compactMap { place -> (String, CGRect)? in
                guard let letter = page.selection(for: NSRange(location: place, length: 1)),
                      let text = letter.string?.trimmingCharacters(in: .whitespacesAndNewlines), !text.isEmpty else { return nil }
                return (text, letter.bounds(for: page))
            }
        }
    }

    /// PDFKit can split one printed line into several pieces, sometimes in
    /// the middle of a word, and can repeat a piece. Rejoins pieces that sit
    /// side by side on the same line.
    static func merged(_ pieces: [Line], gap limit: CGFloat = .infinity) -> [Line] {
        var lines: [Line] = []
        var weights: [CGFloat] = []
        for piece in pieces {
            guard let last = lines.last, last.page == piece.page,
                  abs(piece.rect.minY - last.rect.minY) <= max(piece.rect.height, last.rect.height) * 0.35,
                  piece.rect.maxX > last.rect.maxX - 1,
                  // A justified line is widest after a sentence.
                  piece.rect.minX - last.rect.maxX <= limit * min(piece.size, last.size) * (endsSentence(last.text) ? 1.5 : 1) else {
                lines.append(piece)
                weights.append(piece.rect.width)
                continue
            }
            // A piece drawn over the end of the line repeats text already there.
            guard piece.rect.minX >= last.rect.maxX - 2 else { continue }
            let gap = piece.rect.minX - last.rect.maxX
            // Chinese and Japanese are often set with letter spacing, not spaces.
            let wide = last.text.last.map(isCJK) == true && piece.text.first.map(isCJK) == true
            let spaced = gap > min(piece.size, last.size) * (wide ? 0.6 : 0.18) && !last.text.hasSuffix(" ") && !piece.text.hasPrefix(" ")
            let weight = weights[weights.count - 1]
            lines[lines.count - 1] = Line(text: last.text + (spaced ? " " : "") + piece.text, page: last.page,
                                          rect: last.rect.union(piece.rect),
                                          size: weight >= piece.rect.width ? last.size : piece.size,
                                          bold: last.bold && piece.bold, monospaced: last.monospaced && piece.monospaced,
                                          continuesWord: last.continuesWord, isSet: last.isSet || piece.isSet)
            weights[weights.count - 1] = weight + piece.rect.width
        }
        return lines.map { line in
            var line = line
            line.text = line.text.replacingOccurrences(of: #" {2,}"#, with: " ", options: .regularExpression)
            // Justified Chinese and Japanese lines can come back with spaces between
            // characters; one such space is more likely meant, as after 第一章.
            let range = NSRange(line.text.startIndex..., in: line.text)
            if spacedIdeographs.numberOfMatches(in: line.text, range: range) >= 3 {
                line.text = spacedIdeographs.stringByReplacingMatches(in: line.text, range: range, withTemplate: "")
            }
            return line
        }
    }

    /// Drops lines repeated at the top or bottom of many pages, and page numbers.
    static func withoutRunningHeads(_ lines: [Line], pages: Int) -> [Line] {
        guard pages >= 3 else { return lines }
        var heights: [Int: CGFloat] = [:]
        for line in lines { heights[line.page] = max(heights[line.page] ?? 0, line.rect.maxY) }
        func margin(_ line: Line) -> Bool {
            let height = heights[line.page] ?? 0
            return line.rect.minY < height * 0.09 || line.rect.maxY > height * 0.91
        }
        func key(_ text: String) -> String {
            String(text.lowercased().map { $0.isNumber ? "#" : $0 }).trimmingCharacters(in: .whitespaces)
        }
        var counts: [String: Set<Int>] = [:]
        for line in lines where margin(line) { counts[key(line.text), default: []].insert(line.page) }
        let threshold = max(3, pages * 3 / 10)
        return lines.filter { line in
            guard margin(line) else { return true }
            let text = line.text.trimmingCharacters(in: .whitespaces)
            if text.count <= 12, text.range(of: #"^[-–—\s]*(\d+|[ivxlcdm]+)[-–—\s]*$|^(page|p\.)\s*\d+(\s*(of|/)\s*\d+)?$|^第\s*\d+\s*页$"#,
                                            options: [.regularExpression, .caseInsensitive]) != nil {
                return false
            }
            return (counts[key(line.text)]?.count ?? 0) < threshold
        }
    }

    /// The size most of the page is set in, measured by printed width: a
    /// line of Chinese holds far fewer characters than a line of code.
    static func bodySize(_ lines: [Line]) -> CGFloat {
        var weights: [CGFloat: CGFloat] = [:]
        for line in lines where !line.monospaced { weights[line.size, default: 0] += line.rect.width }
        return weights.max { $0.value < $1.value }?.key ?? 12
    }

    private struct Section {
        let title: String
        let page: Int
    }

    /// The top-level outline entries, or the level below a lone book-title entry.
    private static func outlineSections(_ document: PDFDocument) -> [Section] {
        guard var root = document.outlineRoot else { return [] }
        while root.numberOfChildren == 1, let only = root.child(at: 0), only.numberOfChildren >= 2 { root = only }
        var sections: [Section] = []
        for index in 0..<root.numberOfChildren {
            guard let item = root.child(at: index), let title = item.label?.trimmingCharacters(in: .whitespacesAndNewlines),
                  !title.isEmpty, let page = item.destination?.page else { continue }
            let number = document.index(for: page)
            if let last = sections.last, number < last.page { continue }
            // The book's own table of contents is rebuilt from the chapters.
            if ["contents", "table of contents", "目录", "目錄"].contains(title.lowercased()) { continue }
            sections.append(Section(title: title, page: number))
        }
        return sections
    }

    private enum Block {
        case heading(Int, String)
        case paragraph(String)
        case item(String)
        case code([String])
    }

    /// Renders layout lines as lightweight Markdown (headings, paragraphs, lists, code blocks).
    static func markdown(lines: [Line], body: CGFloat) -> String {
        let blocks = blocks(lines, body: body)
        var out: [String] = []
        var listBuffer: [String] = []
        func flushList() {
            if !listBuffer.isEmpty {
                out.append(listBuffer.joined(separator: "\n"))
                listBuffer.removeAll()
            }
        }
        for block in blocks {
            switch block {
            case .heading(let level, let text):
                flushList()
                let hashes = String(repeating: "#", count: min(max(level, 1), 6))
                out.append("\(hashes) \(text)")
            case .paragraph(let text):
                flushList()
                out.append(text)
            case .item(let text):
                listBuffer.append("- \(text)")
            case .code(let codeLines):
                flushList()
                out.append("```\n" + codeLines.joined(separator: "\n") + "\n```")
            }
        }
        flushList()
        return out.joined(separator: "\n\n")
    }

    static func html(title: String, lines: [Line], body: CGFloat, language: String? = nil) -> String {
        let blocks = blocks(lines, body: body)
        let lang = language.map { " lang=\"\(escape($0))\"" } ?? ""
        var html = "<!DOCTYPE html><html\(lang)><head><meta charset=\"utf-8\"><title>\(escape(title))</title></head><body><article>\n"
        var inList = false
        for block in blocks {
            if case .item = block {} else if inList { html += "</ul>\n"; inList = false }
            switch block {
            case .heading(let level, let text): html += "<h\(level)>\(escape(text))</h\(level)>\n"
            case .paragraph(let text): html += "<p>\(escape(text))</p>\n"
            case .item(let text):
                if !inList { html += "<ul>\n"; inList = true }
                html += "<li>\(escape(text))</li>\n"
            case .code(let lines): html += "<pre><code>\(escape(lines.joined(separator: "\n")))</code></pre>\n"
            }
        }
        if inList { html += "</ul>\n" }
        return html + "</article></body></html>\n"
    }

    private static let spacedIdeographs = try! NSRegularExpression(
        pattern: #"(?<=[\p{Han}\p{Hiragana}\p{Katakana}\u3000-\u303F\uFF00-\uFFEF]) +(?=[\p{Han}\p{Hiragana}\p{Katakana}\u3000-\u303F\uFF00-\uFFEF])"#)
    private static let bullet = try! NSRegularExpression(pattern: #"^\s*([•◦▪▫●○■□‣⁃∙·*]|[-–—](?=\s))\s*"#)
    private static let numbered = try! NSRegularExpression(pattern: #"^\s*(\(?\d{1,3}[.)、]|\(\d{1,3}\)|[a-z][.)])\s+"#)

    private static func blocks(_ lines: [Line], body: CGFloat) -> [Block] {
        // Some PDFs report a bold stand-in font for all text; bold then marks nothing.
        let bodyLines = lines.filter { $0.size == body }
        let boldMarks = bodyLines.filter(\.bold).count * 2 < bodyLines.count
        func isHeading(_ line: Line, body: CGFloat) -> Bool {
            PDFMarkdownImport.isHeading(line, body: body, boldMarks: boldMarks)
        }
        // Heading levels follow the distinct sizes larger than body text.
        let headingSizes = Array(Set(lines.filter { isHeading($0, body: body) }.map(\.size))).sorted(by: >)
        func level(_ line: Line) -> Int {
            guard line.size > body * 1.15 else { return min(headingSizes.count + 1, 4) }
            return min((headingSizes.firstIndex(of: line.size) ?? 0) + 1, 4)
        }
        let left = lines.filter { !$0.monospaced && $0.size == body }.map(\.rect.minX).sorted()
        let margin = left.isEmpty ? 0 : left[left.count / 10]
        let width = lines.filter { $0.size == body }.map(\.rect.maxX).max() ?? 0

        let codeLines = codeLines(lines, body: body, margin: margin)
        // The usual space between lines of a paragraph; most neighboring lines are in one.
        let gaps = zip(lines, lines.dropFirst()).compactMap { first, second -> CGFloat? in
            guard first.page == second.page, first.size == body, second.size == body else { return nil }
            let gap = second.rect.minY - first.rect.maxY
            return gap > -2 && gap < body * 3 ? gap : nil
        }.sorted()
        let leading = gaps.isEmpty ? body * 0.3 : gaps[gaps.count / 4]
        let paragraphGap = max(leading * 1.5, leading + body * 0.35)
        var blocks: [Block] = []
        var text = ""
        var kind = 0 // 0 paragraph, 1 list item
        var code: [String] = []
        var codeLeft: CGFloat = .infinity
        var previous: Line?
        func flush() {
            let trimmed = text.trimmingCharacters(in: .whitespaces)
            if !trimmed.isEmpty { blocks.append(kind == 1 ? .item(trimmed) : .paragraph(trimmed)) }
            text = ""
            kind = 0
        }
        func flushCode() {
            if !code.isEmpty { blocks.append(.code(code)) }
            code = []
            codeLeft = .infinity
        }
        for (index, line) in lines.enumerated() {
            let content = line.text.trimmingCharacters(in: .whitespaces)
            if codeLines[index] {
                flush()
                codeLeft = min(codeLeft, line.rect.minX)
                let indent = max(0, Int(((line.rect.minX - codeLeft) / max(line.size * 0.6, 1)).rounded()))
                code.append(String(repeating: " ", count: indent) + content)
                previous = line
                continue
            }
            flushCode()
            if isHeading(line, body: body) {
                let lead = level(line)
                if case .heading(let last, let heading)? = blocks.last, text.isEmpty, last == lead,
                   let previous, previous.page == line.page, line.rect.minY - previous.rect.maxY < line.size * 0.8 {
                    blocks[blocks.count - 1] = .heading(last, line.continuesWord ? heading + content : join(heading, content))
                } else {
                    flush()
                    blocks.append(.heading(lead, content))
                }
                previous = line
                continue
            }
            let range = NSRange(content.startIndex..., in: content)
            var startsItem = false
            var itemText = content
            if let match = bullet.firstMatch(in: content, range: range), let matched = Range(match.range, in: content) {
                startsItem = true
                itemText = String(content[matched.upperBound...])
            }
            // A numbered line starts a paragraph that keeps its number.
            let numberedLine = numbered.firstMatch(in: content, range: range) != nil
            var breaks = text.isEmpty || startsItem || numberedLine
            if let previous, !breaks {
                let gap = line.rect.minY - previous.rect.maxY
                let indented = line.rect.minX > margin + line.size * 1.2 && kind == 0
                let shortLast = previous.rect.maxX < width - line.size * 4 && endsSentence(previous.text)
                breaks = previous.page == line.page && gap > paragraphGap || indented || shortLast ||
                    previous.size != line.size
            }
            if breaks {
                flush()
                kind = startsItem ? 1 : 0
                text = startsItem ? itemText : content
            } else {
                text = line.continuesWord ? text + content : join(text, content)
            }
            previous = line
        }
        flush()
        flushCode()
        return blocks
    }

    /// Lines set in a code font. PDFKit often reports a stand-in font, so an
    /// indented run of smaller lines with code punctuation counts as code too.
    static func codeLines(_ lines: [Line], body: CGFloat, margin: CGFloat) -> [Bool] {
        var code = lines.map(\.monospaced)
        var start = 0
        while start < lines.count {
            let size = lines[start].size
            guard !code[start], size <= body * 0.85 else {
                start += 1
                continue
            }
            var end = start + 1
            while end < lines.count, lines[end].size == size, !code[end],
                  lines[end].page != lines[end - 1].page || lines[end].rect.minY - lines[end - 1].rect.maxY < lines[end - 1].rect.height * 2 {
                end += 1
            }
            let run = lines[start..<end]
            let indented = run.allSatisfy { $0.rect.minX > margin + 2 }
            let punctuated = run.contains { $0.text.range(of: #"[{}();=<>/\\$#|`]|--|::"#, options: .regularExpression) != nil }
            if indented, punctuated || run.count >= 2 {
                for index in start..<end { code[index] = true }
            }
            start = end
        }
        return code
    }

    static func isHeading(_ line: Line, body: CGFloat, boldMarks: Bool = true) -> Bool {
        let text = line.text.trimmingCharacters(in: .whitespaces)
        guard text.count <= 120, text.contains(where: \.isLetter), !line.monospaced else { return false }
        if line.size >= body * 1.15 { return true }
        return boldMarks && line.bold && line.size >= body * 0.95 && text.count <= 80 && !endsSentence(text)
    }

    private static func endsSentence(_ text: String) -> Bool {
        guard let last = text.trimmingCharacters(in: .whitespaces).last else { return false }
        return ".。!！?？:：;；".contains(last)
    }

    /// Only a soft hyphen marks a discretionary break. A printed hyphen can
    /// belong to an identifier or a compound word, even before a lowercase letter.
    static func join(_ first: String, _ second: String) -> String {
        guard let end = first.last, let start = second.first else { return first + second }
        if end == "\u{00AD}" { return String(first.dropLast()) + second }
        if "-\u{2010}\u{2011}".contains(end), first.dropLast().last?.isWhitespace == false { return first + second }
        if isCJK(end) || isCJK(start) { return first + second }
        return first + " " + second
    }

    private static func isCJK(_ character: Character) -> Bool {
        character.unicodeScalars.contains { scalar in
            scalar.properties.isIdeographic || (0x3000...0x303F).contains(scalar.value) ||
                (0xFF00...0xFFEF).contains(scalar.value) || (0x3040...0x30FF).contains(scalar.value)
        }
    }

    static func escape(_ text: String) -> String {
        text.replacingOccurrences(of: "&", with: "&amp;").replacingOccurrences(of: "<", with: "&lt;")
            .replacingOccurrences(of: ">", with: "&gt;").replacingOccurrences(of: "\"", with: "&quot;")
    }
}
