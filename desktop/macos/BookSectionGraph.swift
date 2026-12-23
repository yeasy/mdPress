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

    let sections: Sections
    let revision = UUID()
    private let stored: Stored

    // MARK: - Questions

    func section(for position: ReadingPosition) -> Section? {
        if let anchor = position.anchor, let index = stored.place(of: Self.id(position.chapter, anchor)) { return sections[index] }
        return stored.place(of: Self.id(position.chapter, nil)).map { sections[$0] }
    }

    func relations(for section: Section) -> Relations {
        guard let index = stored.place(of: section.id) else {
            return Relations(section: section, incoming: [], incomingToChapter: [], outgoing: [], mentions: [], related: [])
        }
        var incoming: [Reference] = [], toChapter: [Reference] = [], outgoing: [Reference] = []
        var seenIn = Set<Int>(), seenOut = Set<Int>()
        let chapter = stored.chapter(of: index)
        for link in 0..<stored.contexts.count {
            let from = Int(stored.links[link * 2]), to = Int(stored.links[link * 2 + 1])
            if to == index, seenIn.insert(from).inserted {
                incoming.append(Reference(section: sections[from], context: stored.contexts[link]))
            } else if section.anchor != nil, stored.chapter(of: to) == chapter, !stored.hasAnchor(to),
                      stored.chapter(of: from) != chapter, seenIn.insert(from).inserted {
                toChapter.append(Reference(section: sections[from], context: stored.contexts[link]))
            }
            if from == index, seenOut.insert(to).inserted {
                outgoing.append(Reference(section: sections[to], context: stored.contexts[link]))
            }
        }
        let linkedChapters = Set(seenOut.map(stored.chapter(of:)))
        let mentions = mentions(in: index, skipping: linkedChapters)
        let shown = seenIn.union(seenOut)
        return Relations(section: section, incoming: incoming, incomingToChapter: Array(toChapter.prefix(8)),
                         outgoing: outgoing, mentions: mentions, related: related(to: index, excluding: shown))
    }

    /// The names prose may give a section, longest first, and the section each names.
    var mentionTargets: [(key: String, title: String, section: Section)] {
        stored.termKeys.indices.map { (stored.termKeys[$0], stored.termTitles[$0], sections[Int(stored.termTargets[$0])]) }
    }

    private func mentions(in index: Int, skipping linkedChapters: Set<UInt32>) -> [Mention] {
        let original = stored.texts[index]
        guard !original.isEmpty else { return [] }
        let text = original.lowercased()
        let chapter = stored.chapter(of: index)
        var found: [Mention] = []
        var matchedKeys: [String] = []
        var targets = Set<Int>()
        for term in stored.termKeys.indices {
            let target = Int(stored.termTargets[term]), itsChapter = stored.chapter(of: target)
            guard itsChapter != chapter, !linkedChapters.contains(itsChapter), !targets.contains(target) else { continue }
            let key = stored.termKeys[term]
            guard !matchedKeys.contains(where: { $0.contains(key) }), BookKnowledgeMap.containsTerm(key, in: text) else { continue }
            targets.insert(target)
            matchedKeys.append(key)
            found.append(Mention(term: stored.termTitles[term], target: sections[target], excerpt: Self.excerpt(around: key, in: original)))
            if found.count == 12 { break }
        }
        return found
    }

    private func related(to index: Int, excluding shown: Set<Int>) -> [Related] {
        var scores: [Int: Double] = [:]
        for (term, weight) in stored.vector(of: index) {
            for entry in stored.list(of: term) where Int(stored.listSections[entry]) != index {
                scores[Int(stored.listSections[entry]), default: 0] += weight * stored.listWeights[entry]
            }
        }
        let chapter = stored.chapter(of: index)
        // At most two matches from a chapter, so the list spans the book.
        var perChapter: [UInt32: Int] = [:]
        let best = scores.filter { $0.value >= Self.relatedThreshold && stored.chapter(of: $0.key) != chapter && !shown.contains($0.key) }
            .sorted { $0.value == $1.value ? $0.key < $1.key : $0.value > $1.value }
            .filter { match in
                perChapter[stored.chapter(of: match.key), default: 0] += 1
                return perChapter[stored.chapter(of: match.key)]! <= 2
            }
            .prefix(5)
        let own = Dictionary(uniqueKeysWithValues: stored.vector(of: index))
        let mine = stored.texts[index].lowercased()
        return best.map { other, score in
            Related(section: sections[other], shared: sharedNames(mine, stored.texts[other].lowercased(), own: own, other: other),
                    score: score)
        }
    }

    /// What two sections have in common, in words a reader recognizes: the
    /// pages and sections both name, or else the words that weigh most in both.
    private func sharedNames(_ first: String, _ second: String, own: [Int: Double], other: Int) -> [String] {
        var names: [String] = []
        for (term, key) in stored.termKeys.enumerated() where names.count < 3 {
            guard !names.contains(where: { $0.lowercased().contains(key) }),
                  BookKnowledgeMap.containsTerm(key, in: first), BookKnowledgeMap.containsTerm(key, in: second)
            else { continue }
            names.append(stored.termTitles[term])
        }
        if !names.isEmpty { return names }
        var both: [(term: Int, weight: Double)] = []
        for (term, weight) in stored.vector(of: other) {
            if let mine = own[term] { both.append((term, mine * weight)) }
        }
        both.sort { $0.weight == $1.weight ? $0.term < $1.term : $0.weight > $1.weight }
        let common = both.map { stored.words[$0.term] }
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

    /// Reads search-index.json in a built book, or the index an earlier
    /// opening of the same pages left beside them. The words of sections that
    /// `previous` also has are taken over from it.
    static func build(in directory: URL, reusing previous: BookSectionGraph? = nil) throws -> BookSectionGraph {
        let source = try BookIndexSource(in: directory)
        let url = BookIndexFile.url(.graph, for: directory)
        if let url, let file = BookIndexFile.open(url, kind: .graph, source: source.digest) {
            return BookSectionGraph(Stored(file))
        }
        let writer = try writer(for: source.entries(), reusing: previous?.stored)
        return BookSectionGraph(Stored(writer.finish(.graph, source: source.digest, at: url)))
    }

    private init(_ stored: Stored) {
        self.stored = stored
        sections = Sections(stored: stored)
    }

    private static func writer(for entries: [BookIndexSource.Entry], reusing old: Stored?) throws -> BookIndexFile.Writer {
        var headingsByPage: [Int: [BookIndexSource.Entry]] = [:]
        for entry in entries {
            if let page = entry.i, entries.indices.contains(page), entry.h?.isEmpty == false {
                headingsByPage[page, default: []].append(entry)
            }
        }
        var sections: [Section] = [], texts: [String] = [], ids: [String: Int] = [:]
        var chapters: [UInt32] = [], chapterNumbers: [String: UInt32] = [:]
        func add(_ chapter: String, _ chapterTitle: String, _ anchor: String?, _ title: String, _ text: String) {
            let key = Self.id(chapter, anchor)
            guard ids[key] == nil else { return }
            ids[key] = sections.count
            sections.append(Section(id: key, chapter: chapter, chapterTitle: chapterTitle, anchor: anchor,
                                    title: title.trimmingCharacters(in: .whitespacesAndNewlines), order: sections.count))
            texts.append(text)
            chapters.append(chapterNumbers[chapter, default: UInt32(chapterNumbers.count)])
            chapterNumbers[chapter] = chapters.last
        }
        for (number, entry) in entries.enumerated() {
            if number.isMultiple(of: 128) { try Task.checkCancellation() }
            // The generated glossary lists terms; it has no sections of its own to relate.
            guard let chapter = entry.f, !chapter.isEmpty, entry.d != true, chapter != "glossary.html" else { continue }
            let text = (entry.x ?? "") as NSString
            let headings = (headingsByPage[number] ?? []).compactMap { heading -> (Int, BookIndexSource.Entry)? in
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

        var links: [UInt32] = [], contexts: [String] = [], seenLinks = Set<Int>()
        for entry in entries {
            guard let chapter = entry.f, let pageLinks = entry.l else { continue }
            for link in pageLinks {
                guard let from = ids[Self.id(chapter, link.s)] ?? ids[Self.id(chapter, nil)],
                      let to = link.f.flatMap({ ids[Self.id(link.t, $0)] }) ?? ids[Self.id(link.t, nil)],
                      from != to, seenLinks.insert(from * sections.count + to).inserted else { continue }
                links += [UInt32(from), UInt32(to)]
                contexts.append((link.x ?? "").trimmingCharacters(in: .whitespacesAndNewlines))
            }
        }

        let terms = Self.terms(for: sections)
        try Task.checkCancellation()
        let order = sections.indices.sorted { sections[$0].id.utf8.lexicographicallyPrecedes(sections[$1].id.utf8) }
        var writer = BookIndexFile.Writer()
        writer.add(sections.flatMap { [$0.chapter, $0.chapterTitle, $0.anchor ?? "", $0.title] })
        writer.add(zip(chapters, sections).flatMap { [$0, $1.anchor == nil ? 0 : 1] })
        writer.add(order.map { sections[$0].id })
        writer.add(order.map(UInt32.init))
        writer.add(texts)
        writer.add(links)
        writer.add(contexts)
        writer.add(terms.map(\.key))
        writer.add(terms.map(\.title))
        writer.add(terms.map { UInt32($0.target) })
        try Self.addWeights(sections: sections, texts: texts, reusing: old, to: &writer)
        return writer
    }

    private struct Term {
        let title: String
        let key: String
        let target: Int
    }

    /// The sections in reading order, each made when it is asked for.
    struct Sections: RandomAccessCollection, Sendable {
        fileprivate let stored: Stored
        var startIndex: Int { 0 }
        var endIndex: Int { stored.texts.count }

        subscript(index: Int) -> Section {
            let chapter = stored.names[index * 4], anchor = stored.hasAnchor(index) ? stored.names[index * 4 + 2] : nil
            return Section(id: BookSectionGraph.id(chapter, anchor), chapter: chapter, chapterTitle: stored.names[index * 4 + 1],
                           anchor: anchor, title: stored.names[index * 4 + 3], order: index)
        }
    }

    /// The graph as it is kept in a file.
    fileprivate struct Stored: Sendable {
        /// Four a section: chapter, chapter title, anchor and title.
        let names: BookIndexFile.Strings
        /// Two a section: the number of its chapter, and whether it has an anchor.
        private let chapters: BookIndexFile.Numbers<UInt32>
        private let ids: BookIndexFile.Strings
        private let idPlaces: BookIndexFile.Numbers<UInt32>
        let texts: BookIndexFile.Strings
        /// Two a link: the sections it goes from and to.
        let links: BookIndexFile.Numbers<UInt32>
        let contexts: BookIndexFile.Strings
        let termKeys: BookIndexFile.Strings
        let termTitles: BookIndexFile.Strings
        let termTargets: BookIndexFile.Numbers<UInt32>
        let words: BookIndexFile.Strings
        let fingerprints: BookIndexFile.Numbers<UInt32>
        /// Every word of each section with its count, to take over when the book changes.
        let tallyStarts: BookIndexFile.Numbers<UInt32>
        let tallyWords: BookIndexFile.Numbers<UInt32>
        let tallyCounts: BookIndexFile.Numbers<UInt32>
        private let vectorStarts: BookIndexFile.Numbers<UInt32>
        private let vectorTerms: BookIndexFile.Numbers<UInt32>
        private let vectorWeights: BookIndexFile.Numbers<Double>
        private let listStarts: BookIndexFile.Numbers<UInt32>
        let listSections: BookIndexFile.Numbers<UInt32>
        let listWeights: BookIndexFile.Numbers<Double>

        init(_ file: BookIndexFile) {
            var reader = file.reader
            names = reader.strings()
            chapters = reader.numbers()
            ids = reader.strings()
            idPlaces = reader.numbers()
            texts = reader.strings()
            links = reader.numbers()
            contexts = reader.strings()
            termKeys = reader.strings()
            termTitles = reader.strings()
            termTargets = reader.numbers()
            words = reader.strings()
            fingerprints = reader.numbers()
            tallyStarts = reader.numbers()
            tallyWords = reader.numbers()
            tallyCounts = reader.numbers()
            vectorStarts = reader.numbers()
            vectorTerms = reader.numbers()
            vectorWeights = reader.fractions()
            listStarts = reader.numbers()
            listSections = reader.numbers()
            listWeights = reader.fractions()
        }

        func place(of id: String) -> Int? { ids.firstIndex(ofSorted: id).map { Int(idPlaces[$0]) } }
        func chapter(of section: Int) -> UInt32 { chapters[section * 2] }
        func hasAnchor(_ section: Int) -> Bool { chapters[section * 2 + 1] == 1 }
        func vector(of section: Int) -> [(Int, Double)] {
            (Int(vectorStarts[section])..<Int(vectorStarts[section + 1])).map { (Int(vectorTerms[$0]), vectorWeights[$0]) }
        }
        func list(of term: Int) -> Range<Int> { Int(listStarts[term])..<Int(listStarts[term + 1]) }
    }

    private static func slice(_ text: NSString, _ start: Int, _ end: Int) -> String {
        guard end > start else { return "" }
        return autoreleasepool {
            text.substring(with: text.rangeOfComposedCharacterSequences(for: NSRange(location: start, length: end - start)))
        }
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
    private static func addWeights(sections: [Section], texts: [String], reusing old: Stored?,
                                   to writer: inout BookIndexFile.Writer) throws {
        var vocabulary = BookIndexVocabulary(known: old?.words)
        let oldSections = old.map { BookIndexFingerprint.places(in: $0.fingerprints) } ?? [:]
        var tally = BookIndexTally()
        var fingerprints: [UInt32] = []
        for (index, section) in sections.enumerated() {
            if index.isMultiple(of: 64) { try Task.checkCancellation() }
            let title = section.anchor == nil ? section.chapterTitle : section.title
            let fingerprint = BookIndexFingerprint(title, texts[index])
            fingerprints += fingerprint.numbers
            if let old, let same = oldSections[fingerprint] {
                tally.add((Int(old.tallyStarts[same])..<Int(old.tallyStarts[same + 1])).lazy
                    .map { (word: old.tallyWords[$0], count: old.tallyCounts[$0]) })
                continue
            }
            var counts: [UInt32: UInt32] = [:]
            autoreleasepool {
                for word in BookPassageIndex.terms(title) { counts[vocabulary.number(of: word), default: 0] += 2 }
                for word in BookPassageIndex.terms(texts[index]) { counts[vocabulary.number(of: word), default: 0] += 1 }
            }
            tally.add(counts.lazy.map { (word: $0.key, count: $0.value) })
        }
        var frequency = [Int](repeating: 0, count: vocabulary.count)
        for word in tally.words { frequency[Int(word)] += 1 }
        let (words, places) = vocabulary.sorted(using: frequency.map { $0 > 0 })

        let total = Double(max(sections.count, 1))
        var vectors = BookIndexTally()
        var weights: [Double] = []
        var starts = [UInt32](repeating: 0, count: words.count + 1)
        for section in 0..<tally.rowCount {
            var vector = tally.row(section).compactMap { entry -> (term: UInt32, weight: Double)? in
                let term = Int(tally.words[entry]), sections = frequency[term]
                // Words in one section can't connect it to another, and words
                // in most sections don't tell them apart.
                guard sections > 1, Double(sections) <= total * 0.4 else { return nil }
                return (places[term], (1 + log(Double(tally.counts[entry]))) * log(total / Double(sections)))
            }
            vector.sort { $0.weight == $1.weight ? $0.term < $1.term : $0.weight > $1.weight }
            vector = Array(vector.prefix(48))
            let length = sqrt(vector.reduce(0) { $0 + $1.weight * $1.weight })
            if length > 0 { vector = vector.map { ($0.term, $0.weight / length) } }
            vectors.add(vector.lazy.map { (word: $0.term, count: 0) })
            weights += vector.map(\.weight)
            for (term, _) in vector { starts[Int(term) + 1] += 1 }
        }
        for index in starts.indices.dropFirst() { starts[index] += starts[index - 1] }
        var next = starts
        var listSections = [UInt32](repeating: 0, count: weights.count)
        var listWeights = [Double](repeating: 0, count: weights.count)
        for section in 0..<vectors.rowCount {
            for entry in vectors.row(section) {
                let term = Int(vectors.words[entry])
                listSections[Int(next[term])] = UInt32(section)
                listWeights[Int(next[term])] = weights[entry]
                next[term] += 1
            }
        }
        writer.add(words)
        writer.add(fingerprints)
        tally = tally.sorted(by: places)
        writer.add(tally.starts)
        writer.add(tally.words)
        writer.add(tally.counts)
        writer.add(vectors.starts)
        writer.add(vectors.words)
        writer.add(weights)
        writer.add(starts)
        writer.add(listSections)
        writer.add(listWeights)
    }
}
