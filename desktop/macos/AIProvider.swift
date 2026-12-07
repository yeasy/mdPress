import Darwin
import Foundation

enum AIProvider: String, CaseIterable, Identifiable, Sendable {
    case openAI, anthropic, gemini, openRouter, deepSeek, zhipu, siliconFlow, ollama, lmStudio, custom

    var id: String { rawValue }

    var title: String {
        switch self {
        case .openAI: "OpenAI"
        case .anthropic: "Anthropic Claude"
        case .gemini: "Google Gemini"
        case .openRouter: "OpenRouter"
        case .deepSeek: "DeepSeek"
        case .zhipu: words("Zhipu AI (BigModel)", "智谱 AI（BigModel）")
        case .siliconFlow: words("SiliconFlow", "硅基流动")
        case .ollama: "Ollama"
        case .lmStudio: "LM Studio"
        case .custom: words("Custom", "自定义")
        }
    }

    var keyPortal: URL? {
        switch self {
        case .openAI: URL(string: "https://platform.openai.com/api-keys")
        case .anthropic: URL(string: "https://platform.claude.com/settings/keys")
        case .gemini: URL(string: "https://aistudio.google.com/apikey")
        case .openRouter: URL(string: "https://openrouter.ai/settings/keys")
        case .deepSeek: URL(string: "https://platform.deepseek.com/api_keys")
        case .zhipu: URL(string: "https://bigmodel.cn/usercenter/proj-mgmt/apikeys")
        case .siliconFlow: URL(string: "https://cloud.siliconflow.cn/account/ak")
        case .ollama, .lmStudio, .custom: nil
        }
    }

    var defaultModel: String {
        switch self {
        case .openAI: "gpt-6-luna"
        case .anthropic: "claude-haiku-5-5"
        case .gemini: "gemini-3.5-flash-lite"
        case .deepSeek: "deepseek-flash"
        case .zhipu: "glm-5.4"
        // Free routing: an OpenRouter key works at once and never spends credits unasked.
        case .openRouter: "openrouter/free"
        // These catalogs differ per account or per Mac; the settings pick from the listed models.
        case .siliconFlow, .ollama, .lmStudio, .custom: ""
        }
    }

    var modelPreference: String { "aiModel.\(rawValue)" }
    var requiresAPIKey: Bool { self != .custom && self != .ollama && self != .lmStudio }

    fileprivate var baseURL: URL? {
        switch self {
        case .openAI: URL(string: "https://api.openai.com/v1")
        case .anthropic: URL(string: "https://api.anthropic.com/v1")
        case .gemini: URL(string: "https://generativelanguage.googleapis.com/v1beta")
        case .openRouter: URL(string: "https://openrouter.ai/api/v1")
        case .deepSeek: URL(string: "https://api.deepseek.com")
        case .zhipu: URL(string: "https://open.bigmodel.cn/api/paas/v4")
        case .siliconFlow: URL(string: "https://api.siliconflow.cn/v1")
        case .ollama: URL(string: "http://localhost:11434/v1")
        case .lmStudio: URL(string: "http://localhost:1234/v1")
        case .custom: nil
        }
    }
}

struct AIConnection: Sendable {
    let provider: AIProvider
    let address: String
    private let credential: String
    private let quotaProject: String?
    private let openRouterUserCatalog: Bool

    init(provider: AIProvider, address: String, apiKey: String, quotaProject: String? = nil,
         openRouterUserCatalog: Bool = false) {
        self.provider = provider
        self.address = address
        credential = apiKey
        self.quotaProject = quotaProject
        self.openRouterUserCatalog = provider == .openRouter && openRouterUserCatalog
    }

    private static let requestTimeout: TimeInterval = 10
    private var trimmedKey: String { credential.trimmingCharacters(in: .whitespacesAndNewlines) }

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

    func test(model: String? = nil) async throws -> [String] {
        try await test(using: .ephemeral, model: model)
    }

    func test(using configuration: URLSessionConfiguration, model: String? = nil) async throws -> [String] {
        if provider == .zhipu {
            let verified = try Self.modelIdentifier(model ?? provider.defaultModel, for: provider)
            _ = try await generateText(model: verified, instructions: "Reply with the single word OK.",
                                       input: "Connection test", maxOutputTokens: 512, using: configuration)
            return [verified]
        }
        let base = try resolvedBaseURL()
        if provider == .openRouter {
            // The public catalog alone does not validate an OpenRouter key.
            let request = try authorizedRequest(to: base.appendingPathComponent("key", isDirectory: false))
            _ = try await send(request, using: configuration, generation: false)
        }
        let url = openRouterUserCatalog
            ? base.appendingPathComponent("models", isDirectory: true).appendingPathComponent("user", isDirectory: false)
            : base.appendingPathComponent("models", isDirectory: false)
        let response = try await send(authorizedRequest(to: url), using: configuration, generation: false)
        return try modelNames(from: response)
    }

    func generationBaseURL() throws -> URL {
        let url = try resolvedBaseURL()
        guard url.scheme == "https" || url.host.map(Self.isLoopback) == true else {
            throw AIConnectionError.insecureContent
        }
        return url
    }

    static func modelIdentifier(_ model: String, for provider: AIProvider) throws -> String {
        var id = model.trimmingCharacters(in: .whitespacesAndNewlines)
        if provider == .gemini, id.hasPrefix("models/") { id.removeFirst("models/".count) }
        guard !id.isEmpty, id.utf8.count <= 512,
              id.utf8.allSatisfy({ (33...126).contains($0) }) else { throw AIConnectionError.model }
        if provider == .gemini,
           id.range(of: #"^[A-Za-z0-9][A-Za-z0-9._-]*$"#, options: .regularExpression) == nil {
            throw AIConnectionError.model
        }
        return id
    }

    /// The model's answer. With `onPartial`, the answer streams in, and
    /// `onPartial` receives the text so far each time it grows.
    func generateText(model: String, instructions: String, input: String, maxOutputTokens: Int = 4096,
                      using configuration: URLSessionConfiguration = .ephemeral,
                      onPartial: (@Sendable (String) -> Void)? = nil) async throws -> String {
        let baseURL = try generationBaseURL()
        let model = try Self.modelIdentifier(model, for: provider)
        guard !input.isEmpty, input.utf8.count + instructions.utf8.count <= 256 * 1024,
              (1...16_384).contains(maxOutputTokens) else { throw AIConnectionError.inputSize }
        var url: URL
        var body: [String: Any]
        switch provider {
        case .openAI:
            url = baseURL.appendingPathComponent("responses", isDirectory: false)
            body = ["model": model, "instructions": instructions, "input": input,
                    "max_output_tokens": maxOutputTokens, "store": false]
        case .anthropic:
            url = baseURL.appendingPathComponent("messages", isDirectory: false)
            body = ["model": model, "system": instructions, "max_tokens": maxOutputTokens,
                    "messages": [["role": "user", "content": input]]]
        case .gemini:
            url = baseURL.appendingPathComponent("models", isDirectory: true)
                .appendingPathComponent("\(model):generateContent", isDirectory: false)
            body = ["systemInstruction": ["parts": [["text": instructions]]],
                    "contents": [["role": "user", "parts": [["text": input]]]],
                    "generationConfig": ["maxOutputTokens": maxOutputTokens]]
        case .openRouter, .deepSeek, .zhipu, .siliconFlow, .ollama, .lmStudio, .custom:
            url = baseURL.appendingPathComponent("chat/completions", isDirectory: false)
            body = ["model": model, "max_tokens": maxOutputTokens, "stream": false,
                    "messages": [["role": "system", "content": instructions], ["role": "user", "content": input]]]
        }
        if onPartial != nil {
            body["stream"] = true
            if provider == .gemini {
                var components = URLComponents(url: url.deletingLastPathComponent()
                    .appendingPathComponent("\(model):streamGenerateContent", isDirectory: false),
                                               resolvingAgainstBaseURL: false)
                let items = components?.queryItems ?? []
                components?.queryItems = items + [URLQueryItem(name: "alt", value: "sse")]
                guard let streaming = components?.url else { throw AIConnectionError.address }
                url = streaming
                body["stream"] = nil
            }
        }
        var request = try authorizedRequest(to: url, timeout: 60)
        request.httpMethod = "POST"
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.httpBody = try JSONSerialization.data(withJSONObject: body)
        if let onPartial {
            request.setValue("text/event-stream", forHTTPHeaderField: "Accept")
            return try await streamText(request, using: configuration, onPartial: onPartial)
        }
        let response = try await send(request, using: configuration, generation: true)
        return try generatedText(from: response)
    }

    /// Whether the provider's own API can search the web while it answers.
    static func searchesWeb(_ provider: AIProvider) -> Bool {
        provider == .openAI || provider == .anthropic || provider == .gemini
    }

    /// The model's answer after it searched the web, with the pages it drew on.
    /// The search runs at the provider, which may bill it apart from the tokens.
    func generateWebAnswer(model: String, instructions: String, input: String, maxOutputTokens: Int = 4096,
                           using configuration: URLSessionConfiguration = .ephemeral) async throws -> AIWebAnswer {
        guard Self.searchesWeb(provider) else { throw AIConnectionError.webSearch }
        let baseURL = try generationBaseURL()
        let model = try Self.modelIdentifier(model, for: provider)
        guard !input.isEmpty, input.utf8.count + instructions.utf8.count <= 256 * 1024,
              (1...16_384).contains(maxOutputTokens) else { throw AIConnectionError.inputSize }
        let url: URL
        let body: [String: Any]
        switch provider {
        case .openAI:
            url = baseURL.appendingPathComponent("responses", isDirectory: false)
            body = ["model": model, "instructions": instructions, "input": input,
                    "max_output_tokens": maxOutputTokens, "store": false, "tools": [["type": "web_search"]]]
        case .anthropic:
            url = baseURL.appendingPathComponent("messages", isDirectory: false)
            body = ["model": model, "system": instructions, "max_tokens": maxOutputTokens,
                    "messages": [["role": "user", "content": input]],
                    "tools": [["type": "web_search_20250305", "name": "web_search", "max_uses": 5]]]
        default:
            url = baseURL.appendingPathComponent("models", isDirectory: true)
                .appendingPathComponent("\(model):generateContent", isDirectory: false)
            body = ["systemInstruction": ["parts": [["text": instructions]]],
                    "contents": [["role": "user", "parts": [["text": input]]]],
                    "generationConfig": ["maxOutputTokens": maxOutputTokens],
                    "tools": [["google_search": [String: Any]()]]]
        }
        // Searching and reading pages takes far longer than writing an answer.
        var request = try authorizedRequest(to: url, timeout: 180)
        request.httpMethod = "POST"
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.httpBody = try JSONSerialization.data(withJSONObject: body)
        let response = try await send(request, using: configuration, generation: true, resourceTimeout: 300)
        return try webAnswer(from: response)
    }

    /// Reads the answer and its sources; the providers shape both differently.
    private func webAnswer(from data: Data) throws -> AIWebAnswer {
        guard let json = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            throw AIConnectionError.generationResponse
        }
        var text = ""
        var cited: [AIWebSource?] = []
        var found: [AIWebSource?] = []
        switch provider {
        case .openAI:
            guard json["status"] as? String == "completed" else { throw AIConnectionError.generationResponse }
            for item in json["output"] as? [[String: Any]] ?? [] where item["type"] as? String == "message" {
                for part in item["content"] as? [[String: Any]] ?? [] where part["type"] as? String == "output_text" {
                    text += part["text"] as? String ?? ""
                    for note in part["annotations"] as? [[String: Any]] ?? [] where note["type"] as? String == "url_citation" {
                        cited.append(AIWebSource(title: note["title"], url: note["url"]))
                    }
                }
            }
        case .anthropic:
            guard json["stop_reason"] as? String == "end_turn" else { throw AIConnectionError.generationResponse }
            for block in json["content"] as? [[String: Any]] ?? [] {
                switch block["type"] as? String {
                case "text":
                    text += block["text"] as? String ?? ""
                    for citation in block["citations"] as? [[String: Any]] ?? [] {
                        cited.append(AIWebSource(title: citation["title"], url: citation["url"]))
                    }
                case "web_search_tool_result":
                    for result in block["content"] as? [[String: Any]] ?? [] {
                        found.append(AIWebSource(title: result["title"], url: result["url"]))
                    }
                default: break
                }
            }
        default:
            guard let candidate = (json["candidates"] as? [[String: Any]])?.first,
                  candidate["finishReason"] as? String == "STOP" else { throw AIConnectionError.generationResponse }
            let content = candidate["content"] as? [String: Any]
            for part in content?["parts"] as? [[String: Any]] ?? [] where part["thought"] as? Bool != true {
                text += part["text"] as? String ?? ""
            }
            let grounding = candidate["groundingMetadata"] as? [String: Any]
            for chunk in grounding?["groundingChunks"] as? [[String: Any]] ?? [] {
                let web = chunk["web"] as? [String: Any]
                cited.append(AIWebSource(title: web?["title"], url: web?["uri"]))
            }
        }
        var seen = Set<URL>()
        let key = trimmedKey
        let sources = (cited + found).compactMap { $0 }.filter { source in
            (key.isEmpty || !source.url.absoluteString.contains(key)) && seen.insert(source.url).inserted
        }
        return AIWebAnswer(text: try checked(text), sources: Array(sources.prefix(8)))
    }

    private func streamText(_ request: URLRequest, using configuration: URLSessionConfiguration,
                            onPartial: @escaping @Sendable (String) -> Void) async throws -> String {
        try await withResponse(to: request, using: configuration, generation: true, streaming: true) { bytes, response in
            guard response.mimeType == "text/event-stream" else {
                // A server that doesn't stream sends the whole answer at once.
                let text = try generatedText(from: try await Self.read(bytes, response: response, generation: true))
                onPartial(text)
                return text
            }
            var events = ServerSentEvents()
            var decoder = AIStreamDecoder(provider: provider)
            var received = 0
            for try await byte in bytes {
                received += 1
                guard received <= 4 * 1024 * 1024 else { throw AIConnectionError.generationResponseSize }
                guard let payload = events.append(byte) else { continue }
                if try decoder.handle(payload) { onPartial(try checked(decoder.text, partial: true)) }
                if decoder.isComplete { break }
            }
            if !decoder.isComplete, let payload = events.finish(), try decoder.handle(payload) {
                onPartial(try checked(decoder.text, partial: true))
            }
            try Task.checkCancellation()
            return try checked(try decoder.finished())
        }
    }

    private func send(_ request: URLRequest, using configuration: URLSessionConfiguration, generation: Bool,
                      resourceTimeout: TimeInterval? = nil) async throws -> Data {
        try await withResponse(to: request, using: configuration, generation: generation, streaming: false,
                               resourceTimeout: resourceTimeout) { bytes, response in
            try await Self.read(bytes, response: response, generation: generation)
        }
    }

    private static func read(_ bytes: URLSession.AsyncBytes, response: URLResponse, generation: Bool) async throws -> Data {
        let limit = 2 * 1024 * 1024
        let sizeError: AIConnectionError = generation ? .generationResponseSize : .responseSize
        guard response.expectedContentLength <= Int64(limit) else { throw sizeError }
        var data = Data()
        for try await byte in bytes {
            guard data.count < limit else { throw sizeError }
            data.append(byte)
            if data.count.isMultiple(of: 16_384) { try Task.checkCancellation() }
        }
        try Task.checkCancellation()
        return data
    }

    /// Sends a request and reads its successful response, mapping failures
    /// to errors a reader can act on.
    private func withResponse<T>(to request: URLRequest, using configuration: URLSessionConfiguration, generation: Bool,
                                 streaming: Bool, resourceTimeout: TimeInterval? = nil,
                                 read: (URLSession.AsyncBytes, HTTPURLResponse) async throws -> T) async throws -> T {
        configuration.timeoutIntervalForRequest = request.timeoutInterval
        // A streamed answer arrives bit by bit, and a slow local model can take many
        // minutes, so a stall times it out; the long limit only ends a stream that never does.
        configuration.timeoutIntervalForResource = resourceTimeout ?? (streaming ? 3600 : generation ? 90 : 20)
        configuration.urlCache = nil
        configuration.urlCredentialStorage = nil
        configuration.httpCookieStorage = nil
        configuration.httpShouldSetCookies = false

        let session = URLSession(configuration: configuration, delegate: AIRequestDelegate(), delegateQueue: nil)
        defer { session.invalidateAndCancel() }

        do {
            let (bytes, response) = try await session.bytes(for: request)
            guard let http = response as? HTTPURLResponse else {
                throw generation ? AIConnectionError.generationResponse : AIConnectionError.response
            }
            switch http.statusCode {
            case 200..<300: break
            case 300..<400: throw AIConnectionError.redirect
            case 401, 403: throw openRouterUserCatalog ? AIConnectionError.openRouterAccountAuthentication : AIConnectionError.authentication
            case 402 where provider == .openRouter: throw AIConnectionError.openRouterCredits
            case 404: throw generation ? AIConnectionError.generationEndpoint : AIConnectionError.modelsEndpoint
            case 429: throw AIConnectionError.rateLimit
            default: throw AIConnectionError.status(http.statusCode)
            }
            return try await read(bytes, http)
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

    func validateCredential() throws {
        let key = trimmedKey
        guard !provider.requiresAPIKey || !key.isEmpty else { throw AIConnectionError.missingKey }
        guard key.utf8.count <= 4_096, key.utf8.allSatisfy({ (33...126).contains($0) }) else {
            throw AIConnectionError.invalidKey
        }
    }

    private func authorizedRequest(to url: URL, timeout: TimeInterval = Self.requestTimeout) throws -> URLRequest {
        try validateCredential()
        let key = trimmedKey
        var request = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: timeout)
        request.httpMethod = "GET"
        request.httpShouldHandleCookies = false
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        if provider == .anthropic {
            request.setValue("2026-10-21", forHTTPHeaderField: "anthropic-version")
        }
        if provider == .gemini, let quotaProject {
            guard quotaProject.range(of: #"^[a-z][a-z0-9-]{4,28}[a-z0-9]$"#, options: .regularExpression) != nil else {
                throw AIConnectionError.invalidKey
            }
            request.setValue("Bearer \(key)", forHTTPHeaderField: "Authorization")
            request.setValue(quotaProject, forHTTPHeaderField: "x-goog-user-project")
        } else if provider == .gemini {
            request.setValue(key, forHTTPHeaderField: "x-goog-api-key")
        } else if !key.isEmpty {
            request.setValue("Bearer \(key)", forHTTPHeaderField: "Authorization")
        }
        return request
    }

    private func generatedText(from data: Data) throws -> String {
        let decoder = JSONDecoder()
        let text: String
        switch provider {
        case .openAI:
            guard let response = try? decoder.decode(OpenAIResponse.self, from: data), response.status == "completed" else {
                throw AIConnectionError.generationResponse
            }
            text = response.output.filter { $0.type == "message" }
                .flatMap { $0.content ?? [] }.filter { $0.type == "output_text" }.compactMap(\.text).joined()
        case .anthropic:
            guard let response = try? decoder.decode(ClaudeResponse.self, from: data), response.stop_reason == "end_turn" else {
                throw AIConnectionError.generationResponse
            }
            text = response.content.filter { $0.type == "text" }.compactMap(\.text).joined()
        case .gemini:
            guard let result = try? decoder.decode(GeminiResponse.self, from: data),
                  let candidate = result.candidates.first, candidate.finishReason == "STOP" else {
                throw AIConnectionError.generationResponse
            }
            text = candidate.content.parts.filter { $0.thought != true }.compactMap(\.text).joined()
        case .openRouter, .deepSeek, .zhipu, .siliconFlow, .ollama, .lmStudio, .custom:
            guard let result = try? decoder.decode(ChatResponse.self, from: data), let choice = result.choices.first,
                  choice.finish_reason == "stop" else { throw AIConnectionError.generationResponse }
            text = choice.message.content
        }
        return try checked(text)
    }

    /// Refuses an empty answer, or one that repeats the key, as a server
    /// reflecting the request would.
    private func checked(_ text: String, partial: Bool = false) throws -> String {
        guard partial || !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
              trimmedKey.isEmpty || (trimmedKey.count < 8 ? text != trimmedKey : !text.contains(trimmedKey)) else {
            throw AIConnectionError.generationResponse
        }
        return text
    }

    private func modelNames(from data: Data) throws -> [String] {
        let decoder = JSONDecoder()
        let models: [String]
        if provider == .gemini {
            guard let listing = try? decoder.decode(GeminiModelList.self, from: data) else {
                throw AIConnectionError.response
            }
            // Only models that write text; the listing also holds embedding and media models.
            models = listing.models.filter {
                $0.supportedGenerationMethods?.contains("generateContent") ?? true
            }.map { model in
                model.name.hasPrefix("models/") ? String(model.name.dropFirst("models/".count)) : model.name
            }
        } else if openRouterUserCatalog {
            guard let listing = try? decoder.decode(OpenRouterModelList.self, from: data) else {
                throw AIConnectionError.response
            }
            models = listing.data.filter {
                $0.architecture?.input_modalities?.contains("text") == true &&
                    $0.architecture?.output_modalities?.contains("text") == true
            }.map(\.id)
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

    private struct OpenRouterModelList: Decodable {
        struct Model: Decodable {
            struct Architecture: Decodable {
                let input_modalities: [String]?
                let output_modalities: [String]?
            }
            let id: String
            let architecture: Architecture?
        }
        let data: [Model]
    }

    private struct GeminiModelList: Decodable {
        struct Model: Decodable {
            let name: String
            let supportedGenerationMethods: [String]?
        }
        let models: [Model]
    }

    private struct TextPart: Decodable {
        let type: String?
        let text: String?
        let thought: Bool?
    }

    private struct OpenAIResponse: Decodable {
        struct Item: Decodable {
            let type: String
            let content: [TextPart]?
        }
        let status: String
        let output: [Item]
    }

    private struct ClaudeResponse: Decodable {
        let stop_reason: String
        let content: [TextPart]
    }

    private struct GeminiResponse: Decodable {
        struct Candidate: Decodable {
            struct Content: Decodable { let parts: [TextPart] }
            let content: Content
            let finishReason: String
        }
        let candidates: [Candidate]
    }

    private struct ChatResponse: Decodable {
        struct Choice: Decodable {
            struct Message: Decodable { let content: String }
            let message: Message
            let finish_reason: String
        }
        let choices: [Choice]
    }
}

final class AIRequestDelegate: NSObject, URLSessionTaskDelegate {
    func urlSession(_ session: URLSession, task: URLSessionTask,
                    willPerformHTTPRedirection response: HTTPURLResponse, newRequest request: URLRequest,
                    completionHandler: @escaping @Sendable (URLRequest?) -> Void) {
        // Do not forward a key or manuscript content to a redirected destination.
        completionHandler(nil)
    }
}

/// A web page an answer drew on.
struct AIWebSource: Hashable, Sendable {
    let title: String
    let url: URL

    /// A source from a provider's reply: only web addresses, titled by their host when untitled.
    init?(title: Any?, url: Any?) {
        guard let address = url as? String, address.utf8.count <= 4_096, let url = URL(string: address),
              url.scheme == "https" || url.scheme == "http", let host = url.host, !host.isEmpty else { return nil }
        let title = (title as? String)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        self.title = String((title.isEmpty ? host : title).prefix(200))
        self.url = url
    }
}

/// An answer written after a web search, and the pages it used.
struct AIWebAnswer: Sendable {
    let text: String
    let sources: [AIWebSource]
}

enum AIConnectionError: LocalizedError {
    case address, insecureKey, missingKey, invalidKey
    case redirect, authentication, modelsEndpoint, rateLimit, status(Int)
    case openRouterAccountAuthentication, openRouterCredits
    case response, responseSize, timeout, transportSecurity, network
    case insecureContent, model, inputSize, generationEndpoint, generationResponse, generationResponseSize
    case webSearch

    var errorDescription: String? {
        switch self {
        case .address:
            words("Enter an HTTP or HTTPS base address without credentials, query, or fragment.",
                  "请输入 HTTP 或 HTTPS API 基础地址，地址中请勿包含凭据、查询参数或片段。")
        case .insecureKey:
            words("Use HTTPS to send an API key to a remote server.", "向远程服务器发送 API 密钥时，请使用 HTTPS。")
        case .insecureContent:
            words("Use HTTPS to send text to a remote service.", "向远程服务发送文本时，请使用 HTTPS。")
        case .model:
            words("Enter a valid text model ID in AI Settings.", "请在 AI 设置中输入有效的文本模型 ID。")
        case .inputSize:
            words("The AI request is too large. Select less text and try again.", "AI 请求过大。请减少选中的文本后重试。")
        case .generationEndpoint:
            words("The service couldn’t find this text model or generation endpoint. Check AI Settings.",
                  "服务找不到此文本模型或生成接口。请检查 AI 设置。")
        case .generationResponse:
            words("The service returned no complete text. Try again or choose a different text model.",
                  "服务未返回完整文本。请重试或选择其他文本模型。")
        case .webSearch:
            words("This AI provider can’t search the web from mdPress. Use OpenAI, Claude or Gemini to check against web sources.",
                  "此 AI 服务商无法在 mdPress 中联网搜索。如需对照网络来源查证，请使用 OpenAI、Claude 或 Gemini。")
        case .generationResponseSize:
            words("The AI response exceeded the size limit.", "AI 返回的内容超出了大小限制。")
        case .missingKey:
            words("Enter an API key for this provider.", "请输入此服务商的 API 密钥。")
        case .invalidKey:
            words("Check the API key for spaces or invalid characters.", "请检查 API 密钥中是否含有空格或无效字符。")
        case .redirect:
            words("The service redirected the request. Verify the API base address.", "服务重定向了请求，请核对 API 基础地址。")
        case .authentication:
            words("The service rejected the credentials. Check the API key and its permissions.", "服务拒绝了凭据，请核对 API 密钥及其权限。")
        case .openRouterAccountAuthentication:
            words("OpenRouter rejected the browser connection. Check your permissions or reconnect in AI Settings.",
                  "OpenRouter 拒绝了浏览器连接，请检查权限或在 AI 设置中重新连接。")
        case .openRouterCredits:
            words("OpenRouter couldn’t charge for this request. Check the account’s credits, key limit, and selected model.",
                  "OpenRouter 无法为此请求扣费，请检查账号余额、密钥消费上限和所选模型。")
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
