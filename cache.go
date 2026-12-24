package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const tileLimit = 4 << 20
const tileAge = 7 * 24 * time.Hour

type tileCache struct {
	dir     string
	limit   int64
	offline bool
	client  *http.Client
	catalog string
}

func newCache(offline bool, mb int) *tileCache {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	dialer := net.Dialer{Resolver: &net.Resolver{PreferGo: true}, Timeout: 8 * time.Second}
	transport.DialContext = dialer.DialContext
	c := &tileCache{
		offline: offline, limit: int64(mb) << 20,
		client:  &http.Client{Timeout: 9 * time.Second, Transport: transport},
		catalog: "https://tiles.openfreemap.org/planet",
	}
	if root, err := os.UserCacheDir(); err == nil {
		c.dir = filepath.Join(root, "tim", "maps")
	}
	return c
}

var cacheFile = regexp.MustCompile(`^ofm-[0-9]+-[0-9]+-[0-9]+\.pbf$`)

// Enforce a payload byte budget without touching unrelated cache files.
func (c *tileCache) trim() {
	if c.dir == "" {
		return
	}
	entries, _ := os.ReadDir(c.dir)
	var files []os.FileInfo
	var total int64
	for _, e := range entries {
		if !cacheFile.MatchString(e.Name()) || !e.Type().IsRegular() {
			continue
		}
		if f, err := e.Info(); err == nil {
			total += f.Size()
			files = append(files, f)
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].ModTime().Before(files[j].ModTime()) })
	for _, f := range files {
		if total <= c.limit {
			break
		}
		if os.Remove(filepath.Join(c.dir, f.Name())) == nil {
			total -= f.Size()
		}
	}
}

func (c *tileCache) store(path string, data []byte) bool {
	if c.dir == "" || int64(len(data)) > c.limit || os.MkdirAll(c.dir, 0700) != nil {
		return false
	}
	f, err := os.CreateTemp(c.dir, ".pending-")
	if err != nil {
		return false
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if f.Close() != nil || err != nil {
		return false
	}
	return os.Rename(f.Name(), path) == nil
}

func bounded(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, tileLimit+1))
	if err != nil || len(b) > tileLimit || len(b) == 0 {
		return nil, fmt.Errorf("invalid tile size")
	}
	return b, nil
}

func (c *tileCache) get(ctx context.Context, url string) ([]byte, error) {
	if c.offline {
		return nil, fmt.Errorf("offline")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "TIM-GNSS-Terminal/1.0")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := bounded(resp.Body)
	if err == nil && bytes.HasPrefix(b, []byte{31, 139}) {
		z, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		defer z.Close()
		return bounded(z)
	}
	return b, err
}

func (c *tileCache) template(ctx context.Context) (string, error) {
	b, err := c.get(ctx, c.catalog)
	if err != nil {
		return "", err
	}
	var spec struct{ Tiles []string }
	if json.Unmarshal(b, &spec) != nil || len(spec.Tiles) == 0 || !strings.HasPrefix(spec.Tiles[0], c.catalog+"/") {
		return "", fmt.Errorf("invalid tile catalog")
	}
	return spec.Tiles[0], nil
}

func cached(path string) ([]byte, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	s, err := f.Stat()
	if err != nil || !s.Mode().IsRegular() {
		return nil, false
	}
	data, err := bounded(f)
	if err != nil {
		return nil, false
	}
	return data, time.Since(s.ModTime()) < tileAge
}

func (c *tileCache) load(ctx context.Context, r region) *mosaic {
	a := &mosaic{region: r, stride: (r.x1 - r.x0 + 1) * tileSize, status: "Cache"}
	a.cells = make([]byte, a.stride*(r.y1-r.y0+1)*tileSize)
	template := ""
	network := !c.offline
	dirty := false
	defer func() {
		if dirty {
			c.trim()
		}
	}()
	for y := r.y0; y <= r.y1; y++ {
		for x := r.x0; x <= r.x1; x++ {
			if ctx.Err() != nil {
				return nil
			}
			n := 1 << r.z
			tx := (x%n + n) % n
			path := filepath.Join(c.dir, fmt.Sprintf("ofm-%d-%d-%d.pbf", r.z, tx, y))
			var data []byte
			var fresh bool
			if c.dir != "" {
				data, fresh = cached(path)
			}
			if data != nil && (fresh || !network) {
				if a.draw(data, x, y) == nil {
					if !fresh {
						a.status = "Stale cache"
					}
					continue
				}
				data = nil
			}
			if network && template == "" {
				var err error
				template, err = c.template(ctx)
				network = err == nil
			}
			if network {
				url := strings.NewReplacer("{z}", fmt.Sprint(r.z), "{x}", fmt.Sprint(tx), "{y}", fmt.Sprint(y)).Replace(template)
				b, err := c.get(ctx, url)
				if err == nil && a.draw(b, x, y) == nil {
					a.status = "Online"
					if c.store(path, b) {
						dirty = true
					} else {
						a.status = "Not cached"
					}
					continue
				}
				network = false
			}
			if data == nil || a.draw(data, x, y) != nil {
				return nil
			}
			a.status = "Stale cache"
		}
	}
	sort.SliceStable(a.places, func(i, j int) bool { return a.places[i].Rank < a.places[j].Rank })
	return a
}

// Keep HTTP and tile decoding off the terminal event loop. A new viewport
// cancels outstanding work and a short delay skips intermediate zoom levels.
type mapLoader struct {
	cache   *tileCache
	current region
	cancel  context.CancelFunc
	result  chan *mosaic
	retry   time.Time
}

func (l *mapLoader) update(m *model, now time.Time, w, h int) {
	var r region
	f := m.fix
	if m.tab == 4 && !m.help && f.Mode >= 2 && f.Lat != nil && f.Lon != nil && now.Sub(m.fixAt) < 5*time.Second && w >= 72 && h >= 21 {
		w = smaller(w, mapColumns)
		lat, lon := m.mapPosition()
		r = visible(lat, lon, mapSpans[m.zoom+2], w, smaller(h-6, w/2))
	}
	if l.current == r && (l.result != nil || now.Before(l.retry) || r.z == 0) {
		return
	}
	if l.cancel != nil {
		l.cancel()
	}
	if r != l.current {
		m.tiles = nil
	}
	l.current = r
	l.result = nil
	m.mapStatus = ""
	if r.z == 0 {
		return
	}
	m.mapStatus = "Loading"
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	l.cancel = cancel
	ch := make(chan *mosaic, 1)
	l.result = ch
	go func() {
		defer cancel()
		select {
		case <-ctx.Done():
			return
		case <-time.After(300 * time.Millisecond):
		}
		ch <- l.cache.load(ctx, r)
	}()
}

func (l *mapLoader) finish(m *model, a *mosaic) {
	l.result = nil
	l.retry = time.Now().Add(time.Minute)
	if a == nil {
		m.mapStatus = "Built-in"
		return
	}
	m.tiles = a
	m.mapStatus = a.status
	if a.status != "Stale cache" {
		l.retry = time.Now().Add(6 * time.Hour)
	}
}
