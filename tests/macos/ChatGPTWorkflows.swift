import Foundation
import Security

@main
struct ChatGPTWorkflows {
    static func main() async throws {
        try verifyAuthorization()
        try verifyIdentity()
        try await verifyLoopback()
        try await verifyAPI()
    }

    private static func verifyAuthorization() throws {
        let attempt = try DesktopOAuthAttempt()
        let other = try DesktopOAuthAttempt()
        precondition(attempt.state != other.state && attempt.state != attempt.nonce && attempt.nonce != attempt.verifier)
        precondition(attempt.verifier.count == 43 && attempt.challenge.count == 43)
        let redirect = URL(string: "http://127.0.0.1:14550/auth/callback")!
        let registration = ChatGPTAuthorization(
            attempt: attempt, hostID: "urn:uuid:fixture", issuedClientID: nil,
            email: nil, idTokenHint: nil, requestConsent: false
        )
        let authorization = try registration.url(redirect: redirect)
        let queries = URLComponents(url: authorization, resolvingAgainstBaseURL: false)?.queryItems
        precondition(authorization.host == "auth.openai.com")
        precondition(queries?.contains(.init(name: "client_id", value: "dynamic_agent_client")) == true)
        precondition(queries?.contains(.init(name: "agent_name_hint", value: "mdPress")) == true)
        precondition(queries?.contains(.init(name: "redirect_uri", value: redirect.absoluteString)) == true)
        precondition(queries?.contains(.init(name: "scope", value: ChatGPTPlanClient.scopes)) == true)
        precondition(queries?.contains(.init(name: "code_challenge", value: attempt.challenge)) == true)

        let wrongState = try registration.reply(from: URLComponents(string: "\(redirect)?state=wrong&code=code")!)
        precondition(wrongState == nil)
        let reply = try registration.reply(from: URLComponents(
            string: "\(redirect)?state=\(attempt.state)&code=mock-code&client_id=oaiapp_fixture"
        )!)
        precondition(reply?.clientID == "oaiapp_fixture" && reply?.code == "mock-code" && reply?.redirect == redirect)

        let returning = ChatGPTAuthorization(
            attempt: attempt, hostID: "urn:uuid:fixture", issuedClientID: "oaiapp_fixture",
            email: "reader+test@example.test", idTokenHint: "valid-id-hint", requestConsent: true
        )
        let reauthorization = try returning.url(redirect: redirect)
        precondition(reauthorization.absoluteString.contains("login_hint=reader%2Btest%40example.test"))
        precondition(reauthorization.absoluteString.contains("prompt=consent"))
        precondition(!reauthorization.absoluteString.contains("agent_name_hint"))
        let sameClient = try returning.reply(from: URLComponents(string: "\(redirect)?state=\(attempt.state)&code=code")!)
        precondition(sameClient?.clientID == "oaiapp_fixture")
        do {
            _ = try returning.reply(from: URLComponents(
                string: "\(redirect)?state=\(attempt.state)&code=code&client_id=oaiapp_other"
            )!)
            preconditionFailure("A callback must not replace a reauthorization client")
        } catch ChatGPTPlanIssue.callback {}
        do {
            _ = try registration.reply(from: URLComponents(
                string: "\(redirect)?state=\(attempt.state)&error=access_denied&code=unused"
            )!)
            preconditionFailure("Denial must prevent code exchange")
        } catch ChatGPTPlanIssue.denied {}
    }

    private static func verifyIdentity() throws {
        let attributes = [kSecAttrKeyType: kSecAttrKeyTypeRSA, kSecAttrKeySizeInBits: 2048] as CFDictionary
        let key = SecKeyCreateRandomKey(attributes, nil)!
        let publicKey = SecKeyCopyPublicKey(key)!
        let representation = SecKeyCopyExternalRepresentation(publicKey, nil)! as Data
        var cursor = 0
        func readLength() -> Int {
            let start = Int(representation[cursor])
            cursor += 1
            if start < 128 { return start }
            var length = 0
            for _ in 0..<(start & 0x7f) {
                length = length * 256 + Int(representation[cursor])
                cursor += 1
            }
            return length
        }
        func readInteger() -> Data {
            precondition(representation[cursor] == 0x02)
            cursor += 1
            let length = readLength()
            let bytes = representation[cursor..<(cursor + length)]
            cursor += length
            return Data(bytes.drop(while: { $0 == 0 }))
        }
        precondition(representation[cursor] == 0x30)
        cursor += 1
        _ = readLength()
        let n = base64(readInteger())
        let e = base64(readInteger())
        let jwks = try JSONSerialization.data(withJSONObject: [
            "keys": [["kty": "RSA", "alg": "RS256", "kid": "fixture", "n": n, "e": e]]
        ])
        let now = Date(timeIntervalSince1970: 1_900_000_000)
        let claims: [String: Any] = [
            "iss": "https://auth.openai.com", "aud": "oaiapp_fixture", "sub": "account-identity",
            "email": "reader@example.test", "nonce": "fresh-nonce", "exp": now.timeIntervalSince1970 + 3600
        ]
        let header = base64(Data(#"{"alg":"RS256","kid":"fixture"}"#.utf8))
        let payload = base64(try JSONSerialization.data(withJSONObject: claims))
        let encoded = "\(header).\(payload)"
        let signature = SecKeyCreateSignature(key, .rsaSignatureMessagePKCS1v15SHA256, Data(encoded.utf8) as CFData, nil)! as Data
        let token = "\(encoded).\(base64(signature))"
        let identity = try ChatGPTIdentity.verify(token, keys: jwks, clientID: "oaiapp_fixture", nonce: "fresh-nonce", now: now)
        precondition(identity.subject == "account-identity" && identity.email == "reader@example.test")

        for (received, audience, nonce, date) in [
            (token, "oaiapp_other", "fresh-nonce", now),
            (token, "oaiapp_fixture", "old-nonce", now),
            (token, "oaiapp_fixture", "fresh-nonce", now.addingTimeInterval(3601)),
            ("\(encoded).\(base64(Data(repeating: 1, count: signature.count)))", "oaiapp_fixture", "fresh-nonce", now)
        ] {
            do {
                _ = try ChatGPTIdentity.verify(received, keys: jwks, clientID: audience, nonce: nonce, now: date)
                preconditionFailure("An unverified identity must be rejected")
            } catch ChatGPTPlanIssue.identity {}
        }
    }

    private static func verifyLoopback() async throws {
        let collector = Task {
            try await DesktopOAuthLoopback.collect { redirect in
                precondition(redirect.host == "127.0.0.1" && redirect.path == "/auth/callback" && redirect.port != nil)
                Task {
                    do {
                        for state in ["wrong", "expected"] {
                            let url = URL(string: "\(redirect)?state=\(state)&code=mock")!
                            let (_, response) = try await URLSession.shared.data(from: url)
                            precondition((response as? HTTPURLResponse)?.statusCode == (state == "wrong" ? 404 : 200))
                        }
                    } catch {
                        preconditionFailure("Loopback callback did not respond")
                    }
                }
            } callback: { url in
                url.queryItems?.contains(.init(name: "state", value: "expected")) == true ? url.port : nil
            }
        }
        let timeout = Task {
            try await Task.sleep(for: .seconds(8))
            collector.cancel()
        }
        defer { timeout.cancel() }
        let port = try await collector.value
        precondition(port > 0 && port < 65_536)
    }

    private static func verifyAPI() async throws {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [ChatGPTStub.self]
        let client = ChatGPTPlanClient(configuration: configuration)
        let redirect = URL(string: "http://127.0.0.1:14550/auth/callback")!
        let original = try await client.exchange(code: "mock+code", clientID: "oaiapp_fixture",
                                                 redirect: redirect, verifier: "mock-verifier")
        precondition(original.refreshToken == "mock-refresh" && original.idToken == "mock-id")
        let renewed = try await client.refresh(token: original.refreshToken!, clientID: "oaiapp_fixture")
        precondition(renewed.refreshToken == "new-refresh" && renewed.accessToken == "new-access")
        try await client.revoke(token: renewed.refreshToken!, clientID: "oaiapp_fixture")
        let catalog = try await client.models(token: "mock-token")
        precondition(catalog.map(\.slug) == ["first", "second"] && catalog.first?.displayName == "First")
        let output = try await client.generate(token: "mock-token", model: "first", instructions: "Edit",
                                               input: "Example", maxOutputTokens: 200)
        precondition(output == "简明 text")
        for model in ["broken-stream", "usage-limit"] {
            do {
                _ = try await client.generate(token: "mock-token", model: model, instructions: "Edit",
                                              input: "Example", maxOutputTokens: 200)
                preconditionFailure("An incomplete or blocked response must fail")
            } catch ChatGPTPlanIssue.incomplete where model == "broken-stream" {
            } catch ChatGPTPlanIssue.http(let status, let code, _, _, let requestID) where model == "usage-limit" {
                precondition(status == 429 && code == "subscription_sharing_usage_limit_exceeded" && requestID == "fixture-request")
            }
        }
    }

    private static func base64(_ data: Data) -> String {
        data.base64EncodedString().replacingOccurrences(of: "+", with: "-")
            .replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
    }
}

private final class ChatGPTStub: URLProtocol {
    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        if request.url?.host == "auth.openai.com" {
            signIn()
            return
        }
        precondition(request.url?.host == "api.openai.com")
        precondition(request.value(forHTTPHeaderField: "Authorization") == "Bearer mock-token")
        switch request.url?.path {
        case "/v1/models":
            precondition(request.httpMethod == "GET")
            send(200, "application/json", """
                {"models":[{"slug":"first","display_name":"First","visibility":"list"},
                           {"slug":"hidden","display_name":"Hidden","visibility":"hide"},
                           {"slug":"second","display_name":"Second","visibility":"list"}]}
                """)
        case "/v1/responses":
            precondition(request.httpMethod == "POST")
            let parameters = try! JSONSerialization.jsonObject(with: body()) as! [String: Any]
            precondition(parameters["stream"] as? Bool == true && parameters["store"] as? Bool == false)
            precondition(parameters["max_output_tokens"] == nil)
            precondition(parameters["instructions"] as? String == "Edit")
            precondition((parameters["input"] as? [[String: String]])?.first == ["role": "user", "content": "Example"])
            switch parameters["model"] as? String {
            case "first":
                send(200, "text/event-stream", """
                    : keepalive\r
                    data: {"type":"response.output_text.delta","delta":"简明 "}\r
                    \r
                    data: {"type":"response.output_text.delta","delta":"text"}\r
                    \r
                    data: {"type":"response.completed"}\r
                    \r

                    """)
            case "broken-stream":
                send(200, "text/event-stream", "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\n")
            case "usage-limit":
                send(429, "application/json", #"{"error":{"code":"subscription_sharing_usage_limit_exceeded"}}"#)
            default:
                preconditionFailure("Unexpected model")
            }
        default:
            preconditionFailure("Unexpected request")
        }
    }

    override func stopLoading() {}

    private func signIn() {
        let encoded = String(decoding: body(), as: UTF8.self)
        let fields = URLComponents(string: "https://example.test/?" + encoded)?.queryItems ?? []
        let values = Dictionary(uniqueKeysWithValues: fields.map { ($0.name, $0.value ?? "") })
        precondition(request.value(forHTTPHeaderField: "Authorization") == nil)
        switch request.url?.path {
        case "/.well-known/openid-configuration":
            send(200, "application/json", """
                {"issuer":"https://auth.openai.com","jwks_uri":"https://auth.openai.com/.well-known/jwks.json",
                 "revocation_endpoint":"https://auth.openai.com/api/accounts/oauth/revoke"}
                """)
        case "/api/accounts/oauth/token":
            precondition(request.httpMethod == "POST" && values["client_id"] == "oaiapp_fixture")
            precondition(values["resource"] == "https://api.openai.com/v1" && values["scope"] == nil
                && values["client_secret"] == nil)
            if values["grant_type"] == "authorization_code" {
                precondition(values["redirect_uri"] == "http://127.0.0.1:14550/auth/callback")
                precondition(values["code"] == "mock+code" && values["code_verifier"] == "mock-verifier")
                send(200, "application/json", """
                    {"access_token":"mock-token","refresh_token":"mock-refresh","id_token":"mock-id",
                     "token_type":"Bearer","expires_in":3600,"scope":"openid resource.invoke chatgpt.tokens.use.direct"}
                    """)
            } else {
                precondition(values["grant_type"] == "refresh_token" && values["refresh_token"] == "mock-refresh")
                send(200, "application/json", """
                    {"access_token":"new-access","refresh_token":"new-refresh","token_type":"Bearer","expires_in":3600}
                    """)
            }
        case "/api/accounts/oauth/revoke":
            precondition(request.httpMethod == "POST" && values["client_id"] == "oaiapp_fixture")
            precondition(values["token"] == "new-refresh" && values["token_type_hint"] == "refresh_token")
            send(200, "application/json", "")
        default:
            preconditionFailure("Unexpected OAuth request")
        }
    }

    private func send(_ status: Int, _ contentType: String, _ body: String) {
        let response = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: "HTTP/1.1",
                                       headerFields: ["Content-Type": contentType, "x-request-id": "fixture-request"])!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Data(body.utf8))
        client?.urlProtocolDidFinishLoading(self)
    }

    private func body() -> Data {
        if let data = request.httpBody { return data }
        guard let stream = request.httpBodyStream else { return Data() }
        stream.open()
        defer { stream.close() }
        var data = Data()
        var buffer = [UInt8](repeating: 0, count: 4_096)
        while true {
            let read = stream.read(&buffer, maxLength: buffer.count)
            if read <= 0 { return data }
            data.append(contentsOf: buffer.prefix(read))
        }
    }
}
