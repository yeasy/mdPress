// Reader annotations live in the browser, one storage entry per mark or bookmark.
// Separate keys let different tabs annotate the same book without replacing each other's notes.
(function () {
  'use strict';

  function init() {
    const reader = window.mdpressReader;
    if (!reader || !reader.article || window.mdpressNotes) return;
    const t = (en, zh) => reader.t(en, zh);
    const leaves = document.getElementById('mdpress-leaves');
    let prefix, earlierPrefix, importKey;
    const items = new Map(), drafts = new Map(), earlier = new Map();
    const headings = new WeakMap();
    const excluded = '.page-meta,.page-nav,.build-meta,nav,aside,pre,form,[aria-hidden="true"]';
    const interactive = 'a,button,input,select,textarea,summary,[contenteditable="true"]';
    const widgets = 'script,style,svg,math,.katex,button:not(.reader-preview-toggle),input,select,textarea,[contenteditable="true"]';
    // Every section on the page: its chapter's id and its paragraphs.
    let shown = [], selected = null, frame = 0, settling = 0, pressed = false, volatile = false, reading = null;
    // The highlight whose icons are shown, the one whose bubble is open, and
    // the one that this press of the pointer closed.
    let picked = null, noted = null, dismissed = null;

    function el(tag, cls, text) {
      const node = document.createElement(tag);
      if (cls) node.className = cls;
      if (text != null) node.textContent = text;
      return node;
    }
    function button(text, action, cls = 'reader-secondary') {
      const node = el('button', cls, text);
      node.type = 'button'; node.addEventListener('click', action);
      return node;
    }
    function safeURL(raw) {
      if (typeof raw !== 'string' || !raw) return null;
      try {
        const u = new URL(raw, location.href);
        if (['http:', 'https:', 'file:'].includes(u.protocol) && u.origin === location.origin && u.protocol === location.protocol) return u;
      } catch { /* Invalid or obsolete record. */ }
      return null;
    }
    function decode(id, raw) {
      try {
        const i = JSON.parse(raw);
        if (i && i.id === id && typeof i.chapter === 'string' && typeof i.title === 'string' &&
            typeof i.url === 'string' && safeURL(i.url) &&
            (i.type === 'bookmark' || (i.type === 'mark' && typeof i.quote === 'string' && i.quote &&
             typeof i.body === 'string' && Number.isInteger(i.paragraph) && Number.isInteger(i.start)))) return i;
      } catch { /* One malformed entry must not discard the rest. */ }
      return null;
    }
    function loadEdition() {
      const keyFor = id => 'mdpress:reader-notes:v1:' + encodeURIComponent(id) + ':' + encodeURIComponent(reader.version || '') + ':';
      const scope = keyFor(reader.bookId);
      if (prefix === scope) return;
      const switching = prefix !== undefined;
      prefix = scope; items.clear(); drafts.clear(); earlier.clear(); volatile = false;
      // A legacy preview had no project identity. Never guess which of
      // several books with the same name and edition owns those notes.
      earlierPrefix = keyFor(reader.legacyBookId);
      importKey = 'mdpress:reader-import:' + earlierPrefix;
      try {
        const offerImport = earlierPrefix !== prefix && !localStorage.getItem(importKey);
        for (let n = 0; n < localStorage.length; n++) {
          const key = localStorage.key(n);
          const old = offerImport && key?.startsWith(earlierPrefix);
          if (!old && !key?.startsWith(prefix)) continue;
          const item = decode(key.slice((old ? earlierPrefix : prefix).length), localStorage.getItem(key));
          if (item) (old ? earlier : items).set(item.id, item);
        }
      } catch { volatile = true; }
      if (switching) document.dispatchEvent(new CustomEvent('reader-notes-change'));
    }
    function importEarlier() {
      try {
        for (const id of earlier.keys()) {
          const item = decode(id, localStorage.getItem(earlierPrefix + id));
          if (item && !currentItem(id)) {
            if (item.type === 'mark' && overlaps(item)) continue;
            localStorage.setItem(prefix + id, JSON.stringify(item));
            items.set(id, item);
          }
          earlier.delete(id);
        }
        // Keep the original entries intact for old pages and for recovery.
        if (!earlier.size) localStorage.setItem(importKey, reader.bookId);
        reader.notify(earlier.size
          ? t('Overlapping marks were left in the earlier notes.', '重叠的标记仍保留在旧笔记中。')
          : t('Earlier notes imported.', '已导入旧笔记。'));
      } catch {
        reader.notify(t('Import interrupted. Your earlier notes are unchanged.', '导入未完成，旧笔记已原样保留。'));
      }
      refresh(false); relist(); document.dispatchEvent(new CustomEvent('reader-notes-change'));
    }
    function persist(item, remove, message, undo) {
      if (remove) items.delete(item.id); else items.set(item.id, item);
      try {
        if (remove) localStorage.removeItem(prefix + item.id);
        else localStorage.setItem(prefix + item.id, JSON.stringify(item));
      } catch { volatile = true; }
      reader.notify(volatile ? t('Browser storage is unavailable. Changes last only on this page.', '浏览器存储不可用，本次更改仅保留在当前页面。') : message, undo);
      document.dispatchEvent(new CustomEvent('reader-notes-change'));
    }
    // A storage event can still be queued when the reader clicks. Recheck
    // the record itself before opening, replacing or deleting a note.
    function currentItem(id) {
      if (!volatile) {
        try {
          const raw = localStorage.getItem(prefix + id);
          if (raw !== JSON.stringify(items.get(id))) {
            const item = decode(id, raw);
            if (item) items.set(id, item); else items.delete(id);
          }
        } catch { volatile = true; }
      }
      return items.get(id);
    }
    function changedElsewhere() {
      refresh(false); relist();
      reader.notify(t('This mark changed in another tab. Check My notes.', '另一标签页改动了这处标记，请查看「我的笔记」。'));
    }
    function sourceInfo(node) {
      const from = reader.chapterOf(node);
      return {chapter: from.chapterId, title: from.chapterTitle, order: from.chapterNumber || 0, url: from.chapterUrl};
    }
    const paragraphsIn = chapter => shown.find(s => s.chapter === chapter)?.paragraphs || [];
    const siblings = p => shown.find(s => s.paragraphs.includes(p))?.paragraphs || [];
    function marks() {
      return Array.from(items.values()).filter(i => i.type === 'mark').sort((a,b) =>
        a.order - b.order || a.chapter.localeCompare(b.chapter) || a.paragraph - b.paragraph || a.start - b.start);
    }
    // The page no longer shows some of the line breaks of its source, which an
    // older quote still has: it gives the quote as this text has it.
    function quoteIn(text, quote) {
      if (text.includes(quote) || !quote.includes('\n')) return quote;
      const lines = quote.split('\n').map(line => line.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'));
      return text.match(new RegExp(lines.join('\\n?')))?.[0] ?? quote;
    }
    // An inserted paragraph can move an identical quote from a different
    // section into the saved position. Prefer the section, then a unique quote.
    function offsetIn(p, i) {
      const text = p.textContent;
      i = {...i, quote: quoteIn(text, i.quote)};
      if (text.slice(i.start, i.start + i.quote.length) === i.quote) return i.start;
      const pos = text.indexOf(i.quote);
      return pos >= 0 && text.indexOf(i.quote, pos + 1) === -1 ? pos : -1;
    }
    function locate(i) {
      const paragraphs = paragraphsIn(i.chapter);
      const section = safeURL(i.sectionUrl)?.hash;
      let p = paragraphs[i.paragraph];
      if (!p || (section && headings.get(p) !== section) || offsetIn(p, i) < 0) {
        let matches = paragraphs.filter(n => n.textContent.includes(quoteIn(n.textContent, i.quote)));
        if (section && matches.length > 1) matches = matches.filter(n => headings.get(n) === section);
        if (matches.length !== 1) return null;
        p = matches[0];
      }
      const start = offsetIn(p, i);
      return start < 0 ? null : {p, start, end: start + quoteIn(p.textContent, i.quote).length};
    }
    function listFor(p) {
      return Array.from(items.values()).filter(i => i.type === 'mark')
        .map(item => ({item, span: locate(item)})).filter(x => x.span?.p === p)
        .sort((a,b) => a.span.start - b.span.start);
    }
    function overlaps(i) {
      const span = locate(i);
      const found = span ? listFor(span.p).some(x => x.item.id !== i.id && x.span.start < span.end && x.span.end > span.start)
        : marks().some(x => x.id !== i.id && x.chapter === i.chapter && x.paragraph === i.paragraph &&
          x.start < i.start + i.quote.length && x.start + x.quote.length > i.start);
      if (found) reader.notify(t('The selection overlaps an existing mark. Click that mark or select a separate passage.', '选区与已有标记部分重叠。可点击原标记，或另选一段文字。'));
      return found;
    }

    // Adding or removing a mark replaces text nodes. Keep the search ranges
    // themselves: the current hit and the page layout refer to the same range.
    function searchRanges(p) {
      const found = [];
      for (const name of ['mdpress-search', 'mdpress-folder-result']) {
        for (const range of window.CSS?.highlights?.get(name) || []) {
          if (range.collapsed || !p.contains(range.commonAncestorContainer)) continue;
          const before = document.createRange();
          before.selectNodeContents(p);
          before.setEnd(range.startContainer, range.startOffset);
          const start = before.toString().length;
          found.push({range, p, start, end: start + range.toString().length});
        }
      }
      return found;
    }
    function render(p, entries) {
      const matches = searchRanges(p);
      // Only unwrap our own nodes. Authored links, emphasis, inline code and
      // event handlers stay attached to their original DOM elements.
      // Phrase breaks come off first: a highlight is one mark, not one per word.
      const wrapped = mdpress.unwrapPhrases(p);
      for (const mark of p.querySelectorAll('mark.reader-mark[data-reader-note]')) mark.replaceWith(...mark.childNodes);
      p.normalize();
      if (entries.length) markPassages(p, entries);
      if (wrapped) mdpress.wrapPhrases(p);
      for (const match of matches) setRange(match, match.range);
    }
    function markPassages(p, entries) {
      const walker = document.createTreeWalker(p, NodeFilter.SHOW_TEXT);
      const nodes = [];
      for (let n = walker.nextNode(); n; n = walker.nextNode()) nodes.push(n);
      let offset = 0;
      const accessible = new Set(), ends = new Map();
      for (const node of nodes) {
        const value = node.data, end = offset + value.length;
        const hits = entries.filter(x => x.span.start < end && x.span.end > offset);
        if (hits.length && !node.parentElement.closest(widgets)) {
          const frag = document.createDocumentFragment(); let cursor = 0;
          for (const {item, span} of hits) {
            const from = Math.max(cursor, 0, span.start - offset), to = Math.min(value.length, span.end - offset);
            if (to <= from) continue;
            frag.append(value.slice(cursor, from));
            const mark = el('mark', 'reader-mark' + (item.body ? ' has-note' : ''), value.slice(from, to));
            mark.dataset.readerNote = item.id;
            // A link inside a highlighted passage still navigates to its target.
            if (!node.parentElement.closest(interactive)) {
              mark.setAttribute('role', 'button');
              mark.setAttribute('aria-label', (item.body ? t('Open note: ', '打开笔记：') : t('Highlight: ', '高亮：')) + item.quote);
              mark.tabIndex = accessible.has(item.id) ? -1 : 0; accessible.add(item.id);
            }
            if (item.body) ends.set(item.id, mark);
            frag.append(mark); cursor = to;
          }
          frag.append(value.slice(cursor)); node.replaceWith(frag);
        }
        offset = end;
      }
      // A dot where a note's passage ends, which takes no room in the line.
      for (const mark of ends.values()) mark.classList.add('note-end');
    }
    function updateParagraph(item) {
      const target = locate(item);
      if (target) render(target.p, listFor(target.p));
    }
    // The text of a passage as a range, whether or not it is marked.
    function rangeOf(i) {
      const place = locate(i);
      return place && setRange(place, document.createRange());
    }
    function setRange(place, range) {
      const walker = document.createTreeWalker(place.p, NodeFilter.SHOW_TEXT);
      let offset = 0, started = false;
      for (let n = walker.nextNode(); n; offset += n.length, n = walker.nextNode()) {
        if (!started && place.start < offset + n.length) { range.setStart(n, place.start - offset); started = true; }
        if (started && place.end <= offset + n.length) { range.setEnd(n, place.end - offset); return range; }
      }
      return null;
    }
    // Where a range shows on the page; nothing when it is out of sight.
    function visibleRects(range) {
      const view = mdpress.pages.active ? leaves.getBoundingClientRect() : {left: 0, right: innerWidth};
      const rects = Array.from(range.getClientRects()).filter(r => r.width && r.height && r.right > view.left && r.left < view.right);
      return !rects.length || rects.at(-1).bottom < 0 || rects[0].top > innerHeight ? [] : rects;
    }
    function markOf(i) { return Array.from(document.querySelectorAll('mark.reader-mark')).find(n => n.dataset.readerNote === i.id); }

    // A selection is saved as text offsets before focus moves to the toolbar.
    const tools = el('div', 'reader-selection-tools');
    tools.setAttribute('role', 'toolbar'); tools.setAttribute('aria-label', t('Selected text', '选段操作')); tools.hidden = true;
    // Small icons in the margin, named by their tooltips: most selections are
    // made to copy or only to follow the text.
    const icons = {
      copy: 'M9 9h11v11H9zM15 9V4H4v11h5',
      done: 'm5 12.5 4.5 4.5L19 7.5',
      highlight: 'm9 15-4 4H3m6-4-1-4 9-8 4 4-8 9zM13 20h8',
      remove: 'm9 15-4 4H3m6-4-1-4 9-8 4 4-8 9zM13 20h8M4 4l16 16',
      trash: 'M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v5m4-5v5',
      note: 'M20 11v9H4V4h9m-4 11 1-4 8.5-8.5 3 3L13 14z',
      ask: 'M3 4h18v13H9l-6 4zM7 9h10m-10 4h6',
    };
    function named(b, icon, label) {
      if (b.getAttribute('aria-label') === label) return;
      b.title = label; b.setAttribute('aria-label', label);
      b.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="' + icons[icon] + '"/></svg>';
    }
    const actions = {};
    for (const [action, label] of [['copy', t('Copy', '复制')], ['highlight', t('Highlight', '高亮')], ['note', t('Add note', '写笔记')], ['ask', t('Ask about this', '问这段')]]) {
      const b = actions[action] = button('', e => act(action, !e.detail), 'reader-selection-action');
      b.dataset.action = action; named(b, action, label); tools.append(b);
    }
    // Only ordinary text within one paragraph can be marked; any text can be
    // copied. A passage already highlighted offers to take that back.
    function offer() {
      const mark = selected?.mark;
      actions.note.hidden = !selected?.quote && !mark;
      actions.highlight.hidden = actions.note.hidden || !!mark?.body;
      if (mark) named(actions.highlight, 'remove', t('Remove highlight', '取消高亮'));
      else named(actions.highlight, 'highlight', t('Highlight', '高亮'));
      named(actions.note, 'note', mark?.body ? t('Edit note', '编辑笔记') : t('Add note', '写笔记'));
      actions.ask.hidden = !selected?.quote || !reader.aiEnabled();
    }
    offer(); document.body.append(tools);
    function hide() { clearTimeout(settling); settling = 0; tools.hidden = true; selected = picked = null; }
    function clear() {
      hide();
      document.dispatchEvent(new Event('reader-selection-clear'));
      window.getSelection()?.removeAllRanges();
    }
    function capture() {
      const sel = window.getSelection();
      const chosen = sel?.rangeCount && !sel.isCollapsed ? sel.getRangeAt(0) : window.__mdpressSelectionRange?.();
      if (chosen) picked = null;
      const range = chosen || (picked && rangeOf(picked));
      if (!range) { if (!tools.contains(document.activeElement)) hide(); return; }
      const element = n => n.nodeType === Node.ELEMENT_NODE ? n : n.parentElement;
      const start = element(range.startContainer), finish = element(range.endContainer);
      const text = (sel.isCollapsed && window.__mdpressSelectionText?.() || sel.toString() || range.toString()).trim();
      // Code has a copy button of its own.
      const elsewhere = n => !n || !mdpress.sections.of(n) || n.closest('[contenteditable="true"], pre, .page-nav');
      if (!text || elsewhere(start) || elsewhere(finish)) { hide(); return; }
      const rects = visibleRects(range);
      if (!rects.length) { hide(); return; }
      const p = start.closest('p'), paragraphs = siblings(p);
      if (!p || p !== finish.closest('p') || !paragraphs.length || Array.from(p.querySelectorAll(widgets)).some(n => range.intersectsNode(n))) selected = {text};
      else {
        const before = document.createRange(); before.selectNodeContents(p); before.setEnd(range.startContainer, range.startOffset);
        const raw = range.toString(), quote = raw.trim();
        const heading = reader.headingFor(p);
        selected = {...sourceInfo(p), text, paragraph: paragraphs.indexOf(p), start: before.toString().length + raw.indexOf(quote),
          heading: heading?.label || '', sectionUrl: safeURL(heading?.url)?.href || '', quote};
        if (!picked && p.querySelector('mark.reader-mark')) {
          selected.mark = listFor(p).find(x => x.span.start === selected.start && x.span.end === selected.start + quote.length)?.item;
        }
      }
      if (picked) selected.mark = picked;
      if (tools.hidden) named(actions.copy, 'copy', t('Copy', '复制'));
      offer(); tools.hidden = false;
      place(rects, finish);
    }
    // Beside the last selected line, in the margin of its column, so that no
    // text is covered. Without a margin, and for a finger, below that line.
    function place(rects, finish) {
      // The columns are those of the box around the sections in two pages.
      const last = rects.at(-1), article = mdpress.sections.of(finish), pages = mdpress.pages.active, box = pages ? leaves : article;
      const bounds = box.getBoundingClientRect(), style = getComputedStyle(box);
      let block = finish;
      while (block.parentElement && block.parentElement !== article) block = block.parentElement;
      const column = Array.from(block.getClientRects()).find(r => last.left >= r.left - 1 && last.left < r.right) || bounds;
      const edge = pages ? column.right : bounds.right - parseFloat(style.paddingRight);
      const page = leaves.parentElement.getBoundingClientRect().right;
      const limit = !pages ? bounds.right : edge < bounds.right - 2 ? edge + parseFloat(style.columnGap) : page;
      tools.classList.add('beside');
      const beside = matchMedia('(hover: hover)').matches && edge + tools.offsetWidth + 8 <= Math.min(limit, innerWidth);
      tools.classList.toggle('beside', beside);
      const width = tools.offsetWidth, height = tools.offsetHeight;
      const x = beside ? edge + 6 : last.right - width / 2;
      const y = beside ? last.top + last.height / 2 - 19 : last.bottom + height + 12 < innerHeight ? last.bottom + 6 : rects[0].top - height - 6;
      tools.style.left = Math.max(6, Math.min(innerWidth - width - 6, x)) + 'px';
      tools.style.top = Math.max(6, Math.min(innerHeight - height - 6, y)) + 'px';
    }
    // The icons come once the selection has settled, and never under the
    // pointer that is making it. Shown already, they follow the text.
    function schedule() {
      if (pressed) return;
      if (!tools.hidden) { if (!frame) frame = requestAnimationFrame(() => { frame = 0; if (!tools.hidden) capture(); }); return; }
      clearTimeout(settling);
      settling = setTimeout(() => { settling = 0; if (!pressed) capture(); }, 300);
    }
    // A highlight without a note answers a click with the same icons.
    function pick(i, byKeyboard) {
      clear(); picked = i; capture();
      if (byKeyboard && !tools.hidden) tools.querySelector('button').focus();
    }
    function act(action, byKeyboard) {
      if (action === 'copy') {
        if (selected) mdpress.copyText(selected.text, () => {
          named(actions.copy, 'done', t('Copied', '已复制'));
          settling = setTimeout(hide, 900);
        });
        return;
      }
      const target = selected; clear(); if (!target?.quote && !target?.mark) return;
      const {mark, ...passage} = target;
      const p = mark ? locate(mark)?.p : paragraphsIn(passage.chapter)[passage.paragraph];
      if (!p) return;
      if (action === 'ask') { if (reader.aiEnabled()) reader.ask(passage.quote, p); return; }
      if (mark) { if (action === 'note') openNote(mark, true); else remove(mark, byKeyboard); return; }
      if (overlaps(passage)) return;
      // A draft and a highlight for the same words become one mark.
      const id = draftOf(passage)?.item.id || 'n-' + (window.crypto?.randomUUID?.() || Date.now().toString(36) + Math.random().toString(36).slice(2));
      const i = {...passage, id, type:'mark', body:''};
      if (action === 'note') openNote(i, true);
      else if (currentItem(id)) changedElsewhere();
      else { persist(i, false, t('Highlight saved.', '高亮已保存。')); updateParagraph(i); relist(); }
    }
    // Takes a mark away at once, with its note; the message offers it back.
    function remove(i, byKeyboard) {
      if (JSON.stringify(currentItem(i.id)) !== JSON.stringify(i)) { changedElsewhere(); return; }
      const p = locate(i)?.p, edition = prefix;
      persist(i, true, i.body ? t('Note deleted.', '笔记已删除。') : t('Highlight removed.', '已取消高亮。'), {label: t('Undo', '撤销'), run() {
        if (prefix !== edition) return;
        if (currentItem(i.id)) { changedElsewhere(); return; }
        if (overlaps(i)) return;
        persist(i, false, i.body ? t('Note restored.', '笔记已恢复。') : t('Highlight restored.', '高亮已恢复。'));
        updateParagraph(i); relist();
      }});
      if (p) render(p, listFor(p));
      if (reading === i.id) stopReading();
      relist();
      // The mark had the focus. The place in the text stays.
      if (p && byKeyboard) { byKey = true; p.focus({preventScroll:true}); byKey = false; }
    }

    function locationLabel(i) { return i.heading && i.heading !== i.title ? i.title + ' · ' + i.heading : i.title; }
    function quote(i) { return el('blockquote', 'reader-note-quote', i.quote); }
    function samePassage(a, b) {
      return a.chapter === b.chapter && a.paragraph === b.paragraph && a.start === b.start && a.quote === b.quote;
    }
    function draftOf(i) {
      return Array.from(drafts.values()).find(d => samePassage(d.item, i));
    }
    function noteFor(i) {
      const draft = draftOf(i);
      if (draft) return draft.item;
      const existed = items.has(i.id) || i.body;
      const current = currentItem(i.id);
      if (!current && existed) { changedElsewhere(); return null; }
      return current || i;
    }
    // The field for a note with its buttons, in the bubble or in My notes.
    function editor(i, done) {
      const field = el('textarea', 'reader-note-input'), warning = el('div', 'reader-note-body');
      warning.hidden = true; warning.setAttribute('role', 'alert');
      const draft = draftOf(i), original = draft ? draft.original : items.get(i.id), edition = prefix;
      let expected = original;
      field.rows = 4; field.value = draft?.body ?? i.body;
      field.setAttribute('aria-label', t('Your note', '笔记内容')); field.placeholder = t('Write a note…', '写下想法…');
      const submit = button(t('Save note', '保存笔记'), e => {
        const body = field.value.trim(); if (!body) return;
        if (edition !== prefix) { changedElsewhere(); return; }
        let current = currentItem(i.id);
        if (!current && !original) {
          // Another tab may have marked these words under its own id.
          const same = marks().find(item => samePassage(item, i));
          if (same) current = currentItem(same.id);
        }
        // A plain highlight added to a new draft has no text to lose.
        const highlighted = !original && current && !current.body && samePassage(current, i);
        if (!highlighted && JSON.stringify(current) !== JSON.stringify(expected)) {
          expected = current;
          warning.hidden = false;
          warning.textContent = current
            ? t('The saved note changed in another tab. Compare it before replacing it.\n', '另一标签页更新了笔记。请核对以下内容，再决定是否替换。\n') + current.body
            : t('The mark was deleted in another tab. Save again to restore it.', '另一标签页删除了标记。再次保存可恢复。');
          submit.textContent = current ? t('Replace saved note', '替换已存笔记') : t('Restore note', '恢复笔记');
          if (bubble.contains(field)) placeNote();
          return;
        }
        if (!current && overlaps(i)) return;
        const saved = {...(current || i), body};
        drafts.delete(i.id); persist(saved, false, t('Note saved.', '笔记已保存。')); updateParagraph(saved); done(!e.detail);
      }, 'reader-primary');
      submit.disabled = !field.value.trim();
      field.addEventListener('input', () => {
        submit.disabled = !field.value.trim();
        if (field.value !== i.body && field.value.trim()) drafts.set(i.id, {item:i, body:field.value, original});
        else drafts.delete(i.id);
      });
      field.addEventListener('keydown', e => {
        if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') { e.preventDefault(); if (!e.repeat) submit.click(); }
      });
      const buttons = el('div', 'reader-note-actions');
      buttons.append(button(t('Cancel', '取消'), e => { drafts.delete(i.id); done(!e.detail); }, 'reader-text-action'), submit);
      return {field, warning, buttons};
    }
    // My notes edits in place of its list: the passage may be in another chapter.
    function edit(i) {
      i = noteFor(i); if (!i) return;
      const panel = reader.openPanel(i.body ? t('Edit note', '编辑笔记') : t('Write a note', '写笔记'), 'reader-notes');
      const {field, warning, buttons} = editor(i, () => list());
      panel.append(el('p','reader-note-meta',locationLabel(i)), quote(i), field, warning, buttons); field.focus();
    }

    // A note opens in a bubble at its passage, and is written there too. The
    // text around it does not move.
    const bubble = el('div', 'reader-note-bubble');
    bubble.setAttribute('role', 'dialog'); bubble.tabIndex = -1; bubble.hidden = true; document.body.append(bubble);
    // Its keys are not the page's shortcuts.
    bubble.addEventListener('keydown', e => e.stopPropagation());
    let above = false;
    const writing = () => !!bubble.querySelector('.reader-note-input');
    const unsaved = () => !!noted && writing() && drafts.has(noted.id);
    function outline(range) {
      if (!window.CSS?.highlights || typeof Highlight !== 'function') return;
      if (range) CSS.highlights.set('reader-note-target', new Highlight(range)); else CSS.highlights.delete('reader-note-target');
    }
    function openNote(i, write = false, byKeyboard = false) {
      closeNote(); clear();
      i = noteFor(i); if (!i) return;
      const range = rangeOf(i); if (!range) { if (write) edit(i); return; }
      noted = i; write = write || drafts.has(i.id);
      bubble.setAttribute('aria-label', write ? t('Write a note', '写笔记') : t('Note', '笔记'));
      if (write) {
        const {field, warning, buttons} = editor(i, byKey => { closeNote(); if (byKey) markOf(i)?.focus({preventScroll:true}); });
        field.addEventListener('input', placeNote);
        bubble.replaceChildren(field, warning, buttons);
        // A new note has no mark yet: its passage shows while it is written.
        if (!items.has(i.id)) outline(range);
      } else {
        const row = el('div', 'reader-note-icons'), icon = (name, label, run) => {
          const b = button('', run, 'reader-note-icon'); named(b, name, label); row.append(b); return b;
        };
        icon('note', t('Edit note', '编辑笔记'), () => openNote(i, true));
        const copy = icon('copy', t('Copy note', '复制笔记'), () => mdpress.copyText(i.body, () => {
          named(copy, 'done', t('Copied', '已复制')); setTimeout(() => named(copy, 'copy', t('Copy note', '复制笔记')), 900);
        }));
        icon('trash', t('Delete note', '删除笔记'), e => { closeNote(); remove(i, !e.detail); });
        bubble.replaceChildren(el('div', 'reader-note-body', i.body), row);
      }
      bubble.hidden = false; bubble.scrollTop = 0;
      const rects = visibleRects(range), height = bubble.offsetHeight;
      above = !!rects.length && rects.at(-1).bottom + height + 14 > innerHeight && rects[0].top - height - 14 > 0;
      placeNote();
      if (write) { const field = bubble.querySelector('textarea'); field.focus({preventScroll:true}); field.setSelectionRange(field.value.length, field.value.length); }
      else if (byKeyboard) bubble.querySelector('button').focus({preventScroll:true});
    }
    // An unfinished note stays with the reader's drafts.
    function closeNote() {
      if (!noted) return;
      if (unsaved()) reader.notify(t('The unfinished note is kept in My notes.', '未写完的笔记已留在「我的笔记」中。'));
      noted = null; bubble.hidden = true; bubble.replaceChildren(); outline(null);
    }
    // Below the passage, or above it near the foot of the window. On a phone
    // the style sheet puts it at the foot of the screen.
    function placeNote() {
      if (!noted) return;
      const range = rangeOf(noted), rects = range ? visibleRects(range) : [];
      if (!rects.length) { if (!writing()) closeNote(); return; }
      const width = bubble.offsetWidth, height = bubble.offsetHeight, line = above ? rects[0] : rects.at(-1);
      const x = line.left + line.width / 2 - width / 2, y = above ? line.top - height - 8 : line.bottom + 8;
      // Within the column of the text, where that is wide enough.
      const column = Array.from(locate(noted).p.getClientRects()).find(r => line.left >= r.left - 1 && line.left < r.right);
      const fits = column && column.width >= width, left = fits ? column.left : 12, right = fits ? column.right : innerWidth - 12;
      bubble.style.left = Math.max(left, Math.min(right - width, x)) + 'px';
      bubble.style.top = Math.max(12, Math.min(innerHeight - height - 12, y)) + 'px';
    }
    // After the sections on the page or their notes changed.
    function keepNote() {
      if (!noted) return;
      if (writing() ? locate(noted) : items.get(noted.id) === noted) placeNote(); else closeNote();
    }
    // Of the section given, or of the one being read.
    function bookmarkID(section) { return 'b-' + reader.chapterOf(section).chapterId; }
    function isBookmarked(section) { return items.has(bookmarkID(section)); }
    function bookmark(section) {
      const active = isBookmarked(section);
      persist({...sourceInfo(section), id:bookmarkID(section), type:'bookmark'}, active,
        active ? t('Bookmark removed.', '已取消本章收藏。') : t('Chapter bookmarked.', '已收藏本章。'));
      return !active;
    }

    const bar = el('div','reader-reread-bar');
    bar.setAttribute('role','region'); bar.setAttribute('aria-label',t('Reread highlights','沿划线重读')); bar.hidden = true;
    const previous = button(t('Previous','上一条'), () => step(-1)), next = button(t('Next','下一条'), () => step(1));
    const progress = el('span','reader-reread-progress'); progress.setAttribute('aria-live','polite');
    bar.append(previous, progress, next, button(t('Finish','结束重读'), () => stopReading(true))); document.body.append(bar);
    function step(delta) {
      const sequence = marks(), index = sequence.findIndex(i => i.id === reading);
      if (index >= 0 && sequence[index + delta]) jump(sequence[index + delta], true);
    }
    function stopReading(focusPassage = false) {
      const last = reading; reading = null; bar.hidden = true;
      if (location.hash.startsWith('#mdpress-reread-')) history.replaceState(history.state, '', location.pathname + location.search);
      if (focusPassage && last) focusMark(items.get(last));
    }
    function focusMark(i) {
      if (!i) return;
      const place = locate(i);
      if (!place) { reader.notify(t('The passage has moved. Its quotation is still in My notes.', '原文位置已变动，摘录仍保存在「我的笔记」中。')); return; }
      const mark = Array.from(place.p.querySelectorAll('mark.reader-mark')).find(n => n.dataset.readerNote === i.id);
      const target = mark || place.p;
      if (!target.hasAttribute('tabindex')) target.tabIndex = -1;
      target.focus({preventScroll:true}); reader.show(target, {block:'center', behavior:'instant'});
    }
    function land(i, reread, focus = true) {
      reading = reread ? i.id : null; bar.hidden = !reread;
      if (reread) {
        const sequence = marks(), index = sequence.findIndex(x => x.id === i.id);
        previous.disabled = index <= 0; next.disabled = index === sequence.length - 1;
        progress.textContent = t('Highlight ', '划线 ') + (index + 1) + ' / ' + sequence.length;
      }
      if (!focus) return;
      const hash = location.hash;
      requestAnimationFrame(() => {
        if (location.hash === hash && i.chapter === reader.chapterId) focusMark(i);
      });
    }
    function jump(i, reread = false) {
      const url = safeURL(i.url); if (!url) return;
      url.hash = (reread ? 'mdpress-reread-' : 'mdpress-mark-') + i.id;
      reader.closePanel(); clear();
      if (i.chapter !== reader.chapterId) {
        if (!window.__mdpressNavigate(url.href)) location.assign(url);
        return;
      }
      window.__mdpressPushHash(url.hash);
      land(i, reread);
    }
    function readHash() {
      const match = /^#mdpress-(reread|mark)-(n-[\w-]+)$/.exec(location.hash);
      const i = match && items.get(match[2]);
      // History owns the reading position. An explicit jump always refocuses the mark.
      if (i && i.chapter === reader.chapterId) land(i, match[1] === 'reread', !window.__mdpressHasSavedScroll());
      else { reading = null; bar.hidden = true; }
    }
    // Text from the book reads as it does there. Only what Markdown would take
    // for its own marks is escaped.
    function plain(text) {
      return String(text).replace(/[\\`*_\[\]<]|~(?=~)|&(?=#?\w+;)/g, '\\$&')
        .replace(/^(\s*)([#>+=-])/, '$1\\$2').replace(/^(\s*\d+)([.)])(?=\s|$)/, '$1\\$2');
    }
    // The book, its chapters and their sections, each linked to its place, with
    // the passages in reading order. A note stands below its passage as it was
    // written.
    function exportMarkdown(collection) {
      const line = text => plain(String(text).trim()).replace(/\s+/g, ' ');
      const linked = (text, raw) => { const url = safeURL(raw); return url ? '[' + line(text) + '](<' + url.href + '>)' : line(text); };
      const book = document.querySelector('meta[property="og:site_name"]')?.content.trim() || '';
      const lines = ['# ' + (book ? line(book) + ' · ' : '') + t('My notes', '我的笔记'), ''];
      const chapters = new Map();
      for (const i of Array.from(collection.values()).sort((a,b) => a.order - b.order || (a.paragraph ?? -1) - (b.paragraph ?? -1) || (a.start || 0) - (b.start || 0))) {
        if (!chapters.has(i.chapter)) chapters.set(i.chapter, []);
        chapters.get(i.chapter).push(i);
      }
      for (const kept of chapters.values()) {
        const url = safeURL(kept[0].url);
        lines.push('## ' + linked(kept[0].title, url && url.href), '');
        let section = '';
        for (const i of kept) {
          if (i.type === 'bookmark') { lines.push('*' + t('Chapter bookmark','章节收藏') + '*', ''); continue; }
          const heading = i.heading && i.heading !== i.title ? i.heading : '';
          if (heading && heading !== section) lines.push('### ' + linked(heading, i.sectionUrl || i.url), '');
          section = heading || section;
          lines.push(...i.quote.split(/\r?\n/).map(part => ('> ' + plain(part)).trimEnd()), '');
          if (i.body.trim()) lines.push(i.body.trim(), '');
        }
      }
      const blob = new Blob([lines.join('\n')], {type:'text/markdown;charset=utf-8'});
      const href = URL.createObjectURL(blob), link = el('a');
      link.download = (book.replace(/[\\/:*?"<>|\s]+/g, ' ').trim() || 'mdPress') + t('-notes','-笔记') + '.md'; link.href = href; document.body.append(link); link.click(); link.remove();
      setTimeout(() => URL.revokeObjectURL(href), 1000);
    }
    // Shows a change in My notes, where that is open.
    function relist() {
      const body = document.getElementById('reader-panel-body');
      if (!body.querySelector('.reader-notes-list') || document.getElementById('reader-panel').hidden) return;
      const top = body.scrollTop;
      showList(body); body.scrollTop = top;
    }
    function list() {
      closeNote(); clear();
      showList(reader.openPanel(t('My notes','我的笔记'),'reader-notes'));
    }
    function showList(host) {
      const records = marks(), panel = el('div','reader-notes-list');
      host.replaceChildren(panel);
      if (volatile) panel.append(el('p','reader-note-meta',t('Browser storage is unavailable. Changes last only on this page.', '浏览器存储不可用，本次更改仅保留在当前页面。')));
      if (earlier.size) {
        const card = el('div', 'reader-note-card');
        card.append(el('p', 'reader-note-meta', t('Earlier notes share this title and edition. Import them only if they belong to this book.', '此浏览器中有同名同版本的旧笔记。确认属于本书后再导入。')),
          button(t('Export earlier notes', '导出旧笔记'), () => exportMarkdown(earlier), 'reader-text-action'),
          button(t('Import earlier notes', '导入旧笔记'), importEarlier));
        panel.append(card);
      }
      if (items.size) {
        const actions = el('div','reader-note-actions reader-notes-actions');
        if (records.length) actions.append(button(t('Reread highlights','沿划线重读'), () => jump(records[0], true), 'reader-primary'));
        actions.append(button(t('Export Markdown','导出 Markdown'), () => exportMarkdown(items)));
        panel.append(actions);
      }
      for (const [id, d] of drafts) {
        const card = el('article','reader-note-card');
        card.append(el('p','reader-note-meta',t('Unsaved draft · ','本页草稿 · ') + locationLabel(d.item)), quote(d.item),
          el('p','reader-note-body',d.body), button(t('Continue writing','继续写'), () => edit(d.item), 'reader-text-action'),
          button(t('Discard draft','丢弃草稿'), () => { drafts.delete(id); list(); }, 'reader-text-action')); panel.append(card);
      }
      const bookmarks = Array.from(items.values()).filter(i => i.type === 'bookmark').sort((a,b) => a.order - b.order);
      for (const i of bookmarks) {
        const card = el('article','reader-note-card');
        const a = el('a','reader-text-action',t('Read chapter','阅读本章')); a.href = i.url;
        a.addEventListener('click', e => {
          if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
          if (window.__mdpressNavigate(a.href)) { e.preventDefault(); reader.closePanel(); }
        });
        card.append(el('p','reader-note-meta',t('Chapter bookmark','章节收藏')), el('strong','',i.title), a,
          button(t('Remove bookmark','取消收藏'), () => { persist(i, true, t('Bookmark removed.','已取消本章收藏。')); list(); }, 'reader-text-action'));
        panel.append(card);
      }
      for (const i of records) {
        const card = el('article','reader-note-card'), actions = el('div','reader-note-actions');
        card.append(el('p','reader-note-meta',(i.body ? t('Note · ','笔记 · ') : t('Highlight · ','高亮 · ')) + locationLabel(i)), quote(i));
        if (i.body) card.append(el('p','reader-note-body',i.body));
        actions.append(button(t('Go to passage','回到原文'), () => jump(i), 'reader-text-action'),
          button(i.body ? t('Edit note','编辑笔记') : t('Add note','写笔记'), () => edit(i), 'reader-text-action'),
          button(i.body ? t('Delete note','删除笔记') : t('Remove highlight','取消高亮'), () => remove(i), 'reader-text-action'));
        card.append(actions); panel.append(card);
      }
      if (!panel.querySelector('.reader-note-card')) panel.append(el('p','reader-notes-empty',
        t('Select text in a paragraph to highlight or annotate it, or bookmark a chapter.', '选中段落中的文字即可高亮或写笔记，也可以收藏整章。')));
    }
    function refresh(restoreHash = true) {
      hide();
      scan();
      if (restoreHash) readHash();
    }
    // Finds the paragraphs of every section and shows what is marked in them.
    function scan() {
      loadEdition();
      shown = reader.sections.map(section => ({chapter: reader.chapterOf(section).chapterId, paragraphs: paragraphsOf(section)}));
      const groups = new Map();
      for (const i of items.values()) {
        const span = i.type === 'mark' && locate(i); if (!span) continue;
        if (!groups.has(span.p)) groups.set(span.p, []);
        groups.get(span.p).push({item:i, span});
      }
      for (const p of shown.flatMap(s => s.paragraphs)) {
        const entries = groups.get(p);
        if (entries || p.querySelector('mark.reader-mark')) render(p, (entries || []).sort((a,b) => a.span.start - b.span.start));
      }
      keepNote();
    }
    function paragraphsOf(article) {
      const paragraphs = [];
      let section = '';
      for (const p of article.querySelectorAll('p,' + reader.headingSelector)) {
        if (p.tagName !== 'P') { section = '#' + encodeURIComponent(reader.idOf(p)); continue; }
        if (p.closest(excluded)) continue;
        paragraphs.push(p);
        headings.set(p, section);
        if (!p.hasAttribute('tabindex')) {
          p.dataset.readerParagraph = ''; p.tabIndex = -1;
          p.setAttribute('aria-keyshortcuts', 'ArrowUp ArrowDown Shift+ArrowLeft Shift+ArrowRight');
        }
      }
      // One tab stop for the prose. Arrow keys move between paragraphs while
      // the book's own links and other controls retain their normal tab order.
      const managed = paragraphs.filter(p => p.hasAttribute('data-reader-paragraph'));
      if (managed.length && !managed.some(p => p.tabIndex === 0)) managed[0].tabIndex = 0;
      return paragraphs;
    }

    tools.addEventListener('pointerdown', e => { if (e.button === 0) e.preventDefault(); });
    tools.addEventListener('focusout', e => { if (e.relatedTarget && !tools.contains(e.relatedTarget) && !tools.hidden) clear(); });
    document.addEventListener('pointerdown', e => {
      if (tools.contains(e.target)) return;
      dismissed = (picked || noted)?.id;
      pressed = e.button === 0; hide();
      // Text being written stays until it is saved or put away.
      if (!bubble.contains(e.target) && !unsaved()) closeNote();
    });
    for (const type of ['pointerup', 'pointercancel']) document.addEventListener(type, () => { if (pressed) { pressed = false; schedule(); } }, true);
    document.addEventListener('selectionchange', schedule);
    window.addEventListener('resize', () => { if (!tools.hidden) schedule(); placeNote(); });
    document.addEventListener('scroll', e => { if (!tools.hidden) schedule(); if (!bubble.contains(e.target)) placeNote(); }, {capture:true, passive:true});
    document.addEventListener('reader-ai-change', offer);
    // Every section already shows its own marks when the reader goes on to it.
    document.addEventListener('reader-page-change', e => { if (!e.detail?.beside) refresh(); });
    // Sections came or went. The pages are divided after this.
    document.addEventListener('mdpress-chapter', scan);
    document.addEventListener('mdpress-section-change', readHash);
    window.addEventListener('hashchange', readHash);
    window.addEventListener('storage', e => {
      if (e.key === null) { items.clear(); earlier.clear(); }
      else if (e.key === importKey && e.newValue) { earlier.clear(); relist(); return; }
      else if (e.key.startsWith(prefix)) currentItem(e.key.slice(prefix.length));
      else return;
      refresh(false); relist(); document.dispatchEvent(new CustomEvent('reader-notes-change'));
    });
    // A paragraph clicked to read or select in shows no focus ring, even once a
    // key is pressed; one reached with Tab or the arrow keys does.
    let byKey = false;
    const ring = p => {
      for (const el of document.querySelectorAll('[data-reader-keyboard]')) if (el !== p) el.removeAttribute('data-reader-keyboard');
      p?.setAttribute('data-reader-keyboard', '');
    };
    document.addEventListener('pointerdown', () => { byKey = false; ring(null); }, true);
    document.addEventListener('focusin', e => {
      if (!e.target.matches?.('p[data-reader-paragraph]') || !siblings(e.target).length) return;
      // Coming back to the window focuses the same paragraph again: it keeps its ring.
      if (byKey) ring(e.target);
      else if (!e.target.hasAttribute('data-reader-keyboard')) ring(null);
      for (const p of siblings(e.target)) if (p.hasAttribute('data-reader-paragraph')) p.tabIndex = p === e.target ? 0 : -1;
    });
    function markFor(target) { return target.closest?.('mark.reader-mark[data-reader-note][role="button"]'); }
    document.addEventListener('click', e => {
      const mark = markFor(e.target);
      if (!mark || window.getSelection()?.toString()) return;
      const i = items.get(mark.dataset.readerNote), again = e.detail && dismissed === i?.id;
      // A second click puts away what the first one showed.
      if (!i || again) return;
      if (i.body) openNote(i, false, !e.detail); else { closeNote(); pick(i, !e.detail); }
    });
    document.addEventListener('keydown', e => {
      if (e.isComposing || e.keyCode === 229) return;
      byKey = e.key === 'Tab' && !e.metaKey && !e.ctrlKey && !e.altKey;
      const p = e.target, sel = window.getSelection();
      // A click gives a paragraph the focus too. Only one reached from the
      // keyboard takes the arrow keys; otherwise they scroll and turn pages.
      const chosen = p.hasAttribute?.('data-reader-keyboard');
      if (chosen && p.matches('p[data-reader-paragraph]') && !e.shiftKey && ['ArrowUp','ArrowDown'].includes(e.key)) {
        const paragraphs = shown.flatMap(s => s.paragraphs);
        const neighbor = paragraphs[paragraphs.indexOf(p) + (e.key === 'ArrowDown' ? 1 : -1)];
        if (neighbor?.getClientRects().length) { e.preventDefault(); clear(); byKey = true; neighbor.focus(); byKey = false; }
        return;
      }
      if ((chosen || e.shiftKey) && p.tagName === 'P' && siblings(p).length && ['ArrowLeft','ArrowRight'].includes(e.key) && typeof sel?.modify === 'function') {
        // A focused paragraph owns caret movement. The site's document-level
        // left/right shortcuts should continue turning pages everywhere else.
        e.preventDefault(); e.stopPropagation();
        if (!sel.rangeCount || !p.contains(sel.focusNode)) {
          const r = document.createRange(); r.selectNodeContents(p); r.collapse(e.key === 'ArrowRight'); sel.removeAllRanges(); sel.addRange(r);
        }
        sel.modify(e.shiftKey ? 'extend' : 'move', e.key === 'ArrowRight' ? 'right' : 'left', e.ctrlKey || e.altKey ? 'word' : 'character');
        schedule(); return;
      }
      if (e.key === 'Escape' && settling) clearTimeout(settling);
      if (e.key === 'Escape' && (!tools.hidden || noted)) {
        e.preventDefault();
        const last = (tools.hidden ? bubble : tools).contains(document.activeElement) && (tools.hidden ? noted : selected?.mark);
        if (tools.hidden) closeNote(); else clear();
        if (last) markOf(last)?.focus({preventScroll:true});
        return;
      }
      if (e.key === 'Tab' && !e.shiftKey && noted && !bubble.contains(document.activeElement)) {
        e.preventDefault(); bubble.querySelector('textarea,button').focus(); return;
      }
      if (e.key === 'Tab' && !e.shiftKey && !tools.contains(document.activeElement)) {
        if (settling || frame) capture();
        if (selected && !tools.hidden) { e.preventDefault(); tools.querySelector('button').focus(); return; }
      }
      const mark = markFor(p);
      if (mark && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); mark.click(); }
    }, true);
    window.mdpressNotes = {list, bookmark, isBookmarked, refresh};
    refresh();
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init, {once:true});
  else init();
  // The host may initialize after this script or activate on the first SPA navigation.
  document.addEventListener('reader-page-change', () => { if (!window.mdpressNotes) init(); });
})();
