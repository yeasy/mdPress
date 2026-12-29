/* mdPress helpers shared by the site and the single-file HTML
   (internal/webassets). Exposed as the one global "mdpress". */
var mdpress = (function() {
  'use strict';

  // escapeHTML makes text safe to splice into markup, attribute values included.
  function escapeHTML(s) {
    return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;');
  }

  // escapeRegExp quotes s for use as a literal inside a RegExp.
  function escapeRegExp(s) {
    return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  }

  // Both readers keep the source spelling for the excerpt and the jump.
  // Only a complete Chinese chapter name may differ in punctuation or in
  // spacing between Han characters and Latin letters or digits.
  function searchVariants(query) {
    var raw = query.trim().replace(/\s+/g, ' ').toLowerCase();
    function titleKey(text) {
      return text.toLowerCase().replace(/，/g, ',').replace(/：/g, ':')
        .replace(/([㐀-䶿一-鿿]) +(?=[a-z0-9])/g, '$1')
        .replace(/([a-z0-9,:]) +(?=[㐀-䶿一-鿿])/g, '$1');
    }
    var key = /[㐀-䶿一-鿿]/.test(raw) && !/["“”]/.test(raw) && titleKey(raw);
    function chapter(title, printed) {
      if (!key || title.toLowerCase() === raw || printed.toLowerCase() === raw) return '';
      if (titleKey(title) === key) return title;
      return titleKey(printed) === key ? printed : '';
    }

    // A natural query like 数据库索引 can also mean 数据库的索引.
    // Allow up to eight extra letters or spaces in order, never spanning
    // paragraphs, punctuation or code. Quoted and mixed queries stay literal.
    var canSplit = /^[㐀-䶿一-鿿豈-﫿぀-ヿ가-힯]{3,32}$/.test(raw);
    function nearby(text) {
      if (!canSplit || text.includes(raw)) return '';
      for (var start = text.indexOf(raw[0]); start >= 0; start = text.indexOf(raw[0], start + 1)) {
        var stop = Math.min(text.length, start + raw.length + 8), next = 1;
        for (var i = start + 1; i < stop; i++) {
          if (text[i] === raw[next]) {
            if (++next === raw.length) return text.slice(start, i + 1);
          } else if (!/[ 㐀-䶿一-鿿豈-﫿぀-ヿ가-힯]/.test(text[i])) break;
        }
      }
      return '';
    }
    return { chapter: chapter, nearby: nearby };
  }

  // highlightText escapes text for HTML and wraps every case-insensitive
  // occurrence of needle in <mark>. The match runs on the raw text and each
  // piece is escaped afterwards: matching the escaped text instead let a
  // query such as "amp" or "lt" land inside an entity and print
  // "&<mark>amp</mark>;" as literal garbage.
  function highlightText(text, needle) {
    if (!needle) return escapeHTML(text);
    var re = new RegExp(escapeRegExp(needle), 'gi');
    var out = '';
    var last = 0;
    var m;
    while ((m = re.exec(text)) !== null) {
      if (m[0] === '') { re.lastIndex++; continue; }
      out += escapeHTML(text.slice(last, m.index)) + '<mark>' + escapeHTML(m[0]) + '</mark>';
      last = m.index + m[0].length;
    }
    return out + escapeHTML(text.slice(last));
  }

  // copyText puts text on the clipboard and calls onCopied once it is there.
  // The Clipboard API can exist and still refuse — permissions policy, an
  // unfocused document, a file:// page — so a rejection retries the legacy
  // execCommand path instead of leaving the click silently dead, and a copy
  // that fails both ways reports nothing rather than a false success.
  function copyText(text, onCopied) {
    function legacyCopy() {
      try {
        var ta = document.createElement('textarea');
        ta.value = text;
        ta.style.position = 'fixed';
        ta.style.opacity = '0';
        document.body.appendChild(ta);
        ta.select();
        var ok = document.execCommand('copy');
        document.body.removeChild(ta);
        if (ok && onCopied) onCopied();
      } catch (err) {}
    }
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(function() {
        if (onCopied) onCopied();
      }).catch(legacyCopy);
    } else {
      legacyCopy();
    }
  }

  // markAssetFailure flags the diagrams a third-party library (Mermaid)
  // should have rendered but could not, because the CDN was unreachable,
  // blocked or failed its integrity check. Readers used to get a silently
  // blank area and a console warning they never saw; now a notice above each
  // diagram says what is missing, and its source stays legible instead of
  // being laid out as if it had rendered.
  function markAssetFailure(selector, message) {
    function notice() {
      var note = document.createElement('span');
      note.className = 'asset-error';
      note.setAttribute('role', 'status');
      note.textContent = message;
      return note;
    }
    var nodes = document.querySelectorAll(selector);
    var flagged = [];
    for (var i = 0; i < nodes.length; i++) {
      var node = nodes[i];
      if (node.getAttribute('data-mdpress-asset-error') === 'true') continue;
      node.setAttribute('data-mdpress-asset-error', 'true');
      node.setAttribute('title', message);
      flagged.push(node);
    }
    for (var j = 0; j < flagged.length; j++) {
      flagged[j].parentNode.insertBefore(notice(), flagged[j]);
    }
  }

  // fitTallBlocks keeps one block from filling several screens. A diagram or
  // picture taller than a screen is drawn smaller, as far as its text stays
  // readable. A long code block, or a diagram still too tall, shows its
  // beginning and a button for the rest.
  var screenful = 640;
  // The blocks the reader opened stay open through a live reload and a
  // refresh, which otherwise would return to another place in the page.
  var openedKey = 'mdpress:opened';
  var opened = {};
  try { opened = JSON.parse(sessionStorage.getItem(openedKey)) || {}; } catch (_) { /* Kept for this page only. */ }
  function keepOpened(key, open) {
    if (open) opened[key] = 1;
    else delete opened[key];
    try { sessionStorage.setItem(openedKey, JSON.stringify(opened)); } catch (_) { /* Kept for this page only. */ }
  }

  // Given includes, it looks only at the blocks for which that is true.
  function fitTallBlocks(root, ui, includes) {
    if (!includes) includes = function() { return true; };
    function shrunk(height) { return Math.max(screenful, height * 0.7); }

    function fold(box, limit, label, key) {
      key = location.pathname + ' ' + key;
      if (box.querySelector(':scope > .mdpress-unfold')) return;
      var button = document.createElement('button');
      button.type = 'button';
      button.className = 'mdpress-unfold';

      function folded() { return box.classList.contains('mdpress-folded'); }
      function show(open) {
        box.classList.toggle('mdpress-folded', !open);
        button.textContent = open ? ui.showLess : label;
        button.setAttribute('aria-expanded', String(open));
        // The browser brings back where the box was when a jump opened it.
        if (!open) box.scrollTop = 0;
      }
      function scrollPage(distance) {
        if (!distance) return;
        var pane = box.parentElement;
        while (pane && !/auto|scroll/.test(getComputedStyle(pane).overflowY)) pane = pane.parentElement;
        (pane || window).scrollBy({ top: distance, behavior: 'instant' });
      }
      function open() {
        if (!folded()) return;
        var passed = box.scrollTop;
        show(true);
        keepOpened(key, true);
        // Stay on what the box had scrolled to.
        scrollPage(passed);
      }
      button.addEventListener('click', function(event) {
        event.stopPropagation();
        if (folded()) { open(); return; }
        // A button in view stays under the pointer, with what follows the
        // block. Pressed again by key, it can be far below the screen.
        var top = button.getBoundingClientRect().top;
        show(false);
        keepOpened(key, false);
        if (top < window.innerHeight) scrollPage(button.getBoundingClientRect().top - top);
      });
      // Find in page, a link, a note or a selection that reaches the hidden
      // part scrolls or focuses it.
      box.addEventListener('scroll', function() { if (box.scrollTop) open(); });
      box.addEventListener('focusin', function(event) {
        // Copying leaves the block folded, and so does passing it by key,
        // which can scroll to the button.
        if (event.target.parentElement.closest('pre, svg')) open();
        else if (folded()) box.scrollTop = 0;
      });
      box.addEventListener('mdpress-reveal', open);
      box.style.setProperty('--mdpress-fold', limit);
      box.appendChild(button);
      folds.push({ box: box, show: function() { show(!!opened[key]); } });
    }

    // Changing one block and measuring the next would lay out the page once
    // for each, so all are measured together.
    var folds = [];

    root.querySelectorAll('.code-wrapper, .code-block-wrapper').forEach(function(box, index) {
      if (!includes(box)) return;
      var pre = box.querySelector('pre');
      var lines = pre ? pre.textContent.replace(/\n$/, '').split('\n').length : 0;
      if (lines > 60) fold(box, '31rem', ui.showAllLines.replace('%d', lines), 'code ' + index);
    });

    var diagrams = [];
    root.querySelectorAll('.mermaid-diagram, .plantuml-diagram').forEach(function(box, index) {
      if (!includes(box)) return;
      var svg = box.querySelector(':scope > svg');
      var width = svg ? parseFloat(svg.getAttribute('width')) : 0;
      var height = svg ? parseFloat(svg.getAttribute('height')) : 0;
      if (!(width > 0 && height > screenful) || !svg.hasAttribute('viewBox')) return;
      svg.style.width = Math.round(width * shrunk(height) / height) + 'px';
      diagrams.push({ box: box, svg: svg, index: index });
    });
    diagrams.filter(function(diagram) {
      return diagram.svg.getBoundingClientRect().height > screenful * 1.5;
    }).forEach(function(diagram) {
      // Opened on purpose, it is worth its full size.
      diagram.svg.style.width = '';
      fold(diagram.box, screenful + 'px', ui.showWholeDiagram, 'diagram ' + diagram.index);
    });

    // The fade is measured from the block, which may have a header above it.
    folds.map(function(fold) {
      return fold.box.querySelector(':scope > pre, :scope > svg').getBoundingClientRect().top - fold.box.getBoundingClientRect().top;
    }).forEach(function(head, i) {
      folds[i].box.style.setProperty('--mdpress-fold-head', Math.max(0, Math.round(head)) + 'px');
      folds[i].show();
    });

    var pictures = Array.from(root.querySelectorAll('p > img:only-child, p > a:only-child > img:only-child, figure img')).filter(includes);
    var boxes = pictures.map(function(img) { return img.getBoundingClientRect(); });
    pictures.forEach(function(img, i) {
      function fit(box) {
        if (box.height <= screenful || img.style.width || img.style.height || img.style.maxHeight) return;
        var limit = Math.round(shrunk(box.height));
        img.style.maxHeight = limit + 'px';
        // Before a picture arrives, only a width in pixels holds its place.
        img.style.width = img.complete ? 'auto' : box.width * limit / box.height + 'px';
      }
      // A picture that states its size has its place, and so its height,
      // before it arrives.
      fit(boxes[i]);
      if (!img.complete) img.addEventListener('load', function() {
        if (img.style.maxHeight && /px$/.test(img.style.width)) img.style.width = 'auto';
        else fit(img.getBoundingClientRect());
      }, { once: true });
    });
  }

  // reveal opens the folded block around a node that is about to be shown.
  function reveal(node) {
    var element = node.nodeType === 1 ? node : node.parentElement;
    if (!element) return;
    for (var fold = element.closest('details:not([open])'); fold; fold = fold.parentElement?.closest('details:not([open])')) {
      fold.open = true;
    }
    element.dispatchEvent(new Event('mdpress-reveal', { bubbles: true }));
  }

  // A line of code or a wide table scrolls inside the page. Move just that
  // box, leaving the vertical position and the choice of spread to the reader.
  var inlinePositions = new WeakMap();
  function revealInline(target) {
    var node = target.startContainer || target, positions = [];
    for (var el = node.parentElement; el && !el.matches('#main-content, .chapter-content, .content'); el = el.parentElement) {
      if (!el.clientWidth || el.scrollWidth <= el.clientWidth || !/auto|scroll/.test(getComputedStyle(el).overflowX)) continue;
      var hit = target.getBoundingClientRect(), left = el.getBoundingClientRect().left + el.clientLeft;
      if (hit.left < left || hit.right > left + el.clientWidth) {
        el.scrollLeft += hit.left - left - Math.max(0, (el.clientWidth - hit.width) / 2);
      }
      positions.push({ pane: el });
    }
    inlinePositions.set(target, positions);
    rememberInline(target);
  }

  function rememberInline(target) {
    inlinePositions.get(target)?.forEach(function(position) {
      var pane = position.pane;
      position.left = pane.scrollLeft;
      position.width = pane.clientWidth;
      position.total = pane.scrollWidth;
    });
  }

  // A resize may run before the scrollbar's scroll event. Rotating a phone
  // can clamp the offset before the new line and viewport widths settle.
  function movedInline(target) {
    var positions = inlinePositions.get(target);
    return !!positions && positions.some(function(position) {
      var pane = position.pane;
      return Math.abs(pane.scrollLeft - position.left) > 1 && pane.clientWidth === position.width &&
        pane.scrollWidth === position.total && scrolledPast(pane, target);
    });
  }

  // A reader can move on inside a table without scrolling the page.
  function scrolledPast(pane, target) {
    if (!pane.contains(target.startContainer || target) || pane.scrollWidth <= pane.clientWidth) return false;
    var hit = target.getBoundingClientRect(), left = pane.getBoundingClientRect().left + pane.clientLeft;
    return hit.right <= left || hit.left >= left + pane.clientWidth;
  }

  function singleTouch(event) {
    var point = event.touches[0];
    return event.touches.length === 1 ? { x: point.clientX, y: point.clientY } : null;
  }

  // Scroll may arrive after resize, when a layout change and a deliberate
  // movement already look alike. Ignore zoom and unrelated inner scrollers.
  function movesMatch(event, target, root, finger) {
    if (!target || event.ctrlKey || event.metaKey || event.defaultPrevented) return false;
    var x = event.deltaX, y = event.deltaY;
    if (event.touches) {
      if (!finger || event.touches.length !== 1) return false;
      x = finger.x - event.touches[0].clientX;
      y = finger.y - event.touches[0].clientY;
      if (Math.max(Math.abs(x), Math.abs(y)) < 8) return false;
    }
    var horizontal = Math.abs(x) > Math.abs(y);
    for (var box = event.target; box && box !== root; box = box.parentElement) {
      if (horizontal ? box.scrollWidth <= box.clientWidth : box.scrollHeight <= box.clientHeight) continue;
      var style = getComputedStyle(box);
      if (/auto|scroll/.test(horizontal ? style.overflowX : style.overflowY)) {
        return box.contains(target.startContainer || target);
      }
    }
    return !horizontal && !!y;
  }

  return {
    fitTallBlocks: fitTallBlocks,
    reveal: reveal,
    revealInline: revealInline,
    rememberInline: rememberInline,
    movedInline: movedInline,
    scrolledPast: scrolledPast,
    singleTouch: singleTouch,
    movesMatch: movesMatch,
    escapeHTML: escapeHTML,
    escapeRegExp: escapeRegExp,
    searchVariants: searchVariants,
    highlightText: highlightText,
    copyText: copyText,
    markAssetFailure: markAssetFailure
  };
})();
