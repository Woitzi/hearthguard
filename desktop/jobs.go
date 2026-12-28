package main

import (
	"context"

	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// Long actions on a PC. They outlive its page: whoever comes back finds them there.

type job struct {
	planned  string // what an update is going to change
	found    remote.Updates
	log      []string
	progress *remote.Progress
	done     bool // only updates stay after that, until somebody has looked again
	err      error
}

const updatesJob = "updates"

func jobKey(device, what string) string { return device + "/" + what }

// startJob runs fn for a PC; the page of that PC, if it is open, hears of news.
func (a *app) startJob(device, what, label string, j *job, fn func(ctx context.Context, live func(line string)) error) {
	key := jobKey(device, what)
	a.jobs[key] = j
	page := func() *pcPage {
		if a.page != nil && a.page.id == device {
			return a.page
		}
		return nil
	}
	live := func(l string) {
		mainthread.Start(func() {
			show := j.progress.Line(l)
			if show {
				j.log = append(j.log, l)
			}
			if p := page(); p != nil {
				p.updateLine(j, l, show)
			}
		})
	}
	a.start(label, "", parent.LongAction, func(ctx context.Context) error { return fn(ctx, live) }, func(err error) {
		j.done, j.err = true, err
		if what != updatesJob {
			delete(a.jobs, key)
		}
		if p := page(); p != nil {
			if what == updatesJob {
				p.updatesDone(j)
			} else {
				p.programDone(what)
			}
		}
		a.syncNow()
	})
}
