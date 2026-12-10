package main

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fzn0x/mixmusic/internal/app"
	"github.com/fzn0x/mixmusic/internal/media"
	"github.com/fzn0x/mixmusic/internal/netease"
	"github.com/fzn0x/mixmusic/locales"
)

// neteaseAccount shows the desktop sign-in window or the phone's App and
// QR sign-in options, and lets signed-in users sign out.
func (s *shell) neteaseAccount(c *ui.Context, ne app.NetEaseAccount) {
	s.group(c, locales.AccountsNetEaseGroup(), func() {
		if !ne.SignedIn {
			if onPhone {
				s.found(c, locales.AccountSettingsNetEaseAppTitle(), locales.AccountSettingsNetEaseAppHint(), func() {
					s.hint(c, locales.AccountSettingsNetEaseAppHint())
					label := locales.AccountSettingsNetEaseAppButton()
					if s.signingIn == "netease-app" {
						label = locales.AccountSettingsWaitingApp()
					}
					if s.button(c, "netease-app", label, true).Disabled(s.signingIn != "").Clicked() {
						s.account("netease-app", locales.AccountSettingsNetEaseSignedIn(), func(ctx context.Context) error {
							_, err := s.svc.Accounts.NetEaseAppLogin(ctx)
							return err
						})
					}
				})
			}
			hint := locales.AccountSettingsNetEaseHint()
			if onPhone {
				hint = locales.AccountSettingsNetEaseQRWaiting()
			}
			s.found(c, locales.AccountSettingsNetEaseSignInTitle(), hint, func() {
				s.hint(c, hint)
				label := locales.AccountSettingsNetEaseSignInButton()
				if s.signingIn == "netease" {
					label = locales.AccountSettingsWaitingWindow()
				}
				if s.button(c, "netease-in", label, !onPhone).Disabled(s.signingIn != "").Clicked() {
					if onPhone {
						s.openNetEaseQR()
					} else {
						s.account("netease", locales.AccountSettingsNetEaseSignedIn(), func(ctx context.Context) error {
							_, err := s.svc.Accounts.NetEaseLogin(ctx)
							return err
						})
					}
				}
			})
			return
		}
		if ne.Error != "" {
			s.found(c, locales.AccountSettingsNetEaseRefused(), ne.Error, func() {
				s.alert(c, locales.AccountSettingsNetEaseRefused(), ne.Error, nil).Margin(12, 0)
			})
		}
		who := locales.AccountSettingsSignedIn()
		if ne.Profile != nil {
			who = locales.AccountSettingsSignedInAs(ne.Profile.Name)
		}
		s.row(c, who, locales.AccountSettingsNetEaseSignedInDesc(), func() {
			if s.button(c, "netease-out", locales.AccountSettingsSignOut(), false).Clicked() {
				s.ask(locales.AccountSettingsNetEaseSignOutTitle(), locales.AccountSettingsNetEaseSignOutBody(), locales.AccountSettingsSignOut(), func() {
					s.account("", "", func(ctx context.Context) error { return s.svc.Accounts.NetEaseLogout(ctx) })
				})
			}
		}, "sign out, log out")
	})
}

// neteaseLibrary shows the user's playlists on NetEase Cloud Music, then
// the songs they liked there. NetEase keeps no albums or artists for it.
func (s *shell) neteaseLibrary(c *ui.Context) {
	col := s.svc.Collection
	none := func(context.Context) ([]media.Album, error) { return nil, nil }
	noArtists := func(context.Context) ([]media.Artist, error) { return nil, nil }
	s.serviceLibrary(c, "netease",
		fetch(s, "netease:playlists", col.NetEasePlaylists),
		fetch(s, "netease:albums", none),
		fetch(s, "netease:artists", noArtists),
		func(c *ui.Context) {
			liked := fetch(s, "netease:liked", col.NetEaseLiked)
			var links func()
			if liked.done && liked.err == nil && len(liked.value.Tracks) > 0 {
				links = func() {
					if s.link(c, "netease-sync-liked", locales.NeteaseSyncToLiked()) {
						s.syncTracksToLiked(liked.value.Tracks, locales.NeteaseLiked())
					}
				}
			}
			s.sectionHead(c, locales.NeteaseLiked(), links)
			switch {
			case !liked.done:
				s.loading(c)
			case liked.err != nil:
				s.problem(c, liked.err, func() { s.forget("netease:liked") })
			default:
				s.trackList(c, "netease-liked", liked.value.Tracks, trackListOptions{art: true, album: true, empty: locales.NeteaseNoLiked()})
			}
		})
}

// syncTracksToLiked adds tracks from a NetEase playlist into Mixyun's Liked
// songs in one batch and reports how many new tracks were added.
func (s *shell) syncTracksToLiked(tracks []media.Track, title string) {
	for _, t := range tracks {
		if s.a.IsDisliked(t.ID) {
			s.p.Disliked(t.ID, false)
		}
	}
	go func() {
		added, err := s.svc.Collection.LikeTracks(tracks)
		s.update(func() {
			if err != nil {
				s.notes = append(s.notes, noticeOf(err))
				return
			}
			s.tick(feelSuccess)
			if added == 0 {
				s.notes = append(s.notes, notice(locales.NeteaseSyncLikedNone(title)))
			} else {
				s.notes = append(s.notes, notice(locales.NeteaseSyncLikedDone(added, title)))
			}
		})
	}()
}

// syncNetEasePlaylistToLiked fetches a NetEase playlist and syncs all of its
// tracks into Mixyun's Liked songs.
func (s *shell) syncNetEasePlaylistToLiked(id, title string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		p, err := s.svc.Catalog.Playlist(ctx, id)
		if err != nil {
			s.update(func() { s.notes = append(s.notes, noticeOf(err)) })
			return
		}
		name := title
		if name == "" {
			name = p.Title
		}
		s.update(func() { s.syncTracksToLiked(p.Tracks, name) })
	}()
}

type neteaseQRState struct {
	open    bool
	seq     int
	loading bool
	key     string
	matrix  [][]bool
	status  netease.QRStatus
	err     string
}

func (s *shell) openNetEaseQR() {
	s.neteaseQR.open = true
	s.refreshNetEaseQR()
}

func (s *shell) refreshNetEaseQR() {
	s.neteaseQR.seq++
	seq := s.neteaseQR.seq
	s.neteaseQR.loading = true
	s.neteaseQR.key = ""
	s.neteaseQR.matrix = nil
	s.neteaseQR.status = netease.QRWaiting
	s.neteaseQR.err = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		qr, err := s.svc.Accounts.NetEaseQR(ctx)
		s.update(func() {
			if !s.neteaseQR.open || s.neteaseQR.seq != seq {
				return
			}
			s.neteaseQR.loading = false
			if err != nil {
				s.neteaseQR.err = err.Error()
				return
			}
			s.neteaseQR.key = qr.Key
			s.neteaseQR.matrix = qr.Matrix
			s.pollNetEaseQR(seq, qr.Key)
		})
	}()
}

func (s *shell) pollNetEaseQR(seq int, key string) {
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for range tick.C {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			st, _, err := s.svc.Accounts.NetEaseQRCheck(ctx, key)
			cancel()
			done := false
			s.update(func() {
				if !s.neteaseQR.open || s.neteaseQR.seq != seq {
					done = true
					return
				}
				if err != nil {
					s.neteaseQR.err = err.Error()
					done = true
					return
				}
				s.neteaseQR.status = st
				switch st {
				case netease.QRSigned:
					s.neteaseQR.open = false
					s.refetch("accounts")
					s.notes = append(s.notes, notice(locales.AccountSettingsNetEaseSignedIn()))
					done = true
				case netease.QRExpired:
					done = true
				}
			})
			if done {
				return
			}
		}
	}()
}

func (s *shell) neteaseQRDialog(c *ui.Context) {
	q := &s.neteaseQR
	if !q.open {
		return
	}
	k := &s.lk
	s.dialog(c, &q.open, dialogOptions{key: "netease-qr", title: locales.AccountSettingsNetEaseSignInTitle(), width: 360}, func() {
		ui.Column(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			switch {
			case q.loading:
				ui.Text(c, locales.AccountSettingsNetEaseQRLoading()).FontSize(k.bodySize()).TextColor(k.muted).TextAlign(ui.Center)
			case q.err != "":
				s.alert(c, locales.AccountSettingsNetEaseRefused(), q.err, nil)
			case len(q.matrix) > 0:
				w, _ := c.Size()
				side := min(max(w-120, 140), 220)
				matrix := q.matrix
				ui.Box(c.Key("netease-qr-img")).Size(side, side).Radius(k.radiusSm).Clip().Draw(func(p *ui.Painter, r ui.Rect) {
					p.Fill(r, ui.RGBA(255, 255, 255, 1), 0)
					n := len(matrix)
					quiet := 2
					mod := r.W / float32(n+2*quiet)
					dark := ui.RGBA(0, 0, 0, 1)
					for row := 0; row < n; row++ {
						for col := 0; col < n; col++ {
							if matrix[row][col] {
								p.Fill(ui.Rect{
									X: r.X + float32(col+quiet)*mod,
									Y: r.Y + float32(row+quiet)*mod,
									W: mod + 0.5,
									H: mod + 0.5,
								}, dark, 0)
							}
						}
					}
				})
				msg := locales.AccountSettingsNetEaseQRWaiting()
				switch q.status {
				case netease.QRConfirm:
					msg = locales.AccountSettingsNetEaseQRConfirm()
				case netease.QRExpired:
					msg = locales.AccountSettingsNetEaseQRExpired()
				}
				ui.Text(c, msg).FontSize(k.smallSize()).TextColor(k.muted).TextAlign(ui.Center)
			}
		})
	}, func() {
		if !q.loading && (q.err != "" || q.status == netease.QRExpired) {
			if s.dialogButton(c, "netease-qr-refresh", locales.AccountSettingsNetEaseQRRefresh(), true).Clicked() {
				s.refreshNetEaseQR()
			}
		}
		if s.dialogButton(c, "netease-qr-cancel", locales.ShortcutsCancel(), false).Clicked() {
			q.open = false
		}
	})
}
