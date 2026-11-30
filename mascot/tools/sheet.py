"""Shared helpers for the build scripts of Kern, the envfarm mascot. Stdlib only.

load and save grids, render them with tools/px.py, read the PNGs back, check every output pixel and every SVG rect
against the grid and its palette, lint a grid against the drawing rules in mascot/README.md, and draw review sheets.
"""
# write_png, blit and read_png adapted from agentbox (github.com/dbabi/agentbox, mascot/tools/sheet.py and mascot/icons/build.py), Apache-2.0, same author.
import json, os, re, struct, subprocess, sys, zlib

TOOLS = os.path.dirname(os.path.abspath(__file__))
M = os.path.dirname(TOOLS)  # the mascot/ dir
N4 = ((1, 0), (-1, 0), (0, 1), (0, -1))
N8 = tuple((a, b) for a in (-1, 0, 1) for b in (-1, 0, 1) if a or b)
WHITE, GH_DARK = (255, 255, 255), (13, 17, 23)  # GitHub light and dark page colours, for review sheets only


def load(path):
    g = json.load(open(path))
    return g["palette"], g["rows"]


def save(path, pal, rows):
    with open(path, "w") as f:
        json.dump({"palette": pal, "rows": rows}, f, indent=1)
        f.write("\n")


def rgba(v):
    return (0, 0, 0, 0) if v == "transparent" else tuple(int(v[i:i + 2], 16) for i in (1, 3, 5)) + (255,)


def rgb_pal(pal, solid=None):
    """palette key -> (r, g, b) or None for transparent; solid paints every colour one colour (a silhouette)"""
    return {k: None if v == "transparent" else (solid or rgba(v)[:3]) for k, v in pal.items()}


def write_png(path, w, h, px):
    """px: flat list of (r, g, b), row by row"""
    raw = b"".join(b"\x00" + bytes(c for p in px[y * w:(y + 1) * w] for c in p) for y in range(h))
    ck = lambda t, d: struct.pack(">I", len(d)) + t + d + struct.pack(">I", zlib.crc32(t + d) & 0xffffffff)
    open(path, "wb").write(b"\x89PNG\r\n\x1a\n" + ck(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0))
                           + ck(b"IDAT", zlib.compress(raw, 9)) + ck(b"IEND", b""))


def blit(px, W, pal, rows, x0, y0, s):
    """paint rows at scale s onto the flat RGB list px of width W; pal from rgb_pal (None = skip)"""
    for y, r in enumerate(rows):
        for x, c in enumerate(r):
            col = pal[c]
            if col is None: continue
            for dy in range(s):
                i = (y0 + y * s + dy) * W + x0 + x * s
                px[i:i + s] = [col] * s


def read_png(path):
    """reads px.py and write_png output only: 8-bit RGBA or RGB, no interlace, filter 0 on every row"""
    d = open(path, "rb").read()
    w, h, depth, ctype, _, _, lace = struct.unpack(">IIBBBBB", d[16:29])
    assert depth == 8 and ctype in (2, 6) and lace == 0, path
    n = 4 if ctype == 6 else 3
    idat, i = b"", 8
    while i < len(d):
        k = struct.unpack(">I", d[i:i + 4])[0]
        if d[i + 4:i + 8] == b"IDAT": idat += d[i + 8:i + 8 + k]
        i += 12 + k
    raw, st = zlib.decompress(idat), n * w + 1
    assert all(raw[y * st] == 0 for y in range(h)), path
    px = [tuple(raw[y * st + 1 + n * x:y * st + 1 + n * x + n]) for y in range(h) for x in range(w)]
    return w, h, px if n == 4 else [p + (255,) for p in px]


def check_png(path, pal, rows, scale, ox=0, oy=0, size=None, bg=None):
    """Every PNG pixel must equal the palette colour of the grid cell it maps to (whole-number scale and offset),
    or bg (a palette key) outside the art. Returns (w, h, px)."""
    gw, gh = len(rows[0]), len(rows)
    w, h, p = read_png(path)
    want_size = size or (gw * scale, gh * scale)
    assert (w, h) == want_size, (path, w, h, want_size)
    colours = {k: rgba(v) for k, v in pal.items()}
    for y in range(h):
        for x in range(w):
            gx, gy = (x - ox) // scale, (y - oy) // scale
            inside = x >= ox and y >= oy and gx < gw and gy < gh
            want = colours[rows[gy][gx]] if inside else (0, 0, 0, 0)
            if bg and want[3] == 0: want = colours[bg]
            assert p[y * w + x] == want, (path, x, y, p[y * w + x], want)
    return w, h, p


def check_svg(path, pal, rows):
    """The SVG must be the grid: one viewBox unit per art pixel, crisp edges, and its rects must repaint the grid exactly."""
    s = open(path).read()
    gw, gh = len(rows[0]), len(rows)
    assert s.startswith(f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {gw} {gh}" shape-rendering="crispEdges">'), path
    key = {v.lower(): k for k, v in pal.items() if v != "transparent"}
    tr = next(k for k, v in pal.items() if v == "transparent")
    got = [[tr] * gw for _ in range(gh)]
    rects = re.findall(r'<rect x="(\d+)" y="(\d+)" width="(\d+)" height="1" fill="(#[0-9a-fA-F]{6})"/>', s)
    assert len(rects) == s.count("<rect"), path  # no rect in another form
    for x, y, w, fill in rects:
        x, y, w = int(x), int(y), int(w)
        for i in range(x, x + w):
            assert got[y][i] == tr, (path, "overlap", i, y)
            got[y][i] = key[fill.lower()]
    want = [[c if pal[c] != "transparent" else tr for c in r] for r in rows]
    # keys that share a hex (the ring) come back as one key: compare colours, not keys
    assert [[pal[c] for c in r] for r in got] == [[pal[c] for c in r] for r in want], path


def check_colours(path, pal, pages):
    """A review image may hold only palette colours and the page colours it draws on."""
    ok = {rgba(v) for v in pal.values() if v != "transparent"} | {tuple(c) + (255,) for c in pages}
    _, _, p = read_png(path)
    bad = set(p) - ok
    assert not bad, (path, sorted(bad)[:4])


def render(grid_path, out_base, scale, svg=True):
    """px.py grid -> out_base.png at scale (and out_base.svg), then check both against the grid"""
    subprocess.run([sys.executable, "-I", f"{TOOLS}/px.py", grid_path, out_base, "--scale", str(scale)], check=True)
    pal, rows = load(grid_path)
    out = check_png(out_base + ".png", pal, rows, scale)
    if svg: check_svg(out_base + ".svg", pal, rows)
    else: os.remove(out_base + ".svg")  # px.py always writes one
    return out


def lint(pal, rows):
    """facts the drawing rules care about"""
    h, w = len(rows), len(rows[0])
    tr = {k for k, v in pal.items() if v == "transparent"}
    at = lambda x, y: rows[y][x] if 0 <= x < w and 0 <= y < h else next(iter(tr))
    art = [(x, y) for y in range(h) for x in range(w) if rows[y][x] not in tr]
    return {
        "size": (w, h),
        "colours": {pal[rows[y][x]].lower() for x, y in art},
        "bbox": (min(x for x, _ in art), min(y for _, y in art), max(x for x, _ in art), max(y for _, y in art)),
        # a pixel that touches no pixel of its own colour, not even at a corner
        "singles": sorted((x, y) for x, y in art if all(at(x + a, y + b) != rows[y][x] for a, b in N8)),
        # colours on the silhouette edge (touching transparent or the canvas edge)
        "edge": {rows[y][x] for x, y in art if any(at(x + a, y + b) in tr for a, b in N4)},
        "drawn": len(art),
    }


def check_palette(pal):
    """10 colours plus transparent, every colour a 6-digit hex; keys that share a hex are allowed (the ring)"""
    cols = {v.lower() for v in pal.values() if v != "transparent"}
    assert list(pal.values()).count("transparent") == 1, pal
    assert len(cols) <= 10 and all(re.fullmatch(r"#[0-9a-f]{6}", c) for c in cols), cols


def border_empty(pal, rows):
    tr = {k for k, v in pal.items() if v == "transparent"}
    return set(rows[0] + rows[-1] + "".join(r[0] + r[-1] for r in rows)) <= tr
