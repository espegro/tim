package main

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/paulmach/orb"
	"github.com/paulmach/orb/encoding/mvt"
	"github.com/paulmach/orb/geojson"
)

func TestGraphicsDetection(t *testing.T) {
	t.Setenv("TMUX", "")
	t.Setenv("STY", "")
	for _, term := range []string{"xterm-256color", "xterm-kitty", "xterm-ghostty"} {
		t.Setenv("TERM", term)
		if kittyTerminal() != (term != "xterm-256color") {
			t.Fatal(term)
		}
	}
	t.Setenv("TMUX", "session")
	if kittyTerminal() {
		t.Fatal("automatic graphics under tmux")
	}
}

func TestMapGraphics(t *testing.T) {
	now := time.Now()
	lat, lon := 60.11, 10.85
	g := new(mapGraphic)
	m := model{colors: "truecolor", graphic: g, fixAt: now, fix: report{Mode: 3, position: position{Lat: &lat, Lon: &lon}}}
	m.press("5")
	m.press("d")
	frame := m.view(now, 150, 36, 4, true)
	if !strings.Contains(frame, "◉") || !strings.Contains(frame, "Hakadal") || !strings.Contains(frame, "├") {
		t.Fatal("missing overlay")
	}
	if !strings.Contains(g.next, "c=150,r=30,") {
		t.Fatal("map dimensions")
	}
	var payload strings.Builder
	chunks := strings.Split(g.next, "\033_G")[1:]
	for i, chunk := range chunks {
		header, rest, ok := strings.Cut(chunk, ";")
		data, _, end := strings.Cut(rest, "\033\\")
		if !ok || !end || len(data) > 4096 || strings.HasSuffix(header, "m=1") != (i < len(chunks)-1) {
			t.Fatal("chunk framing")
		}
		payload.WriteString(data)
	}
	b, err := base64.StdEncoding.DecodeString(payload.String())
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil || img.Bounds().Dx() != 900 || img.Bounds().Dy() != 360 {
		t.Fatal("invalid image", err)
	}
	if !strings.Contains(g.update(frame), "a=T") || g.update("clock") != "clock" {
		t.Fatal("image reuse")
	}
	m.press("n")
	if s := m.view(now, 150, 36, 4, true); strings.Contains(s, "Hakadal") || !strings.Contains(s, "◉") {
		t.Fatal("label toggle")
	}
	g.next = ""
	frame = m.view(now.Add(5*time.Second), 150, 36, 4, true)
	if !strings.Contains(g.update(frame), "a=d") || g.current != "" || g.clear() != "" {
		t.Fatal("stale graphic")
	}
	m.view(now, 150, 36, 4, false)
	if g.next != "" {
		t.Fatal("graphics in snapshot")
	}
}

func TestStreetAndRail(t *testing.T) {
	fc := geojson.NewFeatureCollection()
	f := geojson.NewFeature(orb.LineString{{512, 512}, {1536, 512}})
	f.Properties["class"] = "minor"
	f.Properties["name"] = "Storgata"
	fc.Append(f)
	data, err := mvt.Marshal(mvt.Layers{mvt.NewLayer("transportation_name", fc)})
	if err != nil {
		t.Fatal(err)
	}
	a := mosaic{region: region{z: 14}, stride: tileSize, cells: make([]byte, tileSize*tileSize)}
	if err = a.draw(data, 0, 0); err != nil || len(a.places) != 1 || a.places[0].Name != "Storgata" || a.places[0].Rank != 8 {
		t.Fatal(err, a.places)
	}
	fg, _, ch := sample([]byte{category("transportation", "rail"), 0, 0, 0}, 2, 0, 2, 0, 2, 1)
	if fg != violet || ch < 0x2801 {
		t.Fatal("rail")
	}
	fg, bg, ch := sample([]byte{3, 0, 0, 0}, 2, 0, 2, 0, 2, 1)
	if fg != sea || bg != land || ch != '▘' {
		t.Fatal("quadrant", fg, bg, ch)
	}
}
