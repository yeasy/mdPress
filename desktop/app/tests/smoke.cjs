// Exercise the shipped window, preload, editor and Go binary. Only native
// pickers are stubbed. All writes stay in a disposable library and profile.
'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs/promises');
const os = require('node:os');
const path = require('node:path');
const { _electron: electron } = require('playwright');

async function savedDraft(folder) {
  const file = (await fs.readdir(folder).catch(() => [])).find(name => name.endsWith('.json'));
  if (file) return JSON.parse(await fs.readFile(path.join(folder, file), 'utf8')).text;
}

async function waitForDraft(folder, expected) {
  for (let tries = 0; tries < 100; tries++) {
    if (await savedDraft(folder) === expected) return;
    await new Promise(resolve => setTimeout(resolve, 50));
  }
  assert.fail('The recovery file did not follow the latest edit');
}

// Launch on the same profile as a session that ended without closing.
async function recover(launch, folder) {
  const application = await launch();
  try {
    const page = await application.firstWindow({ timeout: 60000 });
    page.setDefaultTimeout(30000);
    await page.waitForSelector('body[data-ready]');
    await page.locator('#drafts button.primary').click();
    await page.waitForFunction(() => !document.querySelector('#desk').hidden && !document.querySelector('#desk').inert);
    assert.match(await page.innerText('.cm-content:visible'), /KeepMyDraft/);
    assert.match(await page.title(), /^• /);
    // After an empty checkpoint, undo restores the initial draft. That
    // initial text is still unsaved and needs a new checkpoint of its own.
    const restored = await page.evaluate(() => window.editor.text());
    await page.locator('.cm-content:visible').focus();
    await page.keyboard.press('ControlOrMeta+a');
    await page.keyboard.press('Backspace');
    await waitForDraft(folder, '');
    await page.locator('[data-format=undo]').click();
    await waitForDraft(folder, restored);
    // The file changed outside, so saving the old draft must still conflict.
    await page.locator('[data-action=save]').click();
    await page.waitForFunction(() => /另存为/.test(document.querySelector('#message').innerText));
  } finally { await quit(application); }
}

async function quit(application) {
  const closed = application.waitForEvent('close', { timeout: 15000 });
  await application.evaluate(({ app }) => app.exit(0)).catch(() => {});
  await closed;
}

async function smoke(root) {
  const drafts = path.join(root, 'profile', 'drafts');
  const source = path.join(root, 'Research');
  const draft = path.join(root, 'draft.md');
  const chapter = path.join(source, 'spring.md');
  const target = path.join(root, 'draft.pdf');
  const imported = path.join(root, 'converted');
  await fs.mkdir(source);
  await fs.writeFile(chapter, '# Spring\n\nThe first violet opens in March.\n\n## Field notes\n\n花园里的紫罗兰。\n');
  await fs.writeFile(path.join(source, 'notes.txt'), 'Second source: wildflowers');
  const executablePath = process.env.MDPRESS_TEST_EXECUTABLE;
  const launch = () => electron.launch({
    ...(executablePath ? { executablePath } : {}),
    args: [
      ...(executablePath ? [] : [path.resolve(__dirname, '..')]),
      '--user-data-dir=' + path.join(root, 'profile'),
      ...(process.platform === 'linux' && process.env.CI ? ['--no-sandbox'] : []),
    ],
    env: { ...process.env, MDPRESS_CACHE_DIR: path.join(root, 'cache') },
    timeout: 60000,
  });
  const application = await launch();
  let page;
  try {
    const failures = [];
    page = await application.firstWindow({ timeout: 60000 });
    page.setDefaultTimeout(30000);
    page.on('pageerror', err => failures.push(err.message));
    await page.waitForSelector('body[data-ready]');
    assert.equal(await page.evaluate(() => typeof window.require), 'undefined');
    assert.equal(page.url(), 'mdpress://app/index.html');
    const click = name => page.locator('[data-action="' + name + '"]:visible').first().click();
    const finished = () => page.waitForFunction(() => !document.querySelector('#desk').inert, null, { timeout: 120000 });
    await application.evaluate(({ dialog }, params) => {
      const open = [[params.source], [params.target]];
      const save = [params.draft, params.target, params.imported];
      dialog.showOpenDialog = async () => ({ filePaths: open.shift() || [] });
      dialog.showSaveDialog = async () => ({ filePath: save.shift() });
      dialog.showMessageBox = async () => ({ response: 1 });
    }, { draft, target, source, imported });
    if (await page.locator('html').getAttribute('lang') !== 'zh') await click('language');
    await click('theme');
    await click('new');
    await page.locator('.cm-content:visible').click();
    await page.keyboard.insertText('# Cross-platform\n\nGarden');
    await page.keyboard.type('Notebook', { delay: 180 });
    assert.match(await savedDraft(drafts) ?? '', /Garden/, 'continuous typing postponed recovery');
    await page.keyboard.press('Enter');
    await click('save');
    await finished();
    assert.match(await fs.readFile(draft, 'utf8'), /GardenNotebook/);
    await click('mode');
    await page.locator('.md-source').first().waitFor();
    await click('mode');
    await click('export');
    await page.locator('[data-output=pdf]').click();
    await finished();
    assert.equal((await fs.readFile(target)).subarray(0, 5).toString(), '%PDF-');
    await click('hide');
    await click('folder');
    await finished();
    assert.match(await page.title(), /spring.md/);
    await click('outline');
    await page.locator('#outline button').last().click();
    await click('search');
    await click('index');
    await finished();
    await page.fill('#query', 'wildflowers');
    await click('query');
    await finished();
    await page.locator('#results button').first().click();
    await finished();
    assert.match(await page.title(), /notes.txt/);
    await click('import');
    await finished();
    const firstPage = (await fs.readdir(imported)).find(x => x.includes('page-'));
    assert.ok(firstPage, 'PDF import did not create chapters');
    const chapters = await Promise.all((await fs.readdir(imported)).filter(x => x.endsWith('.md')).map(file => fs.readFile(path.join(imported, file), 'utf8')));
    assert.match(chapters.join(''), /GardenNotebook/);
    // An outside edit must survive Save, and canceling a close must keep the draft.
    await page.locator('.cm-content:visible').click();
    await page.keyboard.insertText('KeepMyDraft');
    const edited = await page.title();
    assert.match(edited, /^• /);
    const current = path.join(imported, edited.slice(2).split(' — ')[0]);
    await fs.writeFile(current, 'Outside edit');
    await click('save');
    await finished();
    assert.match(await page.innerText('#message'), /另存为/);
    assert.equal(await fs.readFile(current, 'utf8'), 'Outside edit');
    await click('home');
    await finished();
    assert.equal(await page.title(), edited);
    assert.match(await page.innerText('.cm-content:visible'), /KeepMyDraft/);
    assert.deepEqual(failures, []);
    await waitForDraft(drafts, await page.evaluate(() => window.editor.text()));
    console.log('Desktop smoke passed: editor, save, PDF export/import, folder, outline and local search.');
  } catch (err) {
    if (page) console.error('Window:', await page.locator('body').innerText({ timeout: 2000 }).catch(() => 'closed'));
    throw err;
  } finally {
    await quit(application);
  }
  await recover(launch, drafts);
  console.log('Desktop recovery passed: an unsaved draft survives an abrupt exit.');
}

(async () => {
  const root = await fs.mkdtemp(path.join(os.tmpdir(), 'mdpress-window-'));
  try { await smoke(root); }
  finally { await fs.rm(root, { recursive: true, force: true, maxRetries: 5 }); }
})().catch(err => { console.error(err); process.exitCode = 1; });
