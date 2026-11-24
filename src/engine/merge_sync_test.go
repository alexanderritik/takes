package engine

import "testing"

// TestSync: shot v on main and music m on its own track are kept in sync.
// Mine trims a, the clip before v, so v starts 5 frames earlier; theirs
// moves the music 3 frames later, to line it up with v where it was. Each
// edit is fine alone, no property clashes, and the music would drift 8
// frames off the picture: a sync conflict. Without sync, the merge is clean.
func TestSync(t *testing.T) {
	s := testStore(t)
	must(writeProject(s))
	clip := func(id, track string, in, out, start int64, sync string) SnapClip {
		return SnapClip{ID: id, Track: track, Src: "take.mp4", Kind: "video", In: in, Out: out, Start: &start, Sync: sync}
	}
	build := func(sync string, aOut, mStart int64) []SnapClip {
		return []SnapClip{
			clip("a", "main", 0, aOut, 0, ""),
			clip("v", "main", 20, 30, aOut, sync),
			clip("m", "music", 50, 60, mStart, sync),
		}
	}
	for _, tc := range []struct {
		sync string
		want int
	}{{"", 0}, {"beat", 1}} {
		base, err := s.receive(Timeline{}, build(tc.sync, 10, 10))
		if err != nil {
			t.Fatal(err)
		}
		mine, _ := s.receive(base, build(tc.sync, 5, 10))    // trim a; the music stays
		theirs, _ := s.receive(base, build(tc.sync, 10, 13)) // the music moves 3 later
		_, conflicts := s.merge(base, mine, theirs)
		if len(conflicts) != tc.want || tc.want > 0 && conflicts[0].Kind != "sync" {
			t.Errorf("sync %q: conflicts %v, want %d sync conflict", tc.sync, Messages(conflicts), tc.want)
		}
		if tc.want > 0 {
			t.Log(conflicts[0].Message)
		}
	}

	// Moving the whole group together on one side is fine.
	base, _ := s.receive(Timeline{}, build("beat", 10, 10))
	mine, _ := s.receive(base, build("beat", 5, 5)) // trim a, and the music follows
	theirs, _ := s.receive(base, []SnapClip{
		clip("a", "main", 0, 10, 0, ""), clip("v", "main", 20, 30, 10, "beat"),
		clip("m", "music", 50, 60, 10, "beat"), clip("x", "music", 70, 75, 40, ""),
	}) // theirs adds a clip after the music
	if _, conflicts := s.merge(base, mine, theirs); len(conflicts) != 0 {
		t.Errorf("group moved together: %v", Messages(conflicts))
	}
}
