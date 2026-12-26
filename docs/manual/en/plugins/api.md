# Plugin API Reference

An mdPress plugin is **any executable file**. There is no SDK, no shared
library, and no plugin manifest file. mdPress talks to a plugin by running it
and exchanging one JSON document over stdin/stdout.

This page is the normative description of that protocol. It matches
`internal/plugin/external.go`; the reference plugin is
[`examples/plugins/word-count`](https://github.com/yeasy/mdpress/tree/main/examples/plugins/word-count).

> **Plugins are arbitrary code.** Declaring a plugin in `book.yaml` means
> mdPress executes that file on your machine. Read [Trust Model](#trust-model)
> before building someone else's project.

## Declaring A Plugin

```yaml
plugins:
  - name: reading-time
    path: ./plugins/reading-time
    config:
      words_per_minute: 200
```

| Key | Required | Meaning |
| --- | --- | --- |
| `name` | yes | Identifier used in log messages and `mdpress doctor` output. |
| `path` | yes | Path to the executable, **relative to `book.yaml`**. |
| `config` | no | Arbitrary YAML mapping, handed to the plugin verbatim on every call. |

Those three keys are the whole schema. `command:`, `hooks:` and `enabled:` are
not recognised — `command:` makes the entry fail with *"is missing the required
'path' field"*, and any other extra key produces an *"unknown key in config
file"* warning and is ignored. A plugin selects its own hooks (see
[Capability Discovery](#capability-discovery)); `book.yaml` cannot filter them.

Path rules, enforced when plugins are loaded:

- Absolute paths are rejected: *"absolute paths are not allowed; use a path
  relative to the project directory"*.
- A relative path that resolves outside the project directory (`../mdpress`, or
  a symlink pointing out of the tree) is rejected too.
- Outside Windows the file must carry the execute bit.
- On Windows an extension-less path also tries the suffixes in `PATHEXT`.

Each entry is loaded on its own, and each one that fails these checks (or
lacks `name` or `path`) gets a warning of its own. Any failure then **stops the build**,
because publishing without the plugin would silently leave out whatever it
adds:

```
WARN plugin failed to load: plugin executable not found at ".../does-not-exist": file does not exist (plugin: missing)
Error: initialize build: plugin "missing" failed to load (see the warnings above): fix the path or program under plugins: in book.yaml, or remove the entry, or build with --no-plugins to skip every plugin
```

`mdpress serve` stops the same way; it has no `--no-plugins`, so fix or remove
the entry.

Plugins run in declaration order.

## Capability Discovery

When a plugin is loaded, mdPress runs it twice with a single flag each time.
Both calls have a **5 second** timeout, and their stdout is capped at 1 MB.

### `--mdpress-info`

```console
$ ./plugins/reading-time --mdpress-info
{"version":"1.0.0","description":"Prepends an estimated reading time to each chapter."}
```

`version` and `description` are cosmetic — they show up in
`mdpress doctor --verbose`. The optional boolean `persistent` opts into
[Persistent Mode](#persistent-mode):

```
✓ Plugin "reading-time" responds (version 1.0.0, 1 hook(s), one process per hook call)
```

If the call fails, times out, or does not print JSON, mdPress falls back to
version `0.1.0` and an empty description.

### `--mdpress-hooks`

```console
$ ./plugins/reading-time --mdpress-hooks
["after_parse"]
```

A JSON array of phase names. The plugin is only invoked for the phases it
lists. If the call fails or does not print a JSON array, mdPress subscribes the
plugin to **all seven** phases, so it gets executed far more often than it
probably wants.

Answering neither flag is not fatal, but `mdpress doctor` calls it out:

```
⚠ Plugin "doc-protocol" does not speak the mdpress plugin protocol
  (no valid --mdpress-info or --mdpress-hooks response)
```

## Hook Invocation

For each hook, mdPress starts a **fresh process** with no arguments, writes one
JSON object to its stdin, closes stdin, and reads one JSON object from its
stdout. The process is expected to exit when it is done.

Because every invocation is a new process, a plugin **cannot keep state in
memory between hooks** — unless it opts into [Persistent Mode](#persistent-mode).
Otherwise persist to a file if you need to accumulate anything across chapters.

The invocation timeout is **30 seconds**. stdout is capped at 10 MB (or twice
the size of the request, for very large chapters) and stderr at 10 MB. Output
beyond the cap is not passed on: the hook fails with `plugin output exceeded
10 MB`.

The plugin inherits the working directory mdPress was started in and mdPress's
**entire environment**, including any secrets in it (`GITHUB_TOKEN`, cloud
credentials, `HTTPS_PROXY`, ...). mdPress adds no variables of its own.

### Request

```json
{
  "phase": "after_parse",
  "content": "<h1 id=\"introduction\">Introduction</h1>\n<p>Hello…</p>",
  "chapter_index": 0,
  "chapter_file": "chapters/01-intro.md",
  "output_path": "",
  "output_format": "",
  "config": { "words_per_minute": 200 },
  "metadata": {}
}
```

All eight keys are always present. What they actually carry:

| Field | Type | Value |
| --- | --- | --- |
| `phase` | string | The phase name, e.g. `after_parse`. |
| `content` | string | The payload for this phase — see [Lifecycle Hooks](./lifecycle-hooks.md). The chapter HTML in `after_parse`, the cover HTML in `before_render`, the complete document in `after_render`; empty everywhere else. |
| `chapter_index` | number | Zero-based chapter index. Only meaningful in `after_parse`; `0` everywhere else. |
| `chapter_file` | string | Chapter source path. Only set in `after_parse`. |
| `output_path` | string | Only set in `after_build`: the file that was written, or for `site` the site directory. Empty everywhere else. |
| `output_format` | string | Set in `after_render` (`html` or `pdf`) and `after_build` (`pdf`, `html`, `epub`, `site` or `typst`). Empty everywhere else. |
| `config` | object | The `config:` mapping from `book.yaml`, or `{}`. |
| `metadata` | object | **Always empty today.** The response has no way to write to it. |

There is no book title, author, theme, chapter list, or output directory in the
request. A plugin that needs project metadata has to read `book.yaml` itself.

### Response

```json
{
  "content": "<p class=\"reading-time\">3 min read</p>\n<h1>…</h1>",
  "stop": false,
  "error": ""
}
```

| Field | Type | Effect |
| --- | --- | --- |
| `content` | string | Replaces the payload — **but only in `after_parse`, `before_render` and `after_render`**; other phases ignore it. An empty string, or an omitted key, means "leave the content alone". |
| `stop` | bool | Skip the remaining plugins for this phase. |
| `error` | string | Non-empty means the plugin failed; see [Failure Handling](#failure-handling). |

Those three fields are the entire response schema. `status`, `action`,
`modified_content`, `content_type`, `metadata`, `data`, `warnings` and `errors`
are **not part of the protocol**: a response made only of those keys parses
fine, is read as "no change", and the plugin silently does nothing.

Printing nothing at all is legal and also means "no change".

## Persistent Mode

Starting a process per hook is cheap for a compiled plugin but adds up for an
interpreter: a 300-chapter book with one `after_parse` plugin starts Python or
Node 300 times. A plugin whose `--mdpress-info` answer includes
`"persistent": true` is instead started **once**, as
`plugin --mdpress-persistent`, the first time one of its hooks fires. mdPress
then writes one request per line to its stdin and reads one response per line
from its stdout (newline-delimited JSON, using exactly the request and response
objects above; an empty line means "no change"). When the build ends, mdPress
closes the plugin's stdin and gives it 2 seconds to exit before killing it.

```python
#!/usr/bin/env python3
import json, sys

if sys.argv[1:] == ["--mdpress-info"]:
    print(json.dumps({"version": "1.0.0", "persistent": True}))
elif sys.argv[1:] == ["--mdpress-hooks"]:
    print(json.dumps(["after_parse"]))
elif sys.argv[1:] == ["--mdpress-persistent"]:
    for line in sys.stdin:
        req = json.loads(line)
        print(json.dumps({"content": req["content"]}), flush=True)
```

Flush stdout after every response, or mdPress waits for an answer that is
still in your buffer. The 30 second timeout and the output cap apply to each
response. A timeout, a crash or a malformed line is reported like any other
hook failure, the process is killed, and the next hook starts a fresh one, so
keep only caches in memory: do not assume one process sees every chapter of a
build.

## Failure Handling

A plugin that fails while running a hook produces a **warning**. It never fails
the build and never changes the exit code. (A plugin that cannot be *loaded*
does fail the build; see [Declaring A Plugin](#declaring-a-plugin).)

| Situation | What mdPress does |
| --- | --- |
| Non-zero exit | `WARN … plugin exited with error: exit status 1` — stderr is appended to the message. |
| `"error"` set in the response | `WARN … plugin "name" reported error: <text>` |
| Response is not valid JSON | `WARN … failed to parse plugin response` plus the first 200 characters. |
| stdout over the cap | `WARN … plugin output exceeded 10 MB and was discarded` |
| Timeout (30 s) | The process and the programs it started are killed (on Windows, only the process), and the failure is reported as above. |

A failure ends that phase's chain: plugins declared after the failing one do
not run for it, and the phase keeps the content it started with — even what an
earlier plugin in the same chain had already changed is discarded, so a
half-applied chain never reaches the output. The build then carries on with the
next phase.

**stderr from a successful invocation is discarded.** It is only surfaced when
the process exits non-zero, so stderr is a crash-report channel, not a logging
channel. A plugin that wants a visible progress log should write its own file.

## Trust Model

A plugin is an executable that mdPress runs during `build` and `serve` —
including at load time, for the `--mdpress-info` / `--mdpress-hooks` probes.
Opening a project therefore runs code that the project ships.

- **Local sources always run their plugins.** `mdpress build --no-plugins`
  skips them for one build; `serve` has no such switch. If you do not trust a
  directory, do not open it.
- **Remote sources refuse to run plugins** unless you opt in:

  ```bash
  mdpress build https://github.com/owner/repo --allow-plugins
  ```

  Without the flag you get `Refusing to run N plugin(s) from a remote project;
  pass --allow-plugins to trust and execute them.` and the build proceeds with
  no plugins. `--allow-plugins` exists on both `build` and `serve` and has **no
  effect on local projects** — those are already trusted.

The containment rules in [Declaring A Plugin](#declaring-a-plugin) — no
absolute paths, nothing outside the project directory — limit *which* file
runs, not *what* it may do. A plugin runs with your full user privileges and
sees every environment variable of the `mdpress` process, so do not export
credentials into a shell you build untrusted projects from.

## Reference Implementation

[`examples/plugins/word-count`](https://github.com/yeasy/mdpress/tree/main/examples/plugins/word-count)
is a complete Go plugin that implements both probe flags and the `after_parse`
hook:

```bash
go build -o plugins/word-count ./examples/plugins/word-count
```

```yaml
plugins:
  - name: word-count
    path: ./plugins/word-count
    config:
      warn_threshold: 500
```

See [Building a Plugin](./building-a-plugin.md) for a step-by-step tutorial and
[Lifecycle Hooks](./lifecycle-hooks.md) for what each phase can actually do.
