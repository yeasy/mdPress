import AppKit
import SwiftUI

/// Book Assistant conversations kept per book: a finished answer is saved
/// with the passages it cites, reopens with its numbers still pointing at
/// them, and each book keeps only its own conversations.
@main
struct BookAssistantWorkflows {
    @MainActor
    static func main() async throws {
        let files = FileManager.default
        let root = try DesktopExport.scratchFolder()
        defer { try? files.removeItem(at: root) }
        let book = root.appendingPathComponent("Book", isDirectory: true)
        let other = root.appendingPathComponent("Other", isDirectory: true)
        try files.createDirectory(at: book, withIntermediateDirectories: false)
        try files.createDirectory(at: other, withIntermediateDirectories: false)
        let history = BookAssistantHistory(file: root.appendingPathComponent("AssistantConversations.json"))

        try verifySavedTurns()
        try verifyStore(history, book: book, other: other)
        try verifyReopening(history, book: book)
        print("Book Assistant workflows passed")
    }

    @MainActor
    private static func answeredTurn(_ question: String) -> BookAssistant.Turn {
        let sources = (1...3).map { number in
            let passage = BookPassageIndex.Passage(id: number * 10, chapter: "ch\(number).html",
                                                   chapterTitle: "Chapter \(number)", anchor: "s\(number)",
                                                   heading: "Section \(number)", text: "Passage \(number) text.")
            return BookAssistant.Source(number: number, match: BookPassageIndex.Match(passage: passage, quote: "Passage \(number)"))
        }
        return BookAssistant.Turn(question: question, scope: .chapter("ch1.html", title: "Chapter 1"), state: .answered,
                                  answer: "It is in [2] and [3].", sources: sources, cited: [2, 3])
    }

    /// Only finished questions are kept, and an answer keeps just the passages it cites.
    @MainActor
    private static func verifySavedTurns() throws {
        let bookID = UUID()
        let saved = try unwrap(BookAssistantHistory.Turn(answeredTurn("Where?"), bookID: bookID), "An answered question is saved")
        try require(saved.sources.map(\.number) == [2, 3], "An answer keeps the passages it cites: \(saved.sources.map(\.number))")
        try require(saved.scope == .chapter("ch1.html", title: "Chapter 1"), "A question keeps its scope")
        var uncited = answeredTurn("Anything?")
        uncited.cited = []
        try require(BookAssistantHistory.Turn(uncited, bookID: bookID)?.sources.count == 3,
                    "An answer that cites nothing keeps every passage it read")
        for state: BookAssistant.Turn.State in [.searching, .answering, .failed("Offline")] {
            var turn = answeredTurn("Pending?")
            turn.state = state
            try require(BookAssistantHistory.Turn(turn, bookID: bookID) == nil, "A question that is \(state) isn't saved")
        }
    }

    /// Conversations are kept per book, latest first, and one saved again moves to the top.
    @MainActor
    private static func verifyStore(_ history: BookAssistantHistory, book: URL, other: URL) throws {
        let turn = try unwrap(BookAssistantHistory.Turn(answeredTurn("First?"), bookID: UUID()), "A turn to save")
        let first = BookAssistantHistory.Conversation(id: UUID(), updatedAt: Date(), turns: [turn])
        let second = BookAssistantHistory.Conversation(id: UUID(), updatedAt: Date(), turns: [turn, turn])
        _ = try history.save(first, for: book)
        var saved = try history.save(second, for: book)
        try require(saved.map(\.id) == [second.id, first.id], "The latest conversation is listed first")
        saved = try history.save(first, for: book)
        try require(saved.map(\.id) == [first.id, second.id], "A conversation saved again moves to the top without a copy")
        try require(try history.conversations(for: other).isEmpty, "Another book doesn't see this book's conversations")

        let long = BookAssistantHistory.Conversation(id: UUID(), updatedAt: Date(),
                                                     turns: Array(repeating: turn, count: BookAssistantHistory.turnLimit + 5))
        saved = try history.save(long, for: other)
        try require(saved.first?.turns.count == BookAssistantHistory.turnLimit, "A long conversation keeps its latest questions")
        for _ in 0..<(BookAssistantHistory.conversationLimit + 3) {
            _ = try history.save(BookAssistantHistory.Conversation(id: UUID(), updatedAt: Date(), turns: [turn]), for: other)
        }
        try require(try history.conversations(for: other).count == BookAssistantHistory.conversationLimit,
                    "A book keeps a limited number of conversations")
        try history.removeAll(from: other)
        try require(try history.conversations(for: other).isEmpty, "Deleting all clears only that book")
        try require(try history.conversations(for: book).count == 2, "The other book's conversations stay")
        saved = try history.remove(second.id, from: book)
        try require(saved.map(\.id) == [first.id], "Deleting a conversation removes just that one")
        try history.removeAll(from: book)
    }

    /// A reopened book lists its conversations, and one opened again shows its answers and sources.
    @MainActor
    private static func verifyReopening(_ history: BookAssistantHistory, book: URL) throws {
        let assistant = BookAssistant(bookID: UUID(), history: history)
        let original = answeredTurn("Where is numbering?")
        let saved = try unwrap(BookAssistantHistory.Turn(original, bookID: UUID()), "A turn to save")
        let conversation = BookAssistantHistory.Conversation(id: UUID(), updatedAt: Date(), turns: [saved])
        _ = try history.save(conversation, for: book)

        assistant.keepConversations(for: book)
        try require(assistant.conversations.map(\.id) == [conversation.id], "Opening the book lists its conversations")
        assistant.open(conversation)
        try require(assistant.conversationID == conversation.id, "The reopened conversation takes follow-up questions")
        let turn = try unwrap(assistant.turns.first, "The reopened conversation shows its question")
        try require(turn.question == original.question && turn.answer == original.answer && turn.state == .answered,
                    "The reopened answer reads as it did")
        try require(turn.citedSources.map(\.match.passage.chapter) == ["ch2.html", "ch3.html"],
                    "Its citation numbers still open the passages they cited")
        try require(turn.citedSources.first?.match.passage.anchor == "s2", "A cited passage keeps its place in the chapter")

        assistant.delete(conversation)
        try require(assistant.conversations.isEmpty && assistant.turns.isEmpty,
                    "Deleting the conversation shown clears it and starts a new one")
        assistant.reset()
        try require(assistant.conversations.isEmpty, "Closing the book stops listing its conversations")
        assistant.keepConversations(for: nil)
        try require(assistant.conversations.isEmpty, "A book opened without being remembered lists none")
    }

    private static func unwrap<Value>(_ value: Value?, _ message: String) throws -> Value {
        guard let value else { throw Failure(message) }
        return value
    }

    private static func require(_ condition: Bool, _ message: String) throws {
        guard condition else { throw Failure(message) }
    }

    private struct Failure: Error, CustomStringConvertible {
        let description: String
        init(_ description: String) { self.description = description }
    }
}
