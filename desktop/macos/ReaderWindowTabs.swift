import AppKit
import SwiftUI

/// Associates a SwiftUI scene with its native reader window and, when requested,
/// joins the originating window's tab group before the new scene is presented.
struct ReaderWindowTabs: NSViewRepresentable {
    let parentWindowNumber: Int?
    let title: String
    var tooltip: String? = nil
    var resolveParent: ((Int) -> NSWindow?)? = nil
    var onWindow: (NSWindow) -> Void = { _ in }

    func makeNSView(context: Context) -> Anchor {
        Anchor(configuration: self)
    }

    func updateNSView(_ anchor: Anchor, context: Context) {
        anchor.configuration = self
        anchor.attach()
    }

    final class Anchor: NSView {
        private static let readerIdentifier = "mdPress.reader"

        var configuration: ReaderWindowTabs
        private weak var attachedWindow: NSWindow?

        init(configuration: ReaderWindowTabs) {
            self.configuration = configuration
            super.init(frame: .zero)
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { nil }

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            attach()
        }

        func attach() {
            guard let window else { return }
            if window.tab.title != configuration.title { window.tab.title = configuration.title }
            if window.tab.toolTip != configuration.tooltip { window.tab.toolTip = configuration.tooltip }
            if window.title != configuration.title { window.title = configuration.title }
            guard attachedWindow !== window else { return }
            attachedWindow = window
            window.tabbingIdentifier = Self.readerIdentifier

            if let parent = parentWindow(for: window) {
                if parent.tabGroup?.windows.contains(window) != true {
                    parent.addTabbedWindow(window, ordered: .above)
                }
                if window.tabGroup === parent.tabGroup {
                    window.tabGroup?.selectedWindow = window
                }
            }
            configuration.onWindow(window)
        }

        private func parentWindow(for window: NSWindow) -> NSWindow? {
            guard let number = configuration.parentWindowNumber else { return nil }
            if let parent = configuration.resolveParent?(number), parent !== window { return parent }
            func isReaderWindow(_ candidate: NSWindow) -> Bool {
                candidate !== window && candidate.tabbingIdentifier == Self.readerIdentifier &&
                    (candidate.isVisible || candidate.isMiniaturized)
            }
            if let original = NSApp.window(withWindowNumber: number), isReaderWindow(original) {
                return original
            }
            return NSApp.orderedWindows.first(where: isReaderWindow)
        }
    }
}
