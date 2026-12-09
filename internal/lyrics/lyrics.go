// Package lyrics normalizes song lyrics from the server, synced (timed
// lines) or plain, into one model.
package lyrics

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cmerk2021/navigo/internal/subsonic"
)

// Line is one lyric line. Start is only meaningful for synced lyrics.
type Line struct {
	Start time.Duration
	Text  string
}

// Lyrics are the lines of one song.
type Lyrics struct {
	Synced bool
	Lines  []Line
}

// Empty reports whether there is nothing to show.
func (l *Lyrics) Empty() bool {
	if l == nil {
		return true
	}
	for _, ln := range l.Lines {
		if strings.TrimSpace(ln.Text) != "" {
			return false
		}
	}
	return true
}

// Index returns the line playing at pos: the last line starting at or
// before pos, or -1 before the first line (and for plain lyrics).
func (l *Lyrics) Index(pos time.Duration) int {
	if l == nil || !l.Synced {
		return -1
	}
	// Lines are sorted by Start.
	return sort.Search(len(l.Lines), func(i int) bool { return l.Lines[i].Start > pos }) - 1
}

// FromStructured picks the best entry of an OpenSubsonic getLyricsBySongId
// response: synced lyrics win over plain ones. It returns nil if all
// entries are empty.
func FromStructured(list []subsonic.StructuredLyrics) *Lyrics {
	var plain *Lyrics
	for _, sl := range list {
		if sl.Synced {
			l := &Lyrics{Synced: true}
			off := time.Duration(sl.Offset) * time.Millisecond
			for _, ln := range sl.Line {
				l.Lines = append(l.Lines, Line{Start: max(time.Duration(ln.Start)*time.Millisecond-off, 0), Text: strings.TrimSpace(ln.Value)})
			}
			sort.SliceStable(l.Lines, func(i, j int) bool { return l.Lines[i].Start < l.Lines[j].Start })
			l.Lines = trim(l.Lines)
			if !l.Empty() {
				return l
			}
			continue
		}
		if plain != nil {
			continue
		}
		// Unsynced entries sometimes carry raw LRC text.
		texts := make([]string, len(sl.Line))
		for i, ln := range sl.Line {
			texts[i] = ln.Value
		}
		if l := FromText(strings.Join(texts, "\n")); !l.Empty() {
			if l.Synced {
				return l
			}
			plain = l
		}
	}
	return plain
}

var (
	// timeTag matches an LRC line timestamp: [mm:ss], [mm:ss.xx], [mm:ss:xx].
	timeTag = regexp.MustCompile(`^\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]`)
	// metaTag matches an LRC ID tag such as [ar:Artist] or [offset:+120].
	metaTag = regexp.MustCompile(`^\[([a-zA-Z#]+):(.*)\]\s*$`)
	// wordTag matches enhanced-LRC per-word timestamps <mm:ss.xx>.
	wordTag = regexp.MustCompile(`<\d{1,3}:\d{1,2}(?:[.:]\d{1,3})?>`)
)

// FromText parses plain text. Text in LRC format (most non-empty lines
// carrying [mm:ss.xx] timestamps) yields synced lyrics.
func FromText(s string) *Lyrics {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	raw := strings.Split(s, "\n")

	var (
		timed          []Line
		nonEmpty, hits int
		offset         time.Duration
	)
	for _, ln := range raw {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		if m := metaTag.FindStringSubmatch(ln); m != nil && !timeTag.MatchString(ln) {
			if strings.EqualFold(m[1], "offset") {
				if v, err := strconv.Atoi(strings.TrimSpace(m[2])); err == nil {
					offset = time.Duration(v) * time.Millisecond
				}
			}
			continue
		}
		nonEmpty++
		var starts []time.Duration
		for {
			m := timeTag.FindStringSubmatch(ln)
			if m == nil {
				break
			}
			starts = append(starts, parseTag(m))
			ln = ln[len(m[0]):]
		}
		if len(starts) == 0 {
			continue
		}
		hits++
		txt := strings.TrimSpace(wordTag.ReplaceAllString(ln, ""))
		for _, st := range starts {
			timed = append(timed, Line{Start: st, Text: txt})
		}
	}
	if hits > 0 && hits*2 >= nonEmpty {
		for i := range timed {
			timed[i].Start = max(timed[i].Start-offset, 0)
		}
		sort.SliceStable(timed, func(i, j int) bool { return timed[i].Start < timed[j].Start })
		return &Lyrics{Synced: true, Lines: trim(timed)}
	}

	l := &Lyrics{}
	for _, ln := range raw {
		l.Lines = append(l.Lines, Line{Text: strings.TrimSpace(ln)})
	}
	l.Lines = trim(l.Lines)
	return l
}

func parseTag(m []string) time.Duration {
	mm, _ := strconv.Atoi(m[1])
	ss, _ := strconv.Atoi(m[2])
	d := time.Duration(mm)*time.Minute + time.Duration(ss)*time.Second
	if f := m[3]; f != "" {
		// "5" = 500ms, "05" = 50ms, "005" = 5ms.
		v, _ := strconv.Atoi(f)
		for i := len(f); i < 3; i++ {
			v *= 10
		}
		d += time.Duration(v) * time.Millisecond
	}
	return d
}

// trim drops leading and trailing blank lines and collapses runs of blank
// lines into one.
func trim(ls []Line) []Line {
	out := ls[:0]
	blank := true
	for _, l := range ls {
		if l.Text == "" {
			if blank {
				continue
			}
			blank = true
		} else {
			blank = false
		}
		out = append(out, l)
	}
	for len(out) > 0 && out[len(out)-1].Text == "" {
		out = out[:len(out)-1]
	}
	return out
}
