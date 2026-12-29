# Search your book

On a published site, open **Search** or press ⌘K on Mac or Ctrl+K on Windows or Linux. Enter a word from the passage you want. Select a result to open the matching page or heading, or use the arrow keys and Enter. Press Escape to return to your page.

## Find a passage on a site

- Enter several words, such as `plugin hooks`, to find a title, chapter path, or passage containing all the words. They can appear apart. Use double quotes for an exact phrase, such as `"command line"` or `“数据库索引”`.
- An exact phrase can include bold text, links and words you have marked with a note. It stops at the end of the paragraph.
- To search mixed text, separate the terms, for example `API 文档`.
- For equally close matches, titles and chapter paths come first. A body match links to the section that contains it. When your words span multiple sections, the result links to the chapter. Copy the address after opening the result to share the link to that heading.
- If nothing matches, remove the quotes, use fewer words, or try a term the book is likely to use.

After opening a result, press `n` for the next match or `N` for the previous one. The highlighted words stay in view when you adjust the text size, resize the window or switch between one and two pages. Turn the page or scroll away to continue reading from a new position. Press Escape to clear the highlights.

## Search online or offline

Websites and single HTML files put an exact chapter title first. Check the outline path to tell identical titles apart. After opening a result, use the browser's Back button to return to the previous passage. A single HTML file retains your position when the tab reloads.

Both formats label approximate matches. Searching for `数据库索引` lists the full phrase first, followed by passages where the characters occur close together in order within a paragraph, such as `数据库的索引`. The excerpt and the page highlight the words actually found. Use double quotes to require a continuous phrase.

When entering a complete Chinese chapter title, you can use full-width or half-width commas and colons and omit spaces between Chinese characters and Latin letters or numbers. For example, `GitOps与部署:上线准备` finds `GitOps 与部署：上线准备`. These title rules leave punctuation in body text and code intact.

| What you are reading | How search works |
| --- | --- |
| Multi-page website (`site`) | The browser loads a search index when you first open Search. On a hosted site it reads `search-index.json`. When opened from disk, it loads `search-index.js`. Keep the exported folder together. |
| Single HTML file (`html`) | The search box looks for the text you type in the open document. Select a result to jump to the matching words. You can send just the HTML file. |
| PDF or EPUB | Use the Find or Search command in the PDF viewer or e-reader. |

If the index fails to load, close and reopen Search to try again. If the problem persists on a published site, open `search-index.json` next to the site's `index.html` to check that the host serves it. If search fails in a copy opened from disk, check for `search-index.js` in that folder. If either file is missing, rebuild with `mdpress build --format site` and copy the whole website.

## Help web search engines find a published site

The search box works as soon as you build the site. For a public website, you can also give web search engines a sitemap. Set the site's public URL in `book.yaml`, including any path prefix, and build the site again:

```yaml
output:
  site_url: "https://docs.example.com/handbook"
```

The generated folder now contains `sitemap.xml`. For this example its public address is `https://docs.example.com/handbook/sitemap.xml`.
