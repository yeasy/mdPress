// Loaded only by the local preview server in edit mode.
(function () {
  'use strict';
  // The section being read. In two facing pages the other sections of its
  // chapter stand beside it, each a page and a Markdown file of its own.
  let article = document.querySelector('#main-content');
  if (!article) return;
  const leaves = document.querySelector('#mdpress-leaves');
  const sections = mdpress.sections;
  // Where the book is served: "/", or the folder of a book on a shelf.
  const bookRoot = (own => own.slice(0, own.lastIndexOf('/') + 1))('/__mdpress_edit');
  const chinese = /^zh\b/i.test(document.documentElement.lang);
  const t = (en, zh) => chinese ? zh : en;
  const chapterLabel = t('Markdown source', 'Markdown 源码');
  const previewLabel = t('Return to preview', '返回预览');
  const editChapterLabel = t('Edit Markdown source', '编辑 Markdown 源码');
  const sectionLabel = t('Edit section', '编辑本节');
  const passageLabel = t('Edit this passage', '编辑此处正文');
  const titleLabel = t('Edit chapter title', '编辑章节标题');
  const blockSelector = '[data-mdpress-inline]';
  const diagramSelector = '.mermaid-diagram, .plantuml-diagram, .mermaid';
  // The passage editor draws Mermaid with the copy the preview server embeds.
  window.__mdpressLoadMermaid ??= () => new Promise(resolve => {
    const script = document.createElement('script');
    script.src = '/__mdpress_edit.mermaid.js';
    script.onload = script.onerror = resolve;
    document.head.append(script);
  });
  const nonEditable = 'button, input, select, textarea, summary, nav, aside, [contenteditable], [role="button"], .page-nav, .page-meta, .page-properties, .build-meta, .heading-number, mark.reader-mark';
  // Links the build adds to figures and glossary terms are the author's words,
  // so a click edits them like any other text.
  const authoredLink = 'a[href]:not(.header-anchor, .footnote-ref, .footnote-backref, [role="doc-backlink"], [role="doc-noteref"], [download])';
  const graphemes = new Intl.Segmenter();
  const words = new Intl.Segmenter(undefined, {granularity:'word'});
  const drafts = new Map();
  const home = node => sections.of(node) ?? article;
  const editablePage = (section = article) => section.querySelector('[data-reader-chapter][data-mdpress-editable]');
  const page = (section = article) => section.querySelector('[data-reader-chapter]')?.dataset.readerChapter;
  // The section on screen that shows a page, if any.
  const shownPage = file => page() === file ? article : sections.all.find(section => page(section) === file);
  const blocksIn = section => [...section.querySelectorAll(blockSelector)];
  let current = null;
  let chapterToggle = null;
  let linesToggle = null;
  let settled = null;
  // Passages saved on a page that has not been rebuilt yet. Each keeps showing
  // its saved text until the rebuilt page replaces it.
  const kept = new Set();
  // Paragraphs whose rendering is older than their saved source.
  const outdated = new WeakSet();
  let focusAfterReload = null;
  let nextAfterReload = null;
  const pendingPassages = [];
  const pendingKey = 'mdpress:unsaved:' + document.querySelector('[data-mdpress-project]')?.dataset.mdpressProject;
  let deferredReload = false;
  let reloads = 0; // How many rebuilds have been put off or made since the page opened.
  let selectionInput = null;
  let selectionBackdrop = null;
  let selectionPointer = null;
  let pressedAround = false; // Whether that press was outside the text of the pages.
  let passageDrag = null;
  let touchSelection = false;
  let restoredSelection = null;
  let followingLink = false;
  let titleEdit = null;
  let turnHeld = false;
  window.__mdpressEditorActive = () => !!current || !!titleEdit || !!selectionInput?.composing;
  // Listed with the page's own shortcuts wherever the page can be edited.
  window.__mdpressShortcuts = mac => !editablePage() ? [] : [
    [t('Move between paragraphs', '在段落间移动'), ['\u2191', '\u2193']],
    [t('New paragraph', '另起一段'), ['\u21b5']],
    [t('Line break', '段内换行'), ['\u21e7 \u21b5']],
    [t('Join with the paragraph before', '并入上一段'), ['\u232b']],
    [t('Save and finish', '保存并结束'), [mac ? '\u2318 S' : 'Ctrl S']],
    [t('Close the editor', '关闭编辑器'), ['Esc']],
  ];
  window.__mdpressSelectionRange = () => selectionInput?.range;
  window.__mdpressSelectionText = () => selectionInput?.text;

  function element(tag, cls, text) {
    const node = document.createElement(tag);
    if (cls) node.className = cls;
    if (text) node.textContent = text;
    return node;
  }
  function button(label, cls, onClick) {
    const node = element('button', cls, label);
    node.type = 'button';
    node.addEventListener('click', onClick);
    return node;
  }

  // The server's opaque project identifier distinguishes checkouts on the same port.
  function draftKey(s) { return 'mdpress:edit:' + JSON.stringify([s.project, s.page, s.file, s.marker || s.section]); }
  function recoveryKey(s) { return 'mdpress:edit-recovery:' + JSON.stringify([s.project, s.file]); }
  function readDraft(key) {
    if (drafts.has(key)) return drafts.get(key);
    try {
      const value = JSON.parse(sessionStorage.getItem(key));
      return typeof value?.text === 'string' && typeof value?.revision === 'string' ? value : null;
    } catch (_) { return null; }
  }
  function storeDraft(key, value) {
    if (value) drafts.set(key, value);
    else drafts.delete(key);
    try {
      if (value) sessionStorage.setItem(key, JSON.stringify(value));
      else sessionStorage.removeItem(key);
    } catch (_) { /* The in-memory copy survives section and chapter navigation. */ }
  }
  function clearPassageRecovery(s, marker) {
    // The chapter's recovery copy can belong to a different passage.
    const key = recoveryKey(s);
    if (readDraft(key)?.marker === marker) storeDraft(key, null);
  }
  function remember(s, pendingWrite = false) {
    if (!s.file || !s.revision) return;
    const text = s.closedText ?? s.value();
    // When leaving, a write may have reached disk without its revision reaching us.
    const value = pendingWrite || text !== s.original ? {text, revision: s.revision} : null;
    storeDraft(draftKey(s), value);
    // The range may be gone after a rebuild. Make its draft accessible from
    // the chapter editor without applying it to an unverified range.
    if (!s.block) return;
    if (!value) {
      // Undo can restore the saved text without another write to clear its draft.
      if (!s.conflict) clearPassageRecovery(s, s.marker);
    } else if (pendingWrite || s.conflict || deferredReload || s.wrote) {
      storeDraft(recoveryKey(s), {...value, marker:s.marker});
    }
  }

  // A block changed on screen is put in again by the next rebuild, which
  // otherwise keeps every block whose built markup is unchanged.
  function touch(element) { element.setAttribute('data-mdpress-touched', ''); }

  // Whether an edit is open, or on its way from one passage to the next.
  function engaged() {
    return !!(current || settled || nextAfterReload || pendingPassages.length);
  }

  // Pages turned during an edit keep its section the one being read. Once the
  // edit is over, the section on the pages takes its place.
  function followHeldTurn() {
    if (!turnHeld) return;
    setTimeout(() => {
      if (!turnHeld || engaged() || titleEdit || article.querySelector('.mdpress-inline-edit')) return;
      turnHeld = false;
      sections.follow();
    });
  }

  function focusBlock(block) {
    block.setAttribute('tabindex', '-1');
    block.focus({preventScroll:true});
    block.removeAttribute('tabindex');
  }

  // The page can style a block by what it holds, such as a paragraph that is
  // nothing but a caption, or as wide as its longest line of code. It looks
  // the same with the editor inside.
  const look = ['textAlign', 'fontSize', 'lineHeight', 'color', 'marginTop', 'marginBottom', 'maxWidth', 'width'];
  function keepLook(block, change) {
    const style = getComputedStyle(block);
    const before = look.map(name => style[name]);
    change();
    // One by one, for each can change the next: a block free to be wider is.
    look.forEach((name, i) => { if (style[name] !== before[i]) block.style[name] = before[i]; });
  }
  function dropLook(block) {
    if (!block.hasAttribute('style')) return;
    for (const name of look) block.style[name] = '';
    if (!block.getAttribute('style')) block.removeAttribute('style');
  }

  function restoreBlock(s) {
    s.passage?.destroy();
    if (!s.host) return;
    for (const element of s.span?.hiddenElements ?? []) element.hidden = false;
    if (s.rendered) {
      s.block.replaceChildren(...s.rendered);
      dropLook(s.block);
      mdpress.wrapPhrases(s.block);
    } else {
      s.block.hidden = false;
      s.host.remove();
    }
  }

  function closeEditor(s, restoreFocus = true, keepPassage = false) {
    if (s !== current) return;
    if (s.selection?.replacement || (s.pending && s.pending === pendingPassages[0])) {
      recoverPassages(s.selection);
    }
    if (s.chapter && s.reading && s.input?.isConnected && !s.input.hidden) s.reading.place = leaveSourcePlace(s);
    clearTimeout(s.timer);
    clearTimeout(s.waitTimer);
    clearTimeout(s.autosaveTimer);
    remember(s, !!s.writing);
    current = null;
    s.form?.remove();
    if (s.block) {
      const top = (s.host || s.block).getBoundingClientRect().top;
      s.top += top - s.startTop;
      if (keepPassage && s.inPlace) kept.add(s);
      else if (keepPassage) settled = s;
      else restoreBlock(s);
      if (restoreFocus && !keepPassage && !s.left && s.block.isConnected) focusBlock(s.block);
    } else if (s.chapter) {
      article.classList.remove('mdpress-source-mode');
      setChapterToggle(false);
      if (restoreFocus) {
        s.trigger.focus({preventScroll:true});
        restoreReadingPosition(s.reading);
        if (s.wrote || deferredReload) focusAfterReload = {page:s.page, reading:s.reading};
      }
    } else {
      s.trigger.setAttribute('aria-expanded', 'false');
      s.trigger.removeAttribute('aria-controls');
      if (restoreFocus && s.trigger.isConnected) {
        s.trigger.focus({preventScroll: true});
        window.scrollTo({top: s.scroll, behavior: 'instant'});
      }
    }
    if (deferredReload && restoreFocus && !selectionInput?.composing) {
      deferredReload = false;
      if (!s.chapter && !s.left) focusAfterReload = {page:s.page, section:s.section, block:!!s.block, index:s.index, top:s.top};
      window.__mdpressLiveReload?.();
    }
    followHeldTurn();
  }
  function status(s, message, error = false) {
    if (!s.status) return;
    s.status.textContent = message;
    s.status.classList.toggle('is-error', error);
    if (s.chapter) s.status.hidden = !error;
    if (s.block) {
      s.form.hidden = !error && s.copy.hidden && s.wholeChapter.hidden;
      positionInlineTools(s);
    }
  }
  function syncControls(s) {
    if (s.block) {
      if (s.host) s.host.inert = !!(s.saved || s.structuring);
      if (s.cancel) s.cancel.disabled = s.busy || !!(s.waiting && !s.slowBuild);
      return;
    }
    if (s.chapter) {
      s.input.readOnly = !s.revision;
      s.review.disabled = !!s.writing;
      return;
    }
    const locked = s.busy || !s.revision || (s.waiting && !s.slowBuild);
    s.input.readOnly = locked;
    s.save.disabled = locked || s.conflict || s.value() === s.original;
    s.cancel.disabled = s.busy;
  }
  function showConflict(s, data) {
    s.conflict = true;
    if (s.block) {
      s.copy.hidden = false;
      s.wholeChapter.hidden = false;
      remember(s);
      status(s, t('This passage changed on disk. Copy your draft to merge it in the chapter.', '此处原文已更改。可复制草稿后在整章中合并。'), true);
      syncControls(s);
      s.passage.focus();
      return;
    }
    const canMerge = typeof data.text === 'string' && !!data.revision;
    s.compare.hidden = false;
    s.diskLabel.hidden = s.review.hidden = !canMerge;
    s.disk.value = canMerge ? data.text : '';
    s.latest = canMerge ? data : null;
    status(s, canMerge
      ? t('The file changed. Compare the current source below with your draft before saving.', '源文件已更改。请对照下方的当前原文，调整草稿后再保存。')
      : t('This section moved or changed. Copy your draft, then reopen the chapter to apply it.', '本节已移动或更名。请复制草稿，再打开整章合并。'), true);
    s.wholeChapter.hidden = canMerge || !s.section;
    syncControls(s);
    s.input.focus({preventScroll:true});
  }
  async function source(s, options = {}) {
    const url = new URL('/__mdpress_edit', location.origin);
    url.searchParams.set('page', s.page);
    if (s.marker) url.searchParams.set('block', s.marker);
    else url.searchParams.set('section', s.section);
    const headers = {'X-Mdpress-Editor': '1'};
    if (options.body) headers['Content-Type'] = 'application/json';
    const response = await fetch(url, {...options, headers, cache:'no-store', credentials:'same-origin'});
    const data = await response.json().catch(() => ({}));
    // Both editors use LF, including when the source uses CRLF.
    if (typeof data.text === 'string') data.text = data.text.replace(/\r\n?/g, '\n');
    if (!response.ok && !(response.status === 409 && options.method === 'PUT')) {
      throw Object.assign(Error(data.error || t('The source request failed', '源文件请求失败') + ' (' + response.status + ')'),
        {changed:response.status === 409});
    }
    return {data, code:response.status};
  }

  function rebuilt(s, event) {
    if (s.chapter) { followSource(s); return; } // The source stays in place as the rendered book rebuilds.
    if (event.type === 'error') {
      clearTimeout(s.waitTimer);
      const message = s.waiting ? t('Source saved. Preview build failed. ', '源文件已保存，预览构建失败。') : t('Preview build failed. ', '预览构建失败。');
      // Only a passage that needs the rebuilt page to hand over is stuck. Any
      // other goes on from its source, with the text typed for the next one.
      if (s.block && s.waiting) recoverPassages();
      s.waiting = false;
      if (s.saved && s.wholeChapter) s.wholeChapter.hidden = false;
      status(s, message + (event.message || ''), true);
      syncControls(s);
      return;
    }
    deferredReload = true;
    reloads++;
    // The rebuilt page would end a composition over the selected text.
    if (selectionInput?.composing) return;
    if (s.block && s.saved) completePassage(s);
    else if (s.waiting) closeEditor(s);
    else if (s.block) refreshSoon(s);
    else if (!s.conflict) status(s, t('The preview changed. You can keep editing this draft.', '预览已更新，可以继续编辑当前草稿。'));
  }
  async function save(s) {
    if (s !== current || s.passage?.composing()) return;
    if (s.block) { finishPassage(s); return; }
    if (s.chapter) { writeChapter(s); return; }
    if (!s.save || s.save.disabled) return;
    const text = s.value();
    s.busy = true;
    s.eventDuringSave = null;
    syncControls(s);
    status(s, t('Saving source…', '正在保存源文件…'));
    try {
      const {data, code} = await source(s, {method:'PUT', body:JSON.stringify({text, revision:s.revision})});
      if (s !== current) return;
      s.busy = false;
      if (code === 409) { showConflict(s, data); return; }
      if (!data.revision || typeof data.changed !== 'boolean') throw Error(t('Unexpected save response.', '保存响应异常。'));
      s.revision = data.revision;
      s.original = text;
      remember(s);
      if (!data.changed) { closeEditor(s); return; }
      s.waiting = true;
      s.slowBuild = false;
      s.waitTimer = setTimeout(() => {
        if (s !== current || !s.waiting) return;
        s.slowBuild = true;
        status(s, t('Source saved. The preview is still pending. You can edit again or close.', '源文件已保存，尚未收到预览更新。可继续编辑或关闭。'));
        syncControls(s);
      }, 10000);
      status(s, t('Source saved. Waiting for the preview to rebuild…', '源文件已保存，正在等待预览重建…'));
      if (s.eventDuringSave) rebuilt(s, s.eventDuringSave);
    } catch (error) {
      if (s === current) {
        status(s, error.message, true);
      }
    }
    finally { s.busy = false; if (s === current) syncControls(s); }
  }

  // A write uses a snapshot of the passage. The caret stays live, and input
  // that arrives during the request becomes a draft against the new revision.
  function autosavePassage(s) {
    clearTimeout(s.autosaveTimer);
    if (s === current && !s.exit && !s.conflict && !s.saved && !s.structuring && s.value() !== s.original) {
      s.autosaveTimer = setTimeout(() => {
        if (!emptyParagraph(s)) writePassage(s);
        // Removing the paragraph moves the caret away from a selection
        // that is about to be typed over.
        else if (selectionInput) autosavePassage(s);
        else changeParagraph(s, {kind:'remove'}, emptyDestination(s));
      }, 650);
    }
  }

  function writePassage(s, structure = null) {
    if (s.writing) return s.writing;
    if (!s.revision || s.conflict || (s.closedText === undefined && (s !== current || s.passage.composing()))) return false;
    clearTimeout(s.autosaveTimer);
    const text = s.value();
    if (text === s.original && !structure) return true;
    const previousKey = draftKey(s);
    const previousMarker = s.marker;
    s.busy = true;
    syncControls(s);
    const body = {text, revision:s.revision};
    if (structure) body.structure = structure;
    s.writingText = text;
    const seen = reloads;
    s.writing = source(s, {method:'PUT', body:JSON.stringify(body)})
      .then(({data, code}) => {
        if (code === 409) {
          if (s === current) showConflict(s, data);
          else { s.conflict = true; remember(s); }
          return false;
        }
        if (!data.revision || !data.block || !data.previewRevision || typeof data.changed !== 'boolean' ||
            (structure && structure.kind !== 'remove' && (!data.anchor || !Number.isInteger(data.caret)))) {
          throw Error(t('Unexpected save response.', '保存响应异常。'));
        }
        if (s.previewRevision !== data.previewRevision) s.staleRevisions.add(s.previewRevision);
        s.previewRevision = data.previewRevision;
        s.previewDelta += data.previewDelta ?? 0;
        s.unique = data.unique;
        s.revision = data.revision;
        s.marker = data.block;
        s.original = text;
        s.wrote ||= data.changed;
        // A page built before this began is out of date: another is on its way.
        if (data.changed && s === current && seen === reloads) deferredReload = false;
        if (previousKey !== draftKey(s)) storeDraft(previousKey, null);
        clearPassageRecovery(s, previousMarker);
        if (s === current || s.closedText !== undefined) remember(s);
        if (s === current && s.status.classList.contains('is-error')) status(s, '');
        return data;
      })
      .catch(error => {
        if (s === current) status(s, error.message, true);
        return false;
      })
      .then(ok => {
        s.writing = null;
        s.busy = false;
        if (s === current) {
          syncControls(s);
          if (ok) autosavePassage(s);
        }
        return ok;
      });
    return s.writing;
  }

  async function flushPassage(s) {
    while (s.writing || s.value() !== s.original) {
      if (s.writing) {
        if (!await s.writing) return false;
      } else if (emptyParagraph(s)) {
        s.structuring = true;
        syncControls(s);
        try {
          return !!await writePassage(s, {kind:'remove', anchor:s.span?.marker ?? s.block.dataset.mdpressInline});
        } finally {
          s.structuring = false;
          syncControls(s);
        }
      } else if (!await writePassage(s)) return false;
    }
    return true;
  }

  // Two chapters or sections can use the same subheading. Compare the
  // whole heading path, including the levels of its parents.
  function passageHeading(blocks, index) {
    const path = [];
    for (let i = 0; i < index; i++) {
      const h = blocks[i];
      if (!headingBlock(h)) continue;
      const level = +h.tagName[1];
      path.length = level;
      path[level - 1] = h.id || h.dataset.heldId || '';
    }
    return JSON.stringify(path);
  }

  function visibleWords(block) {
    return block.textContent.replace(/\s+/g, ' ').trim();
  }

  // A repeated label cannot tell us which passage moved.
  function passagePositions(blocks) {
    const positions = new Map();
    blocks.forEach((block, i) => {
      const words = visibleWords(block);
      positions.set(words, positions.has(words) ? -1 : i);
    });
    return positions;
  }

  function passagePlace(block) {
    const blocks = blocksIn(home(block)), index = blocks.indexOf(block);
    return {index, count:blocks.length, heading:passageHeading(blocks, index), positions:passagePositions(blocks)};
  }

  // A deletion can leave a copy at exactly the old position. Require a
  // unique match in the same section, at the same distance from either end.
  // A surviving label like "Winter:" must not cross the passage, even when
  // the page has as many paragraphs as before. Rewritten neighbors are fine.
  function passageCandidates(place, blocks) {
    if (!place || place.index < 0 || blocks.length < place.count) return [];
    const positions = passagePositions(blocks);
    const slots = new Set([place.index, place.index + blocks.length - place.count]);
    return [...slots].filter(i => {
      const words = visibleWords(blocks[i]);
      if (positions.get(words) !== i || place.positions.has(words) && place.positions.get(words) !== place.index ||
          passageHeading(blocks, i) !== place.heading) return false;
      for (const [label, before] of place.positions) {
        const after = positions.get(label);
        if (label && before >= 0 && after >= 0 && (before - place.index) * (after - i) < 0) return false;
      }
      return true;
    }).map(i => blocks[i]);
  }

  function blockDestination(block, hit = null, select = null, edge = null) {
    return {page:page(home(block)), block, tag:block.tagName, text:block.textContent, hit, select, edge, place:passagePlace(block)};
  }

  // Native input keeps paste and IME preedit intact while a previous PUT,
  // a preview refresh or the new source request is still in flight. Only
  // CodeMirror ever edits Markdown, in the order the passages were opened.
  function capturePassage(next) {
    const field = next.field = element('textarea', 'mdpress-selection-input');
    field.tabIndex = -1;
    field.rows = 1;
    field.setAttribute('aria-label', passageLabel);
    const rect = next.block.getBoundingClientRect();
    field.style.left = Math.max(0, rect.left) + 'px';
    field.style.top = Math.max(0, rect.top) + 'px';
    field.addEventListener('compositionstart', () => { next.composing = true; });
    field.addEventListener('compositionend', () => { next.composing = false; });
    next.anchor = next.block.dataset.mdpressInline;
    pendingPassages.push(next);
    document.body.append(field);
    field.focus({preventScroll:true});
  }

  function recoverPassages(selection = null) {
    const replacement = pendingPassages.some(({select}) => select && select === selection) ? '' : selection?.replacement;
    const early = pendingPassages.splice(0).map(({field, select}) => {
      field.remove();
      return (select?.replacement ?? '') + field.value;
    });
    keepUnsaved([replacement, ...early].filter(Boolean).join('\n\n'));
  }

  function keepUnsaved(text, reason) {
    if (!text) return;
    const previous = readDraft(pendingKey);
    storeDraft(pendingKey, {text:previous ? previous.text + '\n\n' + text : text, revision:'', reason:reason || previous?.reason});
    showUnsaved();
  }

  function showUnsaved() {
    const {text, reason} = readDraft(pendingKey) ?? {};
    if (!text) return;
    document.querySelector('.mdpress-unsaved')?.remove();
    const panel = element('div', 'mdpress-inline-tools mdpress-unsaved');
    const draft = element('textarea', 'mdpress-inline-copy');
    draft.value = text;
    draft.readOnly = true;
    draft.setAttribute('aria-label', passageLabel);
    const message = element('span', 'mdpress-inline-status', (reason ? reason + ' ' : '') + t('This text was not saved. Copy it before closing.',
      '这段文字尚未保存，请在关闭前复制。'));
    message.setAttribute('role', 'status');
    const tools = {form:panel, status:message, copyField:draft};
    panel.append(message, draft, button(t('Copy draft', '复制草稿'), '', () => copyPassageDraft(tools, text)),
      button(t('Close', '关闭'), '', () => {
        storeDraft(pendingKey, null);
        panel.remove();
      }));
    document.body.append(panel);
    if (!current && document.activeElement === document.body) draft.select();
  }

  function resumePassage(next) {
    if (next.field && next !== pendingPassages[0]) return;
    // The passage can be in another section on these pages.
    const section = shownPage(next.page);
    if (!section || !sections.enter(section)) { recoverPassages(); return; }
    if (next.dragSelection) {
      const [anchor, focus] = next.dragSelection.map(restoreDragPoint);
      if (selectDrag(anchor, focus)) armSelectionInput();
      return;
    }
    if (next.section !== undefined) {
      const trigger = next.section === '' ? chapterToggle
        : [...article.querySelectorAll('.mdpress-edit-trigger')].find(el => el.dataset.section === next.section);
      if (trigger) edit(trigger);
      return;
    }
    let block = next.block?.isConnected ? next.block : null;
    if (!block) {
      const blocks = [...article.querySelectorAll(blockSelector)];
      if (next.anchor) block = blocks.find(el => el.dataset.mdpressInline === next.anchor);
      else block = passageCandidates(next.place, blocks).find(el => el.tagName === next.tag && el.textContent === next.text);
    }
    if (!block || (next.field && next.tag && (block.tagName !== next.tag || block.textContent !== next.text))) {
      recoverPassages();
      return;
    }
    if (next.select?.span) {
      // The paragraph left behind may have moved or rebuilt the ones selected.
      const {covered, leading, trailing} = next.select.span;
      const blocks = [...article.querySelectorAll(blockSelector)];
      const last = blocks[blocks.indexOf(block) + covered.length];
      const span = last && spanParagraphs(block, last);
      if (!span || span.covered.some((el, index) => el.textContent !== covered[index].textContent)) {
        recoverPassages();
        return;
      }
      Object.assign(next.select.span, span, {leading, trailing});
    }
    if (next.edge) block.scrollIntoView({block:'nearest', behavior:'instant'});
    if (!openPassage(block, next.hit, next.select, next.caret ?? next.edge, next)) recoverPassages();
  }

  // A rebuilt page does not wait for the end of an edit. In the first pause it
  // takes the place of the one on screen, and the passage goes on in it with
  // its caret and undo history. A paragraph that has become an alert or an
  // item of a list looks like one from then on.
  const refreshPause = 900;
  function refreshSoon(s) {
    clearTimeout(s.refreshTimer);
    s.refreshTimer = setTimeout(() => refreshAround(s), Math.max(0, (s.typedAt ?? 0) + refreshPause - Date.now()));
  }
  function refreshAround(s) {
    if (s !== current || !deferredReload || s.refreshing || s.saved || s.conflict) return;
    // A table and a selection of several paragraphs are shown by an element of
    // their own. The page changes once they are closed.
    const whole = !s.span && !(s.passage && !s.rendered);
    if (!whole && document.hasFocus()) return;
    let found, resume, caretTop, keeper;
    // The file changed elsewhere, and what was open is no longer to be found.
    // With the focus in another window nobody is about to type here, and all
    // that was typed is saved: the passage closes, and the page is up to date.
    const leftBehind = built => {
      const revision = blocksIn(built)[0]?.dataset.mdpressInline.split(':')[0];
      return !document.hasFocus() && revision !== s.block.dataset.mdpressInline.split(':')[0] &&
        revision !== s.previewRevision && !s.staleRevisions.has(revision);
    };
    // A key already on its way belongs to the editor it was pressed in.
    const ready = () => s === current && !!s.passage && !s.exit && !s.saved && !s.conflict && !s.structuring && !s.writing &&
      !s.passage.composing() && !selectionInput && selectionPointer === null && !settled && !pendingPassages.length &&
      s.value() === s.original && Date.now() - (s.typedAt ?? 0) >= refreshPause && !navigator.scheduling?.isInputPending?.() &&
      (!found || s.passage.caret() === found.caret);
    const again = () => {
      clearTimeout(s.refreshTimer);
      s.refreshTimer = setTimeout(() => refreshAround(s), 250);
    };
    if (!ready()) { again(); return; }
    const seen = reloads;
    s.refreshing = true;
    window.__mdpressLiveReload({
      ready,
      async find(before, after) {
        const built = new DOMParser().parseFromString(after, 'text/html');
        found = whole && await findRebuilt(s, built);
        if (!found) return leftBehind(built) ? 'page' : null;
        return before === after || s.wrote && found.own &&
          onlyOwnWords(s, found.own, new DOMParser().parseFromString(before, 'text/html'), built) ? 'own' : 'page';
      },
      lift() {
        for (const timer of [s.timer, s.waitTimer, s.autosaveTimer]) clearTimeout(timer);
        if (found) {
          caretTop = s.passage.caretTop();
          resume = s.passage.snapshot(found.from, found.from + found.data.text.length);
          if (resume.focused) keeper = keepInput();
        } else remember(s);
        s.form.remove();
        restoreBlock(s);
        current = null;
        deferredReload = false;
      },
      put() {
        const block = found && blocksIn(article).find(el => el.dataset.mdpressInline === found.marker);
        if (block && !current) {
          const top = block.getBoundingClientRect().top;
          const next = current = {block, page:s.page, marker:found.marker, top, startTop:top, selection:null,
            previewRevision:found.marker.split(':')[0], previewDelta:0, staleRevisions:new Set(), stale:false,
            pending:null, index:blocksIn(article).indexOf(block), typedAt:s.typedAt, source:found.data, resume};
          mountPassage(next, null, null);
          // The line with the caret stays where it is on the screen.
          const now = next.passage?.caretTop();
          if (!mdpress.pages?.active && caretTop > 0 && caretTop < innerHeight && now !== undefined) {
            window.scrollBy({top:now - caretTop, behavior:'instant'});
          }
          // The book was built again while this page was on its way.
          if (seen !== reloads) {
            deferredReload = true;
            refreshSoon(next);
          }
        } else if (seen !== reloads) queueMicrotask(() => window.__mdpressLiveReload());
        keeper?.remove();
      },
    }).then(done => {
      keeper?.remove();
      s.refreshing = false;
      if (s === current && deferredReload && (done ? seen !== reloads : !ready() || seen !== reloads)) again();
    });
  }
  addEventListener('blur', () => { if (current?.block && deferredReload) refreshSoon(current); });

  // The source of the chapter follows the file as long as it has no changes of
  // its own. The caret and the line at the top stay with their words.
  async function followSource(s) {
    const clean = () => s === current && !!s.revision && !s.writing && !s.composing && !s.conflict && !s.exiting && s.value() === s.original;
    if (!clean()) return;
    const data = await source(s).then(({data}) => data, () => null);
    if (!clean() || !data?.revision || typeof data.text !== 'string' || data.revision === s.revision) return;
    const {input, original} = s, text = data.text, longest = Math.min(original.length, text.length);
    s.revision = data.revision;
    s.original = text;
    if (text === original) return;
    let same = 0, end = 0;
    while (same < longest && original[same] === text[same]) same++;
    while (end < longest - same && original.at(-1 - end) === text.at(-1 - end)) end++;
    const follow = offset => offset <= same ? offset : Math.max(same, offset + text.length - original.length);
    const selection = [follow(input.selectionStart), follow(input.selectionEnd), input.selectionDirection];
    const place = sourceTop(input), untouched = input.scrollTop === s.placedScroll;
    input.value = text;
    input.setSelectionRange(...selection);
    drawLines(s);
    scrollSource(input, {offset:follow(place.offset), top:place.top});
    if (untouched) s.placedScroll = input.scrollTop;
    fitLines(s);
  }
  // An input method is switched off when the focus is on nothing that takes
  // text, and the first key after it comes back can skip it and be typed as a
  // letter. This holds the focus until the next editor takes it.
  function keepInput() {
    const field = element('textarea', 'mdpress-selection-input');
    field.tabIndex = -1;
    field.setAttribute('aria-hidden', 'true');
    document.body.append(field);
    field.focus({preventScroll:true});
    return field;
  }
  // The passage in the rebuilt page: what it was saved as or, after a change of
  // the file elsewhere, the one with the same Markdown in the same place. It can
  // have become several passages, or one without the marker line of an alert:
  // the one with the caret goes on. own lists the passages it was saved as.
  async function findRebuilt(s, built) {
    const blocks = blocksIn(built);
    const [revision, start, size] = s.block.dataset.mdpressInline.split(':');
    const saved = s.wrote ? s.previewRevision : revision, text = s.value(), caret = s.passage.caret();
    const candidates = [], own = [];
    for (const block of blocks) {
      const [base, offset, length] = block.dataset.mdpressInline.split(':');
      const from = offset - start;
      if (base !== saved || from < 0 || from + +length > +size + s.previewDelta) continue;
      own.push(blocks.indexOf(block));
      if (caret >= from && caret <= from + +length) candidates.push([block, from]);
    }
    if (!blocks[0]?.dataset.mdpressInline.startsWith(saved + ':')) {
      // Only our own save can safely split the edited text into pieces.
      // After an external change require the whole Markdown in the same
      // section, unique on both sides of the change.
      if (!s.unique) return null;
      for (const block of passageCandidates(passagePlace(s.block), blocks)) {
        const length = +block.dataset.mdpressInline.split(':')[2];
        if (block.tagName === s.block.tagName && (length === text.length || s.wrote && length < text.length)) candidates.push([block, null]);
      }
    }
    for (const [block, offset] of candidates) {
      const marker = block.dataset.mdpressInline;
      try {
        const {data} = await source({page:s.page, marker});
        if (data.file !== s.file || !data.revision || !data.text) continue;
        const from = offset ?? text.indexOf(data.text), to = from + data.text.length;
        if (offset === null) {
          if (!data.unique || from < 0 || text.lastIndexOf(data.text) !== from) continue;
          // Our last save can include the line that introduces a callout,
          // or more than one paragraph. Verify that entire range on disk
          // before handing the caret to just one piece of it.
          if (data.text !== text) {
            const [base, start] = marker.split(':');
            if (+start < from) continue;
            const {data:full} = await source({page:s.page, marker:[base, start - from, text.length].join(':')});
            if (full.file !== s.file || full.revision !== data.revision || !full.unique || full.text !== text) continue;
          }
        }
        if (text.slice(from, to) === data.text && caret >= from && caret <= to) {
          return {marker, data, from, caret, own:own.length ? own : null};
        }
      } catch (_) { /* The file has changed again, and another rebuild follows. */ }
    }
    return null;
  }
  // Whether two builds of the page differ in nothing but the words of the
  // passage, or in the paragraphs it was divided into: it shows those already.
  function onlyOwnWords(s, own, shown, built) {
    const {tagName} = s.block;
    const rest = (page, blocks, count) => {
      const passage = blocks.slice(own[0], own[0] + count);
      if (passage.length !== count || passage.some(block => block.tagName !== tagName)) return NaN;
      for (const block of blocks) block.removeAttribute('data-mdpress-inline');
      passage.forEach((block, i) => {
        if (i && block.previousSibling?.nodeType === Node.TEXT_NODE) block.previousSibling.remove();
        block.remove();
      });
      return page.body.innerHTML;
    };
    // The page shown can already have some of these paragraphs apart.
    const before = blocksIn(shown), after = blocksIn(built);
    const count = before.length - after.length + own.length;
    return count > 0 && rest(shown, before, count) === rest(built, after, own.length);
  }

  // The server finds a passage in the Markdown file, not in the built page, so
  // the markers on this page can follow a saved change without a rebuild.
  function rebasePage(s) {
    const [revision, from, size] = s.block.dataset.mdpressInline.split(':');
    const start = +from, end = start + +size;
    const move = marker => {
      const [base, offset, length] = marker.split(':');
      if (base !== revision) return marker;
      const after = +offset >= end, around = !after && +offset <= start && +offset + +length >= end;
      return [s.previewRevision, +offset + (after ? s.previewDelta : 0), +length + (around ? s.previewDelta : 0)].join(':');
    };
    for (const block of blocksIn(home(s.block))) block.dataset.mdpressInline = move(block.dataset.mdpressInline);
    for (const target of pendingPassages) if (target.anchor && target.page === s.page) target.anchor = move(target.anchor);
  }

  function release(block) {
    const s = [...kept].find(s => s.block === block);
    if (!s) return false;
    kept.delete(s);
    restoreBlock(s);
    outdated.add(block);
    return true;
  }

  function dropReplaced() {
    for (const s of kept) {
      if (s.block.isConnected) continue;
      s.passage.destroy();
      kept.delete(s);
    }
  }

  function pageAddress(file) {
    return file === page() ? location.pathname : bookRoot + file.split('/').map(encodeURIComponent).join('/');
  }

  // The rebuilt page cannot replace this one while a passage is open, but it
  // can lend the paragraphs saved since then their real rendering.
  let refreshing = false;
  async function refreshKept() {
    if (refreshing || !(kept.size || current?.stale)) return;
    refreshing = true;
    try {
      const built = new Map();
      for (const file of new Set([...kept, ...(current?.stale ? [current] : [])].map(s => s.page))) {
        const response = await fetch(pageAddress(file), {cache:'no-store', credentials:'same-origin'});
        if (!response.ok) continue;
        const text = new DOMParser().parseFromString(await response.text(), 'text/html');
        built.set(file, new Map(blocksIn(text).map(el => [el.dataset.mdpressInline, el])));
      }
      const freshBlock = s => s.block.isConnected && built.get(s.page)?.get(s.block.dataset.mdpressInline);
      const adopt = el => [...document.importNode(el, true).childNodes];
      for (const s of [...kept]) {
        // Others wait for the page itself.
        const match = standsAlone(s) && freshBlock(s);
        if (!match) continue;
        kept.delete(s);
        s.passage.destroy();
        s.block.replaceChildren(...adopt(match));
        dropLook(s.block);
        mdpress.wrapPhrases(s.block);
      }
      const s = current;
      const match = s?.stale && s.rendered && !s.wrote && freshBlock(s);
      if (match) {
        s.rendered = adopt(match);
        s.stale = false;
        outdated.delete(s.block);
      }
    } catch (_) { /* The next rebuild or the reload brings the real page. */ }
    finally { refreshing = false; }
    followHeldTurn();
  }

  // Waiting for the whole book to rebuild between two paragraphs stalls the
  // caret, so a plain paragraph hands over at once. Anything whose rendering
  // reaches beyond its own block still waits for the rebuilt page.
  function movesInPlace(s, next) {
    return !!next && !next.dragSelection && next.section === undefined && !!shownPage(next.page) && s.block.isConnected && standsAlone(s);
  }

  function standsAlone(s) {
    return !s.span && !!s.rendered && !headingBlock(s.block) &&
      !s.rendered.some(node => node.nodeType === 1 && (node.matches(blockSelector) || node.querySelector(blockSelector)));
  }

  // Closes a passage whose text is saved. The text stays on the page until the
  // rebuilt page brings it.
  function closeInPlace(s) {
    // What follows a selection of several passages is not where it was.
    if (!s.span) rebasePage(s);
    if (s.wrote || s.stale) {
      s.saved = s.inPlace = true;
      s.passage.settle();
      syncControls(s);
    }
    closeEditor(s, false, !!s.saved);
  }

  function moveInPlace(s, next, structure = null, result = null) {
    const neighbor = structure?.neighbor &&
      blocksIn(home(s.block)).find(el => el.dataset.mdpressInline === structure.neighbor);
    if (!structure) closeInPlace(s);
    else {
      rebasePage(s);
      closeEditor(s, false);
      let merged = null;
      if (neighbor) {
        release(neighbor);
        const [first, second] = structure.kind === 'previous' ? [neighbor, s.block] : [s.block, neighbor];
        first.append(...second.childNodes);
        second.remove();
        merged = first;
        merged.dataset.mdpressInline = result.anchor;
        mdpress.wrapPhrases(merged);
        touch(merged);
      } else s.block.remove();
      // The joined text is on disk; what the page shows for it is a guess.
      if (merged) {
        outdated.add(merged);
        Object.assign(next, {block:merged, anchor:result.anchor, caret:result.caret});
      }
    }
    resumePassage(next);
  }

  function completePassage(s) {
    const next = s.exit?.next;
    // Rebase untouched targets by their normalized UTF-16 offsets. Text
    // alone cannot distinguish identical paragraphs after an insertion.
    const [revision, start] = s.block.dataset.mdpressInline.split(':');
    for (const target of pendingPassages) {
      const [base, offset, length] = (target.anchor ?? '').split(':');
      if (base !== revision || target.page !== s.page) continue;
      const shift = +offset > +start ? s.previewDelta : 0;
      target.anchor = [s.previewRevision, +offset + shift, length].join(':');
    }
    if (next) nextAfterReload = Object.assign(next, {staleRevisions:s.staleRevisions, previewRevision:s.previewRevision});
    closeEditor(s, true, !!s.saved);
  }

  async function finishPassage(s, next = null) {
    if (s.conflict || s.saved || s.structuring) return;
    if (s.passage && emptyParagraph(s) && !s.passage.composing()) {
      changeParagraph(s, {kind:'remove'}, next ?? emptyDestination(s));
      return;
    }
    s.exit = {next};
    if (s.finishing || typeof s.selection?.replacement === 'string' || s.passage?.composing()) return;
    s.finishing = true;
    try {
      while (s === current && s.passage && (s.writing || s.value() !== s.original)) {
        if (!await writePassage(s)) {
          if (s === current && !s.passage.composing()) { s.exit = null; recoverPassages(); }
          return;
        }
      }
      if (s !== current) return;
      const destination = s.exit.next;
      if (movesInPlace(s, destination)) { moveInPlace(s, destination); return; }
      if (!s.wrote && !deferredReload) {
        closeEditor(s, !destination);
        if (destination) resumePassage(destination);
        return;
      }
      awaitPassagePreview(s);
    } finally {
      s.finishing = false;
    }
  }

  function awaitPassagePreview(s) {
    if (s.wrote) {
      s.saved = true;
      s.passage.settle();
    }
    if (deferredReload && !selectionInput?.composing) { completePassage(s); return; }
    s.waiting = true;
    s.waitTimer = setTimeout(() => {
      if (s !== current || !s.waiting) return;
      s.slowBuild = true;
      status(s, t('Source saved. Waiting for the preview…', '源文件已保存，等待预览更新…'), true);
      syncControls(s);
    }, 10000);
    syncControls(s);
  }

  function proseParagraph(block) {
    return block?.matches('p[data-mdpress-inline]') && !block.closest('blockquote, li, .alert');
  }

  function headingBlock(block) {
    return !!block?.matches('h1, h2, h3, h4, h5, h6');
  }

  // A selection across paragraphs may take in headings, list items and
  // quoted paragraphs, but not tables or code.
  function spanBlock(block) {
    return !!block?.matches('p[data-mdpress-inline], li span[data-mdpress-inline], h1, h2, h3, h4, h5, h6') &&
      !block.closest('table');
  }

  // Hide a list item or quote whose text the span takes whole, not only its
  // text, so no empty bullet or quote bar stands in its place.
  function coveredElements(covered) {
    const taken = new Set(covered);
    return covered.map(block => {
      let element = block;
      while ((element.parentElement.matches('li, ul, ol, blockquote') ||
          // An alert's title is taken only by a span that starts above it.
          element.parentElement.matches('.alert') && !element.parentElement.contains(covered[0])) &&
          [...element.parentElement.querySelectorAll(blockSelector)].every(inner => taken.has(inner))) {
        element = element.parentElement;
      }
      return element;
    });
  }

  // The generated heading number and permalink are not in the Markdown.
  const generatedText = '.heading-number, .header-anchor';

  function authoredText(range) {
    const contents = range.cloneContents();
    contents.querySelectorAll(generatedText).forEach(extra => extra.remove());
    return contents.textContent;
  }

  function emptyParagraph(s) {
    return (proseParagraph(s.block) || !!s.span) && !s.value().trim() && !!s.original.trim();
  }

  function nearbyPassage(block, back) {
    const blocks = blocksIn(home(block));
    return blocks[blocks.indexOf(block) + (back ? -1 : 1)];
  }

  function emptyDestination(s, back = false) {
    const preferred = nearbyPassage(passageEdge(s, back), back);
    const target = preferred ?? nearbyPassage(passageEdge(s, !back), !back);
    return target ? blockDestination(target, null, null, (preferred ? back : !back) ? 'end' : 'start') : null;
  }

  function passageEdge(s, back) {
    return back ? s.block : s.span?.covered.at(-1) ?? s.block;
  }

  async function changeParagraph(s, structure, next = null) {
    if (s !== current || s.saved || s.conflict || s.structuring || s.passage.composing()) return;
    if (!next && structure.kind !== 'remove') next = {page:s.page, block:s.block};
    if (next?.block && !next.field) capturePassage(next);
    s.structuring = true;
    clearTimeout(s.autosaveTimer);
    syncControls(s);
    try {
      if (s.writing && !await s.writing) return;
      const result = await writePassage(s, {...structure, anchor:s.span?.marker ?? s.block.dataset.mdpressInline});
      if (!result || s !== current) return;
      if (movesInPlace(s, next) && (structure.kind === 'remove' || result.anchor)) { moveInPlace(s, next, structure, result); return; }
      if (result.anchor) Object.assign(next, {block:null, anchor:result.anchor, caret:result.caret});
      s.exit = {next};
      awaitPassagePreview(s);
    } finally {
      s.structuring = false;
      if (s === current && !s.saved) {
        recoverPassages();
        syncControls(s);
        s.passage.focus();
      }
    }
  }

  function readingPosition() {
    const headerBottom = document.querySelector('.page-header')?.getBoundingClientRect().bottom ?? 0;
    const heading = [...article.querySelectorAll('h1[id],h2[id],h3[id],h4[id],h5[id],h6[id]')]
      .filter(node => node.getBoundingClientRect().top <= headerBottom).at(-1);
    return {scroll:window.scrollY, heading:heading?.id, top:heading?.getBoundingClientRect().top};
  }

  // The passage at the top of the reading area, as a place in the chapter
  // source, so the source view can open on the same words.
  function sourcePlace() {
    const headerBottom = document.querySelector('.page-header')?.getBoundingClientRect().bottom ?? 0;
    // A passage that starts in view can keep its exact place. One already
    // scrolled partly past the top can only be lined up by its first line.
    let partial = null;
    for (const block of article.querySelectorAll(blockSelector)) {
      const range = /^[0-9a-f]+:(\d+):\d+$/.exec(block.dataset.mdpressInline);
      const rect = block.getBoundingClientRect();
      if (!range || !rect.height || rect.bottom <= headerBottom + 4) continue;
      if (rect.top >= headerBottom) return rect.top < innerHeight * .6 || !partial ? {offset:+range[1], top:rect.top} : partial;
      partial ||= {offset:+range[1], top:rect.top};
    }
    return partial;
  }

  // Where each wrapped line of the source view falls, measured in a copy
  // that wraps the way the field does.
  function sourceRuler(input) {
    const copy = element('div', 'mdpress-chapter-source-input');
    copy.style.cssText = 'position:absolute;inset-inline-start:0;top:0;visibility:hidden;pointer-events:none;' +
      'height:auto;min-height:0;box-sizing:border-box;border:0;white-space:pre-wrap;';
    copy.style.width = input.clientWidth + 'px';
    const text = document.createTextNode(''), mark = element('span', '', '\u200b');
    copy.append(text, mark);
    input.parentElement.append(copy);
    return {
      top(offset) { text.data = input.value.slice(0, offset); return mark.offsetTop; },
      done() { copy.remove(); },
    };
  }

  function scrollSource(input, place) {
    const ruler = sourceRuler(input);
    const top = ruler.top(Math.min(place.offset, input.value.length));
    ruler.done();
    input.scrollTop = Math.max(0, top - Math.max(0, place.top - input.getBoundingClientRect().top));
  }

  function showSourcePlace(s) {
    const input = s.input, place = s.place;
    if (!place) return;
    const offset = Math.min(place.offset, input.value.length);
    input.setSelectionRange(offset, offset);
    scrollSource(input, place);
    s.placedScroll = input.scrollTop;
  }

  // Line numbers of the source view: a copy of the text behind the field,
  // one row a line, wraps the way the field does and shows only its numbers.
  const linesKey = 'mdpress-source-lines';
  let linesShown = false;
  try { linesShown = localStorage.getItem(linesKey) === 'true'; } catch (_) { /* Off, as by default. */ }

  function drawLines(s) {
    const field = s.input.parentElement, rows = s.rows;
    field.classList.toggle('has-lines', linesShown);
    if (!linesShown) { rows.replaceChildren(); s.lines = []; return; }
    const lines = s.input.value.split('\n'), old = s.lines;
    // Typing changes a line or two, so only those rows are replaced.
    let from = 0, end = 0;
    while (from < lines.length && from < old.length && lines[from] === old[from]) from++;
    while (end < lines.length - from && end < old.length - from && lines.at(-1 - end) === old.at(-1 - end)) end++;
    for (let i = old.length - end; i > from; i--) rows.children[i - 1].remove();
    const added = document.createDocumentFragment();
    for (const line of lines.slice(from, lines.length - end)) added.append(element('div', '', line || '\u200b'));
    rows.insertBefore(added, rows.children[from] || null);
    s.lines = lines;
    field.style.setProperty('--line-digits', Math.max(2, String(lines.length).length));
    fitLines(s);
  }

  function fitLines(s) {
    s.rows.style.width = s.input.clientLeft + s.input.clientWidth + 'px';
    s.rows.scrollTop = s.input.scrollTop;
  }

  function setLinesToggle() {
    linesToggle.setAttribute('aria-pressed', String(linesShown));
  }

  function toggleLines() {
    const s = current;
    linesShown = !linesShown;
    try { localStorage.setItem(linesKey, String(linesShown)); } catch (_) { /* Kept for this page only. */ }
    setLinesToggle();
    if (!s?.chapter) return;
    // The text wraps at another width now. Keep the same words in view.
    const left = leaveSourcePlace(s), place = left || s.place;
    drawLines(s);
    if (place) scrollSource(s.input, place);
    if (!left) s.placedScroll = s.input.scrollTop;
    fitLines(s);
    s.input.focus({preventScroll:true});
  }

  // The reverse: the source line at the top of the field, or the caret's
  // when it is in view, as the place to return to in the preview.
  function leaveSourcePlace(s) {
    const input = s.input;
    if (!s.touched && input.scrollTop === s.placedScroll) return null;
    return sourceTop(input, s.touched);
  }

  function sourceTop(input, orCaret = false) {
    const value = input.value, ruler = sourceRuler(input), box = input.getBoundingClientRect();
    const starts = [0];
    for (let at = value.indexOf('\n'); at >= 0; at = value.indexOf('\n', at + 1)) starts.push(at + 1);
    let low = 0, high = starts.length - 1;
    while (low < high) {
      const middle = (low + high) >> 1;
      if (ruler.top(starts[middle]) < input.scrollTop) low = middle + 1; else high = middle;
    }
    let offset = starts[low], top = ruler.top(offset);
    const caret = input.selectionStart, caretTop = ruler.top(caret);
    if (orCaret && caretTop >= input.scrollTop && caretTop < input.scrollTop + input.clientHeight) {
      offset = caret; top = caretTop;
    }
    ruler.done();
    return {offset, top:box.top + top - input.scrollTop};
  }

  function restoreReadingPosition(position) {
    if (position.place) {
      let target = null;
      for (const block of article.querySelectorAll(blockSelector)) {
        const range = /^[0-9a-f]+:(\d+):(\d+)$/.exec(block.dataset.mdpressInline);
        if (!range) continue;
        target = block;
        if (+range[1] + +range[2] >= position.place.offset) break;
      }
      if (target) {
        const headerBottom = document.querySelector('.page-header')?.getBoundingClientRect().bottom ?? 0;
        window.scrollTo({top:Math.max(0, window.scrollY + target.getBoundingClientRect().top - Math.max(position.place.top, headerBottom)), behavior:'instant'});
        return;
      }
    }
    const heading = position.heading && document.getElementById(position.heading);
    const top = heading && article.contains(heading)
      ? window.scrollY + heading.getBoundingClientRect().top - position.top : position.scroll;
    window.scrollTo({top, behavior:'instant'});
  }

  // Shared with publish_check.js, which may install its half of the group first.
  function authorTools(header) {
    let group = header.querySelector(':scope > .header-author-tools');
    if (!group) {
      group = element('div', 'header-author-tools');
      group.setAttribute('role', 'group');
      group.setAttribute('aria-label', t('Author tools', '作者工具'));
      header.append(group);
    }
    return group;
  }

  function setChapterToggle(active) {
    const label = active ? previewLabel : editChapterLabel;
    chapterToggle.setAttribute('aria-label', label);
    chapterToggle.setAttribute('aria-pressed', String(active));
    chapterToggle.removeAttribute('title');
    linesToggle.hidden = !active;
    chapterToggle.innerHTML = active
      ? '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 7v14M3 4h4a5 5 0 0 1 5 5 5 5 0 0 1 5-5h4v15h-4a5 5 0 0 0-5 2 5 5 0 0 0-5-2H3z"/></svg>'
      : '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 20h4L18.5 9.5a2.8 2.8 0 0 0-4-4L4 16zm9-13 4 4"/></svg>';
  }

  function autosaveChapter(s) {
    clearTimeout(s.autosaveTimer);
    if (s === current && s.touched && !s.exiting && !s.conflict && s.value() !== s.original) {
      s.autosaveTimer = setTimeout(() => { writeChapter(s); }, 650);
    }
  }

  function writeChapter(s) {
    if (s.writing) return s.writing;
    if (!s.revision || s.conflict || s.composing) return false;
    clearTimeout(s.autosaveTimer);
    const text = s.closedText ?? s.value();
    if (text === s.original) return true;
    s.writing = source(s, {method:'PUT', body:JSON.stringify({text, revision:s.revision})})
      .then(({data, code}) => {
        if (code === 409) {
          if (s === current) showConflict(s, data);
          else remember(s);
          return false;
        }
        if (!data.revision || typeof data.changed !== 'boolean') throw Error(t('Unexpected save response.', '保存响应异常。'));
        s.revision = data.revision;
        s.original = text;
        s.wrote ||= data.changed;
        s.failed = false;
        remember(s);
        if (s === current) status(s, '');
        return true;
      })
      .catch(error => {
        s.failed = true;
        if (s === current) status(s, error.message, true);
        return false;
      })
      .then(ok => {
        s.writing = null;
        if (s === current) {
          syncControls(s);
          if (ok) autosaveChapter(s);
        }
        return ok;
      });
    return s.writing;
  }

  async function flushChapter(s) {
    while (s.writing || (s.closedText ?? s.value()) !== s.original) {
      if (!await writeChapter(s)) return false;
    }
    return true;
  }

  async function finishChapter(s) {
    if (s.exiting) return;
    if (s.composing) { s.afterComposition = true; return; }
    s.exiting = true;
    try {
      // An already reported conflict or error can be left with its draft intact.
      if (s.revision && !s.conflict && !s.failed && (s.touched || s.writing) && !await flushChapter(s)) return;
      if (s === current) closeEditor(s);
    } finally {
      s.exiting = false;
    }
  }

  // from is the control pressed: it stands in the section to edit.
  async function edit(trigger, from = trigger) {
    const chapter = trigger === chapterToggle;
    if (chapter && current?.chapter) { finishChapter(current); return; }
    if (current?.passage && !current.conflict) {
      finishPassage(current, {page:page(home(from)), section:trigger.dataset.section});
      return;
    }
    if (current?.trigger === trigger) { current.input.focus(); return; }
    if (current?.busy || current?.saved && current.waiting || settled) return;
    if (current) closeEditor(current, false);
    if (!sections.enter(home(from))) return;
    const s = {trigger, chapter, page:page(), section:trigger.dataset.section, scroll:window.scrollY, top:trigger.getBoundingClientRect().top,
      index:Array.from(article.querySelectorAll('.mdpress-edit-trigger')).indexOf(trigger), original:'', revision:''};
    if (chapter) { s.reading = readingPosition(); s.place = sourcePlace(); }
    current = s;
    const form = s.form = element('section', chapter ? 'mdpress-chapter-source' : 'mdpress-editor');
    form.id = 'mdpress-inline-editor';
    form.setAttribute('aria-label', s.section ? sectionLabel : chapterLabel);
    const head = element('header','mdpress-editor-head');
    const title = element('strong','', trigger.dataset.heading || (s.section ? sectionLabel : chapterLabel));
    const file = element('span','mdpress-editor-file');
    head.append(title, file);
    const input = s.input = element('textarea', chapter ? 'mdpress-chapter-source-input' : 'mdpress-editor-source');
    s.value = () => input.value;
    input.setAttribute('aria-label', chapterLabel);
    input.spellcheck = false;
    const compare = s.compare = element('div','mdpress-editor-conflict');
    compare.hidden = true;
    const disk = s.disk = element('textarea','mdpress-editor-disk');
    disk.readOnly = true;
    s.diskLabel = element('label','', t('Current source on disk', '磁盘上的当前原文'));
    s.diskLabel.append(disk);
    const reviewLabel = chapter ? t('Save reviewed draft', '保存已核对的草稿')
      : t('I have reviewed the current source', '已核对当前原文');
    const review = s.review = button(reviewLabel, '', () => {
      if (!s.latest) return;
      s.original = s.latest.text;
      s.revision = s.latest.revision;
      s.conflict = false;
      compare.hidden = true;
      remember(s);
      syncControls(s);
      if (chapter) {
        s.touched = true;
        writeChapter(s);
      } else status(s, t('Review your draft, then save.', '请确认草稿内容，然后保存。'));
      input.focus({preventScroll:true});
    });
    const copy = button(t('Copy draft', '复制草稿'), '', async () => {
      try { await navigator.clipboard.writeText(input.value); status(s,t('Draft copied.', '草稿已复制。')); }
      catch (_) { input.focus(); input.select(); status(s,t('Draft selected. Use your browser’s Copy command.', '已选中草稿，请使用浏览器的复制命令。')); }
    });
    compare.append(s.diskLabel, review, copy);
    const state = s.status = element('div', chapter ? 'mdpress-chapter-source-status mdpress-editor-status' : 'mdpress-editor-status');
    state.hidden = chapter;
    state.setAttribute('role', 'status');
    const actions = element('div','mdpress-editor-actions');
    s.save = button(t('Save source', '保存源文件'), 'mdpress-editor-save', () => save(s));
    s.save.setAttribute('aria-keyshortcuts','Control+s Meta+s Control+Enter Meta+Enter');
    s.cancel = button(t('Close', '关闭'), '', () => closeEditor(s));
    s.wholeChapter = button(chapterLabel, '', () => chapterToggle?.click());
    s.wholeChapter.hidden = true;
    const recovery = button(t('Copy passage draft', '复制正文草稿'), '', () => {
      const draft = readDraft(recoveryKey(s));
      if (draft) copyPassageDraft(s, draft.text);
    });
    recovery.hidden = true;
    if (chapter) {
      actions.hidden = true;
      actions.append(recovery);
      const field = element('div', 'mdpress-source-field');
      const rows = s.rows = element('div', 'mdpress-chapter-source-input mdpress-source-lines');
      s.lines = [];
      rows.setAttribute('aria-hidden', 'true');
      field.append(input, rows);
      input.addEventListener('scroll', () => { rows.scrollTop = input.scrollTop; }, {passive:true});
      new ResizeObserver(() => fitLines(s)).observe(input);
      form.append(compare, state, field, actions);
      article.append(form);
      article.classList.add('mdpress-source-mode');
      setChapterToggle(true);
      window.scrollTo({top:0, behavior:'instant'});
      input.addEventListener('compositionstart', () => { s.composing = true; });
      input.addEventListener('compositionend', () => requestAnimationFrame(() => {
        s.composing = false;
        if (s !== current) return;
        if (s.afterComposition) {
          s.afterComposition = false;
          finishChapter(s);
        } else autosaveChapter(s);
      }));
    } else {
      actions.append(s.save, s.wholeChapter, s.cancel, recovery);
      form.append(head, input, compare, state, actions);
      (trigger.closest('h1,h2,h3,h4,h5,h6') || trigger).after(form);
      trigger.setAttribute('aria-expanded','true');
      trigger.setAttribute('aria-controls',form.id);
    }
    syncControls(s);
    status(s, t('Loading source…', '正在载入源文件…'));
    input.focus({preventScroll:true});
    input.addEventListener('input', () => {
      s.waiting = false;
      clearTimeout(s.timer);
      s.timer = setTimeout(() => remember(s), 300);
      if (chapter) {
        s.touched = true;
        s.failed = false;
        drawLines(s);
        autosaveChapter(s);
      }
      syncControls(s);
    });
    try {
      const {data} = await source(s);
      if (s !== current) return;
      if (!data.file || !data.revision || typeof data.text !== 'string') throw Error(t('Unexpected source response.', '源文件响应异常。'));
      s.file = data.file;
      file.textContent = data.file;
      s.project = data.project;
      recovery.hidden = !chapter || !readDraft(recoveryKey(s));
      if (chapter) actions.hidden = recovery.hidden;
      s.original = data.text;
      s.revision = data.revision;
      const draft = readDraft(draftKey(s));
      input.value = draft ? draft.text : data.text;
      if (chapter) { drawLines(s); showSourcePlace(s); }
      status(s, draft && draft.text !== data.text
        ? t('Draft restored from this tab.', '已恢复本标签页的草稿。')
        : t('Save with Ctrl/⌘ S. Closing keeps your draft in this tab.', '按 Ctrl/⌘ S 保存。关闭后，草稿保留在本标签页。'));
      if (draft && draft.text !== data.text && draft.revision !== data.revision) {
        s.revision = draft.revision;
        showConflict(s, data);
      }
      syncControls(s);
    } catch (error) {
      if (s !== current) return;
      input.hidden = s.save.hidden = true;
      s.wholeChapter.hidden = !s.section;
      status(s, error.message, true);
      (chapter ? trigger : s.wholeChapter).focus({preventScroll:true});
    }
  }

  function precedingText(block, node, offset) {
    const prefix = document.createRange();
    prefix.selectNodeContents(block);
    prefix.setEnd(node, offset);
    // A heading's permalink mark and generated number are not in the Markdown.
    let added = 0;
    for (const extra of block.querySelectorAll(':scope > .header-anchor, :scope > .heading-number')) {
      if (prefix.comparePoint(extra, 0) === 0) added += extra.textContent.replace(/\s/g, '').length;
    }
    return prefix.toString().replace(/\s/g, '').length - added;
  }

  function editableLink(target) {
    const link = target.closest(authoredLink);
    return link && leaves.contains(link) && editablePage(home(link)) && link.closest(blockSelector) &&
      !target.closest(nonEditable) && link.textContent.trim() ? link : null;
  }
  // An address within a page belongs to the page of its own section.
  function linkAddress(link) {
    const href = link.getAttribute('href');
    return home(link) !== article && /^[#?]/.test(href) ? pageAddress(page(home(link))) + href : link.href;
  }
  window.__mdpressEditingPassage = link => current?.block?.contains(link);

  function diagramIn(block, target) {
    const diagram = target.closest(diagramSelector);
    return !!diagram && block.contains(diagram) && editablePage(home(block));
  }

  function excludedFromEdit(target) {
    return target.closest(nonEditable) || (target.closest('a') && !editableLink(target));
  }

  function pointAt(x, y) {
    // Firefox exposes a caret position instead of WebKit's range API.
    const caret = document.caretPositionFromPoint?.(x, y) || document.caretRangeFromPoint?.(x, y);
    return {node:caret?.offsetNode ?? caret?.startContainer, offset:caret?.offset ?? caret?.startOffset};
  }

  // Anywhere inside a code block is in its code: beside a line is the end of
  // that line, as in any editor.
  function hitCode(block, node, offset) {
    const pre = node.parentElement.closest('pre');
    const before = document.createRange();
    before.selectNodeContents(pre);
    before.setEnd(node, offset);
    const letters = pre.textContent.replace(/\s/g, '');
    const head = before.toString().split('\n').at(-1);
    const rest = pre.textContent.slice(before.toString().length).split('\n')[0];
    const near = precedingText(block, node, offset);
    const after = near > 0 && (!rest.trim() || /\S$/.test(head));
    const place = after ? near - 1 : near;
    const text = graphemes.segment(letters).containing(place)?.segment;
    return text ? {text, near:place, after} : null;
  }

  function hitText(block, x, y, link = null) {
    if (link) {
      // Mouse events can round down the coordinates of a hit on a fractional link edge.
      const box = [...link.getClientRects()].find(rect =>
        x >= rect.left - 1 && x < rect.right && y >= rect.top - 1 && y < rect.bottom);
      if (box) {
        x = Math.max(x, box.left + .5);
        y = Math.max(y, box.top + .5);
      }
    }
    const {node, offset} = pointAt(x, y);
    if (node?.nodeType !== Node.TEXT_NODE || !block.contains(node) || excludedFromEdit(node.parentElement)) return null;
    if (node.parentElement.closest('pre') && !link) return hitCode(block, node, offset);
    const range = document.createRange();
    const segments = graphemes.segment(node.data);
    // The space between two lines belongs to them: it is a third of a paragraph.
    const lineHeight = parseFloat(getComputedStyle(node.parentElement.closest('p, li, h1, h2, h3, h4, h5, h6, td, th') || node.parentElement).lineHeight) || 0;
    const box = block.getBoundingClientRect();
    const reaches = rect => {
      const space = Math.max(0, lineHeight - rect.height) / 2 + .5;
      return y >= Math.max(rect.top - space, Math.min(box.top, rect.top)) && y <= Math.min(rect.bottom + space, Math.max(box.bottom, rect.bottom));
    };
    for (const at of [offset - 1, offset]) {
      const glyph = segments.containing(at);
      if (!glyph?.segment.trim()) continue;
      const end = glyph.index + glyph.segment.length;
      range.setStart(node, glyph.index);
      range.setEnd(node, end);
      // A click in the page margin must not edit the closest paragraph. Between
      // two words the caret can belong to the next one a fraction of a pixel early.
      if ([...range.getClientRects()].some(rect => x >= rect.left - 1 && x <= rect.right + 1 && reaches(rect))) {
        return {text:glyph.segment, near:precedingText(block, node, glyph.index), after:offset >= end};
      }
    }
    return null;
  }

  // Beside the text of a table cell, or in an empty one, is still in the cell.
  function hitCell(block, target) {
    const cell = block.matches('table') && !target.closest('a') && target.closest('td, th');
    return cell ? {cell:[cell.parentElement.rowIndex, cell.cellIndex]} : null;
  }

  function selectedPassage() {
    const selection = window.getSelection();
    if (!selection?.rangeCount || selection.isCollapsed) return null;
    const range = selection.getRangeAt(0);
    const container = range.commonAncestorContainer;
    const target = container.nodeType === Node.ELEMENT_NODE ? container : container.parentElement;
    if (!target || !leaves.contains(target) || excludedFromEdit(target)) return null;
    const block = target.closest(blockSelector);
    const text = authoredText(range);
    if (!text.trim()) return null;
    if (block) return {block, text, near:precedingText(block, range.startContainer, range.startOffset)};

    // A browser range can end at the next paragraph's start without
    // selecting any of its text. Find the actual first and last blocks.
    const walker = document.createTreeWalker(target, NodeFilter.SHOW_TEXT);
    let first, last;
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
      if (!range.intersectsNode(node)) continue;
      const from = node === range.startContainer ? range.startOffset : 0;
      const to = node === range.endContainer ? range.endOffset : node.length;
      if (!node.data.slice(from, to).trim() || node.parentElement.closest(generatedText)) continue;
      const paragraph = node.parentElement.closest(blockSelector);
      if (!spanBlock(paragraph) || excludedFromEdit(node.parentElement)) return null;
      first ??= {paragraph, node, from};
      last = paragraph;
    }
    if (!first) return null;
    const start = first.paragraph;
    const near = precedingText(start, first.node, first.from);
    if (start === last) return {block:start, text, near};
    const span = spanParagraphs(start, last);
    if (!span) return null;
    // Count whitespace selected inside the boundary paragraphs, excluding
    // whatever HTML whitespace the browser puts between blocks.
    const edge = document.createRange();
    if (start.contains(range.startContainer)) {
      edge.selectNodeContents(start);
      edge.setStart(range.startContainer, range.startOffset);
      span.leading = authoredText(edge).match(/^\s*/)[0].length;
    }
    if (last.contains(range.endContainer)) {
      edge.selectNodeContents(last);
      edge.setEnd(range.endContainer, range.endOffset);
      span.trailing = authoredText(edge).match(/\s*$/)[0].length;
    }
    return {block:start, text, near, span};
  }

  function paragraphHasMedia(block) {
    // A heading's edit button carries an icon, not content.
    const selector = 'img, svg:not(button svg), math';
    const rendered = current?.block === block && current.rendered;
    return rendered
      ? rendered.some(node => node.nodeType === Node.ELEMENT_NODE && (node.matches(selector) || node.querySelector(selector)))
      : !!block.querySelector(selector);
  }

  function spanParagraphs(first, last) {
    // Blocks follow one another in the source as on the page, nested or not.
    const blocks = blocksIn(home(first));
    const at = blocks.indexOf(first);
    if (at < 0 || blocks.indexOf(last) <= at) return null;
    const [revision, from, size] = first.dataset.mdpressInline.split(':');
    const start = Number(from);
    let end = start + Number(size);
    const covered = [];
    const gaps = [];
    for (let index = at; blocks[index] !== last;) {
      const block = blocks[++index];
      if (!spanBlock(block) || block.hidden || paragraphHasMedia(block)) return null;
      const [nextRevision, nextFrom, nextSize] = block.dataset.mdpressInline.split(':');
      const next = Number(nextFrom);
      if (revision !== nextRevision || !(next > end)) return null;
      gaps.push([end - start, next - start]);
      end = next + Number(nextSize);
      covered.push(block);
    }
    if (!(end - start <= 8192) || paragraphHasMedia(first)) return null;
    return {marker:`${revision}:${start}:${end - start}`, covered, gaps};
  }

  function dragPoint(event) {
    const {clientX, clientY} = event;
    const range = document.caretRangeFromPoint?.(clientX, clientY);
    const {node, offset} = range ? {node:range.startContainer, offset:range.startOffset} : pointAt(clientX, clientY);
    const target = node?.nodeType === Node.ELEMENT_NODE ? node : node?.parentElement;
    const block = target?.closest(blockSelector);
    if (!proseParagraph(block)) return null;
    return {block, node, offset};
  }

  function dragBookmark({block, node, offset}) {
    const target = node.nodeType === Node.ELEMENT_NODE ? node : node.parentElement;
    const content = target.closest('.cm-content') || block;
    const text = range => {
      const contents = range.cloneContents();
      contents.querySelectorAll('.md-syntax, .cm-widgetBuffer').forEach(mark => mark.remove());
      return contents.textContent;
    };
    const range = document.createRange();
    range.selectNodeContents(content);
    const visible = text(range).replace(/\s/g, '');
    range.setEnd(node, offset);
    const prefix = text(range);
    return {index:blocksIn(leaves).indexOf(block), visible,
      before:prefix.replace(/\s/g, '').length, spaces:prefix.length - prefix.trimEnd().length};
  }

  function restoreDragPoint({index, visible, before, spaces}) {
    const block = blocksIn(leaves)[index];
    if (!proseParagraph(block) || block.textContent.replace(/\s/g, '') !== visible) return null;
    const text = block.textContent;
    let offset = 0;
    while (before && offset < text.length) {
      if (!/\s/.test(text[offset++])) before--;
    }
    while (spaces && /\s/.test(text[offset] || '')) {
      offset++;
      spaces--;
    }
    const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT);
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
      if (offset <= node.length) return {block, node, offset};
      offset -= node.length;
    }
    return null;
  }

  function selectDrag(anchor, focus) {
    if (!anchor?.node.isConnected || !focus?.node.isConnected) return false;
    window.getSelection().setBaseAndExtent(anchor.node, anchor.offset, focus.node, focus.offset);
    return true;
  }

  function dragAcrossPassage(event) {
    const drag = passageDrag;
    if (!drag || drag.pointer !== event.pointerId) return;
    const focus = dragPoint(event);
    if (!drag.editor) {
      if (selectDrag(drag.anchor, focus)) event.preventDefault();
      return;
    }
    const {editor, anchor} = drag;
    drag.focus = null;
    if (!focus || editor !== current || anchor.block === focus.block || editor.passage.composing()) {
      clearSelectionBackdrop();
      return;
    }
    const forward = anchor.block.compareDocumentPosition(focus.block) & Node.DOCUMENT_POSITION_FOLLOWING;
    const [start, end] = forward ? [anchor, focus] : [focus, anchor];
    // A figure, table or code block between the two cannot join one passage,
    // but the drag still selects across it as a page selection does.
    const span = spanParagraphs(start.block, end.block);
    const blocks = blocksIn(leaves);
    const spanned = span ? [start.block, ...span.covered]
      : blocks.slice(blocks.indexOf(start.block), blocks.indexOf(end.block) + 1);
    if (!spanned.includes(editor.block)) {
      clearSelectionBackdrop();
      return;
    }
    drag.focus = focus;
    if (editor.writing || editor.wrote || deferredReload || editor.value() !== editor.original) {
      // Keep this view while autosave and the preview refresh replace it.
      if (event.type === 'pointermove' && start.node.isConnected && end.node.isConnected) {
        const range = document.createRange();
        range.setStart(start.node, start.offset);
        range.setEnd(end.node, end.offset);
        paintSelectionBackdrop(range, spanned);
      } else clearSelectionBackdrop();
      return;
    }

    // A contenteditable selection is clipped to its editing host. Remove the
    // pristine host once the drag crosses it, and continue with a page range.
    const bookmarks = [drag.origin, dragBookmark(focus)];
    clearSelectionBackdrop();
    closeEditor(editor, false);
    [drag.anchor, drag.focus] = bookmarks.map(restoreDragPoint);
    drag.editor = null;
    if (selectDrag(drag.anchor, drag.focus)) event.preventDefault();
  }

  function wordAt(block, hit) {
    let near = 0;
    for (const {segment} of words.segment(block.textContent)) {
      const length = segment.replace(/\s/g, '').length;
      if (hit.near < near + length) return {text:segment, near, preserveMarks:true};
      near += length;
    }
    return null;
  }

  function drawSelectionBackdrop() {
    if (!selectionBackdrop) return;
    const {layer, range, blocks} = selectionBackdrop;
    // Safari paints a layer inside two facing pages as if they were one long
    // column: off the words selected, or over nothing on the page to the right.
    const place = mdpress.pages?.active ? leaves.parentElement : home(blocks[0]);
    if (place && layer.parentElement !== place) place.append(layer);
    const scale = window.devicePixelRatio;
    const pixel = value => Math.round(value * scale) / scale;
    const shapes = [];
    for (const block of blocks) {
      const lineHeight = parseFloat(getComputedStyle(block).lineHeight);
      const bounds = block.getBoundingClientRect();
      const part = document.createRange();
      part.selectNodeContents(block);
      if (block.contains(range.startContainer)) part.setStart(range.startContainer, range.startOffset);
      if (block.contains(range.endContainer)) part.setEnd(range.endContainer, range.endOffset);
      for (const rect of part.getClientRects()) {
        if (!rect.width || !rect.height) continue;
        const padding = Math.max(0, ((lineHeight || rect.height) - rect.height) / 2);
        const top = pixel(Math.max(bounds.top, rect.top - padding));
        const bottom = pixel(Math.min(bounds.bottom, rect.bottom + padding));
        const left = pixel(rect.left);
        const right = pixel(rect.right);
        if (bottom > top && right > left) shapes.push(`M ${left} ${top} H ${right} V ${bottom} H ${left} Z`);
      }
    }
    // Fill the union once so overlapping fragments have the same opacity.
    layer.style.clipPath = shapes.length ? `path("${shapes.join(' ')}")` : 'inset(50%)';
  }

  function paintSelectionBackdrop(range, blocks) {
    if (!selectionBackdrop) {
      const layer = element('span', 'mdpress-selection-backdrop');
      layer.setAttribute('aria-hidden', 'true');
      leaves.classList.add('mdpress-selection-painted');
      selectionBackdrop = {layer};
    }
    selectionBackdrop.range = range;
    selectionBackdrop.blocks = blocks;
    if (CSS.highlights && window.Highlight) CSS.highlights.set('mdpress-selection', new Highlight(range));
    drawSelectionBackdrop();
  }

  function clearSelectionBackdrop() {
    if (!selectionBackdrop) return;
    selectionBackdrop.layer.remove();
    selectionBackdrop = null;
    leaves.classList.remove('mdpress-selection-painted');
    CSS.highlights?.delete('mdpress-selection');
  }

  function paintSelection({range, selected}) {
    paintSelectionBackdrop(range, [selected.block, ...(selected.span?.covered ?? [])]);
  }

  // Whether the selected words are still on the page after it was refreshed.
  function selectionStands() {
    return !!selectionInput && leaves.contains(selectionInput.anchor.node) && leaves.contains(selectionInput.focus.node) &&
      selectionInput.range.toString() === selectionInput.words;
  }

  function positionSelectionInput() {
    if (!selectionInput) return;
    const {field, caret, range} = selectionInput;
    const caretRect = caret.getBoundingClientRect();
    const rect = caretRect.height ? caretRect : range.getBoundingClientRect();
    field.style.left = `${Math.max(0, Math.min(innerWidth - 2, rect.left))}px`;
    field.style.top = `${Math.max(0, Math.min(innerHeight - 1, rect.top))}px`;
    field.style.height = `${Math.max(1, rect.height)}px`;
  }

  function releaseSelectionInput(restore = false) {
    if (!selectionInput) return;
    const {field, range, anchor, focus, composing} = selectionInput;
    selectionInput = null;
    clearSelectionBackdrop();
    field.remove();
    if (restore && leaves.contains(anchor.node) && leaves.contains(focus.node)) {
      restoredSelection = range;
      window.getSelection().setBaseAndExtent(anchor.node, anchor.offset, focus.node, focus.offset);
    }
    if (composing && deferredReload) queueMicrotask(reloadAfterSelection);
  }

  function reloadAfterSelection() {
    if (!deferredReload || selectionInput?.composing) return;
    if (current) { rebuilt(current, {type:'reload'}); return; }
    deferredReload = false;
    window.__mdpressLiveReload?.();
  }

  function copySelection(event, text, html) {
    event.clipboardData.setData('text/plain', text);
    event.clipboardData.setData('text/html', html);
    event.preventDefault();
  }

  function commitSelectionInput(state, replacement) {
    if (selectionInput !== state) return;
    const {selected} = state;
    // The passage takes the focus from the input before it goes.
    if (!openPassage(selected.block, null, {...selected, replacement})) keepUnsaved(replacement);
    if (selectionInput === state) releaseSelectionInput();
    if (!current) reloadAfterSelection();
  }

  // Chrome focuses a link the pointer presses, such as a footnote number a
  // Shift-click extends the selection onto. It takes no typing of its own.
  function readingLink(focused) {
    return focused.matches('a[href]') && leaves.contains(focused) && !focused.closest(nonEditable);
  }

  // Whether the open editor can hand over to text typed over a selection
  // outside it. It stays open until the input method confirms that text.
  function editorHandsOver() {
    if (!current) return true;
    if (current.chapter || current.conflict || current.structuring || (current.saved && !current.waiting)) return false;
    return current.block ? !!current.passage : !current.busy;
  }

  // Native IMEs need an editable focus before the first keystroke. Keep
  // rendering the prose selection until the input method confirms its text.
  function armSelectionInput() {
    const focused = document.activeElement;
    if (selectionPointer !== null || touchSelection || !editorHandsOver() || settled ||
        !CSS.highlights || !window.Highlight ||
        (focused && focused !== selectionInput?.field && excludedFromEdit(focused) && !readingLink(focused))) return;
    const native = window.getSelection();
    if (!native?.rangeCount || native.isCollapsed) return;
    const range = native.getRangeAt(0).cloneRange();
    if (restoredSelection && range.compareBoundaryPoints(Range.START_TO_START, restoredSelection) === 0 &&
        range.compareBoundaryPoints(Range.END_TO_END, restoredSelection) === 0) return;
    const selected = selectedPassage();
    if (!selected || !editablePage(home(selected.block))) return;
    const anchor = {node:native.anchorNode, offset:native.anchorOffset};
    const focus = {node:native.focusNode, offset:native.focusOffset};
    const text = native.toString();
    const caret = range.cloneRange();
    caret.setStart(focus.node, focus.offset);
    caret.collapse(true);
    releaseSelectionInput();
    const field = element('textarea', 'mdpress-selection-input');
    field.tabIndex = -1;
    field.rows = 1;
    field.spellcheck = false;
    field.setAttribute('aria-label', passageLabel);
    const state = selectionInput = {field, range, caret, anchor, focus, selected, text, words:range.toString(), composing:false};
    paintSelection(state);
    field.addEventListener('compositionstart', () => { state.composing = true; });
    field.addEventListener('compositionend', event => {
      state.composing = false;
      if (selectionInput !== state) return;
      if (event.data) commitSelectionInput(state, event.data);
      else {
        field.value = '';
        reloadAfterSelection();
      }
    });
    field.addEventListener('input', event => {
      if (!state.composing && !event.isComposing && field.value) commitSelectionInput(state, field.value);
    });
    field.addEventListener('copy', event => {
      if (selectionInput !== state || !event.clipboardData) return;
      const contents = element('div');
      contents.append(state.range.cloneContents());
      copySelection(event, state.text, contents.innerHTML);
    });
    field.addEventListener('blur', () => {
      // It keeps its place while the window is behind another.
      if (selectionInput === state && document.activeElement !== field) releaseSelectionInput();
    });
    document.body.append(field);
    positionSelectionInput();
    field.focus({preventScroll:true});
  }

  function positionInlineTools(s) {
    if (s.form.hidden) return;
    // The code of a diagram can stand apart from its drawing.
    const beside = mdpress.pages?.active && s.host?.matches('.mdpress-diagram-edit');
    const bounds = (beside ? s.passage.view.dom : s.host || s.block).getBoundingClientRect();
    const headerBottom = document.querySelector('.page-header')?.getBoundingClientRect().bottom ?? 0;
    const viewport = window.visualViewport;
    const top = Math.max(8, headerBottom + 4, (viewport?.offsetTop ?? 0) + 8);
    const bottom = (viewport ? viewport.offsetTop + viewport.height : innerHeight) - s.form.offsetHeight - 8;
    const y = bounds.bottom + 5 > bottom ? bounds.top - s.form.offsetHeight - 5 : bounds.bottom + 5;
    s.form.style.top = `${Math.max(top, Math.min(y, bottom))}px`;
    const right = Math.min(bounds.right, innerWidth - 8);
    s.form.style.left = `${Math.max(8, right - s.form.offsetWidth)}px`;
  }

  async function copyPassageDraft(s, text) {
    try {
      await navigator.clipboard.writeText(text);
      status(s, t('Draft copied.', '草稿已复制。'));
    } catch (_) {
      const field = s.copyField ??= element('textarea', 'mdpress-inline-copy');
      field.value = text;
      field.readOnly = true;
      field.setAttribute('aria-label', t('Markdown draft', 'Markdown 草稿'));
      s.form.append(field);
      field.focus({preventScroll:true});
      field.select();
      status(s, t('Draft selected. Use your browser’s Copy command.', '已选中草稿，请使用浏览器的复制命令。'));
    }
  }

  function inlineTools(s) {
    s.form = element('div', 'mdpress-inline-tools');
    s.form.setAttribute('role', 'group');
    s.form.setAttribute('aria-label', passageLabel);
    s.form.hidden = true;
    s.cancel = button(t('Close', '关闭'), '', () => closeEditor(s));
    s.copy = button(t('Copy draft', '复制草稿'), '', () => copyPassageDraft(s, s.value()));
    s.copy.hidden = true;
    s.wholeChapter = button(chapterLabel, '', () => {
      closeEditor(s, false);
      chapterToggle?.click();
    });
    s.wholeChapter.hidden = true;
    s.status = element('span', 'mdpress-inline-status');
    s.status.setAttribute('role', 'status');
    s.form.append(s.cancel, s.copy, s.wholeChapter, s.status);
    document.body.append(s.form);
  }

  async function mountPassage(s, hit, edge) {
    let typedToOpen = false;
    try {
      // A passage that goes on in a rebuilt page is there before it is drawn.
      const {data} = s.source ? {data:s.source} : await source(s);
      while (s.pending?.composing) {
        await new Promise(resolve => s.pending.field.addEventListener('compositionend', () => requestAnimationFrame(resolve), {once:true}));
      }
      if (s !== current || !s.block.isConnected) return;
      const select = s.selection;
      if (!select && !s.resume && window.getSelection()?.isCollapsed === false) {
        recoverPassages();
        closeEditor(s, false);
        armSelectionInput();
        return;
      }
      if (!data.file || !data.revision || typeof data.text !== 'string') throw Error(t('Unexpected source response.', '源文件响应异常。'));
      // Only line breaks, and the > of a quote's blank lines, part the
      // blocks. Anything else there is source the page does not show.
      if (s.span && !s.span.gaps.every(([from, to]) => /^[ \t]*\n[ \t>\n]*$/.test(data.text.slice(from, to)))) throw Error(t('Edit the chapter source to replace this selection.', '请在整章源码中替换此选区。'));
      s.file = data.file;
      s.project = data.project;
      s.original = data.text;
      s.revision = data.revision;
      s.unique = data.unique;
      const draft = s.resume ? null : readDraft(draftKey(s));
      const value = draft?.text ?? s.original;
      typedToOpen = !draft && select?.replacement !== undefined;
      const table = !s.span && s.block.matches('table');
      const host = element('span', 'mdpress-inline-edit');
      if (!table) s.host = host;
      const pageLines = table ? null : mdpress.phraseLines(s.block);
      const shown = s.span || table ? null : window.__mdpressReadPage(s.block, value, host);
      // Shorter for a moment, a page read to its end would scroll back.
      // Divided between pages, it is as tall as its parts together.
      article.style.minHeight = `${[...article.getClientRects()].reduce((sum, part) => sum + part.height, 0)}px`;
      if (table) {
        // A copy of the table that can be edited stands in its place.
      } else if (s.span && headingBlock(s.block)) {
        // A span opening on a heading stays out of the heading's styling.
        const bounds = s.block.getBoundingClientRect();
        host.style.minHeight = `${bounds.height}px`;
        s.block.before(host);
        s.block.hidden = true;
      } else {
        s.rendered = [...s.block.childNodes];
        keepLook(s.block, () => s.block.replaceChildren(host));
      }
      touch(s.block);
      if (s.span) {
        s.span.covered.forEach(touch);
        s.span.hiddenElements = coveredElements(s.span.covered);
        for (const element of s.span.hiddenElements) element.hidden = true;
      }
      if (!table) s.startTop = host.getBoundingClientRect().top;
      // A diagram opens with the caret in its code: typing before the fence would break it.
      const fence = edge === null && s.rendered?.some(node => node.matches?.(diagramSelector)) && /^[ \t]*(`{3,}|~{3,}).*\n/.exec(value);
      const options = {
        resume:s.resume,
        caret:Number.isInteger(edge) ? Math.min(edge, value.length) : edge === 'end' ? value.length : fence ? fence[0].length : 0,
        page: shown, pageLines: s.span ? null : pageLines,
        hit, select: draft && s.span ? null : select, label:passageLabel, redraw:!!(draft || s.stale || s.resume),
        compactSoftBreaks:s.block.matches('p, span') || !!s.span,
        paragraphBreaks:proseParagraph(s.block) || !!s.span,
        onChange() {
          if (!s.passage) return;
          s.typedAt = Date.now();
          clearTimeout(s.timer);
          s.timer = setTimeout(() => remember(s), 300);
          autosavePassage(s);
          syncControls(s);
          positionInlineTools(s);
        },
        onKeyDown(event) {
          if (event.isComposing || event.keyCode === 229) return false;
          if (!event.shiftKey && !event.altKey && !event.metaKey && !event.ctrlKey && stepPassage(s, event.key)) return true;
          if (event.key === 'Tab' && !event.shiftKey && !s.form.hidden) {
            s.cancel.focus({preventScroll:true});
            return true;
          }
          return false;
        },
      };
      s.passage = table ? window.__mdpressCreateTableEditor(s.block, value, {...options, original:s.original, chinese})
        : window.__mdpressCreatePassageEditor(host, value, options);
      if (table) {
        s.host = s.passage.element;
        s.startTop = s.host.getBoundingClientRect().top;
      }
      article.style.minHeight = '';
      if (s.span && !draft && !s.passage.matched) throw Error(t('Edit the chapter source to replace this selection.', '请在整章源码中替换此选区。'));
      if (select?.replacement && !s.passage.matched) keepUnsaved(select.replacement);
      s.value = () => s.closedText ?? s.passage.value();
      s.host.addEventListener('compositionend', () => requestAnimationFrame(() => {
        if (s !== current) return;
        if (s.exit) finishPassage(s, s.exit.next);
        else autosavePassage(s);
      }));
      inlineTools(s);
      syncControls(s);
      positionInlineTools(s);
      if (s.pending && s.pending === pendingPassages[0]) {
        const text = s.pending.field.value;
        // The passage has taken the text typed first, or kept it as unsaved.
        s.pending.select = null;
        if (text && (draft || ((hit || select) && !s.passage.matched))) recoverPassages();
        else {
          if (text) s.passage.insertText(text);
          const {field} = pendingPassages.shift();
          // The input method stays on when the focus goes straight across.
          if (!pendingPassages.length) s.passage.focus();
          field.remove();
          if (pendingPassages.length || s.pending.save) s.exit = {next:pendingPassages[0]};
        }
      }
      if (!pendingPassages.length && s.resume?.focused !== false) s.passage.focus();
      if (draft && draft.text !== s.original) status(s, t('Draft restored.', '已恢复草稿。'));
      if (!s.resume) remember(s);
    } catch (error) {
      article.style.minHeight = '';
      if (s !== current || !s.block.isConnected) return;
      // Someone else changed the file after this page was built, so its
      // markers no longer fit. Find the passage in the rebuilt page, which is
      // waiting or on its way.
      if (error.changed && !s.host && s.destination?.tag) {
        const waiting = deferredReload;
        current = null;
        deferredReload = false;
        const next = nextAfterReload = Object.assign(blockDestination(s.block), s.destination,
          {block:null, anchor:null, staleRevisions:new Set(), previewRevision:null});
        const place = pendingPassages.indexOf(s.destination);
        if (place >= 0) pendingPassages[place] = next;
        if (waiting) window.__mdpressLiveReload?.();
        else setTimeout(() => {
          if (nextAfterReload !== next) return;
          nextAfterReload = null;
          recoverPassages();
          window.__mdpressLiveReload?.();
        }, 5000);
        return;
      }
      recoverPassages(s.selection);
      if (s.host) restoreBlock(s);
      s.host = null;
      s.passage = null;
      s.revision = '';
      if (!s.form) inlineTools(s);
      s.copy.hidden = true;
      s.wholeChapter.hidden = false;
      status(s, error.message, true);
      s.wholeChapter.focus({preventScroll:true});
    } finally {
      s.selection = null;
      if (s === current && s.passage) {
        if (s.exit) finishPassage(s, s.exit.next);
        else if (typedToOpen) autosavePassage(s);
        // The page may have been rebuilt since the text now shown was saved.
        if (s.stale) refreshKept();
      }
    }
  }

  function openPassage(block, hit = null, select = null, edge = null, destination = null) {
    if (!editablePage(home(block)) || !window.__mdpressCreatePassageEditor || followingLink || current?.block === block) return false;
    if (current?.conflict || current?.structuring) return false;
    if (current && !current.block) {
      if (settled || current.busy || current.chapter) return false;
      closeEditor(current, false);
    }
    if (!destination && (hit || edge || select?.replacement !== undefined) && (!settled || pendingPassages.length)) {
      destination = {page:page(home(block)), block, tag:block.tagName, text:block.textContent, hit, select, edge};
      capturePassage(destination);
      if (pendingPassages.length > 1) return true;
    }
    if (settled) return false;
    if (current?.block) {
      const next = destination ?? blockDestination(block, hit, select, edge);
      if (current.saved && current.waiting) {
        current.exit = {next};
        // A rebuild that arrived during a composition has waited for it.
        if (deferredReload) completePassage(current);
      } else finishPassage(current, next);
      return true;
    }
    if (!sections.enter(block)) return false;
    // Its source opens whole, and the page shows it whole again afterwards.
    for (const code of block.querySelectorAll('.code-wrapper.mdpress-folded')) code.dispatchEvent(new Event('mdpress-reveal'));
    const stale = release(block) || outdated.has(block);
    for (const covered of select?.span?.covered ?? []) release(covered);
    const top = block.getBoundingClientRect().top;
    const span = select?.span;
    const marker = span?.marker ?? block.dataset.mdpressInline;
    const s = current = {block, page:page(), marker, span, top, startTop:top, selection:select,
      previewRevision:marker.split(':')[0], previewDelta:0, staleRevisions:new Set(), stale, destination,
      pending:destination?.field ? destination : null,
      index:blocksIn(article).indexOf(block)};
    mountPassage(s, hit, edge);
    return true;
  }

  function stepPassage(s, key) {
    const back = key === 'ArrowLeft' || key === 'ArrowUp' || key === 'Backspace';
    if (key === 'Backspace' || key === 'Delete') {
      if (!proseParagraph(s.block) || !s.passage.atEdge(back ? key : 'ArrowRight')) return false;
      if (emptyParagraph(s)) {
        changeParagraph(s, {kind:'remove'}, emptyDestination(s, back));
        return true;
      }
      const edge = passageEdge(s, back);
      const adjacent = back ? edge.previousElementSibling : edge.nextElementSibling;
      if (!proseParagraph(adjacent)) return false;
      changeParagraph(s, {
        kind:back ? 'previous' : 'next',
        neighbor:adjacent.dataset.mdpressInline,
      });
      return true;
    }
    if (!['ArrowLeft', 'ArrowUp', 'ArrowRight', 'ArrowDown'].includes(key) || !s.passage.atEdge(key)) return false;
    const adjacent = nearbyPassage(passageEdge(s, back), back);
    return adjacent ? openPassage(adjacent, null, null, back ? 'end' : 'start') : false;
  }

  function linkModifier(event) {
    return (event.metaKey || event.ctrlKey) && !event.altKey && !event.shiftKey;
  }

  function activeLink(target) {
    return current?.host?.contains(target) ? target.closest('[data-link-target]') : null;
  }

  async function linkDestination(href, sourcePage) {
    const base = sourcePage && !/^[#?]/.test(href) ? new URL(sourcePage, location.origin + bookRoot) : location.href;
    let destination = new URL(href, base);
    if (!['http:', 'https:', 'mailto:', 'tel:'].includes(destination.protocol)) throw Error(t('This link cannot be opened.', '无法打开此链接。'));
    if (sourcePage && !/^(?:[#/?]|[a-z][a-z0-9+.-]*:)/i.test(href) &&
        /\.(?:md|markdown)$/i.test(decodeURI(destination.pathname))) {
      const query = new URLSearchParams({page:sourcePage, target:href});
      const response = await fetch('/__mdpress_edit.link?' + query, {headers:{'X-Mdpress-Editor':'1'}, cache:'no-store'});
      if (!response.ok) throw Error(t('This chapter is not in the preview.', '这章不在当前预览中。'));
      destination = new URL((await response.json()).href, base);
    }
    return destination.href;
  }

  async function saveBeforeLink(s) {
    if (!s) return true;
    remember(s);
    if (s.conflict || s.structuring || s.finishing || s.passage?.composing() || s.composing) return false;
    if (s.block && !s.passage) return s.selection?.replacement === undefined;
    if (!s.revision) return false;
    if (s.passage) return await flushPassage(s) && s === current;
    if (s.chapter) return flushChapter(s);
    if (s.busy) return false;
    if (s.value() !== s.original) await save(s);
    return !s.conflict && s.value() === s.original;
  }

  async function followLink(href, sourcePage) {
    if (followingLink) return;
    followingLink = true;
    const s = current;
    const from = page();
    try {
      const destination = await linkDestination(href, sourcePage);
      // Another site opens in a tab of its own, so the chapter and any
      // unsaved edit stay where they are.
      if (/^https?:$/.test(new URL(destination).protocol) && new URL(destination).origin !== location.origin) {
        const tab = element('a');
        tab.href = destination;
        tab.target = '_blank';
        tab.rel = 'noopener noreferrer';
        tab.hidden = true;
        document.body.append(tab);
        tab.click();
        tab.remove();
        return;
      }
      if (page() !== from || current !== s || !await saveBeforeLink(s)) return;
      if (page() !== from || (current && current !== s)) return;
      if (s?.passage) closeInPlace(s);
      else if (s) closeEditor(s, false);
      if (deferredReload) {
        deferredReload = false;
        await window.__mdpressLiveReload?.();
        if (page() !== from || current) return;
      }
      // Let the normal chapter router handle anchors, history and scroll.
      const jump = element('a');
      jump.href = destination;
      jump.hidden = true;
      article.append(jump);
      jump.click();
      jump.remove();
    } catch (error) {
      if (s && s === current) status(s, error.message, true);
    } finally { followingLink = false; }
  }

  // Holding Command (Ctrl elsewhere) turns links into something to click.
  // The pointer reports the key too, in case it went down in another window.
  function showLinkKeys(event) {
    document.documentElement.classList.toggle('mdpress-link-keys', linkModifier(event));
  }
  addEventListener('keydown', showLinkKeys, true);
  addEventListener('keyup', showLinkKeys, true);
  leaves.addEventListener('pointermove', showLinkKeys, {passive:true});
  addEventListener('blur', () => document.documentElement.classList.remove('mdpress-link-keys'));

  window.__mdpressFollowEditableLink = link => {
    if (!editableLink(link)) return false;
    followLink(linkAddress(link));
    return true;
  };

  // The section pointed at becomes the one being read, but only after an open
  // edit is saved: opening a passage there sees to that.
  sections.leaving = () => !engaged();
  leaves.addEventListener('click', event => {
    if (home(event.target) === article) return;
    if (!engaged()) { sections.enter(event.target); return; }
    const link = event.target.closest('a[href]');
    if (!link || editableLink(event.target) || !/^[#?]/.test(link.getAttribute('href')) || event.button !== 0 ||
        event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    event.stopPropagation();
    followLink(linkAddress(link));
  }, true);

  leaves.addEventListener('mousedown', event => {
    if (event.button === 0 && linkModifier(event) && activeLink(event.target)) {
      event.preventDefault();
      event.stopPropagation();
      return;
    }
    if (!editablePage(home(event.target)) || event.defaultPrevented || event.button !== 0 || ![2, 3].includes(event.detail) ||
        event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    if (current?.host?.contains(event.target)) {
      // CodeMirror selects a word itself. Its triple click selects a line,
      // whereas the inline editing unit here is the complete paragraph.
      if (event.detail === 3 && proseParagraph(current.block) && !current.host.inert) {
        event.preventDefault();
        event.stopPropagation();
        current.passage.selectAll();
      }
      return;
    }
    if (excludedFromEdit(event.target)) return;
    const block = event.target.closest(blockSelector);
    if (!proseParagraph(block)) return;
    const hit = hitText(block, event.clientX, event.clientY, editableLink(event.target));
    if (!hit) return;
    const select = event.detail === 3 ? {whole:true} : wordAt(block, hit);
    if (!select) return;
    // If the first click is still fetching Markdown, update its pending
    // selection before the browser can select or focus the rendered text.
    if (current?.block === block && !current.passage && !current.form) current.selection = select;
    else if (!openPassage(block, null, select)) return;
    event.preventDefault();
    window.getSelection()?.removeAllRanges();
    if (document.activeElement === block) block.blur();
  }, true);

  leaves.addEventListener('click', event => {
    if (event.defaultPrevented || event.button !== 0) return;
    const link = editableLink(event.target);
    const active = activeLink(event.target);
    if ((event.detail === 1 && linkModifier(event) && (link || active)) ||
        (event.detail === 0 && event.isTrusted && link)) {
      event.preventDefault();
      if (link) followLink(linkAddress(link));
      else followLink(active.dataset.linkTarget, current.page);
      return;
    }
    if (!event.detail || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    if (link) event.preventDefault();
    if (event.detail !== 1 || selectionInput || window.getSelection()?.isCollapsed === false) return;
    const block = event.target.closest(blockSelector);
    // A paragraph saved a moment ago still shows its closed editor.
    if (!(block && release(block)) && excludedFromEdit(event.target)) return;
    const hit = block && (hitText(block, event.clientX, event.clientY, link) ?? hitCell(block, event.target));
    if (hit) openPassage(block, hit);
    // A drawn diagram has few glyphs to hit: a click anywhere on it opens its source.
    else if (block && diagramIn(block, event.target)) openPassage(block);
    else if (current?.passage && !current.host.contains(event.target) && !current.block.contains(event.target)) {
      finishPassage(current);
    }
  });
  // So does a click on the space around the text: the margins, which turn the
  // pages where there are two, and the header. A drag that began in the text
  // and ends there selects.
  document.addEventListener('click', event => {
    if (!pressedAround || !current?.passage || event.defaultPrevented || event.button !== 0 || !event.detail ||
        leaves.contains(event.target) || !event.target.closest('.main') || event.target.closest('.header-more-menu, .chapter-menu')) return;
    const control = event.target.closest(nonEditable + ', a');
    if (control && !control.matches('.page-turn')) return;
    // The focus going back to it would turn the pages back as well.
    current.left = true;
    finishPassage(current);
  });

  // The page title comes from the chapter list, not from an editable block.
  // Editing it changes the list entry and the heading that repeats it.
  const titleChrome = '.header-anchor, .heading-number, .mdpress-title-trigger';
  function chapterTitle(section = article) {
    if (!editablePage(section)?.hasAttribute('data-mdpress-title-editable')) return null;
    const h = section.querySelector(':scope > [data-reader-chapter] ~ h1');
    return h && !h.hasAttribute('data-mdpress-inline') ? h : null;
  }
  function titleText(h) {
    const copy = h.cloneNode(true);
    copy.querySelectorAll(titleChrome).forEach(e => e.remove());
    return copy.textContent.replace(/\s+/g, ' ').trim();
  }
  function editTitle(h) {
    if (titleEdit || current || !h.isConnected) return;
    const from = titleText(h);
    const field = element('span', 'mdpress-title-field', from);
    field.contentEditable = 'true';
    field.spellcheck = false;
    field.setAttribute('role', 'textbox');
    field.setAttribute('aria-label', titleLabel);
    const text = [...h.childNodes].filter(n => !(n.nodeType === Node.ELEMENT_NODE && n.matches(titleChrome)));
    const state = titleEdit = {h, field, from, text, page:page(home(h)), composing:false, busy:false};
    touch(h);
    text.forEach(n => n.remove());
    h.insertBefore(field, h.querySelector(':scope > .mdpress-title-trigger'));
    h.querySelector(':scope > .mdpress-title-trigger')?.setAttribute('aria-expanded', 'true');
    field.addEventListener('compositionstart', () => { state.composing = true; });
    field.addEventListener('compositionend', () => { state.composing = false; });
    field.addEventListener('keydown', event => {
      if (event.isComposing || state.composing || event.keyCode === 229) return;
      if (event.key === 'Enter' || event.key === 'Escape') {
        event.preventDefault();
        event.stopPropagation();
        if (event.key === 'Enter') commitTitle(state);
        else closeTitle(state, {focus:true});
      } else if ((event.metaKey || event.ctrlKey) && /^[biu]$/i.test(event.key)) event.preventDefault();
    });
    field.addEventListener('paste', event => {
      event.preventDefault();
      const pasted = event.clipboardData?.getData('text/plain') || '';
      document.execCommand('insertText', false, pasted.replace(/\s+/g, ' '));
    });
    field.addEventListener('drop', event => event.preventDefault());
    field.addEventListener('blur', () => { if (titleEdit === state && !state.busy) commitTitle(state); });
    field.focus({preventScroll:true});
    const range = document.createRange();
    range.selectNodeContents(field);
    const native = window.getSelection();
    native.removeAllRanges();
    native.addRange(range);
  }
  function closeTitle(state, {focus = false, title} = {}) {
    if (titleEdit !== state) return;
    titleEdit = null;
    const {h, field, text} = state;
    if (field.isConnected) {
      // Keep a saved title in place until the rebuilt page replaces it.
      if (title) {
        field.replaceWith(title);
        mdpress.wrapPhrases(h);
      } else field.replaceWith(...text);
      const trigger = h.querySelector(':scope > .mdpress-title-trigger');
      trigger?.setAttribute('aria-expanded', 'false');
      if (focus) trigger?.focus({preventScroll:true});
    }
    followHeldTurn();
    if (deferredReload) reloadAfterSelection();
  }
  async function commitTitle(state) {
    if (titleEdit !== state || state.busy || state.composing) return;
    const {h, field, from} = state;
    const title = field.textContent.replace(/\s+/g, ' ').trim();
    if (!title || title === from) { closeTitle(state); return; }
    state.busy = true;
    field.contentEditable = 'false';
    h.setAttribute('aria-busy', 'true');
    let message = '';
    try {
      const response = await fetch('/__mdpress_edit.title', {
        method:'PUT', cache:'no-store', credentials:'same-origin',
        headers:{'X-Mdpress-Editor':'1', 'Content-Type':'application/json'},
        body:JSON.stringify({page:state.page, from, title}),
      });
      const data = await response.json().catch(() => ({}));
      if (response.status === 409) message = t('The title changed on disk.', '磁盘上的章节标题已更改。');
      else if (!response.ok) message = data.error || t('The title could not be saved', '标题未能保存') + ' (' + response.status + ')';
    } catch (_) {
      message = t('The title could not be saved. Check that the preview is still running.', '标题未能保存，请确认预览服务仍在运行。');
    }
    h.removeAttribute('aria-busy');
    // A rebuild or a chapter change can detach the heading before the
    // response arrives. The draft and its explanation live outside the page.
    if (message) keepUnsaved(title, message);
    closeTitle(state, {title:message ? null : title});
  }
  function keepTitleDraft() {
    if (titleEdit && titleEdit.field.textContent !== titleEdit.from) keepUnsaved(titleEdit.field.textContent);
  }
  function installTitle(section) {
    const h = chapterTitle(section);
    if (!h || h.querySelector(':scope > .mdpress-title-trigger')) return;
    const trigger = button('', 'mdpress-title-trigger', () => editTitle(h));
    trigger.setAttribute('aria-label', titleLabel);
    trigger.setAttribute('aria-expanded', 'false');
    trigger.title = titleLabel;
    trigger.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m15 5 4 4M4 20l4.5-1 12-12a2.8 2.8 0 0 0-4-4l-12 12L4 20Z"/></svg>';
    h.append(trigger);
  }
  leaves.addEventListener('click', event => {
    if (event.defaultPrevented || event.button !== 0 || event.detail !== 1 || titleEdit || current ||
        event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    const h = chapterTitle(home(event.target));
    if (!h?.contains(event.target) || event.target.closest(titleChrome + ', a, button')) return;
    if (window.getSelection()?.isCollapsed === false) return;
    editTitle(h);
  });

  function install() {
    const meta = editablePage();
    if (meta && !chapterToggle) {
      const header = document.querySelector('.page-header .header-right');
      if (header) {
        chapterToggle = button('', 'mdpress-source-toggle', () => edit(chapterToggle));
        chapterToggle.dataset.section = '';
        chapterToggle.setAttribute('aria-controls', article.id);
        linesToggle = button('', 'mdpress-source-toggle mdpress-lines-toggle', toggleLines);
        linesToggle.setAttribute('aria-label', t('Line numbers', '行号'));
        linesToggle.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M10 6h11M10 12h11M10 18h11M4 4l1.5-1v6M3.6 14.6a1.5 1.5 0 0 1 2.9.6c0 1.6-2.9 2.6-2.9 4.8h3"/></svg>';
        setLinesToggle();
        setChapterToggle(false);
        authorTools(header).prepend(chapterToggle, linesToggle);
      }
    }
    if (chapterToggle) chapterToggle.hidden = !meta;
    decorate(article);
  }

  // The sections beside the one being read have their controls from the start,
  // so none of their text moves when the reader goes on to them.
  function decorate(section) {
    if (!editablePage(section)) return;
    installTitle(section);
    // A title-only chapter has no inline passage to click. Reuse the source
    // editor and keep the prompt out of the manuscript and published book.
    // A rebuild keeps the blocks it did not change, with their controls.
    const empty = section.querySelector(':scope > .reader-bookmark-slot + h1 + .page-nav');
    if (empty && chapterToggle && !section.querySelector(':scope > .mdpress-start-writing')) {
      const start = button(t('Start writing', '开始写作'), 'mdpress-start-writing reader-primary', () => edit(chapterToggle, start));
      empty.before(start);
    }
    for (const link of section.querySelectorAll(authoredLink)) {
      if (editableLink(link)) link.classList.add('mdpress-editable-link');
    }
    // An id that the section being read has too is held back in the others.
    const headings = [...section.querySelectorAll(':is(h2,h3,h4,h5,h6):is([id],[data-held-id])')]
      .filter(h => !h.closest('nav, aside') && !h.querySelector(':scope > .mdpress-edit-trigger'));
    for (const h of headings) {
      const trigger = button('', 'mdpress-edit-trigger', () => edit(trigger));
      trigger.dataset.section = h.id || h.dataset.heldId;
      trigger.dataset.heading = h.textContent.replace(/^#/, '').trim();
      trigger.setAttribute('aria-label', sectionLabel + ' · ' + trigger.dataset.heading);
      trigger.setAttribute('aria-expanded','false');
      trigger.title = sectionLabel + ' (Alt+Shift+E)';
      trigger.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m15 5 4 4M4 20l4.5-1 12-12a2.8 2.8 0 0 0-4-4l-12 12L4 20Z"/></svg>';
      h.append(trigger);
    }
  }
  document.addEventListener('editor-preview-reload', event => {
    const detail = event.detail || {};
    if (detail.type !== 'reload' && detail.type !== 'error') return;
    if (detail.type === 'reload') {
      deferredReload = true;
      refreshKept();
    }
    if (!current) return;
    if (current.busy && !current.block && !current.chapter) current.eventDuringSave = detail;
    else rebuilt(current, detail);
  });
  document.addEventListener('mdpress-section', () => {
    article = document.querySelector('#main-content');
    turnHeld = false;
  });
  document.addEventListener('mdpress-chapter', () => {
    sections.all.forEach(decorate);
    dropReplaced();
    followHeldTurn();
  });
  // Passages left in the sections beside get their rendering too.
  document.addEventListener('reader-book-rebuild', refreshKept);
  document.addEventListener('mdpress-page-turn', () => {
    if (engaged() || titleEdit || article.querySelector('.mdpress-inline-edit')) turnHeld = true;
  });
  document.addEventListener('reader-page-change', event => {
    // The reader went on to a section beside this one. All text is still there.
    if (event.detail?.beside) { install(); return; }
    if (titleEdit && !titleEdit.busy && !titleEdit.field.isConnected) {
      keepTitleDraft();
      titleEdit = null;
    }
    passageDrag = null;
    clearSelectionBackdrop();
    if (selectionStands()) {
      // What is typed next still goes over them.
      paintSelection(selectionInput);
      positionSelectionInput();
    } else releaseSelectionInput();
    restoredSelection = null;
    if (current) {
      if (current.chapter && current.revision && !current.composing && (current.touched || current.writing)) {
        current.closedText = current.value();
        flushChapter(current);
      }
      if (current.passage) {
        // The router has already replaced this chapter. Freeze the last input
        // before releasing CodeMirror, then finish any writes in revision order.
        const s = current;
        const beside = s.block.isConnected && home(s.block) !== article;
        s.closedText = s.value();
        const saves = !s.conflict && !s.passage.composing();
        const changed = s.wrote || s.writing || s.closedText !== s.original;
        if (!s.saved && saves) {
          flushPassage(s).then(ok => {
            if (!ok) {
              release(s.block);
              keepUnsaved(s.closedText);
            } else if (beside && !s.span) rebasePage(s);
          });
        }
        // Its section can still be on the pages, and shows the text saved.
        if (beside && saves && changed) {
          s.saved = s.inPlace = true;
          s.passage.settle();
          syncControls(s);
        }
      }
      closeEditor(current, false, !!current.inPlace);
    }
    if (nextAfterReload || focusAfterReload) mdpress.showWholeChapter?.();
    if (settled) {
      // The router has replaced the chapter, so only release editor resources.
      kept.add(settled);
      settled = null;
    }
    dropReplaced();
    install();
    if (deferredReload) {
      deferredReload = false;
      queueMicrotask(() => window.__mdpressLiveReload?.());
    }
    if (nextAfterReload && !shownPage(nextAfterReload.page)) nextAfterReload = null;
    if (!nextAfterReload) recoverPassages();
    if (nextAfterReload) {
      const next = nextAfterReload;
      const revision = article.querySelector(blockSelector)?.dataset.mdpressInline.split(':')[0];
      if (revision === next.previewRevision || !next.staleRevisions.has(revision)) {
        nextAfterReload = null;
        requestAnimationFrame(() => {
          if (!shownPage(next.page)) return;
          if (!current) resumePassage(next);
          else if (next === pendingPassages[0]) recoverPassages();
        });
      }
      focusAfterReload = null;
    }
    if (focusAfterReload?.page === page() && focusAfterReload.reading) {
      const position = focusAfterReload.reading;
      requestAnimationFrame(() => { if (!current) restoreReadingPosition(position); });
    } else if (focusAfterReload?.page === page() && document.activeElement === document.body) {
      const {block, section, index, top} = focusAfterReload;
      const elements = [...article.querySelectorAll(block ? blockSelector : '.mdpress-edit-trigger')];
      const target = block ? elements[Math.min(index, elements.length - 1)]
        : elements.find(b => b.dataset.section === section) || elements[index];
      // The site router restores its saved scroll position after this event.
      if (target) requestAnimationFrame(() => {
        if (!target.isConnected || document.activeElement !== document.body) return;
        if (block) focusBlock(target);
        else target.focus({preventScroll:true});
        window.scrollBy({top:target.getBoundingClientRect().top - top, behavior:'instant'});
      });
    }
    focusAfterReload = null;
    followHeldTurn();
  });
  document.addEventListener('selectionchange', armSelectionInput);
  document.addEventListener('reader-selection-clear', () => releaseSelectionInput());
  document.addEventListener('pointerdown', event => {
    if (!event.isPrimary || event.button !== 0) return;
    selectionPointer = event.pointerId;
    pressedAround = !leaves.contains(event.target);
    touchSelection = event.pointerType === 'touch';
    restoredSelection = null;
    // Some engines confirm the unfinished preedit on blur. A click away
    // cancels this pending replacement before focus leaves the input.
    if (!event.target.closest('.reader-selection-tools')) releaseSelectionInput();
    if (passageDrag?.editor) clearSelectionBackdrop();
    passageDrag = null;
    const editor = current;
    if (touchSelection || event.shiftKey || event.metaKey || event.ctrlKey || event.altKey ||
        !editor?.passage || editor.saved || editor.structuring || editor.conflict || editor.span ||
        !proseParagraph(editor.block) || !leaves.contains(event.target)) return;
    const anchor = dragPoint(event);
    if (anchor) passageDrag = {editor, anchor, origin:dragBookmark(anchor), pointer:event.pointerId};
  }, true);
  document.addEventListener('pointermove', dragAcrossPassage, true);
  document.addEventListener('pointerup', event => {
    if (event.pointerId !== selectionPointer) return;
    dragAcrossPassage(event);
    const drag = passageDrag;
    passageDrag = null;
    selectionPointer = null;
    if (drag?.editor && drag.editor === current && drag.focus) {
      finishPassage(current, {page:page(), dragSelection:[drag.origin, dragBookmark(drag.focus)]});
      return;
    }
    armSelectionInput();
  });
  document.addEventListener('pointercancel', event => {
    if (event.pointerId !== selectionPointer) return;
    selectionPointer = null;
    if (passageDrag?.editor) clearSelectionBackdrop();
    passageDrag = null;
  });
  document.addEventListener('contextmenu', () => releaseSelectionInput(true), true);
  // Preserve keystrokes sent while the selected passage is opening. Once
  // mounted, CodeMirror handles input and composition normally.
  document.addEventListener('keydown', event => {
    const queued = pendingPassages.at(-1);
    if (event.key === 'Backspace' && !event.isComposing && event.target === queued?.field && !queued.field.value && queued.select?.replacement) {
      queued.select.replacement = [...queued.select.replacement].slice(0, -1).join('');
      event.preventDefault();
      return;
    }
    if (event.isComposing || selectionInput?.composing || event.keyCode === 229 || event.defaultPrevented || event.metaKey || event.ctrlKey || event.altKey ||
        (event.target !== selectionInput?.field && event.target.closest('input,textarea,select,[contenteditable="true"]')) ||
        document.querySelector('dialog[open], [aria-modal="true"]:not([hidden])')) return;
    const erase = event.key === 'Backspace' || event.key === 'Delete';
    // Let the focused textarea and the platform handle printable input.
    if (event.target === selectionInput?.field && !erase && event.key !== 'Enter') return;
    const replacement = erase ? '' : event.key === 'Enter' ? '\n' : [...event.key].length === 1 ? event.key : null;
    if (replacement === null) return;
    const pending = current?.selection;
    if (pending) {
      const previous = pending.replacement ?? '';
      pending.replacement = erase ? [...previous].slice(0, -1).join('') : previous + replacement;
    } else {
      const selected = selectionInput?.selected ?? selectedPassage();
      if (!selected || !openPassage(selected.block, null, {...selected, replacement})) return;
      releaseSelectionInput();
    }
    event.preventDefault();
    event.stopPropagation();
  }, true);
  // Cut copies the selected reading text, then removes it as Backspace does.
  document.addEventListener('cut', event => {
    if (event.defaultPrevented || !event.clipboardData || current?.selection ||
        (event.target !== selectionInput?.field && event.target.closest?.('input,textarea,select,[contenteditable="true"]')) ||
        document.querySelector('dialog[open], [aria-modal="true"]:not([hidden])')) return;
    const native = window.getSelection();
    const range = selectionInput?.range ?? (native?.rangeCount ? native.getRangeAt(0) : null);
    const text = selectionInput?.text ?? native?.toString();
    const selected = selectionInput?.selected ?? selectedPassage();
    if (!range || !selected) return;
    const contents = element('div');
    contents.append(range.cloneContents());
    if (!openPassage(selected.block, null, {...selected, replacement:''})) return;
    releaseSelectionInput();
    copySelection(event, text, contents.innerHTML);
    event.stopPropagation();
  }, true);
  document.addEventListener('paste', event => {
    if (event.defaultPrevented || !current?.selection || current.passage ||
        event.target.closest?.('input,textarea,select,[contenteditable="true"]')) return;
    const text = event.clipboardData?.getData('text/plain');
    if (!text) return;
    current.selection.replacement = (current.selection.replacement ?? '') + text;
    event.preventDefault();
    event.stopPropagation();
  }, true);
  document.addEventListener('keydown', event => {
    if (event.isComposing || selectionInput?.composing || event.keyCode === 229 || event.defaultPrevented || document.querySelector('dialog[open], [aria-modal="true"]:not([hidden])')) return;
    if ((current || pendingPassages.length) && (event.metaKey || event.ctrlKey) && (event.key.toLowerCase() === 's' || event.key === 'Enter')) {
      event.preventDefault();
      if (pendingPassages.length) pendingPassages.at(-1).save = true;
      else save(current);
      return;
    }
    if (current && event.key === 'Escape' && (current.form?.contains(event.target) ||
        current.host?.contains(event.target) || event.target === document.body)) {
      event.preventDefault();
      if (current.chapter) finishChapter(current);
      // Words already saved stay on screen until the rebuilt page shows
      // them: putting the old rendering back would flash the old words.
      else if (current.passage && !current.saved && !current.conflict && !current.structuring && !current.passage.composing() &&
               (current.writing ? current.value() === current.writingText : current.wrote && current.value() === current.original)) {
        finishPassage(current);
      } else if (!current.busy && !current.cancel?.disabled && !current.passage?.composing()) closeEditor(current);
      return;
    }
    if (event.target === selectionInput?.field) {
      if (event.key === 'Escape') {
        releaseSelectionInput(true);
        event.preventDefault();
        return;
      }
      if (event.key === 'Tab' || /^(?:Arrow|Home|End|Page)/.test(event.key)) {
        const block = selectionInput.selected.block;
        releaseSelectionInput();
        focusBlock(block);
        return;
      }
    } else if (event.target.closest('input, textarea, select, [contenteditable="true"]')) return;
    const shortcut = event.altKey && event.shiftKey && event.code === 'KeyE';
    if (!shortcut) return;
    const selected = selectionInput?.selected ?? selectedPassage();
    if (selected && openPassage(selected.block, null, selected)) {
      releaseSelectionInput();
      event.preventDefault();
      return;
    }
    const blocks = [...article.querySelectorAll(blockSelector)];
    const block = event.target.closest(blockSelector) || blocks.find(b => b.getBoundingClientRect().bottom > innerHeight / 3);
    if (block && openPassage(block)) { event.preventDefault(); return; }
    const buttons = Array.from(article.querySelectorAll('.mdpress-edit-trigger'));
    const target = event.target.closest('h1,h2,h3,h4,h5,h6')?.querySelector('.mdpress-edit-trigger') ||
      buttons.filter(b => b.getBoundingClientRect().top <= innerHeight / 3).pop() || buttons[0] || chapterToggle;
    if (target) { event.preventDefault(); edit(target); }
  });
  let positionFrame;
  function reposition() {
    if (positionFrame || (!selectionInput && (!current?.block || !current.form))) return;
    positionFrame = requestAnimationFrame(() => {
      positionFrame = null;
      positionSelectionInput();
      drawSelectionBackdrop();
      if (current?.block && current.form) positionInlineTools(current);
    });
  }
  window.addEventListener('scroll', reposition, {passive:true});
  window.addEventListener('resize', reposition);
  window.visualViewport?.addEventListener('resize', reposition);
  document.addEventListener('editor-preview-reset', () => recoverPassages());
  // sessionStorage follows a reload but is lost when the tab closes. Check
  // the live text too: the draft timer and autosave may not have run yet.
  function hasUnsavedEdits() {
    if (current?.revision && current.value) remember(current, !!current.writing);
    const typing = current?.selection?.replacement ||
      pendingPassages.some(({field, select}) => field?.value || select?.replacement);
    const changedTitle = titleEdit && titleEdit.field.textContent !== titleEdit.from;
    return !!(drafts.size || typing || changedTitle || readDraft(pendingKey));
  }
  window.__mdpressUnsavedEdits = hasUnsavedEdits;
  window.addEventListener('beforeunload', event => {
    if (!hasUnsavedEdits()) return;
    event.preventDefault();
    event.returnValue = true;
  });
  window.addEventListener('pagehide', () => {
    keepTitleDraft();
    recoverPassages(current?.selection);
    if (current) remember(current, !!current.writing);
  });
  install();
  sections.all.forEach(decorate);
  showUnsaved();
})();
