package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Rate is the project's frame rate, as a fraction so that rates like
// 30000/1001 (29.97) are exact. Every time in a timeline is a whole number
// of frames at this rate.
type Rate struct{ Num, Den int64 }

// ParseRate reads a rate written as "25" or "30000/1001".
func ParseRate(s string) (Rate, error) {
	num, den, frac := strings.Cut(strings.TrimSpace(s), "/")
	if !frac {
		den = "1"
	}
	n, err1 := strconv.ParseInt(num, 10, 64)
	d, err2 := strconv.ParseInt(den, 10, 64)
	if err1 != nil || err2 != nil || n <= 0 || d <= 0 {
		return Rate{}, fmt.Errorf("%q is not a frame rate: write it as frames per second, like 25, or as a fraction, like 30000/1001", s)
	}
	g := gcd(n, d)
	n, d = n/g, d/g
	switch {
	case d > 1_000_000:
		return Rate{}, fmt.Errorf("%q is not a frame rate takes can work in: write it with a smaller fraction, like 30000/1001", s)
	case n < d:
		return Rate{}, fmt.Errorf("%q is less than one frame a second; takes works between 1 and 1000", s)
	case n > 1000*d:
		return Rate{}, fmt.Errorf("%q is more than 1000 frames a second; takes works between 1 and 1000", s)
	}
	return Rate{n, d}, nil
}

func gcd(a, b int64) int64 {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

func (r Rate) String() string {
	if r.Den == 1 {
		return strconv.FormatInt(r.Num, 10)
	}
	return fmt.Sprintf("%d/%d", r.Num, r.Den)
}

// IsZero says the rate was not given.
func (r Rate) IsZero() bool { return r.Num == 0 }

// Frames is the number of whole frames nearest to a time in seconds.
func (r Rate) Frames(seconds float64) int64 {
	return int64(math.Round(seconds * float64(r.Num) / float64(r.Den)))
}

// Seconds is how long a number of frames lasts.
func (r Rate) Seconds(frames int64) float64 {
	return float64(frames) * float64(r.Den) / float64(r.Num)
}

func (r Rate) MarshalJSON() ([]byte, error) {
	if r.IsZero() {
		return []byte(`""`), nil
	}
	return json.Marshal(r.String())
}

// UnmarshalJSON takes "30000/1001", "25" or 25.
func (r *Rate) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		var n json.Number
		if json.Unmarshal(data, &n) != nil {
			return fmt.Errorf("rate must be a number or a fraction like \"30000/1001\"")
		}
		s = n.String()
	}
	if s == "" {
		*r = Rate{}
		return nil
	}
	parsed, err := ParseRate(s)
	*r = parsed
	return err
}
