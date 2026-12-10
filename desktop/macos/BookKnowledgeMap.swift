import Foundation
import NaturalLanguage

struct BookKnowledgeMap: Sendable {
    struct Source: Identifiable, Codable, Hashable, Sendable {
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
        let aliases: [String]
        /// How many passages of the book's prose name the concept.
        let mentions: Int
        /// A topic a glossary files terms under, rather than a term.
        let isTopic: Bool

        init(id: String, title: String, kind: Kind, sources: [Source], aliases: [String] = [],
             mentions: Int = 0, isTopic: Bool = false) {
            self.id = id
            self.title = title
            self.kind = kind
            self.sources = sources
            self.aliases = aliases
            self.mentions = mentions
            self.isTopic = isTopic
        }
    }

    struct Edge: Identifiable, Hashable, Sendable {
        enum Kind: Hashable, Sendable {
            case reference, contains
            case ontology(KnowledgePredicate)
            case semantic(KnowledgePredicate)

            var ontologyPredicate: KnowledgePredicate? {
                if case .ontology(let predicate) = self { return predicate }
                return nil
            }

            var semanticPredicate: KnowledgePredicate? {
                if case .semantic(let predicate) = self { return predicate }
                return nil
            }

            fileprivate var key: String {
                switch self {
                case .reference: "reference"
                case .contains: "contains"
                case .ontology(let predicate): "ontology:\(predicate.rawValue)"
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

    /// Start with the current document only if its exact path has useful connections.
    /// Never guess from a title or basename; different folders may use the same filename.
    func initialDocumentFocus(for path: String?) -> String? {
        guard let path, !path.isEmpty else { return nil }
        let candidates = concepts.filter { $0.kind == .document && $0.sources.contains { $0.chapter == path } }
        guard candidates.count == 1, let candidate = candidates.first,
              !connections(for: candidate.id).isEmpty else { return nil }
        return candidate.id
    }

    static func projected(concepts: [Concept], edges: [Edge], isPartial: Bool = false) -> BookKnowledgeMap {
        BookKnowledgeMap(concepts: concepts, edges: edges, isPartial: isPartial, analysisPassages: [])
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
        let remainingEdges = edges.filter { edge in
            guard case .ontology(let predicate) = edge.kind else { return true }
            let link = SemanticEdge(subject: edge.source, object: edge.target, predicate: predicate)
            guard var evidence = edgeEvidence[link] else { return true }
            for source in edge.sources where !evidence.contains(where: {
                $0.chapter == source.chapter && $0.anchor == source.anchor && $0.excerpt == source.excerpt
            }) {
                evidence.append(source)
            }
            edgeEvidence[link] = evidence
            return false
        }
        let additions = edgeEvidence.map { link, evidence -> Edge in
            let sources = Array(evidence.prefix(8))
            return Edge(source: link.subject, target: link.object, kind: .semantic(link.predicate),
                        strength: Double(evidence.count), sources: sources)
        }
        let ranked = additions.sorted { $0.strength == $1.strength ? $0.id < $1.id : $0.strength > $1.strength }
        let extraNodes = newConcepts.values.sorted { $0.id < $1.id }
        return BookKnowledgeMap(concepts: concepts + extraNodes,
                                edges: ranked + remainingEdges, isPartial: isPartial,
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

    func applying(_ names: KnowledgeReview.Names, excluding rejected: Set<KnowledgeRelationship.Key>) -> Self {
        guard !names.isEmpty || !rejected.isEmpty else { return self }
        var mapped: [String: Concept] = [:]
        var order: [String] = []
        var canonicalIDs: [String: String] = [:]
        for node in concepts {
            let title = node.kind == .concept ? names.preferred(node.title) : node.title
            let id = node.kind == .concept ? Self.conceptID(title.lowercased()) : node.id
            canonicalIDs[node.id] = id
            if mapped[id] == nil { order.append(id) }
            let first = id == node.id ? node.sources : mapped[id]?.sources ?? []
            let second = id == node.id ? mapped[id]?.sources ?? [] : node.sources
            let prior = mapped[id]
            mapped[id] = Concept(id: id, title: title, kind: node.kind,
                                 sources: KnowledgeRelationship.combining(first, second),
                                 aliases: node.kind == .concept ? names.aliases(for: title) : [],
                                 mentions: node.mentions + (prior?.mentions ?? 0),
                                 isTopic: node.isTopic || prior?.isTopic == true)
        }

        var links: [String: Edge] = [:]
        var edgeOrder: [String] = []
        var semantic = Set<KnowledgeRelationship.Key>()
        for edge in edges {
            guard var from = canonicalIDs[edge.source], var to = canonicalIDs[edge.target], from != to else { continue }
            if let predicate = edge.kind.semanticPredicate ?? edge.kind.ontologyPredicate {
                guard let first = mapped[from], let second = mapped[to] else { continue }
                let key = KnowledgeRelationship.Key(first.title, predicate, second.title)
                guard !rejected.contains(key) else { continue }
                if !predicate.isDirected && from > to { swap(&from, &to) }
                if edge.kind.semanticPredicate != nil { semantic.insert(key) }
            }
            let link = Edge(source: from, target: to, kind: edge.kind, strength: edge.strength, sources: edge.sources)
            if let prior = links[link.id] {
                links[link.id] = Edge(source: from, target: to, kind: edge.kind,
                                      strength: max(prior.strength, link.strength),
                                      sources: KnowledgeRelationship.combining(prior.sources, link.sources))
            } else {
                edgeOrder.append(link.id)
                links[link.id] = link
            }
        }
        for id in edgeOrder {
            guard let link = links[id], let predicate = link.kind.ontologyPredicate,
                  let first = mapped[link.source], let second = mapped[link.target],
                  semantic.contains(KnowledgeRelationship.Key(first.title, predicate, second.title)) else { continue }
            let key = Edge(source: link.source, target: link.target, kind: .semantic(predicate), strength: 0, sources: []).id
            if let reviewed = links[key] {
                links[key] = Edge(source: reviewed.source, target: reviewed.target, kind: reviewed.kind,
                                  strength: max(reviewed.strength, link.strength),
                                  sources: KnowledgeRelationship.combining(reviewed.sources, link.sources))
                links.removeValue(forKey: id)
            }
        }
        return Self(concepts: order.compactMap { mapped[$0] }, edges: edgeOrder.compactMap { links[$0] },
                    isPartial: isPartial, analysisPassages: analysisPassages, revision: revision)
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
        let d: Bool?
        /// The terms of a project's glossary note.
        let k: [IndexTerm]?
    }

    private struct IndexTerm: Decodable {
        let t: String
        let x: String?
        let g: String?
        let h: String?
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
        enum Origin: Int { case passage, tag, glossary }

        var title: String
        var origin: Origin
        var sources: [Source]
    }

    /// A topic a glossary files its terms under, such as "Deployment".
    private struct Topic {
        let title: String
        let source: Source
        var members: [String] = []
    }

    private final class Builder {
        private static let conceptLimit = 64
        private static let topicLimit = 16
        private static let evidenceLimit = 8
        private static let passageLimit = 4_000
        private static let textLimit = 1_200_000
        private static let glossaryEntry = try! NSRegularExpression(pattern:
            #"<dt id="(glossary-[^"]*)"><strong>([^<]+)</strong></dt>\s*<dd>([^<]*)</dd>"#)
        // Use explicit definition and subtype wording to find evidence in local prose.
        private static let definitionPatterns = [
            #"^(?:an?\s+)?(.+?)\s+is\s+a\s+(?:type|kind|class)\s+of\s+(?:an?\s+)?(.+?)(?:\s+(?:that|which|for)\s+.+)?[.!]?$"#,
            #"^an?\s+(.+?)\s+is\s+an?\s+(.+?)(?:\s+(?:that|which|for)\s+.+)?[.!]?$"#,
            #"^(.+?)[，,]?\s*是\s*一[种種類类]\s*(?:(?:用于|用於|用来|用來|能够|能夠|可以)[^，,。！？]+的)?(.+?)(?:[，,].+)?[。！.!]?$"#,
            #"^(?:an?\s+)?(.+?)\s+(?:is defined as|refers to)\s+\S"#,
            #"^(.+?)(?:是指|指的是|定义为|定義為)\s*\S"#,
        ].map { try! NSRegularExpression(pattern: $0, options: .caseInsensitive) }
        private static let inferredLabel = try! NSRegularExpression(pattern:
            #"^[\p{L}\p{N}][\p{L}\p{M}\p{N} +#_/-]*$"#)
        private static let incidentalLabel = try! NSRegularExpression(pattern:
            #"^(?:(?:this|that|these|those|it|they|we|you|there|example|next step|introduction|overview|chapter|section)\b|本章|本文|本节|例如|比如|首先|接下来|这[个种些]|那[个种些]|我们的|概述|示例|将)|\b(?:and|or|is|are|was|were)\b|[把被它他她其]|[一本该此]章|一节"#,
            options: .caseInsensitive)

        private let index: [IndexEntry]
        private let directory: URL
        private let projectFiles: Bool
        private let sentences = NLTokenizer(unit: .sentence)
        private var candidates: [String: Candidate] = [:]
        private var hierarchy: [Pair: Evidence] = [:]
        private var passages: [Source] = []
        private var chapterSources: [Source] = []
        private var headingTerms: [Location: String] = [:]
        private var topics: [String: Topic] = [:]
        private var glossaryChapters = Set<String>()
        private var isPartial: Bool

        init(index: [IndexEntry], directory: URL, projectFiles: Bool, isPartial: Bool) {
            self.index = index
            self.directory = directory
            self.projectFiles = projectFiles
            self.isPartial = isPartial
        }

        func build() throws -> BookKnowledgeMap {
            try indexPassages()
            try extractDefinitions()
            return try makeMap()
        }

        private func indexPassages() throws {
            var headingsByPage: [Int: [IndexEntry]] = [:]
            var remainingPages = 0
            for (number, entry) in index.enumerated() {
                if number.isMultiple(of: 256) { try Task.checkCancellation() }
                if let file = entry.f, !file.isEmpty, projectFiles || !Self.isGeneratedGlossary(entry) { remainingPages += 1 }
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
                if !projectFiles && Self.isGeneratedGlossary(entry) {
                    addGlossary(page)
                    continue
                }
                chapterSources.append(page)
                for (tagIndex, tag) in (entry.g ?? []).enumerated() {
                    let source = Source(id: "\(chapter)#tag:\(tagIndex)", chapter: chapter,
                                        chapterTitle: entry.t, anchor: nil, heading: nil, excerpt: "#\(tag)")
                    record(tag, source: source, origin: .tag)
                }
                if let terms = entry.k, !terms.isEmpty {
                    // A glossary note's own text is its terms; scanning it as
                    // prose would count every term as mentioned there.
                    remainingPages -= 1
                    addTerms(terms, page: page)
                    continue
                }
                if projectFiles && (chapter as NSString).lastPathComponent.caseInsensitiveCompare("SUMMARY.md") == .orderedSame {
                    // The outline lists every chapter title; as prose it would
                    // count each term once more and crowd out real passages.
                    remainingPages -= 1
                    continue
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
                for heading in headings {
                    headingTerms[Location(chapter: chapter, anchor: heading.h)] =
                        heading.t.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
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
                    guard snippet.count >= (heading?.d == true ? 2 : 8),
                          seenExcerpts.insert(snippet.lowercased()).inserted else { continue }
                    guard passages.count < limit else { isPartial = true; return }
                    let source = Source(id: "\(page.chapter)#\(range.lowerBound):\(ordinal):\(chunk)", chapter: page.chapter,
                                        chapterTitle: page.chapterTitle, anchor: heading?.h, heading: heading?.t, excerpt: snippet)
                    if let heading, heading.d == true, seenExcerpts.count == 1 {
                        record(heading.t, source: source, origin: .glossary)
                    }
                    passages.append(source)
                }
            }
        }

        /// The book's generated glossary page, which the build marks; older
        /// builds always named it glossary.html.
        private static func isGeneratedGlossary(_ entry: IndexEntry) -> Bool {
            entry.d == true || entry.f == "glossary.html"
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
                record(title, source: source, origin: .glossary)
                if passages.count < Self.passageLimit { passages.append(source) }
            }
        }

        private func addTerms(_ terms: [IndexTerm], page: Source) {
            glossaryChapters.insert(page.chapter)
            for (number, term) in terms.enumerated() {
                let title = term.t.trimmingCharacters(in: .whitespacesAndNewlines)
                let definition = (term.x ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
                let separator = title.unicodeScalars.contains(where: BookKnowledgeMap.isCJK) ? "：" : ": "
                let source = Source(id: "\(page.chapter)#term:\(number)", chapter: page.chapter,
                                    chapterTitle: page.chapterTitle, anchor: term.h, heading: term.g ?? title,
                                    excerpt: definition.isEmpty ? title : String((title + separator + definition).prefix(320)))
                record(title, source: source, origin: .glossary)
                if passages.count < Self.passageLimit { passages.append(source) }
                guard let group = term.g?.trimmingCharacters(in: .whitespacesAndNewlines), !group.isEmpty,
                      group.count <= 64 else { continue }
                let key = group.lowercased()
                if topics[key] == nil {
                    topics[key] = Topic(title: group, source: Source(id: "\(page.chapter)#topic:\(key)", chapter: page.chapter,
                                                                    chapterTitle: page.chapterTitle, anchor: term.h,
                                                                    heading: group, excerpt: group))
                }
                topics[key]?.members.append(title.lowercased())
            }
        }

        private func decodeEscapedText(_ text: String) -> String {
            text.replacingOccurrences(of: "&lt;", with: "<").replacingOccurrences(of: "&gt;", with: ">")
                .replacingOccurrences(of: "&#39;", with: "'").replacingOccurrences(of: "&#34;", with: "\"")
                .replacingOccurrences(of: "&amp;", with: "&")
        }

        private func record(_ label: String, source: Source, origin: Candidate.Origin) {
            let title = label.trimmingCharacters(in: .whitespacesAndNewlines)
            let key = title.lowercased()
            guard title.count <= 64, title.unicodeScalars.contains(where: CharacterSet.letters.contains) else { return }
            var candidate = candidates[key, default: Candidate(title: title, origin: origin, sources: [])]
            if origin.rawValue > candidate.origin.rawValue {
                candidate.title = title
                candidate.origin = origin
                candidate.sources = [source] + candidate.sources.filter { $0 != source }.prefix(Self.evidenceLimit - 1)
            } else if candidate.sources.count < Self.evidenceLimit && !candidate.sources.contains(source) {
                candidate.sources.append(source)
            }
            candidates[key] = candidate
        }

        private func extractDefinitions() throws {
            for (index, passage) in passages.enumerated() {
                if index.isMultiple(of: 32) { try Task.checkCancellation() }
                let text = passage.excerpt
                guard text.last != "?" && text.last != "？" else { continue }
                let range = NSRange(text.startIndex..<text.endIndex, in: text)
                for expression in Self.definitionPatterns {
                    guard let match = expression.firstMatch(in: text, range: range),
                          let span = Range(match.range(at: 1), in: text),
                          let subject = inferredTitle(text[span]) else { continue }
                    record(subject, source: passage, origin: .passage)
                    if match.numberOfRanges > 2, let span = Range(match.range(at: 2), in: text),
                       let superclass = inferredTitle(text[span]), subject.lowercased() != superclass.lowercased() {
                        record(superclass, source: passage, origin: .passage)
                        let pair = Pair(first: subject.lowercased(), second: superclass.lowercased())
                        hierarchy[pair, default: Evidence()].record(passage, limit: Self.evidenceLimit)
                    }
                    break
                }
            }
        }

        private func inferredTitle(_ label: Substring) -> String? {
            let title = label.trimmingCharacters(in: .whitespacesAndNewlines)
            let range = NSRange(title.startIndex..<title.endIndex, in: title)
            guard (2...40).contains(title.count), title.split(whereSeparator: \.isWhitespace).count <= 6,
                  title.unicodeScalars.contains(where: CharacterSet.letters.contains),
                  Self.inferredLabel.firstMatch(in: title, range: range) != nil,
                  Self.incidentalLabel.firstMatch(in: title, range: range) == nil else { return nil }
            return title
        }

        private func makeMap() throws -> BookKnowledgeMap {
            try Task.checkCancellation()
            let topicBudget = min(topics.count, Self.topicLimit)
            let termLimit = Self.conceptLimit - topicBudget
            let mentions = try glossaryMentions(over: termLimit)
            var selected = Array(candidates.sorted { lhs, rhs in
                if lhs.value.origin != rhs.value.origin { return lhs.value.origin.rawValue > rhs.value.origin.rawValue }
                let left = mentions[lhs.key, default: 0], right = mentions[rhs.key, default: 0]
                if left != right { return left > right }
                if lhs.value.sources.count != rhs.value.sources.count {
                    return lhs.value.sources.count > rhs.value.sources.count
                }
                return lhs.key < rhs.key
            }.prefix(termLimit))
            // The topics that file the chosen terms give the Graph its outline.
            let chosen = Set(selected.map(\.key))
            var shownTopics: [(key: String, topic: Topic, count: Int)] = []
            for (key, topic) in topics {
                let count = topic.members.filter { chosen.contains($0) }.count
                if count > 0 { shownTopics.append((key: key, topic: topic, count: count)) }
            }
            shownTopics.sort { $0.count == $1.count ? $0.key < $1.key : $0.count > $1.count }
            shownTopics = Array(shownTopics.prefix(topicBudget))
            for topic in shownTopics where !chosen.contains(topic.key) {
                let hub = Candidate(title: topic.topic.title, origin: .glossary, sources: [topic.topic.source])
                selected.append((key: topic.key, value: hub))
            }
            var occurrences = Dictionary(uniqueKeysWithValues: selected.map { ($0.key, $0.value.sources) })
            var prose: [String: Int] = [:]
            for (index, passage) in passages.enumerated() {
                if index.isMultiple(of: 16) { try Task.checkCancellation() }
                let text = passage.excerpt.lowercased()
                let isProse = !glossaryChapters.contains(passage.chapter)
                for (key, _) in selected where BookKnowledgeMap.containsTerm(key, in: text) {
                    if isProse { prose[key, default: 0] += 1 }
                    guard let sources = occurrences[key], sources.count < Self.evidenceLimit,
                          !sources.contains(passage) else { continue }
                    occurrences[key, default: []].append(passage)
                }
            }
            let topicKeys = Set(shownTopics.map(\.key))
            let concepts = selected.map { key, term in
                Concept(id: BookKnowledgeMap.conceptID(key), title: term.title, kind: .concept,
                        sources: occurrences[key] ?? term.sources, mentions: prose[key, default: 0],
                        isTopic: topicKeys.contains(key))
            }
            let documents = chapterSources.map {
                Concept(id: documentID($0.chapter), title: $0.chapterTitle, kind: .document, sources: [$0])
            }
            let ids = Set((concepts + documents).map(\.id))
            var edges: [Edge] = []
            for topic in shownTopics {
                for member in Set(topic.topic.members) where member != topic.key && chosen.contains(member) {
                    let evidence = candidates[member]?.sources.first { glossaryChapters.contains($0.chapter) }
                    edges.append(Edge(source: BookKnowledgeMap.conceptID(member), target: BookKnowledgeMap.conceptID(topic.key),
                                      kind: .ontology(.partOf), strength: 1, sources: evidence.map { [$0] } ?? []))
                }
            }
            for (pair, evidence) in hierarchy {
                let first = BookKnowledgeMap.conceptID(pair.first), second = BookKnowledgeMap.conceptID(pair.second)
                guard ids.contains(first), ids.contains(second) else { continue }
                edges.append(Edge(source: first, target: second, kind: .ontology(.isA),
                                  strength: Double(evidence.mentions), sources: evidence.sources))
            }
            for concept in concepts {
                let byChapter = Dictionary(grouping: concept.sources, by: \.chapter)
                for (chapter, sources) in byChapter where ids.contains(documentID(chapter)) {
                    edges.append(Edge(source: documentID(chapter), target: concept.id, kind: .contains,
                                      strength: Double(sources.count), sources: sources))
                }
            }
            edges.append(contentsOf: try references(limitedTo: ids))
            let priorities: [Edge.Kind: Int] = [.reference: 0, .ontology(.isA): 1, .ontology(.partOf): 1, .contains: 2]
            edges.sort {
                if $0.kind != $1.kind { return priorities[$0.kind, default: 0] < priorities[$1.kind, default: 0] }
                if $0.strength != $1.strength { return $0.strength > $1.strength }
                return $0.id < $1.id
            }

            return BookKnowledgeMap(concepts: concepts + documents, edges: edges, isPartial: isPartial,
                                    analysisPassages: passages)
        }

        /// How many passages of the book's prose name each glossary term, when
        /// the glossary has more terms than the Graph shows.
        ///
        /// A passage that says 金丝雀部署 counts for that term, not also for
        /// 部署: longer terms are matched first and taken out of the text. A
        /// single CJK character matches inside too many words to count.
        private func glossaryMentions(over limit: Int) throws -> [String: Int] {
            var terms: [String] = []
            for (key, candidate) in candidates where candidate.origin == .glossary {
                if key.count > 1 || !key.unicodeScalars.contains(where: BookKnowledgeMap.isCJK) { terms.append(key) }
            }
            terms.sort { (left: String, right: String) -> Bool in
                left.count == right.count ? left < right : left.count > right.count
            }
            guard terms.count > limit else { return [:] }
            var mentions: [String: Int] = [:]
            for (index, passage) in passages.enumerated() where !glossaryChapters.contains(passage.chapter) {
                if index.isMultiple(of: 16) { try Task.checkCancellation() }
                var text = passage.excerpt.lowercased()
                for term in terms where BookKnowledgeMap.containsTerm(term, in: text) {
                    mentions[term, default: 0] += 1
                    text = text.replacingOccurrences(of: term, with: "\u{1}")
                }
            }
            return mentions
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
            if let anchor, let term = headingTerms[Location(chapter: chapter, anchor: anchor)],
               ids.contains(BookKnowledgeMap.conceptID(term)) { return BookKnowledgeMap.conceptID(term) }
            return documentID(chapter)
        }

        private func documentID(_ path: String) -> String { "document:\(path)" }
    }

    static func isCJK(_ scalar: Unicode.Scalar) -> Bool {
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
