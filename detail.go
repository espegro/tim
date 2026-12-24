package main

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"io"
	"math"
	"sync"
)

// OSM data © OpenStreetMap contributors, ODbL. See maps/detail.py.
//
//go:embed maps/detail.gz
var localData []byte

const side = 2048

type layer struct {
	North, West, Width float64
	Places             []city
	cells              []byte
}

var local struct {
	sync.Once
	layers []layer
}

func readLayers() {
	z, err := gzip.NewReader(bytes.NewReader(localData))
	if err != nil {
		return
	}
	defer z.Close()
	data, err := io.ReadAll(z)
	if err != nil {
		return
	}
	header, body, ok := bytes.Cut(data, []byte{'\n'})
	var layers []layer
	if !ok || json.Unmarshal(header, &layers) != nil || len(body) != len(layers)*side*side {
		return
	}
	for i := range layers {
		layers[i].cells = body[:side*side]
		body = body[side*side:]
	}
	local.layers = layers
}

func localLayer(lat, lon, dx, dy float64, w, h int) *layer {
	local.Do(readLayers)
	for i := range local.layers {
		l := &local.layers[i]
		if math.Abs(lon-l.West-l.Width/2)+dx*float64(w+1)/2 <= l.Width/2 &&
			math.Abs(lat-l.North+l.Width/4)+dy*float64(h+1) <= l.Width/4 {
			return l
		}
	}
	return nil
}

const (
	forest   = "92"
	town     = "36"
	building = "90"
	road     = "93"
)

// Each terminal cell holds a 2 by 4 braille mask for thin roads and streams.
// Majority sampling keeps the background legible when zooming out.
func (l *layer) tile(lat, lon, dx, dy, span float64) (string, string, rune) {
	k := float64(side) / l.Width
	x0, x1 := (lon-l.West-dx/2)*k, (lon-l.West+dx/2)*k
	y0, y1 := (l.North-lat-dy)*2*k, (l.North-lat+dy)*2*k
	return sample(l.cells, side, x0, x1, y0, y1, span)
}

func sample(cells []byte, stride int, x0, x1, y0, y1, span float64) (string, string, rune) {
	x1 = math.Max(x1, x0+1)
	y1 = math.Max(y1, y0+1)
	var area [5]int
	var masks [11]rune
	var quarters [4][5]int
	dots := [4][2]rune{{1, 8}, {2, 16}, {4, 32}, {64, 128}}
	for y := int(y0); y < int(y1) && y < len(cells)/stride; y++ {
		if y < 0 {
			continue
		}
		row := cells[y*stride : (y+1)*stride]
		iy := smaller(3, maxInt(0, int((float64(y)-y0+.5)*4/(y1-y0))))
		for x := int(x0); x < int(x1) && x < stride; x++ {
			if x < 0 {
				continue
			}
			v := row[x]
			ix := smaller(1, maxInt(0, int((float64(x)-x0+.5)*2/(x1-x0))))
			if v < 5 {
				area[v]++
				quarters[iy/2*2+ix][v]++
				continue
			}
			if v == 6 && span > 3 || v == 7 && span > 30 {
				continue
			}

			masks[v] |= dots[iy][ix]
		}
	}
	idx := 0
	for i := 1; i < 5; i++ {
		if area[i] > area[idx] {
			idx = i
		}
	}
	terrain := [...]string{land, forest, town, sea, building}
	bg := terrain[idx]
	if masks[10] != 0 {
		return violet, bg, 0x2800 + masks[10]
	}
	roads := masks[6] | masks[7] | masks[8] | masks[9]
	if roads != 0 {
		fg := road
		if masks[9] != 0 {
			fg = red
		} else if masks[7]|masks[8] == 0 {
			fg = dim
		}
		return fg, bg, 0x2800 + roads
	}
	if masks[5] != 0 {
		return cyan, bg, 0x2800 + masks[5]
	}
	// Use the second terrain color for boundaries and small footprints.
	var mask [5]int
	second := idx
	for q, counts := range quarters {
		v := idx
		for i, n := range counts {
			if n > counts[v] {
				v = i
			}
		}
		if counts[4] > 0 && span <= 1 {
			v = 4
		}
		if v != idx {
			mask[v] |= 1 << q
			if area[v] > area[second] || second == idx || v == 4 {
				second = v
			}
		}
	}
	if mask[second] != 0 {
		return terrain[second], bg, quadrants[mask[second]]
	}
	return bg, bg, ' '
}
