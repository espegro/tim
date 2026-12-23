package main

import (
	"fmt"
	"os"
	"strings"
)

const (
	violet = "95"
	blue   = "94"
	red    = "91"
	sea    = "34"
	land   = "32"
)

type swatch struct{ index, r, g, b int }

var palette = map[string]swatch{
	white: {253, 221, 232, 244}, dim: {246, 149, 168, 191}, cyan: {81, 88, 210, 255},
	green: {79, 75, 227, 171}, warn: {221, 255, 204, 97}, red: {203, 255, 97, 109},
	violet: {177, 194, 148, 255}, blue: {111, 131, 171, 255},
	building: {138, 161, 132, 123}, forest: {22, 16, 69, 57}, town: {60, 79, 82, 111}, road: {222, 255, 209, 108},
	sea: {17, 12, 41, 71}, land: {29, 33, 105, 92},
}

func detectColor(term, ct string, disabled bool) string {
	term = strings.ToLower(term)
	if disabled || term == "dumb" {
		return "none"
	}
	if strings.Contains(term, "direct") || ct == "truecolor" || ct == "24bit" {
		return "truecolor"
	}
	if strings.Contains(term, "256") {
		return "256"
	}
	return "16"
}

func terminalColors() string {
	return detectColor(os.Getenv("TERM"), strings.ToLower(os.Getenv("COLORTERM")), os.Getenv("NO_COLOR") != "")
}

func colorCode(mode, key string, bg bool) string {
	c := palette[key]
	code := 38
	if bg {
		code = 48
	}
	if mode == "truecolor" || mode == "256" {
		return extendedColor(mode, code, c)
	}
	if bg {
		if key == forest {
			return "42"
		}
		if key == land {
			return "100"
		}
		if key == building {
			return "47"
		}
		return "4" + key[len(key)-1:]
	}
	return key
}

func paint(mode, key string) string {
	if mode == "none" {
		return ""
	}
	if key == bar {
		if mode == "16" || mode == "" {
			return "\033[" + bar + "m"
		}
		return "\033[1;30;" + colorCode(mode, cyan, true) + "m"
	}
	return "\033[" + colorCode(mode, key, false) + "m"
}

type theme struct {
	name   string
	bg     swatch
	colors map[string]swatch
	ansi   map[string]string
}

// Keep status colors recognizable and map terrain consistent across themes.
var themes = []theme{
	{name: "classic"},
	{
		name: "amber", bg: swatch{232, 24, 17, 9},
		colors: map[string]swatch{
			white: {230, 255, 231, 185}, dim: {180, 193, 158, 110}, cyan: {215, 255, 171, 65},
			blue: {221, 255, 208, 93}, violet: {209, 255, 136, 82}, green: {150, 173, 223, 130},
		},
		ansi: map[string]string{cyan: "93", blue: "93", violet: "33"},
	},
	{
		name: "aurora", bg: swatch{233, 6, 24, 27},
		colors: map[string]swatch{
			white: {194, 212, 249, 239}, dim: {109, 125, 178, 165}, cyan: {85, 75, 241, 178},
			blue: {87, 112, 240, 255}, violet: {147, 177, 165, 255}, green: {119, 150, 247, 128},
		},
		ansi: map[string]string{cyan: "92", blue: "96", violet: "94"},
	},
	{
		name: "dusk", bg: swatch{234, 27, 21, 46},
		colors: map[string]swatch{
			white: {255, 244, 231, 255}, dim: {146, 179, 160, 201}, cyan: {177, 211, 151, 255},
			blue: {212, 255, 141, 198}, violet: {117, 132, 201, 255}, green: {121, 135, 231, 175},
		},
		ansi: map[string]string{cyan: "95", blue: "95", violet: "96"},
	},
}

func (t theme) paint(mode, key string) string {
	if mode == "none" {
		return ""
	}
	if t.name == "classic" {
		return paint(mode, key)
	}
	header := key == bar
	if header {
		key = cyan
	}
	if mode == "16" || mode == "" {
		fg := t.ansi[key]
		if fg == "" {
			fg = key
		}
		if header {
			return "\033[1;30;10" + fg[1:] + "m"
		}
		return "\033[" + fg + ";40m"
	}
	c, ok := t.colors[key]
	if !ok {
		c = palette[key]
	}
	if header {
		return "\033[1;30;" + extendedColor(mode, 48, c) + "m"
	}
	return "\033[" + extendedColor(mode, 38, c) + ";" + extendedColor(mode, 48, t.bg) + "m"
}
func extendedColor(mode string, code int, c swatch) string {
	if mode == "truecolor" {
		return fmt.Sprintf("%d;2;%d;%d;%d", code, c.r, c.g, c.b)
	}
	return fmt.Sprintf("%d;5;%d", code, c.index)
}
