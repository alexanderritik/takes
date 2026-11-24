// takes: git-style version control for a video's timeline.
//
// The engine does not edit video. Agents and people edit in an editor; the
// engine hands them the current timeline (checkout), receives their edited
// timeline back (submit) as an edit request, shows the owner what changed
// (review), and combines approved requests into main (approve).
//
//	cmd/takes/      this entry point
//	internal/cli/  the command line: one function per command
//	engine/        the engine: timeline, store, compare, merge, provenance
//	server/        the same commands over HTTP, and the web pages (server/web)
//	docs/ALGORITHMS.md  the algorithms used and why
//
// Run testdata/aladdin/story.sh to see all of it in order.
package main

import (
	"os"

	"takes/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
