import AppKit
import PDFKit
import SwiftUI

@MainActor
final class FolderPDFSearch: ObservableObject {
    @Published private(set) var presentation: UUID?
    @Published private(set) var query = ""
    @Published private(set) var count = 0
    @Published private(set) var current = 0
    @Published private(set) var isSearching = false

    private weak var view: PDFView?
    private weak var document: PDFDocument?
    private var matches: [PDFSelection] = []
    private var task: Task<Void, Never>?
    private var collecting = false
    private var observers: [NSObjectProtocol] = []

    func connect(to view: PDFView) {
        guard self.view !== view else { return }
        if self.view != nil {
            close()
        }
        stopObserving()
        self.view = view
        document = view.document
        guard let document else { return }
        let center = NotificationCenter.default
        observers = [
            center.addObserver(forName: .PDFDocumentDidFindMatch, object: document, queue: .main) { [weak self] notification in
                MainActor.assumeIsolated { self?.collect(notification) }
            },
            center.addObserver(forName: .PDFDocumentDidEndFind, object: document, queue: .main) { [weak self] notification in
                MainActor.assumeIsolated { self?.finish(notification) }
            },
        ]
    }

    func disconnect(from view: PDFView) {
        guard self.view === view else { return }
        close()
        stopObserving()
        document = nil
        self.view = nil
    }

    func open() {
        guard document != nil else { return }
        presentation = UUID()
    }

    func close() {
        cancel()
        presentation = nil
        query = ""
    }

    func search(for value: String) {
        query = value
        cancel()
        let term = value.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let document, !term.isEmpty else { return }
        isSearching = true
        task = Task { [weak self, weak document] in
            try? await Task.sleep(for: .milliseconds(160))
            guard !Task.isCancelled, let self, let document, self.document === document else { return }
            collecting = true
            document.beginFindString(term, withOptions: .caseInsensitive)
        }
    }

    func move(by offset: Int) {
        guard !isSearching, !matches.isEmpty else { return }
        select((current - 1 + offset + matches.count) % matches.count)
    }

    private func collect(_ notification: Notification) {
        guard collecting, notification.object as? PDFDocument === document,
              let selection = notification.userInfo?["PDFDocumentFoundSelection"] as? PDFSelection else { return }
        matches.append(selection)
    }

    private func finish(_ notification: Notification) {
        guard collecting, notification.object as? PDFDocument === document else { return }
        collecting = false
        count = matches.count
        isSearching = false
        if !matches.isEmpty { select(0) }
        if let window = view?.window {
            let summary = count == 0 ? words("No matches", "无匹配项") : words("\(count) matches", "共 \(count) 项匹配")
            NSAccessibility.post(element: window, notification: .announcementRequested, userInfo: [
                .announcement: summary, .priority: NSAccessibilityPriorityLevel.medium.rawValue,
            ])
        }
    }

    private func select(_ index: Int) {
        guard let view else { return }
        current = index + 1
        let selection = matches[index]
        view.setCurrentSelection(selection, animate: false)
        view.go(to: selection)
    }

    private func cancel() {
        task?.cancel()
        task = nil
        collecting = false
        if document?.isFinding == true { document?.cancelFindString() }
        matches.removeAll()
        count = 0
        current = 0
        isSearching = false
        view?.setCurrentSelection(nil, animate: false)
    }

    private func stopObserving() {
        observers.forEach { NotificationCenter.default.removeObserver($0) }
        observers.removeAll()
    }
}

struct FolderPDFReadingView: View {
    let url: URL
    let position: FolderPDFPosition?
    @ObservedObject var search: FolderPDFSearch
    var jump: FolderPDFJump? = nil
    let onPositionChange: (FolderPDFPosition) -> Void

    var body: some View {
        VStack(spacing: 0) {
            if search.presentation != nil {
                FolderPDFSearchBar(search: search).id(search.presentation)
                Divider()
            }
            FolderPDFReader(url: url, position: position, search: search, jump: jump, onPositionChange: onPositionChange)
        }
    }
}

struct FolderPDFSearchBar: View {
    @ObservedObject var search: FolderPDFSearch
    @FocusState private var searchFocused: Bool

    private var summary: String {
        if search.isSearching { return words("Searching…", "正在查找…") }
        if search.query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return "" }
        if search.count == 0 { return words("No matches", "无匹配项") }
        return words("\(search.current) of \(search.count)", "第 \(search.current) 项，共 \(search.count) 项")
    }

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "magnifyingglass").accessibilityHidden(true)
            TextField(words("Find in PDF", "在 PDF 中查找"), text: Binding(get: { search.query }, set: search.search))
                .accessibilityLabel(words("Find in PDF", "在 PDF 中查找"))
                .focused($searchFocused)
                .onSubmit { search.move(by: 1) }
                .onExitCommand(perform: search.close)
            if !summary.isEmpty {
                Text(summary).font(.caption).monospacedDigit().foregroundStyle(.secondary)
                    .accessibilityAddTraits(.updatesFrequently)
            }
            Button(action: { search.move(by: -1) }) { Image(systemName: "chevron.up") }
                .accessibilityLabel(words("Previous Match", "上一处匹配"))
                .disabled(search.count == 0)
            Button(action: { search.move(by: 1) }) { Image(systemName: "chevron.down") }
                .accessibilityLabel(words("Next Match", "下一处匹配"))
                .disabled(search.count == 0)
            Button(action: search.close) { Image(systemName: "xmark") }
                .accessibilityLabel(words("Close PDF Search", "关闭 PDF 查找"))
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .onAppear { searchFocused = true }
    }
}
