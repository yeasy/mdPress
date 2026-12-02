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
            let nextToken = 0;

            function post(values, position = window.__mdpressCapturePosition?.()) {
                if (position) window.webkit.messageHandlers.mdpressReadingPosition.postMessage({ ...position, ...values });
            }

            function plainNode(block) {
                const children = Array.from(block.childNodes).filter(node =>
                    !(node.nodeType === Node.TEXT_NODE && !node.data.trim())
                    && !node.classList?.contains("header-anchor"));
                return children.length === 1 && children[0].nodeType === Node.TEXT_NODE ? children[0] : null;
            }

            function control(text, action) {
                const button = document.createElement("button");
                button.type = "button";
                button.textContent = text;
                button.addEventListener("click", event => { event.stopPropagation(); action(); });
                return button;
            }

            function fieldValue(text) {
                // Keep source spaces at the edges of inline runs next to emphasis or links.
                return text.childElementCount ? text.innerText : text.textContent;
            }

            function send(action, field = editor) {
                if (!field || field.composing) return;
                post({ inlineEvent: { token: field.token, action, value: fieldValue(field.text) } });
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
                    .mdpress-inline-text:focus {
                        outline: none;
                        text-decoration: underline dotted var(--primary, AccentColor);
                        text-underline-offset: .22em;
                    }
                    .mdpress-inline-controls[hidden] { display: none; }
                    .mdpress-inline-controls, #mdpress-inline-notice {
                        font: normal .8rem/1.35 -apple-system, BlinkMacSystemFont, sans-serif;
                        display: flex; align-items: center; gap: .5rem; flex-wrap: wrap;
                    }
                    .mdpress-inline-controls { padding: .25rem 0; }
                    #mdpress-inline-notice {
                        position: fixed; z-index: 1300; padding: .55rem .7rem; max-width: min(30rem, 85vw);
                        background: var(--bg, Canvas); color: var(--text, CanvasText);
                        border: 1px solid var(--border, GrayText); border-radius: .4rem;
                        box-shadow: 0 2px 9px #0003;
                    }
                    .mdpress-inline-controls button, #mdpress-inline-notice button { padding: .2rem .45rem; }
                `;
                document.head.append(style);
            }

            function showNotice(message) {
                dismissNotice();
                if (!candidate?.block.isConnected) return false;
                introduceStyle();
                notice = document.createElement("div");
                notice.id = "mdpress-inline-notice";
                const label = document.createElement("span");
                label.setAttribute("role", "status");
                label.textContent = message;
                const edit = candidate.edit;
                notice.append(label, control(settings.open, () => { dismissNotice(); post({ edit }); }),
                    control(settings.dismiss, dismissNotice));
                document.body.append(notice);
                const rect = candidate.block.getBoundingClientRect();
                notice.style.left = `${Math.max(10, Math.min(rect.left, innerWidth - notice.offsetWidth - 10))}px`;
                notice.style.top = `${Math.max(10, Math.min(rect.bottom + 4, innerHeight - notice.offsetHeight - 10))}px`;
                return true;
            }

            window.__mdpressConfigureInline = value => {
                settings = value;
                if (!settings) return;
                const source = document.querySelector("#main-content > [data-reader-source]")?.dataset.readerSource;
                const updates = settings.replay[source];
                if (!updates) return;
                for (const block of document.querySelectorAll("#main-content [data-mdpress-inline]")) {
                    const replacement = updates[block.dataset.mdpressInline];
                    const node = plainNode(block);
                    if (typeof replacement === "string" && node) node.data = replacement;
                }
            };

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
                if (!block || node !== plainNode(block) || !node.data.trim()) {
                    return showNotice(settings.unsupported);
                }
                post({ inlineRequest: { token, source: edit.source, marker: block.dataset.mdpressInline, blockText: node.data },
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
            }

            window.__mdpressInlineAutosave = enabled => {
                if (settings) settings.autosave = enabled;
                if (editor) updateControls();
            };

            window.__mdpressOpenInline = (token, value) => {
                if (editor || candidate?.token !== token || !candidate.node.isConnected ||
                    candidate.node !== plainNode(candidate.block)) return false;
                introduceStyle();
                const { node, offset } = candidate;
                const wrapper = document.createElement("span");
                wrapper.className = "mdpress-inline-edit";
                wrapper.dataset.savedText = value;
                const text = document.createElement("span");
                text.className = "mdpress-inline-text";
                text.contentEditable = "plaintext-only";
                text.textContent = value;
                text.setAttribute("role", "textbox");
                text.setAttribute("aria-label", settings.label);
                text.setAttribute("aria-keyshortcuts", "Enter Escape Meta+S");
                const tools = document.createElement("span");
                tools.className = "mdpress-inline-controls";
                const status = document.createElement("span");
                status.setAttribute("role", "status");
                const field = { token, node, wrapper, text, tools, status, composing: false };
                field.fallback = control(settings.open, () => send("transfer", field));
                field.fallback.hidden = true;
                field.done = control("", () => send("done", field));
                tools.append(field.done, control(settings.cancel, () => send("cancel", field)), field.fallback, status);
                wrapper.append(text, tools);
                node.replaceWith(wrapper);
                editor = field;
                updateControls();

                text.addEventListener("compositionstart", () => {
                    field.composing = true;
                    post({ inlineEvent: { token, action: "compose" } });
                });
                text.addEventListener("compositionend", () => requestAnimationFrame(() => {
                    field.composing = false;
                    if (editor === field) send("input", field);
                }));
                text.addEventListener("blur", event => {
                    if (settings.autosave && !field.failed && !wrapper.contains(event.relatedTarget)) {
                        send("done", field);
                    }
                });
                text.addEventListener("input", event => {
                    if (!event.isComposing) send("input", field);
                });
                text.addEventListener("keydown", event => {
                    if (event.isComposing || field.composing || event.keyCode === 229) return;
                    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "s") {
                        event.preventDefault(); event.stopPropagation(); send("save", field);
                    } else if (event.key === "Escape") {
                        event.preventDefault(); event.stopPropagation(); send("cancel", field);
                    } else if (event.key === "Enter" && !event.shiftKey) {
                        event.preventDefault(); event.stopPropagation(); send("done", field);
                    }
                });
                text.focus({ preventScroll: true });
                window.getSelection().collapse(text.firstChild, Math.min(offset, value.length));
                return true;
            };

            window.__mdpressInlineSnapshot = () => editor ? {
                token: editor.token, value: fieldValue(editor.text), composing: editor.composing
            } : null;

            window.__mdpressInlineUpdate = (token, message, failed, savedText, close) => {
                if (editor?.token !== token) return false;
                if (typeof savedText === "string") editor.wrapper.dataset.savedText = savedText;
                if (!close) {
                    editor.status.textContent = message;
                    editor.fallback.hidden = !failed;
                    editor.failed = failed;
                    updateControls();
                    return true;
                }
                const y = window.scrollY;
                editor.node.data = savedText;
                editor.wrapper.replaceWith(editor.node);
                if (window.scrollY !== y) window.scrollTo(0, y);
                editor = undefined;
                candidate = undefined;
                return true;
            };
            window.addEventListener("scroll", dismissNotice, { passive: true });
        })()
        """#, injectionTime: .atDocumentEnd, forMainFrameOnly: true, in: ReaderPositionBridge.world)

    static var labels: [String: Any] {
        [
            "label": words("Edit text in this block", "编辑此处文字"),
            "open": words("Open Markdown Editor", "打开 Markdown 编辑器"),
            "dismiss": words("Dismiss", "关闭提示"),
            "done": words("Done", "完成"),
            "save": words("Save and Close", "保存并关闭"),
            "cancel": words("Cancel", "取消"),
            "unsupported": ReaderInlineEditSession.Issue.unavailable.localizedDescription,
        ]
    }
}
