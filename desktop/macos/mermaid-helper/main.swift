import AppKit
import WebKit

// mdpress-mermaid evaluates JavaScript in an offline WebKit page for the
// mdpress engine, which draws Mermaid diagrams with it at build time when the
// Mac has no Chrome. It reads one JSON request per line on standard input and
// writes one JSON reply per line on standard output:
//
//     {"js": "...", "await": true}  ->  {"result": "..."} or {"exception": "..."}
//
// It exits when its input ends. The page can load nothing from the network or
// from files: the engine sends it everything it runs.
@main
struct MermaidHelper {
    @MainActor
    static func main() async {
        NSApplication.shared.setActivationPolicy(.prohibited)
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .nonPersistent()
        let store = FileManager.default.temporaryDirectory.appendingPathComponent("mdpress-mermaid-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: store) }
        guard let rules = await blockLoads(in: store) else { fail("WebKit could not block network loads") }
        configuration.userContentController.add(rules)

        // Mermaid measures text as it lays diagrams out, so the page is laid
        // out in a window, which is never shown.
        let view = WKWebView(frame: NSRect(x: 0, y: 0, width: 1280, height: 960), configuration: configuration)
        let window = NSWindow(contentRect: view.frame, styleMask: .borderless, backing: .buffered, defer: false)
        window.contentView = view
        window.setFrameOrigin(NSPoint(x: -20000, y: -20000))
        let loaded = PageLoad()
        view.navigationDelegate = loaded
        view.loadHTMLString("<!doctype html><html><head><meta charset=\"utf-8\"></head><body></body></html>", baseURL: nil)
        guard await loaded.finished() else { fail("WebKit could not open a page") }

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
                  let request = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                  let js = request["js"] as? String else {
                reply(["exception": "The request is not valid JSON."])
                continue
            }
            do {
                let value: Any?
                if request["await"] as? Bool == true {
                    value = try await view.callAsyncJavaScript("return await (\(js));", contentWorld: .page)
                } else {
                    value = try await view.evaluateJavaScript(js)
                }
                reply(["result": text(value)])
            } catch {
                let message = (error as NSError).userInfo["WKJavaScriptExceptionMessage"] as? String
                reply(["exception": message ?? error.localizedDescription])
            }
        }
        _ = window
    }

    @MainActor
    private static func blockLoads(in folder: URL) async -> WKContentRuleList? {
        let rules = "[" + ["https?:", "wss?:", "ftp:", "file:", "blob:", "data:"].map {
            #"{"trigger": {"url-filter": "^\#($0)"}, "action": {"type": "block"}}"#
        }.joined(separator: ",") + "]"
        guard let store = WKContentRuleListStore(url: folder) else { return nil }
        return try? await store.compileContentRuleList(forIdentifier: "offline", encodedContentRuleList: rules)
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

    private static func fail(_ message: String) -> Never {
        FileHandle.standardError.write(Data((message + "\n").utf8))
        exit(1)
    }
}

@MainActor
private final class PageLoad: NSObject, WKNavigationDelegate {
    private var continuation: CheckedContinuation<Bool, Never>?
    private var result: Bool?

    func finished() async -> Bool {
        if let result { return result }
        return await withCheckedContinuation { continuation = $0 }
    }

    private func finish(_ value: Bool) {
        guard result == nil else { return }
        result = value
        continuation?.resume(returning: value)
        continuation = nil
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) { finish(true) }
    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) { finish(false) }
    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        finish(false)
    }
}
