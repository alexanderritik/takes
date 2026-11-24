package engine

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Merging the order of a track.
//
// Each clip's sort key merges like any other property, which is right when
// only one side moved clips on a track. When both did, the keys can combine
// into an order neither side asked for: mine moves b before a, theirs moves
// c before b, both keep a before c, and whatever the keys give, one of the
// three is lost without a word.
//
// So when both sides reordered a track, the order is checked the way a
// property is merged, one pair of clips at a time: "x plays before y" is one
// yes/no value per pair, and the three-way rule says which side's answer to
// keep. If the merged keys break any of those answers, that is an order
// conflict. (The keys only get a pair wrong when one side moved each clip,
// and in every such case the property tests have found, the answers went
// round in a circle, so no order could keep both sides' moves.)

// mergeOrder returns an order conflict for every track both sides
// reordered whose merged order loses a move either side made.
func mergeOrder(base, mine, theirs, merged Timeline) []Conflict {
	// A side that changed no clip's key or track reordered nothing.
	reordered := func(side Timeline) bool {
		for id, b := range base {
			if c, ok := side[id]; ok && (c.Pos != b.Pos || c.Track != b.Track) {
				return true
			}
		}
		return false
	}
	if !reordered(mine) || !reordered(theirs) {
		return nil
	}
	var conflicts []Conflict
	_, bt := base.byTrack()
	_, mt := mine.byTrack()
	_, tt := theirs.byTrack()
	tracks, lists := merged.byTrack()
	for _, track := range tracks {
		list := lists[track]
		// The clips all three versions play on this track: the only ones
		// with an order in base to compare against.
		var old []string
		isOld := map[string]bool{}
		for _, c := range list {
			b, inB := base[c.ID]
			m, inM := mine[c.ID]
			t, inT := theirs[c.ID]
			if inB && inM && inT && b.Track == track && m.Track == track && t.Track == track {
				old = append(old, c.ID)
				isOld[c.ID] = true
			}
		}
		rank := func(clips []Clip) map[string]int {
			r := make(map[string]int, len(old))
			for _, c := range clips {
				if isOld[c.ID] {
					r[c.ID] = len(r)
				}
			}
			return r
		}
		rb, rm, rt := rank(bt[track]), rank(mt[track]), rank(tt[track])
		if sameOrder(old, rb, rm) || sameOrder(old, rb, rt) {
			continue // at most one side reordered: the keys already say it
		}
		before := func(x, y string) bool { // the merged answer to "x before y"
			v, _ := pick(rb[x] < rb[y], rm[x] < rm[y], rt[x] < rt[y])
			return v
		}
		now := map[string]int{} // where each clip plays in merged
		for i, c := range list {
			now[c.ID] = i
		}
		sorted, stuck := topoSort(old, before, now)
		switch {
		case stuck != nil:
			conflicts = append(conflicts, orderConflict(track, stuck, before, rm, rt))
		case !slices.Equal(sorted, byRank(old, now)):
			// The answers fit one order, but not the one the keys gave.
			x, y := firstBroken(byRank(old, now), before)
			conflicts = append(conflicts, Conflict{Kind: "order", Clip: x, Ours: byRank([]string{x, y}, rm), Theirs: byRank([]string{x, y}, rt),
				Message: fmt.Sprintf("track %s: both sides reordered it, and combining them would lose %s playing before %s", track, y, x)})
		}
	}
	return conflicts
}

// firstBroken finds the first pair of order, x then y, where before says y
// should play first.
func firstBroken(order []string, before func(x, y string) bool) (x, y string) {
	for i, a := range order {
		for _, b := range order[i+1:] {
			if before(b, a) {
				return a, b
			}
		}
	}
	return "", ""
}

// sameOrder says whether two rankings put the clips in the same order.
func sameOrder(ids []string, a, b map[string]int) bool {
	return slices.Equal(byRank(ids, a), byRank(ids, b))
}

// byRank is ids sorted by rank.
func byRank(ids []string, rank map[string]int) []string {
	out := slices.Clone(ids)
	slices.SortFunc(out, func(x, y string) int { return rank[x] - rank[y] })
	return out
}

// topoSort puts ids in an order where x comes before y whenever before(x, y),
// taking the clip that is earliest now whenever there is a choice, so that
// as little as possible moves. If no such order exists, it returns the clips
// it could not place (they go round in a circle) instead.
func topoSort(ids []string, before func(x, y string) bool, now map[string]int) (sorted, stuck []string) {
	left := byRank(ids, now)
	// in[x] is how many clips must come before x and are not placed yet.
	in := make(map[string]int, len(left))
	for _, x := range left {
		for _, y := range left {
			if y != x && before(y, x) {
				in[x]++
			}
		}
	}
	placed := make(map[string]bool, len(left))
	for len(sorted) < len(left) {
		next := ""
		for _, x := range left { // the earliest clip nothing unplaced must precede
			if !placed[x] && in[x] == 0 {
				next = x
				break
			}
		}
		if next == "" {
			for _, x := range left {
				if !placed[x] {
					stuck = append(stuck, x)
				}
			}
			return nil, stuck
		}
		placed[next] = true
		sorted = append(sorted, next)
		for _, y := range left {
			if !placed[y] && before(next, y) {
				in[y]--
			}
		}
	}
	return sorted, nil
}

// orderConflict describes clips whose merged order goes round in a circle,
// by three of them: x before y before z before x.
func orderConflict(track string, stuck []string, before func(x, y string) bool, rm, rt map[string]int) Conflict {
	cycle := stuck
	for _, x := range stuck {
		for _, y := range stuck {
			if !before(x, y) {
				continue
			}
			for _, z := range stuck {
				if z != x && z != y && before(y, z) && before(z, x) {
					cycle = []string{x, y, z}
					goto found
				}
			}
		}
	}
found:
	ours, theirs := byRank(cycle, rm), byRank(cycle, rt)
	return Conflict{Kind: "order", Clip: cycle[0], Ours: ours, Theirs: theirs,
		Message: fmt.Sprintf("track %s: the two sides put %s in orders that cannot both hold (%s and %s)",
			track, strings.Join(slices.Sorted(maps.Keys(setOf(cycle))), ", "), strings.Join(ours, " "), strings.Join(theirs, " "))}
}

func setOf(ids []string) map[string]bool {
	m := map[string]bool{}
	for _, id := range ids {
		m[id] = true
	}
	return m
}

// neighborsDeleted reports every clip one side added next to a clip the
// other side deleted: the clip that played just before it, or just after it,
// on its track. The engine would have to guess where it belongs, and a
// guess here is a clip silently in the wrong place.
func neighborsDeleted(base, mine, theirs Timeline, placedBy map[string]string) []Conflict {
	var conflicts []Conflict
	for _, id := range slices.Sorted(maps.Keys(placedBy)) {
		if _, old := base[id]; old {
			continue // a move, not a new clip
		}
		side, other, ours, theirsSays := mine, theirs, "added", "deleted"
		if placedBy[id] == "theirs" {
			side, other, ours, theirsSays = theirs, mine, "deleted", "added"
		}
		list := side.trackOf(side[id].Track)
		at := slices.IndexFunc(list, func(c Clip) bool { return c.ID == id })
		var gone []string
		for _, step := range []int{-1, 1} { // the nearest base clip each way
			for j := at + step; j >= 0 && j < len(list); j += step {
				if _, old := base[list[j].ID]; old {
					if _, kept := other[list[j].ID]; !kept {
						gone = append(gone, list[j].ID)
					}
					break
				}
			}
		}
		if len(gone) > 0 {
			conflicts = append(conflicts, Conflict{Kind: "neighbor_deleted", Clip: id, Property: gone[0], Ours: ours, Theirs: theirsSays,
				Message: fmt.Sprintf("clip %s was put next to %s, which the other side deleted; say where it goes now", id, strings.Join(gone, " and "))})
		}
	}
	return conflicts
}

// cutOrder checks the tracks where a clip was cut into parts. The parts,
// and the clips each side put between them, are laid out by the merge by
// range, which can move the clips around them; mergeOrder's shortcut (keys
// are right when one side reordered) does not hold there. So on such a
// track every pair of clips all three versions have keeps the order the
// three-way rule gives it, and every clip one side added keeps its place
// after the clip before it and before the clip after it (unless the other
// side moved that clip). Anything else is an order conflict: two edits
// around a cut-up clip whose orders cannot both be kept. A track in reported
// already has an order conflict from mergeOrder, and is not looked at again.
func cutOrder(base, mine, theirs, merged Timeline, inRun, isPart, reported map[string]bool) []Conflict {
	var conflicts []Conflict
	tracks, lists := merged.byTrack()
	for _, track := range tracks {
		if reported[track] {
			continue
		}
		list := lists[track]
		cutHere := ""
		for _, c := range list {
			if isPart[c.ID] || inRun[c.ID] && base[c.ID].Track == track {
				cutHere = c.ID
				break
			}
		}
		if cutHere == "" {
			continue
		}
		at := map[string]int{}
		for i, c := range list {
			at[c.ID] = i
		}
		order := func(tl Timeline) []string {
			var ids []string
			for _, c := range tl.trackOf(track) {
				ids = append(ids, c.ID)
			}
			return ids
		}
		rank := func(ids []string) map[string]int {
			r := map[string]int{}
			for i, id := range ids {
				r[id] = i
			}
			return r
		}
		bo, mo, to := order(base), order(mine), order(theirs)
		rb, rm, rt := rank(bo), rank(mo), rank(to)
		// broken returns two clips the merge puts in an order it may not.
		broken := func() (x, y string, ok bool) {
			for _, x := range bo {
				for _, y := range bo {
					_, xm := rm[x]
					_, ym := rm[y]
					_, xt := rt[x]
					_, yt := rt[y]
					_, xx := at[x]
					_, yx := at[y]
					if x == y || !xm || !ym || !xt || !yt || !xx || !yx {
						continue
					}
					if want, _ := pick(rb[x] < rb[y], rm[x] < rm[y], rt[x] < rt[y]); want != (at[x] < at[y]) {
						return x, y, true
					}
				}
			}
			for _, sideOrder := range [][]string{mo, to} {
				other := to
				if &sideOrder[0] == &to[0] {
					other = mo
				}
				moved := map[string]bool{}
				stay := unmoved(bo, other)
				for _, id := range other {
					if _, old := rb[id]; old && !stay[id] {
						moved[id] = true
					}
				}
				for i, id := range sideOrder {
					if _, old := rb[id]; old || isPart[id] {
						continue
					}
					if _, ok := at[id]; !ok {
						continue
					}
					for j := i - 1; j >= 0; j-- { // the base clip before it
						if n := sideOrder[j]; rbHas(rb, n) {
							if _, ok := at[n]; ok && !moved[n] && at[n] > at[id] {
								return n, id, true
							}
							break
						}
					}
					for j := i + 1; j < len(sideOrder); j++ { // the base clip after it
						if n := sideOrder[j]; rbHas(rb, n) {
							if _, ok := at[n]; ok && !moved[n] && at[n] < at[id] {
								return id, n, true
							}
							break
						}
					}
				}
			}
			return "", "", false
		}
		if len(mo) == 0 || len(to) == 0 {
			continue
		}
		if x, y, ok := broken(); ok {
			// Each side's order of the two, leaving out a clip that side does not have.
			side := func(r map[string]int) []string {
				ids := []string{}
				for _, id := range []string{x, y} {
					if rbHas(r, id) {
						ids = append(ids, id)
					}
				}
				return byRank(ids, r)
			}
			conflicts = append(conflicts, Conflict{Kind: "order", Clip: cutHere, Ours: side(rm), Theirs: side(rt),
				Message: fmt.Sprintf("track %s: both sides edited around a clip that was cut into parts, and the two orders cannot both be kept", track)})
		}
	}
	return conflicts
}

func rbHas(r map[string]int, id string) bool { _, ok := r[id]; return ok }
