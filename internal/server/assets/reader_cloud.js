// Cloud connections for the reading assistant. Only a trusted local preview
// serves this file, so published books never carry it. The question tool
// (internal/output/assets/reader_ask.js) passes what the two share.
window.mdpressReaderCloud = function (shared) {
  'use strict';
  if (!document.documentElement.hasAttribute('data-mdpress-reader-cloud') ||
    location.protocol !== 'http:' || !['127.0.0.1', 'localhost', '[::1]'].includes(location.hostname)) return null;

  const { reader, t, stored, node, button, status, settings, connectionChanged, begin, cancel, finish } = shared;
  const cloudPath = '/__mdpress_reader_ai/';
  const browserKey = 'mdpress:reader:cloud:browser';
  const cloudKey = () => reader().askKeys.cloud;
  const keyProviders = new Map([
    ['openai', 'OpenAI'], ['openrouter', 'OpenRouter'], ['anthropic', 'Claude'], ['gemini', 'Gemini'],
    ['deepseek', 'DeepSeek'], ['zhipu', 'Zhipu AI'], ['siliconflow', 'SiliconFlow']
  ]);
  let fallback, browserID;

  function selection() {
    if (!reader()) return null;
    try {
      const saved = JSON.parse(stored('localStorage', cloudKey())) || fallback;
      if (saved && (saved.route === 'chatgpt' || saved.route === 'openrouter' ||
          (saved.route === 'api' && keyProviders.has(saved.provider)))) {
        const accountId = saved.route === 'chatgpt' && validAccountID(saved.accountId) ? saved.accountId : undefined;
        const canUseModel = saved.route !== 'chatgpt' || accountId;
        return { route: saved.route, provider: saved.route === 'api' ? saved.provider : undefined,
          accountId, model: canUseModel && validCloudModel(saved.model) ? saved.model : '', id: saved.id };
      }
    } catch (_) { /* An old preference can be discarded. */ }
    return null;
  }
  function remember(chosen) {
    if (chosen) {
      const current = selection();
      const sameModel = current?.route === chosen.route && current.provider === chosen.provider &&
        current.accountId === chosen.accountId && current.model === chosen.model;
      fallback = { ...chosen, id: (sameModel && current.id) || randomID(16) };
    } else fallback = null;
    stored('localStorage', cloudKey(), fallback ? JSON.stringify(fallback) : null);
  }
  function choose(chosen) {
    remember(chosen);
    connectionChanged();
  }
  function providerName(provider) {
    if (provider === 'zhipu') return t('Zhipu AI', '智谱 AI');
    if (provider === 'siliconflow') return t('SiliconFlow', '硅基流动');
    return keyProviders.get(provider) || '';
  }
  function serviceName(selected) {
    if (selected.route === 'chatgpt') return 'ChatGPT';
    if (selected.route === 'openrouter') return 'OpenRouter';
    return providerName(selected.provider);
  }
  function validCloudModel(name) {
    return typeof name === 'string' && name.length <= 200 && /^[\w./:@+-]+$/.test(name);
  }
  function validAccountID(id) { return typeof id === 'string' && id.length > 0 && id.length <= 200; }
  function randomID(bytes) {
    return Array.from(crypto.getRandomValues(new Uint8Array(bytes)), byte => byte.toString(16).padStart(2, '0')).join('');
  }
  function getBrowserID() {
    if (browserID) return browserID;
    const saved = stored('localStorage', browserKey);
    if (typeof saved === 'string' && /^[a-f0-9]{64}$/.test(saved)) return browserID = saved;
    browserID = randomID(32);
    stored('localStorage', browserKey, browserID);
    return browserID;
  }
  function cloudError(data, status) {
    if (data?.code === 'subscription_sharing_user_not_eligible') {
      return t('This ChatGPT account cannot use its plan here. Choose another connection in settings.', '这个 ChatGPT 账号未获准在此使用套餐额度。可在设置中选择其他连接方式。');
    }
    if (data?.code === 'plan' || data?.code === 'plan_permission') {
      return t('Sign in and allow this reader to use your ChatGPT plan.', '请登录并允许阅读助手使用你的 ChatGPT 套餐额度。');
    }
    if (data?.code === 'connection_changed') {
      return t('The saved API provider changed. Choose and enable a model again in settings.', '保存的 API 服务商已变更，请在设置中重新选择并启用模型。');
    }
    if (data?.code === 'account_changed') {
      return t('The active ChatGPT account changed. Select an account and enable a model in settings.', '当前 ChatGPT 账号已切换，请在设置中选择账号并启用模型。');
    }
    if (data?.code === 'local') return t('Open this book in the local preview to connect a provider.', '请在本机预览中打开这本书，再连接服务商。');
    if (data?.code === 'access_denied' || data?.code === 'denied') return t('Sign-in authorization was declined.', '登录授权未获同意。');
    if (status === 429) return t('The provider’s usage limit was reached. Try again later or change the connection in settings.', '已达到服务商的用量限制。请稍后重试，或在设置中更换连接。');
    if (status === 402) return t('Check the credits or spending limit on this provider account.', '请检查服务商账号的余额或消费上限。');
    if (status === 401 || status === 403) {
      return t('The provider could not authorize this request. Check the connection in settings.', '服务商未能授权此次请求。请在设置中检查连接。');
    }
    return t(data?.error || 'The cloud request failed. Check the connection or try again.', '云端请求失败。请检查连接后重试。');
  }
  async function cloudAPI(path, body, signal) {
    let response;
    const headers = { 'X-Mdpress-Reader': getBrowserID() };
    if (body) headers['Content-Type'] = 'application/json';
    try {
      response = await fetch(cloudPath + path, {
        method: body ? 'POST' : 'GET', headers, body: body ? JSON.stringify(body) : undefined,
        signal, credentials: 'omit', redirect: 'error', cache: 'no-store', referrerPolicy: 'no-referrer'
      });
    } catch (err) {
      if (signal?.aborted) throw err;
      throw new Error(t('The local preview could not reach the cloud connection. Try again from settings.', '本地预览无法访问云端连接。请从设置中重试。'));
    }
    const data = await response.json().catch(() => null);
    if (!response.ok || !data) throw new Error(cloudError(data, response.status));
    return data;
  }

  function connectionSettings(view, active, refreshEnabled, localSettings) {
    const select = node('select');
    select.append(new Option(t('Ollama on this device', '本机 Ollama'), 'ollama'),
      new Option(t('ChatGPT plan', 'ChatGPT 套餐'), 'chatgpt'), new Option('OpenRouter', 'openrouter'),
      new Option(t('API key', 'API 密钥'), 'api'));
    select.value = active.route;
    const label = node('label', t('Connection', '连接方式'));
    label.append(select);
    const controls = node('div');
    view.append(label, controls);
    select.onchange = () => {
      cancel();
      controls.replaceChildren();
      if (select.value === 'ollama') localSettings(controls, active);
      else providerSettings(controls, select.value, active, refreshEnabled);
    };
    select.onchange();
  }

  function providerSettings(view, route, active, refreshEnabled) {
    const controls = node('div');
    const msg = status();
    view.append(controls, msg);
    const selected = node('select');
    const modelLabel = node('label', t('Model', '模型'));
    modelLabel.append(selected);
    const use = button(t('Enable for this book', '为本书启用'), 'reader-primary', () => {
      if (!validCloudModel(selected.value)) return;
      choose({ ...target(), provider: route === 'api' ? account.provider : undefined, model: selected.value });
      settings();
    });
    const models = node('div');
    models.append(modelLabel, use);
    models.hidden = true;
    view.insertBefore(models, msg);
    let account = {};
    let chosenAccount;
    const target = () => ({ route, accountId: route === 'chatgpt' ? account.accountId : undefined });

    async function readStatus(signal) {
      const result = await cloudAPI('status', null, signal);
      if (!signal?.aborted) account = result[route] || {};
    }

    function resetEnabledModel() {
      const configured = selection();
      if (configured?.route !== route) return;
      choose({ ...configured, ...target(), model: '' });
      refreshEnabled();
    }

    function showModels(data) {
      const options = (Array.isArray(data.models) ? data.models : []).filter(item => validCloudModel(item?.id));
      if (!options.length) throw new Error(t('This connection returned no compatible text models.', '此连接未返回兼容的文本模型。'));
      selected.replaceChildren(...options.map(item => new Option(item.name || item.id, item.id)));
      const current = active.route === route && (route !== 'api' || active.provider === account.provider) &&
        (route !== 'chatgpt' || active.accountId === account.accountId) ? active.model : '';
      const preferred = [current, data.defaultModel, route === 'openrouter' ? 'openrouter/free' : '']
        .find(id => options.some(model => model.id === id));
      if (preferred) selected.value = preferred;
      models.hidden = false;
    }

    function busy(handler, message) {
      return async () => {
        const ctrl = begin();
        msg.textContent = message || '';
        view.querySelectorAll('button,input,select').forEach(el => { el.disabled = true; });
        try { await handler(ctrl.signal); }
        catch (err) { if (!ctrl.signal.aborted) msg.textContent = err.message; }
        finally {
          if (finish(ctrl)) {
            view.querySelectorAll('button,input,select').forEach(el => { el.disabled = false; });
          }
        }
      };
    }

    async function findModels(signal) {
      msg.textContent = t('Loading models…', '正在查找模型…');
      const data = await cloudAPI('models', target(), signal);
      if (signal.aborted) return;
      showModels(data);
      msg.textContent = '';
    }
    const loadModels = busy(findModels);

    const activate = busy(async signal => {
      const id = chosenAccount;
      await cloudAPI('activate', { route, accountId: id }, signal);
      if (signal.aborted) return;
      await readStatus(signal);
      if (signal.aborted) return;
      render();
      if (account.accountId !== id) throw new Error(cloudError({ code: 'account_changed' }, 409));
      resetEnabledModel();
      await findModels(signal);
    });

    const disconnect = button(t('Disconnect', '断开连接'), 'reader-secondary', busy(async signal => {
      const result = await cloudAPI('disconnect', target(), signal);
      if (signal.aborted) return;
      resetEnabledModel();
      await readStatus(signal);
      if (signal.aborted) return;
      render();
      if (result.revocationUnconfirmed) {
        const help = node('a', t('Disconnect it in ChatGPT settings.', '可在 ChatGPT 设置中断开连接。'));
        help.href = 'https://learn.chatgpt.com/docs/sign-in-with-chatgpt';
        help.target = '_blank';
        help.rel = 'noopener noreferrer';
        msg.append(t('Signed out locally. Remote disconnect could not be confirmed. ', '已在本机退出登录，未能确认远程撤销。'), help);
      }
    }));

    function accountControls(container) {
      if (route !== 'chatgpt' && account.account) container.append(node('p', account.account));
      const actions = node('div', '', 'reader-ask-actions');
      actions.append(button(t('Find models', '查找模型'), 'reader-secondary', loadModels), disconnect);
      container.append(actions);
    }

    function renderKey() {
      const select = node('select');
      for (const id of keyProviders.keys()) select.append(new Option(providerName(id), id));
      select.value = account.provider || (active.route === 'api' ? active.provider : 'openai');
      const label = node('label', t('Provider', '服务商'));
      label.append(select);
      const fields = node('div');
      controls.append(label, fields);
      select.onchange = () => {
        fields.replaceChildren();
        models.hidden = true;
        msg.textContent = '';
        if (account.connected && select.value === account.provider) { accountControls(fields); return; }
        const form = node('form');
        const key = node('input');
        key.type = 'password'; key.autocomplete = 'off'; key.required = true; key.maxLength = 4096;
        const secret = node('label', t('API key', 'API 密钥'));
        secret.append(key);
        const saveKey = node('button', t('Connect', '连接'), 'reader-primary');
        saveKey.type = 'submit';
        form.append(secret, saveKey);
        form.onsubmit = event => {
          event.preventDefault();
          const value = key.value.trim();
          if (!value) return;
          key.value = '';
          const provider = select.value;
          busy(async signal => {
            const data = await cloudAPI('key', { provider, key: value }, signal);
            if (signal.aborted) return;
            const configured = selection();
            if (configured?.route === 'api') {
              choose({ route, provider, model: '' });
              refreshEnabled();
            }
            account = { connected: true, provider };
            render(); showModels(data);
          }, t('Checking connection…', '正在验证连接…'))();
        };
        fields.append(form);
      };
      select.onchange();
    }

    function chatGPTProfile() {
      const profiles = Array.isArray(account.accounts) ? account.accounts.filter(profile => validAccountID(profile?.id)) : [];
      if (!profiles.length) { chosenAccount = ''; return null; }
      if (chosenAccount !== '' && !profiles.some(profile => profile.id === chosenAccount)) {
        chosenAccount = [account.accountId, active.accountId, profiles[0].id].find(id => profiles.some(profile => profile.id === id));
      }
      const select = node('select');
      for (const profile of profiles) {
        const label = profile.label || t('ChatGPT account', 'ChatGPT 账号');
        select.append(new Option(profile.connected ? label : label + t(' (signed out)', '（已退出）'), profile.id));
      }
      select.append(new Option(t('Use another account', '使用其他账号'), ''));
      select.value = chosenAccount;
      select.onchange = () => {
        chosenAccount = select.value;
        const profile = profiles.find(profile => profile.id === chosenAccount);
        if (profile?.connected && profile.authorized && chosenAccount !== account.accountId) activate();
        else {
          render();
          controls.querySelector('select')?.focus();
        }
      };
      const label = node('label', t('ChatGPT account', 'ChatGPT 账号'));
      label.append(select);
      controls.append(label);
      return profiles.find(profile => profile.id === chosenAccount);
    }

    function render() {
      controls.replaceChildren();
      models.hidden = true;
      msg.textContent = '';
      if (route === 'api') { renderKey(); return; }
      const profile = route === 'chatgpt' ? chatGPTProfile() : null;
      const current = route !== 'chatgpt' || (!!chosenAccount && chosenAccount === account.accountId);
      if (current && account.connected && account.authorized !== false) { accountControls(controls); return; }
      if (profile?.connected && profile.authorized) {
        controls.append(button(t('Use this account', '使用此账号'), 'reader-primary', activate));
        return;
      }
      if (profile?.connected && !profile.authorized) {
        controls.append(node('p', t('This account has not granted ChatGPT plan usage.', '此账号尚未授权使用 ChatGPT 套餐额度。')));
      }
      const label = route === 'chatgpt' ? t('Continue with ChatGPT', '使用 ChatGPT 继续') : t('Continue with OpenRouter', '使用 OpenRouter 继续');
      const actions = node('div', '', 'reader-ask-actions');
      actions.append(button(label, 'reader-primary', () => {
        const popup = window.open('about:blank', '_blank');
        if (!popup) { msg.textContent = t('Allow the browser to open the sign-in tab and try again.', '请允许浏览器打开登录标签页后重试。'); return; }
        popup.opener = null;
        signIn(popup);
      }));
      if (current && account.connected) actions.append(disconnect);
      controls.append(actions);
    }

    async function waitForSignIn(signal, loadAfterSignIn = false) {
      controls.replaceChildren();
      msg.textContent = t('Complete sign-in in the browser tab.', '请在浏览器标签页中完成登录。');
      const stop = button(t('Cancel sign-in', '取消登录'), 'reader-secondary', async () => {
        const ctrl = begin();
        stop.disabled = true;
        try {
          await cloudAPI('cancel', { route }, ctrl.signal);
          if (ctrl.signal.aborted) return;
          await readStatus(ctrl.signal);
          if (ctrl.signal.aborted) return;
          chosenAccount = account.accountId;
          render();
        } catch (err) {
          if (!ctrl.signal.aborted) { render(); msg.textContent = err.message; }
        } finally { finish(ctrl); }
      });
      controls.append(stop);
      const deadline = Date.now() + 5 * 60 * 1000;
      while (!signal.aborted && Date.now() < deadline) {
        await readStatus(signal);
        if (signal.aborted) return;
        if (!account.pending) {
          if (account.code === 'canceled') {
            chosenAccount = account.accountId;
            render();
            return;
          }
          if (account.connected && !account.error) {
            chosenAccount = account.accountId;
            resetEnabledModel();
          }
          render();
          if (account.error) msg.textContent = cloudError(account, 400);
          else if (account.connected && account.authorized !== false && loadAfterSignIn) await findModels(signal);
          else if (!account.connected && account.authorized !== false) msg.textContent = t('Sign-in did not complete. Try again.', '登录未完成，请重试。');
          return;
        }
        await new Promise(resolve => setTimeout(resolve, 900));
      }
      if (!signal.aborted) {
        await cloudAPI('cancel', { route }, signal);
        if (signal.aborted) return;
        chosenAccount = account.accountId;
        render();
        msg.textContent = t('Sign-in timed out. Try again.', '登录超时，请重试。');
      }
    }

    function signIn(popup) {
      const task = busy(async signal => {
        let opened = false;
        try {
          const { url } = await cloudAPI('login', { route, accountId: route === 'chatgpt' ? chosenAccount : undefined }, signal);
          if (signal.aborted) return;
          const target = new URL(url);
          const origin = route === 'chatgpt' ? 'https://auth.openai.com' : 'https://openrouter.ai';
          if (target.origin !== origin || target.username || target.password) throw new Error(t('The sign-in link is invalid.', '登录链接无效。'));
          popup.location.replace(target.href);
          opened = true;
          await waitForSignIn(signal, true);
        } finally { if (!opened) popup.close(); }
      }, t('Complete sign-in in the browser tab.', '请在浏览器标签页中完成登录。'));
      task();
    }

    busy(async signal => {
      await readStatus(signal);
      if (signal.aborted) return;
      if (account.pending) await waitForSignIn(signal);
      else render();
    })();
  }

  function approve(view, selected, refs, signal) {
    if (signal.aborted) return Promise.resolve(false);
    const name = serviceName(selected);
    const details = node('details');
    details.append(node('summary', t(`Question and ${refs.length} excerpts to ${name}`, `将问题和 ${refs.length} 段原文发送给 ${name}`)));
    for (const ref of refs) details.append(node('h4', ref.label), node('blockquote', ref.text, 'reader-ask-quote'));
    return new Promise(resolve => {
      const actions = node('div', '', 'reader-ask-actions');
      const send = button(t(`Send to ${name}`, `发送给 ${name}`), 'reader-primary', () => close(true));
      const abort = () => close(false);
      function close(approved) {
        signal.removeEventListener('abort', abort);
        view.replaceChildren();
        resolve(approved);
      }
      signal.addEventListener('abort', abort, { once: true });
      actions.append(send);
      view.append(details, actions);
      send.focus();
    });
  }

  async function answer(selected, question, refs, signal) {
    const { route, provider, model, accountId } = selected;
    const result = await cloudAPI('ask', { route, provider, accountId, model, question, language: t('en', 'zh'),
      excerpts: refs.map(ref => ({ title: ref.label, text: ref.text })) }, signal);
    return result.answer;
  }

  return { selection, remember, forget() { fallback = null; }, serviceName, settings: connectionSettings, approve, answer };
};
