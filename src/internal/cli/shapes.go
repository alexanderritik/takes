package cli

import "takes/engine"

// The shapes --json prints. They are the command line's contract
// with programs, documented in CLI.md: a field is never renamed or removed,
// only added. Times are frames at the project's rate; versions are full
// hashes.

// timelineDoc is a cut's timeline (show, init). Its clips are the same as
// checkout's.
type timelineDoc struct {
	Cut     string            `json:"cut"`
	Version string            `json:"version"`
	Rate    engine.Rate       `json:"rate"`
	Clips   []engine.SnapClip `json:"clips"`
	Tracks  []string          `json:"tracks"`
	Length  int64             `json:"length"` // frames
	// Settings is the timeline's other top-level fields, as the editor sent
	// them; left out when there are none.
	Settings engine.Attrs `json:"settings,omitempty"`
}

// changesDoc is what changed between two versions: how many clips differ,
// of how many, and each change in words.
type changesDoc struct {
	Changed int      `json:"changed"`
	Total   int      `json:"total"`
	Lines   []string `json:"lines"`
}

type submitDoc struct {
	Cut     string     `json:"cut"`
	Version string     `json:"version"`
	Base    string     `json:"base"`
	Title   string     `json:"title"`
	Changes changesDoc `json:"changes"`
	// SuggestedFrom is new clips that look like a clip the edit no longer
	// has: sent ID -> that clip. Takes did not rename them.
	SuggestedFrom map[string]string `json:"suggested_from"`
}

type revertDoc struct {
	Cut       string     `json:"cut"`
	Version   string     `json:"version"`
	RevertsTo string     `json:"reverts_to"`
	Message   string     `json:"message"`
	Changes   changesDoc `json:"changes"`
}

type requestDoc struct {
	Cut       string            `json:"cut"`
	Title     string            `json:"title"`
	Status    string            `json:"status"` // open, merged or closed
	Version   string            `json:"version"`
	CanMerge  bool              `json:"can_merge"` // open, and no conflict with main
	Conflicts []engine.Conflict `json:"conflicts"`
}

type requestsDoc struct {
	Requests []requestDoc `json:"requests"`
}

type reviewDoc struct {
	requestDoc
	Base             string     `json:"base"`
	Main             string     `json:"main"`
	Changes          changesDoc `json:"changes"`
	LengthNow        int64      `json:"length_now"`         // frames
	LengthIfApproved *int64     `json:"length_if_approved"` // null if it cannot be approved now
	// Undone is the request's own edits a revert took off main, which
	// approving will not bring back.
	Undone []engine.Undone `json:"undone"`
}

type approveDoc struct {
	Cut     string `json:"cut"`
	Version string `json:"version"` // what main points at now
	Base    string `json:"base"`    // the common ancestor merged from
	Merged  bool   `json:"merged"`  // false if main only moved forward to the request
	// Undone is the request's own edits a revert took off main, which
	// approving did not bring back.
	Undone []engine.Undone `json:"undone"`
}

type versionDoc struct {
	Hash    string   `json:"hash"`
	Parents []string `json:"parents"`
	Author  string   `json:"author"`
	Message string   `json:"message"`
	Time    string   `json:"time"`
	Cuts    []string `json:"cuts"` // the cuts pointing at it
}

type logDoc struct {
	Versions []versionDoc `json:"versions"`
}

type blameClip struct {
	Clip    string `json:"clip"`
	Track   string `json:"track"`
	In      int64  `json:"in"`
	Out     int64  `json:"out"`
	Version string `json:"version"`
	Author  string `json:"author"`
	Message string `json:"message"`
	Time    string `json:"time"`
}

type blameDoc struct {
	Cut     string      `json:"cut"`
	Version string      `json:"version"`
	Clips   []blameClip `json:"clips"`
}

type changeDoc struct {
	Version string   `json:"version"`
	Author  string   `json:"author"`
	Message string   `json:"message"`
	Time    string   `json:"time"`
	What    []string `json:"what"`
	Via     string   `json:"via,omitempty"` // the version that brought it into the cut, if it was made on another cut
}

// atDoc is the moment history was asked about, when it was asked by time.
type atDoc struct {
	Frame  int64 `json:"frame"`  // of the cut
	Source int64 `json:"source"` // the frame of the clip's video on screen then
}

type historyDoc struct {
	Cut     string      `json:"cut"`
	Clip    string      `json:"clip"`
	At      *atDoc      `json:"at,omitempty"`
	Changes []changeDoc `json:"changes"`
}

type ref struct {
	Cut     string `json:"cut"`
	Version string `json:"version"`
}

type diffDoc struct {
	From    ref        `json:"from"`
	To      ref        `json:"to"`
	Changes changesDoc `json:"changes"`
}

type aboutDoc struct {
	Version string `json:"version"`
	Format  int    `json:"format"`
}

type updateDoc struct {
	Cut     string `json:"cut"`
	Version string `json:"version"` // what the cut points at now
	Base    string `json:"base"`    // the common ancestor merged from
	Merged  bool   `json:"merged"`  // false if the cut only moved forward to main
}

type closeDoc struct {
	Cut    string `json:"cut"`
	Status string `json:"status"`
}

type checkDoc struct {
	OK       bool             `json:"ok"`
	Objects  int              `json:"objects"`
	Problems []engine.Problem `json:"problems"`
	// Unverified is the videos takes cannot check (see engine.Report).
	Unverified []string `json:"unverified"`
}

type wholeDoc struct {
	Fields []string `json:"fields"` // fields that merge as one value
}
