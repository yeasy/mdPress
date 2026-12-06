import Foundation
import NaturalLanguage

/// The sections of a built book and how they connect: the links between
/// them, the places one names another without linking to it, and the
/// sections whose words overlap most. Everything is computed on this Mac from
/// the book's search index, so it needs no model and sends nothing anywhere.
struct BookSectionGraph: Sendable {
    struct Section: Identifiable, Hashable, Sendable {
        let id: String
        let chapter: String
        let chapterTitle: String
        let anchor: String?
        let title: String
        let order: Int

        var position: ReadingPosition {
            ReadingPosition(chapter: chapter, anchor: anchor, chapterTitle: chapterTitle,
                            sectionTitle: anchor == nil ? nil : title)
        }

        /// The chapter and section, as a reader would name the place.
        var place: String { anchor == nil || title == chapterTitle ? chapterTitle : "\(chapterTitle) › \(title)" }
    }

    /// A link between two sections, with the words around it where it sits.
    struct Reference: Identifiable, Hashable, Sendable {
        let section: Section
        let context: String
        var id: String { section.id }
    }

    /// A page or section named in the text without a link to it.
    struct Mention: Identifiable, Hashable, Sendable {
        let term: String
        let target: Section
        let excerpt: String
        var id: String { target.id }
    }

    /// A section in another chapter whose words overlap with this one.
    struct Related: Identifiable, Hashable, Sendable {
        let section: Section
        let shared: [String]
        let score: Double
        var id: String { section.id }
    }

    struct Relations: Sendable, Equatable {
        let section: Section
        let incoming: [Reference]
        let incomingToChapter: [Reference]
        let outgoing: [Reference]
        let mentions: [Mention]
        let related: [Related]

        var isEmpty: Bool {
            incoming.isEmpty && incomingToChapter.isEmpty && outgoing.isEmpty && mentions.isEmpty && related.isEmpty
        }
    }

    let sections: [Section]
    let revision = UUID()
    private let texts: [String]
    private let ids: [String: Int]
    private let links: [Link]
    private let terms: [Term]
    private let vectors: [[(term: Int, weight: Double)]]
    private let postings: [[(section: Int, weight: Double)]]
    private let words: [String]

    private struct Link: Hashable, Sendable {
        let from: Int
        let to: Int
        let context: String
    }

    private struct Term: Sendable {
        let title: String
        let key: String
        let target: Int
    }

    // MARK: - Questions

    func section(for position: ReadingPosition) -> Section? {
        if let anchor = position.anchor, let index = ids[Self.id(position.chapter, anchor)] { return sections[index] }
        return ids[Self.id(position.chapter, nil)].map { sections[$0] }
    }

    func relations(for section: Section) -> Relations {
        guard let index = ids[section.id] else {
            return Relations(section: section, incoming: [], incomingToChapter: [], outgoing: [], mentions: [], related: [])
        }
        var incoming: [Reference] = [], toChapter: [Reference] = [], outgoing: [Reference] = []
        var seenIn = Set<Int>(), seenOut = Set<Int>()
        for link in links {
            if link.to == index, seenIn.insert(link.from).inserted {
                incoming.append(Reference(section: sections[link.from], context: link.context))
            } else if section.anchor != nil, sections[link.to].chapter == section.chapter, sections[link.to].anchor == nil,
                      sections[link.from].chapter != section.chapter, seenIn.insert(link.from).inserted {
                toChapter.append(Reference(section: sections[link.from], context: link.context))
            }
            if link.from == index, seenOut.insert(link.to).inserted {
                outgoing.append(Reference(section: sections[link.to], context: link.context))
            }
        }
        let linkedChapters = Set(outgoing.map(\.section.chapter))
        let mentions = mentions(in: index, skipping: linkedChapters)
        let shown = seenIn.union(seenOut)
        return Relations(section: section, incoming: incoming, incomingToChapter: Array(toChapter.prefix(8)),
                         outgoing: outgoing, mentions: mentions, related: related(to: index, excluding: shown))
    }

    /// The names prose may give a section, longest first, and the section each names.
    var mentionTargets: [(key: String, title: String, section: Section)] {
        terms.map { ($0.key, $0.title, sections[$0.target]) }
    }

    private func mentions(in index: Int, skipping linkedChapters: Set<String>) -> [Mention] {
        let original = texts[index]
        guard !original.isEmpty else { return [] }
        let text = original.lowercased()
        let chapter = sections[index].chapter
        var found: [Mention] = []
        var matchedKeys: [String] = []
        var targets = Set<Int>()
        for term in terms {
            let target = sections[term.target]
            guard target.chapter != chapter, !linkedChapters.contains(target.chapter), !targets.contains(term.target),
                  !matchedKeys.contains(where: { $0.contains(term.key) }),
                  BookKnowledgeMap.containsTerm(term.key, in: text) else { continue }
            targets.insert(term.target)
            matchedKeys.append(term.key)
            found.append(Mention(term: term.title, target: target, excerpt: Self.excerpt(around: term.key, in: original)))
            if found.count == 12 { break }
        }
        return found
    }

    private func related(to index: Int, excluding shown: Set<Int>) -> [Related] {
        var scores: [Int: Double] = [:]
        for (term, weight) in vectors[index] {
            for (other, otherWeight) in postings[term] where other != index {
                scores[other, default: 0] += weight * otherWeight
            }
        }
        let chapter = sections[index].chapter
        // At most two matches from a chapter, so the list spans the book.
        var perChapter: [String: Int] = [:]
        let best = scores.filter { $0.value >= Self.relatedThreshold && sections[$0.key].chapter != chapter && !shown.contains($0.key) }
            .sorted { $0.value == $1.value ? $0.key < $1.key : $0.value > $1.value }
            .filter { match in
                perChapter[sections[match.key].chapter, default: 0] += 1
                return perChapter[sections[match.key].chapter]! <= 2
            }
            .prefix(5)
        let own = Dictionary(uniqueKeysWithValues: vectors[index].map { ($0.term, $0.weight) })
        let mine = texts[index].lowercased()
        return best.map { other, score in
            Related(section: sections[other], shared: sharedNames(mine, texts[other].lowercased(), own: own, other: other),
                    score: score)
        }
    }

    /// What two sections have in common, in words a reader recognizes: the
    /// pages and sections both name, or else the words that weigh most in both.
    private func sharedNames(_ first: String, _ second: String, own: [Int: Double], other: Int) -> [String] {
        var names: [String] = []
        for term in terms where names.count < 3 {
            guard !names.contains(where: { $0.lowercased().contains(term.key) }),
                  BookKnowledgeMap.containsTerm(term.key, in: first), BookKnowledgeMap.containsTerm(term.key, in: second)
            else { continue }
            names.append(term.title)
        }
        if !names.isEmpty { return names }
        let common = vectors[other].compactMap { term, weight in own[term].map { (term, $0 * weight) } }
            .sorted { $0.1 > $1.1 }
            .map { words[$0.0] }
            .filter { $0.count >= 3 && $0.allSatisfy { !$0.isNumber } && $0.unicodeScalars.allSatisfy(\.isASCII)
                && !Self.fillerWords.contains($0) }
        if !common.isEmpty { return Array(common.prefix(3)) }
        return Self.sharedWords(first, second)
    }

    /// Chinese and Japanese are indexed by character pairs, which read as
    /// nonsense on their own, so the words two sections share are found by
    /// splitting both into words.
    private static func sharedWords(_ first: String, _ second: String) -> [String] {
        func words(_ text: String) -> [String: Int] {
            let tokenizer = NLTokenizer(unit: .word)
            tokenizer.string = text
            var counts: [String: Int] = [:]
            tokenizer.enumerateTokens(in: text.startIndex..<text.endIndex) { range, _ in
                let word = String(text[range])
                if word.unicodeScalars.filter({ $0.properties.isIdeographic }).count >= 2, !fillerWords.contains(word) {
                    counts[word, default: 0] += 1
                }
                return true
            }
            return counts
        }
        let mine = words(first), theirs = words(second)
        var shared: [(word: String, weight: Int)] = []
        for (word, count) in mine {
            guard let other = theirs[word] else { continue }
            shared.append((word, min(count, other) * word.count))
        }
        shared.sort { $0.weight == $1.weight ? $0.word < $1.word : $0.weight > $1.weight }
        return shared.prefix(3).map(\.word)
    }

    private static let fillerWords: Set<String> = [
        "actually", "also", "just", "like", "use", "used", "uses", "using", "make", "makes", "need", "needs", "each",
        "every", "more", "most", "other", "some", "such", "than", "then", "them", "they", "your", "you", "can", "will",
        "would", "should", "could", "may", "might", "must", "have", "has", "had", "not", "but", "all", "any", "its",
        "our", "out", "over", "only", "very", "same", "when", "what", "which", "while", "with", "without", "into",
        "from", "this", "that", "these", "those", "there", "here", "where", "how", "why", "who", "the", "and", "for",
        "are", "was", "were", "one", "two", "three", "seven", "enter", "press", "choose", "click", "see", "get",
        "first", "last", "next", "new", "way", "want", "now", "even", "still", "well", "much", "many", "few",
        "可以", "需要", "如果", "通过", "进行", "时候", "这个", "那个", "这些", "那些", "使用", "我们", "你的", "没有",
        "已经", "或者", "以及", "因为", "所以", "但是", "然后", "其中", "一个", "所有", "每个", "就是", "不会", "还是",
    ]

    private static let relatedThreshold = 0.15

    private static func excerpt(around key: String, in text: String) -> String {
        guard let range = text.range(of: key, options: .caseInsensitive) else { return "" }
        let start = text.index(range.lowerBound, offsetBy: -48, limitedBy: text.startIndex) ?? text.startIndex
        let end = text.index(range.upperBound, offsetBy: 72, limitedBy: text.endIndex) ?? text.endIndex
        var snippet = String(text[start..<end]).trimmingCharacters(in: .whitespacesAndNewlines)
        if start > text.startIndex { snippet = "…" + snippet }
        if end < text.endIndex { snippet += "…" }
        return snippet
    }

    private static func id(_ chapter: String, _ anchor: String?) -> String { "\(chapter)#\(anchor ?? "")" }

    // MARK: - Building

    static func build(in directory: URL) throws -> BookSectionGraph {
        let url = directory.appendingPathComponent("search-index.json")
        let size = try url.resourceValues(forKeys: [.fileSizeKey]).fileSize ?? 0
        guard size <= 24 * 1024 * 1024 else { throw CocoaError(.fileReadTooLarge) }
        let data = try Data(contentsOf: url, options: .mappedIfSafe)
        let decoder = JSONDecoder()
        let entries = if let project = try? decoder.decode(ProjectIndex.self, from: data) {
            project.entries
        } else {
            try decoder.decode([Entry].self, from: data)
        }
        return try BookSectionGraph(entries: entries)
    }

    private struct ProjectIndex: Decodable { let entries: [Entry] }

    private struct Entry: Decodable {
        let t: String
        let f: String?
        let x: String?
        let l: [IndexLink]?
        let i: Int?
        let h: String?
        let o: Int?
        let e: Int?
        /// On a page record, marks the book's generated glossary.
        let d: Bool?
    }

    private struct IndexLink: Decodable {
        let t: String
        let f: String?
        let s: String?
        let x: String?
    }

    private init(entries: [Entry]) throws {
        var headingsByPage: [Int: [Entry]] = [:]
        for entry in entries {
            if let page = entry.i, entries.indices.contains(page), entry.h?.isEmpty == false {
                headingsByPage[page, default: []].append(entry)
            }
        }
        var sections: [Section] = [], texts: [String] = [], ids: [String: Int] = [:]
        func add(_ chapter: String, _ chapterTitle: String, _ anchor: String?, _ title: String, _ text: String) {
            let key = Self.id(chapter, anchor)
            guard ids[key] == nil else { return }
            ids[key] = sections.count
            sections.append(Section(id: key, chapter: chapter, chapterTitle: chapterTitle, anchor: anchor,
                                    title: title.trimmingCharacters(in: .whitespacesAndNewlines), order: sections.count))
            texts.append(text)
        }
        for (number, entry) in entries.enumerated() {
            if number.isMultiple(of: 128) { try Task.checkCancellation() }
            // The generated glossary lists terms; it has no sections of its own to relate.
            guard let chapter = entry.f, !chapter.isEmpty, entry.d != true, chapter != "glossary.html" else { continue }
            let text = (entry.x ?? "") as NSString
            let headings = (headingsByPage[number] ?? []).compactMap { heading -> (Int, Entry)? in
                let start = heading.o ?? 0
                guard let end = heading.e, end > start, start >= 0, end <= text.length else { return nil }
                return (start, heading)
            }.sorted { $0.0 < $1.0 }
            let firstStart = headings.first?.0 ?? text.length
            add(chapter, entry.t, nil, entry.t, Self.slice(text, 0, firstStart))
            for (offset, (start, heading)) in headings.enumerated() {
                let end = offset + 1 < headings.count ? headings[offset + 1].0 : text.length
                add(chapter, entry.t, heading.h, heading.t, Self.slice(text, start, end))
            }
            // A heading the index couldn't place in the text is still a place to go.
            for heading in headingsByPage[number] ?? [] where ids[Self.id(chapter, heading.h)] == nil {
                add(chapter, entry.t, heading.h, heading.t, "")
            }
        }

        var links: [Link] = [], seenLinks = Set<String>()
        for entry in entries {
            guard let chapter = entry.f, let pageLinks = entry.l else { continue }
            for link in pageLinks {
                guard let from = ids[Self.id(chapter, link.s)] ?? ids[Self.id(chapter, nil)],
                      let to = link.f.flatMap({ ids[Self.id(link.t, $0)] }) ?? ids[Self.id(link.t, nil)],
                      from != to, seenLinks.insert("\(from)>\(to)").inserted else { continue }
                links.append(Link(from: from, to: to, context: (link.x ?? "").trimmingCharacters(in: .whitespacesAndNewlines)))
            }
        }

        self.sections = sections
        self.texts = texts
        self.ids = ids
        self.links = links
        self.terms = Self.terms(for: sections)
        try Task.checkCancellation()
        (self.vectors, self.postings, self.words) = try Self.weights(sections: sections, texts: texts)
    }

    private static func slice(_ text: NSString, _ start: Int, _ end: Int) -> String {
        guard end > start else { return "" }
        let range = text.rangeOfComposedCharacterSequences(for: NSRange(location: start, length: end - start))
        return text.substring(with: range)
    }

    /// The names a section can be mentioned by: chapter titles and section
    /// titles that name one place in the book and say something on their own.
    private static func terms(for sections: [Section]) -> [Term] {
        var places: [String: (title: String, targets: [Int])] = [:]
        for section in sections {
            let title = section.anchor == nil ? section.chapterTitle : section.title
            let key = title.lowercased().trimmingCharacters(in: .whitespacesAndNewlines)
            guard isNameable(key) else { continue }
            places[key, default: (title, [])].targets.append(section.order)
        }
        var terms: [Term] = []
        for (key, place) in places {
            let chapters = Set(place.targets.map { sections[$0].chapter })
            guard chapters.count == 1, let first = place.targets.first else { continue }
            // A chapter's opening heading repeats its title: point at the chapter.
            let target = place.targets.first { sections[$0].anchor == nil } ?? first
            terms.append(Term(title: place.title, key: key, target: target))
        }
        return terms.sorted { $0.key.count == $1.key.count ? $0.key < $1.key : $0.key.count > $1.key.count }
    }

    /// Whether a title is specific enough that finding it in prose means the
    /// writer is naming that place. One common word ("Building", "主题") or a
    /// setting's name (`style`) is not: it turns up everywhere.
    private static func isNameable(_ key: String) -> Bool {
        guard key.count <= 40, !genericTitles.contains(key), key.contains(where: \.isLetter),
              !key.contains(where: { "_./=:`<>{}()[]".contains($0) }) else { return false }
        let ideographs = key.unicodeScalars.filter { $0.properties.isIdeographic }.count
        if ideographs > 0 { return ideographs >= 3 || (ideographs >= 2 && key.contains(where: \.isASCII)) }
        let words = key.split(whereSeparator: { $0.isWhitespace || $0 == "-" })
        return words.count >= 2 && key.count >= 6
    }

    private static let genericTitles: Set<String> = [
        "introduction", "overview", "summary", "example", "examples", "conclusion", "next steps", "see also",
        "references", "notes", "faq", "usage", "background", "prerequisites", "contents", "appendix", "index",
        "readme", "getting started", "options", "details", "description", "syntax", "configuration",
        "概述", "简介", "小结", "总结", "示例", "例子", "前言", "引言", "参考", "参考资料", "注意", "说明", "附录",
        "目录", "用法", "背景", "示例代码", "练习", "思考题", "本章小结", "延伸阅读", "注意事项", "常见问题",
        "complete example", "full example", "basic usage", "advanced usage", "default values", "defaults",
        "默认值", "默认设置", "完整示例", "完整例子", "基本用法", "高级用法", "配置示例", "示例配置", "常用命令",
    ]

    /// A short weighted list of each section's most telling words, and the
    /// sections that contain each word, for finding sections that overlap.
    private static func weights(sections: [Section], texts: [String]) throws
        -> ([[(term: Int, weight: Double)]], [[(section: Int, weight: Double)]], [String]) {
        var vocabulary: [String: Int] = [:], words: [String] = []
        var counts: [[Int: Int]] = []
        var frequency: [Int] = []
        counts.reserveCapacity(sections.count)
        for (index, section) in sections.enumerated() {
            if index.isMultiple(of: 64) { try Task.checkCancellation() }
            var tally: [Int: Int] = [:]
            let title = section.anchor == nil ? section.chapterTitle : section.title
            for (word, weight) in BookPassageIndex.terms(title).map({ ($0, 2) }) + BookPassageIndex.terms(texts[index]).map({ ($0, 1) }) {
                let id: Int
                if let known = vocabulary[word] {
                    id = known
                } else {
                    id = words.count
                    vocabulary[word] = id
                    words.append(word)
                    frequency.append(0)
                }
                if tally[id] == nil { frequency[id] += 1 }
                tally[id, default: 0] += weight
            }
            counts.append(tally)
        }
        let total = Double(max(sections.count, 1))
        var vectors: [[(term: Int, weight: Double)]] = []
        var postings = Array(repeating: [(section: Int, weight: Double)](), count: words.count)
        for (index, tally) in counts.enumerated() {
            var vector = tally.compactMap { term, count -> (term: Int, weight: Double)? in
                let sections = frequency[term]
                // Words in one section can't connect it to another, and words
                // in most sections don't tell them apart.
                guard sections > 1, Double(sections) <= total * 0.4 else { return nil }
                return (term, (1 + log(Double(count))) * log(total / Double(sections)))
            }
            vector.sort { $0.weight > $1.weight }
            vector = Array(vector.prefix(48))
            let length = sqrt(vector.reduce(0) { $0 + $1.weight * $1.weight })
            if length > 0 { vector = vector.map { ($0.term, $0.weight / length) } }
            for (term, weight) in vector { postings[term].append((index, weight)) }
            vectors.append(vector)
        }
        return (vectors, postings, words)
    }
}
