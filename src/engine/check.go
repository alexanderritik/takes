package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// Problem is one thing wrong with a project's files.
type Problem struct {
	File    string `json:"file"` // a record, from the .takes folder, or a video, as clips name it
	Message string `json:"message"`
}

// Report is what Check found.
type Report struct {
	Objects  int       `json:"objects"`
	Problems []Problem `json:"problems"`
	// Unverified is the videos a cut plays that Takes cannot check: not a
	// file in the project folder, and sent with no media fingerprint. If
	// one changes, nothing here can tell. Not a problem; worth knowing.
	Unverified []string `json:"unverified"`
}

// Check reads every file of the project and checks it against its hash,
// and that every cut, request and version finds what it points at, and that
// every version is a timeline submit would accept (see validate). It also
// checks every video in the project folder that a cut plays against the
// fingerprint taken when it was recorded, so a file swapped for another is
// found. It changes nothing. Videos it cannot open (URLs, media IDs) are the
// tool's to keep.
func (s Store) Check() Report {
	r := Report{Problems: []Problem{}, Unverified: []string{}}
	problem := func(file, format string, a ...any) {
		r.Problems = append(r.Problems, Problem{file, fmt.Sprintf(format, a...)})
	}

	// Every stored file must still be what its name says.
	good := map[string][]byte{} // object hash -> its content, for the walk below
	objects, _ := filepath.Glob(s.Dir + "objects/*")
	for _, path := range objects {
		r.Objects++
		hash := filepath.Base(path)
		data, err := os.ReadFile(path)
		switch {
		case err != nil:
			problem("objects/"+hash, "cannot be read: %v", err)
		case !hashForm.MatchString(hash) || sha256Hex(data) != hash:
			problem("objects/"+hash, "does not match its hash: it was changed or damaged")
		default:
			good[hash] = data
		}
	}
	if err := s.CheckFormat(); err != nil {
		problem("project.json", "%v", err)
	}

	// Everything a cut leads to must be there.
	read := func(hash string, v any) bool {
		data, ok := good[hash]
		return ok && json.Unmarshal(data, v) == nil
	}
	seen := map[string]bool{}
	validated := map[string]bool{} // trees already checked against the rules of submit
	var walk func(v, from string)
	walk = func(v, from string) {
		if seen[v] {
			return
		}
		seen[v] = true
		var ver Version
		if !read(v, &ver) || ver.Tree == "" {
			problem("objects/"+v, "version %.8s, which %s leads to, is missing or damaged", v, from)
			return
		}
		var tree Tree
		whole := read(ver.Tree, &tree)
		if !whole {
			problem("objects/"+ver.Tree, "the clips of version %.8s are missing or damaged", v)
		}
		tl := Timeline{}
		for _, id := range slices.Sorted(maps.Keys(tree)) {
			var c Clip
			if !read(tree[id], &c) {
				problem("objects/"+tree[id], "clip %s of version %.8s is missing or damaged", id, v)
				whole = false
			}
			tl[id] = c
		}
		// The version must also be a timeline submit would accept. Many
		// versions share a tree, so each tree is looked at once.
		if whole && !validated[ver.Tree] {
			validated[ver.Tree] = true
			for _, p := range s.validate(tl, nil) {
				problem("objects/"+v, "version %.8s (%s) cannot be played: %s", v, ver.Message, p.message)
			}
		}
		for _, p := range ver.Parents {
			walk(p, fmt.Sprintf("version %.8s", v))
		}
	}
	cuts := s.Cuts()
	if _, ok := cuts["main"]; !ok {
		problem("cuts/main", "there is no main cut")
	}
	for _, name := range slices.Sorted(maps.Keys(cuts)) {
		walk(cuts[name], "cut "+name)
	}
	// The videos each cut plays must still be the files it recorded.
	looked := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(cuts)) {
		var ver Version
		var tree Tree
		if !read(cuts[name], &ver) || !read(ver.Tree, &tree) {
			continue // reported above
		}
		for _, id := range slices.Sorted(maps.Keys(tree)) {
			var c Clip
			if !read(tree[id], &c) {
				continue
			}
			if c.File == "" && c.Media == "" && !slices.Contains(r.Unverified, c.Src) {
				r.Unverified = append(r.Unverified, c.Src)
			}
			if c.File == "" || looked[c.Src+" "+c.File] {
				continue
			}
			looked[c.Src+" "+c.File] = true
			switch now := s.fileSum(c.Src); {
			case now == "":
				problem(c.Src, "the video of clip %s in %s is no longer a file in the project folder", id, name)
			case now != c.File:
				problem(c.Src, "has been replaced by a different file since %s recorded it (clip %s); %s no longer plays as recorded", name, id, name)
			}
		}
	}

	slices.Sort(r.Unverified)

	files, _ := filepath.Glob(s.Dir + "requests/*")
	for _, f := range files {
		name := filepath.Base(f)
		var req Request
		data, err := os.ReadFile(f)
		if err != nil || json.Unmarshal(data, &req) != nil {
			problem("requests/"+name, "cannot be read")
		} else if _, ok := cuts[req.Cut]; !ok || req.Cut != name {
			problem("requests/"+name, "the edit request has no cut %s", name)
		}
	}
	return r
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
