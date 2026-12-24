package main

import (
	"strings"
	"testing"
	"time"
)

func TestPanMap(t *testing.T) {
	now := time.Now()
	lat, lon := 60.11, 10.85
	m := model{fixAt: now, fix: report{Mode: 3, position: position{Lat: &lat, Lon: &lon}}}
	m.press("5")
	m.press("d")
	m.handleKey("l")
	if m.localClock || m.center == nil || m.center.lon <= lon {
		t.Fatal("east")
	}
	lines := m.mapLines(now, 96, 24, "none")
	row := []rune(lines[12])
	if row[42] != '◉' || row[48] != '┼' {
		t.Fatal(lines[12])
	}
	m.press("h")
	m.press("k")
	if m.help || m.tab != 4 || m.center.lat <= lat || m.center.lon != lon {
		t.Fatal("west/north")
	}
	m.press("j")
	if m.center.lat != lat {
		t.Fatal("south")
	}
	m.press("h")
	pinned := *m.center
	m.press("+")
	lon += .2
	if *m.center != pinned || strings.Contains(strings.Join(m.mapLines(now, 96, 24, "none"), ""), "◉") {
		t.Fatal("zoom or offscreen GPS")
	}
	m.press("g")
	if m.center != nil || m.zoom != 6 {
		t.Fatal("follow without changing zoom")
	}
	if _, x := m.mapPosition(); x != lon {
		t.Fatal("live fix")
	}
	m.press("L")
	if !m.localClock {
		t.Fatal("clock shortcut")
	}
	m.press("?")
	m.press("j")
	if !m.help || m.center != nil {
		t.Fatal("help")
	}
	m.press("escape")
	m.press("k")
	m.press("0")
	if m.center != nil || m.zoom != 0 {
		t.Fatal("reset")
	}
}

func TestPanTileRegion(t *testing.T) {
	now := time.Now()
	lat, lon := 60., 179.99
	m := model{fixAt: now, fix: report{Mode: 3, position: position{Lat: &lat, Lon: &lon}}}
	m.press("5")
	m.press("l")
	if m.center.lon >= 0 {
		t.Fatal("dateline")
	}
	m.press("d")
	loader := mapLoader{cache: newCache(true, 1)}
	loader.update(&m, now, 96, 30)
	if loader.cancel != nil {
		defer loader.cancel()
	}
	if loader.current.z == 0 || loader.current != visible(m.center.lat, m.center.lon, 10, 96, 24) {
		t.Fatal("tiles not following center")
	}
	m.press("home")
	m.fixAt = now.Add(-6 * time.Second)
	m.press("j")
	if m.center != nil || m.tab != 4 {
		t.Fatal("stale fix")
	}
}
