import Foundation

enum ReaderStartupBehavior: String, CaseIterable {
    static let preference = "readerStartupBehavior"

    case resumeLastDocument
    case blankTab
    case ask

    static func current(defaults: UserDefaults = .standard) -> Self {
        if let value = defaults.string(forKey: preference), let behavior = Self(rawValue: value) {
            return behavior
        }
        let previouslyResumed = defaults.object(forKey: "resumeLastBook") as? Bool ?? true
        return previouslyResumed ? .resumeLastDocument : .blankTab
    }

    var title: String {
        switch self {
        case .resumeLastDocument: words("Reopen Last Document", "恢复上次打开的文档")
        case .blankTab: words("Open a Blank Tab", "打开空白标签页")
        case .ask: words("Ask on Startup", "启动时询问")
        }
    }
}
