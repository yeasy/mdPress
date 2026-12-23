import SwiftUI

/// Where the book's SUMMARY.md and the posts on disk disagree (a new post,
/// a renamed one, one deleted), offered at the foot of the Contents sidebar
/// with the exact lines a sync would write.
struct OutlineSyncNotice {
    let plan: OutlineSyncPlan
    let apply: () -> Void
    let ignore: () -> Void
}

struct OutlineSyncNoticeView: View {
    let notice: OutlineSyncNotice
    @State private var showsReview = false

    private var plan: OutlineSyncPlan { notice.plan }
    private var count: Int { plan.additions.count + plan.renames.count + plan.removals.count }

    private var headline: String {
        if plan.renames.isEmpty, plan.removals.isEmpty {
            return count == 1
                ? words("1 new post isn’t in the contents", "1 篇新文稿未加入目录")
                : words("\(count) new posts aren’t in the contents", "\(count) 篇新文稿未加入目录")
        }
        return count == 1
            ? words("The contents are out of step with 1 file", "目录有 1 处与文件不一致")
            : words("The contents are out of step with \(count) files", "目录有 \(count) 处与文件不一致")
    }

    var body: some View {
        Button { showsReview = true } label: {
            HStack(spacing: 7) {
                Image(systemName: "text.badge.plus")
                    .font(.system(size: ReaderLook.size12))
                    .foregroundStyle(Color.accentColor)
                Text(headline)
                    .font(.callout)
                    .lineLimit(2)
                    .multilineTextAlignment(.leading)
                Spacer(minLength: 4)
                Text(words("Sync…", "同步…"))
                    .font(.callout.weight(.medium))
                    .foregroundStyle(Color.accentColor)
            }
            .padding(.horizontal, 15)
            .padding(.vertical, 8)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(words("Review the changes to \(notice.plan.source)", "查看对 \(notice.plan.source) 的改动"))
        .overlay(alignment: .top) { Divider() }
        .popover(isPresented: $showsReview, arrowEdge: .trailing) { review }
    }

    private var review: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(words("Sync \(notice.plan.source)", "同步 \(notice.plan.source)"))
                .font(.headline)
            Text(words("New posts are written like the entries beside them. Nothing changes until you confirm.",
                       "新文稿按相邻条目的写法插入；确认前不会改动文件。"))
                .font(.callout)
                .foregroundStyle(.secondary)
            ScrollView {
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(plan.additions, id: \.file) { addition in
                        line(.add, number: addition.line, text: addition.text, detail: addition.file)
                    }
                    ForEach(plan.renames, id: \.file) { rename in
                        line(.rename, number: rename.line, text: rename.after, detail: rename.before)
                    }
                    ForEach(plan.removals, id: \.file) { removal in
                        line(.remove, number: removal.line, text: removal.text, detail: removal.file)
                    }
                    ForEach(plan.changes, id: \.line) { change in
                        line(.rename, number: change.line, text: change.after, detail: change.before)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(maxHeight: 260)
            HStack {
                Button(words("Ignore", "忽略")) {
                    showsReview = false
                    notice.ignore()
                }
                .help(words("Stop suggesting these changes", "不再提示这些改动"))
                Spacer()
                Button(words("Cancel", "取消")) { showsReview = false }
                    .keyboardShortcut(.cancelAction)
                Button(plan.renames.isEmpty && plan.removals.isEmpty ? words("Add to Contents", "加入目录")
                                                                     : words("Update Contents", "更新目录")) {
                    showsReview = false
                    notice.apply()
                }
                .keyboardShortcut(.defaultAction)
            }
        }
        .padding(16)
        .frame(width: 420)
    }

    private enum Mark { case add, rename, remove }

    private func line(_ mark: Mark, number: Int, text: String, detail: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text(mark == .add ? "+" : mark == .remove ? "−" : "~")
                    .font(.system(.callout, design: .monospaced).weight(.semibold))
                    .foregroundStyle(mark == .add ? Color.green : mark == .remove ? Color.red : Color.orange)
                Text(readable(text))
                    .font(.system(.callout, design: .monospaced))
                    .strikethrough(mark == .remove)
                    .lineLimit(2)
                    .truncationMode(.middle)
                    .textSelection(.enabled)
            }
            Group {
                switch mark {
                case .add: Text(words("Line \(number) · \(detail)", "第 \(number) 行 · \(detail)"))
                case .rename: Text(words("Line \(number), was \(readable(detail))", "第 \(number) 行，原为 \(readable(detail))"))
                case .remove: Text(words("Was line \(number) · the file is gone", "原第 \(number) 行 · 文件已不存在"))
                }
            }
            .font(.caption)
            .foregroundStyle(.secondary)
            .lineLimit(1)
            .truncationMode(.middle)
            .padding(.leading, 16)
        }
    }

    /// Shows a percent-encoded link the way it reads.
    private func readable(_ text: String) -> String {
        text.removingPercentEncoding ?? text
    }
}
