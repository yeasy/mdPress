// A file saved by another program while it is open here: only the lines that
// differ are changed. On screen they fade over to their new state, and what they
// push away glides to its new place. blockpatch.js does the same to a page.

// Adds the pairs of lines that stay, in order.
function pairLines(old, now, i, oldEnd, j, nowEnd, pairs) {
  while (i < oldEnd && j < nowEnd && old[i] === now[j]) pairs.push([i++, j++]);
  let same = 0;
  while (oldEnd > i && nowEnd > j && old[oldEnd - 1] === now[nowEnd - 1]) { oldEnd--; nowEnd--; same++; }
  const rows = oldEnd - i;
  const columns = nowEnd - j;
  if (rows * columns > 250_000) {
    // Lines found once in either text part a long one into short ones.
    for (const [atOld, atNow] of landmarks(old, now, i, oldEnd, j, nowEnd)) {
      pairLines(old, now, i, atOld, j, atNow, pairs);
      pairs.push([atOld, atNow]);
      [i, j] = [atOld + 1, atNow + 1];
    }
    if (oldEnd - i < rows) pairLines(old, now, i, oldEnd, j, nowEnd, pairs);
  } else if (rows && columns) {
    // The longest run of lines in the same order.
    const width = columns + 1;
    const length = new Uint32Array((rows + 1) * width);
    for (let row = rows - 1; row >= 0; row--) {
      for (let column = columns - 1; column >= 0; column--) {
        length[row * width + column] = old[i + row] === now[j + column] ? length[(row + 1) * width + column + 1] + 1
          : Math.max(length[(row + 1) * width + column], length[row * width + column + 1]);
      }
    }
    for (let row = 0, column = 0; row < rows && column < columns;) {
      if (old[i + row] === now[j + column]) pairs.push([i + row++, j + column++]);
      else if (length[(row + 1) * width + column] >= length[row * width + column + 1]) row++;
      else column++;
    }
  }
  for (let index = 0; index < same; index++) pairs.push([oldEnd + index, nowEnd + index]);
}

function landmarks(old, now, i, oldEnd, j, nowEnd) {
  const once = (lines, from, to) => {
    const found = new Map();
    for (let index = from; index < to; index++) found.set(lines[index], found.has(lines[index]) ? -1 : index);
    return found;
  };
  const inNow = once(now, j, nowEnd);
  const both = [];
  for (const [line, index] of once(old, i, oldEnd)) {
    if (index >= 0 && inNow.get(line) >= 0) both.push([index, inNow.get(line)]);
  }
  both.sort((one, other) => one[0] - other[0]);
  // The longest run of them in the same order in both.
  const ends = [];
  const previous = [];
  both.forEach(([, at], index) => {
    let low = 0;
    let high = ends.length;
    while (low < high) {
      const middle = (low + high) >> 1;
      if (both[ends[middle]][1] < at) low = middle + 1;
      else high = middle;
    }
    previous[index] = low ? ends[low - 1] : -1;
    ends[low] = index;
  });
  const run = [];
  for (let index = ends.at(-1) ?? -1; index >= 0; index = previous[index]) run.push(both[index]);
  return run.reverse();
}

// The edits that turn one text into the other, in order and in positions of
// the text before, as CodeMirror takes them.
export function differences(before, after) {
  const old = before.split("\n");
  const now = after.split("\n");
  const pairs = [];
  pairLines(old, now, 0, old.length, 0, now.length, pairs);
  pairs.push([old.length, now.length]);

  const offsets = lines => {
    const found = [0];
    for (const line of lines) found.push(found.at(-1) + line.length + 1);
    return found;
  };
  const oldAt = offsets(old);
  const nowAt = offsets(now);
  const changes = [];
  let [i, j] = [0, 0];
  for (const [nextOld, nextNow] of pairs) {
    if (i < nextOld || j < nextNow) {
      // Whole lines with the break after them, or before them at the end.
      let from = oldAt[i];
      let to = oldAt[nextOld];
      let first = nowAt[j];
      let last = nowAt[nextNow];
      if (nextOld === old.length || nextNow === now.length) {
        to = before.length;
        last = after.length;
        if (from > 0 && first > 0 && (i === nextOld || j === nextNow)) { from--; first--; }
      }
      // Within them only what differs, so a caret in the rest stays put.
      while (from < to && first < last && before[from] === after[first]) { from++; first++; }
      while (to > from && last > first && before[to - 1] === after[last - 1]) { to--; last--; }
      // Never half of a character made of two.
      const low = code => code >= 0xDC00 && code <= 0xDFFF;
      if (low(before.charCodeAt(from)) || low(after.charCodeAt(first))) { from--; first--; }
      if (low(before.charCodeAt(to)) || low(after.charCodeAt(last))) { to++; last++; }
      changes.push({ from, to, insert: after.slice(first, last) });
    }
    [i, j] = [nextOld + 1, nextNow + 1];
  }
  return changes;
}

// The old text lets go only once the new one has nearly arrived, so words that
// are in both never grow pale, however often the file is saved.
const arrives = { duration: 160, easing: "ease-out" };
const leaves = { duration: 220, easing: "ease-in", fill: "forwards" };
const glides = { duration: 220, easing: "cubic-bezier(.2, 0, 0, 1)" };
const interruptions = ["wheel", "touchstart", "pointerdown", "keydown"];
let endFade;

// The lines the editor has drawn, a little more than are on screen.
function drawnLines(view) {
  return Array.from(view.contentDOM.children).filter(element => !element.matches(".cm-gap")).map(element =>
    ({ element, box: element.getBoundingClientRect(), at: view.posAtDOM(element), markup: element.outerHTML }));
}

// Call before the change; call what it returns after it.
export function fadeOver(view, changes) {
  endFade?.();
  if (document.hidden || matchMedia("(prefers-reduced-motion: reduce)").matches) return () => {};
  const frame = view.scrollDOM.getBoundingClientRect();
  const onScreen = ({ box }) => box.height > 0 && box.bottom > frame.top && box.top < frame.bottom;
  const before = drawnLines(view).map(line => ({ ...line, copy: onScreen(line) && line.element.cloneNode(true) }));
  return () => requestAnimationFrame(() => {
    if (!view.dom.isConnected) return;
    // The editor may draw a line anew, so lines are told apart by their place
    // in the text.
    const places = new Map(before.map(line => [changes.mapPos(line.at, 1), line]));
    const stays = new Set();
    const arriving = [];
    const gliding = [];
    for (const line of drawnLines(view)) {
      const old = places.get(line.at);
      const by = old ? old.box.top - line.box.top : 0;
      if (old?.markup === line.markup && Math.abs(old.box.height - line.box.height) < 2 && Math.abs(by) <= frame.height / 2) {
        stays.add(old);
        if (Math.abs(by) >= 2 && (onScreen(old) || onScreen(line))) gliding.push([line.element, by]);
      } else if (onScreen(line)) arriving.push(line.element);
    }
    const leaving = before.filter(line => line.copy && !stays.has(line));
    if (!leaving.length && !arriving.length && !gliding.length) return;

    // The old lines where they were, in boxes like the editor's own.
    const layer = document.createElement("div");
    layer.className = "md-leaving";
    layer.inert = true;
    layer.setAttribute("aria-hidden", "true");
    Object.assign(layer.style, { position: "fixed", top: frame.top + "px", left: frame.left + "px",
      width: frame.width + "px", height: frame.height + "px", overflow: "hidden", pointerEvents: "none" });
    const editor = layer.appendChild(document.createElement("div"));
    editor.className = view.dom.className;
    editor.classList.remove("cm-focused");
    const scroller = editor.appendChild(document.createElement("div"));
    scroller.className = "cm-scroller";
    scroller.style.overflow = "hidden";
    const content = scroller.appendChild(document.createElement("div"));
    content.className = view.contentDOM.className;
    for (const { copy, box } of leaving) {
      Object.assign(copy.style, { position: "absolute", boxSizing: "border-box", margin: "0", maxWidth: "none",
        top: box.top - frame.top + "px", left: box.left - frame.left + "px", width: box.width + "px", height: box.height + "px" });
      content.append(copy);
    }
    if (leaving.length) view.dom.after(layer);

    const running = arriving.map(element => element.animate([{ opacity: 0, offset: 0 }], arrives));
    for (const [element, by] of gliding) running.push(element.animate([{ translate: `0 ${by}px`, offset: 0 }], glides));
    if (leaving.length) running.push(layer.animate([{ opacity: 0, offset: 1 }], leaves));
    const end = () => {
      if (endFade === end) endFade = null;
      clearTimeout(timer);
      for (const type of interruptions) removeEventListener(type, end, true);
      for (const animation of running) animation.cancel();
      layer.remove();
    };
    const timer = setTimeout(end, 240);
    for (const type of interruptions) addEventListener(type, end, { capture: true, passive: true });
    endFade = end;
  });
}
