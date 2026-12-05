import AppKit
import WebKit

/// A passage the reader selected in the book, with where it sits in the view.
struct ReaderTextSelection: Equatable {
    /// The selected text, with whitespace collapsed.
    let text: String
    /// The selection's bounds in the web view, in points from its top-left corner.
    let rect: CGRect
    /// The start of the first selected line's baseline, for Look Up.
    let baseline: CGPoint
    /// The paragraph that contains the selection, for questions about it.
    let context: String
    /// The heading of the section that contains the selection.
    let section: String

    static let characterLimit = 4000

    /// A single word or short term, which the menu offers to look up.
    var isWord: Bool {
        guard !text.isEmpty, !text.contains(where: \.isWhitespace), text.contains(where: \.isLetter) else { return false }
        let ideographs = text.unicodeScalars.filter { $0.properties.isIdeographic }.count
        return ideographs > 0 ? text.count <= 6 : text.count <= 40
    }

    init(text: String, rect: CGRect, baseline: CGPoint, context: String, section: String) {
        self.text = text
        self.rect = rect
        self.baseline = baseline
        self.context = context
        self.section = section
    }

    init?(_ body: Any, zoom: CGFloat) {
        guard let data = body as? [String: Any], let text = data["text"] as? String,
              let x = data["x"] as? Double, let y = data["y"] as? Double,
              let width = data["width"] as? Double, let height = data["height"] as? Double,
              let baselineX = data["baselineX"] as? Double, let baselineY = data["baselineY"] as? Double,
              [x, y, width, height, baselineX, baselineY].allSatisfy(\.isFinite) else { return nil }
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, trimmed.count <= Self.characterLimit else { return nil }
        self.init(text: trimmed,
                  rect: CGRect(x: x * zoom, y: y * zoom, width: max(1, width * zoom), height: max(1, height * zoom)),
                  baseline: CGPoint(x: baselineX * zoom, y: baselineY * zoom),
                  context: String((data["context"] as? String ?? "").prefix(6000)),
                  section: String((data["section"] as? String ?? "").prefix(200)))
    }
}

@MainActor
enum ReaderSelectionBridge {
    static let messageName = "mdpressSelection"

    /// Reports the reader's text selection to the app once the mouse is up,
    /// and again as scrolling moves it. Selections inside the inline editor,
    /// navigation, or form controls are not reported.
    static let script = WKUserScript(source: #"""
        (() => {
            const excluded = "nav, aside, form, input, textarea, select, button, [contenteditable], .mdpress-inline-edit, .cm-editor, [aria-hidden='true']";
            const blocks = "p, li, blockquote, td, th, dd, dt, figcaption, pre, h1, h2, h3, h4, h5, h6";
            let pointerDown = false;
            let timer = 0;
            let last = "";
            const element = node => node?.nodeType === Node.ELEMENT_NODE ? node : node?.parentElement;
            const clean = text => text.replace(/\s+/g, " ").trim();

            function sectionOf(node) {
                let heading = "";
                for (const candidate of document.querySelectorAll("#main-content :is(h1,h2,h3,h4,h5,h6)")) {
                    if (!(candidate.compareDocumentPosition(node) & Node.DOCUMENT_POSITION_FOLLOWING)) break;
                    heading = clean(candidate.textContent);
                }
                return heading;
            }

            function current() {
                if (pointerDown) return null;
                const selection = window.getSelection();
                if (!selection?.rangeCount || selection.isCollapsed) return null;
                const range = selection.getRangeAt(0);
                const start = element(range.startContainer), end = element(range.endContainer);
                const main = document.getElementById("main-content");
                if (!start || !end || !main?.contains(start) || !main.contains(end) ||
                    start.closest(excluded) || end.closest(excluded)) return null;
                const text = clean(selection.toString());
                if (!text || text.length > 4000) return null;
                const lines = Array.from(range.getClientRects()).filter(rect => rect.width > 0 && rect.height > 0);
                const bounds = range.getBoundingClientRect();
                if (!lines.length || bounds.bottom < 0 || bounds.top > window.innerHeight) return null;
                const first = start.closest(blocks) ?? start;
                const lastBlock = end.closest(blocks) ?? end;
                let context = clean(first.textContent);
                if (lastBlock !== first) context += "\n\n" + clean(lastBlock.textContent);
                return {
                    text, context: context.slice(0, 6000), section: sectionOf(first),
                    x: bounds.left, y: bounds.top, width: bounds.width, height: bounds.height,
                    baselineX: lines[0].left, baselineY: lines[0].bottom
                };
            }

            function update() {
                timer = 0;
                const value = current();
                const key = JSON.stringify(value);
                if (key === last) return;
                last = key;
                window.webkit.messageHandlers.mdpressSelection.postMessage(value ?? {});
            }
            // A timer, not an animation frame: frames pause while the window is hidden.
            const schedule = () => { if (!timer) timer = setTimeout(update, 30); };

            document.addEventListener("selectionchange", schedule);
            window.addEventListener("scroll", schedule, { passive: true });
            window.addEventListener("resize", schedule);
            document.addEventListener("pointerdown", event => {
                if (event.button === 0) { pointerDown = true; schedule(); }
            }, true);
            const release = () => { if (pointerDown) { pointerDown = false; schedule(); } };
            for (const name of ["pointerup", "pointercancel", "mouseup", "click", "dblclick"]) {
                document.addEventListener(name, release, true);
            }
            document.addEventListener("pointermove", event => { if (event.buttons === 0) release(); }, true);
            window.addEventListener("blur", release);
            document.addEventListener("keydown", event => {
                if (event.key === "Escape" && last && last !== "null" && !event.defaultPrevented) {
                    window.getSelection()?.removeAllRanges();
                }
            });
            window.__mdpressClearSelection = () => window.getSelection()?.removeAllRanges();
        })()
        """#, injectionTime: .atDocumentEnd, forMainFrameOnly: true, in: ReaderPositionBridge.world)
}

@MainActor
final class ReaderSelectionState: ObservableObject {
    @Published var selection: ReaderTextSelection?
    /// An action chosen from the Edit menu for the selection menu to perform.
    @Published var request: ReaderSelectionAction?
}

/// What the selection menu was asked to do from the Edit menu.
enum ReaderSelectionAction: Equatable {
    case translate
    case ask
    case lookUp
}
