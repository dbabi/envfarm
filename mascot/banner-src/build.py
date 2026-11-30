"""README banner and GitHub social preview for envfarm, with Kern. Stdlib only.
Run: python3 -I banner-src/build.py   (from the mascot/ folder; the script finds its paths itself)

Each image is one pixel grid in the mascot's palette, rendered with tools/px.py --scale 8:
  mascot/banner.png          160x40 grid, 1280x320 px (the 2 px rounded corners are transparent)
  mascot/social-preview.png  160x80 grid, 1280x640 px (fully opaque: some sites draw transparency as black)
Every art pixel is 8x8 screen pixels, including Kern (the 32 master at 1x), so nothing is drawn at another pixel size.
The wordmark and tagline letters are drawn here as pixels. Also writes banner-src/banner.json,
banner-src/social-preview.json and banner-src/preview.png (a README mock on GitHub light and dark)."""
# Adapted from agentbox (github.com/dbabi/agentbox, mascot/banner-src/build.py), Apache-2.0, same author. The a, e and n glyphs and the 3x5 letters A, C to G, I, N, O, R, S and T come from there.
import os, subprocess, sys
sys.dont_write_bytecode = True
sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "tools"))  # -I drops the script dir
from sheet import M, N4, GH_DARK, WHITE, blit, check_colours, check_png, check_palette, load, rgb_pal, save, write_png

SRC = f"{M}/banner-src"
SCALE = 8
PAL, G32 = load(f"{M}/master/grid32.json")
ART = [r[2:30] for r in G32[1:31]]  # Kern's 28x30 art box (the grid has 1 px of empty space round it)
assert all(set(r) - {"."} for r in (ART[0], ART[-1])) and any(r[0] != "." for r in ART) and any(r[-1] != "." for r in ART)
BG, TAG = "h", "G"  # Cream highlight background; tagline in Leaf shade
TAGLINE = ["REPRODUCIBLE SANDBOXES", "FOR AGENT EPISODES"]  # two lines: as one line it is 157 of the 160 columns

# wordmark font: x-height 11, 3 px stems, 2 px bars; (top row relative to the x-height top, rows)
WORD = {
    "a": (0, [".######.", "########", ".....###", ".....###", ".#######", "########", "###..###", "###..###", "###..###",
              "########", ".#######"]),
    "e": (0, [".######.", "########", "###..###", "###..###", "########", "########", "###.....", "###.....", "###.....",
              "########", ".#######"]),
    "n": (0, ["#######.", "########", "###..###", "###..###", "###..###", "###..###", "###..###", "###..###", "###..###",
              "###..###", "###..###"]),
    "v": (0, ["###..###", "###..###", "###..###", "###..###", "###..###", "###..###", "###..###", ".######.", ".######.",
              "..####..", "...##..."]),
    "f": (-5, ["..#####", ".######", ".###...", ".###...", ".###...", "#######", "#######", ".###...", ".###...", ".###...",
               ".###...", ".###...", ".###...", ".###...", ".###...", ".###..."]),
    "r": (0, ["#######.", "########", "###..###", "###.....", "###.....", "###.....", "###.....", "###.....", "###.....",
              "###.....", "###....."]),
    "m": (0, ["######.#####.", "#############", "###..###..###", "###..###..###", "###..###..###", "###..###..###",
              "###..###..###", "###..###..###", "###..###..###", "###..###..###", "###..###..###"]),
}
LETTER_GAP = 3  # body gap: outline, 1 px of background, outline

# tagline font: 3x5 capitals (N is 4 wide); a space is 1 px, so words sit 3 px apart
TINY = {
    "A": [".#.", "#.#", "###", "#.#", "#.#"], "B": ["##.", "#.#", "##.", "#.#", "##."], "C": [".##", "#..", "#..", "#..", ".##"],
    "D": ["##.", "#.#", "#.#", "#.#", "##."], "E": ["###", "#..", "##.", "#..", "###"], "F": ["###", "#..", "##.", "#..", "#.."],
    "G": [".##", "#..", "#.#", "#.#", ".##"], "I": ["###", ".#.", ".#.", ".#.", "###"], "L": ["#..", "#..", "#..", "#..", "###"],
    "N": ["#..#", "##.#", "#.##", "#..#", "#..#"], "O": [".#.", "#.#", "#.#", "#.#", ".#."], "P": ["##.", "#.#", "##.", "#..", "#.."],
    "R": ["##.", "#.#", "##.", "#.#", "#.#"], "S": [".##", "#..", ".#.", "..#", "##."], "T": ["###", ".#.", ".#.", ".#.", ".#."],
    "U": ["#.#", "#.#", "#.#", "#.#", "###"], "X": ["#.#", "#.#", ".#.", "#.#", "#.#"], " ": [".", ".", ".", ".", "."],
}


def ring(pix):
    """4-neighbour outline: convex corners stay cut, as on the mascot"""
    return {(x + dx, y + dy) for x, y in pix for dx, dy in N4} - pix


def fill_holes(pix):
    xs, ys = [x for x, _ in pix], [y for _, y in pix]
    x0, x1, y0, y1 = min(xs) - 1, max(xs) + 1, min(ys) - 1, max(ys) + 1
    outside, todo = set(), [(x0, y0)]
    while todo:
        p = todo.pop()
        if p in outside or p in pix or not (x0 <= p[0] <= x1 and y0 <= p[1] <= y1): continue
        outside.add(p)
        todo += [(p[0] + dx, p[1] + dy) for dx, dy in N4]
    return {(x, y) for x in range(x0, x1 + 1) for y in range(y0, y1 + 1)} - outside


def wordmark(word):
    """green letters lit like the leaves: Leaf fill, Sprout top edges, ink outline and counters, Pine light drop shadow at (1,1)"""
    letters, x = [], 0
    for ch in word:
        top, rows = WORD[ch]
        letters.append({(x + i, top + j) for j, r in enumerate(rows) for i, c in enumerate(r) if c == "#"})
        x += len(rows[0]) + LETTER_GAP
    body = set().union(*letters)
    solid = set().union(*map(fill_holes, letters))
    edge = ring(solid)
    out = {(x + 1, y + 1): "w" for x, y in solid | edge}  # light comes from the top-left
    out.update({p: "o" for p in edge | (solid - body)})
    out.update({(x, y): "l" if (x, y - 1) not in solid else "g" for x, y in body})
    return normalise(out)


def tiny(s):
    out, x = {}, 0
    for ch in s:
        rows = TINY[ch]
        out.update({(x + i, j): TAG for j, r in enumerate(rows) for i, c in enumerate(r) if c == "#"})
        x += len(rows[0]) + 1
    return out


def normalise(d):
    x0, y0 = min(x for x, _ in d), min(y for _, y in d)
    return {(x - x0, y - y0): c for (x, y), c in d.items()}


def size(d):
    return max(x for x, _ in d) + 1, max(y for _, y in d) + 1


def put(cv, d, ox, oy):
    for (x, y), c in d.items():
        assert cv[oy + y][ox + x] in (BG, "w"), ("overlap", ox + x, oy + y)  # nothing lands on art or off the canvas
        cv[oy + y][ox + x] = c


def kern(cv, x, y):
    for i in range(x + 3, x + 27): cv[y + 30][i] = "w"  # shadow under the crate, nudged right (light from the top-left)
    for j, r in enumerate(ART):
        for i, c in enumerate(r):
            if c != ".": cv[y + j][x + i] = c


WM = wordmark("envfarm")
WW, WH = size(WM)
TL = [tiny(s) for s in TAGLINE]
TW, LINE = max(size(t)[0] for t in TL), 7  # tagline width; line pitch: 5 px letters, 2 px of space
GAP = 9  # Kern to the wordmark


def banner():
    W, H = 160, 40
    cv = [[BG] * W for _ in range(H)]
    block_h = WH + 3 + LINE + 5
    x = (W - (28 + GAP + max(WW, TW))) // 2
    y = (H - 30) // 2
    kern(cv, x, y)
    by = y + (30 - block_h) // 2  # wordmark and tagline block centred on Kern
    put(cv, WM, x + 28 + GAP, by)
    for i, t in enumerate(TL): put(cv, t, x + 28 + GAP, by + WH + 3 + i * LINE)
    for cx, cy in ((0, 0), (1, 0), (0, 1)):  # 2 px rounded corners
        for X, Y in ((cx, cy), (W - 1 - cx, cy), (cx, H - 1 - cy), (W - 1 - cx, H - 1 - cy)): cv[Y][X] = "."
    return cv


def social():
    """many isolated, identical episodes: the wordmark over a row of four identical Kerns in identical crates"""
    W, H, n, gap = 160, 80, 4, 4
    cv = [[BG] * W for _ in range(H)]
    top = 6
    put(cv, WM, (W - WW) // 2, top)
    for i, t in enumerate(TL): put(cv, t, (W - size(t)[0]) // 2, top + WH + 3 + i * LINE)
    row_w = n * 28 + (n - 1) * gap
    for i in range(n): kern(cv, (W - row_w) // 2 + i * (28 + gap), H - 6 - 31)
    return cv


def render(name, cv, want, opaque):
    rows = ["".join(r) for r in cv]
    path = f"{SRC}/{name}.json"
    save(path, PAL, rows)
    subprocess.run([sys.executable, "-I", f"{M}/tools/px.py", path, f"{M}/{name}", "--scale", str(SCALE)], check=True)
    os.remove(f"{M}/{name}.svg")  # only the PNG is a deliverable; the JSON re-renders the SVG if one is ever needed
    w, h, _ = check_png(f"{M}/{name}.png", PAL, rows, SCALE)  # pixel-exact: every screen pixel is its grid cell's colour
    assert (w, h) == want, (name, w, h)
    assert not opaque or "." not in "".join(rows), name
    return rows


def preview(banner_rows, social_rows):
    """README mock: the banner at 4 px per art pixel (640 px wide, as the README shows it) on GitHub light and dark,
    and the social preview at 4 px"""
    pal = rgb_pal(PAL)
    s, pad = 4, 24
    bw, bh = 160 * s, 40 * s
    W = bw + 2 * pad
    H = 2 * (bh + 2 * pad) + 80 * s + 2 * pad
    px = [WHITE] * (W * (bh + 2 * pad)) + [GH_DARK] * (W * (H - bh - 2 * pad))
    blit(px, W, pal, banner_rows, pad, pad, s)
    blit(px, W, pal, banner_rows, pad, bh + 3 * pad, s)
    blit(px, W, pal, social_rows, pad, 2 * (bh + 2 * pad) + pad, s)
    write_png(f"{SRC}/preview.png", W, H, px)
    check_colours(f"{SRC}/preview.png", PAL, [WHITE, GH_DARK])


if __name__ == "__main__":
    check_palette(PAL)
    b = render("banner", banner(), (1280, 320), opaque=False)
    s = render("social-preview", social(), (1280, 640), opaque=True)
    preview(b, s)
    print(f"wordmark {WW}x{WH}, tagline {TW} px wide on {len(TL)} lines")
    print("ok: banner.png 1280x320, social-preview.png 1280x640, both pixel-exact; banner-src/preview.png")
