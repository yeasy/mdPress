import AppKit
import Foundation

enum OpenRouterAuthentication: String {
    case apiKey, browser

    static let preference = "aiOpenRouterAuthentication"
    static let modelPreference = "aiOpenRouterBrowserModel"
}

actor OpenRouterAccount {
    static let shared = OpenRouterAccount(store: .keychain)
    static let manageKeysURL = URL(string: "https://openrouter.ai/settings/keys")!

    struct Session: Sendable, Equatable {
        let id: UUID
    }

    struct Store: Sendable {
        let read: @Sendable () throws -> Data?
        let save: @Sendable (Data) throws -> Void
        let remove: @Sendable () throws -> Void

        private static let browserAccount = "openRouter.browser"
        static let keychain = Store(
            read: { try AIKeychain.secret(account: browserAccount) },
            save: { try AIKeychain.saveSecret($0, account: browserAccount) },
            remove: { try AIKeychain.removeSecret(account: browserAccount) }
        )
    }

    enum Issue: LocalizedError {
        case signIn, sessionChanged, callback, denied, invalidResponse, exchangeRejected(Int), unavailable

        var errorDescription: String? {
            switch self {
            case .signIn:
                words("Connect your OpenRouter account in AI Settings.", "请在 AI 设置中连接 OpenRouter 账号。")
            case .sessionChanged:
                words("The OpenRouter connection changed. Preview the request again before sending.", "OpenRouter 连接已更改，请重新预览请求后发送。")
            case .callback:
                words("OpenRouter returned an incomplete authorization. Try signing in again.", "OpenRouter 返回的授权信息不完整，请重新登录。")
            case .denied:
                words("OpenRouter authorization was declined.", "OpenRouter 授权未获同意。")
            case .invalidResponse:
                words("OpenRouter didn’t return a usable API key. Try signing in again.", "OpenRouter 未返回可用的 API 密钥，请重新登录。")
            case .exchangeRejected(let status):
                words("OpenRouter rejected the authorization code (HTTP \(status)). Try signing in again.",
                      "OpenRouter 拒绝了授权代码（HTTP \(status)），请重新登录。")
            case .unavailable:
                words("Couldn’t reach OpenRouter to finish signing in. Try again.", "无法连接 OpenRouter 完成登录，请重试。")
            }
        }
    }

    private struct Record: Codable {
        let id: UUID
        let key: String
    }

    private let store: Store
    private var signInTask: (id: UUID, task: Task<String, Error>)?

    init(store: Store) {
        self.store = store
    }

    nonisolated func saved() throws -> Session? { try record().map { Session(id: $0.id) } }

    func signIn(
        using configuration: URLSessionConfiguration = .ephemeral,
        open: @escaping @MainActor @Sendable (URL) throws -> Void = { url in
            guard NSWorkspace.shared.open(url) else { throw DesktopOAuthLoopback.Issue.couldNotStart }
        }
    ) async throws -> Session {
        try Task.checkCancellation()
        let previous = try store.read()
        let id = UUID()
        let authorization = OpenRouterAuthorization(attempt: try DesktopOAuthAttempt())
        signInTask?.task.cancel()
        let task = Task {
            let code = try await DesktopOAuthLoopback.collect(path: authorization.callbackPath) { callback in
                try open(authorization.url(redirect: callback))
            } callback: { callback in
                try authorization.code(from: callback)
            }
            return try await authorization.exchange(code: code, using: configuration)
        }
        signInTask = (id, task)
        defer { if signInTask?.id == id { signInTask = nil } }
        let key = try await withTaskCancellationHandler {
            try await task.value
        } onCancel: {
            task.cancel()
        }

        try Task.checkCancellation()
        guard signInTask?.id == id else { throw CancellationError() }
        guard try store.read() == previous else { throw Issue.sessionChanged }
        try store.save(JSONEncoder().encode(Record(id: id, key: key)))
        return Session(id: id)
    }

    func disconnect() throws {
        signInTask?.task.cancel()
        signInTask = nil
        try store.remove()
    }

    func connection(for id: UUID) throws -> AIConnection {
        guard let record = try record(), record.id == id else { throw Issue.sessionChanged }
        return AIConnection(provider: .openRouter, address: "", apiKey: record.key, openRouterUserCatalog: true)
    }

    private nonisolated func record() throws -> Record? {
        guard let data = try store.read() else { return nil }
        guard let record = try? JSONDecoder().decode(Record.self, from: data),
              OpenRouterAuthorization.validKey(record.key) else { throw Issue.invalidResponse }
        return record
    }
}

struct OpenRouterAuthorization: Sendable {
    let attempt: DesktopOAuthAttempt
    var callbackPath: String { "/auth/openrouter/\(attempt.nonce)" }

    func url(redirect: URL) throws -> URL {
        var url = URLComponents()
        url.scheme = "https"
        url.host = "openrouter.ai"
        url.path = "/auth"
        url.queryItems = [
            URLQueryItem(name: "callback_url", value: redirect.absoluteString),
            URLQueryItem(name: "code_challenge", value: attempt.challenge),
            URLQueryItem(name: "code_challenge_method", value: "S256"),
            URLQueryItem(name: "key_label", value: "mdPress"),
            URLQueryItem(name: "state", value: attempt.state)
        ]
        guard let result = url.url else { throw OpenRouterAccount.Issue.callback }
        return result
    }

    func code(from callback: URLComponents) throws -> String? {
        guard callback.percentEncodedPath == callbackPath else { return nil }
        let query = Dictionary(grouping: callback.queryItems ?? [], by: \.name)
        // OpenRouter omits state on denial. The independently random path binds that reply.
        if query["state"] == nil, query["code"] == nil,
           let error = query["error"], error.count == 1, error.first?.value == "access_denied" {
            throw OpenRouterAccount.Issue.denied
        }
        guard let state = query["state"], state.count == 1, state.first?.value == attempt.state else { return nil }
        if let error = query["error"] {
            guard error.count == 1, query["code"] == nil else { return nil }
            throw error.first?.value == "access_denied" ? OpenRouterAccount.Issue.denied : OpenRouterAccount.Issue.callback
        }
        guard let codes = query["code"], codes.count == 1, let code = codes.first?.value,
              (1...8_192).contains(code.utf8.count), code.utf8.allSatisfy({ (33...126).contains($0) }) else {
            return nil
        }
        return code
    }

    func exchange(code: String, using configuration: URLSessionConfiguration) async throws -> String {
        struct Credential: Decodable { let key: String }
        let url = URL(string: "https://openrouter.ai/api/v1/auth/keys")!
        var request = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 20)
        request.httpMethod = "POST"
        request.httpShouldHandleCookies = false
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        request.httpBody = try JSONSerialization.data(withJSONObject: [
            "code": code, "code_verifier": attempt.verifier, "code_challenge_method": "S256"
        ])

        let settings = configuration.copy() as! URLSessionConfiguration
        settings.timeoutIntervalForResource = 30
        settings.urlCache = nil
        settings.httpCookieStorage = nil
        settings.httpShouldSetCookies = false
        settings.urlCredentialStorage = nil
        // An authenticated browser session is used only for consent. The PKCE exchange is public.
        settings.httpAdditionalHeaders = nil
        let session = URLSession(configuration: settings, delegate: AIRequestDelegate(), delegateQueue: nil)
        defer { session.invalidateAndCancel() }

        do {
            let (bytes, response) = try await session.bytes(for: request)
            guard let http = response as? HTTPURLResponse else { throw OpenRouterAccount.Issue.invalidResponse }
            guard (200..<300).contains(http.statusCode) else {
                throw OpenRouterAccount.Issue.exchangeRejected(http.statusCode)
            }
            var data = Data()
            let limit = 16_384
            guard http.expectedContentLength <= limit else { throw OpenRouterAccount.Issue.invalidResponse }
            for try await byte in bytes {
                guard data.count < limit else { throw OpenRouterAccount.Issue.invalidResponse }
                data.append(byte)
            }
            try Task.checkCancellation()
            guard let result = try? JSONDecoder().decode(Credential.self, from: data), Self.validKey(result.key) else {
                throw OpenRouterAccount.Issue.invalidResponse
            }
            return result.key
        } catch let error as OpenRouterAccount.Issue {
            throw error
        } catch {
            if Task.isCancelled || (error as? URLError)?.code == .cancelled { throw CancellationError() }
            throw OpenRouterAccount.Issue.unavailable
        }
    }

    fileprivate static func validKey(_ key: String) -> Bool {
        (1...4_096).contains(key.utf8.count) && key.utf8.allSatisfy { (33...126).contains($0) }
    }
}
