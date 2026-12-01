import SwiftUI

enum KnowledgeMapState {
    case loading
    case ready(BookKnowledgeMap)
    case oversized
    case failed
}

struct KnowledgeMapView: View {
    let bookTitle: String
    let state: KnowledgeMapState
    let openSource: (BookKnowledgeMap.Source) -> Void
    let retry: () -> Void

    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var colorScheme
    @AppStorage(ReaderAccent.preference) private var accent: ReaderAccent = .book

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 16) {
                VStack(alignment: .leading, spacing: 4) {
                    Text(words("Knowledge Map", "知识图谱"))
                        .font(.title2.weight(.semibold))
                        .accessibilityAddTraits(.isHeader)
                    Text(bookTitle)
                        .font(.callout)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .help(bookTitle)
                    if case .ready(let map) = state, map.isPartial {
                        Text(words("Sampled across chapters", "长书图谱按章节抽样生成"))
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                }
                Spacer()
                Button(words("Done", "完成")) { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding(.horizontal, 22)
            .padding(.vertical, 16)
            Divider()
            content
        }
        .frame(width: 668, height: 510)
        .background(Color(nsColor: .windowBackgroundColor))
        .tint(accent.tint(in: colorScheme))
    }

    @ViewBuilder
    private var content: some View {
        switch state {
        case .loading:
            ProgressView(words("Finding concepts in this book…", "正在整理书中概念…"))
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        case .ready(let map) where !map.concepts.isEmpty:
            KnowledgeMapExplorer(map: map, tint: accent.tint(in: colorScheme), openSource: openSource)
        case .ready:
            VStack(alignment: .center, spacing: 8) {
                Text(words("No concepts found", "暂未找到概念"))
                    .font(.headline)
                Text(words("Maps use chapter headings and passages in the book.", "图谱根据章节标题和书中原文整理。"))
                    .foregroundStyle(.secondary)
            }
            .padding(24)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        case .oversized:
            VStack(spacing: 8) {
                Text(words("This book is too large to map", "这本书超出了图谱生成上限"))
                    .font(.headline)
                Text(words("Use the table of contents or search to explore its chapters.", "你仍可通过目录和搜索浏览各章。"))
                    .foregroundStyle(.secondary)
            }
            .padding(24)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        case .failed:
            VStack(spacing: 12) {
                Text(words("Couldn’t build the knowledge map", "无法生成知识图谱"))
                    .font(.headline)
                Button(words("Try Again", "重试"), action: retry)
                    .buttonStyle(.bordered)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }
}

private struct KnowledgeMapExplorer: View {
    let map: BookKnowledgeMap
    let tint: Color
    let openSource: (BookKnowledgeMap.Source) -> Void

    private final class Selection: ObservableObject {
        @Published var query = ""
        @Published var concept: String?
        @Published var connection: String?
    }

    @StateObject private var selection = Selection()

    private var visibleConcepts: [BookKnowledgeMap.Concept] {
        let term = selection.query.trimmingCharacters(in: .whitespacesAndNewlines)
        if term.isEmpty { return map.concepts }
        return map.concepts.filter { $0.title.localizedStandardContains(term) }
    }

    var body: some View {
        HStack(spacing: 0) {
            conceptsSidebar
                .frame(width: 190)
            Divider()
            if let concept = map.concepts.first(where: { $0.id == selection.concept }) {
                explorer(for: concept)
            } else {
                Text(visibleConcepts.isEmpty
                     ? words("Try a shorter search term.", "试试更短的关键词。")
                     : words("Choose a concept to see its sources.", "选择一个概念，查看它的原文出处。"))
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .onAppear { selection.concept = selection.concept ?? map.concepts.first?.id }
        .onChange(of: selection.query) { _ in
            if !visibleConcepts.contains(where: { $0.id == selection.concept }) {
                selection.concept = visibleConcepts.first?.id
            }
        }
        .onChange(of: selection.concept) { _ in selection.connection = nil }
    }

    private var conceptsSidebar: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 7) {
                Image(systemName: "magnifyingglass")
                    .foregroundStyle(.secondary)
                    .accessibilityHidden(true)
                TextField(words("Find a concept", "搜索概念"), text: $selection.query)
                    .textFieldStyle(.plain)
                if !selection.query.isEmpty {
                    Button { selection.query = "" } label: {
                        Image(systemName: "xmark.circle.fill")
                            .foregroundStyle(.secondary)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(words("Clear search", "清除搜索"))
                }
            }
            .padding(8)
            .background(.primary.opacity(0.06), in: RoundedRectangle(cornerRadius: 7))
            .padding(12)

            if visibleConcepts.isEmpty {
                Text(words("No matching concepts", "没有匹配的概念"))
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .padding(.horizontal, 14)
                    .padding(.top, 6)
                Spacer()
            } else {
                ScrollView {
                    LazyVStack(spacing: 2) {
                        ForEach(visibleConcepts) { concept in
                            let active = selection.concept == concept.id
                            Button { selection.concept = concept.id } label: {
                                Text(concept.title)
                                    .fontWeight(active ? .semibold : .regular)
                                    .foregroundStyle(active ? tint : .primary)
                                    .lineLimit(2)
                                    .frame(maxWidth: .infinity, alignment: .leading)
                                    .padding(.horizontal, 9)
                                    .padding(.vertical, 7)
                                    .background(active ? tint.opacity(0.14) : .clear,
                                                in: RoundedRectangle(cornerRadius: 6))
                                    .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .accessibilityAddTraits(active ? .isSelected : [])
                            .help(concept.title)
                        }
                    }
                    .padding(.horizontal, 10)
                    .padding(.bottom, 10)
                }
                .accessibilityLabel(words("Concepts in this book", "本书概念"))
            }
        }
        .frame(maxHeight: .infinity, alignment: .topLeading)
        .background(Color(nsColor: .controlBackgroundColor))
    }

    private func explorer(for concept: BookKnowledgeMap.Concept) -> some View {
        let connections = Array(map.connections(for: concept.id).prefix(6))
        let connection = connections.first(where: { $0.id == selection.connection })
        let sources = connection?.sources ?? concept.sources

        return VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .firstTextBaseline) {
                Text(words("Related concepts", "相关概念"))
                    .font(.headline)
                    .accessibilityAddTraits(.isHeader)
                Spacer()
                if !connections.isEmpty {
                    Text(words("Select a related concept to see shared passages", "点选相关概念查看共同出处"))
                        .font(.callout)
                        .foregroundStyle(.secondary)
                }
            }
            .padding(.bottom, 10)
            if connections.isEmpty {
                Text(concept.title)
                    .font(.title3.weight(.semibold))
                    .lineLimit(2)
                    .padding(.bottom, 3)
                Text(words("No linked concepts in this book", "暂无共同出现的其他概念"))
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .padding(.bottom, 15)
            } else {
                KnowledgeNeighborhood(concept: concept, connections: connections, selection: $selection.connection, tint: tint)
                    .frame(height: 155)
                    .padding(.bottom, 15)
            }
            Divider()
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                Text(connection == nil ? words("Sources", "原文出处") : words("Shared passages", "共同出现的原文"))
                    .font(.headline)
                    .accessibilityAddTraits(.isHeader)
                Spacer()
                if let connection {
                    Button(words("Explore this concept", "以此概念为中心")) {
                        selection.query = ""
                        selection.concept = connection.id
                    }
                    .buttonStyle(.link)
                    .accessibilityLabel(words("Explore \(connection.title)", "以「\(connection.title)」为中心"))
                }
            }
            .padding(.vertical, 10)

            if sources.isEmpty {
                Text(words("No passages to show", "暂无可显示的原文"))
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .frame(maxHeight: .infinity, alignment: .topLeading)
            } else {
                ScrollView {
                    LazyVStack(spacing: 7) {
                        ForEach(sources) { source in
                            KnowledgeSourceRow(source: source, open: { openSource(source) })
                        }
                    }
                }
                .id(connection?.id ?? concept.id)
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}

private struct KnowledgeNeighborhood: View {
    let concept: BookKnowledgeMap.Concept
    let connections: [BookKnowledgeMap.Connection]
    @Binding var selection: String?
    let tint: Color

    var body: some View {
        GeometryReader { geometry in
            let size = geometry.size
            let center = CGPoint(x: size.width / 2, y: size.height / 2)
            let nodeWidth = min(133, size.width * 0.30)
            ZStack {
                Canvas { context, _ in
                    for (index, connection) in connections.enumerated() {
                        var path = Path()
                        path.move(to: center)
                        path.addLine(to: position(index, in: size, nodeWidth: nodeWidth))
                        let selected = connection.id == selection
                        context.stroke(path, with: .color(selected ? tint : .secondary.opacity(0.36)),
                                       lineWidth: selected ? 1.8 : 1)
                    }
                }
                .accessibilityHidden(true)

                node(concept.title, emphasized: true, isCenter: true, width: nodeWidth) { selection = nil }
                    .accessibilityLabel(words("\(concept.title), current concept, show all sources", "\(concept.title)，当前概念，显示全部出处"))
                    .position(center)

                ForEach(Array(connections.enumerated()), id: \.element.id) { index, connection in
                    let selected = selection == connection.id
                    node(connection.title, emphasized: selected, width: nodeWidth) {
                        selection = selected ? nil : connection.id
                    }
                    .accessibilityHint(words("Show passages that mention both concepts", "查看两个概念共同出现的原文"))
                    .accessibilityAddTraits(selected ? .isSelected : [])
                    .position(position(index, in: size, nodeWidth: nodeWidth))
                }
            }
        }
        .background(.primary.opacity(0.03), in: RoundedRectangle(cornerRadius: 10))
        .accessibilityElement(children: .contain)
        .accessibilityLabel(words("Related concept map", "相关概念图"))
    }

    private func position(_ index: Int, in size: CGSize, nodeWidth: CGFloat) -> CGPoint {
        let leftCount = (connections.count + 1) / 2
        let left = index < leftCount
        let columnCount = left ? leftCount : connections.count - leftCount
        let row = left ? index : index - leftCount
        let x = 10 + nodeWidth / 2
        let y = columnCount == 1 ? size.height / 2 : 27 + (size.height - 54) * CGFloat(row) / CGFloat(columnCount - 1)
        return CGPoint(x: left ? x : size.width - x, y: y)
    }

    private func node(_ title: String, emphasized: Bool, isCenter: Bool = false, width: CGFloat,
                      select: @escaping () -> Void) -> some View {
        Button(action: select) {
            Text(title)
                .font(.callout.weight(emphasized ? .semibold : .medium))
                .multilineTextAlignment(.center)
                .lineLimit(2)
                .padding(.horizontal, 6)
                .frame(width: width, height: 39)
                .foregroundStyle(emphasized ? tint : .primary)
                .background {
                    RoundedRectangle(cornerRadius: 8)
                        .fill(Color(nsColor: .controlBackgroundColor))
                    if isCenter {
                        RoundedRectangle(cornerRadius: 8).fill(tint.opacity(0.12))
                    }
                }
                .overlay {
                    RoundedRectangle(cornerRadius: 8)
                        .strokeBorder(emphasized ? tint : .secondary.opacity(0.24), lineWidth: emphasized ? 1.4 : 1)
                }
                .contentShape(RoundedRectangle(cornerRadius: 8))
        }
        .buttonStyle(.plain)
        .help(title)
    }
}

private struct KnowledgeSourceRow: View {
    let source: BookKnowledgeMap.Source
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            HStack(alignment: .top, spacing: 12) {
                VStack(alignment: .leading, spacing: 5) {
                    Text(source.heading.flatMap { $0 == source.chapterTitle ? nil : $0 }
                        .map { "\(source.chapterTitle)  ›  \($0)" } ?? source.chapterTitle)
                        .font(.callout.weight(.semibold))
                        .lineLimit(2)
                    if !source.excerpt.isEmpty {
                        Text(source.excerpt)
                            .font(.callout)
                            .foregroundStyle(.secondary)
                            .lineLimit(3)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                Image(systemName: "chevron.right")
                    .font(.caption)
                    .foregroundStyle(.tint)
                    .accessibilityHidden(true)
            }
            .padding(9)
            .background(.primary.opacity(0.04), in: RoundedRectangle(cornerRadius: 7))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(words("Go to this passage", "跳到这段原文"))
    }
}
