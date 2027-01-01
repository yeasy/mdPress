import { formatMarkdown } from "./format.js";
import { defaultKeymap, history, historyField, historyKeymap, indentWithTab, isolateHistory, redo, undo } from "@codemirror/commands";
import { deleteMarkupBackward, insertNewlineContinueMarkup, markdown, markdownKeymap } from "@codemirror/lang-markdown";
import { ensureSyntaxTree, forceParsing, syntaxTree } from "@codemirror/language";
import { findNext, findPrevious, openSearchPanel, search, searchKeymap, SearchQuery, selectMatches, setSearchQuery } from "@codemirror/search";
import { Annotation, Compartment, EditorSelection, EditorState, Transaction } from "@codemirror/state";
import { Direction, EditorView, drawSelection, highlightActiveLineGutter, keymap, lineNumbers } from "@codemirror/view";
import { Vim, getCM, vim } from "@replit/codemirror-vim";
import { blocksOf, interaction, interactionState, linkAtCaret, linkBoundaryKeys, livePresentation, drawPassage, openedByClick, passageDiagram, passagePresentation } from "./presentation.js";
import { alertMarks, alertMarksBelow } from "./alerts.js";
import { markFences, readPage } from "./page.js";
import passageStyle from "./passage.css";
import { cellExtensions, markdownExtensions } from "./syntax.js";
import { createTableEditor } from "./table.js";
import { documentHeadings, headingAt, scrollToHeading, visibleHeading } from "./outline.js";
import { doubleClickWord, wordRange } from "./words.js";
import { dividedKeys, dividedPassage, readingHeight } from "./divided.js";
import { differences, fadeOver } from "./outside.js";
import { headingFolding, setFoldPhrases, unfoldAround } from "./fold.js";

let editor;
let listeners;
let sourceMode;
let renderTimer;
let outlineTimer;
let outlineFrame;
let outlineEnabled = false;
let outlineVersion = 0;
let outline;
let linkHint = "";
let showsLineNumbers = false;
let vimEnabled = false;
let vimReport = null;
const mode = new Compartment();
const gutter = new Compartment();
const vimKeys = new Compartment();
const searchPhrases = {
  Find: "查找", Replace: "替换为", next: "下一处", previous: "上一处", all: "全选匹配",
  "match case": "区分大小写", regexp: "正则表达式", "by word": "全词匹配",
  replace: "替换", "replace all": "全部替换", close: "关闭查找",
  "current match": "当前匹配", "on line": "位于行", "Go to line": "前往行", go: "前往",
  "replaced match on line $": "已替换第 $ 行的匹配项", "replaced $ matches": "已替换 $ 处",
};
const palette = {
  book: ["", ""], // look.css has its own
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

// CodeMirror can delete a multiline selection in its compositionstart
// observer, before it sets compositionStarted. That deletion is marked text.
const startingComposition = new WeakSet();

function composing(view) {
  if (view.compositionStarted || startingComposition.has(view)) return true;
  if (!view.state.field(interactionState).composing) return false;
  // WebKit can end a composition without compositionend (focus moves, the
  // input method is switched). Trust CodeMirror's own state rather than
  // leave the editor refusing to save or move for good.
  requestAnimationFrame(() => {
    if (view.dom.isConnected && !view.compositionStarted && view.state.field(interactionState).composing) {
      view.dispatch({ effects: interaction.of({ composing: false }) });
    }
  });
  return false;
}

// A candidate key can arrive before the first composition change or just
// after compositionend. Keep it out of every keymap (including Vim) without
// preventing the input method's own Return, Escape, arrows or Backspace.
function keepCandidateKey(event) {
  if (event.isComposing || event.keyCode === 229) event.stopImmediatePropagation();
}

const compositionHistory = [
  // Native Undo/Redo also arrives as beforeinput, bypassing editHistory.
  EditorView.domEventHandlers({
    beforeinput(event, view) {
      return (event.inputType === "historyUndo" || event.inputType === "historyRedo") &&
        (event.isComposing || view.compositionStarted);
    },
  }),
  history(),
  EditorView.domEventObservers({
    // WebKit's CodeMirror guard consumes one key after compositionend.
    // If the IME owned keydown, let the guard see its release so the next
    // ordinary Return still continues a Markdown list.
    keyup() {},
    compositionstart(_event, view) {
      startingComposition.add(view);
      queueMicrotask(() => startingComposition.delete(view));
      // Isolate before any selection deletion, so one Undo restores the
      // whole selection without erasing text typed just before this IME.
      view.dispatch({
        annotations: isolateHistory.of("before"),
        effects: interaction.of({ composing: true }),
      });
    },
    compositionend(_event, view) {
      startingComposition.delete(view);
      // Wait for CodeMirror to flush the commit. The next composition may
      // already be active by the time this frame runs.
      requestAnimationFrame(() => {
        if (view.dom.isConnected && !view.compositionStarted) {
          view.dispatch({ effects: interaction.of({ composing: false }) });
        }
      });
    },
  }),
];

function scrollFraction(view) {
  const { scrollTop, scrollHeight, clientHeight } = view.scrollDOM;
  return Math.max(0, Math.min(1, scrollTop / Math.max(1, scrollHeight - clientHeight)));
}

function resumeScroll(view, fraction) {
  const { doc, selection } = view.state;
  const pending = () => view === editor && view.state.doc === doc && view.state.selection.eq(selection) &&
    view.scrollDOM.scrollTop === 0;
  // Tables and code fences replace several source lines with a single block.
  // The outline parser may take multiple frames. Measure after it finishes
  // and leave the reader alone if they already moved or started typing.
  requestAnimationFrame(function restore() {
    if (!pending()) return;
    if (outlineEnabled && !sourceMode && !outline) return requestAnimationFrame(restore);
    view.requestMeasure({
      read: () => view.scrollDOM.scrollHeight - view.scrollDOM.clientHeight,
      write(height) {
        if (pending()) view.scrollDOM.scrollTop = fraction * height;
      },
    });
  });
}

function captureViewport() {
  if (!editor || !editor.scrollDOM.clientHeight) return null;
  const { scrollDOM: scroller, contentDOM: content } = editor;
  const documentEnd = editor.state.doc.length;
  if (scroller.scrollTop < 1) return { position: 0, offset: 0, edge: "top" };
  if (scroller.scrollTop >= scroller.scrollHeight - scroller.clientHeight - 1) {
    return { position: documentEnd, offset: 0, edge: "bottom" };
  }

  const viewport = scroller.getBoundingClientRect();
  const y = viewport.top + Math.min(32, viewport.height / 2);
  const line = editor.lineBlockAtHeight(y - editor.documentTop);
  const bounds = content.getBoundingClientRect();
  const padding = getComputedStyle(content);
  const x = editor.textDirectionAt(line.from) === Direction.RTL
    ? bounds.right - parseFloat(padding.paddingRight) - 1
    : bounds.left + parseFloat(padding.paddingLeft) + 1;
  let position = editor.posAtCoords({ x, y }, false) ?? line.from;
  // A blank line between paragraphs belongs to neither, and panes of other
  // widths may land on either side of it: anchor to the text below it.
  const { doc } = editor.state;
  let docLine = doc.lineAt(position);
  while (docLine.length === 0 && docLine.number < doc.lines) docLine = doc.line(docLine.number + 1);
  if (docLine.length > 0) position = Math.max(position, docLine.from);
  const top = editor.coordsAtPos(position, 1)?.top ?? editor.documentTop + line.top;
  return { position, offset: Math.max(0, top - viewport.top) };
}

function restoreViewport({ position, offset, edge } = {}) {
  const view = editor;
  if (!view || !Number.isInteger(position) || position < 0 || position > view.state.doc.length ||
      !Number.isFinite(offset) || offset < 0) return false;

  requestAnimationFrame(() => {
    if (editor !== view) return;
    const { scrollDOM: scroller } = view;
    if (edge === "top" || edge === "bottom") {
      scroller.scrollTop = edge === "top" ? 0 : scroller.scrollHeight - scroller.clientHeight;
    } else {
      view.dispatch({ effects: EditorView.scrollIntoView(position, { y: "start", yMargin: offset }) });
    }
  });
  return true;
}

function snapshot() {
  return editor ? {
    text: editor.state.doc.toString(),
    selection: selectedText(editor),
    caret: editor.state.selection.main.head,
    composing: composing(editor),
    scrollFraction: scrollFraction(editor),
  } : null;
}

function notify(update) {
  if (outlineEnabled && update.view === editor) {
    if (update.docChanged) {
      outlineVersion++;
      scheduleOutline(update.view);
    } else if (update.selectionSet || update.viewportChanged || update.geometryChanged) {
      scheduleOutlinePosition(update.view, update.selectionSet && update.view.hasFocus);
    }
  }
  if (update.docChanged || update.selectionSet ||
      update.startState.field(interactionState).composing !== update.state.field(interactionState).composing) {
    const selection = selectedText(update.view);
    const caret = update.state.selection.main.head;
    const activeComposition = composing(update.view);
    if (update.docChanged) {
      const edits = [];
      update.changes.iterChanges((from, to, _newFrom, _newTo, inserted) => {
        edits.push({ location: from, length: to - from, text: inserted.toString() });
      });
      const outside = update.transactions.some(transaction => transaction.annotation(fromOutside));
      post({ type: outside ? "reload" : "change", edits, selection, caret, composing: activeComposition });
    } else {
      post({ type: "selection", selection, caret, composing: activeComposition });
    }
  }
}

function scheduleOutline(view, delay = 100) {
  clearTimeout(outlineTimer);
  outlineTimer = setTimeout(() => {
    if (view !== editor) return;
    if (!forceParsing(view, view.state.doc.length, 20)) {
      scheduleOutline(view, 32);
      return;
    }
    const { headings, partial } = documentHeadings(view.state.doc, syntaxTree(view.state));
    const current = visibleHeading(view, headings);
    outline = { headings, partial, current, version: outlineVersion };
    post({ type: "outline", ...outline });
  }, delay);
}

function scheduleOutlinePosition(view, caret = false) {
  cancelAnimationFrame(outlineFrame);
  outlineFrame = requestAnimationFrame(() => {
    if (view !== editor || !outline || outline.version !== outlineVersion) return;
    const current = caret
      ? headingAt(outline.headings, view.state.selection.main.head)
      : visibleHeading(view, outline.headings);
    updateOutlinePosition(current);
  });
}

function updateOutlinePosition(current) {
  if (outline.current === current) return;
  outline.current = current;
  post({ type: "outlinePosition", current, version: outline.version });
}

function observeEditorLayout(view, signal) {
  const { dom, scrollDOM, contentDOM } = view;
  let previousWidth;
  let previousTextRight;
  const observer = new ResizeObserver(() => {
    const viewport = dom.getBoundingClientRect();
    const content = contentDOM.getBoundingClientRect();
    const padding = parseFloat(getComputedStyle(contentDOM).paddingRight);
    const viewportWidth = viewport.width;
    const textRight = Math.min(viewportWidth, content.right - viewport.left + scrollDOM.scrollLeft - padding);
    if (viewportWidth <= 0 || textRight <= 0 || (viewportWidth === previousWidth && textRight === previousTextRight)) return;
    previousWidth = viewportWidth;
    previousTextRight = textRight;
    post({ type: "editorLayout", viewportWidth, textRight });
  });
  observer.observe(scrollDOM);
  observer.observe(contentDOM);
  signal.addEventListener("abort", () => observer.disconnect(), { once: true });
}

function revealHeading(offset, version) {
  if (!editor || composing(editor) || !outline || version !== outlineVersion || outline.version !== version ||
      !outline.headings.some(heading => heading.offset === offset)) return false;
  unfoldAround(editor, offset);
  scrollToHeading(editor, offset);
  updateOutlinePosition(offset);
  return true;
}

function setAppearance(appearance, accent) {
  const root = document.documentElement;
  const explicit = /^#[\da-f]{6}$/i.test(accent);
  const [light, dark] = explicit ? [accent, accent] : palette[accent] ?? palette.book;
  const system = matchMedia("(prefers-color-scheme: dark)");
  system.onchange = () => {
    const isDark = appearance === "dark" || (appearance === "system" && system.matches);
    root.dataset.theme = isDark ? "dark" : appearance === "warm" ? "warm" : "light";
    root.style.setProperty("--color-link", isDark ? dark : light);
  };
  system.onchange();
}

// A press that reports no button held, as a synthesized click can, has no
// release to wait for.
function pressesMainButton(event) {
  return event.button === 0 && (event.buttons & 1) === 1;
}

// WebKit can drop a mouseup, for one when the button comes up outside the
// page, so any sign that the button is up ends the press, and so does typing.
function watchPointerRelease(release, signal) {
  const end = () => queueMicrotask(release);
  // A drag of selected text ends in a drop, and WebKit sends no mouseup after it.
  for (const name of ["pointerup", "mouseup", "pointercancel", "click", "keydown", "drop", "dragend"]) {
    window.addEventListener(name, end, { capture: true, signal });
  }
  window.addEventListener("pointermove", event => { if (event.buttons === 0) end(); }, { signal });
  window.addEventListener("blur", end, { signal });
}

// A click in the blank space past a line's last row puts the caret at the
// line's end. Where the line ends in folded syntax, such as a closing **,
// the nearest position is before the fold, inside the mark, and the caret
// would show mid-line once the mark opens.
function pastLineEnd(view, x, y) {
  const pos = view.posAtCoords({ x, y }, false);
  const line = view.state.doc.lineAt(pos);
  if (pos === line.to) return null;
  const end = view.coordsAtPos(line.to, -1);
  const at = view.coordsAtPos(pos, -1);
  return end && at && x > end.right && Math.abs(at.bottom - end.bottom) < 1 ? line.to : null;
}

const clickPastLineEnd = EditorView.mouseSelectionStyle.of((view, event) => {
  if (event.button !== 0 || event.detail > 1 || event.shiftKey || event.altKey || event.metaKey || event.ctrlKey) return null;
  let anchor = pastLineEnd(view, event.clientX, event.clientY);
  if (anchor === null) return null;
  return {
    get(current) {
      const head = pastLineEnd(view, current.clientX, current.clientY) ??
        view.posAtCoords({ x: current.clientX, y: current.clientY }, false);
      return EditorSelection.single(anchor, head);
    },
    update(update) {
      if (update.docChanged) anchor = update.changes.mapPos(anchor);
    },
  };
});

function setInteraction(view, value) {
  if (editor !== view) return;
  view.dispatch({ effects: interaction.of(value) });
}

function followLink(target) {
  if (typeof target === "string" && target.length > 0 && target.length < 8192) {
    post({ type: "link", target });
    return true;
  }
  return false;
}

function find(command, query) {
  if (!editor || composing(editor)) return false;
  if (command === "open") return openSearchPanel(editor);
  if (command !== "next" && command !== "previous") return false;
  if (typeof query === "string") {
    if (!query) return false;
    editor.dispatch({ effects: setSearchQuery.of(new SearchQuery({ search: query, literal: true })) });
  }
  const found = command === "next" ? findNext(editor) : findPrevious(editor);
  if (found) unfoldAround(editor, editor.state.selection.main.from);
  return found;
}

// Holding Command turns links into something to click. The pointer reports
// the key too, in case it went down while another window was in front.
function showLinkKeys(event) {
  document.documentElement.classList.toggle("md-link-keys", event.metaKey && !event.altKey && !event.shiftKey);
}
addEventListener("keydown", showLinkKeys, true);
addEventListener("keyup", showLinkKeys, true);
addEventListener("pointermove", showLinkKeys, { capture: true, passive: true });
addEventListener("blur", () => document.documentElement.classList.remove("md-link-keys"));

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
    pointerdown(event, view) {
      if (pressesMainButton(event)) setInteraction(view, { dragging: true });
    },
    mouseover(event) {
      const link = event.target.closest?.("[data-link-target]");
      if (link && linkHint) link.title = linkHint;
    },
  }),
];

function modeExtension() {
  return sourceMode ? EditorView.editorAttributes.of({ class: "md-source" }) : [livePresentation, headingFolding];
}

// Line numbers belong to the Markdown source, where they match the file;
// live preview folds syntax away, so its lines no longer count the same.
function gutterExtension() {
  return sourceMode && showsLineNumbers
    ? [lineNumbers(), highlightActiveLineGutter(), EditorView.editorAttributes.of({ class: "md-lines" })]
    : [];
}

// A paragraph is one long line here, so j and k move by the rows on screen as
// gj and gk do; an operator such as dj still takes whole lines.
for (const context of ["normal", "visual"]) {
  Vim.noremap("j", "gj", context);
  Vim.noremap("k", "gk", context);
}

function saveFromVim(cm) {
  const view = cm.cm6;
  if (view === editor && !composing(view)) post({ ...snapshot(), type: "save" });
}
Vim.defineEx("write", "w", saveFromVim);
Vim.defineEx("xit", "x", saveFromVim);
Vim.defineEx("wq", "wq", saveFromVim);

function vimMode(view) {
  const state = getCM(view)?.state.vim;
  if (!state) return null;
  if (state.insertMode) return getCM(view).state.overwrite ? "replace" : "insert";
  return state.visualMode ? "visual" : "normal";
}

// The app keeps the keyboard's input source in step with the mode: a letter
// in Normal mode is a command, not the start of a Chinese word.
function reportVim(view, focused = view.hasFocus) {
  if (view !== editor) return;
  const current = vimEnabled ? vimMode(view) : null;
  const report = current ? current + (focused ? ":focused" : "") : "";
  if (report === vimReport) return;
  vimReport = report;
  post({ type: "vimMode", mode: current, focused: Boolean(current && focused) });
}

const vimEvents = EditorView.domEventObservers({
  focus(_event, view) { reportVim(view, true); },
  blur(_event, view) { reportVim(view, false); },
});

function vimExtension() {
  return vimEnabled ? [vim({ status: true }), vimEvents] : [];
}

function watchVim(view) {
  const cm = getCM(view);
  if (!cm || cm.state.mdpressWatched) return;
  cm.state.mdpressWatched = true;
  cm.on("vim-mode-change", () => queueMicrotask(() => reportVim(view)));
}

function setVim(enabled) {
  const next = Boolean(enabled);
  if (!editor) return false;
  if (next !== vimEnabled) {
    vimEnabled = next;
    editor.dispatch({ effects: vimKeys.reconfigure(vimExtension()) });
    if (vimEnabled) watchVim(editor);
    reportVim(editor);
  }
  return true;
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
  unfoldAround(editor, range.location);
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
    editor.dispatch({ effects: [mode.reconfigure(modeExtension()), gutter.reconfigure(gutterExtension())] });
  }
  return true;
}

function setLineNumbers(enabled) {
  const next = Boolean(enabled);
  if (next !== showsLineNumbers) {
    showsLineNumbers = next;
    editor?.dispatch({ effects: gutter.reconfigure(gutterExtension()) });
  }
  return Boolean(editor);
}

// Host toolbar edits are a single undo step, even when made while typing.
// All offsets refer to the editor's LF-normalized UTF-16 document.
function replaceRange(range, insert, selection) {
  if (!editor || editor.state.readOnly || composing(editor) || typeof insert !== "string" ||
      !validRange(range, editor.state.doc.length)) return false;
  insert = insert.replace(/\r\n?/g, "\n");
  if (!validRange(selection, editor.state.doc.length - range.length + insert.length)) return false;
  editor.dispatch({
    changes: { from: range.location, to: range.location + range.length, insert },
    selection: { anchor: selection.location, head: selection.location + selection.length },
    annotations: isolateHistory.of("full"),
    userEvent: "input",
    scrollIntoView: true,
  });
  return focus();
}

// The file was saved elsewhere. Only what differs changes, so the caret, the
// folds and the place on screen stay, and Undo still takes back only what was
// typed here. Answers false when the editor no longer shows the text expected.
const fromOutside = Annotation.define();
function reload(expected, text) {
  if (!editor || composing(editor) || editor.state.doc.toString() !== expected) return false;
  const view = editor;
  const changes = view.state.changes(differences(expected, text));
  const show = fadeOver(view, changes);
  // The line being written stays where it is. Without one, or with it out of
  // sight, the first line on screen does.
  const { head } = view.state.selection.main;
  const caret = view.hasFocus && view.coordsAtPos(head);
  const { top, bottom } = view.scrollDOM.getBoundingClientRect();
  let scroll = [];
  if (caret && caret.top >= top && caret.bottom <= bottom) {
    scroll = EditorView.scrollIntoView(changes.mapPos(head), { y: "start", yMargin: caret.top - top });
  } else if (view.scrollDOM.scrollTop > 0) scroll = view.scrollSnapshot().map(changes) ?? [];
  view.dispatch({
    changes, effects: scroll,
    annotations: [fromOutside.of(true), Transaction.addToHistory.of(false)],
  });
  // What is on screen is drawn in its final form at once.
  forceParsing(view, view.viewport.to, 50);
  show();
  return true;
}

function format(kind) {
  if (!editor || composing(editor) || editor.state.readOnly || editor.state.selection.ranges.length !== 1 ||
      editor.dom.querySelector(".cm-panel :focus")) return false;
  const { from, to } = editor.state.selection.main;
  // Reuse the marks around the caret. In particular, Command-K in a
  // link selects its destination instead of nesting a second link.
  const names = { bold: "StrongEmphasis", italic: "Emphasis", code: "InlineCode", strike: "Strikethrough" };
  const tree = syntaxTree(editor.state);
  for (let node = tree.resolveInner(from, 1); node; node = node.parent) {
    if (to > node.to) continue;
    if (kind === "link" && node.name === "Link") {
      const url = node.getChild("URL");
      if (!url) return false;
      editor.dispatch({ selection: { anchor: url.from, head: url.to }, scrollIntoView: true });
      return focus();
    }
    if (node.name === names[kind] && node.firstChild && node.lastChild) {
      const start = node.firstChild.to, end = node.lastChild.from;
      if (from >= start && to <= end && (from === to || from === start && to === end)) {
        return replaceRange({ location: node.from, length: node.to - node.from },
          editor.state.sliceDoc(start, end), { location: node.from + from - start, length: to - from });
      }
    }
  }
  return formatMarkdown(kind, editor.state.doc, from, to, document.documentElement.lang.startsWith("zh"),
    (start, end, insert, offset, length) => replaceRange({ location: start, length: end - start }, insert,
      { location: start + offset, length }));
}

function editHistory(command) {
  if (!editor || editor.state.readOnly || composing(editor)) return false;
  const changed = command === "undo" ? undo(editor) : command === "redo" && redo(editor);
  if (changed) focus();
  return changed;
}

function replaceSelection(selection, suggestion) {
  if (!editor || composing(editor) || typeof suggestion !== "string") return false;
  const current = selectedText(editor);
  if (!current || current.location !== selection?.location ||
      current.length !== selection.length || current.text !== selection.text) return false;
  const replacement = suggestion.replace(/\r\n?/g, "\n");
  return replaceRange(current, replacement, { location: current.location, length: replacement.length });
}

// Saving an image can outlast the current selection, draft or tab. A token
// authorizes one insertion into the exact document that received the gesture.
let pendingImage;
let imageSequence = 0;
function beginImageInsertion(point) {
  if (!editor || editor.state.readOnly || composing(editor) || editor.state.field(interactionState).composing) return null;
  const { doc, selection } = editor.state;
  const position = point ? editor.posAtCoords(point, false) : selection.main.head;
  if (position == null) return null;
  pendingImage = { id: ++imageSequence, doc, selection, position };
  return pendingImage.id;
}

function finishImageInsertion(id, markdown) {
  if (!pendingImage || pendingImage.id !== id) return false;
  const { doc, selection, position } = pendingImage;
  pendingImage = null;
  if (!markdown || !editor || editor.state.doc !== doc || !selection.eq(editor.state.selection) ||
      editor.state.field(interactionState).composing || composing(editor)) return false;
  return replaceRange({ location: position, length: 0 }, markdown, { location: position + markdown.length, length: 0 });
}

function pasteImage(event) {
  const files = Array.from(event.clipboardData?.files ?? []);
  if (!files.length || !files.every(file => file.type.startsWith("image/"))) return;
  event.preventDefault();
  event.stopImmediatePropagation();
  const id = beginImageInsertion();
  if (id == null) return;
  // Only use the image WebKit provided for this paste. The page has no
  // access to the system pasteboard at any other time.
  const send = data => {
    if (pendingImage?.id === id) post({ type: "pasteImage", id, data });
  };
  if (files.length !== 1 || files[0].size > 16 * 1024 * 1024) return send("");
  const reader = new FileReader();
  reader.onloadend = () => send(reader.result?.split(",")[1] ?? "");
  reader.readAsDataURL(files[0]);
}

// Some Macs have a system font whose ideographs are wider than 1em, which no
// CSS unit tells. There a line needs a wider column, as in a book's page.
function widenForFont(signal) {
  const root = document.documentElement;
  const ruler = document.createElement("i");
  ruler.className = "prose-ruler";
  ruler.setAttribute("aria-hidden", "true");
  document.body.append(ruler);
  const observer = new ResizeObserver(() => {
    const width = ruler.getBoundingClientRect().width;
    const size = 48 * parseFloat(getComputedStyle(ruler).fontSize);
    if (width > size + 0.5) root.style.setProperty("--reader-character", String(width / size));
    else if (width) root.style.removeProperty("--reader-character");
  });
  observer.observe(ruler);
  signal.addEventListener("abort", () => { observer.disconnect(); ruler.remove(); });
}

function open(text, options = {}) {
  pendingImage = null;
  if (typeof text !== "string") return false;
  clearTimeout(renderTimer);
  clearTimeout(outlineTimer);
  cancelAnimationFrame(outlineFrame);
  outlineEnabled = Boolean(options.outline);
  outlineVersion++;
  outline = null;
  listeners?.abort();
  editor?.destroy();
  listeners = new AbortController();
  const { signal } = listeners;
  sourceMode = Boolean(options.sourceMode);
  showsLineNumbers = Boolean(options.lineNumbers);
  vimEnabled = Boolean(options.vim);
  // A new document always reports, so the app never keeps the last one's mode.
  vimReport = null;
  linkHint = options.linkHint ?? "";
  if (options.language) document.documentElement.lang = options.language;
  setFoldPhrases(options.language === "zh-Hans");
  setAppearance(options.appearance, options.accent);
  const view = new EditorView({
    state: EditorState.create({
      doc: text,
      extensions: [
        // Vim reads keys before any other keymap, Escape among them.
        vimKeys.of(vimExtension()),
        interactionState,
        compositionHistory,
        options.readOnly ? [
          EditorState.readOnly.of(true),
          EditorView.editable.of(false),
          EditorView.contentAttributes.of({ tabindex: "0", "aria-readonly": "true" }),
          EditorState.changeFilter.of(() => false),
        ] : [],
        search({ top: true, literal: true }),
        EditorState.allowMultipleSelections.of(true),
        EditorState.phrases.of(options.language === "zh-Hans" ? searchPhrases : {}),
        markdown({ extensions: markdownExtensions, addKeymap: false }),
        mode.of(modeExtension()),
        gutter.of(gutterExtension()),
        // WebKit draws its own caret over the whole 1.7 line box; a drawn one
        // is only as tall as the text it sits in.
        drawSelection(),
        EditorView.lineWrapping,
        clickPastLineEnd,
        doubleClickWord,
        EditorView.contentAttributes.of({
          "aria-label": options.label || "Markdown",
          autocapitalize: "off",
          autocomplete: "off",
          spellcheck: "false",
        }),
        EditorView.updateListener.of(notify),
        events,
        keymap.of([
          ...searchKeymap,
          // Consume a declined command too. CodeMirror otherwise handles
          // Mod-i by expanding a whitespace selection to the whole paragraph.
          ...[["b", "bold"], ["i", "italic"], ["k", "link"]].map(([key, kind]) => ({
            key: "Mod-" + key, run() { format(kind); return true; },
          })),
          {
            key: "Mod-s",
            run(view) {
              if (!composing(view)) post({ ...snapshot(), type: "save" });
              return true;
            },
          },
          {
            key: "Mod-Enter",
            run(view) { return !composing(view) && followLink(linkAtCaret(view.state)); },
          },
          {
            key: "Escape",
            run(view) {
              // In Vim, Escape returns to Normal mode and is pressed out of
              // habit; it never leaves the editor.
              if (composing(view) || vimEnabled) return false;
              view.contentDOM.blur();
              return true;
            },
          },
          ...markdownKeymap, ...historyKeymap, ...linkBoundaryKeys, ...defaultKeymap,
          indentWithTab,
        ]),
      ],
    }),
    parent: document.getElementById("editor"),
  });
  editor = view;
  widenForFont(signal);
  // A font change can wrap lines without resizing the scroller. Remeasure
  // the drawn caret and selection without changing the undo history.
  document.addEventListener("mdpress-typography", () => {
    if (!composing(view)) view.dispatch({
      selection: view.state.selection, annotations: Transaction.addToHistory.of(false),
    });
  }, { signal });
  view.contentDOM.addEventListener("keydown", keepCandidateKey, { capture: true, signal });
  if (options.imageInsertion && !options.readOnly) {
    view.contentDOM.addEventListener("paste", pasteImage, { capture: true, signal });
  }
  if (vimEnabled) watchVim(view);
  reportVim(view);

  view.dom.addEventListener("mdpress-link", event => followLink(event.detail), { signal });
  // WebKit does not give some clicked controls keyboard focus. CodeMirror
  // closes Find by returning focus to the editor only when a panel control
  // has focus; the panel also owns the Escape shortcut. Restore that focus
  // before CodeMirror handles the click without changing already-focused
  // controls or document selections.
  view.dom.addEventListener("click", event => {
    const control = event.target.closest?.("button, input[type='checkbox']");
    const panel = control?.closest(".cm-search");
    if (!panel || composing(view)) return;
    // Select Matches switches from finding to editing. Keep Find open, but
    // send the next keystroke to all selected matches, not the query field.
    if (control.matches('button[name="select"]')) {
      event.stopPropagation();
      if (selectMatches(view)) view.focus();
      return;
    }
    if (!panel.contains(view.root.activeElement)) {
      control.focus({ preventScroll: true });
    }
  }, { capture: true, signal });
  watchPointerRelease(() => {
    if (editor === view && view.state.field(interactionState).dragging) {
      setInteraction(view, { dragging: false });
    }
  }, signal);
  view.scrollDOM.addEventListener("scroll", () => {
    clearTimeout(renderTimer);
    renderTimer = setTimeout(() => {
      if (view === editor) post({ type: "scroll", fraction: scrollFraction(view) });
      if (outlineEnabled && view === editor) scheduleOutlinePosition(view);
    }, 100);
  }, { passive: true, signal });

  const range = options.searchRange;
  if (validRange(range, view.state.doc.length)) {
    reveal(range);
  } else {
    if (Number.isInteger(options.caret) && options.caret >= 0) {
      view.dispatch({ selection: { anchor: Math.min(options.caret, view.state.doc.length) } });
    }
    const fraction = options.scrollFraction ?? options.initialScroll;
    if (Number.isFinite(fraction) && fraction > 0 && fraction <= 1) {
      resumeScroll(view, fraction);
    }
    if (options.focus) focus();
  }
  if (outlineEnabled) {
    observeEditorLayout(view, signal);
    scheduleOutline(view, 0);
  }
  return true;
}

// Finds text the reader selected in the page among the editor's visible
// text, every mark folded, and returns its source range. Whitespace is
// ignored: the page and the editor break lines differently. Syntax the
// editor shows near the caret is not on the page either, and the page
// draws bullets, numbers and quote bars without text.
const inlineMarks = /^(?:Emphasis|StrongEmphasis|Strikethrough|InlineCode)$/;
const blockMarks = /^(?:HeaderMark|ListMark|QuoteMark|TaskMarker)$/;

function blockMarkRanges(state) {
  const ranges = [];
  (ensureSyntaxTree(state, state.doc.length, 200) ?? syntaxTree(state)).iterate({
    enter(node) { if (blockMarks.test(node.name)) ranges.push([node.from, node.to]); },
  });
  return ranges;
}

function visibleRange(view, text, near, includeMarks, span = null) {
  const wanted = text.replace(/\s+/g, "");
  if (!wanted) return null;
  let keep = "";
  const places = [];
  const source = view.state.doc.toString();
  let visible = "";
  const marks = blockMarkRanges(view.state);
  const inMark = position => marks.some(([from, to]) => position >= from && position < to);
  const walker = document.createTreeWalker(view.contentDOM, NodeFilter.SHOW_TEXT);
  let cell = null;
  let at = 0;
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    if (node.parentElement?.closest(".md-syntax, .md-block-label")) continue;
    // A drawn code block or table says where each line or cell starts in the
    // Markdown. From there its letters follow in order, between any marks.
    const row = node.parentElement?.closest(".md-block [data-offset]");
    if (row) {
      if (row !== cell) at = view.posAtDOM(row.closest(".md-block")) + Number(row.dataset.offset);
      cell = row;
      for (const letter of node.data) {
        if (/\s/.test(letter)) continue;
        const found = source.indexOf(letter, at);
        for (let index = 0; index < letter.length; index++) places.push([row, (found < 0 ? at : found) + index]);
        if (found >= 0) at = found + letter.length;
        visible += letter;
      }
      continue;
    }
    // A widget's text all stands at the position it replaces.
    const widget = !!node.parentElement?.closest('[contenteditable="false"]');
    const base = view.posAtDOM(node, 0);
    for (let index = 0; index < node.data.length; index++) {
      if (/\s/.test(node.data[index]) || inMark(widget ? base : base + index)) continue;
      places.push([node, index]);
      visible += node.data[index];
    }
  }
  let best = -1;
  if (span) {
    if (visible.startsWith(wanted, near)) best = near;
  } else {
    for (let index = visible.indexOf(wanted); index >= 0; index = visible.indexOf(wanted, index + 1)) {
      if (best < 0 || Math.abs(index - near) < Math.abs(best - near)) best = index;
    }
  }
  if (best < 0) return null;
  const [first, start] = places[best];
  const [last, end] = places[best + wanted.length - 1];
  const drawn = node => node.nodeType === Node.ELEMENT_NODE;
  // Text typed over two cells would take the border between them along.
  if (first !== last && [first, last].some(node => drawn(node) && node.matches("th, td"))) return null;
  let from = drawn(first) ? start : view.posAtDOM(first, start);
  let to = drawn(last) ? end + 1 : view.posAtDOM(last, end + 1);
  if (span) {
    const leading = span.leading ?? 0;
    const trailing = span.trailing ?? 0;
    if (from < leading || to + trailing > view.state.doc.length ||
        /\S/.test(view.state.sliceDoc(from - leading, from) + view.state.sliceDoc(to, to + trailing))) return null;
    from -= leading;
    to += trailing;
    // The passage starts with the first block. Selected from its first
    // letter, that block goes whole with its marks, and the text left of
    // the last block keeps that block's marks: a heading or list item
    // deleted with the paragraph after it leaves no empty one behind.
    const { doc } = view.state;
    const marksOnly = (start, end) => {
      for (let position = start; position < end; position++) {
        if (!/\s/.test(doc.sliceString(position, position + 1)) && !inMark(position)) return false;
      }
      return true;
    };
    if (to > doc.lineAt(from).to && marksOnly(0, from)) {
      from = 0;
      const last = doc.lineAt(to);
      let opening = last.from;
      while (opening < last.to && marksOnly(opening, opening + 1)) opening++;
      const rest = doc.sliceString(to);
      if (rest.trim() && opening <= to && /\S/.test(doc.sliceString(last.from, opening))) keep = doc.sliceString(last.from, opening);
    }
  }
  if (!includeMarks) return { anchor: from, head: to, keep };
  // A styled span selected whole goes with its marks, so none is left behind.
  for (let grown = true; grown;) {
    grown = false;
    syntaxTree(view.state).iterate({
      from, to,
      enter(node) {
        if (!inlineMarks.test(node.name)) return;
        const open = node.node.firstChild;
        const close = node.node.lastChild;
        if (!open || !close || open === close || (node.from >= from && node.to <= to)) return;
        if (open.to >= from && close.from <= to) {
          from = Math.min(from, node.from);
          to = Math.max(to, node.to);
          grown = true;
        }
      },
    });
  }
  return { anchor: from, head: to, keep };
}

// When the selection cuts across a formatting boundary, keep the marks
// around the text left on either side. The replacement itself is plain text.
function replaceAcrossPassages(state, { anchor, head, keep = "" }, replacement) {
  const closing = [];
  const opening = [];
  syntaxTree(state).iterate({
    from: anchor, to: head,
    enter({ node }) {
      if (!inlineMarks.test(node.name)) return;
      const open = node.firstChild;
      const close = node.lastChild;
      if (!open || !close || open.from === close.from) return;
      if (open.to < anchor && anchor <= close.from && node.to <= head) closing.push(state.sliceDoc(close.from, close.to));
      if (anchor <= node.from && open.to <= head && head < close.from) opening.push(state.sliceDoc(open.from, open.to));
    },
  });
  let leading = "";
  let trailing = "";
  if (closing.length) {
    leading = state.sliceDoc(state.doc.lineAt(anchor).from, anchor).match(/[ \t]*$/)[0];
    anchor -= leading.length;
  }
  if (opening.length) {
    trailing = state.sliceDoc(head, state.doc.lineAt(head).to).match(/^[ \t]*/)[0];
    head += trailing.length;
  }
  if (!leading && !replacement && !trailing) {
    while (closing.length && closing[0] === opening[0]) {
      closing.shift();
      opening.shift();
    }
  }
  const prefix = keep + closing.reverse().join("") + leading + replacement;
  return { from: anchor, to: head, insert: prefix + trailing + opening.join(""), caret: anchor + prefix.length };
}

// One newline only wraps a Markdown source line: the paragraph would look
// split while it is typed and join again once it is saved. Return therefore
// leaves the blank line a new paragraph needs, and never more than one.
function breakParagraph(view) {
  const { state } = view;
  view.dispatch(state.changeByRange(range => {
    const insert = state.sliceDoc(Math.max(0, range.from - 1), range.from) === "\n" ? "\n" : "\n\n";
    return { changes: { from: range.from, to: range.to, insert }, range: EditorSelection.cursor(range.from + insert.length) };
  }), { scrollIntoView: true, userEvent: "input" });
  return true;
}

// Backspace at the start of a paragraph takes back all that Return put before
// it, so that the paragraph goes on where the one above it ends.
function joinParagraph(view) {
  const { doc, selection: { main } } = view.state;
  const line = doc.lineAt(main.head);
  if (!main.empty || main.head !== line.from || line.number < 3 || doc.line(line.number - 1).text.trim()) return false;
  const from = doc.sliceString(0, line.from).trimEnd().length;
  // Not onto a comment, a link's address or code.
  let above = syntaxTree(view.state).resolveInner(from, -1);
  while (above && above.name !== "Paragraph") above = above.parent;
  if (!above) return false;
  view.dispatch({ changes: { from, to: line.from }, selection: { anchor: from }, scrollIntoView: true, userEvent: "delete.backward" });
  return true;
}

// Shift-Return breaks the line inside the paragraph, with the hard break
// that stays visible in the source and survives rendering.
function breakLine(view) {
  view.dispatch(view.state.replaceSelection("\\\n"), { scrollIntoView: true, userEvent: "input" });
  return true;
}

// A list item's passage starts with its marker, which stays hidden until the
// caret reaches it. Return there starts the next item and, on an item left
// empty, ends the list, as in any Markdown editor.
const listItemSource = /^[ \t]*(?:[-*+]|\d{1,9}[.)])[ \t]/;
const listKeys = [
  { key: "Enter", run: insertNewlineContinueMarkup, shift: breakLine },
  { key: "Backspace", run: deleteMarkupBackward },
];

// A passage in a quote or an alert starts with its marks, hidden like those of
// a list item. Return parts paragraphs that stay in the quote, and Backspace
// joins them again. The text of an alert that stands on its marker's line
// moves below it first: with something below, that line is the title.
const quotePrefix = /^(?:[ \t]*>)+[ \t]?/;
// The first line of the quote or paragraph with the caret. One written after
// another paragraph shares the passage with it until the page is built.
function blockTop(state) {
  let line = state.doc.lineAt(state.selection.main.head);
  while (line.number > 1 && state.doc.line(line.number - 1).text.trim()) line = state.doc.line(line.number - 1);
  return line;
}
const quotedBreak = insert => view => {
  const { state } = view;
  const { doc, selection: { main } } = state;
  const line = doc.lineAt(main.head), top = blockTop(state);
  // A line without a mark goes on with the quote above it, unless it is blank.
  let marks = line;
  while (marks.number > top.number && marks.text.trim() && !quotePrefix.test(marks.text)) marks = doc.line(marks.number - 1);
  const prefix = quotePrefix.exec(marks.text)?.[0] ?? "";
  if (main.empty && line.number > top.number && !line.text.replace(quotePrefix, "").trim()) return true;
  const marker = alertMarks.exec(top.text)?.[0].length, marked = marker && top.from + marker;
  // Right after the marker comes the first line of the text, not a new paragraph.
  const first = main.empty && main.head === marked;
  const text = !first ? insert(prefix) : marked < top.to ? "" : "\n" + prefix;
  const changes = [{ from: main.from, to: main.to, insert: text }];
  let caret = main.from + text.length;
  if (marked && marked < top.to && main.from >= marked) {
    const below = "\n" + quotePrefix.exec(top.text)[0];
    const end = top.from + top.text.slice(0, marker).trimEnd().length;
    changes.unshift({ from: end, to: marked, insert: below });
    caret += below.length - (marked - end);
  }
  view.dispatch({ changes, selection: { anchor: caret }, scrollIntoView: true, userEvent: "input" });
  return true;
};
const quoteKeys = [
  { key: "Enter", run: quotedBreak(prefix => "\n" + prefix.trimEnd() + "\n" + prefix), shift: quotedBreak(prefix => "\\\n" + prefix) },
  {
    key: "Backspace",
    run(view) {
      const { doc, selection: { main } } = view.state;
      const line = doc.lineAt(main.head);
      const prefix = quotePrefix.exec(line.text)?.[0];
      if (!main.empty || !prefix) return false;
      const top = blockTop(view.state), marks = alertMarksBelow.exec(doc.sliceString(top.from))?.[0].length ?? 0;
      if (main.head === top.from + marks) return true;
      if (main.head !== line.from + prefix.length) return false;
      let above = line.number - 1;
      while (above >= top.number && !doc.line(above).text.replace(quotePrefix, "").trim()) above--;
      if (above >= top.number) {
        const end = doc.line(above);
        const from = end.from + end.text.replace(/\\$/, "").length;
        view.dispatch({ changes: { from, to: main.head }, selection: { anchor: from }, scrollIntoView: true, userEvent: "delete.backward" });
      }
      return true;
    },
  },
];

// A paragraph becomes a quote or an alert once its marks are typed, and the
// keys do in it what they do there.
const quoted = view => quotePrefix.test(blockTop(view.state).text);
const paragraphKeys = [
  {
    key: "Enter",
    run: view => (quoted(view) ? quoteKeys[0].run : breakParagraph)(view),
    shift: view => (quoted(view) ? quoteKeys[0].shift : breakLine)(view),
  },
  { key: "Backspace", run: view => (quoted(view) ? quoteKeys[1].run : joinParagraph)(view) },
];

// kind is "cell" for the text of one table cell, and "source" for Markdown to
// show as it is written. Their table keeps the history of both. resume is the
// snapshot of an editor of this Markdown that this one goes on from. redraw is
// whether the page shows a diagram drawn from other code than this.
function createPassageEditor(parent, markdownSource, { resume, caret, hit, select, label, page, pageLines, pageBreaks, compactSoftBreaks, paragraphBreaks, kind, redraw, onChange, onKeyDown }) {
  const inList = !kind && listItemSource.test(markdownSource);
  const inQuote = !kind && compactSoftBreaks && quotePrefix.test(markdownSource) &&
    !listItemSource.test(markdownSource.replace(quotePrefix, ""));
  const returns = inQuote ? quoteKeys[0].run : paragraphBreaks ? paragraphKeys[0].run : inList && insertNewlineContinueMarkup;
  if (!document.getElementById("mdpress-passage-style")) {
    const style = document.createElement("style");
    style.id = "mdpress-passage-style";
    style.textContent = passageStyle;
    document.head.append(style);
  }
  if (!kind) markFences(parent, markdownSource);
  const editable = new Compartment();
  const drawing = page?.drawing;
  let openingHit;
  let marksOpen = false;
  let asOpened = false;
  const view = new EditorView({
    state: EditorState.create({
      doc: markdownSource,
      selection: resume?.selection ?? { anchor: caret },
      extensions: [
        interactionState.init(() => ({ focused: resume?.focused ?? (!select && !hit), dragging: false, composing: false })),
        resume?.history ? historyField.init(() => resume.history) : [],
        compositionHistory,
        markdown({ extensions: kind === "cell" ? cellExtensions : markdownExtensions, addKeymap: false }),
        kind === "source" ? [] : passagePresentation(compactSoftBreaks, pageLines, pageBreaks, page, kind, !kind && blocksOf(markdownSource, parent)),
        // The page draws the marker of the item. Once it is deleted here, the
        // page's goes too, without waiting for the page to be built again.
        inList ? EditorView.editorAttributes.compute(["doc"], state => ({
          class: "md-list-passage" + (listItemSource.test(state.doc.line(1).text) ? "" : " md-unlisted"),
        })) : [],
        editable.of([]),
        drawSelection(),
        EditorView.lineWrapping,
        dividedPassage,
        clickPastLineEnd,
        doubleClickWord,
        EditorView.contentAttributes.of({
          "aria-label": label,
          "aria-keyshortcuts": "Meta+Enter Escape Meta+S",
          autocapitalize: "off",
          autocomplete: "off",
          spellcheck: "false",
        }),
        EditorView.focusChangeEffect.of((_state, focused) => interaction.of({ focused })),
        EditorView.domEventObservers({
          // Hold the syntax as it is while the button is down: revealing it
          // mid-click reflows the line, and the caret would follow the text.
          pointerdown(event, view) {
            if (pressesMainButton(event)) view.dispatch({ effects: interaction.of({ dragging: true }) });
          },
        }),
        EditorView.domEventHandlers({
          keydown: onKeyDown,
          mousedown(event, view) {
            // Marks that the first click opened or folded have moved the word
            // under the pointer. The caret still stands at the word clicked.
            const first = openingHit;
            openingHit = null;
            const wereOpen = marksOpen;
            marksOpen = !!view.contentDOM.querySelector(".md-syntax");
            if (event.detail !== 2 || event.button !== 0 ||
                event.shiftKey || event.altKey || event.metaKey || event.ctrlKey) return false;
            const { main } = view.state.selection;
            if (!first && !(main.empty && (wereOpen || marksOpen))) return false;
            const word = first ? wordRange(view.state, first.anchor) : wordRange(view.state, main.head, main.assoc);
            view.dispatch({ selection: word, userEvent: "select.pointer" });
            return true;
          },
        }),
        EditorView.updateListener.of(update => {
          if (update.docChanged || update.selectionSet) asOpened = false;
          if (update.docChanged) {
            openingHit = null;
            if (!kind) markFences(parent, update.state.doc.toString());
            if (drawing) drawPassage(drawing, update.view);
            onChange(update);
          }
        }),
        keymap.of([...(inQuote ? quoteKeys : paragraphBreaks ? paragraphKeys : []),
          ...(inList ? listKeys : []), ...dividedKeys,
          ...historyKeymap, ...linkBoundaryKeys, ...defaultKeymap.filter(binding => binding.key !== "Mod-Enter")]),
      ],
    }),
    parent,
  });
  if (drawing) {
    parent.append(drawing);
    if (redraw || !drawing.firstChild) drawPassage(drawing, view);
  }
  let matched = false;
  if (select || hit) {
    // The first parse stops after a few milliseconds. Cut short on a slow
    // machine, it leaves marks unfolded and the page's text unmatched.
    forceParsing(view, view.state.doc.length, 1000);
    const target = select ?? hit;
    const range = select?.whole ? { anchor: 0, head: view.state.doc.length }
      : visibleRange(view, target.text ?? "", target.near ?? 0, !!select && !select.preserveMarks, select?.span);
    const effects = interaction.of({ focused: true });
    if (range && range.anchor < range.head) {
      matched = true;
      if (hit && !select) openingHit = range;
      if (typeof select?.replacement === "string") {
        const { caret, ...changes } = select.span ? replaceAcrossPassages(view.state, range, select.replacement) :
          { from: range.anchor, to: range.head, insert: select.replacement, caret: range.anchor + select.replacement.length };
        view.dispatch({ changes, selection: { anchor: caret }, effects, userEvent: "input.type" });
      } else {
        view.dispatch({ selection: select ? range : { anchor: hit.after ? range.head : range.anchor }, effects,
          annotations: select ? [] : openedByClick.of(true) });
      }
    } else view.dispatch({ effects });
  }
  asOpened = true;
  const pointer = new AbortController();
  view.contentDOM.addEventListener("keydown", keepCandidateKey, { capture: true, signal: pointer.signal });
  watchPointerRelease(() => {
    if (view.dom.isConnected && view.state.field(interactionState).dragging) {
      view.dispatch({ effects: interaction.of({ dragging: false }) });
    }
  }, pointer.signal);
  return {
    element: view.contentDOM,
    view,
    matched,
    value: () => view.state.doc.toString(),
    composing: () => composing(view),
    // What an editor of a part of this Markdown needs to go on from here.
    // Undoing in a part what was done to the whole would put words in it that
    // stood outside it, so only an editor of the whole keeps the history. The
    // focus counts in a window behind others too.
    snapshot: (from, to) => {
      const { doc, selection } = view.state;
      const place = at => Math.max(0, Math.min(to, at) - from);
      return {
        selection: EditorSelection.single(place(selection.main.anchor), place(selection.main.head)),
        history: from === 0 && to === doc.length ? view.state.field(historyField) : null,
        focused: view.root.activeElement === view.contentDOM,
      };
    },
    caret: () => view.state.selection.main.head,
    caretTop: () => view.coordsAtPos(view.state.selection.main.head)?.top,
    focus: () => view.focus(),
    // Keys typed before the passage opened arrive here as text. A Return
    // among them still means what Return means in this passage.
    insertText: text => text.split("\n").forEach((part, index) => {
      if (index && !(returns && returns(view))) {
        view.dispatch({ ...view.state.replaceSelection("\n"), userEvent: "input.type" });
      }
      if (part) view.dispatch({ ...view.state.replaceSelection(part), userEvent: "input.type" });
    }),
    selectAll: () => view.dispatch({ selection: { anchor: 0, head: view.state.doc.length } }),
    // Whether an arrow key would leave the passage: the caret is at its
    // start or end, or on its first or last line. Up and Down give the
    // caret's distance from the left, to keep it in the next block. For a
    // table, a selection can leave a cell as well.
    atEdge: (key, selecting = false) => {
      const range = view.state.selection.main;
      if (!range.empty && !selecting) return null;
      const end = view.state.doc.length;
      if (key === "ArrowLeft") return range.head === 0 ? {} : null;
      // A click before the first word is at the start, whatever marks it opened.
      if (key === "Backspace") return range.head === 0 || asOpened && /^[*_~=`[]+$/.test(view.state.sliceDoc(0, range.head)) ? {} : null;
      if (key === "ArrowRight") return range.head === end ? {} : null;
      const here = view.coordsAtPos(range.head);
      const edge = view.coordsAtPos(key === "ArrowUp" ? 0 : end);
      if (!here || !edge) return null;
      const down = box => readingHeight(view, box);
      const onEdge = key === "ArrowUp" ? down(here) <= down(edge) + 1 : down(here) + here.bottom - here.top >= down(edge) + edge.bottom - edge.top - 1;
      return onEdge ? { x: here.left } : null;
    },
    // Shows the text as read, with every mark folded, until the saved page
    // replaces it; putting the old rendering back would show the old words.
    settle: () => {
      pointer.abort();
      view.contentDOM.blur();
      // The page shows a diagram by its drawing alone.
      if (drawing && passageDiagram(view.state)) parent.classList.add("is-drawn");
      else if (drawing) {
        parent.classList.remove("mdpress-diagram-edit");
        drawing.remove();
      }
      view.dispatch({
        selection: { anchor: view.state.selection.main.head },
        effects: [editable.reconfigure(EditorView.editable.of(false)),
          interaction.of({ focused: false, dragging: false, composing: false })],
      });
    },
    destroy: () => {
      pointer.abort();
      view.destroy();
    },
  };
}

window.__mdpressReadPage = readPage;
window.__mdpressCreatePassageEditor = createPassageEditor;
window.__mdpressCreateTableEditor = (table, markdown, options) => createTableEditor(createPassageEditor, table, markdown, options);
window.mdpressEditor = { open, focus, format, setSourceMode, setLineNumbers, setVim, setAppearance, reveal, revealHeading, replaceSelection, replaceRange, reload, editHistory, snapshot, find,
  beginImageInsertion, finishImageInsertion, captureViewport, restoreViewport };
post({ type: "ready" });
