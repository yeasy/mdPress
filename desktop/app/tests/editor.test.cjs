'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const test = require('node:test');
const vm = require('node:vm');

let formatMarkdown;
test.before(async () => {
  ({ formatMarkdown } = await import("../../macos/live-preview/format.js"));
});

// Exercise host-to-editor offsets without a browser or Electron install.
// The shared editor itself runs in the Live Preview browser tests.
function harness() {
  const host = { classList: { toggle() {} }, addEventListener() {} };
  const window = {};
  vm.runInNewContext(fs.readFileSync(path.join(__dirname, '../editor.js'), 'utf8'),
    { window, document: { getElementById: () => host } });
  const post = window.webkit.messageHandlers.mdpressEditor.postMessage;
  const state = { text: '', composing: false };
  function select(location, length = 0) {
    state.selection = length ? { location, length } : null;
    state.caret = location + length;
  }
  window.mdpressEditor = {
    open(value, options) {
      state.text = value.replace(/\r\n?/g, '\n');
      state.options = options;
      select(options.caret ?? 0);
      return true;
    },
    snapshot: () => state,
    captureViewport: () => state.viewport,
    restoreViewport: viewport => { state.viewport = viewport; },
    reveal(range) { select(range.location, range.length); return true; },
    format(kind) {
      const doc = {
        length: state.text.length,
        sliceString: (from, to) => state.text.slice(from, to),
        lineAt(pos) {
          const end = state.text.indexOf('\n', pos);
          return { from: pos ? state.text.lastIndexOf('\n', pos - 1) + 1 : 0, to: end < 0 ? state.text.length : end };
        },
      };
      return formatMarkdown(kind, doc, state.selection?.location ?? state.caret, state.caret,
        state.options.language === 'zh-Hans', (from, to, insert, offset, length) =>
          this.replaceRange({ location: from, length: to - from }, insert, { location: from + offset, length }));
    },
    replaceRange(range, insert, selection) {
      state.text = state.text.slice(0, range.location) + insert + state.text.slice(range.location + range.length);
      select(selection.location, selection.length);
      post({ type: 'change', composing: false });
      return true;
    },
  };
  return { api: window.editor, state, select, post };
}

test('reopening restores a source anchor independently of the typing position', () => {
  const { api, state, select } = harness();
  const text = '🌙\r\n标题\r\n\r\n段落';
  api.load({ text });
  state.viewport = { position: 3, offset: 27 };
  select(8);
  const position = api.position();
  api.load({ text: 'Another chapter' });
  state.viewport = null;
  api.load({ text, position });
  assert.equal(state.caret, 8);
  assert.deepEqual(state.viewport, { position: 3, offset: 27 });
  assert.equal(api.text(), text);
});

test('formatting preserves line endings, selection and Unicode offsets', () => {
  const { api, state, select } = harness();
  const changes = [];
  api.onChange = value => changes.push(value);
  api.load({ text: '🌙\r\n中文\r\n', language: 'zh', mode: 'source' });
  assert.equal(state.options.language, 'zh-Hans');
  assert.equal(state.options.sourceMode, true);
  assert.equal(api.goTo(2), true);
  assert.equal(state.caret, 3);
  assert.equal(api.goTo(4), false);
  select(state.caret, 2);
  api.format('bold');
  assert.equal(changes[0], '🌙\r\n**中文**\r\n');
  api.format('italic');
  assert.equal(api.text(), '🌙\r\n***中文***\r\n');
  api.format('italic');
  assert.equal(api.text(), '🌙\r\n**中文**\r\n');
  api.format('bold');
  assert.equal(api.text(), '🌙\r\n中文\r\n');
  api.format('link');
  assert.equal(state.text.slice(state.selection.location, state.caret), 'https://');
  assert.equal(api.text(), '🌙\r\n[中文](https://)\r\n');
});

test('line styles work at an empty first line and with multiline selections', () => {
  const { api, select } = harness();
  api.load({ text: '\nOne\nTwo\nThree' });
  api.format('h1');
  assert.equal(api.text(), '# \nOne\nTwo\nThree');
  api.format('h2');
  assert.equal(api.text(), '## \nOne\nTwo\nThree');
  select(4, 8);
  api.format('list');
  assert.equal(api.text(), '## \n- One\n- Two\nThree');
  api.format('list');
  api.format('quote');
  assert.equal(api.text(), '## \n> One\n> Two\nThree');
});

test('read-only documents cannot save or mutate, but still send outlines and links', () => {
  const { api, state, post } = harness();
  api.load({ text: 'Top\n\n# Example', readonly: true });
  assert.equal(state.options.readOnly, true);
  api.onChange = api.onSave = () => assert.fail('emitted a write event');
  post({ type: 'change' });
  post({ type: 'save' });
  assert.equal(api.format('undo'), false);
  assert.equal(api.format('italic'), false);
  let outline, link;
  api.onOutline = value => { outline = value; };
  api.onLink = value => { link = value; };
  post({ type: 'outline', headings: [{ title: 'Example', offset: 5, level: 1 }] });
  post({ type: 'link', target: 'chapter.md' });
  assert.deepEqual({ ...outline[0] }, { text: 'Example', line: 3, level: 1 });
  assert.equal(link, 'chapter.md');
});

test('composition only emits the committed value and never leaks into a new document', () => {
  const { api, state, post } = harness();
  const changes = [];
  api.onChange = value => changes.push(value);
  api.load({ text: '' });
  state.text = 'zhong';
  post({ type: 'change', composing: true });
  state.text = '中';
  post({ type: 'selection', composing: false });
  post({ type: 'change', composing: true });
  api.load({ text: 'other' });
  post({ type: 'selection', composing: false });
  assert.deepEqual(changes, ['中']);
});
