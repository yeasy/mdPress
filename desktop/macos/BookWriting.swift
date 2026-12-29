import WebKit

/// An excursion from a rendered chapter to its Markdown source. A file
/// opened on its own has no return position, even if it belongs to a book.
struct BookSourcePosition {
    let reading: ReadingPosition
    let block: ReaderInlineEditRequest?

    @MainActor
    static func capture(_ position: ReadingPosition, source: String, in reader: ReaderActions) async -> Self {
        // Use the very same source ranges as inline editing. A formatted or
        // repeated paragraph need not occur verbatim in the Markdown.
        let marker = try? await reader.webView?.callAsyncJavaScript("""
            const article = document.getElementById("main-content");
            const chapter = article?.querySelector(":scope > [data-reader-chapter]");
            if (chapter?.dataset.readerSource !== source || chapter.dataset.readerChapter !== page) return null;
            const inset = (document.querySelector(".page-header")?.offsetHeight ?? 0) + 12;
            for (const block of article.querySelectorAll("[data-mdpress-inline]")) {
                const box = window.__mdpressBounds(block);
                if (box.height > 0 && box.bottom > inset) return block.dataset.mdpressInline;
            }
            return null;
            """, arguments: ["source": source, "page": position.chapter], in: nil, contentWorld: ReaderPositionBridge.world)
        let block = (marker as? String).flatMap { ReaderInlineEditRequest(["source": source, "marker": $0, "token": "source"]) }
        return Self(reading: position, block: block)
    }

    @MainActor
    func caret(in text: String, previous: Int?) -> FolderSearchHit? {
        if let block, ReaderInlineEditSession.digest(text) == block.revision,
           Range(block.range, in: text) != nil {
            if let previous, (block.range.location...NSMaxRange(block.range)).contains(previous),
               Range(NSRange(location: previous, length: 0), in: text) != nil {
                return ReaderEditTarget.caret(at: previous)
            }
            return ReaderEditTarget.caret(at: block.range.location)
        }
        // If the file changed, never reuse an offset from the old revision.
        // Prefer a unique passage, then let the editor fall back to the heading.
        guard let passage = reading.passage, !passage.isEmpty else { return nil }
        let source = text as NSString
        let found = source.range(of: passage, options: .literal)
        guard found.location != NSNotFound, found == source.range(of: passage, options: [.literal, .backwards]) else { return nil }
        return ReaderEditTarget.caret(at: found.location)
    }
}

@MainActor
struct NewBookChapter {
    let path: String
    let heading: String
    private let addition: PublishOutlineAddition

    static func requestTitle(after position: ReadingPosition) -> String? {
        let alert = NSAlert()
        let chapter = position.chapterTitle ?? position.chapter
        alert.messageText = words("New Chapter", "新建章节")
        alert.informativeText = words("Create a Markdown file and add it after “\(chapter)” at the same level.",
                                      "新建 Markdown 文件，作为同级章节加入「\(chapter)」之后。")
        let field = NSTextField(string: words("New Chapter", "新章节"))
        field.frame = NSRect(x: 0, y: 0, width: 300, height: 24)
        field.setAccessibilityLabel(words("Chapter Title", "章节标题"))
        alert.accessoryView = field
        alert.addButton(withTitle: words("Create and Add to Contents", "新建并加入目录"))
        alert.addButton(withTitle: words("Cancel", "取消"))
        alert.window.initialFirstResponder = field
        guard alert.runModal() == .alertFirstButtonReturn else { return nil }
        return field.stringValue
    }

    init?(title: String, after source: String, in project: URL, report: PublishReport) {
        let title = title.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !title.isEmpty, title.utf8.count <= 4096, title.rangeOfCharacter(from: .controlCharacters) == nil,
              let outline = report.outline,
              let anchor = outline.chapters.first(where: { report.projectPath(for: $0.file) == source }) else { return nil }
        let directory = project.appendingPathComponent(source).deletingLastPathComponent()
        // A title such as "SUMMARY" must never create a second outline.
        let filename = UntitledMarkdown.availableFilename("chapter-" + UntitledMarkdown.filename(for: title), in: directory)
        let parent = (anchor.file as NSString).deletingLastPathComponent
        let file = parent.isEmpty ? filename : parent + "/" + filename
        path = report.projectPath(for: file)
        heading = "# \(title)\n\n"
        addition = PublishOutlineAddition(revision: outline.revision, file: file, title: title,
                                          after: anchor.file, atEnd: false)
    }

    /// The outline engine only accepts existing files. Keep the new draft if
    /// another writer edits the outline, and offer to add it from Organize.
    func create(in project: URL, engine: DesktopExport) async throws -> Bool {
        _ = try MarkdownDraft.create(at: project.appendingPathComponent(path), in: project, contents: heading)
        do {
            var request = addition
            request.previewDigest = try await engine.previewOutlineAddition(project: project, addition: addition).digest
            try await engine.applyOutlineAddition(project: project, addition: request)
            return true
        } catch {
            return false
        }
    }
}
