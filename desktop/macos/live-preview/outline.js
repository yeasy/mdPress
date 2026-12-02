import { EditorView } from "@codemirror/view";
import { leadingMetadata } from "./presentation.js";

const headingName = /^(?:ATXHeading|SetextHeading)([1-6])$/;

export function documentHeadings(doc, tree) {
  const headings = [];
  let partial = false;
  const metadataEnd = leadingMetadata(doc)?.[0].length ?? 0;
  // Only document-level headings describe the document itself. Examples in quotes or lists are separate content.
  for (let node = tree.topNode.firstChild; node; node = node.nextSibling) {
    const level = headingName.exec(node.name)?.[1];
    if (!level || node.from < metadataEnd) continue;
    const marks = node.getChildren("HeaderMark");
    const setext = node.name.startsWith("Setext");
    const from = setext ? node.from : marks[0]?.to ?? node.from;
    const to = setext || marks.length > 1 ? marks.at(-1)?.from ?? node.to : node.to;
    const title = inlineText(doc, node, from, to).replace(/[ \t]+\{#[^{}\s]+\}[ \t]*$/, "")
      .replace(/\s+/g, " ").trim();
    if (!title) continue;
    if (headings.length === 5000) { partial = true; break; }
    headings.push({ offset: doc.lineAt(node.from).from, level: Number(level),
                    title: Array.from(title).slice(0, 160).join("") });
  }
  return { headings, partial };
}

function inlineText(doc, node, from, to) {
  let cursor = from;
  let text = "";
  for (let child = node.firstChild; child; child = child.nextSibling) {
    if (child.from < from || child.to > to) continue;
    text += doc.sliceString(cursor, child.from);
    cursor = child.to;
    const raw = () => doc.sliceString(child.from, child.to);
    switch (child.name) {
      case "Emphasis": case "StrongEmphasis": case "Strikethrough": case "InlineCode":
        text += child.firstChild && child.lastChild
          ? inlineText(doc, child, child.firstChild.to, child.lastChild.from) : raw();
        break;
      case "Link": case "Image": {
        const [start, end] = child.getChildren("LinkMark");
        text += start && end ? inlineText(doc, child, start.to, end.from) : raw();
        break;
      }
      case "WikiLink": {
        const value = raw().slice(2, -2);
        text += value.slice(value.indexOf("|") + 1);
        break;
      }
      case "Escape": text += raw().slice(1); break;
      default: text += raw();
    }
  }
  return text + doc.sliceString(cursor, to);
}

export function headingAt(headings, offset) {
  let low = 0, high = headings.length;
  while (low < high) {
    const middle = (low + high) >>> 1;
    if (headings[middle].offset <= offset) low = middle + 1;
    else high = middle;
  }
  return low > 0 ? headings[low - 1].offset : null;
}

export function visibleHeading(view, headings) {
  const scroller = view.scrollDOM;
  const bottom = scroller.scrollHeight - scroller.clientHeight;
  const position = bottom > 1 && scroller.scrollTop >= bottom - 1
    ? view.state.doc.length
    : view.lineBlockAtHeight(scroller.getBoundingClientRect().top - view.documentTop + 26).from;
  return headingAt(headings, position)
    ?? (headings[0]?.offset <= view.viewport.to ? headings[0].offset : null);
}

export function scrollToHeading(view, offset) {
  view.dispatch({ effects: EditorView.scrollIntoView(offset, { y: "start", yMargin: 16 }) });
}
