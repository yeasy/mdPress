import { history, isolateHistory, redo, undo } from "@codemirror/commands";
import { EditorState, Transaction } from "@codemirror/state";
import { alignColumn, alignment, breakOf, cellAt, cellFrame, cellSource, cellsType, cellStart, insertColumn, insertRow, moveColumn, moveRow,
  parseTable, readCell, readCells, removeColumn, removeRow, rowCount, setCell, writeCell, writeTable } from "./cells.js";
import { linesIn, readPage } from "./page.js";
import { interaction, openedByClick } from "./presentation.js";

// As in site.js: a cell with more than a short label breaks between words.
const longRun = /[\p{Script=Han}，。、；：！？（）…]{9,}|[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}]{25,}/u;
// The places in a cell's Markdown where the page marked that a line may end. The
// Mac app's editor cannot ask the page's own script for them. Both
// have the same Chinese characters, or this gives up.
function breaksIn(td, value) {
  const han = /[\p{Script=Han}，。、；：！？…”’）》」』】]/gu;
  const written = Array.from(value.matchAll(han), match => match.index + 1);
  const walker = document.createTreeWalker(td, NodeFilter.SHOW_ELEMENT | NodeFilter.SHOW_TEXT);
  const found = [];
  let count = 0;
  while (walker.nextNode()) {
    const node = walker.currentNode;
    if (node.nodeType === Node.TEXT_NODE) count += node.data.match(han)?.length ?? 0;
    else if (node.matches(".phrase-break") && count) found.push(written[count - 1]);
  }
  return found.length && count === written.length ? found : undefined;
}

const phraseMarks = ["phrase-wrapped", "phrase-set", "cell-long-run"];

function element(tag, className, text = "") {
  const node = document.createElement(tag);
  node.className = className;
  node.textContent = text;
  return node;
}

function control(className, label, run) {
  const button = element("button", className);
  button.type = "button";
  button.setAttribute("aria-label", label);
  button.addEventListener("click", event => {
    event.stopPropagation();
    run(event);
  });
  return button;
}

// createTableEditor edits a table where it stands. A copy of the page's table
// takes its place, and only the cell with the caret has an editor in it, so
// nothing else on the page changes. The Markdown of the whole table is kept
// here, with its history; a change rewrites the one cell it was made in.
export function createTableEditor(createPassage, block, markdownSource, { original = markdownSource, caret = 0, hit, select, label, chinese, onChange, onKeyDown }) {
  const say = (en, zh) => chinese ? zh : en;
  const host = block.cloneNode(true);
  host.classList.add("mdpress-inline-edit", "mdpress-table-edit", "mdpress-table-open");
  host.style.display = getComputedStyle(block).display;
  host.removeAttribute("data-mdpress-inline");
  host.hidden = false;
  for (const node of [host, ...host.querySelectorAll("[id]")]) node.removeAttribute("id");
  // Only Command-click follows a link in an open table.
  for (const link of host.querySelectorAll("a[href]")) {
    link.dataset.linkTarget = link.getAttribute("href");
    link.removeAttribute("href");
  }
  const page = parseTable(original);
  const fits = !!page && block.rows.length === rowCount(page) && Array.from(block.rows).every(row => row.cells.length === page.columns);

  let state = EditorState.create({ doc: markdownSource, extensions: history() });
  let table = fits ? parseTable(state.doc.toString()) : null;
  let active = null;      // the cell with the caret, and its editor
  let source = null;      // the editor of the whole Markdown instead
  let range = null;       // cells selected together: [row, column] of both ends
  let drag = null;
  let addedRow = null;    // a last row that Return or Tab added, while empty
  let settled = false;
  let matched = !hit && !select;
  let frame;
  const signal = new AbortController();
  const listen = (target, type, run, options) => target.addEventListener(type, run, { signal: signal.signal, ...options });
  const text = () => state.doc.toString();

  // What each cell shows, and how the page or an editor has drawn its Markdown.
  const shown = new WeakMap(), aligned = new WeakMap(), drawn = new Map(), onPage = new WeakMap();
  const cell = (row, column) => host.rows[row]?.cells[column];
  const placeOf = td => [td.parentElement.rowIndex, td.cellIndex];
  const cellOf = target => {
    const td = target?.closest?.("td, th");
    return td?.closest("table") === host && !source ? td : null;
  };

  if (page && fits) {
    for (let row = 0; row < rowCount(page); row++) for (let column = 0; column < page.columns; column++) {
      const td = cell(row, column), markdown = cellSource(page, row, column);
      shown.set(td, markdown);
      aligned.set(td, alignment(page, column));
      onPage.set(td, block.rows[row].cells[column]);
      if (!drawn.has(markdown)) drawn.set(markdown, td.cloneNode(true));
    }
  }

  // The columns keep their widths while text is typed. They are measured again
  // for a word that does not fit, and when the columns or the window change.
  let room = 0;
  function holdWidths() {
    const row = host.rows[0];
    if (!row || source) return;
    host.style.tableLayout = host.style.width = "";
    for (const td of row.cells) td.style.width = td.style.boxSizing = "";
    const { width } = host.getBoundingClientRect();
    const widths = Array.from(row.cells, td => td.getBoundingClientRect().width);
    Array.from(row.cells).forEach((td, i) => {
      td.style.boxSizing = "border-box";
      td.style.width = widths[i] + "px";
    });
    host.style.width = width + "px";
    host.style.tableLayout = "fixed";
    room = host.parentElement.clientWidth;
  }
  function fitWidths() {
    const inner = active?.inner;
    if (inner && inner.scrollWidth > inner.clientWidth + 1) holdWidths();
  }

  // The history.
  function commit(next, { caret = 0, event, whole = false } = {}) {
    const before = text();
    if (next === before) return false;
    let from = 0, end = 0;
    const most = Math.min(before.length, next.length);
    while (from < most && before[from] === next[from]) from++;
    while (end < most - from && before[before.length - 1 - end] === next[next.length - 1 - end]) end++;
    state = state.update({
      changes: { from, to: before.length - end, insert: next.slice(from, next.length - end) },
      selection: { anchor: Math.min(caret, next.length) },
      annotations: [...(event ? [Transaction.userEvent.of(event)] : []), ...(whole ? [isolateHistory.of("full")] : [])],
    }).state;
    table = parseTable(next);
    return true;
  }

  // The place in the table's Markdown of one in a cell's text.
  function caretIn(td, value, head, whole = table) {
    return whole ? cellStart(whole, ...placeOf(td)) + writeCell(value.slice(0, head), breakOf(text())).length : 0;
  }

  // Undo brings the caret back to where the change was made.
  function rememberCaret(head) {
    if (state.selection.main.head !== head && head <= state.doc.length) state = state.update({ selection: { anchor: head } }).state;
  }

  function typed(opened, update) {
    const value = update.state.doc.toString();
    const head = update.state.selection.main.head;
    if (opened.quiet) {
      opened.value = value;
      return;
    }
    rememberCaret(caretIn(opened.td, opened.value, update.startState.selection.main.head));
    const next = parseTable(text());
    const [row, column] = placeOf(opened.td);
    const markdown = writeCell(value, opened.lineEnd);
    setCell(next, row, column, value === opened.first ? opened.source : markdown, opened.frame);
    opened.value = value;
    if (value && addedRow === opened.td.parentElement) addedRow = null;
    opened.td.classList.toggle("cell-long-run", longRun.test(value));
    const transaction = update.transactions.findLast(({ docChanged }) => docChanged);
    if (!commit(writeTable(next), { caret: caretIn(opened.td, value, head, next), event: transaction?.annotation(Transaction.userEvent) })) return;
    shown.set(opened.td, cellSource(table, row, column));
    tools.classList.add("mdpress-table-typing");
    fitWidths();
    onChange();
    scheduleTools();
  }

  function travel(command) {
    if (active?.editor.composing()) return;
    const before = text();
    let moved = false;
    command({ state, dispatch: transaction => { state = transaction.state; moved = true; } });
    if (!moved) return;
    const next = text();
    if (next === before) return;
    const had = table;
    table = parseTable(next);
    if (source) {
      source.quiet = true;
      source.editor.view.dispatch({ changes: { from: 0, to: before.length, insert: next }, selection: { anchor: state.selection.main.head } });
      source.quiet = false;
    } else {
      render(had?.columns !== table?.columns);
      if (table) {
        const { row, column, offset } = cellAt(table, state.selection.main.head);
        open(row, column, { caret: offset, reveal: true });
      }
    }
    onChange();
    scheduleTools();
  }

  // The cells as they read.
  function fill(td, markdown) {
    td.classList.remove(...phraseMarks);
    const look = drawn.get(markdown);
    if (look) {
      td.replaceChildren(...look.cloneNode(true).childNodes);
      for (const name of phraseMarks) td.classList.toggle(name, look.classList.contains(name));
    } else if (!markdown) {
      td.replaceChildren();
    } else {
      const value = readCell(markdown);
      const inner = element("span", "mdpress-cell-edit");
      td.classList.toggle("cell-long-run", longRun.test(value));
      td.replaceChildren(inner);
      const editor = createPassage(inner, value, { caret: 0, label, kind: "cell", pageBreaks: [], onChange() {}, onKeyDown: () => false });
      freeze(inner, editor);
      drawn.set(markdown, td.cloneNode(true));
    }
    shown.set(td, markdown);
  }

  // A cell that was edited keeps the look its editor gives it when read.
  function freeze(inner, editor) {
    editor.settle();
    const copy = editor.view.dom.cloneNode(true);
    copy.querySelectorAll(".cm-cursorLayer, .cm-selectionLayer").forEach(layer => layer.remove());
    copy.classList.remove("cm-focused");
    const content = copy.querySelector(".cm-content");
    for (const name of ["role", "aria-label", "aria-multiline", "aria-keyshortcuts"]) content.removeAttribute(name);
    editor.destroy();
    inner.replaceChildren(copy);
  }

  function newCell(row, column) {
    const model = cell(row ? 1 : 0, column) ?? cell(row ? 1 : 0, 0) ?? cell(0, 0);
    const td = document.createElement(row ? "td" : "th");
    for (const { name, value } of model?.attributes ?? []) if (!["id", "style", "align"].includes(name)) td.setAttribute(name, value);
    td.classList.remove(...phraseMarks, "mdpress-cell-chosen");
    if (!td.className) td.removeAttribute("class");
    return td;
  }

  // render brings the table on the page up to the Markdown, cell by cell.
  function render(columnsChanged = false) {
    leave(active);
    active = null;
    clearRange();
    if (!table) {
      openSource();
      return;
    }
    const rows = rowCount(table);
    while (host.rows.length > rows) host.rows[host.rows.length - 1].remove();
    while (host.rows.length < rows) {
      (host.tBodies[0] ?? host.appendChild(document.createElement("tbody"))).append(document.createElement("tr"));
    }
    for (let row = 0; row < rows; row++) {
      const tr = host.rows[row];
      while (tr.cells.length > table.columns) tr.cells[tr.cells.length - 1].remove();
      for (let column = 0; column < table.columns; column++) {
        const td = tr.cells[column] ?? tr.appendChild(newCell(row, column));
        const markdown = cellSource(table, row, column), side = alignment(table, column);
        if (shown.get(td) !== markdown) fill(td, markdown);
        if ((aligned.get(td) ?? "") !== side) {
          td.removeAttribute("align");
          td.style.textAlign = side;
          aligned.set(td, side);
        }
      }
    }
    if (columnsChanged) holdWidths();
  }

  function leave(opened) {
    if (!opened || opened.closed) return;
    const close = () => {
      if (opened.closed) return;
      opened.closed = true;
      const { td, inner, editor, kept } = opened;
      if (opened.value === opened.first) {
        editor.destroy();
        td.replaceChildren(...kept);
        for (const name of phraseMarks) td.classList.toggle(name, opened.marks.includes(name));
        shown.set(td, opened.source);
        return;
      }
      const markdown = shown.get(td);
      if (drawn.has(markdown) || !markdown) {
        editor.destroy();
        fill(td, markdown);
        return;
      }
      td.classList.remove("phrase-wrapped", "phrase-set");
      freeze(inner, editor);
      drawn.set(markdown, td.cloneNode(true));
    };
    if (!opened.editor.composing()) {
      close();
      return;
    }
    // The input method hands over its text once the field loses the focus.
    opened.editor.view.contentDOM.blur();
    requestAnimationFrame(() => requestAnimationFrame(close));
  }

  // open puts the caret in a cell: at its end, or where place says.
  function open(row, column, place = {}) {
    const td = cell(row, column);
    if (!td || settled) return false;
    const last = active;
    clearRange();
    if (last?.td !== td) {
      const markdown = cellSource(table, row, column);
      const value = readCell(markdown);
      const inner = element("span", "mdpress-cell-edit");
      const opened = { td, inner, source: markdown, first: value, value, frame: cellFrame(table, row, column),
        lineEnd: breakOf(markdown === writeCell(value) ? text() : markdown), marks: phraseMarks.filter(name => td.classList.contains(name)) };
      const read = !td.querySelector(".mdpress-cell-edit");
      const shows = read ? readPage(td, value, inner) : null;
      const lines = read ? !opened.marks.includes("phrase-wrapped") && linesIn(td) : null;
      const breaks = read ? breaksIn(td, value) : undefined;
      opened.kept = [...td.childNodes];
      td.replaceChildren(inner);
      active = opened;
      opened.editor = createPassage(inner, value, {
        caret: Math.min(place.caret ?? (place.start ? 0 : value.length), value.length), hit: place.hit, select: place.select,
        label: `${label}, ${say(`row ${row + 1}, column ${column + 1}`, `第 ${row + 1} 行第 ${column + 1} 列`)}`,
        page: shows, pageLines: lines, kind: "cell",
        // Most cells never break within a phrase, on the page or here.
        pageBreaks: opened.marks.includes("phrase-wrapped") ? breaks : [],
        onChange: update => typed(opened, update), onKeyDown: () => false,
      });
      if (place.hit || place.select) matched = opened.editor.matched;
      opened.editor.view.focus();
      leave(last);
    } else if (!place.point && !place.hit) {
      const length = last.editor.view.state.doc.length;
      last.editor.view.dispatch({ selection: { anchor: Math.min(place.caret ?? (place.start ? 0 : length), length) } });
      last.editor.view.focus();
    }
    const { view } = active.editor;
    if (place.clicked) view.dispatch({ selection: { anchor: view.state.doc.length }, annotations: openedByClick.of(true) });
    if (place.x !== undefined) {
      const line = view.coordsAtPos(place.below ? 0 : view.state.doc.length);
      const at = line && view.posAtCoords({ x: place.x, y: (line.top + line.bottom) / 2 }, false);
      if (Number.isInteger(at)) view.dispatch({ selection: { anchor: at } });
    }
    if (place.reveal) {
      const header = document.querySelector(".page-header")?.getBoundingClientRect().bottom ?? 0;
      td.style.scrollMarginTop = Math.max(0, header) + 24 + "px";
      td.scrollIntoView({ block: "nearest", inline: "nearest" });
      td.style.scrollMarginTop = "";
    }
    scheduleTools();
    return true;
  }

  // change edits the table as a whole, as one step of the history.
  function change(edit, [row, column], place = {}, columnsChanged = false) {
    if (active?.editor.composing()) return;
    if (active) rememberCaret(caretIn(active.td, active.value, active.editor.view.state.selection.main.head));
    const next = parseTable(text());
    edit(next);
    const markdown = writeTable(next);
    const at = cellStart(next, Math.min(row, rowCount(next) - 1), Math.min(column, next.columns - 1));
    const changed = commit(markdown, { caret: at, whole: true });
    if (changed) render(columnsChanged);
    if (table) open(Math.min(row, rowCount(table) - 1), Math.min(column, table.columns - 1), { reveal: true, ...place });
    if (changed) onChange();
  }

  const where = () => active ? placeOf(active.td) : [0, 0];
  const actions = {
    addRow(at, column = where()[1], byKey = false) {
      change(next => insertRow(next, at), [at, column]);
      addedRow = byKey ? host.rows[at] : null;
    },
    removeRow(at) {
      const [, column] = where();
      change(next => removeRow(next, at), [at, column]);
    },
    moveRow(from, to) {
      if (from < 1 || to < 1 || to >= rowCount(table) || from === to) return;
      const place = active && { caret: active.editor.view.state.selection.main.head };
      change(next => moveRow(next, from, to), [to, where()[1]], place);
    },
    addColumn(at) { change(next => insertColumn(next, at), [where()[0], at], {}, true); },
    removeColumn(at) { change(next => removeColumn(next, at), [where()[0], at], {}, true); },
    moveColumn(from, to) {
      if (to < 0 || to >= table.columns || from === to) return;
      const place = active && { caret: active.editor.view.state.selection.main.head };
      change(next => moveColumn(next, from, to), [where()[0], to], place, true);
    },
    align(column, side) {
      const place = { caret: active.editor.view.state.selection.main.head };
      change(next => alignColumn(next, column, side), where(), place);
    },
    write(cells, corner) {
      const [top, left] = corner;
      const lineEnd = breakOf(text());
      let added = false;
      change(next => {
        const right = left + Math.max(...cells.map(row => row.length));
        added = next.columns < right;
        while (next.columns < right) insertColumn(next, next.columns);
        while (rowCount(next) < top + cells.length) insertRow(next, rowCount(next));
        cells.forEach((row, i) => row.forEach((value, j) => {
          const markdown = writeCell(value.trim(), lineEnd);
          if (cellSource(next, top + i, left + j) !== markdown) setCell(next, top + i, left + j, markdown);
        }));
      }, corner, {}, true);
    },
  };

  // Several cells selected together.
  const box = () => range && {
    top: Math.min(range[0][0], range[1][0]), bottom: Math.max(range[0][0], range[1][0]),
    left: Math.min(range[0][1], range[1][1]), right: Math.max(range[0][1], range[1][1]),
  };
  function clearRange() {
    if (!range) return;
    range = null;
    host.classList.remove("mdpress-cells-chosen");
    host.querySelectorAll(".mdpress-cell-chosen").forEach(td => td.classList.remove("mdpress-cell-chosen"));
  }
  function choose(from, to) {
    clearRange();
    range = [from, to];
    const { top, bottom, left, right } = box();
    host.classList.add("mdpress-cells-chosen");
    for (let row = top; row <= bottom; row++) for (let column = left; column <= right; column++) cell(row, column)?.classList.add("mdpress-cell-chosen");
    const view = active?.editor.view;
    if (view && !view.state.selection.main.empty) view.dispatch({ selection: { anchor: view.state.selection.main.head } });
  }
  function chosenCells(read) {
    const { top, bottom, left, right } = box();
    return Array.from({ length: bottom - top + 1 }, (_, i) => Array.from({ length: right - left + 1 }, (_, j) => read(top + i, left + j)));
  }
  function readable(row, column) {
    const td = cell(row, column).cloneNode(true);
    td.querySelectorAll(".md-syntax").forEach(mark => mark.remove());
    td.querySelectorAll("br").forEach(end => end.replaceWith("\n"));
    const lines = td.querySelectorAll(".cm-line");
    return (lines.length ? Array.from(lines, line => line.textContent).join("\n") : td.textContent).replace(/[\u200b\ufeff]/g, "").trim();
  }
  function copyCells(clipboard) {
    const values = chosenCells(readable);
    const quote = value => /["\t\n]/.test(value) ? `"${value.replaceAll('"', '""')}"` : value;
    const grid = document.createElement("table");
    for (const row of values) {
      const tr = grid.insertRow();
      for (const value of row) value.split("\n").forEach((line, i, { length }) => {
        const td = i ? tr.lastChild : tr.insertCell();
        td.append(line, ...(i < length - 1 ? [document.createElement("br")] : []));
      });
    }
    clipboard.setData("text/plain", values.map(row => row.map(quote).join("\t")).join("\n"));
    clipboard.setData("text/html", grid.outerHTML);
    clipboard.setData(cellsType, JSON.stringify(chosenCells((row, column) => readCell(cellSource(table, row, column)))));
  }
  function emptyCells() {
    const { top, left } = box();
    actions.write(chosenCells(() => ""), [top, left]);
  }

  function step(by) {
    const [row, column] = where();
    const next = row * table.columns + column + by;
    if (next < 0) return;
    if (next >= rowCount(table) * table.columns) actions.addRow(rowCount(table), 0, true);
    else open(Math.floor(next / table.columns), next % table.columns, { reveal: true });
  }

  function down() {
    const [row, column] = where();
    if (row + 1 < rowCount(table)) {
      open(row + 1, column, { reveal: true });
      return;
    }
    // As with an empty list item, Return in a row that was just added and
    // left empty takes it back and goes on after the table.
    const tr = active.td.parentElement;
    if (tr === addedRow && row > 1 && table.lines.at(-1).cells.every(value => !value.trim())) {
      addedRow = null;
      change(next => removeRow(next, row), [row - 1, column]);
      onKeyDown?.(new KeyboardEvent("keydown", { key: "ArrowDown", cancelable: true }));
      return;
    }
    actions.addRow(row + 1, column, true);
  }

  const arrows = { ArrowLeft: [0, -1], ArrowRight: [0, 1], ArrowUp: [-1, 0], ArrowDown: [1, 0] };

  // Whether a key would leave the table: the caret is at the edge of a cell
  // that is itself at the edge of the table.
  function atEdge(key) {
    if (source) return source.editor.atEdge(key);
    if (range || !active) return null;
    const [row, column] = where();
    const lastRow = row === host.rows.length - 1, lastColumn = column === table.columns - 1;
    const edge = { ArrowLeft: !row && !column, ArrowRight: lastRow && lastColumn, ArrowUp: !row, ArrowDown: lastRow }[key];
    return edge ? active.editor.atEdge(key) : null;
  }

  function moveBy(key) {
    const edge = active.editor.atEdge(key);
    if (!edge) return false;
    const [row, column] = where();
    if (key === "ArrowLeft" || key === "ArrowRight") {
      const next = row * table.columns + column + arrows[key][1];
      if (next < 0 || next >= rowCount(table) * table.columns) return false;
      return open(Math.floor(next / table.columns), next % table.columns, { start: key === "ArrowRight", reveal: true });
    }
    return open(row + arrows[key][0], column, { x: edge.x, below: key === "ArrowDown", reveal: true });
  }

  function selectBy(key) {
    if (!range && !active.editor.atEdge(key, true)) return false;
    const [from, to] = range ?? [where(), where()];
    const next = [to[0] + arrows[key][0], to[1] + arrows[key][1]];
    if (cell(...next)) choose(from, next);
    return true;
  }

  function keyed(event) {
    const { key, altKey, shiftKey } = event;
    const mod = event.metaKey || event.ctrlKey;
    if (mod && !altKey && (key.toLowerCase() === "z" || (event.ctrlKey && key.toLowerCase() === "y"))) {
      travel(shiftKey || key.toLowerCase() === "y" ? redo : undo);
      return true;
    }
    if (source) return !!onKeyDown?.(event);
    if (range) {
      if (key === "Escape") return clearRange(), true;
      if ((key === "Backspace" || key === "Delete") && !mod) return emptyCells(), true;
      if (key in arrows && shiftKey && !mod && !altKey) return selectBy(key);
      if (key in arrows && !mod && !altKey) {
        const { top, bottom, left, right } = box();
        const back = key === "ArrowLeft" || key === "ArrowUp";
        return open(back ? top : bottom, back ? left : right, { reveal: true });
      }
      // Copy and Cut take the cells; a letter goes to the one with the caret.
      if (!mod && !["Shift", "Alt", "Control", "Meta"].includes(key)) clearRange();
    }
    if (onKeyDown?.(event)) return true;
    const [row, column] = where();
    if (mod && !altKey && !shiftKey && key.toLowerCase() === "a") {
      const { main } = active.editor.view.state.selection;
      if (main.from > 0 || main.to < active.editor.view.state.doc.length) return false;
      choose([0, 0], [rowCount(table) - 1, table.columns - 1]);
      return true;
    }
    if (mod && shiftKey && !altKey && key === "Backspace") {
      if (row) actions.removeRow(row);
      return true;
    }
    if (mod) return false;
    if (altKey && key === "F10") return showMenu("row", true), true;
    if (altKey && (key === "ArrowUp" || key === "ArrowDown")) {
      const by = arrows[key][0];
      if (!shiftKey) actions.moveRow(row, row + by);
      else if (row || by > 0) actions.addRow(by > 0 ? row + 1 : row, column);
      return true;
    }
    if (altKey) return false;
    if (key === "Tab") return step(shiftKey ? -1 : 1), true;
    if (key === "Enter") {
      if (!shiftKey) down();
      else active.editor.view.dispatch({ ...active.editor.view.state.replaceSelection("\n"), scrollIntoView: true, userEvent: "input" });
      return true;
    }
    if (key in arrows) return shiftKey ? selectBy(key) : moveBy(key);
    return false;
  }

  listen(host, "keydown", event => {
    const editor = source?.editor ?? active?.editor;
    if (settled || !editor || event.isComposing || event.keyCode === 229 || editor.composing() || !keyed(event)) return;
    event.preventDefault();
    event.stopPropagation();
  }, { capture: true });
  listen(host, "beforeinput", event => {
    if (event.inputType !== "historyUndo" && event.inputType !== "historyRedo") return;
    event.preventDefault();
    event.stopPropagation();
    if (!settled && !event.isComposing) travel(event.inputType === "historyUndo" ? undo : redo);
  }, { capture: true });
  listen(host, "compositionstart", clearRange, { capture: true });

  for (const type of ["copy", "cut"]) listen(host, type, event => {
    if (settled || !range || !event.clipboardData) return;
    copyCells(event.clipboardData);
    if (type === "cut") emptyCells();
    event.preventDefault();
    event.stopPropagation();
  }, { capture: true });
  listen(host, "paste", event => {
    if (settled || source || !active || !event.clipboardData || active.editor.composing()) return;
    const cells = readCells(event.clipboardData);
    const single = cells?.length === 1 && cells[0].length === 1;
    const plain = single ? cells[0][0] : event.clipboardData.getData("text/plain").replace(/\r\n?/g, "\n").replace(/^\n+|\n+$/g, "");
    if (!cells && !plain) return;
    if (cells && !single) actions.write(cells, range ? [box().top, box().left] : where());
    else if (range) actions.write(chosenCells(() => plain), [box().top, box().left]);
    else active.editor.view.dispatch({ ...active.editor.view.state.replaceSelection(plain), scrollIntoView: true, userEvent: "input.paste" });
    event.preventDefault();
    event.stopPropagation();
  }, { capture: true });

  // The pointer.
  listen(host, "mousedown", event => {
    const td = cellOf(event.target);
    if (!td || settled) return;
    if (event.button === 0 && (event.metaKey || event.ctrlKey) && event.target.closest("[data-link-target]")) return;
    closeMenu(false);
    if (event.button === 0 && event.shiftKey && active && td !== active.td) {
      choose(where(), placeOf(td));
      event.preventDefault();
      event.stopPropagation();
      return;
    }
    if (event.button === 2 && td.classList.contains("mdpress-cell-chosen")) return;
    const opened = td === active?.td && active.inner.contains(event.target);
    if (opened) clearRange();
    else {
      open(...placeOf(td), { point: true });
      const { view } = active.editor;
      // The editor takes the press as its own, so that a drag selects text.
      // Until the button is up again, no mark opens and moves the text.
      event.preventDefault();
      event.stopPropagation();
      const { clientX, clientY, button, buttons, detail } = event;
      if (button === 0) {
        view.dispatch({ effects: interaction.of({ dragging: true }) });
        view.contentDOM.dispatchEvent(new MouseEvent("mousedown", { clientX, clientY, button, buttons, detail, bubbles: true, cancelable: true, view: window }));
      } else {
        view.dispatch({ selection: { anchor: view.posAtCoords({ x: clientX, y: clientY }, false) } });
        view.focus();
      }
    }
    if (event.button === 0) drag = placeOf(td);
  }, { capture: true });
  listen(document, "mousemove", event => {
    tools.classList.remove("mdpress-table-typing");
    if (!drag || !(event.buttons & 1)) return;
    const td = cellOf(document.elementFromPoint(event.clientX, event.clientY));
    if (!td) return;
    const [row, column] = placeOf(td);
    if (row !== drag[0] || column !== drag[1]) choose(drag, [row, column]);
    else clearRange();
  });
  listen(document, "mouseup", () => { drag = null; });
  listen(host, "click", event => {
    // The page would take a click in a cell for one that opens the table.
    if (!settled && !event.metaKey && !event.ctrlKey) event.stopPropagation();
  });

  // The Markdown of the table, for what cells alone cannot do.
  function openSource() {
    const { height } = host.getBoundingClientRect();
    leave(active);
    active = null;
    clearRange();
    const body = document.createElement("tbody");
    const td = body.insertRow().insertCell();
    td.className = "mdpress-table-source";
    td.colSpan = Math.max(1, table?.columns ?? 1);
    td.style.height = height + "px";
    const inner = td.appendChild(element("span", "mdpress-cell-edit"));
    host.style.tableLayout = host.style.width = "";
    host.replaceChildren(body);
    const opened = source = {};
    opened.editor = createPassage(inner, text(), {
      caret: Math.min(state.selection.main.head, state.doc.length), label, kind: "source", onKeyDown: () => false,
      onChange(update) {
        if (opened.quiet) return;
        const event = update.transactions.findLast(({ docChanged }) => docChanged)?.annotation(Transaction.userEvent);
        commit(update.state.doc.toString(), { caret: update.state.selection.main.head, event });
        scheduleTools();
        onChange();
      },
    });
    scheduleTools();
  }
  function toggleSource() {
    if (!source) {
      rememberCaret(caretIn(active.td, active.value, active.editor.view.state.selection.main.head));
      openSource();
      source.editor.focus();
      return;
    }
    if (!table || !fits) return;
    const { row, column, offset } = cellAt(table, source.editor.view.state.selection.main.head);
    closeSource();
    open(row, column, { caret: offset });
  }
  function closeSource() {
    source.editor.destroy();
    source = null;
    const head = document.createElement("thead");
    head.append(document.createElement("tr"));
    host.replaceChildren(head, document.createElement("tbody"));
    render(true);
  }

  // The handles of the row and column with the caret stand on the border of
  // the table, out of its text. They open a menu, or are dragged to a new place.
  const tools = element("div", "mdpress-table-tools");
  const menu = element("div", "mdpress-table-menu");
  const mark = element("div", "mdpress-table-drop");
  menu.setAttribute("role", "menu");
  menu.hidden = mark.hidden = true;
  let menuKind = null, dropped = false;
  const handles = {
    row: control("mdpress-table-handle mdpress-table-row", say("Row", "行"), () => { if (!dropped) showMenu("row"); }),
    column: control("mdpress-table-handle mdpress-table-column", say("Column", "列"), () => { if (!dropped) showMenu("column"); }),
  };
  const back = control("mdpress-table-back", say("Back to table", "返回表格"), toggleSource);
  back.textContent = say("Back to table", "返回表格");
  for (const handle of [handles.row, handles.column]) {
    handle.setAttribute("aria-haspopup", "menu");
    handle.title = say("Click for options, drag to move", "点按打开菜单，拖动可移动");
  }
  for (const node of [handles.row, handles.column, back]) node.tabIndex = -1;
  tools.append(handles.row, handles.column, back, menu, mark);

  function items(kind) {
    const [row, column] = where();
    const side = alignment(table, column);
    const align = (name, en, zh) => [say(en, zh), () => actions.align(column, side === name ? "" : name), true, side === name];
    const own = kind === "row" ? [
      [say("Insert row above", "在上方插入行"), () => actions.addRow(row), row > 0],
      [say("Insert row below", "在下方插入行"), () => actions.addRow(row + 1)],
      null,
      [say("Move up", "上移"), () => actions.moveRow(row, row - 1), row > 1],
      [say("Move down", "下移"), () => actions.moveRow(row, row + 1), row > 0 && row < rowCount(table) - 1],
      null,
      [say("Delete row", "删除行"), () => actions.removeRow(row), row > 0],
    ] : [
      [say("Insert column left", "在左侧插入列"), () => actions.addColumn(column)],
      [say("Insert column right", "在右侧插入列"), () => actions.addColumn(column + 1)],
      null,
      align("left", "Align left", "左对齐"), align("center", "Align center", "居中"), align("right", "Align right", "右对齐"),
      null,
      [say("Move left", "左移"), () => actions.moveColumn(column, column - 1), column > 0],
      [say("Move right", "右移"), () => actions.moveColumn(column, column + 1), column < table.columns - 1],
      null,
      [say("Delete column", "删除列"), () => actions.removeColumn(column), table.columns > 1],
    ];
    return [...own, null, [say("Edit as Markdown", "编辑 Markdown 源码"), toggleSource]];
  }

  function showMenu(kind, byKey = false) {
    if (menuKind === kind && !byKey) {
      closeMenu();
      return;
    }
    if (!active || active.editor.composing()) return;
    const [row, column] = where();
    choose(kind === "row" ? [row, 0] : [0, column], kind === "row" ? [row, table.columns - 1] : [rowCount(table) - 1, column]);
    menuKind = kind;
    menu.setAttribute("aria-label", kind === "row" ? say("Row", "行") : say("Column", "列"));
    menu.replaceChildren(...items(kind).map(item => {
      if (!item) return Object.assign(element("div", "mdpress-table-rule"), { role: "separator" });
      const [name, run, enabled = true, checked] = item;
      const button = control("", name, () => {
        closeMenu();
        run();
      });
      button.textContent = name;
      button.disabled = !enabled;
      button.tabIndex = -1;
      button.setAttribute("role", checked === undefined ? "menuitem" : "menuitemcheckbox");
      if (checked !== undefined) button.setAttribute("aria-checked", checked);
      return button;
    }));
    menu.hidden = false;
    for (const name in handles) handles[name].setAttribute("aria-expanded", name === kind);
    placeTools();
    if (byKey) menu.querySelector("button:enabled")?.focus({ preventScroll: true });
  }

  function closeMenu(focus = true) {
    if (!menuKind) return;
    menuKind = null;
    menu.hidden = true;
    for (const name in handles) handles[name].setAttribute("aria-expanded", "false");
    clearRange();
    if (focus) active?.editor.view.focus();
  }

  listen(menu, "keydown", event => {
    const buttons = [...menu.querySelectorAll("button:enabled")];
    const at = buttons.indexOf(document.activeElement);
    const go = { ArrowDown: at + 1, ArrowUp: at - 1, Home: 0, End: buttons.length - 1 }[event.key];
    if (go !== undefined) buttons.at(go % buttons.length)?.focus({ preventScroll: true });
    else if (event.key === "ArrowLeft" || event.key === "ArrowRight") showMenu(menuKind === "row" ? "column" : "row", true);
    else if (event.key === "Escape" || event.key === "Tab") closeMenu();
    else if (event.key !== "Enter" && event.key !== " ") return;
    else document.activeElement.click();
    event.preventDefault();
    event.stopPropagation();
  });
  // The caret stays in its cell while the pointer uses the tools.
  listen(tools, "mousedown", event => {
    event.preventDefault();
    event.stopPropagation();
  });
  listen(document, "mousedown", event => { if (!tools.contains(event.target)) closeMenu(false); }, { capture: true });
  listen(document, "keydown", event => {
    if (menuKind && event.key === "Escape" && !menu.contains(event.target)) {
      closeMenu();
      event.preventDefault();
      event.stopPropagation();
    } else if (menuKind && !menu.contains(event.target)) closeMenu(false);
  }, { capture: true });

  for (const kind of ["row", "column"]) {
    const handle = handles[kind];
    let start = null, to = null;
    listen(handle, "pointerdown", event => {
      dropped = false;
      if (event.button !== 0 || !active || active.editor.composing() || (kind === "row" && !where()[0])) return;
      start = { x: event.clientX, y: event.clientY, moving: false };
      handle.setPointerCapture(event.pointerId);
    });
    listen(handle, "pointermove", event => {
      if (!start || (!start.moving && Math.hypot(event.clientX - start.x, event.clientY - start.y) < 5)) return;
      if (!start.moving) closeMenu(false);
      start.moving = true;
      const [row, column] = where();
      const edges = kind === "row" ? Array.from(host.rows).slice(1).map(tr => tr.getBoundingClientRect())
        : Array.from(host.rows[0].cells, td => td.getBoundingClientRect());
      const at = kind === "row" ? edges.filter(edge => event.clientY > (edge.top + edge.bottom) / 2).length
        : edges.filter(edge => event.clientX > (edge.left + edge.right) / 2).length;
      const from = kind === "row" ? row - 1 : column;
      to = at > from ? at - 1 : at;
      const edge = edges[Math.min(at, edges.length - 1)], bounds = host.getBoundingClientRect(), after = at === edges.length;
      mark.hidden = to === from;
      Object.assign(mark.style, kind === "row"
        ? { left: bounds.left + "px", top: (after ? edge.bottom : edge.top) - 1 + "px", width: bounds.width + "px", height: "2px" }
        : { left: (after ? edge.right : edge.left) - 1 + "px", top: bounds.top + "px", width: "2px", height: bounds.height + "px" });
      choose(kind === "row" ? [row, 0] : [0, column], kind === "row" ? [row, table.columns - 1] : [rowCount(table) - 1, column]);
    });
    const end = event => {
      const moved = start?.moving;
      start = null;
      mark.hidden = true;
      if (!moved) return;
      dropped = true;
      clearRange();
      const [row, column] = where();
      if (event.type !== "pointerup" || to === null) return;
      if (kind === "row") actions.moveRow(row, to + 1);
      else actions.moveColumn(column, to);
    };
    listen(handle, "pointerup", end);
    listen(handle, "pointercancel", end);
  }

  function placeTools() {
    frame = undefined;
    if (settled || !host.isConnected) return;
    const td = active?.td.getBoundingClientRect();
    const bounds = host.getBoundingClientRect();
    const scroller = host.parentElement.getBoundingClientRect();
    const header = Math.max(0, document.querySelector(".page-header")?.getBoundingClientRect().bottom ?? 0);
    const inside = (value, low, high) => value >= low - 1 && value <= high + 1;
    back.hidden = !source || !fits;
    back.disabled = !table;
    back.title = table ? "" : say("The Markdown is not a complete table", "这段 Markdown 还不是完整的表格");
    if (source) Object.assign(back.style, { left: Math.min(bounds.right, scroller.right) - back.offsetWidth + "px",
      top: Math.max(header + 4, bounds.top - back.offsetHeight - 4) + "px" });
    handles.row.hidden = handles.column.hidden = !td;
    if (!td) return;
    const x = (td.left + td.right) / 2, y = (td.top + td.bottom) / 2;
    const left = Math.max(bounds.left, scroller.left, 8), top = Math.max(bounds.top, header + 8);
    handles.column.hidden = !inside(x, scroller.left, Math.min(scroller.right, innerWidth)) || top > bounds.bottom;
    handles.row.hidden = !inside(y, header, innerHeight);
    Object.assign(handles.column.style, { left: x + "px", top: top + "px" });
    Object.assign(handles.row.style, { left: left + "px", top: y + "px" });
    if (!menuKind) return;
    const [menuX, menuY] = menuKind === "row" ? [left + 12, y - 14] : [x - 14, top + 12];
    menu.style.left = Math.max(8, Math.min(menuX, innerWidth - menu.offsetWidth - 8)) + "px";
    menu.style.top = Math.max(header + 4, Math.min(menuY, innerHeight - menu.offsetHeight - 8)) + "px";
  }
  function scheduleTools() {
    if (frame === undefined && !settled) frame = requestAnimationFrame(placeTools);
  }
  listen(window, "scroll", scheduleTools, { capture: true, passive: true });
  listen(window, "resize", scheduleTools);

  function stop() {
    settled = true;
    host.classList.remove("mdpress-table-open");
    signal.abort();
    cancelAnimationFrame(frame);
    tools.remove();
  }

  // The cell of a place in the page's text, counted without its spaces.
  function find(near) {
    let before = 0;
    for (const td of host.querySelectorAll("th, td")) {
      const { length } = td.textContent.replace(/\s/g, "");
      if (near < before + length) return { at: placeOf(td), near: near - before, length };
      before += length;
    }
    return null;
  }

  // Two copies can give the page a scroll bar. Measure the columns with
  // only the editable table in place, before the first cell takes focus.
  block.hidden = true;
  block.before(host);
  if (!table) openSource();
  else {
    render();
    holdWidths();
    const target = select ?? hit;
    const from = Number.isInteger(target?.near) ? find(target.near) : null;
    const wanted = target?.text?.replace(/\s/g, "").length ?? 0;
    if (hit?.cell) {
      open(...hit.cell, { clicked: true });
      matched = true;
    } else if (from && from.near + wanted <= from.length) {
      open(...from.at, select ? { select: { ...select, near: from.near } } : { hit: { ...hit, near: from.near } });
    } else if (from && select && !select.replacement) {
      open(...from.at);
      choose(from.at, find(target.near + wanted - 1)?.at ?? from.at);
      matched = true;
      if (select.replacement === "") emptyCells();
    } else {
      const { row, column, offset } = cellAt(table, caret);
      open(row, column, { caret: offset });
    }
  }
  // The first editor installs the fixed positioning for the tools. Appending
  // them sooner would shrink the flex layout while holdWidths measures it.
  document.body.append(tools);
  const sizes = new ResizeObserver(() => {
    if (Math.abs(host.parentElement.clientWidth - room) > 1) holdWidths();
    scheduleTools();
  });
  sizes.observe(host);
  sizes.observe(host.parentElement);
  signal.signal.addEventListener("abort", () => sizes.disconnect());

  return {
    element: host,
    matched,
    value: text,
    composing: () => !!(source?.editor ?? active?.editor)?.composing(),
    focus: () => (source?.editor ?? active?.editor)?.focus(),
    // Whether an element belongs to the open table, though it is outside it.
    owns: node => tools.contains(node),
    // Keys typed before the table opened mean what they do in it.
    insertText: typed => typed.split(/([\n\t])/).forEach(part => {
      if (source) source.editor.insertText(part);
      else if (part === "\n") down();
      else if (part === "\t") step(1);
      else if (part) active.editor.view.dispatch({ ...active.editor.view.state.replaceSelection(part), userEvent: "input.type" });
    }),
    selectAll: () => (source?.editor ?? active?.editor)?.selectAll(),
    atEdge,
    // Shows the table as read until the saved page replaces it.
    settle() {
      if (source && table && fits) closeSource();
      source?.editor.settle();
      leave(active);
      active = null;
      clearRange();
      stop();
    },
    destroy() {
      stop();
      source?.editor.destroy();
      active?.editor.destroy();
      block.hidden = false;
    },
  };
}
