import AppKit

enum GeminiAccount {
    private static let keychainAccount = "gemini.oauth"
    static let scope = "https://www.googleapis.com/auth/generative-language.retriever"
    static let cloudScope = "https://www.googleapis.com/auth/cloud-platform"

    struct Client: Codable, Sendable {
        let id: String
        let secret: String
        let project: String

        init(data: Data) throws {
            struct ClientFile: Decodable {
                struct Installed: Decodable {
                    let client_id: String
                    let client_secret: String
                    let project_id: String
                }
                let installed: Installed
            }
            guard data.count <= 64 * 1024,
                  let client = try? JSONDecoder().decode(ClientFile.self, from: data).installed,
                  client.client_id.hasSuffix(".apps.googleusercontent.com"),
                  Self.validCredential(client.client_id), Self.validCredential(client.client_secret),
                  client.project_id.range(of: #"^[a-z][a-z0-9-]{4,28}[a-z0-9]$"#, options: .regularExpression) != nil else {
                throw Issue.clientFile
            }
            id = client.client_id
            secret = client.client_secret
            project = client.project_id
        }

        static func validCredential(_ value: String) -> Bool {
            (1...4096).contains(value.utf8.count) && value.utf8.allSatisfy { (33...126).contains($0) }
        }
    }

    struct Session: Codable, Sendable {
        let id: UUID
        let client: Client
        let refreshToken: String
        let accessToken: String
        let expiresAt: Date

        var connection: AIConnection {
            AIConnection(provider: .gemini, address: "", apiKey: accessToken, quotaProject: client.project)
        }
    }

    enum Issue: LocalizedError {
        case clientFile, declined, authorization, missingSession, staleSession, network

        var errorDescription: String? {
            switch self {
            case .clientFile:
                words("Choose the JSON downloaded for a Google OAuth Desktop app client.", "请选择 Google OAuth 桌面应用客户端下载的 JSON。")
            case .declined:
                words("Google did not grant Gemini API access.", "Google 未授予 Gemini API 访问权限。")
            case .authorization:
                words("Google couldn’t authorize Gemini for this project. Check its OAuth client, API access and billing.", "Google 无法为此项目授权 Gemini。请检查 OAuth 客户端、API 权限和计费设置。")
            case .missingSession:
                words("Connect a Google Cloud project in AI Settings first.", "请先在 AI 设置中连接 Google Cloud 项目。")
            case .staleSession:
                words("The Google connection changed. Review the new connection before trying again.", "Google 连接已变更，请核对新连接后重试。")
            case .network:
                words("Couldn’t reach Google to complete authorization.", "无法连接 Google 以完成授权。")
            }
        }
    }

    static func saved() throws -> Session? {
        guard let data = try AIKeychain.secret(account: keychainAccount) else { return nil }
        return try JSONDecoder().decode(Session.self, from: data)
    }

    static func save(_ session: Session) throws {
        try AIKeychain.saveSecret(JSONEncoder().encode(session), account: keychainAccount)
    }

    static func remove() throws {
        try AIKeychain.removeSecret(account: keychainAccount)
    }

    static func signIn(_ client: Client) async throws -> Session {
        let attempt = try DesktopOAuthAttempt()
        let reply = try await DesktopOAuthLoopback.collect(path: "/") { redirect in
            guard NSWorkspace.shared.open(authorizationURL(client: client, attempt: attempt, redirect: redirect)) else {
                throw Issue.network
            }
        } callback: {
            try callback($0, state: attempt.state)
        }
        let token = try await exchange(client, fields: [
            "code": reply.code, "redirect_uri": reply.redirect.absoluteString,
            "code_verifier": attempt.verifier, "grant_type": "authorization_code",
        ])
        if let requested = token.scope, !requested.split(separator: " ").contains(Substring(scope)),
           !requested.split(separator: " ").contains(Substring(cloudScope)) {
            throw Issue.declined
        }
        return try token.session(id: UUID(), client: client, previous: nil)
    }

    static func authorizationURL(client: Client, attempt: DesktopOAuthAttempt, redirect: URL) -> URL {
        var url = URLComponents(string: "https://accounts.google.com/o/oauth2/v2/auth")!
        url.queryItems = [
            URLQueryItem(name: "client_id", value: client.id),
            URLQueryItem(name: "redirect_uri", value: redirect.absoluteString),
            URLQueryItem(name: "response_type", value: "code"),
            URLQueryItem(name: "scope", value: scope),
            URLQueryItem(name: "state", value: attempt.state),
            URLQueryItem(name: "code_challenge", value: attempt.challenge),
            URLQueryItem(name: "code_challenge_method", value: "S256"),
            URLQueryItem(name: "access_type", value: "offline"),
            URLQueryItem(name: "prompt", value: "consent select_account"),
        ]
        return url.url!
    }

    static func callback(_ url: URLComponents, state: String) throws -> (code: String, redirect: URL)? {
        let values = url.queryItems ?? []
        guard values.filter({ $0.name == "state" }).map(\.value) == [state] else { return nil }
        guard !values.contains(where: { $0.name == "error" }) else { throw Issue.declined }
        var redirect = url
        redirect.query = nil
        let codes = values.filter { $0.name == "code" }.compactMap(\.value)
        guard codes.count == 1, let code = codes.first, Client.validCredential(code),
              let address = redirect.url else { throw Issue.authorization }
        return (code, address)
    }

    static func refresh(_ session: Session) async throws -> Session {
        let token = try await exchange(session.client, fields: [
            "refresh_token": session.refreshToken, "grant_type": "refresh_token",
        ])
        return try token.session(id: session.id, client: session.client, previous: session.refreshToken)
    }

    static func revoke(_ session: Session) async throws {
        _ = try await request("revoke", fields: ["token": session.refreshToken])
    }

    private static func exchange(_ client: Client, fields: [String: String]) async throws -> Response {
        var body = fields
        body["client_id"] = client.id
        body["client_secret"] = client.secret
        let data = try await request("token", fields: body)
        guard let token = try? JSONDecoder().decode(Response.self, from: data) else { throw Issue.authorization }
        return token
    }

    private static func request(_ path: String, fields: [String: String]) async throws -> Data {
        var request = URLRequest(url: URL(string: "https://oauth2.googleapis.com/\(path)")!, timeoutInterval: 15)
        request.httpMethod = "POST"
        request.setValue("application/x-www-form-urlencoded", forHTTPHeaderField: "Content-Type")
        let safe = CharacterSet(charactersIn: "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~")
        let form = fields.sorted { $0.key < $1.key }.map { key, value in
            "\(key)=\(value.addingPercentEncoding(withAllowedCharacters: safe)!)"
        }.joined(separator: "&")
        request.httpBody = Data(form.utf8)

        let configuration = URLSessionConfiguration.ephemeral
        configuration.timeoutIntervalForResource = 20
        configuration.httpShouldSetCookies = false
        let session = URLSession(configuration: configuration, delegate: AIRequestDelegate(), delegateQueue: nil)
        defer { session.invalidateAndCancel() }
        do {
            let (bytes, response) = try await session.bytes(for: request)
            guard let http = response as? HTTPURLResponse, http.statusCode == 200 else { throw Issue.authorization }
            var data = Data()
            for try await byte in bytes {
                guard data.count < 64 * 1024 else { throw Issue.authorization }
                data.append(byte)
            }
            return data
        } catch let error as Issue {
            throw error
        } catch {
            try Task.checkCancellation()
            throw Issue.network
        }
    }

    private struct Response: Decodable {
        let access_token: String
        let refresh_token: String?
        let token_type: String
        let expires_in: Int
        let scope: String?

        func session(id: UUID, client: Client, previous: String?) throws -> Session {
            guard let refreshToken = refresh_token ?? previous,
                  Client.validCredential(refreshToken), Client.validCredential(access_token),
                  token_type.lowercased() == "bearer", (1...86_400).contains(expires_in) else { throw Issue.authorization }
            return Session(id: id, client: client, refreshToken: refreshToken, accessToken: access_token,
                           expiresAt: Date().addingTimeInterval(TimeInterval(expires_in)))
        }
    }
}

actor GeminiAccountConnection {
    static let shared = GeminiAccountConnection()
    private var request: (id: UUID, task: Task<GeminiAccount.Session, Error>)?

    func connection(for id: UUID) async throws -> AIConnection {
        guard let session = try GeminiAccount.saved() else { throw GeminiAccount.Issue.missingSession }
        guard session.id == id else { throw GeminiAccount.Issue.staleSession }
        guard session.expiresAt.timeIntervalSinceNow < 60 else { return session.connection }

        let task: Task<GeminiAccount.Session, Error>
        if let request, request.id == id {
            task = request.task
        } else {
            task = Task { try await GeminiAccount.refresh(session) }
            request = (id, task)
        }
        do {
            let refreshed = try await task.value
            guard try GeminiAccount.saved()?.id == id else { throw GeminiAccount.Issue.staleSession }
            if request?.id == id {
                try GeminiAccount.save(refreshed)
                request = nil
            }
            try Task.checkCancellation()
            return refreshed.connection
        } catch {
            if request?.id == id { request = nil }
            throw error
        }
    }

    func disconnect() throws -> GeminiAccount.Session? {
        let session = try GeminiAccount.saved()
        try GeminiAccount.remove()
        request?.task.cancel()
        request = nil
        return session
    }

    func save(_ session: GeminiAccount.Session) throws {
        try GeminiAccount.save(session)
        request?.task.cancel()
        request = nil
    }
}
