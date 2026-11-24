package engine

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// ---- Compare ----

// diff describes how the given clips changed from old to new, in editor
// language. The caller passes only the IDs whose hashes differ, so unchanged
// clips are never looked at.
func (s Store) diff(old, new Timeline, ids []string, isOld func(id string) bool) []string {
	var changes []string
	place := new.places()

	// A clip that was cut into parts is described as one change, by range.
	order := new.Ordered()
	cut := map[string]bool{}
	for _, id := range ids {
		was, ok := old[id]
		if !ok {
			continue
		}
		if idx := fragments(was, order, isOld); len(idx) > 1 {
			var parts []Clip
			for _, i := range idx {
				parts = append(parts, order[i])
				cut[order[i].ID] = true
			}
			changes = append(changes, describeSplit(was, parts))
		}
	}

	for _, id := range ids {
		if cut[id] {
			continue
		}
		was, inOld := old[id]
		now, inNew := new[id]
		switch {
		case !inNew:
			changes = append(changes, fmt.Sprintf("clip %s removed", id))
		case !inOld:
			changes = append(changes, fmt.Sprintf("clip %s added %s (%s, frames %d-%d)", id, place[id], now.Src, now.In, now.Out))
		default:
			switch {
			case now.Src != was.Src:
				changes = append(changes, fmt.Sprintf("clip %s video replaced: %s -> %s", id, was.Src, now.Src))
			case now.Media != was.Media:
				changes = append(changes, fmt.Sprintf("clip %s video %s replaced by another version of it (media %s -> %s)", id, now.Src, shorten(was.Media), shorten(now.Media)))
			case now.File != was.File && was.File == "":
				changes = append(changes, fmt.Sprintf("clip %s video %s is now a file in the project folder", id, now.Src))
			case now.File != was.File && now.File == "":
				changes = append(changes, fmt.Sprintf("clip %s video %s is no longer a file in the project folder", id, now.Src))
			case now.File != was.File:
				changes = append(changes, fmt.Sprintf("clip %s video %s was replaced on disk by a different file", id, now.Src))
			}
			if now.Duration != was.Duration {
				changes = append(changes, fmt.Sprintf("clip %s video length %d -> %d frames", id, was.Duration, now.Duration))
			}
			if now.In != was.In {
				changes = append(changes, fmt.Sprintf("clip %s in point %d -> %d", id, was.In, now.In))
			}
			if now.Out != was.Out {
				changes = append(changes, fmt.Sprintf("clip %s out point %d -> %d", id, was.Out, now.Out))
			}
			if now.Track != was.Track {
				changes = append(changes, fmt.Sprintf("clip %s moved to the %s track", id, now.Track))
			} else if now.Pos != was.Pos {
				changes = append(changes, fmt.Sprintf("clip %s moved, now plays %s", id, place[id]))
			}
			if now.Kind != was.Kind {
				changes = append(changes, fmt.Sprintf("clip %s kind %s -> %s", id, was.Kind, now.Kind))
			}
			if now.Gap != was.Gap {
				changes = append(changes, fmt.Sprintf("clip %s space before it %d -> %d frames", id, was.Gap, now.Gap))
			}
			if now.Layer != was.Layer {
				changes = append(changes, fmt.Sprintf("clip %s layer %d -> %d", id, was.Layer, now.Layer))
			}
			if now.Volume != was.Volume {
				changes = append(changes, fmt.Sprintf("clip %s volume %s -> %s", id, was.Volume, now.Volume))
			}
			if now.Muted != was.Muted {
				if now.Muted {
					changes = append(changes, fmt.Sprintf("clip %s muted", id))
				} else {
					changes = append(changes, fmt.Sprintf("clip %s unmuted", id))
				}
			}
			if now.Sync != was.Sync {
				switch {
				case now.Sync == "":
					changes = append(changes, fmt.Sprintf("clip %s no longer kept in sync with %s", id, was.Sync))
				default:
					changes = append(changes, fmt.Sprintf("clip %s kept in sync with %s", id, now.Sync))
				}
			}
			changes = append(changes, attrChanges("clip "+id, was.Attrs, now.Attrs)...)
		}
	}
	return changes
}

// Changes describes what changed between two versions, and how many of the
// clips differ. It checks hashes first and opens only the clips that differ.
func (s Store) Changes(from, to string) (lines []string, differ, total int) {
	if s.Version(from).Tree == s.Version(to).Tree && s.Version(from).Settings == s.Version(to).Settings {
		return nil, 0, 0
	}
	a, b := s.Tree(from), s.Tree(to)
	ids := Changed(a, b)
	all := map[string]bool{}
	for id := range a {
		all[id] = true
	}
	for id := range b {
		all[id] = true
	}
	// The new timeline is opened in full only to describe positions in words.
	isOld := func(id string) bool { _, ok := a[id]; return ok }
	lines = append(s.renames(from, to, b), attrChanges("project", s.Version(from).Settings, s.Version(to).Settings)...)
	return append(lines, s.diff(s.clips(a, ids), s.Timeline(to), ids, isOld)...), len(ids), len(all)
}

// renames describes the clips that were recognised under an ID the editor
// did not send, in the versions from from to to, and still are in tree.
func (s Store) renames(from, to string, tree Tree) []string {
	var lines []string
	before := s.Ancestors(from)
	for v := to; ; {
		if _, done := before[v]; done {
			return lines
		}
		ver := s.Version(v)
		for _, sent := range slices.Sorted(maps.Keys(ver.Renamed)) {
			if kept := ver.Renamed[sent]; tree[kept] != "" {
				lines = append(lines, fmt.Sprintf("clip %s came back as %s and was kept as %s: it plays part of the same footage", kept, sent, kept))
			}
		}
		if len(ver.Parents) == 0 {
			return lines
		}
		v = ver.Parents[0]
	}
}

// attrChanges describes, for people, how fields changed. subject is what
// they belong to: "clip a" or "project". An object that changed is
// described field by field ("clip a fx.speed 1 -> 2").
func attrChanges(subject string, was, now Attrs) []string {
	if was == now {
		return nil
	}
	var lines []string
	var walk func(path string, before, after json.RawMessage)
	walk = func(path string, before, after json.RawMessage) {
		bk, bf, beforeObj := object(before)
		ak, af, afterObj := object(after)
		switch {
		case string(before) == string(after):
		case beforeObj && afterObj:
			for _, key := range orderOf(bk, ak) {
				walk(join(path, key), bf[key], af[key])
			}
		case after == nil:
			lines = append(lines, fmt.Sprintf("%s %s removed (was %s)", subject, path, shorten(string(before))))
		case before == nil:
			lines = append(lines, fmt.Sprintf("%s %s set to %s", subject, path, shorten(string(after))))
		default:
			lines = append(lines, fmt.Sprintf("%s %s %s -> %s", subject, path, shorten(string(before)), shorten(string(after))))
		}
	}
	walk("", was.object(), now.object())
	return lines
}

// describeSplit says in words what was done to clip c, given its parts.
func describeSplit(c Clip, parts []Clip) string {
	var names, removed []string
	at := c.In
	for _, p := range parts {
		names = append(names, p.ID)
		if p.In > at {
			removed = append(removed, span{at, p.In}.String())
		}
		at = p.Out
	}
	if at < c.Out {
		removed = append(removed, span{at, c.Out}.String())
	}
	what := "nothing removed"
	if len(removed) > 0 {
		what = "removed " + strings.Join(removed, ", ")
	}
	return fmt.Sprintf("clip %s cut into %d parts (%s), %s", c.ID, len(parts), strings.Join(names, ", "), what)
}
