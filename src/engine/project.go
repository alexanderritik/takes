package engine

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
)

// Format is the version of the project's files, and of the timelines
// editors exchange with it. A project made in another format is refused,
// not guessed at.
const Format = 1

// projectFile is .takes/project.json: what kind of project this is.
type projectFile struct {
	Format int  `json:"format"`
	Rate   Rate `json:"rate"`
	// Whole lists the fields, of clips or of the timeline, that merge as
	// one value: a change to any part of one is a change to all of it. See
	// SetWhole.
	Whole []string `json:"whole,omitempty"`
}

// Rate is the project's frame rate. It is set once, by init.
func (s Store) Rate() Rate {
	p, _ := s.project()
	return p.Rate
}

func (s Store) project() (projectFile, error) {
	var p projectFile
	data, err := os.ReadFile(s.Dir + "project.json")
	if err != nil {
		return p, err
	}
	return p, json.Unmarshal(data, &p)
}

// CheckFormat refuses a project this takes cannot read: one made by
// another version of takes.
func (s Store) CheckFormat() error {
	p, err := s.project()
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return refuse(OldFormat, "%s was made by an older takes; start a new project from your editor's timeline with takes init -timeline", s.Root)
	case err != nil:
		return refuse(Damaged, "cannot read .takes/project.json: %v", err)
	case p.Format != Format:
		return refuse(OldFormat, "%s was made by another version of takes; start a new project from your editor's timeline with takes init -timeline", s.Root)
	case p.Rate.IsZero():
		return refuse(Damaged, ".takes/project.json has no frame rate")
	}
	return nil
}

func (s Store) setProject(r Rate) {
	s.writeProject(projectFile{Format: Format, Rate: r})
}

func (s Store) writeProject(p projectFile) {
	data, err := json.Marshal(p)
	must(err)
	s.write(s.Dir+"project.json", data)
}

// Whole lists the fields that merge as one value (see SetWhole).
func (s Store) Whole() []string {
	p, _ := s.project()
	return append([]string{}, p.Whole...)
}

// SetWhole sets the fields that merge as one value. A field is named as
// conflicts name it: "fx" for a clip's or the timeline's field, "fx.params"
// for one inside it. Normally Takes merges an object field key by key, so
// one side's fx type can combine with the other side's fx settings into an
// effect nobody made. A whole field is one value: if both sides change any
// part of it differently, that is one conflict.
func (s Store) SetWhole(fields []string) error {
	clean := []string{}
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" || strings.HasPrefix(f, ".") || strings.HasSuffix(f, ".") {
			return refuse(Invalid, "%q is not a field name; name a field as conflicts do, like fx or fx.params", f)
		}
		if !slices.Contains(clean, f) {
			clean = append(clean, f)
		}
	}
	slices.Sort(clean)
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	p, err := s.project()
	if err != nil {
		return refuse(Damaged, "cannot read .takes/project.json: %v", err)
	}
	p.Whole = clean
	s.writeProject(p)
	return nil
}
