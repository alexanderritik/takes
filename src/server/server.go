// Package server is the engine over HTTP: its commands as a JSON API, and
// the web pages.
//
//	/takes/                 overview: main, edit requests, every version
//	/takes/review?cut=      one edit request, before and after
//	/takes/library          every video in the project
//	/takes/guide            how to use it
//	/takes/api/...          checkout, submit, approve and friends, as JSON
//
// The pages only show what the engine says. They decide nothing.
package server

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"

	"takes/engine"
)

//go:embed web
var webFiles embed.FS

// site is one project served at one address.
type site struct {
	root string // the project folder
}

// Serve runs the server for the project in root until it fails.
func Serve(root, addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("%q is not host:port", addr)
	}
	fmt.Printf("project  %s\n", root)
	fmt.Printf("pages    http://%s/takes/\n", addr)
	return http.ListenAndServe(addr, Handler(root, host))
}

// Handler is the pages and the API for the project in root. It answers
// only requests addressed to this machine by name or address (localhost,
// or one of hosts), so a web page cannot reach it by pointing a domain of
// its own at 127.0.0.1, and only requests from its own pages.
func Handler(root string, hosts ...string) http.Handler {
	return guard(hosts, mux(root))
}

// guard refuses requests addressed to a host name that is not this
// machine's, and requests a browser sends from another site's page.
func guard(hosts []string, next http.Handler) http.Handler {
	allowed := map[string]bool{"localhost": true}
	anyIP := false
	for _, h := range hosts {
		if ip := net.ParseIP(h); h == "" || (ip != nil && ip.IsUnspecified()) {
			anyIP = true // listening everywhere: any address of this machine will do
		} else {
			allowed[strings.ToLower(h)] = true
		}
	}
	ok := func(host string) bool {
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.ToLower(strings.Trim(host, "[]"))
		ip := net.ParseIP(host)
		return allowed[host] || (ip != nil && (ip.IsLoopback() || anyIP))
	}
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		forbid := func(message string) {
			rw.Header().Set("Content-Type", "application/json")
			rw.WriteHeader(http.StatusForbidden)
			json.NewEncoder(rw).Encode(map[string]errorBody{"error": {Code: "forbidden", Message: message}})
		}
		if !ok(r.Host) {
			forbid(fmt.Sprintf("this server answers only requests to localhost, not to %q", r.Host))
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			if u, err := url.Parse(origin); err != nil || !strings.EqualFold(u.Host, r.Host) {
				forbid("requests from another site's pages are refused")
				return
			}
		}
		next.ServeHTTP(rw, r)
	})
}

func mux(root string) http.Handler {
	w := site{root}
	static, _ := fs.Sub(webFiles, "web")
	mux := http.NewServeMux()
	page := func(name string) http.HandlerFunc {
		return func(rw http.ResponseWriter, r *http.Request) { http.ServeFileFS(rw, r, static, name) }
	}
	mux.HandleFunc("GET /{$}", func(rw http.ResponseWriter, r *http.Request) { http.Redirect(rw, r, "/takes/", http.StatusFound) })
	mux.HandleFunc("GET /takes/{$}", page("history.html"))
	mux.HandleFunc("GET /takes/review", page("review.html"))
	mux.HandleFunc("GET /takes/library", page("library.html"))
	mux.HandleFunc("GET /takes/guide", page("guide.html"))
	mux.Handle("GET /takes/static/", http.StripPrefix("/takes/static/", http.FileServerFS(static)))

	mux.HandleFunc("GET /takes/api/state", w.api(getState))
	mux.HandleFunc("GET /takes/api/version", w.api(getVersion))
	mux.HandleFunc("GET /takes/api/clip", w.api(getClip))
	mux.HandleFunc("GET /takes/api/library", w.api(getLibrary))
	mux.HandleFunc("GET /takes/api/review", w.api(getReview))
	mux.HandleFunc("GET /takes/api/checkout", w.api(getCheckout))
	mux.HandleFunc("POST /takes/api/submit", w.api(postSubmit))
	mux.HandleFunc("POST /takes/api/approve", w.api(postApprove))
	mux.HandleFunc("POST /takes/api/update", w.api(postUpdate))
	mux.HandleFunc("POST /takes/api/close", w.api(postClose))

	mux.HandleFunc("GET /takes/media", w.serveMedia)
	return mux
}

// problem is an error to send, with its HTTP status and the same error code
// the command line uses (CLI.md).
type problem struct {
	status    int
	code      string
	text      string
	conflicts []engine.Conflict
}

func (p problem) Error() string { return p.text }

// refuse is a problem found by the server itself: 404 is not_found, anything
// else is invalid.
func refuse(status int, format string, a ...any) error {
	code := engine.Invalid
	if status == http.StatusNotFound {
		code = engine.NotFound
	}
	return problem{status: status, code: code, text: fmt.Sprintf(format, a...)}
}

// statusOf is the HTTP status for one of the engine's refusals.
var statusOf = map[string]int{
	engine.NotFound:      http.StatusNotFound,
	engine.Invalid:       http.StatusBadRequest,
	engine.NoChange:      http.StatusConflict,
	engine.AlreadyExists: http.StatusConflict,
	engine.StaleBase:     http.StatusConflict,
	engine.Busy:          http.StatusServiceUnavailable,
	engine.Damaged:       http.StatusInternalServerError,
	engine.OldFormat:     http.StatusConflict,
	engine.NoFFprobe:     http.StatusInternalServerError,
}

// errorBody is an error as the API sends it: the same shape as the command
// line's --json errors.
type errorBody struct {
	Code      string            `json:"code"`
	Message   string            `json:"message"`
	Conflicts []engine.Conflict `json:"conflicts,omitempty"`
}

// api wraps a handler that returns a value or an error, and sends either as
// JSON. Each request gets its own Store, like each command does.
func (w site) api(handle func(s engine.Store, r *http.Request) (any, error)) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		send := func(status int, v any) {
			rw.Header().Set("Content-Type", "application/json")
			rw.Header().Set("Cache-Control", "no-store")
			rw.WriteHeader(status)
			json.NewEncoder(rw).Encode(v)
		}
		fail := func(status int, body errorBody) { send(status, map[string]errorBody{"error": body}) }
		defer func() { // the store panics on a broken project; say so instead of hanging up
			if p := recover(); p != nil {
				err := engine.Recover(p)
				code := engine.CodeOf(err)
				if code == "" {
					code = "failed"
				}
				fail(http.StatusInternalServerError, errorBody{Code: code, Message: err.Error()})
			}
		}()
		// Another web site can make a browser send a plain POST here, but it
		// cannot add a header of its own to it.
		if r.Method == http.MethodPost && r.Header.Get("X-Takes") == "" {
			fail(http.StatusForbidden, errorBody{Code: "forbidden", Message: "requests that change things must carry the X-Takes header"})
			return
		}
		s := engine.Open(w.root)
		if s.IsProject() {
			if err := s.CheckFormat(); err != nil {
				fail(http.StatusConflict, errorBody{Code: engine.CodeOf(err), Message: err.Error()})
				return
			}
		}
		v, err := handle(s, r)
		var p problem
		switch {
		case err == nil:
			send(http.StatusOK, v)
		case errors.As(err, &p):
			fail(p.status, errorBody{p.code, p.text, p.conflicts})
		case engine.CodeOf(err) != "":
			fail(statusOf[engine.CodeOf(err)], errorBody{Code: engine.CodeOf(err), Message: err.Error()})
		default:
			fail(http.StatusInternalServerError, errorBody{Code: "failed", Message: err.Error()})
		}
	}
}

// versionOf turns a cut name or a version hash from a request into a version.
func versionOf(s engine.Store, ref string) (string, error) {
	if engine.IsHash(ref) && s.Has(ref) {
		return ref, nil
	}
	if engine.CutName.MatchString(ref) {
		if v, ok := s.Cut(ref); ok {
			return v, nil
		}
	}
	return "", refuse(http.StatusNotFound, "no cut or version %q", ref)
}

// ---- What the pages show ----

// RequestState is an edit request and whether it can be combined right now.
type RequestState struct {
	engine.Request
	Version   string            `json:"version"`
	Conflicts []engine.Conflict `json:"conflicts"`
}

func getState(s engine.Store, r *http.Request) (any, error) {
	main, ok := s.Cut("main")
	if !ok {
		return nil, refuse(http.StatusNotFound, "%s is not a project; run init first", s.Root)
	}
	requests := []RequestState{}
	for _, req := range s.Requests() {
		state := RequestState{Request: req, Conflicts: []engine.Conflict{}}
		state.Version, _ = s.Cut(req.Cut)
		if req.Status == "open" {
			state.Conflicts = append(state.Conflicts, s.ConflictsWithMain(req)...)
		}
		requests = append(requests, state)
	}
	tl := s.Timeline(main)
	return map[string]any{
		"project":  s.Name(),
		"rate":     s.Rate(),
		"main":     main,
		"clips":    s.Checkout(main).Clips,
		"length":   tl.Length(),
		"requests": requests,
		"history":  s.History(),
	}, nil
}

// getVersion describes one version: its timeline, and what it changed from
// the version before it.
func getVersion(s engine.Store, r *http.Request) (any, error) {
	v, err := versionOf(s, r.URL.Query().Get("v"))
	if err != nil {
		return nil, err
	}
	tl := s.Timeline(v)
	out := map[string]any{
		"hash": v, "version": s.Version(v), "clips": s.Checkout(v).Clips, "length": tl.Length(), "rate": s.Rate(),
		"changes": []string{}, "marks": map[string]string{},
	}
	if parents := s.Version(v).Parents; len(parents) > 0 {
		lines, _, _ := s.Changes(parents[0], v)
		out["changes"] = append([]string{}, lines...)
		_, out["marks"] = marks(s.Tree(parents[0]), s.Tree(v))
	}
	return out, nil
}

// getClip tells the story of one clip of a version: every change made to it,
// by whom, and the approval that brought each one in.
func getClip(s engine.Store, r *http.Request) (any, error) {
	v, err := versionOf(s, r.URL.Query().Get("v"))
	if err != nil {
		return nil, err
	}
	id := r.URL.Query().Get("id")
	changes := s.ClipHistory(v, id)
	if len(changes) == 0 {
		return nil, refuse(http.StatusNotFound, "no clip %q in that version or its history", id)
	}
	return changes, nil
}

// getLibrary lists every video main plays, and how much of each.
func getLibrary(s engine.Store, r *http.Request) (any, error) {
	main, ok := s.Cut("main")
	if !ok {
		return nil, refuse(http.StatusNotFound, "%s is not a project; run init first", s.Root)
	}
	type video struct {
		Src    string `json:"src"`
		Kind   string `json:"kind"`
		Length int64  `json:"length"` // frames, if takes can open the file or the editor said; else 0
		Size   int64  `json:"size"`   // bytes, if it is a file here
		Clips  int    `json:"clips"`  // clips of main that play it
		Used   int64  `json:"used"`   // frames of it that main plays
	}
	bySrc := map[string]*video{}
	var order []string
	for _, c := range s.Timeline(main).Ordered() {
		v, ok := bySrc[c.Src]
		if !ok {
			v = &video{Src: c.Src, Kind: c.Kind, Length: c.Duration}
			if file, ok := s.File(c.Src); ok {
				if seconds, err := engine.Duration(file); err == nil {
					v.Length = s.Rate().Frames(seconds)
				}
				if info, err := os.Stat(file); err == nil {
					v.Size = info.Size()
				}
			}
			bySrc[c.Src] = v
			order = append(order, c.Src)
		}
		v.Clips++
		v.Used += c.Out - c.In
	}
	slices.Sort(order)
	videos := []video{}
	for _, src := range order {
		videos = append(videos, *bySrc[src])
	}
	return map[string]any{"project": s.Name(), "rate": s.Rate(), "videos": videos}, nil
}

// marks says, for the review pages, which clips to point out on the timeline
// before a change and on the timeline after it.
func marks(a, b engine.Tree) (before, after map[string]string) {
	before, after = map[string]string{}, map[string]string{}
	for _, id := range engine.Changed(a, b) {
		_, inA := a[id]
		_, inB := b[id]
		switch {
		case !inB:
			before[id] = "removed"
		case !inA:
			after[id] = "added"
		default:
			before[id], after[id] = "changed", "changed"
		}
	}
	return before, after
}

// started finds the version a cut's author began from: the first one going
// back that the author did not make.
func started(s engine.Store, v, author string) string {
	for {
		ver := s.Version(v)
		if ver.Author != author || len(ver.Parents) != 1 {
			return v
		}
		v = ver.Parents[0]
	}
}

// getReview describes one edit request: what it changes, whether it
// conflicts with main, and the two timelines to play side by side.
func getReview(s engine.Store, r *http.Request) (any, error) {
	req, ok := s.Request(r.URL.Query().Get("cut"))
	if !ok {
		return nil, refuse(http.StatusNotFound, "no edit request for %q", r.URL.Query().Get("cut"))
	}
	mine, _ := s.Cut("main")
	theirs, _ := s.Cut(req.Cut)

	// An open request is shown against main as it is now. One that is already
	// combined is shown against the version its author started from.
	before := mine
	base, _ := s.MergeBase(mine, theirs)
	var conflicts []engine.Conflict
	afterTimeline := s.Timeline(theirs)
	if req.Status == "open" {
		merged, found := s.TryMerge(mine, theirs)
		conflicts = found
		if len(found) == 0 {
			afterTimeline = merged
		}
	} else {
		base = started(s, theirs, req.Cut)
		before = base
	}
	lines, _, _ := s.Changes(base, theirs)
	beforeMarks, afterMarks := marks(s.Tree(base), s.Tree(theirs))
	return map[string]any{
		"request": req, "base": base, "main": mine, "version": theirs, "rate": s.Rate(),
		"changes":   append([]string{}, lines...),
		"conflicts": append([]engine.Conflict{}, conflicts...),
		"undone":    s.Undone(mine, theirs),
		"before": map[string]any{
			"clips": s.Checkout(before).Clips, "length": s.Timeline(before).Length(),
			"marks": beforeMarks,
		},
		"after": map[string]any{
			"clips": afterTimeline.Snapshot("", s.Rate()).Clips, "length": afterTimeline.Length(),
			"marks": afterMarks,
		},
	}, nil
}

// ---- The engine's commands ----

func getCheckout(s engine.Store, r *http.Request) (any, error) {
	v, err := versionOf(s, r.URL.Query().Get("cut"))
	if err != nil {
		return nil, err
	}
	return s.Checkout(v), nil
}

// Submitted is the answer to a submit.
type Submitted struct {
	Cut     string   `json:"cut"`
	Version string   `json:"version"`
	Changes []string `json:"changes"`
	// SuggestedFrom is new clips that look like a clip the edit no longer
	// has (sent ID -> that clip). Takes did not rename them; an editor that
	// renamed a clip says so with "from".
	SuggestedFrom map[string]string `json:"suggested_from"`
}

func postSubmit(s engine.Store, r *http.Request) (any, error) {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, refuse(http.StatusBadRequest, "cannot read the timeline: %v", err)
	}
	snap, err := engine.ParseSnapshot(data)
	if err != nil {
		return nil, err
	}
	q := r.URL.Query()
	return submitted(s, q.Get("cut"), q.Get("title"), snap)
}

func submitted(s engine.Store, cut, title string, snap engine.Snapshot) (any, error) {
	if strings.TrimSpace(title) == "" {
		return nil, refuse(http.StatusBadRequest, "an edit request needs a title")
	}
	suggested := s.SuggestRenames(snap) // before Accept, which takes back the IDs "from" names
	v, err := s.Accept(cut, title, snap)
	if err != nil {
		return nil, err
	}
	lines, _, _ := s.Changes(snap.Base, v)
	return Submitted{cut, v, append([]string{}, lines...), suggested}, nil
}

// postApprove answers 409 with the conflicts when the request cannot be
// combined; main is then unchanged.
func postApprove(s engine.Store, r *http.Request) (any, error) {
	cut := r.URL.Query().Get("cut")
	a, err := s.Approve(cut)
	if err == nil && len(a.Conflicts) > 0 {
		return nil, problem{http.StatusConflict, "conflict", cut + " conflicts with main; main is unchanged", a.Conflicts}
	}
	return a, err
}

// postUpdate answers 409 with the conflicts when main cannot be combined
// into the request; the request is then unchanged.
func postUpdate(s engine.Store, r *http.Request) (any, error) {
	cut := r.URL.Query().Get("cut")
	u, err := s.Update(cut)
	if err == nil && len(u.Conflicts) > 0 {
		return nil, problem{http.StatusConflict, "conflict", cut + " conflicts with main; the request is unchanged", u.Conflicts}
	}
	return u, err
}

func postClose(s engine.Store, r *http.Request) (any, error) {
	cut := r.URL.Query().Get("cut")
	if err := s.Close(cut); err != nil {
		return nil, err
	}
	return map[string]string{"cut": cut, "status": "closed"}, nil
}

// ---- Video for the pages ----

// serveMedia sends a clip's video, when it is a file here, for the pages to
// play. Only a file some cut's timeline refers to is sent, never any other.
func (w site) serveMedia(rw http.ResponseWriter, r *http.Request) {
	s := engine.Open(w.root)
	src := r.URL.Query().Get("src")
	file, ok := s.File(src)
	if !ok || !used(s, src) {
		http.NotFound(rw, r)
		return
	}
	http.ServeFile(rw, r, file)
}

// used says whether the head of any cut plays src.
func used(s engine.Store, src string) bool {
	for _, v := range s.Cuts() {
		for _, c := range s.Timeline(v) {
			if c.Src == src {
				return true
			}
		}
	}
	return false
}
