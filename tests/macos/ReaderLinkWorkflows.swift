import AppKit
import SwiftUI
import WebKit

@main
@MainActor
struct ReaderLinkWorkflows {
    static func main() {
        let application = NSApplication.shared
        application.setActivationPolicy(.prohibited)
        Task {
            do {
                try await verify()
                Foundation.exit(EXIT_SUCCESS)
            } catch {
                print(error)
                Foundation.exit(EXIT_FAILURE)
            }
        }
        application.run()
        fatalError("AppKit stopped before reader link verification finished")
    }

    private static func verify() async throws {
        let files = FileManager.default
        let root = try DesktopExport.scratchFolder()
        defer { try? files.removeItem(at: root) }
        let book = root.appendingPathComponent("Book", isDirectory: true)
        try files.createDirectory(at: book, withIntermediateDirectories: false)
        let chapter = book.appendingPathComponent("chapter.md")
        let intervening = (1...12).map { "Intervening paragraph \($0)." }.joined(separator: "\n\n")
        let original = """
        # First Chapter

        First [same label](#same-section) and second [same label](other.md#other-section).

        [Within chapter](#same-section) · [Next chapter](other.md#other-section) · [External reference](https://example.com/study).

        A footnote stays a hyperlink.[^note]

        \(intervening)

        ## Same Section {#same-section}

        This is the target in the current chapter.

        [^note]: The footnote content.
        """
        let fixture = [
            "book.yaml": "book:\n  title: Reader Links\n  language: en\n",
            "SUMMARY.md": "# Summary\n\n* [First Chapter](chapter.md)\n* [Second Chapter](other.md)\n",
            "chapter.md": original,
            "other.md": "# Second Chapter\n\n## Other Section {#other-section}\n\nThis is a different chapter.\n",
        ]
        for (name, text) in fixture {
            try text.write(to: book.appendingPathComponent(name), atomically: true, encoding: .utf8)
        }

        let engine = DesktopExport(executable: URL(fileURLWithPath: CommandLine.arguments[1]))
        let site = try await engine.makePreview(book: book)
        defer { try? files.removeItem(at: site.deletingLastPathComponent()) }
        let snapshot = try FolderProjectSnapshot.scan(in: book)
        try await verifyComposingOverSelection(site: site, book: book, snapshot: snapshot, root: root)
        let edits = ReaderInlineEditSession(root: book, snapshot: snapshot, autosaveEnabled: false,
                                           storage: root.appendingPathComponent("drafts")) { _, _ in }
        let actions = ReaderActions()
        var external: [URL] = []
        let firstChapter = ReadingPosition(chapter: "chapter.html")
        let reader = LocalBookReader(directory: site, actions: actions, position: firstChapter, inlineEdits: edits,
                                     chapterForLink: { path, source in
                                         snapshot.resolveLink(path, from: source)?.relativePath == "other.md" ? "other.html" : nil
                                     }, openExternalLink: { external.append($0) })
        let window = mount(reader)
        defer { unmount(window) }
        let view = try await loadedView(actions)
        let script = try editorScript()
        view.configuration.userContentController.addUserScript(script)
        _ = try await javascript(view, script.source + "\nreturn typeof window.__mdpressCreatePassageEditor;")

        for label in ["Within chapter", "External reference"] {
            try await click(view, in: window, selector: "#main-content p a", label: label)
            try await wait("an editor for \(label)") {
                (try? await javascript(view, "return !!document.querySelector('.cm-content');")) as? Bool == true
            }
            try require(actions.hasInlineEdit && view.url?.lastPathComponent == firstChapter.chapter
                        && view.url?.fragment == nil && external.isEmpty, "A plain click edits \(label) without following it")
            try require(await actions.finishInlineEditing(), "Close the unchanged edit")
            try await wait("the original linked paragraph") {
                (try? await javascript(view, "return !document.querySelector('.cm-content');")) as? Bool == true
            }
        }

        // While an editor has focus, WebKit can deliver a quick tap's release before its press.
        try await click(view, in: window, selector: "#main-content p a", label: "Within chapter")
        try await wait("an editor to tap away from") {
            (try? await javascript(view, "return !!document.querySelector('.cm-content');")) as? Bool == true
        }
        try await click(view, in: window, selector: "#main-content p a", label: "same label", releaseFirst: true)
        try await wait("the tapped link's editor after a release that arrived first") {
            (try? await javascript(view,
                "return document.querySelector('.cm-content')?.textContent.startsWith('First') === true;")) as? Bool == true
        }
        try require(actions.hasInlineEdit && view.url?.fragment == nil, "A tap edits another link without following it")
        try require(await actions.finishInlineEditing(), "Close the unchanged edit")
        try await wait("the page after the tapped edit") {
            (try? await javascript(view, "return !document.querySelector('.cm-content');")) as? Bool == true
        }

        try await click(view, in: window, selector: "#main-content p a", label: "same label", occurrence: 1)
        try await wait("inline editing at the second matching link") {
            guard actions.hasInlineEdit else { return false }
            return (try? await javascript(view,
                "return document.querySelector('.cm-content')?.textContent.includes('other.md#other-section');")) as? Bool == true
        }
        try require(view.url?.lastPathComponent == firstChapter.chapter && view.url?.fragment == nil,
                    "A plain click edits the link in the current chapter")
        _ = try await javascript(view, #"document.execCommand("insertText", false, "新"); return null;"#)
        var draft: String?
        try await wait("typing the change into the link label") {
            draft = (try? await javascript(view, "return window.__mdpressInlineSnapshot()?.value;")) as? String
            return draft?.contains("新") == true
        }
        try require(draft?.contains("[same label](#same-section)") == true
                    && draft?.range(of: #"\[[^\]]*新[^\]]*\]\(other\.md#other-section\)"#, options: .regularExpression) != nil,
                    "Typing after the click must change the second link label, got \(draft ?? "no draft")")
        try require(try String(contentsOf: chapter, encoding: .utf8) == original, "Autosave is disabled")

        let editingLink = ".cm-content [data-link-target='other.md#other-section']"
        try await respondToDraft(.alertThirdButtonReturn) {
            try await click(view, in: window, selector: editingLink, modifiers: .command)
        }
        try require(actions.hasInlineEdit && view.url?.fragment == nil, "Cancel keeps the draft and the current page")
        let retained = try await javascript(view, "return window.__mdpressInlineSnapshot()?.value;") as? String
        try require(retained == draft && (try String(contentsOf: chapter, encoding: .utf8)) == original,
                    "Cancel keeps the complete edit in the inline editor")

        try await respondToDraft(.alertFirstButtonReturn) {
            try await click(view, in: window, selector: editingLink, modifiers: .command)
        }
        try await wait("the edited link's chapter and fragment") {
            !view.isLoading && view.url?.lastPathComponent == "other.html" && view.url?.fragment == "other-section"
        }
        let saved = try String(contentsOf: chapter, encoding: .utf8)
        try require(!actions.hasInlineEdit && draft.map(saved.contains) == true,
                    "Save writes the latest Markdown before following the active link")

        try await reopen(firstChapter, using: actions)
        try await click(view, in: window, selector: "#main-content p a", label: "Within chapter", modifiers: .command)
        try await wait("a visible same-chapter anchor") {
            guard view.url?.fragment == "same-section" else { return false }
            return (try? await javascript(view, """
                const target = document.querySelector('#same-section').getBoundingClientRect();
                return window.scrollY > 100 && target.bottom > 0 && target.top < window.innerHeight;
                """)) as? Bool == true
        }
        try require(!actions.hasInlineEdit && view.url?.lastPathComponent == firstChapter.chapter,
                    "Command-click follows the same-chapter anchor")
        try await click(view, in: window, selector: "#main-content p a", label: "Next chapter", modifiers: .command)
        try await wait("a rendered link to another chapter") {
            !view.isLoading && view.url?.lastPathComponent == "other.html" && view.url?.fragment == "other-section"
        }
        try require(!actions.hasInlineEdit, "Command-click follows the rendered cross-chapter link")

        try await reopen(firstChapter, using: actions)
        try await click(view, in: window, selector: "#main-content p a", label: "External reference", modifiers: .command)
        try await wait("delivery to the external link opener") { external.count == 1 }
        try require(external[0].absoluteString == "https://example.com/study" && !actions.hasInlineEdit
                    && view.url?.lastPathComponent == firstChapter.chapter, "External links open outside the book")
        try await click(view, in: window, selector: "#main-content .footnote-ref")
        try await wait("the generated footnote link") { view.url?.fragment?.hasPrefix("fn:") == true }
        try require(!actions.hasInlineEdit, "The generated footnote reference remains navigation")
        try await click(view, in: window, selector: "#main-content .footnote-backref", releaseFirst: true)
        try await wait("the footnote's return link after a release that arrived first") {
            view.url?.fragment?.hasPrefix("fnref:") == true
        }

        try await click(view, in: window, selector: "#main-content p a", label: "External reference")
        try await wait("the external link's inline editor") {
            (try? await javascript(view, "return !!document.querySelector('.cm-content');")) as? Bool == true
        }
        _ = try await javascript(view, #"document.execCommand("insertText", false, "稿"); return null;"#)
        try await wait("typing the unsaved change into the external link") {
            (try? await javascript(view, "return window.__mdpressInlineSnapshot()?.value.includes('稿');")) as? Bool == true
        }
        try await respondToDraft(.alertSecondButtonReturn) {
            try await click(view, in: window, selector: ".cm-content [data-link-target='https://example.com/study']",
                            modifiers: .command)
        }
        try await wait("the external link after keeping a draft") { external.count == 2 }
        let recovery = MarkdownDraftRecovery(root: book, storage: root.appendingPathComponent("drafts"))
        try require(!actions.hasInlineEdit && external[1] == external[0]
                    && recovery.load("chapter.md")?.liveText.contains("稿") == true
                    && (try String(contentsOf: chapter, encoding: .utf8)) == saved,
                    "Keep Draft retains the unsaved text for recovery before opening the external link")

        let reading = ReaderActions()
        let readOnly = mount(LocalBookReader(directory: site, actions: reading, position: firstChapter))
        defer { unmount(readOnly) }
        let readOnlyView = try await loadedView(reading, "the read-only book reader")
        try await click(readOnlyView, in: readOnly, selector: "#main-content p a", label: "Within chapter")
        try await wait("a plain click in a read-only book") { readOnlyView.url?.fragment == "same-section" }
        try require(!reading.hasInlineEdit && !NSApplication.shared.isActive, "Read-only links follow without opening the editor")
        print("Reader link workflows passed")
    }

    /// A word typed over a selection with an input method is composed from its
    /// first key, also when the second comes before the passage has opened,
    /// or while the page still handles the first.
    private static func verifyComposingOverSelection(site: URL, book: URL, snapshot: FolderProjectSnapshot, root: URL) async throws {
        guard StandInInputMethod.install() else { return print("No input method hook on this macOS: composing not checked") }
        defer { StandInInputMethod.uninstall() }
        for pause in [nil, 0, 5, 40] as [Int?] {
            let edits = ReaderInlineEditSession(root: book, snapshot: snapshot, autosaveEnabled: false,
                                               storage: root.appendingPathComponent("composing-\(pause ?? -1)")) { _, _ in }
            let actions = ReaderActions()
            let window = mount(LocalBookReader(directory: site, actions: actions, position: ReadingPosition(chapter: "chapter.html"),
                                               inlineEdits: edits))
            defer { unmount(window) }
            let view = try await loadedView(actions)
            _ = try await javascript(view, try editorScript().source + "\nreturn null;")
            let selected = try await javascript(view, """
                const paragraph = [...document.querySelectorAll("#main-content p")].find(p => p.textContent === "Intervening paragraph 2.");
                const range = document.createRange();
                range.setStart(paragraph.firstChild, 12);
                range.setEnd(paragraph.firstChild, 21);
                getSelection().removeAllRanges();
                getSelection().addRange(range);
                window.__composed = [];
                addEventListener("compositionupdate", event => window.__composed.push(event.data), true);
                return getSelection().toString();
                """) as? String
            try require(selected == "paragraph", "Select a word in the page, got \(selected ?? "nothing")")
            window.makeFirstResponder(view)
            StandInInputMethod.typed = ""
            window.sendEvent(try key("n", 45, in: window))
            if let pause {
                if pause > 0 { try await Task.sleep(for: .milliseconds(pause)) }
                window.sendEvent(try key("i", 34, in: window))
            }
            let word = pause == nil ? "n" : "ni"
            do {
                try await wait("the input method to compose \(word)", for: .seconds(10)) {
                    (try? await javascript(view, "return window.__composed.at(-1);")) as? String == word
                }
            } catch {
                let page = try? await javascript(view, "return JSON.stringify([window.__composed, document.querySelector('.cm-content')?.textContent, document.activeElement.className]);")
                throw Failure("\(error), \(pause ?? -1) ms after n: typed \(StandInInputMethod.typed), page \(page ?? "gone")")
            }
            let text = try await javascript(view, "return document.querySelector('.cm-content')?.textContent;") as? String
            try require(StandInInputMethod.typed == word && text == "Intervening \(word) 2.",
                        "Every key reaches the input method, in order: \(StandInInputMethod.typed), \(text ?? "no editor")")
        }
        try await verifyKeysWithoutSelection(site: site)
    }

    /// Keys typed with nothing selected all reach the page, once and in order.
    private static func verifyKeysWithoutSelection(site: URL) async throws {
        let actions = ReaderActions()
        let window = mount(LocalBookReader(directory: site, actions: actions, position: ReadingPosition(chapter: "chapter.html")))
        defer { unmount(window) }
        let view = try await loadedView(actions)
        _ = try await javascript(view, """
            window.__pressed = "";
            addEventListener("keydown", event => { window.__pressed += event.key; }, true);
            """)
        window.makeFirstResponder(view)
        for (letter, code) in [("n", 45), ("i", 34), ("h", 4), ("a", 0), ("o", 31)] as [(String, UInt16)] {
            window.sendEvent(try key(letter, code, in: window))
        }
        try await wait("every key to reach the page") {
            ((try? await javascript(view, "return window.__pressed;")) as? String ?? "").count >= 5
        }
        try await Task.sleep(for: .milliseconds(100))
        let pressed = try await javascript(view, "return window.__pressed;") as? String
        try require(pressed == "nihao", "Keys typed while reading arrive once and in order: \(pressed ?? "none")")
    }

    private static func key(_ letter: String, _ code: UInt16, in window: NSWindow) throws -> NSEvent {
        guard let event = NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: [],
                                           timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: window.windowNumber,
                                           context: nil, characters: letter, charactersIgnoringModifiers: letter,
                                           isARepeat: false, keyCode: code) else { throw Failure("Could not create a key press") }
        return event
    }

    private static func editorScript() throws -> WKUserScript {
        let bundle = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("desktop/macos/live-preview/editor.bundle.js")
        guard let script = ReaderInlineEditBridge.editorScript(at: bundle) else { throw Failure("Missing Live Preview bundle") }
        return script
    }

    private static func mount(_ reader: LocalBookReader) -> NSWindow {
        let host = NSHostingView(rootView: reader)
        let window = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: 780, height: 580),
                              styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        window.orderBack(nil)
        return window
    }

    private static func unmount(_ window: NSWindow) {
        window.orderOut(nil)
        window.contentView = nil
        window.close()
    }

    private static func loadedView(_ actions: ReaderActions, _ label: String = "the book reader") async throws -> WKWebView {
        // A first page can take a while to load on a busy machine.
        try await wait(label, for: .seconds(20)) {
            guard let view = actions.webView, !view.isLoading else { return false }
            return (try? await javascript(view, "return !!window.__mdpressCapturePosition?.();")) as? Bool == true
        }
        guard let view = actions.webView else { throw Failure("Missing book reader") }
        return view
    }

    private static func reopen(_ position: ReadingPosition, using actions: ReaderActions) async throws {
        let didOpen = await withCheckedContinuation { continuation in
            actions.navigate(to: position) { continuation.resume(returning: $0) }
        }
        try require(didOpen, "Reopen the first chapter")
    }

    private static func click(_ view: WKWebView, in window: NSWindow, selector: String, label: String? = nil,
                              occurrence: Int = 0, modifiers: NSEvent.ModifierFlags = [],
                              releaseFirst: Bool = false) async throws {
        let points = try await javascript(view, """
            const matches = [...document.querySelectorAll(selector)].filter(el => !label || el.textContent === label);
            const link = matches[occurrence];
            if (!link) return null;
            link.scrollIntoView({block: "center", behavior: "instant"});
            const text = document.createTreeWalker(link, NodeFilter.SHOW_TEXT).nextNode();
            if (!text?.length) return null;
            const range = document.createRange();
            range.setStart(text, Math.min(1, text.length - 1));
            range.setEnd(text, Math.min(2, text.length));
            const r = range.getBoundingClientRect();
            return [r.x + r.width / 2, r.y + r.height / 2];
            """, arguments: ["selector": selector, "label": label as Any? ?? NSNull(), "occurrence": occurrence]) as? [Double]
        guard let points, points.count == 2 else { throw Failure("Could not find clickable \(label ?? selector)") }
        let position = NSPoint(x: points[0], y: view.isFlipped ? points[1] : view.bounds.height - points[1])
        let point = view.convert(position, to: nil)
        let events: [NSEvent.EventType] = releaseFirst ? [.leftMouseUp, .leftMouseDown] : [.leftMouseDown, .leftMouseUp]
        for type in events {
            guard let event = NSEvent.mouseEvent(with: type, location: point, modifierFlags: modifiers,
                                                 timestamp: type == .leftMouseDown ? 1 : 1.001, windowNumber: window.windowNumber, context: nil,
                                                 eventNumber: 0, clickCount: 1, pressure: type == .leftMouseDown ? 1 : 0) else {
                throw Failure("Could not create a link click")
            }
            window.sendEvent(event)
        }
    }

    private static func respondToDraft(_ response: NSApplication.ModalResponse,
                                       when action: () async throws -> Void) async throws {
        var responded = false
        let timer = Timer(timeInterval: 0.01, repeats: true) { _ in
            MainActor.assumeIsolated {
                guard let modal = NSApplication.shared.modalWindow else { return }
                modal.setFrameOrigin(NSPoint(x: -4000, y: -4000))
                responded = true
                NSApplication.shared.stopModal(withCode: response)
            }
        }
        RunLoop.main.add(timer, forMode: .modalPanel)
        defer { timer.invalidate() }
        try await action()
        try await wait("the unsaved draft prompt") { responded }
    }

    private static func javascript(_ view: WKWebView, _ script: String, arguments: [String: Any] = [:]) async throws -> Any? {
        try await view.callAsyncJavaScript(script, arguments: arguments, in: nil, contentWorld: ReaderPositionBridge.world)
    }

    private static func wait(_ label: String, for limit: Duration = .seconds(5),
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

/// Stands in for an input method such as Pinyin, which a test can't select:
/// letters become marked text instead of being inserted.
private enum StandInInputMethod {
    static var typed = ""

    static func install() -> Bool { exchange() }
    static func uninstall() { _ = exchange() }

    private static func exchange() -> Bool {
        let name = NSSelectorFromString("handleEventByInputMethod:completionHandler:")
        guard let system = class_getInstanceMethod(NSTextInputContext.self, name),
              let standIn = class_getInstanceMethod(NSTextInputContext.self, #selector(NSTextInputContext.composeForTest(_:completionHandler:)))
        else { return false }
        method_exchangeImplementations(system, standIn)
        return true
    }
}

extension NSTextInputContext {
    @objc fileprivate func composeForTest(_ event: NSEvent, completionHandler done: @escaping (Bool) -> Void) {
        guard event.type == .keyDown, let letter = event.characters, letter.count == 1, ("a"..."z").contains(letter) else {
            // Exchanged, so this is the system's own method.
            return composeForTest(event, completionHandler: done)
        }
        StandInInputMethod.typed += letter
        let word = StandInInputMethod.typed
        client.setMarkedText(word, selectedRange: NSRange(location: word.count, length: 0),
                             replacementRange: NSRange(location: NSNotFound, length: 0))
        done(true)
    }
}
