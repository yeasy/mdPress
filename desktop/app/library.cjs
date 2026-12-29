'use strict';

// The main process supplies paths chosen in native dialogs. All other document
// names are slash-separated, relative to the current selection.
const fs = require('node:fs/promises');
const { constants } = require('node:fs');
const { execFile } = require('node:child_process');
const { createHash, randomUUID } = require('node:crypto');
const os = require('node:os');
const path = require('node:path');

const types = new Map([
  ['.md', 'markdown'], ['.markdown', 'markdown'], ['.txt', 'text'],
  ['.htm', 'html'], ['.html', 'html'], ['.xhtml', 'html'],
  ['.pdf', 'pdf'], ['.epub', 'epub'], ['.docx', 'docx'], ['.rtf', 'rtf'],
]);
const images = new Map([
  ['.jpg', 'image/jpeg'], ['.jpeg', 'image/jpeg'], ['.png', 'image/png'],
  ['.gif', 'image/gif'], ['.webp', 'image/webp'], ['.avif', 'image/avif'],
]);
const skipped = new Set(['node_modules', 'vendor', '_book', '_output', '__pycache__', '__macosx', 'venv', 'dist', 'build', 'target']);
const editable = new Set(['markdown', 'text']);
const bookSources = new Set(['book.yaml', 'book.json', 'SUMMARY.md', '.gitbook.yaml', '.gitbook.yml', 'mkdocs.yml', 'mkdocs.yaml']);
const maxImage = 16 * 1024 * 1024;
const maxText = 32 * 1024 * 1024;
const kind = file => types.get(path.extname(file).toLowerCase());
const version = data => createHash('sha256').update(data).digest('hex');
// Trust the bytes, not the name, when choosing an image's extension.
function imageType(data) {
  const ascii = (from, to) => data.toString('latin1', from, to);
  if (data.length > maxImage) return '';
  if (ascii(0, 8) === '\x89PNG\r\n\x1a\n') return '.png';
  if (ascii(0, 3) === '\xff\xd8\xff') return '.jpg';
  if (/^GIF8[79]a$/.test(ascii(0, 6))) return '.gif';
  if (ascii(0, 4) === 'RIFF' && ascii(8, 12) === 'WEBP') return '.webp';
  if (ascii(4, 8) === 'ftyp' && /^avi[fs]$/.test(ascii(8, 12))) return '.avif';
  return '';
}
const same = (one, other) => one.dev === other.dev && one.ino === other.ino;
const conflict = () => Object.assign(new Error('This file changed on disk. Reopen it before saving.'), { code: 'CONFLICT' });

function validName(name) {
  // Also reject Windows device names, alternate streams and normalized aliases.
  return name && !/^[.]|[\\/:\x00-\x1f]|[. ]$/.test(name) &&
    !/^(con|prn|aux|nul|com[1-9]|lpt[1-9])(\.|$)/i.test(name);
}

function absolute(file) {
  if (typeof file !== 'string' || !path.isAbsolute(file) || file.includes('\0') ||
      !validName(path.basename(file)) || file.split(path.sep).includes('..')) {
    throw new Error('Choose an absolute, visible file or folder.');
  }
  return path.resolve(file);
}

async function checked(file, directory) {
  const info = await fs.lstat(file, { bigint: true });
  if (directory ? !info.isDirectory() : !info.isFile()) throw new Error('Expected a regular file or folder, without symlinks.');
  return info;
}

async function unused(file) {
  try {
    await fs.lstat(file);
  } catch (e) {
    if (e.code === 'ENOENT') return;
    throw e;
  }
  throw Object.assign(new Error('That destination already exists. Choose a new name.'), { code: 'EEXIST' });
}

// Bound reads even when another application changes or replaces a file.
async function bytes(file, info, limit) {
  if (info.size > BigInt(limit)) throw new Error('The file is too large to open.');
  const handle = await fs.open(file, constants.O_RDONLY | (constants.O_NOFOLLOW || 0));
  try {
    const opened = await handle.stat({ bigint: true });
    if (!same(info, opened) || !opened.isFile() || opened.size !== info.size) throw conflict();
    const data = Buffer.alloc(Number(info.size) + 1);
    let offset = 0;
    while (offset < data.length) {
      const { bytesRead } = await handle.read(data, offset, data.length - offset, offset);
      if (!bytesRead) break;
      offset += bytesRead;
    }
    if (offset !== Number(info.size)) throw conflict();
    return data.subarray(0, offset);
  } finally {
    await handle.close();
  }
}

// A working note named LANGS.md or SUMMARY.md is not a book marker.
async function answerNote(file) {
  try {
    const info = await checked(file, false);
    const text = (await bytes(file, info, 1 << 20)).toString('utf8');
    const header = /^\uFEFF?---\r?\n([\s\S]*?)^(?:---|\.\.\.)\s*$/m.exec(text);
    return header?.index === 0 && /^(?:source:\s*["']?ai-answer|generated_by:\s*["']?mdpress-assistant)["']?\s*$/im.test(header[1]);
  } catch { return false; }
}

async function list(root, single) {
  const files = [];
  let book = false, multilingual = false;
  async function add(relative) {
    const info = await checked(path.join(root, relative), false);
    files.push({ path: relative, name: path.posix.basename(relative), kind: kind(relative), size: Number(info.size) });
  }
  async function scan(folder, prefix) {
    const entries = await fs.readdir(folder, { withFileTypes: true });
    if (!prefix) {
      // The engine resolves LANGS.md. One edition may live beside it.
      const source = entries.some(entry => entry.isFile() && entry.name !== 'SUMMARY.md' && bookSources.has(entry.name)) ||
        (entries.some(entry => entry.isFile() && entry.name === 'SUMMARY.md') && !(await answerNote(path.join(root, 'SUMMARY.md'))));
      if (!entries.some(entry => (bookSources.has(entry.name) || entry.name === 'LANGS.md') && entry.isSymbolicLink())) {
        multilingual = entries.some(entry => entry.isFile() && entry.name === 'LANGS.md') &&
          !await answerNote(path.join(root, 'LANGS.md'));
        book = source && !multilingual;
      }
    }
    for (const entry of entries) {
      if (!validName(entry.name) || entry.isSymbolicLink()) continue;
      const relative = prefix + entry.name;
      try {
        if (entry.isDirectory() && !skipped.has(entry.name.toLowerCase())) {
          const dir = path.join(folder, entry.name);
          await checked(dir, true);
          await scan(dir, relative + '/');
        } else if (entry.isFile() && kind(entry.name)) {
          await add(relative);
        }
      } catch (e) {
        if (!['ENOENT', 'EACCES', 'EPERM'].includes(e.code)) throw e;
      }
    }
  }
  if (single) await add(single);
  else await scan(root, '');
  const order = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });
  files.sort((a, b) => order.compare(a.path, b.path));
  return { files, book, multilingual };
}

// Use the engine's resolved chapter order, including GitBook and MkDocs.
// A configuration can never expand the set of documents the user opened.
function bookChapters(root, files, { chapters, resolved }) {
  const known = new Set(files.map(file => file.path));
  const result = [];
  function append(items, depth) {
    for (const chapter of items) {
      const source = path.resolve(resolved.base_dir, chapter.file);
      const relative = path.relative(root, source).split(path.sep).join('/');
      if (!known.has(relative)) return false;
      result.push({ path: relative, name: chapter.title || path.basename(source), section: chapter.section, depth });
      if (chapter.sections?.length && !append(chapter.sections, depth + 1)) return false;
    }
    return true;
  }
  return append(chapters, 0) ? result : [];
}

class Library {
  #engine;
  #project;
  #running = new Set();
  #closed = false;
  #writes = Promise.resolve();

  constructor(enginePath) {
    if (!path.isAbsolute(enginePath)) throw new Error('Expected an absolute mdpress executable path.');
    this.#engine = enginePath;
  }

  #check(project) {
    if (this.#closed || project !== this.#project) throw new Error('The library has changed or closed.');
  }

  async #current(folderOnly = false) {
    const project = this.#project;
    this.#check(project);
    if (!project || (folderOnly && project.single)) throw new Error('Open a folder first.');
    if (!same(project.info, await checked(project.root, true))) throw new Error('The folder changed. Reopen it.');
    this.#check(project);
    return project;
  }

  async open(target) {
    target = absolute(target);
    const stat = await fs.lstat(target, { bigint: true });
    if (!stat.isDirectory() && (!stat.isFile() || !kind(target))) throw new Error('Choose a supported document or folder.');
    const single = stat.isFile() ? path.basename(target) : '';
    const folder = single ? path.dirname(target) : target;
    const info = await checked(folder, true);
    const root = await fs.realpath(folder);
    const { files, book, multilingual } = await list(root, single);
    let chapters = [], languages = [];
    if (book || multilingual) {
      try {
        const config = await this.#config(root);
        if (multilingual) {
          languages = (config.resolved.languages || []).filter(({ dir }) => dir === '.' ||
            (dir.split('/').every(validName) && files.some(file => file.path.startsWith(dir + '/'))))
            .map(({ dir, name }) => ({ dir, name }));
          // A nested edition takes precedence over the root edition.
          const subfolders = languages.filter(item => item.dir !== '.').sort((a, b) => b.dir.length - a.dir.length);
          const primary = languages.find(item => item.dir === '.');
          for (const file of files) {
            file.language = subfolders.find(item => file.path.startsWith(item.dir + '/')) || primary;
          }
        }
        if (book || languages.some(item => item.dir === '.')) chapters = bookChapters(root, files, config);
      } catch { /* An invalid outline must not prevent opening the source files. */ }
    }
    const selected = single || chapters[0]?.path || files.find(f => /^readme\.md$/i.test(f.path))?.path ||
      files.find(f => f.kind === 'markdown')?.path || '';
    if (this.#closed) throw new Error('The library is closed.');
    const primary = languages.find(item => item.dir === '.');
    this.#project = { root, info, single, files, languages, outlines: new Map([['.', chapters]]) };
    return { root, name: single || path.basename(root), single: !!single, files, selected, chapters,
      book: book || !!primary, multilingual, language: primary };
  }

  #config(folder) {
    return this.#run(['config', 'show', '--quiet', '--no-cache', '--format', 'json', '--', folder], undefined, true, 5000);
  }

  // Resolve another language only on first use. Opening a large project
  // should not require loading every translation up front.
  async languageChapters(dir) {
    const project = await this.#current(true);
    if (!project.languages.some(language => language.dir === dir)) return [];
    if (!project.outlines.has(dir)) {
      try {
        const folder = await this.#resolve(project, dir);
        await checked(folder, true);
        const config = await this.#config(folder);
        this.#check(project);
        project.outlines.set(dir, bookChapters(project.root, project.files, config));
      } catch { return []; }
    }
    return project.outlines.get(dir);
  }

  async refresh() {
    const { root, single } = await this.#current();
    return this.open(path.join(root, single));
  }

  async #resolve(project, relative, image = false) {
    if (typeof relative !== 'string' || (!image && project.single && relative !== project.single)) {
      throw new Error('The file is outside the current selection.');
    }
    const parts = relative.split('/');
    if (!parts.every(validName) || parts.slice(0, -1).some(p => skipped.has(p.toLowerCase()))) {
      throw new Error('Invalid document path.');
    }
    let folder = project.root;
    for (const part of parts.slice(0, -1)) {
      folder = path.join(folder, part);
      await checked(folder, true);
    }
    this.#check(project);
    return path.join(folder, parts.at(-1));
  }

  async read(relative) {
    const project = await this.#current();
    const file = await this.#resolve(project, relative);
    if (!editable.has(kind(file))) throw new Error('Choose a Markdown or text file.');
    const data = await bytes(file, await checked(file, false), maxText);
    this.#check(project);
    if (data.includes(0)) throw new Error('Expected UTF-8 text.');
    return { text: new TextDecoder('utf-8', { fatal: true }).decode(data), version: version(data) };
  }

  async save(relative, text, expected) {
    const project = await this.#current();
    if (!editable.has(kind(relative)) || typeof text !== 'string' || text.includes('\0') || Buffer.byteLength(text) > maxText) {
      throw new Error('Expected a Markdown or text document of at most 32 MiB.');
    }
    // Serialize saves so two editor requests with the same version cannot both win.
    const write = this.#writes.then(async () => {
      this.#check(project);
      await this.#current();
      const file = await this.#resolve(project, relative);
      const info = await checked(file, false);
      const old = await bytes(file, info, maxText);
      if (version(old) !== expected) throw conflict();
      if (old.includes('\r\n') && !text.includes('\r')) text = text.replaceAll('\n', '\r\n');
      if (old.subarray(0, 3).equals(Buffer.from([239, 187, 191]))) text = '\uFEFF' + text;
      const data = Buffer.from(text);
      if (data.length > maxText) throw new Error('This file exceeds the editor size limit.');
      const temp = path.join(path.dirname(file), '.mdpress-' + randomUUID());
      const handle = await fs.open(temp, 'wx', 0o600);
      try {
        try {
          await handle.writeFile(data);
          await handle.chmod(Number(info.mode & 0o777n));
          await handle.sync();
        } finally {
          await handle.close();
        }
        await this.#resolve(project, relative);
        const now = await checked(file, false);
        if (!same(info, now) || version(await bytes(file, now, maxText)) !== expected) throw conflict();
        this.#check(project);
        await fs.rename(temp, file);
        return { version: version(data) };
      } finally {
        await fs.rm(temp, { force: true });
      }
    });
    this.#writes = write.catch(() => {});
    return write;
  }

  static async writeNew(target, text) {
    const file = absolute(target);
    if (kind(file) !== 'markdown' || typeof text !== 'string' || text.includes('\0') || Buffer.byteLength(text) > maxText) {
      throw new Error('Choose a visible Markdown file of at most 32 MiB.');
    }
    await checked(path.dirname(file), true);
    await fs.writeFile(file, text, { flag: 'wx', mode: 0o600 });
  }

  async create(relative) {
    const project = await this.#current(true);
    const file = await this.#resolve(project, relative);
    if (path.extname(file).toLowerCase() !== '.md') throw new Error('New files must end in .md.');
    await fs.writeFile(file, '', { flag: 'wx' });
    this.#check(project);
    return { ...await this.refresh(), selected: relative };
  }

  async image(relative, src) {
    const project = await this.#current();
    const doc = await this.#resolve(project, relative);
    if (kind(doc) !== 'markdown' || typeof src !== 'string') throw new Error('Expected a Markdown image.');
    await checked(doc, false);
    const decoded = decodeURIComponent(src.split(/[?#]/, 1)[0]);
    if (!decoded || /^[\/]|[:\\\x00]/.test(decoded)) throw new Error('Only project images can be opened.');
    const name = path.posix.join(path.posix.dirname(relative), decoded);
    const file = await this.#resolve(project, name, true);
    const mime = images.get(path.extname(file).toLowerCase());
    if (!mime) throw new Error('Unsupported image format.');
    const data = await bytes(file, await checked(file, false), 20 * 1024 * 1024);
    this.#check(project);
    return { data, mime };
  }

  // Return Markdown for dropped files or one pasted image. An image already in
  // the open folder is linked where it is. Others are copied to images/ beside
  // the document, under a name made from their content, so inserting the same
  // picture twice stores it once and nothing is ever replaced.
  async addImages(relative, sources) {
    const project = await this.#current();
    const doc = await this.#resolve(project, relative);
    if (kind(doc) !== 'markdown') throw new Error('Save the Markdown document first, so its images have a folder.');
    await checked(doc, false);
    const invalid = () => new Error('Insert PNG, JPEG, GIF, WebP or AVIF images of at most 16 MB.');
    if (!sources.length || sources.length > 20) throw invalid();
    // Check every image before writing the first one.
    const items = [];
    for (const source of sources) {
      const file = typeof source === 'string' ? absolute(source) : '';
      const data = file ? await bytes(file, await checked(file, false), maxImage).catch(error => {
        throw error.code ? error : invalid();
      }) : source;
      const extension = imageType(data);
      if (!extension) throw invalid();
      items.push({ file, data, extension });
    }
    const folder = path.dirname(doc);
    const markdown = [];
    for (const { file, data, extension } of items) {
      let target = file && await fs.realpath(file);
      const inside = target && path.relative(project.root, target);
      const linkable = inside && images.has(path.extname(target).toLowerCase()) &&
        !path.isAbsolute(inside) && inside.split(path.sep).every(validName);
      if (!linkable) {
        const directory = path.join(folder, 'images');
        await fs.mkdir(directory).catch(error => { if (error.code !== 'EEXIST') throw error; });
        await checked(directory, true);
        this.#check(project);
        target = path.join(directory, 'image-' + version(data).slice(0, 20) + extension);
        try { await fs.writeFile(target, data, { flag: 'wx' }); }
        catch (error) {
          if (error.code !== 'EEXIST' || version(await bytes(target, await checked(target, false), maxImage)) !== version(data)) throw error;
        }
      }
      const link = path.relative(await fs.realpath(folder), await fs.realpath(target)).split(path.sep)
        .map(part => encodeURIComponent(part).replace(/[()'*!]/g, c => '%' + c.charCodeAt(0).toString(16))).join('/');
      const alt = file ? path.parse(file).name.replace(/[^\p{L}\p{N} _-]/gu, '') : '';
      markdown.push('![' + alt + '](' + link + ')');
    }
    return markdown.join('\n\n');
  }

  #run(args, input, json = true, timeout = 30 * 60 * 1000) {
    if (this.#closed) throw new Error('The library is closed.');
    return new Promise((resolve, reject) => {
      const child = execFile(this.#engine, args, {
        windowsHide: true, shell: false, encoding: 'utf8', maxBuffer: 8 * 1024 * 1024,
        timeout, killSignal: 'SIGKILL',
      }, (error, stdout, stderr) => {
        this.#running.delete(child);
        if (error) return reject(new Error(stderr.trim() || 'The mdPress operation failed or was canceled.'));
        try { resolve(json ? JSON.parse(stdout) : stdout); }
        catch { reject(new Error('The mdPress engine returned an invalid response.')); }
      });
      this.#running.add(child);
      child.stdin?.on('error', () => {}); // A failed engine launch can close stdin first.
      child.stdin?.end(input);
    });
  }

  async index() {
    const { root } = await this.#current(true);
    return this.#run(['kb', 'index', '--json', '--', root]);
  }

  async search(query) {
    const { root } = await this.#current(true);
    if (typeof query !== 'string' || !query.trim()) throw new Error('Enter a search phrase.');
    return (await this.#run(['kb', 'search', '--json', '--', root, query])) ?? [];
  }

  async ask(question, model) {
    const { root } = await this.#current(true);
    if (typeof question !== 'string' || !question.trim() || typeof model !== 'string' || !model.trim()) {
      throw new Error('Enter a question and a local model name.');
    }
    return (await this.#run(['kb', 'ask', '--json', '--model=' + model, '--', root, question])) ?? [];
  }

  async extract(relative) {
    const project = await this.#current();
    const source = await this.#resolve(project, relative);
    await checked(source, false);
    const type = kind(source);
    if (!type || editable.has(type)) throw new Error('Unsupported document for extraction.');
    const temp = await fs.mkdtemp(path.join(os.tmpdir(), 'mdpress-read-'));
    try {
      const output = path.join(temp, 'document.md');
      const item = { id: 'document', source, output, kind: type };
      const { results } = await this.#run(['desktop-extract'], JSON.stringify({ items: [item] }));
      if (!results[0]?.ok) throw new Error(results[0]?.error || 'Unable to read the document.');
      const data = await bytes(output, await checked(output, false), maxText);
      this.#check(project);
      return { text: data.toString('utf8'), version: null, fingerprint: version(data) };
    } finally {
      await fs.rm(temp, { recursive: true, force: true });
    }
  }

  // Only publish a completed result. Never hand the engine an existing target.
  async #publish(output, directory, action, beforeCommit) {
    output = absolute(output);
    const parent = path.dirname(output);
    const info = await checked(parent, true);
    await unused(output);
    const staging = await fs.mkdtemp(path.join(parent, '.mdpress-export-'));
    try {
      // The engine normalizes file extensions even on case-sensitive volumes.
      const staged = path.join(staging, directory ? path.basename(output) : 'export' + path.extname(output).toLowerCase());
      const result = await action(staged);
      if (this.#closed || !same(info, await checked(parent, true))) throw new Error('Export canceled.');
      await checked(staged, directory);
      await unused(output);
      // Last chance to stop. Once started, the OS copy or rename must finish.
      beforeCommit?.();
      if (directory) await fs.rename(staged, output);
      else await fs.copyFile(staged, output, constants.COPYFILE_EXCL);
      return { ...result, output };
    } finally {
      await fs.rm(staging, { recursive: true, force: true });
    }
  }

  async import(sources, output) {
    if (!Array.isArray(sources) || !sources.length) throw new Error('Select documents to import.');
    const selected = [];
    for (const source of sources) {
      if (typeof source === 'string' && /^https?:\/\//i.test(source)) {
        const url = new URL(source);
        if (!url.hostname || url.username || url.password) throw new Error('Enter a public web address.');
        selected.push(url.href);
      } else {
        const file = absolute(source);
        if (!['html', 'epub', 'pdf'].includes(kind(file))) throw new Error('Import HTML, EPUB or PDF files.');
        await checked(file, false);
        selected.push(file);
      }
    }
    return this.#publish(output, true, staged =>
      this.#run(['import', '--json', '--desktop-safe', '--output', staged, '--', ...selected]));
  }

  async #buildArgs(project, source, format, language) {
    if (!['html', 'epub', 'site'].includes(format)) throw new Error('Unsupported export format.');
    const args = ['build', '--no-plugins', '--desktop-safe', '--quiet', '--format', format];
    if (source !== '') {
      const file = await this.#resolve(project, source);
      if (kind(file) !== 'markdown') throw new Error('Select a Markdown file to export.');
      await checked(file, false);
      args.push('--file=' + source);
    } else if (project.languages.length) {
      if (!project.languages.some(item => item.dir === language)) throw new Error('Open a single language folder to export this book.');
      args.push('--language=' + language);
    }
    return args;
  }

  async plan(source, format, include, language) {
    const project = await this.#current(source === '');
    const args = await this.#buildArgs(project, source, format, language);
    const report = await this.#run([...args, '--plan', '--json', '--attachments=' + (include ? 'include' : 'references'),
      '--', project.root]);
    this.#check(project);
    if (report.languages) throw new Error('Open a single language folder to export this book.');
    // An outline may name only missing files. Show their paths for repair
    // without treating an arbitrary empty manifest as a book.
    const missing = report.issues?.some(issue => issue.kind === 'missing-chapter' &&
      issue.severity === 'error' && issue.target);
    if (!Array.isArray(report.chapters) || (!report.chapters.length && !missing) || !/^[a-f0-9]{64}$/.test(report.digest) ||
        (source && (report.chapters.length !== 1 || report.chapters[0].file !== source))) {
      throw new Error('Could not confirm the selected chapters. Check the book configuration.');
    }
    return report;
  }

  // The engine saw only a temporary path. Register the installed copy after
  // the exclusive write succeeds, using the same version checks as kb index.
  // Import creates editable sources, so only exported books pass through here.
  async #export(project, format, output, write, beforeCommit) {
    const result = await this.#publish(output, format === 'site', async staged => {
      this.#check(project);
      await write(staged);
      return { format };
    }, beforeCommit);
    try {
      const relative = path.relative(project.root, await fs.realpath(result.output));
      if (relative && !path.isAbsolute(relative) && relative.split(path.sep)[0] !== '..') {
        const record = { root: project.root, output: result.output, format };
        await this.#run(['desktop-record-export'], JSON.stringify(record), false);
      }
    } catch { /* An unavailable cache cannot undo a successful export. */ }
    return result;
  }

  async savePDF(output, data, beforeCommit) {
    const project = await this.#current();
    if (path.extname(output).toLowerCase() !== '.pdf') throw new Error('Choose a file ending in .pdf.');
    return this.#export(project, 'pdf', output, staged => fs.writeFile(staged, data, { flag: 'wx' }), beforeCommit);
  }

  async build(source, format, output, approval, beforeCommit) {
    const project = await this.#current(source === '');
    if (format !== 'site' && path.extname(output).toLowerCase() !== '.' + format) {
      throw new Error('Choose a file ending in .' + format);
    }
    const args = await this.#buildArgs(project, source, format, approval?.language);
    if (approval) {
      args.push('--attachments=' + (approval.include ? 'include' : 'references'), '--expect-digest=' + approval.digest);
      if (!approval.draft) args.push('--strict');
    }
    return this.#export(project, format, output, staged =>
      this.#run([...args, '--output', staged, '--', project.root], undefined, false), beforeCommit);
  }

  cancel() {
    for (const child of this.#running) child.kill('SIGKILL');
  }

  close() {
    this.#closed = true;
    this.cancel();
  }
}

module.exports = { Library };
