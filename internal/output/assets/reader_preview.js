// Use one card for prose, glossary entries and verified answer citations.
(function () {
  'use strict';
  const reader = window.mdpressReader;
  if (!reader) return;
  const {t} = reader;
  const files = new Set([...document.querySelectorAll('.sidebar-nav a.nav-chapter')].map(a=>new URL(a.href).pathname));
  files.add(new URL('index.html',reader.root).pathname);
  document.addEventListener('reader-contents-ready',() => {
    for (const a of document.querySelectorAll('.sidebar-nav a.nav-chapter')) files.add(new URL(a.href).pathname);
  });
  const card = document.createElement('section');
  card.className = 'reader-preview-popover';
  card.id = 'reader-preview';
  card.hidden = true;
  card.setAttribute('aria-label',t('Link preview','链接预览'));
  document.body.append(card);
  let anchor, trigger, hoverTimer, hideTimer, generation = 0, pinned = false;
  const pathOf = section => new URL(reader.chapterOf(section).chapterUrl).pathname;
  // The section a link stands in, unless it is the one being read: the page's
  // address is not that of such a section.
  const besideOf = a => { const section = mdpress.sections.of(a); return section === reader.article ? null : section; };
  function target(a) {
    if (!(a instanceof HTMLAnchorElement) || !a.matches('#mdpress-leaves > .content a[href],a.reader-ask-citation') || a.closest('.page-nav,.page-meta,.build-meta') ||
        a.matches('[download],.header-anchor,[role="doc-backlink"],[role="doc-noteref"]')) return null;
    const section = besideOf(a), raw = a.getAttribute('href');
    let u;
    try { u = new URL(section && raw.startsWith('#') ? reader.chapterOf(section).chapterUrl + raw : a.href,location.href); } catch { return null; }
    if (u.origin !== location.origin || u.protocol !== location.protocol || !files.has(sitePath(u.pathname)) && u.pathname !== location.pathname) return null;
    if (u.pathname === (section ? pathOf(section) : location.pathname) && !u.hash) return null;
    return u;
  }
  function part(tag, cls, text) {
    const el = document.createElement(tag);
    el.className = 'reader-preview-' + cls;
    el.textContent = text;
    return el;
  }
  function close(restore = false) {
    clearTimeout(hoverTimer); clearTimeout(hideTimer); generation++;
    card.hidden = true;
    if (trigger) trigger.setAttribute('aria-expanded','false');
    if (restore) (trigger || anchor)?.focus({preventScroll:true});
    anchor = trigger = null; pinned = false;
  }
  function position() {
    if (card.hidden || !anchor) return;
    const r = anchor.getBoundingClientRect();
    card.style.left = Math.max(12,Math.min(innerWidth-card.offsetWidth-12,r.left))+'px';
    const top = r.bottom+8+card.offsetHeight <= innerHeight ? r.bottom+8 : r.top-8-card.offsetHeight;
    card.style.top = Math.max(12,Math.min(innerHeight-card.offsetHeight-12,top))+'px';
  }
  async function open(a, button) {
    const u = target(a);
    if (!u || window.__mdpressEditingPassage?.(a)) return;
    close(); const token = generation;
    anchor = a; trigger = button || a.nextElementSibling?.closest('.reader-preview-toggle');
    pinned = !!button;
    trigger?.setAttribute('aria-expanded','true');
    const title = part('h3','title','');
    const label = document.createTextNode(a.textContent.trim());
    const jump = part('a','open',''); jump.href = u.href;
    jump.setAttribute('aria-description',t('Jump to this passage','跳转到本节'));
    const arrow = part('span','arrow','→');
    arrow.setAttribute('aria-hidden','true');
    jump.append(label,arrow);
    title.append(jump);
    const header = part('div','head','');
    const dismiss = part('button','close','×');
    dismiss.type = 'button'; dismiss.setAttribute('aria-label',t('Close preview','关闭预览'));
    dismiss.onclick = ()=>close(true);
    header.append(title,dismiss);
    const summary = part('p','summary',t('Loading passage…','正在读取原文…'));
    jump.addEventListener('click',e=>{
      if (e.metaKey || e.ctrlKey || e.altKey || e.shiftKey) return;
      e.preventDefault(); close();
      // A link to a passage of its own page needs that page's address.
      mdpress.sections.enter(a);
      if (!window.__mdpressFollowEditableLink?.(a)) a.click();
    });
    card.replaceChildren(header,summary); card.hidden = false; position();
    if (button) jump.focus({preventScroll:true});
    try {
      let content = u.pathname === location.pathname ? reader.article : reader.sections.find(section => pathOf(section) === sitePath(u.pathname));
      if (!content) {
        if (location.protocol === 'file:') throw Error();
        const page = await window.__mdpressPreviewPage(u);
        if (generation !== token) return;
        const fragment = document.createElement('template'); fragment.innerHTML = page.contentHTML;
        content = fragment.content;
      }
      const id = decodeURIComponent(u.hash.slice(1));
      const item = id ? content.querySelector('#'+CSS.escape(id)+',[data-held-id="'+CSS.escape(id)+'"]') : content.querySelector('h1,h2');
      if (id && !item) throw Error();
      const heading = item?.matches('h1,h2,h3,h4,h5,h6') ? item : null;
      if (heading) {
        const copy = heading.cloneNode(true);
        copy.querySelector('.header-anchor')?.remove();
        label.data = copy.textContent.trim();
      }
      if (item?.matches('p.caption')) {
        // A figure or table reference shows the figure itself.
        label.data = item.textContent.trim();
        const shows = el => el?.matches('figure,table,.mermaid,.table-wrapper') || el?.querySelector('img,svg,table') ? el : null;
        const figure = shows(item.previousElementSibling) || shows(item.nextElementSibling);
        if (figure) {
          const copy = figure.cloneNode(true);
          for (const el of [copy, ...copy.querySelectorAll('[data-mdpress-inline],[id],[contenteditable],[tabindex]')]) {
            for (const name of ['data-mdpress-inline','contenteditable','tabindex']) el.removeAttribute(name);
            // An SVG's own ids are what its markers and gradients point at.
            if (!el.closest?.('svg')) el.removeAttribute('id');
          }
          for (const el of copy.querySelectorAll('img[loading]')) el.removeAttribute('loading');
          const frame = part('div','figure','');
          frame.append(copy);
          summary.replaceWith(frame);
          for (const image of frame.querySelectorAll('img')) image.addEventListener('load',position,{once:true});
        } else summary.textContent = label.data;
        position();
        return;
      }
      const blocks = [];
      for (const el of content.querySelectorAll('h1,h2,h3,h4,h5,h6,p,pre,blockquote,li')) {
        if (el.closest('aside,nav,.build-meta,.page-meta')) continue;
        if (item && !(item.compareDocumentPosition(el) & Node.DOCUMENT_POSITION_FOLLOWING)) continue;
        if (heading && /^H[1-6]$/.test(el.tagName)) break;
        if (!/^H[1-6]$/.test(el.tagName)) blocks.push(el);
        if (blocks.length === 5) break;
      }
      const quote = a.matches('.reader-ask-citation') && a.previousElementSibling?.matches('blockquote') ? a.previousElementSibling.textContent : '';
      const desc = quote || (a.matches('.glossary-term') && a.title) || (!heading && item?.textContent) || blocks[0]?.textContent || label.data;
      summary.textContent = desc.trim().slice(0,320);
      const example = blocks.find(el=>el.matches('pre,blockquote') && el!==blocks[0]);
      if (example && !quote) {
        const lines = example.textContent.trim().split('\n');
        const alert = /^>\s*\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]\s*$/i.exec(lines[0]);
        if (alert && /^>/.test(lines[1] || '')) {
          const sample = part('div','example','');
          sample.classList.add('reader-preview-alert');
          const labels = {NOTE:t('Note','备注'),TIP:t('Tip','提示'),IMPORTANT:t('Important','重要'),WARNING:t('Warning','警告'),CAUTION:t('Caution','注意')};
          sample.append(part('strong','alert-label',labels[alert[1].toUpperCase()]),document.createTextNode(lines[1].replace(/^>\s*/, '').slice(0,250)));
          summary.after(sample);
        } else {
          summary.after(part('pre','example',lines.slice(0,4).join('\n').slice(0,250)));
        }
      }
    } catch {
      if (generation !== token) return;
      summary.textContent = a.matches('.glossary-term') && a.title || t('Follow the title link to read the passage in context.','点击标题可跳转到本节。');
    }
    position();
  }
  function decorate(root) {
    const own = root === reader.article && new URL(reader.chapterUrl);
    for (const a of root.querySelectorAll('a[href]')) {
      // The landing page repeats chapter one, sometimes from a deeper directory.
      // Resolve its authored chapter links from the chapter's canonical location.
      if (own && own.pathname !== location.pathname && !a.closest('aside,nav,.page-meta,.build-meta')) {
        const raw = a.getAttribute('href');
        if (raw && !/^[#/?]|^[a-z][a-z0-9+.-]*:/i.test(raw)) {
          try {
            const canonical = new URL(raw,reader.chapterUrl);
            if (files.has(canonical.pathname)) a.href = canonical.href;
          } catch { /* Leave malformed authored links alone. */ }
        }
      }
      if (!target(a) || a.nextElementSibling?.matches('.reader-preview-toggle') || a.parentElement?.closest('button')) continue;
      const b = part('button','toggle','');
      b.type = 'button'; b.title = t('Preview','预览');
      b.setAttribute('aria-label',b.title+' · '+a.textContent.trim());
      b.setAttribute('aria-controls',card.id); b.setAttribute('aria-expanded','false');
      b.onclick = ()=>{ if (!card.hidden && anchor===a && pinned) close(true); else open(a,b); };
      a.after(b);
    }
  }
  function leave() {
    clearTimeout(hoverTimer); clearTimeout(hideTimer);
    if (!pinned) hideTimer=setTimeout(()=>close(),230);
  }
  document.addEventListener('pointerover',e=>{
    if (e.pointerType!=='mouse' || pinned) return;
    const a = e.target.closest('a[href]');
    if (!target(a) || a.contains(e.relatedTarget) || window.__mdpressEditingPassage?.(a)) return;
    clearTimeout(hoverTimer); clearTimeout(hideTimer); hoverTimer=setTimeout(()=>open(a),1000);
  });
  document.addEventListener('pointerout',e=>{
    const a = e.target.closest('a[href]');
    if (target(a) && !a.contains(e.relatedTarget)) leave();
  });
  card.onpointerenter = ()=>clearTimeout(hideTimer);
  card.onpointerleave = leave;
  document.addEventListener('pointerdown',e=>{ if (!card.hidden && !card.contains(e.target) && !trigger?.contains(e.target) && !anchor?.contains(e.target)) close(); });
  document.addEventListener('click',e=>{ if (target(e.target.closest('a[href]'))) close(); },true);
  document.addEventListener('keydown',e=>{ if (!card.hidden && e.key==='Escape') {e.preventDefault();e.stopImmediatePropagation();close(pinned);} },true);
  card.addEventListener('focusout',e=>{if(pinned && e.relatedTarget && !card.contains(e.relatedTarget)) close();});
  window.addEventListener('resize',position);
  window.addEventListener('scroll',position,true);
  function refresh() {
    close(); reader.sections.forEach(decorate);
    document.documentElement.removeAttribute('data-previews-wait');
    // On a touch screen the buttons take room in lines that are already chosen.
    if (!matchMedia('(hover: hover) and (pointer: fine)').matches) mdpress.setPhraseLines();
  }
  document.addEventListener('reader-page-change',e=>{
    if (!e.detail?.beside) refresh();
    else if (anchor && besideOf(anchor)) close();
  });
  document.addEventListener('mdpress-chapter',()=>{
    if (anchor && !anchor.isConnected) close();
    reader.sections.forEach(decorate);
  });
  document.addEventListener('reader-panel-close',()=>close());
  const panel = document.querySelector('#reader-panel-body');
  if (panel) new MutationObserver(()=>decorate(panel)).observe(panel,{childList:true,subtree:true});
  refresh();
})();
