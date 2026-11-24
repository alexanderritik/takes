package engine

import (
	"fmt"
	"slices"
)

// Merging by range.
//
// Matching clips by ID is not enough for one long clip. To change a part of
// it, an editor has to cut it up: the first part keeps the ID and the other
// parts get new IDs the editor made up. Two editors doing that to the same
// clip share almost no IDs, even when they changed different parts.
//
// So when a clip has been cut into parts, the parts are matched by what they
// cover: the stretch of the source video. Each side's change is the set of
// ranges it removed. Changes to different ranges combine; changes to
// overlapping ranges conflict.

type span struct{ in, out int64 }

func (s span) String() string { return fmt.Sprintf("%d-%d", s.in, s.out) }

// fragments finds the clips in order (a side's clips in playing order) that
// are parts of base clip c: the clip that kept c's ID, plus new clips taken
// from inside c's range of the same video, as long as they still play in
// source order. It returns their indexes, or nil if c's ID is gone.
func fragments(c Clip, order []Clip, isBase func(id string) bool) []int {
	own := slices.IndexFunc(order, func(s Clip) bool { return s.ID == c.ID && s.Src == c.Src && s.Track == c.Track })
	if own < 0 {
		return nil
	}
	part := func(s Clip) bool {
		return !isBase(s.ID) && s.Track == c.Track && s.Src == c.Src && s.In >= c.In && s.Out <= c.Out
	}
	idx := []int{own}
	for i, edge := own-1, order[own].In; i >= 0; i-- { // parts before it must be earlier in the source
		if part(order[i]) && order[i].Out <= edge {
			idx = append(idx, i)
			edge = order[i].In
		}
	}
	slices.Reverse(idx)
	for i, edge := own+1, order[own].Out; i < len(order); i++ { // parts after it must be later
		if part(order[i]) && order[i].In >= edge {
			idx = append(idx, i)
			edge = order[i].Out
		}
	}
	return idx
}

// side is one side's view of a clip that was cut up.
type side struct {
	parts   []Clip   // the fragments, in source order
	between []insert // other clips that play between the fragments
}

// insert is a clip sitting between two fragments. after is the source frame
// where the fragment before it ends, which says where in the clip it belongs.
type insert struct {
	id    string
	after int64
}

func viewOf(order []Clip, idx []int) side {
	var v side
	isPart := map[int]bool{}
	for _, i := range idx {
		isPart[i] = true
		v.parts = append(v.parts, order[i])
	}
	for i := idx[0]; i < idx[len(idx)-1]; i++ {
		if isPart[i] {
			continue
		}
		last := order[idx[0]].Out // the nearest fragment before position i
		for _, j := range idx {
			if j < i {
				last = order[j].Out
			}
		}
		v.between = append(v.between, insert{order[i].ID, last})
	}
	return v
}

func (v side) covers(t int64) bool {
	for _, p := range v.parts {
		if t >= p.In && t < p.Out {
			return true
		}
	}
	return false
}

// mergeSplit merges base clip c when at least one side cut it into parts.
// It returns the IDs of the resulting sequence in playing order (parts, and
// the clips each side put between parts), the parts themselves, and conflicts.
func (s Store) mergeSplit(c Clip, mine, theirs side) (sequence []string, parts map[string]Clip, conflicts []Conflict) {
	// Cut the source at every point where anyone cut it. Between two
	// neighbouring points, each version either has that stretch or not.
	points := []int64{c.In, c.Out}
	for _, v := range []side{mine, theirs} {
		for _, p := range v.parts {
			points = append(points, p.In, p.Out)
		}
	}
	slices.Sort(points)
	points = slices.Compact(points)

	var kept, changedMine, changedTheirs []span
	grow := func(runs []span, sp span) []span { // join a stretch onto the run before it
		if n := len(runs); n > 0 && runs[n-1].out == sp.in {
			runs[n-1].out = sp.out
			return runs
		}
		return append(runs, sp)
	}
	for i := 0; i+1 < len(points); i++ {
		// Every part starts and ends at one of the points, so a stretch is
		// covered all through or not at all: its first frame tells.
		sp := span{points[i], points[i+1]}
		inBase := sp.in >= c.In && sp.in < c.Out
		inMine, inTheirs := mine.covers(sp.in), theirs.covers(sp.in)
		// Present or absent is one value, so the three-way rule applies.
		// It cannot conflict here: if both sides changed it, they agree.
		if keep, _ := pick(inBase, inMine, inTheirs); keep {
			kept = append(kept, sp) // not joined: every cut either side made stays a cut
		}
		if inMine != inBase {
			changedMine = grow(changedMine, sp)
		}
		if inTheirs != inBase {
			changedTheirs = grow(changedTheirs, sp)
		}
	}
	// Two changes that overlap without being the same change cannot be combined.
	for _, a := range changedMine {
		for _, b := range changedTheirs {
			if a.in < b.out && b.in < a.out && a != b {
				conflicts = append(conflicts, Conflict{Kind: "same_range", Clip: c.ID,
					Ours: []int64{a.in, a.out}, Theirs: []int64{b.in, b.out},
					Message: fmt.Sprintf("clip %s: both sides changed the same frames of %s (%v and %v)", c.ID, c.Src, a, b)})
			}
		}
	}

	// Name each part. Keep the ID a side already uses for a part starting at
	// the same point, so later versions still recognise it.
	startID := func(v side, in int64) string {
		for _, p := range v.parts {
			if p.In == in {
				return p.ID
			}
		}
		return ""
	}
	parts = map[string]Clip{}
	var ids []string
	for _, sp := range kept {
		a, b := startID(mine, sp.in), startID(theirs, sp.in)
		id := fmt.Sprintf("%s@%d", c.ID, sp.in)
		for _, candidate := range []string{b, a} { // mine wins over theirs
			if _, used := parts[candidate]; candidate != "" && !used {
				id = candidate
			}
		}
		if _, used := parts[c.ID]; !used && (a == c.ID || b == c.ID) {
			id = c.ID
		}
		parts[id] = Clip{ID: id, Src: c.Src, Media: c.Media, Duration: c.Duration, File: c.File, In: sp.in, Out: sp.out}
		ids = append(ids, id)
	}
	// The clip's own ID stays on its first remaining part, even when no
	// side's part with that ID starts there (one side trimmed the start,
	// the other cut there): it is the ID both sides and every other request
	// know the clip by, so its history and later merges carry on.
	if _, kept := parts[c.ID]; !kept && len(ids) > 0 {
		first := parts[ids[0]]
		delete(parts, ids[0])
		first.ID = c.ID
		parts[c.ID] = first
		ids[0] = c.ID
	}

	// Put each side's in-between clips back after the last part that ends
	// at or before the point where they sat.
	slot := func(after int64) int {
		n := 0
		for i, sp := range kept {
			if sp.out <= after {
				n = i + 1
			}
		}
		return n
	}
	for at := 0; at <= len(kept); at++ {
		var here [2][]string
		for i, v := range []side{mine, theirs} {
			for _, x := range v.between {
				if slot(x.after) == at {
					here[i] = append(here[i], x.id)
				}
			}
		}
		if len(here[0]) > 0 && len(here[1]) > 0 {
			conflicts = append(conflicts, Conflict{Kind: "same_place", Clip: c.ID, Ours: here[0][0], Theirs: here[1][0],
				Message: fmt.Sprintf("%s and %s were both placed at the same cut in clip %s", here[0][0], here[1][0], c.ID)})
		}
		sequence = append(sequence, here[0]...)
		sequence = append(sequence, here[1]...)
		if at < len(ids) {
			sequence = append(sequence, ids[at])
		}
	}
	return sequence, parts, conflicts
}

// partAt is the part of a side that plays source frame at of cut-up clip
// c, or c itself if the side has no part there.
func partAt(v side, c Clip, at int64) Clip {
	for _, p := range v.parts {
		if at >= p.In && at < p.Out {
			return p
		}
	}
	return c
}

// mergePart gives part p, a stretch of cut-up clip b, the three-way merge
// of b's other properties with the parts m and t that play that stretch on
// each side. Its id and range stay p's.
func (s Store) mergePart(b, m, t, p Clip, whole map[string]bool, conflict func(Conflict)) Clip {
	id := b.ID
	var ok bool
	if p.Kind, ok = pick(b.Kind, m.Kind, t.Kind); !ok {
		conflict(changedProperty(id, "kind", b.Kind, m.Kind, t.Kind, "kind changed to %s and %s", m.Kind, t.Kind))
	}
	if p.Layer, ok = pick(b.Layer, m.Layer, t.Layer); !ok {
		conflict(changedProperty(id, "layer", b.Layer, m.Layer, t.Layer, "layer changed to %d and %d", m.Layer, t.Layer))
	}
	if p.Volume, ok = pick(b.Volume, m.Volume, t.Volume); !ok {
		conflict(changedProperty(id, "volume", b.Volume.Value(), m.Volume.Value(), t.Volume.Value(), "volume changed to %s and %s", m.Volume, t.Volume))
	}
	p.Muted, _ = pick(b.Muted, m.Muted, t.Muted) // two values: both changed means both agree
	if p.Sync, ok = pick(b.Sync, m.Sync, t.Sync); !ok {
		conflict(changedProperty(id, "sync", b.Sync, m.Sync, t.Sync, "kept in sync with %s and with %s", m.Sync, t.Sync))
	}
	if p.Media, ok = pick(b.Media, m.Media, t.Media); !ok {
		conflict(changedProperty(id, "media", b.Media, m.Media, t.Media, "media changed to %s and %s", shorten(m.Media), shorten(t.Media)))
	}
	if p.Duration, ok = pick(b.Duration, m.Duration, t.Duration); !ok {
		conflict(changedProperty(id, "duration", b.Duration, m.Duration, t.Duration, "video length changed to %d and %d frames", m.Duration, t.Duration))
	}
	p.File, _ = pick(b.File, m.File, t.File) // fingerprints of one file; check reports a swap
	p.Track = b.Track                        // parts are always on the clip's track
	p.Attrs = mergeAttrs(b.Attrs, m.Attrs, t.Attrs, whole, func(key string, base, ours, theirs any) {
		conflict(Conflict{Kind: "attribute", Clip: id, Property: key, Base: base, Ours: ours, Theirs: theirs,
			Message: fmt.Sprintf("clip %s: %s changed to %s and %s", id, key, shown(ours), shown(theirs))})
	})
	return p
}
