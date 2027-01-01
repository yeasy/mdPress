// The shelf works without this: it adds search, order, reading places and keys.
(function () {
  'use strict';
  var root = document.documentElement;
  var list = document.getElementById('books'), reading = document.getElementById('reading');
  var search = document.getElementById('search'), nothing = document.getElementById('nothing');
  var sort = document.getElementById('sort'), view = document.getElementById('view'), theme = document.getElementById('theme');
  var key = 'mdpress-shelf:' + list.dataset.key;
  var order = [];  // The sections as the folder has them, and the books of each.

  function kept(name) { try { return localStorage.getItem(name); } catch (e) { return null; } }
  function keep(name, value) { try { localStorage.setItem(name, value); } catch (e) { /* For this visit only. */ } }
  function places() {
    try { return JSON.parse(kept(key)) || {}; } catch (e) { return {}; }
  }
  function all() { return Array.prototype.slice.call(list.querySelectorAll('.book')); }
  function element(tag, name, text) {
    var made = document.createElement(tag);
    if (name) made.className = name;
    if (text) made.textContent = text;
    return made;
  }

  function percent(place) {
    return Math.min(100, Math.max(1, Math.floor(100 * place.number / Math.max(1, place.of))));
  }
  function progress(place) {
    var read = percent(place);
    return place.of > 1 && read === 100 ? reading.dataset.done : reading.dataset.at.replace('%d', read).replace('%%', '%');
  }
  function bar(place) {
    var line = element('span', 'bar');
    line.style.setProperty('--read', percent(place) + '%');
    line.append(element('span'));
    return line;
  }
  function address(book, place) {
    var base = book.dataset.home;
    // Only a chapter below the book: what is kept must not lead elsewhere.
    return /^[^/\\:][^\\:]*$/.test(place.page) ? base + place.page : base;
  }

  // Shows what was read, in the list and above it.
  function showPlaces() {
    var noted = places(), recent = [];
    all().forEach(function (book) {
      var place = noted[book.dataset.id];
      var line = book.querySelector('.bar'), meta = book.querySelector('.meta');
      book.dataset.home = book.dataset.home || book.getAttribute('href');
      meta.dataset.plain = meta.dataset.plain || meta.textContent;
      line.hidden = !place;
      meta.textContent = place ? progress(place) : meta.dataset.plain;
      book.setAttribute('href', place ? address(book, place) : book.dataset.home);
      if (!place) return;
      line.style.setProperty('--read', percent(place) + '%');
      recent.push({ book: book, place: place });
    });
    recent.sort(function (a, b) { return b.place.at - a.place.at; });
    sort.hidden = !recent.length;
    reading.textContent = '';
    recent.slice(0, 3).forEach(function (entry, at) {
      var title = entry.book.querySelector('.title').textContent;
      var cover = entry.book.querySelector('.cover').cloneNode(true);
      var words = element('span', 'words');
      // The first page is often called like its book.
      var chapter = element('span', 'chapter', entry.place.title === title ? '' : entry.place.title);
      cover.querySelectorAll('img').forEach(function (picture) { picture.loading = 'eager'; });
      if (at === 0) {
        var last = element('div', 'last'), name = element('h2', 'title', title), line = element('span', 'at');
        var go = element('a', 'button', reading.dataset.button);
        go.href = entry.book.href;
        go.dataset.id = entry.book.dataset.id;
        go.setAttribute('aria-label', reading.dataset.button + ' ' + title);
        line.append(bar(entry.place), progress(entry.place));
        words = element('div', 'words');
        words.append(name, chapter, line, go);
        last.append(cover, words);
        reading.append(last);
        return;
      }
      var before = reading.querySelector('.before') || reading.appendChild(element('div', 'before'));
      var link = element('a');
      link.href = entry.book.href;
      link.dataset.id = entry.book.dataset.id;
      words.append(element('span', 'title', title), chapter, bar(entry.place));
      link.append(cover, words);
      before.append(link);
    });
    showOrder(recent);
    showFound();
  }

  function byRecent() { return !sort.hidden && kept('mdpress-shelf-order') === 'recent'; }
  function showOrder(recent) {
    var flat = byRecent();
    sort.querySelector('span').textContent = flat ? sort.dataset.recent : sort.dataset.name;
    order.forEach(function (group) {
      group.items.forEach(function (item) { group.list.append(item); });
    });
    if (flat) {
      var first = order[0].list;
      order.forEach(function (group) { group.items.forEach(function (item) { first.append(item); }); });
      recent.slice().reverse().forEach(function (entry) { first.prepend(entry.book.parentNode); });
    }
    order.forEach(function (group) {
      var heading = group.section.querySelector('h2');
      if (heading) heading.hidden = flat;
    });
  }

  // Every word has to be in the title or in the names of the folders.
  function showFound() {
    var words = search.value.toLowerCase().split(/\s+/).filter(Boolean), found = 0;
    all().forEach(function (book) {
      var fits = words.every(function (word) { return book.dataset.words.indexOf(word) >= 0; });
      book.parentNode.hidden = !fits;
      if (fits) found++;
    });
    order.forEach(function (group) { group.section.hidden = !group.list.querySelector('li:not([hidden])'); });
    reading.hidden = !reading.firstChild || words.length > 0;
    nothing.hidden = found > 0 || !words.length;
  }

  function takeList() {
    order = Array.prototype.map.call(list.querySelectorAll('.group'), function (section) {
      var books = section.querySelector('.books');
      return { section: section, list: books, items: Array.prototype.slice.call(books.children) };
    });
    if (order.length) showPlaces();
  }

  // Takes up books that were added, renamed or given a new cover since.
  var asking = false;
  function refresh() {
    if (asking || document.hidden) return;
    asking = true;
    fetch('/__mdpress_shelf/books?revision=' + list.dataset.revision, { cache: 'no-store' }).then(function (answer) {
      if (answer.status !== 200) return;
      return answer.text().then(function (html) {
        var at = document.activeElement && document.activeElement.dataset.id;
        list.innerHTML = html;
        list.dataset.revision = answer.headers.get('X-Mdpress-Revision');
        var count = document.querySelector('.count'), empty = document.querySelector('.empty');
        count.textContent = count.textContent.replace(/\d+/, all().length);
        if (empty) empty.hidden = all().length > 0;
        takeList();
        var again = at && all().filter(function (book) { return book.dataset.id === at; })[0];
        if (again) again.focus({ preventScroll: true });
      });
    }).catch(function () { /* The server has stopped; the shelf stays. */ }).then(function () { asking = false; });
  }

  function label(button, text) { button.title = text; button.setAttribute('aria-label', text); }
  function showTools() {
    label(view, root.dataset.view === 'list' ? view.dataset.list : view.dataset.grid);
    label(theme, root.dataset.theme === 'dark' ? theme.dataset.dark : theme.dataset.light);
  }
  view.addEventListener('click', function () {
    if (root.dataset.view === 'list') delete root.dataset.view; else root.dataset.view = 'list';
    keep('mdpress-shelf-view', root.dataset.view || 'grid');
    showTools();
  });
  sort.addEventListener('click', function () {
    keep('mdpress-shelf-order', byRecent() ? 'name' : 'recent');
    showPlaces();
  });
  theme.addEventListener('click', function () {
    // The same choice the pages of the books read.
    var now = root.dataset.theme === 'dark' ? 'light' : 'dark';
    if (now === 'dark') root.dataset.theme = now; else delete root.dataset.theme;
    keep('mdpress-theme', now);
    if (/^(localhost|127\.0\.0\.1|\[::1\])$/.test(location.hostname)) {
      document.cookie = 'mdpress-theme=' + now + '; path=/; max-age=31536000; samesite=lax';
    }
    showTools();
  });

  search.addEventListener('input', showFound);
  search.addEventListener('keydown', function (e) {
    if (e.isComposing) return;
    var first = all().filter(function (book) { return !book.parentNode.hidden; })[0];
    if (e.key === 'Escape') { search.value = ''; showFound(); search.blur(); }
    else if (e.key === 'ArrowDown' && first) { e.preventDefault(); first.focus(); }
    else if (e.key === 'Enter' && first && search.value.trim()) first.click();
  });
  document.addEventListener('keydown', function (e) {
    if (e.ctrlKey || e.metaKey || e.altKey || e.isComposing || e.target === search) return;
    if (e.key === '/') { e.preventDefault(); search.focus(); search.select(); return; }
    var way = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key];
    var books = all().filter(function (book) { return book.getClientRects().length; });
    var at = books.indexOf(document.activeElement);
    if (!way || !books.length) return;
    if (at < 0) {
      if (document.activeElement !== document.body) return;
      e.preventDefault(); books[0].focus(); return;
    }
    e.preventDefault();
    var next = books[at + way[0]];
    if (way[1]) {
      var here = books[at].getBoundingClientRect(), best = Infinity;
      next = null;
      books.forEach(function (book) {
        var box = book.getBoundingClientRect(), down = (box.top - here.top) * way[1];
        var far = down * 4 + Math.abs(box.left - here.left);
        if (down > 8 && far < best) { best = far; next = book; }
      });
      if (!next && way[1] < 0) next = search;
    }
    if (next) next.focus();
  });

  // A press on a cover begins the work, and the cover leads over to the book.
  document.addEventListener('pointerdown', function (e) {
    var link = e.target.closest && e.target.closest('a[data-id]');
    if (link && e.button === 0) fetch('/__mdpress_shelf/open?book=' + encodeURIComponent(link.dataset.id), { cache: 'no-store' }).catch(function () {});
  });
  document.addEventListener('click', function (e) {
    var link = e.target.closest && e.target.closest('a[data-id]');
    if (!link || e.ctrlKey || e.metaKey || e.shiftKey) return;
    var from = link.matches('.button') ? link.closest('.last') : link;
    from.classList.add('opened');
  });
  addEventListener('pageshow', function (e) {
    document.querySelectorAll('.opened').forEach(function (from) { from.classList.remove('opened'); });
    if (e.persisted) { if (order.length) showPlaces(); refresh(); }
  });
  document.addEventListener('visibilitychange', refresh);

  showTools();
  takeList();
  refresh();
})();
