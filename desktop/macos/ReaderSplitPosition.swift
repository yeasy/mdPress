import AppKit
import PDFKit
import WebKit

/// Carries a reading position across pane layout changes and renderer replacement.
@MainActor
struct ReaderSplitPosition {
    private enum Anchor {
        case web(URL, WebPosition)
        case editor(URL, EditorPosition)
        case pdf(URL?, page: Int, point: NSPoint)
        case text(length: Int, character: Int, lineOffset: CGFloat)
    }

    private let anchors: [Anchor]
    private static let world = WKContentWorld.world(name: "mdpress-split-position")
    private static let editorPage = Bundle.main.resourceURL?.appendingPathComponent("LivePreview/index.html")
        .resolvingSymlinksInPath().standardizedFileURL

    static func capture(in view: NSView) async -> ReaderSplitPosition {
        var anchors: [Anchor] = []
        for reader in readerViews(in: view) {
            switch reader {
            case let web as WKWebView where !web.isLoading:
                guard let url = pageURL(web) else { continue }
                if isEditorPage(url) {
                    let value = await evaluate(captureEditorPosition, in: web, world: .page,
                                               arguments: ["url": url.absoluteString])
                    if let position = EditorPosition(value), pageURL(web) == url {
                        anchors.append(.editor(url, position))
                    }
                } else if let position = await WebPosition(evaluate(captureWebPosition, in: web)), pageURL(web) == url {
                    anchors.append(.web(url, position))
                }
            case let pdf as PDFView:
                if let document = pdf.document, let destination = pdf.currentDestination, let page = destination.page,
                   destination.point.x.isFinite, destination.point.y.isFinite {
                    let index = document.index(for: page)
                    if index < document.pageCount {
                        anchors.append(.pdf(document.documentURL, page: index, point: destination.point))
                    }
                }
            case let text as NSTextView:
                if let anchor = captureTextPosition(in: text) { anchors.append(anchor) }
            default:
                break
            }
        }
        return ReaderSplitPosition(anchors: anchors)
    }

    @discardableResult
    func restore(in view: NSView) async -> Bool {
        var pending = anchors
        guard !pending.isEmpty else { return true }

        // A borrowed SwiftUI host can remount its representable in the new
        // window. Wait for the replacement page to finish loading: a fresh
        // WebKit process on a busy Mac can take a few seconds. Each anchor
        // restores as soon as its page is ready, so a fast load waits no longer.
        let clock = ContinuousClock()
        let deadline = clock.now + .seconds(4)
        repeat {
            do { try await Task.sleep(for: .milliseconds(30)) } catch { return false }
            let readers = Self.readerViews(in: view)
            var waiting: [Anchor] = []
            for anchor in pending {
                if !(await Self.restore(anchor, in: readers)) { waiting.append(anchor) }
            }
            pending = waiting
        } while !pending.isEmpty && clock.now < deadline
        return pending.isEmpty
    }

    private static func restore(_ anchor: Anchor, in readers: [NSView]) async -> Bool {
        switch anchor {
        case let .web(url, position):
            guard let web = loadedWebView(at: url, in: readers) else { return false }
            let deadline = Date().timeIntervalSince1970 * 1000 + 350
            return await evaluate(restoreWebPosition, in: web, arguments: ["position": position.arguments,
                                                                          "deadline": deadline]) as? Bool == true
        case let .editor(url, position):
            guard isEditorPage(url), let web = loadedWebView(at: url, in: readers) else { return false }
            let deadline = Date().timeIntervalSince1970 * 1000 + 350
            return await evaluate(restoreEditorPosition, in: web, world: .page,
                                  arguments: ["url": url.absoluteString, "snapshot": position.arguments,
                                              "deadline": deadline]) as? Bool == true
        case let .pdf(url, index, point):
            guard let pdf = readers.compactMap({ $0 as? PDFView }).first(where: {
                $0.document != nil && $0.document?.documentURL == url && $0.bounds.width > 0
            }), let page = pdf.document?.page(at: index) else { return false }
            pdf.go(to: PDFDestination(page: page, at: point))
            return true
        case let .text(length, character, lineOffset):
            guard let text = readers.compactMap({ $0 as? NSTextView }).first(where: {
                $0.textStorage?.length == length && $0.bounds.width > 0
            }) else { return false }
            return restoreTextPosition(character, lineOffset: lineOffset, in: text)
        }
    }

    private static func pageURL(_ view: WKWebView) -> URL? {
        guard let url = view.url, var parts = URLComponents(url: url, resolvingAgainstBaseURL: false) else { return nil }
        parts.fragment = nil
        return parts.url
    }

    private static func isEditorPage(_ url: URL) -> Bool {
        url.isFileURL && url.resolvingSymlinksInPath().standardizedFileURL == editorPage
    }

    private static func loadedWebView(at url: URL, in readers: [NSView]) -> WKWebView? {
        readers.compactMap { $0 as? WKWebView }.first {
            !$0.isLoading && $0.bounds.width > 0 && pageURL($0) == url
        }
    }

    private static func readerViews(in view: NSView) -> [NSView] {
        guard !view.isHidden, view.alphaValue > 0 else { return [] }
        if view is WKWebView || view is PDFView || view is NSTextView { return [view] }
        return view.subviews.flatMap { readerViews(in: $0) }
    }

    private static func captureTextPosition(in text: NSTextView) -> Anchor? {
        // The app's native text readers already use TextKit 1. Avoid switching
        // any TextKit 2 editor just to read its layout manager.
        guard text.textLayoutManager == nil, let manager = text.layoutManager, let storage = text.textStorage,
              let container = text.textContainer, let scroll = text.enclosingScrollView, scroll.documentView === text,
              text.isFlipped, manager.numberOfGlyphs > 0 else { return nil }
        let clip = scroll.contentView
        let top = text.convert(clip.bounds.origin, from: clip).y - text.textContainerOrigin.y
        let glyph = min(manager.numberOfGlyphs - 1,
                        manager.glyphIndex(for: NSPoint(x: 0, y: max(0, top)), in: container))
        var line = NSRange()
        let rect = manager.lineFragmentRect(forGlyphAt: glyph, effectiveRange: &line)
        guard line.length > 0 else { return nil }
        return .text(length: storage.length, character: manager.characterIndexForGlyph(at: line.location),
                     lineOffset: top - rect.minY)
    }

    private static func restoreTextPosition(_ character: Int, lineOffset: CGFloat, in text: NSTextView) -> Bool {
        guard text.textLayoutManager == nil, let manager = text.layoutManager,
              let storage = text.textStorage, character < storage.length,
              let scroll = text.enclosingScrollView, scroll.documentView === text else { return false }
        let range = NSRange(location: character, length: 1)
        manager.ensureLayout(forCharacterRange: range)
        let glyph = manager.glyphIndexForCharacter(at: character)
        guard glyph < manager.numberOfGlyphs else { return false }
        let rect = manager.lineFragmentRect(forGlyphAt: glyph, effectiveRange: nil)
        let clip = scroll.contentView
        let y = text.convert(NSPoint(x: 0, y: text.textContainerOrigin.y + rect.minY + lineOffset), to: clip).y
        clip.scroll(to: NSPoint(x: clip.bounds.minX, y: y))
        scroll.reflectScrolledClipView(clip)
        return true
    }

    private static func evaluate(_ script: String, in view: WKWebView, world: WKContentWorld? = nil,
                                 arguments: [String: Any] = [:]) async -> Any? {
        await withCheckedContinuation { continuation in
            let result = WebResult(continuation: continuation)
            // A stalled WebKit process should not block opening or closing a split.
            result.timeout = Task {
                do { try await Task.sleep(for: .milliseconds(350)) } catch { return }
                result.finish(nil)
            }
            view.callAsyncJavaScript(script, arguments: arguments, in: nil, in: world ?? Self.world) { reply in
                result.finish(try? reply.get())
            }
        }
    }

    private struct EditorPosition {
        let position: Int
        let offset: Double
        let edge: String?

        init?(_ value: Any?) {
            guard let data = value as? [String: Any], let position = data["position"] as? Int, position >= 0,
                  let offset = data["offset"] as? Double, offset.isFinite, offset >= 0 else { return nil }
            self.position = position
            self.offset = offset
            edge = (data["edge"] as? String).flatMap { $0 == "top" || $0 == "bottom" ? $0 : nil }
        }

        var arguments: [String: Any] {
            var data: [String: Any] = ["position": position, "offset": offset]
            data["edge"] = edge
            return data
        }
    }

    private static let captureEditorPosition = #"""
        if (location.href.split('#', 1)[0] !== url) return null;
        return window.mdpressEditor?.captureViewport?.() ?? null;
        """#

    private static let restoreEditorPosition = #"""
        if (location.href.split('#', 1)[0] !== url || Date.now() > deadline) return false;
        return window.mdpressEditor?.restoreViewport?.(snapshot) === true;
        """#

    private final class WebResult {
        private var continuation: CheckedContinuation<Any?, Never>?
        var timeout: Task<Void, Never>?

        init(continuation: CheckedContinuation<Any?, Never>) { self.continuation = continuation }

        func finish(_ value: Any?) {
            guard let continuation else { return }
            self.continuation = nil
            timeout?.cancel()
            timeout = nil
            continuation.resume(returning: value)
        }
    }

    private struct WebPosition {
        let fraction: Double
        let path: [Int]?
        let offset: Int?
        let top: Double?

        init?(_ value: Any?) {
            guard let data = value as? [String: Any], let fraction = data["fraction"] as? Double,
                  (0...1).contains(fraction) else { return nil }
            self.fraction = fraction
            path = (data["path"] as? [Int]).flatMap { $0.count <= 96 ? $0 : nil }
            offset = data["offset"] as? Int
            top = (data["top"] as? Double).flatMap { $0.isFinite ? $0 : nil }
        }

        var arguments: [String: Any] {
            var data: [String: Any] = ["fraction": fraction]
            if let path, let top {
                data["path"] = path
                data["top"] = top
                data["offset"] = offset
            }
            return data
        }
    }

    // Serialize child indices and offsets instead of document text or DOM
    // references. A new WebKit view can restore them in the same loaded page.
    private static let captureWebPosition = ReaderPositionBridge.facingPages + #"""
        if (!document.scrollingElement || document.querySelector('#editor > .cm-editor')) return null;
        const content = document.querySelector('#main-content') ?? document.body;
        if (!content) return null;
        // Two facing pages move sideways, and the first of them has the place.
        // It is counted from the first pages of the section being read.
        const pages = paged();
        const own = pages && spreadsOf(pages, content);
        const inset = pages ? pages.box.top + 1
            : Math.min(innerHeight - 1, (document.querySelector('.page-header')?.offsetHeight ?? 0) + 12);
        const extent = Math.max(1, pages ? (own.last - own.first) * 2 * pages.wide : document.scrollingElement.scrollHeight - innerHeight);
        const scroll = pages ? (pages.spread - own.first) * 2 * pages.wide : scrollY;
        const snapshot = { fraction: Math.max(0, Math.min(1, scroll / extent)) };
        if (scroll <= 1) return snapshot;

        function pathTo(node) {
            const path = [];
            while (node !== content) {
                const parent = node.parentNode;
                if (!parent || path.length >= 96) return null;
                path.push(Array.prototype.indexOf.call(parent.childNodes, node));
                node = parent;
            }
            return path.reverse();
        }

        const bounds = pages ? pages.box : content.getBoundingClientRect();
        const left = Math.max(0, bounds.left);
        const right = Math.min(innerWidth, bounds.right);
        let block = null;
        for (const height of [0, 16, 32, 64]) {
            const y = Math.min(innerHeight - 1, inset + height);
            for (const fraction of pages ? [.25, .1, .4] : [.5, .25, .75]) {
                const x = left + (right - left) * fraction;
                const element = document.elementFromPoint(x, y);
                if (!element || !content.contains(element)) continue;
                block ??= element.closest('img, pre, table, p, li, h1, h2, h3, h4, h5, h6');
                const range = document.caretRangeFromPoint?.(x, y);
                const node = range?.startContainer;
                if (node?.nodeType !== Node.TEXT_NODE || !element.contains(node) || !node.length) continue;
                const offset = Math.min(range.startOffset, node.length - 1);
                range.setStart(node, offset);
                range.setEnd(node, offset + 1);
                const rect = range.getBoundingClientRect();
                if (rect.height <= 0 || rect.bottom < y - 5 || rect.top > y + 5) continue;
                const path = pathTo(node);
                if (path) return { ...snapshot, path, offset, top: rect.top - inset };
            }
        }
        const path = block && pathTo(block);
        return path ? { ...snapshot, path, top: block.getBoundingClientRect().top - inset } : snapshot;
        """#

    private static let restoreWebPosition = ReaderPositionBridge.facingPages + #"""
        const content = document.querySelector('#main-content') ?? document.body;
        if (!content || !document.scrollingElement || document.readyState !== 'complete' || Date.now() > deadline) return false;
        // A still-active Find result takes precedence over the old top line.
        // A newly mounted view, or a reader who moved on, has no such result.
        if (!document.dispatchEvent(new Event("mdpress-restore-reading-position", {cancelable: true}))) return true;
        let rect;
        if (Array.isArray(position.path)) {
            const node = position.path.reduce((parent, index) => parent?.childNodes[index], content);
            if (node?.nodeType === Node.TEXT_NODE && position.offset < node.length) {
                const range = document.createRange();
                range.setStart(node, position.offset);
                range.setEnd(node, position.offset + 1);
                rect = range.getClientRects()[0];
            } else if (node?.nodeType === Node.ELEMENT_NODE && position.offset == null) {
                rect = node.getClientRects()[0];
            }
        }
        const pages = paged();
        if (pages) {
            const { first, last } = spreadsOf(pages, content);
            showSpread(pages, rect?.height > 0 ? Math.floor(columnOf(pages, rect) / 2)
                : first + Math.floor(position.fraction * (last - first) + .01));
            return true;
        }
        const inset = Math.min(innerHeight - 1, (document.querySelector('.page-header')?.offsetHeight ?? 0) + 12);
        const top = rect?.height > 0
            ? scrollY + rect.top - inset - position.top
            : position.fraction * Math.max(0, document.scrollingElement.scrollHeight - innerHeight);
        window.scrollTo({ top, behavior: 'instant' });
        return true;
        """#
}
