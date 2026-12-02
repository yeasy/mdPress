import Darwin
import Foundation

enum AIProvider: String, CaseIterable, Identifiable, Sendable {
    case openAI, anthropic, gemini, custom

    var id: String { rawValue }

    var title: String {
        switch self {
        case .openAI: "OpenAI"
        case .anthropic: "Anthropic Claude"
        case .gemini: "Google Gemini"
        case .custom: words("Custom", "自定义")
        }
    }

    var keyPortal: URL? {
        switch self {
        case .openAI: URL(string: "https://platform.openai.com/api-keys")
        case .anthropic: URL(string: "https://platform.claude.com/settings/keys")
        case .gemini: URL(string: "https://aistudio.google.com/apikey")
        case .custom: nil
        }
    }

    fileprivate var baseURL: URL? {
        switch self {
        case .openAI: URL(string: "https://api.openai.com/v1")
        case .anthropic: URL(string: "https://api.anthropic.com/v1")
        case .gemini: URL(string: "https://generativelanguage.googleapis.com/v1beta")
        case .custom: nil
        }
    }
}

struct AIConnection: Sendable {
    let provider: AIProvider
    let address: String
    let apiKey: String

    private static let requestTimeout: TimeInterval = 10
    private var trimmedKey: String { apiKey.trimmingCharacters(in: .whitespacesAndNewlines) }

    func resolvedBaseURL() throws -> URL {
        if let baseURL = provider.baseURL { return baseURL }

        let raw = address.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !raw.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains),
              var components = URLComponents(string: raw),
              let scheme = components.scheme?.lowercased(), scheme == "http" || scheme == "https",
              let host = components.host?.lowercased(), !host.isEmpty,
              !host.unicodeScalars.contains(where: CharacterSet.whitespacesAndNewlines.contains),
              !host.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains),
              components.user == nil, components.password == nil,
              components.query == nil, components.fragment == nil else {
            throw AIConnectionError.address
        }
        if let port = components.port, !(1...65535).contains(port) {
            throw AIConnectionError.address
        }
        if scheme == "http" && !trimmedKey.isEmpty && !Self.isLoopback(host) {
            throw AIConnectionError.insecureKey
        }

        components.scheme = scheme
        components.host = host
        if (scheme == "http" && components.port == 80) || (scheme == "https" && components.port == 443) {
            components.port = nil
        }
        var path = components.percentEncodedPath
        while path.hasSuffix("/") { path.removeLast() }
        components.percentEncodedPath = path.isEmpty ? "/v1" : path
        guard let url = components.url else { throw AIConnectionError.address }
        return url
    }

    func test() async throws -> [String] {
        try await test(using: .ephemeral)
    }

    func test(using configuration: URLSessionConfiguration) async throws -> [String] {
        let request = try modelsRequest()
        configuration.timeoutIntervalForRequest = Self.requestTimeout
        configuration.timeoutIntervalForResource = 20
        configuration.urlCache = nil
        configuration.urlCredentialStorage = nil
        configuration.httpCookieStorage = nil
        configuration.httpShouldSetCookies = false

        let session = URLSession(configuration: configuration, delegate: ModelListDelegate(), delegateQueue: nil)
        defer { session.invalidateAndCancel() }

        do {
            let (bytes, response) = try await session.bytes(for: request)
            guard let http = response as? HTTPURLResponse else { throw AIConnectionError.response }
            switch http.statusCode {
            case 200..<300: break
            case 300..<400: throw AIConnectionError.redirect
            case 401, 403: throw AIConnectionError.authentication
            case 404: throw AIConnectionError.modelsEndpoint
            case 429: throw AIConnectionError.rateLimit
            default: throw AIConnectionError.status(http.statusCode)
            }

            let limit = 2 * 1024 * 1024
            guard response.expectedContentLength <= Int64(limit) else { throw AIConnectionError.responseSize }
            var data = Data()
            for try await byte in bytes {
                guard data.count < limit else { throw AIConnectionError.responseSize }
                data.append(byte)
                if data.count.isMultiple(of: 16_384) { try Task.checkCancellation() }
            }
            try Task.checkCancellation()
            return try modelNames(from: data)
        } catch let error as AIConnectionError {
            throw error
        } catch {
            if Task.isCancelled || (error as? URLError)?.code == .cancelled { throw CancellationError() }
            switch (error as? URLError)?.code {
            case .timedOut: throw AIConnectionError.timeout
            case .appTransportSecurityRequiresSecureConnection: throw AIConnectionError.transportSecurity
            default: throw AIConnectionError.network
            }
        }
    }

    private func modelsRequest() throws -> URLRequest {
        let baseURL = try resolvedBaseURL()
        let key = trimmedKey
        guard provider == .custom || !key.isEmpty else { throw AIConnectionError.missingKey }
        guard key.utf8.count <= 4_096, key.utf8.allSatisfy({ (33...126).contains($0) }) else {
            throw AIConnectionError.invalidKey
        }

        var request = URLRequest(url: baseURL.appendingPathComponent("models", isDirectory: false),
                                 cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: Self.requestTimeout)
        request.httpMethod = "GET"
        request.httpShouldHandleCookies = false
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        if provider == .anthropic {
            request.setValue("2026-10-21", forHTTPHeaderField: "anthropic-version")
        }
        if provider == .gemini {
            request.setValue(key, forHTTPHeaderField: "x-goog-api-key")
        } else if !key.isEmpty {
            request.setValue("Bearer \(key)", forHTTPHeaderField: "Authorization")
        }
        return request
    }

    private func modelNames(from data: Data) throws -> [String] {
        let decoder = JSONDecoder()
        let models: [String]
        if provider == .gemini {
            guard let listing = try? decoder.decode(GeminiModelList.self, from: data) else {
                throw AIConnectionError.response
            }
            models = listing.models.map { model in
                model.name.hasPrefix("models/") ? String(model.name.dropFirst("models/".count)) : model.name
            }
        } else {
            guard let listing = try? decoder.decode(ModelList.self, from: data) else {
                throw AIConnectionError.response
            }
            models = listing.data.map(\.id)
        }
        let key = trimmedKey
        var seen = Set<String>()
        return models.filter { name in
            !name.isEmpty && name.utf8.count <= 512 &&
                !name.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains) &&
                (key.isEmpty || (key.count < 8 ? name != key : !name.contains(key))) &&
                seen.insert(name).inserted
        }
    }

    private static func isLoopback(_ host: String) -> Bool {
        if host == "localhost" { return true }

        var ipv4 = in_addr()
        if inet_pton(AF_INET, host, &ipv4) == 1 {
            return UInt32(bigEndian: ipv4.s_addr) >> 24 == 127
        }

        let address = host.hasPrefix("[") && host.hasSuffix("]") ? String(host.dropFirst().dropLast()) : host
        var ipv6 = in6_addr()
        guard inet_pton(AF_INET6, address, &ipv6) == 1 else { return false }
        return withUnsafeBytes(of: ipv6) { $0.prefix(15).allSatisfy { $0 == 0 } && $0[15] == 1 }
    }

    private struct ModelList: Decodable {
        struct Model: Decodable { let id: String }
        let data: [Model]
    }

    private struct GeminiModelList: Decodable {
        struct Model: Decodable { let name: String }
        let models: [Model]
    }
}

private final class ModelListDelegate: NSObject, URLSessionTaskDelegate {
    func urlSession(_ session: URLSession, task: URLSessionTask,
                    willPerformHTTPRedirection response: HTTPURLResponse, newRequest request: URLRequest,
                    completionHandler: @escaping @Sendable (URLRequest?) -> Void) {
        // The configured host is the only destination allowed to receive a key.
        completionHandler(nil)
    }
}

private enum AIConnectionError: LocalizedError {
    case address, insecureKey, missingKey, invalidKey
    case redirect, authentication, modelsEndpoint, rateLimit, status(Int)
    case response, responseSize, timeout, transportSecurity, network

    var errorDescription: String? {
        switch self {
        case .address:
            words("Enter an HTTP or HTTPS base address without credentials, query, or fragment.",
                  "请输入 HTTP 或 HTTPS API 基础地址，地址中请勿包含凭据、查询参数或片段。")
        case .insecureKey:
            words("Use HTTPS to send an API key to a remote server.", "向远程服务器发送 API 密钥时，请使用 HTTPS。")
        case .missingKey:
            words("Enter an API key for this provider.", "请输入此服务商的 API 密钥。")
        case .invalidKey:
            words("Check the API key for spaces or invalid characters.", "请检查 API 密钥中是否含有空格或无效字符。")
        case .redirect:
            words("The service redirected the request. Verify the API base address.", "服务重定向了请求，请核对 API 基础地址。")
        case .authentication:
            words("The service rejected the credentials. Check the API key and its permissions.", "服务拒绝了凭据，请核对 API 密钥及其权限。")
        case .modelsEndpoint:
            words("The service has no model listing at this address. Check the API base address.", "服务在此地址没有模型列表，请核对 API 基础地址。")
        case .rateLimit:
            words("The service is limiting requests. Try again later.", "服务正在限制请求，请稍后重试。")
        case .status(let code):
            words("The service returned HTTP \(code).", "服务返回了 HTTP \(code)。")
        case .response:
            words("The service returned an unrecognized model list.", "服务返回了无法识别的模型列表。")
        case .responseSize:
            words("The model list exceeded the connection test’s size limit.", "服务返回的模型列表超出了连接测试的大小限制。")
        case .timeout:
            words("The service took too long to respond.", "等待服务响应超时。")
        case .transportSecurity:
            words("macOS requires HTTPS for this address.", "macOS 要求此地址使用 HTTPS。")
        case .network:
            words("Couldn’t reach the service. Check the address and your connection.", "无法连接服务，请检查地址和网络。")
        }
    }
}
