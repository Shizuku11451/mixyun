package app

import (
	"context"

	"github.com/fzn0x/mixmusic/internal/core/lyricssources"
	"github.com/fzn0x/mixmusic/internal/media"
	"github.com/fzn0x/mixmusic/internal/settings"
	"github.com/fzn0x/mixmusic/lyrics"
)

// The sources of lyrics, which Settings › Playback › Lyrics puts in order
// and switches off (settings.Lyrics.SourceOrder), and how Catalog.Lyrics
// asks them: one at a time, in the user's order, those that are on.

// lyricsLookup asks a source of lyrics for those of track, which q names.
type lyricsLookup func(c *Catalog, ctx context.Context, track media.Track, q lyrics.Query) (lyrics.Lyrics, error)

// lyricsLookups are the sources of lyrics, by their keys in
// settings.LyricsSourceKeys.
var lyricsLookups = map[string]lyricsLookup{
	settings.LyricsBetterLyrics: func(c *Catalog, ctx context.Context, _ media.Track, q lyrics.Query) (lyrics.Lyrics, error) {
		if !c.a.betterLyrics.Asks(q) {
			return lyrics.Lyrics{}, errNotAsked
		}
		return c.a.betterLyrics.Get(ctx, q)
	},
	settings.LyricsUnison: func(c *Catalog, ctx context.Context, _ media.Track, q lyrics.Query) (lyrics.Lyrics, error) {
		return c.a.unison.Get(ctx, q)
	},
	settings.LyricsLRCLIB: (*Catalog).lrclibLyrics,
	settings.LyricsYouTubeMusic: func(c *Catalog, ctx context.Context, track media.Track, _ lyrics.Query) (lyrics.Lyrics, error) {
		return c.youtubeLyrics(ctx, track)
	},
	settings.LyricsCaptions: (*Catalog).captionLyrics,
}

// errNotAsked is a source of lyrics a track isn't looked up on, as Better
// Lyrics for one without an album.
var errNotAsked = lyricssources.ErrNotAsked

// askLyrics delegates to internal/core/lyricssources.Ask so desktop and TUI
// share one canonical copy of the lyrics source ordering and ranking logic.
func (c *Catalog) askLyrics(ctx context.Context, track media.Track, q lyrics.Query, set settings.Lyrics) (lyrics.Lyrics, error) {
	bound := make(map[string]lyricssources.Lookup, len(lyricsLookups))
	for k, fn := range lyricsLookups {
		bound[k] = func(ctx context.Context, track media.Track, q lyrics.Query) (lyrics.Lyrics, error) {
			return fn(c, ctx, track, q)
		}
	}
	return lyricssources.Ask(ctx, track, q, set, bound)
}

func betterLyrics(l, best lyrics.Lyrics, words bool) bool {
	return lyricssources.BetterLyrics(l, best, words)
}

func lyricsNone(err error) bool { return lyricssources.IsNone(err) }

func lookupFailure(errs []error) error { return lyricssources.LookupFailure(errs) }

func lyricsSetup(set settings.Lyrics) string { return lyricssources.SetupKey(set) }
