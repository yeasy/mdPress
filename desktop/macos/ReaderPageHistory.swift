import Foundation

/// The documents a book window has shown, in order, for Back and Forward:
/// moving between chapters and files the way a browser moves between pages.
@MainActor
final class ReaderPageHistory: ObservableObject {
    @Published private(set) var canGoBack = false
    @Published private(set) var canGoForward = false
    struct Entry {
        var page: ReaderPage
        var renderedPosition: ReadingPosition?
    }

    private var pages: [Entry] = []
    private var index = -1
    private var project: URL?
    private static let limit = 100

    /// Records the document the book now shows. Arriving at the page that
    /// Back or Forward just chose keeps the history as it is.
    func record(_ page: ReaderPage, in project: URL?, renderedPosition: ReadingPosition? = nil) {
        if project != self.project {
            self.project = project
            pages = []
            index = -1
        }
        if pages.indices.contains(index), pages[index].page.id == page.id {
            pages[index].page = page
            if let renderedPosition { pages[index].renderedPosition = renderedPosition }
            return
        }
        pages.removeSubrange((index + 1)...)
        pages.append(Entry(page: page, renderedPosition: renderedPosition))
        if pages.count > Self.limit { pages.removeFirst(pages.count - Self.limit) }
        index = pages.count - 1
        update()
    }

    /// Late messages from a chapter being left cannot overwrite the selected entry.
    func updateRenderedPosition(_ position: ReadingPosition, pageID: String, in project: URL?) {
        guard self.project == project, pages.indices.contains(index), pages[index].page.id == pageID else { return }
        pages[index].renderedPosition = position
    }

    func back() -> Entry? { move(by: -1) }
    func forward() -> Entry? { move(by: 1) }

    private func move(by offset: Int) -> Entry? {
        let target = index + offset
        guard pages.indices.contains(target) else { return nil }
        index = target
        update()
        return pages[target]
    }

    private func update() {
        if canGoBack != (index > 0) { canGoBack = index > 0 }
        let forward = index < pages.count - 1
        if canGoForward != forward { canGoForward = forward }
    }
}
