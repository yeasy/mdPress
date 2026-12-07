// mdpress live reload client, injected into every page `mdpress serve` returns.
// __MDPRESS_*__ placeholders are replaced with JSON literals by
// internal/server/livereload.go before injection.
(function() {
  'use strict';
  var scheme = window.location.protocol === 'https:' ? 'wss://' : 'ws://';
  var wsURL = scheme + window.location.host + '/__mdpress_ws';
  var reconnectInterval = 2000;
  var maxReconnectInterval = 30000;
  var currentInterval = reconnectInterval;
  var serveInfo = __MDPRESS_SERVE_INFO__;
  var serveStatusKey = 'mdpress-serve-flash';
  var serveUI = null;
  var serveState = { ws: 'connecting', last: 'Waiting for changes', error: '' };

  function ensureServeUI() {
    if (serveUI) return serveUI;
    var style = document.createElement('style');
    style.textContent = __MDPRESS_CSS__;
    document.head.appendChild(style);

    var status = document.createElement('div');
    status.id = 'mdpress-serve-status';
    status.innerHTML = '<div class="row"><span class="text"></span><span class="meta"></span><div class="actions"><button type="button" class="details">Details</button><button type="button" class="dismiss">Dismiss</button></div></div><pre></pre>';
    document.body.appendChild(status);

    var toggle = document.createElement('button');
    toggle.id = 'mdpress-serve-panel-toggle';
    toggle.type = 'button';
    toggle.textContent = 'Dev';
    document.body.appendChild(toggle);

    var panel = document.createElement('section');
    panel.id = 'mdpress-serve-panel';
    panel.innerHTML = '<h2>Live Preview</h2>' +
      '<div class="line"><span class="label">Status</span><span class="value" data-field="status"></span></div>' +
      '<div class="line"><span class="label">Page</span><span class="value" data-field="page"></span></div>' +
      '<div class="line"><span class="label">WebSocket</span><span class="value" data-field="ws"></span></div>' +
      '<div class="line"><span class="label">Address</span><span class="value" data-field="address"></span></div>' +
      '<div class="hint">Serve-only tools and rebuild state live here. Static site output is unchanged.</div>';
    document.body.appendChild(panel);

    toggle.addEventListener('click', function() {
      panel.classList.toggle('open');
    });
    status.querySelector('.dismiss').addEventListener('click', function() {
      status.style.display = 'none';
      status.classList.remove('show-details');
    });
    status.querySelector('.details').addEventListener('click', function() {
      status.classList.toggle('show-details');
    });

    serveUI = {
      status: status,
      text: status.querySelector('.text'),
      meta: status.querySelector('.meta'),
      detail: status.querySelector('pre'),
      detailsBtn: status.querySelector('.details'),
      panel: panel,
      statusField: panel.querySelector('[data-field="status"]'),
      addressField: panel.querySelector('[data-field="address"]'),
      pageField: panel.querySelector('[data-field="page"]'),
      wsField: panel.querySelector('[data-field="ws"]')
    };
    refreshServePanel();
    restoreServeFlash();
    return serveUI;
  }

  function refreshServePanel() {
    var ui = ensureServeUI();
    ui.statusField.textContent = serveState.last || 'Waiting for changes';
    ui.addressField.textContent = serveInfo.address;
    ui.pageField.textContent = window.location.pathname + window.location.hash;
    ui.wsField.textContent = serveState.ws;
  }
  window.__mdpressRefreshServePanel = refreshServePanel;

  function setServeStatus(kind, text, detail, sticky) {
    var ui = ensureServeUI();
    serveState.last = text;
    if (detail) serveState.error = detail;
    ui.status.dataset.kind = kind;
    ui.text.textContent = text;
    ui.meta.textContent = new Date().toLocaleTimeString();
    ui.detail.textContent = detail || '';
    ui.detailsBtn.style.display = detail ? '' : 'none';
    ui.status.classList.toggle('show-details', !!detail && kind === 'error');
    ui.status.style.display = 'block';
    refreshServePanel();
    if (!sticky) {
      window.setTimeout(function() {
        if (ui.status.dataset.kind === kind) {
          ui.status.style.display = 'none';
          ui.status.classList.remove('show-details');
        }
      }, 2200);
    }
  }

  function rememberServeFlash(kind, text) {
    try {
      sessionStorage.setItem(serveStatusKey, JSON.stringify({ kind: kind, text: text, ts: Date.now() }));
    } catch (e) {}
  }

  function restoreServeFlash() {
    try {
      var raw = sessionStorage.getItem(serveStatusKey);
      if (!raw) return;
      sessionStorage.removeItem(serveStatusKey);
      var payload = JSON.parse(raw);
      if (!payload || (Date.now() - payload.ts) > 5000) return;
      setServeStatus(payload.kind || 'success', payload.text || 'Updated', '', false);
    } catch (e) {}
  }

  // Perform a live reload.  When the SPA navigation hook is available
  // (site output), re-fetch and swap only the page content so the reader
  // keeps their scroll position and reading flow is not disrupted.  Falls
  // back to a full page reload otherwise.
  function editorPreviewEvent(type, message) {
    if (!window.__mdpressEditorActive?.()) return false;
    document.dispatchEvent(new CustomEvent('editor-preview-reload', {detail: {type: type, message: message}}));
    return true;
  }

  function doReload() {
    if (editorPreviewEvent('reload')) {
      setServeStatus('success', 'Content updated', '', false);
      return;
    }
    if (typeof window.__mdpressLiveReload === 'function') {
      window.__mdpressLiveReload();
      setServeStatus('success', 'Content updated', '', false);
    } else {
      rememberServeFlash('success', 'Rebuild complete');
      location.reload();
    }
  }

  function fullReload(text) {
    rememberServeFlash('success', text);
    location.reload();
  }

  // Swap in the stylesheets the rebuilt page links to.  The site stylesheet
  // is named by a hash of its contents and every rebuild writes a fresh
  // output directory, so the old href is gone: re-requesting it would 404
  // and leave the page unstyled.  Read the new hrefs from the current page,
  // add them beside the old links and drop the old ones once they load, so
  // nothing flashes; anything unexpected falls back to a full reload.
  function refreshStylesheets() {
    var old = Array.prototype.slice.call(document.querySelectorAll('link[rel="stylesheet"]'));
    fetch(location.href, { cache: 'no-store' }).then(function(resp) {
      if (!resp.ok) throw new Error('HTTP ' + resp.status);
      return resp.text();
    }).then(function(html) {
      var doc = new DOMParser().parseFromString(html, 'text/html');
      var hrefs = [];
      doc.querySelectorAll('link[rel="stylesheet"]').forEach(function(link) {
        var href = link.getAttribute('href');
        if (href) hrefs.push(new URL(href, location.href).href);
      });
      if (!hrefs.length) throw new Error('no stylesheets in the rebuilt page');
      var stamp = Date.now();
      var anchor = old.length ? old[old.length - 1] : null;
      var pending = hrefs.length;
      var failed = false;
      hrefs.forEach(function(href) {
        var url = new URL(href);
        // An unchanged name still needs a fresh fetch.
        url.searchParams.set('t', String(stamp));
        var link = document.createElement('link');
        link.rel = 'stylesheet';
        link.href = url.href;
        link.onload = link.onerror = function(ev) {
          if (ev.type === 'error') failed = true;
          if (--pending) return;
          if (failed) {
            fullReload('Styles updated');
            return;
          }
          old.forEach(function(el) { el.remove(); });
          setServeStatus('success', 'Styles updated', '', false);
        };
        if (anchor && anchor.parentNode) {
          anchor.parentNode.insertBefore(link, anchor.nextSibling);
          anchor = link;
        } else {
          document.head.appendChild(link);
        }
      });
    }).catch(function(err) {
      console.warn('[mdpress] Stylesheet refresh failed, reloading:', err);
      fullReload('Styles updated');
    });
  }

  // Tracks whether this tab has ever had a live connection.  A *re*-connect
  // means the server went away and came back — typically the user restarted
  // "mdpress serve" — so whatever this tab is showing predates the new
  // server and must be refreshed.  Without this the tab stays stale forever.
  var everConnected = false;

  function connect() {
    var ws = new WebSocket(wsURL);

    ws.onopen = function() {
      console.log('[mdpress] WebSocket connected');
      serveState.ws = 'connected';
      currentInterval = reconnectInterval;
      refreshServePanel();
      if (everConnected) {
        doReload();
      }
      everConnected = true;
    };

    ws.onmessage = function(e) {
      var data = e.data;
      // Support both legacy string and JSON messages.
      if (data === 'reload') {
        doReload();
        return;
      }
      try {
        var msg = JSON.parse(data);
        if (msg.type === __MDPRESS_MSG_BUILD_START__) {
          setServeStatus('building', 'Rebuilding…', '', true);
        } else if (msg.type === 'reload') {
          doReload();
        } else if (msg.type === 'css-update') {
          refreshStylesheets();
        } else if (msg.type === 'build-error') {
          console.error('[mdpress] Build error:', msg.error);
          setServeStatus('error', 'Build failed', msg.error, true);
          editorPreviewEvent('error', msg.error);
        }
      } catch(err) {
        // Unknown message format, ignore.
      }
    };

    ws.onclose = function() {
      serveState.ws = 'reconnecting';
      refreshServePanel();
      console.log('[mdpress] WebSocket disconnected, retrying in ' + (currentInterval/1000) + 's...');
      setTimeout(function() {
        currentInterval = Math.min(currentInterval * 1.5, maxReconnectInterval);
        connect();
      }, currentInterval);
    };

    ws.onerror = function() {
      ws.close();
    };
  }

  ensureServeUI();
  connect();
})();
