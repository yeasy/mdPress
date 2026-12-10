import AppKit
import SwiftUI

@MainActor
final class StandaloneReaderActions {
    fileprivate let pdf = FolderPDFSearch()
    fileprivate let text = FolderTextActions()
    fileprivate let html = LocalHTMLActions()
    private var source: URL?
    private(set) var position: StandaloneReadingHistory.Position?

    func prepare(for source: URL?, position: StandaloneReadingHistory.Position? = nil) {
        if self.source != source || position != nil {
            self.source = source
            self.position = position
        }
    }

    fileprivate func remember(_ position: StandaloneReadingHistory.Position, for source: URL) {
        if self.source == nil { self.source = source }
        if self.source == source { self.position = position }
    }

    func reloadHTML() -> Bool {
        guard html.canReload else { return false }
        html.reload()
        return true
    }

    func pdfSearch(in document: StandaloneDocument?) -> FolderPDFSearch? {
        guard case .pdf? = document else { return nil }
        return pdf
    }

    func find(in document: StandaloneDocument) {
        switch document {
        case .pdf: pdf.open()
        case .text, .table: text.find()
        case .html: html.openFind()
        }
    }
}

@MainActor
struct StandaloneReaderView: View {
    let document: StandaloneDocument
    let actions: StandaloneReaderActions
    private let onHTMLSource: (URL) -> Void
    private let history = StandaloneReadingHistory()
    @ObservedObject private var htmlActions: LocalHTMLActions
    @FocusState private var htmlFindFocused: Bool
    @StateObject private var loadingState = TextLoadingState()
    @State private var currentHTMLPage: URL?

    init(document: StandaloneDocument, actions: StandaloneReaderActions, onHTMLSource: @escaping (URL) -> Void = { _ in }) {
        self.document = document
        self.actions = actions
        self.onHTMLSource = onHTMLSource
        self._htmlActions = ObservedObject(wrappedValue: actions.html)
    }

    private enum TextPreview {
        case loading, ready(String), unavailable
    }

    private final class TextLoadingState: ObservableObject {
        @Published var preview: TextPreview = .loading
    }

    var body: some View {
        VStack(spacing: 0) {
            switch document {
            case .pdf(let url):
                FolderPDFReadingView(url: url, position: initialPosition?.pdf, search: actions.pdf) {
                    save(.init(pdf: $0))
                }
            case .text(let url), .table(let url):
                if case .table = document { tableControls; Divider() }
                textReader
                    .task(id: url) { await loadText(url) }
            case .html(let site):
                htmlControls(site.pages)
                Divider()
                if let finding = htmlActions.findPresentation {
                    htmlFindBar.id(finding)
                    Divider()
                }
                LocalHTMLReader(document: site, actions: htmlActions, position: initialPosition?.html) {
                    save(.init(html: $0))
                    if currentHTMLPage != $0.page, let source = site.sourceFile(for: $0.page) {
                        currentHTMLPage = $0.page
                        onHTMLSource(source)
                    }
                }
                .overlay {
                    if htmlActions.failed {
                        VStack(spacing: 12) {
                            Label(words("Couldn’t open this page", "无法打开此页面"), systemImage: "doc.badge.ellipsis")
                            Button(words("Try Again", "重试"), action: htmlActions.reload)
                        }
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                        .background(Color(nsColor: .windowBackgroundColor))
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var initialPosition: StandaloneReadingHistory.Position? {
        actions.position ?? history.position(for: document.url)
    }

    private func htmlControls(_ pages: [URL]) -> some View {
        HStack(spacing: 10) {
            Button(action: htmlActions.back) {
                Label(words("Previous Page", "上一页"), systemImage: "chevron.left")
            }
            .help(words("Previous Page", "上一页"))
            .disabled(!htmlActions.canGoBack)
            Button(action: htmlActions.forward) {
                Label(words("Next Page", "下一页"), systemImage: "chevron.right")
            }
            .help(words("Next Page", "下一页"))
            .disabled(!htmlActions.canGoForward)
            Button(action: htmlActions.reload) {
                Label(words("Reload Page", "重新载入网页"), systemImage: "arrow.clockwise")
            }
            .help(words("Reload Page", "重新载入网页"))
            Spacer()
            if pages.count > 1 {
                Menu {
                    ForEach(pages, id: \.self) { page in
                        Button(page.lastPathComponent) { htmlActions.open(page) }
                    }
                } label: {
                    Text(words("Pages", "页面"))
                }
                .fixedSize()
            }
        }
        .labelStyle(.iconOnly)
        .padding(.horizontal, 14)
        .padding(.vertical, 9)
    }

    private var tableControls: some View {
        HStack {
            Spacer()
            Button(words("Open in Default App", "用默认应用打开")) { NSWorkspace.shared.open(document.url) }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 9)
    }

    private var htmlFindBar: some View {
        HStack(spacing: 8) {
            TextField(words("Find in Webpage", "在网页中查找"), text: $htmlActions.query)
                .focused($htmlFindFocused)
                .onSubmit { htmlActions.find(backwards: false) }
                .onExitCommand(perform: htmlActions.closeFind)
            if htmlActions.matchFound == false {
                Text(words("No matches", "无匹配项"))
                    .foregroundStyle(.secondary)
                    .font(.caption)
            }
            Button { htmlActions.find(backwards: true) } label: {
                Label(words("Previous Match", "上一处匹配"), systemImage: "chevron.up")
            }
            Button { htmlActions.find(backwards: false) } label: {
                Label(words("Next Match", "下一处匹配"), systemImage: "chevron.down")
            }
            Button(action: htmlActions.closeFind) {
                Label(words("Close Find", "关闭查找"), systemImage: "xmark")
            }
        }
        .labelStyle(.iconOnly)
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .onAppear { htmlFindFocused = true }
    }

    @ViewBuilder
    private var textReader: some View {
        switch loadingState.preview {
        case .loading:
            ProgressView(words("Opening the file…", "正在打开文件…"))
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        case .ready(let text):
            FolderTextReader(text: text, position: initialPosition?.text, searchRequest: nil,
                             onPositionChange: { save(.init(text: $0)) }, actions: actions.text)
        case .unavailable:
            VStack(spacing: 12) {
                Label(words("Couldn’t preview this file", "无法预览此文件"), systemImage: "doc.badge.ellipsis")
                Button(words("Open in Default App", "用默认应用打开")) { NSWorkspace.shared.open(document.url) }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    private func loadText(_ url: URL) async {
        let load = Task.detached(priority: .userInitiated) { try FolderTextReader.read(url) }
        let result = await withTaskCancellationHandler { await load.result } onCancel: { load.cancel() }
        guard !Task.isCancelled else { return }
        loadingState.preview = (try? result.get()).map(TextPreview.ready) ?? .unavailable
    }

    private func save(_ position: StandaloneReadingHistory.Position) {
        actions.remember(position, for: document.url)
        history.save(position, for: document.url)
    }
}

struct StandaloneReadingHistory {
    struct Position: Codable, Equatable {
        var pdf: FolderPDFPosition?
        var text: Double?
        var html: LocalHTMLPosition?
    }

    private struct Entry: Codable {
        let url: URL
        let position: Position
    }

    private static let preference = "standaloneReadingPositions"
    private let defaults: UserDefaults

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
    }

    func position(for url: URL) -> Position? {
        entries.first(where: { $0.url == url })?.position
    }

    func save(_ position: Position, for url: URL) {
        let previous = entries
        guard previous.first(where: { $0.url == url })?.position != position else { return }
        let recent = [Entry(url: url, position: position)] + previous.filter { $0.url != url }.prefix(19)
        if let data = try? PropertyListEncoder().encode(recent) {
            defaults.set(data, forKey: Self.preference)
        }
    }

    private var entries: [Entry] {
        guard let data = defaults.data(forKey: Self.preference) else { return [] }
        return (try? PropertyListDecoder().decode([Entry].self, from: data)) ?? []
    }
}
