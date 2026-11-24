package engine

import "fmt"

// Revert takes a cut back to an earlier version's timeline. It works the way
// git revert does, not git reset: the earlier timeline is saved again as a new
// version on top of the cut, so nothing is erased. Every older version stays
// in history, any open request still has a base to merge against, and the undo
// is itself a recorded point with its own commit id and message. It returns
// the new version, whose message says what was done.
func (s Store) Revert(cut, version, author, message string) (string, error) {
	unlock, err := s.lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	at, ok := s.Cut(cut)
	if !ok {
		return "", refuse(NotFound, "no cut %q", cut)
	}
	if !s.isVersion(version) {
		return "", refuse(NotFound, "unknown version %.8s", version)
	}
	if _, back := s.Ancestors(at)[version]; !back {
		return "", refuse(Invalid, "%.8s is not an earlier version of %s", version, cut)
	}
	if s.Version(at).Tree == s.Version(version).Tree && s.Version(at).Settings == s.Version(version).Settings {
		return "", refuse(NoChange, "%s already plays that version's timeline", cut)
	}
	if message == "" {
		message = fmt.Sprintf("revert %s to %.8s", cut, version)
	}
	v := s.commit(s.Timeline(version), Version{Parents: []string{at}, Author: author, Message: message,
		Settings: s.Version(version).Settings, Reverts: version})
	s.setCut(cut, v)
	return v, nil
}
