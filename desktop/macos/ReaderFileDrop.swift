import AppKit
import SwiftUI
import WebKit

/// Opens files and folders dropped on a reader window, wherever in the window
/// they land.
@MainActor
enum ReaderFileDrop {
    /// Shows or hides the drop highlight for a window.
    static var setTargeted: ((NSWindow, Bool) -> Void)?
    /// Opens the dropped items in the window they were dropped on, replacing
    /// the current tab's document when the flag is set.
    static var open: (([URL], NSWindow, Bool) -> Void)?

    static func fileURLs(on pasteboard: NSPasteboard) -> [URL] {
        let urls = pasteboard.readObjects(forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly: true]) as? [URL]
        return urls ?? []
    }

    /// Whether mdPress can read at least one of the items, checked cheaply
    /// while the pointer moves.
    static func canOpenAny(_ urls: [URL]) -> Bool {
        urls.contains(where: ReaderSelection.canOpen)
    }

    /// The operation to offer the dragging source, or nil when it offers none mdPress can use.
    static func operation(for mask: NSDragOperation) -> NSDragOperation? {
        [.copy, .generic, .link].first(where: mask.contains)
    }

    /// Whether this drop should replace the document in the current tab
    /// instead of opening a new one. Read at the moment of the drop.
    static var replacesCurrentTab: Bool {
        NSEvent.modifierFlags.contains(.option)
    }
}

extension ReaderSelection {
    /// A quick check that `init?(_:)` will accept the item, without reading
    /// a folder's contents. Any folder opens, as a book, a site, or a project.
    static func canOpen(_ url: URL) -> Bool {
        guard url.isFileURL,
              let values = try? url.resolvingSymlinksInPath().resourceValues(forKeys: [.isDirectoryKey, .isPackageKey]),
              values.isPackage != true else { return false }
        if values.isDirectory == true { return true }
        return ReaderSelection(url) != nil
    }
}

/// A web view that hands dropped files to mdPress to open, instead of trying
/// to show them in the page.
final class FileDropWebView: WKWebView {
    /// The Markdown editor can claim a Finder drop before the window opens
    /// files in tabs. Readers and text drags keep their normal behavior.
    var imageDrop: (([URL]) -> ((CGPoint) -> Void)?)?
    private var pendingImageDrop: ((CGPoint) -> Void)?
    /// Lets the page receive files mdPress can't open, such as images
    /// dropped in the Markdown editor. Readers ignore them.
    var passesOtherFiles = false
    /// The keys that may have been typed over a selection, oldest first. The
    /// reader hands them to the inline editor the first of them opens.
    private var typedKeys: [NSEvent] = []
    /// Since when keys wait for an inline editor to open, if one is opening.
    private var holdingSince: TimeInterval?
    private static let keyLifetime: TimeInterval = 2
    /// Keys typed while the page still handles an earlier one, oldest first.
    /// WebKit would queue them, and if the earlier key opened an inline editor
    /// they reached it as plain letters, ahead of the same keys sent again.
    private var waitingKeys: [NSEvent] = []
    /// Counts the times the page was asked whether it is done with a key.
    private var pageChecks = 0
    private var isPageHandlingKey = false
    /// The editor is open, and its keys wait for WebKit to know it.
    private var isReplayingKeys = false
    private var dropSequence: Int?

    /// Drops the keys meant for a page that is going away.
    func forgetKeys() {
        typedKeys.removeAll()
        waitingKeys.removeAll()
        holdingSince = nil
        isPageHandlingKey = false
        pageChecks += 1
    }

    override func keyDown(with event: NSEvent) {
        guard !hold(event) else { return }
        super.keyDown(with: event)
        if typedKeys.last === event { waitForPage() }
    }

    /// Cut and Paste over a selection reach the page as key equivalents.
    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        guard event.type == .keyDown, window?.firstResponder === self else { return super.performKeyEquivalent(with: event) }
        if hold(event) { return true }
        let handled = super.performKeyEquivalent(with: event)
        if typedKeys.last === event { waitForPage() }
        return handled
    }

    /// A press selects something else, so earlier keys were not typed over it.
    override func mouseDown(with event: NSEvent) {
        sendWaitingKeys()
        typedKeys.removeAll()
        super.mouseDown(with: event)
    }

    /// Remembers a key, and returns whether it waits for an inline editor
    /// instead of going to the page.
    private func hold(_ event: NSEvent) -> Bool {
        let now = ProcessInfo.processInfo.systemUptime
        if !isReplayingKeys, let since = holdingSince, now - since >= Self.keyLifetime { holdingSince = nil }
        if !isReplayingKeys { typedKeys.removeAll { now - $0.timestamp >= Self.keyLifetime } }
        // One press arrives both as a key equivalent and as a key.
        if typedKeys.last === event { return holdingSince != nil || waitingKeys.last === event }
        guard Self.replacesSelection(event) else {
            if holdingSince == nil {
                sendWaitingKeys()
                typedKeys.removeAll()
            }
            return false
        }
        typedKeys.append(event)
        if holdingSince != nil { return true }
        if isPageHandlingKey { waitingKeys.append(event) }
        return isPageHandlingKey
    }

    /// Keeps later keys until the page has handled the one just sent to it. By
    /// then it has asked for an inline editor if the key was typed over a
    /// selection. Text being edited takes its keys at once.
    private func waitForPage() {
        guard holdingSince == nil, inputContext == nil else { return }
        isPageHandlingKey = true
        pageChecks += 1
        let check = pageChecks
        // WebKit runs this after the key, in the order they were sent.
        callAsyncJavaScript("return true", arguments: [:], in: nil, in: .defaultClient) { [weak self] _ in
            guard let self, check == pageChecks else { return }
            sendWaitingKeys()
        }
    }

    /// Sends the keys that waited on to the page, which opened no editor.
    private func sendWaitingKeys() {
        isPageHandlingKey = false
        let keys = waitingKeys
        waitingKeys.removeAll()
        guard !keys.isEmpty, window?.firstResponder === self else { return }
        keys.forEach(send)
        if typedKeys.last === keys.last { waitForPage() }
    }

    private func send(_ event: NSEvent) {
        guard event.modifierFlags.contains(.command) else { return super.keyDown(with: event) }
        switch event.charactersIgnoringModifiers?.lowercased() {
        case "x": NSApp.sendAction(#selector(NSText.cut(_:)), to: self, from: nil)
        case "v": NSApp.sendAction(#selector(NSText.paste(_:)), to: self, from: nil)
        default: break
        }
    }

    private static func replacesSelection(_ event: NSEvent) -> Bool {
        let key = event.charactersIgnoringModifiers?.lowercased() ?? ""
        if event.modifierFlags.contains(.command) { return key == "x" || key == "v" }
        guard !event.modifierFlags.contains(.control), let code = key.unicodeScalars.first?.value else { return false }
        // Escape, Tab, and the arrow and function keys move on instead.
        return code != 0x1b && code != 0x09 && !(0xF700...0xF8FF).contains(code)
    }

    /// Keeps the keys typed from here on for the inline editor about to open.
    func holdKeys() {
        holdingSince = ProcessInfo.processInfo.systemUptime
        // They are among the typed keys, which the editor gets.
        isPageHandlingKey = false
        waitingKeys.removeAll()
    }

    /// Forgets the keys held for an editor that did not open.
    func dropKeys() {
        holdingSince = nil
        typedKeys.removeAll()
    }

    /// Sends the held keys again, now that the page has moved focus to the
    /// inline editor. WebKit learns a moment later that the focus is in text.
    /// Until then the view has no input context, and a key would skip the
    /// input method: the first letter of a Pinyin word came out as a letter.
    /// A busy Mac can take seconds, and no key gets old or overtakes meanwhile.
    func replayKeys() async {
        let opened = ProcessInfo.processInfo.systemUptime
        typedKeys.removeAll { opened - $0.timestamp >= Self.keyLifetime }
        window?.makeFirstResponder(self)
        holdingSince = opened
        isReplayingKeys = true
        defer { isReplayingKeys = false }
        let deadline = ContinuousClock.now + .seconds(4)
        while !acceptsComposition, holdingSince != nil, window?.firstResponder === self, ContinuousClock.now < deadline {
            try? await Task.sleep(for: .milliseconds(4))
        }
        holdingSince = nil
        let keys = typedKeys
        typedKeys.removeAll()
        guard window?.firstResponder === self else { return }
        keys.forEach(send)
    }

    /// Whether a key sent now goes through the input method. Asking for the
    /// current context also makes AppKit switch to the one of this view.
    private var acceptsComposition: Bool {
        guard let inputContext else { return false }
        return window?.isKeyWindow != true || NSTextInputContext.current === inputContext
    }

    private var dropOperation: NSDragOperation?

    override func draggingEntered(_ sender: NSDraggingInfo) -> NSDragOperation {
        dropSequence = nil
        pendingImageDrop = nil
        let urls = ReaderFileDrop.fileURLs(on: sender.draggingPasteboard)
        // Drags that start inside mdPress, such as text moved in the editor, stay with the page.
        guard !urls.isEmpty, sender.draggingSource == nil else {
            return super.draggingEntered(sender)
        }
        if let insert = imageDrop?(urls), let operation = ReaderFileDrop.operation(for: sender.draggingSourceOperationMask) {
            pendingImageDrop = insert
            dropSequence = sender.draggingSequenceNumber
            dropOperation = operation
            return operation
        }
        if ReaderFileDrop.canOpenAny(urls), let operation = ReaderFileDrop.operation(for: sender.draggingSourceOperationMask) {
            dropSequence = sender.draggingSequenceNumber
            dropOperation = operation
            if let window { ReaderFileDrop.setTargeted?(window, true) }
            return operation
        }
        return passesOtherFiles ? super.draggingEntered(sender) : []
    }

    override func draggingUpdated(_ sender: NSDraggingInfo) -> NSDragOperation {
        if ownsDrop(sender) { return dropOperation ?? [] }
        if passesOtherFiles || ReaderFileDrop.fileURLs(on: sender.draggingPasteboard).isEmpty {
            return super.draggingUpdated(sender)
        }
        return []
    }

    override func draggingExited(_ sender: NSDraggingInfo?) {
        if let sender, ownsDrop(sender) {
            endDrop()
        } else {
            super.draggingExited(sender)
        }
    }

    override func prepareForDragOperation(_ sender: NSDraggingInfo) -> Bool {
        ownsDrop(sender) || super.prepareForDragOperation(sender)
    }

    override func performDragOperation(_ sender: NSDraggingInfo) -> Bool {
        guard ownsDrop(sender) else { return super.performDragOperation(sender) }
        if let insert = pendingImageDrop {
            let point = convert(sender.draggingLocation, from: nil)
            endDrop()
            insert(CGPoint(x: point.x, y: isFlipped ? point.y : bounds.height - point.y))
            return true
        }
        let urls = ReaderFileDrop.fileURLs(on: sender.draggingPasteboard)
        let replacing = ReaderFileDrop.replacesCurrentTab
        let window = window
        endDrop()
        guard let window else { return false }
        // Let the drag session finish before a sheet or a new tab appears.
        DispatchQueue.main.async { ReaderFileDrop.open?(urls, window, replacing) }
        return true
    }

    private func ownsDrop(_ sender: NSDraggingInfo) -> Bool {
        dropSequence != nil && sender.draggingSequenceNumber == dropSequence
    }

    private func endDrop() {
        dropSequence = nil
        dropOperation = nil
        pendingImageDrop = nil
        if let window { ReaderFileDrop.setTargeted?(window, false) }
    }
}

/// Whether files are being dragged over a reader window.
@MainActor
final class ReaderFileDropState: ObservableObject {
    @Published var isTargeted = false
}

/// Accepts files dropped on the parts of a reader window that are drawn by
/// SwiftUI: the sidebar, the start page, and documents shown without a web view.
struct ReaderFileDropDelegate: DropDelegate {
    let state: ReaderFileDropState
    let open: ([URL], Bool) -> Void

    private var urls: [URL] { ReaderFileDrop.fileURLs(on: NSPasteboard(name: .drag)) }

    func validateDrop(info: DropInfo) -> Bool {
        ReaderFileDrop.canOpenAny(urls)
    }

    func dropEntered(info: DropInfo) {
        state.isTargeted = ReaderFileDrop.canOpenAny(urls)
    }

    func dropUpdated(info: DropInfo) -> DropProposal? {
        DropProposal(operation: state.isTargeted ? .copy : .forbidden)
    }

    func dropExited(info: DropInfo) {
        state.isTargeted = false
    }

    func performDrop(info: DropInfo) -> Bool {
        state.isTargeted = false
        let dropped = urls
        let replacing = ReaderFileDrop.replacesCurrentTab
        guard ReaderFileDrop.canOpenAny(dropped) else { return false }
        DispatchQueue.main.async { open(dropped, replacing) }
        return true
    }
}

/// Outlines the window while files are dragged over it, and says what a drop will do.
struct ReaderFileDropOverlay: View {
    @ObservedObject var state: ReaderFileDropState
    /// Whether the tab already shows something that ⌥ could replace.
    let hasDocument: Bool

    var body: some View {
        ZStack {
            if state.isTargeted { highlight }
        }
        .animation(ReaderLook.quick, value: state.isTargeted)
    }

    private var highlight: some View {
        ZStack {
            RoundedRectangle(cornerRadius: ReaderLook.cornerLarge)
                .fill(Color.accentColor.opacity(0.06))
            RoundedRectangle(cornerRadius: ReaderLook.cornerLarge)
                .strokeBorder(Color.accentColor.opacity(0.8), style: StrokeStyle(lineWidth: 2, dash: [8, 5]))
            VStack(spacing: 6) {
                Label(words("Drop to Open", "松开以打开"), systemImage: "arrow.down.doc")
                    .font(.headline)
                if hasDocument {
                    Text(words("Hold ⌥ to replace this tab’s document", "按住 ⌥ 替换当前标签页的文档"))
                        .font(.callout)
                        .foregroundColor(.secondary)
                }
            }
            .padding(.horizontal, 18)
            .padding(.vertical, 12)
            .background(.regularMaterial, in: RoundedRectangle(cornerRadius: ReaderLook.cornerLarge))
        }
        .padding(8)
        .allowsHitTesting(false)
        .transition(.opacity)
        .accessibilityHidden(true)
    }
}
