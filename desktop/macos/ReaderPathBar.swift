import SwiftUI

/// One step of the path above a document: a folder or a part of the book.
struct ReaderPathSegment: Identifiable {
    let id: String
    let title: String
    var open: (() -> Void)? = nil

    /// The path to a document: the chapters that hold it when the book's
    /// contents list it and `prefersFiles` is off, otherwise its folders.
    @MainActor
    static func trail(source: String?, title: String, chapters: [SidebarChapter], chapter: String?,
                      prefersFiles: Bool, openChapter: @escaping (ReadingPosition) -> Void,
                      revealFolder: @escaping (String) -> Void) -> [ReaderPathSegment] {
        if !prefersFiles || source == nil, let chapter, let path = chapterPath(to: chapter, in: chapters) {
            return path.dropLast().map { item in
                ReaderPathSegment(id: "chapter:\(item.id)", title: item.title,
                                  open: item.position.map { position in { openChapter(position) } })
            } + [ReaderPathSegment(id: "page", title: path.last?.title ?? title)]
        }
        guard let source else { return [ReaderPathSegment(id: "page", title: title)] }
        let parts = source.split(separator: "/").map(String.init)
        var folder = ""
        var segments: [ReaderPathSegment] = []
        for part in parts.dropLast() {
            folder += folder.isEmpty ? part : "/\(part)"
            let path = folder
            segments.append(ReaderPathSegment(id: "folder:\(path)", title: part, open: { revealFolder(path) }))
        }
        return segments + [ReaderPathSegment(id: "page", title: title)]
    }

    private static func chapterPath(to chapter: String, in chapters: [SidebarChapter]) -> [SidebarChapter]? {
        for item in chapters {
            if let position = item.position, position.chapter == chapter, position.anchor == nil { return [item] }
            if let path = chapterPath(to: chapter, in: item.children) { return [item] + path }
        }
        return nil
    }
}

/// The bar above a document: Back and Forward, then where the document is.
struct ReaderPathBar: View {
    @ObservedObject var history: ReaderPageHistory
    let segments: [ReaderPathSegment]
    /// A jump inside the book can be undone even with no page to go back to.
    var canReturn = false
    let back: () -> Void
    let forward: () -> Void

    var body: some View {
        HStack(spacing: 2) {
            navigationButton(words("Back", "后退"), symbol: "chevron.backward", shortcut: "⌘[",
                             enabled: history.canGoBack || canReturn, action: back)
            navigationButton(words("Forward", "前进"), symbol: "chevron.forward", shortcut: "⌘]",
                             enabled: history.canGoForward, action: forward)
            path
                .padding(.leading, 8)
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 10)
        .frame(height: 30)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(words("Document path", "文档路径"))
    }

    private var path: some View {
        HStack(spacing: 5) {
            ForEach(Array(segments.enumerated()), id: \.element.id) { offset, segment in
                if offset > 0 {
                    Text("/")
                        .foregroundStyle(.tertiary)
                        .accessibilityHidden(true)
                }
                let isLast = offset == segments.count - 1
                if let open = segment.open, !isLast {
                    Button(action: open) {
                        Text(segment.title).lineLimit(1)
                    }
                    .buttonStyle(PathSegmentStyle())
                    .help(segment.title)
                } else {
                    Text(segment.title)
                        .lineLimit(1)
                        .foregroundStyle(isLast ? .primary : .secondary)
                        .layoutPriority(isLast ? 1 : 0)
                        .help(segment.title)
                }
            }
        }
        .font(.callout)
        .truncationMode(.middle)
    }

    private func navigationButton(_ title: String, symbol: String, shortcut: String, enabled: Bool,
                                  action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(.system(size: ReaderLook.size12, weight: .medium))
                .frame(width: 24, height: 22)
                .contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
        .foregroundStyle(enabled ? .secondary : .quaternary)
        .disabled(!enabled)
        .help("\(title) (\(shortcut))")
        .accessibilityLabel(title)
    }

    private struct PathSegmentStyle: ButtonStyle {
        func makeBody(configuration: Configuration) -> some View {
            Label(configuration: configuration)
        }

        private struct Label: View {
            let configuration: Configuration
            @State private var hovering = false

            var body: some View {
                configuration.label
                    .foregroundStyle(hovering ? .primary : .secondary)
                    .padding(.horizontal, 3)
                    .padding(.vertical, 1)
                    .background(.primary.opacity(configuration.isPressed ? 0.1 : hovering ? 0.055 : 0),
                                in: RoundedRectangle(cornerRadius: ReaderLook.cornerSmall))
                    .onHover { hovering = $0 }
            }
        }
    }
}
