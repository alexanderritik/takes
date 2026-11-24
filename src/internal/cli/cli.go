// Package cli is the takes command line.
//
//	takes [-C dir] [--json] <command> [arguments]
//
// The command line is a contract for programs as much as a tool for people.
// With --json, every command prints exactly one JSON document on stdout, on
// success and on failure, and the exit code says which (see the table
// below). The shapes are documented in CLI.md and frozen by the golden tests
// in testdata/golden: a field is never renamed or removed, only added.
// Without --json the output is for people, and may change.
//
// Each command is one function that takes a call and returns what it found
// and an error. Nothing here exits the process or touches a global: Main
// turns the result into output and the error into an exit code, which is
// also what makes the commands testable.
package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"takes/engine"
)

// Version is the release, set when building one:
//
//	go build -ldflags "-X takes/internal/cli.Version=1.2.3" ./cmd/takes
var Version = "1.0.0"

// Format is the version of the JSON the commands print and read, and of the
// project's files: the engine's. It goes up only if a shape ever has to
// change in a way that breaks a program reading it.
const Format = engine.Format

// The exit codes. Each error code (the "code" of a JSON error) belongs to
// one of them.
const (
	exitOK       = 0 // done
	exitFailed   = 1 // failed, busy, damaged: anything not below
	exitUsage    = 2 // usage: called wrongly
	exitNotFound = 3 // not_a_project, not_found
	exitConflict = 4 // conflict: a merge conflict, nothing was changed
	exitRejected = 5 // invalid, no_change, already_exists, old_format: refused, nothing was changed
	exitStale    = 6 // stale_base: the edit started from an old version; check out again
)

// The error codes the command line adds to the engine's.
const (
	codeFailed      = "failed"
	codeUsage       = "usage"
	codeNotAProject = "not_a_project"
	codeConflict    = "conflict"
)

func exitFor(code string) int {
	switch code {
	case codeUsage:
		return exitUsage
	case codeNotAProject, engine.NotFound:
		return exitNotFound
	case codeConflict:
		return exitConflict
	case engine.Invalid, engine.NoChange, engine.AlreadyExists, engine.OldFormat:
		return exitRejected
	case engine.StaleBase:
		return exitStale
	}
	return exitFailed
}

// A command is one verb of takes.
type command struct {
	name  string
	args  string // how to call it, after the name
	help  string
	group string
	flags bool // it parses flags of its own; otherwise anything starting with - is refused
	run   func(c *call) (any, error)
}

const (
	owner = "for the owner"
	agent = "for an editor or agent"
	also  = "also"
)

var groups = []string{owner, agent, also}

// commands is every verb, in the order the usage lists them.
var commands = []command{
	{"init", "[-rate r] [-whole f,g] <video> [name]  |  -timeline <file> [-whole f,g]", "make a video one clip, or import a timeline;\nsave version 1 on \"main\"", owner, true, runInit},
	{"requests", "", "list edit requests and whether each can merge", owner, false, runRequests},
	{"review", "<cut>", "what a request changes, and any conflict with main", owner, false, runReview},
	{"approve", "<cut>", "combine a request into main", owner, false, runApprove},
	{"close", "<cut>", "drop a request without combining it", owner, false, runClose},
	{"revert", "<version> [message]", "take main back to an earlier version,\nrecorded as a new version", owner, false, runRevert},
	{"log", "", "every version, newest first", owner, false, runLog},
	{"blame", "[cut]", "who last changed each clip of a cut", owner, false, runBlame},
	{"whole", "[-clear] [field...]", "list, or set, the fields that merge as one value\n(an effect's type and settings, say)", owner, true, runWhole},
	{"history", "<clip|frame> [cut]", "every change to one clip, or to what plays at\nthat frame, and the request that brought it in", owner, false, runHistory},

	{"checkout", "[cut]", "print a cut's timeline as JSON, to edit", agent, false, runCheckout},
	{"submit", "<cut> <title> [file]", "send an edited timeline back as an edit request\n(reads the JSON from the file, or from stdin)", agent, false, runSubmit},
	{"update", "<cut>", "bring a request up to date with main", agent, false, runUpdate},

	{"show", "[cut]", "print a cut's timeline", also, false, runShow},
	{"diff", "<cut> <cut>", "what changed between two cuts", also, false, runDiff},
	{"check", "", "check every stored file against its hash", also, false, runCheck},
	{"serve", "[-addr host:port]", "the review pages and the JSON API,\non localhost:8787 unless told otherwise", also, true, runServe},
	{"mcp", "[-owner]", "serve the commands to an AI agent over MCP (stdio);\n-owner also offers approve and close", also, true, runMCP},
	{"version", "", "the release, and the version of the JSON format", also, false, runVersion},
}

func lookup(name string) (command, bool) {
	for _, cmd := range commands {
		if cmd.name == name {
			return cmd, true
		}
	}
	return command{}, false
}

// needsNoProject are the commands that run outside a project.
var needsNoProject = map[string]bool{"init": true, "version": true}

// A failure is an error the command line reports with a code of its own,
// or with conflicts attached. human, if set, replaces the message for
// people.
type failure struct {
	code      string
	message   string
	human     string
	conflicts []engine.Conflict
	problems  []engine.Problem
}

func (f *failure) Error() string { return f.message }

// errUsage is returned by a command called with the wrong arguments. Main
// prints how to call it.
var errUsage = &failure{code: codeUsage, message: "usage"}

func notFound(format string, a ...any) error {
	return &engine.Error{Code: engine.NotFound, Message: fmt.Sprintf(format, a...)}
}

// codeOf is the code an error is reported with.
func codeOf(err error) string {
	var f *failure
	if errors.As(err, &f) {
		return f.code
	}
	if code := engine.CodeOf(err); code != "" {
		return code
	}
	return codeFailed
}

// Main runs takes with the given arguments and returns the exit code.
func Main(args []string, stdin io.Reader, stdout, stderr io.Writer) (exit int) {
	args, asJSON := takeJSON(args)
	o := output{json: asJSON, stdout: stdout, stderr: stderr}

	fs := flag.NewFlagSet("takes", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dir := fs.String("C", ".", "run as if started in this project folder")
	showVersion := fs.Bool("version", false, "print the version")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return o.help(nil)
		}
		return o.fail(nil, &failure{code: codeUsage, message: err.Error()})
	}
	if *showVersion {
		return o.done(runVersion(&call{json: asJSON, out: stdout}))
	}
	rest := fs.Args()
	if len(rest) == 0 {
		if !asJSON {
			usage(stderr)
			return exitUsage
		}
		return o.fail(nil, &failure{code: codeUsage, message: "no command given"})
	}
	name, rest := rest[0], rest[1:]
	if name == "help" {
		if len(rest) > 0 {
			cmd, ok := lookup(rest[0])
			if !ok {
				return o.fail(nil, &failure{code: codeUsage, message: fmt.Sprintf("unknown command %q", rest[0])})
			}
			return o.help(&cmd)
		}
		return o.help(nil)
	}
	cmd, ok := lookup(name)
	if !ok {
		return o.fail(nil, &failure{code: codeUsage, message: fmt.Sprintf("unknown command %q", name)})
	}

	// Before a "--", -h and --help ask for help, and a command without flags
	// of its own refuses anything else that starts with -. After it,
	// everything is an argument.
	for i, a := range rest {
		if a == "--" {
			if !cmd.flags {
				rest = append(rest[:i:i], rest[i+1:]...)
			}
			break
		}
		if a == "-h" || a == "-help" || a == "--help" {
			return o.help(&cmd)
		}
		if !cmd.flags && len(a) > 1 && a[0] == '-' && !isNumber(a) {
			return o.fail(&cmd, &failure{code: codeUsage, message: fmt.Sprintf("unknown flag %s", a)})
		}
	}

	c := &call{s: engine.Open(*dir), json: asJSON, in: stdin, out: stdout, args: rest}
	if !needsNoProject[name] && !c.s.IsProject() {
		return o.fail(&cmd, &failure{code: codeNotAProject,
			message: fmt.Sprintf("%s is not a project", c.s.Root),
			human:   fmt.Sprintf("%s is not a project; run takes init first", c.s.Root)})
	}
	if !needsNoProject[name] {
		if err := c.s.CheckFormat(); err != nil {
			return o.fail(&cmd, err)
		}
	}
	defer func() { // the store panics on a broken project; report it like any failure
		if p := recover(); p != nil {
			exit = o.fail(&cmd, engine.Recover(p))
		}
	}()
	v, err := cmd.run(c)
	if err != nil {
		return o.fail(&cmd, err)
	}
	return o.done(v, nil)
}

// takeJSON takes --json out of the arguments, wherever it is before a "--".
func takeJSON(args []string) ([]string, bool) {
	var out []string
	found := false
	for i, a := range args {
		if a == "--" {
			out = append(out, args[i:]...)
			break
		}
		if a == "--json" || a == "-json" {
			found = true
			continue
		}
		out = append(out, a)
	}
	return out, found
}

func isNumber(s string) bool {
	var f float64
	_, err := fmt.Sscanf(s, "%g", &f)
	return err == nil
}

// output is where a run's result and errors go.
type output struct {
	json           bool
	stdout, stderr io.Writer
}

// done prints a command's result: as JSON, or not at all, because a command
// prints for people itself.
func (o output) done(v any, err error) int {
	if err != nil {
		return o.fail(nil, err)
	}
	if o.json && v != nil {
		o.writeJSON(v)
	}
	return exitOK
}

func (o output) writeJSON(v any) { writeJSON(o.stdout, v) }

// writeJSON prints v indented, without escaping <, > and & for HTML: the
// change lines say "start 0 -> 1".
func writeJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		panic(err) // every result is plain data
	}
}

// errorDoc is what a failing command prints with --json.
type errorDoc struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code      string            `json:"code"`
	Message   string            `json:"message"`
	Conflicts []engine.Conflict `json:"conflicts,omitempty"`
	Problems  []engine.Problem  `json:"problems,omitempty"`
}

// fail reports an error and returns its exit code. cmd is the command that
// failed, or nil if none was found.
func (o output) fail(cmd *command, err error) int {
	code := codeOf(err)
	var f *failure
	errors.As(err, &f)
	message := err.Error()
	if err == errUsage && cmd != nil {
		message = fmt.Sprintf("usage: takes %s %s", cmd.name, cmd.args)
	}
	if o.json {
		body := errorBody{Code: code, Message: message}
		if f != nil {
			body.Conflicts, body.Problems = f.conflicts, f.problems
		}
		o.writeJSON(errorDoc{body})
		return exitFor(code)
	}
	switch {
	case err == errUsage:
		fmt.Fprintln(o.stderr, strings.TrimRight(message, " "))
	case cmd == nil && code == codeUsage:
		fmt.Fprintf(o.stderr, "takes: %s\nrun 'takes help' to see the commands\n", message)
	case cmd == nil:
		fmt.Fprintf(o.stderr, "takes: %s\n", message)
	case code == codeUsage:
		fmt.Fprintf(o.stderr, "takes %s: %s\nusage: takes %s %s\n", cmd.name, message, cmd.name, strings.TrimRight(cmd.args, " "))
	default:
		if f != nil && f.human != "" {
			message = f.human
		}
		if code == codeNotAProject {
			fmt.Fprintf(o.stderr, "takes: %s\n", message)
		} else {
			fmt.Fprintf(o.stderr, "takes %s: %s\n", cmd.name, message)
		}
		if f != nil {
			for _, conflict := range f.conflicts {
				fmt.Fprintf(o.stderr, "  CONFLICT %s\n", conflict.Message)
			}
			for _, p := range f.problems {
				fmt.Fprintf(o.stderr, "  %s: %s\n", p.File, p.Message)
			}
		}
	}
	return exitFor(code)
}

// help prints how to call one command, or all of them.
func (o output) help(cmd *command) int {
	if o.json {
		type entry struct {
			Name    string `json:"name"`
			Usage   string `json:"usage"`
			Summary string `json:"summary"`
			Group   string `json:"group"`
		}
		list := []entry{}
		for _, c := range commands {
			if cmd == nil || c.name == cmd.name {
				list = append(list, entry{c.name, strings.TrimSpace("takes " + c.name + " " + c.args),
					strings.ReplaceAll(c.help, "\n", " "), c.group})
			}
		}
		o.writeJSON(map[string]any{"commands": list})
		return exitOK
	}
	if cmd != nil {
		fmt.Fprintf(o.stdout, "usage: takes %s %s\n\n%s\n", cmd.name, cmd.args, cmd.help)
		return exitOK
	}
	usage(o.stdout)
	return exitOK
}

// usage prints every command, grouped by who uses it.
func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: takes [-C dir] [--json] <command> [arguments]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "  -C dir     the project folder (default: the current folder)")
	fmt.Fprintln(w, "  --json     print one JSON document, also on failure (see CLI.md)")
	fmt.Fprintln(w, "  --version  print the version")
	for _, group := range groups {
		fmt.Fprintf(w, "\n%s\n", group)
		for _, cmd := range commands {
			if cmd.group != group {
				continue
			}
			head := cmd.name + " " + cmd.args
			for i, line := range strings.Split(cmd.help, "\n") {
				if i == 0 {
					fmt.Fprintf(w, "  %-30s %s\n", head, line)
				} else {
					fmt.Fprintf(w, "  %-30s %s\n", "", line)
				}
			}
		}
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "exit codes: 0 done, 1 failed, 2 usage, 3 not found, 4 conflict,")
	fmt.Fprintln(w, "            5 refused, 6 started from an old version")
}

// call is one run of a command.
type call struct {
	s    engine.Store
	json bool // print nothing; the result is printed as JSON
	in   io.Reader
	out  io.Writer
	args []string
}

func (c *call) printf(format string, a ...any) { fmt.Fprintf(c.out, format, a...) }

// arg returns the i-th argument, or def when there is none.
func (c *call) arg(i int, def string) string {
	if i < len(c.args) {
		return c.args[i]
	}
	return def
}

// need says the command wants at least n arguments.
func (c *call) need(n int) error {
	if len(c.args) < n {
		return errUsage
	}
	return nil
}

// head returns the version a cut points at.
func (c *call) head(name string) (string, error) {
	v, ok := c.s.Cut(name)
	if !ok {
		return "", notFound("no cut %q", name)
	}
	return v, nil
}

// read is the JSON a command was given: the file, or stdin for "-". A file
// is found from the project folder (-C), as if takes were started there. It
// will not wait for someone to type a timeline in.
func (c *call) read(file string) ([]byte, error) {
	if file != "-" {
		if !filepath.IsAbs(file) { // as if started in the -C folder, like git -C
			file = filepath.Join(c.s.Root, file)
		}
		data, err := os.ReadFile(file)
		if errors.Is(err, os.ErrNotExist) {
			return nil, notFound("there is no file %s", file)
		}
		if err != nil {
			return nil, notFound("cannot read %s: %v", file, err)
		}
		return data, nil
	}
	if f, ok := c.in.(*os.File); ok {
		if st, err := f.Stat(); err == nil && st.Mode()&os.ModeCharDevice != 0 {
			return nil, &failure{code: codeUsage, message: "expected the timeline on stdin; pipe it in, or give a file"}
		}
	}
	data, err := io.ReadAll(c.in)
	if err != nil {
		return nil, fmt.Errorf("cannot read stdin: %v", err)
	}
	return data, nil
}

func short(hash string) string { return hash[:8] }
