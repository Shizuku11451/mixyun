package gitsync

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

// version is a file as one side has it: ok is false where it has none.
type version struct {
	data []byte
	ok   bool
}

func have(data []byte) version { return version{data: data, ok: true} }

// merger merges a file three ways: what this computer (local) and the
// repository (remote) changed of the base, the last synced copy.
// localNewer tells which side wins where both changed the same thing and
// nothing else orders them: this computer's file changed after the
// repository's last commit.
type merger struct {
	localNewer bool
}

// errUnreadable is the error of a file whose text a merge can't read.
var errUnreadable = errors.New("gitsync: the file doesn't read")

// file merges the file at p. A side that removed the file while the other
// changed it loses: a change beats a removal. Where both sides changed it,
// the settings, the library, the play log and the places of episodes
// merge item by item; other files take the newer side's, and loser is the
// other side's, which the caller keeps aside.
func (m merger) file(p string, b, l, r version) (out version, loser *version, err error) {
	same := func(x, y version) bool { return x.ok == y.ok && (!x.ok || sameFile(p, x.data, y.data)) }
	switch {
	case same(l, r), same(r, b):
		return l, nil, nil
	case same(l, b):
		return r, nil, nil
	case !l.ok:
		return r, nil, nil
	case !r.ok:
		return l, nil, nil
	}
	var merge func(b, l, r []byte) ([]byte, error)
	switch p {
	case SettingsFile:
		merge = m.settings
	case LibraryFile:
		merge = m.library
	case PositionsFile:
		merge = m.positions
	case PlaysFile:
		merge = m.plays
	}
	if merge != nil {
		base := b.data
		if !b.ok {
			base = nil
		}
		data, err := merge(base, l.data, r.data)
		if err == nil {
			return have(data), nil, nil
		}
		if !errors.Is(err, errUnreadable) {
			return version{}, nil, err
		}
		// One side doesn't read: the other is kept whole, and it aside.
		if _, lerr := merge(nil, l.data, l.data); lerr != nil {
			return r, &l, nil
		}
		return l, &r, nil
	}
	if m.localNewer {
		return l, &r, nil
	}
	return r, &l, nil
}

// sameFile tells whether a and b are the same file: for JSON, the same
// value, however it is laid out.
func sameFile(p string, a, b []byte) bool {
	if bytes.Equal(a, b) {
		return true
	}
	if !strings.HasSuffix(p, ".json") {
		return false
	}
	ca, okA := canonical(a)
	cb, okB := canonical(b)
	return okA && okB && bytes.Equal(ca, cb)
}

// canonical is the JSON data holds, compact, with its objects' keys in
// order.
func canonical(data []byte) ([]byte, bool) {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, false
	}
	out, err := json.Marshal(v)
	return out, err == nil
}

// sameJSON tells whether a and b hold the same JSON value; nil is no
// value, and equals only nil.
func sameJSON(a, b json.RawMessage) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return sameFile(".json", a, b)
}

// object reads the members of a JSON object; no data is an object with
// none.
func object(data []byte) (map[string]json.RawMessage, error) {
	m := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(data)) == 0 {
		return m, nil
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, errUnreadable
	}
	if m == nil {
		m = map[string]json.RawMessage{}
	}
	return m, nil
}

// encode lays v out as the app's stores do: indented, ending a line.
func encode(v any) ([]byte, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// objectMerge merges JSON objects member by member. A member changed on
// one side takes that side's value; one both sides changed goes through
// lists, when it is one of them, else to the side localWins picks.
type objectMerge struct {
	localWins func(key string, l, r json.RawMessage) bool
	// lists merge the members that hold lists, item by item: a missing
	// member is an empty list.
	lists map[string]func(b, l, r json.RawMessage) (json.RawMessage, error)
}

func (om objectMerge) merge(b, l, r map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	out := map[string]json.RawMessage{}
	keys := map[string]bool{}
	for _, m := range []map[string]json.RawMessage{b, l, r} {
		for k := range m {
			keys[k] = true
		}
	}
	for k := range keys {
		bv, lv, rv := b[k], l[k], r[k]
		list := om.lists[k]
		if list != nil {
			bv, lv, rv = emptyList(bv), emptyList(lv), emptyList(rv)
		}
		var v json.RawMessage
		switch {
		case sameJSON(lv, rv), sameJSON(rv, bv):
			v = lv
		case sameJSON(lv, bv):
			v = rv
		case lv == nil:
			v = rv
		case rv == nil:
			v = lv
		case list != nil:
			var err error
			if v, err = list(bv, lv, rv); err != nil {
				return nil, err
			}
		case om.localWins(k, lv, rv):
			v = lv
		default:
			v = rv
		}
		if v != nil {
			out[k] = v
		}
	}
	return out, nil
}

// emptyList is v, or an empty list for no value.
func emptyList(v json.RawMessage) json.RawMessage {
	if v == nil || string(bytes.TrimSpace(v)) == "null" {
		return json.RawMessage("[]")
	}
	return v
}

// items reads a JSON list.
func items(v json.RawMessage) ([]json.RawMessage, error) {
	var out []json.RawMessage
	if err := json.Unmarshal(emptyList(v), &out); err != nil {
		return nil, errUnreadable
	}
	return out, nil
}

// listMerge merges lists three ways, their items named by key. An item
// removed on one side is removed, unless the other side changed it; one
// added on either side is kept, the remote's after the item that comes
// before it there. both merges an item both sides changed: base is nil
// for one they both added.
type listMerge struct {
	key  func(json.RawMessage) string
	both func(b, l, r json.RawMessage) (json.RawMessage, error)
}

func (lm listMerge) merge(b, l, r []json.RawMessage) ([]json.RawMessage, error) {
	index := func(list []json.RawMessage) map[string]json.RawMessage {
		m := make(map[string]json.RawMessage, len(list))
		for _, x := range list {
			if k := lm.key(x); k != "" {
				if _, ok := m[k]; !ok {
					m[k] = x
				}
			}
		}
		return m
	}
	bm, lmap, rm := index(b), index(l), index(r)
	out := make([]json.RawMessage, 0, len(l)+len(r))
	at := map[string]bool{}
	for _, x := range l {
		k := lm.key(x)
		if at[k] {
			continue
		}
		bx, inB := bm[k]
		rx, inR := rm[k]
		switch {
		case inB && !inR && sameJSON(x, bx):
			// Removed in the repository.
			continue
		case !inR:
		case inB && sameJSON(x, bx):
			x = rx
		case inB && sameJSON(rx, bx), sameJSON(x, rx):
		default:
			if !inB {
				bx = nil
			}
			var err error
			if x, err = lm.both(bx, x, rx); err != nil {
				return nil, err
			}
		}
		out = append(out, x)
		at[k] = true
	}
	for i, x := range r {
		k := lm.key(x)
		if at[k] {
			continue
		}
		if _, inL := lmap[k]; inL {
			continue
		}
		if bx, inB := bm[k]; inB && sameJSON(x, bx) {
			// Removed here.
			continue
		}
		pos := 0
		for j := i - 1; j >= 0; j-- {
			prev := lm.key(r[j])
			if idx := slices.IndexFunc(out, func(y json.RawMessage) bool { return lm.key(y) == prev }); idx >= 0 {
				pos = idx + 1
				break
			}
		}
		out = slices.Insert(out, pos, x)
		at[k] = true
	}
	return out, nil
}

// list merges a member holding a list as lm does, in place of a JSON
// value.
func (lm listMerge) list(b, l, r json.RawMessage) (json.RawMessage, error) {
	bl, err := items(b)
	if err != nil {
		bl = nil
	}
	ll, err := items(l)
	if err != nil {
		return nil, err
	}
	rl, err := items(r)
	if err != nil {
		return nil, err
	}
	out, err := lm.merge(bl, ll, rl)
	if err != nil {
		return nil, err
	}
	return json.Marshal(out)
}

// field reads the string at the dotted path of a JSON object, "" where
// there is none.
func field(v json.RawMessage, path ...string) string {
	for _, name := range path {
		var m map[string]json.RawMessage
		if json.Unmarshal(v, &m) != nil {
			return ""
		}
		v = m[name]
	}
	var s string
	if json.Unmarshal(v, &s) != nil {
		return ""
	}
	return s
}

// byID names an item by its "id", or, without one, by its text.
func byID(v json.RawMessage) string {
	if id := field(v, "id"); id != "" {
		return "id:" + id
	}
	c, _ := canonical(v)
	return "json:" + string(c)
}

// timeOf reads the time at the dotted path of a JSON object, zero where
// there is none.
func timeOf(v json.RawMessage, path ...string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, field(v, path...))
	return t
}

// newer tells whether l was changed after r, by their "updated" times;
// local breaks a tie.
func newer(l, r json.RawMessage, local bool) bool {
	lt, rt := timeOf(l, "updated"), timeOf(r, "updated")
	if lt.Equal(rt) {
		return local
	}
	return lt.After(rt)
}

// settings merges settings.json, setting by setting: one both sides
// changed takes the newer side's.
func (m merger) settings(b, l, r []byte) ([]byte, error) {
	bo, lo, ro, err := objects(b, l, r)
	if err != nil {
		return nil, err
	}
	out, err := objectMerge{localWins: func(string, json.RawMessage, json.RawMessage) bool { return m.localNewer }}.merge(bo, lo, ro)
	if err != nil {
		return nil, err
	}
	return encode(out)
}

// objects reads the base, local and remote objects of a file: a base
// that doesn't read is none.
func objects(b, l, r []byte) (bo, lo, ro map[string]json.RawMessage, err error) {
	if bo, err = object(b); err != nil {
		bo = map[string]json.RawMessage{}
	}
	if lo, err = object(l); err != nil {
		return nil, nil, nil, err
	}
	if ro, err = object(r); err != nil {
		return nil, nil, nil, err
	}
	return bo, lo, ro, nil
}

// The library's lists that are cut to their newest.
const (
	maxHistory  = 1000
	maxSearches = 20
)

// library merges library.json: liked and disliked songs, followed artists
// and podcasts, recent searches and the history item by item, and the
// playlists by their IDs, each of their songs as an item, and the newer
// side's title, description and cover where both changed them. A song is
// liked or disliked, not both: as this computer has it, where the merge
// would have it both.
func (m merger) library(b, l, r []byte) ([]byte, error) {
	bo, lo, ro, err := objects(b, l, r)
	if err != nil {
		return nil, err
	}
	keep := func(b, l, r json.RawMessage) (json.RawMessage, error) {
		if m.localNewer {
			return l, nil
		}
		return r, nil
	}
	plain := listMerge{key: byID, both: keep}
	playlists := listMerge{key: byID, both: m.playlist}
	history := listMerge{key: func(v json.RawMessage) string {
		return field(v, "track", "id") + "\x00" + field(v, "playedAt")
	}, both: keep}
	searches := listMerge{key: func(v json.RawMessage) string {
		var s string
		json.Unmarshal(v, &s)
		return strings.ToLower(strings.TrimSpace(s))
	}, both: keep}
	om := objectMerge{
		localWins: func(string, json.RawMessage, json.RawMessage) bool { return m.localNewer },
		lists: map[string]func(b, l, r json.RawMessage) (json.RawMessage, error){
			"liked":     plain.list,
			"disliked":  plain.list,
			"artists":   plain.list,
			"podcasts":  plain.list,
			"playlists": sorted(playlists.list, func(a, b json.RawMessage) int { return timeOf(b, "updated").Compare(timeOf(a, "updated")) }, 0),
			"history":   sorted(history.list, func(a, b json.RawMessage) int { return timeOf(b, "playedAt").Compare(timeOf(a, "playedAt")) }, maxHistory),
			"searches":  sorted(searches.list, nil, maxSearches),
		},
	}
	out, err := om.merge(bo, lo, ro)
	if err != nil {
		return nil, err
	}
	if err := likedOrDisliked(out, lo); err != nil {
		return nil, err
	}
	return encode(out)
}

// sorted has a list's merge sort the list by cmp, stably, when cmp isn't
// nil, and keep its first max items, when max isn't 0.
func sorted(merge func(b, l, r json.RawMessage) (json.RawMessage, error), cmp func(a, b json.RawMessage) int, max int) func(b, l, r json.RawMessage) (json.RawMessage, error) {
	return func(b, l, r json.RawMessage) (json.RawMessage, error) {
		v, err := merge(b, l, r)
		if err != nil {
			return nil, err
		}
		list, err := items(v)
		if err != nil {
			return nil, err
		}
		if cmp != nil {
			slices.SortStableFunc(list, cmp)
		}
		if max > 0 && len(list) > max {
			list = list[:max]
		}
		return json.Marshal(list)
	}
}

// likedOrDisliked takes out of the merged library out the songs both liked
// and disliked, from the list that local, this computer's library, doesn't
// have them in.
func likedOrDisliked(out, local map[string]json.RawMessage) error {
	liked, err := items(out["liked"])
	if err != nil {
		return err
	}
	disliked, err := items(out["disliked"])
	if err != nil {
		return err
	}
	ids := func(list []json.RawMessage) map[string]bool {
		m := map[string]bool{}
		for _, x := range list {
			m[byID(x)] = true
		}
		return m
	}
	inLiked, inDisliked := ids(liked), ids(disliked)
	localList, _ := items(local["disliked"])
	localDisliked := ids(localList)
	n, d := len(liked), len(disliked)
	liked = slices.DeleteFunc(liked, func(x json.RawMessage) bool { return inDisliked[byID(x)] && localDisliked[byID(x)] })
	disliked = slices.DeleteFunc(disliked, func(x json.RawMessage) bool { return inLiked[byID(x)] && !localDisliked[byID(x)] })
	if len(liked) != n {
		v, err := json.Marshal(liked)
		if err != nil {
			return err
		}
		out["liked"] = v
	}
	if len(disliked) != d {
		v, err := json.Marshal(disliked)
		if err != nil {
			return err
		}
		out["disliked"] = v
	}
	return nil
}

// playlist merges a playlist both sides changed: its songs as items, in
// order, and each of its other members from the side that changed the
// playlist last.
func (m merger) playlist(b, l, r json.RawMessage) (json.RawMessage, error) {
	bo, err := object(b)
	if err != nil {
		bo = map[string]json.RawMessage{}
	}
	lo, err := object(l)
	if err != nil {
		return nil, err
	}
	ro, err := object(r)
	if err != nil {
		return nil, err
	}
	localLast := newer(l, r, m.localNewer)
	tracks := listMerge{key: byID, both: func(b, l, r json.RawMessage) (json.RawMessage, error) {
		if localLast {
			return l, nil
		}
		return r, nil
	}}
	out, err := objectMerge{
		localWins: func(string, json.RawMessage, json.RawMessage) bool { return localLast },
		lists:     map[string]func(b, l, r json.RawMessage) (json.RawMessage, error){"tracks": tracks.list},
	}.merge(bo, lo, ro)
	if err != nil {
		return nil, err
	}
	return json.Marshal(out)
}

// positions merges positions.json, episode by episode: one both sides
// moved takes the place changed last.
func (m merger) positions(b, l, r []byte) ([]byte, error) {
	bo, lo, ro, err := objects(b, l, r)
	if err != nil {
		return nil, err
	}
	out, err := objectMerge{localWins: func(_ string, l, r json.RawMessage) bool { return newer(l, r, m.localNewer) }}.merge(bo, lo, ro)
	if err != nil {
		return nil, err
	}
	return encode(out)
}

// plays merges plays.jsonl, the log of every play: the plays of both
// sides, each once, but those one side removed since the base, as clearing
// the history does, in the order they were played. A line that doesn't
// read, as one a crash tore, is left out.
func (m merger) plays(b, l, r []byte) ([]byte, error) {
	type line struct {
		text string
		at   time.Time
	}
	read := func(data []byte) ([]line, map[string]bool) {
		var lines []line
		set := map[string]bool{}
		sc := bufio.NewScanner(bytes.NewReader(data))
		sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
		for sc.Scan() {
			text := strings.TrimSpace(sc.Text())
			if text == "" || set[text] {
				continue
			}
			var v struct {
				At string `json:"at"`
			}
			if json.Unmarshal([]byte(text), &v) != nil {
				continue
			}
			at, _ := time.Parse(time.RFC3339Nano, v.At)
			lines = append(lines, line{text, at})
			set[text] = true
		}
		return lines, set
	}
	_, base := read(b)
	local, inL := read(l)
	remote, inR := read(r)
	out := make([]line, 0, len(local)+len(remote))
	for _, x := range local {
		if base[x.text] && !inR[x.text] {
			continue
		}
		out = append(out, x)
	}
	for _, x := range remote {
		if inL[x.text] || base[x.text] {
			continue
		}
		out = append(out, x)
	}
	slices.SortStableFunc(out, func(a, b line) int { return a.at.Compare(b.at) })
	var buf bytes.Buffer
	for _, x := range out {
		buf.WriteString(x.text)
		buf.WriteByte('\n')
	}
	return buf.Bytes(), nil
}
