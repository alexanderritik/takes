package engine

import (
	"os"
	"reflect"
	"testing"
)

// TestConflictData checks that every kind of conflict says, as data, what
// collided: the kind, the clip, and the values on each side. Programs act on
// these fields, so they are part of the command line's contract.
func TestConflictData(t *testing.T) {
	s := testStore(t)
	base := Timeline{
		"take": {ID: "take", Track: "main", Kind: "video", Src: "take.mp4", In: 0, Out: 45, Pos: pk(1)},
		"end":  {ID: "end", Track: "main", Kind: "video", Src: "take.mp4", In: 50, Out: 60, Pos: pk(2)},
	}
	tests := []struct {
		name         string
		mine, theirs []string
		want         Conflict // Message is only checked for being there
	}{
		{
			name: "both trim the start differently",
			mine: []string{"take 2-45", "end"}, theirs: []string{"take 3-45", "end"},
			want: Conflict{Kind: "property", Clip: "take", Property: "in", Base: int64(0), Ours: int64(2), Theirs: int64(3)},
		},
		{
			name: "one deletes, the other edits",
			mine: []string{"take"}, theirs: []string{"take", "end 50-55"},
			want: Conflict{Kind: "delete_edit", Clip: "end", Ours: "deleted", Theirs: "edited"},
		},
		{
			name: "one edits, the other deletes",
			mine: []string{"take", "end 50-55"}, theirs: []string{"take"},
			want: Conflict{Kind: "delete_edit", Clip: "end", Ours: "edited", Theirs: "deleted"},
		},
		{
			name: "both add a clip under one ID",
			mine: []string{"take", "end", "x 70-72"}, theirs: []string{"take", "end", "x 80-82"},
			want: Conflict{Kind: "both_added", Clip: "x"},
		},
		{
			name: "both cut out overlapping parts",
			mine: []string{"take 0-20", "a 30-45", "end"}, theirs: []string{"take 0-25", "b 35-45", "end"},
			want: Conflict{Kind: "same_range", Clip: "take", Ours: []int64{20, 30}, Theirs: []int64{25, 35}},
		},
		{
			name: "both insert at the same cut inside a clip",
			mine: []string{"take 0-20", "x 70-72", "a 20-45", "end"}, theirs: []string{"take 0-20", "y 80-82", "b 20-45", "end"},
			want: Conflict{Kind: "same_place", Clip: "take", Ours: "x", Theirs: "y"},
		},
		{
			name: "both insert in the same gap",
			mine: []string{"take", "x 70-72", "end"}, theirs: []string{"take", "y 80-82", "end"},
			want: Conflict{Kind: "same_place", Clip: "take", Ours: "x", Theirs: "y"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, conflicts := s.merge(base, edit(t, s, base, tc.mine...), edit(t, s, base, tc.theirs...))
			if len(conflicts) != 1 {
				t.Fatalf("want 1 conflict, got %d: %v", len(conflicts), conflicts)
			}
			got := conflicts[0]
			if got.Message == "" {
				t.Errorf("conflict has no message: %+v", got)
			}
			got.Message = ""
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got  %#v\nwant %#v", got, tc.want)
			}
		})
	}

	t.Run("two cuts with no shared history", func(t *testing.T) {
		for _, sub := range []string{"objects", "cuts", "requests", "media"} {
			must(os.MkdirAll(s.Dir+sub, 0o755))
		}
		a := s.save(base, nil, "import", "one")
		b := s.save(Timeline{"end": base["end"]}, nil, "import", "another")
		_, conflicts := s.TryMerge(a, b)
		if len(conflicts) != 1 || conflicts[0].Kind != "no_history" || conflicts[0].Message == "" {
			t.Fatalf("got %+v, want one no_history conflict", conflicts)
		}
	})
}
