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
    /// Whether it reaches into a translation, which notes cannot mark.
    var isTranslated = false

    static let characterLimit = 4000

    /// Whether this is the same passage, wherever scrolling has moved it.
    func isSamePassage(as other: ReaderTextSelection) -> Bool {
        text == other.text && context == other.context && section == other.section
    }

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
        isTranslated = data["translated"] as? Bool == true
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

            // Two facing pages show the other sections of a chapter too.
            const pageOf = node => node.closest("#main-content, #mdpress-leaves > .content");

            function sectionOf(node) {
                let heading = "";
                for (const candidate of pageOf(node).querySelectorAll("h1, h2, h3, h4, h5, h6")) {
                    if (!(candidate.compareDocumentPosition(node) & Node.DOCUMENT_POSITION_FOLLOWING)) break;
                    heading = clean(candidate.textContent);
                }
                return heading;
            }

            // Why there is no selection to show, for the diagnostics log.
            let reason = "";
            const none = why => { reason = why; return null; };

            // Words of the translation, which the page's own selection leaves out.
            function translated({ text, pieces }) {
                if (text.length > 4000) return none("too long");
                const lines = pieces.flatMap(({ node, start, end }) => {
                    const range = document.createRange();
                    range.setStart(node, start);
                    range.setEnd(node, end);
                    return Array.from(range.getClientRects());
                }).filter(rect => rect.width > 0 && rect.height > 0);
                if (!lines.length) return none("nothing drawn");
                const edge = (pick, side) => pick(...lines.map(rect => rect[side]));
                const x = edge(Math.min, "left"), y = edge(Math.min, "top");
                const right = edge(Math.max, "right"), bottom = edge(Math.max, "bottom");
                if (bottom < 0 || y > window.innerHeight) return none("scrolled out of view");
                const host = node => element(node.getRootNode().host ?? node);
                return {
                    text: clean(text), context: clean(pieces[0].within.textContent).slice(0, 6000), section: sectionOf(host(pieces[0].node)),
                    x, y, width: right - x, height: bottom - y, baselineX: lines[0].left, baselineY: lines[0].bottom, translated: true
                };
            }

            function current() {
                if (pointerDown) return none("mouse down");
                const translation = window.__mdpressTranslation?.selected();
                if (translation) return translated(translation);
                const selection = window.getSelection();
                if (!selection?.rangeCount) return none("removed");
                if (selection.isCollapsed) return none("collapsed to a caret");
                const range = selection.getRangeAt(0);
                const start = element(range.startContainer), end = element(range.endContainer);
                if (!start || !end || !pageOf(start) || !pageOf(end)) return none("outside the page text");
                if (start.closest(excluded) || end.closest(excluded)) return none("in an editor or control");
                const text = clean(selection.toString());
                if (!text) return none("no text");
                if (text.length > 4000) return none("too long");
                const lines = Array.from(range.getClientRects()).filter(rect => rect.width > 0 && rect.height > 0);
                const bounds = range.getBoundingClientRect();
                if (!lines.length || bounds.bottom < 0 || bounds.top > window.innerHeight) return none("scrolled out of view");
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
                window.webkit.messageHandlers.mdpressSelection.postMessage(value ?? { reason });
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

/// Reports script errors in the reader page to the app's log. Only the kind of
/// error and where it was raised are sent: an error's message can quote the
/// page, such as a diagram's source when it fails to parse.
@MainActor
enum ReaderDiagnosticsBridge {
    static let messageName = "mdpressDiagnostics"

    static let script = WKUserScript(source: #"""
        (() => {
            let sent = 0;
            const name = error => {
                const text = String(error?.name ?? typeof error);
                return /^[A-Za-z]{1,40}$/.test(text) ? text : "Error";
            };
            const post = (kind, message, source, line) => {
                if (++sent > 20) return;
                window.webkit.messageHandlers.mdpressDiagnostics.postMessage({
                    kind, message,
                    source: String(source ?? "").split(/[?#]/)[0].split("/").pop().slice(0, 80), line: line ?? 0
                });
            };
            window.addEventListener("error", event => {
                if (event.target instanceof Element) {
                    post("resource", "Could not load a " + name({ name: event.target.localName }), event.target.src || event.target.href, 0);
                } else {
                    post("script", name(event.error), event.filename, event.lineno);
                }
            }, true);
            window.addEventListener("unhandledrejection", event => {
                post("promise", name(event.reason), "", 0);
            });
        })()
        """#, injectionTime: .atDocumentStart, forMainFrameOnly: true, in: ReaderPositionBridge.world)

    static func record(_ body: Any) {
        guard let data = body as? [String: Any] else { return }
        let kind = data["kind"] as? String ?? "script"
        // Only a short name such as "TypeError" is expected; anything else could be page text.
        let sent = data["message"] as? String ?? ""
        let message = sent.count <= 60 && sent.allSatisfy({ $0.isASCII && ($0.isLetter || $0 == " ") }) ? sent : "Error"
        let source = data["source"] as? String ?? ""
        let line = data["line"] as? Int ?? 0
        let place = source.isEmpty ? "" : " (\(source)\(line > 0 ? ":\(line)" : ""))"
        AppLog.error(.reader, "Page \(kind) error: \(message)\(place)")
    }
}
