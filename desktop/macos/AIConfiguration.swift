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
    /// A low-cost model for background knowledge-base work (compiling, naming, reconciling) on
    /// this route, or nil to keep the chat model. Only API-key routes whose catalog has a known
    /// inexpensive default qualify; plans and account sign-ins keep the model the user picked.
    var backgroundModel: String? {
        guard !usesChatGPTPlan, openRouterRoute == nil, platformAccount == nil else { return nil }
        switch provider {
        case .openAI, .anthropic, .gemini, .deepSeek, .zhipu:
            let cheap = provider.defaultModel
            return cheap.isEmpty || cheap == model ? nil : cheap
        case .openRouter, .siliconFlow, .ollama, .lmStudio, .custom:
            return nil
        }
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
        try configured(providerOverride: nil, modelOverride: nil, defaults: defaults, openRouterAccount: openRouterAccount)
    }

    /// Resolves AI configuration using an optional per-folder provider/model override,
    /// falling back to global preferences when nil.
    static func configured(providerOverride: AIProvider?, modelOverride: String? = nil,
                           defaults: UserDefaults = .standard,
                           openRouterAccount: OpenRouterAccount = .shared) throws -> Self {
        let provider = providerOverride ?? defaults.string(forKey: "aiProvider").flatMap(AIProvider.init(rawValue:)) ?? .openAI
        let customModel = modelOverride?.trimmingCharacters(in: .whitespacesAndNewlines)
        if provider == .openAI, providerOverride == nil,
           defaults.string(forKey: OpenAIAuthentication.preference) == OpenAIAuthentication.chatGPT.rawValue {
            guard let account = defaults.string(forKey: OpenAIAuthentication.accountPreference), !account.isEmpty else {
                throw ChatGPTPlanIssue.signIn
            }
            let saved = defaults.string(forKey: OpenAIAuthentication.modelPreference(for: account)) ?? ""
            let chosen = (customModel?.isEmpty == false ? customModel! : saved)
            guard !chosen.isEmpty else {
                throw ChatGPTPlanIssue.chooseModel
            }
            return Self(provider: provider, baseURL: ChatGPTPlanClient.baseURL, model: chosen,
                        chatGPTAccountID: account, platformAccount: nil, openRouterRoute: nil)
        }
        let address = defaults.string(forKey: "aiCustomBaseURL") ?? ""
        let connection = AIConnection(provider: provider, address: address, apiKey: "")
        let baseURL = try connection.generationBaseURL()
        if provider == .openRouter, providerOverride == nil,
           defaults.string(forKey: OpenRouterAuthentication.preference) == OpenRouterAuthentication.browser.rawValue {
            guard let session = try openRouterAccount.saved() else { throw OpenRouterAccount.Issue.signIn }
            let savedModel = defaults.string(forKey: OpenRouterAuthentication.modelPreference) ?? ""
            let chosen = (customModel?.isEmpty == false ? customModel! : savedModel)
            let model = try AIConnection.modelIdentifier(chosen, for: provider)
            let route = OpenRouterRoute(account: openRouterAccount, sessionID: session.id)
            return Self(provider: provider, baseURL: baseURL, model: model,
                        chatGPTAccountID: nil, platformAccount: nil, openRouterRoute: route)
        }
        let configuredModel = defaults.string(forKey: provider.modelPreference)?
            .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let rawModel: String
        if let customModel, !customModel.isEmpty {
            rawModel = customModel
        } else if !configuredModel.isEmpty {
            rawModel = configuredModel
        } else {
            rawModel = provider.defaultModel
        }
        let model = try AIConnection.modelIdentifier(rawModel, for: provider)
        let platformAccount = providerOverride == nil
            ? try ProviderAccountConnection.configured(provider: provider, defaults: defaults)
            : nil
        return Self(provider: provider, baseURL: baseURL, model: model, chatGPTAccountID: nil,
                    platformAccount: platformAccount, openRouterRoute: nil)
    }

    func validateStoredCredentials(
        readAPIKey: (AIProvider, URL) throws -> String? = { try AISecrets.key(for: $0, baseURL: $1) }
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
                      readAPIKey: @Sendable (AIProvider, URL) throws -> String? = { try AISecrets.key(for: $0, baseURL: $1) },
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
                           readAPIKey: @Sendable (AIProvider, URL) throws -> String? = { try AISecrets.key(for: $0, baseURL: $1) })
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

/// Published list prices, used only to show rough dollar estimates for knowledge-base work.
enum AIModelPricing {
    /// USD per million input and output tokens, for models with a known list price.
    static func rates(for model: String) -> (input: Double, output: Double)? {
        let id = model.split(separator: "/").last.map(String.init) ?? model
        switch id {
        case "claude-haiku-5-5": return (0.10, 0.50)
        case "claude-sonnet-5-5": return (2, 10)
        case "claude-opus-5-5": return (4, 20)
        default: return nil
        }
    }

    /// Background knowledge work is mostly reading: assume 85% input and 15% output tokens.
    static func dollars(tokens: Int, model: String) -> Double? {
        guard let rates = rates(for: model) else { return nil }
        return Double(tokens) / 1_000_000 * (0.85 * rates.input + 0.15 * rates.output)
    }

    static func format(_ dollars: Double) -> String {
        dollars < 0.01 ? "< $0.01" : String(format: "$%.2f", dollars)
    }
}
