import Foundation

/// What the status bar under a document reports: its length, its front
/// matter fields, and the project's other Markdown files that link to it.
struct ReaderPageStats: Equatable, Sendable {
    var words = 0
    var characters = 0
    var properties = 0
    var backlinks: [String] = []

    /// Counts a Markdown document as a reader sees it. Each CJK character is
    /// a word, as in other writing tools, and a run of letters or digits in
    /// other scripts is one word. Front matter, link targets, HTML tags and
    /// Markdown punctuation are not part of the text.
    static func measure(_ markdown: String) -> (words: Int, characters: Int, properties: Int) {
        let (body, properties) = splitFrontMatter(markdown)
        let text = body
            .replacingOccurrences(of: #"\]\([^)\n]*\)"#, with: "]", options: .regularExpression)
            .replacingOccurrences(of: #"<[^>\n]+>"#, with: " ", options: .regularExpression)
        var words = 0
        var characters = 0
        var inWord = false
        for scalar in text.unicodeScalars {
            let value = scalar.properties
            if value.isWhitespace || markdownSyntax.contains(scalar) {
                inWord = false
                continue
            }
            characters += 1
            if isCJK(scalar) {
                words += 1
                inWord = false
            } else if value.isAlphabetic || value.numericType != nil || scalar == "'" && inWord {
                if !inWord { words += 1 }
                inWord = true
            } else {
                inWord = false
            }
        }
        return (words, characters, properties)
    }

    private static let markdownSyntax = Set("#*_`>|~[]".unicodeScalars)

    private static func isCJK(_ scalar: Unicode.Scalar) -> Bool {
        switch scalar.value {
        case 0x3040...0x30FF, 0x3400...0x4DBF, 0x4E00...0x9FFF, 0xAC00...0xD7AF, 0xF900...0xFAFF, 0x20000...0x2FA1F:
            true
        default:
            false
        }
    }

    /// The body after a leading YAML block, and the number of top-level keys
    /// the block holds.
    static func splitFrontMatter(_ markdown: String) -> (body: Substring, properties: Int) {
        var text = Substring(markdown)
        if text.hasPrefix("\u{FEFF}") { text = text.dropFirst() }
        // Swift treats CRLF as one Character, distinct from a lone LF.
        guard text.hasPrefix("---\n") || text.hasPrefix("---\r\n"),
              let opening = text.firstIndex(where: \.isNewline) else { return (text, 0) }
        var keys = 0
        var offset = text.index(after: opening)
        while offset < text.endIndex {
            let end = text[offset...].firstIndex(where: \.isNewline) ?? text.endIndex
            let line = text[offset..<end]
            let next = end < text.endIndex ? text.index(after: end) : end
            if line == "---" || line == "..." { return (text[next...], keys) }
            if let first = line.first, !first.isWhitespace, first != "#", first != "-",
               line.range(of: #"^[^:\s][^:]*:(\s|$)"#, options: .regularExpression) != nil {
                keys += 1
            }
            offset = next
        }
        return (text, 0)
    }

    /// The Markdown files in the project that link to `target`, by a
    /// Markdown link resolved from their own folder or by a wiki link to its
    /// name.
    static func backlinks(to target: String, in texts: [(path: String, text: String)],
                          snapshot: FolderProjectSnapshot) -> [String] {
        let name = ((target as NSString).lastPathComponent as NSString).deletingPathExtension
        let stem = (target as NSString).deletingPathExtension
        guard !name.isEmpty else { return [] }
        var found: [String] = []
        for (path, text) in texts where path != target && !isBookStructure(path) {
            // Every link to the file spells out its name, so most files are
            // ruled out without parsing a link.
            guard text.localizedCaseInsensitiveContains(name) || text.contains(encodedName(name)) else { continue }
            if links(in: text, from: path, to: target, name: name, stem: stem, snapshot: snapshot) { found.append(path) }
        }
        return found.sorted { $0.localizedStandardCompare($1) == .orderedAscending }
    }

    /// A book's table of contents links to every chapter; that is structure,
    /// not a reference from one piece of writing to another.
    private static func isBookStructure(_ path: String) -> Bool {
        let name = (path as NSString).lastPathComponent.lowercased()
        return name == "summary.md" || name == "langs.md"
    }

    private static func encodedName(_ name: String) -> String {
        name.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? name
    }

    private static let markdownLink = try! NSRegularExpression(pattern: #"\]\(\s*<?([^)\s>]+)>?[^)]*\)"#)
    private static let wikiLink = try! NSRegularExpression(pattern: #"\[\[([^\]|#\n]+)"#)

    private static func links(in text: String, from source: String, to target: String, name: String, stem: String,
                              snapshot: FolderProjectSnapshot) -> Bool {
        let range = NSRange(text.startIndex..., in: text)
        for match in wikiLink.matches(in: text, range: range) {
            guard let span = Range(match.range(at: 1), in: text) else { continue }
            let linked = text[span].trimmingCharacters(in: .whitespaces)
            let linkedStem = (linked as NSString).deletingPathExtension
            if linked.caseInsensitiveCompare(name) == .orderedSame || linkedStem.caseInsensitiveCompare(stem) == .orderedSame
                || linkedStem.caseInsensitiveCompare(name) == .orderedSame {
                return true
            }
        }
        for match in markdownLink.matches(in: text, range: range) {
            guard let span = Range(match.range(at: 1), in: text) else { continue }
            var href = String(text[span])
            if href.contains("://") || href.hasPrefix("mailto:") || href.hasPrefix("#") { continue }
            if let cut = href.firstIndex(where: { $0 == "#" || $0 == "?" }) { href = String(href[..<cut]) }
            href = href.removingPercentEncoding ?? href
            guard !href.isEmpty, (href as NSString).lastPathComponent.localizedCaseInsensitiveContains(name) else { continue }
            if snapshot.resolveLink(href, from: source)?.relativePath == target { return true }
        }
        return false
    }
}
