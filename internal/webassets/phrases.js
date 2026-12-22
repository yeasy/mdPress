/* Chinese lines that end between words. Browsers may break Chinese after any
   character, which leaves words such as 数据 with one half on each line, and
   no browser offers the Chinese counterpart of word-break: auto-phrase. The
   browser's own dictionary (Intl.Segmenter) finds the words here, a <wbr>
   marks each place a line may end, and .phrase-wrapped (content.css) stops
   breaks anywhere else. The text itself is unchanged: copying, searching and
   textContent see the same characters. Without Intl.Segmenter the page wraps
   as it did. */
(function() {
  'use strict';
  var segmenter = null;
  try { segmenter = new Intl.Segmenter('zh', { granularity: 'word' }); } catch (_) { /* Lines break between characters. */ }

  var blocks = 'p, li, dt, dd, h1, h2, h3, h4, h5, h6, figcaption, summary, span[data-mdpress-inline], .cell-long-run, .toc-link, .nav-title';
  // Text that belongs to another block, or is not running text.
  var inner = 'address, article, aside, blockquote, details, div, dl, dt, dd, figure, figcaption, h1, h2, h3, h4, h5, h6, li, ' +
    'ol, p, pre, section, summary, table, ul, span[data-mdpress-inline]';
  var skipped = 'button, script, style, template, sup, .header-anchor, [aria-hidden="true"]:not(svg, img)';
  // One unit in the line, whatever is inside.
  var atoms = 'code, kbd, samp, img, svg, math, video, audio, input, .katex, .math, .mermaid';
  var editing = '.mdpress-inline-edit, .mdpress-title-field, [contenteditable="true"]';
  var atom = '\uFFFC';

  var han = /\p{Script=Han}/u;
  var oneHan = /^\p{Script=Han}$/u;
  var opening = /[\p{Ps}\p{Pi}]/u;
  // A line may end after these when Chinese follows.
  var closing = /[\p{Pe}\p{Pf}，。、；：！？…—,.;:!?%‰]/u;
  var letter = /[\p{L}\p{N}\uFFFC]/u;
  var digit = /\p{Nd}$/u;
  var ordinal = /^第?[零〇一二两三四五六七八九十百千万几半]+$/;
  var gap = /^(?:\p{Script=Han}[\p{Script=Latin}\p{Script=Greek}\p{Nd}]|[\p{Script=Latin}\p{Script=Greek}\p{Nd}]\p{Script=Han})$/u;
  // Words of one character that lean on the word before (数据的, 容器中) ...
  var trailing = /^[的地得了着过们吗呢吧啊呀嘛么之等里中上下内外后前时]$/;
  var society = /(?:委员|基金)$/;
  var suffix = /^[性式化者度率器库型层员家学法力机类端件量值级组人区品版行]$/;
  // ... on the word after (不会, 每次) ...
  var leading = /^[第每各不没未无很最更太非可已这那某该本]$/;
  // ... and on neither.
  var linking = /^[与和或及而但在是有对从向为由以到会要能就也都还又则若如把被将]$/;
  var numbered = /^[第图表式卷页]$/;

  function leans(before, unit, next) {
    var length = unit.length + next.length;
    if (digit.test(before) || ordinal.test(before)) return oneHan.test(next);
    if (numbered.test(before) && /^\p{Nd}/u.test(next)) return true;
    if (!han.test(before) || !han.test(next) || length > 6) return false;
    return trailing.test(next) || (suffix.test(next) && before.length > 1) ||
      (next === '会' && society.test(before)) || leading.test(before) ||
      (oneHan.test(before) && oneHan.test(next) && !linking.test(before) && !linking.test(next));
  }

  // phraseBreaks returns the offsets in text where a line may end beside
  // Chinese, apart from the spaces, which break by themselves.
  function phraseBreaks(text) {
    var breaks = [];
    var before = '', unit = '';
    if (!segmenter) return breaks;
    for (var part of segmenter.segment(text)) {
      var next = part.segment;
      var last = Array.from(before.slice(-2)).pop() || '';
      var first = String.fromCodePoint(next.codePointAt(0));
      var joined = false;
      if (last && (han.test(last) || han.test(first)) && !/\s/.test(last + first)) {
        if (letter.test(last) && letter.test(first)) joined = leans(before, unit, next);
        else joined = opening.test(last) || trailing.test(next) ||
          !(opening.test(first) || (closing.test(last) && letter.test(first)));
        if (!joined) breaks.push(part.index);
      }
      unit = joined ? unit + next : next;
      before = next;
    }
    return breaks;
  }

  // The running text of one block, and the nodes it is made of.
  function readBlock(block) {
    var text = '', pieces = [];
    (function walk(parent) {
      for (var node = parent.firstChild; node; node = node.nextSibling) {
        if (node.nodeType === 3) {
          if (node.data) pieces.push({ node: node, start: text.length });
          text += node.data;
        } else if (node.nodeType !== 1 || node.matches(skipped)) continue;
        else if (node.localName === 'br' || node.matches(inner)) text += '\n';
        else if (node.matches(atoms)) {
          pieces.push({ node: node, start: text.length });
          text += atom;
        } else walk(node);
      }
    })(block);
    return { text: text, pieces: pieces };
  }

  // A mark lets a line end, sets Chinese off from a Latin word or number, or
  // both. Browsers put no text-autospace gap across a <wbr>, and Safari puts
  // uneven ones, so a prepared block has the marks' gaps alone.
  function markAt(ends, spaced) {
    var line = ends ? document.createElement('wbr') : '';
    var mark = line;
    if (spaced) {
      mark = document.createElement('span');
      mark.append(line);
    }
    mark.className = spaced ? 'phrase-break phrase-gap' : 'phrase-break';
    return mark;
  }

  function unwrapBlock(block) {
    block.classList.remove('phrase-wrapped');
    if (!block.className) block.removeAttribute('class');
    var marks = block.querySelectorAll('.phrase-break');
    if (!marks.length) return;
    marks.forEach(function(mark) { mark.remove(); });
    block.normalize();
  }

  function wrapBlock(block) {
    if (block.closest(editing) || block.querySelector(editing) || /^ja\b/i.test((block.closest('[lang]') || block).lang || '')) return;
    var read = readBlock(block);
    var kana = read.text.match(/[\p{Script=Hiragana}\p{Script=Katakana}]/gu);
    // A short paragraph fits a line even on a phone; larger headings may not.
    if (read.text.length < (block.matches('p, li, dd, span') ? 16 : 8) || !/\p{Script=Han}{2}/u.test(read.text) || (kana && kana.length * 20 > read.text.length)) return;
    var ends = new Set(phraseBreaks(read.text)), marks = [];
    for (var i = 1; i < read.text.length; i++) {
      var spaced = gap.test(read.text.slice(i - 1, i + 1));
      if (spaced || ends.has(i)) marks.push({ at: i, ends: ends.has(i), spaced: spaced });
    }
    // From the end, so that the offsets before stay true.
    for (var j = read.pieces.length - 1; j >= 0; j--) {
      var piece = read.pieces[j];
      while (marks.length && marks[marks.length - 1].at >= piece.start) {
        var next = marks.pop(), mark = markAt(next.ends, next.spaced);
        if (next.at > piece.start && piece.node.nodeType === 3) piece.node.splitText(next.at - piece.start).before(mark);
        else piece.node.before(mark);
      }
    }
    block.classList.add('phrase-wrapped');
  }

  // wrapPhrases prepares the Chinese blocks in root, root itself included.
  // Blocks done before are done again, so it can follow any change.
  function wrapPhrases(root) {
    if (!segmenter || !root) return;
    var found = Array.from(root.querySelectorAll(blocks));
    if (root.nodeType === 1 && root.matches(blocks)) found.unshift(root);
    if (root.querySelector('.phrase-break')) found.forEach(unwrapBlock);
    found.forEach(wrapBlock);
  }

  // unwrapPhrases gives a block its undivided text nodes back.
  function unwrapPhrases(block) {
    if (!block.classList.contains('phrase-wrapped')) return false;
    unwrapBlock(block);
    return true;
  }

  // textRuns joins the text nodes that only a phrase break keeps apart, so a
  // search can match words across them. accept is a TreeWalker filter.
  function textRuns(root, accept) {
    var walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT, accept || null);
    var runs = [], run = null;
    while (walker.nextNode()) {
      var node = walker.currentNode, mark = node.previousSibling;
      if (run && mark && mark.nodeType === 1 && mark.matches('.phrase-break') &&
          mark.previousSibling === run.nodes[run.nodes.length - 1].node) {
        run.nodes.push({ node: node, start: run.text.length });
        run.text += node.data;
      } else runs.push(run = { text: node.data, nodes: [{ node: node, start: 0 }] });
    }
    return runs;
  }

  // runRange returns the Range from offset start to end of a text run.
  function runRange(run, start, end) {
    var range = document.createRange();
    run.nodes.forEach(function(piece) {
      var length = piece.node.length;
      if (start >= piece.start && start < piece.start + length) range.setStart(piece.node, start - piece.start);
      if (end > piece.start && end <= piece.start + length) range.setEnd(piece.node, end - piece.start);
    });
    return range;
  }

  mdpress.phraseBreaks = phraseBreaks;
  mdpress.wrapPhrases = wrapPhrases;
  mdpress.unwrapPhrases = unwrapPhrases;
  mdpress.textRuns = textRuns;
  mdpress.runRange = runRange;
})();
