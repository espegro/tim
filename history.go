package main

import (
	"bufio"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Mergeable moments avoid loss of precision for small deviations in GPS coordinates.
type moments struct {
	N        int64
	Mean, M2 float64
}

func (a *moments) push(x float64) {
	if !math.IsNaN(x) && !math.IsInf(x, 0) {
		a.merge(moments{N: 1, Mean: x})
	}
}

func (a *moments) merge(b moments) {
	if b.N <= 0 {
		return
	}
	delta := b.Mean - a.Mean
	n := a.N + b.N
	a.M2 += b.M2 + delta*delta*float64(a.N)*float64(b.N)/float64(n)
	a.Mean += delta * float64(b.N) / float64(n)
	a.N = n
}

func (a moments) variance() float64 { return a.M2 / float64(a.N) }

type record struct {
	Ref, Sample                                                         int64
	Thermal                                                             thermalFit
	Gaps                                                                int64
	End                                                                 int64
	Lat, Lon, Height, Pulse, Allan, Offset, NMEA, Temp, Freq, Used, Jam moments
}

func (r *record) merge(b *record) {
	if b.End > r.End {
		r.End = b.End
	}
	if b.Ref > r.Ref {
		r.Ref = b.Ref
	}
	if b.Sample > r.Sample {
		r.Sample = b.Sample
	}
	r.Thermal.merge(b.Thermal)
	r.Gaps += b.Gaps
	r.Lat.merge(b.Lat)
	r.Lon.merge(b.Lon)
	r.Height.merge(b.Height)
	r.Pulse.merge(b.Pulse)
	r.Allan.merge(b.Allan)
	r.Offset.merge(b.Offset)
	r.NMEA.merge(b.NMEA)
	r.Temp.merge(b.Temp)
	r.Freq.merge(b.Freq)
	r.Used.merge(b.Used)
	r.Jam.merge(b.Jam)
}

var ranges = []struct {
	label string
	hours int
}{{"1h", 1}, {"24h", 24}, {"7d", 168}, {"30d", 720}, {"All", 0}}

// Paired CPU temperature and Chrony frequency observations.
type thermalFit struct {
	T, F  moments
	Cross float64
}

func (a *thermalFit) merge(b thermalFit) {
	if b.T.N == 0 {
		return
	}
	a.Cross += b.Cross + (b.T.Mean-a.T.Mean)*(b.F.Mean-a.F.Mean)*float64(a.T.N)*float64(b.T.N)/float64(a.T.N+b.T.N)
	a.T.merge(b.T)
	a.F.merge(b.F)
}

type statistics struct {
	older             record
	expired           int
	lastFix           string
	file              *os.File
	path              string
	state             string
	records           []record
	active            record
	totals            [5]record
	next              time.Time
	lastPulse         int64
	previous          [2]float64
	consecutive       int
	lastRef, lastNMEA int64
}

func historyDir() string {
	root := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(root) {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		root = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(root, "tim")
}

func openStats(dir string, now time.Time) *statistics {
	s := &statistics{state: "Session only", next: now.Add(time.Minute)}
	if dir == "" {
		return s
	}
	s.state = "Storage unavailable"
	if os.MkdirAll(dir, 0700) != nil {
		return s
	}
	f, err := os.OpenFile(filepath.Join(dir, "history-v1.jsonl"), os.O_CREATE|os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		return s
	}
	// Only one running copy records samples. Other windows still show live data.
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
		s.file = f
		s.path = f.Name()
		s.state = "Recording"
	} else {
		defer f.Close()
		s.state = "Read-only"
	}
	reader := bufio.NewReader(f)
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			if err != io.EOF {
				s.state = "Read error"
			} else if len(line) > 0 && s.file != nil {
				// Separate an interrupted write from the next complete record.
				if _, err = f.WriteString("\n"); err != nil {
					s.state = "Write error"
				}
			}
			break
		}
		var r record
		if json.Unmarshal(line, &r) != nil || r.End <= 0 {
			continue
		}
		s.keep(r, now)
	}
	s.lastRef = s.totals[4].Ref
	s.lastNMEA = s.totals[4].Sample
	s.rebuild(now)
	return s
}

func (s *statistics) keep(r record, now time.Time) {
	s.totals[4].merge(&r)
	if r.End >= now.Add(-30*24*time.Hour).Unix() {
		s.records = append(s.records, r)
	} else {
		s.older.merge(&r)
		s.expired++
	}
}

func (s *statistics) rebuild(now time.Time) {
	for i := 0; i < 4; i++ {
		s.totals[i] = record{}
	}
	kept := s.records[:0]
	for i := range s.records {
		b := &s.records[i]
		age := now.Unix() - b.End
		if age > 30*86400 {
			s.older.merge(b)
			s.expired++
			continue
		}
		kept = append(kept, *b)
		for k := 0; k < 4; k++ {
			if age <= int64(ranges[k].hours)*3600 {
				s.totals[k].merge(b)
			}
		}
	}
	s.records = kept
	if s.file != nil && s.state == "Recording" && s.expired >= 1440 {
		s.compact()
	}
}

func (s *statistics) flush(now time.Time) {
	if r := s.active; r.End != 0 {
		s.keep(r, now)
		if s.file != nil {
			if err := json.NewEncoder(s.file).Encode(r); err != nil {
				s.state = "Write error"
			}
		}
		s.active = record{}
	}
	s.rebuild(now)
	s.next = now.Add(time.Minute)
}

func (s *statistics) close() {
	s.flush(time.Now())
	if s.file != nil {
		s.file.Close()
	}
}

func (s *statistics) summary(index int) record {
	r := s.totals[index]
	r.merge(&s.active)
	return r
}

func (s *statistics) gps(r report, now time.Time) {
	a := &s.active
	switch r.Class {
	case "TPV":
		if r.Mode != 3 || r.Lat == nil || r.Lon == nil || math.Abs(*r.Lat) > 90 || math.Abs(*r.Lon) > 180 {
			return
		}
		if r.Time != "" && r.Time == s.lastFix {
			return
		}
		s.lastFix = r.Time
		a.Lat.push(*r.Lat)
		a.Lon.push(*r.Lon)
		if r.AltMSL != nil {
			a.Height.push(*r.AltMSL)
		}
	case "SKY":
		if r.NSat <= 0 {
			return
		}
		a.Used.push(float64(r.USat))
	case "PPS":
		if r.RealSec == 0 || r.ClockSec == 0 || r.RealSec == s.lastPulse {
			return
		}
		x := float64(r.offset())
		if r.RealSec != s.lastPulse+1 {
			if s.lastPulse != 0 {
				a.Gaps++
			}
			s.consecutive = 0
		}
		if s.consecutive >= 2 {
			// 1 s overlapping Allan variance from consecutive phase samples in ns.
			d := x - 2*s.previous[1] + s.previous[0]
			a.Allan.push(d * d * 0.5e-18)
		}
		s.previous = [2]float64{s.previous[1], x}
		s.lastPulse = r.RealSec
		s.consecutive++
		a.Pulse.push(x)
	default:
		return
	}
	a.End = now.Unix()
}

func (s *statistics) tracking(n tracking, now time.Time) {
	if n.leap != "Normal" || n.stamp.Unix() <= s.lastRef {
		return
	}
	s.lastRef = n.stamp.Unix()
	s.active.Ref = s.lastRef
	s.active.Offset.push(n.last * 1e9)
	s.active.Freq.push(n.freq)
	if b, err := os.ReadFile("/sys/class/thermal/thermal_zone0/temp"); err == nil {
		if v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64); err == nil {
			s.active.Temp.push(v / 1000)
			if n.ref == "PPS" {
				s.active.Thermal.merge(thermalFit{T: moments{N: 1, Mean: v / 1000}, F: moments{N: 1, Mean: n.freq}})
			}
		}
	}
	s.active.End = now.Unix()
}

// Use only measured NMEA residuals while PPS is the selected reference.
func (s *statistics) sources(csv string, now time.Time) {
	pps := false
	var sample []string
	for _, line := range strings.Split(csv, "\n") {
		row := strings.Split(line, ",")
		if len(row) < 10 || row[0] != "#" {
			continue
		}
		if row[2] == "PPS" && row[1] == "*" {
			pps = true
		}
		if row[2] == "NMEA" {
			sample = row
		}
	}
	if !pps || sample == nil || sample[5] == "0" {
		return
	}
	age, err := strconv.ParseInt(sample[6], 10, 64)
	if err != nil || age < 0 || age > 32 {
		return
	}
	stamp := now.Unix() - age
	if stamp <= s.lastNMEA+1 {
		return
	}
	v, err := strconv.ParseFloat(sample[8], 64)
	if err != nil {
		return
	}
	s.lastNMEA = stamp
	s.active.Sample = stamp
	s.active.NMEA.push(v * 1000)
	s.active.End = now.Unix()
}

// Replace old minute records with a single all-time summary. Keep the old
// file intact until the replacement is completely written and locked.
func (s *statistics) compact() {
	path := s.path
	tmp, err := os.CreateTemp(filepath.Dir(path), ".history-*")
	if err != nil {
		return
	}
	name := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			tmp.Close()
			os.Remove(name)
		}
	}()
	if syscall.Flock(int(tmp.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return
	}
	buf := bufio.NewWriter(tmp)
	enc := json.NewEncoder(buf)
	if enc.Encode(s.older) != nil {
		return
	}
	for i := range s.records {
		if enc.Encode(&s.records[i]) != nil {
			return
		}
	}
	if buf.Flush() != nil || tmp.Sync() != nil || os.Rename(name, path) != nil {
		return
	}
	committed = true
	s.file.Close()
	s.file = tmp
	s.expired = 0
}
