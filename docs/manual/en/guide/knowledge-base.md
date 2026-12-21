# Folder Knowledge Base

Search PDFs, Markdown, plain text, DOCX, EPUB, HTML, and RTF files together. Leave files where they are, in their original formats, without tagging anything by hand.

## macOS desktop app

The [native Mac app](../getting-started/installation.md#macos-desktop-app) indexes your folder locally and reads scanned pages with built-in text recognition. Auto-organize writes source cards and concept pages as Markdown in `.mdpress/knowledge/`. Query them with `mdpress kb` on Windows, macOS, or Linux.

![mdPress Folder Knowledge Base local-first workflow](../assets/kb-workflow.png)

### Get started in 60 seconds

1. **Open your folder.** Press ⌘O in the macOS app or drag a folder from Finder onto the window.
2. **Enable passage search.** Click **Set Up Knowledge Base…** in the sidebar. Keep **Passage search** selected and click **Enable Knowledge Base**. The first index can take a while, especially for scanned PDFs that need on-device text recognition.
3. **Find a passage.** Click **Find Passages**, enter a few words you remember, and open a result to see it in context.

> **Tip for Git repositories:** When you select **Auto-organize** in a Git repository, the setup sheet offers a one-click option to add `.mdpress/knowledge/` to `.gitignore`, keeping generated artifacts out of your commits unless you want to share them.

## Choose your mode

Every folder has its own mode, AI provider override (including a local Ollama server), and optional daily token budget. You can switch modes at any time from **Knowledge Base Settings** (the gear button in the sidebar or Knowledge Home).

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

## Knowledge Home & interactive graph

**Knowledge Home** opens on **Search Sources**. Search runs locally and works with Auto-Organize off. In the latest Mac preview, start typing and press Return to open the first match. Results update as more files are indexed.

**Auto-Organize** adds four views:

- **Topics** — Related concepts grouped deterministically into stable topic clusters, with automatic AI topic titles when new themes emerge.
- **Graph** — An interactive tiered knowledge graph capped at 150 nodes per layer so large folders stay responsive:
  - Start at **All Topics**, double-click any topic to inspect its concepts and citing documents, and double-click a concept to focus its direct neighborhood.
  - Semantic relations show their provenance confidence (`EXTRACTED`, `INFERRED`, or dashed amber `AMBIGUOUS`), and clicking any node opens an inspector with direct source citations.
- **Recent Sources** — Compiled source cards summarizing each document with grounded links back to its pages and sections.
- **Needs Attention** — Local health checks that surface near-duplicate files (64-bit SimHash), isolated or stale files, failed extractions, and flagged contradictions.

### Optional cross-source concept reconciliation

Enable **Cross-source concept reconciliation** in **Knowledge Base Settings** (or click **Reconcile** on any concept with 2+ sources) to have mdPress compare statements across documents in a single batched pass per concept:

- **Keep history instead of deleting it.** When a clearly dated newer source replaces an older statement, the old claim remains visible and is annotated as `Superseded by <Source> (<Date>)`. A date guardrail ensures undated or older notes never silently overwrite dated facts.
- **Surface conflicts neutrally.** Genuine disagreements are written directly into the concept page under `## Conflicts` (with both sources, dates, and citation links) and mirrored into **Needs Attention**—without picking a winner for you.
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

These commands work on Windows, macOS, and Linux. If `mdpress kb --help` does not list `index`, follow the [Go installation instructions](../getting-started/installation.md#install-or-build-with-go-for-developers) and replace `@latest` with `@main` to install the development build.

Open a terminal in your research folder and run the following command. When indexing finishes, your browser opens a local search page. Type a few words to see matching passages and their sources, including original PDF page numbers.

```sh
mdpress kb index --open
```

Press Ctrl+C to stop the server. You can still run `mdpress kb search . "keywords"` in the terminal. Run `mdpress kb index` again after adding, editing, or deleting files. The index contains extracted text and defaults to `mdpress/knowledge-index/` in your system cache. Use `.mdpressignore` in the folder root to exclude files. Scans need Tesseract and the relevant language data.

Search works without AI. To ask a local model, use `ollama list` to find its name, then replace `NAME` in `mdpress kb ask . "question" --model NAME`. Check the answer against the quotes. See the [CLI reference](../reference/cli-commands.md#kb) for options.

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
