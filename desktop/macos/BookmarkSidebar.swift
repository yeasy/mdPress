import SwiftUI

struct BookmarkSidebar: View {
    let bookmarks: [ReaderBookmark]
    let open: (ReaderBookmark) -> Void
    let remove: (ReaderBookmark) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(words("Bookmarks", "书签"))
                .font(.headline)
                .accessibilityAddTraits(.isHeader)
                .padding(.horizontal, 16)
                .padding(.vertical, 14)
            Divider()
            if bookmarks.isEmpty {
                VStack(alignment: .leading, spacing: 6) {
                    Text(words("No bookmarks yet", "暂无书签"))
                        .font(.callout.weight(.medium))
                    Text(words("Click the bookmark in the toolbar to save your place.", "点按工具栏上的书签图标，保存当前阅读位置。"))
                        .font(.callout)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .padding(16)
            } else {
                ScrollView {
                    LazyVStack(spacing: 8) {
                        ForEach(bookmarks) { bookmark in
                            BookmarkRow(bookmark: bookmark, open: { open(bookmark) }, remove: { remove(bookmark) })
                        }
                    }
                    .padding(10)
                }
            }
        }
        .frame(width: 248)
        .frame(maxHeight: .infinity, alignment: .topLeading)
        .background(Color(nsColor: .controlBackgroundColor))
    }
}

private struct BookmarkRow: View {
    let bookmark: ReaderBookmark
    let open: () -> Void
    let remove: () -> Void

    private var position: ReadingPosition { bookmark.position }
    private var chapter: String {
        position.chapterTitle ?? URL(fileURLWithPath: position.chapter).deletingPathExtension().lastPathComponent
    }

    var body: some View {
        HStack(alignment: .top, spacing: 4) {
            Button(action: open) {
                VStack(alignment: .leading, spacing: 4) {
                    Text(position.sectionTitle ?? chapter)
                        .font(.body.weight(.semibold))
                        .lineLimit(2)
                    if let passage = position.passage {
                        Text(passage)
                            .font(.callout)
                            .foregroundStyle(.secondary)
                            .lineLimit(2)
                    }
                    HStack(spacing: 6) {
                        if let section = position.sectionTitle, section != chapter {
                            Text(chapter)
                                .lineLimit(1)
                        }
                        if let fraction = position.fraction {
                            Text(fraction.formatted(.percent.precision(.fractionLength(0))))
                                .monospacedDigit()
                        }
                    }
                    .font(.caption)
                    .foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(words("Jump to bookmark", "跳到书签"))

            Menu {
                Button(words("Remove Bookmark", "移除书签"), role: .destructive, action: remove)
            } label: {
                Image(systemName: "ellipsis")
            }
            .menuStyle(.borderlessButton)
            .menuIndicator(.hidden)
            .fixedSize()
            .accessibilityLabel(words("Bookmark Options", "书签选项"))
        }
        .padding(9)
        .background(.primary.opacity(0.045), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
    }
}
