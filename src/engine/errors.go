package engine

import (
	"errors"
	"fmt"
)

// Codes say what kind of refusal an error is, so a caller can act on it
// without reading the sentence. They are part of the command line's
// contract: a code is never renamed, and new ones are only added.
const (
	NotFound      = "not_found"       // no such cut, request, version or file
	Invalid       = "invalid"         // the timeline, name or request is not acceptable
	NoChange      = "no_change"       // asked for a change that changes nothing
	AlreadyExists = "already_exists"  // the project is already there
	StaleBase     = "stale_base"      // the edit started from an old version; check out again
	Busy          = "busy"            // another command held the project for too long; try again
	Damaged       = "damaged"         // the project's files are missing or do not match their hashes
	OldFormat     = "old_format"      // the project was made by a takes that wrote another format
	NoFFprobe     = "ffprobe_missing" // ffprobe is not installed, so a video in the project folder cannot be read
)

// An Error is a refusal: the engine was asked for something it will not do,
// and changed nothing. Code is one of the codes above.
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

func refuse(code, format string, a ...any) error {
	return &Error{code, fmt.Sprintf(format, a...)}
}

// broken is what the store panics with when it cannot read or write the
// project: a missing or altered file, a full disk. Reading the store
// happens deep inside every operation, so it is not threaded back as a
// return value; Recover turns it into an error where the engine is called.
type broken struct{ err error }

// Recover turns the value of a recovered panic into an error to report: a
// broken project becomes a damaged refusal that says what is wrong, and
// anything else is a bug, reported as one. Callers use it as
//
//	defer func() { if p := recover(); p != nil { err = engine.Recover(p) } }()
func Recover(p any) error {
	if b, ok := p.(broken); ok {
		if e, ok := b.err.(*Error); ok {
			return e
		}
		return &Error{Damaged, "the project could not be read or written: " + b.err.Error()}
	}
	return fmt.Errorf("internal error: %v", p)
}

// CodeOf is the code of a refusal, or "" for any other error.
func CodeOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}
