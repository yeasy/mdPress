import SwiftUI
import Translation

/// Something that turns passages into another language.
@MainActor
protocol TranslationEngine {
    /// How many batches it works on at once.
    var parallel: Int { get }
    /// The characters in the first batch, which the reader is waiting for,
    /// and in each one after it.
    var sizes: (first: Int, later: Int) { get }
    /// Translates the passages and hands over each as soon as it is done, by
    /// its place in the list. One that cannot be translated is left out.
    func translate(_ passages: [String], from source: String?, before: String, chapter: String,
                   found: @escaping @MainActor ([Int: String]) -> Void) async throws
}

/// Translation by the AI model chosen in Settings.
@MainActor
struct ModelTranslationEngine: TranslationEngine {
    typealias Generate = @Sendable (_ instructions: String, _ input: String,
                                    _ onPartial: @escaping @Sendable (String) -> Void) async throws -> String

    let language: String
    let book: String
    let generate: Generate
    let parallel = 3
    let sizes = (first: 700, later: 2400)
    private let refusals = Refusals()

    init(language: String, book: String, generate: @escaping Generate) {
        self.language = language
        self.book = book
        self.generate = generate
    }

    init(language: String, book: String, configuration: AIConfiguration) {
        self.init(language: language, book: book) { instructions, input, onPartial in
            try await configuration.generateText(instructions: instructions, input: input, maxOutputTokens: 12_000, onPartial: onPartial)
        }
    }

    func translate(_ passages: [String], from source: String?, before: String, chapter: String,
                   found: @escaping @MainActor ([Int: String]) -> Void) async throws {
        var left = Array(passages.indices)
        // What comes back incomplete is asked for once more, and then without
        // its marks: plain words are better than none.
        for attempt in 0..<3 where !left.isEmpty {
            let texts = attempt < 2 ? passages : passages.map(TranslationMarks.plain)
            left = try await ask(for: left, of: texts, before: attempt == 0 ? before : "", chapter: chapter, found: found)
        }
    }

    /// Returns the passages to ask for again. One that the service refuses or
    /// does not finish is asked for by itself, so that the others come through,
    /// and is then given up. Refusal upon refusal is a failure of the service.
    private func ask(for numbers: [Int], of passages: [String], before: String, chapter: String,
                     found: @escaping @MainActor ([Int: String]) -> Void) async throws -> [Int] {
        let asked = numbers.map { passages[$0] }
        let progress = Progress()
        let take: @MainActor ([Int: String]) -> Void = { answers in
            var good: [Int: String] = [:]
            for (index, text) in answers where !progress.done.contains(index) {
                guard TranslationMarks.agree(text, with: asked[index]) else { continue }
                progress.done.insert(index)
                good[numbers[index]] = text
            }
            if !good.isEmpty { found(good) }
        }
        let count = asked.count
        var refusal: (any Error)?
        do {
            let answer = try await send(TranslationPrompt.instructions(language: language, book: book, chapter: chapter),
                                        TranslationPrompt.input(asked, before: before)) { partial in
                let answers = TranslationPrompt.read(partial, count: count, isComplete: false)
                Task { @MainActor in take(answers) }
            }
            take(TranslationPrompt.read(answer, count: count, isComplete: true))
            refusals.inARow = 0
        } catch AIConnectionError.generationResponse {
            refusal = AIConnectionError.generationResponse
        } catch AIConnectionError.generationResponseSize {
            refusal = AIConnectionError.generationResponseSize
        }
        let left = numbers.indices.filter { !progress.done.contains($0) }.map { numbers[$0] }
        guard let refusal else { return left }
        guard count > 1 else {
            refusals.inARow += 1
            if refusals.inARow > 3 { throw refusal }
            return []
        }
        var again: [Int] = []
        for number in left {
            try Task.checkCancellation()
            again += try await ask(for: [number], of: passages, before: "", chapter: chapter, found: found)
        }
        return again
    }

    @MainActor
    private final class Progress { var done: Set<Int> = [] }
    @MainActor
    private final class Refusals { var inARow = 0 }

    /// A connection that drops or a busy service gets a second chance.
    private func send(_ instructions: String, _ input: String,
                      onPartial: @escaping @Sendable (String) -> Void) async throws -> String {
        do { return try await generate(instructions, input, onPartial) } catch AIConnectionError.network {} catch AIConnectionError.rateLimit {}
        try await Task.sleep(for: .seconds(3))
        return try await generate(instructions, input, onPartial)
    }
}

/// Translation by macOS, on this Mac. It hands out a session only to a view,
/// so one in the reader's window passes the work on (`SystemTranslationHost`).
@MainActor
final class SystemTranslator: ObservableObject {
    struct Pair: Equatable {
        let source: String
        let target: String
    }

    enum Issue: LocalizedError {
        case unsupported, stopped

        var errorDescription: String? {
            switch self {
            case .unsupported:
                words("macOS can’t translate between these languages. Set up an AI service in Settings to use its model.",
                      "系统翻译不支持这两种语言之间的翻译。可在设置中配置 AI 服务，改用模型翻译。")
            case .stopped:
                words("The system translation stopped. The languages may need to be downloaded in System Settings > General > Language & Region > Translation Languages.",
                      "系统翻译已停止。可能需要先在“系统设置 > 通用 > 语言与地区 > 翻译语言”中下载所需语言。")
            }
        }
    }

    fileprivate final class Request {
        let passages: [String]
        let found: ([Int: String]) -> Void
        var done: CheckedContinuation<Void, any Error>?

        init(passages: [String], found: @escaping ([Int: String]) -> Void) {
            self.passages = passages
            self.found = found
        }

        func finish(_ result: Result<Void, any Error>) {
            done?.resume(with: result)
            done = nil
        }
    }

    static var isAvailable: Bool {
        if #available(macOS 15, *) { true } else { false }
    }

    /// The languages of the session the reader's window should hold.
    @Published fileprivate var pair: Pair?
    /// Counts the sessions asked for, so that one can follow another in the
    /// same languages.
    @Published fileprivate var round = 0
    private var requests: [Request] = []
    private var isServing = false
    private var arrived: CheckedContinuation<Void, Never>?

    func translate(_ passages: [String], as pair: Pair, found: @escaping ([Int: String]) -> Void) async throws {
        let request = Request(passages: passages, found: found)
        try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { done in
                request.done = done
                if Task.isCancelled { return request.finish(.failure(CancellationError())) }
                requests.append(request)
                if self.pair != pair {
                    self.pair = pair
                    round += 1
                } else if !isServing {
                    round += 1
                }
                arrived?.resume()
                arrived = nil
            }
        } onCancel: {
            Task { @MainActor in
                self.requests.removeAll { $0 === request }
                request.finish(.failure(CancellationError()))
            }
        }
    }

    @available(macOS 15, *)
    fileprivate func serve(_ session: TranslationSession, as pair: Pair) async {
        guard pair == self.pair else { return }
        isServing = true
        defer { if pair == self.pair { isServing = false } }
        while !Task.isCancelled, pair == self.pair {
            guard !requests.isEmpty else {
                await withTaskCancellationHandler {
                    await withCheckedContinuation { arrived = $0 }
                } onCancel: {
                    Task { @MainActor in
                        self.arrived?.resume()
                        self.arrived = nil
                    }
                }
                continue
            }
            let request = requests.removeFirst()
            do {
                try await Self.run(request, in: session)
                request.finish(.success(()))
            } catch {
                AppLog.error(.reader, "System translation failed: \(String(describing: type(of: error))) \((error as NSError).code)")
                let failure: any Error = Task.isCancelled ? CancellationError() : Issue.stopped
                request.finish(.failure(failure))
                // The session may not work again. The next request gets a new one.
                requests.forEach { $0.finish(.failure(failure)) }
                requests = []
                return
            }
        }
    }

    /// The system keeps bare numbered marks in place. It is not told what
    /// they stand for, and emphasis would only get in the way.
    @available(macOS 15, *)
    private static func run(_ request: Request, in session: TranslationSession) async throws {
        var left = Array(request.passages.indices)
        for attempt in 0..<2 where !left.isEmpty {
            var answered: Set<Int> = []
            let batch = left.map { index in
                TranslationSession.Request(sourceText: attempt == 0 ? bare(request.passages[index])
                                               : TranslationMarks.plain(request.passages[index]),
                                           clientIdentifier: String(index))
            }
            for try await response in session.translate(batch: batch) {
                guard let index = response.clientIdentifier.flatMap(Int.init) else { continue }
                let passage = request.passages[index]
                let text = attempt == 0 ? restored(response.targetText, from: passage) : response.targetText
                guard attempt == 1 || TranslationMarks.agree(text, with: passage) else { continue }
                answered.insert(index)
                request.found([index: text])
            }
            left.removeAll(where: answered.contains)
        }
    }

    static func bare(_ passage: String) -> String {
        TranslationMarks.rewriting(passage) { mark in
            mark.kind == "e" ? "" : "⟦\(mark.closes ? "/" : "")\(mark.number)⟧"
        }
    }

    /// The marks as the page wrote them.
    static func restored(_ text: String, from passage: String) -> String {
        let kinds = TranslationMarks.marks(in: passage).reduce(into: [String: Character]()) { $0[$1.number] = $1.kind }
        return TranslationMarks.rewriting(text) { mark in
            kinds[mark.number].map { "⟦\(mark.closes ? "/" : "")\($0)\(mark.number)⟧" } ?? ""
        }
    }
}

@MainActor
struct SystemTranslationEngine: TranslationEngine {
    let language: String
    let translator: SystemTranslator
    let parallel = 1
    let sizes = (first: 1200, later: 4000)

    func translate(_ passages: [String], from source: String?, before: String, chapter: String,
                   found: @escaping @MainActor ([Int: String]) -> Void) async throws {
        guard #available(macOS 15, *), let source else { throw SystemTranslator.Issue.unsupported }
        guard await LanguageAvailability().status(from: .init(identifier: source), to: .init(identifier: language)) != .unsupported else {
            throw SystemTranslator.Issue.unsupported
        }
        try await translator.translate(passages, as: .init(source: source, target: language), found: found)
    }
}

/// Holds the system's translation session for the reader in this window. The
/// first use of a language asks to download it.
struct SystemTranslationHost: ViewModifier {
    @ObservedObject var translator: SystemTranslator

    func body(content: Content) -> some View {
        if #available(macOS 15, *) {
            content.background { Holder(translator: translator) }
        } else {
            content
        }
    }

    @available(macOS 15, *)
    private struct Holder: View {
        @ObservedObject var translator: SystemTranslator
        @State private var configuration: TranslationSession.Configuration?
        @State private var pair: SystemTranslator.Pair?

        var body: some View {
            Color.clear
                .translationTask(configuration) { session in
                    guard let pair else { return }
                    await translator.serve(session, as: pair)
                }
                .onChange(of: translator.round, initial: true) {
                    guard let wanted = translator.pair else { return }
                    if wanted == pair, configuration != nil {
                        configuration?.invalidate()
                    } else {
                        pair = wanted
                        configuration = .init(source: .init(identifier: wanted.source), target: .init(identifier: wanted.target))
                    }
                }
        }
    }
}
