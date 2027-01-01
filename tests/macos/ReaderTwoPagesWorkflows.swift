import AppKit
import SwiftUI
import WebKit

/// A chapter read as two facing pages keeps its place: across a turn, a change
/// of width, a bookmark, and an edit, which is made in the pages. The sections
/// of a chapter follow one another there, each still a page of the book.
@main
struct ReaderTwoPagesWorkflows {
    @MainActor
    static func main() {
        // With a mouse, scroll bars take up room, and the text flows anew as one shows.
        UserDefaults.standard.setVolatileDomain(["AppleShowScrollBars": "Always"], forName: UserDefaults.argumentDomain)
        NSApplication.shared.setActivationPolicy(.prohibited)
        Task {
            do {
                try await verify()
                try await verifySections()
                // On a right page, and on a left one.
                try await verifyDiagram(after: 4)
                try await verifyDiagram(after: 7)
                print("Reader two pages diagram passed")
                exit(EXIT_SUCCESS)
            } catch {
                print(error)
                exit(EXIT_FAILURE)
            }
        }
        NSApplication.shared.run()
    }

    @MainActor
    private static func verify() async throws {
        guard CommandLine.arguments.count == 2 else { throw Failure("Usage: ReaderTwoPagesWorkflows ENGINE") }
        let files = FileManager.default
        let root = files.temporaryDirectory.appendingPathComponent("mdpress-pages-\(UUID())", isDirectory: true)
        let book = root.appendingPathComponent("Book", isDirectory: true)
        try files.createDirectory(at: book, withIntermediateDirectories: true)
        defer { try? files.removeItem(at: root) }
        // No two alike, so that the place of a click can be told from its words.
        let sentences = { (part: Int) in
            (0...part % 5 + 2).map { "这里的第 \(part * 10 + $0) 句文字用来检查翻页以后读者仍然停在原来的位置，前后两页的行也应当对齐。" }
        }
        let text = (1...60).map { ($0 % 12 == 0 ? "## 第 \($0 / 12) 节\n\n" : "") + "第 \($0) 段。" + sentences($0).joined() }
        for (name, title) in [("README.md", "第一章"), ("second.md", "第二章")] {
            try "# \(title)\n\n\(text.joined(separator: "\n\n"))\n".write(to: book.appendingPathComponent(name), atomically: true, encoding: .utf8)
        }
        try "# Summary\n\n- [第一章](README.md)\n- [第二章](second.md)\n"
            .write(to: book.appendingPathComponent("SUMMARY.md"), atomically: true, encoding: .utf8)

        let engine = DesktopExport(executable: URL(fileURLWithPath: CommandLine.arguments[1]))
        let site = try await engine.makePreview(book: book)
        defer { try? files.removeItem(at: site.deletingLastPathComponent()) }

        let defaults = UserDefaults.standard
        defaults.set(true, forKey: ReaderPageLayout.twoPagesPreference)
        defer { defaults.removeObject(forKey: ReaderPageLayout.twoPagesPreference) }
        let snapshot = try FolderProjectSnapshot.scan(in: book)
        let edits = ReaderInlineEditSession(root: book, snapshot: snapshot, autosaveEnabled: false,
                                           storage: root.appendingPathComponent("drafts")) { _, _ in }
        let actions = ReaderActions()
        var reported: [ReadingPosition] = []
        let window = mount(LocalBookReader(directory: site, actions: actions, position: ReadingPosition(chapter: "index.html"),
                                           notes: [], inlineEdits: edits, onPositionChange: { reported.append($0) }))
        defer { unmount(window) }
        let view = try await loadedView(actions)
        try await wait("two pages") { await paged(view) }
        try require(try await javascript(view, "return document.querySelector('.page-folio').textContent;") as? String == "1", "Opens at the first page")

        // A turn is a new place, and the bookmark of it leads back.
        try await press(.rightArrow, in: window, view)
        try await press(.rightArrow, in: window, view)
        let first = try await firstPassage(view)
        try await wait("the place after two turns") { (reported.last?.fraction ?? 0) > 0.1 }
        guard let place = await actions.captureBookmarkPosition() else { throw Failure("No place to mark") }
        try require(place.passage != nil && place.sectionTitle != nil, "The place names its section and passage: \(place)")
        try require(await go(actions, ReadingPosition(chapter: "second.html")), "Open the second chapter")
        try require(try await javascript(view, "return document.querySelector('.page-folio').textContent;") as? String == "1", "It opens at its first page")
        try require(await go(actions, place), "Back to the mark")
        try await require(first, view, "The mark leads to its pages")

        // Narrow, wide again: the same words, whichever way they are laid out.
        // The end of the passage before may stand above this one.
        window.setContentSize(NSSize(width: 760, height: 800))
        try await wait("one column") { await !paged(view) }
        let narrow = try await javascript(view, "return Math.round([...document.querySelectorAll('#main-content p')].find(p => p.textContent.startsWith('\(first)')).getBoundingClientRect().top);") as? Int ?? -9999
        try require(abs(narrow) < 300, "In a narrow window the same passage is at the top: \(narrow)")
        // Command and + enlarge the text alone: the words being read stay, and
        // so do the two pages.
        let size = "return parseFloat(getComputedStyle(document.querySelector('#main-content p')).fontSize);"
        let top = "return [...document.querySelectorAll('#main-content p')].find(p => p.getBoundingClientRect().bottom > 0).textContent.slice(0, 8);"
        let normal = try await javascript(view, size) as? Double ?? 0
        let reading = try await javascript(view, top) as? String
        defer { defaults.removeObject(forKey: "readerZoom") }
        defaults.set(1.3, forKey: "readerZoom")
        try await wait("larger text") { (try? await javascript(view, size)) as? Double ?? 0 > normal * 1.29 }
        try require(view.pageZoom == 1, "The page itself is not enlarged: \(view.pageZoom)")
        // Chinese lines are set again once more after the change.
        try await Task.sleep(for: .milliseconds(300))
        let after = try await javascript(view, top) as? String
        try require(after == reading, "Larger text keeps the words at the top: \(reading ?? "") became \(after ?? "")")
        defaults.removeObject(forKey: "readerZoom")
        try await wait("the size before") { abs(((try? await javascript(view, size)) as? Double ?? 0) - normal) < 0.01 }
        window.setContentSize(NSSize(width: 1400, height: 800))
        try await wait("two pages again") { await paged(view) }
        try await require(first, view, "Wide again")
        defaults.set(1.3, forKey: "readerZoom")
        try await wait("larger text in two pages") { (try? await javascript(view, size)) as? Double ?? 0 > normal * 1.29 }
        try await Task.sleep(for: .milliseconds(300))
        try require(await paged(view), "Larger text keeps the two pages")
        let kept = try await javascript(view, places + "return passages().some(p => p.textContent.startsWith('\(first)'));") as? Bool
        try require(kept == true, "Larger text keeps the pages at \(first)")
        defaults.removeObject(forKey: "readerZoom")
        try await wait("the size before, in two pages") { abs(((try? await javascript(view, size)) as? Double ?? 0) - normal) < 0.01 }
        try await require(first, view, "The size before")

        // A match from the folder search is painted in the native reader's
        // isolated script world. The book lays out its pages in another.
        let found = try await javascript(view, """
            const box = document.getElementById('mdpress-leaves').getBoundingClientRect();
            const target = [...document.querySelectorAll('#main-content p')].findLast(p => {
                const rect = p.getClientRects()[0];
                return rect.left > box.left + box.width / 2 && rect.left < box.right;
            });
            const text = target.textContent.match(/^第 [0-9]+ 段。/)[0];
            return window.__mdpressRevealSearch(window.__mdpressCapturePosition().session, { text, before: '', after: '' });
            """) as? Bool
        try require(found == true, "Folder search reaches a passage on the right page")
        let matchVisible = """
            const match = CSS.highlights.get('mdpress-folder-result')?.values().next().value;
            const rect = match?.getClientRects()[0];
            return !!rect && rect.width > 0 && rect.left >= 0 && rect.right <= innerWidth && rect.top >= 0 && rect.bottom <= innerHeight;
            """
        let split = await ReaderSplitPosition.capture(in: window.contentView!)
        window.setContentSize(NSSize(width: 700, height: 600))
        try await wait("The same folder match in a single column") {
            guard await !paged(view) else { return false }
            return (try? await javascript(view, matchVisible)) as? Bool == true
        }
        // Another result can arrive while split view still holds the previous
        // page's top line. Follow this range even after the first is cleared.
        let another = try await javascript(view, """
            return window.__mdpressRevealSearch(window.__mdpressCapturePosition().session,
                { text: "第 26 段。", before: "", after: "" });
            """) as? Bool
        try require(another == true, "A new match during a split")
        try require(await split.restore(in: window.contentView!), "Restored the split")
        try require(try await javascript(view, matchVisible) as? Bool == true, "The old top line does not displace the match")
        window.setContentSize(NSSize(width: 1400, height: 800))
        try await wait("Two pages with the folder match") { await paged(view) }
        defaults.set(1.3, forKey: "readerZoom")
        try await wait("A larger match on the new pages") {
            guard (try? await javascript(view, size)) as? Double ?? 0 > normal * 1.29 else { return false }
            return (try? await javascript(view, matchVisible)) as? Bool == true
        }
        try await press(.rightArrow, in: window, view)
        try require(try await javascript(view, matchVisible) as? Bool == false, "Turning away releases the search match")
        let cancelled = try await javascript(view, """
            const image = document.createElement('img');
            document.querySelector('#main-content p').append(image);
            const id = window.__mdpressCapturePosition().session;
            await window.__mdpressRevealSearch(id, {text: '第 33 段。', before: '', after: ''});
            image.src = 'data:image/svg+xml,' + encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"/>');
            const pending = window.__mdpressRevealSearch(id, {text: '第 47 段。', before: '', after: ''});
            window.__mdpressRevealSearch(id, null);
            await pending;
            image.remove();
            return !CSS.highlights.has('mdpress-folder-result');
            """) as? Bool
        try require(cancelled == true, "A picture finishing must not reopen a cancelled search")
        try require(try await javascript(view, "return !mdpress.pages.following;", world: .page) as? Bool == true,
                    "The page must release a cancelled native match")
        defaults.removeObject(forKey: "readerZoom")
        try await wait("The normal size after the search") { abs(((try? await javascript(view, size)) as? Double ?? 0) - normal) < 0.01 }

        // Back over the first page of a chapter is the last page of the one before.
        try require(await go(actions, ReadingPosition(chapter: "second.html")), "Open the second chapter")
        try await press(.leftArrow, in: window, view)
        try await wait("the end of the first chapter") {
            guard view.url?.lastPathComponent == "index.html", (reported.last?.fraction ?? 0) > 0.99 else { return false }
            return (try? await javascript(view, "return [...document.querySelectorAll('.page-folio')].some(f => { const [at, of] = f.textContent.split(' / '); return at === of; });")) as? Bool == true
        }

        // An edit is made in the pages, and moves none of their text, also in
        // a passage that goes on over the page and clicked on either of them.
        let script = try editorScript()
        _ = try await javascript(view, script.source + "\nreturn null;")
        try require(await go(actions, place), "Back to the mark")
        for _ in 0..<8 {
            if try await javascript(view, places + "return passages().some(p => p.getClientRects().length > 1);") as? Bool == true { break }
            try await press(.rightArrow, in: window, view)
        }
        let start = try await firstPassage(view)
        let passages = try await javascript(view, places + "return passages().map(p => p.textContent.match(/^.*?第 \\d+ 段。/)[0]);") as? [String] ?? []
        try require(passages.count > 3, "Passages on the pages: \(passages)")
        var divided = 0
        for passage in passages {
            for end in [false, true] {
                let point = try await click(passage, atEnd: end, in: window, view)
                try await wait("an editor in the page") {
                    guard actions.hasInlineEdit else { return false }
                    return (try? await javascript(view, "return !!document.querySelector('.cm-content');")) as? Bool == true
                }
                try await Task.sleep(for: .milliseconds(120))
                try require(await paged(view), "Two pages to write in")
                let opened = try await javascript(view, places + "return moved();") as? String
                try require(opened == "", "Opening \(passage) moves nothing: \(opened ?? "?")")
                let caret = try await javascript(view, places + "return caret();") as? [Double] ?? []
                try require(caret.count == 2 && abs(caret[0] - point[0]) < 24 && abs(caret[1] - point[1]) < 16,
                            "The caret of \(passage) is where it was clicked: \(point), \(caret)")
                if try await javascript(view, "return !!document.querySelector('.mdpress-divided');") as? Bool == true {
                    divided += 1
                    if !end { try await followLines(in: window, view) }
                }
                try require(await actions.finishInlineEditing(), "Close the unchanged edit")
                try await wait("the passage as read") {
                    (try? await javascript(view, "return !document.querySelector('.mdpress-inline-edit');")) as? Bool == true
                }
                let left = try await javascript(view, places + "return moved();") as? String
                try require(left == "", "Leaving \(passage) moves nothing: \(left ?? "?")")
            }
        }
        try require(divided > 0, "A passage goes on over the page")
        try await require(start, view, "After the edits")

        defaults.set(false, forKey: ReaderPageLayout.twoPagesPreference)
        try await wait("the scrolling page") { await !paged(view) }
        defaults.set(true, forKey: ReaderPageLayout.lineNumbersPreference)
        defer { defaults.removeObject(forKey: ReaderPageLayout.lineNumbersPreference) }
        let numbered = "const all = [...document.querySelectorAll('.line-numbers span')]; return all.length > 9 && all.every(el => el.getBoundingClientRect().left >= 0);"
        try await wait("line numbers") { (try? await javascript(view, numbered)) as? Bool == true }
        defaults.set(false, forKey: ReaderPageLayout.lineNumbersPreference)
        try await wait("no line numbers") { (try? await javascript(view, numbered)) as? Bool == false }
        try await hintOnce(actions, reader: window, view)
        print("Reader two pages workflows passed")
    }

    /// A chapter of an opening page and three sections, the second in a folder of its own.
    @MainActor
    private static func verifySections() async throws {
        let files = FileManager.default
        let root = files.temporaryDirectory.appendingPathComponent("mdpress-sections-\(UUID())", isDirectory: true)
        let book = root.appendingPathComponent("Book", isDirectory: true)
        try files.createDirectory(at: book.appendingPathComponent("more"), withIntermediateDirectories: true)
        defer { try? files.removeItem(at: root) }
        let write = { (name: String, title: String, count: Int) in
            let text = (1...count).map { part in
                (part == 2 ? "## 小结\n\n" : "") + "\(title)第 \(part) 段。" + (0...part % 3 + 1).map { "这是\(title)的第 \(part * 10 + $0) 句文字，读者翻过一页以后仍在同一章里。" }.joined()
            }
            try "# \(title)\n\n\(text.joined(separator: "\n\n"))\n".write(to: book.appendingPathComponent(name), atomically: true, encoding: .utf8)
        }
        try write("README.md", "开篇", 3)
        try write("first.md", "甲节", 22)
        try write("more/second.md", "乙节", 4)
        try write("third.md", "丙节", 60)
        try write("next.md", "下一章", 6)
        try "# Summary\n\n- [开篇](README.md)\n  - [甲节](first.md)\n  - [乙节](more/second.md)\n  - [丙节](third.md)\n- [下一章](next.md)\n"
            .write(to: book.appendingPathComponent("SUMMARY.md"), atomically: true, encoding: .utf8)
        let engine = DesktopExport(executable: URL(fileURLWithPath: CommandLine.arguments[1]))
        let site = try await engine.makePreview(book: book)
        defer { try? files.removeItem(at: site.deletingLastPathComponent()) }

        let defaults = UserDefaults.standard
        defaults.set(true, forKey: ReaderPageLayout.twoPagesPreference)
        defer { defaults.removeObject(forKey: ReaderPageLayout.twoPagesPreference) }
        let snapshot = try FolderProjectSnapshot.scan(in: book)
        var saved: [String] = []
        let edits = ReaderInlineEditSession(root: book, snapshot: snapshot, autosaveEnabled: true,
                                           storage: root.appendingPathComponent("drafts")) { source, _ in saved.append(source) }
        let actions = ReaderActions()
        var reported: [ReadingPosition] = []
        let note = { (chapter: String, source: String, title: String) in
            ReaderNote(target: ReaderNoteTarget(position: ReadingPosition(chapter: chapter), source: source, quote: "\(title)第 1 段",
                                                before: "", after: "", paragraph: 0, start: 0))
        }
        let notes = [note("first.html", "first.md", "甲节"), note("more/second.html", "more/second.md", "乙节"),
                     // Not a passage of its section, though the chapter has one.
                     note("third.html", "third.md", "甲节")]
        let window = mount(LocalBookReader(directory: site, actions: actions, position: ReadingPosition(chapter: "index.html"),
                                           notes: notes, inlineEdits: edits, onPositionChange: { reported.append($0) }))
        defer { unmount(window) }
        let view = try await loadedView(actions)
        try await joined(view)
        _ = try await javascript(view, "window.sameDocument = true; return null;")
        try await wait("the notes of both sections") {
            (try? await javascript(view, "return CSS.highlights ? CSS.highlights.get('mdpress-native-notes')?.size : 2;")) as? Int == 2
        }

        // Turning on goes from section to section, and the app follows.
        try await wait("the opening page") { reported.last?.chapter == "index.html" }
        var places: [String: ReadingPosition] = [:], starts: [String: String] = [:]
        for _ in 0..<16 where places["third.html"] == nil || (places["third.html"]?.fraction ?? 0) == 0 {
            try await press(.rightArrow, in: window, view)
            guard let place = await actions.captureBookmarkPosition() else { throw Failure("No place after a turn") }
            try await wait("word of the turn") { reported.last?.chapter == place.chapter && reported.last?.offset == place.offset }
            try require(view.url?.path == "/" + place.chapter, "The address follows: \(view.url?.path ?? "")")
            places[place.chapter] = place
            starts[place.chapter] = try await firstPassage(view)
        }
        guard let first = places["first.html"], let third = places["third.html"] else { throw Failure("Sections passed: \(places.keys)") }
        try require(first.chapterTitle == "甲节" && (first.fraction ?? 0) > 0, "A place in the first section: \(first)")
        try require(third.chapterTitle == "丙节" && (0.01..<0.5).contains(third.fraction ?? 0) && third.passage?.hasPrefix("丙节") == true,
                    "A place near the start of the third section: \(third)")
        try require(third.anchor != nil && third.sectionTitle == "小结", "A heading that other sections have too: \(third)")

        // The places lead back, within the page, on the scrolling page, and in a new reader.
        for place in [first, third, first] {
            try require(await go(actions, place), "To a place in \(place.chapter)")
            try await require(starts[place.chapter] ?? "", view, "The place in \(place.chapter)")
            try require(view.url?.path == "/" + place.chapter, "The address of \(place.chapter)")
            guard let now = await actions.captureBookmarkPosition() else { throw Failure("No place") }
            try require(now.isSameLocation(as: place) && now.fraction == place.fraction, "The same place: \(place), \(now)")
        }
        try require(await go(actions, third), "Back to the third section")
        let split = await ReaderSplitPosition.capture(in: window.contentView!)
        try require(await go(actions, ReadingPosition(chapter: "third.html")), "The start of the third section")
        try require(await split.restore(in: window.contentView!), "Restore the place of a split")
        try await require(starts["third.html"] ?? "", view, "The place of a split")
        try require(try await javascript(view, "return window.sameDocument === true;") as? Bool == true, "All of it in one page")

        window.setContentSize(NSSize(width: 760, height: 800))
        try await wait("one column") { await !paged(view) }
        let top = try await javascript(view, "return Math.round([...document.querySelectorAll('#main-content p')].find(p => p.textContent.startsWith('\(starts["third.html"] ?? "")')).getBoundingClientRect().top);") as? Int ?? -9999
        try require(abs(top) < 300, "The passage of the section on the scrolling page: \(top)")
        window.setContentSize(NSSize(width: 1400, height: 800))
        try await joined(view)
        try await require(starts["third.html"] ?? "", view, "Wide again")
        // The section begins its pages in a new reader, so the passage can be on
        // either of them. Opened again from there, nothing moves any more.
        var reopened = third
        for turn in 0..<2 {
            let again = ReaderActions()
            let second = mount(LocalBookReader(directory: site, actions: again, position: reopened, notes: []))
            defer { unmount(second) }
            let view = try await loadedView(again)
            try await joined(view)
            let shown = try await javascript(view, """
                const page = document.getElementById("mdpress-leaves").getBoundingClientRect();
                return [...document.querySelectorAll("#main-content > p")].some(p => p.textContent.startsWith('\(starts["third.html"] ?? "-")') &&
                    [...p.getClientRects()].some(box => box.left > page.left - 5 && box.left < page.right));
                """) as? Bool
            try require(shown == true, "A new reader shows \(starts["third.html"] ?? "")")
            guard let place = await again.captureBookmarkPosition() else { throw Failure("No place in a new reader") }
            try require(place.chapter == "third.html" && (turn == 0 || place.isSameLocation(as: reopened)),
                        "The place in a new reader: \(place), not \(reopened)")
            reopened = place
        }

        // Two sections on facing pages: each edit goes to the file clicked in.
        let script = try editorScript()
        _ = try await javascript(view, script.source + "\nreturn null;")
        try require(await go(actions, ReadingPosition(chapter: "more/second.html")), "The second section")
        let shown = try await javascript(view, Self.places + "return passages().map(p => p.textContent.match(/^.*?第 \\d+ 段。/)[0]);") as? [String] ?? []
        let sections = [("甲节", "first.md"), ("乙节", "more/second.md"), ("丙节", "third.md")].compactMap { title, source in
            shown.last { $0.hasPrefix(title) }.map { (passage: $0, source: source, title: title) }
        }
        try require(sections.count > 1, "Sections on facing pages: \(shown)")

        // A note is of the section it is in, whichever is being read.
        for section in sections {
            _ = try await javascript(view, Self.places + """
                const range = document.createRange(), block = passages().find(p => p.textContent.startsWith("\(section.passage)"));
                range.setStart(block.firstChild, 0); range.setEnd(block.firstChild, 5);
                getSelection().removeAllRanges(); getSelection().addRange(range);
                return null;
                """)
            guard let target = await actions.captureNoteTarget() else { throw Failure("No note in \(section.source)") }
            try require(target.source == section.source && target.position.chapterTitle == section.title && target.quote.hasPrefix(section.title),
                        "A note in \(section.source): \(target)")
            try await wait("the selection") { actions.textSelection?.context.hasPrefix(section.passage) == true }
        }
        _ = try await javascript(view, "getSelection().removeAllRanges(); return null;")

        // The arrow keys go on from the last lines of one into the next.
        _ = try await click(sections[0].passage, atEnd: true, in: window, view)
        try await wait("an editor at the end of a section") {
            guard edits.activeSource == sections[0].source else { return false }
            return (try? await javascript(view, "return !!document.activeElement?.closest('.cm-content');")) as? Bool == true
        }
        for _ in 0..<4 where edits.activeSource == sections[0].source {
            send(.downArrow, code: 125, to: window)
            try await Task.sleep(for: .milliseconds(300))
        }
        try await wait("the next section to open") { edits.activeSource != nil }
        try require(edits.activeSource == sections[1].source, "The next section is open: \(edits.activeSource ?? "nothing")")
        // The section is known a moment before its passage has opened.
        try await wait("the passage of the next section") {
            (try? await javascript(view, "return !!window.__mdpressInlineSnapshot?.();")) as? Bool == true
        }
        try require(await actions.finishInlineEditing() && saved.isEmpty, "Nothing was changed")

        var written: [String] = []
        for (index, section) in (sections + sections.prefix(1)).enumerated() {
            let word = "改\(index)"
            _ = try await click(section.passage, atEnd: true, in: window, view)
            try await wait("an editor in \(section.source)") {
                guard edits.activeSource == section.source else { return false }
                return (try? await javascript(view, "return !!document.activeElement?.closest('.cm-content');")) as? Bool == true
            }
            try require(saved == written, "Before \(section.source) is changed: \(saved)")
            try require(view.url?.path == "/" + section.source.replacingOccurrences(of: ".md", with: ".html"), "The section clicked is the one being read: \(view.url?.path ?? "")")
            _ = try await javascript(view, "document.execCommand('insertText', false, '\(word)'); return null;")
            try await wait("the change") { edits.hasPending }
            written.append(section.source)
        }
        try require(await actions.finishInlineEditing(), "Close the last edit")
        try require(saved == written, "Each edit was saved to its own file: \(saved), not \(written)")
        for section in sections {
            let text = try String(contentsOf: book.appendingPathComponent(section.source), encoding: .utf8)
            for (index, other) in (sections + sections.prefix(1)).enumerated() {
                try require(text.contains("改\(index)") == (other.source == section.source), "Change \(index) in \(section.source)")
            }
        }

        // The rebuilt book has both, on the pages as they are.
        let before = try await firstPassage(view)
        let rebuilt = try await engine.makePreview(book: book)
        defer { try? files.removeItem(at: rebuilt.deletingLastPathComponent()) }
        try require(await actions.showRebuilt(rebuilt) != nil, "Show the rebuilt book")
        try await wait("the edits as text") {
            (try? await javascript(view, "return !document.querySelector('.mdpress-inline-edit') && \(sections.indices.map { "document.getElementById('mdpress-leaves').textContent.includes('改\($0)')" }.joined(separator: " && "));")) as? Bool == true
        }
        try await require(before, view, "After the rebuild")
        try require(try await javascript(view, "return window.sameDocument === true;") as? Bool == true, "Still one page")
        print("Reader section workflows passed")
    }

    @MainActor
    private static func joined(_ view: WKWebView) async throws {
        try await wait("the sections of the chapter") {
            guard await paged(view) else { return false }
            return (try? await javascript(view, "return document.querySelectorAll('#mdpress-leaves > .content').length;")) as? Int == 4
        }
    }

    /// The status bar says that two pages have room when they do, once, and a click turns them on.
    @MainActor
    private static func hintOnce(_ actions: ReaderActions, reader: NSWindow, _ view: WKWebView) async throws {
        let defaults = UserDefaults.standard, key = ReaderPageLayout.twoPagesHintPreference
        defaults.set(false, forKey: key)
        defer { defaults.removeObject(forKey: key) }
        let hint = { (source: String) in
            mount(TwoPagesHint(actions: actions, isReading: true, source: source, space: 600, isAppActive: { true })
                .frame(width: 600, height: 24, alignment: .leading), width: 600, height: 24)
        }
        reader.setContentSize(NSSize(width: 760, height: 800))
        try await wait("no room for two pages") { await !actions.invitesTwoPages() }
        let narrow = hint("README.md")
        try await Task.sleep(for: .seconds(3))
        unmount(narrow)
        try require(!defaults.bool(forKey: key), "A narrow window has no hint")

        reader.setContentSize(NSSize(width: 1400, height: 800))
        try await wait("room for two pages") { await actions.invitesTwoPages() }
        let bar = hint("README.md")
        defer { unmount(bar) }
        try await wait("the hint") { defaults.bool(forKey: key) }
        try await Task.sleep(for: .milliseconds(500))
        press(at: NSPoint(x: 40, y: 12), in: bar)
        try await wait("two pages after a click on the hint") { await paged(view) }
        defaults.set(false, forKey: ReaderPageLayout.twoPagesPreference)
        try await wait("the scrolling page") { await !paged(view) }
        try await Task.sleep(for: .seconds(3))
        press(at: NSPoint(x: 40, y: 12), in: bar)
        try await Task.sleep(for: .milliseconds(300))
        try require(!defaults.bool(forKey: ReaderPageLayout.twoPagesPreference), "The hint does not come back")
    }

    @MainActor
    private static func paged(_ view: WKWebView) async -> Bool {
        (try? await javascript(view, "return document.documentElement.classList.contains('two-pages');")) as? Bool == true
    }

    /// The number of the first passage that starts on the spread shown.
    @MainActor
    private static func firstPassage(_ view: WKWebView) async throws -> String {
        try await javascript(view, """
            const page = document.getElementById("mdpress-leaves").getBoundingClientRect();
            const at = [...document.querySelectorAll("#mdpress-leaves > .content > p")].find(p => {
                const box = p.getClientRects()[0];
                return box.left > page.left - 5 && box.left < page.right;
            });
            return at.textContent.match(/^.*?第 \\d+ 段。/)[0];
            """) as? String ?? "nothing"
    }

    @MainActor
    private static func require(_ passage: String, _ view: WKWebView, _ message: String) async throws {
        let shown = try await firstPassage(view)
        try require(shown == passage, "\(message): \(passage), not \(shown)")
    }

    @MainActor
    private static func press(_ key: NSEvent.SpecialKey, in window: NSWindow, _ view: WKWebView) async throws {
        let before = try await javascript(view, "return document.querySelector('.page-folio').textContent;") as? String
        window.makeFirstResponder(view)
        send(key, code: key == .rightArrow ? 124 : 123, to: window)
        try await wait("the page to turn") {
            (try? await javascript(view, "return document.querySelector('.page-folio').textContent;")) as? String != before
        }
        // Let what follows a turn end.
        try await Task.sleep(for: .milliseconds(350))
    }

    @MainActor
    private static func send(_ key: NSEvent.SpecialKey, code: UInt16, to window: NSWindow) {
        for kind in [NSEvent.EventType.keyDown, .keyUp] {
            window.sendEvent(NSEvent.keyEvent(with: kind, location: .zero, modifierFlags: [.function, .numericPad], timestamp: ProcessInfo.processInfo.systemUptime,
                                              windowNumber: window.windowNumber, context: nil, characters: String(key.unicodeScalar),
                                              charactersIgnoringModifiers: String(key.unicodeScalar), isARepeat: false, keyCode: code)!)
        }
    }

    /// Where the text of the chapter is, and whether it moved since the last click.
    private static let places = """
        const article = document.getElementById("mdpress-leaves"), page = article.getBoundingClientRect();
        const shown = box => box.left > page.left - 5 && box.left < page.right;
        const letters = root => {
            const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT), range = document.createRange(), out = [];
            while (walker.nextNode()) {
                const node = walker.currentNode;
                if (node.parentElement.closest(".header-anchor, button, [aria-hidden], .page-nav, .page-foot")) continue;
                for (let i = 0; i < node.length; i++) {
                    if (!/\\S/.test(node.data[i])) continue;
                    range.setStart(node, i); range.setEnd(node, i + 1);
                    const box = Array.from(range.getClientRects()).find(box => box.width);
                    if (box) out.push([node.data[i], box.left, box.top, box.height]);
                }
            }
            return out;
        };
        const passages = () => [...article.querySelectorAll(":scope > .content > p")].filter(p => { const all = letters(p); return all.length && shown({ left: all[0][1] }) && shown({ left: all.at(-1)[1] }); });
        const moved = () => {
            const now = letters(article), before = window.lettersBefore, text = list => list.map(at => at[0]).join("");
            if (text(now) !== text(before)) return "other text";
            const at = now.findIndex((place, i) => Math.abs(place[1] - before[i][1]) > 1 || Math.abs(place[2] - before[i][2]) > 1.5);
            return at < 0 ? "" : text(now.slice(at, at + 8)) + " by " + (now[at][1] - before[at][1]) + ", " + (now[at][2] - before[at][2]);
        };
        const caret = () => {
            // A background window can have a hidden cursor. Use the selection
            // below when the cursor has no box, not a zero rect at the origin.
            const drawn = document.querySelector(".mdpress-inline-edit:not(.mdpress-divided) .cm-cursor-primary")?.getClientRects()[0];
            const { focusNode, focusOffset } = getSelection(), range = document.createRange();
            range.setStart(focusNode, focusOffset);
            const box = drawn ?? range.getClientRects()[0] ?? focusNode.parentElement.getClientRects()[0];
            return [box.left, box.top + box.height / 2];
        };

        """

    /// A diagram being edited stays where it is in the two pages, and its code opens on the facing one.
    @MainActor
    private static func verifyDiagram(after paragraphs: Int) async throws {
        let files = FileManager.default
        let root = files.temporaryDirectory.appendingPathComponent("mdpress-diagram-\(UUID())", isDirectory: true)
        let book = root.appendingPathComponent("Book", isDirectory: true)
        try files.createDirectory(at: book, withIntermediateDirectories: true)
        defer { try? files.removeItem(at: root) }
        let text = { (count: Int) in String(repeating: String(repeating: "图前后的文字把这一页填满，读者停在原来的位置。", count: 8) + "\n\n", count: count) }
        let steps = (0..<16).map { "  S\($0) --> S\($0 + 1)" }.joined(separator: "\n")
        try "# 图\n\n\(text(paragraphs))```mermaid\ngraph TD\n\(steps)\n```\n\n\(text(10))"
            .write(to: book.appendingPathComponent("README.md"), atomically: true, encoding: .utf8)
        let engine = DesktopExport(executable: URL(fileURLWithPath: CommandLine.arguments[1]))
        let site = try await engine.makePreview(book: book)
        defer { try? files.removeItem(at: site.deletingLastPathComponent()) }

        let defaults = UserDefaults.standard
        defaults.set(true, forKey: ReaderPageLayout.twoPagesPreference)
        defer { defaults.removeObject(forKey: ReaderPageLayout.twoPagesPreference) }
        let snapshot = try FolderProjectSnapshot.scan(in: book)
        let edits = ReaderInlineEditSession(root: book, snapshot: snapshot, autosaveEnabled: false,
                                           storage: root.appendingPathComponent("drafts")) { _, _ in }
        let actions = ReaderActions()
        let window = mount(LocalBookReader(directory: site, actions: actions, position: ReadingPosition(chapter: "index.html"),
                                           notes: [], inlineEdits: edits, onPositionChange: { _ in }))
        defer { unmount(window) }
        let view = try await loadedView(actions)
        try await wait("two pages with a diagram") {
            guard await paged(view) else { return false }
            return (try? await javascript(view, "return !!document.querySelector('.mermaid-diagram svg');")) as? Bool == true
        }
        let mermaid = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("internal/mermaid/assets/mermaid.min.js")
        for script in [try editorScript().source, try String(contentsOf: mermaid, encoding: .utf8)] {
            _ = try await view.evaluateJavaScript(script + "\n;0", in: nil, contentWorld: ReaderPositionBridge.world)
        }
        let shown = """
            const leaves = document.querySelector("#mdpress-leaves"), page = leaves.getBoundingClientRect();
            const svg = document.querySelector(".mermaid-diagram svg"), box = svg.getBoundingClientRect();
            const seen = box.left >= page.left && box.right <= page.right + 1 && box.top >= page.top - 1 && box.bottom <= page.top + leaves.clientHeight + 1;
            """
        for _ in 0..<6 {
            if try await javascript(view, shown + "return seen;") as? Bool == true { break }
            try await press(.rightArrow, in: window, view)
        }
        let place = shown + "return [leaves.scrollLeft, box.left, box.top, box.height].map(Math.round).join();"
        let read = try await javascript(view, place) as? String
        guard let point = try await javascript(view, shown + "return [box.left + box.width / 2, box.top + 12];") as? [Double] else {
            throw Failure("Missing diagram")
        }
        click(view.convert(NSPoint(x: point[0], y: view.isFlipped ? point[1] : view.bounds.height - point[1]), to: nil), in: window)
        try await wait("the code of the drawing") {
            (try? await javascript(view, "return !!document.querySelector('.mdpress-diagram-edit .cm-line');")) as? Bool == true
        }
        try await Task.sleep(for: .milliseconds(500))
        try require(await paged(view), "Two pages to edit a diagram in")
        let sample = "after \(paragraphs) paragraphs"
        let opened = try await javascript(view, place) as? String
        try require(opened == read, "The drawing \(sample) stays: \(read ?? "?") became \(opened ?? "?")")
        let beside = try await javascript(view, shown + """
            const code = document.querySelector(".mdpress-diagram-edit > .cm-editor").getBoundingClientRect(), middle = page.left + page.width / 2;
            const facing = box.left > middle ? code.right < middle : code.left > middle;
            return facing && code.left >= page.left - 1 && code.right <= page.right + 1 && code.top >= page.top - 1 && code.bottom <= page.top + leaves.clientHeight + 1
                ? "" : JSON.stringify([page, box, code]);
            """) as? String
        try require(beside == "", "The code \(sample) is on the facing page: \(beside ?? "?")")
        try require(await actions.finishInlineEditing(), "Close the unchanged diagram")
        try await Task.sleep(for: .milliseconds(1200))
        let closed = try await javascript(view, place) as? String
        try require(closed == read, "The diagram \(sample) as it was read: \(read ?? "?") became \(closed ?? "?")")
    }

    /// The down arrow key goes through the lines of the open passage in order, over the page.
    @MainActor
    private static func followLines(in window: NSWindow, _ view: WKWebView) async throws {
        let lines = try await javascript(view, "return [...document.querySelector('.cm-content').getClientRects()].reduce((sum, part) => sum + part.height, 0) / parseFloat(getComputedStyle(document.querySelector('.cm-line')).lineHeight);") as? Double ?? 0
        let place = places + "const [x, y] = caret(); return (x > page.left + page.width / 2 ? 10000 : 0) + y;"
        var last = try await javascript(view, place) as? Double ?? 0
        for line in 1..<Int(lines.rounded()) {
            send(.downArrow, code: 125, to: window)
            try await Task.sleep(for: .milliseconds(60))
            let now = try await javascript(view, place) as? Double ?? 0
            try require(now > last + 10 && (now - last < 60 || last < 10000 && now > 10000), "Line \(line) of \(lines): from \(last) to \(now)")
            last = now
        }
        try require(last > 10000, "The caret goes over the page: \(last)")
    }

    /// Clicks a character near the start or the end of the passage, and returns where.
    @MainActor
    private static func click(_ passage: String, atEnd: Bool, in window: NSWindow, _ view: WKWebView) async throws -> [Double] {
        // The pages are laid out again after an edit closes.
        try await wait("the passage to click: \(passage)") {
            (try? await javascript(view, places + "return passages().some(p => p.textContent.startsWith('\(passage)'));")) as? Bool == true
        }
        let point = try await javascript(view, places + """
            window.lettersBefore = letters(article);
            const all = letters(passages().find(p => p.textContent.startsWith("\(passage)")));
            const [, left, top, height] = all[\(atEnd) ? all.length - 4 : 6];
            return [left + 4, top + height / 2];
            """) as? [Double]
        guard let point else { throw Failure("Missing passage") }
        click(view.convert(NSPoint(x: point[0], y: view.isFlipped ? point[1] : view.bounds.height - point[1]), to: nil), in: window)
        return point
    }

    @MainActor
    private static func click(_ place: NSPoint, in window: NSWindow) {
        window.sendEvent(mouse(.leftMouseDown, at: place, in: window))
        window.sendEvent(mouse(.leftMouseUp, at: place, in: window))
    }

    /// A button of macOS 26 waits for the mouse to go up before the event that
    /// pressed it returns, so that is in the queue first.
    @MainActor
    private static func press(at place: NSPoint, in window: NSWindow) {
        NSApplication.shared.postEvent(mouse(.leftMouseUp, at: place, in: window), atStart: false)
        window.sendEvent(mouse(.leftMouseDown, at: place, in: window))
    }

    @MainActor
    private static func mouse(_ kind: NSEvent.EventType, at place: NSPoint, in window: NSWindow) -> NSEvent {
        NSEvent.mouseEvent(with: kind, location: place, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                           windowNumber: window.windowNumber, context: nil, eventNumber: 1, clickCount: 1,
                           pressure: kind == .leftMouseDown ? 1 : 0)!
    }

    @MainActor
    private static func go(_ actions: ReaderActions, _ position: ReadingPosition) async -> Bool {
        await withCheckedContinuation { done in actions.navigate(to: position) { done.resume(returning: $0) } }
    }

    @MainActor
    private static func editorScript() throws -> WKUserScript {
        let bundle = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("desktop/macos/live-preview/editor.bundle.js")
        guard let script = ReaderInlineEditBridge.editorScript(at: bundle) else { throw Failure("Missing Live Preview bundle") }
        return script
    }

    @MainActor
    private static func mount(_ content: some View, width: CGFloat = 1400, height: CGFloat = 800) -> NSWindow {
        let host = NSHostingView(rootView: content)
        let window = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: width, height: height),
                              styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        window.orderBack(nil)
        return window
    }

    @MainActor
    private static func unmount(_ window: NSWindow) {
        window.orderOut(nil)
        window.contentView = nil
        window.close()
    }

    @MainActor
    private static func loadedView(_ actions: ReaderActions) async throws -> WKWebView {
        try await wait("the book reader", for: .seconds(20)) {
            guard let view = actions.webView, !view.isLoading else { return false }
            return (try? await javascript(view, "return !!window.__mdpressCapturePosition?.();")) as? Bool == true
        }
        guard let view = actions.webView else { throw Failure("Missing book reader") }
        return view
    }

    @MainActor
    private static func javascript(_ view: WKWebView, _ script: String, world: WKContentWorld? = nil) async throws -> Any? {
        try await view.callAsyncJavaScript(script, arguments: [:], in: nil, contentWorld: world ?? ReaderPositionBridge.world)
    }

    @MainActor
    private static func wait(_ label: String, for limit: Duration = .seconds(10),
                             until condition: @MainActor () async -> Bool) async throws {
        let deadline = ContinuousClock.now + limit
        while !(await condition()) {
            guard ContinuousClock.now < deadline else { throw Failure("Timed out waiting for \(label)") }
            try await Task.sleep(for: .milliseconds(10))
        }
    }

    private static func require(_ condition: Bool, _ message: String) throws {
        guard condition else { throw Failure(message) }
    }

    private struct Failure: Error, CustomStringConvertible {
        let description: String
        init(_ description: String) { self.description = description }
    }
}
