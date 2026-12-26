package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/term"
)

func poll[T any](interval time.Duration, read func() T) <-chan T {
	ch := make(chan T)
	go func() {
		for {
			ch <- read()
			time.Sleep(interval)
		}
	}()
	return ch
}

func main() {
	localClock := flag.Bool("local", savedLocalClock(), "show local time on the main clock (--local=false for UTC)")
	once := flag.Bool("once", false, "print a single snapshot")
	geo := flag.Bool("position", false, "open Position or include coordinates in a snapshot")
	color := flag.String("color", "auto", "auto, truecolor, 256, 16 or none")
	mapTab := flag.Bool("map", false, "open the position map")
	graphics := flag.String("graphics", "auto", "map display: auto, text or kitty")
	localMap := flag.Bool("local-map", false, "open the 10 km map")
	offline := flag.Bool("offline", false, "use only cached and built-in maps")
	cacheMB := flag.Int("cache-mb", 64, "maximum map cache size in MiB")
	statsTab := flag.Bool("stats", false, "open Statistics or include statistics and coordinates in a snapshot")
	noHistory := flag.Bool("no-history", false, "keep statistics in memory only")
	themeName := flag.String("theme", savedTheme(), "classic, amber, aurora or dusk")
	flag.Parse()
	if *graphics != "auto" && *graphics != "text" && *graphics != "kitty" {
		fmt.Fprintln(os.Stderr, "--graphics must be auto, text or kitty")
		os.Exit(2)
	}
	selected := themeIndex(*themeName)
	if selected < 0 {
		fmt.Fprintln(os.Stderr, "Unknown theme. Choose classic, amber, aurora or dusk.")
		os.Exit(2)
	}
	if *cacheMB < 1 || *cacheMB > 1048576 {
		fmt.Fprintln(os.Stderr, "-cache-mb must be between 1 and 1048576")
		os.Exit(2)
	}
	loader := mapLoader{cache: newCache(*offline, *cacheMB)}
	defer func() {
		if loader.cancel != nil {
			loader.cancel()
		}
	}()
	loader.cache.trim()
	if *localMap {
		*mapTab = true
	}
	switch *color {
	case "auto":
		*color = terminalColors()
	case "truecolor", "256", "16", "none":
	default:
		flag.Usage()
		os.Exit(2)
	}
	interactive := !*once && term.IsTerminal(0) && term.IsTerminal(1)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	keys := make(chan string)
	if interactive {
		old, err := term.MakeRaw(0)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return
		}
		defer term.Restore(0, old)
		fmt.Print("\033[?1049h\033[?25l")
		defer fmt.Print("\033[0m\033[?25h\033[?1049l")
		raw := make(chan byte)
		go decodeKeys(raw, keys)
		go func() {
			var b [1]byte
			for {
				if _, err := os.Stdin.Read(b[:]); err != nil {
					close(raw)
					return
				}
				raw <- b[0]
			}
		}()
	}
	gps := make(chan report, 8)
	go gpsStream(gps)
	rf := make(chan radio)
	accuracy := make(chan timeAccuracy)
	go rawStream(rf, accuracy)
	ntp := poll(2*time.Second, func() string { return command("chronyc", "-c", "-n", "tracking") })
	type sourceReport struct{ text, csv string }
	src := poll(8*time.Second, func() sourceReport {
		return sourceReport{command("chronyc", "-n", "sources"), command("chronyc", "-c", "-n", "sources")}
	})
	pt := poll(5*time.Second, readPTP)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	started := time.Now()
	dir := historyDir()
	if *noHistory {
		dir = ""
	}
	m := model{colors: *color, stats: openStats(dir, started)}
	if interactive && *color != "none" && (*graphics == "kitty" || *graphics == "auto" && kittyTerminal()) {
		m.graphic = &mapGraphic{}
		defer func() { fmt.Print(m.graphic.clear()) }()
	}
	m.themeIndex = selected
	m.localClock = *localClock
	defer m.stats.close()
	if *statsTab {
		m.tab = 5
	}
	if *geo {
		m.tab = 3
	}
	if *mapTab {
		m.tab = 4
		if *localMap {
			m.press("d")
		}
	}
	var previous string
	var lastMap time.Time

	for {
		select {
		case <-stop:
			return
		case key, ok := <-keys:
			if !ok || key == "q" || key == "Q" || key == "\x03" {
				return
			}
			m.handleKey(key)
			lastMap = time.Time{}
		case result := <-loader.result:
			loader.finish(&m, result)
			lastMap = time.Time{}
		case m.accuracy = <-accuracy:
		case m.rf = <-rf:
			m.stats.active.Jam.push(float64(m.rf.indicator))
			m.stats.active.End = m.rf.at.Unix()
		case r := <-gps:
			now := time.Now()
			m.stats.gps(r, now)
			m.update(r, now)
		case s := <-ntp:
			var err error
			m.ntp, err = parseTracking(s)
			m.ok = err == nil
			if m.ok {
				m.stats.tracking(m.ntp, time.Now())
			}
		case report := <-src:
			m.sources = report.text
			m.stats.sources(report.csv, time.Now())
		case m.ptp = <-pt:
		case now := <-tick.C:
			if !now.Before(m.stats.next) {
				m.stats.flush(now)
			}
			elapsed := now.Sub(started)
			if !interactive {
				loader.update(&m, now, 96, 28)
			}

			if !interactive && (loader.result == nil || elapsed >= 15*time.Second) && elapsed >= 3*time.Second && (!m.rf.at.IsZero() || elapsed >= 11*time.Second) {
				fmt.Println(m.view(now, 96, 40, 0, false))
				fmt.Println()
				add := func(_, line string) { fmt.Println(line) }
				pair := func(_, l, r string) { fmt.Println("  " + fit(l, 45) + "│  " + r) }
				m.signals(now, 96, 128, add, pair)
				if *mapTab {
					for _, line := range m.mapLines(now, 96, 24, "none") {
						fmt.Println(line)
					}
				}
				if *statsTab {
					fmt.Println()
					m.showStatistics(now, add, pair)
				}
				if *geo {
					fmt.Println()
					m.showPosition(now, 96, add, pair)
				}
				return
			}
			if interactive {
				w, h, err := term.GetSize(1)
				if err != nil || w < 1 || h < 1 {
					continue
				}
				loader.update(&m, now, w, h)
				if m.tab == 4 && !m.help {
					if lastMap.Unix() == now.Unix() && !m.fixAt.After(lastMap) {
						continue
					}
					lastMap = now
				}
				if m.graphic != nil {
					m.graphic.next = ""
				}
				frame := m.view(now, w, h, m.tab, true)
				if frame != previous || (m.graphic != nil && m.graphic.next != m.graphic.current) {
					output := "\033[H" + frame
					if m.graphic != nil {
						output = m.graphic.update(output)
					}
					fmt.Print(output)
					previous = frame
				}
			}
		}
	}
}
