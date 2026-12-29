import WebKit

/// Shows a translation in the page that is being read, below each passage or
/// in its place. The book's own text stays as it is in the document: the
/// translation is drawn by a shadow root on the passage, so notes, reading
/// positions, search and editing count the same characters as before.
@MainActor
enum ReaderTranslationBridge {
    /// A web page a reader shows.
    struct Page: TranslationPage {
        let web: WKWebView
        let world: WKContentWorld
        let chapter: String
        var view: NSView { web }
        let isFixed = false

        func prepare() { web.evaluateJavaScript(script + "\n;0", in: nil, in: world) }

        func call(_ message: String, _ arguments: [String: Any]) async throws -> Any? {
            try await web.callAsyncJavaScript("return await window.__mdpressTranslation?." + message,
                                              arguments: arguments, in: nil, contentWorld: world)
        }

        func send(_ message: String, _ arguments: [String: Any]) {
            web.callAsyncJavaScript("return window.__mdpressTranslation?." + message, arguments: arguments,
                                    in: nil, in: world, completionHandler: nil)
        }
    }

    static let script = #"""
        (() => {
            if (window.__mdpressTranslation) return;
            const inline = new Set(("a abbr b bdi bdo big br cite code data del dfn em font i img input ins kbd label mark math " +
                "picture q rp rt ruby s samp small span strike strong sub sup svg time tt u var wbr").split(" "));
            const block = "address, article, aside, blockquote, dd, details, div, dl, dt, fieldset, figcaption, figure, footer, form, " +
                "h1, h2, h3, h4, h5, h6, header, hr, li, main, nav, ol, p, pre, section, table, ul, video, audio, iframe, canvas";
            // Not text to read, or not in a language: left as it is.
            const skipped = "pre, script, style, template, noscript, textarea, select, button, nav, audio, video, object, iframe, canvas, " +
                "[hidden], [contenteditable='true'], [translate='no'], .katex-display, .mermaid, .mermaid-diagram, .page-nav, .page-foot, " +
                ".reader-bookmark-slot, .mdpress-selection-backdrop, .mdpress-inline-edit, .build-meta, .page-properties";
            // Stands in a sentence as one thing that is kept.
            const kept = "code, kbd, samp, tt, var, img, picture, svg, math, input, br, ruby, .katex, .katex-display, [translate='no']";
            const link = "a[href]";
            const emphasis = "a, abbr, b, cite, del, dfn, em, i, ins, mark, q, s, small, strike, strong, sub, sup, u";
            const dropped = "script, style, template, rp, .header-anchor, .heading-number";
            const beside = "img, picture, svg, br, input, .heading-number, sup, .footnote-ref";
            const hosts = /^(article|aside|blockquote|div|footer|h[1-6]|header|main|p|section|span)$/;
            const html = "http://www.w3.org/1999/xhtml";
            const marker = /⟦(\/?)([aex])(\d+)(?:=[^⟦⟧]*)?⟧/g;

            const known = new Map();
            const taken = new Set();
            const states = new WeakMap();
            const originals = new WeakMap();
            const wrapped = new Set();
            let items = [];
            let mode = "original";
            let language = "";
            let engine = "";
            let near = null;

            /* ===== Reading the text ===== */
            const isElement = node => node.nodeType === Node.ELEMENT_NODE;
            const isBlank = node => isElement(node) ? node.matches(dropped + ", wbr") && !node.matches(".heading-number")
                : node.nodeType !== Node.TEXT_NODE || !node.data.trim();
            const isKept = node => node.matches(kept) ||
                (node.matches("sup, sub") && (node.textContent.trim().length < 5 || !!node.querySelector("a")));
            const isInline = node => inline.has(node.localName) && !node.matches(".mdpress-inline-edit") &&
                (node.matches(kept) || !node.querySelector(block));

            function roots(page) {
                const sections = page.querySelectorAll("#mdpress-leaves > .content");
                if (sections.length) return Array.from(sections);
                const root = page.getElementById("main-content") ?? page.body;
                return root ? [root] : [];
            }

            function read(page) {
                const found = [];
                for (const root of roots(page)) {
                    collect(root, root.querySelector("[data-reader-chapter]")?.dataset.readerChapter ?? "", found);
                }
                return found;
            }

            function collect(parent, chapter, found) {
                let run = [];
                const flush = () => {
                    const item = run.some(node => !isBlank(node)) && passage(parent, run);
                    if (item) found.push(Object.assign(item, { chapter }));
                    run = [];
                };
                for (const node of parent.childNodes) {
                    // Some books divide paragraphs by two line breaks only.
                    if (isElement(node) && node.matches("br")) {
                        const last = run.findLastIndex(each => !isBlank(each));
                        if (last < 0 || (isElement(run[last]) && run[last].matches("br"))) {
                            run = run.slice(0, Math.max(0, last));
                            flush();
                            continue;
                        }
                    }
                    if (node.nodeType === Node.TEXT_NODE || (isElement(node) && isInline(node))) { run.push(node); continue; }
                    if (!isElement(node)) continue;
                    flush();
                    if (!node.matches(skipped)) collect(node, chapter, found);
                }
                flush();
            }

            function trim(nodes) {
                let from = 0, to = nodes.length;
                while (from < to && isBlank(nodes[from])) from++;
                while (to > from && isBlank(nodes[to - 1])) to--;
                return nodes.slice(from, to);
            }

            function label(node) {
                if (node.matches("br")) return "line break";
                if (node.matches("img, picture, svg, input")) return "picture";
                const formula = node.querySelector("annotation[encoding='application/x-tex']");
                return (formula ?? node).textContent.replace(/[⟦⟧]/g, "").replace(/\s+/g, " ").trim().slice(0, 80);
            }

            // One passage as a line of text. What is kept or marked up in it
            // becomes a numbered mark that the translation puts in its place.
            function passage(parent, run) {
                run = trim(run);
                const lead = [], trail = [], around = [];
                let nodes = run;
                while (nodes.length > 1 && isElement(nodes[0]) && nodes[0].matches(beside) && !nodes[0].matches("sup")) {
                    lead.push(nodes[0]);
                    nodes = trim(nodes.slice(1));
                }
                while (nodes.length > 1 && isElement(nodes.at(-1)) && nodes.at(-1).matches(beside) && isKept(nodes.at(-1))) {
                    trail.unshift(nodes.at(-1));
                    nodes = trim(nodes.slice(0, -1));
                }
                while (nodes.length === 1 && isElement(nodes[0]) && !isKept(nodes[0])) {
                    if (nodes[0].matches(emphasis)) around.push(nodes[0]);
                    nodes = trim(Array.from(nodes[0].childNodes));
                }
                const marks = [];
                let text = "";
                const visit = node => {
                    if (node.nodeType === Node.TEXT_NODE) text += node.data.replace(/[⟦⟧]/g, "");
                    else if (!isElement(node) || node.matches(dropped)) return;
                    else if (isKept(node)) {
                        marks.push(node);
                        text += `⟦x${marks.length}=${label(node)}⟧`;
                    } else if (node.matches(emphasis) && node.textContent.trim()) {
                        marks.push(node);
                        const mark = (node.matches(link) ? "a" : "e") + marks.length;
                        text += `⟦${mark}⟧`;
                        node.childNodes.forEach(visit);
                        text += `⟦/${mark}⟧`;
                    } else node.childNodes.forEach(visit);
                };
                nodes.forEach(visit);
                text = text.replace(/[\s\u00a0]+/g, " ").trim();
                const words = text.replace(marker, " ").trim();
                // A lone name, path, address or number reads the same in any language.
                if (!/\p{L}{2}|[\p{sc=Han}\p{sc=Hiragana}\p{sc=Katakana}\p{sc=Hangul}]/u.test(words) ||
                    (!/\s/.test(words) && /[\d_/\\:@#=]|\.\w/.test(words))) return null;
                return { parent, run, text, marks, lead, trail, around };
            }

            /* ===== Showing a translation ===== */
            const rules = `
                [hidden] { display: none !important; }
                .translation { text-autospace: normal; line-break: strict; }
                .translation :is(code, kbd, samp, tt) { text-autospace: no-autospace; }
                .translation.below { display: block; margin-top: .25em; opacity: .8; }
                .translation.below.heading { font-size: .8em; }
                .translation.below :is(img, picture, svg:not(.katex svg)) { display: none; }
                .translation.below > br:first-child { display: none; }
            `;
            let formulas;
            function formulaRules() {
                if (formulas) return formulas;
                const rules = [];
                for (const each of document.styleSheets) {
                    let list = [];
                    try { list = each.cssRules; } catch {}
                    for (const rule of list) if (rule.cssText.includes("katex") && !rule.cssText.startsWith("@font-face")) rules.push(rule.cssText);
                }
                return formulas = rules.join("\n");
            }
            // One sheet for all passages, or a copy in each before Safari 16.4.
            const sheets = new Map();
            function dressRoot(root, texts) {
                if (!("adoptedStyleSheets" in root)) {
                    root.querySelectorAll("style").forEach(style => style.remove());
                    root.append(...texts.map(text => Object.assign(document.createElementNS(html, "style"), { textContent: text })));
                    return;
                }
                root.adoptedStyleSheets = texts.map(text => {
                    if (!sheets.has(text)) {
                        const sheet = new CSSStyleSheet();
                        sheet.replaceSync(text);
                        sheets.set(text, sheet);
                    }
                    return sheets.get(text);
                });
            }

            // The element that draws the translation: the passage itself, or
            // a span around its words where a list item, a table cell or a box
            // with more in it holds them.
            function hostOf({ parent, run }) {
                const words = run.filter(node => !isBlank(node));
                const only = words.length === 1 && isElement(words[0]) ? words[0] : null;
                if (only?.localName === "span" && only.namespaceURI === html && !isKept(only)) return only;
                const all = Array.from(parent.childNodes).every(node => isBlank(node) || run.includes(node));
                if (all && hosts.test(parent.localName) && parent.namespaceURI === html) return parent;
                const span = document.createElementNS(html, "span");
                run[0].before(span);
                span.append(...run);
                wrapped.add(span);
                return span;
            }

            const looks = ["color", "font-family", "font-style", "font-weight", "font-variant-caps", "letter-spacing", "white-space",
                "background-color", "padding-top", "padding-right", "padding-bottom", "padding-left",
                "border-top-left-radius", "border-top-right-radius", "border-bottom-left-radius", "border-bottom-right-radius",
                "border-top", "border-right", "border-bottom", "border-left",
                "text-decoration-line", "text-decoration-style", "text-decoration-color", "text-decoration-thickness",
                "text-underline-offset", "vertical-align"];
            const eastern = () => /^(zh|ja|ko)/.test(language);

            // The page's styles do not reach into a shadow root, so what is
            // marked up in the translation takes on the look of the original.
            function dress(copy) {
                const original = originals.get(copy);
                if (!original?.parentElement || original.closest(".katex, math, svg")) return;
                const style = getComputedStyle(original);
                const size = parseFloat(style.fontSize) / parseFloat(getComputedStyle(original.parentElement).fontSize);
                for (const name of looks) copy.style.setProperty(name, style.getPropertyValue(name));
                if (size && Math.abs(size - 1) > .01) copy.style.fontSize = `${size.toFixed(3)}em`;
                // A short name stays on one line, as it does between spaces.
                if (copy.matches("code, kbd, samp, tt") && copy.textContent.length < 25) copy.style.whiteSpace = "nowrap";
                if (copy.localName === "img") { copy.style.maxWidth = "100%"; copy.style.height = "auto"; }
                // A slanted Chinese character is a distorted one.
                if (style.fontStyle === "italic" && eastern() && !copy.matches("code, var, kbd, samp")) {
                    copy.style.fontStyle = "normal";
                    if (Number(style.fontWeight) < 600) copy.style.fontWeight = "600";
                }
            }

            function copyOf(node, deep) {
                const copy = node.cloneNode(deep);
                const pair = (a, b) => { originals.set(a, b); a.removeAttribute("id"); };
                pair(copy, node);
                if (deep) {
                    const from = node.querySelectorAll("*");
                    copy.querySelectorAll("*").forEach((each, index) => pair(each, from[index]));
                }
                return copy;
            }

            function draw(item, translation) {
                const heading = /^h[1-6]$/.test(item.parent.localName);
                const box = document.createElementNS(html, "span");
                box.className = "translation" + (heading ? " heading" : "");
                box.lang = language;
                item.lead.forEach(node => box.append(copyOf(node, true)));
                let into = box;
                for (const node of item.around) {
                    const copy = copyOf(node, false);
                    into.append(copy);
                    into = copy;
                }
                // Code between Chinese characters has a space on both sides.
                if (eastern()) {
                    const code = number => item.marks[number - 1]?.matches("code, kbd, samp, tt, var, .katex, math");
                    translation = translation
                        .replace(/([\p{L}\p{N}])(⟦x(\d+)(?:=[^⟦⟧]*)?⟧)/gu, (all, before, mark, number) => code(number) ? `${before} ${mark}` : all)
                        .replace(/(⟦x(\d+)(?:=[^⟦⟧]*)?⟧)(?=[\p{L}\p{N}])/gu, (all, mark, number) => code(number) ? `${mark} ` : all);
                }
                const stack = [{ into }];
                let from = 0;
                for (const match of translation.matchAll(marker)) {
                    const top = stack.at(-1).into;
                    if (match.index > from) top.append(translation.slice(from, match.index));
                    from = match.index + match[0].length;
                    const [, closes, kind, number] = match;
                    const node = item.marks[number - 1];
                    if (!node) continue;
                    if (kind === "x") top.append(copyOf(node, true));
                    else if (!closes) {
                        const copy = copyOf(node, false);
                        top.append(copy);
                        stack.push({ into: copy, number });
                    } else if (stack.at(-1).number === number) stack.pop();
                }
                stack.at(-1).into.append(translation.slice(from));
                item.trail.forEach(node => box.append(copyOf(node, true)));
                return box;
            }

            // A press on the translation belongs to it. A link there does what
            // the link in the text does.
            function pressed(event) {
                event.stopPropagation();
                const copy = event.composedPath().find(node => node.localName === "a");
                const original = copy && originals.get(copy);
                if (!original || event.button) return;
                event.preventDefault();
                original.click();
            }

            function render(item) {
                const { host } = item;
                const translation = mode === "original" ? null : known.get(item.text) ?? null;
                let state = states.get(host);
                if (!state) {
                    if (!translation || host.shadowRoot) return false;
                    const root = host.attachShadow({ mode: "open" });
                    const source = document.createElementNS(html, "slot");
                    root.append(source);
                    states.set(host, state = { root, source, box: null });
                }
                const changed = state.text !== item.text || state.translation !== translation || state.language !== language;
                const shows = `${!!translation} ${mode}`;
                if (!changed && state.shows === shows) return false;
                state.shows = shows;
                if (changed) {
                    state.box?.remove();
                    state.box = translation ? draw(item, translation) : null;
                    Object.assign(state, { text: item.text, translation, language });
                    if (state.box) {
                        dressRoot(state.root, state.box.querySelector(".katex") ? [rules, formulaRules()] : [rules]);
                        state.box.addEventListener("click", pressed);
                        state.root.append(state.box);
                        state.box.querySelectorAll("*").forEach(dress);
                    }
                }
                state.box?.classList.toggle("below", mode === "bilingual");
                state.source.hidden = !!state.box && mode === "translated";
                return true;
            }

            function clear(host) {
                const state = states.get(host);
                if (!state) return;
                state.box?.remove();
                state.source.hidden = false;
                Object.assign(state, { box: null, text: null, translation: null, shows: null });
            }

            /* ===== Selecting and copying ===== */
            const editing = "[contenteditable='true'], input, textarea";
            const unread = "script, style, template, button, wbr, [hidden], [aria-hidden='true'], .header-anchor";

            // The words on screen in order, translations among them, each with
            // the block it is in.
            function* shownText(node, within) {
                if (node.nodeType === Node.TEXT_NODE) { yield { node, within }; return; }
                if (!isElement(node) || (node.matches(unread) && !node.closest(".katex"))) return;
                if (node.matches(block)) within = node;
                const state = states.get(node);
                if (!state?.source.hidden) for (const child of node.childNodes) yield* shownText(child, within);
                if (state?.box) yield* shownText(state.box, mode === "bilingual" ? state.box : within);
            }

            // A selection that reaches into a translation. The page itself is
            // told only of the passages around it, and WebKit's text of one
            // that spans two translations runs on to the end of the page.
            function selected() {
                const selection = window.getSelection();
                if (mode === "original" || !selection?.rangeCount || !selection.getComposedRanges) return null;
                const shadows = items.map(({ host }) => states.get(host)).filter(state => state?.box).map(state => state.root);
                // Safari 17 and 18 know this form alone, and later ones both.
                const range = selection.getComposedRanges(...shadows)[0];
                if (!range || (range.startContainer === range.endContainer && range.startOffset === range.endOffset)) return null;
                const inside = node => shadows.includes(node.getRootNode());
                const light = document.createRange();
                const starts = inside(range.startContainer), ends = inside(range.endContainer);
                if (!starts && !ends) {
                    light.setStart(range.startContainer, range.startOffset);
                    light.setEnd(range.endContainer, range.endOffset);
                    if (!items.some(({ host }) => states.get(host)?.box && light.intersectsNode(host))) return null;
                    // Within one passage of the original, all is as usual.
                    const common = light.commonAncestorContainer;
                    if (items.some(({ host }) => host.contains(common))) return null;
                }
                const pieces = [];
                let open = false;
                const edge = (container, offset) => container.nodeType === Node.TEXT_NODE ? { node: container, offset }
                    : { node: container.childNodes[offset] ?? container, offset: 0 };
                const from = edge(range.startContainer, range.startOffset), to = edge(range.endContainer, range.endOffset);
                const at = (piece, place) => piece === place.node || (isElement(place.node) && place.node.contains(piece));
                for (const root of roots(document)) {
                    for (const { node, within } of shownText(root, root)) {
                        if (!open && at(node, from)) open = true;
                        else if (!open) continue;
                        const last = at(node, to);
                        if (last && to.node !== node) return finish();
                        const start = node === from.node ? from.offset : 0;
                        const end = last ? to.offset : node.length;
                        if (end > start) pieces.push({ node, start, end, within });
                        if (last) return finish();
                    }
                }
                return finish();

                function finish() {
                    let text = "", within = null;
                    for (const piece of pieces) {
                        const words = piece.node.data.slice(piece.start, piece.end).replace(/\s+/g, piece.within.matches("pre") ? "$&" : " ");
                        if (within && within !== piece.within && words.trim()) {
                            const cells = within.matches("td, th") && within.parentElement === piece.within.parentElement;
                            text = text.trimEnd() + (cells ? "\t" : within.matches("li, td, th") && piece.within.matches("li, td, th") ? "\n" : "\n\n");
                        }
                        if (words.trim()) within = piece.within;
                        text += words;
                    }
                    text = text.trim();
                    return text ? { text, pieces } : null;
                }
            }

            document.addEventListener("copy", event => {
                if (event.defaultPrevented || event.target.closest?.(editing)) return;
                const selection = selected();
                if (!selection) return;
                event.clipboardData.setData("text/plain", selection.text);
                event.preventDefault();
            });

            /* ===== Keeping the reader's place ===== */
            const twoPages = () => document.documentElement.classList.contains("two-pages") && document.getElementById("mdpress-leaves");
            function pane() {
                const root = document.getElementById("main-content");
                const own = root && /auto|scroll/.test(getComputedStyle(root).overflowY) && root.scrollHeight > root.clientHeight;
                return own ? root : null;
            }
            const topEdge = scroller => scroller ? scroller.getBoundingClientRect().top
                : document.querySelector(".page-header")?.getBoundingClientRect().bottom ?? 0;
            // The part of a passage that is on screen: its own words or the translation.
            function parts(host) {
                const state = states.get(host);
                const boxes = [];
                if (!state?.source.hidden) {
                    const range = document.createRange();
                    range.selectNodeContents(host);
                    boxes.push(range.getBoundingClientRect());
                }
                if (state?.box) boxes.push(state.box.getBoundingClientRect());
                return boxes;
            }

            let owed = 0;
            // `change` says whether it changed what the page shows.
            function still(change) {
                if (twoPages()) {
                    if (change()) document.dispatchEvent(new Event("mdpress-typography"));
                    return;
                }
                const scroller = pane();
                const page = scroller ?? document.scrollingElement;
                const edge = topEdge(scroller);
                const item = page.scrollTop > 0 && items.find(({ host }) => host.getBoundingClientRect().bottom > edge + 1);
                if (!item) return change();
                const before = parts(item.host);
                const reading = Math.max(0, before.findIndex(box => box.bottom > edge + 1));
                const box = before[reading] ?? item.host.getBoundingClientRect();
                const share = box.top < edge && box.height ? (edge - box.top) / box.height : 0;
                change();
                const after = parts(item.host);
                // The same words where they are still shown, else the ones in their place.
                const now = after[after.length === before.length ? reading : Math.min(reading, after.length - 1)];
                if (!now) return;
                const moved = now.top + share * now.height - (box.top + share * box.height) + owed;
                const from = page.scrollTop;
                if (Math.abs(moved) >= .5) page.scrollBy({ top: moved, behavior: "instant" });
                // A page scrolls by whole points. The rest is made up next
                // time, or many small changes would add up to a line.
                owed = moved - (page.scrollTop - from);
                if (Math.abs(owed) >= 1) owed = 0;
            }

            /* ===== Keeping up with the page ===== */
            let waiting;
            const news = {};
            function tell(event) {
                Object.assign(news, event);
                if (!waiting) return;
                const answer = waiting;
                waiting = null;
                answer(Object.assign({}, news));
                for (const name in news) delete news[name];
            }

            const pending = () => items.filter(({ text }) => !known.has(text) && !taken.has(text));

            function scan() {
                if (mode === "original") return false;
                const found = read(document);
                for (const item of found) item.host = hostOf(item);
                const hosts = new Set(found.map(item => item.host));
                for (const { host } of items) {
                    // The translation stays below a passage being edited. It
                    // does not stand in its place, or the editor is not seen.
                    if (!hosts.has(host) && host.isConnected && (mode === "translated" || !host.querySelector(".mdpress-inline-edit"))) clear(host);
                }
                for (const span of wrapped) if (!span.isConnected) wrapped.delete(span);
                items = found;
                const drawn = items.map(render).includes(true);
                watcher.takeRecords();
                announce();
                progress();
                return drawn;
            }

            function announce() {
                const open = pending();
                if (!open.length) return;
                let sample = "";
                for (const { text } of open) {
                    if (sample.length > 4000) break;
                    sample += text.replace(marker, " ") + "\n";
                }
                tell({ wanted: Array.from(new Set(open.map(item => item.chapter))), sample });
            }

            const watcher = new MutationObserver(records => {
                const own = node => (node.nodeType === Node.ELEMENT_NODE ? node : node.parentElement)?.closest(".mdpress-inline-edit");
                if (records.every(record => own(record.target))) return;
                still(scan);
            });

            const isShown = ({ host }) => {
                const box = host.getBoundingClientRect();
                return box.bottom > 0 && box.top < innerHeight && box.right > 0 && box.left < innerWidth && box.width > 0;
            };

            // Close to the end of a chapter, the next one is worth having ready.
            function progress() {
                if (mode === "original" || !items.length) return;
                const last = items.findLastIndex(isShown);
                if (last < 0 || last + 1 < items.length * .7) return;
                const chapter = items.at(-1).chapter;
                const key = chapter + location.pathname;
                if (near === key || items.some(item => item.chapter === chapter && !known.has(item.text))) return;
                near = key;
                const root = items.at(-1).host.closest("#mdpress-leaves > .content") ?? document;
                tell({ near: chapter, follow: root.querySelector(".page-nav a.next, link[rel~='next'], a[rel~='next']")?.href ?? "" });
            }
            let checking;
            document.addEventListener("scroll", () => {
                checking ??= setTimeout(() => { checking = null; progress(); }, 250);
            }, { passive: true, capture: true });

            // The page has another chapter's text, and is about to go to the
            // reader's place in it.
            document.addEventListener("reader-page-change", scan, true);
            const redress = () => requestAnimationFrame(() => {
                for (const { host } of items) states.get(host)?.box?.querySelectorAll("*").forEach(dress);
            });
            new MutationObserver(redress).observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme", "class"] });
            matchMedia("(prefers-color-scheme: dark)").addEventListener("change", redress);

            window.__mdpressTranslation = {
                start(settings) {
                    // Whoever listened and worked before has gone. What they
                    // took and did not finish is open again.
                    if (settings.anew) {
                        waiting?.(null);
                        waiting = null;
                        taken.clear();
                    }
                    if (language !== settings.language || engine !== settings.engine) { known.clear(); taken.clear(); near = null; }
                    language = settings.language;
                    engine = settings.engine;
                    for (const [text, translation] of Object.entries(settings.known)) known.set(text, translation);
                    settings.taken.forEach(text => taken.add(text));
                    still(() => {
                        mode = settings.mode;
                        return scan();
                    });
                    watcher.observe(document.body, { childList: true, characterData: true, subtree: true });
                    return items.length;
                },
                stop() {
                    if (mode === "original") return;
                    watcher.disconnect();
                    still(() => {
                        mode = "original";
                        items.forEach(({ host }) => clear(host));
                        return true;
                    });
                    for (const span of wrapped) if (span.isConnected) span.replaceWith(...span.childNodes);
                    wrapped.clear();
                    items = [];
                    taken.clear();
                    near = null;
                },
                // Forgets what is known, to translate it again.
                forget() {
                    known.clear();
                    taken.clear();
                    near = null;
                    still(scan);
                },
                // What the page wants done, once there is something.
                event() {
                    waiting?.(null);
                    return new Promise(answer => {
                        waiting = answer;
                        if (Object.keys(news).length) tell({});
                    });
                },
                // The next passages to translate: on the screen first, then on
                // to the end, then what is above.
                next(size) {
                    const open = pending();
                    if (!open.length) return [];
                    const first = items.indexOf(items.find(isShown));
                    const order = [...open.filter(item => items.indexOf(item) >= first), ...open.filter(item => items.indexOf(item) < first)];
                    const batch = [];
                    let length = 0;
                    for (const item of order) {
                        if (taken.has(item.text)) continue;
                        if (batch.length && length + item.text.length > size) break;
                        length += item.text.length;
                        taken.add(item.text);
                        batch.push({ text: item.text, chapter: item.chapter });
                    }
                    const before = items[items.findIndex(item => item.text === batch[0].text) - 1];
                    batch[0].before = before?.text.replace(marker, " ").slice(-300) ?? "";
                    return batch;
                },
                // An empty translation leaves the passage as it is.
                learn(pairs) {
                    const changed = new Set();
                    for (const [text, translation] of Object.entries(pairs)) {
                        known.set(text, translation);
                        taken.delete(text);
                        changed.add(text);
                    }
                    const drawn = items.filter(item => changed.has(item.text));
                    if (drawn.length) still(() => drawn.map(render).includes(true));
                    progress();
                    return drawn.length;
                },
                take(texts) { texts.forEach(text => taken.add(text)); },
                // Gives back passages that were not translated after all.
                release(texts) {
                    if (texts) texts.forEach(text => taken.delete(text));
                    else taken.clear();
                },
                announce,
                selected,
                count() {
                    const open = items.filter(({ text }) => !known.has(text));
                    return { total: items.length, open: open.length, waiting: open.some(isShown) };
                },
                texts() { return items.map(({ text, chapter }) => ({ text, chapter })); },
                // The passages of a page that is not open.
                read(source, type) {
                    return read(new DOMParser().parseFromString(source, type))
                        .map(({ text }) => text).filter(text => !known.has(text));
                }
            };
        })()
        """#
}
