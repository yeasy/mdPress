import assert from "node:assert/strict";
import { chromium, webkit } from "playwright";
import * as cells from "./cells.js";
import { differences } from "./outside.js";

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

async function startPage(engine, text, options = {}) {
  const page = await engine.newPage({ viewport: { width: 1240, height: 880 } });
  await page.addInitScript(() => {
    window.events = [];
    window.webkit = { messageHandlers: { mdpressEditor: { postMessage: value => window.events.push(value) } } };
  });
  await page.goto(target);
  await page.waitForFunction(() => window.events.some(event => event.type === "ready"));
  assert.equal(await page.evaluate(({ text, options }) =>
    mdpressEditor.open(text, { label: "Test Markdown", ...options }), { text, options }), true);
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

    // A click elsewhere on the line leaves its marks folded; only the mark
    // under the caret opens.
    await page.locator(".cm-line").filter({ hasText: "点这里" }).click({ position: { x: 28, y: 12 } });
    await page.waitForFunction(() => document.activeElement?.matches(".cm-content"));
    assert.ok(!(await page.locator(".cm-content").innerText()).includes("**粗体字**"));
    await page.keyboard.type("!");
    const first = await page.evaluate(() => mdpressEditor.snapshot().text);
    assert.notEqual(first, note);
    const edits = await page.evaluate(() => events.findLast(event => event.type === "change").edits);
    assert.equal(edits.reduceRight((text, { location, length, text: insert }) =>
      text.slice(0, location) + insert + text.slice(location + length), note), first);
    await page.locator(".md-strong").filter({ hasText: "粗体字" }).click();
    await page.waitForFunction(() => document.querySelector(".cm-content").innerText.includes("**粗体字**"));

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
    // WebKit does not necessarily focus clicked buttons. Closing the panel
    // by mouse must still put focus back in the editor for immediate Undo.
    await page.getByRole("button", { name: "关闭查找", exact: true }).click();
    assert.equal(await find.isVisible(), false);
    assert.equal(await page.evaluate(() => document.activeElement?.matches(".cm-content")), true);
    await page.keyboard.press("Meta+z");
    assert.equal(await page.evaluate(() => mdpressEditor.snapshot().text), searchable);

    // Likewise, clicking a search control must leave Escape in the panel's
    // key scope instead of dropping it onto the body.
    await page.keyboard.press("Meta+f");
    await find.fill("原文");
    await page.getByRole("button", { name: "下一处", exact: true }).click();
    await page.keyboard.press("Escape");
    assert.equal(await find.isVisible(), false);
    assert.equal(await page.evaluate(() => document.activeElement?.matches(".cm-content")), true);

    const repeated = "原文 第二行\n原文不同段落\n末尾 原文。";
    await page.evaluate(text => mdpressEditor.open(text, { language: "zh-Hans", focus: true }), repeated);
    await page.keyboard.press("Meta+f");
    await find.fill("原文");
    await page.getByRole("button", { name: "全选匹配", exact: true }).click();
    assert.equal(await page.evaluate(() => document.activeElement?.matches(".cm-content")), true);
    // A discontiguous selection must not be advertised as one native editing range.
    assert.equal(await page.evaluate(() => mdpressEditor.snapshot().selection), null);
    await page.keyboard.insertText("已替换");
    assert.equal(await page.evaluate(() => mdpressEditor.snapshot().text), repeated.replaceAll("原文", "已替换"));
    const multiEdits = await page.evaluate(() => events.findLast(event => event.type === "change").edits);
    assert.equal(multiEdits.length, 3);
    assert.equal(multiEdits.reduceRight((text, { location, length, text: insert }) =>
      text.slice(0, location) + insert + text.slice(location + length), repeated), repeated.replaceAll("原文", "已替换"));
    await page.keyboard.press("Meta+z");
    assert.equal(await page.evaluate(() => mdpressEditor.snapshot().text), repeated);

    await page.evaluate(() => mdpressEditor.open("", {}));
    await page.locator(".cm-line").first().click();
    await page.keyboard.insertText("中文");
    assert.equal(await page.evaluate(() => mdpressEditor.snapshot().text), "中文");
    await testOutline(page);
    await testImageInsertion(browser);
    await testFormatting(browser);
    await testNewBlockMarks(browser);
    await testEditorZoom(browser);
    await testLayout(browser);
    await testSplitViewport(browser);
    await testPassageClicks(browser);
    await testLinkBoundaryArrows(browser);
    await testLineEndClicks(browser);
    await testDoubleClicks(browser);
    await testOutsideChange(browser);
    await testHeadingFolds(browser);
    await testAlerts(browser);
    await testMermaid(browser);
    await testVim(browser);
    await testCandidateKeys(browser);
    console.log("WebKit Live Preview checks passed.");
  } finally {
    await browser.close();
  }
}

async function testImageInsertion(browser) {
  const page = await startPage(browser, "第一行🙂\n末行", { imageInsertion: true });
  const marker = "![图](images/test.png)";
  const original = "第一行🙂\n末行";
  const result = await page.evaluate(marker => {
    const editor = window.mdpressEditor;
    const line = document.querySelectorAll(".cm-line")[1].getBoundingClientRect();
    const id = editor.beginImageInsertion({ x: line.left, y: line.top + line.height / 2 });
    const inserted = editor.finishImageInsertion(id, marker);
    const { text, caret } = editor.snapshot();
    const repeated = editor.finishImageInsertion(id, marker);
    editor.editHistory("undo");
    return { inserted, text, caret, repeated, restored: editor.snapshot().text };
  }, marker);
  assert.deepEqual(result, {
    inserted: true, text: "第一行🙂\n" + marker + "末行", caret: "第一行🙂\n".length + marker.length,
    repeated: false, restored: original,
  });
  await page.evaluate(() => {
    const paste = new Event("paste", { bubbles: true, cancelable: true });
    const file = new File(["image bytes"], "pasted.png", { type: "image/png" });
    Object.defineProperty(paste, "clipboardData", { value: { files: [file] } });
    document.querySelector(".cm-content").dispatchEvent(paste);
  });
  await page.waitForFunction(() => events.some(event => event.type === "pasteImage"));
  const paste = await page.evaluate(() => events.find(event => event.type === "pasteImage"));
  assert.equal(Buffer.from(paste.data, "base64").toString(), "image bytes");
  // Typing or switching documents during the asynchronous copy invalidates it.
  await page.evaluate(() => mdpressEditor.replaceRange({ location: 0, length: 0 }, "字", { location: 1, length: 0 }));
  assert.equal(await page.evaluate(id => mdpressEditor.finishImageInsertion(id, "wrong"), paste.id), false);
  assert.equal(await page.evaluate(() => mdpressEditor.snapshot().text), "字" + original);
  assert.equal(await page.evaluate(() => {
    const id = mdpressEditor.beginImageInsertion();
    mdpressEditor.open("other tab", { imageInsertion: true });
    return mdpressEditor.finishImageInsertion(id, "wrong");
  }), false);
  assert.equal(await page.evaluate(() => {
    const content = document.querySelector(".cm-content");
    content.dispatchEvent(new CompositionEvent("compositionstart", { bubbles: true }));
    const id = mdpressEditor.beginImageInsertion();
    content.dispatchEvent(new CompositionEvent("compositionend", { bubbles: true }));
    return id;
  }), null);
  await page.close();
}

async function testOutline(page) {
  const top = "# **开头** {#first} ##";
  const middle = "Setext section";
  const far = "   ### [末章](other.md)";
  const paragraph = "普通段落。".repeat(12);
  const longSection = Array(650).fill(paragraph).join("\n\n");
  const text = [
    "---", "title: Outline fixture", "## Metadata", "---", "", top, "", "👩‍💻抓住光标", "",
    "> ## Quote", "", fence + "md", "## Fenced example", fence, "",
    middle, "--------------", "", longSection, "", far, "", paragraph, "", longSection,
  ].join("\n");
  await page.evaluate(text => {
    events.length = 0;
    mdpressEditor.open(text, { outline: true, label: "Outline fixture" });
  }, text);
  await page.waitForFunction(() => events.findLast(event => event.type === "outline")?.headings.length === 3);
  const before = await page.evaluate(() => events.findLast(event => event.type === "outline"));
  assert.deepEqual(before.headings, [
    { offset: text.indexOf(top), level: 1, title: "开头" },
    { offset: text.indexOf(middle), level: 2, title: middle },
    { offset: text.indexOf(far), level: 3, title: "末章" },
  ]);
  assert.equal(before.current, before.headings[0].offset);

  const preserved = await page.evaluate(() => {
    const current = mdpressEditor.snapshot().text;
    const label = "抓住光标";
    mdpressEditor.reveal({ location: current.indexOf(label), length: label.length });
    return mdpressEditor.snapshot();
  });
  assert.equal(await page.evaluate(() => mdpressEditor.setSourceMode(true)), true);
  assert.equal(await page.evaluate(({ headings, version }) => mdpressEditor.revealHeading(headings[2].offset, version), before), true);
  await page.waitForFunction(() => {
    const scroller = document.querySelector(".cm-scroller");
    const limit = scroller.getBoundingClientRect();
    return [...document.querySelectorAll(".cm-line")].some(line => {
      const rect = line.getBoundingClientRect();
      return line.textContent.includes("### [末章]") && rect.top >= limit.top && rect.bottom <= limit.bottom;
    });
  });
  assert.equal(await page.evaluate(() => events.findLast(event => event.type === "outlinePosition").current),
    before.headings[2].offset);
  const after = await page.evaluate(() => mdpressEditor.snapshot());
  assert.deepEqual(after.selection, preserved.selection);
  assert.equal(after.caret, preserved.caret);
  assert.equal(after.text, text);
  await page.evaluate(() => { document.querySelector(".cm-scroller").scrollTop = 0; });
  await page.waitForFunction(offset => events.findLast(event => event.type === "outlinePosition")?.current === offset,
    before.headings[0].offset);

  await page.evaluate(() => {
    const label = "末章";
    const location = mdpressEditor.snapshot().text.indexOf(label);
    mdpressEditor.reveal({ location, length: label.length });
    mdpressEditor.replaceSelection(mdpressEditor.snapshot().selection, "新章");
  });
  await page.waitForFunction(() =>
    events.findLast(event => event.type === "outline")?.headings[2]?.title === "新章");
  assert.equal(await page.evaluate(({ headings, version }) => mdpressEditor.revealHeading(headings[2].offset, version), before), false);
  assert.equal(await page.evaluate(() => events.some(event => event.type === "save")), false);
}

async function testCandidateKeys(browser) {
  const page = await startPage(browser, "- 正文");
  page.setDefaultTimeout(5000);
  const result = await page.evaluate(() => {
    mdpressEditor.reveal({ location: 4, length: 0 });
    const content = document.querySelector(".cm-content");
    // Some IMEs mark only the key itself at the edges of a composition.
    // Default handling must remain available to the candidate window.
    const candidate = (key, keyCode, isComposing) => {
      const options = { key, keyCode, isComposing, bubbles: true, cancelable: true };
      const unhandled = content.dispatchEvent(new KeyboardEvent("keydown", options));
      content.dispatchEvent(new KeyboardEvent("keyup", options));
      return unhandled;
    };
    content.dispatchEvent(new CompositionEvent("compositionstart", { bubbles: true }));
    const enter = candidate("Enter", 13, true);
    const arrow = candidate("ArrowLeft", 37, true);
    content.dispatchEvent(new CompositionEvent("compositionend", { bubbles: true }));
    const backspace = candidate("Backspace", 229, false);
    const escape = candidate("Escape", 229, false);
    const { text, caret } = mdpressEditor.snapshot();
    return [enter, arrow, backspace, escape, document.activeElement === content, text, caret];
  });
  assert.deepEqual(result, [true, true, true, true, true, "- 正文", 4]);
  await page.keyboard.press("Enter");
  assert.equal(await page.evaluate(() => mdpressEditor.snapshot().text), "- 正文\n- ");

  assert.deepEqual(await page.evaluate(() => {
    const parent = document.body.appendChild(document.createElement("div"));
    let keys = 0;
    const passage = window.__mdpressCreatePassageEditor(parent, "段落", {
      caret: 2, paragraphBreaks: true, label: "Passage", onChange() {}, onKeyDown() { keys++; return false; },
    });
    passage.focus();
    const event = new KeyboardEvent("keydown", { key: "Enter", keyCode: 229, bubbles: true, cancelable: true });
    passage.element.dispatchEvent(event);
    return [keys, event.defaultPrevented, passage.value()];
  }), [0, false, "段落"]);
  await page.close();
}

async function testCandidateHistory(browser) {
  const page = await startPage(browser, "正文");
  page.setDefaultTimeout(5000);
  await page.evaluate(() => mdpressEditor.reveal({ location: 2, length: 0 }));
  const tools = await page.context().newCDPSession(page);
  await page.keyboard.type("abc");
  for (const text of ["z", "zhong"]) {
    await tools.send("Input.imeSetComposition", { text, selectionStart: text.length, selectionEnd: text.length });
  }
  await page.waitForFunction(() => mdpressEditor.snapshot().text === "正文abczhong");
  assert.deepEqual(await page.evaluate(() => {
    const content = document.querySelector(".cm-content");
    const undo = new InputEvent("beforeinput", { inputType: "historyUndo", bubbles: true, cancelable: true });
    content.dispatchEvent(undo);
    return [undo.defaultPrevented, mdpressEditor.editHistory("undo"), mdpressEditor.snapshot().text];
  }), [true, false, "正文abczhong"]);
  await tools.send("Input.insertText", { text: "中" });
  await page.waitForFunction(() => !mdpressEditor.snapshot().composing && mdpressEditor.snapshot().text === "正文abc中");
  assert.deepEqual(await page.evaluate(() => ["undo", "redo"].map(command =>
    mdpressEditor.editHistory(command) && mdpressEditor.snapshot().text)), ["正文abc", "正文abc中"]);

  // CodeMirror clears the selected paragraphs before inserting the first
  // pinyin letter. The empty document must never look committed to Swift.
  const paragraphs = "第一段\n\n第二段";
  await page.evaluate(text => {
    mdpressEditor.open(text);
    mdpressEditor.reveal({ location: 0, length: text.length });
    events.length = 0;
  }, paragraphs);
  await tools.send("Input.imeSetComposition", { text: "zhong", selectionStart: 5, selectionEnd: 5 });
  await page.waitForFunction(() => mdpressEditor.snapshot().text === "zhong");
  assert.ok(await page.evaluate(() => events.filter(event => event.type === "change").every(event => event.composing)));
  await tools.send("Input.insertText", { text: "中" });
  await page.waitForFunction(() => !mdpressEditor.snapshot().composing && mdpressEditor.snapshot().text === "中");
  assert.equal(await page.evaluate(() => mdpressEditor.editHistory("undo") && mdpressEditor.snapshot().text), paragraphs);
  await page.close();
}

// Chromium's input protocol can drive real composition and commit events in headless mode.
async function testIME() {
  const imeBrowser = await chromium.launch({ channel: "chrome" });
  try {
    await testCandidateKeys(imeBrowser);
    await testCandidateHistory(imeBrowser);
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

    // In Vim's Insert mode an input method composes as usual: the pinyin
    // letters are not commands, and only Escape afterwards leaves the mode.
    const vimPage = await startPage(imeBrowser, "第一行\n第二行", { vim: true });
    vimPage.setDefaultTimeout(5000);
    await vimPage.evaluate(() => mdpressEditor.focus());
    await vimPage.keyboard.press("A");
    const vimTools = await vimPage.context().newCDPSession(vimPage);
    await vimTools.send("Input.imeSetComposition", { text: "dd", selectionStart: 2, selectionEnd: 2 });
    await vimTools.send("Input.insertText", { text: "的" });
    await vimPage.waitForFunction(() => !mdpressEditor.snapshot().composing &&
      mdpressEditor.snapshot().text === "第一行的\n第二行");
    assert.equal((await vimPage.evaluate(() => events.findLast(event => event.type === "vimMode"))).mode, "insert");
    await vimPage.keyboard.press("Escape");
    assert.match(await vimPage.locator(".cm-vim-panel").innerText(), /--NORMAL--/);
    assert.equal((await vimPage.evaluate(() => events.findLast(event => event.type === "vimMode"))).mode, "normal");
    console.log("Chromium Vim input-method checks passed.");
  } finally {
    await imeBrowser.close();
  }
}

async function testEditorZoom(browser) {
  const page = await startPage(browser, "中文".repeat(500));
  for (const source of [false, true]) {
    await page.evaluate(source => {
      mdpressEditor.setSourceMode(source);
      mdpressEditor.reveal({ location: 100, length: 0 });
    }, source);
    await page.waitForSelector(".cm-cursor");
    for (const size of source ? [21, 14] : [25.5, 17]) {
      await page.evaluate(size => {
        document.querySelector(".cm-content").style.fontSize = size + "px";
        document.dispatchEvent(new Event("mdpress-typography"));
      }, size);
      await page.waitForFunction(() => {
        const range = document.getSelection().getRangeAt(0);
        const text = range.getBoundingClientRect();
        const cursor = document.querySelector(".cm-cursor").getBoundingClientRect();
        return text.height > 0 && Math.abs(cursor.left - text.left) <= 3 &&
          cursor.top <= text.bottom && cursor.bottom >= text.top;
      }, null, { timeout: 3000 });
      assert.equal(await page.evaluate(() => mdpressEditor.snapshot().caret), 100);
    }
  }
  await page.close();
}

async function testFormatting(browser) {
  const page = await startPage(browser, "🌙 中文  笔记", { language: "zh-Hans" });
  const text = () => page.evaluate(() => mdpressEditor.snapshot().text);
  await page.evaluate(() => mdpressEditor.reveal({ location: 2, length: 5 }));
  await page.keyboard.press("Meta+b");
  assert.equal(await text(), "🌙 **中文**  笔记");
  await page.keyboard.press("Meta+i");
  assert.equal(await text(), "🌙 ***中文***  笔记");
  await page.keyboard.press("Meta+z");
  assert.equal(await text(), "🌙 **中文**  笔记");
  await page.keyboard.press("Meta+b");
  assert.equal(await text(), "🌙 中文  笔记");
  await page.evaluate(() => mdpressEditor.setSourceMode(true));
  await page.keyboard.press("Meta+k");
  assert.equal(await text(), "🌙 [中文](https://)  笔记");
  assert.equal(await page.evaluate(() => mdpressEditor.snapshot().selection.text), "https://");
  await page.keyboard.insertText("https://example.org");
  await page.keyboard.press("Meta+k");
  assert.equal(await page.evaluate(() => mdpressEditor.snapshot().selection.text), "https://example.org");
  await page.evaluate(() => {
    mdpressEditor.open("A   B");
    mdpressEditor.reveal({ location: 1, length: 3 });
  });
  await page.keyboard.press("Meta+i");
  await page.keyboard.insertText("中");
  assert.equal(await text(), "A中B");
  await page.evaluate(() => {
    mdpressEditor.open("**标题**");
    mdpressEditor.reveal({ location: 3, length: 0 });
  });
  await page.keyboard.press("Meta+b");
  assert.equal(await text(), "标题");
  assert.equal(await page.evaluate(() => mdpressEditor.snapshot().caret), 1);
  await page.evaluate(() => {
    mdpressEditor.open("一段\n\n二段\n正文");
    mdpressEditor.reveal({ location: 0, length: 7 });
    mdpressEditor.format("h2");
  });
  assert.equal(await text(), "## 一段\n\n## 二段\n正文");
  await page.evaluate(() => mdpressEditor.format("h2"));
  assert.equal(await text(), "一段\n\n二段\n正文");
  await page.evaluate(() => mdpressEditor.format("ordered"));
  assert.equal(await text(), "1. 一段\n\n2. 二段\n正文");
  await page.evaluate(() => mdpressEditor.open("只读", { readOnly: true }));
  assert.equal(await page.evaluate(() => mdpressEditor.format("bold")), false);
  assert.equal(await text(), "只读");
  await page.close();
}

async function testLayout(browser) {
  const columns = Array.from({ length: 10 }, (_, index) => `Column${index}`);
  const tableRow = values => `| ${values.join(" | ")} |`;
  const code = "const " + "wideIdentifier".repeat(14) + " = 1;";
  const text = [
    "# Wide documents", "", "A paragraph beside wide blocks.", "",
    tableRow(columns), tableRow(columns.map(() => "---")),
    tableRow(columns.map(() => "unbrokenValue".repeat(4))), "",
    fence + "js", code, fence,
  ].join("\n");
  const page = await startPage(browser, text, { outline: true });
  async function checkColumn(expectedWidth, expectedTextWidth) {
    await page.waitForFunction(() => {
      const layout = events.findLast(event => event.type === "editorLayout");
      const editor = document.querySelector(".cm-editor").getBoundingClientRect();
      const text = document.querySelector(".cm-line").getBoundingClientRect();
      return layout?.viewportWidth === editor.width && Math.abs(layout.textRight - (text.right - editor.left)) <= 1;
    });
    // The caret is redrawn a frame after a resize; until then it sits where the
    // wider column put it and widens the scroller. Measure once it has moved.
    await page.waitForFunction(() => {
      const scroller = document.querySelector(".cm-scroller");
      return scroller.scrollWidth - scroller.clientWidth <= 2;
    }, null, { timeout: 2000 }).catch(() => {});
    const layout = await page.evaluate(() => {
      const editor = document.querySelector(".cm-content");
      const content = editor.getBoundingClientRect();
      const textWidth = editor.querySelector(".cm-line").getBoundingClientRect().width;
      const scroller = document.querySelector(".cm-scroller");
      const viewport = scroller.getBoundingClientRect();
      return {
        width: content.width,
        textWidth,
        centerOffset: content.left - viewport.left - (scroller.clientWidth - content.width) / 2,
        horizontalOverflow: scroller.scrollWidth - scroller.clientWidth,
      };
    });
    assert.ok(Math.abs(layout.width - expectedWidth) <= 2, JSON.stringify(layout));
    assert.ok(Math.abs(layout.textWidth - expectedTextWidth) <= 2, JSON.stringify(layout));
    assert.ok(Math.abs(layout.centerOffset) <= 2, JSON.stringify(layout));
    assert.ok(layout.horizontalOverflow <= 2, JSON.stringify(layout));
  }

  await page.setViewportSize({ width: 900, height: 880 });
  await checkColumn(800, 710);
  await page.setViewportSize({ width: 1240, height: 880 });
  await checkColumn(1096, 1000);
  await page.setViewportSize({ width: 1360, height: 880 });
  await checkColumn(1216, 1120);
  await page.setViewportSize({ width: 2000, height: 880 });
  await page.waitForSelector(".md-block-table");
  await checkColumn(1216, 1120);
  for (const selector of [".md-block-table", ".md-block-code"]) {
    const hasLocalScroll = await page.locator(selector).evaluate(block => {
      block.scrollLeft = 96;
      return block.scrollWidth > block.clientWidth && block.scrollLeft > 0;
    });
    assert.ok(hasLocalScroll, selector);
  }

  const offset = 48;
  const point = await page.locator(".md-block-code pre span").evaluate((line, offset) => {
    const range = document.createRange();
    range.setStart(line.firstChild, offset);
    range.setEnd(line.firstChild, offset + 1);
    const rect = range.getBoundingClientRect();
    return { x: rect.left + rect.width / 4, y: rect.top + rect.height / 2 };
  }, offset);
  await page.mouse.click(point.x, point.y);
  assert.equal(await page.evaluate(() => mdpressEditor.snapshot().caret), text.indexOf(code) + offset);

  assert.equal(await page.evaluate(() => mdpressEditor.setSourceMode(true)), true);
  await checkColumn(1216, 1120);
  await page.setViewportSize({ width: 420, height: 880 });
  await checkColumn(420, 378);
  await page.evaluate(() => mdpressEditor.open(mdpressEditor.snapshot().text, { sourceMode: false, outline: true }));
  await checkColumn(420, 378);
  console.log("WebKit responsive editor layout checks passed.");
}

async function testSplitViewport(browser) {
  const text = Array.from({ length: 160 }, (_, index) => `Fixture ${index} ` +
    (index < 80 ? "Long content that wraps differently on a narrower pane. ".repeat(3) : "short")).join("\n\n");
  const left = await startPage(browser, text);
  await left.setViewportSize({ width: 1480, height: 760 });
  await left.evaluate(text => mdpressEditor.open(text, { sourceMode: true }), text);
  await left.evaluate(() => {
    const scroller = document.querySelector(".cm-scroller");
    scroller.scrollTop = 0.42 * (scroller.scrollHeight - scroller.clientHeight);
  });
  await left.waitForFunction(() => mdpressEditor.captureViewport()?.position > 3000);
  const original = await left.evaluate(() => mdpressEditor.captureViewport());
  const paragraph = position => text.lastIndexOf("Fixture ", position);

  const right = await startPage(browser, text);
  await right.setViewportSize({ width: 450, height: 760 });
  await right.evaluate(text => mdpressEditor.open(text, { sourceMode: true, caret: 4 }), text);
  assert.equal(await right.evaluate(position => mdpressEditor.restoreViewport(position), original), true);
  await right.waitForFunction(() => mdpressEditor.captureViewport()?.position > 3000);
  const restored = await right.evaluate(() => mdpressEditor.captureViewport());
  assert.equal(paragraph(restored.position), paragraph(original.position));
  assert.equal(await right.evaluate(() => mdpressEditor.snapshot().caret), 4);

  // Before parsing, each table is three lines of source. Restoring against
  // that height used to put a reader at the end instead of three quarters in.
  await right.evaluate(() => {
    const tables = Array.from({ length: 1400 }, (_, i) =>
      i % 10 === 0 ? "## Section " + i : "| A | B |\n| --- | --- |\n| " + i + " | Text |").join("\n\n");
    window.events.length = 0;
    mdpressEditor.open(tables, { outline: true, scrollFraction: 0.75, caret: 2 });
  });
  await right.waitForFunction(() => events.some(event => event.type === "outline") &&
    events.some(event => event.type === "scroll"));
  const resumed = await right.evaluate(() => mdpressEditor.snapshot());
  assert.ok(Math.abs(resumed.scrollFraction - 0.75) < 0.06, "Resumed at " + resumed.scrollFraction);
  assert.equal(resumed.caret, 2);
  await left.close();
  await right.close();
}

// The reading page's inline editor reveals syntax at the caret. A click that
// reveals or hides it must leave the caret where it was pressed, even when
// the pointer drifts before the button comes up.
async function testPassageClicks(browser) {
  const page = await browser.newPage({ viewport: { width: 640, height: 400 } });
  await page.goto(target);
  const text = "与站点可靠性工程师（SRE）合作设计 [金丝雀策略](../12_deploy/12.4_canary.md)、无中断滚动与回滚机制。这里有一条分水岭：**发布工程师交付的产品是流程与工具**。";
  await page.evaluate(text => {
    const parent = document.createElement("div");
    parent.style.cssText = "width:420px;font:17px/1.75 -apple-system";
    document.body.replaceChildren(parent);
    window.passage = window.__mdpressCreatePassageEditor(parent, text, { caret: 2, label: "Passage", compactSoftBreaks: true,
      onChange() {}, onKeyDown() { return false; } });
    window.passage.focus();
  }, text);
  const line = () => page.locator(".cm-line").first().innerText();
  const caret = () => page.evaluate(() => {
    const selection = window.getSelection();
    const range = document.createRange();
    range.selectNodeContents(document.querySelector(".cm-content"));
    range.setEnd(selection.focusNode, selection.focusOffset);
    return range.toString();
  });
  const pressAt = async word => {
    const point = await page.evaluate(word => {
      const walker = document.createTreeWalker(document.querySelector(".cm-line"), NodeFilter.SHOW_TEXT);
      for (let node = walker.nextNode(); node; node = walker.nextNode()) {
        const index = node.data.indexOf(word);
        if (index < 0) continue;
        const range = document.createRange();
        range.setStart(node, index + 1);
        range.setEnd(node, index + 2);
        const rect = range.getBoundingClientRect();
        return { x: rect.left + rect.width / 4, y: rect.top + rect.height / 2 };
      }
      return null;
    }, word);
    assert.ok(point, word);
    await page.mouse.move(point.x, point.y);
    await page.mouse.down();
    await page.mouse.move(point.x + 2, point.y + 1);
    await page.mouse.up();
  };
  await pressAt("金丝");
  assert.match(await line(), /\[金丝雀策略\]\(\.\.\/12_deploy\/12\.4_canary\.md\)/);
  assert.match(await caret(), /\[金$/);
  await pressAt("12_deploy");
  assert.match(await line(), /\[金丝雀策略\]\(/);
  assert.match(await caret(), /\(\.\.\/1$/);
  await pressAt("分水岭");
  assert.doesNotMatch(await line(), /\[金丝雀策略\]|\*\*/);
  assert.match(await caret(), /分$/);
  // Marks around the words stay folded until the caret is beside one.
  await pressAt("交付");
  assert.doesNotMatch(await line(), /\*\*/);
  assert.match(await caret(), /交$/);
  await pressAt("发布");
  assert.doesNotMatch(await line(), /\*\*/);
  await page.keyboard.press("ArrowLeft");
  assert.match(await line(), /\*\*发布工程师交付的产品是流程与工具\*\*/);
  // A click beside a mark opens it, as the arrow keys do.
  const firstBold = () => page.evaluate(() => {
    const range = document.createRange();
    range.setStart(document.createTreeWalker(document.querySelector(".md-strong"), NodeFilter.SHOW_TEXT).nextNode(), 0);
    range.setEnd(range.startContainer, 1);
    const box = range.getBoundingClientRect();
    return { x: box.left + box.width / 4, y: box.top + box.height / 2 };
  });
  await pressAt("交付");
  assert.doesNotMatch(await line(), /\*\*/);
  let first = await firstBold();
  await page.mouse.click(first.x, first.y);
  assert.match(await line(), /\*\*发布工程师交付的产品是流程与工具\*\*/);
  // The marks that open under a double click do not change the word it takes.
  await pressAt("交付");
  first = await firstBold();
  await page.mouse.dblclick(first.x, first.y);
  assert.equal(await page.evaluate(() => {
    const { state } = window.passage.view, { from, to } = state.selection.main;
    return state.sliceDoc(from, to);
  }), "发布");
  // Nor do the marks that fold under one.
  await page.mouse.click(first.x, first.y);
  first = await firstBold();
  await page.mouse.click(first.x, first.y);
  assert.match(await line(), /\*\*发布/);
  const later = await page.evaluate(() => {
    const walker = document.createTreeWalker(document.querySelector(".cm-line"), NodeFilter.SHOW_TEXT);
    while (!walker.nextNode().data.includes("交付"));
    const at = walker.currentNode.data.indexOf("交付"), range = document.createRange();
    range.setStart(walker.currentNode, at);
    range.setEnd(walker.currentNode, at + 1);
    const box = range.getBoundingClientRect();
    return { x: box.left + box.width / 4, y: box.top + box.height / 2 };
  });
  await page.mouse.dblclick(later.x, later.y);
  assert.doesNotMatch(await line(), /\*\*/);
  assert.equal(await page.evaluate(() => {
    const { state } = window.passage.view, { from, to } = state.selection.main;
    return state.sliceDoc(from, to);
  }), "交付");
  await page.close();
  console.log("WebKit passage click checks passed.");
}


// Crossing the visible end of a link should never step through its
// Markdown destination. It is still editable when the caret is placed there.
async function testLinkBoundaryArrows(browser) {
  const link = "[2.3 节](../02_flow/2.3_release_branch.md)";
  const text = "拣选（cherry-pick，见 " + link + "）精准重建。";
  const labelEnd = text.indexOf("]("), linkEnd = text.indexOf("）");
  const page = await startPage(browser, text, { caret: labelEnd, focus: true });
  const caret = () => page.evaluate(() => mdpressEditor.snapshot().caret);
  await page.keyboard.press("ArrowRight");
  assert.equal(await caret(), linkEnd + 1, "right at the visible label end crosses into prose, not the URL");
  await page.keyboard.press("ArrowLeft");
  assert.equal(await caret(), linkEnd, "the position immediately after the link is still available");
  await page.keyboard.press("ArrowLeft");
  assert.equal(await caret(), labelEnd - 1, "left across the link boundary moves into the visible label");

  const urlCaret = labelEnd + 5;
  await page.evaluate(({ text, urlCaret }) => mdpressEditor.open(text, { caret: urlCaret, focus: true }), { text, urlCaret });
  await page.keyboard.press("ArrowRight");
  assert.equal(await caret(), urlCaret + 1, "a caret placed in the link source can still edit its URL");
  assert.equal(await page.evaluate(() => mdpressEditor.snapshot().text), text);
  await page.evaluate(({ text, labelEnd }) =>
    mdpressEditor.open(text, { caret: labelEnd, focus: true, sourceMode: true }), { text, labelEnd });
  await page.keyboard.press("ArrowRight");
  assert.equal(await caret(), labelEnd + 1, "source mode retains ordinary character navigation");

  const lineEnd = text.slice(0, linkEnd) + "\n下一段。";
  await page.evaluate(({ lineEnd, labelEnd }) => mdpressEditor.open(lineEnd, { caret: labelEnd, focus: true }), { lineEnd, labelEnd });
  await page.keyboard.press("ArrowRight");
  assert.equal(await caret(), linkEnd, "the first arrow reaches a link at the end of the line");
  await page.keyboard.press("ArrowRight");
  assert.equal(await caret(), linkEnd + 1, "the next arrow can reach the following line");

  // Inline editing in the book view uses the same projection, with the
  // destination long enough to wrap on a narrow reader.
  const passage = await browser.newPage({ viewport: { width: 440, height: 300 } });
  await passage.goto(target);
  await passage.evaluate(({ text, labelEnd }) => {
    const parent = document.createElement("div");
    parent.style.cssText = "width:360px;font:23px/1.75 -apple-system";
    document.body.replaceChildren(parent);
    window.passage = window.__mdpressCreatePassageEditor(parent, text, { caret: labelEnd, label: "Passage",
      compactSoftBreaks: true, onChange() {}, onKeyDown() { return false; } });
    window.passage.focus();
  }, { text, labelEnd });
  await passage.keyboard.press("ArrowRight");
  const beforeCaret = await passage.evaluate(() => {
    const selection = window.getSelection(), range = document.createRange();
    range.selectNodeContents(document.querySelector(".cm-content"));
    range.setEnd(selection.focusNode, selection.focusOffset);
    return range.toString();
  });
  assert.match(beforeCaret, /2\.3 节）$/, "rendered caret has crossed the next visible character");
  assert.equal(await passage.evaluate(() => window.passage.value()), text);
  await passage.close();
  await page.close();
  console.log("WebKit link-boundary arrow checks passed.");
}

// Headings are taller than body lines, so every line below one sits lower on
// screen than a body-line estimate puts it. A click past a line's end must
// land at that line's end, past any folded closing mark.
async function testLineEndClicks(browser) {
  const text = ["# 标题", "", "## 小标题", "", "第一段 with **粗体**", "", "- 列表项 **一**", "", "最后一段。"].join("\n");
  const page = await startPage(browser, text);
  const caret = () => page.evaluate(() => {
    const { text, caret } = mdpressEditor.snapshot();
    const before = text.slice(0, caret).split("\n");
    return [before.length - 1, before.at(-1).length];
  });
  const clickPastEnd = async (row, dx = 40) => {
    const point = await page.locator(".cm-line").nth(row).evaluate((line, dx) => {
      const range = document.createRange();
      range.selectNodeContents(line);
      const last = [...range.getClientRects()].at(-1);
      return { x: last.right + dx, y: (last.top + last.bottom) / 2 };
    }, dx);
    await page.mouse.click(point.x, point.y);
    await page.waitForFunction(() => document.activeElement?.matches(".cm-content"));
  };
  for (const [row, length] of [[4, 15], [6, 11], [8, 5], [4, 15], [6, 11]]) {
    await clickPastEnd(row);
    assert.deepEqual(await caret(), [row, length]);
  }
  // From a line's end, a click inside the line still moves the caret there.
  await clickPastEnd(8, -30);
  const [row, column] = await caret();
  assert.equal(row, 8);
  assert.ok(column > 0 && column < 5, String(column));
  await page.close();
  console.log("WebKit line-end click checks passed.");
}

// Chinese has no spaces between words. A double click selects the word under
// the pointer, not everything up to the next punctuation mark. The words here
// are ones every browser's dictionary agrees on.
async function testDoubleClicks(browser) {
  const text = "发布工程师交付的产品是流程与工具，使用Lantern的时候 plain snake_case words。";
  const page = await startPage(browser, text);
  const pointOf = word => page.evaluate(word => {
    const walker = document.createTreeWalker(document.querySelector(".cm-content"), NodeFilter.SHOW_TEXT);
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
      const index = node.data.indexOf(word);
      if (index < 0) continue;
      const range = document.createRange();
      range.setStart(node, index);
      range.setEnd(node, index + 1);
      const rect = range.getBoundingClientRect();
      return { x: rect.left + rect.width * .7, y: rect.top + rect.height / 2 };
    }
    return null;
  }, word);
  const selected = () => page.evaluate(() => mdpressEditor.snapshot().selection?.text);
  for (const word of ["发布", "产品", "流程", "工具", "Lantern", "时候", "plain", "snake_case"]) {
    const { x, y } = await pointOf(word);
    await page.mouse.dblclick(x, y);
    assert.equal(await selected(), word);
  }
  // Dragging on from the second press adds whole words, either way.
  for (const [from, to, want] of [["交付", "产品", "交付的产品"], ["产品", "交付", "交付的产品"]]) {
    const start = await pointOf(from), end = await pointOf(to);
    await page.mouse.click(start.x, start.y);
    await page.mouse.down({ clickCount: 2 });
    await page.mouse.move(end.x, end.y, { steps: 4 });
    await page.mouse.up({ clickCount: 2 });
    assert.equal(await selected(), want);
  }
  await page.close();
  console.log("WebKit double-click checks passed.");
}

// With the caret on a heading its marks open dimmed. The chevron beside it
// folds the section as far as the next heading of its level, leaving the
// Markdown as it was, and an outline jump into the section opens it again.
async function testHeadingFolds(browser) {
  const text = ["# 篇", "", "## 推理如何演化为思考", "", "要让推理 **发生** 质变。", "", "### 细节", "", "更多内容。", "",
    "## 下一节", "", "其他内容。"].join("\n");
  const page = await startPage(browser, text, { language: "zh-Hans", outline: true });
  const heading = page.locator(".cm-line.md-h2").first();
  await heading.click({ position: { x: 300, y: 10 } });
  assert.equal(await heading.locator(".md-syntax").innerText(), "##");
  await page.locator(".md-strong").click();
  assert.deepEqual(await page.locator(".md-strong .md-syntax").allInnerTexts(), ["**", "**"]);

  const chevron = heading.locator(".md-fold");
  assert.equal(await chevron.getAttribute("aria-label"), "折叠本节");
  const caretBeforeFold = await page.evaluate(() => {
    mdpressEditor.reveal({ location: 2, length: 0 });
    return mdpressEditor.snapshot().caret;
  });
  await chevron.click();
  await page.waitForSelector(".md-fold-placeholder");
  assert.equal(await page.evaluate(() => mdpressEditor.snapshot().caret), caretBeforeFold);
  // The same control accepts keyboard input and keeps focus after expanding.
  await chevron.focus();
  await page.keyboard.press("Enter");
  await page.waitForFunction(() => !document.querySelector(".md-fold-placeholder"));
  await page.waitForFunction(() => document.activeElement?.matches(".md-fold[aria-expanded='true']"));
  await page.keyboard.press("Space");
  await page.waitForSelector(".md-fold-placeholder");
  const visible = await page.locator(".cm-content").innerText();
  assert.ok(!visible.includes("细节") && !visible.includes("更多内容") && visible.includes("下一节"), visible);
  assert.equal(await page.evaluate(() => mdpressEditor.snapshot().text), text);
  assert.equal(await page.locator(".md-fold-closed").getAttribute("aria-expanded"), "false");

  const outline = await page.evaluate(() => events.findLast(event => event.type === "outline"));
  const hidden = outline.headings.find(heading => heading.title === "细节");
  assert.equal(await page.evaluate(({ offset, version }) => mdpressEditor.revealHeading(offset, version),
    { offset: hidden.offset, version: outline.version }), true);
  await page.waitForFunction(() => document.querySelector(".cm-content").innerText.includes("细节"));
  assert.equal(await page.locator(".md-fold-placeholder").count(), 0);

  // Source mode shows every line, folded or not.
  await page.locator(".cm-line.md-h2 .md-fold").first().click();
  await page.waitForSelector(".md-fold-placeholder");
  await page.evaluate(() => mdpressEditor.setSourceMode(true));
  assert.ok((await page.locator(".cm-content").innerText()).includes("更多内容"));
  assert.equal(await page.locator(".md-fold").count(), 0);
  await page.close();
  console.log("WebKit heading fold checks passed.");
}

// An alert is drawn as on the page, and a click in it moves nothing.
async function testAlerts(browser) {
  const text = ["开头一段。", "", "> [!NOTE]", "> 补充信息。", "", "> [!tip] 个人**思考**", "> 一段正文。", "> " + fence, "> code", "> " + fence, "",
    "> [!WARNING] 只有一行。", "", "> 普通引用。", "", "> [!TIP](next.md) 链接。", ""].join("\n");
  const page = await startPage(browser, text, { language: "zh-Hans", appearance: "light" });
  const alerts = page.locator(".md-alert-first");
  assert.deepEqual(await alerts.allInnerTexts(), ["说明", "个人思考", "警告\n只有一行。"]);
  assert.equal(await page.locator(".md-alert").count(), 8);
  assert.equal(await page.locator(".md-alert.md-code-line").nth(1).innerText(), "code");
  assert.equal(await page.locator(".md-alert-icon").count(), 3);
  assert.equal(await alerts.first().locator(".md-alert-title").evaluate(title => getComputedStyle(title).color), "rgb(8, 91, 189)");

  const places = () => page.evaluate(() => Array.from(document.querySelectorAll(".cm-line"), line => {
    const walker = document.createTreeWalker(line, NodeFilter.SHOW_TEXT);
    let node = walker.nextNode();
    while (node?.parentElement.closest(".md-syntax")) node = walker.nextNode();
    const range = document.createRange();
    if (node) range.selectNodeContents(node);
    return [line.getBoundingClientRect().top, node ? range.getBoundingClientRect().left : 0].map(Math.round);
  }));
  const before = await places();
  for (const words of ["补充信息", "一段正文", "只有一行"]) {
    await page.locator(".cm-line").filter({ hasText: words }).click({ position: { x: 60, y: 12 } });
    await page.waitForFunction(words => Array.from(document.querySelectorAll(".md-alert-mark"),
      mark => mark.closest(".cm-line").textContent).some(line => line.includes(words)), words);
    assert.deepEqual(await places(), before, words);
  }
  // On the marker's line, the marker opens beside its icon.
  await page.locator(".cm-line").filter({ hasText: "个人" }).click({ position: { x: 60, y: 24 } });
  await page.waitForFunction(() => document.querySelector(".cm-content").innerText.includes("[!tip]"));
  assert.equal(await page.locator(".md-alert-icon").count(), 3);
  assert.equal(await page.evaluate(() => mdpressEditor.snapshot().text), text);

  // Written from nothing: the line is the title as soon as there is a line below.
  await page.evaluate(() => mdpressEditor.open("", { language: "zh-Hans" }));
  await page.locator(".cm-line").first().click();
  await page.keyboard.type("> [!TIP] ");
  await page.keyboard.insertText("想法");
  assert.equal(await page.locator(".md-alert-above").innerText(), "提示");
  await page.keyboard.press("Enter");
  assert.equal(await page.locator(".md-alert-above").count(), 0);
  await page.keyboard.insertText("正文");
  assert.equal(await page.evaluate(() => mdpressEditor.snapshot().text), "> [!TIP] 想法\n> 正文");
  assert.deepEqual(await page.locator(".md-alert").allInnerTexts(), ["想法", "> 正文"]);

  // Titles follow the language of the text, not of the app.
  await page.evaluate(() => mdpressEditor.open("Some English prose.\n\n> [!NOTE]\n> Text.", { language: "zh-Hans" }));
  assert.equal(await page.locator(".md-alert-first").innerText(), "Note");
  await page.close();
  console.log("WebKit alert checks passed.");
}

// A Mermaid fence shows its diagram. With the caret in the fence its code
// shows too, and the diagram below it is drawn again as the code changes; a
// diagram Mermaid rejects keeps the last drawing and says why.
async function testMermaid(browser) {
  const page = await browser.newPage({ viewport: { width: 1000, height: 800 } });
  await page.addInitScript(() => {
    window.webkit = { messageHandlers: { mdpressEditor: { postMessage() {} } } };
    // The app ships Mermaid beside the editor; here it comes from the CLI's copy.
    window.__mdpressLoadMermaid = () => new Promise(resolve => {
      const script = document.createElement("script");
      script.src = "../../../internal/mermaid/assets/mermaid.min.js";
      script.onload = script.onerror = resolve;
      document.head.append(script);
    });
  });
  await page.goto(target);
  const text = ["前文。", "", fence + "mermaid", "flowchart TD", "  A[开始] --> B[结束]", fence, "", "后文。"].join("\n");
  await page.evaluate(text => mdpressEditor.open(text, { label: "Test Markdown" }), text);
  const drawn = page.locator(".md-block-mermaid:not(.md-mermaid-live) svg");
  await drawn.waitFor({ timeout: 15000 });
  assert.match(await drawn.textContent(), /开始[\s\S]*结束/);
  assert.equal(await page.locator(".md-code-line").count(), 0);

  await page.locator(".md-block-mermaid").click();
  await page.locator(".md-mermaid-live svg").waitFor();
  assert.equal(await page.locator(".md-code-line").count(), 4);
  assert.equal(await page.evaluate(() => mdpressEditor.snapshot().caret), text.indexOf("flowchart"));
  await page.keyboard.press("End");
  await page.keyboard.type("\n  B --> C[新节点]");
  await page.waitForFunction(() => document.querySelector(".md-mermaid-live svg")?.textContent.includes("新节点"));

  await page.keyboard.type(" [[[");
  await page.locator(".md-mermaid-error").waitFor();
  assert.ok((await page.locator(".md-mermaid-live svg").textContent()).includes("新节点"));
  for (let i = 0; i < 4; i++) await page.keyboard.press("Backspace");
  await page.waitForFunction(() => !document.querySelector(".md-mermaid-error"));

  await page.locator(".cm-line").filter({ hasText: "后文" }).click();
  await page.waitForFunction(() => !document.querySelector(".md-mermaid-live"));
  assert.match(await drawn.textContent(), /新节点/);
  assert.equal(await page.locator(".md-code-line").count(), 0);
  await page.close();
  console.log("WebKit Mermaid checks passed.");
}

async function testVim(browser) {
  const long = "长段落 " + "word ".repeat(120).trim();
  const text = ["第一行", "**粗体** 和 [链接](next.md) 后文", long, "末行"].join("\n");
  const page = await startPage(browser, text, { vim: true, sourceMode: true });
  const status = page.locator(".cm-vim-panel");
  const caret = () => page.evaluate(() => mdpressEditor.snapshot().caret);
  const content = () => page.evaluate(() => mdpressEditor.snapshot().text);
  const lastMode = () => page.evaluate(() => events.findLast(event => event.type === "vimMode"));
  const focused = () => page.evaluate(() => document.activeElement?.matches(".cm-content") === true);

  await page.evaluate(() => mdpressEditor.focus());
  assert.match(await status.innerText(), /--NORMAL--/);
  assert.deepEqual(await lastMode(), { type: "vimMode", mode: "normal", focused: true });

  // Commands, undo and the mode line.
  await page.keyboard.type("dd");
  assert.equal(await content(), text.split("\n").slice(1).join("\n"));
  await page.keyboard.press("u");
  assert.equal(await content(), text);
  await page.keyboard.press("i");
  assert.match(await status.innerText(), /--INSERT--/);
  assert.deepEqual(await lastMode(), { type: "vimMode", mode: "insert", focused: true });
  await page.keyboard.type("新");
  assert.equal(await content(), "新" + text);

  // Escape returns to Normal mode and, pressed again, keeps the editor.
  await page.keyboard.press("Escape");
  assert.match(await status.innerText(), /--NORMAL--/);
  assert.equal((await lastMode()).mode, "normal");
  await page.keyboard.press("Escape");
  assert.equal(await focused(), true);

  // :w saves, as ⌘S does.
  await page.keyboard.type(":w");
  await page.keyboard.press("Enter");
  assert.equal(await page.evaluate(() => events.findLast(event => event.type === "save")?.text), "新" + text);
  assert.equal(await focused(), true);

  // j moves a row on screen within a wrapped paragraph; dj still takes lines.
  await page.keyboard.type("jj");
  const paragraph = text.indexOf(long) + 1;
  const start = await caret();
  assert.ok(start >= paragraph && start < paragraph + 20, `j should reach the paragraph, got ${start}`);
  await page.keyboard.press("j");
  const below = await caret();
  assert.ok(below > start + 20 && below < paragraph + long.length, `j should stay in the paragraph, got ${below}`);
  await page.keyboard.press("k");
  assert.equal(await caret(), start);
  await page.keyboard.type("kdj");
  assert.equal(await content(), ["新第一行", "末行"].join("\n"));
  await page.keyboard.press("u");
  assert.equal(await content(), "新" + text);

  // Find keeps its own keys.
  await page.keyboard.press("Meta+f");
  const find = page.getByRole("textbox", { name: "Find", exact: true });
  await find.pressSequentially("jj");
  assert.equal(await find.inputValue(), "jj");
  await page.keyboard.press("Escape");

  // In live preview, l never steps through folded syntax unseen: each press
  // moves the block caret on screen.
  await page.evaluate(() => mdpressEditor.setSourceMode(false));
  await page.locator(".cm-line").filter({ hasText: "后文" }).click({ position: { x: 4, y: 10 } });
  await page.keyboard.press("0");
  const line = text.indexOf("**粗体**") + 1;
  assert.equal(await caret(), line);
  let previous = await page.locator(".cm-fat-cursor").boundingBox();
  for (let step = 1; step <= 18; step++) {
    await page.keyboard.press("l");
    assert.equal(await caret(), line + step);
    const box = await page.locator(".cm-fat-cursor").boundingBox();
    assert.ok(box && (box.x !== previous.x || box.y !== previous.y), `l press ${step} left the caret in place`);
    previous = box;
  }

  // Turned off, the editor is as before: Escape leaves it.
  assert.equal(await page.evaluate(() => mdpressEditor.setVim(false)), true);
  assert.equal(await status.count(), 0);
  assert.deepEqual(await lastMode(), { type: "vimMode", mode: null, focused: false });
  await page.keyboard.type("x");
  assert.ok((await content()).includes("x"));
  await page.keyboard.press("Escape");
  assert.equal(await focused(), false);
  await page.close();
  console.log("WebKit Vim checks passed.");
}

// A table's rows are split into cells and joined again without a loss, and a
// change to a cell, row or column leaves the rest of the source as it was.
function testCells() {
  const change = (markdown, edit) => {
    const table = cells.parseTable(markdown);
    edit(table);
    return cells.writeTable(table);
  };
  const tables = [
    "| a | b |\n| --- | --- |\n| 1 | 2 |",
    "a | b\n--- | :-:\n1 | `x \\| y` \\| z",
    "|a|b|\n|---|---|\n|1|",
    "|  名称 | 说明   |\n|:----|----:|\n| 甲   | 乙 | 丙 |  ",
  ];
  for (const markdown of tables) assert.equal(change(markdown, () => {}), markdown);
  assert.equal(cells.parseTable("no table"), null);

  for (const text of ["a|b", "第一行\n第二行", "`a|b` c"]) assert.equal(cells.readCell(cells.writeCell(text)), text);
  assert.equal(cells.writeCell("a|b\nc"), "a\\|b<br>c");

  assert.equal(change(tables[0], table => cells.setCell(table, 1, 1, "长一点")), "| a | b |\n| --- | --- |\n| 1 | 长一点 |");
  assert.equal(change(tables[2], table => cells.setCell(table, 1, 1, "2")), "|a|b|\n|---|---|\n|1|2|");
  // A column that lines up keeps its width while there is room.
  const aligned = "| name  | n   |\n| ----- | --- |\n| alpha | 1   |";
  assert.equal(change(aligned, table => cells.setCell(table, 1, 1, "12")), aligned.replace("1   |", "12  |"));
  assert.equal(change(tables[0], table => cells.moveColumn(table, 0, 1)), "| b | a |\n| --- | --- |\n| 2 | 1 |");
  assert.equal(change(tables[0], table => cells.removeColumn(table, 0)), "| b |\n| --- |\n| 2 |");
  assert.equal(change(tables[0], table => cells.insertRow(table, 1)), "| a | b |\n| --- | --- |\n|  |  |\n| 1 | 2 |");
  assert.equal(change(tables[0], table => cells.alignColumn(table, 1, "right")), "| a | b |\n| --- | --: |\n| 1 | 2 |");

  // A spreadsheet quotes a cell of several lines.
  const clipboard = text => ({ getData: type => type === "text/plain" ? text : "", types: ["text/plain"] });
  assert.equal(cells.readCells(clipboard("one line, no cells")), null);
  assert.equal(cells.readCells(clipboard('a\t"b\nc"\n1\t2\n')).length, 2);
  console.log("Table cell checks passed.");
}

function testDifferences() {
  const apply = (text, changes) => changes.reduceRight((text, { from, to, insert }) => text.slice(0, from) + insert + text.slice(to), text);
  const texts = ["", "a", "a\n", "a\nb\nc", "a\nc", "a\nb2\nc", "\na\nb\nc\n", "c\nb\na", "x\na\nb\nc\ny", "a\nb\nb\nb\nc", "表😀情\nb", "表😁情\nb", "表😀😀情", "\n\n", "\n\n\n"];
  for (const before of texts) {
    for (const after of texts) {
      const changes = differences(before, after);
      assert.equal(apply(before, changes), after, JSON.stringify([before, after, changes]));
      changes.forEach(({ from, to }, index) => assert.ok(from <= to && (!index || from >= changes[index - 1].to)));
      for (const { from, to, insert } of changes) assert.ok((before.slice(from, to) + insert).isWellFormed());
    }
  }
  assert.deepEqual(differences("one\ntwo\nthree\nfour", "one\n2\nthree\nfour!"),
    [{ from: 4, to: 7, insert: "2" }, { from: 18, to: 18, insert: "!" }]);
  // In a long text, too, only what differs changes, blank lines and all.
  const long = Array.from({ length: 5000 }, (_, index) => index % 2 ? "" : `Line ${index}`);
  const edited = long.with(4, "first").toSpliced(3000, 0, "between", "").with(4900, "last");
  const far = differences(long.join("\n"), edited.join("\n"));
  assert.equal(apply(long.join("\n"), far), edited.join("\n"));
  assert.ok(far.length === 3 && far.every(({ from, to }) => to - from < 20), JSON.stringify(far));
  const unlike = [long.map(() => "a").join("\n"), long.map(() => "b").join("\n")];
  assert.equal(apply(unlike[0], differences(...unlike)), unlike[1]);
  console.log("Text difference checks passed.");
}

// Another program saves the open file. The editor changes only what differs:
// the caret, a folded section, the place on screen and Undo are as before.
async function testOutsideChange(browser) {
  const lines = Array.from({ length: 80 }, (_, index) => `Paragraph ${index} of the note.\n`);
  const text = "# Note\n\n" + lines.join("\n") + "\n## Folded\n\nHidden.\n\n## Last\n\nEnd.\n";
  const page = await startPage(browser, text, { outline: true });
  await page.emulateMedia({ reducedMotion: "no-preference" });
  const caret = text.indexOf("40 of");
  await page.evaluate(caret => { mdpressEditor.focus(); mdpressEditor.reveal({ location: caret, length: 0 }); }, caret);
  await page.keyboard.type("X");
  const typed = await page.evaluate(() => mdpressEditor.snapshot().text);
  const watch = () => page.evaluate(() => {
    window.fading = [];
    new MutationObserver(records => records.forEach(record => record.addedNodes.forEach(node => {
      if (node.classList?.contains("md-leaving")) window.fading.push(Array.from(node.querySelectorAll(".cm-line"), line => [line.textContent, line.getBoundingClientRect().top]));
    }))).observe(document.getElementById("editor"), { childList: true });
  });
  await watch();
  const top = () => page.evaluate(() => Array.from(document.querySelectorAll(".cm-line")).find(line => line.textContent.includes("X40 of")).getBoundingClientRect().top);
  await page.waitForTimeout(200);
  const place = await top();
  const next = await page.evaluate(() => Array.from(document.querySelectorAll(".cm-line")).find(line => line.textContent.includes("41 of")).getBoundingClientRect().top);
  const outside = typed.replace("Paragraph 3 of the note.", "Paragraph 3 rewritten.\n\nAdded above.\n\nAnd more.").replace("Paragraph 41 of", "Reworded 41 of");
  assert.equal(await page.evaluate(([a, b]) => mdpressEditor.reload(a, b), [typed, outside]), true);
  await page.waitForFunction(() => fading.length === 1);
  // The old words fade out right where they were.
  const [[words, at], ...others] = await page.evaluate(() => fading[0]);
  assert.equal(words, "Paragraph 41 of the note.");
  assert.equal(others.length, 0);
  assert.ok(Math.abs(at - next) <= 1, `the old words are at ${at}, not ${next}`);
  assert.ok(Math.abs(await top() - place) <= 1, `the place on screen moved from ${place} to ${await top()}`);
  const after = await page.evaluate(() => ({ ...mdpressEditor.snapshot(), focused: document.activeElement.matches(".cm-content"),
    types: events.map(event => event.type), edits: events.findLast(event => event.type === "reload").edits }));
  assert.equal(after.text, outside);
  assert.equal(after.caret, outside.indexOf("X40 of") + 1);
  assert.ok(after.focused);
  assert.equal(after.types.filter(type => type === "change").length, 1);
  assert.equal(after.edits.length, 3);
  await page.waitForFunction(() => !document.querySelector(".md-leaving"));

  // A text that has moved on is left alone, and Undo takes back only the X.
  assert.equal(await page.evaluate(text => mdpressEditor.reload(text, "gone"), typed), false);
  await page.evaluate(() => mdpressEditor.editHistory("undo"));
  assert.equal(await page.evaluate(() => mdpressEditor.snapshot().text), outside.replace("X40", "40"));

  // A line added in sight fades in. The line being written stays where it is,
  // and what makes room glides there without growing pale.
  const spots = () => page.evaluate(() => Object.fromEntries(Array.from(document.querySelectorAll("#editor .cm-line"),
    line => [line.textContent, line.getBoundingClientRect().top])));
  const settled = await page.evaluate(() => mdpressEditor.snapshot().text);
  const old = await spots();
  await page.evaluate(() => {
    window.moving = [];
    const animate = Element.prototype.animate;
    Element.prototype.animate = function (frames, timing) {
      moving.push([this.textContent, frames[0]]);
      return animate.call(this, frames, timing);
    };
  });
  const roomier = settled.replace("Paragraph 39 of", "Put in between.\n\nParagraph 39 of");
  assert.equal(await page.evaluate(([a, b]) => mdpressEditor.reload(a, b), [settled, roomier]), true);
  await page.waitForFunction(() => moving.length);
  const moving = await page.evaluate(() => moving);
  await page.waitForTimeout(300);
  const spot = await spots();
  assert.ok(Math.abs(spot["Paragraph 40 of the note."] - old["Paragraph 40 of the note."]) <= 1, "the line being written stays");
  assert.ok(Math.abs(spot["Paragraph 39 of the note."] - old["Paragraph 39 of the note."]) <= 1);
  const glide = moving.find(([text]) => text === "Paragraph 38 of the note.")?.[1].translate;
  const by = old["Paragraph 38 of the note."] - spot["Paragraph 38 of the note."];
  assert.ok(by > 10 && Math.abs(parseFloat(glide?.split(" ")[1]) - by) <= 1, `line 38 glides ${glide}, not ${by}`);
  assert.deepEqual(moving.filter(([text, frame]) => text && "opacity" in frame).map(([text]) => text), ["Put in between."]);

  // A folded section stays folded.
  await page.evaluate(at => mdpressEditor.reveal({ location: at, length: 0 }), roomier.indexOf("End."));
  const heading = page.locator(".cm-line.md-h2").filter({ hasText: "Folded" });
  await heading.hover();
  await heading.locator(".md-fold").click();
  await page.waitForSelector(".md-fold-placeholder");
  const now = await page.evaluate(() => mdpressEditor.snapshot().text);
  await page.evaluate(([a, b]) => mdpressEditor.reload(a, b), [now, now.replace("End.", "The end.")]);
  assert.equal(await page.locator(".md-fold-placeholder").count(), 1);

  await page.waitForFunction(() => fading.length === 2 && !document.querySelector(".md-leaving"));
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.evaluate(() => { fading.length = 0; });
  const last = await page.evaluate(() => mdpressEditor.snapshot().text);
  await page.evaluate(([a, b]) => mdpressEditor.reload(a, b), [last, last.replace("The end.", "Finished.")]);
  await page.waitForTimeout(100);
  assert.equal(await page.evaluate(() => fading.length), 0);
  await page.close();
  console.log("WebKit outside change checks passed.");
}

// A mark typed at the start of a passage stays in sight until the page shows
// the block it makes. One that made the block the page shows is folded.
async function testNewBlockMarks(browser) {
  const page = await startPage(browser, "正文");
  const shown = (tag, markdown, caret, typed) => page.evaluate(([tag, markdown, caret, typed]) => {
    const block = document.body.appendChild(document.createElement(tag));
    const parent = block.appendChild(document.createElement("p"));
    const passage = window.__mdpressCreatePassageEditor(parent, markdown, {
      caret, label: "Passage", compactSoftBreaks: true, paragraphBreaks: tag === "div", onChange() {}, onKeyDown: () => false,
    });
    passage.focus();
    passage.insertText(typed);
    const text = passage.element.innerText;
    passage.destroy();
    block.remove();
    return text;
  }, [tag, markdown, caret, typed]);
  for (const typed of [">", "> ", "- ", "1. ", "# ", "> [!NOTE] "]) {
    assert.equal(await shown("div", "段落", 0, typed), typed + "段落");
  }
  assert.equal(await shown("blockquote", "> 段落", 2, "[!NOTE] "), "[!NOTE] 段落");
  assert.equal(await shown("blockquote", "> 段落", 4, "字"), "段落字");
  await page.close();
  console.log("WebKit new block mark checks passed.");
}

testCells();
testDifferences();
await (process.env.MDPRESS_TEST_IME ? testIME() : testWebKit());
