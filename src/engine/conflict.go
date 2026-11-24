package engine

import "fmt"

// Conflict is one change the two sides of a merge made that cannot both be
// kept. Ours is the side being merged into (main), theirs is the side coming
// in (the edit request). Message says it in words, as the command line prints
// it; the other fields say it as data, for a program to act on.
//
// Kind is one of a fixed list, and each kind fills in the same fields:
//
//	property     both changed one property of a clip differently. Property is
//	             src, media, file, duration, kind, in, out, track, layer,
//	             volume, gap, sync or position;
//	             Base, Ours and Theirs are its three values (src as a file
//	             name, volume as a multiplier, 1 for a clip with none).
//	             position has no values: it is a place in the order, not a
//	             number anyone set.
//	delete_edit  one side deleted the clip, the other edited it. Ours and
//	             Theirs are "deleted" or "edited".
//	both_added   both added a clip with this ID, but differently.
//	same_range   both changed the same part of a clip that was cut into
//	             parts. Ours and Theirs are the source ranges, [in, out].
//	same_place   both put clips in the same place. Clip is the clip they were
//	             put after or inside ("" for the start of a track); Ours and
//	             Theirs are the clips each side put there.
//	attribute    both changed one of a clip's other fields differently.
//	             Property is its path (color, fx.a); Base, Ours and Theirs
//	             its values as sent, left out where that side has none.
//	setting      the same for one of the timeline's other top-level fields.
//	             Clip is "".
//	no_history   the two cuts share no history, so there is nothing to merge
//	             from. Clip is "".
//	order        both sides reordered a track and the moves contradict each
//	             other (see merge_order.go). Ours and Theirs are the clips in each
//	             side's order.
//	neighbor_deleted  one side added Clip right next to a clip the other
//	             side deleted (Property). Ours and Theirs are "added" or
//	             "deleted".
//	sync         clips kept in sync (Property is the name) would be pulled
//	             apart, or both sides moved them differently. Base, Ours and
//	             Theirs are their offsets from Clip.
//	invalid      each side is valid, but together they make a timeline that
//	             submit would refuse (see validate). Clip is the clip that
//	             breaks the rule, "" for the whole timeline. Only reported
//	             when the merge has no other conflict.
type Conflict struct {
	Kind     string `json:"kind"`
	Clip     string `json:"clip"`
	Property string `json:"property,omitempty"`
	Base     any    `json:"base,omitempty"`
	Ours     any    `json:"ours,omitempty"`
	Theirs   any    `json:"theirs,omitempty"`
	Message  string `json:"message"`
}

func (c Conflict) String() string { return c.Message }

// Messages is the conflicts in words, one line each.
func Messages(conflicts []Conflict) []string {
	lines := make([]string, len(conflicts))
	for i, c := range conflicts {
		lines[i] = c.Message
	}
	return lines
}

// changedProperty is a property both sides set to different values.
func changedProperty(clip, property string, base, ours, theirs any, format string, a ...any) Conflict {
	return Conflict{Kind: "property", Clip: clip, Property: property, Base: base, Ours: ours, Theirs: theirs,
		Message: "clip " + clip + ": " + fmt.Sprintf(format, a...)}
}
