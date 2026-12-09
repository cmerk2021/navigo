package core

import (
	"context"
	"errors"
	"sync"

	"github.com/cmerk2021/navigo/internal/lyrics"
	"github.com/cmerk2021/navigo/internal/subsonic"
)

// lyricsCacheSize bounds the number of songs whose lyrics are remembered.
const lyricsCacheSize = 64

// lyricsCache remembers fetched lyrics (including "none") per song ID.
type lyricsCache struct {
	mu    sync.Mutex
	m     map[string]*lyrics.Lyrics
	order []string
}

func (c *lyricsCache) get(id string) (*lyrics.Lyrics, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, ok := c.m[id]
	return l, ok
}

func (c *lyricsCache) put(id string, l *lyrics.Lyrics) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]*lyrics.Lyrics{}
	}
	if _, ok := c.m[id]; !ok {
		c.order = append(c.order, id)
		if len(c.order) > lyricsCacheSize {
			delete(c.m, c.order[0])
			c.order = c.order[1:]
		}
	}
	c.m[id] = l
}

func (c *lyricsCache) clear() {
	c.mu.Lock()
	c.m, c.order = nil, nil
	c.mu.Unlock()
}

// CachedLyrics returns the lyrics of a song if they were already fetched
// (nil lyrics with ok=true means the song has none).
func (p *Player) CachedLyrics(id string) (*lyrics.Lyrics, bool) { return p.lyrics.get(id) }

// Lyrics fetches the lyrics of a song: the OpenSubsonic structured lyrics
// (synced when available) first, then the classic artist/title lookup. It
// returns nil without error when the song has no lyrics. Blocks; call it
// off the UI goroutine.
func (p *Player) Lyrics(ctx context.Context, s subsonic.Song) (*lyrics.Lyrics, error) {
	if l, ok := p.lyrics.get(s.ID); ok {
		return l, nil
	}
	c := p.Client()
	if c == nil {
		return nil, errors.New("not connected to a server")
	}
	sl, err := c.GetLyricsBySongID(ctx, s.ID)
	if err == nil {
		if l := lyrics.FromStructured(sl); l != nil {
			p.lyrics.put(s.ID, l)
			return l, nil
		}
	} else if !unsupported(err) {
		return nil, err
	}
	var l *lyrics.Lyrics
	if s.Title != "" {
		pl, err2 := c.GetLyrics(ctx, s.Artist, s.Title)
		switch {
		case err2 == nil:
			if fl := lyrics.FromText(pl.Value); !fl.Empty() {
				l = fl
			}
		case err != nil || !unsupported(err2):
			// Neither endpoint answered.
			return nil, err2
		}
	}
	p.lyrics.put(s.ID, l)
	return l, nil
}

// unsupported reports server answers (API errors, HTTP errors such as 404
// for an unknown endpoint) as opposed to network failures.
func unsupported(err error) bool {
	var se *subsonic.Error
	var he *subsonic.HTTPError
	return errors.As(err, &se) || errors.As(err, &he)
}
