import Foundation
import Security

enum AIKeychain {
    private static let service = (Bundle.main.bundleIdentifier ?? "io.github.yeasy.mdpress.desktop") + ".ai"

    static func key(for provider: AIProvider, baseURL: URL) throws -> String? {
        guard let data = try secret(account: keyAccount(for: provider, baseURL: baseURL)) else { return nil }
        guard let key = String(data: data, encoding: .utf8) else { throw AccessError.read }
        return key
    }

    /// Whether a key is saved, read from the item's attributes alone. Keychain asks the
    /// person for access only when an item's secret is read, so settings can show
    /// “Saved” without a prompt.
    static func hasKey(for provider: AIProvider, baseURL: URL) throws -> Bool {
        let account = keyAccount(for: provider, baseURL: baseURL)
        if let known = cache.value(account) { return known != nil }
        var query = item(account: account)
        query[kSecReturnAttributes as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var result: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        if status == errSecItemNotFound { return false }
        guard status == errSecSuccess else { throw AccessError.read }
        return true
    }

    /// Reads a secret once per run. This app is signed without a stable identity, so
    /// macOS asks again for every item after each new build; a second read in the same
    /// run must not ask again when the person chose “Allow” rather than “Always Allow”.
    static func secret(account: String) throws -> Data? {
        if let known = cache.value(account) { return known }
        let data = try readSecret(account: account)
        cache.set(data, for: account)
        return data
    }

    private static func readSecret(account: String) throws -> Data? {
        var query = item(account: account)
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var result: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        if status == errSecItemNotFound { return nil }
        guard status == errSecSuccess else { throw AccessError.read }
        guard let data = result as? Data else { throw AccessError.read }
        return data
    }

    static func save(_ apiKey: String, for provider: AIProvider, baseURL: URL) throws {
        let key = apiKey.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !key.isEmpty else { throw AccessError.empty }
        try saveSecret(Data(key.utf8), account: keyAccount(for: provider, baseURL: baseURL))
    }

    static func saveSecret(_ data: Data, account: String) throws {
        let query = item(account: account)
        let secret = [kSecValueData as String: data]
        let status = SecItemUpdate(query as CFDictionary, secret as CFDictionary)
        if status == errSecSuccess {
            cache.set(data, for: account)
            return
        }
        guard status == errSecItemNotFound else { throw AccessError.save }
        let attributes = query.merging(secret) { original, _ in original }
        guard SecItemAdd(attributes as CFDictionary, nil) == errSecSuccess else { throw AccessError.save }
        cache.set(data, for: account)
    }

    static func remove(for provider: AIProvider, baseURL: URL) throws {
        try removeSecret(account: keyAccount(for: provider, baseURL: baseURL))
    }

    static func removeSecret(account: String) throws {
        let status = SecItemDelete(item(account: account) as CFDictionary)
        guard status == errSecSuccess || status == errSecItemNotFound else { throw AccessError.remove }
        cache.set(nil, for: account)
    }

    private static func keyAccount(for provider: AIProvider, baseURL: URL) -> String {
        // Scope custom credentials to the complete API base URL, including its path.
        provider == .custom ? provider.rawValue + "|" + baseURL.absoluteString : provider.rawValue
    }

    private static func item(account: String) -> [String: Any] {
        [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
        ]
    }

    private static let cache = SecretCache()

    /// Secrets already read or written in this run; a stored nil means “none saved”.
    private final class SecretCache: @unchecked Sendable {
        private let lock = NSLock()
        private var secrets: [String: Data?] = [:]

        func value(_ account: String) -> Data?? {
            lock.lock()
            defer { lock.unlock() }
            return secrets[account]
        }

        func set(_ data: Data?, for account: String) {
            lock.lock()
            defer { lock.unlock() }
            secrets[account] = .some(data)
        }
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
