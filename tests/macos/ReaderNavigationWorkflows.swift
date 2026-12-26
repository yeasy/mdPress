import AppKit
import SwiftUI

/// Exercise the native scroll view and field delegate without taking focus.
@main
@MainActor
struct ReaderNavigationWorkflows {
    static func main() async throws {
        NSApplication.shared.setActivationPolicy(.accessory)
        let window = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: 360, height: ReaderPageTabBar.height),
                              styleMask: [.titled, .closable], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.alphaValue = 0
        window.ignoresMouseEvents = true
        defer { window.close() }
        verifyTabLimit()
        await verifyTabs(in: window)
        try await verifyQuickOpen(in: window)
        print("Document tab visibility and Quick Open selection passed")
    }

    private static func verifyTabLimit() {
        let tabs = ReaderPageTabs()
        for number in 1...24 {
            tabs.show(ReaderPage(id: "\(number)", title: "Chapter \(number)", keepsOpen: true), in: nil)
        }
        tabs.show(tabs.pages[0], in: nil)
        tabs.show(ReaderPage(id: "25", title: "Chapter 25", keepsOpen: true), in: nil)
        precondition(tabs.pages.count == 24 && tabs.activeID == "25" && tabs.pages.contains { $0.id == tabs.activeID })
        precondition(tabs.recentlyClosed.count == 1 && tabs.recentlyClosed[0].id != "25")
        let closed = tabs.reopenClosed()!
        tabs.show(closed, in: nil)
        precondition(tabs.activeID == closed.id && tabs.pages.contains { $0.id == closed.id })
        precondition(tabs.close(closed.id) != nil, "Closing a reopened document must select another tab")
    }

    private static func find<T: NSView>(_ type: T.Type, in root: NSView) -> T? {
        if let match = root as? T { return match }
        for child in root.subviews {
            if let match = find(type, in: child) { return match }
        }
        return nil
    }

    private static func wait(_ message: String, for condition: () -> Bool) async {
        for _ in 0..<80 {
            if condition() { return }
            try? await Task.sleep(for: .milliseconds(25))
        }
        preconditionFailure(message)
    }

    private static func verifyTabs(in window: NSWindow) async {
        let tabs = ReaderPageTabs()
        for number in 1...12 {
            tabs.show(ReaderPage(id: "\(number)", title: "Chapter \(number)", keepsOpen: true), in: nil)
        }
        let graph = ReaderPageTabBar.GraphTab(isActive: true, select: {}, leave: {}, close: {})
        let host = NSHostingView(rootView: ReaderPageTabBar(tabs: tabs, open: { _ in }))
        window.contentView = host
        window.orderBack(nil)
        func atEnd() -> Bool {
            guard let scroll = find(NSScrollView.self, in: host), let document = scroll.documentView,
                  abs(scroll.documentVisibleRect.width - host.bounds.width) < 2, document.bounds.width > 800 else { return false }
            return abs(scroll.documentVisibleRect.maxX - document.bounds.maxX) < 2
        }
        func atStart() -> Bool {
            guard let scroll = find(NSScrollView.self, in: host) else { return false }
            return scroll.documentVisibleRect.minX < 10
        }
        await wait("On mount, reveal the selected tab, not just its separator", for: atEnd)
        window.setContentSize(NSSize(width: 260, height: ReaderPageTabBar.height))
        await wait("The selected document must stay visible after narrowing the pane") {
            host.bounds.width <= 260 && atEnd()
        }
        tabs.show(tabs.pages[0], in: nil)
        await wait("Return to the first document", for: atStart)
        host.rootView = ReaderPageTabBar(tabs: tabs, open: { _ in }, graph: graph)
        await wait("Opening the graph should reveal its tab", for: atEnd)
        host.rootView = ReaderPageTabBar(tabs: tabs, open: { _ in })
        await wait("Closing the graph should bring the document tab back", for: atStart)
    }

    private static func verifyQuickOpen(in window: NSWindow) async throws {
        let files = FileManager.default
        let folder = files.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try files.createDirectory(at: folder, withIntermediateDirectories: true)
        defer { try? files.removeItem(at: folder) }
        for name in ["Guide.md", "Using Guide.md", "Guide to writing.md"] {
            try name.write(to: folder.appendingPathComponent(name), atomically: true, encoding: .utf8)
        }
        // Only the content index can find this fourth result.
        try "Read the Guide".write(to: folder.appendingPathComponent("Notes.md"), atomically: true, encoding: .utf8)
        let snapshot = try FolderProjectSnapshot.scan(in: folder)
        var opened: String?
        func quickOpen(index: FolderProjectIndex?) -> QuickOpenView {
            QuickOpenView(snapshot: snapshot, index: index, isIndexing: index == nil, readerDirectory: nil,
                          currentFile: "Using Guide.md") { result, _ in opened = result.title }
        }
        let host = NSHostingView(rootView: quickOpen(index: nil))
        window.setContentSize(NSSize(width: 520, height: 385))
        window.appearance = NSAppearance(named: .darkAqua)
        window.contentView = host
        let editor = NSTextView()
        func press(_ selector: Selector) {
            guard let field = find(NSTextField.self, in: host) else { return }
            _ = field.delegate?.control?(field, textView: editor, doCommandBy: selector)
        }
        func submits(_ title: String) -> Bool {
            opened = nil
            press(#selector(NSResponder.insertNewline(_:)))
            return opened == title
        }
        await wait("Start on the current document") { submits("Using Guide.md") }
        let field = find(NSTextField.self, in: host)!
        field.stringValue = "Guide"
        field.delegate?.controlTextDidChange?(.init(name: NSControl.textDidChangeNotification, object: field))
        await wait("Return after typing should open the exact match") { submits("Guide.md") }
        press(#selector(NSResponder.moveDown(_:)))
        await wait("Arrow keys should change the selection") { submits("Guide to writing.md") }
        host.rootView = quickOpen(index: try FolderProjectIndex.build(for: snapshot))
        await wait("Index updates should preserve the row chosen by the user") {
            find(NSTableView.self, in: host)?.numberOfRows == 4 && submits("Guide to writing.md")
        }
    }
}
