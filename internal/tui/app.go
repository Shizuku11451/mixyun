package tui

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/fzn0x/mixmusic/internal/core/catalog"
	"github.com/fzn0x/mixmusic/internal/media"
	"github.com/fzn0x/mixmusic/internal/netease"
	"github.com/fzn0x/mixmusic/internal/player"
	"github.com/fzn0x/mixmusic/lyrics"
)

// View identifies the active main screen tab.
type View int

const (
	ViewLyrics View = iota
	ViewQueue
	ViewLibrary
	ViewSearch
	ViewAccounts
)

// LibrarySection identifies the sub-tab inside the Library view.
type LibrarySection int

const (
	LibLiked LibrarySection = iota
	LibMixes
	LibServices
	LibHistory
)

// SearchTab identifies the result category inside the Search view.
type SearchTab int

const (
	SearchSongs SearchTab = iota
	SearchAlbums
	SearchArtists
	SearchPlaylists
)

// Options configures an App instance.
type Options struct {
	Screen  tcell.Screen
	SyncOut io.Writer
	Backend Backend
	Clock   Clock
	Locale  string
}

type asyncMsg struct {
	fn func(a *App)
}

type lyricsEntry struct {
	trackID string
	bundle  LyricsBundle
	err     error
	loading bool
}

type drillLevel struct {
	title  string
	tracks []media.Track
}

// App is the event-driven Mixyun terminal UI.
type App struct {
	screen  tcell.Screen
	canvas  *Canvas
	backend Backend
	clock   Clock
	msg     *Messages
	theme   Theme

	view     View
	showHelp bool

	snap Snapshot

	// Lyrics cache: bounded to current + next track (at most 2 entries).
	lyricsCache  map[string]*lyricsEntry
	lyricsScroll int

	// Queue cursor.
	queueCursor int

	// Library state.
	libSection      LibrarySection
	libCursor       int
	serviceGroups   []ServicePlaylistGroup
	servicesLoaded  bool
	servicesLoading bool
	servicesErr     string
	libDrill        *drillLevel
	drillLoading    bool

	// Search state.
	searchInput   []rune
	searchTyping  bool
	searchTab     SearchTab
	searchCursor  int
	searchPage    int
	searchLoading bool
	searchQuery   string
	searchRes     catalog.SearchResponse
	searchErr     string
	searchDrill   *drillLevel

	// Accounts / NetEase QR state.
	accounts        []AccountStatus
	accountsLoaded  bool
	accountsLoading bool
	accountCursor   int
	qrActive        bool
	qrLogin         QRLogin
	qrStatus        string
	qrLoading       bool
	qrPollCancel    context.CancelFunc

	toast string

	// Runtime loop channels.
	asyncCh chan asyncMsg
	quit    bool
	flushed bool

	// Metrics for tests & diagnostics.
	firstFrame atomic.Pointer[time.Time]
	DrawCount  int
}

// FirstFrameAt returns when the first frame finished rendering (zero if not yet rendered).
func (a *App) FirstFrameAt() time.Time {
	if p := a.firstFrame.Load(); p != nil {
		return *p
	}
	return time.Time{}
}

// New creates an initialized TUI App. First frame is drawn synchronously in
// Run before any network call.
func New(opts Options) *App {
	clk := opts.Clock
	if clk == nil {
		clk = RealClock{}
	}
	set := opts.Backend.Settings()
	a := &App{
		screen:      opts.Screen,
		canvas:      NewCanvas(opts.Screen, opts.SyncOut),
		backend:     opts.Backend,
		clock:       clk,
		msg:         NewMessages(opts.Locale),
		theme:       NewTheme(set.Appearance, opts.Screen.Colors()),
		view:        ViewLyrics,
		lyricsCache: map[string]*lyricsEntry{},
		asyncCh:     make(chan asyncMsg, 32),
	}
	a.snap = a.backend.Snapshot()
	return a
}

// Run executes the event-driven TUI loop until the user quits or ctx is canceled.
// It flushes backend state before returning.
func (a *App) Run(ctx context.Context) error {
	defer a.flushOnce()

	// Draw the first frame immediately before any network call or subscription wait.
	a.render()
	now := a.clock.Now()
	a.firstFrame.Store(&now)

	// Lazily fetch lyrics for the current track (if one is already queued/playing).
	a.syncLyricsForSnapshot()

	stateCh := make(chan struct{}, 1)
	unsub := a.backend.Subscribe(func() {
		select {
		case stateCh <- struct{}{}:
		default:
		}
	})
	defer unsub()

	evCh := make(chan tcell.Event, 32)
	stopPoll := make(chan struct{})
	go func() {
		for {
			ev := a.screen.PollEvent()
			if ev == nil {
				return
			}
			select {
			case evCh <- ev:
			case <-stopPoll:
				return
			}
		}
	}()
	defer close(stopPoll)

	var timer Timer
	var timerC <-chan time.Time
	resetTimer := func() {
		if timer != nil {
			timer.Stop()
			timer = nil
			timerC = nil
		}
		var curLyr *lyrics.Lyrics
		var offMs int
		if a.snap.Track != nil {
			if e, ok := a.lyricsCache[a.snap.Track.ID]; ok && !e.loading && e.err == nil {
				curLyr = &e.bundle.Lyrics
				offMs = e.bundle.OffsetMs
			}
		}
		barW := a.progressBarWidth()
		if d, ok := NextWakeup(a.snap, curLyr, offMs, barW, a.view == ViewLyrics && !a.showHelp, a.clock.Now()); ok {
			timer = a.clock.NewTimer(d)
			timerC = timer.C()
		}
	}
	resetTimer()
	defer func() {
		if timer != nil {
			timer.Stop()
		}
		a.stopQRPoll()
	}()

	for !a.quit {
		select {
		case <-ctx.Done():
			a.quit = true
		case ev := <-evCh:
			a.HandleEvent(ctx, ev)
			if !a.quit {
				a.render()
				resetTimer()
			}
		case <-stateCh:
			a.snap = a.backend.Snapshot()
			a.syncLyricsForSnapshot()
			a.render()
			resetTimer()
		case msg := <-a.asyncCh:
			if msg.fn != nil {
				msg.fn(a)
			}
			a.render()
			resetTimer()
		case <-timerC:
			// Exact timer wakeup for progress cell / clock / lyric line or word.
			a.render()
			resetTimer()
		}
	}
	return nil
}

func (a *App) flushOnce() {
	if a.flushed {
		return
	}
	a.flushed = true
	a.stopQRPoll()
	_ = a.backend.Flush()
}

// RenderNow renders a single frame immediately (exported for unit tests).
func (a *App) RenderNow() {
	a.snap = a.backend.Snapshot()
	a.render()
}

// HandleEvent processes a single tcell event (exported for deterministic tests).
func (a *App) HandleEvent(ctx context.Context, ev tcell.Event) {
	switch e := ev.(type) {
	case *tcell.EventResize:
		a.canvas.Resize()
		a.screen.Sync()
	case *tcell.EventKey:
		a.handleKey(ctx, e)
	}
}

func (a *App) postAsync(fn func(*App)) {
	select {
	case a.asyncCh <- asyncMsg{fn: fn}:
	default:
	}
}

func (a *App) handleKey(ctx context.Context, ev *tcell.EventKey) {
	// Help overlay intercepts all keys cleanly.
	if a.showHelp {
		if ev.Key() == tcell.KeyEscape || ev.Key() == tcell.KeyCtrlC ||
			(ev.Key() == tcell.KeyRune && (ev.Rune() == '?' || ev.Rune() == 'q')) {
			if ev.Key() == tcell.KeyCtrlC {
				a.quit = true
				return
			}
			a.showHelp = false
		}
		return
	}

	// Text input mode inside Search view.
	if a.view == ViewSearch && a.searchTyping {
		a.handleSearchInputKey(ctx, ev)
		return
	}

	// Esc / Backspace closes drill-downs or active QR modal.
	if ev.Key() == tcell.KeyEscape || ev.Key() == tcell.KeyBackspace || ev.Key() == tcell.KeyBackspace2 {
		if a.view == ViewAccounts && a.qrActive {
			a.stopQRPoll()
			a.qrActive = false
			a.qrStatus = ""
			return
		}
		if a.view == ViewLibrary && a.libDrill != nil {
			a.libDrill = nil
			a.libCursor = 0
			return
		}
		if a.view == ViewSearch && a.searchDrill != nil {
			a.searchDrill = nil
			a.searchCursor = 0
			return
		}
	}

	// Tab / Shift+Tab switch sub-sections in Library & Search.
	if ev.Key() == tcell.KeyTab || ev.Key() == tcell.KeyBacktab {
		dir := 1
		if ev.Key() == tcell.KeyBacktab {
			dir = -1
		}
		switch a.view {
		case ViewLibrary:
			a.libDrill = nil
			a.libSection = LibrarySection((int(a.libSection) + dir + 4) % 4)
			a.libCursor = 0
			if a.libSection == LibServices && !a.servicesLoaded && !a.servicesLoading {
				a.loadServicePlaylists(ctx)
			}
		case ViewSearch:
			a.searchDrill = nil
			a.searchTab = SearchTab((int(a.searchTab) + dir + 4) % 4)
			a.searchCursor = 0
			a.searchPage = 0
		}
		return
	}

	// Enter activates selected row.
	if ev.Key() == tcell.KeyEnter {
		a.handleEnter(ctx)
		return
	}

	// Search result paging keys '[' and ']'.
	if a.view == ViewSearch && a.searchDrill == nil && ev.Key() == tcell.KeyRune {
		switch ev.Rune() {
		case '[':
			if a.searchPage > 0 {
				a.searchPage--
				a.searchCursor = 0
			}
			return
		case ']':
			if a.searchPage+1 < a.searchTotalPages() {
				a.searchPage++
				a.searchCursor = 0
			}
			return
		}
	}

	act, ok := MatchKey(ev)
	if !ok {
		return
	}
	a.toast = ""
	switch act {
	case ActionQuit:
		a.quit = true
	case ActionHelp:
		a.showHelp = true
	case ActionPlayPause:
		a.backend.Toggle()
	case ActionNext:
		a.backend.Next()
	case ActionPrev:
		a.backend.Previous()
	case ActionSeekBack:
		pos := EffectivePosition(a.snap, a.clock.Now()) - 5*time.Second
		if pos < 0 {
			pos = 0
		}
		a.backend.Seek(pos)
	case ActionSeekFwd:
		pos := EffectivePosition(a.snap, a.clock.Now()) + 5*time.Second
		if a.snap.Duration > 0 && pos > a.snap.Duration {
			pos = a.snap.Duration
		}
		a.backend.Seek(pos)
	case ActionVolUp:
		a.backend.ChangeVolume(0.05)
	case ActionVolDown:
		a.backend.ChangeVolume(-0.05)
	case ActionMute:
		a.backend.ToggleMute()
	case ActionShuffle:
		a.backend.ToggleShuffle()
	case ActionRepeat:
		a.backend.CycleRepeat()
	case ActionLike:
		a.handleLike(ctx)
	case ActionEnqueue:
		a.handleEnqueue()
	case ActionSearch:
		a.view = ViewSearch
		a.searchTyping = !a.snap.RemoteMode
	case ActionViewLyrics:
		a.view = ViewLyrics
	case ActionViewQueue:
		a.view = ViewQueue
	case ActionViewLibrary:
		a.view = ViewLibrary
		if a.libSection == LibServices && !a.servicesLoaded && !a.servicesLoading {
			a.loadServicePlaylists(ctx)
		}
	case ActionViewSearch:
		a.view = ViewSearch
	case ActionViewAccounts:
		a.view = ViewAccounts
		if !a.accountsLoaded && !a.accountsLoading {
			a.loadAccounts(ctx)
		}
	case ActionMoveUp:
		a.moveCursor(-1)
	case ActionMoveDown:
		a.moveCursor(1)
	case ActionReorderUp:
		a.reorderQueue(-1)
	case ActionReorderDown:
		a.reorderQueue(1)
	case ActionRemove:
		a.removeQueueItem()
	case ActionClearQueue:
		if a.view == ViewQueue {
			a.backend.ClearUpcoming()
		}
	}
}

func (a *App) handleSearchInputKey(ctx context.Context, ev *tcell.EventKey) {
	switch ev.Key() {
	case tcell.KeyCtrlC:
		a.quit = true
	case tcell.KeyEscape:
		a.searchTyping = false
	case tcell.KeyEnter:
		a.searchTyping = false
		q := strings.TrimSpace(string(a.searchInput))
		if q != "" {
			a.startSearch(ctx, q)
		}
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if len(a.searchInput) > 0 {
			a.searchInput = a.searchInput[:len(a.searchInput)-1]
		}
	case tcell.KeyCtrlU:
		a.searchInput = nil
	case tcell.KeyRune:
		a.searchInput = append(a.searchInput, ev.Rune())
	}
}

func (a *App) moveCursor(delta int) {
	switch a.view {
	case ViewLyrics:
		a.lyricsScroll = max(0, a.lyricsScroll+delta)
	case ViewQueue:
		n := len(a.snap.Queue)
		if n > 0 {
			a.queueCursor = clamp(a.queueCursor+delta, 0, n-1)
		}
	case ViewLibrary:
		n := a.libraryItemCount()
		if n > 0 {
			a.libCursor = clamp(a.libCursor+delta, 0, n-1)
		}
	case ViewSearch:
		n := a.searchVisibleCount()
		if n > 0 {
			a.searchCursor = clamp(a.searchCursor+delta, 0, n-1)
		}
	case ViewAccounts:
		n := len(a.accounts)
		if n > 0 {
			a.accountCursor = clamp(a.accountCursor+delta, 0, n-1)
		}
	}
}

func (a *App) handleEnter(ctx context.Context) {
	switch a.view {
	case ViewQueue:
		if a.queueCursor >= 0 && a.queueCursor < len(a.snap.Queue) {
			a.backend.PlayEntry(a.snap.Queue[a.queueCursor].UID)
		}
	case ViewLibrary:
		if a.snap.RemoteMode {
			return
		}
		if a.libDrill != nil {
			if a.libCursor >= 0 && a.libCursor < len(a.libDrill.tracks) {
				a.backend.PlayTracks(a.libDrill.tracks, a.libCursor)
			}
			return
		}
		switch a.libSection {
		case LibLiked:
			tracks := a.backend.LikedTracks()
			if a.libCursor >= 0 && a.libCursor < len(tracks) {
				a.backend.PlayTracks(tracks, a.libCursor)
			}
		case LibHistory:
			tracks := a.backend.History()
			if a.libCursor >= 0 && a.libCursor < len(tracks) {
				a.backend.PlayTracks(tracks, a.libCursor)
			}
		case LibMixes:
			pls := a.backend.MixyunPlaylists()
			if a.libCursor >= 0 && a.libCursor < len(pls) {
				pl := pls[a.libCursor]
				a.openPlaylistDrill(ctx, &a.libDrill, pl.Title, pl.ID)
			}
		case LibServices:
			pls := a.flatServicePlaylists()
			if a.libCursor >= 0 && a.libCursor < len(pls) {
				pl := pls[a.libCursor]
				a.openPlaylistDrill(ctx, &a.libDrill, pl.Title, pl.ID)
			}
		}
	case ViewSearch:
		if a.snap.RemoteMode {
			return
		}
		if a.searchDrill != nil {
			if a.searchCursor >= 0 && a.searchCursor < len(a.searchDrill.tracks) {
				a.backend.PlayTracks(a.searchDrill.tracks, a.searchCursor)
			}
			return
		}
		idx := a.searchPage*a.searchPageSize() + a.searchCursor
		switch a.searchTab {
		case SearchSongs:
			tracks := a.allSearchTracks()
			if idx >= 0 && idx < len(tracks) {
				a.backend.PlayTracks(tracks, idx)
			}
		case SearchAlbums:
			albums := a.allSearchAlbums()
			if idx >= 0 && idx < len(albums) {
				al := albums[idx]
				a.openAlbumDrill(ctx, al.Title, al.ID)
			}
		case SearchArtists:
			artists := a.allSearchArtists()
			if idx >= 0 && idx < len(artists) {
				ar := artists[idx]
				a.openArtistDrill(ctx, ar.Name, ar.ID)
			}
		case SearchPlaylists:
			pls := a.allSearchPlaylists()
			if idx >= 0 && idx < len(pls) {
				pl := pls[idx]
				a.openPlaylistDrill(ctx, &a.searchDrill, pl.Title, pl.ID)
			}
		}
	case ViewAccounts:
		if a.snap.RemoteMode {
			return
		}
		if a.accountCursor >= 0 && a.accountCursor < len(a.accounts) {
			acc := a.accounts[a.accountCursor]
			if acc.SupportsQR {
				a.startNetEaseQR(ctx)
			} else {
				a.toast = a.msg.T("accounts.desktop")
			}
		}
	}
}

func (a *App) selectedTrack() (media.Track, bool) {
	switch a.view {
	case ViewQueue:
		if a.queueCursor >= 0 && a.queueCursor < len(a.snap.Queue) {
			return a.snap.Queue[a.queueCursor].Track, true
		}
	case ViewLibrary:
		if a.libDrill != nil {
			if a.libCursor >= 0 && a.libCursor < len(a.libDrill.tracks) {
				return a.libDrill.tracks[a.libCursor], true
			}
			return media.Track{}, false
		}
		switch a.libSection {
		case LibLiked:
			tracks := a.backend.LikedTracks()
			if a.libCursor >= 0 && a.libCursor < len(tracks) {
				return tracks[a.libCursor], true
			}
		case LibHistory:
			tracks := a.backend.History()
			if a.libCursor >= 0 && a.libCursor < len(tracks) {
				return tracks[a.libCursor], true
			}
		}
	case ViewSearch:
		if a.searchDrill != nil {
			if a.searchCursor >= 0 && a.searchCursor < len(a.searchDrill.tracks) {
				return a.searchDrill.tracks[a.searchCursor], true
			}
			return media.Track{}, false
		}
		if a.searchTab == SearchSongs {
			tracks := a.allSearchTracks()
			idx := a.searchPage*a.searchPageSize() + a.searchCursor
			if idx >= 0 && idx < len(tracks) {
				return tracks[idx], true
			}
		}
	}
	if a.snap.Track != nil {
		return *a.snap.Track, true
	}
	return media.Track{}, false
}

func (a *App) handleLike(ctx context.Context) {
	if a.snap.RemoteMode {
		return
	}
	t, ok := a.selectedTrack()
	if !ok {
		return
	}
	go func() {
		liked, err := a.backend.ToggleLike(ctx, t)
		a.postAsync(func(a *App) {
			if err != nil {
				a.toast = err.Error()
				return
			}
			if liked {
				a.toast = a.msg.T("toast.liked") + ": " + t.Title
			} else {
				a.toast = a.msg.T("toast.unliked") + ": " + t.Title
			}
		})
	}()
}

func (a *App) handleEnqueue() {
	if a.snap.RemoteMode {
		return
	}
	t, ok := a.selectedTrack()
	if !ok {
		return
	}
	a.backend.Enqueue(t)
	a.toast = a.msg.T("toast.enqueued") + ": " + t.Title
}

func (a *App) reorderQueue(delta int) {
	if a.view != ViewQueue || len(a.snap.Queue) < 2 {
		return
	}
	from := a.queueCursor
	to := from + delta
	if from < 0 || from >= len(a.snap.Queue) || to < 0 || to >= len(a.snap.Queue) {
		return
	}
	a.backend.MoveEntry(a.snap.Queue[from].UID, a.snap.Queue[to].UID)
	a.queueCursor = to
}

func (a *App) removeQueueItem() {
	if a.view != ViewQueue || a.queueCursor < 0 || a.queueCursor >= len(a.snap.Queue) {
		return
	}
	a.backend.RemoveEntry(a.snap.Queue[a.queueCursor].UID)
	if a.queueCursor > 0 && a.queueCursor >= len(a.snap.Queue)-1 {
		a.queueCursor--
	}
}

func (a *App) syncLyricsForSnapshot() {
	// Keep lyrics ONLY for current and next track (at most 2 entries).
	keep := map[string]bool{}
	var curTrack, nextTrack *media.Track
	if a.snap.Track != nil && a.snap.Track.ID != "" {
		curTrack = a.snap.Track
		keep[curTrack.ID] = true
	}
	if a.snap.Index >= 0 && a.snap.Index+1 < len(a.snap.Queue) {
		t := a.snap.Queue[a.snap.Index+1].Track
		if t.ID != "" {
			nextTrack = &t
			keep[t.ID] = true
		}
	}
	for id := range a.lyricsCache {
		if !keep[id] {
			delete(a.lyricsCache, id)
		}
	}
	if curTrack != nil {
		a.ensureLyrics(*curTrack)
	}
	if nextTrack != nil {
		a.ensureLyrics(*nextTrack)
	}
}

func (a *App) ensureLyrics(t media.Track) {
	if t.ID == "" {
		return
	}
	if _, ok := a.lyricsCache[t.ID]; ok {
		return
	}
	a.lyricsCache[t.ID] = &lyricsEntry{trackID: t.ID, loading: true}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		bundle, err := a.backend.Lyrics(ctx, t)
		a.postAsync(func(a *App) {
			if _, stillWanted := a.lyricsCache[t.ID]; !stillWanted {
				return
			}
			a.lyricsCache[t.ID] = &lyricsEntry{
				trackID: t.ID,
				bundle:  bundle,
				err:     err,
			}
		})
	}()
}

func (a *App) startSearch(ctx context.Context, query string) {
	a.searchQuery = query
	a.searchLoading = true
	a.searchErr = ""
	a.searchCursor = 0
	a.searchPage = 0
	a.searchDrill = nil
	go func() {
		sctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		res, err := a.backend.Search(sctx, query)
		a.postAsync(func(a *App) {
			if a.searchQuery != query {
				return
			}
			a.searchLoading = false
			a.searchRes = res
			if err != nil {
				a.searchErr = err.Error()
			}
		})
	}()
}

func (a *App) loadServicePlaylists(ctx context.Context) {
	a.servicesLoading = true
	a.servicesErr = ""
	go func() {
		lctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		groups, err := a.backend.ServicePlaylists(lctx)
		a.postAsync(func(a *App) {
			a.servicesLoading = false
			a.servicesLoaded = true
			a.serviceGroups = groups
			if err != nil {
				a.servicesErr = err.Error()
			}
		})
	}()
}

func (a *App) openPlaylistDrill(ctx context.Context, dst **drillLevel, title, id string) {
	a.drillLoading = true
	go func() {
		dctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		tracks, err := a.backend.PlaylistTracks(dctx, id)
		a.postAsync(func(a *App) {
			a.drillLoading = false
			if err != nil {
				a.toast = err.Error()
				return
			}
			*dst = &drillLevel{title: title, tracks: tracks}
			if dst == &a.libDrill {
				a.libCursor = 0
			} else {
				a.searchCursor = 0
			}
		})
	}()
}

func (a *App) openAlbumDrill(ctx context.Context, title, id string) {
	a.drillLoading = true
	go func() {
		dctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		tracks, err := a.backend.AlbumTracks(dctx, id)
		a.postAsync(func(a *App) {
			a.drillLoading = false
			if err != nil {
				a.toast = err.Error()
				return
			}
			a.searchDrill = &drillLevel{title: title, tracks: tracks}
			a.searchCursor = 0
		})
	}()
}

func (a *App) openArtistDrill(ctx context.Context, name, id string) {
	a.drillLoading = true
	go func() {
		dctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		tracks, err := a.backend.ArtistTracks(dctx, id)
		a.postAsync(func(a *App) {
			a.drillLoading = false
			if err != nil {
				a.toast = err.Error()
				return
			}
			a.searchDrill = &drillLevel{title: name, tracks: tracks}
			a.searchCursor = 0
		})
	}()
}

func (a *App) loadAccounts(ctx context.Context) {
	a.accountsLoading = true
	go func() {
		actx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		list := a.backend.AccountStatuses(actx)
		a.postAsync(func(a *App) {
			a.accountsLoading = false
			a.accountsLoaded = true
			a.accounts = list
		})
	}()
}

func (a *App) startNetEaseQR(ctx context.Context) {
	a.stopQRPoll()
	a.qrActive = true
	a.qrLoading = true
	a.qrStatus = a.msg.T("np.loading")
	pollCtx, cancel := context.WithCancel(ctx)
	a.qrPollCancel = cancel
	go func() {
		qr, err := a.backend.StartNetEaseQR(pollCtx)
		if err != nil {
			a.postAsync(func(a *App) {
				a.qrLoading = false
				a.qrStatus = err.Error()
			})
			return
		}
		a.postAsync(func(a *App) {
			a.qrLoading = false
			a.qrLogin = qr
			a.qrStatus = a.msg.T("accounts.qrScan")
		})
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-pollCtx.Done():
				return
			case <-ticker.C:
				st, profile, err := a.backend.CheckNetEaseQR(pollCtx, qr.Key)
				if err != nil {
					continue
				}
				switch st {
				case netease.QRConfirm:
					a.postAsync(func(a *App) { a.qrStatus = a.msg.T("accounts.qrConfirm") })
				case netease.QRExpired:
					a.postAsync(func(a *App) { a.qrStatus = a.msg.T("accounts.qrExpired") })
					return
				case netease.QRSigned:
					a.postAsync(func(a *App) {
						a.qrActive = false
						a.qrStatus = ""
						msg := a.msg.T("accounts.qrSuccess")
						if profile != "" {
							msg += ": " + profile
						}
						a.toast = msg
						a.accountsLoaded = false
						a.loadAccounts(ctx)
					})
					return
				}
			}
		}
	}()
}

func (a *App) stopQRPoll() {
	if a.qrPollCancel != nil {
		a.qrPollCancel()
		a.qrPollCancel = nil
	}
}

func (a *App) flatServicePlaylists() []media.Playlist {
	var out []media.Playlist
	for _, g := range a.serviceGroups {
		out = append(out, g.Playlists...)
	}
	return out
}

func (a *App) libraryItemCount() int {
	if a.libDrill != nil {
		return len(a.libDrill.tracks)
	}
	switch a.libSection {
	case LibLiked:
		return len(a.backend.LikedTracks())
	case LibMixes:
		return len(a.backend.MixyunPlaylists())
	case LibServices:
		return len(a.flatServicePlaylists())
	case LibHistory:
		return len(a.backend.History())
	}
	return 0
}

func (a *App) allSearchTracks() []media.Track {
	return catalog.Interleave(200,
		a.searchRes.Local.Tracks,
		a.searchRes.Navidrome.Tracks,
		a.searchRes.NetEase.Tracks,
		a.searchRes.YouTube.Tracks,
		a.searchRes.Spotify.Tracks,
	)
}

func (a *App) allSearchAlbums() []media.Album {
	return catalog.Interleave(100,
		a.searchRes.Local.Albums,
		a.searchRes.Navidrome.Albums,
		a.searchRes.NetEase.Albums,
		a.searchRes.YouTube.Albums,
		a.searchRes.Spotify.Albums,
	)
}

func (a *App) allSearchArtists() []media.Artist {
	return catalog.Interleave(100,
		a.searchRes.Local.Artists,
		a.searchRes.Navidrome.Artists,
		a.searchRes.NetEase.Artists,
		a.searchRes.YouTube.Artists,
		a.searchRes.Spotify.Artists,
	)
}

func (a *App) allSearchPlaylists() []media.Playlist {
	return catalog.Interleave(100,
		a.searchRes.NetEase.Playlists,
		a.searchRes.YouTube.Playlists,
		a.searchRes.Spotify.Playlists,
	)
}

func (a *App) searchPageSize() int {
	_, h := a.canvas.Size()
	return max(5, h-10)
}

func (a *App) searchTotalCount() int {
	switch a.searchTab {
	case SearchSongs:
		return len(a.allSearchTracks())
	case SearchAlbums:
		return len(a.allSearchAlbums())
	case SearchArtists:
		return len(a.allSearchArtists())
	case SearchPlaylists:
		return len(a.allSearchPlaylists())
	}
	return 0
}

func (a *App) searchTotalPages() int {
	total := a.searchTotalCount()
	ps := a.searchPageSize()
	if total == 0 {
		return 1
	}
	return (total + ps - 1) / ps
}

func (a *App) searchVisibleCount() int {
	if a.searchDrill != nil {
		return len(a.searchDrill.tracks)
	}
	total := a.searchTotalCount()
	ps := a.searchPageSize()
	start := a.searchPage * ps
	if start >= total {
		return 0
	}
	return min(ps, total-start)
}

func (a *App) progressBarWidth() int {
	w, _ := a.canvas.Size()
	// Reserve time " 00:00/00:00 " (13) + vol " Vol 100%" (11) + padding (4)
	return max(8, w-28)
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func formatArtists(artists []media.Ref) string {
	names := make([]string, 0, len(artists))
	for _, ar := range artists {
		if ar.Name != "" {
			names = append(names, ar.Name)
		}
	}
	return strings.Join(names, ", ")
}

func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	sec := int(d / time.Second)
	m := sec / 60
	s := sec % 60
	if m >= 60 {
		return fmt.Sprintf("%d:%02d:%02d", m/60, m%60, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

func sourceBadge(src media.Source) string {
	switch src {
	case media.SourceNetEase:
		return "NetEase"
	case media.SourceYouTube:
		return "YouTube"
	case media.SourceSpotify:
		return "Spotify"
	case media.SourceNavidrome:
		return "Navidrome"
	case media.SourceFile:
		return "Local"
	case media.SourceLocal:
		return "Mixyun"
	default:
		if src == "" {
			return ""
		}
		return string(src)
	}
}

func repeatLabel(r player.Repeat, m *Messages) string {
	switch r {
	case player.RepeatAll:
		return m.T("np.repeat.all")
	case player.RepeatOne:
		return m.T("np.repeat.one")
	default:
		return ""
	}
}

// Keep slices import used for helpers if needed.
var _ = slices.Contains[[]string, string]
