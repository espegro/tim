package main

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	white = "97"
	dim   = "37"
	cyan  = "1;96"
	green = "1;92"
	warn  = "1;93"
	bar   = "1;30;106"
)

var host, _ = os.Hostname()
var digits = [][5]string{
	{"█▀█", "█ █", "█ █", "█ █", "█▄█"},
	{" ▄█", "  █", "  █", "  █", "  █"},
	{"▀▀█", "  █", "█▀▀", "█  ", "█▄▄"},
	{"▀▀█", "  █", " ▀█", "  █", "▄▄█"},
	{"█ █", "█ █", "▀▀█", "  █", "  █"},
	{"█▀▀", "█  ", "▀▀█", "  █", "▄▄█"},
	{"█▀▀", "█  ", "█▀█", "█ █", "█▄█"},
	{"▀▀█", "  █", "  █", "  █", "  █"},
	{"█▀█", "█ █", "█▀█", "█ █", "█▄█"},
	{"█▀█", "█ █", "▀▀█", "  █", "▄▄█"},
	{"   ", " ▄ ", "   ", " ▀ ", "   "},
}

func bigClock(s string, row int) string {
	var b strings.Builder
	for _, r := range s {
		b.WriteString(digits[r-'0'][row])
		b.WriteByte(' ')
	}
	return b.String()
}

func fit(s string, w int) string {
	r := []rune(s)
	if len(r) > w {
		return string(r[:w])
	}
	return s + strings.Repeat(" ", w-len(r))
}

func duration(x float64) string {
	return time.Duration(math.Round(x * 1e9)).String()
}

// Light travel in vacuum is a scale comparison for the measured time.
func withLightDistance(line string, ns int64, width int) string {
	meters := math.Abs(float64(ns)) * 299792458 / 1e9
	var distance string
	switch {
	case meters == 0:
		distance = "0 m"
	case meters < 1:
		distance = fmt.Sprintf("%.1f cm", meters*100)
	case meters < 100:
		distance = fmt.Sprintf("%.1f m", meters)
	case meters < 1000:
		distance = fmt.Sprintf("%.0f m", meters)
	default:
		distance = fmt.Sprintf("%.2f km", meters/1000)
	}
	extended := line + "  ·  Light ≈ " + distance
	if len([]rune(extended)) > width {
		return line
	}
	return extended
}

// The seam between the rows is zero. Keep even the lowest sample
// visible so it cannot be mistaken for missing history.
func spark(a []int64, width int) [2]string {
	if len(a) > width {
		a = a[len(a)-width:]
	}
	peak := 1.0
	for _, v := range a {
		peak = math.Max(peak, math.Abs(float64(v)))
	}
	blocks := []rune(" ▁▂▃▄▅▆▇█")
	var top, bottom strings.Builder
	for _, v := range a {
		level := 8 + int(math.Round(8*float64(v)/peak))
		top.WriteRune(blocks[maxInt(0, level-8)])
		if level == 0 {
			bottom.WriteRune('·')
		} else {
			bottom.WriteRune(blocks[smaller(8, level)])
		}
	}
	return [2]string{top.String(), bottom.String()}
}

// The first two columns of chronyc sources are mode and selection state.
func sourceColor(row string) string {
	if len(row) < 2 || !strings.ContainsRune("#^=", rune(row[0])) {
		return dim
	}
	switch row[1] {
	case '*':
		return green
	case '+':
		return cyan
	case '-':
		return blue
	case 'x':
		return red
	case '?', '~':
		return warn
	}
	return dim
}

func (m model) view(now time.Time, w, h, page int, ansi bool) string {
	if page == 4 && !m.help {
		w = smaller(w, mapColumns)
	} else {
		w = smaller(w, 124)
	}
	var lines []string
	reset := "\033[0m"
	if m.colors == "none" {
		reset = ""
	}
	add := func(color, s string) {
		s = fit(s, w)
		if ansi {
			s = themes[m.themeIndex].paint(m.colors, color) + s + reset + "\033[K"
		} else {
			s = strings.TrimRight(s, " ")
		}
		lines = append(lines, s)
	}
	primary, secondary := now.UTC(), now
	if m.localClock {
		primary, secondary = secondary, primary
	}
	if w < 72 || h < 21 {
		add(cyan, primary.Format("15:04:05 MST"))
		add(warn, "Minimum 72 × 21  ·  q quit")
	} else {
		n, p := m.ntp, m.ptp
		pulse := now.Sub(m.pulseAt) < 3*time.Second
		status := "CHRONY UNAVAILABLE"
		color := warn
		if m.ok {
			status = fmt.Sprintf("%s  /  STRATUM %s  /  %s", n.ref, n.level, n.leap)
			if n.level != "0" && n.leap == "Normal" && pulse && n.ref == "PPS" {
				color = green
			}
		}
		title := "  TIM   /   " + host + "     " + status
		if ansi && m.colors != "none" {
			title = fit(title, w-13) + " t: " + themes[m.themeIndex].name
		}
		add(bar, title)
		weekYear, week := primary.ISOWeek()
		var tx unix.Timex
		tai := "TAI − UTC  —"
		if _, err := unix.Adjtimex(&tx); err == nil {
			tai = fmt.Sprintf("TAI − UTC  %d s", tx.Tai)
		}
		if !m.help && ansi && h >= 24 && page == 0 {
			for i, right := range []string{primary.Format("MST   15:04:05"), primary.Format("2006-01-02"), "", secondary.Format("MST   15:04:05"), fmt.Sprintf("Week %02d   Day %03d", week, primary.YearDay())} {
				add(blue, "  "+bigClock(primary.Format("15:04:05"), i)+"   "+right)
			}
		} else {
			add(cyan, "  "+primary.Format("2006-01-02   15:04:05 MST")+"     "+secondary.Format("15:04:05 MST"))
		}
		add(dim, fmt.Sprintf("  Unix %d    %s    ISO %d-W%02d", now.Unix(), tai, weekYear, week))
		pair := func(c, l, r string) { add(c, "  "+fit(l, w/2-3)+"│  "+r) }
		if m.help {
			showHelp(add)
		} else if page == 5 {
			m.showStatistics(now, add, pair)
		} else if page == 4 {
			mode := m.colors
			if !ansi {
				mode = "none"
			}
			for _, line := range m.mapLines(now, w, h-4, mode) {
				if ansi {
					line += reset + "\033[K"
				}
				lines = append(lines, line)
			}
		} else if page == 3 {
			m.showPosition(now, w, add, pair)
		} else if page == 2 {
			m.signals(now, w, h, add, pair)
		} else if page == 1 {
			add(cyan, "  CHRONY   /   chronyc -n sources")
			if m.sources == "" {
				add(warn, "  No source data")
			}
			for _, row := range strings.Split(m.sources, "\n") {
				add(sourceColor(row), row)
			}
			add(dim, "  * selected  + combined  - unused  x false  ? unusable  ~ unstable")
			add(dim, "  # local reference   ^ NTP server   = peer   Reach in octal")
		} else {
			pair(cyan, "NTP  /  CHRONY", "GNSS  /  GPSD")
			left, right := make([]string, 6), make([]string, 6)
			if m.ok {
				left = []string{
					"NTP − system  " + duration(n.correction),
					"Last offset   " + duration(n.last),
					"RMS offset    " + duration(n.rms),
					fmt.Sprintf("Frequency     %+.3f ppm", n.freq),
					fmt.Sprintf("Skew          %.3f ppm", n.skew),
					"Dispersion    " + duration(n.dispersion)}
			} else {
				left[0] = "Waiting for chronyc"
			}
			right[0] = "No recent fix"
			if now.Sub(m.fixAt) < 5*time.Second && m.fix.Mode >= 2 {
				right[0] = fmt.Sprintf("Fix           %dD", m.fix.Mode)
				if m.fix.LeapSeconds != nil {
					right[0] += fmt.Sprintf("  GPS−UTC %d s", *m.fix.LeapSeconds)
				}
				if t, err := time.Parse(time.RFC3339Nano, m.fix.Time); err == nil {
					right[1] = "GNSS time     " + t.UTC().Format("15:04:05 UTC")
				}
			}
			if now.Sub(m.skyAt) < 6*time.Second {
				right[2] = fmt.Sprintf("Satellites    %d / %d used", m.sky.USat, m.sky.NSat)
				right[3] = fmt.Sprintf("HDOP / VDOP   %.2f / %.2f", m.sky.HDOP, m.sky.VDOP)
				right[4] = fmt.Sprintf("TDOP  %.2f", m.sky.TDOP)
			}
			if m.accuracy.fresh(now) {
				right[4] = fmt.Sprintf("%-15stAcc %d ns", right[4], m.accuracy.ns)
			}
			right[5] = "PPS           missing"
			if pulse {
				right[5] = "PPS           " + m.pulse.Device
			}
			for i, l := range left {
				c := white
				if i == 5 {
					c = color
				}
				pair(c, l, right[i])
			}
			pair(violet, "PTP  /  ETH0", "PHC  /  PHC2SYS")
			pair(white, "Port          "+p.role, "Service       "+p.servo)
			if p.rms != "" {
				pair(white, "RMS / max     "+p.rms+" / "+p.max+" ns", "Frequency     "+p.freq+" ppb")
				delay := "Delay         " + p.delay + " ns"
				if ns, err := strconv.ParseInt(p.delay, 10, 64); err == nil {
					width := w/2 - 3
					if extended := withLightDistance(delay, ns, width); extended != delay {
						delay = extended
					} else {
						delay = withLightDistance("Delay  "+p.delay+" ns", ns, width)
					}
				}
				pair(white, delay, "Source        system clock")
			} else {
				add(warn, "  No recent PHC statistics")
			}
			if pulse {
				offset := m.pulse.offset()
				line := fmt.Sprintf("  PPS  /  system − reference  %+d ns  ·  %d pulses", offset, smaller(w-4, len(m.history)))
				add(cyan, withLightDistance(line, offset, w))
				for _, row := range spark(m.history, w-4) {
					add(green, "  "+row)
				}
			} else {
				add(warn, "  PPS  /  no recent pulse from GPSD")
			}
			if m.ok && h >= 24 {
				pair(dim, "Root delay      "+duration(n.delay), fmt.Sprintf("Residual      %+.3f ppm", n.residual))
				pair(dim, "Reference time  "+n.stamp.UTC().Format("15:04:05 UTC"), fmt.Sprintf("Interval      %.1f s", n.interval))
			}
			if h >= 29 && m.sources != "" {
				add(cyan, "  SOURCES  /  CHRONY")
				for _, s := range strings.Split(m.sources, "\n") {
					if len(lines) >= h-1 {
						break
					}
					add(sourceColor(s), s)
				}
			}
		}
		for len(lines) < h-1 && ansi {
			add(dim, "")
		}
		if len(lines) >= h {
			lines = lines[:h-1]
		}
		if ansi {
			tabs := []string{"1 Overview", "2 Sources", "3 Signals", "4 Position", "5 Map", "6 Stats"}
			tabs[page] = "[" + tabs[page] + "]"
			footer := "  " + strings.Join(tabs, " ") + "  ?  q Quit"
			if page == 4 && w >= 96 {
				footer = "  " + strings.Join(tabs, " ") + "  hjkl Pan   g GPS   ?   q Quit"
			}
			if m.help {
				footer = "  Esc  Close help     q  Quit"
			}
			if m.themeUnsaved || m.clockUnsaved {
				footer = "  Could not save settings. Check config directory permissions.  q Quit"
			}
			add(bar, footer)
		}
	}
	if ansi {
		return strings.Join(lines[:smaller(len(lines), h)], "\r\n") + "\033[J"
	}
	return strings.Join(lines, "\n")
}

func smaller(a, b int) int {
	if a < b {
		return a
	}
	return b
}
