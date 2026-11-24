package engine

import (
	"strings"
	"testing"
)

// A small two-track reel: a video track (main) and a music track (audio).
func twoTracks() Timeline {
	return Timeline{
		"intro": {ID: "intro", Track: "main", Kind: "video", Src: "v.mp4", In: 0, Out: 5, Pos: pk(1)},
		"body":  {ID: "body", Track: "main", Kind: "video", Src: "v.mp4", In: 5, Out: 20, Pos: pk(2)},
		"song":  {ID: "song", Track: "audio", Kind: "audio", Layer: 1, Src: "m.mp3", In: 0, Out: 20, Pos: pk(1)},
	}
}

// editClip returns a snapshot of tl with one clip's range replaced, as an
// editor would submit it. Every other clip is passed back unchanged.
func editClip(tl Timeline, id string, in, out int64) []SnapClip {
	var clips []SnapClip
	for _, c := range tl.Ordered() {
		s := SnapClip{ID: c.ID, Track: c.Track, Kind: c.Kind, Layer: c.Layer, Src: c.Src, In: c.In, Out: c.Out, Volume: c.Volume, Muted: c.Muted, Attrs: c.Attrs}
		if c.ID == id {
			s.In, s.Out = in, out
		}
		clips = append(clips, s)
	}
	return clips
}

func TestTracksAreIndependent(t *testing.T) {
	s := testStore(t)
	base := twoTracks()

	// One side trims the video, the other trims the music. Different tracks,
	// so this must merge cleanly.
	mine := recv(t, s, base, editClip(base, "body", 5, 15))
	theirs := recv(t, s, base, editClip(base, "song", 0, 15))

	merged, conflicts := s.merge(base, mine, theirs)
	if len(conflicts) > 0 {
		t.Fatalf("edits on different tracks conflicted: %v", conflicts)
	}
	if c := merged["body"]; c.Out != 15 {
		t.Errorf("video edit lost: body is %v-%v, want 5-15", c.In, c.Out)
	}
	if c := merged["song"]; c.Out != 15 {
		t.Errorf("music edit lost: song is %v-%v, want 0-15", c.In, c.Out)
	}
	// The music clip must still be on its own track, under the video.
	if c := merged["song"]; c.Track != "audio" || c.Kind != "audio" || c.Layer != 1 {
		t.Errorf("music clip lost its track: %+v", c)
	}
	// Length is the longest track, not the sum of both. After the trims the
	// video track is 5+10=15s and the music is 15s, so the video is 15s long.
	if l := merged.Length(); l != 15 {
		t.Errorf("length is %v, want 15 (the longest track)", l)
	}
}

func TestSameIDOnTwoTracksDoesNotCross(t *testing.T) {
	s := testStore(t)
	// The same stretch of the same source is used on two tracks. A split on
	// the video track must not drag the audio clip into its parts.
	base := Timeline{
		"pic": {ID: "pic", Track: "main", Kind: "video", Src: "s.mp4", In: 0, Out: 20, Pos: pk(1)},
		"snd": {ID: "snd", Track: "audio", Kind: "audio", Src: "s.mp4", In: 0, Out: 20, Pos: pk(1)},
	}
	// Mine cuts the middle out of the video clip (keeps 0-8 and 12-20).
	mine := recv(t, s, base, []SnapClip{
		{ID: "pic", Track: "main", Kind: "video", Src: "s.mp4", In: 0, Out: 8},
		{ID: "picB", Track: "main", Kind: "video", Src: "s.mp4", In: 12, Out: 20},
		{ID: "snd", Track: "audio", Kind: "audio", Src: "s.mp4", In: 0, Out: 20},
	})
	// Theirs only trims the audio.
	theirs := recv(t, s, base, editClip(base, "snd", 0, 15))

	merged, conflicts := s.merge(base, mine, theirs)
	if len(conflicts) > 0 {
		t.Fatalf("unexpected conflicts: %v", conflicts)
	}
	// The audio clip stays whole on the audio track.
	if c, ok := merged["snd"]; !ok || c.Track != "audio" || c.In != 0 || c.Out != 15 {
		t.Errorf("audio clip was disturbed by the video split: %+v (ok=%v)", c, ok)
	}
	// The video track has the two parts.
	if _, ok := merged["pic"]; !ok {
		t.Error("video part pic went missing")
	}
	if _, ok := merged["picB"]; !ok {
		t.Error("video part picB went missing")
	}
	// What plays video at t=5 is the video track, not the audio clip.
	if c, _, ok := merged.At(5); !ok || c.Kind != "video" {
		t.Errorf("At(5) found %+v, want a video clip", c)
	}
}

// recv runs receive and fails the test if it errors.
func recv(t *testing.T, s Store, parent Timeline, clips []SnapClip) Timeline {
	t.Helper()
	tl, err := s.receive(parent, clips)
	if err != nil {
		t.Fatal(err)
	}
	return tl
}

func TestGapPositionsTracks(t *testing.T) {
	s := testStore(t)
	// Music starts 10 frames in (a lead gap) and plays under the video.
	tl := Timeline{
		"intro": {ID: "intro", Track: "main", Kind: "video", Src: "v.mp4", In: 0, Out: 5, Pos: pk(1)},
		"body":  {ID: "body", Track: "main", Kind: "video", Src: "v.mp4", In: 5, Out: 20, Pos: pk(2)},
		"song":  {ID: "song", Track: "audio", Kind: "audio", Src: "m.mp3", In: 0, Out: 8, Pos: pk(1), Gap: 10},
	}
	starts := tl.Starts()
	if starts["intro"] != 0 || starts["body"] != 5 {
		t.Errorf("video starts are wrong: %v", starts)
	}
	if starts["song"] != 10 {
		t.Errorf("music starts at %v on the master clock, want 10 (its lead gap)", starts["song"])
	}
	// Video track is 20s, music ends at 18s, so the whole thing is 20s.
	if l := tl.Length(); l != 20 {
		t.Errorf("length %v, want 20", l)
	}

	// Two sides nudge the music to different start gaps: a conflict.
	base := twoTracks()
	later := func(g int64) Timeline {
		var clips []SnapClip
		for _, c := range base.Ordered() {
			sc := SnapClip{ID: c.ID, Track: c.Track, Kind: c.Kind, Layer: c.Layer, Src: c.Src, In: c.In, Out: c.Out}
			if c.ID == "song" {
				sc.Start = &g // the only clip on its track: its start is its gap
			}
			clips = append(clips, sc)
		}
		return recv(t, s, base, clips)
	}
	_, conflicts := s.merge(base, later(3), later(6))
	if !strings.Contains(strings.Join(Messages(conflicts), "\n"), "space before it changed to 3 and 6 frames") {
		t.Errorf("want a gap conflict, got %v", conflicts)
	}
}

func TestVolumeAndMute(t *testing.T) {
	s := testStore(t)
	base := twoTracks()

	// tweak returns base as a submittable snapshot with one clip changed.
	tweak := func(id string, f func(*SnapClip)) []SnapClip {
		var clips []SnapClip
		for _, c := range base.Ordered() {
			sc := SnapClip{ID: c.ID, Track: c.Track, Kind: c.Kind, Layer: c.Layer, Src: c.Src, In: c.In, Out: c.Out, Volume: c.Volume, Muted: c.Muted}
			if c.ID == id {
				f(&sc)
			}
			clips = append(clips, sc)
		}
		return clips
	}

	// Ducking the music is a visible, mergeable change.
	ducked := recv(t, s, base, tweak("song", func(sc *SnapClip) { sc.Volume = Vol(0.3) }))
	lines := s.diff(base, ducked, []string{"song"}, func(string) bool { return true })
	if !strings.Contains(strings.Join(lines, "\n"), "volume full -> 30%") {
		t.Errorf("volume change not described: %v", lines)
	}

	// One ducks, the other trims: different properties, so a clean merge.
	trimmed := recv(t, s, base, tweak("song", func(sc *SnapClip) { sc.Out = 15 }))
	merged, conflicts := s.merge(base, ducked, trimmed)
	if len(conflicts) > 0 {
		t.Fatalf("duck + trim conflicted: %v", conflicts)
	}
	if c := merged["song"]; c.Volume != Vol(0.3) || c.Out != 15 {
		t.Errorf("merged song is volume %v out %v, want 0.3 and 15", c.Volume, c.Out)
	}

	// Muting is kept apart from the volume, which stays at full.
	muted := recv(t, s, base, tweak("song", func(sc *SnapClip) { sc.Muted = true }))
	if c := muted["song"]; !c.Muted || c.Volume.IsSet() {
		t.Errorf("muted clip: muted %v volume %v, want true and full", c.Muted, c.Volume)
	}

	// Both set different volumes on the same clip: that is a conflict.
	louder := recv(t, s, base, tweak("song", func(sc *SnapClip) { sc.Volume = Vol(0.8) }))
	_, conflicts = s.merge(base, ducked, louder)
	if !strings.Contains(strings.Join(Messages(conflicts), "\n"), "volume changed to 30% and 80%") {
		t.Errorf("want a volume conflict, got %v", conflicts)
	}

	// 0 is silent, not full; none is full. They differ, and say so.
	silent := recv(t, s, base, tweak("song", func(sc *SnapClip) { sc.Volume = Vol(0) }))
	if c := silent["song"]; c.Volume.Value() != 0 || !c.Volume.IsSet() {
		t.Errorf("volume 0 reads as %v, want silent", c.Volume)
	}
	lines = s.diff(base, silent, []string{"song"}, func(string) bool { return true })
	if !strings.Contains(strings.Join(lines, "\n"), "volume full -> silent") {
		t.Errorf("silencing not described: %v", lines)
	}
	if _, err := s.receive(base, tweak("song", func(sc *SnapClip) { sc.Volume = Vol(-1) })); CodeOf(err) != Invalid {
		t.Errorf("volume -1: %v, want invalid", err)
	}
}

func TestTrackMoveIsReported(t *testing.T) {
	s := testStore(t)
	base := twoTracks()
	// Move the song onto the main track (silly, but it must be described).
	moved := recv(t, s, base, []SnapClip{
		{ID: "intro", Track: "main", Kind: "video", Src: "v.mp4", In: 0, Out: 5},
		{ID: "body", Track: "main", Kind: "video", Src: "v.mp4", In: 5, Out: 20},
		{ID: "song", Track: "main", Kind: "video", Src: "m.mp3", In: 0, Out: 20},
	})
	ids := []string{"song"}
	lines := s.diff(base, moved, ids, func(string) bool { return true })
	if !strings.Contains(strings.Join(lines, "\n"), "moved to the main track") {
		t.Errorf("a track move was not described: %v", lines)
	}
}
