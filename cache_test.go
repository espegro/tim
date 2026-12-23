package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/paulmach/orb"
	"github.com/paulmach/orb/encoding/mvt"
	"github.com/paulmach/orb/geojson"
)

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTileCache(t *testing.T) {
	fc := geojson.NewFeatureCollection()
	fc.Append(geojson.NewFeature(orb.Polygon{{{0, 0}, {4096, 0}, {4096, 4096}, {0, 4096}, {0, 0}}}))
	data, err := mvt.Marshal(mvt.Layers{mvt.NewLayer("water", fc)})
	if err != nil {
		t.Fatal(err)
	}
	var count atomic.Int32
	var fail atomic.Bool
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		if fail.Load() {
			http.Error(w, "offline", 503)
			return
		}
		if r.URL.Path == "/planet" {
			fmt.Fprintf(w, `{"tiles":["http://%s/planet/{z}/{x}/{y}.pbf"]}`, r.Host)
			return
		}
		w.Write(data)
	})
	c := newCache(false, 1)
	c.dir = t.TempDir()
	c.catalog = "http://example.invalid/planet"
	c.client.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Result(), nil
	})
	r := region{10, 1, 2, 1, 2}
	load := func() *mosaic { return c.load(context.Background(), r) }
	if a := load(); a == nil || a.cells[42] != 3 || a.status != "Online" {
		t.Fatal("download")
	}
	if a := load(); a == nil || a.status != "Cache" || count.Load() != 2 {
		t.Fatal("fresh hit")
	}
	file := filepath.Join(c.dir, "ofm-10-1-2.pbf")
	old := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	c.offline = true
	if a := load(); a == nil || a.status != "Stale cache" || count.Load() != 2 {
		t.Fatal("offline cache")
	}
	r.x1 = 2
	if load() != nil || count.Load() != 2 {
		t.Fatal("offline miss")
	}
	r.x1 = 1
	c.offline = false
	fail.Store(true)
	if a := load(); a == nil || a.status != "Stale cache" || count.Load() != 3 {
		t.Fatal("stale fallback")
	}
	fail.Store(false)
	if err := os.WriteFile(file, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if a := load(); a == nil || a.status != "Online" {
		t.Fatal("corrupt cache recovery")
	}
	c.limit = 1
	c.trim()
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("budget")
	}
}

func TestTileFallback(t *testing.T) {
	now := time.Now()
	lat, lon := 51.50, -.12
	m := model{fixAt: now, fix: report{Mode: 3, position: position{Lat: &lat, Lon: &lon}}}
	m.press("5")
	m.press("d")
	if s := m.view(now, 80, 24, 4, false); !strings.Contains(s, "180 km") || !strings.Contains(s, "◉") {
		t.Fatal(s)
	}
	if visible(lat, lon, 10, 80, 18) == visible(lat, lon, 60, 80, 18) {
		t.Fatal("zoom")
	}
	if visible(lat, lon, 10, 80, 18) == visible(lat, lon+1, 10, 80, 18) {
		t.Fatal("position")
	}
}

func TestPublicTiles(t *testing.T) {
	if os.Getenv("TIM_TEST_LIVE") == "" {
		t.Skip("opt-in OpenFreeMap integration test")
	}
	lat, lon := 51.50, -.12
	r := visible(lat, lon, 10, 80, 18)
	c := newCache(false, 64)
	c.dir = t.TempDir()
	a := c.load(context.Background(), r)
	if a == nil {
		t.Fatal("provider failed", r)
	}
	t.Log(r, len(a.places), a.status)
	c.offline = true
	if c.load(context.Background(), r) == nil {
		t.Fatal("cache")
	}
}
