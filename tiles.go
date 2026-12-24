package main

import (
	"fmt"
	"math"
	"sort"
	"unicode"

	"github.com/paulmach/orb"
	"github.com/paulmach/orb/encoding/mvt"
)

// Web Mercator coordinates in fractional tiles, with unwrapped longitude.
func mercator(lat, lon float64, z int) (float64, float64) {
	n := math.Exp2(float64(z))
	return (lon + 180) / 360 * n, (1 - math.Asinh(math.Tan(lat*math.Pi/180))/math.Pi) * n / 2
}

type region struct{ z, x0, y0, x1, y1 int }

func visible(lat, lon, span float64, w, h int) region {
	if span > 60 || w < 1 || h < 1 || math.Abs(lat) > 85 {
		return region{}
	}
	dy := span / float64(w) / 111.2
	cos := math.Cos(lat * math.Pi / 180)
	dx := dy / cos
	z := smaller(14, int(math.Log2(40032*cos/span))+1)
	x0, y0 := mercator(lat+float64(h+1)*dy, lon-float64(w+1)*dx/2, z)
	x1, y1 := mercator(lat-float64(h+1)*dy, lon+float64(w+1)*dx/2, z)
	if y0 < 0 || y1 >= math.Exp2(float64(z)) || x1-x0 > 3 || y1-y0 > 3 {
		return region{}
	}
	return region{z, int(math.Floor(x0)), int(y0), int(math.Floor(x1)), int(y1)}
}

const tileSize = 512

type mosaic struct {
	region
	stride int
	cells  []byte
	places []city
	status string
}

func (a *mosaic) tile(lat, lon, dx, dy, span float64) (string, string, rune) {
	x0, y0 := mercator(lat+dy, lon-dx/2, a.z)
	x1, y1 := mercator(lat-dy, lon+dx/2, a.z)
	return sample(a.cells, a.stride, (x0-float64(a.x0))*tileSize, (x1-float64(a.x0))*tileSize, (y0-float64(a.y0))*tileSize, (y1-float64(a.y0))*tileSize, span)
}

type raster struct {
	pixels [tileSize * tileSize]byte
	scale  float64
}

func (r *raster) line(line orb.LineString, v byte) {
	for i := 1; i < len(line); i++ {
		x, y := line[i-1][0]*r.scale, line[i-1][1]*r.scale
		dx, dy := line[i][0]*r.scale-x, line[i][1]*r.scale-y
		steps := maxInt(1, int(math.Ceil(math.Max(math.Abs(dx), math.Abs(dy)))))
		if steps > 4*tileSize {
			continue
		}
		for j := 0; j <= steps; j++ {
			t := float64(j) / float64(steps)
			u, b := int(x+t*dx), int(y+t*dy)
			if u >= 0 && u < tileSize && b >= 0 && b < tileSize {
				p := &r.pixels[b*tileSize+u]
				if *p < v && !(v == 5 && *p == 3) {
					*p = v
				}
			}
		}
	}
}

// Even-odd scanline fill preserves holes in water and land polygons.
func (r *raster) polygon(poly orb.Polygon, v byte) {
	edges := map[int][]float64{}
	for _, ring := range poly {
		for i := 1; i < len(ring); i++ {
			a, b := ring[i-1], ring[i]
			if a[1] > b[1] {
				a, b = b, a
			}
			start := maxInt(0, int(math.Ceil(a[1]*r.scale-.5)))
			end := smaller(tileSize, int(math.Ceil(b[1]*r.scale-.5)))
			for y := start; y < end; y++ {
				x := a[0]*r.scale + (float64(y)+.5-a[1]*r.scale)*(b[0]-a[0])/(b[1]-a[1])
				edges[y] = append(edges[y], x)
			}
		}
	}
	for y, xs := range edges {
		sort.Float64s(xs)
		for i := 1; i < len(xs); i += 2 {
			end := smaller(tileSize, int(math.Round(xs[i])))
			for x := maxInt(0, int(math.Round(xs[i-1]))); x < end; x++ {
				p := &r.pixels[y*tileSize+x]
				if *p < v || v == 3 && *p == 5 {
					*p = v
				}
			}
		}
	}
}

func category(layer, class string) byte {
	switch layer {
	case "water":
		return 3
	case "waterway":
		return 5
	case "building":
		return 4
	case "landcover", "landuse":
		switch class {
		case "wood", "forest", "grass", "park":
			return 1
		case "residential", "commercial", "industrial":
			return 2
		}
	case "transportation":
		switch class {
		case "rail", "transit":
			return 10
		case "motorway", "trunk", "primary":
			return 9
		case "secondary":
			return 8
		case "tertiary":
			return 7
		case "minor", "service", "residential":
			return 6
		}
	}
	return 0
}

func (a *mosaic) draw(data []byte, x, y int) (err error) {
	// A malformed provider response must not terminate the clock display.
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("invalid map tile")
		}
	}()
	layers, err := mvt.Unmarshal(data)
	if err != nil || len(layers) == 0 {
		return fmt.Errorf("empty or invalid tile")
	}
	r := new(raster)
	for _, l := range layers {
		if l.Extent == 0 {
			continue
		}
		r.scale = tileSize / float64(l.Extent)
		for _, f := range l.Features {
			class, _ := f.Properties["class"].(string)
			if f.Properties["brunnel"] == "tunnel" {
				continue
			}
			if l.Name == "place" || l.Name == "mountain_peak" || l.Name == "transportation_name" {
				p, ok := f.Geometry.(orb.Point)
				if l.Name == "transportation_name" {
					kind := category("transportation", class)
					if a.z < 13 || kind < 6 || kind > 9 {
						continue
					}
					p, ok = roadAnchor(f.Geometry)
				}
				if !ok || p[0] < 0 || p[1] < 0 || p[0] >= float64(l.Extent) || p[1] >= float64(l.Extent) {
					continue
				}
				name, _ := f.Properties["name"].(string)
				if name == "" || len([]rune(name)) > 18 {
					continue
				}
				safe := true
				for _, ch := range name {
					if !unicode.IsPrint(ch) || ch > 0x052f || unicode.IsMark(ch) {
						safe = false
						break
					}
				}
				if !safe {
					continue
				}
				rank := 5
				switch class {
				case "city":
					rank = 0
				case "town":
					rank = 1
				case "village":
					rank = 2
				case "suburb":
					rank = 3
				}
				if l.Name == "mountain_peak" {
					rank = 7
				} else if l.Name == "transportation_name" {
					rank = 8
				}
				n := math.Exp2(float64(a.z))
				lon := (float64(x)+p[0]/float64(l.Extent))*360/n - 180
				lat := math.Atan(math.Sinh(math.Pi*(1-2*(float64(y)+p[1]/float64(l.Extent))/n))) * 180 / math.Pi
				a.places = append(a.places, city{rank, name, lat, lon})
				continue
			}
			v := category(l.Name, class)
			if v == 0 {
				continue
			}
			switch g := f.Geometry.(type) {
			case orb.Polygon:
				r.polygon(g, v)
			case orb.MultiPolygon:
				for _, p := range g {
					r.polygon(p, v)
				}
			case orb.LineString:
				r.line(g, v)
			case orb.MultiLineString:
				for _, line := range g {
					r.line(line, v)
				}
			}
		}
	}
	for i := 0; i < tileSize; i++ {
		start := ((y-a.y0)*tileSize+i)*a.stride + (x-a.x0)*tileSize
		copy(a.cells[start:], r.pixels[i*tileSize:(i+1)*tileSize])
	}
	return nil
}

// Anchor a street label halfway along its longest continuous segment.
func roadAnchor(g orb.Geometry) (orb.Point, bool) {
	var lines orb.MultiLineString
	switch v := g.(type) {
	case orb.LineString:
		lines = orb.MultiLineString{v}
	case orb.MultiLineString:
		lines = v
	}
	var best orb.Point
	var longest float64
	for _, line := range lines {
		for i := 1; i < len(line); i++ {
			a, b := line[i-1], line[i]
			length := math.Hypot(b[0]-a[0], b[1]-a[1])
			if length > longest {
				longest = length
				best = orb.Point{(a[0] + b[0]) / 2, (a[1] + b[1]) / 2}
			}
		}
	}
	return best, longest > 0
}
