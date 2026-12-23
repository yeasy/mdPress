import SwiftUI

/// The links a book could add where it names its own chapters and sections,
/// to choose from before any Markdown file changes.
struct LinkSuggestionsReview: View {
    let suggestions: [BookLinkSuggestions.Suggestion]
    let add: ([BookLinkSuggestions.Suggestion]) -> Void
    let cancel: () -> Void
    @State private var chosen: Set<String>
    @Environment(\.colorScheme) private var colorScheme
    @AppStorage(ReaderAccent.preference) private var accent: ReaderAccent = .book

    init(suggestions: [BookLinkSuggestions.Suggestion], add: @escaping ([BookLinkSuggestions.Suggestion]) -> Void,
         cancel: @escaping () -> Void) {
        self.suggestions = suggestions
        self.add = add
        self.cancel = cancel
        _chosen = State(initialValue: Set(suggestions.map(\.id)))
    }

    private struct Chapter: Identifiable {
        let source: String
        let title: String
        let suggestions: [BookLinkSuggestions.Suggestion]
        var id: String { source }
    }

    private var chapters: [Chapter] {
        var order: [String] = []
        var grouped: [String: [BookLinkSuggestions.Suggestion]] = [:]
        for suggestion in suggestions {
            if grouped[suggestion.source] == nil { order.append(suggestion.source) }
            grouped[suggestion.source, default: []].append(suggestion)
        }
        return order.map { Chapter(source: $0, title: grouped[$0]?.first?.chapterTitle ?? $0, suggestions: grouped[$0] ?? []) }
    }

    var body: some View {
        let tint = accent.tint(in: colorScheme)
        VStack(alignment: .leading, spacing: 0) {
            VStack(alignment: .leading, spacing: 6) {
                Text(words("Suggested Links", "建议添加的链接"))
                    .font(.title3.weight(.semibold))
                    .accessibilityAddTraits(.isHeader)
                Text(words("These places name another chapter or section without linking to it. Only the name is turned into a link; nothing else in the files changes.",
                           "这些地方提到了书中其他章节或小节，但没有加链接。添加时只会把这个名称改成链接，文件中其他内容不变。"))
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(20)
            Divider()
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 14) {
                    ForEach(chapters) { chapter in
                        VStack(alignment: .leading, spacing: 4) {
                            HStack {
                                Text(chapter.title).font(.callout.weight(.semibold))
                                Text(chapter.source).font(.caption).foregroundStyle(.tertiary).lineLimit(1).truncationMode(.middle)
                                Spacer()
                            }
                            .accessibilityElement(children: .combine)
                            .accessibilityAddTraits(.isHeader)
                            ForEach(chapter.suggestions) { suggestion in
                                row(suggestion, tint: tint)
                            }
                        }
                    }
                }
                .padding(.horizontal, 20)
                .padding(.vertical, 14)
            }
            Divider()
            HStack(spacing: 10) {
                Button(chosen.count == suggestions.count ? words("Select None", "全不选") : words("Select All", "全选")) {
                    chosen = chosen.count == suggestions.count ? [] : Set(suggestions.map(\.id))
                }
                .buttonStyle(.link)
                Spacer()
                Text(words("You can undo this right after.", "添加后可立即撤销。"))
                    .font(.caption)
                    .foregroundStyle(.tertiary)
                Button(words("Cancel", "取消"), action: cancel)
                    .keyboardShortcut(.cancelAction)
                Button(chosen.count == 1 ? words("Add 1 Link", "添加 1 个链接") : words("Add \(chosen.count) Links", "添加 \(chosen.count) 个链接")) {
                    add(suggestions.filter { chosen.contains($0.id) })
                }
                .keyboardShortcut(.defaultAction)
                .disabled(chosen.isEmpty)
            }
            .padding(.horizontal, 20)
            .padding(.vertical, 14)
        }
        .frame(minWidth: 560, idealWidth: 620, minHeight: 360, idealHeight: 520)
        .tint(tint)
    }

    private func row(_ suggestion: BookLinkSuggestions.Suggestion, tint: Color) -> some View {
        let isOn = Binding(get: { chosen.contains(suggestion.id) },
                           set: { if $0 { chosen.insert(suggestion.id) } else { chosen.remove(suggestion.id) } })
        return HStack(alignment: .firstTextBaseline, spacing: 8) {
            Toggle(isOn: isOn) { EmptyView() }
                .toggleStyle(.checkbox)
                .labelsHidden()
                .accessibilityLabel(words("Link “\(suggestion.text)” to \(suggestion.target.place)",
                                          "把「\(suggestion.text)」链接到 \(suggestion.target.place)"))
            VStack(alignment: .leading, spacing: 3) {
                Text(highlighted(suggestion, tint: tint))
                    .font(.callout)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Label(suggestion.target.place, systemImage: "arrow.turn.down.right")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .help(suggestion.destination)
            }
        }
        .padding(.vertical, 6)
        .padding(.horizontal, 8)
        .background(.primary.opacity(chosen.contains(suggestion.id) ? 0.04 : 0.015), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
        .contentShape(Rectangle())
        .onTapGesture { isOn.wrappedValue.toggle() }
        .animation(ReaderLook.quick, value: chosen.contains(suggestion.id))
    }

    /// The line, with the name that would become a link marked.
    private func highlighted(_ suggestion: BookLinkSuggestions.Suggestion, tint: Color) -> AttributedString {
        let excerpt = suggestion.excerpt as NSString
        guard NSMaxRange(suggestion.excerptRange) <= excerpt.length else { return AttributedString(suggestion.excerpt) }
        var before = AttributedString(excerpt.substring(to: suggestion.excerptRange.location))
        var name = AttributedString(excerpt.substring(with: suggestion.excerptRange))
        var after = AttributedString(excerpt.substring(from: NSMaxRange(suggestion.excerptRange)))
        before.foregroundColor = .secondary
        after.foregroundColor = .secondary
        name.foregroundColor = tint
        name.underlineStyle = .single
        return before + name + after
    }
}
