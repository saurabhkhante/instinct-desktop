import sys
from PIL import Image, ImageDraw, ImageFilter
S = 4096  # draw big, downsample for smooth edges
img = Image.new("RGBA", (S, S), (0, 0, 0, 0))
d = ImageDraw.Draw(img)
# macOS-style rounded square tile (~80% of canvas), dark gradient
m = int(S * 0.098); r = int(S * 0.18)
tile = Image.new("RGBA", (S, S), (0, 0, 0, 0))
g = Image.new("RGBA", (S, S))
gd = ImageDraw.Draw(g)
for y in range(S):
    t = y / S
    gd.line([(0, y), (S, y)], fill=(int(30 - 12*t), int(32 - 12*t), int(44 - 14*t), 255))
mask = Image.new("L", (S, S), 0)
ImageDraw.Draw(mask).rounded_rectangle([m, m, S - m, S - m], radius=r, fill=255)
tile.paste(g, (0, 0), mask)
# soft shadow
sh = Image.new("RGBA", (S, S), (0, 0, 0, 0))
ImageDraw.Draw(sh).rounded_rectangle([m, m + S*0.012, S - m, S - m + S*0.012], radius=r, fill=(0, 0, 0, 110))
sh = sh.filter(ImageFilter.GaussianBlur(S * 0.012))
img = Image.alpha_composite(img, sh); img = Image.alpha_composite(img, tile)
d = ImageDraw.Draw(img)
blue = (51, 112, 246, 255)
# speech bubble
bx0, by0, bx1, by1 = S*0.25, S*0.27, S*0.75, S*0.64
d.rounded_rectangle([bx0, by0, bx1, by1], radius=int(S*0.11), fill=blue)
d.polygon([(S*0.33, by1 - S*0.02), (S*0.30, S*0.76), (S*0.46, by1 - S*0.02)], fill=blue)
# four-point spark inside the bubble
cx, cy, R, w = S*0.5, (by0 + by1) / 2, S*0.115, S*0.028
d.polygon([(cx, cy - R), (cx + w, cy - w), (cx + R, cy), (cx + w, cy + w),
           (cx, cy + R), (cx - w, cy + w), (cx - R, cy), (cx - w, cy - w)], fill=(255, 255, 255, 255))
out = img.resize((1024, 1024), Image.LANCZOS)
out.save(sys.argv[1])
out.save(sys.argv[2], sizes=[(16,16),(24,24),(32,32),(48,48),(64,64),(128,128),(256,256)])
