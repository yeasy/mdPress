import AppKit
import SwiftUI
import WebKit

struct LocalBookReader: NSViewRepresentable {
    let directory: URL
    @AppStorage("readerZoom") private var zoom = 1.0

    func makeCoordinator() -> Navigation { Navigation(directory: directory) }

    func makeNSView(context: Context) -> WKWebView {
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .nonPersistent()
        configuration.userContentController.addScriptMessageHandler(context.coordinator, contentWorld: .page,
                                                                    name: "mdpressSearchIndex")
        let view = WKWebView(frame: .zero, configuration: configuration)
        view.navigationDelegate = context.coordinator
        view.loadFileURL(directory.appendingPathComponent("index.html"), allowingReadAccessTo: directory)
        return view
    }

    func updateNSView(_ view: WKWebView, context: Context) {
        if view.pageZoom != zoom { view.pageZoom = zoom }
    }

    final class Navigation: NSObject, WKNavigationDelegate, WKScriptMessageHandlerWithReply {
        private let directory: URL

        init(directory: URL) { self.directory = directory.resolvingSymlinksInPath() }

        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                     decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
            guard let target = action.request.url else {
                decisionHandler(.cancel)
                return
            }
            if contains(target) {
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

        private func contains(_ url: URL) -> Bool {
            url.isFileURL && url.resolvingSymlinksInPath().path.hasPrefix(directory.path + "/")
        }
    }
}

struct ReaderSettings: View {
    @AppStorage("readerZoom") private var zoom = 1.0
    @AppStorage("defaultExportFormat") private var defaultExportFormat: BookFormat = .html

    var body: some View {
        Form {
            Section(words("Reading", "阅读")) {
                Picker(words("Page Zoom", "阅读缩放"), selection: $zoom) {
                    Text("100%").tag(1.0)
                    Text("115%").tag(1.15)
                    Text("130%").tag(1.3)
                }
            }
            Section(words("Export", "导出")) {
                Picker(words("Default Format", "默认导出格式"), selection: $defaultExportFormat) {
                    ForEach(BookFormat.allCases) { Text($0.displayName).tag($0) }
                }
            }
        }
        .formStyle(.grouped)
        .frame(width: 390, height: 185)
    }
}
