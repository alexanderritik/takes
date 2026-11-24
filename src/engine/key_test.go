package engine

import (
	"fmt"
	"strings"
	"testing"
)

// TestManyInsertsInOneGap: an agent inserts a new clip right after clip a,
// a thousand times. Every new clip must play right after a, and every older
// clip keep its key: float keys ran out of room after about 54.
func TestManyInsertsInOneGap(t *testing.T) {
	s := testStore(t)
	must(writeProject(s))
	tl := edit(t, s, Timeline{}, "a 0-10", "b 10-20")
	bKey := tl["b"].Pos
	for i := range 1000 {
		id := fmt.Sprintf("n%04d", i)
		var clips []SnapClip
		for _, c := range tl.Ordered() {
			clips = append(clips, SnapClip{ID: c.ID, Src: c.Src, Kind: c.Kind, In: c.In, Out: c.Out})
			if c.ID == "a" {
				clips = append(clips, SnapClip{ID: id, Src: "take.mp4", Kind: "video", In: 30, Out: 31})
			}
		}
		next, err := s.receive(tl, clips)
		if err != nil {
			t.Fatal(err)
		}
		if order := next.Ordered(); order[1].ID != id {
			t.Fatalf("after %d inserts the newest clip is not right after a: %v then %v", i+1, order[1].ID, order[2].ID)
		}
		for _, c := range tl {
			if next[c.ID].Pos != c.Pos {
				t.Fatalf("insert %d changed the key of %s, which did not move", i+1, c.ID)
			}
		}
		tl = next
	}
	if tl["b"].Pos != bKey {
		t.Error("b's key changed")
	}
	if n := len(tl["n0999"].Pos); n > 400 {
		t.Errorf("the newest key is %d characters long", n)
	}
}

// TestKeysBetween: keys come out in order, strictly between their bounds.
func TestKeysBetween(t *testing.T) {
	for _, tc := range [][2]Key{{"", ""}, {"", "5"}, {"5", ""}, {"5", "51"}, {"4999", "5"}, {"1", "11"}, {"09", "1"}} {
		for _, n := range []int{1, 2, 7, 1000} {
			keys := keysBetween(tc[0], tc[1], n)
			prev := tc[0]
			for i, k := range keys {
				if k <= prev || (tc[1] != "" && k >= tc[1]) || k == "" || k[len(k)-1] == '0' {
					t.Fatalf("keysBetween(%q, %q, %d)[%d] = %q: not strictly between %q and %q, or ends in 0", tc[0], tc[1], n, i, k, prev, tc[1])
				}
				prev = k
			}
		}
	}
}

// pk is a sort key for tests: pk(1) < pk(2) < ... < pk(9999).
func pk(n int) Key {
	return Key(strings.TrimRight(fmt.Sprintf("%04d", n), "0"))
}
