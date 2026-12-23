package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"runtime"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/naught9/sotto/internal/backend"
	"github.com/naught9/sotto/internal/config"
	"github.com/naught9/sotto/internal/ui"
)

func main() {
	cfg := config.Load()

	var (
		flagDemo     bool
		flagBackend  string
		flagCiderURL string
		flagToken    string
	)
	flag.BoolVar(&flagDemo, "demo", false, "run with built-in sample library and procedural artwork")
	flag.StringVar(&flagBackend, "backend", cfg.Backend, "backend to use: auto, cider, musicapp, demo")
	flag.StringVar(&flagCiderURL, "cider-url", cfg.CiderURL, "Cider local API base URL")
	flag.StringVar(&flagToken, "token", cfg.CiderToken, "Cider API token (Settings -> Connectivity)")
	flag.Parse()

	if flagDemo {
		flagBackend = "demo"
	}

	b, notice := pickBackend(flagBackend, flagCiderURL, flagToken)
	app := ui.New(b, notice)
	p := tea.NewProgram(app)
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "sotto: %v\n", err)
		os.Exit(1)
	}
}

func pickBackend(mode, ciderURL, token string) (backend.Backend, string) {
	switch mode {
	case "demo":
		return backend.NewDemo(""), "demo"
	case "cider":
		return backend.NewCider(ciderURL, token), "cider"
	case "musicapp":
		return backend.NewMusicApp(), "music.app (lossless)"
	}

	// Auto mode: prefer reachable Cider (cross-platform), then macOS Music.app (lossless), else demo.
	cider := backend.NewCider(ciderURL, token)
	ctx, cancel := context.WithTimeout(context.Background(), 900*time.Millisecond)
	err := cider.Ping(ctx)
	cancel()
	if err == nil {
		return cider, "cider"
	}

	if runtime.GOOS == "darwin" {
		m := backend.NewMusicApp()
		ctx2, cancel2 := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		_, merr := m.State(ctx2)
		cancel2()
		if merr == nil {
			return m, "music.app (lossless)"
		}
	}

	notice := "demo · start Cider or Music.app"
	if err != nil && containsTokenErr(err.Error()) {
		notice = "demo · set SOTTO_CIDER_TOKEN"
	}
	return backend.NewDemo(notice), notice
}

func containsTokenErr(s string) bool {
	return len(s) >= 5 && (contains(s, "token") || contains(s, "UNAUTHORIZED"))
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
