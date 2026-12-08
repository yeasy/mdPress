import Foundation
import NaturalLanguage

/// The book's text split into passages that questions are answered from,
/// with a ranked search over them. It reads the search index that the
/// reader's site build writes, so it covers exactly what the reader shows,
/// and each passage keeps the chapter and heading it can be opened at.
///
/// Ranking is BM25 over words, and over pairs of characters in Chinese and
/// Japanese, which need no word segmentation and match however a phrase is
/// split. Everything stays on this Mac.
struct BookPassageIndex: Sendable {
    /// One of several books searched together.
    struct Book: Hashable, Sendable {
        /// The tab the book is open in.
        let id: UUID
        let title: String
        /// The book's own file or folder, as the tab may open another book later.
        var identity: String? = nil
    }

    struct Passage: Identifiable, Hashable, Sendable {
        let id: Int
        let chapter: String
        let chapterTitle: String
        let anchor: String?
        let heading: String?
        let text: String
        /// The book it is from, when several books are searched together.
        var book: Book? = nil
        /// 1-based page number when the passage comes from a paginated document such as a PDF.
        var page: Int? = nil
        /// Stable source identifier when the passage comes from a folder knowledge base.
        var sourceID: String? = nil

        /// Where the passage is, such as "Installation › Homebrew", after
        /// the book's title when several books are searched together.
        var location: String {
            var parts = [chapterTitle]
            if let page, page > 0 {
                parts.append(words("p. \(page)", "第 \(page) 页"))
            } else if let heading, !heading.isEmpty, heading != chapterTitle {
                parts.append(heading)
            }
            if let book { parts.insert(book.title, at: 0) }
            return parts.joined(separator: " › ")
        }

        /// The section it belongs to, which several books can share a name for.
        var section: String {
            if let page, page > 0 { return "\(book?.id.uuidString ?? "")/\(chapter)#page=\(page)" }
            return "\(book?.id.uuidString ?? "")/\(chapter)#\(anchor ?? "")"
        }
    }

    struct Match: Sendable {
        let passage: Passage
        /// The sentence that best matches the query, to scroll to when opened.
        let quote: String
    }

    let passages: [Passage]
    /// The main language, such as "zh-Hans".
    let language: String?
    /// Every book's main language, most passages first.
    let languages: [String]
    private let postings: [String: [(passage: Int, count: Int)]]
    private let lengths: [Int]
    private let averageLength: Double

    static let passageLength = 900
    private static let sizeLimit = 24 * 1024 * 1024

    /// Reads search-index.json in a built book.
    static func build(in directory: URL) throws -> BookPassageIndex {
        let url = directory.appendingPathComponent("search-index.json")
        let size = try url.resourceValues(forKeys: [.fileSizeKey]).fileSize ?? 0
        guard size <= sizeLimit else { throw CocoaError(.fileReadTooLarge) }
        let entries = try JSONDecoder().decode([Entry].self, from: Data(contentsOf: url, options: .mappedIfSafe))
        return try BookPassageIndex(passages: passages(from: entries))
    }

    init(passages: [Passage]) throws {
        self.passages = passages
        var postings: [String: [(passage: Int, count: Int)]] = [:]
        var lengths: [Int] = []
        for passage in passages {
            if passage.id.isMultiple(of: 256) { try Task.checkCancellation() }
            // A heading names what its section is about, so its words count twice.
            let words = Self.terms(passage.text) + Self.terms(passage.heading ?? passage.chapterTitle)
            lengths.append(words.count)
            var counts: [String: Int] = [:]
            for word in words { counts[word, default: 0] += 1 }
            for (word, count) in counts { postings[word, default: []].append((passage.id, count)) }
        }
        self.postings = postings
        self.lengths = lengths
        averageLength = lengths.isEmpty ? 1 : Double(lengths.reduce(0, +)) / Double(lengths.count)
        // Enough text to tell the language; counting UTF-16 units keeps this quick on large books.
        var sample = ""
        for passage in passages {
            sample += passage.text + "\n"
            if sample.utf16.count >= 20_000 { break }
        }
        language = TextLanguage.dominant(in: sample)
        languages = language.map { [$0] } ?? []
    }

    /// Several books' passages searched as one, so words rare across all of
    /// them rank highest wherever they appear.
    init(merging parts: [(book: Book, index: BookPassageIndex)]) {
        var passages: [Passage] = []
        var postings: [String: [(passage: Int, count: Int)]] = [:]
        var lengths: [Int] = []
        var weights: [String: Int] = [:]
        for (book, index) in parts {
            let offset = passages.count
            passages += index.passages.map {
                Passage(id: $0.id + offset, chapter: $0.chapter, chapterTitle: $0.chapterTitle, anchor: $0.anchor,
                        heading: $0.heading, text: $0.text, book: book)
            }
            for (word, list) in index.postings {
                postings[word, default: []] += list.map { (passage: $0.passage + offset, count: $0.count) }
            }
            lengths += index.lengths
            if let language = index.language { weights[language, default: 0] += index.passages.count }
        }
        self.passages = passages
        self.postings = postings
        self.lengths = lengths
        averageLength = lengths.isEmpty ? 1 : Double(lengths.reduce(0, +)) / Double(lengths.count)
        languages = weights.sorted { $0.value > $1.value || ($0.value == $1.value && $0.key < $1.key) }.map(\.key)
        language = languages.first
    }

    /// The passages that best match a query, most relevant first, at most
    /// two from any one section so an answer can draw on several places.
    func search(_ query: String, limit: Int = 8) -> [Match] {
        let words = Array(Set(Self.queryTerms(query)).subtracting(Self.stopWords))
        guard !words.isEmpty, !passages.isEmpty else { return [] }
        let count = Double(passages.count)
        var scores: [Int: Double] = [:]
        for word in words {
            guard let list = postings[word] else { continue }
            let rarity = log(1 + (count - Double(list.count) + 0.5) / (Double(list.count) + 0.5))
            for (passage, occurrences) in list {
                let frequency = Double(occurrences)
                let norm = 1.2 * (0.25 + 0.75 * Double(lengths[passage]) / averageLength)
                scores[passage, default: 0] += rarity * frequency * 2.2 / (frequency + norm)
            }
        }
        guard let best = scores.values.max(), best > 0 else { return [] }
        // Passages far below the best one rarely help and cost the reader's attention.
        var candidates: [Passage] = []
        var perSection: [String: Int] = [:]
        for (id, score) in scores.sorted(by: { $0.value > $1.value || ($0.value == $1.value && $0.key < $1.key) })
        where score >= best * 0.3 {
            let passage = passages[id]
            guard perSection[passage.section, default: 0] < 2 else { continue }
            perSection[passage.section, default: 0] += 1
            candidates.append(passage)
        }
        // Among several books, one long book shouldn't crowd out the others
        // that also answer: each first gets an even share, then the best of
        // the rest fill the places left.
        let books = Set(candidates.map(\.book))
        let share = books.count > 1 ? (limit + books.count - 1) / books.count : limit
        var chosen: [Passage] = []
        var perBook: [BookPassageIndex.Book?: Int] = [:]
        for passage in candidates where chosen.count < limit && perBook[passage.book, default: 0] < share {
            perBook[passage.book, default: 0] += 1
            chosen.append(passage)
        }
        for passage in candidates where chosen.count < limit && !chosen.contains(passage) {
            chosen.append(passage)
        }
        let order = Dictionary(uniqueKeysWithValues: candidates.enumerated().map { ($0.element.id, $0.offset) })
        return chosen.sorted { order[$0.id, default: 0] < order[$1.id, default: 0] }
            .map { Match(passage: $0, quote: Self.quote(in: $0.text, for: Set(words))) }
    }

    /// The share of the query's words that the matched passages contain.
    /// A low share means the book likely words things differently.
    func coverage(of query: String, in matches: [Match]) -> Double {
        let words = Set(Self.queryTerms(query)).subtracting(Self.stopWords)
        guard !words.isEmpty else { return 0 }
        let found = Set(matches.map(\.passage.id))
        let covered = words.filter { word in postings[word]?.contains { found.contains($0.passage) } == true }
        return Double(covered.count) / Double(words.count)
    }

    /// A chapter's passages in reading order, spread evenly across it when
    /// the whole chapter is longer than the budget.
    func passages(inChapter chapter: String, budget: Int) -> [Match] {
        let all = passages.filter { $0.chapter == chapter }
        let total = all.reduce(0) { $0 + $1.text.count }
        let chosen: [Passage]
        if total <= budget {
            chosen = all
        } else {
            let keep = max(1, budget / Self.passageLength)
            let step = Double(all.count) / Double(keep)
            chosen = (0..<min(keep, all.count)).map { all[Int(Double($0) * step)] }
        }
        return chosen.map { Match(passage: $0, quote: Self.quote(in: $0.text, for: [])) }
    }

    /// A passage as a search result, scrolled to its first sentence.
    func match(for passage: Passage) -> Match {
        Match(passage: passage, quote: Self.quote(in: passage.text, for: []))
    }

    func title(ofChapter chapter: String) -> String? {
        passages.first { $0.chapter == chapter }?.chapterTitle
    }

    // MARK: - Passages

    private struct Entry: Decodable {
        let t: String
        let f: String?
        let x: String?
        let i: Int?
        let h: String?
        let o: Int?
        /// Where the heading's title ends; absent when the build could not find it in the page.
        let e: Int?
    }

    /// Splits each page at its headings, and long sections at sentences.
    /// Offsets in the index count UTF-16 units, so slicing keeps that unit.
    private static func passages(from entries: [Entry]) throws -> [Passage] {
        var headings: [Int: [(start: Int, title: String, anchor: String)]] = [:]
        for entry in entries {
            // A heading the build could not place would otherwise claim the start of its page.
            guard let page = entry.i, let anchor = entry.h, !anchor.isEmpty, entry.e != nil else { continue }
            headings[page, default: []].append((entry.o ?? 0, entry.t, anchor))
        }
        var passages: [Passage] = []
        for (number, entry) in entries.enumerated() {
            guard let chapter = entry.f, !chapter.isEmpty, let body = entry.x, !body.isEmpty else { continue }
            try Task.checkCancellation()
            let text = body as NSString
            let starts = (headings[number] ?? []).filter { $0.start >= 0 && $0.start < text.length }.sorted { $0.start < $1.start }
            var sections: [(range: NSRange, title: String?, anchor: String?)] = []
            var previous = 0
            var current: (title: String?, anchor: String?) = (nil, nil)
            for start in starts where start.start >= previous {
                if start.start > previous {
                    sections.append((NSRange(location: previous, length: start.start - previous), current.title, current.anchor))
                }
                previous = start.start
                current = (start.title, start.anchor)
            }
            sections.append((NSRange(location: previous, length: text.length - previous), current.title, current.anchor))
            for section in sections {
                let whole = text.rangeOfComposedCharacterSequences(for: section.range)
                for piece in chunks(text.substring(with: whole)) {
                    passages.append(Passage(id: passages.count, chapter: chapter, chapterTitle: entry.t,
                                            anchor: section.anchor, heading: section.title, text: piece))
                }
            }
        }
        return passages
    }

    /// Cuts a section into passages of about passageLength characters, at
    /// sentence ends where it can.
    static func chunks(_ section: String) -> [String] {
        let text = section.trimmingCharacters(in: .whitespacesAndNewlines)
        guard text.count > passageLength else { return text.count >= 2 ? [text] : [] }
        var pieces: [String] = []
        var current = ""
        for sentence in sentences(text) {
            if !current.isEmpty, current.count + sentence.count > passageLength {
                pieces.append(current.trimmingCharacters(in: .whitespaces))
                current = ""
            }
            if sentence.count > passageLength * 2 {
                // A run without sentence ends, such as a long list flattened into text.
                var rest = Substring(sentence)
                while !rest.isEmpty {
                    let piece = rest.prefix(passageLength)
                    pieces.append(String(piece).trimmingCharacters(in: .whitespaces))
                    rest = rest.dropFirst(piece.count)
                }
                continue
            }
            current += sentence
        }
        if !current.trimmingCharacters(in: .whitespaces).isEmpty {
            // A short tail reads better with the passage before it.
            if current.count < passageLength / 4, let last = pieces.popLast() {
                pieces.append(last + " " + current.trimmingCharacters(in: .whitespaces))
            } else {
                pieces.append(current.trimmingCharacters(in: .whitespaces))
            }
        }
        return pieces.filter { !$0.isEmpty }
    }

    /// Sentences, each keeping its ending punctuation and following space.
    static func sentences(_ text: String) -> [String] {
        var result: [String] = []
        var current = ""
        var ended = false
        for character in text {
            if ended, !".!?。！？…\"”’)）".contains(character) {
                if character.isWhitespace {
                    current.append(character)
                    continue
                }
                result.append(current)
                current = ""
                ended = false
            }
            current.append(character)
            if "。！？".contains(character) || ("!?".contains(character)) { ended = true }
            if character == ".", let previous = current.dropLast().last, previous.isLetter || previous.isNumber {
                ended = true
            }
        }
        if !current.isEmpty { result.append(current) }
        return result
    }

    /// The opening of the sentence sharing the most words with the query:
    /// short enough to sit in one paragraph of the page, which is where the
    /// reader can find it again.
    static func quote(in text: String, for words: Set<String>) -> String {
        let candidates = sentences(text).map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }.filter { $0.count >= 12 }
        let best = candidates.max { first, second in
            Set(terms(first)).intersection(words).count < Set(terms(second)).intersection(words).count
        } ?? candidates.first ?? text
        return String(best.prefix(48)).trimmingCharacters(in: .whitespaces)
    }

    // MARK: - Words

    /// Lowercased words, with a light plural folding for English, and
    /// overlapping character pairs for Chinese and Japanese.
    static func terms(_ text: String) -> [String] {
        var result: [String] = []
        var word = ""
        var ideographs: [Character] = []
        func endWord() {
            if word.count >= 2 || word.first?.isNumber == true { result.append(folded(word)) }
            word = ""
        }
        func endIdeographs() {
            if ideographs.count == 1 {
                result.append(String(ideographs))
            } else if ideographs.count > 1 {
                for index in 0..<(ideographs.count - 1) { result.append(String(ideographs[index...index + 1])) }
            }
            ideographs = []
        }
        for character in text.lowercased() {
            if isIdeographic(character) {
                endWord()
                ideographs.append(character)
            } else if character.isLetter || character.isNumber {
                endIdeographs()
                word.append(character)
            } else {
                endWord()
                endIdeographs()
            }
        }
        endWord()
        endIdeographs()
        return result
    }

    /// A question's words. Passages are indexed by every pair of adjacent
    /// characters, but in a question a pair that crosses a word boundary,
    /// such as 书导 in 把书导出, would match unrelated rare text, so the
    /// question is first split into words and paired within each word.
    static func queryTerms(_ text: String) -> [String] {
        guard text.contains(where: isIdeographic) else { return terms(text) }
        let tokenizer = NLTokenizer(unit: .word)
        tokenizer.string = text
        var result: [String] = []
        tokenizer.enumerateTokens(in: text.startIndex..<text.endIndex) { range, _ in
            let token = String(text[range])
            if token.contains(where: isIdeographic) {
                let pairs = terms(token)
                // A one-character word says little on its own.
                if token.count > 1 || text.count <= 2 { result += pairs }
            } else {
                result += terms(token)
            }
            return true
        }
        return result
    }

    private static func folded(_ word: String) -> String {
        let plain = word.folding(options: .diacriticInsensitive, locale: nil)
        guard plain.count > 3, plain.allSatisfy(\.isASCII) else { return plain }
        if plain.hasSuffix("ies"), plain.count > 4 { return String(plain.dropLast(3)) + "y" }
        if plain.hasSuffix("s"), !plain.hasSuffix("ss"), !plain.hasSuffix("us"), !plain.hasSuffix("is") {
            return String(plain.dropLast())
        }
        return plain
    }

    private static func isIdeographic(_ character: Character) -> Bool {
        character.unicodeScalars.contains { $0.properties.isIdeographic || (0x3040...0x30FF).contains($0.value) }
    }

    /// Question words that say nothing about the subject.
    static let stopWords: Set<String> = [
        "what", "which", "who", "whom", "whose", "when", "where", "why", "how", "doe", "does", "did", "do",
        "the", "this", "that", "these", "those", "there", "about", "into", "with", "from", "for", "and", "are",
        "was", "were", "is", "be", "can", "could", "should", "would", "will", "tell", "explain", "please",
        "book", "chapter", "say", "says", "mean", "an", "of", "to", "in", "on", "it", "its", "me", "my", "you",
        "什么", "怎么", "如何", "为什", "什么", "哪些", "哪个", "这本", "本书", "书中", "一下", "可以", "是否",
        "这个", "那个", "这里", "里面", "关于", "请问", "介绍", "解释", "说明", "讲了", "讲的", "的是", "是什", "么是",
    ]
}
