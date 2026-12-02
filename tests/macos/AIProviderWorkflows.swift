import Foundation

@main
struct AIProviderWorkflows {
    static func main() async throws {
        let key = "test-key-mdpress"
        let custom = AIConnection(provider: .custom, address: " HTTPS://Models.Example.test:443/gateway/ ", apiKey: key)
        let baseURL = try custom.resolvedBaseURL()
        precondition(baseURL.absoluteString == "https://models.example.test/gateway")

        for address in ["http://localhost:11434", "http://127.0.0.2:11434/", "http://[::1]:11434/"] {
            let url = try AIConnection(provider: .custom, address: address, apiKey: key).resolvedBaseURL()
            precondition(url.path == "/v1")
        }
        for address in ["ftp://example.test", "https://user:pass@example.test", "https://example.test/?",
                        "https://example.test/#", "https://example.test:0/v1", "https://example%20.test",
                        "http://example.test", "http://localhost.example.test", "http://127.0.0.256"] {
            do {
                _ = try AIConnection(provider: .custom, address: address, apiKey: key).resolvedBaseURL()
                preconditionFailure("Accepted an invalid or insecure address")
            } catch {}
        }
        let unauthenticated = AIConnection(provider: .custom, address: "http://public.example.test", apiKey: "")
        let unauthenticatedBase = try unauthenticated.resolvedBaseURL()
        precondition(unauthenticatedBase.absoluteString == "http://public.example.test/v1")

        for (provider, expected) in [(AIProvider.openAI, ["gpt-fixture"]),
                                     (.anthropic, ["claude-fixture"]), (.gemini, ["gemini-fixture"])] {
            let result = try await AIConnection(provider: provider, address: "https://wrong.example.test/", apiKey: " \(key)\n")
                .test(using: fixtureSession())
            precondition(result == expected)
        }
        let customModels = try await custom.test(using: fixtureSession())
        precondition(customModels == ["gateway-fixture"])
        let publicModels = try await unauthenticated.test(using: fixtureSession())
        precondition(publicModels.isEmpty)

        do {
            _ = try await AIConnection(provider: .openAI, address: "", apiKey: " ").test(using: fixtureSession())
            preconditionFailure("Built-in provider accepted empty key")
        } catch {
            precondition(error.localizedDescription == words("Enter an API key for this provider.", "请输入此服务商的 API 密钥。"))
        }
        do {
            _ = try await AIConnection(provider: .custom, address: "https://invalid.example.test", apiKey: "bad\nkey")
                .test(using: fixtureSession())
            preconditionFailure("Accepted an invalid header")
        } catch {
            precondition(error.localizedDescription == words("Check the API key for spaces or invalid characters.",
                                                            "请检查 API 密钥中是否含有空格或无效字符。"))
        }
        do {
            _ = try await AIConnection(provider: .custom, address: "https://rejected.example.test", apiKey: key)
                .test(using: fixtureSession())
            preconditionFailure("Service rejection was reported as success")
        } catch {
            precondition(error.localizedDescription == words("The service rejected the credentials. Check the API key and its permissions.",
                                                            "服务拒绝了凭据，请核对 API 密钥及其权限。"))
            precondition(!error.localizedDescription.contains(key))
        }
        do {
            _ = try await AIConnection(provider: .custom, address: "https://oversized.example.test", apiKey: "")
                .test(using: fixtureSession())
            preconditionFailure("Unbounded response was accepted")
        } catch {
            precondition(error.localizedDescription == words("The model list exceeded the connection test’s size limit.",
                                                            "服务返回的模型列表超出了连接测试的大小限制。"))
        }
        do {
            _ = try await AIConnection(provider: .custom, address: "https://redirect.example.test", apiKey: key)
                .test(using: fixtureSession())
            preconditionFailure("Redirect was accepted")
        } catch {
            precondition(error.localizedDescription == words("The service redirected the request. Verify the API base address.",
                                                            "服务重定向了请求，请核对 API 基础地址。"))
        }

        try await verifyGeneration()
        try verifyConfiguration()
        verifyProtectedSelection()
    }

    private static func verifyGeneration() async throws {
        let key = "test-key-mdpress"
        for (provider, model) in [(AIProvider.openAI, "gpt-fixture"), (.anthropic, "claude-fixture"),
                                  (.gemini, "models/gemini-fixture"), (.custom, "custom:latest")] {
            let connection = AIConnection(provider: provider, address: "https://models.example.test/gateway/", apiKey: key)
            let text = try await connection.generateText(model: model, instructions: "Keep numbers and purpose.",
                                                         input: "Fixture selection 42", maxOutputTokens: 256,
                                                         using: fixtureSession())
            precondition(text == "Revised selection 42")
        }
        let truncated = AIConnection(provider: .custom, address: "https://truncated.example.test", apiKey: key)
        do {
            _ = try await truncated.generateText(model: "custom:latest", instructions: "Edit", input: "Fixture",
                                                 using: fixtureSession())
            preconditionFailure("Truncated text was accepted as a complete revision")
        } catch AIConnectionError.generationResponse {}
        let remoteHTTP = AIConnection(provider: .custom, address: "http://public.example.test", apiKey: "")
        do {
            _ = try await remoteHTTP.generateText(model: "custom:latest", instructions: "Edit", input: "Fixture",
                                                  using: fixtureSession())
            preconditionFailure("Manuscript text was allowed over non-loopback HTTP")
        } catch AIConnectionError.insecureContent {}
        do {
            _ = try await AIConnection(provider: .gemini, address: "", apiKey: key)
                .generateText(model: "../../other", instructions: "Edit", input: "Fixture", using: fixtureSession())
            preconditionFailure("An invalid Gemini model became part of the URL")
        } catch AIConnectionError.model {}
    }

    private static func verifyConfiguration() throws {
        let suite = "mdpress-ai-fixtures-\(UUID())"
        let defaults = UserDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        let automatic = try AIConfiguration.configured(defaults: defaults)
        precondition(automatic.provider == .openAI && automatic.model == AIProvider.openAI.defaultModel)
        defaults.set(AIProvider.custom.rawValue, forKey: "aiProvider")
        defaults.set(" http://localhost:11434/v1/ ", forKey: "aiCustomBaseURL")
        defaults.set(" test-model:4b ", forKey: AIProvider.custom.modelPreference)
        let custom = try AIConfiguration.configured(defaults: defaults)
        precondition(custom.provider == .custom && custom.model == "test-model:4b" &&
                     custom.baseURL.absoluteString == "http://localhost:11434/v1")
    }

    private static func verifyProtectedSelection() {
        let fragment = "\n  ## 视图\n- Before **editing** [doc](./guide.md), run \u{0060}script --level 2\u{0060} for 3.5 seconds.  \n"
        let source = "🙂 Head" + fragment + "Tail"
        let range = (source as NSString).range(of: fragment)
        let selection = MarkdownPolishSelection(document: source, range: range)!
        let proposal = selection.proposal(from: "## 视图\n- Before **editing** [doc](./guide.md), run \u{0060}script --level 2\u{0060} and wait 3.5 seconds.")
        precondition(selection.matches(source) && selection.isWithinLimit)
        precondition(!selection.matches(source + " Stale edit"))
        precondition(proposal.hasPrefix("\n  ## 视图") && proposal.hasSuffix("  \n"))
        precondition(selection.preservesProtectedText(proposal))
        precondition(!selection.preservesProtectedText(proposal.replacingOccurrences(of: "3.5", with: "4.5")))
        precondition(!selection.preservesProtectedText(proposal.replacingOccurrences(of: "guide.md", with: "wrong.md")))
        precondition(!selection.preservesProtectedText(proposal.replacingOccurrences(of: "--level", with: "--size")))
        precondition(!selection.preservesProtectedText(proposal.replacingOccurrences(of: "**editing**", with: "editing")))
        precondition(MarkdownPolishSelection(document: source, range: NSRange(location: 1, length: 1)) == nil)
    }

    private static func fixtureSession() -> URLSessionConfiguration {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [ModelFixture.self]
        return configuration
    }
}

private final class ModelFixture: URLProtocol {
    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func stopLoading() {}

    override func startLoading() {
        let key = "test-key-mdpress"
        let url = request.url!
        if request.httpMethod == "POST" {
            generate()
            return
        }
        precondition(request.httpMethod == "GET" && request.httpBody == nil && request.httpBodyStream == nil)
        precondition(url.query == nil && url.user == nil && url.password == nil)
        let bearer = request.value(forHTTPHeaderField: "Authorization")
        switch url.host {
        case "api.openai.com":
            precondition(url.path == "/v1/models" && bearer == "Bearer \(key)")
            reply(#"{"data":[{"id":"gpt-fixture"},{"id":"gpt-fixture"}]}"#)
        case "api.anthropic.com":
            precondition(url.path == "/v1/models" && bearer == "Bearer \(key)")
            precondition(request.value(forHTTPHeaderField: "anthropic-version") == "2026-10-21")
            reply(#"{"data":[{"id":"claude-fixture"}]}"#)
        case "generativelanguage.googleapis.com":
            precondition(url.path == "/v1beta/models" && bearer == nil)
            precondition(request.value(forHTTPHeaderField: "x-goog-api-key") == key)
            reply(#"{"models":[{"name":"models/gemini-fixture"}]}"#)
        case "models.example.test":
            precondition(url.path == "/gateway/models" && bearer == "Bearer \(key)")
            reply(#"{"data":[{"id":"gateway-fixture"},{"id":"echo-test-key-mdpress"}]}"#)
        case "public.example.test":
            precondition(url.path == "/v1/models" && bearer == nil)
            reply(#"{"data":[]}"#)
        case "rejected.example.test":
            reply("{\"error\":\"\(key)\"}", status: 401)
        case "oversized.example.test":
            client?.urlProtocol(self, didReceive: HTTPURLResponse(url: url, statusCode: 200, httpVersion: nil,
                                                                 headerFields: ["Content-Length": "2097153"])!,
                                cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: Data(repeating: 32, count: 2 * 1024 * 1024 + 1))
            client?.urlProtocolDidFinishLoading(self)
        case "redirect.example.test":
            let destination = "https://unexpected.example.test/v1/models"
            let redirect = HTTPURLResponse(url: url, statusCode: 302, httpVersion: "HTTP/1.1",
                                           headerFields: ["Location": destination])!
            client?.urlProtocol(self, wasRedirectedTo: URLRequest(url: URL(string: destination)!), redirectResponse: redirect)
            client?.urlProtocol(self, didReceive: redirect, cacheStoragePolicy: .notAllowed)
            client?.urlProtocolDidFinishLoading(self)
        default:
            preconditionFailure("Unexpected outbound destination")
        }
    }

    private func generate() {
        let url = request.url!
        let key = "test-key-mdpress"
        let bearer = request.value(forHTTPHeaderField: "Authorization")
        precondition(url.query == nil && url.user == nil && url.password == nil)
        precondition(request.value(forHTTPHeaderField: "Content-Type") == "application/json")
        let body = try! JSONSerialization.jsonObject(with: requestBody()) as! [String: Any]
        let expected = "Fixture selection 42"
        switch url.host {
        case "api.openai.com":
            precondition(url.path == "/v1/responses" && bearer == "Bearer \(key)")
            precondition(body["model"] as? String == "gpt-fixture" && body["input"] as? String == expected &&
                         body["instructions"] as? String == "Keep numbers and purpose." && body["store"] as? Bool == false &&
                         body["max_output_tokens"] as? Int == 256)
            reply(#"{"status":"completed","output":[{"type":"reasoning"},{"type":"message","content":[{"type":"output_text","text":"Revised selection 42"}]}]}"#)
        case "api.anthropic.com":
            precondition(url.path == "/v1/messages" && bearer == "Bearer \(key)")
            precondition(request.value(forHTTPHeaderField: "anthropic-version") == "2026-10-21")
            let messages = body["messages"] as? [[String: String]]
            precondition(body["model"] as? String == "claude-fixture" && body["max_tokens"] as? Int == 256 &&
                         messages == [["role": "user", "content": expected]])
            reply(#"{"stop_reason":"end_turn","content":[{"type":"thinking","thinking":"unused"},{"type":"text","text":"Revised selection 42"}]}"#)
        case "generativelanguage.googleapis.com":
            precondition(url.path == "/v1beta/models/gemini-fixture:generateContent" && bearer == nil)
            precondition(request.value(forHTTPHeaderField: "x-goog-api-key") == key)
            let contents = body["contents"] as? [[String: Any]]
            let parts = contents?.first?["parts"] as? [[String: String]]
            precondition(parts?.first?["text"] == expected)
            reply(#"{"candidates":[{"finishReason":"STOP","content":{"parts":[{"thought":true,"text":"unused"},{"text":"Revised selection 42"}]}}]}"#)
        case "models.example.test":
            precondition(url.path == "/gateway/chat/completions" && bearer == "Bearer \(key)")
            let messages = body["messages"] as? [[String: String]]
            precondition(body["model"] as? String == "custom:latest" && body["max_tokens"] as? Int == 256 &&
                         messages?.last == ["role": "user", "content": expected])
            reply(#"{"choices":[{"finish_reason":"stop","message":{"content":"Revised selection 42"}}]}"#)
        case "truncated.example.test":
            reply(#"{"choices":[{"finish_reason":"length","message":{"content":"A partial reply"}}]}"#)
        default:
            preconditionFailure("Unexpected generation host")
        }
    }

    private func requestBody() -> Data {
        if let data = request.httpBody { return data }
        let stream = request.httpBodyStream!
        var data = Data()
        var bytes = [UInt8](repeating: 0, count: 4096)
        stream.open()
        defer { stream.close() }
        while true {
            let count = stream.read(&bytes, maxLength: bytes.count)
            precondition(count >= 0)
            if count == 0 { return data }
            data.append(contentsOf: bytes.prefix(count))
        }
    }

    private func reply(_ body: String, status: Int = 200) {
        let response = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: "HTTP/1.1",
                                       headerFields: ["Content-Type": "application/json"])!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Data(body.utf8))
        client?.urlProtocolDidFinishLoading(self)
    }
}
