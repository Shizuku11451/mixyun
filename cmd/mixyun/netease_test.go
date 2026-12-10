package main

import (
	"slices"
	"testing"

	"github.com/fzn0x/mixmusic/internal/app"
	"github.com/fzn0x/mixmusic/internal/media"
	"github.com/fzn0x/mixmusic/locales"
)

// TestNetEasePlaylistSyncToLiked adds all tracks of a NetEase playlist into
// Mixyun's Liked songs in one click, keeps order, skips duplicates on repeat,
// and triggers a success haptic on phones.
func TestNetEasePlaylistSyncToLiked(t *testing.T) {
	played := feels(t, true)
	s := newTestShell(t)
	tracks := []media.Track{
		{ID: "ne:101", Source: media.SourceNetEase, Title: "Song A", Artists: []media.Ref{{Name: "Artist A"}}},
		{ID: "ne:102", Source: media.SourceNetEase, Title: "Song B", Artists: []media.Ref{{Name: "Artist B"}}},
	}
	pl := media.Playlist{
		ID:         "ne:999",
		Source:     media.SourceNetEase,
		Title:      "My NetEase List",
		TrackCount: len(tracks),
		Tracks:     tracks,
	}
	s.loads["playlist:"+pl.ID] = &loaded[media.Playlist]{done: true, value: pl}
	tt := testerOf(t, s, 390, 900)
	show(s, tt, playlistPath(pl.ID))

	tapOn(t, s, tt, s.lk.sentence(locales.NeteaseSyncToLiked()))
	eventually(t, s, "netease playlist synced to liked", func() bool {
		return len(s.svc.Collection.Liked()) == 2
	})
	s.drain()
	got := s.svc.Collection.Liked()
	if got[0].ID != "ne:101" || got[1].ID != "ne:102" {
		t.Fatalf("liked tracks = %+v, want [ne:101 ne:102]", got)
	}
	if !slices.Contains(*played, feelSuccess) {
		t.Errorf("sync played haptics %q, want %q", *played, feelSuccess)
	}

	// Clicking Sync to Liked again adds nothing and keeps order intact.
	tapOn(t, s, tt, s.lk.sentence(locales.NeteaseSyncToLiked()))
	s.drain()
	tt.Frame()
	if len(s.svc.Collection.Liked()) != 2 {
		t.Fatalf("second sync changed liked count to %d", len(s.svc.Collection.Liked()))
	}
}

// TestNetEaseLibrarySyncLiked syncs the user's NetEase liked songs from
// Library › NetEase Cloud Music into Mixyun's Liked songs in one click.
func TestNetEaseLibrarySyncLiked(t *testing.T) {
	s := newTestShell(t)
	s.loads["accounts"] = &loaded[app.AccountsStatus]{done: true, value: app.AccountsStatus{
		NetEase: app.NetEaseAccount{SignedIn: true},
	}}
	s.loads["netease:playlists"] = &loaded[[]media.Playlist]{done: true}
	s.loads["netease:albums"] = &loaded[[]media.Album]{done: true}
	s.loads["netease:artists"] = &loaded[[]media.Artist]{done: true}
	s.loads["netease:liked"] = &loaded[media.Playlist]{done: true, value: media.Playlist{
		ID:     "ne:liked",
		Source: media.SourceNetEase,
		Title:  "Liked",
		Tracks: []media.Track{
			{ID: "ne:201", Source: media.SourceNetEase, Title: "Heart 1", Artists: []media.Ref{{Name: "Singer"}}},
		},
	}}
	tt := testerOf(t, s, 390, 900)
	show(s, tt, "/library/netease")
	tapOn(t, s, tt, locales.NeteaseSyncToLiked())
	eventually(t, s, "netease liked synced", func() bool {
		return s.a.IsLiked("ne:201")
	})
}
