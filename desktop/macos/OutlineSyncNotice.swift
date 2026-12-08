import SwiftUI

/// New posts on disk that the book's SUMMARY.md does not list yet, offered
/// at the foot of the Contents sidebar with the lines a sync would write.
struct OutlineSyncNotice {
    let plan: OutlineSyncPlan
    let apply: () -> Void
    let ignore: () -> Void
}

struct OutlineSyncNoticeView: View {
    let notice: OutlineSyncNotice
    @State private var showsReview = false

    private var count: Int { notice.plan.additions.count }

    var body: some View {
        Button { showsReview = true } label: {
            HStack(spacing: 7) {
                Image(systemName: "text.badge.plus")
                    .font(.system(size: 12))
                    .foregroundStyle(Color.accentColor)
                Text(count == 1
                     ? words("1 new post isn’t in the contents", "1 篇新文稿未加入目录")
                     : words("\(count) new posts aren’t in the contents", "\(count) 篇新文稿未加入目录"))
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
        .help(words("Review the lines to add to \(notice.plan.source)", "查看将写入 \(notice.plan.source) 的内容"))
        .overlay(alignment: .top) { Divider() }
        .popover(isPresented: $showsReview, arrowEdge: .trailing) { review }
    }

    private var review: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(words("Add to \(notice.plan.source)", "加入 \(notice.plan.source)"))
                .font(.headline)
            Text(words("Each post is written like the entries beside it.", "按相邻条目的写法插入，位置跟随原有顺序。"))
                .font(.callout)
                .foregroundStyle(.secondary)
            ScrollView {
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(notice.plan.additions, id: \.file) { addition in
                        line(number: addition.line, text: addition.text, mark: "+", detail: addition.file)
                    }
                    ForEach(notice.plan.changes, id: \.line) { change in
                        line(number: change.line, text: change.after, mark: "~", detail: change.before)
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
                .help(words("Stop suggesting these files", "不再提示这些文件"))
                Spacer()
                Button(words("Cancel", "取消")) { showsReview = false }
                    .keyboardShortcut(.cancelAction)
                Button(words("Add to Contents", "加入目录")) {
                    showsReview = false
                    notice.apply()
                }
                .keyboardShortcut(.defaultAction)
            }
        }
        .padding(16)
        .frame(width: 420)
    }

    private func line(number: Int, text: String, mark: String, detail: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text(mark)
                    .font(.system(.callout, design: .monospaced).weight(.semibold))
                    .foregroundStyle(mark == "+" ? Color.green : Color.orange)
                Text(readable(text))
                    .font(.system(.callout, design: .monospaced))
                    .lineLimit(2)
                    .truncationMode(.middle)
                    .textSelection(.enabled)
            }
            Text(mark == "+" ? words("Line \(number) · \(detail)", "第 \(number) 行 · \(detail)")
                             : words("Line \(number), was \(detail)", "第 \(number) 行，原为 \(detail)"))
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
