import { codeFolding, foldEffect, foldable, foldedRanges, syntaxTree, unfoldEffect } from "@codemirror/language";
import { Decoration, EditorView, ViewPlugin, WidgetType } from "@codemirror/view";

// A chevron beside each heading folds the section under it, as far as the
// next heading of the same or a higher level. It shows while the pointer is
// on the heading and stays while the section is folded.

let phrases = { fold: "Fold section", unfold: "Unfold section", folded: "Folded section" };

export function setFoldPhrases(chinese) {
  phrases = chinese
    ? { fold: "折叠本节", unfold: "展开本节", folded: "已折叠的内容" }
    : { fold: "Fold section", unfold: "Unfold section", folded: "Folded section" };
}

function foldAt(state, from, to) {
  let found = null;
  foldedRanges(state).between(from, to, (start, end) => {
    if (!found && start === to) found = { from: start, to: end };
  });
  return found;
}

class FoldWidget extends WidgetType {
  constructor(folded) {
    super();
    this.folded = folded;
  }

  eq(other) { return other.folded === this.folded; }

  toDOM(view) {
    const button = document.createElement("button");
    button.type = "button";
    this.updateDOM(button);
    // Keep the caret in place for pointer users. The native click still
    // works for the pointer, keyboard, and assistive technologies.
    button.addEventListener("mousedown", event => {
      event.preventDefault();
      event.stopPropagation();
    });
    button.addEventListener("click", event => {
      event.stopPropagation();
      toggle(view, view.posAtDOM(button));
    });
    return button;
  }

  updateDOM(button) {
    button.className = "md-fold" + (this.folded ? " md-fold-closed" : "");
    button.setAttribute("aria-expanded", String(!this.folded));
    button.setAttribute("aria-label", this.folded ? phrases.unfold : phrases.fold);
    button.title = this.folded ? phrases.unfold : phrases.fold;
    return true;
  }

  ignoreEvent() { return true; }
}

function toggle(view, position) {
  const line = view.state.doc.lineAt(position);
  const folded = foldAt(view.state, line.from, line.to);
  if (folded) {
    view.dispatch({ effects: unfoldEffect.of(folded) });
    return;
  }
  const range = foldable(view.state, line.from, line.to);
  if (!range) return;
  // A caret inside the section would unfold it again at once; it moves to
  // the heading, which stays in view.
  const head = view.state.selection.main.head;
  const selection = head > range.from && head <= range.to ? { anchor: line.to } : undefined;
  view.dispatch({ selection, effects: foldEffect.of(range) });
}

function chevrons(view) {
  const { state } = view;
  const widgets = [];
  for (const { from, to } of view.visibleRanges) {
    syntaxTree(state).iterate({
      from, to,
      enter(node) {
        if (!/^(?:ATXHeading[1-6]|SetextHeading[12])$/.test(node.name)) return node.name === "Document";
        const line = state.doc.lineAt(node.from);
        if (widgets.length && widgets.at(-1).from === line.from) return false;
        const folded = Boolean(foldAt(state, line.from, line.to));
        if (folded || foldable(state, line.from, line.to)) {
          widgets.push(Decoration.widget({ widget: new FoldWidget(folded), side: -1 }).range(line.from));
        }
        return false;
      },
    });
  }
  return Decoration.set(widgets, true);
}

const headingChevrons = ViewPlugin.fromClass(class {
  constructor(view) { this.decorations = chevrons(view); }

  update(update) {
    if (update.docChanged || update.viewportChanged ||
        foldedRanges(update.startState) !== foldedRanges(update.state) ||
        syntaxTree(update.startState) !== syntaxTree(update.state)) {
      this.decorations = chevrons(update.view);
    }
  }
}, { decorations: plugin => plugin.decorations });

// Opens the folds that hide a position, such as a heading the outline jumps
// to, and reports whether any did.
export function unfoldAround(view, position) {
  const effects = [];
  foldedRanges(view.state).between(position, position, (from, to) => {
    if (from < position && position <= to) effects.push(unfoldEffect.of({ from, to }));
  });
  if (effects.length) view.dispatch({ effects });
  return effects.length > 0;
}

export const headingFolding = [
  codeFolding({
    placeholderDOM(_view, onclick) {
      const element = document.createElement("span");
      element.className = "md-fold-placeholder";
      element.textContent = "…";
      element.setAttribute("aria-label", phrases.folded);
      element.title = phrases.unfold;
      element.onclick = onclick;
      return element;
    },
  }),
  headingChevrons,
  EditorView.editorAttributes.of({ class: "md-foldable" }),
];
