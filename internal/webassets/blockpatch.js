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

  // Puts contentHTML into content, keeping the blocks it shares with what was
  // built ({nodes, markup}). Returns the block the reader was following and
  // where its top was, so the caller can keep it there.
  window.__mdpressPatchContent = function(content, built, contentHTML, media) {
    var next = parse(contentHTML);
    var plan = pairBlocks(content, recorded(built), next, media);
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
    return held && { top: held.top, block: held.find(nodes) };
  };
})();
