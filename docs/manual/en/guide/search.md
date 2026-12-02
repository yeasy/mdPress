# Search your book

On a published site, open **Search** or press ⌘K on Mac or Ctrl+K on Windows or Linux. Enter a word from the passage you want. Select a result to open the matching page or heading, or use the arrow keys and Enter. Press Escape to return to your page.

## Find a passage on a site

- Enter several words, such as `plugin hooks`, to find a title, chapter path, or passage containing all the words. They can appear apart. For an exact English phrase, use double quotes, as in `"command line"`.
- Use words in the language of the text. A Chinese query such as `数据库索引` can also match a passage containing all those characters in different positions. To search mixed text, separate the terms, for example `API 文档`.
- Results favor matching titles and chapter paths. For a match in the body, a section result takes you closer to the passage. Copy the address after opening the result to share the link to that heading.

## Search online or offline

| What you are reading | How search works |
| --- | --- |
| Multi-page website (`site`) | The browser loads a search index when you first open Search. On a hosted site it reads `search-index.json`. When opened from disk, it loads `search-index.js`. Keep the exported folder together. |
| Single HTML file (`html`) | The search box looks for the text you type in the open document. Results take you to the corresponding section. You can send just the HTML file. |
| PDF or EPUB | Use the Find or Search command in the PDF viewer or e-reader. |

If site search stops working after deployment, open `search-index.json` next to the site's `index.html` to check that the host serves it. If search fails in a copy opened from disk, check for `search-index.js` in that folder. If either file is missing, rebuild with `mdpress build --format site` and copy the whole website.

## Help web search engines find a published site

The search box works as soon as you build the site. For a public website, you can also give web search engines a sitemap. Set the site's public URL in `book.yaml`, including any path prefix, and build the site again:

```yaml
output:
  site_url: "https://docs.example.com/handbook"
```

The generated folder now contains `sitemap.xml`. For this example its public address is `https://docs.example.com/handbook/sitemap.xml`.
