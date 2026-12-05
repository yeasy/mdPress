import AppKit

@MainActor
final class ReaderTabContextMenu {
    private var monitor: Monitor?

    init(openDraft: @escaping (NSWindow) -> Bool, makeItems: @escaping (NSWindow, NSWindow?) -> [NSMenuItem]) {
        if let token = NSEvent.addLocalMonitorForEvents(matching: [.rightMouseDown, .leftMouseDown], handler: { event in
            if let window = Self.draftWindow(for: event), openDraft(window) { return nil }
            guard let presentation = Self.presentation(for: event, makeItems: makeItems) else { return event }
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

    static func draftWindow(for event: NSEvent) -> NSWindow? {
        let modifiers: NSEvent.ModifierFlags = [.control, .command, .option, .shift]
        guard event.type == .leftMouseDown, event.clickCount == 2, event.modifierFlags.intersection(modifiers).isEmpty,
              let hit = hitTest(event), hit.tab == nil else { return nil }
        return hit.window
    }

    static func presentation(for event: NSEvent, makeItems: (NSWindow, NSWindow?) -> [NSMenuItem])
        -> (menu: NSMenu, view: NSView)? {
        guard event.type == .rightMouseDown || (event.type == .leftMouseDown && event.modifierFlags.contains(.control)),
              let hit = hitTest(event) else { return nil }

        let stockMenu = hit.tab?.menu(for: event)
        let closeAction = #selector(NSWindow.performClose(_:))
        let stockTarget = stockMenu?.items.first(where: { $0.action == closeAction })?.target as? NSWindow
        let clickedWindow: NSWindow?
        if let tab = hit.tab {
            // AppKit's close action identifies even inactive, identically titled tabs.
            if let stockTarget, hit.group.windows.contains(where: { $0 === stockTarget }) {
                clickedWindow = stockTarget
            } else {
                guard let tabs = hit.bar.accessibilityTabs() as? [NSView], tabs.count == hit.group.windows.count,
                      let index = tabs.firstIndex(where: { $0 === tab }) else { return nil }
                clickedWindow = hit.group.windows[index]
            }
        } else {
            clickedWindow = nil
        }
        let items = makeItems(hit.window, clickedWindow)
        guard !items.isEmpty else { return nil }
        let menu = (stockMenu?.copy() as? NSMenu) ?? NSMenu()
        if let clickedWindow, stockTarget !== clickedWindow {
            let close = NSMenuItem(title: words("Close Tab", "关闭标签页"), action: closeAction, keyEquivalent: "")
            close.target = clickedWindow
            menu.addItem(close)
        }
        if !menu.items.isEmpty { menu.insertItem(.separator(), at: 0) }
        for (index, item) in items.enumerated() { menu.insertItem(item, at: index) }
        return (menu, hit.tab ?? hit.bar)
    }

    private static func hitTest(_ event: NSEvent)
        -> (window: NSWindow, group: NSWindowTabGroup, bar: NSView, tab: NSView?)? {
        guard let window = event.window, window.attachedSheet == nil,
              let group = window.tabGroup, group.isTabBarVisible, !group.isOverviewVisible else { return nil }
        let screenPoint = window.convertPoint(toScreen: event.locationInWindow)
        guard let bar = (window.accessibilityChildren() ?? []).compactMap({ $0 as? NSView })
            .first(where: { $0.accessibilityRole() == .tabGroup && $0.accessibilityFrame().contains(screenPoint) }) else { return nil }
        let controls = (bar.accessibilityChildren() ?? []).compactMap { $0 as? NSAccessibilityProtocol }
        if let control = controls.first(where: { $0.accessibilityFrame().contains(screenPoint) }) {
            // A native control still owns its hit area if AppKit exposes it without a view.
            guard control.accessibilityRole() == .radioButton, let tab = control as? NSView else { return nil }
            return (window, group, bar, tab)
        }
        if let parent = bar.superview,
           bar.hitTest(parent.convert(event.locationInWindow, from: nil)) is NSControl { return nil }
        return (window, group, bar, nil)
    }
}
