package main

import "time"

var sequences = map[string]string{
	"[A": "up", "[B": "down", "[C": "right", "[D": "left",
	"OA": "up", "OB": "down", "OC": "right", "OD": "left",
	"[5~": "up", "[6~": "down", "[Z": "left",
	"[H": "home", "OH": "home", "[1~": "home", "[7~": "home",
	"[F": "end", "OF": "end", "[4~": "end", "[8~": "end",
	"[[A": "?", "OP": "?", "[11~": "?",
}

// An isolated Escape and the start of an arrow key share a byte.
// Allow for sequence fragments arriving separately through SSH.
func decodeKeys(raw <-chan byte, out chan<- string) {
	defer close(out)
	var seq string
	var timeout <-chan time.Time
	for {
		select {
		case <-timeout:
			if seq == "" {
				out <- "escape"
			}
			timeout = nil
		case b, ok := <-raw:
			if !ok {
				return
			}
			if b == 27 {
				seq = ""
				timeout = time.After(150 * time.Millisecond)
				continue
			}
			if timeout == nil || b == 3 {
				out <- string(b)
				continue
			}
			seq += string(b)
			if seq == "[" || seq == "[[" || seq == "O" {
				continue
			}
			if (b >= 0x40 && b <= 0x7e) || len(seq) >= 24 {
				if key := sequences[seq]; key != "" {
					out <- key
				}
				timeout = nil
			}
		}
	}
}

type navigation struct {
	center                    *mapCenter
	hideLabels                bool
	themeIndex                int
	localClock                bool
	period                    int
	zoom                      int
	tab, satPage              int
	help, strongest, usedOnly bool
}

func (n *model) press(key string) {
	if n.tab == 4 && !n.help {
		switch key {
		case "h", "j", "k", "l":
			n.panMap(key)
			return
		case "g", "home":
			n.center = nil
			return
		}
	}
	if key == "l" || key == "L" {
		n.localClock = !n.localClock
		return
	}
	if key == "t" || key == "T" {
		step := 1
		if key == "T" {
			step = -1
		}
		n.themeIndex = (n.themeIndex + step + len(themes)) % len(themes)
		return
	}
	if key == "?" || key == "h" {
		n.help = !n.help
		return
	}
	if key == "escape" {
		n.help = false
		return
	}
	if n.help {
		return
	}
	switch key {
	case "1", "2", "3", "4", "5", "6":
		n.tab = int(key[0] - '1')
	case "right", "\t", " ":
		n.tab = (n.tab + 1) % 6
	case "left":
		n.tab = (n.tab + 5) % 6
	case "down", "j", "J":
		if n.tab == 2 {
			n.satPage++
		} else if n.tab == 5 {
			n.period = (n.period + 1) % len(ranges)
		} else {
			n.tab = (n.tab + 1) % 6
		}
	case "up", "k", "K":
		if n.tab == 2 {
			n.satPage--
		} else if n.tab == 5 {
			n.period = (n.period + len(ranges) - 1) % len(ranges)
		} else {
			n.tab = (n.tab + 5) % 6
		}
	case "n", "N":
		if n.tab == 4 {
			n.hideLabels = !n.hideLabels
		}
	case "+", "=":
		if n.tab == 4 && n.zoom < len(mapSpans)-3 {
			n.zoom++
		}
	case "-":
		if n.tab == 4 && n.zoom > -2 {
			n.zoom--
		}
	case "d", "D":
		if n.tab == 4 {
			n.zoom = 5
		}
	case "0":
		n.zoom = 0
		n.center = nil
	case "home":
		n.satPage = 0
	case "end":
		n.satPage = -1
	case "s", "S":
		if n.tab == 2 {
			n.strongest = !n.strongest
			n.satPage = 0
		}
	case "u", "U":
		if n.tab == 2 {
			n.usedOnly = !n.usedOnly
			n.satPage = 0
		}
	}
}

func showHelp(add func(string, string)) {
	add(cyan, "  KEYBOARD  /  Navigation")
	for _, line := range []string{
		"1 2 3 4 5 6       Overview, Sources, Signals, Position, Map, Statistics",
		"↑  ↓              Statistics time range",
		"←  →              Previous / next tab",
		"Tab / Shift+Tab   Next / previous tab",
		"Space             Next tab        L  UTC / local time (saved)",
		"t / T             Next / previous theme (saved)",
		"+ / - / 0         Map zoom in / out / reset     d  Local   n  Names",
		"h j k l           Map west / south / north / east    g  Follow GPS",
		"?  F1             Toggle help (also h outside Map)",
		"Esc               Close help",
		"q  Ctrl+C         Quit TIM",
	} {
		add(white, "  "+line)
	}
	add(cyan, "  SIGNALS  /  Satellites")
	for _, line := range []string{
		"↑  ↓  or  k  j    Previous / next satellite page",
		"PgUp / PgDn       Previous / next satellite page",
		"Home / End        First / last satellite page",
		"s                 Toggle strongest first / used first",
		"u                 Toggle used satellites only / all",
	} {
		add(white, "  "+line)
	}
}
