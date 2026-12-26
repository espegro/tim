package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type tracking struct {
	ref, level, leap                                                         string
	stamp                                                                    time.Time
	correction, last, rms, freq, residual, skew, delay, dispersion, interval float64
}

func parseTracking(line string) (tracking, error) {
	r, err := csv.NewReader(strings.NewReader(line)).Read()
	if err != nil || len(r) < 14 {
		return tracking{}, fmt.Errorf("invalid tracking data")
	}
	var f [10]float64
	for i := range f {
		f[i], err = strconv.ParseFloat(r[i+3], 64)
		if err != nil {
			return tracking{}, err
		}
	}
	ref := r[1]
	if ref == "" {
		ref = r[0]
	}
	return tracking{ref, r[2], r[13], time.Unix(int64(f[0]), 0), f[1], f[2], f[3], f[4], f[5], f[6], f[7], f[8], f[9]}, nil
}

func command(name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

type ptp struct{ role, servo, rms, max, freq, delay string }

var transition = regexp.MustCompile(`port 1: \w+ to (\w+)`)
var stats = regexp.MustCompile(`eth0 rms\s+(\d+) max\s+(\d+) freq\s+([+-]?\d+).*delay\s+(\d+)`)

func readPTP() ptp {
	p := ptp{role: "unknown", servo: "unknown"}
	if command("systemctl", "is-active", "ptp4l-gm") == "active" {
		p.role = "active"
		log := command("journalctl", "-b", "-u", "ptp4l-gm", "-n", "50", "-o", "cat", "--no-pager")
		for _, m := range transition.FindAllStringSubmatch(log, -1) {
			p.role = m[1]
		}
	} else {
		p.role = "inactive"
	}
	p.servo = command("systemctl", "is-active", "phc2sys-gm")
	if p.servo == "" {
		p.servo = "inactive"
		return p
	}
	log := command("journalctl", "-b", "-u", "phc2sys-gm", "--since", "25 seconds ago", "-n", "1", "-o", "cat", "--no-pager")
	if m := stats.FindStringSubmatch(log); m != nil {
		p.rms, p.max, p.freq, p.delay = m[1], m[2], m[3], m[4]
	}
	return p
}

type report struct {
	position
	Satellites                   []satellite
	Class, Time, Device          string
	Mode, NSat, USat             int
	LeapSeconds                  *int
	PDOP, GDOP, HDOP, VDOP, TDOP float64
	RealSec                      int64 `json:"real_sec"`
	RealNS                       int64 `json:"real_nsec"`
	ClockSec                     int64 `json:"clock_sec"`
	ClockNS                      int64 `json:"clock_nsec"`
}

func (r report) offset() int64 { return (r.ClockSec-r.RealSec)*1e9 + r.ClockNS - r.RealNS }

func gpsStream(ch chan<- report) {
	for {
		watch(ch)
		time.Sleep(2 * time.Second)
	}
}

func watch(ch chan<- report) {
	c, err := net.DialTimeout("tcp", "127.0.0.1:2947", 2*time.Second)
	if err != nil {
		return
	}
	defer c.Close()
	if _, err = fmt.Fprintln(c, `?WATCH={"enable":true,"json":true,"pps":true};`); err != nil {
		return
	}
	d := json.NewDecoder(c)
	for {
		c.SetReadDeadline(time.Now().Add(6 * time.Second))
		var r report
		if d.Decode(&r) != nil {
			return
		}
		ch <- r
	}
}

type model struct {
	graphic                    *mapGraphic
	themeUnsaved, clockUnsaved bool
	stats                      *statistics
	tiles                      *mosaic
	mapStatus                  string
	colors                     string
	heights                    []int64
	rf                         radio
	accuracy                   timeAccuracy
	toff                       report
	toffAt                     time.Time
	navigation
	ntp                   tracking
	ok                    bool
	sources               string
	ptp                   ptp
	fix, sky, pulse       report
	fixAt, skyAt, pulseAt time.Time
	history               []int64
}

func (m *model) update(r report, now time.Time) {
	switch r.Class {
	case "TPV":
		m.recordHeight(r, now)
		m.fix, m.fixAt = r, now
	case "SKY":
		m.sky, m.skyAt = r, now
	case "TOFF":
		if r.ClockSec != 0 && r.RealSec != 0 {
			m.toff, m.toffAt = r, now
		}
	case "PPS":
		if r.RealSec == 0 || r.ClockSec == 0 || r.RealSec == m.pulse.RealSec {
			return
		}
		if now.Sub(m.pulseAt) > 3*time.Second {
			m.history = nil
		}
		m.pulse, m.pulseAt = r, now
		m.history = append(m.history, r.offset())
		if len(m.history) > 120 {
			m.history = m.history[1:]
		}
	}
}
