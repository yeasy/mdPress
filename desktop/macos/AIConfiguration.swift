import Foundation

struct AIConfiguration: Sendable {
    let provider: AIProvider
    let baseURL: URL
    let model: String

    static func configured(defaults: UserDefaults = .standard) throws -> Self {
        let provider = defaults.string(forKey: "aiProvider").flatMap(AIProvider.init(rawValue:)) ?? .openAI
        let address = defaults.string(forKey: "aiCustomBaseURL") ?? ""
        let connection = AIConnection(provider: provider, address: address, apiKey: "")
        let baseURL = try connection.generationBaseURL()
        let configuredModel = defaults.string(forKey: provider.modelPreference)?
            .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let model = try AIConnection.modelIdentifier(configuredModel.isEmpty ? provider.defaultModel : configuredModel,
                                                     for: provider)
        return Self(provider: provider, baseURL: baseURL, model: model)
    }

    func generateText(instructions: String, input: String, maxOutputTokens: Int = 4096) async throws -> String {
        try Task.checkCancellation()
        let key = try AIKeychain.key(for: provider, baseURL: baseURL) ?? ""
        let connection = AIConnection(provider: provider, address: baseURL.absoluteString, apiKey: key)
        return try await connection.generateText(model: model, instructions: instructions, input: input,
                                                 maxOutputTokens: maxOutputTokens)
    }
}
