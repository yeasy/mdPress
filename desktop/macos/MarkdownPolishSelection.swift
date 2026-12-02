import Foundation

struct MarkdownPolishSelection: Sendable {
    static let characterLimit = 6_000
    let range: NSRange
    let text: String
    private let document: String

    init?(document: String, range: NSRange) {
        guard let bounds = Range(range, in: document), !bounds.isEmpty,
              bounds.lowerBound.samePosition(in: document.unicodeScalars) != nil,
              bounds.upperBound.samePosition(in: document.unicodeScalars) != nil else { return nil }
        let selected = document[bounds]
        guard selected.contains(where: { !$0.isWhitespace }) else { return nil }
        self.document = document
        self.range = range
        text = String(selected)
    }

    var isWithinLimit: Bool { text.utf8.count <= 24_000 && text.count <= Self.characterLimit }

    func matches(_ currentDocument: String) -> Bool {
        currentDocument.utf8.elementsEqual(document.utf8)
    }

    func proposal(from output: String) -> String {
        let start = text.prefix(while: \.isWhitespace)
        let end = String(text.reversed().prefix(while: \.isWhitespace).reversed())
        return start + output.trimmingCharacters(in: .whitespacesAndNewlines) + end
    }

    func preservesProtectedText(_ proposal: String) -> Bool {
        Self.protectedPatterns.allSatisfy { pattern in
            Self.matches(pattern, in: text) == Self.matches(pattern, in: proposal)
        }
    }

    private static let protectedPatterns = [
        #"(?ms)^ {0,3}(\x60{3,}|~{3,})[^\r\n]*\R.*?^ {0,3}\1[ \t]*(?=\R|$)"#,
        #"(\x60+)[^\r\n]*?\1|\[\[[^\]\r\n]+\]\]|!?\[[^\]\r\n]*\](?:\([^\r\n]*?\)|\[[^\]\r\n]*\])|\{\{[^\}\r\n]*\}\}|https?://[^\s<>]+"#,
        #"(?m)^ {0,3}(?:#{1,6}[ \t]+|>[ \t]*|[-+*][ \t]+|\d+[.)][ \t]+|\x60{3,}|~{3,})"#,
        #"(?<!\\)(?:\*{1,3}|_{1,3}|~~)|</?[A-Za-z][^>\r\n]*>"#,
        #"\p{Nd}+(?:[.,:/–-]\p{Nd}+)*"#
    ].compactMap { try? NSRegularExpression(pattern: $0) }

    private static func matches(_ pattern: NSRegularExpression, in text: String) -> [Data] {
        let source = text as NSString
        return pattern.matches(in: text, range: NSRange(location: 0, length: source.length))
            .map { Data(source.substring(with: $0.range).utf8) }
    }
}
