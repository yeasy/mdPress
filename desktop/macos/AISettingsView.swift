import SwiftUI

@MainActor
struct AISettingsView: View {
    @AppStorage("aiProvider") private var provider: AIProvider = .openAI
    @AppStorage("aiCustomBaseURL") private var savedAddress = ""
    @FocusState private var editingAddress: Bool
    @StateObject private var state = Inputs()

    private final class Inputs: ObservableObject {
        @Published var customAddress = ""
        @Published var keyDraft = ""
        @Published var hasSavedKey = false
        @Published var feedback: Feedback?
        @Published var testTask: Task<Void, Never>?
    }

    private struct Feedback {
        let message: String
        let isError: Bool
    }

    private var baseURL: URL? {
        try? connection().resolvedBaseURL()
    }

    private var enteredKey: String { state.keyDraft.trimmingCharacters(in: .whitespacesAndNewlines) }

    var body: some View {
        Group {
            providerSection
            authenticationSection
            connectionSection
        }
    }

    private var providerSection: some View {
        Section(words("Provider", "供应商")) {
            Picker(words("AI Provider", "AI 供应商"), selection: providerSelection) {
                ForEach(AIProvider.allCases) { choice in
                    Text(choice.title).tag(choice)
                }
            }
            if provider == .custom {
                TextField(words("API Base URL", "API 基础地址"), text: addressInput,
                          prompt: Text("https://example.com/v1"))
                    .focused($editingAddress)
                    .onSubmit { _ = saveAddress(reportInvalid: true) }
                HStack(spacing: 12) {
                    Text(words("Use HTTPS or a local HTTP address.", "使用 HTTPS 或本机 HTTP 地址。"))
                        .font(.callout)
                        .foregroundStyle(.secondary)
                    Spacer(minLength: 0)
                    Button(words("Use Local Ollama", "使用本机 Ollama")) {
                        changeAddress("http://localhost:11434/v1")
                        _ = saveAddress()
                    }
                }
            } else if let baseURL {
                LabeledContent(words("API Base URL", "API 基础地址")) {
                    Text(baseURL.absoluteString)
                        .foregroundStyle(.secondary)
                        .textSelection(.enabled)
                }
            }
            AIModelField(provider: provider).id(provider)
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
        .task(id: [provider.rawValue, state.customAddress]) {
            guard let baseURL else { return }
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
                Text(words("Check access to the provider’s models.", "检查是否能访问供应商的模型列表。"))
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
                        .disabled(baseURL == nil || (provider != .custom && enteredKey.isEmpty && !state.hasSavedKey))
                }
            }
            if let feedback = state.feedback {
                Label(feedback.message, systemImage: feedback.isError ? "exclamationmark.circle" : "checkmark.circle")
                    .font(.callout)
                    .foregroundStyle(feedback.isError ? Color.primary : Color.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    private var keyPlaceholder: String {
        if state.hasSavedKey { return words("Saved in Keychain", "已存入钥匙串") }
        return provider == .custom ? words("Optional", "选填") : words("Enter API Key", "输入 API 密钥")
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
        state.feedback = nil
        state.testTask = Task {
            do {
                let models = try await check.test()
                guard !Task.isCancelled else { return }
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
