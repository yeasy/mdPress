import { defaultKeymap, history, historyKeymap, indentWithTab } from "@codemirror/commands";
import { markdown, markdownKeymap } from "@codemirror/lang-markdown";
import { Compartment, EditorState } from "@codemirror/state";
import { EditorView, keymap } from "@codemirror/view";
import { interaction, interactionState, livePresentation } from "./presentation.js";
import { markdownExtensions } from "./syntax.js";

let editor;
let listeners;
let sourceMode;
let renderTimer;
let linkHint = "";
const mode = new Compartment();
const palette = {
  book: ["#295ca6", "#89b4fa"],
  indigo: ["#514382", "#c9bdf4"],
  pine: ["#236449", "#a4dbbc"],
  ochre: ["#82532d", "#ebc598"],
};

function post(message) {
  window.webkit?.messageHandlers?.mdpressEditor?.postMessage(message);
}

function selectedText(view) {
  const { state } = view;
  const { from, to, empty } = state.selection.main;
  return !empty && state.selection.ranges.length === 1
    ? { location: from, length: to - from, text: state.sliceDoc(from, to) }
    : null;
}

function composing(view) {
  return view.compositionStarted || view.state.field(interactionState).composing;
}

function scrollFraction(view) {
  const { scrollTop, scrollHeight, clientHeight } = view.scrollDOM;
  return Math.max(0, Math.min(1, scrollTop / Math.max(1, scrollHeight - clientHeight)));
}

function snapshot() {
  return editor ? {
    text: editor.state.doc.toString(),
    selection: selectedText(editor),
    composing: composing(editor),
    scrollFraction: scrollFraction(editor),
  } : null;
}

function notify(update) {
  if (update.docChanged || update.selectionSet ||
      update.startState.field(interactionState).composing !== update.state.field(interactionState).composing) {
    const selection = selectedText(update.view);
    const activeComposition = composing(update.view);
    if (update.docChanged) {
      const edits = [];
      update.changes.iterChanges((from, to, _newFrom, _newTo, inserted) => {
        edits.push({ location: from, length: to - from, text: inserted.toString() });
      });
      post({ type: "change", edits, selection, composing: activeComposition });
    } else {
      post({ type: "selection", selection, composing: activeComposition });
    }
  }
}

function setAppearance(appearance, accent) {
  const root = document.documentElement;
  root.dataset.appearance = ["dark", "light"].includes(appearance) ? appearance : "system";
  const explicit = /^#[\da-f]{6}$/i.test(accent);
  const [light, dark] = explicit ? [accent, accent] : palette[accent] ?? palette.book;
  root.style.setProperty("--accent-light", light);
  root.style.setProperty("--accent-dark", dark);
}

function setInteraction(view, value) {
  if (editor !== view) return;
  view.dispatch({ effects: interaction.of(value) });
}

function followLink(target) {
  if (typeof target === "string" && target.length > 0 && target.length < 8192) {
    post({ type: "link", target });
  }
}

const events = [
  EditorView.focusChangeEffect.of((_state, focused) => interaction.of({ focused })),
  EditorView.domEventHandlers({
    mousedown(event) {
      if (!event.metaKey || event.button !== 0) return false;
      const link = event.target.closest?.("[data-link-target]");
      if (!link) return false;
      followLink(link.dataset.linkTarget);
      return true;
    },
  }),
  EditorView.domEventObservers({
    pointerdown(_event, view) {
      setInteraction(view, { dragging: true });
    },
    compositionstart(_event, view) {
      queueMicrotask(() => setInteraction(view, { composing: true }));
    },
    compositionend(_event, view) {
      // CodeMirror flushes the browser's committed text after this handler.
      requestAnimationFrame(() => {
        if (!view.compositionStarted) setInteraction(view, { composing: false });
      });
    },
    mouseover(event) {
      const link = event.target.closest?.("[data-link-target]");
      if (link && linkHint) link.title = linkHint;
    },
  }),
];

function modeExtension() {
  return sourceMode ? EditorView.editorAttributes.of({ class: "md-source" }) : livePresentation;
}

function validRange(range, length) {
  return range && Number.isInteger(range.location) && Number.isInteger(range.length) &&
    range.location >= 0 && range.length >= 0 && range.location + range.length <= length;
}

function focus() {
  editor?.focus();
  return Boolean(editor);
}

function reveal(range) {
  if (!editor || composing(editor) || !validRange(range, editor.state.doc.length)) return false;
  editor.dispatch({
    selection: { anchor: range.location, head: range.location + range.length },
    effects: EditorView.scrollIntoView(range.location, { y: "center" }),
  });
  return focus();
}

function setSourceMode(enabled) {
  if (!editor || composing(editor)) return false;
  const next = Boolean(enabled);
  if (next !== sourceMode) {
    sourceMode = next;
    editor.dispatch({ effects: mode.reconfigure(modeExtension()) });
  }
  return true;
}

function replaceSelection(selection, suggestion) {
  if (!editor || composing(editor) || typeof suggestion !== "string") return false;
  const current = selectedText(editor);
  if (!current || current.location !== selection?.location ||
      current.length !== selection.length || current.text !== selection.text) return false;
  const replacement = suggestion.replace(/\r\n?/g, "\n");
  const end = current.location + replacement.length;
  editor.dispatch({
    changes: { from: current.location, to: current.location + current.length, insert: replacement },
    selection: { anchor: current.location, head: end },
    userEvent: "input",
    scrollIntoView: true,
  });
  return focus();
}

function open(text, options = {}) {
  if (typeof text !== "string") return false;
  clearTimeout(renderTimer);
  listeners?.abort();
  editor?.destroy();
  listeners = new AbortController();
  const { signal } = listeners;
  sourceMode = Boolean(options.sourceMode);
  linkHint = options.linkHint ?? "";
  if (options.language) document.documentElement.lang = options.language;
  setAppearance(options.appearance, options.accent);
  const view = new EditorView({
    state: EditorState.create({
      doc: text,
      extensions: [
        interactionState,
        history(),
        markdown({ extensions: markdownExtensions, addKeymap: false }),
        mode.of(modeExtension()),
        EditorView.lineWrapping,
        EditorView.contentAttributes.of({
          "aria-label": options.label || "Markdown",
          autocapitalize: "off",
          autocomplete: "off",
          spellcheck: "false",
        }),
        EditorView.updateListener.of(notify),
        events,
        keymap.of([
          {
            key: "Mod-s",
            run(view) {
              if (!composing(view)) post({ ...snapshot(), type: "save" });
              return true;
            },
          },
          {
            key: "Escape",
            run(view) {
              if (composing(view)) return false;
              view.contentDOM.blur();
              return true;
            },
          },
          ...markdownKeymap, ...historyKeymap, ...defaultKeymap,
          indentWithTab,
        ]),
      ],
    }),
    parent: document.getElementById("editor"),
  });
  editor = view;

  view.dom.addEventListener("mdpress-link", event => followLink(event.detail), { signal });
  const endPointer = () => {
    queueMicrotask(() => {
      if (editor === view && view.state.field(interactionState).dragging) {
        setInteraction(view, { dragging: false });
      }
    });
  };
  window.addEventListener("mouseup", endPointer, { signal });
  window.addEventListener("pointercancel", endPointer, { signal });
  window.addEventListener("blur", endPointer, { signal });
  view.scrollDOM.addEventListener("scroll", () => {
    clearTimeout(renderTimer);
    renderTimer = setTimeout(() => {
      if (view === editor) post({ type: "scroll", fraction: scrollFraction(view) });
    }, 100);
  }, { passive: true, signal });

  const range = options.searchRange;
  if (validRange(range, view.state.doc.length)) {
    reveal(range);
  } else {
    const fraction = options.scrollFraction ?? options.initialScroll;
    if (Number.isFinite(fraction) && fraction > 0 && fraction <= 1) {
      requestAnimationFrame(() => {
        if (view === editor) view.scrollDOM.scrollTop = fraction * (view.scrollDOM.scrollHeight - view.scrollDOM.clientHeight);
      });
    }
    if (options.focus) focus();
  }
  return true;
}

window.mdpressEditor = { open, focus, setSourceMode, setAppearance, reveal, replaceSelection, snapshot };
post({ type: "ready" });
