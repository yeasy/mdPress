'use strict';
const { app, BrowserWindow, dialog, ipcMain, Menu, net, protocol, session, shell } = require('electron');
const fs = require('node:fs/promises');
const path = require('node:path');
const { pathToFileURL } = require('node:url');
const { Library } = require('./library.cjs');

const startURL = 'mdpress://app/index.html';
const assets = new Set([
  'index.html', 'editor.js', 'editing.css', 'shell.js', 'shell.css', 'icons.js',
  'vendor/editor.bundle.js', 'vendor/editor.css', 'vendor/mermaid.min.js',
]);
const engine = path.join(app.isPackaged ? process.resourcesPath : __dirname,
  'engine', process.platform === 'win32' ? 'mdpress.exe' : 'mdpress');
const extensions = ['md', 'markdown', 'txt', 'pdf', 'epub', 'docx', 'rtf', 'html', 'htm', 'xhtml'];
const mac = process.platform === 'darwin';
const preferences = { contextIsolation: true, sandbox: true, nodeIntegration: false, webviewTag: false };
let win, workspace, active = '', exported, ready, closing, busy = false;
let library = new Library(engine);
let lang = 'en', history = [], pendingFile;
const t = (en, zh) => lang === 'zh' ? zh : en;
const recentFile = () => path.join(app.getPath('userData'), 'recent.json');
const action = name => win?.webContents.send('action', name);
const recent = () => history.map(name => ({ name: path.basename(name), parent: path.dirname(name) }));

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

async function open(target) {
  if (!target || !path.isAbsolute(target)) throw new Error(t('Choose a local file or folder.', '请选择本机文件或文件夹。'));
  const candidate = new Library(engine);
  let result;
  try { result = await candidate.open(target); }
  catch (error) { candidate.close(); throw error; }
  library.close();
  library = candidate;
  active = '';
  workspace = result;
  history = [target, ...history.filter(item => item !== target)].slice(0, 8);
  await remember();
  return result;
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
    if (!['https:', 'http:'].includes(parsed.protocol) || parsed.username || parsed.password) throw new Error('Invalid URL');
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

// Render only the isolated HTML created by the bundled engine. This window
// has no preload, JavaScript, network, downloads or access to other files.
async function printPDF(source, target) {
  const temp = await fs.mkdtemp(path.join(app.getPath('temp'), 'mdpress-print-'));
  const file = path.join(temp, 'print.html');
  const url = pathToFileURL(file).href;
  const ses = session.fromPartition('mdpress-print');
  ses.webRequest.onBeforeRequest((details, reply) => {
    reply({ cancel: details.url !== url && !details.url.startsWith('data:') && !details.url.startsWith('blob:') });
  });
  let page;
  try {
    await library.build(source, 'html', file);
    page = new BrowserWindow({ show: false, webPreferences: { ...preferences, session: ses, javascript: false } });
    protect(page);
    await page.loadURL(url);
    const bytes = await page.webContents.printToPDF({ pageSize: 'A4', printBackground: true, preferCSSPageSize: true });
    await fs.writeFile(target, bytes, { flag: 'wx' });
  } finally {
    page?.destroy();
    ses.webRequest.onBeforeRequest(null);
    await fs.rm(temp, { recursive: true, force: true });
  }
}

async function publish(format, book) {
  if (!['html', 'epub', 'pdf', 'site'].includes(format) || !workspace || (book ? workspace.single : !active)) {
    throw new Error(t('Choose a manuscript first.', '请先选择书稿。'));
  }
  const source = book ? '' : active;
  const stem = book ? path.basename(workspace.root) : path.parse(source).name;
  const target = await destination(t('Export', '导出'), path.join(app.getPath('documents'),
    stem + (format === 'site' ? '-site' : '.' + format)), format === 'site' ? null : format);
  if (!target) return null;
  if (format === 'pdf') await printPDF(source, target);
  else await library.build(source, format, target);
  exported = target;
  return target;
}

const methods = {
  init: () => ({ lang, recent: recent(), pending: Boolean(pendingFile), mac }),
  language(value) { lang = value === 'zh' ? 'zh' : 'en'; setMenu(); },
  async pending() { const name = pendingFile; pendingFile = null; return name ? open(name) : null; },
  choose: kind => choose(kind === 'folder'),
  drop: file => open(file),
  recent: index => open(history[index]),
  async forget() { history = []; await remember(); return recent(); },
  home() {
    library.close();
    library = new Library(engine);
    active = ''; workspace = null;
    return recent();
  },
  blank() { active = ''; },
  async refresh() { workspace = await library.refresh(); return workspace; },
  async read(file) {
    const item = workspace.files.find(entry => entry.path === file);
    if (!item) throw new Error(t('File not found.', '找不到文件。'));
    const doc = await (['markdown', 'text'].includes(item.kind) ? library.read(file) : library.extract(file));
    active = file;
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
  publish,
  reveal() {
    if (exported) shell.showItemInFolder(exported);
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
  cancel: () => library.cancel(),
  close() { closing = true; win.close(); },
};

function createWindow() {
  closing = ready = false;
  win = new BrowserWindow({
    width: 1200, height: 810, minWidth: 780, minHeight: 530, show: false,
    backgroundColor: '#f8f8f5', autoHideMenuBar: true,
    webPreferences: { ...preferences, preload: path.join(__dirname, 'preload.cjs') },
  });
  protect(win);
  win.on('close', event => {
    if (!closing && ready && !win.webContents.isCrashed()) {
      event.preventDefault();
      action('close');
    }
  });
  win.on('closed', () => { ready = false; library.close(); win = null; });
  win.once('ready-to-show', () => win.show());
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
      if (Array.isArray(data)) history = data.filter(s => typeof s === 'string' && path.isAbsolute(s)).slice(0, 8);
    } catch { /* First launch. */ }
    pendingFile ||= commandFile(process.argv);
    restrict(session.defaultSession);
    restrict(session.fromPartition('mdpress-print'));
    routes();
    setMenu();
    ipcMain.handle('desktop', async (event, method, ...args) => {
      if (event.sender !== win?.webContents || event.senderFrame !== win.webContents.mainFrame ||
          event.senderFrame.url !== startURL || !Object.hasOwn(methods, method)) return { error: 'Unavailable' };
      const exclusive = !['cancel', 'close', 'init', 'language'].includes(method);
      if (busy && exclusive) return { error: t('A task is still running.', '请等待当前操作结束。') };
      if (exclusive) busy = true;
      if (method === 'init') ready = true;
      try { return { value: await methods[method](...args) }; }
      catch (error) {
        if (error.code === 'CONFLICT') return { error: t(
          'This file changed on disk. Use Save as to keep your edits in a new file.',
          '文件已在其他地方修改。请用「另存为」把当前修改保存到新文件。') };
        const message = error.code === 'EEXIST' ? t('Choose a new name. The existing file was left untouched.', '文件已存在，请换一个名称。原文件已保留。') : error.message;
        return { error: message };
      } finally { if (exclusive) busy = false; }
    });
    createWindow();
  });
}
