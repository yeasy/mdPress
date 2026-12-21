// Use CodeMirror's UTF-16 offsets. Only read the selection and neighbouring
// markers, even when the document is a whole book.
export function formatMarkdown(kind, doc, from, to, chinese, replace) {
  const selected = doc.sliceString(from, to);
  if (/^(?:h[1-6]|list|ordered|quote)$/.test(kind)) {
    const start = doc.lineAt(from).from;
    const end = doc.lineAt(selected.endsWith("\n") ? to - 1 : to).to;
    const lines = doc.sliceString(start, end).split("\n");
    const heading = kind.startsWith("h");
    const prefix = i => heading ? "#".repeat(Number(kind[1])) + " " :
      kind === "quote" ? "> " : kind === "ordered" ? (i + 1) + ". " : "- ";
    const marker = heading ? /^#{1,6} / : kind === "quote" ? /^> / : /^(?:[-+*]|\d+[.)]) /;
    let number = 0;
    const prefixes = lines.map(line => !line && lines.length > 1 ? "" : prefix(number++));
    const remove = lines.every((line, i) => line.startsWith(prefixes[i]));
    const updated = lines.map((line, i) => (remove ? "" : prefixes[i]) + line.replace(marker, "")).join("\n");
    const caret = Math.max(0, from - start + updated.length - (end - start));
    return from === to ? replace(start, end, updated, caret, 0) : replace(start, end, updated, 0, updated.length);
  }

  // Leave spaces and paragraph breaks outside the marks. Emphasis wrapped
  // around a trailing space would show the asterisks instead of bold text.
  const text = selected.trim();
  if (text) {
    from += selected.length - selected.trimStart().length;
    to = from + text.length;
  } else if (selected) {
    return false;
  }
  const label = text || (chinese ? "文字" : "text");
  if (kind === "link") {
    if (/^https?:\/\/\S+$/i.test(text)) {
      const title = chinese ? "链接" : "link";
      return replace(from, to, "[" + title + "](" + text + ")", 1, title.length);
    }
    return replace(from, to, "[" + label + "](https://)", label.length + 3, 8);
  }
  const mark = { bold: "**", italic: "*", code: "`", strike: "~~" }[kind];
  if (typeof mark !== "string") return false;
  const n = mark.length;
  const wrapped = length => from >= length && to + length <= doc.length &&
    doc.sliceString(from - length, from) === mark[0].repeat(length) &&
    doc.sliceString(to, to + length) === mark[0].repeat(length);
  // Applying italic to **bold** adds a third star, not the reverse.
  if (text && wrapped(n) && !(kind === "italic" && wrapped(2) && !wrapped(3))) {
    return replace(from - n, to + n, text, 0, text.length);
  }
  const boldOnly = kind === "italic" && text.startsWith("**") && text.endsWith("**") && !text.startsWith("***");
  if (!boldOnly && text.length > n * 2 && text.startsWith(mark) && text.endsWith(mark)) {
    return replace(from, to, text.slice(n, -n), 0, text.length - n * 2);
  }
  return replace(from, to, mark + label + mark, n, label.length);
}
