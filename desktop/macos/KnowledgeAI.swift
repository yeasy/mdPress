import Foundation

/// How a knowledge base uses the reader's AI provider in the background.
extension AIConfiguration {
    /// How many requests to have under way. A model on this Mac answers one at a
    /// time anyway; a plan is shared with the reader's own chats.
    var requestsAtOnce: Int {
        if usesChatGPTPlan { return 3 }
        switch provider {
        case .ollama, .lmStudio: return 1
        case .custom: return 2
        case .openAI, .anthropic, .gemini, .deepSeek, .zhipu, .siliconFlow, .openRouter: return 6
        }
    }

    /// The answer to an organizing request, or why there is none. It is streamed:
    /// a long card from a slow model takes minutes, and only a stall ends it.
    func organizingText(instructions: String, input: String, maxOutputTokens: Int) async throws -> String {
        do {
            return try await generateText(instructions: instructions, input: input, maxOutputTokens: maxOutputTokens,
                                          onPartial: { _ in })
        } catch let error as AIConnectionError {
            throw KnowledgeAIFailure(error)
        } catch let error as ChatGPTPlanIssue {
            throw KnowledgeAIFailure(error)
        }
    }
}

extension KnowledgeAIFailure {
    init(_ error: AIConnectionError) {
        switch error {
        case .generationResponse, .generationResponseSize, .inputSize: self = .noAnswer
        case .rateLimit, .timeout, .network: self = .busy(error.localizedDescription)
        case .status(let code): self.init(status: code, error)
        default: self = .blocked(error.localizedDescription)
        }
    }

    init(_ error: ChatGPTPlanIssue) {
        switch error {
        case .invalidResponse, .incomplete, .outputTooLarge, .emptyOutput, .inputSize: self = .noAnswer
        case .unavailable, .stream: self = .busy(error.localizedDescription)
        case .http(let status, _, _, _, _): self.init(status: status, error)
        default: self = .blocked(error.localizedDescription)
        }
    }

    private init(status: Int, _ error: any Error) {
        switch status {
        case 408, 429, 500...: self = .busy(error.localizedDescription)
        case 401, 402, 403, 404: self = .blocked(error.localizedDescription)
        // The service took issue with this request, not with the reader's account.
        default: self = .noAnswer
        }
    }
}
