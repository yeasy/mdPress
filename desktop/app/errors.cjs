'use strict';

// Say what happened and what to do next, in the language of the window. System
// errors carry codes and paths, and the library and engine write English.
const codes = {
  CONFLICT: ['This file changed on disk. Use Save as to keep your edits in a new file.',
    '文件已在其他地方修改。请用「另存为」把当前修改保存到新文件。'],
  EEXIST: ['Choose a new name. The existing file was left untouched.', '文件已存在，请换一个名称。原文件已保留。'],
  ENOENT: ['This file or folder is no longer there. It may have been moved or renamed.',
    '找不到这个文件或文件夹，可能已被移动或改名。'],
  EACCES: ['mdPress does not have permission to use this file or folder.', '没有访问这个文件或文件夹的权限。'],
  ENOSPC: ['The disk is full. Free some space and try again.', '磁盘空间不足，请清理后重试。'],
  EROFS: ['This disk is read-only. Choose another place to save.', '这个磁盘是只读的，请换个位置保存。'],
  EBUSY: ['Another program is using this file. Close it there and try again.', '文件正被其他程序占用，请关闭后重试。'],
  ERR_ENCODING_INVALID_ENCODED_DATA: ['This file is not UTF-8 text. Convert it to UTF-8, then open it again.',
    '文件不是 UTF-8 编码，请转换编码后再打开。'],
};
codes.EPERM = codes.EACCES;

const messages = new Map([
  ['Choose a supported document or folder.', '不支持这种文件。请选择 Markdown、文本、PDF、EPUB、HTML、DOCX、RTF 文件，或一个文件夹。'],
  ['Choose an absolute, visible file or folder.', '不能打开隐藏文件，或名称含特殊字符的文件。'],
  ['Expected a regular file or folder, without symlinks.', '不能打开符号链接，请选择原文件或原文件夹。'],
  ['The file is too large to open.', '文件太大，无法打开。'],
  ['This file exceeds the editor size limit.', '文件超过 32 MB，编辑器无法保存。'],
  ['Expected a Markdown or text document of at most 32 MiB.', '只能保存 32 MB 以内的 Markdown 或文本文件。'],
  ['Choose a visible Markdown file of at most 32 MiB.', '只能保存 32 MB 以内的 Markdown 文件，文件名不能以点开头。'],
  ['Expected UTF-8 text.', '文件不是 UTF-8 文本，无法编辑。'],
  ['The folder changed. Reopen it.', '文件夹已被替换，请重新打开。'],
  ['Open a folder first.', '请先打开一个文件夹。'],
  ['Choose a file ending in .pdf.', '请选择以 .pdf 结尾的文件。'],
  ['Open a single language folder to export this book.', '请先打开一个语言版本的书稿文件夹，再导出。'],
  ['Could not confirm the selected chapters. Check the book configuration.', '无法确认要导出的章节，请检查书稿配置。'],
  ['Select a Markdown file to export.', '请选择要导出的 Markdown 文件。'],
  ['Unable to read the document.', '无法读取这份文档。'],
  ['Import HTML, EPUB or PDF files.', '只能导入 HTML、EPUB 或 PDF 文件。'],
  ['Enter a public web address.', '请输入公开网页的网址。'],
  ['Export canceled.', '已取消导出。'],
  ['The mdPress operation failed or was canceled.', '操作失败或已取消。'],
  ['Insert PNG, JPEG, GIF, WebP or AVIF images of at most 16 MB.', '请插入 16 MB 以内的 PNG、JPEG、GIF、WebP 或 AVIF 图片。'],
  ['Save the Markdown document first, so its images have a folder.', '请先保存 Markdown 文稿，图片会存放在文稿旁的 images 文件夹中。'],
]);

function explain(error, lang) {
  const pick = pair => pair[lang === 'zh' ? 1 : 0];
  if (Object.hasOwn(codes, error.code ?? '')) return pick(codes[error.code]);
  const message = String(error.message || error).replace(/^Error: /, '');
  if (lang !== 'zh') return message;
  if (message.includes('changed since review')) return '书稿或导出设置已更改。请重新检查导出范围。';
  const host = /could not find the server (\S+)\. /.exec(message)?.[1];
  if (host) return '找不到网站 ' + host + '，请检查网址和网络连接。';
  return messages.get(message) ?? message;
}

module.exports = { explain };
