// The Markdown of a table, taken apart so that putting it together again
// changes only what was edited: spaces, escapes and borders stay as written.

const code = /(`+)(?!`)[\s\S]*?[^`]\1(?!`)|(`+)/g;
const lineBreak = /<br[ \t]*\/?>/gi;
const wide = /[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Hangul}\u3000-\u303f\uff01-\uff60\uffe0-\uffe6]/gu;

const widthOf = text => text.length + (text.match(wide)?.length ?? 0);

function splitRow(line, first) {
  const start = (first && /^[ \t>]*(?:(?:[-*+]|\d{1,9}[.)])[ \t]+)+/.exec(line) || /^[ \t>]*/.exec(line))[0].length;
  const end = line.trimEnd().length;
  const borders = [];
  for (let at = start; at < end; at++) {
    if (line[at] === "\\") at++;
    else if (line[at] === "|") borders.push(at);
  }
  const open = borders[0] === start;
  const close = borders.length > (open ? 1 : 0) && borders.at(-1) === end - 1;
  const cells = [];
  let from = open ? start + 1 : start;
  for (const at of borders.slice(open ? 1 : 0, close ? -1 : undefined)) {
    cells.push(line.slice(from, at));
    from = at + 1;
  }
  const to = close ? end - 1 : Math.max(from, end);
  cells.push(line.slice(from, to));
  return { head: line.slice(0, open ? start + 1 : start), cells, tail: line.slice(to) };
}

const joinRow = ({ head, cells, tail }) => head + cells.join("|") + tail;

// parseTable gives the lines of a table, its header first and then the
// alignment of its columns, or null for anything else.
export function parseTable(markdown) {
  const source = markdown.split("\n");
  if (source.length < 2) return null;
  // Only a table within a list can start with the marker of its item.
  const lines = source.map((line, i) => splitRow(line, i === 0 && /^[ \t]/.test(source[1])));
  const [header, rule] = lines;
  if (!source[1].includes("|") && !source[0].includes("|")) return null;
  if (header.cells.length !== rule.cells.length || !rule.cells.every(cell => /^[ \t]*:?-+:?[ \t]*$/.test(cell)) ||
      source.some(line => !line.replace(/^[ \t>]*/, "").trim())) return null;
  return { lines, columns: rule.cells.length };
}

export const writeTable = ({ lines }) => lines.map(joinRow).join("\n");
export const lineOf = row => row ? row + 1 : 0;
export const rowCount = table => table.lines.length - 1;
export const cellSource = (table, row, column) => table.lines[lineOf(row)]?.cells[column]?.trim() ?? "";

export function alignment(table, column) {
  const rule = table.lines[1].cells[column].trim();
  return rule.endsWith(":") ? rule.startsWith(":") ? "center" : "right" : rule.startsWith(":") ? "left" : "";
}

// A cell is one line of Markdown: a border in its text is escaped, and its
// lines are parted by <br>. The author sees neither.
export function readCell(source) {
  let text = "", from = 0;
  for (const { index, 0: part } of source.matchAll(code)) {
    text += source.slice(from, index).replace(lineBreak, "\n") + part;
    from = index + part.length;
  }
  return (text + source.slice(from).replace(lineBreak, "\n")).replace(/\\\|/g, "|");
}

export const breakOf = markdown => /<br[ \t]*\/?>/i.exec(markdown)?.[0] ?? "<br>";
export const writeCell = (text, lineEnd = "<br>") => text.replace(/\\?\|/g, "\\|").replace(/\r\n?|\n/g, lineEnd).replace(/\t/g, " ");

// The width of a column whose cells all line up in the source, or 0.
export function columnWidth(table, column) {
  const widths = new Set(table.lines.map(({ cells }) => widthOf(cells[column] ?? "")));
  return table.lines.length > 2 && widths.size === 1 ? [...widths][0] : 0;
}

// What stands around a cell's text. It is kept as the text changes, but for
// the spaces that line the columns up, which give way to longer text.
export function cellFrame(table, row, column) {
  const { cells } = table.lines[lineOf(row)];
  const cell = cells[column] ?? (/^\S/.test(cells[0]) ? "" : "  ");
  const blank = !cell.trim();
  return {
    lead: blank ? cell && " " : /^\s*/.exec(cell)[0],
    trail: blank ? cell && " " : /\s*$/.exec(cell)[0],
    width: columnWidth(table, column),
  };
}

// Every line gets its borders: an empty cell at the end of one without them,
// or text that opens a list or heading, would end the table.
function border(line) {
  if (!line.head.endsWith("|")) {
    line.head += "|";
    line.cells[0] = " " + line.cells[0].trimStart();
  }
  if (!line.tail.startsWith("|")) {
    line.tail = "|";
    line.cells[line.cells.length - 1] = line.cells.at(-1).trimEnd() + " ";
  }
  return line;
}

function fill(line, columns) {
  border(line);
  while (line.cells.length < columns) line.cells.push("  ");
}

export function setCell(table, row, column, source, frame = cellFrame(table, row, column)) {
  const line = table.lines[lineOf(row)];
  fill(line, column + 1);
  const { lead, trail, width } = frame;
  const spaces = width ? Math.max(1, width - lead.length - widthOf(source)) : trail.length || (source.endsWith("\\") ? 1 : 0);
  line.cells[column] = lead + source + " ".repeat(spaces);
}

export function insertRow(table, row) {
  const rule = table.lines[1];
  table.lines.splice(lineOf(row), 0, {
    head: rule.head.replace(/\|$/, "") + "|",
    cells: rule.cells.map((_, column) => " ".repeat(columnWidth(table, column) || 2)),
    tail: "|",
  });
}

export const removeRow = (table, row) => { table.lines.splice(lineOf(row), 1); };

export function moveRow(table, from, to) {
  table.lines.splice(lineOf(to), 0, ...table.lines.splice(lineOf(from), 1));
}

export function insertColumn(table, column) {
  const spaced = /^\s/.test(table.lines[1].cells[0]);
  table.lines.forEach((line, i) => {
    fill(line, table.columns);
    line.cells.splice(column, 0, i !== 1 ? " ".repeat(5) : spaced ? " --- " : "-----");
  });
  table.columns++;
}

export function removeColumn(table, column) {
  for (const line of table.lines) {
    fill(line, table.columns);
    line.cells.splice(column, 1);
  }
  table.columns--;
}

export function moveColumn(table, from, to) {
  for (const line of table.lines) {
    fill(line, table.columns);
    line.cells.splice(to, 0, ...line.cells.splice(from, 1));
  }
}

export function alignColumn(table, column, align) {
  const cell = table.lines[1].cells[column];
  const [, lead, rule, trail] = /^(\s*)(\S*)(\s*)$/.exec(cell);
  const width = Math.max(3, rule.length);
  const left = align === "left" || align === "center", right = align === "right" || align === "center";
  table.lines[1].cells[column] = lead + (left ? ":" : "") + "-".repeat(width - left - right) + (right ? ":" : "") + trail;
}

// Where the text of a cell starts in the table's Markdown, and the cell an
// offset is in.
export function cellStart(table, row, column) {
  let at = 0;
  const line = lineOf(row);
  for (let i = 0; i < line; i++) at += joinRow(table.lines[i]).length + 1;
  const { head, cells } = table.lines[line];
  at += head.length;
  for (let i = 0; i < column; i++) at += (cells[i] ?? "").length + 1;
  return at + cellFrame(table, row, column).lead.length;
}

export function cellAt(table, offset) {
  let at = 0, line = 0;
  for (; line < table.lines.length - 1; line++) {
    const length = joinRow(table.lines[line]).length + 1;
    if (offset < at + length) break;
    at += length;
  }
  if (line === 1) return { row: 0, column: 0, offset: 0 };
  const { head, cells } = table.lines[line];
  at += head.length;
  let column = 0;
  for (; column < Math.min(cells.length, table.columns) - 1 && offset > at + cells[column].length; column++) at += cells[column].length + 1;
  const cell = cells[column];
  const from = at + /^\s*/.exec(cell)[0].length;
  return { row: line ? line - 1 : 0, column, offset: readCell(cell.trim().slice(0, Math.max(0, offset - from))).length };
}

// Cells copied from a spreadsheet, a web page or another table.
function spreadsheet(text) {
  const rows = [[""]];
  let quoted = false;
  for (let i = 0; i < text.length; i++) {
    const letter = text[i], row = rows.at(-1);
    if (quoted) {
      if (letter !== '"') row[row.length - 1] += letter;
      else if (text[i + 1] === '"') row[row.length - 1] += text[++i];
      else quoted = false;
    } else if (letter === '"' && !row.at(-1)) quoted = true;
    else if (letter === "\t") row.push("");
    else if (letter === "\n") rows.push([""]);
    else row[row.length - 1] += letter;
  }
  return rows;
}

const marks = { B: "**", STRONG: "**", I: "*", EM: "*", CODE: "`", S: "~~", DEL: "~~" };
function pageText(node) {
  if (node.nodeType === Node.TEXT_NODE) return node.data.replace(/\s+/g, " ");
  if (node.nodeType !== Node.ELEMENT_NODE || node.matches("script, style, template")) return "";
  if (node.tagName === "BR") return "\n";
  const text = Array.from(node.childNodes, pageText).join("");
  const mark = marks[node.tagName];
  if (mark && text.trim() && !text.includes("\n")) return text.replace(/\S(?:.*\S)?/, words => mark + words + mark);
  if (node.matches("a[href^='http']") && text.trim()) return `[${text.trim()}](${node.getAttribute("href")})`;
  return node.matches("p, div, li") ? text + "\n" : text;
}

export const cellsType = "text/x-mdpress-cells";

// readCells gives the rows of cells on the clipboard, or null for plain text.
export function readCells(clipboard) {
  try {
    const own = JSON.parse(clipboard.getData(cellsType) || "null");
    if (Array.isArray(own) && own.length) return own;
  } catch { /* Not from this editor after all. */ }
  const html = clipboard.getData("text/html");
  if (/<table/i.test(html)) {
    const page = new DOMParser().parseFromString(html, "text/html");
    const table = page.querySelector("table");
    if (table.rows.length) {
      const rows = Array.from(table.rows, row => Array.from(row.cells).flatMap(cell =>
        [pageText(cell).split("\n").map(line => line.trim()).join("\n").trim(), ...Array(Math.min(63, cell.colSpan - 1)).fill("")]));
      page.querySelectorAll("script, style, title").forEach(element => element.remove());
      table.remove();
      if (!page.body.textContent.trim()) return rows;
    }
  }
  const text = clipboard.getData("text/plain").replace(/\r\n?/g, "\n").replace(/\n+$/, "");
  const table = parseTable(text.trim());
  if (table) {
    return Array.from({ length: rowCount(table) }, (_, row) =>
      Array.from({ length: table.columns }, (_, column) => readCell(cellSource(table, row, column))));
  }
  return text.includes("\t") ? spreadsheet(text) : null;
}
