/* Chinese lines that end between words. Browsers may break Chinese after any
   character, which leaves words such as 数据 with one half on each line, and
   no browser offers the Chinese counterpart of word-break: auto-phrase. The
   browser's own dictionary (Intl.Segmenter) finds the words here, a <wbr>
   marks each place a line may end, and .phrase-wrapped (reading.css) stops
   breaks anywhere else. The text itself is unchanged: copying, searching and
   textContent see the same characters. Without Intl.Segmenter the page wraps
   as it did. */
(function() {
  'use strict';
  var segmenter = null;
  try { segmenter = new Intl.Segmenter('zh', { granularity: 'word' }); } catch (_) { /* Lines break between characters. */ }

  var blocks = 'p, li, dt, dd, h1, h2, h3, h4, h5, h6, figcaption, summary, span[data-mdpress-inline], .cell-long-run, .toc-link, .nav-title, .nav-chapter';
  // Text that belongs to another block, or is not running text.
  var inner = 'address, article, aside, blockquote, details, div, dl, dt, dd, figure, figcaption, h1, h2, h3, h4, h5, h6, li, ' +
    'ol, p, pre, section, summary, table, ul, span[data-mdpress-inline], .katex-display';
  var skipped = 'button, script, style, template, .header-anchor, [aria-hidden="true"]:not(svg, img)';
  // One unit in the line, whatever is inside.
  var atoms = 'code, kbd, samp, img, svg, math, video, audio, input, .katex, .math, .mermaid';
  var editing = '.mdpress-inline-edit, .mdpress-title-field, [contenteditable="true"]';
  // A note's number stays with the word before it.
  var atom = '\uFFFC', lineEnd = '\u2029', note = '\u2060';

  var han = /\p{Script=Han}/u;
  var chinese = /[\p{Script=Han}\u3000-\u303F\uFF00-\uFF65]/u; // With its punctuation.
  var oneHan = /^\p{Script=Han}$/u;
  var opening = /[\p{Ps}\p{Pi}]/u;
  // A line may end after these when Chinese follows.
  var closing = /[\p{Pe}\p{Pf}，。、；：！？…—,.;:!?%‰\u2060]/u;
  // Where justification can add space.
  var stretches = /[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}，。、；：！？（）《》「」『』【】]/u;
  var letter = /[\p{L}\p{N}\uFFFC]/u;
  var digit = /\p{Nd}$/u;
  var ordinal = /^第?[零〇一二两三四五六七八九十百千万几半]+$/;
  var gap = /^(?:\p{Script=Han}[\p{Script=Latin}\p{Script=Greek}\p{Nd}]|[\p{Script=Latin}\p{Script=Greek}\p{Nd}]\p{Script=Han})$/u;
  // Of two marks of punctuation side by side, one blank half too many: ）：
  // Chrome closes that up by itself (text-spacing-trim), Safari and Firefox do not.
  var pair = window.CSS && CSS.supports('text-spacing-trim', 'trim-start') ? /$^/ :
    /^(?:[，。、；：）》」』】〕〉][，。、；：）》」』】〕〉（《「『【〔〈]|[（《「『【〔〈][（《「『【〔〈])$/;
  // Traditional Chinese has some of these marks in the middle of their square.
  var hant = /^zh-(?:hant|tw|hk|mo)\b/i;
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

  // The dictionary lacks much of the vocabulary of computing. These words,
  // frequent in technical books, it cuts into single characters.
  var modern = new RegExp(('上下文 马尔可夫 贝叶斯 比特币 以太坊 稳定币 智能体 大模型 区块链 工作流 提示词 关键词 关键字 代码块 供应商 初始化 归一化 适配器 ' +
    '宿主机 白名单 黑名单 时间戳 浏览器 客户端 服务端 流水线 ' +
    '调用 微调 续写 词元 文档 镜像 缓存 构建 优化 权重 字段 写入 读取 模块 站点 评测 给出 回滚 滚动 监控 校验 重试 合规 语义 沙箱 显存 路由 后续 加载 ' +
    '前缀 后缀 密钥 改动 维度 开源 插件 显式 隐式 对齐 组件 源码 回退 算力 阈值 基线 字节 链路 绑定 内核 前向 哈希 掩码 超时 客服 编程 适配 ' +
    '运维 绕过 无需 层级 标注 租户 闭环 脱敏 详见 带宽 页面 网关 对账 端口 缩放 耗时 离线 张量 链接 挂载 弃用 轻量 排查 复盘 账号 门控 叠加 ' +
    '幂等 残差 报错 拉取 联网 占比 切分 重启 音频 视频 范式 偏置 归因 分片 拼接 代币 预览 互联 灰度 进阶 图谱 冗余 私钥 公钥 封装 熔断 去重 ' +
    '语料 探针 误报 截图 兜底 余额 预留 配额 拓扑 域名 遍历 部署 渲染 迭代 线程 进程 集群').split(' ').join('|'), 'g');
  // wordsOf returns the words of text and where they start.
  function wordsOf(text) {
    var found = [], next = modern.exec(text);
    for (var part of segmenter.segment(text)) {
      var from = part.index, to = from + part.segment.length;
      while (next && from < to) {
        var start = next.index, end = start + next[0].length;
        if (start >= to) break;
        if (start > from) found.push({ index: from, segment: text.slice(from, start) });
        if (start >= from) found.push({ index: start, segment: next[0] });
        from = Math.max(from, end);
        if (end > to) break;
        next = modern.exec(text);
      }
      if (from < to) found.push({ index: from, segment: text.slice(from, to) });
    }
    modern.lastIndex = 0;
    return found;
  }

  // It also cuts a word in two for the sake of the next one (同|一个). The
  // characters on both sides make a word of their own then.
  var pairs = new Map();
  function isWord(pair) {
    if (!pairs.has(pair)) pairs.set(pair, Array.from(segmenter.segment(pair)).length === 1);
    return pairs.get(pair);
  }

  // phraseBreaks returns the offsets in text where a line may end beside
  // Chinese, apart from the spaces, which break by themselves.
  function phraseBreaks(text) {
    var breaks = [];
    var before = '', unit = '';
    if (!segmenter) return breaks;
    for (var part of wordsOf(text)) {
      var next = part.segment;
      var last = Array.from(before.slice(-2)).pop() || '';
      var first = String.fromCodePoint(next.codePointAt(0));
      var joined = false;
      if (last && (chinese.test(last) || chinese.test(first)) && !/\s/.test(last + first)) {
        if (letter.test(last) && letter.test(first)) joined = leans(before, unit, next) ||
          (han.test(last) && han.test(first) && (oneHan.test(before) || oneHan.test(next)) && isWord(last + first));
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
        else if (node.localName === 'br' || node.matches(inner)) text += lineEnd;
        else if (node.matches(atoms) || node.localName === 'sup') {
          pieces.push({ node: node, start: text.length });
          text += node.localName === 'sup' ? note : atom;
        } else walk(node);
      }
    })(block);
    return { text: text, pieces: pieces };
  }

  // A mark lets a line end, sets Chinese off from a Latin word or number, or
  // closes up two marks of punctuation. Browsers put no text-autospace gap across a <wbr>, and Safari puts
  // uneven ones, so a prepared block has the marks' gaps alone.
  function markAt(ends, spaced, closed) {
    var line = ends ? document.createElement('wbr') : '';
    var mark = line;
    if (spaced || closed) {
      mark = document.createElement('span');
      mark.append(line);
    }
    mark.className = closed ? 'phrase-break phrase-gap phrase-pair' : spaced ? 'phrase-break phrase-gap' : 'phrase-break';
    return mark;
  }

  function unwrapBlock(block) {
    if (layouts.delete(block)) {
      if (resized) resized.unobserve(block);
      if (approached) approached.unobserve(block);
    }
    block.classList.remove('phrase-wrapped', 'phrase-set');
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
    var pairs = !hant.test((block.closest('[lang]') || block).lang || '') && read.text.split('').some(function(mark, i) { return i && pair.test(read.text[i - 1] + mark); });
    if (read.text.length < (block.matches('p, li, dd, span') ? 16 : 8) && !pairs || !/\p{Script=Han}{2}/u.test(read.text) || (kana && kana.length * 20 > read.text.length)) return;
    // A word or two of Chinese in a text of another language.
    if ((read.text.match(/\p{Script=Latin}{2,}/gu) || []).length > read.text.match(/\p{Script=Han}/gu).length) return;
    var ends = new Set(phraseBreaks(read.text)), marks = [];
    for (var i = 1; i < read.text.length; i++) {
      var beside = read.text.slice(i - 1, i + 1), spaced = gap.test(beside), closed = pairs && pair.test(beside);
      if (spaced || closed || ends.has(i)) marks.push({ at: i, ends: ends.has(i), spaced: spaced, closed: closed });
    }
    // From the end, so that the offsets before stay true.
    for (var j = read.pieces.length - 1; j >= 0; j--) {
      var piece = read.pieces[j];
      while (marks.length && marks[marks.length - 1].at >= piece.start) {
        var next = marks.pop(), mark = markAt(next.ends, next.spaced, next.closed);
        if (next.at > piece.start && piece.node.nodeType === 3) piece.node.splitText(next.at - piece.start).before(mark);
        else piece.node.before(mark);
      }
    }
    block.classList.add('phrase-wrapped');
  }

  // ---- Choosing the lines of a paragraph ----
  //
  // Filled one after the other, some lines end full and others a long word
  // short, and justifying them spreads their characters unevenly. Lines are
  // chosen for the paragraph as a whole instead, as TeX does (Knuth and Plass,
  // "Breaking Paragraphs into Lines"): each way to break it costs the sum of
  // its lines' demerits, which grow steeply with the space a line has to
  // spread. An empty .phrase-line ends each line, and the browser justifies
  // it. The page fills its lines as usual where that cannot work out, and
  // without scripts, on paper and until the paragraph is measured.
  // The editable preview holds the text of a list item in an element of its own.
  var running = ':is(p, li, dd, li > span[data-mdpress-inline]).phrase-wrapped';
  var layouts = new Map();
  var resized = window.ResizeObserver && new ResizeObserver(function(entries) {
    // Choosing different line endings can change the paragraph's own height.
    // Finish delivering the size changes before writing back to those blocks.
    requestAnimationFrame(function() {
      layoutBlocks(entries.map(function(entry) { return entry.target; }));
    });
  });
  // Formulas and themes bring fonts of their own, which arrive later.
  // Safari does not tell when it has read them from the page itself.
  if (document.fonts && document.fonts.addEventListener) document.fonts.addEventListener('loadingdone', function() {
    layouts.forEach(function(layout) { layout.key = null; });
    layoutBlocks(Array.from(layouts.keys()));
  });
  window.addEventListener('load', function() { layoutBlocks(Array.from(layouts.keys())); });
  // Measuring a whole long book would hold up its first paint: with more
  // paragraphs than this, each waits until the reader comes near it.
  var many = 1200;
  var approached = window.IntersectionObserver && new IntersectionObserver(function(entries) {
    layoutBlocks(entries.filter(function(entry) { return entry.isIntersecting; }).map(function(entry) {
      approached.unobserve(entry.target);
      if (layouts.has(entry.target)) layouts.get(entry.target).waits = false;
      return entry.target;
    }));
  }, { rootMargin: '150% 0px', scrollMargin: '150% 0px' });
  // Space to spread, in ems per character:
  var spread = .15;  // TeX's stretch ratio 1;
  var tight = .12;   // up to here no break of last resort is looked for;
  var loosest = .28; // a line that needs more
  var eased = .05;   // gets hardly any, and ends short of the edge.
  var opening = /[\p{Ps}\p{Pi}]/u;

  // Where a line may end: at a mark, at a space, or inside a formula or code.
  function readBreaks(block) {
    var read = readBlock(block), parts = [], part = null;
    var pieces = read.pieces, piece = 0;
    function place(at) {
      while (piece > 0 && pieces[piece].start > at) piece--;
      while (piece + 1 < pieces.length && pieces[piece + 1].start <= at) piece++;
      return { node: pieces[piece].node, offset: at - pieces[piece].start };
    }
    for (var i = 0, room = 0; i <= read.text.length; i++) {
      var character = read.text[i];
      if (i === read.text.length || character === lineEnd) {
        if (part) { part.end = place(part.last); part.room = room; parts.push(part); part = null; }
        continue;
      }
      if (/\s/.test(character)) continue;
      if (!part) {
        room = 0;
        part = { first: i, start: place(i), breaks: [] };
      } else {
        var spaced = part.last < i - 1, here = place(i);
        var mark = !here.offset && here.node.previousSibling;
        if (!(mark && mark.nodeType === 1 && mark.matches('wbr.phrase-break, .phrase-gap:not(:empty)'))) mark = null;
        if (spaced) room++;
        if (spaced || mark) part.breaks.push({ at: i, room: room, before: place(part.last), after: here, spaced: spaced, mark: mark });
      }
      if (character === atom) insideAtom(place(i).node).forEach(function(pair) {
        part.breaks.push({ at: i, room: room, before: pair[0], after: pair[1], spaced: true, inside: true, penalty: pair[2] || 150 });
      });
      if (stretches.test(character)) room++;
      part.last = i;
    }
    return { text: read.text, parts: parts, place: place };
  }

  // A formula may break after a relation, and inline code at its spaces: a short
  // command, such as go list -m all, only where the lines would be spread far
  // without it. Rather than leave a line far from full, a long path or name
  // breaks after a mark in it.
  function insideAtom(node) {
    var pairs = [];
    if (node.matches('.katex')) {
      var bases = node.querySelectorAll('.katex-html > :is(.base, .katex-base)');
      for (var i = 1; i < bases.length; i++) pairs.push([{ node: bases[i - 1] }, { node: bases[i] }]);
    } else if (node.matches('code, kbd, samp') && node.childNodes.length === 1 && node.firstChild.nodeType === 3) {
      var split = node.textContent.length > 24 ? 150 : 400;
      for (var space of node.textContent.matchAll(/(?<=\S)\s+(?=\S)/g)) {
        pairs.push([{ node: node.firstChild, offset: space.index - 1 }, { node: node.firstChild, offset: space.index + space[0].length }, split]);
      }
      for (var mark of node.textContent.matchAll(/(?<=[^\s/._-]{3}[/._-])[^\s/._-]{3}/g)) {
        pairs.push([{ node: node.firstChild, offset: mark.index - 1 }, { node: node.firstChild, offset: mark.index }, node.textContent[mark.index - 1] === '/' ? 300 : 500]);
      }
      pairs.sort(function(a, b) { return a[1].offset - b[1].offset; });
    }
    return pairs;
  }

  // Breaks of last resort, as hyphenation is to TeX: between the words of a
  // unit that phraseBreaks keeps whole, or halfway a word of four characters.
  function addInnerBreaks(layout) {
    var penalties = new Map(), before = '';
    for (var word of wordsOf(layout.text)) {
      var next = word.segment;
      if (han.test(before.slice(-1)) && han.test(next[0]) && !trailing.test(next) && !suffix.test(next) &&
          !leading.test(before) && !ordinal.test(before) && !isWord(before.slice(-1) + next[0])) penalties.set(word.index, 30);
      if (/^\p{Script=Han}{4}$/u.test(next)) penalties.set(word.index + 2, 60);
      before = next;
    }
    layout.parts.forEach(function(part) {
      var known = part.breaks, all = [], k = 0;
      for (var at = part.first + 1; at <= part.last; at++) {
        var taken = false;
        while (k < known.length && known[k].at <= at) { taken = taken || known[k].at === at; all.push(known[k++]); }
        if (taken || !penalties.has(at)) continue;
        var from = all[all.length - 1] || { at: part.first, room: 0 };
        var here = layout.place(at), left = boxAt(here).left;
        all.push({ at: at, room: from.room + at - from.at, before: layout.place(at - 1), after: here, left: left, right: left, penalty: penalties.get(at) });
      }
      part.breaks = all.concat(known.slice(k));
    });
  }

  var ruler = document.createRange();
  function boxAt(place) {
    if (place.node.nodeType !== 3) return place.node.getBoundingClientRect();
    ruler.setStart(place.node, place.offset);
    ruler.setEnd(place.node, place.offset + 1);
    return ruler.getBoundingClientRect();
  }

  // On a touch screen a button follows a link to a chapter, and stands on the
  // line the link ends on. heldAfter finds it, for the last character of one.
  function heldAfter(place, after) {
    var link = place.node.parentElement && place.node.parentElement.closest('a[href]');
    var held = link && !(after && link.contains(after.node)) && link.nextElementSibling;
    return held && held.matches('.reader-preview-toggle') && held.getBoundingClientRect().width > 1 ? held : null;
  }
  function rightOf(place, after) {
    var held = heldAfter(place, after);
    return (held ? held.getBoundingClientRect() : boxAt(place)).right;
  }

  // chooseLines returns the lines of one part with the fewest demerits, or
  // null where something in it is wider than a line.
  function chooseLines(part, width, indent, size, margin) {
    var points = part.breaks, count = points.length;
    // Point 0 is the start, point k the kth break, and the last one the end.
    var best = [{ cost: 0, worst: 0 }];
    for (var to = 1; to <= count + 1; to++) {
      var point = points[to - 1] || part, ending = to > count;
      // An editor opened here counts the space that ends a line as part of it.
      var spare = point.inside ? .5 : point.spaced ? size * .3 : point.mark && point.mark.localName === 'span' ? size / 8 : margin;
      best[to] = null;
      for (var from = to - 1; from >= 0; from--) {
        var start = from ? points[from - 1] : part;
        var rest = width - (from ? 0 : indent) - (point.right - start.left);
        if (rest < spare) break;
        if (!best[from]) continue;
        var room = Math.max(1, point.room - (from ? start.room : 0) - 1);
        var loose = ending ? 0 : rest / size / room;
        // A last line of a single short word looks lost.
        var badness = !ending ? 100 * Math.pow(loose / spread, 3) : from && point.right - start.left < 2.5 * size ? 50 : 0;
        var cost = best[from].cost + Math.pow(1 + badness + (point.penalty || 0), 2);
        if (best[to] && best[to].cost <= cost) continue;
        best[to] = { cost: cost, from: from, point: point, worst: Math.max(loose, best[from].worst), rest: rest,
          short: ending ? Math.max(0, rest - .5) : loose > loosest ? rest - eased * size * room : 0 };
      }
    }
    if (!best[count + 1]) return null;
    var lines = [];
    for (var at = count + 1; at; at = best[at].from) lines.unshift(best[at]);
    return lines;
  }

  function choose(layout) {
    var worst = 0;
    var fits = layout.parts.every(function(part, i) {
      part.lines = chooseLines(part, layout.width, i ? 0 : layout.indent, layout.size, layout.margin);
      if (part.lines) worst = Math.max(worst, part.lines[part.lines.length - 1].worst);
      return part.lines;
    });
    return fits ? worst : Infinity;
  }

  // Whether a line ends inside a short command or a name.
  function cutsCode(layout) {
    return layout.parts.some(function(part) {
      return part.lines && part.lines.some(function(line) { return line.point.inside && line.point.penalty > 150; });
    });
  }

  function endLines(layout) {
    layout.parts.slice().reverse().forEach(function(part) {
      // From the end, so that the offsets before stay true.
      part.lines.slice().reverse().forEach(function(line) {
        var last = line.point === part, end = document.createElement('span');
        end.className = last ? 'phrase-break phrase-fill' : 'phrase-break phrase-line';
        if (line.short) end.style.paddingInlineStart = line.short.toFixed(2) + 'px';
        if (last) {
          // After the text, inside whatever holds it.
          var held = heldAfter(part.end);
          if (held) held.after(end);
          else if (part.end.node.nodeType !== 3) part.end.node.after(end);
          else if (part.end.offset + 1 < part.end.node.length) part.end.node.splitText(part.end.offset + 1).before(end);
          else part.end.node.after(end);
        } else {
          var after = line.point.after;
          // Told here, as a style sheet cannot see the text between two marks.
          if (line.point.mark && line.point.mark.matches('.phrase-gap')) end.className += ' phrase-line-gap';
          // Chrome trims a bracket that starts a line only with nothing before it.
          if (line.point.mark && line.point.mark.localName === 'wbr') line.point.mark.after(end);
          else (line.point.mark || (after.offset ? after.node.splitText(after.offset) : after.node)).before(end);
        }
        line.end = end;
        layout.ends.push(end);
      });
    });
  }

  // Chrome trims a bracket that starts a line to half its width, with fonts
  // that know how. The space it gives up goes to the end of a last line, not
  // between its characters.
  function fillTrimmed(changed) {
    var trimmed = [];
    changed.forEach(function(layout) {
      layout.parts.forEach(function(part) {
        var before = part.lines[part.lines.length - 2], point = before && before.point;
        if (point && point.wide && point.wide - boxAt(point.after).width > layout.size / 4) trimmed.push([part.lines[part.lines.length - 1], point.wide / 2]);
      });
    });
    trimmed.forEach(function(pair) {
      pair[0].short += pair[1];
      pair[0].end.style.paddingInlineStart = pair[0].short.toFixed(2) + 'px';
    });
  }

  function removeEnds(layout) {
    var split = false;
    (layout.ends || []).forEach(function(end) {
      var before = end.previousSibling, after = end.nextSibling;
      end.remove();
      if (before && after && before.nodeType === 3 && after.nodeType === 3) split = true;
    });
    // normalize moves live range endpoints into the joined text node. Copying
    // and removing its second half would collapse matches after a line break.
    if (split) layout.block.normalize();
    layout.ends = [];
    layout.block.classList.remove('phrase-set');
  }

  // A line can still be too wide for the column once the browser has rounded or
  // shaped its pieces anew, which leaves a word on a line of its own, spread
  // over all of it.
  function overflows(layout) {
    return layout.parts.some(function(part) {
      return part.lines.some(function(line, i) {
        var range = document.createRange();
        if (i) range.setStartAfter(part.lines[i - 1].end);
        else range.setStart(part.start.node, part.start.offset || 0);
        range.setEndBefore(line.end);
        var boxes = Array.from(range.getClientRects()).filter(function(box) { return box.width; });
        return boxes.length > 1 && boxes[boxes.length - 1].top >= boxes[0].bottom - 2;
      });
    });
  }

  // layoutBlocks chooses the lines of the blocks whose width or type changed.
  function layoutBlocks(blocks) {
    var changed = [];
    blocks.forEach(function(block) {
      var layout = layouts.get(block);
      if (!layout || layout.waits || !block.isConnected || block.querySelector(editing)) return;
      var style = getComputedStyle(block);
      // A paragraph that goes on over the page (pages.js) has a box on each.
      var width = (block.getClientRects()[0] || { width: 0 }).width - ['paddingLeft', 'paddingRight', 'borderLeftWidth', 'borderRightWidth'].reduce(function(sum, side) {
        return sum + parseFloat(style[side]);
      }, 0);
      var key = [style.textAlign, width.toFixed(2), style.fontSize, style.fontFamily, style.letterSpacing, style.textIndent]
        .concat(Array.from(block.querySelectorAll('img, .katex, .reader-preview-toggle'), function(held) { return held.getBoundingClientRect().width; })
          .filter(function(room) { return room > 1; })).join(); // with a mouse a preview button takes no room
      if (!(width > 0) || layout.key === key) return;
      Object.assign(layout, { block: block, key: key, width: width, size: parseFloat(style.fontSize), indent: parseFloat(style.textIndent) || 0 });
      changed.push(layout);
    });
    chooseBlocks(changed, -.01);
  }

  // chooseBlocks chooses lines that leave at least margin of the column free.
  function chooseBlocks(changed, margin) {
    changed.forEach(removeEnds);
    // Centered text, or a book's own choice, keeps the browser's lines.
    changed = changed.filter(function(layout) { return layout.key.startsWith('justify,'); });
    changed.forEach(function(layout) {
      Object.assign(layout, readBreaks(layout.block), { margin: margin });
    });
    if (!changed.length) return;
    changed.forEach(function(layout) { layout.block.classList.add('phrase-measure'); });
    changed.forEach(function(layout) {
      layout.parts.forEach(function(part) {
        part.left = boxAt(part.start).left;
        part.right = rightOf(part.end);
        part.breaks.forEach(function(point) {
          var box = boxAt(point.after);
          point.left = box.left;
          point.wide = point.mark && opening.test(layout.text[point.at]) ? box.width : 0;
          point.right = point.spaced ? rightOf(point.before, point.after)
            : point.left - (point.mark.localName !== 'span' ? 0 : point.mark.matches('.phrase-pair') ? -layout.size / 2 : layout.size / 8);
        });
      });
      layout.worst = choose(layout);
      if (layout.worst > tight || cutsCode(layout)) {
        addInnerBreaks(layout);
        layout.worst = choose(layout);
      }
    });
    changed.forEach(function(layout) {
      layout.block.classList.remove('phrase-measure');
      if (layout.worst === Infinity || layout.parts.every(function(part) { return part.lines.length < 2; })) return;
      endLines(layout);
      layout.block.classList.add('phrase-set');
    });
    changed = changed.filter(function(layout) { return layout.block.classList.contains('phrase-set'); });
    fillTrimmed(changed);
    changed = changed.filter(overflows);
    if (margin < .5) chooseBlocks(changed, .5);
    else changed.forEach(removeEnds); // The browser's own lines spread nothing.
  }

  // shownLines finds the lines the browser chose by itself, as it does on a
  // phone, in the form chooseBlocks leaves its own. It gives up where one ends
  // inside a word.
  function shownLines(layout, block) {
    if (!layout.key || !layout.key.startsWith('start,') || !block.matches(running)) return null;
    var boxes = function(place) {
      if (place.node.nodeType !== 3) return place.node.getClientRects();
      ruler.setStart(place.node, place.offset);
      ruler.setEnd(place.node, place.offset + 1);
      return ruler.getClientRects();
    };
    var read = readBreaks(block), style = getComputedStyle(block);
    var edge = block.getClientRects()[0].left + parseFloat(style.borderLeftWidth) + parseFloat(style.paddingLeft) + layout.width;
    var known = read.parts.every(function(part) {
      var from = part.start;
      part.lines = [];
      return part.breaks.concat(part).every(function(point) {
        var last = point === part, before = Array.from(boxes(last ? part.end : point.before)).pop();
        var after = last ? null : boxes(point.after)[0];
        if (!before || !last && !after) return false;
        point.right = before.right;
        if (!last) point.left = after.left;
        if (!last && after.top < before.bottom - 2) return true;
        var rest = edge - before.right, end = last ? part.end : point.before, range = document.createRange();
        if (from.node.nodeType === 3) range.setStart(from.node, from.offset);
        else range.setStartBefore(from.node);
        if (end.node.nodeType === 3) range.setEnd(end.node, end.offset + 1);
        else range.setEndAfter(end.node);
        var row = Array.from(range.getClientRects()).filter(function(box) { return box.width; });
        part.lines.push({ point: point, rest: rest, short: Math.max(0, rest - .5) });
        from = point.after;
        return row.every(function(box) { return box.top < row[0].bottom - 2; });
      });
    });
    return known ? { text: read.text, parts: read.parts, size: layout.size } : null;
  }

  // phraseLines tells an editor opening on block where its lines start: the
  // text it shows, and for each line after the first the run of text, from
  // offset from up to to, that did not fit at the end of the line before, with
  // a character to spare. parts has the lines themselves: the space each one
  // leaves, and where the next one starts, which may be inside code. A formula
  // broken over two lines has no such place, and there are no parts then.
  function phraseLines(block) {
    var layout = layouts.get(block);
    if (layout && !block.classList.contains('phrase-set')) layout = shownLines(layout, block);
    if (!layout) return null;
    var starts = [], whole = true;
    var parts = layout.parts.map(function(part) {
      return part.lines.map(function(line) {
        var point = line.point, inside = point.inside && point.before.offset !== undefined;
        if (point.inside && !inside) whole = false;
        return { short: line.short, next: point === part ? null : point.at, inside: inside ? [point.before.offset + 1, point.after.offset] : null };
      });
    });
    layout.parts.forEach(function(part) {
      part.lines.slice(0, -1).forEach(function(line) {
        var next = part.breaks.find(function(point) { return point.at > line.point.at && point.right - line.point.left > line.rest + layout.size; });
        // Inside a formula or code the editor breaks where it can.
        if (line.point.inside) return;
        starts.push({ from: line.point.at, to: next ? next.at : part.last + 1 });
      });
    });
    return { text: layout.text, starts: starts, parts: whole ? parts : null };
  }

  // How many of the blocks found fill the first screens. Told by their length,
  // as measuring them would lay out the page once more: a screen of Chinese
  // text holds fewer characters than it is pixels high.
  function firstScreens(found) {
    var count = 0;
    for (var room = window.innerHeight * 1.5; count < found.length && room > 0; count++) room -= found[count].textContent.length + 30;
    return count;
  }

  // preparePhrases marks the words in the first screens of a page that is not
  // shown yet, which needs no layout. wrapPhrases goes on from there.
  function preparePhrases(root, language) {
    if (!segmenter || /^ja\b/i.test(language || '')) return;
    var found = Array.from(root.querySelectorAll(blocks));
    // Cells are told apart once the page is shown.
    found.slice(0, firstScreens(found)).forEach(function(block) { if (!block.closest('table')) wrapBlock(block); });
  }

  // prepareAll does the same for all of a page, a little at a time. Each call
  // of what it returns works for a few milliseconds and tells whether more is left.
  function prepareAll(root, language) {
    if (!segmenter || /^ja\b/i.test(language || '')) return function() { return false; };
    var found = Array.from(root.querySelectorAll(blocks)), at = 0;
    return function() {
      for (var until = performance.now() + 8; at < found.length && performance.now() < until; at++) {
        if (!found[at].closest('table')) wrapOnce(found[at]);
      }
      return at < found.length;
    };
  }

  // wrapPhrases prepares the Chinese blocks in root, root itself included, or
  // in each of several roots.
  // Blocks done before are done again, so it can follow any change. A page
  // about to be shown fromStart needs only its first screens at once: the rest
  // follows a few blocks at a time, before the reader can get there. What was
  // prepared for this page before it was shown is not done again.
  function wrapPhrases(root, fromStart, prepared) {
    if (!segmenter || !root) return;
    var roots = [].concat(root), found = roots.flatMap(function(root) {
      return (root.nodeType === 1 && root.matches(blocks) ? [root] : []).concat(Array.from(root.querySelectorAll(blocks)));
    });
    if (!fromStart) {
      if (!prepared && roots.some(function(root) { return root.querySelector('.phrase-break'); })) found.forEach(unwrapBlock);
      wrapBlocks(found);
      return;
    }
    forgetPhrases();
    var waits = found.length > many, at = firstScreens(found), page = ++wrapping, resting = false;
    wrapBlocks(found.slice(0, at), waits);
    // Not before the page is on screen. One that is hidden draws no frames.
    if (at < found.length) {
      requestAnimationFrame(function() { setTimeout(rest); });
      setTimeout(rest, 200);
    }
    function rest() {
      if (page !== wrapping || resting) return;
      resting = true;
      (function next() {
        if (page !== wrapping) return;
        var from = at, until = performance.now() + 8;
        for (; at < found.length && performance.now() < until; at++) {
          // An editor may have come to it first.
          if (found[at].isConnected) wrapOnce(found[at]);
        }
        setLines(found.slice(from, at), waits);
        if (at < found.length) setTimeout(next);
      })();
    }
  }
  var wrapping = 0;

  // The page before is gone, with its blocks.
  function forgetPhrases() {
    layouts.forEach(function(layout, block) {
      if (block.isConnected) return;
      layouts.delete(block);
      if (resized) resized.unobserve(block);
      if (approached) approached.unobserve(block);
    });
  }

  function wrapOnce(block) { if (!block.classList.contains('phrase-wrapped')) wrapBlock(block); }

  function wrapBlocks(found, waits) {
    found.forEach(wrapOnce);
    setLines(found, waits);
  }

  function setLines(found, waits) {
    var paragraphs = found.filter(function(block) { return block.matches(running) && !block.closest('table'); });
    waits = !!approached && (waits || paragraphs.length > many);
    paragraphs.forEach(function(block) {
      layouts.set(block, { waits: waits });
      if (waits) approached.observe(block);
      if (resized) resized.observe(block);
    });
    layoutBlocks(paragraphs);
  }

  // unwrapPhrases gives a block its undivided text nodes back.
  function unwrapPhrases(block) {
    if (!block.classList.contains('phrase-wrapped')) return false;
    unwrapBlock(block);
    return true;
  }

  // Match searchText in the site index. A note, an author's emphasis and a
  // word break leave the text intact. Each block starts a separate run.
  var inlineText = /^(a|abbr|b|bdi|bdo|big|cite|code|data|del|dfn|em|font|i|ins|kbd|label|mark|q|rp|rt|ruby|s|samp|small|span|strike|strong|sub|sup|time|tt|u|var|wbr)$/;
  function textRuns(root, accept) {
    var filter = typeof accept === 'function' ? accept : accept?.acceptNode.bind(accept);
    var runs = [], run = null, space = false;
    function walk(parent) {
      for (var node = parent.firstChild; node; node = node.nextSibling) {
        if (node.nodeType === 3 && node.length) {
          if (filter && filter(node) !== NodeFilter.FILTER_ACCEPT) { run = null; continue; }
          // Keep both offsets: a line break and its indentation occupy
          // just one space in the index. Ordinary spaces need no adjustment.
          for (var part of node.data.matchAll(/\S+(?: \S+)*/g)) {
            if (!run) runs.push(run = { text: '', nodes: [] });
            else if (space || part.index) run.text += ' ';
            run.nodes.push({ node: node, start: run.text.length, offset: part.index });
            run.text += part[0];
          }
          space = /\s$/.test(node.data);
        } else if (node.nodeType === 1) {
          if (node.matches('.header-anchor,.reader-preview-toggle,.phrase-break')) continue;
          if (node.localName === 'br') { space = true; continue; }
          var block = !inlineText.test(node.localName);
          if (block) run = null;
          if (!node.matches('script,style,template,textarea,button,svg')) walk(node);
          if (block) run = null;
        }
      }
    }
    walk(root);
    return runs;
  }

  // Locate the first and last matched characters in the original nodes.
  function runRange(run, start, end) {
    function pieceAt(at) {
      var low = 0, high = run.nodes.length;
      while (low + 1 < high) {
        var middle = (low + high) >> 1;
        if (run.nodes[middle].start > at) high = middle; else low = middle;
      }
      return run.nodes[low];
    }
    var first = pieceAt(start), last = pieceAt(end - 1);
    var range = document.createRange();
    range.setStart(first.node, first.offset + start - first.start);
    range.setEnd(last.node, last.offset + end - last.start);
    return range;
  }

  mdpress.phraseBreaks = phraseBreaks;
  mdpress.wrapPhrases = wrapPhrases;
  mdpress.preparePhrases = preparePhrases;
  mdpress.prepareAllPhrases = prepareAll;
  mdpress.unwrapPhrases = unwrapPhrases;
  mdpress.forgetPhrases = forgetPhrases;
  mdpress.phraseLines = phraseLines;
  // For a caller that has changed the width, or what a line holds.
  mdpress.setPhraseLines = function(root) {
    layoutBlocks(Array.from(layouts.keys()).filter(function(block) { return !root || root.contains(block); }));
  };
  mdpress.textRuns = textRuns;
  mdpress.runRange = runRange;
})();
