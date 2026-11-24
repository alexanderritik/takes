package engine

import (
	"encoding/json"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
)

// Property tests: random timelines and random pairs of edits, merged both
// ways round. Whatever the edits, a merge that reports no conflict must
//
//  1. be a timeline submit would accept (validate finds nothing),
//  2. not depend on which side is mine and which is theirs, and
//  3. keep every change each side made: its deletions, its new clips, the
//     properties it changed, and the order it gave its clips.
//
// A failure prints the seed; rerun one case with -seed.

var (
	propRuns = flag.Int("runs", 3000, "property test: random cases to try")
	propSeed = flag.Uint64("seed", 0, "property test: run only this seed")
)

// world is one random case: a base timeline and an edit on each side.
type world struct {
	seed               uint64
	base, mine, theirs Timeline
	log                []string // the edits, for the failure message
}

func TestMergeProperties(t *testing.T) {
	s := testStore(t)
	must(writeProject(s))
	seeds := []uint64{*propSeed}
	if *propSeed == 0 {
		seeds = nil
		for i := range *propRuns {
			seeds = append(seeds, uint64(i)+1)
		}
	}
	failures := 0
	for _, seed := range seeds {
		w, ok := randomWorld(s, seed)
		if !ok {
			continue
		}
		if problems := w.check(s); len(problems) > 0 {
			failures++
			if failures <= 5 {
				t.Errorf("seed %d:\n  %s\n  edits:\n    %s\n  base:   %s\n  mine:   %s\n  theirs: %s",
					seed, strings.Join(problems, "\n  "), strings.Join(w.log, "\n    "), show(w.base), show(w.mine), show(w.theirs))
			}
		}
	}
	if failures > 5 {
		t.Errorf("... and %d more failing seeds", failures-5)
	}
}

// writeProject makes the folders and project file a store needs to receive.
func writeProject(s Store) error {
	for _, sub := range []string{"objects", "cuts", "requests", "tmp"} {
		must(mkdir(s.Dir + sub))
	}
	s.setProject(Rate{1, 1})
	return nil
}

// show lists a timeline track by track: id in-out, in playing order.
func show(tl Timeline) string {
	var out []string
	for _, c := range tl.Ordered() {
		extra := ""
		if c.Volume.IsSet() {
			extra += " vol=" + c.Volume.String()
		}
		if c.Attrs != "" {
			extra += " " + string(c.Attrs)
		}
		out = append(out, fmt.Sprintf("%s:%s[%d-%d%s]", c.Track, c.ID, c.In, c.Out, extra))
	}
	return strings.Join(out, " ")
}

func randomWorld(s Store, seed uint64) (world, bool) {
	r := rand.New(rand.NewPCG(seed, seed*7919))
	w := world{seed: seed}
	// The base: 2 to 6 clips of take.mp4, in separate stretches, on one or
	// two tracks.
	var clips []SnapClip
	n := 2 + r.IntN(5)
	for i := range n {
		track := "main"
		if r.IntN(4) == 0 {
			track = "music"
		}
		clips = append(clips, SnapClip{ID: fmt.Sprintf("c%d", i), Track: track, Src: "take.mp4", Kind: "video",
			In: int64(i * 15), Out: int64(i*15 + 10)})
	}
	base, err := s.receive(Timeline{}, clips)
	if err != nil {
		panic(err)
	}
	w.base = base
	var ok1, ok2 bool
	w.mine, ok1 = w.randomEdit(s, r, "m")
	w.theirs, ok2 = w.randomEdit(s, r, "t")
	return w, ok1 && ok2
}

// randomEdit makes one to three random changes to the base, as an editor
// would send them, and receives them. who names the clips it adds.
func (w *world) randomEdit(s Store, r *rand.Rand, who string) (Timeline, bool) {
	snap := w.base.Snapshot("", Rate{1, 1})
	clips := snap.Clips
	for i := range clips {
		clips[i].Start = nil
	}
	pick := func() int { return r.IntN(len(clips)) }
	added := 0
	for range 1 + r.IntN(3) {
		switch op := r.IntN(9); {
		case op == 8: // split a clip in two, dropping a frame between the parts
			i := pick()
			c := clips[i]
			if c.Src != "take.mp4" || c.Out-c.In < 5 {
				continue
			}
			added++
			mid := c.In + 2 + r.Int64N(c.Out-c.In-4)
			second := c
			second.ID, second.In = fmt.Sprintf("%s%d", who, added), mid+1
			clips[i].Out = mid
			clips = slices.Insert(clips, i+1, second)
			w.log = append(w.log, fmt.Sprintf("%s: split %s at %d into %s", who, c.ID, mid, second.ID))
		case op == 0 && clips[0].Out-clips[0].In > 2: // trim the start of a clip
			i := pick()
			if clips[i].Out-clips[i].In > 2 {
				clips[i].In += 1 + r.Int64N(2)
				w.log = append(w.log, fmt.Sprintf("%s: %s in -> %d", who, clips[i].ID, clips[i].In))
			}
		case op == 1: // trim the end of a clip
			i := pick()
			if clips[i].Out-clips[i].In > 2 {
				clips[i].Out -= 1 + r.Int64N(2)
				w.log = append(w.log, fmt.Sprintf("%s: %s out -> %d", who, clips[i].ID, clips[i].Out))
			}
		case op == 2 && len(clips) > 1: // delete a clip
			i := pick()
			w.log = append(w.log, fmt.Sprintf("%s: delete %s", who, clips[i].ID))
			clips = slices.Delete(clips, i, i+1)
		case op == 3: // add a clip of another video
			added++
			c := SnapClip{ID: fmt.Sprintf("%s%d", who, added), Track: clips[pick()].Track, Src: "other.mp4", Kind: "video"}
			c.In = r.Int64N(50)
			c.Out = c.In + 1 + r.Int64N(10)
			at := r.IntN(len(clips) + 1)
			w.log = append(w.log, fmt.Sprintf("%s: add %s on %s at %d", who, c.ID, c.Track, at))
			clips = slices.Insert(clips, at, c)
		case op == 4 || op == 5: // move a clip within its track
			i, j := pick(), pick()
			if i == j {
				continue
			}
			c := clips[i]
			clips = slices.Delete(clips, i, i+1)
			if j > len(clips) {
				j = len(clips)
			}
			clips = slices.Insert(clips, j, c)
			w.log = append(w.log, fmt.Sprintf("%s: move %s to %d", who, c.ID, j))
		case op == 6: // change its volume
			i := pick()
			clips[i].Volume = Vol([]float64{0, 0.5, 2}[r.IntN(3)])
			w.log = append(w.log, fmt.Sprintf("%s: %s volume %s", who, clips[i].ID, clips[i].Volume))
		case op == 7: // change one of its own fields
			i := pick()
			color, _ := json.Marshal(who + fmt.Sprint(r.IntN(3)))
			clips[i].Attrs, _ = makeAttrs(map[string]json.RawMessage{"color": color})
			w.log = append(w.log, fmt.Sprintf("%s: %s color %s", who, clips[i].ID, color))
		}
	}
	tl, err := s.receive(w.base, clips)
	if err != nil {
		return nil, false
	}
	return tl, true
}

// check merges both ways round and lists every property that fails.
func (w world) check(s Store) []string {
	var problems []string
	ab, abc := s.merge(w.base, w.mine, w.theirs)
	ba, bac := s.merge(w.base, w.theirs, w.mine)
	if len(abc) == 0 {
		abc = s.mergeValid(ab, w.mine, w.theirs)
	}
	if len(bac) == 0 {
		bac = s.mergeValid(ba, w.theirs, w.mine)
	}
	if (len(abc) == 0) != (len(bac) == 0) {
		return []string{fmt.Sprintf("conflict depends on the order: %v / %v", Messages(abc), Messages(bac))}
	}
	if len(abc) > 0 {
		return nil // a conflict is an honest answer
	}
	if a, b := content(ab, w.base), content(ba, w.base); a != b {
		problems = append(problems, "the result depends on the order:\n    mine+theirs "+a+"\n    theirs+mine "+b)
	}
	if v := s.validate(ab, nil); len(v) > 0 {
		problems = append(problems, fmt.Sprintf("a clean merge is invalid: %v", v))
	}
	cut := cutUp(w.base, w.mine, w.theirs)
	problems = append(problems, landed(w.base, w.mine, w.theirs, ab, cut, "mine")...)
	problems = append(problems, landed(w.base, w.theirs, w.mine, ab, cut, "theirs")...)
	problems = append(problems, coverage(w.base, w.mine, w.theirs, ab, cut)...)
	if len(problems) > 0 {
		problems = append(problems, "merged: "+show(ab))
	}
	return problems
}

// landed lists the changes side made to base that merged lost. other is
// the other side, which may have moved the clips a new clip was put beside.
// cut is the base clips some side cut into parts.
func landed(base, side, other, merged Timeline, cut map[string]bool, name string) []string {
	var lost []string
	for id, b := range base {
		c, kept := side[id]
		m, inMerged := merged[id]
		switch {
		case !kept && inMerged:
			lost = append(lost, fmt.Sprintf("%s deleted %s, but it is back", name, id))
		case kept && !inMerged:
			if c != b {
				lost = append(lost, fmt.Sprintf("%s edited %s, but it is gone", name, id))
			}
		case kept:
			if cut[id] {
				continue // checked frame by frame by coverage
			}
			if c.In != b.In && m.In != c.In || c.Out != b.Out && m.Out != c.Out ||
				c.Volume != b.Volume && m.Volume != c.Volume || c.Attrs != b.Attrs && m.Attrs != c.Attrs {
				lost = append(lost, fmt.Sprintf("%s's change to %s was lost", name, id))
			}
		}
	}
	for id, c := range side {
		if _, old := base[id]; old || isPart(base, c) {
			continue
		}
		if m, ok := merged[id]; !ok || m.In != c.In || m.Out != c.Out {
			lost = append(lost, fmt.Sprintf("%s added %s, but it is missing or changed", name, id))
		}
	}
	// Order: every pair of base clips on one track whose order the side
	// turned round plays in the side's order.
	before := func(tl Timeline) map[[2]string]bool {
		out := map[[2]string]bool{}
		for _, track := range tl.Tracks() {
			list := tl.trackOf(track)
			for i := range list {
				for j := i + 1; j < len(list); j++ {
					out[[2]string{list[i].ID, list[j].ID}] = true
				}
			}
		}
		return out
	}
	inBase, inSide, inMerged := before(base), before(side), before(merged)
	sameTrack := func(x, y string) bool {
		_, mx := merged[x]
		_, my := merged[y]
		return mx && my && merged[x].Track == merged[y].Track
	}
	for pair := range inSide {
		x, y := pair[0], pair[1]
		_, xOld := base[x]
		_, yOld := base[y]
		turned := xOld && yOld && base[x].Track == side[x].Track && base[y].Track == side[y].Track &&
			base[x].Track == base[y].Track && inBase[[2]string{y, x}]
		if turned && sameTrack(x, y) && !inMerged[pair] {
			lost = append(lost, fmt.Sprintf("%s plays %s before %s, but the merge does not", name, x, y))
		}
	}
	// A new clip plays after the base clip before it and before the base
	// clip after it, as the side put it, unless the other side moved that
	// neighbour (then either answer is fair) or deleted it.
	moved := map[string]bool{}
	for _, track := range base.Tracks() {
		var b, o []string
		for _, c := range base.trackOf(track) {
			b = append(b, c.ID)
		}
		for _, c := range other.trackOf(track) {
			o = append(o, c.ID)
		}
		stay := unmoved(b, o)
		for _, id := range o {
			if _, old := base[id]; old && !stay[id] {
				moved[id] = true
			}
		}
	}
	for _, track := range side.Tracks() {
		list := side.trackOf(track)
		for i, c := range list {
			if _, old := base[c.ID]; old || isPart(base, c) {
				continue // a part of a cut-up clip goes where that clip goes
			}
			for j := i - 1; j >= 0; j-- { // the base clip before it
				if _, old := base[list[j].ID]; old {
					if n := list[j].ID; !moved[n] && sameTrack(n, c.ID) && !inMerged[[2]string{n, c.ID}] {
						lost = append(lost, fmt.Sprintf("%s put %s after %s, but the merge does not", name, c.ID, n))
					}
					break
				}
			}
			for j := i + 1; j < len(list); j++ { // the base clip after it
				if _, old := base[list[j].ID]; old {
					if n := list[j].ID; !moved[n] && sameTrack(n, c.ID) && !inMerged[[2]string{c.ID, n}] {
						lost = append(lost, fmt.Sprintf("%s put %s before %s, but the merge does not", name, c.ID, n))
					}
					break
				}
			}
		}
	}
	return lost
}

func mkdir(dir string) error { return os.MkdirAll(dir, 0o755) }

// isPart says whether c plays part of a base clip's stretch of the same
// video on the same track: a part of it, after a cut.
func isPart(base Timeline, c Clip) bool {
	for _, b := range base {
		if b.Track == c.Track && b.Src == c.Src && c.In >= b.In && c.Out <= b.Out {
			return true
		}
	}
	return false
}

// cutUp is the base clips that a side cut into parts, as the engine defines
// parts (fragments: new clips from inside its stretch, still in source
// order around it).
func cutUp(base, mine, theirs Timeline) map[string]bool {
	out := map[string]bool{}
	isBase := func(id string) bool { _, ok := base[id]; return ok }
	for _, side := range []Timeline{mine, theirs} {
		order := side.Ordered()
		for id, b := range base {
			if len(fragments(b, order, isBase)) > 1 {
				out[id] = true
			}
		}
	}
	return out
}

// coverage checks each cut-up clip frame by frame: a source frame of it
// plays in merged exactly when the three-way rule says it should (kept
// unless a side took it out, as merge by range promises).
func coverage(base, mine, theirs, merged Timeline, cut map[string]bool) []string {
	var lost []string
	isBase := func(id string) bool { _, ok := base[id]; return ok }
	at := func(tl Timeline, b Clip, f int64) (Clip, bool) { // the part of b playing frame f
		order := tl.Ordered()
		for _, i := range fragments(b, order, isBase) {
			if c := order[i]; f >= c.In && f < c.Out {
				return c, true
			}
		}
		return b, false
	}
	plays := func(tl Timeline, b Clip, f int64) bool { _, ok := at(tl, b, f); return ok }
	for id := range cut {
		b := base[id]
		if _, m := mine[id]; !m {
			continue // deleted by a side: a delete_edit or a deletion, checked above
		}
		if _, t := theirs[id]; !t {
			continue
		}
		for f := b.In; f < b.Out; f++ {
			want, _ := pick(true, plays(mine, b, f), plays(theirs, b, f))
			if got := plays(merged, b, f); got != want {
				lost = append(lost, fmt.Sprintf("frame %d of %s: plays %v, want %v", f, id, got, want))
				break
			}
			if !want {
				continue
			}
			// The frame carries the three-way merge of its clip's properties.
			x, _ := at(merged, b, f)
			m, _ := at(mine, b, f)
			t, _ := at(theirs, b, f)
			if v, ok := pick(b.Volume, m.Volume, t.Volume); ok && x.Volume != v {
				lost = append(lost, fmt.Sprintf("frame %d of %s: volume %s, want %s", f, id, x.Volume, v))
				break
			}
			if v, ok := pick(b.Attrs, m.Attrs, t.Attrs); ok && x.Attrs != v {
				lost = append(lost, fmt.Sprintf("frame %d of %s: fields %s, want %s", f, id, x.Attrs, v))
				break
			}
		}
	}
	return lost
}

// content is show without the names of new clips: when both sides cut a
// clip at the same frame under different names, one name is kept (mine's),
// and the timeline plays the same either way.
func content(tl Timeline, base Timeline) string {
	var out []string
	for _, c := range tl.Ordered() {
		id := c.ID
		if _, old := base[id]; !old {
			id = "*"
		}
		out = append(out, fmt.Sprintf("%s:%s[%d-%d %s %s]", c.Track, id, c.In, c.Out, c.Volume, c.Attrs))
	}
	return strings.Join(out, " ")
}
