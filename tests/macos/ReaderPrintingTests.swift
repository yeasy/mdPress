import AppKit
import PDFKit
import WebKit

@main
struct ReaderPrintingTests {
    @MainActor
    static func main() async throws {
        _ = NSApplication.shared
        try verifyTargets()
        try verifyTextPagination()
        try await verifyWebPrint()
        verifyShortcuts()
        print("Reader printing passed")
    }

    /// The focused document wins; otherwise the largest one on screen does.
    /// Search fields and hidden panes are never printed.
    @MainActor
    private static func verifyTargets() throws {
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 900, height: 700),
                              styleMask: [.titled], backing: .buffered, defer: false)
        let root = NSView(frame: window.contentLayoutRect)
        window.contentView = root

        let large = PDFView(frame: NSRect(x: 0, y: 0, width: 600, height: 700))
        let document = PDFDocument()
        document.insert(PDFPage(), at: 0)
        large.document = document
        let small = NSTextView(frame: NSRect(x: 600, y: 0, width: 300, height: 300))
        small.string = "Notes"
        let hidden = NSTextView(frame: NSRect(x: 600, y: 300, width: 300, height: 400))
        hidden.isHidden = true
        let search = NSTextView(frame: NSRect(x: 600, y: 300, width: 300, height: 30))
        search.isFieldEditor = true
        [large, small, hidden, search].forEach(root.addSubview)

        guard case .pdf(let pdf)? = ReaderPrinting.target(in: window), pdf === large else {
            preconditionFailure("The largest visible document should print without focus")
        }
        precondition(ReaderPrinting.printableViews(in: root).count == 2,
                     "Hidden text views and field editors are not documents")
        precondition(window.makeFirstResponder(small))
        guard case .text(let text)? = ReaderPrinting.target(in: window), text === small else {
            preconditionFailure("The focused document should print")
        }
        large.document = nil
        precondition(window.makeFirstResponder(nil))
        guard case .text? = ReaderPrinting.target(in: window) else {
            preconditionFailure("An empty PDF view has nothing to print")
        }
    }

    /// Text is laid out for the paper, so a long chapter runs onto more pages
    /// and dark-mode text colors still print dark.
    @MainActor
    private static func verifyTextPagination() throws {
        let body = (1...400).map { "Line \($0) of a long Markdown chapter." }.joined(separator: "\n")
        let text = NSAttributedString(string: body, attributes: [.font: NSFont.systemFont(ofSize: 12),
                                                                 .foregroundColor: NSColor.textColor])
        let url = temporaryPDF()
        defer { try? FileManager.default.removeItem(at: url) }
        let operation = ReaderPrinting.textOperation(text, info: savingInfo(to: url))
        operation.showsPrintPanel = false
        operation.showsProgressPanel = false
        precondition(operation.run(), "Text printing failed")
        guard let printed = PDFDocument(url: url) else { preconditionFailure("No PDF was written") }
        precondition(printed.pageCount > 1, "A long text should paginate, got \(printed.pageCount) page(s)")
        precondition(printed.string?.contains("Line 400 of a long Markdown chapter.") == true,
                     "The last line should be printed")
        precondition(operation.view?.appearance?.name == .aqua, "Text should print with light-appearance colors")
    }

    /// A web page prints through WebKit with its print styles applied.
    @MainActor
    private static func verifyWebPrint() async throws {
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 800, height: 600),
                              styleMask: [.titled], backing: .buffered, defer: false)
        let web = WKWebView(frame: window.contentLayoutRect)
        window.contentView = web
        let loaded = Loader()
        web.navigationDelegate = loaded
        web.loadHTMLString("""
            <style>@media print { nav { display: none } }</style>
            <nav>Sidebar chrome</nav><main><h1>Printed chapter</h1><p>Body text.</p></main>
            """, baseURL: nil)
        try await loaded.wait()
        guard case .web(let target)? = ReaderPrinting.target(in: window), target === web else {
            preconditionFailure("A reader page should print through WebKit")
        }

        let url = temporaryPDF()
        defer { try? FileManager.default.removeItem(at: url) }
        let operation = web.printOperation(with: savingInfo(to: url))
        operation.view?.frame = web.bounds
        operation.showsPrintPanel = false
        operation.showsProgressPanel = false
        let done = Printed()
        operation.runModal(for: window, delegate: done,
                           didRun: #selector(Printed.printOperationDidRun(_:success:contextInfo:)), contextInfo: nil)
        try await done.wait()
        guard let printed = PDFDocument(url: url), let string = printed.string else {
            preconditionFailure("No PDF was written for the web page")
        }
        precondition(string.contains("Printed chapter"), "The page should print: \(string)")
        precondition(!string.contains("Sidebar chrome"), "The page's print styles should apply")
    }

    private static func verifyShortcuts() {
        precondition(ReaderShortcut.print.keycap == "⌘P" && ReaderShortcut.print.modifiers == .command)
        precondition(ReaderShortcut.quickOpen.keycap == "⇧⌘O" && ReaderShortcut.quickOpen.modifiers == [.command, .shift])
        precondition(ReaderShortcut.open.keycap == "⌘O")
    }

    private static func savingInfo(to url: URL) -> NSPrintInfo {
        let info = NSPrintInfo(dictionary: [.jobSavingURL: url])
        info.jobDisposition = .save
        return info
    }

    private static func temporaryPDF() -> URL {
        FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString + ".pdf")
    }
}

@MainActor
private final class Loader: NSObject, WKNavigationDelegate {
    private var continuation: CheckedContinuation<Void, Error>?
    private var finished = false

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        finished = true
        continuation?.resume()
        continuation = nil
    }

    func wait() async throws {
        if finished { return }
        try await withCheckedThrowingContinuation { continuation = $0 }
    }
}

@MainActor
private final class Printed: NSObject {
    private var continuation: CheckedContinuation<Void, Error>?
    private var finished = false

    @objc func printOperationDidRun(_ operation: NSPrintOperation, success: Bool, contextInfo: UnsafeMutableRawPointer?) {
        precondition(success, "Web printing failed")
        finished = true
        continuation?.resume()
        continuation = nil
    }

    func wait() async throws {
        if finished { return }
        try await withCheckedThrowingContinuation { continuation = $0 }
    }
}
