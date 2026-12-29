  'use strict';

  // ============================================================
  // Theme Management: toggle (light / soft green / dark / system)
  // with smooth icon rotation animation
  // ============================================================
  var THEME_KEY = 'mdpress-theme';
  var themeBtn  = document.getElementById('btn-theme');
  var themes    = ['light', 'warm', 'dark', 'system'];

  // The sun and monitor glyphs are line drawings: their paths enclose no area
  // (rays, stand) or are meant to stay hollow (dial, screen). Filling them
  // paints a solid black lozenge instead of an icon, so they are stroked.
  // The moon is a genuine filled silhouette and keeps its fill.
  var themeSvgs = {
    light: '<svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="5"/><path d="M12 1v6m0 6v6M23 12h-6m-6 0H1M20.485 3.515l-4.243 4.243m0 5.484l4.243 4.243M3.515 3.515l4.243 4.243m0 5.484l-4.243 4.243"/></svg>',
    warm: '<svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M2 12s3.6-6.5 10-6.5S22 12 22 12s-3.6 6.5-10 6.5S2 12 2 12z"/><circle cx="12" cy="12" r="2.8"/></svg>',
    dark: '<svg viewBox="0 0 24 24" width="20" height="20" fill="currentColor"><path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/></svg>',
    system: '<svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="3" width="20" height="14" rx="2"/><path d="M8 21h8M12 17v4"/></svg>'
  };

  var themeLabels = { light: __ui.themeLight, warm: __ui.themeWarm, dark: __ui.themeDark, system: __ui.themeSystem };
  // Storage can be blocked (privacy settings, sandboxed frames); reading it
  // must not stop the rest of the page script.
  var currentTheme = 'system';
  try { currentTheme = localStorage.getItem(THEME_KEY) || 'system'; } catch(e) {}

  function applyTheme(t) {
    currentTheme = t;
    try { localStorage.setItem(THEME_KEY, t); } catch(e) {}
    var dark = t === 'dark' || (t === 'system' && window.matchMedia('(prefers-color-scheme: dark)').matches);
    document.documentElement.setAttribute('data-theme', dark ? 'dark' : t === 'warm' ? 'warm' : '');
    // Deprecated alias for custom CSS written against html.dark.
    document.documentElement.classList.toggle('dark', dark);
    themeBtn.innerHTML = themeSvgs[t];
    themeBtn.title = __ui.themeTitle.replace('%s', themeLabels[t]);
  }

  themeBtn.addEventListener('click', function() {
    var idx = themes.indexOf(currentTheme);
    applyTheme(themes[(idx + 1) % themes.length]);
    themeBtn.classList.add('icon-rotating');
    setTimeout(function() { themeBtn.classList.remove('icon-rotating'); }, 300);
  });

  // Listen to system theme changes (only effective in system mode)
  window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', function() {
    if (currentTheme === 'system') applyTheme('system');
  });

  applyTheme(currentTheme);

  // ============================================================
  // Sidebar control (desktop collapse/expand + mobile slide-in)
  // with scroll position memory for chapter navigation
  // ============================================================
  var leftSidebar   = document.getElementById('left-sidebar');
  var mainContent   = document.getElementById('main-content');
  var sidebarOverlay = document.getElementById('sidebar-overlay');
  var sidebarButton = document.getElementById('btn-sidebar');
  var mobileSidebar = window.matchMedia('(max-width: 768px)');
  var desktopCollapsed = false;
  var SIDEBAR_SCROLL_PREFIX = 'mdpress-sidebar-scroll-';
  // Layout can change the active chapter several times without the reader
  // moving. Keep their place in the sidebar until the reading pane moves.
  var readingTopAtSidebarScroll = null;

  function keepSidebarPosition() {
    readingTopAtSidebarScroll = mainContent.scrollTop;
  }
  // Resizing the cover can change scrollTop while the same text stays put.
  window.addEventListener('resize', function() {
    keepSidebarPosition();
    // Two rotations can clamp a table's scroll even if the pane ends up
    // at its original width. Reveal the words before a pending observer
    // can mistake that clamping for the reader scrolling away.
    if (currentMatch) mdpress.revealInline(currentMatch);
  });

  function setSidebar(open, focus) {
    var mobile = mobileSidebar.matches;
    if (!mobile) desktopCollapsed = !open;
    sidebarButton.setAttribute('aria-expanded', String(open));
    if (!open && (focus || leftSidebar.contains(document.activeElement))) sidebarButton.focus({ preventScroll: true });
    // On a phone the closed drawer still has a layout box off screen.
    leftSidebar.inert = !open;
    mainContent.inert = mobile && open;
    leftSidebar.classList.toggle('mobile-open', mobile && open);
    sidebarOverlay.classList.toggle('visible', mobile && open);
    leftSidebar.classList.toggle('sidebar-collapsed', !mobile && !open);
    mainContent.classList.toggle('left-expanded', !mobile && !open);
    // Settle the width now, before a scroll following the click can arrive.
    if (currentMatch) placeMatch();
    if (open && focus) {
      syncActive();
      var link = leftSidebar.querySelector('.toc-link.active');
      // The reader may have folded the branch containing the active link.
      var folded;
      while ((folded = link?.closest('.toc-children[hidden], .toc-children[inert]'))) {
        link = folded.parentElement.querySelector('.toc-link');
      }
      link = link || leftSidebar.querySelector('.toc-link');
      link?.focus({ preventScroll: true });
      link?.scrollIntoView({ block: 'nearest', behavior: 'instant' });
    }
  }

  // A phone opens the contents over the page. Keep the desktop choice
  // separate so rotating a tablet never leaves the overlay over the book.
  function resetSidebar() {
    setSidebar(!mobileSidebar.matches && !desktopCollapsed);
  }
  mobileSidebar.addEventListener('change', resetSidebar);
  resetSidebar();

  // #left-sidebar is the element that scrolls; #sidebar-nav inside it never
  // does, so its scrollTop is always 0.
  function saveSidebarScroll() {
    try {
      localStorage.setItem(SIDEBAR_SCROLL_PREFIX + 'current', leftSidebar.scrollTop);
    } catch(e) {}
  }

  function restoreSidebarScroll() {
    try {
      var scrollPos = localStorage.getItem(SIDEBAR_SCROLL_PREFIX + 'current');
      if (scrollPos !== null) {
        leftSidebar.scrollTop = parseInt(scrollPos, 10) || 0;
        keepSidebarPosition();
      }
    } catch(e) {}
  }

  sidebarButton.addEventListener('click', function() {
    setSidebar(sidebarButton.getAttribute('aria-expanded') !== 'true', true);
  });

  sidebarOverlay.addEventListener('click', function() { setSidebar(false, true); });

  // Save the sidebar scroll position once scrolling settles and when the page
  // is left, instead of polling storage every second.
  var sidebarScrollTimer = null;
  leftSidebar.addEventListener('scroll', function() {
    keepSidebarPosition();
    clearTimeout(sidebarScrollTimer);
    sidebarScrollTimer = setTimeout(saveSidebarScroll, 200);
  }, { passive: true });
  window.addEventListener('pagehide', saveSidebarScroll);

  // Restore sidebar scroll on page load. In a long book the reader may have
  // scrolled the contents before this script started: keep that place.
  if (leftSidebar.scrollTop > 0) {
    keepSidebarPosition();
    saveSidebarScroll();
  } else {
    restoreSidebarScroll();
  }

  // ============================================================
  // Left TOC collapse/expand with transition animations
  // Supports multiple expanded sections simultaneously
  // ============================================================

  // Start at the visible height, even if the reader reverses a toggle.
  // With reduced motion there is no transition or transitionend event.
  function setTocGroup(children, btn, expanded) {
    var height = children.offsetHeight;
    btn.setAttribute('aria-expanded', String(expanded));
    children.inert = !expanded;
    children.hidden = false;
    children.style.maxHeight = height + 'px';
    var full = children.scrollHeight;
    children.style.maxHeight = (expanded ? full : 0) + 'px';
    var transition = children.getAnimations?.().find(function(a) { return a.transitionProperty === 'max-height'; });
    function finish() {
      // A newer click takes priority if this transition was interrupted.
      if (btn.getAttribute('aria-expanded') !== String(expanded)) return;
      children.hidden = !expanded;
      children.style.maxHeight = '';
    }
    if (transition) transition.finished.then(finish, finish);
    else finish();
  }

  // The ring that shows where the focus is belongs to the Tab key. A browser also
  // draws it when any key follows a click, then around the whole text.
  document.documentElement.setAttribute('data-pointer', '');
  document.addEventListener('pointerdown', function() { document.documentElement.setAttribute('data-pointer', ''); }, true);
  document.addEventListener('keydown', function(e) {
    if (e.key === 'Tab') document.documentElement.removeAttribute('data-pointer');
  }, true);

  document.querySelectorAll('.toc-toggle').forEach(function(btn) {
    btn.addEventListener('click', function(e) {
      e.stopPropagation();
      var item = btn.closest('.toc-group');
      var children = item ? item.querySelector(':scope > .toc-children') : null;
      if (!children) return;
      var expanded = btn.getAttribute('aria-expanded') === 'true';
      setTocGroup(children, btn, !expanded);
    });
  });

  // ============================================================
  // Save the pane before a local link moves it. For a native fragment
  // navigation WebKit can already be at the destination by popstate.
  // ============================================================
  function handleAnchorClick(e) {
    if (e.defaultPrevented || e.button > 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    if (this.hasAttribute('download') || (this.target && this.target !== '_self')) return;
    var href = this.getAttribute('href');
    if (!href || href.charAt(0) !== '#' || href.length === 1) return;
    // The chapter navigation template URL-escapes non-ASCII IDs.
    var id = href.slice(1);
    try { id = decodeURIComponent(id); } catch (err) {} // A literal percent sign.
    var targetEl = document.getElementById(id);
    if (!mainContent.contains(targetEl)) return;
    e.preventDefault();
    // The open drawer makes the reading pane inert and obscures its
    // current paragraph. Close it before saving the place and focusing.
    if (mobileSidebar.matches && leftSidebar.contains(this)) {
      saveSidebarScroll();
      setSidebar(false);
    }
    startVisit(href);
    clearMatch();
    mdpress.reveal(targetEl);
    focusReadingTarget(targetEl.querySelector(':scope > .chapter-title') || targetEl);
    targetEl.scrollIntoView({ block: 'start', behavior: scrollMotion(targetEl.getBoundingClientRect().top) });
    // A book that fits on the screen never sends a scroll event.
    if (mainContent.scrollHeight <= mainContent.clientHeight) syncActive(targetEl);

    // Add brief highlight flash after scroll completes
    setTimeout(function() {
      targetEl.classList.add('highlight-flash');
      setTimeout(function() {
        targetEl.classList.remove('highlight-flash');
      }, 1500);
    }, 300);
  }

  var chapterLinks = new Map();
  function initSmoothNav() {
    // Sidebar TOC links.
    document.querySelectorAll('#sidebar-nav .toc-link').forEach(function(link) {
      link.addEventListener('click', handleAnchorClick);
      if (link.classList.contains('toc-link-chapter')) chapterLinks.set(link.dataset.target, link);
    });
    // Cross-references in the text and the previous/next chapter links.
    mainContent.addEventListener('click', function(e) {
      var link = e.target.closest('a[href^="#"]');
      if (link) handleAnchorClick.call(link, e);
    });
  }

  // ============================================================
  // Scroll Spy: highlight left TOC + update right TOC.
  // The place being read is the last title or heading above a line near the
  // top of the pane. Going by what the pane shows named the chapter before,
  // whose end was still in view after a jump.
  // ============================================================
  var activeChapterId = '';
  var activeHeadingId = '';
  var syncActive = function() {};

  function initScrollSpy() {
    var chapters = Array.from(document.querySelectorAll('.chapter'));
    if (!chapters.length) return;
    var headings = new Map(chapters.map(function(chapter) {
      return [chapter, Array.from(chapter.querySelectorAll('.chapter-content :is(h1, h2, h3, h4)[id]'))];
    }));

    function lastAbove(elements, line) {
      return elements.findLast(function(el) {
        var box = el.getBoundingClientRect();
        return box.height && box.top <= line;
      });
    }

    syncActive = function(target) {
      var pane = scrollContainer(), area = readingArea(pane), line = Math.max(0, area.top) + 64;
      // The last sections of a book can be too short to reach the line.
      if (pane.scrollTop > 0 && pane.scrollTop + area.height >= pane.scrollHeight - 2) line = area.bottom;
      if (target) line = target.getBoundingClientRect().top;
      var chapter = lastAbove(chapters, line) || chapters[0];
      var heading = lastAbove(headings.get(chapter), line);
      var newHeadingId = heading ? heading.id : '';
      if (chapter.id === activeChapterId && newHeadingId === activeHeadingId) return;
      activeChapterId = chapter.id;
      activeHeadingId = newHeadingId;
      updateLeftTOC(activeChapterId, activeHeadingId);
      updateRightTOC(activeChapterId, activeHeadingId);
    };

    // The first pass waits for the layout; scrolling calls for the others.
    var observer = new IntersectionObserver(function() { syncActive(); });
    chapters.forEach(function(chapter) { observer.observe(chapter); });
  }

  // Update left TOC highlight
  function updateLeftTOC(chapterId, headingId) {
    var activeTarget = headingId || chapterId;
    document.querySelectorAll('#sidebar-nav .toc-link').forEach(function(link) {
      var target = link.getAttribute('data-target');
      link.classList.toggle('active', target === activeTarget);
      if (target === activeTarget) link.setAttribute('aria-current', 'location');
      else link.removeAttribute('aria-current');
    });

    // Expand section groups containing active links
    var activeLink = document.querySelector('#sidebar-nav .toc-link.active');
    if (!activeLink && chapterLinks.has(chapterId)) {
      activeLink = chapterLinks.get(chapterId);
      activeLink.classList.add('active');
      activeLink.setAttribute('aria-current', 'location');
    }
    if (activeLink) {
      var group = activeLink.closest('.toc-group');
      while (group) {
        var toggle = group.querySelector(':scope > .toc-row > .toc-toggle');
        var children = group.querySelector(':scope > .toc-children');
        if (toggle && children && children.hidden) {
          setTocGroup(children, toggle, true);
        }
        var parent = group.parentElement;
        group = parent ? parent.closest('.toc-group') : null;
      }

      // Nothing moves the sidebar before this first runs but the reader, whose
      // scroll may not have been reported yet.
      if (readingTopAtSidebarScroll === null && leftSidebar.scrollTop > 0) keepSidebarPosition();
      if (mainContent.scrollTop !== readingTopAtSidebarScroll) {
        activeLink.scrollIntoView({ block: 'nearest', behavior: scrollMotion(0) });
      }
    }
  }

  // Right TOC cache (avoid rebuilding DOM every frame)
  var rightTOCCache = {};
  var currentRightChapter = '';

  function updateRightTOC(chapterId, headingId) {
    var rightNav = document.getElementById('right-toc-nav');
    if (!rightNav) return;

    // Rebuild right TOC link list when chapter changes
    if (chapterId !== currentRightChapter) {
      currentRightChapter = chapterId;
      if (!rightTOCCache[chapterId]) {
        var chapter = document.getElementById(chapterId);
        rightTOCCache[chapterId] = chapter
          ? Array.from(chapter.querySelectorAll('.chapter-content h1[id], .chapter-content h2[id], .chapter-content h3[id]'))
              .map(function(h) { return { id: h.id, text: h.textContent, level: parseInt(h.tagName.slice(1)) }; })
          : [];
      }
      rightNav.innerHTML = '';
      rightTOCCache[chapterId].forEach(function(item) {
        var a = document.createElement('a');
        a.href = '#' + item.id;
        a.className = 'right-toc-link rtoc-d' + (item.level - 1);
        a.setAttribute('data-target', item.id);
        a.textContent = item.text;
        // Use smooth scroll + history.pushState (same as left TOC links)
        a.addEventListener('click', handleAnchorClick);
        rightNav.appendChild(a);
      });
    }

    // Highlight current heading
    rightNav.querySelectorAll('.right-toc-link').forEach(function(link) {
      link.classList.toggle('active', link.getAttribute('data-target') === headingId);
    });
  }

  // The page scrolls inside #main-content, not the document: the body is a
  // full-height grid and only that pane overflows. Reading window.scrollY here
  // always returned 0, so the progress bar never moved and back-to-top never
  // appeared. Fall back to the document for safety.
  function scrollContainer() {
    return document.getElementById('main-content') || document.documentElement;
  }

  // Borders and scrollbars occupy part of the pane's outer rectangle.
  function readingArea(pane) {
    var top = pane.getBoundingClientRect().top + pane.clientTop, height = pane.clientHeight;
    return { top: top, height: height, bottom: top + height };
  }

  // The browser normally remembers window.scrollY. This book scrolls in
  // a pane. Save each visit separately, with no search words or book text.
  var visits = [], visitsKey = 'mdpress-standalone-places:' + location.pathname;
  try {
    var savedVisits = JSON.parse(sessionStorage.getItem(visitsKey));
    if (Array.isArray(savedVisits)) visits = savedVisits;
  } catch (e) {} // Back and Forward still work with storage blocked.
  function currentVisit() {
    if (Number.isInteger(history.state?.mdpressVisit)) return history.state.mdpressVisit;
    var index = visits.length;
    try { history.replaceState({ ...history.state, mdpressVisit: index }, ''); } catch (e) {}
    return index;
  }
  var visit = currentVisit();

  function savePlace() {
    var pane = mainContent, place = { top: pane.scrollTop, height: pane.scrollHeight };
    var box = pane.getBoundingClientRect();
    var x = box.left + box.width / 2, y = box.top + 48;
    var block = document.elementFromPoint(x, y)?.closest('.chapter-content > *, .chapter-title');
    // The sample point can fall in white space between paragraphs.
    if (!block) block = document.elementFromPoint(x, y + 28)?.closest('.chapter-content > *, .chapter-title');
    var chapter = block?.closest('.chapter');
    if (chapter && place.top > 0) {
      place.chapter = Array.prototype.indexOf.call(mainContent.children, chapter);
      place.index = block.classList.contains('chapter-title') ? -1 : Array.prototype.indexOf.call(block.parentElement.children, block);
      place.offset = block.getBoundingClientRect().top - box.top;
    }
    visits[visit] = place;
  }

  // Chromium can deliver several frames of Page Down after Back. Hold
  // the saved position until scrolling settles, never across a new gesture
  // or a layout change. Bound the work even if a widget keeps scrolling.
  var restoreFrame = null;
  function stopRestoring() {
    if (restoreFrame !== null) cancelAnimationFrame(restoreFrame);
    restoreFrame = null;
  }
  function settleHistoryScroll() {
    var top = mainContent.scrollTop, size = paneSize(), stable = 0, remaining = 12;
    function check() {
      // A jump of a whole page or more cannot be the remaining fraction
      // of a page turn. Respect it, for instance when resuming elsewhere.
      if (paneSize() !== size || Math.abs(mainContent.scrollTop - top) >= mainContent.clientHeight) return stopRestoring();
      if (mainContent.scrollTop !== top) {
        mainContent.scrollTo({ top: top, behavior: 'instant' });
        stable = 0;
      } else {
        stable++;
      }
      restoreFrame = stable < 3 && --remaining > 0 ? requestAnimationFrame(check) : null;
    }
    restoreFrame = requestAnimationFrame(check);
  }
  ['keydown', 'pointerdown', 'wheel', 'touchstart', 'pagehide'].forEach(function(type) {
    window.addEventListener(type, stopRestoring, { capture: true, passive: true });
  });

  function startVisit(hash) {
    stopRestoring();
    savePlace();
    try {
      history.pushState({ mdpressVisit: visit + 1 }, '', hash);
      visits.length = ++visit;
    } catch (e) {}
  }

  function restorePlace(fromHistory) {
    stopRestoring();
    var place = visits[visit];
    clearMatch();
    if (!place) return;
    var top = place.top, block;
    // A phone may have turned while this visit was off screen. Keep the
    // same paragraph in view even if all the lines above it have changed.
    if (place.chapter !== undefined) {
      var chapter = mainContent.children[place.chapter];
      block = place.index === -1 ? chapter?.querySelector('.chapter-title') : chapter?.querySelector('.chapter-content')?.children[place.index];
      if (block && place.height !== mainContent.scrollHeight) {
        top = mainContent.scrollTop + block.getBoundingClientRect().top - mainContent.getBoundingClientRect().top - place.offset;
      }
    }
    mainContent.scrollTo({ top: top, behavior: 'instant' });
    if (fromHistory) settleHistoryScroll();
    // Back can leave keyboard focus at a result many pages away. Forward
    // from the cover can leave it at the pane itself, before the first link.
    var focused = document.activeElement;
    if (mainContent.contains(focused)) {
      var rect = focused.getBoundingClientRect(), area = readingArea(mainContent);
      if (focused === mainContent || rect.bottom <= area.top || rect.top >= area.bottom) {
        focusReadingTarget(block || mainContent);
      }
    }
  }
  history.scrollRestoration = 'manual';
  window.addEventListener('popstate', function() {
    // Back followed immediately by Forward must not overwrite the saved
    // passage with an intermediate scroll position.
    if (restoreFrame === null) savePlace();
    visit = currentVisit();
    restorePlace(true);
  });
  window.addEventListener('pagehide', function() {
    savePlace();
    try { sessionStorage.setItem(visitsKey, JSON.stringify(visits)); } catch (e) {}
  });
  window.addEventListener('pageshow', function(event) {
    if (!event.persisted && visits[visit]) restorePlace();
  });

  // onScroll handles reading progress bar (GPU-accelerated with transform)
  // and back-to-top button. 
  function onScroll() {
    var sc = scrollContainer();
    var isDoc = sc === document.documentElement;
    var scrollTop = isDoc ? (window.scrollY || sc.scrollTop) : sc.scrollTop;
    var docH = isDoc ? (sc.scrollHeight - window.innerHeight) : (sc.scrollHeight - sc.clientHeight);
    var pct  = docH > 0 ? Math.min(100, (scrollTop / docH) * 100) : 0;

    // Use transform scaleX for GPU acceleration instead of width
    var progressBar = document.getElementById('reading-progress');
    progressBar.style.transform = 'scaleX(' + (pct / 100) + ')';

    // Show back-to-top only after scrolling past 300px
    document.getElementById('back-to-top').classList.toggle('visible', scrollTop > 300);
  }

  // Throttle scroll events with requestAnimationFrame to avoid excessive repaints.
  // Listen on the actual scroller; also keep the window listener so the
  // document-scrolling fallback still works.
  var rafPending = false;
  function onScrollEvent() {
    if (rafPending) return;
    rafPending = true;
    requestAnimationFrame(function() { onScroll(); syncActive(); rafPending = false; });
  }
  window.addEventListener('scroll', onScrollEvent, { passive: true });
  (function() {
    var sc = document.getElementById('main-content');
    if (sc) { sc.addEventListener('scroll', onScrollEvent, { passive: true }); }
  })();

  // ============================================================
  // Code block enhancement: auto-wrap pre > code, add language
  // labels and copy button with icon and feedback animations
  // ============================================================
  function enhanceCodeBlocks() {
    document.querySelectorAll('.chapter-content pre').forEach(function(pre) {
      // Skip already processed blocks (idempotent)
      if (pre.parentElement && pre.parentElement.classList.contains('code-block-wrapper')) return;

      var code = pre.querySelector('code');

      // Language detection: prefer the data-lang attribute emitted by the
      // markdown renderer (on the pre, its code child, or a wrapper element),
      // then fall back to a language-<lang> class, then to 'text'.
      var lang = pre.getAttribute('data-lang') || '';
      if (!lang && code) lang = code.getAttribute('data-lang') || '';
      if (!lang && pre.parentElement) lang = pre.parentElement.getAttribute('data-lang') || '';
      if (!lang) {
        [code, pre, pre.parentElement].some(function(el) {
          if (!el) return false;
          return Array.from(el.classList).some(function(cls) {
            var m = cls.match(/^language-(.+)$/);
            if (m) { lang = m[1]; return true; }
            return false;
          });
        });
      }

      // Create wrapper container
      var wrapper = document.createElement('div');
      wrapper.className = 'code-block-wrapper';

      // Header: language label + copy button
      var header = document.createElement('div');
      header.className = 'code-block-header';

      var langLabel = document.createElement('span');
      langLabel.className = 'code-lang-label';
      langLabel.textContent = lang || 'text';

      var copyBtn = document.createElement('button');
      copyBtn.className = 'code-copy-btn';
      copyBtn.title = __ui.copyCode;
      copyBtn.setAttribute('aria-label', __ui.copyCode);

      // SVG clipboard icon
      var clipboardSvg = '<svg viewBox="0 0 24 24" width="16" height="16" fill="currentColor"><path d="M16 1H4c-1.1 0-2 .9-2 2v14h2V3h12V1zm3 4H8c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h11c1.1 0 2-.9 2-2V7c0-1.1-.9-2-2-2zm0 16H8V7h11v14z"/></svg>';
      var checkmarkSvg = '<svg viewBox="0 0 24 24" width="16" height="16" fill="currentColor"><path d="M9 16.17L4.83 12l-1.42 1.41L9 19 21 7l-1.41-1.41z"/></svg>';

      copyBtn.innerHTML = clipboardSvg;

      // Copy logic (prefer navigator.clipboard, fallback to execCommand)
      copyBtn.addEventListener('click', function() {
        var text = code ? code.textContent : pre.textContent;
        var doFeedback = function() {
          copyBtn.innerHTML = checkmarkSvg;
          copyBtn.classList.add('copied');
          copyBtn.classList.add('flash-success');
          setTimeout(function() {
            copyBtn.innerHTML = clipboardSvg;
            copyBtn.classList.remove('copied');
            copyBtn.classList.remove('flash-success');
          }, 2000);
        };
        mdpress.copyText(text, doFeedback);
      });

      header.appendChild(langLabel);
      header.appendChild(copyBtn);
      wrapper.appendChild(header);

      // Move original pre into wrapper
      pre.parentNode.insertBefore(wrapper, pre);
      wrapper.appendChild(pre);
    });
    mdpress.fitTallBlocks(document, __ui);
  }

  // ============================================================
  // Quotes that open with a bold label become alerts, as "> [!NOTE]" does:
  //   > **Note**: content
  //   > **注意**：内容
  // ============================================================
  var ALERT_ICONS = {}; // filled in by newStandaloneTemplate
  var ALERT_LABELS = {
    'Note': 'note', 'Warning': 'warning', 'Tip': 'tip', 'Important': 'important', 'Danger': 'caution',
    '注意': 'note', '警告': 'warning', '提示': 'tip', '重要': 'important'
  };

  function transformCallouts() {
    document.querySelectorAll('.chapter-content blockquote').forEach(function(bq) {
      var paragraph = bq.querySelector('p:first-child');
      var label = paragraph && paragraph.querySelector('strong:first-child');
      if (!label || paragraph.firstChild !== label) return;
      var words = label.textContent.replace(/[:：]\s*$/, '').trim(), type = ALERT_LABELS[words];
      if (!type) return;

      var title = document.createElement('p');
      title.className = 'alert-title';
      title.innerHTML = ALERT_ICONS[type];
      title.append(words);

      label.remove();
      var text = paragraph.firstChild;
      if (text && text.nodeType === 3) text.textContent = text.textContent.replace(/^[:：\s]+/, '');
      if (!paragraph.textContent.trim() && !paragraph.children.length) paragraph.remove();

      var alert = document.createElement('div');
      alert.className = 'alert alert-' + type;
      alert.append(title);
      while (bq.firstChild) alert.appendChild(bq.firstChild);
      bq.parentNode.replaceChild(alert, bq);
    });
  }

  // ============================================================
  // Expandable sections: enhance <details> and <summary> elements
  // with smooth open/close animations and chevron indicator
  // ============================================================
  function styleExpandableSections() {
    document.querySelectorAll('.chapter-content details').forEach(function(details) {
      if (details.classList.contains('expandable-styled')) return;
      details.classList.add('expandable-styled');

      var summary = details.querySelector('summary');
      if (!summary) return;

      summary.classList.add('expandable-header');

      // Add chevron indicator if not already present
      if (!summary.querySelector('.expandable-chevron')) {
        var chevron = document.createElement('span');
        chevron.className = 'expandable-chevron';
        chevron.setAttribute('aria-hidden', 'true');
        chevron.textContent = '▸';
        summary.insertBefore(chevron, summary.firstChild);
      }

      // Handle open/close animation
      details.addEventListener('toggle', function() {
        if (details.open) {
          summary.setAttribute('aria-expanded', 'true');
          summary.classList.add('open');
        } else {
          summary.setAttribute('aria-expanded', 'false');
          summary.classList.remove('open');
        }
      });

      summary.setAttribute('aria-expanded', details.open ? 'true' : 'false');
      if (details.open) summary.classList.add('open');
    });
  }

  // ============================================================
  // Table wrapping: enable horizontal scroll for wide tables
  // ============================================================
  function wrapTables() {
    document.querySelectorAll('.chapter-content table').forEach(function(table) {
      if (table.parentElement && table.parentElement.classList.contains('table-wrapper')) return;
      var wrapper = document.createElement('div');
      wrapper.className = 'table-wrapper';
      table.parentNode.insertBefore(wrapper, table);
      wrapper.appendChild(table);
    });
    // Cells keep Chinese and Japanese phrases whole (keep-all in
    // standalone_web_reset.css). Safari would not even end a line after a
    // comma, so a cell with more than a short label breaks between words, or
    // between characters where mdpress.wrapPhrases cannot tell them apart.
    var longCJKRun = /[\p{Script=Han}，。、；：！？（）…]{9,}|[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}]{25,}/u;
    document.querySelectorAll('.chapter-content td, .chapter-content th').forEach(function(cell) {
      cell.classList.toggle('cell-long-run', longCJKRun.test(cell.textContent));
    });
  }

  // ============================================================
  // Image lightbox with zoom animation, background blur,
  // keyboard navigation (Escape, arrow keys), and focus trap
  // ============================================================
  var lightbox    = document.getElementById('img-lightbox');
  var lightboxImg = document.getElementById('img-lightbox-src');
  var allImages   = [];
  var currentImageIndex = -1;
  var lightboxPrevFocus = null;

  // Get all focusable elements within lightbox
  function getLightboxFocusableElements() {
    var focusableSelector = 'button, a, [tabindex]:not([tabindex="-1"])';
    var focusables = lightbox.querySelectorAll(focusableSelector);
    return Array.from(focusables).filter(function(el) {
      return el.offsetParent !== null && getComputedStyle(el).visibility !== 'hidden';
    });
  }

  function openLightbox(src, alt) {
    lightboxImg.src = src;
    lightboxImg.alt = alt || '';
    lightbox.classList.add('visible');
    lightbox.classList.add('zoom-in');
    document.body.style.overflow = 'hidden';
    lightboxPrevFocus = document.activeElement;

    // Track current image for keyboard navigation
    currentImageIndex = allImages.findIndex(function(img) { return img.src === src; });
  }

  function closeLightbox() {
    lightbox.classList.remove('visible');
    lightbox.classList.remove('zoom-in');
    document.body.style.overflow = '';
    currentImageIndex = -1;
    if (lightboxPrevFocus && typeof lightboxPrevFocus.focus === 'function') {
      lightboxPrevFocus.focus();
    }
    lightboxPrevFocus = null;
    // Delay clearing src to avoid flicker
    setTimeout(function() { if (!lightbox.classList.contains('visible')) lightboxImg.src = ''; }, 300);
  }

  function showNextImage() {
    if (allImages.length === 0) return;
    currentImageIndex = (currentImageIndex + 1) % allImages.length;
    openLightbox(allImages[currentImageIndex].src, allImages[currentImageIndex].alt);
  }

  function showPrevImage() {
    if (allImages.length === 0) return;
    currentImageIndex = (currentImageIndex - 1 + allImages.length) % allImages.length;
    openLightbox(allImages[currentImageIndex].src, allImages[currentImageIndex].alt);
  }

  lightbox.addEventListener('click', function(e) {
    if (e.target !== lightboxImg) closeLightbox();
  });

  // Focus trap for lightbox: handle Tab key to cycle within lightbox
  lightbox.addEventListener('keydown', function(e) {
    if (e.key !== 'Tab') return;
    if (!lightbox.classList.contains('visible')) return;
    var focusables = getLightboxFocusableElements();
    if (focusables.length === 0) return;
    var currentIdx = focusables.indexOf(document.activeElement);
    var nextIdx;
    if (e.shiftKey) {
      nextIdx = (currentIdx - 1 + focusables.length) % focusables.length;
    } else {
      nextIdx = (currentIdx + 1) % focusables.length;
    }
    e.preventDefault();
    focusables[nextIdx].focus();
  });

  // Keyboard navigation for lightbox
  document.addEventListener('keydown', function(e) {
    if (!lightbox.classList.contains('visible')) return;
    if (e.key === 'ArrowRight') showNextImage();
    else if (e.key === 'ArrowLeft') showPrevImage();
  });

  function initLightbox() {
    allImages = Array.from(document.querySelectorAll('.chapter-content img'));
    allImages.forEach(function(img) {
      img.style.cursor = 'zoom-in';
      img.addEventListener('click', function() { openLightbox(img.src, img.alt); });
    });
  }

  // ============================================================
  // Full-text Search (⌘K / Ctrl+K to open modal)
  // with platform-specific keyboard shortcut display
  // ============================================================
  var searchOverlay     = document.getElementById('search-overlay');
  var searchInput       = document.getElementById('search-input');
  var searchResultsList = document.getElementById('search-results-list');
  var searchCountLabel  = document.getElementById('search-count-label');
  var searchFocusIdx    = -1;
  var searchPrevFocus   = null;

  // Get all focusable elements within search modal
  function getSearchFocusableElements() {
    var focusableSelector = 'input, button, a, [tabindex]:not([tabindex="-1"])';
    var focusables = searchOverlay.querySelectorAll(focusableSelector);
    return Array.from(focusables).filter(function(el) {
      return el.offsetParent !== null && getComputedStyle(el).visibility !== 'hidden';
    });
  }

  function openSearch() {
    if (leftSidebar.classList.contains('mobile-open')) setSidebar(false, true);
    clearMatch();
    searchOverlay.classList.add('visible');
    searchPrevFocus = document.activeElement;
    searchInput.focus();
    searchInput.select();
  }

  // A second search can be cancelled while reading the first match. Make
  // the passage focusable again without adding a stop to the Tab order.
  function focusReadingTarget(target) {
    if (mainContent.contains(target) && target.tabIndex < 0 && !target.hasAttribute('tabindex')) {
      target.tabIndex = -1;
      target.addEventListener('blur', function() { target.removeAttribute('tabindex'); }, { once: true });
      target.focus({ preventScroll: true, focusVisible: false });
    } else {
      target.focus({ preventScroll: true });
    }
  }

  function closeSearch(restoreFocus = true) {
    if (!searchOverlay.classList.contains('visible')) return;
    searchOverlay.classList.remove('visible');
    selectResult(-1);
    if (restoreFocus && searchPrevFocus) focusReadingTarget(searchPrevFocus);
    searchPrevFocus = null;
  }

  var btnSearch = document.getElementById('btn-search');
  btnSearch.addEventListener('click', openSearch);
  document.getElementById('search-close').addEventListener('click', function() { closeSearch(); });

  // Add keyboard shortcut badge to search button
  var isMac = /Mac|iPhone|iPad|iPod/i.test(navigator.userAgent);
  var shortcutText = isMac ? '⌘K' : 'Ctrl+K';
  var shortcutBadge = document.createElement('span');
  shortcutBadge.className = 'search-shortcut-badge';
  shortcutBadge.textContent = shortcutText;
  btnSearch.appendChild(shortcutBadge);

  searchOverlay.addEventListener('click', function(e) {
    if (e.target === searchOverlay) closeSearch();
  });

  // Focus trap for search modal: handle Tab key to cycle within modal
  searchOverlay.addEventListener('keydown', function(e) {
    if (e.key !== 'Tab') return;
    var focusables = getSearchFocusableElements();
    if (focusables.length === 0) return;
    var currentIdx = focusables.indexOf(document.activeElement);
    var nextIdx;
    if (e.shiftKey) {
      nextIdx = (currentIdx - 1 + focusables.length) % focusables.length;
    } else {
      nextIdx = (currentIdx + 1) % focusables.length;
    }
    e.preventDefault();
    focusables[nextIdx].focus();
  });

  document.addEventListener('keydown', function(e) {
    if (e.isComposing || e.keyCode === 229) return;
    if ((e.ctrlKey || e.metaKey) && e.key === 'k') {
      e.preventDefault();
      searchOverlay.classList.contains('visible') ? closeSearch() : openSearch();
      return;
    }
    if (e.key === 'Escape') {
      if (lightbox.classList.contains('visible')) { closeLightbox(); return; }
      if (leftSidebar.classList.contains('mobile-open')) { setSidebar(false, true); return; }
      clearMatch();
      closeSearch();
      return;
    }
    if (currentMatch && !e.defaultPrevented && !e.target.closest?.('input, textarea, [contenteditable], [role="dialog"], #left-sidebar, #right-toc-nav') &&
        (['Home', 'End', 'PageUp', 'PageDown', 'ArrowUp', 'ArrowDown'].includes(e.key) ||
          (e.key === ' ' && !e.target.closest?.('button, summary')))) leaveMatch();
    if (!searchOverlay.classList.contains('visible') || e.target !== searchInput) return;
    if (e.key === 'ArrowDown') { e.preventDefault(); moveFocus(1); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); moveFocus(-1); }
    else if (e.key === 'Enter') { e.preventDefault(); activateFocused(); }
  });

  function moveFocus(delta) {
    if (searchFrame) { cancelAnimationFrame(searchFrame); doSearch(); }
    if (!searchResultsList.querySelector('.search-result')) return;
    selectResult(Math.max(0, Math.min(searchResultsList.children.length - 1, searchFocusIdx + delta)));
  }

  function selectResult(index) {
    var previous = searchResultsList.children[searchFocusIdx];
    previous?.classList.remove('focused');
    previous?.setAttribute('aria-selected', 'false');
    searchFocusIdx = index;
    var item = searchResultsList.children[index];
    if (!item) return searchInput.removeAttribute('aria-activedescendant');
    item.classList.add('focused');
    item.setAttribute('aria-selected', 'true');
    searchInput.setAttribute('aria-activedescendant', item.id);
    item.scrollIntoView({block: 'nearest'});
  }

  function activateFocused() {
    if (searchFrame) { cancelAnimationFrame(searchFrame); doSearch(); }
    var item = searchResultsList.querySelector('.search-result.focused') || searchResultsList.querySelector('.search-result');
    if (item) item.click();
  }

  // Only a place close by is glided to. The whole book would rush past on the
  // way to one farther off.
  function scrollMotion(distance) {
    return Math.abs(distance) > window.innerHeight * 1.5 || window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth';
  }

  var escapeRe = mdpress.escapeRegExp;
  var escapeText = mdpress.escapeHTML;

  // A section can be many screens long. Keep the words from this particular
  // excerpt in view as the reading pane changes width, until the reader moves on.
  var currentMatch, matchSize;
  var matchObserver = window.ResizeObserver && new ResizeObserver(function() { placeMatch(); });
  function clearMatch() {
    if (!currentMatch) return;
    currentMatch = null;
    matchSize = null;
    matchObserver?.disconnect();
    CSS.highlights?.delete('mdpress-search-current');
  }

  function paneSize() {
    return [mainContent.clientWidth, mainContent.clientHeight, mainContent.scrollHeight].join('/');
  }

  function placeMatch(heading) {
    if (!currentMatch) return;
    if (mdpress.movedInline(currentMatch)) return clearMatch();
    // Measuring Chinese lines briefly shortens the book. Finish it before
    // positioning the match, or WebKit can later clamp the pane's scrollTop.
    if (matchSize && matchSize !== paneSize()) mdpress.setPhraseLines();
    mdpress.revealInline(currentMatch);
    var box = currentMatch.getBoundingClientRect(), pane = readingArea(mainContent);
    matchSize = paneSize();
    if (!box.height) return clearMatch();
    var top = heading?.getBoundingClientRect().top;
    if (heading && top <= box.top && box.bottom - top + 24 <= pane.height) {
      mainContent.scrollTop += top - pane.top - 24;
    } else if (box.top < pane.top || box.bottom > pane.bottom) {
      mainContent.scrollTop += box.top - pane.top - Math.max(0, (pane.height - box.height) / 2);
    }
  }

  function leaveMatch() {
    // A wheel can already have moved the pane by the time resize arrives.
    // Keep that movement through the temporary height of unmeasured lines.
    if (matchSize !== paneSize()) {
      var top = mainContent.scrollTop;
      mdpress.setPhraseLines();
      mainContent.scrollTop = top;
    }
    clearMatch();
  }
  var finger;
  mainContent.addEventListener('touchstart', function(event) {
    finger = mdpress.singleTouch(event);
  }, { passive: true });
  function onReadingGesture(event) {
    if (mdpress.movesMatch(event, currentMatch, mainContent, finger)) leaveMatch();
  }
  mainContent.addEventListener('wheel', onReadingGesture, { passive: true });
  mainContent.addEventListener('touchmove', onReadingGesture, { passive: true });
  mainContent.addEventListener('scroll', function(event) {
    if (!currentMatch) return;
    if (event.target !== mainContent) {
      if (mdpress.movedInline(currentMatch)) clearMatch();
      return;
    }
    if (matchSize !== paneSize()) return;
    var box = currentMatch.getBoundingClientRect(), pane = readingArea(mainContent);
    if (box.bottom <= pane.top || box.top >= pane.bottom) clearMatch();
  }, { passive: true, capture: true });

  function showMatch(result) {
    closeSearch(false);
    startVisit('#' + encodeURIComponent(result.targetId));
    currentMatch = result.range;
    var start = currentMatch.startContainer.parentElement;
    mdpress.reveal(start);
    // Page Down needs focus inside the reading pane. Start at the matched
    // passage so Tab continues here instead of at the first link in the book.
    focusReadingTarget(start.closest('p, li, dt, dd, th, td, pre, .chapter-content > *, .chapter-title') || start);
    if (CSS.highlights) CSS.highlights.set('mdpress-search-current', new Highlight(currentMatch));
    placeMatch(result.heading);
    if (!currentMatch) return;
    matchObserver?.observe(mainContent);
    // An earlier chapter or the cover may grow as a late image arrives.
    for (var section of mainContent.children) matchObserver?.observe(section);
  }

  var searchFrame;
  function scheduleSearch(event) {
    selectResult(-1);
    searchResultsList.inert = true;
    cancelAnimationFrame(searchFrame);
    if (!event.isComposing) searchFrame = requestAnimationFrame(doSearch);
  }
  searchInput.addEventListener('input', scheduleSearch);
  searchInput.addEventListener('compositionend', scheduleSearch);

  function doSearch() {
    searchFrame = null;
    searchResultsList.inert = false;
    var query = searchInput.value.trim().replace(/\s+/g, ' ');
    var variants = mdpress.searchVariants(query);
    if (/^“.+”$|^".+"$/.test(query)) query = query.slice(1, -1).trim();
    searchResultsList.innerHTML = '';
    searchResultsList.scrollTop = 0;
    searchInput.setAttribute('aria-expanded', String(!!query));
    if (!query) { searchCountLabel.textContent = ''; return; }

    var firstWord = new RegExp(escapeRe(query.split(' ', 1)[0]), 'i');
    var literal = new RegExp(escapeRe(query), 'gi');
    // Look at titles before limiting the number of passages. A title can
    // occur dozens of times in earlier prose, or only in the contents.
    var exact = [], sections = [], chapterVariants = [], partial = [], nearby = [];
    var lower = query.toLowerCase();
    function collect(run, chapter, heading, title, list, variant) {
      var text = run.text, match, re = variant ? new RegExp(escapeRe(variant), 'gi') : literal;
      re.lastIndex = 0;
      while (list.length < 51 && (match = re.exec(text)) !== null) {
        var s = title ? 0 : Math.max(0, match.index - 40);
        var e = title ? text.length : Math.min(text.length, re.lastIndex + 40);
        list.push({
          chapter: chapter, heading: heading, title: heading.textContent.trim(),
          targetId: heading.id || chapter.id, titleMatch: title, approximate: !!variant,
          before: (s > 0 ? '…' : '') + text.slice(s, match.index),
          match: match[0], after: text.slice(re.lastIndex, e) + (e < text.length ? '…' : ''),
          range: mdpress.runRange(run, match.index, re.lastIndex)
        });
      }
    }
    mainContent.querySelectorAll('.chapter > .chapter-title, .chapter-content :is(h1,h2,h3,h4,h5,h6)[id]').forEach(function(heading) {
      var chapter = heading.closest('.chapter'), isChapter = heading.classList.contains('chapter-title');
      if (!isChapter && !firstWord.test(heading.textContent) && !variants.nearby(heading.textContent)) return;
      var number = heading.querySelector(':scope > .heading-number');
      var bare = (isChapter ? chapter.dataset.title : heading.textContent.slice(number?.textContent.length || 0));
      var title = bare.trim().replace(/\s+/g, ' ').toLowerCase();
      mdpress.textRuns(heading).forEach(function(run) {
        var full = lower === title || lower === run.text.toLowerCase();
        var alias = isChapter && variants.chapter(bare, run.text);
        var phrase = variants.nearby(run.text);
        if (alias) collect(run, chapter, heading, true, chapterVariants, alias);
        else if (phrase) collect(run, chapter, heading, true, nearby, phrase);
        else collect(run, chapter, heading, true, full ? (isChapter ? exact : sections) : partial);
      });
    });
    var results = exact.concat(sections, chapterVariants, partial);
    for (var chapter of mainContent.querySelectorAll('.chapter')) {
      if (results.length > 50) break;
      var content = chapter.querySelector('.chapter-content');
      if (!content) continue;
      var body = content.textContent;
      if (!firstWord.test(body) && !variants.nearby(body)) continue;
      var headings = content.querySelectorAll(':is(h1,h2,h3,h4,h5,h6)[id]');
      var headingIdx = -1;
      // Body text belongs to the last heading in document order. The
      // introduction before the first heading belongs to the chapter.
      for (var run of mdpress.textRuns(content)) {
        if (results.length > 50) break;
        var phrase = variants.nearby(run.text);
        if (!phrase && !firstWord.test(run.text)) continue;
        var node = run.nodes[0].node;
        while (headingIdx + 1 < headings.length &&
          (headings[headingIdx + 1].compareDocumentPosition(node) & Node.DOCUMENT_POSITION_FOLLOWING)) headingIdx++;
        var near = headings[headingIdx];
        if (near?.contains(node)) continue; // already collected above
        collect(run, chapter, near || chapter.querySelector('.chapter-title'), false, phrase ? nearby : results, phrase);
      }
    }
    results = results.concat(nearby);
    var capped = results.length > 50;
    if (capped) results.length = 50;
    searchCountLabel.textContent = (results.length === 1 ? __ui.resultsOne : __ui.results.replace('%d', results.length)) + (capped ? __ui.capped : '');

    if (!results.length) {
      searchResultsList.innerHTML = '<div class="search-no-results"><div class="search-no-results-title">' + escapeText(__ui.noResults) + '</div><div class="search-no-results-text">' + escapeText(__ui.noResultsHint) + '</div></div>';
      return;
    }

    results.forEach(function(r, i) {
      var div = document.createElement('div');
      div.className = 'search-result';
      div.id = 'mdpress:result-' + i;
      div.setAttribute('role', 'option');
      div.setAttribute('aria-selected', 'false');
      div.setAttribute('data-target', r.targetId);

      var titleContainer = document.createElement('div');
      titleContainer.className = 'search-result-header';

      var title = document.createElement('div');
      title.className = 'search-result-title';

      var context = document.createElement('div');
      context.className = 'search-result-context';
      // Names are meaningful to readers. IDs are neither unique labels
      // across editions nor a useful way to distinguish repeated headings.
      var path = [];
      var group = chapterLinks.get(r.chapter.id)?.closest('.toc-group');
      if (r.heading.classList.contains('chapter-title')) group = group?.parentElement.closest('.toc-group');
      while (group) {
        path.unshift(group.querySelector('.toc-link-chapter').textContent);
        group = group.parentElement.closest('.toc-group');
      }
      if (r.titleMatch) path.push(__ui.titleMatch);
      if (r.approximate) path.push(__ui.approximate);
      context.textContent = path.join(' › ');

      titleContainer.appendChild(title);
      titleContainer.appendChild(context);

      var excerpt = document.createElement('div');
      excerpt.className = 'search-result-excerpt';
      var mark = document.createElement('mark');
      mark.textContent = r.match;
      if (r.titleMatch) {
        title.append(r.before, mark, r.after);
        var next = r.heading.nextElementSibling;
        if (next?.classList.contains('chapter-content')) next = next.firstElementChild;
        if (next?.matches('p')) {
          var intro = next.textContent.trim();
          excerpt.textContent = intro.length > 90 ? intro.slice(0, 90) + '…' : intro;
        }
      } else {
        title.textContent = r.title;
        excerpt.append(r.before, mark, r.after);
      }

      div.appendChild(titleContainer);
      div.appendChild(excerpt);
      div.addEventListener('click', function() {
        showMatch(r);
      });
      searchResultsList.appendChild(div);
    });
  }

  // ============================================================
  // Back-to-top button
  // ============================================================
  document.getElementById('back-to-top').addEventListener('click', function() {
    clearMatch();
    // Scroll the pane that actually scrolls; window.scrollTo is a no-op here.
    scrollContainer().scrollTo({ top: 0, behavior: scrollMotion(scrollContainer().scrollTop) });
  });

  // ============================================================
  // Initialization: run all enhancements when DOM is ready
  // ============================================================
  function init() {
    initScrollSpy();
    initSmoothNav();
    enhanceCodeBlocks();
    transformCallouts();
    styleExpandableSections();
    wrapTables();
    mdpress.wrapPhrases(document.getElementById('main-content'));
    initLightbox();
    onScroll(); // Initialize progress bar and TOC highlight
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', init);
  } else {
    init();
  }
