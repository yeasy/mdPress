import Foundation

/// A saved preview is shown only while it is what a new build would make.
@main
struct SavedPreviewTests {
    static let files = FileManager.default

    static func main() throws {
        let root = files.temporaryDirectory.appendingPathComponent("saved-preview-\(UUID())", isDirectory: true)
            .resolvingSymlinksInPath()
        try files.createDirectory(at: root, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        defer { try? files.removeItem(at: root) }
        try verifyInputs(in: root.appendingPathComponent("inputs", isDirectory: true))
        try verifyStore(in: root.appendingPathComponent("store", isDirectory: true))
        precondition(SavedPreview.store(environment: ["MDPRESS_DISABLE_CACHE": "1"]) == nil)
        precondition(SavedPreview.store(environment: ["MDPRESS_CACHE_DIR": "/tmp/x"])?.path == "/tmp/x/reader-previews")
        print("Saved preview tests passed")
    }

    static func write(_ text: String, to file: URL) throws {
        try files.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
        try Data(text.utf8).write(to: file)
    }

    static func verifyInputs(in root: URL) throws {
        let book = root.appendingPathComponent("project/zh", isDirectory: true)
        let chapter = book.appendingPathComponent("chapter.md")
        try write("# One", to: chapter)
        try write("* [One](chapter.md)", to: book.appendingPathComponent("SUMMARY.md"))
        try write("ref: refs/heads/main", to: root.appendingPathComponent("project/.git/HEAD"))
        try write("picture", to: root.appendingPathComponent("project/shared/a.png"))

        func digest() -> String? { BookInputs(book)?.digest }
        var last = digest()
        precondition(last != nil && last == digest(), "An untouched book keeps its digest")
        func expectChange(_ what: String, _ change: () throws -> Void) rethrows {
            try change()
            let now = digest()
            precondition(now != nil && now != last, "\(what) must be noticed")
            last = now
        }
        func expectSame(_ what: String, _ change: () throws -> Void) rethrows {
            try change()
            precondition(digest() == last, "\(what) does not change the book")
        }

        try expectSame("Finder's own file") { try write("x", to: book.appendingPathComponent(".DS_Store")) }
        try expectSame("Git's object store") {
            try write("x", to: root.appendingPathComponent("project/.git/objects/ab/cd"))
        }
        try expectSame("A file outside the project") { try write("x", to: root.appendingPathComponent("other.md")) }
        try expectChange("An edit of equal length with the old date") {
            let date = try files.attributesOfItem(atPath: chapter.path)[.modificationDate]!
            try Data("# Two".utf8).write(to: chapter)
            try files.setAttributes([.modificationDate: date], ofItemAtPath: chapter.path)
        }
        try expectChange("A new file") { try write("x", to: book.appendingPathComponent("new.md")) }
        try expectChange("A renamed file") {
            try files.moveItem(at: book.appendingPathComponent("new.md"), to: book.appendingPathComponent("moved.md"))
        }
        try expectChange("A removed file") { try files.removeItem(at: book.appendingPathComponent("moved.md")) }
        try expectChange("A hidden asset folder") {
            try write("x", to: book.appendingPathComponent(".gitbook/assets/a.png"))
        }
        try expectChange("A commit") {
            try write("commit", to: root.appendingPathComponent("project/.git/logs/HEAD"))
        }

        // The languages of a project share the pictures beside LANGS.md.
        try expectChange("The list of languages") {
            try write("* [中文](zh)", to: root.appendingPathComponent("project/LANGS.md"))
        }
        try expectChange("A shared picture") { try write("edited!", to: root.appendingPathComponent("project/shared/a.png")) }

        // Links: a file elsewhere is followed, a folder elsewhere cannot be.
        let link = book.appendingPathComponent("link.md")
        try expectChange("A link to a file elsewhere") {
            try files.createSymbolicLink(at: link, withDestinationURL: root.appendingPathComponent("other.md"))
        }
        try expectChange("An edit behind a link") { try write("y", to: root.appendingPathComponent("other.md")) }
        try expectChange("A link that broke") { try files.removeItem(at: root.appendingPathComponent("other.md")) }
        try expectChange("A link to a chapter of the book") {
            try files.removeItem(at: link)
            try files.createSymbolicLink(atPath: link.path, withDestinationPath: "chapter.md")
        }
        try files.removeItem(at: link)
        try files.createDirectory(at: root.appendingPathComponent("elsewhere"), withIntermediateDirectories: false)
        try files.createSymbolicLink(at: link, withDestinationURL: root.appendingPathComponent("elsewhere"))
        precondition(digest() == nil, "A linked folder elsewhere cannot be vouched for")
        try files.removeItem(at: link)
        precondition(digest() != nil)
        try files.removeItem(at: root.appendingPathComponent("project/.git"))
        try write("gitdir: /elsewhere", to: root.appendingPathComponent("project/.git"))
        precondition(digest() == nil, "A worktree keeps its history elsewhere")

        let before = Date()
        precondition(FileListing(book, times: true)!.changed < before)
        Thread.sleep(forTimeInterval: 0.01)
        try files.removeItem(at: chapter)
        precondition(FileListing(book, times: true)!.changed > before, "A removal dates its folder")
        precondition(FileListing(root.appendingPathComponent("absent"), times: true) == nil)
    }

    static func verifyStore(in root: URL) throws {
        let store = root.appendingPathComponent("cache/reader-previews", isDirectory: true)
        try files.createDirectory(at: store.deletingLastPathComponent(), withIntermediateDirectories: true,
                                  attributes: [.posixPermissions: 0o700])
        let book = root.appendingPathComponent("book", isDirectory: true)
        let site = root.appendingPathComponent("built/Reader", isDirectory: true)
        let engine = root.appendingPathComponent("engine")
        let page = site.appendingPathComponent("part/index.html")
        try write("engine", to: engine)
        try write("# One", to: book.appendingPathComponent("chapter.md"))
        try write("<p>One</p>", to: page)

        func open(_ language: String = "en") -> SavedPreview? {
            SavedPreview.open(book, engine: engine, language: language, in: store)
        }
        func save(started: Date = .now, provisional: Bool = false) {
            SavedPreview.save(site, of: book, engine: engine, language: "en", started: started,
                              provisional: provisional, in: store)
        }
        func close(_ preview: SavedPreview?) { preview.map { try? files.removeItem(at: $0.site.deletingLastPathComponent()) } }
        func isCurrent() -> Bool {
            let preview = open()
            precondition(preview != nil)
            defer { close(preview) }
            return preview!.isCurrent(for: book)
        }

        precondition(open() == nil, "Nothing is saved yet")
        Thread.sleep(forTimeInterval: 0.01)
        save()
        guard let saved = open() else { preconditionFailure("The preview comes back") }
        precondition(SavedPreview.isSame(saved.site, site) && saved.isCurrent(for: book))
        try write("<p>Changed</p>", to: saved.site.appendingPathComponent("part/index.html"))
        precondition(!SavedPreview.isSame(saved.site, site))
        close(saved)
        precondition(isCurrent(), "The copy being read is separate from the saved one")
        precondition(open("zh-Hans") == nil, "Each interface language has its own")

        try write("# Two", to: book.appendingPathComponent("chapter.md"))
        precondition(!isCurrent(), "An edited book has to be built again")
        save(started: .now.addingTimeInterval(-60))
        precondition(!isCurrent(), "A file changed during the build: the pages may hold either version")
        save()
        precondition(isCurrent())
        save(provisional: true)
        precondition(!isCurrent(), "The engine asked for another build")

        save()
        let entry = try files.contentsOfDirectory(at: store, includingPropertiesForKeys: nil)
        precondition(entry.count == 1, "Saving replaces the earlier copy and leaves nothing behind")
        try files.removeItem(at: entry[0].appendingPathComponent("Reader/part/index.html"))
        precondition(open() == nil, "A damaged copy is not shown")
        save()
        try write("a newer engine", to: engine)
        precondition(open() == nil, "Another engine may build other pages")

        save()
        try files.setAttributes([.posixPermissions: 0o777], ofItemAtPath: store.path)
        precondition(open() == nil, "Pages somebody else can write are not shown")
        try files.setAttributes([.posixPermissions: 0o700], ofItemAtPath: store.path)
        close(open())

        // The indexes the app made of the pages come back with them.
        try write("[1]", to: site.appendingPathComponent("search-index.json"))
        save()
        let made = site.deletingLastPathComponent().appendingPathComponent("passages.index")
        try write("index", to: made)
        func addIndexes() { SavedPreview.addIndexes(of: site, to: book, language: "en", in: store) }
        func openedIndex() -> String? {
            let preview = open()
            precondition(preview != nil && SavedPreview.isSame(preview!.site, site), "Indexes leave the pages as they are")
            defer { close(preview) }
            return try? String(contentsOf: preview!.site.deletingLastPathComponent().appendingPathComponent("passages.index"),
                               encoding: .utf8)
        }
        precondition(openedIndex() == nil)
        addIndexes()
        precondition(openedIndex() == "index")
        try write("newer index", to: made)
        addIndexes()
        precondition(openedIndex() == "newer index")
        try files.removeItem(at: made)
        save()
        precondition(openedIndex() == "newer index", "A build that changed no text keeps them")
        try write("[3]", to: site.appendingPathComponent("search-index.json"))
        save()
        precondition(openedIndex() == nil, "A build with other text starts without them")
        try write("index", to: made)
        save()
        precondition(openedIndex() == "index", "Indexes made before the pages were saved are saved with them")
        try files.removeItem(at: made)
        try write("[1]", to: site.appendingPathComponent("search-index.json"))
        save()
        try write("[2]", to: site.appendingPathComponent("search-index.json"))
        try write("stale index", to: made)
        addIndexes()
        try write("[1]", to: site.appendingPathComponent("search-index.json"))
        precondition(openedIndex() == nil, "An index of other pages is not added")

        for index in 0..<25 {
            SavedPreview.save(site, of: root.appendingPathComponent("book \(index)"), engine: engine, language: "en",
                              started: .now, provisional: true, in: store)
        }
        let kept = try files.contentsOfDirectory(at: store, includingPropertiesForKeys: nil).count
        precondition(kept == 20, "Only the books read last are kept, not \(kept)")
        SavedPreview.remove(root.appendingPathComponent("book 24"), in: store)
        precondition(try! files.contentsOfDirectory(at: store, includingPropertiesForKeys: nil).count == 19)
        SavedPreview.remove(in: store)
        precondition(!files.fileExists(atPath: store.path))
    }
}
