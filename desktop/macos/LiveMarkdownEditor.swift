import AppKit
import ImageIO
import SwiftUI
import UniformTypeIdentifiers
import WebKit

@MainActor
final class LiveMarkdownEditorActions: ObservableObject {
    @Published private(set) var hasSelection = false
    @Published private(set) var isComposing = false
    fileprivate weak var editor: LiveMarkdownEditor.Bridge?

    func focus() { editor?.focus() }
    func requestSave() { editor?.requestSave() }
    func selection() -> MarkdownPolishSelection? { editor?.selection() }
    func find(_ action: NSTextFinder.Action) { editor?.find(action) }
    func synchronize() async { await editor?.synchronize() }

    func replace(_ selection: MarkdownPolishSelection, with suggestion: String) async -> Bool {
        await editor?.replace(selection, with: suggestion) ?? false
    }

    fileprivate func update(hasSelection: Bool, isComposing: Bool) {
        if self.hasSelection != hasSelection { self.hasSelection = hasSelection }
        if self.isComposing != isComposing { self.isComposing = isComposing }
    }
}

struct LiveMarkdownEditor: NSViewRepresentable {
    let text: String
    let sourceMode: Bool
    let search: FolderSearchRequest?
    var initialScroll: Double? = nil
    var initialCaret: Int? = nil
    let actions: LiveMarkdownEditorActions
    let onChange: (String) -> Void
    let onSave: () -> Void
    let onLink: (String) -> Void
    var onScroll: (Double) -> Void = { _ in }
    var onCaret: (Int) -> Void = { _ in }
    var onCompositionChange: (Bool) -> Void = { _ in }
    var resolveImage: (String) -> URL? = { _ in nil }
    let onLoadError: () -> Void

    @AppStorage(ReaderAppearance.preference) private var appearance: ReaderAppearance = .system
    @AppStorage(ReaderAccent.preference) private var accent: ReaderAccent = .book
    @Environment(\.colorScheme) private var colorScheme

    private static let handler = "mdpressEditor"

    func makeCoordinator() -> Bridge { Bridge(self) }

    func makeNSView(context: Context) -> WKWebView {
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .nonPersistent()
        configuration.userContentController.add(context.coordinator, name: Self.handler)
        configuration.setURLSchemeHandler(context.coordinator, forURLScheme: "mdpress-image")
        let view = WKWebView(frame: .zero, configuration: configuration)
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
        private var composing = false
        private var started = false
        private var ready = false
        private var failed = false
        private var pendingFocus = false
        private var pendingFind: NSTextFinder.Action?
        private var appliedMode: Bool?
        private var appliedAppearance: Appearance?
        private var appliedSearch: UUID?
        private var imageTasks: [ObjectIdentifier: Task<Void, Never>] = [:]

        init(_ options: LiveMarkdownEditor) {
            self.options = options
            document = options.text
        }

        private var isCurrent: Bool { actions?.editor === self && view != nil && !failed }

        func attach(_ view: WKWebView) {
            self.view = view
            actions = options.actions
            options.actions.editor = self
            guard let entry, FileManager.default.fileExists(atPath: entry.path),
                  view.loadFileURL(entry, allowingReadAccessTo: entry.deletingLastPathComponent()) != nil else {
                Task { fail() }
                return
            }
        }

        func detach() {
            view = nil
            cancelImageTasks()
            guard let actions, actions.editor === self else { return }
            actions.editor = nil
            Task { [weak actions] in
                guard let actions, actions.editor == nil else { return }
                actions.update(hasSelection: false, isComposing: false)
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

        func requestSave() {
            guard ready else { return }
            perform("""
                const snapshot = window.mdpressEditor.snapshot();
                if (!snapshot.composing) window.webkit.messageHandlers.mdpressEditor.postMessage({ ...snapshot, type: "save" });
                """)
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

        func synchronize() async {
            guard ready, isCurrent, let view else { return }
            let result = try? await view.callAsyncJavaScript("return window.mdpressEditor.snapshot()", arguments: [:],
                                                            in: nil, contentWorld: .page)
            guard !Task.isCancelled, isCurrent, let body = result as? [String: Any], let text = body["text"] as? String else { return }
            updateDocument(text, from: body)
        }

        func selection() -> MarkdownPolishSelection? {
            guard isCurrent, !composing, let range else { return nil }
            return MarkdownPolishSelection(document: document, range: range)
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
            case "save":
                guard let text = body["text"] as? String else { return }
                updateDocument(text, from: body)
                if !composing, isCurrent { options.onSave() }
            case "selection": updateSelection(body)
            case "link":
                if let target = body["target"] as? String { options.onLink(target) }
            case "scroll":
                if let fraction = body["fraction"] as? Double, fraction.isFinite, (0...1).contains(fraction) {
                    options.onScroll(fraction)
                }
            default: break
            }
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
            if changed { document = text }
            // Commit state arrives in the same message as text. Update it before scheduling a recovery write.
            updateSelection(body)
            if changed { options.onChange(text) }
        }

        func webView(_ webView: WKWebView, start task: WKURLSchemeTask) {
            guard isCurrent, webView === view, let url = task.request.url,
                  let components = URLComponents(url: url, resolvingAgainstBaseURL: false),
                  components.host == "project", components.path == "/image", components.user == nil,
                  components.password == nil, components.port == nil, components.fragment == nil,
                  let items = components.queryItems, items.count == 1, let item = items.first, item.name == "path",
                  let path = item.value, !path.isEmpty, path.utf8.count <= 4096, !path.utf8.contains(0),
                  let file = options.resolveImage(path), file.isFileURL,
                  let mime = Self.imageTypes[file.pathExtension.lowercased()] else {
                task.didFailWithError(URLError(.resourceUnavailable))
                return
            }
            let id = ObjectIdentifier(task)
            let reader = Task.detached(priority: .utility) { Self.readImage(file, mime: mime) }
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

        private static let imageTypes = [
            "png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "gif": "image/gif",
            "webp": "image/webp", "avif": "image/avif", "tif": "image/tiff", "tiff": "image/tiff"
        ]

        private nonisolated static func readImage(_ file: URL, mime: String) -> Data? {
            let byteLimit = 16 * 1024 * 1024
            guard !Task.isCancelled, file.resolvingSymlinksInPath().path == file.standardizedFileURL.path else { return nil }
            let fd = open(file.path, O_RDONLY | O_CLOEXEC | O_NOFOLLOW | O_NONBLOCK)
            guard fd >= 0 else { return nil }
            let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
            defer { try? handle.close() }
            var info = stat()
            guard fstat(fd, &info) == 0, (info.st_mode & S_IFMT) == S_IFREG, info.st_size <= byteLimit,
                  let data = try? handle.read(upToCount: byteLimit + 1), data.count <= byteLimit,
                  let source = CGImageSourceCreateWithData(data as CFData, nil),
                  let type = CGImageSourceGetType(source), UTType(type as String)?.preferredMIMEType == mime,
                  let properties = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any],
                  let width = properties[kCGImagePropertyPixelWidth] as? Int,
                  let height = properties[kCGImagePropertyPixelHeight] as? Int,
                  width > 0, height > 0, width <= 32_000_000 / height else { return nil }
            return data
        }

        private func cancelImageTasks() {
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
                "sourceMode": options.sourceMode, "appearance": appearance.scheme, "accent": appearance.accent,
                "label": words("Markdown editor", "Markdown 编辑器"),
                "language": words("en", "zh-Hans"),
                "linkHint": words("Open link with Command-click or ⌘Return at the caret", "按住 Command 点击，或将光标放在链接处按 ⌘Return"),
                "searchRange": searchRange(options.search) as Any? ?? NSNull()
            ]
            if let initialScroll = options.initialScroll { arguments["scrollFraction"] = initialScroll }
            if let initialCaret = options.initialCaret { arguments["caret"] = initialCaret }
            appliedMode = options.sourceMode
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
                    if pendingFocus || options.initialCaret != nil || options.search?.hit.range.length == 0 {
                        pendingFocus = false
                        focus()
                    }
                    if let pendingFind {
                        self.pendingFind = nil
                        find(pendingFind)
                    }
                }
        }

        private func configureEditor() {
            guard ready, isCurrent, !composing else { return }
            if options.sourceMode != appliedMode {
                appliedMode = options.sourceMode
                perform("window.mdpressEditor.setSourceMode(sourceMode)", arguments: ["sourceMode": options.sourceMode])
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
            if !composing, let caret = body["caret"] as? Int, caret >= 0, caret <= document.utf16.count {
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
            actions?.update(hasSelection: false, isComposing: false)
            if composing { options.onCompositionChange(false) }
            options.onLoadError()
        }
    }
}
