import AppKit
import os
import PDFKit
import SwiftUI
import WebKit

/// A chapter is translated where it stands: the book's own text, the reader's
/// place and editing are as before, and the next chapter is ready in time.
@main
struct ReaderTranslationWorkflows {
    @MainActor
    static func main() {
        NSApplication.shared.setActivationPolicy(.accessory)
        // Nobody is there to answer a question, and none should come up.
        RunLoop.main.add(Timer(timeInterval: 0.01, repeats: true) { _ in
            MainActor.assumeIsolated {
                guard let question = NSApp.modalWindow else { return }
                question.orderOut(nil)
                print("A question came up")
                exit(EXIT_FAILURE)
            }
        }, forMode: .modalPanel)
        Task {
            do {
                try await verify()
                print("Reader translation workflows passed")
                exit(EXIT_SUCCESS)
            } catch {
                print(error)
                exit(EXIT_FAILURE)
            }
        }
        NSApplication.shared.run()
    }

    /// Translates by putting 译 before each passage, and keeps count.
    @MainActor
    private final class Stub: TranslationEngine {
        let parallel = 2
        let sizes = (first: 200, later: 600)
        var asked: [String] = []
        var fails = false
        var delay = Duration.milliseconds(5)

        func translate(_ passages: [String], from source: String?, before: String, chapter: String,
                       found: @escaping @MainActor ([Int: String]) -> Void) async throws {
            asked += passages
            if fails { throw AIConnectionError.network }
            for (index, passage) in passages.enumerated() {
                try await Task.sleep(for: delay)
                found([index: "译：" + SystemTranslator.restored(SystemTranslator.bare(passage), from: passage)])
            }
        }
    }

    @MainActor
    private static func verify() async throws {
        guard CommandLine.arguments.count == 2 else { throw Failure("Usage: ReaderTranslationWorkflows ENGINE") }
        let engine = DesktopExport(executable: URL(fileURLWithPath: CommandLine.arguments[1]))
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("mdpress-translation-\(UUID())", isDirectory: true)
        let book = root.appendingPathComponent("Book", isDirectory: true)
        try FileManager.default.createDirectory(at: book, withIntermediateDirectories: true)
        let suite = "mdpress.translation.\(UUID())"
        let defaults = UserDefaults(suiteName: suite)!
        defer {
            defaults.removePersistentDomain(forName: suite)
            try? FileManager.default.removeItem(at: root)
        }
        defaults.set("zh-Hans", forKey: TranslationLanguage.preference)
        try write(book)
        try verifyText()
        try verifyExcerpt()
        try await verifyModel()
        try await verifyBook(book, root: root, engine: engine, defaults: defaults)
        try await verifyTwoPages(book, root: root, engine: engine, defaults: defaults)
        try await verifyEPUB(book, root: root, engine: engine, defaults: defaults)
        try await verifyHTML(root: root, defaults: defaults)
        try await verifyPDF(root: root, defaults: defaults)
    }

    private static func write(_ book: URL) throws {
        func paragraphs(_ name: String) -> String {
            (1...50).map { "Paragraph \($0) of the \(name) chapter has enough words in it to fill a good part of a line.\n" }.joined(separator: "\n")
        }
        for (name, text) in [
            "SUMMARY.md": "# Summary\n\n- [First](first.md)\n- [Second](second.md)\n- [Third](third.md)\n- [Chinese](chinese.md)\n",
            "first.md": """
                # First things

                Run `mdpress serve` and read [the second chapter](second.md) with *great* care.

                - A list item with $x^2$ in it

                  A paragraph below it.
                - Another list item

                | Name | Meaning |
                | --- | --- |
                | `cover` | Whether there is a cover |

                ```sh
                echo "Code is never translated"
                ```

                \(paragraphs("first"))
                """,
            "second.md": "# Second things\n\n\(paragraphs("second"))",
            "third.md": "# Third things\n\n\(paragraphs("third"))",
            "chinese.md": "# 中文章节\n\n" + (1...30).map { "这是第 \($0) 段，已经是中文，不需要翻译。\n" }.joined(separator: "\n")
        ] { try text.write(to: book.appendingPathComponent(name), atomically: true, encoding: .utf8) }
    }

    // MARK: - Text

    @MainActor
    private static func verifyText() throws {
        let source = "Run ⟦x1=git push⟧ as ⟦a2⟧the guide⟦/a2⟧ ⟦e3⟧says⟦/e3⟧."
        try require(TranslationMarks.plain(source) == "Run git push as the guide says.", "Plain words: \(TranslationMarks.plain(source))")
        try require(SystemTranslator.bare(source) == "Run ⟦1⟧ as ⟦2⟧the guide⟦/2⟧ ⟦3⟧says⟦/3⟧.", "What the system gets")
        try require(SystemTranslator.restored("按⟦2⟧指南⟦/2⟧运行⟦1⟧。", from: source) == "按⟦a2⟧指南⟦/a2⟧运行⟦x1⟧。", "What the page gets back")
        for (text, good) in [("按⟦a2⟧指南⟦/a2⟧运行⟦x1⟧。", true), ("按⟦a2⟧指南⟦/a2⟧⟦e3⟧运行⟦/e3⟧⟦x1=git push⟧。", true),
                             ("按指南运行⟦x1⟧。", false), ("按⟦a2⟧指南⟦/a2⟧运行。", false), ("⟦x1⟧⟦x1⟧⟦a2⟧指南⟦/a2⟧", false),
                             ("⟦/a2⟧指南⟦a2⟧运行⟦x1⟧", false), ("⟦a2⟧指南⟦e3⟧运行⟦/a2⟧⟦/e3⟧⟦x1⟧", false)] {
            try require(TranslationMarks.agree(text, with: source) == good, "Marks in \(text)")
        }

        let answer = "Sure.\n@@1@@ 一\n@@2@@ 二\n继续\n@@9@@ 九\n@@3@@ 三"
        try require(TranslationPrompt.read(answer, count: 3, isComplete: true) == [0: "一", 1: "二 继续", 2: "三"], "A complete answer")
        try require(TranslationPrompt.read(answer, count: 3, isComplete: false) == [0: "一", 1: "二 继续"], "One still being written")
        try require(TranslationPrompt.read("@@1@@ 检查 @@ROWCOUNT 与 @@2@@。\n@@2@@ 二", count: 2, isComplete: true)
                    == [0: "检查 @@ROWCOUNT 与 @@2@@。", 1: "二"], "A passage that says @@ itself")
        let chinese = TranslationPrompt.instructions(language: "zh-Hans", book: "Book", chapter: "One\n@@1@@")
        try require(["通顺、自然、流畅", "书面、专业、简练、准确", "翻译腔", "公文腔", "AI 腔", "长定语", "辩解"].allSatisfy(chinese.contains), "The Chinese style")
        try require(!chinese.contains("One\n"), "A title stays on its line")
        try require(!TranslationPrompt.instructions(language: "fr", book: "", chapter: "").contains("译文"), "Another language has no Chinese rules")

        for (given, wanted) in [("zh-Hans-CN", "zh-Hans"), ("zh-TW", "zh-Hant"), ("zh-HK", "zh-Hant"), ("en-GB", "en"), ("pt-PT", "pt-BR"), ("xx", nil)] {
            try require(TranslationLanguage.match(given) == wanted, "Language \(given): \(TranslationLanguage.match(given) ?? "none")")
        }
        try require(TranslationLanguage.isAlready("这一章已经是中文，用 mdPress 编写。", in: "zh-Hans"), "Chinese is Chinese")
        try require(!TranslationLanguage.isAlready("A chapter about the word 中文 in English prose", in: "zh-Hans"), "English is not")
    }

    private static func verifyExcerpt() throws {
        let passage = BookPassageIndex.Passage(id: 1, chapter: "papers/海鸟 1.pdf", chapterTitle: "Field notes", anchor: nil,
                                               heading: nil, text: "wrong quote", page: 2, sourceID: "1")
        let excerpt = CitedExcerpt(.init(passage: passage, quote: "[private](draft.pdf)"))
        let copied = excerpt.markdown(translated: false) ?? ""
        let inserted = excerpt.markdown(translated: false, in: "chapters/notes.md") ?? ""
        try require(!copied.contains("papers/") && !copied.contains("wrong quote") && !copied.contains("[private]("),
                    "A copied source does not link to a local document or embed other links")
        try require(inserted.contains("../papers/%E6%B5%B7%E9%B8%9F%201.pdf#page=2 \"mdpress:source\""),
                    "The project excerpt returns to the page without a download: \(inserted)")
        try require(excerpt.markdown(translated: true) == nil, "A missing translation never becomes a labelled original")
        try require(MarkdownInsertion.text("quote", into: "👋", at: 1, block: true) == nil, "Don't split a surrogate pair")
    }

    /// Marks a model loses are asked for again, then given up for the words.
    @MainActor
    private static func verifyModel() async throws {
        let inputs = Inputs()
        let engine = ModelTranslationEngine(language: "zh-Hans", book: "Book") { _, input, onPartial in
            let round = await inputs.add(input)
            switch round {
            case 1:
                onPartial("@@1@@ 第一段\n@@2@@ 没有")
                return "@@1@@ 第一段\n@@2@@ 没有标记\n@@3@@ 用⟦x1⟧。"
            case 2: return "@@1@@ 还是没有"
            default: return "@@1@@ 运行 git push。"
            }
        }
        var found: [Int: String] = [:]
        try await engine.translate(["One", "Run ⟦x1=git push⟧.", "Use ⟦x1=ls⟧."], from: "en", before: "Earlier", chapter: "") { found.merge($0) { $1 } }
        try require(found == [0: "第一段", 1: "运行 git push。", 2: "用⟦x1⟧。"], "What the model found: \(found)")
        let sent = await inputs.all
        try require(sent.count == 3 && sent[0].contains("Earlier") && sent[1] == "@@1@@ Run ⟦x1=git push⟧." && sent[2] == "@@1@@ Run git push.",
                    "What it was asked: \(sent)")

        // One passage the service refuses does not take the others with it.
        let picky = ModelTranslationEngine(language: "zh-Hans", book: "") { _, input, _ in
            if input.contains("Refused") { throw AIConnectionError.generationResponse }
            return input.replacingOccurrences(of: "Good", with: "好")
        }
        found = [:]
        try await picky.translate(["Good 1", "Refused", "Good 2"], from: "en", before: "", chapter: "") { found.merge($0) { $1 } }
        try require(found == [0: "好 1", 2: "好 2"], "All but the refused one: \(found)")
        do {
            try await picky.translate((1...9).map { "Refused \($0)" }, from: "en", before: "", chapter: "") { _ in }
            throw Failure("A service that refuses everything is a failure")
        } catch AIConnectionError.generationResponse {}
    }

    private actor Inputs {
        var all: [String] = []
        func add(_ input: String) -> Int { all.append(input); return all.count }
    }

    // MARK: - A Markdown book

    @MainActor
    private static func verifyBook(_ book: URL, root: URL, engine: DesktopExport, defaults: UserDefaults) async throws {
        let site = try await engine.makePreview(book: book)
        defer { try? FileManager.default.removeItem(at: site.deletingLastPathComponent()) }
        let stub = Stub(), cache = root.appendingPathComponent("cache")
        let translation = ReaderTranslation(cache: TranslationCache(folder: cache), defaults: defaults)
        stand(stub, in: translation)
        var agrees = false, questions = 0
        translation.confirm = { _, _ in
            questions += 1
            return agrees
        }
        let actions = ReaderActions()
        let snapshot = try FolderProjectSnapshot.scan(in: book)
        let edits = ReaderInlineEditSession(root: book, snapshot: snapshot, autosaveEnabled: true,
                                           storage: root.appendingPathComponent("drafts")) { _, _ in }
        let window = mount(LocalBookReader(directory: site, actions: actions, position: ReadingPosition(chapter: "first.html"), inlineEdits: edits,
                                           translatedBook: .init(id: "book", title: "Book")), translation, defaults)
        defer { unmount(window) }
        let view = try await loadedView { actions.webView }
        let world = ReaderPositionBridge.world
        try await wait("the page to translate") { translation.hasPage }
        func text(_ script: String) async throws -> String { try await javascript(view, script, world) as? String ?? "" }
        let main = "document.getElementById('main-content')"
        // The page's own script may still be setting the page up.
        try await wait("a page at rest") {
            let before = try? await text("return \(main).innerHTML")
            try? await Task.sleep(for: .milliseconds(150))
            return (try? await text("return \(main).innerHTML")) == before
        }
        let words = try await text("return \(main).textContent"), markup = try await text("return \(main).innerHTML")
        try require(stub.asked.isEmpty, "Nothing is translated unasked")

        // Nothing goes to an AI service before the reader agrees, once.
        translation.setMode(.bilingual)
        try await wait("the refusal") { translation.mode == .original }
        try await Task.sleep(for: .milliseconds(100))
        try require(questions == 1 && stub.asked.isEmpty, "Without consent nothing is sent")
        agrees = true

        // The reader is in the middle of the chapter when the translation starts.
        _ = try await javascript(view, "document.scrollingElement.scrollTop = 1500; return null;", world)
        let place = """
            const line = [...document.querySelectorAll('#main-content p')].find(p => p.getBoundingClientRect().bottom > 1);
            window.__line ??= line;
            return window.__line.getBoundingClientRect().top;
            """
        let before = try await javascript(view, place, world) as? Double ?? 0
        translation.setMode(.bilingual)
        try await finish(translation, view, world)
        let after = try await javascript(view, place, world) as? Double ?? 0
        try require(abs(before - after) <= 1, "The line being read stays: \(before), \(after)")
        try require(try await text("return \(main).textContent") == words, "The book's own text is as it was")
        try require(!stub.asked.contains { $0.contains("never translated") }, "Code is left alone")
        let shown = """
            const box = host => host?.shadowRoot?.querySelector('.translation');
            const of = start => [...document.querySelectorAll('#main-content *')].filter(e => box(e) && e.textContent.trim().startsWith(start)).at(-1);
            """
        let run = try await text(shown + "return box(of('Run ')).innerHTML.replace(/ style=\"[^\"]*\"/g, '')")
        try require(run == "译：Run <code>mdpress serve</code> and read <a href=\"second.html\">the second chapter</a> with great care."
                    || run.contains("译：Run <code>mdpress serve</code> and read <a "), "A sentence with code and a link: \(run)")
        for start in ["A list item", "A paragraph below", "Another list item", "Meaning", "Whether"] {
            try require(try await text(shown + "return box(of('\(start)'))?.textContent ?? ''").hasPrefix("译："), "\(start) is translated")
        }
        try require(try await javascript(view, shown + "return !!box(of('A list item')).querySelector('.katex');", world) as? Bool == true, "A formula is kept")

        try await verifySelection(view, in: window, actions, translation)

        // Translation alone, and back to the book as it was.
        translation.setMode(.translated)
        try await wait("the translation alone") {
            (try? await javascript(view, shown + "return of('Paragraph 9 ').shadowRoot.querySelector('slot').hidden", world)) as? Bool == true
        }
        translation.setMode(.original)
        try await wait("the original") { (try? await text("return \(main).innerHTML")) == markup }
        let made = stub.asked.count
        translation.setMode(.bilingual)
        try await finish(translation, view, world)
        try require(stub.asked.count == made, "What is known is not translated again")

        // Close to the end, the next chapter gets ready, and shows at once.
        _ = try await javascript(view, "document.scrollingElement.scrollTop = 1e6; return null;", world)
        try await wait("the next chapter") { stub.asked.contains { $0.contains("Paragraph 50 of the second") } }
        try await Task.sleep(for: .milliseconds(400))
        try require(!stub.asked.contains { $0.contains("the third") }, "No more than one chapter ahead")
        let ready = stub.asked.count
        _ = try await javascript(view, """
            window.__first = null;
            document.addEventListener('reader-page-change', () => requestAnimationFrame(() => {}), true);
            const watch = new MutationObserver(() => {
                const heading = document.querySelector('#main-content h1');
                if (!heading?.textContent.includes('Second')) return;
                watch.disconnect();
                queueMicrotask(() => queueMicrotask(() => { window.__first = !!heading.shadowRoot?.querySelector('.translation'); }));
            });
            watch.observe(document.body, { childList: true, subtree: true });
            document.querySelector('.page-nav .next').click();
            return null;
            """, world)
        try await wait("the second chapter") { (try? await text("return document.querySelector('#main-content h1').textContent"))?.contains("Second") == true }
        try await wait("its first look") { (try? await javascript(view, "return window.__first !== null", world)) as? Bool == true }
        try require(try await javascript(view, "return window.__first", world) as? Bool == true, "The next chapter opens translated")
        try await finish(translation, view, world)
        try require(stub.asked.count == ready, "It was ready: \(stub.asked.count - ready) more passages")

        // A chapter in the reader's language needs nothing.
        try require(await go(actions, "chinese.html"), "Open the Chinese chapter")
        try await wait("word that it needs none") { translation.status == .same }
        try require(!stub.asked.contains { $0.contains("不需要翻译") }, "Chinese is not translated into Chinese")

        // A failure says so, and can be tried again.
        stub.fails = true
        translation.translateAgain()
        try require(await go(actions, "third.html"), "Open the third chapter")
        try await wait("the failure") { if case .failed = translation.status { true } else { false } }
        stub.fails = false
        translation.retry()
        try await finish(translation, view, world)
        try require(questions == 2, "One yes is enough: \(questions)")

        // Another service in Settings gets the rest, once the reader agrees.
        // Nothing more goes to the one before.
        let old = stub.asked.count, other = Stub()
        translation.configured = { try AIConfiguration.configured(providerOverride: .openAI, modelOverride: "other", defaults: UserDefaults()) }
        translation.makeEngine = { _, _ in other }
        agrees = false
        _ = try await javascript(view, """
            const added = document.createElement('p');
            added.textContent = 'Words that came after the change.';
            document.querySelector('#main-content p').after(added);
            return null;
            """, world)
        try await wait("the question about the other service") { questions == 3 && translation.mode == .original }
        try require(stub.asked.count == old && other.asked.isEmpty, "Neither service gets it: \(stub.asked[old...]) \(other.asked)")
        agrees = true
        translation.setMode(.bilingual)
        try await finish(translation, view, world)
        try require(stub.asked.count == old && other.asked == ["Words that came after the change."], "The other one gets it: \(other.asked)")
        stand(stub, in: translation)
        _ = try await javascript(view, "[...document.querySelectorAll('#main-content p')].find(p => p.textContent.startsWith('Words that')).remove(); return null;", world)

        // An editor is never hidden behind a translation that stands alone.
        translation.setMode(.translated)
        let slot = "return [...document.querySelectorAll('#main-content p')].find(p => p.textContent.startsWith('Paragraph 5 ')).shadowRoot.querySelector('slot').hidden"
        try await wait("the translation in its place") { (try? await javascript(view, slot, world)) as? Bool == true }
        _ = try await javascript(view, """
            window.__edited = [...document.querySelectorAll('#main-content p')].find(p => p.textContent.startsWith('Paragraph 5 '));
            window.__words = [...window.__edited.childNodes];
            const editor = document.createElement('div');
            editor.className = 'mdpress-inline-edit';
            window.__edited.replaceChildren(editor);
            return null;
            """, world)
        try await wait("the editor in sight") {
            (try? await javascript(view, "return window.__edited.shadowRoot.querySelector('slot').hidden", world)) as? Bool == false
        }
        _ = try await javascript(view, "window.__edited.replaceChildren(...window.__words); return null;", world)
        try await wait("the translation again") { (try? await javascript(view, slot, world)) as? Bool == true }
        translation.setMode(.bilingual)
        try await finish(translation, view, world)

        // The original is edited where it stands, below it the translation.
        let script = try editorScript()
        _ = try await javascript(view, script.source + "\nreturn null;", world)
        let others = "return [...document.querySelectorAll('#main-content p')].filter(p => p.shadowRoot?.querySelector('.translation')).length"
        let drawn = try await javascript(view, others, world) as? Int ?? 0
        guard let point = try await javascript(view, """
            const block = [...document.querySelectorAll('#main-content p')].find(p => p.textContent.startsWith('Paragraph 3 '));
            block.scrollIntoView({ block: 'center', behavior: 'instant' });
            const range = document.createRange();
            range.setStart(block.firstChild, 3); range.setEnd(block.firstChild, 4);
            const box = range.getBoundingClientRect();
            return [box.left + box.width / 3, box.top + box.height / 2];
            """, world) as? [Double] else { throw Failure("No paragraph to edit") }
        let press = view.convert(NSPoint(x: point[0], y: view.isFlipped ? point[1] : view.bounds.height - point[1]), to: nil)
        for kind in [NSEvent.EventType.leftMouseDown, .leftMouseUp] {
            window.sendEvent(NSEvent.mouseEvent(with: kind, location: press, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                                                windowNumber: window.windowNumber, context: nil, eventNumber: 1, clickCount: 1,
                                                pressure: kind == .leftMouseDown ? 1 : 0)!)
        }
        try await wait("an editor in the original") {
            guard actions.hasInlineEdit else { return false }
            return (try? await javascript(view, "return !!document.querySelector('.cm-content');", world)) as? Bool == true
        }
        let editing = stub.asked.count
        _ = try await javascript(view, #"document.execCommand("insertText", false, "New "); return null;"#, world)
        try await Task.sleep(for: .milliseconds(200))
        try require(stub.asked.count == editing, "Nothing is translated while it is being written")
        try require(try await javascript(view, others, world) as? Int == drawn, "Every translation stays while one passage is edited")
        // Saved first, or closing it would ask the person at this Mac.
        try require(await actions.saveInlineEdit(), "Save the edit")
        try require(await actions.finishInlineEditing(), "Finish the edit")
        try require(try String(contentsOf: book.appendingPathComponent("third.md"), encoding: .utf8).contains("New "), "The edit is saved")

        // Only what changed in a rebuilt book is translated.
        let file = book.appendingPathComponent("third.md")
        try String(contentsOf: file, encoding: .utf8).replacingOccurrences(of: "Paragraph 7 of", with: "Rewritten paragraph 7 of")
            .write(to: file, atomically: true, encoding: .utf8)
        let rebuilt = try await engine.makePreview(book: book)
        defer { try? FileManager.default.removeItem(at: rebuilt.deletingLastPathComponent()) }
        let unchanged = stub.asked.count
        try require(await actions.showRebuilt(rebuilt) != nil, "Show the rebuilt book")
        try await wait("the changed paragraph") { stub.asked.count > unchanged }
        try await finish(translation, view, world)
        try require(Array(stub.asked[unchanged...]).allSatisfy { $0.hasPrefix("Rewritten paragraph 7") || $0.contains("New ") }, "Only it: \(stub.asked[unchanged...])")

        // A closing window hides the page while its views are taken down, when
        // macOS 26 ends the app if anything they watch changes.
        var changes = 0
        let watch = translation.objectWillChange.sink { changes += 1 }
        translation.hide(view)
        try require(changes == 0, "Nothing changes while a window closes: \(changes)")
        try await wait("the page to be gone") { !translation.hasPage && translation.mode == .original && translation.status == .idle }
        watch.cancel()

        // Kept for the next time, until the reader clears them.
        let again = TranslationCache(folder: cache), kind = TranslationKind(engine: .model, language: "zh-Hans")
        try require(again.known("second.html", of: "book", as: kind).count == 51, "Kept: \(again.known("second.html", of: "book", as: kind).count)")
        again.removeAll(of: "book")
        try require(!again.hasAny(of: "book"), "Cleared")
    }

    /// Words of the translation can be selected and copied across passages,
    /// and neither a click nor a key there edits the book.
    @MainActor
    private static func verifySelection(_ view: WKWebView, in window: NSWindow, _ actions: ReaderActions,
                                        _ translation: ReaderTranslation) async throws {
        let world = ReaderPositionBridge.world
        guard let points = try await javascript(view, """
            const [first, second] = ['Paragraph 20 ', 'Paragraph 21 '].map(start =>
                [...document.querySelectorAll('#main-content p')].find(p => p.textContent.startsWith(start)));
            first.scrollIntoView({ block: 'center', behavior: 'instant' });
            const at = (host, offset) => {
                const range = document.createRange(), text = host.shadowRoot.querySelector('.translation').firstChild;
                range.setStart(text, offset); range.setEnd(text, offset + 1);
                const box = range.getBoundingClientRect();
                return [box.left + 1, box.top + box.height / 2];
            };
            return [...at(first, 2), ...at(second, 14)];
            """, world) as? [Double] else { throw Failure("No translated paragraphs") }
        func send(_ kind: NSEvent.EventType, _ x: Double, _ y: Double) {
            let place = view.convert(NSPoint(x: x, y: view.isFlipped ? y : view.bounds.height - y), to: nil)
            window.sendEvent(NSEvent.mouseEvent(with: kind, location: place, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                                                windowNumber: window.windowNumber, context: nil, eventNumber: 1, clickCount: 1,
                                                pressure: kind == .leftMouseUp ? 0 : 1)!)
        }
        send(.leftMouseDown, points[0], points[1])
        for step in 1...6 {
            send(.leftMouseDragged, points[0] + (points[2] - points[0]) * Double(step) / 6, points[1] + (points[3] - points[1]) * Double(step) / 6)
            try await Task.sleep(for: .milliseconds(15))
        }
        send(.leftMouseUp, points[2], points[3])
        // The last of the drag can arrive after the button is up.
        try await wait("the selected translation") { actions.textSelection?.text.hasSuffix("译：Paragraph 21") == true }
        let selection = actions.textSelection!
        try require(selection.isTranslated && selection.text.hasPrefix("Paragraph 20 of")
                    && !selection.text.contains("Paragraph 22"), "Words of two translations: \(selection.text)")
        let copied = try await javascript(view, """
            const data = new DataTransfer(), event = new ClipboardEvent('copy', { clipboardData: data, bubbles: true, cancelable: true });
            document.body.dispatchEvent(event);
            return event.defaultPrevented ? data.getData('text/plain').replace(/\\s+/g, ' ') : 'not handled';
            """, world) as? String
        try require(copied == selection.text, "Copying takes the same words: \(copied ?? "")")
        send(.leftMouseDown, points[2] + 160, points[3])
        send(.leftMouseUp, points[2] + 160, points[3])
        try await wait("no selection") { actions.textSelection == nil }
        try await Task.sleep(for: .milliseconds(100))
        try require(!actions.hasInlineEdit, "A click on the translation edits nothing")
    }

    /// The pages being read stay on screen as translations come in.
    @MainActor
    private static func verifyTwoPages(_ book: URL, root: URL, engine: DesktopExport, defaults: UserDefaults) async throws {
        let site = try await engine.makePreview(book: book)
        defaults.set(true, forKey: ReaderPageLayout.twoPagesPreference)
        defer {
            defaults.removeObject(forKey: ReaderPageLayout.twoPagesPreference)
            try? FileManager.default.removeItem(at: site.deletingLastPathComponent())
        }
        let stub = Stub(), translation = ReaderTranslation(cache: TranslationCache(folder: root.appendingPathComponent("two")), defaults: defaults)
        stand(stub, in: translation)
        let actions = ReaderActions()
        let window = mount(LocalBookReader(directory: site, actions: actions, position: ReadingPosition(chapter: "second.html"),
                                           translatedBook: .init(id: "two", title: "Book")), translation, defaults, width: 1300)
        defer { unmount(window) }
        let view = try await loadedView { actions.webView }
        let world = ReaderPositionBridge.world
        try await wait("two pages") {
            (try? await javascript(view, "return document.documentElement.classList.contains('two-pages')", world)) as? Bool == true && translation.hasPage
        }
        try require(await go(actions, "second.html", offset: 1200), "Go to the middle")
        let seen = """
            const shown = [...document.querySelectorAll('#mdpress-leaves p')].filter(p => {
                const box = p.getClientRects()[0];
                return box && box.left >= 0 && box.right <= innerWidth && box.bottom > 0 && box.top < innerHeight;
            }).map(p => p.textContent.slice(0, 40));
            return shown;
            """
        try await Task.sleep(for: .milliseconds(300))
        guard let before = try await javascript(view, seen, world) as? [String], let first = before.first else { throw Failure("No text on the pages") }
        try require(!first.hasPrefix("Paragraph 1 "), "In the middle: \(first)")
        translation.setMode(.bilingual)
        try await finish(translation, view, world)
        try await Task.sleep(for: .milliseconds(300))
        let after = try await javascript(view, seen, world) as? [String] ?? []
        try require(after.contains(first), "The passage at the top left stays on screen: \(first), then \(after)")
        translation.hide(view)
    }

    // MARK: - EPUB and HTML

    @MainActor
    private static func verifyEPUB(_ folder: URL, root: URL, engine: DesktopExport, defaults: UserDefaults) async throws {
        let file = root.appendingPathComponent("Book.epub")
        let export = Process()
        export.executableURL = URL(fileURLWithPath: CommandLine.arguments[1])
        export.arguments = ["build", folder.path, "--format", "epub", "--output", file.path, "--quiet", "--no-plugins"]
        try export.run()
        export.waitUntilExit()
        let book = try await EPUBBook.open(file, executable: export.executableURL!)
        guard let first = book.chapters.firstIndex(where: { $0.title.contains("First") }) else { throw Failure("No first chapter") }
        let stub = Stub(), translation = ReaderTranslation(cache: TranslationCache(folder: root.appendingPathComponent("epub")), defaults: defaults)
        stand(stub, in: translation)
        let actions = EPUBReaderActions(), world = WKContentWorld.world(name: "mdpress-epub-navigation")
        actions.prepareContents(for: book, position: EPUBPosition(path: book.chapters[first].path, fraction: 0))
        let window = mount(EPUBReader(book: book, actions: actions), translation, defaults)
        defer {
            unmount(window)
            UserDefaults.standard.removeObject(forKey: "epubReadingPosition." + book.identity)
        }
        let view = try await loadedView { Self.webView(in: window.contentView!) }
        try await wait("the EPUB page to translate") { translation.hasPage }
        let words = try await javascript(view, "return document.body.textContent", world) as? String
        translation.setMode(.bilingual)
        try await finish(translation, view, world)
        try require(try await javascript(view, "return document.body.textContent", world) as? String == words, "The EPUB's own text is as it was")
        let heading = try await javascript(view, "return document.querySelector('h1').shadowRoot?.querySelector('.translation')?.textContent ?? document.body.innerHTML.slice(0, 600)", world) as? String
        try require(heading == "译：Chapter 1 First", "An EPUB heading is translated: \(heading ?? "")")
        _ = try await javascript(view, "document.scrollingElement.scrollTop = 1e6; return null;", world)
        try await wait("the next EPUB chapter") { stub.asked.contains { $0.contains("Paragraph 50 of the second") } }
        try await Task.sleep(for: .milliseconds(400))
        let ready = stub.asked.count
        actions.nextChapter()
        try await wait("the second EPUB chapter, translated") {
            (try? await javascript(view, "return document.querySelector('h1')?.shadowRoot?.querySelector('.translation')?.textContent", world)) as? String
                == "译：Chapter 2 Second"
        }
        try await finish(translation, view, world)
        try require(stub.asked.count == ready, "The EPUB chapter was ready: \(stub.asked[ready...])")
    }

    @MainActor
    private static func verifyHTML(root: URL, defaults: UserDefaults) async throws {
        let folder = root.appendingPathComponent("page", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let page = folder.appendingPathComponent("page.html")
        try """
            <!doctype html><html><head><title>Page</title><meta charset="utf-8"></head><body><h1>A page</h1>
            <div>Loose words <b>in a box</b><p>and a paragraph.</p>then more loose words</div><p><a href="#x">All of it a link</a></p>
            <p>One verse<br>and its second line<br><br>Another verse</p><p translate="no">Leave me be</p><p>v1.2.3</p><p>https://example.com/a</p><button>Press this</button></body></html>
            """.write(to: page, atomically: true, encoding: .utf8)
        guard let document = LocalHTMLDocument(page: page) else { throw Failure("No HTML document") }
        let stub = Stub(), translation = ReaderTranslation(cache: TranslationCache(folder: root.appendingPathComponent("html")), defaults: defaults)
        stand(stub, in: translation)
        let window = mount(StandaloneReaderView(document: .html(document), actions: StandaloneReaderActions()), translation, defaults)
        defer { unmount(window) }
        let view = try await loadedView { Self.webView(in: window.contentView!) }
        let world = WKContentWorld.world(name: "mdpress-local-html-position")
        try await wait("the web page to translate") { translation.hasPage }
        let markup = try await javascript(view, "return document.body.innerHTML", world) as? String
        translation.setMode(.translated)
        try await finish(translation, view, world)
        try require(Set(stub.asked) == ["A page", "Loose words ⟦e1⟧in a box⟦/e1⟧", "and a paragraph.", "then more loose words", "All of it a link",
                                              "One verse⟦x1=line break⟧and its second line", "Another verse"],
                    "The passages of a web page: \(stub.asked)")
        try require(try await javascript(view, """
            const link = document.querySelector('p:has(a)').shadowRoot.querySelector('.translation a');
            link.click();
            return link.textContent + location.hash;
            """, world) as? String == "译：All of it a link#x", "A translated link works")

        // Another engine translates the page anew, and what is cleared is gone.
        let once = stub.asked.count
        translation.setChoice(.system)
        try await finish(translation, view, world)
        try require(stub.asked.count == once * 2, "The other engine did all of it: \(stub.asked.count) of \(once * 2)")
        translation.clear()
        translation.setMode(.translated)
        try await finish(translation, view, world)
        try require(stub.asked.count == once * 3, "Cleared translations are made again: \(stub.asked.count) of \(once * 3)")
        defaults.removeObject(forKey: ReaderTranslation.Choice.preference)
        translation.setMode(.original)
        try await wait("the web page as it was") { (try? await javascript(view, "return document.body.innerHTML", world)) as? String == markup }
    }

    // MARK: - PDF

    /// A page of a PDF is translated where it stands, and the next one after it.
    @MainActor
    private static func verifyPDF(root: URL, defaults: UserDefaults) async throws {
        let file = root.appendingPathComponent("paper.pdf")
        try writePDF(to: file)
        let folder = root.appendingPathComponent("pdf"), stub = Stub()
        let translation = ReaderTranslation(cache: TranslationCache(folder: folder), defaults: defaults)
        stand(stub, in: translation)
        let window = mount(StandaloneReaderView(document: .pdf(file), actions: StandaloneReaderActions()), translation, defaults)
        defer { unmount(window) }
        try await wait("the PDF to translate") { translation.hasPage }
        guard let view = pdfView(in: window.contentView!), let document = view.document else { throw Failure("No PDF on screen") }
        func drawings(_ page: Int) -> Int { (document.page(at: page) as? TranslatedPDFPage)?.drawings.count ?? -1 }
        func picture(_ page: Int) -> Data? {
            let context = CGContext(data: nil, width: 612, height: 792, bitsPerComponent: 8, bytesPerRow: 0, space: CGColorSpaceCreateDeviceRGB(),
                                    bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue)!
            document.page(at: page)?.draw(with: .cropBox, to: context)
            return context.makeImage()?.dataProvider?.data as Data?
        }
        let original = picture(0)

        let draws = countDraws(), scale = view.scaleFactor
        func place() -> CGFloat { view.documentView?.visibleRect.minY ?? .nan }
        let before = place()
        let preferred = defaults.string(forKey: "readerTranslationMode")
        translation.toggle()
        try require(translation.mode == .translated && translation.modes == [.original, .translated], "A PDF has no bilingual view")
        try require(defaults.string(forKey: "readerTranslationMode") == preferred, "It says nothing about other books")
        try await wait("this page and the next") { drawings(0) == 10 && drawings(1) == 2 && translation.status == .idle }
        try await Task.sleep(for: .milliseconds(200))
        let first = "The first paragraph is set over a few lines, so that its words have to be put together again before anyone can translate them well."
        try require(stub.asked == ["Page 1 of the paper", first, "• An item of a list that goes on to a second line, where it stands in as far as the words above it do.",
                                   "Name", "Kind", "Meaning", "cover", "file", "a picture that is shown first",
                                   "The ⟦e1⟧last words⟦/e1⟧ of page 1 come after ⟦e2⟧the table.⟦/e2⟧", "Page 2 of the paper"],
                    "Whole paragraphs and cells, once each, without the formula and the code: \(stub.asked)")
        let looks = CTFrameGetLines((document.page(at: 0) as! TranslatedPDFPage).drawings.last!.text) as! [CTLine]
        let runs = (CTLineGetGlyphRuns(looks[0]) as! [CTRun]).map { CTRunGetAttributes($0) as! [NSAttributedString.Key: Any] }
        try require(runs.contains { ($0[.font] as! NSFont).fontDescriptor.symbolicTraits.contains(.bold) }
                        && runs.contains { ($0[.init(kCTForegroundColorAttributeName as String)] as! CGColor).components == [1, 0, 0, 1] },
                    "Bold and coloured words stay so: \(runs)")
        try require(drawings(2) == 0, "The page after the next one waits")
        try require(picture(0) != original, "The page shows it")

        try require(abs(place() - before) * scale < 0.5 && abs(view.scaleFactor - scale) < 1e-6 && view.autoScales,
                    "The page keeps still: \(before) to \(place()), \(scale) to \(view.scaleFactor), fits \(view.autoScales)")

        // Going back is at once, and so is coming again.
        let asked = stub.asked.count, drawn = draws()
        translation.toggle()
        try require(drawings(0) == 0, "No translation is left")
        try await wait("the screen to follow", for: .seconds(2)) {
            // The window is offscreen. Flush only existing invalidations:
            // macOS can defer them until an obscured window becomes visible.
            window.displayIfNeeded()
            return draws() > drawn
        }
        try require(picture(0) == original, "The page as it was")
        translation.toggle()
        try await wait("the translation again") { drawings(0) == 10 && drawings(1) == 2 }
        try require(stub.asked.count == asked, "Nothing is asked for twice")

        view.go(to: document.page(at: 2)!)
        try await wait("the last page") { drawings(2) == 2 && translation.status == .idle && stub.asked.count > asked }
        try require(stub.asked.count == asked + 2, "The page that was turned to: \(stub.asked[asked...])")

        // Another window opens at the same place and finds it done, and none changes anything as it closes.
        let next = Stub(), later = ReaderTranslation(cache: TranslationCache(folder: folder), defaults: defaults)
        stand(next, in: later)
        translation.hide(view)
        let reopened = StandaloneReaderActions()
        let again = mount(StandaloneReaderView(document: .pdf(file), actions: reopened), later, defaults)
        defer { unmount(again) }
        try await wait("the kept translation") {
            (pdfView(in: again.contentView!)?.document?.page(at: 2) as? TranslatedPDFPage)?.drawings.count == 2
        }
        try require(next.asked.isEmpty, "Kept translations are not asked for: \(next.asked)")
        guard let search = reopened.pdfSearch(in: .pdf(file)) else { throw Failure("No PDF search") }
        search.open()
        search.setTranslation(true)
        search.search(for: "译：The first paragraph")
        try await wait("the same quotation on both pages") { !search.isSearching }
        try require(search.count == 2, "Repeated paragraphs retain both page numbers: \(search.count)")
        search.search(for: "译：Page")
        try await wait("the saved page translations, including pages not on screen") { !search.isSearching }
        try require(search.inTranslation && search.count == 3 && search.selection?.start == 1,
                    "Three translated page headings: \(search.count)")
        search.move(by: 1)
        guard let hit = search.selection else { throw Failure("Missing translated match") }
        let quote = hit.excerpt(title: file.lastPathComponent, file: "papers/paper.pdf")
        try require(hit.start == 2 && quote.original == "Page 2 of the paper" && quote.translation == "译：Page 2 of the paper",
                    "Each translation returns to the right page and original")
        let text = quote.markdown(translated: true, in: "notes/draft.md") ?? ""
        try require(text.contains("译：Page 2") && text.contains("paper.pdf#page=2"), "Copy from the right page")
        search.setTranslation(false)
        search.search(for: "Page 2 of the paper")
        try await wait("original and translated paragraph for a PDF selection") {
            !search.isSearching && search.selection?.translation == "译：Page 2 of the paper"
        }
        try require(search.count == 1 && search.selection?.start == 2 && next.asked.isEmpty,
                    "Original find returned \(search.count) results on page \(search.selection?.start ?? -1), retried \(next.asked)")
        search.close()
        try require(!search.inTranslation && search.selection == nil, "No stale quote after closing search")
        var changes = 0
        let watch = later.objectWillChange.sink { changes += 1 }
        later.hide(pdfView(in: again.contentView!)!)
        try require(changes == 0, "Nothing changes while a window closes: \(changes)")
        watch.cancel()
        try await verifyChangingTranslations(search, in: pdfView(in: again.contentView!)!)

        // A window that closes in the middle takes its PDF with it.
        let slow = Stub(), last = ReaderTranslation(cache: TranslationCache(folder: root.appendingPathComponent("slow")), defaults: defaults)
        slow.delay = .milliseconds(150)
        stand(slow, in: last)
        weak var gone: PDFView?
        try await {
            let brief = mount(StandaloneReaderView(document: .pdf(file), actions: StandaloneReaderActions()), last, defaults)
            try await wait("a translation under way") { !slow.asked.isEmpty }
            gone = pdfView(in: brief.contentView!)
            unmount(brief)
        }()
        try await Task.sleep(for: .milliseconds(600))
        try require(!last.hasPage, "The closed window has no page")
        // macOS can keep the view for 40 seconds when another app takes the focus.
        try await wait("the closed PDF to be let go", for: .seconds(60)) { gone == nil }
    }

    /// Replay the PDF messages for a newly translated passage, an updated
    /// translation and Translate Again, without waiting on an external service.
    @MainActor
    private static func verifyChangingTranslations(_ search: FolderPDFSearch, in view: PDFView) async throws {
        guard let first = view.document?.page(at: 0) else { throw Failure("Missing page") }
        view.go(to: first)
        let page = PDFTranslationPage(view)
        search.observe(page)
        defer { search.close(); page.send("stop()", [:]) }
        func start(_ pairs: [String: String]) {
            page.send("start(settings)", ["settings": ["language": "zh-Hans", "engine": "stub", "known": pairs] as [String: Any]])
        }
        start(["Kind": "hit B"])
        search.open()
        search.setTranslation(true)
        search.search(for: "hit")
        try await wait("a translated cell") { search.count == 1 && search.selection?.translation == "hit B" }
        page.send("learn(pairs)", ["pairs": ["Name": "hit A"]])
        try await wait("new earlier match, same position") { search.count == 2 && search.current == 2 }
        try require(search.selection?.text == "Kind", "An additional result must not move the reader")
        page.send("learn(pairs)", ["pairs": ["Kind": "hit C"]])
        try require(search.selection == nil && search.count == 0, "Replaced text cannot still be quoted")
        try await wait("updated quote in place") { search.current == 2 && search.selection?.translation == "hit C" }
        page.send("forget()", [:])
        try require(search.selection == nil && search.count == 0, "Translate Again invalidates the old selection")
        start(["Kind": "updated", "Name": "hit D"])
        try await wait("the revised result count") { !search.isSearching && search.count == 1 }
        try require(search.current == 0 && search.selection == nil, "Do not jump when the old match disappeared")
        search.move(by: 1)
        try require(search.selection?.translation == "hit D", "Only the current translation can be copied")
    }

    /// How often PDFKit has drawn a page.
    private static func countDraws() -> () -> Int {
        let count = OSAllocatedUnfairLock(initialState: 0)
        let selector = #selector(PDFPage.draw(with:to:)), method = class_getInstanceMethod(TranslatedPDFPage.self, selector)!
        typealias Draw = @convention(c) (PDFPage, Selector, PDFDisplayBox, CGContext) -> Void
        let draw = unsafeBitCast(method_getImplementation(method), to: Draw.self)
        let counted: @convention(block) (PDFPage, PDFDisplayBox, CGContext) -> Void = { page, box, context in
            count.withLock { $0 += 1 }
            draw(page, selector, box, context)
        }
        method_setImplementation(method, imp_implementationWithBlock(counted))
        return { count.withLock { $0 } }
    }

    @MainActor
    private static func pdfView(in view: NSView) -> PDFView? {
        (view as? PDFView) ?? view.subviews.lazy.compactMap { pdfView(in: $0) }.first
    }

    @MainActor
    private static func writePDF(to file: URL) throws {
        var box = CGRect(x: 0, y: 0, width: 612, height: 792)
        guard let context = CGContext(file as CFURL, mediaBox: &box, nil) else { throw Failure("No PDF to write") }
        func put(_ text: String, _ x: CGFloat, _ y: CGFloat, size: CGFloat = 12, font: String = "Times-Roman", bold: String = "", red: String = "") {
            let string = NSMutableAttributedString(string: text, attributes: [.font: NSFont(name: font, size: size)!, .foregroundColor: NSColor.black])
            string.addAttribute(.font, value: NSFont(name: "Times-Bold", size: size)!, range: (text as NSString).range(of: bold))
            string.addAttribute(.foregroundColor, value: NSColor(srgbRed: 1, green: 0, blue: 0, alpha: 1), range: (text as NSString).range(of: red))
            context.textPosition = CGPoint(x: x, y: y)
            CTLineDraw(CTLineCreateWithAttributedString(string), context)
        }
        for page in 1...3 {
            context.beginPDFPage(nil)
            put("Page \(page) of the paper", 72, 700, size: 20, font: "Times-Bold")
            if page == 3 {
                put("Nothing on this page was on another.", 72, 660)
            } else {
                put("The first paragraph is set over a few lines, so that its words have to be put to-", 72, 660)
                put("gether again before anyone can translate them well.", 72, 645)
            }
            if page == 1 {
                put("•", 72, 615)
                put("An item of a list that goes on to a second line, where it stands in as far", 90, 615)
                put("as the words above it do.", 90, 600)
                for (row, words) in [["Name", "Kind", "Meaning"], ["cover", "file", "a picture that"], ["", "", "is shown first"]].enumerated() {
                    for (column, word) in words.enumerated() { put(word, 72 + CGFloat(column) * 160, 560 - CGFloat(row) * 14) }
                }
                put("The sum ∑ x is ≥ 0 for every page of it.", 72, 500)
                put("let words = page.translated()", 72, 460, size: 10, font: "Menlo-Regular")
                put("print(words)", 72, 447, size: 10, font: "Menlo-Regular")
                put("The last words of page 1 come after the table.", 72, 400, bold: "last words", red: "the table")
            }
            context.endPDFPage()
        }
        context.closePDF()
    }

    // MARK: - Helpers

    @MainActor
    private static func editorScript() throws -> WKUserScript {
        let bundle = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("desktop/macos/live-preview/editor.bundle.js")
        guard let script = ReaderInlineEditBridge.editorScript(at: bundle) else { throw Failure("Missing Live Preview bundle") }
        return script
    }

    @MainActor
    private static func stand(_ stub: Stub, in translation: ReaderTranslation) {
        translation.configured = {
            // An explicit provider and model take nothing from this Mac's settings.
            try AIConfiguration.configured(providerOverride: .anthropic, modelOverride: "stub", defaults: UserDefaults())
        }
        translation.confirm = { _, _ in true }
        translation.makeEngine = { _, _ in stub }
    }

    @MainActor
    private static func finish(_ translation: ReaderTranslation, _ view: WKWebView, _ world: WKContentWorld, line: Int = #line) async throws {
        var last: [String: Any] = [:]
        defer { if translation.status != .idle { print("Line \(line): \(translation.status) \(last)") } }
        try await wait("the translation at line \(line)") {
            guard let counts = try? await javascript(view, "return window.__mdpressTranslation?.count()", world) as? [String: Any] else { return false }
            last = counts
            return counts["open"] as? Int == 0 && counts["total"] as? Int ?? 0 > 0 && translation.status == .idle
        }
    }

    @MainActor
    private static func go(_ actions: ReaderActions, _ chapter: String, offset: Double = 0) async -> Bool {
        await withCheckedContinuation { done in actions.navigate(to: ReadingPosition(chapter: chapter, anchor: nil, offset: offset)) { done.resume(returning: $0) } }
    }

    @MainActor
    private static func mount(_ reader: some View, _ translation: ReaderTranslation, _ defaults: UserDefaults, width: Double = 780) -> NSWindow {
        let host = NSHostingView(rootView: reader.modifier(ReaderTranslationLayer(translation: translation)).defaultAppStorage(defaults))
        let window = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: width, height: 580),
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
    private static func webView(in view: NSView) -> WKWebView? {
        (view as? WKWebView) ?? view.subviews.lazy.compactMap { webView(in: $0) }.first
    }

    @MainActor
    private static func loadedView(_ find: @MainActor () -> WKWebView?) async throws -> WKWebView {
        try await wait("the reader", for: .seconds(20)) { find().map { !$0.isLoading && $0.url != nil } == true }
        return find()!
    }

    @MainActor
    private static func javascript(_ view: WKWebView, _ script: String, _ world: WKContentWorld) async throws -> Any? {
        try await view.callAsyncJavaScript(script, arguments: [:], in: nil, contentWorld: world)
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
