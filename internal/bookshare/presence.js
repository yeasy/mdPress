(() => {
  'use strict';

  const control = new URL('.', document.currentScript.src);
  const share = new URL('../', control);
  const storageKey = 'mdpress-share-document:' + share.pathname;
  const invitePattern = /^#invite=([A-Za-z0-9_-]{43})$/;
  const invitation = invitePattern.exec(location.hash);
  if (invitation) history.replaceState(null, '', location.pathname + location.search);

  const tab = Array.from(crypto.getRandomValues(new Uint8Array(16)),
    value => value.toString(16).padStart(2, '0')).join('');
  let sequence = 0;

  function report(action, fields = {}) {
    return fetch(new URL(action, control), {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      credentials: 'same-origin',
      mode: 'same-origin',
      keepalive: true,
      body: JSON.stringify({tab, sequence: ++sequence, ...fields}),
    });
  }

  function previousDocument() {
    try {
      const stored = sessionStorage.getItem(storageKey);
      return stored ? JSON.parse(stored) : null;
    } catch {
      return null;
    }
  }

  function rememberDocument(destination) {
    try {
      sessionStorage.setItem(storageKey, JSON.stringify({tab, destination, time: Date.now()}));
    } catch {
      // The cookie still covers navigation when browser storage is unavailable.
    }
  }

  function forgetDocument() {
    try {
      sessionStorage.removeItem(storageKey);
    } catch {
      // Storage can be disabled independently of cookies.
    }
  }

  const navigationType = performance.getEntriesByType('navigation')[0]?.type;
  const resumingNavigation = navigationType === 'reload' || navigationType === 'back_forward';
  const previous = previousDocument();
  const path = location.pathname;
  const handoff = previous && Date.now() - previous.time < 15000 && previous.destination === path;
  const prior = handoff || (resumingNavigation && previous) ? previous.tab : '';

  if (document.body.hasAttribute('data-share-gate')) {
    setupGate();
  } else {
    watchReader();
  }

  function setupGate() {
    const language = navigator.language.toLowerCase();
    const traditional = /^zh-(?:hant|tw|hk|mo)/.test(language);
    const chinese = language.startsWith('zh');
    const strings = traditional ? {
      title: '閱讀這本書',
      prompt: '開始閱讀以保留一個名額。',
      start: '開始閱讀',
      busy: '閱讀名額已滿，請稍後再試。',
      invitation: '請使用分享者提供的完整邀請連結。',
      retry: '暫時無法連線，請稍後再試。',
    } : chinese ? {
      title: '阅读这本书',
      prompt: '开始阅读后会占用一个名额。',
      start: '开始阅读',
      busy: '阅读名额已满，请稍后再试。',
      invitation: '请使用分享者提供的完整邀请链接。',
      retry: '暂时无法连接，请稍后再试。',
    } : {
      title: 'Read this book',
      prompt: 'Start reading to reserve a place.',
      start: 'Start reading',
      busy: 'All reading places are occupied. Try again shortly.',
      invitation: 'Open the complete invitation link from the person sharing the book.',
      retry: 'Could not connect. Try again shortly.',
    };
    const message = document.getElementById('share-status');
    const start = document.getElementById('share-start');
    document.documentElement.lang = traditional ? 'zh-Hant' : chinese ? 'zh-Hans' : 'en';
    document.title = strings.title;
    document.getElementById('share-heading').textContent = strings.title;
    message.textContent = strings.prompt;
    start.textContent = strings.start;

    function openReader() {
      rememberDocument(path);
      location.reload();
    }

    start.disabled = false;
    start.addEventListener('click', async () => {
      start.disabled = true;
      try {
        const result = await report('start', {key: invitation?.[1] ?? ''});
        if (result.ok) {
          openReader();
          return;
        }
        message.textContent = result.status === 409 ? strings.busy :
          result.status === 403 ? strings.invitation : strings.retry;
      } catch {
        message.textContent = strings.retry;
      }
      start.disabled = false;
    });

    // A normal browser reload can arrive just after the old document reports
    // its departure. The server only accepts this handoff for a recently and
    // explicitly closed page. An idle or disconnected visit needs a new click.
    if (resumingNavigation && prior) {
      forgetDocument();
      report('reload', {prior}).then(result => {
        if (result.ok) openReader();
      }).catch(() => {});
    }
  }

  function watchReader() {
    let destination = '';
    let navigationAt = 0;
    let gone = false;
    let timer = 0;
    let active = false;
    rememberDocument('');

    function requireConfirmation() {
      gone = true;
      forgetDocument();
      clearInterval(timer);
      location.reload();
    }

    async function refresh(action = 'visible', previousTab = '') {
      if (gone) return;
      try {
        const result = await report(action, {prior: previousTab});
        if (gone) return;
        if (result.ok) {
          active = true;
          if (document.hidden) report('hidden').catch(() => {});
        } else if (result.status === 401 || result.status === 409 || result.status === 410) {
          requireConfirmation();
        }
      } catch {
        // The short server-side lease covers lost network connections.
      }
    }

    function scheduleRefresh() {
      clearInterval(timer);
      if (!document.hidden) timer = setInterval(() => refresh(), 8000);
    }

    // Navigation within this book hands the outgoing page over to its next
    // document. A plain tab close takes the separate immediate-release path.
    function trackDestination(href) {
      const next = new URL(href, location.href);
      if (next.origin === share.origin && next.pathname.startsWith(share.pathname) &&
          next.pathname !== path && !next.pathname.startsWith(control.pathname)) {
        destination = next.pathname;
        navigationAt = Date.now();
      }
    }

    document.addEventListener('click', event => {
      if (event.defaultPrevented || event.button !== 0 || event.ctrlKey ||
          event.metaKey || event.shiftKey || event.altKey) return;
      const link = event.target instanceof Element ? event.target.closest('a[href]') : null;
      if (!link || link.hasAttribute('download') || (link.target && link.target !== '_self')) return;
      trackDestination(link.href);
    });

    window.navigation?.addEventListener('navigate', event => {
      destination = '';
      if (!event.hashChange) trackDestination(event.destination.url);
    });

    document.addEventListener('visibilitychange', () => {
      if (gone) return;
      scheduleRefresh();
      if (document.hidden) {
        if (active) report('hidden').catch(() => {});
      } else {
        refresh();
      }
    });

    window.addEventListener('pagehide', () => {
      if (gone) return;
      gone = true;
      clearInterval(timer);
      const next = Date.now() - navigationAt < 10000 ? destination : '';
      rememberDocument(next);
      report(next ? 'handoff' : 'close').catch(() => {});
    });

    window.addEventListener('pageshow', event => {
      if (!event.persisted) return;
      gone = false;
      destination = '';
      const previousTab = previousDocument()?.tab || tab;
      rememberDocument('');
      refresh('reload', previousTab);
      scheduleRefresh();
    });

    refresh(resumingNavigation ? 'reload' : 'visible', prior);
    scheduleRefresh();
  }
})();
