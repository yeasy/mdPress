import WebKit

/// The place of a web view in a window. Another book's reader may take the
/// view out of it.
final class ReaderPageHost: NSView {
    init(_ view: WKWebView) {
        super.init(frame: view.frame)
        view.frame = bounds
        view.autoresizingMask = [.width, .height]
        addSubview(view)
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) { nil }
}

/// A web view with what every book needs, which outlives the reader of one
/// book: the next book opens in it. That saves starting a WebKit process, and
/// its pages can load while the window is still being arranged around them.
@MainActor
final class ReaderWebPage {
    let view: FileDropWebView
    let hasNotes: Bool
    let host = Host()
    /// The page it loads for a book whose reader is not there yet.
    private(set) var ahead: Ahead?

    init(hasNotes: Bool, size: NSSize) {
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .nonPersistent()
        configuration.setURLSchemeHandler(host, forURLScheme: ReaderPages.scheme)
        let controller = configuration.userContentController
        for name in Host.requestNames { controller.addScriptMessageHandler(host, contentWorld: .page, name: name) }
        for name in Host.messageNames { controller.add(host, contentWorld: ReaderPositionBridge.world, name: name) }
        controller.addUserScript(WKUserScript(
            source: "document.documentElement.setAttribute('data-native-sidebar', '')",
            injectionTime: .atDocumentStart, forMainFrameOnly: true, in: ReaderPositionBridge.world
        ))
        controller.addUserScript(ReaderFocusReading.escapeScript)
        controller.addUserScript(ReaderPositionBridge.script)
        controller.addUserScript(ReaderInlineEditBridge.script)
        if hasNotes { controller.addUserScript(ReaderNoteBridge.script) }
        controller.addUserScript(ReaderSelectionBridge.script)
        controller.addUserScript(ReaderDiagnosticsBridge.script)
        self.hasNotes = hasNotes
        view = FileDropWebView(frame: NSRect(origin: .zero, size: size), configuration: configuration)
        view.alphaValue = 0
    }

    /// Starts to load the page a reader will ask for next.
    func load(_ page: URL, of pages: ReaderPages) {
        guard let address = pages.address(of: page) else { return }
        let ahead = Ahead(page)
        host.pages = pages
        view.navigationDelegate = ahead
        ahead.navigation = view.load(URLRequest(url: address))
        self.ahead = ahead
    }

    /// Hands the page over to the reader that asks for it.
    func takeAhead() -> Ahead? {
        defer { ahead = nil }
        return ahead
    }

    /// What became of a page before its reader was there.
    @MainActor
    final class Ahead: NSObject, WKNavigationDelegate {
        let page: URL
        fileprivate(set) var navigation: WKNavigation?
        private(set) var hasStarted = false
        private(set) var hasCommitted = false
        private(set) var hasFinished = false
        private(set) var error: Error?

        fileprivate init(_ page: URL) { self.page = page }

        func webView(_ webView: WKWebView, didStartProvisionalNavigation navigation: WKNavigation!) {
            if navigation === self.navigation { hasStarted = true }
        }

        func webView(_ webView: WKWebView, didCommit navigation: WKNavigation!) {
            guard navigation === self.navigation else { return }
            hasCommitted = true
            // Its reader shows it once it is at the right place.
            webView.alphaValue = 0
        }

        func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
            if navigation === self.navigation { hasFinished = true }
        }

        func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
            if navigation === self.navigation { self.error = error }
        }

        func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
            if navigation === self.navigation { self.error = error }
        }
    }

    /// Answers the web view on behalf of the book it shows now.
    @MainActor
    final class Host: NSObject, WKURLSchemeHandler, WKScriptMessageHandler, WKScriptMessageHandlerWithReply {
        fileprivate static let messageNames = [
            ReaderDiagnosticsBridge.messageName, ReaderPositionBridge.messageName, ReaderSelectionBridge.messageName
        ]
        // Asked by the book's own script, which waits for the answer.
        fileprivate static let requestNames = ["mdpressSearchIndex", LocalBookReader.Navigation.turnRequest]

        weak var reader: LocalBookReader.Navigation?
        var pages: ReaderPages? {
            didSet { if oldValue !== pages { previous = oldValue } }
        }
        // Still told when WebKit no longer wants something it asked for.
        private var previous: ReaderPages?

        func webView(_ webView: WKWebView, start task: any WKURLSchemeTask) {
            guard let pages else { return task.didFailWithError(URLError(.fileDoesNotExist)) }
            pages.webView(webView, start: task)
        }

        func webView(_ webView: WKWebView, stop task: any WKURLSchemeTask) {
            pages?.webView(webView, stop: task)
            previous?.webView(webView, stop: task)
        }

        func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage) {
            reader?.userContentController(controller, didReceive: message)
        }

        func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage,
                                   replyHandler: @escaping (Any?, String?) -> Void) {
            guard let reader else { return replyHandler(nil, "The book is not open") }
            reader.userContentController(controller, didReceive: message, replyHandler: replyHandler)
        }
    }
}
