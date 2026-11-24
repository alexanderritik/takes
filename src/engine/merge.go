package engine

import (
	"fmt"
	"maps"
	"slices"
)

// ---- Merge ----

// pick is the three-way rule for one value: if only one side changed it, take
// that change. If both changed it differently, that is a conflict (ok=false).
func pick[T comparable](base, mine, theirs T) (result T, ok bool) {
	if mine == base {
		return theirs, true
	}
	if theirs == base || mine == theirs {
		return mine, true
	}
	return mine, false
}

// merge combines two timelines that both grew from base. It reports
// conflicts and never resolves them, and it saves nothing: the store is only
// there to name videos in the conflicts.
func (s Store) merge(base, mine, theirs Timeline) (Timeline, []Conflict) {
	var conflicts []Conflict
	conflict := func(c Conflict) { conflicts = append(conflicts, c) }
	moved := func(id string) Conflict {
		return changedProperty(id, "position", nil, nil, nil, "both sides moved it to different places")
	}
	merged := Timeline{}
	whole := setOf(s.Whole())
	// placedBy records which side put a clip where it is, for clips that were
	// added or moved by exactly one side.
	placedBy := map[string]string{}

	// Clips that a side cut into parts are merged by range (merge_split.go), not
	// by ID. Only clips whose video also appears in a new clip can be cut.
	isBase := func(id string) bool { _, ok := base[id]; return ok }
	mineOrder, theirsOrder := mine.Ordered(), theirs.Ordered()
	newFrom := map[string]bool{}
	for _, c := range append(slices.Clone(mineOrder), theirsOrder...) {
		if !isBase(c.ID) {
			newFrom[c.Src] = true
		}
	}
	type group struct {
		c            Clip
		mine, theirs side
	}
	var groups []group
	split := map[string]bool{} // IDs a group takes care of
	for _, c := range base.Ordered() {
		if !newFrom[c.Src] {
			continue
		}
		fm, ft := fragments(c, mineOrder, isBase), fragments(c, theirsOrder, isBase)
		if len(fm) == 0 || len(ft) == 0 || len(fm)+len(ft) == 2 {
			continue // deleted by a side, or not cut by either
		}
		g := group{c, viewOf(mineOrder, fm), viewOf(theirsOrder, ft)}
		groups = append(groups, g)
		for _, p := range append(slices.Clone(g.mine.parts), g.theirs.parts...) {
			split[p.ID] = true
		}
	}

	all := maps.Clone(base)
	maps.Copy(all, mine)
	maps.Copy(all, theirs)
	for _, id := range slices.Sorted(maps.Keys(all)) {
		if split[id] {
			continue
		}
		b, inBase := base[id]
		m, inMine := mine[id]
		t, inTheirs := theirs[id]
		switch {
		case !inBase && inMine && inTheirs: // both added a clip with this ID
			if m != t {
				conflict(Conflict{Kind: "both_added", Clip: id,
					Message: fmt.Sprintf("clip %s: both sides added it, but differently", id)})
			}
			merged[id] = m
		case !inBase && inMine:
			merged[id], placedBy[id] = m, "mine"
		case !inBase:
			merged[id], placedBy[id] = t, "theirs"
		case !inMine && !inTheirs:
			// both deleted it
		case !inMine || !inTheirs:
			if (inMine && m != b) || (inTheirs && t != b) {
				ours, theirs := "deleted", "edited"
				if inMine {
					ours, theirs = "edited", "deleted"
				}
				conflict(Conflict{Kind: "delete_edit", Clip: id, Ours: ours, Theirs: theirs,
					Message: fmt.Sprintf("clip %s: one side deleted it, the other edited it", id)})
			}
		default: // in all three: merge each property on its own
			c := b
			var okSrc, okIn, okOut, okPos, okTrack, okLayer bool
			c.Src, okSrc = pick(b.Src, m.Src, t.Src)
			if !okSrc {
				conflict(changedProperty(id, "src", b.Src, m.Src, t.Src, "video changed to %s and %s", m.Src, t.Src))
			}
			var okMedia, okDuration bool
			if c.Media, okMedia = pick(b.Media, m.Media, t.Media); !okMedia && okSrc {
				conflict(changedProperty(id, "media", b.Media, m.Media, t.Media, "media changed to %s and %s", shorten(m.Media), shorten(t.Media)))
			}
			var okFile bool
			if c.File, okFile = pick(b.File, m.File, t.File); !okFile && okSrc {
				conflict(changedProperty(id, "file", b.File, m.File, t.File, "video %s is a different file on each side", c.Src))
			}
			if c.Duration, okDuration = pick(b.Duration, m.Duration, t.Duration); !okDuration {
				conflict(changedProperty(id, "duration", b.Duration, m.Duration, t.Duration, "video length changed to %d and %d frames", m.Duration, t.Duration))
			}
			c.In, okIn = pick(b.In, m.In, t.In)
			c.Out, okOut = pick(b.Out, m.Out, t.Out)
			c.Pos, okPos = pick(b.Pos, m.Pos, t.Pos)
			c.Track, okTrack = pick(b.Track, m.Track, t.Track)
			c.Kind, _ = pick(b.Kind, m.Kind, t.Kind)
			c.Layer, okLayer = pick(b.Layer, m.Layer, t.Layer)
			var okVol bool
			c.Volume, okVol = pick(b.Volume, m.Volume, t.Volume)
			c.Muted, _ = pick(b.Muted, m.Muted, t.Muted) // only two values, so it cannot conflict
			var okGap, okSync bool
			c.Gap, okGap = pick(b.Gap, m.Gap, t.Gap)
			if c.Sync, okSync = pick(b.Sync, m.Sync, t.Sync); !okSync {
				conflict(changedProperty(id, "sync", b.Sync, m.Sync, t.Sync, "kept in sync with %s and with %s", m.Sync, t.Sync))
			}
			if !okVol {
				conflict(changedProperty(id, "volume", b.Volume.Value(), m.Volume.Value(), t.Volume.Value(),
					"volume changed to %s and %s", m.Volume, t.Volume))
			}
			if !okGap {
				conflict(changedProperty(id, "gap", b.Gap, m.Gap, t.Gap, "space before it changed to %d and %d frames", m.Gap, t.Gap))
			}
			c.Attrs = mergeAttrs(b.Attrs, m.Attrs, t.Attrs, whole, func(key string, base, ours, theirs any) {
				conflict(Conflict{Kind: "attribute", Clip: id, Property: key, Base: base, Ours: ours, Theirs: theirs,
					Message: fmt.Sprintf("clip %s: %s changed to %s and %s", id, key, shown(ours), shown(theirs))})
			})
			if !okIn {
				conflict(changedProperty(id, "in", b.In, m.In, t.In, "in point changed to %d and %d", m.In, t.In))
			}
			if !okOut {
				conflict(changedProperty(id, "out", b.Out, m.Out, t.Out, "out point changed to %d and %d", m.Out, t.Out))
			}
			if !okTrack {
				conflict(changedProperty(id, "track", b.Track, m.Track, t.Track, "moved to the %s and %s tracks", m.Track, t.Track))
			}
			if !okPos && okTrack {
				conflict(moved(id))
			}
			if !okLayer {
				conflict(changedProperty(id, "layer", b.Layer, m.Layer, t.Layer, "layer changed to %d and %d", m.Layer, t.Layer))
			}
			switch {
			case m.Pos != b.Pos && t.Pos == b.Pos:
				placedBy[id] = "mine"
			case t.Pos != b.Pos && m.Pos == b.Pos:
				placedBy[id] = "theirs"
			}
			merged[id] = c
		}
	}

	// Put each cut-up clip back: its parts, and the clips placed between
	// them, share out the keys from the clip's own key up to the next clip's.
	type run struct {
		track string
		start Key
		seq   []string
		parts map[string]Clip
	}
	var runs []run
	inRun := map[string]bool{}
	for _, g := range groups {
		seq, parts, found := s.mergeSplit(g.c, g.mine, g.theirs)
		conflicts = append(conflicts, found...)
		start, ok := pick(g.c.Pos, mine[g.c.ID].Pos, theirs[g.c.ID].Pos)
		if !ok {
			conflict(moved(g.c.ID))
		}
		// Each part takes the clip's other properties (sound, stacking, its
		// own fields) from a three-way merge: the cut-up clip in base, and
		// on each side the part that plays the same stretch (the clip itself
		// on a side that did not cut it). A side's change to the clip is kept
		// on the parts; two different changes are one conflict.
		reported := map[string]bool{}
		clash := func(c Conflict) {
			if !reported[c.Property] {
				reported[c.Property] = true
				conflict(c)
			}
		}
		for id, p := range parts {
			parts[id] = s.mergePart(g.c, partAt(g.mine, g.c, p.In), partAt(g.theirs, g.c, p.In), p, whole, clash)
		}
		runs = append(runs, run{g.c.Track, start, seq, parts})
		for _, id := range seq {
			inRun[id] = true
		}
	}
	for _, r := range runs {
		var next Key // "" is the end of the track
		before := func(k Key) bool { return k > r.start && (next == "" || k < next) }
		for id, c := range merged { // the nearest clip after this run on the same track
			if !inRun[id] && c.Track == r.track && before(c.Pos) {
				next = c.Pos
			}
		}
		for _, other := range runs {
			if other.track == r.track && before(other.start) {
				next = other.start
			}
		}
		keys := append([]Key{r.start}, keysBetween(r.start, next, len(r.seq)-1)...)
		for i, id := range r.seq {
			c, isPart := r.parts[id]
			if !isPart {
				var ok bool
				if c, ok = merged[id]; !ok {
					continue // an in-between clip the other side deleted
				}
			}
			c.Pos = keys[i]
			merged[id] = c
			delete(placedBy, id)
		}
	}

	// When both sides reordered a track, merge its order pair by pair.
	ordered := mergeOrder(base, mine, theirs, merged)
	conflicts = append(conflicts, ordered...)
	reported := map[string]bool{} // tracks mergeOrder found in conflict
	for _, c := range ordered {
		if clip, ok := merged[c.Clip]; ok {
			reported[clip.Track] = true
		} else {
			reported[base[c.Clip].Track] = true
		}
	}
	isPart := map[string]bool{}
	for _, r := range runs {
		for id := range r.parts {
			isPart[id] = true
		}
	}
	conflicts = append(conflicts, cutOrder(base, mine, theirs, merged, inRun, isPart, reported)...)
	conflicts = append(conflicts, neighborsDeleted(base, mine, theirs, placedBy)...)
	conflicts = append(conflicts, syncConflicts(base, mine, theirs, merged)...)

	// Both sides put clips into the same gap between two clips that stayed
	// put. The engine cannot know which should play first. Each track is
	// looked at on its own.
	anchor, curTrack := "", ""
	placed := map[string]string{} // side -> first clip it placed in this gap
	for _, c := range merged.Ordered() {
		if c.Track != curTrack {
			anchor, curTrack, placed = "", c.Track, map[string]string{}
		}
		side := placedBy[c.ID]
		if side == "" {
			anchor, placed = c.ID, map[string]string{}
			continue
		}
		if _, ok := placed[side]; !ok {
			placed[side] = c.ID
			if len(placed) == 2 {
				where := "at the start"
				if anchor != "" {
					where = "after " + anchor
				}
				conflict(Conflict{Kind: "same_place", Clip: anchor, Ours: placed["mine"], Theirs: placed["theirs"],
					Message: fmt.Sprintf("%s and %s were both placed %s", placed["mine"], placed["theirs"], where)})
			}
		}
	}
	return merged, conflicts
}

// TryMerge works out what mine would be if theirs were combined into it.
// It saves nothing.
func (s Store) TryMerge(mine, theirs string) (Timeline, []Conflict) {
	base, ok := s.MergeBase(mine, theirs)
	switch {
	case !ok:
		return nil, []Conflict{{Kind: "no_history", Message: "the two cuts share no history"}}
	case base == theirs: // nothing new on their side
		return s.Timeline(mine), nil
	case base == mine: // only they changed anything
		return s.Timeline(theirs), nil
	}
	m, t := s.Timeline(mine), s.Timeline(theirs)
	tl, conflicts := s.merge(s.Timeline(base), m, t)
	s.mergeSettings(base, mine, theirs, func(c Conflict) { conflicts = append(conflicts, c) })
	// Each side was valid, but the combination may not be. With other
	// conflicts the merged values are only placeholders, so look only when
	// the merge is otherwise clean: main must never hold what submit refuses.
	if len(conflicts) == 0 {
		conflicts = s.mergeValid(tl, m, t)
	}
	return tl, conflicts
}

// mergeSettings is the three-way merge of the versions' settings, one field
// at a time. A field both changed differently is passed to conflict, if it
// is given, and mine's value is kept.
func (s Store) mergeSettings(base, mine, theirs string, conflict func(Conflict)) Attrs {
	return mergeAttrs(s.Version(base).Settings, s.Version(mine).Settings, s.Version(theirs).Settings, setOf(s.Whole()),
		func(key string, b, o, t any) {
			if conflict != nil {
				conflict(Conflict{Kind: "setting", Property: key, Base: b, Ours: o, Theirs: t,
					Message: fmt.Sprintf("project %s changed to %s and %s", key, shown(o), shown(t))})
			}
		})
}
