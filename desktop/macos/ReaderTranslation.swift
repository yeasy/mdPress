import AppKit
import SwiftUI

/// A page a reader shows, with what is needed to translate it. It answers the
/// messages of the script in ReaderTranslationBridge, whether or not it is on
/// the web.
@MainActor
protocol TranslationPage {
    var view: NSView { get }
    /// Which chapter the text belongs to, where the page does not say.
    var chapter: String { get }
    /// Whether nothing on it can move, as in a PDF. A translation then stands
    /// in place of the original, and a chapter is a printed page.
    var isFixed: Bool { get }
    func prepare()
    func call(_ message: String, _ arguments: [String: Any]) async throws -> Any?
    func send(_ message: String, _ arguments: [String: Any])
}

/// Translates the chapter being read where it stands, and the next one before
/// the reader gets there. Each window has one.
@MainActor
final class ReaderTranslation: ObservableObject {
    enum Mode: String, CaseIterable {
        case original, bilingual, translated

        var title: String {
            switch self {
            case .original: words("Original", "原文")
            case .bilingual: words("Bilingual", "双语对照")
            case .translated: words("Translation", "译文")
            }
        }
    }

    enum Choice: String, CaseIterable {
        case automatic, system, model
        static let preference = "readerTranslationEngine"
    }

    enum Status: Equatable {
        case idle
        case working(done: Int, total: Int)
        /// The chapter is in the reader's language already.
        case same
        case failed(String, needsSetup: Bool)
    }

    /// The book on screen. `next` gives the chapter that follows another,
    /// which the page may link to.
    struct Book {
        let id: String
        let title: String
        var chapterTitle: (String) -> String = { _ in "" }
        var next: (_ chapter: String, _ link: URL?) -> Chapter? = { _, _ in nil }
    }

    struct Chapter {
        let name: String
        let file: URL
        let type: String
    }

    @Published private(set) var mode = Mode.original
    @Published private(set) var status = Status.idle
    @Published private(set) var hasPage = false
    /// Whether the reader is looking at a passage that is not translated yet.
    @Published private(set) var isWaiting = false
    let system = SystemTranslator()
    /// Asks before the text of a book first goes to an AI service.
    var confirm: (AIConfiguration, NSWindow?) async -> Bool = ReaderTranslation.askToSend
    /// The AI service chosen in Settings, ready to use.
    var configured: () throws -> AIConfiguration = {
        let configuration = try AIConfiguration.configured()
        try configuration.validateStoredCredentials()
        return configuration
    }
    /// Stands in for the engine in tests.
    var makeEngine: ((TranslationKind, Book) -> any TranslationEngine)?

    private let cache: TranslationCache
    private let defaults: UserDefaults
    private var book: Book?
    private var page: (any TranslationPage)?
    private var kind: TranslationKind?
    private var engine: (any TranslationEngine)?
    /// The AI service the engine sends to, if it is a model.
    private var service: AIConfiguration?
    private var source: String?
    private var listening: Task<Void, Never>?
    private var workers: Task<Void, Never>?
    private var ahead: Task<Void, Never>?
    /// The passages of the next chapter being translated.
    private var aheadTexts: Set<String> = []
    private var learned: Set<String> = []
    /// The chapters that need no translation.
    private var native: Set<String> = []

    init(cache: TranslationCache? = nil, defaults: UserDefaults = .standard) {
        self.cache = cache ?? TranslationCache()
        self.defaults = defaults
        NotificationCenter.default.addObserver(forName: NSApplication.willTerminateNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.cache.save() }
        }
    }

    /// The last way of showing a translation, for a command that turns it on.
    var preferredMode: Mode {
        defaults.string(forKey: "readerTranslationMode").flatMap(Mode.init) ?? .bilingual
    }

    var language: String {
        defaults.string(forKey: TranslationLanguage.preference).flatMap(TranslationLanguage.match) ?? TranslationLanguage.preferred()
    }

    var choice: Choice {
        // Before macOS 15 there is nothing to choose from.
        SystemTranslator.isAvailable ? defaults.string(forKey: Choice.preference).flatMap(Choice.init) ?? .automatic : .model
    }

    /// Whether the page is one of a PDF.
    var isFixed: Bool { page?.isFixed == true }
    var modes: [Mode] { isFixed ? [.original, .translated] : Mode.allCases }

    var canClear: Bool { book.map { cache.hasAny(of: $0.id) } == true }

    // MARK: - The page

    /// A reader shows a page of a book, newly loaded.
    func show(_ page: any TranslationPage, of book: Book) {
        if self.book?.id != book.id {
            stopWork()
            mode = defaults.string(forKey: Self.key(book.id)).flatMap(Mode.init) ?? .original
        }
        self.book = book
        self.page = page
        if let pdf = page as? PDFTranslationPage {
            pdf.prepareJump = { [weak self] page in self?.expect(String(page)) }
            pdf.searchSaved = { [weak self] term, pages in
                guard let self, let kind else { return [:] }
                return await cache.pdfMatches(term, pages: pages, of: book.id, as: kind)
            }
            pdf.rememberReused = { [weak self] page, pairs in
                guard let self, let kind, !pairs.isEmpty else { return }
                let saved = cache.known(String(page), of: book.id, as: kind)
                let missing = pairs.filter { saved[$0.key] == nil }
                cache.add(missing, to: String(page), of: book.id, as: kind)
            }
        }
        if mode != .original, isFixed { mode = .translated }
        hasPage = true
        listening?.cancel()
        workers?.cancel()
        workers = nil
        learned = []
        native = []
        if status == .same { status = .idle }
        if mode != .original { begin() }
    }

    /// The reader no longer has this page.
    func hide(_ view: NSView) {
        guard page?.view === view else { return }
        stopWork()
        cache.save()
        page = nil
        book = nil
        // A closing window takes its page down while SwiftUI is taking its
        // views down, and macOS 26 ends the app if that publishes a change.
        Task {
            guard self.page == nil else { return }
            hasPage = false
            mode = .original
            status = .idle
        }
    }

    /// The page is about to turn to this chapter without loading. What is
    /// known of it should show at once.
    func expect(_ chapter: String) {
        guard mode != .original, let book, let kind, learned.insert(chapter).inserted else { return }
        let known = cache.known(chapter, of: book.id, as: kind)
        if !known.isEmpty { send("learn(pairs)", ["pairs": known]) }
    }

    // MARK: - Commands

    func setMode(_ mode: Mode) {
        guard let book, page != nil else { return }
        if mode == .original {
            defaults.removeObject(forKey: Self.key(book.id))
        } else {
            defaults.set(mode.rawValue, forKey: Self.key(book.id))
            // A PDF leaves no choice, so it says nothing about other books.
            if !isFixed { defaults.set(mode.rawValue, forKey: "readerTranslationMode") }
        }
        self.mode = mode
        if mode == .original {
            stopWork()
            status = .idle
            send("stop()")
        } else {
            begin()
        }
    }

    func toggle() { setMode(mode != .original ? .original : isFixed ? .translated : preferredMode) }

    func setLanguage(_ language: String) {
        defaults.set(language, forKey: TranslationLanguage.preference)
        restart()
    }

    func setChoice(_ choice: Choice) {
        defaults.set(choice.rawValue, forKey: Choice.preference)
        restart()
    }

    func retry() {
        guard mode != .original else { return }
        begin()
    }

    /// Translates the chapters on screen again.
    func translateAgain() {
        guard let page, let book, let kind, mode != .original else { return }
        stopWork()
        Task {
            for chapter in await chapters(on: page).keys { cache.remove(chapter, of: book.id, as: kind) }
            _ = try? await page.call("forget()", [:])
            begin()
        }
    }

    func clear() {
        guard let book else { return }
        let wasShown = mode != .original
        setMode(.original)
        cache.removeAll(of: book.id)
        send("forget()")
        if wasShown { objectWillChange.send() }
    }

    private func restart() {
        objectWillChange.send()
        guard mode != .original else { return }
        stopWork()
        send("stop()")
        begin()
    }

    // MARK: - Work

    private func stopWork() {
        listening?.cancel()
        workers?.cancel()
        ahead?.cancel()
        listening = nil
        workers = nil
        ahead = nil
        aheadTexts = []
        learned = []
        native = []
        source = nil
        kind = nil
        engine = nil
        service = nil
    }

    /// Whether the engine is still the one chosen in Settings. Once it is not,
    /// no more text goes to it, and the work goes on with the other one.
    private func isCurrent() -> Bool {
        guard let kind else { return false }
        if let (now, configuration) = try? chosen(), now == kind {
            switch (configuration, service) {
            case (nil, nil): return true
            case (let chosen?, let used?) where chosen.sameGenerationRoute(as: used): return true
            default: break
            }
        }
        restart()
        return false
    }

    private func send(_ call: String, _ arguments: [String: Any] = [:]) {
        page?.send(call, arguments)
    }

    private func begin() {
        guard let page, let book else { return }
        if engine != nil, !isCurrent() { return }
        if engine == nil {
            do {
                let (kind, configuration) = try chosen()
                if let configuration, !isAgreed(configuration) {
                    ask(configuration, page: page)
                    return
                }
                self.kind = kind
                service = configuration
                engine = makeEngine?(kind, book) ?? configuration.map { ModelTranslationEngine(language: kind.language, book: book.title, configuration: $0) }
                    ?? SystemTranslationEngine(language: kind.language, translator: system)
            } catch {
                status = .failed(error.localizedDescription, needsSetup: true)
                return
            }
        }
        guard let kind else { return }
        if case .failed = status { status = .idle }
        // The page draws what is known before it goes to the reader's place.
        let known = cache.known(page.chapter, of: book.id, as: kind)
        page.prepare()
        let anew = listening == nil || listening?.isCancelled == true
        send("start(settings)", ["settings": ["anew": anew, "mode": mode.rawValue, "language": kind.language, "engine": kind.engine.rawValue, "known": known,
                                              "taken": Array(aheadTexts)] as [String: Any]])
        guard anew else { return }
        learned = known.isEmpty ? [] : [page.chapter]
        listening = Task { [weak self] in await self?.listen(to: page) }
    }

    /// Which engine to use, and the AI service if it is a model.
    private func chosen() throws -> (TranslationKind, AIConfiguration?) {
        let choice = choice
        if choice != .system {
            do {
                return (.init(engine: .model, language: language), try configured())
            } catch {
                if choice == .model || !SystemTranslator.isAvailable { throw error }
            }
        }
        guard SystemTranslator.isAvailable else { throw SystemTranslator.Issue.unsupported }
        return (.init(engine: .system, language: language), nil)
    }

    private func listen(to page: any TranslationPage) async {
        // The call fails once the page is gone. The reader shows the next one.
        while !Task.isCancelled,
              let event = try? await page.call("event()", [:]) as? [String: Any], !Task.isCancelled {
            if let chapters = event["wanted"] as? [String] {
                await start(chapters, sample: event["sample"] as? String ?? "", on: page)
            }
            if let chapter = event["near"] as? String {
                prepareNext(after: name(chapter, on: page), link: (event["follow"] as? String).flatMap(URL.init(string:)))
            }
            await report(on: page)
        }
    }

    /// EPUB and HTML pages do not name their chapter, a book's pages do.
    private func name(_ chapter: String, on page: any TranslationPage) -> String {
        chapter.isEmpty ? page.chapter : chapter
    }

    private func start(_ chapters: [String], sample: String, on page: any TranslationPage) async {
        guard let book, let kind else { return }
        let chapters = chapters.map { name($0, on: page) }.filter { !native.contains($0) }
        guard !chapters.isEmpty else { return }
        var isNew = false
        for chapter in chapters {
            let known = cache.known(chapter, of: book.id, as: kind)
            if known.isEmpty { isNew = true }
            else if learned.insert(chapter).inserted { await learn(known, on: page) }
        }
        if isNew, chapters.count == 1, TranslationLanguage.isAlready(sample, in: kind.language) {
            native.insert(chapters[0])
            status = .same
            return
        }
        guard workers == nil, let engine, !Task.isCancelled, isCurrent() else { return }
        if source == nil || isNew { source = TextLanguage.dominant(in: sample) }
        let source = source
        workers = Task { [weak self] in
            do {
                try await withThrowingTaskGroup(of: Void.self) { group in
                    for index in 0..<engine.parallel {
                        group.addTask { try await self?.work(on: page, with: engine, from: source, isFirst: index == 0) }
                    }
                    try await group.waitForAll()
                }
                guard !Task.isCancelled, let self else { return }
                workers = nil
                await prune(on: page)
                await report(on: page)
                // Anything the page found out about in the meantime.
                send("announce()")
            } catch {
                guard !Task.isCancelled, !(error is CancellationError), let self else { return }
                workers = nil
                fail(error)
            }
        }
    }

    private func fail(_ error: any Error) {
        stopWork()
        send("release()")
        status = .failed(error.localizedDescription, needsSetup: !(error is SystemTranslator.Issue) && Self.needsSetup(error))
    }

    private static func needsSetup(_ error: any Error) -> Bool {
        switch error {
        case AIConnectionError.missingKey, AIConnectionError.authentication, AIConnectionError.model, AIConnectionError.generationEndpoint: true
        default: false
        }
    }

    private func work(on page: any TranslationPage, with engine: any TranslationEngine, from source: String?,
                      isFirst: Bool) async throws {
        guard let book, let kind else { return }
        var size = isFirst ? engine.sizes.first : engine.sizes.later
        while !Task.isCancelled, isCurrent(),
              let batch = try await page.call("next(size)", ["size": size]) as? [[String: Any]],
              !batch.isEmpty {
            size = engine.sizes.later
            var texts: [(text: String, chapter: String)] = []
            var skipped: [String: String] = [:]
            for item in batch {
                guard let text = item["text"] as? String else { continue }
                if TranslationLanguage.isAlready(TranslationMarks.plain(text), in: kind.language) { skipped[text] = "" }
                else { texts.append((text, name(item["chapter"] as? String ?? "", on: page))) }
            }
            if !skipped.isEmpty { await learn(skipped, on: page) }
            guard !texts.isEmpty else { continue }
            await report(on: page)
            let title = book.chapterTitle(texts[0].chapter)
            var left = Set(texts.map(\.text))
            var drawing: Task<Void, Never>?
            try await engine.translate(texts.map(\.text), from: source, before: batch[0]["before"] as? String ?? "", chapter: title) { [weak self] found in
                guard let self, self.kind == kind, self.book?.id == book.id else { return }
                var pairs: [String: String] = [:]
                for (index, translation) in found {
                    let (text, chapter) = texts[index]
                    pairs[text] = translation
                    left.remove(text)
                    cache.add([text: translation], to: chapter, of: book.id, as: kind)
                }
                let before = drawing
                drawing = Task {
                    await before?.value
                    guard self.kind == kind, self.page?.view === page.view else { return }
                    await self.learn(pairs, on: page)
                    await self.report(on: page)
                }
            }
            await drawing?.value
            // What no attempt could translate stays as it is, on this page.
            if !left.isEmpty { await learn(left.reduce(into: [:]) { $0[$1] = "" }, on: page) }
        }
    }

    private func learn(_ pairs: [String: String], on page: any TranslationPage) async {
        _ = try? await page.call("learn(pairs)", ["pairs": pairs])
    }

    private func report(on page: any TranslationPage) async {
        guard let counts = try? await page.call("count()", [:]) as? [String: Any],
              let total = counts["total"] as? Int, let open = counts["open"] as? Int, self.page?.view === page.view else { return }
        if case .failed = status { return }
        isWaiting = counts["waiting"] as? Bool == true
        if open > 0, workers != nil || !aheadTexts.isEmpty {
            status = .working(done: total - open, total: total)
        } else if status != .same || open == 0 {
            status = .idle
        }
    }

    private func chapters(on page: any TranslationPage) async -> [String: Set<String>] {
        let items = try? await page.call("texts()", [:]) as? [[String: String]]
        return (items ?? []).reduce(into: [:]) { $0[name($1["chapter"] ?? "", on: page), default: []].insert($1["text"] ?? "") }
    }

    /// Once a chapter is done, what it said before an edit is not needed.
    private func prune(on page: any TranslationPage) async {
        guard let book, let kind else { return }
        for (chapter, texts) in await chapters(on: page) { cache.keep(only: texts, in: chapter, of: book.id, as: kind) }
        cache.save()
    }

    // MARK: - The next chapter

    /// One chapter ahead, and no further: what is never read is not translated.
    private func prepareNext(after chapter: String, link: URL?) {
        guard ahead == nil, let page, let book, let kind, let engine, let next = book.next(chapter, link), isCurrent() else { return }
        ahead = Task { [weak self] in
            await self?.prepare(next, of: book, as: kind, with: engine, on: page)
            guard !Task.isCancelled, let self else { return }
            ahead = nil
            let left = aheadTexts
            aheadTexts = []
            // Whatever did not work out is translated when it is read.
            if !left.isEmpty { send("release(texts)", ["texts": Array(left)]) }
            send("announce()")
        }
    }

    private func prepare(_ next: Chapter, of book: Book, as kind: TranslationKind, with engine: any TranslationEngine,
                         on page: any TranslationPage) async {
        let file = next.file
        guard let source = try? await Task.detached(operation: { try String(contentsOf: file, encoding: .utf8) }).value,
              let all = try? await page.call("read(source, type)", ["source": source, "type": next.type])
                as? [String], !Task.isCancelled else { return }
        let known = cache.known(next.name, of: book.id, as: kind)
        // A page that turns without loading shows them at once.
        if !known.isEmpty, self.page?.view === page.view {
            learned.insert(next.name)
            await learn(known, on: page)
            guard !Task.isCancelled else { return }
        }
        var seen: Set<String> = []
        var texts = all.filter { known[$0] == nil && seen.insert($0).inserted }
        guard !texts.isEmpty else { return }
        let sample = texts.lazy.map(TranslationMarks.plain).joined(separator: "\n")
        guard !TranslationLanguage.isAlready(sample, in: kind.language) else { return }
        texts.removeAll { TranslationLanguage.isAlready(TranslationMarks.plain($0), in: kind.language) }
        aheadTexts = Set(texts)
        send("take(texts)", ["texts": texts])
        let language = TextLanguage.dominant(in: sample)
        while !texts.isEmpty, !Task.isCancelled, isCurrent() {
            var batch: [String] = [], length = 0
            while let text = texts.first, batch.isEmpty || length + text.count <= engine.sizes.later {
                batch.append(texts.removeFirst())
                length += text.count
            }
            do {
                try await engine.translate(batch, from: language, before: "", chapter: book.chapterTitle(next.name)) { [weak self] found in
                    guard let self, self.kind == kind, self.book?.id == book.id else { return }
                    let pairs = found.reduce(into: [String: String]()) { $0[batch[$1.key]] = $1.value }
                    cache.add(pairs, to: next.name, of: book.id, as: kind)
                    aheadTexts.subtract(pairs.keys)
                    send("learn(pairs)", ["pairs": pairs])
                    if let page = self.page { Task { await self.report(on: page) } }
                }
            } catch {
                AppLog.info(.reader, "The next chapter was not translated ahead")
                return
            }
        }
    }

    // MARK: - Consent

    /// A yes is for one service at one address.
    private func agreement(_ configuration: AIConfiguration) -> String {
        "readerTranslationAgreed.\(configuration.provider.rawValue).\(configuration.baseURL.absoluteString)"
    }

    private func isAgreed(_ configuration: AIConfiguration) -> Bool { defaults.bool(forKey: agreement(configuration)) }

    private func ask(_ configuration: AIConfiguration, page: any TranslationPage) {
        Task {
            let agreed = await confirm(configuration, page.view.window)
            guard self.page?.view === page.view, mode != .original else { return }
            if agreed {
                defaults.set(true, forKey: agreement(configuration))
                begin()
            } else {
                setMode(.original)
            }
        }
    }

    private static func askToSend(_ configuration: AIConfiguration, window: NSWindow?) async -> Bool {
        let alert = NSAlert()
        // An address of the reader's own says more than "Custom".
        let service = configuration.provider == .custom ? configuration.baseURL.host() ?? configuration.providerTitle : configuration.providerTitle
        alert.messageText = words("Translate with \(service)?", "使用 \(service) 翻译？")
        alert.informativeText = words(
            "The text of the chapters you read, and of the next chapter (in a PDF, page by page), will be sent to \(service) · \(configuration.model), which may charge for it. Finished translations are kept on this Mac and not sent again.",
            "你阅读的章节及其下一章（PDF 按页计）的文字会发送给 \(service) · \(configuration.model)，服务商可能据此计费。译文保存在本机，不会重复发送。")
        alert.addButton(withTitle: words("Translate", "翻译"))
        alert.addButton(withTitle: words("Cancel", "取消"))
        guard let window else { return alert.runModal() == .alertFirstButtonReturn }
        return await alert.beginSheetModal(for: window) == .alertFirstButtonReturn
    }

    private static func key(_ book: String) -> String { "readerTranslation." + book }
}

private struct ReaderTranslationKey: EnvironmentKey {
    static let defaultValue: ReaderTranslation? = nil
}

extension EnvironmentValues {
    /// What translates the pages the readers in this window show.
    var readerTranslation: ReaderTranslation? {
        get { self[ReaderTranslationKey.self] }
        set { self[ReaderTranslationKey.self] = newValue }
    }
}
