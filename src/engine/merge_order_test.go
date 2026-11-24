package engine

import "testing"

// TestBothReorder: mine swaps a and b, theirs swaps c and d. Both moves
// are kept.
func TestBothReorder(t *testing.T) {
	s := testStore(t)
	must(writeProject(s))
	base := edit(t, s, Timeline{}, "a 0-10", "b 15-25", "c 30-40", "d 45-55")
	mine := edit(t, s, base, "b", "a", "c", "d")
	theirs := edit(t, s, base, "a", "b", "d", "c")
	merged, conflicts := s.merge(base, mine, theirs)
	if len(conflicts) > 0 {
		t.Fatalf("conflicts: %v", Messages(conflicts))
	}
	if got := played(merged); got != "15-25 0-10 45-55 30-40" {
		t.Fatalf("merged plays %s, want b a d c", got)
	}
}

// TestOrderCircle is seed 1930 of the property test, in letters: mine
// swaps a and b, theirs swaps b and c, and both keep a before c. No order
// keeps b<a (mine), c<b (theirs) and a<c (both): an order conflict, where
// the sort keys used to drop one move without a word.
func TestOrderCircle(t *testing.T) {
	s := testStore(t)
	must(writeProject(s))
	base := edit(t, s, Timeline{}, "a 0-10", "b 15-25", "c 30-40")
	mine := edit(t, s, base, "b", "a", "c")
	theirs := edit(t, s, base, "a", "c", "b")
	_, conflicts := s.merge(base, mine, theirs)
	if len(conflicts) != 1 || conflicts[0].Kind != "order" {
		t.Fatalf("conflicts %+v, want one order conflict", conflicts)
	}
	t.Log(conflicts[0].Message)
}

// TestInsertNextToDeleted: mine puts new clip n between a and b, theirs
// deletes a (or b). Where n belongs is a question only a person can answer,
// so it is a conflict, not a guess.
func TestInsertNextToDeleted(t *testing.T) {
	s := testStore(t)
	must(writeProject(s))
	base := edit(t, s, Timeline{}, "a 0-10", "b 15-25", "c 30-40")
	mine := edit(t, s, base, "a", "n 50-55", "b", "c")
	for _, tc := range []struct {
		name   string
		theirs []string
	}{{"before it deleted", []string{"b", "c"}}, {"after it deleted", []string{"a", "c"}}} {
		t.Run(tc.name, func(t *testing.T) {
			theirs := edit(t, s, base, tc.theirs...)
			for _, way := range []struct {
				m, t Timeline
			}{{mine, theirs}, {theirs, mine}} {
				_, conflicts := s.merge(base, way.m, way.t)
				if len(conflicts) != 1 || conflicts[0].Kind != "neighbor_deleted" || conflicts[0].Clip != "n" {
					t.Fatalf("conflicts %+v, want neighbor_deleted on n", conflicts)
				}
			}
		})
	}
	// A deletion further away is no business of n's.
	theirs := edit(t, s, base, "a", "b")
	if _, conflicts := s.merge(base, mine, theirs); len(conflicts) != 0 {
		t.Fatalf("deleting c: %v", Messages(conflicts))
	}
}
