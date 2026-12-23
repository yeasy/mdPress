import AppKit
import SwiftUI
import UniformTypeIdentifiers

/// Turns web pages, or files such as PDFs, EPUBs and saved web pages, into a
/// Markdown book, which opens in a new tab ready to read, edit and export.
/// Several files become one book, each document a chapter or a part.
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
        @Published var mode: Mode {
            didSet { if mode != oldValue { resetFeedback() } }
        }
        @Published var addresses = "" {
            didSet {
                webInput = WebInput(addresses)
                resetFeedback()
            }
        }
        /// The documents to import, in the order they become chapters.
        @Published var files: [URL] {
            didSet { if mode == .file { resetFeedback() } }
        }
        /// The folder the files were chosen from, which names the book.
        @Published var folder: URL?
        @Published var status: String?
        @Published var issue: String?
        @Published var details = ""
        @Published var result: DesktopExport.ImportResult?
        @Published var task: Task<Void, Never>?
        private var exporter: DesktopExport?

        nonisolated static let fileTypes: Set = ["pdf", "epub", "html", "htm", "xhtml"]
        nonisolated static let maximumFiles = 200

        init(current: URL?) {
            files = current.map { [$0] } ?? []
            mode = current == nil ? .web : .file
        }

        // An import with warnings leaves the sheet open. Its Open Book
        // action belongs to that source selection only.
        private func resetFeedback() {
            result = nil
            issue = nil
            details = ""
        }

        /// Adds files and the supported documents inside folders, skipping
        /// ones already listed. Folders are searched off the main thread, so
        /// dropping a large one never stalls the window.
        func add(_ urls: [URL]) {
            let previous = scanning
            let generation = clearings
            scans += 1
            status = words("Finding documents…", "正在查找文档…")
            scanning = Task { [weak self] in
                await previous?.value
                let found = await Task.detached(priority: .userInitiated) {
                    Self.documents(in: urls, limit: Self.maximumFiles + 1)
                }.value
                guard let self else { return }
                self.scans -= 1
                if self.scans == 0 {
                    self.scanning = nil
                    self.status = nil
                }
                // Files chosen before the list was cleared are not wanted any more.
                if generation == self.clearings { self.append(found, from: urls) }
            }
        }

        /// The last task searching folders for documents, while any is.
        @Published private(set) var scanning: Task<Void, Never>?
        private var scans = 0
        private var clearings = 0

        func clear() {
            clearings += 1
            files = []
            folder = nil
            issue = nil
        }

        private func append(_ found: [URL], from urls: [URL]) {
            if urls.count == 1, (try? urls[0].resourceValues(forKeys: [.isDirectoryKey]).isDirectory) == true {
                folder = urls[0]
            }
            // A folder and a file inside it can both be chosen; list each document once.
            var listed = Set(files.map(\.standardizedFileURL))
            for url in found where listed.insert(url.standardizedFileURL).inserted {
                files.append(url)
            }
            if files.count > Self.maximumFiles {
                files = Array(files.prefix(Self.maximumFiles))
                issue = words("Import up to \(Self.maximumFiles) documents at a time; the rest were left out.",
                              "每次最多导入 \(Self.maximumFiles) 份文档，其余的未加入。")
            } else {
                issue = found.isEmpty ? words("No PDF, EPUB, or HTML files were found.", "没有找到 PDF、EPUB 或 HTML 文件。") : nil
            }
        }

        /// The supported documents among files and inside folders, at most limit of them.
        nonisolated static func documents(in urls: [URL], limit: Int) -> [URL] {
            var found: [URL] = []
            for url in urls where found.count < limit {
                if (try? url.resourceValues(forKeys: [.isDirectoryKey]).isDirectory) == true {
                    found += documents(in: url, limit: limit - found.count)
                } else if fileTypes.contains(url.pathExtension.lowercased()) {
                    found.append(url)
                }
            }
            return found
        }

        /// The supported documents in a folder and its subfolders, sorted by
        /// path the way Finder sorts names. A saved web page's "_files"
        /// folder holds its images, not documents.
        nonisolated static func documents(in folder: URL, limit: Int) -> [URL] {
            guard let walker = FileManager.default.enumerator(
                at: folder, includingPropertiesForKeys: [.isDirectoryKey],
                options: [.skipsHiddenFiles, .skipsPackageDescendants]) else { return [] }
            var found: [URL] = []
            for case let url as URL in walker {
                if (try? url.resourceValues(forKeys: [.isDirectoryKey]).isDirectory) == true {
                    if url.lastPathComponent.hasSuffix("_files") || url.lastPathComponent.hasSuffix(".files") {
                        walker.skipDescendants()
                    }
                } else if fileTypes.contains(url.pathExtension.lowercased()) {
                    found.append(url)
                    if found.count >= limit { break }
                }
            }
            let base = folder.standardizedFileURL.path
            return found.sorted {
                $0.standardizedFileURL.path.dropFirst(base.count)
                    .localizedStandardCompare($1.standardizedFileURL.path.dropFirst(base.count)) == .orderedAscending
            }
        }

        struct WebInput {
            var urls: [URL] = []
            var firstInvalidLine: Int?

            init(_ text: String) {
                let lines = text.split(omittingEmptySubsequences: false, whereSeparator: \.isNewline)
                for (offset, line) in lines.enumerated() {
                    let value = line.trimmingCharacters(in: .whitespaces)
                    guard !value.isEmpty else { continue }
                    guard let url = URL(string: value), let scheme = url.scheme?.lowercased(),
                          scheme == "http" || scheme == "https", let host = url.host, !host.isEmpty else {
                        firstInvalidLine = offset + 1
                        break
                    }
                    urls.append(url)
                }
            }
        }

        private(set) var webInput = WebInput("")
        // Keep in sync with maxImportPages in cmd/import.go.
        static let maximumWebPages = 200

        var addressIssue: String? {
            if let line = webInput.firstInvalidLine {
                return words("Line \(line) needs a full http:// or https:// address.",
                             "第 \(line) 行需要完整的 http:// 或 https:// 地址。")
            }
            if webInput.urls.count > Self.maximumWebPages {
                return words("Import up to \(Self.maximumWebPages) web pages at a time.",
                             "一次最多导入 \(Self.maximumWebPages) 个网页，请分批导入。")
            }
            return nil
        }

        var canImport: Bool {
            task == nil && scanning == nil && (mode == .web ? !webInput.urls.isEmpty && addressIssue == nil : !files.isEmpty)
        }

        var suggestedName: String {
            switch mode {
            case .web:
                guard let url = webInput.urls.first else { return words("Imported Book", "导入的书稿") }
                let pageExtensions: Set = ["html", "htm", "xhtml", "php", "asp", "aspx", "jsp"]
                let name = pageExtensions.contains(url.pathExtension.lowercased())
                    ? url.deletingPathExtension().lastPathComponent : url.lastPathComponent
                return name.isEmpty || name == "/" ? (url.host ?? "Imported Book") : name
            case .file:
                if files.count == 1 { return files[0].deletingPathExtension().lastPathComponent }
                return folder?.lastPathComponent ?? words("Imported Documents", "导入的资料")
            }
        }

        func start(to destination: URL, engine: URL, completion: @escaping (DesktopExport.ImportResult) -> Void) {
            guard canImport else { return }
            resetFeedback()
            let exporter = DesktopExport(executable: engine)
            self.exporter = exporter
            let mode = mode, files = files, addresses = webInput.urls
            let kind = mode == .web ? "\(addresses.count) web page\(addresses.count == 1 ? "" : "s")"
                : files.count == 1 ? files[0].pathExtension.uppercased() : "\(files.count) files"
            AppLog.info(.importing, "Import started: \(kind)")
            task = Task {
                defer {
                    task = nil
                    status = nil
                }
                do {
                    let imported: DesktopExport.ImportResult
                    if mode == .web {
                        status = words("Downloading pages and images…", "正在下载网页和图片…")
                        imported = try await exporter.importMarkdown(addresses.map(\.absoluteString), to: destination)
                    } else {
                        imported = try await importFiles(files, to: destination, exporter: exporter)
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

        /// Imports the files as one book. The engine reads EPUBs and HTML
        /// itself; each PDF is rebuilt here as HTML chapters first. With
        /// several files, a PDF that splits into chapters keeps them together
        /// as a part, and one that can't be read is left out with a note.
        private func importFiles(_ files: [URL], to destination: URL,
                                 exporter: DesktopExport) async throws -> DesktopExport.ImportResult {
            let scratch = try DesktopExport.scratchFolder()
            defer { try? FileManager.default.removeItem(at: scratch) }
            let single = files.count == 1
            var sources: [String] = []
            var notes: [String] = []
            var recognized = 0
            var title: String?, author: String?
            for (offset, file) in files.enumerated() {
                try Task.checkCancellation()
                guard file.pathExtension.lowercased() == "pdf" else {
                    sources.append(file.path)
                    continue
                }
                let book: PDFMarkdownImport.Book
                do {
                    book = try await readPDF(file, label: single ? nil : words("\(offset + 1) of \(files.count)",
                                                                             "第 \(offset + 1) 份，共 \(files.count) 份"))
                } catch let error as PDFMarkdownImport.Issue where !single {
                    notes.append(words("Left out \(file.lastPathComponent): \(error.localizedDescription)",
                                       "未导入 \(file.lastPathComponent)：\(error.localizedDescription)"))
                    AppLog.info(.importing, "Left out a PDF: \(String(describing: error))")
                    continue
                }
                recognized += book.recognizedPages
                if single { (title, author) = (book.title, book.author) }
                let part = !single && book.chapters.count > 1
                    ? "<meta name=\"mdpress:part\" content=\"\(PDFMarkdownImport.escape(book.title))\"></head>" : "</head>"
                for (index, chapter) in book.chapters.enumerated() {
                    let page = scratch.appendingPathComponent(String(format: "%03d-%03d.html", offset + 1, index + 1))
                    try Data(chapter.html.replacingOccurrences(of: "</head>", with: part).utf8).write(to: page)
                    sources.append(page.path)
                }
            }
            guard !sources.isEmpty else {
                throw ImportIssue.nothingReadable(notes)
            }
            try Task.checkCancellation()
            status = files.contains { $0.pathExtension.lowercased() != "pdf" }
                ? words("Converting to Markdown…", "正在转换为 Markdown…") : words("Writing Markdown…", "正在写入 Markdown…")
            var result = try await exporter.importMarkdown(sources, to: destination,
                                                           title: single ? title : destination.lastPathComponent, author: author)
            if recognized > 0 {
                AppLog.info(.importing, "Recognized text on \(recognized) PDF pages")
                notes.append(words("Text on \(recognized) page\(recognized == 1 ? "" : "s") was recognized from images. Check it against the original.",
                                   "有 \(recognized) 页的文字是从图像中识别的，请对照原文检查。"))
            }
            result.warnings = notes + result.warnings
            return result
        }

        private func readPDF(_ file: URL, label: String?) async throws -> PDFMarkdownImport.Book {
            let name = file.lastPathComponent
            let show: @Sendable (String) -> String = { text in label.map { "\(name) (\($0)): \(text)" } ?? text }
            status = show(words("Reading the PDF…", "正在读取 PDF…"))
            // A detached task does not inherit cancellation, so pass it on.
            let reading = Task.detached(priority: .userInitiated) {
                try PDFMarkdownImport.read(file) { progress in
                    let text: String
                    switch progress {
                    case .reading(let page, let count):
                        guard page == 1 || page % 10 == 0 else { return }
                        text = words("Reading page \(page) of \(count)…", "正在读取第 \(page) 页，共 \(count) 页…")
                    case .recognizing(let page, let count):
                        text = words("Recognizing text on page \(page) of \(count)…", "正在识别第 \(page) 页的文字，共 \(count) 页…")
                    }
                    Task { @MainActor in self.status = show(text) }
                }
            }
            return try await withTaskCancellationHandler {
                try await reading.value
            } onCancel: {
                reading.cancel()
            }
        }

        enum ImportIssue: LocalizedError {
            case nothingReadable([String])

            var errorDescription: String? {
                switch self {
                case .nothingReadable(let notes):
                    ([words("None of the documents could be read.", "所有文档都无法读取。")] + notes).joined(separator: "\n")
                }
            }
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
                Text(words("Turn web pages, PDFs, or EPUBs into a Markdown book you can edit, then export it as a PDF, EPUB, or website.",
                           "把网页、PDF 或 EPUB 转成可编辑的 Markdown 书稿，之后可再导出为 PDF、EPUB 或网站。"))
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Picker(words("Source", "来源"), selection: $model.mode) {
                Text(words("Web Pages", "网页")).tag(Mode.web)
                Text(words("Files", "文件")).tag(Mode.file)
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
                .background(Color(nsColor: .textBackgroundColor), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
                .overlay { RoundedRectangle(cornerRadius: ReaderLook.cornerMedium).strokeBorder(.quaternary) }
                .accessibilityLabel(words("Web addresses", "网页地址"))
                .disabled(model.task != nil)
            if let issue = model.addressIssue {
                Text(issue)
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
            if model.files.count > 1 {
                List {
                    ForEach(model.files, id: \.self) { file in
                        HStack(spacing: 8) {
                            Image(nsImage: NSWorkspace.shared.icon(forFile: file.path))
                                .resizable()
                                .frame(width: 16, height: 16)
                                .accessibilityHidden(true)
                            Text(file.lastPathComponent).lineLimit(1).truncationMode(.middle)
                            Spacer()
                            Text(file.deletingLastPathComponent().lastPathComponent)
                                .font(.caption)
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                        }
                        .contextMenu {
                            Button(words("Remove", "移除")) { model.files.removeAll { $0 == file } }
                        }
                    }
                    .onMove { model.files.move(fromOffsets: $0, toOffset: $1) }
                    .onDelete { model.files.remove(atOffsets: $0) }
                }
                .frame(height: 150)
                .listStyle(.bordered(alternatesRowBackgrounds: true))
                .disabled(model.task != nil)
                .accessibilityLabel(words("Documents to import", "要导入的文档"))
            }
            HStack(spacing: 10) {
                if model.files.count <= 1 {
                    Image(nsImage: model.files.first.map { NSWorkspace.shared.icon(forFile: $0.path) }
                          ?? NSWorkspace.shared.icon(for: .data))
                        .resizable()
                        .frame(width: 32, height: 32)
                        .accessibilityHidden(true)
                }
                VStack(alignment: .leading, spacing: 2) {
                    Text(fileSummary).lineLimit(1).truncationMode(.middle)
                    if model.files.count == 1, let file = model.files.first {
                        Text(file.deletingLastPathComponent().path)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                }
                Spacer()
                if !model.files.isEmpty {
                    Button(words("Clear", "清除"), action: model.clear)
                    .disabled(model.task != nil)
                }
                Button(model.files.isEmpty ? words("Choose…", "选择…") : words("Add…", "添加…"), action: chooseFiles)
                    .disabled(model.task != nil)
            }
            note(fileNote)
        }
        .dropDestination(for: URL.self) { urls, _ in
            guard model.task == nil else { return false }
            model.add(urls.filter(\.isFileURL))
            return true
        }
    }

    private var fileSummary: String {
        switch model.files.count {
        case 0: words("Choose files or a folder, or drop them here", "选择文件或文件夹，或拖到这里")
        case 1: model.files[0].lastPathComponent
        default: words("\(model.files.count) documents", "\(model.files.count) 份文档")
        }
    }

    private var fileNote: String {
        let types = Set(model.files.map { $0.pathExtension.lowercased() })
        let pdf = words("PDF headings and paragraphs are rebuilt from the layout, and scanned pages are read with text recognition. Images, tables, and formulas in a PDF are not converted, so compare the result with the original.",
                        "PDF 的标题和段落根据版面重建，扫描页会用文字识别读取。PDF 中的图片、表格和公式不会转换，请对照原文检查结果。")
        if model.files.count > 1 {
            let order = words("The documents become one book in this order: drag to reorder. A document with several chapters becomes a part.",
                              "这些文档按此顺序合成一本书，可拖动调整顺序。有多个章节的文档成为书中的一部分。")
            return types.contains("pdf") ? order + " " + pdf : order
        }
        switch types.first {
        case "pdf":
            return pdf
        case "epub":
            return words("Each chapter becomes a Markdown file, following the book’s table of contents. Books with DRM can’t be imported.",
                         "每章成为一个 Markdown 文件，按书的目录排列。带 DRM 保护的书无法导入。")
        case "html", "htm", "xhtml":
            return words("The page’s main text is kept, and images stored with it are copied into the book.",
                         "保留网页正文，并把与网页一起保存的图片复制到书稿中。")
        default:
            return words("PDFs, EPUBs, and saved web pages. Several files, or a folder of them, become one book.",
                         "支持 PDF、EPUB 和保存的网页。多个文件或整个文件夹会合成一本书。")
        }
    }

    private func note(_ text: String) -> some View {
        Text(text)
            .font(.caption)
            .foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
    }

    private func chooseFiles() {
        let panel = NSOpenPanel()
        panel.canChooseFiles = true
        panel.canChooseDirectories = true
        panel.allowsMultipleSelection = true
        panel.allowedContentTypes = [.epub, .pdf, .html, .folder] + ["xhtml", "htm"].compactMap { UTType(filenameExtension: $0) }
        panel.message = words("Choose documents, or a folder of them.", "选择文档，或包含文档的文件夹。")
        panel.prompt = words("Choose", "选择")
        if panel.runModal() == .OK {
            model.add(panel.urls)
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
