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
    gd.line([(0, y), (S, y)], fill=(int(88 - 22*t), int(61 - 16*t), int(58 - 15*t), 255))
mask = Image.new("L", (S, S), 0)
ImageDraw.Draw(mask).rounded_rectangle([m, m, S - m, S - m], radius=r, fill=255)
tile.paste(g, (0, 0), mask)
# soft shadow
sh = Image.new("RGBA", (S, S), (0, 0, 0, 0))
ImageDraw.Draw(sh).rounded_rectangle([m, m + S*0.012, S - m, S - m + S*0.012], radius=r, fill=(0, 0, 0, 110))
sh = sh.filter(ImageFilter.GaussianBlur(S * 0.012))
img = Image.alpha_composite(img, sh); img = Image.alpha_composite(img, tile)
d = ImageDraw.Draw(img)
# one cream four-point spark, the same mark the app uses
cream = (251, 243, 234, 255)
cx = cy = S / 2
R = S * 0.26
pts = []
import math
steps = 64
def arc(p0, c, p1):
    return [((1-t)**2*p0[0] + 2*(1-t)*t*c[0] + t*t*p1[0], (1-t)**2*p0[1] + 2*(1-t)*t*c[1] + t*t*p1[1]) for t in (i/steps for i in range(steps))]
tips = [(cx, cy - R), (cx + R, cy), (cx, cy + R), (cx - R, cy)]
k = R * 0.16  # how far the waist pulls in towards the centre
waist = [(cx + k, cy - k), (cx + k, cy + k), (cx - k, cy + k), (cx - k, cy - k)]
for i in range(4):
    pts += arc(tips[i], waist[i], tips[(i + 1) % 4])
d.polygon(pts, fill=cream)
out = img.resize((1024, 1024), Image.LANCZOS)
out.save(sys.argv[1])
out.save(sys.argv[2], sizes=[(16,16),(24,24),(32,32),(48,48),(64,64),(128,128),(256,256)])
