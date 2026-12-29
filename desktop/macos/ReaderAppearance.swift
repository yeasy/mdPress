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

    var chapterPalette: String {
        switch self {
        case .dark: ReaderLook.darkChapter
        case .warm: ReaderLook.warmChapter
        case .light, .system: ReaderLook.lightChapter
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
    /// Numbers the lines of the text in the margin. Off by default.
    static let lineNumbersPreference = "readerLineNumbers"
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
    var appearance: ReaderAppearance = .system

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
        case manuscript, liveMarkdown
    }

    private func css(for page: Page) -> String {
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

    /// Standalone books use an inner scrolling column. The local reader leaves
    /// page scripts off, so the generated right outline is always empty.
    private var standaloneCSS: String {
        """
        @media (min-width: 769px) { body { grid-template-columns: 250px minmax(0, 1fr); } }
        #right-toc-nav, .toolbar > button.toolbar-btn { display: none; }
        body { transition: none; color: inherit; background-color: inherit; }
        html[data-theme] #main-content {
          font: \(size)px/\(lineHeight) \(cssFamily); --line-height: \(lineHeight);
          max-width: none; min-width: 0; padding-inline: min(4vw, 2.5rem);
        }
        #main-content > .chapter { margin-inline: auto; }
        \(measure("#main-content > .chapter"))
        /* Older exports used root-relative sizes for headings and code. */
        html:not([data-mdpress-standalone]) #main-content :is(p, li, blockquote) { line-height: \(lineHeight); }
        html:not([data-mdpress-standalone]) #main-content h1 { font-size: 1.85em; }
        html:not([data-mdpress-standalone]) #main-content h2 { font-size: 1.4em; }
        html:not([data-mdpress-standalone]) #main-content h3 { font-size: 1.2em; }
        html:not([data-mdpress-standalone]) #main-content h4 { font-size: 1.1em; }
        html:not([data-mdpress-standalone]) #main-content :is(h5, h6) { font-size: 1em; }
        html:not([data-mdpress-standalone]) #main-content pre { font-size: .875em; }
        html:not([data-mdpress-standalone]) #main-content pre code { font-size: inherit; }
        """
    }

    private func measure(_ column: String) -> String {
        let latin = Int((Double(lineLength) * 1.45).rounded())
        return """
        \(column) { max-width: \(latin)ch; }
        \(column):is(:lang(zh), :lang(ja), :lang(ko)) { max-width: calc(\(lineLength)em + 1px); }
        """
    }

    /// Only ordinary reflowable prose gets a reading column. Keep the author's
    /// fonts and layout above the defaults in the cascade.
    private var chapterCSS: String {
        """
        @layer mdpress {
          /* A book may already give the body a width of 100%. */
          html {
            font-family: \(cssFamily); font-size: \(size)px;
            box-sizing: border-box; padding-inline: min(4vw, 2.5rem);
          }
          body { margin: 0 auto; padding-block: 1.5em; overflow-wrap: anywhere; }
          :where(a:any-link) { color: inherit; }
          \(measure("body"))
        }
        body { line-height: \(lineHeight); \(family.isEmpty ? "" : "font-family: \(cssFamily);") }
        """
    }

    @MainActor
    func applyDocument(to view: WKWebView, world: WKContentWorld, epub: Bool = false) {
        view.callAsyncJavaScript("""
            if (!document.head || !document.body) return;
            const root = document.documentElement;
            const standalone = globalThis.__mdpressReadingPane;
            const viewport = document.querySelector('meta[name="viewport" i]')?.content ?? "";
            if (/(width|height)\\s*=\\s*\\d/i.test(viewport)) return;
            if (!standalone && !Array.prototype.some.call(document.querySelectorAll("p, li, blockquote, dd"),
                    node => node.textContent.trim())) return;
            const style = globalThis.__mdpressTypographySheet ??= document.createElement("style");
            let sheet = css;
            if (standalone) {
                root.dataset.theme = theme;
                sheet += palette;
            } else if (epub) {
                // Test inheritance once before choosing a page color. Black ink
                // can be an explicit choice, even in just one later paragraph.
                // Skip drawings and code with an opaque background of its own.
                if (!style.isConnected) {
                    const prose = document.querySelectorAll("html, body, body :not(svg, svg *, math, math *)");
                    document.head.prepend(style);
                    const inherits = probe => {
                        style.textContent = `@layer mdpress {
                            :where(html) { color: ${probe}; }
                            :where(a:any-link) { color: inherit; }
                        }`;
                        for (const node of prose) {
                            const look = getComputedStyle(node);
                            if (look.color === probe) {
                                if (look.backgroundColor !== "rgba(0, 0, 0, 0)" || look.backgroundImage !== "none") return false;
                            } else {
                                const code = node.closest("pre") ?? node.closest("code");
                                if (!code || !getComputedStyle(code).backgroundColor.startsWith("rgb(")) return false;
                            }
                        }
                        return true;
                    };
                    // One color alone might be the author's own ink.
                    globalThis.__mdpressPlainPaper = inherits("rgb(1, 2, 3)") && inherits("rgb(3, 2, 1)");
                    style.remove();
                }
                if (globalThis.__mdpressPlainPaper) sheet += palette;
            } else {
                sheet = fallback;
            }
            if (style.textContent !== sheet) style.textContent = sheet;
            if (!style.isConnected) document.head.appendChild(style);
            document.dispatchEvent(new Event("mdpress-typography"));
            """, arguments: [
                "epub": epub, "css": epub ? chapterCSS : standaloneCSS, "theme": appearance.rawValue,
                "palette": appearance.chapterPalette,
                "fallback": "@layer mdpress { html { font: \(size)px/\(lineHeight) \(cssFamily); } }"
            ], in: nil, in: world, completionHandler: nil)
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
                    // A permanent scrollbar or a border belongs to the frame,
                    // but a match behind it is outside the readable area.
                    const frame = page ? {top: 0, left: 0} : pane.getBoundingClientRect();
                    const offset = (at, end, start, size) => at < start || end > start + size
                        ? at - start - Math.max(0, (size - (end - at)) / 2) : 0;
                    const y = page || /auto|scroll/.test(style.overflowY)
                        ? offset(box.top, box.bottom, frame.top + pane.clientTop, pane.clientHeight) : 0;
                    const x = page || /auto|scroll/.test(style.overflowX)
                        ? offset(box.left, box.right, frame.left + pane.clientLeft, pane.clientWidth) : 0;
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

    @AppStorage(ReaderAppearance.preference) private var appearance: ReaderAppearance = .system
    @Environment(\.colorScheme) private var scheme

    var document: ReaderTypography {
        var document = value
        document.appearance = appearance == .system ? (scheme == .dark ? .dark : .light) : appearance
        return document
    }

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
