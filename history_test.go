package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHistoryPersistence(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	s := openStats(dir, now)
	if s.state != "Recording" {
		t.Fatal(s.state)
	}
	second := openStats(dir, now)
	if second.state != "Read-only" {
		t.Fatal("concurrent writer")
	}
	second.close()
	s.tracking(tracking{leap: "Normal", stamp: now, last: 0.000001}, now)
	s.flush(now)
	s.gps(report{Class: "PPS", RealSec: 3, ClockSec: 3, ClockNS: 100}, now)
	s.close()
	path := filepath.Join(dir, "history-v1.jsonl")
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("permissions", err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("bad data\n{")
	f.Close()
	s = openStats(dir, now)
	s.tracking(tracking{leap: "Normal", stamp: now}, now)
	if r := s.summary(0); r.Offset.N != 1 || r.Offset.Mean != 1000 || r.Pulse.Mean != 100 {
		t.Fatal(r)
	}
	s.gps(report{Class: "PPS", RealSec: 4, ClockSec: 4, ClockNS: 200}, now)
	s.close()
	s = openStats(dir, now)
	defer s.close()
	if r := s.summary(4); r.Pulse.N != 2 || r.Pulse.Mean != 150 {
		t.Fatal(r)
	}
	if openStats(path, now).state != "Storage unavailable" {
		t.Fatal("storage fallback")
	}
}

func TestHistoryWindows(t *testing.T) {
	now := time.Now()
	dir := t.TempDir()
	s := openStats(dir, now)
	for _, age := range []int{800, 240, 48, 6, 0} {
		s.active.End = now.Add(-time.Duration(age) * time.Hour).Unix()
		s.active.Pulse.push(float64(age))
		s.flush(now)
	}
	s.compact()
	s.close()
	s = openStats(dir, now)
	defer s.close()
	for i := range ranges {
		if r := s.summary(i); int(r.Pulse.N) != i+1 {
			t.Fatal(i, r)
		}
	}
}

func TestPhaseSamples(t *testing.T) {
	now := time.Now()
	s := openStats("", now)
	for _, sec := range []int64{1, 2, 2, 3, 6, 7} {
		s.gps(report{Class: "PPS", RealSec: sec, ClockSec: sec, ClockNS: sec * sec}, now)
	}
	r := s.summary(0)
	if r.Gaps != 1 || r.Pulse.N != 5 || r.Allan.N != 1 || math.Abs(r.Allan.Mean-2e-18) > 1e-28 {
		t.Fatal(r)
	}
	csv := "#,-,NMEA,0,4,377,3,0.1,-0.002,0.101\n#,*," + "PPS,0,4,377,4,0,0,0"
	s.sources(csv, now)
	s.sources(csv, now)
	s.sources(strings.Replace(csv, "#,*", "#,-", 1), now.Add(16*time.Second))
	if s.active.NMEA.N != 1 || s.active.NMEA.Mean != -2 {
		t.Fatal(s.active.NMEA)
	}
}

func TestStatsView(t *testing.T) {
	now := time.Now()
	m := model{stats: openStats("", now)}
	m.press("6")
	m.press("up")
	lat, lon := 60.0, 10.0
	m.stats.gps(report{Class: "TPV", Mode: 3, position: position{Lat: &lat, Lon: &lon}}, now)
	m.stats.flush(now)
	lat += .0001
	m.stats.gps(report{Class: "TPV", Mode: 3, position: position{Lat: &lat, Lon: &lon}}, now)
	frame := m.view(now, 80, 24, m.tab, true)
	for _, want := range []string{"[6 Stats]", "[All]", "Session only", "+60.0000500°", "Offset delta", "◉"} {
		if !strings.Contains(frame, want) {
			t.Fatal(want, frame)
		}
	}
	m.press("down")
	if m.period != 0 {
		t.Fatal("range wrap")
	}
}
