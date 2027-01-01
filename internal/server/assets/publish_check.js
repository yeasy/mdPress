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
  // Where the book is served: "/", or the folder of a book on a shelf.
  const bookRoot = (own => own.slice(0, own.lastIndexOf('/') + 1))('/__mdpress_publish_check');
  const label = t('Publish check', '发布检查');
  const dialog = document.createElement('dialog');
  dialog.id = 'mdpress-publish-check-dialog';
  dialog.setAttribute('aria-labelledby', 'mdpress-publish-check-title');
  dialog.setAttribute('aria-describedby', 'mdpress-publish-check-scope');
  dialog.innerHTML = '<header><h2 id="mdpress-publish-check-title"></h2><button type="button" class="publish-check-close" autofocus>×</button></header>' +
    '<p id="mdpress-publish-check-scope"></p>' +
    '<div class="publish-check-results"><p role="status" id="mdpress-publish-check-feedback" hidden></p><p role="status" id="mdpress-publish-check-status"></p>' +
    '<ul id="mdpress-publish-check-issues"></ul><section class="publish-check-export" hidden></section></div>' +
    '<footer><button type="button" class="publish-check-rerun"></button><button type="button" class="publish-check-download" hidden></button></footer>';
  document.body.append(dialog);

  const close = dialog.querySelector('.publish-check-close');
  const rerun = dialog.querySelector('.publish-check-rerun');
  const status = dialog.querySelector('#mdpress-publish-check-status');
  const list = dialog.querySelector('#mdpress-publish-check-issues');
  const feedback = dialog.querySelector('#mdpress-publish-check-feedback');
  const plan = dialog.querySelector('.publish-check-export');
  const download = dialog.querySelector('.publish-check-download');
  const downloadLabel = t('Download single HTML file', '下载单文件网页');
  dialog.querySelector('h2').textContent = label;
  dialog.querySelector('#mdpress-publish-check-scope').textContent = t(
    'Checks saved source files. Check layout in the exported files.',
    '检查已保存的源文件。排版效果请在导出的文件中查看。'
  );
  close.setAttribute('aria-label', t('Close publish check', '关闭发布检查'));
  close.addEventListener('click', () => dialog.close());
  rerun.addEventListener('click', () => {
    if (!request) feedback.hidden = true;
    runCheck();
  });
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
      const url = new URL(bookRoot + page, location.origin);
      return url.origin === location.origin ? url.href : '';
    } catch (_) {
      return '';
    }
  }

  function showResult({issues, editMode, outlineEditable, page, html}) {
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
    if (editMode && html && !errors.length) showExport(html);
  }

  function showExport(html) {
    plan.hidden = false;
    function add(parent, tag, text) {
      const node = document.createElement(tag);
      node.textContent = text;
      parent.append(node);
      return node;
    }
    function files(title, paths, open = false) {
      const group = add(plan, 'details', '');
      group.open = open;
      add(group, 'summary', title);
      const items = add(group, 'ul', '');
      for (const path of paths) add(items, 'li', path);
    }
    const count = html.chapters.length;
    add(plan, 'p', [html.title, html.author || t('No author', '未署名')].join(' · '));
    const scope = html.multilingual ? t('Current language', '当前语言') : t('Whole book', '整本书');
    files(t(`${scope} · ${count} ${count === 1 ? 'chapter' : 'chapters'}`, `${scope} · ${count} 篇文稿`), html.chapters);
    if (html.attachments?.length) {
      files(t(`Original files included (${html.attachments.length})`, `随书附上 ${html.attachments.length} 份原件`), html.attachments, true);
    }
    if (html.sources?.length) files(t('Cited without the original files', '仅列出处，不附原件'), html.sources);
    const cli = add(plan, 'details', '');
    add(cli, 'summary', t('Export in a terminal', '在终端导出'));
    if (!html.revision) {
      add(cli, 'p', html.multilingual
        ? t('Only the current language was reviewed here. This command exports all languages from disk, including changes since this check. Review each language and its attachments first.',
          '本次仅核对了当前语言。此命令会从磁盘导出所有语言，包含检查后的改动。请先逐一核对各语言的书稿和附件。')
        : t('This book uses plugins or custom PlantUML settings. Run the export in a terminal.',
          '这本书使用了插件或自定义 PlantUML 设置，请在终端导出。'));
    }
    if (!html.multilingual) {
      add(cli, 'p', t('If the book or attachments change, check again and copy the new command.',
        '书稿或附件有变化时，请重新检查并复制新命令。'));
    }
    add(cli, 'p', t('Run this where you started the preview.', '在启动预览的目录中运行。'));
    const code = add(cli, 'code', html.command);
    const copy = add(cli, 'button', t('Copy command', '复制命令'));
    copy.type = 'button';
    copy.addEventListener('click', async () => {
      try {
        await navigator.clipboard.writeText(html.command);
        copy.textContent = t('Copied', '已复制');
      } catch (_) {
        window.getSelection().selectAllChildren(code);
        copy.textContent = t('Select and copy the command above', '请选中并复制上方命令');
      }
    });
    add(cli, 'p', t(`Output: ${html.output}`, `保存到 ${html.output}`));
    if (!html.revision) {
      cli.open = true;
      return;
    }
    download.hidden = false;
    download.textContent = downloadLabel;
    download.onclick = () => downloadBook(html);
  }

  async function downloadBook(html) {
    if (request || fixing) return;
    const controller = request = new AbortController();
    download.disabled = true;
    download.textContent = t('Preparing…', '正在生成…');
    rerun.setAttribute('aria-disabled', 'true');
    let message = t('Export failed. Check again or use the terminal command.', '导出失败。请重新检查，或使用终端命令。');
    let done = false;
    try {
      if (window.__mdpressUnsavedEdits?.()) {
        message = t('Save your edits and check again before downloading.', '还有未保存的改动。请先保存，再重新检查。');
      } else {
        const response = await fetch(new URL('/__mdpress_publish_check.download', location.origin), {
          method: 'POST', redirect: 'error', signal: controller.signal,
          headers: {'Content-Type': 'application/json', 'X-Mdpress-Publish-Check': '1'},
          body: JSON.stringify({revision: html.revision})
        });
        if (response.status === 409) {
          message = t('The book changed. Check again before downloading.', '书稿有变化，请重新检查后下载。');
        } else if (response.ok && response.headers.get('Content-Type') === 'application/octet-stream') {
          const blob = await response.blob();
          if (request !== controller || !dialog.open) return;
          const link = document.createElement('a');
          link.href = URL.createObjectURL(blob);
          link.download = html.name;
          link.click();
          setTimeout(() => URL.revokeObjectURL(link.href), 60000);
          done = true;
          message = t(`Open ${html.name} from your browser’s downloads to review it before sharing.`,
            `请在浏览器的下载记录中打开 ${html.name}，核对后再分享。`);
        } else {
          const payload = await response.json().catch(() => null);
          if (payload?.error) message += ' ' + payload.error;
        }
      }
    } catch (_) {}
    if (request !== controller || !dialog.open) return;
    request = null;
    rerun.removeAttribute('aria-disabled');
    download.disabled = false;
    download.textContent = downloadLabel;
    feedback.hidden = false;
    feedback.dataset.state = done ? 'done' : 'error';
    feedback.textContent = message;
    dialog.querySelector('.publish-check-results').scrollTop = 0;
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
    plan.hidden = download.hidden = true;
    download.disabled = false;
    download.onclick = null;
    plan.replaceChildren();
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
