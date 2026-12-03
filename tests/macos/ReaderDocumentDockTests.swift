import AppKit

@MainActor
func verifyReaderDocumentDock() {
    let leftDocument = makeScrollableReaderFixture()
    let rightDocument = makeScrollableReaderFixture()
    let left = ReaderDocumentDock(document: leftDocument)
    let right = ReaderDocumentDock(document: rightDocument)
    let firstWindow = makeReaderDockWindow(width: 1_280, dock: left)
    let secondWindow = makeReaderDockWindow(width: 900, dock: right)
    defer {
        firstWindow.close()
        secondWindow.close()
    }

    precondition(left.arrangedSubviews.count == 1 && right.arrangedSubviews.count == 1)
    precondition(left.canSplit && !right.canSplit)
    precondition(!right.split(with: left), "A narrow window must remain in single-pane mode")
    precondition(leftDocument.window === firstWindow && rightDocument.window === secondWindow)

    leftDocument.contentView.scroll(to: NSPoint(x: 0, y: 375))
    rightDocument.contentView.scroll(to: NSPoint(x: 0, y: 740))
    let leftPosition = leftDocument.contentView.bounds.origin.y
    let rightPosition = rightDocument.contentView.bounds.origin.y
    precondition(leftPosition != rightPosition)

    precondition(left.split(with: right))
    precondition(left.borrowedDock === right && right.arrangedSubviews.isEmpty)
    precondition(leftDocument.window === firstWindow && rightDocument.window === firstWindow)
    precondition(left.pane(atWindowPoint: centerInWindow(leftDocument)) === left)
    precondition(left.pane(atWindowPoint: centerInWindow(rightDocument)) === right)
    precondition(!right.canSplit && !left.split(with: right))

    let initialWidths = left.arrangedSubviews.map(\.frame.width)
    left.setPosition(570, ofDividerAt: 0)
    precondition(left.arrangedSubviews.map(\.frame.width) != initialWidths, "The native divider must change both pane widths")
    left.setPosition(50, ofDividerAt: 0)
    precondition(left.arrangedSubviews.allSatisfy { $0.frame.width >= 499 }, "Divider dragging must honor minimum pane widths")

    firstWindow.setContentSize(NSSize(width: 820, height: 450))
    precondition(left.arrangedSubviews.allSatisfy { $0.frame.width >= 400 }, "An existing split must shrink without hiding a pane")
    precondition(abs(left.arrangedSubviews.reduce(left.dividerThickness) { $0 + $1.frame.width } - left.bounds.width) < 1)
    precondition(leftDocument.contentView.bounds.origin.y == leftPosition)
    precondition(rightDocument.contentView.bounds.origin.y == rightPosition)

    // Scrolling the borrowed pane must stay independent and survive its return.
    rightDocument.contentView.scroll(to: NSPoint(x: 0, y: 910))
    let updatedRightPosition = rightDocument.contentView.bounds.origin.y
    precondition(updatedRightPosition != rightPosition)
    left.endSplit()
    precondition(left.borrowedDock == nil && left.arrangedSubviews.count == 1)
    precondition(rightDocument.window === secondWindow && right.arrangedSubviews.count == 1)
    precondition(leftDocument.contentView.bounds.origin.y == leftPosition)
    precondition(rightDocument.contentView.bounds.origin.y == updatedRightPosition)
    precondition(left.arrangedSubviews[0].frame == left.bounds && right.arrangedSubviews[0].frame == right.bounds)

    firstWindow.setContentSize(NSSize(width: 1_280, height: 450))
    precondition(left.split(with: right))
    right.detach()
    precondition(left.borrowedDock == nil && rightDocument.window === secondWindow)
    precondition(!NSApplication.shared.isActive)
}

@MainActor
private func makeScrollableReaderFixture() -> NSScrollView {
    let reader = NSScrollView()
    reader.documentView = NSView(frame: NSRect(x: 0, y: 0, width: 300, height: 1_800))
    return reader
}

@MainActor
private func makeReaderDockWindow(width: CGFloat, dock: ReaderDocumentDock) -> NSWindow {
    let frame = NSRect(x: -4_000, y: -4_000, width: width, height: 450)
    let window = NSWindow(contentRect: frame, styleMask: [.titled, .resizable],
                          backing: .buffered, defer: false)
    window.setFrameOrigin(frame.origin)
    window.alphaValue = 0
    window.ignoresMouseEvents = true
    window.isReleasedWhenClosed = false
    window.contentView = dock
    return window
}

@MainActor
private func centerInWindow(_ view: NSView) -> NSPoint {
    view.convert(NSPoint(x: view.bounds.midX, y: view.bounds.midY), to: nil)
}
