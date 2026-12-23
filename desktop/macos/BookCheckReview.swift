import SwiftUI

/// What a whole-book check found, with the fixes to choose from before any
/// Markdown file changes.
struct BookCheckReview: View {
    let report: BookCheck.Report
    let fix: ([MarkdownEdits.Edit]) -> Void
    /// Shows a term, handing back what is chosen so a return keeps it.
    let openTerm: (BookCheck.UnusedTerm, Set<String>) -> Void
    let cancel: () -> Void
    @State private var chosen: Set<String>
    @State private var expanded: Set<String> = []
    @Environment(\.colorScheme) private var colorScheme
    @AppStorage(ReaderAccent.preference) private var accent: ReaderAccent = .book

    init(report: BookCheck.Report, chosen: Set<String>? = nil, fix: @escaping ([MarkdownEdits.Edit]) -> Void,
         openTerm: @escaping (BookCheck.UnusedTerm, Set<String>) -> Void, cancel: @escaping () -> Void) {
        self.report = report
        self.fix = fix
        self.openTerm = openTerm
        self.cancel = cancel
        _chosen = State(initialValue: chosen ?? Set(report.spellings.map { "s:" + $0.id } + report.namedEarly.map { "n:" + $0.id }))
    }

    private var allFixes: Set<String> { Set(report.spellings.map { "s:" + $0.id } + report.namedEarly.map { "n:" + $0.id }) }

    private var edits: [MarkdownEdits.Edit] {
        BookCheck.edits(spellings: report.spellings.filter { chosen.contains("s:" + $0.id) },
                        links: report.namedEarly.filter { chosen.contains("n:" + $0.id) })
    }

    private var summary: String {
        if report.isEmpty {
            return report.filesInUse > 0
                ? words("Nothing to fix in the files that are saved.", "已保存的文件中没有需要修改的地方。")
                : words("Nothing to fix: names are spelled one way, sections aren’t named before they’re explained, and every glossary term is used.",
                        "没有需要修改的地方：名称写法一致，没有在讲到之前提及的小节，术语表中的词也都用到了。")
        }
        if allFixes.isEmpty {
            return words("These need a writer’s judgment; nothing here changes a file.", "以下内容需要作者自行判断，不会改动文件。")
        }
        return words("What a careful editor would mark, from the running text only. Choose the fixes to make; nothing else in the files changes.",
                     "只看正文，标出细心的编辑会指出的问题。选择要修改的项，文件中的其他内容不会改动。")
    }

    private func toggle(_ id: String) {
        if chosen.contains(id) { chosen.remove(id) } else { chosen.insert(id) }
    }

    var body: some View {
        let tint = accent.tint(in: colorScheme)
        VStack(alignment: .leading, spacing: 0) {
            VStack(alignment: .leading, spacing: 6) {
                Text(words("Check Book", "检查全书"))
                    .font(.title3.weight(.semibold))
                    .accessibilityAddTraits(.isHeader)
                Text(summary)
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                if report.filesInUse > 0 {
                    Label(report.filesInUse == 1 ? words("1 file with unsaved changes isn’t included. Save it and check again.",
                                                         "1 个文件有未保存的修改，未包含在内。保存后再检查即可。")
                          : words("\(report.filesInUse) files with unsaved changes aren’t included. Save them and check again.",
                                  "\(report.filesInUse) 个文件有未保存的修改，未包含在内。保存后再检查即可。"),
                          systemImage: "exclamationmark.circle")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
            .padding(20)
            Divider()
            if report.isEmpty {
                Image(systemName: "checkmark.seal")
                    .font(.system(size: ReaderLook.size32))
                    .foregroundStyle(tint)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .accessibilityHidden(true)
            } else {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 22) {
                        if !report.spellings.isEmpty { spellings(tint: tint) }
                        if !report.namedEarly.isEmpty { namedEarly(tint: tint) }
                        if !report.unusedTerms.isEmpty { unusedTerms }
                    }
                    .padding(.horizontal, 20)
                    .padding(.vertical, 16)
                }
            }
            Divider()
            footer
        }
        .frame(minWidth: 560, idealWidth: 640, minHeight: 360, idealHeight: 560)
        .onExitCommand(perform: cancel)
        .tint(tint)
    }

    // MARK: - Sections

    private func sectionHeader(_ title: String, count: Int, detail: String) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 6) {
                Text(title).font(.headline)
                Text("\(count)").font(.callout.monospacedDigit()).foregroundStyle(.tertiary)
            }
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(.isHeader)
            Text(detail).font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
        }
        .padding(.bottom, 4)
    }

    private func spellings(tint: Color) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            sectionHeader(words("Spelled More Than One Way", "写法不一致"), count: report.spellings.count,
                          detail: words("Most of the book writes these one way. Fixing uses that way everywhere.",
                                        "全书大多数地方用的是同一种写法，修改后统一为这种写法。"))
            ForEach(report.spellings) { spelling in
                let id = "s:" + spelling.id
                let open = expanded.contains(spelling.id)
                VStack(alignment: .leading, spacing: 4) {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        checkbox(id, label: words("Write \(spelling.preferred) everywhere", "统一写作 \(spelling.preferred)"))
                        VStack(alignment: .leading, spacing: 2) {
                            Text(verbatim: spelling.variants.map(\.text).joined(separator: ", "))
                                .strikethrough(chosen.contains(id), color: .secondary)
                                .foregroundColor(.secondary)
                            + Text(verbatim: "  →  ")
                                .foregroundColor(Color(nsColor: .tertiaryLabelColor))
                            + Text(verbatim: spelling.preferred)
                                .fontWeight(.semibold)
                            Text(words("\(spelling.occurrences.count) to change · written \(spelling.preferred) \(spelling.preferredCount) times",
                                       "需修改 \(spelling.occurrences.count) 处 · \(spelling.preferred) 出现 \(spelling.preferredCount) 次"))
                                .font(.caption)
                                .foregroundStyle(.secondary)
                        }
                        Spacer()
                        Button(open ? words("Hide", "收起") : words("Show Where", "查看位置")) {
                            if open { expanded.remove(spelling.id) } else { expanded.insert(spelling.id) }
                        }
                        .buttonStyle(.link)
                        .font(.caption)
                        .accessibilityLabel(open ? words("Hide where \(spelling.preferred) is written otherwise", "收起 \(spelling.preferred) 的其他写法位置")
                                            : words("Show where \(spelling.preferred) is written otherwise", "查看 \(spelling.preferred) 的其他写法位置"))
                    }
                    .contentShape(Rectangle())
                    .onTapGesture { toggle(id) }
                    if open {
                        VStack(alignment: .leading, spacing: 4) {
                            ForEach(spelling.occurrences.prefix(BookCheck.listedLimit)) { occurrence in
                                VStack(alignment: .leading, spacing: 1) {
                                    Text(highlighted(occurrence.excerpt, occurrence.excerptRange, tint: tint)).font(.caption)
                                        .fixedSize(horizontal: false, vertical: true)
                                    Text(occurrence.chapterTitle).font(.caption2).foregroundStyle(.tertiary)
                                }
                            }
                            if spelling.occurrences.count > BookCheck.listedLimit {
                                let more = spelling.occurrences.count - BookCheck.listedLimit
                                Text(words("and \(more) more, fixed the same way", "另有 \(more) 处，同样修改"))
                                    .font(.caption2)
                                    .foregroundStyle(.tertiary)
                            }
                        }
                        .padding(.leading, 28)
                        .transition(.opacity)
                    }
                }
                .padding(.vertical, 6)
                .padding(.horizontal, 8)
                .background(.primary.opacity(chosen.contains(id) ? 0.04 : 0.015), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                .animation(ReaderLook.quick, value: open)
            }
        }
    }

    private func namedEarly(tint: Color) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            sectionHeader(words("Named Before It’s Explained", "讲到之前就提及"), count: report.namedEarly.count,
                          detail: words("Readers meet these names before the chapter that explains them. A link lets them look ahead.",
                                        "读者在相应章节之前就会遇到这些名称，加上链接便于他们提前查看。"))
            ForEach(report.namedEarly) { link in
                let id = "n:" + link.id
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    checkbox(id, label: words("Link “\(link.text)” to \(link.target.place)", "把「\(link.text)」链接到 \(link.target.place)"))
                    VStack(alignment: .leading, spacing: 3) {
                        Text(highlighted(link.excerpt, link.excerptRange, tint: tint))
                            .font(.callout)
                            .fixedSize(horizontal: false, vertical: true)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        Text(words("\(link.chapterTitle) names it; explained in \(link.target.place)",
                                   "「\(link.chapterTitle)」提到，在「\(link.target.place)」中讲解"))
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .lineLimit(2)
                    }
                }
                .contentShape(Rectangle())
                .onTapGesture { toggle(id) }
                .padding(.vertical, 6)
                .padding(.horizontal, 8)
                .background(.primary.opacity(chosen.contains(id) ? 0.04 : 0.015), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
            }
        }
    }

    private var unusedTerms: some View {
        VStack(alignment: .leading, spacing: 6) {
            sectionHeader(words("Glossary Terms No Chapter Uses", "正文未用到的术语"), count: report.unusedTerms.count,
                          detail: words("The glossary defines these, but no chapter uses them. Use them in the text, or take them out of the glossary.",
                                        "术语表定义了这些词，但正文没有用到。可以在正文中使用，或从术语表中删去。"))
            ForEach(report.unusedTerms) { term in
                HStack {
                    Text(term.term).font(.callout)
                    Spacer()
                    Button(words("Show in Glossary", "在术语表中查看")) { openTerm(term, chosen) }
                        .buttonStyle(.link)
                        .font(.caption)
                }
                .padding(.vertical, 6)
                .padding(.horizontal, 8)
                .background(.primary.opacity(0.03), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
            }
        }
    }

    private var footer: some View {
        let count = edits.count
        return HStack(spacing: 10) {
            if !allFixes.isEmpty {
                Button(chosen == allFixes ? words("Select None", "全不选") : words("Select All", "全选")) {
                    chosen = chosen == allFixes ? [] : allFixes
                }
                .buttonStyle(.link)
            }
            Spacer()
            if allFixes.isEmpty {
                Button(words("Done", "完成"), action: cancel)
                    .keyboardShortcut(.defaultAction)
            } else {
                Text(words("You can undo this right after.", "修改后可立即撤销。"))
                    .font(.caption)
                    .foregroundStyle(.tertiary)
                Button(words("Cancel", "取消"), action: cancel)
                    .keyboardShortcut(.cancelAction)
                Button(count == 1 ? words("Make 1 Change", "修改 1 处") : words("Make \(count) Changes", "修改 \(count) 处")) {
                    fix(edits)
                }
                .keyboardShortcut(.defaultAction)
                .disabled(count == 0)
            }
        }
        .padding(.horizontal, 20)
        .padding(.vertical, 14)
    }

    // MARK: - Pieces

    private func checkbox(_ id: String, label: String) -> some View {
        Toggle(isOn: Binding(get: { chosen.contains(id) },
                             set: { if $0 { chosen.insert(id) } else { chosen.remove(id) } })) { EmptyView() }
            .toggleStyle(.checkbox)
            .labelsHidden()
            .accessibilityLabel(label)
    }

    private func highlighted(_ excerpt: String, _ range: NSRange, tint: Color) -> AttributedString {
        let text = excerpt as NSString
        guard NSMaxRange(range) <= text.length else { return AttributedString(excerpt) }
        var before = AttributedString(text.substring(to: range.location))
        var name = AttributedString(text.substring(with: range))
        var after = AttributedString(text.substring(from: NSMaxRange(range)))
        before.foregroundColor = .secondary
        after.foregroundColor = .secondary
        name.foregroundColor = tint
        name.underlineStyle = .single
        return before + name + after
    }
}
