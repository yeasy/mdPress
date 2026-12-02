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

    private func reply(_ body: String, status: Int = 200) {
        let response = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: "HTTP/1.1",
                                       headerFields: ["Content-Type": "application/json"])!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Data(body.utf8))
        client?.urlProtocolDidFinishLoading(self)
    }
}
