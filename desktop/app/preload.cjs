'use strict';
const { contextBridge, ipcRenderer, webUtils } = require('electron');

// The only absolute paths supplied by the page are native, OS-backed drops.
const call = async (method, ...args) => {
  const { value, error } = await ipcRenderer.invoke('desktop', method, ...args);
  if (error) throw new Error(error);
  return value;
};
const api = {};
for (const method of [
  'init', 'choose', 'pending', 'recent', 'forget', 'position', 'refresh', 'read', 'save', 'saveAs',
  'index', 'search', 'ask', 'import', 'plan', 'publish', 'reveal', 'openExport', 'link', 'unsaved', 'language',
  'home', 'blank', 'cancel', 'close', 'recents', 'draft', 'recover', 'forgetDraft', 'appearance', 'pasteImage',
]) api[method] = (...args) => call(method, ...args);
api.drop = file => call('drop', webUtils.getPathForFile(file));
api.dropImages = files => call('dropImages', Array.from(files, file => webUtils.getPathForFile(file)));
api.onAction = callback => ipcRenderer.on('action', (_, action) => callback(action));
contextBridge.exposeInMainWorld('desktop', api);
