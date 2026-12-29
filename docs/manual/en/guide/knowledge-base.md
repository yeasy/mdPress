# Folder Knowledge Base

Search PDFs, Markdown, plain text, DOCX, EPUB, HTML, and RTF files together. Leave files where they are, in their original formats, without tagging anything by hand.

Generated answer notes stay out of automatic chapter discovery. List one in the outline to include it. Local export records and content fingerprints help the index skip this project's own output. Renaming or changing an export, or clearing the cache, can make it appear again. List persistent exclusions in `.mdpressignore`.

## macOS desktop app

The [native Mac app](../getting-started/installation.md#macos-desktop-app) indexes your folder locally and reads scanned pages with built-in text recognition. Auto-organize writes source cards and concept pages as Markdown in `.mdpress/knowledge/`. Query them with `mdpress kb` on Windows, macOS, or Linux.

![mdPress Folder Knowledge Base local-first workflow](../assets/kb-workflow.png)

### Get started in 60 seconds

1. **Open your folder.** Press ⌘O in the macOS app or drag a folder from Finder onto the window.
2. **Choose a mode.** Click **Set Up Knowledge Base…** in the sidebar, check the mode, and click **Enable Knowledge Base**. **Auto-organize** is selected when an AI provider is connected in Settings, and the sheet shows about how many tokens the first pass takes. Choose **Passage search** to keep everything on this Mac. Indexing takes seconds for most folders and longer for scanned PDFs, which need on-device text recognition.
3. **Find a passage.** Click **Find Passages**, enter a few words you remember, and open a result to see it in context.

> **Tip for Git repositories:** When you select **Auto-organize** in a Git repository, the setup sheet offers a one-click option to add `.mdpress/knowledge/` to `.gitignore`, keeping generated artifacts out of your commits unless you want to share them.

## Choose your mode

Every folder has its own mode, AI provider override (including a local Ollama server), and optional daily token budget. You can switch modes at any time from **Knowledge Base Settings** (the **…** menu in the sidebar or Project Knowledge).

![Three Folder Knowledge Base modes: Passage search, Ask Questions, and Auto-Organize](../assets/kb-modes.png)

| Mode | What leaves your Mac | What you get | Best for |
| --- | --- | --- | --- |
| **Passage search** | Nothing (100% offline) | SQLite FTS5 full-text search across all formats + on-device Vision OCR for scanned PDFs | Sensitive archives, zero-cost search |
| **Ask questions** | Only your question and top matching passages | Everything in Passage search + grounded Q&A with clickable PDF page / heading citations + Save as Note | Everyday research and Q&A |
| **Auto-Organize** | Source text sent under your daily token budget | Everything in Ask Questions + `.mdpress/knowledge/` cards, concepts, topics, tiered graph, health checks, and agent-ready `_index.md` / `SKILL.md` | Long-term libraries and agent workflows |

## Ask with grounded citations

When you ask a question in the assistant panel:

- **Local retrieval comes first.** mdPress searches your local SQLite FTS5 index (and blends in semantic vectors via Reciprocal Rank Fusion when your provider supports `/embeddings`, falling back cleanly to BM25 otherwise).
- **Check the source.** Click a numbered citation such as `[1]` to open the PDF page or Markdown heading. Models can misread a passage, so check the context before quoting it.
- **Try another phrase if you get no answer.** Retrieval covers only matching passages in the index. You can also open the original document and search it directly.
- **Save answers without self-citation loops.** Click **Save as Note** to keep a useful answer in `<folder>/Answer Notes/` with relative links back to the cited sources. Saved answers carry `source: ai-answer` in frontmatter: they stay searchable in FTS5, but mdPress never compiles them into source cards or concept evidence.

## Project Knowledge & interactive graph

With **Auto-Organize** on, click **Project Knowledge** in the sidebar. In a wide window it opens beside the document, so you can read a summary and its source together. Drag the edge to change the width, or double-click it for the usual width. In a narrow window it takes the place of the document. Click **Back to Document** at the top to return. The sidebar stays where it is.

One search field covers concepts, sources, and the original text. Type a few words and press Return to open the first passage. Search runs on your Mac.

- **Topics** — Related concepts grouped into stable topics. Click a concept to read what each source says about it.
- **Sources** — A short summary of each document, with links back to its pages and sections.
- **To Review** — Local checks list files that are almost the same (64-bit SimHash), sources that disagree, files that couldn't be read, and sources that share no concept with the others.
- **Relationships** — An interactive graph, capped at 150 nodes per layer so large folders stay responsive. Open it from the icon beside a topic:
  - Double-click a topic to see its concepts and sources, and double-click a concept to see its direct neighbors.
  - Links show how certain they are (`EXTRACTED`, `INFERRED`, or dashed amber `AMBIGUOUS`). Click any node to see its sources.

### See progress as it happens

While files are being read or organized, a line in the sidebar and at the top of Project Knowledge shows what is happening and how much is left. New topics and summaries appear as each file is finished, and the ones already listed keep their places. Pause and resume from the **…** menu.

Several files are indexed and organized at the same time. With an AI provider online, up to six requests run at once; a model on this Mac gets one at a time. When the provider limits requests, mdPress waits and goes on more slowly. If something needs your attention, such as an API key that no longer works, organizing stops, the line says why, and the remaining files wait.

### Texts in several languages

When a text exists in more than one language, such as `guide.md` and `guide_zh.md` or `en/intro.md` and `zh/intro.md`, mdPress treats the versions as one source. Lists and search show one entry, in the language of the app when there is one, with a link to the others. Auto-Organize sends only one version to the AI, which saves tokens. The files themselves are never changed.

mdPress pairs files by name and location, and only when their text really is in different languages. The `mdpress kb` commands still list each version.

### Optional cross-source concept reconciliation

Enable **Cross-source concept reconciliation** in **Knowledge Base Settings** (or choose **Compare What Sources Say** from the menu of any concept with 2+ sources) to have mdPress compare statements across documents in a single batched pass per concept:

- **Keep history instead of deleting it.** When a clearly dated newer source replaces an older statement, the old claim remains visible and is annotated as `Superseded by <Source> (<Date>)`. A date guardrail ensures undated or older notes never silently overwrite dated facts.
- **Surface conflicts neutrally.** Genuine disagreements are written directly into the concept page under `## Conflicts` (with both sources, dates, and citation links) and mirrored into **To Review**—without picking a winner for you.
- **Split homonyms cleanly.** When the same term means two different things across sources (for example, *Transformer* in machine learning vs. power engineering), mdPress records a source-scoped split override so the two concepts stay separate across future merges.
- **In-app Q&A integration.** Matching reconciled key points, superseded warnings, and conflicts are automatically supplied as context to the in-app assistant alongside raw passages.

## Multi-Mac sync & privacy

mdPress separates machine-local caches from shareable knowledge artifacts:

- **Machine-local (never synced):** SQLite FTS5 index, vector database, local state, and daily token ledger live in `~/Library/Application Support/`.
- **Shareable (plain Markdown):** `.mdpress/knowledge/` holds deterministic files with no shared mutable manifest, preventing iCloud and Git conflict storms.
- **Automatic cross-Mac reuse:** When two Macs share a folder over iCloud Drive or Git, the second Mac adopts existing source IDs, skips compiling cards whose content fingerprint already matches, and reuses synced extracted text / OCR results in `text/<source_id>.md`.
- **Conflict-free corrections:** Hiding a noisy concept, merging synonyms, or splitting homonyms appends to a per-device log (`overrides/<device_id>.jsonl`) and can be undone anytime in **Knowledge Base Settings**.
- **Privacy by default:** `.git`, `node_modules`, `.venv`, `.env*`, private keys (`*.pem`, `*.key`, `id_rsa`, `id_ed25519`), and files matching `secret`/`password`/`credential` are automatically excluded. Add a `.mdpressignore` file (using standard `.gitignore` syntax) to exclude anything else.
- **Power-friendly:** On-device Vision OCR runs on AC power by default and pauses cleanly on battery or Low Power Mode.

## Search in your browser

These commands work on Windows, macOS, and Linux. They need mdPress 0.29.0 or later. If `mdpress kb --help` does not list `index`, [install the latest version](../getting-started/installation.md).

Open a terminal in your research folder and run the following command. When indexing finishes, your browser opens a local search page. Type a few words to see matching passages and their sources, including original PDF page numbers.

```sh
mdpress kb index --open
```

Press Ctrl+C to stop the server. You can still run `mdpress kb search "keywords"` in the terminal. Run `mdpress kb index` again after adding, editing, or deleting files. The index contains extracted text and defaults to `mdpress/knowledge-index/` in your system cache. Use `.mdpressignore` in the folder root to exclude files. Scans need Tesseract and the relevant language data.

Search works without AI. To ask a local model, use `ollama list` to find its name, then replace `NAME` in `mdpress kb ask "question" --model NAME`. Check the answer against the quotes. See the [CLI reference](../reference/cli-commands.md#kb) for options.

## Use with Claude Code & AI agents (`mdpress kb`)

Every `.mdpress/knowledge/` directory includes two zero-setup entry files designed for AI coding agents:

- `_index.md` — Starts with a **Start Here** guide followed by core hub concepts, cross-topic bridges, topics, flagged conflicts, and ambiguous relations.
- `SKILL.md` — Standard agent skill frontmatter (`name` and `description`) plus progressive-disclosure instructions and grounding rules.

On macOS, Linux, or Windows, agents and terminal workflows can query any synced folder directly with the cross-platform `mdpress kb` command (no database drivers or GUI required):

```bash
# Inspect artifact counts and top tags
mdpress kb status ./research --json

# Search compiled cards and concepts (add --full to include raw Markdown & extracted text)
mdpress kb search ./research "scaled dot-product attention" --limit 8 --json

# Read a concept page with dated statements, conflicts, and citations
mdpress kb concept ./research "Self-Attention" --json

# Find the shortest reasoning path connecting two concepts
mdpress kb path ./research "Transformer" "KV Cache" --json

# Filter source cards by tag, type, or date range
mdpress kb sources ./research --tag "Systems" --since 2024-01-01 --json
```

See the [CLI Commands reference](../reference/cli-commands.md#kb) for every flag. To benchmark retrieval and model quality on your own folders, see [`scripts/eval-kb.py`](https://github.com/yeasy/mdPress/blob/main/scripts/eval-kb.py).
