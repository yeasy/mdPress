import AppKit
import SwiftUI
import WebKit

@MainActor
final class LocalHTMLActions: ObservableObject {
    @Published private(set) var canGoBack = false
    @Published private(set) var canGoForward = false
    @Published private(set) var failed = false
    @Published private(set) var findPresentation: UUID?
    @Published private(set) var matchFound: Bool?
    @Published var query = "" {
        didSet {
            if oldValue != query {
                findTask?.cancel()
                pendingFind = nil
                if matchFound == true { ReaderFindPosition.clear(in: view) }
                matchFound = nil
            }
        }
    }
    fileprivate weak var view: WKWebView?
    fileprivate var reloadPage: (() -> Void)?
    private var findTask: Task<Void, Never>?
    private var pendingFind: (page: URL?, backwards: Bool)?

    func back() { view?.goBack() }
    func forward() { view?.goForward() }
    var canReload: Bool { reloadPage != nil }
    func reload() { reloadPage?() }
    func open(_ page: URL) { view?.load(URLRequest(url: page)) }

    func openFind() {
        guard view != nil else { return }
        findPresentation = UUID()
    }

    func closeFind() {
        findTask?.cancel()
        findPresentation = nil
        query = ""
    }

    func find(backwards: Bool) {
        guard let view, !query.isEmpty else { return }
        findTask?.cancel()
        // The URL changes before WebKit replaces the searchable document.
        if view.isLoading || view.url == nil {
            pendingFind = (view.url, backwards)
            return
        }
        performFind(in: view, backwards: backwards)
    }

    fileprivate func finishLoading(_ view: WKWebView) {
        guard self.view === view, let pendingFind else { return }
        self.pendingFind = nil
        if pendingFind.page == nil || pendingFind.page == view.url {
            performFind(in: view, backwards: pendingFind.backwards)
        }
    }

    private func performFind(in view: WKWebView, backwards: Bool) {
        let text = query
        let page = view.url
        let options = WKFindConfiguration()
        options.backwards = backwards
        options.wraps = true
        findTask = Task { [weak self, weak view] in
            guard let view, let result = try? await view.find(text, configuration: options) else { return }
            guard !Task.isCancelled, let self, self.view === view, view.url == page, self.query == text else { return }
            self.matchFound = result.matchFound
            if result.matchFound { ReaderFindPosition.follow(in: view) }
            else { ReaderFindPosition.clear(in: view) }
        }
    }

    fileprivate func update(in view: WKWebView, failed: Bool = false) {
        guard self.view === view else { return }
        canGoBack = view.canGoBack
        canGoForward = view.canGoForward
        if failed { pendingFind = nil }
        self.failed = failed
    }
}

struct LocalHTMLReader: NSViewRepresentable {
    let document: LocalHTMLDocument
    let actions: LocalHTMLActions
    let position: LocalHTMLPosition?
    let onPositionChange: (LocalHTMLPosition) -> Void
    var typography = ReaderTypographyPreferences()

    func makeCoordinator() -> Navigation {
        Navigation(document: document, actions: actions, position: position, onPositionChange: onPositionChange)
    }

    func makeNSView(context: Context) -> WKWebView {
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .nonPersistent()
        configuration.defaultWebpagePreferences.allowsContentJavaScript = false
        configuration.setURLSchemeHandler(Resources(document: document), forURLScheme: LocalHTMLDocument.scheme)
        configuration.userContentController.addUserScript(Navigation.scrollScript)
        configuration.userContentController.add(context.coordinator, contentWorld: Navigation.world, name: "position")
        let view = FileDropWebView(frame: .zero, configuration: configuration)
        view.allowsBackForwardNavigationGestures = true
        context.coordinator.translation = context.environment.readerTranslation
        context.coordinator.connect(to: view)
        return view
    }

    func updateNSView(_ view: WKWebView, context: Context) {
        context.coordinator.updateTypography(typography.document, in: view)
    }

    static func dismantleNSView(_ view: WKWebView, coordinator: Navigation) {
        view.configuration.userContentController.removeScriptMessageHandler(forName: "position", contentWorld: Navigation.world)
        coordinator.disconnect(from: view)
    }

    private final class Resources: NSObject, WKURLSchemeHandler {
        private let document: LocalHTMLDocument
        private var tasks: [ObjectIdentifier: Task<Void, Never>] = [:]

        init(document: LocalHTMLDocument) {
            self.document = document
        }

        func webView(_ webView: WKWebView, start task: any WKURLSchemeTask) {
            guard let request = task.request.url else {
                task.didFailWithError(URLError(.badURL))
                return
            }
            let id = ObjectIdentifier(task)
            let document = self.document
            let worker = Task.detached(priority: .userInitiated) { try document.read(request) }
            tasks[id] = Task { @MainActor [weak self] in
                let result = await withTaskCancellationHandler { await worker.result } onCancel: { worker.cancel() }
                guard !Task.isCancelled, self?.tasks.removeValue(forKey: id) != nil else { return }
                switch result {
                case .success(let payload):
                    task.didReceive(URLResponse(url: request, mimeType: payload.mime,
                                                expectedContentLength: payload.data.count, textEncodingName: nil))
                    task.didReceive(payload.data)
                    task.didFinish()
                case .failure(let error):
                    task.didFailWithError(error)
                }
            }
        }

        func webView(_ webView: WKWebView, stop task: any WKURLSchemeTask) {
            tasks.removeValue(forKey: ObjectIdentifier(task))?.cancel()
        }
    }

    @MainActor
    final class Navigation: NSObject, WKNavigationDelegate, WKScriptMessageHandler {
        private var typography: ReaderTypography?
        weak var translation: ReaderTranslation?
        static let world = WKContentWorld.world(name: "mdpress-local-html-position")
        private static var restrictionTask: Task<WKContentRuleList?, Never>?
        static let scrollScript = WKUserScript(source: """
            (() => {
              // A standalone export scrolls inside its grid, including books
              // published before the standalone marker was added.
              const book = document.documentElement.hasAttribute("data-mdpress-standalone")
                || (document.querySelector("header.toolbar #btn-theme") && document.querySelector("nav#left-sidebar")
                    && document.querySelector("main#main-content > .chapter > .chapter-content"));
              const pane = globalThis.__mdpressReadingPane = book ? document.getElementById("main-content") : null;
              const page = pane || document.scrollingElement;
              let scheduled = false;
              (pane || window).addEventListener("scroll", () => {
                if (scheduled) return;
                scheduled = true;
                setTimeout(() => {
                  scheduled = false;
                  const height = page.scrollHeight - page.clientHeight;
                  const value = height > 0 ? Math.min(1, Math.max(0, page.scrollTop / height)) : 0;
                  webkit.messageHandlers.position.postMessage({ page: location.href, value });
                }, 180);
              }, { passive: true });
            })();
            """, injectionTime: .atDocumentEnd, forMainFrameOnly: true, in: world)

        private let document: LocalHTMLDocument
        private weak var actions: LocalHTMLActions?
        private let onPositionChange: (LocalHTMLPosition) -> Void
        private var startingPosition: LocalHTMLPosition?
        private var previousPosition: LocalHTMLPosition?
        private var rulesTask: Task<Void, Never>?
        private var contentReady = false

        init(document: LocalHTMLDocument, actions: LocalHTMLActions, position: LocalHTMLPosition?,
             onPositionChange: @escaping (LocalHTMLPosition) -> Void) {
            self.document = document
            self.actions = actions
            self.startingPosition = position
            self.onPositionChange = onPositionChange
        }

        func connect(to view: WKWebView) {
            actions?.view = view
            actions?.reloadPage = { [weak self, weak view] in
                guard let self, let view else { return }
                if let page = view.url, document.canOpen(page), contentReady {
                    startingPosition = previousPosition
                    view.load(URLRequest(url: page, cachePolicy: .reloadIgnoringLocalCacheData))
                } else {
                    prepare(toLoadIn: view)
                }
            }
            view.navigationDelegate = self
            prepare(toLoadIn: view)
        }

        func disconnect(from view: WKWebView) {
            rulesTask?.cancel()
            translation?.hide(view)
            view.stopLoading()
            view.navigationDelegate = nil
            guard actions?.view === view else { return }
            actions?.view = nil
            actions?.reloadPage = nil
            Task { [weak actions] in
                if actions?.view == nil { actions?.closeFind() }
            }
        }

        private func prepare(toLoadIn view: WKWebView) {
            rulesTask?.cancel()
            rulesTask = Task { [weak self, weak view] in
                let restriction = await Self.compiledRestriction()
                guard !Task.isCancelled, let self, let view, actions?.view === view else { return }
                guard let restriction else {
                    actions?.update(in: view, failed: true)
                    return
                }
                if !contentReady {
                    view.configuration.userContentController.add(restriction)
                    contentReady = true
                }
                let page = startingPosition?.page
                let target = page.flatMap { self.document.canOpen($0) ? $0 : nil } ?? document.entry
                guard document.canOpen(target) else {
                    actions?.update(in: view, failed: true)
                    return
                }
                view.load(URLRequest(url: target))
            }
        }

        private static func compiledRestriction() async -> WKContentRuleList? {
            if let restrictionTask { return await restrictionTask.value }
            let task = Task {
                let rules = """
                    [{"trigger":{"url-filter":".*"},"action":{"type":"block"}},
                     {"trigger":{"url-filter":"^\(LocalHTMLDocument.scheme):"},"action":{"type":"ignore-previous-rules"}},
                     {"trigger":{"url-filter":"^data:"},"action":{"type":"ignore-previous-rules"}},
                     {"trigger":{"url-filter":"^about:"},"action":{"type":"ignore-previous-rules"}}]
                    """
                return try? await WKContentRuleListStore.default().compileContentRuleList(
                    forIdentifier: "mdpress-local-document-v1", encodedContentRuleList: rules)
            }
            restrictionTask = task
            let result = await task.value
            if result == nil { restrictionTask = nil }
            return result
        }

        func webView(_ view: WKWebView, decidePolicyFor navigationAction: WKNavigationAction,
                     decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
            guard let url = navigationAction.request.url, navigationAction.targetFrame?.isMainFrame != false,
                  navigationAction.navigationType != .formSubmitted, navigationAction.navigationType != .formResubmitted else {
                decisionHandler(.cancel)
                return
            }
            if document.canOpen(url) {
                if navigationAction.targetFrame == nil {
                    decisionHandler(.cancel)
                    view.load(navigationAction.request)
                } else {
                    decisionHandler(.allow)
                }
            } else {
                decisionHandler(.cancel)
                if navigationAction.navigationType == .linkActivated,
                   navigationAction.sourceFrame.isMainFrame,
                   let scheme = url.scheme?.lowercased(), ["https", "http", "mailto"].contains(scheme) {
                    NSWorkspace.shared.open(url)
                }
            }
        }

        func webView(_ view: WKWebView, didFinish navigation: WKNavigation!) {
            typography?.applyDocument(to: view, world: Self.world)
            actions?.update(in: view)
            guard let page = view.url else { return }
            translation?.show(ReaderTranslationBridge.Page(web: view, world: Self.world, chapter: page.path), of: translated(view.title ?? ""))
            if let saved = startingPosition, saved.page == page, (0...1).contains(saved.fraction) {
                remember(saved)
                view.callAsyncJavaScript("""
                    const page = globalThis.__mdpressReadingPane || document.scrollingElement;
                    page.scrollTop = fraction * (page.scrollHeight - page.clientHeight);
                    """, arguments: ["fraction": saved.fraction], in: nil, in: Self.world, completionHandler: nil)
            } else {
                remember(LocalHTMLPosition(page: page, fraction: 0))
            }
            startingPosition = nil
            actions?.finishLoading(view)
        }

        private func translated(_ title: String) -> ReaderTranslation.Book {
            let document = document
            return .init(id: document.sourceURL.path, title: title) { _, link in
                guard let link, document.canOpen(link), let file = document.sourceFile(for: link) else { return nil }
                return .init(name: link.path, file: file, type: "text/html")
            }
        }

        func updateTypography(_ typography: ReaderTypography, in view: WKWebView) {
            guard self.typography != typography else { return }
            self.typography = typography
            typography.applyDocument(to: view, world: Self.world)
        }

        func webView(_ view: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
            if (error as? URLError)?.code != .cancelled { actions?.update(in: view, failed: true) }
        }

        func webView(_ view: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
            webView(view, didFail: navigation, withError: error)
        }

        func webViewWebContentProcessDidTerminate(_ view: WKWebView) {
            actions?.update(in: view, failed: true)
        }

        func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage) {
            guard message.frameInfo.isMainFrame, message.webView === actions?.view, startingPosition == nil,
                  let values = message.body as? [String: Any], let location = values["page"] as? String,
                  let page = URL(string: location), page == message.webView?.url, let fraction = values["value"] as? Double,
                  (0...1).contains(fraction) else { return }
            if let view = message.webView { actions?.update(in: view) }
            remember(LocalHTMLPosition(page: page, fraction: fraction))
        }

        private func remember(_ position: LocalHTMLPosition) {
            guard position != previousPosition else { return }
            previousPosition = position
            onPositionChange(position)
        }
    }
}
