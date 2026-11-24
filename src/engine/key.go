package engine

import (
	"math/big"
	"strings"
)

// Key is a clip's sort key within its track (fractional indexing, see
// docs/ALGORITHMS.md 2): the digits of a number between 0 and 1, so "5" is 0.5
// and "25" is 0.25, with no trailing zeros. Keys compare as strings, which
// is the same as comparing the numbers. There is always room for another key
// between two keys: when the digits run out, a longer key fits, so a clip
// can be put between two others any number of times without moving either.
type Key string

// keysBetween returns n keys in order, strictly between lo and hi. "" for
// lo is the start of the track (0), and for hi its end (1). It uses the
// fewest digits that fit, so keys stay short.
func keysBetween(lo, hi Key, n int) []Key {
	if n <= 0 {
		return nil
	}
	for digits := max(len(lo), len(hi), 1); ; digits++ {
		a, b := digitsOf(lo, digits), digitsOf(hi, digits)
		if hi == "" {
			b = new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(digits)), nil)
		}
		step := new(big.Int).Sub(b, a)
		step.Quo(step, big.NewInt(int64(n+1)))
		if step.Sign() == 0 {
			continue // no room at this many digits
		}
		keys := make([]Key, n)
		at := new(big.Int).Set(a)
		for i := range keys {
			at.Add(at, step)
			s := at.String()
			s = strings.Repeat("0", digits-len(s)) + s
			keys[i] = Key(strings.TrimRight(s, "0"))
		}
		return keys
	}
}

// digitsOf is k as a whole number of the given digits: "25" at 4 is 2500.
func digitsOf(k Key, digits int) *big.Int {
	v, _ := new(big.Int).SetString(string(k)+strings.Repeat("0", digits-len(k)), 10)
	if v == nil {
		return new(big.Int)
	}
	return v
}
