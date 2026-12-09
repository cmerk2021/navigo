// Package lyrics implements the lyrics panel shown next to the player.
// Synced lyrics follow playback, highlighting the current line; scrolling
// by hand stops following until the user presses "Sync lyrics".
package lyrics

import (
	"context"
	"image"
	"math"
	"sync"
	"time"

	"gioui.org/font"
	"gioui.org/gesture"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/text"
	"gioui.org/unit"

	"github.com/cmerk2021/navigo/internal/audio"
	"github.com/cmerk2021/navigo/internal/core"
	lyricsdata "github.com/cmerk2021/navigo/internal/lyrics"
	"github.com/cmerk2021/navigo/internal/subsonic"
	"github.com/cmerk2021/navigo/ui/env"
	"github.com/cmerk2021/navigo/ui/theme"
	"github.com/cmerk2021/navigo/ui/widgets"
)

const (
	fetchTimeout = 20 * time.Second
	// focus is where the current line sits, as a fraction of the view.
	focus = 0.38
	// follow is the rate (1/s) of the scroll animation towards the
	// current line.
	follow = 10.0

	syncedSize unit.Sp = 18
	plainSize  unit.Sp = 14.5
	syncedGap  unit.Dp = 12
	plainGap   unit.Dp = 3
	fadeH      unit.Dp = 22
	headerH    unit.Dp = 36
	syncBtnW   unit.Dp = 124
	syncBtnH   unit.Dp = 32
	// breakText stands in for empty synced lines (instrumental breaks).
	breakText = "• • •"
)

type result struct {
	songID string
	lyr    *lyricsdata.Lyrics
	err    error
}

// Panel shows the lyrics of the current song.
type Panel struct {
	e       *env.Env
	onClose func()

	closeBtn widgets.RoundButton
	syncBtn  widgets.PillButton
	retryBtn widgets.PillButton
	scroll   gesture.Scroll

	// mu guards res, the result handed over by the fetch goroutine.
	mu  sync.Mutex
	res *result

	songID  string
	loading bool
	err     error
	lyr     *lyricsdata.Lyrics

	// offset is the scroll position in pixels.
	offset float32
	// following keeps the current line in view; cleared by manual scrolls.
	following bool
	// snap jumps to the current line without animating.
	snap bool
	last time.Time
}

// New creates the panel. onClose hides it.
func New(e *env.Env, onClose func()) *Panel {
	return &Panel{e: e, onClose: onClose, following: true, snap: true}
}

// Opened resyncs to the current line and retries a failed fetch.
func (p *Panel) Opened() {
	p.following, p.snap = true, true
	if p.err != nil {
		p.songID = ""
	}
}

func (p *Panel) setSong(s subsonic.Song) {
	p.songID = s.ID
	p.lyr, p.err, p.loading = nil, nil, false
	p.offset, p.following, p.snap = 0, true, true
	if s.ID == "" {
		return
	}
	if l, ok := p.e.Player.CachedLyrics(s.ID); ok {
		p.lyr = l
		return
	}
	p.loading = true
	pl, inv := p.e.Player, p.e.Invalidate
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
		defer cancel()
		l, err := pl.Lyrics(ctx, s)
		p.mu.Lock()
		p.res = &result{songID: s.ID, lyr: l, err: err}
		p.mu.Unlock()
		inv()
	}()
}

func (p *Panel) collect() {
	p.mu.Lock()
	r := p.res
	p.res = nil
	p.mu.Unlock()
	if r == nil || r.songID != p.songID {
		return
	}
	p.lyr, p.err, p.loading = r.lyr, r.err, false
	p.snap = true
}

// Layout draws the panel filling the constraints.
func (p *Panel) Layout(gtx layout.Context) layout.Dimensions {
	th := p.e.Theme
	sz := gtx.Constraints.Max
	s := p.e.Player.Snapshot()
	if s.Song.ID != p.songID {
		p.setSong(s.Song)
	}
	p.collect()
	if p.closeBtn.Clicked(gtx) {
		p.onClose()
	}
	if p.retryBtn.Clicked(gtx) {
		p.songID = ""
		p.e.Invalidate()
	}

	widgets.PanelBackground(gtx, p.e.Drag)
	pad := gtx.Dp(theme.PanelPadding)
	hh := gtx.Dp(headerH)
	cs := gtx.Dp(theme.CloseButtonSize)
	top := pad - gtx.Dp(4)

	// Header: song title and artist, close button.
	tw := sz.X - 2*pad - cs - gtx.Dp(8)
	title, sub := "Lyrics", ""
	if s.HasSong {
		title, sub = s.Song.Title, s.Song.Artist
	}
	theme.BoxLoose(gtx, theme.Rect(pad, top, tw, hh/2+gtx.Dp(2)), func(gtx layout.Context) layout.Dimensions {
		return th.Text(gtx, title, theme.TitleSize, font.SemiBold, theme.White)
	})
	theme.BoxLoose(gtx, theme.Rect(pad, top+hh/2+gtx.Dp(2), tw, hh/2), func(gtx layout.Context) layout.Dimensions {
		return th.Text(gtx, sub, theme.CaptionSize, font.Normal, theme.TextSecondary)
	})
	theme.Box(gtx, theme.Rect(sz.X-pad-cs, top+(hh-cs)/2, cs, cs), func(gtx layout.Context) layout.Dimensions {
		return p.closeBtn.Layout(gtx, th, theme.IconClose, widgets.StyleCompact, 0.5)
	})

	body := image.Rect(0, top+hh+gtx.Dp(6), sz.X, sz.Y-gtx.Dp(6))
	switch {
	case !s.HasSong:
		p.message(gtx, body, "Nothing playing")
	case p.loading:
		ss := gtx.Dp(28)
		theme.Spinner(gtx, theme.Centered(body, ss), float32(gtx.Dp(2.5)), theme.TextSecondary)
	case p.err != nil:
		mid := (body.Min.Y + body.Max.Y) / 2
		p.message(gtx, image.Rect(body.Min.X, mid-gtx.Dp(40), body.Max.X, mid), "Couldn't load lyrics")
		bw, bh := gtx.Dp(100), gtx.Dp(syncBtnH)
		theme.Box(gtx, theme.Rect((sz.X-bw)/2, mid+gtx.Dp(4), bw, bh), func(gtx layout.Context) layout.Dimensions {
			return p.retryBtn.Layout(gtx, th, "Retry", false)
		})
	case p.lyr.Empty():
		p.message(gtx, body, "No lyrics for this song")
	default:
		p.layoutLines(gtx, body, s)
	}
	return layout.Dimensions{Size: sz}
}

func (p *Panel) message(gtx layout.Context, r image.Rectangle, msg string) {
	theme.Box(gtx, r, func(gtx layout.Context) layout.Dimensions {
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Point{}
			return p.e.Theme.TextAligned(gtx, msg, theme.BodySize, font.Normal, theme.TextSecondary, text.Middle)
		})
	})
}

// layoutLines draws the scrollable lyrics in body.
func (p *Panel) layoutLines(gtx layout.Context, body image.Rectangle, s core.Snapshot) {
	th := p.e.Theme
	l := p.lyr
	pad := gtx.Dp(theme.PanelPadding) + gtx.Dp(4)
	w := body.Dx() - 2*pad
	viewH := body.Dy()
	size, gap, weight := plainSize, gtx.Dp(plainGap), font.Normal
	if l.Synced {
		size, gap, weight = syncedSize, gtx.Dp(syncedGap), font.Bold
	}

	cur := l.Index(s.Position)
	if l.Synced && s.State == audio.Playing {
		// Redraw when the next line starts.
		if n := cur + 1; n < len(l.Lines) {
			theme.RedrawAt(gtx, gtx.Now.Add(l.Lines[n].Start-s.Position))
		}
	}

	// Measure and record every line (all lines share one font, so the
	// highlight never changes the wrapping).
	type rec struct {
		call op.CallOp
		y, h int
	}
	recs := make([]rec, len(l.Lines))
	edge := gtx.Dp(fadeH)
	y := edge / 2
	for i, ln := range l.Lines {
		txt := ln.Text
		if txt == "" {
			if !l.Synced {
				// Stanza break.
				recs[i] = rec{y: y, h: gtx.Sp(plainSize) / 2}
				y += recs[i].h + gap
				continue
			}
			txt = breakText
		}
		col := theme.WithAlpha(theme.White, 0.88)
		if l.Synced {
			switch {
			case i == cur:
				col = theme.White
			case i < cur:
				col = theme.WithAlpha(theme.White, 0.30)
			default:
				col = theme.WithAlpha(theme.White, 0.42)
			}
		}
		g := gtx
		g.Constraints = layout.Constraints{Max: image.Pt(w, 1<<20)}
		m := op.Record(gtx.Ops)
		d := th.Paragraph(g, txt, size, weight, col, 0, text.Start)
		recs[i] = rec{call: m.Stop(), y: y, h: d.Size.Y}
		y += d.Size.Y + gap
	}
	contentH := y - gap + edge
	fp := int(float32(viewH) * focus)
	if l.Synced {
		// Let the last line reach the focus point.
		contentH += viewH - fp - edge
	}
	maxOff := float32(max(contentH-viewH, 0))

	// Manual scrolling (wheel, touch) stops following playback.
	sr := pointer.ScrollRange{Min: -int(math.Ceil(float64(p.offset))), Max: int(maxOff - p.offset)}
	if d := p.scroll.Update(gtx.Metric, gtx.Source, gtx.Now, gesture.Vertical, pointer.ScrollRange{}, sr); d != 0 {
		p.offset += float32(d)
		if l.Synced {
			p.following = false
		}
	}
	if p.syncBtn.Clicked(gtx) {
		p.following = true
		p.scroll.Stop()
	}

	dt := float32(gtx.Now.Sub(p.last).Seconds())
	p.last = gtx.Now
	if l.Synced && p.following {
		target := float32(0)
		if cur >= 0 {
			target = float32(recs[cur].y + recs[cur].h/2 - fp)
		}
		target = clampF(target, 0, maxOff)
		if p.snap || dt <= 0 || dt > 0.5 {
			p.offset = target
		} else {
			p.offset += (target - p.offset) * float32(1-math.Exp(float64(-follow*dt)))
			if math.Abs(float64(target-p.offset)) < 0.5 {
				p.offset = target
			} else {
				theme.Animate(gtx)
			}
		}
	}
	p.snap = false
	p.offset = clampF(p.offset, 0, maxOff)

	// Draw the visible lines.
	st := clip.Rect(body).Push(gtx.Ops)
	pass := pointer.PassOp{}.Push(gtx.Ops)
	p.scroll.Add(gtx.Ops)
	pass.Pop()
	off := int(math.Round(float64(p.offset)))
	for _, r := range recs {
		top := body.Min.Y + r.y - off
		if top+r.h < body.Min.Y || top > body.Max.Y || r.h == 0 {
			continue
		}
		t := op.Offset(image.Pt(body.Min.X+pad, top)).Push(gtx.Ops)
		r.call.Add(gtx.Ops)
		t.Pop()
	}
	// Fade the lines out towards the edges.
	if off > 0 {
		theme.VerticalGradient(gtx.Ops, image.Rect(body.Min.X, body.Min.Y, body.Max.X, body.Min.Y+edge), theme.PanelBG, theme.WithAlpha(theme.PanelBG, 0))
	}
	if float32(off) < maxOff {
		theme.VerticalGradient(gtx.Ops, image.Rect(body.Min.X, body.Max.Y-edge, body.Max.X, body.Max.Y), theme.WithAlpha(theme.PanelBG, 0), theme.PanelBG)
	}
	st.Pop()

	if l.Synced && !p.following {
		bw, bh := gtx.Dp(syncBtnW), gtx.Dp(syncBtnH)
		theme.Box(gtx, theme.Rect((body.Min.X+body.Max.X-bw)/2, body.Max.Y-bh-gtx.Dp(8), bw, bh), func(gtx layout.Context) layout.Dimensions {
			return p.syncBtn.Layout(gtx, th, "Sync lyrics", true)
		})
	}
}

func clampF(v, lo, hi float32) float32 {
	if v > hi {
		v = hi
	}
	if v < lo {
		v = lo
	}
	return v
}
