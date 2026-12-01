# Search Functionality

mdPress includes built-in full-text search that works entirely in the browser without requiring a backend server. This guide explains how search works and how to use it effectively.

## How Search Works

Search runs entirely in the reader's browser; there is no server to deploy and no query ever leaves the page.

### The Site: `search-index.json`

A `site` build writes one `search-index.json` next to `index.html`. It holds two kinds of records:

- **One record per page**: the page title, its file name, its breadcrumb path (part and chapter titles), and the page's plain text. Code, markup and formulas are stripped first, so typeset math never pollutes results.
- **One record per heading**: the heading title and its anchor, plus a pointer (page number and character range) into its page's text instead of a second copy of that text. The browser expands these pointers when the index loads.

The pointer form keeps the file small: for this manual (about 30 pages and 550 headings) the index is about 240 KB, roughly 77 KB over the wire with the gzip compression every static host applies. Expect it to grow linearly with the amount of prose in the book.

The index is fetched the first time the reader opens the search panel, not on page load, and the browser caches it like any other static file.

### The Single-File HTML

The portable `html` output has no separate index: its search box scans the text of the document that is already open, and each hit links to the nearest heading above the match.

## Using the Search Feature

Users can access search in several ways depending on the output format.

### Opening the Search Panel

Press the keyboard shortcut to open the search panel:

- **Mac**: Cmd+K
- **Windows/Linux**: Ctrl+K

Alternatively, click the search button in the documentation interface (if visible).

### Performing a Search

1. Open the search panel with Cmd/Ctrl+K
2. Type your search query
3. Results appear in real-time as you type
4. Click a result to jump to that section
5. Press Escape to close the search panel

### Search Query Syntax

Basic search uses simple keyword matching:

```
api documentation
```

Searches for both "api" and "documentation" in order of relevance.

Multiple terms:
```
REST API authentication
```

Returns results containing all three terms, ranked by relevance.

Quoted phrases:
```
"authentication token"
```

Searches for the exact phrase "authentication token".

### Search Results

Results are displayed with:

- **Title**: Section or heading where the match occurs
- **Preview**: A snippet of text showing the match in context
- **Highlighting**: Search terms are highlighted in the preview
- **Score**: Relevance ranking (higher = better match)
- **Breadcrumb**: Chapter hierarchy showing where the result is located

## Search Result Highlighting

When you navigate to a search result, the page automatically:

1. Scrolls to the matching section
2. Highlights the search terms in the content
3. Updates the browser URL to point to the specific section
4. Updates the table of contents to show your current position

Highlighting is temporary and fades after you interact with the page.

## CJK Search Support

mdPress supports search in Chinese, Japanese, and Korean languages.

### CJK Tokenization

For CJK languages (Chinese, Japanese, Korean), mdPress uses specialized tokenization:

- Characters are indexed individually since these languages don't use spaces
- Each character can match independently
- Search results include all content containing the search characters
- Ranking accounts for character proximity and frequency

### Example CJK Searches

Chinese search:
```
API文档
```

Returns results containing "API" or "文档" (documentation).

Japanese search:
```
認証トークン
```

Returns results with matching characters.

Korean search:
```
인증 토큰
```

Returns results with matching characters and words.

### Mixed Language Search

Search across mixed language content:
```
API 文档 authentication
```

Finds results containing English and CJK terms.

## Search in Different Output Formats

### Site Format

Full search functionality with:
- Real-time search as you type
- Multiple result highlighting
- Full-featured search panel
- Keyboard shortcuts

### Single-File HTML

Search works identically to site format:
- Index is embedded in the HTML file
- No external requests needed
- Works offline completely
- All features available

### PDF Format

Search is provided by the PDF reader:
- Use your PDF viewer's search function (Cmd/Ctrl+F)
- No mdPress-specific search indexing
- Search capabilities depend on PDF viewer

### ePub Format

Search depends on the e-reader application:
- Use the e-reader's built-in search
- Quality depends on the device
- Works offline on the device

## Performance

The index is downloaded once, the first time a reader opens the search panel, and then served from the browser cache. Matching is a linear scan over the records in memory, which stays well under a frame for books of a few hundred pages; there is nothing to tune.

## Troubleshooting

### Search Not Working

Verify that:
1. JavaScript is enabled in the browser.
2. The site is served over HTTP(S). Browsers refuse to `fetch()` `search-index.json` from a `file://` page, so open the site through `mdpress serve` or any static server rather than double-clicking `index.html`. (The single-file `html` output has no such restriction.)
3. `search-index.json` sits next to `index.html` in the deployed site, and the DevTools Network tab shows it loading with status 200.

### Slow Search Performance

Search time grows with the amount of text in the book. If a very large book (thousands of pages) feels slow, split it into several books, or into one book per language with `LANGS.md`; each gets its own, smaller index.

### Incorrect Search Results

If search results seem wrong:
1. Verify the search index was regenerated in the latest build
2. Check that content is properly formatted in your Markdown
3. Search for different keywords
4. Rebuild with `--no-cache` flag to force a full rebuild

### CJK Search Issues

If CJK search doesn't work:
1. Ensure content is encoded in UTF-8
2. Check browser console for errors
3. Try searching in the original language, not translated text

## SEO and Search Engines

The mdPress search feature is for in-documentation search, not web search engine optimization.

### External Search Indexing

To help external search engines like Google index your documentation:

1. Set `output.site_url` in `book.yaml` to the public base URL of the deployed site. This
   is what makes mdPress write `sitemap.xml`; **without it no sitemap is generated**, and
   the URL submitted below would 404:

   ```yaml
   output:
     site_url: "https://docs.example.com"
   ```

   Setting it also adds a `<link rel="canonical">` to every page and a `Sitemap:` line to
   the generated `robots.txt`.
2. Set `book.description` — it becomes each page's `<meta name="description">`.
3. Submit `<site_url>/sitemap.xml` to Google Search Console.
4. Ensure your hosting allows search engine crawling.

## Best Practices

### Structure for Better Search

Write clear headings and descriptive section titles:

```markdown
# Configuring API Authentication

## Bearer Token Authentication

## OAuth 2.0 Integration
```

This creates better search results than:

```markdown
# Setup

## Option 1

## Option 2
```

### Use Consistent Terminology

Use the same terms consistently throughout your documentation. For example, always use "authentication" rather than mixing "auth", "login", and "sign-in".

### Include Common Synonyms

In your content, mention alternate terms that users might search for:

```markdown
# Authentication (Login, Sign-in)

Users can authenticate, login, or sign-in to their accounts.
```

This helps search find your content even when users search for synonyms.

### Add Search-Friendly Metadata

Use a `GLOSSARY.md` file to define terms and their descriptions. Each term is a level-2 heading followed by its definition:

```markdown
## API Key
A unique token used to authenticate requests to an API.

## Rate Limit
The maximum number of API calls allowed per time period.
```

Glossary terms are automatically highlighted and linked in your content, which also improves search discoverability.
