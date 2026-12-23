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

// Two latitude samples per terminal cell approximate a 1:2 character aspect.
func (m model) mapLines(now time.Time, w, h int, mode string) []string {
	f := m.fix
	if now.Sub(m.fixAt) >= 5*time.Second || f.Mode < 2 || f.Lat == nil || f.Lon == nil {
		return []string{"  MAP  /  Waiting for a fresh GPSD fix"}
	}
	atlas.Do(loadAtlas)
	if !atlas.ready {
		return []string{"  Map data unavailable"}
	}
	lat, lon := *f.Lat, *f.Lon
	span := mapSpans[m.zoom+2]
	if span <= 60 {
		h = smaller(h, w/2+2)
	}
	dx := span / float64(w) / 111.2
	dy := dx
	dx /= math.Max(.15, math.Cos(lat*math.Pi/180))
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
				dx = dy / math.Max(.15, math.Cos(lat*math.Pi/180))
				if status == "" {
					status = "Built-in"
				}
			}
		}
	}
	cx, cy := w/2, (h-2)/2
	header := fmt.Sprintf("  N ↑   %+.5f°  %+.5f°    ~%g km across   −/+   %s", lat, lon, span, status)
	lines := []string{themes[m.themeIndex].paint(mode, cyan) + fit(header, w)}
	grid := make([][]rune, h-2)
	for y := range grid {
		grid[y] = make([]rune, w)
	}
	grid[cy][cx] = '◉'
	labels := 0
	cities := atlas.cities
	if online != nil {
		cities = online.places
	} else if detail != nil {
		cities = detail.Places
	}
	for _, c := range cities {
		if (detail != nil || online != nil) && (span > 20 && c.Rank > 3 || span > 5 && c.Rank > 5) {
			continue
		}
		x := cx + int(math.Round(math.Remainder(c.Lon-lon, 360)/dx))
		y := cy - int(math.Round((c.Lat-lat)/(2*dy)))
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
		if c.Rank == 7 {
			grid[y][x] = '▲'
		}
		copy(grid[y][start:], name)
		labels++
		if labels >= w*len(grid)/95 {
			break
		}
	}
	styles := map[[2]string]string{}
	for _, fg := range []string{white, warn, land, sea, forest, town, building, road, cyan} {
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
			var top, bottom bool
			if detail == nil && online == nil {
				top, bottom = isLand(a+dy/2, b), isLand(a-dy/2, b)
			}
			fg, bg := sea, sea
			if top {
				fg = land
			}
			if bottom {
				bg = land
			}
			if detail != nil || online != nil {
				var symbol rune
				if online != nil {
					fg, bg, symbol = online.tile(a, b, dx, dy, span)
				} else {
					fg, bg, symbol = detail.tile(a, b, dx, dy, span)
				}
				if ch == '◉' {
					fg = warn
				} else if ch != 0 {
					fg = white
				} else {
					ch = symbol
					if mode == "none" && ch == ' ' {
						ch = map[string]rune{land: ' ', forest: '░', town: '▒', building: '█', sea: '~'}[bg]
					}
				}
			} else if ch == '◉' {
				fg = warn
			} else if ch != 0 {
				fg = white
			} else if mode == "none" {
				ch = ' '
				if top && bottom {
					ch = '░'
				} else if top {
					ch = '▀'
				} else if bottom {
					ch = '▄'
				}
			} else {
				ch = '▀'
				if fg == bg {
					ch = ' '
				}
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
	lines = append(lines, themes[m.themeIndex].paint(mode, dim)+fit(legend, w))
	return lines
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
