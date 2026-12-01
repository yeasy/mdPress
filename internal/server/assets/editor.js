// Loaded only by the local preview server in edit mode.
(function () {
  'use strict';
  const article = document.querySelector('#main-content');
  if (!article) return;
  const chinese = /^zh\b/i.test(document.documentElement.lang);
  const t = (en, zh) => chinese ? zh : en;
  const chapterLabel = t('Edit chapter', '编辑整章');
  const sectionLabel = t('Edit section', '编辑本节');
  const drafts = new Map();
  const page = () => article.querySelector('[data-reader-chapter]')?.dataset.readerChapter;
  let current = null;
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
  function draftKey(s) { return 'mdpress:edit:' + JSON.stringify([s.project, s.page, s.file, s.section]); }
  function readDraft(key) {
    if (drafts.has(key)) return drafts.get(key);
    try {
      const value = JSON.parse(sessionStorage.getItem(key));
      return typeof value?.text === 'string' && typeof value?.revision === 'string' ? value : null;
    } catch (_) { return null; }
  }
  function remember(s) {
    if (!s.file || !s.revision) return;
    const key = draftKey(s);
    const value = s.input.value !== s.original ? {text: s.input.value, revision: s.revision} : null;
    if (value) drafts.set(key, value);
    else drafts.delete(key);
    try {
      if (value) sessionStorage.setItem(key, JSON.stringify(value));
      else sessionStorage.removeItem(key);
    } catch (_) { /* The in-memory copy survives section and chapter navigation. */ }
  }

  function closeEditor(s, restoreFocus = true) {
    if (s !== current) return;
    clearTimeout(s.timer);
    clearTimeout(s.waitTimer);
    remember(s);
    current = null;
    s.form.remove();
    s.trigger.setAttribute('aria-expanded', 'false');
    s.trigger.removeAttribute('aria-controls');
    if (restoreFocus && s.trigger.isConnected) {
      s.trigger.focus({preventScroll: true});
      window.scrollTo({top: s.scroll, behavior: 'instant'});
    }
    if (deferredReload && restoreFocus) {
      deferredReload = false;
      focusAfterReload = {page:s.page, section:s.section, index:s.index, top:s.top};
      window.__mdpressLiveReload?.();
    }
  }
  function status(s, message, error = false) {
    s.status.textContent = message;
    s.status.classList.toggle('is-error', error);
  }
  function syncControls(s) {
    s.input.readOnly = s.busy || !s.revision || (s.waiting && !s.slowBuild);
    s.save.disabled = s.input.readOnly || s.conflict || s.input.value === s.original;
    s.cancel.disabled = s.busy;
  }
  function showConflict(s, data) {
    s.conflict = true;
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
    url.searchParams.set('section', s.section);
    const headers = {'X-Mdpress-Editor': '1'};
    if (options.body) headers['Content-Type'] = 'application/json';
    const response = await fetch(url, {...options, headers, cache:'no-store', credentials:'same-origin'});
    const data = await response.json().catch(() => ({}));
    // A textarea always presents LF, including when the source uses CRLF.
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
      status(s, message + (event.message || ''), true);
      syncControls(s);
      return;
    }
    deferredReload = true;
    if (s.waiting) closeEditor(s);
    else if (!s.conflict) status(s, t('The preview changed. You can keep editing this draft.', '预览已更新，可以继续编辑当前草稿。'));
  }
  async function save(s) {
    if (s !== current || s.save.disabled) return;
    s.busy = true;
    s.eventDuringSave = null;
    syncControls(s);
    status(s, t('Saving source…', '正在保存源文件…'));
    try {
      const {data, code} = await source(s, {method:'PUT', body:JSON.stringify({text:s.input.value, revision:s.revision})});
      if (s !== current) return;
      s.busy = false;
      if (code === 409) { showConflict(s, data); return; }
      if (!data.revision || typeof data.changed !== 'boolean') throw Error(t('Unexpected save response.', '保存响应异常。'));
      s.revision = data.revision;
      s.original = s.input.value;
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
    } catch (error) { if (s === current) status(s, error.message, true); }
    finally { s.busy = false; if (s === current) syncControls(s); }
  }

  async function edit(trigger) {
    if (current?.trigger === trigger) { current.input.focus(); return; }
    if (current?.busy) return;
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
    actions.append(s.save, s.wholeChapter, s.cancel);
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

  function install() {
    const meta = article.querySelector('[data-reader-chapter]');
    if (!meta?.hasAttribute('data-mdpress-editable') || article.querySelector('.mdpress-edit-trigger')) return;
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
    install();
    if (deferredReload) {
      deferredReload = false;
      queueMicrotask(() => window.__mdpressLiveReload?.());
    }
    if (focusAfterReload?.page === page() && document.activeElement === document.body) {
      const buttons = [...article.querySelectorAll('.mdpress-edit-trigger')];
      const target = buttons.find(b => b.dataset.section === focusAfterReload.section) || buttons[focusAfterReload.index];
      const previousTop = focusAfterReload.top;
      // The site router restores its saved scroll position after this event.
      if (target) requestAnimationFrame(() => {
        if (!target.isConnected || document.activeElement !== document.body) return;
        target.focus({preventScroll:true});
        window.scrollBy({top:target.getBoundingClientRect().top - previousTop, behavior:'instant'});
      });
    }
    focusAfterReload = null;
  });
  document.addEventListener('keydown', event => {
    if (event.isComposing || event.defaultPrevented || document.querySelector('dialog[open], [aria-modal="true"]:not([hidden]), #search-overlay.open')) return;
    if (current && (event.metaKey || event.ctrlKey) && (event.key.toLowerCase() === 's' || event.key === 'Enter')) {
      event.preventDefault(); save(current); return;
    }
    if (current && event.key === 'Escape' && (current.form.contains(event.target) || event.target === document.body)) {
      event.preventDefault();
      if (!current.busy) closeEditor(current);
      return;
    }
    if (!event.altKey || !event.shiftKey || event.code !== 'KeyE' || event.target.closest('input,textarea,select,[contenteditable="true"]')) return;
    const buttons = Array.from(article.querySelectorAll('.mdpress-edit-trigger'));
    const target = event.target.closest('h1,h2,h3,h4,h5,h6')?.querySelector('.mdpress-edit-trigger') ||
      buttons.filter(b => b.getBoundingClientRect().top <= innerHeight / 3).pop() || buttons[0];
    if (target) { event.preventDefault(); edit(target); }
  });
  window.addEventListener('pagehide', () => { if (current) remember(current); });
  install();
})();
