// Reader controls live outside the chapter so the site router can replace its contents.
(function () {
  'use strict';
  // The desktop uses disposable pages and native reading settings.
  if (document.body.hasAttribute('data-reading-preview')) return;
  if (!document.querySelector('#main-content [data-reader-chapter]')) return;
  // The chapter being read. In two facing pages the other sections of its
  // chapter, a page of the site each, stand around it.
  const current = () => document.getElementById('main-content');
  const sections = () => mdpress.sections.all;
  // Books on one host can share this script, so the page says whose it is.
  const root = siteRoot ? siteRoot.href : new URL('../', document.currentScript.src).href;
  const book = document.querySelector('meta[property="og:site_name"]').content;
  const chinese = /^zh\b/i.test(document.documentElement.lang);
  const t = (english, zh) => chinese ? zh : english;
  const narrow = matchMedia('(max-width: 900px)');
  // What the page of a node says about itself.
  function chapterOf(node) {
    const meta = (mdpress.sections.of(node) || current()).querySelector('[data-reader-chapter]').dataset;
    return {
      chapterId: meta.readerChapter, chapterTitle: meta.readerTitle, chapterNumber: Number(meta.readerNumber), version: meta.readerVersion,
      chapterUrl: new URL(meta.readerChapter.split('/').map(encodeURIComponent).join('/'), root).href
    };
  }
  const icons = {
    notes: 'M5 3h12a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5zM9 3v18m4-13h3m-3 4h3',
    ask: 'M3 4h18v13H9l-6 4zM7 9h10m-10 4h6',
    bookmark: 'M6 3h12v18l-6-4-6 4z',
    assistant: 'M11 5Q12 11 18 12 12 13 11 19 10 13 4 12 10 11 11 5zM18 3v4m-2-2h4',
    back: 'm10 5-7 7 7 7M3 12h13q5 0 5-5',
    close: 'm5 5 14 14m0-14L5 19'
  };
  function element(tag, className, text) {
    const el = document.createElement(tag);
    el.className = className;
    if (text) el.textContent = text;
    return el;
  }
  function action(id, icon, title, handler, className = 'reader-action') {
    const button = element('button', className);
    button.type = 'button';
    button.id = id;
    button.title = title;
    button.setAttribute('aria-label', title);
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    const path = document.createElementNS(svg.namespaceURI, 'path');
    svg.setAttribute('viewBox','0 0 24 24');
    svg.setAttribute('width','17');
    svg.setAttribute('height','17');
    svg.setAttribute('fill','none');
    svg.setAttribute('stroke','currentColor');
    svg.setAttribute('stroke-width','1.7');
    svg.setAttribute('stroke-linecap','round');
    svg.setAttribute('stroke-linejoin','round');
    svg.setAttribute('aria-hidden','true');
    path.setAttribute('d',icons[icon]);
    svg.append(path);
    button.append(svg, element('span','',title));
    button.addEventListener('click',handler);
    return button;
  }

  const panel = element('aside', 'reader-panel');
  panel.id = 'reader-panel';
  panel.hidden = true;
  panel.setAttribute('aria-labelledby','reader-panel-title');
  const head = element('div','reader-panel-head');
  const title = element('h2','');
  title.id = 'reader-panel-title';
  title.tabIndex = -1;
  const body = element('div','reader-panel-body');
  body.id = 'reader-panel-body';
  const scrim = element('div','reader-scrim');
  scrim.hidden = true;
  scrim.addEventListener('click',() => closePanel());
  const status = element('div','reader-status');
  status.id = 'reader-status';
  status.hidden = true;
  status.setAttribute('role','status');
  head.append(title,action('reader-close','close',t('Close','关闭'),() => closePanel()));
  panel.append(head,body);
  document.querySelector('.main-body').append(panel);
  document.body.append(scrim,status);
  const inertOutside = [document.querySelector('.page-header'), document.querySelector('.sidebar-toggle'),document.querySelector('aside.page-toc')].filter(Boolean);
  // owner is the toolbar button whose view the panel shows, if any.
  let opener, owner, timer;
  const tools = [];
  function syncTools() {
    for (const button of tools) button.setAttribute('aria-expanded', String(!panel.hidden && button.id === owner));
  }
  // A second click on a tool closes its view and keeps the focus on the tool.
  function toggle(id, show) {
    return () => {
      if (panel.hidden || owner !== id) { show(); return; }
      opener = document.getElementById(id);
      closePanel();
    };
  }
  function syncModal() {
    const modal = !panel.hidden && narrow.matches;
    scrim.hidden = !modal;
    panel.setAttribute('role',modal ? 'dialog' : 'complementary');
    if (modal) panel.setAttribute('aria-modal','true'); else panel.removeAttribute('aria-modal');
    [...sections(), ...inertOutside].forEach(el => { el.inert = modal; });
    document.dispatchEvent(new Event('reader-modal-change'));
  }
  narrow.addEventListener('change',syncModal);
  function openPanel(label, tool) {
    if (panel.hidden) opener = document.activeElement;
    else document.dispatchEvent(new Event('reader-panel-close'));
    panel.hidden = false;
    owner = tool;
    syncTools();
    title.textContent = label;
    body.replaceChildren();
    panel.scrollTop = body.scrollTop = 0;
    syncModal();
    title.focus({preventScroll:true});
    return body;
  }
  function closePanel(restore = true) {
    if (panel.hidden) return;
    panel.hidden = true;
    syncTools();
    syncModal();
    document.dispatchEvent(new Event('reader-panel-close'));
    if (restore) {
      // The reader may have gone on to another section: they stay there.
      const article = current(), left = mdpress.sections.of(opener);
      const target = opener && opener !== document.body && (!left || left === article) && opener.getClientRects().length ? opener : article;
      if (target === article) article.tabIndex = -1;
      target.focus({preventScroll:true});
    }
  }
  document.addEventListener('keydown', e => {
    if (panel.hidden || e.defaultPrevented || e.isComposing) return;
    if (e.key === 'Escape') { e.preventDefault(); closePanel(); }
    if (e.key !== 'Tab' || !narrow.matches) return;
    const controls = [...panel.querySelectorAll('button:not(:disabled),a[href],textarea,input,select,summary,[tabindex="0"]')].filter(el=>el.getClientRects().length);
    const first = controls[0], last = controls.at(-1);
    if (e.shiftKey && (document.activeElement === first || document.activeElement === title)) { e.preventDefault(); last.focus(); }
    else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus(); }
  });
  // An id that another section has too waits in data-held-id (site.js).
  const headingSelector = ':is(h1,h2,h3,h4,h5,h6):is([id],[data-held-id])';
  const idOf = el => el?.id || el?.dataset.heldId || '';
  function headingFor(el) {
    const chapter = chapterOf(el);
    let heading;
    for (const h of (mdpress.sections.of(el) || current()).querySelectorAll(headingSelector)) {
      if (h === el || h.contains(el) || (h.compareDocumentPosition(el) & Node.DOCUMENT_POSITION_FOLLOWING)) heading = h;
      else break;
    }
    const id = idOf(heading);
    const title = heading?.cloneNode(true);
    title?.querySelector('.header-anchor')?.remove();
    const label = title?.textContent.trim() || chapter.chapterTitle;
    return {id, label, chapter, url:chapter.chapterUrl + (id ? '#' + encodeURIComponent(id) : '')};
  }
  // The question tool is a file of its own. It loads when a reader first asks
  // for it, or with the page once a model is enabled for this book.
  const legacyBookId = JSON.stringify([root, book]);
  const bookId = readerProject ? JSON.stringify([root, book, readerProject]) : legacyBookId;
  const askKeys = { local: 'mdpress:reader:ollama:' + bookId + ':' + root, cloud: 'mdpress:reader:cloud:book:' + bookId + ':' + root };
  function askEnabled() {
    if (window.mdpressAsk) return window.mdpressAsk.enabled();
    try {
      return !!(localStorage.getItem(askKeys.local) ||
        (window.mdpressReaderCloud && JSON.parse(localStorage.getItem(askKeys.cloud))?.model));
    } catch (_) { return false; }
  }
  let askRequest;
  function loadAsk() {
    askRequest ||= new Promise((resolve, reject) => {
      const script = document.createElement('script');
      script.src = new URL('assets/{{READER_ASK_FILE}}', root).href;
      script.onload = resolve;
      script.onerror = () => { askRequest = null; script.remove(); reject(new Error('Could not load ' + script.src)); };
      document.head.append(script);
    });
    return askRequest;
  }
  function withAsk(use) {
    if (window.mdpressAsk) { use(window.mdpressAsk); return; }
    loadAsk().then(() => use(window.mdpressAsk), () => window.mdpressReader.notify(
      t('Could not load the reading assistant. Reload the page and try again.', '无法加载阅读助手，请刷新页面后重试。')));
  }
  function loadChosenAsk() { if (askEnabled()) loadAsk().catch(() => {}); }
  window.mdpressReader = {
    root, t, openPanel, closePanel, headingSelector, headingFor, idOf, chapterOf,
    bookId, legacyBookId, askKeys,
    get article() { return current(); },
    get sections() { return sections(); },
    get version() { return chapterOf().version; },
    get chapterId() { return chapterOf().chapterId; },
    get chapterTitle() { return chapterOf().chapterTitle; },
    get chapterNumber() { return chapterOf().chapterNumber; },
    get chapterUrl() { return chapterOf().chapterUrl; },
    // Brings a passage into view, scrolling or turning pages.
    show(el, how) { if (!mdpress.pages.show(el, true)) el.scrollIntoView(how); },
    aiEnabled: askEnabled,
    ask: (quote, el) => withAsk(ask => ask.open(quote,el)),
    // With an action, such as undo, the message waits longer, and while the
    // pointer is on it.
    notify(message, action) {
      clearTimeout(timer); status.hidden = false; status.textContent = message;
      if (action) {
        const button = element('button','',action.label);
        button.type = 'button'; button.addEventListener('click',() => { status.hidden = true; action.run(); });
        status.append(button);
      }
      const wait = () => { if (status.matches(':hover,:focus-within')) timer = setTimeout(wait,1000); else status.hidden = true; };
      timer = setTimeout(wait, action ? 8000 : 3600);
    }
  };
  const ask = action('reader-ask','ask',t('Ask this book','问这本书'),toggle('reader-ask',() => withAsk(tool => tool.open())));
  const back = action('reader-return','back',t('Return to answer','返回回答'),() => withAsk(tool => tool.returnToAnswer()));
  const notes = action('reader-notes','notes',t('My notes','我的笔记'),toggle('reader-notes',() => window.mdpressNotes.list()));
  notes.dataset.tipDetail = t('Highlights, notes and bookmarks', '划线、笔记和书签');
  const settings = action('reader-settings','assistant',t('Reading assistant settings','阅读助手设置'),toggle('reader-settings',() => withAsk(tool => tool.settings())));
  for (const event of ['pointerenter','focus']) settings.addEventListener(event,() => { loadAsk().catch(() => {}); },{once:true});
  for (const button of [ask,back,notes,settings]) button.setAttribute('aria-controls',panel.id);
  tools.push(ask,notes,settings);
  syncTools();
  ask.hidden = back.hidden = true;
  // Reader tools follow search; the author's preview tools and the "more" menu come after them.
  const header = document.querySelector('.header-right');
  const search = header.querySelector('.header-search-btn');
  if (search) search.after(back,ask,notes); else header.prepend(back,ask,notes);
  // Settings wait in the toolbar's "more" menu where the page has one.
  if (!window.__mdpressMoreTools?.(settings)) notes.after(settings);
  function refreshButtons() {
    ask.hidden = !askEnabled();
    back.hidden = !window.mdpressAsk?.canReturn();
    sections().forEach(refreshBookmark);
  }
  // Every section has a bookmark of its own. The id goes with the one being read.
  function refreshBookmark(section) {
    const saved = !!window.mdpressNotes?.isBookmarked(section);
    let bookmark = section.querySelector('.reader-bookmark');
    if (!bookmark) {
      bookmark = action('','bookmark','',() => { window.mdpressNotes.bookmark(section); refreshButtons(); },'reader-bookmark');
      const slot = section.querySelector('.reader-bookmark-slot');
      if (slot) slot.append(bookmark); else section.prepend(bookmark);
    }
    if (section === current()) bookmark.id = 'reader-bookmark'; else bookmark.removeAttribute('id');
    const label = saved ? t('Chapter bookmarked','已收藏本章') : t('Bookmark chapter','收藏本章');
    bookmark.title = label;
    bookmark.setAttribute('aria-label',label);
    bookmark.setAttribute('aria-pressed',String(saved));
    bookmark.querySelector('span').textContent = label;
  }
  document.addEventListener('reader-page-change',e => {
    // Reading on into the next section leaves the panel as it is.
    if (!e.detail?.beside) closePanel(false);
    refreshButtons();
  });
  for (const event of ['mdpress-section','mdpress-chapter']) document.addEventListener(event,refreshButtons);
  // Both reader modules register their listeners before the initial render.
  document.addEventListener('DOMContentLoaded', () => { queueMicrotask(refreshButtons); loadChosenAsk(); });
  // Another tab of this book enabled a model.
  window.addEventListener('storage', event => {
    if (!window.mdpressAsk && Object.values(askKeys).includes(event.key)) { refreshButtons(); loadChosenAsk(); }
  });
  for (const event of ['reader-ai-change','reader-answer-change','reader-notes-change']) document.addEventListener(event,refreshButtons);
})();
