import AppKit
import PDFKit
import WebKit

@main
struct ReadingWorkflows {
    @MainActor
    static func main() async throws {
        let root = URL(fileURLWithPath: NSTemporaryDirectory()).appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: root) }
        try verifyNotes(in: root)
        verifyNotesMap()
        try verifyProjectNotes(in: root)
        try verifySharedHistory(in: root)
        verifyEditCaret()
        try await verifyPDFSearch()
        try await verifyPassageBridge()
        try await verifyRewrittenPassageKeepsPlace(in: root)
    }

    static func verifyNotesMap() {
        func note(_ chapter: String, _ title: String, section: String?, paragraph: Int, start: Int,
                  quote: String, body: String = "") -> ReaderNote {
            ReaderNote(target: ReaderNoteTarget(position: ReadingPosition(chapter: chapter, chapterTitle: title, sectionTitle: section),
                                                source: nil, quote: quote, before: "", after: "", paragraph: paragraph, start: start),
                       body: body)
        }
        let notes = [
            note("b.html", "Second", section: "Later", paragraph: 9, start: 0, quote: "late"),
            note("a.html", "First", section: "Opening", paragraph: 4, start: 2, quote: "second <in> \"A\" & B", body: "why\nnow"),
            note("z.html", "Unlisted", section: nil, paragraph: 1, start: 0, quote: "loose"),
            note("a.html", "First", section: "First", paragraph: 1, start: 0, quote: "intro"),
            note("a.html", "First", section: "Opening", paragraph: 4, start: 0, quote: "first"),
            note("b.html", "Second", section: "Early", paragraph: 2, start: 0, quote: "early\u{1}"),
        ]
        let map = ReaderNotesMap(title: "Book & Co", notes: notes, chapterOrder: ["a.html", "b.html"])
        precondition(map.count == 6)
        precondition(map.chapters.map(\.title) == ["First", "Second", "Unlisted"])
        // A section named like its chapter is the chapter's opening, before any heading.
        precondition(map.chapters[0].sections.map(\.title) == [nil, "Opening"])
        precondition(map.chapters[0].sections[1].notes.map(\.target.quote) == ["first", "second <in> \"A\" & B"])
        precondition(map.chapters[1].sections.map(\.title) == ["Early", "Later"])
        let markdown = map.markdown
        precondition(markdown.hasPrefix("# Book & Co · "))
        precondition(markdown.contains("## First\n\n> intro\n\n### Opening\n\n> first\n\n> second \\<in> \"A\" & B\n\nwhy\nnow\n\n## Second\n\n### Early\n"), markdown)
        precondition(ReaderNotes.literal("1. a_b (c) - d.") == "1\\. a\\_b (c) - d.")
        let opml = map.opml
        precondition(opml.contains("<title>Book &amp; Co</title>"))
        precondition(opml.contains("<outline text=\"second &lt;in&gt; &quot;A&quot; &amp; B\">"))
        precondition(opml.contains("<outline text=\"why now\"/>"))
        precondition(opml.contains("<outline text=\"early\"/>"))
        let xml = try! XMLDocument(data: Data(opml.utf8))
        precondition(try! xml.nodes(forXPath: "//outline").count == 14) // book, 3 chapters, 3 headings, 6 notes, 1 note body
    }

    @MainActor
    static func verifySharedHistory(in root: URL) throws {
        let suite = "mdpress-reading-workflows-\(UUID())"
        let defaults = UserDefaults(suiteName: suite)!
        defer {
            ReadingHistory.flush()
            defaults.removePersistentDomain(forName: suite)
        }
        let firstWindow = ReadingHistory(defaults: defaults)
        let secondWindow = ReadingHistory(defaults: UserDefaults(suiteName: suite)!)
        let firstFolder = root.appendingPathComponent("history-first", isDirectory: true)
        let secondFolder = root.appendingPathComponent("history-second", isDirectory: true)
        try FileManager.default.createDirectory(at: firstFolder, withIntermediateDirectories: false)
        try FileManager.default.createDirectory(at: secondFolder, withIntermediateDirectories: false)

        let first = firstWindow.recordOpening(firstFolder)
        let second = secondWindow.recordOpening(secondFolder)
        let firstPosition = ReadingPosition(chapter: "first.html", anchor: "passage", offset: 420)
        let secondPosition = ReadingPosition(chapter: "second.html", offset: 75)
        var firstState = FolderResumeState()
        firstState.file = "first.md"
        firstWindow.savePosition(firstPosition, for: first.id)
        secondWindow.savePosition(secondPosition, for: second.id)
        firstWindow.saveFolder(firstState, for: first.id)

        let saved = secondWindow.books
        precondition(saved.map(\.id) == [second.id, first.id], "Saving progress must preserve the recent order")
        precondition(saved.map(\.position) == [secondPosition, firstPosition])
        precondition(saved.last?.folder == firstState)
        ReadingHistory.flush()
        precondition(firstWindow.books == saved, "Writing the places changes none of them")
        let reopened = secondWindow.recordOpening(firstFolder)
        precondition(reopened.id == first.id && reopened.position == firstPosition && reopened.folder == firstState)
        precondition(firstWindow.latest?.id == first.id)

        secondWindow.remove(first.id)
        firstWindow.savePosition(firstPosition, for: first.id)
        precondition(firstWindow.books.map(\.id) == [second.id], "An open tab must not restore a removed recent")
        firstWindow.clear()
        secondWindow.savePosition(secondPosition, for: second.id)
        secondWindow.saveFolder(firstState, for: first.id)
        precondition(secondWindow.books.isEmpty, "Open tabs must respect a cleared history")
    }

    static func verifyEditCaret() {
        let text = "静水🌊"
        let target = ReaderEditTarget([
            "source": "river.md", "heading": "rivers", "text": text,
            "before": "下游有", "after": "，可以通航。", "offset": text.utf16.count
        ])!
        let source = "# Rivers\r\n\r\n上游有静水🌊。\r\n\r\n下游有**静水🌊**，可以通航。"
        let expected = (source as NSString).range(of: "，可以通航。").location - 2
        let hit = target.hit(in: source)
        precondition(hit?.range(in: source) == NSRange(location: expected, length: 0))
        precondition(target.hit(in: "静水🌊。静水🌊。") == nil)
        precondition(target.hit(in: "The rendered text was changed on disk.") == nil)
    }

    static func verifyNotes(in root: URL) throws {
        let original = root.appendingPathComponent("manuscript", isDirectory: true)
        let other = root.appendingPathComponent("other", isDirectory: true)
        try FileManager.default.createDirectory(at: original, withIntermediateDirectories: false)
        try FileManager.default.createDirectory(at: other, withIntermediateDirectories: false)
        let file = root.appendingPathComponent("notes.json")
        let target = ReaderNoteTarget(position: ReadingPosition(chapter: "chapter.html", chapterTitle: "River"),
                                      source: "chapter.md", quote: "A *quiet* river", before: "Route: ", after: ".",
                                      paragraph: 0, start: 7)
        let note = ReaderNote(target: target, body: "Remember the bridge.")
        let first = try ReaderNotes(file: file).save(note, for: original)
        precondition(first == [note])
        let repeated = try ReaderNotes(file: file).save(ReaderNote(target: target), for: original)
        precondition(repeated == [note], "A duplicate highlight must preserve the existing note")
        let unrelated = try ReaderNotes(file: file).notes(for: other)
        precondition(unrelated.isEmpty)
        let output = ReaderNotesMap(title: "Travel", notes: first).markdown
        precondition(output.contains(#"> A \*quiet\* river"#))
        precondition(output.contains("Remember the bridge"))

        let renamed = root.appendingPathComponent("renamed", isDirectory: true)
        try FileManager.default.moveItem(at: original, to: renamed)
        let restored = try ReaderNotes(file: file).notes(for: renamed)
        precondition(restored == [note], "A folder rename must not detach its saved notes")
        let store = ReaderNotes(file: file)
        let stale = ReaderNoteDraft(target: target, original: note)
        let revision = stale.note(with: "The other tab")
        _ = try store.save(revision, for: renamed, replacing: note)
        func conflict(_ write: () throws -> [ReaderNote]) throws {
            do {
                _ = try write()
                preconditionFailure("A stale annotation must not replace another tab’s changes")
            } catch is ReaderNotes.Conflict {}
        }
        try conflict { try store.save(ReaderNote(target: target, body: "Second note"), for: renamed) }
        try conflict { try store.save(stale.note(with: "Overwrite"), for: renamed, replacing: note) }
        try conflict { try store.remove(note, from: renamed) }
        let preserved = try store.notes(for: renamed)
        precondition(preserved == [revision] && revision.id == note.id)
        let afterRemoval = try store.remove(revision, from: renamed)
        precondition(afterRemoval.isEmpty)
        try conflict { try store.save(stale.note(with: "Bring it back"), for: renamed, replacing: note) }
    }

    static func verifyProjectNotes(in root: URL) throws {
        let project = root.appendingPathComponent("project", isDirectory: true)
        let unrelated = project.appendingPathComponent("Reading Notes", isDirectory: true)
        let chapters = project.appendingPathComponent("Chapters", isDirectory: true)
        try FileManager.default.createDirectory(at: unrelated, withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: chapters, withIntermediateDirectories: true)
        let unrelatedNote = unrelated.appendingPathComponent("existing.md")
        try Data("# Existing note\n".utf8).write(to: unrelatedNote)
        let chapterPath = "Chapters/Map #1 (初稿).md"
        let chapter = project.appendingPathComponent(chapterPath)
        let original = Data("# Rivers\n\n## 河流\n\nA quiet river.\n".utf8)
        try original.write(to: chapter)
        let target = ReaderNoteTarget(position: ReadingPosition(chapter: "river.html", anchor: "河流",
                                                                chapterTitle: "Rivers", sectionTitle: "河流"),
                                      source: chapterPath, quote: "A *quiet* river", before: "", after: ".",
                                      paragraph: 0, start: 0)
        let note = ReaderNote(target: target, body: "Keep the source.")
        let snapshot = try FolderProjectSnapshot.scan(in: project)
        let path = try ReaderProjectNotes.capture(note, in: snapshot)
        let saved = project.appendingPathComponent(path)
        let markdown = try String(contentsOf: saved, encoding: .utf8)
        precondition(path.hasPrefix("Reading Notes 2/"))
        precondition(markdown.contains("Keep the source") && markdown.contains(#"> A \*quiet\* river"#))
        precondition(markdown.contains("../Chapters/Map%20%231%20%28%E5%88%9D%E7%A8%BF%29.md#%E6%B2%B3%E6%B5%81"))
        let installed = try FolderProjectSnapshot.scan(in: project)
        precondition(ReaderProjectNotes.savedPath(for: note, in: installed) == path)
        let index = try FolderProjectIndex.build(for: installed)
        precondition(index.search("Keep the source", textOnly: true).contains { $0.item.relativePath == path })
        let link = "../Chapters/Map%20%231%20%28%E5%88%9D%E7%A8%BF%29.md#%E6%B2%B3%E6%B5%81"
        let destination = URLComponents(string: link)!
        precondition(installed.resolveLink(destination.path, from: path)?.relativePath == chapterPath)
        precondition(destination.fragment == "河流")

        try Data("# Updated working note\n".utf8).write(to: saved)
        let repeated = try ReaderProjectNotes.capture(note, in: snapshot)
        precondition(repeated == path)
        let afterRepeat = try Data(contentsOf: saved)
        precondition(afterRepeat == Data("# Updated working note\n".utf8))
        let chapterAfterCapture = try Data(contentsOf: chapter)
        let unrelatedAfterCapture = try Data(contentsOf: unrelatedNote)
        precondition(chapterAfterCapture == original && unrelatedAfterCapture == Data("# Existing note\n".utf8))

        let outside = root.appendingPathComponent("outside.md")
        try Data("Outside\n".utf8).write(to: outside)
        try FileManager.default.removeItem(at: chapter)
        try FileManager.default.createSymbolicLink(at: chapter, withDestinationURL: outside)
        do {
            _ = try ReaderProjectNotes.capture(ReaderNote(target: target), in: snapshot)
            preconditionFailure("A replaced source must not create a project note")
        } catch {}
    }

    @MainActor
    static func verifyPDFSearch() async throws {
        _ = NSApplication.shared
        let bytes = NSMutableData()
        let consumer = CGDataConsumer(data: bytes as CFMutableData)!
        var box = CGRect(x: 0, y: 0, width: 320, height: 240)
        let context = CGContext(consumer: consumer, mediaBox: &box, nil)!
        for sentence in ["river and bridge", "RIVER and park"] {
            context.beginPDFPage(nil)
            NSGraphicsContext.saveGraphicsState()
            NSGraphicsContext.current = NSGraphicsContext(cgContext: context, flipped: false)
            (sentence as NSString).draw(at: CGPoint(x: 20, y: 160), withAttributes: [
                .font: NSFont.systemFont(ofSize: 16),
            ])
            NSGraphicsContext.restoreGraphicsState()
            context.endPDFPage()
        }
        context.closePDF()

        let pdf = PDFDocument(data: bytes as Data)!
        verifyPDFCitationJumpBeforeLayout(pdf)
        let view = PDFView()
        view.document = pdf
        let search = FolderPDFSearch()
        let coordinator = FolderPDFReader.Coordinator(position: nil, search: search, onPositionChange: { _ in })
        defer { coordinator.stopObserving(view) }
        coordinator.attachSearch(to: view)
        for _ in 0..<100 where search.presentation == nil {
            search.open()
            if search.presentation == nil { try await Task.sleep(for: .milliseconds(10)) }
        }
        precondition(search.presentation != nil)
        search.search(for: "river")
        try await awaitSearch(search)
        precondition(search.count == 2 && search.current == 1)
        precondition(search.selection?.start == 1)
        search.move(by: 1)
        precondition(search.current == 2)
        precondition(search.selection?.start == 2 && search.selection?.text == "RIVER")
        search.move(by: 1)
        precondition(search.current == 1)
        precondition(search.selection?.start == 1 && search.selection?.text == "river")

        search.search(for: "river")
        search.search(for: "bridge")
        try await awaitSearch(search)
        precondition(search.count == 1 && search.current == 1, "A new query replaces the old results")

        let observer = NotificationCenter.default.addObserver(forName: .PDFDocumentDidBeginPageFind,
                                                               object: pdf, queue: .main) { _ in
            MainActor.assumeIsolated {
                if search.query == "river" { search.search(for: "park") }
            }
        }
        defer { NotificationCenter.default.removeObserver(observer) }
        search.search(for: "river")
        try await awaitSearch(search)
        precondition(search.query == "park" && search.count == 1 && search.current == 1,
                     "Canceling an active PDFKit search must not retain its findings")

        search.close()
        precondition(search.presentation == nil && search.count == 0 && search.query.isEmpty)
        search.disconnect(from: view)
    }

    @MainActor
    private static func verifyPDFCitationJumpBeforeLayout(_ pdf: PDFDocument) {
        let view = PDFView()
        view.displayMode = .singlePageContinuous
        view.autoScales = true
        view.document = pdf
        let oldPosition = FolderPDFPosition(page: 0, x: 0, y: 220)
        let citation = FolderPDFJump(page: 1)
        let coordinator = FolderPDFReader.Coordinator(position: oldPosition, search: FolderPDFSearch(),
                                                      jump: citation, onPositionChange: { _ in })
        coordinator.attachSearch(to: view)

        // SwiftUI can deliver the citation in updateNSView before the first layout.
        coordinator.applyJump(citation, in: view)
        precondition(view.currentPage === pdf.page(at: 1), "A citation must work before scroll observation is attached")
        let window = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: 320, height: 240),
                              styleMask: .borderless, backing: .buffered, defer: false)
        window.alphaValue = 0
        window.ignoresMouseEvents = true
        window.isReleasedWhenClosed = false
        window.contentView = view
        defer {
            coordinator.stopObserving(nil)
            window.contentView = nil
            window.close()
        }
        view.layoutSubtreeIfNeeded()
        coordinator.connect(to: view)

        precondition(view.currentPage === pdf.page(at: 1), "The first PDF citation must take precedence over the saved reading position")
        coordinator.applyJump(FolderPDFJump(page: 0), in: view)
        precondition(view.currentPage === pdf.page(at: 0), "A later citation must jump without remounting the reader")
    }

    @MainActor
    static func awaitSearch(_ search: FolderPDFSearch) async throws {
        let deadline = ContinuousClock.now + .seconds(5)
        while search.isSearching && ContinuousClock.now < deadline {
            try await Task.sleep(for: .milliseconds(20))
        }
        precondition(!search.isSearching, "PDFKit search did not finish")
    }

    /// A refresh after an edit stays where it was, although the passage being
    /// read is gone and the pictures above it have yet to load.
    @MainActor
    static func verifyRewrittenPassageKeepsPlace(in root: URL) async throws {
        let picture = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 600, pixelsHigh: 700, bitsPerSample: 8,
                                       samplesPerPixel: 3, hasAlpha: false, isPlanar: false, colorSpaceName: .deviceRGB,
                                       bytesPerRow: 0, bitsPerPixel: 0)!
        try picture.representation(using: .png, properties: [:])!.write(to: root.appendingPathComponent("picture.png"))
        func load(_ rewritten: Set<Int>) async throws -> ReadingTestPage {
            // Every copy is a new file, so no picture comes from WebKit's cache.
            let name = UUID().uuidString
            let body = (1...24).map { index in
                let text = rewritten.contains(index) ? "Rewritten \(index)." : "Paragraph \(index) of the article."
                guard index % 4 == 1 else { return "<p id='p\(index)'>\(text)</p>" }
                try? FileManager.default.copyItem(at: root.appendingPathComponent("picture.png"),
                                                  to: root.appendingPathComponent("\(name)-\(index).png"))
                return "<p id='p\(index)'>\(text)</p><p><img loading='lazy' src='\(name)-\(index).png'></p>"
            }.joined()
            let url = root.appendingPathComponent(name + ".html")
            try ("<!doctype html><meta charset='utf-8'><style>p{height:60px;margin:0}p:has(img){height:auto}</style>"
                 + "<main id='main-content'><span hidden data-reader-chapter='a.html' data-reader-title='A'></span>"
                 + "<h1 id='title'>Article</h1>\(body)</main>").write(to: url, atomically: true, encoding: .utf8)
            let page = ReadingTestPage()
            page.web.loadFileURL(url, allowingReadAccessTo: root)
            let deadline = ContinuousClock.now + .seconds(10)
            while !page.loaded && ContinuousClock.now < deadline { try await Task.sleep(for: .milliseconds(20)) }
            precondition(page.loaded)
            return page
        }

        let before = try await load([])
        let saved = try await before.evaluate("""
        await Promise.all(Array.from(document.images, image => {
            image.loading = "eager";
            return image.complete || new Promise(resolve => { image.onload = resolve; });
        }));
        window.__mdpressStartPosition("before", null, null);
        window.scrollTo(0, window.scrollY + document.querySelector("#p15").getBoundingClientRect().top);
        return window.__mdpressCapturePosition(true);
        """) as? [String: Any]
        precondition(saved?["passage"] as? String == "Paragraph 15 of the article.", "Captured \(saved ?? [:])")

        // The passage alone, its neighbors too, and every passage there is.
        for rewritten: Set<Int> in [[], [15], [13, 14, 15, 16], Set(1...24)] {
            let after = try await load(rewritten)
            let top = try await after.evaluate("""
            const position = { offset: saved.offset, anchor: saved.anchor, fraction: saved.fraction,
                               passage: saved.passage, passageOffset: saved.passageOffset, nearby: saved.nearby };
            await window.__mdpressStartPosition("after", position, null);
            await new Promise(resolve => setTimeout(resolve, 300));
            return document.querySelector("#p15").getBoundingClientRect().top;
            """, arguments: ["saved": saved!]) as? Double
            precondition(top.map { abs($0) <= 2 } == true,
                         "Rewriting \(rewritten.sorted()) left the passage at \(top ?? .nan), not 0")
        }
    }

    @MainActor
    static func verifyPassageBridge() async throws {
        _ = NSApplication.shared
        let page = ReadingTestPage()
        page.web.loadHTMLString("""
        <!doctype html><html><head><meta charset="utf-8"></head><body data-reading-preview>
        <main id="main-content" class="content"><span hidden data-reader-chapter="river.html" data-reader-source="river.md" data-reader-title="Rivers"></span>
        <h1 id="rivers">Rivers</h1><p id="a">A <em>quiet</em> river flows by the park.</p>
        <p id="b">A different quiet river runs upstream.</p></main>
        </body></html>
        """, baseURL: nil)
        let deadline = ContinuousClock.now + .seconds(10)
        while !page.loaded && ContinuousClock.now < deadline { try await Task.sleep(for: .milliseconds(20)) }
        precondition(page.loaded)
        ReaderTypography(family: "Georgia", size: 24, lineHeight: 2)
            .apply(to: page.web, page: .manuscript, world: ReaderPositionBridge.world)
        let typography = try await page.evaluate("""
        const style = getComputedStyle(document.querySelector("#a"));
        return style.fontFamily.includes("Georgia") && style.fontSize === "24px" && style.lineHeight === "48px";
        """)
        precondition(typography as? Bool == true)
        let measure = try await page.evaluate("return getComputedStyle(document.documentElement).getPropertyValue('--reader-measure').trim();")
        precondition(measure as? String == "44")
        // Enlarged text is given the same column, which holds fewer characters.
        var larger = ReaderTypography(family: "", size: 20, lineHeight: 1.8)
        larger.textScale = 1.3
        larger.apply(to: page.web, page: .manuscript, world: ReaderPositionBridge.world)
        let enlarged = try await page.evaluate("""
        return getComputedStyle(document.querySelector("#a")).fontSize
            + " " + getComputedStyle(document.documentElement).getPropertyValue("--reader-measure").trim();
        """)
        precondition(enlarged as? String == "26px 33", "Enlarged text: \(enlarged ?? "nothing")")
        ReaderTypography(family: "", size: 17, lineHeight: 1.8, lineLength: 40)
            .apply(to: page.web, page: .manuscript, world: ReaderPositionBridge.world)
        let reset = try await page.evaluate("""
        const style = getComputedStyle(document.querySelector("#a"));
        return !style.fontFamily.includes("Georgia") && style.fontSize === "17px" && document.head.querySelectorAll("style").length === 1
            && getComputedStyle(document.documentElement).getPropertyValue("--reader-measure").trim() === "40";
        """)
        precondition(reset as? Bool == true)
        let captured = try await page.evaluate("""
        window.__mdpressStartPosition("smoke", null, null);
        const p = document.querySelector("#a"), selection = window.getSelection(), range = document.createRange();
        range.setStart(p.firstChild, 0);
        range.setEnd(p.lastChild, 6);
        selection.removeAllRanges(); selection.addRange(range);
        return window.__mdpressCaptureNoteTarget();
        """) as? [String: Any]
        precondition(captured?["quote"] as? String == "A quiet river")
        precondition(captured?["source"] as? String == "river.md")
        let note: [String: Any] = ["source": "river.md", "chapter": "river.html", "quote": "A quiet river",
                                   "before": "", "after": " flows by the park.", "paragraph": 0, "start": 0]
        let painted = try await page.evaluate("""
        window.__mdpressRenderNotes([note]);
        return (CSS.highlights?.get("mdpress-native-notes")?.size ?? document.querySelectorAll("mark[data-mdpress-native-note]").length) > 0;
        """, arguments: ["note": note])
        precondition(painted as? Bool == true)
        // Saved while the page still showed a line break of its source.
        let wrapped = note.merging(["quote": "A qui\net river"]) { _, new in new }
        let joined = try await page.evaluate("return window.__mdpressRevealNote(note);", arguments: ["note": wrapped])
        precondition(joined as? Bool == true, "A note must be found after its lines were joined")
        let revealed = try await page.evaluate("""
        const p = document.createElement("p"); p.textContent = "A new leading paragraph.";
        document.querySelector("#a").before(p);
        return window.__mdpressRevealNote(note);
        """, arguments: ["note": note])
        precondition(revealed as? Bool == true)
        let privateToApp = try await page.evaluate("return typeof window.__mdpressCaptureNoteTarget === 'undefined';", isolated: false)
        precondition(privateToApp as? Bool == true)
    }
}

@MainActor
private final class ReadingTestPage: NSObject, WKNavigationDelegate, WKScriptMessageHandler {
    let web: WKWebView
    var loaded = false

    override init() {
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .nonPersistent()
        configuration.userContentController.addUserScript(ReaderPositionBridge.script)
        configuration.userContentController.addUserScript(ReaderNoteBridge.script)
        web = WKWebView(frame: CGRect(x: 0, y: 0, width: 760, height: 500), configuration: configuration)
        super.init()
        web.navigationDelegate = self
        configuration.userContentController.add(self, contentWorld: ReaderPositionBridge.world,
                                                name: ReaderPositionBridge.messageName)
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) { loaded = true }

    func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage) {}

    func evaluate(_ script: String, arguments: [String: Any] = [:], isolated: Bool = true) async throws -> Any? {
        try await web.callAsyncJavaScript(script, arguments: arguments, in: nil,
                                         contentWorld: isolated ? ReaderPositionBridge.world : .page)
    }
}
