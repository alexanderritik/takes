package engine

import (
	"cmp"
	"slices"
	"strings"
)

// Undone is an edit a request holds that a revert took off main. Merging
// works from history, not from timelines: the edit is behind the merge base
// already, so approving the request again does not bring it back. git has
// the same blind spot; Takes says so instead of keeping quiet.
type Undone struct {
	Version    string `json:"version"`     // the edit that was undone
	Author     string `json:"author"`      // who made it
	Message    string `json:"message"`     // its title
	RevertedBy string `json:"reverted_by"` // the revert on main that undid it
}

// Undone lists the edits on theirs' own line of versions (its first
// parents) that a revert on mine undid, newest first. A revert that was
// itself undone by a later revert does not count. It is empty when theirs
// has nothing mine lacks.
func (s Store) Undone(mine, theirs string) []Undone {
	onMine := s.Ancestors(mine)
	if _, held := onMine[theirs]; held {
		return []Undone{}
	}
	// What each revert on mine undid: the versions behind it that are not
	// behind the version it went back to.
	undid := map[string]map[string]bool{}
	for r := range onMine {
		ver := s.Version(r)
		if ver.Reverts == "" || len(ver.Parents) == 0 {
			continue
		}
		to := s.Ancestors(ver.Reverts)
		set := map[string]bool{}
		for v := range s.Ancestors(ver.Parents[0]) {
			if _, kept := to[v]; !kept {
				set[v] = true
			}
		}
		undid[r] = set
	}
	cancelled := map[string]bool{} // reverts a later revert undid
	for _, set := range undid {
		for v := range set {
			if _, isRevert := undid[v]; isRevert {
				cancelled[v] = true
			}
		}
	}
	out := []Undone{}
	for _, v := range s.mainlineOf(theirs).chain {
		ver := s.Version(v)
		if len(ver.Parents) != 1 || ver.Reverts != "" { // the import, merges and reverts are not edits
			continue
		}
		// The earliest revert that undid it, so the answer is the same every time.
		var by []string
		for r, set := range undid {
			if set[v] && !cancelled[r] {
				by = append(by, r)
			}
		}
		if len(by) == 0 {
			continue
		}
		slices.SortFunc(by, func(a, b string) int { return compareTime(s.Version(a).Time, s.Version(b).Time, a, b) })
		out = append(out, Undone{Version: v, Author: ver.Author, Message: ver.Message, RevertedBy: by[0]})
	}
	return out
}

// compareTime orders two versions by when they were made; the hash only
// breaks a tie.
func compareTime(ta, tb, a, b string) int {
	return cmp.Or(strings.Compare(ta, tb), strings.Compare(a, b))
}
