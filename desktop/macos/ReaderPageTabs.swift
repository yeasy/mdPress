import AppKit
import SwiftUI
import UniformTypeIdentifiers

/// One document of a book open in its own tab above the reader: a chapter of
/// the built book, a project file, or both when the file is a chapter.
struct ReaderPage: Identifiable, Equatable {
    /// The project file when there is one, otherwise the book chapter.
    let id: String
    var title: String
    var source: String?
    var position: ReadingPosition?
    /// Set while the page is edited, so browsing never replaces it.
    var keepsOpen = false
    fileprivate(set) var isPreview = false

    init(id: String, title: String, source: String? = nil, position: ReadingPosition? = nil, keepsOpen: Bool = false) {
        self.id = id
        self.title = title
        self.source = source
        self.position = position
        self.keepsOpen = keepsOpen
    }

    fileprivate func matches(_ key: String) -> Bool { id == key || source == key || position?.chapter == key }
}

/// The documents a book has open, as in an editor: a single click shows a
/// document in the preview tab, which the next single click reuses; editing
/// it or double-clicking keeps it open in a tab of its own.
@MainActor
final class ReaderPageTabs: ObservableObject {
    /// Whether a single click opens a preview tab (the default) rather than
    /// a tab of its own.
    static let previewPreference = "reader.opensPreviewTabs"
    private static let limit = 24

    @Published private(set) var pages: [ReaderPage] = []
    @Published private(set) var activeID: String?
    private var project: URL?
    private var closed: [ReaderPage] = []
    private var pendingKeep: String?

    static var opensPreviewTabs: Bool {
        UserDefaults.standard.object(forKey: previewPreference) as? Bool ?? true
    }

    /// The documents closed most recently, newest first.
    var recentlyClosed: [ReaderPage] { Array(closed.reversed().prefix(5)) }

    /// Records the document the book now shows.
    func show(_ page: ReaderPage, in project: URL?) {
        if project != self.project {
            self.project = project
            pages = []
            closed = []
            pendingKeep = nil
        }
        let preview = Self.opensPreviewTabs
        var keep = page.keepsOpen || !preview
        var replacesPreview = !keep
        if let pendingKeep, page.matches(pendingKeep) {
            // A double click opens the document in the preview tab's place
            // and keeps it there, as the preview tab would have become.
            keep = true
            replacesPreview = true
            self.pendingKeep = nil
        }
        if let index = pages.firstIndex(where: { $0.id == page.id }) {
            pages[index].title = page.title
            pages[index].source = page.source ?? pages[index].source
            pages[index].position = page.position ?? pages[index].position
            if keep { pages[index].isPreview = false }
        } else {
            var page = page
            page.isPreview = !keep
            if replacesPreview, let index = pages.firstIndex(where: \.isPreview) {
                pages[index] = page
            } else if let active = activeID, let index = pages.firstIndex(where: { $0.id == active }) {
                pages.insert(page, at: index + 1)
            } else {
                pages.append(page)
            }
        }
        activeID = page.id
        trim()
    }

    /// Keeps a document open, or the one opening for this file or chapter.
    func keep(_ key: String) {
        if let index = pages.firstIndex(where: { $0.matches(key) }) {
            pages[index].isPreview = false
        } else {
            pendingKeep = key
        }
    }

    /// Closes a tab and returns the page to show instead when it was the
    /// one on screen. The last tab stays: the reader always shows something.
    func close(_ id: String) -> ReaderPage? {
        guard pages.count > 1, let index = pages.firstIndex(where: { $0.id == id }) else { return nil }
        let page = pages.remove(at: index)
        remember(page)
        guard page.id == activeID else { return nil }
        return pages[min(index, pages.count - 1)]
    }

    /// Closes every tab, leaving the book open with no document on screen.
    func closeAll() {
        pages.forEach(remember)
        pages = []
        activeID = nil
    }

    /// Opens a document again from the list of closed ones, in a tab of its own.
    func reopen(_ page: ReaderPage) -> ReaderPage {
        closed.removeAll { $0.id == page.id }
        var page = page
        page.isPreview = false
        pendingKeep = page.id
        return page
    }

    /// Closes every tab but this one and returns it when it is not the one on screen.
    func closeOthers(than id: String) -> ReaderPage? {
        guard let page = pages.first(where: { $0.id == id }) else { return nil }
        for other in pages where other.id != id { remember(other) }
        pages = [page]
        return page.id == activeID ? nil : page
    }

    func closeTabs(after id: String) -> ReaderPage? {
        guard let index = pages.firstIndex(where: { $0.id == id }) else { return nil }
        let removed = pages[(index + 1)...]
        removed.forEach(remember)
        let activeClosed = removed.contains { $0.id == activeID }
        pages.removeSubrange((index + 1)...)
        return activeClosed ? pages[index] : nil
    }

    func reopenClosed() -> ReaderPage? {
        guard var page = closed.popLast() else { return nil }
        page.isPreview = false
        pendingKeep = page.id
        return page
    }

    func move(_ id: String, before target: String) {
        guard id != target, let from = pages.firstIndex(where: { $0.id == id }) else { return }
        let page = pages.remove(at: from)
        let to = pages.firstIndex(where: { $0.id == target }) ?? pages.count
        pages.insert(page, at: to)
    }

    func neighbor(of id: String?, offset: Int) -> ReaderPage? {
        guard pages.count > 1, let id, let index = pages.firstIndex(where: { $0.id == id }) else { return nil }
        return pages[(index + offset + pages.count) % pages.count]
    }

    private func remember(_ page: ReaderPage) {
        closed.removeAll { $0.id == page.id }
        closed.append(page)
        if closed.count > Self.limit { closed.removeFirst() }
    }

    private func trim() {
        while pages.count > Self.limit, let index = pages.firstIndex(where: { $0.id != activeID }) {
            remember(pages.remove(at: index))
        }
    }
}

/// The tabs of the documents a book has open, above the reader.
struct ReaderPageTabBar: View {
    @ObservedObject var tabs: ReaderPageTabs
    let open: (ReaderPage) -> Void
    /// Opens an untitled draft, from a double click on the bar’s empty space.
    var newFile: (() -> Void)? = nil
    /// Closes the last tab, leaving the book open beside an empty page.
    var closeLast: (() -> Void)? = nil
    /// The Graph's tab, after the documents', once the Graph is open.
    var graph: GraphTab? = nil

    struct GraphTab {
        let isActive: Bool
        let select: () -> Void
        /// Shows the document again, keeping the Graph's tab.
        let leave: () -> Void
        let close: () -> Void
    }

    private static let graphID = "\u{0}graph"
    @AppStorage(ReaderPageTabs.previewPreference) private var opensPreviewTabs = true
    @State private var hovered: String?
    @State private var hoveredClose: String?
    @Environment(\.colorScheme) private var colorScheme

    static let height: CGFloat = 34
    private static let tabHeight: CGFloat = 26
    private static let titleFont = NSFont.systemFont(ofSize: NSFont.preferredFont(forTextStyle: .callout).pointSize,
                                                     weight: .medium)

    /// A tab is as wide as its title, up to a limit, so short titles don't
    /// float in empty space. Measured at the active weight, so switching tabs
    /// doesn't make them jump.
    private static func titleWidth(_ title: String) -> CGFloat {
        let width = (title as NSString).size(withAttributes: [.font: titleFont]).width
        return min(max(ceil(width) + 2, 24), 200)
    }

    var body: some View {
        if !tabs.pages.isEmpty || graph != nil { bar }
    }

    private var bar: some View {
        // The graph keeps the underlying document selected in the model.
        let selected = graph?.isActive == true ? Self.graphID : tabs.activeID
        return GeometryReader { geometry in
            ScrollViewReader { proxy in
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 1) {
                        ForEach(Array(tabs.pages.enumerated()), id: \.element.id) { index, page in
                            // Give scrollTo one target per page. Otherwise it
                            // can stop at the separator before the tab.
                            HStack(spacing: 1) {
                                if index > 0 { separator(between: tabs.pages[index - 1].id, and: page.id) }
                                tab(page)
                            }
                            .id(page.id)
                        }
                        if let graph {
                            if let last = tabs.pages.last { separator(between: last.id, and: Self.graphID) }
                            graphTab(graph)
                                .id(Self.graphID)
                        }
                        emptySpace
                    }
                    .padding(.leading, 6)
                    // The empty space reaches the bar's end, where a double
                    // click opens an untitled draft as in other tabbed editors.
                    .frame(minWidth: geometry.size.width, alignment: .leading)
                    .frame(height: Self.height)
                }
                .onAppear {
                    if let selected { proxy.scrollTo(selected) }
                }
                .onChange(of: geometry.size.width) { _ in
                    if let selected { proxy.scrollTo(selected) }
                }
                .onChange(of: selected) { id in
                    // An animation started during a resize or while the window is
                    // occluded can stall with the selected document offscreen.
                    if let id { proxy.scrollTo(id) }
                }
            }
        }
        .frame(height: Self.height)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color(nsColor: .windowBackgroundColor))
        .overlay(alignment: .bottom) { Divider() }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(words("Open Documents", "打开的文档"))
    }

    /// A faint line between two resting tabs; it gives way beside the open
    /// tab and the one under the pointer, whose own fill sets them apart.
    private func separator(between left: String, and right: String) -> some View {
        let hidden = [left, right].contains { $0 == tabs.activeID || $0 == hovered }
        return Rectangle()
            .fill(Color.primary.opacity(hidden ? 0 : 0.12))
            .frame(width: 1, height: 14)
    }

    @ViewBuilder
    private var emptySpace: some View {
        if let newFile {
            Color.clear
                .frame(minWidth: 48, maxWidth: .infinity, maxHeight: .infinity)
                .contentShape(Rectangle())
                .onTapGesture(count: 2, perform: newFile)
                .contextMenu {
                    Button(words("New Markdown File", "新建 Markdown 文件"), action: newFile)
                }
                .help(words("Double-click for a new Markdown file in a tab of its own", "双击在新标签页中新建 Markdown 文件"))
                .accessibilityElement()
                .accessibilityLabel(words("New Markdown File", "新建 Markdown 文件"))
                .accessibilityAddTraits(.isButton)
                .accessibilityAction { newFile() }
        }
    }

    private func tab(_ page: ReaderPage) -> some View {
        let active = page.id == tabs.activeID && graph?.isActive != true
        let showsClose = (tabs.pages.count > 1 || closeLast != nil) && (active || hovered == page.id)
        let shape = RoundedRectangle(cornerRadius: ReaderLook.cornerMedium, style: .continuous)
        return HStack(spacing: 4) {
            Text(page.title)
                .font(.callout.weight(active ? .medium : .regular))
                .italic(page.isPreview)
                .foregroundStyle(active ? .primary : .secondary)
                .lineLimit(1)
                .truncationMode(.middle)
                .frame(width: Self.titleWidth(page.title), alignment: .leading)
            Button {
                close(page)
            } label: {
                Image(systemName: "xmark")
                    .font(.system(size: ReaderLook.size9, weight: .bold))
                    .frame(width: 16, height: 16)
                    .background(Circle().fill(Color.primary.opacity(hoveredClose == page.id ? 0.1 : 0)))
                    .contentShape(Circle())
            }
            .buttonStyle(.plain)
            .foregroundStyle(.secondary)
            .opacity(showsClose ? 1 : 0)
            .disabled(!showsClose)
            .onHover { inside in
                if inside { hoveredClose = page.id } else if hoveredClose == page.id { hoveredClose = nil }
            }
            .help(words("Close Tab", "关闭标签"))
            .accessibilityLabel(words("Close \(page.title)", "关闭\(page.title)"))
        }
        .padding(.leading, 12)
        .padding(.trailing, 5)
        .frame(height: Self.tabHeight)
        .background {
            // The open document sits raised on the bar; the others show a
            // soft fill under the pointer.
            if active {
                shape.fill(colorScheme == .dark ? Color.white.opacity(0.11) : Color(nsColor: .controlBackgroundColor))
                    .shadow(color: .black.opacity(colorScheme == .dark ? 0.3 : 0.1), radius: 1.5, y: 0.5)
                    .overlay(shape.strokeBorder(Color.primary.opacity(colorScheme == .dark ? 0.06 : 0.08), lineWidth: 0.5))
            } else if hovered == page.id {
                shape.fill(Color.primary.opacity(0.06))
            }
        }
        .contentShape(shape)
        .onHover { inside in
            if inside { hovered = page.id } else if hovered == page.id { hovered = nil }
        }
        .animation(ReaderLook.quick, value: hovered)
        // The double click must not hold back the single click that switches tabs.
        .simultaneousGesture(TapGesture(count: 2).onEnded { tabs.keep(page.id) })
        .onTapGesture { select(page) }
        .onDrag { NSItemProvider(object: page.id as NSString) }
        .onDrop(of: [.plainText], delegate: TabDrop(tabs: tabs, target: page.id))
        .help(page.source ?? page.title)
        .contextMenu { menu(for: page) }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(active ? [.isButton, .isSelected] : .isButton)
        // Pressing the tab opens it; the close button inside it is a named action.
        .accessibilityAction { select(page) }
        .accessibilityAction(named: words("Close", "关闭")) { close(page) }
    }

    /// Shows a document's tab: the one under the Graph is shown again by
    /// leaving the Graph, any other is opened.
    private func select(_ page: ReaderPage) {
        guard page.id != tabs.activeID || graph?.isActive == true else { return }
        if page.id == tabs.activeID { graph?.leave() } else { open(page) }
    }

    private func graphTab(_ graph: GraphTab) -> some View {
        let active = graph.isActive
        let id = Self.graphID
        let title = words("Project Graph", "项目图谱")
        let shape = RoundedRectangle(cornerRadius: ReaderLook.cornerMedium, style: .continuous)
        return HStack(spacing: 4) {
            Label(title, systemImage: "point.3.connected.trianglepath.dotted")
                .labelStyle(.titleAndIcon)
                .font(.callout.weight(active ? .medium : .regular))
                .foregroundStyle(active ? .primary : .secondary)
                .lineLimit(1)
            Button(action: graph.close) {
                Image(systemName: "xmark")
                    .font(.system(size: ReaderLook.size9, weight: .bold))
                    .frame(width: 16, height: 16)
                    .background(Circle().fill(Color.primary.opacity(hoveredClose == id ? 0.1 : 0)))
                    .contentShape(Circle())
            }
            .buttonStyle(.plain)
            .foregroundStyle(.secondary)
            .opacity(active || hovered == id ? 1 : 0)
            .onHover { inside in
                if inside { hoveredClose = id } else if hoveredClose == id { hoveredClose = nil }
            }
            .help(words("Close Graph (Esc)", "关闭图谱（Esc）"))
            .accessibilityLabel(words("Close Graph", "关闭图谱"))
        }
        .padding(.leading, 10)
        .padding(.trailing, 5)
        .frame(height: Self.tabHeight)
        .background {
            if active {
                shape.fill(colorScheme == .dark ? Color.white.opacity(0.11) : Color(nsColor: .controlBackgroundColor))
                    .shadow(color: .black.opacity(colorScheme == .dark ? 0.3 : 0.1), radius: 1.5, y: 0.5)
                    .overlay(shape.strokeBorder(Color.primary.opacity(colorScheme == .dark ? 0.06 : 0.08), lineWidth: 0.5))
            } else if hovered == id {
                shape.fill(Color.primary.opacity(0.06))
            }
        }
        .contentShape(shape)
        .onHover { inside in
            if inside { hovered = id } else if hovered == id { hovered = nil }
        }
        .animation(ReaderLook.quick, value: hovered)
        .onTapGesture { if !active { graph.select() } }
        .help(words("The project’s key terms and how they relate", "项目的关键术语及其关系"))
        .contextMenu { Button(words("Close Graph", "关闭图谱"), action: graph.close) }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(active ? [.isButton, .isSelected] : .isButton)
        .accessibilityAction { if !active { graph.select() } }
        .accessibilityAction(named: words("Close", "关闭"), graph.close)
    }

    /// Closes a tab. The last one leaves the book open, as an editor leaves
    /// its folder open, and the window stays.
    private func close(_ page: ReaderPage) {
        if tabs.pages.count > 1 {
            if let next = tabs.close(page.id) { open(next) }
        } else {
            closeLast?()
        }
    }

    @ViewBuilder
    private func menu(for page: ReaderPage) -> some View {
        if page.isPreview {
            Button(words("Keep Open", "保持打开")) { tabs.keep(page.id) }
        }
        Button(words("Close Tab", "关闭标签")) { close(page) }
            .disabled(tabs.pages.count < 2 && closeLast == nil)
        Button(words("Close Other Tabs", "关闭其他标签")) { if let next = tabs.closeOthers(than: page.id) { open(next) } }
            .disabled(tabs.pages.count < 2)
        Button(words("Close Tabs to the Right", "关闭右侧标签")) { if let next = tabs.closeTabs(after: page.id) { open(next) } }
            .disabled(tabs.pages.last?.id == page.id)
        Divider()
        Toggle(words("Single Click Opens a Preview Tab", "单击以预览标签打开"), isOn: $opensPreviewTabs)
    }

    private struct TabDrop: DropDelegate {
        let tabs: ReaderPageTabs
        let target: String

        func performDrop(info: DropInfo) -> Bool {
            guard let provider = info.itemProviders(for: [.plainText]).first else { return false }
            _ = provider.loadObject(ofClass: NSString.self) { object, _ in
                guard let id = object as? String else { return }
                Task { @MainActor in withAnimation(ReaderLook.quick) { tabs.move(id, before: target) } }
            }
            return true
        }
    }
}

/// Switches between the books open in a window's tabs from a menu, so the
/// window needs no row of tabs of its own.
@MainActor
enum ReaderBookSwitcher {
    /// Whether the native row of window tabs shows. Off by default: the
    /// sidebar and toolbar menus switch books instead.
    static let tabBarPreference = "reader.showsBookTabBar"

    static var showsTabBar: Bool { UserDefaults.standard.bool(forKey: tabBarPreference) }

    /// The tab actions for this window — new tab, duplicate, open side by
    /// side — that the native tab row's menu offers.
    static var tabItems: ((NSWindow) -> [NSMenuItem])?

    /// Shows or hides the native tab row to match the preference. AppKit
    /// keeps the row on screen whenever a window holds two tabs or more, and
    /// stretches every tab across it; the row is the window's bottom title
    /// bar accessory, which collapses when hidden and stays collapsed as
    /// tabs come and go. mdPress adds no accessory of its own there.
    static func applyTabBarPreference(to windows: [NSWindow], hiding: Bool = false) {
        let hidden = hiding || !showsTabBar
        for window in windows {
            for accessory in window.titlebarAccessoryViewControllers
            where accessory.layoutAttribute == .bottom && accessory.isHidden != hidden {
                accessory.isHidden = hidden
            }
        }
    }

    /// Whether this window shows the native tab row.
    static func showsTabBar(in window: NSWindow) -> Bool {
        guard (window.tabbedWindows?.count ?? 0) > 1 else { return false }
        return window.titlebarAccessoryViewControllers.contains { $0.layoutAttribute == .bottom && !$0.isHidden }
    }

    /// The menu of the books open beside this window, at the mouse.
    static func showMenu(extra: [NSMenuItem] = [], openOther: (() -> Void)?) {
        guard let window = NSApp.keyWindow ?? NSApp.mainWindow, let view = window.contentView else { return }
        let menu = NSMenu()
        let books = window.tabbedWindows ?? [window]
        for book in books {
            let tabTitle = book.tab.title ?? ""
            let title = tabTitle.isEmpty ? book.title : tabTitle
            let item = action(title.isEmpty ? words("Untitled", "未命名") : title) {
                book.tabGroup?.selectedWindow = book
                book.makeKeyAndOrderFront(nil)
            }
            item.state = book === window ? .on : .off
            menu.addItem(item)
        }
        if !extra.isEmpty {
            menu.addItem(.separator())
            extra.forEach(menu.addItem)
        }
        menu.addItem(.separator())
        if let openOther { menu.addItem(action(words("Open…", "打开…"), run: openOther)) }
        tabItems?(window).forEach(menu.addItem)
        if books.count > 1 {
            menu.addItem(action(words("Show All Tabs", "显示所有标签页")) { window.toggleTabOverview(nil) })
        }
        let bar = action(words("Show Tab Bar", "显示标签栏")) {
            UserDefaults.standard.set(!showsTabBar, forKey: tabBarPreference)
            applyTabBarPreference(to: window.tabbedWindows ?? [window])
        }
        bar.state = showsTabBar ? .on : .off
        menu.addItem(bar)
        let point = view.convert(window.convertPoint(fromScreen: NSEvent.mouseLocation), from: nil)
        menu.popUp(positioning: nil, at: point, in: view)
    }

    static func action(_ title: String, run: @escaping () -> Void) -> NSMenuItem {
        let handler = Handler(run)
        let item = NSMenuItem(title: title, action: #selector(Handler.runAction), keyEquivalent: "")
        item.target = handler
        item.representedObject = handler
        return item
    }

    private final class Handler: NSObject {
        let run: () -> Void

        init(_ run: @escaping () -> Void) { self.run = run }

        @objc func runAction() { run() }
    }
}
