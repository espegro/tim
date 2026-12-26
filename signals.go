package main

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"math"
	"net"
	"sort"
	"strings"
	"time"
)

type radio struct {
	at               time.Time
	state, indicator byte
	noise, agc       uint16
}

// The Pi's u-blox receiver emits a single-block UBX-MON-RF frame.
func parseRadio(b []byte) (radio, bool) {
	if len(b) != 36 || string(b[:8]) != "\xb5\x62\x0a\x38\x1c\x00\x00\x01" {
		return radio{}, false
	}
	if !ubxChecksum(b) {
		return radio{}, false
	}
	return radio{state: b[11] & 3, indicator: b[26], noise: binary.LittleEndian.Uint16(b[22:]), agc: binary.LittleEndian.Uint16(b[24:])}, true
}

func ubxChecksum(b []byte) bool {
	var a, sum byte
	for _, v := range b[2 : len(b)-2] {
		a += v
		sum += a
	}
	return a == b[len(b)-2] && sum == b[len(b)-1]
}

type timeAccuracy struct {
	at time.Time
	ns uint32
}

func (a timeAccuracy) fresh(now time.Time) bool {
	return !a.at.IsZero() && now.Sub(a.at) < 5*time.Second
}

// Only peek the two known UBX frame sizes. Skip unrelated or corrupt bytes
// one at a time so a bad length cannot swallow the next packet.
func readUBX(reader *bufio.Reader, rf chan<- radio, accuracy chan<- timeAccuracy) error {
	if _, err := reader.ReadSlice(0xb5); err != nil {
		return err
	}
	reader.UnreadByte()
	header, err := reader.Peek(6)
	if err != nil {
		return err
	}
	size := 1
	switch string(header) {
	case "\xb5\x62\x0a\x38\x1c\x00":
		b, err := reader.Peek(36)
		if err != nil {
			return err
		}
		if r, ok := parseRadio(b); ok {
			r.at = time.Now()
			rf <- r
			size = len(b)
		}
	case "\xb5\x62\x01\x07\x5c\x00": // NAV-PVT, 92-byte payload
		b, err := reader.Peek(100)
		if err != nil {
			return err
		}
		if ubxChecksum(b) {
			var a timeAccuracy
			// Require valid date, valid time and fully resolved UTC.
			if b[6+11]&7 == 7 {
				a = timeAccuracy{time.Now(), binary.LittleEndian.Uint32(b[6+12:])}
			}
			accuracy <- a
			size = len(b)
		}
	}
	_, err = reader.Discard(size)
	return err
}

func rawStream(rf chan<- radio, accuracy chan<- timeAccuracy) {
	for {
		c, err := net.DialTimeout("tcp", "127.0.0.1:2947", 2*time.Second)
		if err == nil {
			fmt.Fprintln(c, `?WATCH={"enable":true,"raw":2};`)
			reader := bufio.NewReader(c)
			for {
				c.SetReadDeadline(time.Now().Add(15 * time.Second))
				if err := readUBX(reader, rf, accuracy); err != nil && err != bufio.ErrBufferFull {
					break
				}
			}
			c.Close()
		}
		time.Sleep(2 * time.Second)
	}
}

type satellite struct {
	GNSSID     *int
	Health     int
	SVID, PRN  int
	El, Az, SS float64
	Used       bool
}

func (s satellite) system() string {
	names := []string{"GPS", "SBAS", "Galileo", "BeiDou", "IMES", "QZSS", "GLONASS", "NavIC"}
	if s.GNSSID != nil && *s.GNSSID >= 0 && *s.GNSSID < len(names) {
		return names[*s.GNSSID]
	}
	return "Other"
}
func stability(history []int64) (mean, sigma, span float64) {
	if len(history) == 0 {
		return
	}
	lo, hi := history[0], history[0]
	for _, v := range history {
		mean += float64(v)
		if v < lo {
			lo = v
		}
		if v > hi {
			hi = v
		}
	}
	mean /= float64(len(history))
	for _, v := range history {
		delta := float64(v) - mean
		sigma += delta * delta
	}
	return mean, math.Sqrt(sigma / float64(len(history))), float64(hi) - float64(lo)
}

func (m model) signals(now time.Time, w, h int, add func(string, string), pair func(string, string, string)) {
	pair(cyan, "RF  /  UBX-MON-RF", "PPS STABILITY  /  ns")
	var l, r [3]string
	color := warn
	l[0] = "Waiting for RF data"
	if age := now.Sub(m.rf.at); age < 25*time.Second {
		states := []string{"Unknown", "Normal", "Interference", "Critical"}
		if m.rf.state == 1 {
			color = green
		} else if m.rf.state == 3 {
			color = red
		}
		l[0] = fmt.Sprintf("Jamming   %-12s %2ds ago", states[m.rf.state], int(age.Seconds()))
		l[1] = fmt.Sprintf("Indicator %d / 255", m.rf.indicator)
		l[2] = fmt.Sprintf("Noise/ms  %d    AGC  %d", m.rf.noise, m.rf.agc)
	} else if !m.rf.at.IsZero() {
		l[0] = "RF data expired"
	}
	r[0] = "Waiting for PPS"
	if now.Sub(m.pulseAt) < 3*time.Second && len(m.history) > 0 {
		mean, sd, span := stability(m.history)
		r[0] = fmt.Sprintf("Mean       %+.1f  (%d pulses)", mean, len(m.history))
		if len(m.history) > 1 {
			r[1] = fmt.Sprintf("Std dev    %.1f", sd)
			r[2] = fmt.Sprintf("Peak-peak  %.0f", span)
		}
	}
	pair(color, l[0], r[0])
	pair(white, l[1], r[1])
	pair(white, l[2], r[2])
	acc, serial := "tAcc      —", "TOFF (serial)  —"
	if m.accuracy.fresh(now) {
		acc = withLightDistance(fmt.Sprintf("tAcc  %d ns", m.accuracy.ns), int64(m.accuracy.ns), w/2-3)
	}
	if now.Sub(m.toffAt) < 5*time.Second {
		serial = fmt.Sprintf("TOFF (serial)  %+.3f ms", float64(m.toff.offset())/1e6)
	}
	pair(white, acc, serial)
	if now.Sub(m.skyAt) >= 6*time.Second || len(m.sky.Satellites) == 0 {
		add(warn, "  No recent satellite data from GPSD")
		return
	}
	sats := append([]satellite(nil), m.sky.Satellites...)
	sort.SliceStable(sats, func(i, j int) bool {
		a, b := sats[i], sats[j]
		if m.strongest && a.SS != b.SS {
			return a.SS > b.SS
		}
		if a.Used != b.Used {
			return a.Used
		}
		if a.system() != b.system() {
			return a.system() < b.system()
		}
		return a.SVID < b.SVID
	})
	counts := map[string][2]int{}
	for _, s := range sats {
		k := s.system()
		c := counts[k]
		if s.Used {
			c[0]++
		}
		c[1]++
		counts[k] = c
	}
	var mix []string
	for k, c := range counts {
		mix = append(mix, fmt.Sprintf("%s %d/%d", k, c[0], c[1]))
	}
	sort.Strings(mix)
	add(cyan, fmt.Sprintf("  SATELLITES  /  %d used of %d seen     PDOP %.2f   GDOP %.2f", m.sky.USat, m.sky.NSat, m.sky.PDOP, m.sky.GDOP))
	mixLines := 1
	for line := "  "; len(mix) > 0; {
		if len(line)+len(mix[0]) > w {
			add(white, line)
			mixLines++
			line = "  "
		}
		line += mix[0] + "   "
		mix = mix[1:]
		if len(mix) == 0 {
			add(white, line)
		}
	}
	order, filter := "Used first", "All"
	if m.strongest {
		order = "Strongest"
	}
	if m.usedOnly {
		filter = "Used"
		used := sats[:0]
		for _, s := range sats {
			if s.Used {
				used = append(used, s)
			}
		}
		sats = used
	}
	if len(sats) == 0 {
		add(warn, "  No satellites used. Press u to show all.")
		return
	}
	rows := h - 11 - mixLines
	pages := (len(sats) + rows - 1) / rows
	page := ((m.satPage % pages) + pages) % pages
	add(dim, fmt.Sprintf("  System    SV   El°   Az°    dB-Hz   Health  s:%s u:%s %d/%d", order, filter, page+1, pages))
	start := page * rows
	for _, s := range sats[start:smaller(start+rows, len(sats))] {
		mark, c := " ", dim
		if s.SS >= 20 {
			c = blue
		}
		if s.Used {
			mark, c = "*", green
			if s.SS < 15 {
				c = warn
			}
		}
		id := s.SVID
		if id == 0 {
			id = s.PRN
		}
		bars := smaller(20, int(math.Round(s.SS/2.5)))
		if bars < 0 {
			bars = 0
		}
		health := "—"
		switch s.Health {
		case 1:
			health = "OK"
		case 2:
			health = "Bad"
			c = warn
		}
		add(c, fmt.Sprintf(" %s%-8s %3d   %3.0f   %3.0f    %4.1f   %-6s  %s", mark, s.system(), id, s.El, s.Az, s.SS, health, strings.Repeat("▰", bars)))
	}
}
