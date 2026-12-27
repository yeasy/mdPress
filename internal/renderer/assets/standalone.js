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

  function setSidebar(open) {
    var mobile = mobileSidebar.matches;
    if (!mobile) desktopCollapsed = !open;
    sidebarButton.setAttribute('aria-expanded', String(open));
    leftSidebar.classList.toggle('mobile-open', mobile && open);
    sidebarOverlay.classList.toggle('visible', mobile && open);
    leftSidebar.classList.toggle('sidebar-collapsed', !mobile && !open);
    mainContent.classList.toggle('left-expanded', !mobile && !open);
    // Settle the width now, before a scroll following the click can arrive.
    if (currentMatch) placeMatch();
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
    setSidebar(sidebarButton.getAttribute('aria-expanded') !== 'true');
  });

  sidebarOverlay.addEventListener('click', function() { setSidebar(false); });

  // Auto-close sidebar on mobile when link is clicked
  leftSidebar.addEventListener('click', function(e) {
    if (e.target.closest('a') && mobileSidebar.matches) {
      saveSidebarScroll();
      setSidebar(false);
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
      var pane = scrollContainer(), line = Math.max(0, pane.getBoundingClientRect().top) + 64;
      // The last sections of a book can be too short to reach the line.
      if (pane.scrollTop > 0 && pane.scrollTop + pane.clientHeight >= pane.scrollHeight - 2) line = pane.getBoundingClientRect().bottom;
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
    clearMatch();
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
      clearMatch();
      closeSearch();
      return;
    }
    if (currentMatch && !e.defaultPrevented && !e.target.closest?.('input, textarea, [contenteditable], [role="dialog"], #left-sidebar, #right-toc-nav') &&
        (['Home', 'End', 'PageUp', 'PageDown', 'ArrowUp', 'ArrowDown'].includes(e.key) ||
          (e.key === ' ' && !e.target.closest?.('button, summary')))) leaveMatch();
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
    if (item) item.click();
  }

  // Only a place close by is glided to. The whole book would rush past on the
  // way to one farther off.
  function scrollMotion(distance) {
    return Math.abs(distance) > window.innerHeight * 1.5 || window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth';
  }

  function scrollToId(id) {
    var el = document.getElementById(id);
    if (!el) return null;
    clearMatch();
    // The chapter pane scrolls independently of the viewport. Its headings
    // and chapters already provide their own scroll margins.
    el.scrollIntoView({ block: 'start', behavior: scrollMotion(el.getBoundingClientRect().top) });
    // A book that fits on the screen never sends a scroll event.
    if (mainContent.scrollHeight <= mainContent.clientHeight) syncActive(el);
    return el;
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
    var box = currentMatch.getBoundingClientRect(), pane = mainContent.getBoundingClientRect();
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
    var box = currentMatch.getBoundingClientRect(), pane = mainContent.getBoundingClientRect();
    if (box.bottom <= pane.top || box.top >= pane.bottom) clearMatch();
  }, { passive: true, capture: true });

  function showMatch(result) {
    closeSearch();
    currentMatch = result.range;
    var start = currentMatch.startContainer.parentElement;
    mdpress.reveal(start);
    if (CSS.highlights) CSS.highlights.set('mdpress-search-current', new Highlight(currentMatch));
    placeMatch(result.heading);
    if (!currentMatch) return;
    matchObserver?.observe(mainContent);
    // An earlier chapter or the cover may grow as a late image arrives.
    for (var section of mainContent.children) matchObserver?.observe(section);
  }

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
    var query = searchInput.value.trim().replace(/\s+/g, ' ');
    searchResultsList.innerHTML = '';
    searchResultsList.scrollTop = 0;
    if (!query) { searchCountLabel.textContent = ''; return; }

    var firstWord = new RegExp(escapeRe(query.split(' ', 1)[0]), 'i');
    var re = new RegExp(escapeRe(query), 'gi');
    var results = [];

    document.querySelectorAll('.chapter').forEach(function(chapter) {
      if (results.length >= 50) return;
      var content = chapter.querySelector('.chapter-content');
      if (!content) return;

      // Raw text can contain a newline or a <br> between the words.
      // Check the first word cheaply, then the phrase in the normalized runs.
      if (!firstWord.test(content.textContent)) return;
      re.lastIndex = 0;
      var runs = mdpress.textRuns(content);

      // The result for a body-text match is the section it sits in: the
      // nearest heading at or before it in document order. closest() only
      // looks at ancestors, and a paragraph is never inside its heading, so
      // every body match used to resolve to the top of the chapter.
      var headings = content.querySelectorAll('h1[id],h2[id],h3[id],h4[id],h5[id],h6[id]');
      var headingIdx = -1;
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
          var e = Math.min(text.length, re.lastIndex + 40);

          var nearH = headingIdx >= 0 ? headings[headingIdx] : null;
          var itemTitle  = nearH ? nearH.textContent : (chapter.querySelector('.chapter-content h1, .chapter-content h2, .chapter-content h3') || {textContent: chapter.id}).textContent;
          var targetId   = nearH ? nearH.id : chapter.id;

          // Two occurrences can share a heading and the entire excerpt.
          // Mark only the occurrence the reader will reach by choosing it.
          results.push({
            title: itemTitle, targetId: targetId, heading: nearH || chapter,
            before: (s > 0 ? '…' : '') + text.slice(s, match.index),
            match: match[0], after: text.slice(re.lastIndex, e) + (e < text.length ? '…' : ''),
            range: mdpress.runRange(runs[i], match.index, re.lastIndex)
          });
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
      var mark = document.createElement('mark');
      mark.textContent = r.match;
      excerpt.append(r.before, mark, r.after);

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
