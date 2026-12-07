import Foundation

struct AIConfiguration: Sendable {
    let provider: AIProvider
    let baseURL: URL
    let model: String
    let chatGPTAccountID: String?
    let platformAccount: ProviderAccountConnection?
    private let openRouterRoute: OpenRouterRoute?

    private struct OpenRouterRoute: Sendable {
        let account: OpenRouterAccount
        let sessionID: UUID
    }

    var usesChatGPTPlan: Bool { chatGPTAccountID != nil }
    var providerTitle: String {
        if usesChatGPTPlan { return words("ChatGPT plan", "ChatGPT 套餐") }
        if openRouterRoute != nil { return words("OpenRouter browser account", "OpenRouter 浏览器账号") }
        return platformAccount?.title ?? provider.title
    }
    var chatGPTUsageURL: URL? { usesChatGPTPlan ? ChatGPTPlanClient.usageURL : nil }
    var openRouterAccountID: UUID? { openRouterRoute?.sessionID }
    /// Whether answers can draw on a web search run by the provider.
    var searchesWeb: Bool { !usesChatGPTPlan && openRouterRoute == nil && AIConnection.searchesWeb(provider) }

    func sameGenerationRoute(as other: Self) -> Bool {
        guard provider == other.provider, baseURL == other.baseURL, model == other.model,
              chatGPTAccountID == other.chatGPTAccountID, openRouterAccountID == other.openRouterAccountID else {
            return false
        }
        switch (platformAccount, other.platformAccount) {
        case (nil, nil): return true
        case (.claude(let current), .claude(let reviewed)): return current.id == reviewed.id
        case (.gemini(let currentID, let currentProject), .gemini(let reviewedID, let reviewedProject)):
            return currentID == reviewedID && currentProject == reviewedProject
        default: return false
        }
    }

    static func configured(defaults: UserDefaults = .standard, openRouterAccount: OpenRouterAccount = .shared) throws -> Self {
        let provider = defaults.string(forKey: "aiProvider").flatMap(AIProvider.init(rawValue:)) ?? .openAI
        if provider == .openAI,
           defaults.string(forKey: OpenAIAuthentication.preference) == OpenAIAuthentication.chatGPT.rawValue {
            guard let account = defaults.string(forKey: OpenAIAuthentication.accountPreference), !account.isEmpty else {
                throw ChatGPTPlanIssue.signIn
            }
            guard let model = defaults.string(forKey: OpenAIAuthentication.modelPreference(for: account)), !model.isEmpty else {
                throw ChatGPTPlanIssue.chooseModel
            }
            return Self(provider: provider, baseURL: ChatGPTPlanClient.baseURL, model: model,
                        chatGPTAccountID: account, platformAccount: nil, openRouterRoute: nil)
        }
        let address = defaults.string(forKey: "aiCustomBaseURL") ?? ""
        let connection = AIConnection(provider: provider, address: address, apiKey: "")
        let baseURL = try connection.generationBaseURL()
        if provider == .openRouter,
           defaults.string(forKey: OpenRouterAuthentication.preference) == OpenRouterAuthentication.browser.rawValue {
            guard let session = try openRouterAccount.saved() else { throw OpenRouterAccount.Issue.signIn }
            let savedModel = defaults.string(forKey: OpenRouterAuthentication.modelPreference) ?? ""
            let model = try AIConnection.modelIdentifier(savedModel, for: provider)
            let route = OpenRouterRoute(account: openRouterAccount, sessionID: session.id)
            return Self(provider: provider, baseURL: baseURL, model: model,
                        chatGPTAccountID: nil, platformAccount: nil, openRouterRoute: route)
        }
        let configuredModel = defaults.string(forKey: provider.modelPreference)?
            .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let model = try AIConnection.modelIdentifier(configuredModel.isEmpty ? provider.defaultModel : configuredModel,
                                                     for: provider)
        let platformAccount = try ProviderAccountConnection.configured(provider: provider, defaults: defaults)
        return Self(provider: provider, baseURL: baseURL, model: model, chatGPTAccountID: nil,
                    platformAccount: platformAccount, openRouterRoute: nil)
    }

    func validateStoredCredentials(
        readAPIKey: (AIProvider, URL) throws -> String? = { try AIKeychain.key(for: $0, baseURL: $1) }
    ) throws {
        if let chatGPTAccountID {
            try ChatGPTSessions.validateStoredAccount(chatGPTAccountID)
        } else if openRouterRoute == nil && platformAccount == nil {
            let key = try readAPIKey(provider, baseURL) ?? ""
            try AIConnection(provider: provider, address: baseURL.absoluteString, apiKey: key).validateCredential()
        }
    }

    /// The model's answer. With `onPartial`, the answer streams in, and
    /// `onPartial` receives the text so far each time it grows.
    func generateText(instructions: String, input: String, maxOutputTokens: Int = 4096,
                      using configuration: URLSessionConfiguration = .ephemeral,
                      readAPIKey: @Sendable (AIProvider, URL) throws -> String? = { try AIKeychain.key(for: $0, baseURL: $1) },
                      onPartial: (@Sendable (String) -> Void)? = nil) async throws -> String {
        // Sizes and timing only: the request and the answer stay out of the log.
        let started = Date()
        AppLog.detail(.ai, "Request to \(providerTitle), model \(model), \(input.count) characters")
        do {
            let text = try await sendText(instructions: instructions, input: input, maxOutputTokens: maxOutputTokens,
                                          using: configuration, readAPIKey: readAPIKey, onPartial: onPartial)
            AppLog.info(.ai, "\(providerTitle) answered in \(String(format: "%.1f", Date().timeIntervalSince(started))) s, \(text.count) characters")
            return text
        } catch is CancellationError {
            AppLog.detail(.ai, "Request canceled")
            throw CancellationError()
        } catch {
            AppLog.error(.ai, "\(providerTitle) request failed: \(String(describing: type(of: error))) \((error as NSError).code)")
            throw error
        }
    }

    private func sendText(instructions: String, input: String, maxOutputTokens: Int,
                          using configuration: URLSessionConfiguration,
                          readAPIKey: @Sendable (AIProvider, URL) throws -> String?,
                          onPartial: (@Sendable (String) -> Void)?) async throws -> String {
        try Task.checkCancellation()
        if let chatGPTAccountID {
            return try await ChatGPTSessions.shared.generate(accountID: chatGPTAccountID, model: model,
                                                             instructions: instructions, input: input,
                                                             maxOutputTokens: maxOutputTokens, onPartial: onPartial)
        }
        let connection = try await connection(readAPIKey: readAPIKey)
        return try await connection.generateText(model: model, instructions: instructions, input: input,
                                                 maxOutputTokens: maxOutputTokens, using: configuration,
                                                 onPartial: onPartial)
    }

    /// The model's answer after a web search, with the pages it drew on.
    func generateWebAnswer(instructions: String, input: String, maxOutputTokens: Int = 4096,
                           using configuration: URLSessionConfiguration = .ephemeral,
                           readAPIKey: @Sendable (AIProvider, URL) throws -> String? = { try AIKeychain.key(for: $0, baseURL: $1) })
        async throws -> AIWebAnswer {
        guard searchesWeb else { throw AIConnectionError.webSearch }
        let started = Date()
        AppLog.detail(.ai, "Web search request to \(providerTitle), model \(model), \(input.count) characters")
        do {
            try Task.checkCancellation()
            let answer = try await connection(readAPIKey: readAPIKey)
                .generateWebAnswer(model: model, instructions: instructions, input: input,
                                   maxOutputTokens: maxOutputTokens, using: configuration)
            AppLog.info(.ai, "\(providerTitle) answered from the web in \(String(format: "%.1f", Date().timeIntervalSince(started))) s, \(answer.sources.count) sources")
            return answer
        } catch is CancellationError {
            AppLog.detail(.ai, "Request canceled")
            throw CancellationError()
        } catch {
            AppLog.error(.ai, "\(providerTitle) web search failed: \(String(describing: type(of: error))) \((error as NSError).code)")
            throw error
        }
    }

    private func connection(readAPIKey: @Sendable (AIProvider, URL) throws -> String?) async throws -> AIConnection {
        if let openRouterRoute {
            return try await openRouterRoute.account.connection(for: openRouterRoute.sessionID)
        }
        if let platformAccount { return try await platformAccount.connection() }
        let key = try readAPIKey(provider, baseURL) ?? ""
        return AIConnection(provider: provider, address: baseURL.absoluteString, apiKey: key)
    }
}
