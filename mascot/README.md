# Kern, the envfarm mascot

<p align="center">
<img src="poses/default.png" alt="Kern, the envfarm mascot: a seedling peeking out of a wooden crate" width="128">
<img src="poses/forking.png" alt="Kern forking: one seed, two identical sprouts in two crates" width="128">
<img src="poses/replaying.png" alt="Kern replaying, with a rewind sign" width="128">
<img src="poses/sleeping.png" alt="Kern asleep, with its eyes shut" width="128">
</p>

<p align="center">Kern rhymes with "fern". It is the German word for the pip of a fruit.</p>

This page is the style guide for Kern: the story, the palette, the sizes, the rules, the files and how to edit them.
Kern follows the pixel rules of Snib, the [agentbox](https://github.com/dbabi/agentbox) mascot, with its own character
and palette.

## Story

Kern is a seedling with a green head shaped like a gumdrop. Two wide seed leaves grow from a short stem on top of its
head. Kern peeks over the front plank of a small pine crate full of soil. "Kern" is the German and Dutch word for the
seed of a fruit: an apple pip is an "Apfelkern". The English word "kernel" means "little seed". So the name is also a
nod to the Linux kernel features that seal off each crate.

Every episode, Kern sprouts in a fresh copy of the same crate. The label on the front plank is its seed number.
Kern's leaves grow up and out of the crate, but its roots never leave the soil. The only thing that crosses the crate
wall is one tape, which records each call to the outside. Its sunshine is CPU time, in a fixed ration. A grader that
Kern never sees scores it after it has grown. Plant the same seed and Kern grows the same sprout, leaf for leaf, so
every replay ends with the same result digest.

Each part of the story is a feature that works today. [What envfarm does](../README.md#what-envfarm-does) lists them.

## Palette

Ten colors and transparent. Every file in [Use these](#use-these) uses only these. The key is the character that
stands for the color in the grid JSON files.

| Key | Hex | Name | Use |
|---|---|---|---|
| `o` | `#2e2117` | Umber ink | The 1 px outline of the leaves, stem, head, crate and props. Eyes, mouth and the 7 on the label. The outline of the wordmark letters and the holes in them. |
| `h` | `#fff6dc` | Cream highlight | Eye catchlights, the glint on the head and on the left leaf, and the label on the crate. Background of the banner and the social preview. The ring of the ring version, where its key is `r`. |
| `l` | `#b4e86a` | Sprout | Head fill, the lit top half of each leaf and the lit left side of the stem. The lit top edge of each wordmark letter. |
| `g` | `#6cc24a` | Leaf | The lower half of each leaf, the shaded tip of the right leaf, the shaded right side of the stem, and the right edge and lower band of the head. Wordmark fill. |
| `G` | `#2f8040` | Leaf shade | The bottom edge of each leaf. The 1 px signs in the poses: the rewind sign, the Zs and the runners in forking. The tagline. |
| `w` | `#f2c47e` | Pine light | The lit top row of each plank, the left post and the top of the left back corner. The glint on the seed in forking. The drop shadow of the wordmark and the shadow under the crate in the banner and the social preview. |
| `W` | `#cf8f4e` | Pine | Plank faces, the inner sides of the posts and the top of the right back corner. |
| `b` | `#965a30` | Pine shade | The shaded right post and the bottom row of the crate. The seed in forking. |
| `d` | `#5e3a22` | Soil | The soil in the two back corners of the crate. |
| `p` | `#ff8e7c` | Coral blush | Cheeks. Avatar background. |
| `.` | transparent | | Background. |

Light comes from the top-left. The top halves of the leaves, the glints and the left post are lit. The bottom edges of
the leaves, the right side of the head and the right post are in shade. The outline is Umber ink, not pure black.

## Sizes

Every art pixel must cover a whole number of screen pixels. So show Kern only at a whole-number multiple of its grid.

| Art | Show it at | Files |
|---|---|---|
| 16 × 16 grid | 16 px | `icons/favicon-16.png` |
| 32 × 32 grid | 32 px or any multiple: 64, 96, 128, 256, 512 | `icons/favicon-32.png`, `icons/icon-*.png`, `envfarm-mascot.png`, `poses/`, `master/grid32-ring.png` |
| Banner, 160 × 40 grid | 640 px wide (4x) in a README. The file is 1280 × 320 (8x). | `banner.png` |
| Social preview, 160 × 80 grid | Upload as is: 1280 × 640 (8x). | `social-preview.png` |

- **No CSS (GitHub READMEs and wikis):** use a PNG at least as big as the display size. Set `width` to the PNG width
  divided by a whole number. For the 512 px files, that is 256, 128, 64 or 32. Never set `width` larger than the PNG.
- **With CSS:** add `image-rendering: pixelated;` before you scale a PNG up. The SVGs scale without blur, but they
  have no fixed size: always set `width` and `height`, as a multiple of the grid.
- **Minimum size:** 16 px, with the 16 grid. Never show the 32 grid below 32 px. Never make a small icon by shrinking
  the 32 grid: use `icons/favicon-16.png`. The poses have no 16 px version, so their minimum is 32 px. The banner
  minimum is 320 px wide (2x). Smaller, the tagline does not read.
- **Clear space:** leave at least 4 art pixels of empty space on every side, counted from the outermost art pixel. At
  4x that is 16 px. Every 32-grid file except the ring version already has at least 1 empty art pixel on each side,
  so a margin of 3 art pixels around the image is enough: 12 px at 4x. The ring reaches the top and bottom edges of
  its image, so give it the full 4. `favicon-16.png` and the avatar fill their tile on purpose, so this rule does
  not apply to them. The other icons keep the 32 grid's 1 px border, so the 3-pixel margin applies to them.

```html
<!-- GitHub README: the 512 px PNG at a quarter, 4 screen px per art pixel -->
<img src="mascot/envfarm-mascot.png" alt="Kern, the envfarm mascot: a seedling peeking out of a wooden crate" width="128">

<!-- top of a README: the banner at half size, 4 screen px per art pixel -->
<img src="mascot/banner.png" alt="envfarm: reproducible sandboxes for agent episodes" width="640">

<!-- favicons -->
<link rel="icon" type="image/png" sizes="16x16" href="favicon-16.png">
<link rel="icon" type="image/png" sizes="32x32" href="favicon-32.png">
```

## Do

- Use the files as they are, at the sizes above.
- Put Kern on a flat background: transparent, white, GitHub dark, or a palette color. The banner uses Cream highlight
  `#fff6dc`. The avatar uses Coral blush `#ff8e7c`.
- Use the ring version, `master/grid32-ring.png`, on dark pages, photos, busy backgrounds and stickers. On GitHub dark
  the ink outline is close to the page color (1.2:1), so the edges of the crate and the leaves fade. The ring keeps
  them.
- Pick the pose that fits the message. The [file list](#use-these) says what each pose is for.
- Write alt text that names Kern as the mascot, for example
  `alt="Kern, the envfarm mascot: a seedling peeking out of a wooden crate"`. "Kern" alone can read as the typography
  term.

## Do not

- Do not smooth. No bilinear or bicubic resizing, no anti-aliasing, no blur. Do not save as JPEG or another lossy
  format: use PNG or SVG.
- Do not scale by a fraction, such as 1.5x or `width="100"`. Do not stretch: both axes get the same scale.
- Do not recolor. Use no color outside the palette: no tints, gradients, opacity, filters, drop shadows or glows.
- Do not flip or rotate Kern. The light comes from the top-left, and the shade sits on the right.
- Do not change Kern. Keep the two leaves, the cheeks, the crate and the label with its 7. Put no other text or logo
  on the crate.

## Files

### Use these

| File | Size (px) | For |
|---|---|---|
| `envfarm-mascot.png` | 512 × 512 | The main image. Show it at `width="128"`. |
| `envfarm-mascot.svg` | 32 × 32 viewBox | Web pages that size it with CSS. |
| `banner.png` | 1280 × 320 | Top of the main README, at `width="640"`. Transparent rounded corners. |
| `social-preview.png` | 1280 × 640 | GitHub repo Settings, Social preview. Four identical Kerns in identical crates. Fully opaque, because some sites draw transparency as black. |
| `icons/favicon-16.png` | 16 × 16 | Browser tab. Drawn from the 16 grid. |
| `icons/favicon-32.png` | 32 × 32 | Browser tab on high-density screens. |
| `icons/icon-64.png`, `icon-128.png`, `icon-256.png` | 64, 128, 256 | App and document icons: the 32 grid at 2x, 4x and 8x. |
| `icons/avatar-460.png` | 460 × 460 | GitHub org or bot avatar. Kern at 11x on Coral blush, centred so the circle crop keeps all of it. |
| `poses/default.png`, `.svg` | 512 × 512 | The default. Same pixels as `envfarm-mascot.png`. |
| `poses/forking.png`, `.svg` | 512 × 512 | Snapshots and forks. One seed, and two identical sprouts in crates of their own. Drawn from the 16 grid. |
| `poses/replaying.png`, `.svg` | 512 × 512 | Tapes, replays and reproducible results. A rewind sign. |
| `poses/sleeping.png`, `.svg` | 512 × 512 | Idle, standby and empty states. Eyes shut, Zs. |
| `master/grid32-ring.png`, `.svg` | 512 × 512 | Die-cut version with a 1 px Cream highlight ring, for dark and busy backgrounds. |

### Sources

| File | What it is |
|---|---|
| `master/grid32.json` | **The master:** Kern on the 32 grid. Every file in the list above comes from it, except `favicon-16.png` and the forking pose. |
| `master/grid16.json` | The 16 grid master, drawn on its own for `favicon-16.png` and the two sprouts in the forking pose. |
| `master/build.py` | Checks both masters against the [drawing rules](#drawing-rules), makes `grid32-ring.json`, and renders the masters and `master/review.png`. |
| `master/grid32-ring.json` | The ring version: the master plus a 1 px `r` (`#fff6dc`) on every empty pixel that touches the art, corners included. `master/build.py` writes it. |
| `tools/px.py` | Renders a grid JSON to PNG and SVG. |
| `tools/sheet.py` | Helpers the build scripts share: render and check, lint a grid, draw review sheets. |
| `icons/build.py` | Makes `icons/` and `envfarm-mascot.png` and `.svg`. |
| `poses/build.py` | Makes `poses/*.json`, `.png` and `.svg`, and `poses/review/sheet.png`. |
| `banner-src/build.py` | Makes `banner.png`, `social-preview.png` and `banner-src/preview.png`. It draws the wordmark and tagline letters as pixels. |
| `poses/*.json`, `banner-src/*.json`, `master/grid32-ring.json` | Grids that the scripts write. Do not edit them: the next build overwrites them. |

Each build script reads back every PNG and SVG in [Use these](#use-these) that it writes, and checks it against its
grid, pixel by pixel. It stops at the first pixel that does not match. It also checks the colors of its review images.

`master/grid32.png`, `grid32.svg`, `grid16.png` and `grid16.svg` are renders of the masters at 16x, for review.

### Review images

| File | Shows |
|---|---|
| `master/review.png` | The two masters and the ring version at 1x, 2x and 4x on white and GitHub dark, and as solid silhouettes. |
| `icons/preview-icons.png` | Each icon at 1x on white, GitHub dark and light and dark browser tab bars. The favicons also at 4x. |
| `icons/preview-avatar.png` | The avatar at half size, 40 px and 20 px, square and circle-cropped, on GitHub light and dark. The small sizes are box-filtered, as a browser shows them, so this image holds blended colors. |
| `poses/review/sheet.png` | Each pose at 1x, 2x and 4x on white and GitHub dark, and as a solid silhouette. |
| `banner-src/preview.png` | The banner at 640 px on a light and a dark README, and the social preview. |

The review images hold only palette colors and the page colors they draw on, except `icons/preview-avatar.png`.

## Edit the art

Run every command from this folder. The tools are Python 3 with the standard library only. `-I` runs Python in
isolated mode: files in the current folder and `PYTHON*` environment variables cannot change what runs. The scripts
find their files from their own location, so a new copy of the repo needs no change.

### Grid format

```json
{
  "palette": {".": "transparent", "o": "#2e2117", "l": "#b4e86a"},
  "rows": [".oo.", "ollo", ".oo."]
}
```

One character is one pixel. Every row must have the same width, and every character must be a palette key.

### Render

```sh
python3 -I tools/px.py master/grid32.json /tmp/kern            # /tmp/kern.png at 16x (512 px) and /tmp/kern.svg
python3 -I tools/px.py master/grid32.json /tmp/kern --scale 1  # real size
```

`--scale` sets the PNG scale. The default is 16. It stops with an error such as `row 3 has width 31, want 32` or
`row 3: char 'x' not in palette`.

### Change Kern

1. Edit `master/grid32.json`. If the change must show at 16 px, edit `master/grid16.json` too.
2. Check the masters, and remake the ring version and the master renders:

   ```sh
   python3 -I master/build.py
   ```

   It stops if a master breaks a drawing rule, for example a stray pixel or a color other than ink on the outline.
   If you add a planned single pixel, add it to `SINGLES32` or `SINGLES16` in `master/build.py`.
3. Look at `master/grid32.png` at 16x and at `master/review.png` at 1x: the face must still read at 32 px. The
   silhouette row shows the shape in solid black.
4. Rebuild every file that comes from the masters:

   ```sh
   python3 -I icons/build.py
   python3 -I poses/build.py
   python3 -I banner-src/build.py
   ```

5. Look at the review images: `icons/preview-icons.png`, `icons/preview-avatar.png`, `poses/review/sheet.png` and
   `banner-src/preview.png`.

Before you edit, know this:

- `poses/build.py` paints at fixed pixel positions. If you move the eyes or the mouth, update `EYES` and `MOUTH`
  there. It stops if a stamp lands on a pixel it does not expect.
- The forking pose takes rows 5 to 15 of the 16 grid, adds one row of stem above them and gives them their own
  14 px leaves, `LEAF14` in `poses/build.py`.
- `banner-src/build.py` cuts the art box x 2 to 29, y 1 to 30 out of the 32 grid. If the art grows past it, update
  `ART` there.

### Add a pose

In `poses/build.py`, add a line such as `wave = pose(BASE, (stamp, x, y, ["rows"]), ...)`. In a stamp, `_` keeps the
pixel below it. Add the pose to `POSES`, and add its single pixels to `planned`. Keep the head and the crate where
they are, so that the poses swap in place. Keep the 1 px empty border: the script checks it.

### Drawing rules

- Use only palette colors.
- Light from the top-left: highlights on the top and left, shade on the right and the bottom.
- Draw a 1 px Umber ink outline around the leaves, the stem, the head, the crate and every prop. The 1 px signs in
  the poses and the runners in forking are Leaf shade lines with no outline.
- No anti-aliasing and no stray pixels. A pixel that touches no pixel of its own color, not even at a corner, must be
  a planned detail. In the 32 master the only ones are the two eye catchlights. In the 16 master they are the glint
  and the shaded edges of the leaves, the cheeks and the two back corners of the crate. Some pixels touch their own
  color only at a corner, on purpose: the steps of the outline, the glint on the head, the corners of the mouth, the
  steps of the shade on the right side of the head and the outer ends of the leaf undersides.
- Keep 1 px of empty space around the 32 grid. The ring version needs it.

## License

The art and the code in this folder are part of envfarm and use its license, Apache-2.0. See [LICENSE](../LICENSE).
`tools/px.py` and the build scripts are adapted from the agentbox mascot folder (Apache-2.0, same author). Each of
those files says so in a comment.
