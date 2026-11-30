"""Icon set for Kern, the envfarm mascot, from the masters in master/. Stdlib only.
Run: python3 -I icons/build.py   (from the mascot/ folder; the script finds its paths itself)

Writes, and checks pixel by pixel against the grid:
  icons/favicon-16.png            the 16 grid at 1x
  icons/favicon-32.png            the 32 grid at 1x
  icons/icon-64, -128, -256.png   the 32 grid at 2x, 4x and 8x
  icons/avatar-460.png            the 32 grid at 11x on Coral, centred on the art, inside GitHub's circle crop
  envfarm-mascot.png and .svg     the 32 grid at 16x (512 px), and as SVG
Also writes two review images: icons/preview-icons.png and icons/preview-avatar.png."""
# Adapted from agentbox (github.com/dbabi/agentbox, mascot/icons/build.py), Apache-2.0, same author.
import json, math, os, subprocess, sys
sys.dont_write_bytecode = True
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "tools"))  # -I drops the script dir
from sheet import M, GH_DARK, WHITE, check_colours, check_png, load, render, write_png

OUT = f"{M}/icons"
G16, G32 = f"{M}/master/grid16.json", f"{M}/master/grid32.json"
AV_N, AV_S, AV_BG = 460, 11, "p"  # avatar size, whole-number scale, palette key of the flat background (Coral)

pal, R32 = load(G32)
pal16, R16 = load(G16)
assert pal16 == pal
made = {"favicon-16": render(G16, f"{OUT}/favicon-16", 1, svg=False),
        "favicon-32": render(G32, f"{OUT}/favicon-32", 1, svg=False)}
for s in (2, 4, 8):
    made[f"icon-{32 * s}"] = render(G32, f"{OUT}/icon-{32 * s}", s, svg=False)
render(G32, f"{M}/envfarm-mascot", 16)

# avatar: centre the art's bounding box (not the 32 canvas), so Kern sits on the centre line of the circle
art = [(x, y) for y, r in enumerate(R32) for x, c in enumerate(r) if pal[c] != "transparent"]
bx0, bx1 = min(x for x, _ in art), max(x for x, _ in art)
by0, by1 = min(y for _, y in art), max(y for _, y in art)
ox = (AV_N - (bx1 - bx0 + 1) * AV_S) // 2 - bx0 * AV_S
oy = (AV_N - (by1 - by0 + 1) * AV_S) // 2 - by0 * AV_S
assert ox >= 0 and oy >= 0 and ox + 32 * AV_S <= AV_N and oy + 32 * AV_S <= AV_N
# GitHub shows user avatars as circles: every corner of every art pixel must sit 8 px or more inside the circle
far = max(math.hypot(ox + (x + dx) * AV_S - AV_N / 2, oy + (y + dy) * AV_S - AV_N / 2) for x, y in art for dx in (0, 1) for dy in (0, 1))
assert far <= AV_N / 2 - 8, far
cells = [[AV_BG] * AV_N for _ in range(AV_N)]
for x, y in art:
    for dy in range(AV_S):
        cells[oy + y * AV_S + dy][ox + x * AV_S:ox + (x + 1) * AV_S] = R32[y][x] * AV_S
tmp = f"{OUT}/.avatar-460.json"
json.dump({"palette": pal, "rows": ["".join(r) for r in cells]}, open(tmp, "w"))
subprocess.run([sys.executable, "-I", f"{M}/tools/px.py", tmp, f"{OUT}/avatar-460", "--scale", "1"], check=True)
os.remove(tmp)
os.remove(f"{OUT}/avatar-460.svg")  # px.py always writes an SVG; the avatar needs none
made["avatar-460"] = check_png(f"{OUT}/avatar-460.png", pal, R32, AV_S, ox, oy, (AV_N, AV_N), AV_BG)
print(f"avatar: scale {AV_S}, offset ({ox},{oy}), farthest art corner {far:.1f} px from the centre (circle r={AV_N // 2})")

# review: each icon at 1x on white, GitHub dark, and light and dark browser tab bars; the favicons also at 4x
BGS = [WHITE, GH_DARK, (222, 225, 230), (53, 54, 58)]
items = [("favicon-16", 1), ("favicon-16", 4), ("favicon-32", 1), ("favicon-32", 4), ("icon-64", 1), ("icon-128", 1), ("icon-256", 1)]
W = sum(made[n][0] * s for n, s in items) + 8 * (len(items) + 1)
BH = 256 + 16
img = [bg for bg in BGS for _ in range(W * BH)]
for bi in range(len(BGS)):
    x0 = 8
    for n, s in items:
        w, h, p = made[n]
        for y in range(h * s):
            for x in range(w * s):
                r, g, b, a = p[(y // s) * w + x // s]
                if a: img[(bi * BH + 8 + y) * W + x0 + x] = (r, g, b)
        x0 += w * s + 8
write_png(f"{OUT}/preview-icons.png", W, BH * len(BGS), img)
check_colours(f"{OUT}/preview-icons.png", pal, BGS)


def shrink(p, n, m):
    """box filter from n x n to m x m, the way a browser shows a large avatar small (this review image only)"""
    out = []
    for y in range(m):
        for x in range(m):
            y0, y1, x0, x1 = y * n / m, (y + 1) * n / m, x * n / m, (x + 1) * n / m
            acc, wsum = [0, 0, 0], 0
            for yy in range(int(y0), min(n, math.ceil(y1))):
                wy = min(y1, yy + 1) - max(y0, yy)
                for xx in range(int(x0), min(n, math.ceil(x1))):
                    wgt = wy * (min(x1, xx + 1) - max(x0, xx))
                    acc = [a + wgt * v for a, v in zip(acc, p[yy * n + xx][:3])]
                    wsum += wgt
            out.append(tuple(round(a / wsum) for a in acc))
    return out


# review: the avatar at half size, then at 40 px and 20 px (GitHub's list sizes), square and in a circle, on both themes
_, _, ap = made["avatar-460"]
sizes = [230, 40, 20]
small = {m: shrink(ap, AV_N, m) for m in sizes}
AW = 8 + sum(2 * (m + 8) for m in sizes)
AH = 2 * (230 + 16)
av = [WHITE] * (AW * AH // 2) + [GH_DARK] * (AW * AH // 2)
for band in (0, 1):
    x0, y0 = 8, band * (AH // 2) + 8
    for m in sizes:
        for y in range(m):
            for x in range(m):
                c = small[m][y * m + x]
                av[(y0 + y) * AW + x0 + x] = c
                if math.hypot(x + .5 - m / 2, y + .5 - m / 2) <= m / 2:
                    av[(y0 + y) * AW + x0 + m + 8 + x] = c
        x0 += 2 * (m + 8)
write_png(f"{OUT}/preview-avatar.png", AW, AH, av)
print("ok:", ", ".join(f"{n} {v[0]}px" for n, v in made.items()), "+ envfarm-mascot 512px and .svg, all pixel-exact")
