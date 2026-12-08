import AppKit
import Foundation
import IOKit.ps
import PDFKit
import zlib

// MARK: - Power State

enum KnowledgePowerState {
    static var isOnACPower: Bool {
        guard let info = IOPSCopyPowerSourcesInfo()?.takeRetainedValue() else { return true }
        guard let type = IOPSGetProvidingPowerSourceType(info)?.takeRetainedValue() as String? else { return true }
        return type == kIOPSACPowerValue
    }

    static var isLowPowerModeEnabled: Bool {
        ProcessInfo.processInfo.isLowPowerModeEnabled
    }
}

// MARK: - PDF Page-by-Page Extractor

enum KnowledgePDFExtractor {
    struct Result: Sendable {
        let title: String
        let language: String?
        let pageCount: Int
        let markdown: String
        let pendingOCRPages: [Int] // 0-based page indices lacking a text layer
    }

    enum Issue: LocalizedError {
        case unreadable
        case locked
        case tooManyPages(Int)

        var errorDescription: String? {
            switch self {
            case .unreadable: words("This PDF could not be read.", "无法读取这个 PDF。")
            case .locked: words("This PDF is password-protected.", "这个 PDF 有密码保护。")
            case .tooManyPages(let count):
                words("This PDF has \(count) pages, exceeding the \(KnowledgeIgnoreRules.maxPDFPages)-page limit.",
                      "这个 PDF 共 \(count) 页，超过了 \(KnowledgeIgnoreRules.maxPDFPages) 页的默认上限。")
            }
        }
    }

    /// Reads the PDF's text layer page-by-page without triggering Vision OCR.
    /// Pages with no usable text layer are returned in `pendingOCRPages` for the separate OCR queue.
    static func extractTextLayer(from url: URL, maxPages: Int = KnowledgeIgnoreRules.maxPDFPages) throws -> Result {
        guard let document = PDFDocument(url: url) else { throw Issue.unreadable }
        if document.isLocked { throw Issue.locked }
        let pageCount = document.pageCount
        guard pageCount <= maxPages else { throw Issue.tooManyPages(pageCount) }

        var allLines: [PDFMarkdownImport.Line] = []
        var pendingOCR: [Int] = []

        for index in 0..<pageCount {
            try Task.checkCancellation()
            autoreleasepool {
                guard let page = document.page(at: index) else { return }
                let lines = PDFMarkdownImport.pageLines(page, index: index)
                let charCount = lines.reduce(0) { $0 + $1.text.count }
                if charCount >= 3 {
                    allLines.append(contentsOf: lines)
                } else {
                    pendingOCR.append(index)
                }
            }
            if index.isMultiple(of: 8) {
                try Task.checkCancellation()
            }
        }

        let cleaned = PDFMarkdownImport.withoutRunningHeads(allLines, pages: pageCount)
        let bodySize = PDFMarkdownImport.bodySize(cleaned)
        let language = PDFMarkdownImport.dominantLanguage(cleaned)
        let byPage = Dictionary(grouping: cleaned, by: \.page)

        var pageSections: [String] = []
        pageSections.reserveCapacity(pageCount)
        for index in 0..<pageCount {
            let pageLines = byPage[index] ?? []
            let body = pageLines.isEmpty ? "" : PDFMarkdownImport.markdown(lines: pageLines, body: bodySize)
            if body.isEmpty {
                pageSections.append("<!-- page \(index + 1) -->")
            } else {
                pageSections.append("<!-- page \(index + 1) -->\n\n\(body)")
            }
        }

        let attrs = document.documentAttributes ?? [:]
        let fallbackTitle = url.deletingPathExtension().lastPathComponent
        let title = (attrs[PDFDocumentAttribute.titleAttribute] as? String)
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .flatMap { $0.isEmpty ? nil : $0 } ?? fallbackTitle

        return Result(
            title: title,
            language: language,
            pageCount: pageCount,
            markdown: pageSections.joined(separator: "\n\n") + "\n",
            pendingOCRPages: pendingOCR
        )
    }

    /// Runs Vision OCR on a single 0-based page inside an autoreleasepool to keep memory flat.
    static func recognizePage(in url: URL, pageIndex: Int) throws -> String {
        try autoreleasepool {
            guard let document = PDFDocument(url: url), !document.isLocked,
                  let page = document.page(at: pageIndex) else {
                return ""
            }
            let raw = try PDFMarkdownImport.recognizedLines(page, index: pageIndex)
            guard !raw.isEmpty else { return "" }
            let clustered = PDFMarkdownImport.clusteredSizes(raw)
            let body = PDFMarkdownImport.bodySize(clustered)
            return PDFMarkdownImport.markdown(lines: clustered, body: body)
        }
    }

    /// Inserts recognized OCR Markdown into the matching `<!-- page N -->` slot.
    static func spliceOCRPage(into existing: String, pageNumber: Int, ocrMarkdown: String) -> String {
        let trimmed = ocrMarkdown.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return existing }
        let marker = "<!-- page \(pageNumber) -->"
        let nextMarker = "<!-- page \(pageNumber + 1) -->"
        let replacement = "\(marker)\n\n\(trimmed)\n\n"

        if let start = existing.range(of: marker) {
            if let end = existing.range(of: nextMarker, range: start.upperBound..<existing.endIndex) {
                return existing.replacingCharacters(in: start.lowerBound..<end.lowerBound, with: replacement)
            }
            return existing.replacingCharacters(in: start.lowerBound..<existing.endIndex,
                                               with: "\(marker)\n\n\(trimmed)\n")
        }
        return existing + "\n\n\(marker)\n\n\(trimmed)\n"
    }
}

// MARK: - Pure-Swift DOCX Extractor (ZIP + XMLParser, background-safe, zip-bomb guarded)

enum KnowledgeDOCXExtractor {
    private static let maxArchiveBytes = 100 * 1024 * 1024
    private static let maxEntries = 4_096
    private static let maxXMLBytes = 32 * 1024 * 1024

    enum Issue: LocalizedError {
        case invalidArchive
        case archiveTooLarge
        case suspiciousCompression
        case missingDocumentXML
        case parseFailed

        var errorDescription: String? {
            switch self {
            case .invalidArchive: words("This DOCX file is damaged or invalid.", "这份 DOCX 文件已损坏或格式无效。")
            case .archiveTooLarge: words("This DOCX file exceeds the size limit.", "这份 DOCX 文件超过大小限制。")
            case .suspiciousCompression: words("This DOCX file failed compression safety checks.", "这份 DOCX 文件未通过解压安全校验。")
            case .missingDocumentXML: words("This DOCX file contains no readable document text.", "这份 DOCX 文件没有可读正文。")
            case .parseFailed: words("Could not parse this DOCX document.", "无法解析这份 DOCX 文档。")
            }
        }
    }

    static func extractMarkdown(from url: URL) throws -> String {
        let attrs = try FileManager.default.attributesOfItem(atPath: url.path)
        let fileSize = (attrs[.size] as? NSNumber)?.intValue ?? 0
        guard fileSize > 22, fileSize <= maxArchiveBytes else { throw Issue.archiveTooLarge }
        let archive = try Data(contentsOf: url, options: .mappedIfSafe)
        let xmlData = try extractEntry(named: "word/document.xml", from: archive)
        let parser = DocumentXMLParser()
        let xmlParser = XMLParser(data: xmlData)
        xmlParser.delegate = parser
        guard xmlParser.parse() else { throw Issue.parseFailed }
        return parser.markdown
    }

    private static func extractEntry(named target: String, from data: Data) throws -> Data {
        // Locate End of Central Directory record (0x06054b50) within last 64 KiB + 22 bytes.
        let minOffset = max(0, data.count - 65_557)
        var eocdOffset: Int?
        var pos = data.count - 22
        while pos >= minOffset {
            if readUInt32LE(data, at: pos) == 0x06054b50 {
                eocdOffset = pos
                break
            }
            pos -= 1
        }
        guard let eocd = eocdOffset else { throw Issue.invalidArchive }

        let totalEntries = Int(readUInt16LE(data, at: eocd + 10))
        let cdSize = Int(readUInt32LE(data, at: eocd + 12))
        let cdOffset = Int(readUInt32LE(data, at: eocd + 16))
        guard totalEntries <= maxEntries, cdOffset >= 0, cdSize >= 0, cdOffset + cdSize <= data.count else {
            throw Issue.invalidArchive
        }

        var cursor = cdOffset
        for _ in 0..<totalEntries {
            guard cursor + 46 <= data.count, readUInt32LE(data, at: cursor) == 0x02014b50 else {
                throw Issue.invalidArchive
            }
            let method = readUInt16LE(data, at: cursor + 10)
            let compressedSize = Int(readUInt32LE(data, at: cursor + 20))
            let uncompressedSize = Int(readUInt32LE(data, at: cursor + 24))
            let nameLen = Int(readUInt16LE(data, at: cursor + 28))
            let extraLen = Int(readUInt16LE(data, at: cursor + 30))
            let commentLen = Int(readUInt16LE(data, at: cursor + 32))
            let localHeaderOffset = Int(readUInt32LE(data, at: cursor + 42))

            let nameStart = cursor + 46
            let nameEnd = nameStart + nameLen
            guard nameEnd <= data.count else { throw Issue.invalidArchive }
            let name = String(decoding: data[nameStart..<nameEnd], as: UTF8.self)
            cursor = nameEnd + extraLen + commentLen

            if name == target {
                guard uncompressedSize >= 0, uncompressedSize <= maxXMLBytes else { throw Issue.archiveTooLarge }
                if compressedSize > 0, uncompressedSize > 1_048_576, uncompressedSize / max(compressedSize, 1) > 100 {
                    throw Issue.suspiciousCompression
                }
                guard localHeaderOffset + 30 <= data.count,
                      readUInt32LE(data, at: localHeaderOffset) == 0x04034b50 else {
                    throw Issue.invalidArchive
                }
                let localNameLen = Int(readUInt16LE(data, at: localHeaderOffset + 26))
                let localExtraLen = Int(readUInt16LE(data, at: localHeaderOffset + 28))
                let payloadStart = localHeaderOffset + 30 + localNameLen + localExtraLen
                let payloadEnd = payloadStart + compressedSize
                guard payloadEnd <= data.count else { throw Issue.invalidArchive }
                let payload = data[payloadStart..<payloadEnd]

                if method == 0 {
                    return Data(payload)
                } else if method == 8 {
                    return try inflateRaw(Data(payload), expectedLimit: maxXMLBytes)
                } else {
                    throw Issue.invalidArchive
                }
            }
        }
        throw Issue.missingDocumentXML
    }

    private static func inflateRaw(_ input: Data, expectedLimit: Int) throws -> Data {
        var stream = z_stream()
        let initStatus = inflateInit2_(&stream, -MAX_WBITS, ZLIB_VERSION, Int32(MemoryLayout<z_stream>.size))
        guard initStatus == Z_OK else { throw Issue.invalidArchive }
        defer { inflateEnd(&stream) }

        var output = Data()
        let chunkSize = 65_536
        var buffer = [UInt8](repeating: 0, count: chunkSize)

        var status: Int32 = Z_OK
        try input.withUnsafeBytes { rawInput in
            guard let base = rawInput.bindMemory(to: Bytef.self).baseAddress else { throw Issue.invalidArchive }
            stream.next_in = UnsafeMutablePointer(mutating: base)
            stream.avail_in = uInt(input.count)

            repeat {
                let produced: Int = buffer.withUnsafeMutableBytes { rawOut in
                    guard let outBase = rawOut.bindMemory(to: Bytef.self).baseAddress else { return 0 }
                    stream.next_out = outBase
                    stream.avail_out = uInt(chunkSize)
                    status = inflate(&stream, Z_NO_FLUSH)
                    return chunkSize - Int(stream.avail_out)
                }
                if produced > 0 {
                    if output.count + produced > expectedLimit {
                        throw Issue.suspiciousCompression
                    }
                    output.append(buffer, count: produced)
                }
            } while status == Z_OK
        }
        guard status == Z_STREAM_END else { throw Issue.invalidArchive }
        return output
    }

    private static func readUInt16LE(_ data: Data, at offset: Int) -> UInt16 {
        UInt16(data[offset]) | (UInt16(data[offset + 1]) << 8)
    }

    private static func readUInt32LE(_ data: Data, at offset: Int) -> UInt32 {
        UInt32(data[offset]) |
        (UInt32(data[offset + 1]) << 8) |
        (UInt32(data[offset + 2]) << 16) |
        (UInt32(data[offset + 3]) << 24)
    }

    private final class DocumentXMLParser: NSObject, XMLParserDelegate {
        private var blocks: [String] = []
        private var currentParagraph = ""
        private var headingLevel: Int?
        private var isListItem = false
        private var inTable = false
        private var currentRow: [String] = []
        private var currentCellParagraphs: [String] = []
        private var currentTableRows: [[String]] = []
        private var inText = false
        private var skipDepth = 0

        var markdown: String {
            blocks.joined(separator: "\n\n") + (blocks.isEmpty ? "" : "\n")
        }

        func parser(_ parser: XMLParser, didStartElement elementName: String,
                    namespaceURI: String?, qualifiedName qName: String?, attributes: [String: String]) {
            let local = Self.localName(elementName)
            if skipDepth > 0 {
                skipDepth += 1
                return
            }
            switch local {
            case "del", "delText", "instrText", "fldSimple", "commentReference":
                skipDepth = 1
            case "tbl":
                inTable = true
                currentTableRows = []
            case "tr" where inTable:
                currentRow = []
            case "tc" where inTable:
                currentCellParagraphs = []
            case "p":
                currentParagraph = ""
                headingLevel = nil
                isListItem = false
            case "pStyle":
                if let style = attributes["w:val"] ?? attributes["val"] {
                    headingLevel = Self.parseHeadingLevel(style)
                }
            case "numPr":
                isListItem = true
            case "t":
                inText = true
            case "tab":
                currentParagraph += " "
            case "br", "cr":
                currentParagraph += "\n"
            default:
                break
            }
        }

        func parser(_ parser: XMLParser, foundCharacters string: String) {
            guard skipDepth == 0, inText else { return }
            currentParagraph += string
        }

        func parser(_ parser: XMLParser, didEndElement elementName: String,
                    namespaceURI: String?, qualifiedName qName: String?) {
            let local = Self.localName(elementName)
            if skipDepth > 0 {
                skipDepth -= 1
                return
            }
            switch local {
            case "t":
                inText = false
            case "p":
                let trimmed = currentParagraph.trimmingCharacters(in: .whitespacesAndNewlines)
                if inTable {
                    if !trimmed.isEmpty { currentCellParagraphs.append(trimmed) }
                } else if !trimmed.isEmpty {
                    if let level = headingLevel {
                        let hashes = String(repeating: "#", count: min(max(level, 1), 6))
                        blocks.append("\(hashes) \(trimmed)")
                    } else if isListItem {
                        blocks.append("- \(trimmed)")
                    } else {
                        blocks.append(trimmed)
                    }
                }
                currentParagraph = ""
                headingLevel = nil
                isListItem = false
            case "tc" where inTable:
                let cell = currentCellParagraphs.joined(separator: " ")
                    .replacingOccurrences(of: "|", with: "\\|")
                    .replacingOccurrences(of: "\n", with: " ")
                currentRow.append(cell)
                currentCellParagraphs = []
            case "tr" where inTable:
                if !currentRow.isEmpty { currentTableRows.append(currentRow) }
                currentRow = []
            case "tbl":
                if let rendered = Self.renderTable(currentTableRows) {
                    blocks.append(rendered)
                }
                currentTableRows = []
                inTable = false
            default:
                break
            }
        }

        private static func localName(_ name: String) -> String {
            if let colon = name.lastIndex(of: ":") {
                return String(name[name.index(after: colon)...])
            }
            return name
        }

        private static func parseHeadingLevel(_ style: String) -> Int? {
            let lower = style.lowercased()
            if lower == "title" { return 1 }
            if lower.hasPrefix("heading"), let n = Int(lower.dropFirst("heading".count)) {
                return min(max(n, 1), 6)
            }
            if lower.hasPrefix("标题"), let n = Int(lower.dropFirst("标题".count).trimmingCharacters(in: .whitespaces)) {
                return min(max(n, 1), 6)
            }
            return nil
        }

        private static func renderTable(_ rows: [[String]]) -> String? {
            guard !rows.isEmpty else { return nil }
            let cols = rows.map(\.count).max() ?? 0
            guard cols > 0 else { return nil }
            func padded(_ row: [String]) -> String {
                let cells = row + Array(repeating: "", count: max(0, cols - row.count))
                return "| " + cells.joined(separator: " | ") + " |"
            }
            var lines = [padded(rows[0])]
            lines.append("| " + Array(repeating: "---", count: cols).joined(separator: " | ") + " |")
            for row in rows.dropFirst() {
                lines.append(padded(row))
            }
            return lines.joined(separator: "\n")
        }
    }
}

// MARK: - RTF Extractor

enum KnowledgeRTFExtractor {
    static func extractMarkdown(from url: URL) throws -> String {
        let data = try Data(contentsOf: url, options: .mappedIfSafe)
        let attr = try NSAttributedString(
            data: data,
            options: [.documentType: NSAttributedString.DocumentType.rtf],
            documentAttributes: nil
        )
        return attr.string.trimmingCharacters(in: .whitespacesAndNewlines) + "\n"
    }
}

// MARK: - Go Subprocess Batch Extractor (EPUB & HTML)

enum KnowledgeEngineExtractor {
    struct BatchItem: Encodable, Sendable {
        let id: String
        let source: String
        let output: String
        let kind: String
    }

    struct BatchResult: Decodable, Sendable {
        let id: String
        let title: String?
        let language: String?
        let ok: Bool
        let error: String?
    }

    private struct RequestPayload: Encodable {
        let items: [BatchItem]
    }

    private struct ResponsePayload: Decodable {
        let results: [BatchResult]
    }

    enum Issue: LocalizedError {
        case commandFailed(String)
        case invalidResponse

        var errorDescription: String? {
            switch self {
            case .commandFailed(let detail): "Batch extraction failed: \(detail)"
            case .invalidResponse: "Batch extraction returned unreadable output."
            }
        }
    }

    /// Runs `mdpress desktop-extract` once for a batch of EPUB/HTML sources.
    static func extractBatch(_ items: [BatchItem], executable: URL) async throws -> [BatchResult] {
        guard !items.isEmpty else { return [] }
        let inputData = try JSONEncoder().encode(RequestPayload(items: items))

        return try await Task.detached(priority: .utility) {
            try Task.checkCancellation()
            let process = Process()
            process.executableURL = executable
            process.arguments = ["desktop-extract"]

            let stdinPipe = Pipe()
            let stdoutPipe = Pipe()
            let stderrPipe = Pipe()
            process.standardInput = stdinPipe
            process.standardOutput = stdoutPipe
            process.standardError = stderrPipe

            try process.run()
            try stdinPipe.fileHandleForWriting.write(contentsOf: inputData)
            try stdinPipe.fileHandleForWriting.close()

            let stdoutData = stdoutPipe.fileHandleForReading.readDataToEndOfFile()
            let stderrData = stderrPipe.fileHandleForReading.readDataToEndOfFile()
            process.waitUntilExit()

            guard process.terminationStatus == 0 else {
                let err = String(decoding: stderrData, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
                throw Issue.commandFailed(err.isEmpty ? "exit \(process.terminationStatus)" : err)
            }
            guard let decoded = try? JSONDecoder().decode(ResponsePayload.self, from: stdoutData) else {
                throw Issue.invalidResponse
            }
            return decoded.results
        }.value
    }
}

// MARK: - Markdown Frontmatter & Title Helper

enum KnowledgeTextMetadata {
    /// Extracts a display title from YAML frontmatter `title:`, first `# Heading`, or filename stem.
    /// Returns true if Markdown frontmatter marks this file as an AI-generated Q&A note
    /// (`source: ai-answer` or `generated_by: mdpress-assistant`), which stays searchable
    /// in FTS5 but must never be compiled into source cards or cited as primary evidence.
    static func isAIAnswerNote(_ markdown: String) -> Bool {
        let lines = markdown.components(separatedBy: .newlines)
        guard let first = lines.first,
              first.trimmingCharacters(in: .whitespaces) == "---" else {
            return false
        }
        for idx in 1..<min(lines.count, 40) {
            let trimmed = lines[idx].trimmingCharacters(in: .whitespaces)
            if trimmed == "---" || trimmed == "..." { break }
            guard let colon = trimmed.firstIndex(of: ":") else { continue }
            let key = trimmed[..<colon].trimmingCharacters(in: .whitespaces).lowercased()
            let rawValue = trimmed[trimmed.index(after: colon)...]
                .trimmingCharacters(in: .whitespaces)
                .trimmingCharacters(in: CharacterSet(charactersIn: "\"'"))
                .lowercased()
            if (key == "source" && rawValue == "ai-answer")
                || (key == "generated_by" && rawValue == "mdpress-assistant") {
                return true
            }
        }
        return false
    }

    static func title(in markdown: String, fallbackPath: String) -> String {
        let lines = markdown.split(separator: "\n", omittingEmptySubsequences: false)
        var bodyStart = 0
        if lines.first?.trimmingCharacters(in: .whitespaces) == "---" {
            for idx in 1..<lines.count {
                let trimmed = lines[idx].trimmingCharacters(in: .whitespaces)
                if trimmed == "---" || trimmed == "..." {
                    bodyStart = idx + 1
                    break
                }
                if trimmed.lowercased().hasPrefix("title:") {
                    let raw = trimmed.dropFirst("title:".count).trimmingCharacters(in: .whitespaces)
                    let unquoted = raw.trimmingCharacters(in: CharacterSet(charactersIn: "\"'"))
                    if !unquoted.isEmpty { return unquoted }
                }
            }
        }
        for idx in bodyStart..<min(lines.count, bodyStart + 40) {
            let trimmed = lines[idx].trimmingCharacters(in: .whitespaces)
            if trimmed.hasPrefix("# ") {
                let heading = trimmed.dropFirst(2).trimmingCharacters(in: .whitespaces)
                if !heading.isEmpty { return heading }
            }
        }
        return ((fallbackPath as NSString).lastPathComponent as NSString).deletingPathExtension
    }
}

// MARK: - Knowledge Base Ingestion Coordinator

/// Manages incremental folder ingestion, FTS5 indexing, and the independent OCR queue.
@MainActor
final class KnowledgeIngestCoordinator: ObservableObject {
    struct Progress: Equatable, Sendable {
        var indexedCount = 0
        var totalCount = 0
        var pendingOCRPages = 0
        var failedCount = 0
        var isIngesting = false
        var isOCRRunning = false
        var isPaused = false
        var isOCRPausedForPower = false
    }

    @Published private(set) var progress = Progress()
    @Published private(set) var record: KnowledgeBaseRecord
    @Published private(set) var lastError: String?

    let root: URL
    let index: KnowledgeIndex
    private let store: KnowledgeBaseStore
    private let executable: URL
    private let stateURL: URL
    private let extractedCacheDir: URL
    private var rules: KnowledgeIgnoreRules
    private var localState: KnowledgeLocalState

    private var ingestTask: Task<Void, Never>?
    private var ocrTask: Task<Void, Never>?
    private var prioritizedOCRSources: [String] = []
    private var powerObserver: NSObjectProtocol?

    var onSourcesChanged: (() -> Void)?
    var onSourcePathRenamed: ((_ sourceID: String, _ oldPath: String, _ newPath: String) -> Void)?
    /// Returns path -> sourceID mappings already registered in `.mdpress/knowledge/sources/*.md` (multi-Mac ID stability).
    var registeredFrontmatterPaths: (() -> [String: String])?
    /// Optional hook to reuse extracted Markdown already synced by another Mac in `.mdpress/knowledge/text/<source_id>.md`
    /// when `contentHash` matches, avoiding duplicate PDF extraction and Vision OCR.
    var loadSyncedExtractedText: ((_ sourceID: String, _ contentHash: String) -> String?)?
    /// Optional hook to mirror extracted Markdown for non-MD/TXT sources to `.mdpress/knowledge/text/<source_id>.md`.
    var onExtractedTextReady: ((_ sourceID: String, _ markdown: String) -> Void)?

    /// Entries needing user attention (failed, skipped limit, pending iCloud download).
    var attentionEntries: [KnowledgeLocalState.Entry] {
        localState.entries.values
            .filter { $0.status == .failed || $0.status == .skippedLimit || $0.status == .pendingDownload }
            .sorted { ($0.primaryPath ?? $0.sourceID) < ($1.primaryPath ?? $1.sourceID) }
    }

    init(root: URL, record: KnowledgeBaseRecord, store: KnowledgeBaseStore, executable: URL) throws {
        self.root = root.resolvingSymlinksInPath().standardizedFileURL
        self.record = record
        self.store = store
        self.executable = executable
        self.stateURL = store.stateFileURL(for: record.id)
        self.extractedCacheDir = store.extractedCacheDirectory(for: record.id)
        self.rules = KnowledgeIgnoreRules.load(in: self.root)
        self.localState = KnowledgeLocalState.load(from: self.stateURL)
        self.index = try KnowledgeIndex(databaseURL: store.indexDatabaseURL(for: record.id), storageMode: .standard)

        try FileManager.default.createDirectory(at: extractedCacheDir, withIntermediateDirectories: true)
        refreshProgressCounts()

        powerObserver = NotificationCenter.default.addObserver(
            forName: NSNotification.Name.NSProcessInfoPowerStateDidChange,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor [weak self] in self?.resumeOCRIfAllowed() }
        }
    }

    deinit {
        if let powerObserver { NotificationCenter.default.removeObserver(powerObserver) }
        ingestTask?.cancel()
        ocrTask?.cancel()
    }

    func updateRecord(_ updated: KnowledgeBaseRecord) {
        record = updated
        resumeOCRIfAllowed()
    }

    func makeMonitorFilter() -> ProjectTreeMonitor.PathFilter {
        rules.makeMonitorFilter()
    }

    /// Scans the whole folder and ingests new or modified sources incrementally.
    func syncAll() {
        guard !progress.isPaused else { return }
        ingestTask?.cancel()
        rules = KnowledgeIgnoreRules.load(in: root)
        let rootURL = root
        let currentRules = rules
        progress.isIngesting = true
        ingestTask = Task { [weak self] in
            guard let self else { return }
            defer {
                self.progress.isIngesting = false
                self.refreshProgressCounts()
            }
            let discovered = await Task.detached(priority: .utility) {
                Self.scanSupportedFiles(in: rootURL, rules: currentRules)
            }.value
            guard !Task.isCancelled else { return }
            await self.reconcile(discoveredPaths: discovered)
            self.resumeOCRIfAllowed()
        }
    }

    /// Applies an incremental change batch reported by `ProjectTreeMonitor`.
    func applyChanges(_ change: ProjectTreeMonitor.Change) {
        guard !progress.isPaused else { return }
        if change.structural {
            syncAll()
            return
        }
        let changedPaths = Array(change.paths).sorted()
        guard !changedPaths.isEmpty else { return }
        ingestTask?.cancel()
        progress.isIngesting = true
        ingestTask = Task { [weak self] in
            guard let self else { return }
            defer {
                self.progress.isIngesting = false
                self.refreshProgressCounts()
            }
            await self.ingestSpecificPaths(changedPaths)
            self.resumeOCRIfAllowed()
        }
    }

    func togglePause() {
        progress.isPaused.toggle()
        if progress.isPaused {
            ingestTask?.cancel()
            ocrTask?.cancel()
            progress.isIngesting = false
            progress.isOCRRunning = false
        } else {
            syncAll()
        }
    }

    /// Prioritizes OCR for a specific source even when on battery power.
    func prioritizeOCR(sourceID: String) {
        prioritizedOCRSources.removeAll { $0 == sourceID }
        prioritizedOCRSources.insert(sourceID, at: 0)
        startOCRQueue(ignorePowerConstraint: true)
    }

    func stop() {
        ingestTask?.cancel()
        ocrTask?.cancel()
        ingestTask = nil
        ocrTask = nil
        progress.isIngesting = false
        progress.isOCRRunning = false
    }

    // MARK: - Reconciliation & Extraction

    private struct DiscoveredFile: Sendable {
        let relativePath: String
        let kind: KnowledgeSourceKind
        let modificationDate: Date?
        let fileSize: Int64
        let isPendingICloudDownload: Bool
    }

    private nonisolated static func scanSupportedFiles(in root: URL, rules: KnowledgeIgnoreRules) -> [DiscoveredFile] {
        let fm = FileManager.default
        let keys: Set<URLResourceKey> = [
            .isDirectoryKey, .isRegularFileKey, .isSymbolicLinkKey, .isPackageKey,
            .fileSizeKey, .contentModificationDateKey, .ubiquitousItemDownloadingStatusKey
        ]
        var results: [DiscoveredFile] = []

        func walk(_ dir: URL, parent: String) {
            if Task.isCancelled { return }
            let children = (try? fm.contentsOfDirectory(at: dir, includingPropertiesForKeys: Array(keys), options: [])) ?? []
            for url in children {
                if Task.isCancelled { return }
                let name = url.lastPathComponent
                let relative = parent.isEmpty ? name : "\(parent)/\(name)"
                guard let values = try? url.resourceValues(forKeys: keys) else { continue }
                if values.isSymbolicLink == true || values.isPackage == true { continue }
                let isDir = values.isDirectory == true
                if rules.isExcluded(relativePath: relative, isDirectory: isDir) { continue }
                if isDir {
                    walk(url, parent: relative)
                    continue
                }
                guard values.isRegularFile == true else { continue }
                let kind = KnowledgeSourceKind(pathExtension: url.pathExtension)
                guard kind.isSupported else { continue }
                let pendingDL = values.ubiquitousItemDownloadingStatus == .notDownloaded
                results.append(DiscoveredFile(
                    relativePath: relative,
                    kind: kind,
                    modificationDate: values.contentModificationDate,
                    fileSize: Int64(values.fileSize ?? 0),
                    isPendingICloudDownload: pendingDL
                ))
            }
        }

        walk(root, parent: "")
        return results.sorted { $0.relativePath < $1.relativePath }
    }

    private func reconcile(discoveredPaths: [DiscoveredFile]) async {
        let presentPaths = Set(discoveredPaths.map(\.relativePath))
        let previousPaths = Set(localState.pathToSourceID.keys)
        let disappeared = previousPaths.subtracting(presentPaths)

        // Identify files that need hashing (new or changed mtime/size).
        var needsProcess: [DiscoveredFile] = []
        for file in discoveredPaths {
            if let sourceID = localState.pathToSourceID[file.relativePath],
               let entry = localState.entries[sourceID],
               !file.isPendingICloudDownload,
               entry.fileModificationDate == file.modificationDate,
               entry.fileSize == file.fileSize,
               entry.status != .pendingDownload {
                continue
            }
            needsProcess.append(file)
        }

        // Handle renames before deletions: if a disappeared path matches a newly appeared file's content hash,
        // keep the same sourceID and only update its path in SQLite!
        var disappearedByHash: [String: (sourceID: String, oldPath: String)] = [:]
        for oldPath in disappeared {
            if let sourceID = localState.pathToSourceID[oldPath],
               let entry = localState.entries[sourceID] {
                disappearedByHash[entry.contentHash] = (sourceID, oldPath)
            }
        }

        let frontmatterPaths = registeredFrontmatterPaths?() ?? [:]
        var remainingToExtract: [(file: DiscoveredFile, sourceID: String, hash: String)] = []
        var renamedOldPaths = Set<String>()

        progress.totalCount = discoveredPaths.count
        for file in needsProcess {
            guard !Task.isCancelled else { return }
            if file.isPendingICloudDownload {
                let syntheticHash = KnowledgeHash.sha256(of: "icloud:\(file.relativePath)")
                let (sourceID, _) = localState.resolveSourceID(forPath: file.relativePath, contentHash: syntheticHash,
                                                               existingFrontmatterPaths: frontmatterPaths)
                localState.record(.init(
                    sourceID: sourceID, paths: [file.relativePath], contentHash: syntheticHash,
                    kind: file.kind, status: .pendingDownload, errorMessage: nil,
                    pendingOCRPages: [], fileModificationDate: file.modificationDate, fileSize: file.fileSize
                ))
                continue
            }
            if file.fileSize > KnowledgeIgnoreRules.maxFileBytes {
                let syntheticHash = KnowledgeHash.sha256(of: "limit:\(file.relativePath):\(file.fileSize)")
                let (sourceID, _) = localState.resolveSourceID(forPath: file.relativePath, contentHash: syntheticHash,
                                                               existingFrontmatterPaths: frontmatterPaths)
                localState.record(.init(
                    sourceID: sourceID, paths: [file.relativePath], contentHash: syntheticHash,
                    kind: file.kind, status: .skippedLimit,
                    errorMessage: words("File exceeds 200 MB limit.", "文件超过 200 MB 上限。"),
                    pendingOCRPages: [], fileModificationDate: file.modificationDate, fileSize: file.fileSize
                ))
                continue
            }

            let fileURL = root.appendingPathComponent(file.relativePath)
            guard let hash = await Task.detached(priority: .utility, operation: { try? KnowledgeHash.sha256(of: fileURL) }).value else {
                continue
            }

            // Detect rename/move in the same batch.
            if localState.pathToSourceID[file.relativePath] == nil,
               let renamed = disappearedByHash[hash],
               var existingEntry = localState.entries[renamed.sourceID] {
                localState.pathToSourceID.removeValue(forKey: renamed.oldPath)
                existingEntry.paths.removeAll { $0 == renamed.oldPath }
                if !existingEntry.paths.contains(file.relativePath) {
                    existingEntry.paths = (existingEntry.paths + [file.relativePath]).sorted()
                }
                existingEntry.fileModificationDate = file.modificationDate
                existingEntry.fileSize = file.fileSize
                localState.record(existingEntry)
                renamedOldPaths.insert(renamed.oldPath)
                if let primary = existingEntry.primaryPath {
                    try? index.updatePath(sourceID: existingEntry.sourceID, path: primary)
                    onSourcePathRenamed?(existingEntry.sourceID, renamed.oldPath, primary)
                }
                continue
            }

            let (sourceID, isDuplicate) = localState.resolveSourceID(forPath: file.relativePath, contentHash: hash,
                                                                   existingFrontmatterPaths: frontmatterPaths)
            if isDuplicate, let existing = localState.entries[sourceID], existing.status == .ok {
                if let primary = existing.primaryPath {
                    try? index.updatePath(sourceID: sourceID, path: primary)
                }
                continue
            }
            remainingToExtract.append((file, sourceID, hash))
        }

        // Remove truly deleted paths (excluding those handled as renames).
        for oldPath in disappeared where !renamedOldPaths.contains(oldPath) {
            if let removed = localState.removePath(oldPath) {
                if let remainingPrimary = removed.remainingPrimaryPath {
                    try? index.updatePath(sourceID: removed.sourceID, path: remainingPrimary)
                } else {
                    try? index.remove(sourceID: removed.sourceID)
                    try? FileManager.default.removeItem(at: extractedMarkdownURL(for: removed.sourceID))
                }
            }
        }

        await extractAndIndex(remainingToExtract)
        try? localState.save(to: stateURL)
        refreshProgressCounts()
        onSourcesChanged?()
    }

    private func ingestSpecificPaths(_ relativePaths: [String]) async {
        let fm = FileManager.default
        var toExtract: [(file: DiscoveredFile, sourceID: String, hash: String)] = []
        for relative in relativePaths {
            guard !Task.isCancelled else { return }
            let url = root.appendingPathComponent(relative)
            guard fm.fileExists(atPath: url.path) else {
                if let removed = localState.removePath(relative) {
                    if let remainingPrimary = removed.remainingPrimaryPath {
                        try? index.updatePath(sourceID: removed.sourceID, path: remainingPrimary)
                    } else {
                        try? index.remove(sourceID: removed.sourceID)
                        try? FileManager.default.removeItem(at: extractedMarkdownURL(for: removed.sourceID))
                    }
                }
                continue
            }
            let kind = KnowledgeSourceKind(pathExtension: url.pathExtension)
            guard kind.isSupported, !rules.isExcluded(relativePath: relative, isDirectory: false) else { continue }
            let keys: Set<URLResourceKey> = [.fileSizeKey, .contentModificationDateKey, .ubiquitousItemDownloadingStatusKey]
            let values = try? url.resourceValues(forKeys: keys)
            if values?.ubiquitousItemDownloadingStatus == .notDownloaded { continue }
            let size = Int64(values?.fileSize ?? 0)
            guard size <= KnowledgeIgnoreRules.maxFileBytes else { continue }
            guard let hash = await Task.detached(priority: .utility, operation: { try? KnowledgeHash.sha256(of: url) }).value else {
                continue
            }
            let (sourceID, isDuplicate) = localState.resolveSourceID(forPath: relative, contentHash: hash)
            if isDuplicate, let existing = localState.entries[sourceID], existing.status == .ok { continue }
            let discovered = DiscoveredFile(
                relativePath: relative, kind: kind,
                modificationDate: values?.contentModificationDate,
                fileSize: size, isPendingICloudDownload: false
            )
            toExtract.append((discovered, sourceID, hash))
        }
        await extractAndIndex(toExtract)
        try? localState.save(to: stateURL)
        refreshProgressCounts()
        onSourcesChanged?()
    }

    private func extractAndIndex(_ items: [(file: DiscoveredFile, sourceID: String, hash: String)]) async {
        guard !items.isEmpty else { return }

        // Separate EPUB/HTML for Go batch extraction; process MD/TXT/PDF/DOCX/RTF directly in Swift.
        // First reuse any synced extracted text from another Mac (.mdpress/knowledge/text/<id>.md) to skip re-OCR/extraction!
        var engineItems: [(file: DiscoveredFile, sourceID: String, hash: String)] = []
        var nativeItems: [(file: DiscoveredFile, sourceID: String, hash: String)] = []
        for item in items {
            if item.file.kind.storesExtractedText,
               let syncedMarkdown = loadSyncedExtractedText?(item.sourceID, item.hash),
               !syncedMarkdown.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                let cacheURL = extractedMarkdownURL(for: item.sourceID)
                let idx = index
                let ok = await Task.detached(priority: .utility) { () -> Bool in
                    try? Data(syncedMarkdown.utf8).write(to: cacheURL, options: .atomic)
                    let title = KnowledgeTextMetadata.title(in: syncedMarkdown, fallbackPath: item.file.relativePath)
                    let lang = TextLanguage.dominant(in: String(syncedMarkdown.prefix(20_000)))
                    let record = KnowledgeIndex.SourceRecord(
                        id: item.sourceID, path: item.file.relativePath, title: title,
                        contentHash: item.hash, kind: item.file.kind.rawValue,
                        status: "ok", language: lang
                    )
                    return (try? idx.upsert(source: record, text: syncedMarkdown)) != nil
                }.value
                var paths = localState.entries[item.sourceID]?.paths ?? []
                if !paths.contains(item.file.relativePath) { paths = (paths + [item.file.relativePath]).sorted() }
                localState.record(.init(
                    sourceID: item.sourceID, paths: paths, contentHash: item.hash,
                    kind: item.file.kind, status: ok ? .ok : .failed,
                    errorMessage: ok ? nil : "Could not index synced extracted text",
                    pendingOCRPages: [],
                    fileModificationDate: item.file.modificationDate, fileSize: item.file.fileSize
                ))
                refreshProgressCounts()
                continue
            }
            switch item.file.kind {
            case .epub, .html: engineItems.append(item)
            default: nativeItems.append(item)
            }
        }

        // 1. Native Swift extraction (MD, TXT, PDF text layer, DOCX, RTF).
        for item in nativeItems {
            guard !Task.isCancelled else { return }
            let url = root.appendingPathComponent(item.file.relativePath)
            let cacheURL = extractedMarkdownURL(for: item.sourceID)
            let idx = index

            let outcome: Result<(title: String, language: String?, status: KnowledgeLocalState.Entry.Status, ocrPages: [Int]), Error> =
            await Task.detached(priority: .utility) {
                do {
                    let markdown: String
                    let title: String
                    let language: String?
                    var ocrPages: [Int] = []

                    switch item.file.kind {
                    case .markdown, .text:
                        markdown = try String(contentsOf: url, encoding: .utf8)
                        title = KnowledgeTextMetadata.title(in: markdown, fallbackPath: item.file.relativePath)
                        language = TextLanguage.dominant(in: String(markdown.prefix(20_000)))
                    case .pdf:
                        let pdf = try KnowledgePDFExtractor.extractTextLayer(from: url)
                        markdown = pdf.markdown
                        title = pdf.title
                        language = pdf.language
                        ocrPages = pdf.pendingOCRPages
                        try Data(markdown.utf8).write(to: cacheURL, options: .atomic)
                    case .docx:
                        markdown = try KnowledgeDOCXExtractor.extractMarkdown(from: url)
                        title = KnowledgeTextMetadata.title(in: markdown, fallbackPath: item.file.relativePath)
                        language = TextLanguage.dominant(in: String(markdown.prefix(20_000)))
                        try Data(markdown.utf8).write(to: cacheURL, options: .atomic)
                    case .rtf:
                        markdown = try KnowledgeRTFExtractor.extractMarkdown(from: url)
                        title = KnowledgeTextMetadata.title(in: markdown, fallbackPath: item.file.relativePath)
                        language = TextLanguage.dominant(in: String(markdown.prefix(20_000)))
                        try Data(markdown.utf8).write(to: cacheURL, options: .atomic)
                    case .epub, .html, .unsupported:
                        return .success(("", nil, .failed, []))
                    }

                    let status: KnowledgeLocalState.Entry.Status = ocrPages.isEmpty ? .ok : .partialOCR
                    let recordKind = (item.file.kind == .markdown && KnowledgeTextMetadata.isAIAnswerNote(markdown))
                        ? "ai-answer"
                        : item.file.kind.rawValue
                    let record = KnowledgeIndex.SourceRecord(
                        id: item.sourceID,
                        path: item.file.relativePath,
                        title: title,
                        contentHash: item.hash,
                        kind: recordKind,
                        status: status.rawValue,
                        language: language
                    )
                    try idx.upsert(source: record, text: markdown)
                    return .success((title, language, status, ocrPages))
                } catch {
                    return .failure(error)
                }
            }.value

            var paths = localState.entries[item.sourceID]?.paths ?? []
            if !paths.contains(item.file.relativePath) { paths = (paths + [item.file.relativePath]).sorted() }
            switch outcome {
            case .success(let info):
                localState.record(.init(
                    sourceID: item.sourceID, paths: paths, contentHash: item.hash,
                    kind: item.file.kind, status: info.status, errorMessage: nil,
                    pendingOCRPages: info.ocrPages,
                    fileModificationDate: item.file.modificationDate, fileSize: item.file.fileSize
                ))
                if item.file.kind.storesExtractedText, let mirrored = try? String(contentsOf: cacheURL, encoding: .utf8) {
                    onExtractedTextReady?(item.sourceID, mirrored)
                }
            case .failure(let error):
                localState.record(.init(
                    sourceID: item.sourceID, paths: paths, contentHash: item.hash,
                    kind: item.file.kind, status: .failed, errorMessage: error.localizedDescription,
                    pendingOCRPages: [],
                    fileModificationDate: item.file.modificationDate, fileSize: item.file.fileSize
                ))
            }
            refreshProgressCounts()
        }

        // 2. Batch EPUB/HTML extraction via Go `mdpress desktop-extract` (chunks of 24).
        let chunkSize = 24
        var start = 0
        while start < engineItems.count {
            guard !Task.isCancelled else { return }
            let slice = Array(engineItems[start..<min(start + chunkSize, engineItems.count)])
            start += chunkSize
            let batchRequest = slice.map { item in
                KnowledgeEngineExtractor.BatchItem(
                    id: item.sourceID,
                    source: root.appendingPathComponent(item.file.relativePath).path,
                    output: extractedMarkdownURL(for: item.sourceID).path,
                    kind: item.file.kind.rawValue
                )
            }
            do {
                let results = try await KnowledgeEngineExtractor.extractBatch(batchRequest, executable: executable)
                let byID = Dictionary(uniqueKeysWithValues: results.map { ($0.id, $0) })
                for item in slice {
                    var paths = localState.entries[item.sourceID]?.paths ?? []
                    if !paths.contains(item.file.relativePath) { paths = (paths + [item.file.relativePath]).sorted() }
                    guard let res = byID[item.sourceID], res.ok else {
                        localState.record(.init(
                            sourceID: item.sourceID, paths: paths, contentHash: item.hash,
                            kind: item.file.kind, status: .failed,
                            errorMessage: byID[item.sourceID]?.error ?? "Extraction failed",
                            pendingOCRPages: [],
                            fileModificationDate: item.file.modificationDate, fileSize: item.file.fileSize
                        ))
                        continue
                    }
                    let cacheURL = extractedMarkdownURL(for: item.sourceID)
                    let idx = index
                    let indexedOK = await Task.detached(priority: .utility) { () -> Bool in
                        guard let markdown = try? String(contentsOf: cacheURL, encoding: .utf8) else { return false }
                        let title = (res.title?.isEmpty == false ? res.title! : nil)
                            ?? KnowledgeTextMetadata.title(in: markdown, fallbackPath: item.file.relativePath)
                        let lang = (res.language?.isEmpty == false ? res.language : nil)
                            ?? TextLanguage.dominant(in: String(markdown.prefix(20_000)))
                        let record = KnowledgeIndex.SourceRecord(
                            id: item.sourceID, path: item.file.relativePath, title: title,
                            contentHash: item.hash, kind: item.file.kind.rawValue,
                            status: "ok", language: lang
                        )
                        return (try? idx.upsert(source: record, text: markdown)) != nil
                    }.value
                    localState.record(.init(
                        sourceID: item.sourceID, paths: paths, contentHash: item.hash,
                        kind: item.file.kind, status: indexedOK ? .ok : .failed,
                        errorMessage: indexedOK ? nil : "Could not index extracted text",
                        pendingOCRPages: [],
                        fileModificationDate: item.file.modificationDate, fileSize: item.file.fileSize
                    ))
                    if indexedOK, let mirrored = try? String(contentsOf: cacheURL, encoding: .utf8) {
                        onExtractedTextReady?(item.sourceID, mirrored)
                    }
                }
            } catch {
                lastError = error.localizedDescription
            }
            refreshProgressCounts()
        }
    }

    // MARK: - Independent OCR Queue

    private func resumeOCRIfAllowed() {
        let hasPendingOCR = localState.entries.values.contains { !$0.pendingOCRPages.isEmpty }
        guard hasPendingOCR, !progress.isPaused else {
            progress.isOCRPausedForPower = false
            return
        }
        let powerOK = !KnowledgePowerState.isLowPowerModeEnabled
            && (!record.ocrOnlyOnACPower || KnowledgePowerState.isOnACPower)
        if !powerOK && prioritizedOCRSources.isEmpty {
            ocrTask?.cancel()
            progress.isOCRRunning = false
            progress.isOCRPausedForPower = true
            return
        }
        progress.isOCRPausedForPower = false
        startOCRQueue(ignorePowerConstraint: !prioritizedOCRSources.isEmpty)
    }

    private func startOCRQueue(ignorePowerConstraint: Bool) {
        guard ocrTask == nil else { return }
        ocrTask = Task { [weak self] in
            guard let self else { return }
            self.progress.isOCRRunning = true
            defer {
                self.ocrTask = nil
                self.progress.isOCRRunning = false
                self.refreshProgressCounts()
            }

            while !Task.isCancelled && !self.progress.isPaused {
                let nextEntry: KnowledgeLocalState.Entry?
                if let priorityID = self.prioritizedOCRSources.first,
                   let entry = self.localState.entries[priorityID], !entry.pendingOCRPages.isEmpty {
                    nextEntry = entry
                } else {
                    self.prioritizedOCRSources.removeAll()
                    if !ignorePowerConstraint {
                        let powerOK = !KnowledgePowerState.isLowPowerModeEnabled
                            && (!self.record.ocrOnlyOnACPower || KnowledgePowerState.isOnACPower)
                        if !powerOK {
                            self.progress.isOCRPausedForPower = true
                            return
                        }
                    }
                    nextEntry = self.localState.entries.values
                        .filter { !$0.pendingOCRPages.isEmpty }
                        .sorted { ($0.primaryPath ?? "") < ($1.primaryPath ?? "") }
                        .first
                }

                guard var entry = nextEntry, let relativePath = entry.primaryPath else { return }
                let pdfURL = self.root.appendingPathComponent(relativePath)
                let cacheURL = self.extractedMarkdownURL(for: entry.sourceID)
                let pagesToRecognize = entry.pendingOCRPages
                var markdown = (try? String(contentsOf: cacheURL, encoding: .utf8)) ?? ""

                for pageIndex in pagesToRecognize {
                    guard !Task.isCancelled && !self.progress.isPaused else { return }
                    let recognized = await Task.detached(priority: .background) {
                        try? KnowledgePDFExtractor.recognizePage(in: pdfURL, pageIndex: pageIndex)
                    }.value
                    if let recognized, !recognized.isEmpty {
                        markdown = KnowledgePDFExtractor.spliceOCRPage(into: markdown, pageNumber: pageIndex + 1, ocrMarkdown: recognized)
                    }
                    entry.pendingOCRPages.removeAll { $0 == pageIndex }
                    if entry.pendingOCRPages.isEmpty {
                        entry.status = .ok
                        self.prioritizedOCRSources.removeAll { $0 == entry.sourceID }
                    }
                    self.localState.record(entry)
                    self.refreshProgressCounts()
                }

                // Persist merged Markdown and re-index this PDF source atomically.
                let idx = self.index
                let finalEntry = entry
                let finalMarkdown = markdown
                await Task.detached(priority: .utility) {
                    try? Data(finalMarkdown.utf8).write(to: cacheURL, options: .atomic)
                    let title = KnowledgeTextMetadata.title(in: finalMarkdown, fallbackPath: relativePath)
                    let lang = TextLanguage.dominant(in: String(finalMarkdown.prefix(20_000)))
                    let src = KnowledgeIndex.SourceRecord(
                        id: finalEntry.sourceID, path: relativePath, title: title,
                        contentHash: finalEntry.contentHash, kind: finalEntry.kind.rawValue,
                        status: finalEntry.status.rawValue, language: lang
                    )
                    try? idx.upsert(source: src, text: finalMarkdown)
                }.value
                onExtractedTextReady?(finalEntry.sourceID, finalMarkdown)
                try? self.localState.save(to: self.stateURL)
                self.refreshProgressCounts()
            }
        }
    }

    private func extractedMarkdownURL(for sourceID: String) -> URL {
        extractedCacheDir.appendingPathComponent("\(sourceID).md")
    }

    private func refreshProgressCounts() {
        let entries = Array(localState.entries.values)
        progress.indexedCount = entries.filter { $0.status == .ok || $0.status == .partialOCR }.count
        progress.totalCount = max(progress.totalCount, entries.count)
        progress.pendingOCRPages = entries.reduce(0) { $0 + $1.pendingOCRPages.count }
        progress.failedCount = entries.filter { $0.status == .failed || $0.status == .skippedLimit }.count
    }
}
