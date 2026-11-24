package engine

import (
	"cmp"
	"slices"
)

// receive turns an edited snapshot into a timeline, given the timeline the
// edit started from. It checks the snapshot, turns start times into gaps,
// then gives sort keys to the clips, one track at a time: a clip that kept
// its place keeps its old key, and only clips that were moved or added get
// new keys, between their neighbours.
func (s Store) receive(parent Timeline, clips []SnapClip) (Timeline, error) {
	if len(clips) == 0 {
		return nil, refuse(Invalid, "the timeline is empty")
	}
	rate := s.Rate()
	seen := map[string]bool{}
	durations := map[string]SnapClip{} // the first clip of each video to give a duration
	byTrack := map[string][]SnapClip{}
	var order []string // the tracks, in the order the editor first used them
	for i, c := range clips {
		if c.ID == "" || seen[c.ID] {
			return nil, refuse(Invalid, "every clip needs its own id (clip %d has %q)", i+1, c.ID)
		}
		seen[c.ID] = true
		if c.Track == "" {
			c.Track = "main"
		}
		if c.Src == "" {
			return nil, refuse(Invalid, "clip %s has no src: name its video", c.ID)
		}
		if err := s.CheckSrc(c.Src); err != nil {
			return nil, refuse(Invalid, "clip %s: %v", c.ID, err)
		}
		c.file = s.fileSum(c.Src)
		if c.Duration != 0 {
			if other, ok := durations[c.Src]; ok && other.Duration != c.Duration {
				return nil, refuse(Invalid, "clips %s and %s give %s different durations (%d and %d frames)", other.ID, c.ID, c.Src, other.Duration, c.Duration)
			}
			durations[c.Src] = c
		}
		p, old := parent[c.ID]
		if c.Kind == "" { // the editor did not say: keep what it was, or look at the file
			switch f, ok := s.facts(c.Src); {
			case old && p.Src == c.Src:
				c.Kind = p.Kind
			case ok && f.picture:
				c.Kind = "video"
			case ok:
				c.Kind = "audio"
			case s.looksLikeMissingFile(c.Src):
				return nil, refuse(Invalid, "clip %s: there is no file %s; if that is your tool's media ID, say the clip's kind, video or audio", c.ID, c.Src)
			default:
				return nil, refuse(Invalid, "clip %s: say its kind, video or audio; takes cannot open %q to find out", c.ID, c.Src)
			}
		}
		if c.Kind != "video" && c.Kind != "audio" {
			return nil, refuse(Invalid, "clip %s: kind must be video or audio, not %q", c.ID, c.Kind)
		}
		if c.Volume.Value() < 0 {
			return nil, refuse(Invalid, "clip %s: volume %g is below 0; 1 plays as recorded, 0 is silent", c.ID, c.Volume.Value())
		}
		// A clip the editor did not touch was already checked when it came in.
		if !old || p.Src != c.Src || p.In != c.In || p.Out != c.Out || p.Duration != c.Duration {
			if err := s.checkRange(c, rate); err != nil {
				return nil, err
			}
		}
		if _, ok := byTrack[c.Track]; !ok {
			order = append(order, c.Track)
		}
		byTrack[c.Track] = append(byTrack[c.Track], c)
	}

	out := Timeline{}
	for _, track := range order {
		placed, err := gaps(parent, track, byTrack[track])
		if err != nil {
			return nil, err
		}
		placeTrack(parent, out, track, placed)
	}
	return out, nil
}

// gaps turns one track's start times into the gap before each clip. If the
// clips have start times, they play in that order; every clip must have one,
// and no two may overlap. Without start times, they play in the order given,
// and each clip keeps the gap it had (a new clip has none).
func gaps(parent Timeline, track string, clips []SnapClip) ([]SnapClip, error) {
	given := 0
	for _, c := range clips {
		if c.Start != nil {
			given++
		}
	}
	if given == 0 {
		for i, c := range clips {
			clips[i].gap = parent[c.ID].Gap
		}
		return clips, nil
	}
	if given != len(clips) {
		return nil, refuse(Invalid, "track %s: give every clip a start, or none", track)
	}
	clips = slices.Clone(clips)
	slices.SortStableFunc(clips, func(a, b SnapClip) int { return cmp.Compare(*a.Start, *b.Start) })
	var end int64
	for i, c := range clips {
		if *c.Start < end {
			if i == 0 {
				return nil, refuse(Invalid, "clip %s starts at frame %d, before the start of the timeline", c.ID, *c.Start)
			}
			return nil, refuse(Invalid, "track %s: clip %s starts at frame %d, before clip %s ends at %d", track, c.ID, *c.Start, clips[i-1].ID, end)
		}
		clips[i].gap = *c.Start - end
		end = *c.Start + c.Out - c.In
	}
	return clips, nil
}

// placeTrack gives sort keys to one track's clips and writes them into out.
func placeTrack(parent, out Timeline, track string, clips []SnapClip) {
	order := make([]string, len(clips))
	for i, c := range clips {
		order[i] = c.ID
	}
	var parentOrder []string
	pos := map[string]Key{}
	for _, c := range parent.trackOf(track) {
		parentOrder = append(parentOrder, c.ID)
		pos[c.ID] = c.Pos
	}
	keys := respace(order, pos, unmoved(parentOrder, order))
	for _, c := range clips {
		out[c.ID] = Clip{ID: c.ID, Track: c.Track, Kind: c.Kind, Layer: c.Layer, Src: c.Src, Media: c.Media, Duration: c.Duration,
			File: c.file, In: c.In, Out: c.Out, Pos: keys[c.ID], Volume: c.Volume, Muted: c.Muted, Gap: c.gap, Sync: c.Sync, Attrs: c.Attrs}
	}
}

// respace gives sort keys to the clips of order, which play in that order:
// a clip in stay keeps its key from pos, and every run of other clips gets
// keys spread evenly between the clips either side of it.
func respace(order []string, pos map[string]Key, stay map[string]bool) map[string]Key {
	keys := make(map[string]Key, len(order))
	for i := 0; i < len(order); {
		if stay[order[i]] {
			keys[order[i]] = pos[order[i]]
			i++
			continue
		}
		// order[i:j] is a run of moved or new clips. Spread their keys evenly
		// between the clip before the run and the clip after it.
		j := i
		for j < len(order) && !stay[order[j]] {
			j++
		}
		var lo, hi Key // "" is the start, or the end, of the track
		if i > 0 {
			lo = keys[order[i-1]]
		}
		if j < len(order) {
			hi = pos[order[j]]
		}
		for k, key := range keysBetween(lo, hi, j-i) {
			keys[order[i+k]] = key
		}
		i = j
	}
	return keys
}

// unmoved returns the clips of order that kept their relative order from
// base: the longest increasing subsequence. A clip does not count as moved
// just because something was inserted or deleted near it.
func unmoved(base, order []string) map[string]bool {
	where := make(map[string]int, len(base))
	for i, id := range base {
		where[id] = i
	}
	pos := make([]int, len(order)) // where order[i] sat in base, -1 if new
	for i, id := range order {
		if at, ok := where[id]; ok {
			pos[i] = at
		} else {
			pos[i] = -1
		}
	}
	// Of runs of equal length, the one found first wins: the clips earlier in
	// the new order are the ones that stayed. So when a clip moves later past
	// another, it is the one that moved, not the clip it passed.
	length := make([]int, len(order)) // longest run ending at i
	prev := make([]int, len(order))
	best := -1
	for i := range order {
		prev[i] = -1
		if pos[i] < 0 {
			continue
		}
		length[i] = 1
		for j := 0; j < i; j++ {
			if pos[j] >= 0 && pos[j] < pos[i] && length[j]+1 > length[i] {
				length[i], prev[i] = length[j]+1, j
			}
		}
		if best < 0 || length[i] > length[best] {
			best = i
		}
	}
	stay := map[string]bool{}
	for i := best; i >= 0; i = prev[i] {
		stay[order[i]] = true
	}
	return stay
}

// checkRange checks a clip's frames against the length of its video: the
// file's, if takes can open it, or else the duration the editor gave.
func (s Store) checkRange(c SnapClip, rate Rate) error {
	if c.In < 0 || c.In >= c.Out {
		return refuse(Invalid, "clip %s: in (%d) must be 0 or more, and before out (%d)", c.ID, c.In, c.Out)
	}
	length, from := c.Duration, "its duration"
	if f, ok := s.facts(c.Src); ok {
		length, from = rate.Frames(f.seconds), "the file"
	}
	if length > 0 && c.Out > length {
		return refuse(Invalid, "clip %s: out (%d) is past the end of %s, which is %d frames long (from %s)", c.ID, c.Out, c.Src, length, from)
	}
	return nil
}
