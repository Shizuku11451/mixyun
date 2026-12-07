package gitsync

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// computer is a data folder that syncs through the fake GitHub.
type computer struct {
	t    *testing.T
	gh   *fakeGitHub
	sync *Syncer
	// clock is the time of this computer's writes and syncs, which goes on
	// a minute each.
	clock time.Time
}

func newComputer(t *testing.T, gh *fakeGitHub, name string) *computer {
	c := &computer{t: t, gh: gh, clock: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	c.sync = &Syncer{Dir: t.TempDir(), Remote: gh.remote(), Queue: true, Computer: name, Now: func() time.Time { return c.clock }}
	return c
}

// write writes the file p of the data folder, as of now: after the last
// commit, which a merge orders changes by.
func (c *computer) write(p, data string) {
	c.t.Helper()
	abs := filepath.Join(c.sync.Dir, filepath.FromSlash(p))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(data), 0o644); err != nil {
		c.t.Fatal(err)
	}
	_, head := c.gh.head()
	at := head.date.Add(time.Hour)
	if err := os.Chtimes(abs, at, at); err != nil {
		c.t.Fatal(err)
	}
}

func (c *computer) read(p string) string {
	c.t.Helper()
	data, err := os.ReadFile(filepath.Join(c.sync.Dir, filepath.FromSlash(p)))
	if err != nil {
		c.t.Fatal(err)
	}
	return string(data)
}

func (c *computer) has(p string) bool {
	_, err := os.Stat(filepath.Join(c.sync.Dir, filepath.FromSlash(p)))
	return err == nil
}

func (c *computer) run() Result {
	c.t.Helper()
	c.clock = c.clock.Add(time.Minute)
	res, err := c.sync.Sync(context.Background())
	if err != nil {
		c.t.Fatalf("syncing %s: %v", c.sync.Computer, err)
	}
	return res
}

// library is a library.json liking the songs ids, the last liked first.
func library(liked ...string) string {
	type track struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	d := struct {
		Liked     []track `json:"liked"`
		Playlists []any   `json:"playlists"`
	}{Liked: []track{}, Playlists: []any{}}
	for _, id := range liked {
		d.Liked = append(d.Liked, track{ID: id, Title: "Song " + id})
	}
	data, _ := json.MarshalIndent(d, "", "  ")
	return string(data)
}

// liked are the IDs of the songs a library.json likes.
func liked(t *testing.T, data string) []string {
	t.Helper()
	var d struct {
		Liked []struct {
			ID string `json:"id"`
		} `json:"liked"`
	}
	if err := json.Unmarshal([]byte(data), &d); err != nil {
		t.Fatalf("library.json doesn't read: %v\n%s", err, data)
	}
	ids := []string{}
	for _, x := range d.Liked {
		ids = append(ids, x.ID)
	}
	return ids
}

func TestSyncFillsAnEmptyRepository(t *testing.T) {
	gh := newFakeGitHub(t)
	a := newComputer(t, gh, "laptop")
	a.write(LibraryFile, library("a"))
	a.write(SettingsFile, `{"theme": "aurora", "musicFolders": ["/home/me/Music"], "volume": 0.4}`)
	a.write("addons/lyrics-plus/plugin.json", `{"id": "lyrics-plus"}`)
	a.write("downloads/song.opus", "audio")
	a.write("spotify-token.json", `{"token": "secret"}`)
	res := a.run()
	if !res.First {
		t.Error("the first sync isn't told as one")
	}
	if data, ok := gh.file(LibraryFile); !ok || !slices.Equal(liked(t, string(data)), []string{"a"}) {
		t.Errorf("the repository's library.json is %q", data)
	}
	if _, ok := gh.file(ReadmeFile); !ok {
		t.Error("the repository has no README")
	}
	if _, ok := gh.file("addons/lyrics-plus/plugin.json"); !ok {
		t.Error("the add-on didn't sync")
	}
	for _, p := range []string{"downloads/song.opus", "spotify-token.json"} {
		if _, ok := gh.file(p); ok {
			t.Errorf("%s went into the repository", p)
		}
	}
	settings, _ := gh.file(SettingsFile)
	if s := string(settings); strings.Contains(s, "musicFolders") || strings.Contains(s, "volume") || !strings.Contains(s, "aurora") {
		t.Errorf("the repository's settings.json is %s", s)
	}
	if sha, c := gh.head(); res.Commit != sha || !strings.HasPrefix(c.message, "Sync from laptop") {
		t.Errorf("the sync is at %s, the branch at %s, %q", res.Commit, sha, c.message)
	}
	// A sync with nothing new commits nothing.
	before, _ := gh.head()
	if res := a.run(); len(res.Pushed) > 0 || len(res.Pulled) > 0 {
		t.Errorf("a sync with nothing new pushed %v and pulled %v", res.Pushed, res.Pulled)
	}
	if after, _ := gh.head(); after != before {
		t.Error("a sync with nothing new committed")
	}
}

func TestSyncMergesTwoComputers(t *testing.T) {
	gh := newFakeGitHub(t)
	a, b := newComputer(t, gh, "laptop"), newComputer(t, gh, "desktop")
	a.write(LibraryFile, library("x"))
	a.write(SettingsFile, `{"theme": "aurora", "musicFolders": ["/a"]}`)
	a.run()
	// The desktop joins: it takes the laptop's settings, and keeps its
	// own music folders.
	b.write(LibraryFile, library("y"))
	b.write(SettingsFile, `{"theme": "mix", "musicFolders": ["/b"]}`)
	b.run()
	if got := liked(t, b.read(LibraryFile)); !slices.Equal(got, []string{"x", "y"}) {
		t.Errorf("the desktop likes %v, want [x y]: the laptop's song where the repository has it", got)
	}
	var s map[string]any
	if err := json.Unmarshal([]byte(b.read(SettingsFile)), &s); err != nil {
		t.Fatal(err)
	}
	if s["theme"] != "aurora" || s["musicFolders"].([]any)[0] != "/b" {
		t.Errorf("the desktop's settings are %v", s)
	}
	a.run()
	if got := liked(t, a.read(LibraryFile)); !slices.Equal(got, []string{"x", "y"}) {
		t.Errorf("the laptop likes %v, want [x y]", got)
	}
	// Each changes something else, before syncing again.
	a.write(LibraryFile, library("z", "x", "y"))
	b.write(LibraryFile, library("y"))
	b.write(SettingsFile, `{"theme": "mix", "musicFolders": ["/b"]}`)
	b.run()
	a.run()
	b.run()
	for _, c := range []*computer{a, b} {
		if got := liked(t, c.read(LibraryFile)); !slices.Equal(got, []string{"z", "y"}) {
			t.Errorf("the %s likes %v, want [z y]: x was unliked on the desktop, z liked on the laptop", c.sync.Computer, got)
		}
		if !strings.Contains(c.read(SettingsFile), `"mix"`) {
			t.Errorf("the %s didn't take the theme changed on the desktop: %s", c.sync.Computer, c.read(SettingsFile))
		}
	}
	if !strings.Contains(a.read(SettingsFile), `"/a"`) {
		t.Errorf("the laptop lost its music folders: %s", a.read(SettingsFile))
	}
}

func TestSyncCarriesARemoval(t *testing.T) {
	gh := newFakeGitHub(t)
	a, b := newComputer(t, gh, "laptop"), newComputer(t, gh, "desktop")
	a.write("mix-covers/one.jpg", "cover")
	a.write("addons/old/plugin.json", `{"id": "old"}`)
	a.write(LibraryFile, library("x"))
	a.run()
	b.run()
	if !b.has("mix-covers/one.jpg") || !b.has("addons/old/plugin.json") {
		t.Fatal("the desktop didn't take the laptop's files")
	}
	os.Remove(filepath.Join(a.sync.Dir, "mix-covers", "one.jpg"))
	os.RemoveAll(filepath.Join(a.sync.Dir, "addons", "old"))
	res := a.run()
	if !slices.Contains(res.Pushed, "mix-covers/one.jpg") {
		t.Errorf("the removal wasn't pushed: %v", res.Pushed)
	}
	b.run()
	if b.has("mix-covers/one.jpg") || b.has("addons/old/plugin.json") {
		t.Error("the files removed on the laptop stay on the desktop")
	}
}

// TestSyncKeepsALostCoreFile has a computer whose library.json is gone,
// as the app keeps one that didn't read aside: the repository's comes
// back, rather than the library going on every computer.
func TestSyncKeepsALostCoreFile(t *testing.T) {
	gh := newFakeGitHub(t)
	a, b := newComputer(t, gh, "laptop"), newComputer(t, gh, "desktop")
	a.write(LibraryFile, library("x"))
	a.run()
	b.run()
	os.Remove(filepath.Join(a.sync.Dir, LibraryFile))
	a.run()
	if !a.has(LibraryFile) || !slices.Equal(liked(t, a.read(LibraryFile)), []string{"x"}) {
		t.Error("the library didn't come back from the repository")
	}
	if _, ok := gh.file(LibraryFile); !ok {
		t.Error("the library went from the repository")
	}
}

func TestSyncRetriesWhenTheBranchMoved(t *testing.T) {
	gh := newFakeGitHub(t)
	a, b := newComputer(t, gh, "laptop"), newComputer(t, gh, "desktop")
	a.write(LibraryFile, library("x"))
	a.run()
	b.run()
	a.write(LibraryFile, library("a", "x"))
	b.write(LibraryFile, library("b", "x"))
	// The desktop pushes while the laptop's sync is under way.
	gh.beforeMove = func() { b.run() }
	a.run()
	if got := liked(t, a.read(LibraryFile)); !slices.Contains(got, "a") || !slices.Contains(got, "b") {
		t.Errorf("the laptop likes %v after the retry, want a and b", got)
	}
	data, _ := gh.file(LibraryFile)
	if got := liked(t, string(data)); !slices.Contains(got, "a") || !slices.Contains(got, "b") {
		t.Errorf("the repository likes %v, want a and b", got)
	}
	if gh.requests["PATCH /git/refs/heads/main"] < 3 {
		t.Errorf("the branch was moved %d times, want the desktop's and the laptop's two tries", gh.requests["PATCH /git/refs/heads/main"])
	}
}

func TestFailedSyncLeavesTheDataFolder(t *testing.T) {
	gh := newFakeGitHub(t)
	a, b := newComputer(t, gh, "laptop"), newComputer(t, gh, "desktop")
	a.write(LibraryFile, library("x"))
	a.run()
	b.write(LibraryFile, library("y"))
	gh.fail["POST /git/commits"] = 500
	if _, err := b.sync.Sync(context.Background()); err == nil {
		t.Fatal("the sync went through a failing GitHub")
	}
	if got := liked(t, b.read(LibraryFile)); !slices.Equal(got, []string{"y"}) {
		t.Errorf("a failed sync changed the library: %v", got)
	}
	if b.has(BaseDir) {
		t.Error("a failed sync kept a copy of a sync")
	}
	delete(gh.fail, "POST /git/commits")
	b.run()
	if got := liked(t, b.read(LibraryFile)); !slices.Equal(got, []string{"x", "y"}) {
		t.Errorf("the desktop likes %v after syncing again, want [x y]", got)
	}
}

func TestSyncRefusesAPublicRepository(t *testing.T) {
	gh := newFakeGitHub(t)
	gh.private = false
	a := newComputer(t, gh, "laptop")
	a.write(LibraryFile, library("x"))
	if _, err := a.sync.Sync(context.Background()); !errors.Is(err, ErrPublic) {
		t.Errorf("syncing through a public repository: %v, want ErrPublic", err)
	}
	if gh.requests["POST /git/blobs"] > 0 || gh.requests["PUT /contents/"+ReadmeFile] > 0 {
		t.Error("the sync wrote to a public repository")
	}
}

func TestSyncTellsABadToken(t *testing.T) {
	gh := newFakeGitHub(t)
	a := newComputer(t, gh, "laptop")
	a.sync.Remote.(*GitHub).Token = "wrong"
	if _, err := a.sync.Sync(context.Background()); !errors.Is(err, ErrBadToken) {
		t.Errorf("syncing with a wrong token: %v, want ErrBadToken", err)
	}
	gh.fail["GET "] = 404
	a.sync.Remote.(*GitHub).Token = "token"
	if _, err := a.sync.Sync(context.Background()); !errors.Is(err, ErrNoRepo) {
		t.Errorf("syncing through a repository the token can't see: %v, want ErrNoRepo", err)
	}
}

func TestSyncKeepsBothCopiesOfAConflict(t *testing.T) {
	gh := newFakeGitHub(t)
	a, b := newComputer(t, gh, "laptop"), newComputer(t, gh, "desktop")
	a.write("addons/notes/.storage.json", `{"note": "base"}`)
	a.run()
	b.run()
	a.write("addons/notes/.storage.json", `{"note": "laptop"}`)
	a.run()
	b.write("addons/notes/.storage.json", `{"note": "desktop"}`)
	res := b.run()
	if len(res.Conflicts) != 1 {
		t.Fatalf("conflicts: %v, want the add-on's file", res.Conflicts)
	}
	c := res.Conflicts[0]
	if c.Path != "addons/notes/.storage.json" || !strings.HasPrefix(c.Kept, ConflictsDir+"/") {
		t.Errorf("the conflict is %+v", c)
	}
	// The desktop changed it last.
	if got := b.read("addons/notes/.storage.json"); !strings.Contains(got, "desktop") {
		t.Errorf("the desktop's copy is %s", got)
	}
	if got := b.read(c.Kept); !strings.Contains(got, "laptop") {
		t.Errorf("the copy kept aside is %s", got)
	}
}

func TestPreviewWritesNothing(t *testing.T) {
	gh := newFakeGitHub(t)
	a, b := newComputer(t, gh, "laptop"), newComputer(t, gh, "desktop")
	a.write(LibraryFile, library("x"))
	a.run()
	b.write(LibraryFile, library("y"))
	before, _ := gh.head()
	res, err := b.sync.Preview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !res.First || !slices.Contains(res.Pulled, LibraryFile) || !slices.Contains(res.Pushed, LibraryFile) {
		t.Errorf("the preview tells %+v", res)
	}
	if after, _ := gh.head(); after != before {
		t.Error("the preview committed")
	}
	if got := liked(t, b.read(LibraryFile)); !slices.Equal(got, []string{"y"}) {
		t.Errorf("the preview changed the library: %v", got)
	}
}

func TestSyncLeavesTheQueueWhenAsked(t *testing.T) {
	gh := newFakeGitHub(t)
	a, b := newComputer(t, gh, "laptop"), newComputer(t, gh, "desktop")
	a.write(QueueFile, `{"tracks": ["laptop"]}`)
	a.run()
	b.sync.Queue = false
	b.write(QueueFile, `{"tracks": ["desktop"]}`)
	b.write(LibraryFile, library("y"))
	b.run()
	if got := b.read(QueueFile); !strings.Contains(got, "desktop") {
		t.Errorf("the desktop's queue is %s", got)
	}
	if data, _ := gh.file(QueueFile); !strings.Contains(string(data), "laptop") {
		t.Errorf("the repository's queue is %s", data)
	}
}

func TestSyncHoldsFiles(t *testing.T) {
	gh := newFakeGitHub(t)
	a, b := newComputer(t, gh, "laptop"), newComputer(t, gh, "desktop")
	a.write(QueueFile, `{"tracks": ["one"]}`)
	a.run()
	b.run()
	a.write(QueueFile, `{"tracks": ["two"]}`)
	a.run()
	// While the app runs, the desktop leaves its queue alone.
	b.sync.Hold = func(p string) bool { return p == QueueFile }
	b.write(LibraryFile, library("y"))
	b.run()
	if got := b.read(QueueFile); !strings.Contains(got, "one") {
		t.Errorf("a held queue changed: %s", got)
	}
	if data, _ := gh.file(QueueFile); !strings.Contains(string(data), "two") {
		t.Errorf("the repository's queue went: %s", data)
	}
	// As it starts again, it takes the laptop's: its own didn't change
	// since the last sync that held it.
	b.sync.Hold = nil
	b.run()
	if got := b.read(QueueFile); !strings.Contains(got, "two") {
		t.Errorf("the desktop's queue is %s, want the laptop's", got)
	}
}

// TestSyncMergesAgainWhenAFileChanged has the app like a song while a
// sync merges the library: the sync merges again, and the like stays.
func TestSyncMergesAgainWhenAFileChanged(t *testing.T) {
	gh := newFakeGitHub(t)
	a, b := newComputer(t, gh, "laptop"), newComputer(t, gh, "desktop")
	a.write(LibraryFile, library("x"))
	a.run()
	b.write(LibraryFile, library("y"))
	prepared, changed := 0, false
	b.sync.Prepare = func() error { prepared++; return nil }
	b.sync.Write = func(p string, was, data []byte) error {
		if p == LibraryFile && !changed {
			changed = true
			b.write(LibraryFile, library("z", "y"))
		}
		return b.sync.WriteFile(p, was, data)
	}
	b.run()
	if got := liked(t, b.read(LibraryFile)); !slices.Contains(got, "x") || !slices.Contains(got, "z") {
		t.Errorf("the desktop likes %v, want x from the laptop and z, liked during the sync", got)
	}
	data, _ := gh.file(LibraryFile)
	if got := liked(t, string(data)); !slices.Contains(got, "z") {
		t.Errorf("the repository likes %v, want z too", got)
	}
	if prepared != 2 {
		t.Errorf("Prepare ran %d times, want once a try", prepared)
	}
}

// TestSyncTakesAnEmptyFileForNone has a new install, whose play log is an
// empty file, join a repository: the file gives the repository nothing,
// and takes the other computer's.
func TestSyncTakesAnEmptyFileForNone(t *testing.T) {
	gh := newFakeGitHub(t)
	a, b := newComputer(t, gh, "laptop"), newComputer(t, gh, "desktop")
	a.write(PlaysFile, `{"at":"2026-12-01T09:00:00Z","id":"x"}`+"\n")
	a.run()
	b.write(PlaysFile, "")
	res, err := b.sync.Preview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(res.Pushed, PlaysFile) {
		t.Errorf("an empty play log gives the repository something: %v", res.Pushed)
	}
	b.run()
	if got := b.read(PlaysFile); !strings.Contains(got, `"x"`) {
		t.Errorf("the desktop's play log is %q", got)
	}
}
