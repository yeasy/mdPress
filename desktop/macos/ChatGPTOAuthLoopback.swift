import CryptoKit
import Foundation
import Network
import Security

struct DesktopOAuthAttempt: Sendable {
    let state: String
    let nonce: String
    let verifier: String
    let challenge: String

    init() throws {
        state = try Self.randomToken()
        nonce = try Self.randomToken()
        verifier = try Self.randomToken()
        challenge = Data(SHA256.hash(data: Data(verifier.utf8))).oauthBase64URL
    }

    private static func randomToken() throws -> String {
        var data = Data(count: 32)
        let result = data.withUnsafeMutableBytes {
            SecRandomCopyBytes(kSecRandomDefault, $0.count, $0.baseAddress!)
        }
        guard result == errSecSuccess else { throw DesktopOAuthLoopback.Issue.couldNotStart }
        return data.oauthBase64URL
    }
}

extension Data {
    fileprivate var oauthBase64URL: String {
        base64EncodedString().replacingOccurrences(of: "+", with: "-")
            .replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
    }
}

enum DesktopOAuthLoopback {
    enum Issue: LocalizedError {
        case couldNotStart, expired

        var errorDescription: String? {
            switch self {
            case .couldNotStart:
                words("Couldn’t start sign-in on this Mac.", "无法在这台 Mac 上启动登录。")
            case .expired:
                words("Sign-in timed out. Start again from settings.", "登录超时，请从设置中重试。")
            }
        }
    }

    static func collect<Value: Sendable>(
        path: String = "/auth/callback",
        open: @escaping @MainActor @Sendable (URL) throws -> Void,
        callback: @escaping @Sendable (URLComponents) throws -> Value?
    ) async throws -> Value {
        let receiver = try Receiver(path: path, callback: callback)
        defer { receiver.stop() }

        return try await withThrowingTaskGroup(of: Value.self) { tasks in
            tasks.addTask {
                try await Task.sleep(for: .seconds(600))
                throw Issue.expired
            }
            tasks.addTask {
                for try await event in receiver.events {
                    switch event {
                    case .ready(let address):
                        try Task.checkCancellation()
                        try await open(address)
                    case .result(let result):
                        return result
                    }
                }
                try Task.checkCancellation()
                throw Issue.couldNotStart
            }
            defer { tasks.cancelAll() }
            guard let result = try await tasks.next() else { throw Issue.couldNotStart }
            return result
        }
    }

    private final class Receiver<Value: Sendable>: @unchecked Sendable {
        enum Event: Sendable {
            case ready(URL), result(Value)
        }

        let events: AsyncThrowingStream<Event, Error>
        private let continuation: AsyncThrowingStream<Event, Error>.Continuation
        private let listener: NWListener
        private let queue = DispatchQueue(label: "mdpress.oauth-loopback")
        private let callbackPath: String
        private let callback: @Sendable (URLComponents) throws -> Value?
        // All mutable state is accessed on queue.
        private var connections: [ObjectIdentifier: NWConnection] = [:]
        private var consumed = false

        init(path: String, callback: @escaping @Sendable (URLComponents) throws -> Value?) throws {
            let parameters = NWParameters.tcp
            parameters.requiredLocalEndpoint = .hostPort(host: "127.0.0.1", port: .any)
            listener = try NWListener(using: parameters)
            (events, continuation) = AsyncThrowingStream.makeStream()
            callbackPath = path
            self.callback = callback
            listener.stateUpdateHandler = { [weak self] state in
                guard let self else { return }
                switch state {
                case .ready:
                    if let port = listener.port,
                       let address = URL(string: "http://127.0.0.1:\(port.rawValue)\(callbackPath)") {
                        continuation.yield(.ready(address))
                    } else {
                        continuation.finish(throwing: Issue.couldNotStart)
                    }
                case .failed:
                    continuation.finish(throwing: Issue.couldNotStart)
                default: break
                }
            }
            listener.newConnectionHandler = { [weak self] connection in self?.start(connection) }
            listener.start(queue: queue)
        }

        func stop() {
            queue.async { [self] in
                listener.cancel()
                for connection in connections.values { connection.cancel() }
                connections.removeAll()
                continuation.finish()
            }
        }

        private func start(_ connection: NWConnection) {
            guard !consumed, connections.count < 8 else {
                connection.cancel()
                return
            }
            let id = ObjectIdentifier(connection)
            connections[id] = connection
            connection.start(queue: queue)
            receive(on: connection, data: Data())
            queue.asyncAfter(deadline: .now() + 5) { [weak self] in self?.close(id) }
        }

        private func receive(on connection: NWConnection, data: Data) {
            connection.receive(minimumIncompleteLength: 1, maximumLength: 16_384) { [weak self] next, _, finished, error in
                guard let self, connections[ObjectIdentifier(connection)] != nil else { return }
                var request = data
                if let next { request.append(next) }
                if request.count > 16_384 || error != nil {
                    close(ObjectIdentifier(connection))
                } else if request.range(of: Data("\r\n\r\n".utf8)) != nil {
                    handle(request, on: connection)
                } else if finished {
                    close(ObjectIdentifier(connection))
                } else {
                    receive(on: connection, data: request)
                }
            }
        }

        private func handle(_ request: Data, on connection: NWConnection) {
            let line = String(decoding: request.prefix { $0 != 13 }, as: UTF8.self)
            let parts = line.split(separator: " ")
            guard !consumed, parts.count == 3, parts[0] == "GET", parts[2].hasPrefix("HTTP/1."),
                  parts[1].hasPrefix("/"), !parts[1].hasPrefix("//"),
                  let port = listener.port,
                  let url = URLComponents(string: "http://127.0.0.1:\(port.rawValue)" + parts[1]),
                  url.percentEncodedPath == callbackPath, url.fragment == nil else {
                reply(on: connection, accepted: false)
                return
            }

            do {
                guard let result = try callback(url) else {
                    reply(on: connection, accepted: false)
                    return
                }
                consumed = true
                reply(on: connection, accepted: true) { [continuation] in
                    continuation.yield(.result(result))
                    continuation.finish()
                }
            } catch {
                consumed = true
                reply(on: connection, accepted: true) { [continuation] in
                    continuation.finish(throwing: error)
                }
            }
        }

        private func reply(on connection: NWConnection, accepted: Bool, done: (@Sendable () -> Void)? = nil) {
            let message = accepted
                ? "Return to mdPress to finish sign-in. You can close this tab."
                : "This page does not match a pending mdPress sign-in."
            let body = "<!doctype html><meta charset=\"utf-8\"><title>mdPress</title><p>\(message)</p>"
            let status = accepted ? "200 OK" : "404 Not Found"
            let response = "HTTP/1.1 \(status)\r\nContent-Type: text/html; charset=utf-8\r\n"
                + "Content-Length: \(body.utf8.count)\r\nCache-Control: no-store\r\n"
                + "Referrer-Policy: no-referrer\r\nConnection: close\r\n\r\n\(body)"
            connection.send(content: Data(response.utf8), completion: .contentProcessed { [weak self] _ in
                self?.close(ObjectIdentifier(connection))
                done?()
            })
        }

        private func close(_ id: ObjectIdentifier) {
            connections.removeValue(forKey: id)?.cancel()
        }
    }
}
