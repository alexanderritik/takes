package engine

import (
	"encoding/json"
	"testing"
)

// TestWholeField: mine changes the effect's type, theirs its settings.
// Merged key by key that is a glow with the blur's radius, an effect nobody
// made. Declared whole, it is a conflict.
func TestWholeField(t *testing.T) {
	s := project(t)
	fx := func(f string) func(c *SnapClip) {
		return func(c *SnapClip) { c.Attrs, _ = makeAttrs(map[string]json.RawMessage{"fx": json.RawMessage(f)}) }
	}
	submit(t, s, "setup", set("a", fx(`{"type":"blur","params":{"r":1}}`)))
	approve(t, s, "setup")
	submit(t, s, "kim", set("a", fx(`{"type":"glow","params":{"r":1}}`)))
	submit(t, s, "lee", set("a", fx(`{"type":"blur","params":{"r":3}}`)))
	approve(t, s, "kim")

	if tl, c := s.TryMerge(s.mustCut(t, "main"), s.mustCut(t, "lee")); len(c) != 0 || tl["a"].Attrs != `{"fx":{"type":"glow","params":{"r":3}}}` {
		t.Fatalf("key by key: %v %s", Messages(c), tl["a"].Attrs)
	}
	if err := s.SetWhole([]string{"fx", "fx"}); err != nil {
		t.Fatal(err)
	}
	if got := s.Whole(); len(got) != 1 || got[0] != "fx" {
		t.Fatalf("whole = %v", got)
	}
	_, c := s.TryMerge(s.mustCut(t, "main"), s.mustCut(t, "lee"))
	if len(c) != 1 || c[0].Kind != "attribute" || c[0].Property != "fx" {
		t.Fatalf("whole fx: %+v, want one conflict on fx", c)
	}
	if err := s.SetWhole([]string{".fx"}); CodeOf(err) != Invalid {
		t.Errorf("bad name: %v", err)
	}
	// The rate and format survive.
	if err := s.CheckFormat(); err != nil || s.Rate() != (Rate{1, 1}) {
		t.Errorf("project after SetWhole: %v %v", err, s.Rate())
	}
}
