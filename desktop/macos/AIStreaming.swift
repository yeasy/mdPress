import Foundation

/// Splits a server-sent event stream into the data of each event.
struct ServerSentEvents {
    private var line = Data()
    private var event = Data()

    /// The data of the event this byte completes, if any.
    mutating func append(_ byte: UInt8) -> Data? {
        guard byte == 10 else {
            line.append(byte)
            return nil
        }
        if line.last == 13 { line.removeLast() }
        defer { line.removeAll(keepingCapacity: true) }
        if line.starts(with: "data:".utf8) {
            if !event.isEmpty { event.append(10) }
            var payload = line.dropFirst(5)
            if payload.first == 32 { payload = payload.dropFirst() }
            event.append(contentsOf: payload)
        } else if line.isEmpty, !event.isEmpty {
            defer { event.removeAll(keepingCapacity: true) }
            return event
        }
        // Comments, such as a keep-alive, and event names carry no text.
        return nil
    }

    /// The last event, when the stream ends without a blank line after it.
    mutating func finish() -> Data? {
        if !line.isEmpty { _ = append(10) }
        guard !event.isEmpty else { return nil }
        defer { event.removeAll() }
        return event
    }
}

/// Reads the text of an answer from each provider's stream of events, and
/// accepts it only when the provider says the answer is complete.
struct AIStreamDecoder {
    private let provider: AIProvider
    private(set) var text = ""
    private(set) var isComplete = false
    private var stopped = false

    init(provider: AIProvider) {
        self.provider = provider
    }

    /// Reads one event. Returns whether the text grew.
    mutating func handle(_ payload: Data) throws -> Bool {
        let before = text.utf8.count
        switch provider {
        case .openAI: try handleOpenAI(payload)
        case .anthropic: try handleClaude(payload)
        case .gemini: try handleGemini(payload)
        case .openRouter, .deepSeek, .zhipu, .siliconFlow, .ollama, .lmStudio, .custom: try handleChat(payload)
        }
        guard text.utf8.count <= 1024 * 1024 else { throw AIConnectionError.generationResponseSize }
        return text.utf8.count != before
    }

    /// The finished answer, once the stream has ended.
    func finished() throws -> String {
        // Some compatible servers end without a final marker after saying they stopped.
        guard isComplete || stopped else { throw AIConnectionError.generationResponse }
        return text
    }

    private mutating func handleOpenAI(_ payload: Data) throws {
        struct Event: Decodable {
            struct Response: Decodable { let status: String? }
            let type: String
            let delta: String?
            let response: Response?
        }
        guard let event = try? JSONDecoder().decode(Event.self, from: payload) else {
            throw AIConnectionError.generationResponse
        }
        switch event.type {
        case "response.output_text.delta":
            text += event.delta ?? ""
        case "response.completed":
            guard event.response?.status == nil || event.response?.status == "completed" else {
                throw AIConnectionError.generationResponse
            }
            isComplete = true
        case "response.failed", "response.incomplete", "error":
            throw AIConnectionError.generationResponse
        default:
            break
        }
    }

    private mutating func handleClaude(_ payload: Data) throws {
        struct Event: Decodable {
            struct Delta: Decodable {
                let type: String?
                let text: String?
                let stop_reason: String?
            }
            struct Failure: Decodable { let type: String? }
            let type: String
            let delta: Delta?
            let error: Failure?
        }
        guard let event = try? JSONDecoder().decode(Event.self, from: payload) else {
            throw AIConnectionError.generationResponse
        }
        switch event.type {
        case "content_block_delta":
            if event.delta?.type == "text_delta" { text += event.delta?.text ?? "" }
        case "message_delta":
            if let reason = event.delta?.stop_reason, reason != "end_turn" { throw AIConnectionError.generationResponse }
        case "message_stop":
            isComplete = true
        case "error":
            throw event.error?.type == "rate_limit_error" || event.error?.type == "overloaded_error"
                ? AIConnectionError.rateLimit : AIConnectionError.generationResponse
        default:
            break
        }
    }

    private mutating func handleGemini(_ payload: Data) throws {
        struct Chunk: Decodable {
            struct Candidate: Decodable {
                struct Content: Decodable {
                    struct Part: Decodable {
                        let text: String?
                        let thought: Bool?
                    }
                    let parts: [Part]?
                }
                let content: Content?
                let finishReason: String?
            }
            struct Failure: Decodable { let code: Int? }
            let candidates: [Candidate]?
            let error: Failure?
        }
        guard let chunk = try? JSONDecoder().decode(Chunk.self, from: payload), chunk.error == nil else {
            throw AIConnectionError.generationResponse
        }
        guard let candidate = chunk.candidates?.first else { return }
        text += (candidate.content?.parts ?? []).filter { $0.thought != true }.compactMap(\.text).joined()
        if let reason = candidate.finishReason {
            guard reason == "STOP" else { throw AIConnectionError.generationResponse }
            isComplete = true
        }
    }

    private mutating func handleChat(_ payload: Data) throws {
        struct Chunk: Decodable {
            struct Choice: Decodable {
                struct Delta: Decodable { let content: String? }
                let delta: Delta?
                let finish_reason: String?
            }
            struct Failure: Decodable { let message: String? }
            let choices: [Choice]?
            let error: Failure?
        }
        if payload == Data("[DONE]".utf8) {
            guard stopped else { throw AIConnectionError.generationResponse }
            isComplete = true
            return
        }
        guard let chunk = try? JSONDecoder().decode(Chunk.self, from: payload), chunk.error == nil else {
            throw AIConnectionError.generationResponse
        }
        guard let choice = chunk.choices?.first else { return }
        text += choice.delta?.content ?? ""
        if let reason = choice.finish_reason {
            guard reason == "stop" else { throw AIConnectionError.generationResponse }
            stopped = true
        }
    }
}
