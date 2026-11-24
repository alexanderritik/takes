package engine

import (
	"cmp"
	"maps"
	"slices"
)

// Clip plays Src from frame In to frame Out. ID never changes, so the same
// clip can be recognised in every version even after it is trimmed or moved.
// Every time is a whole number of frames at the project's rate.
//
// Src is the tool's name for the video: its media ID, a URL or a path. Media
// is the tool's fingerprint of it, if it sends one, and Duration its length
// in frames, if it says; both are kept as sent. Takes stores no video.
//
// Track is the row the clip sits on. Clips on one track play one after
// another; different tracks play at the same time, stacked. Kind says how the
// track is used ("video" or "audio") and Layer is its stacking order, higher
// on top. The engine versions many tracks, but still edits nothing itself.
//
// Pos is the clip's sort key within its track (fractional indexing, see
// docs/ALGORITHMS.md). Clips on a track play in order of Pos. A moved or new clip
// gets a key between its new neighbours and no other clip is touched, so
// position is just one more property that merges like In and Out. Order is
// kept relative, not as an absolute time, so that trimming one clip never
// looks like a move of the clips after it.
type Clip struct {
	ID       string `json:"id"`
	Track    string `json:"track"`
	Kind     string `json:"kind"`
	Layer    int    `json:"layer"`
	Src      string `json:"src"`
	Media    string `json:"media,omitempty"`
	Duration int64  `json:"duration,omitempty"`
	// File is the fingerprint of Src when it is a file in the project
	// folder, taken by Takes itself (media.go), so that a file swapped for
	// another under the same name is a change. Editors never see it.
	File string `json:"file,omitempty"`
	In   int64  `json:"in"`
	Out  int64  `json:"out"`
	Pos  Key    `json:"pos"`
	// Volume multiplies the clip's sound: none set plays as recorded, 0 is
	// silent (see Gain). Muted silences it too, without losing the volume.
	Volume Gain `json:"volume,omitzero"`
	Muted  bool `json:"muted,omitempty"`
	// Gap is empty frames before the clip on its track. Clips on a track
	// otherwise abut in Pos order. A gap on the first clip is where the track
	// begins (e.g. music that starts at 0:10); a gap later is a pause in the
	// middle of the track. Editors send start times instead; receive turns
	// them into gaps, so that trimming one clip, which moves the start of
	// every clip after it, changes nothing about those clips.
	Gap int64 `json:"gap,omitempty"`
	// Sync names a group of clips that must keep their start times relative
	// to each other, such as a shot and the music cut to it. A merge that
	// would move them apart is a conflict (see syncConflicts).
	Sync string `json:"sync,omitempty"`
	// Attrs is every other field the editor sent for the clip, kept as sent
	// (see attrs.go).
	Attrs Attrs `json:"attrs,omitempty"`
}

// Timeline is the whole edit: the clips by ID. Order comes from Track and Pos.
type Timeline map[string]Clip

// Ordered returns the clips grouped by track, each track in playing order.
func (tl Timeline) Ordered() []Clip {
	clips := slices.Collect(maps.Values(tl))
	slices.SortFunc(clips, func(a, b Clip) int {
		return cmp.Or(cmp.Compare(a.Track, b.Track), cmp.Compare(a.Pos, b.Pos), cmp.Compare(a.ID, b.ID))
	})
	return clips
}

// byTrack returns every track's clips in playing order, and the tracks in
// a stable order.
func (tl Timeline) byTrack() (tracks []string, clips map[string][]Clip) {
	clips = map[string][]Clip{}
	for _, c := range tl.Ordered() {
		if _, ok := clips[c.Track]; !ok {
			tracks = append(tracks, c.Track)
		}
		clips[c.Track] = append(clips[c.Track], c)
	}
	return tracks, clips
}

// trackOf returns one track's clips in playing order.
func (tl Timeline) trackOf(track string) []Clip {
	_, clips := tl.byTrack()
	return clips[track]
}

// Tracks lists the track names that have clips, in a stable order.
func (tl Timeline) Tracks() []string {
	tracks, _ := tl.byTrack()
	return tracks
}

// Length is how long the finished video is, in frames: the longest track
// wins, because tracks play at the same time. A track is as long as its
// clips and the gaps between them.
func (tl Timeline) Length() (total int64) {
	per := map[string]int64{}
	for _, c := range tl {
		per[c.Track] += c.Gap + c.Out - c.In
	}
	for _, t := range per {
		total = max(total, t)
	}
	return total
}

// Starts gives each clip's first frame on the timeline. Clips on a track
// abut in Pos order, after any gap; tracks all begin at frame 0.
func (tl Timeline) Starts() map[string]int64 {
	out := map[string]int64{}
	_, clips := tl.byTrack()
	for _, track := range clips {
		var at int64
		for _, c := range track {
			at += c.Gap
			out[c.ID] = at
			at += c.Out - c.In
		}
	}
	return out
}

// places describes every clip's place in words, track by track.
func (tl Timeline) places() map[string]string {
	out := map[string]string{}
	tracks, clips := tl.byTrack()
	for _, track := range tracks {
		for i, c := range clips[track] {
			switch {
			case i == 0 && track == "main":
				out[c.ID] = "at the start"
			case i == 0:
				out[c.ID] = "at the start of " + track
			default:
				out[c.ID] = "after " + clips[track][i-1].ID
			}
		}
	}
	return out
}

// At finds the clip playing at a frame of the timeline, and the frame of its
// source that is on screen then. It looks at the main track, or the first
// track if there is no main.
func (tl Timeline) At(frame int64) (c Clip, source int64, ok bool) {
	tracks, clips := tl.byTrack()
	if frame < 0 || len(tracks) == 0 {
		return Clip{}, 0, false
	}
	track := tracks[0]
	if _, ok := clips["main"]; ok {
		track = "main"
	}
	var start int64
	for _, c := range clips[track] {
		start += c.Gap
		if frame >= start && frame < start+c.Out-c.In {
			return c, c.In + (frame - start), true
		}
		start += c.Out - c.In
	}
	return Clip{}, 0, false
}
