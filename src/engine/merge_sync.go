package engine

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Keeping clips in sync.
//
// Two edits can each be right and still break something together: one side
// trims a shot, so everything after it on that track starts earlier, while
// the other lines the music up with the shot where it used to be. No clip
// property clashes, yet the music now drifts off the picture.
//
// Clips that must stay together say so with the same sync name. Their
// offsets (each clip's start, less the start of the first of them) are
// merged as one value with the three-way rule: if one side changed them,
// that change is kept; if both did, or if the merge gives offsets that
// neither side had, that is a conflict. Takes knows nothing else about
// what plays together; only what is declared is guarded.

// syncConflicts checks every sync group of merged.
func syncConflicts(base, mine, theirs, merged Timeline) []Conflict {
	groups := map[string][]string{}
	for id, c := range merged {
		if c.Sync != "" {
			groups[c.Sync] = append(groups[c.Sync], id)
		}
	}
	if len(groups) == 0 {
		return nil
	}
	sb, sm, st, sx := base.Starts(), mine.Starts(), theirs.Starts(), merged.Starts()
	var conflicts []Conflict
	for _, name := range slices.Sorted(maps.Keys(groups)) {
		// The clips of the group that every version has, in the group.
		var ids []string
		for _, id := range groups[name] {
			if base[id].Sync == name && mine[id].Sync == name && theirs[id].Sync == name {
				ids = append(ids, id)
			}
		}
		if len(ids) < 2 {
			continue
		}
		slices.Sort(ids)
		offsets := func(starts map[string]int64) string {
			var parts []string
			for _, id := range ids[1:] {
				parts = append(parts, fmt.Sprintf("%s%+d", id, starts[id]-starts[ids[0]]))
			}
			return strings.Join(parts, " ")
		}
		ob, om, ot, ox := offsets(sb), offsets(sm), offsets(st), offsets(sx)
		want, ok := pick(ob, om, ot)
		switch {
		case !ok:
			conflicts = append(conflicts, Conflict{Kind: "sync", Clip: ids[0], Property: name, Base: ob, Ours: om, Theirs: ot,
				Message: fmt.Sprintf("clips %s are kept in sync (%s), and both sides moved them differently", strings.Join(ids, ", "), name)})
		case ox != want:
			conflicts = append(conflicts, Conflict{Kind: "sync", Clip: ids[0], Property: name, Base: ob, Ours: om, Theirs: ot,
				Message: fmt.Sprintf("clips %s are kept in sync (%s), but together the two edits move them apart: relative to %s they would start at %s, which neither side asked for",
					strings.Join(ids, ", "), name, ids[0], ox)})
		}
	}
	return conflicts
}
