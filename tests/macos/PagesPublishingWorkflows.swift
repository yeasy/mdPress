import AppKit
import SwiftUI
import WebKit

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
        try verifyImageInsertion(scratch: scratch)
        try await verifyImagePaste(scratch: scratch)
        try await verifyOutsideChange(engine: engine, scratch: scratch)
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

    private static func verifyImageInsertion(scratch: URL) throws {
        let scratch = scratch.resolvingSymlinksInPath()
        let manager = FileManager.default
        let project = scratch.appendingPathComponent("image project")
        let chapter = project.appendingPathComponent("笔记/正文.md")
        let local = project.appendingPathComponent("插图 (一) #1.png")
        let external = scratch.appendingPathComponent("照片.png")
        let png = Data(base64Encoded: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")!
        try manager.createDirectory(at: chapter.deletingLastPathComponent(), withIntermediateDirectories: true)
        try "Unsaved edits are managed by the editor".write(to: chapter, atomically: true, encoding: .utf8)
        try png.write(to: local)
        try png.write(to: external)
        let snapshot = try FolderProjectSnapshot.scan(in: project)
        let destination = MarkdownImageInsertion.Destination(project: snapshot, document: "笔记/正文.md")
        precondition(MarkdownImageInsertion.canInsert([local, external]))
        precondition(!MarkdownImageInsertion.canInsert([chapter, local]))
        let broken = scratch.appendingPathComponent("broken.jpg")
        try Data("not an image".utf8).write(to: broken)
        precondition((try? destination.insert(.files([external, broken]))) == nil)
        precondition((try? destination.insert(.files(Array(repeating: external, count: 21)))) == nil)
        precondition(!manager.fileExists(atPath: chapter.deletingLastPathComponent().appendingPathComponent("images").path))
        let links = try destination.insert(.files([local, external]))
        precondition(links.count == 2 && links[0].path.hasPrefix("../"))
        let decoded = URLComponents(string: links[0].path)!.path
        precondition(snapshot.resolveLink(decoded, from: destination.document)?.relativePath == local.lastPathComponent)
        precondition(!links[0].path.contains("(") && !links[0].path.contains(" ") && !links[0].path.contains("#"))
        let dropped = try destination.insert(.files([external]))
        let pasted = try destination.insert(.clipboard(png.base64EncodedString()))
        precondition(links[1].path.hasPrefix("images/") && dropped[0].file == links[1].file && pasted[0].file == links[1].file)
        let kept = Data("different content".utf8)
        try kept.write(to: links[1].file)
        precondition((try? destination.insert(.files([external]))) == nil)
        let preserved = try Data(contentsOf: links[1].file)
        precondition(preserved == kept)
        let images = links[1].file.deletingLastPathComponent()
        try manager.moveItem(at: images, to: project.appendingPathComponent("preserved"))
        try manager.createSymbolicLink(at: images, withDestinationURL: scratch)
        precondition((try? destination.insert(.files([external]))) == nil)
        precondition(!manager.fileExists(atPath: scratch.appendingPathComponent(links[1].file.lastPathComponent).path))
    }

    /// Puts the live editor's page where the app would have it. Returns what
    /// takes it away again.
    private static func stageLiveEditor() throws -> () -> Void {
        let manager = FileManager.default
        let assets = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().appendingPathComponent("desktop/macos/live-preview")
        let page = Bundle.main.resourceURL!.appendingPathComponent("LivePreview", isDirectory: true)
        guard !manager.fileExists(atPath: page.path) else { return {} }
        try manager.createDirectory(at: page, withIntermediateDirectories: false)
        for name in ["index.html", "look.css", "alerts.css", "editor.css", "editor.bundle.js"] {
            try manager.copyItem(at: assets.appendingPathComponent(name), to: page.appendingPathComponent(name))
        }
        return { try? manager.removeItem(at: page) }
    }

    /// Another program saves the file open in the live editor. The editor
    /// takes in the change without being made anew or having unsaved text, and
    /// Undo still takes back only what was typed. Typing that crosses the
    /// change asks which version to keep.
    @MainActor
    private static func verifyOutsideChange(engine: URL, scratch: URL) async throws {
        let unstage = try stageLiveEditor()
        defer { unstage() }
        let root = scratch.resolvingSymlinksInPath().appendingPathComponent("outside")
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false)
        let chapter = root.appendingPathComponent("note.md")
        try "# Note\r\n\r\nFirst.\r\n\r\nLast.\r\n".write(to: chapter, atomically: true, encoding: .utf8)
        let session = FolderSession(root: root, state: nil, executable: engine,
                                    recoveryStorage: scratch.appendingPathComponent("outside-drafts"),
                                    recoveryOwner: .init(), autosaveEnabled: false) { _ in }
        defer { session.close() }
        await withCheckedContinuation { done in session.start { _ in done.resume() } }
        func wait(_ label: String, until condition: () async -> Bool) async throws {
            for _ in 0..<400 {
                if await condition() { return }
                try await Task.sleep(for: .milliseconds(20))
            }
            preconditionFailure("Timed out waiting for \(label)")
        }
        precondition(session.openFile(session.snapshot!.item(at: "note.md")!))
        try await wait("the draft") { session.markdownDraft != nil }
        let editor = LiveMarkdownEditor(text: session.markdownDraft!.liveText, sourceMode: false, search: nil, actions: session.liveActions,
                                        outlineDocumentID: "note.md",
                                        onChange: { session.updateLiveMarkdown($0) }, onSave: {}, onLink: { _ in },
                                        onCompositionChange: { session.setMarkdownComposition($0) },
                                        onLoadError: { preconditionFailure("Live editor failed") })
        let window = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: 700, height: 400),
                              styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.alphaValue = 0
        window.ignoresMouseEvents = true
        defer { window.close() }
        window.contentView = NSHostingView(rootView: editor)
        window.orderBack(nil)
        func editorView(_ view: NSView) -> FileDropWebView? {
            view as? FileDropWebView ?? view.subviews.lazy.compactMap { editorView($0) }.first
        }
        try await wait("the editor") { session.liveActions.isReady }
        let web = editorView(window.contentView!)!
        func run(_ script: String) async throws -> Any? { try await web.callAsyncJavaScript(script, arguments: [:], in: nil, contentWorld: .page) }
        func shown() async -> String? { (try? await run("return mdpressEditor.snapshot().text")) as? String }

        _ = try await run("return mdpressEditor.reveal({location: 7, length: 0})")
        let wrongFile = await session.liveActions.insertMarkdown("> Quote", in: "other.md", block: true)
        precondition(!wrongFile)
        let citation = KnowledgeCitation(sourceID: "1", path: "papers/notes.pdf", anchor: nil, page: 2, opening: "Quote")
        let reference = citation.localReference(label: "Notes · p. 2", from: "note.md")
        let inserted = await session.insertExcerpt("> Quote\n>\n> — " + reference, in: "note.md", stillOpen: { true })
        precondition(inserted)
        try await wait("a quote at the caret") {
            session.markdownDraft?.text == "# Note\r\n\r\n> Quote\r\n>\r\n> — \(reference)\r\n\r\nFirst.\r\n\r\nLast.\r\n"
        }
        try await wait("the local link points to the page, without the publication marker") {
            (try? await run("return document.querySelector('[data-link-target]')?.dataset.linkTarget")) as? String == "papers/notes.pdf#page=2"
        }
        _ = try await run("return mdpressEditor.editHistory('undo')")
        try await wait("one-step quote undo") { !session.hasActiveChanges }

        _ = try await run("return mdpressEditor.replaceRange({location: 13, length: 0}, ' Typed', {location: 19, length: 0})")
        try await wait("the typed words") { session.hasActiveChanges }
        precondition(session.saveMarkdown() && !session.hasActiveChanges)
        let revision = session.editorRevision
        // A missed snapshot on a clean document must not strand an external save.
        _ = try await run("""
            const snapshot = mdpressEditor.snapshot
            mdpressEditor.snapshot = () => {
                mdpressEditor.snapshot = snapshot
                return null
            }
            """)
        try "# Note\r\n\r\nFirst Typed.\r\n\r\nAdded outside.\r\n\r\nLast.\r\n".write(to: chapter, atomically: true, encoding: .utf8)
        session.fileDidChangeExternally(chapter)
        try await wait("the change from outside") { session.markdownDraft?.text.contains("Added outside.") == true }
        precondition(session.editorRevision == revision && !session.hasActiveChanges && !session.hasDiskConflict)
        let text = await shown()
        precondition(text == "# Note\n\nFirst Typed.\n\nAdded outside.\n\nLast.\n", "The editor shows \(text ?? "nothing")")
        let caret = try await run("return mdpressEditor.snapshot().caret") as? Int
        precondition(caret == 19, "The caret stays, not at \(caret ?? -1)")

        _ = try await run("return mdpressEditor.editHistory('undo')")
        try await wait("Undo") { session.markdownDraft?.text == "# Note\r\n\r\nFirst.\r\n\r\nAdded outside.\r\n\r\nLast.\r\n" }
        precondition(session.hasActiveChanges)
        // Type during the first read and fail both requests, regardless of
        // when WebKit delivers the change message relative to the replies.
        _ = try await run("""
            const snapshot = mdpressEditor.snapshot
            window.snapshotAttempts = 0
            mdpressEditor.snapshot = () => {
                if (++window.snapshotAttempts === 1) {
                    mdpressEditor.replaceRange({location: 0, length: 0}, 'X', {location: 1, length: 0})
                } else {
                    mdpressEditor.snapshot = snapshot
                }
                return null
            }
            """)
        try "Something else.\r\n".write(to: chapter, atomically: true, encoding: .utf8)
        session.fileDidChangeExternally(chapter)
        try await wait("the question which to keep") {
            session.hasDiskConflict && session.markdownDraft?.text.hasPrefix("X") == true
        }
        let attempts = try await run("return window.snapshotAttempts") as? Int
        precondition(attempts == 2)
        let draft = "X# Note\r\n\r\nFirst.\r\n\r\nAdded outside.\r\n\r\nLast.\r\n"
        precondition(session.hasActiveChanges && session.markdownDraft?.text == draft)
        let kept = await shown()
        precondition(kept == draft.replacingOccurrences(of: "\r\n", with: "\n"))
        let outside = try String(contentsOf: chapter, encoding: .utf8)
        precondition(outside == "Something else.\r\n")
        session.compareDiskChanges()
        try await wait("a comparison with the latest keystroke") { session.diskComparison?.draft == draft }
        precondition(session.diskComparison?.disk == outside)
    }

    /// Exercise the WebKit paste event, the native write and the editor's
    /// callback together. Keep the user's actual pasteboard untouched.
    @MainActor
    private static func verifyImagePaste(scratch: URL) async throws {
        NSApplication.shared.setActivationPolicy(.accessory)
        let manager = FileManager.default
        let unstage = try stageLiveEditor()
        defer { unstage() }
        let root = scratch.resolvingSymlinksInPath().appendingPathComponent("paste")
        try manager.createDirectory(at: root, withIntermediateDirectories: false)
        let chapter = root.appendingPathComponent("note.md")
        try "draft".write(to: chapter, atomically: true, encoding: .utf8)
        let project = try FolderProjectSnapshot.scan(in: root)
        let actions = LiveMarkdownEditorActions()
        var draft = "draft"
        let editor = LiveMarkdownEditor(text: draft, sourceMode: false, search: nil, actions: actions,
                                       onChange: { draft = $0 }, onSave: {}, onLink: { _ in },
                                       imageDestination: { .init(project: project, document: "note.md") },
                                       onLoadError: { preconditionFailure("Live editor failed to load") })
        let window = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: 700, height: 400),
                              styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.alphaValue = 0
        window.ignoresMouseEvents = true
        defer { window.close() }
        window.contentView = NSHostingView(rootView: editor)
        window.orderBack(nil)
        func editorView(_ view: NSView) -> FileDropWebView? {
            view as? FileDropWebView ?? view.subviews.lazy.compactMap { editorView($0) }.first
        }
        for _ in 0..<400 where !actions.isReady { try await Task.sleep(for: .milliseconds(25)) }
        guard actions.isReady, let web = editorView(window.contentView!) else { preconditionFailure("Missing editor") }
        let external = scratch.resolvingSymlinksInPath().appendingPathComponent("照片.png")
        let png = try Data(contentsOf: external)
        _ = try await web.callAsyncJavaScript("""
            const file = new File([Uint8Array.from(atob(data), c => c.charCodeAt(0))], "clip.png", {type:"image/png"});
            const paste = new Event("paste", {bubbles:true, cancelable:true});
            Object.defineProperty(paste, "clipboardData", {value:{files:[file]}});
            document.querySelector(".cm-content").dispatchEvent(paste);
            """, arguments: ["data": png.base64EncodedString()], in: nil, contentWorld: .page)
        for _ in 0..<200 where draft == "draft" { try await Task.sleep(for: .milliseconds(25)) }
        precondition(draft.contains("![](images/") && draft.contains("draft"))
        // The outer window must not claim the Finder gesture as a file-open
        // request. The editor should reuse the identical pasted image.
        precondition(!ReaderFileDrop.canOpenAny([external]))
        let pasted = draft
        guard let drop = web.imageDrop?([external]) else { preconditionFailure("Missing image drop handler") }
        drop(CGPoint(x: 8, y: 8))
        for _ in 0..<200 where draft == pasted { try await Task.sleep(for: .milliseconds(25)) }
        precondition(draft.contains("![照片](images/") && draft.contains(pasted))
        let copied = try manager.contentsOfDirectory(atPath: root.appendingPathComponent("images").path)
        precondition(copied.count == 1)
        let original = try String(contentsOf: chapter, encoding: .utf8)
        precondition(original == "draft")
        try draft.write(to: chapter, atomically: true, encoding: .utf8)
        let moved = scratch.appendingPathComponent("moved")
        try manager.moveItem(at: root, to: moved)
        let reopened = try FolderProjectSnapshot.scan(in: moved)
        let link = String(draft.components(separatedBy: "](")[1].prefix { $0 != ")" })
        precondition(reopened.resolveLink(link, from: "note.md") != nil)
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
        try await verifyPDFImport(engine: engine, scratch: scratch)
    }

    @MainActor
    private static func verifyPDFImport(engine: URL, scratch: URL) async throws {
        let source = scratch.appendingPathComponent("Order.pdf")
        var box = CGRect(x: 0, y: 0, width: 400, height: 500)
        guard let pdf = CGContext(source as CFURL, mediaBox: &box, nil) else { throw CocoaError(.fileWriteUnknown) }
        pdf.beginPDFPage(nil)
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = NSGraphicsContext(cgContext: pdf, flipped: false)
        for (index, text) in ["Batch reference: ALPHA-", "BETA-205", "Control: ALPHA-BETA-205"].enumerated() {
            (text as NSString).draw(at: CGPoint(x: 30, y: 440 - index * 18), withAttributes: [.font: NSFont.systemFont(ofSize: 14)])
        }
        NSGraphicsContext.restoreGraphicsState()
        pdf.endPDFPage()
        pdf.closePDF()

        let model = MarkdownImportView.Model(current: source)
        let dest = scratch.appendingPathComponent("order-import")
        model.start(to: dest, engine: engine) { _ in }
        await model.task?.value
        let files = try FileManager.default.contentsOfDirectory(at: dest, includingPropertiesForKeys: nil)
        guard let chapter = files.first(where: { $0.lastPathComponent.hasPrefix("01") && $0.pathExtension == "md" }) else {
            preconditionFailure(model.issue ?? "Missing imported PDF chapter")
        }
        let body = try String(contentsOf: chapter, encoding: .utf8)
        precondition(body.components(separatedBy: "ALPHA-BETA-205").count == 3, body)
        let lines = ["An auto", "matic", "process"].enumerated().map { index, word in
            PDFMarkdownImport.Line(text: word, page: 0, rect: CGRect(x: 30, y: index * 18, width: 200, height: 14),
                                   size: 14, bold: false, monospaced: false, continuesWord: index == 1)
        }
        precondition(PDFMarkdownImport.markdown(lines: lines, body: 14) == "An automatic process")
        precondition(PDFMarkdownImport.html(title: "Test", lines: lines, body: 14).contains("An automatic process"))
        for (left, right, expected) in [
            ("item-", "53", "item-53"), ("state-of-", "the-art", "state-of-the-art"),
            ("v2\u{2010}", "beta", "v2\u{2010}beta"), ("A\u{2011}", "B", "A\u{2011}B"),
            ("auto\u{00AD}", "matic", "automatic"), ("x -", "y", "x - y"),
            ("normal", "words", "normal words"), ("中", "文", "中文")
        ] {
            let joined = PDFMarkdownImport.join(left, right)
            precondition(joined == expected, "Expected \(expected), got \(joined)")
        }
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
