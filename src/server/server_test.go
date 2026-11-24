package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"takes/engine"
)

// TestErrors checks that the API reports errors the way the command line
// does with --json: {"error": {"code", "message"}}, with a fitting status.
func TestErrors(t *testing.T) {
	h := Handler(t.TempDir() + "/") // an empty folder: not a project
	tests := []struct {
		method, path string
		header       bool
		status       int
		code         string
	}{
		{"GET", "/takes/api/state", false, http.StatusNotFound, "not_found"},
		{"POST", "/takes/api/approve?cut=kim", false, http.StatusForbidden, "forbidden"},
		{"GET", "/takes/api/nothing", false, http.StatusNotFound, ""},
	}
	for _, tc := range tests {
		r := httptest.NewRequest(tc.method, "http://localhost:8787"+tc.path, nil)
		if tc.header {
			r.Header.Set("X-Takes", "1")
		}
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, r)
		if rw.Code != tc.status {
			t.Errorf("%s %s: status %d, want %d", tc.method, tc.path, rw.Code, tc.status)
		}
		if tc.code == "" {
			continue
		}
		var body struct {
			Error struct{ Code, Message string }
		}
		if err := json.Unmarshal(rw.Body.Bytes(), &body); err != nil || body.Error.Code != tc.code || body.Error.Message == "" {
			t.Errorf("%s %s: body %s, want error code %q with a message", tc.method, tc.path, rw.Body, tc.code)
		}
	}
}

// TestGuard checks that the server answers only requests addressed to this
// machine, and only from its own pages.
func TestGuard(t *testing.T) {
	tests := []struct {
		hosts        []string
		host, origin string
		status       int
	}{
		{nil, "localhost:8787", "", http.StatusNotFound},
		{nil, "127.0.0.1:8787", "http://127.0.0.1:8787", http.StatusNotFound},
		{nil, "[::1]:8787", "", http.StatusNotFound},
		{nil, "evil.example:8787", "", http.StatusForbidden}, // a domain pointed at 127.0.0.1
		{nil, "localhost:8787", "http://evil.example", http.StatusForbidden},
		{nil, "192.168.1.5:8787", "", http.StatusForbidden},
		{[]string{"0.0.0.0"}, "192.168.1.5:8787", "", http.StatusNotFound},
		{[]string{"0.0.0.0"}, "evil.example:8787", "", http.StatusForbidden},
		{[]string{"studio.lan"}, "studio.lan:8787", "", http.StatusNotFound},
	}
	for _, tc := range tests {
		h := Handler(t.TempDir()+"/", tc.hosts...)
		r := httptest.NewRequest("GET", "http://"+tc.host+"/takes/api/state", nil)
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, r)
		if rw.Code != tc.status { // 404: let through, to a folder that is not a project
			t.Errorf("hosts %v, Host %s, Origin %q: status %d, want %d", tc.hosts, tc.host, tc.origin, rw.Code, tc.status)
		}
	}
}

// TestConflictsList checks that the API always sends conflicts as a list,
// [] when there are none, never null.
func TestConflictsList(t *testing.T) {
	root := t.TempDir() + "/"
	s := engine.Open(root)
	start := engine.Snapshot{Rate: engine.Rate{Num: 25, Den: 1}, Clips: []engine.SnapClip{
		{ID: "a", Kind: "video", Src: "media:1", Duration: 100, In: 0, Out: 50},
	}}
	if _, err := s.ImportTimeline(start, ""); err != nil {
		t.Fatal(err)
	}
	snap := s.Checkout(mustCut(t, s, "main"))
	snap.Clips[0].In = 10
	snap.Clips[0].Start = nil
	if _, err := s.Accept("kim", "trim a", snap); err != nil {
		t.Fatal(err)
	}
	h := Handler(root)
	for _, path := range []string{"/takes/api/approve?cut=kim", "/takes/api/state"} {
		method := "GET"
		if strings.Contains(path, "approve") {
			method = "POST"
		}
		r := httptest.NewRequest(method, "http://localhost"+path, nil)
		r.Header.Set("X-Takes", "1")
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, r)
		if rw.Code != http.StatusOK || strings.Contains(rw.Body.String(), `"conflicts":null`) {
			t.Errorf("%s: status %d\n%s", path, rw.Code, rw.Body)
		}
	}
}

func mustCut(t *testing.T, s engine.Store, name string) string {
	t.Helper()
	v, ok := s.Cut(name)
	if !ok {
		t.Fatalf("no cut %s", name)
	}
	return v
}

// TestMediaStaysInside checks that /takes/media sends only a video a cut
// plays, from inside the project folder: never another file on the machine.
func TestMediaStaysInside(t *testing.T) {
	root := t.TempDir() + "/"
	secret := t.TempDir() + "/secret.txt"
	os.WriteFile(secret, []byte("secret"), 0o644)
	os.WriteFile(root+"inside.mp4", []byte("video bytes"), 0o644)
	os.WriteFile(root+"unused.mp4", []byte("not in any cut"), 0o644)
	os.Symlink(secret, root+"link.mp4")
	s := engine.Open(root)
	if _, err := s.ImportTimeline(engine.Snapshot{Rate: engine.Rate{Num: 25, Den: 1}, Clips: []engine.SnapClip{
		{ID: "a", Kind: "video", Src: "inside.mp4", In: 0, Out: 50},
	}}, ""); err != nil {
		t.Fatal(err)
	}
	h := Handler(root)
	for src, want := range map[string]int{
		"inside.mp4": http.StatusOK, "unused.mp4": http.StatusNotFound, secret: http.StatusNotFound,
		"/etc/passwd": http.StatusNotFound, "../secret.txt": http.StatusNotFound, "link.mp4": http.StatusNotFound,
		".takes/project.json": http.StatusNotFound,
	} {
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, httptest.NewRequest("GET", "http://localhost/takes/media?src="+url.QueryEscape(src), nil))
		if rw.Code != want || (want != http.StatusOK && strings.Contains(rw.Body.String(), "secret")) {
			t.Errorf("src %s: status %d, want %d", src, rw.Code, want)
		}
	}
}
