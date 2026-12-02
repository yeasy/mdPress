import AppKit
import SwiftUI
import UniformTypeIdentifiers

@MainActor
struct ProviderAccountSettings<KeyControls: View>: View {
    let provider: AIProvider
    @ViewBuilder let apiKeyControls: () -> KeyControls

    @AppStorage private var usesAccount: Bool
    @AppStorage private var model: String
    @StateObject private var state = Inputs()

    private final class Inputs: ObservableObject {
        @Published var task: Task<Void, Never>?
        @Published var operation = ""
        @Published var status: String?
        @Published var issue: String?
        @Published var account: ProviderAccountConnection?
        @Published var models: [String] = []
        @Published var choosingFile = false
    }

    init(provider: AIProvider, @ViewBuilder apiKeyControls: @escaping () -> KeyControls) {
        self.provider = provider
        self.apiKeyControls = apiKeyControls
        _usesAccount = AppStorage(wrappedValue: false, ProviderAccountConnection.preference(for: provider))
        _model = AppStorage(wrappedValue: "", provider.modelPreference)
    }

    var body: some View {
        Picker(words("Connect with", "连接方式"), selection: $usesAccount) {
            Text(words("API Key", "API 密钥")).tag(false)
            Text(provider == .anthropic ? "Claude Console" : "Google Cloud").tag(true)
        }
        .pickerStyle(.segmented)
        .disabled(state.task != nil)

        if usesAccount {
            accountControls
                .task { loadAccount() }
                .onDisappear { cancel() }
                .fileImporter(isPresented: $state.choosingFile,
                              allowedContentTypes: provider == .gemini ? [.json] : [.item]) { result in
                    if provider == .gemini { importGoogleClient(result) }
                    else { chooseClaudeExecutable(result) }
                }
        } else {
            apiKeyControls()
        }
    }

    @ViewBuilder
    private var accountControls: some View {
        if let account = state.account {
            LabeledContent(words("Connected account", "已连接账户")) {
                Label(account.title, systemImage: "checkmark.circle")
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
            if !state.models.isEmpty {
                Menu(words("Choose a model", "选择模型")) {
                    ForEach(state.models.prefix(200), id: \.self) { name in
                        Button(name) { model = name }
                    }
                }
            }
            HStack {
                Button(words("Disconnect", "断开连接")) { disconnect(account) }
                Spacer()
                Button(words("Test Connection", "测试连接")) { test(account) }
                    .buttonStyle(.borderedProminent)
            }
            .disabled(state.task != nil)
        } else if provider == .anthropic {
            Text(words("Use a Claude Console workspace for API usage. Sign-in opens through Anthropic’s ant CLI.",
                       "使用 Claude Console 工作区调用 API。Anthropic 的 ant 命令行工具会打开登录页面。"))
                .font(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            HStack {
                Link(words("Install Claude CLI", "安装 Claude CLI"),
                     destination: URL(string: "https://platform.claude.com/docs/en/cli-sdks-libraries/cli/quickstart")!)
                Spacer()
                Button(words("Connect Claude Console…", "连接 Claude Console…")) {
                    if let executable = ClaudeAccount.findExecutable() { connectClaude(executable) }
                    else { state.choosingFile = true }
                }
                .buttonStyle(.borderedProminent)
            }
            .disabled(state.task != nil)
        } else {
            Text(words("Use a Google Cloud project for Gemini API usage. Import its Desktop app OAuth client JSON to sign in.",
                       "使用 Google Cloud 项目调用 Gemini API。导入该项目的桌面应用 OAuth 客户端 JSON 后登录。"))
                .font(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            HStack {
                Link(words("Set up a Google Cloud project", "配置 Google Cloud 项目"),
                     destination: URL(string: "https://aistudio.google.com/docs/oauth#authorize-credentials")!)
                Spacer()
                Button(words("Connect Google Cloud…", "连接 Google Cloud…")) { state.choosingFile = true }
                    .buttonStyle(.borderedProminent)
            }
            .disabled(state.task != nil)
        }

        if state.task != nil {
            HStack {
                ProgressView().controlSize(.small)
                Text(state.operation).font(.callout).foregroundStyle(.secondary)
                Spacer()
                Button(words("Cancel", "取消"), action: cancel)
            }
        } else if let issue = state.issue {
            Label(issue, systemImage: "exclamationmark.circle")
                .font(.callout)
                .foregroundStyle(.red)
                .fixedSize(horizontal: false, vertical: true)
        } else if let status = state.status {
            Label(status, systemImage: "checkmark.circle")
                .font(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private func loadAccount() {
        do {
            if provider == .anthropic {
                state.account = try ClaudeAccount.saved().map(ProviderAccountConnection.claude)
            } else {
                state.account = try GeminiAccount.saved().map { .gemini($0.id, project: $0.client.project) }
            }
        } catch {
            state.issue = error.localizedDescription
        }
    }

    private func chooseClaudeExecutable(_ result: Result<URL, Error>) {
        guard let url = try? result.get() else { return }
        guard ClaudeAccount.isExecutable(url) else {
            state.issue = ClaudeAccount.Issue.executable.localizedDescription
            return
        }
        connectClaude(url)
    }

    private func connectClaude(_ executable: URL) {
        let session = ClaudeAccount.Session(id: UUID(), executable: executable)
        start(words("Complete sign-in in your browser…", "请在浏览器中完成登录…")) {
            try await session.connect()
            do {
                try Task.checkCancellation()
                try ClaudeAccount.save(session)
            } catch {
                await session.disconnect()
                throw error
            }
            state.account = .claude(session)
        }
    }

    private func importGoogleClient(_ result: Result<URL, Error>) {
        guard let url = try? result.get() else { return }
        do {
            let scoped = url.startAccessingSecurityScopedResource()
            defer { if scoped { url.stopAccessingSecurityScopedResource() } }
            let handle = try FileHandle(forReadingFrom: url)
            defer { try? handle.close() }
            let client = try GeminiAccount.Client(data: handle.read(upToCount: 64 * 1024 + 1) ?? Data())
            start(words("Complete sign-in in your browser…", "请在浏览器中完成登录…")) {
                let session = try await GeminiAccount.signIn(client)
                try Task.checkCancellation()
                try await GeminiAccountConnection.shared.save(session)
                state.account = .gemini(session.id, project: client.project)
            }
        } catch {
            state.issue = GeminiAccount.Issue.clientFile.localizedDescription
        }
    }

    private func test(_ account: ProviderAccountConnection) {
        start(words("Checking model access…", "正在检查模型权限…")) {
            let connection = try await account.connection()
            let available = try await connection.test()
            try Task.checkCancellation()
            state.models = available.sorted()
            state.status = words("Connected. Found \(state.models.count) models.", "连接成功，找到 \(state.models.count) 个模型。")
        }
    }

    private func disconnect(_ previous: ProviderAccountConnection) {
        start(words("Disconnecting…", "正在断开连接…")) {
            switch previous {
            case .claude(let session):
                ClaudeAccount.remove()
                state.account = nil
                await session.disconnect()
            case .gemini:
                let session = try await GeminiAccountConnection.shared.disconnect()
                state.account = nil
                if let session { try await GeminiAccount.revoke(session) }
            }
            state.models = []
        }
    }

    private func start(_ label: String, run: @escaping @MainActor () async throws -> Void) {
        guard state.task == nil else { return }
        state.operation = label
        state.issue = nil
        state.status = nil
        state.task = Task {
            defer { state.task = nil }
            do {
                try await run()
            } catch {
                if !Task.isCancelled { state.issue = error.localizedDescription }
            }
        }
    }

    private func cancel() {
        state.task?.cancel()
    }
}
