import SwiftUI

@MainActor
struct OpenRouterSettings: View {
    @AppStorage(OpenRouterAuthentication.modelPreference) private var model = ""
    @StateObject private var state = Inputs()

    private enum Operation {
        case signIn, refresh, disconnect

        var title: String {
            switch self {
            case .signIn: words("Complete sign-in in your browser…", "请在浏览器中完成登录…")
            case .refresh: words("Checking available text models…", "正在检查可用的文本模型…")
            case .disconnect: words("Disconnecting…", "正在断开连接…")
            }
        }
    }

    private final class Inputs: ObservableObject {
        @Published var session: OpenRouterAccount.Session?
        @Published var validated = false
        @Published var operation: Operation?
        @Published var models: [String] = []
        @Published var modelQuery = ""
        @Published var showsModels = false
        @Published var issue: String?
        var task: Task<Void, Never>?
    }

    private static let freeModel = "openrouter/free"
    private static let creditsURL = URL(string: "https://openrouter.ai/settings/credits")!
    static let activityURL = URL(string: "https://openrouter.ai/activity")!

    var body: some View {
        Group {
            if let session = state.session {
                connectedControls(session)
            } else if state.operation == nil {
                Text(words("OpenRouter authorizes mdPress in your browser and creates an app key.",
                           "在 OpenRouter 网页中为 mdPress 授权，确认后将创建专用密钥。"))
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Button(state.issue == nil ? words("Continue in Browser…", "在浏览器中继续…") :
                           words("Try Again in Browser…", "在浏览器中重试…"), action: signIn)
                    .buttonStyle(.borderedProminent)
            }

            if let operation = state.operation {
                HStack(spacing: 9) {
                    ProgressView().controlSize(.small).accessibilityHidden(true)
                    Text(operation.title).font(.callout).foregroundStyle(.secondary)
                    Spacer(minLength: 0)
                    if operation != .disconnect {
                        Button(words("Cancel", "取消"), action: cancel)
                    }
                }
            } else if let issue = state.issue {
                Label(issue, systemImage: "exclamationmark.circle")
                    .font(.callout)
                    .foregroundStyle(.red)
                    .fixedSize(horizontal: false, vertical: true)
            }

            VStack(alignment: .leading, spacing: 7) {
                Text(words("Paid model requests use your OpenRouter credits.", "付费模型请求使用你的 OpenRouter 余额。"))
                    .font(.callout)
                    .foregroundStyle(.secondary)
                HStack(spacing: 12) {
                    Link(words("Credits", "余额"), destination: Self.creditsURL)
                    Link(words("Activity", "用量记录"), destination: Self.activityURL)
                    Link(words("Manage API Keys", "管理 API 密钥"), destination: OpenRouterAccount.manageKeysURL)
                }
            }
        }
        .task {
            do {
                guard let session = try OpenRouterAccount.shared.saved() else { return }
                state.session = session
                refresh(session)
            } catch {
                state.issue = error.localizedDescription
            }
        }
        .onDisappear(perform: cancel)
    }

    private func connectedControls(_ session: OpenRouterAccount.Session) -> some View {
        Group {
            LabeledContent(words("OpenRouter Account", "OpenRouter 账号")) {
                Label(state.validated ? words("Connected", "已连接") :
                      words("Key Saved on This Mac", "专用密钥已保存在这台 Mac"),
                      systemImage: state.validated ? "checkmark.circle.fill" : "key")
                    .foregroundStyle(.secondary)
            }
            LabeledContent(words("Text Model", "文本模型")) {
                Text(model.isEmpty ? words("Choose a model", "请选择模型") : model)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .help(model)
            }
            HStack {
                Button(words("Disconnect This Mac", "断开这台 Mac"), action: disconnect)
                Spacer(minLength: 8)
                Button(words("Refresh Models", "刷新模型")) { refresh(session) }
                if !state.models.isEmpty {
                    Button(words("Choose Model…", "选择模型…")) {
                        state.modelQuery = ""
                        state.showsModels = true
                    }
                    .buttonStyle(.borderedProminent)
                    .popover(isPresented: $state.showsModels) {
                        AIModelList(models: state.models, query: $state.modelQuery) { name in
                            model = name
                            state.showsModels = false
                        }
                    }
                }
            }
            .disabled(state.operation != nil)
            if state.issue != nil && !state.validated {
                Button(words("Reconnect in Browser…", "在浏览器中重新连接…"), action: signIn)
                    .disabled(state.operation != nil)
            }
            Text(words("To revoke the app key on OpenRouter, use Manage API Keys.",
                       "可在「管理 API 密钥」中撤销 mdPress 专用密钥。"))
                .font(.caption)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private func signIn() {
        run(.signIn) {
            let session = try await OpenRouterAccount.shared.signIn()
            try Task.checkCancellation()
            state.session = session
            state.models = []
            state.validated = false
            state.operation = .refresh
            try await loadModels(session)
        }
    }

    private func refresh(_ session: OpenRouterAccount.Session) {
        run(.refresh) {
            state.validated = false
            try await loadModels(session)
        }
    }

    private func loadModels(_ session: OpenRouterAccount.Session) async throws {
        let connection = try await OpenRouterAccount.shared.connection(for: session.id)
        let models = try await connection.test()
        try Task.checkCancellation()
        guard state.session?.id == session.id else { return }
        state.models = models
        state.validated = true
        if !models.contains(model) {
            model = models.contains(Self.freeModel) ? Self.freeModel : ""
        }
        if models.isEmpty {
            state.issue = words("No text models are available for this OpenRouter account.",
                                "此 OpenRouter 账号没有可用的文本模型。")
        }
    }

    private func disconnect() {
        run(.disconnect) {
            try await OpenRouterAccount.shared.disconnect()
            try Task.checkCancellation()
            state.session = nil
            state.validated = false
            state.models = []
            state.showsModels = false
        }
    }

    private func run(_ operation: Operation, action: @escaping @MainActor () async throws -> Void) {
        guard state.operation == nil else { return }
        state.operation = operation
        state.issue = nil
        state.task = Task {
            do { try await action() }
            catch {
                if !Task.isCancelled { state.issue = error.localizedDescription }
            }
            guard !Task.isCancelled else { return }
            state.operation = nil
            state.task = nil
        }
    }

    private func cancel() {
        state.task?.cancel()
        state.task = nil
        state.operation = nil
    }
}
