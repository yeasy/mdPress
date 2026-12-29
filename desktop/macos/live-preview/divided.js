import { EditorSelection } from "@codemirror/state";
import { EditorView, ViewPlugin } from "@codemirror/view";
import { wordRange } from "./words.js";

// In a book shown as two facing pages, a passage can go on over the page. Its
// lines are then in columns side by side, where a later line can be higher on
// the screen than the one before. CodeMirror finds a line by its height alone,
// so in such a passage the browser finds the place of a click and of the line
// above or below.
const parts = view => Array.from(view.contentDOM.getClientRects()).filter(part => part.height);
const isDivided = view => parts(view).length > 1;

// readingHeight tells how far down the passage a box is, as if it were in one column.
export function readingHeight(view, box) {
  let above = 0;
  const all = parts(view);
  for (const part of all) {
    if (part === all.at(-1) || box.left >= part.left - 2 && box.left <= part.right + 2) return above + box.top - part.top;
    above += part.height;
  }
  return box.top;
}

function placeAt(view, x, y) {
  // Beside or below a part, the nearest line of it is meant.
  const away = part => Math.max(part.left - x, x - part.right, 0);
  const part = parts(view).reduce((best, next) => away(next) < away(best) ? next : best);
  const left = Math.max(part.left + 1, Math.min(part.right - 1, x)), top = Math.max(part.top + 2, Math.min(part.bottom - 2, y));
  const found = document.caretPositionFromPoint?.(left, top);
  const range = found ? null : document.caretRangeFromPoint?.(left, top);
  const node = found ? found.offsetNode : range?.startContainer;
  if (!node || !view.contentDOM.contains(node)) return null;
  const pos = view.posAtDOM(node, found ? found.offset : range.startOffset);
  // Where a line wraps, one place in the text is on two lines.
  const before = view.coordsAtPos(pos, -1);
  return { pos, assoc: before && top >= before.top && top <= before.bottom && Math.abs(before.left - left) < part.width / 2 ? -1 : 1 };
}

const clicks = EditorView.mouseSelectionStyle.of((view, event) => {
  if (event.button !== 0 || event.altKey || event.metaKey || event.ctrlKey || !isDivided(view)) return null;
  let start = placeAt(view, event.clientX, event.clientY);
  if (!start) return null;
  const around = ({ pos, assoc }) => {
    const line = view.state.doc.lineAt(pos);
    return event.detail === 2 ? wordRange(view.state, pos, assoc) : event.detail > 2 ? EditorSelection.range(line.from, line.to)
      : EditorSelection.cursor(pos, assoc);
  };
  let before = view.state.selection.main;
  return {
    get(current, extend) {
      const from = around(start), to = around(placeAt(view, current.clientX, current.clientY) ?? start);
      if (extend) return EditorSelection.create([before.extend(to.from, to.to)]);
      if (event.detail < 2) return start.pos === to.head ? EditorSelection.create([to]) : EditorSelection.single(start.pos, to.head);
      return to.from < from.from ? EditorSelection.single(from.to, to.from) : EditorSelection.single(from.from, to.to);
    },
    update(update) {
      if (!update.docChanged) return;
      start = { ...start, pos: update.changes.mapPos(start.pos) };
      before = before.map(update.changes);
    },
  };
});

const move = (forward, unit, extend) => view => {
  if (!isDivided(view)) return false;
  const selection = view.root.getSelection();
  if (!selection.focusNode || !view.contentDOM.contains(selection.focusNode)) return false;
  selection.modify(extend ? "extend" : "move", forward ? "forward" : "backward", unit);
  if (!view.contentDOM.contains(selection.focusNode)) return false;
  const { main } = view.state.selection;
  let head = view.posAtDOM(selection.focusNode, selection.focusOffset);
  if (unit === "line" && head === main.head) head = forward ? view.state.doc.length : 0;
  // A place where a line wraps belongs to the line the caret was moved along.
  const assoc = unit === "lineboundary" ? forward ? -1 : 1 : 0;
  view.dispatch({ selection: extend ? EditorSelection.single(main.anchor, head) : EditorSelection.create([EditorSelection.cursor(head, assoc)]),
    userEvent: "select" });
  return true;
};
const key = (name, forward, unit) => ({ ...name, run: move(forward, unit), shift: move(forward, unit, true) });

// Chrome leaves the layers CodeMirror draws in at the foot of the page before
// when the whole passage has moved to the top of the next.
const isLeftBehind = view => {
  const layer = view.scrollDOM.querySelector(":scope > .cm-cursorLayer")?.getBoundingClientRect();
  const box = view.scrollDOM.getBoundingClientRect();
  return !!layer && (Math.abs(layer.left + view.scrollDOM.scrollLeft - box.left) > 2 || Math.abs(layer.top + view.scrollDOM.scrollTop - box.top) > 2);
};

// The caret and selection CodeMirror draws are for a box in one piece. The
// browser's own take their place in a divided passage (pages.css).
const nativeCaret = ViewPlugin.define(view => {
  const measure = {
    read: view => isDivided(view) || isLeftBehind(view),
    write: (divided, { dom }) => dom.parentElement?.classList.toggle("mdpress-divided", divided),
  };
  view.requestMeasure(measure);
  return {
    // At once when the passage opens, before its caret is first drawn.
    focus: () => measure.write(measure.read(view), view),
    update(update) { if (update.docChanged || update.selectionSet || update.geometryChanged) view.requestMeasure(measure); },
  };
}, { eventObservers: { focus() { this.focus(); } } });

export const dividedPassage = [clicks, nativeCaret];
export const dividedKeys = [
  key({ key: "ArrowUp" }, false, "line"), key({ key: "ArrowDown" }, true, "line"),
  key({ mac: "Ctrl-p" }, false, "line"), key({ mac: "Ctrl-n" }, true, "line"),
  key({ key: "Home" }, false, "lineboundary"), key({ key: "End" }, true, "lineboundary"),
  key({ mac: "Cmd-ArrowLeft" }, false, "lineboundary"), key({ mac: "Cmd-ArrowRight" }, true, "lineboundary"),
];
