package engine

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Media is the tool's. A clip names its video by src: the tool's media ID,
// a URL, or a file path. Takes stores src as it is and copies nothing.
// When src is a file it can open (a path, absolute or from the project
// folder), it asks ffprobe for the file's length and whether it has
// pictures, to check the clip and to tell video from audio. Anything else
// it cannot open, and it relies on what the timeline says. The engine never
// produces video.

// facts are what ffprobe says about a file.
type facts struct {
	seconds float64 // its length
	picture bool    // it has a picture stream that is not a cover image
	rate    Rate    // the frame rate of its picture, if it has one
}

// probeFile asks ffprobe about a file. Without ffprobe it says so, rather
// than let the file look unreadable.
func probeFile(file string) (facts, error) {
	if _, err := exec.LookPath("ffprobe"); err != nil {
		return facts{}, refuse(NoFFprobe, "ffprobe is not installed; it comes with ffmpeg, and takes needs it to read the videos in the project folder")
	}
	out, err := exec.Command("ffprobe", "-v", "error", "-show_entries",
		"format=duration:stream=codec_type,r_frame_rate:stream_disposition=attached_pic", "-of", "json", file).Output()
	if err != nil {
		return facts{}, err
	}
	var p struct {
		Format  struct{ Duration string }
		Streams []struct {
			CodecType   string `json:"codec_type"`
			RFrameRate  string `json:"r_frame_rate"`
			Disposition struct {
				AttachedPic int `json:"attached_pic"`
			}
		}
	}
	if err := json.Unmarshal(out, &p); err != nil {
		return facts{}, err
	}
	var f facts
	f.seconds, err = strconv.ParseFloat(p.Format.Duration, 64)
	for _, st := range p.Streams {
		if st.CodecType == "video" && st.Disposition.AttachedPic == 0 && !f.picture {
			f.picture = true
			f.rate, _ = ParseRate(st.RFrameRate)
		}
	}
	return f, err
}

// probe is how the engine learns about a file. Tests replace it.
var probe = probeFile

// Duration returns the length in seconds of a video file.
func Duration(file string) (float64, error) {
	f, err := probe(file)
	return f.seconds, err
}

// CheckSrc refuses a src that names a file outside the project folder: an
// absolute path, a path that climbs out with "..", or one that leads out
// through a symbolic link. Takes reads the files a timeline names, and the
// review server sends them to browsers, so a timeline must not be able to
// name any other file on the machine. A URL or a media ID is not a path and
// is never opened.
func (s Store) CheckSrc(src string) error {
	_, _, err := s.local(src)
	return err
}

// local is where src is, when it is a file inside the project folder. ok is
// false for a URL, a media ID, or a path where there is no file.
func (s Store) local(src string) (path string, ok bool, err error) {
	if src == "" || strings.Contains(src, "://") {
		return "", false, nil
	}
	clean := filepath.Clean(filepath.FromSlash(src))
	if filepath.IsAbs(clean) || strings.HasPrefix(src, "/") || strings.HasPrefix(src, `\`) || filepath.VolumeName(clean) != "" {
		return "", false, refuse(Invalid, "src %q is an absolute path; name a file inside the project folder, from it", src)
	}
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", false, refuse(Invalid, "src %q leads outside the project folder", src)
	}
	if first, _, _ := strings.Cut(filepath.ToSlash(clean), "/"); first == strings.TrimSuffix(takes, "/") {
		return "", false, refuse(Invalid, "src %q is inside .takes, which is not media", src)
	}
	path = filepath.Join(s.Root, clean)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", false, nil // not a file here: the tool's reference
	}
	real, err := filepath.EvalSymlinks(path)
	root, rerr := filepath.EvalSymlinks(s.Root)
	if err != nil || rerr != nil {
		return "", false, refuse(Invalid, "src %q cannot be followed to a file", src)
	}
	if rel, err := filepath.Rel(root, real); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false, refuse(Invalid, "src %q is a link that leads outside the project folder", src)
	}
	return real, true, nil
}

// File is where src is on this machine, if it is a file takes may open: one
// inside the project folder (see CheckSrc). A URL or a media ID is not.
func (s Store) File(src string) (string, bool) {
	path, ok, err := s.local(src)
	return path, ok && err == nil
}

// sum is a fingerprint of a file's content: its size and the hash of its
// first, middle and last megabyte. It is quick on any size of file and
// changes when the file is replaced by another video, which is what it is
// for; it is not proof against a change made to look the same.
func sum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	const part = 1 << 20
	h := sha256.New()
	size := info.Size()
	for _, at := range []int64{0, max(0, size/2-part/2), max(0, size-part)} {
		if _, err := io.Copy(h, io.NewSectionReader(f, at, part)); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%d:%x", size, h.Sum(nil)[:16]), nil
}

// fileSum is the fingerprint of src, if it is a file here; each file is
// read once per command.
func (s Store) fileSum(src string) string {
	if v, ok := s.sums[src]; ok {
		return v
	}
	var v string
	if path, ok := s.File(src); ok {
		v, _ = sum(path)
	}
	s.sums[src] = v
	return v
}

// facts is what ffprobe says about src, if it is a file; each file is asked
// about once.
func (s Store) facts(src string) (facts, bool) {
	if f, ok := s.probed[src]; ok {
		return f, f.seconds > 0
	}
	file, ok := s.File(src)
	var f facts
	if ok {
		var err error
		if f, err = probe(file); CodeOf(err) == NoFFprobe {
			panic(broken{err})
		}
	}
	s.probed[src] = f
	return f, f.seconds > 0
}

// looksLikeMissingFile says src reads as a file name (a path with an
// extension, not a URL) but there is no such file, which is most often a
// typo, not a media ID.
func (s Store) looksLikeMissingFile(src string) bool {
	_, ok := s.File(src)
	return !ok && !strings.Contains(src, "://") && filepath.Ext(src) != ""
}
