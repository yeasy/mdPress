import SwiftUI

/// The app's share of the one definition in internal/webassets/look.css. A
/// style test holds the two together and refuses other text sizes, corners and
/// durations in the app's views. Text that follows the system's own styles
/// (`.callout`, `.caption`) keeps them.
enum ReaderLook {
    // Text sizes, in points. The smallest is not for reading: it is for
    // chevrons, close marks and the numbers inside a diagram.
    static let size9: CGFloat = 9
    static let size12: CGFloat = 12
    static let size13: CGFloat = 13
    static let size14: CGFloat = 14
    static let size16: CGFloat = 16
    static let size19: CGFloat = 19
    static let size22: CGFloat = 22
    static let size32: CGFloat = 32

    /// Tags, keys and checkboxes.
    static let cornerSmall: CGFloat = 4
    /// Buttons and rows.
    static let cornerMedium: CGFloat = 8
    /// Panels, menus and cards.
    static let cornerLarge: CGFloat = 12

    /// An answer to the pointer.
    static let quick = Animation.easeOut(duration: 0.12)
    /// Something opening or closing. A view that takes another's place does
    /// not animate at all.
    static let slow = Animation.easeOut(duration: 0.2)

    static let link: (light: UInt32, dark: UInt32) = (0x2B5388, 0x9DC4F7)

    // For styles put into pages that may not be mdPress's own, which lack the
    // names. The page's color comes first.
    static let markCSS = "color: var(--reader-mark-ink, #493b12); background-color: var(--reader-mark, #ffedac);"
    static let findCSS = "color: var(--reader-on-find, #263342); background-color: var(--reader-find-now, var(--reader-find, #ffe18b));"
    static let badCSS = "color: var(--reader-bad, #a72d38);"

    /// Reflowable documents without their own page colors.
    static let darkChapter = "html { color-scheme: dark; color: #d9e1ea; background: #17202b; }"
    static let warmChapter = "html { color-scheme: light; color: #2d352a; background: #eaf0df; }"
    static let lightChapter = "html { color-scheme: light; color: #263342; background: #ffffff; }"
}
