"""Builds every encore brand asset from the geometry and colors below.

Needs fontTools and brotli (pip install fonttools brotli) to outline the wordmark from the
bundled IBM Plex Sans SemiBold, and rsvg-convert (brew install librsvg) for the PNGs.
Run from anywhere: python3 brand/tools/build.py
"""

import json
import os
import shutil
import subprocess

from fontTools.pens.boundsPen import BoundsPen
from fontTools.pens.svgPathPen import SVGPathPen
from fontTools.ttLib import TTFont

BRAND = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
OUT = os.path.join(BRAND, "assets")
TOKENS = json.load(open(os.path.join(BRAND, "tokens.json")))
C = TOKENS["color"]

INK_L, INK_D = C["brand"]["ink"]["light"], C["brand"]["ink"]["dark"]
AMBER_L, AMBER_D = C["brand"]["amber"]["light"], C["brand"]["amber"]["dark"]
GROUND_D = C["neutral"]["ground"]["dark"]
GROUND_L = C["neutral"]["ground"]["light"]

WORD, SPLIT = "encore", 2  # 'en' | 'core'
TRACK = -35                # about -0.035em at 1000 units per em

# The mark: five spectrum bars in a 100x100 box, the middle one amber, each mirrored
# below the baseline at 28% as the app's spectrum draws its reflection.
BARS = [26, 44, 62, 40, 52]
BAR_X0, BAR_STEP, BAR_W, BASE = 14, 15, 11, 70
REFLECT, REFLECT_OPACITY = 0.28, 0.28
# The favicon: three thicker bars and no reflection, so they stay apart at 16 px.
FAV_BARS = [42, 74, 56]


def mark_body(ink, amber, reflect=True):
    out = []
    for i, h in enumerate(BARS):
        x = BAR_X0 + i * BAR_STEP
        color = amber if i == 2 else ink
        out.append(f'<rect x="{x}" y="{BASE - h}" width="{BAR_W}" height="{h}" rx="3" fill="{color}"/>')
        if reflect:
            out.append(f'<rect x="{x}" y="{BASE + 4}" width="{BAR_W}" height="{h * REFLECT:.1f}" rx="2" '
                       f'fill="{color}" opacity="{REFLECT_OPACITY}"/>')
    return "".join(out)


def favicon_body(ink, amber):
    out = []
    for i, h in enumerate(FAV_BARS):
        x = 14 + i * 26
        out.append(f'<rect x="{x}" y="{88 - h}" width="20" height="{h}" rx="5" fill="{amber if i == 1 else ink}"/>')
    return "".join(out)


def svg(view, body, label):
    return f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="{view}" role="img" aria-label="{label}">{body}</svg>\n'


def tile(ground, body, label, scale=1.0, radius=22):
    k = 100 * (1 - scale) / 2
    inner = f'<g transform="translate({k:.2f},{k:.2f}) scale({scale})">{body}</g>' if scale != 1 else body
    return svg("0 0 100 100", f'<rect width="100" height="100" rx="{radius}" fill="{ground}"/>{inner}', label)


# ---- wordmark, outlined from the font ----
font = TTFont(os.path.join(BRAND, "fonts", "IBMPlexSans-SemiBold.woff2"))
cmap, glyphset, hmtx = font.getBestCmap(), font.getGlyphSet(), font["hmtx"]
glyphs, x = [], 0
for i, ch in enumerate(WORD):
    name = cmap[ord(ch)]
    pen = SVGPathPen(glyphset)
    glyphset[name].draw(pen)
    bounds = BoundsPen(glyphset)
    glyphset[name].draw(bounds)
    glyphs.append((i, x, pen.getCommands(), bounds.bounds))
    x += hmtx[name][0] + TRACK
XMIN = min(b[0] + xo for _, xo, _, b in glyphs)
XMAX = max(b[2] + xo for _, xo, _, b in glyphs)
YMIN = min(b[1] for _, _, _, b in glyphs)
YMAX = max(b[3] for _, _, _, b in glyphs)
W, H = XMAX - XMIN, YMAX - YMIN


def word_body(first, rest):
    def group(color, keep):
        paths = "".join(f'<path transform="translate({xo},0)" d="{d}"/>' for i, xo, d, _ in glyphs if keep(i))
        return f'<g fill="{color}">{paths}</g>'
    return (f'<g transform="matrix(1 0 0 -1 {-XMIN} {YMAX})">'
            f'{group(first, lambda i: i < SPLIT)}{group(rest, lambda i: i >= SPLIT)}</g>')


# The bars' own box inside the mark's 100x100, reflection included; lockups crop to it.
BARS_X0, BARS_Y0 = BAR_X0, BASE - max(BARS)
BARS_X1, BARS_Y1 = BAR_X0 + 4 * BAR_STEP + BAR_W, BASE + 4 + max(BARS) * REFLECT
# "encore" has no ascenders, so its height is its x-height: half the tallest bar, set on
# the bars' baseline.
WORD_TO_BAR = 0.5


def lockup(horizontal, ink, amber, text_amber):
    bars_w, bars_h = BARS_X1 - BARS_X0, BARS_Y1 - BARS_Y0
    mark_px = 120.0 if horizontal else 200.0
    m = mark_px / bars_h
    baseline = (BASE - BARS_Y0) * m
    word_h = max(BARS) * m * WORD_TO_BAR
    s = word_h / H
    word_w = W * s
    mark = f'<g transform="scale({m:.5f}) translate({-BARS_X0},{-BARS_Y0})">{mark_body(ink, amber)}</g>'
    if horizontal:
        gap = 0.32 * mark_px
        width, height = bars_w * m + gap + word_w, mark_px
        word = (f'<g transform="translate({bars_w * m + gap:.2f},{baseline - word_h:.2f}) scale({s:.5f})">'
                f'{word_body(ink, text_amber)}</g>')
        return svg(f"0 0 {width:.1f} {height:.1f}", mark + word, "encore logo")
    width = max(bars_w * m, word_w)
    gap = 0.2 * mark_px
    height = mark_px + gap + word_h
    mark = f'<g transform="translate({(width - bars_w * m) / 2:.2f},0)">{mark}</g>'
    word = (f'<g transform="translate({(width - word_w) / 2:.2f},{mark_px + gap:.2f}) scale({s:.5f})">'
            f'{word_body(ink, text_amber)}</g>')
    return svg(f"0 0 {width:.1f} {height:.1f}", mark + word, "encore logo")


def banner():
    # The dark lockup on its own rounded stage, so one image reads on light and dark pages
    # alike: GitHub does not resolve a relative <picture> srcset in a private repo.
    inner = lockup(True, INK_D, AMBER_D, AMBER_D)
    view = inner.split('viewBox="')[1].split('"')[0].split()
    w, h = float(view[2]), float(view[3])
    pad_x, pad_y = 56.0, 44.0
    body = inner.split(">", 1)[1].rsplit("</svg>", 1)[0]
    return svg(f"0 0 {w + 2 * pad_x:.1f} {h + 2 * pad_y:.1f}",
               f'<rect width="{w + 2 * pad_x:.1f}" height="{h + 2 * pad_y:.1f}" rx="28" fill="{GROUND_D}"/>'
               f'<g transform="translate({pad_x},{pad_y})">{body}</g>', "encore")


TEXT_AMBER_L = C["brand"]["amber-text"]["light"]
assets = {
    "mark.svg": svg("0 0 100 100", mark_body(INK_L, AMBER_L), "encore mark"),
    "mark-reversed.svg": svg("0 0 100 100", mark_body(INK_D, AMBER_D), "encore mark"),
    "mark-mono.svg": svg("0 0 100 100", mark_body("currentColor", "currentColor"), "encore mark"),
    "favicon.svg": tile(GROUND_D, favicon_body(INK_D, AMBER_D), "encore", radius=20),
    "icon-dark.svg": tile(GROUND_D, mark_body(INK_D, AMBER_D), "encore", scale=0.78),
    "icon-light.svg": tile(GROUND_L, mark_body(INK_L, AMBER_L), "encore", scale=0.78),
    "wordmark.svg": svg(f"0 0 {W} {H}", word_body(INK_L, TEXT_AMBER_L), "encore"),
    "wordmark-dark.svg": svg(f"0 0 {W} {H}", word_body(INK_D, AMBER_D), "encore"),
    "lockup-horizontal.svg": lockup(True, INK_L, AMBER_L, TEXT_AMBER_L),
    "lockup-horizontal-dark.svg": lockup(True, INK_D, AMBER_D, AMBER_D),
    "lockup-stacked.svg": lockup(False, INK_L, AMBER_L, TEXT_AMBER_L),
    "banner.svg": banner(),
}
os.makedirs(OUT, exist_ok=True)
for name, content in assets.items():
    with open(os.path.join(OUT, name), "w") as f:
        f.write(content)

# ---- PNGs ----
if shutil.which("rsvg-convert"):
    for src, out, size in [("favicon.svg", "favicon-16.png", 16), ("favicon.svg", "favicon-32.png", 32),
                           ("icon-dark.svg", "icon-512.png", 512), ("mark.svg", "mark-512.png", 512),
                           ("mark-reversed.svg", "mark-reversed-512.png", 512)]:
        subprocess.run(["rsvg-convert", "-w", str(size), "-h", str(size), os.path.join(OUT, src),
                        "-o", os.path.join(OUT, out)], check=True)
    # The player's Now Playing artwork, when a song has no cover: bars on nothing, dark
    # for light mode and light for dark mode.
    keys = os.path.join(os.path.dirname(OUT), "..", "app", "internal", "mediakeys")
    for src, out in [("mark-512.png", "mark-light-mode.png"), ("mark-reversed-512.png", "mark-dark-mode.png")]:
        shutil.copyfile(os.path.join(OUT, src), os.path.join(keys, out))
else:
    print("rsvg-convert not found: SVGs built, PNGs skipped")
print("built", len(assets), "SVGs in", OUT)
