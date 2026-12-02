import Foundation

struct KnowledgeRelationship: Codable, Equatable, Sendable {
    enum Origin: String, Codable, Sendable { case local, ai }

    struct Key: Hashable, Sendable {
        let subject: String
        let predicate: KnowledgePredicate
        let object: String

        init(_ subject: String, _ predicate: KnowledgePredicate, _ object: String) {
            let left = subject.lowercased(), right = object.lowercased()
            let ordered = predicate.isDirected || left < right
            self.subject = ordered ? left : right
            self.predicate = predicate
            self.object = ordered ? right : left
        }

        var isReflexive: Bool { subject == object }
    }

    let subject: String
    let predicate: KnowledgePredicate
    let object: String
    let sources: [BookKnowledgeMap.Source]
    let origin: Origin

    init(subject: String, predicate: KnowledgePredicate, object: String,
         sources: [BookKnowledgeMap.Source], origin: Origin = .ai) {
        self.subject = subject
        self.predicate = predicate
        self.object = object
        self.sources = sources
        self.origin = origin
    }

    var key: Key { Key(subject, predicate, object) }

    func withSources(_ sources: [BookKnowledgeMap.Source]) -> Self {
        Self(subject: subject, predicate: predicate, object: object, sources: sources, origin: origin)
    }

    static func grouped(_ relations: [KnowledgeSemanticRelation]) -> [Self] {
        var byKey: [Key: Self] = [:]
        var order: [Key] = []
        for relation in relations {
            let relationship = Self(subject: relation.subject, predicate: relation.predicate,
                                    object: relation.object, sources: [relation.evidence])
            let key = relationship.key
            if let previous = byKey[key] {
                byKey[key] = previous.withSources(Self.combining(previous.sources, relationship.sources))
            } else {
                order.append(key)
                byKey[key] = relationship
            }
        }
        return order.compactMap { byKey[$0] }
    }

    static func combining(_ first: [BookKnowledgeMap.Source], _ second: [BookKnowledgeMap.Source]) -> [BookKnowledgeMap.Source] {
        var seen = Set<Evidence>()
        return Array((first + second).filter { seen.insert(Evidence($0)).inserted }.prefix(8))
    }

    private struct Evidence: Hashable {
        let file: String
        let anchor: String?
        let quote: String

        init(_ source: BookKnowledgeMap.Source) {
            file = source.chapter
            anchor = source.anchor
            quote = source.excerpt
        }
    }
}

struct KnowledgeReview: Codable, Equatable, Sendable {
    enum Decision: String, Codable, Sendable { case accepted, rejected }

    struct Record: Codable, Equatable, Sendable {
        let relationship: KnowledgeRelationship
        let decision: Decision
    }

    struct Alias: Codable, Equatable, Identifiable, Sendable {
        let name: String
        let preferred: String

        var id: String { name.lowercased() }
    }

    struct Names {
        private let preferredByAlias: [String: String]
        private let aliasesByPreferred: [String: [String]]

        init(_ aliases: [Alias]) {
            var lookup: [String: String] = [:]
            var reverse: [String: [String]] = [:]
            for alias in aliases {
                lookup[alias.id] = alias.preferred
                reverse[alias.preferred.lowercased(), default: []].append(alias.name)
            }
            preferredByAlias = lookup
            aliasesByPreferred = reverse
        }

        var isEmpty: Bool { preferredByAlias.isEmpty }

        func preferred(_ label: String) -> String { preferredByAlias[label.lowercased()] ?? label }
        func aliases(for label: String) -> [String] { aliasesByPreferred[label.lowercased()] ?? [] }

        func key(for relationship: KnowledgeRelationship) -> KnowledgeRelationship.Key {
            KnowledgeRelationship.Key(preferred(relationship.subject), relationship.predicate, preferred(relationship.object))
        }
    }

    private(set) var records: [Record] = []
    private(set) var aliases: [Alias] = []

    var names: Names { Names(aliases) }

    mutating func decide(_ relationship: KnowledgeRelationship, as decision: Decision) {
        records.removeAll { $0.relationship.key == relationship.key }
        records.append(Record(relationship: relationship, decision: decision))
    }

    mutating func forget(_ key: KnowledgeRelationship.Key) {
        let names = self.names
        records.removeAll { names.key(for: $0.relationship) == key }
    }

    mutating func merge(_ name: String, into target: String) {
        let names = self.names
        let source = names.preferred(name)
        let preferred = names.preferred(target)
        guard source.lowercased() != preferred.lowercased() else { return }
        aliases = aliases.map { alias in
            alias.preferred.lowercased() == source.lowercased() ? Alias(name: alias.name, preferred: preferred) : alias
        }
        aliases.append(Alias(name: source, preferred: preferred))
    }

    mutating func separate(_ name: String) {
        aliases.removeAll { $0.id == name.lowercased() }
    }
}

struct KnowledgeReviewStore: Sendable {
    private struct Project: Codable, Equatable {
        let identity: FolderIdentity
        var review: KnowledgeReview
    }

    private let file: URL?

    init(file: URL? = nil) { self.file = file }

    func load(project root: URL) throws -> KnowledgeReview {
        let identity = try readerFolderIdentity(root)
        return try storage.read().first { $0.identity.matches(identity) }?.review ?? KnowledgeReview()
    }

    func update(project root: URL, _ change: (inout KnowledgeReview) -> Void) throws -> KnowledgeReview {
        let identity = try readerFolderIdentity(root)
        return try storage.update { projects in
            let index = projects.firstIndex { $0.identity.matches(identity) }
            var review = index.map { projects[$0].review } ?? KnowledgeReview()
            change(&review)
            let project = Project(identity: identity, review: review)
            if let index { projects[index] = project }
            else { projects.append(project) }
            return review
        }
    }

    private var storage: ReaderCollectionFile<Project> { ReaderCollectionFile(file: file, name: "KnowledgeReviews.json") }
}

struct KnowledgeReviewSnapshot: Sendable {
    enum Status: Equatable, Sendable { case suggested, needsReview, accepted, rejected }

    struct Entry: Identifiable, Sendable {
        let id: KnowledgeRelationship.Key
        let relationship: KnowledgeRelationship
        let status: Status
        let current: KnowledgeRelationship?
        let changed: [BookKnowledgeMap.Source]
    }

    let map: BookKnowledgeMap
    let entries: [Entry]

    init(map: BookKnowledgeMap, review: KnowledgeReview, suggestions: [KnowledgeRelationship]) {
        let names = review.names
        let passages = Dictionary(grouping: map.analysisPassages, by: Location.init)
        var proposals: [KnowledgeRelationship.Key: KnowledgeRelationship] = [:]
        var reviewed: [KnowledgeRelationship.Key: KnowledgeReview.Record] = [:]
        for proposal in suggestions {
            let key = names.key(for: proposal)
            guard !key.isReflexive else { continue }
            if proposals[key] == nil { proposals[key] = proposal }
        }
        for record in review.records {
            let key = names.key(for: record.relationship)
            if !key.isReflexive { reviewed[key] = record }
        }

        var accepted: [KnowledgeSemanticRelation] = []
        var rejected = Set<KnowledgeRelationship.Key>()
        var entries: [Entry] = []
        for (key, record) in reviewed {
            let relationship = record.relationship
            var current: [BookKnowledgeMap.Source] = []
            var changed: [BookKnowledgeMap.Source] = []
            for source in relationship.sources {
                if let matched = Self.verified(source, in: passages) { current.append(matched) }
                else { changed.append(source) }
            }
            if record.decision == .rejected {
                rejected.insert(key)
                let available = current.isEmpty ? nil : relationship.withSources(current)
                entries.append(Entry(id: key, relationship: relationship, status: .rejected,
                                     current: available, changed: changed))
                continue
            }
            if !current.isEmpty && relationship.origin == .ai {
                for source in current {
                    accepted.append(KnowledgeSemanticRelation(subject: relationship.subject, predicate: relationship.predicate,
                                                              object: relationship.object, evidence: source))
                }
            }
            if !changed.isEmpty || current.isEmpty {
                let proposal = proposals[key]
                let latest = proposal.map {
                    $0.key == relationship.key ? KnowledgeRelationship.combining($0.sources, current) : $0.sources
                } ?? current
                let candidate = latest.isEmpty ? nil : (proposal ?? relationship).withSources(latest)
                entries.append(Entry(id: key, relationship: relationship, status: .needsReview,
                                     current: candidate, changed: changed))
            } else {
                entries.append(Entry(id: key, relationship: relationship, status: .accepted,
                                     current: relationship.withSources(current), changed: []))
            }
        }
        for (key, proposal) in proposals where reviewed[key] == nil {
            entries.append(Entry(id: key, relationship: proposal, status: .suggested, current: proposal, changed: []))
        }
        self.entries = entries.sorted { lhs, rhs in
            let first = (lhs.id.subject, lhs.id.object, lhs.id.predicate.rawValue)
            let second = (rhs.id.subject, rhs.id.object, rhs.id.predicate.rawValue)
            return first < second
        }
        self.map = map.addingSemanticRelations(accepted).applying(names, excluding: rejected)
    }

    private struct Location: Hashable {
        let chapter: String
        let anchor: String?

        init(_ source: BookKnowledgeMap.Source) {
            chapter = source.chapter
            anchor = source.anchor
        }
    }

    private static func verified(_ source: BookKnowledgeMap.Source, in passages: [Location: [BookKnowledgeMap.Source]])
        -> BookKnowledgeMap.Source? {
        guard !source.excerpt.isEmpty, let candidates = passages[Location(source)] else { return nil }
        for passage in candidates {
            guard let quote = passage.excerpt.range(of: source.excerpt, options: .literal) else { continue }
            let offset = passage.excerpt.distance(from: passage.excerpt.startIndex, to: quote.lowerBound)
            return BookKnowledgeMap.Source(id: "\(passage.id)#quote:\(offset):\(source.excerpt.count)",
                                           chapter: passage.chapter, chapterTitle: passage.chapterTitle,
                                           anchor: passage.anchor, heading: passage.heading, excerpt: source.excerpt)
        }
        return nil
    }
}
