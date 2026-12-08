import CryptoKit
import Foundation
import Security

/// API keys and sign-in records, kept in files only this user can read.
///
/// The app is signed without a stable identity, so macOS ties a Keychain item's
/// “Always Allow” to one build and asks for access again after every update. Files
/// never ask. Items an earlier build left in Keychain move here the first time
/// they are needed, which asks once more.
///
/// The files stay out of Time Machine and Spotlight: a backup disk may not be
/// encrypted, and Spotlight would otherwise index the plain text. Spotlight skips
/// any folder whose name ends in “.noindex”.
struct DesktopSecrets: Sendable {
    /// The Keychain service earlier builds used for these secrets.
    let legacyService: String
    let folder: URL

    enum Failure: Error {
        case read, save, remove
    }

    init(kind: String, folder: URL? = nil) {
        let bundle = Bundle.main.bundleIdentifier ?? "io.github.yeasy.mdpress.desktop"
        legacyService = bundle + "." + kind
        self.folder = folder ?? URL.applicationSupportDirectory
            .appendingPathComponent(bundle, isDirectory: true)
            .appendingPathComponent("Credentials.noindex", isDirectory: true)
            .appendingPathComponent(kind, isDirectory: true)
    }

    func read(_ account: String) throws -> Data? {
        let file = dataFile(account)
        do {
            return try Data(contentsOf: file)
        } catch CocoaError.fileReadNoSuchFile {
            return try moveFromKeychain(account)
        } catch {
            throw Failure.read
        }
    }

    /// Whether a secret is saved, without reading it: an item still in Keychain
    /// is found from its attributes, which macOS hands over without asking.
    func contains(_ account: String) throws -> Bool {
        if FileManager.default.fileExists(atPath: dataFile(account).path) { return true }
        return try keychainHolds(account)
    }

    func save(_ data: Data, for account: String) throws {
        do {
            try prepareFolder()
            let file = dataFile(account)
            try data.write(to: file, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
            try? FileManager.default.removeItem(at: setAside(account))
        } catch {
            throw Failure.save
        }
        forgetKeychainItem(account)
    }

    func remove(_ account: String) throws {
        do {
            try FileManager.default.removeItem(at: dataFile(account))
        } catch CocoaError.fileNoSuchFile {
        } catch {
            throw Failure.remove
        }
        forgetKeychainItem(account)
    }

    /// Every account with a saved secret, those still in Keychain included.
    func accounts() throws -> Set<String> {
        var names = Set<String>()
        var setAside = Set<String>()
        let files = (try? FileManager.default.contentsOfDirectory(atPath: folder.path)) ?? []
        for file in files {
            if file.hasSuffix(Self.setAsideSuffix) {
                if let account = Self.account(named: String(file.dropLast(Self.setAsideSuffix.count))) {
                    setAside.insert(account)
                }
            } else if let account = Self.account(named: file) {
                names.insert(account)
            }
        }
        var query = keychainItem()
        query[kSecReturnAttributes as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitAll
        var result: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        guard status == errSecSuccess || status == errSecItemNotFound else { throw Failure.read }
        for item in result as? [[String: Any]] ?? [] {
            if let account = item[kSecAttrAccount as String] as? String, !setAside.contains(account) {
                names.insert(account)
            }
        }
        return names
    }

    // MARK: Keychain items from earlier builds

    private func moveFromKeychain(_ account: String) throws -> Data? {
        // Checking first keeps a missing secret from ever bringing up a prompt.
        guard try keychainHolds(account) else { return nil }
        var query = keychainItem(account)
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var result: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        if status == errSecItemNotFound { return nil }
        guard status == errSecSuccess, let data = result as? Data else { throw Failure.read }
        try save(data, for: account)
        return data
    }

    private func keychainHolds(_ account: String) throws -> Bool {
        if FileManager.default.fileExists(atPath: setAside(account).path) { return false }
        var query = keychainItem(account)
        query[kSecReturnAttributes as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var result: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        if status == errSecItemNotFound { return false }
        guard status == errSecSuccess else { throw Failure.read }
        return true
    }

    /// Deletes the account's Keychain item. macOS refuses, without asking, when this
    /// build was never allowed to change the item; a marker file then tells later
    /// lookups to pass over it.
    private func forgetKeychainItem(_ account: String) {
        let status = SecItemDelete(keychainItem(account) as CFDictionary)
        guard status != errSecSuccess, status != errSecItemNotFound else { return }
        try? prepareFolder()
        FileManager.default.createFile(atPath: setAside(account).path, contents: nil,
                                       attributes: [.posixPermissions: 0o600])
    }

    private func keychainItem(_ account: String? = nil) -> [String: Any] {
        var query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: legacyService,
        ]
        query[kSecAttrAccount as String] = account
        return query
    }

    // MARK: Files

    private static let setAsideSuffix = ".keychain-set-aside"

    private func prepareFolder() throws {
        let manager = FileManager.default
        try manager.createDirectory(at: folder, withIntermediateDirectories: true,
                                    attributes: [.posixPermissions: 0o700])
        try manager.setAttributes([.posixPermissions: 0o700], ofItemAtPath: folder.path)
        var excluded = URLResourceValues()
        excluded.isExcludedFromBackup = true
        var location = folder
        try location.setResourceValues(excluded)
    }

    private func dataFile(_ account: String) -> URL {
        folder.appendingPathComponent(Self.name(for: account), isDirectory: false)
    }

    private func setAside(_ account: String) -> URL {
        folder.appendingPathComponent(Self.name(for: account) + Self.setAsideSuffix, isDirectory: false)
    }

    /// A file name for the account: base64url, or a digest when that would be too long
    /// for a file name (a custom provider's account carries its whole address).
    static func name(for account: String) -> String {
        let encoded = Data(account.utf8).base64EncodedString()
            .replacingOccurrences(of: "+", with: "-")
            .replacingOccurrences(of: "/", with: "_")
            .replacingOccurrences(of: "=", with: "")
        guard encoded.count > 200 else { return encoded }
        return "sha256-" + SHA256.hash(data: Data(account.utf8)).map { String(format: "%02x", $0) }.joined()
    }

    static func account(named name: String) -> String? {
        guard !name.hasPrefix("sha256-"), !name.hasPrefix(".") else { return nil }
        var base64 = name.replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/")
        base64 += String(repeating: "=", count: (4 - base64.count % 4) % 4)
        guard let data = Data(base64Encoded: base64) else { return nil }
        return String(data: data, encoding: .utf8)
    }
}
