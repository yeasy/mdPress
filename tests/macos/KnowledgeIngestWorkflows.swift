import AppKit
import Foundation
import PDFKit
import zlib

@main
struct KnowledgeIngestWorkflows {
    @MainActor
    static func main() async throws {
        guard CommandLine.arguments.count >= 2 else {
            fputs("Usage: KnowledgeIngestWorkflows <path-to-mdpress-binary>\n", stderr)
            exit(2)
        }
        let engine = URL(fileURLWithPath: CommandLine.arguments[1])

        testIgnoreRules()
        testSourceIdentity()
        try testGitIgnoreIdempotency()
        try await testDOCXExtraction(engine: engine)
        try testPDFExtractionAndSplicing()
        try await testEndToEndIngestionAndRename(engine: engine)
        try await testSyncedExtractedTextReuse(engine: engine)
        print("KnowledgeBase and KnowledgeIngest tests passed.")
    }

    private static func testIgnoreRules() {
        let rules = KnowledgeIgnoreRules(ignoreFileContent: """
        # Comment
        drafts/
        *.tmp
        !important.tmp
        private/*.md
        """)

        precondition(rules.isExcluded(relativePath: ".git/config", isDirectory: false))
        precondition(rules.isExcluded(relativePath: "node_modules/a.md", isDirectory: false))
        precondition(rules.isExcluded(relativePath: ".venv/readme.md", isDirectory: false))
        precondition(rules.isExcluded(relativePath: "build/output.html", isDirectory: false))
        precondition(rules.isExcluded(relativePath: ".env.local", isDirectory: false))
        precondition(rules.isExcluded(relativePath: "keys/server.pem", isDirectory: false))
        precondition(rules.isExcluded(relativePath: "my_secret_notes.md", isDirectory: false))
        precondition(rules.isExcluded(relativePath: "id_ed25519", isDirectory: false))
        precondition(rules.isExcluded(relativePath: "drafts", isDirectory: true))
        precondition(!rules.isExcluded(relativePath: "drafts", isDirectory: false))
        precondition(rules.isExcluded(relativePath: "scratch.tmp", isDirectory: false))
        precondition(!rules.isExcluded(relativePath: "important.tmp", isDirectory: false))
        precondition(rules.isExcluded(relativePath: "private/a.md", isDirectory: false))
        precondition(!rules.isExcluded(relativePath: "notes/a.md", isDirectory: false))
    }

    private static func testSourceIdentity() {
        var state = KnowledgeLocalState()
        let h1 = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
        let (id1, dup1) = state.resolveSourceID(forPath: "b/note.md", contentHash: h1)
        precondition(id1 == "abcdef012345" && !dup1, "Unexpected first ID: \(id1)")
        state.record(.init(sourceID: id1, paths: ["b/note.md"], contentHash: h1, kind: .markdown,
                           status: .ok, errorMessage: nil, pendingOCRPages: [], fileModificationDate: nil, fileSize: 10))

        // Duplicate content at an earlier path shares sourceID and updates primary path lexicographically.
        let (id2, dup2) = state.resolveSourceID(forPath: "a/copy.md", contentHash: h1)
        precondition(id2 == id1 && dup2, "Duplicate should share sourceID")
        precondition(state.entries[id1]?.primaryPath == "a/copy.md", "Lexicographically first path should be primary")

        // In-place edit keeps the same sourceID even with a brand new hash.
        let h2 = "9999999999990000000000000000000000000000000000000000000000000000"
        let (idEdited, dupEdited) = state.resolveSourceID(forPath: "a/copy.md", contentHash: h2)
        precondition(idEdited == id1 && !dupEdited, "In-place edit must preserve sourceID")

        // Prefix collision produces -2 suffix.
        let hCollision = "abcdef012345ffffffffffffffffffffffffffffffffffffffffffffffffffff"
        let (id3, dup3) = state.resolveSourceID(forPath: "c/other.md", contentHash: hCollision)
        precondition(id3 == "abcdef012345-2" && !dup3, "Expected collision suffix -2, got \(id3)")

        // Verify AI answer note frontmatter detection.
        precondition(FolderProjectSnapshot.isAIAnswerNote("---\ntitle: \"Q\"\nsource: \"ai-answer\"\n---\n# Q\n"))
        precondition(FolderProjectSnapshot.isAIAnswerNote("---\ngenerated_by: mdpress-assistant\n---\n# Q\n"))
        precondition(!FolderProjectSnapshot.isAIAnswerNote("---\ntitle: \"Regular Note\"\n---\n# Body\n"))

        // Deleting primary path falls back to secondary path.
        let removed = state.removePath("a/copy.md")
        precondition(removed?.sourceID == id1 && removed?.remainingPrimaryPath == "b/note.md")
    }

    private static func testGitIgnoreIdempotency() throws {
        let fm = FileManager.default
        let dir = fm.temporaryDirectory.appendingPathComponent("kb-gitignore-\(UUID().uuidString)")
        try fm.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? fm.removeItem(at: dir) }

        try Data("*.log\n".utf8).write(to: dir.appendingPathComponent(".gitignore"))
        try KnowledgeGitIgnore.ensureIgnored(in: dir)
        try KnowledgeGitIgnore.ensureIgnored(in: dir) // second call must be a no-op
        let content = try String(contentsOf: dir.appendingPathComponent(".gitignore"), encoding: .utf8)
        let occurrences = content.components(separatedBy: ".mdpress/knowledge/").count - 1
        precondition(occurrences == 1, "Expected exactly 1 .mdpress/knowledge/ entry in .gitignore, got \(occurrences): \(content)")
    }

    private static func testDOCXExtraction(engine: URL) async throws {
        let fm = FileManager.default
        let dir = fm.temporaryDirectory.appendingPathComponent("kb-docx-\(UUID().uuidString)")
        try fm.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? fm.removeItem(at: dir) }

        let docxURL = dir.appendingPathComponent("spec.docx")
        let xml = """
        <?xml version="1.0" encoding="UTF-8" standalone="yes"?>
        <w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
          <w:body>
            <w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Architecture Plan</w:t></w:r></w:p>
            <w:p>
              <w:r><w:t>Keep </w:t></w:r>
              <w:del><w:r><w:delText>deleted text</w:delText></w:r></w:del>
              <w:ins><w:r><w:t>accepted text</w:t></w:r></w:ins>
            </w:p>
            <w:p><w:pPr><w:numPr><w:ilvl w:val="0"/></w:numPr></w:pPr><w:r><w:t>Bullet item one</w:t></w:r></w:p>
            <w:tbl>
              <w:tr><w:tc><w:p><w:r><w:t>Module</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Role</w:t></w:r></w:p></w:tc></w:tr>
              <w:tr><w:tc><w:p><w:r><w:t>Index</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>FTS5</w:t></w:r></w:p></w:tc></w:tr>
            </w:tbl>
          </w:body>
        </w:document>
        """
        try writeMinimalZIP(entryName: "word/document.xml", content: Data(xml.utf8), to: docxURL)

        let output = dir.appendingPathComponent("spec.md")
        let results = try await KnowledgeEngineExtractor.extractBatch(
            [.init(id: "spec", source: docxURL.path, output: output.path, kind: "docx")], executable: engine)
        precondition(results.first?.ok == true, "DOCX extraction failed: \(results)")
        let md = try String(contentsOf: output, encoding: .utf8)
        precondition(md.contains("# Architecture Plan"), "Missing heading in DOCX markdown: \(md)")
        precondition(md.contains("Keep accepted text"), "Missing accepted revision text: \(md)")
        precondition(!md.contains("deleted text"), "Deleted revision should be ignored: \(md)")
        precondition(md.contains("- Bullet item one"), "Missing bullet list item: \(md)")
        precondition(md.contains("| Module | Role |"), "Missing Markdown table: \(md)")
    }

    private static func testPDFExtractionAndSplicing() throws {
        let fm = FileManager.default
        let dir = fm.temporaryDirectory.appendingPathComponent("kb-pdf-\(UUID().uuidString)")
        try fm.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? fm.removeItem(at: dir) }

        let pdfURL = dir.appendingPathComponent("paper.pdf")
        try writeTestPDF(pages: [
            "Page one introduces scaled dot product attention mechanisms.",
            "", // blank / scan-like page needing OCR
            "Page three evaluates BLEU scores on translation benchmarks."
        ], to: pdfURL)

        let result = try KnowledgePDFExtractor.extractTextLayer(from: pdfURL)
        precondition(result.pageCount == 3, "Expected 3 pages, got \(result.pageCount)")
        precondition(result.pendingOCRPages == [1], "Expected page index 1 pending OCR, got \(result.pendingOCRPages)")
        precondition(result.markdown.contains("<!-- page 1 -->"))
        precondition(result.markdown.contains("<!-- page 3 -->"))
        precondition(result.markdown.contains("scaled dot product attention"))

        let spliced = KnowledgePDFExtractor.spliceOCRPage(into: result.markdown, pageNumber: 2, ocrMarkdown: "Recognized diagram caption on page two.")
        precondition(spliced.contains("<!-- page 2 -->\n\nRecognized diagram caption on page two."), "OCR splice failed: \(spliced)")
    }

    @MainActor
    private static func testEndToEndIngestionAndRename(engine: URL) async throws {
        let fm = FileManager.default
        let root = fm.temporaryDirectory.appendingPathComponent("kb-e2e-\(UUID().uuidString)")
        let storeDir = fm.temporaryDirectory.appendingPathComponent("kb-store-\(UUID().uuidString)")
        let environment = ProcessInfo.processInfo.environment
        setenv("MDPRESS_CACHE_DIR", storeDir.path, 1)
        unsetenv("MDPRESS_DISABLE_CACHE")
        defer {
            for name in ["MDPRESS_CACHE_DIR", "MDPRESS_DISABLE_CACHE"] {
                if let value = environment[name] { setenv(name, value, 1) } else { unsetenv(name) }
            }
        }
        try fm.createDirectory(at: root, withIntermediateDirectories: true)
        defer {
            try? fm.removeItem(at: root)
            try? fm.removeItem(at: storeDir)
        }

        try Data("ignored.md\n".utf8).write(to: root.appendingPathComponent(".mdpressignore"))
        try Data("API_KEY=supersecret\n".utf8).write(to: root.appendingPathComponent(".env"))
        try Data("# Secret\n\nShould not be indexed.\n".utf8).write(to: root.appendingPathComponent("ignored.md"))
        try Data("# 本地知识库\n\n无需手工打标签即可自动吸收和检索资料。\n".utf8).write(to: root.appendingPathComponent("intro.md"))
        try Data("<!doctype html><html><head><title>HTML Note</title></head><body><article><h1>HTML Note</h1><p>Extracted via Go htmlmd batch processor.</p></article></body></html>".utf8)
            .write(to: root.appendingPathComponent("web.html"))
        try writeTestPDF(pages: [
            "First page overview of distributed consensus.",
            "Second page explains Raft leader election and log replication."
        ], to: root.appendingPathComponent("raft.pdf"))

        let docx = """
        <document><body>
        <p><pStyle val="Heading1"/><t>编译原理</t></p>
        <p><t>词法分析负责读取源文件，将字符序列转换为记号。</t></p>
        </body></document>
        """
        try writeMinimalZIP(entryName: "word/document.xml", content: Data(docx.utf8),
                            to: root.appendingPathComponent("manual.docx"))
        try Data(#"{\rtf1\ansi Desktop parser uses \b shared\b0  extraction.}"#.utf8)
            .write(to: root.appendingPathComponent("task.rtf"))

        let ownExport = root.appendingPathComponent("my book.html")
        try Data("<h1>Own export</h1>".utf8).write(to: ownExport)
        KnowledgeExportRecord.remember(project: root, output: ownExport)
        let website = root.appendingPathComponent("My book_site")
        try fm.createDirectory(at: website, withIntermediateDirectories: true)
        let index = website.appendingPathComponent("index.html")
        try Data("<h1>Generated site</h1>".utf8).write(to: index)
        try Data(#"{"pages":[{"path":"chapter.html"}]}"#.utf8).write(to: website.appendingPathComponent("site.json"))
        let text = "Published attachment"
        let dir = "assets/downloads/" + String(KnowledgeHash.sha256(of: text).prefix(16))
        try fm.createDirectory(at: website.appendingPathComponent(dir), withIntermediateDirectories: true)
        let download = dir + "/notes.txt"
        try Data(text.utf8).write(to: website.appendingPathComponent(download))
        try Data("<a href=\"\(download)\">Download</a>".utf8).write(to: website.appendingPathComponent("chapter.html"))
        KnowledgeExportRecord.rememberSite(project: root, index: index, executable: engine)
        let canonical = root.resolvingSymlinksInPath().standardizedFileURL
        precondition(KnowledgeExportRecord.matches(project: canonical, relative: "My book_site/chapter.html", kind: .html))
        precondition(KnowledgeExportRecord.matches(project: canonical, relative: "My book_site/" + download, kind: .text))
        precondition(!KnowledgeExportRecord.matches(project: canonical, relative: "My book_site/" + download, kind: .text,
                                                    digest: KnowledgeHash.sha256(of: "Different text")))
        precondition(!KnowledgeExportRecord.matches(project: canonical, relative: "my book.html", kind: .html,
                                                    digest: KnowledgeHash.sha256(of: "Independent replacement")))
        let preflight = try KnowledgePreflight.scan(folder: root)
        precondition(preflight.supportedFiles == 5, "Expected 5 supported files, got \(preflight.supportedFiles)")
        precondition(preflight.skippedSensitiveOrIgnored >= 1, "Expected ignored files counted")

        let store = KnowledgeBaseStore(baseDirectory: storeDir)
        let record = try store.enable(folder: root, mode: .searchOnly)
        let coordinator = try KnowledgeIngestCoordinator(root: root, record: record, store: store, executable: engine)
        coordinator.syncAll()

        // Wait for background sync to finish.
        for _ in 0..<120 {
            if !coordinator.progress.isIngesting && coordinator.progress.indexedCount == 5 { break }
            try await Task.sleep(for: .milliseconds(50))
        }
        precondition(coordinator.progress.indexedCount == 5, "Expected 5 indexed files, got \(coordinator.progress)")

        // Verify source metadata and exact page citations across document types.
        let mdHits = try coordinator.index.search("手工打标签 自动吸收")
        precondition(mdHits.first?.passage.chapter == "intro.md", "MD hit missing: \(mdHits)")

        let htmlHits = try coordinator.index.search("htmlmd batch processor")
        precondition(htmlHits.first?.passage.chapter == "web.html", "HTML hit missing: \(htmlHits)")

        let pdfHits = try coordinator.index.search("Raft leader election")
        precondition(pdfHits.first?.passage.chapter == "raft.pdf" && pdfHits.first?.passage.page == 2,
                     "Expected raft.pdf page 2, got \(String(describing: pdfHits.first?.passage))")

        let docxHits = try coordinator.index.search("词法分析")
        precondition(docxHits.first?.passage.chapter == "manual.docx", "Missing DOCX source")
        guard let docxID = docxHits.first?.passage.sourceID else { preconditionFailure("Missing DOCX ID") }
        let docxRecord = try coordinator.index.source(id: docxID)
        precondition(docxRecord?.title == "编译原理", "Expected DOCX heading as title")
        precondition(docxRecord?.language?.hasPrefix("zh") == true, "Expected Chinese language detection")
        let rtfHits = try coordinator.index.search("Desktop parser")
        precondition(rtfHits.first?.passage.chapter == "task.rtf", "Missing RTF source")
        guard let rtfID = rtfHits.first?.passage.sourceID else { preconditionFailure("Missing RTF ID") }
        let rtfRecord = try coordinator.index.source(id: rtfID)
        precondition(rtfRecord?.title == "task", "Expected RTF filename as fallback title")

        // Sensitive and ignored files must NEVER appear.
        let secretHits = try coordinator.index.search("supersecret")
        precondition(secretHits.isEmpty, ".env must never be indexed")
        let ignoredHits = try coordinator.index.search("Should not be indexed")
        precondition(ignoredHits.isEmpty, ".mdpressignore file must never be indexed")

        // Rename intro.md -> notes/intro-renamed.md and verify sourceID stays stable.
        let oldSourceID = mdHits[0].passage.sourceID
        try fm.createDirectory(at: root.appendingPathComponent("notes"), withIntermediateDirectories: true)
        try fm.moveItem(at: root.appendingPathComponent("intro.md"), to: root.appendingPathComponent("notes/intro-renamed.md"))
        coordinator.syncAll()
        for _ in 0..<120 {
            if !coordinator.progress.isIngesting {
                let renamedHits = try coordinator.index.search("手工打标签")
                if renamedHits.first?.passage.chapter == "notes/intro-renamed.md" { break }
            }
            try await Task.sleep(for: .milliseconds(50))
        }
        let afterRename = try coordinator.index.search("手工打标签")
        precondition(afterRename.first?.passage.chapter == "notes/intro-renamed.md", "Rename not reflected in index")
        precondition(afterRename.first?.passage.sourceID == oldSourceID, "Rename should preserve stable sourceID")
        coordinator.stop()
    }

    @MainActor
    private static func testSyncedExtractedTextReuse(engine: URL) async throws {
        let fm = FileManager.default
        let root = fm.temporaryDirectory.appendingPathComponent("kb-sync-reuse-\(UUID().uuidString)")
        let storeDir = fm.temporaryDirectory.appendingPathComponent("kb-sync-store-\(UUID().uuidString)")
        try fm.createDirectory(at: root, withIntermediateDirectories: true)
        defer {
            try? fm.removeItem(at: root)
            try? fm.removeItem(at: storeDir)
        }

        // Write a blank scanned PDF that would normally require OCR if extracted locally.
        let pdfURL = root.appendingPathComponent("scanned.pdf")
        try writeTestPDF(pages: [""], to: pdfURL)

        let store = KnowledgeBaseStore(baseDirectory: storeDir)
        let record = try store.enable(folder: root, mode: .autoOrganize)
        let coordinator = try KnowledgeIngestCoordinator(root: root, record: record, store: store, executable: engine)

        var reuseHitCount = 0
        coordinator.loadSyncedExtractedText = { _, _ in
            reuseHitCount += 1
            return "<!-- page 1 -->\n\nSynced Vision OCR result from another Mac about Quantum Error Correction."
        }
        coordinator.syncAll()

        for _ in 0..<120 {
            if !coordinator.progress.isIngesting && coordinator.progress.indexedCount == 1 { break }
            try await Task.sleep(for: .milliseconds(50))
        }
        precondition(reuseHitCount == 1, "Expected synced extracted text loader to be consulted once, got \(reuseHitCount)")
        let hits = try coordinator.index.search("Quantum Error Correction")
        precondition(hits.first?.passage.chapter == "scanned.pdf" && hits.first?.passage.page == 1,
                     "Synced text reuse should populate FTS5 with exact page citation: \(hits)")
        precondition(coordinator.progress.pendingOCRPages == 0,
                     "Reusing synced extracted text must skip local Vision OCR queue")
        coordinator.stop()
    }

    // MARK: - Test Fixture Helpers

    private static func writeTestPDF(pages: [String], to url: URL) throws {
        var mediaBox = CGRect(x: 0, y: 0, width: 612, height: 792)
        guard let consumer = CGDataConsumer(url: url as CFURL),
              let ctx = CGContext(consumer: consumer, mediaBox: &mediaBox, nil) else {
            throw CocoaError(.fileWriteUnknown)
        }
        for pageText in pages {
            ctx.beginPDFPage(nil)
            if !pageText.isEmpty {
                let graphics = NSGraphicsContext(cgContext: ctx, flipped: false)
                NSGraphicsContext.saveGraphicsState()
                NSGraphicsContext.current = graphics
                let attrs: [NSAttributedString.Key: Any] = [
                    .font: NSFont.systemFont(ofSize: 14),
                    .foregroundColor: NSColor.black
                ]
                NSAttributedString(string: pageText, attributes: attrs)
                    .draw(in: CGRect(x: 72, y: 650, width: 468, height: 100))
                NSGraphicsContext.restoreGraphicsState()
            }
            ctx.endPDFPage()
        }
        ctx.closePDF()
    }

    private static func writeMinimalZIP(entryName: String, content: Data, to url: URL) throws {
        // Store entry uncompressed (method 0) in a standards-compliant ZIP archive.
        let nameData = Data(entryName.utf8)
        let crc = UInt32(zlib.crc32(0, content.withUnsafeBytes { $0.bindMemory(to: Bytef.self).baseAddress }, uInt(content.count)))
        var out = Data()
        func append16(_ v: UInt16) { var le = v.littleEndian; out.append(Data(bytes: &le, count: 2)) }
        func append32(_ v: UInt32) { var le = v.littleEndian; out.append(Data(bytes: &le, count: 4)) }

        // Local file header
        append32(0x04034b50); append16(20); append16(0); append16(0); append16(0); append16(0)
        append32(crc); append32(UInt32(content.count)); append32(UInt32(content.count))
        append16(UInt16(nameData.count)); append16(0)
        out.append(nameData)
        out.append(content)

        // Central directory header
        let cdOffset = UInt32(out.count)
        append32(0x02014b50); append16(20); append16(20); append16(0); append16(0); append16(0); append16(0)
        append32(crc); append32(UInt32(content.count)); append32(UInt32(content.count))
        append16(UInt16(nameData.count)); append16(0); append16(0); append16(0); append16(0)
        append32(0); append32(0)
        out.append(nameData)
        let cdSize = UInt32(out.count) - cdOffset

        // End of central directory
        append32(0x06054b50); append16(0); append16(0); append16(1); append16(1)
        append32(cdSize); append32(cdOffset); append16(0)
        try out.write(to: url)
    }
}
