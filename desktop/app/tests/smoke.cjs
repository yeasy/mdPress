// Exercise the shipped window, preload, editor and Go binary. Stub the native
// pickers and file opener. All writes stay in a disposable library and profile.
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
  const book = path.join(root, 'book.html');
  const draftBook = path.join(root, 'review-draft.html');
  const autumn = path.join(source, 'autumn.md');
  const notes = path.join(source, 'notes.txt');
  const checks = [path.join(root, 'Check-English'), path.join(root, 'Check-Chinese')];
  const translations = path.join(root, 'Translations');
  await fs.mkdir(path.join(translations, 'en'), { recursive: true });
  await fs.writeFile(path.join(translations, 'LANGS.md'), '* [中文](.)\n* [English](en/)\n');
  await fs.writeFile(path.join(translations, 'SUMMARY.md'), '* [前言](README.md)\n  * [春天](spring.md)\n');
  await fs.writeFile(path.join(translations, 'README.md'), '# 前言\n\n第一段。第二段。\n');
  await fs.writeFile(path.join(translations, 'spring.md'), '# 春天\n');
  await fs.writeFile(path.join(translations, 'en', 'SUMMARY.md'), '* [Preface](README.md)\n');
  await fs.writeFile(path.join(translations, 'en', 'README.md'), '# Preface\n');
  await fs.mkdir(source);
  await fs.writeFile(chapter, '# Spring\n\nThe first violet opens in March.\n\n## Field notes\n\n花园里的紫罗兰。\n\n[Field log](notes.txt)\n');
  await fs.writeFile(notes, 'Second source: wildflowers');
  await fs.writeFile(autumn, '# Autumn\n\n' +
    Array.from({ length: 180 }, (_, i) => 'Field report ' + i).join('\n\n'));
  await fs.writeFile(path.join(source, 'SUMMARY.md'), '* [Spring](spring.md)\n* [Autumn](autumn.md)\n');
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
      const open = [...params.checks, params.translations, params.source, params.target].map(item => [item]);
      const save = [...params.checks.map(folder => folder + '-site'),
        params.draft, params.target, params.target, params.book, params.draftBook, params.imported];
      dialog.showOpenDialog = async () => ({ filePaths: open.shift() || [] });
      dialog.showSaveDialog = async () => ({ filePath: save.shift() });
      dialog.showMessageBox = async () => ({ response: 1 });
    }, { draft, target, source, imported, book, draftBook, checks, translations });
    // Walk from an empty folder through a missing chapter to a usable book.
    // Each check rereads the on-disk files before any save dialog can appear.
    for (const [index, lang] of ['en', 'zh'].entries()) {
      const folder = checks[index];
      const outline = path.join(folder, 'SUMMARY.md');
      const zh = lang === 'zh';
      if (await page.locator('html').getAttribute('lang') !== lang) await click('language');
      await fs.mkdir(folder);
      await click('folder');
      await finished();
      const reviewSite = async () => {
        await click('export');
        await page.locator('[data-output=site]').click();
        await finished();
      };
      await reviewSite();
      assert.match(await page.innerText('#message'), zh ? /请添加 \.md 文件/ : /Add a \.md file/);
      await fs.writeFile(outline, '# Contents\n');
      await reviewSite();
      assert.match(await page.innerText('#message'), zh ? /SUMMARY\.md 中添加至少一个章节链接/ : /chapter link to SUMMARY\.md/);
      await fs.writeFile(outline, '* [Introduction](intro.md)\n');
      await reviewSite();
      const confirm = page.locator('#confirmExport');
      assert.ok(await confirm.isDisabled());
      const chapter = page.locator('#reviewIssues li').filter({ hasText: 'intro.md' });
      assert.match(await chapter.innerText(), zh ? /找不到章节文件/ : /Chapter file not found/);
      assert.equal(await chapter.locator('small').innerText(), 'SUMMARY.md');
      await click('dismiss');
      await fs.writeFile(path.join(folder, 'intro.md'), '# Introduction\n\n[Example](demo.py)\n');
      await fs.writeFile(path.join(folder, 'demo.py'), '# Notes\n');
      await reviewSite();
      assert.ok(await confirm.isEnabled());
      await page.selectOption('#attachments', 'include');
      await page.locator('#reviewDialog[open]').waitFor();
      assert.ok(await confirm.isDisabled());
      const attachment = page.locator('#reviewIssues li').filter({ hasText: 'demo.py' });
      assert.match(await attachment.innerText(), zh ? /复制到 static\// : /copy it into static\//);
      assert.equal((await attachment.innerText()).match(/intro\.md/g)?.length, 1);
      await page.selectOption('#attachments', 'references');
      await page.locator('#reviewDialog[open]').waitFor();
      assert.ok(await confirm.isEnabled());
      await click('dismiss');
      // A page marked as a source must not travel with the website, even
      // when a different chapter also links to it for navigation.
      await fs.mkdir(path.join(folder, 'static'));
      await fs.writeFile(path.join(folder, 'static', 'report.html'), '<p>PrivateEvidence</p>');
      await fs.appendFile(outline, '* [Sources](sources.md)\n');
      await fs.writeFile(path.join(folder, 'sources.md'), '# Sources\n\n[Original](/report.html "mdpress:source")\n');
      await fs.writeFile(path.join(folder, 'intro.md'), '# Introduction\n\n[Report](/report.html)\n');
      await reviewSite();
      assert.ok(await confirm.isDisabled());
      assert.match(await page.innerText('#reviewIssues'), zh ? /移除这条导航链接/ : /Remove the navigation link/);
      assert.match(await page.innerText('#reviewIssues'), zh ? /网站链接指向 static\/report\.html/ : /site links to static\/report\.html/);
      await page.selectOption('#attachments', 'include');
      await page.locator('#reviewDialog[open]').waitFor();
      assert.ok(await confirm.isDisabled());
      await assert.rejects(page.evaluate(() => window.desktop.publish(true)), /Review the export again|请重新检查导出范围/);
      await fs.writeFile(path.join(folder, 'intro.md'), '# Introduction\n');
      await page.selectOption('#attachments', 'references');
      await page.locator('#reviewDialog[open]').waitFor();
      assert.ok(await confirm.isEnabled());
      await click('publish');
      await finished();
      const site = await fs.readdir(folder + '-site', { recursive: true });
      assert.ok(site.includes('index.html'));
      assert.ok(!site.some(file => path.basename(file) === 'report.html'));
      await click('home');
      await finished();
    }
    await click('folder');
    await finished();
    assert.deepEqual(await page.locator('#filelist .chapter').allTextContents(), ['前言', '春天']);
    await click('find');
    await page.locator('.cm-search input[name=search]').focus();
    await page.keyboard.insertText('第二段');
    await page.keyboard.press('Enter');
    await page.waitForFunction(() => document.querySelector('.cm-searchMatch-selected')?.textContent === '第二段');
    await page.keyboard.press('Escape');
    await click('export');
    assert.match(await page.innerText('#scope option[value=book]'), /中文.*根目录/);
    await click('dismiss');
    await click('files');
    await page.locator('#filelist [data-path="en/README.md"]').click();
    await finished();
    await click('chapters');
    assert.deepEqual(await page.locator('#filelist .chapter').allTextContents(), ['Preface']);
    await click('export');
    assert.match(await page.innerText('#scope option[value=book]'), /English.*en\//);
    await page.selectOption('#scope', 'book');
    await page.locator('[data-output=html]').click();
    await page.locator('#reviewDialog[open]').waitFor();
    assert.match(await page.innerText('#reviewScope'), /整本书.*English/);
    assert.match(await page.innerText('#reviewList'), /en\/README\.md/);
    await click('dismiss');
    await click('home');
    await finished();
    const background = () => page.locator('#reviewDialog').evaluate(el => getComputedStyle(el).backgroundColor);
    const firstColor = await background();
    await click('theme');
    assert.notEqual(await background(), firstColor);
    assert.notEqual(await background(), 'rgba(0, 0, 0, 0)');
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
    await page.locator('#reviewDialog[open]').waitFor();
    assert.match(await page.innerText('#reviewScope'), /当前文档/);
    // Pause the first real Chromium print before it returns its bytes. There
    // is no engine process to kill at this point, but Stop must still work.
    await application.evaluate(({ app }) => {
      app.once('browser-window-created', (_, { webContents }) => {
        const print = webContents.printToPDF.bind(webContents);
        webContents.printToPDF = async options => {
          const bytes = await print(options);
          await new Promise(resolve => { app.resumePrint = resolve; });
          return bytes;
        };
      });
    });
    await click('publish');
    for (let i = 0; i < 300 && !await application.evaluate(({ app }) => !!app.resumePrint); i++) {
      await new Promise(resolve => setTimeout(resolve, 50));
    }
    assert.ok(await application.evaluate(({ app }) => !!app.resumePrint), 'Chromium did not reach printToPDF');
    await click('cancel');
    assert.equal(await page.locator('[data-action=cancel]').isVisible(), false);
    await application.evaluate(({ app }) => { app.resumePrint(); delete app.resumePrint; });
    await finished();
    assert.match(await page.innerText('#message'), /已停止/);
    await assert.rejects(fs.stat(target), { code: 'ENOENT' });
    // Retry the same destination. A canceled export must leave no stale state.
    await click('export');
    await page.locator('[data-output=pdf]').click();
    await page.locator('#reviewDialog[open]').waitFor();
    await click('publish');
    await finished();
    assert.equal((await fs.readFile(target)).subarray(0, 5).toString(), '%PDF-');
    await click('hide');
    await click('folder');
    await finished();
    assert.match(await page.title(), /spring.md/);
    assert.deepEqual(await page.locator('#filelist .chapter').allTextContents(), ['Spring', 'Autumn']);
    await click('files');
    assert.equal(await page.locator('#filelist button').count(), 4);
    await click('theme');
    await click('chapters');
    await page.locator('#filelist [data-path="autumn.md"]').click();
    await finished();
    await page.evaluate(() => window.editor.goTo(243));
    const reading = () => page.waitForFunction(() => {
      const area = document.querySelector('#editor').getBoundingClientRect();
      const line = [...document.querySelectorAll('.cm-line')].find(el => el.textContent === 'Field report 120');
      return line && line.getBoundingClientRect().top >= area.top && line.getBoundingClientRect().bottom <= area.bottom;
    });
    await reading();
    const caret = await page.evaluate(() => window.editor.position().caret);
    await click('home');
    await page.locator('#recents button').first().click();
    await finished();
    await reading();
    assert.equal(await page.evaluate(() => window.editor.position().caret), caret);
    assert.equal(await page.locator('#filelist [aria-current=true]').innerText(), 'Autumn');
    await page.locator('#filelist [data-path="spring.md"]').click();
    await finished();
    await click('export');
    assert.equal(await page.locator('#scope').inputValue(), 'file');
    await page.locator('[data-output=html]').click();
    await page.locator('#reviewDialog[open]').waitFor();
    await page.selectOption('#attachments', 'include');
    await page.locator('#reviewDialog[open]').waitFor();
    assert.match(await page.innerText('#reviewList'), /随书附件[\s\S]*notes\.txt/);
    await click('backToFormats');
    await page.selectOption('#scope', 'book');
    await page.locator('[data-output=site]').click();
    await page.locator('#reviewDialog[open]').waitFor();
    assert.equal(await page.locator('#attachments').inputValue(), 'references');
    assert.match(await page.innerText('#reviewList'), /仅列出处[\s\S]*notes\.txt/);
    await click('backToFormats');
    await page.locator('[data-output=html]').click();
    await page.locator('#reviewDialog[open]').waitFor();
    assert.match(await page.innerText('#reviewScope'), /整本书/);
    assert.match(await page.innerText('#reviewList'), /spring\.md[\s\S]*autumn\.md/);
    assert.equal(await page.locator('#attachments').inputValue(), 'references');
    await page.selectOption('#attachments', 'include');
    await page.locator('#reviewDialog[open]').waitFor();
    assert.match(await page.innerText('#reviewList'), /随书附件[\s\S]*notes\.txt/);
    await page.selectOption('#attachments', 'references');
    await page.locator('#reviewDialog[open]').waitFor();
    assert.match(await page.innerText('#reviewList'), /仅列出处[\s\S]*notes\.txt/);
    await click('publish');
    await finished();
    const exported = await fs.readFile(book, 'utf8');
    assert.match(exported, /violet[\s\S]*Field report 120/);
    assert.doesNotMatch(exported, /data:text\/plain;base64,/);
    await application.evaluate(({ shell }) => {
      shell.openPath = async file => { shell.lastOpened = file; return ''; };
    });
    await click('openExport');
    await finished();
    assert.equal(await application.evaluate(({ shell }) => shell.lastOpened), book);
    // The builder needs every listed chapter, even for a draft.
    await fs.rename(autumn, path.join(root, 'autumn.md'));
    await click('export');
    await page.selectOption('#scope', 'book');
    await page.locator('[data-output=html]').click();
    await page.locator('#reviewDialog[open]').waitFor();
    const confirm = page.locator('#confirmExport');
    assert.ok(await confirm.isDisabled());
    assert.match(await page.innerText('#reviewIssues'), /补齐缺失的章节后重试[\s\S]*autumn\.md/);
    assert.doesNotMatch(await page.innerText('#reviewDialog'), /保存草稿|导出草稿/);
    await click('backToFormats');
    await fs.rename(path.join(root, 'autumn.md'), autumn);
    // A missing attachment blocks inclusion, but references are still usable.
    await fs.rename(notes, path.join(root, 'notes.txt'));
    await page.locator('[data-output=html]').click();
    await page.locator('#reviewDialog[open]').waitFor();
    assert.ok(await confirm.isEnabled());
    await page.selectOption('#attachments', 'include');
    await page.locator('#reviewDialog[open]').waitFor();
    assert.ok(await confirm.isDisabled());
    assert.match(await page.innerText('#reviewIssues'), /仅列出处[\s\S]*notes\.txt/);
    // A broken anchor still permits an explicitly requested draft.
    await fs.appendFile(autumn, '\n\n[Unfinished section](#unfinished-section)\n');
    await page.selectOption('#attachments', 'references');
    await page.locator('#reviewDialog[open]').waitFor();
    assert.ok(await confirm.isEnabled());
    assert.match(await confirm.innerText(), /仍然导出草稿/);
    await click('publish');
    await finished();
    assert.match(await fs.readFile(draftBook, 'utf8'), /Unfinished section/);
    await fs.rename(path.join(root, 'notes.txt'), notes);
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
