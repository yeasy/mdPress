import Compression
import Foundation
import SQLite3

/// Persistent SQLite FTS5 passage index for a folder knowledge base.
///
/// Passages are pre-tokenized with `BookPassageIndex.terms(_:)` before
/// indexing and queries with `BookPassageIndex.queryTerms(_:)`, so Chinese
/// and Japanese character-pair matching stays identical to `BookPassageIndex`
/// while index memory stays bounded by SQLite's page cache.
final class KnowledgeIndex: KnowledgeSQLiteStore, @unchecked Sendable {
    enum StorageMode: String, Codable, Sendable {
        /// Standard FTS5 table storing pre-tokenized term strings for fast updates and deletes.
        case standard
        /// Contentless FTS5 table (`content=''`) that omits stored term text to save disk space.
        case contentless
    }

    struct SourceRecord: Equatable, Sendable {
        let id: String
        let path: String
        let title: String
        let contentHash: String
        let kind: String
        let status: String
        let language: String?
        let indexedAt: Date

        init(id: String, path: String, title: String, contentHash: String, kind: String,
             status: String = "ok", language: String? = nil, indexedAt: Date = Date()) {
            self.id = id
            self.path = path
            self.title = title
            self.contentHash = contentHash
            self.kind = kind
            self.status = status
            self.language = language
            self.indexedAt = indexedAt
        }
    }

    struct SourceSummary: Equatable, Sendable {
        let id: String
        let path: String
        let title: String
        let contentHash: String
        let kind: String
        let status: String
        let language: String?
        let indexedAt: Date
    }

    struct IndexedPassage: Equatable, Sendable {
        let ordinal: Int
        let heading: String?
        let anchor: String?
        let page: Int?
        let startByte: Int
        let endByte: Int
        let text: String
    }

    struct Stats: Equatable, Sendable {
        let sourceCount: Int
        let passageCount: Int
        let databaseBytes: Int64
        let storageMode: StorageMode
    }

    enum Issue: LocalizedError, KnowledgeSQLiteIssue {
        case openFailed(String)
        case sqlFailed(String)
        case compressionFailed

        var errorDescription: String? {
            switch self {
            case .openFailed(let message): "Could not open knowledge index: \(message)"
            case .sqlFailed(let message): "Knowledge index query failed: \(message)"
            case .compressionFailed: "Could not compress or decompress knowledge index text."
            }
        }
    }

    private static let schemaVersion: Int32 = 1
    private static let maxQueryTerms = 24
    private static let candidateLimit = 200
    private static let textCacheLimit = 64

    let databaseURL: URL
    let storageMode: StorageMode

    private let writerQueue: DispatchQueue
    private let readerQueue: DispatchQueue
    private var writerDB: OpaquePointer?
    private var readerDB: OpaquePointer?
    private var textCache: [String: Data] = [:]
    private var textCacheOrder: [String] = []

    init(databaseURL: URL, storageMode: StorageMode = .standard) throws {
        self.databaseURL = databaseURL
        self.writerQueue = DispatchQueue(label: "io.github.yeasy.mdpress.kb.index.writer", qos: .utility)
        self.readerQueue = DispatchQueue(label: "io.github.yeasy.mdpress.kb.index.reader", qos: .userInitiated)

        try FileManager.default.createDirectory(at: databaseURL.deletingLastPathComponent(),
                                                withIntermediateDirectories: true)

        var writer: OpaquePointer?
        let writeFlags = SQLITE_OPEN_READWRITE | SQLITE_OPEN_CREATE | SQLITE_OPEN_FULLMUTEX
        guard sqlite3_open_v2(databaseURL.path, &writer, writeFlags, nil) == SQLITE_OK, let writer else {
            let message = writer.flatMap { String(cString: sqlite3_errmsg($0)) } ?? "unknown error"
            if let writer { sqlite3_close(writer) }
            throw Issue.openFailed(message)
        }
        self.writerDB = writer

        do {
            try Self.configureConnection(writer, cacheKiB: 32_000)
            let resolvedMode = try Self.initializeSchema(writer, requestedMode: storageMode)
            self.storageMode = resolvedMode

            var reader: OpaquePointer?
            let readFlags = SQLITE_OPEN_READONLY | SQLITE_OPEN_FULLMUTEX
            guard sqlite3_open_v2(databaseURL.path, &reader, readFlags, nil) == SQLITE_OK, let reader else {
                let message = reader.flatMap { String(cString: sqlite3_errmsg($0)) } ?? "unknown error"
                if let reader { sqlite3_close(reader) }
                throw Issue.openFailed(message)
            }
            try Self.configureConnection(reader, cacheKiB: 64_000)
            self.readerDB = reader
        } catch {
            if let reader = readerDB { sqlite3_close(reader) }
            readerDB = nil
            sqlite3_close(writer)
            writerDB = nil
            throw error
        }
    }

    deinit {
        if let reader = readerDB { sqlite3_close(reader) }
        if let writer = writerDB { sqlite3_close(writer) }
    }

    // MARK: - Indexing

    func upsert(source: SourceRecord, text: String, passages: [IndexedPassage]? = nil) throws {
        let prepared = Self.prepare(source: source, text: text, passages: passages)
        try writerQueue.sync {
            guard let db = writerDB else { throw Issue.openFailed("database closed") }
            try Self.transaction(db) {
                try upsertPrepared(prepared, in: db)
            }
        }
        invalidateCache(for: [source.id])
    }

    func upsertBatch(_ items: [(source: SourceRecord, text: String)]) throws {
        guard !items.isEmpty else { return }
        let prepared = items.map { Self.prepare(source: $0.source, text: $0.text, passages: nil) }
        try writerQueue.sync {
            guard let db = writerDB else { throw Issue.openFailed("database closed") }
            try Self.transaction(db) {
                for item in prepared {
                    try upsertPrepared(item, in: db)
                }
            }
        }
        invalidateCache(for: items.map(\.source.id))
    }

    func remove(sourceID: String) throws {
        try writerQueue.sync {
            guard let db = writerDB else { throw Issue.openFailed("database closed") }
            try Self.transaction(db) {
                try deleteSourcePassages(sourceID: sourceID, in: db)
                try Self.run(db, "DELETE FROM artifact_refs WHERE source_id = ?;") { stmt in
                    Self.bindText(stmt, 1, sourceID)
                }
                try Self.run(db, "DELETE FROM sources WHERE id = ?;") { stmt in
                    Self.bindText(stmt, 1, sourceID)
                }
            }
        }
        invalidateCache(for: [sourceID])
    }

    func updatePath(sourceID: String, path: String, title: String? = nil) throws {
        try writerQueue.sync {
            guard let db = writerDB else { throw Issue.openFailed("database closed") }
            if let title {
                try Self.run(db, "UPDATE sources SET path = ?, title = ? WHERE id = ?;") { stmt in
                    Self.bindText(stmt, 1, path)
                    Self.bindText(stmt, 2, title)
                    Self.bindText(stmt, 3, sourceID)
                }
            } else {
                try Self.run(db, "UPDATE sources SET path = ? WHERE id = ?;") { stmt in
                    Self.bindText(stmt, 1, path)
                    Self.bindText(stmt, 2, sourceID)
                }
            }
        }
    }

    func setArtifactRefs(artifactPath: String, sourceIDs: [String]) throws {
        let unique = Array(Set(sourceIDs)).sorted()
        try writerQueue.sync {
            guard let db = writerDB else { throw Issue.openFailed("database closed") }
            try Self.transaction(db) {
                try Self.run(db, "DELETE FROM artifact_refs WHERE artifact_path = ?;") { stmt in
                    Self.bindText(stmt, 1, artifactPath)
                }
                for sourceID in unique {
                    try Self.run(db, "INSERT OR IGNORE INTO artifact_refs(artifact_path, source_id) VALUES(?, ?);") { stmt in
                        Self.bindText(stmt, 1, artifactPath)
                        Self.bindText(stmt, 2, sourceID)
                    }
                }
            }
        }
    }

    func artifactsReferencing(sourceID: String) throws -> [String] {
        try readerQueue.sync {
            guard let db = readerDB else { throw Issue.openFailed("database closed") }
            var results: [String] = []
            try Self.query(db, "SELECT artifact_path FROM artifact_refs WHERE source_id = ? ORDER BY artifact_path;") { stmt in
                Self.bindText(stmt, 1, sourceID)
            } row: { stmt in
                if let path = Self.columnText(stmt, 0) { results.append(path) }
            }
            return results
        }
    }

    // MARK: - Queries

    /// The texts this folder has in several languages.
    func versions() throws -> KnowledgeVersions {
        KnowledgeVersions(try allSources().filter { $0.status == "ok" || $0.status == "partialOCR" })
    }

    /// Passages, from one language of each text: a search for a name both
    /// languages use would list everything twice.
    func searchVersions(_ query: String, sourceIDs: [String]? = nil, limit: Int) throws -> [BookPassageIndex.Match] {
        let versions = try versions()
        guard !versions.groups.isEmpty else { return try search(query, sourceIDs: sourceIDs, limit: limit) }
        let found = try search(query, sourceIDs: sourceIDs, limit: limit * 2)
        return Array(versions.keepingOne(of: found, preferred: KnowledgeVersions.language(for: query)) { $0.passage.sourceID ?? "" }
            .prefix(limit))
    }

    func source(id: String) throws -> SourceSummary? {
        try readerQueue.sync {
            guard let db = readerDB else { throw Issue.openFailed("database closed") }
            var found: SourceSummary?
            try Self.query(db, """
                SELECT id, path, title, content_hash, kind, status, language, indexed_at
                FROM sources WHERE id = ? LIMIT 1;
                """) { stmt in
                Self.bindText(stmt, 1, id)
            } row: { stmt in
                found = Self.decodeSummary(stmt)
            }
            return found
        }
    }

    func allSources() throws -> [SourceSummary] {
        try readerQueue.sync {
            guard let db = readerDB else { throw Issue.openFailed("database closed") }
            var list: [SourceSummary] = []
            try Self.query(db, """
                SELECT id, path, title, content_hash, kind, status, language, indexed_at
                FROM sources ORDER BY path;
                """) { _ in
            } row: { stmt in
                list.append(Self.decodeSummary(stmt))
            }
            return list
        }
    }

    func dominantLanguage() throws -> String? {
        try readerQueue.sync {
            guard let db = readerDB else { throw Issue.openFailed("database closed") }
            var found: String?
            try Self.query(db, """
                SELECT language FROM sources
                WHERE language IS NOT NULL AND language != ''
                GROUP BY language
                ORDER BY COUNT(*) DESC, language ASC
                LIMIT 1;
                """) { _ in
            } row: { stmt in
                found = Self.columnText(stmt, 0)
            }
            return found
        }
    }

    func stats() throws -> Stats {
        try readerQueue.sync {
            guard let db = readerDB else { throw Issue.openFailed("database closed") }
            var sourceCount = 0
            var passageCount = 0
            try Self.query(db, "SELECT COUNT(*) FROM sources;") { _ in } row: { stmt in
                sourceCount = Int(sqlite3_column_int64(stmt, 0))
            }
            try Self.query(db, "SELECT COUNT(*) FROM passages;") { _ in } row: { stmt in
                passageCount = Int(sqlite3_column_int64(stmt, 0))
            }
            let fm = FileManager.default
            var bytes: Int64 = 0
            for suffix in ["", "-wal", "-shm"] {
                let path = databaseURL.path + suffix
                if let attrs = try? fm.attributesOfItem(atPath: path), let size = attrs[.size] as? NSNumber {
                    bytes += size.int64Value
                }
            }
            return Stats(sourceCount: sourceCount, passageCount: passageCount,
                         databaseBytes: bytes, storageMode: storageMode)
        }
    }

    /// Searches indexed passages using FTS5 BM25 (heading weight 2.0, body weight 1.0),
    /// using `fts5vocab` document frequencies to prioritize high-IDF terms and keep
    /// long CJK OR queries well under the 100 ms p95 latency target at 300k+ passages.
    func search(_ query: String, sourceIDs: [String]? = nil, limit: Int = 8) throws -> [BookPassageIndex.Match] {
        let queryWords = Self.budgetedQueryTerms(for: query)
        guard !queryWords.isEmpty, limit > 0 else { return [] }

        struct Candidate {
            let rowid: Int
            let sourceID: String
            let path: String
            let title: String
            let heading: String?
            let anchor: String?
            let page: Int?
            let startByte: Int
            let endByte: Int
            let score: Double
        }

        let candidates: [Candidate] = try readerQueue.sync {
            guard let db = readerDB else { throw Issue.openFailed("database closed") }
            let filterIDs = sourceIDs?.isEmpty == false ? sourceIDs : nil

            // 1. Fetch exact document frequency for each query term from fts5vocab (< 0.2 ms).
            var totalDocs = 0
            try Self.query(db, "SELECT COUNT(*) FROM passages;") { _ in } row: { stmt in
                totalDocs = Int(sqlite3_column_int64(stmt, 0))
            }
            guard totalDocs > 0 else { return [] }

            let dfPlaceholders = Array(repeating: "?", count: queryWords.count).joined(separator: ", ")
            var docFreqs: [String: Int] = [:]
            try Self.query(db, "SELECT term, doc FROM passage_vocab WHERE term IN (\(dfPlaceholders));") { stmt in
                for (index, term) in queryWords.enumerated() {
                    Self.bindText(stmt, Int32(index + 1), term)
                }
            } row: { stmt in
                if let term = Self.columnText(stmt, 0) {
                    docFreqs[term] = Int(sqlite3_column_int64(stmt, 1))
                }
            }

            // Keep only terms that actually exist in the index, ordered rarest (highest IDF) first.
            let present = queryWords.compactMap { term -> (term: String, df: Int)? in
                guard let df = docFreqs[term], df > 0 else { return nil }
                return (term, df)
            }.sorted { lhs, rhs in
                if lhs.df != rhs.df { return lhs.df < rhs.df }
                return lhs.term.count > rhs.term.count
            }
            guard !present.isEmpty else { return [] }

            func runFTS(expression: String, maxRows: Int) throws -> [Candidate] {
                var sql = """
                    SELECT p.rowid, p.source_id, s.path, s.title, p.heading, p.anchor, p.page,
                           p.start_byte, p.end_byte, bm25(passage_fts, 2.0, 1.0) AS score
                    FROM passage_fts
                    JOIN passages p ON p.rowid = passage_fts.rowid
                    JOIN sources s ON s.id = p.source_id
                    WHERE passage_fts MATCH ?
                    """
                if let filterIDs {
                    let placeholders = Array(repeating: "?", count: filterIDs.count).joined(separator: ", ")
                    sql += " AND p.source_id IN (\(placeholders))"
                }
                sql += " ORDER BY score ASC, p.rowid ASC LIMIT ?;"

                var rows: [Candidate] = []
                try Self.query(db, sql) { stmt in
                    Self.bindText(stmt, 1, expression)
                    var param: Int32 = 2
                    if let filterIDs {
                        for id in filterIDs {
                            Self.bindText(stmt, param, id)
                            param += 1
                        }
                    }
                    sqlite3_bind_int(stmt, param, Int32(maxRows))
                } row: { stmt in
                    let page: Int? = sqlite3_column_type(stmt, 6) == SQLITE_NULL ? nil : Int(sqlite3_column_int(stmt, 6))
                    rows.append(Candidate(
                        rowid: Int(sqlite3_column_int64(stmt, 0)),
                        sourceID: Self.columnText(stmt, 1) ?? "",
                        path: Self.columnText(stmt, 2) ?? "",
                        title: Self.columnText(stmt, 3) ?? "",
                        heading: Self.columnText(stmt, 4),
                        anchor: Self.columnText(stmt, 5),
                        page: page,
                        startByte: Int(sqlite3_column_int64(stmt, 7)),
                        endByte: Int(sqlite3_column_int64(stmt, 8)),
                        score: sqlite3_column_double(stmt, 9)
                    ))
                }
                return rows
            }

            // 2. Fast conjunctive phase on the rarest terms when multiple terms are present.
            // Intersecting rare posting lists avoids scanning hundreds of thousands of common-term hits.
            var collected: [Candidate] = []
            var seenRowIDs = Set<Int>()
            let maxDfForOR = max(50, totalDocs / 5) // drop terms appearing in > 20% of all passages from OR expansion

            if present.count >= 2 && totalDocs >= 1_000 {
                // Try pairing the rarest distinctive terms with AND first.
                let anchorCount = min(present.count, 3)
                let conjExpr = present.prefix(anchorCount).map { Self.ftsLiteral($0.term) }.joined(separator: " AND ")
                let conjHits = try runFTS(expression: conjExpr, maxRows: Self.candidateLimit)
                for hit in conjHits where seenRowIDs.insert(hit.rowid).inserted {
                    collected.append(hit)
                }
                if collected.count < limit && anchorCount == 3 {
                    let pairExpr = present.prefix(2).map { Self.ftsLiteral($0.term) }.joined(separator: " AND ")
                    let pairHits = try runFTS(expression: pairExpr, maxRows: Self.candidateLimit)
                    for hit in pairHits where seenRowIDs.insert(hit.rowid).inserted {
                        collected.append(hit)
                    }
                }
            }

            // 3. Disjunctive fallback on high-IDF terms (capped to avoid full-corpus scans).
            if collected.count < limit {
                var disjTerms = present.filter { $0.df <= maxDfForOR }
                if disjTerms.isEmpty {
                    // All query terms are ubiquitous; keep only the rarest few so query stays bounded.
                    disjTerms = Array(present.prefix(3))
                } else {
                    disjTerms = Array(disjTerms.prefix(8))
                }
                let disjExpr = disjTerms.map { Self.ftsLiteral($0.term) }.joined(separator: " OR ")
                let disjHits = try runFTS(expression: disjExpr, maxRows: Self.candidateLimit)
                for hit in disjHits where seenRowIDs.insert(hit.rowid).inserted {
                    collected.append(hit)
                }
            }

            collected.sort { lhs, rhs in
                if lhs.score != rhs.score { return lhs.score < rhs.score }
                return lhs.rowid < rhs.rowid
            }
            return Array(collected.prefix(Self.candidateLimit))
        }

        // FTS5 bm25() returns negative scores where more negative is more relevant.
        guard let best = candidates.first?.score, best < 0 else { return [] }
        let threshold = best * 0.3

        var filtered: [Candidate] = []
        var perSection: [String: Int] = [:]
        for candidate in candidates where candidate.score <= threshold {
            let section: String
            if let page = candidate.page, page > 0 {
                section = "\(candidate.sourceID)#page=\(page)"
            } else {
                section = "\(candidate.sourceID)#\(candidate.anchor ?? "")"
            }
            guard perSection[section, default: 0] < 2 else { continue }
            perSection[section, default: 0] += 1
            filtered.append(candidate)
        }

        // Balance results across sources so one long document does not crowd out others.
        let uniqueSources = Set(filtered.map(\.sourceID))
        let share = uniqueSources.count > 1 ? max(2, (limit + uniqueSources.count - 1) / uniqueSources.count) : limit
        var chosen: [Candidate] = []
        var perSource: [String: Int] = [:]
        var chosenIDs = Set<Int>()
        for candidate in filtered where chosen.count < limit && perSource[candidate.sourceID, default: 0] < share {
            perSource[candidate.sourceID, default: 0] += 1
            chosen.append(candidate)
            chosenIDs.insert(candidate.rowid)
        }
        for candidate in filtered where chosen.count < limit && !chosenIDs.contains(candidate.rowid) {
            chosen.append(candidate)
            chosenIDs.insert(candidate.rowid)
        }
        let order = Dictionary(uniqueKeysWithValues: filtered.enumerated().map { ($0.element.rowid, $0.offset) })
        chosen.sort { order[$0.rowid, default: 0] < order[$1.rowid, default: 0] }

        // Decompress text only for the sources that made the final shortlist.
        let neededSources = Array(Set(chosen.map(\.sourceID)))
        let texts = try loadTexts(for: neededSources)
        let wordSet = Set(queryWords)

        return chosen.compactMap { candidate in
            guard let utf8 = texts[candidate.sourceID],
                  let text = Self.sliceUTF8(utf8, start: candidate.startByte, end: candidate.endByte),
                  !text.isEmpty else { return nil }
            let passage = BookPassageIndex.Passage(
                id: candidate.rowid,
                chapter: candidate.path,
                chapterTitle: candidate.title,
                anchor: candidate.anchor,
                heading: candidate.heading,
                text: text,
                book: nil,
                page: candidate.page,
                sourceID: candidate.sourceID
            )
            return BookPassageIndex.Match(passage: passage, quote: BookPassageIndex.quote(in: text, for: wordSet))
        }
    }

    /// Share of query terms covered by the matched passages (used to decide when to expand queries).
    func coverage(of query: String, in matches: [BookPassageIndex.Match]) -> Double {
        let words = Set(BookPassageIndex.queryTerms(query)).subtracting(BookPassageIndex.stopWords)
        guard !words.isEmpty else { return 0 }
        var matchedTerms = Set<String>()
        for match in matches {
            matchedTerms.formUnion(BookPassageIndex.terms(match.passage.text))
            if let heading = match.passage.heading {
                matchedTerms.formUnion(BookPassageIndex.terms(heading))
            }
            matchedTerms.formUnion(BookPassageIndex.terms(match.passage.chapterTitle))
        }
        let covered = words.intersection(matchedTerms)
        return Double(covered.count) / Double(words.count)
    }

    func passages(forSource sourceID: String, limit: Int? = nil) throws -> [BookPassageIndex.Passage] {
        let rows: [(rowid: Int, path: String, title: String, heading: String?, anchor: String?, page: Int?, start: Int, end: Int)] =
        try readerQueue.sync {
            guard let db = readerDB else { throw Issue.openFailed("database closed") }
            var sql = """
                SELECT p.rowid, s.path, s.title, p.heading, p.anchor, p.page, p.start_byte, p.end_byte
                FROM passages p
                JOIN sources s ON s.id = p.source_id
                WHERE p.source_id = ?
                ORDER BY p.ordinal ASC
                """
            if limit != nil { sql += " LIMIT ?" }
            sql += ";"
            var result: [(Int, String, String, String?, String?, Int?, Int, Int)] = []
            try Self.query(db, sql) { stmt in
                Self.bindText(stmt, 1, sourceID)
                if let limit { sqlite3_bind_int(stmt, 2, Int32(limit)) }
            } row: { stmt in
                let page: Int? = sqlite3_column_type(stmt, 5) == SQLITE_NULL ? nil : Int(sqlite3_column_int(stmt, 5))
                result.append((
                    Int(sqlite3_column_int64(stmt, 0)),
                    Self.columnText(stmt, 1) ?? "",
                    Self.columnText(stmt, 2) ?? "",
                    Self.columnText(stmt, 3),
                    Self.columnText(stmt, 4),
                    page,
                    Int(sqlite3_column_int64(stmt, 6)),
                    Int(sqlite3_column_int64(stmt, 7))
                ))
            }
            return result
        }
        let texts = try loadTexts(for: [sourceID])
        guard let utf8 = texts[sourceID] else { return [] }
        return rows.compactMap { row in
            guard let text = Self.sliceUTF8(utf8, start: row.start, end: row.end) else { return nil }
            return BookPassageIndex.Passage(
                id: row.rowid, chapter: row.path, chapterTitle: row.title,
                anchor: row.anchor, heading: row.heading, text: text,
                book: nil, page: row.page, sourceID: sourceID
            )
        }
    }

    // MARK: - Internal SQLite Helpers

    private struct PreparedSource {
        let source: SourceRecord
        let compressedText: Data
        let passages: [(passage: IndexedPassage, headingTerms: String, bodyTerms: String)]
    }

    private static func prepare(source: SourceRecord, text: String, passages: [IndexedPassage]?) -> PreparedSource {
        let normalized = text.replacingOccurrences(of: "\r\n", with: "\n").replacingOccurrences(of: "\r", with: "\n")
        let chunks = passages ?? KnowledgePassageSplitter.split(text: normalized, title: source.title)
        let compressed = (try? compress(Data(normalized.utf8))) ?? Data()
        let preparedPassages = chunks.map { passage in
            let headingText = passage.heading ?? source.title
            let headingTerms = BookPassageIndex.terms(headingText).joined(separator: " ")
            let bodyTerms = BookPassageIndex.terms(passage.text).joined(separator: " ")
            return (passage, headingTerms, bodyTerms)
        }
        return PreparedSource(source: source, compressedText: compressed, passages: preparedPassages)
    }

    private func upsertPrepared(_ item: PreparedSource, in db: OpaquePointer) throws {
        try deleteSourcePassages(sourceID: item.source.id, in: db)

        try Self.run(db, """
            INSERT INTO sources(id, path, title, content_hash, kind, status, language, text_blob, indexed_at)
            VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)
            ON CONFLICT(id) DO UPDATE SET
                path = excluded.path,
                title = excluded.title,
                content_hash = excluded.content_hash,
                kind = excluded.kind,
                status = excluded.status,
                language = excluded.language,
                text_blob = excluded.text_blob,
                indexed_at = excluded.indexed_at;
            """) { stmt in
            Self.bindText(stmt, 1, item.source.id)
            Self.bindText(stmt, 2, item.source.path)
            Self.bindText(stmt, 3, item.source.title)
            Self.bindText(stmt, 4, item.source.contentHash)
            Self.bindText(stmt, 5, item.source.kind)
            Self.bindText(stmt, 6, item.source.status)
            Self.bindOptionalText(stmt, 7, item.source.language)
            Self.bindBlob(stmt, 8, item.compressedText)
            sqlite3_bind_double(stmt, 9, item.source.indexedAt.timeIntervalSince1970)
        }

        var insertPassage: OpaquePointer?
        var insertFTS: OpaquePointer?
        guard sqlite3_prepare_v2(db, """
            INSERT INTO passages(source_id, ordinal, heading, anchor, page, start_byte, end_byte)
            VALUES(?, ?, ?, ?, ?, ?, ?);
            """, -1, &insertPassage, nil) == SQLITE_OK,
              sqlite3_prepare_v2(db, """
            INSERT INTO passage_fts(rowid, heading_terms, body_terms)
            VALUES(?, ?, ?);
            """, -1, &insertFTS, nil) == SQLITE_OK,
              let insertPassage, let insertFTS else {
            if let insertPassage { sqlite3_finalize(insertPassage) }
            if let insertFTS { sqlite3_finalize(insertFTS) }
            throw Issue.sqlFailed(String(cString: sqlite3_errmsg(db)))
        }
        defer {
            sqlite3_finalize(insertPassage)
            sqlite3_finalize(insertFTS)
        }

        for entry in item.passages {
            sqlite3_reset(insertPassage)
            sqlite3_clear_bindings(insertPassage)
            Self.bindText(insertPassage, 1, item.source.id)
            sqlite3_bind_int(insertPassage, 2, Int32(entry.passage.ordinal))
            Self.bindOptionalText(insertPassage, 3, entry.passage.heading)
            Self.bindOptionalText(insertPassage, 4, entry.passage.anchor)
            if let page = entry.passage.page {
                sqlite3_bind_int(insertPassage, 5, Int32(page))
            } else {
                sqlite3_bind_null(insertPassage, 5)
            }
            sqlite3_bind_int64(insertPassage, 6, Int64(entry.passage.startByte))
            sqlite3_bind_int64(insertPassage, 7, Int64(entry.passage.endByte))
            guard sqlite3_step(insertPassage) == SQLITE_DONE else {
                throw Issue.sqlFailed(String(cString: sqlite3_errmsg(db)))
            }

            let rowid = sqlite3_last_insert_rowid(db)
            sqlite3_reset(insertFTS)
            sqlite3_clear_bindings(insertFTS)
            sqlite3_bind_int64(insertFTS, 1, rowid)
            Self.bindText(insertFTS, 2, entry.headingTerms)
            Self.bindText(insertFTS, 3, entry.bodyTerms)
            guard sqlite3_step(insertFTS) == SQLITE_DONE else {
                throw Issue.sqlFailed(String(cString: sqlite3_errmsg(db)))
            }
        }
    }

    private func deleteSourcePassages(sourceID: String, in db: OpaquePointer) throws {
        if storageMode == .standard {
            try Self.run(db, "DELETE FROM passage_fts WHERE rowid IN (SELECT rowid FROM passages WHERE source_id = ?);") { stmt in
                Self.bindText(stmt, 1, sourceID)
            }
        } else {
            // Contentless FTS5 deletion on macOS 13 (SQLite 3.39) requires supplying the original tokenized text.
            var existingTitle = ""
            var existingBlob: Data?
            try Self.query(db, "SELECT title, text_blob FROM sources WHERE id = ? LIMIT 1;") { stmt in
                Self.bindText(stmt, 1, sourceID)
            } row: { stmt in
                existingTitle = Self.columnText(stmt, 0) ?? ""
                existingBlob = Self.columnBlob(stmt, 1)
            }
            if let existingBlob, let utf8 = try? Self.decompress(existingBlob) {
                var oldRows: [(rowid: Int64, heading: String?, start: Int, end: Int)] = []
                try Self.query(db, "SELECT rowid, heading, start_byte, end_byte FROM passages WHERE source_id = ?;") { stmt in
                    Self.bindText(stmt, 1, sourceID)
                } row: { stmt in
                    oldRows.append((
                        sqlite3_column_int64(stmt, 0),
                        Self.columnText(stmt, 1),
                        Int(sqlite3_column_int64(stmt, 2)),
                        Int(sqlite3_column_int64(stmt, 3))
                    ))
                }
                if !oldRows.isEmpty {
                    var deleteStmt: OpaquePointer?
                    guard sqlite3_prepare_v2(db, """
                        INSERT INTO passage_fts(passage_fts, rowid, heading_terms, body_terms)
                        VALUES('delete', ?, ?, ?);
                        """, -1, &deleteStmt, nil) == SQLITE_OK, let deleteStmt else {
                        throw Issue.sqlFailed(String(cString: sqlite3_errmsg(db)))
                    }
                    defer { sqlite3_finalize(deleteStmt) }
                    for row in oldRows {
                        let body = Self.sliceUTF8(utf8, start: row.start, end: row.end) ?? ""
                        let headingTerms = BookPassageIndex.terms(row.heading ?? existingTitle).joined(separator: " ")
                        let bodyTerms = BookPassageIndex.terms(body).joined(separator: " ")
                        sqlite3_reset(deleteStmt)
                        sqlite3_clear_bindings(deleteStmt)
                        sqlite3_bind_int64(deleteStmt, 1, row.rowid)
                        Self.bindText(deleteStmt, 2, headingTerms)
                        Self.bindText(deleteStmt, 3, bodyTerms)
                        guard sqlite3_step(deleteStmt) == SQLITE_DONE else {
                            throw Issue.sqlFailed(String(cString: sqlite3_errmsg(db)))
                        }
                    }
                }
            }
        }
        try Self.run(db, "DELETE FROM passages WHERE source_id = ?;") { stmt in
            Self.bindText(stmt, 1, sourceID)
        }
    }

    private func loadTexts(for sourceIDs: [String]) throws -> [String: Data] {
        try readerQueue.sync {
            guard let db = readerDB else { throw Issue.openFailed("database closed") }
            var result: [String: Data] = [:]
            var missing: [String] = []
            for id in sourceIDs {
                if let cached = textCache[id] {
                    result[id] = cached
                } else {
                    missing.append(id)
                }
            }
            guard !missing.isEmpty else { return result }
            let placeholders = Array(repeating: "?", count: missing.count).joined(separator: ", ")
            try Self.query(db, "SELECT id, text_blob FROM sources WHERE id IN (\(placeholders));") { stmt in
                for (index, id) in missing.enumerated() {
                    Self.bindText(stmt, Int32(index + 1), id)
                }
            } row: { stmt in
                guard let id = Self.columnText(stmt, 0), let blob = Self.columnBlob(stmt, 1),
                      let plain = try? Self.decompress(blob) else { return }
                result[id] = plain
                textCache[id] = plain
                textCacheOrder.removeAll { $0 == id }
                textCacheOrder.append(id)
                while textCacheOrder.count > Self.textCacheLimit {
                    let evicted = textCacheOrder.removeFirst()
                    textCache.removeValue(forKey: evicted)
                }
            }
            return result
        }
    }

    private func invalidateCache(for sourceIDs: [String]) {
        readerQueue.sync {
            for id in sourceIDs {
                textCache.removeValue(forKey: id)
                textCacheOrder.removeAll { $0 == id }
            }
        }
    }

    private static func configureConnection(_ db: OpaquePointer, cacheKiB: Int) throws {
        try exec(db, "PRAGMA journal_mode = WAL;")
        try exec(db, "PRAGMA synchronous = NORMAL;")
        try exec(db, "PRAGMA temp_store = MEMORY;")
        try exec(db, "PRAGMA foreign_keys = ON;")
        try exec(db, "PRAGMA busy_timeout = 5000;")
        try exec(db, "PRAGMA cache_size = -\(cacheKiB);")
    }

    private static func initializeSchema(_ db: OpaquePointer, requestedMode: StorageMode) throws -> StorageMode {
        var currentVersion: Int32 = 0
        try query(db, "PRAGMA user_version;") { _ in } row: { stmt in
            currentVersion = sqlite3_column_int(stmt, 0)
        }

        if currentVersion == schemaVersion {
            var storedMode: String?
            try? query(db, "SELECT value FROM meta WHERE key = 'storage_mode' LIMIT 1;") { _ in } row: { stmt in
                storedMode = columnText(stmt, 0)
            }
            if let storedMode, let mode = StorageMode(rawValue: storedMode) {
                return mode
            }
            return requestedMode
        }

        try transaction(db) {
            try exec(db, """
                CREATE TABLE IF NOT EXISTS meta (
                    key TEXT PRIMARY KEY,
                    value TEXT NOT NULL
                );
                CREATE TABLE IF NOT EXISTS sources (
                    id TEXT PRIMARY KEY,
                    path TEXT NOT NULL,
                    title TEXT NOT NULL,
                    content_hash TEXT NOT NULL,
                    kind TEXT NOT NULL,
                    status TEXT NOT NULL,
                    language TEXT,
                    text_blob BLOB,
                    indexed_at REAL NOT NULL
                );
                CREATE INDEX IF NOT EXISTS idx_sources_path ON sources(path);
                CREATE INDEX IF NOT EXISTS idx_sources_hash ON sources(content_hash);

                CREATE TABLE IF NOT EXISTS passages (
                    rowid INTEGER PRIMARY KEY,
                    source_id TEXT NOT NULL,
                    ordinal INTEGER NOT NULL,
                    heading TEXT,
                    anchor TEXT,
                    page INTEGER,
                    start_byte INTEGER NOT NULL,
                    end_byte INTEGER NOT NULL,
                    FOREIGN KEY(source_id) REFERENCES sources(id) ON DELETE CASCADE
                );
                CREATE INDEX IF NOT EXISTS idx_passages_source ON passages(source_id, ordinal);

                CREATE TABLE IF NOT EXISTS artifact_refs (
                    artifact_path TEXT NOT NULL,
                    source_id TEXT NOT NULL,
                    PRIMARY KEY(artifact_path, source_id)
                );
                CREATE INDEX IF NOT EXISTS idx_artifact_refs_source ON artifact_refs(source_id);
                """)

            let ftsClause = requestedMode == .contentless
                ? "content='', tokenize='unicode61 remove_diacritics 0'"
                : "tokenize='unicode61 remove_diacritics 0'"
            try exec(db, "CREATE VIRTUAL TABLE IF NOT EXISTS passage_fts USING fts5(heading_terms, body_terms, \(ftsClause));")
            try exec(db, "CREATE VIRTUAL TABLE IF NOT EXISTS passage_vocab USING fts5vocab(passage_fts, row);")
            try run(db, "INSERT OR REPLACE INTO meta(key, value) VALUES('storage_mode', ?);") { stmt in
                bindText(stmt, 1, requestedMode.rawValue)
            }
            try exec(db, "PRAGMA user_version = \(schemaVersion);")
        }
        return requestedMode
    }

    // MARK: - Query & Encoding Utilities

    static func budgetedQueryTerms(for query: String) -> [String] {
        var seen = Set<String>()
        var terms: [String] = []
        for term in BookPassageIndex.queryTerms(query) where !BookPassageIndex.stopWords.contains(term) {
            if seen.insert(term).inserted {
                terms.append(term)
            }
        }
        guard terms.count > maxQueryTerms else { return terms }
        // Keep the most specific terms first (longer words / ideographic pairs), preserving relative order.
        let ranked = terms.enumerated().sorted { lhs, rhs in
            if lhs.element.count != rhs.element.count { return lhs.element.count > rhs.element.count }
            return lhs.offset < rhs.offset
        }
        let keep = Set(ranked.prefix(maxQueryTerms).map(\.offset))
        return terms.enumerated().filter { keep.contains($0.offset) }.map(\.element)
    }

    private static func ftsLiteral(_ term: String) -> String {
        "\"\(term.replacingOccurrences(of: "\"", with: "\"\""))\""
    }

    private static func decodeSummary(_ stmt: OpaquePointer) -> SourceSummary {
        SourceSummary(
            id: columnText(stmt, 0) ?? "",
            path: columnText(stmt, 1) ?? "",
            title: columnText(stmt, 2) ?? "",
            contentHash: columnText(stmt, 3) ?? "",
            kind: columnText(stmt, 4) ?? "",
            status: columnText(stmt, 5) ?? "ok",
            language: columnText(stmt, 6),
            indexedAt: Date(timeIntervalSince1970: sqlite3_column_double(stmt, 7))
        )
    }

    private static func sliceUTF8(_ data: Data, start: Int, end: Int) -> String? {
        guard start >= 0, end >= start, end <= data.count else { return nil }
        return String(decoding: data[start..<end], as: UTF8.self)
    }

    private static func compress(_ input: Data) throws -> Data {
        guard !input.isEmpty else { return Data() }
        var originalSize = UInt64(input.count).littleEndian
        var header = Data(bytes: &originalSize, count: MemoryLayout<UInt64>.size)
        let capacity = max(input.count + 64, 128)
        var output = Data(count: capacity)
        let written: Int = input.withUnsafeBytes { src in
            output.withUnsafeMutableBytes { dst in
                guard let srcBase = src.bindMemory(to: UInt8.self).baseAddress,
                      let dstBase = dst.bindMemory(to: UInt8.self).baseAddress else { return 0 }
                return compression_encode_buffer(dstBase, capacity, srcBase, input.count, nil, COMPRESSION_LZFSE)
            }
        }
        if written > 0 && written < input.count {
            header.append(1) // compressed flag
            header.append(output.prefix(written))
        } else {
            header.append(0) // raw fallback for tiny or incompressible payloads
            header.append(input)
        }
        return header
    }

    private static func decompress(_ blob: Data) throws -> Data {
        guard !blob.isEmpty else { return Data() }
        let headerSize = MemoryLayout<UInt64>.size + 1
        guard blob.count >= headerSize else { throw Issue.compressionFailed }
        var rawSize: UInt64 = 0
        _ = withUnsafeMutableBytes(of: &rawSize) { dst in
            blob.copyBytes(to: dst, count: MemoryLayout<UInt64>.size)
        }
        let expectedSize = Int(UInt64(littleEndian: rawSize))
        let flag = blob[MemoryLayout<UInt64>.size]
        let payload = blob.dropFirst(headerSize)
        if flag == 0 {
            return Data(payload)
        }
        guard expectedSize >= 0, expectedSize <= 256 * 1024 * 1024 else { throw Issue.compressionFailed }
        var output = Data(count: expectedSize)
        let decoded: Int = payload.withUnsafeBytes { src in
            output.withUnsafeMutableBytes { dst in
                guard let srcBase = src.bindMemory(to: UInt8.self).baseAddress,
                      let dstBase = dst.bindMemory(to: UInt8.self).baseAddress else { return 0 }
                return compression_decode_buffer(dstBase, expectedSize, srcBase, payload.count, nil, COMPRESSION_LZFSE)
            }
        }
        guard decoded == expectedSize else { throw Issue.compressionFailed }
        return output
    }
}

// MARK: - SQLite Helpers

protocol KnowledgeSQLiteIssue: Error {
    static func sqlFailed(_ message: String) -> Self
}

protocol KnowledgeSQLiteStore {
    associatedtype Issue: KnowledgeSQLiteIssue
}

private let sqliteTransient = unsafeBitCast(-1, to: sqlite3_destructor_type.self)

extension KnowledgeSQLiteStore {
    static func transaction(_ db: OpaquePointer, _ body: () throws -> Void) throws {
        try exec(db, "BEGIN IMMEDIATE;")
        do {
            try body()
            try exec(db, "COMMIT;")
        } catch {
            try? exec(db, "ROLLBACK;")
            throw error
        }
    }

    static func exec(_ db: OpaquePointer, _ sql: String) throws {
        var errmsg: UnsafeMutablePointer<CChar>?
        guard sqlite3_exec(db, sql, nil, nil, &errmsg) == SQLITE_OK else {
            let message = errmsg.map { String(cString: $0) } ?? String(cString: sqlite3_errmsg(db))
            if let errmsg { sqlite3_free(errmsg) }
            throw Issue.sqlFailed(message)
        }
    }

    static func run(_ db: OpaquePointer, _ sql: String, bind: (OpaquePointer) -> Void) throws {
        var stmt: OpaquePointer?
        guard sqlite3_prepare_v2(db, sql, -1, &stmt, nil) == SQLITE_OK, let stmt else {
            throw Issue.sqlFailed(String(cString: sqlite3_errmsg(db)))
        }
        defer { sqlite3_finalize(stmt) }
        bind(stmt)
        guard sqlite3_step(stmt) == SQLITE_DONE else {
            throw Issue.sqlFailed(String(cString: sqlite3_errmsg(db)))
        }
    }

    static func query(_ db: OpaquePointer, _ sql: String,
                      bind: (OpaquePointer) -> Void, row: (OpaquePointer) -> Void) throws {
        var stmt: OpaquePointer?
        guard sqlite3_prepare_v2(db, sql, -1, &stmt, nil) == SQLITE_OK, let stmt else {
            throw Issue.sqlFailed(String(cString: sqlite3_errmsg(db)))
        }
        defer { sqlite3_finalize(stmt) }
        bind(stmt)
        while true {
            let step = sqlite3_step(stmt)
            if step == SQLITE_ROW {
                row(stmt)
            } else if step == SQLITE_DONE {
                break
            } else {
                throw Issue.sqlFailed(String(cString: sqlite3_errmsg(db)))
            }
        }
    }

    static func bindText(_ stmt: OpaquePointer, _ index: Int32, _ value: String) {
        _ = value.withCString { cstr in
            sqlite3_bind_text(stmt, index, cstr, -1, sqliteTransient)
        }
    }

    static func bindOptionalText(_ stmt: OpaquePointer, _ index: Int32, _ value: String?) {
        if let value { bindText(stmt, index, value) } else { sqlite3_bind_null(stmt, index) }
    }

    static func bindBlob(_ stmt: OpaquePointer, _ index: Int32, _ data: Data) {
        if data.isEmpty {
            sqlite3_bind_blob(stmt, index, nil, 0, sqliteTransient)
        } else {
            _ = data.withUnsafeBytes { raw in
                sqlite3_bind_blob(stmt, index, raw.baseAddress, Int32(data.count), sqliteTransient)
            }
        }
    }

    static func columnText(_ stmt: OpaquePointer, _ index: Int32) -> String? {
        guard let cstr = sqlite3_column_text(stmt, index) else { return nil }
        return String(cString: cstr)
    }

    static func columnBlob(_ stmt: OpaquePointer, _ index: Int32) -> Data? {
        let count = Int(sqlite3_column_bytes(stmt, index))
        guard count > 0, let bytes = sqlite3_column_blob(stmt, index) else { return nil }
        return Data(bytes: bytes, count: count)
    }
}

/// Splits Markdown or extracted text into ~900-character passages, preserving
/// heading anchors, PDF `<!-- page N -->` markers, and exact UTF-8 byte offsets.
enum KnowledgePassageSplitter {
    private struct Section {
        let heading: String?
        let anchor: String?
        let page: Int?
        let startByte: Int
        let text: String
    }

    static func split(text: String, title: String) -> [KnowledgeIndex.IndexedPassage] {
        guard !text.isEmpty else { return [] }
        let sections = extractSections(from: text)
        var passages: [KnowledgeIndex.IndexedPassage] = []
        let fullUTF8 = Data(text.utf8)

        for section in sections {
            let trimmed = section.text.trimmingCharacters(in: .whitespacesAndNewlines)
            guard trimmed.count >= 2 else { continue }
            let chunks = BookPassageIndex.chunks(trimmed)
            var searchStart = section.startByte
            let sectionEnd = min(fullUTF8.count, section.startByte + section.text.utf8.count)

            for chunk in chunks {
                let chunkUTF8 = Data(chunk.utf8)
                let range: Range<Int>
                if let found = findSubdata(chunkUTF8, in: fullUTF8, range: searchStart..<sectionEnd) {
                    range = found
                    searchStart = found.upperBound
                } else {
                    // Fallback when BookPassageIndex.chunks joins a short tail with a single space.
                    let prefix = Data(chunk.prefix(48).utf8)
                    let start = findSubdata(prefix, in: fullUTF8, range: searchStart..<sectionEnd)?.lowerBound ?? searchStart
                    let end = min(sectionEnd, start + chunkUTF8.count + 8)
                    range = start..<max(start, end)
                    searchStart = range.upperBound
                }
                passages.append(KnowledgeIndex.IndexedPassage(
                    ordinal: passages.count,
                    heading: section.heading,
                    anchor: section.anchor,
                    page: section.page,
                    startByte: range.lowerBound,
                    endByte: range.upperBound,
                    text: chunk
                ))
            }
        }
        return passages
    }

    private static func extractSections(from text: String) -> [Section] {
        var sections: [Section] = []
        var currentHeading: String?
        var currentAnchor: String?
        var currentPage: Int?
        var buffer = ""
        var bufferStartByte = 0
        var cursorByte = 0
        var inFence: Character?
        var anchorCounts: [String: Int] = [:]

        func flush() {
            if !buffer.isEmpty {
                sections.append(Section(
                    heading: currentHeading,
                    anchor: currentAnchor,
                    page: currentPage,
                    startByte: bufferStartByte,
                    text: buffer
                ))
                buffer = ""
            }
            bufferStartByte = cursorByte
        }

        // Skip YAML frontmatter at top of document.
        let lines = text.split(separator: "\n", omittingEmptySubsequences: false)
        var startIndex = 0
        if lines.first?.trimmingCharacters(in: .whitespaces) == "---" {
            for idx in 1..<lines.count {
                let line = lines[idx].trimmingCharacters(in: .whitespaces)
                if line == "---" || line == "..." {
                    for skipped in 0...idx {
                        cursorByte += lines[skipped].utf8.count + 1
                    }
                    startIndex = idx + 1
                    bufferStartByte = cursorByte
                    break
                }
            }
        }

        for idx in startIndex..<lines.count {
            let line = String(lines[idx])
            let lineBytes = line.utf8.count + (idx + 1 < lines.count ? 1 : 0)
            let trimmed = line.trimmingCharacters(in: .whitespaces)

            if let fence = inFence {
                if trimmed.hasPrefix(String(repeating: fence, count: 3)) {
                    inFence = nil
                }
                buffer += line + (idx + 1 < lines.count ? "\n" : "")
                cursorByte += lineBytes
                continue
            }

            if trimmed.hasPrefix("```") {
                inFence = "`"
                buffer += line + (idx + 1 < lines.count ? "\n" : "")
                cursorByte += lineBytes
                continue
            }
            if trimmed.hasPrefix("~~~") {
                inFence = "~"
                buffer += line + (idx + 1 < lines.count ? "\n" : "")
                cursorByte += lineBytes
                continue
            }

            if let page = parsePageMarker(trimmed) {
                flush()
                currentPage = page
                cursorByte += lineBytes
                bufferStartByte = cursorByte
                continue
            }

            if let heading = parseHeading(trimmed) {
                flush()
                currentHeading = heading
                let baseSlug = headingSlug(heading)
                let count = anchorCounts[baseSlug, default: 0]
                anchorCounts[baseSlug] = count + 1
                currentAnchor = count == 0 ? baseSlug : "\(baseSlug)-\(count)"
                bufferStartByte = cursorByte
                buffer = line + (idx + 1 < lines.count ? "\n" : "")
                cursorByte += lineBytes
                continue
            }

            if buffer.isEmpty { bufferStartByte = cursorByte }
            buffer += line + (idx + 1 < lines.count ? "\n" : "")
            cursorByte += lineBytes
        }

        flush()
        return sections
    }

    private static func parsePageMarker(_ trimmed: String) -> Int? {
        guard trimmed.hasPrefix("<!--"), trimmed.hasSuffix("-->") else { return nil }
        let inner = trimmed.dropFirst(4).dropLast(3).trimmingCharacters(in: .whitespaces)
        guard inner.lowercased().hasPrefix("page ") else { return nil }
        return Int(inner.dropFirst(5).trimmingCharacters(in: .whitespaces))
    }

    private static func parseHeading(_ trimmed: String) -> String? {
        var hashes = 0
        for ch in trimmed {
            if ch == "#" { hashes += 1 } else { break }
        }
        guard (1...6).contains(hashes) else { return nil }
        let rest = trimmed.dropFirst(hashes)
        guard rest.first == " " || rest.first == "\t" else { return nil }
        let title = rest.trimmingCharacters(in: .whitespaces)
            .replacingOccurrences(of: #"\s+#+\s*$"#, with: "", options: .regularExpression)
        return title.isEmpty ? nil : title
    }

    static func headingSlug(_ heading: String) -> String {
        var slug = ""
        var previousDash = false
        for scalar in heading.lowercased().unicodeScalars {
            if CharacterSet.alphanumerics.contains(scalar) || scalar.properties.isIdeographic {
                slug.unicodeScalars.append(scalar)
                previousDash = false
            } else if (scalar == " " || scalar == "-" || scalar == "_"), !slug.isEmpty, !previousDash {
                slug.append("-")
                previousDash = true
            }
        }
        while slug.hasSuffix("-") { slug.removeLast() }
        return slug.isEmpty ? "section" : slug
    }

    private static func findSubdata(_ needle: Data, in haystack: Data, range: Range<Int>) -> Range<Int>? {
        guard !needle.isEmpty, range.lowerBound < range.upperBound,
              needle.count <= range.upperBound - range.lowerBound else { return nil }
        return haystack.range(of: needle, options: [], in: range)
    }
}

/// Texts a folder holds in several languages, such as `README.md` with
/// `README_zh.md`, or `en/intro.md` with `zh/intro.md`. The names pair them up
/// and the text decides: only files that really are in different languages count.
struct KnowledgeVersions: Equatable, Sendable {
    struct Version: Equatable, Sendable {
        let sourceID: String
        let path: String
        let language: String
    }

    private(set) var groups: [[Version]] = []
    private var groupOf: [String: Int] = [:]

    init() {}

    init(_ sources: [KnowledgeIndex.SourceSummary]) {
        var byKey: [String: (versions: [Version], isMarked: Bool)] = [:]
        for source in sources {
            guard let language = source.language, !language.isEmpty else { continue }
            let (key, isMarked) = Self.key(of: source.path)
            byKey[key, default: ([], false)].versions.append(.init(sourceID: source.id, path: source.path, language: language))
            if isMarked { byKey[key]?.isMarked = true }
        }
        groups = byKey.sorted { $0.key < $1.key }.compactMap { _, found in
            let languages = Set(found.versions.map { Self.distinct($0.language) })
            guard found.isMarked, found.versions.count > 1, languages.count == found.versions.count else { return nil }
            return found.versions.sorted { $0.path < $1.path }
        }
        for (number, group) in groups.enumerated() { for version in group { groupOf[version.sourceID] = number } }
    }

    func others(of sourceID: String) -> [Version] {
        groupOf[sourceID].map { groups[$0].filter { $0.sourceID != sourceID } } ?? []
    }

    /// The items without those of a text whose better language is also there.
    func keepingOne<Item>(of items: [Item], preferred: String = Self.interfaceLanguage, sourceID: (Item) -> String) -> [Item] {
        guard !groups.isEmpty else { return items }
        let present = Set(items.map(sourceID))
        var kept: [Int: String] = [:]
        for number in Set(present.compactMap { groupOf[$0] }) {
            kept[number] = groups[number].filter { present.contains($0.sourceID) }
                .min { Self.rank($0.language, preferred) < Self.rank($1.language, preferred) }?.sourceID
        }
        return items.filter { item in
            let id = sourceID(item)
            return groupOf[id].map { kept[$0] == id } ?? true
        }
    }

    static var interfaceLanguage: String { InterfaceLanguage.usesChinese ? "zh" : "en" }

    /// A question in Chinese is best met by Chinese text, whatever the menus say.
    static func language(for query: String) -> String {
        guard query.unicodeScalars.contains(where: { $0.properties.isIdeographic }) else { return interfaceLanguage }
        return TextLanguage.dominant(in: query).map(TextLanguage.primary) ?? "zh"
    }

    private static func rank(_ language: String, _ preferred: String) -> Int {
        let primary = TextLanguage.primary(language)
        return primary == preferred ? 0 : primary == "en" ? 1 : 2
    }

    /// Simplified and Traditional Chinese are two versions; en-US and en-GB one language.
    private static func distinct(_ language: String) -> String {
        TextLanguage.primary(language) == "zh" ? language.lowercased() : TextLanguage.primary(language)
    }

    private static let codes: Set<String> = [
        "en", "zh", "cn", "tw", "ja", "jp", "ko", "kr", "fr", "de", "es", "pt", "it", "ru", "ar", "hi", "id", "nl", "pl", "tr", "uk", "vi",
        "zh-cn", "zh-tw", "zh-hk", "zh-hans", "zh-hant", "en-us", "en-gb", "pt-br", "pt-pt", "es-es", "es-mx", "fr-fr", "de-de", "ja-jp", "ko-kr",
    ]

    private static func isCode(_ name: some StringProtocol) -> Bool {
        codes.contains(name.lowercased().replacingOccurrences(of: "_", with: "-"))
    }

    /// The path without its language, and whether it named one.
    static func key(of path: String) -> (key: String, isMarked: Bool) {
        var parts = path.split(separator: "/").map(String.init)
        guard let file = parts.popLast() else { return (path, false) }
        let name = (file as NSString).deletingPathExtension, ext = (file as NSString).pathExtension.lowercased()
        if let folder = parts.firstIndex(where: isCode) {
            parts[folder] = "*"
            return ((parts + ["\(name).\(ext)"]).joined(separator: "/").lowercased(), true)
        }
        // `intro_zh` and `intro.zh-CN`: the longest ending that is a language.
        for index in name.indices.dropFirst() where "_-.".contains(name[index]) && isCode(name[name.index(after: index)...]) {
            return ((parts + ["\(name[..<index]).\(ext)"]).joined(separator: "/").lowercased(), true)
        }
        return ((parts + ["\(name).\(ext)"]).joined(separator: "/").lowercased(), false)
    }
}
