import Foundation

@main
struct ReaderPageStatsTests {
    static func main() throws {
        let note = """
            ---
            title: AI 的密码学突破
            date: 2026-12-06
            tags:
              - AI
            summary: 不算正文
            ---
            # AI 的密码学突破

            一周之内，RSA-2048 isn't broken. See [the notes](notes/a.md) and <b>bold</b>.
            """
        let measured = ReaderPageStats.measure(note)
        // 8 CJK in the heading, 4 in 一周之内; RSA, 2048, isn't, broken, See, the, notes, bold.
        precondition(measured.words == 20, "words: \(measured.words)")
        precondition(measured.properties == 4, "properties: \(measured.properties)")
        precondition(measured.characters > measured.words)
        let windows = note.replacingOccurrences(of: "\n", with: "\r\n")
        let mixed = note.replacingOccurrences(of: "---\n", with: "---\r\n")
        for variant in [windows, "\u{FEFF}" + windows, mixed, "\u{FEFF}" + mixed] {
            precondition(ReaderPageStats.measure(variant) == measured, "Line endings changed the document counts")
        }
        precondition(ReaderPageStats.measure("---\r\nnot: closed\r\n# Body").properties == 0)
        precondition(ReaderPageStats.measure("---\nnot: closed\n# Body").properties == 0)
        precondition(ReaderPageStats.measure("Plain words only").words == 3)

        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: root) }
        try FileManager.default.createDirectory(at: root.appendingPathComponent("2026/notes"),
                                                withIntermediateDirectories: true)
        let files = [
            "2026/notes/target.md": "# Target",
            "2026/linker.md": "See [target](notes/target.md#part).",
            "2026/notes/wiki.md": "Read [[target|the target]].",
            "2026/html.md": "Built page: [t](notes/target.html)",
            "2026/elsewhere.md": "A [target](other/target.md) with the same name.",
            "2026/web.md": "Online: [target](https://example.com/target.md)",
            "SUMMARY.md": "* [Target](2026/notes/target.md)",
        ]
        for (path, text) in files {
            try Data(text.utf8).write(to: root.appendingPathComponent(path))
        }
        let snapshot = try FolderProjectSnapshot.scan(in: root)
        let texts = files.map { (path: $0.key, text: $0.value) }
        let backlinks = ReaderPageStats.backlinks(to: "2026/notes/target.md", in: texts, snapshot: snapshot)
        precondition(backlinks == ["2026/html.md", "2026/linker.md", "2026/notes/wiki.md"], "backlinks: \(backlinks)")
        print("ok    reader-page-stats")
    }
}
