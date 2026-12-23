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
	switch mode {
	case "truecolor":
		return fmt.Sprintf("%d;2;%d;%d;%d", code, c.r, c.g, c.b)
	case "256":
		return fmt.Sprintf("%d;5;%d", code, c.index)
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
