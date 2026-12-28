package parent

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/Woitzi/hearthguard/internal/fsutil"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// The load of the PCs over the last 30 days. This PC writes it down while Hearthguard runs,
// nothing is stored on the managed PCs. The longer ago, the coarser: every span has its own
// list of averages, so a file stays small.

// What a Point contains; -1 = unknown.
const (
	HistCPU    = iota // percent
	HistMemory        // percent
	HistReceived
	HistSent // bytes per second
	HistDisk // percent
	HistGPU  // percent
	histValues
)

type Point struct {
	At int64               `json:"t"` // start of the step, Unix time
	N  int                 `json:"n"` // values in this average
	V  [histValues]float64 `json:"v"`
}

type Span struct{ Length, Step time.Duration }

// Spans that can be shown.
var Spans = []Span{
	{10 * time.Minute, 10 * time.Second},
	{24 * time.Hour, 5 * time.Minute},
	{7 * 24 * time.Hour, 30 * time.Minute},
	{30 * 24 * time.Hour, 2 * time.Hour},
}

// Gap: how far apart two points may be to belong together. Without an open window there is
// only a value every 30 seconds.
func (s Span) Gap() time.Duration { return max(s.Step*3/2, 75*time.Second) }

const (
	histEvery = 9 * time.Second // between two recorded samples
	histStale = 2 * time.Minute // rates over a longer pause say nothing
	histSave  = 15 * time.Minute
	histOdd   = 10 * time.Minute // so long an implausible time has to last
	histRetry = time.Hour        // after a failed login
)

type history struct {
	Spans [][]Point `json:"spans"`

	last  remote.Sample
	at    time.Time // of last
	saved time.Time
	odd   time.Time // since when the clock shows an implausible time
}

func (h *Household) historyFile(id string) string {
	return filepath.Join(filepath.Dir(h.Path), "history", fmt.Sprintf("%.8x.json", sha256.Sum256([]byte(id))))
}

// historyOf reads the file the first time. Call with h.mu held.
func (h *Household) historyOf(id string) *history {
	if x := h.histories[id]; x != nil {
		return x
	}
	x := &history{saved: h.Now().Round(0)}
	if err := fsutil.ReadJSON(h.historyFile(id), x); err != nil || len(x.Spans) != len(Spans) {
		x.Spans = make([][]Point, len(Spans)) // missing or damaged: starts again
	}
	h.histories[id] = x
	return x
}

// forget a PC that was removed.
func (h *Household) forget(id string) {
	h.histFiles.Lock()
	defer h.histFiles.Unlock()
	h.mu.Lock()
	delete(h.histories, id)
	h.forgetChecks(id)
	h.mu.Unlock()
	os.Remove(h.historyFile(id))
}

// moveHistory: the same PC has got another ID.
func (h *Household) moveHistory(from, to string) {
	h.mu.Lock()
	x := h.historyOf(from)
	if len(h.historyOf(to).Spans[len(Spans)-1]) == 0 {
		h.histories[to] = x
	}
	h.mu.Unlock()
	h.saveHistory(to)
	h.forget(from)
}

// History returns the points of one of the Spans, oldest first.
func (h *Household) History(id string, span int) []Point {
	h.mu.Lock()
	defer h.mu.Unlock()
	from := h.Now().Add(-Spans[span].Length - Spans[span].Step).Unix()
	l := h.historyOf(id).Spans[span]
	i := slices.IndexFunc(l, func(p Point) bool { return p.At >= from })
	if i < 0 {
		return nil
	}
	return slices.Clone(l[i:])
}

// record adds a sample, unless the last one is only a moment ago.
func (h *Household) record(id string, s remote.Sample) {
	if h.add(id, s) {
		h.saveHistory(id)
	}
}

// add reports whether it is time to save.
func (h *Household) add(id string, s remote.Sample) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.device(id) == nil { // removed in the meantime
		return false
	}
	x := h.historyOf(id)
	delete(h.loginPause, id)
	now := h.Now().Round(0) // the clock on the wall; the other one stands still while this PC sleeps
	if now.Sub(x.at) < histEvery && !now.Before(x.at) || !x.plausible(now) {
		return false
	}
	v := [histValues]float64{HistCPU: -1, HistMemory: -1, HistReceived: -1, HistSent: -1, HistDisk: -1, HistGPU: s.GPU}
	if s.MemTotal > 0 {
		v[HistMemory] = 100 * float64(s.MemTotal-s.MemAvailable) / float64(s.MemTotal)
	}
	if r, ok := s.Since(x.last); ok && s.Uptime-x.last.Uptime < histStale.Seconds() {
		v[HistCPU], v[HistReceived], v[HistSent] = r.CPU, r.Received, r.Sent
	}
	if st := h.live[id].status; st != nil && st.Info != nil && st.Info.DiskTotal > 0 {
		free := min(st.Info.DiskFree, st.Info.DiskTotal)
		v[HistDisk] = 100 * float64(st.Info.DiskTotal-free) / float64(st.Info.DiskTotal)
	}
	x.last, x.at = s, now
	for i, span := range Spans {
		x.Spans[i] = addPoint(x.Spans[i], span, now, v)
	}
	return now.Sub(x.saved) >= histSave || now.Before(x.saved)
}

// plausible: a clock that is wrong for a moment, e.g. after starting with an empty battery,
// must not clear the history. Only a time that lasts counts.
func (x *history) plausible(now time.Time) bool {
	l := x.Spans[0]
	if len(l) == 0 {
		return true
	}
	last := time.Unix(l[len(l)-1].At, 0)
	if !now.Before(last) && now.Sub(last) < Spans[len(Spans)-1].Length {
		x.odd = time.Time{}
		return true
	}
	if x.odd.IsZero() || now.Before(x.odd) {
		x.odd = now
	}
	return now.Sub(x.odd) >= histOdd
}

// saveHistory writes the file of a PC, unless it was removed in the meantime.
func (h *Household) saveHistory(id string) {
	h.histFiles.Lock()
	defer h.histFiles.Unlock()
	h.mu.Lock()
	x := h.histories[id]
	if x == nil || h.device(id) == nil {
		h.mu.Unlock()
		return
	}
	x.saved = h.Now().Round(0)
	var file history
	for _, l := range x.Spans {
		l = slices.Clone(l)
		for i := range l { // the exact averages would make the file several times as large
			for k, v := range l[i].V {
				l[i].V[k] = math.Round(v*10) / 10
			}
		}
		file.Spans = append(file.Spans, l)
	}
	h.mu.Unlock()
	if err := fsutil.WriteJSON(h.historyFile(id), &file); err != nil {
		fmt.Fprintln(os.Stderr, "history:", err)
	}
}

// SaveHistories writes down what was recorded since the last time; to be called at the end.
func (h *Household) SaveHistories() {
	h.mu.Lock()
	var ids []string
	for id, x := range h.histories {
		if x.at.After(x.saved) {
			ids = append(ids, id)
		}
	}
	h.mu.Unlock()
	for _, id := range ids {
		h.saveHistory(id)
	}
}

// addPoint adds values to the average of the current step and drops what is too old.
func addPoint(l []Point, span Span, now time.Time, v [histValues]float64) []Point {
	at := now.Truncate(span.Step).Unix()
	for i := range v {
		v[i] = math.Round(v[i]*10) / 10
	}
	for len(l) > 0 && l[len(l)-1].At > at { // the clock was set back
		l = l[:len(l)-1]
	}
	if len(l) == 0 || l[len(l)-1].At < at {
		l = append(l, Point{At: at, N: 1, V: v})
	} else {
		p := &l[len(l)-1]
		for i := range v {
			switch {
			case v[i] < 0:
			case p.V[i] < 0:
				p.V[i] = v[i]
			default:
				p.V[i] += (v[i] - p.V[i]) / float64(p.N+1)
			}
		}
		p.N++
	}
	from := now.Add(-span.Length - span.Step).Unix()
	return slices.DeleteFunc(l, func(p Point) bool { return p.At < from })
}

// sampled: the open page of a PC has just taken a sample. Call with h.mu held.
func (h *Household) sampled(id string) bool {
	x := h.histories[id]
	return x != nil && h.Now().Round(0).Sub(x.at).Abs() < histEvery
}

// RecordAll takes a sample of every PC that answered last time.
func (h *Household) RecordAll(ctx context.Context) {
	h.mu.Lock()
	var ids []string
	for _, d := range h.d.Devices {
		if l := h.live[d.ID]; l.online() && d.Admin != "" && !h.Now().Before(h.loginPause[d.ID]) && !h.sampled(d.ID) {
			ids = append(ids, d.ID)
		}
	}
	h.mu.Unlock()
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			if _, err := h.Sample(ctx, id); err != nil { // otherwise it is recorded
				h.pauseLogin(id, err)
			}
		})
	}
	wg.Wait()
}

// pauseLogin: the service of a PC may answer while its administrator does not accept our
// key. Failed logins every 30 seconds could get this PC banned there.
func (h *Household) pauseLogin(id string, err error) {
	if ce := remote.ConnectError(""); !errors.As(err, &ce) { // the login worked
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if d := h.device(id); d == nil || d.SSH { // without the service the sync notices it itself
		return
	}
	h.loginPause[id] = h.Now().Add(histRetry)
}
