package ui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/naught9/sotto/internal/backend"
	"github.com/naught9/sotto/internal/model"
)

type failedStart struct{ backend.Backend }

func (b failedStart) PlayItem(context.Context, model.BrowseItem) error {
	return errors.New("Music.app did not start the track")
}

func TestFailedStartKeepsAlbumSelectionForRetry(t *testing.T) {
	a := demoApp(t)
	a.mode = viewBrowse
	a.Update(pressKey(a, tea.KeyEnter)())
	pressKey(a, tea.KeyDown)
	b := a.backend
	a.backend = failedStart{b}
	play := pressKey(a, tea.KeyEnter)
	if play == nil || a.mode != viewBrowse || !strings.Contains(ansi.Strip(a.View().Content), "Starting playback") {
		t.Fatal("switched views before playback started")
	}
	if pressKey(a, tea.KeyEnter) != nil {
		t.Fatal("started a second request while pending")
	}
	a.Update(play())
	a.Update(stateMsg{state: a.state, poll: true})
	if a.mode != viewBrowse || a.starting || a.browseCursor != 1 || len(a.drillStack) != 1 || !strings.Contains(ansi.Strip(a.View().Content), "Music.app did not start") {
		t.Fatal("failure lost the selection or the next poll cleared the error")
	}
	a.backend = b
	a.Update(pressKey(a, tea.KeyEnter)())
	if a.mode != viewListening || a.state.Track.Title != "Gauze" || a.statusErr != "" {
		t.Fatal("retry did not start selected track")
	}
}

func TestLatePlayResultDoesNotTakeOverAnotherTab(t *testing.T) {
	a := demoApp(t)
	a.mode = viewBrowse
	a.Update(pressKey(a, tea.KeyEnter)())
	play := pressKey(a, tea.KeyEnter)
	pressKey(a, tea.KeyRight)
	a.Update(play())
	if a.mode != viewBrowse || a.browseTab != tabArtists || a.starting {
		t.Fatal("late result interrupted browsing")
	}
}
