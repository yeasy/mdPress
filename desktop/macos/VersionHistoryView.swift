import AppKit
import SwiftUI

extension LocalHistory {
    /// Keeps text that is about to be thrown away. If it can't be kept, asks
    /// whether to go on; false means the writer chose to stop.
    @MainActor
    static func keepBeforeLosing(_ text: String, of file: URL, origin: Origin) -> Bool {
        guard let shared else { return true }
        do {
            try shared.keep(Data(text.utf8), of: file, origin: origin)
            return true
        } catch {
            shared.onFailure?(error)
            let alert = NSAlert()
            alert.messageText = words("Continue without keeping this version?", "不保留此版本，仍然继续？")
            alert.informativeText = words("mdPress couldn’t add it to the version history, so it can’t be restored later. Check the free space on your disk.",
                                          "无法将它存入历史版本，之后将不能恢复。请检查磁盘剩余空间。")
            alert.addButton(withTitle: words("Cancel", "取消")).keyEquivalent = "\u{1b}"
            alert.addButton(withTitle: words("Continue", "继续")).hasDestructiveAction = true
            return alert.runModal() == .alertSecondButtonReturn
        }
    }
}

extension LocalHistory.Origin {
    var title: String {
        switch self {
        case .external: words("Before a change by another app", "其他应用修改前")
        case .saved: words("Before editing in mdPress", "在 mdPress 中编辑前")
        case .overwritten: words("Replaced by your draft", "被你的草稿覆盖")
        case .discarded: words("Discarded draft", "放弃的草稿")
        case .restored: words("Before restoring a version", "恢复旧版本前")
        }
    }
}

/// The lines that differ between two texts, with a few unchanged ones around them.
enum VersionDiff {
    struct Row: Identifiable, Equatable, Sendable {
        enum Kind: Sendable { case same, removed, added, gap }
        let id: Int
        let kind: Kind
        let text: String
    }

    private static let context = 3
    /// Comparing lines takes time and memory with the square of what differs.
    private static let lineLimit = 2000

    /// Nil when too much differs to compare line by line.
    static func rows(from before: String, to after: String) -> [Row]? {
        let old = lines(before), new = lines(after)
        var start = 0
        while start < min(old.count, new.count), old[start] == new[start] { start += 1 }
        var end = 0
        while end < min(old.count, new.count) - start, old[old.count - 1 - end] == new[new.count - 1 - end] { end += 1 }
        let oldMiddle = Array(old[start..<(old.count - end)]), newMiddle = Array(new[start..<(new.count - end)])
        guard oldMiddle.count <= lineLimit, newMiddle.count <= lineLimit else { return nil }
        guard !oldMiddle.isEmpty || !newMiddle.isEmpty else { return [] }

        var removed = Set<Int>(), added = Set<Int>()
        for change in newMiddle.difference(from: oldMiddle) {
            switch change {
            case .remove(let offset, _, _): removed.insert(offset)
            case .insert(let offset, _, _): added.insert(offset)
            }
        }
        var all: [(Row.Kind, String)] = old[max(0, start - context)..<start].map { (.same, $0) }
        var i = 0, j = 0
        while i < oldMiddle.count || j < newMiddle.count {
            if removed.contains(i) { all.append((.removed, oldMiddle[i])); i += 1 }
            else if added.contains(j) { all.append((.added, newMiddle[j])); j += 1 }
            else { all.append((.same, oldMiddle[i])); i += 1; j += 1 }
        }
        all += old[(old.count - end)..<min(old.count, old.count - end + context)].map { (.same, $0) }

        // Lines far from any change are folded into one gap.
        var near = [Bool](repeating: false, count: all.count)
        for (index, row) in all.enumerated() where row.0 != .same {
            for neighbor in max(0, index - context)...min(all.count - 1, index + context) { near[neighbor] = true }
        }
        var rows: [Row] = []
        for (index, row) in all.enumerated() {
            if near[index] { rows.append(Row(id: index, kind: row.0, text: row.1)) }
            else if rows.last?.kind != .gap { rows.append(Row(id: index, kind: .gap, text: "⋯")) }
        }
        return rows
    }

    private static func lines(_ text: String) -> [String] {
        text.replacingOccurrences(of: "\r\n", with: "\n").components(separatedBy: "\n")
    }
}

/// The earlier versions of one Markdown file, compared with what it holds now.
struct VersionHistoryView: View {
    struct Request: Identifiable {
        let id = UUID()
        let file: String
        let url: URL
        let current: String
    }

    private enum Mode: Hashable { case changes, text }
    private struct Shown {
        let version: LocalHistory.Version
        let text: String?
        let rows: [VersionDiff.Row]?
    }

    let request: Request
    let history: LocalHistory
    /// Returns false if the file could not be written.
    let restore: (String) async -> Bool
    let close: () -> Void

    @AppStorage(LocalHistory.preference) private var isEnabled = true
    @State private var versions: [LocalHistory.Version]?
    @State private var selection: LocalHistory.Version.ID?
    @State private var shown: Shown?
    @State private var mode: Mode = .changes
    @State private var isRestoring = false
    @State private var issue: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(words("Version History of \(request.file)", "\(request.file) 的历史版本"))
                .font(.headline).lineLimit(1).truncationMode(.middle).accessibilityAddTraits(.isHeader)
            if let versions, versions.isEmpty {
                empty
            } else {
                HStack(spacing: 0) {
                    list.frame(width: 230)
                    Divider()
                    detail.frame(maxWidth: .infinity, maxHeight: .infinity)
                }
                .overlay { RoundedRectangle(cornerRadius: ReaderLook.cornerMedium).stroke(.separator) }
                .clipShape(RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
            }
            if let issue { Label(issue, systemImage: "exclamationmark.circle").font(.callout) }
            HStack {
                Text(isEnabled ? words("Versions stay on this Mac for 30 days.", "历史版本只存放在这台 Mac 上，保留 30 天。")
                     : words("Version history is off in Settings.", "历史版本已在设置中关闭。"))
                    .font(.callout).foregroundStyle(.secondary)
                Spacer()
                Button(words("Copy Text", "复制全文")) {
                    guard let text = shown?.text else { return }
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(text, forType: .string)
                }
                .disabled(shown?.text == nil)
                Button(words("Restore This Version", "恢复此版本")) { restoreShown() }
                    .disabled(shown?.text == nil || shown?.text == request.current || isRestoring)
                Button(words("Done", "完成"), action: close).keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 820, height: 540)
        .task {
            let history = history, url = request.url
            let found = await Task.detached { history.versions(of: url) }.value
            versions = found
            selection = found.first?.id
        }
        .task(id: selection) { await show(selection) }
        .onExitCommand(perform: close)
    }

    private var empty: some View {
        VStack(spacing: 8) {
            Image(systemName: "clock.arrow.circlepath").font(.largeTitle).foregroundStyle(.secondary)
            Text(words("No earlier versions yet", "还没有历史版本")).font(.title3)
            Text(words("While its folder is open in mdPress, the text of this file is kept here before an edit or another app changes it.",
                       "在 mdPress 中打开所在文件夹后，此文件每次被编辑或被其他应用修改前的内容都会留在这里。"))
                .foregroundStyle(.secondary).multilineTextAlignment(.center).frame(maxWidth: 380)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var list: some View {
        List(versions ?? [], selection: $selection) { version in
            VStack(alignment: .leading, spacing: 2) {
                Text(version.date.formatted(date: .abbreviated, time: .shortened))
                Text(version.origin.title).font(.caption).foregroundStyle(.secondary)
            }
            .padding(.vertical, 2)
            .accessibilityElement(children: .combine)
        }
        .accessibilityLabel(words("Versions", "版本列表"))
    }

    @ViewBuilder
    private var detail: some View {
        if let shown, shown.version.id == selection {
            VStack(alignment: .leading, spacing: 0) {
                HStack {
                    if mode == .changes, shown.rows?.isEmpty == false {
                        Text(words("− this version   + now", "− 此版本   + 现在"))
                            .font(.system(.caption, design: .monospaced)).foregroundStyle(.secondary)
                    }
                    Spacer()
                    Picker(words("Show", "显示"), selection: $mode) {
                        Text(words("Changes", "改动")).tag(Mode.changes)
                        Text(words("Full Text", "全文")).tag(Mode.text)
                    }
                    .pickerStyle(.segmented).labelsHidden().fixedSize()
                }
                .padding(8)
                Divider()
                content(shown)
            }
        } else {
            ProgressView().controlSize(.small).frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    @ViewBuilder
    private func content(_ shown: Shown) -> some View {
        if let text = shown.text {
            if mode == .text {
                VersionTextView(text: text)
            } else if let rows = shown.rows {
                if rows.isEmpty {
                    message(words("This version is the same as the file now.", "此版本与现在的内容相同。"))
                } else {
                    ScrollView {
                        LazyVStack(alignment: .leading, spacing: 0) { ForEach(rows, content: line) }
                            .padding(.vertical, 6)
                    }
                    .background(Color(nsColor: .textBackgroundColor))
                }
            } else {
                message(words("Too much changed to compare line by line. Choose Full Text to read this version.",
                              "改动太多，无法逐行比较。可切换到“全文”查看此版本。"))
            }
        } else {
            message(words("This version can’t be read.", "无法读取此版本。"))
        }
    }

    private func message(_ text: String) -> some View {
        Text(text).foregroundStyle(.secondary).multilineTextAlignment(.center)
            .padding(24).frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private func line(_ row: VersionDiff.Row) -> some View {
        let (mark, tint, label): (String, Color, String) = switch row.kind {
        case .removed: ("−", .red, words("Only in this version: ", "仅在此版本中："))
        case .added: ("+", .green, words("Added since: ", "之后新增："))
        case .same: (" ", .clear, "")
        case .gap: (" ", .clear, words("Unchanged lines", "未改动的内容"))
        }
        return HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(verbatim: mark).foregroundStyle(tint)
            Text(verbatim: row.text.isEmpty ? " " : row.text)
                .foregroundStyle(row.kind == .gap ? .secondary : .primary)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .font(.system(.callout, design: .monospaced))
        .padding(.horizontal, 10).padding(.vertical, 1)
        .background(tint.opacity(0.12))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(row.kind == .gap ? label : label + row.text)
    }

    private func show(_ id: LocalHistory.Version.ID?) async {
        issue = nil
        guard let version = versions?.first(where: { $0.id == id }) else { return }
        let history = history, current = request.current
        let result = await Task.detached(priority: .userInitiated) { () -> Shown in
            let text = history.text(of: version)
            return Shown(version: version, text: text, rows: text.flatMap { VersionDiff.rows(from: $0, to: current) })
        }.value
        guard !Task.isCancelled else { return }
        shown = result
    }

    private func restoreShown() {
        guard let text = shown?.text else { return }
        isRestoring = true
        Task {
            if await restore(text) { close() }
            else {
                issue = words("Couldn’t restore this version. Check that the file is writable and version history can keep your draft.",
                              "无法恢复此版本。请确认文件可写，且历史版本已开启并有空间保存草稿。")
            }
            isRestoring = false
        }
    }
}

/// Read-only text that stays quick for a long file.
private struct VersionTextView: NSViewRepresentable {
    let text: String

    func makeNSView(context: Context) -> NSScrollView {
        let scroll = NSTextView.scrollableTextView()
        if let view = scroll.documentView as? NSTextView {
            view.isEditable = false
            view.isRichText = false
            view.font = .monospacedSystemFont(ofSize: NSFont.systemFontSize, weight: .regular)
            view.textContainerInset = NSSize(width: 8, height: 8)
            view.setAccessibilityLabel(words("Text of this version", "此版本全文"))
        }
        return scroll
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        guard let view = scroll.documentView as? NSTextView, view.string != text else { return }
        view.string = text
        view.scrollToBeginningOfDocument(nil)
    }
}

/// Settings for keeping versions, and removing the ones already kept.
struct VersionHistorySettings: View {
    @AppStorage(LocalHistory.preference) private var isEnabled = true
    @State private var confirmsRemoval = false
    @State private var result: String?

    var body: some View {
        Section(words("Version History", "历史版本")) {
            Toggle(words("Keep Earlier Versions of Markdown Files", "保留 Markdown 文件的历史版本"), isOn: $isEnabled)
            Text(words("Keeps a file’s text before you or another app changes it, on this Mac and outside your folders, for 30 days and up to 200 MB. Choose File → Version History… to see them.",
                       "在你或其他应用修改文件前留存原文。只存放在这台 Mac 上，不写入你的文件夹，保留 30 天，最多占用 200 MB。通过「文件」→「历史版本…」查看。"))
                .font(.callout)
                .foregroundStyle(.secondary)
            HStack {
                Button(words("Delete All Versions…", "删除全部历史版本…")) { confirmsRemoval = true }
                if let result { Text(result).font(.callout).foregroundStyle(.secondary) }
            }
            .alert(words("Delete all earlier versions?", "删除全部历史版本？"), isPresented: $confirmsRemoval) {
                Button(words("Cancel", "取消"), role: .cancel) {}
                Button(words("Delete", "删除"), role: .destructive) {
                    do {
                        try LocalHistory.shared?.removeAll()
                        result = words("Deleted.", "已删除。")
                    } catch {
                        result = words("Couldn’t delete every version.", "未能全部删除。")
                    }
                }
            } message: {
                Text(words("Your Markdown files stay as they are. Deleted versions can’t be recovered.",
                           "你的 Markdown 文件不受影响。历史版本删除后无法找回。"))
            }
        }
    }
}
