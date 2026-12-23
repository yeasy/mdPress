import WebKit

@MainActor
enum ReaderNoteBridge {
    static let script = WKUserScript(source: #"""
        (() => {
            const blocks = "#main-content :is(p, li:not(:has(p, li)), th:not(:has(p)), td:not(:has(p)))";
            const excluded = "nav, aside, pre, form, .page-meta, .build-meta, [aria-hidden='true']";
            const notesStyle = "mdpress-native-note";
            const noteBlocks = () => Array.from(document.querySelectorAll(blocks)).filter(block => !block.closest(excluded));
            const nodeElement = node => node.nodeType === Node.ELEMENT_NODE ? node : node.parentElement;
            const excerpt = value => value.trim().replace(/\s+/g, " ").slice(0, 160);

            function textIn(block) {
                const nodes = [];
                const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT, {
                    acceptNode: node => node.parentElement.closest("button, script, style, svg, [aria-hidden='true']")
                        ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT
                });
                let text = "";
                for (let node; (node = walker.nextNode()); ) {
                    nodes.push({ node, start: text.length });
                    text += node.data;
                }
                return { text, nodes };
            }

            function* locations(text, quote) {
                for (let offset = text.indexOf(quote); offset >= 0; offset = text.indexOf(quote, offset + quote.length)) {
                    yield offset;
                }
            }

            function capture() {
                const position = window.__mdpressCapturePosition?.();
                const selection = window.getSelection();
                if (!position || !selection?.rangeCount || selection.isCollapsed) return null;
                const range = selection.getRangeAt(0);
                const block = nodeElement(range.startContainer)?.closest(blocks);
                const paragraph = noteBlocks().indexOf(block);
                if (paragraph < 0 || block !== nodeElement(range.endContainer)?.closest(blocks)) return null;
                const raw = range.toString();
                const quote = raw.trim();
                if (!quote || quote.length > 4096) return null;
                const prefix = range.cloneRange();
                prefix.selectNodeContents(block);
                prefix.setEnd(range.startContainer, range.startOffset);
                const { text } = textIn(block);
                let start = prefix.toString().length + raw.indexOf(quote);
                if (text.slice(start, start + quote.length) !== quote) {
                    const matches = locations(text, quote);
                    const first = matches.next();
                    if (first.done || !matches.next().done) return null;
                    start = first.value;
                }
                let heading;
                for (const candidate of document.querySelectorAll("#main-content :is(h1,h2,h3,h4,h5,h6)[id]")) {
                    if (!(candidate.compareDocumentPosition(block) & Node.DOCUMENT_POSITION_FOLLOWING)) break;
                    heading = candidate;
                }
                const page = document.querySelector("#main-content [data-reader-chapter]");
                return {
                    position: { ...position, anchor: heading?.id ?? null,
                        sectionTitle: heading ? excerpt(textIn(heading).text) : position.sectionTitle,
                        offset: heading ? Math.max(0, window.__mdpressBounds(block).top - window.__mdpressBounds(heading).top) : position.offset },
                    source: page?.dataset.readerSource ?? null,
                    quote, start, paragraph,
                    before: text.slice(Math.max(0, start - 64), start),
                    after: text.slice(start + quote.length, start + quote.length + 64)
                };
            }

            function resolve(note, paragraphs) {
                if (!note.quote) return null;
                let best, ties = 0, original;
                for (const entry of paragraphs) {
                    // The page no longer shows some of the line breaks of its source,
                    // which an older note still has: find its text without them.
                    const saved = value => {
                        if (!value?.includes("\n") || entry.text.includes(value)) return value;
                        const lines = value.split("\n").map(line => line.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
                        return entry.text.match(new RegExp(lines.join("\\n?")))?.[0] ?? value;
                    };
                    const quote = saved(note.quote), leading = saved(note.before), trailing = saved(note.after);
                    for (const start of locations(entry.text, quote)) {
                        const before = leading && entry.text.slice(0, start).endsWith(leading);
                        const after = trailing && entry.text.slice(start + quote.length).startsWith(trailing);
                        const score = (before ? leading.length : 0) + (after ? trailing.length : 0);
                        const match = { ...entry, start, end: start + quote.length, score };
                        if (!best || score > best.score) {
                            best = match;
                            ties = 1;
                            original = undefined;
                        } else if (score === best.score) ties++;
                        if (score === best.score && entry.paragraph === note.paragraph && start === note.start) original = match;
                    }
                }
                return ties === 1 ? best : original ?? null;
            }

            function rangeFor(location) {
                const { nodes, start, end } = location;
                const first = nodes.find(entry => start < entry.start + entry.node.length);
                const last = nodes.find(entry => end <= entry.start + entry.node.length);
                if (!first || !last) return null;
                const range = document.createRange();
                range.setStart(first.node, start - first.start);
                range.setEnd(last.node, end - last.start);
                return range;
            }

            function render(notes) {
                const article = document.getElementById("main-content");
                const page = article?.querySelector("[data-reader-chapter]");
                if (!page) return;
                for (const mark of article.querySelectorAll("mark[data-mdpress-native-note]")) {
                    const parent = mark.parentNode;
                    mark.replaceWith(...mark.childNodes);
                    parent.normalize();
                }
                if (!document.getElementById(notesStyle)) {
                    const style = document.createElement("style");
                    style.id = notesStyle;
                    style.textContent = "::highlight(mdpress-native-notes) { \#(ReaderLook.markCSS) }"
                        + "mark[data-mdpress-native-note] { \#(ReaderLook.markCSS) }"
                        // A paragraph clicked to read or select in shows no focus
                        // ring, even once a key is pressed; one reached from the
                        // keyboard still does.
                        + "[data-mdpress-note-block]:focus:not([data-mdpress-keyboard-focus]) { outline: none; }";
                    document.head.append(style);
                }
                const paragraphs = noteBlocks().map((block, paragraph) => ({ block, paragraph, ...textIn(block) }));
                setupKeyboardSelection(paragraphs);
                const current = notes.filter(note => note.source && page.dataset.readerSource
                    ? note.source === page.dataset.readerSource : note.chapter === page.dataset.readerChapter);
                const positions = current.map(note => resolve(note, paragraphs)).filter(Boolean);
                if (CSS.highlights && typeof Highlight === "function") {
                    CSS.highlights.set("mdpress-native-notes", new Highlight(...positions.map(rangeFor).filter(Boolean)));
                    return;
                }
                // Safari 16 has no CSS Highlight API. Wrap text pieces without changing authored links or emphasis.
                const segments = new Map();
                for (const location of positions) {
                    for (const entry of location.nodes) {
                        const from = Math.max(0, location.start - entry.start);
                        const to = Math.min(entry.node.length, location.end - entry.start);
                        if (from >= to) continue;
                        if (!segments.has(entry.node)) segments.set(entry.node, []);
                        segments.get(entry.node).push({ from, to });
                    }
                }
                for (const [node, spans] of segments) {
                    const merged = [];
                    for (const span of spans.sort((a, b) => a.from - b.from)) {
                        const prior = merged.at(-1);
                        if (prior && span.from <= prior.to) prior.to = Math.max(prior.to, span.to);
                        else merged.push(span);
                    }
                    const fragment = document.createDocumentFragment();
                    let cursor = 0;
                    for (const { from, to } of merged) {
                        fragment.append(node.data.slice(cursor, from));
                        const mark = document.createElement("mark");
                        mark.dataset.mdpressNativeNote = "";
                        mark.textContent = node.data.slice(from, to);
                        fragment.append(mark);
                        cursor = to;
                    }
                    fragment.append(node.data.slice(cursor));
                    node.replaceWith(fragment);
                }
            }

            function reveal(note) {
                const paragraphs = noteBlocks().map((block, paragraph) => ({ block, paragraph, ...textIn(block) }));
                const location = resolve(note, paragraphs);
                if (!location) return false;
                const range = rangeFor(location);
                if (!range) return false;
                const block = location.block;
                if (!block.hasAttribute("tabindex")) block.tabIndex = -1;
                block.focus({ preventScroll: true });
                if (window.__mdpressShowBounds(window.__mdpressBounds(range))) return true;
                const rect = range.getBoundingClientRect();
                const root = document.documentElement;
                const last = root.style.scrollBehavior;
                root.style.scrollBehavior = "auto";
                window.scrollTo(0, window.scrollY + rect.top - Math.max(12, window.innerHeight / 2));
                root.style.scrollBehavior = last;
                return true;
            }

            function setupKeyboardSelection(paragraphs) {
                let first;
                let hasTabStop = false;
                for (const { block } of paragraphs) {
                    if (!block.hasAttribute("tabindex")) {
                        block.dataset.mdpressNoteBlock = "";
                        block.tabIndex = -1;
                        block.setAttribute("aria-keyshortcuts", "ArrowUp ArrowDown Shift+ArrowLeft Shift+ArrowRight");
                    }
                    if (!block.hasAttribute("data-mdpress-note-block")) continue;
                    first ??= block;
                    hasTabStop ||= block.tabIndex === 0;
                }
                if (first && !hasTabStop) first.tabIndex = 0;
            }

            let keyboardFocus = false;
            document.addEventListener("pointerdown", () => { keyboardFocus = false; }, true);
            document.addEventListener("focusin", event => {
                if (!event.target.matches?.("[data-mdpress-note-block]")) return;
                event.target.toggleAttribute("data-mdpress-keyboard-focus", keyboardFocus);
                for (const block of document.querySelectorAll("[data-mdpress-note-block]")) {
                    block.tabIndex = block === event.target ? 0 : -1;
                }
            });
            document.addEventListener("keydown", event => {
                if (event.key === "Tab") keyboardFocus = true;
                const active = event.target;
                if (!active.matches?.("[data-mdpress-note-block]") || event.metaKey || event.ctrlKey || event.altKey) return;
                const selection = window.getSelection();
                if (!event.shiftKey && ["ArrowUp", "ArrowDown"].includes(event.key)) {
                    const paragraphs = noteBlocks();
                    const next = paragraphs[paragraphs.indexOf(active) + (event.key === "ArrowDown" ? 1 : -1)];
                    if (next) {
                        event.preventDefault();
                        selection?.removeAllRanges();
                        keyboardFocus = true;
                        next.focus();
                    }
                    return;
                }
                if (!selection || !["ArrowLeft", "ArrowRight"].includes(event.key) || typeof selection.modify !== "function") return;
                const forward = event.key === "ArrowRight";
                if (!event.shiftKey && (!selection.rangeCount || !active.contains(selection.focusNode))) return;
                event.preventDefault();
                event.stopPropagation();
                if (!selection.rangeCount || !active.contains(selection.focusNode)) {
                    const range = document.createRange();
                    range.selectNodeContents(active);
                    range.collapse(forward);
                    selection.removeAllRanges();
                    selection.addRange(range);
                }
                selection.modify(event.shiftKey ? "extend" : "move", forward ? "right" : "left", "character");
            }, true);

            window.__mdpressCaptureNoteTarget = capture;
            let shown;
            window.__mdpressRenderNotes = notes => { shown = notes; render(notes); };
            document.addEventListener("reader-page-change", () => { if (shown) render(shown); });
            window.__mdpressRevealNote = reveal;
        })()
        """#, injectionTime: .atDocumentEnd, forMainFrameOnly: true, in: ReaderPositionBridge.world)

    static func arguments(_ note: ReaderNoteTarget) -> [String: Any] {
        ["chapter": note.position.chapter, "source": note.source.map { $0 as Any } ?? NSNull(),
         "quote": note.quote, "before": note.before, "after": note.after, "paragraph": note.paragraph, "start": note.start]
    }
}
