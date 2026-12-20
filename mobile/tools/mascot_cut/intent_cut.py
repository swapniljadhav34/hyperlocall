"""Cuts the 96 "animated" mascot intents out of the five brand sheets in muscket/animated muscket/.

Same method as the pose cutter (mascot_cut.dart): no redrawing, only trimming, centring and scaling.
Each intent becomes a 512 px transparent WebP, <out dir>/intent_NN.webp. The small Gemini mark in
the bottom-right corner of the sheets is cleared first so it never lands in the last cell.

    python intent_cut.py <sheets dir> <out dir>
"""
import sys
from pathlib import Path

import numpy as np
from PIL import Image
from scipy import ndimage

# Sheet file (in page order), columns, rows, first intent number.
SHEETS = [
    ("Gemini_Generated_Image_2489d02c67e27e5b.png", 5, 4, 1),
    ("Gemini_Generated_Image_2489d02c67e27e5b (1).png", 5, 4, 21),
    ("Gemini_Generated_Image_2489d02c67e27e5b (2).png", 5, 4, 41),
    ("Gemini_Generated_Image_2489d02c67e27e5b (3).png", 5, 4, 61),
    ("Gemini_Generated_Image_2489d02c67e27e5b (4).png", 4, 4, 81),
]
ALPHA_ON = 16
SIZE, FIT = 512, 464


def clear_corner_mark(img: Image.Image) -> None:
    """Clears small separate blobs in the bottom-right corner (a blob joined to a pose stays)."""
    w, h = img.size
    x0, y0 = int(w * 0.88), int(h * 0.88)
    a = np.array(img.getchannel("A"))[y0:, x0:] >= ALPHA_ON
    labels, n = ndimage.label(a, structure=np.ones((3, 3)))
    px = img.load()
    for i, sl in enumerate(ndimage.find_objects(labels), start=1):
        ys, xs = sl
        small = (ys.stop - ys.start) < 110 and (xs.stop - xs.start) < 110
        edge = ys.start == 0 or xs.start == 0
        if small and not edge:
            for y in range(max(0, ys.start - 6), min(a.shape[0], ys.stop + 6)):
                for x in range(max(0, xs.start - 6), min(a.shape[1], xs.stop + 6)):
                    px[x0 + x, y0 + y] = (0, 0, 0, 0)


def main(src: Path, out: Path) -> None:
    out.mkdir(parents=True, exist_ok=True)
    count = 0
    for name, cols, rows, first in SHEETS:
        img = Image.open(src / name).convert("RGBA")
        clear_corner_mark(img)
        cw, ch = img.width / cols, img.height / rows
        n = first
        for r in range(rows):
            for c in range(cols):
                cell = img.crop((int(c * cw), int(r * ch), int((c + 1) * cw), int((r + 1) * ch)))
                box = cell.getchannel("A").point(lambda v: 255 if v >= ALPHA_ON else 0).getbbox()
                if box:
                    cell = cell.crop(box)
                cell.thumbnail((FIT, FIT), Image.Resampling.LANCZOS)
                canvas = Image.new("RGBA", (SIZE, SIZE), (0, 0, 0, 0))
                canvas.paste(cell, ((SIZE - cell.width) // 2, SIZE - cell.height - (SIZE - FIT) // 2), cell)
                canvas.save(out / f"intent_{n:02d}.webp", "WEBP", quality=85, method=6)
                n += 1
                count += 1
    print(f"cut {count} intents into {out}")


if __name__ == "__main__":
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    main(Path(sys.argv[1]), Path(sys.argv[2]))
