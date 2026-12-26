// mdpress preview block patcher, only in the pages `mdpress serve` returns and
// in those the Mac app reads. The reader (site.js) calls
// window.__mdpressPatchContent when a rebuilt chapter arrives, so published
// books never carry this code.
//
// A live reload puts in only the blocks whose markup changed, so the rest of
// the page, its pictures, diagrams and opened code included, stays as it is
// on screen. Blocks are compared as the build wrote them: the reader scripts
// change the page after it arrives, and the source offsets an author preview
// marks every block with move whenever text above changes.
(function() {
  'use strict';
  var sourceMarker = 'data-mdpress-inline';
  var edited = '[data-mdpress-touched], .mdpress-inline-edit, .mdpress-inline-hidden';

  function markedIn(node) {
    if (node.nodeType !== 1) return [];
    var marked = Array.from(node.querySelectorAll('[' + sourceMarker + ']'));
    if (node.hasAttribute(sourceMarker)) marked.unshift(node);
    return marked;
  }
  // The built blocks of markup, each keyed by its markup without the source
  // offsets, and with the number of offsets it carries.
  function parse(markup) {
    var template = document.createElement('template');
    template.innerHTML = markup;
    return Array.from(template.content.childNodes, function(node) {
      if (node.nodeType !== 1) return { node: node, key: node.nodeType + ':' + node.nodeValue, marks: 0 };
      var marks = markedIn(node).length;
      if (!marks) return { node: node, key: node.outerHTML, marks: 0 };
      // The key comes from a copy, so the node keeps its offsets.
      var copy = node.cloneNode(true);
      markedIn(copy).forEach(function(el) { el.removeAttribute(sourceMarker); });
      return { node: node, key: copy.outerHTML, marks: marks };
    });
  }
  // The blocks on the page as they were built: the page's own nodes, keyed by
  // the markup they came from.
  function recorded(built) {
    var parsed = parse(built.markup);
    return built.nodes.map(function(node, i) {
      // Markup that does not part the same way matches nothing.
      return parsed.length === built.nodes.length
        ? { node: node, key: parsed[i].key, marks: parsed[i].marks }
        : { node: node, key: '\u0000' + i, marks: 0 };
    });
  }

  // Pairs the blocks that stay. Only a block still showing what was built
  // can stay: the editor marks those it has changed on screen. Reader
  // scripts wrap tables and code in boxes of their own, so a built node is
  // shown by the block of the page around it.
  function pairBlocks(content, old, next, media) {
    var blocks = old.map(function(entry) {
      var node = entry.node;
      while (node && node.parentNode !== content) node = node.parentNode;
      return node || null;
    });
    var shown = blocks.map(function(block, i) {
      if (!block || (block.nodeType === 1 && (block.matches(edited) || block.querySelector(edited + ', .mdpress-title-field') ||
          (media && block.querySelector(media)) || markedIn(block).length !== old[i].marks))) return null;
      return block;
    });
    shown.forEach(function(block, i) {
      if (block && shown.indexOf(block) !== i) shown[i] = shown[shown.indexOf(block)] = null;
    });
    function same(i, j) { return shown[i] && old[i].key === next[j].key; }
    var pairs = new Array(next.length).fill(-1);
    var start = 0, endOld = old.length, endNew = next.length;
    while (start < endOld && start < endNew && same(start, start)) { pairs[start] = start; start++; }
    while (endOld > start && endNew > start && same(endOld - 1, endNew - 1)) pairs[--endNew] = --endOld;
    var rows = endOld - start, columns = endNew - start;
    if (rows && columns && rows * columns <= 250000) {
      // The longest run of blocks in the same order, on what is left.
      var width = columns + 1, length = new Int32Array((rows + 1) * width);
      for (var i = rows - 1; i >= 0; i--) {
        for (var j = columns - 1; j >= 0; j--) {
          length[i * width + j] = same(start + i, start + j) ? length[(i + 1) * width + j + 1] + 1
            : Math.max(length[(i + 1) * width + j], length[i * width + j + 1]);
        }
      }
      for (var a = 0, b = 0; a < rows && b < columns;) {
        if (same(start + a, start + b)) { pairs[start + b] = start + a; a++; b++; }
        else if (length[(a + 1) * width + b] >= length[a * width + b + 1]) a++;
        else b++;
      }
    }
    return { pairs: pairs, shown: shown, blocks: blocks };
  }

  // The block whose place on screen the reader is following: the first one
  // in view, or the block that takes its place.
  function placeHeld(content, plan) {
    var line = Math.max(0, document.querySelector('.page-header')?.getBoundingClientRect().bottom || 0);
    var first = Array.from(content.childNodes).find(function(node) {
      if (node.nodeType !== 1) return false;
      var rect = node.getBoundingClientRect();
      return rect.height && rect.bottom > line;
    });
    if (!first || first.getBoundingClientRect().top > window.innerHeight) return null;
    var top = first.getBoundingClientRect().top;
    var index = plan.blocks.indexOf(first);
    if (index < 0) {
      // Not a built block: hold the built block after it instead.
      for (var node = first.nextSibling; node && index < 0; node = node.nextSibling) index = plan.blocks.indexOf(node);
      if (index < 0) return null;
      top = plan.blocks[index].getBoundingClientRect().top;
    }
    var stays = plan.pairs.indexOf(index) >= 0;
    return { top: top, find: function(nodes) {
      if (stays) return plan.blocks[index];
      // The first new block after the last one that stayed above it.
      var before = -1;
      plan.pairs.forEach(function(from, to) { if (from >= 0 && from < index) before = to; });
      for (var to = before + 1; to < nodes.length; to++) {
        if (nodes[to].nodeType === 1) return nodes[to];
      }
      return null;
    } };
  }

  // ---- The change on screen ----
  // Text that changed on its own, because its file was saved elsewhere, should
  // not jump: what is new fades in while the old fades out over it, and what
  // it pushes away glides to its new place. The rest of the page stays as it
  // is. All of it is laid out at once, so nothing that measures the page has
  // to wait. The live editor of the Mac app does the same (outside.js).
  // The old text lets go only once the new one has nearly arrived, so words
  // that are in both never grow pale, however often the file is saved.
  // On a busy machine a frame can come before the time a browser starts them at.
  var arrives = { duration: 160, easing: 'ease-out', fill: 'backwards' };
  var leaves = { duration: 220, easing: 'ease-in', fill: 'forwards' };
  var glides = { duration: 220, easing: 'cubic-bezier(.2, 0, 0, 1)', fill: 'backwards' };
  var fades = new WeakMap(); // content -> ends its fade under way
  var stopsFade = ['wheel', 'touchstart', 'pointerdown', 'keydown'];

  function settle(content) {
    var end = fades.get(content);
    if (end) end();
  }

  // The part of the window that shows the text.
  function textWindow() {
    var top = Math.max(0, document.querySelector('.page-header')?.getBoundingClientRect().bottom || 0);
    var view = { top: top, bottom: window.innerHeight, left: 0, right: window.innerWidth };
    var pages = document.getElementById('mdpress-leaves')?.getBoundingClientRect();
    if (pages && pages.width) {
      view = { top: Math.max(top, pages.top), bottom: Math.min(view.bottom, pages.bottom),
        left: Math.max(0, pages.left), right: Math.min(view.right, pages.right) };
    }
    return view;
  }
  function inside(rect, view) {
    return rect.width > 0 && rect.height > 0 && rect.bottom > view.top && rect.top < view.bottom &&
      rect.right > view.left && rect.left < view.right;
  }

  // Where every block is before the change, or null when nothing is to fade.
  // An edit made on this page is on screen already.
  function lookBefore(content, plan, old, next) {
    if (document.hidden || !content.animate || content.querySelector(edited + ', .mdpress-title-field') ||
        window.matchMedia('(prefers-reduced-motion: reduce)').matches) return null;
    var unpaired = new Map();
    var taken = new Set(plan.pairs);
    old.forEach(function(entry, i) { if (!taken.has(i) && !unpaired.has(entry.key)) unpaired.set(entry.key, i); });
    var view = textWindow();
    var rects = plan.blocks.map(function(block) { return block && block.nodeType === 1 ? block.getBoundingClientRect() : null; });
    // Everything on screen, also what the reader put between the blocks.
    var seen = Array.from(content.children).filter(function(el) { return inside(el.getBoundingClientRect(), view); });
    return {
      view: view, rects: rects, seen: seen,
      heights: seen.map(function(el) { return el.getBoundingClientRect().height; }),
      top: seen.length ? seen[0].getBoundingClientRect().top : 0,
      // The block each new one stands for: itself, or one with the same markup
      // that is only loaded again.
      from: next.map(function(entry, to) { return plan.pairs[to] >= 0 ? plan.pairs[to] : (unpaired.get(entry.key) ?? -1); })
    };
  }

  // The old text exactly where it was on screen, without the blocks that
  // stay. Those are only hidden: the space around a block depends on the ones
  // beside it.
  function oldText(content, plan, before, still) {
    var players = 'iframe, video, audio, object, embed, canvas';
    var layer = document.createElement('div'), page = document.createElement('div'), any = false;
    before.seen.forEach(function(block, i) {
      var at = plan.blocks.indexOf(block), copy;
      var plays = block.matches(players) || block.querySelector(players);
      // One that plays something would start again.
      if (plays) {
        copy = document.createElement('div');
        copy.style.height = before.heights[i] + 'px';
      } else copy = block.cloneNode(true);
      if (plays || at < 0 || still.has(at)) copy.style.visibility = 'hidden';
      else any = true;
      copy.querySelectorAll('button').forEach(function(el) { el.remove(); });
      [copy].concat(Array.from(copy.querySelectorAll('[id]'))).forEach(function(el) {
        // A drawing refers to its own parts.
        if (!el.closest('svg')) el.removeAttribute('id');
      });
      page.append(copy);
    });
    if (!any) return null;
    var own = getComputedStyle(content), box = content.getBoundingClientRect(), view = before.view;
    layer.className = 'mdpress-fade';
    layer.inert = true;
    layer.setAttribute('aria-hidden', 'true');
    Object.assign(layer.style, { position: 'fixed', top: view.top + 'px', left: view.left + 'px', overflow: 'hidden',
      width: view.right - view.left + 'px', height: view.bottom - view.top + 'px', pointerEvents: 'none' });
    page.className = 'content';
    Object.assign(page.style, { position: 'relative', left: box.left - view.left + 'px', boxSizing: 'border-box', width: box.width + 'px',
      maxWidth: 'none', minWidth: '0', margin: '0', padding: '0 ' + own.paddingRight + ' 0 ' + own.paddingLeft });
    layer.append(page);
    (content.closest('.main-body') || document.body).append(layer);
    page.style.top = before.top - page.firstChild.getBoundingClientRect().top + 'px';
    return layer;
  }

  // Runs right before the changed page is drawn, once it is laid out and back
  // at the reader's place.
  function fade(content, plan, before, nodes) {
    if (!content.isConnected || document.hidden || content.querySelector('.mdpress-inline-edit')) return;
    var view = textWindow(), still = new Set(), arriving = new Set(), gliding = new Map();
    var facing = document.documentElement.classList.contains('two-pages');
    var far = (view.bottom - view.top) / 2; // too far to follow with the eye
    nodes.forEach(function(node, to) {
      while (node && node.parentNode !== content) node = node.parentNode;
      if (!node || node.nodeType !== 1) return;
      var from = before.from[to], was = from >= 0 && before.rects[from], now = node.getBoundingClientRect();
      var by = was ? was.top - now.top : 0;
      var asBefore = was && Math.abs(was.left - now.left) < 3 && Math.abs(was.height - now.height) < 3;
      if (asBefore && Math.abs(by) < 3) still.add(from);
      else if (asBefore && !facing && Math.abs(by) <= far && plan.pairs[to] >= 0) {
        still.add(from);
        if (inside(was, before.view) || inside(now, view)) gliding.set(node, by);
      } else if (inside(now, view)) arriving.add(node);
    });
    // Pages side by side divide a block between them, so there the old text
    // has no single place to fade out from.
    var layer = facing ? null : oldText(content, plan, before, still);
    if (!layer && !arriving.size && !gliding.size) return;
    // There the new text starts from faint.
    var running = Array.from(arriving, function(node) {
      return node.animate([{ opacity: facing ? .3 : 0, offset: 0 }], arrives);
    });
    gliding.forEach(function(by, node) { running.push(node.animate([{ translate: '0 ' + by + 'px', offset: 0 }], glides)); });
    if (layer) running.push(layer.animate([{ opacity: 0, offset: 1 }], leaves));
    function end() {
      if (fades.get(content) === end) fades.delete(content);
      stopsFade.forEach(function(type) { window.removeEventListener(type, end, true); });
      clearTimeout(timer);
      running.forEach(function(animation) { animation.cancel(); });
      if (layer) layer.remove();
    }
    var timer = setTimeout(end, 240);
    // The old text cannot follow a reader who moves on.
    stopsFade.forEach(function(type) { window.addEventListener(type, end, { capture: true, passive: true }); });
    fades.set(content, end);
  }

  // Puts contentHTML into content, keeping the blocks it shares with what was
  // built ({nodes, markup}). Returns the block the reader was following and
  // where its top was, so the caller can keep it there.
  window.__mdpressPatchContent = function(content, built, contentHTML, media) {
    settle(content);
    var old = recorded(built), next = parse(contentHTML);
    var plan = pairBlocks(content, old, next, media);
    var before = lookBefore(content, plan, old, next);
    var held = placeHeld(content, plan);
    var nodes = next.map(function(entry, to) {
      var from = plan.pairs[to];
      if (from < 0) return entry.node;
      // The block stays; only its offsets in the source move.
      var marked = markedIn(plan.shown[from]);
      markedIn(entry.node).forEach(function(el, k) { marked[k].setAttribute(sourceMarker, el.getAttribute(sourceMarker)); });
      return plan.shown[from];
    });
    // The browser's own scroll anchoring would follow a block of its choosing.
    var root = document.documentElement;
    if (!root.style.overflowAnchor) {
      root.style.overflowAnchor = 'none';
      requestAnimationFrame(function() { requestAnimationFrame(function() { root.style.overflowAnchor = ''; }); });
    }
    var staying = new Set(nodes);
    Array.from(content.childNodes).forEach(function(node) { if (!staying.has(node)) node.remove(); });
    var at = content.firstChild;
    nodes.forEach(function(node) {
      if (node === at) at = at.nextSibling;
      else content.insertBefore(node, at);
    });
    if (before) {
      var frame = requestAnimationFrame(function() { fades.delete(content); fade(content, plan, before, nodes); });
      fades.set(content, function() { cancelAnimationFrame(frame); fades.delete(content); });
    }
    return held && { top: held.top, block: held.find(nodes) };
  };
})();
