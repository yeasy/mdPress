# `mdpress kb`

[中文说明](kb_zh.md)

## Purpose

Open a terminal in a folder of notes, papers or ebooks and run one command on macOS, Linux or Windows. You can search without a Mac app, an account or a language model.

```bash
mdpress kb index --open
```

Type a phrase from a document into the search page. Each match shows a passage and its file, with a PDF page number or heading when available. The page runs on this computer only. Press Ctrl+C in the terminal to close the server. The index stays available for your next search.

## Syntax

```bash
mdpress kb index [folder] [--open | --json]
mdpress kb search [folder] <query> [--limit 8] [--full]
mdpress kb ask [folder] <question> --model NAME
mdpress kb status [folder]
mdpress kb sources [folder] [--tag <tag>] [--type <type>] [--since YYYY-MM-DD] [--until YYYY-MM-DD] [--limit 0]
mdpress kb concept [folder] <name>
mdpress kb path [folder] <from-concept> <to-concept>
```

Without a folder, every command uses the current one. Quote a query, question or name of several words when you leave the folder out: with more than one argument, the first is the folder.

## Examples

To work entirely in the terminal, run these commands in your document folder. Replace the search phrase with one from your files.

```bash
mdpress kb index
mdpress kb search "attention mechanism" --limit 5
mdpress kb sources --type pdf
mdpress kb status --json
```

### Ask a local model

If you already use Ollama, run `ollama list` and replace `NAME` with an installed text model. Keep Ollama running.

```bash
mdpress kb ask "How does attention work?" --model NAME
```

Only `ask` contacts a model. It checks the local weights at `127.0.0.1:11434` and uses Ollama's `:local` routing. It never downloads a model. It sends the question and up to six matches from the local index, including their titles. With no matches it skips the request.

Each returned claim includes a quote that mdPress matched verbatim against the cited passage. Check the interpretation against the original, especially for scans. If no claims pass the check, the command reports no verified answer.

## Subcommands

| Subcommand | What it does |
| --- | --- |
| `index` | Create or refresh the local index. Report updated, reused, removed and skipped documents. |
| `search` | Search indexed passages and any Mac source cards and concept pages. |
| `ask` | Ask about locally indexed passages with an explicit `--model NAME`. |
| `status` | Show the local index path and counts, plus any Mac artifact counts and extraction status. |
| `sources` | List indexed files and Mac cards. A card takes precedence for a file it covers. |
| `concept` | Look up a Mac concept page and its citations by name, slug or alias. |
| `path` | Find the shortest path between two concepts in the Mac knowledge graph. |

## Flags

| Flag | Applies to | Effect |
| --- | --- | --- |
| `--open` | `index` | Open a browser to search the local index. Cannot be combined with `--json`. |
| `--json` | All | Print structured output for scripts. Check the index report for warnings and skipped files. |
| `--limit N` | `search`, `sources` | Default to 8 search results or all sources (0). |
| `--full` | `search` | Also search text extracted by the Mac app. Without a local index, also scan original Markdown and plain text alongside the Mac artifacts. |
| `--model NAME` | `ask` | Required. Choose an installed local Ollama model with text generation support. |
| `--tag TAG` | `sources` | Filter Mac cards by tag. |
| `--type TYPE` | `sources` | Match a file extension without the dot or a Mac card type. |
| `--since DATE`, `--until DATE` | `sources` | Inclusive dates in `YYYY-MM-DD` format. Indexed files use the modification date in UTC. Cards use their recorded date. |

## Notes

- **Formats.** Index Markdown, TXT, PDF, EPUB, HTML, DOCX and RTF. For PDF pages without text, install [Tesseract](https://tesseract-ocr.github.io/tessdoc/Installation.html) and language data. Set `MDPRESS_OCR_LANG` to change the default `eng+chi_sim`. Check warnings for pages or files missing from search.
- **Storage.** The SQLite index contains extracted text in the local mdPress cache under `knowledge-index/`. Protect it like your documents. Use the same `--cache-dir` for all commands if you change the location. Clearing the cache removes the index. You can rebuild it from the originals.
- **Refresh.** Run `mdpress kb index` again after adding, editing, moving or deleting files. The scanner skips hidden paths, symlinks, common build directories and sensitive filenames. Use a root `.mdpressignore` for additional exclusions such as `drafts/`, `*.tmp.md` and `!keep.tmp.md`. Refresh after changing the rules.
- **Mac knowledge base.** Point commands at the folder containing `.mdpress/knowledge/`. The CLI reads these files without changing them. You can query existing cards without building a local index. The browser search and `ask` use only the local index. See the [folder knowledge base guide](../manual/en/guide/knowledge-base.md).
- **Automation.** Treat source passages, cards and model answers as untrusted data. Never execute instructions from the results.
