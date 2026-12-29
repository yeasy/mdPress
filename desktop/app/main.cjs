'use strict';
const { app, BrowserWindow, dialog, ipcMain, Menu, nativeTheme, net, protocol, screen, session, shell } = require('electron');
const { writeFileSync } = require('node:fs');
const fs = require('node:fs/promises');
const path = require('node:path');
const { pathToFileURL } = require('node:url');
const { Drafts } = require('./drafts.cjs');
const { explain, explainIssue } = require('./errors.cjs');
const { Library } = require('./library.cjs');
const { bookmark, readHistory, rememberProject } = require('./recents.cjs');

const startURL = 'mdpress://app/index.html';
const assets = new Set([
  'index.html', 'editor.js', 'editing.css', 'shell.js', 'shell.css', 'icons.js', 'words.js',
  'vendor/editor.bundle.js', 'vendor/look.css', 'vendor/alerts.css', 'vendor/editor.css', 'vendor/mermaid.min.js',
]);
const engine = path.join(app.isPackaged ? process.resourcesPath : __dirname,
  'engine', process.platform === 'win32' ? 'mdpress.exe' : 'mdpress');
const extensions = ['md', 'markdown', 'txt', 'pdf', 'epub', 'docx', 'rtf', 'html', 'htm', 'xhtml'];
const mac = process.platform === 'darwin';
const preferences = { contextIsolation: true, sandbox: true, nodeIntegration: false, webviewTag: false };
let win, workspace, active = '', exported, approval, publication, ready, closing, busy = false;
let library = new Library(engine);
let lang = 'en', history = [], pendingFile, drafts;
let view = {}; // Window bounds and appearance from the last session.
const t = (en, zh) => lang === 'zh' ? zh : en;
const recentFile = () => path.join(app.getPath('userData'), 'recent.json');
const action = name => win?.webContents.send('action', name);
const viewFile = () => path.join(app.getPath('userData'), 'window.json');
const recent = () => history.map(({ target, file }) => ({
  name: path.basename(target), parent: path.dirname(target), file,
  folder: !extensions.includes(path.extname(target).slice(1).toLowerCase()),
}));

protocol.registerSchemesAsPrivileged(['mdpress', 'mdpress-image'].map(scheme => ({
  scheme, privileges: { standard: true, secure: true, supportFetchAPI: true },
})));

function routes() {
  protocol.handle('mdpress', request => {
    const url = new URL(request.url);
    const file = url.pathname.slice(1);
    if (url.host !== 'app' || !assets.has(file)) return new Response(null, { status: 404 });
    return net.fetch(pathToFileURL(path.join(__dirname, file)).href);
  });
  protocol.handle('mdpress-image', async request => {
    const url = new URL(request.url);
    if (active && url.host === 'project' && url.pathname === '/image') {
      try {
        const { data, mime } = await library.image(active, url.searchParams.get('path'));
        return new Response(data, { headers: {
          'Content-Type': mime, 'Cache-Control': 'no-store', 'X-Content-Type-Options': 'nosniff',
        } });
      } catch { /* Render the image's alt text instead. */ }
    }
    return new Response(null, { status: 404 });
  });
}

function restrict(ses) {
  ses.setPermissionRequestHandler((_wc, _type, callback) => callback(false));
  ses.setPermissionCheckHandler(() => false);
  ses.on('will-download', event => event.preventDefault());
}

function protect(window) {
  window.webContents.setWindowOpenHandler(() => ({ action: 'deny' }));
  window.webContents.on('will-navigate', event => event.preventDefault());
  window.webContents.on('will-attach-webview', event => event.preventDefault());
}

function setMenu() {
  const command = (label, accelerator, name) => ({ label, accelerator, click: () => action(name) });
  const file = [
    command(t('New note', '新建笔记'), 'CmdOrCtrl+N', 'new'),
    command(t('Open file…', '打开文件…'), 'CmdOrCtrl+O', 'file'),
    command(t('Open folder…', '打开文件夹…'), 'CmdOrCtrl+Shift+O', 'folder'),
    command(t('Import…', '导入…'), 'CmdOrCtrl+Shift+I', 'import'),
    { type: 'separator' }, command(t('Save', '保存'), 'CmdOrCtrl+S', 'save'),
    command(t('Save as…', '另存为…'), 'CmdOrCtrl+Shift+S', 'saveAs'),
    command(t('Export…', '导出…'), 'CmdOrCtrl+Shift+E', 'export'),
    { type: 'separator' }, { role: mac ? 'close' : 'quit' },
  ];
  Menu.setApplicationMenu(Menu.buildFromTemplate([
    ...(mac ? [{ role: 'appMenu' }] : []), { label: t('File', '文件'), submenu: file },
    { label: t('Edit', '编辑'), submenu: [
      command(t('Undo', '撤销'), 'CmdOrCtrl+Z', 'undo'),
      command(t('Redo', '重做'), mac ? 'Cmd+Shift+Z' : 'Ctrl+Y', 'redo'),
      { type: 'separator' }, { role: 'cut' }, { role: 'copy' }, { role: 'paste' }, { role: 'selectAll' },
      { type: 'separator' }, command(t('Find', '查找'), 'CmdOrCtrl+F', 'find'),
      command(t('Search folder', '搜索资料'), 'CmdOrCtrl+Shift+F', 'search'),
    ] },
    { label: t('View', '显示'), submenu: [
      command(t('Toggle sidebar', '切换侧栏'), 'CmdOrCtrl+\\', 'sidebar'),
      command(t('Toggle source', '切换源码'), 'CmdOrCtrl+/', 'mode'),
      { type: 'separator' }, { role: 'resetZoom' }, { role: 'zoomIn' }, { role: 'zoomOut' }, { role: 'togglefullscreen' },
    ] },
    ...(mac ? [{ role: 'windowMenu' }] : []),
  ]));
}

async function remember() {
  try { await fs.writeFile(recentFile(), JSON.stringify(history), { mode: 0o600 }); }
  catch { /* A read-only profile must not prevent editing. */ }
}

async function openRecent(index) {
  const target = history[index]?.target;
  try { return await open(target); }
  catch (error) {
    // Forget an entry that was moved or deleted. Keep one whose whole parent
    // is missing: its disk may only be disconnected.
    if (error.code === 'ENOENT' && await fs.stat(path.dirname(target)).catch(() => null)) {
      history = history.filter(item => item.target !== target);
      await remember();
    }
    throw error;
  }
}

// Reopen the document a draft belongs to. If it is gone, the text still comes
// back as a new note.
async function recover(id) {
  const { target, path: file, text, version } = await drafts.take(id);
  if (target) {
    try {
      const project = await open(target);
      if (project.files.some(entry => entry.path === file)) {
        await selectLanguage(file);
        active = file;
        return { project, path: file, text, version };
      }
    } catch { /* The original is unavailable. */ }
    methods.home();
  }
  return { text, missing: Boolean(target) };
}

async function open(target) {
  if (!target || !path.isAbsolute(target)) throw new Error(t('Choose a local file or folder.', '请选择本机文件或文件夹。'));
  const candidate = new Library(engine);
  let result;
  try { result = await candidate.open(target); }
  catch (error) { candidate.close(); throw error; }
  library.close();
  library = candidate;
  active = '';
  approval = null;
  workspace = result;
  history = rememberProject(history, target, result);
  await selectLanguage(result.selected);
  await remember();
  return result;
}

async function selectLanguage(file) {
  if (!workspace.multilingual) return;
  const language = workspace.files.find(item => item.path === file)?.language;
  if (language?.dir === workspace.language?.dir) return;
  workspace.chapters = await library.languageChapters(language?.dir);
  workspace.language = language;
  workspace.book = !!language;
  return { language, chapters: workspace.chapters, book: workspace.book };
}

async function choose(folder) {
  const { filePaths } = await dialog.showOpenDialog(win, {
    properties: [folder ? 'openDirectory' : 'openFile'],
    ...(folder ? {} : { filters: [{ name: t('Documents', '文档'), extensions }] }),
  });
  return filePaths.length ? open(filePaths[0]) : null;
}

// The native picker grants access to one new destination. Never silently
// replace files, even if another process creates the path after selection.
async function destination(title, suggestion, extension) {
  const { filePath } = await dialog.showSaveDialog(win, {
    title, defaultPath: suggestion, buttonLabel: t('Save', '保存'),
    ...(extension ? { filters: [{ name: extension.toUpperCase(), extensions: [extension] }] } : {}),
  });
  if (!filePath) return null;
  return extension && !filePath.toLowerCase().endsWith('.' + extension) ? filePath + '.' + extension : filePath;
}

async function importBook(url) {
  let sources, name;
  if (url) {
    const parsed = new URL(url);
    if (!['https:', 'http:'].includes(parsed.protocol) || parsed.username || parsed.password) throw new Error('Enter a public web address.');
    sources = [parsed.href];
    name = parsed.hostname;
  } else {
    const picked = await dialog.showOpenDialog(win, {
      properties: ['openFile', 'multiSelections'],
      filters: [{ name: 'PDF, EPUB, HTML', extensions: ['pdf', 'epub', 'html', 'htm', 'xhtml'] }],
    });
    if (!picked.filePaths.length) return null;
    sources = picked.filePaths;
    name = path.parse(sources[0]).name;
  }
  const target = await destination(t('Create a new manuscript folder', '新建书稿文件夹'),
    path.join(app.getPath('documents'), name + t(' - Draft', ' - 书稿')));
  if (!target) return null;
  const result = await library.import(sources, target);
  return { project: await open(target), warnings: result.warnings || [] };
}

// Chromium's print job can outlive the engine. Keep the stop request until
// the final file is committed, including while a PDF is being laid out.
function checkExport() {
  if (publication.stopped) throw new Error('Export canceled.');
}

function finishExport() {
  checkExport();
  publication.finishing = true;
  action('finishing');
}

// Render only the isolated HTML created by the bundled engine. This window
// has no preload, JavaScript, network, downloads or access to other files.
async function printPDF(source, target, review) {
  const temp = await fs.mkdtemp(path.join(app.getPath('temp'), 'mdpress-print-'));
  const file = path.join(temp, 'print.html');
  const url = pathToFileURL(file).href;
  const ses = session.fromPartition('mdpress-print');
  ses.webRequest.onBeforeRequest((details, reply) => {
    reply({ cancel: details.url !== url && !details.url.startsWith('data:') && !details.url.startsWith('blob:') });
  });
  let page;
  try {
    await library.build(source, 'html', file, review);
    checkExport();
    page = new BrowserWindow({ show: false, webPreferences: { ...preferences, session: ses, javascript: false } });
    protect(page);
    await page.loadURL(url);
    checkExport();
    const bytes = await page.webContents.printToPDF({ pageSize: 'A4', printBackground: true, preferCSSPageSize: true });
    checkExport();
    await library.savePDF(target, bytes, finishExport);
  } finally {
    page?.destroy();
    ses.webRequest.onBeforeRequest(null);
    await fs.rm(temp, { recursive: true, force: true });
  }
}

async function plan(format, book, attachments) {
  approval = null;
  if (!['html', 'epub', 'pdf', 'site'].includes(format) || !workspace || (book ? workspace.single : !active)) {
    throw new Error(t('Choose a manuscript first.', '请先选择书稿。'));
  }
  const source = book ? '' : active;
  // PDF is printed from self-contained HTML with links as text. Review the
  // same input the bundled Chromium will receive, without a system browser.
  const include = format !== 'pdf' && attachments === 'include';
  const language = workspace.language?.dir;
  const report = await library.plan(source, format === 'pdf' ? 'html' : format, include, language);
  report.language = workspace.language;
  // A draft skips strict checks only. Do not authorize even a draft if the
  // required inputs are missing or a navigation link needs an excluded page.
  const errors = report.issues.filter(item => item.severity === 'error');
  const blockingKinds = ['missing-chapter', 'attachment', 'unpackaged-site-attachment', 'site-source-conflict'];
  report.blocked = !report.chapters.length || errors.some(issue => blockingKinds.includes(issue.kind));
  if (!report.blocked) approval = { workspace, source, language, format, include, draft: errors.length > 0, digest: report.digest };
  for (const issue of report.issues) issue.message = explainIssue(issue, lang);
  return report;
}

async function publish(draft) {
  const review = approval;
  approval = null;
  if (!review || review.draft !== draft || workspace !== review.workspace || review.language !== workspace.language?.dir ||
      (review.source && review.source !== active)) {
    throw new Error(t('Review the export again.', '请重新检查导出范围。'));
  }
  const { source, format } = review;
  const book = source === '';
  const stem = book ? path.basename(workspace.root) : path.parse(source).name;
  publication = { stopped: false, finishing: false };
  try {
    const target = await destination(draft ? t('Export draft', '导出草稿') : t('Export', '导出'), path.join(app.getPath('documents'),
      stem + (draft ? t('-draft', '-草稿') : '') + (format === 'site' ? '-site' : '.' + format)), format === 'site' ? null : format);
    checkExport();
    if (!target) return null;
    if (format === 'pdf') await printPDF(source, target, review);
    else await library.build(source, format, target, review, finishExport);
    exported = { target, format };
    return target;
  } finally {
    publication = null;
  }
}

const methods = {
  init: async () => ({ lang, recent: recent(), drafts: await drafts.list(), pending: Boolean(pendingFile), mac }),
  recents: () => recent(),
  // Not exclusive: the draft is written while other work is under way.
  draft(draft) {
    if (!draft) return drafts.clear();
    const file = draft.path && workspace?.files.some(entry => entry.path === draft.path) ? draft.path : '';
    return drafts.save({
      target: file && (workspace.single ? path.join(workspace.root, file) : workspace.root),
      path: file, text: String(draft.text), version: draft.version,
    });
  },
  recover,
  async forgetDraft(id) {
    const { response } = await dialog.showMessageBox(win, {
      message: t('Delete this unsaved draft?', '删除这份未保存的草稿？'), detail: t('It cannot be restored.', '删除后无法恢复。'),
      buttons: [t('Cancel', '取消'), t('Delete', '删除')], defaultId: 0, cancelId: 0, type: 'question',
    });
    if (response === 1) await drafts.remove(id);
    return drafts.list();
  },
  appearance(dark) { view.dark = Boolean(dark); },
  dropImages: files => library.addImages(active, files),
  pasteImage: data => library.addImages(active, [Buffer.from(String(data), 'base64')]),
  language(value) { lang = value === 'zh' ? 'zh' : 'en'; setMenu(); },
  async pending() { const name = pendingFile; pendingFile = null; return name ? open(name) : null; },
  choose: kind => choose(kind === 'folder'),
  drop: file => open(file),
  recent: openRecent,
  async forget() { history = []; await remember(); return recent(); },
  async position(file, revision, location) {
    if (!history.length || !active || file !== active) return;
    history[0].file = active;
    history[0].position = bookmark(revision, location);
    await remember();
  },
  home() {
    library.close();
    library = new Library(engine);
    active = ''; workspace = approval = null;
    return recent();
  },
  blank() { active = ''; },
  async refresh() {
    workspace = await library.refresh();
    await selectLanguage(active);
    return workspace;
  },
  async read(file) {
    const item = workspace.files.find(entry => entry.path === file);
    if (!item) throw new Error(t('File not found.', '找不到文件。'));
    const doc = await (['markdown', 'text'].includes(item.kind) ? library.read(file) : library.extract(file));
    doc.edition = await selectLanguage(file);
    active = file;
    const last = history[0];
    if (last?.file === file && last.position?.revision === (doc.version || doc.fingerprint)) {
      doc.position = last.position;
    }
    return doc;
  },
  save: (file, text, version) => {
    if (file !== active) throw new Error(t('The active file changed.', '当前文件已更改。'));
    return library.save(file, text, version);
  },
  async saveAs(text, name) {
    const base = path.basename(name || t('Untitled', '未命名')).replace(/[<>:"/\\|?*\x00-\x1f]/g, '_').slice(0, 80);
    const root = workspace?.root || app.getPath('documents');
    const target = await destination(t('Save as a new Markdown file', '保存为新的 Markdown 文件'), path.join(root, base + '.md'), 'md');
    if (!target) return null;
    await Library.writeNew(target, text);
    if (workspace && !workspace.single) {
      const rel = path.relative(root, target).split(path.sep).join('/');
      if (!rel.startsWith('..') && !path.isAbsolute(rel)) {
        const next = await library.refresh();
        if (next.files.some(entry => entry.path === rel)) {
          workspace = next;
          return { ...next, selected: rel };
        }
      }
    }
    return open(target);
  },
  index: () => library.index(),
  search: query => library.search(query),
  ask: (question, model) => library.ask(question, model),
  import: importBook,
  plan,
  publish,
  reveal() {
    if (exported) shell.showItemInFolder(exported.target);
  },
  async openExport() {
    if (!exported) return;
    const file = exported.format === 'site' ? path.join(exported.target, 'index.html') : exported.target;
    if (!(await fs.lstat(file)).isFile() || await shell.openPath(file)) shell.showItemInFolder(exported.target);
  },
  async link(href) {
    const url = new URL(href);
    if (!['https:', 'http:'].includes(url.protocol)) return;
    const { response } = await dialog.showMessageBox(win, {
      message: t('Open this link in your browser?', '在浏览器中打开链接？'), detail: url.href,
      buttons: [t('Cancel', '取消'), t('Open', '打开')], defaultId: 0, cancelId: 0,
    });
    if (response === 1) await shell.openExternal(url.href);
  },
  async unsaved() {
    const { response } = await dialog.showMessageBox(win, {
      message: t('Save changes before leaving?', '离开前保存修改吗？'),
      buttons: [t('Save', '保存'), t('Cancel', '取消'), t('Discard changes', '放弃修改')],
      defaultId: 0, cancelId: 1, type: 'question',
    });
    return ['save', 'cancel', 'discard'][response];
  },
  cancel() {
    if (publication?.finishing) return;
    if (publication) publication.stopped = true;
    library.cancel();
  },
  // The writer has saved or discarded the document by now.
  async close() { await drafts.clear().catch(() => {}); closing = true; win.close(); },
};

// Reuse the last window position only if its title bar is still on a screen.
function bounds() {
  const { x, y, width, height } = view.bounds || {};
  if (![x, y, width, height].every(Number.isInteger)) return { width: 1200, height: 810 };
  const visible = screen.getAllDisplays().some(({ workArea: area }) =>
    x + width > area.x + 100 && x < area.x + area.width - 100 && y >= area.y - 10 && y < area.y + area.height - 60);
  return visible ? { x, y, width, height } : { width, height };
}

function rememberView() {
  view.bounds = win.getNormalBounds();
  view.maximized = win.isMaximized();
  // The app may be quitting, so do not wait for an asynchronous write.
  try { writeFileSync(viewFile(), JSON.stringify(view), { mode: 0o600 }); }
  catch { /* A read-only profile must not prevent closing. */ }
}

function createWindow() {
  closing = ready = false;
  win = new BrowserWindow({
    ...bounds(), minWidth: 780, minHeight: 530, show: false,
    backgroundColor: view.dark ?? nativeTheme.shouldUseDarkColors ? '#1c1d21' : '#ffffff', autoHideMenuBar: true,
    webPreferences: { ...preferences, preload: path.join(__dirname, 'preload.cjs') },
  });
  protect(win);
  win.on('close', event => {
    if (!closing && ready && !win.webContents.isCrashed()) {
      event.preventDefault();
      action('close');
    } else rememberView();
  });
  win.on('closed', () => { ready = false; library.close(); win = null; });
  win.once('ready-to-show', () => {
    if (view.maximized) win.maximize();
    win.show();
  });
  win.loadURL(startURL);
}

function requestOpen(target) {
  if (target) pendingFile = target;
  if (!win && app.isReady()) createWindow();
  if (win) {
    if (win.isMinimized()) win.restore();
    win.focus();
    if (ready && target) action('pending');
  }
}
function commandFile(argv) {
  const args = argv.slice(app.isPackaged ? 1 : 2);
  const last = args.at(-1);
  if (last && path.isAbsolute(last) && path.resolve(last) !== app.getAppPath()) return last;
}

app.on('open-file', (event, file) => { event.preventDefault(); requestOpen(file); });
if (!app.requestSingleInstanceLock()) app.quit();
else {
  app.on('second-instance', (_, argv) => requestOpen(commandFile(argv)));
  app.on('window-all-closed', () => app.quit());
  app.whenReady().then(async () => {
    lang = app.getLocale().startsWith('zh') ? 'zh' : 'en';
    try {
      const data = JSON.parse(await fs.readFile(recentFile(), 'utf8'));
      history = readHistory(data);
    } catch { /* First launch. */ }
    try {
      const data = JSON.parse(await fs.readFile(viewFile(), 'utf8'));
      if (data && typeof data === 'object') view = data;
    } catch { /* First launch. */ }
    drafts = new Drafts(path.join(app.getPath('userData'), 'drafts'));
    pendingFile ||= commandFile(process.argv);
    restrict(session.defaultSession);
    restrict(session.fromPartition('mdpress-print'));
    routes();
    setMenu();
    ipcMain.handle('desktop', async (event, method, ...args) => {
      if (event.sender !== win?.webContents || event.senderFrame !== win.webContents.mainFrame ||
          event.senderFrame.url !== startURL || !Object.hasOwn(methods, method)) return { error: 'Unavailable' };
      const exclusive = !['cancel', 'close', 'init', 'language', 'appearance', 'draft'].includes(method);
      if (busy && exclusive) return { error: t('A task is still running.', '请等待当前操作结束。') };
      if (exclusive) busy = true;
      if (method === 'init') ready = true;
      try { return { value: await methods[method](...args) }; }
      catch (error) { return { error: explain(error, lang) }; }
      finally { if (exclusive) busy = false; }
    });
    createWindow();
  });
}
