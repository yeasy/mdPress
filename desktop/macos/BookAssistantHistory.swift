import Foundation

/// Book Assistant conversations, kept per book on this Mac so they can be
/// reopened after the book or the app closes. Each answer keeps the passages
/// it cites, so its numbers still open them.
struct BookAssistantHistory {
    /// The most conversations kept for one book; the oldest go first.
    static let conversationLimit = 50
    /// The most questions kept in one conversation; the earliest go first.
    static let turnLimit = 40

    struct Conversation: Codable, Equatable, Identifiable {
        let id: UUID
        var updatedAt: Date
        var turns: [Turn]

        var title: String { turns.first?.question ?? "" }
    }

    struct Turn: Codable, Equatable {
        let id: UUID
        let question: String
        let scope: Scope
        let answer: String
        /// Whether no passage matched, so there is no answer.
        let notFound: Bool
        let sources: [Source]
        let cited: [Int]
        let endedEarly: String?
        /// Optional so conversations saved by older versions still decode.
        let knowledgeUsedAI: Bool?
    }

    enum Scope: Codable, Equatable {
        case book
        case chapter(String, title: String)
        case openBooks([String])
    }

    struct Source: Codable, Equatable {
        let number: Int
        let chapter: String
        let chapterTitle: String
        let anchor: String?
        let heading: String?
        let page: Int?
        let text: String
        let quote: String
        /// The book it came from, when several books were searched together.
        let bookTitle: String?
        let bookIdentity: String?
        /// Whether it came from a book other than this one.
        let isOtherBook: Bool
    }

    private struct Book: Codable, Equatable {
        let identity: FolderIdentity
        var conversations: [Conversation]
    }

    private let storage: ReaderCollectionFile<Book>

    init(file: URL? = nil) {
        storage = ReaderCollectionFile(file: file, name: "AssistantConversations.json")
    }

    /// The book's conversations, most recent first.
    func conversations(for folder: URL) throws -> [Conversation] {
        let identity = try readerFolderIdentity(folder)
        return try storage.read().first { $0.identity.matches(identity) }?.conversations ?? []
    }

    /// Saves a conversation in place of its earlier copy, as the most recent.
    func save(_ conversation: Conversation, for folder: URL) throws -> [Conversation] {
        let identity = try readerFolderIdentity(folder)
        var conversation = conversation
        conversation.turns = Array(conversation.turns.suffix(Self.turnLimit))
        return try storage.update { books in
            guard let index = books.firstIndex(where: { $0.identity.matches(identity) }) else {
                books.append(Book(identity: identity, conversations: [conversation]))
                return [conversation]
            }
            var conversations = books[index].conversations.filter { $0.id != conversation.id }
            conversations.insert(conversation, at: 0)
            books[index].conversations = Array(conversations.prefix(Self.conversationLimit))
            return books[index].conversations
        }
    }

    func remove(_ id: UUID, from folder: URL) throws -> [Conversation] {
        let identity = try readerFolderIdentity(folder)
        return try storage.update { books in
            guard let index = books.firstIndex(where: { $0.identity.matches(identity) }) else { return [] }
            books[index].conversations.removeAll { $0.id == id }
            if books[index].conversations.isEmpty {
                books.remove(at: index)
                return []
            }
            return books[index].conversations
        }
    }

    func removeAll(from folder: URL) throws {
        let identity = try readerFolderIdentity(folder)
        try storage.update { books in books.removeAll { $0.identity.matches(identity) } }
    }
}

extension BookAssistantHistory.Turn {
    /// A finished question as it is saved, or nil while it is still being answered or failed.
    @MainActor
    init?(_ turn: BookAssistant.Turn, bookID: UUID) {
        switch turn.state {
        case .answered, .notFound: break
        case .searching, .answering, .failed: return nil
        }
        // An answer that cites passages needs only those; one that cites none lists all it read.
        let kept = turn.cited.isEmpty ? turn.sources : turn.citedSources
        self.init(id: turn.id, question: turn.question, scope: .init(turn.scope), answer: turn.answer,
                  notFound: turn.state == .notFound,
                  sources: kept.map { BookAssistantHistory.Source($0, bookID: bookID) },
                  cited: turn.cited, endedEarly: turn.endedEarly, knowledgeUsedAI: turn.knowledgeUsedAI)
    }
}

extension BookAssistantHistory.Scope {
    @MainActor
    init(_ scope: BookAssistant.Scope) {
        switch scope {
        case .book: self = .book
        case .chapter(let chapter, let title): self = .chapter(chapter, title: title)
        case .openBooks(let titles): self = .openBooks(titles)
        }
    }

    @MainActor
    var assistantScope: BookAssistant.Scope {
        switch self {
        case .book: .book
        case .chapter(let chapter, let title): .chapter(chapter, title: title)
        case .openBooks(let titles): .openBooks(titles)
        }
    }
}

extension BookAssistantHistory.Source {
    @MainActor
    init(_ source: BookAssistant.Source, bookID: UUID) {
        let passage = source.match.passage
        self.init(number: source.number, chapter: passage.chapter, chapterTitle: passage.chapterTitle,
                  anchor: passage.anchor, heading: passage.heading, page: passage.page, text: passage.text, quote: source.match.quote,
                  bookTitle: passage.book?.title, bookIdentity: passage.book?.identity,
                  isOtherBook: passage.book.map { $0.id != bookID } ?? false)
    }
}
