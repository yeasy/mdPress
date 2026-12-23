import SwiftUI

/// What a knowledge base is doing, in one line, for the sidebar and for
/// Project Knowledge.
struct KnowledgeActivity: Equatable {
    let text: String
    var isActive = false
    /// How far along the work is, when it can be counted.
    var fraction: Double?

    init(_ text: String, isActive: Bool = false, fraction: Double? = nil) {
        self.text = text
        self.isActive = isActive
        self.fraction = fraction
    }

    init(ingest: KnowledgeIngestCoordinator.Progress, compile: KnowledgeCompiler.Progress) {
        let searchable = words("\(ingest.indexedCount) searchable", "\(ingest.indexedCount) 份资料可搜")
        if ingest.isPaused {
            self.init(words("Paused", "已暂停") + " · " + searchable)
        } else if ingest.isIngesting {
            let done = ingest.indexedCount + ingest.failedCount
            if ingest.totalCount == 0 {
                self.init(words("Looking for files…", "正在查找文件…"), isActive: true)
            } else if done < ingest.totalCount {
                self.init(words("Indexing \(done) of \(ingest.totalCount)…", "正在索引 \(done)/\(ingest.totalCount)…"),
                          isActive: true, fraction: Double(done) / Double(ingest.totalCount))
            } else {
                self.init(words("Checking for changes…", "正在检查更新…"), isActive: true)
            }
        } else if compile.isCompiling, compile.pendingCount > 0 {
            let total = compile.compiledCount + compile.failedCount + compile.pendingCount
            let left = words("Organizing, \(compile.pendingCount) left", "正在整理，还剩 \(compile.pendingCount) 份")
            self.init(left + (compile.currentTitle.map { " · " + $0 } ?? "…"), isActive: true,
                      fraction: Double(total - compile.pendingCount) / Double(total))
        } else if ingest.isOCRRunning, ingest.pendingOCRPages > 0 {
            self.init(words("Reading scans, \(ingest.pendingOCRPages) pages left", "正在识别扫描件，还剩 \(ingest.pendingOCRPages) 页"),
                      isActive: true)
        } else {
            var parts = [ingest.totalCount == 0 ? words("No searchable files yet", "还没有可搜的资料") : searchable]
            if compile.pausedForBudget {
                parts.append(words("daily token limit reached, \(compile.pendingCount) to organize",
                                   "今日 token 已用完，\(compile.pendingCount) 份待整理"))
            } else if compile.pausedForLowPower {
                parts.append(words("organizing waits for Low Power Mode to end", "低电量模式结束后继续整理"))
            } else if let reason = compile.stoppedReason {
                parts.append(words("\(compile.pendingCount) to organize", "\(compile.pendingCount) 份待整理") + " · " + reason)
            } else if compile.failedCount > 0 {
                parts.append(words("\(compile.failedCount) couldn’t be organized", "\(compile.failedCount) 份未能整理"))
            }
            if ingest.isOCRPausedForPower, ingest.pendingOCRPages > 0 {
                parts.append(words("\(ingest.pendingOCRPages) scanned pages wait for power", "\(ingest.pendingOCRPages) 页扫描件插电后识别"))
            }
            if ingest.failedCount > 0 {
                parts.append(words("\(ingest.failedCount) couldn’t be read", "\(ingest.failedCount) 份未能读取"))
            }
            self.init(parts.joined(separator: " · "))
        }
    }
}

extension KnowledgeBaseController {
    var activity: KnowledgeActivity { KnowledgeActivity(ingest: progress, compile: compileProgress) }
}

/// The line, with a spinner while there is work and a word when it is done.
/// Its height never changes, so nothing under it moves.
struct KnowledgeActivityLine: View {
    let activity: KnowledgeActivity
    @State private var justFinished = false

    var body: some View {
        HStack(spacing: 6) {
            ZStack {
                if activity.isActive {
                    ProgressView().controlSize(.mini)
                } else {
                    Image(systemName: justFinished ? "checkmark.circle.fill" : "books.vertical")
                        .font(.system(size: ReaderLook.size12))
                        .foregroundStyle(justFinished ? Color.accentColor : Color.secondary)
                }
            }
            .frame(width: 16, height: 16)
            .accessibilityHidden(true)
            Text(justFinished && !activity.isActive ? words("Up to date · ", "已更新 · ") + activity.text : activity.text)
                .font(.caption)
                .monospacedDigit()
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .truncationMode(.tail)
        }
        .help(activity.text)
        .task(id: activity.isActive) {
            guard !activity.isActive, justFinished else { return }
            try? await Task.sleep(for: .seconds(4))
            if !Task.isCancelled { justFinished = false }
        }
        .onChange(of: activity.isActive) { justFinished = !$0 }
    }
}
