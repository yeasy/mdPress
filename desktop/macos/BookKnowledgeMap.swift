import Foundation
import NaturalLanguage

struct BookKnowledgeMap: Sendable {
    struct Source: Identifiable, Hashable, Sendable {
        let id: String
        let chapter: String
        let chapterTitle: String
        let anchor: String?
        let heading: String?
        let excerpt: String
    }

    struct Concept: Identifiable, Hashable, Sendable {
        enum Kind: Sendable { case concept, document }

        let id: String
        let title: String
        let kind: Kind
        let sources: [Source]
    }

    struct Edge: Identifiable, Hashable, Sendable {
        enum Kind: Hashable, Sendable {
            case reference, contains, coMention
            case semantic(KnowledgePredicate)

            var semanticPredicate: KnowledgePredicate? {
                if case .semantic(let predicate) = self { return predicate }
                return nil
            }

            fileprivate var key: String {
                switch self {
                case .reference: "reference"
                case .contains: "contains"
                case .coMention: "coMention"
                case .semantic(let predicate): "semantic:\(predicate.rawValue)"
                }
            }
        }

        let source: String
        let target: String
        let kind: Kind
        let strength: Double
        let sources: [Source]

        var id: String { "\(kind.key)\u{0}\(source)\u{0}\(target)" }

        func neighbor(of node: String) -> String {
            source == node ? target : source
        }
    }

    let concepts: [Concept]
    let edges: [Edge]
    let isPartial: Bool
    let analysisPassages: [Source]
    let revision: UUID
    private let neighbors: [String: [Edge]]

    private init(concepts: [Concept], edges: [Edge], isPartial: Bool,
                 analysisPassages: [Source], revision: UUID = UUID()) {
        self.concepts = concepts
        self.edges = edges
        self.isPartial = isPartial
        self.analysisPassages = analysisPassages
        self.revision = revision

        var neighbors: [String: [Edge]] = [:]
        for edge in edges {
            neighbors[edge.source, default: []].append(edge)
            neighbors[edge.target, default: []].append(edge)
        }
        self.neighbors = neighbors
    }

    func addingSemanticRelations(_ relations: [KnowledgeSemanticRelation]) -> BookKnowledgeMap {
        guard !relations.isEmpty else { return self }
        let known = Set(concepts.map(\.id))
        var newConcepts: [String: Concept] = [:]
        var edgeEvidence: [SemanticEdge: [Source]] = [:]
        for relation in relations {
            let subject = Self.conceptID(relation.subject.lowercased())
            let object = Self.conceptID(relation.object.lowercased())
            let edge = SemanticEdge(subject: subject, object: object, predicate: relation.predicate)
            let evidence = relation.evidence
            if !edgeEvidence[edge, default: []].contains(evidence) {
                edgeEvidence[edge, default: []].append(evidence)
            }
            for (id, title) in [(subject, relation.subject), (object, relation.object)] where !known.contains(id) {
                if let old = newConcepts[id] {
                    if !old.sources.contains(evidence) {
                        newConcepts[id] = Concept(id: id, title: old.title, kind: .concept, sources: old.sources + [evidence])
                    }
                } else {
                    newConcepts[id] = Concept(id: id, title: title, kind: .concept, sources: [evidence])
                }
            }
        }
        let additions = edgeEvidence.map { link, evidence -> Edge in
            let sources = Array(evidence.prefix(8))
            return Edge(source: link.subject, target: link.object, kind: .semantic(link.predicate),
                        strength: Double(evidence.count), sources: sources)
        }
        let ranked = additions.sorted { $0.strength == $1.strength ? $0.id < $1.id : $0.strength > $1.strength }
        let extraNodes = newConcepts.values.sorted { $0.id < $1.id }
        return BookKnowledgeMap(concepts: concepts + extraNodes,
                                edges: ranked + edges, isPartial: isPartial,
                                analysisPassages: analysisPassages, revision: revision)
    }

    private struct SemanticEdge: Hashable {
        let subject: String
        let object: String
        let predicate: KnowledgePredicate
    }

    private static func conceptID(_ term: String) -> String { "concept:\(term)" }

    func connections(for conceptID: String) -> [Edge] {
        neighbors[conceptID] ?? []
    }

    static func build(in directory: URL, projectFiles: Bool = false) throws -> BookKnowledgeMap {
        try Task.checkCancellation()
        let url = directory.appendingPathComponent("search-index.json")
        let size = try url.resourceValues(forKeys: [.fileSizeKey]).fileSize ?? 0
        guard size <= 24 * 1024 * 1024 else { throw CocoaError(.fileReadTooLarge) }
        let data = try Data(contentsOf: url, options: .mappedIfSafe)
        let decoder = JSONDecoder()
        if projectFiles {
            let project = try decoder.decode(ProjectIndex.self, from: data)
            return try Builder(index: project.entries, directory: directory, projectFiles: true, isPartial: project.partial).build()
        }
        let index = try decoder.decode([IndexEntry].self, from: data)
        return try Builder(index: index, directory: directory, projectFiles: false, isPartial: false).build()
    }

    private struct ProjectIndex: Decodable {
        let entries: [IndexEntry]
        let partial: Bool
    }

    private struct IndexEntry: Decodable {
        let t: String
        let f: String?
        let x: String?
        let l: [IndexLink]?
        let g: [String]?
        let i: Int?
        let h: String?
        let o: Int?
        let e: Int?
    }

    private struct IndexLink: Decodable {
        let t: String
        let f: String?
        let s: String?
        let h: String?
        let x: String?
    }

    private struct Location: Hashable {
        let chapter: String
        let anchor: String?
    }

    private struct Pair: Hashable {
        let first: String
        let second: String
    }

    private struct Evidence {
        var mentions = 0
        var sources: [Source] = []

        mutating func record(_ source: Source, limit: Int) {
            mentions += 1
            if sources.count < limit { sources.append(source) }
        }
    }

    private struct Candidate {
        let title: String
        var mentions = 0
        var authored: [Source] = []
        var inGlossary = false
        var isTagged = false
    }

    private final class Builder {
        private static let conceptLimit = 64
        private static let evidenceLimit = 8
        private static let passageLimit = 4_000
        private static let textLimit = 1_200_000
        private static let titlePrefix = try! NSRegularExpression(pattern:
            #"^(?:(?:chapter|part|section)\s+[0-9ivxlcdm]+\s*[:：.\-–—]*\s*|第\s*[一二三四五六七八九十百0-9]+\s*[章节篇部]\s*[：:、.\-]*\s*|\d+(?:\.\d+)*[.、:：\s]+)"#,
            options: .caseInsensitive)
        private static let glossaryEntry = try! NSRegularExpression(pattern:
            #"<dt id="(glossary-[^"]*)"><strong>([^<]+)</strong></dt>\s*<dd>([^<]*)</dd>"#)
        private static let breakWords = Set("""
            about across after again along also am among an and are around as at back based be because been before being between both but by can changes chapter click common could detail did do does doing down during each either en example examples feature features first followed following for from further gives good had has have having he help her here him his how however if in inner instead into introduction is it its just last learn less let lets like look made make may might mode more most must my near new next no not now of off often on once one only or other otherwise our out over overview own part place please provides read really same say section see she should show shows since some start steps such take tell terms than that the their them then there these they thing this those through to together too two under until up upon us use used uses using very via want was way we well were what when where whether which while who why will with without would write yes yet you your
            一个 一些 一种 一般 不同 不是 不仅 可以 关于 其实 其中 进行 使用 通过 需要 包括 以及 我们 你们 他们 这个 这些 那些 因为 所以 如果 例如 比如 如何 什么 只是 更多 可能 类似 通常 目前 已经 这样 那样 说明 概述 介绍 简介 摘要 出现 导读 前言 示例 例子 实例 小结 总结 结语 提示 练习 思考 常见 问题 概念 方法 开始 参考 上一 下一 输入 输出 中的 对于 由于 并且 同时 之后 之前 下面 上面
            """.split(whereSeparator: \.isWhitespace).map(String.init))
        private static let termSuffixes = Set("率值法集图器机型化量性数度版类式")
        private static let boilerplate = Set(["getting started", "advanced usage", "best practices", "table of contents",
            "quick start", "next steps", "further reading", "frequently asked questions", "glossary", "references",
            "目录", "索引", "参考资料", "快速开始", "快速入门", "准备工作", "常见问题", "本章小结", "下一步", "术语表"])

        private let index: [IndexEntry]
        private let directory: URL
        private let projectFiles: Bool
        private let sentences = NLTokenizer(unit: .sentence)
        private let words = NLTokenizer(unit: .word)
        private var candidates: [String: Candidate] = [:]
        private var passages: [Source] = []
        private var chapterSources: [Source] = []
        private var authoredTerms: [Location: String] = [:]
        private var isPartial: Bool

        init(index: [IndexEntry], directory: URL, projectFiles: Bool, isPartial: Bool) {
            self.index = index
            self.directory = directory
            self.projectFiles = projectFiles
            self.isPartial = isPartial
        }

        func build() throws -> BookKnowledgeMap {
            try indexPassages()
            try countTerms()
            return try makeMap()
        }

        private func indexPassages() throws {
            var headingsByPage: [Int: [IndexEntry]] = [:]
            var remainingPages = 0
            for (number, entry) in index.enumerated() {
                if number.isMultiple(of: 256) { try Task.checkCancellation() }
                if let file = entry.f, !file.isEmpty, (projectFiles || file != "glossary.html") { remainingPages += 1 }
                if let page = entry.i, index.indices.contains(page), entry.h?.isEmpty == false {
                    headingsByPage[page, default: []].append(entry)
                }
            }
            var textLeft = Self.textLimit
            for (number, entry) in index.enumerated() {
                guard let chapter = entry.f, !chapter.isEmpty else { continue }
                try Task.checkCancellation()
                let page = Source(id: "\(chapter)#title", chapter: chapter, chapterTitle: entry.t,
                                  anchor: nil, heading: nil, excerpt: entry.t)
                if !projectFiles && chapter == "glossary.html" {
                    addGlossary(page)
                    continue
                }
                chapterSources.append(page)
                // The project graph already represents each document by its title.
                if !projectFiles { addTitle(page) }
                for (tagIndex, tag) in (entry.g ?? []).enumerated() {
                    let source = Source(id: "\(chapter)#tag:\(tagIndex)", chapter: chapter,
                                        chapterTitle: entry.t, anchor: nil, heading: nil, excerpt: "#\(tag)")
                    addAuthored(tag, source: source, glossary: false, tag: true)
                }
                let text = (entry.x ?? "") as NSString
                // Share the scan budget across chapters so the end of a long book still contributes.
                let endOfScan = min(text.length, textLeft / remainingPages)
                let passageLimit = passages.count + (Self.passageLimit - passages.count) / remainingPages
                remainingPages -= 1
                textLeft -= endOfScan
                if endOfScan < text.length || text.length >= 50_000 { isPartial = true }
                // The renderer and browser index use UTF-16 offsets. Keep that unit through slicing.
                let headings = headingsByPage[number] ?? []
                let boundaries = headings.compactMap { heading -> (Int, IndexEntry)? in
                    let start = heading.o ?? 0
                    guard let end = heading.e, start >= 0, end > start, end <= text.length else { return nil }
                    return (start, heading)
                }.sorted { $0.0 < $1.0 }
                for heading in headings where !projectFiles || heading.t.caseInsensitiveCompare(entry.t) != .orderedSame {
                    addTitle(Source(id: "\(chapter)#heading:\(heading.h ?? "")", chapter: chapter, chapterTitle: entry.t,
                                    anchor: heading.h, heading: heading.t, excerpt: heading.t))
                }
                var previous = 0
                var activeHeading: IndexEntry?
                for (start, heading) in boundaries where start < endOfScan {
                    if previous < start {
                        addPassages(in: text, range: previous..<start, page: page, heading: activeHeading, limit: passageLimit)
                    }
                    previous = min(text.length, start + heading.t.utf16.count)
                    activeHeading = heading
                }
                if previous < endOfScan {
                    addPassages(in: text, range: previous..<endOfScan, page: page, heading: activeHeading, limit: passageLimit)
                }
            }
        }

        private func addPassages(in chapterText: NSString, range: Range<Int>, page: Source, heading: IndexEntry?, limit: Int) {
            guard passages.count < limit else { isPartial = true; return }
            let wholeCharacters = chapterText.rangeOfComposedCharacterSequences(for:
                NSRange(location: range.lowerBound, length: range.count))
            let text = chapterText.substring(with: wholeCharacters)
            sentences.string = text
            var seenExcerpts = Set<String>()
            for (ordinal, span) in sentences.tokens(for: text.startIndex..<text.endIndex).enumerated() {
                var rest = text[span]
                var chunk = 0
                // The renderer flattens Markdown into text, so a sentence can
                // span blocks without terminal punctuation. Keep those terms
                // searchable while bounding each excerpt and tokenization.
                while !rest.isEmpty {
                    let section = rest.prefix(280)
                    let end = section.count == 280 && section.endIndex < rest.endIndex
                        ? section.lastIndex(where: \.isWhitespace).flatMap { index in
                            rest.distance(from: rest.startIndex, to: index) > 140 ? index : nil
                        } ?? section.endIndex
                        : section.endIndex
                    let snippet = rest[..<end].trimmingCharacters(in: .whitespacesAndNewlines)
                    rest = rest[end...]
                    chunk += 1
                    guard snippet.count >= 8, seenExcerpts.insert(snippet.lowercased()).inserted else { continue }
                    guard passages.count < limit else { isPartial = true; return }
                    passages.append(Source(id: "\(page.chapter)#\(range.lowerBound):\(ordinal):\(chunk)", chapter: page.chapter,
                                           chapterTitle: page.chapterTitle, anchor: heading?.h, heading: heading?.t, excerpt: snippet))
                }
            }
        }

        private func addTitle(_ source: Source) {
            let original = source.excerpt
            let stripped = Self.titlePrefix.stringByReplacingMatches(in: original,
                range: NSRange(original.startIndex..<original.endIndex, in: original), withTemplate: "")
            // An authored heading is stronger evidence than a repeated phrase.
            let title = stripped.trimmingCharacters(in: .whitespacesAndNewlines.union(.punctuationCharacters))
            addAuthored(title, source: source, glossary: false)
        }

        private func addGlossary(_ page: Source) {
            let url = directory.appendingPathComponent(page.chapter)
            guard let info = try? url.resourceValues(forKeys: [.fileSizeKey]),
                  (info.fileSize ?? Int.max) <= 2 * 1024 * 1024,
                  let html = try? String(contentsOf: url, encoding: .utf8) else { return }
            let text = html as NSString
            // This is the fixed dt/dd markup produced by Glossary.RenderHTML, whose content is escaped text.
            for match in Self.glossaryEntry.matches(in: html, range: NSRange(location: 0, length: text.length)) {
                let anchor = text.substring(with: match.range(at: 1))
                let title = decodeEscapedText(text.substring(with: match.range(at: 2)))
                let definition = decodeEscapedText(text.substring(with: match.range(at: 3)))
                let excerpt = String((definition.isEmpty ? title : definition).prefix(280))
                let source = Source(id: "\(page.chapter)#\(anchor)", chapter: page.chapter, chapterTitle: page.chapterTitle,
                                    anchor: anchor, heading: title, excerpt: excerpt)
                addAuthored(title, source: source, glossary: true)
                if passages.count < Self.passageLimit { passages.append(source) }
            }
        }

        private func decodeEscapedText(_ text: String) -> String {
            text.replacingOccurrences(of: "&lt;", with: "<").replacingOccurrences(of: "&gt;", with: ">")
                .replacingOccurrences(of: "&#39;", with: "'").replacingOccurrences(of: "&#34;", with: "\"")
                .replacingOccurrences(of: "&amp;", with: "&")
        }

        private func addAuthored(_ title: String, source: Source, glossary: Bool, tag: Bool = false) {
            let key = title.lowercased()
            guard glossary || tag || (title.count <= 34 && validTerm(key) && key.split(separator: " ").count <= 5),
                  !title.isEmpty, title.count <= 64 else { return }
            if !tag {
                authoredTerms[Location(chapter: source.chapter, anchor: source.anchor)] = key
            }
            var candidate = candidates[key, default: Candidate(title: title)]
            if glossary {
                candidate.authored.insert(source, at: 0)
            } else if candidate.authored.count < Self.evidenceLimit {
                candidate.authored.append(source)
            }
            candidate.inGlossary = candidate.inGlossary || glossary
            candidate.isTagged = candidate.isTagged || tag
            candidates[key] = candidate
        }

        private func countTerms() throws {
            for (index, passage) in passages.enumerated() {
                if index.isMultiple(of: 32) { try Task.checkCancellation() }
                let text = passage.excerpt
                words.string = text
                let ranges = words.tokens(for: text.startIndex..<text.endIndex)
                var observed = Set<String>()
                for (start, first) in ranges.enumerated() {
                    for end in start..<min(start + 3, ranges.count) {
                        let last = ranges[end]
                        let part = text[last].lowercased()
                        let canExtend = end > start && part.first.map(Self.termSuffixes.contains) == true
                        guard part.count >= 2 || canExtend, !Self.breakWords.contains(part) else { break }
                        if end > start {
                            // The tokenizer can return overlapping words. Only join disjoint neighbors.
                            let previousEnd = ranges[end - 1].upperBound
                            guard previousEnd <= last.lowerBound,
                                  text[previousEnd..<last.lowerBound].allSatisfy(\.isWhitespace) else { break }
                        }
                        let title = String(text[first.lowerBound..<last.upperBound])
                        let key = title.lowercased()
                        guard validTerm(key), title.count <= 34, observed.insert(key).inserted else { continue }
                        if candidates[key] == nil {
                            guard candidates.count < 36_000 else { continue }
                            candidates[key] = Candidate(title: title)
                        }
                        candidates[key]?.mentions += 1
                    }
                }
            }
        }

        private func validTerm(_ key: String) -> Bool {
            key.count >= 2 && !Self.breakWords.contains(key) && !Self.boilerplate.contains(key) &&
                key.unicodeScalars.contains(where: CharacterSet.letters.contains)
        }

        private func makeMap() throws -> BookKnowledgeMap {
            try Task.checkCancellation()
            let ranked = candidates.filter { key, candidate in
                !candidate.authored.isEmpty || candidate.mentions >= (isPhrase(key) ? 2 : 3)
            }
                .sorted { (lhs, rhs) in
                    let left = rank(lhs.key, lhs.value), right = rank(rhs.key, rhs.value)
                    return left == right ? lhs.key < rhs.key : left > right
                }
            var selected: [(key: String, value: Candidate)] = []
            for term in ranked {
                if selected.count == Self.conceptLimit { break }
                // Prefer a phrase over a shorter token when both occur in the same passages.
                if term.value.authored.isEmpty && selected.contains(where: {
                    $0.value.mentions >= term.value.mentions && BookKnowledgeMap.containsTerm(term.key, in: $0.key)
                }) { continue }
                selected.append(term)
            }
            var occurrences: [String: [Source]] = [:]
            var pairs: [Pair: Evidence] = [:]
            for (index, passage) in passages.enumerated() {
                if index.isMultiple(of: 16) { try Task.checkCancellation() }
                let text = passage.excerpt.lowercased()
                let found = selected.lazy.map(\.key).filter { BookKnowledgeMap.containsTerm($0, in: text) }.prefix(12).sorted()
                for (position, key) in found.enumerated() {
                    if occurrences[key, default: []].count < Self.evidenceLimit {
                        occurrences[key, default: []].append(passage)
                    }
                    for neighbor in found.dropFirst(position + 1) where !BookKnowledgeMap.containsTerm(key, in: neighbor) && !BookKnowledgeMap.containsTerm(neighbor, in: key) {
                        let pair = Pair(first: key, second: neighbor)
                        pairs[pair, default: Evidence()].record(passage, limit: Self.evidenceLimit)
                    }
                }
            }
            let concepts = selected.compactMap { key, term -> Concept? in
                var sources = occurrences[key] ?? []
                var locations = Set(sources.map { Location(chapter: $0.chapter, anchor: $0.anchor) })
                for authored in term.authored.reversed() where locations.insert(
                    Location(chapter: authored.chapter, anchor: authored.anchor)).inserted {
                    sources.insert(authored, at: 0)
                }
                guard !sources.isEmpty else { return nil }
                return Concept(id: BookKnowledgeMap.conceptID(key), title: term.title, kind: .concept,
                               sources: Array(sources.prefix(Self.evidenceLimit)))
            }
            let documents = chapterSources.map {
                Concept(id: documentID($0.chapter), title: $0.chapterTitle, kind: .document, sources: [$0])
            }
            let ids = Set((concepts + documents).map(\.id))
            var edges: [Edge] = []
            for (pair, evidence) in pairs {
                let first = BookKnowledgeMap.conceptID(pair.first), second = BookKnowledgeMap.conceptID(pair.second)
                guard ids.contains(first), ids.contains(second) else { continue }
                let firstTerm = candidates[pair.first], secondTerm = candidates[pair.second]
                let bothAuthored = firstTerm?.authored.isEmpty == false && secondTerm?.authored.isEmpty == false
                guard evidence.mentions >= 2 || bothAuthored else { continue }
                let frequency = max(firstTerm?.mentions ?? 1, secondTerm?.mentions ?? 1)
                let strength = Double(evidence.mentions) / sqrt(Double(max(1, frequency)))
                edges.append(Edge(source: first, target: second, kind: .coMention,
                                  strength: strength, sources: evidence.sources))
            }
            for concept in concepts {
                let byChapter = Dictionary(grouping: concept.sources, by: \.chapter)
                for (chapter, sources) in byChapter where ids.contains(documentID(chapter)) {
                    edges.append(Edge(source: documentID(chapter), target: concept.id, kind: .contains,
                                      strength: Double(sources.count), sources: sources))
                }
            }
            edges.append(contentsOf: try references(limitedTo: ids))
            let priorities: [Edge.Kind: Int] = [.reference: 0, .contains: 1, .coMention: 2]
            edges.sort {
                if $0.kind != $1.kind { return priorities[$0.kind, default: 0] < priorities[$1.kind, default: 0] }
                if $0.strength != $1.strength { return $0.strength > $1.strength }
                return $0.id < $1.id
            }

            return BookKnowledgeMap(concepts: concepts + documents, edges: edges, isPartial: isPartial,
                                    analysisPassages: passages)
        }

        private func references(limitedTo ids: Set<String>) throws -> [Edge] {
            var references: [Pair: Evidence] = [:]
            for entry in index {
                try Task.checkCancellation()
                guard let chapter = entry.f, let links = entry.l else { continue }
                let document = documentID(chapter)
                for (index, link) in links.enumerated() {
                    let target = documentID(link.t)
                    guard ids.contains(document), ids.contains(target) else { continue }
                    let source = Source(id: "\(chapter)#link:\(index)", chapter: chapter, chapterTitle: entry.t,
                                        anchor: link.s, heading: link.h, excerpt: link.x ?? "")
                    let origin = anchorNode(in: chapter, anchor: link.s, limitedTo: ids)
                    let destination = anchorNode(in: link.t, anchor: link.f, limitedTo: ids)
                    if document != target {
                        references[Pair(first: document, second: target), default: Evidence()]
                            .record(source, limit: Self.evidenceLimit)
                    }
                    if origin != destination, origin != document || destination != target {
                        references[Pair(first: origin, second: destination), default: Evidence()]
                            .record(source, limit: Self.evidenceLimit)
                    }
                }
            }
            return references.map { pair, evidence in
                Edge(source: pair.first, target: pair.second, kind: .reference,
                     strength: Double(evidence.mentions), sources: evidence.sources)
            }
        }

        private func anchorNode(in chapter: String, anchor: String?, limitedTo ids: Set<String>) -> String {
            if let anchor, let term = authoredTerms[Location(chapter: chapter, anchor: anchor)],
               ids.contains(BookKnowledgeMap.conceptID(term)) { return BookKnowledgeMap.conceptID(term) }
            return documentID(chapter)
        }

        private func documentID(_ path: String) -> String { "document:\(path)" }
        private func isPhrase(_ key: String) -> Bool {
            key.contains(" ") || key.unicodeScalars.filter(BookKnowledgeMap.isCJK).count >= 3
        }

        private func rank(_ key: String, _ candidate: Candidate) -> Int {
            let phraseBonus = isPhrase(key) ? 16 : 0
            let authorBonus = candidate.inGlossary ? 200 : candidate.isTagged ? 120 : candidate.authored.isEmpty ? 0 : 80
            return min(candidate.mentions, 20) * 3 + phraseBonus + authorBonus
        }

    }

    private static func isCJK(_ scalar: Unicode.Scalar) -> Bool {
        (0x3400...0x9FFF).contains(scalar.value) || (0x3040...0x30FF).contains(scalar.value) ||
            (0xAC00...0xD7AF).contains(scalar.value) || (0x20000...0x323AF).contains(scalar.value)
    }

    static func containsTerm(_ needle: String, in text: String) -> Bool {
        guard let start = needle.unicodeScalars.first, let end = needle.unicodeScalars.last else { return false }
        func isWord(_ character: Character) -> Bool {
            character == "_" || character.unicodeScalars.contains {
                !Self.isCJK($0) && CharacterSet.alphanumerics.contains($0)
            }
        }
        var cursor = text.startIndex
        while let match = text.range(of: needle, options: .literal, range: cursor..<text.endIndex) {
            let left = Self.isCJK(start) || match.lowerBound == text.startIndex || !isWord(text[text.index(before: match.lowerBound)])
            let right = Self.isCJK(end) || match.upperBound == text.endIndex || !isWord(text[match.upperBound])
            if left && right { return true }
            cursor = match.upperBound
        }
        return false
    }
}
