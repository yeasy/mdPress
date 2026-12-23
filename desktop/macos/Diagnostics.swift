import AppKit
import OSLog
import SwiftUI

/// The app's log. Every entry goes to the system log, where Console and
/// `log stream` show it, and to a short list kept for this session, which
/// Help → Export Diagnostics shows to the person before they save it.
///
/// Entries describe what happened, never what someone wrote or read: no
/// document text, selections, or AI conversations, and web addresses keep
/// only the site name.
/// Messages are logged as public, so callers must not pass such content.
enum AppLog {
    enum Category: String, CaseIterable {
        case app, reader, selection, importing = "import", export, engine, ai
    }

    static let subsystem = "io.github.yeasy.mdpress.desktop"

    /// Something the person did or that finished, worth keeping in every report.
    static func info(_ category: Category, _ message: String) {
        let message = Redaction.apply(message)
        logger(category).notice("\(message, privacy: .public)")
        Session.shared.append(.info, category, message)
    }

    /// Something that went wrong.
    static func error(_ category: Category, _ message: String) {
        let message = Redaction.apply(message)
        logger(category).error("\(message, privacy: .public)")
        Session.shared.append(.error, category, message)
    }

    /// Step-by-step detail, recorded while detailed logging is on.
    static func detail(_ category: Category, _ message: @autoclosure () -> String) {
        guard DiagnosticsSettings.isDetailed else { return }
        let text = Redaction.apply(message())
        logger(category).notice("\(text, privacy: .public)")
        Session.shared.append(.detail, category, text)
    }

    /// Longer text kept only for this session's report, such as the end of an
    /// engine log. It may name files, so it stays out of the system log, and
    /// the person reviews it before exporting.
    static func attach(_ category: Category, _ title: String, _ text: String) {
        logger(category).notice("\(title, privacy: .public) (details in the diagnostics report)")
        Session.shared.append(.info, category, title + "\n" + Redaction.apply(text))
    }

    private static func logger(_ category: Category) -> Logger {
        Logger(subsystem: subsystem, category: category.rawValue)
    }

    struct Entry {
        enum Level: String { case info = "INFO", detail = "DETAIL", error = "ERROR" }
        let date: Date
        let level: Level
        let category: Category
        let message: String
    }

    /// The most recent entries of this session, newest last.
    final class Session: @unchecked Sendable {
        static let shared = Session()
        private let lock = NSLock()
        private var entries: [Entry] = []
        private let limit = 2000

        func append(_ level: Entry.Level, _ category: Category, _ message: String) {
            let entry = Entry(date: Date(), level: level, category: category, message: Redaction.apply(message))
            lock.lock()
            defer { lock.unlock() }
            entries.append(entry)
            if entries.count > limit { entries.removeFirst(entries.count - limit) }
        }

        var snapshot: [Entry] {
            lock.lock()
            defer { lock.unlock() }
            return entries
        }
    }
}

/// Removes what a report should not carry even when someone pastes it publicly.
enum Redaction {
    private static let home = FileManager.default.homeDirectoryForCurrentUser.path
    private static let secrets = try! NSRegularExpression(
        pattern: #"(?i)\b(sk-[a-z0-9_-]{12,}|sk-ant-[a-z0-9_-]{12,}|AIza[0-9a-z_-]{20,}|gh[pousr]_[a-z0-9]{20,}|bearer\s+[a-z0-9._~+/=-]{12,})"#)
    /// A web address, its sign-in name and password, and its site.
    private static let addresses = try! NSRegularExpression(
        pattern: #"(?i)(https?://)(?:[^/?#\s"'<>@]*@)?([^/?#\s"'<>@]+)[^\s"'<>]*"#)

    static func apply(_ text: String) -> String {
        var text = text.replacingOccurrences(of: home, with: "~")
        let all = NSRange(text.startIndex..., in: text)
        text = secrets.stringByReplacingMatches(in: text, range: all, withTemplate: "[redacted]")
        // Keep the site, which helps with a failed download, but not the page.
        let rest = NSRange(text.startIndex..., in: text)
        return addresses.stringByReplacingMatches(in: text, range: rest, withTemplate: "$1$2/…")
    }
}

/// Detailed logging records step-by-step events and asks the engine for its
/// full log. It turns itself off after a day so it is not left on by accident.
enum DiagnosticsSettings {
    static let untilKey = "detailedLoggingUntil"
    static let duration: TimeInterval = 24 * 60 * 60

    static var detailedUntil: Date? {
        guard let date = UserDefaults.standard.object(forKey: untilKey) as? Date, date > Date() else { return nil }
        return date
    }

    static var isDetailed: Bool { detailedUntil != nil }

    static func setDetailed(_ on: Bool) {
        if on {
            UserDefaults.standard.set(Date().addingTimeInterval(duration), forKey: untilKey)
            AppLog.info(.app, "Detailed logging turned on for 24 hours")
        } else {
            UserDefaults.standard.removeObject(forKey: untilKey)
            AppLog.info(.app, "Detailed logging turned off")
        }
    }
}

/// The report Help → Export Diagnostics shows and saves.
enum DiagnosticsReport {
    static func make(now: Date = Date()) -> String {
        let bundle = Bundle.main
        let version = bundle.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "?"
        let build = bundle.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? "?"
        let system = ProcessInfo.processInfo.operatingSystemVersionString
        #if arch(arm64)
        let architecture = "Apple silicon"
        #else
        let architecture = "Intel"
        #endif
        let stamp = ISO8601DateFormatter()
        stamp.formatOptions = [.withInternetDateTime]
        var lines = [
            "mdPress diagnostics",
            "Created: \(stamp.string(from: now))",
            "App: \(version) (\(build)), \(architecture)",
            "macOS: \(system)",
            "Language: \(Locale.preferredLanguages.first ?? "?")",
            "Detailed logging: " + (DiagnosticsSettings.detailedUntil.map { "on until \(stamp.string(from: $0))" } ?? "off"),
        ]
        if let ai = try? AIConfiguration.configured() {
            lines.append("AI: \(ai.providerTitle), model \(ai.model)")
        } else {
            lines.append("AI: not set up")
        }
        lines.append("")
        lines.append("Events this session:")
        let time = DateFormatter()
        time.dateFormat = "HH:mm:ss.SSS"
        let entries = AppLog.Session.shared.snapshot
        if entries.isEmpty { lines.append("(none)") }
        for entry in entries {
            lines.append("\(time.string(from: entry.date)) \(entry.level.rawValue) [\(entry.category.rawValue)] \(entry.message)")
        }
        return Redaction.apply(lines.joined(separator: "\n")) + "\n"
    }
}

@MainActor
final class DiagnosticsModel: ObservableObject {
    @Published var detailedUntil = DiagnosticsSettings.detailedUntil
    @Published var report = ""

    var detailed: Bool {
        get { detailedUntil != nil }
        set {
            DiagnosticsSettings.setDetailed(newValue)
            detailedUntil = DiagnosticsSettings.detailedUntil
        }
    }

    func refresh() {
        detailedUntil = DiagnosticsSettings.detailedUntil
        report = DiagnosticsReport.make()
    }
}

/// The Diagnostics pane in Settings.
struct DiagnosticsSettingsView: View {
    @StateObject private var model = DiagnosticsModel()
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        Section {
            Toggle(words("Detailed logging", "详细日志"), isOn: Binding(get: { model.detailed }, set: { model.detailed = $0 }))
            if let until = model.detailedUntil {
                Text(words("On until \(until.formatted(date: .abbreviated, time: .shortened)), then turns off by itself.",
                           "开启至 \(until.formatted(date: .abbreviated, time: .shortened))，之后自动关闭。"))
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        } footer: {
            Text(words("Records each step of reading, importing, exporting, and AI requests, and keeps the engine’s full log. Logs leave out your text, selections, and AI conversations, and web addresses keep only the site name.",
                       "记录阅读、导入、导出和 AI 请求的每一步，并保留引擎的完整日志。日志不包含你的文字、选中的内容和 AI 对话，网址只保留网站名。"))
                .font(.caption)
                .foregroundStyle(.secondary)
        }
        Section {
            HStack {
                VStack(alignment: .leading, spacing: 3) {
                    Text(words("Diagnostics report", "诊断报告"))
                    Text(words("Review this session’s events, then save them to attach to a bug report.",
                               "查看本次运行的事件，保存后可附在问题反馈中。"))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                Spacer()
                Button(words("Export Diagnostics…", "导出诊断信息…")) { openWindow(id: DiagnosticsReportView.windowID) }
            }
        }
        .onAppear(perform: model.refresh)
    }
}

/// Shows the report before it leaves the app, so the person can check it.
struct DiagnosticsReportView: View {
    static let windowID = "diagnostics"
    @StateObject private var model = DiagnosticsModel()

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(words("The engine log in this report can name your books and files. Check it before you share it; mdPress does not send it anywhere.",
                       "报告中的引擎日志可能含有书名和文件名，分享前请检查。mdPress 不会自动发送它。"))
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            ScrollView {
                Text(model.report)
                    .font(.system(.caption, design: .monospaced))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(8)
            }
            .background(Color(nsColor: .textBackgroundColor), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
            .overlay { RoundedRectangle(cornerRadius: ReaderLook.cornerMedium).strokeBorder(.quaternary) }
            .accessibilityLabel(words("Diagnostics report", "诊断报告"))
            HStack {
                Button(words("Refresh", "刷新"), action: model.refresh)
                Spacer()
                Button(words("Copy", "拷贝")) {
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(model.report, forType: .string)
                }
                Button(words("Save…", "存储…"), action: save)
                    .buttonStyle(.borderedProminent)
                    .keyboardShortcut(.defaultAction)
            }
        }
        .padding(18)
        .frame(minWidth: 560, minHeight: 420)
        .onAppear(perform: model.refresh)
    }

    private func save() {
        let panel = NSSavePanel()
        panel.allowedContentTypes = [.plainText]
        let day = Date().formatted(.iso8601.year().month().day())
        panel.nameFieldStringValue = "mdPress Diagnostics \(day).txt"
        guard panel.runModal() == .OK, let url = panel.url else { return }
        do {
            try Data(model.report.utf8).write(to: url, options: .atomic)
            AppLog.info(.app, "Saved a diagnostics report")
        } catch {
            NSAlert(error: error).runModal()
        }
    }
}
