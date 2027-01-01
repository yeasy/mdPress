import Foundation

struct BookContents: Sendable {
    let title: String
    let subtitle: String?
    let author: String?
    let chapters: [SidebarChapter]
    /// Whether the engine asks to build these pages again next time, because
    /// a picture could not be fetched or a diagram could not be drawn.
    var isProvisional = false

    /// The title the contents give a chapter, if they list it.
    func title(ofChapter chapter: String) -> String? {
        if chapter == "index.html" { return title.isEmpty ? nil : title }
        func find(_ chapters: [SidebarChapter]) -> String? {
            for item in chapters {
                if item.position?.chapter == chapter { return item.title }
                if let title = find(item.children) { return title }
            }
            return nil
        }
        return find(chapters)
    }

    /// The place of each chapter's page in the book.
    var chapterOrder: [String: Int] {
        var order: [String: Int] = [:]
        func add(_ chapters: [SidebarChapter]) {
            for item in chapters {
                if let chapter = item.position?.chapter, order[chapter] == nil { order[chapter] = order.count }
                add(item.children)
            }
        }
        add(chapters)
        return order
    }

    static func load(from directory: URL) -> Self? {
        let limit = 32 * 1024 * 1024
        let url = directory.appendingPathComponent("reader-contents.json")
        guard let file = try? FileHandle(forReadingFrom: url) else { return nil }
        defer { try? file.close() }
        guard let data = try? file.read(upToCount: limit + 1), data.count <= limit,
              let manifest = try? JSONDecoder().decode(Manifest.self, from: data) else { return nil }
        return Self(title: manifest.title, subtitle: manifest.subtitle, author: manifest.author,
                    chapters: sidebarChapters(manifest.chapters, path: ""), isProvisional: manifest.provisional == true)
    }

    private struct Manifest: Decodable {
        let title: String
        let subtitle: String?
        let author: String?
        let chapters: [Node]
        let provisional: Bool?
    }

    private struct Node: Decodable {
        let title: String
        let number: String?
        let chapter: String?
        let children: [Node]?
    }

    private static func sidebarChapters(_ nodes: [Node], path: String) -> [SidebarChapter] {
        nodes.enumerated().map { index, node in
            let nodePath = "\(path)/\(index)"
            return SidebarChapter(id: node.chapter ?? nodePath, title: node.title, number: node.number,
                                  position: node.chapter.map { ReadingPosition(chapter: $0, chapterTitle: node.title) },
                                  children: sidebarChapters(node.children ?? [], path: nodePath))
        }
    }
}
