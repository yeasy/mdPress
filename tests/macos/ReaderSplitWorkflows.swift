import AppKit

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
