import AppKit
import SwiftUI

/// A quotation is portable as plain Markdown. Only insertion into the same
/// project gets a local source link. Copying never exposes a filesystem path.
struct CitedExcerpt {
    let original: String
    let translation: String?
    let source: String
    let citation: KnowledgeCitation?

    init(original: String, translation: String? = nil, source: String, citation: KnowledgeCitation?) {
        self.original = original
        self.translation = translation
        self.source = source
        self.citation = citation
    }

    init(_ match: BookPassageIndex.Match) {
        let passage = match.passage
        original = match.quote.isEmpty ? passage.text : match.quote
        translation = nil
        source = passage.location
        citation = KnowledgeCitation(sourceID: passage.sourceID ?? "", path: passage.chapter,
                                     anchor: passage.anchor, page: passage.page, opening: original)
    }

    private static func escaped(_ text: String) -> String {
        // A passage can itself contain Markdown, including a local download.
        var result = ""
        for character in text {
            if "\\![]*_`~<>#|$".contains(character) { result.append("\\") }
            result.append(character)
        }
        return result
    }

    func markdown(translated: Bool, in file: String? = nil) -> String? {
        guard let quotation = translated ? translation : original, !quotation.isEmpty else { return nil }
        let label = source.split(whereSeparator: \.isNewline).joined(separator: " ")
        let reference = file.flatMap { citation?.localReference(label: label, from: $0) } ?? Self.escaped(label)
        let kind = translated ? words("Translation", "译文") : words("Original", "原文")
        let passage = quotation.split(whereSeparator: \.isNewline).map { "> " + Self.escaped(String($0)) }
        return passage.joined(separator: "\n") + "\n>\n> — " + reference + " · " + kind
    }
}

/// Insert Markdown at the caret without consuming selected manuscript text.
enum MarkdownInsertion {
    static func text(_ markdown: String, into text: String, at offset: Int, block: Bool) -> String? {
        guard let position = Range(NSRange(location: offset, length: 0), in: text)?.lowerBound,
              position.samePosition(in: text.unicodeScalars) != nil else { return nil }
        guard block else { return markdown }
        let before = text[..<position], after = text[position...]
        let left = before.isEmpty || before.hasSuffix("\n\n") ? "" : before.hasSuffix("\n") ? "\n" : "\n\n"
        let right = after.hasPrefix("\n\n") ? "" : after.hasPrefix("\n") ? "\n" : "\n\n"
        return left + markdown + right
    }
}

struct ExcerptInsertion {
    let files: [String]
    let insert: @MainActor (CitedExcerpt, Bool, String) -> Void
}

private enum ExcerptInsertionKey: EnvironmentKey {
    static let defaultValue: ExcerptInsertion? = nil
}

extension EnvironmentValues {
    var excerptInsertion: ExcerptInsertion? {
        get { self[ExcerptInsertionKey.self] }
        set { self[ExcerptInsertionKey.self] = newValue }
    }
}

/// Shared by selected PDF text and a single result in project search.
struct CitedExcerptButton: View {
    @Environment(\.excerptInsertion) private var destination
    let excerpt: CitedExcerpt
    var translated = false
    var compact = false
    var note: String? = nil
    @State private var showing = false
    @State private var useTranslation = false

    var body: some View {
        Button {
            useTranslation = translated && excerpt.translation != nil
            showing = true
        } label: {
            if compact {
                Image(systemName: "text.quote")
            } else {
                Label(words("Quote", "摘录"), systemImage: "text.quote")
            }
        }
        .help(words("Copy or insert with source", "拷贝或插入带出处的摘录"))
        .accessibilityLabel(words("Quote from \(excerpt.source)", "摘录自\(excerpt.source)"))
        .popover(isPresented: $showing) {
            VStack(alignment: .leading, spacing: 10) {
                Text(verbatim: excerpt.source).font(.headline).lineLimit(2).truncationMode(.middle)
                if excerpt.translation != nil {
                    Picker(words("Quote", "摘录"), selection: $useTranslation) {
                        Text(words("Original", "原文")).tag(false)
                        Text(words("Translated paragraph", "整段译文")).tag(true)
                    }
                    .pickerStyle(.segmented).labelsHidden()
                } else if let note {
                    Text(note).font(.caption).foregroundStyle(.secondary)
                }
                ScrollView {
                    Text(verbatim: useTranslation ? excerpt.translation ?? "" : excerpt.original)
                        .frame(maxWidth: .infinity, alignment: .leading).textSelection(.enabled)
                }
                .frame(maxHeight: 168)
                HStack {
                    Button(words("Copy with Source", "连同出处拷贝")) {
                        guard let text = excerpt.markdown(translated: useTranslation) else { return }
                        NSPasteboard.general.clearContents()
                        NSPasteboard.general.setString(text, forType: .string)
                        showing = false
                    }
                    if let destination, !destination.files.isEmpty {
                        Spacer()
                        Menu(words("Insert at Caret", "插入到光标处")) {
                            ForEach(destination.files, id: \.self) { file in
                                Button(file) {
                                    showing = false
                                    destination.insert(excerpt, useTranslation, file)
                                }
                            }
                        }
                        .fixedSize()
                    }
                }
                if let destination, destination.files.isEmpty {
                    Text(words("Open a Markdown file in this project to insert a quote.",
                               "在此项目中打开一篇 Markdown 文稿后，即可插入摘录。"))
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
            .padding(14)
            .frame(width: 352)
        }
    }
}
