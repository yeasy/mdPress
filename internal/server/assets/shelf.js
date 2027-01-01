// The shelf works without this: it adds search, order, reading places and keys.
(function () {
  'use strict';
  var root = document.documentElement;
  var list = document.getElementById('books'), reading = document.getElementById('reading');
  var search = document.getElementById('search'), nothing = document.getElementById('nothing');
  var sort = document.getElementById('sort'), view = document.getElementById('view'), theme = document.getElementById('theme');
  var states = document.getElementById('states'), menu = document.getElementById('menu'), notice = document.getElementById('notice');
  var key = 'mdpress-shelf:' + list.dataset.key;
  var state = '';  // Which books are shown; for this visit only, so that none goes missing.
  var order = [];  // The sections as the folder has them, and the books of each.

  function kept(name) { try { return localStorage.getItem(name); } catch (e) { return null; } }
  function keep(name, value) { try { localStorage.setItem(name, value); } catch (e) { /* For this visit only. */ } }
  function places() {
    try { return JSON.parse(kept(key)) || {}; } catch (e) { return {}; }
  }
  function pins() {
    try { var pinned = JSON.parse(kept(key + ':pins')); return Array.isArray(pinned) ? pinned : []; } catch (e) { return []; }
  }
  function all() { return Array.prototype.slice.call(list.querySelectorAll('.book')); }
  function element(tag, name, text) {
    var made = document.createElement(tag);
    if (name) made.className = name;
    if (text) made.textContent = text;
    return made;
  }

  function stateOf(place) {
    if (!place) return 'new';
    return place.done || (place.of > 1 && percent(place) === 100) ? 'done' : 'reading';
  }
  function percent(place) {
    return place.done ? 100 : Math.min(100, Math.max(1, Math.floor(100 * place.number / Math.max(1, place.of))));
  }
  function progress(place) {
    var read = percent(place);
    return stateOf(place) === 'done' ? reading.dataset.done : reading.dataset.at.replace('%d', read).replace('%%', '%');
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
    return place.page && /^[^/\\:][^\\:]*$/.test(place.page) ? base + place.page : base;
  }

  // Shows what was read, in the list and above it.
  function showPlaces() {
    var noted = places(), recent = [], pinned = pins(), counts = { '': 0, reading: 0, 'new': 0, done: 0 };
    all().forEach(function (book) {
      var place = noted[book.dataset.id];
      var line = book.querySelector('.bar'), meta = book.querySelector('.meta');
      book.dataset.home = book.dataset.home || book.getAttribute('href');
      meta.dataset.plain = meta.dataset.plain || meta.textContent;
      line.hidden = !place;
      book.dataset.state = stateOf(place);
      counts['']++; counts[book.dataset.state]++;
      meta.textContent = (pinned.indexOf(book.dataset.id) >= 0 ? menu.dataset.pinned + ' · ' : '') + (place ? progress(place) : meta.dataset.plain);
      book.setAttribute('href', place ? address(book, place) : book.dataset.home);
      if (!place) return;
      line.style.setProperty('--read', percent(place) + '%');
      recent.push({ book: book, place: place });
    });
    recent.sort(function (a, b) { return b.place.at - a.place.at; });
    sort.hidden = states.hidden = !recent.length;
    states.querySelectorAll('button').forEach(function (button) {
      button.querySelector('span').textContent = counts[button.dataset.state];
    });
    reading.textContent = '';
    recent.filter(function (entry) { return !entry.place.done; }).slice(0, 3).forEach(function (entry, at) {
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
    if (states.hidden) chooseState(''); // The way back to all books went with them.
    showOrder(recent, pinned);
    showFound();
  }

  function chooseState(chosen) {
    state = chosen;
    states.querySelectorAll('button').forEach(function (button) { button.setAttribute('aria-pressed', String(button.dataset.state === chosen)); });
  }
  function chosenOrder() {
    var chosen = sort.hidden ? '' : kept('mdpress-shelf-order');
    return chosen === 'recent' || chosen === 'progress' ? chosen : 'name';
  }
  function showOrder(recent, pinned) {
    var chosen = chosenOrder(), flat = chosen !== 'name';
    sort.querySelector('span').textContent = sort.dataset[chosen];
    order.forEach(function (group) {
      group.items.forEach(function (item) { group.list.append(item); });
    });
    if (flat) {
      var first = order[0].list;
      order.forEach(function (group) { group.items.forEach(function (item) { first.append(item); }); });
      if (chosen === 'progress') {
        // What is being read, the furthest first; then the unread and the finished.
        recent = recent.filter(function (entry) {
          if (stateOf(entry.place) !== 'done') return true;
          first.append(entry.book.parentNode);
        }).sort(function (a, b) { return percent(b.place) - percent(a.place); });
      }
      recent.slice().reverse().forEach(function (entry) { first.prepend(entry.book.parentNode); });
    }
    pinned.slice().reverse().forEach(function (id) {
      var book = find(id);
      if (book) book.parentNode.parentNode.prepend(book.parentNode);
    });
    order.forEach(function (group) {
      var heading = group.section.querySelector('h2');
      if (heading) heading.hidden = flat;
    });
  }

  function find(id) { return all().filter(function (book) { return book.dataset.id === id; })[0]; }

  // Every word has to be in the title or in the names of the folders.
  function showFound() {
    var words = search.value.toLowerCase().split(/\s+/).filter(Boolean), found = 0;
    all().forEach(function (book) {
      var fits = words.every(function (word) { return book.dataset.words.indexOf(word) >= 0; }) && (!state || book.dataset.state === state);
      book.parentNode.hidden = !fits;
      if (fits) found++;
    });
    order.forEach(function (group) { group.section.hidden = !group.list.querySelector('li:not([hidden])'); });
    reading.hidden = !reading.firstChild || words.length > 0;
    nothing.hidden = found > 0 || (!words.length && !state);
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
        var again = at && find(at);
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
  states.addEventListener('click', function (e) {
    var button = e.target.closest('button');
    if (!button) return;
    chooseState(button.dataset.state);
    showFound();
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
    if (e.ctrlKey || e.metaKey || e.altKey || e.isComposing || e.target === search || e.target.closest('#menu')) return;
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

  // The page behind a cover that the pointer rests on is made ready, if its
  // book is open already, so that it shows at once.
  var nonce = document.currentScript.nonce, resting = 0, rested = null, ahead = null;
  document.addEventListener('pointerover', function (e) {
    var link = e.pointerType === 'mouse' && e.target.closest && e.target.closest('a[data-id]');
    if (link === rested) return;
    rested = link;
    clearTimeout(resting);
    if (!link || (ahead && ahead.dataset.href === link.href) || !HTMLScriptElement.supports || !HTMLScriptElement.supports('speculationrules')) return;
    resting = setTimeout(function () {
      fetch('/__mdpress_shelf/open?look&book=' + encodeURIComponent(link.dataset.id), { cache: 'no-store' }).then(function (answer) { return answer.json(); }).then(function (answer) {
        if (answer.state !== 'ready' || rested !== link) return;
        if (ahead) ahead.remove();
        ahead = element('script');
        ahead.type = 'speculationrules';
        ahead.nonce = nonce;
        ahead.dataset.href = link.href;
        ahead.textContent = JSON.stringify({ prerender: [{ source: 'list', urls: [link.href], eagerness: 'immediate' }] });
        document.head.append(ahead);
      }).catch(function () {});
    }, 80);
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
    if (ahead) { ahead.remove(); ahead = null; }
    if (e.persisted) { if (order.length) showPlaces(); refresh(); }
  });
  document.addEventListener('visibilitychange', refresh);

  // One menu for all: what can be done with a book, and the order.
  var opener = null, closedBy = null;
  function item(text, act, chosen) {
    var made = element('button', '', text);
    made.type = 'button';
    made.setAttribute('role', chosen === undefined ? 'menuitem' : 'menuitemradio');
    if (chosen !== undefined) made.setAttribute('aria-checked', String(chosen));
    made.addEventListener('click', function () { menu.hidePopover(); act(); });
    return made;
  }
  function openMenu(from, items, point) {
    if (!menu.showPopover) return;
    menu.textContent = '';
    items.forEach(function (made) { menu.append(made); });
    menu.setAttribute('aria-label', from.getAttribute('aria-label') || from.title);
    opener = from;
    menu.showPopover();
    from.setAttribute('aria-expanded', 'true');
    var at = from.getBoundingClientRect(), width = menu.offsetWidth, height = menu.offsetHeight, gap = 8;
    var left = point ? point[0] : at.right - width, top = point ? point[1] : at.bottom + 4;
    if (top + height > innerHeight - gap) top = point ? innerHeight - height - gap : at.top - height - 4;
    menu.style.left = Math.max(gap, Math.min(left, innerWidth - width - gap)) + 'px';
    menu.style.top = Math.max(gap, top) + 'px';
    (menu.querySelector('[aria-checked="true"]') || menu.firstChild).focus({ preventScroll: true });
  }
  menu.addEventListener('toggle', function (e) {
    if (e.newState !== 'closed' || !opener) return;
    opener.setAttribute('aria-expanded', 'false');
    if (document.activeElement === document.body && opener.isConnected) opener.focus({ preventScroll: true });
    opener = null;
  });
  menu.addEventListener('keydown', function (e) {
    var items = Array.prototype.slice.call(menu.children), at = items.indexOf(document.activeElement);
    var to = { ArrowDown: at + 1, ArrowUp: at - 1 + items.length, Home: 0, End: items.length - 1 }[e.key];
    if (e.key === 'Tab') { menu.hidePopover(); return; }
    if (to === undefined) return;
    e.preventDefault();
    items[to % items.length].focus();
  });
  // A press outside closes the menu by itself; the click must not open it again.
  document.addEventListener('pointerdown', function () { closedBy = menu.matches(':popover-open') ? opener : null; }, true);
  function again(button) { var same = closedBy === button; closedBy = null; return same; }

  sort.addEventListener('click', function () {
    if (again(sort)) return;
    openMenu(sort, ['name', 'recent', 'progress'].map(function (name) {
      return item(sort.dataset[name], function () { keep('mdpress-shelf-order', name); showPlaces(); }, chosenOrder() === name);
    }));
  });

  function change(id, place) {
    var noted = places();
    if (place) noted[id] = place; else delete noted[id];
    keep(key, JSON.stringify(noted));
    showPlaces();
  }
  function tell(text, undo) {
    notice.textContent = text;
    if (undo) {
      var button = element('button', '', menu.dataset.undo);
      button.type = 'button';
      button.addEventListener('click', function () { notice.hidden = true; undo(); });
      notice.append(button);
    }
    notice.hidden = false;
    clearTimeout(tell.timer);
    tell.timer = setTimeout(function () { notice.hidden = true; }, 6000);
  }
  function bookMenu(book, from, point) {
    var id = book.dataset.id, place = places()[id], pinned = pins(), at = pinned.indexOf(id);
    var items = [
      item(menu.dataset.tab, function () { window.open(book.href, '_blank', 'noopener'); }),
      item(at < 0 ? menu.dataset.pin : menu.dataset.unpin, function () {
        if (at < 0) pinned.unshift(id); else pinned.splice(at, 1);
        keep(key + ':pins', JSON.stringify(pinned));
        showPlaces();
      })
    ];
    if (stateOf(place) !== 'done') items.push(item(menu.dataset.done, function () {
      var read = place || { page: '', title: '', number: 1, of: 1 };
      read.done = true;
      read.at = Date.now();
      change(id, read);
    }));
    if (place) items.push(item(menu.dataset.again, function () {
      change(id);
      tell(menu.dataset.cleared, function () { change(id, place); });
    }));
    if (book.hasAttribute('data-added')) items.push(item(menu.dataset.remove, function () {
      fetch('/__mdpress_shelf/remove', {
        method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Mdpress-Shelf': '1' }, body: JSON.stringify({ book: id })
      }).then(function (answer) {
        if (!answer.ok) throw answer;
        refresh();
      }).catch(function () { tell(menu.dataset.failed); });
    }));
    openMenu(from, items, point);
  }
  list.addEventListener('click', function (e) {
    var more = e.target.closest('.more');
    if (more && !again(more)) bookMenu(more.parentNode.querySelector('.book'), more);
  });
  list.addEventListener('contextmenu', function (e) {
    var holder = e.target.closest('li');
    if (!holder || e.shiftKey || !menu.showPopover) return;
    e.preventDefault();
    var byKey = e.button !== 2;
    bookMenu(holder.querySelector('.book'), holder.querySelector('.more'), byKey ? null : [e.clientX, e.clientY]);
  });

  // Folders are chosen on a page of their own, at an address that the scripts
  // in the books cannot read.
  var add = document.getElementById('add');
  if (add) add.addEventListener('click', function () {
    add.href = add.href.replace(/&theme=.*|$/, '&theme=' + (root.dataset.theme || 'light'));
  });

  showTools();
  takeList();
  refresh();
})();
