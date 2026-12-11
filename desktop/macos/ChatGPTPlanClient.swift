import Foundation

struct ChatGPTModel: Identifiable, Codable, Hashable, Sendable {
    let slug: String
    let displayName: String
    let visibility: String

    var id: String { slug }

    enum CodingKeys: String, CodingKey {
        case slug, visibility
        case displayName = "display_name"
    }
}

struct ChatGPTTokenResponse: Decodable, Sendable {
    let accessToken: String
    let refreshToken: String?
    let idToken: String?
    let expiresIn: TimeInterval
    let scope: String?
    let tokenType: String

    enum CodingKeys: String, CodingKey {
        case scope
        case accessToken = "access_token"
        case refreshToken = "refresh_token"
        case idToken = "id_token"
        case expiresIn = "expires_in"
        case tokenType = "token_type"
    }
}

enum ChatGPTPlanIssue: LocalizedError {
    case callback, denied, identity, accountChanged, signIn, planPermission, chooseModel, invalidResponse
    case unavailable, incomplete, outputTooLarge, emptyOutput, inputSize
    case http(status: Int, code: String?, param: String?, detail: String?, requestID: String?)
    case stream(code: String?, param: String?, requestID: String?)

    var httpStatus: Int? {
        if case .http(let status, _, _, _, _) = self { return status }
        return nil
    }

    var code: String? {
        switch self {
        case .http(_, let code, _, _, _), .stream(let code, _, _): code
        default: nil
        }
    }

    var errorDescription: String? {
        switch self {
        case .callback:
            words("OpenAI returned an incomplete sign-in result. Start again from settings.", "OpenAI 返回的登录信息不完整，请从设置中重试。")
        case .denied:
            words("ChatGPT sign-in was declined. You can continue with an API key or try again.", "ChatGPT 登录未获得授权。可以改用 API 密钥或重试。")
        case .identity:
            words("The ChatGPT account could not be verified. Sign in again.", "无法验证 ChatGPT 账号，请重新登录。")
        case .accountChanged:
            words("The signed-in account didn’t match the saved registration.", "本次登录的账号与已保存的注册信息不匹配。")
        case .signIn:
            words("Sign in with ChatGPT in AI settings.", "请在 AI 设置中登录 ChatGPT。")
        case .planPermission:
            words("Enable ChatGPT plan usage for this account in AI settings.", "请在 AI 设置中授权此账号使用 ChatGPT 套餐。")
        case .chooseModel:
            words("Choose an available ChatGPT model in AI settings.", "请在 AI 设置中选择可用的 ChatGPT 模型。")
        case .invalidResponse:
            words("OpenAI returned an unreadable response.", "OpenAI 返回了无法读取的响应。")
        case .unavailable:
            words("OpenAI is temporarily unavailable. Try again shortly.", "OpenAI 暂时无法连接，请稍后重试。")
        case .incomplete:
            words("The ChatGPT response ended before completion.", "ChatGPT 响应在生成完成前结束。")
        case .outputTooLarge:
            words("The ChatGPT response exceeded the output limit.", "ChatGPT 响应超过输出大小限制。")
        case .emptyOutput:
            words("ChatGPT didn’t return any text.", "ChatGPT 未返回文本。")
        case .inputSize:
            words("The text is empty or exceeds the request size limit.", "文本为空或超过请求大小限制。")
        case .http(let status, let code, _, _, let requestID):
            Self.httpDescription(status: status, code: code, requestID: requestID)
        case .stream(let code, _, let requestID):
            Self.httpDescription(status: nil, code: code, requestID: requestID)
        }
    }

    private static func httpDescription(status: Int?, code: String?, requestID: String?) -> String {
        let message: String
        switch code {
        case "subscription_sharing_user_not_eligible":
            message = words("This account or workspace isn’t eligible to use its ChatGPT plan in mdPress.", "此账号或工作区暂不支持在 mdPress 中使用 ChatGPT 套餐。")
        case "subscription_sharing_usage_limit_exceeded":
            message = words("ChatGPT usage limit reached. Review the limit in ChatGPT Settings → Usage.", "已达到 ChatGPT 用量上限，请在 ChatGPT「设置 → 用量」中查看。")
        case "subscription_sharing_usage_unavailable", "subscription_sharing_user_unavailable":
            message = words("ChatGPT plan availability couldn’t be checked. Try again shortly.", "暂时无法检查 ChatGPT 套餐可用性，请稍后重试。")
        case "subscription_sharing_unsupported_capability":
            message = words("This request or model isn’t supported by ChatGPT plan usage.", "此请求或模型不支持使用 ChatGPT 套餐。")
        case "subscription_sharing_invalid_user":
            message = words("OpenAI couldn’t validate this ChatGPT session. Sign in again.", "OpenAI 无法验证此 ChatGPT 会话，请重新登录。")
        default:
            switch status {
            case 401: message = words("OpenAI didn’t accept this ChatGPT session. Check the account and permissions in AI settings.", "OpenAI 未接受此 ChatGPT 会话，请在 AI 设置中检查账号和权限。")
            case 403: message = words("An account, workspace, or regional policy blocked this ChatGPT request.", "账号、工作区或地区政策阻止了此次 ChatGPT 请求。")
            case 503: message = words("ChatGPT plan access is temporarily unavailable. Try again shortly.", "ChatGPT 套餐访问暂时不可用，请稍后重试。")
            default:
                message = status.map { words("OpenAI returned HTTP \($0).", "OpenAI 返回 HTTP \($0)。") }
                    ?? words("The ChatGPT response ended before completion.", "ChatGPT 响应在生成完成前结束。")
            }
        }
        if let requestID { return words("\(message) Request ID \(requestID)", "\(message) 请求 ID \(requestID)") }
        return message
    }
}

struct ChatGPTPlanClient: Sendable {
    static let issuer = "https://auth.openai.com"
    static let resource = "https://api.openai.com/v1"
    static let baseURL = URL(string: resource)!
    static let usageURL = URL(string: "https://chatgpt.com/settings/usage")!
    static let authorize = URL(string: issuer + "/api/accounts/authorize")!
    static let directScope = "chatgpt.tokens.use.direct"
    static let invokeScope = "resource.invoke"
    static let scopes = "openid profile email offline_access resource.invoke chatgpt.tokens.use.direct"

    private struct Discovery: Decodable {
        let issuer: String
        let jwksURI: URL
        let revocationEndpoint: URL

        enum CodingKeys: String, CodingKey {
            case issuer
            case jwksURI = "jwks_uri"
            case revocationEndpoint = "revocation_endpoint"
        }
    }

    private let session: URLSession

    init(configuration: URLSessionConfiguration = .ephemeral) {
        configuration.timeoutIntervalForRequest = 20
        configuration.timeoutIntervalForResource = 150
        configuration.urlCache = nil
        configuration.urlCredentialStorage = nil
        configuration.httpCookieStorage = nil
        configuration.httpShouldSetCookies = false
        session = URLSession(configuration: configuration, delegate: RejectRedirects(), delegateQueue: nil)
    }

    func exchange(code: String, clientID: String, redirect: URL, verifier: String) async throws -> ChatGPTTokenResponse {
        try await token([
            "grant_type": "authorization_code", "client_id": clientID, "code": code,
            "redirect_uri": redirect.absoluteString, "code_verifier": verifier, "resource": Self.resource
        ])
    }

    func refresh(token value: String, clientID: String) async throws -> ChatGPTTokenResponse {
        try await token([
            "grant_type": "refresh_token", "client_id": clientID, "refresh_token": value, "resource": Self.resource
        ])
    }

    func revoke(token: String, clientID: String) async throws {
        let issuer = try await discover()
        _ = try await read(Self.form(url: issuer.revocationEndpoint, fields: [
            "token": token, "token_type_hint": "refresh_token", "client_id": clientID
        ]))
    }

    func signingKeys() async throws -> Data {
        let issuer = try await discover()
        return try await read(URLRequest(url: issuer.jwksURI))
    }

    func models(token: String) async throws -> [ChatGPTModel] {
        struct Catalog: Decodable { let models: [ChatGPTModel] }
        let request = Self.authorized("models", token: token)
        let data = try await read(request)
        guard let catalog = try? JSONDecoder().decode(Catalog.self, from: data) else {
            throw ChatGPTPlanIssue.invalidResponse
        }
        var seen = Set<String>()
        return catalog.models.filter { model in
            model.visibility == "list" && !model.displayName.isEmpty && model.slug.utf8.count <= 512
                && !model.slug.isEmpty && model.slug.utf8.allSatisfy { (33...126).contains($0) }
                && seen.insert(model.slug).inserted
        }
    }

    func generate(token: String, model: String, instructions: String, input: String, maxOutputTokens: Int,
                  onPartial: (@Sendable (String) -> Void)? = nil) async throws -> String {
        guard !input.isEmpty, input.utf8.count + instructions.utf8.count <= 256 * 1024,
              (1...16_384).contains(maxOutputTokens) else { throw ChatGPTPlanIssue.inputSize }
        var request = Self.authorized("responses", token: token)
        request.timeoutInterval = 90
        request.httpMethod = "POST"
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.setValue("text/event-stream", forHTTPHeaderField: "Accept")
        request.httpBody = try JSONSerialization.data(withJSONObject: [
            "model": model, "instructions": instructions, "input": [["role": "user", "content": input]],
            "store": false, "stream": true
        ])

        let (bytes, response) = try await checkedBytes(request)
        defer { bytes.task.cancel() }
        // The plan endpoint can label its event stream as plain text or omit the header.
        if let mimeType = response.mimeType, mimeType != "text/event-stream", mimeType != "text/plain" {
            throw ChatGPTPlanIssue.invalidResponse
        }
        // This route omits max_output_tokens. Bound accumulated client output instead.
        var decoder = ChatGPTResponseStream(outputLimit: max(8 * 1024, maxOutputTokens * 16),
                                            requestID: response.value(forHTTPHeaderField: "x-request-id"))
        var shown = 0
        for try await byte in bytes {
            if let text = try decoder.append(byte) { return text }
            if let onPartial, decoder.text.utf8.count != shown {
                shown = decoder.text.utf8.count
                onPartial(decoder.text)
            }
        }
        try Task.checkCancellation()
        throw ChatGPTPlanIssue.incomplete
    }

    private func token(_ fields: [String: String]) async throws -> ChatGPTTokenResponse {
        let url = URL(string: Self.issuer + "/api/accounts/oauth/token")!
        let data = try await read(Self.form(url: url, fields: fields))
        guard let token = try? JSONDecoder().decode(ChatGPTTokenResponse.self, from: data),
              token.tokenType.caseInsensitiveCompare("Bearer") == .orderedSame,
              !token.accessToken.isEmpty, token.accessToken.utf8.count <= 32_768,
              token.accessToken.utf8.allSatisfy({ (33...126).contains($0) }),
              token.expiresIn.isFinite, (1...86_400).contains(token.expiresIn) else {
            throw ChatGPTPlanIssue.invalidResponse
        }
        return token
    }

    private func discover() async throws -> Discovery {
        let url = URL(string: Self.issuer + "/.well-known/openid-configuration")!
        let data = try await read(URLRequest(url: url))
        guard let discovery = try? JSONDecoder().decode(Discovery.self, from: data),
              discovery.issuer == Self.issuer,
              Self.isIssuerURL(discovery.jwksURI), Self.isIssuerURL(discovery.revocationEndpoint) else {
            throw ChatGPTPlanIssue.identity
        }
        return discovery
    }

    private static func isIssuerURL(_ url: URL) -> Bool {
        url.scheme == "https" && url.host == "auth.openai.com" && url.port == nil
            && url.user == nil && url.password == nil && url.query == nil && url.fragment == nil
    }

    private static func authorized(_ endpoint: String, token: String) -> URLRequest {
        var request = URLRequest(url: baseURL.appendingPathComponent(endpoint))
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        return request
    }

    private static func form(url: URL, fields: [String: String]) -> URLRequest {
        var request = URLRequest(url: url)
        request.httpMethod = "POST"
        request.setValue("application/x-www-form-urlencoded", forHTTPHeaderField: "Content-Type")
        request.httpBody = Data(formEncode(fields).utf8)
        return request
    }

    static func formEncode(_ fields: [String: String]) -> String {
        let safe = CharacterSet(charactersIn: "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~")
        return fields.sorted { $0.key < $1.key }.map { key, value in
            "\(key)=\(value.addingPercentEncoding(withAllowedCharacters: safe)!)"
        }.joined(separator: "&")
    }

    private func read(_ request: URLRequest) async throws -> Data {
        let (bytes, _) = try await checkedBytes(request)
        defer { bytes.task.cancel() }
        return try await Self.read(bytes, limit: 1_048_576)
    }

    private func checkedBytes(_ request: URLRequest) async throws -> (URLSession.AsyncBytes, HTTPURLResponse) {
        let (bytes, response): (URLSession.AsyncBytes, URLResponse)
        do {
            (bytes, response) = try await session.bytes(for: request)
        } catch {
            try Task.checkCancellation()
            throw ChatGPTPlanIssue.unavailable
        }
        guard let http = response as? HTTPURLResponse else { throw ChatGPTPlanIssue.invalidResponse }
        guard (200..<300).contains(http.statusCode) else {
            defer { bytes.task.cancel() }
            let data = try? await Self.read(bytes, limit: 16_384)
            let body = data.flatMap { try? JSONSerialization.jsonObject(with: $0) } as? [String: Any]
            let error = body?["error"] as? [String: Any]
            throw ChatGPTPlanIssue.http(
                status: http.statusCode, code: error?["code"] as? String ?? body?["error"] as? String,
                param: error?["param"] as? String, detail: body?["detail"] as? String,
                requestID: http.value(forHTTPHeaderField: "x-request-id")
            )
        }
        return (bytes, http)
    }

    private static func read(_ bytes: URLSession.AsyncBytes, limit: Int) async throws -> Data {
        var data = Data()
        for try await byte in bytes {
            guard data.count < limit else { throw ChatGPTPlanIssue.invalidResponse }
            data.append(byte)
        }
        return data
    }

    private final class RejectRedirects: NSObject, URLSessionTaskDelegate {
        func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
                        newRequest request: URLRequest, completionHandler: @escaping (URLRequest?) -> Void) {
            completionHandler(nil)
        }
    }
}

struct ChatGPTResponseStream {
    private let outputLimit: Int
    private let requestID: String?
    private var received = 0
    private var output = ""
    private var outputBytes = 0
    /// The answer so far.
    var text: String { output }
    private var line = Data()
    private var event = Data()

    init(outputLimit: Int, requestID: String? = nil) {
        self.outputLimit = outputLimit
        self.requestID = requestID
    }

    mutating func append(_ byte: UInt8) throws -> String? {
        received += 1
        guard received <= 4_194_304 else { throw ChatGPTPlanIssue.outputTooLarge }
        guard byte == 10 else {
            line.append(byte)
            return nil
        }

        if line.last == 13 { line.removeLast() }
        defer { line.removeAll(keepingCapacity: true) }
        if line.starts(with: "data:".utf8) {
            if !event.isEmpty { event.append(10) }
            var payload = line.dropFirst(5)
            if payload.first == 32 { payload = payload.dropFirst() }
            event.append(contentsOf: payload)
        } else if line.isEmpty && !event.isEmpty {
            defer { event.removeAll(keepingCapacity: true) }
            return try appendEvent()
        }
        return nil
    }

    private mutating func appendEvent() throws -> String? {
        struct Event: Decodable {
            struct Response: Decodable {
                struct Failure: Decodable { let code: String?; let param: String? }
                let error: Failure?
            }
            let type: String
            let delta: String?
            let code: String?
            let param: String?
            let response: Response?
        }
        if event == Data("[DONE]".utf8) { throw ChatGPTPlanIssue.incomplete }
        guard let decoded = try? JSONDecoder().decode(Event.self, from: event) else { throw ChatGPTPlanIssue.invalidResponse }
        switch decoded.type {
        case "response.output_text.delta":
            guard let delta = decoded.delta else { throw ChatGPTPlanIssue.invalidResponse }
            outputBytes += delta.utf8.count
            guard outputBytes <= outputLimit else { throw ChatGPTPlanIssue.outputTooLarge }
            output += delta
        case "response.failed", "response.incomplete", "error":
            throw ChatGPTPlanIssue.stream(code: decoded.response?.error?.code ?? decoded.code,
                                          param: decoded.response?.error?.param ?? decoded.param, requestID: requestID)
        case "response.completed":
            guard !output.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
                throw ChatGPTPlanIssue.emptyOutput
            }
            return output
        default: break
        }
        return nil
    }
}
