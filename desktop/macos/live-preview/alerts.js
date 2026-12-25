// GitHub-style alerts ("> [!TIP]") as internal/markdown/alerts.go shows them.
// Their icons and titles are Go's, in alerts.json, which a Go test compares.
import { icons, labels } from "./alerts.json";

const marker = new RegExp(`^\\[!(${Object.keys(icons).join("|")})\\](?![(\\[])[ \\t]*`, "i");

// In a passage of the page, the marks before the text of an alert that stands
// on its marker's line, and those once Return has moved the text below it.
const quote = "(?:[ \\t]*>)+[ \\t]*";
const marked = `^${quote}\\[!(?:${Object.keys(icons).join("|")})\\](?![(\\[])[ \\t]*`;
export const alertMarks = new RegExp(marked, "i");
export const alertMarksBelow = new RegExp(`${marked}(?:\\n${quote})?`, "i");

const unquoted = text => text.replace(/^[ \t>]+/gm, "").trim();

// alertOf reads the alert that a Blockquote node is, or returns null. The rest
// of the marker's line is its title when something stands below it. While the
// alert is being written an empty line below is enough, so that the first
// letter of the text does not turn the line above into a title.
export function alertOf(doc, node, writing) {
  let first = node.firstChild;
  while (first?.name === "QuoteMark") first = first.nextSibling;
  if (first?.name !== "Paragraph") return null;
  const line = doc.lineAt(first.from);
  const match = marker.exec(doc.sliceString(first.from, line.to));
  if (!match) return null;
  const text = first.from + match[0].length;
  const below = line.to < node.to && (writing || unquoted(doc.sliceString(line.to, node.to)) !== "");
  let depth = 0;
  for (let parent = node.parent; parent; parent = parent.parent) if (parent.name === "Blockquote") depth++;
  return {
    from: node.from, to: node.to, depth, line, below,
    kind: match[1].toUpperCase(),
    marker: { from: first.from, to: text },
    text: { from: text, to: line.to },
    titled: below && text < line.to,
  };
}

// The language of a file on its own, by the rule of DetectContentLanguage in
// internal/config/discover.go. Its beginning is enough to tell.
export function textLanguage(doc) {
  const text = doc.sliceString(0, Math.min(doc.length, 20000));
  const count = pattern => text.match(pattern)?.length ?? 0;
  const kana = count(/[\p{Script=Hiragana}\p{Script=Katakana}]/gu);
  const hangul = count(/\p{Script=Hangul}/gu);
  const cjk = kana + hangul + count(/\p{Script=Han}/gu);
  if (cjk <= count(/\p{L}/gu) * 0.2) return "en";
  return hangul * 2 > cjk ? "ko" : kana > cjk * 0.2 ? "ja" : "zh";
}

export const alertLabel = (language, kind) => labels[language][kind];

export function alertIcon(kind) {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  for (const [name, value] of Object.entries({
    class: "md-alert-icon", viewBox: "0 0 16 16", "aria-hidden": "true", fill: "none", stroke: "currentColor",
    "stroke-width": "1.4", "stroke-linecap": "round", "stroke-linejoin": "round",
  })) svg.setAttribute(name, value);
  const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
  path.setAttribute("d", icons[kind]);
  svg.append(path);
  return svg;
}
