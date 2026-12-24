package main

import (
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestChrony(t *testing.T) {
	n, err := parseTracking("50505300,PPS,1,1798053737.003104911,0.000000060,-0.000000061,0.000001346,-7.179,-0.001,0.069,0.000000001,0.000014410,16.0,Normal")
	if err != nil || n.ref != "PPS" || n.level != "1" || duration(n.last) != "-61ns" || duration(n.rms) != "1.346µs" || n.freq != -7.179 || n.interval != 16 {
		t.Fatalf("%+v %v", n, err)
	}
	if _, err := parseTracking("501 Not authorised"); err == nil {
		t.Error("invalid tracking accepted")
	}
}

func TestPulse(t *testing.T) {
	now := time.Now()
	var m model
	r := report{Class: "PPS", RealSec: 100, ClockSec: 99, ClockNS: 999998306}
	m.update(r, now)
	m.update(r, now)
	if len(m.history) != 1 || m.history[0] != -1694 {
		t.Fatal(m.history)
	}
	if strings.Contains(m.view(now.Add(4*time.Second), 80, 24, 0, false), "-1694 ns") {
		t.Fatal("stale pulse")
	}
}

func TestSizes(t *testing.T) {
	now := time.Now()
	m := model{ok: true, pulseAt: now, ptp: ptp{rms: "22"}, sources: "#* PPS"}
	for _, size := range [][2]int{{1, 1}, {72, 21}, {80, 24}, {100, 32}} {
		for page := 0; page < 6; page++ {
			frame := m.view(now, size[0], size[1], page, true)
			if strings.Count(frame, "\r\n")+1 != size[1] {
				t.Error(size, page)
			}
			if size[1] >= 24 && page == 0 && !strings.Contains(frame, "Reference time") {
				t.Error("missing reference")
			}
			if size[1] >= 21 && page == 1 && !strings.Contains(frame, "#* PPS") {
				t.Error("missing sources")
			}
		}
	}
}

func TestMonitorRF(t *testing.T) {
	b, _ := hex.DecodeString("b5620a381c000001000000010102000000000000000050002e021c06e701e7000000d475")
	r, ok := parseRadio(b)
	if !ok || r.state != 1 || r.indicator != 28 || r.noise != 80 || r.agc != 558 {
		t.Fatalf("%+v %v", r, ok)
	}
	b[26]++
	if _, ok := parseRadio(b); ok {
		t.Fatal("invalid checksum accepted")
	}
}
func TestSignals(t *testing.T) {
	mean, sd, span := stability([]int64{-5, 15})
	if mean != 5 || sd != 10 || span != 20 {
		t.Fatal(mean, sd, span)
	}
	now := time.Now()
	m := model{rf: radio{at: now, state: 2}, skyAt: now}
	gps := 0
	for i := 1; i <= 14; i++ {
		m.sky.Satellites = append(m.sky.Satellites, satellite{GNSSID: &gps, SVID: i, Used: i == 1})
	}
	for index, needle := range []string{"1/2", "2/2"} {
		m.satPage = index
		s := m.view(now, 80, 24, 2, false)
		if !strings.Contains(s, "GPS 1/14") || !strings.Contains(s, "Interference") || !strings.Contains(s, needle) {
			t.Fatal(s)
		}
	}
	s := m.view(now.Add(26*time.Second), 80, 24, 2, false)
	if strings.Contains(s, "Interference") || strings.Contains(s, "GPS 1/14") {
		t.Fatal(s)
	}
}

func TestKeys(t *testing.T) {
	raw := make(chan byte, 64)
	keys := make(chan string, 16)
	go decodeKeys(raw, keys)
	for _, b := range []byte("\x1b[C\x1bOC\x1b[B\x1b[5~\x1b[F\x1b[H\x1b[Z\x1b[99~?") {
		raw <- b
	}
	close(raw)
	var got []string
	for key := range keys {
		got = append(got, key)
	}
	if strings.Join(got, " ") != "right right down up end home left ?" {
		t.Fatal(got)
	}
}
func TestNavigation(t *testing.T) {
	now := time.Now()
	m := model{skyAt: now}
	m.sky.Satellites = []satellite{{SVID: 1, Used: true, SS: 11}, {SVID: 2, SS: 42}}
	m.press("left")
	if m.tab != 5 {
		t.Fatal("statistics")
	}
	m.press("left")
	if m.tab != 4 {
		t.Fatal("map")
	}
	m.press("left")
	if m.tab != 3 {
		t.Fatal("position")
	}
	m.press("left")
	m.press("down")
	m.press("s")
	frame := m.view(now, 80, 24, m.tab, false)
	if m.tab != 2 || m.satPage != 0 || !strings.Contains(frame, "42.0") || strings.Index(frame, "42.0") > strings.Index(frame, "11.0") {
		t.Fatal(frame)
	}
	m.press("u")
	if strings.Contains(m.view(now, 80, 24, m.tab, false), "42.0") {
		t.Fatal("unused satellite visible")
	}
	m.press("?")
	m.press("right")
	if !m.help || m.tab != 2 {
		t.Fatal("help")
	}
	m.press("escape")
	m.press("right")
	m.press("right")
	m.press("right")
	m.press("right")
	if m.help || m.tab != 0 {
		t.Fatal("wrap")
	}
}

func TestPosition(t *testing.T) {
	var r report
	if err := json.Unmarshal([]byte(`{"class":"TPV","mode":3,"lat":-12.5,"lon":0,"altMSL":0,"altHAE":30,"epv":2.5}`), &r); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	var m model
	m.update(r, now)
	m.update(r, now)
	frame := m.view(now, 72, 21, 3, false)
	for _, value := range []string{"12°30′00.00″ S", "+0.0000000°", "0.00 m", "30.00 m", "2.50 m", "2 fixes"} {
		if !strings.Contains(frame, value) {
			t.Fatal(value, frame)
		}
	}
	r.Mode = 2
	m.update(r, now)
	if strings.Contains(m.view(now, 72, 21, 3, false), "30.00 m") || len(m.heights) != 0 {
		t.Error("2D height")
	}
	if strings.Contains(m.view(now.Add(5*time.Second), 72, 21, 3, false), "Latitude") {
		t.Error("stale coordinates")
	}
}

func TestAtlas(t *testing.T) {
	now := time.Now()
	lat, lon := 60.1, 10.8
	m := model{fixAt: now, fix: report{Mode: 3, position: position{Lat: &lat, Lon: &lon}}}
	lines := m.mapLines(now, 80, 20, "none")
	if len(lines) != 20 || !isLand(60, 10) || isLand(58, 5) {
		t.Fatal("land data")
	}
	for _, s := range lines {
		if len([]rune(s)) != 80 {
			t.Fatal(s)
		}
	}
	m.press("5")
	for i := 0; i < 2; i++ {
		m.press("+")
	}
	if m.zoom != 2 || !strings.Contains(m.view(now, 80, 24, 4, false), "180 km") {
		t.Fatal("zoom")
	}
	if strings.Contains(m.view(now.Add(6*time.Second), 80, 24, 4, false), "◉") {
		t.Fatal("stale map")
	}
	for _, mode := range []string{"truecolor", "256", "16", "none"} {
		m.colors = mode
		frame := m.view(now, 80, 24, 4, true)
		if !strings.Contains(frame, "◉") || !strings.Contains(frame, "[5 Map]") {
			t.Fatal(mode)
		}
		if mode == "none" && strings.Contains(frame, "m\033[K") {
			t.Fatal(mode)
		}
	}
}

func TestColors(t *testing.T) {
	if detectColor("xterm-256color", "", false) != "256" || detectColor("xterm", "truecolor", false) != "truecolor" || detectColor("linux", "", false) != "16" || detectColor("xterm", "truecolor", true) != "none" {
		t.Fatal("terminal detection")
	}
}

func TestLocalMap(t *testing.T) {
	now := time.Now()
	lat, lon := 60.11, 10.85
	m := model{fixAt: now, fix: report{Mode: 3, position: position{Lat: &lat, Lon: &lon}}}
	m.press("5")
	m.press("d")
	if m.zoom != 5 {
		t.Fatal("local shortcut")
	}
	for z := 3; z <= len(mapSpans)-3; z++ {
		m.zoom = z
		lines := m.mapLines(now, 80, 20, "none")
		frame := strings.Join(lines, "\n")
		if len(lines) != 20 || !strings.Contains(frame, "OpenStreetMap") || !strings.Contains(lines[10], "◉") {
			t.Fatal(z, frame)
		}
		if z == 5 && !strings.Contains(frame, "Hakadal") {
			t.Fatal("missing local label")
		}
		if !strings.Contains(m.view(now, 80, 24, 4, true), "[5 Map]") {
			t.Fatal("footer")
		}
	}
	m.press("+")
	m.press("0")
	if m.zoom != 0 {
		t.Fatal("reset")
	}
}

func TestSourceColors(t *testing.T) {
	rows := []string{"#* PPS", "#- NMEA", "^+ server", "=x peer", "#? GPS", "^~ jitter"}
	colors := []string{green, blue, cyan, red, warn, warn}
	for _, mode := range []string{"16", "256", "truecolor", "none"} {
		m := model{colors: mode, sources: strings.Join(rows, "\n")}
		for _, page := range []int{0, 1} {
			frame := m.view(time.Now(), 96, 40, page, true)
			for i, row := range rows {
				if !strings.Contains(frame, "\r\n"+paint(mode, colors[i])+row) {
					t.Errorf("mode %s page %d: %s", mode, page, row)
				}
			}
		}
	}
}

func TestThemes(t *testing.T) {
	var m model
	now := time.Now()
	m.press("T")
	if m.themeIndex != len(themes)-1 {
		t.Fatal("previous theme")
	}
	m.press("t")
	for _, mode := range []string{"16", "256", "truecolor", "none"} {
		m.colors = mode
		seen := map[string]bool{}
		for _, th := range themes {
			frame := m.view(now, 80, 24, 0, true)
			if mode == "none" {
				if strings.Contains(frame, "t: ") || th.paint(mode, bar) != "" {
					t.Fatal("color disabled")
				}
			} else {
				header := th.paint(mode, bar)
				if seen[header] || !strings.Contains(frame, "t: "+th.name) || !strings.HasPrefix(frame, header) {
					t.Fatal(mode, th.name)
				}
				seen[header] = true
			}
			m.press("t")
		}
	}
}

func TestClockZone(t *testing.T) {
	now := time.Date(2024, 1, 1, 0, 15, 0, 0, time.FixedZone("CET", 3600))
	m := model{colors: "none"}
	utc := m.view(now, 96, 24, 0, false)
	if !strings.Contains(utc, "2023-12-31   23:15:00 UTC     00:15:00 CET") || !strings.Contains(utc, "ISO 2023-W52") {
		t.Fatal(utc)
	}
	m.press("L")
	frame := m.view(now, 96, 24, 0, true)
	for _, want := range []string{bigClock("00:15:00", 0), "CET   00:15:00", "2024-01-01", "UTC   23:15:00", "Week 01   Day 001", "ISO 2024-W01"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("missing %q in %s", want, frame)
		}
	}
	if got := m.view(now, 72, 21, 0, false); !strings.Contains(got, "2024-01-01   00:15:00 CET     23:15:00 UTC") {
		t.Fatal(got)
	}
	m.press("l")
	if m.view(now, 96, 24, 0, false) != utc {
		t.Fatal("did not return to UTC")
	}
}

func TestLightDistance(t *testing.T) {
	now := time.Now()
	m := model{pulseAt: now, ptp: ptp{rms: "18", delay: "993"}}
	m.pulse.RealNS = 817
	for _, w := range []int{72, 96} {
		frame := m.view(now, w, 24, 0, false)
		for _, want := range []string{"993 ns  ·  Light ≈ 298 m", "-817 ns", "Light ≈ 245 m", "Source        system clock"} {
			if !strings.Contains(frame, want) {
				t.Fatal(want, frame)
			}
		}
	}
	for ns, want := range map[int64]string{0: "0 m", 1: "30.0 cm", -18: "5.4 m", 12000: "3.60 km"} {
		if got := withLightDistance("test", ns, 40); !strings.HasSuffix(got, want) {
			t.Fatal(got)
		}
	}
	if got := withLightDistance("993 ns", 993, 10); got != "993 ns" {
		t.Fatal(got)
	}
}

func TestTwoRowSpark(t *testing.T) {
	samples := []int64{1000, -8, -4, -1, 0, 1, 4, 8}
	want := [2]string{"    ▁▄█", "·▄▇████"}
	if got := spark(samples, 7); got != want {
		t.Fatalf("visible range: %q", got)
	}
	if got := spark([]int64{0, 0}, 2); got != [2]string{"  ", "██"} {
		t.Fatalf("zero: %q", got)
	}
	now := time.Now()
	m := model{ok: true, pulseAt: now, history: samples[1:], ptp: ptp{rms: "22", max: "50", delay: "993"}, colors: "none"}
	for _, h := range []int{21, 24, 29} {
		frame := m.view(now, 72, h, 0, true)
		for _, v := range []string{want[0], want[1], "[1 Overview]", "q Quit"} {
			if !strings.Contains(frame, v) {
				t.Fatalf("height %d missing %q", h, v)
			}
		}
		if h >= 24 && !strings.Contains(frame, "Reference time") {
			t.Fatal("lost reference time")
		}
	}
	lat, lon := 0., 0.
	m.fixAt = now
	m.fix = report{Mode: 3, position: position{Lat: &lat, Lon: &lon}}
	m.heights = []int64{-8, -4, -1, 0, 1, 4, 8}
	frame := m.view(now, 72, 21, 3, true)
	for _, v := range []string{want[0], want[1], "Peak-to-peak", "[4 Position]"} {
		if !strings.Contains(frame, v) {
			t.Fatalf("position missing %q", v)
		}
	}
}
