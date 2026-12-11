import Darwin
import Foundation

enum GitHubPagesPublishing {
    static let fileName = "mdpress-pages.yml"
    static let workflowPath = ".github/workflows/" + fileName
    static let buildVersion = "v0.15.0"

    struct Remote: Sendable, Hashable, Identifiable {
        let name: String
        let owner: String
        let repository: String
        let defaultBranch: String?

        var id: String { name }
        var slug: String { "\(owner)/\(repository)" }
        var url: URL { URL(string: "https://github.com/" + slug)! }
        var settingsURL: URL { url.appendingPathComponent("settings/pages") }
        var workflowURL: URL { url.appendingPathComponent("actions/workflows/" + fileName) }
        var actionsURL: URL { url.appendingPathComponent("actions") }

        static func github(name: String, address: String, defaultBranch: String? = nil) -> Self? {
            let path: String
            if address.hasPrefix("git@github.com:") {
                path = String(address.dropFirst("git@github.com:".count))
            } else {
                guard let parts = URLComponents(string: address), parts.query == nil, parts.fragment == nil else { return nil }
                let host = parts.host?.lowercased()
                let supported = (parts.scheme == "https" && host == "github.com" && (parts.port == nil || parts.port == 443))
                    || (parts.scheme == "ssh" && host == "github.com" && (parts.port == nil || parts.port == 22))
                    || (parts.scheme == "ssh" && host == "ssh.github.com" && parts.port == 443)
                guard supported, parts.path.hasPrefix("/") else { return nil }
                path = String(parts.path.dropFirst())
            }
            let pieces = path.split(separator: "/", omittingEmptySubsequences: false)
            guard pieces.count == 2 else { return nil }
            let repo = pieces[1].hasSuffix(".git") ? pieces[1].dropLast(4) : pieces[1]
            guard pieces[0].range(of: #"^[A-Za-z0-9][A-Za-z0-9-]{0,38}$"#, options: .regularExpression) != nil,
                  repo.range(of: #"^[A-Za-z0-9_.-]{1,100}$"#, options: .regularExpression) != nil,
                  repo != ".", repo != ".." else { return nil }
            return Self(name: name, owner: String(pieces[0]), repository: String(repo), defaultBranch: defaultBranch)
        }
    }

    struct Repository: Sendable {
        let root: URL
        let project: URL
        let projectPath: String
        let branch: String?
        let head: String?
        let remotes: [Remote]
        let existingWorkflows: [String]
        let hasLocalChanges: Bool
        fileprivate let identity: DirectoryIdentity

        var preferredRemote: Remote? { remotes.first { $0.name == "origin" } ?? remotes.first }
    }

    struct Plan: Sendable {
        let repository: Repository
        let remote: Remote
        let branch: String
        let file: String?
        let deployOnPush: Bool
        let workflow: String

        var destination: URL { repository.root.appendingPathComponent(workflowPath) }
    }

    enum Issue: LocalizedError {
        case gitUnavailable, repositoryMissing, remoteMissing, detachedHead, invalidBranch, invalidScope
        case existingWorkflow, unsafeDirectory, contextChanged, writeFailed

        var errorDescription: String? {
            switch self {
            case .gitUnavailable:
                words("Git is unavailable. Install the command-line tools and try again.", "Git 不可用，请安装命令行工具后重试。")
            case .repositoryMissing:
                words("Open a manuscript inside a Git working tree.", "请打开 Git 工作树中的书稿。")
            case .remoteMissing:
                words("Add a github.com remote to this Git repository, then check again.", "请先为此 Git 仓库添加 github.com 远程仓库，再重新检查。")
            case .detachedHead:
                words("Check out a local branch before creating the workflow.", "请先切换到本地分支，再创建工作流。")
            case .invalidBranch:
                words("Enter a valid Git branch name.", "请输入有效的 Git 分支名。")
            case .invalidScope:
                words("Choose a Markdown source inside the project with a path GitHub Actions can use.", "请选择项目内路径可用于 GitHub Actions 的 Markdown 文稿。")
            case .existingWorkflow:
                words("This repository already has a Pages workflow. Review it before setting up another.", "此仓库已有 Pages 工作流，请先检查现有配置。")
            case .unsafeDirectory:
                words("The workflow folder must be a real directory inside the repository.", "工作流目录必须是仓库内的实际目录。")
            case .contextChanged:
                words("The Git repository, branch, or remote changed. Review the setup again.", "Git 仓库、分支或远程仓库已变更，请重新核对发布配置。")
            case .writeFailed:
                words("Couldn’t create the workflow in this repository.", "无法在此仓库中创建工作流。")
            }
        }
    }

    static func repository(in directory: URL) throws -> Repository {
        let project = directory.resolvingSymlinksInPath().standardizedFileURL
        guard let rootPath = try git(["rev-parse", "--show-toplevel"], in: project), !rootPath.isEmpty else {
            throw Issue.repositoryMissing
        }
        let root = URL(fileURLWithPath: rootPath, isDirectory: true).resolvingSymlinksInPath().standardizedFileURL
        guard project.pathComponents.starts(with: root.pathComponents) else { throw Issue.repositoryMissing }
        let projectPath = project.path == root.path ? "." : project.pathComponents.dropFirst(root.pathComponents.count).joined(separator: "/")
        guard safePath(projectPath) else { throw Issue.invalidScope }
        let branch = try git(["symbolic-ref", "--quiet", "HEAD"], in: root).flatMap {
            $0.hasPrefix("refs/heads/") ? String($0.dropFirst("refs/heads/".count)) : nil
        }
        let head = try git(["rev-parse", "--verify", "HEAD"], in: root)
        let names = try git(["remote"], in: root) ?? ""
        let remotes = try names.split(separator: "\n").compactMap { name -> Remote? in
            guard !name.hasPrefix("-"), let address = try git(["remote", "get-url", "--push", String(name)], in: root) else {
                return nil
            }
            let prefix = "refs/remotes/\(name)/"
            let symbolic = try git(["symbolic-ref", "--quiet", prefix + "HEAD"], in: root)
            let defaultBranch = symbolic.flatMap { $0.hasPrefix(prefix) ? String($0.dropFirst(prefix.count)) : nil }
            return Remote.github(name: String(name), address: address, defaultBranch: defaultBranch)
        }
        let changes = try git(["status", "--porcelain", "--untracked-files=normal", "--", projectPath], in: root) ?? ""
        return Repository(root: root, project: project, projectPath: projectPath, branch: branch, head: head, remotes: remotes,
                          existingWorkflows: try existingWorkflows(in: root), hasLocalChanges: !changes.isEmpty,
                          identity: try directoryIdentity(at: root))
    }

    static func prepare(repository: Repository, remote: Remote, branch: String, file: String?,
                        deployOnPush: Bool) throws -> Plan {
        guard repository.remotes.contains(remote) else { throw Issue.remoteMissing }
        guard repository.branch != nil else { throw Issue.detachedHead }
        guard repository.existingWorkflows.isEmpty else { throw Issue.existingWorkflow }
        guard !branch.isEmpty, !branch.hasPrefix("-"), !branch.contains("${{"), !branch.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains),
              try git(["check-ref-format", "refs/heads/" + branch], in: repository.root) != nil else { throw Issue.invalidBranch }
        if let file {
            guard safePath(file), file != "." else { throw Issue.invalidScope }
            let source = repository.project.appendingPathComponent(file)
            guard source.resolvingSymlinksInPath().path == source.path,
                  ["md", "markdown"].contains(source.pathExtension.lowercased()),
                  (try? source.resourceValues(forKeys: [.isRegularFileKey]).isRegularFile) == true else { throw Issue.invalidScope }
        }
        return Plan(repository: repository, remote: remote, branch: branch, file: file, deployOnPush: deployOnPush,
                    workflow: workflow(projectPath: repository.projectPath, remote: remote, branch: branch,
                                       file: file, deployOnPush: deployOnPush))
    }

    static func install(_ plan: Plan) throws {
        try Task.checkCancellation()
        let fresh = try repository(in: plan.repository.project)
        guard fresh.root == plan.repository.root, fresh.identity == plan.repository.identity,
              fresh.branch == plan.repository.branch, fresh.head == plan.repository.head,
              fresh.remotes.contains(plan.remote) else { throw Issue.contextChanged }
        let reviewed = try prepare(repository: fresh, remote: plan.remote, branch: plan.branch, file: plan.file,
                                   deployOnPush: plan.deployOnPush)
        guard reviewed.workflow == plan.workflow else { throw Issue.contextChanged }
        try openWorkflows(in: fresh.root, identity: fresh.identity) { directory in
            let temporary = ".mdpress-pages-" + UUID().uuidString
            let file = openat(directory, temporary, O_CREAT | O_EXCL | O_WRONLY | O_NOFOLLOW | O_CLOEXEC, 0o644)
            guard file >= 0 else { throw Issue.writeFailed }
            defer { unlinkat(directory, temporary, 0) }
            let handle = FileHandle(fileDescriptor: file, closeOnDealloc: true)
            try handle.write(contentsOf: Data(plan.workflow.utf8))
            try handle.close()
            try Task.checkCancellation()
            guard renameatx_np(directory, temporary, directory, fileName, UInt32(RENAME_EXCL)) == 0 else {
                throw errno == EEXIST ? Issue.existingWorkflow : Issue.writeFailed
            }
        }
    }

    private static func safePath(_ path: String) -> Bool {
        guard !path.isEmpty, !path.contains("${{"), !path.contains("\\"),
              !path.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains) else { return false }
        return path == "." || path.split(separator: "/", omittingEmptySubsequences: false)
            .allSatisfy { !$0.isEmpty && $0 != "." && $0 != ".." }
    }

    private static func git(_ arguments: [String], in directory: URL) throws -> String? {
        try Task.checkCancellation()
        let git = URL(fileURLWithPath: "/usr/bin/git")
        guard FileManager.default.isExecutableFile(atPath: git.path) else { throw Issue.gitUnavailable }
        let process = Process()
        process.executableURL = git
        process.currentDirectoryURL = directory
        process.arguments = ["--no-optional-locks", "--literal-pathspecs", "-c", "core.fsmonitor=false"] + arguments
        var environment = ProcessInfo.processInfo.environment.filter { !$0.key.hasPrefix("GIT_") }
        environment["GIT_TERMINAL_PROMPT"] = "0"
        environment["LC_ALL"] = "C"
        process.environment = environment
        let output = Pipe()
        process.standardOutput = output
        process.standardInput = FileHandle.nullDevice
        process.standardError = FileHandle.nullDevice
        do { try process.run() } catch { throw Issue.gitUnavailable }
        try? output.fileHandleForWriting.close()
        let reader = output.fileHandleForReading
        defer {
            if process.isRunning { process.terminate() }
            process.waitUntilExit()
            try? reader.close()
        }
        var data = Data()
        while let chunk = try reader.read(upToCount: 16_384), !chunk.isEmpty {
            guard data.count + chunk.count <= 1_048_576 else { throw Issue.repositoryMissing }
            data.append(chunk)
            try Task.checkCancellation()
        }
        process.waitUntilExit()
        guard process.terminationStatus == 0, let text = String(data: data, encoding: .utf8) else { return nil }
        return text.hasSuffix("\n") ? String(text.dropLast()) : text
    }

    private static func existingWorkflows(in root: URL) throws -> [String] {
        let files = FileManager.default
        let github = root.appendingPathComponent(".github", isDirectory: true)
        let workflows = github.appendingPathComponent("workflows", isDirectory: true)
        for directory in [github, workflows] {
            var entry = stat()
            if lstat(directory.path, &entry) == 0 {
                guard entry.st_mode & S_IFMT == S_IFDIR else { throw Issue.unsafeDirectory }
            } else if errno == ENOENT {
                return []
            } else {
                throw Issue.unsafeDirectory
            }
        }
        return try files.contentsOfDirectory(atPath: workflows.path).sorted().filter { name in
            if name.caseInsensitiveCompare(fileName) == .orderedSame { return true }
            let url = workflows.appendingPathComponent(name)
            guard ["yaml", "yml"].contains(url.pathExtension.lowercased()) else { return false }
            var entry = stat()
            guard lstat(url.path, &entry) == 0, entry.st_mode & S_IFMT == S_IFREG, entry.st_size <= 512 * 1024,
                  let text = try? String(contentsOf: url, encoding: .utf8) else { return false }
            return text.localizedCaseInsensitiveContains("actions/deploy-pages@")
        }.map { ".github/workflows/" + $0 }
    }

    fileprivate struct DirectoryIdentity: Equatable, Sendable {
        let device: dev_t
        let inode: ino_t
    }

    private static func directoryIdentity(at root: URL) throws -> DirectoryIdentity {
        var entry = stat()
        guard lstat(root.path, &entry) == 0, entry.st_mode & S_IFMT == S_IFDIR else { throw Issue.unsafeDirectory }
        return DirectoryIdentity(device: entry.st_dev, inode: entry.st_ino)
    }

    private static func openWorkflows(in root: URL, identity: DirectoryIdentity, write: (Int32) throws -> Void) throws {
        // Resolve macOS path aliases (such as /var), then reject symlinks at each component.
        guard let absolute = realpath(root.path, nil) else { throw Issue.unsafeDirectory }
        defer { free(absolute) }
        let path = String(cString: absolute)
        let flags = O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC
        var directory = open("/", flags)
        guard directory >= 0 else { throw Issue.unsafeDirectory }
        defer { close(directory) }
        for component in path.split(separator: "/") {
            let child = openat(directory, String(component), flags)
            guard child >= 0 else { throw Issue.unsafeDirectory }
            close(directory)
            directory = child
        }
        var entry = stat()
        guard fstat(directory, &entry) == 0, DirectoryIdentity(device: entry.st_dev, inode: entry.st_ino) == identity else {
            throw Issue.contextChanged
        }
        for name in [".github", "workflows"] {
            if mkdirat(directory, name, 0o755) != 0 && errno != EEXIST { throw Issue.writeFailed }
            let child = openat(directory, name, flags)
            guard child >= 0 else { throw Issue.unsafeDirectory }
            close(directory)
            directory = child
        }
        try write(directory)
    }

    private static func workflow(projectPath: String, remote: Remote, branch: String, file: String?, deployOnPush: Bool) -> String {
        func quote(_ value: String) -> String { "'" + value.replacingOccurrences(of: "'", with: "''") + "'" }
        let branchPattern = branch.reduce(into: "") { pattern, character in
            if "*?[]+!".contains(character) { pattern.append("\\") }
            pattern.append(character)
        }
        return #"""
        # Generated by mdPress. Review before committing and pushing to GitHub.
        name: Publish mdPress site

        on:
          push:
            branches: [\#(quote(branchPattern))]
          pull_request:
            branches: [\#(quote(branchPattern))]
          workflow_dispatch:

        permissions:
          contents: read

        concurrency:
          group: mdpress-pages-${{ github.ref }}
          cancel-in-progress: true

        jobs:
          build:
            runs-on: ubuntu-24.04
            timeout-minutes: 20
            outputs:
              deploy: ${{ steps.target.outputs.deploy }}
            env:
              MDPRESS_PROJECT: \#(quote(projectPath))
              MDPRESS_FILE: \#(quote(file ?? ""))
              MDPRESS_REPOSITORY: \#(quote(remote.slug.lowercased()))
              MDPRESS_REF: \#(quote("refs/heads/" + branch))
              MDPRESS_DEPLOY_ON_PUSH: \#(quote(deployOnPush ? "true" : "false"))
            steps:
              - name: Check out sources
                uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
                with:
                  persist-credentials: false
              - name: Set up Go
                uses: actions/setup-go@b7ad1dad31e06c5925ef5d2fc7ad053ef454303e # v7.0.0
                with:
                  go-version: '~1.26.12'
                  cache: false
              - name: Install mdPress
                run: go install github.com/yeasy/mdpress@\#(buildVersion)
              - name: Build site
                shell: bash
                run: |
                  workspace=$(cd "$GITHUB_WORKSPACE" && pwd -P)
                  project="$workspace"
                  if [[ "$MDPRESS_PROJECT" != "." ]]; then
                    project="$workspace/$MDPRESS_PROJECT"
                  fi
                  if [[ "$(cd "$project" && pwd -P)" != "$project" ]]; then
                    echo "::error::The reviewed book folder changed or is a symbolic link."
                    exit 1
                  fi
                  args=(--format site --output "$RUNNER_TEMP/mdpress-site" --no-plugins)
                  if [[ -n "$MDPRESS_FILE" ]]; then
                    source="$project/$MDPRESS_FILE"
                    directory="${source%/*}"
                    if [[ ! -f "$source" || -L "$source" || "$(cd "$directory" && pwd -P)" != "$directory" ]]; then
                      echo "::error::The reviewed manuscript changed or is a symbolic link."
                      exit 1
                    fi
                    args+=(--file "$MDPRESS_FILE")
                  else
                    # This release predates exclusion of managed notes from discovery.
                    # Keep those folders outside the checked-out book for this build.
                    markers=$(mktemp "$RUNNER_TEMP/mdpress-markers.XXXXXX")
                    find "$project" -name .git -prune -o -type f \
                      \( -name .mdpress-reading-notes -o -name .mdpress-organized \) -print0 > "$markers"
                    while IFS= read -r -d '' marker; do
                      folder="${marker%/*}"
                      if [[ "$folder" == "$project" ]]; then
                        echo "::error::This is a managed notes folder. Publish a selected manuscript from it."
                        exit 1
                      fi
                      if [[ -d "$folder" ]]; then
                        quarantine=$(mktemp -d "$RUNNER_TEMP/mdpress-notes.XXXXXX")
                        mv -- "$folder" "$quarantine/notes"
                      fi
                    done < "$markers"
                    mdpress validate -- "$project"
                  fi
                  mdpress build "${args[@]}" -- "$project"
              - name: Upload review artifact
                uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7.0.2
                with:
                  name: mdpress-site-preview
                  path: ${{ runner.temp }}/mdpress-site
                  if-no-files-found: error
              - name: Check reviewed deployment target
                id: target
                shell: bash
                run: |
                  deploy=false
                  repository=$(printf '%s' "$GITHUB_REPOSITORY" | tr '[:upper:]' '[:lower:]')
                  if [[ "$repository" == "$MDPRESS_REPOSITORY" && "$GITHUB_REF" == "$MDPRESS_REF" ]]; then
                    if [[ "$GITHUB_EVENT_NAME" == workflow_dispatch || ( "$GITHUB_EVENT_NAME" == push && "$MDPRESS_DEPLOY_ON_PUSH" == true ) ]]; then
                      deploy=true
                    fi
                  fi
                  echo "deploy=$deploy" >> "$GITHUB_OUTPUT"
              - name: Upload Pages artifact
                if: steps.target.outputs.deploy == 'true'
                uses: actions/upload-pages-artifact@7b1f4a764d45c48632c6b24a0339c27f5614fb0b # v4
                with:
                  path: ${{ runner.temp }}/mdpress-site

          deploy:
            if: needs.build.outputs.deploy == 'true'
            needs: build
            runs-on: ubuntu-24.04
            permissions:
              pages: write
              id-token: write
            environment:
              name: github-pages
              url: ${{ steps.deployment.outputs.page_url }}
            steps:
              - name: Deploy to GitHub Pages
                id: deployment
                uses: actions/deploy-pages@d6db90164ac5ed86f2b6aed7e0febac5b3c0c03e # v4
        """# + "\n"
    }
}
