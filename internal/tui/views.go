package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/fzn0x/mixmusic/internal/media"
	"github.com/fzn0x/mixmusic/lyrics"
)

func (a *App) render() {
	a.canvas.Resize()
	w, h := a.canvas.Size()
	if w <= 0 || h <= 0 {
		return
	}
	a.canvas.Clear(a.theme.Base)

	// Top header (row 0) + divider (row 1).
	a.renderHeader(w)
	if h > 2 {
		a.canvas.DrawHLine(0, 1, w, '─', a.theme.Border)
	}

	// Footer occupies bottom 4 rows: divider + 3 rows of Now Playing.
	footerH := 4
	contentTop := 2
	contentH := max(0, h-contentTop-footerH)

	if contentH > 0 {
		switch a.view {
		case ViewLyrics:
			a.renderLyrics(w, contentTop, contentH)
		case ViewQueue:
			a.renderQueue(w, contentTop, contentH)
		case ViewLibrary:
			a.renderLibrary(w, contentTop, contentH)
		case ViewSearch:
			a.renderSearch(w, contentTop, contentH)
		case ViewAccounts:
			a.renderAccounts(w, contentTop, contentH)
		}
	}

	if h >= footerH+1 {
		a.renderFooter(w, h-footerH)
	}
	if a.showHelp {
		a.renderHelpOverlay(w, h)
	}

	a.canvas.Flush()
	a.DrawCount++
}

func (a *App) renderHeader(w int) {
	x := 1
	title := a.msg.T("app.title")
	if a.snap.RemoteMode {
		title += " [" + a.msg.T("app.remote")
		if a.snap.RemoteName != "" {
			title += ": " + a.snap.RemoteName
		}
		title += "]"
	}
	x += a.canvas.DrawText(x, 0, w-x, title, a.theme.AccentBold)
	x += 2

	tabs := []struct {
		v   View
		key string
		lbl string
	}{
		{ViewLyrics, "1", a.msg.T("tab.lyrics")},
		{ViewQueue, "2", a.msg.T("tab.queue")},
		{ViewLibrary, "3", a.msg.T("tab.library")},
		{ViewSearch, "4", a.msg.T("tab.search")},
		{ViewAccounts, "5", a.msg.T("tab.accounts")},
	}
	for _, t := range tabs {
		if x >= w-8 {
			break
		}
		label := fmt.Sprintf("[%s]%s", t.key, t.lbl)
		st := a.theme.TabInactive
		if a.view == t.v {
			st = a.theme.TabActive
		}
		x += a.canvas.DrawText(x, 0, w-x-8, label, st)
		x += 1
	}

	helpLbl := "[?]" + a.msg.T("tab.help")
	hw := DisplayWidth(helpLbl)
	if w-hw-1 > x {
		a.canvas.DrawText(w-hw-1, 0, hw, helpLbl, a.theme.Dim)
	}
}

func (a *App) renderLyrics(w, top, h int) {
	if a.snap.Track == nil {
		a.canvas.DrawCentered(0, top+h/2, w, a.msg.T("lyrics.empty"), a.theme.Dim)
		return
	}
	entry, ok := a.lyricsCache[a.snap.Track.ID]
	if !ok || entry.loading {
		a.canvas.DrawCentered(0, top+h/2, w, a.msg.T("lyrics.loading"), a.theme.Dim)
		return
	}
	if entry.err != nil {
		a.canvas.DrawCentered(0, top+h/2, w, a.msg.T("lyrics.none"), a.theme.Dim)
		return
	}
	b := entry.bundle
	if b.Lyrics.Instrumental {
		a.canvas.DrawCentered(0, top+h/2, w, "♪ "+a.msg.T("lyrics.instrumental")+" ♪", a.theme.Accent)
		return
	}
	if len(b.Lyrics.Lines) == 0 {
		a.canvas.DrawCentered(0, top+h/2, w, a.msg.T("lyrics.none"), a.theme.Dim)
		return
	}

	// Build visual rows per lyric line so centering stays accurate when
	// translation and/or romanization lines are enabled.
	type visualRow struct {
		lineIdx int
		kind    int // 0=main, 1=roman, 2=translation
		text    string
	}
	var rows []visualRow
	lineFirstRow := make([]int, len(b.Lyrics.Lines))
	for i, ln := range b.Lyrics.Lines {
		lineFirstRow[i] = len(rows)
		mainText := ln.Text
		rom := ""
		if i < len(b.Romanized) {
			rom = b.Romanized[i]
		}
		tr := ""
		if i < len(b.Translations) {
			tr = b.Translations[i]
		}
		if b.RomanizeOnly && rom != "" {
			rows = append(rows, visualRow{lineIdx: i, kind: 0, text: rom})
		} else {
			rows = append(rows, visualRow{lineIdx: i, kind: 0, text: mainText})
			if rom != "" && rom != mainText {
				rows = append(rows, visualRow{lineIdx: i, kind: 1, text: rom})
			}
		}
		if tr != "" && tr != mainText {
			rows = append(rows, visualRow{lineIdx: i, kind: 2, text: tr})
		}
	}

	pos := EffectivePosition(a.snap, a.clock.Now())
	adjPosMs := pos.Milliseconds() + int64(b.OffsetMs)

	activeLine := -1
	startRow := 0
	if b.Lyrics.Synced {
		activeLine = ActiveLyricIndex(b.Lyrics.Lines, adjPosMs)
		anchorRow := 0
		if activeLine >= 0 && activeLine < len(lineFirstRow) {
			anchorRow = lineFirstRow[activeLine]
		}
		startRow = anchorRow - h/2
	} else {
		maxScroll := max(0, len(rows)-h)
		a.lyricsScroll = clamp(a.lyricsScroll, 0, maxScroll)
		startRow = a.lyricsScroll
	}

	// Reserve last row for source attribution if space allows.
	drawH := h
	if b.Lyrics.Source != "" && h >= 4 {
		drawH = h - 1
		src := b.Lyrics.Source
		a.canvas.DrawText(max(1, w-DisplayWidth(src)-1), top+h-1, w-2, src, a.theme.Dim)
	}

	for r := 0; r < drawH; r++ {
		idx := startRow + r
		if idx < 0 || idx >= len(rows) {
			continue
		}
		vr := rows[idx]
		y := top + r
		if vr.kind != 0 {
			st := a.theme.LyricSub
			if vr.lineIdx == activeLine {
				st = a.theme.Accent
			}
			a.canvas.DrawCentered(1, y, w-2, vr.text, st)
			continue
		}
		if !b.Lyrics.Synced {
			a.canvas.DrawCentered(1, y, w-2, vr.text, a.theme.Base)
			continue
		}
		if vr.lineIdx == activeLine {
			ln := b.Lyrics.Lines[vr.lineIdx]
			if len(ln.Words) > 0 && !b.RomanizeOnly {
				a.drawWordTimedLine(1, y, w-2, ln.Words, adjPosMs)
			} else {
				a.canvas.DrawCentered(1, y, w-2, vr.text, a.theme.LyricNow)
			}
		} else if vr.lineIdx < activeLine {
			a.canvas.DrawCentered(1, y, w-2, vr.text, a.theme.LyricPast)
		} else {
			a.canvas.DrawCentered(1, y, w-2, vr.text, a.theme.Base)
		}
	}
}

func (a *App) drawWordTimedLine(x, y, width int, words []lyrics.Word, adjPosMs int64) {
	if width <= 0 {
		return
	}
	var full strings.Builder
	for _, wd := range words {
		full.WriteString(wd.Text)
	}
	totalW := DisplayWidth(full.String())
	if totalW > width {
		// Fall back to truncated active line if wider than viewport.
		a.canvas.DrawCentered(x, y, width, full.String(), a.theme.LyricNow)
		return
	}
	curX := x + (width-totalW)/2
	for _, wd := range words {
		st := a.theme.LyricWordTo
		if int64(wd.StartMs) <= adjPosMs {
			st = a.theme.LyricWordOn
		}
		curX += a.canvas.DrawText(curX, y, x+width-curX, wd.Text, st)
	}
}

func (a *App) renderQueue(w, top, h int) {
	if len(a.snap.Queue) == 0 {
		a.canvas.DrawCentered(0, top+h/2, w, a.msg.T("queue.empty"), a.theme.Dim)
		return
	}
	a.queueCursor = clamp(a.queueCursor, 0, len(a.snap.Queue)-1)
	listH := max(1, h-1)
	start := listStart(a.queueCursor, len(a.snap.Queue), listH)
	for row := 0; row < listH && start+row < len(a.snap.Queue); row++ {
		i := start + row
		item := a.snap.Queue[i]
		y := top + row
		prefix := "  "
		if i == a.snap.Index {
			prefix = "▸ "
		}
		heart := " "
		if !a.snap.RemoteMode && a.backend.IsLiked(item.Track.ID) {
			heart = "♥"
		}
		dur := ""
		if item.Track.DurationMs > 0 {
			dur = formatDuration(time.Duration(item.Track.DurationMs) * time.Millisecond)
		}
		src := sourceBadge(item.Track.Source)
		right := strings.TrimSpace(fmt.Sprintf("%s %s %s", heart, src, dur))
		rw := DisplayWidth(right)
		leftW := max(10, w-rw-3)
		label := fmt.Sprintf("%s%d. %s", prefix, i+1, item.Track.Title)
		if ar := formatArtists(item.Track.Artists); ar != "" {
			label += " — " + ar
		}
		st := a.theme.Base
		if i == a.snap.Index {
			st = a.theme.AccentBold
		}
		if i == a.queueCursor {
			st = a.theme.Selected
			a.canvas.FillLine(0, y, w, st)
		}
		a.canvas.DrawText(1, y, leftW, label, st)
		if rw > 0 && w-rw-1 > leftW {
			a.canvas.DrawText(w-rw-1, y, rw, right, st)
		}
	}
	a.canvas.DrawText(1, top+h-1, w-2, a.msg.T("queue.hint"), a.theme.Dim)
}

func (a *App) renderLibrary(w, top, h int) {
	if a.snap.RemoteMode {
		a.canvas.DrawCentered(0, top+h/2, w, a.msg.T("library.remote"), a.theme.Dim)
		return
	}
	// Sub-tab header row.
	secs := []struct {
		sec LibrarySection
		lbl string
	}{
		{LibLiked, a.msg.T("library.liked")},
		{LibMixes, a.msg.T("library.mixes")},
		{LibServices, a.msg.T("library.services")},
		{LibHistory, a.msg.T("library.history")},
	}
	x := 1
	for _, s := range secs {
		st := a.theme.TabInactive
		if a.libSection == s.sec {
			st = a.theme.TabActive
		}
		x += a.canvas.DrawText(x, top, w-x, s.lbl, st) + 2
	}
	if a.libDrill != nil {
		a.canvas.DrawText(x, top, max(0, w-x-1), "› "+a.libDrill.title, a.theme.Bold)
	}

	bodyTop := top + 2
	bodyH := max(1, h-3)
	if a.drillLoading || (a.libSection == LibServices && a.servicesLoading) {
		a.canvas.DrawCentered(0, bodyTop+bodyH/2, w, a.msg.T("library.loading"), a.theme.Dim)
		a.canvas.DrawText(1, top+h-1, w-2, a.msg.T("library.hint"), a.theme.Dim)
		return
	}

	if a.libDrill != nil {
		a.renderTrackList(a.libDrill.tracks, a.libCursor, w, bodyTop, bodyH)
	} else {
		switch a.libSection {
		case LibLiked:
			a.renderTrackList(a.backend.LikedTracks(), a.libCursor, w, bodyTop, bodyH)
		case LibHistory:
			a.renderTrackList(a.backend.History(), a.libCursor, w, bodyTop, bodyH)
		case LibMixes:
			a.renderPlaylistList(a.backend.MixyunPlaylists(), a.libCursor, w, bodyTop, bodyH)
		case LibServices:
			pls := a.flatServicePlaylists()
			if len(pls) == 0 && a.servicesErr != "" {
				a.canvas.DrawCentered(0, bodyTop+bodyH/2, w, a.servicesErr, a.theme.Error)
			} else {
				a.renderPlaylistList(pls, a.libCursor, w, bodyTop, bodyH)
			}
		}
	}
	a.canvas.DrawText(1, top+h-1, w-2, a.msg.T("library.hint"), a.theme.Dim)
}

func (a *App) renderSearch(w, top, h int) {
	if a.snap.RemoteMode {
		a.canvas.DrawCentered(0, top+h/2, w, a.msg.T("search.remote"), a.theme.Dim)
		return
	}
	// Row 0: Search input bar.
	prompt := a.msg.T("search.prompt")
	px := a.canvas.DrawText(1, top, w-2, prompt, a.theme.AccentBold)
	inputStr := string(a.searchInput)
	stInput := a.theme.Base
	if a.searchTyping {
		stInput = a.theme.Bold
	}
	iw := a.canvas.DrawText(1+px, top, max(1, w-2-px), inputStr, stInput)
	if a.searchTyping {
		a.canvas.SetCursor(min(w-1, 1+px+iw), top)
	}

	// Row 1: Category tabs + page indicator.
	tabs := []struct {
		t   SearchTab
		lbl string
		n   int
	}{
		{SearchSongs, a.msg.T("search.songs"), len(a.allSearchTracks())},
		{SearchAlbums, a.msg.T("search.albums"), len(a.allSearchAlbums())},
		{SearchArtists, a.msg.T("search.artists"), len(a.allSearchArtists())},
		{SearchPlaylists, a.msg.T("search.playlists"), len(a.allSearchPlaylists())},
	}
	x := 1
	for _, tb := range tabs {
		st := a.theme.TabInactive
		if a.searchTab == tb.t {
			st = a.theme.TabActive
		}
		lbl := fmt.Sprintf("%s(%d)", tb.lbl, tb.n)
		x += a.canvas.DrawText(x, top+1, max(0, w-x-12), lbl, st) + 2
	}
	if a.searchDrill != nil {
		a.canvas.DrawText(x, top+1, max(0, w-x-1), "› "+a.searchDrill.title, a.theme.Bold)
	} else if a.searchTotalPages() > 1 {
		pg := fmt.Sprintf("%d/%d", a.searchPage+1, a.searchTotalPages())
		pw := DisplayWidth(pg)
		a.canvas.DrawText(w-pw-1, top+1, pw, pg, a.theme.Dim)
	}

	bodyTop := top + 3
	bodyH := max(1, h-4)
	switch {
	case a.searchLoading || a.drillLoading:
		a.canvas.DrawCentered(0, bodyTop+bodyH/2, w, a.msg.T("search.searching"), a.theme.Dim)
	case a.searchDrill != nil:
		a.renderTrackList(a.searchDrill.tracks, a.searchCursor, w, bodyTop, bodyH)
	case a.searchQuery == "":
		a.canvas.DrawCentered(0, bodyTop+bodyH/2, w, a.msg.T("search.empty"), a.theme.Dim)
	case a.searchErr != "" && a.searchTotalCount() == 0:
		a.canvas.DrawCentered(0, bodyTop+bodyH/2, w, a.searchErr, a.theme.Error)
	default:
		ps := a.searchPageSize()
		start := a.searchPage * ps
		switch a.searchTab {
		case SearchSongs:
			all := a.allSearchTracks()
			if start < len(all) {
				a.renderTrackList(all[start:min(len(all), start+ps)], a.searchCursor, w, bodyTop, bodyH)
			} else {
				a.canvas.DrawCentered(0, bodyTop+bodyH/2, w, a.msg.T("search.none"), a.theme.Dim)
			}
		case SearchAlbums:
			all := a.allSearchAlbums()
			if start < len(all) {
				slice := all[start:min(len(all), start+ps)]
				a.renderAlbumList(slice, a.searchCursor, w, bodyTop, bodyH)
			} else {
				a.canvas.DrawCentered(0, bodyTop+bodyH/2, w, a.msg.T("search.none"), a.theme.Dim)
			}
		case SearchArtists:
			all := a.allSearchArtists()
			if start < len(all) {
				slice := all[start:min(len(all), start+ps)]
				a.renderArtistList(slice, a.searchCursor, w, bodyTop, bodyH)
			} else {
				a.canvas.DrawCentered(0, bodyTop+bodyH/2, w, a.msg.T("search.none"), a.theme.Dim)
			}
		case SearchPlaylists:
			all := a.allSearchPlaylists()
			if start < len(all) {
				slice := all[start:min(len(all), start+ps)]
				a.renderPlaylistList(slice, a.searchCursor, w, bodyTop, bodyH)
			} else {
				a.canvas.DrawCentered(0, bodyTop+bodyH/2, w, a.msg.T("search.none"), a.theme.Dim)
			}
		}
	}
	a.canvas.DrawText(1, top+h-1, w-2, a.msg.T("search.hint"), a.theme.Dim)
}

func (a *App) renderAccounts(w, top, h int) {
	if a.snap.RemoteMode {
		a.canvas.DrawCentered(0, top+h/2, w, a.msg.T("accounts.remote"), a.theme.Dim)
		return
	}
	if a.qrActive {
		if a.qrLoading {
			a.canvas.DrawCentered(0, top+h/2, w, a.msg.T("np.loading"), a.theme.Dim)
			return
		}
		lines := RenderQRHalfBlocks(a.qrLogin.Matrix, true)
		startY := top + max(0, (h-len(lines)-2)/2)
		for i, ln := range lines {
			if startY+i >= top+h-1 {
				break
			}
			a.canvas.DrawCentered(0, startY+i, w, ln, a.theme.Base)
		}
		a.canvas.DrawCentered(0, min(top+h-1, startY+len(lines)+1), w, a.qrStatus, a.theme.AccentBold)
		return
	}
	if a.accountsLoading {
		a.canvas.DrawCentered(0, top+h/2, w, a.msg.T("np.loading"), a.theme.Dim)
		return
	}
	a.canvas.DrawText(1, top, w-2, a.msg.T("accounts.title"), a.theme.Bold)
	for i, acc := range a.accounts {
		y := top + 2 + i*2
		if y >= top+h-1 {
			break
		}
		status := a.msg.T("accounts.signedOut")
		stStatus := a.theme.Dim
		if acc.SignedIn {
			status = a.msg.T("accounts.signedIn")
			if acc.Detail != "" {
				status += " (" + acc.Detail + ")"
			}
			stStatus = a.theme.Success
		}
		st := a.theme.Base
		if i == a.accountCursor {
			st = a.theme.Selected
			stStatus = a.theme.Selected
			a.canvas.FillLine(0, y, w, st)
		}
		n := a.canvas.DrawText(2, y, w/2, acc.Name, st)
		a.canvas.DrawText(4+n, y, max(0, w-n-5), status, stStatus)
		if y+1 < top+h-1 {
			note := a.msg.T("accounts.desktop")
			if acc.SupportsQR {
				note = a.msg.T("accounts.neteaseTip")
			}
			a.canvas.DrawText(4, y+1, w-5, note, a.theme.Dim)
		}
	}
}

func (a *App) renderTrackList(tracks []media.Track, cursor, w, top, h int) {
	if len(tracks) == 0 {
		a.canvas.DrawCentered(0, top+h/2, w, a.msg.T("library.empty"), a.theme.Dim)
		return
	}
	cursor = clamp(cursor, 0, len(tracks)-1)
	start := listStart(cursor, len(tracks), h)
	for row := 0; row < h && start+row < len(tracks); row++ {
		i := start + row
		t := tracks[i]
		y := top + row
		heart := " "
		if a.backend.IsLiked(t.ID) {
			heart = "♥"
		}
		dur := ""
		if t.DurationMs > 0 {
			dur = formatDuration(time.Duration(t.DurationMs) * time.Millisecond)
		}
		right := strings.TrimSpace(fmt.Sprintf("%s %s %s", heart, sourceBadge(t.Source), dur))
		rw := DisplayWidth(right)
		leftW := max(10, w-rw-3)
		label := t.Title
		if ar := formatArtists(t.Artists); ar != "" {
			label += " — " + ar
		}
		st := a.theme.Base
		if i == cursor {
			st = a.theme.Selected
			a.canvas.FillLine(0, y, w, st)
		}
		a.canvas.DrawText(1, y, leftW, label, st)
		if rw > 0 && w-rw-1 > leftW {
			a.canvas.DrawText(w-rw-1, y, rw, right, st)
		}
	}
}

func (a *App) renderPlaylistList(pls []media.Playlist, cursor, w, top, h int) {
	if len(pls) == 0 {
		a.canvas.DrawCentered(0, top+h/2, w, a.msg.T("library.empty"), a.theme.Dim)
		return
	}
	cursor = clamp(cursor, 0, len(pls)-1)
	start := listStart(cursor, len(pls), h)
	for row := 0; row < h && start+row < len(pls); row++ {
		i := start + row
		pl := pls[i]
		y := top + row
		right := sourceBadge(pl.Source)
		if pl.TrackCount > 0 {
			right = fmt.Sprintf("%d  %s", pl.TrackCount, right)
		}
		rw := DisplayWidth(right)
		leftW := max(10, w-rw-3)
		label := pl.Title
		if pl.Owner != "" {
			label += " — " + pl.Owner
		}
		st := a.theme.Base
		if i == cursor {
			st = a.theme.Selected
			a.canvas.FillLine(0, y, w, st)
		}
		a.canvas.DrawText(1, y, leftW, label, st)
		if rw > 0 && w-rw-1 > leftW {
			a.canvas.DrawText(w-rw-1, y, rw, right, st)
		}
	}
}

func (a *App) renderAlbumList(albums []media.Album, cursor, w, top, h int) {
	if len(albums) == 0 {
		a.canvas.DrawCentered(0, top+h/2, w, a.msg.T("search.none"), a.theme.Dim)
		return
	}
	cursor = clamp(cursor, 0, len(albums)-1)
	start := listStart(cursor, len(albums), h)
	for row := 0; row < h && start+row < len(albums); row++ {
		i := start + row
		al := albums[i]
		y := top + row
		right := sourceBadge(al.Source)
		rw := DisplayWidth(right)
		label := al.Title
		if ar := formatArtists(al.Artists); ar != "" {
			label += " — " + ar
		}
		st := a.theme.Base
		if i == cursor {
			st = a.theme.Selected
			a.canvas.FillLine(0, y, w, st)
		}
		a.canvas.DrawText(1, y, max(10, w-rw-3), label, st)
		if rw > 0 {
			a.canvas.DrawText(w-rw-1, y, rw, right, st)
		}
	}
}

func (a *App) renderArtistList(artists []media.Artist, cursor, w, top, h int) {
	if len(artists) == 0 {
		a.canvas.DrawCentered(0, top+h/2, w, a.msg.T("search.none"), a.theme.Dim)
		return
	}
	cursor = clamp(cursor, 0, len(artists)-1)
	start := listStart(cursor, len(artists), h)
	for row := 0; row < h && start+row < len(artists); row++ {
		i := start + row
		ar := artists[i]
		y := top + row
		right := sourceBadge(ar.Source)
		rw := DisplayWidth(right)
		st := a.theme.Base
		if i == cursor {
			st = a.theme.Selected
			a.canvas.FillLine(0, y, w, st)
		}
		a.canvas.DrawText(1, y, max(10, w-rw-3), ar.Name, st)
		if rw > 0 {
			a.canvas.DrawText(w-rw-1, y, rw, right, st)
		}
	}
}

func (a *App) renderFooter(w, top int) {
	a.canvas.DrawHLine(0, top, w, '─', a.theme.Border)

	// Row 1: Play state + Track title — artist · album + Source + Modes.
	y1 := top + 1
	icon := "❚❚"
	if a.snap.Loading {
		icon = "…"
	} else if a.snap.Playing {
		icon = "▶ "
	}
	var badges []string
	if a.snap.Track != nil {
		if sb := sourceBadge(a.snap.Track.Source); sb != "" {
			badges = append(badges, "["+sb+"]")
		}
		if !a.snap.RemoteMode && a.backend.IsLiked(a.snap.Track.ID) {
			badges = append(badges, "♥")
		}
	}
	if a.snap.Shuffle {
		badges = append(badges, a.msg.T("np.shuffle"))
	}
	if rpt := repeatLabel(a.snap.Repeat, a.msg); rpt != "" {
		badges = append(badges, rpt)
	}
	rightStr := strings.Join(badges, " ")
	rw := DisplayWidth(rightStr)

	leftStr := a.msg.T("np.nothing")
	if a.snap.Track != nil {
		leftStr = a.snap.Track.Title
		if ar := formatArtists(a.snap.Track.Artists); ar != "" {
			leftStr += " — " + ar
		}
		if a.snap.Track.Album != nil && a.snap.Track.Album.Name != "" {
			leftStr += " · " + a.snap.Track.Album.Name
		}
	}
	a.canvas.DrawText(1, y1, 3, icon, a.theme.AccentBold)
	a.canvas.DrawText(4, y1, max(8, w-rw-6), leftStr, a.theme.Bold)
	if rw > 0 && w-rw-1 > 4 {
		a.canvas.DrawText(w-rw-1, y1, rw, rightStr, a.theme.Badge)
	}

	// Row 2: Progress bar + elapsed/duration + volume.
	y2 := top + 2
	pos := EffectivePosition(a.snap, a.clock.Now())
	dur := a.snap.Duration
	timeStr := formatDuration(pos) + "/" + formatDuration(dur)
	if a.snap.Live {
		timeStr = a.msg.T("np.live")
	}
	volPct := int(a.snap.Volume*100 + 0.5)
	volStr := fmt.Sprintf("%s %3d%%", a.msg.T("np.vol"), volPct)
	if a.snap.Muted {
		volStr = a.msg.T("np.muted")
	}

	rightMeta := " " + timeStr + "  " + volStr
	rmw := DisplayWidth(rightMeta)
	barW := max(6, w-rmw-2)
	filled := 0
	if a.snap.Live {
		filled = barW
	} else if dur > 0 && pos > 0 {
		filled = int(float64(pos) / float64(dur) * float64(barW))
		filled = clamp(filled, 0, barW)
	}
	for i := 0; i < barW; i++ {
		ch := '─'
		st := a.theme.ProgressOff
		if i < filled {
			ch = '━'
			st = a.theme.ProgressOn
		} else if i == filled && a.snap.Track != nil && !a.snap.Live {
			ch = '●'
			st = a.theme.AccentBold
		}
		a.canvas.SetCell(1+i, y2, ch, st)
	}
	a.canvas.DrawText(1+barW, y2, rmw, rightMeta, a.theme.Dim)

	// Row 3: Toast / error or subtle key hints.
	y3 := top + 3
	switch {
	case a.toast != "":
		a.canvas.DrawText(1, y3, w-2, a.toast, a.theme.Accent)
	case a.snap.Error != "":
		a.canvas.DrawText(1, y3, w-2, a.snap.Error, a.theme.Error)
	default:
		a.canvas.DrawText(1, y3, w-2, a.msg.T("footer.hint"), a.theme.Dim)
	}
}

func (a *App) renderHelpOverlay(w, h int) {
	twoCol := w >= 72
	rowsNeeded := len(DefaultBindings)
	boxW := min(w-4, 62)
	if twoCol {
		rowsNeeded = (len(DefaultBindings) + 1) / 2
		boxW = min(w-2, 76)
	}
	boxH := min(h-2, rowsNeeded+4)
	if boxW < 24 || boxH < 8 {
		return
	}
	x0 := (w - boxW) / 2
	y0 := (h - boxH) / 2

	for y := y0; y < y0+boxH; y++ {
		a.canvas.FillLine(x0, y, boxW, a.theme.Base)
	}
	a.canvas.SetCell(x0, y0, '┌', a.theme.Accent)
	a.canvas.DrawHLine(x0+1, y0, boxW-2, '─', a.theme.Accent)
	a.canvas.SetCell(x0+boxW-1, y0, '┐', a.theme.Accent)
	a.canvas.SetCell(x0, y0+boxH-1, '└', a.theme.Accent)
	a.canvas.DrawHLine(x0+1, y0+boxH-1, boxW-2, '─', a.theme.Accent)
	a.canvas.SetCell(x0+boxW-1, y0+boxH-1, '┘', a.theme.Accent)
	for y := y0 + 1; y < y0+boxH-1; y++ {
		a.canvas.SetCell(x0, y, '│', a.theme.Accent)
		a.canvas.SetCell(x0+boxW-1, y, '│', a.theme.Accent)
	}

	a.canvas.DrawCentered(x0+1, y0+1, boxW-2, a.msg.T("help.title"), a.theme.AccentBold)
	maxRows := boxH - 3
	if twoCol {
		half := (len(DefaultBindings) + 1) / 2
		colW := (boxW - 4) / 2
		keyW := 14
		for i := 0; i < half && i < maxRows; i++ {
			y := y0 + 2 + i
			b1 := DefaultBindings[i]
			a.canvas.DrawText(x0+2, y, keyW, b1.Display, a.theme.AccentBold)
			a.canvas.DrawText(x0+2+keyW, y, max(4, colW-keyW-1), a.msg.T(b1.LabelKey), a.theme.Base)
			if j := i + half; j < len(DefaultBindings) {
				b2 := DefaultBindings[j]
				x2 := x0 + 2 + colW + 1
				a.canvas.DrawText(x2, y, keyW, b2.Display, a.theme.AccentBold)
				a.canvas.DrawText(x2+keyW, y, max(4, boxW-4-colW-1-keyW), a.msg.T(b2.LabelKey), a.theme.Base)
			}
		}
		return
	}
	for i := 0; i < len(DefaultBindings) && i < maxRows; i++ {
		b := DefaultBindings[i]
		y := y0 + 2 + i
		a.canvas.DrawText(x0+3, y, 16, b.Display, a.theme.AccentBold)
		a.canvas.DrawText(x0+20, y, boxW-22, a.msg.T(b.LabelKey), a.theme.Base)
	}
}

func listStart(cursor, total, height int) int {
	if total <= height || height <= 0 {
		return 0
	}
	start := cursor - height/2
	if start < 0 {
		start = 0
	}
	if start+height > total {
		start = total - height
	}
	return start
}
