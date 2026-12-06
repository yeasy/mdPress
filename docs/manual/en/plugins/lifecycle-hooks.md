# Lifecycle Hooks in Detail

Seven phase names exist in the protocol. **Five of them fire during
`mdpress build` and three during `mdpress serve`.** Three phases can change the
output.

This page says exactly what each phase gives you, so you can pick the right one
instead of discovering the answer by trial and error. The wire format is in the
[Plugin API Reference](./api.md).

## What Fires, And What It Can Do

| Phase | Fires in `build` | Fires in `serve` | `content` payload | Returned `content` used? |
| --- | --- | --- | --- | --- |
| `before_build` | once | no | empty | no |
| `after_parse` | once per chapter | once per chapter, per rebuild | that chapter's rendered HTML | **yes** |
| `before_render` | once | no | the cover page HTML (empty without a cover) | **yes** — the cover of every format |
| `after_render` | once per `html` / `pdf` output | no | that format's complete HTML document | **yes** — what is written or printed |
| `after_build` | once per format written | no | empty | no |
| `before_serve` | no | once, before requests are served | empty | no |
| `after_serve` | no | once, when the server stops | empty | no |

Three consequences worth internalising before you write anything:

1. **Three phases can modify the book: `after_parse`, `before_render` and
   `after_render`.** `after_parse` changes a chapter, `before_render` the
   cover, `after_render` the finished HTML or PDF document. In every other
   phase the value you return in `content` is read and then thrown away.
2. **`after_render` only sees single-document formats.** It fires for `html`
   and `pdf` and for nothing else: the site, EPUB and Typst outputs never pass
   through it. A change every format must show belongs in `after_parse` (or,
   for the cover, `before_render`).
3. **`serve` runs a narrower set.** It dispatches `after_parse` on every
   rebuild, plus `before_serve` and `after_serve` once each. `before_render`,
   `after_render` and `after_build` never fire in `serve`.

Everything else is still useful as a *side-effect* hook: the process runs, so it
can write files, call an API, or fail loudly. It just cannot hand content back.

## Build Sequence

```
mdpress build
  │
  ├─ load book.yaml, theme, plugins   ← plugins are probed (executed!) here
  │
  ├─ [before_build]                   content: ""
  │
  ├─ parse every chapter to HTML
  │    └─ [after_parse]  per chapter  content: chapter HTML   → replaceable
  │
  ├─ build cover + TOC
  ├─ [before_render]                  content: cover HTML     → replaceable
  │
  ├─ write every requested format, in parallel
  │    ├─ html: assemble ─ [after_render]  content: full HTML → replaceable ─ write
  │    ├─ pdf:  assemble ─ [after_render]  content: full HTML → replaceable ─ print
  │    └─ epub, site, typst: written as usual, no after_render
  │
  └─ [after_build]  per format        content: ""  output_format, output_path set
```

`before_render` fires **once per build**, however many formats you ask for:
there is one cover, and every format uses it. `after_render` and `after_build`
fire **once per format** — a `--format html,pdf,epub` run dispatches
`after_render` twice (`output_format` is `html`, then `pdf`, or the other way
round) and `after_build` three times. If no `html` or `pdf` output is
requested, `after_render` does not fire at all.

The formats are built in parallel, but hook calls are not: mdPress makes one
call at a time, so a plugin never runs alongside itself. Do not rely on the
order of the `html` and `pdf` calls.

## Serve Sequence

```
mdpress serve
  │
  ├─ load book.yaml and theme
  ├─ initial site build               ← plugins are probed (executed!) here
  │    └─ [after_parse]  per chapter
  ├─ load the serve plugin set        ← probed again; kept until serve exits
  ├─ [before_serve]                   content: ""
  ├─ start answering requests
  │
  ├─ on every file change             ← plugins are loaded afresh per rebuild
  │    └─ [after_parse]  per chapter
  │
  └─ server stops (Ctrl-C included)
       └─ [after_serve]               content: ""
```

`mdpress serve` re-runs the chapter pipeline only, so `after_parse` is the sole
hook a rebuild dispatches. A plugin that does its work in `before_render`,
`after_render` or `after_build` will appear to "not run in dev mode" — that is
why.

`before_serve` and `after_serve` go to a plugin set that `serve` loads once,
after the initial build, under the same rules as a build: a remote project's
plugins only run with `--allow-plugins`.

## `before_build`

Fires once, after `book.yaml` and the theme are loaded, before any chapter is
parsed.

Request: `phase` is `before_build`; `content`, `chapter_file`, `output_path` and
`output_format` are empty; `config` holds your settings.

Good for: preflight checks (is an API key present? is a converter installed?),
clearing a scratch directory your plugin owns, recording a build start time.

Not good for: anything that needs to change the build. There is no
configuration write-back — mdPress has already loaded its config, and your
`content` is ignored.

```bash
#!/bin/sh
# preflight — refuse to build without an API token.
case "$1" in
  --mdpress-info)  echo '{"version":"1.0.0","description":"Checks build prerequisites."}'; exit 0 ;;
  --mdpress-hooks) echo '["before_build"]'; exit 0 ;;
esac

cat > /dev/null   # drain the request; we do not need it

if [ -z "$DOCS_API_TOKEN" ]; then
  echo '{"error":"DOCS_API_TOKEN is not set"}'
else
  echo '{}'
fi
```

Reporting an `error` produces a warning. It does **not** abort the build — see
[Failure Handling](./api.md#failure-handling).

## `after_parse`

Fires once per chapter, right after that chapter's Markdown has been converted
to HTML and before headings, figures and tables are registered for
cross-references. Anything you inject is numbered like hand-written content.

Request: `content` is the chapter's HTML, `chapter_file` is its source path, and
`chapter_index` is its zero-based position in the flattened chapter list.

This is the phase for content work: injecting banners, rewriting elements,
counting words, validating structure.

```python
#!/usr/bin/env python3
"""reading-time — prepend an estimated reading time to every chapter."""
import json
import re
import sys

TAGS = re.compile(r"<[^>]+>")

if len(sys.argv) > 1:
    if sys.argv[1] == "--mdpress-info":
        json.dump({"version": "1.0.0",
                   "description": "Prepends an estimated reading time."}, sys.stdout)
        sys.exit(0)
    if sys.argv[1] == "--mdpress-hooks":
        json.dump(["after_parse"], sys.stdout)
        sys.exit(0)

req = json.load(sys.stdin)

wpm = req.get("config", {}).get("words_per_minute", 200)
words = len(TAGS.sub(" ", req.get("content", "")).split())
minutes = max(1, round(words / wpm))

banner = f'<p class="reading-time">{minutes} min read</p>\n'
json.dump({"content": banner + req.get("content", "")}, sys.stdout)
```

Remember that `content` is **HTML, not Markdown** — the conversion has already
happened. A plugin that searches for `## ` or `[text](link)` will find nothing.

Returning `"content": ""` (or omitting the key) leaves the chapter untouched,
which is what a read-only plugin should do.

### Stopping the chain

Set `"stop": true` to skip every plugin declared after yours for this phase:

```json
{"content": "<p>…</p>", "stop": true}
```

The chapter keeps whatever content you returned; later plugins simply do not
run for it. `stop` has no effect on other phases or other chapters.

## `before_render`

Fires once, after all chapters are parsed and the cover and TOC are built,
before any output document is assembled.

Request: `content` holds the **cover page HTML** — not a chapter, and not the
whole document. It is empty when the book has no cover (`output.cover: false`).
`chapter_file`, `output_path` and `output_format` are empty.

Return a non-empty `content` and it **becomes the cover** of every format that
uses one — html, pdf, epub, site and typst all get the same replaced cover.
Returning `""` (or omitting the key) keeps the cover mdPress built.

Good for: stamping a build date, version or "DRAFT" banner on the cover,
swapping in a hand-made cover page.

## `after_render`

Fires once for each single-document format — `html` and `pdf`, nothing else —
after that format's complete HTML document is assembled and before it is
written or handed to Chrome for printing.

Request: `content` holds the **complete HTML document** for that format, and
`output_format` says which one it is (`html` or `pdf`). `chapter_file` and
`output_path` are empty.

Return a non-empty `content` and that is what gets written (`html`) or printed
(`pdf`). Returning nothing leaves the document as it is.

Good for: injecting SEO or `<meta>` tags, adding a watermark, inserting an
analytics snippet.

```python
#!/usr/bin/env python3
"""seo-meta — add a meta description to the standalone HTML."""
import html
import json
import sys

if len(sys.argv) > 1:
    if sys.argv[1] == "--mdpress-info":
        json.dump({"version": "1.0.0",
                   "description": "Adds a meta description to the HTML output."}, sys.stdout)
        sys.exit(0)
    if sys.argv[1] == "--mdpress-hooks":
        json.dump(["after_render"], sys.stdout)
        sys.exit(0)

req = json.load(sys.stdin)

if req.get("output_format") != "html":         # leave the PDF alone
    json.dump({}, sys.stdout)
    sys.exit(0)

desc = html.escape(req.get("config", {}).get("description", ""), quote=True)
tag = f'<meta name="description" content="{desc}">\n'
json.dump({"content": req["content"].replace("</head>", tag + "</head>", 1)}, sys.stdout)
```

The document is the whole book, so the request can be large; the usual output
cap and 30 second timeout apply (see [Hook Invocation](./api.md#hook-invocation)).
The site, EPUB and Typst outputs never reach this phase.

## `after_build`

Fires after every requested format has been written to disk — **once per
format**. If any format fails, the build fails and `after_build` does not fire.

Request: `output_format` names the format (`pdf`, `html`, `epub`, `site` or
`typst`) and `output_path` is where it was written: the file itself, or for
`site` the site directory. Typst writes `<name>-typst.pdf`, so test
`output_format` rather than the file extension. `content` and `chapter_file`
are empty, and the returned `content` is ignored.

Good for: uploading artifacts, sending a notification, generating a report next
to the output.

```yaml
plugins:
  - name: publish
    path: ./plugins/publish
    config:
      drop_dir: /srv/books
```

```python
#!/usr/bin/env python3
"""notify — copy the built PDF somewhere once the build is done."""
import json
import shutil
import sys

if len(sys.argv) > 1:
    if sys.argv[1] == "--mdpress-info":
        json.dump({"version": "1.0.0",
                   "description": "Copies the built PDF to a drop directory."}, sys.stdout)
        sys.exit(0)
    if sys.argv[1] == "--mdpress-hooks":
        json.dump(["after_build"], sys.stdout)
        sys.exit(0)

req = json.load(sys.stdin)

if req.get("output_format") != "pdf":           # one call per format
    json.dump({}, sys.stdout)
    sys.exit(0)

try:
    shutil.copy(req["output_path"], req["config"]["drop_dir"])
except Exception as exc:                       # surfaced as a build warning
    json.dump({"error": f"publish failed: {exc}"}, sys.stdout)
else:
    json.dump({}, sys.stdout)
```

## `before_serve`

Fires once in `mdpress serve`, after the initial site build and before the
server starts answering requests. `content` is empty and the returned `content`
is ignored.

Good for: warming a cache, starting a helper process, printing a reminder.
A failure is a warning; the server still starts.

## `after_serve`

Fires once when `mdpress serve` stops — including when you press Ctrl-C. The
phase gets up to one minute to finish, so a plugin is not killed by the same
interrupt that stopped the server. `content` is empty and the returned
`content` is ignored.

Good for: stopping whatever `before_serve` started, removing scratch files.

Neither serve phase fires on a rebuild. If you need to react to every rebuild,
use `after_parse` — it fires on the initial render and on every rebuild — and
keep in mind that it fires per chapter, so "once per rebuild" work needs its
own guard.

## Choosing A Phase

| You want to… | Use |
| --- | --- |
| Change what readers see, in every format | `after_parse` |
| Validate content and warn | `after_parse` |
| Check prerequisites before work starts | `before_build` |
| Change or stamp the cover | `before_render` |
| Add meta tags, a watermark or analytics to the HTML / PDF | `after_render` |
| Publish, notify, or archive when the build is done | `after_build` |
| Set up or tear down around `mdpress serve` | `before_serve` / `after_serve` |
| React to a live-reload rebuild | `after_parse` |

Subscribe only to the phases you use. A plugin whose `--mdpress-hooks` call
fails is subscribed to all seven, which means one process spawn per chapter
plus `before_build`, `before_render`, one `after_render` per `html` / `pdf`
output and one `after_build` per format — six more for an `html,pdf` build —
and two more each time `mdpress serve` starts and stops, for no reason.

See the [Plugin API Reference](./api.md) for the exact request and response
schema, and [Building a Plugin](./building-a-plugin.md) for a full walkthrough.
