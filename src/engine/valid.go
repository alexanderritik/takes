package engine

import (
	"fmt"
	"maps"
	"slices"
)

// invalid is one rule a stored timeline breaks: the rules receive applies to
// what an editor submits. Clip is "" for a rule about the whole timeline.
type invalid struct {
	clip, message string
}

// validate checks a whole timeline against the rules receive applies to a
// submit. A merge combines two valid timelines property by property, so it
// can build one that neither side sent and that submit would refuse (one
// side's in with the other side's out). check runs it over every version.
//
// fresh says which clips to check one by one; nil checks them all. A clip
// that is exactly as one side submitted it was checked when it came in, and
// checking it again would turn a video replaced on disk since then into a
// merge conflict, which check already reports. The rules about the whole
// timeline are always applied.
func (s Store) validate(tl Timeline, fresh func(id string) bool) []invalid {
	if len(tl) == 0 {
		return []invalid{{"", "the timeline would be empty"}}
	}
	var out []invalid
	rate := s.Rate()
	durations := map[string]Clip{} // the first clip of each video to give a duration
	for _, id := range slices.Sorted(maps.Keys(tl)) {
		c := tl[id]
		if c.Duration != 0 {
			if other, ok := durations[c.Src]; ok && other.Duration != c.Duration {
				out = append(out, invalid{id, fmt.Sprintf("clips %s and %s give %s different durations (%d and %d frames)",
					other.ID, c.ID, c.Src, other.Duration, c.Duration)})
			} else if !ok {
				durations[c.Src] = c
			}
		}
		if fresh != nil && !fresh(id) {
			continue
		}
		switch {
		case c.ID != id:
			out = append(out, invalid{id, fmt.Sprintf("clip %s is stored under the id %q", id, c.ID)})
		case c.Src == "":
			out = append(out, invalid{id, fmt.Sprintf("clip %s has no src", id)})
		case c.Track == "":
			out = append(out, invalid{id, fmt.Sprintf("clip %s has no track", id)})
		case c.Kind != "video" && c.Kind != "audio":
			out = append(out, invalid{id, fmt.Sprintf("clip %s: kind must be video or audio, not %q", id, c.Kind)})
		case c.Volume.Value() < 0:
			out = append(out, invalid{id, fmt.Sprintf("clip %s: volume %g is below 0", id, c.Volume.Value())})
		case c.Gap < 0:
			out = append(out, invalid{id, fmt.Sprintf("clip %s: the space before it (%d frames) is negative", id, c.Gap)})
		default:
			if err := s.checkRange(SnapClip{ID: id, Src: c.Src, Duration: c.Duration, In: c.In, Out: c.Out}, rate); err != nil {
				out = append(out, invalid{id, err.Error()})
			}
		}
	}
	return out
}

// mergeValid turns what validate finds in a merged timeline into conflicts.
// Only clips the merge made, that are not as either side sent them, are
// checked one by one.
func (s Store) mergeValid(merged, mine, theirs Timeline) []Conflict {
	fresh := func(id string) bool {
		c := merged[id]
		m, inMine := mine[id]
		t, inTheirs := theirs[id]
		return !(inMine && m == c) && !(inTheirs && t == c)
	}
	var conflicts []Conflict
	for _, p := range s.validate(merged, fresh) {
		conflicts = append(conflicts, Conflict{Kind: "invalid", Clip: p.clip,
			Message: "the two edits combine into a timeline that cannot be played: " + p.message})
	}
	return conflicts
}
