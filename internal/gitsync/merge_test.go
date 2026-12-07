package gitsync

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// ids are the IDs of the items of the list at key of a merged JSON
// object, or of the songs of its playlist id, when id isn't "".
func ids(t *testing.T, data []byte, key, playlist string) []string {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("the merge doesn't read: %v\n%s", err, data)
	}
	list, err := items(m[key])
	if err != nil {
		t.Fatal(err)
	}
	if playlist != "" {
		for _, p := range list {
			if field(p, "id") == playlist {
				var o map[string]json.RawMessage
				json.Unmarshal(p, &o)
				list, _ = items(o["tracks"])
				break
			}
		}
	}
	out := []string{}
	for _, x := range list {
		out = append(out, field(x, "id"))
	}
	return out
}

func mustMerge(t *testing.T, merge func(b, l, r []byte) ([]byte, error), b, l, r string) []byte {
	t.Helper()
	var base []byte
	if b != "" {
		base = []byte(b)
	}
	out, err := merge(base, []byte(l), []byte(r))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMergePlaylists(t *testing.T) {
	base := `{"playlists": [{"id": "p", "title": "Road", "updated": "2026-12-01T09:00:00Z", "tracks": [{"id": "1"}, {"id": "2"}, {"id": "3"}]}]}`
	// This computer adds a song and removes 2; the repository adds
	// another, renames the playlist, and changes 3.
	local := `{"playlists": [{"id": "p", "title": "Road", "updated": "2026-12-01T10:00:00Z", "tracks": [{"id": "1"}, {"id": "3"}, {"id": "4"}]}]}`
	remote := `{"playlists": [{"id": "p", "title": "Road trip", "updated": "2026-12-01T11:00:00Z", "tracks": [{"id": "1"}, {"id": "5"}, {"id": "2"}, {"id": "3", "title": "Three"}]}]}`
	out := mustMerge(t, merger{}.library, base, local, remote)
	if got := ids(t, out, "playlists", "p"); !slices.Equal(got, []string{"1", "5", "3", "4"}) {
		t.Errorf("the playlist's songs are %v, want [1 5 3 4]", got)
	}
	if !strings.Contains(string(out), "Road trip") || !strings.Contains(string(out), "Three") {
		t.Errorf("the repository's title and song didn't carry: %s", out)
	}
	// A song removed on one side, and changed on the other, stays.
	remote = `{"playlists": [{"id": "p", "title": "Road", "updated": "2026-12-01T11:00:00Z", "tracks": [{"id": "1"}, {"id": "2", "title": "Two"}, {"id": "3"}]}]}`
	out = mustMerge(t, merger{}.library, base, local, remote)
	if got := ids(t, out, "playlists", "p"); !slices.Contains(got, "2") {
		t.Errorf("the song changed in the repository was removed: %v", got)
	}
}

func TestMergePlaylistsAddedAndRemoved(t *testing.T) {
	base := `{"playlists": [{"id": "old", "updated": "2026-12-01T09:00:00Z", "tracks": []}]}`
	local := `{"playlists": [{"id": "mine", "updated": "2026-12-01T12:00:00Z", "tracks": []}]}`
	remote := `{"playlists": [{"id": "theirs", "updated": "2026-12-01T10:00:00Z", "tracks": []}, {"id": "old", "updated": "2026-12-01T09:00:00Z", "tracks": []}]}`
	out := mustMerge(t, merger{}.library, base, local, remote)
	if got := ids(t, out, "playlists", ""); !slices.Equal(got, []string{"mine", "theirs"}) {
		t.Errorf("the playlists are %v, want [mine theirs], the last changed first", got)
	}
}

func TestMergeLikedOrDisliked(t *testing.T) {
	base := `{"liked": [{"id": "a"}], "disliked": []}`
	// Disliked here, liked again in the repository: this computer's last
	// word stands.
	local := `{"liked": [], "disliked": [{"id": "a"}]}`
	remote := `{"liked": [{"id": "a"}, {"id": "b"}], "disliked": [{"id": "b"}]}`
	out := mustMerge(t, merger{}.library, base, local, remote)
	if got := ids(t, out, "liked", ""); slices.Contains(got, "a") {
		t.Errorf("a, disliked here, stays liked: %v", got)
	}
	if got := ids(t, out, "disliked", ""); !slices.Contains(got, "a") {
		t.Errorf("a isn't disliked: %v", got)
	}
	liked, disliked := ids(t, out, "liked", ""), ids(t, out, "disliked", "")
	if slices.Contains(liked, "b") && slices.Contains(disliked, "b") {
		t.Errorf("b is both liked and disliked")
	}
}

func TestMergeHistoryAndSearches(t *testing.T) {
	local := `{"history": [{"track": {"id": "l"}, "playedAt": "2026-12-01T10:00:00Z"}], "searches": ["Ado", "yoasobi"]}`
	remote := `{"history": [{"track": {"id": "r"}, "playedAt": "2026-12-01T11:00:00Z"}, {"track": {"id": "l"}, "playedAt": "2026-12-01T10:00:00Z"}], "searches": ["YOASOBI", "aimer"]}`
	out := mustMerge(t, merger{}.library, "", local, remote)
	var d struct {
		History []struct {
			Track struct{ ID string } `json:"track"`
		} `json:"history"`
		Searches []string `json:"searches"`
	}
	json.Unmarshal(out, &d)
	if len(d.History) != 2 || d.History[0].Track.ID != "r" {
		t.Errorf("the history is %+v, want r then l, each once", d.History)
	}
	if len(d.Searches) != 3 {
		t.Errorf("the searches are %v, want yoasobi once", d.Searches)
	}
}

func TestMergePlays(t *testing.T) {
	line := func(at, id string) string { return `{"at":"` + at + `","id":"` + id + `"}` + "\n" }
	base := line("2026-12-01T09:00:00Z", "old")
	local := base + line("2026-12-01T10:00:00Z", "here") + "{torn"
	remote := base + line("2026-12-01T09:30:00Z", "there")
	out := string(mustMerge(t, merger{}.plays, base, local, remote))
	want := line("2026-12-01T09:00:00Z", "old") + line("2026-12-01T09:30:00Z", "there") + line("2026-12-01T10:00:00Z", "here")
	if out != want {
		t.Errorf("the plays are\n%s\nwant\n%s", out, want)
	}
	// The history cleared here goes, but what the repository played
	// since.
	out = string(mustMerge(t, merger{}.plays, base, "", remote))
	if out != line("2026-12-01T09:30:00Z", "there") {
		t.Errorf("after clearing the history, the plays are\n%s", out)
	}
}

func TestMergePositions(t *testing.T) {
	base := `{"e": {"positionMs": 1000, "updated": "2026-12-01T09:00:00Z"}}`
	local := `{"e": {"positionMs": 5000, "updated": "2026-12-01T11:00:00Z"}, "f": {"positionMs": 1, "updated": "2026-12-01T09:00:00Z"}}`
	remote := `{"e": {"positionMs": 9000, "updated": "2026-12-01T10:00:00Z"}, "g": {"positionMs": 2, "updated": "2026-12-01T09:00:00Z"}}`
	out := mustMerge(t, merger{}.positions, base, local, remote)
	var m map[string]struct {
		PositionMs int `json:"positionMs"`
	}
	json.Unmarshal(out, &m)
	if m["e"].PositionMs != 5000 || len(m) != 3 {
		t.Errorf("the places are %+v, want e at 5000, the latest, with f and g", m)
	}
}

func TestMergeSettings(t *testing.T) {
	base := `{"theme": "mix", "zoom": 1, "accent": "blue"}`
	local := `{"theme": "aurora", "zoom": 1, "accent": "red"}`
	remote := `{"theme": "mix", "zoom": 1.2, "accent": "green", "lyricsBall": true}`
	out := string(mustMerge(t, merger{localNewer: true}.settings, base, local, remote))
	for _, want := range []string{`"aurora"`, `1.2`, `"red"`, `"lyricsBall": true`} {
		if !strings.Contains(out, want) {
			t.Errorf("the settings lack %s: %s", want, out)
		}
	}
	out = string(mustMerge(t, merger{localNewer: false}.settings, base, local, remote))
	if !strings.Contains(out, `"green"`) {
		t.Errorf("the repository's newer accent didn't win: %s", out)
	}
}

func TestMergeKeepsAnUnreadableSideAside(t *testing.T) {
	m := merger{localNewer: true}
	out, loser, err := m.file(LibraryFile, have([]byte(`{"liked": []}`)), have([]byte(`{broken`)), have([]byte(`{"liked": [{"id": "a"}]}`)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out.data), `"a"`) || loser == nil || string(loser.data) != `{broken` {
		t.Errorf("merging an unreadable library kept %s, and %v aside", out.data, loser)
	}
}

func TestMergeChangeBeatsRemoval(t *testing.T) {
	m := merger{}
	out, _, _ := m.file("mix-covers/a.jpg", have([]byte("1")), version{}, have([]byte("2")))
	if !out.ok || string(out.data) != "2" {
		t.Error("a file changed in the repository went with its removal here")
	}
	out, _, _ = m.file("mix-covers/a.jpg", have([]byte("1")), version{}, have([]byte("1")))
	if out.ok {
		t.Error("a file removed here came back")
	}
}

func TestSameFileIgnoresLayout(t *testing.T) {
	if !sameFile("a.json", []byte(`{"a":1,"b":[1,2]}`), []byte("{\n  \"b\": [1, 2],\n  \"a\": 1\n}\n")) {
		t.Error("the same JSON, laid out differently, isn't the same file")
	}
	if sameFile("a.txt", []byte("a"), []byte("a\n")) {
		t.Error("different text is the same file")
	}
}
