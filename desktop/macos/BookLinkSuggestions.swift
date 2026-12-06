import CryptoKit
import Foundation

/// Places where a book names one of its own chapters or sections without
/// linking to it, and the Markdown link that would. Found on this Mac from
/// the built book and its Markdown files. Nothing is changed until the
/// writer accepts the links, and each file is written only if it is still
/// as it was when the links were found.
enum BookLinkSuggestions {
    struct Suggestion: Identifiable, Hashable, Sendable {
        /// The Markdown file, as the project names it.
        let source: String
        let chapterTitle: String
        /// Where the name sits in the file's text, in UTF-16 units.
        let range: NSRange
        /// The name as the text writes it.
        let text: String
        let target: BookSectionGraph.Section
        /// The link's destination, relative to the file.
        let destination: String
        /// The line around the name, and where the name sits in it.
        let excerpt: String
        let excerptRange: NSRange
        /// The file's text the suggestion was found in.
        let revision: String

        var id: String { "\(source)\u{0}\(range.location)" }
        var markdown: String { "[\(text)](\(destination))" }
    }

    /// A place the book can be linked to, by the name it goes by.
    struct Target: Sendable {
        let key: String
        let title: String
        let section: BookSectionGraph.Section
        let file: String
    }

    /// The most links suggested in one file: the first mention of each place is enough.
    static let perFileLimit = 20

    // MARK: - Finding

    /// The links a book could add. `read` returns a Markdown file's text by
    /// its project path, or nil when it can't be changed here.
    static func find(in graph: BookSectionGraph, site: URL, read: (String) -> String?) throws -> [Suggestion] {
        let sources = try sourcePaths(of: graph, in: site)
        let chapterTitles = Dictionary(graph.sections.map { ($0.chapter, $0.chapterTitle) }, uniquingKeysWith: { first, _ in first })
        let targets = graph.mentionTargets.compactMap { target -> Target? in
            guard let file = sources[target.section.chapter] else { return nil }
            return Target(key: target.key, title: target.title, section: target.section, file: file)
        }
        var found: [Suggestion] = []
        var seenFiles = Set<String>()
        for chapter in graph.sections.map(\.chapter) {
            try Task.checkCancellation()
            guard let file = sources[chapter], seenFiles.insert(file).inserted, let text = read(file) else { continue }
            found += suggestions(in: text, file: file, chapterTitle: chapterTitles[chapter] ?? chapter, targets: targets)
        }
        return found
    }

    static func suggestions(in text: String, file: String, chapterTitle: String,
                            targets: [Target]) -> [Suggestion] {
        let source = text as NSString
        let prose = proseRanges(in: text)
        guard !prose.isEmpty else { return [] }
        let linked = linkedFiles(in: text, from: file)
        let revision = digest(text)
        var taken: [NSRange] = []
        var linkedTargets = Set<String>()
        var found: [Suggestion] = []
        for target in targets where target.file != file && !linked.contains(normalized(target.file).lowercased()) {
            guard found.count < perFileLimit, !linkedTargets.contains(target.section.id),
                  let range = firstMatch(of: target, in: source, within: prose, avoiding: taken) else { continue }
            taken.append(range)
            linkedTargets.insert(target.section.id)
            let (excerpt, excerptRange) = excerpt(around: range, in: source)
            let fragment = target.section.anchor.map { "#\($0)" } ?? ""
            found.append(Suggestion(source: file, chapterTitle: chapterTitle, range: range, text: source.substring(with: range),
                                    target: target.section, destination: destination(from: file, to: target.file) + fragment,
                                    excerpt: excerpt, excerptRange: excerptRange, revision: revision))
        }
        return found.sorted { $0.range.location < $1.range.location }
    }

    /// The Markdown file each built chapter comes from.
    private static func sourcePaths(of graph: BookSectionGraph, in site: URL) throws -> [String: String] {
        var paths: [String: String] = [:]
        for chapter in Set(graph.sections.map(\.chapter)) {
            try Task.checkCancellation()
            let page = site.appendingPathComponent(chapter)
            guard page.standardizedFileURL.path.hasPrefix(site.standardizedFileURL.path),
                  let html = try? String(contentsOf: page, encoding: .utf8) else { continue }
            let marker = "data-reader-chapter=\"\(escaped(chapter))\""
            guard let tag = html.range(of: marker), let start = html[..<tag.lowerBound].lastIndex(of: "<"),
                  let end = html[tag.upperBound...].firstIndex(of: ">") else { continue }
            let element = html[start..<end]
            guard let attribute = element.range(of: "data-reader-source=\""),
                  let close = element[attribute.upperBound...].firstIndex(of: "\"") else { continue }
            let path = unescaped(String(element[attribute.upperBound..<close]))
            if !path.isEmpty, ["md", "markdown"].contains((path as NSString).pathExtension.lowercased()) { paths[chapter] = path }
        }
        return paths
    }

    // MARK: - Where a link can go

    /// The parts of a Markdown file that are running text: not front matter,
    /// code, headings, HTML, math, or an existing link, image or URL. Code
    /// fences are found inside block quotes and list items too, and inline
    /// syntax is matched across a whole paragraph, as it may wrap lines.
    /// When in doubt a block is left out: a missed link costs less than a
    /// link written into code.
    static func proseRanges(in text: String) -> [NSRange] {
        let source = text as NSString
        var lines: [NSRange] = []
        source.enumerateSubstrings(in: NSRange(location: 0, length: source.length), options: [.byLines, .substringNotRequired]) {
            _, range, _, _ in lines.append(range)
        }
        func line(_ index: Int) -> String { index < lines.count ? source.substring(with: lines[index]) : "" }
        var ranges: [NSRange] = []
        var paragraph: [NSRange] = []
        func flush() {
            if let first = paragraph.first, let last = paragraph.last {
                ranges += unmasked(NSRange(location: first.location, length: NSMaxRange(last) - first.location), in: source)
            }
            paragraph = []
        }
        var index = 0
        if line(0).trimmingCharacters(in: .whitespaces) == "---" {
            index = 1
            while index < lines.count, !["---", "..."].contains(line(index).trimmingCharacters(in: .whitespaces)) { index += 1 }
            index += 1
        }
        var fence: String?
        var inMath = false
        /// What ends an HTML block: a closing tag or comment end, or "" for the next blank line.
        var htmlEnd: String?
        var inIndentedCode = false
        var previousBlank = true
        while index < lines.count {
            let raw = line(index)
            let bare = content(of: raw)
            let indent = raw.prefix { $0 == " " }.count
            defer {
                previousBlank = bare.isEmpty
                index += 1
            }
            if let open = fence {
                if bare.hasPrefix(open), bare.allSatisfy({ $0 == open.first }) { fence = nil }
                continue
            }
            if let end = htmlEnd {
                if end.isEmpty ? bare.isEmpty : raw.localizedCaseInsensitiveContains(end) { htmlEnd = nil }
                continue
            }
            if let marker = ["```", "~~~"].first(where: { bare.hasPrefix($0) }) {
                flush()
                fence = String(bare.prefix { $0 == marker.first })
                continue
            }
            if bare.hasPrefix("$$") {
                flush()
                if !(bare.count > 2 && bare.hasSuffix("$$")) { inMath.toggle() }
                continue
            }
            if inMath { continue }
            if bare.isEmpty {
                flush()
                continue
            }
            // Indented code runs until a line that isn't indented.
            let indented = indent >= 4 || raw.hasPrefix("\t")
            if inIndentedCode, indented { continue }
            inIndentedCode = previousBlank && paragraph.isEmpty && indented
            if inIndentedCode { continue }
            if bare.hasPrefix("<") {
                flush()
                htmlEnd = htmlBlockEnd(bare)
                continue
            }
            if isSetextUnderline(line(index + 1)) {
                // The paragraph so far is a heading.
                paragraph = []
                continue
            }
            if bare.hasPrefix("#") || isReferenceDefinition(bare) || isRule(bare) || isTableRule(bare) {
                flush()
                continue
            }
            paragraph.append(lines[index])
        }
        flush()
        return ranges
    }

    /// A line without the block quote and list markers it sits in, and its indent.
    private static func content(of line: String) -> String {
        var rest = Substring(line)
        while true {
            let trimmed = rest.drop { $0 == " " || $0 == "\t" }
            if trimmed.hasPrefix(">") {
                rest = trimmed.dropFirst()
                continue
            }
            if let marker = trimmed.range(of: #"^([-*+]|\d{1,9}[.)])[ \t]+"#, options: .regularExpression) {
                rest = trimmed[marker.upperBound...]
                continue
            }
            return String(trimmed).trimmingCharacters(in: .whitespaces)
        }
    }

    /// Where an HTML block that starts on this line ends; nil when it ends on it.
    private static func htmlBlockEnd(_ line: String) -> String? {
        let lower = line.lowercased()
        if lower.hasPrefix("<!--") { return lower.contains("-->") ? nil : "-->" }
        for tag in ["pre", "script", "style", "textarea"] where lower.hasPrefix("<\(tag)") {
            return lower.contains("</\(tag)>") ? nil : "</\(tag)>"
        }
        return ""
    }

    private static func isRule(_ line: String) -> Bool {
        let marks = line.filter { !$0.isWhitespace }
        guard marks.count >= 3, let first = marks.first, "-*_".contains(first) else { return false }
        return marks.allSatisfy { $0 == first }
    }

    private static func isTableRule(_ line: String) -> Bool {
        line.contains("-") && line.allSatisfy { "|-: ".contains($0) }
    }

    private static func isSetextUnderline(_ line: String) -> Bool {
        let trimmed = line.trimmingCharacters(in: .whitespaces)
        guard !trimmed.isEmpty, line.prefix(while: { $0 == " " }).count < 4 else { return false }
        return trimmed.allSatisfy { $0 == "=" } || (trimmed.allSatisfy { $0 == "-" } && trimmed.count >= 2)
    }

    private static func isReferenceDefinition(_ line: String) -> Bool {
        line.range(of: #"^\[[^\]]+\]:\s"#, options: .regularExpression) != nil
    }

    /// Inline code, links, images, autolinks, HTML tags, URLs, math and attributes.
    private static let inlineSyntax = try! NSRegularExpression(pattern: [
        #"(`+)[\s\S]*?\1"#,
        #"!?\[[^\]]*\](\([^)]*\)|\[[^\]]*\])?"#,
        #"\]\([^)]*\)"#,
        #"<[^>]+>"#,
        #"(https?|ftp|mailto):[^\s)>\]]+"#,
        #"www\.[^\s)>\]]+"#,
        #"\$[^$\n]+\$"#,
        #"\{[^}\n]*\}"#,
    ].joined(separator: "|"))

    private static func unmasked(_ block: NSRange, in source: NSString) -> [NSRange] {
        let line = block
        var ranges: [NSRange] = []
        var cursor = line.location
        for match in inlineSyntax.matches(in: source as String, range: line) {
            if match.range.location > cursor { ranges.append(NSRange(location: cursor, length: match.range.location - cursor)) }
            cursor = max(cursor, NSMaxRange(match.range))
        }
        if NSMaxRange(line) > cursor { ranges.append(NSRange(location: cursor, length: NSMaxRange(line) - cursor)) }
        return ranges
    }

    /// The first place a name is written as words of its own, inside running text.
    private static func firstMatch(of target: Target, in source: NSString, within prose: [NSRange], avoiding taken: [NSRange]) -> NSRange? {
        let key = target.key
        guard let first = key.unicodeScalars.first, let last = key.unicodeScalars.last else { return nil }
        func isWord(_ unit: unichar) -> Bool {
            guard let scalar = Unicode.Scalar(unit) else { return false }
            return scalar == "_" || (!BookKnowledgeMap.isCJK(scalar) && CharacterSet.alphanumerics.contains(scalar))
        }
        for range in prose where range.length >= (key as NSString).length {
            var search = range
            while search.length > 0 {
                let found = source.range(of: key, options: [.caseInsensitive, .diacriticInsensitive], range: search)
                guard found.location != NSNotFound else { break }
                let left = BookKnowledgeMap.isCJK(first) || found.location == range.location || !isWord(source.character(at: found.location - 1))
                let right = BookKnowledgeMap.isCJK(last) || NSMaxRange(found) == NSMaxRange(range)
                    || !isWord(source.character(at: NSMaxRange(found)))
                if left, right, names(target.title, source.substring(with: found)),
                   !taken.contains(where: { NSIntersectionRange($0, found).length > 0 }) { return found }
                let next = found.location + max(found.length, 1)
                search = NSRange(location: next, length: NSMaxRange(range) - next)
            }
        }
        return nil
    }

    /// Whether text names a place rather than just using the same words. A
    /// title written in Title Case ("Code Highlighting") is named only in its
    /// own capitals, save the first letter; in lower case it is an ordinary
    /// phrase. A title in sentence case can't tell them apart, so any case will do.
    static func names(_ title: String, _ text: String) -> Bool {
        let rest = title.dropFirst()
        guard rest.contains(where: \.isUppercase) else { return true }
        return rest.compare(text.dropFirst(), options: .diacriticInsensitive) == .orderedSame
    }

    /// The Markdown files a file already links to.
    private static func linkedFiles(in text: String, from file: String) -> Set<String> {
        // Inline links, reference definitions and HTML links.
        let pattern = try! NSRegularExpression(pattern: #"\]\(\s*<?([^)\s>#]+)|(?m)^ {0,3}\[[^\]]+\]:\s*<?([^\s>#]+)|href\s*=\s*["']([^"'#]+)"#,
                                               options: [.caseInsensitive])
        let source = text as NSString
        var files = Set<String>()
        let base = (file as NSString).deletingLastPathComponent
        for match in pattern.matches(in: text, range: NSRange(location: 0, length: source.length)) {
            guard let group = (1...3).map(match.range(at:)).first(where: { $0.location != NSNotFound }) else { continue }
            let raw = source.substring(with: group)
            let link = raw.removingPercentEncoding ?? raw
            guard !link.contains(":") else { continue }
            files.insert(normalized((base as NSString).appendingPathComponent(link)).lowercased())
        }
        return files
    }

    private static func normalized(_ path: String) -> String {
        var parts: [String] = []
        for part in path.split(separator: "/") {
            if part == "." || part.isEmpty { continue }
            if part == "..", !parts.isEmpty { parts.removeLast() } else { parts.append(String(part)) }
        }
        return parts.joined(separator: "/")
    }

    /// A path from one project file to another, as a Markdown link writes it.
    static func destination(from file: String, to target: String) -> String {
        let from = normalized(file).split(separator: "/").dropLast().map(String.init)
        let to = normalized(target).split(separator: "/").map(String.init)
        var common = 0
        while common < from.count, common < to.count - 1, from[common] == to[common] { common += 1 }
        let path = (Array(repeating: "..", count: from.count - common) + to[common...]).joined(separator: "/")
        return path.contains(where: { $0 == " " || $0 == "(" || $0 == ")" }) ? "<\(path)>" : path
    }

    private static func excerpt(around range: NSRange, in source: NSString) -> (String, NSRange) {
        let line = source.lineRange(for: range)
        let start = max(line.location, range.location - 70)
        let end = min(NSMaxRange(line), NSMaxRange(range) + 90)
        let raw = source.substring(with: NSRange(location: start, length: end - start))
        let leading = raw.prefix { $0.isWhitespace }.utf16.count
        var text = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        var location = range.location - start - leading
        if start > line.location {
            text = "…" + text
            location += 1
        }
        if end < NSMaxRange(line) { text += "…" }
        return (text, NSRange(location: location, length: range.length))
    }

    static func digest(_ text: String) -> String {
        SHA256.hash(data: Data(text.utf8)).prefix(16).map { String(format: "%02x", $0) }.joined()
    }

    private static func escaped(_ text: String) -> String {
        text.replacingOccurrences(of: "&", with: "&amp;").replacingOccurrences(of: "\"", with: "&quot;")
    }

    private static func unescaped(_ text: String) -> String {
        text.replacingOccurrences(of: "&quot;", with: "\"").replacingOccurrences(of: "&#39;", with: "'")
            .replacingOccurrences(of: "&#34;", with: "\"").replacingOccurrences(of: "&lt;", with: "<")
            .replacingOccurrences(of: "&gt;", with: ">").replacingOccurrences(of: "&amp;", with: "&")
    }

    // MARK: - Writing

    /// A file the links were written to, and its text before and after, to undo them.
    struct Written: Sendable {
        let source: String
        let url: URL
        let before: String
        let after: String
        let revision: ReaderSourceMonitor.Revision?
        let count: Int
    }

    struct Outcome: Sendable {
        var written: [Written] = []
        /// Links not added because their file changed since they were found, or couldn't be written.
        var skipped = 0
        var added: Int { written.reduce(0) { $0 + $1.count } }
    }

    /// Adds the links, file by file. A file that changed since the links
    /// were found is left alone.
    static func apply(_ suggestions: [Suggestion], resolve: (String) -> URL?) -> Outcome {
        var outcome = Outcome()
        let byFile = Dictionary(grouping: suggestions, by: \.source)
        for source in byFile.keys.sorted() {
            let links = byFile[source] ?? []
            guard let url = resolve(source), var draft = try? MarkdownDraft(contentsOf: url),
                  links.allSatisfy({ $0.revision == digest(draft.text) }) else {
                outcome.skipped += links.count
                continue
            }
            let before = draft.text
            let text = NSMutableString(string: before)
            var count = 0
            var end = Int.max
            for link in links.sorted(by: { $0.range.location > $1.range.location }) where NSMaxRange(link.range) <= end {
                guard NSMaxRange(link.range) <= text.length, text.substring(with: link.range) == link.text else { continue }
                text.replaceCharacters(in: link.range, with: link.markdown)
                end = link.range.location
                count += 1
            }
            outcome.skipped += links.count - count
            guard count > 0 else { continue }
            draft.text = text as String
            do {
                let revision = try draft.save(to: url)
                outcome.written.append(Written(source: source, url: url, before: before, after: draft.text,
                                               revision: revision, count: count))
            } catch {
                outcome.skipped += count
            }
        }
        return outcome
    }

    /// Takes the links out again, from each file still as they left it.
    static func undo(_ written: [Written]) -> (restored: [Written], kept: Int) {
        var restored: [Written] = []
        var kept = 0
        for file in written {
            guard var draft = try? MarkdownDraft(contentsOf: file.url), draft.text == file.after else {
                kept += file.count
                continue
            }
            draft.text = file.before
            if let revision = try? draft.save(to: file.url) {
                restored.append(Written(source: file.source, url: file.url, before: file.after, after: file.before,
                                        revision: revision, count: file.count))
            } else {
                kept += file.count
            }
        }
        return (restored, kept)
    }
}
