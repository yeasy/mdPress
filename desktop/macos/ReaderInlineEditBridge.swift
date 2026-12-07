import WebKit

@MainActor
enum ReaderInlineEditBridge {
    static let bundledEditor = Bundle.main.resourceURL.map { $0.appendingPathComponent("LivePreview/editor.bundle.js") }
        .flatMap(editorScript)

    static func editorScript(at url: URL) -> WKUserScript? {
        guard let source = try? String(contentsOf: url, encoding: .utf8) else { return nil }
        return WKUserScript(source: source, injectionTime: .atDocumentEnd, forMainFrameOnly: true,
                            in: ReaderPositionBridge.world)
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

            function besideVisualLine(line, x, y) {
                const walker = document.createTreeWalker(line, NodeFilter.SHOW_TEXT);
                const range = document.createRange();
                let left = Infinity;
                let right = -Infinity;
                for (let node = walker.nextNode(); node; node = walker.nextNode()) {
                    const start = node.length - node.data.trimStart().length;
                    const end = node.data.trimEnd().length;
                    if (start >= end) continue;
                    range.setStart(node, start);
                    range.setEnd(node, end);
                    for (const rect of range.getClientRects()) {
                        if (rect.width <= 0 || y < rect.top || y > rect.bottom) continue;
                        left = Math.min(left, rect.left);
                        right = Math.max(right, rect.right);
                    }
                }
                return left <= right && (x < left || x > right);
            }

            // Where a press lands is judged before the editor handles it:
            // placing the caret can reveal Markdown syntax and reflow the
            // line, so by the click the text under the pointer has moved.
            let press;
            function notePress(event) {
                press = undefined;
                const line = editor && event.target.closest?.(".cm-line");
                if (!line || !editor.text.contains(line)) return;
                press = { x: event.clientX, y: event.clientY, beside: besideVisualLine(line, event.clientX, event.clientY) };
            }

            function finishAtBlankSpace(event) {
                const pressed = press;
                press = undefined;
                if (!editor || !settings.autosave || editor.failed || !event.isTrusted || event.defaultPrevented ||
                    event.button !== 0 || event.detail !== 1 || event.metaKey || event.ctrlKey || event.shiftKey ||
                    event.altKey || window.getSelection()?.isCollapsed === false) return;
                if (pressed) {
                    if (pressed.beside && Math.abs(pressed.x - event.clientX) <= 4 && Math.abs(pressed.y - event.clientY) <= 4) {
                        send("done");
                    }
                    return;
                }
                const line = event.target.closest?.(".cm-line");
                if (line && editor.text.contains(line)) return;
                const page = editor.block.closest("#main-content");
                if (!page || (event.target !== page && event.target !== page.parentElement)) return;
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
                    #main-content .mdpress-inline-hidden { display: none; }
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
                    .mdpress-inline-edit .md-strong { font-weight: bolder; }
                    .mdpress-inline-edit .md-emphasis { font-style: italic; }
                    .mdpress-inline-edit .md-strikethrough { text-decoration: line-through; }
                    .mdpress-inline-edit .md-link { color: var(--color-link, LinkText); text-decoration: underline; }
                    .mdpress-inline-edit .md-code { font-family: ui-monospace, monospace; }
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
                        background: Canvas;
                        color: CanvasText;
                        border: 1px solid GrayText;
                        border-color: color-mix(in srgb, CanvasText 18%, Canvas);
                        border-radius: .6rem;
                        box-shadow: 0 4px 16px #0002;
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
                        border-radius: .3rem;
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
                        background: color-mix(in srgb, CanvasText 8%, Canvas);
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
                    positionPanel(editor.tools, editor.text.getBoundingClientRect());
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

            window.__mdpressConfigureInline = value => { settings = value; };

            window.__mdpressInlineChoose = (clickedBlock, node, edit, offset, position) => {
                if (!settings) return false;
                if (editor) {
                    if (!isComposing(editor)) {
                        nextChoice = { token: editor.token, open: () =>
                            window.__mdpressInlineChoose(clickedBlock, node, edit, offset, position) };
                        if (!editor.switching) {
                            editor.switching = true;
                            send("switch");
                        }
                    }
                    return true;
                }
                dismissNotice();
                const block = node.parentElement?.closest("[data-mdpress-inline]");
                const token = "edit-" + (++nextToken);
                candidate = { token, block: block ?? clickedBlock, node, offset, edit };
                if (settings.sampleMessage) return showNotice(settings.sampleMessage);
                if (!block || !block.contains(node)) return true;
                post({ inlineRequest: { token, source: edit.source, marker: block.dataset.mdpressInline },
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
                if (editor?.token === token) editor.switching = false;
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

            window.__mdpressOpenInline = (token, value, caretHint) => {
                if (settings?.sampleMessage || editor || candidate?.token !== token || !candidate.node.isConnected ||
                    !candidate.block.contains(candidate.node)) return false;
                introduceStyle();
                const { block, node, offset } = candidate;
                const rendered = document.createDocumentFragment();
                const wrapper = document.createElement("span");
                wrapper.className = "mdpress-inline-edit";
                wrapper.dataset.savedText = block.textContent;
                const tools = document.createElement("div");
                tools.className = "mdpress-inline-panel mdpress-inline-controls";
                tools.id = "mdpress-inline-controls";
                tools.hidden = true;
                tools.setAttribute("role", "group");
                tools.setAttribute("aria-label", settings.label);
                const status = document.createElement("span");
                status.setAttribute("role", "status");
                const field = { token, block, rendered, wrapper, tools, status, composing: false, needsReview: false };
                field.fallback = control(settings.open, () => send("transfer", field));
                field.fallback.hidden = true;
                field.done = control("", () => send("done", field));
                field.cancel = control(settings.cancel, () => send("cancel", field));
                field.reload = control(settings.reload, () => send("reload", field));
                field.overwrite = control(settings.overwrite, () => send("overwrite", field));
                tools.append(field.done, field.cancel, field.reload, field.overwrite, field.fallback, status);
                const nodeStart = value.indexOf(node.data);
                const caret = Number.isInteger(caretHint) && caretHint >= 0 && caretHint <= value.length ? caretHint
                    : nodeStart >= 0 && nodeStart === value.lastIndexOf(node.data)
                        ? nodeStart + offset : Math.min(offset, value.length);
                const prose = block.matches("p, span, li, h1, h2, h3, h4, h5, h6") && !block.querySelector("img, svg, math");
                const shouldFinish = focus => document.hasFocus() && editor === field && settings.autosave && !field.failed
                    && !wrapper.contains(focus) && !tools.contains(focus);
                const keyDown = event => {
                    if (event.isComposing || event.keyCode === 229) return false;
                    // A key outside any composition proves an earlier one ended.
                    field.composing = false;
                    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "s") send("save", field);
                    else if (event.key === "Escape" && !field.needsReview) send("cancel", field);
                    else if ((event.metaKey || event.ctrlKey) && event.key === "Enter") send("done", field);
                    else if (event.key === "Tab" && !event.shiftKey && !tools.hidden) {
                        (field.needsReview ? field.reload : field.done).focus({ preventScroll: true });
                    }
                    else return false;
                    event.preventDefault();
                    event.stopPropagation();
                    return true;
                };
                const live = prose && window.__mdpressCreatePassageEditor?.(wrapper, value, {
                    caret, label: settings.label, compactSoftBreaks: block.matches("p, span, li"),
                    onChange: () => send("input", field), onKeyDown: keyDown,
                });
                if (live) {
                    field.text = live.element;
                    field.value = live.value;
                    field.liveComposing = live.composing;
                    field.destroy = live.destroy;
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
                    text.setSelectionRange(caret, caret);
                    wrapper.append(text);
                    field.text = text;
                    field.value = () => text.value;
                }
                if (block.matches("table")) {
                    block.classList.add("mdpress-inline-hidden");
                    block.before(wrapper);
                } else {
                    while (block.firstChild) rendered.append(block.firstChild);
                    block.append(wrapper);
                }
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
                });
                if (live) live.focus();
                else text.focus({ preventScroll: true });
                return true;
            };

            window.__mdpressInlineSnapshot = () => editor ? {
                token: editor.token, value: editor.value(), composing: isComposing(editor)
            } : null;

            window.__mdpressInlineUpdate = (token, message, failed, close, conflict = false, canOverwrite = false, reload = false) => {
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
                field.destroy?.();
                field.wrapper.replaceWith(field.rendered);
                field.block.classList.remove("mdpress-inline-hidden");
                field.tools.remove();
                if (window.scrollY !== y) window.scrollTo({ top: y, behavior: "instant" });
                next?.open();
                return true;
            };
            window.addEventListener("scroll", handleViewportChange, { passive: true });
            window.addEventListener("resize", handleViewportChange);
            document.addEventListener("pointerdown", notePress, true);
            document.addEventListener("click", finishAtBlankSpace);
            document.addEventListener("keydown", event => {
                if (event.key === "Escape" && notice) dismissNotice();
            });
        })()
        """#, injectionTime: .atDocumentEnd, forMainFrameOnly: true, in: ReaderPositionBridge.world)

    static var labels: [String: Any] {
        [
            "label": words("Edit Markdown in this block", "编辑此处 Markdown"),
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
