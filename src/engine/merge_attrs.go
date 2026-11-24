package engine

import "encoding/json"

// mergeValue is the three-way rule for one field's value. When both sides
// changed an object, its fields are merged one by one, all the way down, so
// two sides changing fx.a and fx.b are both kept. A field both changed
// differently is passed to clash by its path ("fx.a"), with nil for a side
// that removed it, and mine's value is kept.
func mergeValue(path string, base, mine, theirs json.RawMessage, whole map[string]bool, clash func(path string, base, ours, theirs any)) json.RawMessage {
	if v, ok := pick(string(base), string(mine), string(theirs)); ok {
		return raw(v)
	}
	if whole[path] { // one value: not merged key by key
		clash(path, value(base), value(mine), value(theirs))
		return mine
	}
	mk, mf, mineObj := object(mine)
	tk, tf, theirsObj := object(theirs)
	_, bf, baseObj := object(base)
	if mineObj && theirsObj && (baseObj || base == nil) {
		keys := orderOf(mk, tk)
		out := map[string]json.RawMessage{}
		var kept []string
		for _, key := range keys {
			if v := mergeValue(join(path, key), bf[key], mf[key], tf[key], whole, clash); v != nil {
				out[key] = v
				kept = append(kept, key)
			}
		}
		return writeObject(kept, out)
	}
	clash(path, value(base), value(mine), value(theirs))
	return mine
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// mergeAttrs merges three sets of fields with mergeValue. The fields named
// in whole merge as one value.
func mergeAttrs(base, mine, theirs Attrs, whole map[string]bool, clash func(path string, base, ours, theirs any)) Attrs {
	if v, ok := pick(base, mine, theirs); ok {
		return v
	}
	merged := mergeValue("", base.object(), mine.object(), theirs.object(), whole, clash)
	_, fields, _ := object(merged)
	out, _ := makeAttrs(fields) // every value came from valid Attrs
	return out
}
