import AppKit
import SwiftUI
import UniformTypeIdentifiers

/// Turns web pages, an EPUB, an HTML file or a PDF into a Markdown book,
/// which opens in a new tab ready to read, edit and export.
struct MarkdownImportView: View {
    let engine: URL
    let open: (URL) -> Void

    @Environment(\.dismiss) private var dismiss
    @StateObject private var model: Model

    init(engine: URL, current: URL?, open: @escaping (URL) -> Void) {
        self.engine = engine
        self.open = open
        _model = StateObject(wrappedValue: Model(current: current))
    }

    enum Mode: Hashable {
        case web
        case file
    }

    @MainActor
    final class Model: ObservableObject {
        @Published var mode: Mode
        @Published var addresses = ""
        @Published var file: URL?
        @Published var status: String?
        @Published var issue: String?
        @Published var details = ""
        @Published var result: DesktopExport.ImportResult?
        @Published var task: Task<Void, Never>?
        private var exporter: DesktopExport?

        init(current: URL?) {
            file = current
            mode = current == nil ? .web : .file
        }

        var webAddresses: [URL] {
            addresses.split(whereSeparator: \.isNewline).compactMap { line in
                let text = line.trimmingCharacters(in: .whitespaces)
                guard let url = URL(string: text), let scheme = url.scheme?.lowercased(),
                      scheme == "http" || scheme == "https", url.host != nil else { return nil }
                return url
            }
        }

        var invalidLines: Int {
            addresses.split(whereSeparator: \.isNewline)
                .filter { !$0.trimmingCharacters(in: .whitespaces).isEmpty }.count - webAddresses.count
        }

        var canImport: Bool {
            task == nil && (mode == .web ? !webAddresses.isEmpty && invalidLines == 0 : file != nil)
        }

        var suggestedName: String {
            switch mode {
            case .web:
                guard let url = webAddresses.first else { return words("Imported Book", "导入的书稿") }
                let pageExtensions: Set = ["html", "htm", "xhtml", "php", "asp", "aspx", "jsp"]
                let name = pageExtensions.contains(url.pathExtension.lowercased())
                    ? url.deletingPathExtension().lastPathComponent : url.lastPathComponent
                return name.isEmpty || name == "/" ? (url.host ?? "Imported Book") : name
            case .file:
                return file?.deletingPathExtension().lastPathComponent ?? words("Imported Book", "导入的书稿")
            }
        }

        func start(to destination: URL, engine: URL, completion: @escaping (DesktopExport.ImportResult) -> Void) {
            guard task == nil else { return }
            issue = nil
            details = ""
            result = nil
            let exporter = DesktopExport(executable: engine)
            self.exporter = exporter
            let mode = mode, file = file, addresses = webAddresses
            let kind = mode == .web ? "\(addresses.count) web page\(addresses.count == 1 ? "" : "s")"
                : (file?.pathExtension.uppercased() ?? "file")
            AppLog.info(.importing, "Import started: \(kind)")
            task = Task {
                defer {
                    task = nil
                    status = nil
                }
                do {
                    let imported: DesktopExport.ImportResult
                    if mode == .file, let file, file.pathExtension.lowercased() == "pdf" {
                        imported = try await importPDF(file, to: destination, exporter: exporter)
                    } else {
                        status = mode == .web
                            ? words("Downloading pages and images…", "正在下载网页和图片…")
                            : words("Converting to Markdown…", "正在转换为 Markdown…")
                        let sources = mode == .web ? addresses.map(\.absoluteString) : [file?.path ?? ""]
                        imported = try await exporter.importMarkdown(sources, to: destination)
                    }
                    try Task.checkCancellation()
                    AppLog.info(.importing, "Imported \(imported.chapters) chapters and \(imported.images) images with \(imported.warnings.count) warnings")
                    for warning in imported.warnings { AppLog.detail(.importing, "Warning: \(warning)") }
                    result = imported
                    completion(imported)
                } catch is CancellationError {
                    AppLog.info(.importing, "Import canceled")
                } catch let DesktopError.commandFailed(log) {
                    AppLog.error(.importing, "Import failed")
                    issue = Self.message(from: log)
                    details = log
                } catch {
                    AppLog.error(.importing, "Import failed: \(String(describing: type(of: error)))")
                    issue = error.localizedDescription
                }
            }
        }

        private func importPDF(_ file: URL, to destination: URL, exporter: DesktopExport) async throws -> DesktopExport.ImportResult {
            status = words("Reading the PDF…", "正在读取 PDF…")
            let book = try await Task.detached(priority: .userInitiated) {
                try PDFMarkdownImport.read(file) { page, count in
                    guard page == 1 || page % 10 == 0 else { return }
                    Task { @MainActor in
                        self.status = words("Reading page \(page) of \(count)…", "正在读取第 \(page) 页，共 \(count) 页…")
                    }
                }
            }.value
            try Task.checkCancellation()
            status = words("Writing Markdown…", "正在写入 Markdown…")
            let scratch = try DesktopExport.scratchFolder()
            defer { try? FileManager.default.removeItem(at: scratch) }
            var pages: [String] = []
            for (index, chapter) in book.chapters.enumerated() {
                let page = scratch.appendingPathComponent(String(format: "%03d.html", index + 1))
                try Data(chapter.html.utf8).write(to: page)
                pages.append(page.path)
            }
            return try await exporter.importMarkdown(pages, to: destination, title: book.title, author: book.author)
        }

        func cancel() {
            task?.cancel()
            exporter?.cancel()
        }

        /// The engine's own error line, without the log around it.
        static func message(from log: String) -> String {
            let line = log.split(whereSeparator: \.isNewline).last { $0.hasPrefix("Error:") }
                .map { $0.dropFirst("Error:".count).trimmingCharacters(in: .whitespaces) }
            return line.map { words("Couldn’t import: \($0)", "无法导入：\($0)") }
                ?? words("Couldn’t import this source.", "无法导入此来源。")
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            VStack(alignment: .leading, spacing: 5) {
                Text(words("Import as Markdown", "导入为 Markdown"))
                    .font(.title2.weight(.semibold))
                    .accessibilityAddTraits(.isHeader)
                Text(words("Turn web pages, an EPUB, or a PDF into a Markdown book you can edit, then export it as a PDF, EPUB, or website.",
                           "把网页、EPUB 或 PDF 转成可编辑的 Markdown 书稿，之后可再导出为 PDF、EPUB 或网站。"))
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Picker(words("Source", "来源"), selection: $model.mode) {
                Text(words("Web Pages", "网页")).tag(Mode.web)
                Text(words("File", "文件")).tag(Mode.file)
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .disabled(model.task != nil)

            switch model.mode {
            case .web: webSource
            case .file: fileSource
            }

            if let result = model.result, !result.warnings.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    Label(words("Imported with notes", "已导入，但有以下提示"), systemImage: "info.circle")
                        .font(.callout.weight(.medium))
                    ScrollView {
                        Text(result.warnings.joined(separator: "\n"))
                            .font(.caption)
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .frame(maxHeight: 90)
                }
            }
            if let issue = model.issue {
                Label(issue, systemImage: "exclamationmark.triangle")
                    .font(.callout)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
            }

            HStack(spacing: 10) {
                if let status = model.status {
                    ProgressView().controlSize(.small)
                    Text(status).foregroundStyle(.secondary).lineLimit(1)
                }
                Spacer()
                if let result = model.result {
                    Button(words("Done", "完成")) { dismiss() }
                    Button(words("Open Book", "打开书稿")) {
                        open(URL(fileURLWithPath: result.output, isDirectory: true))
                        dismiss()
                    }
                    .buttonStyle(.borderedProminent)
                    .keyboardShortcut(.defaultAction)
                } else {
                    Button(words("Cancel", "取消")) {
                        model.cancel()
                        dismiss()
                    }
                    .keyboardShortcut(.cancelAction)
                    Button(words("Import…", "导入…"), action: chooseDestination)
                        .buttonStyle(.borderedProminent)
                        .keyboardShortcut(.defaultAction)
                        .disabled(!model.canImport)
                }
            }
        }
        .padding(20)
        .frame(width: 560)
        .onDisappear(perform: model.cancel)
    }

    private var webSource: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(words("Web addresses, one per line. Each page becomes a chapter, in this order.",
                       "网页地址，每行一个。每个网页成为一章，按此顺序排列。"))
                .font(.callout)
            TextEditor(text: $model.addresses)
                .font(.system(.body, design: .monospaced))
                .frame(height: 96)
                .scrollContentBackground(.hidden)
                .padding(6)
                .background(Color(nsColor: .textBackgroundColor), in: RoundedRectangle(cornerRadius: 6))
                .overlay { RoundedRectangle(cornerRadius: 6).strokeBorder(.quaternary) }
                .accessibilityLabel(words("Web addresses", "网页地址"))
                .disabled(model.task != nil)
            if model.invalidLines > 0 {
                Text(words("Enter full addresses that start with https://.", "请输入以 https:// 开头的完整地址。"))
                    .font(.caption)
                    .foregroundStyle(.red)
            } else {
                note(words("mdPress downloads each page and its images and keeps the article text. Menus, comments, and ads are left out.",
                           "mdPress 会下载每个网页及其图片，只保留正文，菜单、评论和广告会被去掉。"))
            }
        }
    }

    private var fileSource: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 10) {
                Image(nsImage: model.file.map { NSWorkspace.shared.icon(forFile: $0.path) }
                      ?? NSWorkspace.shared.icon(for: .data))
                    .resizable()
                    .frame(width: 32, height: 32)
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    Text(model.file?.lastPathComponent ?? words("No file chosen", "未选择文件"))
                        .lineLimit(1)
                        .truncationMode(.middle)
                    if let file = model.file {
                        Text(file.deletingLastPathComponent().path)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                }
                Spacer()
                Button(words("Choose…", "选择…"), action: chooseFile)
                    .disabled(model.task != nil)
            }
            note(fileNote)
        }
    }

    private var fileNote: String {
        switch model.file?.pathExtension.lowercased() {
        case "pdf":
            words("Works best with PDFs that contain text. Headings and paragraphs are rebuilt from the layout; images, tables, and formulas are not converted, so compare the result with the original.",
                  "适合含文字的 PDF。标题和段落根据版面重建；图片、表格和公式不会转换，请对照原文检查结果。")
        case "epub":
            words("Each chapter becomes a Markdown file, following the book’s table of contents. Books with DRM can’t be imported.",
                  "每章成为一个 Markdown 文件，按书的目录排列。带 DRM 保护的书无法导入。")
        case "html", "htm", "xhtml":
            words("The page’s main text is kept, and images stored with it are copied into the book.",
                  "保留网页正文，并把与网页一起保存的图片复制到书稿中。")
        default:
            words("Choose an EPUB, PDF, or saved HTML page.", "请选择 EPUB、PDF 或保存的 HTML 网页。")
        }
    }

    private func note(_ text: String) -> some View {
        Text(text)
            .font(.caption)
            .foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
    }

    private func chooseFile() {
        let panel = NSOpenPanel()
        panel.canChooseFiles = true
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = false
        panel.allowedContentTypes = [.epub, .pdf, .html] + ["xhtml", "htm"].compactMap { UTType(filenameExtension: $0) }
        panel.prompt = words("Choose", "选择")
        if panel.runModal() == .OK, let url = panel.url {
            model.file = url
            model.result = nil
            model.issue = nil
        }
    }

    private func chooseDestination() {
        let panel = NSSavePanel()
        panel.title = words("Save the Markdown Book", "保存 Markdown 书稿")
        panel.message = words("mdPress creates a folder with the book’s chapters, images, and settings.",
                              "mdPress 会新建一个文件夹，存放书稿的章节、图片和设置。")
        panel.prompt = words("Import", "导入")
        panel.nameFieldLabel = words("Folder name:", "文件夹名称：")
        panel.nameFieldStringValue = model.suggestedName
        panel.canCreateDirectories = true
        guard panel.runModal() == .OK, let destination = panel.url else { return }
        if FileManager.default.fileExists(atPath: destination.path) {
            let contents = (try? FileManager.default.contentsOfDirectory(atPath: destination.path)) ?? ["?"]
            guard contents.isEmpty else {
                model.issue = words("A file or folder with this name already exists. Choose a new name.",
                                    "已有同名文件或文件夹，请换一个名称。")
                return
            }
        }
        model.start(to: destination, engine: engine) { result in
            // Open the book right away; keep the sheet when there is something to review.
            if result.warnings.isEmpty {
                open(URL(fileURLWithPath: result.output, isDirectory: true))
                dismiss()
            }
        }
    }
}
