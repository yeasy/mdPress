// Chooses a folder whose books are put on the shelf.
(function () {
  'use strict';
  var folders = document.getElementById('folders');
  var input = folders.querySelector('input'), rows = folders.querySelector('ul'), up = folders.querySelector('.up');
  var add = folders.querySelector('footer .button'), turn = 0, shown = null;

  function element(tag, name, text) {
    var made = document.createElement(tag);
    if (name) made.className = name;
    if (text) made.textContent = text;
    return made;
  }
  function look(path) {
    var mine = ++turn;
    fetch('/folders?in=' + encodeURIComponent(path), { cache: 'no-store', headers: { 'X-Mdpress-Shelf': '1' } }).then(function (answer) {
      if (!answer.ok) throw answer;
      return answer.json();
    }).then(function (found) { if (mine === turn) show(found); }, function () {
      if (mine !== turn) return;
      rows.textContent = '';
      rows.append(element('li', 'none', folders.dataset.missing));
      shown = null;
      ready();
    });
  }
  function ready() {
    var books = shown ? shown.books : 0;
    add.disabled = !books;
    add.textContent = !books ? folders.dataset.here : shown.kind === 'book' ? folders.dataset.open : folders.dataset.all.replace('%d', books);
  }
  function show(found) {
    var focused = rows.contains(document.activeElement);
    shown = found;
    input.value = found.path;
    input.scrollLeft = input.scrollWidth; // The end of a long path says more.
    up.disabled = !found.up;
    rows.textContent = '';
    found.folders.forEach(function (folder) {
      var row = element('li'), button = element('button', '', folder.name);
      button.type = 'button';
      button.dataset.path = folder.path;
      if (folder.kind) button.append(element('span', 'kind', folders.dataset.book));
      row.append(button);
      rows.append(row);
    });
    if (!found.folders.length) rows.append(element('li', 'none', folders.dataset.none));
    rows.scrollTop = 0;
    if (focused) (rows.querySelector('button') || up).focus({ preventScroll: true });
    ready();
  }
  rows.addEventListener('click', function (e) {
    var button = e.target.closest('button');
    if (button) look(button.dataset.path);
  });
  rows.addEventListener('keydown', function (e) {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
    var buttons = Array.prototype.slice.call(rows.querySelectorAll('button'));
    var next = buttons[buttons.indexOf(e.target) + (e.key === 'ArrowDown' ? 1 : -1)];
    e.preventDefault();
    if (next) next.focus();
  });
  up.addEventListener('click', function () { if (shown && shown.up) look(shown.up); });
  input.addEventListener('keydown', function (e) {
    if (e.key === 'Enter' && !e.isComposing && input.value.trim()) look(input.value.trim());
  });
  document.addEventListener('keydown', function (e) {
    if (e.key === 'Escape' && !e.isComposing) folders.querySelector('.close').click();
  });
  add.addEventListener('click', function () {
    if (!shown) return;
    add.disabled = true;
    fetch('/add' + location.search, {
      method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Mdpress-Shelf': '1' }, body: JSON.stringify({ folder: shown.path })
    }).then(function (answer) {
      if (!answer.ok) throw answer;
      return answer.json();
    }).then(function (answer) { location.href = answer.next; }).catch(function () { add.textContent = folders.dataset.failed; });
  });
  ready();
  look('');
})();
