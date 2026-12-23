import SwiftUI

/// The bar under a document: the files that link to it, its front matter
/// fields, whether it is being read or edited, and its length.
struct ReaderStatusBar: View {
    @ObservedObject var folder: FolderSession
    /// The folder's draft edits: typing does not republish the folder, so the
    /// word count follows the draft through these.
    @ObservedObject var edits: MarkdownDraftEdits
    let source: String
    /// Whether the document shows as Markdown source; nil when it can't switch.
    let isEditing: Bool?
    let toggleEditing: () -> Void
    let openFile: (String) -> Void
    let actions: ReaderActions
    @State private var stats = ReaderPageStats()
    @State private var showsBacklinks = false

    var body: some View {
        HStack(spacing: 14) {
            GeometryReader { space in
                TwoPagesHint(actions: actions, isReading: isEditing != true, source: source, space: space.size.width)
                    .frame(maxHeight: .infinity)
            }
            backlinks
            if stats.properties > 0 {
                Text(documentCount(stats.properties, words("property", "个属性"), words("properties", "个属性")))
            }
            if let isEditing {
                Button(action: toggleEditing) {
                    Image(systemName: isEditing ? "pencil" : "book")
                        .frame(width: 18, height: 18)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.borderless)
                .help(isEditing ? words("Editing Markdown source. Click to read.", "正在编辑 Markdown 源码，点按切换为阅读")
                      : words("Reading. Click to edit the Markdown source.", "正在阅读，点按编辑 Markdown 源码"))
                .accessibilityLabel(isEditing ? words("Show Reading View", "切换为阅读") : words("Edit Markdown", "编辑 Markdown"))
            }
            DocumentLength(stats: stats)
        }
        .font(.caption.monospacedDigit())
        .foregroundStyle(.secondary)
        .lineLimit(1)
        .padding(.horizontal, 14)
        .frame(height: 24)
        .background(.bar)
        .overlay(alignment: .top) { Divider() }
        .task(id: key) { await measure() }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(words("Document status", "文档状态"))
    }

    @ViewBuilder
    private var backlinks: some View {
        let label = documentCount(stats.backlinks.count, words("backlink", "个反向链接"), words("backlinks", "个反向链接"))
        if stats.backlinks.isEmpty {
            Text(label)
        } else {
            Button(label) { showsBacklinks.toggle() }
                .buttonStyle(.borderless)
                .foregroundStyle(.secondary)
                .help(words("Show the files that link here", "查看链接到此文档的文件"))
                .popover(isPresented: $showsBacklinks, arrowEdge: .top) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(words("Linked from", "被以下文件引用"))
                            .font(.caption.weight(.semibold))
                            .foregroundStyle(.secondary)
                            .padding(.horizontal, 8)
                            .padding(.bottom, 4)
                        ForEach(stats.backlinks, id: \.self) { path in
                            Button {
                                showsBacklinks = false
                                openFile(path)
                            } label: {
                                VStack(alignment: .leading, spacing: 1) {
                                    Text(((path as NSString).lastPathComponent as NSString).deletingPathExtension)
                                        .lineLimit(1)
                                    if path.contains("/") {
                                        Text((path as NSString).deletingLastPathComponent)
                                            .font(.caption)
                                            .foregroundStyle(.secondary)
                                            .lineLimit(1)
                                            .truncationMode(.middle)
                                    }
                                }
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(.horizontal, 8)
                                .padding(.vertical, 4)
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    .padding(10)
                    .frame(minWidth: 220, maxWidth: 340)
                }
        }
    }

    private struct Key: Equatable {
        let source: String
        let index: UUID?
        let draft: String?
    }

    private var key: Key {
        let draft = folder.selected?.relativePath == source ? folder.markdownDraft?.text : nil
        return Key(source: source, index: folder.index?.id, draft: draft)
    }

    private func measure() async {
        let key = key
        // Typing changes the text many times a second; count once it settles.
        if key.draft != nil {
            do { try await Task.sleep(nanoseconds: 250_000_000) } catch { return }
        }
        let snapshot = folder.snapshot
        let texts = folder.index?.markdownTexts
        let file = snapshot?.fileURL(for: key.source)
        let worker = Task.detached(priority: .utility) { () -> ReaderPageStats in
            var stats = ReaderPageStats()
            let text = key.draft ?? texts?.first(where: { $0.path == key.source })?.text
                ?? file.flatMap { try? String(contentsOf: $0, encoding: .utf8) }
            if let text {
                (stats.words, stats.characters, stats.properties) = ReaderPageStats.measure(text)
            }
            if let texts, let snapshot, !Task.isCancelled {
                stats.backlinks = ReaderPageStats.backlinks(to: key.source, in: texts, snapshot: snapshot)
            }
            return stats
        }
        let result = await withTaskCancellationHandler { await worker.value } onCancel: { worker.cancel() }
        guard !Task.isCancelled, key == self.key else { return }
        if stats != result { stats = result }
    }
}

/// Says, the first time a window has room for two facing pages, that a book
/// can be read that way. It takes free space in the status bar, so it covers
/// no text and moves none. Left alone it goes away, and it never returns.
struct TwoPagesHint: View {
    let actions: ReaderActions
    let isReading: Bool
    let source: String
    let space: CGFloat
    var isAppActive: @MainActor () -> Bool = { NSApp.isActive }
    @AppStorage(ReaderPageLayout.twoPagesPreference) private var twoPages = false
    @AppStorage(ReaderPageLayout.twoPagesHintPreference) private var shown = false
    @State private var isVisible = false
    @State private var isHovered = false

    private struct Occasion: Equatable {
        let source: String
        let space: CGFloat
        let isReading: Bool
        let twoPages: Bool
    }

    var body: some View {
        ZStack(alignment: .leading) {
            if isVisible {
                Button { twoPages = true } label: {
                    Label(words("Room for two pages – try it", "窗口够宽，试试双页阅读"), systemImage: "book")
                        .contentShape(Rectangle())
                }
                .buttonStyle(.borderless)
                .foregroundStyle(Color.accentColor)
                .fixedSize()
                .help(words("Later, choose View → Two Pages", "以后可在「显示」菜单中选「双页阅读」"))
                .onHover { isHovered = $0 }
                .transition(.opacity)
            }
        }
        .animation(ReaderLook.slow, value: isVisible)
        .task(id: Occasion(source: source, space: space, isReading: isReading, twoPages: twoPages)) { await offer() }
        .task(id: isVisible) { await leave() }
    }

    private func offer() async {
        if twoPages || !isReading { isVisible = false }
        if twoPages { shown = true }
        guard !shown, isReading, space > 240 else { return }
        // Once the window and the page have come to rest.
        do { try await Task.sleep(for: .seconds(2.5)) } catch { return }
        guard isAppActive(), await actions.invitesTwoPages(), !Task.isCancelled, !shown else { return }
        shown = true
        isVisible = true
    }

    private func leave() async {
        guard isVisible else { return }
        repeat {
            do { try await Task.sleep(for: .seconds(8)) } catch { return }
        } while isHovered
        isVisible = false
    }
}

private func documentCount(_ value: Int, _ one: String, _ many: String) -> String {
    let number = value.formatted(.number)
    return "\(number) \(value == 1 ? one : many)"
}

private struct DocumentLength: View {
    let stats: ReaderPageStats

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: 14) {
                wordCount
                Text(documentCount(stats.characters, words("character", "字符"), words("characters", "字符")))
            }
            wordCount
        }
    }

    private var wordCount: some View {
        Text(documentCount(stats.words, words("word", "字"), words("words", "字")))
    }
}

/// Observe the draft here so typing never rebuilds the editor or its window.
struct UntitledStatusBar: View {
    @ObservedObject var draft: UntitledMarkdown
    let canSave: Bool
    let save: () -> Void
    @State private var stats = ReaderPageStats()

    var body: some View {
        HStack(spacing: 10) {
            if draft.contents.isDirty {
                Text(words("Not saved", "尚未保存"))
                    .foregroundStyle(.secondary)
            }
            Button(words("Save…", "保存…"), action: save)
                .buttonStyle(.borderless)
                .foregroundStyle(Color.accentColor)
                .help(words("Save Markdown File (⌘S)", "保存 Markdown 文件（⌘S）"))
                .disabled(!canSave || draft.isComposing)
                .layoutPriority(1)
            Spacer(minLength: 0)
            DocumentLength(stats: stats)
                .foregroundStyle(.secondary)
        }
        .font(.caption.monospacedDigit())
        .lineLimit(1)
        .padding(.horizontal, 14)
        .frame(height: 24)
        .background(.bar)
        .overlay(alignment: .top) { Divider() }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(words("Document status", "文档状态"))
        .task(id: draft.contents.text) {
            do { try await Task.sleep(for: .milliseconds(250)) } catch { return }
            let text = draft.contents.text
            let worker = Task.detached(priority: .utility) { ReaderPageStats.measure(text) }
            let result = await withTaskCancellationHandler { await worker.value } onCancel: { worker.cancel() }
            guard !Task.isCancelled else { return }
            stats = ReaderPageStats(words: result.words, characters: result.characters)
        }
    }
}
