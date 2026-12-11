// Package catalog provides MyGo-free multi-service search and suggestion
// merging shared between Mixyun's desktop app and mixyun-tui.
package catalog

import (
	"cmp"
	"context"
	"math"
	"strings"
	"sync"

	"github.com/fzn0x/mixmusic/internal/media"
	"github.com/fzn0x/mixmusic/internal/settings"
)

// SearchResponse holds search results across every queried service.
type SearchResponse struct {
	YouTube         media.SearchResults `json:"youtube"`
	NetEase         media.SearchResults `json:"netease"`
	Spotify         media.SearchResults `json:"spotify"`
	Local           media.SearchResults `json:"local,omitempty"`
	Navidrome       media.SearchResults `json:"navidrome,omitempty"`
	SpotifySignedIn bool                `json:"spotifySignedIn"`
	Errors          []string            `json:"errors"`
}

// EmptyResults returns an initialized empty SearchResults struct.
func EmptyResults() media.SearchResults {
	return media.SearchResults{
		Tracks:    []media.Track{},
		Videos:    []media.Track{},
		Albums:    []media.Album{},
		Artists:   []media.Artist{},
		Playlists: []media.Playlist{},
	}
}

// SearchFuncs holds the per-service search callbacks invoked concurrently by Search.
// Nil callbacks are skipped.
type SearchFuncs struct {
	Settings        settings.Settings
	SpotifySignedIn bool
	NetEase         func(ctx context.Context, query string) (media.SearchResults, error)
	YouTube         func(ctx context.Context, query string) (media.SearchResults, error)
	Spotify         func(ctx context.Context, query string) (media.SearchResults, error)
	Local           func(query string) media.SearchResults
	Navidrome       func(ctx context.Context, query string) (media.SearchResults, error)
}

// Search queries enabled services concurrently and merges errors so partial
// results still return when at least one service succeeds.
func Search(ctx context.Context, query string, fn SearchFuncs) (SearchResponse, error) {
	query = strings.TrimSpace(query)
	res := SearchResponse{
		YouTube:         EmptyResults(),
		NetEase:         EmptyResults(),
		Spotify:         EmptyResults(),
		Local:           EmptyResults(),
		Navidrome:       EmptyResults(),
		SpotifySignedIn: fn.SpotifySignedIn,
		Errors:          []string{},
	}
	if query == "" {
		return res, nil
	}

	var (
		wg                        sync.WaitGroup
		neErr, ytErr, spErr, nErr error
	)
	ne := fn.NetEase != nil && fn.Settings.SourceOn(settings.SourceNetEase)
	yt := fn.YouTube != nil && fn.Settings.SourceOn(settings.SourceYouTubeMusic)
	sp := fn.Spotify != nil && fn.SpotifySignedIn && fn.Settings.SourceOn(settings.SourceSpotify)
	nd := fn.Navidrome != nil
	loc := fn.Local != nil

	if ne {
		wg.Go(func() { res.NetEase, neErr = fn.NetEase(ctx, query) })
	}
	if yt {
		wg.Go(func() { res.YouTube, ytErr = fn.YouTube(ctx, query) })
	}
	if sp {
		wg.Go(func() { res.Spotify, spErr = fn.Spotify(ctx, query) })
	}
	if nd {
		wg.Go(func() { res.Navidrome, nErr = fn.Navidrome(ctx, query) })
	}
	if loc {
		wg.Go(func() { res.Local = fn.Local(query) })
	}
	wg.Wait()

	if neErr != nil {
		res.NetEase = EmptyResults()
		res.Errors = append(res.Errors, neErr.Error())
	}
	if ytErr != nil {
		res.YouTube = EmptyResults()
		res.Errors = append(res.Errors, ytErr.Error())
	}
	if spErr != nil {
		res.Spotify = EmptyResults()
		res.Errors = append(res.Errors, spErr.Error())
	}
	if nErr != nil {
		res.Navidrome = EmptyResults()
		res.Errors = append(res.Errors, nErr.Error())
	}

	// Local files succeed without error; if online services all failed and there
	// are no local results, report the first online error.
	allOnlineFailed := (neErr != nil || !ne) && (ytErr != nil || !yt) && (spErr != nil || !sp) && (nErr != nil || !nd)
	hasLocal := len(res.Local.Tracks) > 0 || len(res.Local.Albums) > 0 || len(res.Local.Artists) > 0
	if err := cmp.Or(neErr, ytErr, spErr, nErr); err != nil && allOnlineFailed && !hasLocal {
		return res, err
	}
	return res, nil
}

// MergeSuggestions interleaves suggestions across services, deduplicating
// search strings case-insensitively.
func MergeSuggestions(lists ...media.Suggestions) media.Suggestions {
	var searches [][]string
	var items [][]media.Item
	for _, l := range lists {
		searches, items = append(searches, l.Searches), append(items, l.Items)
	}
	out := media.Suggestions{
		Searches: []string{},
		Items:    Interleave(math.MaxInt, items...),
	}
	seen := map[string]bool{}
	for _, v := range Interleave(math.MaxInt, searches...) {
		if k := strings.ToLower(strings.TrimSpace(v)); k != "" && !seen[k] {
			seen[k] = true
			out.Searches = append(out.Searches, v)
		}
	}
	return out
}

// Interleave takes elements round-robin from lists up to limit items.
func Interleave[T any](limit int, lists ...[]T) []T {
	out := make([]T, 0)
	for i := 0; len(out) < limit; i++ {
		any := false
		for _, list := range lists {
			if i < len(list) {
				out = append(out, list[i])
				any = true
				if len(out) >= limit {
					break
				}
			}
		}
		if !any {
			break
		}
	}
	return out
}
