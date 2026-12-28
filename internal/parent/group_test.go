package parent

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestForEach(t *testing.T) {
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, noAgent{t})
	var now, most atomic.Int32
	broken := errors.New("broken")
	reported := 0
	ids := []string{"a", "b", "c", "d", "e", "f", "g"}
	got := h.ForEach(context.Background(), ids, func(_ context.Context, id string) (string, error) {
		n := now.Add(1)
		defer now.Add(-1)
		for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
		}
		time.Sleep(5 * time.Millisecond)
		if id == "b" {
			return "", broken
		}
		return "ok " + id, nil
	}, func(Result) { reported++ })
	if reported != len(ids) || most.Load() > maxParallel || most.Load() < 2 {
		t.Errorf("%d reported, %d at the same time", reported, most.Load())
	}
	for i, r := range got {
		if r.DeviceID != ids[i] || (r.DeviceID == "b") != errors.Is(r.Err, broken) || r.Err == nil && r.Note != "ok "+ids[i] {
			t.Errorf("%+v", r)
		}
	}
}

func TestResultText(t *testing.T) {
	if s := (Result{Name: "pc", Err: errors.New("pc: broken")}).Text(); s != "broken" {
		t.Error(s)
	}
}

func TestEnsureProgram(t *testing.T) {
	ctx := context.Background()
	h, id, installs := debianServer(t)
	if _, err := h.EnsureProgram(ctx, id, "nginx", ""); err != nil || *installs != 0 {
		t.Errorf("installed again: %v", err)
	}
	if _, err := h.EnsureProgram(ctx, id, "htop", ""); err != nil || *installs != 1 {
		t.Errorf("%d %v", *installs, err)
	}
	if _, err := h.EnsureProgram(ctx, id, "hto", ""); err == nil || *installs != 1 {
		t.Error("something similar was installed")
	}
}
