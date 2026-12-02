import WebKit

@MainActor
enum ReaderInlineEditBridge {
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

            function send(action, field = editor) {
                if (!field || field.composing) return;
                post({ inlineEvent: { token: field.token, action, value: field.text.value } });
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
                        padding: .35em .5em;
                        border: 1px solid var(--color-border, GrayText);
                        border-radius: .35em;
                        background: var(--color-bg, Canvas);
                        color: inherit;
                        font: 400 min(1em, 1.0625rem)/1.55 ui-monospace, monospace;
                        field-sizing: content;
                    }
                    .mdpress-inline-text:focus { outline: 1px solid var(--color-accent, AccentColor); }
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
                    if (!editor.composing) {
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
                positionControls();
            }

            window.__mdpressInlineAutosave = enabled => {
                if (settings) settings.autosave = enabled;
                if (editor) updateControls();
            };

            window.__mdpressOpenInline = (token, value) => {
                if (settings?.sampleMessage || editor || candidate?.token !== token || !candidate.node.isConnected ||
                    !candidate.block.contains(candidate.node)) return false;
                introduceStyle();
                const { block, node, offset } = candidate;
                const rendered = document.createDocumentFragment();
                const wrapper = document.createElement("span");
                wrapper.className = "mdpress-inline-edit";
                wrapper.dataset.savedText = block.textContent;
                const text = document.createElement("textarea");
                text.className = "mdpress-inline-text";
                text.value = value;
                text.rows = Math.min(12, value.split("\n").length);
                text.spellcheck = false;
                text.setAttribute("aria-label", settings.label);
                text.setAttribute("aria-keyshortcuts", "Meta+Enter Escape Meta+S");
                const tools = document.createElement("div");
                tools.className = "mdpress-inline-panel mdpress-inline-controls";
                tools.id = "mdpress-inline-controls";
                tools.hidden = true;
                text.setAttribute("aria-controls", tools.id);
                tools.setAttribute("role", "group");
                tools.setAttribute("aria-label", settings.label);
                const status = document.createElement("span");
                status.setAttribute("role", "status");
                const field = { token, block, rendered, wrapper, text, tools, status, composing: false };
                field.fallback = control(settings.open, () => send("transfer", field));
                field.fallback.hidden = true;
                field.done = control("", () => send("done", field));
                tools.append(field.done, control(settings.cancel, () => send("cancel", field)), field.fallback, status);
                wrapper.append(text);
                const nodeStart = value.indexOf(node.data);
                const caret = nodeStart >= 0 && nodeStart === value.lastIndexOf(node.data)
                    ? nodeStart + offset : Math.min(offset, value.length);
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

                const shouldFinish = focus => editor === field && settings.autosave && !field.failed
                    && !wrapper.contains(focus) && !tools.contains(focus);
                text.addEventListener("compositionstart", () => {
                    field.composing = true;
                    post({ inlineEvent: { token, action: "compose" } });
                });
                text.addEventListener("compositionend", () => requestAnimationFrame(() => {
                    field.composing = false;
                    if (editor === field) send(shouldFinish(document.activeElement) ? "done" : "input", field);
                }));
                text.addEventListener("blur", event => {
                    if (shouldFinish(event.relatedTarget)) send("done", field);
                });
                text.addEventListener("input", event => {
                    text.rows = Math.min(12, text.value.split("\n").length);
                    if (!event.isComposing) send("input", field);
                });
                text.addEventListener("keydown", event => {
                    if (event.isComposing || field.composing || event.keyCode === 229) return;
                    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "s") {
                        event.preventDefault(); event.stopPropagation(); send("save", field);
                    } else if (event.key === "Escape") {
                        event.preventDefault(); event.stopPropagation(); send("cancel", field);
                    } else if ((event.metaKey || event.ctrlKey) && event.key === "Enter") {
                        event.preventDefault(); event.stopPropagation(); send("done", field);
                    } else if (event.key === "Tab" && !event.shiftKey && !tools.hidden) {
                        event.preventDefault();
                        field.done.focus({ preventScroll: true });
                    }
                });
                text.focus({ preventScroll: true });
                text.setSelectionRange(caret, caret);
                return true;
            };

            window.__mdpressInlineSnapshot = () => editor ? {
                token: editor.token, value: editor.text.value, composing: editor.composing
            } : null;

            window.__mdpressInlineUpdate = (token, message, failed, close) => {
                if (editor?.token !== token) return false;
                if (!close) {
                    editor.status.textContent = message;
                    editor.fallback.hidden = !failed;
                    editor.failed = failed;
                    updateControls();
                    return true;
                }
                const field = editor;
                editor = undefined;
                candidate = undefined;
                const y = window.scrollY;
                field.wrapper.replaceWith(field.rendered);
                field.block.classList.remove("mdpress-inline-hidden");
                field.tools.remove();
                if (window.scrollY !== y) window.scrollTo({ top: y, behavior: "instant" });
                return true;
            };
            window.addEventListener("scroll", handleViewportChange, { passive: true });
            window.addEventListener("resize", handleViewportChange);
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
