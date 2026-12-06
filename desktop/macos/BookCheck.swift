import Foundation

/// A look over a whole book for what a careful editor would mark: a name
/// spelled more than one way, a section named before the chapter that
/// explains it, and glossary terms no chapter uses. Everything is read on
/// this Mac from the built book and its Markdown, only running text is
/// considered, and nothing changes until the writer accepts a fix.
enum BookCheck {
    /// One place a name is written.
    struct Occurrence: Identifiable, Hashable, Sendable {
        let source: String
        let chapterTitle: String
        let range: NSRange
        let text: String
        let excerpt: String
        let excerptRange: NSRange
        let revision: String
        var id: String { "\(source)\u{0}\(range.location)" }
    }

    /// A name written in more than one way, and the way most of the book writes it.
    struct Spelling: Identifiable, Hashable, Sendable {
        let preferred: String
        let preferredCount: Int
        /// The other ways, most frequent first, with how often each is written.
        let variants: [Variant]
        /// Where the book writes it another way.
        let occurrences: [Occurrence]
        var id: String { preferred.lowercased() }

        struct Variant: Hashable, Sendable {
            let text: String
            let count: Int
        }

        var edits: [MarkdownEdits.Edit] {
            occurrences.map {
                MarkdownEdits.Edit(source: $0.source, range: $0.range, text: $0.text, replacement: preferred, revision: $0.revision)
            }
        }
    }

    /// A glossary term no chapter uses.
    struct UnusedTerm: Identifiable, Hashable, Sendable {
        let term: String
        let chapter: String
        let anchor: String?
        var id: String { anchor ?? term }
    }

    struct Report: Sendable {
        var spellings: [Spelling] = []
        /// Sections named in a chapter that comes before them, without a link.
        var namedEarly: [BookLinkSuggestions.Suggestion] = []
        var unusedTerms: [UnusedTerm] = []
        /// Files left out because they have changes not yet saved.
        var filesInUse = 0
        var isEmpty: Bool { spellings.isEmpty && namedEarly.isEmpty && unusedTerms.isEmpty }
    }

    static func run(on graph: BookSectionGraph, site: URL, read: (String) -> String?) throws -> Report {
        let sources = try BookLinkSuggestions.sourcePaths(of: graph, in: site)
        var chapters: [String] = []
        var titles: [String: String] = [:]
        for section in graph.sections where titles[section.chapter] == nil {
            chapters.append(section.chapter)
            titles[section.chapter] = section.chapterTitle
        }
        // Each file once, in reading order, as it is now.
        var files: [(source: String, chapterTitle: String, text: String)] = []
        var position: [String: Int] = [:]
        for chapter in chapters {
            try Task.checkCancellation()
            guard let source = sources[chapter], position[source] == nil, let text = read(source) else { continue }
            position[source] = files.count
            files.append((source, titles[chapter] ?? chapter, text))
        }
        var report = Report()
        report.spellings = spellings(in: files)
        let chapterOrder = Dictionary(chapters.enumerated().map { ($0.element, $0.offset) }, uniquingKeysWith: { first, _ in first })
        let sourceChapter = Dictionary(sources.map { ($0.value, $0.key) }, uniquingKeysWith: { first, second in
            (chapterOrder[first] ?? .max) <= (chapterOrder[second] ?? .max) ? first : second
        })
        report.namedEarly = try BookLinkSuggestions.find(in: graph, site: site, read: { source in
            position[source].map { files[$0].text }
        }, keep: { link in
            guard let here = sourceChapter[link.source].flatMap({ chapterOrder[$0] }),
                  let there = chapterOrder[link.target.chapter] else { return false }
            return there > here
        })
        // The book's own glossary chapter defines terms; it doesn't use them.
        let text = chapters.filter { chapter in
            sources[chapter].map { ($0 as NSString).lastPathComponent.lowercased() != "glossary.md" } ?? true
        }
        // The engine doesn't link a term in code or a heading, so a term
        // written anywhere in a chapter's Markdown is in use.
        let written = files.filter { ($0.source as NSString).lastPathComponent.lowercased() != "glossary.md" }.map(\.text)
        report.unusedTerms = try unusedTerms(in: site, chapters: text).filter { term in
            let isWritten = matcher(for: term.term)
            return !written.contains(where: isWritten)
        }
        return report
    }

    /// The chosen fixes as edits. A name both respelled and linked becomes
    /// one link with the new spelling, so neither fix is lost.
    static func edits(spellings: [Spelling], links: [BookLinkSuggestions.Suggestion]) -> [MarkdownEdits.Edit] {
        var spelling = spellings.flatMap(\.edits)
        var linked: [MarkdownEdits.Edit] = []
        for link in links {
            let inside = spelling.indices.filter { index in
                let fix = spelling[index]
                return fix.source == link.source && fix.range.location >= link.range.location
                    && NSMaxRange(fix.range) <= NSMaxRange(link.range)
            }
            guard !inside.isEmpty else { linked.append(link.edit); continue }
            let text = NSMutableString(string: link.text)
            for index in inside.sorted(by: { spelling[$0].range.location > spelling[$1].range.location }) {
                let fix = spelling[index]
                text.replaceCharacters(in: NSRange(location: fix.range.location - link.range.location, length: fix.range.length),
                                       with: fix.replacement)
            }
            linked.append(MarkdownEdits.Edit(source: link.source, range: link.range, text: link.text,
                                             replacement: "[\(text)](\(link.destination))", revision: link.revision))
            for index in inside.sorted(by: >) { spelling.remove(at: index) }
        }
        return spelling + linked
    }

    // MARK: - Spelling

    /// Words of Latin letters standing on their own: not part of a file name,
    /// address, code or longer token. A word may start a hyphenated compound,
    /// as in "GitHub-hosted", but not a name such as "file-1".
    private static let word = try! NSRegularExpression(
        pattern: #"(?<![\p{Latin}0-9_\-/@.`])\p{Latin}[\p{Latin}0-9]*\p{Latin}[\p{Latin}0-9]*(?![\p{Latin}0-9_/@`]|[.\-][0-9]|\.\p{Latin})"#)

    /// The most places the review lists for one name; every place is fixed.
    static let listedLimit = 60

    /// Names the book writes with different capitals inside the word, such as
    /// "GitHub" and "Github". A different first letter is how sentences
    /// begin, and a word in capitals is emphasis or an acronym; neither counts.
    static func spellings(in files: [(source: String, chapterTitle: String, text: String)]) -> [Spelling] {
        struct Found {
            var counts: [String: Int] = [:]
            var places: [String: [(file: Int, range: NSRange)]] = [:]
        }
        var found: [String: Found] = [:]
        for (index, file) in files.enumerated() {
            let source = file.text as NSString
            for range in BookLinkSuggestions.proseRanges(in: file.text) {
                for match in word.matches(in: file.text, range: range) {
                    let text = source.substring(with: match.range)
                    guard text.count >= 3, text != text.uppercased() else { continue }
                    let key = text.lowercased()
                    found[key, default: Found()].counts[text, default: 0] += 1
                    found[key, default: Found()].places[text, default: []].append((index, match.range))
                }
            }
        }
        /// The word as written past its first letter.
        func shape(_ text: String) -> String { text.prefix(1).lowercased() + text.dropFirst() }
        let revisions = files.map { BookLinkSuggestions.digest($0.text) }
        var spellings: [Spelling] = []
        for (_, entry) in found {
            var shapes: [String: Int] = [:]
            for (text, count) in entry.counts { shapes[shape(text), default: 0] += count }
            guard shapes.count > 1 else { continue }
            let ranked = shapes.sorted { $0.value == $1.value ? $0.key < $1.key : $0.value > $1.value }
            let main = ranked[0]
            let others = ranked.dropFirst().reduce(0) { $0 + $1.value }
            // Only a clear majority says which way is meant.
            guard main.value >= 2, main.value > others else { continue }
            let preferred = entry.counts.filter { shape($0.key) == main.key }
                .max { $0.value == $1.value ? $0.key > $1.key : $0.value < $1.value }!.key
            let variants = entry.counts.filter { shape($0.key) != main.key }
                .sorted { $0.value == $1.value ? $0.key < $1.key : $0.value > $1.value }
            let occurrences = variants.flatMap { variant in
                (entry.places[variant.key] ?? []).map { place -> Occurrence in
                    let file = files[place.file]
                    let (excerpt, excerptRange) = BookLinkSuggestions.excerpt(around: place.range, in: file.text as NSString)
                    return Occurrence(source: file.source, chapterTitle: file.chapterTitle, range: place.range,
                                      text: variant.key, excerpt: excerpt, excerptRange: excerptRange,
                                      revision: revisions[place.file])
                }
            }
            .sorted { ($0.source, $0.range.location) < ($1.source, $1.range.location) }
            spellings.append(Spelling(preferred: preferred, preferredCount: main.value,
                                      variants: variants.map { Spelling.Variant(text: $0.key, count: $0.value) },
                                      occurrences: occurrences))
        }
        return spellings.sorted { $0.preferred.lowercased() < $1.preferred.lowercased() }
    }

    // MARK: - Glossary

    private struct IndexEntry: Decodable {
        let f: String?
        let d: Bool?
    }

    /// Glossary terms that no chapter links: the engine links every use of a
    /// term to its definition, so a term without one is never used.
    static func unusedTerms(in site: URL, chapters: [String]) throws -> [UnusedTerm] {
        let data = try Data(contentsOf: site.appendingPathComponent("search-index.json"))
        let entries = try JSONDecoder().decode([IndexEntry].self, from: data)
        guard let glossary = entries.first(where: { $0.d == true && $0.f != nil })?.f,
              let page = try? String(contentsOf: site.appendingPathComponent(glossary), encoding: .utf8) else { return [] }
        let definition = try NSRegularExpression(pattern: #"<dt\b[^>]*\bid="(glossary-[^"]+)"[^>]*>\s*(?:<strong>)?([^<]+)"#)
        let terms = definition.matches(in: page, range: NSRange(location: 0, length: (page as NSString).length)).map {
            (anchor: (page as NSString).substring(with: $0.range(at: 1)),
             term: unescaped((page as NSString).substring(with: $0.range(at: 2)).trimmingCharacters(in: .whitespacesAndNewlines)))
        }
        guard !terms.isEmpty else { return [] }
        let link = try NSRegularExpression(pattern: #"<a\b[^>]*\bclass="glossary-term"[^>]*>"#)
        let href = try NSRegularExpression(pattern: ##"\bhref="[^"#]*#([^"]+)""##)
        var used = Set<String>()
        for chapter in chapters where chapter != glossary {
            try Task.checkCancellation()
            guard let html = try? String(contentsOf: site.appendingPathComponent(chapter), encoding: .utf8) else { continue }
            let text = html as NSString
            for tag in link.matches(in: html, range: NSRange(location: 0, length: text.length)) {
                let element = text.substring(with: tag.range) as NSString
                if let fragment = href.firstMatch(in: element as String, range: NSRange(location: 0, length: element.length)) {
                    used.insert(element.substring(with: fragment.range(at: 1)))
                }
            }
        }
        return terms.filter { !used.contains($0.anchor) }.map { UnusedTerm(term: $0.term, chapter: glossary, anchor: $0.anchor) }
    }

    /// Whether a text writes a term, as a whole word where words have spaces.
    static func matcher(for term: String) -> (String) -> Bool {
        guard !term.isEmpty else { return { _ in false } }
        if term.unicodeScalars.contains(where: BookKnowledgeMap.isCJK) {
            return { $0.range(of: term, options: [.caseInsensitive]) != nil }
        }
        let pattern = #"(?<![\p{L}\p{N}_])"# + NSRegularExpression.escapedPattern(for: term) + #"(?![\p{L}\p{N}_])"#
        guard let regex = try? NSRegularExpression(pattern: pattern, options: [.caseInsensitive]) else { return { _ in false } }
        return { regex.firstMatch(in: $0, range: NSRange(location: 0, length: ($0 as NSString).length)) != nil }
    }

    private static func unescaped(_ text: String) -> String {
        text.replacingOccurrences(of: "&quot;", with: "\"").replacingOccurrences(of: "&#39;", with: "'")
            .replacingOccurrences(of: "&#34;", with: "\"").replacingOccurrences(of: "&lt;", with: "<")
            .replacingOccurrences(of: "&gt;", with: ">").replacingOccurrences(of: "&amp;", with: "&")
    }
}
