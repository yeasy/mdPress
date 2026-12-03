import AppKit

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
    let blankPoint = first.convertPoint(fromScreen: NSPoint(x: barRect.minX + 1, y: barRect.midY))
    let blankDoubleClick = readerContextFixtureClick(.leftMouseDown, modifiers: [], point: blankPoint, in: first, count: 2)
    precondition(ReaderTabContextMenu.newTabWindow(for: blankDoubleClick) === first)
    var newTabCount = 0
    let monitor = ReaderTabContextMenu(newTab: { window in
        precondition(window === first)
        newTabCount += 1
        return true
    }, makeItems: { _, _ in [] })
    withExtendedLifetime(monitor) { app.sendEvent(blankDoubleClick) }
    precondition(newTabCount == 1)
    for point in [tabPoint, NSPoint(x: 20, y: 20)] {
        let doubleClick = readerContextFixtureClick(.leftMouseDown, modifiers: [], point: point, in: first, count: 2)
        precondition(ReaderTabContextMenu.newTabWindow(for: doubleClick) == nil)
    }
    let blankSingleClick = readerContextFixtureClick(.leftMouseDown, modifiers: [], point: blankPoint, in: first)
    precondition(ReaderTabContextMenu.newTabWindow(for: blankSingleClick) == nil)
    let blankRightClick = readerContextFixtureClick(.rightMouseDown, modifiers: [], point: blankPoint, in: first)
    let blankMenu = ReaderTabContextMenu.presentation(for: blankRightClick) { source, clicked in
        precondition(source === first && clicked == nil)
        return [NSMenuItem(title: "New Tab", action: nil, keyEquivalent: "")]
    }
    precondition(blankMenu?.menu.items.map(\.title) == ["New Tab"])

    guard let plus = (tabBar.accessibilityChildren() ?? []).compactMap({ $0 as? NSAccessibilityProtocol })
        .first(where: { $0.accessibilityRole() == .button }) else {
        preconditionFailure("AppKit did not expose the native new tab button")
    }
    let plusRect = plus.accessibilityFrame()
    let plusPoint = first.convertPoint(fromScreen: NSPoint(x: plusRect.midX, y: plusRect.midY))
    let plusDoubleClick = readerContextFixtureClick(.leftMouseDown, modifiers: [], point: plusPoint, in: first, count: 2)
    precondition(ReaderTabContextMenu.newTabWindow(for: plusDoubleClick) == nil)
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
