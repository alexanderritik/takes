package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// takes is the project's version folder, relative to the project.
const takes = ".takes/"

// Store is a project: its folder, and the .takes folder inside it, our
// version of .git:
//
//	.takes/project.json     the format of the project's files, and its frame rate
//	.takes/objects/<hash>   every clip, timeline and version ever saved
//	.takes/cuts/<name>      a name (main, priya, ...) pointing at a version
//	.takes/requests/<cut>   an edit request: a cut waiting to be approved
//	.takes/tmp/             files being written, until they are moved into place
//
// Objects are named by the hash of their content and never change, so
// identical content is stored once, however many versions use it. Videos
// are not stored: they are the tool's, and a clip refers to one (media.go).
type Store struct {
	Root string // the project folder, with a trailing slash; source videos live here
	Dir  string // the .takes folder inside it
	// known remembers the hash of every clip loaded or saved in this run, so
	// an unchanged clip is not hashed or looked up on disk again.
	known map[Clip]string
	// versions remembers versions already read, so walking the history
	// reads each one from disk once.
	versions map[string]Version
	// trees remembers clip tables already read, for walks over the history.
	trees map[string]Tree
	// probed remembers what ffprobe said about each file, and sums each
	// file's fingerprint.
	probed map[string]facts
	sums   map[string]string
}

// Open returns the store of the project in root. Nothing is read or made
// until it is used; see IsProject and Import.
func Open(root string) Store {
	if !strings.HasSuffix(root, "/") {
		root += "/"
	}
	return at(root, root+takes)
}

// at is the store of the project in root, kept in dir.
func at(root, dir string) Store {
	return Store{root, dir, map[Clip]string{}, map[string]Version{}, map[string]Tree{}, map[string]facts{}, map[string]string{}}
}

// Name is the project's name: its folder.
func (s Store) Name() string { return filepath.Base(s.Root) }

// IsProject says whether Import has been run here.
func (s Store) IsProject() bool {
	_, ok := s.Cut("main")
	return ok
}

// Tree is a stored timeline: clip ID -> hash of that clip. Its own hash
// changes if any clip changes (a Merkle tree, see docs/ALGORITHMS.md), so two
// timelines can be compared without opening the clips that did not change.
type Tree map[string]string

// Version is one saved point in history, like a git commit. Parents link the
// versions into a graph: one parent for an edit, two for a merge.
type Version struct {
	Tree    string   `json:"tree"`
	Parents []string `json:"parents"`
	Author  string   `json:"author"`
	Message string   `json:"message"`
	Time    string   `json:"time"`
	// Renamed lists the clips an editor sent under a new ID that were
	// recognised as clips it already had (see rematch): sent ID -> kept ID.
	// The editor's IDs were changed, so the change is kept and shown.
	Renamed map[string]string `json:"renamed,omitempty"`
	// Settings is the timeline's top-level fields that Takes has no use
	// for, kept as the editor sent them (see attrs.go).
	Settings Attrs `json:"settings,omitempty"`
	// Reverts is, on a version made by Revert, the earlier version whose
	// timeline it brought back. What it undid follows from the graph: the
	// versions behind its parent that are not behind Reverts (see Undone).
	Reverts string `json:"reverts,omitempty"`
}

// Request is an edit request, our pull request: a cut that an agent or
// person has submitted and that waits for the owner to approve it.
type Request struct {
	Cut    string `json:"cut"`
	Title  string `json:"title"`
	Status string `json:"status"` // "open", "merged" or "closed"
}

// must stops the operation when the project cannot be read or written; see
// broken and Recover.
func must(err error) {
	if err != nil {
		panic(broken{err})
	}
}

// ---- Many writers at once ----

// temp makes a file to write in .takes/tmp. It is moved into place when it
// is complete, so a reader never sees half of one, and a command that dies
// leaves its half-written file only there, where sweep finds it.
func (s Store) temp(pattern string) (*os.File, error) {
	if err := os.MkdirAll(s.Dir+"tmp", 0o755); err != nil {
		return nil, err
	}
	return os.CreateTemp(s.Dir+"tmp", pattern)
}

// write puts a file in place in one step.
func (s Store) write(path string, data []byte) {
	f, err := s.temp(filepath.Base(path) + "-*")
	must(err)
	_, err = f.Write(data)
	if err == nil {
		err = f.Close()
	} else {
		f.Close()
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
		must(err)
	}
}

// stale is how old an unfinished file must be before sweep removes it.
// Writing touches a file, so one this old belongs to a command that died.
const stale = 10 * time.Minute

// sweep removes files left half-written by commands that died.
func (s Store) sweep() {
	files, _ := filepath.Glob(s.Dir + "tmp/*")
	for _, f := range files {
		if info, err := os.Stat(f); err == nil && time.Since(info.ModTime()) > stale {
			os.Remove(f)
		}
	}
}

// lock makes the caller the only one changing cuts and requests until the
// returned function is called. Objects need no lock: they never change.
func (s Store) lock() (unlock func(), err error) {
	path := s.Dir + "lock"
	for start := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			f.Close()
			s.sweep()
			return func() { os.Remove(path) }, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, refuse(Damaged, "cannot lock the project: %v", err)
		}
		// A command holds the lock for milliseconds. One that is seconds old
		// was left behind by a command that died, so take it over.
		if info, err := os.Stat(path); err == nil && time.Since(info.ModTime()) > 5*time.Second {
			os.Remove(path)
		}
		if time.Since(start) > 30*time.Second {
			return nil, refuse(Busy, "another takes command has held the project for 30 seconds; try again")
		}
	}
}

// ---- Objects ----

// encode is a value as it is stored, and the hash it is stored under.
// Nothing is escaped for HTML, so the fields an editor sent are stored as
// it sent them.
func encode(v any) (hash string, data []byte) {
	data, err := plainJSON(v)
	must(err)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), data
}

// put stores any value and returns its hash.
func (s Store) put(v any) string {
	hash, data := encode(v)
	path := s.Dir + "objects/" + hash
	if _, err := os.Stat(path); err != nil {
		s.write(path, data)
	}
	return hash
}

// get reads an object, and checks that it still matches its hash.
func (s Store) get(hash string, v any) {
	data, err := os.ReadFile(s.Dir + "objects/" + hash)
	if errors.Is(err, fs.ErrNotExist) {
		panic(broken{refuse(Damaged, "object %.8s is missing from the project; run takes check", hash)})
	}
	must(err)
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != hash {
		panic(broken{refuse(Damaged, "object %.8s does not match its hash; run takes check", hash)})
	}
	must(json.Unmarshal(data, v))
}

// Has says whether a version (or any object) with this hash exists.
func (s Store) Has(hash string) bool {
	_, err := os.Stat(s.Dir + "objects/" + hash)
	return hashForm.MatchString(hash) && err == nil
}

// isVersion says whether hash names a version, not some other object.
func (s Store) isVersion(hash string) bool {
	return s.Has(hash) && s.Version(hash).Tree != ""
}

// Version reads one version. A version that does not exist is a broken
// project, and panics.
func (s Store) Version(hash string) Version {
	v, ok := s.versions[hash]
	if !ok {
		s.get(hash, &v)
		s.versions[hash] = v
	}
	return v
}

// Tree is a version's clip table.
func (s Store) Tree(version string) Tree {
	hash := s.Version(version).Tree
	t, ok := s.trees[hash]
	if !ok {
		s.get(hash, &t)
		s.trees[hash] = t
	}
	return t
}

// clips opens only the named clips of a tree.
func (s Store) clips(t Tree, ids []string) Timeline {
	tl := Timeline{}
	for _, id := range ids {
		if hash, ok := t[id]; ok {
			var c Clip
			s.get(hash, &c)
			s.known[c] = hash
			tl[id] = c
		}
	}
	return tl
}

// Timeline opens every clip of a version.
func (s Store) Timeline(version string) Timeline {
	t := s.Tree(version)
	return s.clips(t, slices.Collect(maps.Keys(t)))
}

// save stores a timeline as a new version and returns the version's hash.
func (s Store) save(tl Timeline, parents []string, author, message string) string {
	return s.commit(tl, Version{Parents: parents, Author: author, Message: message})
}

// commit stores a timeline as the version v describes; it fills in the
// tree and the time.
func (s Store) commit(tl Timeline, v Version) string {
	t := Tree{}
	for id, c := range tl {
		hash, ok := s.known[c]
		if !ok { // only clips that are new or changed are hashed and written
			hash = s.put(c)
			s.known[c] = hash
		}
		t[id] = hash
	}
	v.Tree, v.Time = s.put(t), time.Now().Format(time.RFC3339Nano)
	return s.put(v)
}

// treeHash is the hash the timeline's clip table would be saved under. It
// writes nothing, so a timeline can be compared before it is kept.
func (s Store) treeHash(tl Timeline) string {
	t := Tree{}
	for id, c := range tl {
		hash, ok := s.known[c]
		if !ok {
			hash, _ = encode(c)
		}
		t[id] = hash
	}
	hash, _ := encode(t)
	return hash
}

// Changed returns the IDs whose clip hash differs between two trees: clips
// that were added, removed or edited. Nothing is opened to find this out.
func Changed(a, b Tree) []string {
	var ids []string
	for id, hash := range a {
		if b[id] != hash {
			ids = append(ids, id)
		}
	}
	for id := range b {
		if _, ok := a[id]; !ok {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}
