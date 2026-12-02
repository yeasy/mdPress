import AppKit
import SwiftUI
import WebKit

enum ReadingZoom {
    static let minimum = 0.85
    static let normal = 1.0
    static let maximum = 1.5
    static let levels = [minimum, normal, 1.15, 1.3, maximum]
}

@MainActor
final class ReaderActions {
    weak var webView: WKWebView?
    fileprivate weak var navigation: LocalBookReader.Navigation?

    func toggleContents() {
        webView?.evaluateJavaScript("document.querySelector('.sidebar-toggle')?.click()", completionHandler: nil)
    }

    func findInBook() {
        guard let webView else { return }
        webView.window?.makeFirstResponder(webView)
        webView.evaluateJavaScript("window.openSearch?.('')", completionHandler: nil)
    }

    func capturePosition() async -> ReadingPosition? {
        await withCheckedContinuation { continuation in
            capturePosition { continuation.resume(returning: $0) }
        }
    }

    func captureBookmarkPosition() async -> ReadingPosition? {
        await withCheckedContinuation { continuation in
            capturePosition(includePassage: true) { continuation.resume(returning: $0) }
        }
    }

    func captureMarkdownSource() async -> String? {
        guard let view = webView, !view.isLoading else { return nil }
        let page = view.url
        let source = try? await view.callAsyncJavaScript(
            "return document.querySelector('#main-content > [data-reader-chapter]')?.dataset.readerSource ?? null",
            arguments: [:], in: nil, contentWorld: ReaderPositionBridge.world)
        guard webView === view, !view.isLoading, view.url == page else { return nil }
        return source as? String
    }

    func captureNoteTarget() async -> ReaderNoteTarget? {
        guard let webView, let navigation else { return nil }
        return await navigation.captureNoteTarget(in: webView)
    }

    func navigate(to note: ReaderNoteTarget, completion: @escaping (Bool, Bool) -> Void) {
        guard let view = webView, let navigation else { completion(false, false); return }
        navigation.navigate(to: note.position, in: view) { [weak self, weak view] opened in
            guard opened, let view, self?.webView === view else { completion(false, false); return }
            view.window?.makeFirstResponder(view)
            view.callAsyncJavaScript("return window.__mdpressRevealNote?.(note)",
                                     arguments: ["note": ReaderNoteBridge.arguments(note)], in: nil,
                                     in: ReaderPositionBridge.world) { result in
                completion(true, (try? result.get()) as? Bool == true)
            }
        }
    }

    func capturePosition(includePassage: Bool = false, _ completion: @escaping (ReadingPosition?) -> Void) {
        guard let webView, let navigation else {
            completion(nil)
            return
        }
        navigation.capturePosition(in: webView, includePassage: includePassage, completion)
    }

    func navigate(to position: ReadingPosition, completion: @escaping (Bool) -> Void) {
        guard let webView, let navigation else {
            completion(false)
            return
        }
        navigation.navigate(to: position, in: webView, completion: completion)
    }
}

struct LocalBookReader: NSViewRepresentable {
    let directory: URL
    let actions: ReaderActions
    private let position: ReadingPosition?
    private let searchRequest: FolderSearchRequest?
    private let notes: [ReaderNote]?
    private let onProjectLink: ((String, String?) -> Void)?
    private let onEdit: ((ReaderEditTarget) -> Void)?
    private let onPositionChange: (ReadingPosition) -> Void
    @AppStorage("readerZoom") private var zoom = ReadingZoom.normal
    @AppStorage(ReaderAppearance.preference) private var appearance: ReaderAppearance = .system
    @AppStorage(ReaderAccent.preference) private var accent: ReaderAccent = .book

    init(directory: URL, actions: ReaderActions, position: ReadingPosition? = nil, searchRequest: FolderSearchRequest? = nil,
         notes: [ReaderNote]? = nil,
         onProjectLink: ((String, String?) -> Void)? = nil,
         onEdit: ((ReaderEditTarget) -> Void)? = nil,
         onPositionChange: @escaping (ReadingPosition) -> Void = { _ in }) {
        self.directory = directory
        self.actions = actions
        self.position = position
        self.searchRequest = searchRequest
        self.notes = notes
        self.onProjectLink = onProjectLink
        self.onEdit = onEdit
        self.onPositionChange = onPositionChange
    }

    func makeCoordinator() -> Navigation {
        Navigation(directory: directory, appearance: appearance, accent: accent,
                   actions: actions, searchRequest: searchRequest, notes: notes,
                   onProjectLink: onProjectLink, onEdit: onEdit, onPositionChange: onPositionChange)
    }

    func makeNSView(context: Context) -> WKWebView {
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .nonPersistent()
        configuration.userContentController.addScriptMessageHandler(context.coordinator, contentWorld: .page,
                                                                    name: "mdpressSearchIndex")
        configuration.userContentController.addUserScript(ReaderPositionBridge.script)
        if notes != nil { configuration.userContentController.addUserScript(ReaderNoteBridge.script) }
        configuration.userContentController.add(context.coordinator, contentWorld: ReaderPositionBridge.world,
                                                name: ReaderPositionBridge.messageName)
        let view = WKWebView(frame: .zero, configuration: configuration)
        actions.webView = view
        actions.navigation = context.coordinator
        view.navigationDelegate = context.coordinator
        context.coordinator.openBook(at: position, in: view)
        return view
    }

    static func dismantleNSView(_ view: WKWebView, coordinator: Navigation) {
        let controller = view.configuration.userContentController
        controller.removeScriptMessageHandler(forName: ReaderPositionBridge.messageName, contentWorld: ReaderPositionBridge.world)
        controller.removeScriptMessageHandler(forName: "mdpressSearchIndex", contentWorld: .page)
        coordinator.detach(from: view)
    }

    func updateNSView(_ view: WKWebView, context: Context) {
        if view.pageZoom != zoom { view.pageZoom = zoom }
        context.coordinator.updateAppearance(appearance, accent: accent, in: view)
        context.coordinator.updateSearch(searchRequest, in: view)
        context.coordinator.updateNotes(notes, in: view)
    }

    final class Navigation: NSObject, WKNavigationDelegate, WKScriptMessageHandler, WKScriptMessageHandlerWithReply {
        private let directory: URL
        private var appearance: ReaderAppearance
        private var accent: ReaderAccent
        private weak var actions: ReaderActions?
        private let onProjectLink: ((String, String?) -> Void)?
        private let onEdit: ((ReaderEditTarget) -> Void)?
        private let onPositionChange: (ReadingPosition) -> Void
        private var destination: Destination?
        private var positionSession: String?
        private var searchRequest: FolderSearchRequest?
        private var notes: [ReaderNote]?

        private struct Destination {
            let navigation: WKNavigation
            let position: ReadingPosition
            let completion: ((Bool) -> Void)?
        }

        init(directory: URL, appearance: ReaderAppearance, accent: ReaderAccent,
             actions: ReaderActions, searchRequest: FolderSearchRequest?, notes: [ReaderNote]?,
             onProjectLink: ((String, String?) -> Void)?,
             onEdit: ((ReaderEditTarget) -> Void)?,
             onPositionChange: @escaping (ReadingPosition) -> Void) {
            self.directory = directory.resolvingSymlinksInPath()
            self.appearance = appearance
            self.accent = accent
            self.actions = actions
            self.searchRequest = searchRequest
            self.notes = notes
            self.onProjectLink = onProjectLink
            self.onEdit = onEdit
            self.onPositionChange = onPositionChange
        }

        func openBook(at position: ReadingPosition?, in view: WKWebView) {
            let chapter = position.flatMap(resolveChapter)
            let navigation = view.loadFileURL(chapter ?? directory.appendingPathComponent("index.html"),
                                              allowingReadAccessTo: directory)
            if let position, chapter != nil, let navigation {
                destination = Destination(navigation: navigation, position: position, completion: nil)
            }
        }

        func navigate(to position: ReadingPosition, in view: WKWebView, completion: @escaping (Bool) -> Void) {
            guard actions?.webView === view, let chapter = resolveChapter(position) else {
                completion(false)
                return
            }
            cancelDestination()
            if let session = positionSession, !view.isLoading,
               view.url?.resolvingSymlinksInPath().path == chapter.resolvingSymlinksInPath().path {
                view.callAsyncJavaScript(
                    "return window.__mdpressJumpPosition?.(session, saved)",
                    arguments: ["session": session, "saved": ReaderPositionBridge.restorationArguments(position)],
                    in: nil, in: ReaderPositionBridge.world,
                    completionHandler: { result in completion((try? result.get()) as? Bool == true) }
                )
            } else if let navigation = view.loadFileURL(chapter, allowingReadAccessTo: directory) {
                destination = Destination(navigation: navigation, position: position, completion: completion)
            } else {
                completion(false)
            }
        }

        func detach(from view: WKWebView) {
            positionSession = nil
            cancelDestination()
            if actions?.webView === view {
                actions?.webView = nil
                actions?.navigation = nil
            }
        }

        func capturePosition(in view: WKWebView, includePassage: Bool, _ completion: @escaping (ReadingPosition?) -> Void) {
            guard actions?.webView === view, positionSession != nil else {
                completion(nil)
                return
            }
            view.callAsyncJavaScript(
                "return window.__mdpressCapturePosition?.(includePassage)",
                arguments: ["includePassage": includePassage], in: nil,
                in: ReaderPositionBridge.world,
                completionHandler: { [weak self, weak view] result in
                    guard let self, let view else {
                        completion(nil)
                        return
                    }
                    completion(self.readingPosition(from: try? result.get(), in: view))
                }
            )
        }

        func updateAppearance(_ appearance: ReaderAppearance, accent: ReaderAccent, in view: WKWebView) {
            guard self.appearance != appearance || self.accent != accent else { return }
            self.appearance = appearance
            self.accent = accent
            applyAppearance(to: view)
        }

        func updateSearch(_ request: FolderSearchRequest?, in view: WKWebView) {
            guard searchRequest?.id != request?.id else { return }
            searchRequest = request
            guard let session = positionSession, !view.isLoading else { return }
            view.callAsyncJavaScript("return window.__mdpressRevealSearch?.(session, hit)",
                                     arguments: ["session": session, "hit": ReaderPositionBridge.searchArguments(request)],
                                     in: nil, in: ReaderPositionBridge.world, completionHandler: nil)
        }

        func captureNoteTarget(in view: WKWebView) async -> ReaderNoteTarget? {
            guard !view.isLoading, positionSession != nil,
                  let value = try? await view.callAsyncJavaScript("return window.__mdpressCaptureNoteTarget?.()",
                                                                 arguments: [:], in: nil, contentWorld: ReaderPositionBridge.world),
                  let data = value as? [String: Any], let position = readingPosition(from: data["position"], in: view),
                  let quote = data["quote"] as? String, !quote.isEmpty, quote.utf16.count <= 4096,
                  let before = data["before"] as? String, before.utf16.count <= 64,
                  let after = data["after"] as? String, after.utf16.count <= 64,
                  let paragraph = data["paragraph"] as? Int, paragraph >= 0,
                  let start = data["start"] as? Int, start >= 0 else { return nil }
            let source = (data["source"] as? String).flatMap { path -> String? in
                guard !path.contains("\\"), path.split(separator: "/", omittingEmptySubsequences: false)
                    .allSatisfy({ !$0.isEmpty && $0 != "." && $0 != ".." }) else { return nil }
                return path
            }
            return ReaderNoteTarget(position: position, source: source, quote: quote, before: before, after: after,
                                    paragraph: paragraph, start: start)
        }

        func updateNotes(_ notes: [ReaderNote]?, in view: WKWebView) {
            guard self.notes != notes else { return }
            self.notes = notes
            if positionSession != nil, !view.isLoading { renderNotes(in: view) }
        }

        private func renderNotes(in view: WKWebView) {
            guard let notes else { return }
            // Expose only text anchors to the isolated world, never the private note bodies.
            view.callAsyncJavaScript("window.__mdpressRenderNotes?.(notes)",
                                     arguments: ["notes": notes.map { ReaderNoteBridge.arguments($0.target) }],
                                     in: nil, in: ReaderPositionBridge.world, completionHandler: nil)
        }

        func webView(_ webView: WKWebView, didStartProvisionalNavigation navigation: WKNavigation!) {
            if let destination, destination.navigation !== navigation { cancelDestination() }
        }

        func webView(_ webView: WKWebView, didCommit navigation: WKNavigation!) {
            positionSession = nil
        }

        func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
            guard actions?.webView === webView else { return }
            applyAppearance(to: webView)
            let target = destination?.navigation === navigation ? destination : nil
            if target != nil { destination = nil }
            let session = UUID().uuidString
            positionSession = session
            webView.callAsyncJavaScript(
                "return window.__mdpressStartPosition?.(session, saved, hit, clickDelay)",
                arguments: ["session": session, "saved": ReaderPositionBridge.restorationArguments(target?.position),
                            "hit": ReaderPositionBridge.searchArguments(searchRequest),
                            "clickDelay": onEdit == nil ? 0 : NSEvent.doubleClickInterval * 1000],
                in: nil, in: ReaderPositionBridge.world,
                completionHandler: { result in target?.completion?((try? result.get()) as? Bool == true) }
            )
            renderNotes(in: webView)
        }

        func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
            if destination?.navigation === navigation { cancelDestination() }
        }

        func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
            if destination?.navigation === navigation { cancelDestination() }
        }

        func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
            positionSession = nil
            cancelDestination()
        }

        private func cancelDestination() {
            let pending = destination
            destination = nil
            pending?.completion?(false)
        }

        private func applyAppearance(to view: WKWebView) {
            let script = """
                (() => {
                    const root = document.documentElement;
                    \(accent.pageStyles)
                    window.__setTheme?.('\(appearance.rawValue)');
                })()
                """
            view.evaluateJavaScript(script, completionHandler: nil)
        }

        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                     decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
            guard let target = action.request.url else {
                decisionHandler(.cancel)
                return
            }
            if target.scheme == "mdpress-project" {
                decisionHandler(.cancel)
                if action.navigationType == .linkActivated, action.sourceFrame.isMainFrame,
                   target.host == "file", let components = URLComponents(url: target, resolvingAgainstBaseURL: false),
                   components.percentEncodedPath.hasPrefix("/"),
                   let path = String(components.percentEncodedPath.dropFirst()).removingPercentEncoding {
                    onProjectLink?(path, components.fragment)
                }
            } else if contains(target) {
                decisionHandler(.allow)
            } else {
                decisionHandler(.cancel)
                if action.navigationType == .linkActivated, ["http", "https", "mailto"].contains(target.scheme ?? "") {
                    NSWorkspace.shared.open(target)
                }
            }
        }

        func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage,
                                   replyHandler: @escaping (Any?, String?) -> Void) {
            let index = directory.appendingPathComponent("search-index.json")
            guard message.frameInfo.isMainFrame, let page = message.frameInfo.request.url,
                  contains(page), contains(index) else {
                replyHandler(nil, "Search index is available to the current book only")
                return
            }
            do {
                replyHandler(try String(contentsOf: index, encoding: .utf8), nil)
            } catch {
                replyHandler(nil, "Could not open the book's search index")
            }
        }

        func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage) {
            guard message.frameInfo.isMainFrame, let view = message.webView,
                  let position = readingPosition(from: message.body, in: view) else { return }
            if let data = (message.body as? [String: Any])?["edit"] as? [String: Any] {
                guard !view.isLoading, let target = ReaderEditTarget(data) else { return }
                onEdit?(target)
            } else {
                onPositionChange(position)
            }
        }

        private func readingPosition(from value: Any?, in view: WKWebView) -> ReadingPosition? {
            guard actions?.webView === view, let session = positionSession,
                  let data = value as? [String: Any], data["session"] as? String == session,
                  let address = data["url"] as? String, let page = URL(string: address), contains(page),
                  let current = view.url, page.resolvingSymlinksInPath().path == current.resolvingSymlinksInPath().path,
                  let offset = data["offset"] as? Double, offset.isFinite, offset >= 0,
                  let fraction = data["fraction"] as? Double, fraction.isFinite, (0...1).contains(fraction) else {
                return nil
            }
            let chapter = data["chapter"] as? String ?? ""
            let path = chapterURL(chapter) == nil
                ? String(page.resolvingSymlinksInPath().path.dropFirst(directory.path.count + 1))
                : chapter
            guard chapterURL(path) != nil else { return nil }
            let passageOffset = data["passageOffset"] as? Double
            return ReadingPosition(chapter: path, anchor: data["anchor"] as? String, offset: offset,
                                   fraction: fraction, chapterTitle: data["chapterTitle"] as? String,
                                   sectionTitle: data["sectionTitle"] as? String, passage: data["passage"] as? String,
                                   passageOffset: passageOffset?.isFinite == true ? passageOffset : nil)
        }

        private func resolveChapter(_ position: ReadingPosition) -> URL? {
            chapterURL(position.chapter) ?? renamedChapter(titled: position.chapterTitle)
        }

        private func chapterURL(_ path: String) -> URL? {
            guard !path.contains("\\"), path.split(separator: "/", omittingEmptySubsequences: false)
                .allSatisfy({ !$0.isEmpty && $0 != "." && $0 != ".." }) else { return nil }
            let url = directory.appendingPathComponent(path)
            guard url.pathExtension.lowercased() == "html", contains(url),
                  (try? url.resourceValues(forKeys: [.isRegularFileKey]).isRegularFile) == true else { return nil }
            return url
        }

        private struct ChapterEntry: Decodable {
            let t: String
            let f: String?
        }

        private func renamedChapter(titled title: String?) -> URL? {
            let index = directory.appendingPathComponent("search-index.json")
            guard let title, !title.isEmpty, contains(index),
                  let data = try? Data(contentsOf: index),
                  let entries = try? JSONDecoder().decode([ChapterEntry].self, from: data) else { return nil }
            let paths = entries.filter { $0.t == title }.compactMap(\.f)
            guard paths.count == 1 else { return nil }
            return chapterURL(paths[0])
        }

        private func contains(_ url: URL) -> Bool {
            url.isFileURL && url.resolvingSymlinksInPath().path.hasPrefix(directory.path + "/")
        }
    }
}

struct ReaderSettings: View {
    @ObservedObject var updates: DesktopUpdates

    private enum Pane: String, CaseIterable {
        case general, reading, export, ai, shortcuts

        var title: String {
            switch self {
            case .general: words("General", "通用")
            case .reading: words("Reading", "阅读")
            case .export: words("Export", "导出")
            case .ai: words("AI", "AI")
            case .shortcuts: words("Shortcuts", "快捷键")
            }
        }

        var symbol: String {
            switch self {
            case .general: "gearshape"
            case .reading: "book"
            case .export: "square.and.arrow.up"
            case .ai: "sparkles"
            case .shortcuts: "keyboard"
            }
        }
    }

    @Environment(\.colorScheme) private var colorScheme
    @SceneStorage("readerSettingsPane") private var pane: Pane = .general
    @AppStorage(ReaderAppearance.preference) private var appearance: ReaderAppearance = .system
    @AppStorage(ReaderAccent.preference) private var accent: ReaderAccent = .book
    @AppStorage("readerZoom") private var zoom = ReadingZoom.normal
    @AppStorage("resumeLastBook") private var resumeLastBook = true
    @AppStorage(MarkdownDraft.autosavePreference) private var markdownAutosave = true
    @AppStorage("defaultExportFormat") private var defaultExportFormat: BookFormat = .html

    var body: some View {
        HStack(spacing: 0) {
            List(Pane.allCases, id: \.self, selection: paneSelection) { item in
                Label(item.title, systemImage: item.symbol)
                    .font(.body.weight(item == pane ? .semibold : .regular))
                    .tag(item)
            }
            .listStyle(.sidebar)
            .accessibilityLabel(words("Settings categories", "设置分类"))
            .frame(width: 168)

            Divider()

            VStack(alignment: .leading, spacing: 0) {
                Text(pane.title)
                    .font(.title.weight(.semibold))
                    .accessibilityAddTraits(.isHeader)
                    .padding(.horizontal, 20)
                    .padding(.top, 20)
                Form {
                    switch pane {
                    case .general: general
                    case .reading: reading
                    case .export: export
                    case .ai: AISettingsView()
                    case .shortcuts: shortcuts
                    }
                }
                .formStyle(.grouped)
                .id(pane)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
        .frame(width: 680, height: 516)
        .preferredColorScheme(appearance.colorScheme)
        .tint(accent.tint(in: appearance.colorScheme ?? colorScheme))
    }

    private var paneSelection: Binding<Pane?> {
        Binding(get: { pane }, set: { if let selected = $0 { pane = selected } })
    }

    private var general: some View {
        Group {
            Section(words("Language", "语言")) {
                LanguageSettingsRow()
            }
            Section(words("Startup", "启动")) {
                Toggle(words("Continue Reading on Launch", "启动时继续阅读"), isOn: $resumeLastBook)
            }
            Section(words("Editing", "编辑")) {
                Toggle(words("Automatically Save Markdown", "自动保存 Markdown"), isOn: $markdownAutosave)
                Text(words("Saves shortly after you stop typing. Press ⌘S to save immediately.",
                           "停笔片刻后保存到原文件。按 ⌘S 可立即保存。"))
                    .font(.callout)
                    .foregroundStyle(.secondary)
            }
            if updates.installedVersion != nil {
                Section(words("Updates", "更新")) {
                    Toggle(words("Automatically Check for Updates", "自动检查更新"), isOn: $updates.automaticallyChecks)
                }
            }
        }
    }

    private var reading: some View {
        Section {
            Picker(words("Appearance", "外观"), selection: $appearance) {
                ForEach(ReaderAppearance.allCases, id: \.self) { mode in
                    Text(mode.title).tag(mode)
                }
            }
            Picker(words("Accent Color", "强调色"), selection: $accent) {
                ForEach(ReaderAccent.allCases, id: \.self) { preset in
                    Text(preset.title).tag(preset)
                }
            }
            Picker(words("Page Zoom", "阅读缩放"), selection: $zoom) {
                ForEach(ReadingZoom.levels, id: \.self) { level in
                    Text(level.formatted(.percent.precision(.fractionLength(0)))).tag(level)
                }
            }
        }
    }

    private var export: some View {
        Section {
            Picker(words("Default Format", "默认导出格式"), selection: $defaultExportFormat) {
                ForEach(BookFormat.allCases) { Text($0.displayName).tag($0) }
            }
            Text(defaultExportFormat.explanation)
                .font(.callout)
                .foregroundStyle(.secondary)
        }
    }

    private var shortcuts: some View {
        Group {
            Section(words("Markdown", "Markdown")) {
                shortcut(words("Switch Markdown Editing Mode", "切换 Markdown 编辑模式"), keys: "⌘E")
                shortcut(words("Save Markdown", "保存 Markdown"), keys: "⌘S")
            }
            Section(words("Project", "项目")) {
                shortcut(words("Open a Manuscript", "打开书稿"), keys: "⌘O")
                shortcut(words("Quick Open", "快速打开"), keys: "⌘P")
                shortcut(words("Graph", "图谱"), keys: "⌥⌘G")
                shortcut(words("Export", "导出"), keys: "⇧⌘E")
            }
            Section(words("Reading", "阅读")) {
                shortcut(words("Find in Book", "搜索全书"), keys: "⌘F")
                shortcut(words("Add Bookmark", "添加书签"), keys: "⌘D")
                shortcut(words("Show or Hide Bookmarks", "显示或隐藏书签"), keys: "⌥⌘B")
            }
        }
    }

    private func shortcut(_ title: String, keys: String) -> some View {
        LabeledContent(title) {
            Text(keys)
                .font(.system(.body, design: .monospaced))
                .foregroundStyle(.secondary)
        }
    }
}
