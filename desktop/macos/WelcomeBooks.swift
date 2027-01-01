import AppKit
import SwiftUI

/// What the covers on the welcome page show, from the shelves read before. What
/// is missing is asked of the engine behind the page.
@MainActor
final class RecentCovers: ObservableObject {
    /// A book itself, or the first books of a shelf.
    @Published private(set) var books: [UUID: [ShelfBook]] = [:]

    init(_ recent: [RecentBook]) { books = Self.known(recent) }

    private static func known(_ recent: [RecentBook]) -> [UUID: [ShelfBook]] {
        Dictionary(uniqueKeysWithValues: recent.map { entry in
            let folder = entry.lastLocation
            let found = entry.isShelf ? ShelfStore.listing(of: folder)?.books ?? [] : ShelfStore.book(at: folder).map { [$0] } ?? []
            return (entry.id, Array(found.sorted { $0.cover != nil && $1.cover == nil }.prefix(3)))
        })
    }

    func update(_ recent: [RecentBook], engine: URL) async {
        let known = Self.known(recent), moment = ShelfStore.moment
        if books != known { books = known }
        for entry in recent where known[entry.id]?.isEmpty != false && (entry.isShelf || entry.position != nil) {
            guard !Task.isCancelled else { return }
            let folder = entry.lastLocation
            guard FileManager.default.fileExists(atPath: folder.path),
                  let listing = await ShelfListing.read(folder, engine: engine, timeout: 10), !listing.books.isEmpty else { continue }
            ShelfStore.save(listing, of: folder, since: moment)
            let now = Self.known(recent)
            if books != now { books = now }
        }
    }
}

/// The recent books as covers: the last one large, the others below.
struct WelcomeBooks<Actions: View, Notice: View>: View {
    let recent: [RecentBook]
    let engine: URL
    let isKnowledgeBase: (RecentBook) -> Bool
    let missing: UUID?
    let canOpen: Bool
    @Binding var showsAll: Bool
    let open: (RecentBook) -> Void
    let remove: (RecentBook) -> Void
    @ViewBuilder let actions: (RecentBook) -> Actions
    @ViewBuilder let notice: () -> Notice

    @Environment(\.colorScheme) private var scheme
    @AppStorage(ReaderAppearance.preference) private var appearance: ReaderAppearance = .system
    @StateObject private var covers: RecentCovers
    private static var limit: Int { 5 }

    init(recent: [RecentBook], engine: URL, isKnowledgeBase: @escaping (RecentBook) -> Bool, missing: UUID?, canOpen: Bool,
         showsAll: Binding<Bool>, open: @escaping (RecentBook) -> Void, remove: @escaping (RecentBook) -> Void,
         @ViewBuilder actions: @escaping (RecentBook) -> Actions, @ViewBuilder notice: @escaping () -> Notice) {
        self.recent = recent
        self.engine = engine
        self.isKnowledgeBase = isKnowledgeBase
        self.missing = missing
        self.canOpen = canOpen
        _showsAll = showsAll
        self.open = open
        self.remove = remove
        self.actions = actions
        self.notice = notice
        _covers = StateObject(wrappedValue: RecentCovers(recent))
    }

    var body: some View {
        let palette = ShelfPalette(scheme, appearance: appearance)
        VStack(alignment: .leading, spacing: 34) {
            if let first = recent.first { main(first, palette) }
            notice()
            if recent.count > 1 { others(Array(recent.dropFirst()), palette) }
        }
        .foregroundStyle(palette.ink)
        .task(id: recent.map(\.id)) { await covers.update(recent, engine: engine) }
    }

    private func main(_ book: RecentBook, _ palette: ShelfPalette) -> some View {
        HStack(alignment: .center, spacing: 32) {
            WelcomeCard(label: label(for: book), canOpen: canOpen, open: { open(book) }, remove: { remove(book) }, location: book.revealURL) { lift in
                RecentCover(entry: book, books: covers.books[book.id] ?? [], width: 150, lift: lift)
            }
            VStack(alignment: .leading, spacing: 0) {
                ReaderLook.serif(title(of: book), ReaderLook.size32)
                    .lineLimit(2)
                    .minimumScaleFactor(0.75)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityAddTraits(.isHeader)
                if let location = book.distinguishingLocation(among: recent) {
                    Text(verbatim: location)
                        .font(.callout).foregroundStyle(palette.muted).lineLimit(1).truncationMode(.middle).help(location)
                        .padding(.top, 8)
                }
                Text(detail(of: book, isLong: true))
                    .font(.system(size: ReaderLook.size14))
                    .foregroundStyle(palette.muted)
                    .lineLimit(2)
                    .padding(.top, 8)
                if book.isBeingRead, let progress = book.progress {
                    HStack(spacing: 12) {
                        ReadingThread(progress: progress, track: palette.track).frame(maxWidth: 220)
                        Text(book.progressLabel ?? "").font(.system(size: ReaderLook.size13).monospacedDigit()).foregroundStyle(palette.muted)
                    }
                    .padding(.top, 16)
                }
                ViewThatFits(in: .horizontal) {
                    HStack(spacing: 12) { actions(book) }.fixedSize(horizontal: true, vertical: false)
                    VStack(alignment: .leading, spacing: 8) { actions(book) }
                }
                .controlSize(.large)
                .disabled(!canOpen)
                .padding(.top, 20)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private func others(_ books: [RecentBook], _ palette: ShelfPalette) -> some View {
        VStack(alignment: .leading, spacing: 18) {
            HStack {
                ReaderLook.serif(words("Recent", "最近打开"), ReaderLook.size14)
                    .foregroundStyle(palette.muted)
                    .accessibilityAddTraits(.isHeader)
                Spacer()
                if books.count > Self.limit {
                    Button(showsAll ? words("Show Less", "收起") : words("Show All (\(books.count))", "显示全部（\(books.count)）")) {
                        showsAll.toggle()
                    }
                    .buttonStyle(.plain)
                    .font(.caption)
                    .foregroundStyle(palette.muted)
                }
            }
            LazyVGrid(columns: Array(repeating: GridItem(.flexible(minimum: 84), spacing: 22, alignment: .top), count: Self.limit),
                      alignment: .leading, spacing: 24) {
                ForEach(showsAll ? books : Array(books.prefix(Self.limit))) { book in
                    WelcomeCard(label: label(for: book), canOpen: canOpen, open: { open(book) }, remove: { remove(book) },
                                location: book.revealURL) { lift in
                        VStack(alignment: .leading, spacing: 0) {
                            RecentCover(entry: book, books: covers.books[book.id] ?? [], width: 96, lift: lift)
                            ReadingThread(progress: book.isBeingRead ? book.progress : nil, track: palette.track)
                                .frame(width: 96)
                                .padding(.top, 8)
                            ReaderLook.serif(title(of: book), ReaderLook.size13)
                                .lineLimit(2)
                                .multilineTextAlignment(.leading)
                                .padding(.top, 6)
                            HStack(spacing: 4) {
                                if missing == book.id {
                                    Image(systemName: "folder.badge.questionmark").foregroundStyle(.orange)
                                } else if isKnowledgeBase(book) {
                                    Image(systemName: "books.vertical")
                                }
                                Text(book.distinguishingLocation(among: recent) ?? detail(of: book))
                                    .lineLimit(1)
                                    .truncationMode(.middle)
                            }
                            .font(.system(size: ReaderLook.size12))
                            .foregroundStyle(palette.muted)
                            .padding(.top, 3)
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .help(book.lastLocation.path)
                }
            }
        }
    }

    private func title(of book: RecentBook) -> String {
        if !book.isShelf {
            if let title = covers.books[book.id]?.first?.title, !title.isEmpty { return title }
            if let title = book.title, !title.isEmpty { return title }
        }
        return book.name
    }

    private func detail(of book: RecentBook, isLong: Bool = false) -> String {
        if let count = book.shelfCount { return words(count == 1 ? "1 book" : "\(count) books", "\(count) 本书") }
        if isLong { return book.isStarted ? book.lastLocationLabel ?? book.parentName : book.parentName }
        return book.progressLabel ?? (book.isStarted ? book.lastLocationLabel : nil) ?? book.parentName
    }

    private func label(for book: RecentBook) -> String {
        [title(of: book), book.distinguishingLocation(among: recent), detail(of: book),
         isKnowledgeBase(book) ? words("knowledge base", "知识库") : nil].compactMap { $0 }.joined(separator: ", ")
    }
}

/// The cover of a recent book, a small stack for a shelf, or a plain folder.
private struct RecentCover: View {
    let entry: RecentBook
    let books: [ShelfBook]
    let width: CGFloat
    let lift: BookCover.Lift

    var body: some View {
        if entry.isShelf {
            let size = (width * 0.80).rounded()
            let shown = books.isEmpty ? [nil] : books.map { Optional($0) }
            ZStack(alignment: .bottomLeading) {
                ForEach(Array(shown.enumerated()).reversed(), id: \.offset) { index, book in
                    cover(book, width: (size * (1 - 0.07 * CGFloat(index))).rounded(), lift: index == 0 ? lift : .rest)
                        .offset(x: width * 0.10 * CGFloat(index), y: -CGFloat(index) * size * 0.035)
                }
            }
            .frame(width: width, height: (width * 4 / 3).rounded(), alignment: .bottomLeading)
        } else {
            cover(books.first, width: width, lift: lift)
        }
    }

    private func cover(_ book: ShelfBook?, width: CGFloat, lift: BookCover.Lift) -> some View {
        let isFolder = book == nil && !entry.isShelf && entry.position == nil
        return BookCover(title: book?.title ?? entry.title ?? entry.name, path: book?.cover, cloth: book?.cloth,
                         plate: isFolder ? .folder : .cloth, width: width, lift: lift)
    }
}

/// A book of the welcome page, with the mark that takes it off the list.
private struct WelcomeCard<Content: View>: View {
    let label: String
    let canOpen: Bool
    let open: () -> Void
    let remove: () -> Void
    let location: URL
    @ViewBuilder let content: (BookCover.Lift) -> Content

    @State private var hovering = false

    var body: some View {
        Button(action: open) { EmptyView() }
            .buttonStyle(Style(hovering: hovering, content: content))
            .disabled(!canOpen)
            .accessibilityLabel(label)
            .overlay(alignment: .topLeading) {
                if hovering {
                    Button(action: remove) {
                        Image(systemName: "xmark.circle.fill")
                            .font(.system(size: ReaderLook.size16))
                            .symbolRenderingMode(.palette)
                            .foregroundStyle(.white, .black.opacity(0.55))
                            .contentShape(Circle())
                    }
                    .buttonStyle(.plain)
                    .offset(x: -6, y: -9)
                    .help(words("Remove from History", "从历史中移除"))
                    .accessibilityLabel(words("Remove \(label) from History", "从历史中移除 \(label)"))
                }
            }
            .onHover { hovering = $0 }
            .contextMenu {
                Button(words("Open", "打开"), action: open)
                Button(words("Reveal in Finder", "在访达中显示")) { NSWorkspace.shared.activateFileViewerSelecting([location]) }
                Divider()
                Button(words("Remove from History", "从历史中移除"), role: .destructive, action: remove)
            }
    }

    private struct Style: ButtonStyle {
        let hovering: Bool
        let content: (BookCover.Lift) -> Content

        func makeBody(configuration: Configuration) -> some View {
            content(configuration.isPressed ? .pressed : hovering ? .hover : .rest).contentShape(Rectangle())
        }
    }
}
