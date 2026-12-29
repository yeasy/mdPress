import AppKit
import SwiftUI
import WebKit

@MainActor
final class LiveMarkdownEditorActions: ObservableObject {
    @Published private(set) var hasSelection = false
    @Published private(set) var isComposing = false
    @Published private(set) var outline: MarkdownOutline?
    @Published private(set) var layout: MarkdownEditorLayout?
    fileprivate weak var editor: LiveMarkdownEditor.Bridge?

    func focus() { editor?.focus() }
    func requestSave() { editor?.requestSave() }
    func format(_ command: String) { editor?.format(command) }
    func selection() -> MarkdownPolishSelection? { editor?.selection() }
    func find(_ action: NSTextFinder.Action) { editor?.find(action) }
    func jump(to heading: MarkdownOutline.Heading) { editor?.jump(to: heading) }
    var hasAttachedEditor: Bool { editor != nil }
    var isReady: Bool { editor?.isReady == true }
    var readyFile: String? { editor?.readyFile }
    var hasKeyboardFocus: Bool { editor?.hasKeyboardFocus == true }

    @discardableResult
    func synchronize() async -> Bool { await editor?.synchronize() ?? true }

    func replace(_ selection: MarkdownPolishSelection, with suggestion: String) async -> Bool {
        await editor?.replace(selection, with: suggestion) ?? false
    }

    func insertMarkdown(_ markdown: String, in file: String, block: Bool = false) async -> Bool {
        await editor?.insertMarkdown(markdown, in: file, block: block) ?? false
    }

    /// Puts the text of a file saved elsewhere into the open editor, changing
    /// only what differs. `adopt` runs as soon as the editor shows it, before
    /// anything typed after it arrives. False means nothing was changed.
    func reload(from current: String, to text: String, adopt: @escaping () -> Void) async -> Bool {
        await editor?.reload(from: current, to: text, adopt: adopt) ?? false
    }

    fileprivate func update(hasSelection: Bool, isComposing: Bool) {
        if self.hasSelection != hasSelection { self.hasSelection = hasSelection }
        if self.isComposing != isComposing { self.isComposing = isComposing }
    }

    fileprivate func updateOutline(_ outline: MarkdownOutline?) {
        if self.outline != outline { self.outline = outline }
    }

    fileprivate func updateLayout(_ layout: MarkdownEditorLayout?) {
        if self.layout != layout { self.layout = layout }
    }
}

struct LiveMarkdownEditor: NSViewRepresentable {
    let text: String
    let sourceMode: Bool
    let search: FolderSearchRequest?
    var initialScroll: Double? = nil
    var initialCaret: Int? = nil
    var restoresFocus = true
    let actions: LiveMarkdownEditorActions
    var outlineDocumentID: String? = nil
    let onChange: (String) -> Void
    let onSave: () -> Void
    let onLink: (String) -> Void
    var onScroll: (Double) -> Void = { _ in }
    var onCaret: (Int) -> Void = { _ in }
    var onCompositionChange: (Bool) -> Void = { _ in }
    var onReady: () -> Void = {}
    var resolveImage: (String) -> URL? = { _ in nil }
    var imageDestination: () -> MarkdownImageInsertion.Destination? = { nil }
    let onLoadError: () -> Void

    @AppStorage(ReaderAppearance.preference) private var appearance: ReaderAppearance = .system
    @AppStorage(ReaderAccent.preference) private var accent: ReaderAccent = .book
    @AppStorage(MarkdownDraft.lineNumbersPreference) private var showsLineNumbers = false
    @AppStorage(MarkdownDraft.vimModePreference) private var usesVim = false
    var typography = ReaderTypographyPreferences()
    @AppStorage("markdownEditorZoom") private var editorZoom = ReadingZoom.normal
    @AppStorage("markdownReadableWidth") private var limitsLineLength = true
    @Environment(\.colorScheme) private var colorScheme

    private static let handler = "mdpressEditor"

    func makeCoordinator() -> Bridge { Bridge(self) }

    func makeNSView(context: Context) -> WKWebView {
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .nonPersistent()
        configuration.userContentController.add(context.coordinator, name: Self.handler)
        configuration.setURLSchemeHandler(context.coordinator, forURLScheme: "mdpress-image")
        let view = FileDropWebView(frame: .zero, configuration: configuration)
        view.passesOtherFiles = true
        view.imageDrop = { [weak bridge = context.coordinator] urls in
            guard MarkdownImageInsertion.canInsert(urls) else { return nil }
            return { point in bridge?.dropImages(urls, at: point) }
        }
        view.navigationDelegate = context.coordinator
        view.underPageBackgroundColor = .textBackgroundColor
        context.coordinator.attach(view)
        return view
    }

    func updateNSView(_ view: WKWebView, context: Context) {
        context.coordinator.update(self)
    }

    static func dismantleNSView(_ view: WKWebView, coordinator: Bridge) {
        view.configuration.userContentController.removeScriptMessageHandler(forName: Self.handler)
        view.navigationDelegate = nil
        coordinator.detach()
    }

    private var editorAppearance: Appearance {
        let scheme = appearance.colorScheme ?? colorScheme
        let rgb = NSColor(accent.tint(in: scheme)).usingColorSpace(.sRGB)
        let hex = rgb.map {
            String(format: "#%02X%02X%02X", Int(($0.redComponent * 255).rounded()),
                   Int(($0.greenComponent * 255).rounded()), Int(($0.blueComponent * 255).rounded()))
        } ?? ""
        return Appearance(scheme: appearance.rawValue, accent: hex)
    }

    private struct Appearance: Equatable {
        let scheme: String
        let accent: String
    }

    @MainActor
    final class Bridge: NSObject, WKNavigationDelegate, WKScriptMessageHandler, WKURLSchemeHandler {
        private let entry = Bundle.main.resourceURL?.appendingPathComponent("LivePreview/index.html").resolvingSymlinksInPath()
        private weak var view: WKWebView?
        private weak var actions: LiveMarkdownEditorActions?
        private var options: LiveMarkdownEditor
        private var document: String
        private var range: NSRange?
        private var caret: Int?
        private var composing = false
        private var synchronizationRevision = 0
        private var adoptReload: (() -> Void)?
        private var started = false
        private var ready = false
        private var failed = false
        private var pendingFocus = false
        private var pendingFind: NSTextFinder.Action?
        private var appliedMode: Bool?
        private var appliedLineNumbers: Bool?
        private var appliedVim: Bool?
        private var appliedAppearance: Appearance?
        private var appliedTypography: ReaderTypography?
        private var appliedSearch: UUID?
        private var imageTasks: [ObjectIdentifier: Task<Void, Never>] = [:]
        private var insertion: Task<Void, Never>?
        private var insertedImages: [String: URL] = [:]

        init(_ options: LiveMarkdownEditor) {
            self.options = options
            document = options.text
        }

        private var isCurrent: Bool { actions?.editor === self && view != nil && !failed }
        var isReady: Bool { ready && isCurrent }
        var readyFile: String? { isReady ? options.outlineDocumentID : nil }
        var hasKeyboardFocus: Bool {
            guard let view, let responder = view.window?.firstResponder as? NSView else { return false }
            return responder.isDescendant(of: view)
        }

        func attach(_ view: WKWebView) {
            self.view = view
            actions = options.actions
            options.actions.editor = self
            Task { [weak self] in
                guard let self, isCurrent else { return }
                actions?.updateOutline(nil)
                actions?.updateLayout(nil)
            }
            guard let entry, FileManager.default.fileExists(atPath: entry.path),
                  view.loadFileURL(entry, allowingReadAccessTo: entry.deletingLastPathComponent()) != nil else {
                Task { fail() }
                return
            }
        }

        func detach() {
            view = nil
            cancelImageTasks()
            VimInputSource.shared.release(self)
            guard let actions, actions.editor === self else { return }
            actions.editor = nil
            Task { [weak actions] in
                guard let actions, actions.editor == nil else { return }
                actions.update(hasSelection: false, isComposing: false)
                actions.updateOutline(nil)
                actions.updateLayout(nil)
            }
        }

        func update(_ options: LiveMarkdownEditor) {
            self.options = options
            configureEditor()
        }

        func focus() {
            guard !ready else {
                view?.window?.makeFirstResponder(view)
                perform("window.mdpressEditor.focus()")
                return
            }
            pendingFocus = true
        }

        func format(_ command: String) {
            guard isReady, hasKeyboardFocus, !composing else { return }
            perform("window.mdpressEditor.format(command)", arguments: ["command": command])
        }

        func requestSave() {
            guard ready else { return }
            perform("""
                const snapshot = window.mdpressEditor.snapshot();
                if (!snapshot.composing) window.webkit.messageHandlers.mdpressEditor.postMessage({ ...snapshot, type: "save" });
                """)
        }

        func jump(to heading: MarkdownOutline.Heading) {
            guard ready, !composing, let outline = actions?.outline, outline.documentID == options.outlineDocumentID,
                  outline.version == heading.version, outline.headings.contains(heading) else { return }
            perform("window.mdpressEditor.revealHeading(offset, version)",
                    arguments: ["offset": heading.offset, "version": heading.version])
        }

        func find(_ action: NSTextFinder.Action) {
            guard ready else { pendingFind = action; return }
            guard !composing else { return }
            let command: String
            switch action {
            case .showFindInterface, .showReplaceInterface: command = "open"
            case .nextMatch: command = "next"
            case .previousMatch: command = "previous"
            default: return
            }
            view?.window?.makeFirstResponder(view)
            perform("window.mdpressEditor.find(command)", arguments: ["command": command])
        }

        func synchronize() async -> Bool {
            guard ready, isCurrent, let view else { return false }
            let revision = synchronizationRevision
            let snapshot = await withCheckedContinuation { (continuation: CheckedContinuation<Snapshot?, Never>) in
                let read = SnapshotRead(continuation)
                DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(650)) { read.finish(nil) }
                view.callAsyncJavaScript("return window.mdpressEditor.snapshot()", in: nil, in: .page) { result in
                    let body = (try? result.get()) as? [String: Any]
                    read.finish(body.flatMap(Snapshot.init))
                }
            }
            guard !Task.isCancelled, isCurrent, revision == synchronizationRevision, let snapshot else { return false }
            updateDocument(snapshot.text, from: snapshot.selection)
            if let fraction = snapshot.scrollFraction { options.onScroll(fraction) }
            return !snapshot.composing
        }

        private struct Snapshot: Sendable {
            let text: String
            let composing: Bool
            let caret: Int?
            let range: [String: Int]?
            let scrollFraction: Double?

            init?(_ body: [String: Any]) {
                guard let text = body["text"] as? String, let composing = body["composing"] as? Bool else { return nil }
                self.text = text
                self.composing = composing
                caret = body["caret"] as? Int
                scrollFraction = body["scrollFraction"] as? Double
                if let selected = body["selection"] as? [String: Any],
                   let location = selected["location"] as? Int, let length = selected["length"] as? Int {
                    range = ["location": location, "length": length]
                } else {
                    range = nil
                }
            }

            var selection: [String: Any] {
                var body: [String: Any] = ["composing": composing]
                body["caret"] = caret
                body["selection"] = range
                return body
            }
        }

        @MainActor
        private final class SnapshotRead {
            private var continuation: CheckedContinuation<Snapshot?, Never>?

            init(_ continuation: CheckedContinuation<Snapshot?, Never>) { self.continuation = continuation }

            func finish(_ snapshot: Snapshot?) {
                let pending = continuation
                continuation = nil
                pending?.resume(returning: snapshot)
            }
        }

        func reload(from current: String, to text: String, adopt: @escaping () -> Void) async -> Bool {
            guard isReady, !composing, adoptReload == nil, document.utf8.elementsEqual(current.utf8), let view else { return false }
            guard !text.utf8.elementsEqual(current.utf8) else { adopt(); return true }
            adoptReload = adopt
            defer { adoptReload = nil }
            _ = try? await view.callAsyncJavaScript("return window.mdpressEditor.reload(current, text)",
                                                    arguments: ["current": current, "text": text], in: nil, contentWorld: .page)
            // The editor reports the change before the call returns.
            return adoptReload == nil
        }

        func selection() -> MarkdownPolishSelection? {
            guard isCurrent, !composing, let range else { return nil }
            return MarkdownPolishSelection(document: document, range: range)
        }

        func insertMarkdown(_ markdown: String, in file: String, block: Bool = false) async -> Bool {
            guard options.outlineDocumentID == file, isReady, !composing, let view,
                  await synchronize(), isCurrent, !composing, let caret,
                  let text = MarkdownInsertion.text(markdown, into: document, at: caret, block: block) else { return false }
            let result = try? await view.callAsyncJavaScript("""
                const editor = window.mdpressEditor;
                const snapshot = editor.snapshot();
                if (snapshot.composing || snapshot.text !== current || snapshot.caret !== caret) return false;
                return editor.replaceRange({location: caret, length: 0}, text,
                                           {location: caret + text.length, length: 0});
                """, arguments: ["current": document, "text": text, "caret": caret], in: nil, contentWorld: .page)
            guard isCurrent, result as? Bool == true else { return false }
            focus()
            return true
        }

        func replace(_ selection: MarkdownPolishSelection, with suggestion: String) async -> Bool {
            guard ready, isCurrent, !composing, selection.matches(document), let view else { return false }
            let result = try? await view.callAsyncJavaScript("""
                const editor = window.mdpressEditor;
                const snapshot = editor.snapshot();
                if (snapshot.composing || snapshot.text !== current) return false;
                return editor.replaceSelection(selection, suggestion);
                """, arguments: ["current": document, "suggestion": suggestion,
                                  "selection": ["location": selection.range.location, "length": selection.range.length,
                                                "text": selection.text]], in: nil, contentWorld: .page)
            return isCurrent && (result as? Bool == true)
        }

        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                     decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
            let allowed = action.targetFrame?.isMainFrame == true && isEditorPage(action.request.url) && !started
            decisionHandler(allowed ? .allow : .cancel)
        }

        func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) { start() }
        func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
            if !ready { fail() }
        }
        func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
            if !ready { fail() }
        }
        func webViewWebContentProcessDidTerminate(_ webView: WKWebView) { fail() }

        func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage) {
            guard isCurrent, message.name == LiveMarkdownEditor.handler, message.webView === view,
                  message.frameInfo.isMainFrame, isEditorPage(message.frameInfo.request.url),
                  let body = message.body as? [String: Any], let type = body["type"] as? String else { return }
            if type == "ready" { start(); return }
            guard started else { return }
            switch type {
            case "change":
                guard let edits = body["edits"] as? [[String: Any]], let text = applying(edits) else { fail(); return }
                updateDocument(text, from: body)
            case "reload":
                guard let edits = body["edits"] as? [[String: Any]], let text = applying(edits), let adoptReload else { fail(); return }
                document = text
                synchronizationRevision &+= 1
                self.adoptReload = nil
                adoptReload()
                updateSelection(body)
            case "save":
                guard let text = body["text"] as? String else { return }
                updateDocument(text, from: body)
                if !composing, isCurrent { options.onSave() }
            case "selection": updateSelection(body)
            case "pasteImage":
                guard let id = body["id"] as? Int, let data = body["data"] as? String else { return }
                insertImages(.clipboard(data), token: id)
            case "vimMode":
                let mode = body["mode"] as? String
                VimInputSource.shared.update(self, commands: body["focused"] as? Bool == true &&
                                             (mode == "normal" || mode == "visual"))
            case "link":
                if let target = body["target"] as? String { options.onLink(target) }
            case "scroll":
                if let fraction = body["fraction"] as? Double, fraction.isFinite, (0...1).contains(fraction) {
                    options.onScroll(fraction)
                }
            case "outline": updateOutline(body)
            case "editorLayout":
                guard options.outlineDocumentID != nil, let width = body["viewportWidth"] as? Double,
                      let textRight = body["textRight"] as? Double, width.isFinite, width > 0,
                      textRight.isFinite, (0...width).contains(textRight) else { return }
                actions?.updateLayout(.init(viewportWidth: width, textRight: textRight))
            case "outlinePosition":
                guard let outline = actions?.outline, outline.version == body["version"] as? Int else { return }
                let offset = body["current"] as? Int
                if offset == nil || outline.headings.contains(where: { $0.offset == offset }) {
                    actions?.updateOutline(outline.updatingPosition(offset))
                }
            default: break
            }
        }

        private func updateOutline(_ body: [String: Any]) {
            guard let documentID = options.outlineDocumentID, let version = body["version"] as? Int, version > 0,
                  version >= (actions?.outline?.version ?? 0), let records = body["headings"] as? [[String: Any]],
                  records.count <= MarkdownOutline.headingLimit else { return }
            let length = document.utf16.count
            var headings: [MarkdownOutline.Heading] = []
            var previous = -1
            for item in records {
                guard let offset = item["offset"] as? Int, offset > previous, offset < length,
                      let level = item["level"] as? Int, (1...6).contains(level),
                      let title = item["title"] as? String, !title.isEmpty, title.utf8.count <= 640 else { return }
                headings.append(.init(offset: offset, level: level, title: title, version: version))
                previous = offset
            }
            let position = body["current"] as? Int
            let current = headings.contains { $0.offset == position } ? position : nil
            actions?.updateOutline(MarkdownOutline(documentID: documentID, headings: headings, version: version,
                                                 currentOffset: current, isPartial: body["partial"] as? Bool == true))
        }

        private func applying(_ edits: [[String: Any]]) -> String? {
            let updated = NSMutableString(string: document)
            var end = updated.length
            // CodeMirror positions refer to the pre-transaction document in UTF-16.
            for edit in edits.reversed() {
                guard let location = edit["location"] as? Int, let length = edit["length"] as? Int,
                      let replacement = edit["text"] as? String, location >= 0, location <= end,
                      length >= 0, length <= end - location else { return nil }
                updated.replaceCharacters(in: NSRange(location: location, length: length), with: replacement)
                end = location
            }
            return updated as String
        }

        private func updateDocument(_ text: String, from body: [String: Any]) {
            let changed = !text.utf8.elementsEqual(document.utf8)
            if changed {
                document = text
                synchronizationRevision &+= 1
            }
            // Commit state arrives in the same message as text. Update it before scheduling a recovery write.
            updateSelection(body)
            if changed { options.onChange(text) }
        }

        func dropImages(_ urls: [URL], at point: CGPoint) {
            guard isReady, !composing, let view else { return }
            view.callAsyncJavaScript("return window.mdpressEditor.beginImageInsertion({x, y})",
                                     arguments: ["x": point.x, "y": point.y], in: nil, in: .page) { [weak self] result in
                guard let id = (try? result.get()) as? Int else { return }
                self?.insertImages(.files(urls), token: id)
            }
        }

        private func insertImages(_ source: MarkdownImageInsertion.Source, token: Int) {
            guard isReady, !composing, let view else { return }
            guard let destination = options.imageDestination() else {
                imageError(words("Save the Markdown document first so its images have a folder.",
                                 "请先保存 Markdown 文稿，图片将存放在文稿旁的 images 文件夹中。"))
                return
            }
            insertion?.cancel()
            insertion = Task { [weak self, weak view] in
                let writer = Task.detached(priority: .userInitiated) { try destination.insert(source) }
                let result = await withTaskCancellationHandler { await writer.result } onCancel: { writer.cancel() }
                guard !Task.isCancelled, let self, isReady, !composing, let view,
                      let current = options.imageDestination(), current.document == destination.document,
                      current.project.root == destination.project.root else { return }
                let images: [MarkdownImageInsertion.Image]
                do {
                    images = try result.get()
                } catch MarkdownImageInsertion.Issue.batchTooLarge {
                    imageError(words("Drop up to 20 images at a time, totaling at most 64 MB.",
                                     "每次最多拖入 20 张图片，总大小不能超过 64 MB。"))
                    return
                } catch MarkdownImageInsertion.Issue.invalidImage {
                    imageError(words("Choose a supported image up to 16 MB. Paste one image at a time.",
                                     "请选择不超过 16 MB 的受支持图片，每次粘贴一张。"))
                    return
                } catch {
                    imageError(words("Check that you can write to the images folder beside this document.",
                                     "请检查文稿旁的 images 文件夹是否可写。"))
                    return
                }
                // Newly copied files may not be in the project's scan yet.
                for image in images { insertedImages[image.path] = image.file }
                let markdown = images.map(\.markdown).joined(separator: "\n")
                let inserted = try? await view.callAsyncJavaScript("return window.mdpressEditor.finishImageInsertion(id, markdown)",
                                                                   arguments: ["id": token, "markdown": markdown],
                                                                   in: nil, contentWorld: .page)
                if !Task.isCancelled, isReady, !composing, inserted as? Bool != true {
                    imageError(words("The text or cursor moved. Try inserting the image again.",
                                     "文稿内容或光标位置已改变，请重新插入图片。"))
                }
            }
        }

        private func imageError(_ message: String) {
            guard let window = view?.window, window.attachedSheet == nil else { return }
            let alert = NSAlert()
            alert.messageText = words("Couldn’t insert the image", "无法插入图片")
            alert.informativeText = message
            alert.beginSheetModal(for: window)
        }

        func webView(_ webView: WKWebView, start task: WKURLSchemeTask) {
            guard isCurrent, webView === view, let url = task.request.url,
                  let components = URLComponents(url: url, resolvingAgainstBaseURL: false),
                  components.host == "project", components.path == "/image", components.user == nil,
                  components.password == nil, components.port == nil, components.fragment == nil,
                  let items = components.queryItems, items.count == 1, let item = items.first, item.name == "path",
                  let path = item.value, !path.isEmpty, path.utf8.count <= 4096, !path.utf8.contains(0),
                  let file = options.resolveImage(path) ?? insertedImages[path], file.isFileURL,
                  let mime = MarkdownImageInsertion.types[file.pathExtension.lowercased()] else {
                task.didFailWithError(URLError(.resourceUnavailable))
                return
            }
            let id = ObjectIdentifier(task)
            let reader = Task.detached(priority: .utility) { MarkdownImageInsertion.readImage(file, mime: mime) }
            imageTasks[id] = Task { [weak self] in
                let data = await withTaskCancellationHandler { await reader.value } onCancel: { reader.cancel() }
                guard let self, imageTasks.removeValue(forKey: id) != nil, isCurrent else { return }
                guard let data else {
                    task.didFailWithError(URLError(.cannotDecodeContentData))
                    return
                }
                task.didReceive(URLResponse(url: url, mimeType: mime, expectedContentLength: data.count, textEncodingName: nil))
                task.didReceive(data)
                task.didFinish()
            }
        }

        func webView(_ webView: WKWebView, stop task: WKURLSchemeTask) {
            imageTasks.removeValue(forKey: ObjectIdentifier(task))?.cancel()
        }

        private func cancelImageTasks() {
            insertion?.cancel()
            insertion = nil
            insertedImages.removeAll()
            for task in imageTasks.values { task.cancel() }
            imageTasks.removeAll()
        }

        private func isEditorPage(_ url: URL?) -> Bool {
            guard let url, url.isFileURL, url.query == nil, url.fragment == nil else { return false }
            return url.resolvingSymlinksInPath().path == entry?.path
        }

        private func start() {
            guard !started, isCurrent, let view, isEditorPage(view.url) else { return }
            started = true
            let appearance = options.editorAppearance
            var arguments: [String: Any] = [
                "sourceMode": options.sourceMode, "lineNumbers": options.showsLineNumbers, "vim": options.usesVim,
                "appearance": appearance.scheme, "accent": appearance.accent,
                "outline": options.outlineDocumentID != nil,
                "imageInsertion": true,
                "label": words("Markdown editor", "Markdown 编辑器"),
                "language": words("en", "zh-Hans"),
                "linkHint": words("Open link with Command-click or ⌘Return at the caret", "按住 Command 点击，或将光标放在链接处按 ⌘Return"),
                "searchRange": searchRange(options.search) as Any? ?? NSNull()
            ]
            if let initialScroll = options.initialScroll { arguments["scrollFraction"] = initialScroll }
            if let initialCaret = options.initialCaret { arguments["caret"] = initialCaret }
            appliedMode = options.sourceMode
            appliedLineNumbers = options.showsLineNumbers
            appliedVim = options.usesVim
            appliedAppearance = appearance
            appliedSearch = options.search?.id
            view.callAsyncJavaScript("""
                if (!window.mdpressEditor) return false;
                return window.mdpressEditor.open(text, options);
                """, arguments: ["text": document, "options": arguments], in: nil, in: .page) { [weak self] result in
                    guard let self, isCurrent else { return }
                    guard (try? result.get()) as? Bool == true else { fail(); return }
                    ready = true
                    configureEditor()
                    if pendingFocus || (options.restoresFocus &&
                        (options.initialCaret != nil || options.search?.hit.range.length == 0)) {
                        pendingFocus = false
                        focus()
                    }
                    if let pendingFind {
                        self.pendingFind = nil
                        find(pendingFind)
                    }
                    options.onReady()
                }
        }

        private func configureEditor() {
            guard ready, isCurrent, !composing else { return }
            var typography = options.typography.value
            typography.editorScale = ReadingZoom.levels.contains(options.editorZoom) ? options.editorZoom : ReadingZoom.normal
            typography.limitsLineLength = options.limitsLineLength
            if typography != appliedTypography, let view {
                appliedTypography = typography
                typography.apply(to: view, page: .liveMarkdown, world: ReaderPositionBridge.world)
            }
            if options.sourceMode != appliedMode {
                appliedMode = options.sourceMode
                perform("window.mdpressEditor.setSourceMode(sourceMode)", arguments: ["sourceMode": options.sourceMode])
            }
            if options.showsLineNumbers != appliedLineNumbers {
                appliedLineNumbers = options.showsLineNumbers
                perform("window.mdpressEditor.setLineNumbers(enabled)", arguments: ["enabled": options.showsLineNumbers])
            }
            if options.usesVim != appliedVim {
                appliedVim = options.usesVim
                perform("window.mdpressEditor.setVim(enabled)", arguments: ["enabled": options.usesVim])
            }
            let appearance = options.editorAppearance
            if appearance != appliedAppearance {
                appliedAppearance = appearance
                perform("window.mdpressEditor.setAppearance(scheme, accent)",
                        arguments: ["scheme": appearance.scheme, "accent": appearance.accent])
            }
            if options.search?.id != appliedSearch {
                appliedSearch = options.search?.id
                if let range = searchRange(options.search) {
                    if range["length"] == 0, let view { view.window?.makeFirstResponder(view) }
                    perform("window.mdpressEditor.reveal(range)", arguments: ["range": range])
                }
            }
        }

        private func searchRange(_ search: FolderSearchRequest?) -> [String: Int]? {
            guard let range = search?.hit.range(in: document) else { return nil }
            return ["location": range.location, "length": range.length]
        }

        private func updateSelection(_ body: [String: Any]) {
            let wasComposing = composing
            composing = body["composing"] as? Bool ?? composing
            if wasComposing != composing { synchronizationRevision &+= 1 }
            if !composing, let caret = body["caret"] as? Int, caret >= 0, caret <= document.utf16.count {
                self.caret = caret
                options.onCaret(caret)
            }
            if !composing, let value = body["selection"] as? [String: Any],
               let location = value["location"] as? Int, let length = value["length"] as? Int,
               location >= 0, length > 0, location <= Int.max - length {
                range = NSRange(location: location, length: length)
            } else {
                range = nil
            }
            actions?.update(hasSelection: selection() != nil, isComposing: composing)
            if wasComposing != composing {
                options.onCompositionChange(composing)
                if !composing { configureEditor() }
            }
        }

        private func perform(_ script: String, arguments: [String: Any] = [:]) {
            guard isCurrent, let view else { return }
            view.callAsyncJavaScript(script, arguments: arguments, in: nil, in: .page) { [weak self] result in
                if case .failure = result { self?.fail() }
            }
        }

        private func fail() {
            guard isCurrent else { return }
            failed = true
            cancelImageTasks()
            VimInputSource.shared.release(self)
            actions?.update(hasSelection: false, isComposing: false)
            if composing { options.onCompositionChange(false) }
            options.onLoadError()
        }
    }
}
