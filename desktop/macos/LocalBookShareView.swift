import AppKit
import SwiftUI

struct LocalBookShareView: View {
    @ObservedObject var share: LocalBookShare
    let title: String
    let canStart: Bool
    let start: (Int, Int) -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var maxVisitors = 5
    @State private var duration = 7200
    @State private var copied = false

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            VStack(alignment: .leading, spacing: 4) {
                Text(PublishTool.localShare.title)
                    .font(.title2.weight(.semibold))
                    .accessibilityAddTraits(.isHeader)
                Text(share.reading?.title ?? title).foregroundStyle(.secondary)
            }

            switch share.phase {
            case .idle:
                settings
            case .preparing:
                ProgressView(words("Preparing the reading copy…", "正在准备阅读副本…"))
            case .reading(let reading):
                details(reading)
            case .stopping:
                ProgressView(words("Stopping the share…", "正在停止分享…"))
            }

            if let issue = share.issue {
                Label(issue, systemImage: "exclamationmark.circle")
                    .font(.callout)
            }

            Divider()
            HStack {
                switch share.phase {
                case .idle, .stopping:
                    EmptyView()
                case .preparing:
                    Button(words("Cancel Setup", "取消准备"), action: share.stop)
                case .reading:
                    Button(words("Stop Sharing", "停止分享"), action: share.stop)
                }
                Spacer()
                Button(words("Close", "关闭"), action: { dismiss() })
                    .keyboardShortcut(.cancelAction)
                if case .idle = share.phase {
                    Button(words("Start Sharing", "开始分享"), action: { start(maxVisitors, duration) })
                        .keyboardShortcut(.defaultAction)
                        .disabled(!canStart)
                }
            }
        }
        .padding(20)
        .frame(width: 470)
        .onChange(of: share.reading?.url) { _ in copied = false }
    }

    private var settings: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(words("Anyone on the local network with the link can read a copy of the book. The connection is unencrypted, so use a network you trust.",
                       "同一局域网内拿到链接的人都能阅读这本书的副本。阅读连接未加密，请只在你信任的网络中开启分享。"))
                .fixedSize(horizontal: false, vertical: true)
            Stepper(value: $maxVisitors, in: 1...20) {
                Text(words("Visitor limit: \(maxVisitors)", "访客上限：\(maxVisitors) 位"))
            }
            Picker(words("Share for", "分享时长"), selection: $duration) {
                Text(words("30 minutes", "30 分钟")).tag(1800)
                Text(words("1 hour", "1 小时")).tag(3600)
                Text(words("2 hours", "2 小时")).tag(7200)
            }
            .fixedSize()
            if !canStart {
                Text(words("Close this panel and save your book before sharing.", "请先关闭面板并保存书稿，再开始分享。"))
                    .font(.callout)
                    .foregroundStyle(.secondary)
            }
        }
    }

    private func details(_ reading: LocalBookShare.Reading) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text(reading.url.absoluteString)
                    .font(.caption.monospaced())
                    .textSelection(.enabled)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Button(copied ? words("Copied", "已复制") : words("Copy Link", "复制链接")) {
                    let pasteboard = NSPasteboard.general
                    pasteboard.clearContents()
                    copied = pasteboard.setString(reading.url.absoluteString, forType: .string)
                }
            }

            let expiry = reading.expiresAt.formatted(date: .abbreviated, time: .shortened)
            Text(words("Ends \(expiry)", "结束于 \(expiry)"))
                .font(.callout)
                .foregroundStyle(.secondary)

            Text(LocalBookShareBanner.visitorCount(reading))
                .font(.headline)
            if reading.visitors.isEmpty {
                Text(words("No visitors yet", "暂无访客")).foregroundStyle(.secondary)
            } else {
                ScrollView {
                    VStack(spacing: 8) {
                        ForEach(reading.visitors) { visitor in
                            HStack {
                                Text(words("Visitor \(visitor.id)", "访客 \(visitor.id)"))
                                Spacer()
                                let joined = Date(timeIntervalSince1970: visitor.joinedAt)
                                    .formatted(date: .omitted, time: .shortened)
                                Text(words("Joined at \(joined)", "\(joined) 加入")).foregroundStyle(.secondary)
                            }
                        }
                    }
                }
                .frame(height: CGFloat(min(reading.visitors.count, 5)) * 26)
            }
        }
    }
}

struct LocalBookShareBanner: View {
    let reading: LocalBookShare.Reading
    let showsDetails: () -> Void
    let stop: () -> Void

    var body: some View {
        ViewThatFits(in: .horizontal) {
            controls(compact: false).fixedSize(horizontal: true, vertical: false)
            controls(compact: true)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 20)
        .padding(.vertical, 8)
    }

    private func controls(compact: Bool) -> some View {
        HStack {
            if compact {
                Image(systemName: "network")
                    .accessibilityLabel(words("Sharing on the local network", "正在局域网分享"))
            } else {
                Text(words("Sharing on the local network", "正在局域网分享")).font(.callout)
            }
            Text(Self.visitorCount(reading))
                .font(.callout)
                .foregroundStyle(.secondary)
            if compact {
                Spacer()
                Button(action: showsDetails) {
                    Label(words("Sharing Details", "分享详情"), systemImage: "info.circle")
                }.labelStyle(.iconOnly)
                Button(action: stop) {
                    Label(words("Stop Sharing", "停止分享"), systemImage: "stop.circle")
                }.labelStyle(.iconOnly)
            } else {
                Button(words("Sharing Details", "分享详情"), action: showsDetails)
                Button(words("Stop Sharing", "停止分享"), action: stop)
            }
        }
    }

    static func visitorCount(_ reading: LocalBookShare.Reading) -> String {
        words("Visitors \(reading.visitors.count)/\(reading.maxVisitors)", "访客 \(reading.visitors.count)/\(reading.maxVisitors)")
    }
}
