"""Checks the two masters of Kern, makes the ring version, and renders all three for review. Stdlib only.
Run: python3 -I master/build.py   (from the mascot/ folder; the script finds its paths itself)

The masters are master/grid32.json and master/grid16.json. Edit them by hand. This script stops if one breaks a
drawing rule in mascot/README.md. It writes master/grid32-ring.json, the renders master/grid32, grid16 and
grid32-ring (.png at 16x and .svg, each checked pixel by pixel), and master/review.png."""
# The ring rule and the review sheet layout adapted from agentbox (github.com/dbabi/agentbox, mascot/README.md and mascot/poses/build.py), Apache-2.0, same author.
import os, sys
sys.dont_write_bytecode = True
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "tools"))  # -I drops the script dir
from sheet import M, N8, GH_DARK, WHITE, blit, border_empty, check_colours, check_palette, lint, load, render, rgb_pal, save, write_png

OUT = f"{M}/master"
# The only pixels that touch no pixel of their own colour, not even at a corner. Each one is a planned detail.
SINGLES32 = [(10, 15), (19, 15)]  # the two eye catchlights
SINGLES16 = [(1, 1), (14, 2), (2, 3), (13, 3),  # leaf glint, shaded tip of the right leaf, the two leaf undersides
             (4, 9), (11, 9), (2, 10), (13, 10)]  # cheeks, back corners of the crate
RING = "r"  # key of the ring colour, the same colour as h

pal, g32 = load(f"{OUT}/grid32.json")
pal16, g16 = load(f"{OUT}/grid16.json")
assert pal16 == pal, "the two masters must share one palette"
check_palette(pal)
assert len({v for v in pal.values() if v != "transparent"}) == 10
for name, rows, size, singles in (("grid32", g32, 32, SINGLES32), ("grid16", g16, 16, SINGLES16)):
    f = lint(pal, rows)
    assert f["size"] == (size, size), (name, f["size"])
    assert f["edge"] == {"o"}, (name, "only ink may touch the background", f["edge"])
    assert f["singles"] == sorted(singles), (name, "unplanned single pixels", f["singles"])
    print(f"{name}: {f['size'][0]}x{f['size'][1]}, {len(f['colours'])} colours, art x{f['bbox'][0]}-{f['bbox'][2]} "
          f"y{f['bbox'][1]}-{f['bbox'][3]}, {f['drawn']} pixels drawn")
assert border_empty(pal, g32), "keep 1 px of empty space on every side of the 32 grid"

# ring (die-cut) version: the master plus one ring pixel on every empty pixel that touches the art, corners included
at = lambda x, y: g32[y][x] if 0 <= x < 32 and 0 <= y < 32 else "."
ring = ["".join(RING if g32[y][x] == "." and any(at(x + a, y + b) != "." for a, b in N8) else g32[y][x]
                for x in range(32)) for y in range(32)]
pal_ring = {**pal, RING: pal["h"]}
save(f"{OUT}/grid32-ring.json", pal_ring, ring)
check_palette(pal_ring)

made = {n: render(f"{OUT}/{n}.json", f"{OUT}/{n}", 16) for n in ("grid32", "grid16", "grid32-ring")}

# review sheet: each master at 1x, 2x and 4x on white, on GitHub dark, and as a black silhouette
items = [(g32, pal), (g16, pal), (ring, pal_ring)]
cw = [len(r[0]) * 7 + 16 for r, _ in items]
W, bh = sum(cw), 32 * 4 + 8
px = [WHITE] * (W * bh) + [GH_DARK] * (W * bh) + [WHITE] * (W * bh)
for band in range(3):
    x0 = 0
    for (rows, p), w in zip(items, cw):
        colours = rgb_pal(p, (0, 0, 0) if band == 2 else None)
        x = x0 + 4
        for s in (1, 2, 4):
            blit(px, W, colours, rows, x, band * bh + 4, s)
            x += len(rows[0]) * s + 4
        x0 += w
write_png(f"{OUT}/review.png", W, 3 * bh, px)
check_colours(f"{OUT}/review.png", pal_ring, [WHITE, GH_DARK, (0, 0, 0)])
print("ok: grid32-ring.json; grid32, grid16, grid32-ring .png (16x) and .svg, pixel-exact; review.png")
