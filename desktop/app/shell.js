'use strict';
(() => {
  const api = window.desktop, editor = window.editor;
  const $ = selector => document.querySelector(selector);
  const all = selector => document.querySelectorAll(selector);
  const button = action => $('[data-action="' + action + '"]');
  const text = (tag, content) => {
    const el = document.createElement(tag);
    el.textContent = content;
    return el;
  };
  const tr = (en, zh) => lang === 'zh' ? zh : en;
  const readLabel = value => tr(...value.split('|'));
  let lang, dark, project, doc, report, lastQuery, busy = false, noticeTimer, interrupted;
  let drafts = [], draftTimer, draftStored = false, countTimer;
  let mode = 'live', showChapters = false;
  const isFolder = () => project && !project.single;
  const canExportBook = () => isFolder() && (!project.multilingual || !!project.language);
  const editionLabel = language => language ?
    ' · ' + language.name + ' (' + (language.dir === '.' ? tr('root', '根目录') : language.dir + '/') + ')' : '';
  const dirty = () => doc && !doc.readonly && (doc.unsaved || doc.recovered || editor.text() !== doc.saved);
  const label = () => doc?.path.split('/').pop() || tr('Untitled', '未命名');

  function appearance() {
    document.documentElement.dataset.theme = dark ? 'dark' : 'light';
    document.documentElement.dataset.appearance = dark ? 'dark' : 'light';
    if (doc) editor.theme(dark);
    api.appearance(dark);
    all('[data-action=theme]').forEach(el => el.replaceChildren(icon(dark ? 'sun' : 'moon')));
  }

  function localize() {
    document.documentElement.lang = lang;
    all('[data-en]').forEach(el => { el.textContent = el.dataset[lang]; });
    all('[data-placeholder]').forEach(el => {
      el.placeholder = readLabel(el.dataset.placeholder);
      el.setAttribute('aria-label', el.placeholder);
    });
    all('[data-hint]').forEach(el => {
      el.title = readLabel(el.dataset.hint);
      el.setAttribute('aria-label', el.title);
    });
    all('[data-icon]').forEach(el => {
      el.querySelector(':scope > svg')?.remove();
      el.prepend(icon(el.dataset.icon));
    });
    appearance();
  }

  function notify(value, reveal = false, error = false) {
    clearTimeout(noticeTimer);
    $('#message span').textContent = value;
    button('openExport').hidden = button('reveal').hidden = !reveal;
    $('#message').hidden = false;
    if (!error) noticeTimer = setTimeout(() => { $('#message').hidden = true; }, reveal ? 12000 : 5200);
  }

  // Serialize transitions so a slow read or an old save can never replace a
  // different document. Keep the current draft until the next one is ready.
  async function run(task, message, cancellable = false) {
    if (busy) return;
    busy = true;
    interrupted = false;
    $('#message').hidden = true;
    const focus = document.activeElement;
    $('#progress span').textContent = message || tr('Opening…', '打开中…');
    button('cancel').hidden = !cancellable;
    const timer = setTimeout(() => { $('#progress').hidden = false; }, 400);
    $('#desk').inert = true;
    $('#welcome').inert = true;
    try { await task(); }
    catch (error) {
      notify(interrupted ? tr('Stopped', '已停止') : error.message, false, !interrupted);
    } finally {
      clearTimeout(timer);
      $('#progress').hidden = true;
      $('#desk').inert = false;
      $('#welcome').inert = false;
      busy = false;
      if ($('#desk').hidden || $('dialog[open]')) return;
      if (focus?.matches('input') && focus.offsetWidth) focus.focus();
      else if (doc) editor.focus();
    }
  }

  // Work that was open when the app last stopped without saving.
  function showDrafts() {
    $('#drafts').hidden = !drafts.length;
    $('#drafts').replaceChildren(...drafts.map(draft => {
      const row = text('div', '');
      const about = text('span', '');
      about.append(text('b', draft.name || tr('Untitled', '未命名')), text('small', tr('Unsaved draft · ', '未保存的草稿 · ') +
        new Date(draft.time).toLocaleString(lang, { dateStyle: 'medium', timeStyle: 'short' })));
      const restore = text('button', tr('Restore', '恢复'));
      restore.className = 'primary';
      restore.onclick = () => run(() => recoverDraft(draft.id));
      const discard = text('button', tr('Delete', '删除'));
      discard.onclick = () => run(async () => { drafts = await api.forgetDraft(draft.id); showDrafts(); });
      row.append(icon('pen'), about, restore, discard);
      return row;
    }));
  }

  async function recoverDraft(id) {
    const draft = await api.recover(id);
    drafts = drafts.filter(item => item.id !== id);
    showDrafts();
    if (draft.project) await showProject({ ...draft.project, selected: '' });
    else { resetIndex(); panel('files'); }
    load(draft.text, draft.path, draft.version);
    // Only now does the stored copy belong to the open document. Opening the
    // project cleared the editor, which would have removed the copy.
    doc.recovered = draftStored = true;
    update();
    if (draft.missing) notify(tr('The original file is no longer there. Your text was restored as a new note.',
      '找不到原文件，内容已恢复为一篇新笔记。'));
  }

  // Schedule from the first change and snapshot the latest text. Continuous
  // typing must not postpone recovery, and undo can restore an unsaved draft.
  function keepDraft() {
    if (!dirty()) {
      clearTimeout(draftTimer);
      draftTimer = undefined;
      if (draftStored) api.draft(null).catch(() => {});
      draftStored = false;
    } else if (draftTimer === undefined) {
      draftTimer = setTimeout(() => {
        draftTimer = undefined;
        if (!dirty()) return;
        draftStored = true;
        const active = doc;
        api.draft({ path: doc.path, text: editor.text(), version: doc.version }).catch(() => {
          if (doc === active && dirty()) notify(tr('Could not keep a recovery copy. Save your work now.',
            '无法写入恢复副本，请立即保存。'), false, true);
        });
      }, 700);
    }
  }

  function showRecent(items) {
    $('#clear').hidden = !items.length;
    $('#dropHint').hidden = Boolean(items.length);
    $('#recents').replaceChildren(...items.map((item, index) => {
      const row = text('button', '');
      const span = text('span', '');
      const resume = item.folder && item.file;
      span.append(text('b', item.name), text('small', resume ? tr('Continue · ', '继续 · ') + item.file : item.parent));
      row.title = resume ? item.parent + '\n' + item.file : item.parent;
      row.append(icon(item.folder ? 'folder' : 'file'), span);
      row.onclick = () => run(async () => {
        try { await replace(() => api.recent(index)); }
        catch (error) { showRecent(await api.recents()); throw error; }
      });
      return row;
    }));
  }

  function panel(id) {
    $('aside').hidden = false;
    const pane = id === 'chapters' ? 'files' : id;
    all('.pane').forEach(el => { el.hidden = el.id !== pane; });
    all('nav button').forEach(el => el.setAttribute('aria-pressed', el.dataset.action === id));
    if (pane === 'files') {
      showChapters = id === 'chapters';
      $('#filter').value = '';
      files();
    }
    if (id === 'search' && report) $('#query').focus();
  }

  function files() {
    button('chapters').hidden = !project?.chapters.length;
    $('#chapterWarning').hidden = !project?.book || project.chapters.length > 0;
    if (showChapters && button('chapters').hidden) {
      showChapters = false;
      if (!$('#files').hidden) return panel('files');
    }
    const placeholder = showChapters ? tr('Filter chapters', '筛选章节') : readLabel($('#filter').dataset.placeholder);
    $('#filter').placeholder = placeholder;
    $('#filter').setAttribute('aria-label', placeholder);
    const query = $('#filter').value.toLowerCase().trim();
    $('#root').textContent = (project?.language ? project.language.name + ' · ' : '') + (project?.name || tr('New note', '新建笔记'));
    $('#root').title = project?.root || '';
    button('refresh').hidden = !project;
    $('#filter').hidden = !isFolder();
    const items = showChapters ? project.chapters : project?.files || [];
    const rows = [];
    for (const item of items) {
      if (query && !item.path.toLowerCase().includes(query) && !item.name.toLowerCase().includes(query)) continue;
      const el = text('button', '');
      if (showChapters) {
        if (!query && item.section) rows.push(text('h2', item.section));
        el.className = 'chapter';
        el.style.setProperty('--depth', Math.min(item.depth, 5));
        el.textContent = item.name;
      } else {
        const description = text('span', item.name);
        description.className = 'fileLabel';
        const parent = item.path.slice(0, -item.name.length);
        if (parent) description.append(text('small', parent));
        el.append(icon('file'), description);
      }
      el.title = item.path;
      el.dataset.path = item.path;
      el.setAttribute('aria-current', item.path === doc?.path);
      el.onclick = () => run(() => openDocument(item.path), undefined, true);
      rows.push(el);
    }
    $('#filelist').replaceChildren(...rows);
    if (!query) $('#filelist [aria-current=true]')?.scrollIntoView({ block: 'nearest' });
    if (!rows.length) $('#filelist').append(text('p', query ? tr('No matches', '没有匹配项') :
      isFolder() ? tr('No supported files in this folder.', '文件夹里还没有支持的文档。') :
      tr('Open a folder to see your other documents here.', '打开文件夹，就能在这里切换文档。')));
  }

  function state() {
    $('#editor').hidden = !doc;
    $('#tools').hidden = !doc || doc.readonly;
    $('#empty').hidden = Boolean(doc);
    $('#filename').textContent = doc ? (project?.language ? project.language.name + ' · ' : '') + label() : project?.name || '';
    $('#filename').title = doc?.path || '';
    button('mode').replaceChildren(icon(mode === 'live' ? 'code' : 'book'),
      mode === 'live' ? tr('Source', '源码') : tr('Live preview', '实时预览'));
    for (const name of ['mode', 'find', 'saveAs']) button(name).disabled = !doc;
    button('save').disabled = !doc || doc.readonly;
    button('export').disabled = !doc && !canExportBook();
    update();
  }

  function update() {
    const changed = dirty();
    document.title = (changed ? '• ' : '') + (doc ? label() + ' — ' : '') + 'mdPress';
    $('#status').textContent = !doc ? '' : doc.readonly ? tr('Read only · Save as Markdown to edit', '只读 · 另存为 Markdown 即可编辑') :
      changed || !doc.path ? tr('Not saved', '尚未保存') : tr('Saved', '已保存');
    $('#status').classList.toggle('dirty', Boolean(changed));
    // Counting a long manuscript on every key would slow typing down.
    clearTimeout(countTimer);
    if (doc && editor.text().length > 50000) countTimer = setTimeout(count, 300);
    else count();
    keepDraft();
  }

  function count() {
    if (!doc) { $('#count').textContent = ''; return; }
    const value = editor.text(), words = countWords(value);
    $('#count').textContent = words.toLocaleString() + tr(words === 1 ? ' word' : ' words', ' 字');
    $('#count').title = value.length.toLocaleString() + tr(' characters with Markdown marks', ' 个字符（含 Markdown 标记）');
  }

  function load(content, path = '', version = null, readonly = false, position) {
    $('#welcome').hidden = true;
    $('#desk').hidden = false;
    doc = { path, version, readonly, saved: content, unsaved: !path && content.length > 0 };
    $('#editor').hidden = false;
    $('#outline').replaceChildren();
    editor.load({ text: content, path, readonly, mode, language: lang, dark, position });
    doc.saved = editor.text();
    state();
    files();
  }

  function locate(hit) {
    if (!hit) return;
    const lines = editor.text().split(/\r?\n/);
    const page = hit.page ? lines.findIndex(line => line === '<!-- page ' + hit.page + ' -->') : -1;
    let index = page < 0 ? 0 : page + 1;
    if (hit.heading) {
      const found = lines.findIndex(line => line.replace(/^#+\s*/, '').trim() === hit.heading);
      if (found >= 0) index = found;
    }
    const needle = (hit.needle || lastQuery || '').toLowerCase();
    const found = needle && lines.findIndex((line, i) => i >= index && line.toLowerCase().includes(needle));
    if (found >= index && found !== '' && (page < 0 || !lines.slice(index, found).some(s => s.startsWith('<!-- page ')))) index = found;
    editor.goTo(index + 1);
  }

  async function openDocument(path, hit, initial = false, position) {
    if (doc?.path === path && !initial) return locate(hit);
    if (!initial && !await canLeave()) return;
    const data = await api.read(path);
    if (data.edition) Object.assign(project, data.edition);
    load(data.text, path, data.version, data.version === null, initial && !hit ? position ?? data.position : undefined);
    doc.fingerprint = data.fingerprint;
    locate(hit);
  }

  function resetIndex() {
    report = null;
    $('#kbStart').textContent = isFolder() ? tr('Index this folder', '建立索引') : tr('Choose a folder', '选择文件夹');
    $('#kbEmpty').hidden = false;
    $('#kbReady').hidden = true;
    button('index').hidden = true;
    $('#results').replaceChildren();
    $('#query').value = '';
  }

  function clearDocument() {
    doc = null;
    editor.load({ text: '', path: '', readonly: true, mode, language: lang, dark });
    $('#outline').replaceChildren();
    keepDraft();
  }

  async function showProject(next, shouldIndex = false, position) {
    project = next;
    clearDocument();
    $('#filter').value = '';
    $('#welcome').hidden = true;
    $('#desk').hidden = false;
    const inBook = next.chapters.some(chapter => chapter.path === next.selected);
    panel(shouldIndex ? 'search' : inBook ? 'chapters' : 'files');
    resetIndex();
    if (shouldIndex) files();
    state();
    if (next.selected && !shouldIndex) await openDocument(next.selected, null, true, position);
    if (shouldIndex) await index();
  }

  async function replace(select, shouldIndex = false) {
    if (!await canLeave()) return;
    const next = await select();
    if (next) await showProject(next, shouldIndex);
  }

  async function save(copy = false) {
    if (!doc) return false;
    const value = editor.text();
    if (!doc.path || doc.readonly || copy) {
      const suggested = doc.path ? label().replace(/\.[^.]*$/, '') + (doc.readonly ? '' : tr(' copy', ' 副本')) :
        value.split('\n', 1)[0].replace(/^#+\s*/, '').trim();
      const position = editor.position();
      const next = await api.saveAs(value, suggested);
      if (!next) return false;
      await showProject(next, false, position);
    } else if (dirty()) {
      const { version } = await api.save(doc.path, value, doc.version);
      doc.version = version;
      doc.saved = value;
      doc.recovered = false;
      update();
    }
    return true;
  }

  async function canLeave() {
    if (dirty()) {
      const answer = await api.unsaved();
      if (answer === 'save') {
        if (!await save()) return false;
      } else if (answer !== 'discard') return false;
    }
    // Never restore a caret from text the user discarded onto another revision.
    if (doc?.path) await api.position(doc.path, doc.version || doc.fingerprint, dirty() ? null : editor.position());
    return true;
  }

  async function index() {
    if (!isFolder()) return replace(() => api.choose('folder'), true);
    if (dirty() && !await save()) return;
    if (!isFolder()) return;
    project = await api.refresh();
    files();
    panel('search');
    report = await api.index();
    $('#kbReady').hidden = button('index').hidden = false;
    $('#kbEmpty').hidden = true;
    $('#report summary').textContent = tr(report.documents + ' documents · ' + report.passages + ' passages',
      report.documents + ' 份文档 · ' + report.passages + ' 个段落') + (report.warnings?.length ? ' ⚠' : '');
    $('#report small').textContent = (report.warnings || []).join('\n') ||
      tr('Refresh the index after editing files.', '资料有变化时，请刷新索引。');
    $('#results').replaceChildren();
    setTimeout(() => $('#query').focus(), 0);
  }

  async function query(ask) {
    const value = $('#query').value.trim();
    if (!value) throw new Error(tr('Enter a search term or question.', '请输入关键词或问题。'));
    const model = $('#model').value.trim();
    if (ask && !model) throw new Error(tr('Enter the name of an installed Ollama model.', '请输入已安装的 Ollama 模型名称。'));
    if (ask) localStorage.setItem('model', model);
    const hits = ask ? await api.ask(value, model) : await api.search(value);
    lastQuery = value;
    const rows = hits.map(item => {
      const hit = ask ? item.source : item;
      const row = text('button', '');
      const file = project.files.find(f => f.path === hit.artifact);
      const location = hit.page ? tr(' · p. ', ' · 第 ') + hit.page + tr('', ' 页') : hit.heading ? ' · ' + hit.heading : '';
      row.append(text('b', hit.artifact + location));
      if (ask) row.append(text('p', item.text));
      row.append(text('small', ask ? item.quote : hit.snippet));
      row.onclick = () => {
        if (!file) return notify(hit.artifact + '\n' + hit.snippet, false, true);
        run(() => openDocument(file.path, { ...hit, needle: ask ? item.quote : value }), undefined, true);
      };
      return row;
    });
    $('#results').replaceChildren(...rows);
    if (!rows.length) $('#results').append(text('p', ask ? tr('No answer with a matching quote.', '没有找到可核对引文的回答。') :
      tr('No matches. Try another phrase or refresh the index.', '没有找到匹配的段落。试试其他词或刷新索引。')));
  }

  function sample() {
    return tr(
      '# The garden notebook\n\nA little sunlight, a handful of seeds, and a place to write. Try changing this sentence.\n\n## Early spring\n\n- [x] Save some basil seeds\n- [ ] Plant the first row\n- [ ] Note the date of the first sprout\n\n## First leaves\n\n> The quietest changes are the easiest to miss.\n\nSelect a word and make it **bold**, or switch to *Source* to see the Markdown.\n',
      '# 阳台上的小花园\n\n一把种子，一点阳光，一本笔记。试着把这句话改成你的第一条记录。\n\n## 春播\n\n- [x] 留下几粒罗勒种子\n- [ ] 播下第一行\n- [ ] 记下发芽的日期\n\n## 新叶\n\n> 最安静的变化，常常最容易错过。\n\n选中一个词试试**加粗**，也可以切换到「源码」查看 Markdown。\n');
  }

  function reviewList(parent, label, rows, expanded = false) {
    if (!rows.length) return;
    const details = text('details', '');
    details.open = expanded;
    const list = text('ul', '');
    for (const row of rows) {
      const item = text('li', '');
      item.append(row);
      list.append(item);
    }
    details.append(text('summary', label + ' (' + rows.length + ')'), list);
    $(parent).append(details);
  }

  async function reviewExport(format) {
    const book = $('#scope').value === 'book';
    if (doc && (dirty() || (!book && !doc.path)) && !await save()) return;
    if (!book && doc && !/\.(md|markdown)$/i.test(doc.path) && !await save(true)) return;
    const plan = await api.plan(format, book, $('#attachments').value);
    const { chapters, attachments, unlisted, issues, blocked } = plan;
    const scope = book ? tr('Whole book', '整本书') : tr('Current document', '当前文档');
    const label = format === 'site' ? tr('Website', '网站') : format.toUpperCase();
    $('#reviewScope').textContent = [label, scope + editionLabel(plan.language), plan.title].join(' · ');
    const source = { git: 'Git', readme: 'README', config: tr('Book settings', '书稿配置'), example: tr('Sample', '示例') };
    $('#byline').textContent = plan.author ? [tr('Author', '作者'), plan.author, source[plan.authorSource]].filter(Boolean).join(' · ') :
      tr('No byline', '未署名');
    $('#reviewList').scrollTop = $('#reviewIssues').scrollTop = 0;
    $('#reviewList').replaceChildren();
    reviewList('#reviewList', tr('Included chapters', '将导出的章节'),
      chapters.map(c => c.title ? c.title + ' · ' + c.file : c.file), chapters.length <= 5 || !attachments.length);
    reviewList('#reviewList', tr('Not included', '未列入的文稿'), unlisted);
    const errors = issues.filter(i => i.severity === 'error');
    const missingChapter = !chapters.length || errors.some(i => i.kind === 'missing-chapter');
    const attachmentError = errors.some(i => i.kind === 'attachment' || i.kind === 'unpackaged-site-attachment');
    const pageConflict = errors.some(i => i.kind === 'site-source-conflict');
    const draft = !blocked && errors.length > 0;
    const selected = attachmentError ? tr('Selected files', '已选附件') : tr('Attached files', '随书附件');
    reviewList('#reviewList', selected, attachments.filter(a => a.included).map(a => a.file), true);
    reviewList('#reviewList', tr('References only', '仅列出处'), attachments.filter(a => !a.included).map(a => a.file), true);
    $('#attachmentChoice').hidden = format === 'pdf' || (!attachments.length && !attachmentError);
    $('#reviewIssues').replaceChildren();
    if (blocked || draft) {
      const advice = [];
      if (missingChapter) advice.push(tr('Check the table of contents and restore the missing chapters before trying again.',
        '请检查目录，补齐缺失的章节后重试。'));
      if (pageConflict) advice.push(tr('Remove the navigation link or point it to a separately published page.',
        '请移除这条导航链接，或改为链接到单独发布的网页。'));
      if (attachmentError) advice.push($('#attachments').value === 'include' && format !== 'pdf' ?
        tr('Fix the attachments and try again, or choose “References only”.', '请修复附件后重试，或改选“仅列出处，不附文件”。') :
        tr('Fix the attachments and try again.', '请修复附件后重试。'));
      if (draft) advice.push(tr('Fix these errors before sharing. You can still save a draft.', '分享前请先修正以下错误。仍可保存草稿。'));
      const notice = text('p', advice.join(' '));
      notice.setAttribute('role', 'alert');
      $('#reviewIssues').append(notice);
    }
    const issueText = issue => {
      const detail = document.createDocumentFragment();
      detail.append(issue.message);
      if (issue.file) detail.append(text('small', [issue.file, issue.line].filter(Boolean).join(':')));
      return detail;
    };
    reviewList('#reviewIssues', tr('Errors', '错误'), errors.map(issueText), true);
    reviewList('#reviewIssues', tr('Warnings', '提醒'), issues.filter(i => i.severity !== 'error').map(issueText));
    $('#confirmExport').disabled = blocked;
    $('#confirmExport').classList.toggle('primary', !blocked && !draft);
    $('#confirmExport').textContent = blocked ? tr('Cannot export', '暂无法导出') :
      draft ? tr('Export draft…', '仍然导出草稿…') : tr('Save as…', '选择保存位置…');
    $('#reviewDialog').dataset.draft = String(draft);
    $('#reviewDialog').dataset.format = format;
    $('#reviewDialog').showModal();
  }

  async function command(name, arg) {
    if (name === 'hide') { $('#message').hidden = true; return; }
    if (name === 'dismiss') return $('dialog[open]')?.close();
    if (name === 'finishing') {
      interrupted = false;
      button('cancel').hidden = true;
      $('#progress span').textContent = tr('Saving export…', '正在保存成品…');
      return;
    }
    if (name === 'cancel') {
      if (!busy || button('cancel').hidden) return;
      interrupted = true;
      button('cancel').hidden = true;
      $('#progress span').textContent = tr('Stopping…', '正在停止…');
      return api.cancel();
    }
    if (busy) return;
    if (name === 'publish' && $('#confirmExport').disabled) return;
    if (name === 'backToFormats') {
      $('#reviewDialog').close();
      // Consent to include source files applies only to the reviewed scope
      // and format. A new selection can add chapters and site downloads.
      $('#attachments').value = 'references';
      return $('#exportDialog').showModal();
    }
    if ($('dialog[open]') && !['importURL', 'review', 'publish'].includes(name)) {
      if (name === 'close') $('dialog[open]').close();
      return;
    }
    if (name === 'language') {
      lang = tr('zh', 'en');
      localStorage.setItem('lang', lang);
      localize();
      showDrafts();
      return api.language(lang);
    }
    if (name === 'theme') {
      dark = !dark;
      localStorage.setItem('theme', dark ? 'dark' : 'light');
      return appearance();
    }
    if (name === 'url') return $('#urlDialog').showModal();
    if (name === 'importURL') {
      if (!$('#urlField').reportValidity()) return;
      $('#urlDialog').close();
    }
    if (name === 'review' || name === 'publish') $('dialog[open]')?.close();
    if (name === 'export') {
      if (!doc && !isFolder()) return;
      const book = $('#scope option[value="book"]');
      book.disabled = !canExportBook();
      book.textContent = project?.language ? tr('Whole book', '整本书') + editionLabel(project.language) : book.dataset[lang];
      const file = $('#scope option[value="file"]');
      file.disabled = !doc;
      file.textContent = file.dataset[lang] + editionLabel(project?.language);
      $('#scope').value = doc ? 'file' : 'book';
      $('#attachments').value = 'references';
      return $('#exportDialog').showModal();
    }
    if (!$('#desk').hidden) {
      if (['chapters', 'files', 'outline', 'search'].includes(name)) return panel(name);
      if (name === 'sidebar') { $('aside').hidden = !$('aside').hidden; return; }
      if (name === 'mode' && doc) {
        mode = mode === 'live' ? 'source' : 'live';
        editor.mode(mode);
        state();
        editor.focus();
        return;
      }
      if (name === 'find' && doc) return editor.find();
      if (name === 'undo' || name === 'redo') {
        if (document.activeElement.matches('input')) return document.execCommand(name);
        return doc && editor.format(name);
      }
    }
    if (name === 'search') name = 'library';
    const messages = {
      index: tr('Indexing documents…', '正在建立索引…'), library: tr('Indexing documents…', '正在建立索引…'),
      ask: tr('Checking source quotes…', '正在核对引文…'), query: tr('Searching…', '搜索中…'),
      import: tr('Importing…', '导入中…'), importURL: tr('Importing…', '导入中…'),
      publish: tr('Exporting…', '导出中…'), save: tr('Saving…', '保存中…'),
      review: tr('Checking export…', '正在检查导出内容…'),
    };
    return run(async () => {
      switch (name) {
        case 'home':
          if (!await canLeave()) break;
          showRecent(await api.home());
          showDrafts();
          project = null;
          clearDocument();
          $('#desk').hidden = true;
          $('#welcome').hidden = false;
          document.title = 'mdPress';
          break;
        case 'forget': showRecent(await api.forget()); break;
        case 'close': if (await canLeave()) { clearTimeout(draftTimer); await api.close(); } break;
        case 'file': case 'folder': await replace(() => api.choose(name)); break;
        case 'pending': await replace(() => api.pending()); break;
        case 'drop': await replace(() => api.drop(arg)); break;
        case 'refresh': project = await api.refresh(); files(); state(); break;
        case 'new': case 'sample':
          if (await canLeave()) {
            await api.blank();
            if (!project) resetIndex();
            panel('files');
            load(name === 'sample' ? sample() : '');
          }
          break;
        case 'save': case 'saveAs': await save(name === 'saveAs'); break;
        case 'library': await replace(() => api.choose('folder'), true); break;
        case 'index': await index(); break;
        case 'query': case 'ask': await query(name === 'ask'); break;
        case 'import': case 'importURL': {
          if (!await canLeave()) break;
          const result = await api.import(name === 'importURL' ? $('#urlField').value.trim() : '');
          if (!result) break;
          await showProject(result.project);
          if (result.warnings.length) notify(result.warnings.join('\n'), false, true);
          break;
        }
        case 'review': await reviewExport(arg); break;
        case 'publish': {
          const draft = $('#reviewDialog').dataset.draft === 'true';
          const output = await api.publish(draft);
          if (output) notify((draft ? tr('Draft saved to ', '草稿已保存至 ') : tr('Exported to ', '已导出至 ')) + output, true);
          break;
        }
        case 'reveal': await api.reveal(); break;
        case 'openExport': await api.openExport(); break;
      }
    }, messages[name], ['index', 'query', 'ask', 'library', 'import', 'importURL', 'review', 'publish', 'file'].includes(name));
  }

  async function insertImage(token, select) {
    if (token == null) return;
    try {
      if (!/\.(md|markdown)$/i.test(doc?.path || '')) {
        throw new Error(tr('Save the Markdown document first, so its images have a folder.',
          '请先保存 Markdown 文稿，图片会存放在文稿旁的 images 文件夹中。'));
      }
      const markdown = await select();
      if (!editor.finishImage(token, markdown)) {
        throw new Error(tr('The document changed while the image was being added. Insert it again.', '添加图片时文稿有改动，请重新插入。'));
      }
    } catch (error) {
      editor.finishImage(token, '');
      throw error;
    }
  }

  editor.onChange = update;
  editor.onImage = (token, data) => run(() => insertImage(token, () => api.pasteImage(data)));
  editor.onSave = () => command('save');
  editor.onOutline = headings => {
    $('#outline').replaceChildren(...headings.map(item => {
      const row = text('button', item.text);
      row.style.setProperty('--indent', Math.max(0, item.level - 1));
      row.onclick = () => { editor.focus(); editor.goTo(item.line); };
      return row;
    }));
    if (!headings.length) $('#outline').append(text('p', tr('Headings appear here.', '文中的标题会显示在这里。')));
  };
  editor.onLink = href => run(async () => {
    if (/^https?:\/\//i.test(href)) return api.link(href);
    if (!project || !doc) return;
    const root = 'https://local.invalid/';
    const url = new URL(href, root + doc.path.split('/').map(encodeURIComponent).join('/'));
    const path = decodeURIComponent(url.pathname.slice(1));
    if (url.origin !== 'https://local.invalid' || !project.files.some(f => f.path === path)) {
      throw new Error(tr('This link is outside the open folder.', '此链接不在打开的文件夹内。'));
    }
    await openDocument(path, { needle: decodeURIComponent(url.hash.slice(1)).replaceAll('-', ' ') });
  });
  document.addEventListener('click', event => {
    const target = event.target.closest('button');
    if (target?.dataset.action) command(target.dataset.action);
    if (target?.dataset.output) command('review', target.dataset.output);
    if (target?.dataset.format && doc) editor.format(target.dataset.format);
  });
  $('#tools').onmousedown = event => event.preventDefault();
  $('#filter').oninput = files;
  // CodeMirror commits Find on keyup or change. Pasting or accepting an
  // input-method candidate can update the field without a keyup.
  function commitFind(event) {
    if (!event.isComposing && event.target.matches('.cm-search .cm-textfield')) {
      event.target.dispatchEvent(new Event('change'));
    }
  }
  $('#editor').addEventListener('input', commitFind);
  $('#editor').addEventListener('compositionend', commitFind);
  $('#attachments').onchange = () => command('review', $('#reviewDialog').dataset.format);
  for (const id of ['query', 'model', 'urlField']) {
    $('#' + id).onkeydown = event => {
      if (event.key === 'Enter' && !event.isComposing) command(id === 'urlField' ? 'importURL' : id === 'model' ? 'ask' : 'query');
    };
  }
  document.addEventListener('dragover', event => {
    if (!event.dataTransfer.types.includes('Files')) return;
    event.preventDefault();
    $('#drop').hidden = false;
  });
  document.addEventListener('dragleave', event => { if (!event.relatedTarget) $('#drop').hidden = true; });
  document.addEventListener('drop', event => {
    if (!event.dataTransfer.files.length) return;
    event.preventDefault();
    event.stopImmediatePropagation();
    $('#drop').hidden = true;
    const files = [...event.dataTransfer.files];
    if (doc && !doc.readonly && !busy && !$('dialog[open]') && files.every(file => file.type.startsWith('image/'))) {
      const token = editor.beginImage({ x: event.clientX, y: event.clientY });
      return run(() => insertImage(token, () => api.dropImages(files)));
    }
    command('drop', files[0]);
  }, true);

  api.onAction(command);
  api.init().then(info => {
    lang = localStorage.getItem('lang') || info.lang;
    dark = localStorage.getItem('theme') ? localStorage.getItem('theme') === 'dark' : matchMedia('(prefers-color-scheme: dark)').matches;
    if (lang !== info.lang) api.language(lang);
    $('#model').value = localStorage.getItem('model') || '';
    localize();
    showRecent(info.recent);
    drafts = info.drafts;
    showDrafts();
    if (info.pending) command('pending').then(() => {
      if (drafts.length) notify(tr('An unsaved draft from last time is waiting on the start page.', '上次有未保存的草稿，可在起始页恢复。'));
    });
    document.body.dataset.ready = 'true';
  }).catch(error => notify(error.message, false, true));
})();
