package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// project is a store with version 1 on main: clips a (0-10) and b (10-20)
// of take.mp4.
func project(t *testing.T) Store {
	t.Helper()
	s := testStore(t)
	must(os.WriteFile(s.Root+"take.mp4", []byte("take-bytes"), 0o644))
	if _, err := s.ImportTimeline(Snapshot{Rate: Rate{1, 1}, Clips: []SnapClip{
		{ID: "a", Src: "take.mp4", In: 0, Out: 10},
		{ID: "b", Src: "take.mp4", In: 10, Out: 20},
	}}, ""); err != nil {
		t.Fatal(err)
	}
	return s
}

// checkout is cut's snapshot with clip id given a new range, as an agent
// would send it back. It leaves out the start times, so the clips after it
// move up or back with the trim (a ripple edit).
func checkout(t *testing.T, s Store, cut, id string, in, out int64) Snapshot {
	t.Helper()
	snap := s.Checkout(s.mustCut(t, cut))
	for i, c := range snap.Clips {
		snap.Clips[i].Start = nil
		if c.ID == id {
			snap.Clips[i].In, snap.Clips[i].Out = in, out
		}
	}
	return snap
}

// files lists every file under dir, relative to it.
func files(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, path)
			out = append(out, rel)
		}
		return nil
	})
	return out
}

func TestRefusedSubmitKeepsNothing(t *testing.T) {
	s := project(t)
	must(os.WriteFile(s.Root+"new.mp4", []byte("new-bytes"), 0o644))
	before := strings.Join(files(t, s.Dir), " ")

	same := s.Checkout(s.mustCut(t, "main"))
	if _, err := s.Accept("kim", "nothing", same); CodeOf(err) != NoChange {
		t.Fatalf("unchanged timeline: %v, want no_change", err)
	}
	// A new video and a range outside it: the video must not stay behind.
	bad := checkout(t, s, "main", "a", 0, 10)
	bad.Clips = append(bad.Clips, SnapClip{ID: "c", Src: "new.mp4", In: 50, Out: 500})
	if _, err := s.Accept("kim", "too long", bad); CodeOf(err) != Invalid {
		t.Fatalf("range outside the video: %v, want invalid", err)
	}
	if after := strings.Join(files(t, s.Dir), " "); after != before {
		t.Errorf("a refused submit left files behind:\nbefore %s\nafter  %s", before, after)
	}
}

func TestFailedInitLeavesNothing(t *testing.T) {
	s := testStore(t)
	must(os.WriteFile(s.Root+"take.mp4", []byte("take-bytes"), 0o644))
	if _, err := s.ImportTimeline(Snapshot{Rate: Rate{1, 1}, Clips: []SnapClip{{ID: "a", Src: "take.mp4", In: 0, Out: 500}}}, ""); CodeOf(err) != Invalid {
		t.Fatalf("init with a bad range: %v, want invalid", err)
	}
	if got := files(t, s.Root); len(got) != 1 || got[0] != "take.mp4" {
		t.Errorf("a failed init left %v behind", got)
	}
	// It can then be run again.
	if _, err := s.ImportTimeline(Snapshot{Rate: Rate{1, 1}, Clips: []SnapClip{{ID: "a", Src: "take.mp4", In: 0, Out: 5}}}, ""); err != nil {
		t.Fatalf("init after a failed one: %v", err)
	}
}

func TestSweep(t *testing.T) {
	s := project(t)
	old := s.Dir + "tmp/main-123"
	must(os.WriteFile(old, []byte("half"), 0o644))
	long := time.Now().Add(-time.Hour)
	must(os.Chtimes(old, long, long))
	if _, err := s.Accept("kim", "trim a", checkout(t, s, "main", "a", 2, 10)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("a file a dead command left in tmp is still there")
	}
	if _, ok := s.Cuts()["main-123"]; ok {
		t.Error("a temp file shows up as a cut")
	}
}

func TestDeletedClipHistory(t *testing.T) {
	s := project(t)
	snap := s.Checkout(s.mustCut(t, "main"))
	snap.Clips = snap.Clips[1:] // delete a
	if _, err := s.Accept("kim", "drop a", snap); err != nil {
		t.Fatal(err)
	}
	h := s.ClipHistory(s.mustCut(t, "kim"), "a")
	if len(h) != 2 || h[0].Message != "drop a" || h[0].What[0] != "clip a removed" || h[1].What[0] != "clip a imported" {
		t.Fatalf("history of a deleted clip: %+v", h)
	}
	if h := s.ClipHistory(s.mustCut(t, "kim"), "zz"); len(h) != 0 {
		t.Fatalf("history of a clip that never was: %+v", h)
	}
}

func TestAudioKind(t *testing.T) {
	s := project(t)
	must(os.WriteFile(s.Root+"tone.m4a", []byte("tone-bytes"), 0o644))
	probe = func(file string) (facts, error) {
		return facts{seconds: 100, picture: !strings.HasSuffix(file, "tone.m4a"), rate: Rate{1, 1}}, nil
	}
	snap := checkout(t, s, "main", "a", 0, 10)
	snap.Clips = append(snap.Clips, SnapClip{ID: "m", Track: "music", Src: "tone.m4a", In: 0, Out: 4})
	v, err := s.Accept("kim", "add music", snap)
	if err != nil {
		t.Fatal(err)
	}
	tl := s.Timeline(v)
	if tl["m"].Kind != "audio" || tl["a"].Kind != "video" {
		t.Errorf("kinds: m %q, a %q; want audio, video", tl["m"].Kind, tl["a"].Kind)
	}
	snap.Clips[0].Kind = "picture"
	snap.Base = v
	if _, err := s.Accept("kim", "bad kind", snap); CodeOf(err) != Invalid {
		t.Errorf("kind picture: %v, want invalid", err)
	}
}

// TestMediaByReference checks clips whose video takes cannot open: a URL or
// the tool's media ID. Their kind must be said, and duration, if given, is
// what the range is checked against.
func TestMediaByReference(t *testing.T) {
	s := project(t)
	add := func(c SnapClip) error {
		snap := s.Checkout(s.mustCut(t, "main"))
		snap.Clips = append(snap.Clips, c)
		_, err := s.Accept("kim", "add "+c.ID, snap)
		return err
	}
	if err := add(SnapClip{ID: "u", Track: "b-roll", Src: "https://cdn.example/clip.mp4", In: 0, Out: 50}); CodeOf(err) != Invalid {
		t.Errorf("a URL without a kind: %v, want invalid", err)
	}
	if err := add(SnapClip{ID: "u", Track: "b-roll", Kind: "video", Src: "https://cdn.example/clip.mp4", Duration: 40, In: 0, Out: 50}); CodeOf(err) != Invalid {
		t.Errorf("out past the duration given: %v, want invalid", err)
	}
	if err := add(SnapClip{ID: "u", Track: "b-roll", Kind: "video", Src: "media:7f3a", Media: "sha1:abc", Duration: 40, In: 0, Out: 40}); err != nil {
		t.Fatalf("a media ID with its kind: %v", err)
	}
	c := s.Timeline(s.mustCut(t, "kim"))["u"]
	if c.Src != "media:7f3a" || c.Media != "sha1:abc" || c.Duration != 40 {
		t.Errorf("stored %+v, want src, media and duration as sent", c)
	}
}

func TestCaseClash(t *testing.T) {
	s := project(t)
	if _, err := s.Accept("kim", "trim a", checkout(t, s, "main", "a", 2, 10)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Accept("Kim", "trim b", checkout(t, s, "main", "b", 12, 20)); CodeOf(err) != Invalid {
		t.Errorf("cut Kim next to kim: %v, want invalid", err)
	}
}

// TestUpdate covers a request falling behind main: brought up to date when
// the two combine, and fixed by redoing it on main when they conflict.
func TestUpdate(t *testing.T) {
	s := project(t)
	for _, e := range []struct {
		cut, id string
		in, out int64
	}{{"kim", "a", 2, 10}, {"lee", "a", 4, 10}, {"sam", "b", 12, 20}} {
		if _, err := s.Accept(e.cut, "trim "+e.id, checkout(t, s, "main", e.id, e.in, e.out)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Update("kim"); CodeOf(err) != NoChange {
		t.Fatalf("update with main unchanged: %v, want no_change", err)
	}
	if a, err := s.Approve("kim"); err != nil || len(a.Conflicts) > 0 {
		t.Fatalf("approve kim: %v %v", err, a.Conflicts)
	}

	// sam changed only b: update combines kim's a into it.
	u, err := s.Update("sam")
	if err != nil || len(u.Conflicts) > 0 || !u.Merged {
		t.Fatalf("update sam: %+v %v", u, err)
	}
	if tl := s.Timeline(s.mustCut(t, "sam")); tl["a"].In != 2 || tl["b"].In != 12 {
		t.Errorf("sam after update: a %v, b %v; want 2, 12", tl["a"].In, tl["b"].In)
	}
	if lines, _, _ := s.Changes(s.mustCut(t, "main"), s.mustCut(t, "sam")); len(lines) != 1 {
		t.Errorf("sam against main after update: %v, want only b's trim", lines)
	}

	// lee also changed a: a conflict, and nothing changes.
	was := s.mustCut(t, "lee")
	if u, err := s.Update("lee"); err != nil || len(u.Conflicts) != 1 {
		t.Fatalf("update lee: %+v %v, want one conflict", u, err)
	}
	if s.mustCut(t, "lee") != was {
		t.Fatal("a conflicting update moved the cut")
	}
	// lee redoes the edit on main as it is now.
	v, err := s.Accept("lee", "trim a more", checkout(t, s, "main", "a", 4, 10))
	if err != nil {
		t.Fatalf("redo on main: %v", err)
	}
	if p := s.Version(v).Parents; len(p) != 2 || p[0] != was {
		t.Errorf("redo parents %v, want the old request then main", p)
	}
	// The redo's first parent is lee's old request, not main, so approving
	// it records an approval on main (first parent: main) instead of moving
	// main onto lee's line. Main then plays exactly the redo.
	before := s.mustCut(t, "main")
	a, err := s.Approve("lee")
	if err != nil || len(a.Conflicts) > 0 || !a.Merged {
		t.Fatalf("approve lee after the redo: %+v %v, want an approval version", a, err)
	}
	if p := s.Version(a.Version).Parents; len(p) != 2 || p[0] != before || p[1] != v {
		t.Errorf("approval parents %v, want [main, redo]", p)
	}
	if s.Version(a.Version).Tree != s.Version(v).Tree {
		t.Error("main after approving the redo does not play the redo")
	}
	// An old copy of main is still refused, now that the request holds it.
	if _, err := s.Accept("sam", "again", checkout(t, s, "kim", "b", 15, 20)); CodeOf(err) != StaleBase {
		t.Errorf("sam from an old main: %v, want stale_base", err)
	}
}

func TestClose(t *testing.T) {
	s := project(t)
	if _, err := s.Accept("kim", "trim a", checkout(t, s, "main", "a", 2, 10)); err != nil {
		t.Fatal(err)
	}
	if err := s.Close("kim"); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Request("kim"); r.Status != "closed" {
		t.Errorf("status %q, want closed", r.Status)
	}
	if _, err := s.Approve("kim"); CodeOf(err) != NotFound {
		t.Errorf("approve a closed request: %v, want not_found", err)
	}
	if err := s.Close("kim"); CodeOf(err) != NotFound {
		t.Errorf("close twice: %v, want not_found", err)
	}
}

func TestCheck(t *testing.T) {
	s := project(t)
	if r := s.Check(); len(r.Problems) != 0 || r.Objects == 0 {
		t.Fatalf("a sound project: %+v", r)
	}
	tree := s.Version(s.mustCut(t, "main")).Tree
	must(os.WriteFile(s.Dir+"objects/"+tree, []byte(`{"a":"0"}`), 0o644))
	r := s.Check()
	if len(r.Problems) != 2 { // the changed file, and the version whose clips it held
		t.Fatalf("an altered object: %+v", r.Problems)
	}
	defer func() {
		if err := Recover(recover()); CodeOf(err) != Damaged {
			t.Errorf("reading an altered object: %v, want damaged", err)
		}
	}()
	Open(strings.TrimSuffix(s.Root, "/")).Timeline(s.mustCut(t, "main"))
	t.Error("reading an altered object did not stop")
}

// TestKeepsEveryField checks that fields Takes has no use for, on a clip
// or on the timeline, are kept exactly as sent, shown when they change, and
// merged one field at a time.
func TestKeepsEveryField(t *testing.T) {
	s := project(t)
	var snap Snapshot
	sent := `{"base":"` + s.mustCut(t, "main") + `","fps":25,"size":{"w":1920,"h":1080},
		"clips":[{"id":"a","src":"take.mp4","in":0,"out":10,"color":"red","fx":{"z":1.50,"a":"<b>"}},
		         {"id":"b","src":"take.mp4","in":10,"out":20}]}`
	if err := json.Unmarshal([]byte(sent), &snap); err != nil {
		t.Fatal(err)
	}
	v, err := s.Accept("kim", "color a", snap)
	if err != nil {
		t.Fatalf("a change to unknown fields only: %v", err)
	}
	got, _ := plainJSON(s.Checkout(v))
	for _, want := range []string{`"fps":25`, `"size":{"w":1920,"h":1080}`, `"color":"red"`, `"fx":{"z":1.50,"a":"<b>"}`} {
		if !strings.Contains(string(got), want) {
			t.Errorf("checkout lost %s:\n%s", want, got)
		}
	}
	lines, _, _ := s.Changes(s.mustCut(t, "main"), v)
	if want := `project fps set to 25|project size set to {"w":1920,"h":1080}|clip a color set to "red"|clip a fx set to {"z":1.50,"a":"<b>"}`; strings.Join(lines, "|") != want {
		t.Errorf("changes:\n%s\nwant\n%s", strings.Join(lines, "|"), want)
	}
	again := s.Checkout(v)
	if _, err := s.Accept("kim", "same again", again); CodeOf(err) != NoChange {
		t.Errorf("sending it back unchanged: %v, want no_change", err)
	}
	if a, err := s.Approve("kim"); err != nil || len(a.Conflicts) > 0 {
		t.Fatal(err, a.Conflicts)
	}

	// Two agents change different fields of one clip: both are kept. The
	// same field differently: a conflict, on the clip or the project.
	set := func(cut, from, field, value string, project bool) {
		t.Helper()
		snap := s.Checkout(s.mustCut(t, from))
		if project {
			f := snap.Settings.Fields()
			f[field] = json.RawMessage(value)
			snap.Settings, _ = makeAttrs(f)
		} else {
			f := snap.Clips[0].Attrs.Fields()
			f[field] = json.RawMessage(value)
			snap.Clips[0].Attrs, _ = makeAttrs(f)
		}
		if _, err := s.Accept(cut, "set "+field, snap); err != nil {
			t.Fatal(err)
		}
	}
	set("lee", "main", "color", `"blue"`, false)
	set("sam", "main", "label", `"intro"`, false)
	if a, err := s.Approve("lee"); err != nil || len(a.Conflicts) > 0 {
		t.Fatal(err, a.Conflicts)
	}
	if a, err := s.Approve("sam"); err != nil || len(a.Conflicts) > 0 {
		t.Fatalf("different fields of one clip: %v %v", err, a.Conflicts)
	}
	if a := s.Timeline(s.mustCut(t, "main"))["a"].Attrs; a != `{"color":"blue","fx":{"z":1.50,"a":"<b>"},"label":"intro"}` {
		t.Errorf("after both: %s", a)
	}
	set("kim", "main", "color", `"green"`, false)
	set("lee", "main", "color", `"pink"`, false)
	set("kim", "kim", "fps", `30`, true)
	set("lee", "lee", "fps", `24`, true)
	if a, err := s.Approve("kim"); err != nil || len(a.Conflicts) > 0 {
		t.Fatal(err, a.Conflicts)
	}
	_, conflicts := s.TryMerge(s.mustCut(t, "main"), s.mustCut(t, "lee"))
	var kinds []string
	for _, c := range conflicts {
		kinds = append(kinds, c.Kind+" "+c.Property)
	}
	if strings.Join(kinds, ", ") != "attribute color, setting fps" {
		t.Errorf("conflicts %v, want attribute color and setting fps", kinds)
	}
}

func TestImportAudio(t *testing.T) {
	s := testStore(t)
	probe = func(string) (facts, error) { return facts{seconds: 100}, nil }
	must(os.WriteFile(s.Root+"tone.m4a", []byte("tone-bytes"), 0o644))
	if _, err := s.Import("tone.m4a", "", Rate{}); CodeOf(err) != Invalid {
		t.Fatalf("sound only and no rate: %v, want invalid", err)
	}
	v, err := s.Import("tone.m4a", "", Rate{1, 1})
	if err != nil {
		t.Fatal(err)
	}
	if tl := s.Timeline(v); len(tl) != 1 || tl["clip1"].Kind != "audio" || tl["clip1"].Out != 100 {
		t.Errorf("a sound file imported as %+v, want one audio clip of the whole file", tl)
	}
}

// TestImportVideo checks that a video becomes one clip of the whole file:
// the engine does not look for shots.
func TestImportVideo(t *testing.T) {
	s := testStore(t)
	probe = func(string) (facts, error) { return facts{seconds: 10, picture: true, rate: Rate{25, 1}}, nil }
	must(os.WriteFile(s.Root+"a.mp4", []byte("video-bytes"), 0o644))
	if _, err := s.Import("a.mp4", "bad name", Rate{}); CodeOf(err) != Invalid {
		t.Fatalf("a name with a space: %v, want invalid", err)
	}
	v, err := s.Import("a.mp4", "intro", Rate{})
	if err != nil {
		t.Fatal(err)
	}
	if tl := s.Timeline(v); len(tl) != 1 || tl["intro"].Kind != "video" || tl["intro"].In != 0 || tl["intro"].Out != 250 {
		t.Errorf("a video imported as %+v, want one video clip intro of frames 0-250", tl)
	}
}

// TestStartTimes checks that start times are kept as sent, and stored as
// the space before each clip, so that a ripple edit is one change.
func TestStartTimes(t *testing.T) {
	s := project(t)
	at := func(n int64) *int64 { return &n }
	snap := s.Checkout(s.mustCut(t, "main"))
	// Trim a's head and keep b where it was: a gap opens before b.
	snap.Clips[0].In = 2
	v, err := s.Accept("kim", "trim a, leave b", snap)
	if err != nil {
		t.Fatal(err)
	}
	if lines, _, _ := s.Changes(s.mustCut(t, "main"), v); strings.Join(lines, "|") != "clip a in point 0 -> 2|clip b space before it 0 -> 2 frames" {
		t.Errorf("changes %q", lines)
	}
	if got := s.Checkout(v).Clips[1].Start; *got != 10 {
		t.Errorf("b starts at %d, want 10 as sent", *got)
	}
	// Ripple: trim a and move b up to follow it. Only a changed.
	snap = s.Checkout(s.mustCut(t, "main"))
	snap.Clips[0].In, snap.Clips[1].Start = 2, at(8)
	v, err = s.Accept("lee", "trim a, ripple", snap)
	if err != nil {
		t.Fatal(err)
	}
	if lines, _, _ := s.Changes(s.mustCut(t, "main"), v); strings.Join(lines, "|") != "clip a in point 0 -> 2" {
		t.Errorf("a ripple trim: changes %q, want only a's", lines)
	}
	// Starts put clips in order, whatever order they are listed in.
	snap = s.Checkout(s.mustCut(t, "main"))
	snap.Clips[0].Start, snap.Clips[1].Start = at(10), at(0)
	v, err = s.Accept("sam", "swap", snap)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Checkout(v).Clips; got[0].ID != "b" {
		t.Errorf("after the swap the first clip is %s, want b", got[0].ID)
	}
	// Overlaps and half-given starts are refused.
	snap = s.Checkout(s.mustCut(t, "main"))
	snap.Clips[1].Start = at(5)
	if _, err := s.Accept("ann", "overlap", snap); CodeOf(err) != Invalid {
		t.Errorf("overlapping clips: %v, want invalid", err)
	}
	snap.Clips[1].Start = nil
	if _, err := s.Accept("ann", "half", snap); CodeOf(err) != Invalid {
		t.Errorf("some starts left out: %v, want invalid", err)
	}
}

// TestNestedFields checks that fields inside an object are merged one by
// one: two agents changing fx.a and fx.b are both kept.
func TestNestedFields(t *testing.T) {
	mine, _ := makeAttrs(map[string]json.RawMessage{"fx": json.RawMessage(`{"a":2,"b":1,"c":{"x":1}}`)})
	base, _ := makeAttrs(map[string]json.RawMessage{"fx": json.RawMessage(`{"a":1,"b":1,"c":{"x":1}}`)})
	theirs, _ := makeAttrs(map[string]json.RawMessage{"fx": json.RawMessage(`{"a":1,"b":3,"c":{"x":1,"y":2}}`)})
	var clashes []string
	clash := func(path string, b, o, th any) { clashes = append(clashes, path) }
	if got := mergeAttrs(base, mine, theirs, nil, clash); got != `{"fx":{"a":2,"b":3,"c":{"x":1,"y":2}}}` || len(clashes) > 0 {
		t.Errorf("fx.a and fx.b and fx.c.y: %s, clashes %v", got, clashes)
	}
	other, _ := makeAttrs(map[string]json.RawMessage{"fx": json.RawMessage(`{"a":5,"b":1,"c":{"x":1}}`)})
	mergeAttrs(base, mine, other, nil, clash)
	if strings.Join(clashes, ",") != "fx.a" {
		t.Errorf("both set fx.a: clashes %v, want fx.a", clashes)
	}
	if lines := attrChanges("clip a", base, theirs); strings.Join(lines, "|") != "clip a fx.b 1 -> 3|clip a fx.c.y set to 2" {
		t.Errorf("described as %q", lines)
	}
	long, _ := makeAttrs(map[string]json.RawMessage{"lut": json.RawMessage(`"` + strings.Repeat("é", 200) + `"`)})
	if lines := attrChanges("clip a", "", long); len(lines) != 1 || len(lines[0]) > 100 || !strings.Contains(lines[0], "(402 bytes)") {
		t.Errorf("a long value in a sentence: %q", lines)
	}
}

func TestOwnFieldsAreLowercase(t *testing.T) {
	var snap Snapshot
	err := json.Unmarshal([]byte(`{"clips":[{"ID":"a","src":"x","in":0,"out":1}]}`), &snap)
	if err == nil || !strings.Contains(err.Error(), `"ID" should be "id"`) {
		t.Errorf("a clip with ID: %v", err)
	}
	if err := json.Unmarshal([]byte(`{"Clips":[]}`), &snap); err == nil {
		t.Error("a timeline with Clips was taken")
	}
}

// TestSrcStaysInside checks that a timeline cannot name a file outside the
// project folder: takes would read it, and the review server would send it.
func TestSrcStaysInside(t *testing.T) {
	s := project(t)
	outside := t.TempDir() + "/secret.txt"
	must(os.WriteFile(outside, []byte("secret"), 0o644))
	must(os.Symlink(outside, s.Root+"link.mp4"))
	for _, src := range []string{outside, "/etc/passwd", "../secret.txt", "media/../../secret.txt", "link.mp4", ".takes/project.json"} {
		snap := s.Checkout(s.mustCut(t, "main"))
		snap.Clips = append(snap.Clips, SnapClip{ID: "x", Track: "b", Kind: "video", Src: src, In: 0, Out: 5})
		if _, err := s.Accept("kim", "read "+src, snap); CodeOf(err) != Invalid {
			t.Errorf("src %q: %v, want invalid", src, err)
		}
		if _, ok := s.File(src); ok {
			t.Errorf("File(%q) would open it", src)
		}
	}
	for _, src := range []string{"take.mp4", "./take.mp4", "media:7f3a", "https://cdn.example/a.mp4"} {
		if err := s.CheckSrc(src); err != nil {
			t.Errorf("src %q: %v, want it allowed", src, err)
		}
	}
}

// TestSwappedFile checks that a file replaced by another under the same
// name is noticed: by the next submit, and by Check.
func TestSwappedFile(t *testing.T) {
	s := project(t)
	must(os.WriteFile(s.Root+"take.mp4", []byte("other-bytes, a different video"), 0o644))
	if r := s.Check(); len(r.Problems) != 1 || !strings.Contains(r.Problems[0].Message, "replaced by a different file") {
		t.Errorf("check after a swap: %+v", r.Problems)
	}
	v, err := s.Accept("kim", "same timeline, new file", s.Checkout(s.mustCut(t, "main")))
	if err != nil {
		t.Fatalf("resubmitting after a swap: %v, want it to be a change", err)
	}
	lines, _, _ := s.Changes(s.mustCut(t, "main"), v)
	if len(lines) != 2 || !strings.Contains(lines[0], "take.mp4 was replaced on disk") {
		t.Errorf("changes %q", lines)
	}
}

func TestOneDurationPerVideo(t *testing.T) {
	s := project(t)
	snap := s.Checkout(s.mustCut(t, "main"))
	snap.Clips = append(snap.Clips,
		SnapClip{ID: "x", Track: "b", Kind: "video", Src: "asset:1", Duration: 100, In: 0, Out: 5},
		SnapClip{ID: "y", Track: "b", Kind: "video", Src: "asset:1", Duration: 120, In: 5, Out: 10})
	if _, err := s.Accept("kim", "two lengths", snap); CodeOf(err) != Invalid {
		t.Errorf("one video, two durations: %v, want invalid", err)
	}
}

func TestRates(t *testing.T) {
	for in, want := range map[string]string{"25": "25", "30000/1001": "30000/1001", "50/2": "25", "1": "1", "1000": "1000"} {
		if r, err := ParseRate(in); err != nil || r.String() != want {
			t.Errorf("ParseRate(%q) = %v, %v; want %s", in, r, err, want)
		}
	}
	for _, in := range []string{"1/1000000", "1/2", "1001", "0", "-25", "25/0", "29.97", "1/9999999", ""} {
		if r, err := ParseRate(in); err == nil {
			t.Errorf("ParseRate(%q) = %v, want refused", in, r)
		}
	}
}

// TestFieldNameCase checks the rule for case: Takes' own fields are
// lowercase and a variant is refused; any other field is kept exactly as
// named, so color and Color are two fields, as they are in JSON.
func TestFieldNameCase(t *testing.T) {
	var snap Snapshot
	if err := json.Unmarshal([]byte(`{"rate":25,"Title":"a","title":"b","clips":[{"id":"a","src":"x","in":0,"out":1,"color":"red","Color":"blue"}]}`), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Clips[0].Attrs != `{"Color":"blue","color":"red"}` || snap.Settings != `{"Title":"a","title":"b"}` {
		t.Errorf("kept %s and %s", snap.Clips[0].Attrs, snap.Settings)
	}
}
