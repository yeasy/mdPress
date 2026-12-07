import SwiftUI

@MainActor
struct ChatGPTSettings: View {
    @AppStorage(OpenAIAuthentication.accountPreference) private var activeID = ""
    @StateObject private var state = Inputs()

    private final class Inputs: ObservableObject {
        @Published var accounts: [ChatGPTAccount] = []
        @Published var catalog: Catalog?
        @Published var feedback: Feedback?
        @Published var operation: Task<Void, Never>?
        @Published var modelCheck: UUID?
        @Published var welcome = false
    }

    private struct Catalog {
        let account: String
        let models: [ChatGPTModel]
    }

    private struct Feedback {
        let message: String
        let failed: Bool
    }

    private var active: ChatGPTAccount? { state.accounts.first(where: { $0.id == activeID }) }
    private var models: [ChatGPTModel] { state.catalog?.account == activeID ? state.catalog?.models ?? [] : [] }

    var body: some View {
        Group {
            Text(words("Eligible AI requests in mdPress use your ChatGPT plan’s usage, not OpenAI API credits.",
                       "mdPress 中符合条件的 AI 请求使用你的 ChatGPT 套餐额度，不消耗 OpenAI API 额度。"))
                .foregroundStyle(.secondary)
                .font(.callout)
            if !state.accounts.isEmpty {
                Picker(words("ChatGPT Account", "ChatGPT 账号"), selection: $activeID) {
                    if active == nil { Text(words("Select an account", "选择账号")).tag("") }
                    ForEach(state.accounts) { account in Text(account.label).tag(account.id) }
                }
                .disabled(state.operation != nil)
            }
            if let active, active.isSignedIn {
                accountActions(active)
            } else {
                HStack {
                    Button(words("Continue with ChatGPT", "使用 ChatGPT 继续")) { signIn(account: active) }
                        .buttonStyle(.borderedProminent)
                        .disabled(state.operation != nil)
                    if active != nil {
                        Button(words("Add Another Account", "添加其他账号")) { signIn() }
                            .disabled(state.operation != nil)
                    }
                }
            }
            if state.operation != nil || state.modelCheck != nil {
                HStack {
                    ProgressView().controlSize(.small)
                    Text(state.operation != nil
                         ? words("Finishing ChatGPT account setup…", "正在完成 ChatGPT 账号设置…")
                         : words("Checking available models…", "正在检查可用模型…"))
                    if state.operation != nil {
                        Button(words("Cancel", "取消"), action: cancel)
                    }
                }
                .font(.callout)
            }
            if let feedback = state.feedback {
                Label(feedback.message, systemImage: feedback.failed ? "exclamationmark.circle" : "checkmark.circle")
                    .font(.callout)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .task(id: activeID) {
            guard !Task.isCancelled else { return }
            state.modelCheck = nil
            await reload()
            if let active, active.permitsPlan { await checkModels(active, reportsSuccess: false) }
        }
        .onDisappear(perform: cancel)
        .alert(words("You’re using your ChatGPT plan", "已启用 ChatGPT 套餐"), isPresented: $state.welcome) {
            Button(words("Got It", "知道了"), role: .cancel) {}
        } message: {
            Text(words("Eligible AI requests in mdPress use your ChatGPT plan’s usage, not OpenAI API credits. Manage usage from ChatGPT settings.",
                       "mdPress 中符合条件的 AI 请求将使用你的 ChatGPT 套餐额度，不消耗 OpenAI API 额度。你可以在 ChatGPT 设置中管理用量。"))
        }
    }

    @ViewBuilder
    private func accountActions(_ account: ChatGPTAccount) -> some View {
        if account.permitsPlan {
            if !models.isEmpty {
                ChatGPTModelPicker(accountID: account.id, models: models).id(account.id)
            }
            HStack {
                Label(words("Using ChatGPT plan", "正在使用 ChatGPT 套餐"), systemImage: "checkmark.circle")
                Spacer(minLength: 0)
                Link(words("Manage usage", "管理用量"), destination: ChatGPTPlanClient.usageURL)
            }
            .font(.callout)
        } else {
            Text(words("Signed in. ChatGPT plan usage is disabled for this connection.",
                       "已登录。此连接尚未授权使用 ChatGPT 套餐。"))
                .font(.callout)
                .foregroundStyle(.secondary)
            Button(words("Enable ChatGPT Plan Usage", "授权使用 ChatGPT 套餐")) {
                signIn(account: account, requestConsent: true)
            }
            .disabled(state.operation != nil)
        }
        HStack {
            Button(words("Add Another Account", "添加其他账号")) { signIn() }
            Button(words("Sign Out", "退出登录")) { signOut(account) }
            if account.permitsPlan {
                Button(words("Test Connection", "测试连接")) {
                    run { await checkModels(account, reportsSuccess: true) }
                }
                .disabled(state.modelCheck != nil)
            }
        }
        .disabled(state.operation != nil)
    }

    private func reload() async {
        do {
            let updated = try await ChatGPTSessions.shared.accounts()
            if !Task.isCancelled { state.accounts = updated }
        } catch {
            if !Task.isCancelled { report(error) }
        }
    }

    private func signIn(account: ChatGPTAccount? = nil, requestConsent: Bool = false) {
        run {
            do {
                let signedIn = try await ChatGPTSessions.shared.signIn(accountID: account?.id, requestConsent: requestConsent)
                guard !Task.isCancelled else { return }
                await reload()
                guard !Task.isCancelled else { return }
                if signedIn.id != activeID {
                    activeID = signedIn.id
                } else if signedIn.permitsPlan {
                    await checkModels(signedIn, reportsSuccess: false)
                }
                guard !Task.isCancelled else { return }
                if signedIn.permitsPlan {
                    let key = OpenAIAuthentication.welcomedPreference(for: signedIn.id)
                    if !UserDefaults.standard.bool(forKey: key) {
                        UserDefaults.standard.set(true, forKey: key)
                        state.welcome = true
                    }
                }
            } catch {
                if !Task.isCancelled { report(error) }
            }
        }
    }

    private func signOut(_ account: ChatGPTAccount) {
        run {
            do {
                let revoked = try await ChatGPTSessions.shared.signOut(accountID: account.id)
                guard !Task.isCancelled else { return }
                state.catalog = nil
                await reload()
                state.feedback = revoked
                    ? Feedback(message: words("Signed out of ChatGPT on this Mac.", "已在这台 Mac 上退出 ChatGPT。"), failed: false)
                    : Feedback(message: words("Signed out on this Mac. Remote revocation couldn’t be confirmed. Disconnect mdPress in ChatGPT Settings.",
                                              "已在本机退出登录，未能确认远程撤销。可在 ChatGPT 设置中断开与 mdPress 的连接。"),
                               failed: true)
            } catch {
                if !Task.isCancelled { report(error) }
            }
        }
    }

    private func checkModels(_ account: ChatGPTAccount, reportsSuccess: Bool) async {
        let check = UUID()
        state.modelCheck = check
        defer { if state.modelCheck == check { state.modelCheck = nil } }
        do {
            let result = try await ChatGPTSessions.shared.models(accountID: account.id)
            guard !Task.isCancelled, activeID == account.id else { return }
            state.catalog = Catalog(account: account.id, models: result)
            let key = OpenAIAuthentication.modelPreference(for: account.id)
            let current = UserDefaults.standard.string(forKey: key)
            if !result.contains(where: { $0.slug == current }) {
                UserDefaults.standard.set(result.first?.slug, forKey: key)
            }
            if result.isEmpty {
                state.feedback = Feedback(message: words("This account has no available models.", "此账号没有可用模型。"), failed: true)
            } else if reportsSuccess {
                state.feedback = Feedback(message: words("Connected. Available models refreshed.", "连接成功，已刷新可用模型。"), failed: false)
            }
        } catch {
            guard !Task.isCancelled, activeID == account.id else { return }
            report(error)
            await reload()
        }
    }

    private func run(_ work: @escaping @MainActor () async -> Void) {
        guard state.operation == nil else { return }
        state.feedback = nil
        state.operation = Task {
            await work()
            if !Task.isCancelled { state.operation = nil }
        }
    }

    private func cancel() {
        state.operation?.cancel()
        state.operation = nil
    }

    private func report(_ error: Error) {
        state.feedback = Feedback(message: error.localizedDescription, failed: true)
    }
}

private struct ChatGPTModelPicker: View {
    @AppStorage private var model: String
    let models: [ChatGPTModel]

    init(accountID: String, models: [ChatGPTModel]) {
        _model = AppStorage(wrappedValue: "", OpenAIAuthentication.modelPreference(for: accountID))
        self.models = models
    }

    var body: some View {
        Picker(words("ChatGPT Model", "ChatGPT 模型"), selection: $model) {
            ForEach(models) { Text($0.displayName).tag($0.slug) }
        }
    }
}
