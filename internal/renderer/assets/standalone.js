  'use strict';

  // ============================================================
  // Theme Management: toggle (light / warm paper / dark / system)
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
    themeBtn.classList.add('icon-rotating');
    setTimeout(function() { themeBtn.classList.remove('icon-rotating'); }, 300);
  }

  themeBtn.addEventListener('click', function() {
    var idx = themes.indexOf(currentTheme);
    applyTheme(themes[(idx + 1) % themes.length]);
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
  var sidebarHidden = false;
  var SIDEBAR_SCROLL_PREFIX = 'mdpress-sidebar-scroll-';
  // Layout can change the active chapter several times without the reader
  // moving. Keep their place in the sidebar until the reading pane moves.
  var readingTopAtSidebarScroll = null;

  function keepSidebarPosition() {
    readingTopAtSidebarScroll = mainContent.scrollTop;
  }
  // Resizing the cover can change scrollTop while the same text stays put.
  window.addEventListener('resize', keepSidebarPosition);

  function isMobile() { return window.innerWidth <= 768; }

  function showSidebar() {
    sidebarHidden = false;
    if (isMobile()) {
      leftSidebar.classList.add('mobile-open');
      sidebarOverlay.classList.add('visible');
    } else {
      leftSidebar.classList.remove('sidebar-collapsed');
      mainContent.classList.remove('left-expanded');
    }
  }

  function hideSidebar() {
    sidebarHidden = true;
    if (isMobile()) {
      leftSidebar.classList.remove('mobile-open');
      sidebarOverlay.classList.remove('visible');
    } else {
      leftSidebar.classList.add('sidebar-collapsed');
      mainContent.classList.add('left-expanded');
    }
  }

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

  document.getElementById('btn-sidebar').addEventListener('click', function() {
    sidebarHidden ? showSidebar() : hideSidebar();
  });

  sidebarOverlay.addEventListener('click', hideSidebar);

  // Auto-close sidebar on mobile when link is clicked
  leftSidebar.addEventListener('click', function(e) {
    if (e.target.tagName === 'A' && isMobile()) {
      saveSidebarScroll();
      hideSidebar();
    }
  });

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

  // Expand subsection list with max-height animation
  function expandTocGroup(children, btn) {
    if (!children.hidden && children.style.maxHeight === '') return; // already expanded
    // If a collapse transition is in progress, force-complete it first
    if (children.style.maxHeight === '0' || children.style.maxHeight === '0px') {
      children.setAttribute('hidden', '');
      children.style.maxHeight = '';
    }
    children.style.maxHeight = '0';
    children.removeAttribute('hidden');
    void children.offsetHeight;
    children.style.maxHeight = children.scrollHeight + 'px';
    if (btn) btn.setAttribute('aria-expanded', 'true');
    children.addEventListener('transitionend', function onEnd() {
      children.removeEventListener('transitionend', onEnd);
      if (!children.hidden) children.style.maxHeight = '';
    });
  }

  // Collapse subsection list with max-height animation
  function collapseTocGroup(children, btn) {
    if (children.hidden) return; // already collapsed
    // If an expand transition is in progress, force-complete it first
    if (children.style.maxHeight !== '' && children.style.maxHeight !== '0' && children.style.maxHeight !== '0px') {
      children.style.maxHeight = '';
    }
    children.style.maxHeight = children.scrollHeight + 'px';
    void children.offsetHeight;
    children.style.maxHeight = '0';
    if (btn) btn.setAttribute('aria-expanded', 'false');
    children.addEventListener('transitionend', function onEnd() {
      children.removeEventListener('transitionend', onEnd);
      children.setAttribute('hidden', '');
      children.style.maxHeight = '';
    });
  }

  document.querySelectorAll('.toc-toggle').forEach(function(btn) {
    btn.addEventListener('click', function(e) {
      e.stopPropagation();
      var item = btn.closest('.toc-group');
      var children = item ? item.querySelector(':scope > .toc-children') : null;
      if (!children) return;
      var expanded = btn.getAttribute('aria-expanded') === 'true';
      if (expanded) {
        collapseTocGroup(children, btn);
      } else {
        expandTocGroup(children, btn);
      }
    });
  });

  // ============================================================
  // Smooth scroll: intercept TOC links and chapter nav clicks
  // with offset for sticky header and highlight flash effect
  // ============================================================
  function handleAnchorClick(e) {
    var href = this.getAttribute('href');
    if (!href || href.charAt(0) !== '#') return;
    var targetEl = scrollToId(href.slice(1));
    if (!targetEl) return;
    e.preventDefault();

    // Update address bar hash without triggering default jump
    if (history.pushState) history.pushState(null, '', href);

    // Add brief highlight flash after scroll completes
    setTimeout(function() {
      targetEl.classList.add('highlight-flash');
      setTimeout(function() {
        targetEl.classList.remove('highlight-flash');
      }, 1500);
    }, 300);
  }

  function initSmoothNav() {
    // Sidebar TOC links.
    document.querySelectorAll('#sidebar-nav .toc-link').forEach(function(link) {
      link.addEventListener('click', handleAnchorClick);
    });
    // Previous/next chapter navigation buttons.
    document.querySelectorAll('.chapter-nav a[href^="#"]').forEach(function(link) {
      link.addEventListener('click', handleAnchorClick);
    });
  }

  // ============================================================
  // Scroll Spy: highlight left TOC + update right TOC.
  // Uses IntersectionObserver so updates fire only when elements enter or
  // leave the observation zone, eliminating per-frame flicker that occurs
  // with scroll-event polling during smooth navigation.
  // ============================================================
  var activeChapterId = '';
  var activeHeadingId = '';

  function initScrollSpy() {
    var chapters = Array.from(document.querySelectorAll('.chapter'));
    var headings = Array.from(
      document.querySelectorAll('.chapter-content h1[id], .chapter-content h2[id], .chapter-content h3[id], .chapter-content h4[id]')
    );

    // Pre-map each heading to its parent chapter id for O(1) lookup.
    headings.forEach(function(h) {
      h._chapterId = h.closest('.chapter') ? h.closest('.chapter').id : '';
    });

    // Visibility state: true when element is inside the observation zone.
    var visibleHeadings = {};
    var visibleChapters = {};

    // Determine which chapter/heading is currently active and push updates
    // to the left and right TOC components only when the state actually changes.
    function syncActive() {
      // The topmost visible heading (first in DOM order) wins.
      var newHeadingId = '';
      var newChapterId = '';
      for (var i = 0; i < headings.length; i++) {
        if (visibleHeadings[headings[i].id]) {
          newHeadingId = headings[i].id;
          newChapterId = headings[i]._chapterId;
          break;
        }
      }
      // No heading in zone — fall back to the topmost visible chapter.
      if (!newChapterId) {
        for (var j = 0; j < chapters.length; j++) {
          if (visibleChapters[chapters[j].id]) { newChapterId = chapters[j].id; break; }
        }
        if (!newChapterId && chapters.length > 0) newChapterId = chapters[0].id;
      }

      if (newChapterId !== activeChapterId || newHeadingId !== activeHeadingId) {
        activeChapterId = newChapterId;
        activeHeadingId = newHeadingId;
        updateLeftTOC(newChapterId, newHeadingId);
        updateRightTOC(newChapterId, newHeadingId);
      }
    }

    // Observe headings in a band from 80 px below the viewport top (below
    // the fixed toolbar) down to 50 % up from the bottom.  The observer
    // fires only on entry/exit — not on every scroll frame.
    var headingObserver = new IntersectionObserver(function(entries) {
      entries.forEach(function(e) { visibleHeadings[e.target.id] = e.isIntersecting; });
      syncActive();
    }, { rootMargin: '-80px 0px -50% 0px', threshold: 0 });

    headings.forEach(function(h) { headingObserver.observe(h); });

    // Observe chapters with a wider band to handle chapters that have no headings.
    var chapterObserver = new IntersectionObserver(function(entries) {
      entries.forEach(function(e) { visibleChapters[e.target.id] = e.isIntersecting; });
      syncActive();
    }, { rootMargin: '-80px 0px -20% 0px', threshold: 0 });

    chapters.forEach(function(ch) { chapterObserver.observe(ch); });
  }

  // Update left TOC highlight
  function updateLeftTOC(chapterId, headingId) {
    var activeTarget = headingId || chapterId;
    document.querySelectorAll('#sidebar-nav .toc-link').forEach(function(link) {
      var target = link.getAttribute('data-target');
      link.classList.toggle('active', target === activeTarget);
    });

    // Expand section groups containing active links
    var activeLink = document.querySelector('#sidebar-nav .toc-link.active');
    if (activeLink) {
      var group = activeLink.closest('.toc-group');
      while (group) {
        var toggle = group.querySelector(':scope > .toc-row > .toc-toggle');
        var children = group.querySelector(':scope > .toc-children');
        if (toggle && children && children.hidden) {
          expandTocGroup(children, toggle);
        }
        var parent = group.parentElement;
        group = parent ? parent.closest('.toc-group') : null;
      }

      // Nothing moves the sidebar before this first runs but the reader, whose
      // scroll may not have been reported yet.
      if (readingTopAtSidebarScroll === null && leftSidebar.scrollTop > 0) keepSidebarPosition();
      if (mainContent.scrollTop !== readingTopAtSidebarScroll) {
        activeLink.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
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

  // onScroll handles reading progress bar (GPU-accelerated with transform)
  // and back-to-top button. Chapter/heading tracking uses IntersectionObserver.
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
    requestAnimationFrame(function() { onScroll(); rafPending = false; });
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
  // Callout boxes: convert specific blockquote formats to colored callouts
  //
  // Supported formats (in Markdown):
  //   > **Note**: content
  //   > **Warning**: content
  //   > **Tip**: content
  //   > **Important**: content
  // ============================================================
  var CALLOUT_MAP = {
    'Note':      { type: 'note',      icon: 'ℹ️' },
    'Warning':   { type: 'warning',   icon: '⚠️' },
    'Tip':       { type: 'tip',       icon: '💡' },
    'Important': { type: 'important', icon: '❗' },
    'Danger':    { type: 'important', icon: '🚨' },
    '注意':      { type: 'note',      icon: 'ℹ️' },
    '警告':      { type: 'warning',   icon: '⚠️' },
    '提示':      { type: 'tip',       icon: '💡' },
    '重要':      { type: 'important', icon: '❗' },
  };

  function transformCallouts() {
    document.querySelectorAll('.chapter-content blockquote').forEach(function(bq) {
      var firstP = bq.querySelector('p:first-child');
      if (!firstP) return;

      var firstStrong = firstP.querySelector('strong:first-child');
      if (!firstStrong) return;

      var keyword = firstStrong.textContent.replace(/:$/, '').trim();
      var info    = CALLOUT_MAP[keyword];
      if (!info)  return;

      // Build callout container
      var callout = document.createElement('div');
      callout.className = 'callout callout-' + info.type;

      var icon = document.createElement('span');
      icon.className = 'callout-icon';
      icon.setAttribute('aria-hidden', 'true');
      icon.textContent = info.icon;

      var body = document.createElement('div');
      body.className = 'callout-body';

      // Clean up strong tag and following colons/spaces
      firstStrong.remove();
      var firstTextNode = firstP.firstChild;
      if (firstTextNode && firstTextNode.nodeType === 3) {
        firstTextNode.textContent = firstTextNode.textContent.replace(/^[:\s]+/, '');
      }

      // Move blockquote content into body
      while (bq.firstChild) body.appendChild(bq.firstChild);

      callout.appendChild(icon);
      callout.appendChild(body);
      bq.parentNode.replaceChild(callout, bq);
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
    // standalone_web_reset.css). A run with no space or punctuation longer
    // than this would hold its column wider than a phone, so that cell
    // breaks inside the run: between words, or between characters where
    // mdpress.wrapPhrases cannot tell them apart.
    var longCJKRun = /[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}]{25,}/u;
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
    searchOverlay.classList.add('visible');
    searchPrevFocus = document.activeElement;
    searchInput.focus();
    searchInput.select();
  }

  function closeSearch() {
    searchOverlay.classList.remove('visible');
    searchFocusIdx = -1;
    if (searchPrevFocus && typeof searchPrevFocus.focus === 'function') {
      searchPrevFocus.focus({ preventScroll: true });
    }
  }

  var btnSearch = document.getElementById('btn-search');
  btnSearch.addEventListener('click', openSearch);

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
      closeSearch();
      return;
    }
    if (!searchOverlay.classList.contains('visible')) return;
    if (e.key === 'ArrowDown') { e.preventDefault(); moveFocus(1); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); moveFocus(-1); }
    else if (e.key === 'Enter') { e.preventDefault(); activateFocused(); }
  });

  function moveFocus(delta) {
    var items = searchResultsList.querySelectorAll('.search-result');
    if (!items.length) return;
    searchFocusIdx = Math.max(0, Math.min(items.length - 1, searchFocusIdx + delta));
    items.forEach(function(item, i) { item.classList.toggle('focused', i === searchFocusIdx); });
    items[searchFocusIdx].scrollIntoView({block: 'nearest'});
  }

  function activateFocused() {
    if (searchFrame) { cancelAnimationFrame(searchFrame); doSearch(); }
    var item = searchResultsList.querySelector('.search-result.focused') || searchResultsList.querySelector('.search-result');
    if (item) {
      scrollToId(item.getAttribute('data-target'));
      closeSearch();
    }
  }

  function scrollToId(id) {
    var el = document.getElementById(id);
    if (!el) return null;
    // The chapter pane scrolls independently of the viewport. Its headings
    // and chapters already provide their own scroll margins.
    var byMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth';
    el.scrollIntoView({ block: 'start', behavior: byMotion });
    return el;
  }

  var escapeRe = mdpress.escapeRegExp;
  var escapeText = mdpress.escapeHTML;
  var highlightText = mdpress.highlightText;

  var searchFrame;
  function scheduleSearch(event) {
    searchFocusIdx = -1;
    cancelAnimationFrame(searchFrame);
    if (!event.isComposing) searchFrame = requestAnimationFrame(doSearch);
  }
  searchInput.addEventListener('input', scheduleSearch);
  searchInput.addEventListener('compositionend', scheduleSearch);

  function doSearch() {
    searchFrame = null;
    var query = searchInput.value.trim();
    searchResultsList.innerHTML = '';
    if (!query) { searchCountLabel.textContent = ''; return; }

    var re = new RegExp(escapeRe(query), 'gi');
    var results = [];

    document.querySelectorAll('.chapter').forEach(function(chapter) {
      if (results.length >= 50) return;
      var content = chapter.querySelector('.chapter-content');
      if (!content) return;

      // Reject whole chapters in the browser before walking individual
      // nodes. The node pass still decides exact excerpts and heading IDs.
      re.lastIndex = 0;
      if (!re.test(content.textContent)) return;
      re.lastIndex = 0;
      var runs = mdpress.textRuns(content);

      // The result for a body-text match is the section it sits in: the
      // nearest heading at or before it in document order. closest() only
      // looks at ancestors, and a paragraph is never inside its heading, so
      // every body match used to resolve to the top of the chapter.
      var headings = content.querySelectorAll('h1[id],h2[id],h3[id],h4[id],h5[id],h6[id]');
      var headingIdx = -1;
      var seen = new Set();
      for (var i = 0; i < runs.length && results.length < 50; i++) {
        var text = runs[i].text, node = runs[i].nodes[0].node;
        if (!re.test(text)) continue;
        re.lastIndex = 0;
        var tag = node.parentElement?.tagName;
        if (tag === 'SCRIPT' || tag === 'STYLE') continue;
        while (headingIdx + 1 < headings.length) {
          var nextH = headings[headingIdx + 1];
          if (nextH.contains(node) || (nextH.compareDocumentPosition(node) & Node.DOCUMENT_POSITION_FOLLOWING)) {
            headingIdx++;
          } else {
            break;
          }
        }
        var match;
        while ((match = re.exec(text)) !== null && results.length < 50) {
          var s = Math.max(0, match.index - 40);
          var e = Math.min(text.length, match.index + query.length + 40);
          var excerpt = (s > 0 ? '…' : '') + text.slice(s, e) + (e < text.length ? '…' : '');

          var nearH = headingIdx >= 0 ? headings[headingIdx] : null;
          var itemTitle  = nearH ? nearH.textContent : (chapter.querySelector('.chapter-content h1, .chapter-content h2, .chapter-content h3') || {textContent: chapter.id}).textContent;
          var targetId   = nearH ? nearH.id : chapter.id;

          var key = targetId + '|' + excerpt.slice(0, 20);
          if (!seen.has(key)) {
            seen.add(key);
            results.push({ title: itemTitle, excerpt: excerpt, targetId: targetId });
          }
        }
        re.lastIndex = 0;
      }
    });

    searchCountLabel.textContent = (results.length === 1 ? __ui.resultsOne : __ui.results.replace('%d', results.length)) + (results.length >= 50 ? __ui.capped : '');

    if (!results.length) {
      searchResultsList.innerHTML = '<div class="search-no-results"><div class="search-no-results-title">' + escapeText(__ui.noResults) + '</div><div class="search-no-results-text">' + escapeText(__ui.noResultsHint) + '</div></div>';
      return;
    }

    results.forEach(function(r, i) {
      var div = document.createElement('div');
      div.className = 'search-result';
      div.setAttribute('data-target', r.targetId);

      var titleContainer = document.createElement('div');
      titleContainer.className = 'search-result-header';

      var title = document.createElement('div');
      title.className = 'search-result-title';
      title.textContent = r.title;

      var context = document.createElement('div');
      context.className = 'search-result-context';
      context.textContent = '→ ' + r.targetId;

      titleContainer.appendChild(title);
      titleContainer.appendChild(context);

      var excerpt = document.createElement('div');
      excerpt.className = 'search-result-excerpt';
      excerpt.innerHTML = highlightText(r.excerpt, query);

      div.appendChild(titleContainer);
      div.appendChild(excerpt);
      div.addEventListener('click', function() {
        scrollToId(r.targetId);
        closeSearch();
      });
      searchResultsList.appendChild(div);
    });
  }

  // ============================================================
  // Back-to-top button with smooth fade and scroll animation
  // ============================================================
  document.getElementById('back-to-top').addEventListener('click', function() {
    // Scroll the pane that actually scrolls; window.scrollTo is a no-op here.
    scrollContainer().scrollTo({ top: 0, behavior: 'smooth' });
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
