package main

import (
	"fmt"
	"math"
	"time"
)

// GPSD omits unavailable fields. Zero is a valid measurement.
type position struct {
	Lat, Lon, AltMSL, AltHAE, GeoidSep    *float64
	Eph, Epv, Speed, Track, Climb, MagVar *float64
	Ecefx, Ecefy, Ecefz                   *float64
}

func dms(degrees float64, positive, negative string) string {
	hemisphere := positive
	if degrees < 0 {
		hemisphere = negative
	}
	cs := int(math.Round(math.Abs(degrees) * 360000))
	return fmt.Sprintf("%d°%02d′%05.2f″ %s", cs/360000, cs/6000%60, float64(cs%6000)/100, hemisphere)
}

func measurement(label string, v *float64, format string) string {
	value := "—"
	if v != nil {
		value = fmt.Sprintf(format, *v)
	}
	return fit(label, 15) + value
}

func (m *model) recordHeight(r report, now time.Time) {
	if now.Sub(m.fixAt) >= 5*time.Second {
		m.heights = nil
	}
	if r.Mode != 3 || r.AltMSL == nil {
		m.heights = nil
		return
	}
	mm := int64(math.Round(*r.AltMSL * 1000))
	if r.Time != "" && r.Time == m.fix.Time && len(m.heights) > 0 {
		m.heights[len(m.heights)-1] = mm
		return
	}
	m.heights = append(m.heights, mm)
	if len(m.heights) > 120 {
		m.heights = m.heights[1:]
	}
}

func (m model) showPosition(now time.Time, w int, add func(string, string), pair func(string, string, string)) {
	f := m.fix
	if now.Sub(m.fixAt) >= 5*time.Second || f.Mode < 2 || f.Lat == nil || f.Lon == nil {
		add(warn, "  POSITION  /  Waiting for a fresh GPSD fix")
		return
	}
	stamp := "—"
	if t, err := time.Parse(time.RFC3339Nano, f.Time); err == nil {
		stamp = t.UTC().Format("15:04:05 UTC")
	}
	pair(cyan, fmt.Sprintf("POSITION  /  WGS84  /  %dD", f.Mode), "FIX TIME  /  "+stamp)
	pair(green, measurement("Latitude", f.Lat, "%+.7f°"), dms(*f.Lat, "N", "S"))
	pair(green, measurement("Longitude", f.Lon, "%+.7f°"), dms(*f.Lon, "E", "W"))
	if f.Mode != 3 {
		f.AltMSL, f.AltHAE, f.Epv, f.Climb = nil, nil, nil, nil
		f.Ecefx, f.Ecefy, f.Ecefz = nil, nil, nil
	}
	pair(violet, "HEIGHT", "ESTIMATED ERROR")
	pair(white, measurement("Mean sea level", f.AltMSL, "%.2f m"), measurement("Horizontal", f.Eph, "%.2f m"))
	pair(white, measurement("Ellipsoid", f.AltHAE, "%.2f m"), measurement("Vertical", f.Epv, "%.2f m"))
	pair(white, measurement("Geoid sep.", f.GeoidSep, "%.2f m"), "")
	pair(blue, "MOTION", "EARTH-CENTERED XYZ  /  ECEF")
	pair(white, measurement("Ground speed", f.Speed, "%.2f m/s"), measurement("X", f.Ecefx, "%.2f m"))
	pair(white, measurement("True track", f.Track, "%.1f°"), measurement("Y", f.Ecefy, "%.2f m"))
	pair(white, measurement("Climb", f.Climb, "%+.2f m/s"), measurement("Z", f.Ecefz, "%.2f m"))
	pair(white, measurement("Mag. variation", f.MagVar, "%+.1f°"), "")
	if len(m.heights) > 1 && f.Mode == 3 {
		samples := m.heights[len(m.heights)-smaller(w-4, len(m.heights)):]
		mean, sd, span := stability(samples)
		deviations := make([]int64, len(samples))
		for i, v := range samples {
			deviations[i] = v - int64(math.Round(mean))
		}
		add(cyan, fmt.Sprintf("  MSL HEIGHT  /  %d fixes    Mean %.2f m    Std dev %.2f m", len(samples), mean/1000, sd/1000))
		for _, row := range spark(deviations, w-4) {
			add(green, "  "+row)
		}
		add(dim, fmt.Sprintf("  Relative to mean   ·   Peak-to-peak %.2f m", span/1000))
	}
}
