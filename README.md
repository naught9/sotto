# sotto

A compact, cross-platform terminal player for Apple Music built with Go and [Bubble Tea v2](https://github.com/charmbracelet/bubbletea).

Sotto fits in a split pane or a full terminal window. It uses your terminal's colors and renders cover art with Kitty graphics, iTerm2, Sixel, or half blocks. In terminals like Rex that report graphics support and foreground color, the transport buttons use centered icons on the same line as the volume readout. Narrow panes and text-only terminals get compact controls.

![Listen view in a sample terminal palette](docs/listen.png)

[Compact pane](docs/compact.png) · [Browse](docs/browse.png) · [Album filter](docs/filter.png) · Demo renders use a sample palette; actual colors follow your terminal.

## Views

1. **Listen** (`1`) — Album art, track details, an inset progress bar and transport controls. Click anywhere on the bar, including the elapsed / total time, to seek. The queue is one text-only list with the current song pinned above the upcoming tracks. In a narrow pane, press `u` to switch between the player and queue.
2. **Browse** (`2`) — Recent, Artists, Albums, Playlists and Search. Enter opens a collection or plays a track. Click the mini player's title to return to Listen, or click its timeline to seek without leaving Browse.

### Finding an album

In **Browse**, choose **Albums**, press `/` (or click **/ filter**) and type a title or artist. Use ↑/↓ to select a match and Enter to open it. To play a whole album directly, press Tab to focus the results, then Shift+P. Esc clears the filter. Opening a collection and going back restores your search and selection.

The same shortcut filters **Artists**, **Playlists**, **Recent**, and open collections. On Cider, Artists, Albums, and Playlists search the full library, not just the first 100 rows. Recent and open collections filter the loaded list. For a broader search, use the **Search** tab or press `/` from Listen.

### Playing an album

Open an album and choose a song to start there and continue in album order. To start at track one, press `Shift+P` on the album itself. Selecting a standalone song in search does not start its album.

- **Music.app:** Keep Sotto running. It follows the library's disc and track numbers and starts each next song after Music reports the previous one stopped at its end. This avoids creating a playlist but can leave a short gap. Outside a Sotto session, the list is an estimate based on the current album, not Music's private Up Next queue.
- **Cider:** Album playback and queue jumps use the [v2 playback](https://taproom.cider.sh/docs/api/playback/) and [queue](https://taproom.cider.sh/docs/api/queue/) endpoints. Cider loads the collection first, so you may briefly hear the first song before the selected track starts.
- **Demo:** Open *Deepwater / Gauze* and select *Gauze* to try starting midway through an album.

### Missing cover art

On macOS, Sotto prefers the current track’s embedded artwork. If it’s missing, Sotto checks its album cache and looks for artwork from the same album and artist in your Music library. If neither has a cover, Sotto sends **only the artist and album names** as search terms to Apple’s iTunes Search API and downloads artwork for a matching album. Set `SOTTO_CATALOG_ART=0` to disable these online lookups.

Fallback covers are cached in `~/Library/Caches/sotto/covers/`. Delete this directory to clear the disk cache. Press `r` to retry missing artwork.

## Backends

Sotto controls playback in another app. Audio quality depends on that app, your settings, and the recording. The quality label uses available track metadata, not a measurement of the output.

| Backend | Platform | Playback and browsing |
| --- | --- | --- |
| `musicapp` | macOS | Native Music.app playback and a cached library index. Allow your terminal to control Music when macOS prompts you. |
| `cider` | macOS, Linux, Windows | Cider local API, queue, library browsing and catalog search. |
| `demo` | All | Simulated playback with built-in tracks and procedural covers. No account or audio output. |

In `auto` mode (the default), `sotto` connects to Cider if reachable, falls back to macOS `Music.app` if running, and otherwise launches in `demo` mode so it always opens cleanly.

## Install

With Go 1.26.4 or newer:

```bash
go install github.com/naught9/sotto/cmd/sotto@latest
sotto --demo
```

If `sotto` is not on your PATH, run it from your Go bin directory.

## Run from a checkout

```bash
# Preview immediately with built-in demo library & cover art
go run ./cmd/sotto --demo

# Connect to Cider (Settings -> Connectivity -> Enable API / copy App Token)
SOTTO_CIDER_TOKEN="your-token" go run ./cmd/sotto --backend cider

# Force native macOS Music.app
go run ./cmd/sotto --backend musicapp
```

Config file (optional): `~/.config/sotto/config.json`

```json
{
  "backend": "auto",
  "cider_url": "http://127.0.0.1:10767",
  "cider_token": ""
}
```

## Keybindings

| Key | Action |
| --- | --- |
| `1` / `2` / `Tab` | Switch between Listen and Browse · Tab focuses results while filtering |
| `?` | Show shortcuts · Esc to close |
| `u` | Switch between player and queue (Listen) |
| `Esc` / `Backspace` | Go back in Browse |
| `Shift+P` | Play an album or playlist from the beginning |
| `Space` | Play / Pause |
| `n` / `>` · `p` / `<` | Next · Previous track |
| `s` | Toggle shuffle |
| `-` · `=` / `+` | Volume down / up |
| `h`/`l` or `←`/`→` | Move between controls ↔ queue (Listen) · Switch tab (Browse) |
| `j`/`k` or `↓`/`↑` | Move selection · Adjust volume when Volume control is focused |
| `Enter` | Activate focused control · Play selected item |
| `[` / `]` | Seek -5s / +5s |
| `/` | Filter the current list in Browse · Global search in Listen or Search |
| `r` | Refresh and retry missing cover art (two automatic retries per track) |
| `q` / `Ctrl+C` | Quit |
