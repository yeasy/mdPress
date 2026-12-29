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
    @Published private(set) var canSearchTranslation = false
    @Published private(set) var inTranslation = false
    @Published private(set) var selection: Selection?

    struct Selection: Hashable {
        let start: Int
        let end: Int
        let text: String
        let translation: String?

        func excerpt(title: String, file: String?) -> CitedExcerpt {
            let page = start == end ? words("p. \(start)", "第 \(start) 页") : words("pp. \(start)–\(end)", "第 \(start)–\(end) 页")
            let citation = file.map { KnowledgeCitation(sourceID: "", path: $0, anchor: nil, page: start, opening: text) }
            return CitedExcerpt(original: text, translation: translation, source: "\(title) · \(page)", citation: citation)
        }
    }

    private weak var view: PDFView?
    private weak var document: PDFDocument?
    private var matches: [PDFSelection] = []
    private weak var translation: PDFTranslationPage?
    private var translated: [PDFTranslationPage.Hit] = []
    private var place: (page: Int, area: CGRect)?
    private var selectionTask: Task<Void, Never>?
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
            center.addObserver(forName: .PDFViewSelectionChanged, object: view, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.selectionChanged() }
            },
            center.addObserver(forName: .PDFDocumentDidFindMatch, object: document, queue: .main) { [weak self] notification in
                MainActor.assumeIsolated { self?.collect(notification) }
            },
            center.addObserver(forName: .PDFDocumentDidEndFind, object: document, queue: .main) { [weak self] notification in
                MainActor.assumeIsolated { self?.finish(notification) }
            },
        ]
        selectionChanged()
    }

    func observe(_ page: PDFTranslationPage) {
        translation = page
        page.onChange = { [weak self, weak page] invalidated in
            guard let self, let page, self.translation === page else { return }
            if self.canSearchTranslation != page.isOn {
                self.canSearchTranslation = page.isOn
                if !page.isOn { self.setTranslation(false) }
            }
            if invalidated {
                self.selectionTask?.cancel()
                self.selection = nil
            }
            if self.inTranslation {
                if invalidated {
                    self.view?.setCurrentSelection(nil, animate: false)
                    self.selectionTask?.cancel()
                    self.translated.removeAll()
                    self.count = 0
                    self.current = 0
                }
                self.scheduleSearch()
            } else {
                self.selectionChanged()
            }
        }
    }

    private func selectionChanged() {
        selectionTask?.cancel()
        selectionTask = Task { [weak self] in
            guard !Task.isCancelled else { return }
            if self?.selection != nil { self?.selection = nil }
            try? await Task.sleep(for: .milliseconds(70))
            guard !Task.isCancelled else { return }
            self?.refreshSelection()
        }
    }

    private func refreshSelection() {
        guard let document, document.allowsCopying, let value = view?.currentSelection,
              let first = value.pages.first, let last = value.pages.last,
              let text = value.string?.trimmingCharacters(in: .whitespacesAndNewlines), !text.isEmpty else {
            selection = nil
            return
        }
        let start = document.index(for: first), end = document.index(for: last)
        guard start < document.pageCount, end < document.pageCount else { selection = nil; return }
        selection = Selection(start: start + 1, end: end + 1, text: text, translation: translation?.translation(for: value))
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
        inTranslation = false
        presentation = nil
        query = ""
    }

    func setTranslation(_ value: Bool) {
        guard inTranslation != value, !value || canSearchTranslation else { return }
        inTranslation = value
        search(for: query)
    }

    func search(for value: String) {
        query = value
        cancel()
        scheduleSearch()
    }

    private func scheduleSearch() {
        task?.cancel()
        let term = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let document, !term.isEmpty else { return }
        if translated.isEmpty { isSearching = true }
        task = Task { [weak self, weak document] in
            try? await Task.sleep(for: .milliseconds(160))
            guard !Task.isCancelled, let self, let document, self.document === document else { return }
            if inTranslation {
                let hits = await translation?.matches(term) ?? []
                guard !Task.isCancelled, self.document === document, inTranslation else { return }
                translated = hits
                if let place {
                    // Updates may add earlier matches or remove this one.
                    // Never turn a page on the reader's behalf during refresh.
                    isSearching = false
                    count = hits.count
                    if let index = hits.firstIndex(where: { $0.page == place.page && $0.area == place.area }) {
                        if current == 0 { select(index, navigate: false) }
                        else { current = index + 1 }
                    } else {
                        current = 0
                    }
                } else {
                    showResults(hits.count)
                }
                return
            }
            collecting = true
            document.beginFindString(term, withOptions: .caseInsensitive)
        }
    }

    func move(by offset: Int) {
        guard !isSearching, count > 0 else { return }
        if current == 0 { select(offset < 0 ? count - 1 : 0); return }
        select((current - 1 + offset + count) % count)
    }

    private func collect(_ notification: Notification) {
        guard collecting, notification.object as? PDFDocument === document,
              let selection = notification.userInfo?["PDFDocumentFoundSelection"] as? PDFSelection else { return }
        matches.append(selection)
    }

    private func finish(_ notification: Notification) {
        guard collecting, notification.object as? PDFDocument === document else { return }
        collecting = false
        showResults(matches.count)
    }

    private func showResults(_ count: Int) {
        self.count = count
        isSearching = false
        if count > 0 { select(0) }
        if let window = view?.window {
            let summary = count == 0 ? words("No matches", "无匹配项") : words("\(count) matches", "共 \(count) 项匹配")
            NSAccessibility.post(element: window, notification: .announcementRequested, userInfo: [
                .announcement: summary, .priority: NSAccessibilityPriorityLevel.medium.rawValue,
            ])
        }
    }

    private func select(_ index: Int, navigate: Bool = true) {
        guard let view else { return }
        current = index + 1
        if inTranslation {
            let hit = translated[index]
            guard let page = document?.page(at: hit.page) else { return }
            place = (hit.page, hit.area)
            if navigate { translation?.prepareJump?(hit.page) }
            guard translated.indices.contains(index) else { return }
            view.setCurrentSelection(page.selection(for: hit.area), animate: false)
            if navigate { view.go(to: hit.area, on: page) }
            selectionTask?.cancel()
            if document?.allowsCopying == true {
                selection = Selection(start: hit.page + 1, end: hit.page + 1, text: hit.original, translation: hit.translation)
            }
            return
        }
        let selection = matches[index]
        if let page = selection.pages.first, let document { translation?.prepareJump?(document.index(for: page)) }
        view.setCurrentSelection(selection, animate: false)
        view.go(to: selection)
        // A find result is final. Don't offer the previous page's quote while waiting for a drag to settle.
        selectionTask?.cancel()
        refreshSelection()
    }

    private func cancel() {
        task?.cancel()
        task = nil
        collecting = false
        if document?.isFinding == true { document?.cancelFindString() }
        matches.removeAll()
        translated.removeAll()
        place = nil
        count = 0
        current = 0
        isSearching = false
        view?.setCurrentSelection(nil, animate: false)
        selectionTask?.cancel()
        selection = nil
    }

    private func stopObserving() {
        observers.forEach { NotificationCenter.default.removeObserver($0) }
        observers.removeAll()
        translation?.onChange = nil
        translation = nil
        selectionTask?.cancel()
        canSearchTranslation = false
    }
}

struct FolderPDFReadingView: View {
    let url: URL
    let position: FolderPDFPosition?
    @ObservedObject var search: FolderPDFSearch
    var jump: FolderPDFJump? = nil
    var projectFile: String? = nil
    let onPositionChange: (FolderPDFPosition) -> Void

    var body: some View {
        VStack(spacing: 0) {
            if search.presentation != nil {
                FolderPDFSearchBar(search: search).id(search.presentation)
                Divider()
            }
            FolderPDFReader(url: url, position: position, search: search, jump: jump, onPositionChange: onPositionChange)
                .overlay(alignment: .bottomTrailing) {
                    if let selection = search.selection {
                        let note = words("Select one translated paragraph to include its translation. Formulas, scans and rotated pages may have no translation.",
                                         "请选择同一段已译文字。公式、扫描件、旋转页等可能没有译文。")
                        CitedExcerptButton(excerpt: selection.excerpt(title: url.lastPathComponent, file: projectFile),
                                           translated: search.inTranslation, note: search.canSearchTranslation ? note : nil)
                            .id(selection)
                            .buttonStyle(.borderedProminent)
                            .padding(16)
                    }
                }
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
        if search.current == 0 { return words("\(search.count) matches", "共 \(search.count) 项匹配") }
        return words("\(search.current) of \(search.count)", "第 \(search.current) 项，共 \(search.count) 项")
    }

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "magnifyingglass").accessibilityHidden(true)
            if search.canSearchTranslation {
                Picker(words("Search in", "查找范围"), selection: Binding(get: { search.inTranslation }, set: search.setTranslation)) {
                    Text(words("Original", "原文")).tag(false)
                    Text(words("Translated", "已译内容")).tag(true)
                }
                .pickerStyle(.segmented).labelsHidden().fixedSize().controlSize(.small)
            }
            let prompt = search.inTranslation ? words("Find in translated passages", "查找已译段落") : words("Find in the original PDF", "查找 PDF 原文")
            TextField(prompt, text: Binding(get: { search.query }, set: search.search))
                .accessibilityLabel(prompt)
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
