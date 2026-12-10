package main

// The phone's now playing sheet (#890): the player bar of the phone's
// layout opens it, full height, over the page. Its three pages, which a
// finger swipes between or its chips choose, hold the cover and the
// controls, the lyrics, and the queue. A swipe down, a tap above it and
// back close it.

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"github.com/fzn0x/mixmusic/internal/media"
	"github.com/fzn0x/mixmusic/locales"
)

// sheetPagerState holds the horizontal pager state of the now playing sheet.
type sheetPagerState struct {
	Page   int
	offset ui.Point
	width  float32
	last   int
}

// The sheet's pages, in their order.
const (
	sheetPlaying = iota
	sheetLyrics
	sheetQueue
	sheetPages
)

// sheetGap is the room the sheet leaves above it, under the status bar.
const sheetGap = 8

// openNowSheet opens the now playing sheet over the page shown, at its
// first page.
func (s *shell) openNowSheet() {
	s.phone.sheet, s.phone.sheetAt = true, s.router.Location()
	s.phone.pages.Page = sheetPlaying
}

// nowSheet is the now playing sheet, while it's open: as tall as the
// window under its status bar. A link in it to another page, as an
// album's, closes it as that page shows.
func (s *shell) nowSheet(c *ui.Context) {
	if s.phone.sheet && s.router.Location() != s.phone.sheetAt {
		s.phone.sheet = false
	}
	_, h := c.Size()
	if h <= 0 {
		return
	}
	top, _, _, _ := c.SafeArea()
	tall := max((h-top-sheetGap)/h, 0.5)
	bg := s.lk.bg
	mobile.Sheet(c, &s.phone.sheet, mobile.SheetOptions{Detents: []float32{tall}, Background: &bg, Label: locales.NowPlayingTitle()}, func() {
		s.nowSheetContent(c)
	})
}

// nowSheetContent is what the sheet holds: a way to close it and the chips
// of its pages, over the pages.
func (s *shell) nowSheetContent(c *ui.Context) {
	pg := &s.phone.pages
	titles := []string{locales.NowPlayingTitle(), s.lyricsTitle(), locales.PanelUpNext()}
	ui.Row(c).Shrink(0).Gap(8).Padding(0, 12, 8).AlignItems(ui.Center).Children(func() {
		closeBtn := s.iconButton(c, "sheet-close", "chevronDown", locales.PanelClose(locales.NowPlayingTitle()), false, 20)
		if s.set.FrostedGlass {
			closeBtn.Material(s.phoneFrost())
		}
		if closeBtn.Clicked() {
			s.phone.sheet = false
		}
		ui.Row(c).Grow(1).MinWidth(0).Children(func() {
			words := make([]string, len(titles))
			for i, t := range titles {
				words[i] = s.lk.words(t)
			}
			before := pg.Page
			s.chips(c, words, nil, &pg.Page)
			if pg.Page != before {
				s.tick(feelSelection)
			}
		})
	})
	s.sheetPager(c, pg, sheetPages, func(i int) {
		switch i {
		case sheetPlaying:
			s.sheetPlayingPage(c)
		case sheetLyrics:
			s.sheetLyricsPage(c)
		case sheetQueue:
			ui.Column(c).Fill().Children(func() {
				ui.Row(c).Shrink(0).Justify(ui.End).Padding(0, 20, 4).Children(func() { s.clearQueueButton(c) })
				s.queueEntries(c)
			})
		}
	}).Grow(1).MinHeight(0)
}

// sheetPager slides between the now playing sheet's pages without reading
// DragOffset each frame, so MyGo translates the track on the compositor
// without rebuilding all pages during the drag or settle spring. It snaps
// across past a 25% threshold and updates Page immediately so rapid swipes
// never stall on the previous page.
func (s *shell) sheetPager(c *ui.Context, st *sheetPagerState, count int, page func(i int)) ui.Element {
	box := ui.Box(c.Key("sheet-pager")).Clip().Role(ui.RoleGroup)
	width := box.Bounds().W
	if width <= 0 {
		c.AnimationFrame()
		return box
	}
	if count <= 0 {
		return box
	}
	st.Page = max(0, min(st.Page, count-1))
	box.Children(func() {
		points := make([]ui.Point, count)
		for i := range points {
			points[i] = ui.Point{X: -float32(i) * width}
		}
		track := ui.Row(c.Key("sheet-pager-track")).Absolute().Left(0).Top(0).Bottom(0).Width(width * float32(count))
		if st.width != width {
			st.width = width
			st.offset = points[st.Page]
		}
		if st.last != st.Page {
			st.last = st.Page
			st.offset = points[st.Page]
		}
		track.Draggable(&st.offset, ui.DraggableOptions{
			Axis:      ui.Horizontal,
			Bounds:    &ui.Rect{X: -float32(count-1) * width, W: float32(count-1) * width},
			Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond}},
			Snap: func(p ui.Point) ui.Point {
				origin := points[st.Page].X
				delta := p.X - origin
				to := st.Page
				switch {
				case delta <= -0.25*width && st.Page+1 < count:
					to = st.Page + 1
				case delta >= 0.25*width && st.Page > 0:
					to = st.Page - 1
				}
				if to != st.Page {
					s.tick(feelSelection)
				}
				st.Page, st.last = to, to
				return points[to]
			},
		})
		track.Children(func() {
			for i := range count {
				cell := ui.Box(c.Key(i)).Width(width).Shrink(0).FillHeight()
				cell.Children(func() { page(i) })
			}
		})
	})
	return box
}

// sheetPlayingPage is the sheet's first page: the cover, the title and the
// artists of what plays, where it is in the track, and its controls, or
// that nothing plays. On a screen taller than they need, the title, the
// seek bar and the buttons go to the foot, and the cover to the middle of
// the room over them, as the player apps of phones lay them out, rather
// than leave the foot empty (#1036); on a shorter one, the page scrolls.
func (s *shell) sheetPlayingPage(c *ui.Context) {
	k := &s.lk
	cur, ok := s.st.Current()
	page := ui.Scroll(c).Fill()
	page.Children(func() {
		col := ui.Column(c).Padding(8, 24, 24).Gap(16).AlignItems(ui.Center).MinHeight(page.Bounds().H)
		col.Children(func() {
			if !ok {
				ui.Text(c, k.words(locales.NowPlayingNothing())).FontSize(k.bigSize()).FontWeight(k.displayWeight()).Font(k.display).
					TextColor(k.accent).TextAlign(ui.Center)
				ui.Text(c, locales.NowPlayingEmpty()).FontSize(k.bodySize()).TextColor(k.muted).TextAlign(ui.Center)
				return
			}
			t := cur.Track
			w, h := c.Size()
			size := max(min(w-48, h*0.42), 120)
			ui.Box(c.Key("sheet-room-above")).Grow(1)
			// The picture of the music video that plays, or the clip of
			// the album that loops, as the now playing page shows them
			// (#904); else the cover.
			if !s.sheetSleeve(c, t, size) {
				s.cover(c, "sheet-cover", t.Artwork, size, false)
			}
			ui.Box(c.Key("sheet-room")).Grow(1)
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				title := ui.Text(c, t.Title).FontSize(k.subtitleSize()).Font(k.display).MaxLines(2)
				k.labelWeight(title)
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					s.sourceMark(c, t.Source, false)
					s.artistLinks(c, "sheet-artists", t.Artists, k.muted)
				})
			})
			s.progress(c)
			s.transport(c)
			actions := ui.Row(c).Gap(4).AlignItems(ui.Center)
			if s.set.FrostedGlass {
				actions.Padding(4, 10).Radius(24).Material(s.phoneFrost())
			}
			actions.Children(func() {
				s.likeButton(c, "sheet-like", t, 20)
				s.dislikeButton(c, "sheet-dislike", t, 20)
				// An episode has details, not lyrics: nothing to show full screen.
				if !t.IsEpisode() && s.iconButton(c, "sheet-stage", "expand", locales.LyricsFullScreen(), false, 20).Clicked() {
					s.toggleStage()
				}
			})
		})
	})
}

// sheetSleeve shows, size wide, the picture of the music video that plays,
// or the clip of t's album that loops, as the now playing page's sleeve
// does, with the box over it that keeps fingers from the page and opens the
// track's menu: false when it shows neither.
func (s *shell) sheetSleeve(c *ui.Context, t media.Track, size float32) bool {
	if rec, ok := s.videoTrack(); ok {
		s.videoSleeve(c, t, rec, size)
		return true
	}
	return s.clipSleeve(c, t, size)
}

// sheetLyricsPage is the sheet's lyrics, large, with the full-screen
// lyrics and their search above them once they came: or an episode's
// details.
func (s *shell) sheetLyricsPage(c *ui.Context) {
	ui.Column(c).Fill().Children(func() {
		if cur, ok := s.st.Current(); ok && !cur.Track.IsEpisode() {
			ui.Row(c).Shrink(0).Justify(ui.End).Gap(4).Padding(0, 16, 4).Children(func() {
				if s.iconButton(c, "sheet-lyrics-stage", "expand", locales.LyricsFullScreen(), false, 18).Clicked() {
					s.toggleStage()
				}
			})
		}
		s.lyricsWith(c, lyricsOptions{large: true, sheet: true})
	})
}
