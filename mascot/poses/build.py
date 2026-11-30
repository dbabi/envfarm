"""Poses of Kern, the envfarm mascot: default, forking, replaying and sleeping. Stdlib only.
Run: python3 -I poses/build.py   (from the mascot/ folder; the script finds its paths itself)

default, replaying and sleeping are the 32 master with stamped edits; the crate and the head never move, so these
poses swap in place. forking draws two copies of the 16 master (with narrower leaves and a taller stem) under one seed.
Writes poses/<pose>.json, .png (16x, 512 px) and .svg, each checked pixel by pixel, and poses/review/sheet.png."""
# Adapted from agentbox (github.com/dbabi/agentbox, mascot/poses/build.py), Apache-2.0, same author.
import os, sys
sys.dont_write_bytecode = True
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "tools"))  # -I drops the script dir
from sheet import M, GH_DARK, WHITE, blit, border_empty, check_colours, check_palette, lint, load, render, rgb_pal, save, write_png

OUT = f"{M}/poses"
PAL, BASE = load(f"{M}/master/grid32.json")
_, MINI16 = load(f"{M}/master/grid16.json")
EYES = [(x, y) for y in range(14, 18) for x in (*range(10, 13), *range(19, 22))]
MOUTH = [(14, 18), (17, 18), (15, 19), (16, 19)]


def stamp(g, x0, y0, art, over="."):
    """Paint art onto grid g at x0,y0; '_' keeps the pixel underneath. Each painted pixel must land on a colour in over."""
    for dy, row in enumerate(art):
        for dx, c in enumerate(row):
            if c == "_": continue
            assert g[y0 + dy][x0 + dx] in over, ("stamp lands on", x0 + dx, y0 + dy, g[y0 + dy][x0 + dx])
            g[y0 + dy][x0 + dx] = c


def fill(g, cells, c, over):
    for x, y in cells:
        assert g[y][x] in over, ("fill lands on", x, y, g[y][x])
        g[y][x] = c


def pose(base, *steps):
    g = [list(r) for r in base]
    for f, *a in steps: f(g, *a)
    return ["".join(r) for r in g]


default = pose(BASE)

replaying = pose(BASE,
    (stamp, 24, 9, ["__G__G",   # rewind sign: the tape plays back; 1 px Leaf shade, no outline, like the sleep Zs
                    "_GG_GG",
                    "GGGGGG",
                    "_GG_GG",
                    "__G__G"]),
)

sleeping = pose(BASE,
    (fill, EYES, "l", "ohl"), (fill, MOUTH, "l", "ol"),
    (stamp, 10, 16, ["ooo"], "l"), (stamp, 19, 16, ["ooo"], "l"),  # closed lids
    (stamp, 15, 19, ["oo"], "l"),                                   # small mouth, breathing
    (stamp, 25, 9, ["GGGGG", "___G_", "__G__", "_G___", "GGGGG"]),  # Z, and a smaller z nearer the face
    (stamp, 26, 15, ["GGGG", "__G_", "_G__", "GGGG"]),
)

# forking: one seed, two identical sprouts. Each copy is the 16 master with its leaves cut to 14 px, and one more row of
# stem, so the ink under the leaves does not sit on the eyes like a frown.
LEAF14 = ["..oo........oo..",
          ".ohloo....oollo.",
          ".olllloooolllgo.",
          "..oGglllgllgGo..",
          "...oooolgoooo..."]
MINI = LEAF14 + ["......olgo......"] + MINI16[5:]
SEED = ["_oo_", "owbo", "obbo", "obbo", "_oo_"]  # a pip, lit from the top-left
forking = pose(["." * 32] * 32,
    (stamp, 0, 14, MINI), (stamp, 16, 14, MINI),
    (stamp, 14, 2, SEED),
    (stamp, 15, 7, ["GG", "GG"]), (stamp, 7, 9, ["G" * 18]),           # trunk and bar, Leaf shade, no outline
    (stamp, 7, 10, ["G"] * 6), (stamp, 24, 10, ["G"] * 6),             # one runner down into each sprout's leaves
)

POSES = {"default": default, "forking": forking, "replaying": replaying, "sleeping": sleeping}
assert default == BASE  # the default pose is the master, pixel for pixel
check_palette(PAL)
master_singles = set(lint(PAL, BASE)["singles"])
mini_singles = set(lint(PAL, MINI)["singles"])
planned = {  # the single pixels each pose may have: those of the art it is drawn from, nothing new
    "default": master_singles, "replaying": master_singles, "sleeping": set(),
    "forking": {(x + dx, y + 14) for x, y in mini_singles for dx in (0, 16)} | {(15, 3)},  # + the seed's glint
}
for name, rows in POSES.items():
    f = lint(PAL, rows)
    assert f["size"] == (32, 32), name
    assert border_empty(PAL, rows), (name, "keep the 1 px empty border")
    assert f["edge"] <= {"o", "G"}, (name, f["edge"])  # ink outline; the 1 px G signs and runners have none
    assert set(f["singles"]) == planned[name], (name, sorted(set(f["singles"]) ^ planned[name]))
    save(f"{OUT}/{name}.json", PAL, rows)
    render(f"{OUT}/{name}.json", f"{OUT}/{name}", 16)
    print(f"{name}: {f['drawn']} pixels drawn, {len(f['singles'])} planned single pixels")

# review sheet: each pose at 1x, 2x and 4x on white and GitHub dark, and as a black silhouette
cw, bh = 32 + 64 + 128 + 16, 136
W = len(POSES) * cw
px = [WHITE] * (W * bh) + [GH_DARK] * (W * bh) + [WHITE] * (W * bh)
for band, colours in enumerate((rgb_pal(PAL), rgb_pal(PAL), rgb_pal(PAL, (0, 0, 0)))):
    for i, rows in enumerate(POSES.values()):
        x = i * cw + 4
        for s in (1, 2, 4):
            blit(px, W, colours, rows, x, band * bh + 4, s)
            x += 32 * s + 4
os.makedirs(f"{OUT}/review", exist_ok=True)
write_png(f"{OUT}/review/sheet.png", W, 3 * bh, px)
check_colours(f"{OUT}/review/sheet.png", PAL, [WHITE, GH_DARK, (0, 0, 0)])
print("ok: poses/*.json, .png (512 px) and .svg, pixel-exact; poses/review/sheet.png")
