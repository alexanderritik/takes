package engine

import (
	"regexp"
	"slices"
	"strings"
)

// Provenance: who put this part of the video here, and in which request?
//
// Nothing here changes anything. It walks the version graph backwards and
// reads clip tables. The Merkle hashing makes that cheap: a version changed
// a clip exactly when the clip's hash there differs from its parents'.

// Change is one version that changed a clip.
type Change struct {
	Version string   `json:"version"`
	Author  string   `json:"author"`
	Message string   `json:"message"`
	Time    string   `json:"time"`
	What    []string `json:"what"`          // the change, in editor language
	Via     string   `json:"via,omitempty"` // the version that brought it into the cut asked about, if it was made on another cut
}

// ClipHistory lists the versions that made clip id what it is in head,
// newest first; for a clip head no longer has, the first is the version
// that removed it. It follows the content back: at each version, if a parent
// holds the clip with the same hash, the clip came from there unchanged and
// the walk moves to that parent. Otherwise this version changed the clip; it
// is recorded, and the walk goes on from every parent that had the clip.
// A change made on another cut and merged in is reported with the merge as Via.
func (s Store) ClipHistory(head, id string) []Change {
	var out []Change
	own := s.mainlineOf(head)
	seen := map[string]bool{}
	var walk func(v string)
	walk = func(v string) {
		for !seen[v] {
			seen[v] = true
			ver := s.Version(v)
			hash, present := s.Tree(v)[id]
			var same, differs []string
			for _, p := range ver.Parents {
				if ph, pp := s.Tree(p)[id]; ph == hash && pp == present {
					same = append(same, p)
				} else {
					differs = append(differs, p)
				}
			}
			if len(same) > 0 { // unchanged here: it came from that parent
				v = same[0]
				continue
			}
			if !present && len(differs) == 0 { // the import, and it was never there
				return
			}
			c := Change{Version: v, Author: ver.Author, Message: ver.Message, Time: ver.Time, Via: own.via(v)}
			if len(ver.Parents) == 0 {
				c.What = []string{"clip " + id + " imported"}
			} else {
				c.What = s.whatChanged(differs[0], v, id)
				if len(differs) > 1 {
					c.What = append(c.What, "made by the merge from both sides")
				}
			}
			out = append(out, c)
			for _, p := range differs { // where the clip came from before this
				if _, pp := s.Tree(p)[id]; pp {
					walk(p)
				}
			}
			return
		}
	}
	walk(head)
	slices.SortStableFunc(out, func(a, b Change) int { return strings.Compare(b.Time, a.Time) })
	return out
}

// Blame is a clip and the version that last changed it.
type Blame struct {
	Clip
	Last Change `json:"last"`
}

// Blame says, for every clip of a version, who last changed it. It only
// follows clip hashes back to where each clip got its content, so it opens
// nothing but version and tree records, each once; Last has no What.
func (s Store) Blame(head string) []Blame {
	own := s.mainlineOf(head)
	via := map[string]string{}
	var out []Blame
	for _, c := range s.Timeline(head).Ordered() {
		v := s.lastChange(head, c.ID)
		if _, ok := via[v]; !ok {
			via[v] = own.via(v)
		}
		ver := s.Version(v)
		out = append(out, Blame{c, Change{Version: v, Author: ver.Author, Message: ver.Message, Time: ver.Time, Via: via[v]}})
	}
	return out
}

// lastChange is the version that gave clip id the content it has in head:
// going back, the first version none of whose parents holds the same clip.
func (s Store) lastChange(head, id string) string {
	v := head
	for {
		hash := s.Tree(v)[id]
		next := ""
		for _, p := range s.Version(v).Parents {
			if s.Tree(p)[id] == hash {
				next = p
				break
			}
		}
		if next == "" {
			return v
		}
		v = next
	}
}

// whatChanged describes what version to did to clip id, compared with from.
func (s Store) whatChanged(from, to, id string) []string {
	a, b := s.Tree(from), s.Tree(to)
	ids := Changed(a, b)
	isOld := func(x string) bool { _, ok := a[x]; return ok }
	lines := append(s.renames(from, to, b), s.diff(s.clips(a, ids), s.Timeline(to), ids, isOld)...)

	var out []string
	for _, line := range lines {
		if strings.HasPrefix(line, "clip "+id+" ") {
			out = append(out, line)
		}
	}
	if len(out) == 0 { // a part of a clip that was cut up is named inside the line
		mention := regexp.MustCompile(`(^|[^A-Za-z0-9_@.-])` + regexp.QuoteMeta(id) + `($|[^A-Za-z0-9_@.-])`)
		for _, line := range lines {
			if mention.MatchString(line) {
				out = append(out, line)
			}
		}
	}
	if len(out) == 0 {
		out = []string{"changed"}
	}
	return out
}

// mainline is the chain of a cut's own states: each version's first parent,
// back to the import. On main, every merge in the chain is an approval.
type mainline struct {
	s     Store
	chain []string // newest first
}

func (s Store) mainlineOf(head string) mainline {
	m := mainline{s: s}
	for v := head; ; {
		m.chain = append(m.chain, v)
		ps := s.Version(v).Parents
		if len(ps) == 0 {
			return m
		}
		v = ps[0]
	}
}

// via returns the first version of the chain that holds v in its past, or
// "" when v is on the chain itself (it was made on this cut).
func (m mainline) via(v string) string {
	if slices.Contains(m.chain, v) {
		return ""
	}
	for i := len(m.chain) - 1; i >= 0; i-- { // oldest first
		if _, ok := m.s.Ancestors(m.chain[i])[v]; ok {
			return m.chain[i]
		}
	}
	return ""
}

// Entry is one line of the history: a version and the cuts pointing at it.
type Entry struct {
	Hash string `json:"hash"`
	Version
	Cuts []string `json:"cuts"`
}

// History lists every version reachable from any cut, newest first.
func (s Store) History() []Entry {
	cuts := s.Cuts()
	seen := map[string]bool{}
	for _, v := range cuts {
		for a := range s.Ancestors(v) {
			seen[a] = true
		}
	}
	var entries []Entry
	for hash := range seen {
		e := Entry{Hash: hash, Version: s.Version(hash)}
		for name, at := range cuts {
			if at == hash {
				e.Cuts = append(e.Cuts, name)
			}
		}
		slices.Sort(e.Cuts)
		entries = append(entries, e)
	}
	slices.SortFunc(entries, func(a, b Entry) int { // newest first; the hash only breaks a tie, so the order is always the same
		if c := strings.Compare(b.Time, a.Time); c != 0 {
			return c
		}
		return strings.Compare(a.Hash, b.Hash)
	})
	return entries
}
