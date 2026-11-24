package engine

import (
	"encoding/json"
	"errors"
	"reflect"
)

// ---- The boundary: what editors and agents exchange with the engine ----

// Snapshot is a whole timeline as an editor sees it: the clips in playing
// order. The engine hands one out on checkout and receives one on submit.
// It carries no sort keys, because editors do not know about them.
type Snapshot struct {
	Base  string     `json:"base"` // the version this edit started from
	Rate  Rate       `json:"rate"` // the project's frame rate
	Clips []SnapClip `json:"clips"`
	// Settings is every other top-level field, kept as sent and written
	// back beside base, rate and clips.
	Settings Attrs `json:"-"`
}

// SnapClip is a clip as an editor sees it. Start is its first frame on the
// timeline; checkout always gives it, and an editor may leave it out to keep
// a clip where it follows the clip before it.
type SnapClip struct {
	ID       string `json:"id"`
	Track    string `json:"track"`
	Kind     string `json:"kind"`
	Layer    int    `json:"layer"`
	Src      string `json:"src"`
	Media    string `json:"media,omitempty"`
	Duration int64  `json:"duration,omitempty"`
	Start    *int64 `json:"start,omitempty"`
	In       int64  `json:"in"`
	Out      int64  `json:"out"`
	Volume   Gain   `json:"volume,omitzero"`
	Muted    bool   `json:"muted,omitempty"`
	// From is, on submit, the ID this clip had in the version the edit
	// started from, when the editor gave it a new one (some editors do when
	// a clip's start is trimmed). Takes keeps the old ID, so the clip is
	// still recognised. Takes never guesses it; see SuggestRenames.
	From string `json:"from,omitempty"`
	Sync string `json:"sync,omitempty"`
	// Attrs is every other field, kept as sent and written back beside these.
	Attrs Attrs  `json:"-"`
	gap   int64  // worked out from Start by receive
	file  string // the fingerprint of Src, taken by receive
}

// Snapshot turns a timeline into what an editor sees.
func (tl Timeline) Snapshot(base string, rate Rate) Snapshot {
	s := Snapshot{Base: base, Rate: rate, Clips: []SnapClip{}}
	starts := tl.Starts()
	for _, c := range tl.Ordered() {
		start := starts[c.ID]
		s.Clips = append(s.Clips, SnapClip{
			ID: c.ID, Track: c.Track, Kind: c.Kind, Layer: c.Layer,
			Src: c.Src, Media: c.Media, Duration: c.Duration, Start: &start, In: c.In, Out: c.Out,
			Volume: c.Volume, Muted: c.Muted, Sync: c.Sync, Attrs: c.Attrs,
		})
	}
	return s
}

// The two shapes an editor sends: a timeline and its clips. Their own
// fields are read as usual; every other field is kept.

func (c *SnapClip) UnmarshalJSON(data []byte) error {
	type plain SnapClip
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	attrs, err := unknown(data, "id", "track", "kind", "layer", "src", "media", "duration", "start", "in", "out", "volume", "muted", "from", "sync")
	if err != nil {
		return err
	}
	p.Attrs = attrs
	*c = SnapClip(p)
	return nil
}

func (c SnapClip) MarshalJSON() ([]byte, error) {
	type plain SnapClip
	data, err := plainJSON(plain(c))
	return withAttrs(data, c.Attrs), err
}

func (s *Snapshot) UnmarshalJSON(data []byte) error {
	type plain Snapshot
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	settings, err := unknown(data, "base", "rate", "clips")
	if err != nil {
		return err
	}
	p.Settings = settings
	*s = Snapshot(p)
	return nil
}

func (s Snapshot) MarshalJSON() ([]byte, error) {
	type plain Snapshot
	data, err := plainJSON(plain(s))
	return withAttrs(data, s.Settings), err
}

// ParseSnapshot reads a timeline sent as JSON, and says what is wrong with
// one that cannot be read in words about the timeline, not about Go.
func ParseSnapshot(data []byte) (Snapshot, error) {
	var snap Snapshot
	err := json.Unmarshal(data, &snap)
	var syntax *json.SyntaxError
	var wrongType *json.UnmarshalTypeError
	switch {
	case err == nil:
		return snap, nil
	case errors.As(err, &syntax):
		return snap, refuse(Invalid, "not a timeline: broken JSON at byte %d: %v", syntax.Offset, syntax)
	case errors.As(err, &wrongType) && wrongType.Field == "":
		return snap, refuse(Invalid, `not a timeline: expected an object like {"rate": 25, "clips": [...]}, got %s`, wrongType.Value)
	case errors.As(err, &wrongType):
		return snap, refuse(Invalid, "not a timeline: %s must be %s, not %s", wrongType.Field, kindOfValue(wrongType.Type), wrongType.Value)
	}
	return snap, refuse(Invalid, "not a timeline: %v", err)
}

// kindOfValue says, for people, what a field of type t must hold.
func kindOfValue(t reflect.Type) string {
	switch t.Kind() {
	case reflect.Int, reflect.Int64:
		return "a whole number (times are frames)"
	case reflect.Float64:
		return "a number"
	case reflect.String:
		return "text"
	case reflect.Bool:
		return "true or false"
	case reflect.Slice:
		return "a list"
	case reflect.Map, reflect.Struct:
		return "an object"
	case reflect.Pointer:
		return kindOfValue(t.Elem())
	}
	return "something else"
}
