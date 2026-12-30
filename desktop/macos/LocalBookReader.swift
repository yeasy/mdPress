import AppKit
import SwiftUI
import WebKit

enum ReadingZoom {
    static let minimum = 0.85
    static let normal = 1.0
    static let maximum = 1.5
    static let levels = [minimum, normal, 1.15, 1.3, maximum]
}

/// A picture of the page a rebuilt book replaces. It stays under the new
/// reader, which fades in over it once it shows the same place, so a refresh
/// reads as one page settling instead of a blank flash and a jump.
@MainActor
final class ReaderCurtain: ObservableObject {
    @Published fileprivate(set) var image: NSImage?
    private var expiry: Task<Void, Never>?

    fileprivate func hold(_ image: NSImage) {
        self.image = image
        expiry?.cancel()
        // A reader that never appears must not leave an old page behind. It
        // outlasts the reader's own wait for a page that never arrives.
        expiry = Task { [weak self] in
            try? await Task.sleep(for: .seconds(10))
            guard !Task.isCancelled else { return }
            self?.lift()
        }
    }

    fileprivate func lift() {
        expiry?.cancel()
        expiry = nil
        if image != nil { image = nil }
    }
}

struct ReaderCurtainView: View {
    @ObservedObject var curtain: ReaderCurtain

    var body: some View {
        if let image = curtain.image {
            Image(nsImage: image)
                .resizable()
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .accessibilityHidden(true)
        }
    }
}

@MainActor
final class ReaderActions: ObservableObject {
    weak var webView: WKWebView?
    let curtain = ReaderCurtain()
    /// The web page of a book just put away, or of one about to open.
    private var spare: ReaderWebPage?
    private var spareExpiry: Task<Void, Never>?
    fileprivate weak var navigation: LocalBookReader.Navigation?
    @Published fileprivate(set) var inlineEditStatus = ReaderInlineEditStatus()

    /// Whether the chapter shown would gain from two facing pages, and has room for them.
    func invitesTwoPages() async -> Bool {
        guard let webView, !webView.isLoading, !inlineEditStatus.isActive else { return false }
        let answer = try? await webView.callAsyncJavaScript("return !!window.mdpress?.pages?.inviting", arguments: [:],
                                                           in: nil, contentWorld: .page)
        return answer as? Bool == true
    }

    /// Starts to load a book's page before the window is arranged for it. That
    /// keeps the app busy, so this waits a moment for WebKit to have the page
    /// and go on by itself. The book before gives up its web page for this and
    /// stays in view until the next one arrives.
    func openAhead(_ directory: URL, at position: ReadingPosition?, in window: NSWindow?) async {
        if let page = navigation?.release() { keepSpare(page) }
        if spare?.hasNotes != true {
            let size = window?.contentView?.bounds.size ?? NSSize(width: 900, height: 800)
            keepSpare(ReaderWebPage(hasNotes: true, size: size))
        }
        guard let spare else { return }
        let pages = ReaderPages(directory)
        spare.load(pages.chapter(at: position) ?? pages.cover, of: pages)
        // A new web view has a process to start first, which takes longer.
        guard spare.view.window != nil else { return }
        for _ in 0..<15 where !pages.hasAnswered { try? await Task.sleep(for: .milliseconds(2)) }
    }

    fileprivate func keepSpare(_ page: ReaderWebPage) {
        dropSpare()
        spare = page
        // With no other book to show, its memory is worth more.
        spareExpiry = Task { [weak self] in
            try? await Task.sleep(for: .seconds(3))
            if !Task.isCancelled { self?.dropSpare() }
        }
    }

    private func dropSpare() {
        spareExpiry?.cancel()
        spare?.view.removeFromSuperview()
        spare = nil
    }

    fileprivate func takeSpare(hasNotes: Bool) -> ReaderWebPage? {
        guard let page = spare, page.hasNotes == hasNotes else {
            dropSpare()
            return nil
        }
        spareExpiry?.cancel()
        spare = nil
        return page
    }

    /// Reported on every inline keystroke; publishing an equal status would
    /// redraw the whole window for nothing.
    fileprivate func report(_ status: ReaderInlineEditStatus) {
        if inlineEditStatus != status { inlineEditStatus = status }
    }
    /// The passage selected in the book. It changes as the page scrolls, so
    /// it publishes on its own object; this object changes only when a
    /// selection appears or goes away.
    let selectionState = ReaderSelectionState()
    var textSelection: ReaderTextSelection? { selectionState.selection }
    var onAutomaticSave: (() -> Void)?

    var hasInlineEdit: Bool { inlineEditStatus.isActive }

    func setInlineAutosave(_ enabled: Bool) { navigation?.setInlineAutosave(enabled) }
    func saveInlineEdit() async -> Bool { await navigation?.saveInlineEdit() ?? true }
    func finishInlineEditing() async -> Bool { await navigation?.finishInlineEditing() ?? true }
    func inlineSourceDidChange(_ source: String, automaticallyReload: Bool = true) async -> Bool {
        await navigation?.inlineSourceDidChange(source, automaticallyReload: automaticallyReload) ?? false
    }

    /// Asks the selection menu to act, as the Edit menu does.
    func requestSelectionAction(_ action: ReaderSelectionAction) {
        guard textSelection != nil else { return }
        selectionState.request = action
    }

    /// Shows the system dictionary panel for the selection, as Force Click does.
    func lookUp(_ selection: ReaderTextSelection) {
        guard let webView else { return }
        let size = max(11, min(40, selection.rect.height * 0.8))
        let text = NSAttributedString(string: selection.text, attributes: [.font: NSFont.systemFont(ofSize: size)])
        let y = webView.isFlipped ? selection.baseline.y : webView.bounds.height - selection.baseline.y
        webView.showDefinition(for: text, at: NSPoint(x: selection.baseline.x, y: y))
    }

    fileprivate func selectionChanged(_ selection: ReaderTextSelection?, reason: String? = nil) {
        guard selectionState.selection != selection else { return }
        if (selectionState.selection == nil) != (selection == nil) {
            objectWillChange.send()
            if let selection {
                AppLog.detail(.selection, "Selected \(selection.isWord ? "a word" : "a passage"), \(selection.text.count) characters")
            } else {
                AppLog.detail(.selection, "Selection cleared: \(reason ?? "page changed")")
            }
        }
        selectionState.selection = selection
    }

    func findInBook(toggle: Bool = false) {
        guard let webView else { return }
        webView.window?.makeFirstResponder(webView)
        webView.callAsyncJavaScript("window.__mdpressFindInBook?.(toggle)", arguments: ["toggle": toggle],
                                    in: nil, in: .page, completionHandler: nil)
    }

    /// Takes a picture of the page on screen, to keep it showing while a
    /// rebuilt book loads in a new reader.
    func pictureOfPage() async -> NSImage? {
        guard let webView, webView.window != nil, !webView.isLoading, webView.alphaValue > 0,
              webView.bounds.width > 0, webView.bounds.height > 0 else { return nil }
        let configuration = WKSnapshotConfiguration()
        configuration.afterScreenUpdates = false
        return await withCheckedContinuation { continuation in
            webView.takeSnapshot(with: configuration) { image, _ in continuation.resume(returning: image) }
        }
    }

    /// Shows a rebuilt book in the reader already open, keeping the reader's
    /// place. Returns that place, or nil with the old pages still shown when
    /// the book needs a new reader.
    func showRebuilt(_ directory: URL) async -> ReadingPosition? {
        guard let webView, let navigation else { return nil }
        return await navigation.showRebuilt(directory, in: webView)
    }

    /// Keeps this picture under the next reader until it has drawn its page.
    func holdPage(_ image: NSImage?) {
        if let image { curtain.hold(image) } else { curtain.lift() }
    }

    func captureBookmarkPosition() async -> ReadingPosition? {
        await withCheckedContinuation { continuation in
            capturePosition(includePassage: true) { continuation.resume(returning: $0) }
        }
    }

    func captureMarkdownSource() async -> String? {
        guard let view = webView, !view.isLoading else { return nil }
        let page = view.url
        let source = try? await view.callAsyncJavaScript(
            "return document.querySelector('#main-content > [data-reader-chapter]')?.dataset.readerSource ?? null",
            arguments: [:], in: nil, contentWorld: ReaderPositionBridge.world)
        guard webView === view, !view.isLoading, view.url == page else { return nil }
        return source as? String
    }

    func captureNoteTarget() async -> ReaderNoteTarget? {
        guard let webView, let navigation else { return nil }
        return await navigation.captureNoteTarget(in: webView)
    }

    func navigate(to note: ReaderNoteTarget, completion: @escaping (Bool, Bool) -> Void) {
        guard let view = webView, let navigation else { completion(false, false); return }
        navigation.navigate(to: note.position, in: view) { [weak self, weak view] opened in
            guard opened, let view, self?.webView === view else { completion(false, false); return }
            view.window?.makeFirstResponder(view)
            view.callAsyncJavaScript("return window.__mdpressRevealNote?.(note)",
                                     arguments: ["note": ReaderNoteBridge.arguments(note)], in: nil,
                                     in: ReaderPositionBridge.world) { result in
                completion(true, (try? result.get()) as? Bool == true)
            }
        }
    }

    func capturePosition(includePassage: Bool = false, _ completion: @escaping (ReadingPosition?) -> Void) {
        guard let webView, let navigation else {
            completion(nil)
            return
        }
        navigation.capturePosition(in: webView, includePassage: includePassage, completion)
    }

    func navigate(to position: ReadingPosition, completion: @escaping (Bool) -> Void) {
        guard let webView, let navigation else {
            completion(false)
            return
        }
        navigation.navigate(to: position, in: webView, completion: completion)
    }
}

struct LocalBookReader: NSViewRepresentable {
    let directory: URL
    let actions: ReaderActions
    private let position: ReadingPosition?
    private let searchRequest: FolderSearchRequest?
    private let notes: [ReaderNote]?
    private let onProjectLink: ((String, String?) -> Void)?
    private let onEdit: ((ReaderEditTarget) -> Void)?
    private let inlineEdits: ReaderInlineEditSession?
    private let chapterForLink: ((String, String) -> String?)?
    private let openExternalLink: (URL) -> Void
    private let offersSampleCopy: Bool
    private let translatedBook: ReaderTranslation.Book?
    private let onPositionChange: (ReadingPosition) -> Void
    @AppStorage("readerZoom") private var zoom = ReadingZoom.normal
    @AppStorage(ReaderAppearance.preference) private var appearance: ReaderAppearance = .system
    @AppStorage(ReaderPageLayout.twoPagesPreference) private var twoPages = false
    @AppStorage(ReaderPageLayout.lineNumbersPreference) private var numbersLines = false
    @AppStorage(ReaderAccent.preference) private var accent: ReaderAccent = .book
    private var typography = ReaderTypographyPreferences()

    init(directory: URL, actions: ReaderActions, position: ReadingPosition? = nil, searchRequest: FolderSearchRequest? = nil,
         notes: [ReaderNote]? = nil,
         onProjectLink: ((String, String?) -> Void)? = nil,
         onEdit: ((ReaderEditTarget) -> Void)? = nil,
         inlineEdits: ReaderInlineEditSession? = nil,
         chapterForLink: ((String, String) -> String?)? = nil,
         openExternalLink: @escaping (URL) -> Void = { NSWorkspace.shared.open($0) },
         offersSampleCopy: Bool = false,
         translatedBook: ReaderTranslation.Book? = nil,
         onPositionChange: @escaping (ReadingPosition) -> Void = { _ in }) {
        self.directory = directory
        self.actions = actions
        self.position = position
        self.searchRequest = searchRequest
        self.notes = notes
        self.onProjectLink = onProjectLink
        self.onEdit = onEdit
        self.inlineEdits = inlineEdits
        self.chapterForLink = chapterForLink
        self.openExternalLink = openExternalLink
        self.offersSampleCopy = offersSampleCopy
        self.translatedBook = translatedBook
        self.onPositionChange = onPositionChange
    }

    func makeCoordinator() -> Navigation {
        Navigation(self)
    }

    func makeNSView(context: Context) -> ReaderPageHost {
        let page = actions.takeSpare(hasNotes: notes != nil) ?? ReaderWebPage(hasNotes: notes != nil, size: .zero)
        page.host.pages = context.coordinator.pages
        page.host.reader = context.coordinator
        context.coordinator.page = page
        context.coordinator.translation = context.environment.readerTranslation
        let view = page.view
        actions.webView = view
        actions.navigation = context.coordinator
        view.navigationDelegate = context.coordinator
        // Show the page once it is drawn at the reader's place, not while it
        // is blank or still at the top of the chapter.
        view.alphaValue = 0
        context.coordinator.revealWhenReady(view)
        context.coordinator.openBook(at: position, in: view, ahead: page.takeAhead())
        return ReaderPageHost(view)
    }

    static func dismantleNSView(_ host: ReaderPageHost, coordinator: Navigation) {
        let actions = coordinator.actions
        guard let page = coordinator.release() else { return }
        // It waits unseen in the same window: whenever a used web view comes
        // back to a window, WebKit holds up the app until the page has drawn.
        page.view.alphaValue = 0
        host.window?.contentView?.addSubview(page.view, positioned: .below, relativeTo: nil)
        actions?.keepSpare(page)
    }

    func updateNSView(_ host: ReaderPageHost, context: Context) {
        // The next book may have the web page already.
        guard let view = context.coordinator.page?.view else { return }
        context.coordinator.update(self)
        // The text alone is enlarged; its margins and pictures stay as they are.
        var type = typography.value
        type.textScale = ReadingZoom.levels.contains(zoom) ? zoom : ReadingZoom.normal
        context.coordinator.updateTypography(type, in: view)
        context.coordinator.updateAppearance(appearance, accent: accent, twoPages: twoPages, numbersLines: numbersLines, in: view)
        context.coordinator.updateSearch(searchRequest, in: view)
        context.coordinator.updateNotes(notes, in: view)
    }

    final class Navigation: NSObject, WKNavigationDelegate, WKScriptMessageHandler, WKScriptMessageHandlerWithReply {
        static let turnRequest = "mdpressTurnPage"
        let pages: ReaderPages
        fileprivate var page: ReaderWebPage?
        private var directory: URL { pages.directory }
        private var appearance: ReaderAppearance
        private var accent: ReaderAccent
        private var twoPages: Bool
        private var numbersLines: Bool
        private var typography: ReaderTypography?
        fileprivate private(set) weak var actions: ReaderActions?
        private var onProjectLink: ((String, String?) -> Void)?
        private var onEdit: ((ReaderEditTarget) -> Void)?
        private var inlineEdits: ReaderInlineEditSession?
        private var chapterForLink: ((String, String) -> String?)?
        private var openExternalLink: (URL) -> Void
        private let offersSampleCopy: Bool
        private var translatedBook: ReaderTranslation.Book?
        weak var translation: ReaderTranslation?
        private var onPositionChange: (ReadingPosition) -> Void
        private var destination: Destination?
        private var positionSession: String?
        /// The chapter the app asked the page to turn to.
        private var requestedTurn: RequestedTurn?
        /// The session of the page about to replace the one on screen.
        private var nextSession: String?
        private var searchRequest: FolderSearchRequest?
        private var notes: [ReaderNote]?
        private var inlineFallback: ReaderEditTarget?
        private var inlineTask: Task<Void, Never>?
        private var inlineComposing = false
        private var inlineValid = true
        private var pendingInlineDiskChange: (source: String, automaticallyReload: Bool)?
        private var inlineReloadSource: String?
        private var revealFallback: Task<Void, Never>?
        private var isRevealed = false
        private var hasEditor = false
        /// The book's first page until it starts to load. What the web view
        /// reports before that is about the book it showed last.
        private var opening: WKNavigation?
        /// Whether the page's process ended, so that no other book uses it.
        private var isGone = false

        private struct Destination {
            let navigation: WKNavigation
            let position: ReadingPosition
            let completion: ((Bool) -> Void)?
        }

        private final class RequestedTurn {
            let address: URL
            let position: ReadingPosition?
            var completion: ((Bool) -> Void)?

            init(address: URL, position: ReadingPosition?, completion: ((Bool) -> Void)?) {
                self.address = address
                self.position = position
                self.completion = completion
            }

            func finish(_ opened: Bool) {
                let completion = completion
                self.completion = nil
                completion?(opened)
            }
        }

        init(_ reader: LocalBookReader) {
            pages = ReaderPages(reader.directory)
            appearance = reader.appearance
            accent = reader.accent
            twoPages = reader.twoPages
            numbersLines = reader.numbersLines
            actions = reader.actions
            searchRequest = reader.searchRequest
            notes = reader.notes
            onProjectLink = reader.onProjectLink
            onEdit = reader.onEdit
            inlineEdits = reader.inlineEdits
            chapterForLink = reader.chapterForLink
            openExternalLink = reader.openExternalLink
            offersSampleCopy = reader.offersSampleCopy
            translatedBook = reader.translatedBook
            onPositionChange = reader.onPositionChange
        }

        /// A rebuilt book keeps its reader but comes with a new editing session.
        func update(_ reader: LocalBookReader) {
            guard reader.directory.resolvingSymlinksInPath() == directory else { return }
            onProjectLink = reader.onProjectLink
            onEdit = reader.onEdit
            inlineEdits = reader.inlineEdits
            chapterForLink = reader.chapterForLink
            openExternalLink = reader.openExternalLink
            translatedBook = reader.translatedBook
            onPositionChange = reader.onPositionChange
        }

        func revealWhenReady(_ view: WKWebView) {
            // Starting WebKit can take seconds on a cold Mac. Until the page
            // arrives there is nothing to show, so only a page that never
            // arrives waits this long.
            revealAfter(.seconds(8), view)
        }

        /// Shows the page after this long even if it has not finished loading.
        private func revealAfter(_ delay: Duration, _ view: WKWebView) {
            guard !isRevealed else { return }
            revealFallback?.cancel()
            revealFallback = Task { @MainActor [weak self, weak view] in
                try? await Task.sleep(for: delay)
                guard !Task.isCancelled, let self, let view else { return }
                reveal(view)
            }
        }

        func stopRevealing() {
            revealFallback?.cancel()
            revealFallback = nil
        }

        private func reveal(_ view: WKWebView) {
            guard !isRevealed else { return }
            isRevealed = true
            stopRevealing()
            // Only over a picture of the page before is there something to
            // fade from. Any other page is ready to read, so it shows at once.
            guard let curtain = actions?.curtain, curtain.image != nil, view.window != nil,
                  !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion else {
                view.alphaValue = 1
                actions?.curtain.lift()
                return
            }
            NSAnimationContext.runAnimationGroup { context in
                context.duration = 0.16
                context.timingFunction = CAMediaTimingFunction(name: .easeOut)
                view.animator().alphaValue = 1
            } completionHandler: {
                Task { @MainActor in curtain.lift() }
            }
        }

        func openBook(at position: ReadingPosition?, in view: WKWebView, ahead: ReaderWebPage.Ahead? = nil) {
            let chapter = pages.chapter(at: position)
            let page = chapter ?? pages.cover
            let loading = ahead.flatMap { $0.page == page ? $0 : nil }
            let navigation = loading?.navigation ?? load(page, in: view)
            if loading?.hasStarted != true { opening = navigation }
            if let position, chapter != nil, let navigation {
                destination = Destination(navigation: navigation, position: position, completion: nil)
            }
            // Catch up on what the page has done so far.
            guard let loading, let navigation else { return }
            if loading.hasCommitted { webView(view, didCommit: navigation) }
            if loading.hasFinished { webView(view, didFinish: navigation) }
            if let error = loading.error { webView(view, didFail: navigation, withError: error) }
        }

        private func load(_ page: URL, in view: WKWebView) -> WKNavigation? {
            pages.address(of: page).flatMap { view.load(URLRequest(url: $0)) }
        }

        func navigate(to position: ReadingPosition, in view: WKWebView, completion: @escaping (Bool) -> Void) {
            if inlineEdits?.token != nil {
                Task { [weak self, weak view] in
                    guard let self, let view, await finishInlineEditing() else { completion(false); return }
                    navigate(to: position, in: view, completion: completion)
                }
                return
            }
            guard actions?.webView === view, let chapter = pages.chapter(at: position) else {
                completion(false)
                return
            }
            cancelDestination()
            if let session = positionSession, !view.isLoading,
               view.url.flatMap(pages.file(at:)) == chapter.resolvingSymlinksInPath() {
                view.callAsyncJavaScript(
                    "return window.__mdpressJumpPosition?.(session, saved)",
                    arguments: ["session": session, "saved": ReaderPositionBridge.restorationArguments(position)],
                    in: nil, in: ReaderPositionBridge.world,
                    completionHandler: { result in completion((try? result.get()) as? Bool == true) }
                )
            } else if positionSession != nil, !view.isLoading, let address = pages.address(of: chapter) {
                let turn = RequestedTurn(address: address, position: position, completion: completion)
                Task { [weak self, weak view] in
                    guard let self, let view, requestedTurn === turn,
                          !(await self.turn(turn, in: view)), requestedTurn === turn else { return }
                    requestedTurn = nil
                    open(chapter, at: position, in: view, completion: turn.finish)
                }
                requestedTurn = turn
            } else {
                open(chapter, at: position, in: view, completion: completion)
            }
        }

        private func open(_ chapter: URL, at position: ReadingPosition, in view: WKWebView,
                          completion: @escaping (Bool) -> Void) {
            if let navigation = load(chapter, in: view) {
                destination = Destination(navigation: navigation, position: position, completion: completion)
            } else {
                completion(false)
            }
        }

        /// Asks the page to swap its text for another chapter's. Returns false
        /// when it cannot, so that the chapter has to load as a new document.
        private func turn(_ turn: RequestedTurn, in view: WKWebView, rebuilt: Bool = false) async -> Bool {
            var agreed: Any = false
            if !rebuilt, inlineEdits?.token == nil, pages.file(at: turn.address) != nil {
                // Nothing on the page has to be saved first, so it need not ask.
                startTurn(to: turn.address, requested: turn, in: view)
                agreed = answer(to: turn)
            }
            let turned = try? await view.callAsyncJavaScript(
                rebuilt ? "return await window.__mdpressShowRebuilt?.()" : "return await window.__mdpressTurnPage?.(address, agreed)",
                arguments: ["address": turn.address.absoluteString, "agreed": agreed], in: nil, contentWorld: .page)
            guard turned as? Bool == true else { return false }
            if requestedTurn === turn { requestedTurn = nil }
            let shown = try? await view.callAsyncJavaScript("return await window.__mdpressTurned?.()", arguments: [:],
                                                            in: nil, contentWorld: ReaderPositionBridge.world)
            turn.finish(shown as? Bool == true)
            return true
        }

        /// The page is about to swap its text, on its own account or because
        /// the app asked. Hands it what a newly loaded page would be told.
        private func prepareTurn(to address: URL, asked: Bool, in view: WKWebView) async -> Bool {
            guard actions?.webView === view, pages.file(at: address) != nil, await finishInlineEditing() else { return false }
            let requested = asked ? requestedTurn : nil
            if asked {
                // The app has asked for another chapter since.
                guard requested?.address == address else { return false }
            } else {
                // A reader who chose another chapter meanwhile goes there.
                cancelRequestedTurn()
            }
            startTurn(to: address, requested: requested, in: view)
            return true
        }

        /// "place" when the reader goes to a place of their own on the next page.
        private func answer(to turn: RequestedTurn?) -> Any {
            turn?.position?.isChapterStart == false || searchRequest != nil ? "place" : true
        }

        private func startTurn(to address: URL, requested: RequestedTurn?, in view: WKWebView) {
            if let chapter = chapter(at: address) { translation?.expect(chapter) }
            let session = UUID().uuidString
            var arguments = startArguments(session: session, position: requested?.position)
            arguments["address"] = address.absoluteString
            // The page gets this before the answer to its question, so there is
            // no need to wait for word that it arrived.
            view.callAsyncJavaScript(
                "window.__mdpressPrepareTurn(address, session, saved, hit, clickDelay, inline)",
                arguments: arguments, in: nil, in: ReaderPositionBridge.world,
                completionHandler: { [weak self, weak view] result in
                    guard case .failure = result, let self, let view, nextSession == session,
                          actions?.webView === view else { return }
                    nextSession = nil
                    cancelRequestedTurn()
                    view.load(URLRequest(url: address))
                }
            )
            nextSession = session
        }

        func showRebuilt(_ directory: URL, in view: WKWebView) async -> ReadingPosition? {
            guard actions?.webView === view, positionSession != nil, !view.isLoading, requestedTurn == nil,
                  inlineEdits?.token == nil, let address = view.url, pages.file(at: address) != nil,
                  let position = await withCheckedContinuation({ done in
                      capturePosition(in: view, includePassage: true) { done.resume(returning: $0) }
                  }), actions?.webView === view, view.url == address, requestedTurn == nil else { return nil }
            let previous = self.directory
            pages.replaceDirectory(with: directory)
            let turn = RequestedTurn(address: address, position: position, completion: nil)
            requestedTurn = turn
            if await self.turn(turn, in: view, rebuilt: true) { return position }
            if requestedTurn === turn { requestedTurn = nil }
            pages.replaceDirectory(with: previous)
            return nil
        }

        /// The first word from a swapped page: it is the one on screen now.
        private func adoptTurnedPage(_ session: Any?) {
            guard let nextSession, session as? String == nextSession else { return }
            positionSession = nextSession
            self.nextSession = nil
            actions?.selectionChanged(nil)
        }

        private func startArguments(session: String, position: ReadingPosition?) -> [String: Any] {
            let inline: Any
            if let inlineEdits {
                var settings = ReaderInlineEditBridge.labels
                settings["autosave"] = inlineEdits.autosaveEnabled
                inline = settings
            } else if offersSampleCopy {
                inline = ReaderInlineEditBridge.sampleLabels
            } else {
                inline = NSNull()
            }
            // A new page is at its start already. Going there would lay out the
            // whole chapter before any of it shows.
            let place = position?.isChapterStart == true ? nil : position
            return ["session": session, "saved": ReaderPositionBridge.restorationArguments(place),
                    "hit": ReaderPositionBridge.searchArguments(searchRequest),
                    "clickDelay": inlineEdits != nil ? 1 : (onEdit == nil ? 0 : NSEvent.doubleClickInterval * 1000),
                    "inline": inline]
        }

        /// Gives up the web page, for another book unless it is broken.
        fileprivate func release() -> ReaderWebPage? {
            guard let page else { return nil }
            positionSession = nil
            cancelDestination()
            if actions?.webView === page.view {
                preserveInlineDraft()
                actions?.webView = nil
                actions?.navigation = nil
            }
            actions = nil
            self.page = nil
            stopRevealing()
            translation?.hide(page.view)
            page.view.stopLoading()
            page.view.navigationDelegate = nil
            page.host.reader = nil
            page.view.forgetKeys()
            return isGone ? nil : page
        }

        func capturePosition(in view: WKWebView, includePassage: Bool, _ completion: @escaping (ReadingPosition?) -> Void) {
            guard actions?.webView === view, positionSession != nil else {
                completion(nil)
                return
            }
            view.callAsyncJavaScript(
                "return window.__mdpressCapturePosition?.(includePassage)",
                arguments: ["includePassage": includePassage], in: nil,
                in: ReaderPositionBridge.world,
                completionHandler: { [weak self, weak view] result in
                    guard let self, let view else {
                        completion(nil)
                        return
                    }
                    completion(self.readingPosition(from: try? result.get(), in: view))
                }
            )
        }

        func updateAppearance(_ appearance: ReaderAppearance, accent: ReaderAccent, twoPages: Bool, numbersLines: Bool, in view: WKWebView) {
            guard self.appearance != appearance || self.accent != accent || self.twoPages != twoPages
                    || self.numbersLines != numbersLines else { return }
            self.appearance = appearance
            self.accent = accent
            self.twoPages = twoPages
            self.numbersLines = numbersLines
            applyAppearance(to: view)
        }

        func updateTypography(_ typography: ReaderTypography, in view: WKWebView) {
            guard self.typography != typography else { return }
            self.typography = typography
            typography.apply(to: view, page: .manuscript, world: ReaderPositionBridge.world)
        }

        func updateSearch(_ request: FolderSearchRequest?, in view: WKWebView) {
            guard searchRequest?.id != request?.id else { return }
            searchRequest = request
            guard let session = positionSession, !view.isLoading else { return }
            view.callAsyncJavaScript("return window.__mdpressRevealSearch?.(session, hit)",
                                     arguments: ["session": session, "hit": ReaderPositionBridge.searchArguments(request)],
                                     in: nil, in: ReaderPositionBridge.world, completionHandler: nil)
        }

        func captureNoteTarget(in view: WKWebView) async -> ReaderNoteTarget? {
            guard !view.isLoading, positionSession != nil,
                  let value = try? await view.callAsyncJavaScript("return window.__mdpressCaptureNoteTarget?.()",
                                                                 arguments: [:], in: nil, contentWorld: ReaderPositionBridge.world),
                  let data = value as? [String: Any], let position = readingPosition(from: data["position"], in: view),
                  let quote = data["quote"] as? String, !quote.isEmpty, quote.utf16.count <= 4096,
                  let before = data["before"] as? String, before.utf16.count <= 64,
                  let after = data["after"] as? String, after.utf16.count <= 64,
                  let paragraph = data["paragraph"] as? Int, paragraph >= 0,
                  let start = data["start"] as? Int, start >= 0 else { return nil }
            let source = (data["source"] as? String).flatMap { path -> String? in
                guard !path.contains("\\"), path.split(separator: "/", omittingEmptySubsequences: false)
                    .allSatisfy({ !$0.isEmpty && $0 != "." && $0 != ".." }) else { return nil }
                return path
            }
            return ReaderNoteTarget(position: position, source: source, quote: quote, before: before, after: after,
                                    paragraph: paragraph, start: start)
        }

        func updateNotes(_ notes: [ReaderNote]?, in view: WKWebView) {
            guard self.notes != notes else { return }
            self.notes = notes
            if positionSession != nil, !view.isLoading { renderNotes(in: view) }
        }

        private func renderNotes(in view: WKWebView) {
            guard let notes else { return }
            // Expose only text anchors to the isolated world, never the private note bodies.
            view.callAsyncJavaScript("window.__mdpressRenderNotes?.(notes)",
                                     arguments: ["notes": notes.map { ReaderNoteBridge.arguments($0.target) }],
                                     in: nil, in: ReaderPositionBridge.world, completionHandler: nil)
        }

        func webView(_ webView: WKWebView, didStartProvisionalNavigation navigation: WKNavigation!) {
            if navigation === opening { opening = nil }
            if let destination, destination.navigation !== navigation { cancelDestination() }
        }

        func webView(_ webView: WKWebView, didCommit navigation: WKNavigation!) {
            guard opening == nil else { return }
            // The page has started to arrive. A slow image or script should
            // not keep its text hidden for long.
            revealAfter(.seconds(1), webView)
            positionSession = nil
            nextSession = nil
            hasEditor = false
            if actions?.webView === webView { actions?.selectionChanged(nil) }
        }

        func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
            guard opening == nil, actions?.webView === webView else { return }
            applyAppearance(to: webView)
            typography?.apply(to: webView, page: .manuscript, world: ReaderPositionBridge.world)
            let target = destination?.navigation === navigation ? destination : nil
            if target != nil { destination = nil }
            showTranslation(in: webView)
            let session = UUID().uuidString
            positionSession = session
            webView.callAsyncJavaScript(
                "return window.__mdpressStartPosition?.(session, saved, hit, clickDelay, inline)",
                arguments: startArguments(session: session, position: target?.position),
                in: nil, in: ReaderPositionBridge.world,
                completionHandler: { [weak self, weak webView] result in
                    target?.completion?((try? result.get()) as? Bool == true)
                    if let self, let webView {
                        reveal(webView)
                        prepareEditor(in: webView)
                    }
                }
            )
            renderNotes(in: webView)
        }

        private func chapter(at address: URL?) -> String? {
            address.flatMap(pages.file(at:)).map { String($0.path.dropFirst(directory.path.count + 1)) }
        }

        private func showTranslation(in view: WKWebView) {
            guard let translation, var book = translatedBook, let chapter = chapter(at: view.url) else { return }
            book.next = { [weak self] _, link in
                guard let self, let link, let file = pages.file(at: link), let name = self.chapter(at: link) else { return nil }
                return .init(name: name, file: file, type: "text/html")
            }
            translation.show(ReaderTranslationBridge.Page(web: view, world: ReaderPositionBridge.world, chapter: chapter), of: book)
        }

        /// Gives the page its editor soon after the text shows, which does not
        /// need it.
        private func prepareEditor(in view: WKWebView) {
            guard inlineEdits != nil else { return }
            Task { [weak self, weak view] in
                try? await Task.sleep(for: .milliseconds(200))
                if let self, let view, actions?.webView === view, positionSession != nil { loadEditor(in: view) }
            }
        }

        /// What the page is asked to do next finds the editor there.
        private func loadEditor(in view: WKWebView) {
            guard !hasEditor, let editor = ReaderInlineEditBridge.bundledEditor else { return }
            hasEditor = true
            view.evaluateJavaScript(editor.source + "\n;0", in: nil, in: ReaderPositionBridge.world)
        }

        func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
            guard opening == nil || opening === navigation else { return }
            if destination?.navigation === navigation { cancelDestination() }
            reveal(webView)
        }

        func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
            guard opening == nil || opening === navigation else { return }
            if destination?.navigation === navigation { cancelDestination() }
            reveal(webView)
        }

        func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
            isGone = true
            reveal(webView)
            preserveInlineDraft()
            positionSession = nil
            cancelDestination()
        }

        private func cancelDestination() {
            let pending = destination
            destination = nil
            pending?.completion?(false)
            cancelRequestedTurn()
        }

        private func cancelRequestedTurn() {
            let pending = requestedTurn
            requestedTurn = nil
            pending?.finish(false)
        }

        private func applyAppearance(to view: WKWebView) {
            let script = """
                (() => {
                    const root = document.documentElement;
                    \(accent.pageStyles)
                    window.__setTheme?.('\(appearance.rawValue)');
                    window.__setPages?.(\(twoPages));
                    window.__setLineNumbers?.(\(numbersLines));
                })()
                """
            view.evaluateJavaScript(script, completionHandler: nil)
        }

        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                     decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
            if action.targetFrame?.isMainFrame == true, inlineEdits?.token != nil {
                Task { [weak self] in
                    guard let self, await finishInlineEditing() else { decisionHandler(.cancel); return }
                    decideNavigation(action, decisionHandler: decisionHandler)
                }
                return
            }
            decideNavigation(action, decisionHandler: decisionHandler)
        }

        private func decideNavigation(_ action: WKNavigationAction,
                                      decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
            guard let target = action.request.url else {
                decisionHandler(.cancel)
                return
            }
            if target.scheme == "mdpress-project" {
                decisionHandler(.cancel)
                if action.navigationType == .linkActivated, action.sourceFrame.isMainFrame,
                   target.host == "file", let components = URLComponents(url: target, resolvingAgainstBaseURL: false),
                   components.percentEncodedPath.hasPrefix("/"),
                   let path = String(components.percentEncodedPath.dropFirst()).removingPercentEncoding {
                    onProjectLink?(path, components.fragment)
                }
            } else if pages.file(at: target) != nil {
                decisionHandler(.allow)
            } else {
                decisionHandler(.cancel)
                if action.navigationType == .linkActivated, ["http", "https", "mailto"].contains(target.scheme ?? "") {
                    openExternalLink(target)
                }
            }
        }

        func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage,
                                   replyHandler: @escaping (Any?, String?) -> Void) {
            if message.name == Self.turnRequest {
                guard message.frameInfo.isMainFrame, let view = message.webView,
                      let request = message.body as? [String: Any], let asked = request["asked"] as? Bool,
                      let address = (request["address"] as? String).flatMap(URL.init(string:)) else { return replyHandler(false, nil) }
                Task {
                    let requested = asked ? requestedTurn : nil
                    let agreed = await prepareTurn(to: address, asked: asked, in: view)
                    replyHandler(agreed ? answer(to: requested) : false, nil)
                }
                return
            }
            let index = directory.appendingPathComponent("search-index.json")
            guard message.frameInfo.isMainFrame, let page = message.frameInfo.request.url,
                  pages.file(at: page) != nil, pages.contains(index) else {
                replyHandler(nil, "Search index is available to the current book only")
                return
            }
            do {
                replyHandler(try String(contentsOf: index, encoding: .utf8), nil)
            } catch {
                replyHandler(nil, "Could not open the book's search index")
            }
        }

        func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage) {
            if message.name == ReaderDiagnosticsBridge.messageName {
                guard message.frameInfo.isMainFrame else { return }
                ReaderDiagnosticsBridge.record(message.body)
                return
            }
            if message.name == ReaderSelectionBridge.messageName {
                guard message.frameInfo.isMainFrame, let view = message.webView, actions?.webView === view else { return }
                let reason = (message.body as? [String: Any])?["reason"] as? String
                actions?.selectionChanged(view.isLoading ? nil : ReaderTextSelection(message.body, zoom: view.pageZoom),
                                          reason: view.isLoading ? "page loading" : reason)
                return
            }
            guard message.frameInfo.isMainFrame, let view = message.webView,
                  let body = message.body as? [String: Any],
                  let position = readingPosition(from: body, in: view) else { return }
            if let data = body["inlineRequest"] as? [String: Any] {
                guard !view.isLoading, let request = ReaderInlineEditRequest(data),
                      let fallback = (body["inlineFallback"] as? [String: Any]).flatMap(ReaderEditTarget.init) else { return }
                beginInline(request, fallback: fallback, typing: data["typing"] as? Bool == true, in: view)
            } else if let data = body["inlineEvent"] as? [String: Any] {
                guard !view.isLoading else { return }
                handleInline(data)
            } else if let target = body["inlineLink"] as? String {
                guard !view.isLoading else { return }
                followInlineLink(target, in: view)
            } else if let data = body["edit"] as? [String: Any] {
                guard !view.isLoading, let target = ReaderEditTarget(data) else { return }
                onEdit?(target)
            } else {
                onPositionChange(position)
            }
        }

        private func followInlineLink(_ target: String, in view: WKWebView) {
            guard let source = inlineEdits?.activeSource, let session = positionSession,
                  let link = URLComponents(string: target), !target.isEmpty, link.host == nil || link.scheme != nil else { return }
            let href: URL?
            if link.scheme != nil {
                href = link.url
            } else {
                let page = link.path.isEmpty ? view.url
                    : chapterForLink?(link.path, source).flatMap(pages.chapter(named:)).flatMap(pages.address(of:))
                guard let page, var address = URLComponents(url: page, resolvingAgainstBaseURL: false) else { return }
                address.percentEncodedQuery = link.percentEncodedQuery
                address.percentEncodedFragment = link.percentEncodedFragment
                href = address.url
            }
            guard let href, pages.file(at: href) != nil || ["http", "https", "mailto"].contains(href.scheme ?? "") else { return }
            view.callAsyncJavaScript("window.__mdpressFollowInlineLink?.(session, href)",
                                     arguments: ["session": session, "href": href.absoluteString], in: nil,
                                     in: ReaderPositionBridge.world, completionHandler: nil)
        }

        func setInlineAutosave(_ enabled: Bool) {
            guard let inlineEdits, inlineEdits.autosaveEnabled != enabled else { return }
            inlineEdits.setAutosave(enabled)
            actions?.webView?.callAsyncJavaScript("window.__mdpressInlineAutosave?.(enabled)",
                                                arguments: ["enabled": enabled], in: nil,
                                                in: ReaderPositionBridge.world, completionHandler: nil)
            if inlineEdits.hasPending { scheduleInlineSave() }
        }

        func inlineSourceDidChange(_ source: String, automaticallyReload: Bool) async -> Bool {
            guard let inlineEdits, let token = inlineEdits.token else { return false }
            guard inlineEdits.activeSource == source else { return true }
            pendingInlineDiskChange = (source, automaticallyReload)
            inlineTask?.cancel()
            inlineTask = nil
            guard await synchronizeInline(), inlineEdits.token == token else { return inlineEdits.token != nil }
            applyInlineDiskChange()
            return inlineEdits.token != nil
        }

        private func applyInlineDiskChange() {
            guard let inlineEdits else { return }
            if pendingInlineDiskChange == nil, let source = inlineReloadSource, inlineEdits.hasPending {
                pendingInlineDiskChange = (source, false)
            }
            guard let change = pendingInlineDiskChange else { return }
            pendingInlineDiskChange = nil
            inlineReloadSource = nil
            do {
                switch try inlineEdits.sourceDidChange(change.source) {
                case .unchanged, .conflict:
                    reportInline()
                case .reload:
                    if change.automaticallyReload {
                        _ = closeInline(keepingDraft: false, reloading: true)
                    } else {
                        inlineReloadSource = change.source
                        reportInline()
                    }
                }
            } catch { reportInline(issue: error.localizedDescription) }
        }

        func saveInlineEdit() async -> Bool {
            guard inlineEdits?.token != nil else { return true }
            guard await synchronizeInline() else { return false }
            applyInlineDiskChange()
            return commitInline()
        }

        func finishInlineEditing() async -> Bool {
            guard let inlineEdits, inlineEdits.token != nil else { return true }
            guard await synchronizeInline() else { return false }
            applyInlineDiskChange()
            if inlineEdits.hasDiskConflict {
                let alert = NSAlert()
                alert.messageText = words("Keep the unsaved draft?", "要保留尚未保存的草稿吗？")
                alert.informativeText = words("The file has changed since you started editing.", "文件在你开始编辑后发生了变化。")
                alert.addButton(withTitle: words("Keep Draft", "保留草稿"))
                alert.addButton(withTitle: words("Cancel", "取消")).keyEquivalent = "\u{1b}"
                return alert.runModal() == .alertFirstButtonReturn && closeInline(keepingDraft: true)
            }
            if inlineEdits.hasPending, !inlineEdits.autosaveEnabled {
                let alert = NSAlert()
                alert.messageText = words("Save changes to this passage?", "保存对这段文字的修改？")
                alert.addButton(withTitle: words("Save", "保存"))
                alert.addButton(withTitle: words("Keep Draft", "保留草稿"))
                alert.addButton(withTitle: words("Cancel", "取消")).keyEquivalent = "\u{1b}"
                switch alert.runModal() {
                case .alertFirstButtonReturn: break
                case .alertSecondButtonReturn: return closeInline(keepingDraft: true)
                default: return false
                }
            }
            return commitInline(automatic: inlineEdits.autosaveEnabled) && closeInline(keepingDraft: false)
        }

        private func beginInline(_ request: ReaderInlineEditRequest, fallback: ReaderEditTarget, typing: Bool, in view: WKWebView) {
            guard let inlineEdits, inlineEdits.token == nil else { return }
            let keys = typing ? view as? FileDropWebView : nil
            // A click elsewhere opened this instead of what the keys were held for.
            if !typing { (view as? FileDropWebView)?.dropKeys() }
            do {
                let value = try inlineEdits.begin(request)
                loadEditor(in: view)
                keys?.holdKeys()
                let caret = fallback.hit(in: value)?.range(in: value)?.location
                inlineFallback = fallback
                inlineValid = true
                reportInline()
                let open = { [weak self] in
                    guard let self, inlineEdits.token == request.token else { keys?.dropKeys(); return }
                    ReaderInlineEditBridge.open(token: request.token, value: value, marker: request.marker, caret: caret,
                                                in: view) { [weak self] opened in
                        guard let self, inlineEdits.token == request.token else { keys?.dropKeys(); return }
                        if opened {
                            reportInline()
                            // What was typed over the selection now lands in the editor.
                            if let keys { Task { await keys.replayKeys() } }
                        } else {
                            keys?.dropKeys()
                            _ = closeInline(keepingDraft: false)
                        }
                    }
                }
                guard ReaderInlineEditBridge.isMermaid(value), let mermaid = ReaderInlineEditBridge.mermaidScript else { return open() }
                // The diagram is drawn as it is edited, with the Mermaid the app ships.
                view.callAsyncJavaScript("return !!globalThis.mermaid", arguments: [:], in: nil,
                                         in: ReaderPositionBridge.world) { result in
                    if (try? result.get()) as? Bool == true { return open() }
                    view.evaluateJavaScript(mermaid, in: nil, in: ReaderPositionBridge.world) { _ in open() }
                }
            } catch {
                keys?.dropKeys()
                view.callAsyncJavaScript("window.__mdpressInlineUnavailable?.(token, message)",
                                         arguments: ["token": request.token, "message": error.localizedDescription],
                                         in: nil, in: ReaderPositionBridge.world, completionHandler: nil)
            }
        }

        private func handleInline(_ data: [String: Any]) {
            guard let token = data["token"] as? String, token == inlineEdits?.token,
                  let action = data["action"] as? String else { return }
            if action == "compose" {
                inlineComposing = true
                inlineTask?.cancel()
                reportInline()
                return
            }
            if action == "switch" {
                guard let view = actions?.webView else { return }
                // What is typed while two paragraphs are being joined goes after the seam.
                let keys = data["typing"] as? Bool == true ? view as? FileDropWebView : nil
                keys?.dropKeys()
                keys?.holdKeys()
                Task {
                    let closed = await finishInlineEditing()
                    if !closed { await keys?.replayKeys() }
                    view.callAsyncJavaScript("window.__mdpressInlineSwitched?.(token, closed)",
                                             arguments: ["token": token, "closed": closed], in: nil,
                                             in: ReaderPositionBridge.world) { [weak self] _ in
                        if closed, self?.inlineEdits?.token == nil { keys?.dropKeys() }
                    }
                }
                return
            }
            if action == "cancel", inlineEdits?.hasDiskConflict != true,
               pendingInlineDiskChange == nil, inlineReloadSource == nil {
                _ = closeInline(keepingDraft: false)
                return
            }
            inlineComposing = false
            guard let value = data["value"] as? String else { return }
            let valid = updateInline(value, token: token)
            if action == "transfer", let target = inlineFallback {
                do {
                    if !valid { try inlineEdits?.protectForSourceEditor(value, token: token) }
                    if closeInline(keepingDraft: true) { onEdit?(target) }
                } catch { reportInline(issue: error.localizedDescription) }
                return
            }
            guard valid else { return }
            applyInlineDiskChange()
            guard inlineEdits?.token == token else { return }
            if inlineReloadSource != nil, action == "reload" {
                _ = closeInline(keepingDraft: false, reloading: true)
                return
            }
            if inlineEdits?.hasDiskConflict == true {
                if inlineEdits?.hasPending == false {
                    _ = closeInline(keepingDraft: false)
                } else if action == "reload" || action == "overwrite" {
                    resolveInlineDiskConflict(token: token, overwriting: action == "overwrite")
                } else if action == "input" {
                    scheduleInlineSave()
                }
                return
            }
            switch action {
            case "input": scheduleInlineSave()
            case "save": _ = commitInline()
            case "done":
                if commitInline(automatic: inlineEdits?.autosaveEnabled == true) { _ = closeInline(keepingDraft: false) }
            default: break
            }
        }

        private func synchronizeInline() async -> Bool {
            guard let token = inlineEdits?.token, let view = actions?.webView,
                  let result = try? await view.callAsyncJavaScript("return window.__mdpressInlineSnapshot?.()",
                                                                  arguments: [:], in: nil, contentWorld: ReaderPositionBridge.world),
                  let data = result as? [String: Any], let value = data["value"] as? String,
                  data["token"] as? String == token, inlineEdits?.token == token else { return false }
            guard data["composing"] as? Bool == false else {
                inlineComposing = true
                reportInline(issue: words("Finish composing text first.", "请先完成当前输入。"))
                return false
            }
            inlineComposing = false
            return updateInline(value, token: token)
        }

        private func updateInline(_ value: String, token: String) -> Bool {
            inlineTask?.cancel()
            inlineTask = nil
            do {
                try inlineEdits?.update(value, token: token)
                inlineValid = true
                reportInline()
                return true
            } catch {
                inlineValid = false
                reportInline(issue: error.localizedDescription)
                return false
            }
        }

        private func scheduleInlineSave() {
            inlineTask?.cancel()
            guard inlineEdits?.hasPending == true, pendingInlineDiskChange == nil, !inlineComposing, inlineValid else { return }
            inlineTask = Task { [weak self] in
                do { try await Task.sleep(for: .milliseconds(650)) } catch { return }
                guard let self, let inlineEdits, !inlineComposing, inlineValid else { return }
                do {
                    if inlineEdits.autosaveEnabled, !inlineEdits.hasDiskConflict { _ = commitInline(automatic: true) }
                    else { try inlineEdits.protectDraft() }
                } catch { reportInline(issue: error.localizedDescription) }
            }
        }

        private func resolveInlineDiskConflict(token: String, overwriting: Bool) {
            guard let inlineEdits, !overwriting || inlineEdits.comparedDiskRevision != nil else { return }
            let revision = inlineEdits.comparedDiskRevision
            let alert = NSAlert()
            if overwriting {
                alert.messageText = words("Overwrite the Markdown file?", "要覆盖 Markdown 文件吗？")
                alert.informativeText = words("This replaces the entire saved file with your draft.",
                                             "这会用你的草稿替换整个已保存的文件。")
            } else {
                alert.messageText = words("Reload the Markdown file?", "要重新加载 Markdown 文件吗？")
                alert.informativeText = words("Your unsaved edit in this pane will be discarded.",
                                             "此窗格内尚未保存的修改将被放弃。")
            }
            alert.addButton(withTitle: words("Cancel", "取消")).keyEquivalent = "\u{1b}"
            let confirm = alert.addButton(withTitle: overwriting ? words("Overwrite File", "覆盖文件")
                                                               : words("Reload", "重新加载"))
            confirm.hasDestructiveAction = true
            guard alert.runModal() == .alertSecondButtonReturn, inlineEdits.token == token else { return }
            // The reload keeps the draft as it closes; asking first lets the writer stop if it can't be kept.
            if let draft = inlineEdits.pendingDraft,
               !LocalHistory.keepBeforeLosing(overwriting ? revision?.savedVersion ?? "" : draft.text, of: draft.file,
                                              origin: overwriting ? .overwritten : .discarded) { return }
            if overwriting, !commitInline(overwriting: revision) { return }
            _ = closeInline(keepingDraft: false, reloading: true)
        }

        private func commitInline(automatic: Bool = false, overwriting revision: MarkdownDraft? = nil) -> Bool {
            guard !inlineComposing, inlineValid else { return false }
            inlineTask?.cancel()
            inlineTask = nil
            do {
                let didChange = inlineEdits?.hasPending == true
                try inlineEdits?.save(overwriting: revision)
                reportInline()
                if automatic && didChange { actions?.onAutomaticSave?() }
                return true
            } catch ReaderInlineEditSession.Issue.changed {
                reportInline()
                return false
            } catch {
                reportInline(issue: error.localizedDescription)
                return false
            }
        }

        private func closeInline(keepingDraft: Bool, reloading: Bool = false) -> Bool {
            guard let inlineEdits, let token = inlineEdits.token else { return true }
            // The file then holds what the editor shows, and the page will be rendered from it.
            let saved = !keepingDraft && !reloading && !inlineEdits.hasPending
            do {
                try inlineEdits.close(keepingDraft: keepingDraft, reloading: reloading)
                updateInlinePage(token: token, message: "", issue: false, close: true, saved: saved)
                clearInline()
                return true
            } catch {
                reportInline(issue: error.localizedDescription)
                return false
            }
        }

        private func preserveInlineDraft() {
            try? inlineEdits?.close(keepingDraft: true)
            clearInline()
        }

        private func clearInline() {
            inlineTask?.cancel()
            inlineTask = nil
            inlineFallback = nil
            inlineComposing = false
            inlineValid = true
            pendingInlineDiskChange = nil
            inlineReloadSource = nil
            actions?.report(ReaderInlineEditStatus())
        }

        private func reportInline(issue: String? = nil) {
            guard let inlineEdits, let token = inlineEdits.token else { return }
            let pending = inlineEdits.hasPending
            let conflict = inlineEdits.hasDiskConflict
            let reload = inlineReloadSource != nil
            let diskIssue: String? = if conflict {
                words("The Markdown file changed. Reload the saved version or overwrite it with this draft.",
                      "Markdown 文件已变更。可以重新加载已保存的版本，或用当前草稿覆盖。")
            } else if reload {
                words("The Markdown file changed on disk.", "磁盘上的 Markdown 文件已变更。")
            } else {
                nil
            }
            let issue = issue ?? diskIssue
            actions?.report(ReaderInlineEditStatus(isActive: true, hasPending: pending || !inlineValid,
                                                              isComposing: inlineComposing, issue: issue))
            let message = issue ?? (pending ? words("Unsaved", "未保存") : words("Saved", "已保存"))
            updateInlinePage(token: token, message: message, issue: issue != nil, close: false,
                             conflict: conflict, canOverwrite: inlineEdits.comparedDiskRevision != nil, reload: reload)
        }

        private func updateInlinePage(token: String, message: String, issue: Bool, close: Bool,
                                      conflict: Bool = false, canOverwrite: Bool = false, reload: Bool = false,
                                      saved: Bool = false) {
            actions?.webView?.callAsyncJavaScript("window.__mdpressInlineUpdate?.(token, message, issue, close, conflict, canOverwrite, reload, saved)",
                                                arguments: ["token": token, "message": message, "issue": issue, "close": close,
                                                            "conflict": conflict, "canOverwrite": canOverwrite, "reload": reload, "saved": saved],
                                                in: nil, in: ReaderPositionBridge.world, completionHandler: nil)
        }

        private func readingPosition(from value: Any?, in view: WKWebView) -> ReadingPosition? {
            let data = value as? [String: Any]
            adoptTurnedPage(data?["session"])
            guard actions?.webView === view, let session = positionSession,
                  let data, data["session"] as? String == session,
                  let address = data["url"] as? String, let page = URL(string: address).flatMap(pages.file(at:)),
                  let current = view.url, page == pages.file(at: current),
                  let offset = data["offset"] as? Double, offset.isFinite, offset >= 0,
                  let fraction = data["fraction"] as? Double, fraction.isFinite, (0...1).contains(fraction) else {
                return nil
            }
            let chapter = data["chapter"] as? String ?? ""
            let path = pages.chapter(named: chapter) == nil
                ? String(page.path.dropFirst(directory.path.count + 1))
                : chapter
            guard pages.chapter(named: path) != nil else { return nil }
            let passageOffset = data["passageOffset"] as? Double
            let nearby = (data["nearby"] as? [[String: Any]])?.prefix(6).compactMap { entry -> ReadingPosition.Nearby? in
                guard let text = entry["text"] as? String, !text.isEmpty, text.utf16.count <= 256,
                      let offset = entry["offset"] as? Double, offset.isFinite else { return nil }
                return ReadingPosition.Nearby(text: text, offset: offset)
            }
            return ReadingPosition(chapter: path, anchor: data["anchor"] as? String, offset: offset,
                                   fraction: fraction, chapterTitle: data["chapterTitle"] as? String,
                                   sectionTitle: data["sectionTitle"] as? String, passage: data["passage"] as? String,
                                   passageOffset: passageOffset?.isFinite == true ? passageOffset : nil,
                                   nearby: nearby)
        }
    }
}

struct ReaderSettings: View {
    @ObservedObject var updates: DesktopUpdates

    private enum Pane: String, CaseIterable {
        case general, reading, editing, ai, shortcuts, diagnostics

        var title: String {
            switch self {
            case .general: words("General", "通用")
            case .reading: words("Reading", "阅读")
            case .editing: words("Editing", "编辑")
            case .ai: words("AI", "AI")
            case .shortcuts: words("Shortcuts", "快捷键")
            case .diagnostics: words("Diagnostics", "诊断")
            }
        }

        var symbol: String {
            switch self {
            case .general: "gearshape"
            case .reading: "book"
            case .editing: "square.and.pencil"
            case .ai: "sparkles"
            case .shortcuts: "keyboard"
            case .diagnostics: "stethoscope"
            }
        }
    }

    @Environment(\.colorScheme) private var colorScheme
    @SceneStorage("readerSettingsPane") private var pane: Pane = .general
    @AppStorage(ReaderAppearance.preference) private var appearance: ReaderAppearance = .system
    @AppStorage(ReaderPageLayout.twoPagesPreference) private var twoPages = false
    @AppStorage(ReaderPageLayout.lineNumbersPreference) private var numbersLines = false
    @AppStorage(ReaderAccent.preference) private var accent: ReaderAccent = .book
    private var typography = ReaderTypographyPreferences()
    @AppStorage(ReaderStartupBehavior.preference) private var startupBehavior: ReaderStartupBehavior = .current()
    @AppStorage(MarkdownDraft.autosavePreference) private var markdownAutosave = true
    @AppStorage(MarkdownDraft.lineNumbersPreference) private var showsLineNumbers = false
    @AppStorage(MarkdownDraft.vimModePreference) private var usesVim = false
    @AppStorage("markdownReadableWidth") private var limitsLineLength = true
    @AppStorage("defaultExportFormat") private var defaultExportFormat: BookFormat = .html
    @AppStorage(BookKnowledgePreparation.preference) private var preparesBookKnowledge = true
    @AppStorage(UnderstandingCheckSuggestion.preference) private var suggestsUnderstandingCheck = true

    init(updates: DesktopUpdates) {
        self.updates = updates
    }

    var body: some View {
        HStack(spacing: 0) {
            List(Pane.allCases, id: \.self, selection: paneSelection) { item in
                Label(item.title, systemImage: item.symbol)
                    .font(.body.weight(item == pane ? .semibold : .regular))
                    .tag(item)
            }
            .listStyle(.sidebar)
            .accessibilityLabel(words("Settings categories", "设置分类"))
            .frame(width: 168)

            Divider()

            VStack(alignment: .leading, spacing: 0) {
                Text(pane.title)
                    .font(.title.weight(.semibold))
                    .accessibilityAddTraits(.isHeader)
                    .padding(.horizontal, 20)
                    .padding(.top, 20)
                Form {
                    switch pane {
                    case .general: general
                    case .reading: reading
                    case .editing: editing
                    case .ai: AISettingsView()
                    case .shortcuts: shortcuts
                    case .diagnostics: DiagnosticsSettingsView()
                    }
                }
                .formStyle(.grouped)
                .id(pane)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
        .frame(width: 680, height: 516)
        .preferredColorScheme(appearance.colorScheme)
        .tint(accent.tint(in: appearance.colorScheme ?? colorScheme))
    }

    private var paneSelection: Binding<Pane?> {
        Binding(get: { pane }, set: { if let selected = $0 { pane = selected } })
    }

    private var general: some View {
        Group {
            Section(words("Language", "语言")) {
                LanguageSettingsRow()
            }
            Section(words("Startup", "启动")) {
                Picker(words("Open on Launch", "打开方式"), selection: $startupBehavior) {
                    ForEach(ReaderStartupBehavior.allCases, id: \.self) { behavior in
                        Text(behavior.title).tag(behavior)
                    }
                }
            }
            Section(words("Export", "导出")) {
                Picker(words("Default Format", "默认导出格式"), selection: $defaultExportFormat) {
                    ForEach(BookFormat.allCases) { Text($0.displayName).tag($0) }
                }
                Text(defaultExportFormat.explanation)
                    .font(.callout)
                    .foregroundStyle(.secondary)
            }
            if updates.installedVersion != nil {
                Section(words("Updates", "更新")) {
                    Toggle(words("Automatically Check for Updates", "自动检查更新"), isOn: $updates.automaticallyChecks)
                }
            }
        }
    }

    private var editing: some View {
        Group {
            Section(words("Markdown", "Markdown")) {
                Toggle(words("Automatically Save Markdown", "自动保存 Markdown"), isOn: $markdownAutosave)
                Text(words("Saves shortly after you stop typing. Press ⌘S to save immediately.",
                           "停笔片刻后保存到原文件。按 ⌘S 可立即保存。"))
                    .font(.callout)
                    .foregroundStyle(.secondary)
                Toggle(words("Readable Line Width in Live Preview", "实时预览使用舒适行宽"), isOn: $limitsLineLength)
                Toggle(words("Show Line Numbers in Markdown Source", "在 Markdown 源码中显示行号"), isOn: $showsLineNumbers)
                Toggle(words("Vim Mode", "Vim 模式"), isOn: $usesVim)
                Text(words("Vim keys in the Markdown editor. :w saves. In Normal mode the keyboard switches to an English layout and back for Insert mode.",
                           "在 Markdown 编辑器中使用 Vim 按键，:w 保存。Normal 模式下自动切换到英文输入法，进入 Insert 模式时切回。"))
                    .font(.callout)
                    .foregroundStyle(.secondary)
            }
            VersionHistorySettings()
        }
    }

    @ViewBuilder
    private var reading: some View {
        Section(words("Typography", "阅读排版")) {
            Picker(words("Font", "字体"), selection: typography.$family) {
                Text(words("System Font", "系统字体")).tag("")
                Divider()
                let families = NSFontManager.shared.availableFontFamilies.sorted {
                    $0.localizedStandardCompare($1) == .orderedAscending
                }
                if !typography.family.isEmpty && !families.contains(typography.family) {
                    Text(typography.family).tag(typography.family)
                }
                ForEach(families, id: \.self) { Text($0).tag($0) }
            }
            Picker(words("Font Size", "字号"), selection: typography.$size) {
                ForEach(ReaderTypography.sizes, id: \.self) { size in
                    Text("\(size) pt").tag(size)
                }
            }
            Picker(words("Line Spacing", "行距"), selection: typography.$lineHeight) {
                ForEach(ReaderTypography.lineHeights, id: \.self) { height in
                    Text(height.formatted(.number.precision(.fractionLength(1))) + "×").tag(height)
                }
            }
            Picker(words("Line Length", "行长"), selection: typography.$lineLength) {
                ForEach(ReaderTypography.lineLengths, id: \.self) { length in
                    Text(words(length == 40 ? "Short" : length == 44 ? "Medium" : "Long", "\(length) 字")).tag(length)
                }
            }
            Toggle(words("Two Facing Pages in Wide Windows", "宽窗口中双页阅读"), isOn: $twoPages)
            Toggle(words("Line Numbers Beside the Text", "显示正文行号"), isOn: $numbersLines)
            typographyPreview
        }
        Section {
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
        Section(words("Book Knowledge", "知识整理")) {
            Toggle(words("Prepare book knowledge in the background", "在后台整理本书的知识"),
                   isOn: $preparesBookKnowledge)
            Text(words("While you read, mdPress quietly works out how the book’s sections link, name and echo each other, so Section Relations, the Graph and the Book Assistant open ready. It runs on this Mac at low priority, eases off in Low Power Mode, and sends nothing anywhere.",
                       "阅读时，mdPress 会在后台悄悄梳理各节之间的链接、提及与相近内容，让本节关系、图谱和本书助手打开即用。整理只在这台 Mac 上低优先级进行，低电量模式下会放缓，不会发送任何内容。"))
                .font(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            Toggle(words("Offer to check your understanding at the end of a chapter", "读完一章时提示理解自检"),
                   isOn: $suggestsUnderstandingCheck)
            Text(words("A short message offers the chapter’s questions once, when you reach its end. Nothing is sent to the AI model until you choose to make questions.",
                       "读到章末时，会出现一条简短提示，每章只提示一次。在你选择出题之前，不会向 AI 模型发送任何内容。"))
                .font(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private var typographyPreview: some View {
        let style = typography.value
        let font = style.font
        let spacing = max(0, CGFloat(style.size) * style.lineHeight - (font.ascender - font.descender + font.leading))
        return Text(words("Every book begins with a page.\nTake a moment to make it your own.",
                          "每一本书，都从第一页开始。\n用你喜欢的方式，慢慢读下去。"))
            .font(.custom(font.fontName, fixedSize: CGFloat(style.size)))
            .lineSpacing(spacing)
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(10)
            .background(.background, in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
            .accessibilityLabel(words("Reading appearance preview", "阅读排版预览"))
    }

    private var shortcuts: some View {
        Group {
            Section(words("Markdown", "Markdown")) {
                shortcut(words("Switch Markdown Editing Mode", "切换 Markdown 编辑模式"), keys: "⌘E")
                shortcut(words("Save Markdown", "保存 Markdown"), keys: "⌘S")
            }
            Section(words("Project", "项目")) {
                shortcut(words("Open a Manuscript", "打开书稿"), keys: "⌘O")
                shortcut(words("Quick Open", "快速打开"), keys: "⇧⌘O")
                shortcut(words("Export", "导出"), keys: "⇧⌘E")
            }
            Section(words("Reading", "阅读")) {
                shortcut(words("Find in Book", "搜索全书"), keys: "⌘F")
                shortcut(words("Back / Forward", "后退 / 前进"), keys: "⌘[  ⌘]")
                shortcut(words("Previous / Next Chapter", "上一章 / 下一章"), keys: "⌥⌘←  ⌥⌘→")
                shortcut(words("Previous / Next Tab", "上一个 / 下一个标签"), keys: "⇧⌘[  ⇧⌘]")
                shortcut(words("Add Bookmark", "添加书签"), keys: "⌘D")
                shortcut(words("Show or Hide Book Assistant", "显示或隐藏读书助手"), keys: "⌘J")
            }
        }
    }

    private func shortcut(_ title: String, keys: String) -> some View {
        LabeledContent(title) {
            Text(keys)
                .font(.system(.body, design: .monospaced))
                .foregroundStyle(.secondary)
        }
    }
}
