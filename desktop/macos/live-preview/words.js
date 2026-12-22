import { CharCategory, EditorSelection, findClusterBreak } from "@codemirror/state";
import { EditorView } from "@codemirror/view";

// Scripts written without spaces between words. CodeMirror takes a run of
// them, up to the next space or punctuation mark, for a single word.
const unspaced = /[\p{sc=Han}\p{sc=Hiragana}\p{sc=Katakana}\p{sc=Thai}\p{sc=Lao}\p{sc=Khmer}\p{sc=Myanmar}]/u;
const words = new Intl.Segmenter(undefined, { granularity: "word" });

// The word a double click selects: the one the character beside pos is in,
// before it when bias is negative. A run of spaces or punctuation counts too.
export function wordRange(state, pos, bias = 1) {
  const line = state.doc.lineAt(pos);
  if (!line.length) return EditorSelection.cursor(pos);
  const at = pos - line.from;
  const before = at === line.length || (at > 0 && bias < 0);
  let from = before ? findClusterBreak(line.text, at, false) : at;
  let to = before ? at : findClusterBreak(line.text, at);
  const clicked = from;
  const categorize = state.charCategorizer(pos);
  const category = categorize(line.text.slice(from, to));
  while (from > 0) {
    const previous = findClusterBreak(line.text, from, false);
    if (categorize(line.text.slice(previous, from)) !== category) break;
    from = previous;
  }
  while (to < line.length) {
    const next = findClusterBreak(line.text, to);
    if (categorize(line.text.slice(to, next)) !== category) break;
    to = next;
  }
  const run = line.text.slice(from, to);
  if (category === CharCategory.Word && unspaced.test(run)) {
    const { index, segment } = words.segment(run).containing(clicked - from);
    from += index;
    to = from + segment.length;
  }
  return EditorSelection.undirectionalRange(line.from + from, line.from + to);
}

// A double click selects a word, and dragging from it adds whole words.
export const doubleClickWord = EditorView.mouseSelectionStyle.of((view, event) => {
  if (event.button !== 0 || event.detail !== 2 || event.shiftKey || event.altKey || event.metaKey || event.ctrlKey) return null;
  const wordAt = ({ clientX, clientY }) => {
    const { pos, assoc } = view.posAndSideAtCoords({ x: clientX, y: clientY }, false);
    return wordRange(view.state, pos, assoc);
  };
  let first = wordAt(event);
  return {
    get(current) {
      const word = wordAt(current);
      if (word.from >= first.from && word.to <= first.to) return EditorSelection.create([first]);
      return word.from < first.from ? EditorSelection.single(first.to, word.from)
        : EditorSelection.single(first.from, word.to);
    },
    update(update) {
      if (update.docChanged) first = first.map(update.changes);
    },
  };
});
