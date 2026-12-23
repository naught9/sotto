package ui

import (
	"context"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/naught9/sotto/internal/backend"
	"github.com/naught9/sotto/internal/model"
)

type viewMode int

const (
	viewListening viewMode = iota
	viewBrowse
)

type listenFocus int

const (
	focusQueue listenFocus = iota
	focusControls
)

type controlIndex int

const (
	ctrlShuffle controlIndex = iota
	ctrlPrev
	ctrlPlayPause
	ctrlNext
	ctrlVolume
	ctrlCount
)

type (
	tickMsg  time.Time
	stateMsg struct {
		poll  bool
		state model.PlaybackState
		err   error
	}
	artworkMsg struct{}
	browseMsg  struct {
		request int
		tab     browseTab
		items   []model.BrowseItem
		err     error
	}
	drillMsg struct {
		request int
		title   string
		items   []model.BrowseItem
		err     error
	}
	playResult struct {
		request int
		result  tea.Msg
	}
	actionErrMsg struct {
		err error
	}
)

// App is the root Bubble Tea v2 model for sotto.
type App struct {
	backend backend.Backend
	theme   Theme
	art     *artCache
	icons   transportIcons

	width  int
	height int

	mode           viewMode
	browseTab      browseTab
	help           bool
	helpScroll     int
	browseRequest  int
	searchQuery    string
	notice         string
	statusErr      string
	actionErrUntil time.Time
	polling        bool
	starting       bool

	state       model.PlaybackState
	listenFocus listenFocus
	ctrlCursor  controlIndex
	queueCursor int
	queueScroll int

	recentItems   []model.BrowseItem
	artistItems   []model.BrowseItem
	albumItems    []model.BrowseItem
	playlistItems []model.BrowseItem
	searchItems   []model.BrowseItem
	drillStack    []drillLevel
	browseCursor  int
	browseScroll  int
	browseLoading bool
	browseErr     string

	filter        *listFilter
	searchInput   textinput.Model
	searchFocused bool
}

func newSearchInput() textinput.Model {
	ti := textinput.New()
	ti.Placeholder = "Search songs, albums, playlists…"
	ti.Prompt = ""
	ti.CharLimit = 80
	ti.SetWidth(40)
	ti.SetStyles(textinput.Styles{
		Focused: textinput.StyleState{
			Text:        defaultTheme.Text,
			Placeholder: defaultTheme.Muted,
			Suggestion:  defaultTheme.Dim,
			Prompt:      defaultTheme.Bold,
		},
		Blurred: textinput.StyleState{
			Text:        defaultTheme.Muted,
			Placeholder: defaultTheme.Dim,
			Suggestion:  defaultTheme.Dim,
			Prompt:      defaultTheme.Muted,
		},
		Cursor: textinput.CursorStyle{
			Blink: true,
		},
	})

	return ti
}

// New constructs the root Bubble Tea v2 model.
func New(b backend.Backend, notice string) *App {
	return &App{
		backend:     b,
		theme:       defaultTheme,
		art:         newArtCache(),
		width:       88,
		height:      26,
		mode:        viewListening,
		listenFocus: focusQueue,
		ctrlCursor:  ctrlPlayPause,
		browseTab:   tabRecentlyAdded,
		notice:      notice,
		searchInput: newSearchInput(),
		state: model.PlaybackState{
			Status: model.StatusStopped,
			Volume: 0.75,
		},
	}
}

func (a *App) Init() tea.Cmd {
	a.browseLoading = true
	return tea.Batch(
		tea.RequestImageSupport,
		tea.RequestForegroundColor,
		tea.RequestBackgroundColor,
		a.fetchStateCmd(),
		a.fetchBrowseCmd(tabRecentlyAdded),
		tickCmd(),
	)
}

func tickCmd() tea.Cmd {
	return tea.Tick(500*time.Millisecond, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func (a *App) fetchStateCmd() tea.Cmd {
	if a.polling || a.starting {
		return nil
	}
	a.polling = true
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		st, err := a.backend.State(ctx)
		return stateMsg{state: st, err: err, poll: true}
	}
}

func (a *App) artworkKey(tr model.Track) string {
	if tr.ArtworkURL != "" {
		return tr.ArtworkURL
	}
	if _, ok := a.backend.(backend.AlbumCoverSource); ok {
		return backend.AlbumCoverKey(tr)
	}
	return ""
}

func (a *App) fetchArtCmd(tr model.Track) tea.Cmd {
	key := a.artworkKey(tr)
	if !a.art.markPending(tr.ID, key) {
		return nil
	}
	source, _ := a.backend.(backend.AlbumCoverSource)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := a.art.fetch(ctx, key, tr, source); err != nil {
			return nil
		}
		return artworkMsg{}
	}
}

func (a *App) fetchBrowseCmd(tab browseTab) tea.Cmd {
	a.browseRequest++
	request := a.browseRequest
	query := strings.TrimSpace(a.searchInput.Value())
	if tab == tabSearch {
		a.searchQuery = query
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var (
			items []model.BrowseItem
			err   error
		)
		switch tab {
		case tabRecentlyAdded:
			items, err = a.backend.RecentlyAdded(ctx)
		case tabArtists:
			items, err = a.backend.Artists(ctx)
		case tabAlbums:
			items, err = a.backend.Albums(ctx)
		case tabPlaylists:
			items, err = a.backend.Playlists(ctx)
		case tabSearch:
			items, err = a.backend.Search(ctx, query)
		}
		return browseMsg{request: request, tab: tab, items: items, err: err}
	}
}

func (a *App) openItemCmd(item model.BrowseItem) tea.Cmd {
	a.browseRequest++
	request := a.browseRequest
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		items, err := a.backend.OpenItem(ctx, item)
		return drillMsg{request: request, title: item.Title, items: items, err: err}
	}
}

func (a *App) runAction(fn func(context.Context) error) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		if err := fn(ctx); err != nil {
			return actionErrMsg{err: err}
		}
		st, err := a.backend.State(ctx)
		return stateMsg{state: st, err: err}
	}
}

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.ImageSupportMsg:
		a.icons.native = msg.Protocol != tea.ImageProtocolHalfBlocks && msg.Protocol != tea.ImageProtocolAuto
		return a, nil
	case tea.ForegroundColorMsg:
		a.theme.foreground = msg.Color
		a.theme.updateProgressColors()
		a.icons.cache = nil
		return a, nil
	case tea.BackgroundColorMsg:
		a.theme.background = msg.Color
		a.theme.updateProgressColors()
		return a, nil
	case tea.WindowSizeMsg:
		wasSplit := split(a.body())
		a.width = msg.Width
		a.height = msg.Height
		if wasSplit && !split(a.body()) {
			a.listenFocus = focusControls
		}
		a.searchInput.SetWidth(max(1, a.body().w-3))
		if f := a.filter; f != nil {
			f.input.SetWidth(max(1, a.body().w-3))
			f.input.SetCursor(f.input.Position())
		}
		if a.searchFocused {
			a.searchInput.SetCursor(a.searchInput.Position())
		}
		return a, nil

	case tickMsg:
		// Smoothly interpolate elapsed time between backend polls while playing.
		if a.state.Status == model.StatusPlaying && !a.state.UpdatedAt.IsZero() && a.state.Duration > 0 {
			now := time.Time(msg)
			delta := now.Sub(a.state.UpdatedAt)
			if delta > 0 && delta < 3*time.Second {
				a.state.Position += delta
				if a.state.Position > a.state.Duration {
					a.state.Position = a.state.Duration
				}
				a.state.UpdatedAt = now
			}
		}
		return a, tea.Batch(tickCmd(), a.fetchStateCmd())

	case stateMsg:
		if msg.poll {
			a.polling = false
		}
		if msg.err != nil {
			a.statusErr = msg.err.Error()
			return a, nil
		}
		if time.Now().After(a.actionErrUntil) {
			a.statusErr = ""
		}
		if msg.state.Track != nil && (a.state.Track == nil || a.state.Track.ID != msg.state.Track.ID) {
			a.art.resetAttempts()
			a.queueCursor, a.queueScroll = 0, 0
		}
		a.state = msg.state
		if len(a.state.Queue) == 0 {
			a.queueCursor, a.queueScroll = 0, 0
		}
		if a.queueCursor >= len(a.state.Queue) && len(a.state.Queue) > 0 {
			a.queueCursor = len(a.state.Queue) - 1
		}
		if tr := a.state.Track; tr != nil && a.state.Artwork == nil {
			return a, a.fetchArtCmd(*tr)
		}
		return a, nil

	case artworkMsg:
		// Art cache already populated; next View() will pick it up.
		return a, nil

	case filterMsg:
		if msg.filter != a.filter || msg.ctx.Err() != nil {
			return a, nil
		}
		f := a.filter
		f.stop()
		if msg.err != nil {
			f.err = msg.err.Error()
			return a, nil
		}
		f.items = append(f.items, msg.items...)
		f.next = msg.next
		if len(f.items) == 0 && f.next > 0 {
			return a, a.fetchMatches()
		}
		return a, nil

	case browseMsg:
		if msg.request != a.browseRequest {
			return a, nil
		}
		if msg.tab == a.browseTab {
			a.browseLoading = false
		}
		if msg.err != nil {
			if msg.tab == a.browseTab {
				a.browseErr = msg.err.Error()
			}
			return a, nil
		}
		if msg.tab == a.browseTab {
			a.browseErr = ""
		}
		switch msg.tab {
		case tabRecentlyAdded:
			a.recentItems = msg.items
		case tabArtists:
			a.artistItems = msg.items
		case tabAlbums:
			a.albumItems = msg.items
		case tabPlaylists:
			a.playlistItems = msg.items
		case tabSearch:
			a.searchItems = msg.items
		}
		if a.filterActive() && a.filter.kind == "" {
			a.filterLocal()
		}
		a.browseCursor = min(a.browseCursor, max(0, len(a.currentBrowseItems())-1))
		return a, nil

	case drillMsg:
		if msg.request != a.browseRequest {
			return a, nil
		}
		a.browseLoading = false
		if msg.err != nil {
			a.browseErr = msg.err.Error()
			return a, nil
		}
		a.browseErr = ""
		a.filter.stop()
		a.drillStack = append(a.drillStack, drillLevel{
			filter: a.filter,
			title:  msg.title,
			items:  msg.items,
			cursor: a.browseCursor,
			scroll: a.browseScroll,
		})
		a.filter = nil
		a.browseCursor = 0
		a.browseScroll = 0
		return a, nil

	case playResult:
		a.starting = false
		if result, ok := msg.result.(stateMsg); ok && result.err == nil {
			a.actionErrUntil = time.Time{}
			if a.mode == viewBrowse && a.browseRequest == msg.request && !a.filtering() && !a.searchFocused {
				a.mode = viewListening
				a.listenFocus = focusControls
				a.ctrlCursor = ctrlPlayPause
			}
		}
		return a.Update(msg.result)

	case actionErrMsg:
		a.actionErrUntil = time.Now().Add(5 * time.Second)
		if msg.err != nil {
			a.statusErr = msg.err.Error()
		}
		return a, nil

	case uiClickMsg:
		return a.handleClick(msg.hit)

	case uiWheelMsg:
		return a.handleWheel(msg)

	case tea.KeyPressMsg:
		return a.handleKey(msg)
	}

	if a.filtering() {
		return a, a.updateFilter(msg)
	}
	if a.searchFocused {
		var cmd tea.Cmd
		a.searchInput, cmd = a.searchInput.Update(msg)
		return a, cmd
	}
	return a, nil
}

func (a *App) handleClick(h hitbox) (tea.Model, tea.Cmd) {
	if a.help && h.kind != clickMode && h.kind != clickHelp {
		return a, nil
	}
	switch h.kind {
	case clickHelp:
		a.help = !a.help
		a.helpScroll = 0
		return a, nil
	case clickMode:
		a.help = false
		if viewMode(h.index) == viewBrowse {
			a.mode = viewBrowse
			return a, a.ensureBrowseLoaded()
		}
		a.mode = viewListening
		if a.filtering() {
			a.filter.input.Blur()
		}
		a.searchFocused = false
		a.searchInput.Blur()
		return a, nil

	case clickControl:
		idx := controlIndex(h.index)
		a.listenFocus = focusControls
		a.ctrlCursor = idx
		return a, a.activateControl(idx)

	case clickSeek:
		if a.state.Duration <= 0 {
			return a, nil
		}
		target := time.Duration(h.fraction * float64(a.state.Duration))
		a.state.Position = target
		a.state.UpdatedAt = time.Now()
		return a, a.runAction(func(ctx context.Context) error {
			return a.backend.Seek(ctx, target)
		})

	case clickQueue:
		if h.index >= 0 && h.index < len(a.state.Queue) {
			a.listenFocus = focusQueue
			a.queueCursor = h.index
			idx := h.index
			return a, a.runAction(func(ctx context.Context) error {
				return a.backend.PlayQueueIndex(ctx, idx)
			})
		}

	case clickBrowseTab:
		a.mode = viewBrowse
		a.resetBrowse(browseTab(h.index))
		if a.browseTab == tabSearch {
			a.searchFocused = true
			return a, a.searchInput.Focus()
		}
		a.searchFocused = false
		a.searchInput.Blur()
		return a, a.ensureBrowseLoaded()

	case clickBreadcrumb:
		if a.filter != nil {
			a.clearFilter()
		}
		return a.handleKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	case clickFilter:
		return a, a.focusFilter()
	case clickSearch:
		a.searchFocused = true
		return a, a.searchInput.Focus()

	case clickBrowseRow:
		return a.selectItem(h.index, false)
	}
	return a, nil
}

func (a *App) resetBrowse(tab browseTab) {
	a.filter.stop()
	a.filter = nil
	a.browseRequest++
	a.browseLoading = false
	a.browseTab = tab
	a.drillStack = nil
	a.browseCursor, a.browseScroll = 0, 0
	a.browseErr = ""
}

func (a *App) selectItem(index int, play bool) (tea.Model, tea.Cmd) {
	items := a.currentBrowseItems()
	if a.browseLoading || a.browseErr != "" || index < 0 || index >= len(items) {
		return a, nil
	}
	a.searchFocused = false
	a.searchInput.Blur()
	if a.filter != nil {
		a.filter.input.Blur()
	}
	a.browseCursor = index
	it := items[index]
	if it.Collection != nil && !play {
		a.browseLoading = true
		return a, a.openItemCmd(it)
	}
	if a.starting {
		return a, nil
	}
	a.starting = true
	a.statusErr = ""
	request := a.browseRequest
	cmd := a.runAction(func(ctx context.Context) error { return a.backend.PlayItem(ctx, it) })
	return a, func() tea.Msg { return playResult{request: request, result: cmd()} }
}

func (a *App) handleWheel(msg uiWheelMsg) (tea.Model, tea.Cmd) {
	if a.help {
		if msg.up {
			a.helpScroll = max(0, a.helpScroll-1)
		} else {
			a.helpScroll++
		}
		return a, nil
	}
	if a.mode == viewBrowse {
		if msg.up {
			return a, a.moveBrowse(-1)
		}
		return a, a.moveBrowse(1)
	}
	if !split(a.body()) && !a.queueFocused() {
		return a, nil
	}
	a.listenFocus = focusQueue
	if msg.up {
		if a.queueCursor > 0 {
			a.queueCursor--
		}
	} else {
		if a.queueCursor < len(a.state.Queue)-1 {
			a.queueCursor++
		}
	}
	return a, nil
}

func (a *App) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()

	// Always allow Ctrl+C to quit.
	if k == "ctrl+c" {
		return a, tea.Quit
	}

	if a.help {
		switch k {
		case "esc", "?":
			a.help = false
		case "up", "k":
			a.helpScroll = max(0, a.helpScroll-1)
		case "down", "j":
			a.helpScroll++
		case "q":
			return a, tea.Quit
		}
		return a, nil
	}

	if a.mode == viewBrowse && a.filtering() {
		return a.filterKey(msg)
	}

	// Typing mode for Browse -> Search.
	if a.mode == viewBrowse && a.browseTab == tabSearch && a.searchFocused {
		switch k {
		case "esc":
			a.searchInput.SetValue(a.searchQuery)
			a.searchFocused = false
			a.searchInput.Blur()
			return a, nil
		case "enter":
			a.searchFocused = false
			a.searchInput.Blur()
			a.browseLoading = true
			a.browseCursor = 0
			a.browseScroll = 0
			return a, a.fetchBrowseCmd(tabSearch)
		}
		var cmd tea.Cmd
		a.searchInput, cmd = a.searchInput.Update(msg)
		return a, cmd
	}

	switch k {
	case "?":
		a.help = true
		a.helpScroll = 0
		return a, nil
	case "q":
		return a, tea.Quit
	case "1":
		a.mode = viewListening
		return a, nil
	case "2":
		a.mode = viewBrowse
		return a, a.ensureBrowseLoaded()
	case "tab":
		if a.mode == viewListening {
			a.mode = viewBrowse
			return a, a.ensureBrowseLoaded()
		}
		a.mode = viewListening
		return a, nil
	case "/":
		if a.mode == viewBrowse && !a.globalSearch() {
			return a, a.focusFilter()
		}
		a.mode = viewBrowse
		a.resetBrowse(tabSearch)
		a.searchFocused = true
		return a, a.searchInput.Focus()
	case " ", "space":
		return a, a.runAction(a.backend.TogglePlayPause)
	case "n", ">":
		return a, a.runAction(a.backend.Next)
	case "p", "<":
		return a, a.runAction(a.backend.Previous)
	case "s":
		return a, a.runAction(a.backend.ToggleShuffle)
	case "+", "=":
		return a, a.changeVolume(+0.05)
	case "-":
		return a, a.changeVolume(-0.05)
	case "r":
		a.art.resetAttempts()
		if ref, ok := a.backend.(interface{ ResetArtworkAttempts() }); ok {
			ref.ResetArtworkAttempts()
		}
		if a.mode == viewBrowse {
			if ref, ok := a.backend.(backend.Refresher); ok {
				ref.InvalidateCache()
			}
			a.recentItems = nil
			a.artistItems = nil
			a.albumItems = nil
			a.playlistItems = nil
			a.resetBrowse(a.browseTab)
			a.browseLoading = true
			return a, tea.Batch(a.fetchStateCmd(), a.fetchBrowseCmd(a.browseTab))
		}
		return a, a.fetchStateCmd()
	}

	if a.mode == viewListening {
		if len(a.state.Queue) == 0 {
			a.listenFocus = focusControls
		}
		switch k {
		case "u":
			if a.listenFocus == focusQueue {
				a.listenFocus = focusControls
			} else if len(a.state.Queue) > 0 {
				a.listenFocus = focusQueue
			}
			return a, nil
		case "esc":
			a.listenFocus = focusControls
			return a, nil
		case "[":
			target := a.state.Position - 5*time.Second
			return a, a.runAction(func(ctx context.Context) error {
				return a.backend.Seek(ctx, target)
			})
		case "]":
			target := a.state.Position + 5*time.Second
			return a, a.runAction(func(ctx context.Context) error {
				return a.backend.Seek(ctx, target)
			})
		}

		if a.listenFocus == focusControls {
			switch k {
			case "h", "left":
				if a.ctrlCursor > 0 {
					a.ctrlCursor--
				}
			case "l", "right":
				if a.ctrlCursor < ctrlCount-1 {
					a.ctrlCursor++
				} else if split(a.body()) && len(a.state.Queue) > 0 {
					a.listenFocus = focusQueue
				}
			case "k", "up":
				if a.ctrlCursor == ctrlVolume {
					return a, a.changeVolume(+0.05)
				}
			case "j", "down":
				if a.ctrlCursor == ctrlVolume {
					return a, a.changeVolume(-0.05)
				} else if split(a.body()) && len(a.state.Queue) > 0 {
					a.listenFocus = focusQueue
				}
			case "enter":
				return a, a.activateControl(a.ctrlCursor)
			}
			return a, nil
		}

		// Queue focused
		switch k {
		case "h", "left":
			a.listenFocus = focusControls
			a.ctrlCursor = ctrlVolume
		case "j", "down":
			if a.queueCursor < len(a.state.Queue)-1 {
				a.queueCursor++
			}
		case "k", "up":
			if a.queueCursor > 0 {
				a.queueCursor--
			}
		case "enter":
			if len(a.state.Queue) > 0 && a.queueCursor < len(a.state.Queue) {
				idx := a.queueCursor
				return a, a.runAction(func(ctx context.Context) error {
					return a.backend.PlayQueueIndex(ctx, idx)
				})
			}
		}
		return a, nil
	}

	// Browse view navigation.
	switch k {
	case "esc", "backspace":
		if a.browseLoading || a.browseErr != "" {
			a.browseRequest++
			a.browseLoading = false
			a.browseErr = ""
			return a, nil
		}
		if a.filter != nil {
			a.clearFilter()
			return a, nil
		}
		if len(a.drillStack) > 0 {
			top := a.drillStack[len(a.drillStack)-1]
			a.drillStack = a.drillStack[:len(a.drillStack)-1]
			a.filter = top.filter
			if a.filter != nil {
				a.filter.input.SetWidth(max(1, a.body().w-3))
				a.filter.input.SetCursor(a.filter.input.Position())
			}
			a.browseCursor = top.cursor
			a.browseScroll = top.scroll
			a.browseErr = ""
			return a, nil
		}
	case "j", "down":
		return a, a.moveBrowse(1)
	case "k", "up":
		return a, a.moveBrowse(-1)
	case "h", "left", "[":
		a.resetBrowse((a.browseTab + browseTabCount - 1) % browseTabCount)
		return a, a.ensureBrowseLoaded()
	case "l", "right", "]":
		a.resetBrowse((a.browseTab + 1) % browseTabCount)
		return a, a.ensureBrowseLoaded()
	case "P", "enter":
		return a.selectItem(a.browseCursor, k == "P")
	}
	return a, nil
}

func (a *App) changeVolume(delta float64) tea.Cmd {
	volume := min(1.0, max(0.0, a.state.Volume+delta))
	return a.runAction(func(ctx context.Context) error { return a.backend.SetVolume(ctx, volume) })
}

func (a *App) activateControl(c controlIndex) tea.Cmd {
	switch c {
	case ctrlShuffle:
		return a.runAction(a.backend.ToggleShuffle)
	case ctrlPrev:
		return a.runAction(a.backend.Previous)
	case ctrlPlayPause:
		return a.runAction(a.backend.TogglePlayPause)
	case ctrlNext:
		return a.runAction(a.backend.Next)
	case ctrlVolume:
		target := 0.0
		if a.state.Volume == 0 {
			target = 0.75
		}
		return a.runAction(func(ctx context.Context) error {
			return a.backend.SetVolume(ctx, target)
		})
	}
	return nil
}

func (a *App) ensureBrowseLoaded() tea.Cmd {
	if a.browseLoading || len(a.drillStack) > 0 {
		return nil
	}
	if len(a.unfilteredItems()) > 0 || (a.browseTab == tabSearch && strings.TrimSpace(a.searchInput.Value()) == "") {
		return nil
	}
	a.browseLoading = true
	return a.fetchBrowseCmd(a.browseTab)
}

func (a *App) currentBrowseItems() []model.BrowseItem {
	if a.filterActive() {
		return a.filter.items
	}
	return a.unfilteredItems()
}

func (a *App) unfilteredItems() []model.BrowseItem {
	if depth := len(a.drillStack); depth > 0 {
		return a.drillStack[depth-1].items
	}
	switch a.browseTab {
	case tabRecentlyAdded:
		return a.recentItems
	case tabArtists:
		return a.artistItems
	case tabAlbums:
		return a.albumItems
	case tabPlaylists:
		return a.playlistItems
	case tabSearch:
		return a.searchItems
	default:
		return nil
	}
}

func truncate(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= max {
		return s
	}
	return ansi.Truncate(s, max, "…")
}

func joinNonEmpty(sep string, vals ...string) string {
	var out []string
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return strings.Join(out, sep)
}
