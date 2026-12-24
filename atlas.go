package main

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed maps/land.gz
var coast []byte

//go:embed maps/cities.json
var places []byte

type city struct {
	Rank     int
	Name     string
	Lat, Lon float64
}

var atlas struct {
	sync.Once
	rows   [7200][]uint16
	cities []city
	ready  bool
}

func loadAtlas() {
	z, err := gzip.NewReader(bytes.NewReader(coast))
	if err != nil {
		return
	}
	defer z.Close()
	for i := range atlas.rows {
		var n uint16
		if binary.Read(z, binary.LittleEndian, &n) != nil {
			return
		}
		atlas.rows[i] = make([]uint16, n)
		if binary.Read(z, binary.LittleEndian, atlas.rows[i]) != nil {
			return
		}
	}
	atlas.ready = json.Unmarshal(places, &atlas.cities) == nil
}

func isLand(lat, lon float64) bool {
	if lat >= 90 || lat <= -90 {
		return false
	}
	row := atlas.rows[smaller(7199, int((90-lat)*40))]
	x := (math.Remainder(lon, 360) + 180) * 40
	return sort.Search(len(row), func(i int) bool { return float64(row[i]) > x })%2 == 1
}

var mapSpans = []float64{3600, 1800, 900, 360, 180, 60, 25, 10, 5, 2, 1, .5}

// Unicode quadrant blocks, indexed by top left, top right, bottom left, bottom right.
var quadrants = []rune(" ▘▝▀▖▌▞▛▗▚▐▜▄▙▟█")

// A nil center follows the receiver. Panning pins a geographic point so
// zooming, resizing and incoming fixes leave the viewport in place.
type mapCenter struct{ lat, lon float64 }

func (m model) mapPosition() (float64, float64) {
	if m.center != nil {
		return m.center.lat, m.center.lon
	}
	return *m.fix.Lat, *m.fix.Lon
}

func longitudeScale(lat float64) float64 {
	return math.Max(.15, math.Cos(lat*math.Pi/180))
}

func (m *model) panMap(key string) {
	if m.fix.Mode < 2 || m.fix.Lat == nil || m.fix.Lon == nil || time.Since(m.fixAt) >= 5*time.Second {
		return
	}
	lat, lon := m.mapPosition()
	step := mapSpans[m.zoom+2] / 16 / 111.2
	switch key {
	case "h":
		lon -= step / longitudeScale(lat)
	case "l":
		lon += step / longitudeScale(lat)
	case "j":
		lat -= step
	case "k":
		lat += step
	}
	m.center = &mapCenter{math.Max(-90, math.Min(90, lat)), math.Remainder(lon, 360)}
}

func (m model) mapLines(now time.Time, w, h int, mode string) []string {
	f := m.fix
	if now.Sub(m.fixAt) >= 5*time.Second || f.Mode < 2 || f.Lat == nil || f.Lon == nil {
		return []string{"  MAP  /  Waiting for a fresh GPSD fix"}
	}
	atlas.Do(loadAtlas)
	if !atlas.ready {
		return []string{"  Map data unavailable"}
	}
	lat, lon := m.mapPosition()
	span := mapSpans[m.zoom+2]
	if span <= 60 {
		h = smaller(h, w/2+2)
	}
	dx := span / float64(w) / 111.2
	dy := dx
	dx /= longitudeScale(lat)
	var detail *layer
	var online *mosaic
	status := ""
	if span <= 60 {
		status = m.mapStatus
		if m.tiles != nil && m.tiles.region == visible(lat, lon, span, w, h-2) {
			online = m.tiles
		} else {
			detail = localLayer(lat, lon, dx, dy, w, h-2)
			if detail == nil {
				span = 180
				dy = span / float64(w) / 111.2
				dx = dy / longitudeScale(lat)
				if status == "" {
					status = "Built-in"
				}
			}
		}
	}
	cx, cy := w/2, (h-2)/2
	if detail != nil && status == "" {
		status = "Built-in"
	}
	heading := "N ↑"
	if m.center != nil {
		heading = "PAN  g GPS"
	}
	header := fmt.Sprintf("  %s  %+.5f°  %+.5f°  ~%g km across  −/+  %s", heading, lat, lon, span, status)

	header = strings.TrimRight(header, " ")
	if ruler := mapRuler(span, w); len([]rune(header+ruler))+2 <= w {
		header = fit(header, w-len([]rune(ruler))) + ruler
	}
	lines := []string{themes[m.themeIndex].paint(mode, cyan) + fit(header, w)}
	grid := make([][]rune, h-2)
	for y := range grid {
		grid[y] = make([]rune, w)
	}
	project := func(a, b float64) (int, int) {
		return cx + int(math.Round(math.Remainder(b-lon, 360)/dx)), cy - int(math.Round((a-lat)/(2*dy)))
	}
	if m.center != nil {
		grid[cy][cx] = '┼'
	}
	gx, gy := project(*f.Lat, *f.Lon)
	gpsVisible := gx >= 0 && gx < w && gy >= 0 && gy < len(grid)
	if gpsVisible {
		grid[gy][gx] = '◉'
	}
	labels := 0
	cities := atlas.cities
	if online != nil {
		cities = online.places
	} else if detail != nil {
		cities = detail.Places
	}
	if m.hideLabels {
		cities = nil
	}
	seen := make(map[string]bool)
	for _, c := range cities {
		if c.Rank == 8 && (span > 2 || seen[c.Name]) {
			continue
		}
		if (detail != nil || online != nil) && (span > 20 && c.Rank > 3 || span > 5 && c.Rank > 5) {
			continue
		}
		x, y := project(c.Lat, c.Lon)
		if x < 0 || x >= w || y < 0 || y >= len(grid) || (x == cx && y == cy) {
			continue
		}
		name := []rune(c.Name)
		start := x + 1
		if x+len(name) >= w || (x < cx && x+len(name) >= cx-1) {
			start = x - len(name)
		}
		if start < 0 || start+len(name) > w {
			continue
		}
		free := true
		for i := 0; i < w; i++ {
			if grid[y][i] != 0 && i >= smaller(x, start)-1 && i <= maxInt(x, start+len(name)-1)+1 {
				free = false
				break
			}
		}
		if !free {
			continue
		}
		grid[y][x] = '•'
		if c.Rank == 8 {
			grid[y][x] = '·'
			seen[c.Name] = true
		}
		if c.Rank == 7 {
			grid[y][x] = '▲'
		}
		copy(grid[y][start:], name)
		labels++
		if labels >= w*len(grid)/95 {
			break
		}
	}
	picture := m.graphic != nil && mode != "none" && len(grid) <= 160
	if picture {
		m.graphic.next = kittyImage(renderTerrain(w, len(grid), lat, lon, dx, dy, span, detail, online), w, len(grid))
		picture = m.graphic.next != ""
	}
	styles := map[[2]string]string{}
	for _, fg := range []string{white, warn, land, sea, forest, town, building, road, cyan, violet, dim, red} {
		for _, bg := range []string{land, sea, forest, town, building} {
			styles[[2]string{fg, bg}] = "\033[" + colorCode(mode, fg, false) + ";" + colorCode(mode, bg, true) + "m"
		}
	}
	for y, row := range grid {
		var line strings.Builder
		last := ""
		for x, ch := range row {
			a := lat - 2*float64(y-cy)*dy
			b := lon + float64(x-cx)*dx
			fg, bg := land, sea
			if picture {
				if ch == 0 {
					if last != "" {
						line.WriteString("\033[0m")
						last = ""
					}
					line.WriteByte(' ')
					continue
				}
			} else if online != nil || detail != nil {
				var symbol rune
				if online != nil {
					fg, bg, symbol = online.tile(a, b, dx, dy, span)
				} else {
					fg, bg, symbol = detail.tile(a, b, dx, dy, span)
				}
				if ch == 0 {
					ch = symbol
					if mode == "none" && (ch == ' ' || ch >= '▀' && ch <= '▟' && fg != building) {
						ch = map[string]rune{land: ' ', forest: '░', town: '▒', building: '█', sea: '~'}[bg]
					}
				}
			} else if ch == 0 {
				mask := 0
				for i := 0; i < 4; i++ {
					if isLand(a+(.5-float64(i/2))*dy, b+(float64(i%2)-.5)*dx/2) {
						mask |= 1 << i
					}
				}
				ch = quadrants[mask]
				if mask == 15 {
					if mode == "none" {
						ch = '░'
					} else {
						ch = ' '
						bg = land
					}
				}
			}
			if row[x] != 0 {
				fg = white
				if row[x] == '◉' {
					fg = warn
				}
				if picture || detail == nil && online == nil || bg == building {
					bg = sea
				}
			}
			if mode == "16" && ch >= '▀' && ch <= '▟' {
				// Match terrain foregrounds to the ANSI backgrounds in colorCode.
				fg = map[string]string{forest: land, land: building, building: dim, sea: sea, town: town}[fg]
			}
			if mode != "none" {
				style := styles[[2]string{fg, bg}]
				if style != last {
					line.WriteString(style)
					last = style
				}
			}
			line.WriteRune(ch)
		}
		lines = append(lines, line.String())
	}
	legend := "  ◉ GPS fix   • City   Natural Earth 1:10m   d Local map"
	if detail != nil {
		legend = "  ◉ GPS  • Place  ▲ Peak  ⠶ Road  © OpenStreetMap contributors  ODbL"
	}
	if online != nil {
		legend = "  ◉ GPS   OpenFreeMap   © OpenMapTiles   © OpenStreetMap contributors"
	}
	if !gpsVisible {
		legend = strings.Replace(legend, "◉ GPS", "g GPS", 1)
	}
	lines = append(lines, themes[m.themeIndex].paint(mode, dim)+fit(legend, w))
	return lines
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// Select a round distance and show it only when the header has space.
func mapRuler(span float64, w int) string {
	metres := span * 1000 / float64(w)
	unit := math.Pow10(int(math.Floor(math.Log10(12 * metres))))
	distance := unit
	for _, factor := range []float64{2, 5, 10} {
		if factor*unit <= 12*metres {
			distance = factor * unit
		}
	}
	bar := "├" + strings.Repeat("─", int(math.Round(distance/metres))-1) + "┤"
	if distance >= 1000 {
		return fmt.Sprintf("%s %g km ", bar, distance/1000)
	}
	return fmt.Sprintf("%s %g m ", bar, distance)
}
