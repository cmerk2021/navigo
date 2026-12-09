package lyrics

import (
	"testing"
	"time"

	"github.com/cmerk2021/navigo/internal/subsonic"
)

func TestFromTextLRC(t *testing.T) {
	l := FromText("[ar:Someone]\n[offset:+200]\n[00:01.50]First\r\n[00:03.05][00:10]Chorus <00:03.20>word\n\n[00:05.123]\n[00:07.5]Third")
	if !l.Synced {
		t.Fatal("expected synced lyrics")
	}
	want := []Line{
		{1300 * time.Millisecond, "First"},
		{2850 * time.Millisecond, "Chorus word"},
		{4923 * time.Millisecond, ""},
		{7300 * time.Millisecond, "Third"},
		{9800 * time.Millisecond, "Chorus word"},
	}
	if len(l.Lines) != len(want) {
		t.Fatalf("got %d lines: %+v", len(l.Lines), l.Lines)
	}
	for i, w := range want {
		if l.Lines[i] != w {
			t.Errorf("line %d = %+v, want %+v", i, l.Lines[i], w)
		}
	}
}

func TestFromTextPlain(t *testing.T) {
	l := FromText("\n\nVerse one\nline two\n\n\n\nVerse two\n\n")
	if l.Synced {
		t.Fatal("expected plain lyrics")
	}
	want := []string{"Verse one", "line two", "", "Verse two"}
	if len(l.Lines) != len(want) {
		t.Fatalf("got %+v", l.Lines)
	}
	for i, w := range want {
		if l.Lines[i].Text != w {
			t.Errorf("line %d = %q, want %q", i, l.Lines[i].Text, w)
		}
	}
	if l.Index(time.Minute) != -1 {
		t.Error("plain lyrics have no current line")
	}
	if !FromText(" \n ").Empty() {
		t.Error("blank text should be empty")
	}
}

func TestIndex(t *testing.T) {
	l := &Lyrics{Synced: true, Lines: []Line{{time.Second, "a"}, {2 * time.Second, "b"}, {4 * time.Second, "c"}}}
	cases := map[time.Duration]int{0: -1, 999 * time.Millisecond: -1, time.Second: 0, 3 * time.Second: 1, 4 * time.Second: 2, time.Hour: 2}
	for pos, want := range cases {
		if got := l.Index(pos); got != want {
			t.Errorf("Index(%v) = %d, want %d", pos, got, want)
		}
	}
}

func TestFromStructured(t *testing.T) {
	plain := subsonic.StructuredLyrics{Line: []subsonic.LyricLine{{Value: "plain"}}}
	synced := subsonic.StructuredLyrics{Synced: true, Offset: 500, Line: []subsonic.LyricLine{{Start: 2000, Value: "b"}, {Start: 300, Value: " a "}}}
	l := FromStructured([]subsonic.StructuredLyrics{plain, synced})
	if l == nil || !l.Synced || len(l.Lines) != 2 || l.Lines[0] != (Line{0, "a"}) || l.Lines[1] != (Line{1500 * time.Millisecond, "b"}) {
		t.Fatalf("synced preferred: %+v", l)
	}
	l = FromStructured([]subsonic.StructuredLyrics{plain})
	if l == nil || l.Synced || l.Lines[0].Text != "plain" {
		t.Fatalf("plain: %+v", l)
	}
	lrc := subsonic.StructuredLyrics{Line: []subsonic.LyricLine{{Value: "[00:01.00]x"}, {Value: "[00:02.00]y"}}}
	if l := FromStructured([]subsonic.StructuredLyrics{lrc}); l == nil || !l.Synced || len(l.Lines) != 2 {
		t.Fatalf("LRC in unsynced entry: %+v", l)
	}
	if FromStructured(nil) != nil || FromStructured([]subsonic.StructuredLyrics{{Line: []subsonic.LyricLine{{Value: ""}}}}) != nil {
		t.Fatal("empty entries should yield nil")
	}
}
