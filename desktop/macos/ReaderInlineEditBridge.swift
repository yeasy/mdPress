import WebKit

@MainActor
enum ReaderInlineEditBridge {
    static let script = WKUserScript(source: #"""
        (() => {
            let settings;
            let editor;
            let candidate;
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

            function send(action, field = editor) {
                if (!field || field.composing) return;
                post({ inlineEvent: { token: field.token, action, value: field.textarea.value } });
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
                    .mdpress-inline-edit { display: block; font: inherit; }
                    .mdpress-inline-edit textarea {
                        box-sizing: border-box; display: block; width: 100%; resize: vertical;
                        padding: .2em .35em; font: inherit; line-height: inherit;
                        color: inherit; background: var(--bg, Canvas);
                        border: 1px solid var(--primary, AccentColor); border-radius: .33rem;
                    }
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
                if (editor) return true;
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

            window.__mdpressInlineAutosave = enabled => {
                if (settings) settings.autosave = enabled;
                if (editor) editor.done.textContent = enabled ? settings.done : settings.save;
            };

            window.__mdpressOpenInline = (token, value) => {
                if (editor || candidate?.token !== token || !candidate.node.isConnected ||
                    candidate.node !== plainNode(candidate.block)) return false;
                introduceStyle();
                const { block, node, offset } = candidate;
                const wrapper = document.createElement("span");
                wrapper.className = "mdpress-inline-edit";
                wrapper.dataset.savedText = value;
                const textarea = document.createElement("textarea");
                textarea.rows = 1;
                textarea.value = value;
                textarea.setAttribute("aria-label", settings.label);
                const toolbar = document.createElement("span");
                toolbar.className = "mdpress-inline-controls";
                const status = document.createElement("span");
                status.setAttribute("role", "status");
                const field = { token, block, node, wrapper, textarea, status, composing: false };
                const fallback = control(settings.open, () => send("transfer", field));
                fallback.hidden = true;
                field.fallback = fallback;
                field.done = control(settings.autosave ? settings.done : settings.save, () => send("done", field));
                toolbar.append(field.done,
                    control(settings.cancel, () => send("cancel", field)), fallback, status);
                wrapper.append(textarea, toolbar);
                const y = window.scrollY;
                node.replaceWith(wrapper);
                editor = field;

                function resize() {
                    const scroll = window.scrollY;
                    textarea.style.height = "auto";
                    textarea.style.height = `${Math.min(290, textarea.scrollHeight + 2)}px`;
                    if (window.scrollY !== scroll) window.scrollTo(0, scroll);
                }
                textarea.addEventListener("compositionstart", () => {
                    field.composing = true;
                    post({ inlineEvent: { token, action: "compose" } });
                });
                textarea.addEventListener("compositionend", () => requestAnimationFrame(() => {
                    field.composing = false;
                    if (editor === field) { resize(); send("input", field); }
                }));
                textarea.addEventListener("input", event => {
                    resize();
                    if (!event.isComposing) send("input", field);
                });
                textarea.addEventListener("keydown", event => {
                    if (event.isComposing || field.composing || event.keyCode === 229) return;
                    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "s") {
                        event.preventDefault(); event.stopPropagation(); send("save", field);
                    } else if (event.key === "Escape") {
                        event.preventDefault(); event.stopPropagation(); send("cancel", field);
                    } else if (event.key === "Enter" && !event.shiftKey) {
                        event.preventDefault(); event.stopPropagation(); send("done", field);
                    }
                });
                resize();
                textarea.focus({ preventScroll: true });
                textarea.setSelectionRange(Math.min(offset, value.length), Math.min(offset, value.length));
                if (window.scrollY !== y) window.scrollTo(0, y);
                return true;
            };

            window.__mdpressInlineSnapshot = () => editor ? {
                token: editor.token, value: editor.textarea.value, composing: editor.composing
            } : null;

            window.__mdpressInlineUpdate = (token, message, failed, savedText, close) => {
                if (editor?.token !== token) return false;
                if (typeof savedText === "string") editor.wrapper.dataset.savedText = savedText;
                if (!close) {
                    editor.status.textContent = message;
                    editor.fallback.hidden = !failed;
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
