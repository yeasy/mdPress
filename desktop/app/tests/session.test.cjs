'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs/promises');
const os = require('node:os');
const path = require('node:path');
const { Drafts } = require('../drafts.cjs');
const { explain } = require('../errors.cjs');
const { Library } = require('../library.cjs');
const { countWords } = require('../words.js');

const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=', 'base64');

async function folder(t) {
  const dir = await fs.realpath(await fs.mkdtemp(path.join(os.tmpdir(), 'mdpress-session-')));
  t.after(() => fs.rm(dir, { recursive: true, force: true }));
  return dir;
}

test('a draft outlives its session and keeps the newest text', async t => {
  const dir = path.join(await folder(t), 'drafts');
  const first = new Drafts(dir);
  assert.deepEqual(await first.list(), []);
  await Promise.all([first.save({ path: '', text: 'old' }), first.save({ path: '', text: '\n## 花园\n\nnew' })]);
  assert.deepEqual(await first.list(), [], 'the running session does not offer its own draft');

  const second = new Drafts(dir);
  const [draft, ...rest] = await second.list();
  assert.equal(rest.length, 0);
  assert.equal(draft.name, '花园');
  assert.equal((await second.take(draft.id)).text, '\n## 花园\n\nnew');
  // Restored but unsaved text must survive another crash.
  const third = new Drafts(dir);
  assert.equal((await third.list()).length, 1);
  await second.clear();
  assert.deepEqual(await third.list(), []);
});

test('drafts are named after their file, removed one at a time, and never by path', async t => {
  const dir = await folder(t);
  await new Drafts(dir).save({ target: dir, path: 'part/one.md', text: 'x', version: 'v' });
  await new Drafts(dir).save({ path: '', text: '   ' });
  await fs.writeFile(path.join(dir, '00000000-0000-0000-0000-000000000000.json'), 'damaged');
  const session = new Drafts(dir);
  const drafts = await session.list();
  assert.deepEqual(drafts.map(d => d.name).sort(), ['', 'one.md']);
  await session.remove(drafts.find(d => d.name).id);
  assert.deepEqual((await session.list()).map(d => d.name), ['']);
  await assert.rejects(session.remove('../recent.json'));
  await assert.rejects(session.take('../recent.json'));
});

test('errors are explained in the language of the window', async t => {
  const missing = await fs.lstat(path.join(await folder(t), 'gone')).catch(e => e);
  assert.doesNotMatch(explain(missing, 'en'), /ENOENT|lstat/);
  assert.match(explain(missing, 'zh'), /找不到/);
  assert.equal(explain(new Error('Error: Broken PDF'), 'zh'), 'Broken PDF');
  assert.match(explain(new Error('Error: could not find the server example.invalid. Check the address'), 'zh'), /example\.invalid/);
  // Every message the library can show has a translation.
  const source = await fs.readFile(path.join(__dirname, '../library.cjs'), 'utf8');
  const internal = /changed on disk|engine|executable|library|current selection|document path|project images|image format|for extraction|export format|New files|Markdown image|Import documents|search phrase|question and|destination already|Select documents|Choose a Markdown or text/;
  for (const [, message] of source.matchAll(/new Error\('([^']+\.)'\)/g)) {
    if (!internal.test(message)) assert.notEqual(explain(new Error(message), 'zh'), message, message);
  }
});

test('words are counted as writers expect', () => {
  assert.equal(countWords(''), 0);
  assert.equal(countWords('# Don’t stop — it’s 2026'), 4);
  assert.equal(countWords('春天 plants 花园。'), 5);
  assert.equal(countWords('Go语言'), 3);
  assert.equal(countWords('안녕하세요 세계'), 2);
  assert.equal(countWords('**bold** `x`'), 2);
  assert.equal(countWords('![](images/image-04b8.png)[a guide](https://example.com/one)花'), 3);
});

test('inserted images are linked in place or copied once beside the document', async t => {
  const dir = await folder(t);
  const root = path.join(dir, 'Book');
  await fs.mkdir(path.join(root, 'ch'), { recursive: true });
  await fs.writeFile(path.join(root, 'ch', 'one.md'), 'x');
  await fs.writeFile(path.join(root, 'notes.txt'), 'x');
  await fs.writeFile(path.join(root, 'a (1).png'), png);
  await fs.writeFile(path.join(dir, 'out[side].jpeg'), png);
  await fs.writeFile(path.join(dir, 'fake.png'), 'not an image');
  const lib = new Library(path.join(dir, 'engine'));
  t.after(() => lib.close());
  await lib.open(root);

  const inside = await lib.addImages('ch/one.md', [path.join(root, 'a (1).png')]);
  assert.equal(inside, '![a 1](../a%20%281%29.png)');
  await assert.rejects(fs.stat(path.join(root, 'ch', 'images')));

  // The bytes are a PNG whatever the name says.
  const copied = await lib.addImages('ch/one.md', [path.join(dir, 'out[side].jpeg')]);
  assert.match(copied, /^!\[outside\]\(images\/image-[0-9a-f]{20}\.png\)$/);
  const pasted = await lib.addImages('ch/one.md', [png]);
  assert.equal(pasted.replace('![]', '![outside]'), copied);
  assert.equal((await fs.readdir(path.join(root, 'ch', 'images'))).length, 1);
  const src = /\((.+)\)/.exec(copied)[1];
  assert.deepEqual((await lib.image('ch/one.md', src)).data, png);
  assert.deepEqual((await lib.image('ch/one.md', '../a%20%281%29.png')).data, png);

  // One bad file in a drop leaves nothing behind.
  await fs.rm(path.join(root, 'ch', 'images'), { recursive: true });
  await assert.rejects(lib.addImages('ch/one.md', [path.join(dir, 'out[side].jpeg'), path.join(dir, 'fake.png')]), /PNG/);
  await assert.rejects(fs.stat(path.join(root, 'ch', 'images')));
  await assert.rejects(lib.addImages('notes.txt', [png]), /Save the Markdown/);
});
