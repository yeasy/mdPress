import AppKit
import SwiftUI

/// A folder of books, as the books stand in it: what is being read first, then
/// every cover.
struct BookShelfView: View {
    enum Layout: String {
        static let preference = "shelfLayout"
        case grid, list
    }

    @ObservedObject var shelf: BookShelf
    let canOpen: Bool
    let open: (ShelfBook) -> Void
    let openInTab: (ShelfBook) -> Void
    let showAsFolder: () -> Void

    @Environment(\.colorScheme) private var scheme
    @AppStorage(ReaderAppearance.preference) private var appearance: ReaderAppearance = .system
    @AppStorage(ShelfSort.preference) private var sort: ShelfSort = .recent
    @AppStorage(Layout.preference) private var layout: Layout = .grid
    @StateObject private var focus = ShelfFocus()

    /// The sizes that follow from the width of the window.
    private struct Metrics {
        let width: CGFloat
        let columns: Int
        let cover: CGFloat
        let gap: CGFloat
        let margin: CGFloat
        let continuing: Int

        init(_ available: CGFloat) {
            width = available
            margin = available >= 1100 ? 56 : available >= 760 ? 36 : 24
            gap = available >= 1100 ? 32 : 26
            let inner = max(available - 2 * margin, 200)
            let least: CGFloat = available >= 1100 ? 176 : 150
            columns = max(2, Int((inner + gap) / (least + gap)))
            cover = ((inner - gap * CGFloat(columns - 1)) / CGFloat(columns)).rounded(.down)
            continuing = available >= 1040 ? 3 : 1
        }
    }

    var body: some View {
        let palette = ShelfPalette(scheme, appearance: appearance)
        GeometryReader { area in
            let metrics = Metrics(area.size.width)
            let arrangement = shelf.arrangement(sort: sort, continuing: metrics.continuing)
            VStack(spacing: 0) {
                header(metrics, palette)
                ScrollViewReader { scroll in
                    ScrollView {
                        content(arrangement, metrics, palette)
                            .frame(maxWidth: .infinity, minHeight: max(0, area.size.height - 64), alignment: .topLeading)
                            .contentShape(Rectangle())
                            .onTapGesture { focus.takeKeys() }
                            .background(ShelfKeys(focus: focus, handle: { key in
                                handle(key, arrangement, metrics, scroll)
                            }))
                    }
                    .onAppear {
                        // Back from a book, the shelf is where it was left.
                        if let id = shelf.selection { scroll.scrollTo(id, anchor: .center) }
                    }
                }
            }
        }
        .background(palette.ground)
        .background(ShelfTitlebar(rgb: ShelfPalette.groundColor(scheme, appearance: appearance)))
        .foregroundStyle(palette.ink)
        .onChange(of: shelf.searchRequests) { _ in focus.takeSearch() }
        .onChange(of: shelf.search) { _ in shelf.selection = nil }
        .alert(words("This Book Can’t Be Opened as a Book", "这本书暂时无法按图书打开"),
               isPresented: Binding(get: { shelf.problem != nil }, set: { if !$0 { shelf.problem = nil } }),
               presenting: shelf.problem) { book in
            Button(words("Show Its Files", "查看文件")) { openInTab(book) }
            Button(words("OK", "好"), role: .cancel) {}
        } message: { book in
            Text(words("“\(book.title)” has a setting or an outline that can’t be read.", "《\(book.title)》的设置或目录无法读取。")
                 + "\n\n" + (book.problem ?? ""))
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(words("Bookshelf", "书架"))
    }

    // MARK: Header

    private func header(_ metrics: Metrics, _ palette: ShelfPalette) -> some View {
        HStack(spacing: 16) {
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                ReaderLook.serif(shelf.name, ReaderLook.size22)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .help(shelf.root.path)
                    .accessibilityAddTraits(.isHeader)
                Text(words(shelf.books.count == 1 ? "1 book" : "\(shelf.books.count) books", "\(shelf.books.count) 本"))
                    .font(.system(size: ReaderLook.size13))
                    .foregroundStyle(palette.muted)
                    .fixedSize()
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            searchField(palette)
                .frame(width: metrics.width >= 1040 ? 320 : metrics.width >= 760 ? 220 : 180)
            HStack(spacing: 2) {
                Menu {
                    Picker(words("Sort By", "排序"), selection: $sort) {
                        ForEach(ShelfSort.allCases, id: \.self) { Text($0.title).tag($0) }
                    }
                    .pickerStyle(.inline)
                    Divider()
                    Button(words("Show as Folder", "以文件夹显示"), action: showAsFolder)
                        .disabled(!canOpen)
                    Button(words("Reveal in Finder", "在访达中显示")) { NSWorkspace.shared.activateFileViewerSelecting([shelf.root]) }
                } label: {
                    Image(systemName: "ellipsis").frame(width: 30, height: 30).contentShape(Rectangle())
                }
                .menuStyle(.button)
                .buttonStyle(.plain)
                .menuIndicator(.hidden)
                .fixedSize()
                .help(words("Sort and More", "排序与更多"))
                .accessibilityLabel(words("Sort and More", "排序与更多"))
                Button { layout = layout == .grid ? .list : .grid } label: {
                    Image(systemName: layout == .grid ? "list.bullet" : "square.grid.2x2")
                        .frame(width: 30, height: 30)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(layout == .grid ? words("Show as List", "以列表显示") : words("Show Covers", "显示封面"))
                .accessibilityLabel(layout == .grid ? words("Show as List", "以列表显示") : words("Show Covers", "显示封面"))
            }
            .font(.system(size: ReaderLook.size14))
            .foregroundStyle(palette.muted)
            .fixedSize()
            .frame(maxWidth: metrics.width >= 1040 ? .infinity : nil, alignment: .trailing)
            .padding(.trailing, -8)
        }
        .padding(.horizontal, metrics.margin)
        .frame(height: 64)
    }

    private func searchField(_ palette: ShelfPalette) -> some View {
        HStack(spacing: 7) {
            Image(systemName: "magnifyingglass")
                .font(.system(size: ReaderLook.size13))
                .foregroundStyle(palette.muted)
                .accessibilityHidden(true)
            ShelfSearchField(text: $shelf.search, focus: focus) { key in
                switch key {
                case .open:
                    if let id = shelf.selection ?? shelf.arrangement(sort: sort, continuing: 0).first { openBook(id) }
                case .down:
                    shelf.selection = shelf.arrangement(sort: sort, continuing: 0).first
                    focus.takeKeys()
                default:
                    if !shelf.search.isEmpty { shelf.search = "" }
                    focus.takeKeys()
                }
            }
            if !shelf.search.isEmpty {
                Button { shelf.search = "" } label: {
                    Image(systemName: "xmark.circle.fill").font(.system(size: ReaderLook.size13)).foregroundStyle(palette.muted)
                }
                .buttonStyle(.plain)
                .accessibilityLabel(words("Clear Search", "清除搜索"))
            }
        }
        .padding(.horizontal, 10)
        .frame(height: 32)
        .background(palette.field, in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
        .overlay {
            RoundedRectangle(cornerRadius: ReaderLook.cornerMedium).strokeBorder(.tint.opacity(focus.isSearching ? 0.6 : 0), lineWidth: 1)
        }
    }

    // MARK: Books

    @ViewBuilder
    private func content(_ arrangement: ShelfArrangement, _ metrics: Metrics, _ palette: ShelfPalette) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            if let first = arrangement.continuing.first {
                band(first, Array(arrangement.continuing.dropFirst()), metrics, palette)
            }
            if arrangement.isEmpty {
                empty(palette)
            }
            ForEach(arrangement.sections) { section in
                VStack(alignment: .leading, spacing: layout == .grid ? 20 : 10) {
                    if let title = section.title {
                        ReaderLook.serif(title, ReaderLook.size16)
                            .foregroundStyle(palette.muted)
                            .accessibilityAddTraits(.isHeader)
                    }
                    if layout == .grid {
                        LazyVGrid(columns: Array(repeating: GridItem(.fixed(metrics.cover), spacing: metrics.gap, alignment: .top),
                                                 count: metrics.columns), alignment: .leading, spacing: 30) {
                            ForEach(section.books) { book in
                                cell(book, width: metrics.cover, palette).id(book.id)
                            }
                        }
                    } else {
                        LazyVStack(spacing: 0) {
                            ForEach(section.books) { book in
                                row(book, metrics, palette).id(book.id)
                            }
                        }
                    }
                }
                .padding(.horizontal, metrics.margin)
                .padding(.top, 28)
            }
        }
        .padding(.bottom, 44)
    }

    private func band(_ book: ShelfBook, _ others: [ShelfBook], _ metrics: Metrics, _ palette: ShelfPalette) -> some View {
        let isWide = metrics.width >= 760
        let width: CGFloat = isWide ? 172 : 120
        let entry = shelf.reading[book.id]
        return HStack(alignment: .center, spacing: isWide ? 36 : 22) {
            ShelfBookButton(label: label(for: book), isSelected: shelf.selection == book.id && focus.hasKeys, menu: { menu(for: book) },
                            action: { openBook(book.id) }) { lift in
                BookCover(title: book.title, path: book.cover, cloth: book.cloth, isBlank: !book.isRead, width: width,
                          revision: shelf.revision, lift: lift)
            }
            .id(book.id)
            VStack(alignment: .leading, spacing: 0) {
                ReaderLook.serif(title(of: book), isWide ? ReaderLook.size32 : ReaderLook.size22)
                    .lineLimit(2)
                    .minimumScaleFactor(0.8)
                    .fixedSize(horizontal: false, vertical: true)
                Text(entry?.lastLocationLabel ?? " ")
                    .font(.system(size: ReaderLook.size14))
                    .foregroundStyle(palette.muted)
                    .lineLimit(1)
                    .padding(.top, isWide ? 10 : 6)
                HStack(spacing: 12) {
                    ReadingThread(progress: entry?.progress, track: palette.track).frame(maxWidth: 280)
                    Text(entry?.progressLabel ?? "")
                        .font(.system(size: ReaderLook.size13).monospacedDigit())
                        .foregroundStyle(palette.muted)
                        .fixedSize()
                }
                .padding(.top, isWide ? 18 : 12)
                Button(words("Continue Reading", "继续阅读")) { openBook(book.id) }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.large)
                    .disabled(!canOpen)
                    .padding(.top, isWide ? 20 : 14)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if !others.isEmpty {
                VStack(alignment: .leading, spacing: 24) {
                    ForEach(others) { other in
                        aside(other, palette).id(other.id)
                    }
                }
                .frame(width: 320, alignment: .leading)
            }
        }
        .padding(.horizontal, metrics.margin)
        .padding(.vertical, isWide ? 34 : 24)
        .background(palette.band)
    }

    private func aside(_ book: ShelfBook, _ palette: ShelfPalette) -> some View {
        let entry = shelf.reading[book.id]
        return ShelfBookButton(label: label(for: book), isSelected: shelf.selection == book.id && focus.hasKeys, menu: { menu(for: book) },
                               action: { openBook(book.id) }) { lift in
            HStack(spacing: 18) {
                BookCover(title: book.title, path: book.cover, cloth: book.cloth, isBlank: !book.isRead, width: 74,
                          revision: shelf.revision, lift: lift)
                VStack(alignment: .leading, spacing: 4) {
                    ReaderLook.serif(title(of: book), ReaderLook.size16).lineLimit(1)
                    Text(entry?.lastLocationLabel ?? " ")
                        .font(.system(size: ReaderLook.size13)).foregroundStyle(palette.muted).lineLimit(1)
                    ReadingThread(progress: entry?.progress, track: palette.track).padding(.top, 8)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
    }

    private func cell(_ book: ShelfBook, width: CGFloat, _ palette: ShelfPalette) -> some View {
        let entry = shelf.reading[book.id]
        return ShelfBookButton(label: label(for: book), isSelected: shelf.selection == book.id && focus.hasKeys, menu: { menu(for: book) },
                               action: { openBook(book.id) }, ring: (width, (width * 4 / 3).rounded())) { lift in
            VStack(alignment: .leading, spacing: 0) {
                BookCover(title: book.title, path: book.cover, cloth: book.cloth, isBlank: !book.isRead, width: width,
                          revision: shelf.revision, lift: lift)
                    .saturation(book.problem == nil ? 1 : 0.35)
                    .opacity(book.problem == nil ? 1 : 0.75)
                ReadingThread(progress: entry?.isBeingRead == true ? entry?.progress : nil, track: palette.track)
                    .padding(.top, 10)
                ReaderLook.serif(title(of: book), ReaderLook.size14)
                    .lineSpacing(2)
                    .lineLimit(2)
                    .multilineTextAlignment(.leading)
                    .padding(.top, 8)
                Text(detail(of: book))
                    .font(.system(size: ReaderLook.size12))
                    .foregroundStyle(palette.muted)
                    .lineLimit(1)
                    .padding(.top, 4)
            }
            .frame(width: width, alignment: .leading)
        }
    }

    private func row(_ book: ShelfBook, _ metrics: Metrics, _ palette: ShelfPalette) -> some View {
        let entry = shelf.reading[book.id]
        return ShelfBookButton(label: label(for: book), isSelected: shelf.selection == book.id && focus.hasKeys, menu: { menu(for: book) },
                               action: { openBook(book.id) }) { lift in
            HStack(spacing: 18) {
                BookCover(title: book.title, path: book.cover, cloth: book.cloth, isBlank: !book.isRead, width: 36, revision: shelf.revision)
                    .saturation(book.problem == nil ? 1 : 0.35)
                VStack(alignment: .leading, spacing: 3) {
                    ReaderLook.serif(title(of: book), ReaderLook.size16).lineLimit(1)
                    if let place = entry?.isStarted == true ? entry?.lastLocationLabel : nil {
                        Text(place).font(.system(size: ReaderLook.size13)).foregroundStyle(palette.muted).lineLimit(1)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                if metrics.width >= 760 {
                    ReadingThread(progress: entry?.isBeingRead == true ? entry?.progress : nil, track: palette.track).frame(width: 110)
                }
                Text(detail(of: book))
                    .font(.system(size: ReaderLook.size13).monospacedDigit())
                    .foregroundStyle(palette.muted)
                    .frame(minWidth: 74, alignment: .trailing)
            }
            .padding(.horizontal, 12)
            .frame(height: 68)
            .background(palette.band.opacity(lift == .rest ? 0 : 1), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
            .overlay(alignment: .bottom) { palette.line.frame(height: 0.5).padding(.horizontal, 12) }
        }
        .padding(.horizontal, -12)
    }

    private func empty(_ palette: ShelfPalette) -> some View {
        VStack(spacing: 10) {
            ReaderLook.serif(shelf.search.isEmpty ? words("No Books Here", "这里还没有图书") : words("No Books Match “\(shelf.search)”", "没有找到“\(shelf.search)”"), ReaderLook.size19)
            Text(shelf.search.isEmpty
                 ? words("Books are folders with a book.yaml or SUMMARY.md.", "带有 book.yaml 或 SUMMARY.md 的文件夹会作为图书显示。")
                 : words("The search looks at titles, groups and folder names.", "搜索范围是书名、分组和文件夹名。"))
                .font(.system(size: ReaderLook.size13))
                .foregroundStyle(palette.muted)
        }
        .multilineTextAlignment(.center)
        .frame(maxWidth: .infinity)
        .padding(.horizontal, 24)
        .padding(.top, 140)
    }

    @ViewBuilder
    private func menu(for book: ShelfBook) -> some View {
        Button(words("Open", "打开")) { openBook(book.id) }.disabled(!canOpen)
        Button(words("Open in New Tab", "在新标签页中打开")) { openInTab(book) }.disabled(!canOpen)
        Divider()
        Button(words("Reveal in Finder", "在访达中显示")) { NSWorkspace.shared.activateFileViewerSelecting([shelf.folder(of: book)]) }
    }

    // MARK: Words

    private func title(of book: ShelfBook) -> String { book.isRead ? book.title : book.folderName }

    private func detail(of book: ShelfBook) -> String {
        if book.problem != nil { return words("Can’t be read", "暂时无法读取") }
        if let progress = shelf.reading[book.id]?.progressLabel { return progress }
        guard let chapters = book.chapters, chapters > 0 else { return " " }
        return words(chapters == 1 ? "1 chapter" : "\(chapters) chapters", "\(chapters) 章")
    }

    private func label(for book: ShelfBook) -> String {
        let place = shelf.reading[book.id].flatMap { $0.isStarted ? $0.lastLocationLabel : nil }
        return [title(of: book), detail(of: book), place, book.group].compactMap { $0 }
            .filter { !$0.trimmingCharacters(in: .whitespaces).isEmpty }.joined(separator: ", ")
    }

    // MARK: Keys

    private func openBook(_ id: String) {
        guard canOpen, let book = shelf.books.first(where: { $0.id == id }) else { return }
        shelf.selection = id
        if book.problem != nil { shelf.problem = book }
        else { open(book) }
    }

    private func handle(_ key: ShelfFocus.Key, _ arrangement: ShelfArrangement, _ metrics: Metrics, _ scroll: ScrollViewProxy) {
        let direction: ShelfArrangement.Direction
        switch key {
        case .open:
            if let id = shelf.selection { openBook(id) }
            return
        case .escape:
            if shelf.search.isEmpty { shelf.selection = nil } else { shelf.search = "" }
            return
        case .left: direction = .left
        case .right: direction = .right
        case .up: direction = .up
        case .down: direction = .down
        }
        guard let id = arrangement.book(direction, of: shelf.selection, columns: layout == .grid ? metrics.columns : 1) else { return }
        shelf.selection = id
        // No anchor: the shelf moves only as far as it takes to see the book.
        withAnimation(ReaderLook.quick) { scroll.scrollTo(id) }
    }
}

/// A book that answers the pointer, with its menu and its name for VoiceOver.
private struct ShelfBookButton<Content: View, Items: View>: View {
    let label: String
    let isSelected: Bool
    @ViewBuilder let menu: () -> Items
    let action: () -> Void
    /// The part of the content the selection is drawn around, if not all.
    var ring: (width: CGFloat, height: CGFloat)?
    @ViewBuilder let content: (BookCover.Lift) -> Content

    @State private var hovering = false

    var body: some View {
        Button(action: action) { EmptyView() }
            .buttonStyle(Style(hovering: hovering, isSelected: isSelected, ring: ring, content: content))
            .onHover { hovering = $0 }
            .contextMenu { menu() }
            .accessibilityLabel(label)
            .accessibilityAddTraits(isSelected ? .isSelected : [])
    }

    private struct Style: ButtonStyle {
        let hovering: Bool
        let isSelected: Bool
        let ring: (width: CGFloat, height: CGFloat)?
        let content: (BookCover.Lift) -> Content

        func makeBody(configuration: Configuration) -> some View {
            content(configuration.isPressed ? .pressed : hovering || isSelected ? .hover : .rest)
                .contentShape(Rectangle())
                .overlay(alignment: .topLeading) {
                    if isSelected {
                        RoundedRectangle(cornerRadius: ReaderLook.cornerMedium)
                            .strokeBorder(.tint, lineWidth: 2)
                            .padding(-6)
                            .frame(width: ring?.width, height: ring?.height)
                            .offset(y: ring == nil ? 0 : -3)
                            .allowsHitTesting(false)
                    }
                }
        }
    }
}

/// Lets the paper reach up behind the title bar while a shelf is shown.
struct ShelfTitlebar: NSViewRepresentable {
    let rgb: UInt32

    func makeNSView(context: Context) -> TintView { TintView() }
    func updateNSView(_ view: TintView, context: Context) { view.tint(rgb) }
    static func dismantleNSView(_ view: TintView, coordinator: ()) { view.restore() }

    final class TintView: NSView {
        private static let shown = NSHashTable<TintView>.weakObjects()
        private weak var tinted: NSWindow?
        private var rgb: UInt32 = 0

        override func hitTest(_ point: NSPoint) -> NSView? { nil }

        override func viewWillMove(toWindow newWindow: NSWindow?) {
            super.viewWillMove(toWindow: newWindow)
            if newWindow !== tinted { restore() }
        }

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            if window != nil { tint(rgb) }
        }

        func tint(_ rgb: UInt32) {
            self.rgb = rgb
            guard let window else { return }
            tinted = window
            Self.shown.add(self)
            window.titlebarAppearsTransparent = true
            window.titlebarSeparatorStyle = .none
            window.backgroundColor = NSColor(Color(rgb: rgb))
        }

        /// The shelf may take the place of the welcome page before that is gone.
        func restore() {
            Self.shown.remove(self)
            guard let window = tinted, !Self.shown.allObjects.contains(where: { $0.tinted === window }) else { return }
            tinted = nil
            window.titlebarAppearsTransparent = false
            window.titlebarSeparatorStyle = .automatic
            window.backgroundColor = .windowBackgroundColor
        }
    }
}

/// Moves the keyboard between the books and the search field.
@MainActor
final class ShelfFocus: ObservableObject {
    enum Key { case left, right, up, down, open, escape }

    @Published fileprivate(set) var hasKeys = false
    @Published fileprivate(set) var isSearching = false
    fileprivate weak var keys: NSView?
    fileprivate weak var field: NSTextField?

    func takeKeys() { keys.map { _ = $0.window?.makeFirstResponder($0) } }
    func takeSearch() { field.map { _ = $0.window?.makeFirstResponder($0) } }

    /// Typing starts a search, and the letter goes through the field's input
    /// method as if it had been typed there.
    fileprivate func type(_ event: NSEvent) {
        takeSearch()
        guard let editor = field?.currentEditor() else { return }
        editor.selectedRange = NSRange(location: editor.string.utf16.count, length: 0)
        editor.keyDown(with: event)
    }
}

/// Takes the arrow keys for the shelf. It lies behind the books in the scroll
/// view, so that Page Down and its like still scroll.
private struct ShelfKeys: NSViewRepresentable {
    let focus: ShelfFocus
    let handle: (ShelfFocus.Key) -> Void

    func makeNSView(context: Context) -> KeyView {
        let view = KeyView()
        view.focus = focus
        view.handle = handle
        focus.keys = view
        return view
    }

    func updateNSView(_ view: KeyView, context: Context) { view.handle = handle }

    final class KeyView: NSView {
        weak var focus: ShelfFocus?
        var handle: ((ShelfFocus.Key) -> Void)?

        override var acceptsFirstResponder: Bool { true }
        override func hitTest(_ point: NSPoint) -> NSView? { nil }

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            guard window != nil else { return }
            // The book that had the keyboard is gone by the next turn.
            Task { @MainActor [weak self] in
                guard let self, let window, !(window.firstResponder is NSText) else { return }
                window.makeFirstResponder(self)
            }
        }

        override func becomeFirstResponder() -> Bool {
            Task { @MainActor [weak focus] in focus?.hasKeys = true }
            return true
        }

        override func resignFirstResponder() -> Bool {
            Task { @MainActor [weak focus] in focus?.hasKeys = false }
            return true
        }

        override func keyDown(with event: NSEvent) {
            guard event.modifierFlags.intersection([.command, .control, .option]).isEmpty else { return super.keyDown(with: event) }
            switch event.specialKey {
            case .leftArrow: handle?(.left)
            case .rightArrow: handle?(.right)
            case .upArrow: handle?(.up)
            case .downArrow: handle?(.down)
            case .carriageReturn, .enter: handle?(.open)
            case .pageDown: enclosingScrollView?.pageDown(nil)
            case .pageUp: enclosingScrollView?.pageUp(nil)
            case .home: enclosingScrollView?.documentView?.scroll(.zero)
            case .end: enclosingScrollView.map { $0.documentView?.scroll(NSPoint(x: 0, y: $0.documentView?.bounds.maxY ?? 0)) }
            case .some: super.keyDown(with: event)
            case nil:
                switch event.charactersIgnoringModifiers {
                case "\u{1b}": handle?(.escape)
                case " ": event.modifierFlags.contains(.shift) ? enclosingScrollView?.pageUp(nil) : enclosingScrollView?.pageDown(nil)
                case let text? where text.unicodeScalars.allSatisfy { !CharacterSet.controlCharacters.contains($0) } && !text.isEmpty:
                    focus?.type(event)
                default: super.keyDown(with: event)
                }
            }
        }
    }
}

private struct ShelfSearchField: NSViewRepresentable {
    @Binding var text: String
    let focus: ShelfFocus
    let handle: (ShelfFocus.Key) -> Void

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeNSView(context: Context) -> Field {
        let field = Field()
        field.isBordered = false
        field.drawsBackground = false
        field.focusRingType = .none
        field.font = .systemFont(ofSize: ReaderLook.size13)
        field.placeholderString = words("Search the shelf", "搜索书架")
        field.setAccessibilityLabel(words("Search the Shelf", "搜索书架"))
        field.lineBreakMode = .byTruncatingTail
        field.cell?.usesSingleLineMode = true
        field.cell?.isScrollable = true
        field.delegate = context.coordinator
        field.focus = focus
        focus.field = field
        field.setContentHuggingPriority(.defaultLow, for: .horizontal)
        field.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        return field
    }

    func updateNSView(_ field: Field, context: Context) {
        context.coordinator.parent = self
        if field.stringValue != text { field.stringValue = text }
    }

    final class Field: NSTextField {
        weak var focus: ShelfFocus?

        override func becomeFirstResponder() -> Bool {
            let became = super.becomeFirstResponder()
            if became { Task { @MainActor [weak focus] in focus?.isSearching = true } }
            return became
        }
    }

    @MainActor
    final class Coordinator: NSObject, NSTextFieldDelegate {
        var parent: ShelfSearchField

        init(_ parent: ShelfSearchField) { self.parent = parent }

        func controlTextDidChange(_ notification: Notification) {
            guard let field = notification.object as? NSTextField else { return }
            parent.text = field.stringValue
        }

        func controlTextDidEndEditing(_ notification: Notification) {
            parent.focus.isSearching = false
        }

        func control(_ control: NSControl, textView: NSTextView, doCommandBy selector: Selector) -> Bool {
            switch selector {
            case #selector(NSResponder.insertNewline(_:)): parent.handle(.open)
            case #selector(NSResponder.moveDown(_:)): parent.handle(.down)
            case #selector(NSResponder.cancelOperation(_:)): parent.handle(.escape)
            default: return false
            }
            return true
        }
    }
}

/// Offers the shelf for a folder that has books but is not taken for one.
struct ShelfOfferBanner: View {
    let count: Int
    let accept: () -> Void
    let dismiss: () -> Void

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 12) {
                Image(systemName: "books.vertical").foregroundStyle(.secondary).accessibilityHidden(true)
                Text(words("Found \(count) books in this folder.", "在此文件夹中发现 \(count) 本书。"))
                    .lineLimit(1)
                Button(words("Open as a Shelf", "作为书架打开"), action: accept)
                    .buttonStyle(.link)
                Spacer(minLength: 0)
                Button(action: dismiss) {
                    Image(systemName: "xmark").font(.system(size: ReaderLook.size9, weight: .semibold)).frame(width: 20, height: 20)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .foregroundStyle(.secondary)
                .help(words("Keep Showing the Folder", "保持以文件夹显示"))
                .accessibilityLabel(words("Keep Showing the Folder", "保持以文件夹显示"))
            }
            .font(.callout)
            .padding(.horizontal, 14)
            .frame(height: 34)
            .background(.quaternary.opacity(0.35))
            Divider()
        }
    }
}
