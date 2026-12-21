'use strict';

// One recovery file per window session. Edits that never reached Save outlive
// a crash, a forced quit or a power cut, and wait on the start page until the
// writer restores or deletes them.
const fs = require('node:fs/promises');
const { randomUUID } = require('node:crypto');
const path = require('node:path');

const name = /^[0-9a-f-]{36}\.json$/;

class Drafts {
  #folder;
  #file = randomUUID() + '.json';
  #writes = Promise.resolve();

  constructor(folder) { this.#folder = folder; }

  // Keep writes in order, so a slow save of old text cannot replace newer
  // text or bring back a draft that was just cleared.
  #queue(task) {
    const result = this.#writes.then(task);
    this.#writes = result.catch(() => {});
    return result;
  }

  // draft is { target, path, text, version }. target and path are empty for a
  // note that was never saved.
  save(draft) {
    return this.#queue(async () => {
      await fs.mkdir(this.#folder, { recursive: true, mode: 0o700 });
      const file = path.join(this.#folder, this.#file);
      await fs.writeFile(file + '.tmp', JSON.stringify({ ...draft, time: Date.now() }), { mode: 0o600 });
      await fs.rename(file + '.tmp', file);
    });
  }

  clear() {
    return this.#queue(() => fs.rm(path.join(this.#folder, this.#file), { force: true }));
  }

  async #read(id) {
    if (!name.test(id)) throw new Error('Invalid draft.');
    const draft = JSON.parse(await fs.readFile(path.join(this.#folder, id), 'utf8'));
    if (typeof draft?.text !== 'string') throw new Error('Invalid draft.');
    return draft;
  }

  // Newest first. Only one app instance runs per profile, so every file but
  // this session's own was left behind by a session that has ended.
  async list() {
    let entries;
    try { entries = await fs.readdir(this.#folder); }
    catch { return []; }
    const drafts = [];
    for (const id of entries) {
      if (id === this.#file || !name.test(id)) continue;
      try {
        const { path: file, text, time } = await this.#read(id);
        const heading = text.split('\n').find(line => line.trim()) || '';
        drafts.push({ id, name: file ? path.posix.basename(file) : heading.replace(/^#+\s*/, '').trim().slice(0, 80), time });
      } catch { /* Leave an unreadable file for a newer version to handle. */ }
    }
    return drafts.sort((a, b) => b.time - a.time);
  }

  // The current session takes the file over: the text stays on disk until it
  // is saved or discarded in the editor.
  take(id) {
    return this.#queue(async () => {
      const draft = await this.#read(id);
      await fs.rename(path.join(this.#folder, id), path.join(this.#folder, this.#file));
      return draft;
    });
  }

  async remove(id) {
    if (!name.test(id)) throw new Error('Invalid draft.');
    await fs.rm(path.join(this.#folder, id), { force: true });
  }
}

module.exports = { Drafts };
