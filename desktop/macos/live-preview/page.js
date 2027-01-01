import { alertMarks } from "./alerts.js";
import { StateField } from "@codemirror/state";
import { Decoration, EditorView, WidgetType } from "@codemirror/view";

// A book's page shows more than its Markdown spells out: links the build adds
// to figures and glossary terms, numbers of notes and headings, drawn formulas,
// highlighted code. A passage opened on the page keeps them, read from the block
// it replaces, until the author edits that very text.
const skipped = "button, script, style, template, .header-anchor, .footnote-backref";
const formula = ".katex-display, .katex";
const units = "code, kbd, samp, img, svg, math, video, audio, input, .math, .mermaid";
const builtLink = 'a:is(.glossary-term, .figure-ref)';
const builtText = 'a[class^="ref-"]';
const atom = "\uFFFC", note = "\u2060";

// What an atom of the page, and a note's number, are in the Markdown.
const atomSource = /(`+)(?!`)[\s\S]*?[^`]\1(?!`)|!\[[^\]\n]*\]\([^()\n]*\)|\$\$[^$]+\$\$|\$[^$\n]+\$|\[[ xX]\](?=[ \t])|\{\{ref:[^{}\s]+\}\}|<(kbd|samp|code)>[^<]*<\/\2>/y;
const noteSource = /\[\^[^\]\s]+\]|<sup>[^<]*<\/sup>/y;
const tagSource = /<\/?[a-z][^<>]*>/iy;
export const noteDefinition = /^\[\^[^\]\s]+\]:[ \t]*/;

// shownIn finds the characters of text, as the page shows it, in the Markdown.
// It stops where the page shows something else than the source says.
export function shownIn(markdown, text) {
  // The page draws the marker of an item, and does not show where a link goes.
  const own = /^(?:\[\^[^\]\s]+\]:[ \t]*|(?:[ \t]*(?:(?:[-*+]|\d{1,9}[.)])[ \t]+|>[ \t]*))*)/.exec(markdown)[0].length;
  const marker = alertMarks.exec(markdown)?.[0].length ?? own;
  const source = markdown.replace(/(!?\[[^\]]*\])(\([^()\n]*\))/g, (whole, label, target) => whole[0] === "!" ? whole : label + "\0".repeat(target.length));
  const places = new Map();
  let at = marker, last = marker;
  const matches = pattern => {
    pattern.lastIndex = at;
    return pattern.test(source) ? pattern.lastIndex : 0;
  };
  for (let i = 0; i < text.length; i++) {
    const character = text[i];
    if (/\s/.test(character)) continue;
    const pattern = character === atom ? atomSource : character === note ? noteSource : null;
    let end;
    while (!(end = pattern ? matches(pattern) : source[at] === character ? at + 1 : 0)) {
      const tag = matches(tagSource);
      if (!tag && (at >= source.length || !/[\s\0*_~[\]\\<>]/.test(source[at]))) {
        // The link back to a note's place comes after all of its text.
        return { places, whole: /^[\u21A9\uFE0E\s]+$/.test(text.slice(i)) && !source.slice(last).trim(), source };
      }
      at = tag || at + 1;
    }
    places.set(i, { from: at, to: end, after: last });
    last = at = end;
  }
  return { places, whole: true, source };
}

class PageWidget extends WidgetType {
  constructor(element) {
    super();
    this.element = element;
  }
  eq(other) { return this.element === other.element; }
  toDOM() {
    const copy = this.element.cloneNode(true);
    copy.removeAttribute("id");
    // Only Command-click follows a link in an open passage.
    for (const link of [copy, ...copy.querySelectorAll("a")]) {
      if (!link.matches("a[href]")) continue;
      link.dataset.linkTarget = link.getAttribute("href");
      link.removeAttribute("href");
      link.removeAttribute("id");
    }
    return copy;
  }
  ignoreEvent() { return false; }
}

// linesIn finds where the lines of a table's cell end on the page, as
// mdpress.phraseLines does for a paragraph. It gives up on what it cannot follow.
export function linesIn(cell) {
  const range = document.createRange(), parts = [[]];
  let text = "", last = null, lost = false;
  const place = (box, code, offset) => {
    if (!box) return;
    if (last && box.left < last.box.left && box.top > last.box.top + last.box.height / 2) {
      parts.at(-1).push({ next: text.length, inside: code && last.code === code ? [last.offset + 1, offset] : null });
    }
    last = { box, code, offset };
  };
  const letters = (node, code) => {
    for (let i = 0; i < node.length; i++) {
      if (/\S/.test(node.data[i])) {
        range.setStart(node, i);
        range.setEnd(node, i + 1);
        place(range.getClientRects()[0], code, i);
      }
      if (!code) text += node.data[i];
    }
  };
  (function walk(parent) {
    for (const node of parent.childNodes) {
      if (node.nodeType === Node.TEXT_NODE) letters(node);
      else if (node.nodeType !== Node.ELEMENT_NODE || node.matches(skipped)) continue;
      else if (node.localName === "br") {
        parts.at(-1).push({ next: null });
        parts.push([]);
        last = null;
        text += "\n";
      } else if (node.localName === "code" && node.childNodes.length === 1 && node.firstChild.nodeType === Node.TEXT_NODE) {
        letters(node.firstChild, node);
        text += atom;
      } else if (node.localName === "sup" || node.matches(units)) {
        const boxes = node.getClientRects();
        if (boxes.length > 1) lost = true;
        place(boxes[0]);
        text += node.localName === "sup" ? note : atom;
      } else walk(node);
    }
  })(cell);
  parts.at(-1).push({ next: null });
  return lost || parts.every(part => part.length === 1) ? null : { text, parts, plain: true, starts: [] };
}

// The words of a code block's highlighting, and the lines they are on.
function codeColors(markdown, code) {
  const rows = [];
  let from = 0;
  for (const text of markdown.split("\n")) {
    rows.push({ from, text });
    from += text.length + 1;
  }
  const fence = /^[ \t]*(?:`{3,}|~{3,})/;
  if (fence.test(rows[0].text)) rows.shift();
  if (rows.length && fence.test(rows.at(-1).text)) rows.pop();
  const shown = code.textContent.replace(/\n$/, "").split("\n");
  // A draft can differ from the page. The lines before and after its changes
  // are the same, but for the indentation of a code block in a list.
  const starts = Array(shown.length).fill(-1);
  const place = (i, row) => {
    if (!row?.text.endsWith(shown[i])) return false;
    starts[i] = row.from + row.text.length - shown[i].length;
    return true;
  };
  let same = 0;
  while (same < shown.length && place(same, rows[same])) same++;
  for (let i = shown.length - 1, end = rows.length - 1; i >= same && end >= same && place(i, rows[end]); i--) end--;
  const colors = [];
  const walker = document.createTreeWalker(code, NodeFilter.SHOW_TEXT);
  let row = 0, column = 0;
  while (walker.nextNode()) {
    const style = walker.currentNode.parentElement === code ? "" : walker.currentNode.parentElement.className;
    walker.currentNode.data.split("\n").forEach((text, i) => {
      if (i) {
        row++;
        column = 0;
      }
      if (text && style && starts[row] >= 0) {
        colors.push(Decoration.mark({ class: style }).range(starts[row] + column, starts[row] + column + text.length));
      }
      column += text.length;
    });
  }
  return colors;
}

// The box a code block is read in, for its source to open in.
function frameCode(host, block, pre) {
  const style = getComputedStyle(pre);
  const unfold = block.querySelector(".mdpress-unfold");
  host.classList.add("mdpress-inline-code", ...(pre.matches(".chroma") ? ["chroma"] : []));
  host.style.setProperty("--mdpress-text-font", getComputedStyle(block).fontFamily);
  host.style.setProperty("--code-head", style.paddingTop);
  host.style.setProperty("--code-foot", style.paddingBottom);
  host.style.setProperty("--code-above", style.marginTop);
  // The button that folds long code goes while the source is open.
  host.style.setProperty("--code-below", unfold
    ? unfold.getBoundingClientRect().bottom - pre.getBoundingClientRect().bottom + parseFloat(getComputedStyle(unfold).marginBottom) + "px"
    : style.marginBottom);
}

// A fence takes the room the box has above or below its code.
export function markFences(host, text) {
  const lines = text.split("\n");
  const open = /^[ \t]*(`{3,}|~{3,})/.exec(lines[0])?.[1];
  const last = /^[ \t]*(`{3,}|~{3,})[ \t]*$/.exec(lines.at(-1))?.[1];
  host.classList.toggle("mdpress-fence-open", !!open);
  host.classList.toggle("mdpress-fence-closed", !!open && lines.length > 1 && !!last && last[0] === open[0] && last.length >= open.length);
}

export const fenceLanguage = line => /^[ \t]*(?:`{3,}|~{3,})[ \t]*([^\s{,:]*)/.exec(line)?.[1].toLowerCase() ?? "";

// The drawing of a diagram stays on the page while its code is open, as it was
// until the code changes. In two facing pages it keeps its place and its size,
// and the code opens beside it (pages.js).
function keepDrawing(host, diagram) {
  const drawing = diagram.cloneNode(false), svg = diagram.querySelector("svg");
  drawing.classList.remove("mdpress-folded", "mdpress-drawing");
  drawing.classList.add("mdpress-drawing");
  if (svg) drawing.append(svg.cloneNode(true));
  host.classList.add("mdpress-diagram-edit");
  host.style.setProperty("--drawing-tall", diagram.getBoundingClientRect().height.toFixed(2) + "px");
  // A press on it leaves the caret in the code.
  drawing.addEventListener("mousedown", event => event.preventDefault());
  drawing.addEventListener("click", event => { if (event.target.closest("a")) event.preventDefault(); });
  return drawing;
}

// readPage finds in the Markdown what the page shows of its own in block:
// links, elements drawn in place of their source, and a code block's colors.
// host takes the block's place, so it also gets the measures of its box.
export function readPage(block, markdown, host) {
  const page = { links: [], drawn: [], buttons: [], tags: new Set() };
  const diagram = fenceLanguage(markdown) === "mermaid" && block.querySelector(".mermaid-diagram, .mermaid");
  if (diagram) {
    page.drawing = keepDrawing(host, diagram);
    return page;
  }
  const code = block.querySelector("pre > code");
  const font = block.querySelector("code");
  if (font) host.style.setProperty("--mdpress-code-font", getComputedStyle(font).fontFamily);
  if (code && !block.matches("table") && !block.querySelector("table, .mermaid, .mermaid-diagram")) {
    page.code = true;
    frameCode(host, block, code.parentElement);
    // A book's own style can leave the label out.
    const labelled = code.closest(".code-wrapper[data-lang]");
    page.labelled = !!labelled && getComputedStyle(labelled, "::before").display !== "none";
    page.label = labelled?.dataset.lang ?? "";
    page.language = fenceLanguage(markdown.split("\n", 1)[0]);
    page.colors = codeColors(markdown, code);
    return page;
  }
  let text = "";
  const links = [], drawn = [], buttons = [];
  const walk = node => {
    if (node.nodeType === Node.TEXT_NODE) text += node.data;
    // Without a mouse to hover, a link has a button for its preview, which
    // takes room in the line.
    else if (node.matches?.(".reader-preview-toggle") && getComputedStyle(node).position !== "absolute") {
      buttons.push({ at: text.trimEnd().length - 1, element: node });
    }
    if (node.nodeType !== Node.ELEMENT_NODE || node.matches(skipped)) return;
    if (node.matches(".heading-number")) {
      page.number = node;
      return;
    }
    page.tags.add(node.localName);
    // A picture in a table cell stays a picture beside the text being edited.
    const own = node.matches(formula) || node.matches(builtText) || (node.localName === "img" && block.matches("th, td"));
    if (own || node.localName === "sup" || node.matches(units)) {
      if (own || node.querySelector(":scope > .footnote-ref")) drawn.push({ at: text.length, element: node });
      text += node.localName === "sup" ? note : atom;
      return;
    }
    const from = text.length;
    node.childNodes.forEach(walk);
    if (node.matches(builtLink)) links.push({ from, to: from + text.slice(from).trimEnd().length - 1, element: node });
  };
  block.childNodes.forEach(walk);
  const { places } = shownIn(markdown, text);
  for (const { from, to, element } of links) {
    const start = places.get(from), end = places.get(to);
    if (!start || !end) continue;
    const { className, title } = element;
    page.links.push({ from: start.from, to: end.to, className, title, target: element.getAttribute("href") ?? "" });
  }
  for (const { at, element } of drawn) {
    const place = places.get(at);
    if (place) page.drawn.push({ from: place.from, to: place.to, widget: new PageWidget(element) });
  }
  for (const { at, element } of buttons) {
    const place = places.get(at);
    if (!place) continue;
    const tail = /^[*_~]*\]\([^()\n]*\)/.exec(markdown.slice(place.to))?.[0].length ?? 0;
    const copy = element.cloneNode(true);
    for (const { name } of [...copy.attributes]) if (!["class", "type"].includes(name)) copy.removeAttribute(name);
    copy.tabIndex = -1;
    copy.setAttribute("aria-hidden", "true");
    page.buttons.push({ from: place.from, to: place.to + tail, widget: new PageWidget(copy) });
  }
  const back = [...block.querySelectorAll(".footnote-backref")];
  if (back.length) {
    const links = document.createElement("span");
    for (const link of back) links.append("\u00a0", link.cloneNode(true));
    page.back = new PageWidget(links);
  }
  if (page.number) page.number = new PageWidget(page.number);
  return page;
}

// What the page shows stays with its text as other text changes around it.
export const pageShows = StateField.define({
  create: () => null,
  update(page, transaction) {
    if (!page || !transaction.docChanged) return page;
    const keep = pieces => pieces.flatMap(piece => {
      let changed = false;
      transaction.changes.iterChangedRanges((from, to) => { changed ||= from < piece.to && to > piece.from; });
      return changed ? [] : [{ ...piece, from: transaction.changes.mapPos(piece.from, 1), to: transaction.changes.mapPos(piece.to, -1) }];
    });
    return { ...page, links: keep(page.links), drawn: keep(page.drawn), buttons: keep(page.buttons) };
  },
});

export const pageColors = StateField.define({
  create: state => Decoration.set(state.field(pageShows)?.colors ?? [], true),
  update: (colors, transaction) => colors.map(transaction.changes),
  provide: field => EditorView.decorations.from(field),
});

// The language of a code block stands where its opening fence is.
export class FenceLabel extends WidgetType {
  constructor(text) {
    super();
    this.text = text;
  }
  eq(other) { return this.text === other.text; }
  toDOM() {
    const label = document.createElement("span");
    label.className = "md-block-label";
    label.textContent = this.text;
    return label;
  }
  ignoreEvent() { return false; }
}
