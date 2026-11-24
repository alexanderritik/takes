package cli

import (
	"fmt"
	"maps"
	"slices"

	"takes/engine"
)

// The edit-request loop: an agent checks out and submits; the owner lists,
// reviews and approves.

// runCheckout prints the snapshot as JSON with or without --json: it is
// what an editor edits and hands back to submit.
func runCheckout(c *call) (any, error) {
	v, err := c.head(c.arg(0, "main"))
	if err != nil {
		return nil, err
	}
	snap := c.s.Checkout(v)
	if c.json {
		return snap, nil
	}
	writeJSON(c.out, snap)
	return nil, nil
}

// runSubmit reads the edited timeline from a file, or from stdin when the
// file is "-" or left out.
func runSubmit(c *call) (any, error) {
	if err := c.need(2); err != nil {
		return nil, err
	}
	name, title, file := c.args[0], c.args[1], c.arg(2, "-")
	reject := func(err error) error {
		code := engine.CodeOf(err)
		if code == "" {
			code = engine.Invalid
		}
		return &failure{code: code, message: err.Error(),
			human: fmt.Sprintf("REJECTED %s: %v (nothing was changed)", name, err)}
	}
	data, err := c.read(file)
	if err != nil {
		return nil, err
	}
	snap, err := engine.ParseSnapshot(data)
	if err != nil {
		return nil, reject(err)
	}
	suggested := c.s.SuggestRenames(snap) // before Accept, which takes back the IDs "from" names
	v, err := c.s.Accept(name, title, snap)
	if err != nil {
		return nil, reject(err)
	}
	if c.json {
		return submitDoc{Cut: name, Version: v, Base: snap.Base, Title: title, Changes: c.changes(snap.Base, v), SuggestedFrom: suggested}, nil
	}
	c.printf("%s submitted version %s: %s\n", name, short(v), title)
	c.compare(snap.Base, v)
	for _, sent := range slices.Sorted(maps.Keys(suggested)) {
		c.printf("  hint: new clip %s plays part of %s, which is gone, so it was recorded as %s removed and %s added. If your editor renamed %s, send \"from\": %q on the clip, and it keeps %s's ID and history\n",
			sent, suggested[sent], suggested[sent], sent, suggested[sent], suggested[sent], suggested[sent])
	}
	return nil, nil
}

// runRevert takes main back to an earlier version. The version is a commit id
// from the log (a full hash or a short prefix). An optional message says why;
// without one the engine records "revert main to <id>".
func runRevert(c *call) (any, error) {
	if err := c.need(1); err != nil {
		return nil, err
	}
	version, ok := c.s.Find(c.args[0])
	if !ok {
		return nil, notFound("no version, or more than one, starts with %q; copy a longer hash from takes log", c.args[0])
	}
	was, err := c.head("main")
	if err != nil {
		return nil, err
	}
	v, err := c.s.Revert("main", version, "owner", c.arg(1, ""))
	if err != nil {
		return nil, err
	}
	if c.json {
		return revertDoc{Cut: "main", Version: v, RevertsTo: version, Message: c.s.Version(v).Message, Changes: c.changes(was, v)}, nil
	}
	c.printf("reverted main to %s as version %s: %s\n", short(version), short(v), c.s.Version(v).Message)
	c.compare(was, v)
	return nil, nil
}

// request describes an edit request as it stands against main right now.
func (c *call) request(r engine.Request) requestDoc {
	d := requestDoc{Cut: r.Cut, Title: r.Title, Status: r.Status, Conflicts: []engine.Conflict{}}
	d.Version, _ = c.s.Cut(r.Cut)
	if r.Status == "open" {
		d.Conflicts = append(d.Conflicts, c.s.ConflictsWithMain(r)...)
		d.CanMerge = len(d.Conflicts) == 0
	}
	return d
}

func runRequests(c *call) (any, error) {
	list := []requestDoc{}
	for _, r := range c.s.Requests() {
		list = append(list, c.request(r))
	}
	if c.json {
		return requestsDoc{list}, nil
	}
	for _, r := range list {
		state := r.Status
		if r.Status == "open" {
			state = "open, can merge"
			if !r.CanMerge {
				state = "open, CONFLICT"
			}
		}
		c.printf("  %-8s %-16s %s\n", r.Cut, state, r.Title)
	}
	return nil, nil
}

// runReview is a dry run of approve. A conflict is part of what it reports,
// not a failure: it exits 0 and says can_merge false.
func runReview(c *call) (any, error) {
	if err := c.need(1); err != nil {
		return nil, err
	}
	r, ok := c.s.Request(c.args[0])
	if !ok {
		return nil, notFound("no edit request for %q", c.args[0])
	}
	mine, err := c.head("main")
	if err != nil {
		return nil, err
	}
	theirs, err := c.head(r.Cut)
	if err != nil {
		return nil, err
	}
	base, _ := c.s.MergeBase(mine, theirs)
	merged, conflicts := c.s.TryMerge(mine, theirs)
	undone := c.s.Undone(mine, theirs)
	if c.json {
		d := reviewDoc{requestDoc: c.request(r), Base: base, Main: mine,
			Changes: c.changes(base, theirs), LengthNow: c.s.Timeline(mine).Length(), Undone: undone}
		// review answers for main as it is now, whatever the request's status
		d.Conflicts = append([]engine.Conflict{}, conflicts...)
		d.CanMerge = r.Status == "open" && len(conflicts) == 0
		if len(conflicts) == 0 {
			length := merged.Length()
			d.LengthIfApproved = &length
		}
		return d, nil
	}
	c.printf("edit request %s: %s (%s)\n", r.Cut, r.Title, r.Status)
	c.printf("started from %s, main is now %s\n", short(base), short(mine))
	c.compare(base, theirs)
	for _, conflict := range conflicts {
		c.printf("  CONFLICT with main: %s\n", conflict.Message)
	}
	c.warnUndone(undone, "will not")
	if len(conflicts) == 0 {
		c.printf("  length if approved: %d -> %d frames\n", c.s.Timeline(mine).Length(), merged.Length())
	}
	return nil, nil
}

// runApprove fails with a conflict (exit 4) when the request cannot be
// combined; main is then unchanged.
func runApprove(c *call) (any, error) {
	if err := c.need(1); err != nil {
		return nil, err
	}
	cut := c.args[0]
	a, err := c.s.Approve(cut)
	if err != nil {
		return nil, err
	}
	if len(a.Conflicts) > 0 {
		return nil, &failure{code: codeConflict, conflicts: a.Conflicts,
			message: fmt.Sprintf("%s conflicts with main; main is unchanged", cut),
			human:   fmt.Sprintf("%s not approved, main is unchanged", cut)}
	}
	if c.json {
		return approveDoc{Cut: cut, Version: a.Version, Base: a.Base, Merged: a.Merged, Undone: a.Undone}, nil
	}
	if a.Merged {
		c.printf("approved %s: merged with main (common ancestor %s) as version %s\n", cut, short(a.Base), short(a.Version))
	} else {
		c.printf("approved %s: main had not changed, so it now points at %s\n", cut, short(a.Version))
	}
	c.warnUndone(a.Undone, "did not")
	c.show("main", a.Version)
	return nil, nil
}

// runUpdate merges what main gained into a request, so that it can be
// approved without a conflict, or so the conflict shows now. It fails with
// a conflict (exit 4) and changes nothing when the two cannot be combined.
func runUpdate(c *call) (any, error) {
	if err := c.need(1); err != nil {
		return nil, err
	}
	cut := c.args[0]
	u, err := c.s.Update(cut)
	if err != nil {
		return nil, err
	}
	if len(u.Conflicts) > 0 {
		return nil, &failure{code: codeConflict, conflicts: u.Conflicts,
			message: fmt.Sprintf("%s conflicts with main; the request is unchanged. Check out main, redo the edit on top of it, and submit it to %s again", cut, cut),
			human:   fmt.Sprintf("%s not updated, the request is unchanged; check out main, redo the edit on top of it, and submit it to %s again", cut, cut)}
	}
	if c.json {
		return updateDoc{Cut: cut, Version: u.Version, Base: u.Base, Merged: u.Merged}, nil
	}
	c.printf("updated %s with main as version %s\n", cut, short(u.Version))
	c.compare(u.Base, u.Version)
	return nil, nil
}

func runClose(c *call) (any, error) {
	if err := c.need(1); err != nil {
		return nil, err
	}
	if err := c.s.Close(c.args[0]); err != nil {
		return nil, err
	}
	if c.json {
		return closeDoc{Cut: c.args[0], Status: "closed"}, nil
	}
	c.printf("closed %s; its versions stay in the history\n", c.args[0])
	return nil, nil
}

// warnUndone says which of a request's edits a revert took off main, and
// that approving does not bring them back (verb: "will not" or "did not").
func (c *call) warnUndone(undone []engine.Undone, verb string) {
	for _, u := range undone {
		c.printf("  WARNING: %s's edit %s (%s) was undone on main by revert %s; approving %s bring it back. To have it again, check out main, redo the edit, and submit it\n",
			u.Author, short(u.Version), u.Message, short(u.RevertedBy), verb)
	}
}
