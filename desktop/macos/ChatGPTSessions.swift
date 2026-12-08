import AppKit
import Darwin
import Foundation
import Security

enum OpenAIAuthentication: String {
    case apiKey, chatGPT

    static let preference = "aiOpenAIAuthentication"
    static let accountPreference = "aiChatGPTAccount"
    static func modelPreference(for account: String) -> String { "aiChatGPTModel.\(account)" }
    static func welcomedPreference(for account: String) -> String { "aiChatGPTWelcomed.\(account)" }
}

struct ChatGPTAccount: Identifiable, Sendable {
    let id: String
    let label: String
    let isSignedIn: Bool
    let permitsPlan: Bool
}

actor ChatGPTSessions {
    static let shared = ChatGPTSessions()

    private let client = ChatGPTPlanClient()
    private var signingOut = Set<String>()
    private var requests: [String: [UUID: @Sendable () -> Void]] = [:]
    private let terminalRefreshErrors: Set<String> = [
        "invalid_grant", "invalid_refresh_token", "token_expired", "refresh_token_expired",
        "refresh_token_invalidated", "refresh_token_reused"
    ]

    static func validateStoredAccount(_ id: String) throws {
        guard let account = try ChatGPTKeychain.load(id)?.account, account.isSignedIn else {
            throw ChatGPTPlanIssue.signIn
        }
        guard account.permitsPlan else { throw ChatGPTPlanIssue.planPermission }
    }

    func accounts() throws -> [ChatGPTAccount] {
        try ChatGPTKeychain.all().map(\.account).sorted {
            $0.label.localizedStandardCompare($1.label) == .orderedAscending
        }
    }

    func signIn(accountID: String? = nil, requestConsent: Bool = false) async throws -> ChatGPTAccount {
        let existing: ChatGPTRegistration?
        if let accountID {
            guard let registration = try ChatGPTKeychain.load(accountID) else { throw ChatGPTPlanIssue.signIn }
            existing = registration
        } else {
            existing = nil
        }
        let hostID = try await withStoreLock {
            let defaults = UserDefaults.standard
            if let host = defaults.string(forKey: "aiChatGPTHost") { return host }
            let host = "urn:uuid:\(UUID().uuidString.lowercased())"
            defaults.set(host, forKey: "aiChatGPTHost")
            return host
        }

        var issued = existing?.id
        for retry in 0...1 {
            let flow = ChatGPTAuthorization(
                attempt: try DesktopOAuthAttempt(), hostID: hostID, issuedClientID: issued,
                email: existing?.identity.email, idTokenHint: existing?.session?.idToken, requestConsent: requestConsent
            )
            let reply = try await DesktopOAuthLoopback.collect { redirect in
                let authorize = try flow.url(redirect: redirect)
                guard NSWorkspace.shared.open(authorize) else { throw DesktopOAuthLoopback.Issue.couldNotStart }
            } callback: { url in
                try flow.reply(from: url)
            }
            let response: ChatGPTTokenResponse
            do {
                response = try await client.exchange(code: reply.code, clientID: reply.clientID,
                                                     redirect: reply.redirect, verifier: flow.attempt.verifier)
            } catch let error as ChatGPTPlanIssue where error.code == "invalid_grant" && retry == 0 {
                issued = reply.clientID
                continue
            }
            guard let token = response.idToken else { throw ChatGPTPlanIssue.identity }
            let keys = try await client.signingKeys()
            let identity = try ChatGPTIdentity.verify(token, keys: keys, clientID: reply.clientID, nonce: flow.attempt.nonce)
            if let existing, existing.identity.subject != identity.subject { throw ChatGPTPlanIssue.accountChanged }

            let updated = ChatGPTRegistration(id: reply.clientID, identity: identity, session: ChatGPTCredentials(response))
            try Task.checkCancellation()
            return try await withStoreLock {
                if let record = try ChatGPTKeychain.load(updated.id), record.identity.subject != updated.identity.subject {
                    throw ChatGPTPlanIssue.accountChanged
                }
                try ChatGPTKeychain.save(updated)
                return updated.account
            }
        }
        throw ChatGPTPlanIssue.callback
    }

    func signOut(accountID: String) async throws -> Bool {
        guard signingOut.insert(accountID).inserted else { return false }
        defer { signingOut.remove(accountID) }
        requests[accountID]?.values.forEach { $0() }
        return try await withStoreLock {
            guard var record = try ChatGPTKeychain.load(accountID) else { return true }
            var revoked = true
            if let refresh = record.session?.refreshToken {
                revoked = await revoke(token: refresh, accountID: accountID)
            }
            record.session = nil
            try ChatGPTKeychain.save(record)
            return revoked
        }
    }

    func models(accountID: String) async throws -> [ChatGPTModel] {
        try await perform(accountID: accountID) { client, token in try await client.models(token: token) }
    }

    func generate(accountID: String, model: String, instructions: String, input: String, maxOutputTokens: Int,
                  onPartial: (@Sendable (String) -> Void)? = nil) async throws -> String {
        try await perform(accountID: accountID) { client, token in
            try await client.generate(token: token, model: model, instructions: instructions,
                                      input: input, maxOutputTokens: maxOutputTokens, onPartial: onPartial)
        }
    }

    private func perform<T: Sendable>(
        accountID: String, request: @escaping @Sendable (ChatGPTPlanClient, String) async throws -> T
    ) async throws -> T {
        let token = try await accessToken(accountID)
        guard !signingOut.contains(accountID) else { throw ChatGPTPlanIssue.signIn }
        try Task.checkCancellation()
        let id = UUID()
        let task = Task { [client] in try await request(client, token) }
        requests[accountID, default: [:]][id] = { task.cancel() }
        defer {
            requests[accountID]?[id] = nil
            if requests[accountID]?.isEmpty == true { requests[accountID] = nil }
        }
        do {
            return try await withTaskCancellationHandler {
                try await task.value
            } onCancel: {
                task.cancel()
            }
        } catch let error as ChatGPTPlanIssue where error.code == "subscription_sharing_invalid_user" {
            try await withStoreLock {
                guard var record = try ChatGPTKeychain.load(accountID), record.session?.accessToken == token else { return }
                record.session = nil
                try ChatGPTKeychain.save(record)
            }
            throw error
        }
    }

    private func accessToken(_ accountID: String) async throws -> String {
        guard !signingOut.contains(accountID) else { throw ChatGPTPlanIssue.signIn }
        return try await withStoreLock {
            guard var record = try ChatGPTKeychain.load(accountID), let credentials = record.session else {
                throw ChatGPTPlanIssue.signIn
            }
            guard credentials.permitsPlan else { throw ChatGPTPlanIssue.planPermission }
            if credentials.expiresAt.timeIntervalSinceNow > 60 { return credentials.accessToken }
            guard let refresh = credentials.refreshToken else {
                if credentials.expiresAt > .now { return credentials.accessToken }
                record.session = nil
                try ChatGPTKeychain.save(record)
                throw ChatGPTPlanIssue.signIn
            }

            let response: ChatGPTTokenResponse
            do {
                // A rotating refresh token is replaced under the same lock used to load it.
                response = try await client.refresh(token: refresh, clientID: accountID)
            } catch let error as ChatGPTPlanIssue where error.code.map(terminalRefreshErrors.contains) == true {
                record.session = nil
                try ChatGPTKeychain.save(record)
                throw ChatGPTPlanIssue.signIn
            }
            guard response.refreshToken?.isEmpty == false else { throw ChatGPTPlanIssue.invalidResponse }
            let replacement = ChatGPTCredentials(response, prior: credentials)
            record.session = replacement
            try ChatGPTKeychain.save(record)
            guard replacement.permitsPlan else { throw ChatGPTPlanIssue.planPermission }
            return replacement.accessToken
        }
    }

    private func revoke(token: String, accountID: String) async -> Bool {
        for delay in [0, 250] {
            do {
                if delay != 0 { try await Task.sleep(for: .milliseconds(delay)) }
                try await client.revoke(token: token, clientID: accountID)
                return true
            } catch ChatGPTPlanIssue.unavailable {
                continue
            } catch let error as ChatGPTPlanIssue where (error.httpStatus ?? 0) >= 500 {
                continue
            } catch {
                return false
            }
        }
        return false
    }

    // A second copy of the desktop app shares the same Keychain and rotating tokens.
    private func withStoreLock<Value>(_ operation: () async throws -> Value) async throws -> Value {
        let directory = URL.applicationSupportDirectory
            .appendingPathComponent(Bundle.main.bundleIdentifier ?? "io.github.yeasy.mdpress.desktop", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        let path = directory.appendingPathComponent("chatgpt-session.lock").path
        let descriptor = open(path, O_CREAT | O_RDWR | O_NOFOLLOW | O_CLOEXEC, 0o600)
        guard descriptor >= 0 else { throw ChatGPTKeychain.Issue.storage }
        defer { close(descriptor) }
        let deadline = ContinuousClock.now + .seconds(45)
        while flock(descriptor, LOCK_EX | LOCK_NB) != 0 {
            guard errno == EWOULDBLOCK, ContinuousClock.now < deadline else { throw ChatGPTKeychain.Issue.storage }
            try await Task.sleep(for: .milliseconds(100))
        }
        defer { flock(descriptor, LOCK_UN) }
        try Task.checkCancellation()
        return try await operation()
    }
}

private struct ChatGPTRegistration: Codable, Sendable {
    let id: String
    let identity: ChatGPTIdentity
    var session: ChatGPTCredentials?

    var account: ChatGPTAccount {
        let alias = identity.email.flatMap { $0.isEmpty ? nil : $0 }
            ?? words("ChatGPT account", "ChatGPT 账号")
        return ChatGPTAccount(id: id, label: "\(alias) · \(id.suffix(8))",
                              isSignedIn: session != nil, permitsPlan: session?.permitsPlan == true)
    }
}

private struct ChatGPTCredentials: Codable, Sendable {
    let accessToken: String
    let refreshToken: String?
    let idToken: String?
    let expiresAt: Date
    let scopes: Set<String>

    var permitsPlan: Bool {
        scopes.contains(ChatGPTPlanClient.directScope) && scopes.contains(ChatGPTPlanClient.invokeScope)
    }

    init(_ response: ChatGPTTokenResponse, prior: Self? = nil) {
        accessToken = response.accessToken
        refreshToken = response.refreshToken.flatMap { $0.isEmpty ? nil : $0 }
        // Keep the original ID token, which has a verified identity and nonce, as the hint.
        idToken = prior?.idToken ?? response.idToken
        expiresAt = Date.now.addingTimeInterval(response.expiresIn)
        scopes = response.scope.map { Set($0.split(whereSeparator: \.isWhitespace).map(String.init)) } ?? prior?.scopes ?? []
    }
}

private enum ChatGPTKeychain {
    private static let service = (Bundle.main.bundleIdentifier ?? "io.github.yeasy.mdpress.desktop") + ".chatgpt"

    enum Issue: LocalizedError {
        case storage
        var errorDescription: String? {
            words("Couldn’t access the protected ChatGPT sign-in record.", "无法访问受保护的 ChatGPT 登录记录。")
        }
    }

    static func all() throws -> [ChatGPTRegistration] {
        // The file-based macOS Keychain refuses kSecReturnData with kSecMatchLimitAll (errSecParam),
        // so list the account names first and read each record on its own.
        var query = item()
        query[kSecReturnAttributes as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitAll
        var result: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        if status == errSecItemNotFound { return [] }
        guard status == errSecSuccess, let items = result as? [[String: Any]] else { throw Issue.storage }
        let accounts = Set(items.compactMap { $0[kSecAttrAccount as String] as? String })
        return try accounts.compactMap(load)
    }

    static func load(_ account: String) throws -> ChatGPTRegistration? {
        var query = item(account)
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var result: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        if status == errSecItemNotFound { return nil }
        guard status == errSecSuccess, let data = result as? Data,
              let record = try? JSONDecoder().decode(ChatGPTRegistration.self, from: data), record.id == account else {
            throw Issue.storage
        }
        return record
    }

    static func save(_ registration: ChatGPTRegistration) throws {
        let query = item(registration.id)
        let values = [kSecValueData as String: try JSONEncoder().encode(registration)]
        let status = SecItemUpdate(query as CFDictionary, values as CFDictionary)
        if status == errSecSuccess { return }
        guard status == errSecItemNotFound,
              SecItemAdd(query.merging(values) { old, _ in old } as CFDictionary, nil) == errSecSuccess else {
            throw Issue.storage
        }
    }

    private static func item(_ account: String? = nil) -> [String: Any] {
        var query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: service
        ]
        query[kSecAttrAccount as String] = account
        return query
    }
}
