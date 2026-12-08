import Foundation

@main
struct TextLanguageTests {
    static func main() {
        func check(_ question: String, _ book: [String], _ expected: String?, line: Int = #line) {
            let got = TextLanguage.answer(to: question, bookLanguages: book).map(TextLanguage.primary)
            guard got == expected else {
                FileHandle.standardError.write(Data("line \(line): \(question) → \(got ?? "nil"), expected \(expected ?? "nil")\n".utf8))
                exit(1)
            }
        }
        // A question with Chinese in it is answered in Chinese, whatever the book is in.
        check("什么是 RAG？", ["en"], "zh")
        check("Kubernetes 的调度器怎么工作", ["en"], "zh")
        // A plain English sentence is answered in English, even about a Chinese book.
        check("What does the author say about consensus algorithms?", ["zh-Hans"], "en")
        // A bare term or two says nothing about the reader's language: the book's language decides.
        check("RAG", ["zh-Hans"], "zh")
        check("SDN controller", ["zh-Hans"], "zh")
        check("RAG", [], nil)
        print("TextLanguage answer-language tests passed.")
    }
}
