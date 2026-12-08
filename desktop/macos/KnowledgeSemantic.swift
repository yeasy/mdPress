import Accelerate
import Foundation
import SQLite3

// MARK: - Portable IEEE-754 Half-Precision (Float16) Encoding (arm64 + x86_64 safe)

enum KnowledgeVectorCodec {
    /// Normalizes a vector to unit L2 length (returns empty if zero norm).
    static func l2Normalized(_ values: [Float]) -> [Float] {
        guard !values.isEmpty else { return [] }
        var sumSq: Float = 0
        vDSP_svesq(values, 1, &sumSq, vDSP_Length(values.count))
        let norm = sqrt(sumSq)
        guard norm.isFinite, norm > 1e-12 else { return [] }
        var inv = 1.0 / norm
        var output = [Float](repeating: 0, count: values.count)
        vDSP_vsmul(values, 1, &inv, &output, 1, vDSP_Length(values.count))
        return output
    }

    /// Encodes a unit-normalized Float vector into compact IEEE-754 binary16 little-endian bytes (2 bytes/dim).
    static func encodeFloat16(_ values: [Float]) -> Data {
        var out = Data(capacity: values.count * 2)
        for v in values {
            var half = floatToHalf(v).littleEndian
            out.append(Data(bytes: &half, count: 2))
        }
        return out
    }

    /// Decodes binary16 little-endian bytes back into Float32 for `vDSP_dotpr`.
    static func decodeFloat16(_ data: Data, dim: Int) -> [Float] {
        guard dim > 0, data.count == dim * 2 else { return [] }
        var out = [Float](repeating: 0, count: dim)
        data.withUnsafeBytes { raw in
            let ptr = raw.bindMemory(to: UInt8.self)
            for i in 0..<dim {
                let bits = UInt16(ptr[i * 2]) | (UInt16(ptr[i * 2 + 1]) << 8)
                out[i] = halfToFloat(bits)
            }
        }
        return out
    }

    private static func floatToHalf(_ value: Float) -> UInt16 {
        let bits = value.bitPattern
        let sign = UInt16((bits >> 16) & 0x8000)
        let exp = Int((bits >> 23) & 0xFF) - 127 + 15
        let mant = bits & 0x007FFFFF
        if exp <= 0 {
            if exp < -10 { return sign }
            let shifted = (mant | 0x00800000) >> UInt32(1 - exp + 13)
            return sign | UInt16(shifted)
        }
        if exp >= 31 {
            return sign | 0x7C00
        }
        return sign | UInt16(exp << 10) | UInt16(mant >> 13)
    }

    private static func halfToFloat(_ bits: UInt16) -> Float {
        let sign = UInt32(bits & 0x8000) << 16
        let exp = Int((bits >> 10) & 0x1F)
        let mant = UInt32(bits & 0x03FF)
        if exp == 0 {
            if mant == 0 { return Float(bitPattern: sign) }
            var m = mant
            var e = -14
            while (m & 0x0400) == 0 {
                m <<= 1
                e -= 1
            }
            m &= 0x03FF
            let fExp = UInt32(e + 127) << 23
            return Float(bitPattern: sign | fExp | (m << 13))
        }
        if exp == 31 {
            return Float(bitPattern: sign | 0x7F800000 | (mant << 13))
        }
        let fExp = UInt32(exp - 15 + 127) << 23
        return Float(bitPattern: sign | fExp | (mant << 13))
    }
}

// MARK: - SQLite Vector Store + Accelerate SIMD Search

/// Local SQLite-backed Float16 embedding store for source cards and concepts.
///
/// Only cards and concepts are embedded (~10k–20k vectors for 5,000 sources), so
/// linear SIMD dot products via `vDSP_dotpr` complete in < 5 ms with zero third-party deps.
final class KnowledgeVectorStore: @unchecked Sendable {
    enum EntityKind: String, Codable, Sendable {
        case card
        case concept
    }

    struct SearchHit: Equatable, Sendable {
        let entityID: String
        let score: Float
    }

    struct SimilarPair: Equatable, Sendable {
        let firstID: String
        let secondID: String
        let score: Float
    }

    enum Issue: LocalizedError {
        case openFailed(String)
        case sqlFailed(String)

        var errorDescription: String? {
            switch self {
            case .openFailed(let msg): "Could not open vector store: \(msg)"
            case .sqlFailed(let msg): "Vector store query failed: \(msg)"
            }
        }
    }

    private static let sqliteTransient = unsafeBitCast(-1, to: sqlite3_destructor_type.self)

    let databaseURL: URL
    private let queue = DispatchQueue(label: "io.github.yeasy.mdpress.kb.vectors", qos: .userInitiated)
    private var db: OpaquePointer?

    // Cached normalized Float32 vectors per (kind, model) for sub-5ms vDSP_dotpr scans.
    private struct CacheKey: Hashable {
        let kind: EntityKind
        let model: String
    }

    private struct CachedMatrix {
        let dim: Int
        let ids: [String]
        let vectors: [[Float]]
    }

    private var cache: [CacheKey: CachedMatrix] = [:]

    init(databaseURL: URL) throws {
        self.databaseURL = databaseURL
        try FileManager.default.createDirectory(at: databaseURL.deletingLastPathComponent(),
                                                withIntermediateDirectories: true)
        var handle: OpaquePointer?
        let flags = SQLITE_OPEN_READWRITE | SQLITE_OPEN_CREATE | SQLITE_OPEN_FULLMUTEX
        guard sqlite3_open_v2(databaseURL.path, &handle, flags, nil) == SQLITE_OK, let handle else {
            let msg = handle.flatMap { String(cString: sqlite3_errmsg($0)) } ?? "unknown error"
            if let handle { sqlite3_close(handle) }
            throw Issue.openFailed(msg)
        }
        self.db = handle
        try Self.exec(handle, """
            PRAGMA journal_mode = WAL;
            PRAGMA synchronous = NORMAL;
            PRAGMA busy_timeout = 5000;
            CREATE TABLE IF NOT EXISTS embeddings (
                entity_id TEXT NOT NULL,
                entity_kind TEXT NOT NULL,
                model TEXT NOT NULL,
                content_hash TEXT NOT NULL,
                dim INTEGER NOT NULL,
                vector BLOB NOT NULL,
                updated_at REAL NOT NULL,
                PRIMARY KEY(entity_id, entity_kind)
            );
            CREATE INDEX IF NOT EXISTS idx_embeddings_kind_model ON embeddings(entity_kind, model);
            """)
    }

    deinit {
        if let db { sqlite3_close(db) }
    }

    func existingHash(entityID: String, kind: EntityKind, model: String) throws -> String? {
        try queue.sync {
            guard let db else { throw Issue.openFailed("closed") }
            var found: String?
            try Self.query(db, """
                SELECT content_hash FROM embeddings
                WHERE entity_id = ? AND entity_kind = ? AND model = ? LIMIT 1;
                """) { stmt in
                Self.bindText(stmt, 1, entityID)
                Self.bindText(stmt, 2, kind.rawValue)
                Self.bindText(stmt, 3, model)
            } row: { stmt in
                found = Self.columnText(stmt, 0)
            }
            return found
        }
    }

    func upsert(entityID: String, kind: EntityKind, model: String, contentHash: String, vector: [Float]) throws {
        let normalized = KnowledgeVectorCodec.l2Normalized(vector)
        guard !normalized.isEmpty else { return }
        let blob = KnowledgeVectorCodec.encodeFloat16(normalized)
        try queue.sync {
            guard let db else { throw Issue.openFailed("closed") }
            try Self.run(db, """
                INSERT INTO embeddings(entity_id, entity_kind, model, content_hash, dim, vector, updated_at)
                VALUES(?, ?, ?, ?, ?, ?, ?)
                ON CONFLICT(entity_id, entity_kind) DO UPDATE SET
                    model = excluded.model,
                    content_hash = excluded.content_hash,
                    dim = excluded.dim,
                    vector = excluded.vector,
                    updated_at = excluded.updated_at;
                """) { stmt in
                Self.bindText(stmt, 1, entityID)
                Self.bindText(stmt, 2, kind.rawValue)
                Self.bindText(stmt, 3, model)
                Self.bindText(stmt, 4, contentHash)
                sqlite3_bind_int(stmt, 5, Int32(normalized.count))
                Self.bindBlob(stmt, 6, blob)
                sqlite3_bind_double(stmt, 7, Date().timeIntervalSince1970)
            }
            cache.removeValue(forKey: CacheKey(kind: kind, model: model))
        }
    }

    func prune(kind: EntityKind, keeping validIDs: Set<String>) throws {
        try queue.sync {
            guard let db else { throw Issue.openFailed("closed") }
            var stored: [String] = []
            try Self.query(db, "SELECT entity_id FROM embeddings WHERE entity_kind = ?;") { stmt in
                Self.bindText(stmt, 1, kind.rawValue)
            } row: { stmt in
                if let id = Self.columnText(stmt, 0) { stored.append(id) }
            }
            let stale = stored.filter { !validIDs.contains($0) }
            guard !stale.isEmpty else { return }
            try Self.exec(db, "BEGIN IMMEDIATE;")
            do {
                for id in stale {
                    try Self.run(db, "DELETE FROM embeddings WHERE entity_id = ? AND entity_kind = ?;") { stmt in
                        Self.bindText(stmt, 1, id)
                        Self.bindText(stmt, 2, kind.rawValue)
                    }
                }
                try Self.exec(db, "COMMIT;")
                cache = cache.filter { $0.key.kind != kind }
            } catch {
                try? Self.exec(db, "ROLLBACK;")
                throw error
            }
        }
    }

    /// Cosine similarity search accelerated with Apple `vDSP_dotpr`.
    func search(queryVector: [Float], kind: EntityKind, model: String, limit: Int = 12,
                minimumScore: Float = 0.25) throws -> [SearchHit] {
        let query = KnowledgeVectorCodec.l2Normalized(queryVector)
        guard !query.isEmpty, limit > 0 else { return [] }

        return try queue.sync {
            let matrix = try loadMatrix(kind: kind, model: model)
            guard matrix.dim == query.count, !matrix.ids.isEmpty else { return [] }
            let n = vDSP_Length(query.count)
            var scored: [SearchHit] = []
            scored.reserveCapacity(min(matrix.ids.count, limit * 4))

            for idx in matrix.ids.indices {
                var dot: Float = 0
                vDSP_dotpr(query, 1, matrix.vectors[idx], 1, &dot, n)
                if dot >= minimumScore {
                    scored.append(SearchHit(entityID: matrix.ids[idx], score: dot))
                }
            }
            scored.sort { lhs, rhs in
                if lhs.score != rhs.score { return lhs.score > rhs.score }
                return lhs.entityID < rhs.entityID
            }
            return Array(scored.prefix(limit))
        }
    }

    /// Finds high-similarity pairs (e.g. near-duplicate concepts >= 0.88 cosine similarity).
    func nearDuplicatePairs(kind: EntityKind, model: String, threshold: Float = 0.88, limit: Int = 32) throws -> [SimilarPair] {
        try queue.sync {
            let matrix = try loadMatrix(kind: kind, model: model)
            let count = matrix.ids.count
            guard count >= 2, matrix.dim > 0 else { return [] }
            let n = vDSP_Length(matrix.dim)
            var pairs: [SimilarPair] = []
            for i in 0..<count {
                for j in (i + 1)..<count {
                    var dot: Float = 0
                    vDSP_dotpr(matrix.vectors[i], 1, matrix.vectors[j], 1, &dot, n)
                    if dot >= threshold {
                        pairs.append(SimilarPair(firstID: matrix.ids[i], secondID: matrix.ids[j], score: dot))
                    }
                }
            }
            pairs.sort { lhs, rhs in
                if lhs.score != rhs.score { return lhs.score > rhs.score }
                return (lhs.firstID, lhs.secondID) < (rhs.firstID, rhs.secondID)
            }
            return Array(pairs.prefix(limit))
        }
    }

    private func loadMatrix(kind: EntityKind, model: String) throws -> CachedMatrix {
        let key = CacheKey(kind: kind, model: model)
        if let existing = cache[key] { return existing }
        guard let db else { throw Issue.openFailed("closed") }

        var ids: [String] = []
        var vectors: [[Float]] = []
        var expectedDim = 0
        try Self.query(db, """
            SELECT entity_id, dim, vector FROM embeddings
            WHERE entity_kind = ? AND model = ?
            ORDER BY entity_id ASC;
            """) { stmt in
            Self.bindText(stmt, 1, kind.rawValue)
            Self.bindText(stmt, 2, model)
        } row: { stmt in
            guard let id = Self.columnText(stmt, 0),
                  let blob = Self.columnBlob(stmt, 2) else { return }
            let dim = Int(sqlite3_column_int(stmt, 1))
            let vec = KnowledgeVectorCodec.decodeFloat16(blob, dim: dim)
            guard !vec.isEmpty else { return }
            if expectedDim == 0 { expectedDim = dim }
            guard dim == expectedDim else { return }
            ids.append(id)
            vectors.append(vec)
        }
        let matrix = CachedMatrix(dim: expectedDim, ids: ids, vectors: vectors)
        cache[key] = matrix
        return matrix
    }

    // MARK: - SQLite Helpers

    private static func exec(_ db: OpaquePointer, _ sql: String) throws {
        var errmsg: UnsafeMutablePointer<CChar>?
        guard sqlite3_exec(db, sql, nil, nil, &errmsg) == SQLITE_OK else {
            let msg = errmsg.map { String(cString: $0) } ?? String(cString: sqlite3_errmsg(db))
            if let errmsg { sqlite3_free(errmsg) }
            throw Issue.sqlFailed(msg)
        }
    }

    private static func run(_ db: OpaquePointer, _ sql: String, bind: (OpaquePointer) -> Void) throws {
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

    private static func query(_ db: OpaquePointer, _ sql: String,
                              bind: (OpaquePointer) -> Void, row: (OpaquePointer) -> Void) throws {
        var stmt: OpaquePointer?
        guard sqlite3_prepare_v2(db, sql, -1, &stmt, nil) == SQLITE_OK, let stmt else {
            throw Issue.sqlFailed(String(cString: sqlite3_errmsg(db)))
        }
        defer { sqlite3_finalize(stmt) }
        bind(stmt)
        while true {
            let step = sqlite3_step(stmt)
            if step == SQLITE_ROW { row(stmt) }
            else if step == SQLITE_DONE { break }
            else { throw Issue.sqlFailed(String(cString: sqlite3_errmsg(db))) }
        }
    }

    private static func bindText(_ stmt: OpaquePointer, _ index: Int32, _ value: String) {
        _ = value.withCString { sqlite3_bind_text(stmt, index, $0, -1, sqliteTransient) }
    }

    private static func bindBlob(_ stmt: OpaquePointer, _ index: Int32, _ data: Data) {
        _ = data.withUnsafeBytes { raw in
            sqlite3_bind_blob(stmt, index, raw.baseAddress, Int32(data.count), sqliteTransient)
        }
    }

    private static func columnText(_ stmt: OpaquePointer, _ index: Int32) -> String? {
        sqlite3_column_text(stmt, index).map { String(cString: $0) }
    }

    private static func columnBlob(_ stmt: OpaquePointer, _ index: Int32) -> Data? {
        let count = Int(sqlite3_column_bytes(stmt, index))
        guard count > 0, let bytes = sqlite3_column_blob(stmt, index) else { return nil }
        return Data(bytes: bytes, count: count)
    }
}

// MARK: - Reciprocal Rank Fusion (BM25 + Vector Hybrid Retrieval)

enum KnowledgeHybridFusion {
    /// Fuses ranked candidate IDs from lexical BM25 and dense vector search using RRF (`1 / (k + rank)`).
    /// When `vectorIDs` is empty (providers without embeddings), returns `bm25IDs` unchanged.
    static func fuse(bm25IDs: [String], vectorIDs: [String], k: Double = 60.0, limit: Int = 12) -> [String] {
        guard !vectorIDs.isEmpty else { return Array(bm25IDs.prefix(limit)) }
        guard !bm25IDs.isEmpty else { return Array(vectorIDs.prefix(limit)) }

        var scores: [String: Double] = [:]
        for (rank, id) in bm25IDs.enumerated() {
            scores[id, default: 0] += 1.0 / (k + Double(rank + 1))
        }
        for (rank, id) in vectorIDs.enumerated() {
            scores[id, default: 0] += 1.0 / (k + Double(rank + 1))
        }
        return scores.sorted { lhs, rhs in
            if lhs.value != rhs.value { return lhs.value > rhs.value }
            return lhs.key < rhs.key
        }.prefix(limit).map(\.key)
    }
}
