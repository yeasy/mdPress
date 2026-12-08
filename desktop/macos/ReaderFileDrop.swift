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
    /// Lets the page receive files mdPress can't open, such as images
    /// dropped in the Markdown editor. Readers ignore them.
    var passesOtherFiles = false
    /// The key last pressed in the page, which the reader hands to an inline
    /// editor opened by it so that typing over a selection replaces it.
    private(set) var lastKeyDown: NSEvent?
    private var dropSequence: Int?

    override func keyDown(with event: NSEvent) {
        lastKeyDown = event
        super.keyDown(with: event)
    }

    /// Cut and Paste over a selection reach the page as key equivalents.
    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        if event.type == .keyDown, window?.firstResponder === self { lastKeyDown = event }
        return super.performKeyEquivalent(with: event)
    }

    /// Sends the last key again, once the page has moved focus to where it belongs.
    func replayLastKey(within seconds: TimeInterval = 2) {
        guard let event = lastKeyDown, ProcessInfo.processInfo.systemUptime - event.timestamp < seconds else { return }
        lastKeyDown = nil
        window?.makeFirstResponder(self)
        guard event.modifierFlags.contains(.command) else { return keyDown(with: event) }
        switch event.charactersIgnoringModifiers?.lowercased() {
        case "x": NSApp.sendAction(#selector(NSText.cut(_:)), to: self, from: nil)
        case "v": NSApp.sendAction(#selector(NSText.paste(_:)), to: self, from: nil)
        default: break
        }
    }
    private var dropOperation: NSDragOperation?

    override func draggingEntered(_ sender: NSDraggingInfo) -> NSDragOperation {
        dropSequence = nil
        let urls = ReaderFileDrop.fileURLs(on: sender.draggingPasteboard)
        // Drags that start inside mdPress, such as text moved in the editor, stay with the page.
        guard !urls.isEmpty, sender.draggingSource == nil else {
            return super.draggingEntered(sender)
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
        .animation(.easeOut(duration: 0.12), value: state.isTargeted)
    }

    private var highlight: some View {
        ZStack {
            RoundedRectangle(cornerRadius: 10)
                .fill(Color.accentColor.opacity(0.06))
            RoundedRectangle(cornerRadius: 10)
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
            .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 10))
        }
        .padding(8)
        .allowsHitTesting(false)
        .transition(.opacity)
        .accessibilityHidden(true)
    }
}
