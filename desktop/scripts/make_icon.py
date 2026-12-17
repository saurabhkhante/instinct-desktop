"""App icon: hand-inked orbits seen from above, on warm paper.

Usage: python make_icon.py build/appicon.png build/windows/icon.ico  (needs Pillow)
"""
import math, random, sys
from PIL import Image, ImageDraw, ImageFilter, ImageChops

S = 1024
INK = (28, 26, 25); PAPER = (246, 243, 238)

def brush(mask, pts, width, taper=(0.25, 0.25), seed=0):
    """Paint along a list of points with a round brush whose pressure varies."""
    rnd = random.Random(seed)
    d = ImageDraw.Draw(mask)
    segs = []
    total = 0
    for a, b in zip(pts, pts[1:]):
        l = math.hypot(b[0] - a[0], b[1] - a[1]); segs.append((a, b, l)); total += l
    ph = [rnd.uniform(0, math.tau) for _ in range(4)]
    run = 0
    for a, b, l in segs:
        n = max(2, int(l / 1.5))
        for i in range(n):
            t = (run + l * i / n) / total
            x = a[0] + (b[0] - a[0]) * i / n; y = a[1] + (b[1] - a[1]) * i / n
            p = 1.0
            if taper[0] and t < taper[0]: p = (t / taper[0]) ** 0.6
            if taper[1] and t > 1 - taper[1]: p = min(p, ((1 - t) / taper[1]) ** 0.8)
            p = 0.22 + 0.78 * p
            r = width / 2 * p * (1 + 0.10 * math.sin(t * 23 + ph[0]) + 0.06 * math.sin(t * 61 + ph[1]))
            d.ellipse([x - r, y - r, x + r, y + r], fill=255)
        run += l

def arc(cx, cy, r, a0, a1, n=220, squash=1.0, drift=0.0):
    return [(cx + math.cos(a0 + (a1 - a0) * i / n) * r * (1 + drift * i / n), cy + math.sin(a0 + (a1 - a0) * i / n) * r * squash * (1 + drift * i / n)) for i in range(n + 1)]

def finish(mask, seed):
    rnd = random.Random(seed)
    mask = mask.filter(ImageFilter.GaussianBlur(2.2)).point(lambda v: 255 if v > 118 else 0)
    dry = Image.new("L", (S, S), 255); dd = ImageDraw.Draw(dry)
    for _ in range(1500):
        x, y = rnd.uniform(0, S), rnd.uniform(0, S); r = rnd.uniform(0.8, 2.6)
        dd.ellipse([x - r, y - r * rnd.uniform(0.3, 1), x + r, y + r], fill=0)
    mask = ImageChops.multiply(mask, dry).filter(ImageFilter.GaussianBlur(0.5))
    paper = Image.new("RGB", (S, S), PAPER)
    grain = Image.effect_noise((S, S), 9).filter(ImageFilter.GaussianBlur(0.6))
    paper = ImageChops.multiply(paper, Image.merge("RGB", [grain.point(lambda v: 232 + v // 11)] * 3))
    art = Image.composite(Image.new("RGB", (S, S), INK), paper, mask)
    m = int(S * 0.098); rad = int(S * 0.18)
    tile = Image.new("L", (S, S), 0); ImageDraw.Draw(tile).rounded_rectangle([m, m, S - m, S - m], radius=rad, fill=255)
    out = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    sh = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    ImageDraw.Draw(sh).rounded_rectangle([m, m + 12, S - m, S - m + 12], radius=rad, fill=(0, 0, 0, 90))
    out = Image.alpha_composite(out, sh.filter(ImageFilter.GaussianBlur(12)))
    out.paste(art, (0, 0), tile)
    return out

c = S / 2
def disc(mask, x, y, r, seed, fill=255):
    """A hand-inked disc: not quite round."""
    rnd = random.Random(seed); ph = [rnd.uniform(0, math.tau) for _ in range(3)]
    pts = []
    for i in range(360):
        u = i / 360 * math.tau
        k = 1 + 0.022 * math.sin(3 * u + ph[0]) + 0.014 * math.sin(7 * u + ph[1]) + 0.008 * math.sin(13 * u + ph[2])
        pts.append((x + math.cos(u) * r * k, y + math.sin(u) * r * k * 0.985))
    ImageDraw.Draw(mask).polygon(pts, fill=fill)

def F(mask):  # three orbits seen from above, a world on each
    for r, a0, sd in [(110, 30, 18), (210, 200, 19), (310, 110, 20)]:
        brush(mask, arc(c, c, r, math.radians(a0 + 14), math.radians(a0 + 346)), 15, (0.12, 0.12), sd)
    disc(mask, c, c, 44, 21)
    for r, a0, rr, sd in [(110, 30, 30, 22), (210, 200, 44, 23), (310, 110, 36, 24)]:
        disc(mask, c + math.cos(math.radians(a0)) * r, c + math.sin(math.radians(a0)) * r, rr, sd)

if __name__ == "__main__":
    mask = Image.new("L", (S, S), 0)
    F(mask)
    img = finish(mask, 70)
    img.save(sys.argv[1])
    img.save(sys.argv[2], sizes=[(16, 16), (24, 24), (32, 32), (48, 48), (64, 64), (128, 128), (256, 256)])
