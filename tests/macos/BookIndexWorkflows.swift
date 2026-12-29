import CryptoKit
import Foundation

/// The assistant's and Section Relations' indexes are read from files, and a
/// changed book takes over what has not changed. Neither may change a result.
@main
struct BookIndexWorkflows {
    static let files = FileManager.default

    static func main() throws {
        try verifyTakingOver()
        try verifyFiles()
        print("Book index tests passed")
    }

    /// A page of a book, with sections at the places its headings are.
    struct Page {
        var title: String
        var sections: [(title: String, text: String)]
        var links: [Int] = []
    }

    static let words = ["容器", "镜像", "网络", "Docker", "volume", "调度器", "attention", "向量", "café", "が", "部署", "the", "回滚"]

    static func book() -> [Page] {
        (0..<8).map { page in
            Page(title: "\(words[page % words.count]) 第\(page)章", sections: (0..<4).map { section in
                (title: "\(words[(page + section) % words.count]) 与 \(words[(page * 3 + section + 1) % words.count])",
                 text: (0..<30).map { words[($0 * (page + 2) + section * 5) % words.count] + ($0 % 7 == 6 ? "。" : " ") }.joined())
            }, links: [(page + 1) % 8, (page * 3) % 8])
        }
    }

    static func write(_ pages: [Page], to site: URL) throws {
        var records: [[String: Any]] = [], headings: [[String: Any]] = []
        for (number, page) in pages.enumerated() {
            var text = "Before the first heading of \(page.title). "
            for (index, section) in page.sections.enumerated() {
                let start = (text as NSString).length
                text += section.title + " "
                headings.append(["t": section.title, "f": "c\(number).html", "i": number, "h": "s\(index)", "o": start,
                                 "e": (text as NSString).length])
                text += section.text
            }
            records.append(["t": page.title, "f": "c\(number).html", "x": text, "l": page.links.map {
                ["t": "c\($0).html", "f": "s1", "s": "s2", "x": "See \(pages[$0 % pages.count].title)"]
            }])
        }
        try JSONSerialization.data(withJSONObject: records + headings, options: .sortedKeys)
            .write(to: site.appendingPathComponent("search-index.json"))
    }

    /// A folder like the one the app builds a preview in.
    static func site() throws -> URL {
        let site = files.temporaryDirectory.appendingPathComponent("mdpress-\(UUID().uuidString)/Reader", isDirectory: true)
        try files.createDirectory(at: site, withIntermediateDirectories: true)
        return site
    }

    static func close(_ site: URL) { try? files.removeItem(at: site.deletingLastPathComponent()) }

    static func results(_ passages: BookPassageIndex, _ graph: BookSectionGraph) -> [String] {
        let searches = (words + ["Docker 网络 怎么 部署", "attention volume"]).map { query in
            passages.search(query).map { "\($0.passage.id) \($0.quote)" }.joined(separator: "|")
        }
        return searches + graph.sections.map { section in
            let found = graph.relations(for: section)
            return "\(section) \(found.incoming) \(found.incomingToChapter) \(found.outgoing) \(found.mentions) \(found.related)"
        }
    }

    /// Changes chosen by a fixed sequence, so a failure can be repeated.
    static func verifyTakingOver() throws {
        var state: UInt64 = 7
        func random(_ limit: Int) -> Int {
            state = state &* 6_364_136_223_846_793_005 &+ 1_442_695_040_888_963_407
            return Int((state >> 33) % UInt64(limit))
        }
        var pages = book()
        var earlier: (BookPassageIndex, BookSectionGraph)?
        for round in 0..<40 {
            if round > 0 {
                let page = random(pages.count), section = random(pages[page].sections.count)
                switch random(7) {
                case 0: pages[page].title += " 新"
                case 1: pages[page].sections[section].title = "zebra \(round)"
                case 2: pages[page].sections[section].text += "全新的一句 zebra か\u{3099}き e\u{301}tude。"
                case 3: pages[page].sections[section].text = ""
                case 4: pages[page].sections.append(pages[random(pages.count)].sections[0])
                case 5: pages.swapAt(page, random(pages.count))
                default: pages[page].links = [random(pages.count)]
                }
            }
            let new = try site(), updated = try site()
            defer { close(new); close(updated) }
            for site in [new, updated] { try write(pages, to: site) }
            let fresh = (try BookPassageIndex.build(in: new), try BookSectionGraph.build(in: new))
            let next = (try BookPassageIndex.build(in: updated, reusing: earlier?.0),
                        try BookSectionGraph.build(in: updated, reusing: earlier?.1))
            precondition(results(fresh.0, fresh.1) == results(next.0, next.1), "Round \(round) finds the same")
            for kind in BookIndexFile.Kind.allCases {
                precondition(files.contentsEqual(atPath: BookIndexFile.url(kind, for: new)!.path,
                                                 andPath: BookIndexFile.url(kind, for: updated)!.path),
                             "Round \(round): an index that took over unchanged sections is the one a new build makes")
            }
            // The earlier files are gone by now; what was taken over must still be readable.
            earlier = next
        }
    }

    static func verifyFiles() throws {
        let site = try site()
        defer { close(site) }
        try write(book(), to: site)
        let expected = results(try BookPassageIndex.build(in: site), try BookSectionGraph.build(in: site))
        func check(_ what: String) throws {
            let found = results(try BookPassageIndex.build(in: site), try BookSectionGraph.build(in: site))
            precondition(found == expected, what)
        }
        try check("An index read from its file finds the same")

        let urls = BookIndexFile.Kind.allCases.map { BookIndexFile.url($0, for: site)! }
        let good = try urls.map { try Data(contentsOf: $0) }
        func damage(_ what: String, _ change: (inout Data) -> Void) throws {
            for (url, data) in zip(urls, good) {
                var data = data
                change(&data)
                try data.write(to: url)
            }
            try check(what)
            let made = try urls.map { try Data(contentsOf: $0) }
            precondition(made == good, "\(what) and is made again")
        }
        try damage("A changed byte is noticed") { $0[$0.count / 2] ^= 1 }
        try damage("A cut-off file is noticed") { $0.removeLast(100) }
        try damage("An empty file is noticed") { $0 = Data() }
        try damage("A file with room for a header only is noticed") { $0 = Data(count: 96) }
        try damage("Another number of parts is noticed") { $0[80] = 255 }
        try good[1].write(to: urls[0])
        try good[0].write(to: urls[1])
        try check("One index in the other's place is noticed")

        // A link in place of a file is not followed, only replaced.
        let elsewhere = site.appendingPathComponent("elsewhere")
        try good[0].write(to: elsewhere)
        try files.removeItem(at: urls[0])
        try files.createSymbolicLink(at: urls[0], withDestinationURL: elsewhere)
        try check("A link is not read")
        let linked = try Data(contentsOf: elsewhere)
        precondition(linked == good[0])

        // Only a preview's own folder gets files; other books are indexed in memory.
        let other = files.temporaryDirectory.appendingPathComponent("book-\(UUID().uuidString)/Reader", isDirectory: true)
        try files.createDirectory(at: other, withIntermediateDirectories: true)
        defer { close(other) }
        try write(book(), to: other)
        let inMemory = results(try BookPassageIndex.build(in: other), try BookSectionGraph.build(in: other))
        precondition(inMemory == expected)
        let left = try files.contentsOfDirectory(atPath: other.deletingLastPathComponent().path)
        precondition(left == ["Reader"])

        // The text is what an index answers for, not the folder.
        var changed = book()
        changed[0].sections[0].text = "zebra"
        try write(changed, to: site)
        let found = try BookPassageIndex.build(in: site).search("zebra")
        precondition(found.count == 1, "Other text gets another index")
    }
}
