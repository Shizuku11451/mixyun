package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fzn0x/mixmusic/internal/netease"
)

func TestNetEaseLoginKeepsExistingAccountOnFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		cookie, err := request.Cookie(netease.CookieName)
		if err != nil || cookie.Value != "candidate" {
			t.Error("profile request did not use the candidate session")
		}
		fmt.Fprint(writer, `{"code":200,"profile":{"userId":2,"nickname":"New"}}`)
	}))
	defer server.Close()
	keeper := newKeeper()
	keeper.setErr = errRefused
	client := netease.New()
	client.BaseURL = server.URL
	client.SetSession("existing")
	application := &App{netease: client, neteaseMe: &netease.Profile{ID: "1"}, neteaseStore: jsonSecret[string]{testSecret(t, keeper, nil)}}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	for ctx, want := range map[context.Context]error{canceled: context.Canceled, t.Context(): errRefused} {
		if _, err := application.neteaseSignIn(ctx, "candidate"); !errors.Is(err, want) {
			t.Fatalf("sign-in error = %v, want %v", err, want)
		}
		if client.Session() != "existing" || application.neteaseMe == nil || application.neteaseMe.ID != "1" {
			t.Fatal("failed sign-in replaced the existing account")
		}
	}
	if keeper.sets != 0 {
		t.Fatal("failed login persisted a session")
	}
}
