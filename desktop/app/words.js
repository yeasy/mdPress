// Count Chinese characters and kana one by one and other scripts by word, as
// word processors do. Punctuation, Markdown marks and link targets are left out.
const wordPattern = /[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}]|(?:(?![\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}])[\p{L}\p{M}\p{N}])+(?:['’](?=\p{L})(?:(?![\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}])[\p{L}\p{M}\p{N}])+)*/gu;
function countWords(text) {
  text = text.replace(/\]\([^()\n]*\)/g, '] ');
  let count = 0;
  wordPattern.lastIndex = 0;
  while (wordPattern.test(text)) count++;
  return count;
}
if (typeof module !== 'undefined') module.exports = { countWords };
