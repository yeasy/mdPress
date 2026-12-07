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
        @Published var modelsLoading: UUID?
        @Published var modelsNote: String?
        var modelsTask: Task<Void, Never>?
    }

    /// Model lists already fetched in this run, by provider and address, so reopening
    /// settings or switching back to a provider shows its models at once.
    private static var listedModels: [String: [String]] = [:]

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
            if usesAPIKey {
                modelSection
                connectionSection
            }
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
        }
        .onAppear { state.customAddress = savedAddress }
        .onDisappear {
            cancelTest()
            cancelModels()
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
            // Local servers need no key; a custom address lists its models once a key is saved.
            if state.hasSavedKey || provider == .ollama || provider == .lmStudio { loadModels() }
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

    private var modelSection: some View {
        Section(words("Model", "模型")) {
            AIModelPicker(provider: provider, models: state.models, loading: state.modelsLoading != nil,
                          note: state.modelsNote)
                .id(provider)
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
                ConnectionResult(message: feedback.message, isError: feedback.isError)
            }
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
        cancelModels()
        state.models = []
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
            Self.listedModels[Self.route(provider, baseURL)] = nil
            loadModels()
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
            Self.listedModels[Self.route(provider, baseURL)] = nil
            if provider.requiresAPIKey || provider == .custom {
                cancelModels()
                state.models = []
            }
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
                if provider != .zhipu {
                    cancelModels()
                    Self.listedModels[Self.route(provider, baseURL)] = models.sorted()
                    showModels(models.sorted())
                }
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

    /// Fetches the provider's models for the picker, quietly: a failure leaves a note
    /// beside the picker, which still offers the default and a typed ID.
    private func loadModels() {
        // Zhipu has no model listing; its connection test sends a short request instead.
        guard provider != .zhipu, let baseURL else { return }
        let route = Self.route(provider, baseURL)
        if let listed = Self.listedModels[route] {
            showModels(listed)
            return
        }
        let key: String
        do {
            key = try AIKeychain.key(for: provider, baseURL: baseURL) ?? ""
        } catch {
            state.modelsNote = error.localizedDescription
            return
        }
        let check = connection(apiKey: key)
        cancelModels()
        let load = UUID()
        state.modelsLoading = load
        state.modelsNote = nil
        state.modelsTask = Task {
            defer { if state.modelsLoading == load { state.modelsLoading = nil } }
            do {
                let models = try await check.test().sorted()
                guard !Task.isCancelled else { return }
                Self.listedModels[route] = models
                showModels(models)
            } catch {
                guard !Task.isCancelled else { return }
                state.modelsNote = words("Couldn’t list models: \(error.localizedDescription)",
                                         "无法获取模型列表：\(error.localizedDescription)")
            }
        }
    }

    private func showModels(_ models: [String]) {
        state.models = models
        state.modelsNote = nil
        // A model on this Mac costs nothing to try: start with the first one rather than ask.
        let preference = provider.modelPreference
        let chosen = UserDefaults.standard.string(forKey: preference)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if (provider == .ollama || provider == .lmStudio) && chosen.isEmpty,
           let first = AIModelPicker.textModels(models).first {
            UserDefaults.standard.set(first, forKey: preference)
        }
    }

    private func cancelModels() {
        state.modelsTask?.cancel()
        state.modelsTask = nil
        state.modelsLoading = nil
    }

    private static func route(_ provider: AIProvider, _ baseURL: URL) -> String {
        "\(provider.rawValue) \(baseURL.absoluteString)"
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
    /// The provider's recommended model, offered first as "Default"; empty when there is none.
    var defaultModel = ""
    /// The stored choice, marked in the list; empty means the default.
    var selection: String?
    /// Validates an ID typed in the search field so it can be used as is; nil offers no such row.
    var customModel: ((String) -> String?)?
    let select: (String) -> Void

    var body: some View {
        let term = query.trimmingCharacters(in: .whitespacesAndNewlines)
        let matching = models.filter { term.isEmpty || $0.localizedStandardContains(term) }
        let showsDefault = !defaultModel.isEmpty && (term.isEmpty || defaultModel.localizedStandardContains(term))
        let typed = term.isEmpty || models.contains(term) || term == defaultModel ? nil : customModel?(term)
        VStack(spacing: 8) {
            TextField(customModel == nil ? words("Find a model", "搜索模型") : words("Find or enter a model ID", "搜索或输入模型 ID"),
                      text: $query)
                .textFieldStyle(.roundedBorder)
                .onSubmit {
                    if let typed { select(typed) } else if matching.count == 1 { select(matching[0]) }
                }
            if matching.isEmpty && !showsDefault && typed == nil {
                Text(models.isEmpty && customModel != nil ? words("Enter a model ID", "请输入模型 ID")
                     : words("No matching models", "没有匹配的模型"))
                    .foregroundStyle(.secondary)
                    .frame(maxHeight: .infinity)
            } else {
                List {
                    if showsDefault {
                        row(words("Default (Recommended)", "默认（推荐）"), detail: defaultModel, chosen: selection == "") {
                            select("")
                        }
                    }
                    if let typed {
                        row(words("Use “\(typed)”", "使用“\(typed)”"), chosen: false) { select(typed) }
                    }
                    ForEach(matching, id: \.self) { name in
                        row(name, chosen: selection == name) { select(name) }
                    }
                }
            }
        }
        .padding(12)
        .frame(width: 325, height: 280)
    }

    private func row(_ title: String, detail: String? = nil, chosen: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 6) {
                Image(systemName: "checkmark").opacity(chosen ? 1 : 0).accessibilityHidden(true)
                Text(title).lineLimit(1).truncationMode(.middle)
                if let detail {
                    Text(detail).foregroundStyle(.secondary).lineLimit(1).truncationMode(.middle)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(chosen ? .isSelected : [])
    }
}

/// The text model for a provider: its default unless the writer picks one, from the
/// listed models or by typing an ID. An empty stored value follows the default, so a
/// newer default in a later release reaches writers who never chose.
struct AIModelPicker: View {
    let provider: AIProvider
    let models: [String]
    var loading = false
    var note: String?
    @AppStorage private var model: String
    @State private var showsList = false
    @State private var query = ""

    init(provider: AIProvider, models: [String], loading: Bool = false, note: String? = nil) {
        self.provider = provider
        self.models = models
        self.loading = loading
        self.note = note
        _model = AppStorage(wrappedValue: "", provider.modelPreference)
    }

    private var chosen: String { model.trimmingCharacters(in: .whitespacesAndNewlines) }

    private var title: String {
        if !chosen.isEmpty { return chosen }
        return provider.defaultModel.isEmpty ? words("Choose a model", "请选择模型")
            : words("Default · \(provider.defaultModel)", "默认 · \(provider.defaultModel)")
    }

    var body: some View {
        LabeledContent(words("Text Model", "文本模型")) {
            HStack(spacing: 8) {
                if loading {
                    ProgressView()
                        .controlSize(.small)
                        .accessibilityLabel(words("Loading models", "正在获取模型列表"))
                }
                Button {
                    query = ""
                    showsList = true
                } label: {
                    HStack(spacing: 4) {
                        Text(title).lineLimit(1).truncationMode(.middle)
                        Image(systemName: "chevron.up.chevron.down").imageScale(.small).accessibilityHidden(true)
                    }
                }
                .help(chosen.isEmpty ? provider.defaultModel : chosen)
                .popover(isPresented: $showsList, arrowEdge: .bottom) {
                    AIModelList(models: Self.textModels(models), query: $query, defaultModel: provider.defaultModel,
                                selection: chosen, customModel: { try? AIConnection.modelIdentifier($0, for: provider) }) { name in
                        model = name
                        showsList = false
                    }
                }
            }
        }
        if let note {
            Text(note)
                .font(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        } else if chosen.isEmpty && provider.defaultModel.isEmpty && !loading && models.isEmpty {
            Text(words("Choose a model or enter its ID.", "请选择模型，或输入模型 ID。"))
                .font(.callout)
                .foregroundStyle(.secondary)
        }
    }

    /// Hides models that do not write text, such as embedding, speech and image models.
    /// A hidden model still works when its ID is typed.
    static func textModels(_ models: [String]) -> [String] {
        let others = ["embed", "rerank", "moderation", "whisper", "transcribe", "tts", "speech", "audio",
                      "realtime", "dall-e", "image", "imagen", "veo", "sora"]
        return models.filter { name in
            let lowered = name.lowercased()
            return !others.contains { lowered.contains($0) }
        }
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

/// How a connection test went: a green check when it worked, a red mark when it didn't.
struct ConnectionResult: View {
    let message: String
    let isError: Bool

    var body: some View {
        Label {
            Text(message).foregroundStyle(isError ? Color.red : Color.secondary)
        } icon: {
            Image(systemName: isError ? "exclamationmark.circle.fill" : "checkmark.circle.fill")
                .foregroundStyle(isError ? Color.red : Color.green)
        }
        .font(.callout)
        .fixedSize(horizontal: false, vertical: true)
    }
}
