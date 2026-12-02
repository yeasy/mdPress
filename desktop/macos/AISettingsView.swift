import SwiftUI

@MainActor
struct AISettingsView: View {
    @AppStorage("aiProvider") private var provider: AIProvider = .openAI
    @AppStorage("aiCustomBaseURL") private var savedAddress = ""
    @AppStorage(OpenAIAuthentication.preference) private var openAIAuthentication: OpenAIAuthentication = .apiKey
    @AppStorage(OpenRouterAuthentication.preference) private var openRouterAuthentication: OpenRouterAuthentication = .apiKey
    @AppStorage(ProviderAccountConnection.preference(for: .anthropic)) private var usesClaudeAccount = false
    @AppStorage(ProviderAccountConnection.preference(for: .gemini)) private var usesGeminiAccount = false
    @FocusState private var editingAddress: Bool
    @StateObject private var state = Inputs()

    private final class Inputs: ObservableObject {
        @Published var customAddress = ""
        @Published var keyDraft = ""
        @Published var hasSavedKey = false
        @Published var feedback: Feedback?
        @Published var testTask: Task<Void, Never>?
        @Published var models: [String] = []
        @Published var modelQuery = ""
        @Published var showsModels = false
    }

    private struct Feedback {
        let message: String
        let isError: Bool
    }

    private var baseURL: URL? {
        try? connection().resolvedBaseURL()
    }

    private var enteredKey: String { state.keyDraft.trimmingCharacters(in: .whitespacesAndNewlines) }
    private var usesChatGPTPlan: Bool { provider == .openAI && openAIAuthentication == .chatGPT }
    private var usesOpenRouterBrowser: Bool { provider == .openRouter && openRouterAuthentication == .browser }
    private var usesPlatformAccount: Bool {
        (provider == .anthropic && usesClaudeAccount) || (provider == .gemini && usesGeminiAccount)
    }
    private var usesAPIKey: Bool { !usesChatGPTPlan && !usesPlatformAccount && !usesOpenRouterBrowser }

    var body: some View {
        Group {
            providerSection
            authenticationSection
            if usesAPIKey { connectionSection }
        }
    }

    private var providerSection: some View {
        Section(words("Provider", "供应商")) {
            Picker(words("AI Provider", "AI 供应商"), selection: providerSelection) {
                Section(words("Cloud", "云端")) {
                    ForEach(AIProvider.allCases.filter(\.requiresAPIKey)) { choice in
                        Text(choice.title).tag(choice)
                    }
                }
                Section(words("On This Mac", "本机")) {
                    ForEach([AIProvider.ollama, .lmStudio]) { choice in
                        Text(choice.title).tag(choice)
                    }
                }
                Text(AIProvider.custom.title).tag(AIProvider.custom)
            }
            if provider == .custom {
                TextField(words("API Base URL", "API 基础地址"), text: addressInput,
                          prompt: Text("https://example.com/v1"))
                    .focused($editingAddress)
                    .onSubmit { _ = saveAddress(reportInvalid: true) }
                Text(words("Use HTTPS or a local HTTP address.", "使用 HTTPS 或本机 HTTP 地址。"))
                    .font(.callout)
                    .foregroundStyle(.secondary)
            } else if let baseURL {
                LabeledContent(words("API Base URL", "API 基础地址")) {
                    Text(baseURL.absoluteString)
                        .foregroundStyle(.secondary)
                        .textSelection(.enabled)
                }
            }
            if !usesChatGPTPlan && !usesOpenRouterBrowser { AIModelField(provider: provider).id(provider) }
        }
        .onAppear { state.customAddress = savedAddress }
        .onDisappear {
            cancelTest()
            _ = saveAddress()
            state.keyDraft = ""
            state.feedback = nil
        }
        .onChange(of: editingAddress) { focused in
            if !focused { _ = saveAddress(reportInvalid: true) }
        }
        .onChange(of: usesAPIKey) { _ in resetCredentials() }
        .task(id: [provider.rawValue, state.customAddress, String(usesAPIKey)]) {
            guard usesAPIKey, let baseURL else { return }
            if provider == .custom {
                try? await Task.sleep(nanoseconds: 200_000_000)
            }
            guard !Task.isCancelled else { return }
            do {
                state.hasSavedKey = try AIKeychain.key(for: provider, baseURL: baseURL) != nil
            } catch {
                showError(error)
            }
        }
    }

    private var authenticationSection: some View {
        Section(words("Authentication", "身份验证")) {
            if provider == .openAI {
                Picker(words("Connect with", "连接方式"), selection: $openAIAuthentication) {
                    Text(words("API Key", "API 密钥")).tag(OpenAIAuthentication.apiKey)
                    Text(words("ChatGPT Plan", "ChatGPT 套餐")).tag(OpenAIAuthentication.chatGPT)
                }
                .pickerStyle(.segmented)
                if usesChatGPTPlan { ChatGPTSettings() }
                else { apiKeyControls }
            } else if provider == .openRouter {
                Picker(words("Connect with", "连接方式"), selection: $openRouterAuthentication) {
                    Text(words("API Key", "API 密钥")).tag(OpenRouterAuthentication.apiKey)
                    Text(words("Browser Sign-In", "浏览器登录")).tag(OpenRouterAuthentication.browser)
                }
                .pickerStyle(.segmented)
                if usesOpenRouterBrowser { OpenRouterSettings() }
                else { apiKeyControls }
            } else if provider == .anthropic || provider == .gemini {
                ProviderAccountSettings(provider: provider) { apiKeyControls }.id(provider)
            } else {
                apiKeyControls
            }
        }
    }

    private var apiKeyControls: some View {
        Group {
            SecureField(words("API Key", "API 密钥"), text: keyInput, prompt: Text(keyPlaceholder))
            HStack(spacing: 12) {
                if let portal = provider.keyPortal {
                    Link(words("Get an API Key", "获取 API 密钥"), destination: portal)
                }
                Spacer(minLength: 0)
                if state.hasSavedKey {
                    Button(words("Remove Saved Key", "移除已存密钥"), action: removeKey)
                }
                Button(words("Save Key", "保存密钥"), action: saveKey)
                    .disabled(enteredKey.isEmpty || baseURL == nil)
            }
        }
    }

    private var connectionSection: some View {
        Section(words("Connection", "连接")) {
            HStack(spacing: 10) {
                Text(provider == .zhipu ? words("Send a short test to the selected model.", "向所选模型发送一条简短的测试消息。")
                    : words("Check access to the provider’s models.", "检查是否能访问供应商的模型列表。"))
                    .font(.callout)
                    .foregroundStyle(.secondary)
                Spacer(minLength: 0)
                if state.testTask != nil {
                    ProgressView()
                        .controlSize(.small)
                        .accessibilityLabel(words("Testing Connection", "正在测试连接"))
                    Button(words("Cancel", "取消"), action: cancelTest)
                } else {
                    Button(words("Test Connection", "测试连接"), action: testConnection)
                        .buttonStyle(.borderedProminent)
                        .disabled(baseURL == nil || (provider.requiresAPIKey && enteredKey.isEmpty && !state.hasSavedKey))
                }
            }
            if let feedback = state.feedback {
                Label(feedback.message, systemImage: feedback.isError ? "exclamationmark.circle" : "checkmark.circle")
                    .font(.callout)
                    .foregroundStyle(feedback.isError ? Color.primary : Color.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if !state.models.isEmpty && provider != .zhipu {
                Button(words("Choose Model…", "选择模型…")) {
                    state.modelQuery = ""
                    state.showsModels = true
                }
                .popover(isPresented: $state.showsModels) { modelList }
            }
        }
    }

    private var modelList: some View {
        AIModelList(models: state.models, query: $state.modelQuery) { name in
            UserDefaults.standard.set(name, forKey: provider.modelPreference)
            state.showsModels = false
        }
    }

    private var keyPlaceholder: String {
        if state.hasSavedKey { return words("Saved in Keychain", "已存入钥匙串") }
        return provider.requiresAPIKey ? words("Enter API Key", "输入 API 密钥") : words("Optional", "选填")
    }

    private var providerSelection: Binding<AIProvider> {
        Binding(get: { provider }, set: { choice in
            guard provider != choice else { return }
            _ = saveAddress()
            resetCredentials()
            provider = choice
        })
    }

    private var addressInput: Binding<String> {
        Binding(get: { state.customAddress }, set: { changeAddress($0) })
    }

    private var keyInput: Binding<String> {
        Binding(get: { state.keyDraft }, set: { value in
            cancelTest()
            state.feedback = nil
            state.keyDraft = value
        })
    }

    private func changeAddress(_ value: String) {
        guard state.customAddress != value else { return }
        resetCredentials()
        state.customAddress = value
    }

    private func connection(apiKey: String = "") -> AIConnection {
        AIConnection(provider: provider, address: state.customAddress, apiKey: apiKey)
    }

    private func saveAddress(reportInvalid: Bool = false) -> Bool {
        guard provider == .custom else { return true }
        if state.customAddress.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            savedAddress = ""
            return false
        }
        do {
            savedAddress = try connection().resolvedBaseURL().absoluteString
            return true
        } catch {
            if reportInvalid { showError(error) }
            return false
        }
    }

    private func resetCredentials() {
        cancelTest()
        state.models = []
        state.showsModels = false
        state.hasSavedKey = false
        state.keyDraft = ""
        state.feedback = nil
    }

    private func saveKey() {
        guard !enteredKey.isEmpty, saveAddress() else { return }
        cancelTest()
        do {
            let key = enteredKey
            let baseURL = try connection(apiKey: key).resolvedBaseURL()
            try AIKeychain.save(key, for: provider, baseURL: baseURL)
            state.hasSavedKey = true
            state.keyDraft = ""
            state.feedback = Feedback(message: words("API key saved to Keychain.", "API 密钥已存入钥匙串。"), isError: false)
        } catch {
            showError(error)
        }
    }

    private func removeKey() {
        guard saveAddress(), let baseURL else { return }
        cancelTest()
        do {
            try AIKeychain.remove(for: provider, baseURL: baseURL)
            state.hasSavedKey = false
            state.feedback = Feedback(message: words("Saved API key removed.", "已移除保存的 API 密钥。"), isError: false)
        } catch {
            showError(error)
        }
    }

    private func testConnection() {
        guard saveAddress(), let baseURL else { return }
        let key: String
        do {
            key = enteredKey.isEmpty ? try AIKeychain.key(for: provider, baseURL: baseURL) ?? "" : enteredKey
        } catch {
            showError(error)
            return
        }
        let check = connection(apiKey: key)
        let model = UserDefaults.standard.string(forKey: provider.modelPreference)?.trimmingCharacters(in: .whitespacesAndNewlines)
        state.feedback = nil
        state.models = []
        state.testTask = Task {
            do {
                let models = try await check.test(model: model?.isEmpty == false ? model : nil)
                guard !Task.isCancelled else { return }
                state.models = models.sorted()
                let count = models.count
                let message = count == 1 ? words("Connected. Found 1 model.", "连接成功，找到 1 个模型。")
                    : words("Connected. Found \(count) models.", "连接成功，找到 \(count) 个模型。")
                state.feedback = Feedback(message: message, isError: false)
            } catch {
                guard !Task.isCancelled else { return }
                showError(error)
            }
            state.testTask = nil
        }
    }

    private func cancelTest() {
        state.testTask?.cancel()
        state.testTask = nil
    }

    private func showError(_ error: Error) {
        state.feedback = Feedback(message: error.localizedDescription, isError: true)
    }
}

struct AIModelList: View {
    let models: [String]
    @Binding var query: String
    let select: (String) -> Void

    var body: some View {
        let term = query.trimmingCharacters(in: .whitespacesAndNewlines)
        let matching = models.filter { term.isEmpty || $0.localizedStandardContains(term) }
        VStack(spacing: 8) {
            TextField(words("Find a model", "搜索模型"), text: $query)
                .textFieldStyle(.roundedBorder)
            if matching.isEmpty {
                Text(words("No matching models", "没有匹配的模型"))
                    .foregroundStyle(.secondary)
                    .frame(maxHeight: .infinity)
            } else {
                List(matching, id: \.self) { name in
                    Button { select(name) } label: {
                        Text(name).lineLimit(1).truncationMode(.middle)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        .padding(12)
        .frame(width: 325, height: 280)
    }
}

private struct AIModelField: View {
    @AppStorage private var model: String
    private let defaultModel: String

    init(provider: AIProvider) {
        _model = AppStorage(wrappedValue: "", provider.modelPreference)
        defaultModel = provider.defaultModel
    }

    var body: some View {
        TextField(words("Text Model ID", "文本模型 ID"), text: $model,
                  prompt: Text(defaultModel.isEmpty ? words("Enter a model ID", "输入模型 ID") : defaultModel))
    }
}

struct AISettingsSheet: View {
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(words("AI Settings", "AI 设置"))
                .font(.title2.weight(.semibold))
                .accessibilityAddTraits(.isHeader)
                .padding(.horizontal, 20)
                .padding(.top, 16)
            Form { AISettingsView() }.formStyle(.grouped)
            Divider()
            HStack {
                Spacer()
                Button(words("Done", "完成")) { dismiss() }
                    .buttonStyle(.borderedProminent)
                    .keyboardShortcut(.defaultAction)
            }
            .padding(14)
        }
        .frame(width: 560, height: 540)
        .background(Color(nsColor: .windowBackgroundColor))
    }
}
