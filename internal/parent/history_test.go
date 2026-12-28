package parent

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/remote"
)

func TestAddPoint(t *testing.T) {
	span := Span{time.Minute, 10 * time.Second}
	start := time.Unix(1_800_000_000, 0)
	val := func(cpu float64) (v [histValues]float64) { v[HistCPU], v[HistGPU] = cpu, -1; return v }
	var l []Point
	l = addPoint(l, span, start, val(-1))
	l = addPoint(l, span, start.Add(3*time.Second), val(10))
	l = addPoint(l, span, start.Add(6*time.Second), val(40))
	if len(l) != 1 || l[0].N != 3 || l[0].V[HistCPU] < 10 || l[0].V[HistCPU] > 40 || l[0].V[HistGPU] != -1 {
		t.Errorf("%+v", l)
	}
	for i := range 100 {
		l = addPoint(l, span, start.Add(time.Duration(i)*10*time.Second), val(1))
	}
	if len(l) != 8 {
		t.Errorf("%d points are kept", len(l))
	}
	if l = addPoint(l, span, start, val(5)); l[len(l)-1].At != start.Unix() {
		t.Error("stuck after the clock was set back")
	}
}

func TestHistory(t *testing.T) {
	h, id, _ := debianServer(t)
	now := time.Now()
	h.Now = func() time.Time { return now }
	for range 60 { // half an hour, one value every 30 s
		if _, err := h.Sample(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		h.Sample(t.Context(), id) // too soon, is not counted
		now = now.Add(30 * time.Second)
	}
	if n := len(h.History(id, 0)); n < 19 || n > 21 {
		t.Errorf("%d points in 10 minutes", n)
	}
	if l := h.History(id, 1); len(l) < 6 || len(l) > 7 || l[1].N != 10 {
		t.Errorf("%+v", l)
	}
	h.SaveHistories()
	again, _ := Open(h.Path, time.Local, noAgent{t})
	again.Now = h.Now
	if len(again.History(id, 3)) == 0 {
		t.Error("the history was not saved")
	}
	if err := h.RemoveDevice(t.Context(), id, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(h.historyFile(id)); err == nil {
		t.Error("the history of a removed PC stays")
	}
	if len(again.History("../x", 0)) != 0 {
		t.Error("unknown PC")
	}
}

func TestHistoryClock(t *testing.T) {
	h, id, _ := debianServer(t)
	right := time.Now()
	now := right
	h.Now = func() time.Time { return now }
	sample := func() {
		if _, err := h.Sample(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	for range 20 {
		sample()
		now = now.Add(time.Minute)
	}
	right = now
	n := len(h.History(id, 3))
	for _, wrong := range []time.Duration{-90 * 24 * time.Hour, 400 * 24 * time.Hour} {
		now = right.Add(wrong)
		sample()
		now = right
		sample()
		right = right.Add(time.Minute)
		now = right
		if len(h.History(id, 3)) < n || len(h.History(id, 0)) < 9 {
			t.Errorf("%v: a clock that was wrong for a moment cleared the history", wrong)
		}
	}
	now = right.Add(-90 * 24 * time.Hour)
	for range 12 { // this time lasts
		sample()
		now = now.Add(time.Minute)
	}
	if len(h.History(id, 0)) == 0 {
		t.Error("nothing is recorded any more")
	}
}

func TestMoveHistory(t *testing.T) {
	h, id, _ := debianServer(t)
	if _, err := h.Sample(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	h.SaveHistories()
	h.mu.Lock()
	h.device(id).ID = "new"
	h.mu.Unlock()
	h.moveHistory(id, "new")
	if len(h.History("new", 0)) != 1 {
		t.Error("the history is lost")
	}
	if _, err := os.Stat(h.historyFile(id)); err == nil {
		t.Error("the old file stays")
	}
	if _, err := os.Stat(h.historyFile("new")); err != nil {
		t.Error(err)
	}
}

func TestPauseLogin(t *testing.T) {
	h, id, _ := debianServer(t)
	h.mu.Lock()
	h.device(id).SSH = false
	h.mu.Unlock()
	h.pauseLogin(id, errors.New("too slow"))
	if len(h.loginPause) > 0 {
		t.Error("paused although the login worked")
	}
	h.pauseLogin(id, fmt.Errorf("pc: %w", remote.ConnectError("Permission denied")))
	if !h.loginPause[id].After(h.Now()) {
		t.Error("the login is tried again at once")
	}
	if _, err := h.Sample(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.loginPause[id]; ok {
		t.Error("paused although the login works")
	}
}
