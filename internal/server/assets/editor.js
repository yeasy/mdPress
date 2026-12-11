// Loaded only by the local preview server in edit mode.
(function () {
  'use strict';
  const article = document.querySelector('#main-content');
  if (!article) return;
  const chinese = /^zh\b/i.test(document.documentElement.lang);
  const t = (en, zh) => chinese ? zh : en;
  const chapterLabel = t('Edit chapter', '编辑整章');
  const sectionLabel = t('Edit section', '编辑本节');
  const passageLabel = t('Edit this passage', '编辑此处正文');
  const blockSelector = '[data-mdpress-inline]';
  const nonEditable = 'a, button, input, select, textarea, summary, nav, aside, [contenteditable], [role="button"], .reader-backlinks, .page-properties, .build-meta, mark.reader-mark';
  const graphemes = new Intl.Segmenter();
  const drafts = new Map();
  const editablePage = () => article.querySelector('[data-reader-chapter][data-mdpress-editable]');
  const page = () => article.querySelector('[data-reader-chapter]')?.dataset.readerChapter;
  let current = null;
  let settled = null;
  let focusAfterReload = null;
  let deferredReload = false;
  window.__mdpressEditorActive = () => !!current;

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
  function remember(s) {
    if (!s.file || !s.revision) return;
    const text = s.value();
    const value = text !== s.original ? {text, revision: s.revision} : null;
    storeDraft(draftKey(s), value);
    // The range may be gone after a rebuild. Make its draft accessible from
    // the chapter editor without applying it to an unverified range.
    if (s.block && (s.conflict || deferredReload) && value) storeDraft(recoveryKey(s), value);
  }

  function focusBlock(block) {
    block.setAttribute('tabindex', '-1');
    block.focus({preventScroll:true});
    block.removeAttribute('tabindex');
  }

  function restoreBlock(s) {
    s.passage?.destroy();
    if (!s.host) return;
    if (s.rendered) s.block.replaceChildren(...s.rendered);
    else {
      s.block.hidden = false;
      s.host.remove();
    }
  }

  function closeEditor(s, restoreFocus = true, keepPassage = false) {
    if (s !== current) return;
    clearTimeout(s.timer);
    clearTimeout(s.waitTimer);
    remember(s);
    current = null;
    s.form?.remove();
    if (s.block) {
      const top = (s.host || s.block).getBoundingClientRect().top;
      s.top += top - s.startTop;
      if (keepPassage) settled = s;
      else restoreBlock(s);
      if (restoreFocus && !keepPassage && s.block.isConnected) focusBlock(s.block);
    } else {
      s.trigger.setAttribute('aria-expanded', 'false');
      s.trigger.removeAttribute('aria-controls');
      if (restoreFocus && s.trigger.isConnected) {
        s.trigger.focus({preventScroll: true});
        window.scrollTo({top: s.scroll, behavior: 'instant'});
      }
    }
    if (deferredReload && restoreFocus) {
      deferredReload = false;
      focusAfterReload = {page:s.page, section:s.section, block:!!s.block, index:s.index, top:s.top};
      window.__mdpressLiveReload?.();
    }
  }
  function status(s, message, error = false) {
    if (!s.status) return;
    s.status.textContent = message;
    s.status.classList.toggle('is-error', error);
    if (s.block) positionInlineTools(s);
  }
  function syncControls(s) {
    const locked = s.busy || !s.revision || (s.waiting && !s.slowBuild) || s.saved;
    if (s.block) s.host.inert = !!(s.busy || s.saved);
    else s.input.readOnly = locked;
    s.save.disabled = locked || s.conflict || s.value() === s.original;
    s.cancel.disabled = s.busy || !!(s.block && s.waiting && !s.slowBuild);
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
      throw Error(data.error || t('The source request failed', '源文件请求失败') + ' (' + response.status + ')');
    }
    return {data, code:response.status};
  }

  function rebuilt(s, event) {
    if (event.type === 'error') {
      clearTimeout(s.waitTimer);
      const message = s.waiting ? t('Source saved. Preview build failed. ', '源文件已保存，预览构建失败。') : t('Preview build failed. ', '预览构建失败。');
      s.waiting = false;
      if (s.saved && s.wholeChapter) s.wholeChapter.hidden = false;
      status(s, message + (event.message || ''), true);
      syncControls(s);
      return;
    }
    deferredReload = true;
    if (s.waiting || s.saved) closeEditor(s, true, !!s.saved);
    else if (!s.conflict) status(s, t('The preview changed. You can keep editing this draft.', '预览已更新，可以继续编辑当前草稿。'));
  }
  async function save(s) {
    if (s !== current || s.passage?.composing()) return;
    if (s.block && !s.saved && !s.busy && !s.conflict && s.revision && s.value() === s.original) {
      closeEditor(s);
      return;
    }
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
      if (s.passage) {
        s.saved = true;
        s.passage.settle();
      }
      s.waiting = true;
      s.slowBuild = false;
      s.waitTimer = setTimeout(() => {
        if (s !== current || !s.waiting) return;
        s.slowBuild = true;
        status(s, s.block
          ? t('Source saved. Waiting for the preview…', '源文件已保存，等待预览更新…')
          : t('Source saved. The preview is still pending. You can edit again or close.', '源文件已保存，尚未收到预览更新。可继续编辑或关闭。'));
        syncControls(s);
      }, 10000);
      status(s, t('Source saved. Waiting for the preview to rebuild…', '源文件已保存，正在等待预览重建…'));
      if (s.eventDuringSave) rebuilt(s, s.eventDuringSave);
    } catch (error) {
      if (s === current) {
        status(s, error.message, true);
        if (s.passage) { s.host.inert = false; s.passage.focus(); }
      }
    }
    finally { s.busy = false; if (s === current) syncControls(s); }
  }

  async function edit(trigger) {
    if (current?.trigger === trigger) { current.input.focus(); return; }
    if (current?.busy || current?.saved && current.waiting || settled) return;
    if (current) closeEditor(current, false);
    const s = {trigger, page:page(), section:trigger.dataset.section, scroll:window.scrollY, top:trigger.getBoundingClientRect().top,
      index:Array.from(article.querySelectorAll('.mdpress-edit-trigger')).indexOf(trigger), original:'', revision:''};
    current = s;
    const form = s.form = element('section','mdpress-editor');
    form.id = 'mdpress-inline-editor';
    form.setAttribute('aria-label', s.section ? sectionLabel : chapterLabel);
    const head = element('header','mdpress-editor-head');
    const title = element('strong','', trigger.dataset.heading || (s.section ? sectionLabel : chapterLabel));
    const file = element('span','mdpress-editor-file');
    head.append(title, file);
    const input = s.input = element('textarea','mdpress-editor-source');
    s.value = () => input.value;
    input.setAttribute('aria-label', t('Markdown source', 'Markdown 源码'));
    input.spellcheck = false;
    const compare = s.compare = element('div','mdpress-editor-conflict');
    compare.hidden = true;
    const disk = s.disk = element('textarea','mdpress-editor-disk');
    disk.readOnly = true;
    s.diskLabel = element('label','', t('Current source on disk', '磁盘上的当前原文'));
    s.diskLabel.append(disk);
    const review = s.review = button(t('I have reviewed the current source', '已核对当前原文'), '', () => {
      if (!s.latest) return;
      s.original = s.latest.text;
      s.revision = s.latest.revision;
      s.conflict = false;
      compare.hidden = true;
      remember(s);
      syncControls(s);
      status(s, t('Review your draft, then save.', '请确认草稿内容，然后保存。'));
      input.focus();
    });
    const copy = button(t('Copy draft', '复制草稿'), '', async () => {
      try { await navigator.clipboard.writeText(input.value); status(s,t('Draft copied.', '草稿已复制。')); }
      catch (_) { input.focus(); input.select(); status(s,t('Draft selected. Use your browser’s Copy command.', '已选中草稿，请使用浏览器的复制命令。')); }
    });
    compare.append(s.diskLabel, review, copy);
    const state = s.status = element('div','mdpress-editor-status');
    state.setAttribute('role', 'status');
    const actions = element('div','mdpress-editor-actions');
    s.save = button(t('Save source', '保存源文件'), 'mdpress-editor-save', () => save(s));
    s.save.setAttribute('aria-keyshortcuts','Control+s Meta+s Control+Enter Meta+Enter');
    s.cancel = button(t('Close', '关闭'), '', () => closeEditor(s));
    s.wholeChapter = button(chapterLabel, '', () => article.querySelector('.mdpress-edit-chapter')?.click());
    s.wholeChapter.hidden = true;
    const recovery = button(t('Copy passage draft', '复制正文草稿'), '', () => {
      const draft = readDraft(recoveryKey(s));
      if (draft) copyPassageDraft(s, draft.text);
    });
    recovery.hidden = true;
    actions.append(s.save, s.wholeChapter, s.cancel, recovery);
    form.append(head, input, compare, state, actions);
    (trigger.closest('h1,h2,h3,h4,h5,h6') || trigger).after(form);
    trigger.setAttribute('aria-expanded','true');
    trigger.setAttribute('aria-controls',form.id);
    syncControls(s);
    status(s, t('Loading source…', '正在载入源文件…'));
    input.focus();
    input.addEventListener('input', () => {
      s.waiting = false;
      clearTimeout(s.timer);
      s.timer = setTimeout(() => remember(s), 300);
      syncControls(s);
    });
    try {
      const {data} = await source(s);
      if (s !== current) return;
      if (!data.file || !data.revision || typeof data.text !== 'string') throw Error(t('Unexpected source response.', '源文件响应异常。'));
      s.file = data.file;
      file.textContent = data.file;
      s.project = data.project;
      recovery.hidden = !!s.section || !readDraft(recoveryKey(s));
      s.original = data.text;
      s.revision = data.revision;
      const draft = readDraft(draftKey(s));
      input.value = draft ? draft.text : data.text;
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
      (s.section ? s.wholeChapter : s.cancel).focus({preventScroll:true});
    }
  }

  function precedingText(block, node, offset) {
    const prefix = document.createRange();
    prefix.selectNodeContents(block);
    prefix.setEnd(node, offset);
    return prefix.toString().replace(/\s/g, '').length;
  }

  function hitText(block, x, y) {
    // Firefox exposes a caret position instead of WebKit's range API.
    const caret = document.caretPositionFromPoint?.(x, y) || document.caretRangeFromPoint?.(x, y);
    const node = caret?.offsetNode ?? caret?.startContainer;
    const offset = caret?.offset ?? caret?.startOffset;
    if (node?.nodeType !== Node.TEXT_NODE || !block.contains(node) || node.parentElement.closest(nonEditable)) return null;
    const range = document.createRange();
    const segments = graphemes.segment(node.data);
    for (const at of [offset - 1, offset]) {
      const glyph = segments.containing(at);
      if (!glyph?.segment.trim()) continue;
      const end = glyph.index + glyph.segment.length;
      range.setStart(node, glyph.index);
      range.setEnd(node, end);
      // A click in the page margin must not edit the closest paragraph.
      if ([...range.getClientRects()].some(rect => x >= rect.left && x <= rect.right && y >= rect.top && y <= rect.bottom)) {
        return {text:glyph.segment, near:precedingText(block, node, glyph.index), after:offset >= end};
      }
    }
    return null;
  }

  function selectedPassage() {
    const selection = window.getSelection();
    if (!selection?.rangeCount || selection.isCollapsed) return null;
    const range = selection.getRangeAt(0);
    const container = range.commonAncestorContainer;
    const target = container.nodeType === Node.ELEMENT_NODE ? container : container.parentElement;
    if (target.closest(nonEditable)) return null;
    const block = target.closest(blockSelector);
    const text = range.toString();
    if (!block || !article.contains(block) || !text.trim()) return null;
    return {block, text, near:precedingText(block, range.startContainer, range.startOffset)};
  }

  function positionInlineTools(s) {
    const bounds = (s.host || s.block).getBoundingClientRect();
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
    s.save = button(t('Save', '保存'), 'mdpress-inline-save', () => save(s));
    s.save.setAttribute('aria-keyshortcuts', 'Control+s Meta+s Control+Enter Meta+Enter');
    s.cancel = button(t('Close', '关闭'), '', () => { if (!s.passage?.composing()) closeEditor(s); });
    s.copy = button(t('Copy draft', '复制草稿'), '', () => copyPassageDraft(s, s.value()));
    s.copy.hidden = true;
    s.wholeChapter = button(chapterLabel, '', () => {
      // When editing the title, its button is temporarily in the saved HTML.
      closeEditor(s, false);
      article.querySelector('.mdpress-edit-chapter')?.click();
    });
    s.wholeChapter.hidden = true;
    s.status = element('span', 'mdpress-inline-status');
    s.status.setAttribute('role', 'status');
    s.form.append(s.save, s.cancel, s.copy, s.wholeChapter, s.status);
    document.body.append(s.form);
  }

  async function mountPassage(s, hit) {
    try {
      const {data} = await source(s);
      if (s !== current || !s.block.isConnected) return;
      const select = s.selection;
      if (!select && window.getSelection()?.isCollapsed === false) { closeEditor(s, false); return; }
      if (!data.file || !data.revision || typeof data.text !== 'string') throw Error(t('Unexpected source response.', '源文件响应异常。'));
      s.file = data.file;
      s.project = data.project;
      s.original = data.text;
      s.revision = data.revision;
      const draft = readDraft(draftKey(s));
      const value = draft?.text ?? s.original;
      const host = s.host = element('span', 'mdpress-inline-edit');
      if (s.block.matches('table')) {
        // Keep table semantics intact and use the space it already occupies.
        const bounds = s.block.getBoundingClientRect();
        host.style.minHeight = `${bounds.height}px`;
        s.block.before(host);
        s.block.hidden = true;
      } else {
        s.rendered = [...s.block.childNodes];
        s.block.replaceChildren(host);
      }
      s.startTop = host.getBoundingClientRect().top;
      s.passage = window.__mdpressCreatePassageEditor(host, value, {
        caret:0, hit, select, label:passageLabel, compactSoftBreaks:s.block.matches('p, span'),
        onChange() {
          if (!s.passage) return;
          clearTimeout(s.timer);
          s.timer = setTimeout(() => remember(s), 300);
          syncControls(s);
          positionInlineTools(s);
        },
        onKeyDown(event) {
          if (event.isComposing || event.keyCode === 229) return false;
          if (event.key === 'Tab' && !event.shiftKey) {
            (s.save.disabled ? s.cancel : s.save).focus({preventScroll:true});
            return true;
          }
          return false;
        },
      });
      s.value = s.passage.value;
      inlineTools(s);
      syncControls(s);
      positionInlineTools(s);
      s.passage.focus();
      if (draft && draft.text !== s.original) status(s, t('Draft restored.', '已恢复草稿。'));
      remember(s);
    } catch (error) {
      if (s !== current || !s.block.isConnected) return;
      if (s.host) restoreBlock(s);
      s.host = null;
      s.revision = '';
      if (!s.form) inlineTools(s);
      s.save.hidden = s.copy.hidden = true;
      s.wholeChapter.hidden = false;
      status(s, error.message, true);
      s.wholeChapter.focus({preventScroll:true});
    } finally {
      s.selection = null;
    }
  }

  function openPassage(block, hit = null, select = null) {
    if (!editablePage() || !window.__mdpressCreatePassageEditor || settled || current?.block === block) return false;
    if (current?.busy || current?.saved && current.waiting || current?.passage?.composing() ||
        typeof current?.selection?.replacement === 'string') return false;
    if (current?.block && current.revision && !current.saved && current.value() !== current.original) {
      status(current, t('Save or close this edit first.', '请先保存或关闭当前编辑。'));
      return false;
    }
    if (current) closeEditor(current, false);
    const top = block.getBoundingClientRect().top;
    const s = current = {block, page:page(), marker:block.dataset.mdpressInline, top, startTop:top, selection:select,
      index:[...article.querySelectorAll(blockSelector)].indexOf(block)};
    mountPassage(s, hit);
    return true;
  }

  article.addEventListener('click', event => {
    if (event.defaultPrevented || event.button !== 0 || event.detail !== 1 || event.metaKey || event.ctrlKey ||
        event.shiftKey || event.altKey || window.getSelection()?.isCollapsed === false || event.target.closest(nonEditable)) return;
    const block = event.target.closest(blockSelector);
    const hit = block && hitText(block, event.clientX, event.clientY);
    if (hit) openPassage(block, hit);
  });

  function install() {
    const meta = editablePage();
    if (!meta || article.querySelector('.mdpress-edit-trigger')) return;
    const headings = [...article.querySelectorAll('h2[id],h3[id],h4[id],h5[id],h6[id]')]
      .filter(h => !h.closest('nav, aside, .reader-backlinks'));
    const first = article.querySelector('h1') || meta;
    for (const h of [first, ...headings]) {
      const chapter = h === first;
      const section = chapter ? '' : h.id;
      const label = chapter ? chapterLabel : sectionLabel;
      const trigger = button('', 'mdpress-edit-trigger', () => edit(trigger));
      trigger.dataset.section = section;
      trigger.dataset.label = label;
      trigger.dataset.heading = chapter ? meta.dataset.readerTitle : h.textContent.replace(/^#/, '').trim();
      trigger.setAttribute('aria-label', label + ' · ' + trigger.dataset.heading);
      trigger.setAttribute('aria-expanded','false');
      trigger.title = label + ' (Alt+Shift+E)';
      if (chapter) trigger.classList.add('mdpress-edit-chapter');
      trigger.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m15 5 4 4M4 20l4.5-1 12-12a2.8 2.8 0 0 0-4-4l-12 12L4 20Z"/></svg>';
      if (first === meta && chapter) meta.after(trigger);
      else h.append(trigger);
    }
  }
  document.addEventListener('editor-preview-reload', event => {
    if (!current) return;
    const detail = event.detail || {};
    if (detail.type !== 'reload' && detail.type !== 'error') return;
    if (detail.type === 'reload') deferredReload = true;
    if (current.busy) current.eventDuringSave = detail;
    else rebuilt(current, detail);
  });
  document.addEventListener('reader-page-change', () => {
    if (current) closeEditor(current, false);
    if (settled) {
      // The router has replaced the chapter, so only release editor resources.
      settled.passage.destroy();
      settled = null;
    }
    install();
    if (deferredReload) {
      deferredReload = false;
      queueMicrotask(() => window.__mdpressLiveReload?.());
    }
    if (focusAfterReload?.page === page() && document.activeElement === document.body) {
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
  });
  // Preserve keystrokes sent while the selected passage is opening. Once
  // mounted, CodeMirror handles input and composition normally.
  document.addEventListener('keydown', event => {
    if (event.isComposing || event.keyCode === 229 || event.defaultPrevented || event.metaKey || event.ctrlKey || event.altKey ||
        event.target.closest('input,textarea,select,[contenteditable="true"]') ||
        document.querySelector('dialog[open], [aria-modal="true"]:not([hidden]), #search-overlay.open')) return;
    const erase = event.key === 'Backspace' || event.key === 'Delete';
    const replacement = erase ? '' : event.key === 'Enter' ? '\n' : [...event.key].length === 1 ? event.key : null;
    if (replacement === null) return;
    const pending = current?.selection;
    if (pending) {
      const previous = pending.replacement ?? '';
      pending.replacement = erase ? [...previous].slice(0, -1).join('') : previous + replacement;
    } else {
      const selected = selectedPassage();
      if (!selected || !openPassage(selected.block, null, {text:selected.text, near:selected.near, replacement})) return;
    }
    event.preventDefault();
    event.stopPropagation();
  }, true);
  document.addEventListener('keydown', event => {
    if (event.isComposing || event.keyCode === 229 || event.defaultPrevented || document.querySelector('dialog[open], [aria-modal="true"]:not([hidden]), #search-overlay.open')) return;
    if (current && (event.metaKey || event.ctrlKey) && (event.key.toLowerCase() === 's' || event.key === 'Enter')) {
      event.preventDefault(); save(current); return;
    }
    if (current && event.key === 'Escape' && (current.form?.contains(event.target) ||
        current.host?.contains(event.target) || event.target === document.body)) {
      event.preventDefault();
      if (!current.busy && !current.cancel?.disabled && !current.passage?.composing()) closeEditor(current);
      return;
    }
    if (event.target.closest('input, textarea, select, [contenteditable="true"]')) return;
    const shortcut = event.altKey && event.shiftKey && event.code === 'KeyE';
    if (!shortcut) return;
    const selected = selectedPassage();
    if (selected && openPassage(selected.block, null, {text:selected.text, near:selected.near})) { event.preventDefault(); return; }
    const blocks = [...article.querySelectorAll(blockSelector)];
    const block = event.target.closest(blockSelector) || blocks.find(b => b.getBoundingClientRect().bottom > innerHeight / 3);
    if (block && openPassage(block)) { event.preventDefault(); return; }
    const buttons = Array.from(article.querySelectorAll('.mdpress-edit-trigger'));
    const target = event.target.closest('h1,h2,h3,h4,h5,h6')?.querySelector('.mdpress-edit-trigger') ||
      buttons.filter(b => b.getBoundingClientRect().top <= innerHeight / 3).pop() || buttons[0];
    if (target) { event.preventDefault(); edit(target); }
  });
  let positionFrame;
  function reposition() {
    if (positionFrame || !current?.block || !current.form) return;
    positionFrame = requestAnimationFrame(() => {
      positionFrame = null;
      if (current?.block && current.form) positionInlineTools(current);
    });
  }
  window.addEventListener('scroll', reposition, {passive:true});
  window.addEventListener('resize', reposition);
  window.visualViewport?.addEventListener('resize', reposition);
  window.addEventListener('pagehide', () => { if (current) remember(current); });
  install();
})();
