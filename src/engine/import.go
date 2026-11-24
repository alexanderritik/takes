package engine

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Import makes a project from one video file: the whole file becomes one
// clip (named name, or "clip1"), version 1 on main. Finding the shots in it is
// not the engine's job: the editor or agent cuts the clip, as an edit like any
// other (docs/ALGORITHMS.md #6). The clip refers to the file by the path given;
// nothing is copied. The project's frame rate is rate, or the video's own if
// rate is zero. It returns version 1.
func (s Store) Import(video, name string, rate Rate) (string, error) {
	if name == "" {
		name = "clip1"
	}
	if !CutName.MatchString(name) {
		return "", refuse(Invalid, "%q is not a clip name: use letters, digits, - and _", name)
	}
	if err := s.CheckSrc(video); err != nil {
		return "", err
	}
	file, ok := s.File(video)
	if !ok {
		return "", refuse(NotFound, "there is no file %s in the project folder", video)
	}
	f, err := probe(file)
	if CodeOf(err) == NoFFprobe {
		return "", err
	}
	if err != nil {
		return "", refuse(Invalid, "ffprobe cannot read %s as a video", video)
	}
	if rate.IsZero() {
		if f.rate.IsZero() {
			return "", refuse(Invalid, "%s has no pictures to take a frame rate from; give the project's rate with -rate", video)
		}
		rate = f.rate
	}
	return s.create(rate, func(s Store) (string, error) { return s.importVideo(video, f, name, rate) })
}

func (s Store) importVideo(video string, f facts, name string, rate Rate) (string, error) {
	kind := "audio"
	if f.picture {
		kind = "video"
	}
	out := rate.Frames(f.seconds)
	if out < 1 {
		return "", refuse(Invalid, "%s is shorter than one frame", video)
	}
	tl := Timeline{name: Clip{ID: name, Track: "main", Kind: kind, Src: video, File: s.fileSum(video), In: 0, Out: out, Pos: keysBetween("", "", 1)[0]}}
	v := s.save(tl, nil, "import", "import "+video)
	s.setCut("main", v)
	return v, nil
}

// ImportTimeline makes a project from a timeline an editor already has: its
// rate becomes the project's, and its clips version 1 on main. This is how a
// tool hands Takes its timeline.
func (s Store) ImportTimeline(snap Snapshot, message string) (string, error) {
	if snap.Rate.IsZero() {
		return "", refuse(Invalid, `the timeline has no rate: say the project's frame rate, like "rate": 25 or "rate": "30000/1001"`)
	}
	return s.create(snap.Rate, func(s Store) (string, error) { return s.importTimeline(snap, message) })
}

func (s Store) importTimeline(snap Snapshot, message string) (string, error) {
	tl, err := s.receive(Timeline{}, snap.Clips)
	if err != nil {
		return "", err
	}
	if message == "" {
		message = "import timeline"
	}
	v := s.commit(tl, Version{Author: "import", Message: message, Settings: snap.Settings})
	s.setCut("main", v)
	return v, nil
}

// create makes the project. build fills a new store in a folder of its own,
// which becomes .takes only once build has succeeded: a refused init leaves
// nothing behind, and one that died leaves a .takes-new-* folder that the
// next init clears away.
func (s Store) create(rate Rate, build func(s Store) (string, error)) (v string, err error) {
	if s.IsProject() {
		return "", refuse(AlreadyExists, "%s is already a project", s.Root)
	}
	if info, err := os.Stat(s.Root); err != nil || !info.IsDir() {
		return "", refuse(NotFound, "there is no folder %s", s.Root)
	}
	left, _ := filepath.Glob(s.Root + ".takes-new-*")
	for _, dir := range left {
		if info, err := os.Stat(dir); err == nil && time.Since(info.ModTime()) > stale {
			os.RemoveAll(dir)
		}
	}
	dir, err := os.MkdirTemp(s.Root, ".takes-new-")
	if err != nil {
		return "", err
	}
	defer func() {
		if dir != "" {
			os.RemoveAll(dir)
		}
	}()
	n := at(s.Root, dir+"/")
	for _, sub := range []string{"objects", "cuts", "requests", "tmp"} {
		if err := os.MkdirAll(n.Dir+sub, 0o755); err != nil {
			return "", err
		}
	}
	n.setProject(rate)
	if v, err = build(n); err != nil {
		return "", err
	}
	// A .takes without a main cut is not a project: an init that failed
	// before init worked this way left it.
	final := strings.TrimSuffix(s.Dir, "/")
	if _, err := os.Stat(final); err == nil && !s.IsProject() {
		os.RemoveAll(final)
	}
	if err := os.Rename(dir, final); err != nil {
		if s.IsProject() {
			return "", refuse(AlreadyExists, "%s is already a project", s.Root)
		}
		return "", err
	}
	dir = ""
	return v, nil
}
