package main

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

func TestMixedUBX(t *testing.T) {
	// NAV-PVT tAcc is a little-endian uint32. Include a false sync byte.
	frame := func(flags byte) []byte {
		b := make([]byte, 100)
		copy(b, []byte{0xb5, 0x62, 1, 7, 92, 0})
		b[17] = flags
		b[18], b[19] = 0xb5, 1
		for _, v := range b[2:98] {
			b[98] += v
			b[99] += b[98]
		}
		return b
	}
	bad := frame(7)
	bad[18]++
	rf, _ := hex.DecodeString("b5620a381c000001000000010102000000000000000050002e021c06e701e7000000d475")
	r := bufio.NewReader(bytes.NewReader(bytes.Join([][]byte{bad, rf, frame(7), frame(3), frame(7)[:50]}, nil)))
	radios := make(chan radio, 4)
	times := make(chan timeAccuracy, 4)
	for {
		err := readUBX(r, radios, times)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(radios) != 1 || len(times) != 2 {
		t.Fatal(len(radios), len(times))
	}
	if a := <-times; a.ns != 437 || !a.fresh(time.Now()) {
		t.Fatal(a)
	}
	if a := <-times; a.fresh(time.Now()) {
		t.Fatal("unresolved UTC")
	}
}

func TestReceiverViews(t *testing.T) {
	now := time.Now()
	m := model{accuracy: timeAccuracy{now, 28}}
	for _, line := range []string{
		`{"class":"TOFF","clock_sec":12,"clock_nsec":100000000,"real_sec":11,"real_nsec":324324000}`,
		`{"class":"TPV","lat":0,"lon":0,"mode":3,"leapseconds":18,"magvar":-3.6}`,
		`{"class":"SKY","tdop":0.65,"satellites":[{"health":1},{"health":2},{}]}`,
	} {
		var r report
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatal(err)
		}
		m.update(r, now)
	}
	if len(m.history) != 0 {
		t.Fatal("TOFF counted as PPS")
	}
	for page, values := range map[int][]string{0: {"GPS−UTC 18 s", "0.65", "tAcc 28 ns"}, 2: {"8.4 m", "+775.676 ms", "Health", "OK", "Bad", "1/1"}, 3: {"-3.6°"}} {
		view := m.view(now, 72, 21, page, false)
		stale := m.view(now.Add(7*time.Second), 72, 21, page, false)
		for _, v := range values {
			if !strings.Contains(view, v) || strings.Contains(stale, v) {
				t.Errorf("unexpected %q in fresh/stale view\n%s\n%s", v, view, stale)
			}
		}
	}
}
