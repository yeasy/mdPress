'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs/promises');
const path = require('node:path');
const http = require('node:http');
const { once } = require('node:events');
const { Library } = require('../library.cjs');

const engine = process.env.MDPRESS_TEST_ENGINE || path.resolve(__dirname, '../engine',
  process.platform === 'win32' ? 'mdpress.exe' : 'mdpress');
const temp = path.resolve(__dirname, '../../../.agent');
const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=', 'base64');

async function fixture(t) {
  await fs.mkdir(temp, { recursive: true });
  const dir = await fs.mkdtemp(path.join(temp, 'library-test-'));
  const root = path.join(dir, '本地书稿 $1');
  const lib = new Library(engine);
  const old = process.env.MDPRESS_CACHE_DIR;
  process.env.MDPRESS_CACHE_DIR = path.join(dir, 'cache');
  t.after(async () => {
    lib.close();
    if (old === undefined) delete process.env.MDPRESS_CACHE_DIR;
    else process.env.MDPRESS_CACHE_DIR = old;
    await fs.rm(dir, { recursive: true, force: true });
  });
  await fs.mkdir(path.join(root, '内容'), { recursive: true });
  await fs.writeFile(path.join(root, 'README.md'), '# 讲义\n\nOrchidSample\n');
  await fs.writeFile(path.join(root, '内容', '章节.md'), 'Chapter');
  await fs.writeFile(path.join(root, '文 件.png'), png);
  return { root, lib, dir };
}

test('a single document grants no sibling, folder search, or book export access', async t => {
  const { root, lib, dir } = await fixture(t);
  await fs.writeFile(path.join(root, 'other.md'), 'private');
  const book = await lib.open(path.join(root, 'README.md'));
  assert.ok(book.single);
  assert.deepEqual(book.files.map(f => f.path), ['README.md']);
  assert.equal((await lib.refresh()).selected, 'README.md');
  assert.match((await lib.read('README.md')).text, /讲义/);
  await assert.rejects(lib.read('other.md'));
  await assert.rejects(lib.build('other.md', 'html', path.join(dir, 'out.html')));
  await assert.rejects(lib.build('', 'html', path.join(dir, 'out.html')));
  await assert.rejects(lib.index());
  await assert.rejects(lib.search('something'));
  await assert.rejects(lib.create('new.md'));
  assert.deepEqual((await lib.image('README.md', '文%20件.png')).data, png);
  const output = path.join(dir, '手稿.HTML');
  await lib.build('README.md', 'html', output);
  assert.match(await fs.readFile(output, 'utf8'), /OrchidSample/);
  assert.ok((await fs.readdir(dir)).includes('手稿.HTML'));
  await fs.writeFile(path.join(root, 'paper.PDF'), 'Invalid PDF');
  const pdf = await lib.open(path.join(root, 'paper.PDF'));
  assert.equal(pdf.selected, 'paper.PDF');
  assert.equal(pdf.files[0].kind, 'pdf');
  await assert.rejects(lib.read('paper.PDF'));
});

test('browse folders, create notes and safely resolve relative image URLs', async t => {
  const { root, lib } = await fixture(t);
  await fs.writeFile(path.join(root, '.private.md'), 'hidden');
  await fs.writeFile(path.join(root, 'ignored.exe'), 'binary');
  await fs.writeFile(path.join(root, 'unsafe.svg'), '<svg/>');
  await fs.mkdir(path.join(root, '_book'));
  await fs.writeFile(path.join(root, '_book', 'index.html'), 'generated');
  const book = await lib.open(root);
  assert.equal(book.selected, 'README.md');
  assert.equal(book.book, false);
  assert.deepEqual(book.chapters, []);
  assert.deepEqual(book.files.map(f => f.path).sort(), ['README.md', '内容/章节.md']);
  for (const name of ['.private.md', '内容/../../outside.md', '/absolute.md', 'C:\\bad.md', 'foo:stream.md', '../foo.md', 'a//b.md']) {
    await assert.rejects(lib.read(name));
    await assert.rejects(lib.create(name));
  }
  const image = await lib.image('内容/章节.md', '../文%20件.png#fragment');
  assert.equal(image.mime, 'image/png');
  assert.deepEqual(image.data, png);
  for (const url of ['../../out.png', 'https://example.com/p.png', '%2e%2e/x.png', 'file:///tmp/f.png', 'unsafe.svg', 'README.md']) {
    await assert.rejects(lib.image('README.md', url));
  }
  const created = await lib.create('内容/草稿.md');
  assert.equal(created.selected, '内容/草稿.md');
  assert.equal((await lib.read(created.selected)).text, '');
  await assert.rejects(lib.create('内容/章节.md'), { code: 'EEXIST' });
  await assert.rejects(lib.create('not-markdown.txt'));
  assert.equal((await lib.read('内容/章节.md')).text, 'Chapter');
});

test('chapters follow the exported table of contents without rearranging files', async t => {
  const { root, lib, dir } = await fixture(t);
  await fs.writeFile(path.join(root, '内容', '章节.md'), '# First\n\nFirstChapterMarker\n');
  await fs.writeFile(path.join(root, 'Draft.md'), '# Draft\n\nPrivateDraftMarker\n');
  const summary = path.join(root, 'SUMMARY.md');
  await fs.writeFile(summary, '# Contents\n\n## 春天\n\n* [开篇](内容/章节.md)\n    * [附录](README.md)\n');
  const project = await lib.open(root);
  assert.equal(project.selected, '内容/章节.md');
  assert.deepEqual(project.chapters, [
    { name: '开篇', path: '内容/章节.md', depth: 0, section: '春天' },
    { name: '附录', path: 'README.md', depth: 1, section: '' },
  ]);
  assert.ok(project.files.some(item => item.path === 'Draft.md'));
  const result = await lib.build('', 'html', path.join(dir, 'project.html'));
  const output = await fs.readFile(result.output, 'utf8');
  assert.match(output, /FirstChapterMarker[\s\S]*OrchidSample/);
  assert.doesNotMatch(output, /PrivateDraftMarker/);

  await fs.writeFile(summary, '* [附录](README.md)\n* [开篇](内容/章节.md)\n');
  assert.deepEqual((await lib.refresh()).chapters.map(row => row.path), ['README.md', '内容/章节.md']);
  const single = await lib.open(path.join(root, 'README.md'));
  assert.deepEqual(single.chapters, []);
  assert.equal(single.files.length, 1);
});

test('a root translation and a nested language each publish only their own chapters', async t => {
  const { root, lib, dir } = await fixture(t);
  await fs.writeFile(path.join(root, 'LANGS.md'), '* [中文](.)\n* [English](en/)\n');
  await fs.writeFile(path.join(root, 'SUMMARY.md'), '* [开篇](README.md)\n  * [附录](内容/章节.md)\n');
  await fs.mkdir(path.join(root, 'en'));
  await fs.writeFile(path.join(root, 'en', 'README.md'), '# Introduction\n\nFernSample\n');
  await fs.writeFile(path.join(root, 'en', 'SUMMARY.md'), '* [Introduction](README.md)\n');
  const project = await lib.open(root);
  assert.deepEqual(project.language, { name: '中文', dir: '.' });
  assert.deepEqual(project.chapters.map(item => [item.path, item.depth]), [['README.md', 0], ['内容/章节.md', 1]]);
  assert.deepEqual((await lib.languageChapters('en')).map(item => item.path), ['en/README.md']);
  assert.deepEqual(await lib.languageChapters('../outside'), []);
  await assert.rejects(lib.plan('', 'html', false, 'other'), /language/);
  const single = await lib.plan('en/README.md', 'html', false, 'en');
  assert.deepEqual(single.chapters.map(item => item.file), ['en/README.md']);
  for (const [language, marker, other] of [['.', 'OrchidSample', 'FernSample'], ['en', 'FernSample', 'OrchidSample']]) {
    const plan = await lib.plan('', 'html', false, language);
    const dest = path.join(dir, language === '.' ? 'zh.html' : 'en.html');
    await lib.build('', 'html', dest, { language, digest: plan.digest, include: false, draft: false });
    const output = await fs.readFile(dest, 'utf8');
    assert.ok(output.includes(marker));
    assert.ok(!output.includes(other));
  }
});

test('invalid books and unsupported chapter files keep the document list available', async t => {
  const { root, lib } = await fixture(t);
  const config = path.join(root, 'book.yaml');
  await fs.writeFile(config, 'book: [\n');
  const broken = await lib.open(root);
  assert.ok(broken.book);
  assert.deepEqual(broken.chapters, []);
  assert.equal(broken.selected, 'README.md');
  await fs.writeFile(path.join(root, '.private.md'), 'Private');
  await fs.writeFile(config, 'book:\n  title: Folder\nchapters:\n  - README.md\n  - .private.md\n');
  assert.deepEqual((await lib.refresh()).chapters, []);
  await fs.writeFile(config, 'book:\n  title: Folder\nchapters:\n  - 内容/章节.md\n  - README.md\n');
  assert.equal((await lib.refresh()).selected, '内容/章节.md');
});

test('review covers the chosen scope, author and attached files and rejects stale exports', async t => {
  const { root, dir, lib } = await fixture(t);
  await fs.writeFile(path.join(root, 'book.yaml'), 'book:\n  title: Orchid\n  author: Lin\nchapters:\n  - README.md\n  - 内容/章节.md\n');
  await fs.writeFile(path.join(root, 'notes.pdf'), samplePDF());
  await fs.appendFile(path.join(root, 'README.md'), '\n[来源](notes.pdf)\n');
  await lib.open(root);
  const file = await lib.plan('内容/章节.md', 'html', false);
  assert.deepEqual(file.chapters.map(item => item.file), ['内容/章节.md']);
  assert.deepEqual(file.attachments, []);
  const book = await lib.plan('', 'html', false);
  assert.equal(book.author, 'Lin');
  assert.equal(book.chapters.length, 2);
  assert.equal(book.attachments[0].included, false);
  const withFiles = await lib.plan('', 'html', true);
  assert.equal(withFiles.attachments[0].included, true);
  const output = path.join(dir, 'references.html');
  await lib.build('', 'html', output, { digest: book.digest, include: false });
  assert.doesNotMatch(await fs.readFile(output, 'utf8'), /data:application\/pdf/);
  await fs.appendFile(path.join(root, 'README.md'), '\nA newer draft.\n');
  const stale = path.join(dir, 'stale.html');
  await assert.rejects(lib.build('', 'html', stale, { digest: withFiles.digest, include: true }), /changed since review/i);
  await assert.rejects(fs.stat(stale), { code: 'ENOENT' });
  await lib.open(path.join(root, 'README.md'));
  await assert.rejects(lib.plan('', 'html', false));
  await assert.rejects(lib.plan('内容/章节.md', 'html', false));
});

test('only unchanged exports inside the selected project are skipped on refresh', async t => {
  const { root, lib, dir } = await fixture(t);
  await lib.open(root);
  const original = await lib.index();
  const html = path.join(root, '成品.html');
  const site = path.join(root, '读者网站');
  const pdf = path.join(root, '成品.pdf');
  await lib.build('README.md', 'html', html);
  await lib.build('README.md', 'epub', path.join(root, '成品.epub'));
  await lib.build('', 'site', site);
  const chapter = path.join(site, '内容', '章节.html');
  assert.match(await fs.readFile(chapter, 'utf8'), /Chapter/);
  await lib.savePDF(pdf, Buffer.from(samplePDF()));
  const refreshed = await lib.index();
  assert.equal(refreshed.documents, original.documents);
  assert.equal(refreshed.skipped, 0);
  assert.deepEqual((await lib.search('OrchidSample')).map(item => item.artifact), ['README.md']);

  // An independent document replacing a book at the same path is a source.
  await fs.writeFile(html, '<p>IndependentArticle</p>');
  await fs.writeFile(chapter, '<p>IndependentChapter</p>');
  await assert.rejects(lib.build('README.md', 'html', html), { code: 'EEXIST' });
  await assert.rejects(lib.build('README.md', 'site', site), { code: 'EEXIST' });
  await assert.rejects(lib.savePDF(pdf, Buffer.from('other data')), { code: 'EEXIST' });
  assert.equal(await fs.readFile(pdf, 'utf8'), samplePDF());
  assert.equal((await lib.index()).documents, original.documents + 2);
  assert.equal((await lib.search('IndependentArticle'))[0].artifact, '成品.html');
  assert.equal((await lib.search('IndependentChapter'))[0].artifact, '读者网站/内容/章节.html');

  const external = path.join(dir, 'Independent library');
  await fs.mkdir(external);
  await lib.build('README.md', 'html', path.join(external, '成品.html'));
  await lib.open(external);
  assert.equal((await lib.index()).documents, 1);
});

test('symlinks are ignored and cannot escape the selected folder', async t => {
  const { root, dir, lib } = await fixture(t);
  await fs.writeFile(path.join(dir, 'sibling.md'), 'private');
  await fs.symlink(dir, path.join(root, 'alias'), process.platform === 'win32' ? 'junction' : 'dir');
  await lib.open(root);
  await assert.rejects(lib.read('alias/sibling.md'));
  await assert.rejects(lib.create('alias/created.md'));
  await assert.rejects(lib.open(path.join(root, 'alias')));
  if (process.platform !== 'win32') {
    const linked = path.join(root, 'linked.md');
    await fs.symlink(path.join(dir, 'sibling.md'), linked);
    assert.ok(!(await lib.refresh()).files.some(f => f.path === 'linked.md'));
    await assert.rejects(lib.open(linked));
    await assert.rejects(lib.read('linked.md'));
    await assert.rejects(lib.save('linked.md', 'no', 'no'));
    await fs.symlink(path.join(root, '文 件.png'), path.join(root, 'linked.png'));
    await assert.rejects(lib.image('README.md', 'linked.png'));
  }
});

test('atomic saves preserve BOM and CRLF, catch outside edits and serialize competing requests', async t => {
  const { root, lib } = await fixture(t);
  const file = path.join(root, 'notes.txt');
  await fs.writeFile(file, '\uFEFFfirst\r\nsecond');
  await lib.open(root);
  const initial = await lib.read('notes.txt');
  const next = await lib.save('notes.txt', '一\n二', initial.version);
  assert.equal(await fs.readFile(file, 'utf8'), '\uFEFF一\r\n二');
  const results = await Promise.allSettled(['three', 'four'].map(s => lib.save('notes.txt', s, next.version)));
  assert.equal(results.filter(r => r.status === 'fulfilled').length, 1);
  assert.equal(results.find(r => r.status === 'rejected').reason.code, 'CONFLICT');
  const { version } = await lib.read('notes.txt');
  await fs.writeFile(file, 'newer');
  await assert.rejects(lib.save('notes.txt', 'older', version), { code: 'CONFLICT' });
  assert.equal(await fs.readFile(file, 'utf8'), 'newer');
  assert.equal((await fs.readdir(root)).filter(s => s.startsWith('.mdpress-')).length, 0);
});

test('bundled Go engine imports, extracts, indexes and exports without overwriting existing outputs', async t => {
  const { dir, root, lib } = await fixture(t);
  const html = path.join(root, '--article.html');
  await fs.writeFile(html, '<title>Saved page</title><article><p>LocalArticleText in an example article.</p></article>');
  await lib.open(html);
  const extracted = await lib.extract('--article.html');
  assert.equal(extracted.version, null);
  assert.match(extracted.text, /LocalArticleText/);
  const target = path.join(dir, '新稿');
  const book = await lib.import([html], target);
  assert.equal(book.output, target);
  assert.equal(book.chapters, 1);
  await assert.rejects(lib.import([html], target), { code: 'EEXIST' });
  await assert.rejects(lib.import(['--help'], target));
  await lib.open(root);
  assert.equal((await lib.index()).documents, 3);
  assert.ok((await lib.search('OrchidSample')).length > 0);
  assert.ok(Array.isArray(await lib.search('--help')));
  await assert.rejects(lib.ask('test', ''));
  await assert.rejects(lib.ask('OrchidSample', 'test:cloud'), /local Ollama model/i);
  assert.deepEqual(await lib.ask('UnindexedExampleToken', 'test'), []);
  await fs.appendFile(path.join(root, 'README.md'), '\n<script>unsafeMarker()</script>\n');
  for (const format of ['html', 'epub', 'site']) {
    const output = path.join(dir, '测试输出.' + format);
    const result = await lib.build('README.md', format, output);
    assert.equal(result.output, output);
    await assert.rejects(lib.build('README.md', format, output), { code: 'EEXIST' });
    if (format === 'epub') {
      assert.equal((await fs.readFile(output)).subarray(0, 2).toString(), 'PK');
    } else {
      const data = await fs.readFile(format === 'html' ? output : path.join(output, 'index.html'), 'utf8');
      assert.match(data, /OrchidSample/);
      assert.doesNotMatch(data, /<script>unsafeMarker/);
    }
  }
  await lib.open(target);
  const output = path.join(dir, 'book.html');
  await lib.build('', 'html', output);
  assert.match(await fs.readFile(output, 'utf8'), /LocalArticleText/);
  assert.ok(!(await fs.readdir(dir)).some(name => name.startsWith('.mdpress-export-')));
});

test('stopping after rendering discards staged files and directories before the final write', async t => {
  const { root, dir, lib } = await fixture(t);
  await lib.open(root);
  const pdf = path.join(dir, 'canceled.pdf');
  const site = path.join(dir, 'canceled-site');
  const stop = () => { throw new Error('Export canceled.'); };
  await assert.rejects(lib.savePDF(pdf, Buffer.from(samplePDF()), stop), /Export canceled/);
  await assert.rejects(lib.build('', 'site', site, undefined, stop), /Export canceled/);
  for (const output of [pdf, site]) await assert.rejects(fs.stat(output), { code: 'ENOENT' });
  assert.ok(!(await fs.readdir(dir)).some(name => name.startsWith('.mdpress-export-')));
});

test('cancel stops the engine, cleans staging and leaves the active file available', async t => {
  const { root, dir, lib } = await fixture(t);
  await lib.open(root);
  const server = http.createServer();
  t.after(() => { server.closeAllConnections(); server.close(); });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  const received = once(server, 'request', { signal: AbortSignal.timeout(10000) });
  const pending = lib.import(['http://127.0.0.1:' + server.address().port + '/article'], path.join(dir, 'canceled'));
  await Promise.race([received, pending]);
  lib.cancel();
  await assert.rejects(pending);
  await assert.rejects(fs.stat(path.join(dir, 'canceled')), { code: 'ENOENT' });
  assert.match((await lib.read('README.md')).text, /OrchidSample/);
  lib.close();
  await assert.rejects(lib.read('README.md'));
});

// One uncompressed text page, with offsets computed from its ASCII objects.
function samplePDF() {
  const stream = 'BT /F1 12 Tf 72 700 Td (PortableLibrarySample) Tj ET';
  const entries = [
    '<< /Type /Catalog /Pages 2 0 R >>',
    '<< /Type /Pages /Kids [3 0 R] /Count 1 >>',
    '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>',
    '<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>',
    '<< /Length ' + stream.length + ' >>\nstream\n' + stream + '\nendstream',
  ];
  let body = '%PDF-1.4\n';
  let xref = 'xref\n0 6\n0000000000 65535 f \n';
  entries.forEach((entry, i) => {
    xref += String(body.length).padStart(10, '0') + ' 00000 n \n';
    body += (i + 1) + ' 0 obj\n' + entry + '\nendobj\n';
  });
  return body + xref + 'trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n' + body.length + '\n%%EOF\n';
}

test('PDF reading and mixed import preserve text, order, and the original', async t => {
  const { dir, root, lib } = await fixture(t);
  const file = path.join(root, '材料.PDF');
  const article = path.join(root, 'intro.htm');
  await fs.writeFile(file, samplePDF());
  await fs.writeFile(article, '<title>Introduction</title><p>Opening text</p>');
  const opened = await lib.open(file);
  const result = await lib.extract(opened.selected);
  assert.match(result.text, /<!-- page 1 -->[\s\S]*PortableLibrarySample/);
  assert.equal(result.version, null);
  await assert.rejects(lib.save(opened.selected, 'replacement', null));
  const book = await lib.import([article, file], path.join(dir, 'result'));
  assert.equal(book.chapters, 2);
  const summary = await fs.readFile(path.join(book.output, 'SUMMARY.md'), 'utf8');
  assert.match(summary, /Introduction[\s\S]*Page 1/);
  assert.equal(await fs.readFile(file, 'utf8'), samplePDF());
});

test('empty index surfaces the engine error, and unreadable input leaves no output', async t => {
  const { dir, root, lib } = await fixture(t);
  await lib.open(path.join(root, '内容'));
  await fs.unlink(path.join(root, '内容', '章节.md'));
  await assert.rejects(lib.index(), /no readable documents/i);
  const file = path.join(root, 'bad.pdf');
  await fs.writeFile(file, 'invalid');
  await assert.rejects(lib.import([file], path.join(dir, 'result')), /PDF/);
  assert.ok(!(await fs.readdir(dir)).some(n => n === 'result' || n.startsWith('.mdpress-export-')));
});

test('answer notes with navigation filenames do not change the project type', async t => {
  const { root, lib } = await fixture(t);
  const note = '---\ngenerated_by: "mdpress-assistant"\n---\n# Note\n';
  await fs.writeFile(path.join(root, 'SUMMARY.md'), note);
  assert.equal((await lib.open(root)).book, false);
  await fs.writeFile(path.join(root, 'book.yaml'), 'book:\n  title: Notes\nchapters:\n  - README.md\n');
  await fs.writeFile(path.join(root, 'LANGS.md'), note);
  const book = await lib.refresh();
  assert.equal(book.book, true);
  assert.deepEqual(book.chapters.map(row => row.path), ['README.md']);
  await fs.writeFile(path.join(root, 'LANGS.md'), '* [中文](zh/)\n');
  assert.equal((await lib.refresh()).book, false);
});
