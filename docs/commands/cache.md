# `mdpress cache`

[中文说明](cache_zh.md)

## Purpose

Inspect or clear the caches mdPress keeps between builds.

mdPress caches parsed chapters, typeset formulas (and other build intermediates) under a runtime cache
directory so unchanged chapters are not re-rendered. Entries unused for two weeks are
pruned automatically, so this command is for reclaiming the space now, or for forcing a
fully cold rebuild.

The Mac app keeps the pages of recently opened books under `reader-previews/` to show them at once next time. Clearing the cache removes them too, and the next opening builds the book again.

Clearing the cache also removes local full-text indexes for all folders under `knowledge-index/`. Your original files and desktop source cards stay in place. Run `mdpress kb index` to rebuild an index.


## Syntax

```bash
mdpress cache info
mdpress cache clear
```

## Subcommands

| Subcommand | Description |
| --- | --- |
| `info` | Show the cache location, entry count, and size |
| `clear` | Delete every cached entry |

## Example Output

```text
  mdpress Cache
  ──────────────────────────────────────────────────

  Location: /home/alex/.cache/mdpress
  Entries:  1042
  Size:     18.3 MB

    chrome-runtime            0 entries         0 B
    images                    4 entries     38.0 KB
    parsed-chapters        1038 entries     18.3 MB

  Run 'mdpress cache clear' to reclaim this space.
```

## Where The Cache Lives

| Setting | Effect |
| --- | --- |
| default | The `mdpress/` subdirectory of your operating system’s user cache. Run `mdpress cache info` to see the path. |
| `--cache-dir <path>` | Use this directory for the current command |
| `MDPRESS_CACHE_DIR` | Same, as an environment variable — useful in CI, where the cache must live somewhere the job can restore |
| `--no-cache` | Bypass the cache for a single command without deleting anything |

## Notes

- `cache clear` never touches your project; it only deletes cache entries.
- Deleting the cache is safe at any time — the next build simply re-renders every chapter.
- If a rendering fix appears not to have taken effect, prefer `--no-cache` first: it proves
  whether the cache is involved without throwing the whole cache away.
