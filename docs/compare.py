#!/usr/bin/env python3
"""Compares PDFs with reference PDFs of the same names.

    python3 compare.py REFERENCE_DIR OUTPUT_DIR [OUTPUT_DIR...]

Needs pdftotext, pdfinfo and pdftoppm (poppler-utils) and Pillow. For each
output folder it prints:

  made    files that were converted at all
  pages   files with as many pages as the reference (of all files)
  words   share of the reference's words that are in the PDF
  place   share of the reference's words that stand on the same page within
          6 points of the same place
  95%     files with at least 95% of their words in place (of all files)
  look    likeness of the pages as pictures, 0 to 1 (dark areas that overlap)

words, place and look are means over the files, and a file that was not
converted counts as 0. Every page is read for words, the first 5 for look.
References that cannot be opened are left out. With -v each file is listed, the worst first.

-f leaves out files of which no output folder has half of the words: with pairs
found on the web, the PDF is then nearly always of another version.
"""
import difflib
import html
import os
import re
import subprocess
import sys
import tempfile
from concurrent.futures import ThreadPoolExecutor

from PIL import Image, ImageChops, ImageFilter, ImageStat

WORD = re.compile(r'<word xMin="([-\d.]+)" yMin="[-\d.]+" xMax="[-\d.]+" yMax="([-\d.]+)">(.*?)</word>')
NEAR = 6  # points


def run(*command):
    return subprocess.run(command, capture_output=True, timeout=120).stdout.decode("utf8", "replace")


def words(pdf):
    out = []
    pages = run("pdftotext", "-bbox", pdf, "-").split("<page ")[1:]
    for number, page in enumerate(pages):
        out += [(html.unescape(w), number, float(x), float(y)) for x, y, w in WORD.findall(page)]
    return out, len(pages)


def pictures(pdf):
    with tempfile.TemporaryDirectory() as folder:
        run("pdftoppm", "-r", "40", "-l", "5", "-gray", pdf, folder + "/p")
        out = []
        for name in sorted(os.listdir(folder)):
            with Image.open(f"{folder}/{name}") as page:
                out.append(ImageChops.invert(page.convert("L")).filter(ImageFilter.GaussianBlur(1.2)))
        return out


def alike(a, b):
    size = max(a.width, b.width), max(a.height, b.height)
    full = []
    for page in (a, b):
        full.append(Image.new("L", size))
        full[-1].paste(page)
    both, any_ = (ImageStat.Stat(f(*full)).sum[0] for f in (ImageChops.darker, ImageChops.lighter))
    return both / any_ if any_ else 1.0


def score(reference, output):
    if not os.path.exists(output):
        return None
    want, want_pages = words(reference)
    got, got_pages = words(output)
    if not got_pages:
        return None
    found = placed = 0
    match = difflib.SequenceMatcher(None, [w[0] for w in want], [w[0] for w in got], autojunk=len(want) * len(got) > 4e7)
    for i, j, length in match.get_matching_blocks():
        for a, b in zip(want[i:i + length], got[j:j + length]):
            found += 1
            placed += a[1] == b[1] and abs(a[2] - b[2]) <= NEAR and abs(a[3] - b[3]) <= NEAR
    n = len(want)
    p, q = pictures(reference), pictures(output)
    look = sum(map(alike, p, q)) / max(len(p), len(q), 1)
    return want_pages == got_pages, found / n if n else 1, placed / n if n else 1, look


def main():
    args = [a for a in sys.argv[1:] if a not in ("-v", "-f")]
    if len(args) < 2:
        sys.exit(__doc__)
    names = sorted(n for n in os.listdir(args[0]) if n.endswith(".pdf") and words(f"{args[0]}/{n}")[1])
    with ThreadPoolExecutor(4) as pool:
        scores = [list(pool.map(lambda n: score(f"{args[0]}/{n}", f"{folder}/{n}"), names)) for folder in args[1:]]
    if "-f" in sys.argv:
        keep = [any(s and s[1] >= .5 for s in of) for of in zip(*scores)]
        names, *scores = [[x for x, k in zip(column, keep) if k] for column in (names, *scores)]
    print(f"{len(names)} files\n{'':24}  made  pages   words   place     95%   look")
    for folder, all_ in zip(args[1:], scores):
        r = [s or (False, 0, 0, 0) for s in all_]
        mean = lambda i: 100 * sum(s[i] for s in r) / len(r)
        print(f"{os.path.basename(folder.rstrip('/')):24} {len(r) - all_.count(None):5} {mean(0):5.1f}% {mean(1):6.1f}% {mean(2):6.1f}%"
              f" {100 * sum(s[2] >= .95 for s in r) / len(r):6.1f}% {mean(3) / 100:6.3f}")
        if "-v" in sys.argv:
            for s, name in sorted(zip(r, names)):
                print(f"    {'same pages' if s[0] else 'OTHER PAGES'} words {s[1]:.3f} place {s[2]:.3f} look {s[3]:.3f}  {name}")


if __name__ == "__main__":
    main()
