package engine

import "testing"

// TestRematch checks that a clip an editor renamed while trimming its start
// gets its ID back, and that nothing else is renamed.
func TestRematch(t *testing.T) {
	base := Timeline{
		"market": {ID: "market", Track: "main", Kind: "video", Src: "reel", In: 0, Out: 4, Pos: pk(1)},
		"cave":   {ID: "cave", Track: "main", Kind: "video", Src: "reel", In: 4, Out: 9, Pos: pk(2)},
		"bells":  {ID: "bells", Track: "music", Kind: "audio", Src: "song", In: 0, Out: 9, Pos: pk(1)},
	}
	tests := []struct {
		name string
		in   []SnapClip
		want []string
	}{
		{
			name: "trim the start under a new ID: the old ID comes back",
			in: []SnapClip{
				{ID: "e1614429", Src: "reel", In: 1, Out: 4},
				{ID: "cave", Src: "reel", In: 4, Out: 9},
			},
			want: []string{"market", "cave"},
		},
		{
			name: "a split keeps the ID on the first part; the second part stays new",
			in: []SnapClip{
				{ID: "market", Src: "reel", In: 0, Out: 2},
				{ID: "uuid-1", Src: "reel", In: 2, Out: 4},
				{ID: "cave", Src: "reel", In: 4, Out: 9},
			},
			want: []string{"market", "uuid-1", "cave"},
		},
		{
			name: "a new clip from a different stretch is not mistaken for the deleted one",
			in: []SnapClip{
				{ID: "cave", Src: "reel", In: 4, Out: 9},
				{ID: "fresh", Src: "reel", In: 3, Out: 6},
			},
			want: []string{"cave", "fresh"},
		},
		{
			name: "the same stretch on another track is not the same clip",
			in: []SnapClip{
				{ID: "cave", Src: "reel", In: 4, Out: 9},
				{ID: "x", Track: "overlay", Src: "reel", In: 1, Out: 3},
			},
			want: []string{"cave", "x"},
		},
		{
			name: "a renamed audio clip on its own track comes back too",
			in: []SnapClip{
				{ID: "market", Src: "reel", In: 0, Out: 4},
				{ID: "cave", Src: "reel", In: 4, Out: 9},
				{ID: "a7", Track: "music", Kind: "audio", Src: "song", In: 2, Out: 9},
			},
			want: []string{"market", "cave", "bells"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rematch(base, tc.in)
			for i, c := range tc.in {
				if c.ID != tc.want[i] {
					t.Fatalf("clip %d is %q, want %q", i, c.ID, tc.want[i])
				}
			}
		})
	}
}

// TestFrom: an editor that gives a trimmed clip a new ID says which clip it
// was with "from", and keeps its history. Without "from" nothing is guessed:
// the clip is new and the old one deleted, and the guess is only offered.
func TestFrom(t *testing.T) {
	s := project(t)
	snap := checkout(t, s, "main", "a", 2, 10)
	snap.Clips[0].ID = "e1614429" // the editor's new ID for what is left of a

	if got := s.SuggestRenames(snap); got["e1614429"] != "a" {
		t.Errorf("suggestions %v, want e1614429 -> a", got)
	}
	guessed := snap
	guessed.Clips = append([]SnapClip{}, snap.Clips...)
	v, err := s.Accept("kim", "trim a, no from", guessed)
	if err != nil {
		t.Fatal(err)
	}
	if tl := s.Timeline(v); tl["a"].ID != "" || tl["e1614429"].In != 2 {
		t.Errorf("without from, a must be gone and e1614429 new: %s", show(tl))
	}

	snap.Clips[0].From = "a"
	v, err = s.Accept("lee", "trim a", snap)
	if err != nil {
		t.Fatal(err)
	}
	if tl := s.Timeline(v); tl["a"].In != 2 || tl["e1614429"].ID != "" {
		t.Errorf("with from, a must be trimmed: %s", show(tl))
	}
	if r := s.Version(v).Renamed; r["e1614429"] != "a" {
		t.Errorf("renamed %v, want the rename recorded", r)
	}

	for _, bad := range []struct {
		name  string
		clips func([]SnapClip) []SnapClip
	}{
		{"from a clip that never was", set("b", func(c *SnapClip) { c.ID, c.From = "x", "nope" })},
		{"from a clip still there", set("b", func(c *SnapClip) { c.ID, c.From = "x", "a" })},
		{"an old clip that says it is another", set("b", func(c *SnapClip) { c.From = "a" })},
	} {
		snap := s.Checkout(s.mustCut(t, "main"))
		for i := range snap.Clips {
			snap.Clips[i].Start = nil
		}
		snap.Clips = bad.clips(snap.Clips)
		if _, err := s.Accept("sam", bad.name, snap); CodeOf(err) != Invalid {
			t.Errorf("%s: %v, want invalid", bad.name, err)
		}
	}
}
