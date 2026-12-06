import AppKit

@main
struct ReaderWindowTabWorkflows {
    @MainActor
    static func main() {
        FileHandle.standardError.write(Data("Starting native window and tab checks\n".utf8))
        let app = NSApplication.shared
        // The accessory policy permits real window creation. The fixtures stay transparent and ignore input.
        precondition(app.setActivationPolicy(.accessory), "Could not enable window creation for the native tab test")
        NSWindow.allowsAutomaticWindowTabbing = false
        // A tab shows the app's icon. A bare test binary has none, so AppKit would ask the icon
        // service for one, and on a hosted runner that request never returns.
        app.applicationIconImage = NSImage(size: NSSize(width: 16, height: 16), flipped: false) { _ in true }

        let first = makeWindow()
        var attachCount = 0
        let firstAnchor = ReaderWindowTabs.Anchor(configuration: .init(parentWindowNumber: nil, title: "First", onWindow: { window in
            precondition(window === first)
            attachCount += 1
        }))
        first.contentView = firstAnchor
        precondition(first.tabGroup?.isTabBarVisible == false)

        FileHandle.standardError.write(Data("Joining the second window to the first tab group\n".utf8))
        let second = makeWindow()
        let firstNumber = first.windowNumber
        second.contentView = ReaderWindowTabs.Anchor(configuration: .init(
            parentWindowNumber: firstNumber, title: "Second", resolveParent: { number in
                precondition(number == firstNumber)
                return first
            }
        ))
        precondition(first.tabGroup?.windows == [first, second])
        precondition(first.tabGroup?.selectedWindow === second && first.tabGroup?.isTabBarVisible == true)
        precondition(second.tab.title == "Second")

        firstAnchor.configuration = .init(parentWindowNumber: nil, title: "Updated")
        firstAnchor.attach()
        precondition(first.tab.title == "Updated" && attachCount == 1)

        let independent = makeWindow()
        independent.contentView = ReaderWindowTabs.Anchor(configuration: .init(parentWindowNumber: nil, title: "Separate"))
        precondition(independent.tabGroup?.windows == [independent])
        precondition(first.tabGroup?.windows == [first, second])

        second.close()
        precondition(first.tabGroup?.isTabBarVisible == false)
        let closedOrigin = first.windowNumber
        first.close()

        FileHandle.standardError.write(Data("Joining a window after its requested parent closed\n".utf8))
        let fallback = makeWindow()
        fallback.contentView = ReaderWindowTabs.Anchor(configuration: .init(
            parentWindowNumber: closedOrigin, title: "Fallback", resolveParent: { number in
                precondition(number == closedOrigin)
                return independent
            }
        ))
        precondition(independent.tabGroup?.windows == [independent, fallback])
        precondition(independent.tabGroup?.selectedWindow === fallback)
        precondition(!app.isActive)
        fallback.close()
        independent.close()
        print("Reader window and tab workflows passed")
    }

    @MainActor
    private static func makeWindow() -> NSWindow {
        let frame = NSRect(x: -4000, y: -4000, width: 320, height: 260)
        let window = NSWindow(contentRect: frame, styleMask: [.titled, .closable, .resizable], backing: .buffered, defer: false)
        window.setFrameOrigin(frame.origin)
        // AppKit can order a tab group when selecting its new tab.
        window.alphaValue = 0
        window.ignoresMouseEvents = true
        window.isReleasedWhenClosed = false
        return window
    }
}
