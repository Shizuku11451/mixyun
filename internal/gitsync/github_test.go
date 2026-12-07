package gitsync

import (
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeGitHub is GitHub's API for one repository, octo/sync, kept in
// memory: enough of the repository, Git Data and contents endpoints for a
// sync.
type fakeGitHub struct {
	t   *testing.T
	srv *httptest.Server

	mu      sync.Mutex
	private bool
	token   string
	blobs   map[string][]byte
	trees   map[string][]Entry
	commits map[string]fakeCommit
	ref     string
	clock   time.Time
	// beforeMove runs before the branch moves, once, as another computer
	// pushing meanwhile does.
	beforeMove func()
	// fail answers the requests whose method and path start with its keys
	// with its status.
	fail map[string]int
	// requests counts the requests by method and path.
	requests map[string]int
}

type fakeCommit struct {
	tree    string
	parents []string
	message string
	date    time.Time
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	f := &fakeGitHub{t: t, private: true, token: "token", blobs: map[string][]byte{}, trees: map[string][]Entry{},
		commits: map[string]fakeCommit{}, clock: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), fail: map[string]int{}, requests: map[string]int{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

// remote is the repository as a computer with the token reaches it.
func (f *fakeGitHub) remote() *GitHub {
	return &GitHub{Owner: "octo", Name: "sync", Token: f.token, API: f.srv.URL, Client: f.srv.Client()}
}

func (f *fakeGitHub) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	route := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/repos/octo/sync")
	f.requests[route]++
	reply := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(v)
	}
	fail := func(status int, msg string) { reply(status, map[string]string{"message": msg}) }
	if r.Header.Get("Authorization") != "Bearer "+f.token {
		fail(401, "Bad credentials")
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/repos/octo/sync") {
		fail(404, "Not Found")
		return
	}
	for prefix, status := range f.fail {
		if strings.HasPrefix(route, prefix) {
			fail(status, "failing on purpose")
			return
		}
	}
	var in map[string]json.RawMessage
	if r.Body != nil {
		json.NewDecoder(r.Body).Decode(&in)
	}
	str := func(key string) string {
		var s string
		json.Unmarshal(in[key], &s)
		return s
	}
	switch {
	case route == "GET ":
		reply(200, map[string]any{"private": f.private, "default_branch": "main"})
	case route == "GET /git/ref/heads/main":
		if f.ref == "" {
			fail(409, "Git Repository is empty.")
			return
		}
		reply(200, map[string]any{"object": map[string]string{"sha": f.ref}})
	case strings.HasPrefix(route, "GET /git/commits/"):
		sha := strings.TrimPrefix(route, "GET /git/commits/")
		c, ok := f.commits[sha]
		if !ok {
			fail(404, "Not Found")
			return
		}
		reply(200, map[string]any{"sha": sha, "tree": map[string]string{"sha": c.tree}, "committer": map[string]any{"date": c.date}})
	case strings.HasPrefix(route, "GET /git/trees/"):
		entries, ok := f.trees[strings.TrimPrefix(route, "GET /git/trees/")]
		if !ok {
			fail(404, "Not Found")
			return
		}
		out := []map[string]string{}
		for _, e := range entries {
			out = append(out, map[string]string{"path": e.Path, "mode": e.Mode, "type": e.Type, "sha": e.SHA})
		}
		reply(200, map[string]any{"tree": out, "truncated": false})
	case strings.HasPrefix(route, "GET /git/blobs/"):
		data, ok := f.blobs[strings.TrimPrefix(route, "GET /git/blobs/")]
		if !ok {
			fail(404, "Not Found")
			return
		}
		reply(200, map[string]string{"content": base64.StdEncoding.EncodeToString(data), "encoding": "base64"})
	case route == "PUT /contents/"+ReadmeFile:
		if f.ref != "" {
			fail(422, "\"sha\" wasn't supplied.")
			return
		}
		data, _ := base64.StdEncoding.DecodeString(str("content"))
		sha := f.addBlob(data)
		tree := f.addTree([]Entry{{Path: ReadmeFile, Mode: "100644", Type: "blob", SHA: sha}})
		f.ref = f.addCommit(fakeCommit{tree: tree, message: str("message")})
		reply(201, map[string]any{"commit": map[string]string{"sha": f.ref}})
	case route == "POST /git/blobs":
		if f.ref == "" {
			fail(409, "Git Repository is empty.")
			return
		}
		data, err := base64.StdEncoding.DecodeString(str("content"))
		if err != nil || str("encoding") != "base64" {
			fail(422, "bad blob")
			return
		}
		reply(201, map[string]string{"sha": f.addBlob(data)})
	case route == "POST /git/trees":
		var entries []Entry
		var raw []struct{ Path, Mode, Type, SHA string }
		json.Unmarshal(in["tree"], &raw)
		for _, e := range raw {
			if _, ok := f.blobs[e.SHA]; e.Type == "blob" && !ok {
				fail(422, "tree.sha "+e.SHA+" is not a valid blob")
				return
			}
			entries = append(entries, Entry{Path: e.Path, Mode: e.Mode, Type: e.Type, SHA: e.SHA})
		}
		reply(201, map[string]string{"sha": f.addTree(entries)})
	case route == "POST /git/commits":
		var parents []string
		json.Unmarshal(in["parents"], &parents)
		reply(201, map[string]string{"sha": f.addCommit(fakeCommit{tree: str("tree"), parents: parents, message: str("message")})})
	case route == "PATCH /git/refs/heads/main":
		if move := f.beforeMove; move != nil {
			f.beforeMove = nil
			f.mu.Unlock()
			move()
			f.mu.Lock()
		}
		sha := str("sha")
		if c := f.commits[sha]; len(c.parents) != 1 || c.parents[0] != f.ref {
			fail(422, "Update is not a fast forward")
			return
		}
		f.ref = sha
		reply(200, map[string]any{"object": map[string]string{"sha": sha}})
	default:
		f.t.Errorf("the fake GitHub doesn't know %s", route)
		fail(404, "Not Found")
	}
}

func (f *fakeGitHub) addBlob(data []byte) string {
	sha := blobSHA(data)
	f.blobs[sha] = append([]byte(nil), data...)
	return sha
}

func (f *fakeGitHub) addTree(entries []Entry) string {
	data, _ := json.Marshal(entries)
	sum := sha1.Sum(append([]byte("tree"), data...))
	sha := hex.EncodeToString(sum[:])
	f.trees[sha] = entries
	return sha
}

func (f *fakeGitHub) addCommit(c fakeCommit) string {
	f.clock = f.clock.Add(time.Minute)
	c.date = f.clock
	sum := sha1.Sum(fmt.Appendf(nil, "%s %v %s %v", c.tree, c.parents, c.message, c.date))
	sha := hex.EncodeToString(sum[:])
	f.commits[sha] = c
	return sha
}

// file returns the file p of the branch's commit, and whether it has it.
func (f *fakeGitHub) file(p string) ([]byte, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ref == "" {
		return nil, false
	}
	for _, e := range f.trees[f.commits[f.ref].tree] {
		if e.Path == p {
			return f.blobs[e.SHA], true
		}
	}
	return nil, false
}

// head returns the commit the branch points at.
func (f *fakeGitHub) head() (string, fakeCommit) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ref, f.commits[f.ref]
}

func TestParseRepo(t *testing.T) {
	for in, want := range map[string]string{
		"octo/sync":                         "octo/sync",
		" octo/sync ":                       "octo/sync",
		"https://github.com/octo/sync":      "octo/sync",
		"https://github.com/octo/sync.git":  "octo/sync",
		"github.com/octo/my.music/":         "octo/my.music",
		"git@github.com:octo/sync.git":      "octo/sync",
		"octo":                              "",
		"octo/sync/tree/main":               "",
		"octo/..":                           "",
		"-octo/sync":                        "",
		"https://gitlab.com/octo/sync":      "",
		"octo/sync?tab=readme-ov-file#sync": "",
	} {
		owner, name, ok := ParseRepo(in)
		got := ""
		if ok {
			got = owner + "/" + name
		}
		if got != want {
			t.Errorf("ParseRepo(%q) = %q, want %q", in, got, want)
		}
	}
}
