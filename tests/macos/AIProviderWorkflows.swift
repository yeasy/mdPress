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
        try await verifyWebAnswers()
        try await verifyProviderPresets()
        try await verifyClaudeConsole()
        try verifyConfiguration()
        try verifyGeminiAuthorization()
        verifyProtectedSelection()
    }

    private static func verifyWebAnswers() async throws {
        let key = "test-key-mdpress"
        let expected: [AIProvider: [String]] = [
            .openAI: ["https://apa.example.test/switching", "https://study.example.test/2001"],
            .anthropic: ["https://apa.example.test/switching", "https://study.example.test/2001", "https://extra.example.test/"],
            .gemini: ["https://apa.example.test/switching"],
        ]
        for (provider, model) in [(AIProvider.openAI, "gpt-fixture"), (.anthropic, "claude-fixture"), (.gemini, "gemini-fixture")] {
            precondition(AIConnection.searchesWeb(provider))
            let answer = try await AIConnection(provider: provider, address: "", apiKey: key)
                .generateWebAnswer(model: model, instructions: "Check facts.", input: "Fixture claim 40%",
                                   maxOutputTokens: 256, using: fixtureSession())
            precondition(answer.text == "Partly supported: 40% is a maximum.")
            precondition(answer.sources.map(\.url.absoluteString) == expected[provider], "\(provider) sources")
            precondition(answer.sources.first?.title == "APA · Switching costs")
        }
        for provider in [AIProvider.openRouter, .deepSeek, .custom] {
            precondition(!AIConnection.searchesWeb(provider))
            do {
                _ = try await AIConnection(provider: provider, address: "https://models.example.test/gateway/", apiKey: key)
                    .generateWebAnswer(model: "fixture-model", instructions: "Check facts.", input: "Fixture",
                                       using: fixtureSession())
                preconditionFailure("A provider without web search was asked to search")
            } catch AIConnectionError.webSearch {}
        }
        precondition(AIWebSource(title: "", url: "https://untitled.example.test/page")?.title == "untitled.example.test")
        for address in ["javascript:alert(1)", "file:///etc/hosts", "https://", "not a url"] {
            precondition(AIWebSource(title: "Bad", url: address) == nil, address)
        }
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
        do {
            try automatic.validateStoredCredentials { _, _ in nil }
            preconditionFailure("Allowed passage selection without a required API key")
        } catch AIConnectionError.missingKey {}
        try automatic.validateStoredCredentials { _, _ in "test-key" }
        defaults.set(AIProvider.openRouter.rawValue, forKey: "aiProvider")
        let openRouter = try AIConfiguration.configured(defaults: defaults)
        precondition(openRouter.model == "openrouter/free")
        defaults.set(AIProvider.custom.rawValue, forKey: "aiProvider")
        defaults.set(" http://localhost:11434/v1/ ", forKey: "aiCustomBaseURL")
        defaults.set(" test-model:4b ", forKey: AIProvider.custom.modelPreference)
        let custom = try AIConfiguration.configured(defaults: defaults)
        try custom.validateStoredCredentials { _, _ in nil }
        precondition(custom.provider == .custom && custom.model == "test-model:4b" &&
                     custom.baseURL.absoluteString == "http://localhost:11434/v1")
    }

    private static func verifyProviderPresets() async throws {
        let presets: [(AIProvider, String)] = [
            (.openRouter, "https://openrouter.ai/api/v1"), (.deepSeek, "https://api.deepseek.com"),
            (.zhipu, "https://open.bigmodel.cn/api/paas/v4"), (.siliconFlow, "https://api.siliconflow.cn/v1"),
            (.ollama, "http://localhost:11434/v1"), (.lmStudio, "http://localhost:1234/v1"),
        ]
        for (provider, address) in presets {
            let key = provider.requiresAPIKey ? "test-key-mdpress" : ""
            let connection = AIConnection(provider: provider, address: "https://untrusted.example", apiKey: key)
            let baseURL = try connection.generationBaseURL()
            precondition(baseURL.absoluteString == address)
            let models = try await connection.test(using: fixtureSession(), model: "fixture-model")
            precondition(models == ["fixture-model"])
            let text = try await connection.generateText(model: "fixture-model", instructions: "Keep numbers and purpose.",
                                                         input: "Fixture selection 42", maxOutputTokens: 256,
                                                         using: fixtureSession())
            precondition(text == "Revised selection 42")
        }
        let google = AIConnection(provider: .gemini, address: "", apiKey: "test-google-token", quotaProject: "fixture-project")
        let models = try await google.test(using: fixtureSession())
        precondition(models == ["gemini-fixture"])
        let text = try await google.generateText(model: "gemini-fixture", instructions: "Keep numbers and purpose.",
                                                 input: "Fixture selection 42", maxOutputTokens: 256, using: fixtureSession())
        precondition(text == "Revised selection 42")
    }

    private static func verifyGeminiAuthorization() throws {
        let fixture = #"{"installed":{"client_id":"fixture.apps.googleusercontent.com","client_secret":"fixture-secret","project_id":"fixture-project","token_uri":"https://untrusted.example"}}"#
        let client = try GeminiAccount.Client(data: Data(fixture.utf8))
        let attempt = try DesktopOAuthAttempt()
        let redirect = URL(string: "http://127.0.0.1:8080/")!
        let authorization = GeminiAccount.authorizationURL(client: client, attempt: attempt, redirect: redirect)
        let query = URLComponents(url: authorization, resolvingAgainstBaseURL: false)!.queryItems!
        precondition(authorization.host == "accounts.google.com" && !authorization.absoluteString.contains(client.secret))
        precondition(query.contains(URLQueryItem(name: "code_challenge", value: attempt.challenge)))
        var reply = URLComponents(url: redirect, resolvingAgainstBaseURL: false)!
        reply.queryItems = [URLQueryItem(name: "state", value: "wrong"), URLQueryItem(name: "code", value: "fixture-code")]
        let ignored = try GeminiAccount.callback(reply, state: attempt.state)
        precondition(ignored == nil)
        reply.queryItems?[0].value = attempt.state
        let accepted = try GeminiAccount.callback(reply, state: attempt.state)
        precondition(accepted?.code == "fixture-code" && accepted?.redirect == redirect)
    }

    private static func verifyClaudeConsole() async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: root) }
        let executable = root.appendingPathComponent("ant")
        let fixture = """
        #!/bin/sh
        set -eu
        test "$1 $2 $3" = '--profile mdpress auth'
        test -d "$ANTHROPIC_CONFIG_DIR"
        test -z "${ANTHROPIC_API_KEY-}${ANTHROPIC_AUTH_TOKEN-}"
        case "$4" in
          login) touch "$ANTHROPIC_CONFIG_DIR/connected" ;;
          print-credentials)
            test "$5" = --access-token
            test -f "$ANTHROPIC_CONFIG_DIR/connected"
            printf 'test-key-mdpress\\n' ;;
          logout) test -f "$ANTHROPIC_CONFIG_DIR/connected" ;;
          *) exit 1 ;;
        esac
        """
        try fixture.write(to: executable, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        let account = ClaudeAccount.Session(id: UUID(), executable: executable)
        try await account.connect()
        do {
            let connection = try await account.connection()
            let models = try await connection.test(using: fixtureSession())
            precondition(models == ["claude-fixture"])
        } catch {
            await account.disconnect()
            throw error
        }
        await account.disconnect()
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
            precondition(url.path == "/v1beta/models")
            checkGoogleCredentials(bearer: bearer, key: key)
            reply(#"{"models":[{"name":"models/gemini-fixture"},{"name":"models/embedding-fixture","supportedGenerationMethods":["embedContent"]}]}"#)
        case "openrouter.ai", "api.deepseek.com", "api.siliconflow.cn", "localhost":
            let path = presetPath(url)
            precondition(bearer == (url.host == "localhost" ? nil : "Bearer \(key)"))
            if url.path == "/api/v1/key" && url.host == "openrouter.ai" { reply(#"{"data":{}}"#); return }
            precondition(url.path == path + "/models")
            reply(#"{"data":[{"id":"fixture-model"}]}"#)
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
        if let tools = body["tools"] as? [[String: Any]] {
            searchWeb(tools: tools, body: body, bearer: bearer, key: key)
            return
        }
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
            precondition(url.path == "/v1beta/models/gemini-fixture:generateContent")
            checkGoogleCredentials(bearer: bearer, key: key)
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
        case "openrouter.ai", "api.deepseek.com", "open.bigmodel.cn", "api.siliconflow.cn", "localhost":
            precondition(url.path == presetPath(url) + "/chat/completions")
            precondition(bearer == (url.host == "localhost" ? nil : "Bearer \(key)"))
            precondition(body["model"] as? String == "fixture-model")
            let messages = body["messages"] as? [[String: String]]
            if body["max_tokens"] as? Int == 512 {
                precondition(url.host == "open.bigmodel.cn" && messages?.last?["content"] == "Connection test")
            } else {
                precondition(body["max_tokens"] as? Int == 256 && messages?.last?["content"] == expected)
            }
            reply(#"{"choices":[{"finish_reason":"stop","message":{"content":"Revised selection 42"}}]}"#)
        case "truncated.example.test":
            reply(#"{"choices":[{"finish_reason":"length","message":{"content":"A partial reply"}}]}"#)
        default:
            preconditionFailure("Unexpected generation host")
        }
    }

    /// Replies as each provider does after a web search: the same answer, with
    /// sources in the provider's own shape, a duplicate, a non-web address and one carrying the key.
    private func searchWeb(tools: [[String: Any]], body: [String: Any], bearer: String?, key: String) {
        let url = request.url!
        let leaked = "https://leak.example.test/?k=\(key)"
        switch url.host {
        case "api.openai.com":
            precondition(url.path == "/v1/responses" && bearer == "Bearer \(key)")
            precondition(tools.first?["type"] as? String == "web_search" && body["input"] as? String == "Fixture claim 40%")
            reply(#"{"status":"completed","output":[{"type":"web_search_call","status":"completed"},{"type":"message","content":[{"type":"output_text","text":"Partly supported: 40% is a maximum.","annotations":[{"type":"url_citation","url":"https://apa.example.test/switching","title":"APA · Switching costs"},{"type":"url_citation","url":"https://apa.example.test/switching","title":"Again"},{"type":"url_citation","url":"ftp://files.example.test/x","title":"FTP"},{"type":"url_citation","url":"https://study.example.test/2001","title":"Rubinstein 2001"},{"type":"url_citation","url":"\#(leaked)","title":"Leak"}]}]}]}"#)
        case "api.anthropic.com":
            precondition(url.path == "/v1/messages" && bearer == "Bearer \(key)")
            precondition(tools.first?["type"] as? String == "web_search_20250305" && tools.first?["name"] as? String == "web_search")
            reply(#"{"stop_reason":"end_turn","content":[{"type":"server_tool_use","id":"s1","name":"web_search","input":{"query":"task switching 40%"}},{"type":"web_search_tool_result","tool_use_id":"s1","content":[{"type":"web_search_result","url":"https://extra.example.test/","title":"Extra"},{"type":"web_search_result","url":"https://apa.example.test/switching","title":"APA · Switching costs"}]},{"type":"text","text":"Partly supported: "},{"type":"text","text":"40% is a maximum.","citations":[{"type":"web_search_result_location","url":"https://apa.example.test/switching","title":"APA · Switching costs","cited_text":"up to 40%"},{"type":"web_search_result_location","url":"https://study.example.test/2001","title":"Rubinstein 2001","cited_text":"complex tasks"},{"type":"web_search_result_location","url":"\#(leaked)","title":"Leak"}]}]}"#)
        case "generativelanguage.googleapis.com":
            precondition(url.path == "/v1beta/models/gemini-fixture:generateContent")
            checkGoogleCredentials(bearer: bearer, key: key)
            precondition(tools.first?["google_search"] is [String: Any])
            reply(#"{"candidates":[{"finishReason":"STOP","content":{"parts":[{"thought":true,"text":"unused"},{"text":"Partly supported: 40% is a maximum."}]},"groundingMetadata":{"webSearchQueries":["task switching 40%"],"groundingChunks":[{"web":{"uri":"https://apa.example.test/switching","title":"APA · Switching costs"}},{"web":{"uri":"https://apa.example.test/switching","title":"Again"}},{"retrievedContext":{"uri":"gs://bucket/file"}}]}}]}"#)
        default:
            preconditionFailure("Unexpected web search host")
        }
    }

    private func checkGoogleCredentials(bearer: String?, key: String) {
        if let bearer {
            precondition(bearer == "Bearer test-google-token")
            precondition(request.value(forHTTPHeaderField: "x-goog-user-project") == "fixture-project")
            precondition(request.value(forHTTPHeaderField: "x-goog-api-key") == nil)
        } else {
            precondition(request.value(forHTTPHeaderField: "x-goog-api-key") == key)
            precondition(request.value(forHTTPHeaderField: "x-goog-user-project") == nil)
        }
    }

    private func presetPath(_ url: URL) -> String {
        switch url.host {
        case "openrouter.ai": "/api/v1"
        case "api.deepseek.com": ""
        case "open.bigmodel.cn": "/api/paas/v4"
        default: "/v1"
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
