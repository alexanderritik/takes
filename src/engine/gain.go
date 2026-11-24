package engine

import (
	"encoding/json"
	"fmt"
	"strconv"
)

// Gain is a clip's volume: a multiplier of its sound, 1 as recorded, 0.5
// half, 0 silent. A clip that never had one set plays as recorded; that is
// the zero Gain, and it is left out of the JSON.
//
// It is a type, not a plain number, so that "none" and 0 (silent) can be
// told apart and a clip still compares with ==.
type Gain struct {
	set bool
	v   float64
}

// Vol is the gain v: 1 as recorded, 0 silent.
func Vol(v float64) Gain { return Gain{true, v} }

// IsSet says the clip has a volume of its own.
func (g Gain) IsSet() bool { return g.set }

// Value is the multiplier the clip plays at: 1 when none was set.
func (g Gain) Value() float64 {
	if !g.set {
		return 1
	}
	return g.v
}

// silent says the clip was set to play at volume 0.
func (g Gain) silent() bool { return g.set && g.v == 0 }

func (g Gain) MarshalJSON() ([]byte, error) {
	if !g.set {
		return []byte("null"), nil
	}
	return json.Marshal(g.v)
}

// UnmarshalJSON takes a number, or null for none.
func (g *Gain) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*g = Gain{}
		return nil
	}
	var v float64
	if err := json.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("volume must be a number: 1 as recorded, 0.5 half, 0 silent")
	}
	*g = Vol(v)
	return nil
}

// String reads a volume for people.
func (g Gain) String() string {
	switch {
	case !g.set:
		return "full"
	case g.v == 0:
		return "silent"
	}
	return strconv.FormatFloat(g.v*100, 'g', -1, 64) + "%"
}
