// Loaded when an author chooses to add a specific unlisted file.
export async function editOutline(row, action, file, source, t, onSaved) {
  if (row.querySelector('.publish-outline-form')) return;
  const form = document.createElement('form');
  form.className = 'publish-outline-form';
  form.innerHTML = '<p class="outline-destination"></p><fieldset hidden>' +
    '<label><span></span><input name="title" required></label>' +
    '<label><span></span><select name="position"></select></label>' +
    '<label hidden><span></span><select name="anchor"></select></label></fieldset>' +
    '<p role="status" class="outline-status"></p><div class="outline-actions">' +
    '<button type="submit" hidden></button><button type="button" class="outline-reload" hidden></button>' +
    '<button type="button" class="outline-cancel"></button></div>';
  row.append(form);
  action.hidden = true;
  action.disabled = false;
  const fieldset = form.querySelector('fieldset');
  const title = form.elements.title;
  const position = form.elements.position;
  const anchor = form.elements.anchor;
  const destination = form.querySelector('.outline-destination');
  const status = form.querySelector('.outline-status');
  const submit = form.querySelector('[type="submit"]');
  const reload = form.querySelector('.outline-reload');
  const cancel = form.querySelector('.outline-cancel');
  let outline;
  destination.textContent = t(`Chapter list: ${source}`, `写入目录文件：${source}`);
  title.previousElementSibling.textContent = t('Chapter title', '章节标题');
  position.previousElementSibling.textContent = t('Position', '插入位置');
  anchor.previousElementSibling.textContent = t('Chapter', '参照章节');
  for (const [value, text] of [
    ['end', t('End of the book', '全书末尾')], ['start', t('Start of the book', '全书开头')],
    ['before', t('Before a chapter', '在指定章节之前')], ['after', t('After a chapter', '在指定章节之后')],
    ['child', t('Last child of a chapter', '作为指定章节的最后一个子章节')]
  ]) position.add(new Option(text, value));
  function showAnchor() {
    anchor.parentElement.hidden = ['start', 'end'].includes(position.value);
  }
  position.addEventListener('change', showAnchor);
  submit.textContent = t('Add chapter', '确认加入');
  reload.textContent = t('Reload positions', '重新读取目录');
  cancel.textContent = t('Cancel', '取消');
  cancel.addEventListener('click', () => {
    form.remove();
    action.hidden = false;
    action.focus();
  });

  const headers = {'X-Mdpress-Editor': '1'};
  async function load() {
    const previous = anchor.value;
    fieldset.disabled = true;
    submit.disabled = true;
    reload.hidden = true;
    status.textContent = t('Reading the current outline…', '正在读取当前目录…');
    try {
      const response = await fetch('/__mdpress_outline', {headers, redirect: 'error', cache: 'no-store'});
      const data = await response.json();
      if (!response.ok) {
        if (response.status === 422) {
          status.textContent = t(`Edit ${source} manually, then run the check again. `, `请手动修改 ${source} 后重新检查。`) + data.error;
          return;
        }
        throw Error(data.error);
      }
      const candidate = (data.unlisted || []).find(entry => entry.file === file);
      if (!candidate) {
        status.textContent = t('This file is no longer an unlisted chapter. Check again.', '此文件已不在遗漏章节中，请重新检查。');
        return;
      }
      outline = data;
      destination.textContent = t(`Chapter list: ${data.source}`, `写入目录文件：${data.source}`);
      if (!title.value) title.value = candidate.title;
      anchor.replaceChildren();
      for (const chapter of data.chapters || []) {
        const label = (chapter.group ? chapter.group + ' / ' : '') + chapter.title + ' · ' + chapter.file;
        anchor.add(new Option('　'.repeat(Math.min(chapter.depth || 0, 12)) + label, chapter.file));
      }
      const oldAnchorExists = previous && Array.from(anchor.options).some(option => option.value === previous);
      if (oldAnchorExists) anchor.value = previous;
      if (!anchor.length || (previous && !oldAnchorExists) || (data.flatPagesOnly && position.value === 'child')) position.value = 'end';
      for (const option of position.options) {
        option.disabled = (!anchor.length && !['start', 'end'].includes(option.value)) || (data.flatPagesOnly && option.value === 'child');
      }
      showAnchor();
      fieldset.hidden = false;
      fieldset.disabled = false;
      submit.hidden = false;
      submit.disabled = false;
      status.textContent = previous && !oldAnchorExists ? t('The selected chapter moved. Review the new position.', '参照章节已变更，请重新确认位置。') : '';
      title.focus();
    } catch (err) {
      status.textContent = err.message || t('Could not read the outline.', '无法读取目录。');
      reload.hidden = false;
    }
  }
  reload.addEventListener('click', load);
  form.addEventListener('submit', async event => {
    event.preventDefault();
    if (!outline || submit.disabled) return;
    const chapter = {revision: outline.revision, file, title: title.value.trim()};
    if (!chapter.title) { title.focus(); return; }
    if (position.value === 'end') {
      chapter.atEnd = true;
      chapter.after = (outline.chapters || []).filter(entry => !entry.depth).at(-1)?.file || '';
    }
    if (position.value === 'before') chapter.before = anchor.value;
    if (position.value === 'after' || position.value === 'child') chapter.after = anchor.value;
    if (position.value === 'child') chapter.asChild = true;
    fieldset.disabled = submit.disabled = cancel.disabled = true;
    status.textContent = t('Saving the outline…', '正在保存目录…');
    try {
      const response = await fetch('/__mdpress_outline', {
        method: 'POST', redirect: 'error', headers: {...headers, 'Content-Type': 'application/json'}, body: JSON.stringify(chapter)
      });
      if (response.ok) {
        onSaved(file, outline.source, chapter.title);
        return;
      }
      const data = await response.json();
      if (response.status === 409) {
        status.textContent = t('The outline changed. Reload its positions and confirm your choice.', '目录已变更。请重新读取目录，核对位置后再保存。');
        reload.hidden = false;
        reload.focus();
        return;
      }
      status.textContent = data.error || t('Could not save the chapter.', '无法保存章节。');
      fieldset.disabled = submit.disabled = false;
    } catch (_) {
      status.textContent = t('Could not confirm the save. Reload the outline to check before retrying.', '无法确认是否已保存。请先重新读取目录，再决定是否重试。');
      reload.hidden = false;
    } finally {
      cancel.disabled = false;
    }
  });
  await load();
}
