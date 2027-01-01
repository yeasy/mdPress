import WebKit

@MainActor
enum ReaderInlineEditBridge {
    static let bundledEditor = Bundle.main.resourceURL.map { $0.appendingPathComponent("LivePreview/editor.bundle.js") }
        .flatMap(editorScript)

    /// The Mermaid library the app ships beside the editor, loaded into a
    /// reading page only when one of its diagrams opens for editing.
    static let mermaidScript = Bundle.main.resourceURL
        .flatMap { try? String(contentsOf: $0.appendingPathComponent("LivePreview/mermaid.min.js"), encoding: .utf8) }
        .map { $0 + "\n;0" }

    /// Whether a block's Markdown is a Mermaid fence.
    static func isMermaid(_ value: String) -> Bool {
        value.range(of: #"^[ \t]*(`{3,}|~{3,})[ \t]*mermaid\b"#, options: [.regularExpression, .caseInsensitive]) != nil
    }

    static func editorScript(at url: URL) -> WKUserScript? {
        guard let source = try? String(contentsOf: url, encoding: .utf8) else { return nil }
        return WKUserScript(source: source, injectionTime: .atDocumentEnd, forMainFrameOnly: true,
                            in: ReaderPositionBridge.world)
    }

    /// Opens the passage marked `marker` for editing, with the line ends its page
    /// has. The scripts that choose them run in the page, out of the editor's reach.
    static func open(token: String, value: String, marker: String, caret: Int?, in view: WKWebView,
                     completion: @escaping @MainActor (Bool) -> Void) {
        view.callAsyncJavaScript(#"""
            if (typeof mdpress === "undefined" || !mdpress.phraseLines) return null;
            const block = [...document.querySelectorAll("#main-content [data-mdpress-inline]")].find(block => block.dataset.mdpressInline === marker);
            return { lines: block ? mdpress.phraseLines(block) : null, breaks: mdpress.phraseBreaks(value) };
            """#, arguments: ["marker": marker, "value": value], in: nil, in: .page) { layout in
            view.callAsyncJavaScript("return window.__mdpressOpenInline?.(token, value, caret, layout)",
                                     arguments: ["token": token, "value": value, "caret": caret as Any? ?? NSNull(),
                                                 "layout": (try? layout.get()) ?? NSNull()],
                                     in: nil, in: ReaderPositionBridge.world) { result in
                completion((try? result.get()) as? Bool == true)
            }
        }
    }

    static let script = WKUserScript(source: #"""
        (() => {
            let settings;
            let editor;
            let candidate;
            let nextChoice;
            let notice;
            let layoutFrame;
            let nextToken = 0;

            function post(values, position = window.__mdpressCapturePosition?.()) {
                if (position) window.webkit.messageHandlers.mdpressReadingPosition.postMessage({ ...position, ...values });
            }

            function control(text, action) {
                const button = document.createElement("button");
                button.type = "button";
                button.textContent = text;
                button.addEventListener("click", event => { event.stopPropagation(); action(); });
                return button;
            }

            // A flag set on compositionstart can outlive the composition when
            // WebKit never sends compositionend; the passage editor knows for
            // certain, so ask it.
            function isComposing(field) {
                if (field?.liveComposing) field.composing = field.liveComposing();
                return !!field?.composing;
            }

            function send(action, field = editor) {
                if (!field) return;
                // Cancel discards the draft, so a composition in progress
                // cannot be lost by it and must never block it.
                if (action !== "cancel" && isComposing(field)) {
                    // Done or Save clicked mid-composition runs once it ends.
                    if (action !== "input") field.deferred = action;
                    return;
                }
                if (action === "done") {
                    if (field.finishing) return;
                    field.finishing = true;
                }
                post({ inlineEvent: { token: field.token, action, value: field.value() } });
            }

            function finishAtBlankSpace(event) {
                if (!editor || !settings.autosave || editor.failed || !event.isTrusted || event.defaultPrevented ||
                    event.button !== 0 || event.detail !== 1 || event.metaKey || event.ctrlKey || event.shiftKey ||
                    event.altKey || window.getSelection()?.isCollapsed === false) return;
                // Blank space beside a line of the edited text places the caret
                // there, as in any editor; only the page margins finish.
                if (editor.wrapper.contains(event.target)) return;
                const article = editor.block.closest("#main-content, #mdpress-leaves > .content");
                if (!article) return;
                // The box around the sections of a chapter takes no room of its
                // own on the scrolling page. Two facing pages are that box.
                const leaves = article.closest("#mdpress-leaves");
                const outer = leaves ?? article;
                if (event.target !== outer && event.target !== outer.parentElement &&
                    event.target !== article && !(leaves && event.target.parentElement === leaves)) return;
                const page = document.documentElement.classList.contains("two-pages") ? outer : article;
                const { left, right } = page.getBoundingClientRect();
                const style = getComputedStyle(page);
                const textLeft = left + parseFloat(style.borderLeftWidth) + parseFloat(style.paddingLeft);
                const textRight = right - parseFloat(style.borderRightWidth) - parseFloat(style.paddingRight);
                if (event.clientX < textLeft || event.clientX > textRight) send("done");
            }

            function dismissNotice() {
                notice?.remove();
                notice = undefined;
            }

            function introduceStyle() {
                if (document.getElementById("mdpress-inline-style")) return;
                const style = document.createElement("style");
                style.id = "mdpress-inline-style";
                style.textContent = `
                    .mdpress-inline-edit { display: block; }
                    :is(#main-content, #mdpress-leaves) .mdpress-inline-hidden { display: none; }
                    .mdpress-inline-text {
                        display: block;
                        width: 100%;
                        box-sizing: border-box;
                        resize: none;
                        padding: 0;
                        border: 0;
                        outline: none;
                        background: transparent;
                        color: inherit;
                        font: inherit;
                        text-align: inherit;
                        caret-color: var(--color-accent, AccentColor);
                        field-sizing: content;
                    }
                    .mdpress-inline-raw { font-family: ui-monospace, monospace; }
                    .mdpress-inline-table { white-space: pre; overflow-x: auto; }
                    .mdpress-inline-edit .cm-editor,
                    .mdpress-inline-edit .cm-scroller,
                    .mdpress-inline-edit .cm-content {
                        font: inherit;
                        letter-spacing: inherit;
                        color: inherit;
                        background: transparent;
                        margin: 0;
                        padding: 0;
                        border: 0;
                        outline: none;
                    }
                    .mdpress-inline-edit .cm-scroller { overflow: visible; }
                    .mdpress-inline-edit .cm-content {
                        flex: 1 1 100%;
                        min-width: 0;
                        caret-color: var(--color-accent, AccentColor);
                        overflow-wrap: inherit;
                    }
                    .mdpress-inline-edit .cm-content .cm-line { padding: 0; }
                    .mdpress-inline-edit .cm-cursor { border-left: 2px solid var(--color-accent, AccentColor); margin-left: -1px; }
                    .mdpress-inline-edit .cm-selectionBackground,
                    .mdpress-inline-edit .cm-editor.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground {
                        background: color-mix(in srgb, var(--color-accent, Highlight) 29%, transparent);
                    }
                    .mdpress-inline-edit .md-block-mermaid { padding-block: .5rem; text-align: center; }
                    .mdpress-inline-edit .md-block-mermaid > svg { display: inline-block; max-width: 100%; height: auto; }
                    .mdpress-inline-edit .md-block-mermaid > pre { display: inline-block; text-align: left; }
                    .mdpress-inline-edit .md-mermaid-live { margin-top: .35rem; border-top: 1px dashed color-mix(in srgb, currentColor 25%, transparent); }
                    .mdpress-inline-edit .md-mermaid-pending > svg { opacity: .55; }
                    .mdpress-inline-edit .md-mermaid-error {
                        \#(ReaderLook.badCSS)
                        font: .8125rem/1.45 ui-monospace, monospace;
                        white-space: pre-wrap;
                        text-align: left;
                    }
                    .mdpress-inline-panel {
                        position: fixed;
                        z-index: 1300;
                        box-sizing: border-box;
                        max-width: min(29rem, calc(100vw - 20px));
                        display: flex;
                        align-items: center;
                        gap: .25rem;
                        flex-wrap: wrap;
                        padding: .3rem;
                        background: var(--reader-paper, Canvas);
                        color: var(--reader-ink, CanvasText);
                        border: 1px solid var(--reader-line, GrayText);
                        border-radius: var(--corner-m, 8px);
                        box-shadow: 0 4px 16px var(--reader-shade, #0002);
                        color-scheme: light;
                        font: normal .8125rem/1.35 -apple-system, BlinkMacSystemFont, sans-serif;
                    }
                    html[data-theme="dark"] .mdpress-inline-panel { color-scheme: dark; }
                    .mdpress-inline-panel[hidden] { display: none; }
                    .mdpress-inline-panel [role="status"] {
                        padding: 0 .42rem;
                        overflow-wrap: anywhere;
                    }
                    .mdpress-inline-panel button {
                        min-height: 28px;
                        padding: .25rem .48rem;
                        border: 0;
                        border-radius: var(--corner-s, 4px);
                        background: transparent;
                        color: inherit;
                        font: inherit;
                        cursor: pointer;
                    }
                    .mdpress-inline-panel button:first-of-type {
                        color: var(--color-link, LinkText);
                        font-weight: 600;
                    }
                    .mdpress-inline-panel button:hover {
                        background: var(--reader-hover, color-mix(in srgb, CanvasText 8%, Canvas));
                    }
                    .mdpress-inline-panel button:disabled { opacity: .5; cursor: default; }
                    .mdpress-inline-panel button:focus-visible {
                        outline: 2px solid var(--color-accent, AccentColor);
                        outline-offset: -2px;
                    }
                `;
                document.head.append(style);
            }

            function positionPanel(panel, bounds) {
                const edge = 10;
                const header = document.querySelector(".page-header")?.getBoundingClientRect();
                const top = Math.max(edge, (header?.bottom ?? 0) + 4);
                const maxX = Math.max(edge, innerWidth - panel.offsetWidth - edge);
                const maxY = Math.max(top, innerHeight - panel.offsetHeight - edge);
                const below = bounds.bottom + 6;
                const y = below > maxY ? bounds.top - panel.offsetHeight - 6 : below;
                panel.style.left = `${Math.max(edge, Math.min(bounds.left, maxX))}px`;
                panel.style.top = `${Math.max(top, Math.min(y, maxY))}px`;
            }

            function positionControls() {
                if (editor && !editor.tools.hidden) {
                    positionPanel(editor.tools, (editor.text.closest(".mdpress-diagram-edit > .cm-editor") ?? editor.text).getBoundingClientRect());
                }
            }

            function handleViewportChange() {
                dismissNotice();
                if (!editor || editor.tools.hidden || layoutFrame !== undefined) return;
                layoutFrame = requestAnimationFrame(() => {
                    layoutFrame = undefined;
                    positionControls();
                });
            }

            function showNotice(message) {
                dismissNotice();
                if (!candidate?.block.isConnected) return false;
                introduceStyle();
                notice = document.createElement("div");
                notice.id = "mdpress-inline-notice";
                notice.className = "mdpress-inline-panel";
                const label = document.createElement("span");
                label.setAttribute("role", "status");
                label.textContent = message;
                const edit = candidate.edit;
                notice.append(label, control(settings.open, () => { dismissNotice(); post({ edit }); }),
                    control(settings.dismiss, dismissNotice));
                document.body.append(notice);
                positionPanel(notice, candidate.block.getBoundingClientRect());
                return true;
            }

            const proseParagraph = block => block?.matches("p[data-mdpress-inline]") && !block.closest("blockquote, li, .alert");
            const place = marker => {
                const [revision, from, length] = marker.split(":");
                return { revision, from: Number(from), to: Number(from) + Number(length) };
            };

            // Backspace at the start of a paragraph joins it to the one before
            // it, and Delete at its end the one after: both open as one
            // passage, and the blank lines between them go.
            function joinAdjacent(field, forward) {
                if (!field.atEdge?.(forward ? "ArrowRight" : "Backspace")) return false;
                const here = forward ? field.last : field.block;
                if (!proseParagraph(here)) return false;
                // Paragraphs emptied or joined a moment ago are still on the page, hidden.
                const passed = [];
                const step = block => forward ? block.nextElementSibling : block.previousElementSibling;
                let other = step(here);
                for (; other?.classList.contains("mdpress-inline-hidden"); other = step(other)) passed.push(other);
                const pictured = other && Array.from(other.querySelectorAll("img, svg, math")).some(picture =>
                    !picture.closest(".mdpress-inline-edit, .katex") || picture.closest(".katex-display"));
                if (!proseParagraph(other) || pictured || !other.textContent.trim()) {
                    return !field.value().trim() && !!window.__mdpressEditAdjacent?.(here, forward);
                }
                const own = place(field.marker), next = place(other.dataset.mdpressInline);
                const [before, after] = forward ? [own, next] : [next, own];
                if (own.revision !== next.revision || !(after.from > before.to) || after.to - before.from > 32768) return false;
                const within = (inner, outer) => inner.from >= outer.from && inner.to <= outer.to;
                const between = { from: before.to, to: after.from };
                const emptied = passed.filter(block => block.dataset.mdpressInline).map(block => place(block.dataset.mdpressInline))
                    .filter((block, _, all) => within(block, between) && !all.some(other => other !== block && within(block, other)));
                const gap = emptied.reduce((left, { from, to }) => left - (to - from), after.from - before.to);
                const first = forward ? field.block : other;
                const span = { marker: `${own.revision}:${before.from}:${after.to - before.from}`,
                               last: forward ? other : field.last, join: { forward, gap, text: field.value().length, field } };
                nextChoice = { token: field.token, open: () => window.__mdpressEditJoined?.(first, span) };
                // What is typed before the two are open goes after the seam.
                field.held = "";
                if (!field.switching) {
                    field.switching = true;
                    post({ inlineEvent: { token: field.token, action: "switch", typing: true } });
                }
                return true;
            }

            function holdText(event) {
                if (editor?.held === undefined || !editor.wrapper.contains(event.target)) return;
                // A composition cannot be canceled; the editor does not close during one.
                if (event.inputType === "insertCompositionText") return;
                if (event.type === "keydown") {
                    if (event.key === "Backspace") editor.held = editor.held.slice(0, -1);
                    else if (event.key === "Enter") editor.held += "\n";
                    else return;
                } else editor.held += event.data ?? "";
                event.preventDefault();
                event.stopImmediatePropagation();
            }
            document.addEventListener("keydown", holdText, true);
            document.addEventListener("beforeinput", holdText, true);

            function joinOpened({ view, insertText }, { forward, gap, text, field }) {
                const value = view.state.doc.toString();
                const from = forward ? text : value.length - text - gap;
                const blank = value.slice(from, from + gap);
                // Anything else between them, such as a comment, stays.
                const joined = !blank.trim() && blank.split("\n").length > 2;
                view.dispatch({ changes: joined ? { from, to: from + gap } : [],
                                selection: { anchor: joined || forward ? from : from + gap },
                                scrollIntoView: true, userEvent: "delete.join" });
                if (field.held) insertText(field.held);
            }

            const arrows = { ArrowLeft: false, ArrowUp: false, ArrowRight: true, ArrowDown: true };

            window.__mdpressConfigureInline = value => { settings = value; };
            // mdPress loads Mermaid into this page itself before a diagram opens.
            window.__mdpressLoadMermaid = () => Promise.resolve();

            // What a passage edited across blocks covers after its first
            // block: each element wholly within it, a list item or list that
            // ends with its last block included, so no empty bullet is left.
            function spanned(first, last) {
                let end = last;
                while (end.parentElement && !end.parentElement.matches("#main-content") &&
                       !end.parentElement.contains(first) && end.parentElement.lastElementChild === end) {
                    end = end.parentElement;
                }
                const range = document.createRange();
                range.setStartAfter(first);
                range.setEndAfter(end);
                const covered = [];
                const visit = parent => {
                    for (const child of parent.children) {
                        const bounds = document.createRange();
                        bounds.selectNode(child);
                        if (range.compareBoundaryPoints(Range.START_TO_START, bounds) <= 0 &&
                            range.compareBoundaryPoints(Range.END_TO_END, bounds) >= 0) covered.push(child);
                        else if (range.intersectsNode(child)) visit(child);
                    }
                };
                visit(range.commonAncestorContainer);
                return covered;
            }

            window.__mdpressInlineChoose = (clickedBlock, node, edit, offset, position, replace = null, span = null, hit = null) => {
                if (!settings) return false;
                if (editor) {
                    if (!isComposing(editor)) {
                        nextChoice = { token: editor.token, open: () =>
                            window.__mdpressInlineChoose(clickedBlock, node, edit, offset, position, replace, span, hit) };
                        if (!editor.switching) {
                            editor.switching = true;
                            send("switch");
                        }
                    }
                    return true;
                }
                // The next letters of a word typed over a selection can come
                // before its passage opens. mdPress hands them over with the first.
                if (replace && candidate?.replace?.text === replace.text && candidate.node === node &&
                    performance.now() - candidate.chosen < 2000) return true;
                dismissNotice();
                const block = node.parentElement?.closest("[data-mdpress-inline]");
                const token = "edit-" + (++nextToken);
                candidate = { token, block: block ?? clickedBlock, node, offset, edit, replace, span, hit, chosen: performance.now() };
                if (settings.sampleMessage) return showNotice(settings.sampleMessage);
                if (!block || !block.contains(node) || (span && !span.last.isConnected)) return true;
                post({ inlineRequest: { token, source: edit.source, marker: span?.marker ?? block.dataset.mdpressInline,
                                        typing: !!replace || !!span?.join },
                       inlineFallback: edit }, position);
                return true;
            };

            window.__mdpressInlineUnavailable = (token, message) => {
                if (candidate?.token !== token) return false;
                return showNotice(message);
            };

            window.__mdpressInlineSwitched = (token, closed) => {
                if (nextChoice?.token !== token) return;
                const next = nextChoice;
                nextChoice = undefined;
                if (editor?.token === token) {
                    editor.switching = false;
                    const { held } = editor;
                    delete editor.held;
                    if (held) editor.insertText?.(held);
                }
                if (closed && !editor) next.open();
            };

            function updateControls() {
                editor.tools.hidden = settings.autosave && !editor.failed;
                editor.done.textContent = settings.autosave ? settings.done : settings.save;
                editor.done.hidden = editor.needsReview;
                editor.cancel.hidden = editor.needsReview;
                editor.reload.textContent = editor.conflict ? settings.reloadConfirm : settings.reload;
                editor.reload.hidden = !editor.needsReview;
                editor.overwrite.hidden = !editor.conflict;
                editor.overwrite.disabled = !editor.canOverwrite;
                positionControls();
            }

            window.__mdpressInlineAutosave = enabled => {
                if (settings) settings.autosave = enabled;
                if (editor) updateControls();
            };

            // The page can style a block by what it holds, such as a paragraph
            // that is nothing but a caption. It looks the same with the editor inside.
            const look = ["textAlign", "fontSize", "lineHeight", "color", "marginTop", "marginBottom"];
            function keepLook(block, change) {
                const style = getComputedStyle(block);
                const before = look.map(name => style[name]);
                change();
                const changed = look.filter((name, i) => style[name] !== before[i]);
                for (const name of changed) block.style[name] = before[look.indexOf(name)];
            }
            function dropLook(block) {
                if (!block.hasAttribute("style")) return;
                for (const name of look) block.style[name] = "";
                if (!block.getAttribute("style")) block.removeAttribute("style");
            }

            // layout has the lines of the passage on its page, and where they may end.
            window.__mdpressOpenInline = (token, value, caretHint, layout) => {
                if (settings?.sampleMessage || editor || candidate?.token !== token || !candidate.node.isConnected ||
                    !candidate.block.contains(candidate.node)) return false;
                introduceStyle();
                const { block, node, offset, replace, span, hit } = candidate;
                const rendered = document.createDocumentFragment();
                const savedText = block.textContent;
                let wrapper = document.createElement("span");
                wrapper.className = "mdpress-inline-edit";
                const tools = document.createElement("div");
                tools.className = "mdpress-inline-panel mdpress-inline-controls";
                tools.id = "mdpress-inline-controls";
                tools.hidden = true;
                tools.setAttribute("role", "group");
                tools.setAttribute("aria-label", settings.label);
                const status = document.createElement("span");
                status.setAttribute("role", "status");
                const field = { token, block, rendered, wrapper, tools, status, original: value, composing: false, needsReview: false,
                                marker: span?.marker ?? block.dataset.mdpressInline, last: span?.last ?? block };
                // Emptied a moment ago, the block shows again while it is edited.
                field.gone = block.classList.contains("mdpress-inline-hidden");
                block.classList.remove("mdpress-inline-hidden");
                field.fallback = control(settings.open, () => send("transfer", field));
                field.fallback.hidden = true;
                field.done = control("", () => send("done", field));
                field.cancel = control(settings.cancel, () => send("cancel", field));
                field.reload = control(settings.reload, () => send("reload", field));
                field.overwrite = control(settings.overwrite, () => send("overwrite", field));
                tools.append(field.done, field.cancel, field.reload, field.overwrite, field.fallback, status);
                // A diagram opens as its fence, the caret in its code. Its
                // drawing stays, and is drawn again as the code changes.
                const diagram = !!block.querySelector(".mermaid-diagram, .mermaid") &&
                    /^[ \t]*(`{3,}|~{3,})[ \t]*mermaid\b/i.test(value);
                const nodeStart = value.indexOf(node.data);
                const caret = diagram ? Math.max(0, value.indexOf("\n") + 1)
                    : Number.isInteger(caretHint) && caretHint >= 0 && caretHint <= value.length ? caretHint
                    : nodeStart >= 0 && nodeStart === value.lastIndexOf(node.data)
                        ? nodeStart + offset : Math.min(offset, value.length);
                // A passage saved a moment ago still shows its editor, whose
                // own images are not part of the text. The editor draws the
                // formulas within a line itself.
                const pictured = Array.from(block.querySelectorAll("img, svg, math")).some(picture =>
                    !picture.closest(".mdpress-inline-edit") && (!picture.closest(".katex") || picture.closest(".katex-display")));
                const prose = !!span || block.matches("p, span, li, h1, h2, h3, h4, h5, h6") && !pictured;
                const code = !span && !diagram && !block.matches("table") && !!block.querySelector("pre > code");
                const shouldFinish = focus => document.hasFocus() && editor === field && settings.autosave && !field.failed
                    && !wrapper.contains(focus) && !tools.contains(focus) && !field.owns?.(focus);
                const keyDown = event => {
                    if (event.isComposing || event.keyCode === 229) return false;
                    // A key outside any composition proves an earlier one ended.
                    field.composing = false;
                    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "s") send("save", field);
                    else if (event.key === "Escape" && !field.needsReview) send("cancel", field);
                    else if ((event.metaKey || event.ctrlKey) && event.key === "Enter") send("done", field);
                    // Tab goes to the next cell of a table, unless its file changed elsewhere.
                    else if (event.key === "Tab" && !event.shiftKey && !tools.hidden && (!table || field.needsReview)) {
                        (field.needsReview ? field.reload : field.done).focus({ preventScroll: true });
                    }
                    else if ((event.key === "Backspace" || event.key === "Delete") && !event.shiftKey && !event.altKey &&
                             !event.metaKey && !event.ctrlKey) {
                        if (table || field.needsReview || !joinAdjacent(field, event.key === "Delete")) return false;
                    }
                    // An arrow key past the start or end of the passage moves
                    // on to the block before or after it, as in an editor.
                    else if (!(event.key in arrows) || event.shiftKey || event.altKey || event.metaKey || event.ctrlKey ||
                             field.needsReview) return false;
                    else {
                        const edge = field.atEdge?.(event.key);
                        const forward = arrows[event.key];
                        if (!edge || !window.__mdpressEditAdjacent?.(forward ? field.last : block,
                                                                     forward, edge.x)) return false;
                    }
                    event.preventDefault();
                    event.stopPropagation();
                    return true;
                };
                // A table is edited where it stands, one cell at a time.
                const table = !span && block.matches("table") && window.__mdpressCreateTableEditor?.(block, value, {
                    caret, hit, select: replace, label: settings.label, chinese: !!settings.chinese,
                    onChange: () => send("input", field), onKeyDown: keyDown,
                });
                const live = table || (prose || diagram || code) && window.__mdpressCreatePassageEditor?.(wrapper, value, {
                    caret, hit, select: replace, label: settings.label, compactSoftBreaks: !diagram && !code && block.matches("p, span, li"),
                    page: span ? null : window.__mdpressReadPage?.(block, value, wrapper),
                    pageLines: span || diagram || code ? null : layout?.lines, pageBreaks: layout?.breaks,
                    paragraphBreaks: block.matches("p") && !block.closest("li, blockquote, .alert"),
                    onChange: () => send("input", field), onKeyDown: keyDown,
                });
                if (live) {
                    field.text = live.element;
                    field.value = live.value;
                    field.liveComposing = live.composing;
                    field.settle = live.settle;
                    field.atEdge = live.atEdge;
                    field.destroy = live.destroy;
                    field.owns = live.owns;
                    field.insertText = live.insertText;
                } else {
                    const text = document.createElement("textarea");
                    text.className = prose ? "mdpress-inline-text" : "mdpress-inline-text mdpress-inline-raw";
                    text.value = value;
                    text.rows = Math.min(12, value.split("\n").length);
                    text.spellcheck = false;
                    text.setAttribute("aria-label", settings.label);
                    text.setAttribute("aria-keyshortcuts", "Meta+Enter Escape Meta+S");
                    text.addEventListener("input", event => {
                        text.rows = Math.min(12, text.value.split("\n").length);
                        if (!event.isComposing) send("input", field);
                    });
                    text.addEventListener("keydown", keyDown);
                    const found = replace ? value.indexOf(replace.text, Math.max(0, caret - replace.text.length)) : -1;
                    if (found >= 0) text.setSelectionRange(found, found + replace.text.length);
                    else text.setSelectionRange(caret, caret);
                    wrapper.append(text);
                    field.text = text;
                    field.value = () => text.value;
                    field.atEdge = key => {
                        const { selectionStart: start, selectionEnd: end, value } = text;
                        if (start !== end) return null;
                        const edge = key === "ArrowLeft" || key === "Backspace" ? start === 0 : key === "ArrowRight" ? start === value.length
                            : key === "ArrowUp" ? !value.slice(0, start).includes("\n") : !value.slice(start).includes("\n");
                        return edge ? {} : null;
                    };
                }
                // What an edit before this one hid stays hidden after it.
                field.covered = span ? spanned(block, span.last).filter(element => !element.classList.contains("mdpress-inline-hidden")) : [];
                for (const element of field.covered) element.classList.add("mdpress-inline-hidden");
                if (table) {
                    field.wrapper = wrapper = table.element;
                    block.classList.add("mdpress-inline-hidden");
                } else if (block.matches("table")) {
                    // The source takes the table's place at no less than its
                    // height, one row to a line, so nothing below it moves.
                    field.text.classList.add("mdpress-inline-table");
                    field.text.style.minHeight = `${block.getBoundingClientRect().height}px`;
                    block.classList.add("mdpress-inline-hidden");
                    block.before(wrapper);
                } else {
                    keepLook(block, () => {
                        while (block.firstChild) rendered.append(block.firstChild);
                        block.append(wrapper);
                    });
                }
                wrapper.dataset.savedText = savedText;
                document.body.append(tools);
                editor = field;
                updateControls();
                const text = field.text;
                text.setAttribute("aria-controls", tools.id);
                text.addEventListener("compositionstart", () => {
                    field.composing = true;
                    post({ inlineEvent: { token, action: "compose" } });
                });
                text.addEventListener("compositionend", () => requestAnimationFrame(() => {
                    field.composing = false;
                    const deferred = field.deferred;
                    field.deferred = null;
                    if (editor !== field) return;
                    send(deferred ?? (shouldFinish(document.activeElement) ? "done" : "input"), field);
                }));
                text.addEventListener("blur", event => {
                    // Leaving the field ends any composition in it.
                    if (!field.liveComposing) field.composing = false;
                    if (event.relatedTarget) {
                        if (shouldFinish(event.relatedTarget)) send("done", field);
                    } else {
                        // Native controls can take focus without navigating away from the editor.
                        requestAnimationFrame(() => { if (shouldFinish(document.activeElement)) send("done", field); });
                    }
                }, true); // The caret of a table is in one of its cells.
                if (live) live.focus();
                else text.focus({ preventScroll: true });
                if (span?.join && live?.view) joinOpened(live, span.join);
                return true;
            };

            window.__mdpressInlineSnapshot = () => editor ? {
                token: editor.token, value: editor.value(), composing: isComposing(editor)
            } : null;

            window.__mdpressInlineUpdate = (token, message, failed, close, conflict = false, canOverwrite = false, reload = false,
                                            saved = false) => {
                if (editor?.token !== token) return false;
                if (!close) {
                    editor.status.textContent = message;
                    editor.fallback.hidden = !failed || reload;
                    editor.failed = failed;
                    editor.conflict = conflict;
                    editor.needsReview = conflict || reload;
                    editor.canOverwrite = canOverwrite;
                    if (failed) editor.finishing = false;
                    updateControls();
                    return true;
                }
                const field = editor;
                editor = undefined;
                candidate = undefined;
                const next = nextChoice?.token === token ? nextChoice : undefined;
                nextChoice = undefined;
                const y = window.scrollY;
                field.tools.remove();
                // A saved change keeps its words on screen until the page is
                // rendered again; the old rendering would flash the old text.
                if (saved && field.settle && field.value() !== field.original && field.value().trim()) {
                    field.settle();
                    // The block now shows all of what was edited as one.
                    field.block.dataset.mdpressInline = field.marker;
                } else if (saved && field.block.matches("table") && field.value() !== field.original && field.value().trim()) {
                    // A saved table keeps its source on screen, at the same
                    // height, until the page is rendered again: hiding it would
                    // close the gap and open it again a moment later.
                    field.text.readOnly = true;
                } else if (saved && field.value() !== field.original) {
                    // A passage saved empty leaves no blank line behind, nor
                    // a bullet or quote with nothing in it.
                    field.destroy?.();
                    field.wrapper.replaceWith(field.rendered);
                    field.block.dataset.mdpressInline = field.marker;
                    let gone = field.block;
                    while (gone.parentElement?.matches("li, blockquote") && gone.parentElement.children.length === 1) {
                        gone = gone.parentElement;
                    }
                    gone.classList.add("mdpress-inline-hidden");
                } else {
                    field.destroy?.();
                    field.wrapper.replaceWith(field.rendered);
                    dropLook(field.block);
                    field.block.classList.toggle("mdpress-inline-hidden", field.gone);
                    for (const element of field.covered) element.classList.remove("mdpress-inline-hidden");
                }
                if (window.scrollY !== y) window.scrollTo({ top: y, behavior: "instant" });
                next?.open();
                return true;
            };
            window.addEventListener("scroll", handleViewportChange, { passive: true });
            window.addEventListener("resize", handleViewportChange);
            // Two facing pages can become one column, and the other way round.
            document.addEventListener("mdpress-pages", handleViewportChange);
            document.addEventListener("click", finishAtBlankSpace);
            document.addEventListener("keydown", event => {
                if (event.key === "Escape" && notice) dismissNotice();
            });
        })()
        """#, injectionTime: .atDocumentEnd, forMainFrameOnly: true, in: ReaderPositionBridge.world)

    static var labels: [String: Any] {
        [
            "label": words("Edit Markdown in this block", "编辑此处 Markdown"),
            "chinese": words("", "zh"),
            "linkHint": words("Command-click to open link", "按住 ⌘ 点击打开链接"),
            "open": words("Open Markdown Editor", "打开 Markdown 编辑器"),
            "dismiss": words("Dismiss", "关闭提示"),
            "done": words("Done", "完成"),
            "save": words("Save and Close", "保存并关闭"),
            "cancel": words("Cancel", "取消"),
            "reload": words("Reload", "重新加载"),
            "reloadConfirm": words("Reload…", "重新加载…"),
            "overwrite": words("Overwrite File…", "覆盖文件…"),
        ]
    }

    static var sampleLabels: [String: Any] {
        [
            "sampleMessage": words("Make a copy to edit this sample.", "创建副本后即可编辑示例。"),
            "open": words("Create Editable Copy…", "创建可编辑副本…"),
            "dismiss": words("Dismiss", "关闭提示"),
        ]
    }
}
