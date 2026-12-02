import Foundation
import Security

enum AIKeychain {
    private static let service = (Bundle.main.bundleIdentifier ?? "io.github.yeasy.mdpress.desktop") + ".ai"

    static func key(for provider: AIProvider, baseURL: URL) throws -> String? {
        var query = item(for: provider, baseURL: baseURL)
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var result: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        if status == errSecItemNotFound { return nil }
        guard status == errSecSuccess else { throw AccessError.read }
        guard let data = result as? Data, let key = String(data: data, encoding: .utf8) else { throw AccessError.read }
        return key
    }

    static func save(_ apiKey: String, for provider: AIProvider, baseURL: URL) throws {
        let key = apiKey.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !key.isEmpty else { throw AccessError.empty }
        let query = item(for: provider, baseURL: baseURL)
        let secret = [kSecValueData as String: Data(key.utf8)]
        let status = SecItemUpdate(query as CFDictionary, secret as CFDictionary)
        if status == errSecSuccess { return }
        guard status == errSecItemNotFound else { throw AccessError.save }
        let attributes = query.merging(secret) { original, _ in original }
        guard SecItemAdd(attributes as CFDictionary, nil) == errSecSuccess else { throw AccessError.save }
    }

    static func remove(for provider: AIProvider, baseURL: URL) throws {
        let status = SecItemDelete(item(for: provider, baseURL: baseURL) as CFDictionary)
        guard status == errSecSuccess || status == errSecItemNotFound else { throw AccessError.remove }
    }

    private static func item(for provider: AIProvider, baseURL: URL) -> [String: Any] {
        // Scope custom credentials to the complete API base URL, including its path.
        let account = provider == .custom ? provider.rawValue + "|" + baseURL.absoluteString : provider.rawValue
        return [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
        ]
    }

    private enum AccessError: LocalizedError {
        case read, save, remove, empty

        var errorDescription: String? {
            switch self {
            case .read: words("Couldn’t read the API key from Keychain.", "无法从钥匙串读取 API Key。")
            case .save: words("Couldn’t save the API key to Keychain.", "无法将 API Key 保存到钥匙串。")
            case .remove: words("Couldn’t remove the API key from Keychain.", "无法从钥匙串移除 API Key。")
            case .empty: words("Enter an API key first.", "请先输入 API Key。")
            }
        }
    }
}
