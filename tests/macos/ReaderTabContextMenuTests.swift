import AppKit

@MainActor
func verifyReaderTabContextMenu() {
    let first = makeReaderContextFixtureWindow()
    let second = makeReaderContextFixtureWindow()
    defer {
        first.close()
        second.close()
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
            return NSMenuItem(title: "Open Beside", action: nil, keyEquivalent: "")
        }
        guard let presentation else { preconditionFailure("A native tab's contextual click should present a menu") }
        precondition(presentation.view === buttons[1])
        precondition(presentation.menu.items.first?.title == "Open Beside")
        precondition(presentation.menu.items.first(where: { $0.action == #selector(NSWindow.performClose(_:)) })?.target === second)
        precondition(!buttons[1].menu(for: event)!.items.contains(where: { $0.title == "Open Beside" }),
                     "Augmenting the menu must not mutate AppKit's original")
        precondition(ReaderTabContextMenu.presentation(for: event) { _, _ in nil } == nil)
    }

    let ordinaryClick = readerContextFixtureClick(.leftMouseDown, modifiers: [], point: tabPoint, in: first)
    let contentClick = readerContextFixtureClick(.rightMouseDown, modifiers: [], point: NSPoint(x: 20, y: 20), in: first)
    for event in [ordinaryClick, contentClick] {
        precondition(ReaderTabContextMenu.presentation(for: event) { _, _ in
            preconditionFailure("Only contextual clicks on native tabs can be augmented")
        } == nil)
    }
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
                                       point: NSPoint, in window: NSWindow) -> NSEvent {
    NSEvent.mouseEvent(with: type, location: point, modifierFlags: modifiers, timestamp: 0,
                       windowNumber: window.windowNumber, context: nil, eventNumber: 0,
                       clickCount: 1, pressure: 1)!
}
