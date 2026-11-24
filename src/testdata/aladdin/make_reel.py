#!/usr/bin/env python3
"""Draws a short animated reel of the folk tale "Aladdin and the Wonderful Lamp".

  aladdin.mp4   24s  one continuous vertical video with six scenes:
                     market, cave, lamp, genie, palace, carpet
  princess.mp4   3s  an extra scene an editor can add
  sorcerer.mp4   3s  another extra scene

The scenes are simple vector drawings made with cairo, so the reel looks like
a story and not like test cards. Each scene is 4 seconds at 30 fps, which is
how story.sh tells takes where they are: takes does not look for shots.

Run:  python3 make_reel.py
"""
import math
import os
import random
import struct
import subprocess
import wave

import cairo

W, H, FPS, RATE = 360, 640, 30, 44100
HERE = os.path.dirname(os.path.abspath(__file__))
TAU = 2 * math.pi


def rgb(h):
    return ((h >> 16) & 255) / 255, ((h >> 8) & 255) / 255, (h & 255) / 255


# ---- drawing helpers ----

def sky(c, top, bottom):
    g = cairo.LinearGradient(0, 0, 0, H)
    g.add_color_stop_rgb(0, *rgb(top))
    g.add_color_stop_rgb(1, *rgb(bottom))
    c.set_source(g)
    c.paint()


def stars(c, t, n=70, seed=1):
    r = random.Random(seed)
    for _ in range(n):
        x, y, size, phase = r.uniform(0, W), r.uniform(0, H * 0.62), r.uniform(0.6, 1.7), r.uniform(0, TAU)
        c.set_source_rgba(1, 1, 0.9, 0.35 + 0.65 * (0.5 + 0.5 * math.sin(t * TAU * 2 + phase)))
        c.arc(x, y, size, 0, TAU)
        c.fill()


def glow(c, x, y, radius, color, alpha):
    g = cairo.RadialGradient(x, y, 0, x, y, radius)
    g.add_color_stop_rgba(0, *rgb(color), alpha)
    g.add_color_stop_rgba(1, *rgb(color), 0)
    c.set_source(g)
    c.arc(x, y, radius, 0, TAU)
    c.fill()


def dunes(c, y, amp, color, phase=0.0):
    c.set_source_rgb(*rgb(color))
    c.move_to(0, H)
    for x in range(0, W + 1, 6):
        c.line_to(x, y + amp * math.sin(x / 60 + phase))
    c.line_to(W, H)
    c.close_path()
    c.fill()


def person(c, x, y, s=1.0, robe=0x1a1a2e, hat=None):
    c.set_source_rgb(*rgb(robe))
    c.move_to(x - 9 * s, y)
    c.line_to(x + 9 * s, y)
    c.line_to(x + 5 * s, y - 30 * s)
    c.line_to(x - 5 * s, y - 30 * s)
    c.close_path()
    c.fill()
    c.arc(x, y - 36 * s, 6 * s, 0, TAU)
    c.fill()
    if hat is not None:
        c.set_source_rgb(*rgb(hat))
        c.arc(x, y - 39 * s, 7 * s, math.pi, 0)
        c.fill()


def domed(c, x, base, w, h, color, dome=None):
    c.set_source_rgb(*rgb(color))
    c.rectangle(x - w / 2, base - h, w, h)
    c.fill()
    c.set_source_rgb(*rgb(dome if dome is not None else color))
    c.arc(x, base - h, w / 2, math.pi, 0)
    c.fill()
    c.rectangle(x - 1, base - h - w / 2 - 10, 2, 12)
    c.fill()


def lamp(c, x, y, s):
    c.set_source_rgb(*rgb(0xf2b705))
    c.save()
    c.translate(x, y)
    c.scale(s, s)
    c.save()                      # body
    c.scale(1, 0.55)
    c.arc(0, 0, 26, 0, TAU)
    c.restore()
    c.fill()
    c.move_to(18, -4)             # spout
    c.curve_to(34, -6, 40, -14, 52, -20)
    c.line_to(54, -15)
    c.curve_to(44, -6, 36, 6, 18, 8)
    c.close_path()
    c.fill()
    c.set_line_width(4)           # handle
    c.arc(-28, -2, 10, 0.4 * math.pi, 1.6 * math.pi)
    c.stroke()
    c.rectangle(-12, 12, 24, 5)   # foot
    c.fill()
    c.arc(0, -15, 5, 0, TAU)      # lid
    c.fill()
    c.set_source_rgb(*rgb(0xffe08a))
    c.save()
    c.scale(1, 0.4)
    c.arc(-6, -10, 9, 0, TAU)
    c.restore()
    c.fill()
    c.restore()


def caption(c, text):
    c.set_source_rgba(0, 0, 0, 0.55)
    c.rectangle(0, H - 92, W, 50)
    c.fill()
    c.select_font_face("DejaVu Sans", cairo.FONT_SLANT_NORMAL, cairo.FONT_WEIGHT_BOLD)
    c.set_font_size(17)
    ext = c.text_extents(text)
    c.set_source_rgb(1, 1, 1)
    c.move_to((W - ext.width) / 2 - ext.x_bearing, H - 61)
    c.show_text(text)


def clock(c, name, seconds):
    """Small source-time stamp, so any frame of an edit can be traced back."""
    c.select_font_face("DejaVu Sans Mono")
    c.set_font_size(11)
    c.set_source_rgba(1, 1, 1, 0.75)
    c.move_to(8, 18)
    c.show_text("%s %05.2f" % (name, seconds))


# ---- scenes: each draws one frame, t runs from 0 to 1 ----

def market(c, t):
    sky(c, 0xf7931e, 0xfdd692)
    glow(c, 250, 250 + 90 * t, 120, 0xfff3c4, 0.9)
    c.set_source_rgb(*rgb(0xfff1b8))
    c.arc(250, 250 + 90 * t, 36, 0, TAU)
    c.fill()
    for x, w, h in [(40, 60, 150), (120, 44, 210), (200, 70, 130), (290, 54, 190), (340, 40, 120)]:
        domed(c, x, 470, w, h, 0x8a4b2a)
    dunes(c, 470, 4, 0x5a2d16)
    for i, color in enumerate([0xc62828, 0x1565c0, 0x2e7d32]):          # stalls
        x = 30 + i * 120
        c.set_source_rgb(*rgb(0x3e2112))
        c.rectangle(x, 500, 80, 46)
        c.fill()
        c.set_source_rgb(*rgb(color))
        c.move_to(x - 8, 500)
        c.line_to(x + 88, 500)
        c.line_to(x + 78, 478)
        c.line_to(x + 2, 478)
        c.close_path()
        c.fill()
    step = abs(math.sin(t * TAU * 5)) * 4
    person(c, -20 + 400 * t, 570 - step, 1.5, robe=0x4527a0, hat=0xffffff)


def cave(c, t):
    sky(c, 0x070b24, 0x1b2a5c)
    stars(c, t, seed=2)
    dunes(c, 500, 10, 0x2a2140, 1.0)
    c.set_source_rgb(*rgb(0x15101f))                                     # rock
    c.move_to(20, 560)
    c.curve_to(40, 300, 150, 230, 190, 240)
    c.curve_to(260, 230, 330, 330, 345, 560)
    c.close_path()
    c.fill()
    pulse = 0.5 + 0.5 * math.sin(t * TAU * 3)
    glow(c, 185, 480, 110, 0xffb300, 0.35 + 0.3 * pulse)
    c.set_source_rgb(*rgb(0x050308))                                     # mouth
    c.move_to(140, 560)
    c.curve_to(140, 430, 230, 430, 230, 560)
    c.close_path()
    c.fill()
    glow(c, 185, 540, 40, 0xffca28, 0.5 + 0.4 * pulse)
    dunes(c, 562, 5, 0x1d1730, 2.0)
    scale = 1.5 - 0.7 * t                                                # walks in, shrinking
    person(c, 40 + 145 * t, 590 - 35 * t, scale, robe=0x4527a0, hat=0xffffff)


def lamp_scene(c, t):
    sky(c, 0x1a0f08, 0x3b2413)
    r = random.Random(7)
    for _ in range(60):                                                  # treasure
        x, y, size = r.uniform(0, W), r.uniform(430, 560), r.uniform(5, 14)
        c.set_source_rgb(*rgb(r.choice([0xc98a00, 0xe0a100, 0xb07500])))
        c.arc(x, y, size, 0, TAU)
        c.fill()
    for i in range(14):                                                  # sparkles
        x, y, phase = r.uniform(20, W - 20), r.uniform(420, 540), r.uniform(0, TAU)
        a = max(0.0, math.sin(t * TAU * 3 + phase))
        c.set_source_rgba(1, 1, 0.8, a)
        c.arc(x, y, 2.2, 0, TAU)
        c.fill()
    pulse = 0.5 + 0.5 * math.sin(t * TAU * 4)
    glow(c, 180, 330, 150 + 30 * pulse, 0xffd54f, 0.55 + 0.25 * pulse)
    c.set_source_rgb(*rgb(0x5d4037))                                     # pedestal
    c.rectangle(130, 372, 100, 70)
    c.fill()
    lamp(c, 172, 345 - 6 * math.sin(t * TAU), 1.5 + 0.2 * t)


def genie(c, t):
    sky(c, 0x12063a, 0x3a1470)
    stars(c, t, n=40, seed=4)
    glow(c, 180, 330, 200, 0x7c4dff, 0.35)
    lamp(c, 170, 540, 1.2)
    grow = min(1.0, t * 1.6)
    for i in range(26):                                                  # smoke tail
        k = i / 25
        if k > grow:
            break
        x = 215 - 35 * k + 22 * math.sin(k * 7 + t * TAU * 2)
        y = 515 - 215 * k
        c.set_source_rgba(*rgb(0x4fc3f7), 0.85)
        c.arc(x, y, 9 + 24 * k, 0, TAU)
        c.fill()
    if grow > 0.55:
        s = (grow - 0.55) / 0.45
        bob = 5 * math.sin(t * TAU * 2)
        cx, cy = 180, 250 + bob
        c.set_source_rgba(*rgb(0x29b6f6), s)
        c.save()                                                         # chest
        c.translate(cx, cy)
        c.scale(1.25, 1)
        c.arc(0, 0, 52 * s, 0, TAU)
        c.restore()
        c.fill()
        c.arc(cx, cy - 78 * s, 28 * s, 0, TAU)                           # head
        c.fill()
        c.set_line_width(20 * s)                                         # crossed arms
        c.set_line_cap(cairo.LINE_CAP_ROUND)
        c.move_to(cx - 62 * s, cy - 8)
        c.line_to(cx + 30 * s, cy + 14)
        c.move_to(cx + 62 * s, cy - 8)
        c.line_to(cx - 30 * s, cy + 14)
        c.stroke()
        c.set_source_rgba(*rgb(0x0d1b3e), s)                             # eyes, topknot
        c.arc(cx - 10 * s, cy - 82 * s, 3.2 * s, 0, TAU)
        c.arc(cx + 10 * s, cy - 82 * s, 3.2 * s, 0, TAU)
        c.fill()
        c.rectangle(cx - 4 * s, cy - 122 * s, 8 * s, 20 * s)
        c.fill()


def palace(c, t):
    sky(c, 0x0b1445, 0x5c3b8c)
    stars(c, t, seed=5)
    c.set_source_rgb(*rgb(0xfdf6d8))
    c.arc(70, 110, 26, 0, TAU)
    c.fill()
    rise = (1 - min(1.0, t * 1.4)) ** 2 * 330                            # rises from the sand
    base = 520 + rise
    for x, w, h in [(60, 40, 190), (300, 40, 190)]:
        domed(c, x, base, w, h, 0xe8dcc0, 0xd4a017)
    domed(c, 180, base, 200, 150, 0xf3ead3, 0xd4a017)
    domed(c, 110, base, 46, 240, 0xe8dcc0, 0xd4a017)
    domed(c, 250, base, 46, 240, 0xe8dcc0, 0xd4a017)
    c.set_source_rgb(*rgb(0x3b2a55))                                     # gate
    c.move_to(155, base)
    c.curve_to(155, base - 85, 205, base - 85, 205, base)
    c.close_path()
    c.fill()
    dunes(c, 520, 8, 0xc9a25a, 0.5)
    dunes(c, 560, 6, 0xa57f3d, 2.2)


def carpet(c, t):
    sky(c, 0x04102e, 0x23457a)
    stars(c, t, seed=6)
    glow(c, 230, 190, 170, 0xfff8e1, 0.35)
    c.set_source_rgb(*rgb(0xfff8e1))
    c.arc(230, 190, 78, 0, TAU)
    c.fill()
    for i, (y, speed) in enumerate([(430, 60), (500, 100), (560, 40)]):  # clouds
        x = (i * 150 - t * speed) % (W + 160) - 80
        c.set_source_rgba(1, 1, 1, 0.22)
        for dx, r in [(0, 26), (28, 34), (62, 24)]:
            c.arc(x + dx, y, r, 0, TAU)
        c.fill()
    x = -70 + (W + 140) * t
    y = 300 - 70 * math.sin(t * math.pi) + 8 * math.sin(t * TAU * 3)
    c.save()
    c.translate(x, y)
    c.rotate(-0.12 + 0.1 * math.sin(t * TAU * 3))
    c.set_source_rgb(*rgb(0xb71c1c))
    c.move_to(-48, 0)
    for i in range(0, 97, 8):                                            # wavy carpet
        c.line_to(-48 + i, 4 * math.sin(i / 12 + t * TAU * 4))
    c.line_to(48, 9)
    c.line_to(-48, 9)
    c.close_path()
    c.fill()
    c.set_source_rgb(*rgb(0xf2b705))
    c.rectangle(-48, 9, 96, 3)
    c.fill()
    person(c, -12, 0, 0.8, robe=0x4527a0, hat=0xffffff)
    person(c, 12, 0, 0.8, robe=0xad1457)
    c.restore()


def princess(c, t):
    sky(c, 0x3a1b5e, 0xc2617a)
    stars(c, t, n=30, seed=8)
    c.set_source_rgb(*rgb(0xe8dcc0))                                     # wall
    c.rectangle(0, 0, W, H)
    c.fill()
    c.set_source_rgb(*rgb(0xd4a017))                                     # window frame
    c.move_to(80, 520)
    c.line_to(80, 280)
    c.curve_to(80, 130, 280, 130, 280, 280)
    c.line_to(280, 520)
    c.close_path()
    c.fill()
    c.move_to(94, 520)                                                   # window opening
    c.line_to(94, 284)
    c.curve_to(94, 150, 266, 150, 266, 284)
    c.line_to(266, 520)
    c.close_path()
    c.save()
    c.clip()
    sky(c, 0x1a1040, 0xd9778a)
    stars(c, t, n=50, seed=9)
    c.set_source_rgb(*rgb(0xfdf6d8))
    c.arc(215, 230, 20, 0, TAU)
    c.fill()
    person(c, 170 + 6 * math.sin(t * TAU), 520, 4.2, robe=0xad1457)
    c.set_source_rgb(*rgb(0xf2b705))                                     # crown
    hx, hy = 170 + 6 * math.sin(t * TAU), 520 - 36 * 4.2
    c.rectangle(hx - 16, hy - 30, 32, 8)
    c.fill()
    c.restore()
    sway = 12 * math.sin(t * TAU * 1.5)
    c.set_source_rgba(*rgb(0x7b1fa2), 0.85)                              # curtain
    c.move_to(80, 150)
    c.curve_to(120 + sway, 300, 90 + sway, 420, 110 + sway, 520)
    c.line_to(80, 520)
    c.close_path()
    c.fill()


def sorcerer(c, t):
    sky(c, 0x020a06, 0x0f2e1c)
    stars(c, t, n=30, seed=10)
    dunes(c, 500, 12, 0x0b1f14, 0.3)
    pulse = 0.5 + 0.5 * math.sin(t * TAU * 4)
    glow(c, 232, 290, 90 + 30 * pulse, 0x69f0ae, 0.6)
    c.set_source_rgb(*rgb(0x3e2723))                                     # staff
    c.rectangle(229, 300, 6, 220)
    c.fill()
    c.set_source_rgb(*rgb(0xb9f6ca))
    c.arc(232, 290, 12 + 3 * pulse, 0, TAU)
    c.fill()
    person(c, 165, 520, 4.6, robe=0x1b0033)
    c.set_source_rgb(*rgb(0x1b0033))                                     # pointed hood
    c.move_to(135, 345)
    c.line_to(165, 270)
    c.line_to(195, 345)
    c.close_path()
    c.fill()
    c.set_source_rgb(*rgb(0x69f0ae))                                     # eyes
    c.arc(155, 356, 3, 0, TAU)
    c.arc(175, 356, 3, 0, TAU)
    c.fill()


# ---- sound: a short phrase per scene, in a scale that suits the story ----

SCALE = [293.66, 311.13, 369.99, 392.00, 440.00, 466.16, 554.37, 587.33]  # D double harmonic


def phrase(notes, seconds):
    out = []
    per = seconds / len(notes)
    for n in notes:
        f = SCALE[n]
        for i in range(int(per * RATE)):
            x = i / RATE
            env = min(1.0, x * 40) * math.exp(-3.0 * x / per)
            out.append(0.28 * env * (math.sin(TAU * f * x) + 0.3 * math.sin(TAU * 2 * f * x)))
    return out


# ---- build ----

def build(name, scenes):
    """scenes: list of (draw function, seconds, caption, notes)."""
    samples = []
    for _, seconds, _, notes in scenes:
        chunk = phrase(notes, seconds)
        samples += chunk + [0.0] * (int(seconds * RATE) - len(chunk))
    wav = os.path.join(HERE, name + ".wav")
    with wave.open(wav, "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(RATE)
        w.writeframes(b"".join(struct.pack("<h", int(s * 32767)) for s in samples))

    out = os.path.join(HERE, name + ".mp4")
    ff = subprocess.Popen(
        ["ffmpeg", "-loglevel", "error", "-y",
         "-f", "rawvideo", "-pix_fmt", "bgra", "-s", "%dx%d" % (W, H), "-r", str(FPS), "-i", "-",
         "-i", wav, "-c:v", "libx264", "-crf", "18", "-pix_fmt", "yuv420p",
         "-c:a", "aac", "-b:a", "128k", "-shortest", out],
        stdin=subprocess.PIPE)
    surface = cairo.ImageSurface(cairo.FORMAT_RGB24, W, H)
    c = cairo.Context(surface)
    start = 0.0
    for draw, seconds, text, _ in scenes:
        frames = int(seconds * FPS)
        for i in range(frames):
            c.save()
            draw(c, i / frames)
            c.restore()
            caption(c, text)
            clock(c, name, start + i / FPS)
            surface.flush()
            ff.stdin.write(bytes(surface.get_data()))
        start += seconds
    ff.stdin.close()
    if ff.wait() != 0:
        raise SystemExit("ffmpeg failed for " + name)
    os.remove(wav)
    print("%-13s %gs" % (name + ".mp4", start))


if __name__ == "__main__":
    build("aladdin", [
        (market, 4, "Aladdin, a poor boy in the market", [0, 2, 3, 4]),
        (cave, 4, "A stranger sends him into a cave", [4, 3, 1, 0]),
        (lamp_scene, 4, "He finds an old lamp", [0, 3, 4, 7]),
        (genie, 4, "He rubs it. A genie appears!", [7, 6, 4, 6, 7, 4, 2, 0]),
        (palace, 4, "The genie builds him a palace", [2, 3, 4, 5, 6, 7]),
        (carpet, 4, "And they fly off into the night", [7, 4, 6, 3, 4, 0]),
    ])
    build("princess", [(princess, 3, "The princess sees him from afar", [4, 5, 4, 2])])
    build("sorcerer", [(sorcerer, 3, "But the sorcerer wants the lamp", [1, 0, 1, 0])])
