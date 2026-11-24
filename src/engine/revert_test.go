package engine

import (
	"os"
	"testing"
)

// TestRevert checks the "after two edits I do not want this" case: main goes
// back to version 1's timeline, nothing is lost, and the undo is its own
// version with a commit id and message.
func TestRevert(t *testing.T) {
	s := testStore(t)
	for _, sub := range []string{"objects", "cuts", "requests", "media"} {
		must(os.MkdirAll(s.Dir+sub, 0o755))
	}

	base := Timeline{
		"a": {ID: "a", Track: "main", Kind: "video", Src: "take.mp4", In: 0, Out: 10, Pos: pk(1)},
		"b": {ID: "b", Track: "main", Kind: "video", Src: "take.mp4", In: 10, Out: 20, Pos: pk(2)},
	}
	v1 := s.save(base, nil, "import", "import take.mp4")
	s.setCut("main", v1)

	// Two edits land on main, as if two requests were approved.
	e1 := edit(t, s, base, "a 0-5", "b")
	v2 := s.save(e1, []string{v1}, "priya", "tighten a")
	s.setCut("main", v2)
	e2 := edit(t, s, e1, "a 0-5", "b 12-20")
	v3 := s.save(e2, []string{v2}, "sam", "trim b")
	s.setCut("main", v3)

	// After two edits, undo back to v1.
	v4, err := s.Revert("main", v1, "owner", "drop the trims, back to the import")
	if err != nil {
		t.Fatal(err)
	}

	// main now plays v1's timeline again...
	if got := s.Version(s.mustCut(t, "main")).Tree; got != s.Version(v1).Tree {
		t.Fatalf("main does not play v1's timeline after revert")
	}
	// ...but as a brand-new version, forward of v3, with its own message.
	rv := s.Version(v4)
	if len(rv.Parents) != 1 || rv.Parents[0] != v3 {
		t.Fatalf("revert parent = %v, want [%s]", rv.Parents, v3)
	}
	if rv.Message != "drop the trims, back to the import" {
		t.Fatalf("revert message = %q", rv.Message)
	}
	// Nothing is lost: every earlier version is still readable.
	for _, v := range []string{v1, v2, v3} {
		if !s.Has(v) {
			t.Fatalf("version %.8s was lost by the revert", v)
		}
	}

	// A short commit id from the log resolves to the full version.
	if got, ok := s.Find(v1[:8]); !ok || got != v1 {
		t.Fatalf("Find(%.8s) = %q, %v", v1, got, ok)
	}

	// Guard rails.
	if _, err := s.Revert("main", "ffff", "owner", ""); err == nil {
		t.Fatalf("revert to an unknown version should fail")
	}
	if _, err := s.Revert("main", v4, "owner", ""); err == nil {
		t.Fatalf("revert to the timeline already playing should fail")
	}
}

func (s Store) mustCut(t *testing.T, name string) string {
	t.Helper()
	v, ok := s.Cut(name)
	if !ok {
		t.Fatalf("no cut %q", name)
	}
	return v
}
