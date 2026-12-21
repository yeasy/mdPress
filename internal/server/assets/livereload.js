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
  var serveState = { ws: 'connecting', last: 'Waiting for changes' };
  var pendingReload;
  var zh = /^zh\b/i.test(document.documentElement.lang);
  function t(english, chinese) { return zh ? chinese : english; }
  // Routine rebuilds stay quiet: the page simply updates. Only a failed build
  // and a lost connection are worth the author's attention.
  var offlineDelay = 1500;
  var offlineTimer = 0;

  function ensureServeUI() {
    if (serveUI) return serveUI;
    var style = document.createElement('style');
    style.textContent = __MDPRESS_CSS__;
    document.head.appendChild(style);

    var tools = document.createElement('div');
    tools.id = 'mdpress-serve-tools';

    var status = document.createElement('div');
    status.id = 'mdpress-serve-status';
    status.hidden = true;
    status.innerHTML = '<div class="row"><span class="text" role="alert"></span><button type="button" class="dismiss"></button></div>' +
      '<details><summary></summary><pre tabindex="0"></pre></details>';
    status.querySelector('.dismiss').textContent = t('Dismiss', '关闭');
    status.querySelector('summary').textContent = t('Details', '详情');

    var offline = document.createElement('div');
    offline.id = 'mdpress-serve-offline';
    offline.setAttribute('role', 'status');
    offline.hidden = true;
    offline.innerHTML = '<span class="dot" aria-hidden="true"></span><span class="text"></span>';
    offline.querySelector('.text').textContent = t('Preview disconnected. Reconnecting…', '预览已断开，正在重新连接…');
    offline.title = serveInfo.address;
    tools.append(status, offline);
    document.body.appendChild(tools);

    status.querySelector('.dismiss').addEventListener('click', function() {
      if (status.contains(document.activeElement)) document.activeElement.blur();
      status.hidden = true;
    });

    serveUI = {
      tools: tools,
      status: status,
      offline: offline,
      text: status.querySelector('.text'),
      detail: status.querySelector('pre'),
      details: status.querySelector('details')
    };
    refreshServeState();
    restoreServeFlash();
    return serveUI;
  }

  // Tests and tools read the connection and the latest rebuild from data attributes.
  function refreshServeState() {
    var ui = ensureServeUI();
    ui.tools.dataset.ws = serveState.ws;
    ui.tools.dataset.status = serveState.last || 'Waiting for changes';
    clearTimeout(offlineTimer);
    if (serveState.ws === 'connected') ui.offline.hidden = true;
    else if (ui.offline.hidden) offlineTimer = setTimeout(function() { ui.offline.hidden = false; }, offlineDelay);
  }

  function setServeStatus(text, error) {
    var ui = ensureServeUI();
    pendingReload = null;
    serveState.last = text;
    ui.status.hidden = typeof error !== 'string';
    if (!ui.status.hidden) {
      ui.text.textContent = text === 'Build failed' ? t('Build failed', '构建失败') : text;
      ui.detail.textContent = error;
      ui.details.hidden = !error;
      ui.details.open = false;
    }
    refreshServeState();
  }

  function rememberServeFlash(text) {
    try {
      sessionStorage.setItem(serveStatusKey, JSON.stringify({ text: text, ts: Date.now() }));
    } catch (e) {}
  }

  function restoreServeFlash() {
    try {
      var raw = sessionStorage.getItem(serveStatusKey);
      if (!raw) return;
      sessionStorage.removeItem(serveStatusKey);
      var payload = JSON.parse(raw);
      if (!payload || (Date.now() - payload.ts) > 5000) return;
      setServeStatus(payload.text || 'Updated');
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
      setServeStatus('Rebuild complete');
      return;
    }
    if (typeof window.__mdpressLiveReload === 'function') {
      setServeStatus('Refreshing preview…');
      var reload = pendingReload = Promise.resolve(window.__mdpressLiveReload());
      reload.then(function() {
        if (reload === pendingReload) setServeStatus('Content updated');
      }, function() {
        if (reload === pendingReload) fullReload('Rebuild complete');
      });
    } else {
      fullReload('Rebuild complete');
    }
  }

  // A server that has just stopped has no page to reload. Keep the one shown:
  // it is refreshed on reconnecting.
  function fullReload(text) {
    fetch(location.href, { method: 'HEAD' }).then(function() {
      rememberServeFlash(text);
      location.reload();
    }, function() {});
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
          setServeStatus('Styles updated');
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
      refreshServeState();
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
          setServeStatus('Rebuilding…');
        } else if (msg.type === 'reload') {
          doReload();
        } else if (msg.type === 'css-update') {
          refreshStylesheets();
        } else if (msg.type === 'build-error') {
          console.error('[mdpress] Build error:', msg.error);
          setServeStatus('Build failed', msg.error ?? '');
          editorPreviewEvent('error', msg.error);
        }
      } catch(err) {
        // Unknown message format, ignore.
      }
    };

    ws.onclose = function() {
      serveState.ws = 'reconnecting';
      refreshServeState();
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
