package catalog

import (
	"context"
	"errors"
	"testing"

	"github.com/fzn0x/mixmusic/internal/media"
	"github.com/fzn0x/mixmusic/internal/settings"
)

func TestSearchPartialFailureAndLocal(t *testing.T) {
	res, err := Search(context.Background(), "hello", SearchFuncs{
		Settings: settings.Default(),
		NetEase: func(context.Context, string) (media.SearchResults, error) {
			return media.SearchResults{Tracks: []media.Track{{ID: "ne:1", Source: media.SourceNetEase, Title: "NE Song"}}}, nil
		},
		YouTube: func(context.Context, string) (media.SearchResults, error) {
			return EmptyResults(), errors.New("yt timeout")
		},
		Local: func(string) media.SearchResults {
			return media.SearchResults{Tracks: []media.Track{{ID: "file:1", Source: media.SourceFile, Title: "Local Song"}}}
		},
	})
	if err != nil {
		t.Fatalf("expected partial success without top-level error, got %v", err)
	}
	if len(res.NetEase.Tracks) != 1 || len(res.Local.Tracks) != 1 || len(res.Errors) != 1 {
		t.Fatalf("unexpected search results: %+v", res)
	}
}
