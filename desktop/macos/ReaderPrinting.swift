import AppKit
import PDFKit
import WebKit

/// Prints the document a reader window shows: a book page, HTML or EPUB
/// chapter through WebKit (the page's own print styles drop the sidebar and
/// toolbars), a PDF through PDFKit, and Markdown or plain text as text laid out
/// for the paper. File → Page Setup… applies to all of them.
@MainActor
enum ReaderPrinting {
    enum Target {
        case web(WKWebView)
        /// The Live Preview editor draws only the lines on screen, so its
        /// Markdown is printed as text rather than as the page.
        case editor(WKWebView)
        case pdf(PDFView)
        case text(NSTextView)
    }

    private static let editorPage = Bundle.main.resourceURL?.appendingPathComponent("LivePreview/index.html")
        .resolvingSymlinksInPath().standardizedFileURL

    /// Prints the key window's document. Returns false when it has nothing
    /// printable, so the caller can beep.
    @discardableResult
    static func printDocument(in window: NSWindow?) -> Bool {
        guard let window, window.attachedSheet == nil, let target = target(in: window) else { return false }
        let title = window.title.isEmpty ? "mdPress" : window.title
        switch target {
        case let .web(web):
            let info = printInfo()
            info.horizontalPagination = .fit
            let operation = web.printOperation(with: info)
            // WebKit prints blank pages when the operation's view has no frame.
            operation.view?.frame = web.bounds
            run(operation, title: title, in: window)
        case let .editor(web):
            web.evaluateJavaScript("window.mdpressEditor?.snapshot?.()?.text") { value, _ in
                MainActor.assumeIsolated {
                    guard let text = value as? String else { return NSSound.beep() }
                    let font = NSFont.userFixedPitchFont(ofSize: 10) ?? .monospacedSystemFont(ofSize: 10, weight: .regular)
                    run(textOperation(NSAttributedString(string: text, attributes: [.font: font]), info: printInfo()),
                        title: title, in: window)
                }
            }
        case let .pdf(pdf):
            guard let operation = pdf.document?.printOperation(for: printInfo(), scalingMode: .pageScaleDownToFit,
                                                                autoRotate: true) else { return false }
            run(operation, title: pdf.document?.documentURL?.lastPathComponent ?? title, in: window)
        case let .text(text):
            guard let storage = text.textStorage else { return false }
            run(textOperation(NSAttributedString(attributedString: storage), info: printInfo()), title: title, in: window)
        }
        return true
    }

    /// The document to print: the one holding keyboard focus, otherwise the
    /// largest one on screen.
    static func target(in window: NSWindow) -> Target? {
        guard let content = window.contentView else { return nil }
        let candidates = printableViews(in: content).filter { target(for: $0) != nil }
        var responder = window.firstResponder as? NSView
        while let view = responder {
            if candidates.contains(where: { $0 === view }) { return target(for: view) }
            responder = view.superview
        }
        let largest = candidates.max { area($0) < area($1) }
        return largest.flatMap(target(for:))
    }

    static func printableViews(in view: NSView) -> [NSView] {
        guard !view.isHidden, view.alphaValue > 0 else { return [] }
        switch view {
        case let text as NSTextView where text.isFieldEditor:
            return []
        case is WKWebView, is PDFView, is NSTextView:
            return area(view) > 0 ? [view] : []
        default:
            return view.subviews.flatMap(printableViews(in:))
        }
    }

    /// Lays text out at the printable width, light-on-dark colors resolved
    /// for paper, so a long chapter paginates instead of printing the view.
    static func textOperation(_ text: NSAttributedString, info: NSPrintInfo) -> NSPrintOperation {
        let width = max(72, info.paperSize.width - info.leftMargin - info.rightMargin)
        let view = NSTextView(frame: NSRect(x: 0, y: 0, width: width, height: 1))
        view.appearance = NSAppearance(named: .aqua)
        view.drawsBackground = false
        view.isEditable = false
        view.isVerticallyResizable = true
        view.textContainerInset = .zero
        view.textContainer?.lineFragmentPadding = 0
        view.textContainer?.widthTracksTextView = true
        view.textStorage?.setAttributedString(text)
        if let container = view.textContainer {
            view.layoutManager?.ensureLayout(for: container)
            let height = view.layoutManager?.usedRect(for: container).height ?? 0
            view.setFrameSize(NSSize(width: width, height: max(1, ceil(height))))
        }
        let info = info
        info.horizontalPagination = .fit
        info.verticalPagination = .automatic
        info.isVerticallyCentered = false
        return NSPrintOperation(view: view, printInfo: info)
    }

    private static func target(for view: NSView) -> Target? {
        switch view {
        case let web as WKWebView: isEditor(web) ? .editor(web) : .web(web)
        case let pdf as PDFView: pdf.document == nil ? nil : .pdf(pdf)
        case let text as NSTextView: .text(text)
        default: nil
        }
    }

    private static func isEditor(_ web: WKWebView) -> Bool {
        guard let url = web.url, url.isFileURL, var parts = URLComponents(url: url, resolvingAgainstBaseURL: false)
        else { return false }
        parts.fragment = nil
        parts.query = nil
        return parts.url?.resolvingSymlinksInPath().standardizedFileURL == editorPage
    }

    private static func area(_ view: NSView) -> CGFloat {
        let visible = view.visibleRect
        return visible.width * visible.height
    }

    /// A copy of the shared print info, so File → Page Setup… settings apply
    /// without one print's pagination leaking into the next.
    private static func printInfo() -> NSPrintInfo {
        let info = (NSPrintInfo.shared.copy() as? NSPrintInfo) ?? NSPrintInfo()
        info.isHorizontallyCentered = false
        info.isVerticallyCentered = false
        return info
    }

    private static func run(_ operation: NSPrintOperation, title: String, in window: NSWindow) {
        operation.jobTitle = title
        operation.showsPrintPanel = true
        operation.showsProgressPanel = true
        operation.runModal(for: window, delegate: nil, didRun: nil, contextInfo: nil)
    }
}
