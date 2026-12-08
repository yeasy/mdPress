import Foundation
import Security

@main
struct DesktopSecretsWorkflows {
    static func main() throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("mdpress-secrets-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let kind = "workflow-test-\(UUID().uuidString)"
        let store = DesktopSecrets(kind: kind, folder: root.appendingPathComponent(kind, isDirectory: true))

        // Saved secrets live in owner-only files and read back unchanged.
        let custom = "custom|https://example.com/" + String(repeating: "v1/", count: 80)
        try check(store.read("openAI") == nil && !store.contains("openAI"))
        try store.save(Data("sk-first".utf8), for: "openAI")
        try store.save(Data("sk-second".utf8), for: "openAI")
        try store.save(Data("sk-custom".utf8), for: custom)
        try check(store.read("openAI") == Data("sk-second".utf8))
        try check(store.read(custom) == Data("sk-custom".utf8))
        // A digest-named account is readable but not listed.
        try check(store.contains("openAI") && store.accounts() == ["openAI"])
        precondition(DesktopSecrets.name(for: custom).hasPrefix("sha256-"))
        precondition(DesktopSecrets.account(named: DesktopSecrets.name(for: "user/1+2?")) == "user/1+2?")
        try permissions(store.folder, 0o700)
        // Kept out of backups, and by default out of Spotlight.
        try check(store.folder.resourceValues(forKeys: [.isExcludedFromBackupKey]).isExcludedFromBackup == true)
        precondition(DesktopSecrets(kind: "ai").folder.deletingLastPathComponent().pathExtension == "noindex")
        for file in try FileManager.default.contentsOfDirectory(atPath: store.folder.path) {
            try permissions(store.folder.appendingPathComponent(file), 0o600)
        }

        try store.remove("openAI")
        try store.remove("openAI")
        try check(store.read("openAI") == nil && !store.contains("openAI"))

        if ProcessInfo.processInfo.environment["MDPRESS_KEYCHAIN_TESTS"] == "1" {
            try keychainMove(store)
        }
        print("Desktop secrets workflows passed")
    }

    /// A Keychain item from an earlier build moves into a file and leaves Keychain.
    private static func keychainMove(_ store: DesktopSecrets) throws {
        let item: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: store.legacyService,
            kSecAttrAccount as String: "gemini",
        ]
        defer { SecItemDelete(item as CFDictionary) }
        let added = SecItemAdd(item.merging([kSecValueData as String: Data("legacy".utf8)]) { a, _ in a } as CFDictionary, nil)
        precondition(added == errSecSuccess, "SecItemAdd: \(added)")
        try check(store.contains("gemini") && store.accounts().contains("gemini"))
        try check(store.read("gemini") == Data("legacy".utf8))
        precondition(SecItemCopyMatching(item as CFDictionary, nil) == errSecItemNotFound)
        try check(store.read("gemini") == Data("legacy".utf8))
        try store.remove("gemini")
        try check(!store.contains("gemini"))
    }

    private static func check(_ condition: @autoclosure () throws -> Bool, line: UInt = #line) rethrows {
        let passed = try condition()
        precondition(passed, "Check failed on line \(line)")
    }

    private static func permissions(_ url: URL, _ expected: Int) throws {
        let mode = try FileManager.default.attributesOfItem(atPath: url.path)[.posixPermissions] as? Int
        precondition(mode == expected, "\(url.lastPathComponent) has mode \(String(mode ?? 0, radix: 8))")
    }
}
