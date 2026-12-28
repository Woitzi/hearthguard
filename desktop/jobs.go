package main

import (
	"context"
	"strings"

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

// working: is anything being installed or removed on that PC?
func (a *app) working(device string) bool {
	for key, j := range a.jobs {
		if strings.HasPrefix(key, jobKey(device, "")) && !j.done {
			return true
		}
	}
	return false
}

// jobPage: the page of that PC, if it is open.
func (a *app) jobPage(device string) *pcPage {
	if a.page != nil && a.page.id == device {
		return a.page
	}
	return nil
}

// jobLive returns the receiver for the output of a job; it may be called from anywhere.
func (a *app) jobLive(device string, j *job) func(line string) {
	return func(l string) {
		mainthread.Start(func() {
			show := j.progress.Line(l)
			if show {
				j.log = append(j.log, l)
			}
			if p := a.jobPage(device); p != nil {
				p.updateLine(j, l, show)
			}
		})
	}
}

func (a *app) jobDone(device, what string, j *job, err error) {
	j.done, j.err = true, err
	if what != updatesJob {
		delete(a.jobs, jobKey(device, what))
	}
	if p := a.jobPage(device); p != nil {
		if what == updatesJob {
			p.updatesDone(j)
		} else {
			p.programDone(what)
		}
	}
}

// startJob runs fn for a PC; the page of that PC, if it is open, hears of news.
func (a *app) startJob(device, what, label string, j *job, fn func(ctx context.Context, live func(line string)) error) {
	a.jobs[jobKey(device, what)] = j
	live := a.jobLive(device, j)
	a.start(label, "", parent.LongAction, func(ctx context.Context) error { return fn(ctx, live) }, func(err error) {
		a.jobDone(device, what, j, err)
		a.syncNow()
	})
}
