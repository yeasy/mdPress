import AppKit
import SwiftUI

struct ReaderToolbar: NSViewRepresentable {
    struct Control {
        let id: NSToolbarItem.Identifier
        let title: String
        let symbol: String
        var help: String? = nil
        let action: () -> Void
    }

    let controls: [Control]
    let showsTitle: Bool

    func makeNSView(context: Context) -> Anchor { Anchor(configuration: self) }

    func updateNSView(_ anchor: Anchor, context: Context) {
        anchor.configuration = self
        anchor.updateToolbar()
    }

    final class Anchor: NSView, NSToolbarDelegate {
        var configuration: ReaderToolbar
        // Native tabs can show different controls, including the split action.
        private let toolbar = NSToolbar(identifier: .init("mdPress.reader.toolbar.\(UUID().uuidString)"))

        init(configuration: ReaderToolbar) {
            self.configuration = configuration
            super.init(frame: .zero)
            toolbar.delegate = self
            toolbar.displayMode = .iconOnly
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { nil }

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            updateToolbar()
        }

        private var identifiers: [NSToolbarItem.Identifier] {
            configuration.controls.flatMap { control in control.id == .find ? [.flexibleSpace, .find] : [control.id] }
        }

        func updateToolbar() {
            guard let window else { return }
            let visibility: NSWindow.TitleVisibility = configuration.showsTitle ? .visible : .hidden
            if window.titleVisibility != visibility { window.titleVisibility = visibility }
            let desired = identifiers
            if !desired.isEmpty, window.toolbar !== toolbar {
                window.toolbarStyle = .unifiedCompact
                window.toolbar = toolbar
            } else if desired.isEmpty, window.toolbar === toolbar {
                window.toolbar = nil
            }
            if toolbar.items.map(\.itemIdentifier) != desired {
                while !toolbar.items.isEmpty { toolbar.removeItem(at: 0) }
                for (index, id) in desired.enumerated() { toolbar.insertItem(withItemIdentifier: id, at: index) }
            }
            for item in toolbar.items {
                if let control = configuration.controls.first(where: { $0.id == item.itemIdentifier }) {
                    update(item, for: control)
                }
            }
        }

        func toolbarDefaultItemIdentifiers(_ toolbar: NSToolbar) -> [NSToolbarItem.Identifier] { identifiers }

        func toolbarAllowedItemIdentifiers(_ toolbar: NSToolbar) -> [NSToolbarItem.Identifier] { identifiers }

        func toolbar(_ toolbar: NSToolbar, itemForItemIdentifier id: NSToolbarItem.Identifier,
                     willBeInsertedIntoToolbar flag: Bool) -> NSToolbarItem? {
            guard let control = configuration.controls.first(where: { $0.id == id }) else { return nil }
            let item = NSToolbarItem(itemIdentifier: id)
            item.target = self
            item.action = #selector(activate(_:))
            item.autovalidates = false
            update(item, for: control)
            return item
        }

        private func update(_ item: NSToolbarItem, for control: Control) {
            guard item.label != control.title else { return }
            item.label = control.title
            item.toolTip = control.help ?? control.title
            item.image = NSImage(systemSymbolName: control.symbol, accessibilityDescription: control.title)
        }

        @objc private func activate(_ item: NSToolbarItem) {
            configuration.controls.first(where: { $0.id == item.itemIdentifier })?.action()
        }
    }
}

extension NSToolbarItem.Identifier {
    static let sidebar = Self("mdPress.reader.sidebar")
    static let find = Self("mdPress.reader.find")
    static let markdownMode = Self("mdPress.reader.markdownMode")
    static let back = Self("mdPress.reader.back")
    static let translation = Self("mdPress.reader.translation")
    static let assistant = Self("mdPress.reader.assistant")
    static let relations = Self("mdPress.reader.relations")
    static let exitSplit = Self("mdPress.reader.exitSplit")
    static let leaveFocus = Self("mdPress.reader.leaveFocus")
    static let books = Self("mdPress.reader.books")
    static let shelf = Self("mdPress.reader.shelf")
}
