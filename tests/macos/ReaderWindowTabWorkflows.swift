import AppKit

@main
struct ReaderWindowTabWorkflows {
    @MainActor
    static func main() {
        NSApplication.shared.setActivationPolicy(.accessory)
        NSWindow.allowsAutomaticWindowTabbing = false

        let first = makeWindow()
        var attachCount = 0
        let firstAnchor = ReaderWindowTabs.Anchor(configuration: .init(parentWindowNumber: nil, title: "First") { window in
            precondition(window === first)
            attachCount += 1
        })
        first.contentView = firstAnchor
        first.orderFrontRegardless()
        precondition(first.tabGroup?.isTabBarVisible == false)

        let second = makeWindow()
        second.contentView = ReaderWindowTabs.Anchor(configuration: .init(parentWindowNumber: first.windowNumber, title: "Second"))
        precondition(first.tabGroup?.windows == [first, second])
        precondition(first.tabGroup?.selectedWindow === second && first.tabGroup?.isTabBarVisible == true)
        precondition(second.tab.title == "Second")

        firstAnchor.configuration = .init(parentWindowNumber: nil, title: "Updated")
        firstAnchor.attach()
        precondition(first.tab.title == "Updated" && attachCount == 1)

        let independent = makeWindow()
        independent.contentView = ReaderWindowTabs.Anchor(configuration: .init(parentWindowNumber: nil, title: "Separate"))
        independent.orderFrontRegardless()
        precondition(independent.tabGroup?.windows == [independent])
        precondition(first.tabGroup?.windows == [first, second])

        second.close()
        precondition(first.tabGroup?.isTabBarVisible == false)
        let closedOrigin = first.windowNumber
        first.close()

        let fallback = makeWindow()
        fallback.contentView = ReaderWindowTabs.Anchor(configuration: .init(parentWindowNumber: closedOrigin, title: "Fallback"))
        precondition(independent.tabGroup?.windows == [independent, fallback])
        precondition(independent.tabGroup?.selectedWindow === fallback)
        fallback.close()
        independent.close()
        print("Reader window and tab workflows passed")
    }

    @MainActor
    private static func makeWindow() -> NSWindow {
        let frame = NSRect(x: -4000, y: -4000, width: 320, height: 260)
        let window = NSWindow(contentRect: frame, styleMask: [.titled, .closable, .resizable], backing: .buffered, defer: false)
        window.setFrameOrigin(frame.origin)
        window.isReleasedWhenClosed = false
        return window
    }
}
