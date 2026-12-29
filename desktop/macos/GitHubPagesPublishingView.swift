import AppKit
import SwiftUI

@MainActor
struct GitHubPagesPublishingView: View {
    typealias Publishing = GitHubPagesPublishing

    let project: URL
    let currentFile: String?
    let canUseBook: Bool

    @Environment(\.dismiss) private var dismiss
    @StateObject private var state: Setup

    init(project: URL, executable: URL, currentFile: String?, canUseBook: Bool) {
        self.project = project
        self.currentFile = currentFile
        self.canUseBook = canUseBook
        _state = StateObject(wrappedValue: Setup(fileScope: currentFile != nil, executable: executable))
    }

    private enum Operation: Equatable {
        case inspect, review, install, status

        var title: String {
            switch self {
            case .inspect: words("Reading the Git repository…", "正在读取 Git 仓库…")
            case .review: words("Checking the selected sources…", "正在检查所选文稿…")
            case .install: words("Creating the workflow…", "正在创建工作流…")
            case .status: words("Checking public GitHub status…", "正在检查 GitHub 公开状态…")
            }
        }
    }

    private struct Review {
        let plan: Publishing.Plan
        let inventory: ExportPlan
        var issues: [PublishReport.Issue] { inventory.issues }
        var chapters: [String] { inventory.chapters.map(\.file) }
        var hasErrors: Bool { issues.contains { $0.severity == "error" } }
    }

    @MainActor
    private final class Setup: ObservableObject {
        @Published var repository: Publishing.Repository?
        @Published var remoteID = ""
        @Published var branch = ""
        @Published var fileScope: Bool
        @Published var deployOnPush = false
        @Published var operation: Operation?
        @Published var error: String?
        @Published var review: Review?
        @Published var saved: URL?
        @Published var status: GitHubPagesStatus.Summary?

        let engine: DesktopExport
        var task: Task<Void, Never>?

        init(fileScope: Bool, executable: URL) {
            self.fileScope = fileScope
            engine = DesktopExport(executable: executable)
        }
    }

    private var remote: Publishing.Remote? { state.repository?.remotes.first { $0.id == state.remoteID } }
    private var selectedBranch: String { state.branch.trimmingCharacters(in: .whitespacesAndNewlines) }
    private var selectedFile: String? { state.fileScope ? currentFile : nil }
    private var busy: Bool { state.operation != nil }

    var body: some View {
        VStack(spacing: 0) {
            header
            Divider()
            ScrollView {
                VStack(alignment: .leading, spacing: 20) {
                    if let error = state.error {
                        Label(error, systemImage: "exclamationmark.circle")
                            .foregroundStyle(.red)
                            .textSelection(.enabled)
                    }
                    if let operation = state.operation {
                        ProgressView(operation.title).controlSize(.small)
                    }
                    if let repository = state.repository {
                        repositorySection(repository)
                        if let review = state.review, state.saved == nil {
                            reviewSection(review)
                        } else if state.saved == nil, repository.existingWorkflows.isEmpty, remote != nil {
                            setupFields(repository)
                        }
                        if let remote { githubSection(remote, repository: repository) }
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(20)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            Divider()
            footer
        }
        .frame(width: 720, height: 605)
        .onAppear(perform: inspect)
        .onDisappear(perform: cancel)
        .interactiveDismissDisabled(state.operation == .install)
    }

    private var header: some View {
        HStack {
            VStack(alignment: .leading, spacing: 4) {
                Text(words("Publish with GitHub Pages", "通过 GitHub Pages 发布"))
                    .font(.title2.weight(.semibold))
                    .accessibilityAddTraits(.isHeader)
                Text(project.lastPathComponent).foregroundStyle(.secondary)
            }
            Spacer()
            if busy && state.operation != .install {
                Button(words("Cancel", "取消"), action: cancel)
            } else {
                Button(words("Check Again", "重新检查"), action: inspect).disabled(busy)
            }
            Button(words("Done", "完成")) { dismiss() }
                .keyboardShortcut(.cancelAction)
                .disabled(state.operation == .install)
        }
        .padding(16)
    }

    private func repositorySection(_ repository: Publishing.Repository) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            heading(words("Git Repository", "Git 仓库"))
            detail(words("Working Tree", "工作树"), repository.root.path)
            detail(words("Project Folder", "项目目录"), repository.projectPath == "."
                   ? words("Repository root", "仓库根目录") : repository.projectPath)
            detail(words("Local Branch", "本地分支"), repository.branch ?? words("Detached HEAD", "分离的 HEAD"))
            if repository.remotes.isEmpty {
                Text(Publishing.Issue.remoteMissing.localizedDescription).foregroundStyle(.secondary)
            } else if let review = state.review {
                detail(words("GitHub Repository", "GitHub 仓库"), review.plan.remote.slug)
                detail(words("Deployment Branch", "部署分支"), review.plan.branch)
            } else {
                Picker(words("GitHub Repository", "GitHub 仓库"), selection: $state.remoteID) {
                    ForEach(repository.remotes) { remote in
                        Text("\(remote.name) · \(remote.slug)").tag(remote.id)
                    }
                }
                .disabled(busy)
                .onChange(of: state.remoteID) { _ in
                    state.branch = remote?.defaultBranch ?? repository.branch ?? ""
                    state.status = nil
                }
            }
            if repository.hasLocalChanges {
                Text(words("This project has changes in the working tree. GitHub builds the revision you commit and push.",
                           "此项目在工作树中有改动。GitHub 会构建你提交并推送的版本。"))
                    .font(.callout).foregroundStyle(.secondary)
            }
            if !repository.existingWorkflows.isEmpty {
                Text(words("Existing Pages Workflows", "现有 Pages 工作流")).font(.subheadline.weight(.semibold))
                ForEach(repository.existingWorkflows, id: \.self) { path in
                    Text(path).font(.system(.callout, design: .monospaced)).textSelection(.enabled)
                }
            }
        }
    }

    private func setupFields(_ repository: Publishing.Repository) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            heading(words("Publication Scope", "发布范围"))
            LabeledContent(words("Deployment Branch", "部署分支")) {
                TextField(words("Branch name", "分支名"), text: $state.branch)
                    .labelsHidden()
                    .onChange(of: state.branch) { _ in state.status = nil }
            }
            Picker(words("Sources", "文稿"), selection: $state.fileScope) {
                if canUseBook { Text(words("Whole Book", "整本书")).tag(false) }
                if let currentFile { Text(currentFile).tag(true) }
            }
            Toggle(words("Deploy automatically after pushes to this branch", "推送到此分支后自动部署"),
                   isOn: $state.deployOnPush)
            Text(words("Pull requests build a review artifact. You can also start a deployment manually on GitHub.",
                       "拉取请求会生成供审阅的网站成品。你也可以在 GitHub 上手动启动部署。"))
                .font(.callout).foregroundStyle(.secondary)
            if repository.branch == nil {
                Text(Publishing.Issue.detachedHead.localizedDescription).foregroundStyle(.secondary)
            }
        }
        .disabled(busy)
    }

    private func reviewSection(_ review: Review) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            heading(words("Review Before Writing", "写入前核对"))
            detail(words("Sources", "文稿"), review.plan.file ?? words("Whole Book", "整本书"))
            detail(words("Deployment", "部署方式"), review.plan.deployOnPush
                   ? words("Manual or after a push", "手动或在推送后部署")
                   : words("Manual on GitHub", "在 GitHub 上手动部署"))
            detail(words("Local byline", "本机署名"), review.inventory.author.isEmpty ? words("Anonymous", "匿名") : review.inventory.author)
            if review.inventory.authorSource == "git" {
                Text(words("Set the author in your book. A remote build may use a different Git identity.",
                           "署名取自本机 Git，远端构建可能不同。建议在书稿中写明作者。"))
            }
            if !review.inventory.included.isEmpty {
                DisclosureGroup(words("Full attachments (\(review.inventory.included.count))",
                                      "随站点发布的完整附件（\(review.inventory.included.count)）")) {
                    ForEach(review.inventory.included, id: \.file) { attachment in
                        Text(verbatim: attachment.file).frame(maxWidth: .infinity, alignment: .leading).textSelection(.enabled)
                    }
                }
            }
            if !review.chapters.isEmpty {
                DisclosureGroup(words("Chapters (\(review.chapters.count))", "章节（\(review.chapters.count)）")) {
                    ForEach(Array(review.chapters.enumerated()), id: \.offset) { _, path in
                        Text(path).frame(maxWidth: .infinity, alignment: .leading).textSelection(.enabled)
                    }
                }
                .font(.callout)
            }
            if review.issues.isEmpty {
                Label(words("The saved sources passed publication checks.", "已保存的文稿通过发布检查。"), systemImage: "checkmark.circle")
            } else {
                ForEach(Array(review.issues.enumerated()), id: \.offset) { _, issue in
                    Label((issue.file.map { $0 + " — " } ?? "") + issue.summary, systemImage: issue.severity == "error"
                          ? "exclamationmark.circle" : "exclamationmark.triangle")
                        .font(.callout)
                        .foregroundStyle(issue.severity == "error" ? Color.red : Color.orange)
                        .textSelection(.enabled)
                }
            }
            if review.plan.file == nil {
                Text(words("The workflow pins mdPress \(Publishing.buildVersion). Whole-book builds exclude managed notes folders. Select a Markdown file to publish it explicitly.",
                           "工作流固定使用 mdPress \(Publishing.buildVersion)。整本书构建会排除应用生成的笔记目录，如需发布其中的文稿，请单独选择该 Markdown 文件。"))
                    .font(.callout).foregroundStyle(.secondary)
            }
            Text(words("Review the sources and attachments in your commit. A Pages site can be public even when its source repository is private.",
                       "请核对提交中的文稿和附件。即使源仓库是私有的，Pages 网站仍可能公开。"))
                .font(.callout).foregroundStyle(.secondary)
            VStack(alignment: .leading, spacing: 8) {
                Text(words("New file", "新增文件") + "  " + Publishing.workflowPath)
                    .font(.system(.callout, design: .monospaced).weight(.semibold))
                ScrollView(.horizontal) {
                    Text(review.plan.workflow)
                        .font(.system(.caption, design: .monospaced))
                        .textSelection(.enabled)
                        .fixedSize(horizontal: true, vertical: true)
                }
            }
            .padding(12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(.quaternary.opacity(0.45), in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
        }
    }

    private func githubSection(_ remote: Publishing.Remote, repository: Publishing.Repository) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            heading(words("GitHub Pages Status", "GitHub Pages 状态"))
            HStack(spacing: 13) {
                Link(words("Pages Settings", "Pages 设置"), destination: remote.settingsURL)
                if state.saved != nil || repository.existingWorkflows.contains(Publishing.workflowPath) {
                    Link(words("Open Workflow", "打开工作流"), destination: remote.workflowURL)
                } else {
                    Link(words("Actions", "Actions"), destination: remote.actionsURL)
                }
                if let site = state.status?.site?.url {
                    Link(words("Open Site", "打开网站"), destination: site)
                }
                Spacer()
                Button(words("Refresh Status", "刷新状态")) { refreshStatus(remote, repository: repository) }
                    .disabled(busy)
            }
            if let status = state.status {
                if let site = status.site {
                    detail(words("Site Status", "网站状态"), siteLabel(site))
                }
                if let run = status.run {
                    let destination = remote.url.appendingPathComponent("actions/runs/\(run.id)")
                    Link(runLabel(run), destination: destination)
                }
                if status.site == nil && status.run == nil {
                    Text(words("No public site or workflow status was returned. Check GitHub in your browser for private details.",
                               "未返回公开的网站或工作流状态。私有仓库的详情可在浏览器中查看。"))
                        .font(.callout).foregroundStyle(.secondary)
                }
            }
            if state.saved != nil || !repository.existingWorkflows.isEmpty {
                VStack(alignment: .leading, spacing: 5) {
                    Text(words("1. In Pages Settings, choose GitHub Actions as the publishing source.",
                               "1. 在 Pages 设置中选择 GitHub Actions 作为发布来源。"))
                    if state.saved != nil || repository.existingWorkflows.contains(Publishing.workflowPath) {
                        Text(words("2. Commit the workflow and reviewed files, then push them to GitHub.",
                                   "2. 提交工作流与已核对的文件，并推送到 GitHub。"))
                        Text(words("3. Put the workflow on the default branch to enable manual runs. In Actions, choose the reviewed deployment branch.",
                                   "3. 将工作流放到默认分支以启用手动运行。在 Actions 中选择已核对的部署分支。"))
                    }
                }
                .font(.callout)
                .foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder
    private var footer: some View {
        HStack {
            if let saved = state.saved {
                Label(words("Workflow created locally", "已在本机创建工作流"), systemImage: "checkmark.circle")
                Spacer()
                Button(words("Show in Finder", "在访达中显示")) {
                    NSWorkspace.shared.activateFileViewerSelecting([saved])
                }
            } else if let review = state.review {
                Button(words("Edit Setup", "修改配置")) { state.review = nil }.disabled(busy)
                Spacer()
                Button(words("Create Workflow", "创建工作流")) { install(review) }
                    .buttonStyle(.borderedProminent)
                    .disabled(busy || review.hasErrors)
            } else {
                Spacer()
                Button(words("Review Workflow…", "核对工作流…"), action: review)
                    .buttonStyle(.borderedProminent)
                    .disabled(busy || remote == nil || state.repository?.branch == nil || selectedBranch.isEmpty
                              || state.repository?.existingWorkflows.isEmpty != true || !canUseBook && currentFile == nil)
            }
        }
        .padding(14)
    }

    private func heading(_ title: String) -> some View {
        Text(title).font(.headline).accessibilityAddTraits(.isHeader)
    }

    private func detail(_ label: String, _ value: String) -> some View {
        LabeledContent(label) {
            Text(value).foregroundStyle(.secondary).textSelection(.enabled)
        }
        .font(.callout)
    }

    private func siteLabel(_ site: GitHubPagesStatus.Site) -> String {
        if site.buildType == "legacy" { return words("Branch publishing is configured", "当前配置为从分支发布") }
        switch site.status {
        case "built": return words("Built", "已构建")
        case "building": return words("Building", "构建中")
        case "errored": return words("Build failed", "构建失败")
        default: return words("Configured", "已配置")
        }
    }

    private func runLabel(_ run: GitHubPagesStatus.Run) -> String {
        let title = run.event == "pull_request" ? words("Latest pull request preview", "最近的拉取请求预览")
            : words("Latest workflow run", "最近一次工作流")
        let status: String
        switch run.status {
        case "queued", "requested", "waiting", "pending":
            status = words("Waiting", "等待中")
        case "in_progress":
            status = words("Running", "运行中")
        case "completed":
            status = run.conclusion == "success" ? words("Succeeded", "成功")
                : run.conclusion ?? words("Completed", "已完成")
        default:
            return title
        }
        return "\(title) · \(status)"
    }

    private func inspect() {
        run(.inspect) {
            let repository = try await background { try Publishing.repository(in: project) }
            try Task.checkCancellation()
            state.repository = repository
            state.remoteID = repository.preferredRemote?.id ?? ""
            state.branch = repository.preferredRemote?.defaultBranch ?? repository.branch ?? ""
            state.review = nil
            state.saved = nil
            state.status = nil
        }
    }

    private func review() {
        guard let repository = state.repository, let remote else { return }
        let branch = selectedBranch
        let file = selectedFile
        let deployOnPush = state.deployOnPush
        run(.review) {
            let plan = try await background {
                try Publishing.prepare(repository: repository, remote: remote, branch: branch, file: file, deployOnPush: deployOnPush)
            }
            let inventory = try await state.engine.plan(book: project, file: file, formats: [.site], choices: ExportChoices())
            try Task.checkCancellation()
            state.review = Review(plan: plan, inventory: inventory)
        }
    }

    private func install(_ review: Review) {
        guard !review.hasErrors else { return }
        run(.install) {
            try await background { try Publishing.install(review.plan) }
            state.saved = review.plan.destination
        }
    }

    private func refreshStatus(_ remote: Publishing.Remote, repository: Publishing.Repository) {
        let branch = repository.existingWorkflows.isEmpty ? selectedBranch : nil
        let workflow = repository.existingWorkflows.first.map { ($0 as NSString).lastPathComponent } ?? Publishing.fileName
        run(.status) {
            let status = try await GitHubPagesStatus.load(remote: remote, branch: branch, workflow: workflow)
            try Task.checkCancellation()
            state.status = status
        }
    }

    private func run(_ operation: Operation, action: @escaping @MainActor () async throws -> Void) {
        guard !busy else { return }
        state.error = nil
        state.operation = operation
        state.task = Task {
            do { try await action() }
            catch where Task.isCancelled {}
            catch DesktopError.commandFailed(let details) { state.error = details }
            catch { state.error = error.localizedDescription }
            guard !Task.isCancelled else { return }
            state.operation = nil
            state.task = nil
        }
    }

    private func cancel() {
        state.task?.cancel()
        state.engine.cancel()
        state.task = nil
        state.operation = nil
    }

    private func background<Value: Sendable>(_ action: @escaping @Sendable () throws -> Value) async throws -> Value {
        let task = Task.detached(priority: .userInitiated, operation: action)
        return try await withTaskCancellationHandler { try await task.value } onCancel: { task.cancel() }
    }
}
