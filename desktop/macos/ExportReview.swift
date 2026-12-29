import Foundation
import SwiftUI

/// The same choices go to both the read-only plan and the final build.
struct ExportChoices: Hashable {
    enum Byline { case project, custom, anonymous }
    enum Attachments: String { case automatic, references, include }

    var byline: Byline = .project
    var name = ""
    var attachments: Attachments = .automatic
    var chapters: [String] = []
    var rootLanguage = false

    var author: String? {
        switch byline {
        case .project: return nil
        case .anonymous: return ""
        case .custom:
            let value = name.trimmingCharacters(in: .whitespacesAndNewlines)
            return value.isEmpty ? nil : value
        }
    }

    var arguments: [String] {
        var flags = chapters.map { "--chapter=" + $0 }
        if rootLanguage { flags.append("--language=.") }
        if let author { flags.append("--author=" + author) }
        if attachments != .automatic { flags.append("--attachments=" + attachments.rawValue) }
        return flags
    }
}

/// Options are editable even when the last inventory is still being checked.
struct ExportOptions: Hashable {
    enum Issue { case format, chapters, byline }

    var scope: DesktopExportScope = .book
    var formats: Set<BookFormat> = [.html]
    var choices = ExportChoices()

    var issue: Issue? {
        if formats.isEmpty { return .format }
        if scope == .selection && choices.chapters.isEmpty { return .chapters }
        if choices.byline == .custom && choices.author == nil { return .byline }
        return nil
    }

    var canAttachOriginals: Bool { formats.contains { $0 != .pdf } }

    mutating func resetAttachmentConsent() {
        if choices.attachments == .include { choices.attachments = .references }
    }
}

struct ExportPlan: Decodable {
    enum InventoryState { case updating, failed, current }

    struct Chapter: Decodable {
        let file, title, digest: String
        let depth: Int
    }
    struct Attachment: Decodable {
        let file, digest: String
        let size: Int64
        let included: Bool
    }

    let title, author, authorSource, digest: String
    let chapters: [Chapter]
    let attachments: [Attachment]
    let unlisted: [String]
    let issues: [PublishReport.Issue]
    let pdfNeedsBrowser: Bool

    var hasAttachmentError: Bool {
        issues.contains { $0.severity == "error" && ($0.kind == "attachment" || $0.kind == "unpackaged-site-attachment") }
    }

    /// Some errors prevent the engine from building even an unverified draft.
    var draftBlocker: String? {
        if chapters.isEmpty || issues.contains(where: { $0.severity == "error" && $0.kind == "missing-chapter" }) {
            return words("Restore missing chapters or correct the outline, then check again.",
                         "请补齐缺失的章节或修正目录，然后重新检查。")
        }
        if issues.contains(where: { $0.severity == "error" && $0.kind == "site-source-conflict" }) {
            return words("Remove the navigation link or use separate files for the page and the source.",
                         "请移除该导航链接，或将导航页与来源文件分开。")
        }
        if hasAttachmentError {
            return words("Fix the attachment links or choose References Only, then check again.",
                         "请修复附件链接，或选择「仅列出处」，然后重新检查。")
        }
        return nil
    }

    /// An empty byline and deliberate exclusions are explained in the inventory.
    var preflight: ExportPreflight {
        ExportPreflight(issues: issues.filter {
            $0.severity == "error" || ($0.kind != "missing-author" && $0.kind != "unlisted-chapter")
        }, pdfNeedsBrowser: pdfNeedsBrowser)
    }

    var authorLabel: String {
        switch authorSource {
        case "example": words("Replace before publishing", "发布前建议修改")
        case "git": words("From Git", "来自 Git")
        case "readme": words("From README", "来自 README")
        case "config": words("Book settings", "书稿设置")
        case "override": words("Export settings", "导出设置")
        default: words("No byline", "未设置")
        }
    }

    var included: [Attachment] { attachments.filter(\.included) }

    var attachmentNotice: String {
        let files = included
        if files.count == 1, let file = files.first {
            return words("\(file.file) · Readers receive the entire file, even for a one-page citation.",
                         "\(file.file) · 即使只引用一页，读者也会收到完整原件。")
        }
        return words("Readers will receive \(files.count) complete files, even for links to a single page.",
                     "读者会收到 \(files.count) 份完整原件，包括只链接到某一页的文件。")
    }

    /// Keep only fingerprints and relative names, never manuscript or attachment data.
    struct Record: Codable, Equatable {
        struct Item: Codable, Equatable {
            let name, digest: String
        }
        let byline: String
        let chapters, attachments: [Item]

        init(_ plan: ExportPlan) {
            byline = BookLinkSuggestions.digest(plan.author)
            chapters = plan.chapters.map { Item(name: $0.file, digest: $0.digest + BookLinkSuggestions.digest($0.title + "\n" + String($0.depth))) }
            attachments = plan.included.map { Item(name: $0.file, digest: $0.digest) }
        }

        func changes(since old: Self) -> [String] {
            var changes: [String] = []
            if byline != old.byline { changes.append(words("Byline changed", "署名有变")) }
            func compare(_ before: [Item], _ after: [Item], label: String, ordered: Bool) {
                let prior = Dictionary(grouping: before, by: \.name)
                let next = Dictionary(grouping: after, by: \.name)
                if ordered, before.map(\.name).filter({ next[$0] != nil }) != after.map(\.name).filter({ prior[$0] != nil }) {
                    changes.append(words("Chapter order changed", "章节顺序有变"))
                }
                for name in next.keys.sorted() where prior[name] != next[name] {
                    let action = prior[name] == nil ? words("Added", "新增") : words("Changed", "修改")
                    changes.append("\(action) \(label) · \(name)")
                }
                for name in prior.keys.sorted() where next[name] == nil {
                    changes.append(words("Removed \(label) · \(name)", "移除\(label) · \(name)"))
                }
            }
            compare(old.chapters, chapters, label: words("chapter", "章节"), ordered: true)
            compare(old.attachments, attachments, label: words("attachment", "附件"), ordered: false)
            return changes
        }
    }
}

struct ExportOptionsHeader: View {
    @Binding var options: ExportOptions
    let title: String
    let bookTitle: String?
    let canSelectChapters: Bool
    let manuscript: String?
    let candidates: [String]
    @State private var choosingChapters = false

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(title.isEmpty ? words("Export", "导出") : words("Export · \(title)", "导出《\(title)》"))
                .font(.title2.weight(.semibold)).lineLimit(1).truncationMode(.middle)
                .accessibilityAddTraits(.isHeader).help(title)
            Picker(words("Include", "导出范围"), selection: $options.scope) {
                if let bookTitle { Text(bookTitle).tag(DesktopExportScope.book) }
                if canSelectChapters { Text(DesktopExportScope.selection.title).tag(DesktopExportScope.selection) }
                if manuscript != nil { Text(DesktopExportScope.manuscript.title).tag(DesktopExportScope.manuscript) }
            }.pickerStyle(.segmented)
            .onChange(of: options.scope) { _ in options.resetAttachmentConsent() }
            .onChange(of: options.formats) { _ in options.resetAttachmentConsent() }
            .onChange(of: options.choices.chapters) { _ in options.resetAttachmentConsent() }
            if options.scope == .manuscript, let file = manuscript {
                Text(words("Current manuscript only · \(file)", "仅导出当前文稿 · \(file)"))
                    .font(.callout).lineLimit(1).truncationMode(.middle).help(file)
            } else if options.scope == .selection {
                HStack {
                    Button(words("Choose Files…", "选择文件…")) { choosingChapters = true }
                        .disabled(candidates.isEmpty)
                        .sheet(isPresented: $choosingChapters) {
                            ExportChapterPicker(candidates: candidates, selection: $options.choices.chapters)
                        }
                    if options.issue == .chapters {
                        Text(words("Choose at least one file to start.", "请至少选择一篇文稿。"))
                    } else if !options.choices.chapters.isEmpty {
                        Button(words("Start Over", "重新选稿")) { options.choices.chapters = [] }
                    }
                }
            }
            HStack(spacing: 18) {
                ForEach(BookFormat.allCases) { format in
                    Toggle(format.displayName, isOn: Binding(
                        get: { options.formats.contains(format) },
                        set: { selected in
                            if selected { options.formats.insert(format) }
                            else { options.formats.remove(format) }
                        }))
                        .toggleStyle(.checkbox)
                        .help(format.explanation)
                }
            }
            if options.issue == .format {
                Text(words("Choose at least one format.", "请至少选择一种格式。")).font(.callout)
            } else if options.formats.count == 1, let format = options.formats.first {
                Text(format.explanation).font(.callout).foregroundStyle(.secondary)
            }
        }
    }
}

struct ExportReview: View {
    let plan: ExportPlan
    let inventoryState: ExportPlan.InventoryState
    let changes: [String]?
    @Binding var options: ExportOptions
    @Binding var rememberByline: Bool
    let organize: (() -> Void)?

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            switch inventoryState {
            case .updating:
                Label(words("Updating the export list…", "正在更新导出清单…"), systemImage: "arrow.triangle.2.circlepath")
            case .failed:
                Label(words("Check again to refresh the list.", "请重新检查以更新清单。"), systemImage: "exclamationmark.circle")
            case .current:
                chapterList
            }
            HStack {
                Picker(words("Byline", "署名"), selection: $options.choices.byline) {
                    Text(words("From book", "沿用书稿")).tag(ExportChoices.Byline.project)
                    Text(words("Custom", "自定义")).tag(ExportChoices.Byline.custom)
                    Text(words("Anonymous", "匿名")).tag(ExportChoices.Byline.anonymous)
                }.fixedSize()
                if options.choices.byline == .custom {
                    TextField(words("Author name", "作者姓名"), text: $options.choices.name)
                } else if options.choices.byline == .project, inventoryState == .current {
                    Text(plan.author.isEmpty ? words("Anonymous", "匿名") : plan.author)
                        .lineLimit(2).help(plan.author).textSelection(.enabled)
                    Text(plan.authorLabel).foregroundStyle(.secondary).font(.callout)
                }
            }
            if options.issue == .byline {
                Label(words("Enter an author name or choose Anonymous.", "请填写作者姓名，或选择「匿名」。"),
                      systemImage: "exclamationmark.circle")
            }
            if options.choices.byline != .project {
                Toggle(words("Remember this byline for this project on this Mac", "在本机记住此项目的署名设置"), isOn: $rememberByline)
                    .font(.callout)
            }
            if let changes, inventoryState == .current, options.issue == nil {
                if changes.isEmpty {
                    Text(words("Same chapters, byline and attachments as the last export.", "章节、署名和附件与上次导出一致。"))
                        .foregroundStyle(.secondary)
                } else {
                    DisclosureGroup(words("Changes since last export (\(changes.count))", "较上次导出有 \(changes.count) 处变化")) {
                        rows(changes)
                    }
                }
            }
            if !plan.attachments.isEmpty || plan.hasAttachmentError || options.choices.attachments != .automatic {
                Divider()
                linkedFiles
            }
        }
        .font(.callout)
    }

    private var chapterList: some View {
        DisclosureGroup(words("\(plan.chapters.count) included · \(plan.unlisted.count) excluded",
                              "收录 \(plan.chapters.count) 篇 · 未收录 \(plan.unlisted.count) 篇")) {
            rows(plan.chapters.map { $0.title.isEmpty ? $0.file : "\($0.title)  ·  \($0.file)" })
            if !plan.unlisted.isEmpty {
                HStack {
                    Text(words("Not included this time", "本次不收录")).font(.headline)
                    Spacer()
                    if let organize {
                        Button(words("Add to Outline…", "加入目录…"), action: organize)
                    }
                }
                rows(plan.unlisted)
            }
        }
    }

    @ViewBuilder private var linkedFiles: some View {
        if options.canAttachOriginals {
            Picker(words("Linked files", "链接文件"), selection: $options.choices.attachments) {
                Text(words("As written", "沿用链接")).tag(ExportChoices.Attachments.automatic)
                Text(words("References only", "仅列出处")).tag(ExportChoices.Attachments.references)
                Text(words("Include originals", "附上原件")).tag(ExportChoices.Attachments.include)
            }.pickerStyle(.segmented)
        }
        if inventoryState == .current { attachmentDetails }
    }

    @ViewBuilder private var attachmentDetails: some View {
        if options.canAttachOriginals {
            if !plan.included.isEmpty {
                Label(plan.attachmentNotice, systemImage: "paperclip")
                    .fontWeight(.medium).fixedSize(horizontal: false, vertical: true)
            } else if !plan.hasAttachmentError {
                Text(words("Only references will appear. No files attached.", "仅列出处，不附原件。")).foregroundStyle(.secondary)
            }
        }
        if options.formats.contains(.pdf) && (!options.canAttachOriginals || !plan.included.isEmpty) {
            Text(words("PDF keeps references only, without attachments.", "PDF 仅列出处，不附原件。"))
                .foregroundStyle(.secondary)
        }
        if !plan.attachments.isEmpty {
            DisclosureGroup(words("Review files (\(plan.attachments.count))", "查看文件清单（\(plan.attachments.count)）")) {
                rows(plan.attachments.map { file in
                    let state = file.included ? words("Attached", "附上原件") : words("Reference", "仅列出处")
                    let size = ByteCountFormatter.string(fromByteCount: file.size, countStyle: .file)
                    return "\(state) · \(file.file) · \(size)"
                })
            }
        }
    }

    private func rows(_ items: [String]) -> some View {
        LazyVStack(alignment: .leading, spacing: 6) {
            ForEach(Array(items.enumerated()), id: \.offset) { _, text in
                Text(verbatim: text).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
            }
        }.padding(.vertical, 6)
    }
}

/// File order is the order in the book. No new files are added without selection.
struct ExportChapterPicker: View {
    let candidates: [String]
    @Binding var selection: [String]
    @State private var selected: [String] = []
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading) {
            Text(words("Choose chapters in reading order", "按阅读顺序选择章节")).font(.headline)
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 8) {
                    ForEach(candidates, id: \.self) { path in
                        HStack {
                            Toggle(path, isOn: Binding(get: { selected.contains(path) }, set: { include in
                                if include { selected.append(path) } else { selected.removeAll { $0 == path } }
                            }))
                            Spacer()
                            if let index = selected.firstIndex(of: path) {
                                Text("\(index + 1)").monospacedDigit().foregroundStyle(.secondary)
                            }
                        }
                    }
                }
            }.frame(height: 270)
            HStack {
                Button(words("Clear", "清空")) { selected.removeAll() }
                Spacer()
                Button(words("Cancel", "取消")) { dismiss() }.keyboardShortcut(.cancelAction)
                Button(words("Include \(selected.count)", "收录 \(selected.count) 篇")) {
                    selection = selected
                    dismiss()
                }.keyboardShortcut(.defaultAction).disabled(selected.isEmpty)
            }
        }
        .onAppear { selected = selection.filter(candidates.contains) }
        .padding(18).frame(width: 420)
    }
}
