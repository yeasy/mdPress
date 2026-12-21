import Foundation

@main
struct PagesPublishingWorkflows {
    typealias Publishing = GitHubPagesPublishing

    @MainActor
    static func main() async throws {
        let engine = URL(fileURLWithPath: CommandLine.arguments[1])
        let files = FileManager.default
        let scratch = try DesktopExport.scratchFolder()
        defer { try? files.removeItem(at: scratch) }
        let repository = scratch.appendingPathComponent("repository", isDirectory: true)
        let project = repository.appendingPathComponent("书稿 author's guide", isDirectory: true)
        let template = scratch.appendingPathComponent("git-template", isDirectory: true)
        try files.createDirectory(at: project, withIntermediateDirectories: true)
        try files.createDirectory(at: template, withIntermediateDirectories: false)
        // Seed the temporary repository at init without editing any existing Git configuration.
        try """
        [remote "origin"]
            url = git@github.com:mdpress-fixture/example-book.git
            fetch = +refs/heads/*:refs/remotes/origin/*
        """.write(to: template.appendingPathComponent("config"), atomically: true, encoding: .utf8)
        try git(["init", "-q", "-b", "main", "--template=\(template.path)"], in: repository)
        try git(["symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/publication"], in: repository)
        try """
        book:
          title: Pages Fixture
          author: Tester
        chapters:
          - file: book.md
            title: Whole Book
        """.write(to: project.appendingPathComponent("book.yaml"), atomically: true, encoding: .utf8)
        try "# Whole Book\n\nBook scope only.".write(to: project.appendingPathComponent("book.md"), atomically: true, encoding: .utf8)
        let selected = "选定 author's note.md"
        try "# Selected Note\n\nSingle note scope.".write(to: project.appendingPathComponent(selected), atomically: true, encoding: .utf8)

        let state = try Publishing.repository(in: project)
        let remote = state.preferredRemote!
        precondition(state.root.path == repository.path && state.projectPath == "书稿 author's guide")
        precondition(state.branch == "main" && state.hasLocalChanges && remote.defaultBranch == "publication")
        precondition(remote.slug == "mdpress-fixture/example-book" && remote.settingsURL.path.hasSuffix("/settings/pages"))
        let https = Publishing.Remote.github(name: "https", address: "https://fake-secret@github.com/Owner/Repo.git")
        precondition(https?.url.absoluteString == "https://github.com/Owner/Repo")
        precondition(Publishing.Remote.github(name: "bad", address: "https://github.com.evil.test/Owner/Repo") == nil)

        let chosenBranch = "releases/book+pages"
        let plan = try Publishing.prepare(repository: state, remote: remote, branch: chosenBranch, file: selected, deployOnPush: false)
        precondition(plan.workflow.contains("branches: ['releases/book\\+pages']"))
        precondition(plan.workflow.contains("MDPRESS_PROJECT: '书稿 author''s guide'"))
        precondition(plan.workflow.contains("MDPRESS_FILE: '选定 author''s note.md'"))
        for invalid in ["main\njobs:", "feature/*", "${{github.actor}}"] {
            do {
                _ = try Publishing.prepare(repository: state, remote: remote, branch: invalid, file: selected, deployOnPush: false)
                preconditionFailure("An unsafe ref was accepted")
            } catch Publishing.Issue.invalidBranch {}
        }

        let preflight = try await ExportPreflight.check(engine: DesktopExport(executable: engine), project: project,
                                                        file: selected, pdf: false)
        precondition(preflight.isClear)
        precondition(!ExportPreflight(issues: [], pdfNeedsBrowser: true).isClear)
        precondition(PublishIssueLocation(file: "overview.md", line: 23).label == "overview.md:23")
        precondition(PublishIssueLocation(file: "overview.md", line: nil).label == "overview.md")
        try await verifyImport(engine: engine, scratch: scratch)
        try verifyBuild(plan, engine: engine, scratch: scratch)
        try verifyDeploymentGate(plan, scratch: scratch)

        let config = repository.appendingPathComponent(".git/config")
        let originalConfig = try Data(contentsOf: config)
        try git(["symbolic-ref", "HEAD", "refs/heads/different"], in: repository)
        do {
            try Publishing.install(plan)
            preconditionFailure("A workflow was installed after switching branches")
        } catch Publishing.Issue.contextChanged {}
        try git(["symbolic-ref", "HEAD", "refs/heads/main"], in: repository)

        try files.createDirectory(at: plan.destination.deletingLastPathComponent(), withIntermediateDirectories: true)
        try "existing workflow\n".write(to: plan.destination, atomically: true, encoding: .utf8)
        do {
            try Publishing.install(plan)
            preconditionFailure("An existing workflow was overwritten")
        } catch Publishing.Issue.existingWorkflow {}
        precondition(tryRead(plan.destination) == "existing workflow\n")
        try files.removeItem(at: plan.destination)

        // A symbolic link that appears after review cannot redirect the write.
        let workflows = plan.destination.deletingLastPathComponent()
        try files.removeItem(at: workflows)
        let other = scratch.appendingPathComponent("other", isDirectory: true)
        try files.createDirectory(at: other, withIntermediateDirectories: false)
        try files.createSymbolicLink(at: workflows, withDestinationURL: other)
        do {
            try Publishing.install(plan)
            preconditionFailure("Workflow write followed a symlink")
        } catch Publishing.Issue.unsafeDirectory {}
        precondition(!files.fileExists(atPath: other.appendingPathComponent(Publishing.fileName).path))
        try files.removeItem(at: workflows)
        try Publishing.install(plan)
        precondition(tryRead(plan.destination) == plan.workflow)
        let unchangedConfig = try Data(contentsOf: config)
        precondition(unchangedConfig == originalConfig)
        let installed = try Publishing.repository(in: project)
        precondition(installed.existingWorkflows == [Publishing.workflowPath])

        let settings = URLSessionConfiguration.ephemeral
        settings.protocolClasses = [PagesStatusFixture.self]
        let status = try await GitHubPagesStatus.load(remote: remote, branch: chosenBranch, using: settings)
        precondition(status.site?.url?.absoluteString == "https://book.example.test/" && status.run?.id == 42)
        let missing = Publishing.Remote.github(name: "origin", address: "git@github.com:mdpress-fixture/private.git")!
        let unavailable = try await GitHubPagesStatus.load(remote: missing, branch: nil, using: settings)
        precondition(unavailable.site == nil && unavailable.run == nil)
    }

    @MainActor
    private static func verifyImport(engine: URL, scratch: URL) async throws {
        let model = MarkdownImportView.Model(current: nil)
        model.addresses = "https://example.org/one\r\n\r\nhttp://\nhttps://example.org/two"
        precondition(!model.canImport && model.webInput.firstInvalidLine == 3)
        model.addresses = "https://example.org/one\n  \nhttp://example.org/two"
        precondition(model.canImport && model.webInput.urls.count == 2)
        model.addresses = String(repeating: "https://example.org/\n", count: 201)
        precondition(!model.canImport && model.addressIssue != nil)

        let source = scratch.appendingPathComponent("saved", isDirectory: true)
        try FileManager.default.createDirectory(at: source, withIntermediateDirectories: false)
        let png = Data(base64Encoded: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")!
        try png.write(to: source.appendingPathComponent("local.png"))
        try png.write(to: scratch.appendingPathComponent("outside.png"))
        let page = source.appendingPathComponent("article.html")
        try """
        <title>Saved article</title><article><p>Example</p>
        <img src="local.png" alt="local"><img src="../outside.png" alt="outside"></article>
        """.write(to: page, atomically: true, encoding: .utf8)
        model.mode = .file
        model.files = [page]
        model.start(to: scratch.appendingPathComponent("imported"), engine: engine) { _ in }
        await model.task?.value
        guard let result = model.result else { preconditionFailure(model.issue ?? "Import did not finish") }
        precondition(result.images == 1 && !result.warnings.isEmpty)
        model.mode = .web
        precondition(model.result == nil)
        model.result = result
        model.addresses = "https://example.org/another"
        precondition(model.result == nil && model.canImport)
        model.mode = .file
        model.result = result
        model.clear()
        precondition(model.result == nil && !model.canImport)
    }

    private static func verifyBuild(_ plan: Publishing.Plan, engine: URL, scratch: URL) throws {
        let bin = scratch.appendingPathComponent("bin", isDirectory: true)
        try FileManager.default.createDirectory(at: bin, withIntermediateDirectories: false)
        try FileManager.default.createSymbolicLink(at: bin.appendingPathComponent("mdpress"), withDestinationURL: engine)
        let environment = [
            "PATH": bin.path + ":/usr/bin:/bin", "RUNNER_TEMP": scratch.path,
            "GITHUB_WORKSPACE": plan.repository.root.path, "MDPRESS_PROJECT": plan.repository.projectPath,
            "MDPRESS_FILE": plan.file ?? ""
        ]
        let script = body(of: "Build site", in: plan.workflow)
        _ = try command("/bin/bash", ["-eo", "pipefail", "-c", script], in: scratch, environment: environment)
        let website = scratch.appendingPathComponent("mdpress-site")
        let index = tryRead(website.appendingPathComponent("index.html"))
        precondition(index.contains("Single note scope.") && !index.contains("Book scope only."))
        let projectLink = plan.repository.root.appendingPathComponent("linked-book")
        try FileManager.default.createSymbolicLink(at: projectLink, withDestinationURL: plan.repository.project)
        var linkedProject = environment
        linkedProject["MDPRESS_PROJECT"] = projectLink.lastPathComponent
        let skippedProject = try command("/bin/bash", ["-eo", "pipefail", "-c", script],
                                         in: scratch, environment: linkedProject, expectSuccess: false)
        precondition(skippedProject.contains("reviewed book folder"))
        let fileLink = plan.repository.project.appendingPathComponent("linked-note.md")
        try FileManager.default.createSymbolicLink(at: fileLink, withDestinationURL: plan.repository.project.appendingPathComponent(plan.file!))
        var linkedFile = environment
        linkedFile["MDPRESS_FILE"] = fileLink.lastPathComponent
        let skippedFile = try command("/bin/bash", ["-eo", "pipefail", "-c", script],
                                      in: scratch, environment: linkedFile, expectSuccess: false)
        precondition(skippedFile.contains("reviewed manuscript"))
        try FileManager.default.removeItem(at: fileLink)
        try FileManager.default.removeItem(at: website)
        var wholeBook = environment
        wholeBook["MDPRESS_FILE"] = ""
        _ = try command("/bin/bash", ["-eo", "pipefail", "-c", script], in: scratch, environment: wholeBook)
        precondition(tryRead(website.appendingPathComponent("index.html")).contains("Book scope only."))

        let privateNotes = plan.repository.project.appendingPathComponent("Reading Notes", isDirectory: true)
        try FileManager.default.createDirectory(at: privateNotes, withIntermediateDirectories: false)
        try Data().write(to: privateNotes.appendingPathComponent(".mdpress-reading-notes"))
        try "# Private note\n\nManaged note content.".write(to: privateNotes.appendingPathComponent("note.md"),
                                                          atomically: true, encoding: .utf8)
        try FileManager.default.removeItem(at: website)
        var explicitNote = environment
        explicitNote["MDPRESS_FILE"] = "Reading Notes/note.md"
        _ = try command("/bin/bash", ["-eo", "pipefail", "-c", script], in: scratch, environment: explicitNote)
        precondition(tryRead(website.appendingPathComponent("index.html")).contains("Managed note content."))
        var noteFolder = wholeBook
        noteFolder["MDPRESS_PROJECT"] = plan.repository.projectPath + "/Reading Notes"
        let blocked = try command("/bin/bash", ["-eo", "pipefail", "-c", script],
                                  in: scratch, environment: noteFolder, expectSuccess: false)
        precondition(blocked.contains("managed notes folder"))
        try FileManager.default.removeItem(at: website)

        // Unoutlined books stay publishable while the checkout contains working notes.
        let manifest = plan.repository.project.appendingPathComponent("book.yaml")
        let contents = try Data(contentsOf: manifest)
        try FileManager.default.removeItem(at: manifest)
        defer { try? contents.write(to: manifest) }
        _ = try command("/bin/bash", ["-eo", "pipefail", "-c", script], in: scratch, environment: wholeBook)
        precondition(tryRead(website.appendingPathComponent("index.html")).contains("Book scope only."))
        precondition(!FileManager.default.fileExists(atPath: privateNotes.path))
        let published = try FileManager.default.subpathsOfDirectory(atPath: website.path).filter { $0.hasSuffix(".html") }
        precondition(published.allSatisfy { !tryRead(website.appendingPathComponent($0)).contains("Managed note content.") })
    }

    private static func verifyDeploymentGate(_ plan: Publishing.Plan, scratch: URL) throws {
        let script = body(of: "Check reviewed deployment target", in: plan.workflow)
        let output = scratch.appendingPathComponent("runner-output")
        for (event, ref, repository, automatic, expected) in [
            ("workflow_dispatch", "refs/heads/" + plan.branch, plan.remote.slug.uppercased(), "false", true),
            ("workflow_dispatch", "refs/heads/" + plan.branch.uppercased(), plan.remote.slug, "false", false),
            ("push", "refs/heads/" + plan.branch, plan.remote.slug, "false", false),
            ("push", "refs/heads/" + plan.branch, plan.remote.slug, "true", true),
            ("pull_request", "refs/heads/" + plan.branch, plan.remote.slug, "true", false),
            ("workflow_dispatch", "refs/heads/" + plan.branch, "someone/fork", "false", false)
        ] {
            try Data().write(to: output)
            let environment = [
                "GITHUB_OUTPUT": output.path, "GITHUB_EVENT_NAME": event, "GITHUB_REF": ref,
                "GITHUB_REPOSITORY": repository, "MDPRESS_REPOSITORY": plan.remote.slug,
                "MDPRESS_REF": "refs/heads/" + plan.branch, "MDPRESS_DEPLOY_ON_PUSH": automatic
            ]
            _ = try command("/bin/bash", ["-eo", "pipefail", "-c", script], in: scratch, environment: environment)
            precondition(tryRead(output) == "deploy=\(expected)\n")
        }
    }

    private static func body(of step: String, in workflow: String) -> String {
        let rows = workflow.components(separatedBy: "\n")
        let begin = rows.firstIndex { $0 == "      - name: " + step }!
        let script = rows[(begin + 1)...].firstIndex { $0 == "        run: |" }! + 1
        return rows[script...].prefix { $0.hasPrefix("          ") }.map { String($0.dropFirst(10)) }.joined(separator: "\n")
    }

    private static func tryRead(_ file: URL) -> String { try! String(contentsOf: file, encoding: .utf8) }

    private static func git(_ arguments: [String], in directory: URL) throws {
        _ = try command("/usr/bin/git", arguments, in: directory)
    }

    private static func command(_ path: String, _ arguments: [String], in directory: URL,
                                environment: [String: String] = [:], expectSuccess: Bool = true) throws -> String {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: path)
        process.currentDirectoryURL = directory
        process.arguments = arguments
        process.environment = ProcessInfo.processInfo.environment.merging(environment) { _, replacement in replacement }
        let output = Pipe()
        process.standardOutput = output
        process.standardError = output
        try process.run()
        try? output.fileHandleForWriting.close()
        let text = String(decoding: output.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self)
        process.waitUntilExit()
        precondition((process.terminationStatus == 0) == expectSuccess, text)
        return text
    }
}

private final class PagesStatusFixture: URLProtocol {
    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func stopLoading() {}

    override func startLoading() {
        let url = request.url!
        precondition(url.host == "api.github.com" && request.httpMethod == "GET")
        precondition(request.value(forHTTPHeaderField: "Authorization") == nil)
        let status: Int
        let body: String
        if url.path.contains("/private/") {
            status = 404
            body = "{}"
        } else if url.path == "/repos/mdpress-fixture/example-book/pages" {
            status = 200
            body = #"{"status":"built","build_type":"workflow","html_url":"https://book.example.test/"}"#
        } else {
            precondition(url.path == "/repos/mdpress-fixture/example-book/actions/workflows/mdpress-pages.yml/runs")
            precondition(url.absoluteString.contains("branch=releases/book%2Bpages"))
            status = 200
            body = #"{"workflow_runs":[{"id":42,"status":"completed","conclusion":"success","event":"workflow_dispatch"}]}"#
        }
        let response = HTTPURLResponse(url: url, statusCode: status, httpVersion: "HTTP/1.1",
                                       headerFields: ["Content-Type": "application/json"])!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Data(body.utf8))
        client?.urlProtocolDidFinishLoading(self)
    }
}
