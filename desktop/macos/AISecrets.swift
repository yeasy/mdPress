import Foundation

/// API keys and provider sign-ins, saved on this Mac. See `DesktopSecrets`.
enum AISecrets {
    private static let store = DesktopSecrets(kind: "ai")

    static func key(for provider: AIProvider, baseURL: URL) throws -> String? {
        guard let data = try secret(account: keyAccount(for: provider, baseURL: baseURL)) else { return nil }
        guard let key = String(data: data, encoding: .utf8) else { throw AccessError.read }
        return key
    }

    /// Whether a key is saved, without reading it, so settings can show “Saved”
    /// without asking for Keychain access while an old item has yet to move.
    static func hasKey(for provider: AIProvider, baseURL: URL) throws -> Bool {
        do {
            return try store.contains(keyAccount(for: provider, baseURL: baseURL))
        } catch {
            throw AccessError.read
        }
    }

    static func secret(account: String) throws -> Data? {
        do {
            return try store.read(account)
        } catch {
            throw AccessError.read
        }
    }

    static func save(_ apiKey: String, for provider: AIProvider, baseURL: URL) throws {
        let key = apiKey.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !key.isEmpty else { throw AccessError.empty }
        try saveSecret(Data(key.utf8), account: keyAccount(for: provider, baseURL: baseURL))
    }

    static func saveSecret(_ data: Data, account: String) throws {
        do {
            try store.save(data, for: account)
        } catch {
            throw AccessError.save
        }
    }

    static func remove(for provider: AIProvider, baseURL: URL) throws {
        try removeSecret(account: keyAccount(for: provider, baseURL: baseURL))
    }

    static func removeSecret(account: String) throws {
        do {
            try store.remove(account)
        } catch {
            throw AccessError.remove
        }
    }

    private static func keyAccount(for provider: AIProvider, baseURL: URL) -> String {
        // Scope custom credentials to the complete API base URL, including its path.
        provider == .custom ? provider.rawValue + "|" + baseURL.absoluteString : provider.rawValue
    }

    private enum AccessError: LocalizedError {
        case read, save, remove, empty

        var errorDescription: String? {
            switch self {
            case .read: words("Couldn’t read the saved API key.", "无法读取已保存的 API Key。")
            case .save: words("Couldn’t save the API key.", "无法保存 API Key。")
            case .remove: words("Couldn’t remove the saved API key.", "无法移除已保存的 API Key。")
            case .empty: words("Enter an API key first.", "请先输入 API Key。")
            }
        }
    }
}
