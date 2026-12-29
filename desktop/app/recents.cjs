'use strict';
const path = require('node:path');

// Save editor coordinates, never the selected text or the document snapshot.
function bookmark(revision, location) {
  if (typeof revision !== 'string' || !/^[a-f0-9]{64}$/.test(revision) || !location?.viewport) return;
  const { caret, viewport: { position, offset, edge } } = location;
  if (![caret, position].every(n => Number.isSafeInteger(n) && n >= 0) ||
      !Number.isFinite(offset) || offset < 0) return;
  const viewport = { position, offset };
  if (edge === 'top' || edge === 'bottom') viewport.edge = edge;
  return { revision, caret, viewport };
}

function readHistory(data) {
  if (!Array.isArray(data)) return [];
  const entries = [];
  for (const item of data) {
    // Older releases kept just the absolute file or folder name.
    const target = typeof item === 'string' ? item : item?.target;
    if (typeof target !== 'string' || !path.isAbsolute(target)) continue;
    const entry = { target };
    if (typeof item.file === 'string' && item.file) {
      entry.file = item.file;
      entry.position = bookmark(item.position?.revision, item.position);
    }
    entries.push(entry);
    if (entries.length === 8) break;
  }
  return entries;
}

function rememberProject(history, target, project) {
  const entry = history.find(item => item.target === target);
  const next = entry?.file && project.files.some(file => file.path === entry.file) ? entry : { target };
  if (next.file) project.selected = next.file;
  return [next, ...history.filter(item => item.target !== target)].slice(0, 8);
}

module.exports = { bookmark, readHistory, rememberProject };
