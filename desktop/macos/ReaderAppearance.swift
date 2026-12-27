import AppKit
import SwiftUI
import WebKit

enum ReaderAppearance: String, CaseIterable {
    static let preference = "readerAppearance"
    case system, light, warm, dark

    var title: String {
        switch self {
        case .system: words("Follow System", "跟随系统")
        case .light: words("Light", "浅色")
        case .warm: words("Soft Green", "护眼")
        case .dark: words("Dark", "深色")
        }
    }

    var colorScheme: ColorScheme? {
        switch self {
        case .system: nil
        case .light, .warm: .light
        case .dark: .dark
        }
    }
}

enum ReaderPageLayout {
    /// Shows a chapter as two facing pages where the window is wide enough.
    static let twoPagesPreference = "readerTwoPages"
    /// Whether the reader was told that two pages have room, which happens once.
    static let twoPagesHintPreference = "readerTwoPagesHintShown"
}

struct ReaderTypography: Equatable {
    static let defaultSize = 17
    static let defaultLineHeight = 1.8
    static let sizes = [12, 13, 14, 15, 16, 17, 18, 19, 20, 22, 24, 26, 28, 30, 32]
    static let lineHeights = [1.4, 1.6, 1.8, 2.0, 2.2]
    /// Chinese characters in a full line. Latin text, whose letters are
    /// narrower, is given lines in proportion: 58, 64 and 70 zeros wide.
    static let lineLengths = [40, 44, 48]
    static let defaultLineLength = 44

    let family: String
    let size: Int
    let lineHeight: Double
    var lineLength = defaultLineLength
    var editorScale = 1.0
    /// Enlarges the text of a book over the size in the settings.
    var textScale = 1.0
    var limitsLineLength = true

    @MainActor var font: NSFont {
        let size = CGFloat(size)
        guard !family.isEmpty else { return .systemFont(ofSize: size) }
        return NSFontManager.shared.font(withFamily: family, traits: [], weight: 5, size: size)
            ?? .systemFont(ofSize: size)
    }

    private var cssFamily: String {
        guard !family.isEmpty else { return "-apple-system, sans-serif" }
        // Encode a CSS string token so installed font names cannot alter the stylesheet.
        let escaped = family.unicodeScalars.map { "\\\(String($0.value, radix: 16)) " }.joined()
        return "\"\(escaped)\", -apple-system, sans-serif"
    }

    enum Page {
        case manuscript, liveMarkdown, document
    }

    private func css(for page: Page) -> String {
        let prose = "font-family: \(cssFamily); font-size: \(size)px; line-height: \(lineHeight);"
        switch page {
        case .manuscript:
            // The column stays as wide as it was and holds fewer characters.
            let size = Double(size) * textScale
            let measure = textScale == 1 ? lineLength : Int((Double(lineLength) / textScale).rounded(.down))
            return """
            html:has(> body[data-reading-preview]) { --reader-measure: \(measure); --reader-text: \(size)px; --text-scale: \(textScale); }
            body[data-reading-preview] :is(.content, .prose-ruler) { font-family: \(cssFamily); font-size: \(size)px; line-height: \(lineHeight); }
            body[data-reading-preview] .content > h1 { font-size: 2em; }
            body[data-reading-preview] .content > h2 { font-size: 1.4em; }
            """
        case .liveMarkdown:
            let column = limitsLineLength ? "max-width: calc(\(lineLength)em * var(--reader-character, 1) + 1px + 6rem);" : ""
            return """
            .cm-editor:not(.md-source) .cm-content {
              font-family: \(cssFamily); font-size: \(Double(size) * editorScale)px;
              line-height: \(lineHeight); \(column)
            }
            .prose-ruler { font: \(Double(size) * editorScale)px \(cssFamily); }
            .cm-editor.md-source .cm-content { font-size: \(14 * editorScale)px; }
            """
        case .document:
            return """
            body { \(prose) }
            body :is(p, li, dt, dd, blockquote, h1, h2, h3, h4, h5, h6) {
              font-family: \(cssFamily) !important;
            }
            body :is(p, li, dt, dd, blockquote) {
              font-size: \(size)px !important;
              line-height: \(lineHeight) !important;
            }
            """
        }
    }

    @MainActor
    func apply(to view: WKWebView, page: Page, world: WKContentWorld) {
        view.callAsyncJavaScript("""
            if (!document.head) return;
            const style = globalThis.__mdpressTypographySheet ??= document.createElement('style');
            // The page keeps its place between the two events.
            document.dispatchEvent(new Event("mdpress-typography-start"));
            if (style.textContent !== css) style.textContent = css;
            if (!style.isConnected) document.head.appendChild(style);
            document.dispatchEvent(new Event("mdpress-typography"));
            """, arguments: ["css": css(for: page)],
            in: nil, in: world, completionHandler: nil)
    }
}

/// WebKit scrolls to a native Find result once. In a local HTML document or
/// EPUB chapter the same selection can move several screens when text reflows.
@MainActor
enum ReaderFindPosition {
    static func clear(in view: WKWebView?) {
        view?.evaluateJavaScript("window.__mdpressFindPosition?.abort()", in: nil, in: .defaultClient)
    }

    static func follow(in view: WKWebView) {
        view.callAsyncJavaScript("""
            window.__mdpressFindPosition?.abort();
            const selected = getSelection();
            // WebKit has already matched accents, soft hyphens and spaces.
            // Keep its exact range until the reader selects something else.
            if (!selected.rangeCount || selected.isCollapsed) return;
            const match = selected.getRangeAt(0);
            const watcher = window.__mdpressFindPosition = new AbortController();
            const stop = () => watcher.abort();
            const current = () => selected.rangeCount && selected.getRangeAt(0) === match && !match.collapsed;
            const keep = event => {
                if (!current()) return stop();
                if (event?.cancelable) event.preventDefault();
                // A standalone book scrolls in its reading pane. Tables and
                // code can have a smaller horizontal scroller of their own.
                for (let pane = match.startContainer.parentElement; pane; pane = pane.parentElement) {
                    const page = pane === document.scrollingElement;
                    if (!page && pane.clientHeight >= pane.scrollHeight && pane.clientWidth >= pane.scrollWidth) continue;
                    const style = getComputedStyle(pane), box = match.getBoundingClientRect();
                    const area = page ? {top: 0, left: 0, width: innerWidth, height: innerHeight} : pane.getBoundingClientRect();
                    const offset = (at, end, start, size) => at < start || end > start + size
                        ? at - start - Math.max(0, (size - (end - at)) / 2) : 0;
                    const y = page || /auto|scroll/.test(style.overflowY) ? offset(box.top, box.bottom, area.top, area.height) : 0;
                    const x = page || /auto|scroll/.test(style.overflowX) ? offset(box.left, box.right, area.left, area.width) : 0;
                    if (x || y) pane.scrollTo({top: pane.scrollTop + y, left: pane.scrollLeft + x, behavior: "instant"});
                    if (page) break;
                }
            };
            const options = { signal: watcher.signal, passive: true };
            addEventListener("resize", keep, options);
            document.addEventListener("mdpress-typography", keep, options);
            document.addEventListener("mdpress-restore-reading-position", keep, { signal: watcher.signal });
            document.addEventListener("selectionchange", () => { if (!current()) stop(); }, options);
            for (const event of ["pointerdown", "hashchange"]) addEventListener(event, stop, options);
            addEventListener("wheel", event => { if (!event.ctrlKey && !event.metaKey) stop(); }, options);
            addEventListener("keydown", event => {
                if (["ArrowUp", "ArrowDown", "PageUp", "PageDown", " ", "Home", "End", "Escape"].includes(event.key)) stop();
            }, options);
            keep();
            """, arguments: [:], in: nil, in: .defaultClient, completionHandler: nil)
    }
}

struct ReaderTypographyPreferences: DynamicProperty {
    @AppStorage("readerFontFamily") var family = ""
    @AppStorage("readerFontSize") var size = ReaderTypography.defaultSize
    @AppStorage("readerLineHeight") var lineHeight = ReaderTypography.defaultLineHeight
    @AppStorage("readerLineLength") var lineLength = ReaderTypography.defaultLineLength

    var value: ReaderTypography {
        ReaderTypography(family: family, size: ReaderTypography.sizes.contains(size) ? size : ReaderTypography.defaultSize,
                         lineHeight: ReaderTypography.lineHeights.contains(lineHeight) ? lineHeight : ReaderTypography.defaultLineHeight,
                         lineLength: ReaderTypography.lineLengths.contains(lineLength) ? lineLength : ReaderTypography.defaultLineLength)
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
        let rgb = scheme == .dark ? (palette?.dark ?? ReaderLook.link.dark) : (palette?.light ?? ReaderLook.link.light)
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
