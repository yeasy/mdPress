import Foundation

enum ClaudeAccount {
    private static let preference = "aiClaudeConsoleConnection"

    struct Session: Codable, Sendable {
        let id: UUID
        let executable: URL

        private var directory: URL {
            URL.applicationSupportDirectory
                .appendingPathComponent("mdPress/Claude Console/\(id.uuidString)", isDirectory: true)
        }

        func connect() async throws {
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true,
                                                    attributes: [.posixPermissions: 0o700])
            do {
                _ = try await run(["auth", "login"], seconds: 600)
                _ = try await accessToken()
            } catch {
                try? FileManager.default.removeItem(at: directory)
                throw error
            }
        }

        func connection() async throws -> AIConnection {
            AIConnection(provider: .anthropic, address: "", apiKey: try await accessToken())
        }

        func disconnect() async {
            _ = try? await run(["auth", "logout"], seconds: 15)
            try? FileManager.default.removeItem(at: directory)
        }

        private func accessToken() async throws -> String {
            let data = try await run(["auth", "print-credentials", "--access-token"], seconds: 20)
            let token = String(decoding: data, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
            guard (1...4096).contains(token.utf8.count), token.utf8.allSatisfy({ (33...126).contains($0) }) else {
                throw Issue.authorization
            }
            return token
        }

        private func run(_ arguments: [String], seconds: Int) async throws -> Data {
            guard ClaudeAccount.isExecutable(executable) else { throw Issue.executable }

            // Use a private Console profile. Inherited CLI configuration or tokens could
            // silently switch the caller, workspace, or token destination.
            var environment = ProcessInfo.processInfo.environment.filter { !$0.key.hasPrefix("ANTHROPIC_") }
            environment["ANTHROPIC_CONFIG_DIR"] = directory.path
            environment["PATH"] = "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin"
            let process = Command(executable: executable, arguments: ["--profile", "mdpress"] + arguments,
                                  directory: directory, environment: environment)
            return try await withThrowingTaskGroup(of: Data.self) { group in
                group.addTask { try await process.run() }
                group.addTask {
                    try await Task.sleep(for: .seconds(seconds))
                    throw Issue.timeout
                }
                defer { group.cancelAll() }
                guard let result = try await group.next() else { throw Issue.authorization }
                return result
            }
        }
    }

    static func saved(defaults: UserDefaults = .standard) throws -> Session? {
        guard let data = defaults.data(forKey: preference) else { return nil }
        return try JSONDecoder().decode(Session.self, from: data)
    }

    static func save(_ session: Session, defaults: UserDefaults = .standard) throws {
        defaults.set(try JSONEncoder().encode(session), forKey: preference)
    }

    static func remove(defaults: UserDefaults = .standard) {
        defaults.removeObject(forKey: preference)
    }

    static func findExecutable() -> URL? {
        let home = FileManager.default.homeDirectoryForCurrentUser
        return [
            URL(fileURLWithPath: "/opt/homebrew/bin/ant"),
            URL(fileURLWithPath: "/usr/local/bin/ant"),
            home.appendingPathComponent(".local/bin/ant"),
            home.appendingPathComponent(".anthropic/bin/ant"),
        ].first(where: isExecutable)
    }

    static func isExecutable(_ url: URL) -> Bool {
        guard url.isFileURL, url.lastPathComponent == "ant",
              (try? url.resourceValues(forKeys: [.isRegularFileKey]).isRegularFile) == true ||
                (try? url.resolvingSymlinksInPath().resourceValues(forKeys: [.isRegularFileKey]).isRegularFile) == true else {
            return false
        }
        return FileManager.default.isExecutableFile(atPath: url.path)
    }

    enum Issue: LocalizedError {
        case executable, missingSession, staleSession, authorization, timeout

        var errorDescription: String? {
            switch self {
            case .executable:
                words("Install Anthropic’s ant CLI or locate its executable to sign in.", "请安装 Anthropic 的 ant CLI，或定位其可执行文件后登录。")
            case .missingSession:
                words("Connect Claude Console in AI Settings first.", "请先在 AI 设置中连接 Claude Console。")
            case .staleSession:
                words("The Claude Console connection changed. Review it before trying again.", "Claude Console 连接已变更，请核对后重试。")
            case .authorization:
                words("Claude Console did not complete authorization. Check that the ant CLI is current and that your workspace has API access.", "Claude Console 未完成授权。请检查 ant CLI 版本及工作区的 API 权限。")
            case .timeout:
                words("Claude Console authorization timed out. Try again from settings.", "Claude Console 授权超时，请从设置中重试。")
            }
        }
    }

    private final class Command: @unchecked Sendable {
        private let child = Process()
        private let output = Pipe()
        private let lock = NSLock()
        private var cancelled = false

        init(executable: URL, arguments: [String], directory: URL, environment: [String: String]) {
            child.executableURL = executable
            child.arguments = arguments
            child.currentDirectoryURL = directory
            child.environment = environment
            child.standardInput = FileHandle.nullDevice
            child.standardOutput = output
            child.standardError = FileHandle.nullDevice
        }

        func run() async throws -> Data {
            try await withTaskCancellationHandler {
                try await withCheckedThrowingContinuation { continuation in
                    DispatchQueue.global(qos: .userInitiated).async { [self] in
                        continuation.resume(with: Result { try launch() })
                    }
                }
            } onCancel: {
                cancel()
            }
        }

        private func launch() throws -> Data {
            try lock.withLock {
                guard !cancelled else { throw CancellationError() }
                do { try child.run() } catch { throw Issue.executable }
                try? output.fileHandleForWriting.close()
            }

            var data = Data()
            while let bytes = try output.fileHandleForReading.read(upToCount: 8192), !bytes.isEmpty {
                if data.count + bytes.count > 32 * 1024 {
                    cancel()
                    throw Issue.authorization
                }
                data.append(bytes)
            }
            child.waitUntilExit()
            guard !lock.withLock({ cancelled }) else { throw CancellationError() }
            guard child.terminationStatus == 0 else { throw Issue.authorization }
            return data
        }

        private func cancel() {
            lock.withLock {
                cancelled = true
                if child.isRunning { child.terminate() }
            }
        }
    }
}

enum ProviderAccountConnection: Sendable {
    case claude(ClaudeAccount.Session)
    case gemini(UUID, project: String)

    static func preference(for provider: AIProvider) -> String {
        "aiUseAccount.\(provider.rawValue)"
    }

    static func configured(provider: AIProvider, defaults: UserDefaults) throws -> Self? {
        guard defaults.bool(forKey: preference(for: provider)) else { return nil }
        switch provider {
        case .anthropic:
            guard let session = try ClaudeAccount.saved(defaults: defaults) else { throw ClaudeAccount.Issue.missingSession }
            return .claude(session)
        case .gemini:
            guard let session = try GeminiAccount.saved() else { throw GeminiAccount.Issue.missingSession }
            return .gemini(session.id, project: session.client.project)
        default:
            return nil
        }
    }

    var title: String {
        switch self {
        case .claude: words("Claude Console", "Claude Console")
        case .gemini(_, let project): "Gemini · \(project)"
        }
    }

    func connection() async throws -> AIConnection {
        switch self {
        case .claude(let session):
            guard try ClaudeAccount.saved()?.id == session.id else { throw ClaudeAccount.Issue.staleSession }
            let connection = try await session.connection()
            guard try ClaudeAccount.saved()?.id == session.id else { throw ClaudeAccount.Issue.staleSession }
            return connection
        case .gemini(let id, _):
            return try await GeminiAccountConnection.shared.connection(for: id)
        }
    }
}
