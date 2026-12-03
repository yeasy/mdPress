import AppKit
import WebKit

@MainActor
func verifyReaderSplitPosition() async throws {
    let wideFrame = NSRect(x: -4000, y: -4000, width: 1400, height: 500)
    let narrowFrame = NSRect(x: -4000, y: -4000, width: 550, height: 500)
    let wide = NSWindow(contentRect: wideFrame, styleMask: [.titled], backing: .buffered, defer: false)
    let narrow = NSWindow(contentRect: narrowFrame, styleMask: [.titled], backing: .buffered, defer: false)
    for window in [wide, narrow] {
        window.alphaValue = 0
        window.ignoresMouseEvents = true
        window.isReleasedWhenClosed = false
    }
    defer { wide.close(); narrow.close() }

    let left = NSView(frame: wideFrame)
    let right = NSView(frame: narrowFrame)
    wide.contentView = left
    narrow.contentView = right

    let html = (0..<150).map { id in
        "<p id='p\(id)'>" + String(repeating: "这是用来测试分栏阅读时的保留位置。", count: 14) + "</p>"
    }.joined()
    let page = FileManager.default.temporaryDirectory.appendingPathComponent("mdpress-split-\(UUID()).html")
    try ("<meta charset='UTF-8'><style>p{margin:14px auto; max-width:760px}</style>" + html)
        .write(to: page, atomically: true, encoding: .utf8)
    defer { try? FileManager.default.removeItem(at: page) }

    func makeReader(in host: NSView, waitForMount: Bool = false) -> WKWebView {
        let web = WKWebView(frame: host.bounds)
        host.addSubview(web)
        if waitForMount {
            Task { @MainActor in
                try? await Task.sleep(for: .milliseconds(100))
                web.loadFileURL(page, allowingReadAccessTo: page.deletingLastPathComponent())
            }
        } else {
            web.loadFileURL(page, allowingReadAccessTo: page.deletingLastPathComponent())
        }
        return web
    }

    var reader = makeReader(in: left)
    let deadline = ContinuousClock.now + .seconds(5)
    while (try? await reader.evaluateJavaScript("!!document.getElementById('p80')") as? Bool) != true {
        precondition(ContinuousClock.now < deadline, "Split fixture did not load the reader")
        try await Task.sleep(for: .milliseconds(25))
    }

    func showPassage(_ id: String) async throws {
        _ = try await reader.callAsyncJavaScript("window.scrollTo(0, document.getElementById(id).offsetTop); return true;",
                                                 arguments: ["id": id], in: nil, contentWorld: .page)
    }

    func visiblePassage() async throws -> String? {
        try await reader.evaluateJavaScript("document.elementFromPoint(innerWidth / 2, 20)?.id") as? String
    }

    try await showPassage("p80")
    let before = try await visiblePassage()
    precondition(before == "p80")
    let opening = await ReaderSplitPosition.capture(in: left)
    reader.removeFromSuperview()
    reader = makeReader(in: right, waitForMount: true)
    let opened = await opening.restore(in: right)
    precondition(opened, "Could not wait for the right reader to load its page")
    let narrowPassage = try await visiblePassage()
    precondition(narrowPassage == "p80", "Opening split lost the current passage: \(narrowPassage ?? "none")")

    try await showPassage("p110")
    let closing = await ReaderSplitPosition.capture(in: right)
    reader.removeFromSuperview()
    reader = makeReader(in: left, waitForMount: true)
    let closed = await closing.restore(in: left)
    precondition(closed, "Could not wait for the original tab to load its page")
    let restored = try await visiblePassage()
    precondition(restored == "p110", "Leaving split lost the newly scrolled passage: \(restored ?? "none")")
}
