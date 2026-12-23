package backend

import (
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"strings"

	"github.com/naught9/sotto/internal/model"
)

// AlbumCoverSource supplements tracks without embedded art or an artwork URL.
type AlbumCoverSource interface {
	AlbumCover(context.Context, model.Track) (image.Image, error)
}

func coverName(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// Use an album identity rather than a transient streaming track ID. The
// digest also keeps artist names and path separators out of cache filenames.
func AlbumCoverKey(t model.Track) string {
	artist := coverName(firstNonEmpty(t.AlbumArtist, t.Artist))
	album := coverName(t.Album)
	if artist == "" || album == "" {
		return ""
	}
	return fmt.Sprintf("album-%x", sha256.Sum256([]byte(artist+"\x00"+album)))
}
