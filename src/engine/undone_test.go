package engine

import "testing"

// TestReapproveAfterRevert checks the case git leaves silent: kim's trim of
// a is approved, then undone by a revert. kim submits more work on her cut
// and it is approved; the trim of a does not come back, because it is
// already in main's history. Review and approve must say so.
func TestReapproveAfterRevert(t *testing.T) {
	s := project(t)
	v1 := s.mustCut(t, "main")
	trim, err := s.Accept("kim", "trim a", checkout(t, s, "main", "a", 0, 5))
	if err != nil {
		t.Fatal(err)
	}
	approve(t, s, "kim")
	revert, err := s.Revert("main", v1, "owner", "not that trim")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Version(revert).Reverts; got != v1 {
		t.Fatalf("revert records %q, want %.8s", got, v1)
	}

	// No request is open: nothing to warn about.
	if u := s.Undone(s.mustCut(t, "main"), s.mustCut(t, "main")); len(u) != 0 {
		t.Errorf("main against itself: %+v", u)
	}

	if _, err := s.Accept("kim", "trim b", checkout(t, s, "kim", "b", 12, 20)); err != nil {
		t.Fatal(err)
	}
	u := s.Undone(s.mustCut(t, "main"), s.mustCut(t, "kim"))
	if len(u) != 1 || u[0].Version != trim || u[0].RevertedBy != revert || u[0].Author != "kim" {
		t.Fatalf("undone = %+v, want kim's trim, reverted by %.8s", u, revert)
	}
	a := approve(t, s, "kim")
	if len(a.Undone) != 1 || a.Undone[0].Version != trim {
		t.Errorf("approve = %+v, want the same warning", a)
	}
	if tl := s.Timeline(a.Version); tl["a"].Out != 10 || tl["b"].In != 12 {
		t.Errorf("after approve: a %d-%d b %d-%d; want a as reverted (0-10) and b trimmed", tl["a"].In, tl["a"].Out, tl["b"].In, tl["b"].Out)
	}
}

// TestRevertOfRevert checks that undoing a revert clears the warning: the
// trim is back on main, so a request that holds it hides nothing.
func TestRevertOfRevert(t *testing.T) {
	s := project(t)
	v1 := s.mustCut(t, "main")
	if _, err := s.Accept("kim", "trim a", checkout(t, s, "main", "a", 0, 5)); err != nil {
		t.Fatal(err)
	}
	trimmed := approve(t, s, "kim").Version
	if _, err := s.Revert("main", v1, "owner", "not that trim"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Revert("main", trimmed, "owner", "yes, that trim"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Accept("kim", "trim b", checkout(t, s, "kim", "b", 12, 20)); err != nil {
		t.Fatal(err)
	}
	if u := s.Undone(s.mustCut(t, "main"), s.mustCut(t, "kim")); len(u) != 0 {
		t.Errorf("undone after the revert was reverted: %+v", u)
	}
}
