import SwiftUI

func words(_ english: String, _ chinese: String) -> String {
    InterfaceLanguage.usesChinese ? chinese : english
}

enum InterfaceLanguage: String, CaseIterable {
    case system
    case english = "en"
    case simplifiedChinese = "zh-Hans"

    // Match the language macOS selected for the app's native menu at launch.
    static let usesChinese = {
        let localization = Bundle.main.preferredLocalizations.first ?? Locale.preferredLanguages.first
        return localization?.hasPrefix("zh") == true
    }()

    var title: String {
        switch self {
        case .system: words("Follow System", "跟随系统")
        case .english: "English"
        case .simplifiedChinese: "简体中文"
        }
    }

    func applyAfterRelaunch() {
        // Standard defaults writes to this app's own preferences domain.
        let defaults = UserDefaults.standard
        if self == .system {
            defaults.removeObject(forKey: "AppleLanguages")
        } else {
            defaults.set([rawValue], forKey: "AppleLanguages")
        }
    }
}

struct LanguageSettingsRow: View {
    @AppStorage("interfaceLanguage") private var language: InterfaceLanguage = .system

    var body: some View {
        Picker(words("Interface Language", "界面语言"), selection: selection) {
            ForEach(InterfaceLanguage.allCases, id: \.self) { option in
                Text(option.title).tag(option)
            }
        }
        Text(words("Quit and reopen mdPress to apply a language change.", "退出并重新打开 mdPress 后，界面语言设置生效。"))
            .font(.caption)
            .foregroundStyle(.secondary)
    }

    private var selection: Binding<InterfaceLanguage> {
        Binding(get: { language }, set: { updated in
            updated.applyAfterRelaunch()
            language = updated
        })
    }
}
