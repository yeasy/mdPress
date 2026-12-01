# PDF font assets

The PDF renderer serves these WOFF2 files from its local asset server. The
files are checked in so an ordinary Go build can bundle them without fetching
fonts or running the generation script.

| Files | Upstream | Coverage |
| --- | --- | --- |
| `source-serif-4*.woff2` | [Source Serif 4][source-serif] | Unchanged character coverage, upright and italic, weight 400–700 and optical size 8–60 |
| `source-sans-3.woff2` | [Source Sans 3][source-sans] | Unchanged character coverage, upright, weight 400–700 |
| `noto-serif-sc.woff2` | [Noto Serif SC][noto-serif] | GB2312 and the supplied font's glyphs for the punctuation and symbol ranges in `generate.py`, upright, weight 400–700 |
| `noto-sans-sc.woff2` | [Noto Sans SC][noto-sans] | Same repertoire selection and weight range as Noto Serif SC |

The CJK subsets retain OpenType layout features. Chinese characters beyond
the bundled repertoire use the renderer's existing CJK fallback.

All inputs come from Google Fonts revision
`3be84ecb1cb6f259e6766badc72d86fcb28f5232`. The script narrows the weight axis,
renames the modified fonts to MD Press families and converts them to WOFF2.
The original copyright notices and SIL Open Font License 1.1 terms are
available in the corresponding `OFL-*.txt` files and the font metadata.

To regenerate the assets, run `uv run --script internal/pdf/fonts/generate.py`
from the repository root. This maintenance command requires network access to
download the pinned inputs and Python dependencies.

[source-serif]: https://github.com/google/fonts/tree/3be84ecb1cb6f259e6766badc72d86fcb28f5232/ofl/sourceserif4
[source-sans]: https://github.com/google/fonts/tree/3be84ecb1cb6f259e6766badc72d86fcb28f5232/ofl/sourcesans3
[noto-serif]: https://github.com/google/fonts/tree/3be84ecb1cb6f259e6766badc72d86fcb28f5232/ofl/notoserifsc
[noto-sans]: https://github.com/google/fonts/tree/3be84ecb1cb6f259e6766badc72d86fcb28f5232/ofl/notosanssc
