package cli

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// update rewrites the golden files: go test ./internal/cli -update. Only do
// it for a change to the contract that is meant, and say so in CLI.md.
var update = flag.Bool("update", false, "rewrite testdata/golden from the current output")

// run calls Main the way the shell would and returns what it printed.
func run(t *testing.T, stdin io.Reader, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	var out, errs bytes.Buffer
	code = Main(args, stdin, &out, &errs)
	return code, out.String(), errs.String()
}

// project is an empty folder holding testdata/tiny.mp4, a 6 second video,
// and testdata/tone.m4a, 2 seconds of sound only. The engine asks ffprobe
// about videos, so these tests need it.
func project(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe is not installed")
	}
	dir := t.TempDir()
	for _, name := range []string{"tiny.mp4", "tone.m4a"} {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// normalizer replaces what changes from run to run (version hashes, which
// include the time; times; the temp folder) with stable placeholders. A hash
// keeps its placeholder for the whole scenario, so the golden files still
// show which versions are the same.
type normalizer struct {
	dir    string
	hashes map[string]string
}

var (
	fullHash = regexp.MustCompile(`\b[0-9a-f]{64}\b`)
	timeAt   = regexp.MustCompile(`"time": "[^"]*"`)
)

func (n *normalizer) clean(s string) string {
	s = strings.ReplaceAll(s, n.dir, "<dir>")
	s = fullHash.ReplaceAllStringFunc(s, func(h string) string {
		if _, ok := n.hashes[h]; !ok {
			n.hashes[h] = fmt.Sprintf("<hash-%d>", len(n.hashes)+1)
		}
		return n.hashes[h]
	})
	for h, name := range n.hashes { // messages name versions by their first 8 characters
		s = strings.ReplaceAll(s, h[:8], strings.TrimSuffix(name, ">")+":8>")
	}
	return timeAt.ReplaceAllString(s, `"time": "<time>"`)
}

// golden compares got with testdata/golden/<name>.json.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name+".json")
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/cli -update to create it)", err)
	}
	if got != string(want) {
		t.Errorf("%s: the JSON contract changed.\n--- got\n%s--- want\n%s", name, got, want)
	}
}

// edited is a checked-out timeline with clip a's in point moved to in.
func edited(t *testing.T, checkout string, in int64) string {
	t.Helper()
	return editedClip(t, checkout, 0, in)
}

// editedClip is a checked-out timeline with the i-th clip's in point moved
// to in. It leaves out the start times, as an agent that ripples does: the
// clips after it move up.
func editedClip(t *testing.T, checkout string, i int, in int64) string {
	t.Helper()
	var snap map[string]any
	if err := json.Unmarshal([]byte(checkout), &snap); err != nil {
		t.Fatal(err)
	}
	for _, c := range snap["clips"].([]any) {
		delete(c.(map[string]any), "start")
	}
	snap["clips"].([]any)[i].(map[string]any)["in"] = in
	data, _ := json.Marshal(snap)
	return string(data)
}

// TestContract runs one project through every command with --json, and
// checks each answer, and each exit code, against the golden files.
func TestContract(t *testing.T) {
	dir := project(t)
	n := &normalizer{dir: dir, hashes: map[string]string{}}
	covered := map[string]bool{}

	type step struct {
		name  string
		stdin string
		args  []string
		exit  int
	}
	do := func(s step) string {
		t.Helper()
		args := append([]string{"-C", dir, "--json"}, s.args...)
		code, out, errs := run(t, strings.NewReader(s.stdin), args...)
		if code != s.exit {
			t.Fatalf("%s: exit %d, want %d\nstdout %s\nstderr %s", s.name, code, s.exit, out, errs)
		}
		if errs != "" {
			t.Errorf("%s: --json printed on stderr: %q", s.name, errs)
		}
		if !json.Valid([]byte(out)) {
			t.Fatalf("%s: stdout is not one JSON document: %q", s.name, out)
		}
		covered[s.args[0]] = true
		golden(t, s.name, n.clean(out))
		return out
	}

	timeline := `{"rate":25,"clips":[{"id":"a","src":"tiny.mp4","in":0,"out":75},{"id":"b","src":"tiny.mp4","in":75,"out":150}]}`
	do(step{"init", timeline, []string{"init", "-timeline", "-"}, 0})
	do(step{"init-again", timeline, []string{"init", "-timeline", "-"}, exitRejected})
	main := do(step{"checkout", "", []string{"checkout"}, 0})
	kim, lee := edited(t, main, 25), edited(t, main, 50)

	do(step{"submit", kim, []string{"submit", "kim", "trim a"}, 0})
	do(step{"submit-no-change", main, []string{"submit", "kim2", "nothing"}, exitRejected})
	do(step{"submit-not-json", "{", []string{"submit", "kim3", "broken"}, exitRejected})
	do(step{"submit-bad-range", edited(t, main, -1), []string{"submit", "kim4", "before the start"}, exitRejected})
	do(step{"submit-main", kim, []string{"submit", "main", "straight to main"}, exitRejected})
	do(step{"submit-other", lee, []string{"submit", "lee", "trim a more"}, 0})
	do(step{"submit-stale", lee, []string{"submit", "lee", "again from the start"}, exitStale})
	do(step{"submit-case", lee, []string{"submit", "Lee", "same name, other case"}, exitRejected})
	do(step{"submit-sam", editedClip(t, main, 1, 100), []string{"submit", "sam", "trim b"}, 0})

	do(step{"requests", "", []string{"requests"}, 0})
	do(step{"review", "", []string{"review", "kim"}, 0})
	do(step{"approve", "", []string{"approve", "kim"}, 0})
	do(step{"review-conflict", "", []string{"review", "lee"}, 0})
	do(step{"approve-conflict", "", []string{"approve", "lee"}, exitConflict})
	do(step{"approve-unknown", "", []string{"approve", "nobody"}, exitNotFound})
	do(step{"update", "", []string{"update", "sam"}, 0})
	do(step{"update-conflict", "", []string{"update", "lee"}, exitConflict})

	do(step{"show", "", []string{"show"}, 0})
	do(step{"diff", "", []string{"diff", "main", "lee"}, 0})
	do(step{"blame", "", []string{"blame"}, 0})
	do(step{"history", "", []string{"history", "a"}, 0})
	do(step{"history-at", "", []string{"history", "37"}, 0})
	do(step{"history-unknown", "", []string{"history", "zz"}, exitNotFound})
	log := do(step{"log", "", []string{"log"}, 0})

	var versions logDoc
	if err := json.Unmarshal([]byte(log), &versions); err != nil {
		t.Fatal(err)
	}
	first := versions.Versions[len(versions.Versions)-1].Hash
	do(step{"revert", "", []string{"revert", first[:8], "back to the import"}, 0})
	do(step{"revert-unknown", "", []string{"revert", "ffffffff"}, exitNotFound})
	now := do(step{"checkout-main", "", []string{"checkout"}, 0})
	do(step{"submit-redo", edited(t, now, 50), []string{"submit", "lee", "trim a more, on main"}, 0})
	do(step{"close", "", []string{"close", "sam"}, 0})
	do(step{"close-unknown", "", []string{"close", "sam"}, exitNotFound})
	do(step{"whole", "", []string{"whole"}, 0})
	do(step{"whole-set", "", []string{"whole", "fx", "transition"}, 0})
	do(step{"whole-bad", "", []string{"whole", ".fx"}, exitRejected})
	do(step{"whole-clear", "", []string{"whole", "-clear"}, 0})
	do(step{"check", "", []string{"check"}, 0})
	do(step{"checkout-unknown", "", []string{"checkout", "nosuch"}, exitNotFound})
	do(step{"usage", "", []string{"approve"}, exitUsage})
	do(step{"unknown-flag", "", []string{"approve", "--force", "kim"}, exitUsage})
	do(step{"serve", "", []string{"serve"}, exitUsage})
	do(step{"mcp", "", []string{"mcp"}, exitUsage})
	do(step{"version", "", []string{"version"}, 0})

	for _, cmd := range commands {
		if !covered[cmd.name] {
			t.Errorf("the contract test never runs %s", cmd.name)
		}
	}
}

// TestJSONAnywhere checks that --json means the same wherever it is, and
// that after "--" it is an argument like any other.
func TestJSONAnywhere(t *testing.T) {
	dir := project(t)
	timeline := `{"rate":25,"clips":[{"id":"a","src":"tiny.mp4","in":0,"out":75}]}`
	if code, _, errs := run(t, strings.NewReader(timeline), "-C", dir, "init", "-timeline", "-"); code != 0 {
		t.Fatalf("init: exit %d: %s", code, errs)
	}
	var outs []string
	for _, args := range [][]string{
		{"--json", "-C", dir, "show", "main"},
		{"-C", dir, "--json", "show", "main"},
		{"-C", dir, "show", "--json", "main"},
		{"-C", dir, "show", "main", "--json"},
		{"-C", dir, "-json", "show", "main"},
	} {
		code, out, _ := run(t, nil, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d", args, code)
		}
		outs = append(outs, out)
	}
	for _, out := range outs[1:] {
		if out != outs[0] {
			t.Errorf("--json in another place printed something else:\n%s\nvs\n%s", out, outs[0])
		}
	}
	code, out, errs := run(t, nil, "-C", dir, "show", "--", "--json")
	if code != exitNotFound || out != "" || !strings.Contains(errs, `no cut "--json"`) {
		t.Errorf(`show -- --json: exit %d, stdout %q, stderr %q; want "--json" taken as a cut name`, code, out, errs)
	}
}

// refusingReader fails the test if anything reads it.
type refusingReader struct{ t *testing.T }

func (r refusingReader) Read([]byte) (int, error) {
	r.t.Error("a command read stdin without being asked to")
	return 0, io.EOF
}

// TestNoStdin checks that only init -timeline - and submit read stdin:
// a command must never sit waiting for input.
func TestNoStdin(t *testing.T) {
	dir := project(t)
	if code, _, errs := run(t, strings.NewReader(`{"rate":25,"clips":[{"id":"a","src":"tiny.mp4","in":0,"out":75}]}`),
		"-C", dir, "init", "-timeline", "-"); code != 0 {
		t.Fatalf("init: exit %d: %s", code, errs)
	}
	for _, args := range [][]string{
		{"requests"}, {"log"}, {"show"}, {"blame"}, {"checkout"}, {"history", "a"},
		{"diff", "main", "main"}, {"version"}, {"help"}, {"review", "x"}, {"approve", "x"}, {"revert", "x"},
	} {
		run(t, refusingReader{t}, append([]string{"-C", dir, "--json"}, args...)...)
	}
}

func TestUsage(t *testing.T) {
	code, _, errs := run(t, nil)
	if code != exitUsage || !strings.Contains(errs, "usage: takes") {
		t.Errorf("no command: code %d, stderr %q", code, errs)
	}
	for _, args := range [][]string{{"help"}, {"-h"}, {"--help"}} {
		code, out, _ := run(t, nil, args...)
		if code != 0 || !strings.Contains(out, "for the owner") || !strings.Contains(out, "submit <cut> <title> [file]") {
			t.Errorf("%v: code %d, out %q", args, code, out)
		}
	}
	for _, args := range [][]string{{"help", "approve"}, {"approve", "-h"}, {"approve", "--help"}, {"approve", "kim", "--help"}} {
		code, out, _ := run(t, nil, args...)
		if code != 0 || !strings.HasPrefix(out, "usage: takes approve <cut>") {
			t.Errorf("%v: code %d, out %q", args, code, out)
		}
	}
	code, _, errs = run(t, nil, "dance")
	if code != exitUsage || !strings.Contains(errs, `unknown command "dance"`) {
		t.Errorf("unknown command: code %d, stderr %q", code, errs)
	}
	code, out, _ := run(t, nil, "--version")
	if code != 0 || !strings.HasPrefix(out, "takes ") {
		t.Errorf("--version: code %d, out %q", code, out)
	}
	code, out, _ = run(t, nil, "--json", "help")
	var list struct{ Commands []struct{ Name string } }
	if code != 0 || json.Unmarshal([]byte(out), &list) != nil || len(list.Commands) != len(commands) {
		t.Errorf("--json help: code %d, out %q", code, out)
	}
}

func TestNotAProject(t *testing.T) {
	dir := t.TempDir()
	code, _, errs := run(t, nil, "-C", dir, "log")
	if code != exitNotFound || !strings.Contains(errs, "is not a project") {
		t.Errorf("log in an empty folder: code %d, stderr %q", code, errs)
	}
	// init is the one command allowed there, but it still needs its video.
	code, _, errs = run(t, nil, "-C", dir, "init")
	if code != exitUsage || !strings.HasPrefix(errs, "usage: takes init") {
		t.Errorf("init without a video: code %d, stderr %q", code, errs)
	}
}

// TestHumanConflict checks that a person sees an approve conflict too: on
// stderr, with each conflict, and with the conflict's exit code.
func TestHumanConflict(t *testing.T) {
	dir := project(t)
	timeline := `{"rate":25,"clips":[{"id":"a","src":"tiny.mp4","in":0,"out":75},{"id":"b","src":"tiny.mp4","in":75,"out":150}]}`
	run(t, strings.NewReader(timeline), "-C", dir, "init", "-timeline", "-")
	_, main, _ := run(t, nil, "-C", dir, "checkout")
	run(t, strings.NewReader(edited(t, main, 25)), "-C", dir, "submit", "kim", "trim a")
	run(t, strings.NewReader(edited(t, main, 50)), "-C", dir, "submit", "lee", "trim a more")
	if code, _, errs := run(t, nil, "-C", dir, "approve", "kim"); code != 0 {
		t.Fatalf("approve kim: exit %d: %s", code, errs)
	}
	code, out, errs := run(t, nil, "-C", dir, "approve", "lee")
	if code != exitConflict || out != "" || !strings.Contains(errs, "CONFLICT clip a: in point changed to 25 and 50") {
		t.Errorf("approve lee: exit %d, stdout %q, stderr %q", code, out, errs)
	}
}

// TestAudioOnly checks that a file of sound only becomes an audio clip
// when the timeline does not say.
func TestAudioOnly(t *testing.T) {
	dir := project(t)
	timeline := `{"rate":25,"clips":[{"id":"a","src":"tiny.mp4","in":0,"out":75},{"id":"m","track":"music","src":"tone.m4a","in":0,"out":50}]}`
	if code, out, _ := run(t, strings.NewReader(timeline), "-C", dir, "--json", "init", "-timeline", "-"); code != 0 {
		t.Fatalf("init: exit %d: %s", code, out)
	}
	_, out, _ := run(t, nil, "-C", dir, "--json", "show")
	var doc timelineDoc
	json.Unmarshal([]byte(out), &doc)
	kinds := map[string]string{}
	for _, c := range doc.Clips {
		kinds[c.ID] = c.Kind
	}
	if kinds["a"] != "video" || kinds["m"] != "audio" {
		t.Errorf("kinds %v, want a video and m audio", kinds)
	}
}

// TestFailedInit checks that an init that is refused leaves the folder as
// it was, so it can simply be run again.
func TestFailedInit(t *testing.T) {
	dir := project(t)
	bad := `{"rate":25,"clips":[{"id":"a","src":"tiny.mp4","in":0,"out":1500}]}`
	if code, _, _ := run(t, strings.NewReader(bad), "-C", dir, "--json", "init", "-timeline", "-"); code != exitRejected {
		t.Fatalf("init with a clip past the end: exit %d, want %d", code, exitRejected)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Errorf("a refused init left %d files, want only the 2 videos", len(entries))
	}
}

// TestDamaged checks that a project with a missing file says so, with the
// damaged code, instead of crashing.
func TestDamaged(t *testing.T) {
	dir := project(t)
	run(t, strings.NewReader(`{"rate":25,"clips":[{"id":"a","src":"tiny.mp4","in":0,"out":75}]}`), "-C", dir, "init", "-timeline", "-")
	main, _ := os.ReadFile(filepath.Join(dir, ".takes", "cuts", "main"))
	os.Remove(filepath.Join(dir, ".takes", "objects", strings.TrimSpace(string(main))))
	for _, args := range [][]string{{"log"}, {"check"}} {
		code, out, _ := run(t, nil, append([]string{"-C", dir, "--json"}, args...)...)
		var doc errorDoc
		if code != exitFailed || json.Unmarshal([]byte(out), &doc) != nil || doc.Error.Code != "damaged" {
			t.Errorf("%v on a damaged project: exit %d, %s", args, code, out)
		}
	}
}

// TestMCP runs an agent's session over MCP: it checks out, submits, and
// cannot approve unless the owner offered approve.
func TestMCP(t *testing.T) {
	dir := project(t)
	run(t, strings.NewReader(`{"rate":25,"clips":[{"id":"a","src":"tiny.mp4","in":0,"out":75}]}`), "-C", dir, "init", "-timeline", "-")
	session := func(flags []string, lines ...string) []map[string]any {
		t.Helper()
		code, out, errs := run(t, strings.NewReader(strings.Join(lines, "\n")+"\n"), append([]string{"-C", dir, "mcp"}, flags...)...)
		if code != 0 {
			t.Fatalf("mcp: exit %d: %s", code, errs)
		}
		var answers []map[string]any
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			var a map[string]any
			if err := json.Unmarshal([]byte(line), &a); err != nil {
				t.Fatalf("not one JSON message per line: %q", line)
			}
			answers = append(answers, a)
		}
		return answers
	}
	result := func(a map[string]any) map[string]any {
		t.Helper()
		r, ok := a["result"].(map[string]any)
		if !ok {
			t.Fatalf("no result: %v", a)
		}
		return r
	}

	got := session(nil,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"checkout","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"approve","arguments":{"cut":"kim"}}}`,
	)
	if len(got) != 4 {
		t.Fatalf("got %d answers to 4 requests and a notification", len(got))
	}
	if v := result(got[0])["protocolVersion"]; v != "2025-06-18" {
		t.Errorf("protocol version %v", v)
	}
	var names []string
	for _, tool := range result(got[1])["tools"].([]any) {
		names = append(names, tool.(map[string]any)["name"].(string))
	}
	if !strings.Contains(strings.Join(names, " "), "submit") || strings.Contains(strings.Join(names, " "), "approve") {
		t.Errorf("tools without -owner: %v", names)
	}
	snap := result(got[2])["structuredContent"].(map[string]any)
	if got[3]["error"] == nil {
		t.Errorf("approve without -owner: %v, want an error", got[3])
	}

	snap["clips"].([]any)[0].(map[string]any)["in"] = 25
	timeline, _ := json.Marshal(snap)
	got = session([]string{"-owner"},
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"submit","arguments":{"cut":"kim","title":"trim a","timeline":`+string(timeline)+`}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"submit","arguments":{"cut":"kim","title":"again","timeline":`+string(timeline)+`}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"approve","arguments":{"cut":"kim"}}}`,
	)
	if r := result(got[0]); r["isError"] != false || r["structuredContent"].(map[string]any)["cut"] != "kim" {
		t.Errorf("submit: %v", r)
	}
	if r := result(got[1]); r["isError"] != true || !strings.Contains(r["content"].([]any)[0].(map[string]any)["text"].(string), "stale_base") {
		t.Errorf("a stale submit: %v, want isError with stale_base", r)
	}
	if r := result(got[2]); r["isError"] != false {
		t.Errorf("approve with -owner: %v", r)
	}
}

// TestRemovedClipHistory checks that history answers for a clip that was
// removed, newest first, starting with the removal.
func TestRemovedClipHistory(t *testing.T) {
	dir := project(t)
	run(t, strings.NewReader(`{"rate":25,"clips":[{"id":"a","src":"tiny.mp4","in":0,"out":75},{"id":"b","src":"tiny.mp4","in":75,"out":150}]}`), "-C", dir, "init", "-timeline", "-")
	_, main, _ := run(t, nil, "-C", dir, "checkout")
	var snap map[string]any
	json.Unmarshal([]byte(main), &snap)
	snap["clips"] = snap["clips"].([]any)[1:]
	data, _ := json.Marshal(snap)
	if code, _, errs := run(t, strings.NewReader(string(data)), "-C", dir, "submit", "kim", "drop a"); code != 0 {
		t.Fatalf("submit: %s", errs)
	}
	code, out, _ := run(t, nil, "-C", dir, "--json", "history", "a", "kim")
	var doc historyDoc
	if code != 0 || json.Unmarshal([]byte(out), &doc) != nil || len(doc.Changes) != 2 ||
		doc.Changes[0].What[0] != "clip a removed" || doc.Changes[1].What[0] != "clip a imported" {
		t.Errorf("history of a removed clip: exit %d\n%s", code, out)
	}
}

// TestRawAudioInit checks that init on a file of sound only makes one
// audio clip of it, once it is told the project's rate.
func TestRawAudioInit(t *testing.T) {
	dir := project(t)
	if code, out, _ := run(t, nil, "-C", dir, "--json", "init", "tone.m4a"); code != exitRejected || !strings.Contains(out, "-rate") {
		t.Errorf("init tone.m4a without a rate: exit %d\n%s", code, out)
	}
	code, out, _ := run(t, nil, "-C", dir, "--json", "init", "-rate", "25", "tone.m4a")
	var doc timelineDoc
	if code != 0 || json.Unmarshal([]byte(out), &doc) != nil || len(doc.Clips) != 1 || doc.Clips[0].Kind != "audio" {
		t.Errorf("init tone.m4a: exit %d\n%s", code, out)
	}
}

// TestKeepsUnknownFields checks that fields takes has no use for come back
// from checkout as they were sent, and that changing one is a change.
func TestKeepsUnknownFields(t *testing.T) {
	dir := project(t)
	timeline := `{"rate":25,"fps":25,"clips":[{"id":"a","src":"tiny.mp4","in":0,"out":75,"color":"red","fx":{"z":1.50,"a":"<b>"}}]}`
	if code, out, _ := run(t, strings.NewReader(timeline), "-C", dir, "--json", "init", "-timeline", "-"); code != 0 {
		t.Fatalf("init: exit %d\n%s", code, out)
	}
	_, main, _ := run(t, nil, "-C", dir, "checkout")
	var snap map[string]any
	if err := json.Unmarshal([]byte(main), &snap); err != nil {
		t.Fatal(err)
	}
	clip := snap["clips"].([]any)[0].(map[string]any)
	if snap["fps"] != 25.0 || clip["color"] != "red" || !strings.Contains(main, `"z": 1.50`) || !strings.Contains(main, `"a": "<b>"`) {
		t.Fatalf("checkout lost fields:\n%s", main)
	}
	clip["color"] = "blue"
	data, _ := json.Marshal(snap)
	code, out, _ := run(t, strings.NewReader(string(data)), "-C", dir, "--json", "submit", "kim", "recolor a")
	if code != 0 || !strings.Contains(out, `clip a color \"red\" -> \"blue\"`) {
		t.Errorf("changing an unknown field: exit %d\n%s", code, out)
	}
	_, out, _ = run(t, nil, "-C", dir, "--json", "show")
	if !strings.Contains(out, `"settings": {`) || !strings.Contains(out, `"fps": 25`) {
		t.Errorf("show without the settings:\n%s", out)
	}
}

// TestOldFormat checks that a project made by an older takes is refused,
// with a code a program can act on, by every command.
func TestOldFormat(t *testing.T) {
	dir := project(t)
	for _, sub := range []string{"objects", "cuts", "requests", "media"} {
		os.MkdirAll(filepath.Join(dir, ".takes", sub), 0o755)
	}
	os.WriteFile(filepath.Join(dir, ".takes", "cuts", "main"), []byte(strings.Repeat("a", 64)+"\n"), 0o644)
	for _, args := range [][]string{{"log"}, {"checkout"}, {"show"}, {"submit", "kim", "x"}} {
		code, out, _ := run(t, strings.NewReader("{}"), append([]string{"-C", dir, "--json"}, args...)...)
		var doc errorDoc
		if code != exitRejected || json.Unmarshal([]byte(out), &doc) != nil || doc.Error.Code != "old_format" {
			t.Errorf("%v on an old project: exit %d\n%s", args, code, out)
		}
	}
	code, _, errs := run(t, nil, "-C", dir, "log")
	if code != exitRejected || !strings.Contains(errs, "older takes") {
		t.Errorf("log for a person: exit %d, %q", code, errs)
	}
}

// TestNoFFprobe checks that without ffprobe a video in the project folder is
// reported as ffprobe missing, not as a bad file, and nothing is made.
func TestNoFFprobe(t *testing.T) {
	dir := project(t)
	t.Setenv("PATH", "")
	os.WriteFile(filepath.Join(dir, "t.json"), []byte(`{"rate":25,"clips":[{"id":"a","src":"tiny.mp4","kind":"video","in":0,"out":75}]}`), 0o644)
	for _, args := range [][]string{{"init", "tiny.mp4"}, {"init", "-timeline", "t.json"}} {
		code, out, _ := run(t, nil, append([]string{"-C", dir, "--json"}, args...)...)
		var doc errorDoc
		if code != exitFailed || json.Unmarshal([]byte(out), &doc) != nil || doc.Error.Code != "ffprobe_missing" {
			t.Errorf("%v without ffprobe: exit %d\n%s", args, code, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".takes")); err == nil {
		t.Error("a refused init left a .takes folder")
	}
}

// TestFileFromProjectFolder checks that -C works like git -C: a file
// argument is found from the project folder, not from where takes ran.
func TestFileFromProjectFolder(t *testing.T) {
	dir := project(t)
	os.WriteFile(filepath.Join(dir, "t.json"), []byte(`{"rate":25,"clips":[{"id":"a","src":"tiny.mp4","in":0,"out":75}]}`), 0o644)
	if code, out, _ := run(t, nil, "-C", dir, "--json", "init", "-timeline", "t.json"); code != 0 {
		t.Errorf("init -timeline t.json with -C: exit %d\n%s", code, out)
	}
}

// TestMCPTellsAboutStart checks that an agent is told, where it looks, that
// trimming a clip no longer moves the clips after it.
func TestMCPTellsAboutStart(t *testing.T) {
	dir := project(t)
	run(t, strings.NewReader(`{"rate":25,"clips":[{"id":"a","src":"tiny.mp4","in":0,"out":75}]}`), "-C", dir, "init", "-timeline", "-")
	_, out, _ := run(t, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
`), "-C", dir, "mcp")
	if n := strings.Count(out, "trimming a clip does not move the clips after it"); n < 3 {
		t.Errorf("the start rule is in %d places (instructions, checkout, submit), want 3", n)
	}
}
