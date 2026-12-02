import Foundation

struct AIConfiguration: Sendable {
    let provider: AIProvider
    let baseURL: URL
    let model: String
    let chatGPTAccountID: String?
    let platformAccount: ProviderAccountConnection?

    var usesChatGPTPlan: Bool { chatGPTAccountID != nil }
    var providerTitle: String { usesChatGPTPlan ? words("ChatGPT plan", "ChatGPT 套餐") : platformAccount?.title ?? provider.title }
    var chatGPTUsageURL: URL? { usesChatGPTPlan ? ChatGPTPlanClient.usageURL : nil }

    static func configured(defaults: UserDefaults = .standard) throws -> Self {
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
                        chatGPTAccountID: account, platformAccount: nil)
        }
        let address = defaults.string(forKey: "aiCustomBaseURL") ?? ""
        let connection = AIConnection(provider: provider, address: address, apiKey: "")
        let baseURL = try connection.generationBaseURL()
        let configuredModel = defaults.string(forKey: provider.modelPreference)?
            .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let model = try AIConnection.modelIdentifier(configuredModel.isEmpty ? provider.defaultModel : configuredModel,
                                                     for: provider)
        let platformAccount = try ProviderAccountConnection.configured(provider: provider, defaults: defaults)
        return Self(provider: provider, baseURL: baseURL, model: model, chatGPTAccountID: nil, platformAccount: platformAccount)
    }

    func generateText(instructions: String, input: String, maxOutputTokens: Int = 4096) async throws -> String {
        try Task.checkCancellation()
        if let chatGPTAccountID {
            return try await ChatGPTSessions.shared.generate(accountID: chatGPTAccountID, model: model,
                                                             instructions: instructions, input: input,
                                                             maxOutputTokens: maxOutputTokens)
        }
        let connection: AIConnection
        if let platformAccount {
            connection = try await platformAccount.connection()
        } else {
            let key = try AIKeychain.key(for: provider, baseURL: baseURL) ?? ""
            connection = AIConnection(provider: provider, address: baseURL.absoluteString, apiKey: key)
        }
        return try await connection.generateText(model: model, instructions: instructions, input: input,
                                                 maxOutputTokens: maxOutputTokens)
    }
}
