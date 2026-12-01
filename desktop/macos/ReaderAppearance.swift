import SwiftUI

enum ReaderAppearance: String, CaseIterable {
    static let preference = "readerAppearance"
    case system, light, dark

    var title: String {
        switch self {
        case .system: words("Follow System", "跟随系统")
        case .light: words("Light", "浅色")
        case .dark: words("Dark", "深色")
        }
    }

    var colorScheme: ColorScheme? {
        switch self {
        case .system: nil
        case .light: .light
        case .dark: .dark
        }
    }
}

enum ReaderAccent: String, CaseIterable {
    static let preference = "readerAccent"
    case book, indigo, pine, ochre

    var title: String {
        switch self {
        case .book: words("From the Book", "随书稿")
        case .indigo: words("Indigo", "靛蓝")
        case .pine: words("Pine Green", "松绿")
        case .ochre: words("Warm Ochre", "暖棕")
        }
    }

    private var palette: (light: UInt32, dark: UInt32)? {
        switch self {
        case .book: nil
        case .indigo: (0x514382, 0xC9BDF4)
        case .pine: (0x236449, 0xA4DBBC)
        case .ochre: (0x82532D, 0xEBC598)
        }
    }

    func tint(in scheme: ColorScheme) -> Color {
        let rgb = scheme == .dark ? (palette?.dark ?? 0x89B4FA) : (palette?.light ?? 0x295CA6)
        return Color(red: Double((rgb >> 16) & 0xff) / 255,
                     green: Double((rgb >> 8) & 0xff) / 255,
                     blue: Double(rgb & 0xff) / 255)
    }

    var pageStyles: String {
        guard let palette else {
            return """
                root.removeAttribute('data-reader-accent');
                root.style.removeProperty('--reader-accent-light');
                root.style.removeProperty('--reader-accent-dark');
                """
        }
        let light = String(format: "#%06X", palette.light)
        let dark = String(format: "#%06X", palette.dark)
        return """
            root.style.setProperty('--reader-accent-light', '\(light)');
            root.style.setProperty('--reader-accent-dark', '\(dark)');
            root.setAttribute('data-reader-accent', '');
            """
    }
}
