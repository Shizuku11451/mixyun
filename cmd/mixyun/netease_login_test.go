package main

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fzn0x/mixmusic/internal/app"
	"github.com/fzn0x/mixmusic/internal/netease"
	"github.com/fzn0x/mixmusic/locales"
)

func TestNetEaseQRWatch(t *testing.T) {
	for _, terminal := range []netease.QRStatus{netease.QRExpired, netease.QRSigned, 999} {
		want := []netease.QRStatus{netease.QRWaiting, 0, netease.QRConfirm, terminal}
		var got []netease.QRStatus
		watchNetEaseQR(t.Context(), time.Millisecond, func(context.Context) (netease.QRStatus, error) {
			if len(got) >= len(want) {
				t.Fatal("polled after terminal response")
			}
			status := want[len(got)]
			if status == 0 {
				return 0, &url.Error{Err: errors.New("offline")}
			}
			return status, nil
		}, func(status netease.QRStatus, err error) {
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, status)
		})
		if !slices.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	}
}

func TestNetEaseQRCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	shell := newTestShell(t)
	shell.neteaseQR = neteaseQRState{open: true, seq: 1, cancel: cancel, loading: true}
	window := testerOf(t, shell, 390, 844)
	window.Frame()
	window.Key(0, ui.KeyEscape)
	window.Frame()
	if ctx.Err() == nil || shell.neteaseQR.open {
		t.Fatal("dismissing the QR dialog left the request running")
	}
	shell.neteaseQR.open = true
	shell.netEaseLoginResult(1, netease.QRSigned, nil)
	if !shell.neteaseQR.open {
		t.Fatal("a stale result closed the new dialog")
	}
	shell.neteaseQR.matrix = [][]bool{{true}}
	shell.netEaseLoginResult(shell.neteaseQR.seq, netease.QRExpired, nil)
	window.Frame()
	if shell.neteaseQR.matrix != nil || !window.HasText(locales.AccountSettingsNetEaseQRExpired()) || !window.HasText(locales.AccountSettingsNetEaseQRRefresh()) {
		t.Fatalf("expired challenge: %q", window.Texts())
	}
}

func TestNetEaseQROffline(t *testing.T) {
	attempts := 0
	var last error
	watchNetEaseQR(t.Context(), time.Millisecond, func(context.Context) (netease.QRStatus, error) {
		attempts++
		if attempts > 4 {
			t.Fatal("unbounded retry")
		}
		return 0, context.DeadlineExceeded
	}, func(_ netease.QRStatus, err error) { last = err })
	if attempts != 4 || !errors.Is(last, context.DeadlineExceeded) {
		t.Fatalf("attempts = %d, error = %v", attempts, last)
	}
}

func TestNetEaseLoginRefreshesLibrary(t *testing.T) {
	shell := newTestShell(t)
	shell.neteaseQR = neteaseQRState{open: true, seq: 2}
	for _, key := range []string{"accounts", "home:netease", "netease:liked", "netease:playlists"} {
		shell.loads[key] = &loaded[string]{done: true, value: "old"}
	}
	shell.netEaseLoginResult(2, netease.QRSigned, nil)
	if shell.neteaseQR.open || len(shell.loads) != 0 {
		t.Fatal("sign-in left the dialog open or kept stale account data")
	}
}

func TestNetEaseSignedInPhone(t *testing.T) {
	asDevice(t, "android", 360, 800)
	shell := newTestShell(t)
	profile := &netease.Profile{Name: "Cloud", VIP: true}
	shell.loads["accounts"] = &loaded[app.AccountsStatus]{done: true, value: app.AccountsStatus{
		NetEase: app.NetEaseAccount{SignedIn: true, Profile: profile},
	}}
	window := testerOf(t, shell, 360, 800)
	show(shell, window, "/settings/accounts")
	if !window.HasText(locales.AccountSettingsSignedInAs(profile.Name)) || !window.HasText("VIP") || window.HasText(locales.AccountSettingsNetEaseQRScan()) {
		t.Fatalf("unexpected account view: %q", window.Texts())
	}
	tapOn(t, shell, window, locales.AccountSettingsSignOut())
	if shell.asking == nil || shell.asking.title != locales.AccountSettingsNetEaseSignOutTitle() {
		t.Fatal("sign out did not ask for confirmation")
	}
}
