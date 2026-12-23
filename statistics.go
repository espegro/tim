package main

import (
	"fmt"
	"math"
	"strings"
	"time"
)

func stat(label string, m moments, format string) string {
	value := "—"
	if m.N > 0 {
		value = fmt.Sprintf(format, m.Mean)
	}
	return fit(label, 14) + value
}

func deviation(m moments) moments {
	if m.N < 2 {
		return moments{}
	}
	return moments{N: m.N, Mean: math.Sqrt(m.variance())}
}

// Draw the most recent position samples relative to the selected survey mean.
// The centre cross is fixed at the mean. Cells are twice as tall as wide.
func (s *statistics) scatter(r record, now time.Time, index int) ([]string, float64) {
	const width, height = 25, 5
	type point struct{ x, y float64 }
	var points []point
	radius := 5.0
	add := func(lat, lon float64) {
		p := point{(lon - r.Lon.Mean) * 111200 * math.Cos(r.Lat.Mean*math.Pi/180), (lat - r.Lat.Mean) * 111200}
		radius = math.Max(radius, math.Max(math.Abs(p.y), math.Abs(p.x)/2))
		points = append(points, p)
	}
	if s.active.Lat.N > 0 {
		add(s.active.Lat.Mean, s.active.Lon.Mean)
	}
	for i := len(s.records) - 1; i >= 0 && len(points) < 120; i-- {
		b := &s.records[i]
		if index != 4 && now.Unix()-b.End > int64(ranges[index].hours)*3600 {
			break
		}
		if b.Lat.N > 0 {
			add(b.Lat.Mean, b.Lon.Mean)
		}
	}
	radius = math.Ceil(radius)
	var grid [height][width]rune
	for y := range grid {
		for x := range grid[y] {
			ch := ' '
			if x == width/2 {
				ch = '│'
			} else if y == height/2 {
				ch = '─'
			}
			grid[y][x] = ch
		}
	}
	grid[2][12] = '┼'
	for i := len(points) - 1; i >= 0; i-- {
		p := points[i]
		x, y := 12+int(math.Round(p.x*4/radius)), 2-int(math.Round(p.y*2/radius))
		grid[y][x] = '·'
		if i == 0 {
			grid[y][x] = '◉'
		}
	}
	var rows []string
	for _, line := range grid {
		rows = append(rows, string(line[:]))
	}
	return rows, radius
}

func (m model) showStatistics(now time.Time, add func(string, string), pair func(string, string, string)) {
	s := m.stats
	if s == nil {
		add(warn, "  Statistics unavailable")
		return
	}
	r := s.summary(m.period)
	var labels []string
	for i, v := range ranges {
		label := v.label
		if i == m.period {
			label = "[" + label + "]"
		}
		labels = append(labels, label)
	}
	c := cyan
	if s.state != "Recording" {
		c = warn
	}
	add(c, "  ↑↓  "+strings.Join(labels, "  ")+"     "+s.state)
	if r.End == 0 {
		add(dim, "  Waiting for measurements from GPSD or Chrony…")
		return
	}
	pair(cyan, "POSITION  /  3D FIXES", "CLOCK  /  CHRONY")
	pair(white, stat("Latitude", r.Lat, "%+.7f°"), stat("Frequency", r.Freq, "%+.3f ppm"))
	pair(white, stat("Longitude", r.Lon, "%+.7f°"), stat("CPU temp", r.Temp, "%.1f °C"))
	rms := r.Offset
	if rms.N > 0 {
		rms.Mean = math.Hypot(rms.Mean, math.Sqrt(rms.variance()))
	}
	pair(white, stat("Mean MSL", r.Height, "%.2f m"), stat("Offset RMS", rms, "%.0f ns"))
	pair(white, stat("MSL std dev", deviation(r.Height), "%.2f m"), stat("NMEA residual", r.NMEA, "%+.3f ms"))
	pair(dim, fmt.Sprintf("Fixes         %d", r.Lat.N), fmt.Sprintf("Updates       %d", r.Offset.N))
	pair(violet, "SCATTER  /  NORTH ↑", "PPS  /  SYSTEM − REFERENCE")
	plot, radius := s.scatter(r, now, m.period)
	if r.Lat.N == 0 {
		plot = []string{"No 3D fixes", "", "", "", ""}
	}
	adev := r.Allan
	adev.Mean = math.Sqrt(adev.Mean)
	pair(white, plot[0], fmt.Sprintf("Pulses        %d", r.Pulse.N))
	pair(white, plot[1], stat("Mean", r.Pulse, "%+.0f ns"))
	pair(white, plot[2], stat("Jitter σ", deviation(r.Pulse), "%.0f ns"))
	pair(white, plot[3], stat("ADEV 1 s", adev, "%.2e"))
	pair(white, plot[4], fmt.Sprintf("PPS gaps      %d", r.Gaps))
	pair(dim, fmt.Sprintf("N/S ±%.0f m  ◉ latest mean", radius), stat("Satellites", r.Used, "%.1f used"))
	pair(dim, "Last sample   "+time.Unix(r.End, 0).UTC().Format("15:04:05 UTC"), stat("RF indicator", r.Jam, "%.1f / 255"))

	horizontal := moments{}
	if r.Lat.N > 1 {
		cos := math.Cos(r.Lat.Mean * math.Pi / 180)
		horizontal = moments{N: r.Lat.N, Mean: 111200 * math.Sqrt(r.Lat.variance()+cos*cos*r.Lon.variance())}
	}
	slope := moments{}
	if t := r.Thermal; t.T.N >= 30 && t.T.variance() >= .25 {
		slope = moments{N: t.T.N, Mean: t.Cross / t.T.M2}
	}
	pair(white, stat("Horiz. RMS", horizontal, "%.2f m"), stat("Temp slope", slope, "%+.4f ppm/°C"))
	delta := moments{}
	if r.NMEA.N >= 30 {
		delta = r.NMEA
	}
	pair(dim, fmt.Sprintf("NMEA samples  %d", r.NMEA.N), stat("Offset delta", delta, "%+.3f ms"))
}
