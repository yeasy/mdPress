import Foundation
import PDFKit

// Reopen the exported file. A link annotation can be present even when
// the PDF writer failed to serialize its destination as a page reference.
let book = PDFDocument(url: URL(fileURLWithPath: CommandLine.arguments[1]))!
precondition(book.pageCount == 4, "Expected one cover, contents and two chapters")
let cover = book.page(at: 0)!
let paper = cover.bounds(for: .mediaBox)
precondition(abs(paper.width - 420) < 2 && abs(paper.height - 595) < 2, "Expected A5 paper")
precondition(cover.string?.contains("folio") == false, "The cover must have no folio")
for index in 1..<book.pageCount {
    let page = book.page(at: index)!
    let text = (page.string ?? "").filter { !$0.isWhitespace }
    precondition(text.contains("folio\(index + 1)/4"), "Wrong folio on page \(index + 1)")
}

func targets(on page: Int) -> Set<Int> {
    Set(book.page(at: page - 1)!.annotations.compactMap { link in
        link.destination?.page.map { book.index(for: $0) + 1 }
    })
}
precondition(targets(on: 2) == [3, 4], "Contents must link to both chapter pages")
precondition(targets(on: 3) == [4] && targets(on: 4) == [3], "Chapter links must work in both directions")
precondition(book.page(at: 2)!.annotations.contains { $0.url?.host == "example.com" }, "Missing external link")
