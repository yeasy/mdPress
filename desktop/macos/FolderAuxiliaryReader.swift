import AppKit
import PDFKit
import SwiftUI

struct FolderPDFPosition: Codable, Equatable, Sendable {
    let page: Int
    let x: Double
    let y: Double
}

/// One-shot navigation request to jump a PDF reader to a specific 0-based page and optional quote.
struct FolderPDFJump: Equatable, Sendable {
    let id: UUID
    let page: Int
    let quote: String?

    init(id: UUID = UUID(), page: Int, quote: String? = nil) {
        self.id = id
        self.page = page
        self.quote = quote
    }
}

struct FolderPDFReader: NSViewRepresentable {
    let url: URL
    let position: FolderPDFPosition?
    let search: FolderPDFSearch
    var jump: FolderPDFJump? = nil
    let onPositionChange: (FolderPDFPosition) -> Void

    func makeCoordinator() -> Coordinator {
        Coordinator(position: position, search: search, jump: jump, onPositionChange: onPositionChange)
    }

    func makeNSView(context: Context) -> NSView {
        guard let document = PDFDocument(url: url), !document.isLocked, document.pageCount > 0 else {
            return NSHostingView(rootView: VStack(spacing: 12) {
                Label(words("Couldn’t preview this PDF", "无法预览这份 PDF"), systemImage: "doc.text")
                Button(words("Open in Default App", "用默认应用打开")) { NSWorkspace.shared.open(url) }
            }.frame(maxWidth: .infinity, maxHeight: .infinity))
        }
        let coordinator = context.coordinator
        document.delegate = coordinator
        let view = PageView()
        view.displayMode = .singlePageContinuous
        view.autoScales = true
        view.document = document
        coordinator.attachSearch(to: view)
        coordinator.translation = context.environment.readerTranslation
        coordinator.onConnect = { [weak coordinator, weak view] in
            guard let view, let coordinator, coordinator.isAttached(to: view) else { return }
            let title = document.documentAttributes?[PDFDocumentAttribute.titleAttribute] as? String ?? ""
            let page = PDFTranslationPage(view)
            search.connect(to: view)
            search.observe(page)
            coordinator.translation?.show(page, of: .init(
                id: url.path, title: title.isEmpty ? url.deletingPathExtension().lastPathComponent : title))
        }
        view.onLayout = { [weak coordinator, weak view] in
            if let view { coordinator?.connect(to: view) }
        }
        return view
    }

    func updateNSView(_ view: NSView, context: Context) {
        context.coordinator.onPositionChange = onPositionChange
        if let jump {
            context.coordinator.applyJump(jump, in: view as? PDFView)
        }
    }

    static func dismantleNSView(_ view: NSView, coordinator: Coordinator) {
        (view as? PageView)?.onLayout = nil
        coordinator.translation?.hide(view)
        coordinator.stopObserving(view as? PageView)
    }

    @MainActor
    final class Coordinator: NSObject, PDFDocumentDelegate {
        weak var translation: ReaderTranslation?
        /// Called once the view is laid out and at its place.
        var onConnect: (() -> Void)?
        var onPositionChange: (FolderPDFPosition) -> Void
        private let startingPosition: FolderPDFPosition?
        private let search: FolderPDFSearch
        private var pendingJump: FolderPDFJump?
        private var lastJumpID: UUID?
        private weak var view: PDFView?
        private weak var clip: NSClipView?
        private var previousPosition: FolderPDFPosition?

        init(position: FolderPDFPosition?, search: FolderPDFSearch, jump: FolderPDFJump? = nil,
             onPositionChange: @escaping (FolderPDFPosition) -> Void) {
            startingPosition = position
            self.search = search
            pendingJump = jump
            self.onPositionChange = onPositionChange
        }

        nonisolated func classForPage() -> AnyClass { TranslatedPDFPage.self }

        func isAttached(to view: PDFView) -> Bool { self.view === view }

        func attachSearch(to view: PDFView) {
            self.view = view
            Task { [weak self, weak view] in
                guard let self, let view, self.view === view else { return }
                search.connect(to: view)
            }
        }

        func connect(to view: PDFView) {
            guard clip == nil, view.window != nil, view.bounds.height > 0,
                  let scroll = view.documentView?.enclosingScrollView else { return }
            let clip = scroll.contentView
            self.clip = clip
            if let jump = pendingJump {
                pendingJump = nil
                navigate(to: jump, in: view)
            } else if let position = startingPosition, position.x.isFinite, position.y.isFinite,
                      let document = view.document, (0..<document.pageCount).contains(position.page),
                      let page = document.page(at: position.page) {
                view.go(to: PDFDestination(page: page, at: NSPoint(x: position.x, y: position.y)))
            }
            previousPosition = currentPosition()
            clip.postsBoundsChangedNotifications = true
            NotificationCenter.default.addObserver(self, selector: #selector(boundsChanged(_:)),
                                                   name: NSView.boundsDidChangeNotification, object: clip)
            // SwiftUI is laying out its views, when nothing may be published.
            Task { onConnect?() }
        }

        func applyJump(_ jump: FolderPDFJump, in targetView: PDFView?) {
            guard jump.id != lastJumpID else { return }
            // A jump may work before we can observe the scroll view. Keep it
            // for the first layout so restoring the saved position cannot override it.
            if clip == nil { pendingJump = jump }
            if let view = targetView ?? self.view { navigate(to: jump, in: view) }
        }

        private func navigate(to jump: FolderPDFJump, in view: PDFView) {
            guard let document = view.document,
                  (0..<document.pageCount).contains(jump.page),
                  let page = document.page(at: jump.page) else { return }
            lastJumpID = jump.id
            if let quote = jump.quote?.trimmingCharacters(in: .whitespacesAndNewlines), quote.count >= 4 {
                let needle = String(quote.prefix(36))
                let hits = document.findString(needle, withOptions: .caseInsensitive)
                if let onPage = hits.first(where: { $0.pages.contains(page) }) {
                    view.setCurrentSelection(onPage, animate: true)
                    view.go(to: onPage)
                    return
                }
            }
            view.go(to: page)
        }

        private func currentPosition() -> FolderPDFPosition? {
            guard let view, let document = view.document, let destination = view.currentDestination,
                  let page = destination.page, destination.point.x.isFinite, destination.point.y.isFinite else { return nil }
            let number = document.index(for: page)
            guard (0..<document.pageCount).contains(number) else { return nil }
            return FolderPDFPosition(page: number, x: destination.point.x, y: destination.point.y)
        }

        @objc private func boundsChanged(_ notification: Notification) {
            guard let position = currentPosition() else { return }
            if let previousPosition, previousPosition.page == position.page,
               abs(previousPosition.x - position.x) < 2, abs(previousPosition.y - position.y) < 2 { return }
            previousPosition = position
            onPositionChange(position)
        }

        func stopObserving(_ pageView: PDFView?) {
            NotificationCenter.default.removeObserver(self)
            clip = nil
            view = nil
            // SwiftUI may dismantle the old PDF while applying a new view tree.
            if let pageView {
                Task {
                    search.disconnect(from: pageView)
                    // Release PDFKit's pending layout and selection work too.
                    // Otherwise a PDF closed mid-translation can outlive its tab.
                    pageView.document = nil
                }
            }
        }
    }

    private final class PageView: PDFView {
        var onLayout: (() -> Void)?

        override func layout() {
            super.layout()
            onLayout?()
        }
    }
}

@MainActor
final class FolderTextActions: ObservableObject {
    fileprivate weak var view: NSTextView?

    func find() {
        guard let view else { return }
        view.window?.makeFirstResponder(view)
        let item = NSMenuItem()
        item.tag = NSTextFinder.Action.showFindInterface.rawValue
        view.performTextFinderAction(item)
    }
}

struct FolderTextReader: NSViewRepresentable {
    let text: String
    let position: Double?
    let searchRequest: FolderSearchRequest?
    let onPositionChange: (Double) -> Void
    var actions: FolderTextActions? = nil
    var typography = ReaderTypographyPreferences()

    nonisolated static func read(_ url: URL) throws -> String? {
        let values = try url.resourceValues(forKeys: [.fileSizeKey, .isRegularFileKey])
        guard values.isRegularFile == true, (values.fileSize ?? Int.max) <= 2 * 1024 * 1024 else { return nil }
        try Task.checkCancellation()
        let data = try Data(contentsOf: url, options: .mappedIfSafe)
        if let value = String(data: data, encoding: .utf8) { return value }
        if data.starts(with: [0xFF, 0xFE]) || data.starts(with: [0xFE, 0xFF]) {
            return String(data: data, encoding: .utf16)
        }
        return nil
    }

    func makeCoordinator() -> Coordinator {
        Coordinator(position: position, searchRequest: searchRequest, onPositionChange: onPositionChange)
    }

    func makeNSView(context: Context) -> NSScrollView {
        let scroll = TextScrollView()
        scroll.hasVerticalScroller = true
        scroll.autohidesScrollers = true
        scroll.drawsBackground = true
        scroll.backgroundColor = .textBackgroundColor

        let textView = NSTextView(frame: NSRect(origin: .zero, size: scroll.contentSize))
        textView.isEditable = false
        textView.isRichText = false
        textView.isVerticallyResizable = true
        textView.isHorizontallyResizable = false
        textView.autoresizingMask = [.width]
        textView.textContainer?.widthTracksTextView = true
        textView.textContainer?.containerSize = NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude)
        textView.textContainerInset = NSSize(width: 26, height: 22)
        textView.textColor = .labelColor
        textView.drawsBackground = false
        textView.string = text
        if let actions {
            textView.usesFindBar = true
            actions.view = textView
        }
        scroll.documentView = textView

        let coordinator = context.coordinator
        coordinator.updateTypography(typography.value, in: scroll)
        scroll.onLayout = { [weak coordinator, weak scroll] in
            if let scroll { coordinator?.connect(to: scroll) }
        }
        return scroll
    }

    func updateNSView(_ view: NSScrollView, context: Context) {
        context.coordinator.onPositionChange = onPositionChange
        context.coordinator.updateTypography(typography.value, in: view)
        context.coordinator.updateSearch(searchRequest)
    }

    static func dismantleNSView(_ view: NSScrollView, coordinator: Coordinator) {
        (view as? TextScrollView)?.onLayout = nil
        coordinator.stopObserving()
    }

    @MainActor
    final class Coordinator: NSObject {
        var onPositionChange: (Double) -> Void
        private let startingPosition: Double?
        private var searchRequest: FolderSearchRequest?
        private weak var scroll: NSScrollView?
        private var previousOffset: CGFloat = 0
        private var typography: ReaderTypography?

        init(position: Double?, searchRequest: FolderSearchRequest?, onPositionChange: @escaping (Double) -> Void) {
            startingPosition = position
            self.searchRequest = searchRequest
            self.onPositionChange = onPositionChange
        }

        func connect(to scroll: NSScrollView) {
            guard self.scroll == nil, scroll.window != nil, scroll.contentSize.height > 0,
                  let textView = scroll.documentView as? NSTextView else { return }
            self.scroll = scroll
            let clip = scroll.contentView
            if let container = textView.textContainer {
                textView.layoutManager?.ensureLayout(for: container)
                textView.sizeToFit()
            }
            let maxOffset = max(0, clip.documentRect.height - clip.bounds.height)
            if let position = startingPosition, position.isFinite, maxOffset > 0 {
                clip.scroll(to: NSPoint(x: 0, y: min(1, max(0, position)) * maxOffset))
                scroll.reflectScrolledClipView(clip)
            }
            previousOffset = clip.bounds.minY
            clip.postsBoundsChangedNotifications = true
            NotificationCenter.default.addObserver(self, selector: #selector(boundsChanged(_:)),
                                                   name: NSView.boundsDidChangeNotification, object: clip)
            revealSearchResult()
        }

        func updateSearch(_ request: FolderSearchRequest?) {
            guard searchRequest?.id != request?.id else { return }
            searchRequest = request
            revealSearchResult()
        }

        func updateTypography(_ typography: ReaderTypography, in scroll: NSScrollView) {
            guard self.typography != typography, let view = scroll.documentView as? NSTextView,
                  let storage = view.textStorage else { return }
            self.typography = typography
            let font = typography.font
            let paragraph = NSMutableParagraphStyle()
            paragraph.minimumLineHeight = CGFloat(typography.size) * typography.lineHeight
            view.font = font
            view.defaultParagraphStyle = paragraph
            storage.addAttribute(.paragraphStyle, value: paragraph, range: NSRange(location: 0, length: storage.length))
        }

        private func revealSearchResult() {
            guard let hit = searchRequest?.hit, let view = scroll?.documentView as? NSTextView,
                  let range = hit.range(in: view.string) else { return }
            view.scrollRangeToVisible(range)
            view.showFindIndicator(for: range)
        }

        @objc private func boundsChanged(_ notification: Notification) {
            guard let scroll else { return }
            let clip = scroll.contentView
            let maxOffset = max(0, clip.documentRect.height - clip.bounds.height)
            guard maxOffset > 0 else { return }
            let offset = min(maxOffset, max(0, clip.bounds.minY))
            guard offset != previousOffset,
                  offset == 0 || offset == maxOffset || abs(offset - previousOffset) >= 2 else { return }
            previousOffset = offset
            onPositionChange(offset / maxOffset)
        }

        func stopObserving() {
            NotificationCenter.default.removeObserver(self)
            scroll = nil
        }
    }

    private final class TextScrollView: NSScrollView {
        var onLayout: (() -> Void)?

        override func layout() {
            super.layout()
            onLayout?()
        }
    }
}
