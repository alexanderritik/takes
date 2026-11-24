package engine

import (
	"regexp"
	"slices"
	"strings"
)

// The workflow: what the engine does for an owner, an editor or an agent.
//
//	Import     a video becomes version 1 on main          (import.go)
//	Checkout   hand out a cut's timeline, to edit elsewhere
//	Accept     take an edited timeline back as an edit request
//	Update     bring an open request up to date with main
//	Approve    combine an open request into main
//	Close      drop an open request without combining it
//	Revert     take main back to an earlier timeline     (revert.go)
//	Changes    what changed between two versions         (diff.go)
//	History    every version, newest first               (blame.go)
//
// The engine edits nothing. It receives results and keeps the record.

// CutName is what a cut may be called. A cut's name is also a file name.
var CutName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// hashForm is what a content hash or a version hash looks like.
var hashForm = regexp.MustCompile(`^[0-9a-f]{64}$`)

// IsHash says whether ref looks like a version or content hash.
func IsHash(ref string) bool { return hashForm.MatchString(ref) }

// Checkout is a version's timeline as an editor sees it, ready to edit and
// hand back to Accept.
func (s Store) Checkout(version string) Snapshot {
	snap := s.Timeline(version).Snapshot(version, s.Rate())
	snap.Settings = s.Version(version).Settings
	return snap
}

// Accept receives an edited timeline from an editor or agent and opens (or
// updates) the edit request for its cut. It returns the new version. Nothing
// is saved if the timeline is rejected.
func (s Store) Accept(name, title string, snap Snapshot) (string, error) {
	if !CutName.MatchString(name) {
		return "", refuse(Invalid, "%q cannot be the name of a cut: use letters, digits, - and _", name)
	}
	if name == "main" {
		return "", refuse(Invalid, "main only changes when a request is approved; submit to a cut of your own")
	}
	if strings.TrimSpace(title) == "" {
		return "", refuse(Invalid, "an edit request needs a title")
	}
	unlock, err := s.lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	if other, ok := s.sameName(name); ok {
		return "", refuse(Invalid, "there is already a cut named %s; names that differ only in case are one file on macOS and Windows", other)
	}
	if snap.Base == "" {
		return "", refuse(Invalid, "the timeline has no base: send back the base that checkout gave you")
	}
	if !s.isVersion(snap.Base) {
		return "", refuse(NotFound, "unknown base version %.8s; check out a cut first", snap.Base)
	}
	// An agent revising its own cut must have started from that cut's latest
	// version, or from a version that already holds it (its request was
	// approved and it began again from main). When main has moved on past
	// the request, it may also have started over from main as it is now,
	// which is how a conflict is fixed: the edit is redone on top of main,
	// and the new version follows both the request and main.
	parents := []string{snap.Base}
	if at, exists := s.Cut(name); exists && at != snap.Base {
		if _, held := s.Ancestors(snap.Base)[at]; !held {
			main, _ := s.Cut("main")
			_, behind := s.Ancestors(at)[main]
			if r, ok := s.Request(name); !ok || r.Status == "merged" || snap.Base != main || behind {
				return "", refuse(StaleBase, "cut %s is at %.8s but this edit started from %.8s; check out %s again, or check out main and redo the edit on top of it",
					name, at, snap.Base, name)
			}
			parents = []string{at, snap.Base}
		}
	}
	if rate := s.Rate(); !snap.Rate.IsZero() && snap.Rate != rate {
		return "", refuse(Invalid, "the timeline's rate is %s, but the project's is %s; send times in frames at %s", snap.Rate, rate, rate)
	}
	parent := s.Timeline(snap.Base)
	renamed, err := follow(parent, snap.Clips)
	if err != nil {
		return "", err
	}
	tl, err := s.receive(parent, snap.Clips)
	if err == nil && s.treeHash(tl) == s.Version(snap.Base).Tree && snap.Settings == s.Version(snap.Base).Settings {
		err = refuse(NoChange, "the timeline is the same as the one it started from")
	}
	if err != nil {
		return "", err
	}
	v := s.commit(tl, Version{Parents: parents, Author: name, Message: title, Renamed: renamed, Settings: snap.Settings})
	s.setCut(name, v)
	s.setRequest(Request{name, title, "open"})
	return v, nil
}

// Update brings an open request up to date with main: what main gained
// since the request began is combined into the request's cut, as a new
// version on it. Like Approve it has nothing to do with a conflict, which
// Conflicts then lists, and the request is unchanged.
func (s Store) Update(cut string) (u Approval, err error) {
	u.Conflicts = []Conflict{} // a list, also when empty
	unlock, err := s.lock()
	if err != nil {
		return u, err
	}
	defer unlock()
	r, err := s.openRequest(cut)
	if err != nil {
		return u, err
	}
	mine, _ := s.Cut("main")
	theirs, _ := s.Cut(r.Cut)
	u.Base, _ = s.MergeBase(mine, theirs)
	if u.Base == mine {
		return u, refuse(NoChange, "%s already has everything on main", cut)
	}
	merged, conflicts := s.TryMerge(mine, theirs)
	if len(conflicts) > 0 {
		u.Conflicts = conflicts
		return u, nil
	}
	u.Version = mine
	if u.Base != theirs { // the request has changes of its own to keep
		u.Version = s.commit(merged, Version{Parents: []string{theirs, mine}, Author: cut,
			Message: "update " + cut + " with main", Settings: s.mergeSettings(u.Base, mine, theirs, nil)})
		u.Merged = true
	}
	s.setCut(cut, u.Version)
	return u, nil
}

// Close drops an open request without combining it. Its versions stay in
// the history, and submitting to the cut again opens it again.
func (s Store) Close(cut string) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	r, err := s.openRequest(cut)
	if err != nil {
		return err
	}
	r.Status = "closed"
	s.setRequest(r)
	return nil
}

// Approval is what Approve did. With conflicts, it did nothing.
type Approval struct {
	Version   string     `json:"version"` // what main points at now
	Base      string     `json:"base"`    // the common ancestor that was merged from
	Merged    bool       `json:"merged"`  // false if main only had to move forward
	Conflicts []Conflict `json:"conflicts"`
	// Undone is the request's own edits that a revert took off main. They
	// are in main's history already, so approving did not bring them back.
	Undone []Undone `json:"undone"`
}

// Approve combines an open edit request into main.
func (s Store) Approve(cut string) (a Approval, err error) {
	a.Conflicts, a.Undone = []Conflict{}, []Undone{} // lists, also when empty
	unlock, err := s.lock()
	if err != nil {
		return a, err
	}
	defer unlock()
	r, err := s.openRequest(cut)
	if err != nil {
		return a, err
	}
	mine, _ := s.Cut("main")
	theirs, _ := s.Cut(r.Cut)
	a.Base, _ = s.MergeBase(mine, theirs)
	a.Undone = s.Undone(mine, theirs)
	merged, conflicts := s.TryMerge(mine, theirs)
	if len(conflicts) > 0 {
		a.Conflicts = conflicts
		return a, nil
	}
	a.Version = theirs
	// If main has not moved since the agent started, just move the pointer,
	// but only when the request's own line of versions (first parents) runs
	// through main. After Update, the request's latest version has its own
	// cut as first parent and main as second; moving main onto it would make
	// the request's versions look like main's own, and blame and history
	// would credit its changes to main and main's to the update.
	if a.Base != mine || !slices.Contains(s.mainlineOf(theirs).chain, mine) {
		a.Version = s.commit(merged, Version{Parents: []string{mine, theirs}, Author: "owner",
			Message: "approve " + r.Cut + ": " + r.Title, Settings: s.mergeSettings(a.Base, mine, theirs, nil)})
		a.Merged = true
	}
	s.setCut("main", a.Version)
	r.Status = "merged"
	s.setRequest(r)
	return a, nil
}

// openRequest is the request of cut, if it is open; otherwise it says why not.
func (s Store) openRequest(cut string) (Request, error) {
	r, ok := s.Request(cut)
	switch {
	case !ok:
		return r, refuse(NotFound, "%s has no edit request", cut)
	case r.Status == "merged":
		return r, refuse(NotFound, "%s's request was already approved; submit to %s again to open a new one", cut, cut)
	case r.Status == "closed":
		return r, refuse(NotFound, "%s's request was closed; submit to %s again to open it again", cut, cut)
	}
	return r, nil
}

// Find resolves a version reference — a full hash, or a shorter prefix of one
// as the log prints it — to the single version in history it names. It is how
// a person turns a short commit id back into a version. It returns false when
// nothing, or more than one version, matches.
func (s Store) Find(ref string) (string, bool) {
	if ref == "" {
		return "", false
	}
	if s.Has(ref) {
		return ref, true
	}
	var match string
	for _, e := range s.History() {
		if strings.HasPrefix(e.Hash, ref) {
			if match != "" && match != e.Hash {
				return "", false // more than one version matches
			}
			match = e.Hash
		}
	}
	return match, match != ""
}

// ConflictsWithMain says why a request cannot be combined into main right now.
func (s Store) ConflictsWithMain(r Request) []Conflict {
	mine, _ := s.Cut("main")
	theirs, _ := s.Cut(r.Cut)
	_, conflicts := s.TryMerge(mine, theirs)
	return conflicts
}
