package cli

import (
	"fmt"
	"strconv"
	"strings"

	"takes/engine"
)

// Looking at the record: timelines, differences, history, provenance.
// Nothing here changes the project.

func runShow(c *call) (any, error) {
	name := c.arg(0, "main")
	v, err := c.head(name)
	if err != nil {
		return nil, err
	}
	if c.json {
		return c.timeline(name, v), nil
	}
	c.show(name, v)
	return nil, nil
}

func runDiff(c *call) (any, error) {
	if err := c.need(2); err != nil {
		return nil, err
	}
	from, err := c.head(c.args[0])
	if err != nil {
		return nil, err
	}
	to, err := c.head(c.args[1])
	if err != nil {
		return nil, err
	}
	if c.json {
		return diffDoc{ref{c.args[0], from}, ref{c.args[1], to}, c.changes(from, to)}, nil
	}
	c.printf("%s (%s) -> %s (%s)\n", c.args[0], short(from), c.args[1], short(to))
	c.compare(from, to)
	return nil, nil
}

func runLog(c *call) (any, error) {
	entries := c.s.History()
	if c.json {
		list := []versionDoc{}
		for _, e := range entries {
			list = append(list, versionDoc{e.Hash, nonNil(e.Parents), e.Author, e.Message, e.Time, nonNil(e.Cuts)})
		}
		return logDoc{list}, nil
	}
	for _, e := range entries {
		var parents []string
		for _, p := range e.Parents {
			parents = append(parents, short(p))
		}
		line := fmt.Sprintf("%s  %-7s %-40s", short(e.Hash), e.Author, e.Message)
		if len(parents) > 0 {
			line += " from " + strings.Join(parents, " + ")
		}
		if len(e.Cuts) > 0 {
			line += "   <- " + strings.Join(e.Cuts, ", ")
		}
		c.printf("%s\n", line)
	}
	return nil, nil
}

func runBlame(c *call) (any, error) {
	name := c.arg(0, "main")
	v, err := c.head(name)
	if err != nil {
		return nil, err
	}
	blame := c.s.Blame(v)
	if c.json {
		d := blameDoc{Cut: name, Version: v, Clips: []blameClip{}}
		for _, b := range blame {
			d.Clips = append(d.Clips, blameClip{b.ID, b.Track, b.In, b.Out, b.Last.Version, b.Last.Author, b.Last.Message, b.Last.Time})
		}
		return d, nil
	}
	c.printf("%s @ %s: who last changed each clip\n", name, short(v))
	for _, b := range blame {
		c.printf("  %-10s %5v - %-5v  %s  %-7s %s\n", b.ID, b.In, b.Out, short(b.Last.Version), b.Last.Author, b.Last.Message)
	}
	return nil, nil
}

// runHistory takes a clip ID, or a frame of the cut, in which
// case the clip on screen at that moment is the one asked about.
func runHistory(c *call) (any, error) {
	if err := c.need(1); err != nil {
		return nil, err
	}
	id, name := c.args[0], c.arg(1, "main")
	v, err := c.head(name)
	if err != nil {
		return nil, err
	}
	d := historyDoc{Cut: name, Changes: []changeDoc{}}
	if frame, err := strconv.ParseInt(id, 10, 64); err == nil {
		tl := c.s.Timeline(v)
		clip, source, ok := tl.At(frame)
		if !ok {
			return nil, notFound("nothing plays at frame %d of %s, which is %d frames long", frame, name, tl.Length())
		}
		if !c.json {
			c.printf("frame %d of %s is clip %s, showing frame %d of %s\n", frame, name, clip.ID, source, clip.Src)
		}
		id, d.At = clip.ID, &atDoc{frame, source}
	}
	changes := c.s.ClipHistory(v, id) // a removed clip has one too, ending in the removal
	if len(changes) == 0 {
		return nil, notFound("no clip %q in %s or its history", id, name)
	}
	d.Clip = id
	if c.json {
		for _, ch := range changes {
			d.Changes = append(d.Changes, changeDoc{ch.Version, ch.Author, ch.Message, ch.Time, nonNil(ch.What), ch.Via})
		}
		return d, nil
	}
	c.printf("history of clip %s in %s, newest first\n", id, name)
	for _, ch := range changes {
		line := fmt.Sprintf("  %s  %-7s %s", short(ch.Version), ch.Author, ch.Message)
		if ch.Via != "" {
			line += fmt.Sprintf("   (into %s by %s)", name, short(ch.Via))
		}
		c.printf("%s\n", line)
		for _, w := range ch.What {
			c.printf("            %s\n", w)
		}
	}
	return nil, nil
}

// timeline is a cut's timeline for --json.
func (c *call) timeline(name, version string) timelineDoc {
	tl := c.s.Timeline(version)
	clips := c.s.Checkout(version).Clips
	if clips == nil {
		clips = []engine.SnapClip{}
	}
	return timelineDoc{Cut: name, Version: version, Rate: c.s.Rate(), Clips: clips, Tracks: nonNil(tl.Tracks()), Length: tl.Length(),
		Settings: c.s.Version(version).Settings}
}

// changes is what changed between two versions, for --json.
func (c *call) changes(from, to string) changesDoc {
	lines, differ, total := c.s.Changes(from, to)
	if differ == 0 {
		total = len(c.s.Tree(to)) // the engine skips counting when the timelines are the same
	}
	return changesDoc{Changed: differ, Total: total, Lines: nonNil(lines)}
}

// show prints a cut's timeline in playing order.
func (c *call) show(name, version string) {
	tl := c.s.Timeline(version)
	tree := c.s.Tree(version)
	rate := c.s.Rate()
	starts := tl.Starts()
	c.printf("%s @ %s, %s frames a second\n", name, short(version), rate)
	for _, clip := range tl.Ordered() {
		c.printf("  %-8s %-6s %-5s at %-6d %-13s %5d - %-5d clip %s\n",
			clip.ID, clip.Track, clip.Kind, starts[clip.ID], clip.Src, clip.In, clip.Out, short(tree[clip.ID]))
	}
	c.printf("  %d clips on %d track(s), %d frames (%.2fs)\n", len(tl), len(tl.Tracks()), tl.Length(), rate.Seconds(tl.Length()))
}

// compare prints what changed between two versions.
func (c *call) compare(from, to string) {
	lines, differ, total := c.s.Changes(from, to)
	if len(lines) == 0 {
		c.printf("  same timeline hash: nothing changed, no clip opened\n")
		return
	}
	c.printf("  hash check: %d of %d clips differ, the rest were skipped\n", differ, total)
	for _, change := range lines {
		c.printf("  changed: %s\n", change)
	}
}

// nonNil makes an empty list print as [] rather than null.
func nonNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}
