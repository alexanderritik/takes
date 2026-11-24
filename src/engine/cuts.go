package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// ---- Cuts: named pointers to versions, like branches ----

// Cut returns the version a cut points at.
func (s Store) Cut(name string) (string, bool) {
	data, err := os.ReadFile(s.Dir + "cuts/" + name)
	return strings.TrimSpace(string(data)), err == nil
}

func (s Store) setCut(name, version string) {
	s.write(s.Dir+"cuts/"+name, []byte(version+"\n"))
}

// sameName finds a cut whose name differs from name only in case. Two
// such cuts would be one file on macOS and Windows, so one is refused.
func (s Store) sameName(name string) (string, bool) {
	for other := range s.Cuts() {
		if other != name && strings.EqualFold(other, name) {
			return other, true
		}
	}
	return "", false
}

// Cuts lists every cut and the version it points at.
func (s Store) Cuts() map[string]string {
	out := map[string]string{}
	files, _ := filepath.Glob(s.Dir + "cuts/*")
	for _, f := range files {
		out[filepath.Base(f)], _ = s.Cut(filepath.Base(f))
	}
	return out
}

// ---- Edit requests ----

// Request returns the edit request of a cut, if it has one.
func (s Store) Request(cut string) (r Request, ok bool) {
	data, err := os.ReadFile(s.Dir + "requests/" + cut)
	if err != nil {
		return r, false
	}
	must(json.Unmarshal(data, &r))
	return r, true
}

func (s Store) setRequest(r Request) {
	data, err := json.Marshal(r)
	must(err)
	s.write(s.Dir+"requests/"+r.Cut, data)
}

// Requests lists every edit request, open or merged.
func (s Store) Requests() []Request {
	var out []Request
	files, _ := filepath.Glob(s.Dir + "requests/*")
	for _, f := range files {
		if r, ok := s.Request(filepath.Base(f)); ok {
			out = append(out, r)
		}
	}
	return out
}
