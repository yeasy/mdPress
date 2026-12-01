import AppKit
import SwiftUI
import UniformTypeIdentifiers

private func words(_ english: String, _ chinese: String) -> String {
    Locale.preferredLanguages.first?.hasPrefix("zh") == true ? chinese : english
}

private extension BookFormat {
    var explanation: String {
        switch self {
        case .html: words("A single file you can read in a browser.", "单个网页文件，可用浏览器打开。")
        case .pdf: words("A fixed layout for printing. Uses Chrome or Chromium.", "适合打印的版式。需要 Chrome 或 Chromium。")
        case .epub: words("A reflowable book for Apple Books and other reading apps.", "适用于 Apple 图书等阅读应用的电子书。")
        }
    }

    var contentType: UTType {
        switch self {
        case .html: .html
        case .pdf: .pdf
        case .epub: .epub
        }
    }
}

private struct Problem {
    let title: String
    let recovery: String
    var details = ""
    var needsChrome = false

    init(_ error: Error) {
        switch error {
        case DesktopError.missingEngine:
            title = words("The app is incomplete", "应用文件不完整")
            recovery = words("Download mdPress again and open the whole app.", "请重新下载 mdPress，并打开完整的应用。")
        case DesktopError.unreadableManuscript:
            title = words("The manuscript folder could not be opened", "无法打开书稿文件夹")
            recovery = words("Choose a folder you can open in Finder.", "请选择能在访达中打开的文件夹。")
        case DesktopError.multilingualManuscript:
            title = words("Choose one language to export", "请选择一种语言导出")
            recovery = words("Open the manuscript folder and choose a language folder inside it.",
                             "打开书稿文件夹，从里面选择一个语言文件夹。")
        case DesktopError.saveFailed:
            title = words("The book could not be saved here", "无法保存到这里")
            recovery = words("Choose a different location you can write to, such as your home folder.",
                             "请选择另一个能存放文件的位置，例如你的个人文件夹。")
        case let DesktopError.commandFailed(log):
            details = log
            let diagnostic = log.lowercased()
            if diagnostic.contains("chrome/chromium was not found") || diagnostic.contains("chromium not available") ||
                diagnostic.contains("resolve chrome path") {
                title = words("PDF export needs Chrome or Chromium", "导出 PDF 需要 Chrome 或 Chromium")
                recovery = words("Choose HTML or EPUB to export now, or install a supported browser and try PDF again.",
                                 "可先导出 HTML 或 EPUB，也可安装支持的浏览器后重试 PDF。")
                needsChrome = true
            } else if diagnostic.contains("permission denied") || diagnostic.contains("operation not permitted") {
                title = words("A file in the manuscript could not be opened", "有书稿文件无法打开")
                recovery = words("Check that the manuscript files open in Finder, then choose their folder again.",
                                 "请在访达中确认书稿文件可以打开，再重新选择文件夹。")
            } else if diagnostic.contains("no markdown") || diagnostic.contains("no chapters") {
                title = words("There are no chapters to export", "没有找到可导出的章节")
                recovery = words("Choose a folder with Markdown files, or try the sample book.", "请选择含有 Markdown 文件的文件夹，或试用示例书。")
            } else {
                title = words("The book could not be exported", "未能导出这本书")
                recovery = words("Check the manuscript folder, or try the sample book to verify the app.",
                                 "请检查书稿文件夹，也可以试试导出示例书。")
            }
        default:
            title = words("mdPress could not finish this step", "mdPress 未能完成这一步")
            recovery = words("Try again. If this keeps happening, reopen the app.", "请重试。如果问题仍然存在，请重新打开应用。")
        }
    }
}

@MainActor
private final class Workspace: ObservableObject {
    @Published private(set) var manuscript: URL?
    @Published var format: BookFormat = .html
    @Published private(set) var activity: String?
    @Published private(set) var problem: Problem?
    @Published private(set) var output: URL?

    private let engine = DesktopExport(executable: Bundle.main.bundleURL
        .appendingPathComponent("Contents/Helpers/mdpress"))
    private var sampleFolder: URL?
    private var sample: URL?
    private var saveFolder: URL?
    private var operationTask: Task<Void, Never>?
    private var whenFinished: (() -> Void)?

    var isUsingSample: Bool { sample != nil && manuscript == sample }

    var manuscriptName: String {
        if let manuscript {
            return isUsingSample ? words("Sample Book", "示例书") : manuscript.lastPathComponent
        }
        return words("No folder selected", "尚未选择文件夹")
    }

    func chooseManuscript() {
        let panel = NSOpenPanel()
        panel.title = words("Choose your manuscript folder", "选择书稿文件夹")
        panel.message = words("Choose the folder that contains your Markdown (.md) files.", "请选择存放 Markdown（.md）文件的文件夹。")
        panel.prompt = words("Choose Folder", "选择文件夹")
        panel.canChooseFiles = false
        panel.canChooseDirectories = true
        panel.allowsMultipleSelection = false
        if panel.runModal() == .OK, let url = panel.url { select(url) }
    }

    func useSample() {
        if let sample {
            select(sample)
            return
        }
        perform(words("Preparing the sample book…", "正在准备示例书…")) {
            let folder = try DesktopExport.scratchFolder()
            do {
                let sample = try await self.engine.makeSample(in: folder)
                self.sampleFolder = folder
                self.sample = sample
                self.select(sample)
            } catch {
                try? FileManager.default.removeItem(at: folder)
                throw error
            }
        }
    }

    func export() {
        guard let manuscript else { return }
        let selectedFormat = format
        let panel = NSSavePanel()
        panel.title = words("Save your book", "保存成品")
        panel.prompt = words("Export", "导出")
        panel.canCreateDirectories = true
        panel.directoryURL = saveFolder ?? FileManager.default.homeDirectoryForCurrentUser
        panel.allowedContentTypes = [selectedFormat.contentType]
        panel.nameFieldStringValue = "\(manuscriptName).\(selectedFormat.rawValue)"
        guard panel.runModal() == .OK, let destination = panel.url else { return }
        saveFolder = destination.deletingLastPathComponent()

        perform(words("Exporting your book…", "正在导出…")) {
            try await self.engine.export(book: manuscript, format: selectedFormat, to: destination)
            self.output = destination
        }
    }

    func useHTML() {
        format = .html
        problem = nil
    }

    var canCancel: Bool { operationTask?.isCancelled == false }

    func cancel() {
        guard let operationTask, !operationTask.isCancelled else { return }
        operationTask.cancel()
        activity = words("Stopping…", "正在停止…")
        engine.cancel()
    }

    func finishBeforeQuitting(_ action: @escaping () -> Void) {
        whenFinished = action
        cancel()
    }

    func removeSample() {
        if let sampleFolder { try? FileManager.default.removeItem(at: sampleFolder) }
    }

    private func select(_ url: URL) {
        manuscript = url
        problem = nil
        output = nil
    }

    private func perform(_ status: String, operation: @escaping () async throws -> Void) {
        guard activity == nil else { return }
        activity = status
        output = nil
        problem = nil
        operationTask = Task {
            do {
                try await operation()
            } catch is CancellationError {
                // Closing a panel or stopping an export is an expected action.
            } catch {
                problem = Problem(error)
            }
            operationTask = nil
            activity = nil
            let completion = whenFinished
            whenFinished = nil
            completion?()
        }
    }
}

@MainActor
private final class ApplicationDelegate: NSObject, NSApplicationDelegate {
    weak var workspace: Workspace?

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { true }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        guard let workspace, workspace.activity != nil else { return .terminateNow }
        workspace.finishBeforeQuitting { sender.reply(toApplicationShouldTerminate: true) }
        return .terminateLater
    }

    func applicationWillTerminate(_ notification: Notification) {
        workspace?.removeSample()
    }
}

private struct WorkspaceView: View {
    @ObservedObject var workspace: Workspace

    var body: some View {
        VStack(alignment: .leading, spacing: 24) {
            if workspace.manuscript == nil {
                welcomeView
            } else {
                heading(words("Export a Book", "导出书籍"))

                VStack(alignment: .leading, spacing: 10) {
                    Text(words("Selected Manuscript", "已选书稿"))
                        .font(.headline)
                    Label(workspace.manuscriptName, systemImage: "folder")
                        .lineLimit(2)
                    HStack(spacing: 12) {
                        Button(words("Change Manuscript…", "更换书稿…"), action: workspace.chooseManuscript)
                        if !workspace.isUsingSample { sampleButton }
                    }
                    .tint(Color(nsColor: .controlTextColor))
                }
                .disabled(workspace.activity != nil)

                Divider()

                VStack(alignment: .leading, spacing: 10) {
                    Text(words("Export Format", "导出格式"))
                        .font(.headline)
                    Picker(words("Export Format", "导出格式"), selection: $workspace.format) {
                        ForEach(BookFormat.allCases) { Text($0.title).tag($0) }
                    }
                    .pickerStyle(.segmented)
                    .labelsHidden()
                    Text(workspace.format.explanation)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .disabled(workspace.activity != nil)
            }

            if let problem = workspace.problem { problemView(problem) }
            if let output = workspace.output { outputView(output) }

            if let activity = workspace.activity {
                HStack {
                    ProgressView()
                        .controlSize(.small)
                        .accessibilityHidden(true)
                    Text(activity)
                        .foregroundStyle(.secondary)
                    Spacer()
                    Button(words("Cancel", "取消"), action: workspace.cancel)
                        .disabled(!workspace.canCancel)
                }
            } else if workspace.manuscript != nil {
                HStack {
                    Spacer()
                    Button(words("Export…", "导出…"), action: workspace.export)
                        .buttonStyle(.borderedProminent)
                        .keyboardShortcut(.defaultAction)
                }
            }
        }
        .padding(28)
        .frame(width: 510, alignment: .leading)
        .tint(Color(red: 0.16, green: 0.36, blue: 0.65))
    }

    private var welcomeView: some View {
        VStack(alignment: .leading, spacing: 24) {
            VStack(alignment: .leading, spacing: 14) {
                Image(systemName: "book.closed")
                    .font(.system(size: 21, weight: .medium))
                    .foregroundStyle(Color(nsColor: .linkColor))
                    .frame(width: 44, height: 44)
                    .background(.tint.opacity(0.10), in: RoundedRectangle(cornerRadius: 11))
                    .accessibilityHidden(true)

                VStack(alignment: .leading, spacing: 6) {
                    heading(words("Open a Manuscript", "打开书稿"))
                    Text(words("Choose a folder with Markdown (.md) files.\nExport your book as a web page, PDF, or EPUB.",
                               "选择存放 Markdown（.md）文件的文件夹。\n将书稿导出为网页、PDF 或电子书（EPUB）。"))
                        .foregroundStyle(.primary.opacity(0.78))
                        .fixedSize(horizontal: false, vertical: true)
                }
            }

            HStack(spacing: 12) {
                Button(words("Choose Manuscript Folder…", "选择书稿文件夹…"), action: workspace.chooseManuscript)
                    .buttonStyle(.borderedProminent)
                    .keyboardShortcut(.defaultAction)
                sampleButton
                    .buttonStyle(.borderless)
                    .tint(Color(nsColor: .linkColor))
            }
            .controlSize(.large)
            .disabled(workspace.activity != nil)
        }
    }

    private func heading(_ title: String) -> some View {
        Text(title)
            .font(.largeTitle.weight(.semibold))
            .accessibilityAddTraits(.isHeader)
    }

    private var sampleButton: some View {
        Button(words("Try Sample Book", "试用示例书"), action: workspace.useSample)
    }

    private func problemView(_ problem: Problem) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            Label(problem.title, systemImage: "exclamationmark.circle")
                .font(.headline)
            Text(problem.recovery)
                .foregroundStyle(.secondary)
            if problem.needsChrome {
                Button(words("Use HTML Instead", "改用 HTML"), action: workspace.useHTML)
            }
            if !problem.details.isEmpty {
                DisclosureGroup(words("Show details", "查看详细信息")) {
                    ScrollView {
                        Text(problem.details)
                            .font(.system(.caption, design: .monospaced))
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .frame(height: 100)
                }
            }
        }
        .fixedSize(horizontal: false, vertical: true)
    }

    private func outputView(_ output: URL) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Label(words("Your book is ready", "成品已保存"), systemImage: "checkmark.circle.fill")
                .font(.headline)
            Text(output.lastPathComponent)
                .foregroundStyle(.secondary)
                .lineLimit(2)
            HStack(spacing: 12) {
                Button(words("Open Book", "打开成品")) {
                    if !NSWorkspace.shared.open(output) {
                        NSWorkspace.shared.activateFileViewerSelecting([output])
                    }
                }
                Button(words("Show in Finder", "在访达中显示")) {
                    NSWorkspace.shared.activateFileViewerSelecting([output])
                }
            }
        }
    }
}

@main
struct MDPressApp: App {
    @NSApplicationDelegateAdaptor(ApplicationDelegate.self) private var lifecycle
    @StateObject private var workspace = Workspace()

    var body: some Scene {
        Window("mdPress", id: "export") {
            WorkspaceView(workspace: workspace)
                .onAppear { lifecycle.workspace = workspace }
        }
        .windowResizability(.contentSize)
        .commands { CommandGroup(replacing: .newItem) {} }
    }
}
