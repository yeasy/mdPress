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

    let passages: Passages
    /// The main language, such as "zh-Hans".
    let language: String?
    /// Every book's main language, most passages first.
    let languages: [String]
    private let averageLength: Double

    static let passageLength = 900

    /// Reads search-index.json in a built book, or the index an earlier
    /// opening of the same pages left beside them. Sections that `previous`
    /// also has are taken over from it instead of being read again.
    static func build(in directory: URL, reusing previous: BookPassageIndex? = nil) throws -> BookPassageIndex {
        let source = try BookIndexSource(in: directory)
        let url = BookIndexFile.url(.passages, for: directory)
        if let url, let file = BookIndexFile.open(url, kind: .passages, source: source.digest) {
            return BookPassageIndex(StoredPassages(file))
        }
        let writer = try StoredPassages.writer(for: source.entries(), reusing: previous?.passages.onlyStored)
        return BookPassageIndex(StoredPassages(writer.finish(.passages, source: source.digest, at: url)))
    }

    private init(_ stored: StoredPassages) {
        passages = Passages([Passages.Part(content: .stored(stored), words: stored.words, start: 0, book: nil)])
        averageLength = Self.averageLength(in: passages)
        language = stored.language
        languages = language.map { [$0] } ?? []
    }

    init(passages: [Passage]) throws {
        var words = PassageWords.Builder(known: nil)
        for (number, passage) in passages.enumerated() {
            if number.isMultiple(of: 256) { try Task.checkCancellation() }
            words.add(passage.text, title: passage.heading ?? passage.chapterTitle)
        }
        var writer = BookIndexFile.Writer()
        words.write(to: &writer)
        var reader = writer.finish(.passages, source: nil, at: nil).reader
        self.passages = Passages([Passages.Part(content: .listed(passages), words: PassageWords(&reader), start: 0, book: nil)])
        averageLength = Self.averageLength(in: self.passages)
        language = Self.language(of: passages.lazy.map(\.text))
        languages = language.map { [$0] } ?? []
    }

    /// Several books' passages searched as one, so words rare across all of
    /// them rank highest wherever they appear.
    init(merging parts: [(book: Book, index: BookPassageIndex)]) {
        var merged: [Passages.Part] = []
        var weights: [String: Int] = [:]
        var start = 0
        for (book, index) in parts {
            for part in index.passages.parts {
                merged.append(Passages.Part(content: part.content, words: part.words, start: start, book: book))
                start += part.count
            }
            if let language = index.language { weights[language, default: 0] += index.passages.count }
        }
        passages = Passages(merged)
        averageLength = Self.averageLength(in: passages)
        languages = weights.sorted { $0.value > $1.value || ($0.value == $1.value && $0.key < $1.key) }.map(\.key)
        language = languages.first
    }

    private static func averageLength(in passages: Passages) -> Double {
        let total = passages.parts.reduce(0) { $0 + $1.words.lengths.reduce(0) { $0 + Int($1) } }
        return passages.isEmpty ? 1 : Double(total) / Double(passages.count)
    }

    /// Enough text to tell the language; counting UTF-16 units keeps this quick on large books.
    fileprivate static func language(of texts: some Sequence<String>) -> String? {
        var sample = ""
        for text in texts {
            sample += text + "\n"
            if sample.utf16.count >= 20_000 { break }
        }
        return TextLanguage.dominant(in: sample)
    }

    /// The passages that best match a query, most relevant first, at most
    /// two from any one section so an answer can draw on several places.
    func search(_ query: String, limit: Int = 8) -> [Match] {
        // In a fixed order, as adding fractions in another one can round differently.
        let words = Set(Self.queryTerms(query)).subtracting(Self.stopWords).sorted()
        guard !words.isEmpty, !passages.isEmpty else { return [] }
        let count = Double(passages.count)
        var scores: [Int: Double] = [:]
        for word in words {
            let lists = passages.parts.compactMap { part in part.words.list(for: word).map { (part, $0) } }
            guard !lists.isEmpty else { continue }
            let found = Double(lists.reduce(0) { $0 + $1.1.count })
            let rarity = log(1 + (count - found + 0.5) / (found + 0.5))
            for (part, list) in lists {
                for entry in list {
                    let passage = Int(part.words.passages[entry])
                    let frequency = Double(part.words.counts[entry])
                    let norm = 1.2 * (0.25 + 0.75 * Double(part.words.lengths[passage]) / averageLength)
                    scores[part.start + passage, default: 0] += rarity * frequency * 2.2 / (frequency + norm)
                }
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
        let covered = words.filter { word in
            passages.parts.contains { part in
                part.words.list(for: word)?.contains { found.contains(part.start + Int(part.words.passages[$0])) } == true
            }
        }
        return Double(covered.count) / Double(words.count)
    }

    /// A chapter's passages in reading order, spread evenly across it when
    /// the whole chapter is longer than the budget.
    func passages(inChapter chapter: String, budget: Int) -> [Match] {
        let all = passages.places(inChapter: chapter).map { passages[$0] }
        let total = all.reduce(0) { $0 + $1.text.count }
        let chosen: [Passage]
        if total <= budget {
            chosen = all
        } else {
            let keep = max(1, budget / Self.passageLength)
            let step = Double(all.count) / Double(keep)
            chosen = (0..<min(keep, all.count)).map { all[Int(Double($0) * step)] }
        }
        return chosen.map(match(for:))
    }

    /// A passage as a search result, scrolled to its first sentence.
    func match(for passage: Passage) -> Match {
        Match(passage: passage, quote: Self.quote(in: passage.text, for: []))
    }

    // MARK: - Passages

    /// Splits each page at its headings. Offsets in the index count UTF-16
    /// units, so slicing keeps that unit.
    fileprivate static func sections(in entries: [BookIndexSource.Entry],
                                     _ body: (_ page: Int, _ anchor: String?, _ heading: String?, _ text: String) -> Void) throws {
        var headings: [Int: [(start: Int, title: String, anchor: String)]] = [:]
        for entry in entries {
            // A heading the build could not place would otherwise claim the start of its page.
            guard let page = entry.i, let anchor = entry.h, !anchor.isEmpty, entry.e != nil else { continue }
            headings[page, default: []].append((entry.o ?? 0, entry.t, anchor))
        }
        for (number, entry) in entries.enumerated() {
            guard let chapter = entry.f, !chapter.isEmpty, let page = entry.x, !page.isEmpty else { continue }
            try Task.checkCancellation()
            let text = page as NSString
            let starts = (headings[number] ?? []).filter { $0.start >= 0 && $0.start < text.length }.sorted { $0.start < $1.start }
            func add(_ start: Int, _ end: Int, _ title: String?, _ anchor: String?) {
                autoreleasepool {
                    let whole = text.rangeOfComposedCharacterSequences(for: NSRange(location: start, length: end - start))
                    body(number, anchor, title, text.substring(with: whole))
                }
            }
            var previous = 0
            var current: (title: String?, anchor: String?) = (nil, nil)
            for start in starts where start.start >= previous {
                if start.start > previous { add(previous, start.start, current.title, current.anchor) }
                previous = start.start
                current = (start.title, start.anchor)
            }
            add(previous, text.length, current.title, current.anchor)
        }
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

// MARK: - Kept in a file

extension BookPassageIndex {
    /// The passages in reading order, each made when it is asked for.
    struct Passages: RandomAccessCollection, Sendable {
        /// One book's passages, and where they start among all of them.
        fileprivate struct Part: Sendable {
            enum Content: Sendable {
                case stored(StoredPassages)
                case listed([Passage])
            }

            let content: Content
            let words: PassageWords
            let start: Int
            let book: Book?

            var count: Int { words.lengths.count }

            subscript(index: Int) -> Passage {
                switch content {
                case .stored(let stored):
                    return stored.passage(index, id: start + index, book: book)
                case .listed(let passages):
                    let passage = passages[index]
                    guard let book else { return passage }
                    return Passage(id: passage.id + start, chapter: passage.chapter, chapterTitle: passage.chapterTitle,
                                   anchor: passage.anchor, heading: passage.heading, text: passage.text, book: book)
                }
            }
        }

        fileprivate let parts: [Part]
        let count: Int

        fileprivate init(_ parts: [Part]) {
            self.parts = parts
            count = parts.last.map { $0.start + $0.count } ?? 0
        }

        var startIndex: Int { 0 }
        var endIndex: Int { count }

        subscript(index: Int) -> Passage {
            let part = parts[parts.count == 1 ? 0 : parts.lastIndex { $0.start <= index }!]
            return part[index - part.start]
        }

        fileprivate var onlyStored: StoredPassages? {
            guard parts.count == 1, case .stored(let stored) = parts[0].content else { return nil }
            return stored
        }

        /// Where the passages of a chapter, or of one section of it, are,
        /// found without reading their text. The anchor of the text before
        /// the first heading is "".
        func places(inChapter chapter: String, anchor: String? = nil) -> [Int] {
            parts.flatMap { part -> [Int] in
                switch part.content {
                case .stored(let stored):
                    stored.places(inChapter: chapter, anchor: anchor).map { part.start + $0 }
                case .listed(let passages):
                    passages.indices.filter {
                        passages[$0].chapter == chapter && (anchor == nil || (passages[$0].anchor ?? "") == anchor)
                    }.map { part.start + $0 }
                }
            }
        }
    }

    /// Which passages each word is in, and how often.
    fileprivate struct PassageWords: Sendable {
        let lengths: BookIndexFile.Numbers<UInt32>
        let words: BookIndexFile.Strings
        /// Where each word's list starts in `passages` and `counts`.
        let starts: BookIndexFile.Numbers<UInt32>
        let passages: BookIndexFile.Numbers<UInt32>
        let counts: BookIndexFile.Numbers<UInt32>

        init(_ reader: inout BookIndexFile.Reader) {
            lengths = reader.numbers()
            words = reader.strings()
            starts = reader.numbers()
            passages = reader.numbers()
            counts = reader.numbers()
        }

        func list(for word: String) -> Range<Int>? {
            words.firstIndex(ofSorted: BookIndexVocabulary.canonical(word)).map { Int(starts[$0])..<Int(starts[$0 + 1]) }
        }

        /// The words of each passage: the lists turned around.
        func tally() -> BookIndexTally {
            var places = [Int](repeating: 0, count: lengths.count + 1)
            for passage in passages { places[Int(passage) + 1] += 1 }
            for index in places.indices.dropFirst() { places[index] += places[index - 1] }
            let rows = places
            var entries = [(word: UInt32, count: UInt32)](repeating: (0, 0), count: passages.count)
            for word in words.indices {
                for entry in Int(starts[word])..<Int(starts[word + 1]) {
                    let passage = Int(passages[entry])
                    entries[places[passage]] = (UInt32(word), counts[entry])
                    places[passage] += 1
                }
            }
            var tally = BookIndexTally()
            for passage in lengths.indices { tally.add(entries[rows[passage]..<rows[passage + 1]]) }
            return tally
        }

        struct Builder {
            private var vocabulary: BookIndexVocabulary
            private var tally = BookIndexTally()
            private var lengths: [UInt32] = []

            init(known: BookIndexFile.Strings?) {
                vocabulary = BookIndexVocabulary(known: known)
            }

            var count: Int { lengths.count }

            mutating func add(_ text: String, title: String) {
                // A heading names what its section is about, so its words count twice.
                let words = BookPassageIndex.terms(text) + BookPassageIndex.terms(title)
                lengths.append(UInt32(words.count))
                var counts: [UInt32: UInt32] = [:]
                for word in words { counts[vocabulary.number(of: word), default: 0] += 1 }
                tally.add(counts.lazy.map { (word: $0.key, count: $0.value) })
            }

            /// Takes over a passage of the index whose words are known.
            mutating func add(_ passage: Int, of old: BookIndexTally, length: UInt32) {
                lengths.append(length)
                tally.add(old.row(passage).lazy.map { (word: old.words[$0], count: old.counts[$0]) })
            }

            func write(to writer: inout BookIndexFile.Writer) {
                var sizes = [UInt32](repeating: 0, count: vocabulary.count)
                for word in tally.words { sizes[Int(word)] += 1 }
                let (words, places) = vocabulary.sorted(using: sizes.map { $0 > 0 })
                var starts = [UInt32](repeating: 0, count: words.count + 1)
                for (number, size) in sizes.enumerated() where size > 0 { starts[Int(places[number]) + 1] = size }
                for index in starts.indices.dropFirst() { starts[index] += starts[index - 1] }
                var next = starts
                var passages = [UInt32](repeating: 0, count: tally.words.count)
                var counts = passages
                for passage in 0..<tally.rowCount {
                    for entry in tally.row(passage) {
                        let word = Int(places[Int(tally.words[entry])])
                        passages[Int(next[word])] = UInt32(passage)
                        counts[Int(next[word])] = tally.counts[entry]
                        next[word] += 1
                    }
                }
                writer.add(lengths)
                writer.add(words)
                writer.add(starts)
                writer.add(passages)
                writer.add(counts)
            }
        }
    }

    /// A built book's passages as they are kept in a file.
    fileprivate struct StoredPassages: Sendable {
        let words: PassageWords
        let language: String?
        private let texts: BookIndexFile.Strings
        /// The section each passage is from.
        private let sections: BookIndexFile.Numbers<UInt32>
        /// Four numbers a section: its page, its first passage, and whether it has an anchor and a heading.
        private let places: BookIndexFile.Numbers<UInt32>
        private let fingerprints: BookIndexFile.Numbers<UInt32>
        /// Two a section: anchor and heading.
        private let names: BookIndexFile.Strings
        /// Two a page: file and title.
        private let pages: BookIndexFile.Strings

        init(_ file: BookIndexFile) {
            var reader = file.reader
            words = PassageWords(&reader)
            language = reader.strings().first.flatMap { $0.isEmpty ? nil : $0 }
            texts = reader.strings()
            sections = reader.numbers()
            places = reader.numbers()
            fingerprints = reader.numbers()
            names = reader.strings()
            pages = reader.strings()
        }

        func passage(_ index: Int, id: Int, book: Book?) -> Passage {
            let section = Int(sections[index])
            let page = Int(places[section * 4])
            return Passage(id: id, chapter: pages[page * 2], chapterTitle: pages[page * 2 + 1],
                           anchor: places[section * 4 + 2] == 1 ? names[section * 2] : nil,
                           heading: places[section * 4 + 3] == 1 ? names[section * 2 + 1] : nil, text: texts[index], book: book)
        }

        func places(inChapter chapter: String, anchor: String?) -> [Int] {
            let isIn = stride(from: 0, to: pages.count, by: 2).map { pages.isEqual($0, to: chapter) }
            return (0..<places.count / 4).filter { section in
                isIn[Int(places[section * 4])] && (anchor.map { names.isEqual(section * 2, to: $0) } ?? true)
            }.flatMap(passages(ofSection:))
        }

        private func passages(ofSection section: Int) -> Range<Int> {
            let next = (section + 1) * 4
            return Int(places[section * 4 + 1])..<(next < places.count ? Int(places[next + 1]) : texts.count)
        }

        static func writer(for entries: [BookIndexSource.Entry], reusing old: StoredPassages?) throws -> BookIndexFile.Writer {
            var words = PassageWords.Builder(known: old?.words.words)
            let oldTally = old?.words.tally()
            let oldSections = old.map { BookIndexFingerprint.places(in: $0.fingerprints) } ?? [:]
            var texts: [String] = [], sections: [UInt32] = [], places: [UInt32] = [], fingerprints: [UInt32] = []
            var names: [String] = [], pages: [String] = []
            var page = -1
            try BookPassageIndex.sections(in: entries) { number, anchor, heading, text in
                if number != page {
                    page = number
                    pages += [entries[number].f ?? "", entries[number].t]
                }
                let section = UInt32(places.count / 4)
                places += [UInt32(pages.count / 2 - 1), UInt32(texts.count), anchor == nil ? 0 : 1, heading == nil ? 0 : 1]
                names += [anchor ?? "", heading ?? ""]
                let title = heading ?? entries[number].t
                let fingerprint = BookIndexFingerprint(title, text)
                fingerprints += fingerprint.numbers
                if let old, let oldTally, let same = oldSections[fingerprint] {
                    for passage in old.passages(ofSection: same) {
                        texts.append(old.texts[passage])
                        words.add(passage, of: oldTally, length: old.words.lengths[passage])
                    }
                } else {
                    for piece in BookPassageIndex.chunks(text) {
                        texts.append(piece)
                        words.add(piece, title: title)
                    }
                }
                sections += Array(repeating: section, count: texts.count - sections.count)
            }
            try Task.checkCancellation()
            var writer = BookIndexFile.Writer()
            words.write(to: &writer)
            writer.add([BookPassageIndex.language(of: texts) ?? ""])
            writer.add(texts)
            writer.add(sections)
            writer.add(places)
            writer.add(fingerprints)
            writer.add(names)
            writer.add(pages)
            return writer
        }
    }
}
