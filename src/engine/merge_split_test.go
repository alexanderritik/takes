package engine

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// edit turns "id in-out" lines into the timeline an agent would submit on
// top of parent. A bare "id" keeps that clip of the parent unchanged.
func edit(t *testing.T, s Store, parent Timeline, lines ...string) Timeline {
	t.Helper()
	var clips []SnapClip
	for _, line := range lines {
		var c SnapClip
		if n, _ := fmt.Sscanf(line, "%s %d-%d", &c.ID, &c.In, &c.Out); n != 3 {
			p, ok := parent[line]
			if !ok {
				t.Fatalf("bad clip %q", line)
			}
			c = SnapClip{ID: p.ID, In: p.In, Out: p.Out}
		}
		c.Src, c.Kind = "take.mp4", "video"
		clips = append(clips, c)
	}
	tl, err := s.receive(parent, clips)
	if err != nil {
		t.Fatal(err)
	}
	return tl
}

// played lists a timeline as the source ranges it plays, in order.
func played(tl Timeline) string {
	var out []string
	for _, c := range tl.Ordered() {
		out = append(out, fmt.Sprintf("%v-%v", c.In, c.Out))
	}
	return strings.Join(out, " ")
}

// testStore is a store on an empty folder, for tests that save nothing.
// Every video file is 100 seconds long and has pictures. Projects the tests
// make run at one frame a second, so frames read as seconds.
func testStore(t *testing.T) Store {
	t.Helper()
	probe = func(string) (facts, error) { return facts{seconds: 100, picture: true, rate: Rate{1, 1}}, nil }
	return Open(t.TempDir())
}

func TestMergeByRange(t *testing.T) {
	s := testStore(t)
	// One 45s take, then a separate clip from later in the same video.
	base := Timeline{
		"take": {ID: "take", Track: "main", Kind: "video", Src: "take.mp4", In: 0, Out: 45, Pos: pk(1)},
		"end":  {ID: "end", Track: "main", Kind: "video", Src: "take.mp4", In: 50, Out: 60, Pos: pk(2)},
	}

	tests := []struct {
		name     string
		mine     []string
		theirs   []string
		want     string // source ranges played, in order
		conflict string // text a conflict must contain, or "" for a clean merge
	}{
		{
			name:   "edits far apart on one take",
			mine:   []string{"take 2-8", "a 10-45", "end"},
			theirs: []string{"take 0-30", "b 35-45", "end"},
			want:   "2-8 10-30 35-45 50-60",
		},
		{
			name:   "one side only trims, the other cuts the middle",
			mine:   []string{"take 3-45", "end"},
			theirs: []string{"take 0-20", "b 25-45", "end"},
			want:   "3-20 25-45 50-60",
		},
		{
			name:   "both remove exactly the same part",
			mine:   []string{"take 0-20", "a 25-45", "end"},
			theirs: []string{"take 0-20", "b 25-45", "end"},
			want:   "0-20 25-45 50-60",
		},
		{
			name:     "removed parts overlap",
			mine:     []string{"take 0-20", "a 30-45", "end"},
			theirs:   []string{"take 0-25", "b 35-45", "end"},
			conflict: "both sides changed the same frames",
		},
		{
			name:   "each side inserts a clip at its own cut",
			mine:   []string{"take 0-8", "x 70-72", "a 10-45", "end"},
			theirs: []string{"take 0-30", "y 80-82", "b 35-45", "end"},
			want:   "0-8 70-72 10-30 80-82 35-45 50-60",
		},
		{
			name:   "a cut with nothing removed stays a cut",
			mine:   []string{"take 0-20", "x 70-72", "a 20-45", "end"},
			theirs: []string{"take 2-45", "end"},
			want:   "2-20 70-72 20-45 50-60",
		},
		{
			name:     "both insert at the same cut",
			mine:     []string{"take 0-20", "x 70-72", "a 20-45", "end"},
			theirs:   []string{"take 0-20", "y 80-82", "b 20-45", "end"},
			conflict: "both placed at the same cut",
		},
		{
			name:   "one side cuts the take, the other edits a different clip",
			mine:   []string{"take 0-10", "a 15-45", "end"},
			theirs: []string{"take", "end 50-55"},
			want:   "0-10 15-45 50-55",
		},
		{
			name:   "one side cuts the take, the other adds a clip after it",
			mine:   []string{"take 0-10", "a 15-45", "end"},
			theirs: []string{"take", "y 80-82", "end"},
			want:   "0-10 15-45 80-82 50-60",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			merged, conflicts := s.merge(base, edit(t, s, base, tc.mine...), edit(t, s, base, tc.theirs...))
			if tc.conflict != "" {
				if !strings.Contains(strings.Join(Messages(conflicts), "\n"), tc.conflict) {
					t.Fatalf("want a conflict containing %q, got %q", tc.conflict, conflicts)
				}
				return
			}
			if len(conflicts) > 0 {
				t.Fatalf("unexpected conflicts: %q", conflicts)
			}
			if got := played(merged); got != tc.want {
				t.Errorf("played %q, want %q", got, tc.want)
			}
			// The same merge the other way round must play the same thing.
			swapped, conflicts := s.merge(base, edit(t, s, base, tc.theirs...), edit(t, s, base, tc.mine...))
			if got := played(swapped); len(conflicts) > 0 || got != tc.want {
				t.Errorf("swapped sides: played %q (conflicts %q), want %q", got, conflicts, tc.want)
			}
		})
	}
}

// cutRecv receives clips on top of parent, failing the test on an error.
func cutRecv(t *testing.T, s Store, parent Timeline, clips ...SnapClip) Timeline {
	t.Helper()
	for i := range clips {
		clips[i].Src, clips[i].Kind = "take.mp4", "video"
	}
	tl, err := s.receive(parent, clips)
	if err != nil {
		t.Fatal(err)
	}
	return tl
}

// TestSplitKeepsChanges: one side cuts c in two, the other changes c's
// volume and color. Both parts keep the change; it used to be dropped,
// and two different colors used to give neither, without a conflict.
func TestSplitKeepsChanges(t *testing.T) {
	s := testStore(t)
	must(writeProject(s))
	base := cutRecv(t, s, Timeline{}, SnapClip{ID: "c", In: 0, Out: 10})
	color := func(c string) Attrs {
		a, _ := makeAttrs(map[string]json.RawMessage{"color": json.RawMessage(`"` + c + `"`)})
		return a
	}
	cut := cutRecv(t, s, base, SnapClip{ID: "c", In: 0, Out: 4}, SnapClip{ID: "c2", In: 5, Out: 10})
	louder := cutRecv(t, s, base, SnapClip{ID: "c", In: 0, Out: 10, Volume: Vol(2), Attrs: color("red")})
	merged, conflicts := s.merge(base, cut, louder)
	if len(conflicts) > 0 {
		t.Fatalf("conflicts: %v", Messages(conflicts))
	}
	for _, id := range []string{"c", "c2"} {
		if c := merged[id]; c.Volume != Vol(2) || c.Attrs != color("red") {
			t.Errorf("part %s: volume %s, fields %s; want 200%% and red", id, c.Volume, c.Attrs)
		}
	}
	// The cutting side also colors, differently: one conflict, not one per part.
	cutBlue := cutRecv(t, s, base, SnapClip{ID: "c", In: 0, Out: 4, Attrs: color("blue")}, SnapClip{ID: "c2", In: 5, Out: 10, Attrs: color("blue")})
	if _, conflicts := s.merge(base, cutBlue, louder); len(conflicts) != 1 || conflicts[0].Property != "color" {
		t.Errorf("red against blue: %+v, want one color conflict", conflicts)
	}
}

// TestSplitKeepsID: mine trims c's start to 2, theirs cuts c at 2. The
// frames 3-10 play, and still as c: its history and other requests' edits
// of c carry on. The part used to be named after theirs' new clip.
func TestSplitKeepsID(t *testing.T) {
	s := testStore(t)
	must(writeProject(s))
	base := cutRecv(t, s, Timeline{}, SnapClip{ID: "c", In: 0, Out: 10})
	trimmed := cutRecv(t, s, base, SnapClip{ID: "c", In: 2, Out: 10})
	cut := cutRecv(t, s, base, SnapClip{ID: "c", In: 0, Out: 2}, SnapClip{ID: "t1", In: 3, Out: 10})
	merged, conflicts := s.merge(base, trimmed, cut)
	if len(conflicts) > 0 || played(merged) != "3-10" || merged["c"].In != 3 {
		t.Fatalf("merged %s (%v), want c playing 3-10", show(merged), Messages(conflicts))
	}
}

// TestCutOrderConflict is seed 502 of the property test: mine cuts c0 and
// moves the second part after c1; theirs puts a new clip n between c0 and
// c1. Laying out the parts used to push c1 ahead of n without a word.
func TestCutOrderConflict(t *testing.T) {
	s := testStore(t)
	must(writeProject(s))
	base := cutRecv(t, s, Timeline{}, SnapClip{ID: "c0", In: 0, Out: 10}, SnapClip{ID: "c1", In: 15, Out: 25})
	mine := cutRecv(t, s, base, SnapClip{ID: "c0", In: 0, Out: 4}, SnapClip{ID: "c1", In: 15, Out: 25}, SnapClip{ID: "m1", In: 5, Out: 10})
	theirs := cutRecv(t, s, base, SnapClip{ID: "c0", In: 0, Out: 10}, SnapClip{ID: "n", In: 40, Out: 45}, SnapClip{ID: "c1", In: 15, Out: 25})
	merged, conflicts := s.merge(base, mine, theirs)
	ok := false
	for _, c := range conflicts {
		ok = ok || c.Kind == "order"
	}
	order := map[string]int{}
	for i, c := range merged.Ordered() {
		order[c.ID] = i
	}
	if !ok && order["n"] > order["c1"] {
		t.Fatalf("n played after c1 with no conflict: %s", show(merged))
	}
}

// TestCutOrderNotTwice: both sides move a clip to the start, and one side
// also cuts another clip in two. That is one clash of orders, reported once
// by mergeOrder; it used to be reported again for the cut clip, with no
// clips named (ours and theirs null).
func TestCutOrderNotTwice(t *testing.T) {
	s := testStore(t)
	must(writeProject(s))
	base := cutRecv(t, s, Timeline{}, SnapClip{ID: "a", In: 0, Out: 10}, SnapClip{ID: "b", In: 10, Out: 20},
		SnapClip{ID: "c", In: 20, Out: 30}, SnapClip{ID: "d", In: 30, Out: 40})
	mine := cutRecv(t, s, base, SnapClip{ID: "c", In: 20, Out: 30}, SnapClip{ID: "a", In: 0, Out: 10},
		SnapClip{ID: "b", In: 10, Out: 15}, SnapClip{ID: "b2", In: 15, Out: 20}, SnapClip{ID: "d", In: 30, Out: 40})
	theirs := cutRecv(t, s, base, SnapClip{ID: "d", In: 30, Out: 40}, SnapClip{ID: "a", In: 0, Out: 10},
		SnapClip{ID: "b", In: 10, Out: 20}, SnapClip{ID: "c", In: 20, Out: 30})
	_, conflicts := s.merge(base, mine, theirs)
	orders := 0
	for _, c := range conflicts {
		if c.Kind == "order" {
			orders++
			if c.Clip == "b" {
				t.Errorf("the clash was reported again for the cut clip: %+v", c)
			}
		}
		if c.Kind == "order" && (c.Ours == nil || c.Theirs == nil) {
			t.Errorf("order conflict with no clips named: %+v", c)
		}
	}
	if orders != 1 {
		t.Errorf("got %d order conflicts, want 1: %v", orders, Messages(conflicts))
	}
}

// TestCutOrderNamesClips: an order conflict found around a cut clip names
// the two clips in each side's order, never null.
func TestCutOrderNamesClips(t *testing.T) {
	s := testStore(t)
	must(writeProject(s))
	base := cutRecv(t, s, Timeline{}, SnapClip{ID: "c0", In: 0, Out: 10}, SnapClip{ID: "c1", In: 15, Out: 25})
	mine := cutRecv(t, s, base, SnapClip{ID: "c0", In: 0, Out: 4}, SnapClip{ID: "c1", In: 15, Out: 25}, SnapClip{ID: "m1", In: 5, Out: 10})
	theirs := cutRecv(t, s, base, SnapClip{ID: "c0", In: 0, Out: 10}, SnapClip{ID: "n", In: 40, Out: 45}, SnapClip{ID: "c1", In: 15, Out: 25})
	_, conflicts := s.merge(base, mine, theirs)
	for _, c := range conflicts {
		if c.Kind == "order" {
			if ours, _ := c.Ours.([]string); len(ours) == 0 {
				t.Errorf("ours %#v, want the clips in main's order", c.Ours)
			}
			if theirs, _ := c.Theirs.([]string); len(theirs) == 0 {
				t.Errorf("theirs %#v, want the clips in the request's order", c.Theirs)
			}
		}
	}
}
