package engine

import "testing"

// approve approves cut's request and fails the test on a conflict.
func approve(t *testing.T, s Store, cut string) Approval {
	t.Helper()
	a, err := s.Approve(cut)
	if err != nil || len(a.Conflicts) > 0 {
		t.Fatalf("approve %s: %v %v", cut, err, Messages(a.Conflicts))
	}
	return a
}

// TestBlameAfterUpdate checks credit when a request was brought up to date
// with main before it was approved. alice trims a, bob trims b, bob is
// approved, alice updates with main and is approved. Blame on main must say
// that alice's change came in through her approval and bob's through his,
// not that alice's was made on main itself.
func TestBlameAfterUpdate(t *testing.T) {
	s := project(t)
	va, err := s.Accept("alice", "trim a", checkout(t, s, "main", "a", 0, 5))
	if err != nil {
		t.Fatal(err)
	}
	vb, err := s.Accept("bob", "trim b", checkout(t, s, "main", "b", 12, 20))
	if err != nil {
		t.Fatal(err)
	}
	approve(t, s, "bob")
	if _, err := s.Update("alice"); err != nil {
		t.Fatal(err)
	}
	approve(t, s, "alice")

	main := s.mustCut(t, "main")
	// main's own chain (first parents) must be main's states, not alice's.
	for _, v := range s.mainlineOf(main).chain {
		if v == va {
			t.Errorf("alice's own version %.8s is on main's mainline: her edit looks made on main", va)
		}
	}
	msg := func(v string) string {
		if v == "" {
			return ""
		}
		return s.Version(v).Message
	}
	blame := map[string]Change{}
	for _, b := range s.Blame(main) {
		blame[b.ID] = b.Last
	}
	if got := blame["a"]; got.Version != va || got.Via == "" || msg(got.Via) != "approve alice: trim a" {
		t.Errorf("blame a = %.8s via %.8s (%q), want %.8s via alice's approval", got.Version, got.Via, msg(got.Via), va)
	}
	// bob's approval was a fast-forward, so his version is itself a state of
	// main: no Via, and above all not credited to alice's update.
	if got := blame["b"]; got.Version != vb || got.Via != "" {
		t.Errorf("blame b = %.8s via %.8s (%q), want %.8s made on main's line", got.Version, got.Via, msg(got.Via), vb)
	}
	h := s.ClipHistory(main, "a")
	if len(h) == 0 || h[0].Version != va || msg(h[0].Via) != "approve alice: trim a" {
		t.Errorf("history of a = %+v, want alice's trim via her approval first", h)
	}
}

// TestApproveFastForward checks that a request made straight on top of main
// still moves main forward without a version of its own.
func TestApproveFastForward(t *testing.T) {
	s := project(t)
	va, err := s.Accept("alice", "trim a", checkout(t, s, "main", "a", 0, 5))
	if err != nil {
		t.Fatal(err)
	}
	if a := approve(t, s, "alice"); a.Merged || a.Version != va {
		t.Errorf("approve = %+v, want a fast-forward to %.8s", a, va)
	}
}
