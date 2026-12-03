import AppKit

@MainActor
final class ReaderTabContextMenu {
    private let makeItem: (NSWindow, NSWindow) -> NSMenuItem?
    private var monitor: Monitor?

    init(makeItem: @escaping (NSWindow, NSWindow) -> NSMenuItem?) {
        self.makeItem = makeItem
        if let token = NSEvent.addLocalMonitorForEvents(matching: [.rightMouseDown, .leftMouseDown], handler: { [weak self] event in
            guard let self, let presentation = Self.presentation(for: event, makeItem: self.makeItem) else { return event }
            NSMenu.popUpContextMenu(presentation.menu, with: event, for: presentation.view)
            return nil
        }) {
            monitor = Monitor(token)
        }
    }

    private final class Monitor {
        private let token: Any

        init(_ token: Any) { self.token = token }

        deinit { NSEvent.removeMonitor(token) }
    }

    static func presentation(for event: NSEvent, makeItem: (NSWindow, NSWindow) -> NSMenuItem?)
        -> (menu: NSMenu, view: NSView)? {
        guard event.type == .rightMouseDown || (event.type == .leftMouseDown && event.modifierFlags.contains(.control)),
              let window = event.window,
              let group = window.tabGroup, group.isTabBarVisible, !group.isOverviewVisible else { return nil }

        // AppKit exposes the tab buttons through accessibility even when a tab is inactive.
        let screenPoint = window.convertPoint(toScreen: event.locationInWindow)
        guard let tabBar = (window.accessibilityChildren() ?? []).compactMap({ $0 as? NSAccessibilityProtocol })
                .first(where: { $0.accessibilityRole() == .tabGroup && $0.accessibilityFrame().contains(screenPoint) }),
              let tab = (tabBar.accessibilityChildren() ?? []).compactMap({ $0 as? NSView })
                .first(where: { $0.accessibilityRole() == .radioButton && $0.accessibilityFrame().contains(screenPoint) }),
              let stockMenu = tab.menu(for: event),
              // Use the window targeted by Close Tab to distinguish identically titled tabs.
              let clickedWindow = stockMenu.items.first(where: { $0.action == #selector(NSWindow.performClose(_:)) })?.target as? NSWindow,
              group.windows.contains(where: { $0 === clickedWindow }),
              let item = makeItem(window, clickedWindow),
              let menu = stockMenu.copy() as? NSMenu else { return nil }

        menu.insertItem(.separator(), at: 0)
        menu.insertItem(item, at: 0)
        return (menu, tab)
    }
}
