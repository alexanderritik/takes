#!/usr/bin/env python3
"""A stand-in for a real AI agent working in a real video editor.

It reads a timeline (the JSON from `checkout`) on stdin, makes one hard-coded
edit, and prints the edited timeline for `submit`. The engine never sees how
the edit was made; it only receives the result. A real agent would open the
timeline in an editor and send back what the editor saved.

Usage:  fake_agent.py <name>  < checkout.json  > edited.json
"""
import json
import sys

snap = json.load(sys.stdin)
clips = snap["clips"]
# Times are frames at the project's rate; the edits below are written in
# seconds, as a person would think of them.
num, _, den = str(snap["rate"]).partition("/")
fps = int(num) / int(den or 1)


def f(seconds):
    return round(seconds * fps)


# This agent works like an editor that ripples: it leaves start times out,
# so every clip after an edit moves up or back with it.
for c in clips:
    c.pop("start", None)


def find(clip_id):
    return next(i for i, c in enumerate(clips) if c["id"] == clip_id)


def add_after(anchor, clip):
    clips.insert(find(anchor) + 1, clip)


def move_after(clip_id, anchor):
    clip = clips.pop(find(clip_id))
    add_after(anchor, clip)


edits = {
    # tighten the opening: drop the first 1.5s of the market
    "priya": lambda: clips[find("market")].update({"in": f(1.5)}),
    # add the princess after the palace
    "sam": lambda: add_after("palace", {"id": "princess", "src": "princess.mp4", "in": 0, "out": f(3)}),
    # open with the genie
    "lee": lambda: clips.insert(0, clips.pop(find("genie"))),
    # bring in the villain after the cave
    "kim": lambda: add_after("cave", {"id": "sorcerer", "src": "sorcerer.mp4", "in": 0, "out": f(3)}),
    # a shorter villain shot, also after the cave
    "omar": lambda: add_after("cave", {"id": "villain", "src": "sorcerer.mp4", "in": f(1), "out": f(3)}),
    # omar's second try: play his shot after the lamp instead
    "omar-revise": lambda: move_after("villain", "lamp"),
    # a broken edit: runs the carpet past the end of the video
    "broken": lambda: clips[find("carpet")].update({"out": f(30)}),
}
edits[sys.argv[1]]()
json.dump(snap, sys.stdout, indent=2)
