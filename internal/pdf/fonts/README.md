# PDF font assets

The PDF renderer serves these WOFF2 files from its local asset server. The
files are checked in so an ordinary Go build can bundle them without fetching
fonts or running the generation script.

| Files | Upstream | Coverage |
| --- | --- | --- |
| `source-serif-4*.woff2` | [Source Serif 4][source-serif] | Unchanged character coverage, upright and italic, weights 400 and 700 at the default optical size (20) |
| `source-sans-3*.woff2` | [Source Sans 3][source-sans] | Unchanged character coverage, upright, weights 400 and 700 |
| `noto-serif-sc*.woff2` | [Noto Serif SC][noto-serif] | GB2312 and the supplied font's glyphs for the punctuation and symbol ranges in `generate.py`, upright, weights 400 and 700 |
| `noto-sans-sc*.woff2` | [Noto Sans SC][noto-sans] | Same repertoire selection and weights as Noto Serif SC |

The CJK subsets retain OpenType layout features. Chinese characters beyond
the bundled repertoire use the renderer's existing CJK fallback.

All inputs come from Google Fonts revision
`3be84ecb1cb6f259e6766badc72d86fcb28f5232`. The script instantiates a static
Regular (400) and Bold (700) font from each variable font, renames them to MD
Press families and converts them to WOFF2. The fonts are static because
Chromium embeds a variable font in a PDF as Type 3 glyph procedures, which
print-on-demand services reject; static fonts are embedded as TrueType.
The original copyright notices and SIL Open Font License 1.1 terms are
available in the corresponding `OFL-*.txt` files and the font metadata.

To regenerate the assets, run `uv run --script internal/pdf/fonts/generate.py`
from the repository root. This maintenance command requires network access to
download the pinned inputs and Python dependencies.

[source-serif]: https://github.com/google/fonts/tree/3be84ecb1cb6f259e6766badc72d86fcb28f5232/ofl/sourceserif4
[source-sans]: https://github.com/google/fonts/tree/3be84ecb1cb6f259e6766badc72d86fcb28f5232/ofl/sourcesans3
[noto-serif]: https://github.com/google/fonts/tree/3be84ecb1cb6f259e6766badc72d86fcb28f5232/ofl/notoserifsc
[noto-sans]: https://github.com/google/fonts/tree/3be84ecb1cb6f259e6766badc72d86fcb28f5232/ofl/notosanssc
