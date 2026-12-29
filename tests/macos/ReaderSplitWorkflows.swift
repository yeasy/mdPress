import AppKit
import WebKit

@main
struct ReaderSplitWorkflows {
    @MainActor
    static func main() async throws {
        NSApplication.shared.setActivationPolicy(.prohibited)
        NSWindow.allowsAutomaticWindowTabbing = false
        // A tab shows the app's icon. A bare test binary has none, so AppKit would ask the icon
        // service for one, and on a hosted runner that request never returns.
        NSApplication.shared.applicationIconImage = NSImage(size: NSSize(width: 16, height: 16), flipped: false) { _ in true }
        verifyReaderTabContextMenu()
        verifyReaderDocumentDock()
        verifyReaderToolbars()
        try await verifyReaderSplitPosition()
        precondition(!NSApplication.shared.isActive)
        print("Reader split workflows passed")
    }

    @MainActor
    private static func verifyReaderToolbars() {
        let find = ReaderToolbar.Control(id: .find, title: "Find", symbol: "magnifyingglass") {}
        let exit = ReaderToolbar.Control(id: .exitSplit, title: "Exit Split", symbol: "rectangle") {}
        let left = ReaderToolbar.Anchor(configuration: ReaderToolbar(controls: [find], showsTitle: true))
        let right = ReaderToolbar.Anchor(configuration: ReaderToolbar(controls: [find], showsTitle: true))
        let frame = NSRect(x: -5000, y: -5000, width: 400, height: 300)
        let leftWindow = NSWindow(contentRect: frame, styleMask: .titled, backing: .buffered, defer: false)
        let rightWindow = NSWindow(contentRect: frame, styleMask: .titled, backing: .buffered, defer: false)
        leftWindow.contentView = left
        rightWindow.contentView = right
        precondition(leftWindow.toolbar?.identifier != rightWindow.toolbar?.identifier,
                     "Each window needs an independent toolbar configuration")

        for controls in [[find, exit], [find]] {
            left.configuration = ReaderToolbar(controls: controls, showsTitle: true)
            left.updateToolbar()
            precondition(leftWindow.toolbar?.items.map(\.itemIdentifier) == [.flexibleSpace] + controls.map(\.id))
            precondition(rightWindow.toolbar?.items.map(\.itemIdentifier) == [.flexibleSpace, .find])
        }
    }
}

@MainActor
func verifyReaderTabContextMenu() {
    let app = NSApplication.shared
    let previousDelegate = app.delegate
    let delegate = ReaderContextFixtureDelegate()
    app.delegate = delegate
    let first = makeReaderContextFixtureWindow()
    let second = makeReaderContextFixtureWindow()
    defer {
        first.close()
        second.close()
        app.delegate = previousDelegate
    }
    first.addTabbedWindow(second, ordered: .above)
    first.tabGroup?.selectedWindow = first
    first.orderBack(nil)
    first.displayIfNeeded()
    RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.1))

    guard let tabBar = (first.accessibilityChildren() ?? []).compactMap({ $0 as? NSAccessibilityProtocol })
        .first(where: { $0.accessibilityRole() == .tabGroup }) else {
        preconditionFailure("AppKit did not expose the native tab bar")
    }
    let buttons = (tabBar.accessibilityChildren() ?? []).compactMap({ $0 as? NSView })
        .filter { $0.accessibilityRole() == .radioButton }
    precondition(buttons.count == 2)
    let tabRect = buttons[1].accessibilityFrame()
    let tabPoint = first.convertPoint(fromScreen: NSPoint(x: tabRect.midX, y: tabRect.midY))
    for (type, modifiers) in [(NSEvent.EventType.rightMouseDown, NSEvent.ModifierFlags()), (.leftMouseDown, .control)] {
        let event = readerContextFixtureClick(type, modifiers: modifiers, point: tabPoint, in: first)
        let presentation = ReaderTabContextMenu.presentation(for: event) { source, clicked in
            precondition(source === first)
            precondition(clicked === second, "The inactive tab must be selected even when titles match")
            return [NSMenuItem(title: "New Tab", action: nil, keyEquivalent: ""),
                    NSMenuItem(title: "Open Beside", action: nil, keyEquivalent: "")]
        }
        guard let presentation else { preconditionFailure("A native tab's contextual click should present a menu") }
        precondition(presentation.view === buttons[1])
        precondition(presentation.menu.items.prefix(2).map(\.title) == ["New Tab", "Open Beside"])
        precondition(presentation.menu.items.first(where: { $0.action == #selector(NSWindow.performClose(_:)) })?.target === second)
        precondition(!buttons[1].menu(for: event)!.items.contains(where: { $0.title == "Open Beside" }),
                     "Augmenting the menu must not mutate AppKit's original")
        precondition(ReaderTabContextMenu.presentation(for: event) { _, _ in [] } == nil)
    }

    let ordinaryClick = readerContextFixtureClick(.leftMouseDown, modifiers: [], point: tabPoint, in: first)
    let contentClick = readerContextFixtureClick(.rightMouseDown, modifiers: [], point: NSPoint(x: 20, y: 20), in: first)
    for event in [ordinaryClick, contentClick] {
        precondition(ReaderTabContextMenu.presentation(for: event) { _, _ in
            preconditionFailure("Only contextual clicks on native tabs can be augmented")
        } == nil)
    }

    let barRect = tabBar.accessibilityFrame()
    guard let plus = (tabBar.accessibilityChildren() ?? []).compactMap({ $0 as? NSAccessibilityProtocol })
        .first(where: { $0.accessibilityRole() == .button }) else {
        preconditionFailure("AppKit did not expose the native new tab button")
    }
    let plusRect = plus.accessibilityFrame()
    let blankPoint = first.convertPoint(fromScreen: NSPoint(x: barRect.minX + 1, y: barRect.midY))
    let blankDoubleClick = readerContextFixtureClick(.leftMouseDown, modifiers: [], point: blankPoint, in: first, count: 2)
    precondition(ReaderTabContextMenu.draftWindow(for: blankDoubleClick) === first)
    var draftCount = 0
    let monitor = ReaderTabContextMenu(openDraft: { window in
        precondition(window === first)
        draftCount += 1
        return true
    }, makeItems: { _, _ in [] })
    withExtendedLifetime(monitor) { app.sendEvent(blankDoubleClick) }
    precondition(draftCount == 1)

    // AppKit can stretch the tabs up to the plus button. Exercise any remaining trailing gaps.
    let lastTabEnd = buttons.map { $0.accessibilityFrame().maxX }.max()!
    for (start, end) in [(lastTabEnd, plusRect.minX), (plusRect.maxX, barRect.maxX)] where end - start >= 1 {
        let point = first.convertPoint(fromScreen: NSPoint(x: (start + end) / 2, y: barRect.midY))
        let doubleClick = readerContextFixtureClick(.leftMouseDown, modifiers: [], point: point, in: first, count: 2)
        precondition(ReaderTabContextMenu.draftWindow(for: doubleClick) === first)
    }

    let titlePoint = first.convertPoint(fromScreen: NSPoint(x: barRect.midX, y: barRect.maxY + 1))
    let plusPoint = first.convertPoint(fromScreen: NSPoint(x: plusRect.midX, y: plusRect.midY))
    for point in [tabPoint, titlePoint, plusPoint, NSPoint(x: 20, y: 20)] {
        let doubleClick = readerContextFixtureClick(.leftMouseDown, modifiers: [], point: point, in: first, count: 2)
        precondition(ReaderTabContextMenu.draftWindow(for: doubleClick) == nil)
    }
    let blankSingleClick = readerContextFixtureClick(.leftMouseDown, modifiers: [], point: blankPoint, in: first)
    precondition(ReaderTabContextMenu.draftWindow(for: blankSingleClick) == nil)
    for modifier in [NSEvent.ModifierFlags.command, .control, .option, .shift] {
        let event = readerContextFixtureClick(.leftMouseDown, modifiers: modifier, point: blankPoint, in: first, count: 2)
        precondition(ReaderTabContextMenu.draftWindow(for: event) == nil)
    }
    let blankRightClick = readerContextFixtureClick(.rightMouseDown, modifiers: [], point: blankPoint, in: first)
    let blankMenu = ReaderTabContextMenu.presentation(for: blankRightClick) { source, clicked in
        precondition(source === first && clicked == nil)
        return [NSMenuItem(title: "New Tab", action: nil, keyEquivalent: "")]
    }
    precondition(blankMenu?.menu.items.map(\.title) == ["New Tab"])
}

private final class ReaderContextFixtureDelegate: NSObject, NSApplicationDelegate {
    @objc func newWindowForTab(_ sender: Any?) {}
}

@MainActor
private func makeReaderContextFixtureWindow() -> NSWindow {
    let frame = NSRect(x: -4000, y: -4000, width: 600, height: 400)
    let window = NSWindow(contentRect: frame, styleMask: [.titled, .closable, .resizable, .fullSizeContentView],
                          backing: .buffered, defer: false)
    window.isReleasedWhenClosed = false
    window.alphaValue = 0
    window.ignoresMouseEvents = true
    window.tabbingIdentifier = "mdPress.reader.context.fixture"
    window.title = "Same title"
    window.tab.title = "Same title"
    return window
}

@MainActor
private func readerContextFixtureClick(_ type: NSEvent.EventType, modifiers: NSEvent.ModifierFlags,
                                       point: NSPoint, in window: NSWindow, count: Int = 1) -> NSEvent {
    NSEvent.mouseEvent(with: type, location: point, modifierFlags: modifiers, timestamp: 0,
                       windowNumber: window.windowNumber, context: nil, eventNumber: 0,
                       clickCount: count, pressure: 1)!
}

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
