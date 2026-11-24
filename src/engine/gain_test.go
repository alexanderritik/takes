package engine

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// TestGainJSON: none is left out, 0 is written (silent), others as numbers.
func TestGainJSON(t *testing.T) {
	if _, data := encode(Clip{ID: "a"}); strings.Contains(string(data), "volume") {
		t.Errorf("no volume encodes as %s, want it left out", data)
	}
	for _, tc := range []struct {
		g    Gain
		want string
	}{{Vol(0), `"volume":0`}, {Vol(0.4), `"volume":0.4`}} {
		if _, data := encode(Clip{ID: "a", Volume: tc.g}); !strings.Contains(string(data), tc.want) {
			t.Errorf("%v encodes as %s, want %s", tc.g, data, tc.want)
		}
	}
}

// TestOtherFormatRefused: a project of another format is refused, not guessed at.
func TestOtherFormatRefused(t *testing.T) {
	s := project(t)
	for _, f := range []int{Format - 1, Format + 1} {
		must(os.WriteFile(s.Dir+"project.json", []byte(fmt.Sprintf(`{"format":%d,"rate":"1"}`, f)), 0o644))
		if err := s.CheckFormat(); CodeOf(err) != OldFormat {
			t.Errorf("format %d: %v, want old_format", f, err)
		}
	}
}
