import { Annotation, EditorSelection, Facet, MapMode, Prec, StateEffect, StateField } from "@codemirror/state";
import { ensureSyntaxTree, syntaxTree } from "@codemirror/language";
import { Decoration, Direction, EditorView, ViewPlugin, WidgetType } from "@codemirror/view";
import katex from "katex";
import { alertIcon, alertLabel, alertMarks, alertMarksBelow, alertOf, textLanguage } from "./alerts.js";
import { FenceLabel, fenceLanguage, noteDefinition, pageColors, pageShows, shownIn } from "./page.js";

export const interaction = StateEffect.define();
export const interactionState = StateField.define({
  create: () => ({ focused: false, dragging: false, composing: false }),
  update(current, transaction) {
    for (const effect of transaction.effects) {
      if (effect.is(interaction)) current = { ...current, ...effect.value };
    }
    return current;
  },
});

const passage = Facet.define({ combine: values => values[0] ?? false });
// Whether the page keeps the drawing of the passage's diagram, apart from its code.
const drawingKept = Facet.define({ combine: values => values[0] ?? false });

// The kinds of blocks the page shows a passage as.
const allBlocks = { quote: true, alert: true, list: true, heading: true };
const pageBlocks = Facet.define({ combine: values => values[0] ?? allBlocks });
const listMark = "[ \\t]*(?:[-*+]|\\d{1,9}[.)])[ \\t]";
export function blocksOf(markdown, element) {
  return {
    quote: !!element.closest("blockquote, .alert") || new RegExp(`^(?:${listMark})*[ \\t]*>`, "m").test(markdown),
    alert: !!element.closest(".alert") || alertMarks.test(markdown),
    list: !!element.closest("li") || new RegExp(`^[ \\t>]*${listMark}`, "m").test(markdown),
    heading: !!element.closest("h1, h2, h3, h4, h5, h6") || /^[ \t>]*#{1,6}(?:[ \t]|$)/m.test(markdown),
  };
}

// Whether the caret of a passage is where a click put it, the click that opened
// the passage included. That one is not a pointer event to CodeMirror, which
// then would not hand its caret to Safari.
export const openedByClick = Annotation.define();
const clicked = StateField.define({
  create: () => false,
  update: (value, transaction) => !transaction.docChanged &&
    (transaction.selection ? transaction.isUserEvent("select.pointer") || !!transaction.annotation(openedByClick) : value),
});

// In the reading page a soft Markdown break is prose whitespace. Keep existing
// breaks compact and leave new breaks visible as the author types.
const originalBreaks = StateField.define({
  create(state) {
    return Array.from(state.doc.toString().matchAll(/\n/g), match => match.index);
  },
  update(breaks, transaction) {
    if (!transaction.docChanged) return breaks;
    return breaks.flatMap(position => {
      const next = transaction.changes.mapPos(position, 1, MapMode.TrackAfter);
      return next === null ? [] : [next];
    });
  },
});

// The page joins Chinese and Japanese lines that were only wrapped in the
// source, with the rule of internal/markdown/cjk_breaks.go, which says why.
const unspacedText = "[\\p{Script=Han}\\p{Script=Hiragana}\\p{Script=Katakana}\\p{Script=Bopomofo}\\u3000-\\u303F・ー\\uFE30-\\uFE4F\\uFF00-\\uFF9F\\uFFE0-\\uFFEF]";
const sharedPunct = "[“”‘’…—]";
const afterStop = /[，。、；：！？]\n(?!\p{Script=Hangul})|\n[，。、；：！？]/u;
const insideText = new RegExp(`${unspacedText}\\n${unspacedText}|${unspacedText}\\n${sharedPunct}|${sharedPunct}\\n${unspacedText}|${unspacedText}${sharedPunct}+\\n${sharedPunct}+${unspacedText}`, "u");
const markup = /!\[[^\]\n]*\]\([^()\n]*\)|\[\^[^\]\s]+\]|\]\([^()\n]*\)|<\/?[a-z][^<>]*>|[*_~`[\]]/gi;
function joinsLines(text, at) {
  const shown = part => part.replace(markup, piece => piece[0] === "!" ? "\uFFFC" : "");
  const line = text.slice(text.lastIndexOf("\n", at - 1) + 1, at);
  const end = text.indexOf("\n", at + 1);
  const joint = shown(line) + "\n" + shown(text.slice(at + 1, end < 0 ? undefined : end));
  if (!joint.startsWith("\n") && !joint.endsWith("\n") && afterStop.test(joint)) return true;
  return line.replace(/[\u2E80-\u{10FFFF}]/gu, "  ").length >= 60 && !/^\s*(\*{1,3}|_{1,3})(?:(?!\1).)+\1\s*$/.test(line) && insideText.test(joint);
}

// The page ends Chinese lines between words (mdpress.phraseBreaks), at places
// chosen for the paragraph as a whole (mdpress.phraseLines). A passage opened
// on it keeps those lines: words stay whole, and what did not fit at the end of
// a line holds together, so that it does not fit here either. Text that is
// edited goes back to the usual breaks; the rest is not measured again, which
// would move the line under the caret.
// A closing quote ends a word even before 的, as it can end a line on the page.
// Code breaks where it does on the page, and marks inside it would cut its box.
const codeOnPage = /(`+)[^`](?:[\s\S]*?[^`])?\1(?!`)/g;
const wordOnPage = /[“‘（《「『【]*[\p{Script=Han}\p{Nd}]+[，。、；：！？…”’）》」』】]*/gu;
const wholeWord = Decoration.mark({ class: "md-word" });
const lineStart = Decoration.mark({ class: "md-word", inclusive: false });

// lineStartsIn finds the starts of the page's lines in the Markdown. Both have
// the same Chinese characters in the same order, or this gives up; what lies
// between two of them is looked up by its text.
function lineStartsIn(markdown, lines) {
  // The page does not show where a link goes.
  const source = markdown.replace(/\]\([^()\n]*\)/g, target => "]" + " ".repeat(target.length - 1));
  const han = /\p{Script=Han}/gu;
  const shown = Array.from(lines.text.matchAll(han), match => match.index);
  const written = Array.from(source.matchAll(han), match => match.index);
  if (shown.length !== written.length || shown.some((at, i) => lines.text[at] !== source[written[i]])) return [];
  const place = offset => {
    const next = shown.findIndex(at => at >= offset);
    if (shown[next] === offset) return written[next];
    const before = (next < 0 ? shown.length : next) - 1;
    const from = before < 0 ? 0 : written[before] + 1;
    const to = next < 0 ? source.length : written[next];
    const between = source.slice(from, to);
    const lead = lines.text.slice(offset, next < 0 ? undefined : shown[next]).split(/[\s\uFFFC\u2060]/)[0];
    const found = lead ? between.lastIndexOf(lead) : between.search(/[`$!]/);
    return found < 0 ? to : from + found;
  };
  return lines.starts.map(({ from, to }) => {
    const start = place(from);
    return [start, start + source.slice(start, place(to)).trimEnd().length];
  }).filter(([from, to]) => to - from > 1);
}

// breaks has the offsets where a line may end, for an editor that cannot call
// the page's own functions, as in the Mac app.
function wordsOf(state, lines, breaks) {
  const text = state.doc.toString();
  breaks ??= window.mdpress?.phraseBreaks?.(text) ?? [];
  if (!breaks.length) return Decoration.none;
  const starts = lines ? lineStartsIn(text, lines) : [];
  const code = Array.from(text.matchAll(codeOnPage), match => [match.index, match.index + match[0].length]);
  const ends = [...new Set(breaks.concat(starts.map(([from]) => from), text.length))].sort((a, b) => a - b);
  const words = starts.map(([from, to]) => lineStart.range(from, to));
  let from = 0;
  for (const to of ends) {
    for (const word of text.slice(from, to).matchAll(wordOnPage)) {
      const at = from + word.index;
      if (word[0].length > 1 && /\p{Script=Han}/u.test(word[0]) && !code.some(([start, end]) => at >= start && at < end)) {
        words.push(wholeWord.range(at, at + word[0].length));
      }
    }
    from = to;
  }
  return Decoration.set(words, true);
}

const pageWords = StateField.define({
  create: state => wordsOf(state, null),
  update(words, transaction) {
    if (!transaction.docChanged) return words;
    const kept = transaction.state.field(interactionState).composing ? words
      : words.update({ filter: (from, to) => !transaction.changes.touchesRange(from, to) });
    return kept.map(transaction.changes);
  },
  provide: field => EditorView.decorations.from(field),
});

// Until the text is edited, a passage has the page's own line ends, so that
// opening it moves nothing. pageLineEnds finds them in the Markdown, and gives
// up where the page shows something else than the source says. It also finds the
// characters the page sets off from a Latin word or number beside them: the
// browser's own gaps (text-autospace) are not quite where the page has them.
const gapOnPage = /^(?:\p{Script=Han}[\p{Script=Latin}\p{Script=Greek}\p{Nd}]|[\p{Script=Latin}\p{Script=Greek}\p{Nd}]\p{Script=Han})$/u;
// Two marks of punctuation that the page closes up (phrase-pair in phrases.js).
const pairOnPage = globalThis.CSS?.supports("text-spacing-trim", "trim-start") ? /$^/ :
  /^(?:[，。、；：）》」』】〕〉][，。、；：）》」』】〕〉（《「『【〔〈]|[（《「『【〔〈][（《「『【〔〈])$/;
// With compactSoftBreaks only a hard break ends a line of the page by itself.
function pageLineEnds(markdown, lines, compactSoftBreaks) {
  const rows = Array.from(markdown.matchAll(compactSoftBreaks ? /(?<= {2}|\\)\n/g : /\n/g), match => match.index);
  if (!lines?.parts || lines.parts.length !== rows.length + 1) return null;
  const { places: shown, whole, source } = shownIn(markdown, lines.text);
  if (!whole) return null;
  const ends = [];
  for (const [row, part] of lines.parts.entries()) {
    for (const { next, inside, short } of part) {
      if (next === null) {
        ends.push({ from: rows[row] ?? markdown.length, short, last: true });
        continue;
      }
      const place = shown.get(next);
      if (!place) return null;
      let from = place.from, to = from;
      if (inside) {
        const [, ticks, padding] = /^(`+)( ?)/.exec(source.slice(from)) ?? [];
        if (!ticks) return null;
        const start = from + ticks.length + padding.length;
        from = start + inside[0];
        to = start + inside[1];
        if (/\S/.test(markdown.slice(from, to))) return null;
      } else {
        const space = /\s+/.exec(source.slice(place.after, from));
        if (space) {
          from = place.after + space.index;
          to = from + space[0].length;
        }
      }
      if (rows.some(at => at >= place.after && at < to)) return null;
      ends.push({ from, to, short });
    }
  }
  const starts = new Set(lines.parts.flat().map(line => line.next));
  const gaps = [];
  // The browser sets the gaps itself where the page has none of its own.
  for (let i = lines.plain ? lines.text.length : 1; i < lines.text.length; i++) {
    if (starts.has(i)) continue;
    const beside = lines.text.slice(i - 1, i + 1);
    if (pairOnPage.test(beside)) gaps.push({ at: shown.get(i).from, pair: true });
    if (!gapOnPage.test(beside)) continue;
    const after = /\p{Script=Han}/u.test(lines.text[i - 1]);
    gaps.push({ at: shown.get(after ? i - 1 : i).from, after });
  }
  return { ends, gaps };
}

class LineEndWidget extends WidgetType {
  constructor(short, last) {
    super();
    this.short = short;
    this.last = last;
  }
  eq(other) { return this.short === other.short && this.last === other.last; }
  toDOM() {
    const end = document.createElement("span");
    end.className = this.last ? "md-line-fill" : "md-line-end";
    if (this.short) end.style.paddingInlineStart = this.short.toFixed(2) + "px";
    return end;
  }
  ignoreEvent() { return false; }
}

const passageWidth = ViewPlugin.fromClass(class {
  constructor(view) {
    let width;
    this.observer = window.ResizeObserver && new ResizeObserver(() => {
      const now = view.contentDOM.clientWidth;
      if (width !== undefined && now !== width && view.state.field(pageLines)) view.dispatch({ effects: passageResized.of(null) });
      width = now;
    });
    this.observer?.observe(view.contentDOM);
  }
  destroy() { this.observer?.disconnect(); }
});

const inlineStyles = {
  StrongEmphasis: "md-strong",
  Emphasis: "md-emphasis",
  Strikethrough: "md-strikethrough",
  InlineCode: "md-code",
};
const textTags = new Set("abbr b cite del em i ins kbd mark q s samp small strong sub sup u var".split(" "));
// Inline code is a code element, so that it looks as the page's own does.
const inlineTag = name => name === "InlineCode" ? "code" : "span";

function source(doc, node) {
  return doc.sliceString(node.from, node.to);
}

function linkKey(label) {
  return label.trim().replace(/\s+/g, " ").toUpperCase().toLowerCase();
}

function linkDestination(doc, url) {
  return source(doc, url).replace(/^<(.*)>$/, "$1");
}

export function leadingMetadata(doc) {
  if (doc.sliceString(0, 3) !== "---") return null;
  const match = /^---[ \t]*\n([\s\S]*?)(?:^---|^\.\.\.)[ \t]*(?=\n|$)/m
    .exec(doc.sliceString(0, Math.min(doc.length, 20000)));
  return match?.index === 0 ? match : null;
}

const linkCache = new WeakMap();

function referenceTargets(doc, tree, metadataEnd) {
  const cached = linkCache.get(doc);
  if (cached?.tree === tree) return cached;
  const targets = new Map();
  tree.iterate({
    enter(ref) {
      // Definitions can be nested in lists and quotes, never in inline syntax.
      if (ref.name !== "LinkReference") return ref.name === "Document" || ref.type.is("BlockContext");
      if (ref.from < metadataEnd) return false;
      const node = ref.node;
      const label = node.getChild("LinkLabel");
      const url = node.getChild("URL");
      if (!label || !url) return false;
      const key = linkKey(doc.sliceString(label.from + 1, label.to - 1));
      if (!targets.has(key)) targets.set(key, linkDestination(doc, url));
      return false;
    },
  });
  const snapshot = { tree, targets, key: JSON.stringify([...targets]) };
  linkCache.set(doc, snapshot);
  return snapshot;
}

function linkParts(doc, node, references) {
  if (node.name === "WikiLink") {
    const inner = doc.sliceString(node.from + 2, node.to - 2);
    const bar = inner.indexOf("|");
    return bar === -1
      ? { from: node.from + 2, to: node.to - 2, target: inner.trim() }
      : { from: node.from + 3 + bar, to: node.to - 2, target: inner.slice(0, bar).trim() };
  }
  if (node.name === "URL") return { from: node.from, to: node.to, target: source(doc, node) };
  if (!["Link", "Autolink", "Image"].includes(node.name)) return null;
  const destination = node.getChild("URL");
  if (node.name === "Autolink") {
    return destination && { from: destination.from, to: destination.to, target: linkDestination(doc, destination) };
  }
  const [start, close] = node.getChildren("LinkMark");
  if (!start || !close) return null;
  const from = start.to;
  const to = close.from;
  const label = node.getChild("LinkLabel");
  const key = label && label.to > label.from + 2
    ? doc.sliceString(label.from + 1, label.to - 1)
    : doc.sliceString(from, to);
  const target = destination ? linkDestination(doc, destination) : references.get(linkKey(key));
  return target && { from, to, target };
}

export function linkAtCaret(state) {
  const tree = syntaxTree(state);
  const { doc, selection } = state;
  const metadataEnd = leadingMetadata(doc)?.[0].length ?? 0;
  if (selection.main.head < metadataEnd) return;
  for (const side of [1, -1]) {
    let bare;
    for (let node = tree.resolveInner(selection.main.head, side); node; node = node.parent) {
      if (node.name === "Image" || node.name === "LinkReference") break;
      if (["Link", "Autolink", "WikiLink"].includes(node.name)) {
        return linkParts(doc, node, referenceTargets(doc, tree, metadataEnd).targets)?.target;
      }
      if (node.name === "URL") bare = source(doc, node);
      if (!node.parent && bare) return bare;
    }
  }
}

function mathText(doc, node) {
  const raw = source(doc, node);
  const width = raw.startsWith("$$") ? 2 : 1;
  return raw.slice(width, -width);
}

class InlineWidget extends WidgetType {
  constructor(kind, text, fallback = text) {
    super();
    this.kind = kind;
    this.text = text;
    this.fallback = fallback;
  }
  eq(other) {
    return this.kind === other.kind && this.text === other.text && this.fallback === other.fallback;
  }
  toDOM(view) {
    if (this.kind === "task") {
      const box = document.createElement("input");
      box.type = "checkbox";
      box.disabled = true;
      box.checked = !!this.text;
      return box;
    }
    const element = document.createElement("span");
    element.className = "md-" + this.kind;
    if (this.kind === "math" || this.kind === "display-math") {
      try {
        katex.render(this.text, element, {
          output: "mathml",
          displayMode: this.kind === "display-math",
          trust: false,
          maxExpand: 100,
          maxSize: 10,
        });
        return element;
      } catch {}
    }
    element.textContent = this.fallback;
    if (this.kind === "image" && this.text && !/^(?:[a-z]+:|\/)/i.test(this.text)) {
      const address = new URL("mdpress-image://project/image");
      address.search = "?path=" + encodeURIComponent(this.text);
      const image = document.createElement("img");
      image.alt = this.fallback;
      image.onload = () => {
        element.replaceChildren(image);
        view?.requestMeasure();
      };
      image.src = address.href;
    }
    return element;
  }
}

// The icon before the title of an alert, and the title when it has none of its own.
class AlertWidget extends WidgetType {
  constructor(kind, label, above) {
    super();
    this.kind = kind;
    this.label = label;
    this.above = above;
  }
  eq(other) {
    return this.kind === other.kind && this.label === other.label && this.above === other.above;
  }
  // A click on the title puts the caret on its line.
  ignoreEvent() {
    return false;
  }
  toDOM() {
    const element = document.createElement("span");
    element.className = "md-alert-title" + (this.above ? " md-alert-above" : "");
    element.append(alertIcon(this.kind), this.label);
    return element;
  }
}

function renderInline(doc, parent, from, to, element, references) {
  let cursor = from;
  const append = text => element.append(document.createTextNode(text));
  for (let child = parent.firstChild; child; child = child.nextSibling) {
    if (child.from < from || child.to > to) continue;
    append(doc.sliceString(cursor, child.from));
    cursor = child.to;
    const style = inlineStyles[child.name];
    const link = linkParts(doc, child, references);
    if (style) {
      const span = document.createElement(inlineTag(child.name));
      span.className = style;
      renderInline(doc, child, child.firstChild.to, child.lastChild.from, span, references);
      element.append(span);
    } else if (link && link.from < link.to) {
      const span = document.createElement("span");
      span.className = "md-link";
      span.dataset.linkTarget = link.target;
      renderInline(doc, child, link.from, link.to, span, references);
      element.append(span);
    } else if (child.name === "MarkdownMath") {
      element.append(new InlineWidget("math", mathText(doc, child), source(doc, child)).toDOM());
    } else {
      append(source(doc, child));
    }
  }
  append(doc.sliceString(cursor, to));
}

class BlockWidget extends WidgetType {
  constructor(kind, text, records, label, referenceKey = "") {
    super();
    this.kind = kind;
    this.text = text;
    this.records = records;
    this.label = label;
    this.referenceKey = referenceKey;
  }
  eq(other) {
    return this.kind === other.kind && this.text === other.text && this.label === other.label &&
      this.referenceKey === other.referenceKey;
  }
  toDOM(view) {
    const root = document.createElement("div");
    root.className = "md-block md-block-" + this.kind;
    if (this.kind === "table") {
      const table = document.createElement("table");
      root.append(table);
      const head = table.createTHead();
      const body = table.createTBody();
      for (const row of this.records) {
        const tr = (row.header ? head : body).insertRow();
        for (const { offset, align, append } of row.cells) {
          const cell = document.createElement(row.header ? "th" : "td");
          if (row.header) cell.scope = "col";
          cell.dataset.offset = String(offset);
          cell.style.textAlign = align;
          append(cell);
          tr.append(cell);
        }
      }
    } else if (this.kind === "formula") {
      root.append(new InlineWidget("display-math", this.records.formula, this.text).toDOM());
    } else if (this.kind === "rule") {
      root.append(document.createElement("hr"));
    } else {
      const pre = document.createElement("pre");
      if (this.label) {
        const caption = document.createElement("div");
        caption.className = "md-block-label";
        caption.textContent = this.label;
        root.append(caption);
      }
      for (const { offset, text } of this.records) {
        const line = document.createElement("span");
        line.dataset.offset = String(offset);
        line.textContent = text;
        pre.append(line);
      }
      root.append(pre);
    }
    root.addEventListener("click", event => {
      const link = event.target.closest?.("[data-link-target]");
      if (link && event.metaKey) {
        root.dispatchEvent(new CustomEvent("mdpress-link", { bubbles: true, detail: link.dataset.linkTarget }));
        return;
      }
      if (!document.getSelection()?.isCollapsed) return;
      const row = event.target.closest?.("[data-offset]");
      let offset = Number(row?.dataset.offset ?? 0);
      if (row?.childNodes.length === 1 && row.firstChild.nodeType === Node.TEXT_NODE) {
        const hit = document.caretRangeFromPoint?.(event.clientX, event.clientY);
        if (hit?.startContainer === row.firstChild) offset += hit.startOffset;
      }
      view.dispatch({ selection: { anchor: view.posAtDOM(root) + offset }, userEvent: "select.pointer" });
      view.focus();
    });
    return root;
  }
}

// Mermaid is loaded only when a page shows a diagram. The editor page loads
// the copy beside it; a page that hosts the editor elsewhere, such as the
// reader, provides __mdpressLoadMermaid to load it there.
let mermaidLoad;
function loadMermaid() {
  if (globalThis.mermaid) return Promise.resolve(globalThis.mermaid);
  mermaidLoad ??= (globalThis.__mdpressLoadMermaid?.() ?? new Promise(resolve => {
    const script = document.createElement("script");
    script.src = "mermaid.min.js";
    script.onload = script.onerror = resolve;
    document.head.append(script);
  })).then(() => globalThis.mermaid ?? null, () => null);
  return mermaidLoad;
}

const drawnDiagrams = new Map();
let drawing = Promise.resolve();
let diagramCount = 0;

function diagramTheme(view) {
  if (view.state.facet(passage)) return "default";
  return document.documentElement.dataset.theme === "dark" ? "dark" : "default";
}

function showDiagram(root, result, live) {
  // Apart from its code, a drawing stays clear: what is wrong shows with the code.
  const notes = root.matches(".mdpress-drawing") ? root.parentNode.querySelector(":scope > .cm-editor") ?? root : root;
  notes.querySelector(":scope > .md-mermaid-error")?.remove();
  if (result.svg) {
    root.innerHTML = result.svg;
    if (root.matches(".mdpress-drawing")) {
      // As in the built page, it states its size, and is as wide as that.
      const svg = root.firstElementChild;
      svg.setAttribute("width", svg.viewBox.baseVal.width);
      svg.style.maxWidth = "";
    }
  } else if (!live || !root.querySelector(":scope > svg")) {
    // A diagram that cannot be drawn shows its source, as the book does.
    const pre = document.createElement("pre");
    pre.textContent = root.dataset.code;
    root.replaceChildren(pre);
  }
  if (result.error) {
    const note = document.createElement("div");
    note.className = "md-mermaid-error";
    note.textContent = result.error;
    notes.append(note);
  }
}

// Diagrams are drawn one at a time, since Mermaid keeps state while it draws;
// a diagram whose source changed while it waited is skipped for the newer one.
function drawDiagram(root, code, view, live) {
  root.dataset.code = code;
  const theme = diagramTheme(view);
  const key = theme + "\n" + code;
  const finish = result => {
    if (root.dataset.code !== code) return;
    showDiagram(root, result, live);
    root.classList.remove("md-mermaid-pending");
    view.requestMeasure();
    // The note can take the room of the line being typed.
    if (result.error && view.hasFocus && !view.dom.contains(root)) {
      setTimeout(() => view.dispatch({ effects: EditorView.scrollIntoView(view.state.selection.main.head) }));
    }
  };
  const known = drawnDiagrams.get(key);
  if (known) return finish(known);
  root.classList.add("md-mermaid-pending");
  if (!root.firstChild) {
    const pre = document.createElement("pre");
    pre.textContent = code;
    root.append(pre);
  }
  drawing = drawing.then(async () => {
    if (root.dataset.code !== code || !root.isConnected) return;
    const mermaid = await loadMermaid();
    let result;
    if (!mermaid) {
      result = { error: "Mermaid is not available." };
    } else {
      const id = "mdpress-mermaid-" + (++diagramCount);
      try {
        mermaid.initialize({ startOnLoad: false, securityLevel: "strict", theme });
        result = { svg: (await mermaid.render(id, code)).svg };
      } catch (error) {
        result = { error: String(error?.message ?? error).split("\n").slice(0, 4).join("\n") };
      } finally {
        document.getElementById("d" + id)?.remove();
        document.getElementById(id)?.remove();
      }
    }
    if (drawnDiagrams.size > 64) drawnDiagrams.delete(drawnDiagrams.keys().next().value);
    drawnDiagrams.set(key, result);
    finish(result);
  });
}

// A Mermaid fence shows its diagram; while the caret is in the fence its
// source shows too, with the diagram drawn again below it as it changes.
class MermaidWidget extends WidgetType {
  constructor(code, live) {
    super();
    this.code = code;
    this.live = live;
  }
  eq(other) {
    return this.code === other.code && this.live === other.live;
  }
  toDOM(view) {
    const root = document.createElement("div");
    root.className = "md-block md-block-mermaid" + (this.live ? " md-mermaid-live" : "");
    root.setAttribute("aria-label", "Mermaid");
    if (!this.live) {
      // Mermaid can draw links; they stay inert here, and a click edits the source.
      root.addEventListener("click", event => {
        event.preventDefault();
        if (!document.getSelection()?.isCollapsed) return;
        const fence = view.state.doc.lineAt(view.posAtDOM(root));
        view.dispatch({ selection: { anchor: Math.min(fence.to + 1, view.state.doc.length) }, userEvent: "select.pointer" });
        view.focus();
      });
    }
    drawDiagram(root, this.code, view, this.live);
    return root;
  }
  updateDOM(dom, view) {
    if (dom.classList.contains("md-mermaid-live") !== this.live) return false;
    drawDiagram(dom, this.code, view, this.live);
    return true;
  }
  get estimatedHeight() {
    return 160;
  }
}

function mermaidCode(doc, node) {
  const info = node.getChild("CodeInfo");
  if (!info || source(doc, info).trim().toLowerCase() !== "mermaid") return null;
  return node.getChildren("CodeText").map(child => source(doc, child)).join("\n").trim();
}

// Draws the diagram of a passage in an element outside it. Code that Mermaid
// cannot read, or a fence broken for a moment, leaves the last drawing there.
export function drawPassage(root, view) {
  const code = passageDiagram(view.state);
  if (code) drawDiagram(root, code, view, true);
}
export function passageDiagram(state) {
  let code = null;
  ensureSyntaxTree(state, state.doc.length, 200)?.iterate({
    enter({ node }) { if (code === null && node.name === "FencedCode") code = mermaidCode(state.doc, node); },
  });
  return code;
}

// The page's own label, until the language changes.
function fenceLabel(doc, node, shows) {
  const language = fenceLanguage(doc.lineAt(node.from).text);
  return language === shows.language ? shows.label : language;
}

function codeWidget(doc, node) {
  const text = source(doc, node);
  const label = node.getChild("CodeInfo");
  const lines = [];
  for (const child of node.getChildren("CodeText")) {
    let offset = child.from - node.from;
    for (const line of source(doc, child).split("\n")) {
      lines.push({ offset, text: line });
      offset += line.length + 1;
    }
  }
  return new BlockWidget("code", text, lines, label ? source(doc, label) : "");
}

function tableWidget(doc, node, references, referenceKey) {
  const delimiter = node.getChild("TableDelimiter");
  const alignment = delimiter ? source(doc, delimiter).trim().replace(/^\||\|$/g, "").split("|").map(raw => {
    const rule = raw.trim();
    if (rule.endsWith(":")) return rule.startsWith(":") ? "center" : "right";
    return "left";
  }) : [];
  const rows = [];
  for (let row = node.firstChild; row; row = row.nextSibling) {
    if (row.name !== "TableHeader" && row.name !== "TableRow") continue;
    rows.push({
      header: row.name === "TableHeader",
      cells: row.getChildren("TableCell").map((cell, column) => ({
        offset: cell.from - node.from,
        align: alignment[column] ?? "left",
        append: element => renderInline(doc, cell, cell.from, cell.to, element, references),
      })),
    });
  }
  return new BlockWidget("table", source(doc, node), rows, "", referenceKey);
}

function selectionLines(state) {
  if (!state.field(interactionState).focused) return [];
  return state.selection.ranges.map(range => ({
    from: state.doc.lineAt(range.from).from,
    to: state.doc.lineAt(range.to).to,
  }));
}

// Inline syntax opens only where the caret is, so a click in a long paragraph
// shows the one mark being edited instead of every mark in the paragraph.
const caretSyntax = new Set([...Object.keys(inlineStyles), "Link", "URL", "Autolink", "WikiLink", "Image", "MarkdownMath"]);

// The link label is prose, but the Markdown after it can be dozens of
// characters (and wrap onto another row). A plain arrow at the label edge
// crosses that syntax to the next visible character, rather than walking the
// destination a character at a time. Clicking into a revealed destination
// still lets the author edit it normally; source mode keeps its usual keys.
function crossLinkTail(view, right) {
  const { state } = view;
  const { doc, selection } = state;
  const range = selection.main;
  if (!state.field(liveDecorations, false) || view.compositionStarted || selection.ranges.length !== 1 || !range.empty) return false;
  const { head } = range;
  const forward = right === (view.textDirectionAt(head) === Direction.LTR);
  const tree = syntaxTree(state);
  for (let node = tree.resolveInner(head, -1); node; node = node.parent) {
    if (!["Link", "Autolink", "WikiLink"].includes(node.name)) continue;
    if (!forward && head !== node.to) return false;
    const metadataEnd = leadingMetadata(doc)?.[0].length ?? 0;
    if (head < metadataEnd) return false;
    const link = linkParts(doc, node, referenceTargets(doc, tree, metadataEnd).targets);
    if (!link || link.from >= link.to || link.to >= node.to ||
        doc.lineAt(link.to).number !== doc.lineAt(node.to).number) return false;
    if (head !== (forward ? link.to : node.to)) return false;

    const edge = EditorSelection.cursor(forward ? node.to : link.to, forward ? 1 : -1);
    // A link at the end of the edited passage lands at its source boundary
    // first, so the existing next-passage key handling still runs there.
    const next = forward && edge.head === doc.lineAt(edge.head).to ? edge : view.moveByChar(edge, forward);
    const crossed = forward ? next.head >= edge.head : next.head >= link.from && next.head <= link.to;
    view.dispatch({
      selection: crossed ? next : edge,
      scrollIntoView: true,
      userEvent: "select",
    });
    return true;
  }
  return false;
}

export const linkBoundaryKeys = [
  { key: "ArrowRight", run: view => crossLinkTail(view, true) },
  { key: "ArrowLeft", run: view => crossLinkTail(view, false) },
];

// The inline syntax the caret touches; the decorations are rebuilt only when
// this or the caret's lines change, not on every caret step.
function caretMarks(state) {
  if (!state.field(interactionState).focused) return "";
  const tree = syntaxTree(state);
  const keys = [];
  for (const range of state.selection.ranges) {
    if (!range.empty) keys.push(range.from + "-" + range.to);
    for (const [position, side] of [[range.from, -1], [range.to, 1]]) {
      for (let node = tree.resolveInner(position, side); node; node = node.parent) {
        if (caretSyntax.has(node.name)) keys.push(node.from + ":" + node.to);
      }
    }
  }
  return keys.join(",");
}

function presentation(state, patch) {
  const { doc } = state;
  const lines = selectionLines(state);
  const isActive = (from, to) => state.facet(drawingKept) || lines.some(line => from <= line.to && to > line.from);
  const inPassage = state.facet(passage);
  // A passage opened on a list item, as opposed to a selection that happens
  // to run across a list, whose text must keep matching the page's.
  const listPassage = inPassage && /^[ \t]*(?:[-*+]|\d{1,9}[.)])[ \t]/.test(doc.line(1).text);
  // A mark that has just made a quote, a list or a heading of a paragraph stays
  // in sight until the page shows one. Hidden at once, it looks as if the key
  // had not been taken.
  const blocks = state.facet(pageBlocks);
  // Short marks such as ** open when the caret touches them, so a caret just
  // past the closing mark still shows which side of it the next letter lands.
  const atMark = (from, to) => lines.length > 0 && state.selection.ranges.some(range => range.from <= to && range.to >= from);
  // On the page, a mark that opens pushes the text aside. There it opens only
  // once the caret is beside the mark itself, by a click or by the keys, not
  // anywhere in the words. In a table cell, where a longer line can make the
  // whole row taller, a click never opens one.
  const besideMark = node => atMark(node.from, node.to) && (!inPassage ||
    !(inPassage === "cell" && state.field(clicked, false)) &&
    state.selection.ranges.some(range => range.from <= node.firstChild?.to || range.to >= node.lastChild?.from));
  // Links keep their long targets folded while the caret only follows them.
  const atCaret = (from, to) => lines.length > 0 && state.selection.ranges.some(range => range.from < to && range.to >= from);
  const softBreaks = state.field(originalBreaks, false) ?? [];
  const shows = state.field(pageShows, false);
  const drawn = (from, to) => shows?.drawn.find(piece => piece.from === from && piece.to === to);
  const decorations = [];
  const hide = (from, to) => {
    if (to > from) decorations.push(Decoration.replace({}).range(from, to));
  };
  const mark = (from, to, style, attrs, tagName) => {
    if (to > from) decorations.push(Decoration.mark({ class: style, attributes: attrs, tagName }).range(from, to));
  };
  const inline = (from, to, widget) => {
    decorations.push(Decoration.replace({ widget }).range(from, to));
  };
  const block = (from, to, widget) => {
    decorations.push(Decoration.replace({ block: true, widget }).range(from, to));
  };

  // The metadata is an editable block and is never interpreted as HTML.
  const metadata = leadingMetadata(doc);
  const metadataEnd = metadata?.[0].length ?? 0;
  if (metadataEnd && !patch && !isActive(0, metadataEnd)) {
    let offset = doc.line(1).to + 1;
    const records = metadata[1].trimEnd().split("\n").map(text => {
      const row = { offset, text };
      offset += text.length + 1;
      return row;
    });
    block(0, metadataEnd, new BlockWidget("metadata", metadata[0], records, "YAML"));
  }

  const tree = syntaxTree(state);
  const { targets: references, key: referenceKey } = referenceTargets(doc, tree, metadataEnd);
  const alerts = [];
  const alertLines = new Map();
  let language;
  // The marks of a line belong to the quotes around it, outermost first. Those
  // of an alert are hidden: its box shows what is in it.
  const alertMark = (from, to) => {
    const line = doc.lineAt(from);
    const before = doc.sliceString(line.from, from);
    const depth = before.split(">").length - 1;
    if (!alerts.some(alert => alert.depth === depth && from >= alert.from && from < alert.to)) return false;
    const end = to + (doc.sliceString(to, to + 1) === " " ? 1 : 0);
    if (!isActive(line.from, line.to)) hide(from, end);
    else mark(from, end, before.trim() ? "md-syntax" : "md-syntax md-alert-mark");
    return true;
  };
  tree.iterate({
    from: patch?.from, to: patch?.to,
    enter(ref) {
      const { from, to, name } = ref;
      if (name === "Document") return;
      if (from < metadataEnd) return false;

      const active = isActive(from, to);
      const node = ref.node;
      if (name === "Paragraph" && softBreaks.length) {
        for (const position of softBreaks) {
          if (position <= from || position >= to || doc.sliceString(position, position + 1) !== "\n" ||
              /(?: {2}|\\)$/.test(doc.lineAt(position).text)) continue;
          inline(position, position + 1, new InlineWidget("soft-break", joinsLines(doc.sliceString(from, to), position - from) ? "" : " "));
        }
      }
      if (shows?.code && (name === "FencedCode" || name === "CodeBlock")) {
        // The page's own code block, box and all: a fence shows only while the
        // caret is on it, and otherwise the language it names.
        for (let at = from; at <= to; at = doc.lineAt(at).to + 1) {
          decorations.push(Decoration.line({ class: "md-code-line" }).range(doc.lineAt(at).from));
        }
        if (name === "CodeBlock") return false;
        const [opening, closing] = node.getChildren("CodeMark").map(fence => doc.lineAt(fence.from));
        const onLine = line => lines.length > 0 && state.selection.ranges.some(({ anchor, head }) =>
          [anchor, head].some(at => at >= line.from && at <= line.to));
        if (opening && !onLine(opening)) inline(opening.from, opening.to, new FenceLabel(shows.labelled || !shows.label ? fenceLabel(doc, node, shows) : ""));
        if (closing && closing.from !== opening.from && !onLine(closing)) hide(closing.from, closing.to);
        return false;
      }
      if (name === "FencedCode" || name === "CodeBlock") {
        const diagram = name === "FencedCode" ? mermaidCode(doc, node) : null;
        const endsLine = doc.lineAt(to).to === to;
        if (!active && endsLine && doc.lineAt(from).from === from) {
          block(from, to, diagram === null ? codeWidget(doc, node) : new MermaidWidget(diagram, false));
        } else {
          const first = doc.lineAt(from).number;
          const last = doc.lineAt(to).number;
          for (let number = first; number <= last; number++) {
            decorations.push(Decoration.line({ class: "md-code-line" }).range(doc.line(number).from));
          }
          if (alerts.length) node.cursor().iterate(child => { if (child.name === "QuoteMark") alertMark(child.from, child.to); });
          if (diagram && endsLine && !state.facet(drawingKept)) {
            decorations.push(Decoration.widget({ widget: new MermaidWidget(diagram, true), block: true, side: 1 }).range(to));
          }
        }
        return false;
      }

      if ((name === "Table" || name === "HorizontalRule") && !active &&
          doc.lineAt(from).from === from && doc.lineAt(to).to === to) {
        block(from, to, name === "Table" ? tableWidget(doc, node, references, referenceKey)
          : new BlockWidget("rule", source(doc, node), null, ""));
        return false;
      }
      if (name === "MarkdownMath") {
        const formula = mathText(doc, node);
        if (source(doc, node).startsWith("$$") && doc.lineAt(from).from === from && doc.lineAt(to).to === to) {
          if (active) return false;
          block(from, to, new BlockWidget("formula", source(doc, node), { formula }, ""));
        } else if (!atMark(from, to) && doc.lineAt(from).number === doc.lineAt(to).number) {
          inline(from, to, drawn(from, to)?.widget ?? new InlineWidget("math", formula, source(doc, node)));
        } else if (inPassage) {
          mark(from, to, "md-open");
        }
        return false;
      }

      if (name === "Blockquote") {
        // On the page, the box is there already.
        const alert = inPassage ? null : alertOf(doc, node, active);
        if (!alert) return;
        alerts.push(alert);
        const kind = " alert-" + alert.kind.toLowerCase();
        const last = doc.lineAt(to).number;
        for (let number = doc.lineAt(from).number; number <= last; number++) {
          const line = doc.line(number);
          alertLines.set(line.from, "md-alert" + kind + (line.from <= from ? " md-alert-first" : "") + (number === last ? " md-alert-last" : ""));
        }
        const { marker, text } = alert;
        const open = isActive(alert.line.from, alert.line.to);
        const label = alert.titled || open && alert.below ? "" : alertLabel(language ??= textLanguage(doc), alert.kind);
        const widget = new AlertWidget(alert.kind, label, !alert.below && text.from < text.to);
        if (open || widget.above) {
          const at = widget.above ? alert.line.from : marker.from;
          decorations.push(Decoration.widget({ widget, side: -1 }).range(at));
          if (open) mark(marker.from, marker.to, "md-syntax");
          else hide(marker.from, marker.to);
        } else {
          inline(marker.from, marker.to, widget);
        }
        if (alert.titled) mark(text.from, text.to, "md-alert-title");
        return;
      }

      if (/^(?:ATXHeading[1-6]|SetextHeading[12])$/.test(name)) {
        const level = name.at(-1);
        decorations.push(Decoration.line({ class: "md-heading md-h" + level }).range(doc.lineAt(from).from));
        const marks = node.getChildren("HeaderMark");
        const line = doc.lineAt(from);
        const closing = marks.length > 1 ? marks.at(-1).from : line.to;
        const identifier = /[ \t]+\{#[^{}\s]+\}[ \t]*$/.exec(doc.sliceString(from, closing));
        const opening = /^[ \t]*#+[ \t]*/.exec(line.text)?.[0].length;
        if (!blocks.heading || isActive(from, to) && (!inPassage || !opening || atMark(line.from, line.from + opening - 1))) {
          // Open syntax reads as a quiet aside to the heading it marks.
          for (const header of marks) mark(header.from, header.to, "md-syntax");
          if (identifier) mark(closing - identifier[0].length, closing, "md-syntax");
        } else {
          if (identifier) hide(closing - identifier[0].length, closing);
          for (const header of marks) {
            const line = doc.lineAt(header.from);
            if (name.startsWith("Setext")) {
              if (header.to === line.to && header.from === line.from) {
                hide(line.from - 1, line.to);
              }
            } else if (header.from === from) {
              const space = /^[ \t]*/.exec(doc.sliceString(header.to, line.to))[0];
              hide(header.from, header.to + space.length);
            } else {
              hide(header.from, header.to);
            }
          }
        }
        return;
      }

      if (inlineStyles[name]) {
        mark(from, to, inlineStyles[name], undefined, inlineTag(name));
        const show = besideMark(node) ? (from, to) => mark(from, to, "md-syntax") : hide;
        if (node.firstChild) show(node.firstChild.from, node.firstChild.to);
        if (node.lastChild && node.lastChild !== node.firstChild) show(node.lastChild.from, node.lastChild.to);
        return;
      }

      if (name === "HTMLTag" && shows) {
        // A tag such as <kbd> shows as what it makes of its text.
        const tag = /^<([a-z]+)>$/i.exec(source(doc, node))?.[1].toLowerCase();
        if (!tag || !textTags.has(tag) || !shows.tags.has(tag)) return;
        let close = node.nextSibling;
        while (close && close.name !== "HTMLTag") close = close.nextSibling;
        if (!close || source(doc, close).toLowerCase() !== `</${tag}>` || drawn(from, close.to)) return;
        mark(to, close.from, "md-tag", undefined, tag);
        const show = !state.field(clicked, false) && (atMark(from, to) || atMark(close.from, close.to)) ? (from, to) => mark(from, to, "md-syntax") : hide;
        show(from, to);
        show(close.from, close.to);
        return;
      }

      if (name === "LinkReference" && shows && from === 0 && noteDefinition.test(doc.line(1).text)) return false;

      if (name === "LinkReference") {
        decorations.push(Decoration.line({ class: "md-reference-line" }).range(doc.lineAt(from).from));
        return false;
      }

      if (name === "Image") {
        const alt = linkParts(doc, node, references);
        if (alt && !inPassage && !atMark(from, to) && doc.lineAt(from).number === doc.lineAt(to).number) {
          inline(from, to, new InlineWidget("image", alt.target, doc.sliceString(alt.from, alt.to) || "Image"));
          return false;
        }
      }

      if (name === "Link" || name === "URL" || name === "Autolink" || name === "WikiLink") {
        if (name === "URL" && ["Link", "Autolink", "Image", "LinkReference"].includes(node.parent?.name)) return;
        const link = linkParts(doc, node, references);
        if (link && link.from < link.to) {
          mark(link.from, link.to, "md-link", { "data-link-target": link.target }, inPassage ? "a" : undefined);
          // A click on the letter before a link does not open the link.
          const before = inPassage && state.field(clicked, false) && state.selection.ranges.every(range => range.to <= from);
          if ((before || !atCaret(from, to)) && doc.lineAt(link.to).number === doc.lineAt(to).number) {
            hide(from, link.from);
            hide(link.to, to);
          } else {
            mark(from, link.from, "md-syntax");
            mark(link.to, to, "md-syntax md-target");
          }
        }
        return;
      }

      if (name === "ListMark" || name === "TaskMarker" || name === "QuoteMark") {
        if (name === "QuoteMark") {
          if (alertMark(from, to)) return;
          decorations.push(Decoration.line({ class: "md-quote" }).range(doc.lineAt(from).from));
        }
        if (inPassage) {
          if (!(name === "QuoteMark" ? blocks.quote : blocks.list)) mark(from, to, "md-syntax");
          else if (!atCaret(from, to)) {
            // The page draws the marker of the item the passage opened on.
            // Items added below it have only the editor to draw theirs.
            const space = /^[ \t]*/.exec(doc.sliceString(to, doc.lineAt(to).to))[0];
            // A nested item starts at its own marker, not at its indentation.
            const start = doc.lineAt(from).from;
            if (name === "TaskMarker") {
              inline(from, to, new InlineWidget("task", /x/i.test(source(doc, node)) ? "x" : ""));
            } else if (name === "ListMark" && listPassage && start === 0 && !doc.sliceString(0, from).trim()) {
              hide(0, to + space.length);
            } else if (name === "ListMark" && listPassage && doc.lineAt(from).from > 0) {
              const raw = source(doc, node);
              inline(from, to + space.length, new InlineWidget("marker", /^[-+*]$/.test(raw) ? "\u2022" : raw));
            } else {
              hide(from, to + space.length);
            }
          }
          return;
        }
        if (active) return;
        const raw = source(doc, node);
        const visible = name === "ListMark" ? (/^[-+*]$/.test(raw) ? "•" : raw)
          : name === "TaskMarker" ? (raw.toLowerCase() === "[x]" ? "☑" : "☐") : "│";
        inline(from, to, new InlineWidget("marker", visible));
      }
    },
  });
  for (const [at, style] of alertLines) decorations.push(Decoration.line({ class: style }).range(at));
  if (shows) {
    for (const { from, to, className, title, target } of shows.links) {
      mark(from, to, "md-link " + className, { ...(title && { title }), "data-link-target": target }, "a");
    }
    for (const { from, to, widget } of shows.drawn) {
      if (syntaxTree(state).resolveInner(from, 1).name === "MarkdownMath") continue;
      if (atMark(from, to) && !state.field(clicked, false)) mark(from, to, "md-syntax");
      else inline(from, to, widget);
    }
    for (const { to, widget } of shows.buttons) decorations.push(Decoration.widget({ widget, side: 1 }).range(to));
    const definition = shows.back && noteDefinition.exec(doc.line(1).text)?.[0].length;
    if (definition) {
      if (lines.length && state.selection.ranges.some(range => range.from < definition)) mark(0, definition, "md-syntax");
      else hide(0, definition);
    }
    const marks = alertMarksBelow.exec(doc.sliceString(0, Math.min(doc.length, 300)))?.[0].length;
    if (marks) {
      if (!blocks.alert || lines.length && state.selection.ranges.some(range => range.from < marks)) mark(0, marks, "md-syntax");
      else hide(0, marks);
    }
    if (shows.number) decorations.push(Decoration.widget({ widget: shows.number, side: -1 }).range(0));
    if (shows.back) decorations.push(Decoration.widget({ widget: shows.back, side: 1 }).range(doc.length));
  }
  if (!patch) return Decoration.set(decorations, true);
  return patch.decorations.update({
    filterFrom: patch.from, filterTo: patch.to, filter: () => false,
    add: decorations, sort: true,
  });
}

// Moving the caret only changes the blocks the selection leaves or enters.
// Also reuse the other blocks when typing within a single paragraph, but
// never across a change to Markdown structure or a reference definition.
function localPresentation(transaction, decorations) {
  const { startState: before, state: after } = transaction;
  if (after.facet(passage) || before.selection.ranges.length !== 1 || after.selection.ranges.length !== 1) return;
  const tree = syntaxTree(after);
  const old = before.selection.main, next = after.selection.main;
  let from, to;
  if (transaction.docChanged) {
    const prior = syntaxTree(before);
    if (prior.length !== before.doc.length || tree.length !== after.doc.length) return;
    const first = prior.topNode.childAfter(before.doc.lineAt(old.from).from);
    if (first?.name !== "Paragraph" || old.from < first.from || old.to > first.to) return;
    const last = tree.topNode.childAfter(first.from);
    if (last?.name !== "Paragraph" || last.from !== first.from || next.from < last.from || next.to > last.to ||
        last.to - first.to !== after.doc.length - before.doc.length) return;
    let local = true;
    transaction.changes.iterChangedRanges((start, end) => {
      if (start < first.from || end > first.to) local = false;
    });
    if (!local) return;
    from = last.from;
    to = last.to;
  } else {
    if (syntaxTree(before) !== tree) return;
    from = after.doc.lineAt(Math.min(old.from, next.from)).from;
    to = after.doc.lineAt(Math.max(old.to, next.to)).to;
    const first = tree.topNode.childAfter(from), last = tree.topNode.childBefore(to);
    if (first && first.from < from) from = first.from;
    if (last && last.to > to) to = last.to;
  }
  from = after.doc.lineAt(from).from;
  to = after.doc.lineAt(to).to;
  if (from < (leadingMetadata(after.doc)?.[0].length ?? 0) ||
      (transaction.docChanged && from < (leadingMetadata(before.doc)?.[0].length ?? 0))) return;
  return { from, to, decorations: decorations.map(transaction.changes) };
}

const liveDecorations = StateField.define({
  create: presentation,
  update(decorations, transaction) {
    const previous = transaction.startState.field(interactionState);
    const current = transaction.state.field(interactionState);
    if (current.dragging || current.composing) return decorations.map(transaction.changes);
    const visibleChange = previous !== current ||
      syntaxTree(transaction.startState) !== syntaxTree(transaction.state);
    const selectionChange = transaction.selection && current.focused && (transaction.state.facet(passage) ||
      caretMarks(transaction.startState) !== caretMarks(transaction.state) ||
      JSON.stringify(selectionLines(transaction.startState)) !== JSON.stringify(selectionLines(transaction.state)));
    if (!transaction.docChanged && !visibleChange && !selectionChange) return decorations;
    const patch = previous === current ? localPresentation(transaction, decorations) : null;
    return presentation(transaction.state, patch);
  },
  provide: field => EditorView.decorations.from(field),
});

const passageResized = StateEffect.define();
const gapBefore = Decoration.mark({ class: "md-gap-before" });
const gapAfter = Decoration.mark({ class: "md-gap-after" });
const pairAfter = Decoration.mark({ class: "md-pair" });
const pageLines = StateField.define({
  create: () => null,
  update: (ends, transaction) => transaction.docChanged || transaction.effects.some(effect => effect.is(passageResized)) ? null : ends,
  provide: field => EditorView.decorations.compute([field, liveDecorations], state => {
    const lines = state.field(field);
    if (!lines) return Decoration.none;
    // Open syntax takes room the page's lines do not have.
    let open = false;
    state.field(liveDecorations).between(0, state.doc.length, (_from, _to, { spec }) => {
      if (!/\bmd-(?:syntax|open)\b/.test(spec.class)) return;
      open = true;
      return false;
    });
    if (open) return Decoration.none;
    const decorations = lines.gaps.map(({ at, after, pair }) => (pair ? pairAfter : after ? gapAfter : gapBefore).range(at, at + 1));
    for (const { from, to, short, last } of lines.ends) {
      const widget = new LineEndWidget(short, last);
      decorations.push(from < to ? Decoration.replace({ widget }).range(from, to)
        : Decoration.widget({ widget, side: last ? 2 : -1 }).range(from));
    }
    for (let line = 1; line <= state.doc.lines; line++) decorations.push(Decoration.line({ class: "md-page-line" }).range(state.doc.line(line).from));
    return Decoration.set(decorations, true);
  }),
});

export const livePresentation = [liveDecorations, EditorView.editorAttributes.of({ class: "md-live" })];
// A marker the editor draws hangs in the margin, where the page draws its
// own. The scroller clips what leaves the editor, so a list passage reaches
// into that margin itself.
const passageMarkers = EditorView.baseTheme({
  // Between two words that each forbid breaks with word-break, Chrome and
  // Safari disagree on whether a line may end; with nowrap both allow it.
  "& .md-word": { whiteSpace: "nowrap" },
  // A space that ends a line hangs past it, as on the page, rather than start
  // the next one.
  "& .cm-lineWrapping": { whiteSpace: "pre-wrap" },
  // The page's line ends, as reading.css makes them. A line that the browser
  // rounds up to more than the column still stays one line.
  "& .md-page-line": { textAlignLast: "justify", textWrap: "nowrap" },
  "& .md-page-line, & .md-page-line :not(code)": { textAutospace: "no-autospace !important" },
  "& .md-gap-before": { marginInlineStart: ".125em" },
  "& .md-gap-after": { marginInlineEnd: ".125em" },
  "& .md-pair": { marginInlineStart: "-.5em" },
  "& .md-page-line > *": { textAlignLast: "auto" },
  // Justification would add space beside the editor's own empty images. Out of
  // the line, they still tell the editor where the caret goes.
  "& .md-page-line .cm-widgetBuffer": { position: "absolute" },
  "& .md-line-end::after": { content: '"\\A"', whiteSpace: "pre" },
  // The pages reset the editor's own margins, so these have to win.
  "&.md-list-passage": { marginLeft: "-2em !important" },
  "&.md-list-passage .cm-content": { paddingLeft: "2em !important" },
  "& .md-marker": {
    display: "inline-block",
    boxSizing: "border-box",
    width: "2em",
    marginLeft: "-2em",
    paddingRight: "0.45em",
    textAlign: "right",
    color: "inherit",
  },
});

// page has what the page shows beside the Markdown, from readPage, and blocks
// what it shows the Markdown as.
export const passagePresentation = (compactSoftBreaks, lines, breaks, page, kind, blocks) =>
  [blocks ? pageBlocks.of(blocks) : [], pageShows.init(() => page ?? null), pageColors, livePresentation, passage.of(kind ?? true), drawingKept.of(!!page?.drawing), clicked, pageWords.init(state => wordsOf(state, lines, breaks)),
    // Before the marks, so that a line that ends inside code does not cut its box.
    Prec.high(pageLines.init(state => pageLineEnds(state.doc.toString(), lines, compactSoftBreaks))), passageWidth, passageMarkers, compactSoftBreaks ? originalBreaks : []];
