#!/usr/bin/env python3
# /// script
# requires-python = ">=3.10"
# dependencies = ["fonttools==4.69.1", "brotli==1.2.1"]
# ///

"""Regenerate the embedded print fonts from pinned Google Fonts sources."""

from concurrent.futures import ProcessPoolExecutor
from io import BytesIO
from pathlib import Path
from urllib.parse import quote
from urllib.request import urlopen

from fontTools import subset
from fontTools.ttLib import TTFont
from fontTools.varLib.instancer import instantiateVariableFont

REVISION = "3be84ecb1cb6f259e6766badc72d86fcb28f5232"
UPSTREAM = f"https://raw.githubusercontent.com/google/fonts/{REVISION}/ofl"
OUTPUT = Path(__file__).resolve().parent

# Output stem, upstream family, upstream filename, new family, new PS prefix.
FONTS = (
    ("source-serif-4", "sourceserif4", "SourceSerif4[opsz,wght].ttf", "MD Press Serif", "MDPressSerifRoman"),
    ("source-serif-4-italic", "sourceserif4", "SourceSerif4-Italic[opsz,wght].ttf", "MD Press Serif", "MDPressSerifItalic"),
    ("source-sans-3", "sourcesans3", "SourceSans3[wght].ttf", "MD Press Sans", "MDPressSans"),
    ("noto-serif-sc", "notoserifsc", "NotoSerifSC[wght].ttf", "MD Press Serif SC", "MDPressSerifSC"),
    ("noto-sans-sc", "notosanssc", "NotoSansSC[wght].ttf", "MD Press Sans SC", "MDPressSansSC"),
)


def download(url):
    with urlopen(url, timeout=60) as response:
        return response.read()


def chinese_repertoire():
    codepoints = set()
    for first in range(0xA1, 0xFF):
        for second in range(0xA1, 0xFF):
            char = bytes((first, second)).decode("gb2312", errors="ignore")
            if char:
                codepoints.add(ord(char))
    # Keep book punctuation, symbols, and compatibility forms even if GB2312
    # assigns a different Unicode character for a similar glyph.
    for start, end in (
        (0x0020, 0x024F), (0x0300, 0x036F), (0x2000, 0x206F),
        (0x20A0, 0x20CF), (0x2100, 0x22FF), (0x2460, 0x24FF),
        (0x3000, 0x303F), (0xFE10, 0xFE4F), (0xFF00, 0xFFEF),
    ):
        codepoints.update(range(start, end + 1))
    return codepoints


def rename(font, family, prefix, license_text):
    names = font["name"]
    original_prefix = names.getDebugName(25)
    postscript = names.getDebugName(6).replace(original_prefix, prefix, 1)
    style = names.getDebugName(2)
    full_name = f"{family} {style}"
    replacements = {
        1: family, 3: postscript, 4: full_name, 6: postscript,
        13: license_text, 16: family, 18: full_name, 21: family, 25: prefix,
    }
    for record in names.names:
        if record.nameID in replacements:
            record.string = replacements[record.nameID]
        elif record.nameID >= 256 and record.toUnicode().startswith(original_prefix):
            record.string = record.toUnicode().replace(original_prefix, prefix, 1)


def build(spec, license_text):
    stem, upstream_family, filename, family, prefix = spec
    data = download(f"{UPSTREAM}/{upstream_family}/{quote(filename)}")
    font = TTFont(BytesIO(data), recalcTimestamp=False)
    if stem.startswith("noto-"):
        options = subset.Options()
        options.layout_features = ["*"]
        options.name_languages = ["*"]
        subsetter = subset.Subsetter(options)
        subsetter.populate(unicodes=chinese_repertoire())
        subsetter.subset(font)
    instantiateVariableFont(font, {"wght": (400, 700)}, inplace=True, updateFontNames=True)
    rename(font, family, prefix, license_text)
    font.flavor = "woff2"
    output = OUTPUT / f"{stem}.woff2"
    font.save(output)
    print(f"{output.name}: {output.stat().st_size:,} bytes", flush=True)


def main():
    licenses = {}
    for upstream_family in sorted({spec[1] for spec in FONTS}):
        text = download(f"{UPSTREAM}/{upstream_family}/OFL.txt").decode("utf-8")
        licenses[upstream_family] = text.replace("\r\n", "\n")
        notice = "\n".join(line.rstrip() for line in licenses[upstream_family].splitlines()) + "\n"
        (OUTPUT / f"OFL-{upstream_family}.txt").write_text(notice, encoding="utf-8", newline="\n")
    with ProcessPoolExecutor(max_workers=len(FONTS)) as executor:
        jobs = [executor.submit(build, spec, licenses[spec[1]]) for spec in FONTS]
        for job in jobs:
            job.result()


if __name__ == "__main__":
    main()
