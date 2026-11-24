package engine

import (
	"os"
	"testing"
)

// TestImportTimeline covers the agentic-import path: a timeline the editor
// already has becomes version 1, its rate the project's, tracks preserved.
func TestImportTimeline(t *testing.T) {
	s := testStore(t) // every video is 100 frames
	must(os.WriteFile(s.Root+"take.mp4", []byte("take-bytes"), 0o644))
	must(os.WriteFile(s.Root+"bells.mp3", []byte("audio-bytes"), 0o644))

	clips := []SnapClip{
		{ID: "a", Track: "main", Kind: "video", Src: "take.mp4", In: 0, Out: 8},
		{ID: "b", Track: "main", Kind: "video", Src: "take.mp4", In: 10, Out: 15},
		{ID: "m", Track: "music", Kind: "audio", Src: "bells.mp3", In: 0, Out: 13, Volume: Vol(0.4)},
	}
	v, err := s.ImportTimeline(Snapshot{Rate: Rate{1, 1}, Clips: clips}, "from the agent")
	if err != nil {
		t.Fatal(err)
	}
	if !s.IsProject() {
		t.Fatal("not a project after ImportTimeline")
	}
	if at, _ := s.Cut("main"); at != v {
		t.Fatalf("main = %.8s, want %.8s", at, v)
	}
	tl := s.Timeline(v)
	if len(tl) != 3 {
		t.Fatalf("got %d clips, want 3", len(tl))
	}
	if len(tl.Tracks()) != 2 {
		t.Fatalf("got %d tracks, want 2 (main, music)", len(tl.Tracks()))
	}
	// videos are referred to, not copied
	if _, err := os.Stat(s.Dir + "media"); err == nil {
		t.Fatal("init made a media folder; videos are the tool's")
	}
	if tl["a"].Src != "take.mp4" {
		t.Fatalf("src = %q, want the path as sent", tl["a"].Src)
	}
	if s.Rate() != (Rate{1, 1}) {
		t.Fatalf("rate = %v", s.Rate())
	}
	if s.Version(v).Message != "from the agent" {
		t.Fatalf("message = %q", s.Version(v).Message)
	}
	if len(s.Version(v).Parents) != 0 {
		t.Fatalf("v1 should have no parents, got %v", s.Version(v).Parents)
	}
	// importing again onto an existing project is refused
	if _, err := s.ImportTimeline(Snapshot{Rate: Rate{1, 1}, Clips: clips}, ""); err == nil {
		t.Fatal("re-import should fail on an existing project")
	}
}
