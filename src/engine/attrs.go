package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

// Everything an editor sends that Takes has no field for is kept, exactly as
// sent, and comes back on checkout: a clip's other fields (its color, a
// transition, an effect's settings) as the clip's Attrs, and the timeline's
// other top-level fields (frame rate, size, anything) as the version's
// Settings. They are versioned, compared and merged one field at a time,
// like a clip's start and end. Takes never reads what they mean.

// Attrs is a set of fields kept as an editor sent them: a JSON object,
// written compactly with its keys in order, so the same fields always read
// the same and compare equal. "" is no fields. Each value is kept as sent,
// down to the order of keys inside it and how its numbers are written.
type Attrs string

// makeAttrs writes fields as Attrs.
func makeAttrs(fields map[string]json.RawMessage) (Attrs, error) {
	if len(fields) == 0 {
		return "", nil
	}
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, key := range slices.Sorted(maps.Keys(fields)) {
		if i > 0 {
			buf.WriteByte(',')
		}
		buf.Write(quote(key))
		buf.WriteByte(':')
		if err := json.Compact(&buf, fields[key]); err != nil {
			return "", fmt.Errorf("field %s: %v", key, err)
		}
	}
	buf.WriteByte('}')
	return Attrs(buf.String()), nil
}

// Fields reads Attrs back into its fields.
func (a Attrs) Fields() map[string]json.RawMessage {
	fields := map[string]json.RawMessage{}
	if a != "" {
		json.Unmarshal([]byte(a), &fields)
	}
	return fields
}

func (a Attrs) MarshalJSON() ([]byte, error) {
	if a == "" {
		return []byte("{}"), nil
	}
	return []byte(a), nil
}

// object is a as a JSON object; no fields is {}.
func (a Attrs) object() json.RawMessage {
	if a == "" {
		return json.RawMessage("{}")
	}
	return json.RawMessage(a)
}

func (a *Attrs) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	made, err := makeAttrs(fields)
	*a = made
	return err
}

// unknown is the fields of the JSON object data that are not one of known.
// Takes' own field names are lowercase. A field that is one of them in other
// letters ("ID") is refused, not guessed at: Go would read it as the field,
// and keeping it as well would keep it twice.
func unknown(data []byte, known ...string) (Attrs, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return "", err
	}
	for key := range fields {
		for _, k := range known {
			if key == k {
				delete(fields, key)
			} else if strings.EqualFold(key, k) {
				return "", fmt.Errorf("field %q should be %q: takes' own field names are lowercase", key, k)
			}
		}
	}
	return makeAttrs(fields)
}

// withAttrs adds a's fields to the end of the JSON object obj.
func withAttrs(obj []byte, a Attrs) []byte {
	if a == "" {
		return obj
	}
	obj = bytes.TrimRight(obj, "\n")
	if len(obj) > 2 { // not {}
		obj = append(obj[:len(obj)-1], ',')
	} else {
		obj = obj[:1]
	}
	return append(obj, a[1:]...)
}

// plainJSON is json.Marshal without escaping <, > and &: a file name or a
// field comes back as it was sent.
func plainJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	err := enc.Encode(v)
	return bytes.TrimRight(buf.Bytes(), "\n"), err
}

func quote(s string) []byte {
	data, _ := plainJSON(s)
	return data
}

// ---- Merge and compare, one field at a time ----

// object reads a JSON object's fields in the order they were written. ok is
// false for anything that is not an object.
func object(raw json.RawMessage) (keys []string, fields map[string]json.RawMessage, ok bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return nil, nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		return nil, nil, false
	}
	fields = map[string]json.RawMessage{}
	for dec.More() {
		t, err := dec.Token()
		key, isKey := t.(string)
		var v json.RawMessage
		if err != nil || !isKey || dec.Decode(&v) != nil {
			return nil, nil, false
		}
		if _, again := fields[key]; !again {
			keys = append(keys, key)
		}
		fields[key] = v
	}
	return keys, fields, true
}

// writeObject writes fields as a JSON object, in the order of keys.
func writeObject(keys []string, fields map[string]json.RawMessage) json.RawMessage {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, key := range keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		buf.Write(quote(key))
		buf.WriteByte(':')
		buf.Write(fields[key])
	}
	buf.WriteByte('}')
	return buf.Bytes()
}

// orderOf is a's keys, then b's keys a does not have.
func orderOf(a, b []string) []string {
	keys := slices.Clone(a)
	for _, k := range b {
		if !slices.Contains(a, k) {
			keys = append(keys, k)
		}
	}
	return keys
}

// raw is a value as a field, nil when there is none.
func raw(v string) json.RawMessage {
	if v == "" {
		return nil
	}
	return json.RawMessage(v)
}

// value is a field's value for a conflict: nil when the field is not there.
func value(raw json.RawMessage) any {
	if raw == nil {
		return nil
	}
	return raw
}

// shown is a field's value in a sentence: its JSON, or "removed".
func shown(v any) string {
	if v == nil {
		return "removed"
	}
	return shorten(string(v.(json.RawMessage)))
}

// shorten keeps a value short enough to read in a sentence. The whole
// value is still in the data: a conflict's base, ours and theirs.
func shorten(s string) string {
	const most = 60
	if len(s) <= most {
		return s
	}
	cut := most - 20
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return fmt.Sprintf("%s… (%d bytes)", s[:cut], len(s))
}
