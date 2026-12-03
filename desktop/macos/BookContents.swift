import Foundation

struct BookContents: Sendable {
    let title: String
    let subtitle: String?
    let author: String?
    let chapters: [SidebarChapter]

    static func load(from directory: URL) -> Self? {
        let limit = 32 * 1024 * 1024
        let url = directory.appendingPathComponent("reader-contents.json")
        guard let file = try? FileHandle(forReadingFrom: url) else { return nil }
        defer { try? file.close() }
        guard let data = try? file.read(upToCount: limit + 1), data.count <= limit,
              let manifest = try? JSONDecoder().decode(Manifest.self, from: data) else { return nil }
        return Self(title: manifest.title, subtitle: manifest.subtitle, author: manifest.author,
                    chapters: sidebarChapters(manifest.chapters, path: ""))
    }

    private struct Manifest: Decodable {
        let title: String
        let subtitle: String?
        let author: String?
        let chapters: [Node]
    }

    private struct Node: Decodable {
        let title: String
        let chapter: String?
        let children: [Node]?
    }

    private static func sidebarChapters(_ nodes: [Node], path: String) -> [SidebarChapter] {
        nodes.enumerated().map { index, node in
            let nodePath = "\(path)/\(index)"
            return SidebarChapter(id: node.chapter ?? nodePath, title: node.title,
                                  position: node.chapter.map { ReadingPosition(chapter: $0, chapterTitle: node.title) },
                                  children: sidebarChapters(node.children ?? [], path: nodePath))
        }
    }
}
