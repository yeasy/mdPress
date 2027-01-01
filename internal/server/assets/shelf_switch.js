// Opens another book of the shelf from inside one, without a visit to the shelf.
(function () {
  'use strict';
  var button = document.querySelector('.mdpress-shelf-other');
  if (!button || !HTMLElement.prototype.showPopover) { if (button) button.hidden = true; return; }
  var zh = (document.documentElement.lang || '').toLowerCase().indexOf('zh') === 0;
  var key = __MDPRESS_SHELF__, here = __MDPRESS_BOOK__;
  var books = null, asked = null, panel, search, list;

  function places() { try { return JSON.parse(localStorage.getItem(key)) || {}; } catch (e) { return {}; } }
  function element(tag, name, text) {
    var made = document.createElement(tag);
    if (name) made.className = name;
    if (text) made.textContent = text;
    return made;
  }
  function load() {
    asked = asked || fetch('/__mdpress_shelf/list', { cache: 'no-store' }).then(function (answer) { return answer.json(); })
      .then(function (found) { books = found; }).finally(function () { asked = null; });
    return asked;
  }
  function open(id) { fetch('/__mdpress_shelf/open?book=' + encodeURIComponent(id), { cache: 'no-store' }).catch(function () {}); }

  function about(place) {
    if (!place) return zh ? '未读' : 'Not started';
    var read = place.done ? 100 : Math.min(100, Math.max(1, Math.floor(100 * place.number / Math.max(1, place.of))));
    if (place.done || (place.of > 1 && read === 100)) return zh ? '读完' : 'Finished';
    return (zh ? '已读 ' + read + '%' : read + '% read') + (place.title ? ' · ' + place.title : '');
  }
  function cover(book) {
    var made = element('span', 'cover', book.picture ? '' : book.initial);
    made.setAttribute('aria-hidden', 'true');
    if (book.picture) {
      var picture = element('img');
      picture.src = book.picture; picture.alt = ''; picture.decoding = 'async';
      made.append(picture);
    } else {
      made.style.background = book.cloth.base; made.style.color = book.cloth.ink;
    }
    return made;
  }
  function show() {
    if (!books) return;
    var words = search.value.toLowerCase().split(/\s+/).filter(Boolean), noted = places();
    var found = books.filter(function (book) {
      return book.id !== here && words.every(function (word) { return book.words.indexOf(word) >= 0; });
    });
    // What was read last comes first; the others keep the shelf's order.
    found = found.map(function (book, at) { return { book: book, at: at, read: (noted[book.id] || {}).at || 0 }; })
      .sort(function (a, b) { return b.read - a.read || a.at - b.at; });
    list.textContent = '';
    found.forEach(function (entry, at) {
      var book = entry.book, place = noted[book.id], row = element('li'), link = element('a'), text = element('span', 'words');
      row.setAttribute('role', 'presentation');
      link.id = 'mdpress-book-' + at;
      link.setAttribute('role', 'option');
      link.dataset.id = book.id;
      link.tabIndex = -1;
      link.href = book.href + (place && /^[^/\\:][^\\:]*$/.test(place.page) ? place.page : '');
      text.append(element('span', 'title', book.title), element('span', 'meta', about(place)));
      link.append(cover(book), text);
      row.append(link);
      list.append(row);
    });
    if (!found.length) list.append(element('li', 'none', zh ? '没有找到相符的书。' : 'No book matches.'));
    choose(list.querySelector('a'));
  }
  function choose(link) {
    list.querySelectorAll('[aria-selected="true"]').forEach(function (other) { other.removeAttribute('aria-selected'); });
    search.removeAttribute('aria-activedescendant');
    if (!link) return;
    link.setAttribute('aria-selected', 'true');
    search.setAttribute('aria-activedescendant', link.id);
  }
  function place() {
    var at = button.getBoundingClientRect(), gap = 12;
    var inView = at.width && at.right > 0 && at.left < innerWidth;
    var width = panel.offsetWidth;
    var left = inView ? at.left : (innerWidth - width) / 2, top = inView ? at.bottom + 6 : innerHeight * .12;
    panel.style.left = Math.max(gap, Math.min(left, innerWidth - width - gap)) + 'px';
    panel.style.top = top + 'px';
    panel.style.maxHeight = Math.max(200, Math.min(560, innerHeight - top - gap)) + 'px';
  }
  function make() {
    panel = element('div', 'mdpress-books');
    panel.popover = 'auto';
    panel.setAttribute('role', 'dialog');
    panel.setAttribute('aria-label', button.getAttribute('aria-label'));
    search = element('input');
    search.type = 'search'; search.autocomplete = 'off'; search.spellcheck = false;
    search.placeholder = zh ? '换一本书' : 'Go to another book';
    search.setAttribute('aria-label', search.placeholder);
    search.setAttribute('role', 'combobox');
    search.setAttribute('aria-expanded', 'true');
    search.setAttribute('aria-controls', 'mdpress-books');
    list = element('ul');
    list.id = 'mdpress-books';
    list.setAttribute('role', 'listbox');
    panel.append(search, list);
    document.body.append(panel);
    search.addEventListener('input', show);
    panel.addEventListener('keydown', function (e) {
      e.stopPropagation(); // The reader's own keys turn pages.
      if (e.isComposing) return;
      var links = Array.prototype.slice.call(list.querySelectorAll('a')), at = links.findIndex(function (link) { return link.getAttribute('aria-selected'); });
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        var next = links[Math.max(0, Math.min(links.length - 1, at + (e.key === 'ArrowDown' ? 1 : -1)))];
        choose(next);
        if (next) next.scrollIntoView({ block: 'nearest' });
      } else if (e.key === 'Enter' && links[at]) {
        e.preventDefault();
        if (e.metaKey || e.ctrlKey) window.open(links[at].href); else location.href = links[at].href;
      }
    });
    list.addEventListener('pointermove', function (e) {
      var link = e.target.closest('a');
      if (link && !link.getAttribute('aria-selected')) choose(link);
    });
    list.addEventListener('pointerdown', function (e) {
      var link = e.target.closest('a');
      if (link && e.button === 0) open(link.dataset.id);
    });
    panel.addEventListener('toggle', function (e) {
      button.setAttribute('aria-expanded', String(e.newState === 'open'));
    });
  }
  function toggle() {
    if (!panel) make();
    if (panel.matches(':popover-open')) { panel.hidePopover(); return; }
    search.value = '';
    show();
    panel.showPopover();
    place();
    search.focus({ preventScroll: true });
    load().then(function () { if (panel.matches(':popover-open')) show(); }, function () {});
  }

  button.addEventListener('pointerenter', function () { if (!books) load().catch(function () {}); });
  // A press closes an open panel by itself; the click must not open it again.
  var wasOpen = false;
  button.addEventListener('pointerdown', function () { wasOpen = !!panel && panel.matches(':popover-open'); });
  button.addEventListener('click', function () { if (!wasOpen) toggle(); wasOpen = false; });
  document.addEventListener('keydown', function (e) {
    if ((e.key !== 'b' && e.key !== 'B') || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey || e.isComposing || e.defaultPrevented) return;
    if (e.target.closest && e.target.closest('input, textarea, select, [contenteditable], [role="dialog"], dialog')) return;
    e.preventDefault();
    toggle();
  });
  // The list of keys names this one; the editor's script sets its own later.
  addEventListener('load', function () {
    var others = window.__mdpressShortcuts;
    window.__mdpressShortcuts = function (mac) {
      return (others ? others(mac) : []).concat([[zh ? '换一本书' : 'Another book', ['b']]]);
    };
  });
  addEventListener('resize', function () { if (panel && panel.matches(':popover-open')) place(); });
})();
