import AppKit
import WebKit

// mdpress-webkit gives the mdpress engine a WebKit page to work in, so a Mac
// with no Chrome can still draw Mermaid diagrams at build time and print books
// to PDF. It reads one JSON request per line on standard input and writes one
// JSON reply per line on standard output:
//
//     {"js": "...", "await": true}  ->  {"result": "..."} or {"exception": "..."}
//     {"load": "http://127.0.0.1:…/"}  ->  {"result": ""} once the page has loaded
//     {"print": {…}}  ->  {"result": "<JSON report>"} once the PDF is written
//
// It exits when its input ends. By default the page can load nothing from the
// network or from files: the engine sends it everything it runs. Arguments
// open that up for printing a book:
//
//     --network allow             load anything, like a browser
//     --network http://host:port  load only from this origin
//     --print-backgrounds         print background colors and images
@main
struct WebKitHelper {
    @MainActor
    static func main() async {
        NSApplication.shared.setActivationPolicy(.prohibited)
        let options = Options(CommandLine.arguments.dropFirst())
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .nonPersistent()
        setPrintsBackgrounds(configuration.preferences, options.printBackgrounds)
        let store = FileManager.default.temporaryDirectory.appendingPathComponent("mdpress-webkit-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: store) }
        if options.network != "allow" {
            guard let rules = await blockLoads(in: store, except: options.network) else {
                fail("WebKit could not block network loads")
            }
            configuration.userContentController.add(rules)
        }

        // Mermaid measures text as it lays diagrams out, and printing needs a
        // view to lay the book out in, so the page lives in a window that is
        // never shown.
        let view = WKWebView(frame: NSRect(x: 0, y: 0, width: 1280, height: 960), configuration: configuration)
        let window = NSWindow(contentRect: view.frame, styleMask: .borderless, backing: .buffered, defer: false)
        window.contentView = view
        window.setFrameOrigin(NSPoint(x: -20000, y: -20000))
        let navigation = PageLoad()
        view.navigationDelegate = navigation
        guard await navigation.load(view, html: "<!doctype html><html><head><meta charset=\"utf-8\"></head><body></body></html>") else {
            fail("WebKit could not open a page")
        }

        let lines = AsyncStream<String> { continuation in
            Thread.detachNewThread {
                while let line = readLine(strippingNewline: true) {
                    continuation.yield(line)
                }
                continuation.finish()
            }
        }
        for await line in lines {
            guard let data = line.data(using: .utf8),
                  let request = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
                reply(["exception": "The request is not valid JSON."])
                continue
            }
            do {
                if let js = request["js"] as? String {
                    let value: Any?
                    if request["await"] as? Bool == true {
                        value = try await view.callAsyncJavaScript("return await (\(js));", contentWorld: .page)
                    } else {
                        value = try await view.evaluateJavaScript(js)
                    }
                    reply(["result": text(value)])
                } else if let address = request["load"] as? String {
                    guard let url = URL(string: address), await navigation.load(view, url: url) else {
                        throw HelperError("WebKit could not load \(address)")
                    }
                    reply(["result": ""])
                } else if let job = request["print"] as? [String: Any] {
                    let report = try await BookPrinter(view: view, window: window, job: PrintJob(job)).run()
                    reply(["result": report])
                } else {
                    reply(["exception": "The request names nothing to do."])
                }
            } catch {
                let message = (error as NSError).userInfo["WKJavaScriptExceptionMessage"] as? String
                reply(["exception": message ?? String(describing: error)])
            }
        }
        _ = window
    }

    /// Chrome prints backgrounds when asked to; WebKit gained the public
    /// switch in macOS 13.3 and had it privately before.
    static func setPrintsBackgrounds(_ preferences: WKPreferences, _ value: Bool) {
        if #available(macOS 13.3, *) {
            preferences.shouldPrintBackgrounds = value
        } else {
            preferences.setValue(value, forKey: "shouldPrintBackgrounds")
        }
    }

    /// Compiles rules that block every load, but the origin allowed, if any.
    @MainActor
    private static func blockLoads(in folder: URL, except origin: String?) async -> WKContentRuleList? {
        // Content rules support no alternation, so each scheme gets a rule.
        var rules = ["https?:", "wss?:", "ftp:", "file:", "blob:", "data:"].map {
            #"{"trigger": {"url-filter": "^\#($0)"}, "action": {"type": "block"}}"#
        }
        if let origin, let pattern = originPattern(origin) {
            rules.append(#"{"trigger": {"url-filter": "\#(pattern)"}, "action": {"type": "ignore-previous-rules"}}"#)
        }
        guard let store = WKContentRuleListStore(url: folder) else { return nil }
        return try? await store.compileContentRuleList(
            forIdentifier: "offline", encodedContentRuleList: "[" + rules.joined(separator: ",") + "]")
    }

    /// The url-filter matching everything under origin, escaped for JSON.
    private static func originPattern(_ origin: String) -> String? {
        guard let url = URL(string: origin), let scheme = url.scheme, let host = url.host else { return nil }
        var prefix = "\(scheme)://\(host)"
        if let port = url.port { prefix += ":\(port)" }
        let escaped = prefix.map { ".*+?^$()[]{}|\\/".contains($0) ? "\\\($0)" : String($0) }.joined()
        return ("^" + escaped + "/").replacingOccurrences(of: "\\", with: "\\\\")
    }

    private static func text(_ value: Any?) -> String {
        switch value {
        case let string as String: return string
        case nil, is NSNull: return ""
        case let value?: return String(describing: value)
        }
    }

    private static func reply(_ object: [String: String]) {
        guard var data = try? JSONSerialization.data(withJSONObject: object) else { return }
        data.append(0x0A)
        FileHandle.standardOutput.write(data)
    }

    static func fail(_ message: String) -> Never {
        FileHandle.standardError.write(Data((message + "\n").utf8))
        exit(1)
    }
}

private struct Options {
    var network: String?
    var printBackgrounds = false

    init(_ arguments: ArraySlice<String>) {
        var rest = arguments[...]
        while let argument = rest.popFirst() {
            switch argument {
            case "--network":
                guard let value = rest.popFirst() else { WebKitHelper.fail("--network needs a value") }
                network = value
            case "--print-backgrounds":
                printBackgrounds = true
            default:
                WebKitHelper.fail("unknown argument \(argument)")
            }
        }
    }
}

struct HelperError: Error, CustomStringConvertible {
    let description: String
    init(_ description: String) { self.description = description }
}

/// Waits for the view's page loads to finish.
@MainActor
final class PageLoad: NSObject, WKNavigationDelegate {
    private var continuation: CheckedContinuation<Bool, Never>?

    func load(_ view: WKWebView, html: String) async -> Bool {
        await wait { view.loadHTMLString(html, baseURL: nil) }
    }

    func load(_ view: WKWebView, url: URL) async -> Bool {
        await wait { view.load(URLRequest(url: url)) }
    }

    private func wait(_ start: () -> Void) async -> Bool {
        finish(false)
        return await withCheckedContinuation { continuation in
            self.continuation = continuation
            start()
        }
    }

    private func finish(_ value: Bool) {
        continuation?.resume(returning: value)
        continuation = nil
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) { finish(true) }
    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) { finish(false) }
    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        finish(false)
    }
}
