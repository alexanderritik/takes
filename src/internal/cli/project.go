package cli

import (
	"flag"
	"fmt"
	"io"
	"net"
	"strings"

	"takes/engine"
	"takes/server"
)

// The project as a whole: making it, serving it, and what takes is.

func runInit(c *call) (any, error) {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	timeline := fs.String("timeline", "", "start from a timeline JSON file (- for stdin) instead of a raw video")
	rateFlag := fs.String("rate", "", "the project's frame rate, like 25 or 30000/1001 (default: the video's)")
	whole := fs.String("whole", "", "fields that merge as one value, comma-separated, like fx,transition")
	if err := fs.Parse(c.args); err != nil {
		return nil, &failure{code: codeUsage, message: err.Error()}
	}
	if *whole != "" {
		// Checked before the project is made, so a bad name leaves nothing.
		for _, f := range strings.Split(*whole, ",") {
			if f = strings.TrimSpace(f); f == "" || strings.HasPrefix(f, ".") || strings.HasSuffix(f, ".") {
				return nil, &failure{code: codeUsage, message: fmt.Sprintf("-whole: %q is not a field name", f)}
			}
		}
		defer func() {
			if c.s.IsProject() {
				c.s.SetWhole(strings.Split(*whole, ","))
			}
		}()
	}
	if *timeline != "" {
		return runInitTimeline(c, *timeline)
	}
	rest := fs.Args()
	if len(rest) < 1 || len(rest) > 2 {
		return nil, errUsage
	}
	name := ""
	if len(rest) == 2 {
		name = rest[1]
	}
	var rate engine.Rate
	if *rateFlag != "" {
		var err error
		if rate, err = engine.ParseRate(*rateFlag); err != nil {
			return nil, &failure{code: codeUsage, message: err.Error()}
		}
	}
	v, err := c.s.Import(rest[0], name, rate)
	if err != nil {
		return nil, err
	}
	if c.json {
		return c.timeline("main", v), nil
	}
	c.printf("imported %s as one clip, saved as version %s on main\n", rest[0], short(v))
	c.show("main", v)
	return nil, nil
}

// runInitTimeline imports an existing timeline as version 1. The JSON is a
// snapshot (the same shape checkout prints and submit reads); only its clips
// are used. The clips' source files must be in the project folder.
func runInitTimeline(c *call, file string) (any, error) {
	data, err := c.read(file)
	if err != nil {
		return nil, err
	}
	snap, err := engine.ParseSnapshot(data)
	if err != nil {
		return nil, err
	}
	v, err := c.s.ImportTimeline(snap, "import timeline")
	if err != nil {
		return nil, err
	}
	if c.json {
		return c.timeline("main", v), nil
	}
	c.printf("imported %d clips, saved as version %s on main\n", len(c.s.Tree(v)), short(v))
	c.show("main", v)
	return nil, nil
}

func runServe(c *call) (any, error) {
	if c.json {
		return nil, &failure{code: codeUsage, message: "serve runs until stopped and prints no JSON"}
	}
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	addr := fs.String("addr", "localhost:8787", "where the pages are served")
	if err := fs.Parse(c.args); err != nil {
		return nil, &failure{code: codeUsage, message: err.Error()}
	}
	if _, _, err := net.SplitHostPort(*addr); err != nil {
		return nil, &failure{code: codeUsage, message: fmt.Sprintf("-addr %q is not host:port, such as localhost:8787", *addr)}
	}
	return nil, server.Serve(c.s.Root, *addr)
}

// runVersion needs no project; --version runs it too.
func runVersion(c *call) (any, error) {
	about := aboutDoc{Version: Version, Format: Format}
	if c.json {
		return about, nil
	}
	c.printf("takes %s (JSON format %d)\n", about.Version, about.Format)
	return nil, nil
}

// runCheck fails (exit 1, code damaged) when anything is wrong, and lists
// each problem.
func runCheck(c *call) (any, error) {
	r := c.s.Check()
	if len(r.Problems) > 0 {
		return nil, &failure{code: engine.Damaged, problems: r.Problems,
			message: fmt.Sprintf("found %d problem(s) in %d objects", len(r.Problems), r.Objects)}
	}
	if c.json {
		return checkDoc{OK: true, Objects: r.Objects, Problems: r.Problems, Unverified: r.Unverified}, nil
	}
	c.printf("checked %d objects: all match their hashes\n", r.Objects)
	if len(r.Unverified) > 0 {
		c.printf("not checked: %s. They are not files in the project folder and came with no media fingerprint, so takes cannot tell if they change\n",
			strings.Join(r.Unverified, ", "))
	}
	return nil, nil
}

// runWhole lists the fields that merge as one value, or sets them: the
// fields given replace the list, and -clear empties it.
func runWhole(c *call) (any, error) {
	fs := flag.NewFlagSet("whole", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	clear := fs.Bool("clear", false, "no field merges as one value")
	if err := fs.Parse(c.args); err != nil {
		return nil, &failure{code: codeUsage, message: err.Error()}
	}
	if *clear && fs.NArg() > 0 {
		return nil, &failure{code: codeUsage, message: "give fields, or -clear, not both"}
	}
	if *clear || fs.NArg() > 0 {
		if err := c.s.SetWhole(fs.Args()); err != nil {
			return nil, err
		}
	}
	fields := c.s.Whole()
	if c.json {
		return wholeDoc{Fields: fields}, nil
	}
	if len(fields) == 0 {
		c.printf("every field merges key by key\n")
	} else {
		c.printf("merged as one value: %s\n", strings.Join(fields, ", "))
	}
	return nil, nil
}
