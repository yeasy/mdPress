import AppKit
import SwiftUI
import WebKit

@MainActor
final class EPUBReaderActions: ObservableObject {
    @Published private(set) var canGoBack = false
    @Published private(set) var canGoForward = false
    @Published private(set) var contentsVisible = false
    @Published fileprivate var showsFind = false
    @Published fileprivate(set) var findRequest = 0
    @Published fileprivate(set) var chapterIndex: Int?
    @Published fileprivate(set) var fragment: String?
    @Published fileprivate(set) var fraction = 0.0
    @Published fileprivate(set) var loadFailed = false
    private var source: URL?
    fileprivate(set) var position: EPUBPosition?

    fileprivate weak var navigation: EPUBReaderPage.Navigation?

    func previousChapter() { navigation?.step(-1) }
    func nextChapter() { navigation?.step(1) }
    func prepareContents(for book: EPUBBook?, position: EPUBPosition? = nil) {
        if source != book?.source || position != nil {
            source = book?.source
            self.position = position
        }
        contentsVisible = book?.hasNavigableContents == true
    }
    func toggleContents() { contentsVisible.toggle() }
    func findInBook() {
        showsFind = true
        findRequest += 1
    }
    func find(_ query: String, backwards: Bool, completion: @escaping (Bool) -> Void) {
        navigation?.find(query, backwards: backwards, completion: completion)
    }

    fileprivate func display(_ index: Int, fragment: String?, fraction: Double, previous: Bool, next: Bool) {
        if chapterIndex != index { chapterIndex = index }
        if self.fragment != fragment { self.fragment = fragment }
        if self.fraction != fraction { self.fraction = fraction }
        if canGoBack != previous { canGoBack = previous }
        if canGoForward != next { canGoForward = next }
    }
}

struct EPUBReader: View {
    let book: EPUBBook
    @ObservedObject var actions: EPUBReaderActions
    var showsPosition = true
    @StateObject private var findState = FindState()

    private final class FindState: ObservableObject {
        @Published var query = ""
        @Published var found: Bool?
    }
    @FocusState private var findFocused: Bool
    @Environment(\.colorScheme) private var systemScheme
    @AppStorage(ReaderAppearance.preference) private var appearance: ReaderAppearance = .system

    private var chapter: EPUBBook.Chapter? {
        actions.chapterIndex.flatMap { book.chapters.indices.contains($0) ? book.chapters[$0] : nil }
    }

    var body: some View {
        HStack(spacing: 0) {
            if actions.contentsVisible {
                contents
                Divider()
            }
            VStack(spacing: 0) {
                if actions.showsFind { findBar }
                EPUBReaderPage(book: book, actions: actions)
                    .overlay {
                        if actions.loadFailed {
                            VStack(spacing: 12) {
                                Image(systemName: "book.closed")
                                    .font(.system(size: ReaderLook.size32, weight: .light))
                                    .foregroundStyle(.secondary)
                                Text(words("This chapter could not be displayed.", "无法显示这一章。"))
                                Button(words("Try Again", "重试")) { actions.navigation?.retry() }
                            }
                            .padding(32)
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                            .background(Color(nsColor: .textBackgroundColor))
                        }
                    }
                if showsPosition {
                    Divider()
                    readingPosition
                }
            }
        }
        .background(Color(nsColor: .textBackgroundColor))
        .environment(\.colorScheme, appearance.colorScheme ?? systemScheme)
        .onChange(of: actions.findRequest) { _ in findFocused = true }
        .onChange(of: actions.showsFind) { showing in
            if !showing {
                actions.navigation?.clearFind()
                findState.query = ""
                findState.found = nil
            }
        }
        .onChange(of: actions.chapterIndex) { _ in findState.found = nil }
    }

    private var contents: some View {
        let selection = selectedContentsIndex
        return VStack(alignment: .leading, spacing: 10) {
            Text(words("Contents", "目录"))
                .font(.headline)
                .padding(.horizontal, 16)
                .padding(.top, 14)
                .accessibilityAddTraits(.isHeader)
            ScrollViewReader { scroll in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 2) {
                        ForEach(Array(book.contents.enumerated()), id: \.offset) { index, entry in
                            if let path = entry.path {
                                Button {
                                    actions.navigation?.open(path, fragment: entry.fragment)
                                } label: {
                                    Text(entry.title.isEmpty ? chapterName(for: path) : entry.title)
                                        .font(.callout)
                                        .lineLimit(3)
                                        .multilineTextAlignment(.leading)
                                        .frame(maxWidth: .infinity, alignment: .leading)
                                        .padding(.leading, CGFloat(min(entry.depth, 6)) * 12)
                                        .padding(.horizontal, 9)
                                        .padding(.vertical, 6)
                                        .background {
                                            if index == selection {
                                                RoundedRectangle(cornerRadius: ReaderLook.cornerMedium)
                                                    .fill(Color.accentColor.opacity(0.14))
                                            }
                                        }
                                        .contentShape(Rectangle())
                                }
                                .buttonStyle(.plain)
                                .accessibilityAddTraits(index == selection ? .isSelected : [])
                                .id(index)
                            } else {
                                Text(entry.title)
                                    .font(.callout.weight(.semibold))
                                    .foregroundStyle(.secondary)
                                    .padding(.leading, CGFloat(min(entry.depth, 6)) * 12 + 9)
                                    .padding(.vertical, 6)
                                    .accessibilityAddTraits(.isHeader)
                            }
                        }
                    }
                    .padding(.horizontal, 7)
                    .padding(.bottom, 12)
                }
                .onAppear { revealSelection(in: scroll) }
                .onChange(of: actions.chapterIndex) { _ in revealSelection(in: scroll) }
                .onChange(of: actions.fragment) { _ in revealSelection(in: scroll) }
            }
        }
        .frame(width: 225)
        .frame(maxHeight: .infinity, alignment: .topLeading)
        .background(Color(nsColor: .controlBackgroundColor))
    }

    private var selectedContentsIndex: Int? {
        guard let chapter else { return nil }
        return book.contents.firstIndex { $0.path == chapter.path && $0.fragment == actions.fragment }
            ?? book.contents.firstIndex { $0.path == chapter.path }
    }

    private func revealSelection(in scroll: ScrollViewProxy) {
        if let index = selectedContentsIndex { scroll.scrollTo(index, anchor: .center) }
    }

    private func chapterName(for path: String) -> String {
        guard let index = book.chapterIndex(at: path) else { return "" }
        let title = book.chapters[index].title
        return title.isEmpty ? words("Chapter \(index + 1)", "第 \(index + 1) 章") : title
    }

    private var findBar: some View {
        HStack(spacing: 9) {
            Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
            TextField(words("Find in This Chapter", "在本章查找"), text: $findState.query)
                .textFieldStyle(.plain)
                .focused($findFocused)
                .onChange(of: findState.query) { _ in
                    actions.navigation?.clearFind()
                    findState.found = nil
                }
                .onSubmit { find(backwards: false) }
                .onExitCommand { actions.showsFind = false }
            if findState.found == false {
                Text(words("No matches", "没有匹配项")).font(.caption).foregroundStyle(.secondary)
            }
            Button { find(backwards: true) } label: { Image(systemName: "chevron.up") }
                .help(words("Previous Match", "上一个匹配项"))
                .accessibilityLabel(words("Previous Match", "上一个匹配项"))
                .disabled(findState.query.isEmpty)
            Button { find(backwards: false) } label: { Image(systemName: "chevron.down") }
                .help(words("Next Match", "下一个匹配项"))
                .accessibilityLabel(words("Next Match", "下一个匹配项"))
                .disabled(findState.query.isEmpty)
            Button(words("Done", "完成")) { actions.showsFind = false }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 7)
        .background(.bar)
    }

    private func find(backwards: Bool) {
        guard !findState.query.isEmpty else { return }
        let search = findState.query
        actions.find(search, backwards: backwards) { match in
            if findState.query == search { findState.found = match }
        }
    }

    private var readingPosition: some View {
        HStack(spacing: 12) {
            if book.chapters.count > 1 {
                chapterButton(previous: true)
                chapterButton(previous: false)
            }
            if let chapter { Text(chapterName(for: chapter.path)).lineLimit(1) }
            Spacer()
            if let index = actions.chapterIndex {
                Text(words("\(index + 1) of \(book.chapters.count)", "第 \(index + 1) 章 / 共 \(book.chapters.count) 章"))
                    .monospacedDigit()
                    .fixedSize()
                ProgressView(value: actions.fraction)
                    .frame(width: 52)
                    .accessibilityLabel(words("Chapter progress", "本章进度"))
            }
        }
        .font(.caption)
        .foregroundStyle(.secondary)
        .padding(.horizontal, 16)
        .frame(height: 28)
        .background(.bar)
    }

    private func chapterButton(previous: Bool) -> some View {
        let title = previous ? words("Previous Chapter", "上一章") : words("Next Chapter", "下一章")
        return Button(action: previous ? actions.previousChapter : actions.nextChapter) {
            Label(title, systemImage: previous != book.rightToLeft ? "chevron.left" : "chevron.right")
                .labelStyle(.iconOnly)
                .frame(width: 22, height: 22)
                .contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
        .disabled(previous ? !actions.canGoBack : !actions.canGoForward)
        .help(title)
    }
}

private struct EPUBReaderPage: NSViewRepresentable {
    let book: EPUBBook
    let actions: EPUBReaderActions
    @AppStorage("readerZoom") private var zoom = ReadingZoom.normal
    var typography = ReaderTypographyPreferences()

    func makeCoordinator() -> Navigation { Navigation(book: book, actions: actions) }

    /// The book as the translation knows it: chapters follow the spine.
    fileprivate static func translated(_ book: EPUBBook) -> ReaderTranslation.Book {
        func title(_ path: String) -> String { book.chapterIndex(at: path).map { book.chapters[$0].title } ?? "" }
        return .init(id: book.identity, title: book.title, chapterTitle: title) { path, _ in
            guard let index = book.chapterIndex(at: path),
                  let next = book.chapters[(index + 1)...].first(where: { $0.linear && $0.fixedLayout != true }),
                  let resource = book.url(for: next.path).flatMap(book.resource(for:)) else { return nil }
            return .init(name: next.path, file: resource.file, type: resource.mime)
        }
    }

    func makeNSView(context: Context) -> WKWebView {
        let settings = WKWebViewConfiguration()
        settings.websiteDataStore = .nonPersistent()
        settings.defaultWebpagePreferences.allowsContentJavaScript = false
        settings.setURLSchemeHandler(Resources(book: book), forURLScheme: EPUBBook.scheme)
        let controller = settings.userContentController
        controller.add(book.networkRules)
        controller.addUserScript(Navigation.positionScript)
        controller.add(context.coordinator, contentWorld: Navigation.world, name: Navigation.positionMessage)
        let view = FileDropWebView(frame: .zero, configuration: settings)
        view.navigationDelegate = context.coordinator
        context.coordinator.translation = context.environment.readerTranslation
        context.coordinator.start(in: view)
        return view
    }

    func updateNSView(_ view: WKWebView, context: Context) {
        if view.pageZoom != zoom { view.pageZoom = zoom }
        context.coordinator.updateTypography(typography.document, in: view)
    }

    static func dismantleNSView(_ view: WKWebView, coordinator: Navigation) {
        coordinator.detach(from: view)
    }

    private final class Resources: NSObject, WKURLSchemeHandler {
        let book: EPUBBook

        init(book: EPUBBook) { self.book = book }

        func webView(_ webView: WKWebView, start task: WKURLSchemeTask) {
            guard (task.request.httpMethod ?? "GET") == "GET", let url = task.request.url,
                  let resource = book.resource(for: url),
                  let data = try? Data(contentsOf: resource.file, options: [.mappedIfSafe]),
                  let response = HTTPURLResponse(url: url, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: [
                    "Content-Type": resource.mime,
                    "Content-Length": String(data.count),
                    "Content-Security-Policy": Self.contentPolicy,
                    "Access-Control-Allow-Origin": "*",
                    "X-Content-Type-Options": "nosniff",
                    "X-DNS-Prefetch-Control": "off"
                  ]) else {
                task.didFailWithError(URLError(.resourceUnavailable))
                return
            }
            task.didReceive(response)
            task.didReceive(data)
            task.didFinish()
        }

        func webView(_ webView: WKWebView, stop task: WKURLSchemeTask) {}

        private static let contentPolicy = """
        default-src 'none'; img-src mdpress-epub: data:; style-src mdpress-epub: 'unsafe-inline';
        font-src mdpress-epub: data:; media-src mdpress-epub: data:; base-uri 'none'; form-action 'none';
        frame-ancestors 'none'
        """.replacingOccurrences(of: "\n", with: " ")
    }

    @MainActor
    final class Navigation: NSObject, WKNavigationDelegate, WKScriptMessageHandler {
        private let book: EPUBBook
        private weak var actions: EPUBReaderActions?
        private weak var view: WKWebView?
        private var index: Int?
        private var fragment: String?
        private var fraction = 0.0
        private var pendingURL: URL?
        private var pendingNavigation: WKNavigation?
        private var visibleSession: String?
        private var findRequest = 0
        private var pendingFind: (() -> Void)?
        private var typography: ReaderTypography?
        weak var translation: ReaderTranslation?

        init(book: EPUBBook, actions: EPUBReaderActions) {
            self.book = book
            self.actions = actions
        }

        func updateTypography(_ typography: ReaderTypography, in view: WKWebView) {
            guard self.typography != typography else { return }
            self.typography = typography
            if let index, visibleSession != nil, book.chapters[index].fixedLayout != true {
                typography.applyDocument(to: view, world: Self.world, epub: true)
            }
        }

        func start(in view: WKWebView) {
            self.view = view
            Task { @MainActor [weak self, weak view] in
                guard let self, let view, self.view === view else { return }
                self.actions?.navigation = self
                if let saved = self.actions?.position ?? EPUBPosition.load(for: self.book.identity),
                   self.book.chapterIndex(at: saved.path) != nil {
                    self.open(saved.path, fraction: saved.fraction)
                } else if let chapter = self.book.chapters.first(where: \.linear) ?? self.book.chapters.first {
                    self.open(chapter.path)
                }
            }
        }

        func detach(from view: WKWebView) {
            capturePosition()
            translation?.hide(view)
            self.view = nil
            view.configuration.userContentController.removeScriptMessageHandler(forName: Self.positionMessage,
                                                                                 contentWorld: Self.world)
            if actions?.navigation === self { actions?.navigation = nil }
        }

        func step(_ direction: Int) {
            guard let target = neighbor(direction) else { return }
            open(book.chapters[target].path)
        }

        private func neighbor(_ direction: Int) -> Int? {
            guard let index else { return nil }
            var target = index + direction
            while book.chapters.indices.contains(target) {
                if book.chapters[target].linear { return target }
                target += direction
            }
            return nil
        }

        func retry() {
            guard let index else { return }
            open(book.chapters[index].path, fragment: fragment, fraction: fraction)
        }

        func open(_ path: String, fragment: String? = nil, fraction: Double = 0) {
            guard let view, let index = book.chapterIndex(at: path), let url = book.url(for: path) else { return }
            if index != self.index { capturePosition() }
            actions?.loadFailed = false
            // The trusted script handles fragments in the same chapter too. No reload is
            // needed and a repeated click can return to an anchor after scrolling away.
            if index == self.index, pendingNavigation == nil, visibleSession != nil {
                clearFind()
                self.fragment = fragment
                self.fraction = fraction
                display()
                restore(in: view)
                return
            }
            self.index = index
            self.fragment = fragment
            self.fraction = fraction
            pendingFind = nil
            visibleSession = nil
            display()
            // The fragment is restored by our bridge once the new document finishes.
            pendingURL = url
            pendingNavigation = view.load(URLRequest(url: url))
            if pendingNavigation == nil { failed() }
        }

        private func display() {
            guard let index else { return }
            actions?.display(index, fragment: fragment, fraction: fraction,
                             previous: neighbor(-1) != nil, next: neighbor(1) != nil)
        }

        func clearFind() {
            pendingFind = nil
            findRequest += 1
            ReaderFindPosition.clear(in: view)
        }

        func find(_ query: String, backwards: Bool, completion: @escaping (Bool) -> Void) {
            // WebKit can still search the previous document while loading a
            // chapter. Run only the latest request once the new one is ready.
            if pendingNavigation != nil {
                pendingFind = { [weak self] in
                    self?.find(query, backwards: backwards, completion: completion)
                }
                return
            }
            guard let visibleSession else { return }
            findRequest += 1
            let request = findRequest
            let config = WKFindConfiguration()
            config.backwards = backwards
            config.wraps = true
            view?.find(query, configuration: config) { [weak self, visibleSession] result in
                guard let self, let view = self.view, self.visibleSession == visibleSession, self.findRequest == request else { return }
                if result.matchFound { ReaderFindPosition.follow(in: view) }
                else { ReaderFindPosition.clear(in: view) }
                completion(result.matchFound)
            }
        }

        func webView(_ view: WKWebView, decidePolicyFor action: WKNavigationAction,
                     decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
            guard let url = action.request.url else { decisionHandler(.cancel); return }
            if action.navigationType == .linkActivated,
               action.sourceFrame.isMainFrame, action.targetFrame?.isMainFrame != false {
                decisionHandler(.cancel)
                if let path = book.localPath(for: url) {
                    let fragment = URLComponents(url: url, resolvingAgainstBaseURL: false)?.fragment
                    open(path, fragment: fragment)
                } else if ["http", "https", "mailto"].contains(url.scheme?.lowercased() ?? "") {
                    NSWorkspace.shared.open(url)
                }
                return
            }
            guard action.targetFrame?.isMainFrame == true, url == pendingURL else { decisionHandler(.cancel); return }
            decisionHandler(.allow)
        }

        func webView(_ view: WKWebView, didFinish navigation: WKNavigation!) {
            guard navigation === pendingNavigation, let index,
                  view.url.flatMap(book.localPath(for:)) == book.chapters[index].path else { return }
            // A rapid Next, Previous, Next can ask about the same URL twice.
            // Only the navigation we kept can finish that request.
            pendingURL = nil
            pendingNavigation = nil
            if book.chapters[index].fixedLayout != true {
                typography?.applyDocument(to: view, world: Self.world, epub: true)
                translation?.show(ReaderTranslationBridge.Page(web: view, world: Self.world, chapter: book.chapters[index].path), of: EPUBReaderPage.translated(book))
            } else {
                translation?.hide(view)
            }
            restore(in: view)
            pendingFind?()
            pendingFind = nil
        }

        func webView(_ view: WKWebView, didFail navigation: WKNavigation!, withError error: any Error) {
            if navigation === pendingNavigation { failed() }
        }

        func webView(_ view: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: any Error) {
            if navigation === pendingNavigation { failed() }
        }

        func webViewWebContentProcessDidTerminate(_ view: WKWebView) { failed() }

        private func failed() {
            pendingFind = nil
            pendingNavigation = nil
            pendingURL = nil
            visibleSession = nil
            actions?.loadFailed = true
        }

        private func restore(in view: WKWebView) {
            let session = UUID().uuidString
            visibleSession = session
            view.callAsyncJavaScript(
                "window.__mdpressEPUBRestore(session, fraction, fragment)",
                arguments: ["session": session, "fraction": fraction, "fragment": fragment as Any? ?? NSNull()],
                in: nil, in: Self.world, completionHandler: { [weak self] result in
                    if case .failure = result, self?.visibleSession == session { self?.failed() }
                })
        }

        func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage) {
            guard message.frameInfo.isMainFrame, let index, let visibleSession,
                  let path = message.frameInfo.request.url.flatMap(book.localPath(for:)),
                  path == book.chapters[index].path,
                  let body = message.body as? [String: Any], body["session"] as? String == visibleSession,
                  let value = body["fraction"] as? Double, (0...1).contains(value) else { return }
            fraction = value
            if actions?.fraction != value { actions?.fraction = value }
            let position = EPUBPosition(path: path, fraction: value)
            if actions?.navigation === self { actions?.position = position }
            position.store(for: book.identity)
        }

        private func capturePosition() {
            guard let view, let index, let session = visibleSession else { return }
            let path = book.chapters[index].path
            let identity = book.identity
            let checkpoint = EPUBPosition.load(for: identity)
            view.callAsyncJavaScript("return window.__mdpressEPUBCapture(session)", arguments: ["session": session],
                                     in: nil, in: Self.world, completionHandler: { [weak self] result in
                guard let value = (try? result.get()) as? Double, (0...1).contains(value) else { return }
                guard self?.visibleSession == session || self?.visibleSession == nil else { return }
                guard EPUBPosition.load(for: identity) == checkpoint, checkpoint?.path == path else { return }
                EPUBPosition(path: path, fraction: value).store(for: identity)
            })
        }

        static let world = WKContentWorld.world(name: "mdpress-epub-navigation")
        static let positionMessage = "mdpressEPUBPosition"

        static let positionScript = WKUserScript(source: """
        (() => {
            let session, pending;
            const current = () => {
                const body = document.scrollingElement;
                const available = body.scrollHeight - body.clientHeight;
                return available > 0 ? Math.max(0, Math.min(1, body.scrollTop / available)) : 0;
            };
            const report = () => {
                if (!session) return;
                window.webkit.messageHandlers.mdpressEPUBPosition.postMessage({ session, fraction: current() });
            };
            window.__mdpressEPUBRestore = (id, fraction, fragment) => {
                clearTimeout(pending);
                session = id;
                const root = document.scrollingElement;
                const heading = fragment && (document.getElementById(fragment) || document.getElementsByName(fragment)[0]);
                if (heading) {
                    heading.scrollIntoView({ behavior: "instant" });
                } else {
                    root.scrollTo({ top: Math.max(0, root.scrollHeight - root.clientHeight) * fraction, behavior: "instant" });
                }
                report();
            };
            window.__mdpressEPUBCapture = (id) => id === session ? current() : null;
            addEventListener("scroll", () => {
                if (pending) return;
                pending = setTimeout(() => {
                    pending = null;
                    report();
                }, 120);
            }, { passive: true });
        })()
        """, injectionTime: .atDocumentEnd, forMainFrameOnly: true, in: world)
    }
}
