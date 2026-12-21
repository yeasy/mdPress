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
    return core().open(value, {
      label: options.path?.split(/[\\/]/).pop() || (chinese ? "新文稿" : "New document"),
      language: chinese ? "zh-Hans" : "en",
      readOnly, outline: true, lineNumbers: true,
      sourceMode: options.mode === "source",
      appearance: options.dark ? "dark" : "light",
      linkHint: chinese ? "按住 Ctrl 或 ⌘ 点击打开链接" : "Ctrl-click or ⌘-click to open",
    });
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

  function replace(from, to, insert, start, length) {
    return core().replaceRange({ location: from, length: to - from }, insert,
      { location: from + start, length });
  }

  function inline(kind, doc, from, to) {
    const selected = doc.slice(from, to);
    const sample = selected || (chinese ? "文字" : "text");
    if (kind === "link") {
      if (/^https?:\/\/\S+$/i.test(selected)) {
        const label = chinese ? "链接" : "link";
        return replace(from, to, "[" + label + "](" + selected + ")", 1, label.length);
      }
      return replace(from, to, "[" + sample + "](https://)", sample.length + 3, 8);
    }
    const mark = { bold: "**", italic: "*", code: "`", strike: "~~" }[kind];
    const n = mark.length;
    const wrapped = length => from >= length &&
      doc.slice(from - length, from) === mark[0].repeat(length) && doc.slice(to, to + length) === mark[0].repeat(length);
    // A single star toggles emphasis. Two stars on their own are bold.
    const boldOnly = kind === "italic" && wrapped(2) && !wrapped(3);
    if (!boldOnly && selected && wrapped(n)) {
      return replace(from - n, to + n, selected, 0, selected.length);
    }
    if (selected.length > n * 2 && selected.startsWith(mark) && selected.endsWith(mark)) {
      return replace(from, to, selected.slice(n, -n), 0, selected.length - 2 * n);
    }
    return replace(from, to, mark + sample + mark, n, sample.length);
  }

  function block(kind, doc, from, to) {
    const start = from ? doc.lastIndexOf("\n", from - 1) + 1 : 0;
    const next = doc.indexOf("\n", to > from && doc[to - 1] === "\n" ? to - 1 : to);
    const end = next < 0 ? doc.length : next;
    const lines = doc.slice(start, end).split("\n");
    const heading = /^h[1-6]$/.test(kind);
    const prefix = i => heading ? "#".repeat(Number(kind[1])) + " " :
      kind === "quote" ? "> " : kind === "ordered" ? (i + 1) + ". " : "- ";
    const marker = heading ? /^#{1,6} / : kind === "quote" ? /^> / : /^(?:[-+*]|\d+[.)]) /;
    const remove = lines.every((line, i) => line.startsWith(prefix(i)));
    const updated = lines.map((line, i) => (remove ? "" : prefix(i)) + line.replace(marker, "")).join("\n");
    const caret = Math.max(0, from - start + updated.length - (end - start));
    return from === to ? replace(start, end, updated, caret, 0) :
      replace(start, end, updated, 0, updated.length);
  }

  function format(kind) {
    if (readOnly) return false;
    if (kind === "undo" || kind === "redo") return core().editHistory(kind);
    const snap = core().snapshot();
    if (!snap || snap.composing) return false;
    const from = snap.selection?.location ?? snap.caret;
    const to = from + (snap.selection?.length ?? 0);
    if (["bold", "italic", "link", "code", "strike"].includes(kind)) return inline(kind, snap.text, from, to);
    if (/^(?:h[1-6]|list|ordered|quote)$/.test(kind)) return block(kind, snap.text, from, to);
    return false;
  }

  const api = window.editor = {
    load, text, goTo, format,
    focus: () => core().focus(),
    mode: value => core().setSourceMode(value === "source"),
    theme: dark => core().setAppearance(dark ? "dark" : "light"),
    find: (query, backward = false) => query ?
      core().find(backward ? "previous" : "next", query) : core().find("open"),
  };

  // The shared editor handles Mod+S, Mod+F, undo and redo itself.
  host.addEventListener("keydown", event => {
    if (event.defaultPrevented || event.isComposing || !(event.metaKey || event.ctrlKey) ||
        event.altKey || event.shiftKey || !event.target.closest(".cm-content")) return;
    const action = { b: "bold", i: "italic", k: "link" }[event.key.toLowerCase()];
    if (action) {
      event.preventDefault();
      format(action);
    }
  }, true);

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
