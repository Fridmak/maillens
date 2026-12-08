"""Generate the MailLens icon set from one master artwork.

The app icon is a dark rounded tile with a cream letter card inside. Android,
Windows and the PWA share the same proportions, and the Windows .ico is written
by Pillow so the shell reads every frame correctly.
"""

from PIL import Image, ImageDraw
import os

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

INK = (18, 21, 15, 255)
CREAM = (247, 244, 235, 255)
BRASS = (198, 161, 91, 255)
CLEAR = (0, 0, 0, 0)

MASTER = 1024

# The preview shows every generated size as one 128 px frame. The width is
# derived from the frame count, so adding a size cannot clip the last frame.
PREVIEW_SIZES = (16, 20, 24, 32, 48, 64, 128)
PREVIEW_FRAME = 128
PREVIEW_STEP = 138
PREVIEW_PADDING = 10
PREVIEW_HEIGHT = 160


def draw_master(maskable=False):
    image = Image.new("RGBA", (MASTER, MASTER), CLEAR)
    draw = ImageDraw.Draw(image)
    radius = round(MASTER * 0.22)
    draw.rounded_rectangle((0, 0, MASTER - 1, MASTER - 1), radius=radius, fill=INK)

    inset = round(MASTER * (0.24 if maskable else 0.18))
    card = MASTER - 2 * inset
    draw.rounded_rectangle(
        (inset, inset, MASTER - 1 - inset, MASTER - 1 - inset),
        radius=round(card * 0.09), fill=CREAM,
    )

    bar = round(card * 0.095)
    left = inset + round(card * 0.16)
    right = MASTER - inset - round(card * 0.16)
    third = left + round((right - left) * 0.68)
    top = inset + round(card * 0.20)
    gap = round(card * 0.21)
    for index in range(3):
        y = top + index * gap
        end = third if index == 2 else right
        draw.rounded_rectangle((left, y, end, y + bar), radius=bar // 2, fill=INK)
    brass_y = top + 3 * gap
    draw.rounded_rectangle(
        (left, brass_y, left + round((right - left) * 0.45), brass_y + bar),
        radius=bar // 2, fill=BRASS,
    )
    return image


def main():
    master = draw_master()
    maskable = draw_master(maskable=True)

    sizes = [16, 20, 24, 32, 48, 64, 128, 256]
    ico_path = os.path.join(ROOT, "cmd", "maillens", "maillens.ico")
    master.save(ico_path, sizes=[(size, size) for size in sizes])

    assets = os.path.join(ROOT, "internal", "web", "assets")
    for name, size in (("icon-192.png", 192), ("icon-512.png", 512), ("icon-1024.png", 1024)):
        master.resize((size, size), Image.LANCZOS).save(os.path.join(assets, name))
    maskable.resize((512, 512), Image.LANCZOS).save(os.path.join(assets, "icon-maskable-512.png"))

    width = len(PREVIEW_SIZES) * PREVIEW_STEP + PREVIEW_PADDING
    preview = Image.new("RGBA", (width, PREVIEW_HEIGHT), (32, 34, 30, 255))
    x = PREVIEW_PADDING
    for size in PREVIEW_SIZES:
        image = master.resize((size, size), Image.LANCZOS).resize(
            (PREVIEW_FRAME, PREVIEW_FRAME), Image.NEAREST
        )
        preview.alpha_composite(image, (x, 16))
        x += PREVIEW_STEP
    os.makedirs(os.path.join(ROOT, "dist"), exist_ok=True)
    preview.save(os.path.join(ROOT, "dist", "icon-preview.png"))
    print("icon set written")


if __name__ == "__main__":
    main()
