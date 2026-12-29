import Foundation

/// Small changes to a project's Markdown files that the writer accepted, such
/// as a name turned into a link: written file by file, each only if it is
/// still as it was when the change was found, and taken back by undo.
enum MarkdownEdits {
    struct Edit: Hashable, Sendable {
        /// The Markdown file, as the project names it.
        let source: String
        /// Where the text sits in the file, in UTF-16 units.
        let range: NSRange
        let text: String
        let replacement: String
        /// The file's text the change was found in.
        let revision: String
    }

    /// A file that was written, and its text before and after, to undo it.
    struct Written: Sendable {
        let source: String
        let url: URL
        let before: String
        let after: String
        let revision: ReaderSourceMonitor.Revision?
        let count: Int
    }

    struct Outcome: Sendable {
        var written: [Written] = []
        /// Changes not made because their file changed since they were found, or couldn't be written.
        var skipped = 0
        var added: Int { written.reduce(0) { $0 + $1.count } }
    }

    static func apply(_ edits: [Edit], resolve: (String) -> URL?) -> Outcome {
        var outcome = Outcome()
        let byFile = Dictionary(grouping: edits, by: \.source)
        for source in byFile.keys.sorted() {
            let changes = byFile[source] ?? []
            guard let url = resolve(source), var draft = try? MarkdownDraft(contentsOf: url),
                  changes.allSatisfy({ $0.revision == BookLinkSuggestions.digest(draft.text) }) else {
                outcome.skipped += changes.count
                continue
            }
            let before = draft.text
            let text = NSMutableString(string: before)
            var count = 0
            var end = Int.max
            // From the end, so earlier ranges stay where they were; overlapping changes keep the later one.
            for change in changes.sorted(by: { $0.range.location > $1.range.location }) where NSMaxRange(change.range) <= end {
                guard NSMaxRange(change.range) <= text.length, text.substring(with: change.range) == change.text else { continue }
                text.replaceCharacters(in: change.range, with: change.replacement)
                end = change.range.location
                count += 1
            }
            outcome.skipped += changes.count - count
            guard count > 0 else { continue }
            draft.text = text as String
            do {
                let revision = try draft.save(to: url)
                outcome.written.append(Written(source: source, url: url, before: before, after: draft.text,
                                               revision: revision, count: count))
            } catch {
                outcome.skipped += count
            }
        }
        return outcome
    }

    struct Batch {
        var available: [Written] = []
        var skipped: [String] = []
    }

    /// Resolve the current snapshot again. Do not trust a saved path to still
    /// point at a manuscript, or a changed file to be safe to undo.
    static func lastBatch(in project: FolderProjectSnapshot, history: LocalHistory, busy: (String) -> Bool) -> Batch {
        var batch = Batch()
        for item in history.lastBatch(in: project.root) {
            guard project.item(at: item.source)?.kind == .markdown, !busy(item.source),
                  let url = project.fileURL(for: item.source), let current = try? MarkdownDraft(contentsOf: url).text,
                  let before = history.previousText(for: item, file: url, current: current) else {
                batch.skipped.append(item.source)
                continue
            }
            batch.available.append(Written(source: item.source, url: url, before: before, after: current,
                                           revision: nil, count: item.count))
        }
        return batch
    }

    /// Restores each file still exactly as the changes left it.
    static func undo(_ written: [Written]) -> (restored: [Written], kept: Int) {
        var restored: [Written] = []
        var kept = 0
        for file in written {
            guard var draft = try? MarkdownDraft(contentsOf: file.url), draft.text.utf8.elementsEqual(file.after.utf8) else {
                kept += file.count
                continue
            }
            draft.text = file.before
            if let revision = try? draft.save(to: file.url) {
                restored.append(Written(source: file.source, url: file.url, before: file.after, after: file.before,
                                        revision: revision, count: file.count))
            } else {
                kept += file.count
            }
        }
        return (restored, kept)
    }
}
