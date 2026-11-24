package engine

import "slices"

// rematch guesses which new clips are base clips the editor renamed. Some
// editors keep a clip's ID when they save, split or move it, but trimming its
// start keeps what is left under a new ID, so the clip would look deleted and
// a stranger added. A base clip whose ID is gone is matched to the first new
// clip, on the same track, that plays part of the same stretch of the same
// video. It renames clips in place and returns what it renamed, sent ID ->
// kept ID. See docs/ALGORITHMS.md 11.
//
// It is only a guess: a clip deleted and a different piece of the same
// stretch added back looks the same, and renaming it would put the other
// side's edits of the deleted clip on it. So submit never applies it; the
// editor says it with "from", and SuggestRenames offers the guess.
func rematch(base Timeline, clips []SnapClip) (renamed map[string]string) {
	present := map[string]bool{}
	for _, c := range clips {
		present[c.ID] = true
	}
	for _, b := range base.Ordered() {
		if present[b.ID] {
			continue
		}
		for i, c := range clips {
			track := c.Track
			if track == "" {
				track = "main"
			}
			if _, old := base[c.ID]; !old && track == b.Track && c.Src == b.Src && c.In >= b.In && c.Out <= b.Out {
				if renamed == nil {
					renamed = map[string]string{}
				}
				renamed[c.ID] = b.ID
				clips[i].ID, present[b.ID] = b.ID, true
				break
			}
		}
	}
	return renamed
}

// follow applies the renames an editor stated with "from": each such clip
// takes back the ID it had in base. It returns them, sent ID -> kept ID.
func follow(base Timeline, clips []SnapClip) (map[string]string, error) {
	sent := map[string]bool{}
	for _, c := range clips {
		sent[c.ID] = true
	}
	var renamed map[string]string
	claimed := map[string]string{}
	for i, c := range clips {
		if c.From == "" || c.From == c.ID {
			clips[i].From = ""
			continue
		}
		switch _, old := base[c.From]; {
		case !old:
			return nil, refuse(Invalid, "clip %s: from %q, but the version it started from has no clip %s", c.ID, c.From, c.From)
		case sent[c.From]:
			return nil, refuse(Invalid, "clip %s says it is %s, but %s is in the timeline too", c.ID, c.From, c.From)
		case claimed[c.From] != "":
			return nil, refuse(Invalid, "clips %s and %s both say they are %s", claimed[c.From], c.ID, c.From)
		}
		if _, old := base[c.ID]; old {
			return nil, refuse(Invalid, "clip %s says it is %s, but %s is a clip of its own", c.ID, c.From, c.ID)
		}
		claimed[c.From] = c.ID
		if renamed == nil {
			renamed = map[string]string{}
		}
		renamed[c.ID] = c.From
		clips[i].ID, clips[i].From = c.From, ""
	}
	return renamed, nil
}

// SuggestRenames is what rematch would guess for an edited timeline, after
// the renames it states with "from": sent ID -> the base clip it looks like.
// Nothing is changed. Submit shows it, so the editor can send "from" if the
// guess is right.
func (s Store) SuggestRenames(snap Snapshot) map[string]string {
	out := map[string]string{}
	if !s.isVersion(snap.Base) {
		return out
	}
	base := s.Timeline(snap.Base)
	clips := slices.Clone(snap.Clips)
	if _, err := follow(base, clips); err != nil {
		return out
	}
	for sent, kept := range rematch(base, clips) {
		out[sent] = kept
	}
	return out
}
