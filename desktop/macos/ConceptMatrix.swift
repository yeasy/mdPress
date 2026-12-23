import AppKit
import SwiftUI

/// The book's concepts against its chapters: how many passages of each
/// chapter discuss each concept. Read across a row to see where an idea
/// lives in the book, down a column to see what a chapter is about. It is a
/// visual index, counted on this Mac from the book's own text.
struct ConceptMatrix: Sendable {
    struct Column: Identifiable, Sendable {
        let id: String
        let title: String
    }

    struct Row: Identifiable, Sendable {
        let id: String
        let title: String
        /// Passages discussing the concept, per column.
        let counts: [Int]
        let total: Int
        /// The columns the concept appears in.
        let spread: Int
        /// The first column it appears in.
        let first: Int
    }

    enum Order: String, CaseIterable, Sendable {
        case firstAppearance, mostDiscussed, mostWidespread

        var title: String {
            switch self {
            case .firstAppearance: words("Reading Order", "出现顺序")
            case .mostDiscussed: words("Most Discussed", "讨论最多")
            case .mostWidespread: words("Most Widespread", "分布最广")
            }
        }
    }

    let columns: [Column]
    let rows: [Row]
    /// The most passages any one cell has.
    let peak: Int
    private let passages: BookPassageIndex.Passages
    private let cells: [String: [Int]]

    /// Counts each concept of the map in the book's passages.
    static func build(map: BookKnowledgeMap, index: BookPassageIndex) throws -> ConceptMatrix {
        var columns: [Column] = []
        var column: [String: Int] = [:]
        for passage in index.passages where column[passage.chapter] == nil {
            column[passage.chapter] = columns.count
            columns.append(Column(id: passage.chapter, title: passage.chapterTitle))
        }
        let texts = index.passages.map { ($0.text + "\n" + ($0.heading ?? "")).lowercased() }
        var rows: [Row] = []
        var cells: [String: [Int]] = [:]
        var peak = 0
        for concept in map.concepts where concept.kind == .concept {
            try Task.checkCancellation()
            var seen = Set<String>()
            let terms = ([concept.title] + concept.aliases).map { $0.lowercased() }
                .filter { $0.count >= 2 && seen.insert($0).inserted }
                .sorted { $0.count > $1.count }
            guard !terms.isEmpty else { continue }
            var counts = Array(repeating: 0, count: columns.count)
            for (number, text) in texts.enumerated() where terms.contains(where: { BookKnowledgeMap.containsTerm($0, in: text) }) {
                let passage = index.passages[number]
                guard let at = column[passage.chapter] else { continue }
                counts[at] += 1
                cells["\(concept.id)\u{0}\(at)", default: []].append(number)
            }
            let total = counts.reduce(0, +)
            guard total > 0, let first = counts.firstIndex(where: { $0 > 0 }) else { continue }
            peak = max(peak, counts.max() ?? 0)
            rows.append(Row(id: concept.id, title: concept.title, counts: counts, total: total,
                            spread: counts.count { $0 > 0 }, first: first))
        }
        return ConceptMatrix(columns: columns, rows: rows, peak: peak, passages: index.passages, cells: cells)
    }

    func rows(in order: Order) -> [Row] {
        switch order {
        case .firstAppearance:
            rows.sorted { ($0.first, -$0.total, $0.title) < ($1.first, -$1.total, $1.title) }
        case .mostDiscussed:
            rows.sorted { (-$0.total, $0.first, $0.title) < (-$1.total, $1.first, $1.title) }
        case .mostWidespread:
            rows.sorted { (-$0.spread, -$0.total, $0.title) < (-$1.spread, -$1.total, $1.title) }
        }
    }

    /// The passages behind one cell, in reading order.
    func passages(row: String, column: Int) -> [BookPassageIndex.Passage] {
        (cells["\(row)\u{0}\(column)"] ?? []).map { passages[$0] }
    }
}

/// The matrix drawn as a grid: one row per concept, one column per chapter,
/// darker where a chapter discusses the concept more. Hovering names the
/// cell; clicking lists its passages, which open in the reader.
struct ConceptMatrixView: View {
    let matrix: ConceptMatrix
    let tint: Color
    let open: (BookPassageIndex.Passage) -> Void

    @AppStorage("conceptMatrixOrder") private var order: ConceptMatrix.Order = .firstAppearance
    @State private var hovered: Cell?
    @State private var selected: Cell?
    @Environment(\.colorScheme) private var colorScheme

    private struct Cell: Equatable, Identifiable {
        let row: String
        let column: Int
        var id: String { "\(row)#\(column)" }
    }

    private static let titleWidth: CGFloat = 168
    private static let rowHeight: CGFloat = 20

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 12) {
                Picker(words("Order", "排序"), selection: $order) {
                    ForEach(ConceptMatrix.Order.allCases, id: \.self) { Text($0.title).tag($0) }
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .fixedSize()
                Spacer(minLength: 8)
                legend
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
            GeometryReader { geometry in
                let width = cellWidth(in: geometry.size.width)
                let rows = matrix.rows(in: order)
                VStack(spacing: 0) {
                    columnHeader(width: width)
                    ScrollView(.vertical) {
                        LazyVStack(spacing: 0) {
                            ForEach(rows) { row in
                                rowView(row, width: width)
                            }
                        }
                        .padding(.bottom, 8)
                    }
                }
            }
            Divider()
            status
                .padding(.horizontal, 14)
                .padding(.vertical, 7)
        }
    }

    private func cellWidth(in width: CGFloat) -> CGFloat {
        let available = max(0, width - Self.titleWidth - 36)
        return min(28, max(2, available / CGFloat(max(1, matrix.columns.count))))
    }

    private func columnHeader(width: CGFloat) -> some View {
        Canvas { context, size in
            let step = width >= 16 ? 1 : width >= 8 ? 5 : 10
            for column in matrix.columns.indices where (column + 1) % step == 0 || column == 0 || step == 1 {
                let x = Self.titleWidth + 22 + CGFloat(column) * width + width / 2
                let highlighted = hovered?.column == column
                let text = Text("\(column + 1)")
                    .font(.system(size: ReaderLook.size9, weight: highlighted ? .bold : .regular).monospacedDigit())
                    // foregroundStyle only keeps a Text a Text from macOS 14; Canvas draws Text.
                    .foregroundColor(highlighted ? tint : .secondary)
                context.draw(text, at: CGPoint(x: x, y: size.height / 2))
            }
        }
        .frame(height: 18)
        .accessibilityHidden(true)
    }

    private func rowView(_ row: ConceptMatrix.Row, width: CGFloat) -> some View {
        let active = hovered?.row == row.id
        return HStack(spacing: 8) {
            Text(row.title)
                .font(.callout.weight(active ? .semibold : .regular))
                .foregroundStyle(active ? tint : .primary)
                .lineLimit(1)
                .truncationMode(.tail)
                .frame(width: Self.titleWidth, alignment: .trailing)
                .help(row.title)
            Canvas { context, size in
                let gap: CGFloat = width >= 8 ? 1 : 0
                for (column, count) in row.counts.enumerated() {
                    let rect = CGRect(x: CGFloat(column) * width, y: 2, width: max(1, width - gap), height: size.height - 4)
                    let shape = Path(roundedRect: rect, cornerRadius: width >= 8 ? ReaderLook.cornerSmall : 0)
                    context.fill(shape, with: .color(color(for: count)))
                    if hovered?.column == column {
                        context.fill(shape, with: .color(.primary.opacity(count == 0 ? 0.08 : 0.12)))
                    }
                }
            }
            .frame(width: width * CGFloat(matrix.columns.count), height: Self.rowHeight)
            .contentShape(Rectangle())
            .onContinuousHover { phase in
                switch phase {
                case .active(let point):
                    let column = Int(point.x / width)
                    let cell = matrix.columns.indices.contains(column) ? Cell(row: row.id, column: column) : nil
                    if cell != hovered { hovered = cell }
                case .ended:
                    if hovered?.row == row.id { hovered = nil }
                }
            }
            .gesture(SpatialTapGesture().onEnded { value in
                let column = Int(value.location.x / width)
                guard row.counts.indices.contains(column), row.counts[column] > 0 else { return }
                selected = Cell(row: row.id, column: column)
            })
            .popover(item: Binding(get: { selected?.row == row.id ? selected : nil },
                                   set: { if $0 == nil { selected = nil } }),
                     attachmentAnchor: .rect(.rect(anchor(for: selected, width: width))), arrowEdge: .bottom) { cell in
                passageList(row: row, column: cell.column)
            }
            Spacer(minLength: 0)
        }
        .padding(.leading, 14)
        .background(active ? tint.opacity(0.06) : .clear)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(row.title)
        .accessibilityValue(summary(of: row))
    }

    private func anchor(for cell: Cell?, width: CGFloat) -> CGRect {
        CGRect(x: CGFloat(cell?.column ?? 0) * width, y: 0, width: max(width, 2), height: Self.rowHeight)
    }

    private func passageList(row: ConceptMatrix.Row, column: Int) -> some View {
        let passages = matrix.passages(row: row.id, column: column)
        return VStack(alignment: .leading, spacing: 8) {
            Text("\(row.title) · \(matrix.columns[column].title)")
                .font(.headline)
                .lineLimit(2)
            ScrollView {
                VStack(alignment: .leading, spacing: 4) {
                    ForEach(passages) { passage in
                        Button {
                            selected = nil
                            open(passage)
                        } label: {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(passage.heading ?? passage.chapterTitle).font(.callout.weight(.medium)).lineLimit(1)
                                Text(passage.text).font(.caption).foregroundStyle(.secondary).lineLimit(3)
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(.vertical, 5)
                            .padding(.horizontal, 8)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(MatrixRowStyle())
                        .help(words("Read this passage", "阅读这一段"))
                    }
                }
            }
            .frame(maxHeight: 320)
        }
        .padding(14)
        .frame(width: 340)
    }

    private var legend: some View {
        HStack(spacing: 10) {
            swatch(0, words("Not mentioned", "未出现"))
            swatch(max(1, matrix.peak / 4), words("Mentioned", "提到"))
            swatch(matrix.peak, words("Discussed at length", "集中讨论"))
        }
        .font(.caption)
        .foregroundStyle(.secondary)
        .accessibilityElement(children: .combine)
    }

    private func swatch(_ count: Int, _ label: String) -> some View {
        HStack(spacing: 4) {
            RoundedRectangle(cornerRadius: ReaderLook.cornerSmall).fill(color(for: count)).frame(width: 11, height: 11)
            Text(label)
        }
    }

    private var status: some View {
        let text: String = {
            guard let hovered, let row = matrix.rows.first(where: { $0.id == hovered.row }),
                  matrix.columns.indices.contains(hovered.column) else {
                return words("\(matrix.rows.count) concepts across \(matrix.columns.count) chapters. Click a cell to read its passages.",
                             "\(matrix.rows.count) 个概念 × \(matrix.columns.count) 章。点击格子可查看对应段落。")
            }
            let count = row.counts[hovered.column]
            let chapter = "\(hovered.column + 1). \(matrix.columns[hovered.column].title)"
            return count == 0 ? words("\(row.title) · \(chapter): not mentioned", "\(row.title) · \(chapter)：未出现")
                : words("\(row.title) · \(chapter): \(count) \(count == 1 ? "passage" : "passages")",
                        "\(row.title) · \(chapter)：\(count) 段")
        }()
        return Text(text)
            .font(.caption)
            .foregroundStyle(.secondary)
            .lineLimit(1)
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityHidden(true)
    }

    private func summary(of row: ConceptMatrix.Row) -> String {
        let top = row.counts.enumerated().filter { $0.element > 0 }.sorted { $0.element > $1.element }.prefix(3)
            .map { matrix.columns[$0.offset].title }
        return words("In \(row.spread) of \(matrix.columns.count) chapters, most in \(top.joined(separator: ", "))",
                     "出现在 \(matrix.columns.count) 章中的 \(row.spread) 章，最多的是 \(top.joined(separator: "、"))")
    }

    private func color(for count: Int) -> Color {
        guard count > 0, matrix.peak > 0 else { return .primary.opacity(0.05) }
        // A dark background mutes a faint tint, so the lightest shade starts brighter there.
        let floor = colorScheme == .dark ? 0.42 : 0.2
        return tint.opacity(floor + (1 - floor) * sqrt(Double(count) / Double(matrix.peak)))
    }
}

private struct MatrixRowStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .background(.primary.opacity(configuration.isPressed ? 0.1 : 0.04), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
    }
}
