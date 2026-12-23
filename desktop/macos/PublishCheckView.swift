import AppKit
import SwiftUI
import UniformTypeIdentifiers

enum PublishTool: String, Identifiable {
    case check, organize, pages, localShare

    var id: Self { self }
    var title: String {
        switch self {
        case .check: words("Publish Check", "发布检查")
        case .organize: words("Organize Project", "整理项目")
        case .pages: words("Publish with GitHub Pages", "通过 GitHub Pages 发布")
        case .localShare: words("Share on Local Network", "局域网阅读分享")
        }
    }
}

private struct TechnicalDetailsStyle: DisclosureGroupStyle {
    func makeBody(configuration: Configuration) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Button { configuration.isExpanded.toggle() } label: {
                HStack(spacing: 4) {
                    Image(systemName: configuration.isExpanded ? "chevron.down" : "chevron.right")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(.secondary)
                        .frame(width: 10)
                        .accessibilityHidden(true)
                    configuration.label
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityValue(configuration.isExpanded ? words("Expanded", "已展开") : words("Collapsed", "已收起"))
            if configuration.isExpanded { configuration.content }
        }
    }
}

@MainActor
struct PublishCheckView: View {
    let project: URL
    let mode: PublishTool
    let selectedIssue: PublishIssueLocation?
    let openSource: (String, Int?) -> Void
    let outlineChanged: () -> Void
    let moveChanged: (Data?, String) -> Void

    @Environment(\.dismiss) private var dismiss
    @StateObject private var session: Session

    init(project: URL, executable: URL, mode: PublishTool, selectedIssue: PublishIssueLocation?, lastFileMove: Data?,
         requestedMoveSource: String?,
         openSource: @escaping (String, Int?) -> Void, outlineChanged: @escaping () -> Void,
         moveChanged: @escaping (Data?, String) -> Void, mutationState: @escaping (Bool) -> Void) {
        self.project = project
        self.mode = mode
        self.selectedIssue = selectedIssue
        self.openSource = openSource
        self.outlineChanged = outlineChanged
        self.moveChanged = moveChanged
        _session = StateObject(wrappedValue: Session(project: project, executable: executable,
                                                    lastFileMove: lastFileMove, requestedMoveSource: requestedMoveSource,
                                                    mutationState: mutationState))
    }

    var body: some View {
        VStack(spacing: 0) {
            header
            Divider()
            if let error = session.error {
                Label(error, systemImage: "exclamationmark.circle")
                    .font(.callout)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(14)
                    .background(.quaternary)
                Divider()
            }
            if let activity = session.activity {
                ProgressView(activity.title)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollViewReader { scroll in
                    ScrollView {
                        LazyVStack(alignment: .leading, spacing: 12) {
                            content
                        }
                        .padding(20)
                    }
                    .onAppear {
                        if selectedIssue != nil { scroll.scrollTo(selectedIssue, anchor: .center) }
                    }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            if (session.draft != nil || session.plansMove || session.scriptPreview != nil) && session.activity == nil {
                Divider()
                reviewActions
            }
        }
        .frame(width: 660, height: 515)
        .onAppear { session.refresh() }
        .onDisappear { session.cancel() }
        .interactiveDismissDisabled(session.isMutating)
    }

    private var header: some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 3) {
                Text(mode.title)
                    .font(.title2.weight(.semibold))
                    .accessibilityAddTraits(.isHeader)
                Text(project.lastPathComponent)
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                if mode == .check {
                    Text(words("Checks the saved files in this project.", "检查此项目中已保存的文件。"))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
            Spacer(minLength: 8)
            if session.draft == nil && !session.plansMove && session.scriptPreview == nil {
                Button(action: session.refresh) {
                    Label(words("Check Again", "重新检查"), systemImage: "arrow.clockwise")
                }
                .disabled(session.activity != nil)
            }
            Button(words("Done", "完成")) { dismiss() }
                .keyboardShortcut(.cancelAction)
                .disabled(session.isMutating)
        }
        .padding(16)
    }

    @ViewBuilder
    private var content: some View {
        if let report = session.report {
            if let preview = session.scriptPreview {
                scriptReview(preview)
            } else if let preview = session.movePreview {
                moveReview(preview)
            } else if session.plansMove {
                moveFields
            } else if let review = session.review {
                reviewBody(review, report: report)
            } else if let chapter = session.draft, let outline = report.outline {
                draftBody(chapter, report: report, outline: outline)
            } else if mode == .check {
                diagnostics(report)
            } else {
                organization(report)
            }
        }
    }

    private func diagnostics(_ report: PublishReport) -> some View {
        let errors = report.issues.filter { $0.severity == "error" }
        let warnings = report.issues.filter { $0.severity != "error" }
        let scripts = Set(errors.filter { $0.kind == "unpackaged-site-attachment" }.compactMap(\.target))
        return Group {
            if !scripts.isEmpty {
                Button { session.previewScripts() } label: {
                    Label(words("Fix script downloads (\(scripts.count))…", "修复脚本下载（\(scripts.count)）…"),
                          systemImage: "doc.on.doc")
                }
            }
            if session.copiedScripts > 0 {
                Label(words("Website scripts copied: \(session.copiedScripts).",
                            "已将 \(session.copiedScripts) 个脚本复制到网站下载目录。"), systemImage: "checkmark.circle.fill")
                    .foregroundStyle(.green)
            }
            if let written = session.writtenOutline {
                Label(words("Updated \(written)", "已更新 \(written)"), systemImage: "checkmark.circle.fill")
                    .foregroundStyle(.green)
            }
            if report.issues.isEmpty {
                emptyState(words("No publishing issues found", "未发现发布问题"), symbol: "checkmark.circle")
            } else {
                diagnosticSection(errors, title: words("Errors", "错误"), symbol: "exclamationmark.circle", color: .red, report: report)
                diagnosticSection(warnings, title: words("Warnings", "警告"), symbol: "exclamationmark.triangle", color: .orange, report: report)
            }
        }
    }

    private func scriptReview(_ preview: SiteScriptPreview) -> some View {
        Group {
            Text(words("Website script downloads", "网站脚本下载")).font(.headline)
            Text(words("Copies in static/ will be publicly downloadable when you publish the website. Existing chapter links will continue to work.",
                       "发布网站后，读者可以通过章节中的原链接下载 static/ 中的脚本副本。"))
            ForEach(preview.files, id: \.source) { file in
                VStack(alignment: .leading, spacing: 3) {
                    Text(file.source)
                    Label(file.destination, systemImage: "arrow.turn.down.right")
                        .foregroundStyle(.secondary)
                }
                .font(.system(.callout, design: .monospaced))
                .textSelection(.enabled)
            }
        }
    }

    @ViewBuilder
    private func diagnosticSection(_ issues: [PublishReport.Issue], title: String, symbol: String, color: Color,
                                   report: PublishReport) -> some View {
        if !issues.isEmpty {
            Label("\(title) · \(issues.count)", systemImage: symbol)
                .font(.headline)
                .foregroundStyle(color)
                .accessibilityAddTraits(.isHeader)
            ForEach(Array(issues.enumerated()), id: \.offset) { _, issue in
                issueRow(issue, report: report)
                    .id(issue.location)
            }
        }
    }

    private func issueRow(_ issue: PublishReport.Issue, report: PublishReport) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(issue.summary)
                .font(.body.weight(.medium))
                .textSelection(.enabled)
            if let target = issue.target, target != issue.file {
                Text(target).font(.system(.callout, design: .monospaced)).textSelection(.enabled)
            }
            if let advice = advice(for: issue.kind) {
                Text(advice)
                    .font(.callout)
                    .foregroundStyle(.secondary)
            }
            HStack {
                if let file = issue.file {
                    sourceLocation(file, line: issue.line)
                }
                Spacer(minLength: 0)
                if let file = issue.file, let chapter = report.outline?.unlisted.first(where: { report.projectPath(for: $0.file) == file }),
                   issue.kind == "unlisted-chapter" {
                    Button(words("Review Addition…", "预览加入目录…")) { session.choose(chapter) }
                }
            }
            DisclosureGroup(words("Technical Details", "技术详情")) {
                Text(issue.message).font(.caption).foregroundStyle(.secondary).textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .disclosureGroupStyle(TechnicalDetailsStyle())
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(.quaternary.opacity(0.5), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
        .overlay {
            if let selectedIssue, issue.location == selectedIssue {
                RoundedRectangle(cornerRadius: ReaderLook.cornerMedium).strokeBorder(Color.accentColor.opacity(0.6))
                    .allowsHitTesting(false)
            }
        }
    }

    @ViewBuilder
    private func organization(_ report: PublishReport) -> some View {
        Button(action: session.chooseMove) {
            Label(words("Move or Rename a Manuscript…", "移动或重命名文稿…"), systemImage: "arrow.left.arrow.right")
        }
        if let file = session.movedFile {
            Label(words("Updated \(file)", "已更新 \(file)"), systemImage: "checkmark.circle.fill")
                .foregroundStyle(.green)
        }
        if session.lastFileMove != nil {
            Button(words("Undo Last Move", "撤销上次移动")) { session.undoMove(changed: moveChanged) }
        }
        if let written = session.writtenOutline {
            Label(words("Updated \(written)", "已更新 \(written)"), systemImage: "checkmark.circle.fill")
                .foregroundStyle(.green)
        }
        if let outline = report.outline, !outline.unlisted.isEmpty {
            Text(words("Chapters Outside the Outline", "未加入目录的章节"))
                .font(.headline)
                .accessibilityAddTraits(.isHeader)
            ForEach(outline.unlisted) { chapter in
                HStack(spacing: 12) {
                    VStack(alignment: .leading, spacing: 4) {
                        Text(chapter.title).fontWeight(.medium)
                        sourceLocation(report.projectPath(for: chapter.file))
                    }
                    Spacer(minLength: 0)
                    Button(words("Review Addition…", "预览加入目录…")) { session.choose(chapter) }
                }
                .padding(12)
                .background(.quaternary.opacity(0.5), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
            }
        } else if report.outline != nil {
            emptyState(words("Every eligible chapter is in the outline", "可加入目录的章节均已收录"), symbol: "checkmark.circle")
        } else {
            emptyState(words("This project has no editable outline", "此项目没有可编辑的目录"), symbol: "list.bullet")
            if let details = report.outlineError {
                Text(details).font(.callout).foregroundStyle(.secondary).textSelection(.enabled)
            }
        }
        let references = report.issues.filter { $0.kind == "link-target" || $0.kind == "link-anchor" || $0.kind == "missing-image" }
        diagnosticSection(references, title: words("References to Review", "待检查的引用"), symbol: "link", color: .secondary, report: report)
    }

    private var moveFields: some View {
        Group {
            Text(words("Preview Move or Rename", "预览移动或重命名"))
                .font(.headline)
                .accessibilityAddTraits(.isHeader)
            LabeledContent(words("Current Markdown Path", "当前 Markdown 路径")) {
                TextField(words("Current Markdown Path", "当前 Markdown 路径"), text: $session.moveFrom,
                          prompt: Text("chapters/notes.md"))
                    .textFieldStyle(.roundedBorder)
                    .labelsHidden()
                Button(words("Choose File…", "选择文件…"), action: chooseMoveFile)
            }
            LabeledContent(words("Proposed Markdown Path", "拟用 Markdown 路径")) {
                TextField(words("Proposed Markdown Path", "拟用 Markdown 路径"), text: $session.moveTo,
                          prompt: Text("archive/notes.md"))
                    .textFieldStyle(.roundedBorder)
                    .labelsHidden()
                Button(words("Choose Folder…", "选择文件夹…"), action: chooseMoveDestination)
                    .disabled(session.moveFrom.isEmpty)
            }
            Text(words("Enter paths relative to the project. Create new folders using Choose Folder.",
                       "请填写项目内的相对路径。可在「选择文件夹」中创建新文件夹。"))
                .font(.callout)
                .foregroundStyle(.secondary)
        }
    }

    private func chooseMoveDestination() {
        let panel = NSOpenPanel()
        panel.directoryURL = project
        panel.canChooseFiles = false
        panel.canChooseDirectories = true
        panel.canCreateDirectories = true
        panel.prompt = words("Choose Folder", "选择文件夹")
        guard panel.runModal() == .OK, let url = panel.url else { return }
        let root = project.resolvingSymlinksInPath().standardizedFileURL.path
        let directory = url.resolvingSymlinksInPath().standardizedFileURL.path
        let name = URL(fileURLWithPath: session.moveFrom).lastPathComponent
        if directory == root {
            session.moveTo = name
        } else if directory.hasPrefix(root + "/") {
            session.moveTo = String(directory.dropFirst(root.count + 1)) + "/" + name
        } else {
            session.folderOutsideProject()
        }
    }

    private func chooseMoveFile() {
        let panel = NSOpenPanel()
        panel.directoryURL = project
        panel.allowedContentTypes = ["md", "markdown"].compactMap { UTType(filenameExtension: $0) }
        guard panel.runModal() == .OK, let url = panel.url else { return }
        let root = project.resolvingSymlinksInPath().standardizedFileURL.path
        let path = url.resolvingSymlinksInPath().standardizedFileURL.path
        guard path.hasPrefix(root + "/") else {
            session.fileOutsideProject()
            return
        }
        let relative = String(path.dropFirst(root.count + 1))
        session.moveFrom = relative
        session.moveTo = relative
    }

    private func moveReview(_ preview: PublishMovePreview) -> some View {
        Group {
            Text(words("Move or Rename Impact", "移动或重命名的影响"))
                .font(.headline)
                .accessibilityAddTraits(.isHeader)
            pathChange(before: preview.from, after: preview.to)
            Text(words("Applying this move updates the listed Markdown links, image paths and outline entry. Check wiki links and generated references separately.",
                       "应用移动会更新列出的 Markdown 链接、图片路径和目录项。双链和生成的引用需要另行核对。"))
                .font(.callout)
                .foregroundStyle(.secondary)
            if preview.partial == true {
                Label(words("Complete the move manually after reviewing unscanned files.",
                            "部分文件超出扫描范围，请核对这些文件后手动移动。"), systemImage: "exclamationmark.triangle")
                    .foregroundStyle(.secondary)
            }
            if let details = preview.applyError {
                Label(words("This move requires a manual edit before it can be applied.", "应用移动前需要先手动修正相关文件。"),
                      systemImage: "exclamationmark.triangle")
                DisclosureGroup(words("Technical Details", "技术详情")) { Text(details).textSelection(.enabled) }
                    .disclosureGroupStyle(TechnicalDetailsStyle())
            }
            if let outline = preview.outline {
                VStack(alignment: .leading, spacing: 6) {
                    Text(words("Outline Entry", "目录项")).font(.headline)
                    sourceLocation(outline.file)
                    if let after = outline.after {
                        pathChange(before: outline.before, after: after)
                    } else {
                        Text(words("The destination is outside the book’s content folder. Review the outline configuration.",
                                   "目标路径在书稿内容文件夹之外，请核对目录配置。"))
                            .foregroundStyle(.secondary)
                    }
                }
            }
            if preview.references.isEmpty {
                emptyState(words("No direct links affected in the files scanned", "在已扫描文件中未发现受影响的直接链接"), symbol: "link")
            } else {
                Text(words("Affected References", "受影响的引用")).font(.headline).accessibilityAddTraits(.isHeader)
                ForEach(Array(preview.references.enumerated()), id: \.offset) { _, reference in
                    VStack(alignment: .leading, spacing: 6) {
                        sourceLocation(reference.file, line: reference.line)
                        pathChange(before: reference.before, after: reference.after)
                    }
                }
            }
        }
    }

    private func pathChange(before: String, after: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Label(before, systemImage: "minus.circle")
            Label(after, systemImage: "arrow.forward.circle")
        }
        .font(.system(.callout, design: .monospaced))
        .textSelection(.enabled)
        .padding(9)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(.quaternary.opacity(0.5), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
    }

    private func draftBody(_ chapter: PublishReport.Outline.Chapter, report: PublishReport, outline: PublishReport.Outline) -> some View {
        Group {
            Text(words("Add to Outline", "加入目录"))
                .font(.headline)
                .accessibilityAddTraits(.isHeader)
            LabeledContent(words("Chapter", "章节")) {
                Text(report.projectPath(for: chapter.file))
                    .font(.system(.callout, design: .monospaced))
                    .textSelection(.enabled)
            }
            LabeledContent(words("Outline File", "目录文件")) {
                Text(outline.source)
                    .font(.system(.callout, design: .monospaced))
                    .textSelection(.enabled)
            }
            TextField(words("Chapter Title", "章节标题"), text: $session.title)
                .textFieldStyle(.roundedBorder)
            Picker(words("Position", "位置"), selection: $session.after) {
                Text(words("End of Outline", "目录末尾")).tag("")
                ForEach(outline.chapters) { item in
                    Text(String(repeating: "  ", count: item.depth) + words("After \(item.title)", "在「\(item.title)」之后"))
                        .tag(item.file)
                }
            }
        }
    }

    private func reviewBody(_ review: Session.Review, report: PublishReport) -> some View {
        let preview = review.preview
        let file = report.projectPath(for: review.addition.file)
        let references = report.issues.filter { $0.kind == "link-target" && $0.target == file }
        return Group {
            Text(words("Review Outline Change", "核对目录变更"))
                .font(.headline)
                .accessibilityAddTraits(.isHeader)
            if let source = report.outline?.source {
                sourceLocation(source, line: preview.firstLine)
            }
            if !preview.before.isEmpty {
                diffBlock(words("Before", "修改前"), text: preview.before)
            }
            diffBlock(preview.before.isEmpty ? words("Added", "新增") : words("After", "修改后"), text: preview.after)
            if !references.isEmpty {
                Text(words("References to This Chapter From the Last Check", "上次检查中指向本章的引用"))
                    .font(.headline)
                    .accessibilityAddTraits(.isHeader)
                ForEach(Array(references.enumerated()), id: \.offset) { _, issue in
                    if let path = issue.file { sourceLocation(path, line: issue.line) }
                }
            }
        }
    }

    private var reviewActions: some View {
        HStack {
            Button(words("Back", "返回"), action: session.back)
            Spacer()
            if let preview = session.scriptPreview {
                Button(words("Copy files (\(preview.files.count))", "复制 \(preview.files.count) 个脚本"), action: session.copyScripts)
                    .buttonStyle(.borderedProminent)
            } else if session.plansMove {
                if session.movePreview == nil {
                    Button(words("Preview Impact", "预览影响"), action: session.prepareMove)
                        .buttonStyle(.borderedProminent)
                        .disabled(session.moveFrom.isEmpty || session.moveTo.isEmpty || session.moveFrom == session.moveTo)
                } else if session.movePreview?.digest != nil {
                    Button(words("Apply Move", "应用移动")) { session.applyMove(changed: moveChanged) }
                        .buttonStyle(.borderedProminent)
                }
            } else if session.review != nil {
                Button(words("Apply Outline Change", "应用目录变更")) { session.apply(changed: outlineChanged) }
                    .buttonStyle(.borderedProminent)
            } else {
                Button(words("Preview Change", "预览变更"), action: session.prepare)
                    .buttonStyle(.borderedProminent)
                    .disabled(session.title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
        }
        .padding(14)
    }

    private func diffBlock(_ title: String, text: String) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(title).font(.subheadline.weight(.medium))
            ScrollView(.horizontal) {
                Text(text)
                    .font(.system(.callout, design: .monospaced))
                    .textSelection(.enabled)
                    .fixedSize(horizontal: true, vertical: false)
            }
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(.quaternary.opacity(0.5), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
    }

    private func sourceLocation(_ file: String, line: Int? = nil) -> some View {
        let location = line.map { "\(file):\($0)" } ?? file
        return Group {
            if canOpen(file) {
                Button { openSource(file, line) } label: {
                    Label(location, systemImage: "doc.text")
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
                .buttonStyle(.link)
                .help(words("Open \(location)", "打开 \(location)"))
            } else {
                Text(location).foregroundStyle(.secondary).textSelection(.enabled)
            }
        }
        .font(.system(.callout, design: .monospaced))
    }

    private func canOpen(_ file: String) -> Bool {
        let root = project.resolvingSymlinksInPath().standardizedFileURL
        let url = root.appendingPathComponent(file).standardizedFileURL
        let prefix = root.path.hasSuffix("/") ? root.path : root.path + "/"
        return url.path.hasPrefix(prefix) && url.resolvingSymlinksInPath() == url &&
            (try? url.resourceValues(forKeys: [.isRegularFileKey]).isRegularFile) == true
    }

    private func emptyState(_ title: String, symbol: String) -> some View {
        Label(title, systemImage: symbol)
            .font(.headline)
            .foregroundStyle(.secondary)
            .padding(.vertical, 8)
    }

    private func advice(for kind: String?) -> String? {
        switch kind {
        case "link-target":
            words("Check the relative path, or add the referenced Markdown file to the outline.",
                  "请检查相对路径，或将引用的 Markdown 文件加入目录。")
        case "link-anchor":
            words("Update the link to the heading currently published by its target page.",
                  "请将链接改为目标页面当前发布的标题锚点。")
        case "missing-image":
            words("Restore the image or correct its path in the chapter.", "请补回图片，或修正章节中的图片路径。")
        case "missing-chapter":
            words("Restore the chapter file or correct its entry in the outline.", "请补回章节文件，或修正目录中的记录。")
        default:
            nil
        }
    }

    @MainActor
    private final class Session: ObservableObject {
        enum Activity {
            case checking, previewing, applying

            var title: String {
                switch self {
                case .checking: words("Checking the manuscript…", "正在检查书稿…")
                case .previewing: words("Preparing the preview…", "正在生成变更预览…")
                case .applying: words("Saving project changes…", "正在保存项目变更…")
                }
            }
        }

        struct Review {
            var addition: PublishOutlineAddition
            let preview: PublishOutlinePreview
        }

        @Published private(set) var report: PublishReport?
        @Published private(set) var draft: PublishReport.Outline.Chapter?
        @Published private(set) var review: Review?
        @Published private(set) var activity: Activity?
        @Published private(set) var error: String?
        @Published private(set) var scriptPreview: SiteScriptPreview?
        @Published private(set) var copiedScripts = 0
        @Published private(set) var writtenOutline: String?
        @Published private(set) var plansMove = false
        @Published private(set) var movePreview: PublishMovePreview?
        @Published private(set) var lastFileMove: Data?
        @Published private(set) var movedFile: String?
        @Published var moveFrom = ""
        @Published var moveTo = ""
        @Published var title = ""
        @Published var after = ""

        private let project: URL
        private let engine: DesktopExport
        private let mutationState: (Bool) -> Void
        private var task: Task<Void, Never>?
        private(set) var isMutating = false

        init(project: URL, executable: URL, lastFileMove: Data?, requestedMoveSource: String?,
             mutationState: @escaping (Bool) -> Void) {
            self.project = project
            self.lastFileMove = lastFileMove
            self.mutationState = mutationState
            if let requestedMoveSource {
                moveFrom = requestedMoveSource
                moveTo = requestedMoveSource
                plansMove = true
            }
            engine = DesktopExport(executable: executable)
        }

        func refresh() {
            guard activity == nil else { return }
            draft = nil
            review = nil
            writtenOutline = nil
            copiedScripts = 0
            perform(.checking) { self.report = try await self.engine.checkPublishing(project: self.project) }
        }

        func previewScripts() {
            perform(.previewing) {
                let preview = try await self.engine.previewSiteScripts(project: self.project)
                if preview.files.isEmpty {
                    self.report = try await self.engine.checkPublishing(project: self.project)
                } else {
                    self.scriptPreview = preview
                }
            }
        }

        func copyScripts() {
            guard let preview = scriptPreview else { return }
            perform(.applying) {
                self.scriptPreview = nil
                try await self.engine.copySiteScripts(project: self.project, digest: preview.digest)
                self.copiedScripts = preview.files.count
                self.activity = .checking
                self.report = try await self.engine.checkPublishing(project: self.project)
            }
        }

        func choose(_ chapter: PublishReport.Outline.Chapter) {
            error = nil
            draft = chapter
            title = chapter.title
            after = ""
        }

        func chooseMove() {
            error = nil
            plansMove = true
        }

        func fileOutsideProject() {
            error = words("Choose a Markdown file inside this project.", "请选择此项目内的 Markdown 文件。")
        }

        func folderOutsideProject() {
            error = words("Choose a folder inside this project.", "请选择此项目内的文件夹。")
        }

        func prepareMove() {
            let request = PublishMoveRequest(from: moveFrom, to: moveTo)
            perform(.previewing) {
                self.movePreview = try await self.engine.previewManuscriptMove(project: self.project, request: request)
            }
        }

        func applyMove(changed: @escaping (Data?, String) -> Void) {
            guard let preview = movePreview, let digest = preview.digest else { return }
            perform(.applying) {
                let request = PublishMoveRequest(from: preview.from, to: preview.to, digest: digest)
                let undo = try await self.engine.applyManuscriptMove(project: self.project, request: request)
                self.lastFileMove = undo
                self.movedFile = preview.to
                self.movePreview = nil
                self.plansMove = false
                changed(undo, preview.to)
                self.activity = .checking
                self.report = try await self.engine.checkPublishing(project: self.project)
            }
        }

        func undoMove(changed: @escaping (Data?, String) -> Void) {
            struct UndoDestination: Decodable { let to: String }
            guard let undo = lastFileMove, let destination = try? JSONDecoder().decode(UndoDestination.self, from: undo) else { return }
            perform(.applying) {
                try await self.engine.undoManuscriptMove(project: self.project, payload: undo)
                self.lastFileMove = nil
                self.movedFile = destination.to
                changed(nil, destination.to)
                self.activity = .checking
                self.report = try await self.engine.checkPublishing(project: self.project)
            }
        }

        func back() {
            error = nil
            if scriptPreview != nil { scriptPreview = nil }
            else if movePreview != nil { movePreview = nil }
            else if plansMove { plansMove = false }
            else if review != nil { review = nil }
            else { draft = nil }
        }

        func prepare() {
            guard let outline = report?.outline, let draft else { return }
            let addition = PublishOutlineAddition(revision: outline.revision, file: draft.file, title: title,
                                                   after: after.isEmpty ? nil : after, atEnd: after.isEmpty)
            perform(.previewing) {
                let preview = try await self.engine.previewOutlineAddition(project: self.project, addition: addition)
                self.review = Review(addition: addition, preview: preview)
            }
        }

        func apply(changed: @escaping () -> Void) {
            guard var review, let outline = report?.outline else { return }
            review.addition.previewDigest = review.preview.digest
            perform(.applying) {
                try await self.engine.applyOutlineAddition(project: self.project, addition: review.addition)
                self.writtenOutline = outline.source
                self.draft = nil
                self.review = nil
                self.report = nil
                changed()
                self.activity = .checking
                self.report = try await self.engine.checkPublishing(project: self.project)
            }
        }

        func cancel() {
            guard !isMutating else { return }
            task?.cancel()
            engine.cancel()
        }

        private func perform(_ phase: Activity, operation: @escaping () async throws -> Void) {
            guard activity == nil else { return }
            error = nil
            activity = phase
            isMutating = phase == .applying
            if isMutating { mutationState(true) }
            task = Task {
                defer {
                    if isMutating {
                        isMutating = false
                        mutationState(false)
                    }
                    activity = nil
                    task = nil
                }
                do {
                    try await operation()
                } catch is CancellationError {
                    // Closing the panel cancels an outstanding read.
                } catch DesktopError.commandFailed(let details) where !details.isEmpty {
                    error = details
                } catch {
                    self.error = words("Couldn’t finish this step. Check that the project is available and try again.",
                                       "无法完成此操作。请确认项目可用，然后重试。")
                }
            }
        }
    }
}
