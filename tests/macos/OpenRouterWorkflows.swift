import CryptoKit
import Foundation

@main
struct OpenRouterWorkflows {
    static func main() async throws {
        let storage = MemoryAccount()
        let account = OpenRouterAccount(store: storage.store)
        let suite = "mdpress-openrouter-workflows-\(UUID())"
        let defaults = UserDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        defaults.set(AIProvider.openRouter.rawValue, forKey: "aiProvider")
        defaults.set("https://unused.example.test/v1", forKey: "aiCustomBaseURL")
        defaults.set(Fixture.manualModel, forKey: AIProvider.openRouter.modelPreference)

        try await verifyManualKey(defaults: defaults, account: account)
        try verifyCallbackShape()
        try await verifyCanceledAuthorization(account: account, storage: storage)
        let session = try await verifyBrowserAuthorization(account: account, storage: storage)
        try await verifyBrowserGeneration(defaults: defaults, account: account, session: session)
        try await verifyDisconnect(defaults: defaults, account: account, session: session, storage: storage)
        let persisted = String(describing: defaults.persistentDomain(forName: suite))
        precondition(!persisted.contains(Fixture.manualKey) && !persisted.contains(Fixture.browserKey))
        precondition(!persisted.contains(Fixture.code))
    }

    private static func verifyManualKey(defaults: UserDefaults, account: OpenRouterAccount) async throws {
        let settings = try AIConfiguration.configured(defaults: defaults, openRouterAccount: account)
        precondition(settings.provider == .openRouter && settings.openRouterAccountID == nil && settings.baseURL == Fixture.baseURL
                     && settings.model == Fixture.manualModel)
        let output = try await settings.generateText(instructions: "Check", input: "manual mode", using: fixtureSession(),
                                                     readAPIKey: { provider, address in
            precondition(provider == .openRouter && address == Fixture.baseURL)
            return Fixture.manualKey
        })
        precondition(output == "manual generation")
        let good = AIConnection(provider: .openRouter, address: "https://ignored.example.test", apiKey: Fixture.manualKey)
        let models = try await good.test(using: fixtureSession(), model: Fixture.manualModel)
        precondition(models.contains(Fixture.manualModel))

        let invalid = AIConnection(provider: .openRouter, address: "", apiKey: Fixture.rejectedKey)
        do {
            _ = try await invalid.test(using: fixtureSession(), model: Fixture.manualModel)
            preconditionFailure("The public model list accepted a rejected credential")
        } catch AIConnectionError.authentication {}
    }

    private static func verifyCanceledAuthorization(account: OpenRouterAccount, storage: MemoryAccount) async throws {
        let blocked = await beforeTimeout {
            try await account.signIn(using: fixtureSession()) { url in
                let callback = BrowserRequest(url)
                Task {
                    await callback.visit(with: [URLQueryItem(name: "error", value: "access_denied"),
                                                URLQueryItem(name: "error_description", value: Fixture.reflectedSecret)],
                                         state: nil, expecting: 200)
                }
            }
        }
        do {
            _ = try blocked.get()
            preconditionFailure("The denied authorization was accepted")
        } catch OpenRouterAccount.Issue.denied {}
        precondition(!OpenRouterAccount.Issue.denied.localizedDescription.contains(Fixture.reflectedSecret))
        precondition(storage.data == nil)
        precondition(Fixture.requests.snapshot.contains(.exchange) == false)

        let (opened, browser) = AsyncStream<URL>.makeStream()
        let signIn = Task {
            defer { browser.finish() }
            return try await account.signIn(using: fixtureSession()) { browser.yield($0) }
        }
        let deadline = Task {
            try await Task.sleep(for: .seconds(8))
            signIn.cancel()
        }
        defer { deadline.cancel() }
        var iterator = opened.makeAsyncIterator()
        guard await iterator.next() != nil else { throw CheckError.browserDidNotOpen }
        signIn.cancel()
        do {
            _ = try await signIn.value
            preconditionFailure("Canceling sign-in persisted a credential")
        } catch is CancellationError {}
        precondition(storage.data == nil && Fixture.requests.snapshot.contains(.exchange) == false)
    }

    private static func verifyCallbackShape() throws {
        let attempt = try DesktopOAuthAttempt()
        let authorization = OpenRouterAuthorization(attempt: attempt)
        var callback = URLComponents(string: "http://127.0.0.1:1234\(authorization.callbackPath)")!
        callback.queryItems = [URLQueryItem(name: "state", value: attempt.state),
                               URLQueryItem(name: "code", value: "first"), URLQueryItem(name: "code", value: "second")]
        let malformed = try authorization.code(from: callback)
        precondition(malformed == nil)
        callback.queryItems = [URLQueryItem(name: "error", value: "access_denied")]
        do {
            _ = try authorization.code(from: callback)
            preconditionFailure("A denial on the private callback path was ignored")
        } catch OpenRouterAccount.Issue.denied {}
        callback.path = "/auth/openrouter/unrelated"
        let unbound = try authorization.code(from: callback)
        precondition(unbound == nil)
    }

    private static func verifyBrowserAuthorization(account: OpenRouterAccount,
                                                   storage: MemoryAccount) async throws -> OpenRouterAccount.Session {
        let result = try await beforeTimeout {
            try await account.signIn(using: fixtureSession()) { url in
                let callback = BrowserRequest(url)
                Fixture.requests.expectChallenge(callback.challenge)
                Task {
                    await callback.visit(with: [URLQueryItem(name: "code", value: "wrong-state")],
                                         state: "wrong-state", expecting: 404)
                    await callback.visit(with: [URLQueryItem(name: "code", value: "duplicate-code"),
                                                URLQueryItem(name: "code", value: "other-code")],
                                         state: callback.state, expecting: 404)
                    await callback.visit(with: [URLQueryItem(name: "code", value: Fixture.code)],
                                         state: callback.state, expecting: 200)
                }
            }
        }.get()
        precondition(Fixture.requests.snapshot.filter { $0 == .exchange }.count == 1)
        let restarted = OpenRouterAccount(store: storage.store)
        let persisted = try restarted.saved()
        precondition(persisted?.id == result.id)
        let connection = try await restarted.connection(for: result.id)
        let models = try await connection.test(using: fixtureSession(), model: Fixture.model)
        precondition(Set(models) == [Fixture.model, Fixture.blockedModel])
        return result
    }

    private static func verifyBrowserGeneration(defaults: UserDefaults, account: OpenRouterAccount,
                                                session: OpenRouterAccount.Session) async throws {
        defaults.set(OpenRouterAuthentication.browser.rawValue, forKey: OpenRouterAuthentication.preference)
        defaults.set(Fixture.model, forKey: OpenRouterAuthentication.modelPreference)
        let settings = try AIConfiguration.configured(defaults: defaults, openRouterAccount: account)
        precondition(settings.baseURL == Fixture.baseURL && settings.model == Fixture.model
                     && settings.openRouterAccountID == session.id)
        defaults.set(Fixture.blockedModel, forKey: OpenRouterAuthentication.modelPreference)
        let changedModel = try AIConfiguration.configured(defaults: defaults, openRouterAccount: account)
        precondition(!settings.sameGenerationRoute(as: changedModel))
        defaults.set(Fixture.model, forKey: OpenRouterAuthentication.modelPreference)
        defaults.set(OpenRouterAuthentication.apiKey.rawValue, forKey: OpenRouterAuthentication.preference)
        let changedMode = try AIConfiguration.configured(defaults: defaults, openRouterAccount: account)
        precondition(!settings.sameGenerationRoute(as: changedMode))
        try await verifyManualKey(defaults: defaults, account: account)
        let browserSession = try account.saved()
        precondition(browserSession == session)
        defaults.set(OpenRouterAuthentication.browser.rawValue, forKey: OpenRouterAuthentication.preference)
        let restored = try AIConfiguration.configured(defaults: defaults, openRouterAccount: account)
        precondition(settings.sameGenerationRoute(as: restored))
        let files = FileManager.default
        let root = files.temporaryDirectory.appendingPathComponent("mdpress-openrouter-fixture-\(UUID())", isDirectory: true)
        try files.createDirectory(at: root, withIntermediateDirectories: false)
        defer { try? files.removeItem(at: root) }
        let originals = ["索引 原文.md": Fixture.firstNote, "Retrieval.md": Fixture.secondNote]
        for (file, text) in originals {
            try text.write(to: root.appendingPathComponent(file), atomically: true, encoding: .utf8)
        }
        let snapshot = try FolderProjectSnapshot.scan(in: root)
        let request = try NotesOrganizer.prepare(in: snapshot, selected: Set(originals.keys))
        let plan = try await NotesOrganizer.analyze(request, using: settings, sessionConfiguration: { fixtureSession() })
        precondition(plan.groups.count == 1)
        let group = plan.groups[0]
        precondition(group.kind == .topic && group.destination == "Organized Notes/vector-retrieval.md")
        precondition(Set(group.sources.map(\.path)) == Set(originals.keys))
        precondition(group.markdown.contains("[1][source-1] [2][source-2]"))
        precondition(group.markdown.contains("../%E7%B4%A2%E5%BC%95%20%E5%8E%9F%E6%96%87.md"))
        precondition(!group.markdown.contains(Fixture.browserKey))
        let receipt = try NotesOrganizer.apply(plan, selected: [group.id])
        precondition(receipt.files == [group.destination])
        let generated = try String(contentsOf: root.appendingPathComponent(group.destination), encoding: .utf8)
        precondition(generated == group.markdown)
        for (name, text) in originals {
            let contents = try String(contentsOf: root.appendingPathComponent(name), encoding: .utf8)
            precondition(contents == text)
        }
        try NotesOrganizer.undo(receipt)
        precondition(!files.fileExists(atPath: root.appendingPathComponent(group.destination).path))
        precondition(Fixture.requests.snapshot.suffix(2) == [.group, .merge])

        // A catalog entry does not prove the account has generation permission.
        let connection = try await account.connection(for: session.id)
        do {
            _ = try await connection.generateText(model: Fixture.blockedModel, instructions: "Check", input: "fixture",
                                                  using: fixtureSession())
            preconditionFailure("Generation permission mismatch was ignored")
        } catch AIConnectionError.openRouterAccountAuthentication {
            precondition(!AIConnectionError.openRouterAccountAuthentication.localizedDescription.contains(Fixture.reflectedSecret))
        }
    }

    private static func verifyDisconnect(defaults: UserDefaults, account: OpenRouterAccount,
                                         session: OpenRouterAccount.Session, storage: MemoryAccount) async throws {
        let previous = try AIConfiguration.configured(defaults: defaults, openRouterAccount: account)
        try await account.disconnect()
        let saved = try account.saved()
        precondition(storage.data == nil && saved == nil)
        let priorRequests = Fixture.requests.snapshot
        do {
            _ = try await previous.generateText(instructions: "Check", input: "stale", using: fixtureSession(),
                                                readAPIKey: { _, _ in Fixture.manualKey })
            preconditionFailure("A disconnected browser preview used the manual key")
        } catch OpenRouterAccount.Issue.sessionChanged {
            precondition(!OpenRouterAccount.Issue.sessionChanged.localizedDescription.contains(Fixture.browserKey))
        }
        precondition(Fixture.requests.snapshot == priorRequests)
        do {
            _ = try await account.connection(for: session.id)
            preconditionFailure("The disconnected credential was still usable")
        } catch OpenRouterAccount.Issue.sessionChanged {}
        defaults.set(OpenRouterAuthentication.apiKey.rawValue, forKey: OpenRouterAuthentication.preference)
        try await verifyManualKey(defaults: defaults, account: account)
    }

    private static func beforeTimeout<T: Sendable>(
        _ operation: @escaping @Sendable () async throws -> T
    ) async -> Result<T, Error> {
        let running = Task { try await operation() }
        let deadline = Task {
            try await Task.sleep(for: .seconds(8))
            running.cancel()
        }
        defer { deadline.cancel() }
        return await running.result
    }

    private enum CheckError: Error { case browserDidNotOpen }

    fileprivate static func fixtureSession() -> URLSessionConfiguration {
        let session = URLSessionConfiguration.ephemeral
        session.protocolClasses = [OpenRouterStub.self]
        return session
    }
}

private struct BrowserRequest: Sendable {
    let callback: URLComponents
    let challenge: String
    let state: String

    init(_ authorization: URL) {
        precondition(authorization.scheme == "https" && authorization.host == "openrouter.ai"
                     && authorization.path == "/auth" && authorization.user == nil && authorization.password == nil)
        let items = URLComponents(url: authorization, resolvingAgainstBaseURL: false)!.queryItems!
        let parameters = Dictionary(uniqueKeysWithValues: items.map { ($0.name, $0.value ?? "") })
        precondition(parameters["code_challenge_method"] == "S256")
        precondition(parameters["code_verifier"] == nil)
        let callback = URLComponents(string: parameters["callback_url"]!)!
        let state = parameters["state"]!
        precondition(callback.scheme == "http" && callback.host == "127.0.0.1" && callback.port != nil)
        precondition(callback.path.hasPrefix("/auth/openrouter/") && callback.path.split(separator: "/").last?.count == 43)
        precondition(callback.query == nil && state.count == 43)
        self.callback = callback
        self.state = state
        challenge = parameters["code_challenge"]!
        precondition(challenge.count == 43 && challenge != state)
        precondition(!authorization.absoluteString.contains(Fixture.manualKey))
    }

    func visit(with query: [URLQueryItem], state: String?, expecting status: Int) async {
        var result = callback
        result.queryItems = query + (state.map { [URLQueryItem(name: "state", value: $0)] } ?? [])
        let client = URLSession(configuration: .ephemeral)
        defer { client.invalidateAndCancel() }
        do {
            let (body, response) = try await client.data(from: result.url!)
            let http = response as? HTTPURLResponse
            precondition(http?.statusCode == status)
            precondition(http?.value(forHTTPHeaderField: "Cache-Control") == "no-store")
            precondition(http?.value(forHTTPHeaderField: "Referrer-Policy") == "no-referrer")
            let html = String(decoding: body, as: UTF8.self)
            precondition(!html.contains(Fixture.code) && !html.contains(Fixture.reflectedSecret))
        } catch {
            preconditionFailure("Local browser callback did not respond")
        }
    }
}

private final class MemoryAccount: @unchecked Sendable {
    private let lock = NSLock()
    private var credential: Data?

    var data: Data? { lock.withLock { credential } }

    var store: OpenRouterAccount.Store {
        .init(read: { self.data }, save: { value in self.lock.withLock { self.credential = value } },
              remove: { self.lock.withLock { self.credential = nil } })
    }
}

private enum Fixture {
    static let baseURL = URL(string: "https://openrouter.ai/api/v1")!
    static let code = "fixture-browser-code"
    static let userID = "fixture-browser-user"
    static let manualKey = "fixture-manual-openrouter-key"
    static let browserKey = "fixture-browser-openrouter-key"
    static let rejectedKey = "fixture-rejected-openrouter-key"
    static let reflectedSecret = "fixture-secret-from-remote-response"
    static let manualModel = "fixture/manually-selected-model"
    static let model = "fixture/vector-model"
    static let blockedModel = "fixture/unavailable-model"
    static let audioModel = "fixture/audio-model"
    static let firstQuote = "A vector index supports similarity retrieval."
    static let secondQuote = "Similarity retrieval compares encoded vectors."
    static let firstNote = "# Vector index\n\n" + firstQuote
    static let secondNote = "# Retrieval\n\n" + secondQuote

    enum Request: Equatable {
        case exchange, manualKey, browserKey, rejectedKey, models, userModels, manualGeneration, group, merge, blocked
    }
    static let requests = Recorder()

    final class Recorder: @unchecked Sendable {
        private let lock = NSLock()
        private var requests: [Request] = []
        private var challenge: String?

        var snapshot: [Request] { lock.withLock { requests } }
        func append(_ request: Request) { lock.withLock { requests.append(request) } }
        func expectChallenge(_ value: String) { lock.withLock { challenge = value } }
        func validate(verifier: String) {
            let digest = Data(SHA256.hash(data: Data(verifier.utf8)))
            let computed = digest.base64EncodedString().replacingOccurrences(of: "+", with: "-")
                .replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
            precondition(lock.withLock { challenge == computed } && verifier.count == 43)
        }
    }
}

private final class OpenRouterStub: URLProtocol {
    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func stopLoading() {}

    override func startLoading() {
        precondition(request.url?.scheme == "https" && request.url?.host == "openrouter.ai")
        let key = request.value(forHTTPHeaderField: "Authorization")
        switch request.url?.path {
        case "/api/v1/auth/keys":
            precondition(request.httpMethod == "POST" && key == nil)
            Fixture.requests.append(.exchange)
            let payload = parameters()
            precondition(payload["code"] as? String == Fixture.code)
            precondition(payload["code_challenge_method"] as? String == "S256")
            Fixture.requests.validate(verifier: payload["code_verifier"] as! String)
            send(200, ["key": Fixture.browserKey, "user_id": Fixture.userID])
        case "/api/v1/key":
            precondition(request.httpMethod == "GET")
            switch key {
            case "Bearer " + Fixture.browserKey: Fixture.requests.append(.browserKey)
            case "Bearer " + Fixture.manualKey: Fixture.requests.append(.manualKey)
            case "Bearer " + Fixture.rejectedKey:
                Fixture.requests.append(.rejectedKey)
                send(401, ["error": ["message": Fixture.reflectedSecret]])
                return
            default: preconditionFailure("A connection used an unexpected credential")
            }
            send(200, ["data": ["label": "fixture"]])
        case "/api/v1/models":
            precondition(request.httpMethod == "GET" && key == "Bearer " + Fixture.manualKey)
            Fixture.requests.append(.models)
            send(200, ["data": [["id": Fixture.manualModel], ["id": Fixture.blockedModel]]])
        case "/api/v1/models/user":
            precondition(request.httpMethod == "GET" && key == "Bearer " + Fixture.browserKey)
            Fixture.requests.append(.userModels)
            send(200, ["data": [
                ["id": Fixture.model, "architecture": ["input_modalities": ["text", "image"], "output_modalities": ["text"]]],
                ["id": Fixture.blockedModel, "architecture": ["input_modalities": ["text"], "output_modalities": ["text"]]],
                ["id": Fixture.audioModel, "architecture": ["input_modalities": ["text"], "output_modalities": ["audio"]]],
            ]])
        case "/api/v1/chat/completions":
            precondition(request.httpMethod == "POST")
            generation(key: key)
        default:
            preconditionFailure("Unexpected OpenRouter endpoint")
        }
    }

    private func generation(key: String?) {
        let payload = parameters()
        let model = payload["model"] as? String
        let messages = payload["messages"] as! [[String: String]]
        precondition(messages.count == 2 && messages.map { $0["role"] } == ["system", "user"])
        let input = messages[1]["content"]!
        if key == "Bearer " + Fixture.manualKey {
            precondition(model == Fixture.manualModel && input == "manual mode")
            Fixture.requests.append(.manualGeneration)
            complete("manual generation")
            return
        }
        precondition(key == "Bearer " + Fixture.browserKey)
        if model == Fixture.blockedModel {
            Fixture.requests.append(.blocked)
            send(403, ["error": ["message": Fixture.reflectedSecret]])
            return
        }
        precondition(model == Fixture.model)
        let body = try! JSONSerialization.jsonObject(with: Data(input.utf8)) as! [String: Any]
        let notes = body["notes"] as! [[String: String]]
        precondition(Set(notes.compactMap { $0["text"] }) == [Fixture.firstNote, Fixture.secondNote])
        precondition(!input.contains(".md") && !input.contains(Fixture.browserKey))
        let ids = notes.map { $0["id"]! }
        if body["topic"] == nil {
            Fixture.requests.append(.group)
            complete(encode(["groups": [["title": "Vector retrieval", "kind": "topic", "sourceIDs": ids]]]))
        } else {
            Fixture.requests.append(.merge)
            precondition(body["topic"] as? String == "Vector retrieval")
            let quotes = notes.map { note in
                ["id": note["id"]!, "quote": note["text"] == Fixture.firstNote ? Fixture.firstQuote : Fixture.secondQuote]
            }
            complete(encode(["sections": [["heading": "Search", "text": "Use vector indexes for similarity retrieval.", "evidence": quotes]]]))
        }
    }

    private func parameters() -> [String: Any] {
        let data: Data
        if let body = request.httpBody {
            data = body
        } else if let stream = request.httpBodyStream {
            stream.open()
            defer { stream.close() }
            var bytes = Data()
            var buffer = [UInt8](repeating: 0, count: 2_048)
            while true {
                let count = stream.read(&buffer, maxLength: buffer.count)
                precondition(count >= 0)
                guard count > 0 else { break }
                bytes.append(contentsOf: buffer.prefix(count))
            }
            data = bytes
        } else {
            preconditionFailure("Missing request body")
        }
        return try! JSONSerialization.jsonObject(with: data) as! [String: Any]
    }

    private func encode(_ object: [String: Any]) -> String {
        String(decoding: try! JSONSerialization.data(withJSONObject: object), as: UTF8.self)
    }

    private func complete(_ text: String) {
        send(200, ["choices": [["finish_reason": "stop", "message": ["role": "assistant", "content": text]]]])
    }

    private func send(_ status: Int, _ object: [String: Any]) {
        let bytes = try! JSONSerialization.data(withJSONObject: object)
        let response = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: "HTTP/1.1", headerFields: [
            "Content-Type": "application/json", "Content-Length": String(bytes.count),
        ])!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: bytes)
        client?.urlProtocolDidFinishLoading(self)
    }
}
