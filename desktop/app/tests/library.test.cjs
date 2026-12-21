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
