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

    func toggleContents() {
        webView?.evaluateJavaScript("document.querySelector('.sidebar-toggle')?.click()", completionHandler: nil)
    }

    func findInBook() {
        guard let webView else { return }
        webView.window?.makeFirstResponder(webView)
        webView.evaluateJavaScript("window.openSearch?.('')", completionHandler: nil)
    }
}

struct LocalBookReader: NSViewRepresentable {
    let directory: URL
    let actions: ReaderActions
    @AppStorage("readerZoom") private var zoom = ReadingZoom.normal
    @AppStorage(ReaderAppearance.preference) private var appearance: ReaderAppearance = .system
    @AppStorage(ReaderAccent.preference) private var accent: ReaderAccent = .book

    func makeCoordinator() -> Navigation { Navigation(directory: directory, appearance: appearance, accent: accent) }

    func makeNSView(context: Context) -> WKWebView {
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .nonPersistent()
        configuration.userContentController.addScriptMessageHandler(context.coordinator, contentWorld: .page,
                                                                    name: "mdpressSearchIndex")
        let view = WKWebView(frame: .zero, configuration: configuration)
        actions.webView = view
        view.navigationDelegate = context.coordinator
        view.loadFileURL(directory.appendingPathComponent("index.html"), allowingReadAccessTo: directory)
        return view
    }

    func updateNSView(_ view: WKWebView, context: Context) {
        if view.pageZoom != zoom { view.pageZoom = zoom }
        context.coordinator.updateAppearance(appearance, accent: accent, in: view)
    }

    final class Navigation: NSObject, WKNavigationDelegate, WKScriptMessageHandlerWithReply {
        private let directory: URL
        private var appearance: ReaderAppearance
        private var accent: ReaderAccent

        init(directory: URL, appearance: ReaderAppearance, accent: ReaderAccent) {
            self.directory = directory.resolvingSymlinksInPath()
            self.appearance = appearance
            self.accent = accent
        }

        func updateAppearance(_ appearance: ReaderAppearance, accent: ReaderAccent, in view: WKWebView) {
            guard self.appearance != appearance || self.accent != accent else { return }
            self.appearance = appearance
            self.accent = accent
            applyAppearance(to: view)
        }

        func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
            applyAppearance(to: webView)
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
    @Environment(\.colorScheme) private var colorScheme
    @AppStorage(ReaderAppearance.preference) private var appearance: ReaderAppearance = .system
    @AppStorage(ReaderAccent.preference) private var accent: ReaderAccent = .book
    @AppStorage("readerZoom") private var zoom = ReadingZoom.normal
    @AppStorage("defaultExportFormat") private var defaultExportFormat: BookFormat = .html

    var body: some View {
        Form {
            Section(words("Interface", "界面")) {
                LanguageSettingsRow()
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
            }
            Section(words("Reading", "阅读")) {
                Picker(words("Page Zoom", "阅读缩放"), selection: $zoom) {
                    ForEach(ReadingZoom.levels, id: \.self) { level in
                        Text(level.formatted(.percent.precision(.fractionLength(0)))).tag(level)
                    }
                }
            }
            Section(words("Export", "导出")) {
                Picker(words("Default Format", "默认导出格式"), selection: $defaultExportFormat) {
                    ForEach(BookFormat.allCases) { Text($0.displayName).tag($0) }
                }
            }
        }
        .formStyle(.grouped)
        .frame(width: 430, height: 412)
        .preferredColorScheme(appearance.colorScheme)
        .tint(accent.tint(in: appearance.colorScheme ?? colorScheme))
    }
}
