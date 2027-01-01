/* ===== Two facing pages =====
   On a wide screen a chapter can be read like an open book: two pages side by
   side, turned one spread at a time. The text stays one document. The box
   around it (#mdpress-leaves) becomes as wide as a spread, the browser fills it
   column by column, and turning the page moves it sideways by one spread.
   The sections of a chapter, a page of the site each, follow one another in
   that box (site.js puts them there). #main-content is the one being read. */
(function() {
  var root = document.documentElement;
  var main = document.querySelector('.main');
  var body = document.querySelector('.main-body');
  var content = document.getElementById('mdpress-leaves');
  var section = function() { return document.getElementById('main-content'); };
  var ui = {}, hooks = {};
  var wanted = false, resting = false, active = false;
  var spread = 0, count = 1, columns = 1;   // the spread shown, how many, and their pages
  var column = 0, step = 0, tall = 0, line = 0;
  var place = null;                         // the text at the top of the spread the reader turned to
  var destination = null, landing = null;   // the words the reader jumped to and where they came into view
  var frame = null, measured = '', waiting = 0, resumes = 0;
  var followed = false, moved = 0, put = -1, following = 0; // whether place is where the reader is
  var written = false;                      // whether text was edited since the pages were divided
  var afresh = false;                       // whether the section is to be shown from its start
  var held = false;                         // whether the first page waits for the rest of its chapter
  var opened = null;                        // the passage being edited that is kept whole, and its page
  var beside = null;                        // the diagram being edited, once its code has its place
  var pin = null, kept = null;              // where the open pages begin in a rebuilt book, and that before it was
  var opener = null, ahead = null;          // the section opened by itself, and how far into it the open pages are
  var lastBefore = null;                    // the last section before others came in

  var editing = '.mdpress-inline-edit, .mdpress-title-field, [contenteditable="true"]';
  var source = '.mdpress-chapter-source';   // the whole chapter as Markdown
  var passages = 'p, li, pre, td, th, dt, dd, figcaption, h1, h2, h3, h4, h5, h6';
  var isHeading = function(el) { return /^H[1-6]$/.test(el.tagName); };

  // ---- Whether two pages fit ----

  // A page narrower than this many characters breaks its lines too often, and
  // one with fewer lines than this is turned before it is read.
  // Text the reader has made larger keeps the two pages it had, down to
  // smallest characters in a line.
  var narrowest = 23, fewest = 11, smallest = 16;

  // The room of the header above the text. In focus reading it has none.
  function headerHeight() {
    var header = document.querySelector('.page-header');
    return !header || root.matches('.focus-reading:not(.focus-panel)') ? 0 : header.offsetHeight;
  }
  function room() {
    var style = getComputedStyle(section()), size = parseFloat(style.fontSize);
    var panel = document.getElementById('reader-panel');
    var beside = panel && panel.parentNode === body && !panel.hidden && getComputedStyle(panel).position !== 'fixed' ? panel.offsetWidth : 0;
    var width = main.clientWidth - beside;
    var height = root.clientHeight - headerHeight();
    var margin = Math.round(Math.max(36, Math.min(64, width * .04)));
    var ideographs = /^(zh|ja|ko)/i.test(root.lang);
    // The line length the reader chose, in Chinese characters. Latin letters
    // are narrower, and a line of them is comfortable at a smaller width.
    var look = getComputedStyle(root), scale = parseFloat(look.getPropertyValue('--text-scale')) || 1;
    var chosen = parseFloat(look.getPropertyValue('--reader-measure'));
    var longest = ideographs ? chosen || Math.floor(44 / scale + .01) : (chosen || 48 / scale) * .78;
    // A whole number of characters, so that full lines need no filling out.
    var most = Math.min(longest, (width / 2 - 2 * margin) / size), characters = Math.floor(most);
    var leading = Math.round(parseFloat(style.lineHeight) || size * 1.75);
    var top = Math.round(Math.max(28, Math.min(56, height * .05))), bottom = 56;
    var lines = Math.floor((height - top - bottom) / leading);
    return {
      fits: Math.floor(most * scale + .01) >= narrowest && characters >= smallest && (height - top - bottom) / leading * scale >= fewest,
      width: width, height: height, margin: margin, top: top,
      column: Math.floor(characters * size), line: leading, tall: lines * leading
    };
  }

  // ---- Dividing the chapter into pages ----

  var aside = '.page-nav, .page-foot, .mdpress-selection-backdrop, .reader-bookmark-slot, script, style, template, [hidden]';
  function blocksOf(section) {
    // Measured in one long column, every figure is in its own place.
    var elsewhere = content.classList.contains('page-measure') ? '.page-room' : '.page-afloat';
    return Array.from(section ? section.children : content.querySelectorAll(':scope > .content > *')).filter(function(el) {
      return !el.matches(aside + ', ' + elsewhere) && el.getClientRects().length;
    });
  }
  // Whether a block is the title of a section that follows another.
  function opensSection(el) {
    return el.tagName === 'H1' && !!el.parentNode.previousElementSibling && !!el.parentNode.parentNode && el.parentNode.parentNode === content;
  }
  // The lines a block's margin below has to hold for the one that follows: the
  // larger of two margins that meet counts. A section's own do not meet it.
  var picture = 'p:has(> img:only-child, > a:only-child > img:only-child)';
  function linesAbove(el) { return el.matches('p:not(' + picture + '), ul, ol, dl') || opensSection(el) ? 0 : 1; }
  // A list follows the sentence that leads up to it at once, and a line stays
  // free below it. Half a line on both sides would have the pages out of level.
  function isList(el) { return el.matches('ul, ol, dl'); }
  function linesBetween(el, next) { return isList(el) && !opensSection(next) ? 1 : linesAbove(next); }
  // A section goes to the next page with all that stands beside its title.
  function pageStarter(el) { return opensSection(el) ? el.parentNode : el; }

  // The dividing line is halfway across the gap between columns. A match
  // or caret near the end of a line still belongs to the page it is on.
  function pageAt(rect) {
    var box = content.getBoundingClientRect();
    var pitch = step / 2;
    return Math.floor((rect.left - box.left + content.scrollLeft + (pitch - column) / 2) / pitch);
  }
  function firstBox(el) { return el.getClientRects()[0] || el.getBoundingClientRect(); }
  function lastBox(el) {
    var boxes = el.getClientRects();
    return boxes[boxes.length - 1] || el.getBoundingClientRect();
  }

  // Facing pages have their lines at the same heights when everything on them
  // is a whole number of lines tall. Text is; what is not gets the difference
  // as space below it. This is measured in one long column.
  var running = 'p:not(:has(> img, > a > img, .katex-display)), ul, ol, dl, h2, h3, h4, h5, h6';
  // Safari follows the rule for single lines only from three lines on.
  var safari = window.CSS && CSS.supports('font', '-apple-system-body'), divisible = safari ? 5.5 : 3.5;
  var short = 'li, dd, li > p, blockquote > p';
  // Safari keeps the space it left at the foot of a page in a paragraph that
  // went on over it, also in one long column, until the text is laid out anew.
  // What has the focus would lose it.
  function layAnew() {
    if (!safari || content.contains(document.activeElement)) return;
    content.style.display = 'none';
    void content.offsetHeight;
    content.style.removeProperty('display');
    if (!content.getAttribute('style')) content.removeAttribute('style');
  }
  // Any block but text can have a caption, below it or above.
  function isFigure(el) { return !!el && !el.matches(running + ', h1, hr'); }
  // While editing, a box stands around a drawing.
  var drawings = '.mermaid, .mermaid-diagram, .plantuml-diagram';
  drawings += ', figure, div[data-mdpress-inline]:has(> :is(' + drawings + ', .mdpress-diagram-edit))';
  function isDrawing(el) {
    return el.matches(drawings) || el.matches('p') && !!el.querySelector('img, svg');
  }
  // The space a block takes: a whole number of lines. A little of it stays free
  // below what is no text, and below a title, which closely set lines leave less.
  function linesOf(el, height) { return Math.ceil((height + (el.matches(running) ? -1 : line * (el.tagName === 'H1' ? .3 : .4))) / line) * line; }

  function setPad(el, next, height) {
    var pad = Math.max(0, linesOf(el, height) - height);
    if ((pad || isList(el)) && next && !isHeading(el)) pad += linesBetween(el, next) * line;
    el.style.setProperty('--page-pad', pad.toFixed(2) + 'px');
  }
  // Draws a picture smaller, by a height for the drawing itself.
  function shrink(el, next, height) {
    el.style.setProperty('--page-shrink', height.toFixed(2) + 'px');
    setPad(el, next, el.getBoundingClientRect().height);
  }

  // An image that has not arrived is as large as it will be. Otherwise the
  // chapter would be divided anew when a turn brings it into view. The largest
  // height is that in pages.css.
  function sizePictures() {
    content.querySelectorAll('img').forEach(function(img) {
      if (img.closest('table') || img.matches('p > a:not(:only-child) > img')) return;
      var width = img.getAttribute('width') || '', height = img.getAttribute('height') || '';
      var ratio = /^\d+$/.test(width) && /^\d+$/.test(height) ? [0, width, height] : /([\d.]+) \/ ([\d.]+)/.exec(img.style.aspectRatio);
      if (/^\d+$/.test(width)) width += 'px';
      width = img.style.width || width;
      if (!ratio || !(ratio[2] > 0) || !/^[\d.]+(px|%)$/.test(width)) return;
      img.style.setProperty('--page-wide', 'min(' + width + ', 100%, var(--page-shrink, var(--page-tall) * .75) * ' + (ratio[1] / ratio[2]).toFixed(4) + ')');
    });
  }
  // The images of the next pages are there before the reader is, also those
  // whose size is not known: what they move is not in view then.
  var fetching = 0;
  function fetchAhead() {
    clearTimeout(fetching);
    fetching = setTimeout(function() {
      if (!active) return;
      content.querySelectorAll('img[loading="lazy"]').forEach(function(img) {
        var page = pageAt(img.getBoundingClientRect()) - spread * 2;
        if (page >= 0 && page < 6) img.loading = 'eager';
      });
    }, 60);
  }

  // A figure or table stands on one page with its caption and the short
  // paragraph that leads up to it. tied has the blocks that stay with the next
  // one. together has the figures that go on one page with their caption, and
  // the space it takes below them: only what is longer than a page is divided.
  // loose has those that leave no room for the text before them.
  var tied = new Set(), together = new Map(), loose = new Set();
  function holds(el) { return isHeading(el) || tied.has(el); }
  function tieFigures(blocks, heights) {
    tied.clear();
    together.clear();
    loose.clear();
    var above = new Set();
    blocks.forEach(function(el, i) {
      if (!el.matches('p.caption')) return;
      var heads = !(isFigure(blocks[i - 1]) && !above.has(blocks[i - 1])) && isFigure(blocks[i + 1]);
      if (heads) above.add(blocks[i + 1]);
      el.classList.toggle('page-above', heads);
    });
    blocks.forEach(function(el, i) {
      if (!isFigure(el)) return;
      var near = function(at) { return blocks[at] && blocks[at].parentNode === el.parentNode ? blocks[at] : null; };
      var first = i, last = i, next = near(i + 1), before;
      if (above.has(el)) tied.add(blocks[first = i - 1]);
      else if (next && next.matches('p.caption')) last = i + 1;
      var captioned = first < last || !!el.querySelector('figcaption, caption'), group = first;
      before = near(first - 1);
      if (before && before.matches('p:not(.caption)') && before.matches(running) && heights[first - 1] < line * 5.5 &&
          (captioned || (isDrawing(el) || el.matches('table, .table-scroll')) && /[:：]\s*$/.test(before.textContent))) tied.add(blocks[--first]);
      if (!captioned) return;
      while (near(first - 1) && isHeading(blocks[first - 1])) first--;
      var sizeFrom = function(from) {
        for (var size = 0, at = from; at <= last; at++) {
          size += linesOf(blocks[at], heights[at]) + (at > from && !isHeading(blocks[at - 1]) ? linesAbove(blocks[at]) * line : 0) + (blocks[at].tagName === 'H1' ? 2 * line : 0);
        }
        return size;
      };
      var size = sizeFrom(first);
      // Without room for all of it, the caption comes before the text.
      if (size > tall + 1 && tied.has(blocks[group - 1]) && sizeFrom(group) <= tall + 1) {
        tied.delete(blocks[group - 1]);
        loose.add(el);
        size = sizeFrom(group);
      }
      var over = Math.ceil((size - tall) / line - .01) * line;
      if (over > 0) {
        // A picture can be drawn a little smaller to leave room for the text.
        var art = isDrawing(el) && el.querySelector('img, svg'), drawn = art ? art.getBoundingClientRect().height : 0;
        if (drawn - over < drawn * .6 || !drawn) return;
        shrink(el, blocks[i + 1], drawn - over);
      }
      el.classList.add('page-whole');
      if (last > i) tied.add(el);
      together.set(el, last > i ? linesOf(next, heights[last]) : 0);
    });
  }

  // ---- Figures that let the text go on ----

  // A figure too tall for the rest of its page leaves a hole there. As in a
  // printed book the text after it then fills the page, and the figure stands
  // at the next place that has room: on the facing page, or the one after. It
  // has a caption to be found by, stays in its section and never comes before
  // the text that leads up to it. In the document nothing moves: an empty
  // block keeps the place free, and the figure is only drawn there.
  var afloat = [], pointing = /[上下][图表]|\b(above|below|following|previous|next) (figure|table|diagram)|\b(figure|table|diagram) (above|below)/i;
  function sum(el) { return Array.from(el.getClientRects()).reduce(function(all, box) { return all + box.height; }, 0); }
  // Returns the block that is first to be looked at again, or -1.
  function setAfloat(blocks, moved, at, hole, facing, enough) {
    var el = blocks[at], group = [el], first = at, last = at;
    if (el.matches('.page-room')) return -1;
    if (blocks[at - 1] && blocks[at - 1].matches('p.caption.page-above')) { group.unshift(blocks[at - 1]); first--; }
    else if (tied.has(el)) group.push(blocks[++last]);
    // A lead of one heading needs text to follow it.
    var lead = first > moved ? blocks[first - 1] : null, left = hole;
    if (lead) left -= lastBox(lead).bottom - firstBox(blocks[moved]).top + line;
    if (left < 0) return -1;
    var end = last, spare = left, split = false, passed = false;
    var space = lastBox(blocks[last]).bottom - firstBox(blocks[first]).top;
    for (var i = last + 1; i < blocks.length && i < last + 9; i++) {
      var next = blocks[i], height = sum(next);
      if (!height || pin && next === pin.starter || next.parentNode !== el.parentNode) break;
      // Where much would stay empty the text of one more subsection goes on.
      if (!passed && /^H[3-6]$/.test(next.tagName) && spare > tall * (facing ? .2 : .35) && left >= height + line * 3) {
        left -= height + line;
        passed = true;
        continue;
      }
      if (!next.matches('p:not(.caption), ul, ol, dl') || !next.matches(running) || tied.has(next) || pointing.test(next.textContent)) break;
      if (height <= left + 1) {
        spare = left -= height + (isList(next) ? line : 0);
        end = i;
        continue;
      }
      split = !next.classList.contains('page-whole') && left >= line * 2 && height - left + space + 2 * line <= tall;
      if (split) { spare = 0; end = i; }
      break;
    }
    // What leads up to a block stays with it.
    while (!split && end > last && (isHeading(blocks[end]) || /[:：]\s*$/.test(blocks[end].textContent))) end--;
    if (spare > enough || end === last && (!lead || isHeading(lead))) return -1;
    // All is measured before anything changes: every look after a change has
    // the browser lay out the chapter again.
    var tallest = group.reduce(function(all, part) { return all + part.getBoundingClientRect().height; }, line * .45 * (group.length - 1));
    var ending = sum(blocks[end]);
    if (lead) tied.delete(lead);
    pageStarter(blocks[moved]).classList.remove('page-start');
    group.forEach(function(part) { part.classList.remove('page-start'); });
    if (end === last) return moved;
    var room = document.createElement('div');
    room.className = 'page-room page-whole';
    room.setAttribute('aria-hidden', 'true');
    afloat.push({ room: room, group: group });
    var after = blocks[end + 1];
    if (after && after.parentNode === el.parentNode) after.before(room);
    else blocks[end].after(room);
    group.forEach(function(part) { tied.delete(part); part.classList.add('page-afloat'); });
    room.style.height = tallest.toFixed(2) + 'px';
    setPad(room, after, tallest);
    if (isList(blocks[end])) setPad(blocks[end], room, ending);
    together.set(room, 0);
    blocks.splice(end + 1, 0, room);
    blocks.splice(first, group.length);
    return Math.min(moved, first);
  }
  // Whether the words in a drawing can be read at this height.
  function legible(el, height) {
    var art = el.querySelector('svg[viewBox]'), word = art && art.querySelector('text, foreignObject *');
    return !word || parseFloat(getComputedStyle(word).fontSize) * height / art.viewBox.baseVal.height >= 10;
  }
  // Draws the figures and their captions where their places are kept.
  function placeAfloat() {
    if (!afloat.length) return;
    var heights = afloat.map(function(it) { return it.group.map(function(part) { return part.getBoundingClientRect().height; }); });
    afloat.forEach(function(it, i) {
      if (!it.group.length) return;
      var all = heights[i].reduce(function(sum, height) { return sum + height + line * .45; }, -line * .45);
      if (Math.abs(all - parseFloat(it.room.style.height)) > .5) it.room.style.height = all.toFixed(2) + 'px';
    });
    var origin = content.getBoundingClientRect(), scrolled = content.scrollLeft;
    var boxes = afloat.map(function(it) { return it.room.getBoundingClientRect(); });
    afloat.forEach(function(it, i) {
      var top = boxes[i].top - origin.top;
      it.group.forEach(function(part, at) {
        part.style.setProperty('--page-x', (boxes[i].left - origin.left + scrolled).toFixed(2) + 'px');
        part.style.setProperty('--page-y', top.toFixed(2) + 'px');
        top += heights[i][at] + line * .45;
      });
    });
  }
  function land(it) {
    it.room.remove();
    it.group.forEach(function(part) {
      part.classList.remove('page-afloat');
      part.style.removeProperty('--page-x');
      part.style.removeProperty('--page-y');
    });
  }
  function dropAfloat() {
    afloat.forEach(land);
    afloat = [];
  }

  function resetRow(row) {
    row.classList.remove('page-row');
    row.style.removeProperty('--page-row');
    if (!row.className) row.removeAttribute('class');
    if (!row.getAttribute('style')) row.removeAttribute('style');
  }
  function moveRow(row, room) {
    row.classList.add('page-row');
    row.style.setProperty('--page-row', room.toFixed(2) + 'px');
  }
  // Takes each row of a table that would end on the page after the one it
  // starts on there as a whole. Moving one moves all below it, which is worked
  // out here: a long table has many, and laying it out for each takes long.
  function moveRows(el) {
    var origin = content.getBoundingClientRect().top, down = 0, moved = false;
    var rows = Array.from(el.querySelectorAll('tr'), function(row) {
      var boxes = Array.from(row.getClientRects()), height = boxes.reduce(function(sum, box) { return sum + box.height; }, 0);
      return { row: row, height: height, top: boxes.length ? pageAt(boxes[0]) * tall + boxes[0].top - origin : 0 };
    });
    rows.forEach(function(it) {
      if (!it.height || it.row.classList.contains('page-row')) return;
      var room = tall - (it.top + down) % tall;
      if (room < 1 || it.height <= room + 1 || it.height > tall * .4) return;
      moveRow(it.row, room);
      down += room;
      moved = true;
    });
    return moved;
  }

  function settleHeights(blocks) {
    blocks.forEach(function(el) { if (el.style.getPropertyValue('--page-shrink')) el.style.removeProperty('--page-shrink'); });
    var heights = blocks.map(function(el) { return el.getBoundingClientRect().height; });
    // A table too wide for the page has smaller type, and only when that is
    // not enough does it break its words.
    var tables = Array.from(content.querySelectorAll('.table-scroll')), wide = tables;
    tables.forEach(function(el) { el.classList.remove('page-narrow', 'page-narrowest', 'page-broken'); });
    content.querySelectorAll('.page-row').forEach(resetRow);
    ['page-narrow', 'page-narrowest', 'page-broken'].forEach(function(narrow) {
      wide = wide.filter(function(el) { return el.scrollWidth > el.clientWidth + 1; });
      wide.forEach(function(el) { el.classList.add(narrow); });
    });
    // Code that stays on one page shows which of its lines go on below.
    var code = blocks.filter(function(el, i) { return el.matches('pre, .code-wrapper') && heights[i] < tall * .5; });
    blocks.forEach(function(el) { el.classList.toggle('page-hang', code.includes(el)); });
    if (code.length || tables.some(function(el) { return el.classList.contains('page-narrow'); })) {
      blocks.forEach(function(el, i) { heights[i] = el.getBoundingClientRect().height; });
    }
    // What has fewer lines cannot be divided without leaving one alone.
    var items = Array.from(content.querySelectorAll(short)), sizes = items.map(function(el) { return el.getBoundingClientRect().height; });
    items.forEach(function(el, i) { el.classList.toggle('page-whole', sizes[i] < line * divisible); });
    content.querySelectorAll(':scope > .page-start').forEach(function(el) { el.classList.remove('page-start'); });
    blocks.forEach(function(el, i) {
      var text = el.matches(running);
      setPad(el, blocks[i + 1], heights[i]);
      el.classList.remove('page-start', 'page-split', 'page-near');
      // Short blocks stay whole. A long one may go on over the page.
      el.classList.toggle('page-whole', !text && heights[i] < tall * .5 || text && heights[i] < line * divisible && !el.matches('ul, ol, dl'));
    });
    tieFigures(blocks, heights);
    return heights;
  }

  // The browser fills the pages and keeps to the rules for where one may end:
  // never after a heading, and no single line of a paragraph alone. Two things
  // are left to do. Not every browser keeps headings with their text, and none
  // knows what belongs to a figure. And a block that does not fit moves to the
  // next page and can leave a hole: a picture is then drawn a little smaller,
  // and a table or code without a caption goes on over the page instead.
  // Every change has the browser lay out all that follows. In a long chapter
  // that took seconds, so what is still far off waits outside the page.
  function settleBreaks(blocks) {
    var ahead = 12, shown = Math.min(blocks.length, 48);
    blocks.slice(shown).forEach(function(el) { el.classList.add('page-later'); });
    for (var changes = 0, at = 0, most = Math.max(24, blocks.length); changes < most; changes++) {
      var origin = content.getBoundingClientRect().top;
      var next = -1;
      for (var i = Math.max(1, at); i < blocks.length; i++) {
        if (shown < blocks.length && i >= shown - ahead) {
          for (var until = Math.min(blocks.length, shown + 48); shown < until; shown++) blocks[shown].classList.remove('page-later');
        }
        var before = lastBox(blocks[i - 1]);
        // A block divided between pages does not fill the first of them to the
        // last line, so what is left of it needs another space below.
        var rest = blocks[i - 1].getClientRects().length > 1 ? (before.bottom - origin) % line : 0;
        if (rest > .5 && rest < line - .5) {
          repad(blocks[i - 1], line - rest + linesBetween(blocks[i - 1], blocks[i]) * line);
        } else if (blocks[i - 1].getClientRects().length > 1 && !blocks[i - 1].matches(running)) {
          repad(blocks[i - 1], opensSection(blocks[i]) ? 0 : line);
        }
        // Not every browser keeps two lines of a paragraph together.
        var parts = blocks[i].getClientRects();
        if (parts.length > 1 && blocks[i].matches('p:not(.page-start)') && parts[0].height < line * 5.5 &&
            (parts[0].height < line * 1.5 || parts[parts.length - 1].height < line * 1.5)) {
          blocks[i].classList.add('page-start');
          next = i;
          break;
        }
        if (parts.length > 1 && blocks[i].matches('ul, ol')) {
          var torn = Array.from(blocks[i].querySelectorAll('li:not(.page-whole)')).filter(function(item) {
            var boxes = item.getClientRects();
            return boxes.length > 1 && Array.from(boxes).reduce(function(sum, box) { return sum + box.height; }, 0) < tall * .5 &&
              (boxes[0].height < line * 1.5 || boxes[boxes.length - 1].height < line * 1.5);
          })[0];
          if (torn) { torn.classList.add('page-whole'); next = i; break; }
        }
        if (safari && parts.length > 1 && blocks[i].matches('table, .table-scroll, div') && moveRows(blocks[i])) { next = i; break; }
        var box = firstBox(blocks[i]);
        if (pageAt(box) <= pageAt(before)) continue;
        if (pin && blocks[i] === pin.starter) {
          if (safari && before.bottom - origin > tall - line * .5) repad(blocks[i - 1], 0);
          evenOut(lastBox(blocks[i - 1]));
          continue;
        }
        // The caption of a divided table takes the last row along.
        if (blocks[i].matches('p.caption') && blocks[i - 1].classList.contains('page-split')) {
          var rows = blocks[i - 1].querySelectorAll('tr'), row = rows[rows.length - 1];
          if (rows.length > 2 && !row.classList.contains('page-row')) {
            moveRow(row, origin + tall - lastBox(row).top);
            next = i - 1;
            break;
          }
        }
        // Safari takes the space below a full page over to the next one, and a
        // block that starts a page then leaves that one empty.
        if (safari && before.bottom - origin > tall - line * .5) repad(blocks[i - 1], 0);
        // Safari keeps the space above a block that starts a page by itself.
        var low = box.top - origin;
        if (low > line * .5 && low < line * 1.5 && !opensSection(blocks[i]) && !blocks[i].classList.contains('page-start')) {
          blocks[i].classList.add('page-start');
          next = i;
          break;
        }
        if (opensSection(blocks[i]) && !pageStarter(blocks[i]).classList.contains('page-start')) {
          pageStarter(blocks[i]).classList.add('page-start');
          next = i;
          break;
        }
        if (holds(blocks[i - 1]) && !pageStarter(blocks[i - 1]).classList.contains('page-start') && before.top - origin > line) {
          var first = i - 1;
          while (first > 0 && holds(blocks[first - 1]) && pageAt(firstBox(blocks[first - 1])) === pageAt(before)) first--;
          if (firstBox(blocks[first]).top - origin > line) { pageStarter(blocks[first]).classList.add('page-start'); next = first; break; }
        }
        // The headings and the text that moved along with the block.
        var moved = i, block = i;
        while (block < blocks.length - 1 && holds(blocks[block]) && !together.has(blocks[block])) block++;
        var hole = origin + tall - before.bottom;
        // The facing page is in view, so little is lost by letting a figure go
        // there. One that goes over the page has to be turned to.
        var facing = pageAt(before) % 2 === 0;
        if (hole < tall * (facing ? .12 : .2)) continue;
        var el = blocks[block], head = firstBox(el).top - firstBox(blocks[moved]).top + line;
        var space = hole - head - (together.get(el) || 0), height = el.getBoundingClientRect().height;
        // A table with a caption is divided when more than half a page would
        // stay empty: between facing pages all of it is still in view.
        // A tall drawing is not marked as whole, but no browser divides it.
        var drawing = isDrawing(el), fits = drawing && space >= line * 5 ? space / height : 0;
        // Drawn a little smaller it still fits. More than that makes its text
        // hard to read, so the text after it fills the page first.
        if (together.has(el) && !el.dataset.pageSettled && !(fits >= .8 && hole >= tall * .3)) {
          var total = blocks.length, from = setAfloat(blocks, moved, block, hole, facing, tall * (fits >= .6 && legible(el, space) ? .3 : drawing ? 1 : facing ? .5 : .7));
          if (from >= 0) { shown -= total - blocks.length; next = from; break; }
        }
        if (hole < tall * .3) continue;
        if (!drawing && !el.classList.contains('page-whole') || el.dataset.pageSettled) continue;
        el.dataset.pageSettled = '';
        if (fits >= .6) shrink(el, blocks[block + 1], Math.floor((space - line * 1.5) / line) * line);
        else if (!drawing && (!together.has(el) || (loose.has(el) || el.matches('table, .table-scroll')) && hole > tall * (loose.has(el) || facing ? .5 : .7)) && space >= line * 5) {
          el.classList.replace('page-whole', 'page-split');
          tied.delete(el);
        }
        else continue;
        pageStarter(blocks[moved]).classList.remove('page-start');
        next = moved;
        break;
      }
      if (next < 0) break;
      at = Math.max(0, next - 1);
    }
    blocks.forEach(function(el) {
      delete el.dataset.pageSettled;
      el.classList.remove('page-later');
      if (!el.className) el.removeAttribute('class');
    });
  }

  // ---- A book rebuilt while it is read ----

  // Text that is added or removed further up divides all pages after it anew,
  // and would take the open ones from under the reader's eyes. They stay as
  // they are, and so does what follows: the text before them ends short of
  // them, on a page that is not in view. Turning back to it divides the
  // chapter as the site has it.
  function flows(el) { return !el.matches('.page-afloat'); }
  // Where the open pages begin: a block, how far down its page it starts, and
  // how many pages before the open ones that is.
  function whereOpen() {
    var blocks = everyBlock(), from = spread * 2, origin = content.getBoundingClientRect().top;
    var at = blocks.findIndex(function(el) { return flows(el) && pageAt(lastBox(el)) >= from; });
    if (at < 0) return null;
    // A figure from further up can be drawn on the open pages.
    afloat.forEach(function(it) {
      if (it.group.length && pageAt(firstBox(it.room)) >= from) at = Math.min(at, blocks.indexOf(it.group[0]));
    });
    var box = blocks[at] && startBox(blocks, at);
    return box && { blocks: blocks, at: at, page: pageAt(box) % 2, top: box.top - origin, back: from - pageAt(box), first: spread === 0 && !(hooks.lacksStart && hooks.lacksStart()) };
  }
  // A section chosen in the menu starts the pages it is read on. It is shown
  // before the rest of its chapter is laid out, and stays there when that comes
  // in around it. Turning back from it divides the chapter as the site has it.
  function pinOpener() {
    if (opener && !opener.isConnected) opener = null;
    content.classList.toggle('page-within', !!opener && !opener.previousElementSibling);
    var block = opener && opener.previousElementSibling && blocksOf(opener)[0];
    return block ? { block: block, section: opener, page: 0, top: 0, spread: 0, spot: { block: block, index: 0, offset: 0 } } : null;
  }
  function everyBlock() {
    return Array.from(content.querySelectorAll(':scope > .content > *')).filter(function(el) {
      return !el.matches(aside + ', .page-room') && el.getClientRects().length;
    });
  }
  // A figure that the text goes past begins where that text does.
  function startOfText(blocks, at) {
    while (at < blocks.length && !flows(blocks[at])) at++;
    return blocks[at] || null;
  }
  function startBox(blocks, at) {
    var el = startOfText(blocks, at);
    return el ? firstBox(el) : null;
  }
  // The block in the rebuilt text. One that was changed itself is found by the
  // first after it that was not.
  function sameBlock(from, blocks) {
    for (var i = from.at; i < from.blocks.length; i++) {
      var at = blocks.indexOf(from.blocks[i]);
      if (at >= 0) return blocks[Math.max(0, at - (i - from.at))];
    }
    return null;
  }
  // Whether the open pages begin where they did.
  function inPlace(from) {
    var blocks = everyBlock(), at = blocks.indexOf(from.block), box = at < 0 ? null : startBox(blocks, at);
    return !!box && pageAt(box) % 2 === from.page && Math.abs(box.top - content.getBoundingClientRect().top - from.top) < line * .5;
  }
  function emptyRoom(before, like) {
    var room = document.createElement(like && like.tagName === 'P' ? 'p' : 'div');
    room.className = 'page-room page-start';
    room.setAttribute('aria-hidden', 'true');
    // Between two sections it goes to the end of the first.
    if (before.parentNode === content) before.previousElementSibling.append(room); else before.before(room);
    afloat.push({ room: room, group: [] });
    return room;
  }
  // Has the pinned block start a page, or stand as far down it as it did.
  function setPin(blocks) {
    var at = blocks.indexOf(pin.block), starter = pin.section || pageStarter(pin.block);
    if (at < 1) { pin = null; return; }
    pin.empty = null;
    pin.starter = pin.block;
    if (pin.top < line * .5) { starter.classList.add('page-start'); return; }
    var room = pin.starter = emptyRoom(pin.block, pin.block.previousElementSibling);
    room.style.height = pin.top.toFixed(2) + 'px';
    var off = firstBox(pin.block).top - lastBox(room).bottom;
    if (off > 0 && off <= pin.top) room.style.height = Math.max(.05, pin.top - off).toFixed(2) + 'px';
    blocks.splice(at, 0, room);
  }
  // A left page stays a left page: where needed one before it is empty.
  function evenOut(before) {
    var needs = (pageAt(before) + 1) % 2 !== pin.page;
    if (needs === !!pin.empty) return;
    if (needs) {
      pin.empty = emptyRoom(pin.section || pageStarter(pin.starter));
      // Safari gives a page to what has a height only.
      pin.empty.style.height = line + 'px';
      return;
    }
    var empty = pin.empty;
    pin.empty = null;
    empty.remove();
    afloat = afloat.filter(function(it) { return it.room !== empty; });
  }
  // Divides the chapter as it is on the site, before a page is shown that the
  // open ones were kept apart from.
  function unpin() {
    var top = pin.spot && find(pin.spot);
    pin = opener = null;
    layout(true);
    return top;
  }

  // Headings and captions are drawn a little nearer to what they belong to,
  // unless they start a page: that would show at the foot of the one before.
  function bringNear(blocks) {
    var top = content.getBoundingClientRect().top;
    blocks.filter(function(el) {
      return (el.matches('p.caption') || isHeading(el) && el.tagName !== 'H1') && firstBox(el).top - top > line * .5;
    }).forEach(function(el) { el.classList.add('page-near'); });
  }
  // Setting even the same space has the page laid out again.
  function repad(el, space) {
    space = space.toFixed(2) + 'px';
    if (el.style.getPropertyValue('--page-pad') !== space) el.style.setProperty('--page-pad', space);
  }

  function clear() {
    dropAfloat();
    content.querySelectorAll('.page-row').forEach(resetRow);
    content.querySelectorAll('.page-start, .page-split, .page-whole, .page-narrow, .page-hang, .page-above, .page-near, [style*="--page-"]').forEach(function(el) {
      el.classList.remove('page-start', 'page-split', 'page-whole', 'page-narrow', 'page-narrowest', 'page-broken', 'page-hang', 'page-above', 'page-near');
      el.style.removeProperty('--page-pad');
      el.style.removeProperty('--page-shrink');
      el.style.removeProperty('--page-wide');
      if (!el.className) el.removeAttribute('class');
      if (!el.getAttribute('style')) el.removeAttribute('style');
    });
  }

  // Even a resize too small to gain a character or a line moves the
  // middle of the spread and the page numbers.
  function sizeFrame(space) {
    root.style.setProperty('--page-top', space.top + 'px');
    root.style.setProperty('--page-room', space.height + 'px');
  }

  function layout(replaced) {
    if (!content || !main || !body) return;
    if (!replaced) onScroll();
    var fits = wanted && !resting;
    var space = fits ? room() : null;
    if (hooks.fits) hooks.fits(wanted ? !!space && space.fits || resting : room().fits);
    if (!fits || !space.fits) { leave(); return; }
    var entering = !active, resized = space.column !== column || space.tall !== tall || space.line !== line;
    var anew = afresh, from = kept;
    kept = null;
    if (from) { pin = from; opener = null; }
    if (entering || resized || anew) pin = from = null;
    afresh = false;
    if (entering) {
      if (!followed) remember();
      if (!place) anew = true;
      active = true;
      root.classList.add('two-pages');
      // The header may change its height with the layout.
      space = room();
    }
    column = space.column;
    line = space.line;
    tall = space.tall;
    step = 2 * (column + 2 * space.margin);
    sizeFrame(space);
    [['--page-column', column], ['--page-gap', 2 * space.margin], ['--page-tall', tall], ['--page-line', line]]
      .forEach(function(name) { root.style.setProperty(name[0], name[1] + 'px'); });
    var spot = place;
    opened = null;
    var again = pin, into = anew ? null : ahead;
    ahead = null;
    pin = pinOpener();
    divide();
    if (from) from.block = sameBlock(from, everyBlock());
    // The pages of the site, if they leave the open ones where they are.
    // The first ones stay the first anyway.
    if (!opener && again && !again.first && again.block && again.block.isConnected && !inPlace(again)) {
      pin = again;
      divide();
    }
    if (pin && pin.section) pin.spread = startOf(pin.section);
    var held = from || (pin && !pin.section ? pin : null), target = null, jump = currentDestination();
    if (held) {
      var blocks = everyBlock(), at = blocks.indexOf(held.block), start = at < 0 ? null : startOfText(blocks, at);
      // One that became shorter may no longer reach the open pages.
      if (start) held.spread = Math.floor(Math.min(pageAt(firstBox(start)) + held.back, pageAt(lastBox(start))) / 2);
      if (from && (start || from.first)) target = from.first ? 0 : from.spread;
    }
    if (opener && into !== null) target = startOf(opener) + into;
    var stays = target !== null;
    if (!stays) {
      if (jump) mdpress.revealInline(jump);
      var words = jump || spot && find(spot);
      target = words ? spreadAt(words) : anew ? startOf(section()) : Math.min(spread, count - 1);
    }
    show(target);
    if (jump || stays) remember();
    if (pin && from) pin.spot = place;
    placeCode(true);
    if (entering) document.dispatchEvent(new Event('mdpress-pages'));
  }

  function divide() {
    content.classList.add('page-measure');
    content.classList.remove('page-odd');
    dropAfloat();
    layAnew();
    root.classList.remove('one-page', 'page-next', 'page-full');
    if (mdpress.setPhraseLines) mdpress.setPhraseLines();
    sizePictures();
    var all = blocksOf(), blocks = all.slice(), heights = settleHeights(blocks);
    content.classList.remove('page-measure');
    if (pin) setPin(blocks);
    settleBreaks(blocks);
    bringNear(blocks);
    placeAfloat();
    // What was drawn smaller has another height now. Taken for a change, it
    // would have the pages divided again and again.
    all.forEach(function(el, i) { if (el.style.getPropertyValue('--page-shrink')) heights[i] = el.getBoundingClientRect().height; });
    measured = signature(heights);
    settleEnd(blocks);
    // Safari may divide the text otherwise once something follows it.
    columns = lastPage(blocks) + 1;
    count = Math.ceil(columns / 2);
    // A chapter of one page stands in the middle. The last spread of a longer
    // one has two pages, though the second may be empty.
    root.classList.toggle('one-page', columns === 1 && !content.classList.contains('page-within'));
    content.classList.toggle('page-odd', columns > 1 && columns % 2 === 1);
    watch(all);
  }

  // The last page with text of the chapter on it.
  function lastPage(blocks) {
    var text = blocks[blocks.length - 1];
    return text ? pageAt(lastBox(text)) : 0;
  }
  // The way on to the next chapter follows the text where its last page has
  // room, and does not get a page to itself.
  function settleEnd(blocks) {
    var next = link(1);
    root.classList.add('page-next');
    if (next && pageAt(lastBox(next)) > lastPage(blocks)) root.classList.remove('page-next');
    placeFoot(blocks);
  }
  // The footer is below the last page with text, unless it has more lines than
  // are free there.
  function placeFoot(blocks) {
    var foot = content.querySelector(':scope > .content:last-child > .page-foot'), next = link(1);
    root.style.setProperty('--page-end', lastPage(blocks) * step / 2 + 'px');
    if (!foot || !blocks.length) return;
    var end = next && next.getClientRects().length ? next : blocks[blocks.length - 1];
    root.classList.toggle('page-full', firstBox(foot).top < lastBox(end).bottom);
  }

  function leave() {
    root.removeAttribute('data-pages-wait');
    if (!active) { keepDestination(); return; }
    active = false;
    pin = kept = null;
    var spot = place && find(place), from = spread - startOf(section());
    // One column shows the section being read alone.
    if (spot && !section().contains(spot.startContainer || spot)) spot = null;
    root.classList.remove('two-pages', 'one-page', 'page-next', 'page-full');
    content.classList.remove('page-odd', 'page-measure');
    clear();
    content.scrollLeft = 0;
    if (mdpress.setPhraseLines) mdpress.setPhraseLines();
    if (!keepDestination()) {
      // The line that was at the top of the page is at the top of the window.
      var top = spot && from > 0 ? window.scrollY + spot.getBoundingClientRect().top - headerHeight() - 24 : 0;
      window.scrollTo({ top: Math.max(0, top), behavior: 'instant' });
    }
    settled();
    document.dispatchEvent(new Event('mdpress-pages'));
  }

  function signature(heights) {
    return [column, tall, line].concat(heights.map(Math.round)).join();
  }

  // Pictures, diagrams, fonts and folded code change a block's height later.
  var watched = window.ResizeObserver && new ResizeObserver(function() { later(); });
  function watch(blocks) {
    if (!watched) return;
    watched.disconnect();
    watched.observe(main);
    // The window stays the same size when a late font rewraps the text.
    // Watch the sections rather than each paragraph in a long chapter.
    content.querySelectorAll(':scope > .content').forEach(function(el) { watched.observe(el); });
    blocks.forEach(function(el) { if (el.matches(':not(p, ul, ol, h1, h2, h3, h4, h5, h6), :has(img, svg, details)')) watched.observe(el); });
  }
  // Stop a smooth jump before resizing: the browser can deliver one more
  // frame at the old coordinates. An observer also fires on navigation, when
  // the new heading's scroll to its margin must be allowed to finish.
  function resizing(event) {
    // Successive rotations can arrive as one resize at the original width.
    // The browser may have clamped the window or an inner scroll in between.
    if (event && destination) {
      landing = null;
      checkLanding();
      mdpress.rememberInline(destination);
    }
    if (!active && destination) window.scrollTo({ top: window.scrollY, behavior: 'instant' });
    later();
  }
  function later() {
    if (waiting) return;
    waiting = setTimeout(function() {
      if (!active || changed()) layout();
      waiting = 0;
    }, 16);
  }
  // The observer also answers to what layout itself did.
  function changed() {
    onScroll();
    var space = room();
    if (!space.fits || space.column !== column || space.tall !== tall || space.line !== line ||
        step !== 2 * (column + 2 * space.margin)) return true;
    sizeFrame(space);
    if (content.querySelector(editing)) { keepWriting(); return false; }
    content.classList.add('page-measure');
    layAnew();
    var now = signature(blocksOf().map(function(el) { return el.getBoundingClientRect().height; }));
    content.classList.remove('page-measure');
    content.scrollLeft = spread * step;
    return now !== measured;
  }

  // ---- Writing in the pages ----

  // While a passage is open the text flows on from page to page as it grows,
  // and nothing else moves: the pages are divided anew once it is closed.
  function keepWriting() {
    written = true;
    placeCode();
    // A short passage is kept whole. Once it is too long for the rest of its
    // page it goes on over the page, and does not leave for the next one.
    var whole = content.querySelector(editing);
    whole = whole && whole.closest('.page-whole');
    if (!whole) opened = null;
    else if (!opened || opened.block !== whole) opened = { block: whole, page: pageAt(firstBox(whole)) };
    else if (pageAt(firstBox(whole)) > opened.page) whole.classList.remove('page-whole');
    var blocks = blocksOf(), last = lastPage(blocks);
    placeFoot(blocks);
    if (last + 1 !== columns) {
      columns = last + 1;
      count = Math.ceil(columns / 2);
      if (columns > 1) root.classList.remove('one-page');
      content.classList.toggle('page-odd', columns > 1 && columns % 2 === 1);
      number();
    }
    var caret = caretBox();
    placeAfloat();
    if (!caret) return;
    var to = Math.floor(pageAt(caret) / 2);
    if (to !== spread && to >= 0 && to < count) go(to);
  }
  // A diagram that is edited stays where it is. Its code is laid over the
  // facing page, level with the drawing or as much higher as it needs to be
  // seen whole, and scrolls when it is longer than the page. That is settled
  // once: no line moves as the code grows. Beside a chapter of one page there
  // is only the margin.
  function placeCode(anew) {
    var host = content.querySelector('.mdpress-diagram-edit:not(.is-drawn)'), code = host && host.querySelector(':scope > .cm-editor');
    if (!code) { beside = null; return; }
    if (beside === host && !anew) return;
    beside = host;
    var drawing = host.lastElementChild.getBoundingClientRect(), origin = content.getBoundingClientRect();
    var alone = root.classList.contains('one-page'), page = pageAt(drawing), pitch = step / 2, free = 24;
    var wide = alone ? Math.min(column, (main.clientWidth - column) / 2 - 2 * free) : column;
    host.style.setProperty('--page-beside', Math.floor(wide) + 'px');
    host.style.setProperty('--page-rest', tall + 'px');
    var high = Math.min(tall, Math.max(code.getBoundingClientRect().height + 4 * line, 12 * line));
    var top = Math.max(0, Math.min(drawing.top - origin.top, tall - high));
    var left = alone ? column + free : (page + (page % 2 === 0 ? 1 : -1)) * pitch - content.scrollLeft;
    // A figure the text went past is itself what its code is placed in.
    var within = code.offsetParent, from = within.getBoundingClientRect();
    host.style.setProperty('--page-x', (origin.left + left - from.left + within.scrollLeft).toFixed(2) + 'px');
    host.style.setProperty('--page-y', (origin.top + top - from.top + within.scrollTop).toFixed(2) + 'px');
    host.style.setProperty('--page-rest', tall - top + 'px');
  }
  // Where the text cursor of the open passage is. Without the focus there is
  // none to follow: the reader pressed elsewhere, such as to turn the page.
  function caretBox() {
    if (!document.activeElement || !document.activeElement.closest(editing)) return null;
    var selection = getSelection(), node = selection.focusNode;
    var el = node && (node.nodeType === 1 ? node : node.parentElement);
    if (!el || !content.contains(el) || !el.closest(editing)) return null;
    var range = document.createRange();
    range.setStart(node, selection.focusOffset);
    var box = range.getClientRects()[0];
    // An empty line has no box for a place in it.
    return box || firstBox(node.nodeType === 1 && node.childNodes[selection.focusOffset]?.nodeType === 1 ? node.childNodes[selection.focusOffset] : el);
  }
  // The editor draws the lines of a passage near the screen only, and counts
  // a passage divided between pages as no taller than one of them. The code of
  // a diagram stands beside the text and takes no room in it.
  function tooLong(el) {
    if (el.matches('.mdpress-diagram-edit') || el.querySelectorAll('.cm-line').length < 2) return false;
    var height = Array.from(el.querySelector('.cm-content').children).reduce(function(all, part) {
      return part.matches('.md-block-mermaid') ? all : all + sum(part);
    }, 0);
    return height > tall + 400;
  }

  // ---- The place being read ----

  // Keep the actual range, not the paragraph containing it. A paragraph can
  // span several spreads. Never carry it into replacement text or an editor.
  function currentDestination() {
    if (destination && (destination.collapsed || !section()?.contains(destination.startContainer || destination) ||
        !destination.getClientRects().length)) destination = null;
    return destination;
  }

  function headerEdge() { return document.querySelector('.page-header')?.getBoundingClientRect().bottom || 0; }

  function inWindow(box) {
    return box.bottom > headerEdge() && box.top < root.clientHeight;
  }

  // A deferred layout can run after the reader has scrolled away, but
  // before the browser sends the scroll event. Wait for a smooth jump to
  // reach its words, then distinguish scrolling past them from a resize
  // or a new line break moving them out of sight.
  function checkLanding() {
    if (active || !destination) return;
    var box = firstBox(destination), y = window.scrollY, top = box.top + y;
    if (inWindow(box)) {
      landing = { y: y, top: top, width: window.innerWidth, height: window.innerHeight };
    } else if (landing && Math.abs(landing.y - y) >= 2 && Math.abs(landing.top - top) < 2 &&
               landing.width === window.innerWidth && landing.height === window.innerHeight) release();
  }

  function follow(target) {
    destination = target;
    landing = null;
    if (target && !active) {
      mdpress.revealInline(target);
      checkLanding();
    }
  }

  function release(target) {
    if (destination && (!target || destination === target)) {
      destination = null;
      if (!active) followed = false;
    }
  }

  function keepDestination() {
    var target = currentDestination();
    if (!target) return false;
    mdpress.revealInline(target);
    var box = target.getBoundingClientRect(), top = headerEdge(), height = root.clientHeight;
    if (box.height > height - top - 24) box = firstBox(target);
    if (box.top < top || box.bottom > height - 24) {
      window.scrollBy({ top: box.top - Math.max(top, height * .35), behavior: 'instant' });
    }
    checkLanding();
    settled();
    return true;
  }

  // The first character on the spread, as a passage and an offset into it. It
  // is kept when the reader turns a page, not when the pages are divided
  // anew, so resizing back and forth returns to the same words.
  function remember() {
    var from = active ? spread * 2 : 0;
    var top = active ? 0 : headerHeight() + 8;
    place = null;
    followed = wanted;
    if (!active && window.scrollY < 8) return;
    var blocks = content.querySelectorAll(passages);
    for (var i = 0; i < blocks.length; i++) {
      var boxes = blocks[i].getClientRects();
      if (!boxes.length || blocks[i].closest('.page-nav')) continue;
      var end = boxes[boxes.length - 1];
      if (active ? pageAt(end) < from : end.bottom <= top) continue;
      place = { block: blocks[i], index: i, offset: 0 };
      // Part of the passage is on the page before.
      if (active ? pageAt(boxes[0]) < from : boxes[0].top < top) {
        place.offset = offsetWhere(blocks[i], function(box) { return active ? pageAt(box) >= from : box.bottom > top; });
      }
      return;
    }
  }
  function eachText(block, visit) {
    var walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT), seen = 0;
    while (walker.nextNode()) {
      if (visit(walker.currentNode, seen)) return;
      seen += walker.currentNode.length;
    }
  }
  function offsetWhere(block, reached) {
    var range = document.createRange(), found = 0;
    eachText(block, function(node, seen) {
      if (!node.data.trim()) return false;
      range.selectNodeContents(node);
      var all = range.getClientRects();
      if (!all.length || !reached(all[all.length - 1])) return false;
      var low = 0, high = node.length - 1;
      while (low < high) {
        var middle = (low + high) >> 1;
        range.setStart(node, middle);
        range.setEnd(node, middle + 1);
        var box = range.getBoundingClientRect();
        if (box.width && reached(box)) high = middle; else low = middle + 1;
      }
      found = seen + low;
      return true;
    });
    return found;
  }
  function find(spot) {
    // Rebuilt content has new elements in the same order.
    var block = spot.block.isConnected ? spot.block : content.querySelectorAll(passages)[spot.index];
    if (!block || !block.getClientRects().length) return null;
    if (!spot.offset) return block;
    var range = null;
    eachText(block, function(node, seen) {
      if (spot.offset >= seen + node.length) return false;
      range = document.createRange();
      range.setStart(node, spot.offset - seen);
      range.setEnd(node, spot.offset - seen + 1);
      return true;
    });
    return range && range.getClientRects().length ? range : block;
  }

  // ---- Turning ----

  function spreadAt(target) {
    var box = target.getClientRects ? target.getClientRects()[0] : target;
    return Math.max(0, Math.min(count - 1, Math.floor(pageAt(box || target.getBoundingClientRect()) / 2)));
  }

  // The pages change at once. Moving or fading a whole chapter costs the
  // browser a drawing of it per frame, and a turn is too frequent to wait for.
  function show(to) {
    spread = Math.max(0, Math.min(count - 1, to));
    content.scrollLeft = spread * step;
    number();
    fetchAhead();
    if (!held) root.removeAttribute('data-pages-wait');
  }

  function number() {
    if (!frame) {
      frame = document.createElement('div');
      frame.className = 'page-frame';
      frame.innerHTML = '<span class="page-gutter"></span><span class="page-folio" aria-hidden="true"></span><span class="page-folio" aria-hidden="true"></span>' +
        '<button type="button" class="page-turn" data-turn="-1"></button><button type="button" class="page-turn" data-turn="1"></button>';
      frame.querySelectorAll('.page-turn').forEach(function(button) {
        var forward = button.dataset.turn === '1';
        button.setAttribute('aria-label', (forward ? ui.next : ui.previous) || '');
        button.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="' + (forward ? 'M9 5l7 7-7 7' : 'M15 5l-7 7 7 7') + '"/></svg>';
        button.addEventListener('click', function() { turn(forward ? 1 : -1); });
      });
      body.appendChild(frame);
    }
    var folios = frame.querySelectorAll('.page-folio'), left = spread * 2 + 1;
    // A page has no number until all of its chapter is there.
    var unnumbered = !!hooks.partial && hooks.partial();
    folios[0].textContent = unnumbered || columns === 1 ? '' : left < columns ? left : left + ' / ' + columns;
    folios[1].textContent = !unnumbered && left < columns ? left + 1 + ' / ' + columns : '';
    var turns = frame.querySelectorAll('.page-turn');
    turns[0].hidden = spread === 0 && !link(-1);
    turns[1].hidden = spread === count - 1 && !link(1);
  }

  // The way out of the chapter: back from its first section, on from its last.
  function link(way) {
    return content.querySelector(way < 0 ? ':scope > .content:first-child > .page-nav a.prev' : ':scope > .content:last-child > .page-nav a.next');
  }

  // The first and the last spread with something of a section on them.
  function startOf(el) {
    var first = blocksOf(el)[0];
    return first ? Math.floor(pageAt(firstBox(first)) / 2) : 0;
  }
  function endOf(el) {
    var last = blocksOf(el).pop();
    return last ? Math.floor(pageAt(lastBox(last)) / 2) : 0;
  }

  // turn goes to the next or the previous spread, and past the last or the
  // first one to the neighboring chapter, as the leaves of a book do.
  var enterAtEnd = 0;
  function turn(way) {
    if (!active) return false;
    if (way < 0 && pin && spread === pin.spread) {
      // The text before the open pages now shares a page with them. What was
      // hardly begun there is no way back.
      var top = unpin(), page = top ? pageAt(firstBox(top)) : spread * 2;
      go(Math.max(0, Math.floor(page / 2) - (page % 2 ? 0 : 1)));
      return true;
    }
    if (spread + way >= 0 && spread + way < count) {
      go(spread + way);
      return true;
    }
    // The rest of the chapter may have arrived since the page was shown. While
    // it is on its way the turn waits for it.
    if (hooks.join && hooks.join()) return turnJoined(way);
    if (hooks.awaits && hooks.awaits(way)) return true;
    var chapter = link(way);
    if (!chapter || content.querySelector('.is-navigating')) return false;
    enterAtEnd = way < 0 ? Date.now() : 0;
    chapter.click();
    return true;
  }
  // What came in can begin in the free space of the open pages: that is then
  // what the reader turned to.
  function turnJoined(way) {
    var next = way > 0 && lastBefore && lastBefore.isConnected && lastBefore.nextElementSibling;
    return !!next && startOf(next) === spread || turn(way);
  }
  function go(to, target) {
    if (pin && to < pin.spread) {
      unpin();
      if (target) to = spreadAt(target);
    }
    destination = target || null;
    landing = null;
    show(to);
    remember();
    turned();
  }
  function turned() {
    document.dispatchEvent(new Event('mdpress-page-turn'));
    // What follows the reader down a page follows here too.
    window.dispatchEvent(new Event('scroll'));
  }

  // ---- What moves the pages ----

  // Only a swipe sideways turns the pages, as a finger does: a hand resting on
  // a trackpad or a mouse scrolls up or down a little without meaning to.
  // One swipe turns them once, however long its momentum goes on. The next one
  // is told by a pause, by the other direction, or by a pull that grows again
  // after the last one had died down. A single stronger event tells nothing:
  // the browser puts several into one when it is busy. Neither does a gap
  // between two that waited for the page.
  var pulled = 0, spent = 0, made = 0, seen = 0, most = 0, least = 0, growing = 0;
  function onWheel(e) {
    if ((!active && !destination) || e.ctrlKey || e.metaKey) return;
    if (scrollsItself(e.target, e.deltaX, e.deltaY)) {
      if (mdpress.movesMatch(e, destination, main)) release();
      return;
    }
    if (!active) { if (e.deltaY) release(); return; }
    e.preventDefault();
    var delta = e.deltaX;
    if (e.deltaMode) delta *= 40;
    var now = performance.now(), gap = Math.min(now - seen, e.timeStamp - made), size = Math.abs(delta);
    seen = now;
    made = e.timeStamp;
    if (gap > 140) pulled = spent = 0;
    // The momentum of a swipe can drift up or down before it ends.
    if (size <= Math.abs(e.deltaY) * (e.deltaMode ? 40 : 1)) { pulled = 0; return; }
    if (spent) {
      // The weakest since the strongest: a swipe also grows while it begins.
      var peak = most, low = least;
      if (size > most && !growing) most = least = size;
      else least = Math.min(least, size);
      growing = delta * spent < 0 || low < peak * .5 && size > low * 2 + 4 ? growing + 1 : 0;
      if (growing < 3) return;
      pulled = spent = 0;
    }
    pulled += delta;
    if (Math.abs(pulled) < 36) return;
    spent = pulled > 0 ? 1 : -1;
    most = least = size;
    growing = 0;
    turn(spent);
  }
  function scrollsItself(el, x, y) {
    for (; el && el !== content && el !== body; el = el.parentElement) {
      var style = getComputedStyle(el);
      if (y && /auto|scroll/.test(style.overflowY) && (y > 0 ? el.scrollTop + el.clientHeight < el.scrollHeight - 1 : el.scrollTop > 0)) return true;
      if (x && /auto|scroll/.test(style.overflowX) && (x > 0 ? el.scrollLeft + el.clientWidth < el.scrollWidth - 1 : el.scrollLeft > 0)) return true;
    }
    return el !== content && !(el === body);
  }

  // A finger carries the page along.
  var touch = null, finger = null;
  function onTouchStart(e) {
    finger = mdpress.singleTouch(e);
    touch = active && finger && !scrollsItself(e.target, 1, 0) && !scrollsItself(e.target, -1, 0)
      ? { x: finger.x, y: finger.y, moved: 0 } : null;
  }
  function onTouchMove(e) {
    if ((!active || !touch) && mdpress.movesMatch(e, destination, main, finger)) release();
    if (!touch || !getSelection().isCollapsed) return;
    touch.moved = e.touches[0].clientX - touch.x;
    if (Math.abs(touch.moved) < 8) return;
    e.preventDefault();
    content.scrollLeft = spread * step - touch.moved;
  }
  function onTouchEnd() {
    if (!touch) return;
    var moved = touch.moved;
    touch = null;
    if (Math.abs(moved) > 48 && turn(moved < 0 ? 1 : -1)) return;
    show(spread);
  }

  function onKey(e) {
    if (e.ctrlKey || e.metaKey || e.altKey) return false;
    // Space presses the button or opens the block that has the focus.
    if (e.key === ' ' && e.target.closest && e.target.closest('button, summary, video, audio')) return false;
    if (e.shiftKey && e.key !== ' ' && e.key !== 'G') return false;
    // On an editable page a letter typed over a selection replaces it.
    if (e.key.length === 1 && !getSelection().isCollapsed) return false;
    switch (e.key) {
    case 'ArrowRight': case 'ArrowDown': case 'PageDown': case 'j': case 'd': turn(1); return true;
    case 'ArrowLeft': case 'ArrowUp': case 'PageUp': case 'k': case 'u': turn(-1); return true;
    case ' ': turn(e.shiftKey ? -1 : 1); return true;
    case 'Home': go(0); return true;
    case 'End': case 'G': go(count - 1); return true;
    }
    return false;
  }

  // The browser scrolls by itself to a match of Find in Page or to a link that
  // gets the focus, and may stop between two spreads.
  // The desktop app moves them to where the reader was.
  function onScroll() {
    // Before laying out the text again, honor a scroll inside a wide block
    // even if the browser hasn't delivered its scroll event yet.
    if (destination && mdpress.movedInline(destination)) release();
    checkLanding();
    if (!active || touch) return;
    if (content.scrollTop) content.scrollTop = 0;
    var near = Math.round(content.scrollLeft / step);
    if (Math.abs(content.scrollLeft - near * step) < 2 && near === spread) return;
    go(near);
  }
  // The window gives the focus back to what had it. The reader may have turned
  // on since, and comes back to the pages that were open.
  var left = null;
  function onLeave() { left = document.activeElement; }
  function onReturn() { setTimeout(function() { left = null; }); }

  function onFocus(e) {
    if (!active || !content.contains(e.target)) return;
    if (e.target.closest(editing)) { later(); return; }
    // The pages make way for the source of a chapter, and come back as they were.
    if (e.target === left || e.target.closest(source)) return;
    // A passage that is partly on these pages is in view.
    var shown = Array.from(e.target.getClientRects()).some(function(box) { return Math.floor(pageAt(box) / 2) === spread; });
    if (!shown) go(spreadAt(e.target));
  }

  function start(options) {
    ui = options.ui || {};
    hooks = options;
    if (!held) root.removeAttribute('data-pages-wait');
    if (!content || !main || !body) return;
    main.addEventListener('wheel', onWheel, { passive: false });
    content.addEventListener('touchstart', onTouchStart, { passive: true });
    content.addEventListener('touchmove', onTouchMove, { passive: false });
    content.addEventListener('touchend', onTouchEnd);
    content.addEventListener('touchcancel', onTouchEnd);
    content.addEventListener('scroll', onScroll);
    content.addEventListener('scroll', function(e) {
      // A reader can scroll between two resizes before the next layout.
      if (destination && e.target !== content && mdpress.movedInline(destination)) release();
    }, true);
    content.addEventListener('focusin', onFocus);
    window.addEventListener('blur', onLeave);
    window.addEventListener('focus', onReturn);
    content.addEventListener('load', later, true);
    document.addEventListener('mdpress-typography', function() {
      if (!active && destination) resizing();
      if (wanted || destination) layout();
    });
    // The Mac reader sends the two ends of a match from its isolated script
    // world. Its highlight registry can go stale here after the first match.
    var folderResult = null, folderStart;
    document.addEventListener('mdpress-folder-start', function(e) {
      folderStart = document.createRange();
      folderStart.setStart(e.target, e.detail);
    });
    document.addEventListener('mdpress-folder-result', function(e) {
      var match = folderStart;
      folderStart = null;
      if (match) match.setEnd(e.target, e.detail);
      else match = document.querySelector('[data-mdpress-search-target]');
      if (match) {
        mdpress.pages.show(match, true);
      } else if (folderResult) release(folderResult);
      folderResult = match;
    });
    // Restoring the former page top after a Mac split-view resize would
    // displace a more precise destination in this same document.
    document.addEventListener('mdpress-restore-reading-position', function(e) {
      if (currentDestination()) e.preventDefault();
    });
    document.addEventListener('keydown', function(e) { if (e.key === 'Escape') release(); });
    if (document.fonts && document.fonts.addEventListener) document.fonts.addEventListener('loadingdone', later);
    if (window.ResizeObserver) new ResizeObserver(later).observe(main);
    window.addEventListener('resize', resizing);
    // Finish reflow before a link in the panel focuses a passage. Otherwise
    // entering two pages after the jump restores the previous spread.
    document.addEventListener('reader-modal-change', function() {
      if (wanted && !resting) layout();
      else later();
    });
    window.addEventListener('scroll', followScroll, { passive: true });
    // Text is edited where it stands. Only a whole chapter of Markdown, or a
    // passage much longer than a page, takes one column.
    new MutationObserver(function() {
      var edited = content.querySelector(editing), whole = content.querySelector(source);
      if (active) placeCode();
      if (edited || whole) destination = null;
      clearTimeout(resumes);
      if (resting) {
        // The next paragraph may be opened right after this one.
        if (!edited && !whole) resumes = setTimeout(function() { resting = false; layout(); }, 700);
      } else if (whole || active && edited && tooLong(edited)) keepInPlace(whole || edited, function() { resting = true; layout(); });
      else if (edited) later();
      else if (written) resumes = setTimeout(function() { written = false; later(); }, 700);
    }).observe(content, { childList: true, subtree: true, attributes: true, attributeFilter: ['contenteditable'] });
    document.addEventListener('selectionchange', function() { if (active && content.querySelector(editing)) later(); });
    set(options.wanted);
  }
  // What is being edited stays at its height on the screen.
  function keepInPlace(el, change) {
    var top = el.getBoundingClientRect().top;
    change();
    window.scrollBy({ top: el.getBoundingClientRect().top - top, behavior: 'instant' });
    settled();
  }

  // The page was scrolled to keep the words where they are, not by the reader.
  // A slow machine tells of it late, so the time alone does not show it.
  function settled() {
    moved = Date.now();
    put = window.scrollY;
  }

  // While one column is shown in place of two pages, the place changes only
  // when the reader scrolls: not when the text flows into another width.
  function followScroll() {
    checkLanding();
    if (!wanted || active || Date.now() - moved < 150 || Math.abs(window.scrollY - put) < 2) return;
    clearTimeout(following);
    following = setTimeout(function() { if (wanted && !active) remember(); }, 120);
  }

  function set(on) {
    if (wanted === !!on && (active || !on)) return;
    wanted = !!on;
    followed = false;
    layout();
    if (active) { remember(); turned(); }
  }

  mdpress.pages = {
    start: start,
    set: set,
    settled: settled,
    get following() { return !!destination; },
    get visibleDestination() {
      var target = currentDestination();
      return target && (active ? spreadAt(target) === spread : inWindow(firstBox(target))) ? target : null;
    },
    release: release,
    get active() { return active; },
    // Whether two pages have room, and the chapter is long enough to gain from them.
    get inviting() {
      return !!content && !wanted && !content.querySelector(editing + ', ' + source) && section().scrollHeight > root.clientHeight * 1.5 && room().fits;
    },
    // The place in the section being read as if it were one long column.
    get top() { return active ? (spread - startOf(section())) * 2 * tall : window.scrollY; },
    set top(y) {
      if (active) go(startOf(section()) + Math.floor(y / (2 * tall) + .01));
      else window.scrollTo({ top: y, behavior: 'instant' });
    },
    turn: turn,
    key: onKey,
    // show turns to an element or a range. It answers whether it did.
    show: function(target, keep) {
      // Finish an earlier resize before taking on a new jump. Otherwise its
      // timer can pull the reader back after they have scrolled past it.
      if (!active && waiting) {
        clearTimeout(waiting);
        waiting = 0;
        release();
        layout();
      }
      var jump = keep ? target : null;
      if (!active) { follow(jump); return false; }
      if (jump) mdpress.revealInline(jump);
      go(spreadAt(target), jump);
      return true;
    },
    // Of these headings, the first on the spread, or the last one before it.
    heading: function(list) {
      var found = null;
      for (var i = 0; i < list.length; i++) {
        var at = spreadAt(list[i]);
        if (at > spread) break;
        found = list[i];
        if (at === spread) break;
      }
      return found;
    },
    // Whether the spread has something of this section on it.
    shows: function(el) { return active && startOf(el) <= spread && spread <= endOf(el); },
    // Whether the chapter ends, or begins, on the next spread or this one.
    nearEnd: function(way) { return active && (way < 0 ? spread < 2 : spread > count - 3); },
    // The first page stays covered until it is let go.
    hold: function(on) {
      held = on;
      if (!on && root.hasAttribute('data-pages-wait')) root.removeAttribute('data-pages-wait');
    },
    // The way out of the chapter.
    link: link,
    // The text is about to change around the reader, who stays on these pages.
    keep: function() {
      if (active) kept = whereOpen();
    },
    // The section that starts its own pages, if any.
    get opener() { return active && opener && opener.isConnected ? opener : null; },
    // Other sections are about to come in around it.
    joining: function() {
      ahead = this.opener ? spread - startOf(opener) : null;
      lastBefore = content.querySelector(':scope > .content:last-child');
    },
    turnJoined: turnJoined,
    // Writes the page numbers again.
    number: function() { if (active) number(); },
    // The chapter has other text now. from is the section to start the pages.
    changed: function(fresh, from) {
      if (!kept) pin = null;
      if (fresh) { afresh = true; place = null; destination = null; opener = null; }
      if (from) opener = from;
      resting = !!content.querySelector(source);
      layout(true);
    },
    get turningBack() { return Date.now() - enterAtEnd < 10000; },
    // Coming back over the first page of a chapter leads to the last page of
    // the one before.
    arrived: function() {
      if (active && Date.now() - enterAtEnd < 10000) go(section().nextElementSibling ? endOf(section()) : count - 1);
      enterAtEnd = 0;
    }
  };
})();
