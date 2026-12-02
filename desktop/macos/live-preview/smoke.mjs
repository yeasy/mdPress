import assert from "node:assert/strict";
import { chromium, webkit } from "playwright";

const target = new URL("./index.html", import.meta.url).href;
const fence = "`".repeat(3);
const note = [
  "---", "title: Editing", "---", "",
  "# **标题** {#chapter}", "",
  "点这里 edit **粗体字** then [[next|下一页]].", "",
  "重复段落。", "", "重复段落。", "",
  "| 组件 | 用法 |", "| --- | --: |", "| **缓存** | [参考][next] |", "",
  fence + "js", "const x = 5;", fence, "",
  "$$", "x^2 + y^2", "$$", "",
  "内联 $z^2$。以及 <script>window.executed = true</script>。", "",
  '[next]: next.md#note "Title"',
].join("\n");

async function startPage(engine, text) {
  const page = await engine.newPage({ viewport: { width: 1240, height: 880 } });
  await page.addInitScript(() => {
    window.events = [];
    window.webkit = { messageHandlers: { mdpressEditor: { postMessage: value => window.events.push(value) } } };
  });
  await page.goto(target);
  await page.waitForFunction(() => window.events.some(event => event.type === "ready"));
  assert.equal(await page.evaluate(text => mdpressEditor.open(text, { label: "Test Markdown" }), text), true);
  return page;
}

async function testWebKit() {
  const browser = await webkit.launch({ executablePath: process.env.MDPRESS_WEBKIT_EXECUTABLE_PATH });
  try {
    const page = await startPage(browser, note);
    await page.waitForSelector(".md-block-table");
    assert.equal(await page.locator(".md-h1").innerText(), "标题");
    assert.equal(await page.locator(".md-block-table td .md-strong").innerText(), "缓存");
    assert.equal(await page.locator(".md-block-table td").last().evaluate(element => element.style.textAlign), "right");
    assert.equal(await page.locator(".md-block-code pre").innerText(), "const x = 5;");
    assert.equal(await page.locator(".md-block-formula math").count(), 1);
    assert.equal(await page.locator(".md-math math").count(), 1);
    assert.equal(await page.evaluate(() => window.executed), undefined);

    await page.locator(".cm-line").filter({ hasText: "点这里" }).click({ position: { x: 28, y: 12 } });
    await page.waitForFunction(() => document.querySelector(".cm-content").innerText.includes("**粗体字**"));
    await page.keyboard.type("!");
    const first = await page.evaluate(() => mdpressEditor.snapshot().text);
    assert.notEqual(first, note);
    const edits = await page.evaluate(() => events.findLast(event => event.type === "change").edits);
    assert.equal(edits.reduceRight((text, { location, length, text: insert }) =>
      text.slice(0, location) + insert + text.slice(location + length), note), first);

    await page.locator(".cm-line").filter({ hasText: "重复段落" }).last().click({ position: { x: 22, y: 12 } });
    await page.waitForFunction(() => !document.querySelector(".cm-content").innerText.includes("**粗体字**"));
    await page.keyboard.insertText("新");
    const second = await page.evaluate(() => mdpressEditor.snapshot().text);
    assert.match(second, /重复段落。\n\n重.?复.?段.?落。/);
    assert.notEqual(second, first);
    await page.keyboard.press("Meta+s");
    assert.equal(await page.evaluate(() => events.findLast(event => event.type === "save")?.text), second);
    await page.keyboard.press("Meta+z");
    assert.equal(await page.evaluate(() => mdpressEditor.snapshot().text), first);

    assert.equal(await page.evaluate(() => mdpressEditor.setSourceMode(true)), true);
    assert.ok((await page.locator(".cm-content").innerText()).includes("| --- | --: |"));
    await page.evaluate(() => mdpressEditor.setSourceMode(false));
    await page.locator("[data-link-target=next]").click({ modifiers: ["Meta"] });
    assert.equal(await page.evaluate(() => events.findLast(event => event.type === "link")?.target), "next");

    const table = page.locator(".md-block-table");
    await table.locator("[data-link-target='next.md#note']").click({ modifiers: ["Meta"] });
    assert.equal(await page.evaluate(() => events.findLast(event => event.type === "link")?.target), "next.md#note");
    await table.getByText("缓存").click();
    await page.waitForFunction(() => document.querySelector(".cm-content").innerText.includes("| **缓存** |"));
    assert.equal(await page.locator(".md-block-table").count(), 0);

    await page.evaluate(() => {
      const text = "粗体字";
      const location = mdpressEditor.snapshot().text.indexOf(text);
      mdpressEditor.reveal({ location, length: text.length });
    });
    await page.waitForSelector(".md-block-table");
    const selection = await page.evaluate(() => mdpressEditor.snapshot().selection);
    assert.equal(selection.text, "粗体字");
    assert.equal(await page.evaluate(selection => mdpressEditor.replaceSelection(selection, "拼音测试"), selection), true);
    assert.ok((await page.evaluate(() => mdpressEditor.snapshot().text)).includes("**拼音测试**"));
    await page.keyboard.press("Escape");
    await page.waitForFunction(() => !document.querySelector(".cm-content").innerText.includes("**拼音测试**"));

    const searchable = "[链接](next.md)\n\n原文 原文";
    await page.evaluate(text => mdpressEditor.open(text, { caret: 2, language: "zh-Hans", focus: true }), searchable);
    assert.equal(await page.evaluate(() => mdpressEditor.snapshot().caret), 2);
    await page.keyboard.press("Meta+Enter");
    assert.equal(await page.evaluate(() => events.findLast(event => event.type === "link")?.target), "next.md");
    await page.keyboard.press("Meta+f");
    const find = page.getByRole("textbox", { name: "查找", exact: true });
    await find.fill("原文");
    await page.getByRole("button", { name: "下一处" }).click();
    assert.equal(await page.evaluate(() => mdpressEditor.snapshot().selection?.text), "原文");
    await page.getByRole("textbox", { name: "替换为", exact: true }).fill("新文");
    await page.getByRole("button", { name: "全部替换" }).click();
    assert.equal(await page.evaluate(() => mdpressEditor.snapshot().text), "[链接](next.md)\n\n新文 新文");

    await page.evaluate(() => mdpressEditor.open("", {}));
    await page.locator(".cm-line").first().click();
    await page.keyboard.insertText("中文");
    assert.equal(await page.evaluate(() => mdpressEditor.snapshot().text), "中文");
    console.log("WebKit Live Preview checks passed.");
  } finally {
    await browser.close();
  }
}

// Chromium's input protocol can drive real composition and commit events in headless mode.
async function testIME() {
  const imeBrowser = await chromium.launch({ channel: "chrome" });
  try {
    const page = await startPage(imeBrowser, "**标题**\n\n正文");
    page.setDefaultTimeout(5000);
    await page.evaluate(() => {
      window.commits = [];
      document.addEventListener("compositionend", event => window.commits.push(event.data));
    });
    await page.locator(".cm-line").filter({ hasText: "正文" }).click();
    const devtools = await page.context().newCDPSession(page);
    await devtools.send("Input.imeSetComposition", { text: "zhong", selectionStart: 5, selectionEnd: 5 });
    await page.waitForFunction(() => {
      const draft = mdpressEditor.snapshot();
      return draft.composing && draft.text.includes("zhong");
    });
    assert.equal(await page.evaluate(() => mdpressEditor.setSourceMode(true)), false);
    assert.equal(await page.evaluate(() => events.some(event => event.type === "save")), false);
    await devtools.send("Input.insertText", { text: "中" });
    await page.waitForFunction(() => {
      const draft = mdpressEditor.snapshot();
      return !draft.composing && window.commits.includes("中") && draft.text.includes("中");
    }, null, { timeout: 5000 }).catch(async error => {
      const result = await page.evaluate(() => ({ draft: mdpressEditor.snapshot(), commits: window.commits }));
      throw new Error(JSON.stringify(result), { cause: error });
    });
    const text = await page.evaluate(() => mdpressEditor.snapshot().text);
    assert.equal(text.replace("中", ""), "**标题**\n\n正文");
    assert.ok(text.includes("中"));
    console.log("Chromium IME composition and commit checks passed.");
  } finally {
    await imeBrowser.close();
  }
}

await (process.env.MDPRESS_TEST_IME ? testIME() : testWebKit());
