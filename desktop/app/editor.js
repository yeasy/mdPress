// The shared bundle owns CodeMirror. Keep host actions on its public API so
// formatting, typing and native input methods all use the same undo history.
(() => {
  "use strict";

  const host = document.getElementById("editor");
  const core = () => window.mdpressEditor;
  let readOnly = false;
  let chinese = false;
  let newline = "\n";
  let pendingComposition = false;

  function text() {
    const value = core().snapshot()?.text ?? "";
    return newline === "\n" ? value : value.replaceAll("\n", newline);
  }

  function outline(headings) {
    const doc = core().snapshot().text;
    let line = 1, pos = 0;
    return headings.map(({ title, offset, level }) => {
      while (pos < offset) if (doc[pos++] === "\n") line++;
      return { text: title, line, level };
    });
  }

  function postMessage(message) {
    switch (message.type) {
      case "change":
      case "selection":
        if (readOnly || (message.type !== "change" && !pendingComposition)) break;
        pendingComposition = message.composing;
        if (!pendingComposition) api.onChange?.(text());
        break;
      case "save":
        if (!readOnly && !message.composing) api.onSave?.();
        break;
      case "pasteImage":
        if (!readOnly) api.onImage?.(message.id, message.data);
        break;
      case "link":
        api.onLink?.(message.target);
        break;
      case "outline":
        api.onOutline?.(outline(message.headings));
        break;
    }
  }

  window.webkit = { messageHandlers: { mdpressEditor: { postMessage } } };
  window.__mdpressLoadMermaid = () => new Promise((resolve, reject) => {
    const script = document.createElement("script");
    script.src = "vendor/mermaid.min.js";
    script.onload = resolve;
    script.onerror = reject;
    document.head.append(script);
  });

  function load(options = {}) {
    readOnly = Boolean(options.readonly);
    chinese = options.language === "zh";
    pendingComposition = false;
    const value = options.text ?? "";
    newline = value.match(/\r\n?|\n/)?.[0] ?? "\n";
    host.classList.toggle("is-readonly", readOnly);
    const opened = core().open(value, {
      label: options.path?.split(/[\\/]/).pop() || (chinese ? "新文稿" : "New document"),
      language: chinese ? "zh-Hans" : "en",
      readOnly, outline: true, lineNumbers: true, imageInsertion: true,
      sourceMode: options.mode === "source",
      caret: options.position?.caret,
      appearance: options.dark ? "dark" : "light",
      linkHint: chinese ? "按住 Ctrl 或 ⌘ 点击打开链接" : "Ctrl-click or ⌘-click to open",
    });
    if (opened && options.position) core().restoreViewport(options.position.viewport);
    return opened;
  }

  function goTo(line) {
    const doc = core().snapshot()?.text;
    if (doc == null || !Number.isInteger(line) || line < 1) return false;
    let pos = 0;
    for (let n = 1; n < line; n++) {
      pos = doc.indexOf("\n", pos) + 1;
      if (!pos) return false;
    }
    return core().reveal({ location: pos, length: 0 });
  }

  function format(kind) {
    if (readOnly) return false;
    if (kind === "undo" || kind === "redo") return core().editHistory(kind);
    return core().format(kind);
  }

  const api = window.editor = {
    load, text, goTo, format,
    position: () => ({ caret: core().snapshot()?.caret, viewport: core().captureViewport() }),
    focus: () => core().focus(),
    mode: value => core().setSourceMode(value === "source"),
    theme: dark => core().setAppearance(dark ? "dark" : "light"),
    find: (query, backward = false) => query ?
      core().find(backward ? "previous" : "next", query) : core().find("open"),
    // An insertion holds its place only while the document stays unchanged.
    beginImage: point => readOnly ? null : core().beginImageInsertion(point),
    finishImage: (id, markdown) => core().finishImageInsertion(id, markdown),
  };

  // macOS Command-click is handled by the shared editor.
  host.addEventListener("mousedown", event => {
    if (event.button !== 0 || event.metaKey || !(event.ctrlKey || readOnly)) return;
    const target = event.target.closest("[data-link-target]")?.dataset.linkTarget;
    if (target) {
      event.preventDefault();
      event.stopPropagation();
      api.onLink?.(target);
    }
  }, true);
})();
