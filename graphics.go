package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
)

const mapColumns = 240

func kittyTerminal() bool {
	if os.Getenv("TMUX") != "" || os.Getenv("STY") != "" {
		return false
	}
	switch os.Getenv("TERM") {
	case "xterm-kitty", "xterm-ghostty":
		return true
	}
	return false
}

// Only remove TIM's own image. A negative z-index keeps terminal labels on top.
type mapGraphic struct{ current, next string }

func (g *mapGraphic) clear() string {
	if g.current == "" {
		return ""
	}
	g.current = ""
	return "\033_Ga=d,d=I,i=5523789,q=2\033\\"
}

func (g *mapGraphic) update(frame string) string {
	if g.current == g.next {
		return frame
	}
	remove := g.clear()
	g.current = g.next
	return remove + frame + g.current
}

// Direct transfer works across SSH without a shared filesystem. The first
// four rows contain the title, clocks, timing details and map header.
func kittyImage(img image.Image, w, h int) string {
	var buf bytes.Buffer
	if png.Encode(&buf, img) != nil {
		return ""
	}
	data := base64.StdEncoding.EncodeToString(buf.Bytes())
	var out strings.Builder
	fmt.Fprintf(&out, "\0337\033[5;1H\033_Ga=T,f=100,i=5523789,z=-1,C=1,c=%d,r=%d,q=2,", w, h)
	for len(data) > 4096 {
		out.WriteString("m=1;" + data[:4096] + "\033\\\033_Gq=2,")
		data = data[4096:]
	}
	out.WriteString("m=0;" + data + "\033\\\0338")
	return out.String()
}

var mapColors = color.Palette{
	color.RGBA{41, 66, 68, 255}, color.RGBA{22, 81, 66, 255}, color.RGBA{68, 78, 97, 255},
	color.RGBA{12, 40, 73, 255}, color.RGBA{160, 154, 141, 255}, color.RGBA{65, 173, 219, 255},
	color.RGBA{158, 165, 177, 255}, color.RGBA{228, 198, 142, 255}, color.RGBA{255, 187, 93, 255},
	color.RGBA{255, 144, 75, 255}, color.RGBA{198, 151, 220, 255},
}

// Sample the original terrain at six by twelve pixels per character.
// Keep narrow features when multiple source pixels fall in one output pixel.
func renderTerrain(w, h int, lat, lon, dx, dy, span float64, detail *layer, online *mosaic) *image.Paletted {
	const scale = 6
	width, height := w*scale, h*scale*2
	img := image.NewPaletted(image.Rect(0, 0, width, height), mapColors)
	left := lon - (float64(w/2)+.5)*dx
	north := lat + (float64(h/2)+.5)*2*dy
	var cells []byte
	var stride int
	var project func(float64, float64) (float64, float64)
	switch {
	case online != nil:
		cells, stride = online.cells, online.stride
		project = func(a, b float64) (float64, float64) {
			x, y := mercator(a, b, online.z)
			return (x - float64(online.x0)) * tileSize, (y - float64(online.y0)) * tileSize
		}
	case detail != nil:
		cells, stride = detail.cells, side
		project = func(a, b float64) (float64, float64) {
			return (b - detail.West) * side / detail.Width, (detail.North - a) * 2 * side / detail.Width
		}
	default:
		for y := 0; y < height; y++ {
			a := north - (float64(y)+.5)*dy/scale
			for x := 0; x < width; x++ {
				if !isLand(a, left+(float64(x)+.5)*dx/scale) {
					img.Pix[y*width+x] = 3
				}
			}
		}
		return img
	}
	xs := make([]int, width+1)
	for i := range xs {
		x, _ := project(lat, left+float64(i)*dx/scale)
		xs[i] = smaller(stride-1, maxInt(0, int(x)))
	}
	for y := 0; y < height; y++ {
		_, a := project(north-float64(y)*dy/scale, lon)
		_, b := project(north-float64(y+1)*dy/scale, lon)
		for x := 0; x < width; x++ {
			var v byte
			for j := maxInt(0, int(a)); j < maxInt(int(a)+1, int(b)) && j < len(cells)/stride; j++ {
				for i := xs[x]; i < maxInt(xs[x]+1, xs[x+1]); i++ {
					p := cells[j*stride+i]
					if p == 6 && span > 5 || p == 4 && span > 10 {
						continue
					}
					if p > v {
						v = p
					}
				}
			}
			img.Pix[y*width+x] = v
		}
	}
	return img
}
