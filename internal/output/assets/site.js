  var shareUI = document.querySelector('body > #mdpress-share-ui');
  var readingShare = shareUI !== null;
  var __ui = window.__ui || (readingShare ? shareUI.dataset : {});
  // Reading in two facing pages (pages.js). A shared chapter does not have it.
  var pages = mdpress.pages || { active: false, show: function() { return false; }, changed: function() {}, arrived: function() {} };

  // The address of a relative link changes when another chapter takes its
  // place in this page, and the browser would look for the icon again.
  document.querySelectorAll('link[rel~="icon"]').forEach(function(link) { link.href = link.href; });

  // The fonts of formulas, before a chapter with formulas is turned to: text
  // around them moved when their fonts arrived.
  if (document.querySelector('link[href*="katex"]') && document.fonts) window.addEventListener('load', function() {
    var load = function() {
      document.fonts.forEach(function(font) {
        if (/^["']?KaTeX_(Main|Math|AMS|Size[1-4])/.test(font.family)) font.load().catch(function() {});
      });
    };
    if (window.requestIdleCallback) requestIdleCallback(load, { timeout: 2000 });
    else setTimeout(load, 300);
  });

  /* ===== The reader's choices ===== */
  // A browser keeps settings by port, and each book previewed on this computer
  // has its own. Cookies carry the choices between them: the script in the
  // page's head reads them, and so does a page that is returned to.
  var sharesChoices = !readingShare && /^(localhost|127\.0\.0\.1|\[::1\])$/.test(location.hostname);
  function sharedChoice(key) {
    try {
      var found = sharesChoices && document.cookie.match('(?:^|; )' + key + '=([a-z0-9]+)');
      return found ? found[1] : null;
    } catch (e) { return null; }
  }
  function shareChoice(key, value) {
    try {
      if (sharesChoices) document.cookie = key + '=' + value + '; path=/; max-age=31536000; samesite=lax';
    } catch (e) { /* Kept for this port only. */ }
  }
  // Keeps a choice for the next page. A value of null is the usual state,
  // which has a name of its own in the cookie.
  function keepChoice(key, value, shared) {
    try {
      if (value === null) localStorage.removeItem(key);
      else localStorage.setItem(key, value);
    } catch (e) { /* Kept for this page only. */ }
    shareChoice(key, shared);
  }
  // For each cookie, what a page that is open does with a choice made in
  // another book. It answers with the change to make, or with nothing.
  var takeChoice = {};

  /* ===== Theme Management ===== */
  function isDarkTheme() {
    return document.documentElement.getAttribute('data-theme') === 'dark';
  }

  (function() {
    // Storage may be disabled even when the reader can open the site.
    var stored;
    try { stored = localStorage.getItem('mdpress-theme'); } catch (e) {}
    var prefersDark = window.matchMedia('(prefers-color-scheme: dark)');

    // Dark mode is data-theme="dark" on <html>, the convention the
    // single-file HTML uses too. The "dark" class rides along as a
    // deprecated alias for custom CSS written against the site's former
    // html.dark selector.
    function applyTheme(mode) {
      var root = document.documentElement;
      var wasDark = isDarkTheme();
      var warm = mode === 'warm';
      var dark = mode === 'dark' || (!warm && mode !== 'light' && prefersDark.matches);
      if (dark || warm) {
        root.setAttribute('data-theme', dark ? 'dark' : 'warm');
      } else {
        root.removeAttribute('data-theme');
      }
      root.classList.toggle('dark', dark);
      if (wasDark !== dark) { reRenderMermaid(); }
    }

    function reRenderMermaid() {
      if (!window.mermaid) return;
      var nodes = document.querySelectorAll('.mermaid');
      if (!nodes.length) return;
      // Restore original source so mermaid can re-render from text
      for (var i = 0; i < nodes.length; i++) {
        var src = nodes[i].getAttribute('data-mermaid-src');
        if (src) { nodes[i].removeAttribute('data-processed'); nodes[i].textContent = src; }
      }
      try {
        window.mermaid.initialize({ startOnLoad: false, theme: getMermaidTheme(), securityLevel: 'strict', themeVariables: { fontFamily: '"PingFang SC","Hiragino Sans GB","Microsoft YaHei","Noto Sans SC","Noto Sans CJK SC","Source Han Sans SC",sans-serif,-apple-system' } });
        if (window.mermaid.run) { Promise.resolve(window.mermaid.run({ nodes: nodes })).catch(function (e) { console.warn('[mdpress] Mermaid re-render failed', e); }); }
        else if (window.mermaid.init) { window.mermaid.init(undefined, nodes); }
      } catch (e) { console.warn('[mdpress] Mermaid re-render failed', e); }
    }

    function setTheme(mode) {
      keepChoice('mdpress-theme', mode === 'system' ? null : mode, mode);
      showTheme(mode);
    }

    function showTheme(mode) {
      stored = mode === 'system' ? null : mode;
      applyTheme(mode);
      updateToggleButtons(mode);
    }
    takeChoice['mdpress-theme'] = function(mode) {
      return /^(system|light|warm|dark)$/.test(mode) && mode !== (stored || 'system') && function() { showTheme(mode); };
    };

    function updateToggleButtons(mode) {
      var buttons = document.querySelectorAll('.theme-toggle button');
      for (var i = 0; i < buttons.length; i++) {
        var btn = buttons[i];
        if (btn.getAttribute('data-theme') === mode) {
          btn.classList.add('active');
          btn.setAttribute('aria-pressed', 'true');
        } else {
          btn.classList.remove('active');
          btn.setAttribute('aria-pressed', 'false');
        }
      }
    }

    if (readingShare) applyTheme(stored || 'system');

    // Listen for system preference changes when in system mode
    prefersDark.addEventListener('change', function() {
      if (!stored) applyTheme('system');
    });

    // Set up toggle buttons after DOM is ready
    document.addEventListener('DOMContentLoaded', function() {
      updateToggleButtons(stored || 'system');
      document.addEventListener('click', function(e) {
        var btn = e.target.closest('.theme-toggle button');
        if (btn) setTheme(btn.getAttribute('data-theme'));
      });
    });

    // Add permalink anchors to headings
    function addHeaderAnchors(root) {
      (root || document).querySelectorAll('.content h1[id], .content h2[id], .content h3[id], .content h4[id]').forEach(function(h) {
        if (h.querySelector('.header-anchor')) return;
        var a = document.createElement('a');
        a.className = 'header-anchor';
        a.href = '#' + h.id;
        a.textContent = '#';
        /* The anchor takes keyboard focus, so it needs a name of its own
           rather than aria-hidden: a focusable control hidden from assistive
           technology is announced as nothing at all. */
        a.setAttribute('aria-label', __ui.sectionLink || 'Link to this section');
        h.prepend(a);
      });
    }

    window.__addHeaderAnchors = addHeaderAnchors;
    window.__setTheme = setTheme;
  })();

  var sidebar = document.querySelector('.sidebar');
  var body = document.body;
  // The section being read. In two facing pages the other sections of its
  // chapter stand around it, and take its place as the reader moves on.
  var mainContent = document.querySelector('.content');
  var leaves = document.getElementById('mdpress-leaves');
  var routeProgress = document.querySelector('.route-progress');
  var sidebarToggle = document.querySelector('.sidebar-toggle');
  var prefersReducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  var navUpdateFrame = null;
  var lastActiveLink = null;
  var pageCache = new Map();
  var pageRequests = new Map();
  var pageCacheLimit = 100;
  var pendingNavigation = null;
  var __page = window.__mdpressPage || (readingShare ? shareUI.dataset : {});
  var currentFile = __page.activeFile || '';
  /* index.html re-serves the first chapter, so sidebar highlighting has to
     match that chapter's entry while URL resolution keeps using index.html's
     own depth. navFile follows currentFile everywhere else. */
  var navFile = __page.navFile || currentFile;
  var navLinksByCurrentFile = [];
  var navChapterLinks = [];
  var navHeadingLinks = [];
  var headings = [];
  var desktopIndex = window.webkit && window.webkit.messageHandlers &&
    window.webkit.messageHandlers.mdpressSearchIndex;
  var localPreview = window.location.protocol === 'file:' && !desktopIndex;
  var readingPreview = document.body.hasAttribute('data-reading-preview');
  var desktopBook = readingPreview && !body.hasAttribute('data-reading-file') &&
    !document.documentElement.hasAttribute('data-native-sidebar');

  /* siteRoot is the absolute URL of the site root, derived from the current
     page location and the page's site-relative path. All generated hrefs are
     relative so the site works when served from a subdirectory (e.g. a
     GitHub Pages project site) and when opened via file://; the SPA router
     resolves everything against this root. */
  var initialURL = window.location.href;
  var siteRoot = (function() {
    try {
      var url = new URL('.', window.location.href);
      var segments = currentFile.split('/');
      for (var i = 0; i < segments.length - 1; i++) {
        url = new URL('..', url);
      }
      return url;
    } catch (e) {
      return null;
    }
  })();

  /* Reader state is kept per book: two books on one origin (GitHub Pages
     project sites, /en/ and /zh/ trees) must not share recent pages, scroll
     positions or sidebar layout. The theme stays origin-wide on purpose.
     Previews on this computer share the width of the sidebar as well. */
  var readerProject = document.documentElement.dataset.readerProject;
  function siteStorageKey(name) {
    return name + (siteRoot ? ':' + siteRoot.pathname : '') + (readerProject ? ':' + readerProject : '');
  }
  var managesHistory = !localPreview && !readingPreview && !readingShare;
  // The Mac app serves a book's pages itself, so they can be fetched, and is
  // asked before the text is swapped: an edit in the page may have to be saved.
  var askApp = readingPreview && window.location.protocol === 'mdpress-book:' && !body.hasAttribute('data-reading-file') &&
    window.webkit?.messageHandlers?.mdpressTurnPage;
  var swapsPages = managesHistory || !!askApp;
  var scrollStoreKey = siteStorageKey('mdpress-site-scroll');
  var positions = [];
  var jumps = [], searchHistory;
  var starts = [];              // where the sections on the open pages of a visit began (startOfPages)
  var visit = history.state?.mdpressVisit;

  /* Search results and the index URL come from data files, so only page-like
     URLs are let through: never javascript:, data: or the like. */
  function resolveSiteHref(file) {
    try {
      var url = new URL(file, siteRoot || window.location.href);
      if (/^(https?|file):$/.test(url.protocol) || url.protocol === window.location.protocol) {
        return url.toString();
      }
    } catch (e) {}
    return '#';
  }

  // Where each other language's links lead from the page at the given address.
  function languageTargets(doc, address) {
    return Array.from(doc.querySelectorAll('.page-header a[data-mdpress-language]'), function(link) {
      return [link.dataset.mdpressLanguage, new URL(link.getAttribute('href'), address).href];
    });
  }

  function setLanguageTargets(targets) {
    targets.forEach(function(target) {
      document.querySelectorAll('.page-header a[data-mdpress-language]').forEach(function(link) {
        if (link.dataset.mdpressLanguage === target[0]) link.href = target[1];
      });
    });
  }

  // Hosts serve x/index.html at x/ as well. One page has one name here.
  function sitePath(pathname) { return pathname.replace(/\/$/, '/index.html'); }
  function pageKey(url) { return url.origin + sitePath(url.pathname); }
  function isSitePage(url) {
    return url.origin === window.location.origin && /(?:\.html|\/)$/i.test(url.pathname) &&
      (!siteRoot || url.pathname.indexOf(siteRoot.pathname) === 0);
  }

  // What a page says about itself in its head, beyond its title.
  var pageMetadata = 'meta[name="description"],meta[name="robots"],meta[name="source"],meta[name^="twitter:"],meta[property],meta[itemprop],' +
    'link[rel="canonical"],link[rel="alternate"],link[rel="image_src"],script[type="application/ld+json"]';
  function readMetadata(doc) {
    return {
      language: doc.documentElement.lang,
      tags: Array.from(doc.head.querySelectorAll(pageMetadata), function(tag) { return document.importNode(tag, true); })
    };
  }
  function showMetadata(metadata) {
    if (metadata.language) document.documentElement.lang = metadata.language;
    document.head.querySelectorAll(pageMetadata).forEach(function(tag) { tag.remove(); });
    metadata.tags.forEach(function(tag) { document.head.append(tag.cloneNode(true)); });
  }

  // --- Rebuilt pages change block by block ---
  // The preview's patcher puts in only the blocks a rebuild changed.
  // It compares blocks as the build wrote them, so the page notes its nodes
  // and the markup they were built from before reader scripts change them.
  var built = { nodes: [], markup: '' };
  function recordBlocks(markup) {
    built = { nodes: mainContent ? Array.from(mainContent.childNodes) : [], markup: markup };
  }

  // Keep the server markup before reader controls or heading anchors mutate
  // it. This is also the cached response for Back to the initial page.
  var initialMarkup = mainContent ? mainContent.innerHTML : '';
  if (swapsPages && mainContent) {
    pageCache.set(pageKey(location), {
      file: fileOf(mainContent),
      title: document.title, metadata: readMetadata(document), contentHTML: initialMarkup,
      breadcrumbHTML: document.querySelector('.page-breadcrumb')?.innerHTML,
      languages: languageTargets(document, location.href),
      url: new URL(location.href)
    });
  }
  recordBlocks(initialMarkup);
  var shownPayload = pageCache.get(pageKey(location)); // of the section being read
  window.__addHeaderAnchors();

  /* The static sidebar and header links are emitted relative to this page.
     Rewrite them to absolute URLs once at load so they stay correct after
     SPA navigation changes the document URL (the sidebar HTML is not
     re-rendered during SPA page swaps). */
  function makeLinksAbsolute(links, base) {
    links.forEach(function(link) {
      var raw = link.getAttribute('href');
      if (!raw || raw.charAt(0) === '#' || /^[a-z][a-z0-9+.-]*:/i.test(raw)) return;
      link.setAttribute('href', new URL(raw, base).href);
    });
  }
  makeLinksAbsolute(document.querySelectorAll('.sidebar a[href], .page-breadcrumb a[href]'), window.location.href);

  function getInternalPageURL(href) {
    if (!swapsPages || !href) return null;
    try {
      var url = new URL(href, window.location.href);
      if (!isSitePage(url) || pageKey(url) === pageKey(window.location)) return null;
      url.hash = '';
      return url.toString();
    } catch (e) {
      return null;
    }
  }

  function warmPageCache(href) {
    var pageURL = getInternalPageURL(href);
    if (!pageURL) return;
    var targetURL = new URL(pageURL, window.location.href);
    fetchPagePayload(targetURL).then(function(payload) {
      setTimeout(function() { preparePage(payload); });
      if (!pages.active) return;
      // The section after it can begin on the same two pages.
      var next = nextFile(payload);
      return next && fetchPagePayload(addressOf(next)).then(function(after) { setTimeout(function() { preparePage(after); }); });
    }).catch(function() {});
  }

  // The chapters a reader is likely to open next are parsed, and the words of
  // their first screens found, while the present one is read. Only the last
  // few are kept this way, as they take far more memory than their markup.
  var preparedPages = [];
  function preparePage(payload) {
    // <noscript> is parsed differently where no scripts run.
    if (payload.prepared || pendingNavigation || /<noscript/i.test(payload.contentHTML)) return;
    // In a template nothing loads yet, and no style applies.
    var holder = document.createElement('template'), page = document.createElement('div');
    page.lang = payload.metadata.language || document.documentElement.lang;
    holder.content.append(page);
    page.innerHTML = payload.contentHTML;
    // Two pages are divided by all of their text, and one by its first screens.
    if (pages.active) {
      var work = mdpress.prepareAllPhrases(page, page.lang);
      setTimeout(function more() { if (payload.prepared === page && work()) setTimeout(more); });
    } else mdpress.preparePhrases(page, page.lang);
    payload.prepared = page;
    preparedPages.push(payload);
    if (preparedPages.length > 4) preparedPages.shift().prepared = null;
  }

  function takePrepared(payload) {
    var prepared = payload.prepared;
    payload.prepared = null;
    preparedPages = preparedPages.filter(function(other) { return other !== payload; });
    if (!prepared) return null;
    var content = document.createDocumentFragment();
    while (prepared.firstChild) content.append(prepared.firstChild);
    return content;
  }

  function getFileFromPathname(pathname) {
    if (!pathname) return currentFile || 'index.html';
    var clean = pathname;
    var rootPath = siteRoot && siteRoot.pathname ? siteRoot.pathname : '/';
    if (clean.indexOf(rootPath) === 0) {
      clean = clean.slice(rootPath.length);
    }
    clean = sitePath(clean).replace(/^\/+/, '');
    try { clean = decodeURIComponent(clean); } catch (e) {}
    return clean || 'index.html';
  }

  function refreshPageContext() {
    var esc = CSS.escape ? CSS.escape(navFile) : navFile.replace(/[!"#$%&'()*+,.\/:;<=>?@\[\\\]^{|}~]/g, '\\$&');
    navLinksByCurrentFile = Array.from(document.querySelectorAll('.nav-item[data-file="' + esc + '"]'));
    navChapterLinks = Array.from(document.querySelectorAll('.nav-chapter[data-file="' + esc + '"]'));
    // aria-current follows the page shown, across client-side navigation.
    document.querySelectorAll('.nav-chapter[aria-current]').forEach(function(link) {
      link.removeAttribute('aria-current');
    });
    navChapterLinks.forEach(function(link) { link.setAttribute('aria-current', 'page'); });
    navHeadingLinks = Array.from(document.querySelectorAll('.nav-heading[data-file="' + esc + '"]'));
    headings = mainContent ? Array.from(mainContent.querySelectorAll('h1[id], h2[id], h3[id], h4[id], h5[id], h6[id]')) : [];
  }

  function setNavigating(isNavigating) {
    // Another section can be #main-content by the time it ends.
    var shown = leaves || mainContent;
    if (shown) shown.classList.toggle('is-navigating', isNavigating);
  }

  // A chapter about to be replaced takes no clicks. As a style, that would have
  // to be worked out for every element of the old chapter and of the new one.
  ['pointerdown', 'mousedown', 'mouseup', 'click', 'dblclick', 'mouseover'].forEach(function(type) {
    window.addEventListener(type, function(e) {
      if (!pendingNavigation || !mainContent || !mainContent.contains(e.target)) return;
      if (e.cancelable) e.preventDefault();
      e.stopImmediatePropagation();
    }, true);
  });

  // Most pages swap in a few milliseconds, from the cache or a local
  // server. Show the bar only when a page keeps the reader waiting.
  var routeProgressTimer = null;
  function beginRouteProgress() {
    if (!routeProgress || prefersReducedMotion) return;
    window.clearTimeout(routeProgressTimer);
    routeProgressTimer = window.setTimeout(function() {
      routeProgressTimer = null;
      routeProgress.classList.remove('is-finishing');
      routeProgress.classList.add('is-active');
    }, 150);
  }

  function endRouteProgress() {
    if (!routeProgress || prefersReducedMotion) return;
    window.clearTimeout(routeProgressTimer);
    routeProgressTimer = null;
    if (!routeProgress.classList.contains('is-active')) return;
    routeProgress.classList.remove('is-active');
    routeProgress.classList.add('is-finishing');
    window.setTimeout(function() {
      routeProgress.classList.remove('is-finishing');
    }, 220);
  }

  // History can visit the same URL twice, at different positions. Keep a
  // slot per visit, and only touch storage when the document itself leaves.
  if (managesHistory) {
    history.scrollRestoration = 'manual';
    try {
      var saved = JSON.parse(sessionStorage.getItem(scrollStoreKey));
      if (Array.isArray(saved)) positions = saved;
      saved = JSON.parse(sessionStorage.getItem(scrollStoreKey + ':starts'));
      if (Array.isArray(saved)) starts = saved;
    } catch (e) {}
    if (visit == null) {
      visit = positions.length;
      history.replaceState({mdpressVisit: visit}, '');
    }
    window.addEventListener('pagehide', function() {
      positions[visit] = readingTop();
      starts[visit] = startOfPages();
      try {
        sessionStorage.setItem(scrollStoreKey, JSON.stringify(positions));
        sessionStorage.setItem(scrollStoreKey + ':starts', JSON.stringify(starts));
      } catch (e) {}
    });
    window.addEventListener('pageshow', function(event) {
      if (event.persisted || !hasSavedScroll()) return;
      goTo(positions[visit]);
      turnedAt = 0; // The reader has not turned a page yet.
    });
  }

  // How far into the chapter the reader is, scrolling or turning pages.
  function readingTop() { return pages.active ? pages.top : window.scrollY; }
  function goTo(top) {
    pages.release?.();
    if (pages.active) pages.top = top;
    else window.scrollTo({ top: top, behavior: 'instant' });
  }

  // A size change while away can move a jump to a different spread. Keep
  // its address only in this document, never a DOM node or a stored query.
  // Once the reader moves on, the ordinary scroll position wins again.
  function rememberVisit(top) {
    var target = top === undefined && pages.visibleDestination;
    jumps[visit] = target && (target.id || searchHistory?.save(target));
    positions[visit] = top === undefined ? readingTop() : top;
    starts[visit] = top === undefined ? startOfPages() : lastStart;
  }
  // Where the sections on the open pages begin, so that coming back shows the
  // same pages without the rest of the chapter. Pages of another size have
  // other lines on them.
  function startOfPages() {
    var all = pages.starts || [];
    return all.length ? { size: pages.size, all: all.map(function(it) { return { file: fileOf(it.section), page: it.page, below: it.below }; }) } : null;
  }
  function savedStart() {
    var start = managesHistory && starts[history.state?.mdpressVisit];
    return start && start.all && start.size === pages.size ? start : null;
  }
  // For pages.changed(), of the sections that are there. The others begin
  // where they did when they come in.
  var resumed = null;
  function startsOf(start) {
    resumed = start;
    return start && start.all.map(function(it) { return { section: sectionOf(it.file), page: it.page, below: it.below }; })
      .filter(function(it) { return it.section; });
  }
  function pushVisit(href, top) {
    if (!managesHistory) {
      history.pushState(null, '', href);
      return;
    }
    rememberVisit(top);
    // Pushing a new link after Back discards the browser's forward entries.
    positions.length = jumps.length = starts.length = visit + 1;
    history.pushState({mdpressVisit: ++visit}, '', href);
  }
  window.__mdpressPushHash = function(hash) {
    cancelNavigation();
    if (location.hash !== hash) pushVisit(hash);
  };
  function hasSavedScroll() {
    return managesHistory && history.state?.mdpressVisit === visit && typeof positions[visit] === 'number';
  }
  window.__mdpressHasSavedScroll = hasSavedScroll;

  function restoreVisit(hash) {
    if (hasSavedScroll()) {
      var jump = jumps[visit];
      if (typeof jump === 'string') {
        var target = document.getElementById(jump);
        if (target && mainContent.contains(target)) return showAnchor(target, true);
      } else if (jump && searchHistory.restore(jump)) return;
      goTo(positions[visit]);
    } else if (hash) {
      scrollToHashTarget(hash);
    } else {
      scrollToTopImmediate();
    }
  }

  function expandGroupChain(group) {
    var current = group;
    while (current) {
      collapseSiblingGroups(current);
      setGroupExpanded(current, true);
      var parent = current.parentElement ? current.parentElement.closest('.nav-group') : null;
      if (!parent) break;
      current = parent;
    }
  }

  function setGroupExpanded(group, shouldExpand) {
    if (!group || !group.querySelector('.nav-children')) return;
    group.classList.toggle('collapsed', !shouldExpand);
    group.classList.toggle('expanded', shouldExpand);
    var toggle = group.querySelector(':scope > .nav-row > .nav-toggle');
    if (toggle) toggle.setAttribute('aria-expanded', shouldExpand ? 'true' : 'false');
  }

  function collapseSiblingGroups(group) {
    if (!group || !group.parentElement) return;
    var container = group.parentElement;
    var siblings = container.querySelectorAll(':scope > .nav-group');
    for (var i = 0; i < siblings.length; i++) {
      if (siblings[i] !== group && siblings[i].classList.contains('expanded')) {
        collapseGroupRecursive(siblings[i]);
      }
    }
  }

  function collapseGroupRecursive(group) {
    var childGroups = group.querySelectorAll('.nav-group.expanded');
    for (var i = 0; i < childGroups.length; i++) {
      setGroupExpanded(childGroups[i], false);
    }
    setGroupExpanded(group, false);
  }

  function toggleGroup(group) {
    if (!group) return;
    var shouldExpand = group.classList.contains('collapsed');
    if (shouldExpand) {
      collapseSiblingGroups(group);
    }
    setGroupExpanded(group, shouldExpand);
  }

  function hashTarget(hash) {
    var id = hash.slice(1);
    try { id = decodeURIComponent(id); } catch (e) {}
    return document.getElementById(id) ||
      Array.from(document.getElementsByName(id)).find(el => el.tagName === 'A');
  }

  // A place close by is glided to, which shows where it is. One farther away is
  // gone to at once: a long chapter would rush past for two seconds.
  function scrollMotion(distance) {
    return readingPreview || prefersReducedMotion || Math.abs(distance) > window.innerHeight * 1.5 ? 'instant' : 'smooth';
  }

  function showAnchor(target, instant) {
    if (pages.show(target, true)) return;
    // Footnotes and their return links have no heading margin to clear the header.
    target.scrollIntoView({ behavior: instant ? 'instant' : scrollMotion(target.getBoundingClientRect().top),
      block: target.matches('sup[id^="fnref"],li[id^="fn:"]') ? 'center' : 'start' });
  }
  function scrollToHashTarget(hash) {
    showRest();
    var target = hashTarget(hash);
    if (target) {
      showAnchor(target);
    } else if (!/^#mdpress-(mark|reread)-/.test(hash)) {
      scrollToTopImmediate();
    }
  }

  function visitSection(href) {
    pushVisit(href);
    document.dispatchEvent(new Event('mdpress-section-change'));
  }

  function keepActiveLinkVisible(link) {
    if (!link || !sidebar) return;
    if (lastActiveLink === link) return;
    lastActiveLink = link;
    link.scrollIntoView({
      block: 'nearest',
      behavior: prefersReducedMotion ? 'auto' : 'smooth'
    });
  }

  function scrollToTopImmediate() {
    pages.release?.();
    if (pages.active) { pages.top = 0; return; }
    // Temporarily disable CSS scroll-behavior:smooth so the jump is instant.
    var root = document.documentElement;
    root.style.scrollBehavior = 'auto';
    window.scrollTo({ top: 0, left: 0, behavior: 'auto' });
    root.scrollTop = 0;
    document.body.scrollTop = 0;
    // Restore after the current frame so smooth scrolling works for user interactions.
    requestAnimationFrame(function() { root.style.scrollBehavior = ''; });
  }

  function goToChapterStart() {
    cancelNavigation();
    if (usesSidebarDrawer()) toggleSidebar(false);
    if (location.hash) {
      visitSection(location.pathname + location.search);
    }
    scrollToTopImmediate();
  }

  var sidebarNav = document.querySelector('.sidebar-nav');
  if (sidebarNav) sidebarNav.addEventListener('click', function(e) {
    var toggle = e.target.closest('.nav-toggle');
    if (toggle) {
      e.preventDefault();
      e.stopPropagation();
      toggleGroup(toggle.closest('.nav-group'));
      return;
    }
    var chapterLink = e.target.closest('.nav-chapter[data-group-link="true"]');
    if (!chapterLink || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    var group = chapterLink.closest('.nav-group');
    if (group.classList.contains('expanded')) {
      toggleGroup(group);
    } else {
      expandGroupChain(group);
    }
    if (chapterLink.getAttribute('data-file') === currentFile) {
      e.preventDefault();
      goToChapterStart();
    }
  });

  // A page of a long book carries only the part of the menu that leads to it.
  // The whole menu is one script shared by every page; fill the other groups
  // from it before the reader can open them.
  var contentsRequest = null;
  function loadSidebarContents() {
    if (!sidebarNav || !sidebarNav.dataset.contents || !sidebarNav.querySelector('[data-lazy]')) return Promise.resolve();
    if (contentsRequest) return contentsRequest;
    contentsRequest = new Promise(function(resolve, reject) {
      var script = document.createElement('script');
      // The page's address may have changed since the link was written.
      script.src = new URL(sidebarNav.dataset.contents, initialURL).href;
      script.onload = resolve;
      script.onerror = reject;
      document.head.append(script);
    }).then(function() {
      var menu = document.createElement('template');
      menu.innerHTML = window.__mdpressContents;
      delete window.__mdpressContents;
      makeLinksAbsolute(menu.content.querySelectorAll('a[href]'), siteRoot || initialURL);
      var lists = new Map();
      menu.content.querySelectorAll('.nav-group').forEach(function(group) {
        lists.set(group.dataset.groupFile, group.querySelector(':scope > .nav-children > .nav-children-inner'));
      });
      sidebarNav.querySelectorAll('[data-lazy]').forEach(function(list) {
        var full = lists.get(list.closest('.nav-group').dataset.groupFile);
        if (!full) return;
        list.replaceChildren.apply(list, Array.from(full.childNodes));
        list.removeAttribute('data-lazy');
      });
      refreshPageContext();
      syncSidebarForCurrentFile();
      updateActiveNavigation();
      document.dispatchEvent(new Event('reader-contents-ready'));
    }).catch(function(err) {
      contentsRequest = null; // Opening a group tries again.
      console.warn('[mdpress] Failed to load the menu:', err);
    });
    return contentsRequest;
  }
  if (sidebarNav && sidebarNav.dataset.contents) {
    ['pointerover', 'focusin', 'click'].forEach(function(type) {
      sidebarNav.addEventListener(type, loadSidebarContents, { passive: true });
    });
    if (sidebarToggle) sidebarToggle.addEventListener('click', loadSidebarContents);
    var loadIdleContents = function() {
      if (window.requestIdleCallback) requestIdleCallback(loadSidebarContents, { timeout: 4000 });
      else setTimeout(loadSidebarContents, 2000);
    };
    if (document.readyState === 'complete') loadIdleContents();
    else window.addEventListener('load', loadIdleContents, { once: true });
  }

  // --- Heading tracking via IntersectionObserver ---
  var headingObserver = null;
  var headingScrollHandler = null;
  var visibleHeadings = Object.create(null); // id -> true/false

  function activateNavForHeading(headingId) {
    document.querySelectorAll('.nav-item.active').forEach(function(link) {
      link.classList.remove('active');
    });

    var matched = false;
    if (headingId) {
      for (var j = 0; j < navHeadingLinks.length; j++) {
        if (navHeadingLinks[j].getAttribute('data-target') === headingId) {
          navHeadingLinks[j].classList.add('active');
          var activeGroup = navHeadingLinks[j].closest('.nav-group');
          expandGroupChain(activeGroup);
          keepActiveLinkVisible(navHeadingLinks[j]);
          matched = true;
          break;
        }
      }
    }

    if (!matched && navChapterLinks.length > 0) {
      navChapterLinks[0].classList.add('active');
      var activeChapterGroup = navChapterLinks[0].closest('.nav-group');
      expandGroupChain(activeChapterGroup);
      keepActiveLinkVisible(navChapterLinks[0]);
    }
  }

  function pickActiveHeading() {
    if (pages.active) return pages.heading(headings)?.id || null;
    // Among headings in or above the viewport, pick the last one that is visible
    // (i.e. the deepest one the user has scrolled past).
    for (var i = headings.length - 1; i >= 0; i--) {
      if (visibleHeadings[headings[i].id]) {
        return headings[i].id;
      }
    }
    return passedHeading(headings);
  }

  // The last heading scrolled past. Asked from the top, so that a new chapter
  // is not laid out to its end for it.
  function passedHeading(list) {
    var passed = null;
    for (var k = 0; k < list.length; k++) {
      var box = list[k].getBoundingClientRect();
      // A heading that waits for the first screens to be drawn has no place.
      if (box.top > 140 || (rest && !box.height)) break;
      passed = list[k].id;
    }
    return passed;
  }

  function setupHeadingObserver() {
    if (headingObserver) { headingObserver.disconnect(); }
    if (headingScrollHandler) { window.removeEventListener('scroll', headingScrollHandler); headingScrollHandler = null; }
    visibleHeadings = Object.create(null);

    if (typeof IntersectionObserver === 'undefined') {
      // Fallback for older browsers: use scroll event.
      headingScrollHandler = function() { activateNavForHeading(pickActiveHeading()); };
      window.addEventListener('scroll', headingScrollHandler, { passive: true });
      return;
    }

    headingObserver = new IntersectionObserver(function(entries) {
      entries.forEach(function(entry) {
        visibleHeadings[entry.target.id] = entry.isIntersecting;
      });
      activateNavForHeading(pickActiveHeading());
    }, { rootMargin: '-80px 0px -60% 0px', threshold: 0 });

    headings.forEach(function(h) { headingObserver.observe(h); });
  }

  function updateActiveNavigation() {
    activateNavForHeading(pickActiveHeading());
  }

  function syncSidebarForCurrentFile() {
    document.querySelectorAll('.nav-group[data-group-file]').forEach(function(group) {
      if (group.getAttribute('data-group-file') === navFile) {
        expandGroupChain(group);
      }
    });
  }

  // --- Right-side page TOC ---
  var pageToc = document.querySelector('.main-body > .page-toc');
  var pageTocNav = pageToc?.querySelector('.page-toc-nav');
  var mainBody = document.querySelector('.main-body');
  // The compact header exposes the full path and the same outline as the
  // wide rail. Let CSS decide based on remaining width, including a resized
  // or collapsed sidebar, rather than duplicating its breakpoint here.
  var chapterLocation = document.querySelector('.chapter-location');
  var chapterMenu = document.querySelector('.chapter-menu');
  function closeChapterMenu() {
    if (chapterLocation) chapterLocation.setAttribute('aria-expanded', 'false');
  }
  if (chapterLocation) {
    function placeChapterMenu() {
      var compact = chapterLocation.getClientRects().length > 0;
      var parent = compact ? chapterMenu : mainBody;
      if (pageToc.parentNode !== parent) {
        closeChapterMenu();
        parent.appendChild(pageToc);
      }
    }
    placeChapterMenu();
    if (window.ResizeObserver) new ResizeObserver(placeChapterMenu).observe(chapterLocation);
    else window.addEventListener('resize', placeChapterMenu);
    chapterLocation.addEventListener('click', function() {
      // A click can arrive before ResizeObserver moves the outline.
      placeChapterMenu();
      var open = chapterLocation.getAttribute('aria-expanded') === 'true';
      chapterLocation.setAttribute('aria-expanded', String(!open));
    });
    document.addEventListener('keydown', function(e) {
      if (e.key !== 'Escape' || chapterLocation.getAttribute('aria-expanded') !== 'true') return;
      e.stopImmediatePropagation();
      closeChapterMenu();
      chapterLocation.focus({ preventScroll: true });
    });
    function closeOutside(e) {
      if (chapterLocation.getAttribute('aria-expanded') !== 'true') return;
      if (!chapterLocation.contains(e.target) && !chapterMenu.contains(e.target)) closeChapterMenu();
    }
    document.addEventListener('click', closeOutside);
    document.addEventListener('focusin', closeOutside);
  }
  var desktopOutlineRail = readingPreview && window.matchMedia('(min-width: 74rem)');
  var desktopOutlineDisclosure = null;
  if (desktopOutlineRail && pageToc && mainBody) {
    desktopOutlineDisclosure = document.createElement('details');
    desktopOutlineDisclosure.className = 'reader-page-outline';
    var outlineLabel = document.createElement('summary');
    outlineLabel.textContent = pageTocNav.getAttribute('aria-label');
    desktopOutlineDisclosure.appendChild(outlineLabel);
    mainBody.prepend(desktopOutlineDisclosure);
    desktopOutlineRail.addEventListener('change', placeDesktopPageOutline);
  }
  var tocObserver = null;
  var tocVisibleMap = Object.create(null);

  function placeDesktopPageOutline() {
    if (!desktopOutlineDisclosure) return;
    var rail = desktopOutlineRail.matches;
    var chapterRow = desktopBook && !body.classList.contains('sidebar-collapsed') &&
      navChapterLinks[0]?.closest('.nav-row');
    var hasOutline = !pageToc.classList.contains('toc-hidden');
    desktopOutlineDisclosure.hidden = !hasOutline || rail || !!chapterRow;
    if (rail) {
      if (pageToc.parentNode !== mainBody) mainBody.appendChild(pageToc);
    } else if (chapterRow) {
      if (pageToc.previousElementSibling !== chapterRow) chapterRow.after(pageToc);
    } else if (pageToc.parentNode !== desktopOutlineDisclosure) {
      desktopOutlineDisclosure.appendChild(pageToc);
    }
  }

  // Single click handler via delegation (never re-attached).
  if (pageTocNav) {
    pageTocNav.addEventListener('click', function(e) {
      var link = e.target.closest('a[data-toc-target]');
      if (!link || (readingPreview && (e.metaKey || e.ctrlKey || e.altKey || e.shiftKey))) return;
      e.preventDefault();
      cancelNavigation();
      var target = document.getElementById(link.getAttribute('data-toc-target'));
      if (target) {
        if (chapterMenu?.contains(link) || desktopOutlineDisclosure?.contains(link)) {
          if (desktopOutlineDisclosure) desktopOutlineDisclosure.open = false;
          closeChapterMenu();
          target.setAttribute('tabindex', '-1');
          target.focus({ preventScroll: true });
        }
        visitSection('#' + link.getAttribute('data-toc-target'));
        showAnchor(target);
      }
    });
  }

  // The outline's own title leads back to the start of the page, whose title
  // it does not repeat: the header and the sidebar show that already.
  pageToc?.querySelector('.page-toc-header')?.addEventListener('click', function() {
    cancelNavigation();
    if (chapterMenu?.contains(pageToc)) {
      closeChapterMenu();
      chapterLocation.focus({ preventScroll: true });
    }
    if (location.hash) visitSection(location.pathname + location.search);
    pages.release?.();
    if (pages.active) pages.top = 0;
    else window.scrollTo({ top: 0, behavior: scrollMotion(window.scrollY) });
  });

  function headingTextForTOC(heading) {
    if (!heading) return '';
    var clone = heading.cloneNode(true);
    // Footnote references are left out, as in the search index's titles:
    // "Footnotes1" is not the heading's name.
    clone.querySelectorAll('.header-anchor, .footnote-ref, sup[id^="fnref"]').forEach(function(anchor) {
      anchor.remove();
    });
    var text = (clone.textContent || '').trim();
    return text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;');
  }

  var builtOutline = '';
  function buildPageTOC() {
    if (!pageTocNav || !pageToc) return;
    var tocHeadings = mainContent ? Array.from(mainContent.querySelectorAll('h2[id], h3[id], h4[id]')) : [];
    if (tocHeadings.length === 0) {
      // Collapse the TOC rail. The .toc-collapsed class on .main-body frees
      // the grid column in browsers without :has() support.
      pageToc.classList.add('toc-hidden');
      if (mainBody) mainBody.classList.add('toc-collapsed');
      pageTocNav.innerHTML = '';
      builtOutline = '';
      placeDesktopPageOutline();
      return;
    }
    pageToc.classList.remove('toc-hidden');
    if (mainBody) mainBody.classList.remove('toc-collapsed');
    var html = '';
    var active = pageTocNav.querySelector('.toc-link.toc-active');
    active = active && active.getAttribute('data-toc-target');
    // The highest heading on the page starts at the edge, whatever its level.
    var levels = tocHeadings.map(function(heading) { return Number(heading.tagName[1]); });
    var highest = Math.min.apply(null, levels);
    for (var i = 0; i < tocHeadings.length; i++) {
      var h = tocHeadings[i];
      var depth = levels[i] - highest + 1;
      var depthClass = depth > 1 ? ' toc-depth-' + depth : '';
      var safeId = h.id.replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
      html += '<a href="#' + safeId + '" data-toc-target="' + safeId + '" class="toc-link' + depthClass + '">' + headingTextForTOC(h) + '</a>';
    }
    // A rebuild that leaves the headings as they were leaves the outline as
    // it was, with the current section still marked.
    if (builtOutline !== html) {
      pageTocNav.innerHTML = html;
      builtOutline = html;
      mdpress.wrapPhrases(pageTocNav);
      if (active) pageTocNav.querySelector('[data-toc-target="' + CSS.escape(active) + '"]')?.classList.add('toc-active');
    }
    placeDesktopPageOutline();
    setupTocObserver(tocHeadings);
  }

  var markPageToc = null;
  document.addEventListener('mdpress-page-turn', function() {
    followTurn();
    updateActiveNavigation();
    if (markPageToc) markPageToc();
  });

  function setupTocObserver(tocHeadings) {
    if (tocObserver) tocObserver.disconnect();
    markPageToc = null;
    tocVisibleMap = Object.create(null);

    if (typeof IntersectionObserver === 'undefined' || !pageTocNav) return;

    tocObserver = new IntersectionObserver(function(entries) {
      entries.forEach(function(entry) {
        tocVisibleMap[entry.target.id] = entry.isIntersecting;
      });
      markPageToc();
    }, { rootMargin: '-80px 0px -60% 0px', threshold: 0 });
    markPageToc = function() {
      // Pick the topmost visible heading
      var activeId = pages.active ? pages.heading(tocHeadings)?.id : null;
      for (var i = 0; !activeId && i < tocHeadings.length; i++) {
        if (tocVisibleMap[tocHeadings[i].id]) { activeId = tocHeadings[i].id; break; }
      }
      if (!activeId) {
        // Fallback: find topmost heading above viewport
        activeId = passedHeading(tocHeadings);
      }
      var links = pageTocNav.querySelectorAll('.toc-link');
      for (var j = 0; j < links.length; j++) {
        var active = links[j].getAttribute('data-toc-target') === activeId;
        links[j].classList.toggle('toc-active', active);
        if (readingPreview) {
          if (active) links[j].setAttribute('aria-current', 'location');
          else links[j].removeAttribute('aria-current');
        }
      }
    };

    tocHeadings.forEach(function(h) { tocObserver.observe(h); });
  }

  var resizeTimer = null;
  function scheduleNavigationUpdate() {
    if (navUpdateFrame !== null) return;
    navUpdateFrame = window.requestAnimationFrame(function() {
      updateActiveNavigation();
      navUpdateFrame = null;
    });
  }

  window.addEventListener('resize', function() {
    if (resizeTimer) clearTimeout(resizeTimer);
    resizeTimer = setTimeout(scheduleNavigationUpdate, 200);
  });
  window.addEventListener('hashchange', function() {
    scheduleNavigationUpdate();
  });

  // loadCDNScript is a helper to load a script from CDN only once.
  // tag: data attribute name used to deduplicate; src: CDN URL;
  // integrity: Subresource Integrity digest; onReady: callback;
  // onFail: callback invoked when the script cannot be loaded or fails the
  // integrity check.
  function loadCDNScript(tag, src, integrity, onReady, onFail) {
    var attrName = 'data-mdpress-' + tag.replace(/[A-Z]/g, function(ch) {
      return '-' + ch.toLowerCase();
    });
    function fail() {
      console.warn('mdpress: CDN script failed to load: ' + src);
      if (onFail) onFail();
    }
    var existing = document.querySelector('script[' + attrName + ']');
    if (existing) {
      if (existing.dataset.mdpressLoaded === 'true') {
        if (onReady) onReady();
      } else if (existing.dataset.mdpressFailed === 'true') {
        fail();
      } else {
        if (onReady) existing.addEventListener('load', onReady, { once: true });
        existing.addEventListener('error', fail, { once: true });
      }
      return;
    }

    var s = document.createElement('script');
    s.src = src;
    if (integrity) s.integrity = integrity;
    s.crossOrigin = 'anonymous';
    s.referrerPolicy = 'no-referrer';
    s.setAttribute(attrName, 'true');
    s.addEventListener('load', function() {
      s.dataset.mdpressLoaded = 'true';
      if (onReady) onReady();
    }, { once: true });
    s.addEventListener('error', function() {
      s.dataset.mdpressFailed = 'true';
      fail();
    }, { once: true });
    document.body.appendChild(s);
  }

  function getMermaidTheme() {
    return isDarkTheme() ? 'dark' : 'default';
  }

  function ensureMermaid() {
    if (readingShare) return;
    var nodes = document.querySelectorAll('.mermaid');
    if (!nodes.length) return;

    function runMermaid() {
      if (!window.mermaid) return;
      try {
        // Save original source for re-rendering on theme toggle
        for (var j = 0; j < nodes.length; j++) {
          if (!nodes[j].getAttribute('data-mermaid-src')) {
            nodes[j].setAttribute('data-mermaid-src', nodes[j].textContent);
          }
        }
        window.mermaid.initialize({ startOnLoad: true, theme: getMermaidTheme(), securityLevel: 'strict', themeVariables: { fontFamily: '"PingFang SC","Hiragino Sans GB","Microsoft YaHei","Noto Sans SC","Noto Sans CJK SC","Source Han Sans SC",sans-serif,-apple-system' } });
        if (window.mermaid.run) {
          // A diagram that fails to parse rejects asynchronously, past the try below.
          Promise.resolve(window.mermaid.run({ nodes: nodes })).catch(function (e) { console.warn('[mdpress] Mermaid render failed', e); });
        } else if (window.mermaid.init) {
          window.mermaid.init(undefined, nodes);
        }
      } catch (e) {
        console.warn('[mdpress] Mermaid re-init failed', e);
      }
    }

    if (window.mermaid) { runMermaid(); return; }
    loadCDNScript('mermaid', '{{MERMAID_CDN_URL}}', '{{MERMAID_SRI}}', runMermaid, function() {
      mdpress.markAssetFailure('.mermaid', __ui.assetsMermaidFailed);
    });
  }

  function getClientNavigation(anchor) {
    // A disk preview can follow ordinary links, but cannot fetch chapter HTML.
    if (!swapsPages || !anchor || !anchor.href) return null;
    try {
      var url = new URL(anchor.href, window.location.href);
      if (!isSitePage(url) && (url.origin !== window.location.origin || url.pathname !== window.location.pathname)) return null;
      return {
        url: url,
        file: getFileFromPathname(url.pathname),
        hash: url.hash || ''
      };
    } catch (e) {
      return null;
    }
  }

  // The page around the menu: language, book title, reader and styles. A
  // rebuild that changes any of these needs the whole page.
  function sameBookFrame(doc) {
    if (document.documentElement.lang !== doc.documentElement.lang ||
        document.querySelector('.sidebar-header')?.textContent !== doc.querySelector('.sidebar-header')?.textContent ||
        mainContent.querySelector('[data-reader-version]')?.dataset.readerVersion !==
          doc.querySelector('.content [data-reader-version]')?.dataset.readerVersion) return false;
    var css = document.querySelectorAll('link[rel="stylesheet"]');
    var nextCSS = doc.querySelectorAll('link[rel="stylesheet"]');
    return css.length === nextCSS.length && !Array.from(css).some(function(link, i) {
      var url = new URL(link.getAttribute('href'), initialURL);
      url.searchParams.delete('t'); // Added by the live stylesheet refresher.
      return url.href !== nextCSS[i].href;
    });
  }

  // Compare the generated menu, ignoring absolute href rewrites, expansion
  // state and the current-page highlight. Group ownership matters even when
  // the order and labels did not change.
  function sameMenu(doc) {
    // Pages that keep the menu in a shared file name that file by its contents.
    var contents = document.querySelector('.sidebar-nav')?.dataset.contents;
    var nextContents = doc.querySelector('.sidebar-nav')?.dataset.contents;
    if (contents || nextContents) {
      return !!contents && !!nextContents && contents.split('/').pop() === nextContents.split('/').pop();
    }
    var selector = '.sidebar-nav .nav-section, .sidebar-nav .nav-chapter';
    var current = document.querySelectorAll(selector);
    var next = doc.querySelectorAll(selector);
    function parentFile(item) {
      return item.closest('.nav-children')?.closest('.nav-group')?.dataset.groupFile;
    }
    return current.length === next.length && Array.prototype.every.call(current, function(item, i) {
      return item.textContent === next[i].textContent && item.dataset.file === next[i].dataset.file &&
        item.dataset.number === next[i].dataset.number &&
        item.dataset.groupLink === next[i].dataset.groupLink && parentFile(item) === parentFile(next[i]);
    });
  }

  // A rebuild that renamed or moved a chapter changes only the menu. It is
  // put in place, so the page does not reload and lose its scroll.
  function rebuiltMenu(doc, base) {
    var nav = doc.querySelector('.sidebar-nav');
    if (!sidebarNav || !nav || !sameBookFrame(doc)) return null;
    makeLinksAbsolute(nav.querySelectorAll('a[href]'), base);
    return { html: nav.innerHTML, contents: nav.dataset.contents || '' };
  }

  function replaceMenu(menu) {
    var expanded = Array.from(sidebarNav.querySelectorAll('.nav-group.expanded[data-group-file]'), function(group) {
      return group.dataset.groupFile;
    });
    var scroller = sidebarNav.closest('.sidebar') || sidebarNav;
    var top = scroller.scrollTop;
    sidebarNav.innerHTML = menu.html;
    mdpress.wrapPhrases(sidebarNav);
    if (menu.contents) sidebarNav.dataset.contents = menu.contents;
    else delete sidebarNav.dataset.contents;
    contentsRequest = null;
    sidebarNav.querySelectorAll('.nav-group[data-group-file]').forEach(function(group) {
      if (expanded.indexOf(group.dataset.groupFile) >= 0) expandGroupChain(group);
    });
    scroller.scrollTop = top;
    refreshPageContext();
    syncSidebarForCurrentFile();
    updateActiveNavigation();
    if (sidebarNav.querySelector('[data-lazy]')) loadSidebarContents();
  }

  var liveScript = 'script:not([type]), script[type=""], script[type="module"], script[type*="javascript"]';

  function parseFetchedPage(html, fallbackURL, rebuilding) {
    var doc = new DOMParser().parseFromString(html, 'text/html');
    // A different book may now be served on this port. It needs a fresh
    // reader, even if both books have identical titles and menus.
    if (doc.documentElement.dataset.readerProject !== readerProject) return null;
    var content = doc.querySelector('.content');
    if (!content) return null;
    var menu = null;
    if (rebuilding && !(sameBookFrame(doc) && sameMenu(doc)) && !(menu = rebuiltMenu(doc, fallbackURL))) return null;
    // Another site can sit below this one, such as a book's English edition
    // in en/. Its pages name their chapter from their own root, and need
    // their own menu, search and notes.
    var file = getFileFromPathname(fallbackURL.pathname);
    var chapter = content.querySelector('[data-reader-chapter]');
    if (file !== 'index.html' && chapter && chapter.dataset.readerChapter !== file) return null;
    // Markup put into a page does not run its scripts, and the outgoing
    // chapter's would keep running.
    if (askApp && (content.querySelector(liveScript) || mainContent.querySelector(liveScript))) return null;
    var breadcrumbNav = doc.querySelector('.page-breadcrumb');
    var breadcrumbHTML = breadcrumbNav ? breadcrumbNav.innerHTML : '';
    return {
      title: doc.title || document.title,
      file: chapter ? chapter.dataset.readerChapter : file,
      metadata: readMetadata(doc),
      contentHTML: content.innerHTML,
      breadcrumbHTML: breadcrumbHTML,
      languages: languageTargets(doc, fallbackURL),
      menu: menu,
      url: fallbackURL
    };
  }

  // Hover, preview and click share one request. Only its owner may publish
  // the result: an aborted request or a pre-rebuild response can finish late.
  function fetchPagePayload(targetURL, signal, rebuilding) {
    var cacheKey = pageKey(targetURL);
    var cached = pageCache.get(cacheKey);
    if (cached) {
      pageCache.delete(cacheKey);
      pageCache.set(cacheKey, cached);
      return Promise.resolve(cached);
    }
    var pending = pageRequests.get(cacheKey);
    if (pending && !pending.signal?.aborted) return pending.promise;

    var request = { signal: signal };
    request.promise = fetch(targetURL.origin + targetURL.pathname, {
      mode: 'same-origin',
      credentials: 'same-origin',
      signal: signal
    }).then(function(response) {
      if (!response.ok) throw new Error('HTTP ' + response.status);
      return response.text().then(function(html) {
        var responseURL = new URL(response.url || targetURL.href, window.location.href);
        // Some hosts leave out the ending of an address.
        if (responseURL.origin + responseURL.pathname + '.html' === targetURL.origin + targetURL.pathname) responseURL = new URL(targetURL);
        var payload = parseFetchedPage(html, responseURL, rebuilding);
        if (!payload) throw new Error('Full page required');
        if (!rebuilding && pageRequests.get(cacheKey) === request && !signal?.aborted) {
          if (pageCache.size >= pageCacheLimit) pageCache.delete(pageCache.keys().next().value);
          pageCache.set(cacheKey, payload);
        }
        return payload;
      });
    }).finally(function() {
      if (pageRequests.get(cacheKey) === request) pageRequests.delete(cacheKey);
    });
    pageRequests.set(cacheKey, request);
    return request.promise;
  }

  // Preview cards reuse the same chapter cache as navigation.
  window.__mdpressPreviewPage = fetchPagePayload;

  // The page around the text follows the section being read.
  function followSection(targetURL) {
    currentFile = getFileFromPathname(targetURL.pathname);
    navFile = mainContent.querySelector('[data-reader-chapter]')?.dataset.readerChapter || currentFile;
    refreshPageContext();
    syncSidebarForCurrentFile();
    // A page reached from the pager or a search can lie in a part of the menu
    // that has not been loaded. Loading it selects the page again.
    if (!navChapterLinks.length) loadSidebarContents();
    setupHeadingObserver();
    buildPageTOC();
    updateActiveNavigation();
    ensureMermaid();
  }

  function finalizeNavigation(targetURL) {
    followSection(targetURL);

    if (usesSidebarDrawer()) {
      toggleSidebar(false);
    }

    // The app takes a reader back to a place of its own.
    if (document.dispatchEvent(new Event('reader-page-change', { cancelable: !!askApp }))) restoreVisit(targetURL.hash);
    pages.arrived();
    warmChapters();

    if (typeof window.__saveRecentPage === 'function') {
      window.__saveRecentPage();
    }
    if (typeof window.__showSearchJumpNotice === 'function') {
      window.__showSearchJumpNotice();
    }
  }

  // A chapter shown from its first line needs only its first screens laid out
  // at once. What follows waits without a style until those are drawn: the
  // whole text is on the page, but a long chapter takes no longer to appear
  // than a short one.
  var rest = null;
  function holdRest(from) {
    if (rest) rest.classList.remove('page-rest');
    rest = from || null;
    if (rest) rest.classList.add('page-rest');
  }

  function measurePart(from, until) {
    var follows = Node.DOCUMENT_POSITION_FOLLOWING;
    if (window.__measureBlocks) window.__measureBlocks(mainContent, function(el) {
      return (!from || el === from || !!(from.compareDocumentPosition(el) & follows)) &&
        (!until || !(el === until || until.compareDocumentPosition(el) & follows));
    });
  }

  function showRest() {
    if (!rest) return;
    var from = rest;
    holdRest(null);
    measurePart(from, null);
  }

  // For whatever goes to a place in a chapter that may just have been shown.
  mdpress.showWholeChapter = showRest;
  ['keydown', 'pointerdown', 'wheel'].forEach(function(type) {
    window.addEventListener(type, showRest, { capture: true, passive: true });
  });

  // Takes in blocks until they fill the window, then measures them. Folding a
  // long one can make room for more.
  function measureFirstScreens() {
    // A table or code block among them has been put in an element of its own.
    var held = rest;
    while (held && held.parentElement && held.parentElement !== mainContent) held = held.parentElement;
    if (held !== rest) holdRest(held);
    function short() {
      return rest && rest.previousElementSibling.getBoundingClientRect().bottom + window.scrollY <= window.innerHeight * 1.25;
    }
    var from = null;
    do {
      while (short()) {
        var next = rest;
        for (var i = 0; i < 4 && next; i++) next = next.nextElementSibling;
        holdRest(next);
      }
      measurePart(from, rest);
      from = rest;
    } while (short());
    if (!rest) return;
    held = rest;
    function show() { if (held === rest) showRest(); }
    // A page that is hidden draws no frames.
    requestAnimationFrame(function() { setTimeout(show); });
    setTimeout(show, 200);
  }

  // fromStart says that the new page is shown from its first line.
  // start is where the pages began (startOfPages), and payloads has the
  // sections from there to this one.
  function replacePageContent(payload, patch, fromStart, start, payloads) {
    if (window.__clearSelectionHighlights) window.__clearSelectionHighlights();
    var held = null, prepared = null;
    if (patch && pages.keep) pages.keep();
    if (!patch) dropSections();
    else restoreIds(mainContent);
    if (patch && window.__mdpressPatchContent) held = window.__mdpressPatchContent(mainContent, built, payload.contentHTML, patch.media);
    else {
      prepared = (fromStart || pages.active) && takePrepared(payload);
      if (prepared) mainContent.replaceChildren(prepared);
      else mainContent.innerHTML = payload.contentHTML;
    }
    holdRest(fromStart && !pages.active && mainContent.children[8]);
    recordBlocks(payload.contentHTML);
    showPayload(payload, patch);
    // All of the page is changed before any of it is measured.
    if (window.__addCopyButtons) window.__addCopyButtons(mainContent, true);
    if (window.__wrapTables) window.__wrapTables(mainContent, true);
    if (window.__addHeaderAnchors) window.__addHeaderAnchors(mainContent);
    // The number of pages depends on all of the text.
    if (!patch) mdpress.forgetPhrases();
    mdpress.wrapPhrases(mainContent, fromStart && !pages.active, !!prepared);
    measureFirstScreens();
    if (patch) keepIdsApart();
    (payloads || []).forEach(function(other) { addSection(other); });
    pages.changed(!patch, patch ? null : startsOf(start), patch ? [mainContent] : undefined);
    return held;
  }

  // What the page around the text says about the section being read.
  function showPayload(payload, patch) {
    shownPayload = payload;
    document.title = payload.title;
    showMetadata(payload.metadata);
    closeChapterMenu();
    if (chapterLocation) {
      chapterLocation.querySelector('.search-jump-notice')?.remove();
      chapterLocation.querySelector('span').textContent =
        mainContent.querySelector('[data-reader-title]')?.dataset.readerTitle || payload.title;
    }
    var breadcrumbNav = document.querySelector('.page-breadcrumb');
    if (breadcrumbNav && payload.breadcrumbHTML && (!patch || patch.breadcrumbHTML !== payload.breadcrumbHTML)) {
      breadcrumbNav.innerHTML = payload.breadcrumbHTML;
    }
    setLanguageTargets(payload.languages);
  }

  // --- The sections of a chapter in two facing pages ---
  // A chapter is read on from section to section, as in a printed book, though
  // each of them is a page of the site. The others are put before and after
  // the one being read, in elements like its own. Only one of them is
  // #main-content, and the address, the menus and the outline are about that
  // one. No text moves when another takes its place.
  var beside = new Map();     // the other sections: element -> { payload, built }
  var turnedAt = 0;

  // The pages of the chapter a section belongs to, in reading order.
  var fileLists = new WeakMap();
  function chapterFiles(section) {
    var list = section.querySelector('[data-reader-sections]'), known = list && fileLists.get(list);
    if (known) return known;
    try { known = JSON.parse(list.dataset.readerSections); } catch (e) { return []; }
    fileLists.set(list, known);
    return known;
  }
  function fileOf(section) { return section.querySelector('[data-reader-chapter]')?.dataset.readerChapter; }
  function addressOf(file) { return new URL(file.split('/').map(encodeURIComponent).join('/'), siteRoot); }
  function sectionList() { return leaves ? Array.from(leaves.querySelectorAll(':scope > .content')) : []; }

  function sectionOf(file) { return sectionList().find(function(section) { return fileOf(section) === file; }); }

  // The address of a section can lead to another page by now, as after a
  // redirect to the home page. That is not the section.
  function payloadOf(file) {
    var payload = pageCache.get(pageKey(addressOf(file)));
    return payload && payload.file === file ? payload : null;
  }
  function fetchSection(file) {
    return fetchPagePayload(addressOf(file)).then(function(payload) {
      if (payload.file !== file) throw new Error('Another page is at ' + file);
      return payload;
    });
  }
  // Those of the sections that come in time, from the last one back to the
  // first that did not.
  function fetchBefore(files, time) {
    return Promise.race([Promise.all(files.map(function(file) { return fetchSection(file).catch(function() {}); })),
      new Promise(function(done) { setTimeout(done, files.length ? time : 0); })]).then(function() {
      var there = files.map(payloadOf);
      return there.slice(there.lastIndexOf(null) + 1);
    });
  }
  // The section after the one a payload has, if that is known.
  function nextFile(payload) {
    var holder = document.createElement('template');
    holder.innerHTML = payload.contentHTML;
    var files = chapterFiles(holder.content);
    return files[files.indexOf(fileOf(holder.content)) + 1];
  }

  // Ids are unique to a page of the site, not to a chapter. The section being
  // read has all of its own; another's that is the same waits for its turn.
  function restoreIds(section) {
    section.querySelectorAll('[data-held-id]').forEach(function(el) {
      el.id = el.dataset.heldId;
      delete el.dataset.heldId;
    });
  }
  function keepIdsApart() {
    restoreIds(mainContent);
    var taken = new Set(Array.from(mainContent.querySelectorAll('[id]'), function(el) { return el.id; }));
    beside.forEach(function(state, section) {
      section.querySelectorAll('[id]').forEach(function(el) {
        // A drawing refers to its own parts.
        if (!taken.has(el.id) || el.ownerSVGElement) return;
        el.dataset.heldId = el.id;
        el.removeAttribute('id');
      });
    });
  }

  // A relative address means something else once the page's own is that of
  // another folder.
  function settleAddresses(root, base, linksOnly) {
    root.querySelectorAll(linksOnly ? 'a[href]' : '[href], [src], [poster], [srcset]').forEach(function(el) {
      ['href', 'src', 'poster'].forEach(function(name) {
        var value = el.getAttribute(name);
        if (value && !/^(#|[a-z][a-z0-9+.-]*:)/i.test(value) && (el.tagName !== 'A' || name === 'href')) el.setAttribute(name, new URL(value, base).href);
      });
      if (el.srcset) el.srcset = el.srcset.split(/,\s+/).map(function(part) { return part.trim().replace(/^\S+/, function(url) { return new URL(url, base).href; }); }).join(', ');
    });
  }
  function folderOf(file) { return file.slice(0, file.lastIndexOf('/') + 1); }

  function dressSection(section, prepared) {
    if (window.__addCopyButtons) window.__addCopyButtons(section, true);
    if (window.__wrapTables) window.__wrapTables(section, true);
    if (window.__addHeaderAnchors) window.__addHeaderAnchors(section);
    section.classList.add('page-measure');
    mdpress.wrapPhrases(section, false, prepared);
    if (window.__measureBlocks) window.__measureBlocks(section);
    section.classList.remove('page-measure');
  }

  function buildSection(payload) {
    var section = document.createElement('div'), holder = document.createElement('template');
    section.className = 'content';
    if (readingPreview) section.tabIndex = -1;
    var prepared = takePrepared(payload);
    if (prepared) holder.content.append(prepared);
    else holder.innerHTML = payload.contentHTML;
    var file = fileOf(holder.content), here = folderOf(getFileFromPathname(location.pathname));
    if (chapterFiles(holder.content).some(function(other) { return folderOf(other) !== here; })) settleAddresses(holder.content, addressOf(file));
    // In a template nothing loads yet.
    holder.content.append(section);
    while (holder.content.firstChild !== section) section.append(holder.content.firstChild);
    return section;
  }

  // Puts a section in its place among those that are there. The caller has it
  // divided into pages.
  function addSection(payload, section) {
    section = section || buildSection(payload);
    var files = chapterFiles(mainContent), at = files.indexOf(fileOf(section));
    if (new Set(files.map(folderOf)).size > 1) settleAddresses(mainContent, addressOf(fileOf(mainContent)), true);
    var after = sectionList().find(function(other) { return files.indexOf(fileOf(other)) > at; });
    leaves.insertBefore(section, after || null);
    beside.set(section, { payload: payload, built: { nodes: Array.from(section.childNodes), markup: payload.contentHTML } });
    keepIdsApart();
    dressSection(section, true);
    ensureMermaid();
    return section;
  }
  function takeSection(payload) {
    settleIn(addSection(payload));
    document.dispatchEvent(new Event('mdpress-chapter'));
  }
  function settleIn(section) {
    var start = resumed && resumed.size === pages.size && resumed.all.find(function(it) { return it.file === fileOf(section); });
    pages.take(section, start);
  }

  function dropSections() {
    growth++;
    growing = false;
    tries = 0;
    owed = resumed = null;
    if (!beside.size) return;
    beside.forEach(function(state, section) { section.remove(); });
    beside.clear();
    restoreIds(mainContent);
    document.dispatchEvent(new Event('mdpress-chapter'));
  }

  // The section opened is shown at once, and the others of its chapter are
  // put around it after that, one at a time: first those that follow it, then
  // the chapter from its beginning.
  var growth = 0, growing = false, tries = 0, unavailable = new Set(), owed = null;
  function gapBefore(section) {
    var files = chapterFiles(section), at = files.indexOf(fileOf(section));
    return at > 0 && (!section.previousElementSibling || fileOf(section.previousElementSibling) !== files[at - 1]);
  }
  function gapAfter(section) {
    var files = chapterFiles(section), at = files.indexOf(fileOf(section));
    return at >= 0 && at < files.length - 1 && (!section.nextElementSibling || fileOf(section.nextElementSibling) !== files[at + 1]);
  }
  function fileAfter(section) { return gapAfter(section) ? chapterFiles(section)[chapterFiles(section).indexOf(fileOf(section)) + 1] : null; }
  function missingFile() {
    var there = sectionList(), next = fileAfter(there[there.length - 1]);
    var wanted = function(file) { return !unavailable.has(file) && !sectionOf(file); };
    return next && wanted(next) ? next : chapterFiles(mainContent).find(wanted);
  }
  function editedNow() { return !!leaves && !!leaves.querySelector('.mdpress-inline-edit, [contenteditable="true"]'); }

  // What is already here fills the free space after a short section.
  function fillPages() {
    while (pages.active && swapsPages && pages.short) {
      var there = sectionList(), next = fileAfter(there[there.length - 1]), payload = next && payloadOf(next);
      if (!payload) return;
      takeSection(payload);
    }
  }

  // A page that is hidden draws no frames.
  function oncePainted(act) {
    var late = setTimeout(act, 200);
    requestAnimationFrame(function() { clearTimeout(late); setTimeout(act); });
  }
  function growChapter() {
    if (growing) { pages.number(); return; }
    unavailable.clear();
    if (!pages.active || !swapsPages || !mainContent || !missingFile()) { pages.number(); return; }
    var turn = ++growth, stopped = function() { return turn !== growth; };
    growing = true;
    pages.number();
    var pause = function(time) { return new Promise(function(done) { setTimeout(done, time || 0); }); };
    chapterFiles(mainContent).forEach(function(file) { if (!sectionOf(file)) fetchSection(file).catch(function() {}); });
    (async function() {
      for (var file = missingFile(); file; file = missingFile()) {
        var payload = await fetchSection(file).catch(function() {});
        if (stopped()) return;
        // The others come in without it. It is asked for again later.
        if (!payload) { unavailable.add(file); continue; }
        var section = buildSection(payload);
        section.lang = payload.metadata.language || document.documentElement.lang;
        for (var more = mdpress.prepareAllPhrases(section, section.lang); more();) await pause();
        section.removeAttribute('lang');
        // An open edit keeps its surroundings, and a page that is on its way
        // may take the place of this chapter.
        while (!stopped() && (pendingNavigation || editedNow())) await pause(200);
        if (stopped()) return;
        if (!pages.active) break;
        if (sectionOf(file)) continue;
        // In steps, so that a click or key never waits for all of them.
        addSection(payload, section);
        await pause();
        if (section.isConnected && pages.active) settleIn(section);
        await pause();
        if (section.isConnected) document.dispatchEvent(new Event('mdpress-chapter'));
        await pause();
        if (stopped()) return;
      }
    })().catch(function(err) { console.warn('[mdpress] The chapter is incomplete', err); }).then(function() {
      if (stopped()) return;
      growing = false;
      pages.number();
      // A bad connection may be back soon.
      if (unavailable.size && ++tries < 4) setTimeout(function() { if (!stopped()) growChapter(); }, tries * 5000);
    });
  }

  // The reader turns past a section whose neighbor may not be there. Answers
  // whether it is now, or null while it is on its way.
  function bringSection(way, edge) {
    if (!(way < 0 ? gapBefore(edge) : gapAfter(edge))) return !!(way < 0 ? edge.previousElementSibling : edge.nextElementSibling);
    var files = chapterFiles(edge), file = files[files.indexOf(fileOf(edge)) + way];
    if (!file || !swapsPages || pendingNavigation || editedNow()) return false;
    var payload = payloadOf(file);
    if (payload) { takeSection(payload); return true; }
    var turn = owed = { way: way, section: mainContent, top: pages.top };
    fetchSection(file).catch(function() {}).then(function(payload) {
      if (owed !== turn) return;
      owed = null;
      if (turn.section !== mainContent || turn.top !== pages.top) return;
      if (payload) pages.turn(way);
      // What cannot be put in may still open by itself, if there is a server.
      else fetch(addressOf(file), { method: 'HEAD', redirect: 'manual' }).then(function() {
        if (turn.section === mainContent && turn.top === pages.top) window.location.href = addressOf(file).href;
      }).catch(function() {});
    });
    return null;
  }
  // The turn is not made if the reader does something else meanwhile.
  ['pointerdown', 'keydown'].forEach(function(type) {
    window.addEventListener(type, function() { owed = null; }, true);
  });

  // Makes another section the one being read.
  function enterSection(section) {
    var entered = beside.get(section);
    if (!entered) return null;
    beside.delete(section);
    beside.set(mainContent, { payload: shownPayload, built: built });
    mainContent.removeAttribute('id');
    section.id = 'main-content';
    mainContent = section;
    built = entered.built;
    keepIdsApart();
    showPayload(entered.payload);
    document.dispatchEvent(new Event('mdpress-section'));
    return entered.payload;
  }
  // The reader is in another section now, without having asked for a page.
  function moveTo(section, replace, top) {
    if (section === mainContent || !beside.has(section) || pendingNavigation) return false;
    var url = addressOf(fileOf(section));
    var address = publishedAddress(beside.get(section).payload, url).href;
    if (replace) history.replaceState(history.state, '', address);
    else pushVisit(address, top);
    enterSection(section);
    followSection(url);
    document.dispatchEvent(new CustomEvent('reader-page-change', { detail: { beside: true } }));
    if (typeof window.__saveRecentPage === 'function') window.__saveRecentPage();
    return true;
  }

  // A section stays the one being read while any of it is on the spread.
  var lastTop = 0, lastStart = null; // before the turn that led to another
  function noteTop() { lastTop = readingTop(); lastStart = startOfPages(); }
  function followTurn() {
    if (readingTop() !== lastTop) turnedAt = Date.now();
    var editing = mainContent && mainContent.querySelector('.mdpress-inline-edit, [contenteditable="true"]');
    if (pages.active && beside.size && !pendingNavigation && !editing && !pages.shows(mainContent)) {
      var all = sectionList(), own = all.indexOf(mainContent);
      var shown = all.filter(function(section) { return pages.shows(section); });
      if (shown.length) moveTo(all.indexOf(shown[0]) > own ? shown[0] : shown[shown.length - 1], false, lastTop);
    }
    noteTop();
    warmChapters();
  }
  window.addEventListener('online', function() { if (unavailable.size) growChapter(); });
  // What is pointed at or gets the focus is what the reader is in.
  function followPointer(e) {
    if (!pages.active || !beside.size || !(e.target instanceof Element)) return;
    var section = e.target.closest('#mdpress-leaves > .content');
    if (!section || section === mainContent) return;
    if (mdpress.sections.leaving && mdpress.sections.leaving(section, e) === false) return;
    moveTo(section, true);
    noteTop();
  }
  window.addEventListener('pointerdown', followPointer, true);
  window.addEventListener('focusin', followPointer, true);

  // The next chapter is fetched on the last pages of this one.
  function warmChapters() {
    if (!pages.active || !swapsPages) return;
    [1, -1].forEach(function(way) {
      var link = pages.nearEnd(way) && pages.link(way);
      if (link) warmPageCache(link.href);
    });
  }

  // A rebuilt book: each section takes in what changed in it.
  function refreshSections() {
    if (!pages.active) { dropSections(); return; }
    var files = chapterFiles(mainContent), own = fileOf(mainContent), turn = ++growth;
    growing = false;
    var shown = sectionList().map(fileOf), others = shown.filter(function(file) { return file !== own; });
    Promise.all(others.map(fetchSection)).catch(function() { return null; }).then(function(payloads) {
      if (turn !== growth) return;
      if (pendingNavigation || fileOf(mainContent) !== own) { growChapter(); return; }
      var changed = [];
      if (!payloads || !window.__mdpressPatchContent || shown.join() !== files.filter(function(file) { return shown.includes(file); }).join()) {
        // Sections were moved, or are gone.
        pages.keep();
        dropSections();
        (payloads || []).forEach(function(payload, i) { if (files.includes(others[i])) addSection(payload); });
        pages.changed(false, null, []);
        document.dispatchEvent(new Event('mdpress-chapter'));
        growChapter();
        return;
      }
      beside.forEach(function(state, section) {
        var payload = payloads[others.indexOf(fileOf(section))];
        // A passage opened since is saved first, which rebuilds the book again.
        if (section.querySelector('.mdpress-inline-edit [contenteditable="true"]')) return;
        if (payload.contentHTML === state.payload.contentHTML && !section.querySelector('[data-mdpress-touched], .mdpress-inline-edit')) { state.payload = payload; return; }
        if (!changed.length && pages.keep) pages.keep();
        restoreIds(section);
        window.__mdpressPatchContent(section, state.built, payload.contentHTML, '');
        state.payload = payload;
        state.built = { nodes: Array.from(section.childNodes), markup: payload.contentHTML };
        if (new Set(files.map(folderOf)).size > 1) settleAddresses(section, addressOf(fileOf(section)));
        changed.push(section);
      });
      if (changed.length) {
        changed.forEach(function(section) { dressSection(section); });
        keepIdsApart();
        ensureMermaid();
        document.dispatchEvent(new Event('mdpress-chapter'));
        pages.changed(false, null, changed);
      }
      growChapter();
    });
  }

  // For the modules that work on the text (see the events below).
  //   mdpress-section  #main-content is another element now
  //   mdpress-chapter  sections were added, removed or rebuilt
  mdpress.sections = {
    // Every section on the page, in order.
    get all() { return sectionList(); },
    of: function(node) {
      var el = node && (node.nodeType === 1 ? node : node.parentElement);
      return el ? el.closest('#mdpress-leaves > .content') : null;
    },
    file: fileOf,
    // Makes the section of a node the one being read. Answers whether it is.
    enter: function(node) {
      var section = this.of(node);
      if (section === mainContent) return true;
      if (!section || !moveTo(section, true)) return false;
      noteTop();
      return true;
    },
    // Follows a turn that an open edit held back.
    follow: function() { followTurn(); },
    // Set by the editor: answers false to keep the reader where they are.
    leaving: null
  };

  function cancelNavigation() {
    if (!pendingNavigation) return;
    pendingNavigation.abort();
    pendingNavigation = null;
    setNavigating(false);
    endRouteProgress();
  }

  // A page is published as x/ or x/index.html, whichever its canonical link
  // says. Show that address, however the link to it was written.
  function publishedAddress(payload, url) {
    var canonical = payload.metadata.tags.find(function(tag) { return tag.rel === 'canonical'; });
    if (!canonical) return url;
    var address = new URL(canonical.href);
    if (sitePath(address.pathname) !== sitePath(url.pathname)) return url;
    var shown = new URL(url);
    shown.pathname = address.pathname;
    return shown;
  }

  // Resolves to whether the reader leaves this page, and with 'place' when
  // the app takes them to a place of its own on the next.
  function leaveFor(target, askedByApp) {
    return askApp ? askApp.postMessage({ address: target.href, asked: askedByApp }) : true;
  }

  // agreed is what the app would answer if it were asked.
  // The sections of a chapter from the one its open pages began with.
  function filesFrom(start, files, at) {
    var from = start ? files.indexOf(start.all[0].file) : -1;
    return from < 0 ? [] : files.slice(from, at);
  }

  function navigateClientSide(target, fromHistory = false, askedByApp = false, agreed = false) {
    if (!mainContent) {
      window.location.href = target.url.toString();
      return Promise.resolve();
    }

    if (pendingNavigation) pendingNavigation.abort();
    var navigation = pendingNavigation = new AbortController();
    setNavigating(true);
    beginRouteProgress();

    var payload, start = null, before = [];
    var joined = function() {
      return pages.active && Array.from(beside.keys()).find(function(section) { return fileOf(section) === target.file; });
    };
    // An edit can begin while a chapter is fetched.
    if (!pageCache.has(pageKey(target.url)) || mainContent.querySelector('.mdpress-inline-edit, .mdpress-inline-hidden')) agreed = false;
    navigation.finished = fetchPagePayload(target.url, navigation.signal)
      .then(function(page) {
        payload = page;
        if (!pages.active) return;
        // A section begins the pages it is opened on. Back and Forward lead to
        // the pages that were open, which the one before it may begin.
        start = fromHistory && savedStart();
        if (joined()) return;
        var holder = document.createElement('template');
        holder.innerHTML = page.contentHTML;
        var files = chapterFiles(holder.content), at = files.indexOf(target.file), next = files[at + 1];
        // Its neighbor on the same two pages is most often here in no time.
        return Promise.all([fetchBefore(filesFrom(start, files, at), 600),
          next && !payloadOf(next) && Promise.race([fetchSection(next).catch(function() {}), new Promise(function(done) { setTimeout(done, 50); })])])
          .then(function(all) { before = all[0]; });
      })
      .then(function() { return !navigation.signal.aborted && (agreed || leaveFor(target.url, askedByApp)); })
      .then(function(leaves) {
        if (navigation.signal.aborted) return false;
        if (!leaves) {
          // Back has already changed the address of the page that stays.
          if (fromHistory) history.pushState(null, '', new URL(currentFile, siteRoot));
          return false;
        }
        // On popstate the browser already changed location. Never push a
        // duplicate entry or save the outgoing scroll under the incoming URL.
        if (fromHistory) visit = history.state.mdpressVisit;
        else pushVisit(publishedAddress(payload, target.url).href);
        // Resolve relative image and breadcrumb URLs against the new page.
        var section = joined();
        if (section) {
          enterSection(section);
          if (start) pages.changed(false, startsOf(start), []);
        }
        // A search hit without a fragment can still be at the bottom of
        // a chapter. Delayed line wrapping can move it out of view.
        else replacePageContent(payload, null, !fromHistory && !target.hash && !target.searchResult && leaves !== 'place', start, before);
        finalizeNavigation(target.url);
        if (!section) fillPages();
        return true;
      })
      .catch(function(err) {
        if (navigation.signal.aborted || askedByApp) return false;
        console.warn('[mdpress] Falling back to full navigation', err);
        window.location.href = target.url.toString();
      })
      .finally(function() {
        if (pendingNavigation !== navigation) return;
        pendingNavigation = null;
        setNavigating(false);
        endRouteProgress();
        oncePainted(growChapter);
      });
    return navigation.finished;
  }

  refreshPageContext();
  syncSidebarForCurrentFile();
  setupHeadingObserver();
  buildPageTOC();
  if (window.__addCopyButtons) window.__addCopyButtons(mainContent);
  if (window.__wrapTables) window.__wrapTables(mainContent);
  updateActiveNavigation();
  ensureMermaid();

  // Bring the active sidebar item into view once layout is final. The pass
  // above runs before the external stylesheet has necessarily applied, so
  // scrollIntoView computed positions against unstyled layout — on a deep
  // page the highlight ended up two screens below the fold with the sidebar
  // still at the top, while SPA navigation (running against settled layout)
  // scrolled correctly.
  window.addEventListener('load', function() {
    var active = sidebar && sidebar.querySelector('.nav-item.active');
    if (active) {
      lastActiveLink = null;
      active.scrollIntoView({ block: 'nearest', behavior: 'auto' });
      lastActiveLink = active;
    }
  });

  // Never swap the chapter underneath a newly opened editor. If the book
  // structure changed, the editor also needs a chance to save pending input
  // before the browser replaces the entire page.
  function editorDefersReload() {
    if (!window.__mdpressEditorActive?.()) return false;
    document.dispatchEvent(new CustomEvent('editor-preview-reload', { detail: { type: 'reload' } }));
    return true;
  }

  // around is the passage being edited, when the editor lets the page change
  // around it (see refreshAround in editor.js). Answers whether it did.
  var rebuild = 0;
  window.__mdpressLiveReload = async function(around) {
    var revision = ++rebuild;
    while (pendingNavigation) await pendingNavigation.finished;
    if (revision !== rebuild || !around && editorDefersReload()) return false;
    var prior = shownPayload;
    pageCache.clear();
    pageRequests.clear();
    var targetURL = new URL(window.location.href);
    var lifted = false;
    try {
      var payload = await fetchPagePayload(targetURL, undefined, true);
      if (around) {
        var change = await around.find(prior.contentHTML, payload.contentHTML);
        if (!change || revision !== rebuild || pendingNavigation || location.pathname !== targetURL.pathname || !around.ready()) return false;
        if (change === 'own') {
          // Only the words being written are new. They are on the page, which
          // was laid out for them as they were typed.
          if (payload.menu) replaceMenu(payload.menu);
          document.dispatchEvent(new Event('reader-book-rebuild'));
          refreshSections();
          return true;
        }
        lifted = true;
        around.lift();
      } else {
        if (revision !== rebuild || editorDefersReload()) return false;
        if (pendingNavigation || location.pathname !== targetURL.pathname) return window.__mdpressLiveReload();
      }
      pageCache.set(pageKey(location), payload);
      var savedScroll = readingTop();
      if (payload.menu) replaceMenu(payload.menu);
      document.dispatchEvent(new Event('reader-book-rebuild'));
      // A different chapter can change the index without changing this page.
      // Keep selection, notes and scroll intact. External media may have
      // changed in place; an inline edit may need to hand off pending input.
      var unchanged = prior && prior.contentHTML === payload.contentHTML;
      var media = 'img, video, audio, iframe, object, embed, [src]';
      if (unchanged && prior.title === payload.title && prior.breadcrumbHTML === payload.breadcrumbHTML &&
          !mainContent.querySelector(media + ', [data-mdpress-touched], .mdpress-inline-edit')) {
        refreshSections();
        if (around) around.put();
        return true;
      }
      // Media keep their address when their file changes in place, so an
      // unchanged page still loads its media again.
      var held = replacePageContent(payload, { media: unchanged ? media : '', breadcrumbHTML: prior && prior.breadcrumbHTML });
      // Scroll-spy must watch the headings put in.
      refreshPageContext();
      buildPageTOC();
      setupHeadingObserver();
      updateActiveNavigation();
      ensureMermaid();
      document.dispatchEvent(new Event('reader-page-change'));
      refreshSections();
      if (pages.active) {
        // It has turned to the same words.
      } else if (held && held.block && held.block.isConnected) {
        var moved = held.block.getBoundingClientRect().top - held.top;
        if (moved) window.scrollBy({ top: moved, behavior: 'instant' });
      } else {
        window.scrollTo({ top: savedScroll, behavior: 'instant' });
      }
      if (around) around.put();
      return true;
    } catch (err) {
      if (around && !lifted) return false;
      // A server that has just stopped has no page to reload. Keep this one:
      // it is refreshed on reconnecting.
      var reachable = await fetch(location.href, { method: 'HEAD' }).then(function() { return true; }, function() { return false; });
      if (!reachable || revision !== rebuild || editorDefersReload()) return false;
      if (pendingNavigation || location.pathname !== targetURL.pathname) return window.__mdpressLiveReload();
      document.dispatchEvent(new Event('editor-preview-reset'));
      location.reload();
    }
  };

  // A language link opens another edition, with its own navigation and search
  // index. Remember the choice for the book's front page, and hand over the
  // section being read: translated headings have their own ids, so the place
  // is a heading's position among headings of the same levels.
  function headingOutline() {
    var headings = Array.from(mainContent.querySelectorAll('h2[id], h3[id], h4[id]'));
    return { headings: headings, levels: headings.map(function(h) { return h.tagName[1]; }).join('') };
  }
  document.addEventListener('click', function(e) {
    var link = e.target.closest('a[data-mdpress-language]');
    if (!link || !mainContent) return;
    try {
      localStorage.setItem('mdpress-language', link.dataset.mdpressLanguage);
      if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      var path = sitePath(new URL(link.href).pathname);
      if (!decodeURI(path).endsWith('/' + currentFile)) return;
      var outline = headingOutline();
      var line = document.querySelector('.page-header').getBoundingClientRect().bottom + 48;
      var index = outline.headings.findLastIndex(function(h) { return h.getBoundingClientRect().top <= line; });
      if (pages.active) index = outline.headings.indexOf(pages.heading(outline.headings));
      if (index >= 0) sessionStorage.setItem('mdpress-language-place', JSON.stringify({ path: path, levels: outline.levels, index: index }));
    } catch (err) { /* Storage can be unavailable; the link still works. */ }
  });
  var languagePlace = null;
  (function() {
    var place;
    try {
      place = JSON.parse(sessionStorage.getItem('mdpress-language-place'));
      sessionStorage.removeItem('mdpress-language-place');
    } catch (err) { return; }
    if (!place || !mainContent || location.hash || place.path !== sitePath(location.pathname)) return;
    var outline = headingOutline();
    if (outline.levels !== place.levels) return;
    var heading = outline.headings[place.index];
    if (!heading) return;
    languagePlace = heading;
    // Text shaping and images can both move an early scroll. Re-align the
    // translated heading after layout, unless the reader has moved on.
    var pending = new AbortController();
    function stop() { pending.abort(); }
    function align() {
      if (!pending.signal.aborted && !pages.active && heading.isConnected && !location.hash) {
        heading.scrollIntoView({ block: 'start', behavior: 'instant' });
      }
    }
    ['wheel', 'pointerdown', 'touchstart', 'keydown', 'pagehide', 'popstate'].forEach(function(type) {
      window.addEventListener(type, stop, { capture: true, passive: true, signal: pending.signal });
    });
    align();
    window.addEventListener('load', function() {
      requestAnimationFrame(function() { align(); stop(); });
    }, { once: true, signal: pending.signal });
  })();

  var chapterLinks = '.sidebar-home-link, .sidebar-nav a, .page-nav a, .content a';

  document.addEventListener('mouseover', function(e) {
    var link = e.target.closest(chapterLinks);
    if (!link) return;
    warmPageCache(link.href);
  }, { passive: true });

  document.addEventListener('focusin', function(e) {
    var link = e.target.closest(chapterLinks);
    if (!link) return;
    warmPageCache(link.href);
  });

  document.addEventListener('touchstart', function(e) {
    var link = e.target.closest(chapterLinks);
    if (!link) return;
    warmPageCache(link.href);
  }, { passive: true });

  document.addEventListener('click', function(e) {
    if (e.defaultPrevented) return;
    if (e.button !== 0) return;
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;

    var link = e.target.closest(chapterLinks);
    if (!link) return;
    if (link.target && link.target !== '_self') return;
    if (link.hasAttribute('download')) return;

    if (followChapter(link)) e.preventDefault();
  });

  function followChapter(link) {
    var target = getClientNavigation(link);
    if (!target) return false;
    if (target.file === currentFile && target.hash && !hashTarget(target.hash)) return false;
    owed = null;
    expandGroupChain(link.closest?.('.nav-group'));
    if (target.file !== currentFile) {
      target.searchResult = link.classList?.contains('search-result');
      navigateClientSide(target);
    } else if (target.hash) {
      cancelNavigation();
      if (usesSidebarDrawer()) toggleSidebar(false);
      visitSection(target.hash);
      scrollToHashTarget(target.hash);
      scheduleNavigationUpdate();
    } else {
      goToChapterStart();
    }
    return true;
  }

  if (askApp) {
    // The app turns to a chapter itself when this answers false.
    window.__mdpressTurnPage = function(href, agreed) {
      var target = getClientNavigation({href: href});
      if (!target || target.file === currentFile) return false;
      return navigateClientSide(target, false, true, agreed);
    };
    // Its pages are at hand, so the chapters on either side can be ready.
    var readAhead;
    var warmNeighbors = function() {
      clearTimeout(readAhead);
      readAhead = setTimeout(function() {
        mainContent.querySelectorAll('.page-nav a').forEach(function(link) { warmPageCache(link.href); });
      }, 150);
    };
    document.addEventListener('reader-page-change', warmNeighbors);
    document.addEventListener('reader-book-rebuild', warmNeighbors);
    warmNeighbors();
    // The app has put a rebuilt book in place of the one being read.
    window.__mdpressShowRebuilt = async function() {
      if (pendingNavigation) return false;
      var address = new URL(window.location.href);
      var prior = shownPayload;
      pageCache.clear();
      pageRequests.clear();
      var payload = await fetchPagePayload(address, undefined, true).catch(function() { return null; });
      var stays = function() { return !!payload && !pendingNavigation && pageKey(location) === pageKey(address); };
      if (!stays()) return false;
      // An edit elsewhere in the book leaves this page as it is.
      if (!prior || prior.contentHTML !== payload.contentHTML || prior.title !== payload.title ||
          mainContent.querySelector('.mdpress-inline-edit, .mdpress-inline-hidden')) {
        if (!await leaveFor(address, true) || !stays()) return false;
        replacePageContent(payload, { media: '' });
        finalizeNavigation(address);
      }
      refreshSections();
      pageCache.set(pageKey(address), payload);
      document.dispatchEvent(new Event('reader-book-rebuild'));
      return true;
    };
  }

  window.__mdpressNavigate = function(href) {
    return followChapter({href: href});
  };

  window.addEventListener('popstate', function() {
    var target = getClientNavigation({href: location.href});
    if (!target) return;
    // The URL has changed, but the outgoing chapter is still on screen.
    rememberVisit();
    if (history.state?.mdpressVisit == null) {
      history.replaceState({mdpressVisit: positions.length}, '');
    }
    if (target.file === currentFile) {
      cancelNavigation();
      visit = history.state.mdpressVisit;
      var start = hasSavedScroll() && savedStart();
      if (start) pages.changed(false, startsOf(start), []);
      restoreVisit(target.hash);
      scheduleNavigationUpdate();
    } else {
      navigateClientSide(target, true);
    }
  });

  // Panel controls, text selection and input methods own their keystrokes.
  function readerOwnsKey(e) {
    return e.defaultPrevented || e.isComposing || e.keyCode === 229 || e.target.isContentEditable ||
      e.target.closest?.('input, textarea, select, #reader-panel, .reader-selection-tools');
  }

  // A browser rings the focus at the next key press, whatever the key: around
  // what the pointer has pressed, and around whatever a script gave the focus
  // to. The ring is for those who move with Tab.
  document.documentElement.setAttribute('data-pointer', '');
  document.addEventListener('pointerdown', function() { document.documentElement.setAttribute('data-pointer', ''); }, true);
  document.addEventListener('keydown', function(e) {
    if (e.key === 'Tab') document.documentElement.removeAttribute('data-pointer');
  }, true);

  // Where the page can be edited an arrow key moves the caret, and one press
  // too many must not turn the page. A published book keeps the bare arrows
  // its readers expect; the chord turns the page everywhere.
  function arrowsTurnPages() {
    return !pages.active && !readingPreview && !document.querySelector('[data-reader-chapter][data-mdpress-editable]');
  }

  document.addEventListener('keydown', function(e) {
    if (body.classList.contains('sidebar-open')) return;
    // In two pages the same keys turn a spread at a time.
    if (pages.active && !readerOwnsKey(e) && !document.querySelector('dialog[open]') && pages.key(e)) {
      e.preventDefault();
      return;
    }
    if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
      // Control+Option on a Mac and Ctrl+Alt elsewhere; the desktop app's
      // menu uses Option+Command, which a browser keeps for its own tabs.
      var chord = e.altKey && !e.shiftKey && e.ctrlKey !== e.metaKey;
      if (chord ? e.isComposing || e.keyCode === 229
        : e.ctrlKey || e.metaKey || e.altKey || e.shiftKey || !arrowsTurnPages() || readerOwnsKey(e)) return;
      var link = mainContent?.querySelector(e.key === 'ArrowLeft' ? '.page-nav a.prev' : '.page-nav a.next');
      if (!link) return;
      e.preventDefault();
      link.click();
    } else if ((e.key === '/' || (e.key === 'k' && (e.metaKey || e.ctrlKey))) && !readerOwnsKey(e)) {
      e.preventDefault();
      openSearch('');
    } else if (readingKey(e)) {
      e.preventDefault();
    } else if (!pages.active && !readerOwnsKey(e) && !e.target.closest?.('button, summary, dialog') &&
        ['Home', 'End', 'PageUp', 'PageDown', 'ArrowUp', 'ArrowDown', ' '].includes(e.key)) {
      pages.release?.();
    }
  });

  // Reading keys in the manner of Vim and less: they move the page, never
  // turn it, and stay out of the way wherever a key would be typed.
  var pendingG = 0, scrollGoal = null, scrollFrame = 0, toggleFocusReading = null;
  // Quick presses add up: each one extends the glide still under way
  // instead of restarting it from wherever the page happens to be. The
  // glide is stepped here because a browser's own smooth scroll, restarted
  // mid-flight, loses part of the distance.
  function readingScroll(delta, held) {
    pages.release?.();
    var limit = document.documentElement.scrollHeight - window.innerHeight;
    scrollGoal = Math.max(0, Math.min(limit, (scrollGoal === null ? window.scrollY : scrollGoal) + delta));
    if (held || window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      window.scrollTo({ top: scrollGoal, behavior: 'instant' });
      scrollGoal = null;
      return;
    }
    if (scrollFrame) return;
    scrollFrame = requestAnimationFrame(function glide() {
      scrollFrame = 0;
      if (scrollGoal === null) return;
      var rest = scrollGoal - window.scrollY;
      if (Math.abs(rest) < 1) {
        window.scrollTo({ top: scrollGoal, behavior: 'instant' });
        scrollGoal = null;
        return;
      }
      window.scrollTo({ top: window.scrollY + rest * 0.3 + (rest > 0 ? 1 : -1) * Math.min(1, Math.abs(rest)), behavior: 'instant' });
      scrollFrame = requestAnimationFrame(glide);
    });
  }
  // Anything else that moves the page ends the glide.
  ['wheel', 'touchstart', 'pointerdown'].forEach(function(type) {
    window.addEventListener(type, function() { scrollGoal = null; }, { passive: true });
  });
  function readingKey(e) {
    if (e.ctrlKey || e.metaKey || e.altKey || readerOwnsKey(e) || document.querySelector('dialog[open]')) return false;
    // On an editable page a key typed over a selection replaces it.
    var selection = window.getSelection();
    if (selection && !selection.isCollapsed) return false;
    var first = pendingG && Date.now() - pendingG < 700;
    pendingG = 0;
    var page = window.innerHeight;
    switch (e.key) {
    case 'j': readingScroll(72, e.repeat); return true;
    case 'k': readingScroll(-72, e.repeat); return true;
    case 'd': readingScroll(page / 2, e.repeat); return true;
    case 'u': readingScroll(-page / 2, e.repeat); return true;
    case 'G': scrollGoal = null; goTo(document.documentElement.scrollHeight); return true;
    case 'g':
      if (first) { scrollGoal = null; goTo(0); }
      else pendingG = Date.now();
      return true;
    case 'f':
      if (!toggleFocusReading || e.repeat) return false;
      toggleFocusReading();
      return true;
    case 'n': case 'N':
      return typeof window.__mdpressSearchMatch === 'function' && window.__mdpressSearchMatch(e.key === 'n' ? 1 : -1);
    }
    return false;
  }

  /* ===== Keyboard shortcut list ===== */
  // The desktop app lists its own shortcuts in its menus and on a held Command key.
  if (!readingPreview) (function() {
    var mac = /Mac|iPhone|iPad/.test(navigator.platform);
    var holdKey = mac ? 'Meta' : 'Control';
    var panel = null, held = false, timer = 0;

    function rows() {
      var chord = mac ? '\u2303 \u2325 ' : 'Ctrl Alt ';
      var list = [[__ui.search, [mac ? '\u2318 K' : 'Ctrl K', '/']]];
      [['prev', __ui.previous, '\u2190'], ['next', __ui.next, '\u2192']].forEach(function(turn) {
        if (!mainContent?.querySelector('.page-nav a.' + turn[0])) return;
        list.push([turn[1], arrowsTurnPages() ? [turn[2], chord + turn[2]] : [chord + turn[2]]]);
      });
      if (pages.active) list.push([__ui.keyTurnPage, ['\u2190', '\u2192', 'j', 'k']]);
      else list.push([__ui.keyScroll, ['j', 'k']], [__ui.keyHalfPage, ['d', 'u']]);
      list.push([__ui.keyTopBottom, ['g g', 'G']]);
      if (document.querySelector('.text-size')) list.push([__ui.textSize, mac ? ['\u2318 +', '\u2318 \u2212', '\u2318 0'] : ['Ctrl +', 'Ctrl \u2212', 'Ctrl 0']]);
      if (toggleFocusReading) list.push([__ui.focusReading, ['f']]);
      if (window.CSS && CSS.highlights && CSS.highlights.has('mdpress-search')) list.push([__ui.keyMatches, ['n', 'N']]);
      // The editor of a local preview adds the keys it owns.
      return list.concat(window.__mdpressShortcuts ? window.__mdpressShortcuts(mac) : [], [[__ui.shortcuts, ['?']]]);
    }

    function hide() {
      clearTimeout(timer);
      timer = 0;
      held = false;
      if (panel) panel.hidden = true;
    }

    function show(whileHeld) {
      if (!panel) {
        panel = document.createElement('div');
        panel.className = 'shortcut-list';
        panel.setAttribute('role', 'dialog');
        panel.setAttribute('aria-label', __ui.shortcuts);
        document.body.appendChild(panel);
      }
      panel.textContent = '';
      var title = document.createElement('h2');
      title.textContent = __ui.shortcuts;
      var list = document.createElement('dl');
      rows().forEach(function(row) {
        var name = document.createElement('dt'), keys = document.createElement('dd');
        name.textContent = row[0];
        row[1].forEach(function(key) {
          var cap = document.createElement('kbd');
          cap.textContent = key;
          keys.appendChild(cap);
        });
        list.appendChild(name);
        list.appendChild(keys);
      });
      panel.appendChild(title);
      panel.appendChild(list);
      panel.hidden = false;
      held = whileHeld;
    }

    document.addEventListener('keydown', function(e) {
      var alone = e.key === holdKey && !e.altKey && !e.shiftKey && (mac ? !e.ctrlKey : !e.metaKey);
      if (alone) {
        // Command is held for a moment on the way to every chord and click.
        if (!e.repeat && !timer && !(panel && !panel.hidden)) timer = setTimeout(function() { timer = 0; show(true); }, 700);
        return;
      }
      var open = panel && !panel.hidden;
      if (timer || held) hide();
      if (e.key === 'Escape' && open) { hide(); return; }
      if (e.key === '?' && !e.ctrlKey && !e.metaKey && !e.altKey && !readerOwnsKey(e)) {
        e.preventDefault();
        if (open && !held) hide(); else show(false);
      }
    });
    document.addEventListener('keyup', function(e) { if (e.key === holdKey && (timer || held)) hide(); });
    document.addEventListener('pointerdown', function(e) { if (!panel || !panel.contains(e.target)) hide(); }, true);
    window.addEventListener('blur', hide);
  })();

  /* ===== Toolbar tooltips ===== */
  // One quiet tooltip for the header's buttons replaces the browser's slow,
  // unstyled title bubbles. It names icon-only buttons, adds a hint where a
  // button has one, and shows the keyboard shortcut for search. It is visual
  // only: each button keeps its own aria-label for assistive technology.
  if (!readingPreview) (function() {
    var mac = /Mac|iPhone|iPad/.test(navigator.platform);
    var targets = '.page-header .header-right button, .reader-bookmark';
    var searchKbd = document.querySelector('.page-header .header-search-btn kbd');
    if (searchKbd) searchKbd.textContent = mac ? '⌘ K' : 'Ctrl K';
    var tip = null, owner = null, timer = 0, lastHidden = 0;

    function label(el) {
      // Scripts may set title again (the editor relabels its toggle); fold it
      // into the tooltip so the native bubble never doubles up.
      var title = el.getAttribute('title');
      if (title) { el.dataset.tip = title; el.removeAttribute('title'); }
      return el.dataset.tip || el.getAttribute('aria-label') || '';
    }
    function content(el) {
      // innerText skips text the layout hides, such as labels on narrow screens.
      var shown = (el.innerText || '').trim();
      var name = label(el);
      var detail = el.dataset.tipDetail || '';
      var lines = [];
      // A labelled item of the "more" menu already says what it does.
      if (shown && el.closest('.header-more-menu')) return { lines: lines, kbd: '' };
      if (!shown && name) lines.push(['mdpress-tip-name', name]);
      if (detail) lines.push(['mdpress-tip-detail', detail]);
      var kbd = el.classList.contains('header-search-btn') && !shown ? (mac ? '⌘ K' : 'Ctrl K') : '';
      return { lines: lines, kbd: kbd };
    }
    function ensure() {
      if (tip) return tip;
      tip = document.createElement('div');
      tip.className = 'mdpress-tip';
      tip.setAttribute('aria-hidden', 'true');
      document.body.appendChild(tip);
      return tip;
    }
    function place(el) {
      var r = el.getBoundingClientRect();
      var w = tip.offsetWidth, h = tip.offsetHeight, gap = 8, edge = 8;
      var below = r.bottom + gap + h <= window.innerHeight - edge;
      var x = Math.min(Math.max(r.left + r.width / 2 - w / 2, edge), window.innerWidth - w - edge);
      tip.style.left = Math.round(x) + 'px';
      tip.style.top = Math.round(below ? r.bottom + gap : r.top - gap - h) + 'px';
      tip.dataset.side = below ? 'below' : 'above';
      tip.style.setProperty('--tip-arrow', Math.round(r.left + r.width / 2 - x) + 'px');
    }
    function show(el) {
      var c = content(el);
      if (!c.lines.length) return;
      ensure().replaceChildren();
      c.lines.forEach(function(line, i) {
        var span = document.createElement('span');
        span.className = line[0];
        span.textContent = line[1];
        if (i === 0 && c.kbd) {
          var k = document.createElement('kbd');
          k.textContent = c.kbd;
          span.appendChild(k);
        }
        tip.appendChild(span);
      });
      owner = el;
      tip.classList.remove('is-visible');
      place(el);
      // Commit the start position so the fade runs from it.
      void tip.offsetWidth;
      tip.classList.add('is-visible');
    }
    function hide() {
      clearTimeout(timer);
      timer = 0;
      if (owner) lastHidden = Date.now();
      owner = null;
      if (tip) tip.classList.remove('is-visible');
    }
    function schedule(el) {
      if (el === owner) return;
      clearTimeout(timer);
      // Moving along the toolbar while a tooltip is up switches at once.
      var warm = owner || Date.now() - lastHidden < 400;
      if (owner) { owner = null; tip.classList.remove('is-visible'); }
      timer = setTimeout(function() { timer = 0; if (el.isConnected && !el.hidden) show(el); }, warm ? 0 : 380);
    }

    document.addEventListener('pointerover', function(e) {
      if (e.pointerType === 'touch') return;
      var el = e.target.closest && e.target.closest(targets);
      if (el) schedule(el);
      else if (owner || timer) hide();
    });
    document.addEventListener('pointerout', function(e) {
      var el = e.target.closest && e.target.closest(targets);
      if (el && !(e.relatedTarget && el.contains(e.relatedTarget))) hide();
    });
    document.addEventListener('focusin', function(e) {
      var el = e.target.closest && e.target.closest(targets);
      if (el && el.matches(':focus-visible')) schedule(el);
    });
    document.addEventListener('focusout', function(e) {
      if (owner && owner.contains(e.target)) hide();
    });
    document.addEventListener('pointerdown', hide, true);
    document.addEventListener('keydown', function(e) { if (e.key === 'Escape' && owner) hide(); }, true);
    window.addEventListener('scroll', hide, { passive: true });
    window.addEventListener('blur', hide);
    window.addEventListener('resize', hide);
  })();

  // Sidebar toggle management
  var sidebarClose = document.querySelector('.sidebar-close');
  var sidebarCollapsedKey = siteStorageKey('mdpress-sidebar-collapsed');

  if (!readingPreview) {
    try {
      if (window.localStorage.getItem(sidebarCollapsedKey) === '1') {
        body.classList.add('sidebar-collapsed');
      }
    } catch (e) {}
  }

  var mobileSidebar = window.matchMedia('(max-width: 768px)');
  function usesSidebarDrawer() { return !readingPreview && mobileSidebar.matches; }

  /* ===== The toolbar's "more" menu ===== */
  // The toolbar keeps the everyday tools in view. The theme, settings and
  // occasional tools such as the publish check wait behind "more"; scripts
  // that add such a tool hand it over with window.__mdpressMoreTools(button).
  var moreTools = document.querySelector('.page-header .header-more');
  var moreMenu = moreTools && moreTools.querySelector('.header-more-menu');
  if (moreMenu && !readingPreview) (function() {
    var toggle = moreTools.querySelector('.header-more-btn');
    function setOpen(open, refocus) {
      if (moreMenu.hidden === !open) return;
      moreMenu.hidden = !open;
      toggle.setAttribute('aria-expanded', String(open));
      if (open) {
        var first = moreMenu.querySelector('.theme-toggle button.active, :scope > button:not([hidden])');
        if (first && first.offsetParent) first.focus({ preventScroll: true });
      } else if (refocus) toggle.focus();
    }
    toggle.addEventListener('click', function() { setOpen(moreMenu.hidden); });
    document.addEventListener('pointerdown', function(e) {
      if (!moreTools.contains(e.target)) setOpen(false);
    }, true);
    moreTools.addEventListener('keydown', function(e) {
      if (e.key === 'Escape' && !moreMenu.hidden) {
        e.preventDefault();
        e.stopPropagation();
        setOpen(false, true);
      }
    });
    moreTools.addEventListener('focusout', function(e) {
      if (e.relatedTarget && !moreTools.contains(e.relatedTarget)) setOpen(false);
    });
    // An item closes the menu before its own handler runs, so a dialog it
    // opens returns focus to "more" rather than to a hidden item.
    moreMenu.addEventListener('click', function(e) {
      var item = e.target.closest('button');
      if (!item || item.closest('.theme-toggle, .spacing-toggle, .text-size')) return;
      toggle.focus({ preventScroll: true });
      setOpen(false);
    }, true);
    window.__mdpressMoreTools = function(button) {
      moreMenu.append(button);
      return true;
    };
  })();

  // Printing takes the chapter as it stands, but a picture below the fold may
  // not have been asked for yet, and a folded passage would print as its title.
  // The page that client-side navigation shows later has its own pictures.
  if (!readingPreview && !readingShare && mainContent) (function() {
    var button = document.getElementById('mdpress-print');
    var opened = [];
    var printing = false;
    var unprintable = null; // The page whose missing pictures were reported.
    function pictures() { return Array.from(mainContent.querySelectorAll('img')); }
    function loadPictures() {
      pictures().forEach(function(image) {
        image.loading = 'eager';
        if (image.complete && !image.naturalWidth) image.src = image.src; // Retry one that failed.
      });
    }
    window.addEventListener('beforeprint', function() {
      loadPictures();
      mainContent.querySelectorAll('details:not([open], .diagram-source)').forEach(function(details) {
        details.open = true;
        opened.push(details);
      });
    });
    window.addEventListener('afterprint', function() {
      opened.forEach(function(details) { details.open = false; });
      opened = [];
    });
    window.matchMedia('print').addEventListener('change', function(e) { if (e.matches) loadPictures(); });
    function printPage() {
      if (printing) return;
      printing = true;
      loadPictures();
      var waiting = pictures();
      Promise.all(waiting.map(function(image) { return image.decode(); })).then(function() {
        if (waiting.every(function(image) { return image.isConnected; })) window.print();
      }, function() {
        // Asked again, print what there is: a picture can be gone for good.
        if (unprintable === location.pathname) return window.print();
        unprintable = location.pathname;
        window.mdpressReader?.notify(__ui.printFailed);
      }).finally(function() { printing = false; });
    }
    if (button) {
      button.hidden = false;
      button.addEventListener('click', printPage);
    }
    document.addEventListener('keydown', function(e) {
      if (e.defaultPrevented || e.altKey || e.shiftKey || !(e.ctrlKey || e.metaKey) || e.key.toLowerCase() !== 'p' ||
          pictures().every(function(image) { return image.complete && image.naturalWidth; })) return;
      e.preventDefault();
      printPage();
    });
  })();

  function syncSidebarState() {
    if (!sidebar) return;
    var drawer = usesSidebarDrawer();
    var open = drawer && sidebar.classList.contains('open');
    var expanded = !(readingPreview && !desktopBook) && (drawer ? open :
      !body.classList.contains('sidebar-collapsed') && !document.documentElement.classList.contains('focus-reading'));
    body.classList.toggle('sidebar-open', open);
    document.querySelector('.main').inert = open;
    if (!expanded && sidebar.contains(document.activeElement)) {
      var returnFocus = readingPreview ? document.getElementById('main-content') : sidebarToggle;
      if (returnFocus) returnFocus.focus({ preventScroll: true });
    }
    sidebar.inert = !expanded || !!document.querySelector('#reader-panel[aria-modal="true"]');
    if (sidebarToggle) sidebarToggle.setAttribute('aria-expanded', String(expanded));
  }
  syncSidebarState();
  document.addEventListener('reader-modal-change', syncSidebarState);
  mobileSidebar.addEventListener('change', function() {
    if (readingPreview) return;
    // A tap can open the drawer before the change event reaches us.
    if (!usesSidebarDrawer()) sidebar?.classList.remove('open');
    syncSidebarState();
  });

  function toggleSidebar(forceState) {
    if (!sidebar || (readingPreview && !desktopBook)) return;
    if (desktopBook) {
      var expanded = typeof forceState === 'boolean' ? forceState : body.classList.contains('sidebar-collapsed');
      body.classList.toggle('sidebar-collapsed', !expanded);
      syncSidebarState();
      placeDesktopPageOutline();
      if (expanded) sidebarClose?.focus({ preventScroll: true });
      return;
    }
    var drawer = usesSidebarDrawer();
    if (drawer) {
      var open = typeof forceState === 'boolean' ? forceState : !sidebar.classList.contains('open');
      sidebar.classList.toggle('open', open);
      if (open) body.classList.remove('sidebar-collapsed');
    } else {
      var shouldCollapse = typeof forceState === 'boolean' ? forceState : !body.classList.contains('sidebar-collapsed');
      body.classList.toggle('sidebar-collapsed', shouldCollapse);
      try { window.localStorage.setItem(sidebarCollapsedKey, shouldCollapse ? '1' : '0'); } catch (e) {}
    }
    syncSidebarState();
    if (drawer && open) sidebarClose?.focus({ preventScroll: true });
  }

  if (sidebarToggle) {
    sidebarToggle.addEventListener('click', function(e) {
      e.preventDefault();
      toggleSidebar();
    });
  }

  if (sidebarClose) {
    sidebarClose.addEventListener('click', function(e) {
      e.preventDefault();
      toggleSidebar(usesSidebarDrawer() || desktopBook ? false : true);
    });
  }

  // ===== A picture on its own =====
  // A click on a picture shows it as large as the window allows. Another click
  // brings that spot closer. A linked picture follows its link.
  (function() {
    var view, shown, close, from, near = false, dragged = false;

    function build() {
      view = document.createElement('dialog');
      view.className = 'picture-view';
      view.setAttribute('aria-label', __ui.imagePreview);
      shown = document.createElement('img');
      shown.draggable = false;
      close = document.createElement('button');
      close.type = 'button';
      close.className = 'picture-close';
      close.title = __ui.close;
      close.setAttribute('aria-label', __ui.close);
      close.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18"/></svg>';
      view.append(shown, close);
      document.body.append(view);

      view.addEventListener('click', function(e) {
        // The second click of a double click on the page lands here.
        if (e.detail > 1 || dragged) { dragged = false; return; }
        if (e.target !== shown) { view.close(); return; }
        var box = shown.getBoundingClientRect();
        var x = (e.clientX - box.left) / box.width, y = (e.clientY - box.top) / box.height;
        near = !near;
        size();
        box = shown.getBoundingClientRect();
        view.scrollBy(box.left + x * box.width - e.clientX, box.top + y * box.height - e.clientY);
      });
      // A mouse has no sideways scrolling, so the picture can be dragged.
      view.addEventListener('pointerdown', function() { dragged = false; });
      view.addEventListener('pointermove', function(e) {
        if (!near || e.pointerType !== 'mouse' || e.buttons !== 1) return;
        if (Math.abs(e.movementX) + Math.abs(e.movementY) > 1) dragged = true;
        view.scrollBy(-e.movementX, -e.movementY);
      });
      // The page behind stays where it is, and its keys rest.
      view.addEventListener('wheel', function(e) { if (!near && !e.ctrlKey) e.preventDefault(); }, { passive: false });
      view.addEventListener('keydown', function(e) {
        e.stopPropagation();
        if (e.key === 'Escape') { e.preventDefault(); view.close(); }
      });
      view.addEventListener('close', function() { shown.removeAttribute('src'); });
      window.addEventListener('resize', function() { if (view.open) size(); });
      window.addEventListener('popstate', function() { view.close(); });
    }

    function size() {
      var room = window.innerWidth < 600 ? 12 : 48;
      var fit = Math.min(view.clientWidth - 2 * room, (view.clientHeight - 2 * room) * from.ratio);
      // Beyond twice its own size a photo only gets coarse; a drawing does not.
      if (!from.drawing) fit = Math.min(fit, Math.max(from.width, from.natural * 2));
      shown.style.width = Math.max(1, near ? Math.max(fit * 2.5, from.drawing ? 0 : from.natural) : fit) + 'px';
      shown.style.aspectRatio = String(from.ratio);
      view.classList.toggle('near', near);
    }

    // Ahead of the editors, which take a click on the page as well.
    document.addEventListener('click', function(e) {
      var picture = e.target;
      if (e.button || e.detail > 1 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || !picture.matches('.content img') ||
          picture.closest('a, button, summary, label, .mdpress-inline-edit, [contenteditable="true"]')) return;
      var box = picture.getBoundingClientRect();
      if (!box.width || !box.height || window.getSelection()?.isCollapsed === false) return;
      e.preventDefault();
      if (!view) build();
      var address = picture.currentSrc || picture.src;
      from = { ratio: box.width / box.height, width: box.width, natural: picture.naturalWidth,
               drawing: /^data:image\/svg|\.svg(?:[?#]|$)/i.test(address) };
      near = false;
      shown.src = address;
      shown.alt = picture.alt;
      view.showModal();
      size();
      if (matchMedia('(prefers-reduced-motion: reduce)').matches) return;
      var to = shown.getBoundingClientRect();
      shown.animate([{ transform: 'translate(' + (box.left + box.width / 2 - to.left - to.width / 2) + 'px,' +
        (box.top + box.height / 2 - to.top - to.height / 2) + 'px) scale(' + box.width / to.width + ')' }, { transform: 'none' }],
        { duration: 180, easing: 'ease-out' });
    }, true);
  })();

  // Escape dismisses only the frontmost control. The contents beside the text
  // are not one: Escape also clears the marks of a search, and closing them
  // moved the whole page.
  document.addEventListener('keydown', function(e) {
    if (e.key === 'Escape' && sidebar) {
      if (readerOwnsKey(e) || document.querySelector('dialog[open], #reader-panel:not([hidden])')) return;
      if (desktopBook) {
        if (sidebar.contains(document.activeElement)) toggleSidebar(false);
      } else if (usesSidebarDrawer()) {
        if (sidebar.classList.contains('open')) toggleSidebar(false);
      }
    }
  });

  document.addEventListener('click', function(e) {
    if (usesSidebarDrawer() && sidebar && sidebar.classList.contains('open') && !sidebar.contains(e.target) &&
        sidebarToggle && !sidebarToggle.contains(e.target)) {
      toggleSidebar(false);
    }
  });

  if (desktopBook && sidebar) {
    sidebar.addEventListener('click', function(e) {
      if (e.metaKey || e.ctrlKey || e.altKey || e.shiftKey) return;
      var link = e.target.closest('.sidebar-nav a[data-file]');
      if (!link || link.getAttribute('data-file') !== navFile) return;
      if (link.matches('.nav-chapter')) {
        e.preventDefault();
        e.stopPropagation();
        goToChapterStart();
      }
    }, true);
  }

  // Sidebar resize by dragging
  (function() {
    var handle = sidebar?.querySelector('.sidebar-resize-handle');
    var mainEl = document.querySelector('.main');
    if (readingPreview || !handle || !sidebar || !mainEl) return;
    var sidebarWidthKey = siteStorageKey('mdpress-sidebar-width');
    var minW = 200, maxW = Math.floor(window.innerWidth * 0.5);

    // Restore saved width. 0 is the width that the sidebar has by itself.
    var shown = 0;
    function show(w) {
      shown = w;
      sidebar.style.width = w ? w + 'px' : '';
      document.documentElement.style.setProperty('--sidebar-width', (w || 280) + 'px');
    }
    var saved = sharedChoice('mdpress-sidebar-width'), shared = saved !== null;
    try { if (!shared) saved = localStorage.getItem(sidebarWidthKey); } catch (e) {}
    var w = parseInt(saved, 10);
    if (w >= minW && w <= maxW) show(w);
    if (w && !shared) shareChoice('mdpress-sidebar-width', w);
    takeChoice['mdpress-sidebar-width'] = function(value) {
      var w = parseInt(value, 10);
      maxW = Math.floor(window.innerWidth * 0.5);
      return w !== shown && (w === 0 || w >= minW && w <= maxW) && function() { show(w); };
    };

    var startX, startW;
    function onMouseMove(e) {
      var newW = Math.min(maxW, Math.max(minW, startW + (e.clientX - startX)));
      sidebar.style.width = newW + 'px';
      document.documentElement.style.setProperty('--sidebar-width', newW + 'px');
    }
    function onMouseUp() {
      document.removeEventListener('mousemove', onMouseMove);
      document.removeEventListener('mouseup', onMouseUp);
      handle.classList.remove('active');
      document.body.classList.remove('sidebar-resizing');
      var finalW = parseInt(sidebar.style.width, 10);
      if (!finalW) return;
      shown = finalW;
      try { localStorage.setItem(sidebarWidthKey, finalW); } catch (e) {}
      shareChoice('mdpress-sidebar-width', finalW);
    }
    handle.addEventListener('mousedown', function(e) {
      e.preventDefault();
      startX = e.clientX;
      startW = sidebar.getBoundingClientRect().width;
      maxW = Math.floor(window.innerWidth * 0.5);
      handle.classList.add('active');
      document.body.classList.add('sidebar-resizing');
      document.addEventListener('mousemove', onMouseMove);
      document.addEventListener('mouseup', onMouseUp);
    });
    // Double-click to reset width
    handle.addEventListener('dblclick', function() {
      show(0);
      try { localStorage.removeItem(sidebarWidthKey); } catch (e) {}
      shareChoice('mdpress-sidebar-width', 0);
    });
  })();

  /* ===== Full-Text Search ===== */
  (function() {
    var overlay = document.querySelector('dialog.search-inline');
    var modalInput = overlay.querySelector('.search-input');
    var resultsBox = overlay.querySelector('.search-results');
    var searchStatus = overlay.querySelector('.search-status');
    var recentPagesKey = siteStorageKey('mdpress-recent-pages');
    var searchJumpKey = siteStorageKey('mdpress-search-jump');
    var searchIndexRequest = null;
    var readyIndex = null; // The whole index, once it has arrived.
    var resultChosen = false; // The reader is already picking a result.
    var openFirst = false; // Return was pressed before the results were there.
    var indexFailed = false;
    var activeIdx = -1;
    var searchFrame;

    // A heading record ships as a pointer into its page's record (i), its
    // fragment (h) and the [o, e) range of its snippet in the page text, so
    // the index does not repeat page text once per heading. Rebuild the full
    // record once, so the search below sees exactly what it always has.
    function expandSearchIndex(data) {
      if (!Array.isArray(data)) return [];
      for (var n = 0; n < data.length; n++) {
        var rec = data[n];
        if (typeof rec.i === 'number' && data[rec.i]) {
          var page = data[rec.i];
          rec.f = (page.f || '') + '#' + (rec.h || '');
          rec.p = [page.p, page.n ? page.n + ' ' + page.t : page.t].filter(Boolean).join(' › ');
          rec.x = rec.e ? (page.x || '').slice(rec.o || 0, rec.e) : (rec.t || '');
        }
        if (typeof rec.x !== 'string') rec.x = '';
      }
      return data;
    }

    function loadOfflineIndex() {
      return new Promise(function(resolve, reject) {
        var script = document.createElement('script');
        script.src = resolveSiteHref('search-index.js');
        script.onload = function() {
          script.remove();
          var data = window.__mdpressOfflineSearchIndex;
          delete window.__mdpressOfflineSearchIndex;
          if (Array.isArray(data)) resolve(data);
          else reject(new Error('Missing offline search index'));
        };
        script.onerror = function() {
          script.remove();
          reject(new Error('Could not load search-index.js'));
        };
        document.head.appendChild(script);
      });
    }

    function loadIndex() {
      // Opening the search box and typing can overlap. Share the request, even
      // on failure, so each keystroke doesn't reload the same index.
      if (searchIndexRequest) return searchIndexRequest;
      var request = desktopIndex ? desktopIndex.postMessage(null).then(JSON.parse)
        : localPreview ? loadOfflineIndex()
        : fetch(resolveSiteHref('search-index.json'), { signal: AbortSignal.timeout?.(15000) }).then(function(r) {
          if (!r.ok) throw new Error('HTTP ' + r.status);
          return r.json();
        });
      indexFailed = false;
      var shared = request.then(function(data) {
        var index = expandSearchIndex(data);
        if (searchIndexRequest === shared) readyIndex = index;
        return index;
      }).catch(function(err) {
        if (searchIndexRequest === shared) indexFailed = true;
        console.warn('[mdpress] Failed to load search index:', err);
        throw err;
      });
      searchIndexRequest = shared;
      return searchIndexRequest;
    }

    window.__loadSearchIndex = loadIndex;
    document.addEventListener('reader-book-rebuild', function() {
      searchIndexRequest = readyIndex = null;
      if (overlay.open) scheduleSearch();
    });

    function updateSearchStatus(count) {
      if (!searchStatus) return;
      if (typeof count === 'string') {
        searchStatus.textContent = count;
        return;
      }
      if (count < 0) {
        searchStatus.textContent = '';
        return;
      }
      searchStatus.textContent = count === 1 ? __ui.searchResultsOne : __ui.searchResults.replace('%d', String(count));
    }

    function getRecentPages() {
      try {
        var raw = window.localStorage.getItem(recentPagesKey);
        if (!raw) return [];
        var parsed = JSON.parse(raw);
        return Array.isArray(parsed) ? parsed : [];
      } catch (e) {
        return [];
      }
    }

    function saveRecentPage() {
      if (readingShare) return;
      try {
        var titleNode = mainContent?.querySelector('.chapter-title, h1')?.cloneNode(true);
        titleNode?.querySelector('.header-anchor')?.remove();
        var title = titleNode ? titleNode.textContent.trim() : (document.title || '').replace(/\s+-\s+.*$/, '');
        var href = getFileFromPathname(window.location.pathname);
        if (href === 'index.html') return;
        var path = Array.from(document.querySelectorAll('.page-breadcrumb a')).slice(0, -1).map(function(node) { return node.textContent.trim(); }).join(' > ');
        if (!title || !href) return;
        var recent = getRecentPages().filter(function(item) { return item && item.href !== href; });
        recent.unshift({ title: title, href: href, path: path });
        window.localStorage.setItem(recentPagesKey, JSON.stringify(recent.slice(0, 5)));
      } catch (e) {}
    }

    // Paint the words searched for on the page a result led to, and bring the
    // first one in the chosen section into view. Highlights are painted over
    // live ranges, so the page's own markup stays as the editor expects it.
    var searchMatches = [], searchMatch = -1, searchQuery, searchStart;
    searchHistory = {
      save: function(target) {
        if (target === searchMatches[searchMatch]) return { query: searchQuery, start: searchStart, index: searchMatch };
      },
      restore: function(jump) {
        var start = jump.start ? document.getElementById(jump.start) : mainContent;
        return start && mainContent.contains(start) && markSearchMatches(jump.query, mainContent, start, jump.index);
      }
    };
    function clearSearchMatches() {
      if (searchMatch >= 0) pages.release?.(searchMatches[searchMatch]);
      searchMatches = [];
      searchMatch = -1;
      if (window.CSS && CSS.highlights) {
        CSS.highlights.delete('mdpress-search');
        CSS.highlights.delete('mdpress-search-current');
      }
    }
    // n and N walk the matches, as in a pager.
    function showSearchMatch(index, scroll, atOnce) {
      var range = searchMatches[index];
      if (!range) return;
      mdpress.reveal(range.startContainer);
      searchMatch = index;
      CSS.highlights.set('mdpress-search-current', new Highlight(range));
      if (scroll && pages.show(range, true)) return;
      var box = range.getBoundingClientRect();
      // The box of a word can be taller than its line, which is still in full view.
      var top = document.querySelector('.page-header')?.getBoundingClientRect().bottom || 0;
      if (scroll && box.height && (box.bottom > window.innerHeight - 24 || box.top + box.height / 4 < top)) {
        var way = box.top - window.innerHeight * 0.35;
        window.scrollBy({ top: way, behavior: atOnce ? 'instant' : scrollMotion(way) });
      }
    }
    window.__mdpressSearchMatch = function(step) {
      searchMatches = searchMatches.filter(function(range) { return range.startContainer.isConnected && !range.collapsed; });
      if (!searchMatches.length) return false;
      showSearchMatch((Math.max(searchMatch, step > 0 ? -1 : 0) + step + searchMatches.length) % searchMatches.length, true);
      return true;
    };
    // Lowercasing can expand a letter (İ becomes i and a combining dot).
    // Only then map the first and last UTF-16 units back to the original.
    function searchOffsets(text, lower) {
      if (text.length === lower.length) return null;
      var offsets = [], start = 0;
      for (var letter of text) {
        var length = letter.toLowerCase().length;
        for (var i = 0; i < length; i++) offsets.push(start + Math.min(i, letter.length - 1));
        start += letter.length;
      }
      return offsets;
    }
    function markSearchMatches(query, content, target, index) {
      clearSearchMatches();
      if (!window.CSS || !CSS.highlights || typeof Highlight !== 'function') return;
      showRest();
      // Use the same phrases as the index. Quotes delimit a phrase and
      // are not part of the text to find on the page.
      var terms = query.literal ? [query.literal.toLowerCase()] :
        parseSearchTerms(query.toLowerCase()).map(function(term) { return term.text; });
      if (terms.length > 1) terms.unshift(terms.join(' '));
      var ranges = [], limit = 400, foundAtTarget = false;
      var runs = mdpress.textRuns(content, function(node) {
        return node.parentElement.closest('.mdpress-inline-edit,.page-nav,.build-meta')
          ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT;
      });
      // Start at the selected heading so earlier matches cannot exhaust
      // the limit. Wrap once to fill any remaining slots in n/N order.
      var start = 0;
      while (start < runs.length &&
          (target.compareDocumentPosition(runs[start].nodes[0].node) & Node.DOCUMENT_POSITION_PRECEDING)) start++;
      for (var offset = 0; offset < runs.length && ranges.length < limit; offset++) {
        var r = (start + offset) % runs.length, text = runs[r].text.toLowerCase();
        var positions = searchOffsets(runs[r].text, text);
        for (var i = 0; i < terms.length; i++) {
          for (var at = text.indexOf(terms[i]); at >= 0 && ranges.length < limit; at = text.indexOf(terms[i], at + terms[i].length)) {
            var end = at + terms[i].length;
            ranges.push(mdpress.runRange(runs[r], positions ? positions[at] : at, positions ? positions[end - 1] + 1 : end));
            if (r >= start) foundAtTarget = true;
          }
          if (i === 0 && ranges.length && terms.length > 1 && text.indexOf(terms[0]) >= 0) break; // the whole phrase covers its words
        }
      }
      if (!ranges.length) return;
      var highlight = new Highlight();
      ranges.forEach(function(range) { highlight.add(range); });
      CSS.highlights.set('mdpress-search', highlight);
      searchMatches = ranges;
      searchQuery = query;
      searchStart = target.id;
      if (index !== undefined) {
        if (!ranges[index]) return false;
        showSearchMatch(index, true, true);
        return true;
      }
      // The jump lands on the section's heading. When the match sits further
      // down than the screen shows, go to the match itself, in the same step.
      if (!foundAtTarget) return;
      if (!pages.active && location.hash) target.scrollIntoView({ behavior: 'instant', block: 'start' });
      showSearchMatch(0, true, true);
      return true;
    }
    document.addEventListener('reader-page-change', function(e) { if (!e.detail?.beside) clearSearchMatches(); });
    document.addEventListener('keydown', function(e) { if (e.key === 'Escape') clearSearchMatches(); });

    function showSearchJumpNotice() {
      if (readingShare) return;
      try {
        var raw = sessionStorage.getItem(searchJumpKey);
        if (!raw) return;
        sessionStorage.removeItem(searchJumpKey);
        var query = JSON.parse(raw);
        if (!query) return;
        var content = mainContent;
        if (!content) return;
        var target = location.hash ? hashTarget(location.hash) : content;
        if (!target) return;
        // Let the next Tab continue from the section the reader selected. The
        // focus turns two pages to its heading, so the match comes after it.
        if (document.activeElement === document.body || document.activeElement === headerSearchBtn) {
          if (!target.hasAttribute('tabindex')) target.tabIndex = -1;
          target.focus({ preventScroll: true });
        }
        // A path-only result, for example, may not occur in the chapter.
        if (!markSearchMatches(query, content, target)) return;
        var notice = document.createElement('span');
        notice.className = 'search-jump-notice';
        notice.textContent = __ui.searchMatched.replace('%s', query.literal || query);
        notice.setAttribute('role', 'status');
        var host = chapterLocation?.getClientRects().length ? chapterLocation : document.querySelector('.page-breadcrumb');
        if (host) {
          host.querySelector('.search-jump-notice')?.remove();
          host.appendChild(notice);
        }
        setTimeout(function() { notice.remove(); }, 2400);
      } catch (e) {}
    }

    function renderRecentPages() {
      resultsBox.inert = false;
      if (readingShare) {
        var prompt = document.createElement('div');
        prompt.className = 'search-empty';
        prompt.textContent = __ui.searchPlaceholder;
        resultsBox.replaceChildren(prompt);
        searchStatus.textContent = '';
        activeIdx = -1;
        return;
      }
      var recent = getRecentPages();
      if (!recent.length) {
        resultsBox.innerHTML = '<div class="search-empty">' + __ui.recentEmpty + '</div>';
        updateSearchStatus(__ui.recentPages);
        activeIdx = -1;
        return;
      }
      var html = '';
      for (var i = 0; i < recent.length; i++) {
        var item = recent[i];
        html += '<a class="search-result" href="' + escapeHTML(resolveSiteHref(item.href)) + '">';
        if (item.path) html += '<div class="search-result-path">' + escapeHTML(item.path) + '</div>';
        html += '<div class="search-result-title">' + escapeHTML(item.title) + '</div>';
        html += '</a>';
      }
      resultsBox.innerHTML = html;
      activeIdx = 0;
      updateActive(resultsBox.querySelectorAll('.search-result'));
      updateSearchStatus(__ui.recentPages);
    }

    // Header search button opens modal
    var headerSearchBtn = document.querySelector('.header-search-btn');
    if (headerSearchBtn) {
      headerSearchBtn.addEventListener('click', function() {
        openSearch('');
      });
    }

    window.openSearch = function(initialQuery) {
      if (!overlay.open) {
        // A new search can recover from a transient outage without reloading the book.
        if (indexFailed) searchIndexRequest = null;
        overlay.showModal();
      }
      modalInput.value = initialQuery || '';
      activeIdx = -1;
      loadIndex().catch(function() {});
      if (initialQuery) {
        doSearch();
      } else {
        renderRecentPages();
      }
      modalInput.focus({ preventScroll: true });
    };

    function closeSearch() {
      overlay.close();
      activeIdx = -1;
    }

    if (readingPreview) {
      window.__mdpressFindInBook = function(toggle) {
        if (!overlay.open) window.openSearch('');
        else if (toggle) closeSearch();
        else modalInput.focus();
      };
    }

    overlay.addEventListener('close', function() { openFirst = false; });
    overlay.addEventListener('click', function(e) {
      const rect = overlay.getBoundingClientRect();
      if (e.target === overlay && (e.clientX < rect.left || e.clientX > rect.right)) closeSearch();
    });

    overlay.querySelector('.search-esc').addEventListener('click', closeSearch);
    overlay.addEventListener('keydown', function(e) {
      // Keep chapter navigation shortcuts outside the search dialog.
      e.stopPropagation();
      if (e.isComposing || e.keyCode === 229) return;
      if (e.key === 'Escape') {
        e.preventDefault();
        closeSearch();
      }
      if (e.key === 'Tab') {
        const last = (!resultsBox.inert && resultsBox.querySelector('.search-result:last-child')) || overlay.querySelector('.search-esc');
        if ((e.shiftKey && e.target === modalInput) || (!e.shiftKey && e.target === last)) {
          e.preventDefault();
          (e.shiftKey ? last : modalInput).focus();
        }
      }
    });

    modalInput.addEventListener('keydown', function(e) {
      if (e.isComposing || e.keyCode === 229) return;
      if (e.key === 'Enter' && activeIdx < 0 && resultsBox.inert) {
        e.preventDefault();
        openFirst = true;
      }
      if (activeIdx < 0) return;
      var items = resultsBox.querySelectorAll('.search-result');
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') resultChosen = true;
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        activeIdx = Math.min(activeIdx + 1, items.length - 1);
        updateActive(items);
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        activeIdx = Math.max(activeIdx - 1, 0);
        updateActive(items);
      } else if (e.key === 'Enter' && activeIdx >= 0 && items[activeIdx]) {
        e.preventDefault();
        items[activeIdx].click();
      }
    });

    function updateActive(items) {
      for (var i = 0; i < items.length; i++) {
        items[i].classList.toggle('search-active', i === activeIdx);
        if (i === activeIdx) items[i].setAttribute('aria-current', 'true');
        else items[i].removeAttribute('aria-current');
      }
      if (items[activeIdx]) items[activeIdx].scrollIntoView({ block: 'nearest' });
    }

    function scheduleSearch(event) {
      // Do not let a click select a previous partial query while the
      // next frame or the index is pending.
      resultsBox.inert = true;
      cancelAnimationFrame(searchFrame);
      activeIdx = -1;
      openFirst = false;
      if (!event?.isComposing) searchFrame = requestAnimationFrame(doSearch);
    }
    modalInput.addEventListener('input', scheduleSearch);
    modalInput.addEventListener('compositionend', scheduleSearch);

    var escapeHTML = mdpress.escapeHTML;

    // parseSearchTerms splits a raw query into the terms that must all match.
    // A double-quoted run stays whole, so the exact-phrase syntax the manual
    // documents narrows a search instead of killing it: the quote characters
    // used to survive into the indexOf, so a quoted word searched for a literal
    // string with the quote characters in it that no page can contain. Stray
    // quotes are dropped rather than left to poison the term.
    function parseSearchTerms(raw) {
      var terms = [];
      raw = raw.replace(/[“”]/g, '"');
      var re = /"([^"]*)"|(\S+)/g;
      var m;
      while ((m = re.exec(raw)) !== null) {
        var t = (m[1] !== undefined ? m[1] : m[2]).replace(/"/g, '').trim().replace(/\s+/g, ' ');
        if (t) terms.push({ text: t });
      }
      return terms;
    }

    function buildSnippet(text, query, terms) {
      var lower = text.toLowerCase();
      // Prefer the whole query, but fall back to the first term that is really
      // there. A multi-word or CJK match whose words sit apart in the text used
      // to render with no snippet and nothing highlighted.
      var needle = query.toLowerCase();
      var idx = lower.indexOf(needle);
      for (var n = 0; idx < 0 && terms && n < terms.length; n++) {
        needle = terms[n].text;
        idx = lower.indexOf(needle);
      }
      if (idx < 0) return '';
      var positions = searchOffsets(text, lower);
      if (positions) {
        needle = text.slice(positions[idx], positions[idx + needle.length - 1] + 1);
        idx = positions[idx];
      }
      var start = Math.max(0, idx - 40);
      var end = Math.min(text.length, idx + needle.length + 80);
      var snippet = (start > 0 ? '\u2026' : '') + text.slice(start, end) + (end < text.length ? '\u2026' : '');
      return mdpress.highlightText(snippet, needle);
    }

    function doSearch() {
      if (!overlay.open) return;
      var query = modalInput.value.trim();
      if (!query) {
        renderRecentPages();
        return;
      }
      var request = loadIndex();
      var wasReady = readyIndex !== null;
      function stillCurrent() {
        return overlay.open && request === searchIndexRequest && query === modalInput.value.trim();
      }
      if (wasReady) return renderMatches(readyIndex, false);
      // The menu's titles answer at once while the index is on its way.
      resultChosen = false;
      function renderTitles() {
        renderMatches(Array.from(document.querySelectorAll('.sidebar-nav a.nav-chapter[data-file]'), function(link) {
          var number = link.dataset.number || '';
          return { t: link.textContent.slice(number.length).trim(), n: number, f: link.dataset.file, x: '' };
        }), true);
      }
      renderTitles();
      if (resultsBox.inert && sidebarNav?.querySelector('[data-lazy]')) {
        loadSidebarContents().then(function() {
          if (!stillCurrent() || readyIndex || sidebarNav.querySelector('[data-lazy]')) return;
          renderTitles();
          if (indexFailed) unavailable();
        });
      }
      request.then(function(index) {
        if (stillCurrent()) renderMatches(index, false);
      }, unavailable);

      function unavailable() {
        if (!stillCurrent()) return;
        if (!resultsBox.querySelector('.search-result')) {
          resultsBox.innerHTML = '<div class="search-empty">' + __ui.searchUnavailable + '</div>';
        }
        resultsBox.inert = false;
        updateSearchStatus(__ui.searchUnavailable);
      }

      function renderMatches(index, pending) {
        var qLower = query.toLowerCase();
        // Split into terms and require all of them. A single indexOf on the
        // whole query meant any multi-word search ("plugin hooks") returned
        // nothing, because the words never appear adjacent.
        var terms = parseSearchTerms(qLower);
        if (!terms.length) terms = [{ text: qLower }];
        var variants = mdpress.searchVariants(query);
        function matchQuality(haystack) {
          if (!haystack) return 0;
          var h = haystack.toLowerCase();
          for (var t = 0; t < terms.length; t++) {
            if (!h.includes(terms[t].text)) return variants.nearby(haystack) ? 1 : 0;
          }
          return 2;
        }
        // Within each match quality, prefer titles, paths, then sections.
        // Keep the first 20 per score in book order, but count every match.
        var exact = terms.map(function(term) { return term.text; }).join(' ');
        var ranked = Array.from({ length: 19 }, function() { return []; });
        var totalMatches = 0;
        function rank(entry, sectionQuality) {
          var printed = entry.n ? entry.n + ' ' + entry.t : entry.t;
          var variant = entry.h ? '' : variants.chapter(entry.t, printed);
          var title = variant ? 2 : matchQuality(printed);
          // A heading's path is its chapter title. Matching on that path
          // would repeat every heading for a single chapter hit.
          var path = entry.h ? 0 : matchQuality(entry.p);
          var body = Math.max(title, path, sectionQuality) < 2 ? matchQuality(entry.x) : 0;
          if (body <= sectionQuality) body = 0;
          var best = Math.max(title, path, body);
          if (!best) return 0;
          totalMatches++;
          var titleMatch = title === best;
          var pathMatch = path === best;
          var score = (best === 2 ? 8 : 0) + (titleMatch ? 4 : 0) + (pathMatch ? 2 : 0) + (entry.h ? 1 : 0);
          // A chapter named exactly like the query takes precedence even
          // over a section of another chapter with the very same name.
          if (variant) score = 16;
          else if (titleMatch && [entry.t, printed].some(function(name) {
            return name.trim().replace(/\s+/g, ' ').toLowerCase() === exact;
          })) score = entry.h ? 17 : 18;
          var group = ranked[18 - score];
          if (group.length < 20) {
            if (best === 1) variant = variants.nearby(titleMatch ? printed : pathMatch ? entry.p : entry.x);
            group.push({ entry: entry, titleMatch: titleMatch, pathMatch: pathMatch, literal: variant });
          }
          return best;
        }
        // A page is followed by its headings. Prefer a direct link to the
        // passage, keeping a page hit when the terms span several sections.
        for (var i = 0; i < index.length; i++) {
          var page = i;
          var sectionQuality = 0;
          while (index[i + 1]?.i === page) {
            sectionQuality = Math.max(sectionQuality, rank(index[++i], 0));
          }
          rank(index[page], sectionQuality);
        }
        var matches = ranked.flat().slice(0, 20);
        resultsBox.inert = false;
        // Titles the reader is already choosing from stay where they are, and
        // the matches in the text follow them.
        var keepTitles = !pending && !wasReady && activeIdx >= 0 && (resultChosen ||
          resultsBox.contains(document.activeElement) || resultsBox.querySelector('.search-result:hover') !== null);
        updateSearchStatus(pending ? __ui.searchPending : totalMatches);
        // A branch that has not loaded yet can contain the exact title.
        // Only an exact chapter (the highest rank) is safe to open now.
        if (pending && (!matches.length || (!ranked[0].length && sidebarNav?.querySelector('[data-lazy]')))) {
          resultsBox.inert = true;
          resultsBox.replaceChildren();
          activeIdx = -1;
          return;
        }
        if (keepTitles) {
          var shown = new Set(Array.from(resultsBox.querySelectorAll('.search-result'), function(link) { return link.href; }));
          matches = matches.filter(function(match) { return !shown.has(resolveSiteHref(match.entry.f)); });
          if (!matches.length) return;
        } else if (!pending && searchStatus && totalMatches > matches.length) {
          searchStatus.textContent = '1–' + matches.length + ' / ' + searchStatus.textContent;
        }

        if (matches.length === 0) {
          resultsBox.innerHTML = '<div class="search-empty">' + (__ui.noResults + ' ').replace('\uff1a ', '\uff1a') +
            '\u201c' + escapeHTML(query) + '\u201d<br>' + __ui.noResultsHint + '</div>';
          activeIdx = -1;
          return;
        }

        var html = '';
        for (var j = 0; j < matches.length; j++) {
          var m = matches[j];
          var hit = m.entry;
          var badges = [];
          if (m.titleMatch) badges.push(__ui.searchMatchTitle);
          if (m.pathMatch) badges.push(__ui.searchMatchPath);
          if (!m.titleMatch && !m.pathMatch) badges.push(__ui.searchMatchText);
          if (m.literal) badges.push(__ui.searchApproximate);
          var literal = m.literal ? ' data-literal="' + escapeHTML(m.literal) + '"' : '';
          html += '<a class="search-result" href="' + escapeHTML(resolveSiteHref(hit.f)) + '"' + literal + '>';
          html += '<div class="search-result-title">' + escapeHTML(hit.n ? hit.n + ' ' + hit.t : hit.t) + '</div>';
          if (badges.length) {
            html += '<div class="search-result-meta">';
            for (var k = 0; k < badges.length; k++) {
              html += '<span class="search-badge">' + escapeHTML(badges[k]) + '</span>';
            }
            html += '</div>';
          }
          if (hit.p && (hit.h || hit.p !== hit.t)) html += '<div class="search-result-path">' + escapeHTML(hit.p) + '</div>';
          var text = hit.x.startsWith(hit.t + '\n') || hit.x.startsWith(hit.t + ' ') ? hit.x.slice(hit.t.length + 1) : hit.x;
          var snippet = m.literal ? buildSnippet(text, m.literal) : buildSnippet(text, query, terms);
          if (snippet) html += '<div class="search-result-snippet">' + snippet + '</div>';
          html += '</a>';
        }
        if (keepTitles) {
          resultsBox.insertAdjacentHTML('beforeend', html);
          return;
        }
        resultsBox.innerHTML = html;
        activeIdx = 0;
        updateActive(resultsBox.querySelectorAll('.search-result'));
        if (openFirst) resultsBox.querySelector('.search-result').click();
      }
    }

    saveRecentPage();
    window.__saveRecentPage = saveRecentPage;
    window.__showSearchJumpNotice = showSearchJumpNotice;
    showSearchJumpNotice();

    resultsBox.addEventListener('pointerdown', function() { resultChosen = true; });
    // Click result → navigate via SPA
    resultsBox.addEventListener('click', function(e) {
      var link = e.target.closest('.search-result');
      if (!link || readingShare || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      e.preventDefault();
      closeSearch();
      if (headerSearchBtn) headerSearchBtn.focus({ preventScroll: true });
      var href = link.getAttribute('href');
      // A same-page result without an anchor can still move many screens.
      // Cross-page and fragment jumps already add a visit in followChapter.
      var target = getClientNavigation(link);
      if (managesHistory && target?.file === currentFile && !target.hash && !location.hash) pushVisit(location.href);
      try {
        var literal = link.dataset.literal;
        sessionStorage.setItem(searchJumpKey, JSON.stringify(literal ? { literal: literal } : modalInput.value.trim()));
      } catch (e) {}
      if (!followChapter(link)) location.href = href;
      else if (new URL(link.href).pathname === location.pathname) showSearchJumpNotice();
    });

  })();

  /* ===== Sticky Header Height ===== */
  (function() {
    /* Anchor targets scroll to scroll-margin-top, which has to match the real
       header height. On a phone the breadcrumb wraps and the header grows well
       past its 64px design height, dropping every anchor jump behind it. */
    var header = document.querySelector('.page-header');
    if (!header) return;
    function measure() {
      var h = Math.round(header.getBoundingClientRect().height);
      if (h > 0) {
        document.documentElement.style.setProperty('--header-h', h + 'px');
      }
    }
    measure();
    if (window.ResizeObserver) {
      new ResizeObserver(measure).observe(header);
    } else {
      window.addEventListener('resize', measure);
    }
    window.addEventListener('load', measure);
  })();

  /* ===== Line Length ===== */
  (function() {
    /* Some Macs have a system font whose ideographs are wider than 1em, which
       no CSS unit tells. There a full line needs a wider column. The ruler has 48 characters. */
    var root = document.documentElement;
    if (!window.ResizeObserver || !/^(zh|ja|ko)\b/.test(root.lang)) return;
    var ruler = document.createElement('i');
    ruler.className = 'prose-ruler';
    ruler.setAttribute('aria-hidden', 'true');
    document.body.appendChild(ruler);
    // Told after layout and before the page is drawn.
    new ResizeObserver(function() {
      var width = ruler.getBoundingClientRect().width;
      var size = 48 * parseFloat(getComputedStyle(ruler).fontSize);
      if (width > size + 0.5) root.style.setProperty('--reader-character', String(width / size));
      else if (width) root.style.removeProperty('--reader-character');
    }).observe(ruler);
  })();

  /* ===== Code Block Copy Buttons ===== */
  (function() {
    function codeLanguage(pre) {
      var code = pre.querySelector('code');
      var lang = pre.getAttribute('data-lang') || (code && code.getAttribute('data-lang')) || '';
      if (!lang && code) {
        var match = /(?:^|\s)language-([^\s]+)/.exec(code.className || '');
        if (match) lang = match[1];
      }
      return lang === 'text' ? '' : lang;
    }

    function addCopyButtons(root, unmeasured) {
      var pres = (root || document).querySelectorAll('pre');
      for (var i = 0; i < pres.length; i++) {
        var pre = pres[i];
        if (pre.parentNode.classList.contains('code-wrapper')) continue;
        var wrapper = document.createElement('div');
        wrapper.className = 'code-wrapper';
        /* Surface the fence language the renderer recorded, so a reader can
           tell a shell transcript from its output the way they can in the
           standalone HTML build. */
        var lang = codeLanguage(pre);
        if (lang) wrapper.setAttribute('data-lang', lang);
        pre.parentNode.insertBefore(wrapper, pre);
        wrapper.appendChild(pre);
        var btn = document.createElement('button');
        btn.className = 'copy-btn';
        btn.textContent = __ui.copy;
        btn.type = 'button';
        btn.setAttribute('aria-label', __ui.copy);
        wrapper.appendChild(btn);
      }
      if (!unmeasured) mdpress.fitTallBlocks(mainContent || document, __ui);
    }
    document.addEventListener('click', function(e) {
      var btn = e.target.closest('.copy-btn');
      if (!btn) return;
      var pre = btn.parentNode.querySelector('pre');
      if (!pre) return;
      var text = pre.textContent || pre.innerText;
      function markCopied() {
        btn.textContent = __ui.copied;
        btn.classList.add('copied');
        setTimeout(function() { btn.textContent = __ui.copy; btn.classList.remove('copied'); }, 2000);
      }
      mdpress.copyText(text, markCopied);
    });
    addCopyButtons();
    // Table cells keep Chinese and Japanese phrases whole (word-break:
    // keep-all in site.css). Safari would not even end a line after a comma,
    // and a table would run out of the page. A cell with more than a short
    // label breaks between words, or between characters where
    // mdpress.wrapPhrases cannot tell them apart.
    var longCJKRun = /[\p{Script=Han}，。、；：！？（）…]{9,}|[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}]{25,}/u;
    function markLongRunCells(root) {
      root.querySelectorAll('.content td, .content th').forEach(function(cell) {
        cell.classList.toggle('cell-long-run', longCJKRun.test(cell.textContent));
      });
    }
    // Wide tables get a horizontal scroll container so a phone-width
    // viewport scrolls them instead of breaking cell text mid-word.
    function wrapTables(root, unmeasured) {
      if (!root) return;
      root.querySelectorAll('.content table, table').forEach(function(table) {
        if (!table.closest('.content')) return;
        if (table.parentElement && table.parentElement.classList.contains('table-scroll')) return;
        var wrap = document.createElement('div');
        wrap.className = 'table-scroll';
        table.parentNode.insertBefore(wrap, table);
        wrap.appendChild(table);
      });
      markLongRunCells(root);
      if (!unmeasured) markScrollRegions(root);
      labelTaskItems(root);
    }
    // A code block or table that scrolls sideways must be reachable from the
    // keyboard, or its hidden part can only be seen with a mouse. Only the
    // ones that do overflow become tab stops, and they are checked again
    // whenever their width changes.
    var scrollObserver = window.ResizeObserver ? new ResizeObserver(function(entries) {
      markRegions(entries.map(function(entry) { return entry.target; }));
    }) : null;
    function scrollsInside(el) {
      var style = getComputedStyle(el);
      return (/auto|scroll/.test(style.overflowX) && el.scrollWidth > el.clientWidth + 1) ||
        (/auto|scroll/.test(style.overflowY) && el.scrollHeight > el.clientHeight + 1);
    }
    // Every region is measured before any is marked, which takes one layout.
    function markRegions(regions) {
      var scrolling = regions.map(scrollsInside);
      regions.forEach(function(el, i) { markScrollRegion(el, scrolling[i]); });
    }
    function markScrollRegion(el, scrolls) {
      if (scrolls && !el.hasAttribute('tabindex')) {
        // Regions are told apart by their place on the page ("Table 2").
        var caption = el.querySelector(':scope > table > caption');
        var kind = el.tagName === 'PRE' ? 'pre' : '.table-scroll';
        var place = Array.prototype.indexOf.call(document.querySelectorAll('.content ' + kind), el) + 1;
        el.tabIndex = 0;
        el.setAttribute('role', 'region');
        el.setAttribute('aria-label', (caption && caption.textContent.trim()) ||
          ((el.tagName === 'PRE' ? __ui.codeRegion : __ui.tableRegion) || '') + ' ' + place);
        el.dataset.mdpressScroll = '';
      } else if (!scrolls && el.hasAttribute('data-mdpress-scroll')) {
        ['tabindex', 'role', 'aria-label', 'data-mdpress-scroll'].forEach(function(name) { el.removeAttribute(name); });
      }
    }
    // An inline formula can break between parts, never inside one. The
    // parts change size with the type, and their line with the layout.
    var formulaBlock = 'p,li,dd,dt,blockquote,figcaption,h1,h2,h3,h4,h5,h6,.content';
    var formulaObserver = window.ResizeObserver && new ResizeObserver(function(entries) {
      var blocks = new Set(entries.map(function(entry) { return entry.target.closest(formulaBlock); }));
      requestAnimationFrame(function() {
        blocks.forEach(function(block) { if (block?.isConnected) markWideFormulas(block); });
      });
    });
    function markWideFormulas(root, includes, watch) {
      var formulas = (root || document).querySelectorAll('.content .katex');
      var sizes = [];
      formulas.forEach(function(formula) {
        if (formula.closest('.katex-display, .table-scroll') || (includes && !includes(formula))) return;
        var block = formula.closest(formulaBlock), style = getComputedStyle(block);
        var room = block.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight);
        var parts = Array.from(formula.querySelectorAll('.katex-base'));
        if (watch && formulaObserver) {
          formulaObserver.observe(block);
          parts.forEach(function(part) { formulaObserver.observe(part); });
        }
        sizes.push([formula, parts.some(function(part) { return part.offsetWidth > room; })]);
      });
      sizes.forEach(function(pair) { pair[0].classList.toggle('katex-wide', pair[1]); });
    }
    function markScrollRegions(root, includes) {
      markWideFormulas(root, includes, true);
      var regions = Array.from((root || document).querySelectorAll('.content pre, .content .table-scroll'));
      if (includes) regions = regions.filter(includes);
      markRegions(regions);
      if (scrollObserver) regions.forEach(function(el) { scrollObserver.observe(el); });
    }
    // A task list's checkbox is named by the words of its item.
    function labelTaskItems(root) {
      (root || document).querySelectorAll('.content li input[type="checkbox"]:not([aria-label], [aria-labelledby])').forEach(function(box) {
        if (box.labels && box.labels.length) return;
        var item = box.closest('li').cloneNode(true);
        item.querySelectorAll('ul, ol').forEach(function(list) { list.remove(); });
        var text = item.textContent.replace(/\s+/g, ' ').trim();
        if (text) box.setAttribute('aria-label', text);
      });
    }
    // The SPA mount points run before this block, so their guarded calls
    // are no-ops on the initial load — wrap what the server rendered here,
    // the same way addCopyButtons() above handles the first page.
    wrapTables(document);
    mdpress.wrapPhrases(mainContent);
    mdpress.wrapPhrases(sidebarNav);
    document.documentElement.removeAttribute('data-phrases-wait');
    window.__wrapTables = wrapTables;
    window.__addCopyButtons = addCopyButtons;
    // Measures the blocks in root, or only those that includes accepts.
    window.__measureBlocks = function(root, includes) {
      mdpress.fitTallBlocks(root, __ui, includes);
      markScrollRegions(root, includes);
    };
  })();

  /* ===== Selection Highlight ===== */
  (function() {
    var highlightClass = 'selection-highlight';
    var minLen = 2;
    var maxLen = 100;
    var debounceTimer = null;
    var updating = false;

    function clearHighlights() {
      var marks = document.querySelectorAll('.' + highlightClass);
      for (var i = marks.length - 1; i >= 0; i--) {
        var mark = marks[i];
        var parent = mark.parentNode;
        parent.replaceChild(document.createTextNode(mark.textContent), mark);
        parent.normalize();
      }
    }

    function highlightInNode(node, regex) {
      if (node.nodeType === 3) {
        regex.lastIndex = 0;
        var match = regex.exec(node.textContent);
        if (match) {
          var span = document.createElement('span');
          span.className = highlightClass;
          var mid = node.splitText(match.index);
          mid.splitText(match[0].length);
          span.appendChild(mid.cloneNode(true));
          mid.parentNode.replaceChild(span, mid);
          return true;
        }
        return false;
      }
      if (node.nodeType === 1) {
        var tag = node.tagName;
        if (tag === 'SCRIPT' || tag === 'STYLE' || tag === 'TEXTAREA' || tag === 'INPUT' ||
            node.classList.contains(highlightClass) || node.classList.contains('copy-btn') ||
            node.isContentEditable) return false;
        for (var i = 0; i < node.childNodes.length; i++) {
          if (highlightInNode(node.childNodes[i], regex)) {
            i++; // skip the newly inserted span
          }
        }
      }
      return false;
    }

    // Compute character offset of selection start within a <pre>.
    function getSelOffset(pre, sel) {
      var range = sel.getRangeAt(0);
      var r2 = document.createRange();
      r2.selectNodeContents(pre);
      r2.setEnd(range.startContainer, range.startOffset);
      return { pre: pre, offset: r2.toString().length, length: sel.toString().length };
    }

    // Restore selection by character offset after DOM was restructured.
    function restoreSelOffset(info) {
      var walker = document.createTreeWalker(info.pre, NodeFilter.SHOW_TEXT);
      var pos = 0, startNode, startOff, endNode, endOff;
      var target = info.offset, end = info.offset + info.length;
      while (walker.nextNode()) {
        var n = walker.currentNode, len = n.textContent.length;
        if (!startNode && pos + len > target) { startNode = n; startOff = target - pos; }
        if (!endNode && pos + len >= end) { endNode = n; endOff = end - pos; break; }
        pos += len;
      }
      if (startNode && endNode) {
        var sel = window.getSelection();
        var r = document.createRange();
        r.setStart(startNode, startOff);
        r.setEnd(endNode, endOff);
        sel.removeAllRanges();
        sel.addRange(r);
      }
    }

    function onSelectionChange() {
      if (updating) return;
      if (debounceTimer) clearTimeout(debounceTimer);
      debounceTimer = setTimeout(function() {
        updating = true;
        try {
          clearHighlights();
          var sel = window.getSelection();
          if (!sel || sel.isCollapsed || sel.rangeCount === 0) return;
          // Only activate when selection originates inside a code block
          var anchor = sel.anchorNode;
          var selPre = anchor && anchor.parentElement && anchor.parentElement.closest('pre');
          if (!selPre) return;
          var text = sel.toString().trim();
          if (text.length < minLen || text.length > maxLen) return;
          if (/^\s*$/.test(text)) return;
          // Save selection as character offset (survives DOM restructuring)
          var saved = getSelOffset(selPre, sel);
          // Highlight in all code blocks on the page
          var pres = document.querySelectorAll('.content pre');
          var regex = new RegExp(mdpress.escapeRegExp(text), 'gi');
          for (var i = 0; i < pres.length; i++) {
            highlightInNode(pres[i], regex);
          }
          // Restore selection by offset
          try { restoreSelOffset(saved); } catch(e) {}
        } finally {
          updating = false;
        }
      }, 300);
    }

    document.addEventListener('selectionchange', onSelectionChange);
    window.__clearSelectionHighlights = function() {
      clearHighlights();
      if (debounceTimer) clearTimeout(debounceTimer);
    };
  })();

  /* ===== The reading place while the type changes ===== */
  // The words at the top of the window stay there. Two pages see to it themselves.
  // The Mac app sends both events around its own changes.
  (function() {
    var first = null, part = 0, from = 0;
    function edge() {
      var header = document.querySelector('.page-header');
      return header ? header.getBoundingClientRect().bottom : 0;
    }
    document.addEventListener('mdpress-typography-start', function() {
      first = null;
      if (pages.active || pages.following || !mainContent || window.scrollY <= 0) return;
      var top = edge();
      // Where text is edited, the place is there.
      var edited = mainContent.contains(document.activeElement) && document.activeElement.closest('.mdpress-inline-edit, [contenteditable="true"]');
      var shown = edited && edited.getBoundingClientRect();
      first = shown && shown.bottom > top && shown.top < window.innerHeight ? edited : Array.from(mainContent.querySelectorAll('p, li, h1, h2, h3, h4, pre, table')).find(function(el) {
        return el.getBoundingClientRect().bottom > top;
      }) || null;
      if (!first) return;
      var box = first.getBoundingClientRect();
      part = box.top < top ? (top - box.top) / box.height : 0;
      from = box.top + part * box.height;
    });
    document.addEventListener('mdpress-typography', function() {
      if (!first) return;
      // Chinese lines are set for one size of text. Until they are set anew
      // the page is of another height.
      if (mdpress.setPhraseLines) mdpress.setPhraseLines();
      var now = first.getBoundingClientRect();
      first = null;
      window.scrollBy({ top: now.top + part * now.height - from, behavior: 'instant' });
      if (pages.settled) pages.settled();
    });
  })();
  function changeType(change) {
    document.dispatchEvent(new Event('mdpress-typography-start'));
    change();
    document.dispatchEvent(new Event('mdpress-typography'));
  }

  /* ===== Text size ===== */
  // Command or Control with + and - changes the size of the text alone, where
  // a browser would enlarge the whole page. With 0 the browser resets its own
  // zoom as well. The Mac app has these keys in its menu.
  if (!readingPreview && !readingShare) (function() {
    var key = 'mdpress-text-size', sizes = [90, 100, 110, 120, 130, 140], root = document.documentElement;
    var group = document.querySelector('.text-size');
    if (!group) return;
    var now = group.querySelector('.text-size-now');
    function size() { return parseInt(root.getAttribute('data-text-size'), 10) || 100; }
    function mark() {
      var at = size();
      now.textContent = at + '%';
      group.querySelector('[data-text-step="-1"]').setAttribute('aria-disabled', String(at === sizes[0]));
      group.querySelector('[data-text-step="1"]').setAttribute('aria-disabled', String(at === sizes[sizes.length - 1]));
    }
    function show(at) {
      if (at === 100) root.removeAttribute('data-text-size');
      else root.setAttribute('data-text-size', at);
      mark();
    }
    function step(by) {
      var at = by ? sizes[Math.max(0, Math.min(sizes.length - 1, sizes.indexOf(size()) + by))] : 100;
      if (at === size()) return;
      changeType(function() { show(at); });
      keepChoice(key, at === 100 ? null : at, at);
    }
    takeChoice[key] = function(value) {
      return sizes.indexOf(+value) >= 0 && +value !== size() && function() { show(+value); };
    };
    group.addEventListener('click', function(e) {
      var button = e.target.closest('button');
      if (button) step(+button.getAttribute('data-text-step'));
    });
    document.addEventListener('keydown', function(e) {
      if (e.altKey || (/Mac|iPhone|iPad/.test(navigator.platform) ? !e.metaKey || e.ctrlKey : !e.ctrlKey || e.metaKey)) return;
      var by = e.key === '+' || e.key === '=' ? 1 : e.key === '-' || e.key === '_' ? -1 : e.key === '0' ? 0 : null;
      if (by === null) return;
      if (by) e.preventDefault();
      var before = size();
      step(by);
      // With the menu closed nothing else tells the size, or that it is the last.
      if ((by || before !== size()) && window.mdpressReader) window.mdpressReader.notify(__ui.textSize + ' ' + size() + '%');
    });
    mark();
  })();

  /* ===== Space between lines ===== */
  // The Mac app has a setting of its own for this.
  if (!readingPreview && !readingShare) (function() {
    var key = 'mdpress-spacing', root = document.documentElement;
    var group = document.querySelector('.spacing-toggle');
    if (!group) return;
    function mark() {
      var now = root.getAttribute('data-spacing') || 'standard';
      group.querySelectorAll('button').forEach(function(button) {
        var on = button.getAttribute('data-spacing') === now;
        button.classList.toggle('active', on);
        button.setAttribute('aria-pressed', String(on));
      });
    }
    group.addEventListener('click', function(e) {
      var button = e.target.closest('button');
      if (!button) return;
      var choice = button.getAttribute('data-spacing');
      changeType(function() { show(choice); });
      keepChoice(key, choice === 'standard' ? null : choice, choice);
    });
    function show(choice) {
      if (choice === 'standard') root.removeAttribute('data-spacing');
      else root.setAttribute('data-spacing', choice);
      mark();
    }
    takeChoice[key] = function(choice) {
      return /^(compact|standard|relaxed)$/.test(choice) && choice !== (root.getAttribute('data-spacing') || 'standard') && function() { show(choice); };
    };
    mark();
  })();

  /* ===== Choices made in another book ===== */
  // They are taken over when the reader comes back to this page, all at once,
  // and the page stays at the words being read. While text is being edited
  // the page stays as it is.
  if (sharesChoices && !readingPreview) (function() {
    var waiting = 0, pressed = false;
    function busy() {
      var at = document.activeElement;
      return pressed || !!(at && at.closest('input, textarea, select, [contenteditable="true"]')) ||
        !!document.querySelector('.mdpress-inline-edit, .mdpress-title-field, #mdpress-inline-editor, .sidebar-resizing');
    }
    function changes(keys) {
      return keys.map(function(key) {
        var value = sharedChoice(key);
        return value !== null && takeChoice[key] && takeChoice[key](value);
      }).filter(Boolean);
    }
    function run(change) { change(); }
    function take() {
      clearTimeout(waiting);
      if (document.hidden) return;
      var type = changes(['mdpress-text-size', 'mdpress-spacing', 'mdpress-sidebar-width']);
      var rest = changes(['mdpress-theme', 'mdpress-pages', 'mdpress-line-numbers']);
      if (!type.length && !rest.length) return;
      if (busy()) { waiting = setTimeout(take, 1000); return; }
      if (type.length) changeType(function() { type.forEach(run); });
      // Two pages keep the place themselves.
      rest.forEach(run);
    }
    document.addEventListener('visibilitychange', take);
    window.addEventListener('pageshow', take);
    // A click in a window behind brings it to the front and is then for the
    // text under the pointer, which stays there until the click is over.
    ['pointerdown', 'pointerup', 'pointercancel'].forEach(function(type) {
      window.addEventListener(type, function() { pressed = type === 'pointerdown'; }, true);
    });
    window.addEventListener('focus', function() {
      clearTimeout(waiting);
      waiting = setTimeout(take, 250);
    });
  })();

  /* ===== Line numbers (line_numbers.js) ===== */
  if (mdpress.lineNumbers && !readingShare) (function() {
    var key = 'mdpress-line-numbers', button = document.getElementById(key), wanted = false;
    // The desktop app keeps the choice itself.
    try { wanted = !readingPreview && localStorage.getItem(key) === 'on'; } catch (e) {}
    function choose(on) {
      if (button) button.setAttribute('aria-pressed', String(on));
      if (on !== mdpress.lineNumbers.on) changeType(function() { mdpress.lineNumbers.set(on); });
    }
    if (button) button.addEventListener('click', function() {
      var on = !mdpress.lineNumbers.on;
      choose(on);
      keepChoice(key, on ? 'on' : null, on ? 'on' : 'off');
    });
    window.__setLineNumbers = choose;
    takeChoice[key] = function(value) {
      return /^(on|off)$/.test(value) && (value === 'on') !== mdpress.lineNumbers.on && function() { choose(value === 'on'); };
    };
    if (wanted) {
      button.setAttribute('aria-pressed', 'true');
      mdpress.lineNumbers.set(true);
    }
  })();

  /* ===== Focus reading ===== */
  // The text alone, in the whole screen where the browser allows it. The
  // toolbar comes back for a pointer at the top of the window, a tap on the
  // page or the Tab key. A page loaded anew stays in this mode, though the
  // browser leaves the full screen.
  if (!readingPreview && !readingShare) (function() {
    var key = 'mdpress-focus', hintKey = 'mdpress-focus-hint', root = document.documentElement;
    var button = document.getElementById(key), header = document.querySelector('.page-header'), page = document.querySelector('.main');
    if (!button || !header) return;
    var filled = false, waiting = 0, touched = false, shownAt = 0, front = false;
    function on() { return root.classList.contains('focus-reading'); }
    function panelOpen() { return !!document.querySelector('#reader-panel:not([hidden])'); }
    function tools(open) {
      clearTimeout(waiting);
      waiting = 0;
      if (open) shownAt = window.scrollY;
      root.classList.toggle('focus-panel', on() && panelOpen());
      root.classList.toggle('focus-tools', on() && (open || panelOpen()));
    }
    function shown() { return root.classList.contains('focus-tools'); }
    // Someone is at work in the toolbar.
    function inUse() {
      return !!document.querySelector('.header-more-menu:not([hidden]), .chapter-location[aria-expanded="true"], body.sidebar-open') ||
        !root.hasAttribute('data-pointer') && header.contains(document.activeElement);
    }
    // What Escape closes before it ends this mode.
    function inFront() {
      return !!document.querySelector('dialog[open], #reader-panel:not([hidden]), .header-more-menu:not([hidden]), .shortcut-list:not([hidden]), ' +
        '.chapter-location[aria-expanded="true"], body.sidebar-open, .reader-selection-tools:not([hidden]), .reader-note-bubble:not([hidden]), .mdpress-inline-edit') ||
        !!(window.CSS && CSS.highlights && CSS.highlights.has('mdpress-search'));
    }

    // The words at the top stay while the browser changes the size of the window.
    function resized(change) {
      document.dispatchEvent(new Event('mdpress-typography-start'));
      function done() {
        document.dispatchEvent(new Event('mdpress-typography'));
        // Left again before the screen was full.
        if (!on() && document.fullscreenElement === root) document.exitFullscreen();
      }
      return change.then(done, done);
    }
    function set(wanted) {
      if (wanted === on()) return;
      var at = document.activeElement;
      if (at && at.closest('.page-header, .sidebar, .page-toc')) at.blur();
      changeType(function() {
        root.classList.toggle('focus-reading', wanted);
        tools(false);
        syncSidebarState();
      });
      button.setAttribute('aria-pressed', String(wanted));
      try {
        if (wanted) sessionStorage.setItem(key, '1');
        else sessionStorage.removeItem(key);
      } catch (e) {}
      if (!wanted) {
        if (document.fullscreenElement === root) resized(document.exitFullscreen());
      } else if (root.requestFullscreen) {
        resized(root.requestFullscreen({ navigationUI: 'hide' })).then(hint);
      } else hint();
    }
    toggleFocusReading = function() { set(!on()); };
    button.addEventListener('click', toggleFocusReading);
    document.getElementById('mdpress-focus-leave').addEventListener('click', toggleFocusReading);
    button.setAttribute('aria-pressed', String(on()));

    // Said once: how to reach the toolbar, and that two pages have room.
    function hint() {
      try {
        if (!on() || !window.mdpressReader || localStorage.getItem(hintKey) === '1') return;
        localStorage.setItem(hintKey, '1');
      } catch (e) { return; }
      var both = document.getElementById('mdpress-pages');
      window.mdpressReader.notify(touched ? __ui.focusHintTouch : __ui.focusHint,
        both && pages.inviting ? { label: __ui.twoPages, run: function() { if (pages.inviting) both.click(); } } : null);
    }

    // The browser's own way out of the full screen ends the mode, unless it
    // was meant for a dialog.
    document.addEventListener('fullscreenchange', function() {
      var full = document.fullscreenElement;
      if (filled && !full && on() && !inFront()) set(false);
      filled = full === root || filled && !!full;
    });
    // Others close what is theirs first, and it is gone when the key gets here.
    window.addEventListener('keydown', function(e) { if (e.key === 'Escape') front = inFront(); }, true);
    window.addEventListener('keydown', function(e) {
      if (e.key === 'Escape' && on() && !front && !readerOwnsKey(e)) set(false);
    });
    document.addEventListener('reader-modal-change', function() { if (on()) tools(false); });

    window.addEventListener('pointerdown', function(e) { touched = e.pointerType === 'touch'; }, true);
    document.addEventListener('pointermove', function(e) {
      if (!on() || e.pointerType === 'touch') return;
      if (e.clientY < 16) {
        // Not for a pointer on its way to the browser's own tabs.
        if (!shown() && !waiting) waiting = setTimeout(function() { tools(true); }, 120);
      } else if (waiting) tools(false);
      else if (shown() && e.clientY > header.offsetHeight + 16 && !inUse()) tools(false);
    });
    root.addEventListener('pointerleave', function(e) { if (on() && e.pointerType !== 'touch' && !inUse()) tools(false); });
    header.addEventListener('focusin', function() { if (on() && !root.hasAttribute('data-pointer')) tools(true); });
    header.addEventListener('focusout', function(e) { if (on() && e.relatedTarget && !header.contains(e.relatedTarget)) tools(false); });
    // Safari tells of a tap only where an element of the page listens.
    page.addEventListener('click', function(e) {
      if (!on() || !touched || e.defaultPrevented || !getSelection().isCollapsed || header.contains(e.target) ||
          e.target.closest('a, button, summary, input, textarea, select, label, img, video, audio, mark, #reader-panel, [data-mdpress-inline], [contenteditable="true"]')) return;
      tools(!shown());
    });
    // Where a tap opens the text for editing, the top of the page shows it too.
    window.addEventListener('scroll', function() {
      if (!on() || !touched || pages.active) return;
      if (window.scrollY <= 0) tools(true);
      else if (shown() && !inUse() && Math.abs(window.scrollY - shownAt) > 24) tools(false);
    }, { passive: true });
  })();

  /* ===== Two facing pages (pages.js) ===== */
  if (pages.start) (function() {
    var button = document.getElementById('mdpress-pages');
    var key = 'mdpress-pages', wanted = false;
    // The desktop app keeps the choice itself.
    try { wanted = readingPreview ? !!window.__mdpressTwoPages : localStorage.getItem(key) === '2'; } catch (e) {}
    function choose(on) {
      wanted = on;
      if (on) dismissHint();
      if (button) button.setAttribute('aria-pressed', String(on));
      pages.set(on);
    }
    if (button) {
      button.setAttribute('aria-pressed', String(wanted));
      button.addEventListener('click', function(e) {
        choose(!wanted);
        // The arrow keys that follow are for the pages.
        if (e.detail) document.activeElement.blur();
        keepChoice(key, wanted ? '2' : null, wanted ? 2 : 1);
      });
    }
    window.__setPages = choose;
    takeChoice[key] = function(value) {
      return (value === '2') !== wanted && function() { choose(!wanted); };
    };
    // The first pages are shown once the reader's place on them is found.
    pages.hold(wanted);
    pages.start({
      wanted: wanted, ui: __ui,
      // Offered only where two pages have room.
      fits: function(fits) { if (button) button.hidden = !fits; },
      bring: bringSection,
      gapBefore: function(section) { return swapsPages && gapBefore(section); },
      gapAfter: function(section) { return swapsPages && gapAfter(section); },
      partial: function() { return swapsPages && sectionList().some(function(section) { return gapBefore(section) || gapAfter(section); }); }
    });
    // Entering two pages brings in the rest of the chapter.
    document.addEventListener('mdpress-pages', function() { fillPages(); growChapter(); });
    // The first time the window has room for two pages, the header says so,
    // once ever. It takes free space in the header: no text is covered, and
    // none moves. Left alone, it goes away by itself.
    var hintKey = 'mdpress-pages-hint', hint = null, hintTimer = 0, hinted = true;
    try { hinted = !button || readingPreview || localStorage.getItem(hintKey) === '1'; } catch (e) {}
    function dismissHint() {
      clearTimeout(hintTimer);
      if (!hinted) {
        hinted = true;
        try { localStorage.setItem(hintKey, '1'); } catch (e) {}
      }
      if (!hint) return;
      var gone = hint;
      hint = null;
      gone.classList.remove('is-shown');
      setTimeout(function() { gone.remove(); }, 400);
    }
    function offerHint() {
      if (hint && !pages.inviting) dismissHint();
      if (hinted) return;
      clearTimeout(hintTimer);
      hintTimer = setTimeout(showHint, 2500);
    }
    function showHint() {
      if (hinted || document.hidden || document.documentElement.classList.contains('focus-reading') || !pages.inviting || !getSelection().isCollapsed ||
          document.querySelector('dialog[open], .header-more-btn[aria-expanded="true"], .chapter-location[aria-expanded="true"]')) return;
      var tools = document.querySelector('.header-right');
      var offer = document.createElement('div');
      offer.className = 'pages-hint';
      offer.setAttribute('role', 'status');
      var act = document.createElement('button');
      act.type = 'button';
      act.append(button.querySelector('svg').cloneNode(true), __ui.twoPagesHint);
      act.addEventListener('click', function() { button.click(); });
      offer.append(act);
      tools.prepend(offer);
      // A long chapter name leaves no space for it. Another page may.
      var left = offer.getBoundingClientRect().left - 12;
      var taken = Array.from(document.querySelectorAll('.page-header :is(.chapter-location, .page-breadcrumb) > *')).some(function(el) {
        return el.getBoundingClientRect().right > left;
      });
      if (taken) { offer.remove(); return; }
      dismissHint();
      hint = offer;
      requestAnimationFrame(function() { offer.classList.add('is-shown'); });
      (function leave() {
        hintTimer = setTimeout(function() {
          if (hint !== offer) return;
          if (offer.matches(':hover, :focus-within')) leave(); else dismissHint();
        }, 8000);
      })();
    }
    if (wanted) dismissHint();
    else if (!hinted) {
      offerHint();
      window.addEventListener('resize', offerHint);
      document.addEventListener('reader-page-change', offerHint);
      document.addEventListener('visibilitychange', offerHint);
    }
    if (!pages.active) { pages.hold(false); return; }
    function goToPlace() {
      if (pages.following) return;
      if (languagePlace) pages.show(languagePlace);
      else if (location.hash && !hasSavedScroll()) scrollToHashTarget(location.hash);
    }
    // A page loaded again shows the pages that were open.
    var start = hasSavedScroll() && savedStart(), files = chapterFiles(mainContent);
    fetchBefore(swapsPages ? filesFrom(start, files, files.indexOf(fileOf(mainContent))) : [], 600).then(function(payloads) {
      if (pages.active && start && !editedNow()) {
        payloads.forEach(function(payload) { addSection(payload); });
        pages.changed(false, startsOf(start), payloads.length ? undefined : [mainContent]);
        if (payloads.length) document.dispatchEvent(new Event('mdpress-chapter'));
        if (turnedAt === 0) goTo(positions[visit]);
      }
      fillPages();
      pages.hold(false);
      oncePainted(growChapter);
    });
    goToPlace();
    turnedAt = 0;
  })();
