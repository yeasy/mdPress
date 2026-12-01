/* mdPress helpers shared by the site and the single-file HTML
   (internal/webassets). Exposed as the one global "mdpress". */
var mdpress = (function() {
  'use strict';

  // escapeHTML makes text safe to splice into markup, attribute values included.
  function escapeHTML(s) {
    return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;');
  }

  // escapeRegExp quotes s for use as a literal inside a RegExp.
  function escapeRegExp(s) {
    return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  }

  // highlightText escapes text for HTML and wraps every case-insensitive
  // occurrence of needle in <mark>. The match runs on the raw text and each
  // piece is escaped afterwards: matching the escaped text instead let a
  // query such as "amp" or "lt" land inside an entity and print
  // "&<mark>amp</mark>;" as literal garbage.
  function highlightText(text, needle) {
    if (!needle) return escapeHTML(text);
    var re = new RegExp(escapeRegExp(needle), 'gi');
    var out = '';
    var last = 0;
    var m;
    while ((m = re.exec(text)) !== null) {
      if (m[0] === '') { re.lastIndex++; continue; }
      out += escapeHTML(text.slice(last, m.index)) + '<mark>' + escapeHTML(m[0]) + '</mark>';
      last = m.index + m[0].length;
    }
    return out + escapeHTML(text.slice(last));
  }

  // copyText puts text on the clipboard and calls onCopied once it is there.
  // The Clipboard API can exist and still refuse — permissions policy, an
  // unfocused document, a file:// page — so a rejection retries the legacy
  // execCommand path instead of leaving the click silently dead, and a copy
  // that fails both ways reports nothing rather than a false success.
  function copyText(text, onCopied) {
    function legacyCopy() {
      try {
        var ta = document.createElement('textarea');
        ta.value = text;
        ta.style.position = 'fixed';
        ta.style.opacity = '0';
        document.body.appendChild(ta);
        ta.select();
        var ok = document.execCommand('copy');
        document.body.removeChild(ta);
        if (ok && onCopied) onCopied();
      } catch (err) {}
    }
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(function() {
        if (onCopied) onCopied();
      }).catch(legacyCopy);
    } else {
      legacyCopy();
    }
  }

  // markAssetFailure flags the diagrams a third-party library (Mermaid)
  // should have rendered but could not, because the CDN was unreachable,
  // blocked or failed its integrity check. Readers used to get a silently
  // blank area and a console warning they never saw; now a notice above each
  // diagram says what is missing, and its source stays legible instead of
  // being laid out as if it had rendered.
  function markAssetFailure(selector, message) {
    function notice() {
      var note = document.createElement('span');
      note.className = 'asset-error';
      note.setAttribute('role', 'status');
      note.textContent = message;
      return note;
    }
    var nodes = document.querySelectorAll(selector);
    var flagged = [];
    for (var i = 0; i < nodes.length; i++) {
      var node = nodes[i];
      if (node.getAttribute('data-mdpress-asset-error') === 'true') continue;
      node.setAttribute('data-mdpress-asset-error', 'true');
      node.setAttribute('title', message);
      flagged.push(node);
    }
    for (var j = 0; j < flagged.length; j++) {
      flagged[j].parentNode.insertBefore(notice(), flagged[j]);
    }
  }

  return {
    escapeHTML: escapeHTML,
    escapeRegExp: escapeRegExp,
    highlightText: highlightText,
    copyText: copyText,
    markAssetFailure: markAssetFailure
  };
})();
