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

    // The shelf: warm paper by day, the color of a dark page by night.
    static let shelfGround: (light: UInt32, dark: UInt32) = (0xF7F4ED, 0x17202B)
    static let shelfBand: (light: UInt32, dark: UInt32) = (0xEFEAE0, 0x1E2936)
    static let shelfField: (light: UInt32, dark: UInt32) = (0xEBE5D9, 0x223040)
    static let shelfInk: (light: UInt32, dark: UInt32) = (0x2E2A26, 0xD9E1EA)
    static let shelfMuted: (light: UInt32, dark: UInt32) = (0x6B6358, 0x9FADBC)
    static let shelfLine: (light: UInt32, dark: UInt32) = (0xE2DBCD, 0x2C3947)
    static let shelfTrack: (light: UInt32, dark: UInt32) = (0xDCD4C4, 0x35445A)
    /// The binding of a book whose colors are not known.
    static let shelfCloth = (base: UInt32(0x3D4654), edge: UInt32(0x2E3541), ink: UInt32(0xEFF1F4))
    /// The same ground where the reader chose the soft green page.
    static let shelfGreen = (ground: UInt32(0xEAF0DF), band: UInt32(0xE0E8D2), field: UInt32(0xD9E2CA),
                             line: UInt32(0xD3DCC3), track: UInt32(0xC9D4B8))

    /// The title of a book as in print: New York, with Songti for Chinese. Each
    /// is set by itself, since a font that stands in for another spaces
    /// Chinese punctuation wrongly.
    static func serif(_ title: String, _ size: CGFloat) -> Text {
        var text = AttributedString()
        var start = title.startIndex
        func isChinese(_ character: Character) -> Bool {
            character.unicodeScalars.first.map { (0x2E80...0x9FFF).contains($0.value) || (0xF900...0xFAFF).contains($0.value)
                || (0xFF00...0xFFEF).contains($0.value) || $0.value >= 0x20000 } == true
        }
        // An invisible Chinese character gives every title lines of one height.
        if !title.contains(where: isChinese) {
            text = AttributedString("\u{200B}")
            text.font = .custom("STSongti-SC-Bold", fixedSize: size)
        }
        while start < title.endIndex {
            let chinese = isChinese(title[start])
            let end = title[start...].firstIndex { isChinese($0) != chinese } ?? title.endIndex
            var run = AttributedString(title[start..<end])
            run.font = chinese ? .custom("STSongti-SC-Bold", fixedSize: size) : .system(size: size, weight: .semibold, design: .serif)
            text += run
            start = end
        }
        return Text(text)
    }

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
