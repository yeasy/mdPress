// Loaded only by the local preview server.
(function () {
  'use strict';
  const zh = /^zh\b/i.test(document.documentElement.lang);
  const t = (english, chinese) => zh ? chinese : english;
  // The preview's own tools sit together after the reader's, set off by a rule.
  function authorTools(header) {
    let group = header.querySelector(':scope > .header-author-tools');
    if (!group) {
      group = document.createElement('div');
      group.className = 'header-author-tools';
      group.setAttribute('role', 'group');
      group.setAttribute('aria-label', t('Author tools', '作者工具'));
      header.append(group);
    }
    return group;
  }
  const label = t('Publish check', '发布检查');
  const dialog = document.createElement('dialog');
  dialog.id = 'mdpress-publish-check-dialog';
  dialog.setAttribute('aria-labelledby', 'mdpress-publish-check-title');
  dialog.setAttribute('aria-describedby', 'mdpress-publish-check-scope');
  dialog.innerHTML = '<header><h2 id="mdpress-publish-check-title"></h2><button type="button" class="publish-check-close" autofocus>×</button></header>' +
    '<p id="mdpress-publish-check-scope"></p>' +
    '<div class="publish-check-results"><p role="status" id="mdpress-publish-check-feedback" hidden></p><p role="status" id="mdpress-publish-check-status"></p><ul id="mdpress-publish-check-issues"></ul></div>' +
    '<footer><button type="button" class="publish-check-rerun"></button></footer>';
  document.body.append(dialog);

  const close = dialog.querySelector('.publish-check-close');
  const rerun = dialog.querySelector('.publish-check-rerun');
  const status = dialog.querySelector('#mdpress-publish-check-status');
  const list = dialog.querySelector('#mdpress-publish-check-issues');
  const feedback = dialog.querySelector('#mdpress-publish-check-feedback');
  dialog.querySelector('h2').textContent = label;
  dialog.querySelector('#mdpress-publish-check-scope').textContent = t(
    'Checks saved source files. Check layout in the exported files.',
    '检查已保存的源文件。排版效果请在导出的文件中查看。'
  );
  close.setAttribute('aria-label', t('Close publish check', '关闭发布检查'));
  close.addEventListener('click', () => dialog.close());
  rerun.addEventListener('click', runCheck);
  // Keep the book's navigation and search shortcuts outside the modal.
  dialog.addEventListener('keydown', event => event.stopPropagation());

  const trigger = document.createElement('button');
  trigger.id = 'mdpress-publish-check-trigger';
  trigger.type = 'button';
  trigger.setAttribute('aria-label', label);
  trigger.setAttribute('aria-haspopup', 'dialog');
  trigger.setAttribute('aria-controls', dialog.id);
  trigger.dataset.tipDetail = t('Find missing chapters and broken links', '查找遗漏的章节和失效的链接');
  trigger.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m3 6 2 2 4-4m3 3h8M3 12l2 2 4-4m3 3h8M3 18l2 2 4-4m3 3h8"/></svg><span></span>';
  trigger.querySelector('span').textContent = label;
  // An occasional tool: it waits in the toolbar's "more" menu where there is one.
  const header = document.querySelector('.header-right');
  if (window.__mdpressMoreTools?.(trigger)) {
    // Placed in the menu.
  } else if (header) {
    authorTools(header).append(trigger);
  } else {
    trigger.classList.add('publish-check-floating');
    document.body.append(trigger);
  }
  trigger.addEventListener('click', () => {
    dialog.showModal();
    runCheck();
  });

  let request;
  let refreshNavigation = false;
  const flashKey = 'mdpress-outline-saved';
  let savedChapter;
  function chapterAdded(file, source, title) {
    refreshNavigation = true;
    if (!dialog.open) return;
    const text = t(`${file} was added to ${source}.`, `已将 ${file} 加入 ${source}。`);
    feedback.textContent = text;
    delete feedback.dataset.state;
    feedback.hidden = false;
    savedChapter = {file, title, text, page: location.pathname, at: Date.now()};
    try { sessionStorage.setItem(flashKey, JSON.stringify(savedChapter)); } catch (_) {}
    rerun.focus();
    runCheck();
  }
  // A chapter insertion changes navigation for the whole book. The normal
  // preview rebuild swaps only the article and keeps the previous sidebar.
  document.addEventListener('reader-book-rebuild', () => {
    if (refreshNavigation) location.reload();
  });
  try {
    const saved = JSON.parse(sessionStorage.getItem(flashKey));
    sessionStorage.removeItem(flashKey);
    if (saved?.page === location.pathname && Date.now() - saved.at < 60000) {
      savedChapter = saved;
      dialog.showModal();
      feedback.textContent = saved.text;
      feedback.hidden = false;
      runCheck();
    }
  } catch (_) {}
  dialog.addEventListener('close', () => {
    if (dialog.open) return;
    request?.abort();
    request = null;
    feedback.hidden = true;
    delete feedback.dataset.state;
    savedChapter = null;
    try { sessionStorage.removeItem(flashKey); } catch (_) {}
  });

  function chapterPath(page) {
    if (typeof page !== 'string' || !page.endsWith('.html')) return '';
    try {
      for (const part of page.split('/')) {
        const name = decodeURIComponent(part);
        if (!name || name === '.' || name === '..' || /[\\/:?#\u0000-\u001f\u007f]/.test(name)) return '';
      }
      const url = new URL('/' + page, location.origin);
      return url.origin === location.origin ? url.href : '';
    } catch (_) {
      return '';
    }
  }

  function showResult({issues, editMode, outlineEditable, page}) {
    const chapter = savedChapter && chapterPath(page);
    if (chapter && savedChapter.file) {
      const link = document.createElement('a');
      link.href = chapter;
      link.textContent = t(`Open “${savedChapter.title}”`, `打开《${savedChapter.title}》`);
      feedback.replaceChildren(savedChapter.text + ' ', link);
    }
    const errors = issues.filter(issue => issue.severity === 'error');
    const warnings = issues.filter(issue => issue.severity === 'warning');
    status.dataset.state = errors.length ? 'error' : warnings.length ? 'warning' : 'clean';
    status.textContent = issues.length ? t(
      `${errors.length} ${errors.length === 1 ? 'error' : 'errors'} · ${warnings.length} ${warnings.length === 1 ? 'warning' : 'warnings'}`,
      `${errors.length} 个错误 · ${warnings.length} 个警告`
    ) : t('No source issues found.', '未发现源文件问题。');

    for (const issue of [...errors, ...warnings]) {
      const row = document.createElement('li');
      row.dataset.severity = issue.severity;
      const severity = document.createElement('span');
      severity.className = 'publish-check-severity';
      severity.textContent = issue.severity === 'error' ? t('Error', '错误') : t('Warning', '警告');
      const message = document.createElement('p');
      message.textContent = issue.kind === 'unlisted-chapter'
        ? t(issue.message, '此 Markdown 文件未列入目录，构建时会跳过。')
        : issue.message;
      row.append(severity, message);

      const href = chapterPath(issue.page);
      if (href || issue.file) {
        const source = document.createElement(href ? 'a' : 'span');
        source.className = 'publish-check-source';
        source.textContent = (issue.file || t('Open chapter', '打开章节')) + (issue.line > 0 ? ':' + issue.line : '');
        if (href) {
          source.href = href;
          source.target = '_self';
          source.addEventListener('click', () => dialog.close());
        }
        row.append(source);
      }
      if (issue.kind === 'unlisted-chapter' && issue.file) {
        const source = issue.outlineSource || t('the active chapter list', '当前项目目录文件');
        if (outlineEditable) {
          const action = document.createElement('button');
          action.type = 'button';
          action.className = 'publish-check-add';
          action.textContent = t('Add to outline…', '加入目录…');
          action.addEventListener('click', async () => {
            action.disabled = true;
            try {
              const {editOutline} = await import('/__mdpress_publish_check.outline.js');
              await editOutline(row, action, issue.file, source, t, chapterAdded);
            } catch (_) {
              feedback.hidden = false;
              feedback.textContent = t('Could not open the chapter form. Try again.', '无法打开章节表单，请重试。');
            } finally {
              action.disabled = false;
            }
          });
          row.append(action);
        } else {
          const hint = document.createElement('p');
          hint.textContent = t(`Add this file to ${source} at its intended position, then check again.`,
            `在 ${source} 的目标位置加入此文件，再点「重新检查」。`);
          if (!editMode) {
            hint.append(t(' To choose a position here, restart the local preview with --edit.',
              ' 如需在此选择位置，请用 --edit 重新启动本机预览。'));
          }
          row.append(hint);
        }
      }
      if (Array.isArray(issue.fixes) && issue.fixes.length) row.append(fixControls(issue.fixes));
      list.append(row);
    }
  }

  // A fix the check proposed: one button per plausible target, or a field
  // for a value only the author knows. The server applies only fixes the
  // check still proposes for the file as it is now.
  function fixControls(fixes) {
    const box = document.createElement('div');
    box.className = 'publish-check-fixes';
    const choices = fixes.filter(fix => fix.from && fix.to && !fix.input);
    if (choices.length > 1) {
      const hint = document.createElement('span');
      hint.textContent = t('Did you mean:', '可能是：');
      box.append(hint);
    }
    for (const fix of choices) {
      const button = document.createElement('button');
      button.type = 'button';
      button.className = 'publish-check-fix';
      const target = document.createElement('code');
      target.textContent = fix.to;
      button.append(choices.length > 1 ? '' : t('Change to ', '改为 '), target);
      button.title = `${fix.file}:${fix.line}  ${fix.from} → ${fix.to}`;
      button.addEventListener('click', () => applyFix(fix, '', box));
      box.append(button);
    }
    for (const fix of fixes.filter(fix => fix.input === 'author')) {
      const form = document.createElement('form');
      form.className = 'publish-check-input';
      const input = document.createElement('input');
      input.type = 'text';
      input.required = true;
      input.maxLength = 200;
      input.autocomplete = 'name';
      input.placeholder = t('Author name', '作者姓名');
      input.setAttribute('aria-label', t('Author name', '作者姓名'));
      const add = document.createElement('button');
      add.type = 'submit';
      add.textContent = t(`Add to ${fix.file}`, `写入 ${fix.file}`);
      form.append(input, add);
      form.addEventListener('submit', event => {
        event.preventDefault();
        if (input.value.trim()) applyFix(fix, input.value.trim(), form);
      });
      box.append(form);
    }
    return box;
  }

  let fixing = false;
  async function applyFix(fix, value, controls) {
    if (fixing || request) return;
    fixing = true;
    for (const control of controls.querySelectorAll('button, input')) control.disabled = true;
    feedback.hidden = true;
    let done = false;
    let message = t('Could not apply the fix. Try again.', '无法完成修复，请重试。');
    try {
      const response = await fetch(new URL('/__mdpress_publish_check.fix', location.origin), {
        method: 'POST',
        headers: {'Content-Type': 'application/json', 'X-Mdpress-Publish-Check': '1'},
        body: JSON.stringify({id: fix.id, value}),
        redirect: 'error'
      });
      if (response.status === 204) {
        done = true;
        message = fix.input === 'author'
          ? t(`Added the author to ${fix.file}.`, `已在 ${fix.file} 中写入作者。`)
          : t(`Changed ${fix.file}, line ${fix.line}: ${fix.from} → ${fix.to}`, `已修改 ${fix.file} 第 ${fix.line} 行：${fix.from} → ${fix.to}`);
      } else if (response.status === 409) {
        message = t('The source changed after the check. The list is up to date again.', '源文件在检查后有改动，已重新检查。');
      } else if (response.status === 422) {
        message = t('Enter the author on one line, up to 200 characters.', '请在一行内填写作者，不超过 200 个字。');
      } else if (response.status === 429) {
        message = t('A check is running. Try again in a moment.', '检查正在进行，请稍后再试。');
      } else {
        const payload = await response.json().catch(() => null);
        if (typeof payload?.error === 'string' && payload.error) message = payload.error;
      }
    } catch (_) {}
    fixing = false;
    feedback.textContent = message;
    feedback.dataset.state = done ? 'done' : 'error';
    feedback.hidden = false;
    rerun.focus();
    runCheck();
  }

  async function runCheck() {
    if (request) return;
    const controller = request = new AbortController();
    rerun.setAttribute('aria-disabled', 'true');
    rerun.textContent = t('Check again', '重新检查');
    status.dataset.state = 'pending';
    status.textContent = t('Checking saved source…', '正在检查已保存的源文件…');
    list.replaceChildren();
    dialog.querySelector('.publish-check-results').scrollTop = 0;
    let failure = t('Could not check the saved source.', '无法检查已保存的源文件。');
    try {
      const url = new URL('/__mdpress_publish_check', location.origin);
      if (savedChapter?.file) url.searchParams.set('chapter', savedChapter.file);
      const response = await fetch(url, {
        headers: {'X-Mdpress-Publish-Check': '1'},
        redirect: 'error',
        signal: controller.signal
      });
      if (response.status === 429) {
        failure = t('A check is already running. Try again in a moment.', '已有检查在运行，请稍后重试。');
        throw new Error();
      }
      const payload = await response.json();
      if (!response.ok) {
        if (typeof payload?.error === 'string' && payload.error) failure = payload.error;
        throw new Error();
      }
      if (!Array.isArray(payload?.issues) || payload.issues.some(issue =>
        !issue || !['error', 'warning'].includes(issue.severity) || typeof issue.message !== 'string'
      )) throw new Error();
      if (request === controller && dialog.open) showResult(payload);
    } catch (_) {
      if (request !== controller || !dialog.open || controller.signal.aborted) return;
      status.dataset.state = 'error';
      status.textContent = failure;
      rerun.textContent = t('Retry', '重试');
    } finally {
      if (request === controller) {
        request = null;
        rerun.removeAttribute('aria-disabled');
      }
    }
  }
})();
