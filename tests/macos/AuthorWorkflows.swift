import Combine
import Foundation

@main
struct AuthorWorkflows {
    @MainActor
    static func verifyRecentBookLabels(in root: URL) throws {
        let suite = "io.github.yeasy.mdpress.open-recent.tests.\(UUID())"
        let defaults = UserDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        let history = ReadingHistory(defaults: defaults)

        func record(_ path: String) throws -> RecentBook {
            let folder = root.appendingPathComponent(path, isDirectory: true)
            try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            return history.recordOpening(folder)
        }

        let published = try record("Published/Drafts/Guide")
        let working = try record("Working/Drafts/Guide")
        let moved = try record("Reviews/Guide")
        let unique = try record("Drafts/Notes")
        let books = history.books

        precondition(published.reopenLabel(among: books) == "Guide (Published/Drafts)")
        precondition(working.reopenLabel(among: books) == "Guide (Working/Drafts)")
        precondition(moved.reopenLabel(among: books) == "Guide (Reviews)")
        precondition(unique.distinguishingLocation(among: books) == nil)
        precondition(unique.reopenLabel(among: books) == "Notes")
        precondition(Set(books.map { $0.reopenLabel(among: books) }).count == books.count)
        precondition(history.resolve(published) != history.resolve(working))
    }

    @MainActor
    static func main() async throws {
        let draft = UntitledMarkdown()
        let fallback = UntitledMarkdown.title + ".md"
        for (text, expected) in [
            ("", fallback), ("Private paragraph\n\n## Section", fallback),
            ("---\ntitle: ignored\n---\n\n```md\n# Example\n```\n\n# **新书** / 春天: 序言 {#intro}", "新书 春天 序言.md"),
            ("# 读书笔记\r\n\r\n正文", "读书笔记.md"),
            ("My Notes.md\n===========", "My Notes.md"),
            ("# ../.hidden: test?*", "hidden test.md"), ("# .../...", fallback),
        ] {
            draft.contents.text = text
            precondition(draft.suggestedFilename == expected && draft.contents.text == text)
        }
        draft.contents.text = "# " + String(repeating: "🌱", count: 150)
        precondition(draft.suggestedFilename == String(repeating: "🌱", count: 45) + ".md")

        await verifyUntitledMarkdownWorkflow()
        try await verifyUntitledLivePreviewWorkflow()
        let files = FileManager.default
        let root = try DesktopExport.scratchFolder()
        defer { try? files.removeItem(at: root) }
        let original = root.appendingPathComponent("笔记.md")
        let other = root.appendingPathComponent("笔记 2.md")
        try Data("original".utf8).write(to: original)
        try Data("other".utf8).write(to: other)
        draft.contents.text = "# 笔记"
        let suggested = UntitledMarkdown.availableFilename(draft.suggestedFilename, in: root)
        precondition(suggested == "笔记 3.md")
        let destination = root.appendingPathComponent(suggested)
        try Data("late arrival".utf8).write(to: destination)
        do {
            try draft.contents.saveNew(to: destination)
            preconditionFailure("A suggestion must never authorize replacing a file")
        } catch let error as CocoaError where error.code == .fileWriteFileExists {}
        let kept = try String(contentsOf: destination, encoding: .utf8)
        precondition(kept == "late arrival" && draft.contents.isDirty && draft.contents.text == "# 笔记")
        for file in [original, other, destination] { try files.removeItem(at: file) }

        try await verifyWelcomeHistoryScroll(in: root.appendingPathComponent("welcome", isDirectory: true))
        try verifyRecentBookLabels(in: root.appendingPathComponent("recent", isDirectory: true))
        try verifyQuickOpen(in: root)
        // NLTokenizer can yield both "6.6.2" and its nested "6.2" in Chinese prose.
        let entry = [["f": "cache.html", "t": "显存管理", "x": "6.6.2 节讲解了 KV Cache 的显存管理。显存管理是指分配和回收显存。"]]
        try JSONSerialization.data(withJSONObject: entry).write(to: root.appendingPathComponent("search-index.json"))
        let map = try BookKnowledgeMap.build(in: root)
        precondition(map.concepts.first { $0.id == "concept:显存管理" }?.sources.contains {
            $0.excerpt.contains("6.6.2")
        } == true)

        let executable = URL(fileURLWithPath: CommandLine.arguments[1])
        let engine = DesktopExport(executable: executable)
        let headings = "---\ntitle: Example\n---\n\n# Title {#custom}\n\n## 重复\n\n## 重复\n"
        let customLine = try await engine.headingLine("custom", in: headings)
        let repeatedLine = try await engine.headingLine("重复-2", in: headings)
        let missingLine = try await engine.headingLine("missing", in: headings)
        precondition(customLine == 5 && repeatedLine == 9 && missingLine == nil)
        try await verifyKnowledgeMap(in: root, engine: engine)
        for name in ["mkdocs.yml", "mkdocs.yaml"] {
            let mkdocs = root.appendingPathComponent(name)
            try "site_name: Docs".write(to: mkdocs, atomically: true, encoding: .utf8)
            let candidate = try FolderProjectSnapshot.scan(in: root).bookCandidate
            precondition(candidate == .book)
            try files.removeItem(at: mkdocs)
        }
        let manuscript = root.appendingPathComponent("My 书稿", isDirectory: true)
        let first = try await engine.createManuscript(at: manuscript)
        precondition(first.lastPathComponent == "preface.md" && files.fileExists(atPath: first.path))
        let example = try FolderProjectSnapshot.scan(in: manuscript)
        try await verifyFirstExport(in: manuscript)
        try await verifyExportProtection(in: root, engine: engine)
        try await verifyRootLanguageExport(in: root, executable: executable)
        let chapter = "chapter02/README.md"
        let copy = ManuscriptSelection(project: example, chapter: chapter)
        precondition(copy?.folder == example.root && copy?.file == chapter)
        precondition(ManuscriptSelection(project: example, chapter: "../other.md") == nil)
        precondition(ManuscriptSelection(project: example, chapter: "book.yaml") == nil)
        let blank = root.appendingPathComponent("Blank Manuscript", isDirectory: true)
        let blankChapter = try await engine.createManuscript(at: blank, fromSample: false)
        let blankSnapshot = try FolderProjectSnapshot.scan(in: blank)
        precondition(blankChapter.lastPathComponent == "chapter.md" && blankSnapshot.bookCandidate == .book)
        precondition(Set(blankSnapshot.files.map(\.relativePath)) == ["book.yaml", "chapter.md"])
        let blankText = try String(contentsOf: blankChapter, encoding: .utf8)
        precondition(blankText.split(whereSeparator: \.isNewline).count == 1 && blankText.hasPrefix("# "))
        let languages = blank.appendingPathComponent("LANGS.md")
        try "* [English](en/)\n".write(to: languages, atomically: true, encoding: .utf8)
        let multilingual = try FolderProjectSnapshot.scan(in: blank)
        precondition(multilingual.bookCandidate == .multilingual)
        try "---\nsource: ai-answer\n---\n# Notes".write(to: languages, atomically: true, encoding: .utf8)
        let withNotes = try FolderProjectSnapshot.scan(in: blank)
        precondition(withNotes.bookCandidate == .book)
        let blankPreview = try await engine.makePreview(book: blank)
        try files.removeItem(at: languages)
        defer { try? files.removeItem(at: blankPreview.deletingLastPathComponent()) }
        precondition(files.fileExists(atPath: blankPreview.appendingPathComponent("chapter.html").path))
        precondition(QuickOpenResult.chapters(in: blankPreview).contains { $0.f == "chapter.html" && $0.s == "chapter.md" })
        try await verifyNewBookChapter(in: blank, engine: engine)
        try "Edited manually".write(to: first, atomically: true, encoding: .utf8)
        do {
            _ = try await engine.createManuscript(at: manuscript)
            preconditionFailure("Creation replaced an existing manuscript")
        } catch DesktopError.websiteDestinationExists {}
        let edited = try String(contentsOf: first, encoding: .utf8)
        precondition(edited == "Edited manually")

        let csv = manuscript.appendingPathComponent("inventory.csv")
        try "Item,Tag\nDock,NP9006".write(to: csv, atomically: true, encoding: .utf8)
        try "Code\tItem\nZX802\tCamera".write(to: manuscript.appendingPathComponent("archive.TSV"),
                                            atomically: true, encoding: .utf8)
        let oversized = String(repeating: "a", count: 1024 * 1024 + 1) + "UNINDEXED"
        try oversized.write(to: manuscript.appendingPathComponent("large.csv"), atomically: true, encoding: .utf8)
        let index = try FolderProjectIndex.build(for: FolderProjectSnapshot.scan(in: manuscript))
        let hits = index.search("NP9006")
        precondition(hits.count == 1 && hits[0].item.kind == .table && hits[0].excerpt == "Dock,NP9006")
        precondition(index.search("ZX802").first?.item.name == "archive.TSV")
        precondition(index.isPartial && index.search("UNINDEXED").isEmpty)

        try "# Lecture\n\n[Table](inventory.csv)".write(to: first, atomically: true, encoding: .utf8)
        try "# Other\n\nPrivate draft marker".write(to: manuscript.appendingPathComponent("private.md"),
                                                     atomically: true, encoding: .utf8)
        let plan = try await engine.plan(book: manuscript, file: nil, formats: [.html], choices: ExportChoices())
        precondition(plan.authorSource == "example" && plan.unlisted.contains("private.md"))
        precondition(plan.included.map(\.file) == ["inventory.csv"])
        var choices = ExportChoices(byline: .anonymous, attachments: .references)
        let revised = try await engine.plan(book: manuscript, file: nil, formats: [.html], choices: choices)
        precondition(revised.included.isEmpty && revised.author.isEmpty)
        let changes = ExportPlan.Record(revised).changes(since: ExportPlan.Record(plan))
        precondition(changes.count == 2 && changes.contains { $0.contains("inventory.csv") })
        let reviewedOutput = root.appendingPathComponent("Reviewed.html")
        let approval = DesktopExport.Approval(choices: choices, digest: revised.digest, strict: true)
        try await engine.export(book: manuscript, format: .html, to: reviewedOutput, approval: approval)
        let reviewed = try String(contentsOf: reviewedOutput, encoding: .utf8)
        precondition(reviewed.contains("Table") && !reviewed.contains("data:text/csv;base64,") && !reviewed.contains("Private draft marker"))
        choices.byline = .custom
        choices.name = "A. Writer"
        let changed = DesktopExport.Approval(choices: choices, digest: revised.digest, strict: true)
        do {
            try await engine.export(book: manuscript, format: .html, to: reviewedOutput, approval: changed)
            preconditionFailure("An unreviewed byline was published")
        } catch DesktopError.commandFailed {}
        let retained = try String(contentsOf: reviewedOutput, encoding: .utf8)
        precondition(retained == reviewed)
        let output = root.appendingPathComponent("Lecture.html")
        try await engine.export(book: manuscript, file: "preface.md", format: .html, to: output)
        let html = try String(contentsOf: output, encoding: .utf8)
        precondition(html.contains("Lecture") && html.contains("data:text/csv;base64,") && !html.contains("Private draft marker"))

        // Finder and the open panel resolve a single file to the same isolated export.
        let markdown = manuscript.appendingPathComponent("Release Notes.MARKDOWN")
        try "# Release Notes".write(to: markdown, atomically: true, encoding: .utf8)
        precondition(ManuscriptSelection(markdown)?.file == markdown.lastPathComponent)
        precondition(ManuscriptSelection(markdown)?.folder.standardizedFileURL == manuscript.standardizedFileURL)
        precondition(ManuscriptSelection(manuscript)?.folder == manuscript)
        precondition(ManuscriptSelection(manuscript.appendingPathComponent("inventory.csv")) == nil)
        precondition(ManuscriptSelection(manuscript.appendingPathComponent("missing.md")) == nil)

        let collection = ExportCollection(parent: root, name: "交流 v1.2", formats: [.epub, .site, .html])
        precondition(!files.fileExists(atPath: collection.directory.path))
        let expected = collection.formats.map { collection.entry($0) }
        try await engine.export(book: manuscript, file: "preface.md", collection: collection)
        precondition(expected.allSatisfy { files.fileExists(atPath: $0.path) })
        let page = try String(contentsOf: collection.entry(.site), encoding: .utf8)
        precondition(page.contains("Lecture") && !page.contains("Private draft marker"))
        do {
            try await engine.export(book: manuscript, file: "preface.md", collection: collection)
            preconditionFailure("An export replaced an existing collection")
        } catch DesktopError.websiteDestinationExists {}
        let next = ExportCollection(parent: root, name: collection.name, formats: Set(collection.formats))
        precondition(next.directory != collection.directory)

        try verifyMarkdownEditing(in: root)
        try await verifyChapterRecovery(in: root, executable: executable)
        try await verifyDraftDuringRescan(in: root, executable: executable)
        try await verifyMarkdownAutosave(in: root, executable: executable)
        try await verifyTypingPublishesDirtyChangesOnly(in: root, executable: executable)
        try await verifySameSourceChanges(in: root, executable: executable)
        try await verifyVersionHistory(in: root, executable: executable)
        try await verifyInlineRecoveryHandoff(in: root, executable: executable)
    }

    @MainActor
    private static func verifyChapterRecovery(in root: URL, executable: URL) async throws {
        let project = root.appendingPathComponent("Open chapters", isDirectory: true)
        let storage = root.appendingPathComponent("Chapter recovery", isDirectory: true)
        try FileManager.default.createDirectory(at: project, withIntermediateDirectories: true)
        let first = project.appendingPathComponent("first.md")
        let second = project.appendingPathComponent("second.md")
        try "First".write(to: first, atomically: true, encoding: .utf8)
        try "Second".write(to: second, atomically: true, encoding: .utf8)
        for (path, text) in [("parts/third.md", "Third"), ("parts/near.png", "1"), ("near.png", "2"), ("Image/far.png", "3")] {
            let file = project.appendingPathComponent(path)
            try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
            try text.write(to: file, atomically: true, encoding: .utf8)
        }
        var state = FolderResumeState()
        let session = FolderSession(root: project, state: nil, executable: executable, recoveryStorage: storage,
                                    autosaveEnabled: false) { state = $0 }
        await withCheckedContinuation { done in session.start { _ in done.resume() } }
        let firstChapter = session.snapshot!.item(at: "first.md")!
        let secondChapter = session.snapshot!.item(at: "second.md")!
        precondition(session.openFile(firstChapter, sourceMode: true))
        try await waitForDraft(session, "First")
        precondition(session.showsMarkdownSource)
        session.updateMarkdown("First draft")
        session.rememberCaret(5, for: firstChapter.id)
        precondition(session.openFile(secondChapter))
        try await waitForDraft(session, "Second")
        precondition(session.isChapterDirty(firstChapter.id))
        session.updateMarkdown("Second draft")
        session.close()

        let reopened = FolderSession(root: project, state: state, executable: executable, recoveryStorage: storage,
                                     autosaveEnabled: false) { _ in }
        await withCheckedContinuation { done in reopened.start { _ in done.resume() } }
        precondition(reopened.markdownDraft == nil && reopened.hasUnsavedMarkdown && reopened.openChapters.count == 2)
        let onDisk = try String(contentsOf: first, encoding: .utf8)
        precondition(onDisk == "First")
        precondition(reopened.openFile(firstChapter))
        try await waitForDraft(reopened, "First draft")
        precondition(reopened.filePosition?.editorCaret == 5)
        precondition(reopened.saveAllMarkdown() && !reopened.hasUnsavedMarkdown)
        let savedFirst = try String(contentsOf: first, encoding: .utf8)
        let savedSecond = try String(contentsOf: second, encoding: .utf8)
        precondition(savedFirst == "First draft" && savedSecond == "Second draft")
        // An image is looked for beside the chapter, then from the book's folder.
        precondition(reopened.openFile(reopened.snapshot!.item(at: "parts/third.md")!))
        try await waitForDraft(reopened, "Third")
        precondition(reopened.resolveLiveImage("near.png")?.path.hasSuffix("/parts/near.png") == true)
        precondition(reopened.resolveLiveImage("Image/far.png")?.path.hasSuffix("/Open chapters/Image/far.png") == true)
        precondition(reopened.resolveLiveImage("Image/none.png") == nil && reopened.resolveLiveImage("../../far.png") == nil)
        reopened.close()
    }

    @MainActor
    private static func verifyDraftDuringRescan(in root: URL, executable: URL) async throws {
        let project = root.appendingPathComponent("Draft during rescan")
        let storage = root.appendingPathComponent("Rescan recovery")
        try FileManager.default.createDirectory(at: project, withIntermediateDirectories: true)
        let source = project.appendingPathComponent("chapter.md")
        try "Original".write(to: source, atomically: true, encoding: .utf8)
        try "Other".write(to: project.appendingPathComponent("other.md"), atomically: true, encoding: .utf8)
        let recovery = MarkdownDraftRecovery(root: project, storage: storage)
        let session = FolderSession(root: project, state: nil, executable: executable, recoveryStorage: storage,
                                    autosaveEnabled: false) { _ in }
        defer { session.close() }
        await withCheckedContinuation { done in session.start { _ in done.resume() } }
        let chapter = session.snapshot!.item(at: "chapter.md")!
        let other = session.snapshot!.item(at: "other.md")!
        precondition(session.openFile(chapter))
        try await waitForDraft(session, "Original")

        // The draft exists only in memory when the source first disappears.
        session.updateMarkdown("My unsaved edit")
        try FileManager.default.removeItem(at: source)
        session.fileDidChangeExternally(source)
        await withCheckedContinuation { done in session.start { _ in done.resume() } }
        try await waitForAutosave { session.diskVersionMissing }
        precondition(session.openChapters.map(\.id) == [chapter.id] && session.hasUnsavedMarkdown)
        precondition(!session.saveAllMarkdown() && session.hasActiveChanges)
        precondition(!FileManager.default.fileExists(atPath: source.path))

        // The path is absent from the snapshot until another scan completes.
        try "Original".write(to: source, atomically: true, encoding: .utf8)
        session.fileDidChangeExternally(source)
        try await waitForAutosave { !session.hasDiskConflict && !session.diskVersionMissing }
        session.setAutosaveEnabled(true)
        let flushed = await session.flushAutosave()
        precondition(flushed && session.markdownDraft?.text == "My unsaved edit" && session.hasActiveChanges)
        precondition((try? String(contentsOf: source, encoding: .utf8)) == "Original")
        try await waitForAutosave { recovery.loadOwn(chapter.id)?.text == "My unsaved edit" }

        // Switching away and back immediately after undo must not revive the old recovery file.
        session.updateMarkdown("Original")
        precondition(session.openFile(other))
        try await waitForDraft(session, "Other")
        precondition(session.openFile(chapter))
        try await waitForDraft(session, "Original")
        precondition(!session.hasUnsavedMarkdown)
        try await waitForAutosave { !recovery.hasOwnDraft(chapter.id) }
        session.updateMarkdown("A new edit")
        let saved = await session.flushAutosave()
        precondition(saved && !session.hasActiveChanges)
        precondition((try? String(contentsOf: source, encoding: .utf8)) == "A new edit")

        // Another tab saves the same draft while this chapter is parked.
        // Reopening the now-clean chapter must resume autosave for new edits.
        session.updateMarkdown("Shared edit")
        try "Different edit".write(to: source, atomically: true, encoding: .utf8)
        session.fileDidChangeExternally(source)
        try await waitForAutosave { session.hasDiskConflict }
        precondition(session.openFile(other))
        try await waitForDraft(session, "Other")
        try "Shared edit".write(to: source, atomically: true, encoding: .utf8)
        session.fileDidChangeExternally(source)
        precondition(session.openFile(chapter))
        try await waitForDraft(session, "Shared edit")
        precondition(!session.hasDiskConflict && !session.hasActiveChanges && session.markdownEditorIssue == nil)
        session.updateMarkdown("After resolving the conflict")
        let resumed = await session.flushAutosave()
        precondition(resumed && !session.hasActiveChanges)
        precondition((try? String(contentsOf: source, encoding: .utf8)) == "After resolving the conflict")
    }

    /// The whole window observes the folder session, so typed text must not
    /// republish it: only the first edit and an undo back to the saved text
    /// change what most views show. The word count follows `edits` instead.
    @MainActor
    private static func verifyTypingPublishesDirtyChangesOnly(in root: URL, executable: URL) async throws {
        let project = root.appendingPathComponent("Typing")
        let storage = root.appendingPathComponent("Typing recovery")
        try FileManager.default.createDirectory(at: project, withIntermediateDirectories: true)
        try "Saved".write(to: project.appendingPathComponent("chapter.md"), atomically: true, encoding: .utf8)
        let session = FolderSession(root: project, state: nil, executable: executable, recoveryStorage: storage,
                                    autosaveEnabled: false) { _ in }
        await withCheckedContinuation { done in session.start { _ in done.resume() } }
        precondition(session.openFile(session.snapshot!.item(at: "chapter.md")!))
        try await waitForDraft(session, "Saved")

        var published = 0
        var edits = 0
        let folderChanges = session.objectWillChange.sink { published += 1 }
        let editChanges = session.edits.objectWillChange.sink { edits += 1 }
        defer { folderChanges.cancel(); editChanges.cancel() }
        let typed = (1...40).map { "Saved" + String(repeating: "x", count: $0) }
        for text in typed { session.updateLiveMarkdown(text) }
        precondition(published == 1, "typing republished the folder session \(published) times")
        precondition(edits == typed.count && session.markdownDraft?.text == typed.last && session.hasActiveChanges)
        session.updateMarkdown("Saved")
        precondition(published == 2 && !session.hasActiveChanges, "undoing to the saved text must publish once")
        session.updateMarkdown("Saved!")
        precondition(published == 3 && session.isChapterDirty("chapter.md"))
        precondition(session.saveMarkdown() && published > 3 && !session.hasActiveChanges)
        session.close()
    }

    @MainActor
    private static func verifyMarkdownAutosave(in root: URL, executable: URL) async throws {
        let project = root.appendingPathComponent("Autosave")
        let storage = root.appendingPathComponent("Autosave recovery")
        try FileManager.default.createDirectory(at: project, withIntermediateDirectories: true)
        let first = project.appendingPathComponent("first.md")
        let second = project.appendingPathComponent("second.md")
        try "First".write(to: first, atomically: true, encoding: .utf8)
        try "Second".write(to: second, atomically: true, encoding: .utf8)
        let session = FolderSession(root: project, state: nil, executable: executable, recoveryStorage: storage) { _ in }
        var writes = 0
        var automaticWrites = 0
        session.onMarkdownSaved = { _, _ in writes += 1 }
        session.onAutomaticSave = { automaticWrites += 1 }
        let recovery = MarkdownDraftRecovery(root: project, storage: storage)
        await withCheckedContinuation { done in session.start { _ in done.resume() } }
        let firstChapter = session.snapshot!.item(at: "first.md")!
        let secondChapter = session.snapshot!.item(at: "second.md")!
        func disk(_ file: URL) -> String? { try? String(contentsOf: file, encoding: .utf8) }

        precondition(session.autosaveEnabled && session.openFile(firstChapter))
        try await waitForDraft(session, "First")
        session.updateLiveMarkdown("First edit")
        session.updateLiveMarkdown("Latest edit")
        precondition(disk(first) == "First")
        try await waitForAutosave { disk(first) == "Latest edit" && !session.hasActiveChanges }
        precondition(writes == 1 && automaticWrites == 1 && !recovery.contains(firstChapter.id))

        session.updateMarkdown("Before composition")
        session.setMarkdownComposition(true)
        session.updateMarkdown("Uncommitted input method text")
        try await Task.sleep(for: .milliseconds(900))
        precondition(disk(first) == "Latest edit" && writes == 1)
        let synchronizedDuringComposition = await session.flushAutosave()
        precondition(!synchronizedDuringComposition)
        session.updateMarkdown("Committed input")
        session.setMarkdownComposition(false)
        try await waitForAutosave { disk(first) == "Committed input" && !session.hasActiveChanges }

        session.updateMarkdown("Manual mode edit")
        session.setAutosaveEnabled(false)
        try await Task.sleep(for: .milliseconds(900))
        let synchronizedDuringManualMode = await session.flushAutosave()
        precondition(synchronizedDuringManualMode && disk(first) == "Committed input" && session.hasActiveChanges)
        precondition(session.saveAllMarkdown() && disk(first) == "Manual mode edit")
        precondition(automaticWrites == 2)

        session.setAutosaveEnabled(true)
        session.updateMarkdown("Save before switching")
        precondition(session.openFile(secondChapter))
        try await waitForDraft(session, "Second")
        precondition(disk(first) == "Save before switching" && !session.isChapterDirty(firstChapter.id))

        session.updateMarkdown("Draft that conflicts")
        try "External revision".write(to: second, atomically: true, encoding: .utf8)
        try await waitForAutosave { session.hasDiskConflict }
        precondition(disk(second) == "External revision" && session.hasActiveChanges && automaticWrites == 3)
        try "Second".write(to: second, atomically: true, encoding: .utf8)
        session.updateMarkdown("Continue editing the paused draft")
        try await Task.sleep(for: .milliseconds(900))
        precondition(disk(second) == "Second" && recovery.load(secondChapter.id)?.text == "Continue editing the paused draft")
        precondition(session.saveMarkdown() && !session.hasDiskConflict)
        session.updateMarkdown("Automatic saving resumed")
        try await waitForAutosave { disk(second) == "Automatic saving resumed" && !session.hasActiveChanges }

        session.updateMarkdown("Save before closing")
        precondition(session.finishEditing() && disk(second) == "Save before closing")
        session.close()
    }

    @MainActor
    private static func verifySameSourceChanges(in root: URL, executable: URL) async throws {
        let project = root.appendingPathComponent("Shared chapters")
        let storage = root.appendingPathComponent("Shared chapter recovery")
        try FileManager.default.createDirectory(at: project, withIntermediateDirectories: true)
        let source = project.appendingPathComponent("first.md")
        let other = project.appendingPathComponent("second.md")
        try "First".write(to: source, atomically: true, encoding: .utf8)
        try "Second".write(to: other, atomically: true, encoding: .utf8)

        let receiverOwner = MarkdownDraftRecovery.Owner(allowsAutomaticRecovery: false)
        let sender = FolderSession(root: project, state: nil, executable: executable, recoveryStorage: storage,
                                   recoveryOwner: .init(), autosaveEnabled: false) { _ in }
        let receiver = FolderSession(root: project, state: nil, executable: executable, recoveryStorage: storage,
                                     recoveryOwner: receiverOwner, autosaveEnabled: false) { _ in }
        defer { sender.close(); receiver.close() }
        await withCheckedContinuation { done in sender.start { _ in done.resume() } }
        await withCheckedContinuation { done in receiver.start { _ in done.resume() } }
        let first = receiver.snapshot!.item(at: "first.md")!
        let second = receiver.snapshot!.item(at: "second.md")!
        sender.onMarkdownSaved = { source, revision in
            precondition(revision != nil)
            receiver.sourceDidSave(source, revision: revision)
        }

        precondition(sender.openFile(first) && receiver.openFile(first, sourceMode: true))
        try await waitForDraft(sender, "First")
        try await waitForDraft(receiver, "First")
        receiver.rememberCaret(3, for: first.id)
        receiver.rememberLiveScroll(0.4, for: first.id)
        var inlineDraft = try MarkdownDraft(contentsOf: source.resolvingSymlinksInPath())
        inlineDraft.text = "Inline draft"
        let ownRecovery = MarkdownDraftRecovery(root: project, storage: storage, owner: receiverOwner)
        try ownRecovery.write(inlineDraft, for: first.id)

        sender.updateMarkdown("Saved in another tab")
        precondition(sender.saveMarkdown())
        try await waitForDraft(receiver, "Saved in another tab")
        precondition(receiver.showsMarkdownSource && receiver.filePosition?.editorCaret == 3 &&
                     receiver.filePosition?.liveScroll == 0.4 && ownRecovery.load(first.id)?.text == "Inline draft")
        try ownRecovery.remove(first.id)

        // With nothing unsaved, a change from outside simply replaces the open version.
        try "Saved outside mdPress".write(to: source, atomically: true, encoding: .utf8)
        receiver.fileDidChangeExternally(source)
        try await waitForDraft(receiver, "Saved outside mdPress")
        precondition(!receiver.hasDiskConflict && !receiver.hasActiveChanges)
        let changes = MarkdownSourceDiffView.changes(from: "First\nSecond", to: "First\nUpdated")
        precondition(changes == [
            .init(line: 2, text: "Second", added: false),
            .init(line: 2, text: "Updated", added: true),
        ])
        precondition(receiver.showsMarkdownSource && receiver.filePosition?.editorCaret == 3)

        try "A known app revision".write(to: source, atomically: true, encoding: .utf8)
        let revision = ReaderSourceMonitor.Revision.read(at: source.resolvingSymlinksInPath())
        precondition(revision != nil)
        receiver.sourceDidSave(source, revision: revision)
        try "Replaced externally before reconciliation".write(to: source, atomically: true, encoding: .utf8)
        try await waitForDraft(receiver, "Replaced externally before reconciliation")
        precondition(!receiver.hasDiskConflict)

        receiver.updateMarkdown("Parked independent draft")
        precondition(receiver.openFile(second))
        try await waitForDraft(receiver, "Second")
        sender.fileDidChangeExternally(source)
        try await waitForDraft(sender, "Replaced externally before reconciliation")
        precondition(!sender.hasDiskConflict)
        sender.updateMarkdown("A more recent tab save")
        precondition(sender.saveMarkdown() && receiver.isChapterDirty(first.id))
        precondition(receiver.openFile(first))
        try await waitForDraft(receiver, "Parked independent draft")
        precondition(receiver.hasDiskConflict)
        receiver.setAutosaveEnabled(true)
        try await Task.sleep(for: .milliseconds(900))
        precondition((try? String(contentsOf: source, encoding: .utf8)) == "A more recent tab save")

        receiver.compareDiskChanges()
        try await waitForAutosave { receiver.diskComparison != nil }
        let outdated = receiver.diskComparison!
        try "Changed again before confirmation".write(to: source, atomically: true, encoding: .utf8)
        await receiver.resolveDiskChanges(outdated, overwrite: true)
        precondition((try? String(contentsOf: source, encoding: .utf8)) == "Changed again before confirmation" &&
                     receiver.diskComparison?.disk == "Changed again before confirmation" &&
                     receiver.diskComparison?.requiresReview == true && receiver.hasActiveChanges)
        await receiver.resolveDiskChanges(receiver.diskComparison!, overwrite: true)
        precondition((try? String(contentsOf: source, encoding: .utf8)) == "Parked independent draft" &&
                     !receiver.hasDiskConflict && !receiver.hasActiveChanges)

        for text in ["First recoverable draft", "Second recoverable draft"] {
            let inactiveRecovery = MarkdownDraftRecovery(root: project, storage: storage, owner: .init())
            var draft = try MarkdownDraft(contentsOf: source.resolvingSymlinksInPath())
            draft.text = text
            try inactiveRecovery.write(draft, for: first.id)
        }
        receiver.refreshRecoverableDrafts()
        precondition(receiver.recoverableDrafts.count == 2)
        await receiver.recoverDraft(receiver.recoverableDrafts[0])
        let recovered = receiver.markdownDraft?.text
        precondition(recovered != nil && receiver.hasActiveChanges && receiver.recoverableDrafts.count == 1)
        let remaining = receiver.recoverableDrafts[0]
        await receiver.recoverDraft(remaining)
        precondition(receiver.markdownDraft?.text == recovered && receiver.recoverableDrafts.count == 1)
        precondition(receiver.saveMarkdown())
        await receiver.recoverDraft(remaining)
        precondition(receiver.markdownDraft?.text != recovered && receiver.hasActiveChanges &&
                     receiver.hasDiskConflict && receiver.recoverableDrafts.isEmpty)

        // Keep My Changes writes the draft over the version on disk.
        let kept = receiver.markdownDraft!.text
        receiver.keepDraftOverDisk()
        try await waitForAutosave { !receiver.hasDiskConflict }
        precondition((try? String(contentsOf: source, encoding: .utf8)) == kept && !receiver.hasActiveChanges)

        // Use the Version on Disk drops the draft for the file changed outside mdPress.
        receiver.updateMarkdown("Draft to drop")
        try "Outside wins".write(to: source, atomically: true, encoding: .utf8)
        receiver.fileDidChangeExternally(source)
        try await waitForAutosave { receiver.hasDiskConflict }
        precondition(!receiver.diskVersionMissing && receiver.hasActiveChanges)
        receiver.useDiskVersion()
        try await waitForDraft(receiver, "Outside wins")
        precondition(!receiver.hasDiskConflict && !receiver.hasActiveChanges)

        // A file renamed outside mdPress is followed to its new name once the folder is read again.
        let moved = project.appendingPathComponent("first renamed.md")
        try FileManager.default.moveItem(at: source, to: moved)
        receiver.fileDidChangeExternally(source)
        try await waitForAutosave { receiver.hasDiskConflict && receiver.diskVersionMissing }
        await withCheckedContinuation { done in receiver.start { _ in done.resume() } }
        try await waitForAutosave { receiver.selected?.id == "first renamed.md" }
        try await waitForDraft(receiver, "Outside wins")
        precondition(!receiver.hasDiskConflict && receiver.openChapters.map(\.id).contains("first renamed.md") &&
                     !receiver.openChapters.map(\.id).contains("first.md"))
    }

    @MainActor
    private static func verifyInlineRecoveryHandoff(in root: URL, executable: URL) async throws {
        let project = root.appendingPathComponent("Inline recovery handoff")
        let storage = root.appendingPathComponent("Inline handoff recovery")
        try FileManager.default.createDirectory(at: project, withIntermediateDirectories: true)
        let source = project.appendingPathComponent("first.md")
        let other = project.appendingPathComponent("second.md")
        try "First".write(to: source, atomically: true, encoding: .utf8)
        try "Second".write(to: other, atomically: true, encoding: .utf8)

        let owner = MarkdownDraftRecovery.Owner(allowsAutomaticRecovery: false)
        let recovery = MarkdownDraftRecovery(root: project, storage: storage, owner: owner)
        let session = FolderSession(root: project, state: nil, executable: executable, recoveryStorage: storage,
                                    recoveryOwner: owner, autosaveEnabled: false) { _ in }
        defer { session.close() }
        await withCheckedContinuation { done in session.start { _ in done.resume() } }
        let first = session.snapshot!.item(at: "first.md")!
        let second = session.snapshot!.item(at: "second.md")!
        func keepInlineDraft(_ text: String) throws {
            var draft = try MarkdownDraft(contentsOf: source.resolvingSymlinksInPath())
            draft.text = text
            try recovery.write(draft, for: first.id)
            session.keptInlineDraft(first.id)
        }

        try keepInlineDraft("Saved before opening the source")
        precondition(session.selected == nil && session.hasUnsavedMarkdown)
        precondition(session.saveAllMarkdown() && !recovery.hasOwnDraft(first.id))
        precondition(session.openFile(first))
        try await waitForDraft(session, "Saved before opening the source")
        precondition(session.openFile(second))
        try await waitForDraft(session, "Second")
        try keepInlineDraft("Parked chapter inline draft")
        precondition(session.currentText(of: first.id) == "Parked chapter inline draft" && session.isChapterDirty(first.id))
        precondition(session.openFile(first, editing: true))
        try await waitForDraft(session, "Parked chapter inline draft")
        precondition(session.hasActiveChanges && recovery.loadOwn(first.id)?.text == "Parked chapter inline draft")
        precondition(session.saveMarkdown())

        try keepInlineDraft("Current chapter inline draft")
        precondition(session.currentText(of: first.id) == "Current chapter inline draft" && session.hasUnsavedMarkdown)
        precondition(session.openFile(first, editing: true))
        try await waitForDraft(session, "Current chapter inline draft")
        precondition(session.hasActiveChanges && recovery.loadOwn(first.id)?.text == "Current chapter inline draft")
        precondition(session.saveMarkdown())

        try keepInlineDraft("Inline draft recovered by restoring the file")
        session.restoreFile()
        try await waitForDraft(session, "Inline draft recovered by restoring the file")
        precondition(session.hasActiveChanges && recovery.loadOwn(first.id)?.text == session.markdownDraft?.text)
        precondition(session.saveMarkdown())

        // A kept passage is newer than the clean editor left behind by the reader.
        try keepInlineDraft("Keep this version")
        precondition(session.currentText(of: first.id) == "Keep this version" && recovery.hasOwnDraft(first.id))
        precondition(session.finishEditing(), "Do not ask a second time after Keep Draft")
        let directory = root.appendingPathComponent("Inline history")
        defer { LocalHistory.shared = nil }
        LocalHistory.shared = LocalHistory(directory: directory, isEnabled: { false })
        let unsafe = await session.restoreVersion("Earlier", of: first.id)
        precondition(!unsafe && recovery.loadOwn(first.id)?.text == "Keep this version")
        let history = LocalHistory(directory: directory, isEnabled: { true })
        LocalHistory.shared = history
        let restored = await session.restoreVersion("Earlier", of: first.id)
        precondition(restored && session.markdownDraft?.text == "Earlier" && !recovery.hasOwnDraft(first.id))
        precondition(history.versions(of: source).contains { history.text(of: $0) == "Keep this version" })
        try keepInlineDraft("Kept for Save All")
        precondition(session.saveAllMarkdown() && !session.hasUnsavedMarkdown)
        let saved = try String(contentsOf: source, encoding: .utf8)
        precondition(saved == "Kept for Save All" && session.markdownDraft?.text == saved)

        // A return to a file which wasn't being watched must check its disk version.
        try "From elsewhere".write(to: source, atomically: true, encoding: .utf8)
        precondition(session.openFile(first, editing: true))
        try await waitForDraft(session, "From elsewhere")
        session.updateMarkdown("Don't drop this draft")
        try "From elsewhere again".write(to: source, atomically: true, encoding: .utf8)
        session.restoreFile()
        try await waitForAutosave { session.hasDiskConflict }
        precondition(session.markdownDraft?.text == "Don't drop this draft")
    }

    @MainActor
    private static func waitForAutosave(_ condition: () -> Bool) async throws {
        let deadline = ContinuousClock.now + .seconds(4)
        while !condition() {
            precondition(ContinuousClock.now < deadline, "Autosave did not reach the expected state")
            try await Task.sleep(for: .milliseconds(25))
        }
    }

    @MainActor
    private static func waitForDraft(_ session: FolderSession, _ text: String) async throws {
        let clock = ContinuousClock()
        let deadline = clock.now + .seconds(3)
        while session.markdownDraft?.text != text {
            precondition(clock.now < deadline, "A chapter draft was not ready")
            try await Task.sleep(for: .milliseconds(10))
        }
    }

    /// Versions are kept for files changed by other apps, open or not, and for
    /// what a conflict or a restore throws away.
    @MainActor
    private static func verifyVersionHistory(in root: URL, executable: URL) async throws {
        let project = root.appendingPathComponent("Version history")
        try FileManager.default.createDirectory(at: project, withIntermediateDirectories: true)
        let open = project.appendingPathComponent("open.md"), closed = project.appendingPathComponent("closed.md")
        func write(_ text: String, to file: URL) throws { try text.write(to: file, atomically: true, encoding: .utf8) }
        try write("Open", to: open)
        try write("Closed", to: closed)
        let history = LocalHistory(directory: root.appendingPathComponent("Kept versions"), isEnabled: { true })
        LocalHistory.shared = history
        defer { LocalHistory.shared = nil }
        let session = FolderSession(root: project, state: nil, executable: executable,
                                    recoveryStorage: root.appendingPathComponent("Version recovery"), autosaveEnabled: false) { _ in }
        defer { session.close() }
        func texts(_ file: URL) -> [String] { history.versions(of: file).map { history.text(of: $0)! } }
        func waitFor(_ file: URL, _ expected: [String]) async throws {
            let deadline = ContinuousClock.now + .seconds(20)
            while texts(file) != expected {
                precondition(ContinuousClock.now < deadline, "\(file.lastPathComponent) kept \(texts(file)), not \(expected)")
                try await Task.sleep(for: .milliseconds(20))
            }
        }
        await withCheckedContinuation { done in session.start { _ in done.resume() } }
        while session.index == nil { try await Task.sleep(for: .milliseconds(10)) }
        precondition(session.openFile(session.snapshot!.item(at: "open.md")!, sourceMode: true))
        try await waitForDraft(session, "Open")

        // Another app rewrites the open file and one that was never opened.
        try write("Open, by an agent", to: open)
        try write("Closed, by an agent", to: closed)
        session.fileDidChangeExternally(open)
        try await waitForDraft(session, "Open, by an agent")
        try await waitFor(open, ["Open"])
        try await waitFor(closed, ["Closed"])

        // A conflict: keeping the draft keeps the version it replaces.
        session.updateMarkdown("My draft")
        try write("Theirs", to: open)
        session.fileDidChangeExternally(open)
        while !session.hasDiskConflict { try await Task.sleep(for: .milliseconds(10)) }
        session.keepDraftOverDisk()
        while session.hasDiskConflict { try await Task.sleep(for: .milliseconds(10)) }
        let kept = try String(contentsOf: open, encoding: .utf8)
        precondition(kept == "My draft" && texts(open).first == "Theirs")

        // The other way round: using the version on disk keeps the draft.
        session.updateMarkdown("My second draft")
        try write("Theirs again", to: open)
        session.fileDidChangeExternally(open)
        while !session.hasDiskConflict { try await Task.sleep(for: .milliseconds(10)) }
        session.useDiskVersion()
        try await waitForDraft(session, "Theirs again")
        precondition(texts(open).first == "My second draft" && history.versions(of: open)[0].origin == .discarded)

        // Restoring replaces the file and keeps both what it held and the draft.
        session.updateMarkdown("Third draft")
        let restored = await session.restoreVersion("Open", of: "open.md")
        let disk = try String(contentsOf: open, encoding: .utf8)
        precondition(restored && disk == "Open" && session.markdownDraft?.text == "Open" && !session.hasActiveChanges)
        precondition(Array(texts(open).prefix(2)) == ["Theirs again", "Third draft"])
        let restoredClosed = await session.restoreVersion("Closed", of: "closed.md")
        precondition(restoredClosed && texts(closed).first == "Closed, by an agent")
        let missing = await session.restoreVersion("Text", of: "missing.md")
        precondition(!missing)

        let before = (1...40).map { "line \($0)" }
        var after = before
        after[19] = "changed"
        let rows = VersionDiff.rows(from: before.joined(separator: "\r\n"), to: after.joined(separator: "\n"))!
        precondition(rows.map(\.kind) == [.same, .same, .same, .removed, .added, .same, .same, .same])
        precondition(rows[3].text == "line 20" && rows[4].text == "changed")
        after[0] = "first"
        after.append("last")
        let spread = VersionDiff.rows(from: before.joined(separator: "\n"), to: after.joined(separator: "\n"))!
        precondition(spread.filter { $0.kind == .gap }.count == 2 && spread.last?.text == "last")
        precondition(VersionDiff.rows(from: "same", to: "same") == [])
        precondition(VersionDiff.rows(from: (0...3000).map(String.init).joined(separator: "\n"), to: "") == nil)
    }

    private static func verifyQuickOpen(in root: URL) throws {
        let folder = root.appendingPathComponent("Quick Open", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let address = folder.appendingPathComponent("Résumé.md")
        let source = "# 章节\r\n  🧬 连接池复用数据库连接。\r\n"
        try source.write(to: address, atomically: true, encoding: .utf8)
        try "# Other\n\nRésumé appears here.".write(to: folder.appendingPathComponent("Other.md"),
                                                    atomically: true, encoding: .utf8)
        let snapshot = try FolderProjectSnapshot.scan(in: folder)
        let index = try FolderProjectIndex.build(for: snapshot)
        let chapters: [QuickOpenResult.BookEntry] = [
            .init(t: "Database Systems", f: "intro.html", s: "intro.md", i: nil, h: nil),
            .init(t: "连接池", f: nil, s: nil, i: 0, h: "pool"),
            .init(t: "连接池", f: nil, s: nil, i: 99, h: "invalid"),
        ]
        let names = QuickOpenResult.search("resume", files: snapshot.files, index: index,
                                           chapters: chapters, currentFile: nil)
        precondition(names.first?.title == "Résumé.md" && names.first?.canEdit == true && names.count == 2)
        let filesOnly = QuickOpenResult.search("resume", files: snapshot.files, index: index,
                                               chapters: chapters, currentFile: nil, scope: .files)
        let textOnly = QuickOpenResult.search("resume", files: snapshot.files, index: index,
                                              chapters: chapters, currentFile: nil, scope: .text)
        let chaptersOnly = QuickOpenResult.search("连接池", files: snapshot.files, index: index,
                                                  chapters: chapters, currentFile: nil, scope: .chapters)
        precondition(filesOnly.map(\.title) == ["Résumé.md"] && textOnly.map(\.title) == ["Other.md"])
        precondition(chaptersOnly.map(\.title) == ["连接池"])
        let result = QuickOpenResult.search("连接池", files: snapshot.files, index: index,
                                            chapters: chapters, currentFile: nil)
        guard let chapter = result.first, case .chapter(let position) = chapter.target else {
            preconditionFailure("An indexed heading did not appear")
        }
        precondition(position.file == "intro.html" && position.anchor == "pool" && result.count == 2)
        let line = index.hit(at: 2, in: "Résumé.md")
        let range = line.flatMap { Range($0.range, in: source) }
        precondition(range.map { String(source[$0]) } == "🧬 连接池复用数据库连接。")
        precondition(index.hit(at: 20, in: "Résumé.md") == nil)
        precondition(snapshot.resolveLink("/Résumé.md", from: "folder/Example.md")?.name == "Résumé.md")
        precondition(snapshot.resolveLink("Résumé.html", from: "Other.md")?.name == "Résumé.md")
        precondition(snapshot.resolveLink("../README.md", from: "Other.md") == nil)
    }

    @MainActor
    private static func verifyExportProtection(in root: URL, engine: DesktopExport) async throws {
        var options = ExportOptions(formats: [.pdf], choices: ExportChoices(byline: .custom, name: "  \n"))
        precondition(!options.canAttachOriginals && options.issue == .byline)
        precondition(!options.choices.arguments.contains("--author="))
        options.choices.name = " A. Writer "
        precondition(options.issue == nil && options.choices.author == "A. Writer")
        options.choices.byline = .anonymous
        precondition(options.issue == nil && options.choices.author == "")
        options.formats.insert(.epub)
        precondition(options.canAttachOriginals)
        options.formats = []
        precondition(options.issue == .format && !options.canAttachOriginals)
        options.formats = [.html]
        options.scope = .selection
        precondition(options.issue == .chapters)
        options.choices.chapters = ["a.md"]
        precondition(options.issue == nil)

        let book = root.appendingPathComponent("Export protection", isDirectory: true)
        try FileManager.default.createDirectory(at: book, withIntermediateDirectories: false)
        func write(_ name: String, _ text: String) throws {
            try text.write(to: book.appendingPathComponent(name), atomically: true, encoding: .utf8)
        }
        try write("a.md", "# First\n")
        try write("SUMMARY.md", "* [Later](missing.md)\n")
        let empty = try await engine.plan(book: book, file: nil, formats: [.html], choices: ExportChoices())
        precondition(empty.chapters.isEmpty && empty.draftBlocker != nil)
        precondition(empty.preflight.issues.contains { $0.kind == "missing-chapter" && $0.summary.contains("missing.md") })
        do {
            let preview = try await engine.makePreview(book: book)
            try? FileManager.default.removeItem(at: preview.deletingLastPathComponent())
            preconditionFailure("A missing outline must not fall back to a different chapter")
        } catch {
            let notice = missingChapterRecovery(error) ?? ""
            precondition(notice.contains("SUMMARY.md") && notice.contains("missing.md"), String(describing: error))
        }
        let yaml = DesktopError.commandFailed("chapter 2 references a missing file: Intro Notes.md (paths are relative to book.yaml)")
        let notice = missingChapterRecovery(yaml) ?? ""
        precondition(notice.contains("Intro Notes.md") && notice.contains("book.yaml"))
        try write("SUMMARY.md", "* [First](a.md)\n* [Later](missing.md)\n")
        let missing = try await engine.plan(book: book, file: nil, formats: [.html], choices: ExportChoices())
        precondition(missing.chapters.count == 1 && missing.draftBlocker != nil)
        try write("SUMMARY.md", "* [First](a.md)\n")
        try write("a.md", "# First\n\n[Original](missing.pdf)\n")
        let broken = try await engine.plan(book: book, file: nil, formats: [.html], choices: ExportChoices())
        precondition(broken.hasAttachmentError && broken.draftBlocker != nil)
        let cited = try await engine.plan(book: book, file: nil, formats: [.html], choices: ExportChoices(attachments: .references))
        precondition(cited.draftBlocker == nil)
        try FileManager.default.createDirectory(at: book.appendingPathComponent("static"), withIntermediateDirectories: false)
        try write("static/report.html", "Source")
        let source = "[Source](/report.html \"mdpress:source\")"
        try write("a.md", "# First\n\n[Read the report](/report.html)\n\n\(source)\n")
        let site = try await engine.plan(book: book, file: nil, formats: [.site], choices: ExportChoices(attachments: .references))
        let conflict = site.preflight.issues.first { $0.kind == "site-source-conflict" }
        precondition(conflict?.target == "static/report.html" && conflict?.summary.contains("static/report.html") == true)
        precondition(site.draftBlocker?.contains(words("navigation link", "导航链接")) == true)
        precondition(site.draftBlocker?.contains(words("References Only", "仅列出处")) == false)
        try write("a.md", "# First\n\n\(source)\n")
        let resolved = try await engine.plan(book: book, file: nil, formats: [.site], choices: ExportChoices(attachments: .references))
        precondition(resolved.draftBlocker == nil)
        try write("a.md", "# First\n")
        try write("draft.md", "# Private\n\n[Original](paper.html \"mdpress:source\")\n")
        try write("paper.html", "Original")
        let paper = book.appendingPathComponent("paper.html")
        let old = ReaderSourceMonitor.Revision.read(at: paper)
        do {
            try await engine.export(book: book, file: "a.md", format: .html, to: paper, replacing: old)
            preconditionFailure("A staged export replaced an original")
        } catch DesktopError.commandFailed(let log) {
            precondition(log.contains("linked document"), log)
        }
        try write("paper.htm", "Alternate")
        let alias = book.appendingPathComponent("paper.htm")
        do {
            try await engine.export(book: book, file: "a.md", format: .html, to: alias,
                                    replacing: ReaderSourceMonitor.Revision.read(at: alias))
            preconditionFailure("The engine would have checked a different filename")
        } catch DesktopError.commandFailed(let log) { precondition(log.contains(".html")) }
        let untouched = try String(contentsOf: alias, encoding: .utf8)
        precondition(untouched == "Alternate")
        let unchanged = try String(contentsOf: paper, encoding: .utf8)
        precondition(unchanged == "Original")
        let result = book.appendingPathComponent("new.html")
        try write("new.html", "Rendered")
        try write("paper.html", "Late change")
        for previous in [nil, old] {
            do {
                try DesktopExport.installExport(result, at: paper, replacing: previous)
                preconditionFailure("An unexpected file was overwritten")
            } catch DesktopError.exportDestinationChanged {}
            let current = try String(contentsOf: paper, encoding: .utf8)
            precondition(current == "Late change")
        }
        try write("draft.md", "# Private\n")
        try await engine.export(book: book, file: "a.md", format: .html, to: paper,
                                replacing: ReaderSourceMonitor.Revision.read(at: paper))
        let updated = try String(contentsOf: paper, encoding: .utf8)
        precondition(updated.contains("First"))
    }

    @MainActor
    private static func verifyRootLanguageExport(in root: URL, executable: URL) async throws {
        let project = root.appendingPathComponent("Editions")
        let files = FileManager.default
        try files.createDirectory(at: project.appendingPathComponent("en"), withIntermediateDirectories: true)
        func write(_ path: String, _ text: String) throws {
            try text.write(to: project.appendingPathComponent(path), atomically: true, encoding: .utf8)
        }
        try write("LANGS.md", "* [中文](.)\n* [English](en/)\n")
        try write("SUMMARY.md", "* [序言](README.md)\n")
        try write("README.md", "# 序言\n\n中文正文\n")
        try write("en/SUMMARY.md", "* [Preface](README.md)\n")
        try write("en/README.md", "# Preface\n\nEnglish edition only\n")
        let folder = FolderSession(root: project, state: nil, executable: executable, recoveryStorage: root.appendingPathComponent("Drafts"),
                                   recoveryOwner: .init(), autosaveEnabled: false) { _ in }
        defer { folder.close() }
        await withCheckedContinuation { done in folder.start { _ in done.resume() } }
        precondition(folder.rootExportLanguage == "中文")
        let engine = DesktopExport(executable: executable)
        let choices = ExportChoices(rootLanguage: true)
        let plan = try await engine.plan(book: project, file: nil, formats: [.html], choices: choices)
        precondition(plan.chapters.map(\.file) == ["README.md"])
        let output = root.appendingPathComponent("中文.html")
        let approval = DesktopExport.Approval(choices: choices, digest: plan.digest, strict: true)
        try await engine.export(book: project, format: .html, to: output, approval: approval)
        let html = try String(contentsOf: output, encoding: .utf8)
        precondition(html.contains("中文正文") && !html.contains("English edition only"))
        let file = try await engine.plan(book: project, file: "en/README.md", formats: [.html], choices: ExportChoices())
        precondition(file.chapters.map(\.file) == ["en/README.md"])

        try write("LANGS.md", "* [English](en/)\n")
        await withCheckedContinuation { done in folder.start { _ in done.resume() } }
        precondition(folder.rootExportLanguage == nil)
        do {
            _ = try await engine.plan(book: project, file: nil, formats: [.html], choices: ExportChoices())
            preconditionFailure("A landing page must not be treated as a root edition")
        } catch DesktopError.multilingualManuscript {}
    }

    @MainActor
    private static func verifyNewBookChapter(in project: URL, engine: DesktopExport) async throws {
        let report = try await engine.checkPublishing(project: project)
        precondition(NewBookChapter(title: " ", after: "chapter.md", in: project, report: report) == nil)
        let chapter = NewBookChapter(title: "第二章", after: "chapter.md", in: project, report: report)!
        let added = try await chapter.create(in: project, engine: engine)
        let updated = try await engine.checkPublishing(project: project)
        precondition(added && updated.outline?.chapters.map(\.file) == ["chapter.md", chapter.path])
        let file = project.appendingPathComponent(chapter.path)
        let heading = try String(contentsOf: file, encoding: .utf8)
        precondition(heading == "# 第二章\n\n")
        let draftText = heading + "## Unsaved [A] {#custom}\n\n![系统图](arch.png){#arch}\n\n|A|B|\n|---|---|\n|1|2|\n{#numbers}\n"
        let refs = try await engine.bookReferences(project: project, file: chapter.path, text: draftText)
        let section = refs.search("Unsaved").first!
        precondition(section.markdown(from: chapter.path) == #"[Unsaved \[A\]](#custom)"#)
        let link = section.markdown(from: "folder/intro.md")
        let destination = String(link.split(separator: "(").last!.dropLast())
        precondition(destination.removingPercentEncoding == "../" + chapter.path + "#custom")
        precondition(refs.search("系统图").first?.markdown(from: chapter.path) == "{{ref:arch}}")
        precondition(refs.search("numbers").first?.markdown(from: chapter.path) == "{{ref:numbers}}")
        let stillSaved = try String(contentsOf: file, encoding: .utf8)
        precondition(stillSaved == heading)
        try "Existing work".write(to: file, atomically: true, encoding: .utf8)
        do {
            _ = try await chapter.create(in: project, engine: engine)
            preconditionFailure("A new chapter replaced an existing file")
        } catch {}
        let stillThere = try String(contentsOf: file, encoding: .utf8)
        precondition(stillThere == "Existing work")
        let sibling = NewBookChapter(title: "第二章", after: "chapter.md", in: project, report: updated)!
        precondition(sibling.path != chapter.path)
        let outline = project.appendingPathComponent("book.yaml")
        let changed = try String(contentsOf: outline, encoding: .utf8) + "\n# Edited elsewhere\n"
        try changed.write(to: outline, atomically: true, encoding: .utf8)
        let conflicted = try await sibling.create(in: project, engine: engine)
        let unchanged = try String(contentsOf: outline, encoding: .utf8)
        let draft = try String(contentsOf: project.appendingPathComponent(sibling.path), encoding: .utf8)
        precondition(!conflicted && unchanged == changed && draft == sibling.heading)
    }

    @MainActor
    private static func verifyKnowledgeMap(in root: URL, engine: DesktopExport) async throws {
        let folder = root.appendingPathComponent("Graph", isDirectory: true)
        let notes = folder.appendingPathComponent("notes", isDirectory: true)
        try FileManager.default.createDirectory(at: notes, withIntermediateDirectories: true)
        let summary = folder.appendingPathComponent("SUMMARY.md")
        try """
        # Index

        ## Reading order

        - [[notes/向量.md#详细算法|邻接索引]]
        - [Storage][storage]

        [storage]: notes/Storage.markdown

        `[[Unlinked]]`
        """.write(to: summary, atomically: true, encoding: .utf8)
        try """
        ---
        tags:
          - 数据结构
        ---
        # 向量

        ## 详细算法 {#algo}

        层次索引和向量检索互相关联。层次索引能加快向量检索。向量检索依赖层次索引。
        层次索引是一种数据结构。向量检索是指按相似度查找向量的方法。
        把变量定义为整数。本章把它定义为一种近似方法。金丝雀发布常和灰度发布并称。
        热门话题值得关注。热门话题得到关注。热门话题被经常提到。

        ```text
        SnippetNoise first token.
        SnippetNoise second token.
        SnippetNoise third token.
        SnippetNoise fourth token.
        ```
        """.write(to: notes.appendingPathComponent("向量.md"), atomically: true, encoding: .utf8)
        try """
        ---
        tags: [数据结构]
        ---
        # Storage

        A vector index is a data structure.
        """.write(to: notes.appendingPathComponent("Storage.markdown"), atomically: true, encoding: .utf8)
        try """
        # Glossary

        ## Similarity search

        Retrieves the closest vectors.
        """.write(to: folder.appendingPathComponent("GLOSSARY.md"), atomically: true, encoding: .utf8)
        try "# Unlinked".write(to: folder.appendingPathComponent("Unlinked.md"), atomically: true, encoding: .utf8)
        try """
        ## 术语表

        ### 部署

        | 术语 | 英文 | 释义 |
        |---|---|---|
        | 金丝雀发布（灰度发布） | canary release | 先让少量流量使用新版本 |
        | 部署 | deployment | 把制品安装到环境中运行 |
        """.write(to: notes.appendingPathComponent("术语表.md"), atomically: true, encoding: .utf8)

        let first = try await engine.makeProjectKnowledgeMap(project: folder)
        precondition(first.concepts.allSatisfy { !$0.title.localizedStandardContains("SnippetNoise") })
        let concepts = first.concepts.filter { $0.kind == .concept }
        precondition(concepts.allSatisfy { !["Unlinked", "Reading order", "详细算法", "热门话题"].contains($0.title) })
        precondition(concepts.first { $0.id == "concept:相似度" } == nil)
        let documents = first.concepts.filter { $0.kind == .document }
        precondition(Set(documents.compactMap { $0.sources.first?.chapter }) ==
            ["SUMMARY.md", "notes/向量.md", "notes/Storage.markdown", "GLOSSARY.md", "Unlinked.md", "notes/术语表.md"])
        let index = documents.first { $0.sources.first?.chapter == "SUMMARY.md" }!
        let references = first.connections(for: index.id).filter { $0.kind == .reference }
        let linkedFiles = Set(references.compactMap { edge in
            documents.first { $0.id == edge.target }?.sources.first?.chapter
        })
        precondition(linkedFiles == ["notes/向量.md", "notes/Storage.markdown"])
        precondition(references.allSatisfy { $0.source == index.id && $0.sources.first?.anchor == "reading-order" })
        let glossary = concepts.first { $0.id == "concept:similarity search" }
        precondition(glossary?.sources.first?.chapter == "GLOSSARY.md" &&
            glossary?.sources.first?.anchor == "similarity-search")
        // Sentence fragments around 把 are not terms.
        precondition(concepts.allSatisfy { !$0.title.contains("把") && $0.title != "术语表" })
        // A glossary table's terms join the topic they are filed under.
        let canary = concepts.first { $0.id == "concept:金丝雀发布" }
        precondition(canary?.sources.first?.chapter == "notes/术语表.md" && canary?.sources.first?.anchor == "部署" &&
            canary?.sources.first?.excerpt == "金丝雀发布：先让少量流量使用新版本" &&
            canary?.sources.contains { $0.chapter == "notes/向量.md" } == true)
        precondition(first.connections(for: "concept:金丝雀发布").contains {
            $0.kind == .ontology(.partOf) && $0.target == "concept:部署"
        })
        precondition(first.connections(for: "concept:部署").filter { $0.kind == .ontology(.partOf) }.count == 1)
        precondition(concepts.first { $0.id == "concept:向量检索" }?.sources.contains {
            $0.anchor == "algo" && $0.excerpt.contains("是指")
        } == true)
        precondition(first.connections(for: "concept:层次索引").contains {
            $0.kind == .ontology(.isA) && $0.source == "concept:层次索引" && $0.target == "concept:数据结构" &&
                $0.sources.first?.anchor == "algo" && $0.sources.first?.excerpt == "层次索引是一种数据结构。"
        })
        precondition(first.connections(for: "concept:vector index").contains {
            $0.kind == .ontology(.isA) && $0.source == "concept:vector index" && $0.target == "concept:data structure"
        })
        let tag = first.concepts.first { $0.kind == .concept && $0.title == "数据结构" }!
        precondition(tag.sources.filter { $0.excerpt == "#数据结构" }.count == 2)
        try verifySemanticRelations(in: first)

        try "# Index\n\n[[Unlinked]]".write(to: summary, atomically: true, encoding: .utf8)
        let revised = try await engine.makeProjectKnowledgeMap(project: folder)
        let updates = revised.connections(for: index.id).filter { $0.kind == .reference }
        precondition(updates.count == 1 && updates.first?.target == documents.first { $0.title == "Unlinked" }?.id)
    }

    private static func verifySemanticRelations(in map: BookKnowledgeMap) throws {
        let file = "notes/向量.md"
        let request = KnowledgeSemanticRequest(passages: map.analysisPassages, document: file)
        let quote = "向量检索依赖层次索引。"
        precondition(!request.passages.isEmpty && request.passages.allSatisfy { $0.chapter == file })
        let passage = request.passages.firstIndex { $0.excerpt.contains(quote) }! + 1
        let input = try request.input()
        precondition(input.contains(quote) && !input.contains(file))
        let candidates = """
        {"relations":[
          {"subject":"向量检索","predicate":"requires","object":"层次索引","passage":\(passage),"quote":"\(quote)"},
          {"subject":"向量检索","predicate":"requires","object":"层次索引","passage":\(passage),"quote":"\(quote)"},
          {"subject":"向量检索","predicate":"causes","object":"层次索引","passage":-1,"quote":"\(quote)"},
          {"subject":"向量检索","predicate":"causes","object":"层次索引","passage":\(passage),"quote":"向量检索导致层次索引。"},
          {"subject":"向量检索","predicate":"requires","object":"未提到的概念","passage":\(passage),"quote":"\(quote)"},
          {"subject":"层次索引","predicate":"sent_to","object":"向量检索","passage":\(passage),"quote":"\(quote)"}
        ]}
        """
        let relations = try request.extract(from: candidates)
        precondition(relations.count == 1 && relations.first?.predicate == .requires)
        let evidence = relations.first?.evidence
        precondition(evidence?.chapter == file && evidence?.anchor == "algo" && evidence?.excerpt == quote)
        let enriched = map.addingSemanticRelations(relations)
        let edge = enriched.edges.first
        precondition(enriched.revision == map.revision && Array(enriched.edges.dropFirst()) == map.edges)
        precondition(edge?.kind == .semantic(.requires) && edge?.source == "concept:向量检索" && edge?.target == "concept:层次索引")
        precondition(enriched.connections(for: "concept:向量检索").contains { $0.sources.first == evidence })
        let taxonomyQuote = "层次索引是一种数据结构。"
        let taxonomyPassage = request.passages.firstIndex { $0.excerpt.contains(taxonomyQuote) }! + 1
        let taxonomy = try request.extract(from: """
        {"relations":[{"subject":"层次索引","predicate":"is_a","object":"数据结构","passage":\(taxonomyPassage),"quote":"\(taxonomyQuote)"}]}
        """)
        let combined = map.addingSemanticRelations(taxonomy).connections(for: "concept:层次索引").filter {
            $0.source == "concept:层次索引" && $0.target == "concept:数据结构"
        }
        precondition(combined.count == 1 && combined.first?.kind == .semantic(.isA) &&
            combined.first?.sources.first?.excerpt == taxonomyQuote)
        let largeCorpus = (0..<60).map { number in
            BookKnowledgeMap.Source(id: "passage-\(number)", chapter: "file-\(number % 20).md", chapterTitle: "Chapter",
                                    anchor: nil, heading: nil, excerpt: String(repeating: "大", count: 280))
        }
        let sample = KnowledgeSemanticRequest(passages: largeCorpus, document: nil)
        precondition(sample.documentCount <= 12 && sample.documentCount > 1 && sample.passages.count <= 32 &&
                     sample.textBytes <= 12_000)
    }

    private static func verifyMarkdownEditing(in root: URL) throws {
        let file = root.appendingPathComponent("Working draft.md")
        let bom = Data([0xEF, 0xBB, 0xBF])
        let original = "# 书稿\r\n\r\nIntroduction\r\n"
        try (bom + Data(original.utf8)).write(to: file)
        var draft = try MarkdownDraft(contentsOf: file)
        precondition(draft.text == original && !draft.isDirty)
        precondition(draft.supportsLivePreview)
        let liveText = "# 书稿\n\nIntroduction\n"
        precondition(draft.liveText == liveText)
        let rawHit = FolderSearchHit(text: "Introduction", before: "", after: "",
                                     range: (original as NSString).range(of: "Introduction"))
        let liveHit = draft.liveSearch(FolderSearchRequest(hit: rawHit)).hit
        precondition(liveHit.range == (liveText as NSString).range(of: "Introduction"))
        draft.updateFromLivePreview(liveText + "新增段落\n")
        precondition(draft.text == original + "新增段落\r\n" && draft.isDirty)
        draft.updateFromLivePreview(liveText)
        precondition(!draft.isDirty)

        let updated = original + "A paragraph with \"straight quotes\".\n"
        draft.text = updated
        precondition(draft.isDirty)
        try draft.save(to: file)
        let saved = try Data(contentsOf: file)
        precondition(saved == bom + Data((original + "A paragraph with \"straight quotes\".\r\n").utf8) && !draft.isDirty)

        let external = Data("# Edited outside the app\n".utf8)
        try external.write(to: file, options: .atomic)
        draft.text += "Draft that must survive a save conflict"
        do {
            try draft.save(to: file)
            preconditionFailure("Saving replaced a newer file")
        } catch MarkdownDraft.Issue.changedOnDisk {}
        let remaining = try Data(contentsOf: file)
        precondition(remaining == external && draft.isDirty && draft.text.hasSuffix("a save conflict"))

        // Recovery persists the draft and its base revision separately from the original file.
        let storage = root.appendingPathComponent("Draft Recovery", isDirectory: true)
        let recovery = MarkdownDraftRecovery(root: root, storage: storage)
        try recovery.write(draft, for: file.lastPathComponent)
        let reopened = MarkdownDraftRecovery(root: root, storage: storage)
        let laterDisk = try MarkdownDraft(contentsOf: file)
        guard let recovered = reopened.load(file.lastPathComponent) else { preconditionFailure("Recovery draft was lost") }
        precondition(recovered.text == draft.text && !recovered.hasSameRevision(as: laterDisk) && !recovered.matchesDisk(laterDisk))
        let copy = root.appendingPathComponent("Draft Copy.md")
        try recovered.saveCopy(to: copy)
        let copied = try MarkdownDraft(contentsOf: copy)
        precondition(recovered.matchesDisk(copied))
        do {
            try recovered.saveCopy(to: file)
            preconditionFailure("Save Draft as a Copy overwrote an existing file")
        } catch let error as CocoaError where error.code == .fileWriteFileExists { }
        let diskAfterCopy = try Data(contentsOf: file)
        precondition(diskAfterCopy == external)
        try reopened.write(laterDisk, for: file.lastPathComponent)
        try reopened.remove(file.lastPathComponent)
        precondition(!reopened.contains(file.lastPathComponent))

        let newFile = root.appendingPathComponent("Outline.markdown")
        let newPath = try MarkdownDraft.create(at: newFile, in: root)
        precondition(newPath == "Outline.markdown")
        var newDraft = try MarkdownDraft(contentsOf: newFile)
        precondition(newDraft.text.isEmpty && !newDraft.isDirty)
        try FileManager.default.setAttributes([.posixPermissions: 0o440], ofItemAtPath: newFile.path)
        if !FileManager.default.isWritableFile(atPath: newFile.path) {
            newDraft.text = "Text that must remain a draft"
            do {
                try newDraft.save(to: newFile)
                preconditionFailure("Saving replaced a read-only file")
            } catch let error as CocoaError where error.code == .fileWriteNoPermission {}
            let unchanged = try Data(contentsOf: newFile)
            precondition(unchanged.isEmpty && newDraft.isDirty)
        }
        do {
            _ = try MarkdownDraft.create(at: file, in: root)
            preconditionFailure("Creating a Markdown file replaced an existing file")
        } catch let error as CocoaError where error.code == .fileWriteFileExists {}
        let outside = root.deletingLastPathComponent().appendingPathComponent(root.lastPathComponent + ".md")
        do {
            _ = try MarkdownDraft.create(at: outside, in: root)
            preconditionFailure("Creating a Markdown file escaped the project")
        } catch MarkdownDraft.Issue.invalidLocation {}
    }
}
