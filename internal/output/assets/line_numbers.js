/* ===== Line numbers =====
   Numbers the lines of the text as they stand on the screen: headings,
   paragraphs, lists and quotes, from 1 in each section. Code, tables, pictures,
   their captions and formulas on lines of their own take none. The numbers are drawn in the
   margin, in a layer beside the text: they are not selected, copied, searched
   or read aloud, and no text makes room for them in the page itself. */
(function() {
  var root = document.documentElement;
  var body = document.querySelector('.main-body');
  var leaves = document.getElementById('mdpress-leaves');
  var on = false, layer = null, strip = null, lines = [], frame = 0, shown = '', measured = 0;

  var skipped = 'pre, table, figure, p.caption, nav, footer, button, form, svg, script, style, template, textarea, [hidden], .visually-hidden, .header-anchor, ' +
    '.mermaid, .mermaid-diagram, .plantuml-diagram, .katex-display, .katex-mathml, .code-wrapper, .reader-bookmark-slot, ' +
    '.mdpress-inline-code, .mdpress-fence-open, .md-block, .mdpress-chapter-source, .mdpress-editor, .mdpress-selection-backdrop, .cm-layer';

  // The boxes of the text of a section, in the order it is read. A formula in
  // a line counts as a whole: its fractions and exponents are no lines.
  function eachBox(section, visit) {
    var range = document.createRange();
    var walker = document.createTreeWalker(section, NodeFilter.SHOW_TEXT | NodeFilter.SHOW_ELEMENT, function(node) {
      if (node.nodeType === 3) return /\S/.test(node.data) ? NodeFilter.FILTER_ACCEPT : NodeFilter.FILTER_REJECT;
      if (node.matches(skipped)) return NodeFilter.FILTER_REJECT;
      return node.matches('.katex .base') ? NodeFilter.FILTER_ACCEPT : NodeFilter.FILTER_SKIP;
    });
    for (var node = walker.nextNode(); node; node = walker.nextNode()) {
      var formula = node.nodeType === 3 ? node.parentElement.closest('.katex .base') : node;
      if (formula && node.nodeType === 3) continue;
      if (!formula) range.selectNodeContents(node);
      var boxes = (formula || range).getClientRects();
      for (var i = 0; i < boxes.length; i++) if (boxes[i].width > 0 && boxes[i].height > 0) visit(boxes[i]);
    }
  }

  function measure() {
    lines = [];
    var paged = root.classList.contains('two-pages');
    var origin = (paged ? leaves : body).getBoundingClientRect(), turned = paged ? leaves.scrollLeft : 0;
    var style = getComputedStyle(root);
    var column = paged ? parseFloat(style.getPropertyValue('--page-column')) : 0;
    var pitch = paged ? column + parseFloat(style.getPropertyValue('--page-gap')) : 0;
    leaves.querySelectorAll(':scope > .content').forEach(function(section) {
      if (!section.getClientRects().length) return;
      // Each section counts from 1, so those far from the pages shown can wait.
      var span = section.getBoundingClientRect();
      if (paged && (span.left > origin.right + origin.width || span.right < origin.left - origin.width)) return;
      // Where the text of the section begins, past which lists are set in.
      var first = Array.from(section.children).find(function(el) { return el.matches('h1, h2, h3, h4, p, ul, ol, blockquote, div') && el.offsetWidth; });
      var edge = first ? first.getBoundingClientRect().left - origin.left : 0;
      var number = 0, last = null;
      eachBox(section, function(box) {
        var middle = (box.top + box.bottom) / 2, page = paged ? Math.floor((box.left - origin.left + turned + 1) / pitch) : 0;
        if (last && page === last.page && (middle < last.bottom && middle > last.top || last.middle > box.top && last.middle < box.bottom)) {
          // The tallest text of a line tells where it stands, not a footnote mark.
          if (box.height > last.bottom - last.top) { last.top = box.top; last.bottom = box.bottom; last.middle = middle; }
          return;
        }
        last = { number: ++number, page: page, top: box.top, bottom: box.bottom, middle: middle, x: paged ? page * pitch : edge };
        lines.push(last);
      });
    });
    lines.forEach(function(line) { line.y = line.middle - origin.top; });
    measured = turned;
  }

  // In two pages the layer is a window on the pages shown and the margin
  // before them. The numbers behind it move with the text.
  function place() {
    var paged = root.classList.contains('two-pages');
    layer.classList.toggle('is-paged', paged);
    if (paged) {
      layer.style.left = leaves.offsetLeft + 'px';
      layer.style.top = leaves.offsetTop + 'px';
      layer.style.width = leaves.offsetWidth + 'px';
      layer.style.height = leaves.offsetHeight + 'px';
      strip.style.transform = 'translateX(' + -leaves.scrollLeft + 'px)';
    } else {
      layer.removeAttribute('style');
      strip.removeAttribute('style');
    }
    var near = paged && lines.filter(function(line) { return Math.abs(line.x - leaves.scrollLeft) < 2 * leaves.offsetWidth; });
    var html = (near || lines).map(function(line) {
      return '<span style="left:' + line.x.toFixed(1) + 'px;top:' + line.y.toFixed(1) + 'px">' + line.number + '</span>';
    }).join('');
    if (html !== shown) strip.innerHTML = shown = html;
  }

  function draw() {
    cancelAnimationFrame(frame);
    frame = 0;
    if (!on) return;
    measure();
    place();
  }
  function later() { if (on && !frame) frame = requestAnimationFrame(draw); }

  function scrolled() {
    if (Math.abs(leaves.scrollLeft - measured) < leaves.offsetWidth / 2) place(); else draw();
  }

  // Everything that can break a line elsewhere: other text, another width, a
  // font or a picture that arrives, a page divided anew.
  var changes = new MutationObserver(later), sizes = window.ResizeObserver && new ResizeObserver(later);
  function watch() {
    changes.observe(leaves, { childList: true, characterData: true, subtree: true, attributes: true, attributeFilter: ['class', 'style', 'hidden', 'open', 'id'] });
    changes.observe(root, { attributes: true });
    if (!sizes) return;
    sizes.observe(body);
    leaves.querySelectorAll(':scope > .content').forEach(function(section) { sizes.observe(section); });
  }
  if (document.fonts && document.fonts.addEventListener) document.fonts.addEventListener('loadingdone', later);
  ['mdpress-pages', 'mdpress-typography'].forEach(function(name) { document.addEventListener(name, later); });
  document.addEventListener('mdpress-chapter', function() { if (on) { watch(); later(); } });

  mdpress.lineNumbers = {
    get on() { return on; },
    set: function(wanted) {
      if (on === !!wanted || !body || !leaves) return;
      on = !!wanted;
      root.toggleAttribute('data-line-numbers', on);
      if (!on) {
        changes.disconnect();
        if (sizes) sizes.disconnect();
        leaves.removeEventListener('scroll', scrolled);
        layer.remove();
        layer = strip = null;
        shown = '';
        return;
      }
      layer = document.createElement('div');
      layer.className = 'line-numbers';
      layer.setAttribute('aria-hidden', 'true');
      strip = layer.appendChild(document.createElement('div'));
      body.append(layer);
      leaves.addEventListener('scroll', scrolled, { passive: true });
      watch();
      draw();
    }
  };
})();
