import AppKit
import SwiftUI

struct ReaderDocumentHost<Content: View>: NSViewRepresentable {
    let content: Content
    let onDock: (ReaderDocumentDock) -> Void

    func makeNSView(context: Context) -> ReaderDocumentDock {
        let host = NSHostingView(rootView: content)
        host.sizingOptions = []
        let dock = ReaderDocumentDock(document: host)
        dock.onDock = onDock
        return dock
    }

    func updateNSView(_ dock: ReaderDocumentDock, context: Context) {
        dock.onDock = onDock
        (dock.documentView as? NSHostingView<Content>)?.rootView = content
    }

    static func dismantleNSView(_ dock: ReaderDocumentDock, coordinator: ()) {
        dock.detach()
    }
}

@MainActor
final class ReaderDocumentDock: NSSplitView, NSSplitViewDelegate {
    private static let minimumPaneWidth: CGFloat = 500

    let documentView: NSView
    var onDock: ((ReaderDocumentDock) -> Void)?
    /// Takes an Escape the document had no use for. False leaves it to the window.
    var onEscape: () -> Bool = { false }
    private(set) var borrowedDock: ReaderDocumentDock?
    private weak var borrowingDock: ReaderDocumentDock?
    private let slot = NSView()
    private weak var reportedWindow: NSWindow?

    var canSplit: Bool {
        borrowingDock == nil && availablePaneWidth >= 2 * Self.minimumPaneWidth
    }

    init(document: NSView) {
        documentView = document
        super.init(frame: .zero)
        isVertical = true
        dividerStyle = .thin
        delegate = self
        document.frame = slot.bounds
        document.autoresizingMask = [.width, .height]
        slot.addSubview(document)
        addArrangedSubview(slot)
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) { nil }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        guard let window, window !== reportedWindow else { return }
        reportedWindow = window
        onDock?(self)
    }

    // Web pages pass the key on, and text views the command.
    override func keyDown(with event: NSEvent) {
        let modifiers = event.modifierFlags.intersection([.command, .control, .option, .shift])
        if event.keyCode == 53, modifiers.isEmpty, onEscape() { return }
        super.keyDown(with: event)
    }

    override func cancelOperation(_ sender: Any?) {
        if !onEscape() { nextResponder?.doCommand(by: #selector(cancelOperation(_:))) }
    }

    func split(with other: ReaderDocumentDock) -> Bool {
        guard canSplit, self !== other, borrowedDock == nil, other.borrowedDock == nil,
              other.borrowingDock == nil, other.slot.superview === other else { return false }

        // Keep each tab's own workspace and view bindings while hosting both documents here.
        borrowedDock = other
        other.borrowingDock = self
        other.slot.removeFromSuperview()
        addArrangedSubview(other.slot)
        adjustSubviews()
        setPosition(availablePaneWidth / 2, ofDividerAt: 0)
        return true
    }

    func endSplit() {
        guard let other = borrowedDock else { return }

        other.slot.removeFromSuperview()
        borrowedDock = nil
        other.borrowingDock = nil
        other.addArrangedSubview(other.slot)
        other.adjustSubviews()
        adjustSubviews()
    }

    func detach() {
        borrowingDock?.endSplit()
        endSplit()
    }

    func pane(atWindowPoint point: NSPoint) -> ReaderDocumentDock? {
        guard borrowingDock == nil else { return nil }

        let location = convert(point, from: nil)
        if slot.frame.contains(location) { return self }
        if let other = borrowedDock, other.slot.frame.contains(location) { return other }
        return nil
    }

    private var availablePaneWidth: CGFloat { max(0, bounds.width - dividerThickness) }
    private var minimumPaneWidth: CGFloat { min(Self.minimumPaneWidth, floor(availablePaneWidth / 2)) }

    func splitView(_ splitView: NSSplitView, constrainMinCoordinate proposedMinimumPosition: CGFloat,
                   ofSubviewAt dividerIndex: Int) -> CGFloat {
        proposedMinimumPosition + minimumPaneWidth
    }

    func splitView(_ splitView: NSSplitView, constrainMaxCoordinate proposedMaximumPosition: CGFloat,
                   ofSubviewAt dividerIndex: Int) -> CGFloat {
        proposedMaximumPosition - minimumPaneWidth
    }

    func splitView(_ splitView: NSSplitView, resizeSubviewsWithOldSize oldSize: NSSize) {
        guard let other = borrowedDock else {
            if borrowingDock == nil { slot.frame = bounds }
            return
        }

        let previousWidth = oldSize.width - dividerThickness
        let fraction = previousWidth > 0 ? slot.frame.width / previousWidth : 0.5
        let leftWidth = max(minimumPaneWidth, min(availablePaneWidth - minimumPaneWidth,
                                                  round(availablePaneWidth * fraction)))
        slot.frame = NSRect(x: bounds.minX, y: bounds.minY, width: leftWidth, height: bounds.height)
        other.slot.frame = NSRect(x: slot.frame.maxX + dividerThickness, y: bounds.minY,
                                  width: availablePaneWidth - leftWidth, height: bounds.height)
    }
}
