package engine

import (
	"strings"
	"testing"
)

// submit opens a request for cut from main with clips changed by change.
func submit(t *testing.T, s Store, cut string, change func(clips []SnapClip) []SnapClip) {
	t.Helper()
	snap := s.Checkout(s.mustCut(t, "main"))
	for i := range snap.Clips {
		snap.Clips[i].Start = nil
	}
	snap.Clips = change(snap.Clips)
	if _, err := s.Accept(cut, "edit by "+cut, snap); err != nil {
		t.Fatalf("submit %s: %v", cut, err)
	}
}

// set changes clip id in clips.
func set(id string, f func(c *SnapClip)) func([]SnapClip) []SnapClip {
	return func(clips []SnapClip) []SnapClip {
		for i := range clips {
			if clips[i].ID == id {
				f(&clips[i])
			}
		}
		return clips
	}
}

// only keeps clip id.
func only(id string) func([]SnapClip) []SnapClip {
	return func(clips []SnapClip) []SnapClip {
		var out []SnapClip
		for _, c := range clips {
			if c.ID == id {
				out = append(out, c)
			}
		}
		return out
	}
}

// TestMergeNeverInvalid checks that two edits that are each valid, but that
// would combine into a timeline submit refuses, are a conflict, and that
// main is left as it was.
func TestMergeNeverInvalid(t *testing.T) {
	for _, tc := range []struct {
		name          string
		first, second func([]SnapClip) []SnapClip
		clip, want    string
	}{
		{"in after out",
			set("a", func(c *SnapClip) { c.In = 8 }),  // a 8-10
			set("a", func(c *SnapClip) { c.Out = 5 }), // a 0-5
			"a", "in (8) must be 0 or more, and before out (5)"},
		{"one video, two lengths",
			set("a", func(c *SnapClip) { c.Duration = 100 }), // take.mp4 is 100 frames, says one
			set("b", func(c *SnapClip) { c.Duration = 90 }),  // and 90, says the other
			"b", "give take.mp4 different durations"},
		{"both delete the rest",
			only("b"), only("a"), "", "would be empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := project(t)
			submit(t, s, "kim", tc.first)
			submit(t, s, "lee", tc.second)
			approve(t, s, "kim")
			main := s.mustCut(t, "main")
			a, err := s.Approve("lee")
			if err != nil {
				t.Fatal(err)
			}
			if len(a.Conflicts) != 1 || a.Conflicts[0].Kind != "invalid" || a.Conflicts[0].Clip != tc.clip ||
				!strings.Contains(a.Conflicts[0].Message, tc.want) {
				t.Fatalf("conflicts %+v, want one invalid conflict on %q saying %q", a.Conflicts, tc.clip, tc.want)
			}
			if s.mustCut(t, "main") != main {
				t.Error("an invalid merge moved main")
			}
			if u, err := s.Update("lee"); err != nil || len(u.Conflicts) != 1 {
				t.Errorf("update lee: %+v %v, want the same conflict", u, err)
			}
			if r := s.Check(); len(r.Problems) != 0 {
				t.Errorf("check after a refused merge: %+v", r.Problems)
			}
		})
	}
}

// TestCheckFindsInvalidVersion checks that check looks inside every stored
// version, not just at its hashes: a version with a clip whose in is after
// its out (made by an older takes, or written by hand) is reported.
func TestCheckFindsInvalidVersion(t *testing.T) {
	s := project(t)
	tl := s.Timeline(s.mustCut(t, "main"))
	a := tl["a"]
	a.In, a.Out = 8, 5
	tl["a"] = a
	bad := s.save(tl, []string{s.mustCut(t, "main")}, "old takes", "bad merge")
	s.setCut("main", bad)
	ok := s.save(s.Timeline(s.Version(bad).Parents[0]), []string{bad}, "owner", "fixed")
	s.setCut("main", ok)

	r := s.Check()
	if len(r.Problems) != 1 || !strings.Contains(r.Problems[0].Message, "clip a") || !strings.Contains(r.Problems[0].File, bad) {
		t.Fatalf("check = %+v, want one problem with clip a of %.8s", r.Problems, bad)
	}
}

// TestCheckUnverified: a video that is not a file here and has no media
// fingerprint is listed, once; a file and a fingerprinted ID are not.
func TestCheckUnverified(t *testing.T) {
	s := project(t)
	submit(t, s, "kim", func(clips []SnapClip) []SnapClip {
		return append(clips,
			SnapClip{ID: "u1", Src: "https://cdn/x.mp4", Kind: "video", In: 0, Out: 5},
			SnapClip{ID: "u2", Src: "https://cdn/x.mp4", Kind: "video", In: 5, Out: 9},
			SnapClip{ID: "f", Src: "asset:7", Kind: "video", Media: "sha1:ab", In: 0, Out: 5})
	})
	r := s.Check()
	if len(r.Problems) != 0 || len(r.Unverified) != 1 || r.Unverified[0] != "https://cdn/x.mp4" {
		t.Fatalf("check = %+v, want only the URL unverified", r)
	}
}
