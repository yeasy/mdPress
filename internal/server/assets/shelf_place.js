// Notes which chapter of a book is being read, for the shelf it stands on.
// __MDPRESS_*__ placeholders are replaced by internal/server/shelf.go.
(function () {
  'use strict';
  var key = __MDPRESS_SHELF__, book = __MDPRESS_BOOK__, base = __MDPRESS_BASE__;
  function note() {
    var chapter = document.querySelector('#main-content [data-reader-chapter], [data-reader-chapter]');
    if (!chapter || location.pathname.indexOf(base) !== 0) return;
    var count = document.querySelector('.page-count [aria-hidden]');
    var of = count ? /(\d+)\s*$/.exec(count.textContent) : null;
    var heading = document.querySelector('#main-content h1');
    try {
      var places = JSON.parse(localStorage.getItem(key)) || {};
      var before = places[book];
      places[book] = {
        page: location.pathname.slice(base.length),
        title: chapter.dataset.readerTitle || (heading ? heading.textContent.trim() : ''),
        number: Number(chapter.dataset.readerNumber) || 1,
        of: of ? Number(of[1]) : 1,
        at: Date.now()
      };
      if (before && before.done) places[book].done = true; // Looking something up does not undo it.
      localStorage.setItem(key, JSON.stringify(places));
    } catch (e) { /* Without storage the shelf shows no progress. */ }
  }
  // A page that the browser prepares ahead has not been read yet.
  if (document.prerendering) document.addEventListener('prerenderingchange', note, { once: true });
  else note();
  document.addEventListener('reader-page-change', note);
})();
