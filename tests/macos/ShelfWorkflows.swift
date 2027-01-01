import AppKit
import ImageIO
import SwiftUI

/// cacheDisplay draws shadows upside down, so the pictures take the window.
@_silgen_name("CGWindowListCreateImage")
private func windowPicture(_ bounds: CGRect, _ options: UInt32, _ window: UInt32, _ imageOptions: UInt32) -> Unmanaged<CGImage>?

/// A folder of books opens as a shelf, and its books lead back to it.
@main
struct ShelfWorkflows {
    private static let engine = URL(fileURLWithPath: CommandLine.arguments[1])

    @MainActor
    static func main() async throws {
        let environment = ProcessInfo.processInfo.environment
        NSApplication.shared.setActivationPolicy(.accessory)
        let root = URL(fileURLWithPath: NSTemporaryDirectory()).resolvingSymlinksInPath().appendingPathComponent("shelf-\(UUID())", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        // The reader's own cache and history stay out of it.
        setenv("MDPRESS_CACHE_DIR", root.appendingPathComponent("cache").path, 1)
        unsetenv("MDPRESS_DISABLE_CACHE")
        let domain = Bundle.main.bundleIdentifier ?? ProcessInfo.processInfo.processName
        UserDefaults.standard.removePersistentDomain(forName: domain)
        defer {
            ReadingHistory.flush()
            UserDefaults.standard.removePersistentDomain(forName: domain)
        }

        if let pictures = environment["MDPRESS_SNAPSHOT_DIR"], let library = environment["MDPRESS_SNAPSHOT_SHELF"] {
            try await takePictures(of: URL(fileURLWithPath: library), to: URL(fileURLWithPath: pictures))
            return
        }
        verifyArrangement()
        try verifyHistory(in: root)
        try verifyOldHistory()
        try await verifyHistoryWrites(in: root)
        try verifyOlderVersion(in: root)
        try await verifyLateEngine(in: root)
        try await verifyCovers(in: root)
        try await verifyOpening(in: root)
        print("Shelf checks passed")
    }

    // MARK: Fixtures

    private static func write(_ text: String, _ path: String, in root: URL) throws {
        let file = root.appendingPathComponent(path)
        try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
        try Data(text.utf8).write(to: file)
    }

    private static func makeBook(_ path: String, title: String, chapters: Int = 4, in root: URL) throws {
        let list = (1...chapters).map { "* [Chapter \($0)](\($0).md)" }.joined(separator: "\n")
        try write("# Summary\n\n\(list)\n", "\(path)/SUMMARY.md", in: root)
        try write("book:\n  title: \(title)\n", "\(path)/book.yaml", in: root)
        for chapter in 1...chapters { try write("# Chapter \(chapter)\n\nText of it.\n", "\(path)/\(chapter).md", in: root) }
    }

    // MARK: Checks

    private static func verifyArrangement() {
        func book(_ id: String, _ title: String, group: String? = nil) -> ShelfBook { ShelfBook(id: id, group: group, title: title) }
        let books = [book("go", "Learn Go"), book("docker_practice", "Docker 从入门到实践"), book("ai/agent", "智能体 AI 指南", group: "ai"),
                     book("ai/prompt", "提示词工程", group: "ai")]
        func arrange(_ search: String = "", sort: ShelfSort = .recent, recent: [String] = ["ai/prompt", "go"],
                     started: Set<String> = ["ai/prompt"], continuing: Int = 3) -> ShelfArrangement {
            ShelfArrangement(books: books, recent: recent, started: started, sort: sort, search: search, continuing: continuing)
        }
        let all = arrange()
        precondition(all.continuing.map(\.id) == ["ai/prompt"])
        precondition(all.sections.map { $0.books.map(\.id) } == [["go", "docker_practice"], ["ai/agent"]])
        precondition(arrange(sort: .name).continuing.isEmpty && arrange(sort: .name).sections.flatMap(\.books).count == 4)
        precondition(arrange(recent: [], started: []).continuing.isEmpty, "A new shelf has nothing to continue")
        // Every word has to match a title, a group or a folder, in any order and case.
        func found(_ search: String) -> Set<String> {
            let result = arrange(search)
            precondition(result.continuing.isEmpty)
            return Set(result.sections.flatMap(\.books).map(\.id))
        }
        precondition(found("实践 DOCKER") == ["docker_practice"])
        precondition(found("practice") == ["docker_practice"])
        precondition(found("AI 智能体") == ["ai/agent"])
        precondition(found("ai 提示词") == ["ai/prompt"], "The group counts")
        precondition(found("docker go").isEmpty && arrange("docker go").isEmpty)
        // Arrow keys: the band is a row of its own, and a short row keeps to its end.
        precondition(all.book(.down, of: nil, columns: 3) == "ai/prompt")
        precondition(all.book(.down, of: "ai/prompt", columns: 3) == "go")
        precondition(all.book(.right, of: "go", columns: 3) == "docker_practice")
        precondition(all.book(.right, of: "docker_practice", columns: 3) == "ai/agent")
        precondition(all.book(.down, of: "docker_practice", columns: 3) == "ai/agent")
        precondition(all.book(.up, of: "ai/prompt", columns: 3) == "ai/prompt")
        precondition(all.book(.down, of: "go", columns: 1) == "docker_practice")
    }

    @MainActor
    private static func verifyHistory(in root: URL) throws {
        let suite = "io.github.yeasy.mdpress.shelf.tests.\(UUID())"
        let defaults = UserDefaults(suiteName: suite)!
        defer {
            ReadingHistory.flush()
            defaults.removePersistentDomain(forName: suite)
        }
        let history = ReadingHistory(defaults: defaults)
        var first: RecentBook?
        for index in 1...24 {
            let folder = root.appendingPathComponent("history/Book \(index)", isDirectory: true)
            try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            let book = history.recordOpening(folder)
            history.savePosition(ReadingPosition(chapter: "c\(index).html", chapterTitle: "C\(index)"), for: book.id,
                                 progress: Double(index) / 100, title: "Title \(index)")
            if index == 1 { first = book }
        }
        precondition(history.books.count == 24 && history.recent.count == 10, "Menus list ten books, and no place is lost")
        let oldest = history.books.last!
        precondition(oldest.id == first?.id && oldest.progress == 0.01 && oldest.title == "Title 1")
        precondition(history.recordOpening(oldest.lastLocation).progress == 0.01)
        // A chapter whose place in the book is not known makes the progress unknown.
        history.savePosition(ReadingPosition(chapter: "other.html"), for: oldest.id)
        precondition(history.books.first?.progress == nil)

        let choices = FolderOpeningChoices(defaults: defaults)
        let folder = root.appendingPathComponent("history/Book 1"), identity = FolderIdentity(folder)!
        precondition(choices.way(of: identity) == nil)
        choices.remember(.folder, for: identity)
        choices.remember(.shelf, for: FolderIdentity(root.appendingPathComponent("history/Book 2"))!)
        let renamed = root.appendingPathComponent("history/Renamed")
        try FileManager.default.moveItem(at: folder, to: renamed)
        precondition(FolderOpeningChoices(defaults: defaults).way(of: FolderIdentity(renamed)!) == .folder, "The choice follows the folder")
        choices.remember(.shelf, for: identity)
        precondition(choices.way(of: identity) == .shelf)
        choices.clear()
        precondition(choices.way(of: identity) == nil)
    }

    /// The history as version 0.46 wrote it, without the fields a shelf added.
    @MainActor
    private static func verifyOldHistory() throws {
        let suite = "io.github.yeasy.mdpress.shelf.tests.\(UUID())"
        let defaults = UserDefaults(suiteName: suite)!
        defer {
            ReadingHistory.flush()
            defaults.removePersistentDomain(forName: suite)
        }
        let old: [[String: Any]] = [["id": "6F0C8B7E-54C4-4C53-9E0B-0D6E5A3C1F11", "name": "guide", "path": "/Books/guide",
                                    "position": ["chapter": "3.html", "offset": 12.0, "chapterTitle": "Third"]]]
        defaults.set(try PropertyListSerialization.data(fromPropertyList: old, format: .binary, options: 0), forKey: "recentBooks")
        let books = ReadingHistory(defaults: defaults).books
        precondition(books.count == 1 && books[0].position?.chapterTitle == "Third" && books[0].progress == nil && !books[0].isShelf)
        precondition(books[0].isBeingRead && books[0].progressLabel == nil)
    }

    /// The place moves many times a second while a page scrolls.
    @MainActor
    private static func verifyHistoryWrites(in root: URL) async throws {
        let suite = "io.github.yeasy.mdpress.shelf.tests.\(UUID())"
        let defaults = UserDefaults(suiteName: suite)!
        defer {
            ReadingHistory.flush()
            defaults.removePersistentDomain(forName: suite)
        }
        let window = ReadingHistory(defaults: defaults), other = ReadingHistory(defaults: UserDefaults(suiteName: suite)!)
        func written() -> [Data?] { ["recentBooks", "readingHistory"].map { defaults.data(forKey: $0) } }
        func place(_ offset: Double) -> ReadingPosition { ReadingPosition(chapter: "a.html", offset: offset) }
        let folders = ["A", "B"].map { root.appendingPathComponent("writes/\($0)", isDirectory: true) }
        for folder in folders { try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true) }
        let book = window.recordOpening(folders[0])
        let before = written()
        for offset in 1...50 { window.savePosition(place(Double(offset)), for: book.id, progress: 0.5) }
        precondition(written() == before, "Scrolling writes nothing by itself")
        precondition(other.books.first?.position == place(50) && other.books.first?.progress == 0.5, "Other windows see the place at once")
        // It is written while the reader goes on, and the last place follows.
        try await until("the place to be written") { written() != before }
        window.savePosition(place(60), for: book.id)
        let once = written()
        try await until("the last place to be written") { written() != once }
        // Leaving a book writes at once, without holding up what opens next.
        window.savePosition(place(70), for: book.id)
        ReadingHistory.write()
        window.savePosition(place(80), for: book.id)
        other.recordOpening(folders[1])
        try await Task.sleep(for: .milliseconds(200))
        precondition(window.books.map(\.name) == ["B", "A"] && window.books.last?.position == place(80), "A late write undid a newer one")
        // Quitting keeps the last place.
        window.savePosition(place(90), for: book.id)
        ReadingHistory.flush()
        for data in written() {
            let stored = try PropertyListDecoder().decode([RecentBook].self, from: data!)
            precondition(stored.map(\.name) == ["B", "A"] && stored.last?.position == place(90))
        }
        window.savePosition(place(100), for: book.id)
        window.clear()
        ReadingHistory.flush()
        precondition(written() == [nil, nil], "A cleared history stays so")
    }

    /// Version 0.46 reads ten books and writes ten back, without the fields it
    /// does not know.
    @MainActor
    private static func verifyOlderVersion(in root: URL) throws {
        let suite = "io.github.yeasy.mdpress.shelf.tests.\(UUID())"
        let defaults = UserDefaults(suiteName: suite)!
        defer {
            ReadingHistory.flush()
            defaults.removePersistentDomain(forName: suite)
        }
        let history = ReadingHistory(defaults: defaults)
        func folder(_ name: String) throws -> URL {
            let folder = root.appendingPathComponent("older/\(name)", isDirectory: true)
            try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            return folder
        }
        for index in 1...15 {
            let book = history.recordOpening(try folder("\(index)"), shelfCount: index == 15 ? 3 : nil)
            history.savePosition(ReadingPosition(chapter: "\(index).html"), for: book.id, progress: 0.5, title: "Title \(index)")
        }
        ReadingHistory.flush()
        func older(_ change: (inout [[String: Any]]) -> Void) throws {
            let data = defaults.data(forKey: "recentBooks")!
            var books = try PropertyListSerialization.propertyList(from: data, format: nil) as! [[String: Any]]
            precondition(books.count <= 10, "The older version finds what it can keep")
            for index in books.indices { for key in ["title", "progress", "shelfCount"] { books[index][key] = nil } }
            change(&books)
            defaults.set(try PropertyListSerialization.data(fromPropertyList: Array(books.prefix(10)), format: .binary, options: 0), forKey: "recentBooks")
        }
        func names() -> [String] { history.books.map(\.name) }
        let all = history.books
        try older { _ in }
        precondition(history.books == all, "Only starting the older version changes nothing")
        // It reads on in one book, and opens a new one and one beyond its ten.
        let scratch = UserDefaults(suiteName: suite + ".scratch")!
        defer { scratch.removePersistentDomain(forName: suite + ".scratch") }
        let opened = ReadingHistory(defaults: scratch)
        opened.recordOpening(try folder("new"))
        opened.savePosition(ReadingPosition(chapter: "later.html"), for: opened.recordOpening(try folder("2")).id)
        ReadingHistory.flush()
        let added = try PropertyListSerialization.propertyList(from: scratch.data(forKey: "recentBooks")!, format: nil) as! [[String: Any]]
        try older { books in
            books[3]["position"] = ["chapter": "12.html", "offset": 40.0]
            books[4]["position"] = ["chapter": "other.html", "offset": 0.0]
            books = added + books
        }
        precondition(names() == ["2", "new", "15", "14", "13", "12", "11", "10", "9", "8", "7", "6", "5", "4", "3", "1"], "\(names())")
        let merged = Dictionary(uniqueKeysWithValues: history.books.map { ($0.name, $0) })
        precondition(merged["2"]?.position?.chapter == "later.html" && merged["2"]?.title == "Title 2" && merged["2"]?.progress == nil)
        precondition(merged["12"]?.position?.offset == 40 && merged["12"]?.progress == 0.5)
        precondition(merged["11"]?.position?.chapter == "other.html" && merged["11"]?.progress == nil)
        precondition(merged["15"]?.shelfCount == 3 && merged["1"] == all.last && merged["6"]?.position?.chapter == "6.html")
        // The next write makes both lists one again.
        history.recordOpening(try folder("1"))
        try older { $0.remove(at: 2) }
        precondition(names().count == 15 && !names().contains("new"), "A book removed there is gone: \(names())")
        defaults.removeObject(forKey: "recentBooks")
        precondition(history.books.isEmpty, "A history cleared there is cleared")
    }

    /// An engine that is slow to start does not turn a shelf into a folder.
    @MainActor
    private static func verifyLateEngine(in root: URL) async throws {
        let library = root.appendingPathComponent("late", isDirectory: true)
        try makeBook("go", title: "Learn Go", in: library)
        try makeBook("rust", title: "Learn Rust", in: library)
        func script(_ name: String, _ text: String) throws -> URL {
            try write("#!/bin/sh\n" + text, name, in: root)
            let file = root.appendingPathComponent(name)
            try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: file.path)
            return file
        }
        let stuck = try script("stuck", "exec sleep 60\n")
        let slow = try script("slow", "sleep 1\nexec '\(engine.path)' \"$@\"\n")
        func find(_ engine: URL, choice: FolderOpeningChoices.Way? = nil, wasShelf: Bool = false) async -> (FolderOpeningChoices.Way, Int) {
            let found = await ShelfListing.find(in: library, choice: choice, wasShelf: wasShelf, engine: engine, timeout: 0.3)
            return (found.way, found.books.count)
        }
        let unknown = await find(stuck)
        precondition(unknown == (.folder, 0), "A new folder does not wait")
        for (choice, wasShelf) in [(FolderOpeningChoices.Way.shelf, false), (nil, true)] {
            let waited = await find(slow, choice: choice, wasShelf: wasShelf)
            precondition(waited == (.shelf, 2), "A known shelf waits for its books")
        }
        let listing = await ShelfListing.read(library, engine: engine)!
        ShelfStore.save(listing, of: library)
        let kept = await find(stuck)
        precondition(kept == (.shelf, 2), "A kept listing stands in for the engine")
        let asFolder = await find(stuck, choice: .folder)
        precondition(asFolder == (.folder, 0))

        // A shelf that is open when the history is cleared leaves nothing behind.
        let shelf = BookShelf(root: library, engine: engine)
        ShelfStore.remove()
        shelf.refresh()
        await shelf.finishRefresh()
        precondition(shelf.books.count == 2 && ShelfStore.listing(of: library) == nil)
        shelf.open {}
        await shelf.finishRefresh()
        precondition(ShelfStore.listing(of: library) != nil, "Opened again, it is kept again")
    }

    private static func verifyCovers(in root: URL) async throws {
        func save(_ color: CGColor, to file: URL, modified: Date) throws {
            let context = CGContext(data: nil, width: 900, height: 1200, bitsPerComponent: 8, bytesPerRow: 0,
                                    space: CGColorSpace(name: CGColorSpace.sRGB)!, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
            context.setFillColor(color)
            context.fill(CGRect(x: 0, y: 0, width: 900, height: 1200))
            let target = CGImageDestinationCreateWithURL(file as CFURL, "public.png" as CFString, 1, nil)!
            CGImageDestinationAddImage(target, context.makeImage()!, nil)
            precondition(CGImageDestinationFinalize(target))
            try FileManager.default.setAttributes([.modificationDate: modified], ofItemAtPath: file.path)
        }
        let file = root.appendingPathComponent("cover.png")
        try save(CGColor(red: 1, green: 0, blue: 0, alpha: 1), to: file, modified: Date(timeIntervalSinceNow: -100))
        let covers = CoverThumbnails()
        precondition(covers.cached(file.path, pixels: 200) == nil)
        let first = await covers.image(file.path, pixels: 200)
        precondition(first?.height == 200 && first?.width == 150)
        let again = await covers.image(file.path, pixels: 200)
        precondition(again === first && covers.cached(file.path, pixels: 200) === first, "A cover is made once")
        try save(CGColor(red: 0, green: 0, blue: 1, alpha: 1), to: file, modified: Date())
        let changed = await covers.image(file.path, pixels: 200)
        precondition(changed != nil && changed !== first, "A changed cover is made again")
        try Data("no picture".utf8).write(to: file)
        let broken = await covers.image(file.path, pixels: 200)
        precondition(broken == nil && covers.cached(file.path, pixels: 200) == nil)
    }

    @MainActor
    private static func verifyOpening(in root: URL) async throws {
        let library = root.appendingPathComponent("library", isDirectory: true)
        try makeBook("go", title: "Learn Go", in: library)
        try makeBook("rust", title: "Learn Rust", in: library)
        try write("title: [broken\n", "broken/book.yaml", in: library)
        try write("# Note\n", "notes/note.md", in: library)
        let mixed = root.appendingPathComponent("mixed", isDirectory: true)
        for index in 1...5 { try write("x", "project\(index)/.git/HEAD", in: mixed) }
        try makeBook("one", title: "One", in: mixed)
        try makeBook("two", title: "Two", in: mixed)

        // A library opens as a shelf, without what is no book.
        let fixture = ShelfFixture()
        await fixture.open(library)
        guard let shelf = fixture.shelf else { preconditionFailure("A library opens as a shelf") }
        precondition(fixture.manuscript == nil && fixture.identity == library && !fixture.canReturn)
        await shelf.finishRefresh()
        precondition(shelf.books.map(\.id) == ["broken", "go", "rust"])
        precondition(shelf.books.map(\.title) == ["broken", "Learn Go", "Learn Rust"] && shelf.books[0].problem?.isEmpty == false)
        precondition(ShelfStore.listing(of: library)?.books == shelf.books, "The shelf is kept for next time")
        precondition(ShelfStore.book(at: library.appendingPathComponent("go"))?.title == "Learn Go")

        // A book opens in place, and the way back shows how far it was read.
        await fixture.openFromShelf("go")
        try await until("the book to show") { fixture.readsBook }
        precondition(fixture.shelf == nil && fixture.canReturn && fixture.manuscript?.lastPathComponent == "go")
        fixture.remember(ReadingPosition(chapter: "3.html", fraction: 0.5, chapterTitle: "Chapter 3"))
        await fixture.returnToShelf()
        precondition(fixture.shelf === shelf && shelf.selection == "go" && fixture.manuscript == nil)
        let read = shelf.reading["go"]
        precondition(shelf.recent == ["go"] && read?.isBeingRead == true && read?.title == "Learn Go", "\(String(describing: read))")
        precondition(read?.progress.map { (0.4...0.9).contains($0) } == true, "\(String(describing: read?.progress))")

        // A book opened by itself leads back to the shelf it stands on.
        await fixture.open(library.appendingPathComponent("rust"))
        precondition(fixture.canReturn)
        await fixture.returnToShelf()
        precondition(fixture.shelf != nil)

        // The reader can have the folder instead, which is remembered.
        await fixture.showAsFolder()
        precondition(fixture.shelf == nil && fixture.manuscript == library && fixture.offer == nil && fixture.canReturn)
        await fixture.close()
        let second = ShelfFixture()
        await second.open(library)
        precondition(second.shelf == nil && second.manuscript == library && second.offer == nil)
        await second.showAsShelf()
        precondition(second.shelf != nil)

        // A folder with some books opens as before and offers the shelf.
        await second.open(mixed)
        precondition(second.shelf == nil && second.manuscript == mixed && second.offer == 2)
        second.dismissOffer()
        await second.open(library)
        precondition(second.shelf != nil)
        await second.open(mixed)
        precondition(second.offer == nil, "A dismissed offer does not come back")
        await second.showAsShelf()
        precondition(second.shelf?.books.count == 2)
        // A single book never asks.
        await second.open(library.appendingPathComponent("go"))
        precondition(second.offer == nil && second.shelf == nil)
        // Clearing the history forgets how folders were opened, too.
        await second.open(library)
        await second.shelf?.finishRefresh()
        second.clearRecent()
        second.shelf?.refresh()
        await second.shelf?.finishRefresh()
        precondition(FolderOpeningChoices().way(of: FolderIdentity(library)!) == nil && ShelfStore.listing(of: library) == nil)
        await second.close()

        // A book added to the folder comes to the shelf by itself.
        let watched = BookShelf(root: library, engine: engine)
        watched.refresh()
        await watched.finishRefresh()
        try makeBook("zig", title: "Learn Zig", in: library)
        try await until("the new book") { watched.books.contains { $0.title == "Learn Zig" } }
    }

    @MainActor
    private static func until(_ what: String, _ condition: () -> Bool) async throws {
        let deadline = ContinuousClock.now + .seconds(20)
        while !condition() {
            precondition(ContinuousClock.now < deadline, "Timed out waiting for \(what)")
            try await Task.sleep(for: .milliseconds(25))
        }
    }

    // MARK: Pictures

    /// Draws the shelf of a real folder: MDPRESS_SNAPSHOT_SHELF into MDPRESS_SNAPSHOT_DIR.
    @MainActor
    private static func takePictures(of library: URL, to target: URL) async throws {
        let library = library.resolvingSymlinksInPath()
        func picture(_ window: NSWindow, _ name: String) throws {
            window.displayIfNeeded()
            guard let image = windowPicture(.null, 1 << 3, UInt32(window.windowNumber), 1)?.takeRetainedValue() else { return }
            try NSBitmapImageRep(cgImage: image).representation(using: .png, properties: [:])?.write(to: target.appendingPathComponent("mac-\(name).png"))
        }
        func settle(_ fixture: ShelfFixture) async throws {
            for _ in 0..<5 {
                fixture.window.contentView?.layoutSubtreeIfNeeded()
                try await Task.sleep(for: .milliseconds(120))
            }
        }
        // Sample progress, which is not the reader's.
        let history = ReadingHistory()
        for (name, chapter, progress) in [("learning_pickleball", "Serve and Return", 0.55), ("prompt_engineering_guide", "附录", 1),
                                          ("claude_guide", "6.4 创建自定义 Skills", 0.88), ("docker_practice", "6.4 Nexus 3", 0.62),
                                          ("agentic_ai_guide", "4.1 工具使用概述与分类", 0.35)] {
            let folder = library.appendingPathComponent(name)
            guard FileManager.default.fileExists(atPath: folder.path) else { continue }
            let book = history.recordOpening(folder)
            history.savePosition(ReadingPosition(chapter: "x.html", chapterTitle: chapter), for: book.id, progress: progress)
        }
        var times: [String] = []
        for (scheme, dark) in [("light", false), ("dark", true)] {
            NSApp.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
            UserDefaults.standard.set(dark ? "dark" : "light", forKey: ReaderAppearance.preference)
            for layout in ["grid", "list"] {
                UserDefaults.standard.set(layout, forKey: "shelfLayout")
                for width in [1440, 900, 680] {
                    let fixture = ShelfFixture(width: CGFloat(width), height: 900)
                    let known = ShelfStore.listing(of: library) != nil
                    let time = await fixture.open(library)
                    let start = ContinuousClock.now
                    await fixture.shelf?.finishRefresh()
                    times.append("\(known ? "warm" : "cold") \(Int(time * 1000)) ms to the shelf, \((ContinuousClock.now - start).formatted(.units(allowed: [.milliseconds]))) more to read it")
                    try await settle(fixture)
                    try picture(fixture.window, "\(layout)-\(width)-\(scheme)")
                    await fixture.close()
                }
            }
            UserDefaults.standard.set("grid", forKey: "shelfLayout")
            // Bindings, groups, and a book that cannot be read.
            let samples = FileManager.default.temporaryDirectory.resolvingSymlinksInPath().appendingPathComponent("藏书", isDirectory: true)
            defer { try? FileManager.default.removeItem(at: samples) }
            for (path, title) in [("唐诗选读", "唐诗选读"), ("go", "Learn Go"), ("算法/图论", "图论与网络流"), ("算法/排序", "排序算法图解"),
                                  ("工具/git", "Git 工作手册：分支、合并与协作"), ("工具/shell", "The Unix Shell"), ("工具/vim", "Vim 实用技巧")] {
                try makeBook(path, title: title, in: samples)
            }
            try write("title: [broken\n", "概率/book.yaml", in: samples)
            let groups = ShelfFixture(width: 1100, height: 900)
            await groups.open(samples)
            await groups.shelf?.finishRefresh()
            groups.shelf?.selection = "go"
            try await settle(groups)
            try picture(groups.window, "groups-\(scheme)")
            groups.shelf?.search = "工具 git"
            try await settle(groups)
            try picture(groups.window, "search-\(scheme)")
            groups.shelf?.search = ""
            await groups.openFromShelf("go")
            try await until("the book") { groups.readsBook }
            try await settle(groups)
            try picture(groups.window, "book-\(scheme)")
            await groups.close()
            for index in 1...8 { try write("x", "project\(index)/.git/HEAD", in: samples) }
            let offer = ShelfFixture(width: 1100, height: 600)
            await offer.open(samples)
            try await settle(offer)
            try picture(offer.window, "offer-\(scheme)")
            await offer.close()
            for book in history.books where book.lastLocation.path.hasPrefix(samples.path) { history.remove(book.id) }
            let welcome = ShelfFixture(width: 1100, height: 760)
            try await settle(welcome)
            try picture(welcome.window, "welcome-\(scheme)")
            await welcome.close()
        }
        print(times.joined(separator: "\n"))
    }
}
